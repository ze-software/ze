package sourceaccess

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestForceDoesNotBypassCheckCommitLockout verifies that Force on CommitOrigin
// never bypasses CheckCommitLockout for direct management ACL lockouts, while
// Confirmed and LocalVerified continue to permit them, and ToVerifyOrigin
// projects RemoteAddr, Force, and SessionRoute accurately.
//
// VALIDATES: AC-5 and R-3 — Force is strictly separate from Confirmed.
// PREVENTS: A force flag disabling direct management access lockout protection.
func TestForceDoesNotBypassCheckCommitLockout(t *testing.T) {
	t.Parallel()

	cand := map[string]any{
		"environment": map[string]any{
			"ssh": map[string]any{
				"allow-from": []any{"192.0.2.1"},
			},
		},
	}

	route := &rpc.SessionRoute{
		EgressInterface: "eth0",
		VRF:             "mgmt",
		RoutePrefix:     "198.51.100.0/24",
		RouteProtocol:   "bgp",
		NextHop:         "192.0.2.254",
	}

	forcedOrigin := RemoteCommitOrigin(SurfaceSSH, "alice", "198.51.100.7:52000", false, true).
		WithForce(true).
		WithSessionRoute(route)

	err := CheckCommitLockout(forcedOrigin, nil, cand)
	require.Error(t, err, "force MUST NOT bypass CheckCommitLockout")
	assert.Contains(t, err.Error(), "198.51.100.7")
	assert.Contains(t, err.Error(), "commit confirmed")

	confirmedOrigin := forcedOrigin.WithConfirmed(true)
	require.NoError(t, CheckCommitLockout(confirmedOrigin, nil, cand))

	localOrigin := LocalCommitOrigin().WithForce(false)
	require.NoError(t, CheckCommitLockout(localOrigin, nil, cand))

	vo := forcedOrigin.ToVerifyOrigin()
	require.NotNil(t, vo)
	assert.Equal(t, "ssh", vo.Surface)
	assert.Equal(t, "198.51.100.7", vo.RemoteAddr)
	assert.True(t, vo.SupportsConfirm)
	assert.True(t, vo.Force)
	assert.False(t, vo.Confirmed)
	assert.False(t, vo.LocalVerified)
	require.NotNil(t, vo.SessionRoute)
	assert.Equal(t, *route, *vo.SessionRoute)

	// Mutating the caller's route after projection must not affect vo.
	route.NextHop = "192.0.2.99"
	assert.Equal(t, "192.0.2.254", vo.SessionRoute.NextHop)

	// Confirmed without SupportsConfirm (no automatic rollback window) MUST NOT
	// bypass CheckCommitLockout and MUST project Confirmed=false to plugins.
	unsupportedConfirm := RemoteCommitOrigin(SurfaceSSH, "alice", "198.51.100.7:44000", true, false)
	err = CheckCommitLockout(unsupportedConfirm, nil, cand)
	require.Error(t, err, "confirmed without SupportsConfirm MUST NOT bypass CheckCommitLockout")
	assert.Contains(t, err.Error(), "198.51.100.7")
	assert.Contains(t, err.Error(), "commit confirmed")
	assert.False(t, unsupportedConfirm.ToVerifyOrigin().Confirmed)
}
