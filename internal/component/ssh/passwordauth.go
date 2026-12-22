// Design: docs/architecture/ssh/fixit-bcrypt-hash-credential.md -- hash-as-token is local-only
// Related: ssh.go -- WithPasswordAuth callback delegates here

package ssh

import (
	"context"
	"net"
	"time"

	"github.com/ze-software/ze/internal/component/aaa"
	"github.com/ze-software/ze/internal/component/authz"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/audit"
	"github.com/ze-software/ze/internal/core/slogutil"
)

// loggedCommand sanitizes an SSH exec command for the operational log. It
// redacts credential tokens (bcrypt hashes and password-key values) FIRST, then
// truncates, so a secret straddling the truncation boundary can never
// half-leak. A one-shot `ze config set ... password <hash>` would otherwise be
// written verbatim at Info. The full, unredacted command still flows to the
// executor; only this logged form is scrubbed.
func loggedCommand(cmd string) string {
	return slogutil.BoundText(config.DisplayCommand(cmd))
}

// authenticatePasswordResult returns the successful authentication result so
// the server can bind its authorizer to the accepted SSH connection.
//
// A remote client whose refused logins and logins still being checked fill the
// budget is refused before the password is checked. Only passwords are counted:
// a client offers every key of its agent before the right one, and a key cannot
// be guessed. The refusal writes no audit record, because the refusals that
// spent the budget already have theirs. aaa.Refused says which answers count as
// a refused password: with a server down, the local user list still judges it.
//
// It may wait for a login still being checked to end, for as long as ctx lives
// and authlimit allows.
func (s *Server) authenticatePasswordResult(ctx context.Context, authenticator authz.Authenticator, username, pass string, peer net.Addr) (bool, authz.AuthResult) {
	remote := ""
	if peer != nil {
		remote = peer.String()
	}
	attempt, refusal := s.passwordLimiter.Begin(ctx, remote, time.Now())
	if refusal != nil {
		s.passwordLimiter.LogRefusal(s.logger, audit.SSH, username, remote, refusal)
		return false, authz.AuthResult{}
	}
	defer attempt.Release()
	result, err := authenticator.Authenticate(authz.AuthRequest{
		Username:   username,
		Password:   pass,
		RemoteAddr: remote,
		Service:    loginServiceSSH,
		Local:      isLocalTransport(peer),
	})
	if err == nil && result.Authenticated {
		return true, result
	}
	if aaa.Refused(result, err) {
		attempt.Fail(time.Now())
	}
	s.logger.Warn("SSH auth failure", "username", slogutil.BoundText(username), "remote", remote)
	s.recordAuthFailure(username, remote)
	return false, authz.AuthResult{}
}

// isLocalTransport reports whether an accepted connection originated from a
// trusted-local transport: a unix-socket peer or a loopback TCP peer. It derives
// its answer solely from the accepted socket address (ctx.RemoteAddr(), set by
// the server from the OS-level peer), never from client-supplied data, so a
// remote client cannot spoof a local classification. See A-4 in the spec:
// charmbracelet/ssh denies port forwarding by default, so a remote peer cannot
// reach ze's listener via a forged loopback source through ze's own server.
//
// Fail-closed: a nil address, or any address not positively recognized as unix
// or loopback TCP, classifies as remote (false).
func isLocalTransport(addr net.Addr) bool {
	if addr == nil {
		return false
	}
	switch a := addr.(type) {
	case *net.UnixAddr:
		return true
	case *net.TCPAddr:
		return a.IP.IsLoopback()
	}
	// Unknown concrete type: still fail closed. A "unix" network is local;
	// otherwise the host portion must parse to a loopback IP.
	if addr.Network() == "unix" {
		return true
	}
	host, _, err := net.SplitHostPort(addr.String())
	if err != nil {
		return false
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}
