// Design: docs/architecture/doctor-and-health-checks.md -- bounded discard reports, ended sessions, and the rs-client reader.
// Related: doctor.go -- discardReports, storeSessionReadyFailure, isRouteServerConfigured.
// Related: server_forward.go -- forwardUpdate asks the bound before it reports.

package rs

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// VALIDATES: the discards of one source are logged and raised once a report
// window, with the number held back, a first withdrawal is reported at once as
// an error, another source has a bound of its own, and a new session of the
// source starts with none.
// PREVENTS: one log line and one event per UPDATE while a source sends its
// table to no client, and a lost withdrawal held back behind an announcement.
func TestForwardDiscardReportsAreBoundedPerSource(t *testing.T) {
	logs := captureRSDoctorLogs(t)
	clk := newRSDoctorFakeClock(time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC))
	rs := &routeServer{clk: clk, peers: make(map[workerKey]*PeerState), releaseCachedHook: func([]uint64) {}}
	published, queue := startRSDoctorQueue(t, rs)

	// No peer negotiated the family of the UPDATEs, so none is a target.
	source := func(address string, owner, connection uint64) workerKey {
		key := rsFixtureKey(address, owner, connection)
		rs.peers[key] = &PeerState{Address: address, Up: true, RSClient: true, StateSeen: true, DestinationSession: owner,
			Families: map[family.Family]bool{family.IPv6Unicast: true}}
		return key
	}
	noisy := source("192.0.2.61", 961, 1)
	other := source("192.0.2.62", 962, 2)
	msgID := uint64(0)
	send := func(key workerKey, withdraws bool) {
		msgID++
		rs.forwardUpdate(key, key.address.String(), updateFacts{msgID: msgID, withdraws: withdraws,
			families: map[family.Family]bool{family.IPv4Unicast: true}})
	}
	lastMessage := func() string {
		issues := published.snapshot()
		require.NotEmpty(t, issues)
		return issues[len(issues)-1].Message
	}
	want := []rpc.ReportSeverity{rpc.ReportWarning}

	for range 3 {
		send(noisy, false)
	}
	require.Equal(t, want, discardSeverities(published, queue), "one report for three announcements")
	assert.NotContains(t, lastMessage(), "since the last report")

	send(other, false)
	want = append(want, rpc.ReportWarning)
	require.Equal(t, want, discardSeverities(published, queue), "the second source reports its own")

	send(noisy, true)
	want = append(want, rpc.ReportError)
	require.Equal(t, want, discardSeverities(published, queue), "a withdrawal is not hidden behind an announcement")
	assert.Contains(t, lastMessage(), "and 2 more since the last report (withdrawals: 0)")

	send(noisy, true)
	send(noisy, false)
	clk.Advance(rpc.ReportRaiseWindow - time.Nanosecond)
	send(noisy, true)
	require.Equal(t, want, discardSeverities(published, queue), "the window holds the rest back")

	clk.Advance(time.Nanosecond)
	send(noisy, false)
	want = append(want, rpc.ReportError)
	require.Equal(t, want, discardSeverities(published, queue), "held back withdrawals keep the report an error")
	assert.Contains(t, lastMessage(), "and 3 more since the last report (withdrawals: 2)")
	assert.Contains(t, lastMessage(), "clients may retain stale routes")

	_, reason, due := rs.admitDiscardReport(noisy, false)
	assert.False(t, due)
	assert.Empty(t, reason, "a discard that is held back builds no explanation")

	delete(rs.peers, noisy)
	send(source("192.0.2.61", 961, 3), false)
	want = append(want, rpc.ReportWarning)
	require.Equal(t, want, discardSeverities(published, queue), "a new session starts with no bound")
	assert.NotContains(t, lastMessage(), "since the last report")

	assert.Equal(t, len(want), strings.Count(logs.String(), "forward matched no target"), "the log is bounded with the event")
}

// VALIDATES: a session-ready failure that comes back after the DOWN of its
// session leaves no finding, though the event is raised, and a record stored
// while the DOWN runs is taken away again. A live session keeps its finding.
// PREVENTS: a finding for an ended session, which no later DOWN clears.
func TestDoctorRouteServerSessionReadyAfterDown(t *testing.T) {
	captureRSDoctorLogs(t)
	key := rsFixtureKey("192.0.2.71", 971, 81)
	target := rsFixtureTarget("192.0.2.71", 971, 181)
	var rs *routeServer
	rs = newTestRouteServerWithPeerCommand(t, func(context.Context, any) (any, bool, error) {
		// The two steps of handleStateDown, in its order.
		rs.mu.Lock()
		rs.peers[key].Up = false
		rs.mu.Unlock()
		rs.clearPeerDoctorState(key, target.DestinationSession)
		return nil, true, errors.New("the session ended")
	})
	published, queue := startRSDoctorQueue(t, rs)
	rs.peers[key] = &PeerState{Address: "192.0.2.71", Up: true, RSClient: true, StateSeen: true, DestinationSession: 181}

	require.Error(t, rs.signalSessionReady(t.Context(), target, 55))
	queue.Flush()
	assert.Empty(t, rs.runtimeDoctorCheck(), "the session ended before the failure was recorded")
	issues := published.snapshot()
	require.Len(t, issues, 1)
	assert.Equal(t, codeDoctorBGPSessionReadyFailed, issues[0].Code)

	rs.storeSessionReadyFailure(target, 55, "the session ended")
	assert.Empty(t, rs.runtimeDoctorCheck(), "the second look removes a record the DOWN could not see")

	rs.mu.Lock()
	rs.peers[key].Up = true
	rs.mu.Unlock()
	rs.recordSessionReadyFailure(target, 55, errors.New("engine refused"))
	assert.Len(t, rs.runtimeDoctorCheck(), 1)
}

// VALIDATES: bgp-rs-replay-store sees a route server that only session
// rs-client configures, on the peer or on its group, as the parsed
// configuration holds the leaf, and a peer's false wins over its group's true.
// PREVENTS: silence about a missing bgp-adj-rib-in, because the check read a
// leaf the tree holds as text as a Go bool.
func TestDoctorRouteServerReplayStoreAbsentReadsRSClient(t *testing.T) {
	absent := func(string) bool { return false }
	for _, test := range []struct {
		name, group, peer string
		want              int
	}{
		{name: "on the peer", peer: "rs-client true;", want: 1},
		{name: "on the group", group: "rs-client true;", want: 1},
		{name: "peer false over group true", group: "rs-client true;", peer: "rs-client false;"},
		{name: "nowhere"},
	} {
		t.Run(test.name, func(t *testing.T) {
			tree := parseRSConfigTree(t, `
bgp {
	router-id 1.2.3.4;
	session { asn { local 65000; } }
	group clients {
		session { asn { remote 65001; } `+test.group+` }
		peer p1 {
			connection { remote { ip 192.0.2.1; } local { ip auto; } }
			session { asn { remote 65001; } `+test.peer+` }
		}
	}
}
`)
			assert.Len(t, checkRSReplayStoreWith(registry.DoctorCheckContext{Tree: tree}, absent), test.want)
		})
	}
}
