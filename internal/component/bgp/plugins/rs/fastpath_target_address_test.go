// Design: docs/architecture/bgp/structural-forwarding.md -- original fast-path handback targets.
// Related: server_forward.go -- the cached rail serves handed-back original destinations.
package rs

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/test/sim"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestFastPathHandbackReportsAnUnreadableTarget checks each reason why a
// handed-back target names no client.
//
// VALIDATES: the refusal is logged with its cause and raised as an event, a
// readable target beside it is still forwarded, a busy source logs one line per
// report window, and the next line counts the targets refused in between.
// PREVENTS: a client that misses an UPDATE with nothing said, one log line for
// each UPDATE, and a report for a readable target that is owed nothing.
func TestFastPathHandbackReportsAnUnreadableTarget(t *testing.T) {
	const refusedLine = "handed-back forward target refused"
	readable := rsFixtureTarget("10.0.0.2:179", 2, 202)
	for _, tc := range []struct {
		name   string
		target rpc.ForwardTarget
		cause  string // Empty for a readable target, which is never reported.
	}{
		{name: "no owner", target: rsFixtureTarget("10.0.0.3:179", 0, 203), cause: "no original destination owner"},
		{name: "no session", target: rsFixtureTarget("10.0.0.3:179", 3, 0), cause: "no original destination session"},
		{name: "no address", target: rsFixtureTarget("invalid", 3, 203), cause: "destination is invalid"},
		{name: "readable and owed nothing", target: rsFixtureTarget("10.0.0.3:179", 3, 203)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			logs := captureRSDoctorLogs(t)
			rs := newTestRouteServer(t)
			clk := sim.NewFakeClock(time.Unix(1_700_000_000, 0))
			rs.clk = clk
			published, queue := startRSDoctorQueue(t, rs)
			source := rsFixtureKey("10.0.0.1", 1, 101)
			rs.peers[source] = &PeerState{Up: true, RSClient: true, StateSeen: true, DestinationSession: 201, InitialReplay: 20}
			rs.peers[rsFixtureKey("10.0.0.2", 2, 102)] = &PeerState{Up: true, RSClient: true, StateSeen: true,
				DestinationSession: 202, ForwardFrom: 10, InitialReplay: 20}
			rs.forwardCachedHook = func([]uint64, []string) {}
			handBack := func(msgID uint64) {
				rs.batchForwardUpdateSkipped(source, msgID, map[family.Family]bool{family.IPv4Unicast: true},
					[]rpc.ForwardTarget{tc.target, readable})
				require.Equal(t, []rpc.ForwardTarget{readable}, rs.workerBatch(source).targets)
			}

			handBack(40)
			handBack(41)
			queue.Flush()
			issues := published.snapshot()
			if tc.cause == "" {
				require.Empty(t, issues)
				require.NotContains(t, logs.String(), refusedLine)
				return
			}
			require.Len(t, issues, 1)
			require.Equal(t, rpc.ReportError, issues[0].Severity)
			require.Equal(t, lifecycleDoctorCode, issues[0].Code)
			require.Contains(t, issues[0].Message, tc.cause)
			require.Equal(t, 1, strings.Count(logs.String(), refusedLine), "one line per report window")
			require.Contains(t, logs.String(), tc.cause)
			require.Contains(t, logs.String(), "message-id=40 refused-total=1")

			clk.Add(rpc.ReportRaiseWindow)
			handBack(42)
			require.Equal(t, 2, strings.Count(logs.String(), refusedLine))
			require.Contains(t, logs.String(), "message-id=42 refused-total=3")
		})
	}
}

// TestFastPathHandbackKeepsOriginalEndpoint checks the cached rail forwards
// both accepted target address forms while preserving exact owner/session scope.
func TestFastPathHandbackKeepsOriginalEndpoint(t *testing.T) {
	for _, tc := range []struct {
		name    string
		target  rpc.ForwardTarget
		forward bool
	}{
		{name: "address", target: rpc.ForwardTarget{Destination: "10.0.0.2", DestinationOwner: 2, DestinationSession: 202}, forward: true},
		{name: "endpoint", target: rpc.ForwardTarget{Destination: "10.0.0.2:179", DestinationOwner: 2, DestinationSession: 202}, forward: true},
		{name: "different owner", target: rpc.ForwardTarget{Destination: "10.0.0.2:179", DestinationOwner: 3, DestinationSession: 202}},
		{name: "different session", target: rpc.ForwardTarget{Destination: "10.0.0.2:179", DestinationOwner: 2, DestinationSession: 203}},
		{name: "different address", target: rpc.ForwardTarget{Destination: "10.0.0.3:179", DestinationOwner: 2, DestinationSession: 202}},
		{name: "invalid endpoint", target: rpc.ForwardTarget{Destination: "invalid", DestinationOwner: 2, DestinationSession: 202}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rs := newTestRouteServer(t)
			source, err := newWorkerKey("10.0.0.1", 1, 101)
			require.NoError(t, err)
			destination, err := newWorkerKey("10.0.0.2", 2, 102)
			require.NoError(t, err)
			rs.peers[source] = &PeerState{Address: source.address.String(), Up: true, RSClient: true, StateSeen: true,
				DestinationSession: 201, InitialReplay: 20}
			rs.peers[destination] = &PeerState{Address: destination.address.String(), Up: true, RSClient: true, StateSeen: true,
				DestinationSession: 202, ForwardFrom: 10, InitialReplay: 20}
			var forwarded []string
			rs.forwardCachedHook = func(ids []uint64, targets []string) {
				require.Equal(t, []uint64{40}, ids)
				forwarded = append(forwarded, targets...)
			}
			rs.batchForwardUpdateSkipped(source, 40,
				map[family.Family]bool{family.IPv4Unicast: true}, []rpc.ForwardTarget{tc.target})
			batch := rs.workerBatch(source)
			if tc.forward {
				require.Equal(t, []rpc.ForwardTarget{tc.target}, batch.targets, "handback must preserve original tuple")
			} else {
				require.Empty(t, batch.targets)
			}
			rs.flushWorkerBatch(source)
			if tc.forward {
				require.Equal(t, []string{tc.target.Destination}, forwarded)
			} else {
				require.Empty(t, forwarded)
			}
		})
	}
}
