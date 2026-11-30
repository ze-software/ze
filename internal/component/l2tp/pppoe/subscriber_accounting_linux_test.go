//go:build linux

// Design: docs/architecture/l2tp/subscriber-session-model.md -- PPPoE accounting on subscriber events
// Related: subscriber_accounting.go -- the counter source and the recorded end cause

package pppoe

import (
	"context"
	"net"
	"net/netip"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/l2tp"
	l2tpevents "github.com/ze-software/ze/internal/component/l2tp/events"
	"github.com/ze-software/ze/internal/component/l2tp/ppp"
	"github.com/ze-software/ze/internal/component/l2tp/subscriber"
	subevents "github.com/ze-software/ze/internal/component/l2tp/subscriber/events"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/report"
)

// pppoeAccountingFixture is one PPPoE session driven through a genuine PPP
// Driver up to its first IPv4 assignment, which the test hands the subsystem.
type pppoeAccountingFixture struct {
	sub      *Subsystem
	server   *InterfaceServer
	owner    *fixtureCurrentPPP
	sid      uint16
	id       string
	mac      net.HardwareAddr
	first    ppp.EventSessionIPAssigned
	assigned []*subevents.SessionIPAssignedPayload
	down     []*subevents.SessionDownPayload
}

func startPPPoEAccountingFixture(t *testing.T, ifIndex int) *pppoeAccountingFixture {
	t.Helper()
	bus := newRecordBus()
	fixture := &pppoeAccountingFixture{sub: newTestSubsystem(t, bus, ifIndex)}
	fixture.server = fixture.sub.servers[ifIndex]
	peerMAC := [EthALen]byte{2, 0, 0, 0, 5, byte(ifIndex)}
	fixture.mac = net.HardwareAddr(peerMAC[:])
	sid, _ := newPADTSessionWithIdentity(t, fixture.server, peerMAC, "ppp51")
	fixture.sid = sid
	transport := fixture.server.sessions.Lookup(sid)
	transport.IfName = "eth0"
	fixture.id = pppoeSessionID(ifIndex, sid)
	t.Cleanup(func() { subscriber.DefaultRegistry.Remove(fixture.id) })
	t.Cleanup(func() { l2tp.ClearSessionMetadata(fixture.id) })
	fixture.server.sendFrameFn = func([]byte) {}
	subevents.SessionIPAssigned.Subscribe(bus, func(p *subevents.SessionIPAssignedPayload) {
		fixture.assigned = append(fixture.assigned, p)
	})
	subevents.SessionDown.Subscribe(bus, func(p *subevents.SessionDownPayload) { fixture.down = append(fixture.down, p) })
	fixture.owner = fixtureCurrentStart(t, fixture.server, transport, &fixtureCurrentStartConfig{method: ppp.AuthMethodCHAPMD5, dual: true})
	fixture.owner.authenticate(t, &fixtureCurrentAuthConfig{username: "acct-user"})
	first := ppp.EventSessionIPAssigned{
		TunnelID: uint16(ifIndex), SessionID: sid, Family: ppp.AddressFamilyIPv4, Username: "acct-user",
		Peer: netip.MustParseAddr("192.0.2.51"),
	}
	fixture.owner.allocate(t, first)
	fixture.first = fixture.owner.assigned(t, first)
	return fixture
}

// VALIDATES: AC-27 -- the PPPoE subsystem writes PPP's counter baseline and the
// subscriber MAC (Session.MAC.String()) on session-ip-assigned, and the cause
// of each end on session-down: PPP's own cause when PPP ended the session, User
// Request when the subscriber's PADT ended it, though PPP names that stop NAS
// Request.
// PREVENTS: a PPPoE Stop reporting NAS Request for the subscriber's own hang-up
// (R-15), and records with no station id or no baseline.
func TestSubscriberPayloadsCarryCauseBaselineStation(t *testing.T) {
	t.Run("ppp-cause", func(t *testing.T) {
		fixture := startPPPoEAccountingFixture(t, 451)
		fixture.sub.handlePPPEvent(fixture.first)
		require.Len(t, fixture.assigned, 1)
		require.Equal(t, fixture.mac.String(), fixture.assigned[0].CallingStationID)
		require.Equal(t, fixture.first.BaselineCounters, fixture.assigned[0].BaselineCounters)
		down := fixture.owner.down(t)
		fixture.sub.handlePPPEvent(down)
		require.Len(t, fixture.down, 1)
		require.Equal(t, down.Cause, fixture.down[0].Cause, "PPP's cause passes through unchanged")
	})
	t.Run("padt", func(t *testing.T) {
		fixture := startPPPoEAccountingFixture(t, 452)
		fixture.sub.handlePPPEvent(fixture.first)
		var src [EthALen]byte
		copy(src[:], fixture.mac)
		fixture.server.handlePADT(&Packet{Code: CodePADT, SID: fixture.sid, SrcMAC: src, DstMAC: fixture.server.hwAddr})
		down, ok := fixture.owner.next(t).(ppp.EventSessionDown)
		require.True(t, ok, "a received PADT stops PPP")
		require.NotEqual(t, l2tpevents.TerminateCauseUserRequest, down.Cause, "PPP names its own stop")
		fixture.sub.handlePPPEvent(down)
		require.Len(t, fixture.down, 1)
		require.Equal(t, l2tpevents.TerminateCauseUserRequest, fixture.down[0].Cause)
	})
}

// VALIDATES: AC-24 -- onSessionIPAssigned retains the PPP network counter
// receipt before it publishes, and the PPPoE counter source answers the live
// reading through SessionControl.Counters while the session lives and the
// receipt's terminal sample after EventSessionDown, when the live read fails.
// PREVENTS: a PPPoE Stop with no counters because its session is gone, and a
// source answering for a network the session did not open.
func TestPPPoECounterSourceUsesNetworkReceipt(t *testing.T) {
	fixture := startPPPoEAccountingFixture(t, 453)
	fixture.sub.handlePPPEvent(fixture.first)
	registered, found := subscriber.DefaultRegistry.Get(fixture.id)
	require.True(t, found)

	_, err := fixture.sub.counterCapture(&registered, l2tpevents.NetworkLifetime{})
	require.ErrorIs(t, err, errCounterNetworkMismatch, "a network the session did not open binds nothing")
	capture, err := fixture.sub.counterCapture(&registered, fixture.first.NetworkLifetime)
	require.NoError(t, err)
	live, err := capture.Counters()
	require.NoError(t, err)
	want, err := fixture.owner.control.Counters()
	require.NoError(t, err)
	require.Equal(t, want, live)

	down := fixture.owner.down(t)
	fixture.sub.handlePPPEvent(down)
	_, err = capture.Counters()
	require.Error(t, err, "the live read answers an error once the session is gone")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	terminal, err := capture.TerminalCounters(ctx)
	require.NoError(t, err)
	require.Equal(t, down.TerminalCounters, terminal)
}

// VALIDATES: AC-30 -- an assignment whose CaptureNetworkCounters answers an
// error is canceled before anything is published, and raises one
// doctor-internal-defect warning naming the session, the subscriber ID and
// ze show doctor.
// PREVENTS: a PPPoE network forwarded with no counter receipt, billed by no
// record.
func TestPPPoECounterReceiptFailureCancelsAssignment(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)
	fixture := startPPPoEAccountingFixture(t, 454)
	refused := fixture.first
	refused.NetworkLifetime = l2tpevents.NetworkLifetime{} // PPP's receipt cannot be captured
	fixture.sub.handlePPPEvent(refused)
	require.Empty(t, fixture.assigned, "a refused assignment publishes nothing")
	var raised []report.Issue
	for _, issue := range report.Warnings() {
		if issue.Code == diagnostic.CodeDoctorInternalDefect && issue.Subject == assignmentReportSubject {
			raised = append(raised, issue)
		}
	}
	require.Len(t, raised, 1)
	require.Equal(t, "ze show doctor", raised[0].Fix)
	require.Equal(t, fixture.id, raised[0].Detail["subscriber-id"])
	require.Equal(t, fixture.sid, raised[0].Detail["pppoe-session"])
}
