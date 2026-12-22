// Design: docs/architecture/system-architecture.md -- SSH login completion
// Related: ssh.go -- the login checks hold a login here, and the server config completes it
// Related: pubkey.go -- the public-key check, which also answers a client's query

package ssh

import (
	"charm.land/ssh"
	gossh "golang.org/x/crypto/ssh"

	"github.com/ze-software/ze/internal/component/aaa"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/slogutil"
)

// The SSH method names of RFC 4252 that Ze serves.
const (
	loginMethodPublicKey = "publickey"
	loginMethodPassword  = "password"
)

// loginSourcePublicKey is the source a public-key login reports.
const loginSourcePublicKey = "public-key"

// heldLoginKey addresses the login one method's check accepted last. The
// methods hold apart because the SSH library checks a key once, when the client
// asks about it, and not again when the signature follows: a password refused
// in between must not take away what the key check found.
//
// The key itself needs no part in the address. The library remembers its answer
// for the last key alone (maxCachedPubKeys in x/crypto/ssh is 1), so a client
// that asks about key A, then key B, then signs with A has A checked again, and
// the last public-key check is always the one for the key that signed.
// TestLoginBelongsToTheKeyThatSigned holds the library to that.
type heldLoginKey struct{ method string }

// heldLogin is a login whose check accepted it and whose authentication is not
// complete. A client may ask whether a key would be accepted without holding
// the private key, so an accepted check is not yet a login.
type heldLogin struct {
	source     string
	profiles   []string
	authorizer aaa.Authorizer
}

// refusingAuthorizer refuses every command of a session whose login Ze cannot
// tie to a check.
type refusingAuthorizer struct{}

// Authorize answers false whatever the command.
func (refusingAuthorizer) Authorize(_, _, _ string, _ bool) bool { return false }

// holdLogin keeps the answer of one login check until completeLogin. A refused
// check clears what the same method held.
func (s *Server) holdLogin(ctx ssh.Context, method, source string, result aaa.AuthResult) {
	if !result.Authenticated {
		ctx.SetValue(heldLoginKey{method}, (*heldLogin)(nil))
		return
	}
	authorizer := result.Authorizer
	if authorizer == nil {
		authorizer = aaa.AuthorizerForResult(s.config.Authorizer, result)
	}
	ctx.SetValue(heldLoginKey{method}, &heldLogin{
		source:     source,
		profiles:   result.Profiles,
		authorizer: authorizer,
	})
}

// completeLogin is the SSH library's report of one authentication attempt. A
// nil err means the client proved the credential, so this is the one place that
// binds the login's authorizer to the connection and writes the success line.
func (s *Server) completeLogin(ctx ssh.Context, conn gossh.ConnMetadata, method string, err error) {
	if err != nil {
		return
	}
	held, _ := ctx.Value(heldLoginKey{method}).(*heldLogin)
	if held == nil {
		// Which permissions this login has is unknown, and the library has
		// already accepted it, so the session may run nothing.
		setSessionAuthorizer(ctx, refusingAuthorizer{})
		s.logger.Error("SSH login completed with no check held for it, so this session may run no command; this is a defect in Ze: report it at https://github.com/ze-software/ze/issues, and log in again",
			"code", diagnostic.CodeDoctorInternalDefect,
			"username", slogutil.BoundText(conn.User()), "remote", conn.RemoteAddr().String(), "method", method)
		return
	}
	setSessionAuthorizer(ctx, held.authorizer)
	s.logger.Info("SSH auth success",
		"username", conn.User(), "remote", conn.RemoteAddr().String(),
		"source", held.source,
		"profiles", truncateProfiles(held.profiles))
}
