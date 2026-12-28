// Design: docs/architecture/plugin/rib-storage-design.md -- retained selected output
// Related: rib_advertise_capture.go -- matches decides whether a mark is a new route
package rib

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/family"
)

// TestGracefulRestartMarkLeavesTheSelectedOutput drives the real mark-stale
// command through the levels of a source that is lost.
//
// VALIDATES: a mark of the ordinary graceful restart period (level 1) publishes
// no selected revision, and the long-lived mark (level 2) publishes one, from
// level 1 as well as from level 0.
// PREVENTS: every neighbor getting an identical UPDATE for every route of a
// source whose session drops.
func TestGracefulRestartMarkLeavesTheSelectedOutput(t *testing.T) {
	r, peer := advertiseCaptureRIB(t)
	fam := family.IPv4Unicast
	raw := ipv4Prefix(24, 198, 18, 75)
	advertiseCapturePath(t, r, advertiseCaptureOwner, fam, raw, unicastAttrs(peer.As4(), 30, 100), 100, 1001)
	_, changed := r.checkBestPathChange(fam, raw, false, nil)
	require.True(t, changed)
	fresh, err := r.advertiseSnapshot()
	require.NoError(t, err)
	require.Len(t, fresh, 1)

	mark := func(level string) advertiseRoute {
		t.Helper()
		status, _, markErr := r.markStaleCommand([]string{peer.String(), "0", level})
		require.NoError(t, markErr)
		require.Equal(t, statusDone, status)
		current, snapErr := r.advertiseSnapshot()
		require.NoError(t, snapErr)
		require.Len(t, current, 1)
		return current[0]
	}
	require.Equal(t, fresh[0].revision, mark("1").revision, "an ordinary graceful restart mark sends nothing")
	longLived := mark("2")
	require.Greater(t, longLived.revision, fresh[0].revision, "a long-lived mark is a new treatment")
	require.Equal(t, uint8(2), longLived.staleLevel)
}
