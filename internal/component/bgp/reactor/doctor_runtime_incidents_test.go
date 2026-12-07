// Design: docs/architecture/doctor-and-health-checks.md -- runtime table reads and capture incidents.
package reactor

import (
	"encoding/json"
	"errors"
	"net/netip"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/capturediag"
	"github.com/ze-software/ze/internal/component/bgp/message"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/command/commandtest"
	doctorcmd "github.com/ze-software/ze/internal/component/doctor/cmd"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/capture"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/report"
)

// The listener address table and the session next-hop table can fail and
// recover separately, even when the kernel subscriptions remain available.
func TestDoctorAddressTableReadRecovery(t *testing.T) {
	r := newIfaceTestReactor(t)
	require.NoError(t, r.AddPeer(barrierTestPeer("192.0.2.71")))
	saved := readAddressTable
	t.Cleanup(func() { readAddressTable = saved })
	readErr := errors.New("kernel address dump interrupted")
	readAddressTable = func() ([]netip.Prefix, error) { return nil, readErr }
	table := addressSync{r: r}
	table.apply()
	r.refreshPeerLinkScopes()
	rows := func() []string {
		snapshot := r.doctorSnapshot()
		var result []string
		for _, row := range bgpRuntimeFindings(&snapshot) {
			if row.Code == codeDoctorBGPAddressReadFailed {
				assert.Equal(t, "ze show interface brief", row.Fix)
				assert.Contains(t, row.Message, "kernel address dump interrupted")
				result = append(result, row.Message)
			}
		}
		return result
	}
	require.Len(t, rows(), 2)
	readErr = nil
	table.apply()
	left := rows()
	require.Len(t, left, 1)
	assert.Contains(t, left[0], "peer next-hop")
	r.refreshPeerLinkScopes()
	assert.Empty(t, rows())
}

// A malformed config payload omits the detail. The writer keeps recording
// later wire messages and never exposes the original payload in doctor.
func TestDoctorCaptureIncompleteKeepsRecording(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)
	writer, err := newSessionCapture(testCapturePeer(t.TempDir()), true, nil)
	require.NoError(t, err)
	writer.Start()
	for range 2 {
		writer.recordConfig(time.Now(), capture.OpModifyPeer, "test", []byte("broken-secret"))
	}
	wire := []byte{0xff, 0x00, 0x13, 0x04}
	writer.recordMessage(time.Now(), 4, wire, 3, 5)
	writer.Close()
	_, records := readEvents(t, writer.Path())
	received := false
	for _, record := range records {
		if record.Type == capture.EventMessage {
			assert.Equal(t, wire, record.Data)
			received = true
		}
	}
	require.True(t, received)
	require.Nil(t, writer.stoppedCapture())
	issues := sessionProblemEvents(capturediag.CodeIncomplete)
	require.Len(t, issues, 1)
	assert.Contains(t, issues[0].Subject, "192.0.2.1")
	assert.Contains(t, issues[0].Message, "placeholder")
	assert.NotContains(t, issues[0].Message, "broken-secret")
	assert.Equal(t, capturediag.Fix, issues[0].Fix)
}

// A full set of unordered acknowledgement slots is a current registration
// problem. Only unregistering a consumer that actually owes an UPDATE
// produces an incident about delayed cleanup.
func TestDoctorUnorderedCacheTracking(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)
	c := newRecentUpdateCache(100)
	for i := range 34 {
		name := "worker-" + strconv.Itoa(i)
		c.RegisterConsumer(name)
		c.setConsumerUnordered(name)
	}
	require.Len(t, c.ackTrackingFindings(), 2)
	c.UnregisterConsumer("worker-33")
	assert.Empty(t, sessionProblemEvents(codeDoctorBGPCacheAckTracking))
	c.Add(newTestUpdate(7))
	c.NoteCacheDelivery(7, "worker-32", true)
	c.Activate(7, 1)
	c.UnregisterConsumer("worker-32")
	assert.Empty(t, c.ackTrackingFindings())
	issues := sessionProblemEvents(codeDoctorBGPCacheAckTracking)
	require.Len(t, issues, 1)
	assert.Equal(t, "worker-32", issues[0].Subject)
	assert.Equal(t, fixCachePressure, issues[0].Fix)
}

// TestShowDoctorReportsDroppedRouteOperations proves AC-15 through the daemon's
// show doctor handler. The report-bus warning names the rejected operation and
// cap and carries the repair even with the live BGP check registered.
func TestShowDoctorReportsDroppedRouteOperations(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)
	settings := NewPeerSettings(netip.MustParseAddr("192.0.2.73"), 65000, 65001, 0x01020301)
	peer := NewPeer(settings)
	peer.opQueueMax = 1
	publishDoctorTestPeer(t, peer)
	first := testRoute("198.51.100.0/24")
	second := testRoute("203.0.113.0/24")
	require.NoError(t, peer.QueueAnnounce(first, bgptypes.NextHopExplicit, bgptypes.ReplayNone))
	check := func(operation string) {
		t.Helper()
		row, found := findingNaming(showDoctorTestFindings(t), codeDoctorBGPOpQueueFull, "bgp warning on 192.0.2.73")
		require.True(t, found, "show doctor hid the %s warning", operation)
		assert.Equal(t, diagnostic.SeverityWarning, row.Severity)
		assert.Contains(t, row.Message, "1 entries with a limit of 1")
		assert.Contains(t, row.Message, "Ze dropped the "+operation+".")
		assert.Equal(t, "set bgp peer 192.0.2.73 behavior op-queue-size 2", row.Fix)
	}
	require.ErrorIs(t, peer.QueueAnnounce(second, bgptypes.NextHopExplicit, bgptypes.ReplayNone), ErrOpQueueFull)
	check("announcement")
	require.ErrorIs(t, peer.QueueWithdraw(second.NLRI(), &queuedWithdrawal{}), ErrOpQueueFull)
	check("withdrawal")
}

// A refusal to queue administrative shutdown applies to the held peer. A
// refused restart for a new binding belongs to that physical session. Releasing
// the hold or successfully queueing a fresh restart clears the standing error.
// The drop survives either recovery as a warning in show doctor's recent events.
func TestDoctorRefusedSessionChanges(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)
	peer, _ := newInitialSyncPeer(t, true)
	publishDoctorTestPeer(t, peer)
	peer.opQueueMax = 1
	route := testRoute("198.51.100.0/24")
	require.NoError(t, peer.QueueAnnounce(route, bgptypes.NextHopExplicit, bgptypes.ReplayNone))
	check := func(detail, fixSuffix string) {
		t.Helper()
		rows := showDoctorTestFindings(t)
		standing, found := findingNaming(rows, codeDoctorBGPTeardownNotQueued, detail)
		require.True(t, found, "show doctor hid the standing error for %s", detail)
		assert.Equal(t, diagnostic.SeverityError, standing.Severity)
		assert.Contains(t, standing.Message, peer.addrString)
		assert.Equal(t, "request peer "+peer.addrString+fixSuffix, standing.Fix)
		incident, found := findingNaming(rows, codeDoctorBGPOpQueueFull, "Ze dropped the teardown.")
		require.True(t, found, "show doctor hid the teardown warning")
		assert.Equal(t, diagnostic.SeverityWarning, incident.Severity)
		assert.Equal(t, "set bgp peer "+peer.addrString+" behavior op-queue-size 2", incident.Fix)
	}
	cleared := func(detail string) {
		t.Helper()
		rows := showDoctorTestFindings(t)
		_, found := findingNaming(rows, codeDoctorBGPTeardownNotQueued, detail)
		assert.False(t, found)
		_, found = findingNaming(rows, codeDoctorBGPOpQueueFull, "Ze dropped the teardown.")
		assert.True(t, found, "clearing the standing error hid the warning")
	}
	peer.applyAdminShutdownChange(AdminShutdown{}, AdminShutdown{Held: true})
	check("administratively held", " disable")
	cleared("newly attached")
	peer.applyAdminShutdownChange(AdminShutdown{Held: true}, AdminShutdown{})
	cleared("administratively held")
	session := peer.currentSession()
	peer.restartForBinding(session, []string{"attached-rib"}, "new process needs previous routes")
	check("newly attached", " teardown 6")
	peer.opQueueMax = 2
	peer.restartForBinding(session, []string{"attached-rib"}, "new process needs previous routes")
	require.Len(t, peer.opQueue, 2)
	cleared("newly attached")
}

// VALIDATES: show doctor reports the count that triggered a prefix hold and
// the maximum that applied to it. The warning bus still serves show warnings,
// and both surfaces clear when the peer is released.
func TestShowDoctorReportsActivePrefixHold(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)
	const address = "127.0.0.1"
	const family = "ipv4/unicast"
	const fix = "set bgp peer held-peer session family " + family + " prefix maximum <n>"
	port, _, closeListener := servePrefixOverflow(t, 65000)
	t.Cleanup(closeListener)
	settings := NewPeerSettings(netip.MustParseAddr(address), 65000, 65000, 0x01010101)
	settings.Name = "held-peer"
	settings.Port = port
	settings.Connection = ConnectionActive
	settings.PrefixMaximum = map[string]uint32{family: 1}
	settings.PrefixCount = map[string]PrefixCountMode{family: PrefixCountInstalled}
	peer := NewPeer(settings)
	publishDoctorTestPeer(t, peer)
	holdRows := func() []diagnostic.Diagnostic {
		var rows []diagnostic.Diagnostic
		for _, row := range showDoctorTestFindings(t) {
			if row.Code == codeDoctorBGPPrefixHold {
				rows = append(rows, row)
			}
		}
		return rows
	}
	holdWarnings := func() []report.Issue {
		var rows []report.Issue
		for _, warning := range report.Warnings() {
			if warning.Code == codeDoctorBGPPrefixHold {
				rows = append(rows, warning)
			}
		}
		return rows
	}
	require.Empty(t, holdRows())
	require.Empty(t, holdWarnings())

	stop := startAndStop(t, peer)
	t.Cleanup(stop)
	require.Eventually(t, func() bool {
		return peer.State() == PeerStateIdleHold && len(holdWarnings()) != 0
	}, 5*time.Second, 20*time.Millisecond)
	warnings := holdWarnings()
	require.Len(t, warnings, 1)
	assert.Equal(t, address, warnings[0].Subject)
	assert.Equal(t, report.SeverityWarning, warnings[0].Severity)
	assert.Equal(t, fix, warnings[0].Fix)
	rows := holdRows()
	require.Len(t, rows, 1, "show doctor should report one active hold")
	assert.Equal(t, diagnostic.SeverityError, rows[0].Severity)
	assert.Equal(t, "BGP peer "+address+" is held down after "+family+" prefix count 2 exceeded the maximum 1.", rows[0].Message)
	assert.Equal(t, fix, rows[0].Fix)

	stop()
	require.Equal(t, PeerStateStopped, peer.State())
	assert.Empty(t, holdRows())
	assert.Empty(t, holdWarnings())
}

// VALIDATES: AC-42 through show doctor. Two actions on one connection and
// one repeated on its replacement each get a recent-event row. Every
// occurrence still contributes to the peer's runtime counts.
// PREVENTS: grouping different actions or connections into one recent event.
func TestShowDoctorDistinguishesMalformedDispositionsByConnection(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)
	const peerAddress = "192.0.2.75"
	const wantFix = "ze show bgp peer | limit peer " + peerAddress + " | extensive"
	peer := NewPeer(NewPeerSettings(netip.MustParseAddr(peerAddress), 65000, 65001, 0x01020301))
	publishDoctorTestPeer(t, peer)
	first := peer.newSession()
	peer.session = first
	for range 2 {
		first.recordMalformedAction(message.RFC7606ActionAttributeDiscard)
		first.recordMalformedAction(message.RFC7606ActionTreatAsWithdraw)
	}
	next := peer.newSession()
	peer.session = next
	for range 2 {
		next.recordMalformedAction(message.RFC7606ActionTreatAsWithdraw)
	}

	const eventPrefix = "bgp error event on " + peerAddress + " connection "
	rows := showDoctorTestFindings(t)
	var recent []diagnostic.Diagnostic
	for _, row := range rows {
		if row.Code != codeDoctorBGPMalformedFromPeer {
			continue
		}
		if strings.HasPrefix(row.Message, "bgp error event on ") {
			recent = append(recent, row)
		}
	}
	require.Len(t, recent, 3)
	firstPrefix := eventPrefix + strconv.FormatUint(first.connectionID, 10)
	nextPrefix := eventPrefix + strconv.FormatUint(next.connectionID, 10)
	for _, subject := range []string{
		firstPrefix + " (attribute-discard)",
		firstPrefix + " (treat-as-withdraw)",
		nextPrefix + " (treat-as-withdraw)",
	} {
		row, found := findingNaming(recent, codeDoctorBGPMalformedFromPeer, subject+": 1 time, last at ")
		require.True(t, found, "show doctor did not report exactly one event for %s", subject)
		assert.Equal(t, diagnostic.SeverityWarning, row.Severity)
		assert.Equal(t, wantFix, row.Fix)
	}
	runtime, found := findingNaming(rows, codeDoctorBGPMalformedFromPeer, "recorded 6 refusals")
	require.True(t, found, "show doctor did not show the peer's cumulative counts")
	assert.Contains(t, runtime.Message, "BGP peer "+peerAddress)
	assert.Contains(t, runtime.Message, "attribute-discard: 2.")
	assert.Contains(t, runtime.Message, "treat-as-withdraw: 4.")
	assert.Equal(t, wantFix, runtime.Fix)
}

// VALIDATES: a flapping peer sending malformed UPDATEs across 300 rapid
// reconnects cannot fill or evict the 256-slot global error report ring,
// while every message still increments the peer's cumulative counts, unrelated
// peers retain their own budget, and advancing past the refill window admits a
// fresh connection event.
// PREVENTS: a remote peer flooding show doctor and evicting unrelated error
// events by reconnecting with malformed UPDATEs.
func TestFlappingPeerMalformedEventsCannotFloodReportRing(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)
	report.RaiseError("config", "sentinel-error-code", "sentinel-subject", "unrelated subsystem error must survive")

	clk := newTestClock()
	flapper := NewPeer(NewPeerSettings(netip.MustParseAddr("192.0.2.76"), 65000, 65001, 0x01020301))
	flapper.SetClock(clk)
	other := NewPeer(NewPeerSettings(netip.MustParseAddr("192.0.2.77"), 65000, 65002, 0x01020302))
	other.SetClock(clk)

	const reconnects = 300
	for i := range reconnects {
		session := flapper.newSession()
		flapper.session = session
		if i%2 == 0 {
			session.recordMalformedAction(message.RFC7606ActionTreatAsWithdraw)
		} else {
			session.recordMalformedAction(message.RFC7606ActionAttributeDiscard)
		}
	}

	issues := report.Errors(0)
	var flapperEvents int
	var sentinelSurvived bool
	for _, issue := range issues {
		if issue.Code == "sentinel-error-code" && issue.Subject == "sentinel-subject" {
			sentinelSurvived = true
		}
		if issue.Code == codeDoctorBGPMalformedFromPeer && strings.HasPrefix(issue.Subject, flapper.addrString+" ") {
			flapperEvents++
		}
	}
	assert.Equal(t, malformedEventBurst, flapperEvents, "flapping peer must be bounded to its burst cap")
	assert.True(t, sentinelSurvived, "flapping peer must not evict unrelated error events from the 256-slot ring")
	assert.Zero(t, report.Losses().ErrorsOverwritten, "flapping peer must not overflow the report ring")

	runtime, found := refusalFinding(flapper, codeDoctorBGPMalformedFromPeer)
	require.True(t, found)
	assert.Contains(t, runtime.Message, "recorded 300 refusals.")

	// An unrelated peer keeps its own independent budget.
	otherSession := other.newSession()
	other.session = otherSession
	otherSession.recordMalformedAction(message.RFC7606ActionTreatAsWithdraw)
	var otherEvents int
	for _, issue := range report.Errors(0) {
		if issue.Code == codeDoctorBGPMalformedFromPeer && strings.HasPrefix(issue.Subject, other.addrString+" ") {
			otherEvents++
		}
	}
	assert.Equal(t, 1, otherEvents, "unrelated peer must still report malformed events immediately")

	// Advancing by one refill interval admits one fresh connection event.
	clk.Add(malformedEventRefill)
	fresh := flapper.newSession()
	flapper.session = fresh
	fresh.recordMalformedAction(message.RFC7606ActionTreatAsWithdraw)
	var afterRefill int
	for _, issue := range report.Errors(0) {
		if issue.Code == codeDoctorBGPMalformedFromPeer && strings.HasPrefix(issue.Subject, flapper.addrString+" ") {
			afterRefill++
		}
	}
	assert.Equal(t, malformedEventBurst+1, afterRefill, "advancing past the refill window must admit a new event")
}

func publishDoctorTestPeer(t *testing.T, peer *Peer) {
	t.Helper()
	reactor := &Reactor{peers: map[netip.AddrPort]*Peer{peer.settings.PeerKey(): peer}}
	doctorReactors.publish(reactor)
	t.Cleanup(func() { doctorReactors.withdraw(reactor) })
}

func showDoctorTestFindings(t *testing.T) []diagnostic.Diagnostic {
	t.Helper()
	response, err := doctorcmd.HandleDoctor(nil, commandtest.Args())
	require.NoError(t, err)
	require.Equal(t, plugin.StatusDone, response.Status)
	payload, ok := response.Data.(plugin.RawJSON)
	require.True(t, ok, "show doctor response data is %T", response.Data)
	var result diagnostic.DoctorResult
	require.NoError(t, json.Unmarshal([]byte(payload), &result))
	return result.Diagnostics
}
