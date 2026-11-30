// Design: docs/architecture/l2tp/bng-1-radius-attributes.md -- the Class every Accounting-Request echoes
// Related: acct.go -- acctSession.class, buildAcctPacket

package l2tpauthradius

import (
	"bytes"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/l2tp"
	l2tpevents "github.com/ze-software/ze/internal/component/l2tp/events"
	"github.com/ze-software/ze/internal/component/l2tp/subscriber"
	subevents "github.com/ze-software/ze/internal/component/l2tp/subscriber/events"
	"github.com/ze-software/ze/internal/component/radius"
)

// storeAcctClass stores Access-Accept metadata holding class for the session,
// as the auth handler does before the session is admitted, and clears it at
// cleanup.
func storeAcctClass(t *testing.T, subscriberID string, class ...[]byte) {
	t.Helper()
	l2tp.StoreSessionMetadata(subscriberID, &l2tp.AuthMetadata{Class: class})
	t.Cleanup(func() { l2tp.ClearSessionMetadata(subscriberID) })
}

// assertAcctClass fails unless record carries exactly want as its Class
// attributes, byte for byte and in order.
func assertAcctClass(t *testing.T, what string, record capturedAcct, want ...[]byte) {
	t.Helper()
	if len(record.class) != len(want) {
		t.Fatalf("%s Class: got %x, want %x", what, record.class, want)
	}
	for i := range want {
		if !bytes.Equal(record.class[i], want[i]) {
			t.Fatalf("%s Class %d: got %x, want %x", what, i, record.class[i], want[i])
		}
	}
}

// TestAcctEchoesClassUnmodified drives an L2TP and a PPPoE session through the
// subscriber events and reads each record the accounting server received.
// VALIDATES: AC-34 -- each Class of the Access-Accept is echoed unmodified, in
// order, by the Start, an Interim-Update and the Stop, for both access types.
// PREVENTS: a Class dropped, reordered or re-encoded on its way to the server,
// and a Class appearing on a session whose Access-Accept carried none.
// RFC requirement: RFC2865-5.25-3 positive -- for an L2TP and a PPPoE session
// whose stored Access-Accept metadata holds two Class values, one of them not
// UTF-8, the Accounting-Start, an Interim-Update and the Accounting-Stop each
// carry both as type 25 attributes, byte-equal and in the Access-Accept's
// order; a session whose Access-Accept carried none sends no type 25.
func TestAcctEchoesClassUnmodified(t *testing.T) {
	l2tpUnit := newAcctUnitCapture(fixedAcctUnit(unitCounters(1100, 1200, 11, 12), nil))
	pppoeUnit := newAcctUnitCapture(fixedAcctUnit(unitCounters(2100, 2200, 21, 22), nil))
	var binds atomic.Int32
	useCounterSource(t, subscriber.AccessL2TP, fixedCounterSource(l2tpUnit, &binds))
	useCounterSource(t, subscriber.AccessPPPoE, fixedCounterSource(pppoeUnit, &binds))
	_, capture, bus := subscribedAccounting(t, 200*time.Millisecond)
	first, second := []byte("bill:42"), []byte{0x00, 0xc3, 0x28, 0xff}
	l2tpSess := l2tpAcctSession("l2tp-000102030405060708090a0b0c0d0e0f", 7, 3, "class-l2tp")
	pppoeSess := pppoeAcctSession(9, "eth9", 4, "class-pppoe")
	plainSess := pppoeAcctSession(9, "eth9", 5, "class-none")
	storeAcctClass(t, l2tpSess.ID, first, second)
	storeAcctClass(t, pppoeSess.ID, first, second)

	cases := []struct {
		sess    subscriber.Session
		unit    *acctUnitCapture
		network l2tpevents.NetworkLifetime
		want    [][]byte
	}{
		{sess: l2tpSess, unit: l2tpUnit, network: firstNetworkLifetime(t), want: [][]byte{first, second}},
		{sess: pppoeSess, unit: pppoeUnit, network: firstNetworkLifetime(t), want: [][]byte{first, second}},
		{sess: plainSess, unit: pppoeUnit, network: firstNetworkLifetime(t)},
	}
	for _, c := range cases {
		emitAssigned(t, bus, &subevents.SessionIPAssignedPayload{
			Session: c.sess, Address: acctFixtureAddress, NetworkLifetime: c.network,
			BaselineCounters: measuredSample(100, 200, 1, 2),
		})
	}
	for _, c := range cases {
		user := c.sess.Username
		assertAcctClass(t, user+" Start", waitSourceRecord(t, capture, radius.AcctStatusStart, user), c.want...)
		assertAcctClass(t, user+" Interim-Update", waitSourceRecord(t, capture, radius.AcctStatusInterimUpdate, user), c.want...)
	}
	for _, c := range cases {
		c.unit.measure(measuredSample(1100, 1200, 11, 12))
		emitDown(t, bus, &c.sess, l2tpevents.TerminateCauseUserRequest, c.network)
		user := c.sess.Username
		assertAcctClass(t, user+" Stop", waitSourceRecord(t, capture, radius.AcctStatusStop, user), c.want...)
	}
}

// TestAcctClassKeptAcrossRenegotiationAndReauth replaces the stored metadata as
// a periodic re-authentication round does, republishes the assignment as an
// established session's renegotiation does, and clears the metadata as
// teardown does before the Stop.
// VALIDATES: AC-34 survivor -- the Interim-Update and the Stop still carry the
// Class of the Access-Accept the session was admitted under.
// PREVENTS: R-20, the accountant reading Class per record from the store.
func TestAcctClassKeptAcrossRenegotiationAndReauth(t *testing.T) {
	unit := newAcctUnitCapture(fixedAcctUnit(unitCounters(1100, 1200, 11, 12), nil))
	var binds atomic.Int32
	useCounterSource(t, subscriber.AccessPPPoE, fixedCounterSource(unit, &binds))
	_, capture, bus := subscribedAccounting(t, 200*time.Millisecond)
	sess := pppoeAcctSession(6, "eth6", 2, "class-reauth")
	admitted := []byte("bill:admitted")
	storeAcctClass(t, sess.ID, admitted)
	network := firstNetworkLifetime(t)
	assigned := &subevents.SessionIPAssignedPayload{
		Session: sess, Address: acctFixtureAddress, NetworkLifetime: network,
		BaselineCounters: measuredSample(100, 200, 1, 2),
	}
	emitAssigned(t, bus, assigned)
	start := waitSourceRecord(t, capture, radius.AcctStatusStart, "class-reauth")
	assertAcctClass(t, "Start", start, admitted)

	// A periodic re-authentication round's Access-Accept stores its own.
	l2tp.StoreSessionMetadata(sess.ID, &l2tp.AuthMetadata{Class: [][]byte{[]byte("bill:reauth")}})
	// An established session's renegotiation republishes its assignment.
	emitAssigned(t, bus, assigned)
	before := countStatus(capture, start.sessionID, radius.AcctStatusInterimUpdate)
	interim := capture.waitForCounterRecord(t, "an Interim-Update after the re-authentication", func(p capturedAcct) bool {
		return p.statusType == radius.AcctStatusInterimUpdate && p.sessionID == start.sessionID &&
			countStatus(capture, start.sessionID, radius.AcctStatusInterimUpdate) > before
	})
	assertAcctClass(t, "Interim-Update after re-authentication", interim, admitted)

	// Teardown clears the metadata before the Stop is built.
	l2tp.ClearSessionMetadata(sess.ID)
	unit.measure(measuredSample(1100, 1200, 11, 12))
	emitDown(t, bus, &sess, l2tpevents.TerminateCauseUserRequest, network)
	stop := waitSourceRecord(t, capture, radius.AcctStatusStop, "class-reauth")
	assertAcctClass(t, "Stop", stop, admitted)
	if countStatus(capture, start.sessionID, radius.AcctStatusStart) != 1 {
		t.Fatal("the renegotiation's repeated assignment sent a second Start")
	}
}
