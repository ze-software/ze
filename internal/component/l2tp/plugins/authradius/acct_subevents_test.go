// Design: docs/architecture/l2tp/subscriber-session-model.md -- PPPoE accounting on subscriber events
// Related: acct_subevents_fixture_test.go -- sources, sessions and the bus these tests drive
// Related: acct_counter_lifetime_test.go -- the UDP accountant and counter assertions

package l2tpauthradius

import (
	"encoding/binary"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/iface"
	l2tpevents "github.com/ze-software/ze/internal/component/l2tp/events"
	"github.com/ze-software/ze/internal/component/l2tp/subscriber"
	subevents "github.com/ze-software/ze/internal/component/l2tp/subscriber/events"
	"github.com/ze-software/ze/internal/component/radius"
	"github.com/ze-software/ze/internal/core/report"
)

func emitAssigned(t *testing.T, bus *acctBus, payload *subevents.SessionIPAssignedPayload) {
	t.Helper()
	if _, err := subevents.SessionIPAssigned.Emit(bus, payload); err != nil {
		t.Fatalf("emit session-ip-assigned: %v", err)
	}
}

func emitDown(t *testing.T, bus *acctBus, sess *subscriber.Session, cause l2tpevents.TerminateCause, network l2tpevents.NetworkLifetime) {
	t.Helper()
	if _, err := subevents.SessionDown.Emit(bus, &subevents.SessionDownPayload{
		Session: *sess, Reason: "test", Cause: cause, NetworkLifetime: network,
	}); err != nil {
		t.Fatalf("emit session-down: %v", err)
	}
}

func subscribedAccounting(t *testing.T, interval time.Duration) (*radiusAcct, *acctCapture, *acctBus) {
	t.Helper()
	acct, capture := newCounterAccounting(t, interval)
	bus := newAcctBus()
	t.Cleanup(acct.subscribeEventBus(bus))
	return acct, capture, bus
}

func countStatus(capture *acctCapture, acctSessionID string, statusType uint8) int {
	capture.mu.Lock()
	defer capture.mu.Unlock()
	n := 0
	for _, packet := range capture.packets {
		if packet.sessionID == acctSessionID && packet.statusType == statusType {
			n++
		}
	}
	return n
}

func sessionTimeOf(t *testing.T, packet capturedAcct) uint32 {
	t.Helper()
	value, present := packet.numericAttrs[radius.AttrAcctSessionTime]
	if !present || len(value) != 4 {
		t.Fatalf("record %d of %s carries no Acct-Session-Time", packet.statusType, packet.sessionID)
	}
	return binary.BigEndian.Uint32(value)
}

// VALIDATES: AC-2 -- a PPPoE session's subscriber events alone drive its
// accounting: exactly one Start at its first assignment, scheduled
// Interim-Updates, and one Stop carrying the session-down's cause, all under
// the canonical subscriber ID.
// PREVENTS: PPPoE sessions with no accounting at all, because the accountant
// subscribed to the L2TP namespace only (D-2).
func TestAcctPPPoELifecycleViaSubEvents(t *testing.T) {
	unit := newAcctUnitCapture(fixedAcctUnit(unitCounters(1100, 2200, 11, 22), nil))
	var binds atomic.Int32
	useCounterSource(t, subscriber.AccessPPPoE, fixedCounterSource(unit, &binds))
	_, capture, bus := subscribedAccounting(t, 200*time.Millisecond)
	sess := pppoeAcctSession(3, "eth3", 7, "pppoe-life")
	network := firstNetworkLifetime(t)

	emitAssigned(t, bus, &subevents.SessionIPAssignedPayload{
		Session: sess, Address: acctFixtureAddress, NetworkLifetime: network,
		BaselineCounters: measuredSample(100, 200, 1, 2), CallingStationID: sess.MAC.String(),
	})
	start := waitSourceRecord(t, capture, radius.AcctStatusStart, "pppoe-life")
	capture.waitForCounterRecord(t, "a PPPoE Interim-Update", func(p capturedAcct) bool {
		return p.statusType == radius.AcctStatusInterimUpdate && p.sessionID == start.sessionID
	})
	unit.measure(measuredSample(4100, 7200, 41, 72))
	emitDown(t, bus, &sess, l2tpevents.TerminateCauseUserRequest, network)
	stop := waitSourceRecord(t, capture, radius.AcctStatusStop, "pppoe-life")

	if stop.sessionID != start.sessionID {
		t.Fatalf("Stop Acct-Session-Id %q, want the Start's %q", stop.sessionID, start.sessionID)
	}
	if stop.terminateCause != uint32(l2tpevents.TerminateCauseUserRequest) {
		t.Fatalf("Stop cause = %d, want User Request (1) from the session-down", stop.terminateCause)
	}
	if got := countStatus(capture, start.sessionID, radius.AcctStatusStart); got != 1 {
		t.Fatalf("%d Accounting-Start records, want exactly 1", got)
	}
	if got := binds.Load(); got != 1 {
		t.Fatalf("PPPoE counter source bound %d times, want 1", got)
	}
}

// VALIDATES: AC-24 -- Interim-Update and Stop counters are the readings of the
// source registered for the session's access type, measured from the
// payload's baseline; a source that cannot bind omits the counters, logs and
// raises the finding, and never sends zeros.
// PREVENTS: a PPPoE record counted from the L2TP capture path, which knows no
// PPPoE session, and a failed read reported as zero traffic.
func TestAcctCountersFromRegisteredSource(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)
	pppoeUnit := newSettableUnit(unitCounters(1600, 2700, 16, 27))
	l2tpUnit := newAcctUnitCapture(fixedAcctUnit(unitCounters(900000, 800000, 9000, 8000), nil))
	var pppoeBinds, l2tpBinds atomic.Int32
	useCounterSource(t, subscriber.AccessPPPoE, fixedCounterSource(pppoeUnit, &pppoeBinds))
	useCounterSource(t, subscriber.AccessL2TP, fixedCounterSource(l2tpUnit, &l2tpBinds))
	_, capture, bus := subscribedAccounting(t, 200*time.Millisecond)
	sess := pppoeAcctSession(3, "eth3", 7, "pppoe-source")
	network := firstNetworkLifetime(t)

	emitAssigned(t, bus, &subevents.SessionIPAssignedPayload{
		Session: sess, Address: acctFixtureAddress, NetworkLifetime: network,
		BaselineCounters: measuredSample(100, 200, 1, 2),
	})
	start := waitSourceRecord(t, capture, radius.AcctStatusStart, "pppoe-source")
	interim := counterAttrs(iface.InterfaceStats{RxBytes: 1500, TxBytes: 2500, RxPackets: 15, TxPackets: 25})
	capture.waitForCounterRecord(t, "an Interim from the PPPoE source", func(p capturedAcct) bool {
		return p.statusType == radius.AcctStatusInterimUpdate && p.sessionID == start.sessionID && hasCounterAttrs(p, interim)
	})
	pppoeUnit.measure(measuredSample(5100, 9200, 51, 92))
	emitDown(t, bus, &sess, l2tpevents.TerminateCauseUserRequest, network)
	stop := waitSourceRecord(t, capture, radius.AcctStatusStop, "pppoe-source")
	assertCounterAttrs(t, stop, counterAttrs(iface.InterfaceStats{RxBytes: 5000, TxBytes: 9000, RxPackets: 50, TxPackets: 90}))
	if l2tpBinds.Load() != 0 {
		t.Fatalf("the L2TP source was bound %d times for a PPPoE session", l2tpBinds.Load())
	}

	// A source that cannot bind the network omits every counter attribute.
	useCounterSource(t, subscriber.AccessPPPoE, func(*subscriber.Session, l2tpevents.NetworkLifetime) (subscriber.CounterCapture, error) {
		return nil, errCounterFixtureGone
	})
	failing := pppoeAcctSession(3, "eth3", 8, "pppoe-unbound")
	emitAssigned(t, bus, &subevents.SessionIPAssignedPayload{
		Session: failing, Address: acctFixtureAddress, NetworkLifetime: firstNetworkLifetime(t),
		BaselineCounters: measuredSample(100, 200, 1, 2),
	})
	failedStart := waitSourceRecord(t, capture, radius.AcctStatusStart, "pppoe-unbound")
	omitted := capture.waitForCounterRecord(t, "an Interim without counters", func(p capturedAcct) bool {
		return p.statusType == radius.AcctStatusInterimUpdate && p.sessionID == failedStart.sessionID
	})
	assertCounterAttrs(t, omitted, map[uint8]uint32{})
	subject := "pppoe:eth3-8 " + failedStart.sessionID
	found := false
	for _, issue := range report.Warnings() {
		if issue.Code == codeRADIUSAccountingCounters && issue.Subject == subject {
			found = true
		}
	}
	if !found {
		t.Fatalf("no %s finding with subject %q: %+v", codeRADIUSAccountingCounters, subject, report.Warnings())
	}
}

// VALIDATES: AC-27 -- Start, Interim and Stop built from the subscriber
// events carry the payload's Calling-Station-Id and are measured from its
// baseline, and the Stop carries the payload's cause; a payload with no
// station id sends no Calling-Station-Id.
// PREVENTS: a PPPoE record with no station id, or a Stop reporting NAS Error
// for a session the RADIUS Idle-Timeout ended.
func TestAcctPPPoECauseAndStationFromSubEvents(t *testing.T) {
	unit := newAcctUnitCapture(fixedAcctUnit(unitCounters(300, 400, 3, 4), nil))
	var binds atomic.Int32
	useCounterSource(t, subscriber.AccessPPPoE, fixedCounterSource(unit, &binds))
	_, capture, bus := subscribedAccounting(t, 200*time.Millisecond)
	sess := pppoeAcctSession(3, "eth3", 7, "pppoe-station")
	network := firstNetworkLifetime(t)
	station := sess.MAC.String()

	emitAssigned(t, bus, &subevents.SessionIPAssignedPayload{
		Session: sess, Address: acctFixtureAddress, NetworkLifetime: network,
		BaselineCounters: measuredSample(100, 200, 1, 2), CallingStationID: station,
	})
	start := waitSourceRecord(t, capture, radius.AcctStatusStart, "pppoe-station")
	interim := capture.waitForCounterRecord(t, "an Interim of the station session", func(p capturedAcct) bool {
		return p.statusType == radius.AcctStatusInterimUpdate && p.sessionID == start.sessionID
	})
	assertCounterAttrs(t, interim, counterAttrs(iface.InterfaceStats{RxBytes: 200, TxBytes: 200, RxPackets: 2, TxPackets: 2}))
	unit.measure(measuredSample(300, 400, 3, 4))
	emitDown(t, bus, &sess, l2tpevents.TerminateCauseIdleTimeout, network)
	stop := waitSourceRecord(t, capture, radius.AcctStatusStop, "pppoe-station")
	for _, record := range []capturedAcct{start, interim, stop} {
		if record.callingStationID != station {
			t.Fatalf("record %d Calling-Station-Id = %q, want the subscriber MAC %q", record.statusType, record.callingStationID, station)
		}
	}
	if stop.terminateCause != uint32(l2tpevents.TerminateCauseIdleTimeout) {
		t.Fatalf("Stop cause = %d, want Idle Timeout (4) from the payload", stop.terminateCause)
	}

	silent := pppoeAcctSession(3, "eth3", 9, "pppoe-no-station")
	emitAssigned(t, bus, &subevents.SessionIPAssignedPayload{
		Session: silent, Address: acctFixtureAddress, NetworkLifetime: firstNetworkLifetime(t),
		BaselineCounters: measuredSample(100, 200, 1, 2),
	})
	if got := waitSourceRecord(t, capture, radius.AcctStatusStart, "pppoe-no-station"); got.callingStationID != "" {
		t.Fatalf("Calling-Station-Id = %q for a payload with none, want the attribute absent", got.callingStationID)
	}
}

// VALIDATES: AC-7, A-3 -- a repeated assignment of a session the accountant
// holds (the other family, a renegotiated reassignment on the same network
// lifetime) updates the reported address and sends no second Start.
// PREVENTS: a duplicate Accounting-Start for one session (D-6).
func TestAcctNoDuplicateStartOnRepeatedIPAssigned(t *testing.T) {
	unit := newAcctUnitCapture(fixedAcctUnit(unitCounters(0, 0, 0, 0), nil))
	var binds atomic.Int32
	useCounterSource(t, subscriber.AccessPPPoE, fixedCounterSource(unit, &binds))
	acct, capture, bus := subscribedAccounting(t, time.Hour)
	sess := pppoeAcctSession(3, "eth3", 7, "pppoe-repeat")
	network := firstNetworkLifetime(t)

	first := &subevents.SessionIPAssignedPayload{
		Session: sess, Address: acctFixtureAddress, NetworkLifetime: network,
		BaselineCounters: measuredSample(0, 0, 0, 0),
	}
	emitAssigned(t, bus, first)
	start := waitSourceRecord(t, capture, radius.AcctStatusStart, "pppoe-repeat")
	emitAssigned(t, bus, &subevents.SessionIPAssignedPayload{Session: sess, NetworkLifetime: network})
	moved := *first
	moved.Address = acctFixtureAddress.Next()
	emitAssigned(t, bus, &moved)

	acct.mu.Lock()
	held := acct.sessions[sess.ID]
	acct.mu.Unlock()
	if held == nil || held.acctSessID != start.sessionID {
		t.Fatalf("record for %s = %+v, want the Start's %s", sess.ID, held, start.sessionID)
	}
	pkt := acct.buildAcctPacket(held, "counter-nas", nil, radius.AcctStatusInterimUpdate, 0)
	if got := pkt.FindAttr(radius.AttrFramedIPAddress); len(got) != 4 || [4]byte(got) != moved.Address.As4() {
		t.Fatalf("Framed-IP-Address = %v, want the reassigned %s", got, moved.Address)
	}
	unit.measure(measuredSample(0, 0, 0, 0))
	emitDown(t, bus, &sess, l2tpevents.TerminateCauseUserRequest, network)
	waitSourceRecord(t, capture, radius.AcctStatusStop, "pppoe-repeat")
	if got := countStatus(capture, start.sessionID, radius.AcctStatusStart); got != 1 {
		t.Fatalf("%d Accounting-Start records, want exactly 1", got)
	}
}

// VALIDATES: AC-7 -- across an established session's renegotiation (each
// family's release, then its reassignment on the same network lifetime) the
// Acct-Session-Id stays and Acct-Session-Time keeps counting from the first
// activation, with no second Start.
// PREVENTS: a renegotiation restarting the accounting session.
func TestAcctSessionTimeSurvivesRenegotiation(t *testing.T) {
	unit := newAcctUnitCapture(fixedAcctUnit(unitCounters(0, 0, 0, 0), nil))
	var binds atomic.Int32
	useCounterSource(t, subscriber.AccessPPPoE, fixedCounterSource(unit, &binds))
	acct, capture, bus := subscribedAccounting(t, time.Hour)
	sess := pppoeAcctSession(3, "eth3", 7, "pppoe-reneg")
	network := firstNetworkLifetime(t)
	assigned := &subevents.SessionIPAssignedPayload{
		Session: sess, Address: acctFixtureAddress, NetworkLifetime: network,
		BaselineCounters: measuredSample(0, 0, 0, 0),
	}
	emitAssigned(t, bus, assigned)
	start := waitSourceRecord(t, capture, radius.AcctStatusStart, "pppoe-reneg")
	acct.mu.Lock()
	held := acct.sessions[sess.ID]
	held.startTime = held.startTime.Add(-90 * time.Second) // the session has run 90 s
	acct.mu.Unlock()

	if _, err := subevents.SessionIPReleased.Emit(bus, &subevents.SessionIPReleasedPayload{
		Session: sess, Family: l2tpevents.AddressFamilyIPv4, NetworkLifetime: network,
	}); err != nil {
		t.Fatal(err)
	}
	emitAssigned(t, bus, assigned)
	unit.measure(measuredSample(0, 0, 0, 0))
	emitDown(t, bus, &sess, l2tpevents.TerminateCauseUserRequest, network)
	stop := waitSourceRecord(t, capture, radius.AcctStatusStop, "pppoe-reneg")
	if stop.sessionID != start.sessionID {
		t.Fatalf("Stop Acct-Session-Id %q, want the Start's %q", stop.sessionID, start.sessionID)
	}
	if got := sessionTimeOf(t, stop); got < 90 {
		t.Fatalf("Acct-Session-Time = %d, want at least 90 s counted from the first activation", got)
	}
	if got := countStatus(capture, start.sessionID, radius.AcctStatusStart); got != 1 {
		t.Fatalf("%d Accounting-Start records, want exactly 1", got)
	}
}

// VALIDATES: AC-33, AC-28 -- an L2TP session (tunnel 5, session 1) and a
// PPPoE session (ifindex 5, PPPoE session 1) accounted at once keep apart:
// one Start each with its own Acct-Session-Id (both open with 5-1-), their own
// source's counters, station ids and causes; ending the L2TP session stops
// only its record while the PPPoE Interim-Updates go on; each record carries
// NAS-Port 1.
// PREVENTS: a key built from the equal numeric labels letting one session's
// Down, counters or station id reach the other's records (R-21).
func TestAcctEqualNumericLabelsNeverCrossAttribute(t *testing.T) {
	l2tpUnit := newAcctUnitCapture(fixedAcctUnit(unitCounters(1100, 1200, 11, 12), nil))
	pppoeUnit := newAcctUnitCapture(fixedAcctUnit(unitCounters(2100, 2200, 21, 22), nil))
	var l2tpBinds, pppoeBinds atomic.Int32
	useCounterSource(t, subscriber.AccessL2TP, fixedCounterSource(l2tpUnit, &l2tpBinds))
	useCounterSource(t, subscriber.AccessPPPoE, fixedCounterSource(pppoeUnit, &pppoeBinds))
	acct, capture, bus := subscribedAccounting(t, 200*time.Millisecond)
	l2tpSess := l2tpAcctSession("l2tp-000102030405060708090a0b0c0d0e0f", 5, 1, "l2tp-twin")
	pppoeSess := pppoeAcctSession(5, "eth5", 1, "pppoe-twin")
	l2tpNet, pppoeNet := firstNetworkLifetime(t), firstNetworkLifetime(t)
	l2tpClass, pppoeClass := []byte("bill:l2tp-twin"), []byte{0x70, 0xff, 0x00, 0x01}
	storeAcctClass(t, l2tpSess.ID, l2tpClass)
	storeAcctClass(t, pppoeSess.ID, pppoeClass)

	emitAssigned(t, bus, &subevents.SessionIPAssignedPayload{
		Session: l2tpSess, Address: acctFixtureAddress, NetworkLifetime: l2tpNet,
		BaselineCounters: measuredSample(100, 200, 1, 2), CallingStationID: "5551234",
	})
	emitAssigned(t, bus, &subevents.SessionIPAssignedPayload{
		Session: pppoeSess, Address: acctFixtureAddress.Next(), NetworkLifetime: pppoeNet,
		BaselineCounters: measuredSample(100, 200, 1, 2), CallingStationID: pppoeSess.MAC.String(),
	})
	l2tpStart := waitSourceRecord(t, capture, radius.AcctStatusStart, "l2tp-twin")
	pppoeStart := waitSourceRecord(t, capture, radius.AcctStatusStart, "pppoe-twin")
	if l2tpStart.sessionID == pppoeStart.sessionID {
		t.Fatalf("both sessions share Acct-Session-Id %q", l2tpStart.sessionID)
	}
	for _, start := range []capturedAcct{l2tpStart, pppoeStart} {
		if !strings.HasPrefix(start.sessionID, "5-1-") {
			t.Fatalf("Acct-Session-Id %q, want the labels 5-1- as its Access-Request carried them", start.sessionID)
		}
	}
	for _, id := range []string{l2tpSess.ID, pppoeSess.ID} {
		// buildAcctPacket takes acct.mu itself, so the record is read under
		// the lock and the packet built after it is released.
		acct.mu.Lock()
		held := acct.sessions[id]
		acct.mu.Unlock()
		if held == nil {
			t.Fatalf("no accounting record for %s", id)
		}
		pkt := acct.buildAcctPacket(held, "counter-nas", nil, radius.AcctStatusStart, 0)
		if got := pkt.FindAttr(radius.AttrNASPort); len(got) != 4 || binary.BigEndian.Uint32(got) != 1 {
			t.Fatalf("%s NAS-Port = %v, want 1", id, got)
		}
	}

	l2tpUnit.measure(measuredSample(1100, 1200, 11, 12))
	emitDown(t, bus, &l2tpSess, l2tpevents.TerminateCauseLostCarrier, l2tpNet)
	l2tpStop := waitSourceRecord(t, capture, radius.AcctStatusStop, "l2tp-twin")
	assertCounterAttrs(t, l2tpStop, counterAttrs(iface.InterfaceStats{RxBytes: 1000, TxBytes: 1000, RxPackets: 10, TxPackets: 10}))
	if l2tpStop.terminateCause != uint32(l2tpevents.TerminateCauseLostCarrier) || l2tpStop.callingStationID != "5551234" {
		t.Fatalf("L2TP Stop cause %d station %q, want Lost Carrier and 5551234", l2tpStop.terminateCause, l2tpStop.callingStationID)
	}
	before := countStatus(capture, pppoeStart.sessionID, radius.AcctStatusInterimUpdate)
	pppoeInterim := capture.waitForCounterRecord(t, "a PPPoE Interim after the L2TP Stop", func(p capturedAcct) bool {
		return p.statusType == radius.AcctStatusInterimUpdate && p.sessionID == pppoeStart.sessionID &&
			countStatus(capture, pppoeStart.sessionID, radius.AcctStatusInterimUpdate) > before
	})
	assertCounterAttrs(t, pppoeInterim, counterAttrs(iface.InterfaceStats{RxBytes: 2000, TxBytes: 2000, RxPackets: 20, TxPackets: 20}))

	pppoeUnit.measure(measuredSample(2100, 2200, 21, 22))
	emitDown(t, bus, &pppoeSess, l2tpevents.TerminateCauseUserRequest, pppoeNet)
	pppoeStop := waitSourceRecord(t, capture, radius.AcctStatusStop, "pppoe-twin")
	assertCounterAttrs(t, pppoeStop, counterAttrs(iface.InterfaceStats{RxBytes: 2000, TxBytes: 2000, RxPackets: 20, TxPackets: 20}))
	if pppoeStop.terminateCause != uint32(l2tpevents.TerminateCauseUserRequest) || pppoeStop.callingStationID != pppoeSess.MAC.String() {
		t.Fatalf("PPPoE Stop cause %d station %q, want User Request and %s", pppoeStop.terminateCause, pppoeStop.callingStationID, pppoeSess.MAC)
	}
	if countStatus(capture, l2tpStart.sessionID, radius.AcctStatusStop) != 1 || countStatus(capture, pppoeStart.sessionID, radius.AcctStatusStop) != 1 {
		t.Fatal("each session must send exactly one Stop of its own")
	}
	// No record carries the other session's Class: each carries its own alone.
	assertAcctClass(t, "L2TP Start", l2tpStart, l2tpClass)
	assertAcctClass(t, "L2TP Stop", l2tpStop, l2tpClass)
	assertAcctClass(t, "PPPoE Start", pppoeStart, pppoeClass)
	assertAcctClass(t, "PPPoE Interim-Update", pppoeInterim, pppoeClass)
	assertAcctClass(t, "PPPoE Stop", pppoeStop, pppoeClass)
}
