// Design: docs/architecture/diagnostics/production-diagnostics.md -- the limits of one check and of one sweep
// Related: drift.go -- CheckTimeout, SweepTimeout and CheckAll, the code under test

package drift

import (
	"context"
	"testing"
	"time"
)

// vppFullTableDump is how long VPP v26.06 takes to list 1,000,000 IPv4 routes, and
// stops forwarding for (docs/research/vpp-deployment-reference.md, "Facts").
const vppFullTableDump = 4494 * time.Millisecond

// TestDriftLimitsFitAFullTable compares the limits with the measured time.
//
// VALIDATES: a check has twice the time of a full table, and a sweep has time for
// that check after one plugin used up its own limit.
// PREVENTS: a check that stops forwarding on VPP and then answers nothing.
// Red when: CheckTimeout is 5 seconds, or SweepTimeout is below two CheckTimeouts.
func TestDriftLimitsFitAFullTable(t *testing.T) {
	if CheckTimeout < 2*vppFullTableDump {
		t.Errorf("CheckTimeout is %v, want %v or more", CheckTimeout, 2*vppFullTableDump)
	}
	if SweepTimeout < 2*CheckTimeout {
		t.Errorf("SweepTimeout is %v, want %v or more", SweepTimeout, 2*CheckTimeout)
	}
}

// TestDriftCheckAllBoundsItself reads the deadline that each kind of checker gets
// from a caller that sets none, as show doctor and the support archive do.
//
// VALIDATES: CheckAll gives a local checker CheckTimeout and the plugins what is
// left of SweepTimeout, and an earlier deadline of the caller stays.
// PREVENTS: a caller whose sweep has no end, or one with a limit of its own that
// disagrees.
// Red when: CheckAll passes the context of its caller on unchanged.
func TestDriftCheckAllBoundsItself(t *testing.T) {
	var local, remote time.Duration
	left := func(ctx context.Context) time.Duration {
		deadline, bounded := ctx.Deadline()
		if !bounded {
			t.Error("a checker got no deadline")
			return 0
		}
		return time.Until(deadline)
	}
	t.Cleanup(Register("limits-local", func(ctx context.Context) Report {
		local = left(ctx)
		return Report{Status: StatusClean}
	}))
	t.Cleanup(RegisterRemoteCollector(func(ctx context.Context, _ string) []Report {
		remote = left(ctx)
		return nil
	}))

	CheckAll(context.Background())
	if local <= 0 || local > CheckTimeout {
		t.Errorf("a local checker got %v, want up to %v", local, CheckTimeout)
	}
	if remote <= CheckTimeout || remote > SweepTimeout {
		t.Errorf("the plugins got %v, want more than %v and up to %v", remote, CheckTimeout, SweepTimeout)
	}

	short, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	CheckAll(short)
	if remote > time.Second {
		t.Errorf("the plugins got %v of a caller that waits one second", remote)
	}
}
