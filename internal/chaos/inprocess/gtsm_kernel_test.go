// Design: docs/architecture/chaos-web-dashboard.md -- an in-process run changes nothing on the host
// Overview: runner.go -- Run, which keeps the reactor off the kernel

package inprocess

import (
	"context"
	"net/netip"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/chaos/scenario"
	"github.com/ze-software/ze/internal/component/gtsm"
)

// TestInProcessRunPublishesNoGTSMState runs one simulated peer to the end.
//
// VALIDATES: no part of the run asked the gtsm component for kernel state.
// PREVENTS: `le chaos run --in-process`, run as root on a router, withdrawing the
// GTSM routes and the ze_gtsm table of the Ze that runs there: the first
// publication of a process does so whatever its peers are.
func TestInProcessRunPublishesNoGTSMState(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test in short mode")
	}
	// A regression then fails this test and does not reach the kernel.
	t.Cleanup(gtsm.KeepFromKernelForTest())

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	_, err := Run(ctx, RunConfig{
		Profiles: []scenario.PeerProfile{{
			ASN:        65000,
			RouterID:   netip.MustParseAddr("10.0.0.2"),
			IsIBGP:     true,
			RouteCount: 1,
			HoldTime:   90,
			Families:   []string{"ipv4/unicast"},
		}},
		Seed:      42,
		Duration:  5 * time.Second,
		LocalAS:   65000,
		RouterID:  netip.MustParseAddr("10.0.0.1"),
		LocalAddr: "127.0.0.1",
	})
	require.NoError(t, err)
	require.False(t, gtsm.PublishedForTest(), "the run published GTSM kernel state")
}
