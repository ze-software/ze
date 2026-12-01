// Design: docs/architecture/doctor-and-health-checks.md -- runtime table reads and capture incidents.
package reactor

import (
	"errors"
	"net/netip"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/capturediag"
	"github.com/ze-software/ze/internal/core/capture"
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

// A refusal to queue administrative shutdown applies to the held peer. A
// refused restart for a new binding belongs to that physical session. Releasing
// the hold or successfully queueing a fresh restart clears the matching row.
func TestDoctorRefusedSessionChanges(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)
	peer, _ := newInitialSyncPeer(t, true)
	session := peer.currentSession()
	session.sendingInitialRoutes.Store(1)
	peer.opQueueMax = 0
	row := func(detail string) bool {
		snapshot := peer.doctorSnapshot()
		_, found := findingNaming(snapshot.runtimeFindings, codeDoctorBGPOpQueueFull, detail)
		return found
	}
	peer.applyAdminShutdownChange(AdminShutdown{}, AdminShutdown{Held: true})
	require.True(t, row("administratively held"))
	require.False(t, row("newly attached"))
	peer.applyAdminShutdownChange(AdminShutdown{Held: true}, AdminShutdown{})
	require.False(t, row("administratively held"))
	peer.restartForBinding(session, []string{"attached-rib"}, "new process needs previous routes")
	require.True(t, row("newly attached"))
	peer.opQueueMax = 1
	peer.restartForBinding(session, []string{"attached-rib"}, "new process needs previous routes")
	require.Len(t, peer.opQueue, 1)
	require.False(t, row("newly attached"))
}
