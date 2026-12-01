// Design: docs/architecture/doctor-and-health-checks.md -- runtime table reads and capture incidents.
package reactor

import (
	"encoding/json"
	"errors"
	"net/netip"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/capturediag"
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
	publishDoctorQueuePeer(t, peer)
	first := testRoute("198.51.100.0/24")
	second := testRoute("203.0.113.0/24")
	require.NoError(t, peer.QueueAnnounce(first, bgptypes.NextHopExplicit, false))
	check := func(operation string) {
		t.Helper()
		row, found := findingNaming(showDoctorQueueFindings(t), codeDoctorBGPOpQueueFull, "bgp warning on 192.0.2.73")
		require.True(t, found, "show doctor hid the %s warning", operation)
		assert.Equal(t, diagnostic.SeverityWarning, row.Severity)
		assert.Contains(t, row.Message, "1 entries with a limit of 1")
		assert.Contains(t, row.Message, "Ze dropped the "+operation+".")
		assert.Equal(t, "set bgp peer 192.0.2.73 behavior op-queue-size 2", row.Fix)
	}
	require.ErrorIs(t, peer.QueueAnnounce(second, bgptypes.NextHopExplicit, false), ErrOpQueueFull)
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
	publishDoctorQueuePeer(t, peer)
	peer.opQueueMax = 1
	route := testRoute("198.51.100.0/24")
	require.NoError(t, peer.QueueAnnounce(route, bgptypes.NextHopExplicit, false))
	check := func(detail, fixSuffix string) {
		t.Helper()
		rows := showDoctorQueueFindings(t)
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
		rows := showDoctorQueueFindings(t)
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

func publishDoctorQueuePeer(t *testing.T, peer *Peer) {
	t.Helper()
	reactor := &Reactor{peers: map[netip.AddrPort]*Peer{peer.settings.PeerKey(): peer}}
	doctorReactors.publish(reactor)
	t.Cleanup(func() { doctorReactors.withdraw(reactor) })
}

func showDoctorQueueFindings(t *testing.T) []diagnostic.Diagnostic {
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
