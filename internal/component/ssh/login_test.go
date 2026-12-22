// Design: docs/architecture/system-architecture.md -- SSH login completion
// Related: login.go -- holdLogin, completeLogin
// Related: passwordauth.go -- the refused-password limit

package ssh

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"charm.land/ssh"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	gossh "golang.org/x/crypto/ssh"

	"github.com/ze-software/ze/internal/component/aaa"
	"github.com/ze-software/ze/internal/component/authz"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/authlimit"
)

// loginLog is the server's log, written by connection goroutines and read by
// the test.
type loginLog struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (l *loginLog) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.Write(p)
}

func (l *loginLog) successes() int { return l.count("SSH auth success") }

// count answers how many times the log holds text.
func (l *loginLog) count(text string) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return strings.Count(l.buf.String(), text)
}

// queryOnlySigner offers a public key and cannot sign with it, as a client that
// holds only the public half.
type queryOnlySigner struct{ gossh.Signer }

func (queryOnlySigner) Sign(io.Reader, []byte) (*gossh.Signature, error) {
	return nil, errors.New("no private key")
}

func (queryOnlySigner) SignWithAlgorithm(io.Reader, []byte, string) (*gossh.Signature, error) {
	return nil, errors.New("no private key")
}

// passwordCounter accepts one password and counts how often it was asked.
type passwordCounter struct {
	accept string
	asked  int
}

func (p *passwordCounter) Authenticate(request authz.AuthRequest) (authz.AuthResult, error) {
	p.asked++
	if request.Password != p.accept {
		return authz.AuthResult{}, authz.ErrAuthRejected
	}
	return authz.AuthResult{Authenticated: true, Source: "local"}, nil
}

func newLoginServer(t *testing.T, key string) (*Server, *loginLog) {
	t.Helper()
	srv, err := NewServer(Config{
		Listen:      "127.0.0.1:0",
		HostKeyPath: t.TempDir() + "/test_host_key",
		Users: []authz.UserConfig{{
			Name:       "alice",
			Profiles:   []string{"admin"},
			PublicKeys: []authz.SSHPublicKey{{Name: "laptop", Type: "ssh-ed25519", Key: key}},
		}},
	})
	require.NoError(t, err)
	log := &loginLog{}
	srv.logger = slog.New(slog.NewTextHandler(log, nil))
	return srv, log
}

// TestKeyQueryIsNotALogin asks a running server about a configured key without
// signing, then logs in with the same key.
//
// VALIDATES: the success line is written once per completed login.
// PREVENTS: a client that only knows a public key leaving a record that its
// owner logged in.
func TestKeyQueryIsNotALogin(t *testing.T) {
	signer, key := generateEd25519Signer(t)
	srv, log := newLoginServer(t, key)
	require.NoError(t, srv.Start(context.Background(), nil, nil))
	t.Cleanup(func() {
		stopCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		require.NoError(t, srv.Stop(stopCtx))
	})

	require.Error(t, dialWithKey(srv.Address(), "alice", queryOnlySigner{signer}))
	assert.Zero(t, log.successes(), "a query is not a login")

	require.NoError(t, dialWithKey(srv.Address(), "alice", signer))
	assert.Equal(t, 1, log.successes(), "one login writes one line")
}

// TestRefusedPasswordsAreLimited spends one remote client's budget.
//
// VALIDATES: past the budget the password is not checked, while the same
// client's key and another client's password still log in.
// PREVENTS: unlimited password guessing over SSH.
func TestRefusedPasswordsAreLimited(t *testing.T) {
	signer, key := generateEd25519Signer(t)
	srv, _ := newLoginServer(t, key)
	remote := &net.TCPAddr{IP: net.ParseIP("192.0.2.10"), Port: 4000}
	other := &net.TCPAddr{IP: net.ParseIP("192.0.2.11"), Port: 4000}
	backend := &passwordCounter{accept: "right"}

	for range authlimit.DefaultMaxFailures {
		ok, _ := srv.authenticatePasswordResult(t.Context(), backend, "alice", "wrong", remote)
		require.False(t, ok)
	}
	asked := backend.asked
	ok, _ := srv.authenticatePasswordResult(t.Context(), backend, "alice", "right", remote)
	assert.False(t, ok)
	assert.Equal(t, asked, backend.asked, "the backend is not asked past the budget")

	assert.True(t, srv.authenticatePublicKeyResult("alice", signer.PublicKey(), remote).Authenticated)
	ok, _ = srv.authenticatePasswordResult(t.Context(), backend, "alice", "right", other)
	assert.True(t, ok)
}

// TestOfferedKeysAreNotCounted offers many keys the account does not have, then
// logs in by key and by password from the same remote client.
//
// VALIDATES: an SSH agent holding many keys never uses up the budget.
// PREVENTS: a legitimate client locked out by the keys it tries first.
func TestOfferedKeysAreNotCounted(t *testing.T) {
	signer, key := generateEd25519Signer(t)
	wrong, _ := generateEd25519Signer(t)
	srv, _ := newLoginServer(t, key)
	remote := &net.TCPAddr{IP: net.ParseIP("192.0.2.10"), Port: 4000}

	for range 3 * authlimit.DefaultMaxFailures {
		require.False(t, srv.authenticatePublicKeyResult("alice", wrong.PublicKey(), remote).Authenticated)
	}
	assert.True(t, srv.authenticatePublicKeyResult("alice", signer.PublicKey(), remote).Authenticated)
	ok, _ := srv.authenticatePasswordResult(t.Context(), &passwordCounter{accept: "right"}, "alice", "right", remote)
	assert.True(t, ok)
}

// queriedKey is a public key its client asks about and never signs with. The
// client library marshals the key once to ask and once more to compare the
// server's answer, so the second reading differs and the library moves on to
// its next key.
type queriedKey struct {
	gossh.PublicKey
	asked bool
}

func (k *queriedKey) Marshal() []byte {
	data := k.PublicKey.Marshal()
	if k.asked {
		return data[:len(data)-1]
	}
	k.asked = true
	return data
}

// queryingSigner asks about its key and never signs.
type queryingSigner struct {
	queryOnlySigner
	key *queriedKey
}

func newQueryingSigner(signer gossh.Signer) *queryingSigner {
	return &queryingSigner{
		queryOnlySigner: queryOnlySigner{signer},
		key:             &queriedKey{PublicKey: signer.PublicKey()},
	}
}

func (q *queryingSigner) PublicKey() gossh.PublicKey { return q.key }

// allowingAuthorizer is the server's own authorizer, recognized by its name.
type allowingAuthorizer struct{ name string }

func (allowingAuthorizer) Authorize(_, _, _ string, _ bool) bool { return true }

// TestLoginBelongsToTheKeyThatSigned asks a running server about key A, then
// about key B, then signs with A.
//
// VALIDATES: the session runs under the permissions of A, the key that signed,
// whether the server accepts B or refuses it.
// PREVENTS: a login that keeps the permissions of a key the client only asked
// about, or loses its own to a refused one.
func TestLoginBelongsToTheKeyThatSigned(t *testing.T) {
	signerA, keyA := generateEd25519Signer(t)
	signerB, keyB := generateEd25519Signer(t)
	userA := authz.UserConfig{
		Name: "alice", Profiles: []string{"admin"},
		PublicKeys: []authz.SSHPublicKey{{Name: "a", Type: "ssh-ed25519", Key: keyA}},
	}
	userB := authz.UserConfig{
		Name: "alice", Profiles: []string{aaa.ReservedRecoveryProfile},
		PublicKeys: []authz.SSHPublicKey{{Name: "b", Type: "ssh-ed25519", Key: keyB}},
	}
	for _, tc := range []struct {
		name  string
		users []authz.UserConfig
	}{
		{name: "B accepted with other permissions", users: []authz.UserConfig{userA, userB}},
		{name: "B refused", users: []authz.UserConfig{userA}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			own := allowingAuthorizer{name: "server"}
			srv, err := NewServer(Config{
				Listen:      "127.0.0.1:0",
				HostKeyPath: t.TempDir() + "/test_host_key",
				Users:       tc.users,
				Authorizer:  own,
			})
			require.NoError(t, err)
			bound := make(chan plugin.Authorizer, 1)
			srv.SetExecutorFactory(func(_ context.Context, _, _ string, authorizer plugin.Authorizer) CommandExecutor {
				bound <- authorizer
				return func(string) (*plugin.RenderedResponse, error) { return nil, errors.New("not run") }
			})
			require.NoError(t, srv.Start(context.Background(), nil, nil))
			t.Cleanup(func() {
				stopCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				defer cancel()
				require.NoError(t, srv.Stop(stopCtx))
			})

			queryA, queryB := newQueryingSigner(signerA), newQueryingSigner(signerB)
			client, err := gossh.Dial("tcp", srv.Address(), &gossh.ClientConfig{
				User:            "alice",
				Auth:            []gossh.AuthMethod{gossh.PublicKeys(queryA, queryB, signerA)},
				HostKeyCallback: gossh.InsecureIgnoreHostKey(), //nolint:gosec // the test server generates a fresh host key per run
				Timeout:         5 * time.Second,
			})
			require.NoError(t, err)
			defer client.Close() //nolint:errcheck // best-effort
			require.True(t, queryA.key.asked, "the client must ask about A first")
			require.True(t, queryB.key.asked, "the client must ask about B before it signs with A")

			session, err := client.NewSession()
			require.NoError(t, err)
			defer session.Close() //nolint:errcheck // best-effort
			require.Error(t, session.Run("show version"), "the executor of this test refuses to run")
			assert.Equal(t, plugin.Authorizer(own), <-bound)
		})
	}
}

// loginContext is a connection context that holds values and nothing else.
type loginContext struct {
	ssh.Context
	values map[any]any
}

func (c loginContext) Value(key any) any     { return c.values[key] }
func (c loginContext) SetValue(key, val any) { c.values[key] = val }

// loginConn names the connection a login report is about.
type loginConn struct{ gossh.ConnMetadata }

func (loginConn) User() string { return "alice" }

func (loginConn) RemoteAddr() net.Addr {
	return &net.TCPAddr{IP: net.ParseIP("192.0.2.10"), Port: 4000}
}

// TestLoginWithNothingHeldRunsNothing completes a login no check was held for.
//
// VALIDATES: the session is bound to an authorizer that refuses every command.
// PREVENTS: a session of unknown permissions running under the server's own
// authorizer.
func TestLoginWithNothingHeldRunsNothing(t *testing.T) {
	_, key := generateEd25519Signer(t)
	srv, log := newLoginServer(t, key)
	ctx := loginContext{values: map[any]any{}}

	srv.completeLogin(ctx, loginConn{}, loginMethodPublicKey, nil)

	authorizer, ok := ctx.Value(sessionAuthorizerKey{}).(plugin.Authorizer)
	require.True(t, ok, "the session must be bound to an authorizer")
	assert.False(t, authorizer.Authorize("alice", "192.0.2.10", "show version", true))
	assert.False(t, authorizer.Authorize("alice", "192.0.2.10", "request reboot", false))
	assert.Zero(t, log.successes(), "a login with nothing held is not reported as a success")
}
