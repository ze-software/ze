// Design: docs/architecture/ssh/README.md -- SSH password authentication
// Related: passwordauth.go -- the refused-password limit
// Related: login.go -- completeLogin

package ssh

import (
	"errors"
	"net"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/aaa"
	"github.com/ze-software/ze/internal/component/authz"
	"github.com/ze-software/ze/internal/core/authlimit"
	"github.com/ze-software/ze/internal/core/authlimit/authlimittest"
	"github.com/ze-software/ze/internal/core/diagnostic"
)

var limitedPeer = &net.TCPAddr{IP: net.ParseIP("192.0.2.10"), Port: 4000}

// gatedAuthenticator refuses every password once its gate opens, and remembers
// that it was asked.
type gatedAuthenticator struct {
	gate  *authlimittest.Gate
	asked bool
}

func (g *gatedAuthenticator) Authenticate(authz.AuthRequest) (authz.AuthResult, error) {
	g.asked = true
	g.gate.Check()
	return authz.AuthResult{}, authz.ErrAuthRejected
}

// failingAuthenticator is a backend that cannot judge a password.
type failingAuthenticator struct{ failure func() error }

func (f failingAuthenticator) Authenticate(authz.AuthRequest) (authz.AuthResult, error) {
	return authz.AuthResult{}, f.failure()
}

// TestOverlappingPasswordsAreLimited offers more passwords at once than the
// budget to a backend that blocks.
//
// VALIDATES: no more passwords are checked than the budget holds.
// PREVENTS: a client that opens many connections checking one password on each.
func TestOverlappingPasswordsAreLimited(t *testing.T) {
	_, key := generateEd25519Signer(t)
	srv, log := newLoginServer(t, key)
	gate := authlimittest.NewGate(t)
	authlimittest.Overlap(t, gate, func() bool {
		backend := &gatedAuthenticator{gate: gate}
		ok, _ := srv.authenticatePasswordResult(t.Context(), backend, "alice", "wrong", limitedPeer)
		assert.False(t, ok)
		return !backend.asked
	})
	assert.Positive(t, log.count("code="+authlimit.CodeLoginLimited), "a limited login is logged under its code")
}

// TestLocalRefusalCountsWhileRemoteIsDown offers wrong passwords to a chain
// built here in the order the daemon uses: a stand-in for a remote server that
// does not answer, then the local user list, which holds no user and judges
// them. It drives neither the daemon's own chain builder nor a RADIUS client.
//
// VALIDATES: each one uses up budget, and the client is then limited.
// PREVENTS: unlimited guesses at local passwords while a remote server is down.
func TestLocalRefusalCountsWhileRemoteIsDown(t *testing.T) {
	_, key := generateEd25519Signer(t)
	srv, log := newLoginServer(t, key)
	chain := &aaa.ChainAuthenticator{Backends: []aaa.Authenticator{
		failingAuthenticator{func() error { return errors.New("radius: no answer") }},
		&authz.LocalAuthenticator{},
	}}
	for range authlimit.DefaultMaxFailures {
		ok, _ := srv.authenticatePasswordResult(t.Context(), chain, "alice", "wrong", limitedPeer)
		require.False(t, ok)
	}
	require.Zero(t, log.count("code="+authlimit.CodeLoginLimited), "the budget itself is not limited")

	next := &passwordCounter{accept: "right"}
	ok, _ := srv.authenticatePasswordResult(t.Context(), next, "alice", "right", limitedPeer)
	assert.False(t, ok, "the budget is spent")
	assert.Zero(t, next.asked, "a limited login checks no password")
	assert.Equal(t, 1, log.count("code="+authlimit.CodeLoginLimited))
}

// TestUnansweredPasswordsAreNotCounted offers passwords that no backend judges:
// the only one asked does not answer, or panics.
//
// VALIDATES: neither uses up the budget.
// PREVENTS: a login that nobody judged counted as a wrong password. A local
// user list that refuses it is a judgement: see
// TestLocalRefusalCountsWhileRemoteIsDown.
func TestUnansweredPasswordsAreNotCounted(t *testing.T) {
	_, key := generateEd25519Signer(t)
	for name, failure := range map[string]func() error{
		"error": func() error { return errors.New("radius: no answer") },
		"panic": func() error { panic("backend defect") },
	} {
		t.Run(name, func(t *testing.T) {
			srv, _ := newLoginServer(t, key)
			login := func() {
				defer func() { _ = recover() }()
				ok, _ := srv.authenticatePasswordResult(t.Context(), failingAuthenticator{failure}, "alice", "right", limitedPeer)
				assert.False(t, ok)
			}
			for range 2 * authlimit.DefaultMaxFailures {
				login()
			}
			ok, _ := srv.authenticatePasswordResult(t.Context(), &passwordCounter{accept: "right"}, "alice", "right", limitedPeer)
			assert.True(t, ok)
		})
	}
}

// TestLoginWithNothingHeldIsADefect completes a login no check was held for.
//
// VALIDATES: the line carries the code of a defect in Ze.
// PREVENTS: a defect logged under no doctor code.
func TestLoginWithNothingHeldIsADefect(t *testing.T) {
	_, key := generateEd25519Signer(t)
	srv, log := newLoginServer(t, key)
	srv.completeLogin(loginContext{values: map[any]any{}}, loginConn{}, loginMethodPublicKey, nil)
	require.Equal(t, 1, log.count("code="+diagnostic.CodeDoctorInternalDefect))
}
