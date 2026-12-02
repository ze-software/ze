// Design: docs/architecture/web-interface.md -- shared HTTP session store unit tests
// Related: store.go -- Store and ParseBasicAuth under test

package httpsession

import (
	"encoding/base64"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/aaa"
	"github.com/ze-software/ze/internal/component/config/loginservice"
)

type stubAuthorizer struct{ allow bool }

func (s stubAuthorizer) Authorize(_, _, _ string, _ bool) bool { return s.allow }

// TestStoreSessionLifecycleAndGenerationRevocation verifies shared HTTP session
// token generation, 24h TTL boundary, single-session-per-user replacement,
// token-scoped invalidation, local UserGeneration revocation, and per-request
// login-service re-evaluation for both local and remote sessions across
// serviceName values.
//
// VALIDATES: shared httpsession.Store contract for "web" and "looking-glass".
// PREVENTS: stale local or remote cookies surviving removal, password rotation,
// TTL expiry, or login-service set edits, or remote sessions consulting the
// local user list.
func TestStoreSessionLifecycleAndGenerationRevocation(t *testing.T) {
	const (
		serviceWeb = "web"
		serviceLG  = "looking-glass"
		cookieWeb  = "ze-session"
		cookieLG   = "ze-lg-session"
	)

	snap := loginservice.Snapshot()
	t.Cleanup(func() {
		loginservice.Restore(snap)
		aaa.SetAcceptedLoginSets(nil)
	})
	for _, entry := range []loginservice.Entry{
		{Name: serviceWeb, Owner: "internal/component/web", Description: "web test"},
		{Name: serviceLG, Owner: "internal/component/lg", Description: "lg test"},
	} {
		if !loginservice.Registered(entry.Name) {
			require.NoError(t, loginservice.Register(entry))
		}
	}

	t.Run("token entropy, cookieName, one session per user, and token-scoped invalidate", func(t *testing.T) {
		store := NewStore(cookieLG, serviceLG, nil)
		assert.Equal(t, cookieLG, store.CookieName())

		authzView := stubAuthorizer{allow: true}
		first, err := store.Create("alice", aaa.AuthResult{
			Authenticated: true,
			Profiles:      []string{"read-only"},
			Authorizer:    authzView,
		})
		require.NoError(t, err)
		require.NotNil(t, first)
		assert.Len(t, first.Token, 64)
		assert.Regexp(t, `^[0-9a-f]{64}$`, first.Token)
		assert.Equal(t, []string{"read-only"}, first.Profiles)
		assert.Equal(t, authzView, first.Authorizer)
		require.NotNil(t, store.Validate(first.Token))

		second, err := store.Create("alice", aaa.AuthResult{Authenticated: true})
		require.NoError(t, err)
		assert.NotEqual(t, first.Token, second.Token)
		assert.Nil(t, store.Validate(first.Token), "previous session must be invalidated on new login")
		require.NotNil(t, store.Validate(second.Token), "new session must be valid")

		// Invalidating the superseded session must leave the current session intact.
		store.Invalidate(first)
		assert.NotNil(t, store.Validate(second.Token))

		// Invalidating nil or an unknown session must be a safe no-op.
		store.Invalidate(nil)
		store.Invalidate(&Session{Username: "nobody", Token: "deadbeef"})
		assert.NotNil(t, store.Validate(second.Token))

		store.Invalidate(second)
		assert.Nil(t, store.Validate(second.Token))
	})

	t.Run("24h TTL boundary", func(t *testing.T) {
		base := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
		now := base
		store := NewStore(cookieWeb, serviceWeb, nil)
		store.now = func() time.Time { return now }

		session, err := store.Create("alice", aaa.AuthResult{Authenticated: true})
		require.NoError(t, err)

		// Last valid instant: now < created + 24h.
		now = base.Add(DefaultTTL - time.Nanosecond)
		require.NotNil(t, store.Validate(session.Token), "session must remain valid strictly before 24h")

		// First invalid instant: now == created + 24h.
		now = base.Add(DefaultTTL)
		assert.Nil(t, store.Validate(session.Token), "session must expire at exact 24h boundary")

		// Once invalidated, stepping clock back does not resurrect it.
		now = base.Add(time.Minute)
		assert.Nil(t, store.Validate(session.Token), "expired session must be removed from store")
	})

	t.Run("local user generation change, removal, and unreadable source", func(t *testing.T) {
		users := []aaa.UserCredential{
			{Name: "alice", UserGeneration: 1},
			{Name: "bob", UserGeneration: 1},
		}
		failRead := false
		store := NewStore(cookieLG, serviceLG, func() ([]aaa.UserCredential, error) {
			if failRead {
				return nil, errors.New("store unreadable")
			}
			return users, nil
		})

		aliceSess, err := store.Create("alice", aaa.AuthResult{
			Authenticated:  true,
			Source:         aaa.SourceLocal,
			UserGeneration: 1,
		})
		require.NoError(t, err)
		bobSess, err := store.Create("bob", aaa.AuthResult{
			Authenticated:  true,
			Source:         aaa.SourceLocal,
			UserGeneration: 1,
		})
		require.NoError(t, err)
		require.True(t, aliceSess.LocalAnchored)

		require.NotNil(t, store.Validate(aliceSess.Token))
		require.NotNil(t, store.Validate(bobSess.Token))

		// Rotate alice's generation; bob stays at generation 1.
		users = []aaa.UserCredential{
			{Name: "alice", UserGeneration: 2},
			{Name: "bob", UserGeneration: 1},
		}
		assert.Nil(t, store.Validate(aliceSess.Token), "generation rotation must revoke alice's cookie")
		assert.NotNil(t, store.Validate(bobSess.Token), "bob's unchanged generation must survive")

		// Remove bob from local users.
		users = []aaa.UserCredential{{Name: "alice", UserGeneration: 2}}
		assert.Nil(t, store.Validate(bobSess.Token), "removing local user must revoke cookie")

		// Unreadable local user source fails closed.
		aliceNew, err := store.Create("alice", aaa.AuthResult{
			Authenticated:  true,
			Source:         aaa.SourceLocal,
			UserGeneration: 2,
		})
		require.NoError(t, err)
		failRead = true
		assert.Nil(t, store.Validate(aliceNew.Token), "unreadable local user source must fail closed")

		// Nil local user source refuses locally anchored sessions.
		nilSourceStore := NewStore(cookieLG, serviceLG, nil)
		localNoSource, err := nilSourceStore.Create("alice", aaa.AuthResult{
			Authenticated:  true,
			Source:         aaa.SourceLocal,
			UserGeneration: 1,
		})
		require.NoError(t, err)
		assert.Nil(t, nilSourceStore.Validate(localNoSource.Token), "nil localUsers must refuse local session")
	})

	t.Run("per-request login-service check for local and remote sessions", func(t *testing.T) {
		const (
			localSet  = "lg-local-set"
			remoteSet = "lg-remote-set"
		)
		aaa.SetAcceptedLoginSets(map[string][]string{
			localSet:  {serviceLG, serviceWeb},
			remoteSet: {serviceLG},
		})

		localReads := 0
		users := []aaa.UserCredential{
			{Name: "alice", LoginSet: localSet, UserGeneration: 7},
			{
				Name:           "admin-recovery",
				Profiles:       []string{aaa.ReservedRecoveryProfile},
				LoginSet:       remoteSet,
				UserGeneration: 9,
			},
		}
		store := NewStore(cookieLG, serviceLG, func() ([]aaa.UserCredential, error) {
			localReads++
			return users, nil
		})

		localSess, err := store.Create("alice", aaa.AuthResult{
			Authenticated:  true,
			Source:         aaa.SourceLocal,
			LoginSet:       localSet,
			UserGeneration: 7,
		})
		require.NoError(t, err)

		remoteSess, err := store.Create("radius-op", aaa.AuthResult{
			Authenticated: true,
			Source:        "radius",
			LoginSet:      remoteSet,
		})
		require.NoError(t, err)

		recoverySess, err := store.Create("admin-recovery", aaa.AuthResult{
			Authenticated:  true,
			Source:         aaa.SourceLocal,
			Profiles:       []string{aaa.ReservedRecoveryProfile},
			LoginSet:       remoteSet,
			UserGeneration: 9,
		})
		require.NoError(t, err)
		assert.True(t, recoverySess.IsRecovery)

		remoteSpoof, err := store.Create("spoof-op", aaa.AuthResult{
			Authenticated: true,
			Source:        "tacacs",
			Profiles:      []string{aaa.ReservedRecoveryProfile},
			LoginSet:      remoteSet,
		})
		require.NoError(t, err)
		assert.False(t, remoteSpoof.IsRecovery, "remote session must never be marked IsRecovery")

		// Remote session validates without reading localUsers.
		readsBefore := localReads
		require.NotNil(t, store.Validate(remoteSess.Token))
		assert.Equal(t, readsBefore, localReads, "remote session validation must never consult localUsers")

		// Local session validates while looking-glass is in localSet.
		require.NotNil(t, store.Validate(localSess.Token))
		require.NotNil(t, store.Validate(recoverySess.Token))

		// Remove looking-glass from both sets without changing UserGeneration.
		aaa.SetAcceptedLoginSets(map[string][]string{
			localSet:  {serviceWeb},
			remoteSet: {serviceWeb},
		})

		assert.Nil(t, store.Validate(localSess.Token),
			"local session must be revoked when looking-glass is removed from login-service set")

		readsBeforeRemoteRevoke := localReads
		assert.Nil(t, store.Validate(remoteSess.Token),
			"remote session must be revoked when looking-glass is removed from login-service set")
		assert.Equal(t, readsBeforeRemoteRevoke, localReads,
			"remote session revocation must never consult localUsers")

		assert.NotNil(t, store.Validate(recoverySess.Token),
			"local recovery session must bypass login-service exclusion")
		assert.Nil(t, store.Validate(remoteSpoof.Token),
			"remote session spoofing ReservedRecoveryProfile must not bypass login-service exclusion")
	})
}

// TestParseBasicAuth verifies HTTP Basic Auth header parsing across valid,
// case-insensitive, malformed, and missing inputs.
//
// VALIDATES: ParseBasicAuth contract shared by web UI and looking glass.
// PREVENTS: rejecting valid case-insensitive Basic credentials or accepting
// malformed headers without a colon delimiter.
func TestParseBasicAuth(t *testing.T) {
	encode := func(v string) string {
		return base64.StdEncoding.EncodeToString([]byte(v))
	}

	user, pass, ok := ParseBasicAuth(nil)
	assert.False(t, ok)
	assert.Empty(t, user)
	assert.Empty(t, pass)

	cases := []struct {
		name     string
		header   string
		wantUser string
		wantPass string
		wantOK   bool
	}{
		{
			name:     "standard basic credentials",
			header:   "Basic " + encode("alice:s3cret"),
			wantUser: "alice",
			wantPass: "s3cret",
			wantOK:   true,
		},
		{
			name:     "case-insensitive scheme",
			header:   "basic " + encode("bob:p@ss:with:colons"),
			wantUser: "bob",
			wantPass: "p@ss:with:colons",
			wantOK:   true,
		},
		{
			name:     "empty password with colon",
			header:   "BASIC " + encode("carol:"),
			wantUser: "carol",
			wantPass: "",
			wantOK:   true,
		},
		{
			name:   "missing header",
			header: "",
			wantOK: false,
		},
		{
			name:   "bearer scheme rejected",
			header: "Bearer " + encode("alice:s3cret"),
			wantOK: false,
		},
		{
			name:   "short header rejected",
			header: "Basic",
			wantOK: false,
		},
		{
			name:   "invalid base64 rejected",
			header: "Basic !!!not-base64!!!",
			wantOK: false,
		},
		{
			name:   "decoded payload without colon rejected",
			header: "Basic " + encode("aliceonly"),
			wantOK: false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", http.NoBody)
			if tc.header != "" {
				req.Header.Set("Authorization", tc.header)
			}
			gotUser, gotPass, gotOK := ParseBasicAuth(req)
			assert.Equal(t, tc.wantOK, gotOK)
			assert.Equal(t, tc.wantUser, gotUser)
			assert.Equal(t, tc.wantPass, gotPass)
		})
	}
}
