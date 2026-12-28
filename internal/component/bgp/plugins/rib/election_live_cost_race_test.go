//go:build race

// Design: docs/architecture/plugin/rib-storage-design.md -- source-DOWN replacement, the election a client's owed key asks for
// Related: election_live_cost_test.go -- the subtest that calls this
// Related: election_live_cost_norace_test.go -- the allocation bounds this file stands in for

package rib

import (
	"testing"

	"github.com/ze-software/ze/internal/core/bgp/ribevents"
)

// assertElectionLiveAllocs skips the subtest that calls it: the race detector
// adds its own allocations, so a count taken under it is not this build's. MUST
// be called from its own t.Run subtest, so the request counts still run.
func assertElectionLiveAllocs(t *testing.T, _ *RIBManager, _ ribevents.RecoveryRequest) {
	t.Helper()
	t.Skip("allocation counts under -race are the detector's: run without -race (election_live_cost_norace_test.go)")
}
