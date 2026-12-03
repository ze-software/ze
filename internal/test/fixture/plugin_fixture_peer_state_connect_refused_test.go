// Design: docs/architecture/behavior/peer-lifecycle.md -- peer status and retry.

package fixture

import (
	"strings"
	"syscall"
	"testing"
	"time"
)

// TestCheckConnectRefusedPeer validates the observer's accepted FSM states,
// native error text, and deadline relative to observation time.
// VALIDATES: a strictly future RFC3339 deadline in the idle or connect FSM state.
// PREVENTS: malformed, missing, equal, and stale deadlines passing the fixture.
func TestCheckConnectRefusedPeer(t *testing.T) {
	observedAt := time.Date(2026, time.December, 3, 12, 0, 0, 0, time.UTC)
	valid := refusedPeerRow{
		State:        "idle",
		StateReason:  "connect-refused",
		ReasonDetail: "dial tcp 127.0.0.1:20000: connect: " + syscall.ECONNREFUSED.Error(),
		NextRetry:    "2026-12-03T12:00:05Z",
	}
	tests := []struct {
		name    string
		change  func(*refusedPeerRow)
		wantErr string
	}{
		{name: "idle"},
		{name: "connect", change: func(row *refusedPeerRow) { row.State = "connect" }},
		{name: "other state", change: func(row *refusedPeerRow) { row.State = "established" }, wantErr: "state "},
		{name: "other reason", change: func(row *refusedPeerRow) { row.StateReason = "connect-failed" }, wantErr: "state-reason"},
		{name: "missing OS detail", change: func(row *refusedPeerRow) { row.ReasonDetail = "" }, wantErr: "reason-detail"},
		{name: "different OS detail", change: func(row *refusedPeerRow) { row.ReasonDetail = syscall.ETIMEDOUT.Error() }, wantErr: "reason-detail"},
		{name: "missing deadline", change: func(row *refusedPeerRow) { row.NextRetry = "" }, wantErr: "RFC3339"},
		{name: "malformed deadline", change: func(row *refusedPeerRow) { row.NextRetry = "2026-12-03 12:00:05Z" }, wantErr: "RFC3339"},
		{name: "equal deadline", change: func(row *refusedPeerRow) { row.NextRetry = "2026-12-03T12:00:00Z" }, wantErr: "not after"},
		{name: "past deadline", change: func(row *refusedPeerRow) { row.NextRetry = "2026-12-03T11:59:59Z" }, wantErr: "not after"},
		{name: "future deadline with offset", change: func(row *refusedPeerRow) { row.NextRetry = "2026-12-03T13:00:01+01:00" }},
		{name: "past deadline with offset", change: func(row *refusedPeerRow) { row.NextRetry = "2026-12-03T12:59:59+01:00" }, wantErr: "not after"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			row := valid
			if tt.change != nil {
				tt.change(&row)
			}
			err := checkConnectRefusedPeer(row, observedAt)
			if tt.wantErr == "" {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			if err == nil {
				t.Fatalf("wanted error containing %q", tt.wantErr)
			}
			if !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("got error %v, want substring %q", err, tt.wantErr)
			}
		})
	}
}
