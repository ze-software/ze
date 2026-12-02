// Design: docs/architecture/api/architecture.md -- shared configuration write authorization tests
// Related: config_auth.go -- AuthorizeConfigWrite under test

package api

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin"
)

type recordingConfigAuthorizer struct {
	denied []string
	calls  []configAuthCall
}

type configAuthCall struct {
	username   string
	remoteAddr string
	command    string
	isReadOnly bool
}

func (r *recordingConfigAuthorizer) Authorize(username, remoteAddr, command string, isReadOnly bool) bool {
	r.calls = append(r.calls, configAuthCall{
		username:   username,
		remoteAddr: remoteAddr,
		command:    command,
		isReadOnly: isReadOnly,
	})
	return !slices.Contains(r.denied, command)
}

// TestConfigWriteDecisionSharedByGRPCAndGNMI verifies that AuthorizeConfigWrite
// enforces ReadOnly before consulting the authorizer, checks every
// plugin.ConfigAuth* operation passed to it with isReadOnly=false, fails closed
// on empty operation lists, and preserves nil-authorizer single-admin behavior.
//
// VALIDATES: AC-3, AC-7 -- shared AuthorizeConfigWrite enforces ReadOnly and
// every plugin.ConfigAuth* permission consistently for gRPC and gNMI.
// PREVENTS: gRPC and gNMI diverging on read-only rejection or skipping any
// required config mutation permission in multi-operation requests.
func TestConfigWriteDecisionSharedByGRPCAndGNMI(t *testing.T) {
	t.Run("read-only caller always denied without consulting authorizer", func(t *testing.T) {
		authz := &recordingConfigAuthorizer{}
		caller := CallerIdentity{
			Username:   "readonly-op",
			RemoteAddr: "127.0.0.1:50000",
			ReadOnly:   true,
			Authorizer: authz,
		}
		err := AuthorizeConfigWrite(caller, plugin.ConfigAuthEdit, plugin.ConfigAuthSet, plugin.ConfigAuthCommit)
		require.Error(t, err)
		assert.ErrorIs(t, err, errReadOnlyCaller)
		assert.Empty(t, authz.calls, "read-only caller must be rejected before calling authorizer")
	})

	t.Run("empty command list or blank command fails closed", func(t *testing.T) {
		caller := CallerIdentity{Username: "admin", RemoteAddr: "127.0.0.1:50000"}
		assert.ErrorIs(t, AuthorizeConfigWrite(caller), errConfigWriteDenied)
		assert.ErrorIs(t, AuthorizeConfigWrite(caller, plugin.ConfigAuthEdit, ""), errConfigWriteDenied)
	})

	t.Run("nil authorizer allows non-read-only caller for valid commands", func(t *testing.T) {
		caller := CallerIdentity{Username: "admin", RemoteAddr: "127.0.0.1:50000"}
		assert.NoError(t, AuthorizeConfigWrite(caller, plugin.ConfigAuthEdit, plugin.ConfigAuthSet, plugin.ConfigAuthCommit))
	})

	t.Run("checks every plugin.ConfigAuth* permission with isReadOnly=false", func(t *testing.T) {
		allPerms := plugin.ConfigAuthStrings()
		require.NotEmpty(t, allPerms)

		authz := &recordingConfigAuthorizer{}
		caller := CallerIdentity{
			Username:   "alice",
			RemoteAddr: "198.51.100.7:44321",
			Authorizer: authz,
		}
		require.NoError(t, AuthorizeConfigWrite(caller, allPerms...))
		require.Len(t, authz.calls, len(allPerms))
		for i, perm := range allPerms {
			assert.Equal(t, "alice", authz.calls[i].username)
			assert.Equal(t, "198.51.100.7:44321", authz.calls[i].remoteAddr)
			assert.Equal(t, perm, authz.calls[i].command)
			assert.False(t, authz.calls[i].isReadOnly, "config writes must never authorize with isReadOnly=true")
		}
	})

	t.Run("denies multi-op gNMI Set when any required permission is denied", func(t *testing.T) {
		required := []string{
			plugin.ConfigAuthEdit,
			plugin.ConfigAuthSet,
			plugin.ConfigAuthDelete,
			plugin.ConfigAuthCommit,
		}
		for _, deniedPerm := range required {
			authz := &recordingConfigAuthorizer{denied: []string{deniedPerm}}
			caller := CallerIdentity{
				Username:   "limited-op",
				RemoteAddr: "198.51.100.8:44322",
				Authorizer: authz,
			}
			err := AuthorizeConfigWrite(caller, required...)
			assert.ErrorIs(t, err, errConfigWriteDenied, "denying %q must fail AuthorizeConfigWrite", deniedPerm)
		}
	})
}
