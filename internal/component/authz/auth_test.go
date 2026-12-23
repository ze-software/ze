package authz

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/bcrypt"

	"github.com/ze-software/ze/internal/component/aaa"
)

// fakeBackend is a test Authenticator that returns configurable results.
type fakeBackend struct {
	result AuthResult
	err    error
	called bool
}

func (f *fakeBackend) Authenticate(AuthRequest) (AuthResult, error) {
	f.called = true
	return f.result, f.err
}

// VALIDATES: Authenticator interface exists and LocalAuthenticator implements it.
// PREVENTS: interface drift or missing method.
func TestAuthenticatorInterface(t *testing.T) {
	var _ Authenticator = (*LocalAuthenticator)(nil)
	var _ Authenticator = (*ChainAuthenticator)(nil)
}

// VALIDATES: AC-5 -- LocalAuthenticator wraps existing bcrypt logic unchanged.
// PREVENTS: regression in local auth after interface extraction.
func TestLocalAuthenticatorCompat(t *testing.T) {
	hash, err := bcrypt.GenerateFromPassword([]byte("secret"), bcrypt.MinCost)
	require.NoError(t, err)

	local := &LocalAuthenticator{
		Users: []UserConfig{
			{Name: "admin", Hash: string(hash), Profiles: []string{"admin"}},
		},
	}

	// Correct password succeeds.
	result, err := local.Authenticate(AuthRequest{Username: "admin", Password: "secret"})
	assert.NoError(t, err)
	assert.True(t, result.Authenticated)
	assert.Equal(t, "local", result.Source)
	assert.Equal(t, []string{"admin"}, result.Profiles)

	// Wrong password returns ErrAuthRejected.
	result, err = local.Authenticate(AuthRequest{Username: "admin", Password: "wrong"})
	assert.ErrorIs(t, err, ErrAuthRejected)
	assert.False(t, result.Authenticated)

	// Unknown user returns ErrAuthRejected.
	result, err = local.Authenticate(AuthRequest{Username: "nobody", Password: "secret"})
	assert.ErrorIs(t, err, ErrAuthRejected)
	assert.False(t, result.Authenticated)

	// Empty username returns ErrAuthRejected.
	result, err = local.Authenticate(AuthRequest{Username: "", Password: "secret"})
	assert.ErrorIs(t, err, ErrAuthRejected)
	assert.False(t, result.Authenticated)
}

// VALIDATES: ChainAuthenticator tries backends in order, first success wins.
// PREVENTS: chain skipping backends or returning wrong result.
func TestChainAuthenticator(t *testing.T) {
	first := &fakeBackend{
		result: AuthResult{Authenticated: true, Source: "first", Profiles: []string{"admin"}},
	}
	second := &fakeBackend{
		result: AuthResult{Authenticated: true, Source: "second"},
	}

	chain := &ChainAuthenticator{Backends: []Authenticator{first, second}}
	result, err := chain.Authenticate(AuthRequest{Username: "user", Password: "pass"})

	assert.NoError(t, err)
	assert.True(t, result.Authenticated)
	assert.Equal(t, "first", result.Source)
	assert.True(t, first.called)
	assert.False(t, second.called, "second backend should not be called when first succeeds")
}

// VALIDATES: ChainAuthenticator falls through on connection error.
// PREVENTS: chain stopping on infrastructure failure instead of trying next.
func TestChainFallback(t *testing.T) {
	failing := &fakeBackend{
		err: fmt.Errorf("connection refused"),
	}
	local := &fakeBackend{
		result: AuthResult{Authenticated: true, Source: "local", Profiles: []string{"admin"}},
	}

	chain := &ChainAuthenticator{Backends: []Authenticator{failing, local}}
	result, err := chain.Authenticate(AuthRequest{Username: "user", Password: "pass"})

	assert.NoError(t, err)
	assert.True(t, result.Authenticated)
	assert.Equal(t, "local", result.Source)
	assert.True(t, failing.called)
	assert.True(t, local.called)
}

// VALIDATES: ChainAuthenticator returns error when all backends fail.
// PREVENTS: silent auth success when no backend can authenticate.
func TestChainAllFail(t *testing.T) {
	first := &fakeBackend{err: fmt.Errorf("server down")}
	second := &fakeBackend{err: fmt.Errorf("server unreachable")}

	chain := &ChainAuthenticator{Backends: []Authenticator{first, second}}
	result, err := chain.Authenticate(AuthRequest{Username: "user", Password: "pass"})

	assert.Error(t, err)
	assert.False(t, result.Authenticated)
	assert.True(t, first.called)
	assert.True(t, second.called)
}

// VALIDATES: AC-2 -- explicit rejection stops the chain immediately.
// PREVENTS: TACACS+ wrong-password falling through to local auth.
func TestChainRejectNoFallback(t *testing.T) {
	tacacs := &fakeBackend{
		result: AuthResult{Source: "tacacs"},
		err:    ErrAuthRejected,
	}
	local := &fakeBackend{
		result: AuthResult{Authenticated: true, Source: "local"},
	}

	chain := &ChainAuthenticator{Backends: []Authenticator{tacacs, local}}
	result, err := chain.Authenticate(AuthRequest{Username: "user", Password: "wrongpass"})

	assert.ErrorIs(t, err, ErrAuthRejected)
	assert.False(t, result.Authenticated)
	assert.Equal(t, "tacacs", result.Source)
	assert.True(t, tacacs.called)
	assert.False(t, local.called, "local MUST NOT be tried after explicit rejection")
}

// VALIDATES: ChainAuthenticator with no backends returns error.
// PREVENTS: nil pointer or silent pass with empty chain.
func TestChainNoBackends(t *testing.T) {
	chain := &ChainAuthenticator{}
	result, err := chain.Authenticate(AuthRequest{Username: "user", Password: "pass"})

	assert.Error(t, err)
	assert.False(t, result.Authenticated)
}

// VALIDATES: ChainAuthenticator wraps last error.
// PREVENTS: losing error context from failing backends.
func TestChainWrapsLastError(t *testing.T) {
	connErr := fmt.Errorf("connection refused")
	first := &fakeBackend{err: connErr}

	chain := &ChainAuthenticator{Backends: []Authenticator{first}}
	_, err := chain.Authenticate(AuthRequest{Username: "user", Password: "pass"})

	assert.Error(t, err)
	assert.True(t, errors.Is(err, connErr), "should wrap the connection error")
}

// VALIDATES: AC-3 — correct password passes bcrypt validation.
// PREVENTS: accepting wrong passwords or broken hash comparison.

func TestCheckPassword(t *testing.T) {
	hash, err := bcrypt.GenerateFromPassword([]byte("secret123"), bcrypt.DefaultCost)
	if err != nil {
		t.Fatalf("generate hash: %v", err)
	}

	// Plaintext succeeds regardless of transport (both local and remote).
	assert.True(t, CheckPassword(string(hash), "secret123", true), "correct password should pass (local)")
	assert.True(t, CheckPassword(string(hash), "secret123", false), "correct password should pass (remote)")
}

func TestCheckPasswordWrongPassword(t *testing.T) {
	hash, err := bcrypt.GenerateFromPassword([]byte("secret123"), bcrypt.DefaultCost)
	if err != nil {
		t.Fatalf("generate hash: %v", err)
	}

	assert.False(t, CheckPassword(string(hash), "wrong", true), "wrong password should fail")
}

func TestCheckPasswordEmptyHash(t *testing.T) {
	assert.False(t, CheckPassword("", "secret123", true), "empty hash should fail")
}

func TestCheckPasswordEmptyPassword(t *testing.T) {
	hash, err := bcrypt.GenerateFromPassword([]byte("secret123"), bcrypt.DefaultCost)
	if err != nil {
		t.Fatalf("generate hash: %v", err)
	}

	assert.False(t, CheckPassword(string(hash), "", true), "empty password should fail")
}

func TestAuthenticateUser(t *testing.T) {
	hash, err := bcrypt.GenerateFromPassword([]byte("admin-pass"), bcrypt.DefaultCost)
	if err != nil {
		t.Fatalf("generate hash: %v", err)
	}

	users := []UserConfig{
		{Name: "admin", Hash: string(hash)},
		{Name: "operator", Hash: "invalid-not-bcrypt"},
	}

	tests := []struct {
		name     string
		username string
		password string
		want     bool
	}{
		{"valid user and password", "admin", "admin-pass", true},
		{"valid user wrong password", "admin", "wrong", false},
		{"unknown user", "nobody", "admin-pass", false},
		{"user with invalid hash", "operator", "anything", false},
		{"empty username", "", "admin-pass", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Plaintext path; local flag false (remote) still authenticates plaintext.
			got := authenticateUser(users, tt.username, tt.password, false)
			assert.Equal(t, tt.want, got)
		})
	}
}

// VALIDATES: Bug 1 — reject all auth when no users configured.
// PREVENTS: unauthenticated SSH access when authentication block is omitted.
func TestAuthenticateUserNoUsersRejectsAll(t *testing.T) {
	var users []UserConfig // no users configured
	assert.False(t, authenticateUser(users, "admin", "password", true), "should reject when no users configured")
	assert.False(t, authenticateUser(users, "root", "root", true), "should reject any credentials")
	assert.False(t, authenticateUser(users, "", "", true), "should reject empty credentials")
}

// VALIDATES: hash-as-token — sending the bcrypt hash itself authenticates.
// PREVENTS: ze cli unable to authenticate when zefs stores bcrypt hash.
func TestCheckPasswordHashAsToken(t *testing.T) {
	hash, err := bcrypt.GenerateFromPassword([]byte("secret123"), bcrypt.DefaultCost)
	if err != nil {
		t.Fatalf("generate hash: %v", err)
	}

	// Sending the hash itself succeeds over a local transport (constant-time comparison).
	assert.True(t, CheckPassword(string(hash), string(hash), true), "hash-as-token should pass when local")
}

// VALIDATES: AC-1 — the stored bcrypt hash is NOT a credential over a remote
// transport; plaintext still authenticates.
// PREVENTS: a leaked config backup being replayed as a password from another machine.
func TestCheckPasswordRejectsHashOverRemote(t *testing.T) {
	hash, err := bcrypt.GenerateFromPassword([]byte("secret123"), bcrypt.DefaultCost)
	require.NoError(t, err)

	// Remote (allowHashToken=false): the hash-as-token branch is off.
	assert.False(t, CheckPassword(string(hash), string(hash), false),
		"hash-as-token MUST be rejected over a remote transport")
	// Plaintext still works over the same remote transport.
	assert.True(t, CheckPassword(string(hash), "secret123", false),
		"plaintext password MUST still authenticate over a remote transport")
}

// VALIDATES: AC-2 — the local CLI presenting the zefs hash over loopback still works.
// PREVENTS: breaking the on-box operator CLI login.
func TestCheckPasswordAcceptsHashOverLocal(t *testing.T) {
	hash, err := bcrypt.GenerateFromPassword([]byte("secret123"), bcrypt.DefaultCost)
	require.NoError(t, err)

	assert.True(t, CheckPassword(string(hash), string(hash), true),
		"hash-as-token MUST be accepted over a local transport")
	assert.True(t, CheckPassword(string(hash), "secret123", true),
		"plaintext also authenticates over a local transport")
}

// VALIDATES: fail-closed default — an AuthRequest with a zero-value Local field
// (the state for web/API and any caller that forgets to set it) rejects
// hash-as-token while still accepting the plaintext password.
// PREVENTS: a future surface fail-open by omission.
func TestAuthenticateDefaultsToRemote(t *testing.T) {
	hash, err := bcrypt.GenerateFromPassword([]byte("secret123"), bcrypt.DefaultCost)
	require.NoError(t, err)

	local := &LocalAuthenticator{
		Users: []UserConfig{{Name: "admin", Hash: string(hash), Profiles: []string{"admin"}}},
	}

	// Zero-value request (Local unset => remote): hash-as-token rejected.
	result, err := local.Authenticate(AuthRequest{Username: "admin", Password: string(hash)})
	assert.ErrorIs(t, err, ErrAuthRejected, "hash-as-token must be rejected when Local is unset")
	assert.False(t, result.Authenticated)

	// Same zero-value request with the real plaintext still authenticates.
	result, err = local.Authenticate(AuthRequest{Username: "admin", Password: "secret123"})
	assert.NoError(t, err)
	assert.True(t, result.Authenticated)
	assert.Equal(t, []string{"admin"}, result.Profiles)

	// Explicit Local=true accepts the hash-as-token (the loopback CLI path).
	result, err = local.Authenticate(AuthRequest{Username: "admin", Password: string(hash), Local: true})
	assert.NoError(t, err)
	assert.True(t, result.Authenticated)
}

// VALIDATES: duplicate user entries — auth tries all matching entries.
// PREVENTS: zefs user shadowed by config user with different hash.
func TestAuthenticateUserDuplicateEntries(t *testing.T) {
	hash1, err := bcrypt.GenerateFromPassword([]byte("pass"), bcrypt.MinCost)
	if err != nil {
		t.Fatalf("generate hash1: %v", err)
	}
	hash2, err := bcrypt.GenerateFromPassword([]byte("pass"), bcrypt.MinCost)
	if err != nil {
		t.Fatalf("generate hash2: %v", err)
	}
	// hash1 != hash2 (different salts) but both verify "pass".
	assert.NotEqual(t, string(hash1), string(hash2), "sanity: different salts produce different hashes")

	// User appears twice (zefs entry + config entry).
	users := []UserConfig{
		{Name: "admin", Hash: string(hash1)}, // zefs entry
		{Name: "admin", Hash: string(hash2)}, // config entry
	}

	// Sending hash1 as token should match the first entry (local transport).
	assert.True(t, authenticateUser(users, "admin", string(hash1), true), "hash1 as token should match first entry")

	// Sending hash2 as token should match the second entry (local transport).
	assert.True(t, authenticateUser(users, "admin", string(hash2), true), "hash2 as token should match second entry")

	// Plaintext should match via bcrypt on either entry.
	assert.True(t, authenticateUser(users, "admin", "pass", true), "plaintext should match via bcrypt")
}

// TestAuthenticateUserTimingSafe smoke-checks that known and unknown users
// both perform costly bcrypt work on rejected plaintext credentials.
func TestAuthenticateUserTimingSafe(t *testing.T) {
	hash, err := bcrypt.GenerateFromPassword([]byte("secret"), bcrypt.DefaultCost)
	if err != nil {
		t.Fatalf("generate hash: %v", err)
	}

	users := []UserConfig{
		{Name: "admin", Hash: string(hash)},
	}

	// An unknown user must still perform the default-cost bcrypt comparison.
	start := time.Now()
	authenticateUser(users, "nonexistent", "anypassword", false)
	unknownDuration := time.Since(start)

	// Time a known user auth attempt with wrong password.
	start = time.Now()
	authenticateUser(users, "admin", "wrongpassword", false)
	knownDuration := time.Since(start)

	// Both attempts use the default work factor, including the dummy hash.
	// This is a timing smoke check, not a proof of equal response times.
	const minBcryptTime = 1 * time.Millisecond
	assert.Greater(t, unknownDuration, minBcryptTime,
		"unknown user should still invoke bcrypt (took %v)", unknownDuration)
	assert.Greater(t, knownDuration, minBcryptTime,
		"known user wrong password should invoke bcrypt (took %v)", knownDuration)
}

// VALIDATES: UsersFunc is consulted on EVERY call, so a credential list that
// changes under a running process changes what authenticates.
// PREVENTS: the snapshot defect. A LocalAuthenticator built once at daemon
// startup kept accepting a user the operator had deleted and reloaded, because
// the list it held could not change.
func TestLocalAuthenticatorUsersFuncIsReadPerCall(t *testing.T) {
	hash, err := bcrypt.GenerateFromPassword([]byte("alicepw"), bcrypt.MinCost)
	require.NoError(t, err)
	current := []UserConfig{{Name: "alice", Hash: string(hash)}}

	auth := &LocalAuthenticator{UsersFunc: func() ([]UserConfig, error) { return current, nil }}

	res, aerr := auth.Authenticate(AuthRequest{Username: "alice", Password: "alicepw"})
	require.NoError(t, aerr)
	assert.True(t, res.Authenticated)

	current = nil

	_, aerr = auth.Authenticate(AuthRequest{Username: "alice", Password: "alicepw"})
	require.ErrorIs(t, aerr, ErrAuthRejected,
		"a credential the current list no longer holds must not authenticate")
}

// VALIDATES: HasUsers follows the live list: false when it is empty or cannot be
// read, true when it names a user.
// PREVENTS: an empty local list counting as a login method while every RADIUS or
// TACACS+ server is down, which would refuse every login unasked.
func TestLocalAuthenticatorHasUsers(t *testing.T) {
	var current []UserConfig
	var readErr error
	var auth aaa.UserListAuthenticator = &LocalAuthenticator{
		UsersFunc: func() ([]UserConfig, error) { return current, readErr },
	}
	assert.False(t, auth.HasUsers())
	current = []UserConfig{{Name: "alice"}}
	assert.True(t, auth.HasUsers())
	readErr = assert.AnError
	assert.False(t, auth.HasUsers())
}

// VALIDATES: UsersFunc replaces Users rather than adding to it.
// PREVENTS: a snapshot surviving beside the live reader and re-admitting exactly
// the users the live reader was added to exclude.
func TestLocalAuthenticatorUsersFuncReplacesUsers(t *testing.T) {
	hash, err := bcrypt.GenerateFromPassword([]byte("stalepw"), bcrypt.MinCost)
	require.NoError(t, err)

	auth := &LocalAuthenticator{
		Users:     []UserConfig{{Name: "stale", Hash: string(hash)}},
		UsersFunc: func() ([]UserConfig, error) { return nil, nil },
	}

	_, aerr := auth.Authenticate(AuthRequest{Username: "stale", Password: "stalepw"})
	require.ErrorIs(t, aerr, ErrAuthRejected, "the snapshot must not be consulted when a live reader is set")
}

// VALIDATES: a UsersFunc error denies AND reports its cause.
// PREVENTS: an unreadable credential list reading as an empty one, which would
// refuse every login while claiming the password was simply wrong.
func TestLocalAuthenticatorUsersFuncErrorFailsClosed(t *testing.T) {
	auth := &LocalAuthenticator{
		UsersFunc: func() ([]UserConfig, error) { return nil, errors.New("credential store unavailable") },
	}

	res, err := auth.Authenticate(AuthRequest{Username: "alice", Password: "alicepw"})
	require.Error(t, err)
	assert.False(t, res.Authenticated)
	assert.ErrorContains(t, err, "credential store unavailable",
		"the caller must be able to tell a broken read from a wrong password")
}

// VALIDATES: every return path of LocalAuthenticator.Authenticate names the
// local backend on AuthResult.Source.
// PREVENTS: the web session store mistaking a local grant for a remote one. It
// anchors a session on this field, and an empty Source reads as NOT local, so a
// silent return path here would leave a locally-authenticated operator
// un-revocable for the whole session TTL.
func TestLocalAuthenticatorAlwaysNamesItsSource(t *testing.T) {
	hash, err := bcrypt.GenerateFromPassword([]byte("alicepw"), bcrypt.MinCost)
	require.NoError(t, err)
	live := &LocalAuthenticator{Users: []UserConfig{{Name: "alice", Hash: string(hash)}}}
	broken := &LocalAuthenticator{
		UsersFunc: func() ([]UserConfig, error) { return nil, errors.New("unreadable") },
	}

	cases := []struct {
		name string
		auth *LocalAuthenticator
		req  AuthRequest
	}{
		{"accepted", live, AuthRequest{Username: "alice", Password: "alicepw"}},
		{"wrong password", live, AuthRequest{Username: "alice", Password: "nope"}},
		{"unknown user", live, AuthRequest{Username: "ghost", Password: "nope"}},
		{"empty username", live, AuthRequest{Password: "nope"}},
		{"unreadable list", broken, AuthRequest{Username: "alice", Password: "alicepw"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			res, _ := c.auth.Authenticate(c.req)
			assert.Equal(t, aaa.SourceLocal, res.Source,
				"the backend that answered must say so, on every path")
		})
	}
}

// VALIDATES: the local backend registers under the same name it reports.
// PREVENTS: the registry and AuthResult.Source drifting apart, which would make
// a caller that recognizes one fail to recognize the other.
func TestLocalBackendNameMatchesTheSourceItReports(t *testing.T) {
	hash, err := bcrypt.GenerateFromPassword([]byte("alicepw"), bcrypt.MinCost)
	require.NoError(t, err)

	res, _ := (&LocalAuthenticator{Users: []UserConfig{{Name: "alice", Hash: string(hash)}}}).Authenticate(
		AuthRequest{Username: "alice", Password: "alicepw"})

	assert.Equal(t, localBackend{}.Name(), res.Source)
}
