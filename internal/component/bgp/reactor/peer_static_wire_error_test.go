// Design: docs/architecture/core-design.md — static route wire delivery
// Related: peer_static_wire.go — sendStaticRoutesWithNextHops and grouped sibling
//
// VALIDATES: a non-fatal per-route send error (including errors outside
// isRouteScopedSendError such as Adj-RIB-Out filter parse failures) logs a
// coded WARN with peer, prefix, why, fix, and error, raises the report-bus
// event, and continues delivering subsequent independent static routes while a
// fatal session close stops the loop immediately.
// PREVENTS: logging static-route send failures only at DEBUG and abandoning
// every remaining configured static route for the peer while the session stays
// Established.

package reactor

import (
	"bytes"
	"encoding/hex"
	"log/slog"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/report"
)

// TestSendStaticRoutesNonFatalSendErrorWarnsAndContinues reproduces the
// 2026-10-31 silent-fall-through defect: adjOutWrite.filter returns a parse
// error (outside isRouteScopedSendError) on the first route while the session
// stays Established. The failed route must emit a coded WARN and report-bus
// event, and the second independent static route must still reach the wire.
func TestSendStaticRoutesNonFatalSendErrorWarnsAndContinues(t *testing.T) {
	const (
		failingPrefix   = "10.0.1.0/24"
		survivingPrefix = "10.0.2.0/24"
	)
	// Truncated UPDATE body (attr len claims 10 bytes, only 5 follow): triggers
	// wire.ErrUpdateTruncated inside adjOutWrite.filter without retiring the
	// session.
	malformedOverride := []byte{0x00, 0x00, 0x00, 0x0a, 0x80, 0x0e, 0x02, 0x00, 0x02}
	// Distinct next hops ensure group=true exercises the per-route grouped loop
	// as well as the ungrouped loop.
	routes := []StaticRoute{
		staticRouteAt(failingPrefix, "10.9.9.1"),
		staticRouteAt(survivingPrefix, "10.9.9.2"),
	}

	for _, tc := range []struct {
		name  string
		group bool
	}{
		{name: "ungrouped", group: false},
		{name: "grouped", group: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			report.ResetForTest()
			t.Cleanup(report.ResetForTest)

			sink := &syncBuffer{}
			t.Cleanup(swapRoutesLogger(slog.New(slog.NewJSONHandler(sink, &slog.HandlerOptions{Level: slog.LevelWarn}))))

			peer, conn := newInitialSyncPeer(t, true, family.IPv4Unicast)
			negotiateForwardTestFamilies(peer, family.IPv4Unicast)

			session := peer.currentSession()
			// Break only the first route's body (10.0.1.0/24 = 0x18 0x0a 0x00 0x01).
			failingNLRI := []byte{0x18, 0x0a, 0x00, 0x01}
			session.egressRouteFilter = func(body []byte) (bool, []byte, [][]byte) {
				if bytes.Contains(body, failingNLRI) {
					return false, malformedOverride, nil
				}
				return false, nil, nil
			}

			sent, sentNH := peer.sendStaticRoutesWithNextHops(session, routes, tc.group, 4096, false)

			require.Len(t, sent, 1, "the second independent static route must still be sent")
			assert.Equal(t, netip.MustParsePrefix(survivingPrefix), sent[0].Prefix)
			assert.Equal(t, netip.MustParseAddr("10.9.9.2"), sentNH[sent[0].RouteKey()])

			frames := bgpFrames(t, conn.written())
			require.Len(t, frames, 1, "exactly one UPDATE frame (for the surviving route) must reach the wire")
			assert.Contains(t, hex.EncodeToString(frames[0]), "180a0002",
				"the surviving prefix 10.0.2.0/24 must be on the wire")
			assert.NotContains(t, hex.EncodeToString(frames[0]), "180a0001",
				"the failed prefix 10.0.1.0/24 must not be on the wire")

			coded := closeRecordsWith(closeLogRecords(t, sink), "code", codeDoctorBGPRouteNotSent)
			require.Len(t, coded, 1, "non-fatal static send error must emit one coded WARN line")
			assert.Equal(t, "WARN", coded[0]["level"])
			assert.Equal(t, peer.addrString, coded[0]["peer"])
			assert.Equal(t, failingPrefix, coded[0]["prefix"])
			assert.NotEmpty(t, coded[0]["why"])
			assert.Equal(t, fixRouteNotSent, coded[0]["fix"])
			assert.NotEmpty(t, coded[0]["error"])

			events := report.Errors(0)
			require.Len(t, events, 1, "non-fatal static send error must raise one report-bus event")
			assert.Equal(t, reportSourceBGP, events[0].Source)
			assert.Equal(t, codeDoctorBGPRouteNotSent, events[0].Code)
			assert.Equal(t, peer.addrString, events[0].Subject)
			assert.Equal(t, fixRouteNotSent, events[0].Fix)
			assert.Contains(t, events[0].Message, failingPrefix)
		})
	}
}

// TestSendStaticRoutesFatalSessionErrorStopsLoop proves that when the session
// is already sealed/closing, sendStaticRoutesWithNextHops stops immediately
// without attempting subsequent routes or emitting spurious route-not-sent
// warnings.
func TestSendStaticRoutesFatalSessionErrorStopsLoop(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)

	sink := &syncBuffer{}
	t.Cleanup(swapRoutesLogger(slog.New(slog.NewJSONHandler(sink, &slog.HandlerOptions{Level: slog.LevelWarn}))))

	peer, conn := newInitialSyncPeer(t, true, family.IPv4Unicast)
	negotiateForwardTestFamilies(peer, family.IPv4Unicast)

	session := peer.currentSession()
	filterCalls := 0
	session.egressRouteFilter = func([]byte) (bool, []byte, [][]byte) {
		filterCalls++
		return false, nil, nil
	}
	session.seal()

	routes := []StaticRoute{
		staticRouteAt("10.0.1.0/24", "10.9.9.1"),
		staticRouteAt("10.0.2.0/24", "10.9.9.2"),
		staticRouteAt("10.0.3.0/24", "10.9.9.3"),
	}

	sent, _ := peer.sendStaticRoutesWithNextHops(session, routes, false, 4096, false)

	assert.Empty(t, sent, "no route may be recorded sent on a sealed session")
	assert.Empty(t, conn.written(), "no bytes may be written to a sealed session")
	assert.LessOrEqual(t, filterCalls, 1, "fatal session close must stop the loop after the first failure")
	assert.Empty(t, closeRecordsWith(closeLogRecords(t, sink), "code", codeDoctorBGPRouteNotSent),
		"fatal session close must not emit spurious route-not-sent warnings")
	assert.Empty(t, report.Errors(0), "fatal session close must not raise route-not-sent report events")
}
