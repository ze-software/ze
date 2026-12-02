// Design: docs/architecture/l2tp/bng-1-radius-attributes.md -- accounting counters and Gigawords
// Related: acct_subevents_fixture_test.go -- the registered counter source these tests answer from
// RFC: standards/rfc/short/rfc2869.md -- Acct-Input-Gigawords (Section 5.1), Acct-Output-Gigawords (Section 5.2)

package l2tpauthradius

import (
	"encoding/binary"
	"sync/atomic"
	"testing"
	"time"

	l2tpevents "github.com/ze-software/ze/internal/component/l2tp/events"
	"github.com/ze-software/ze/internal/component/l2tp/subscriber"
	subevents "github.com/ze-software/ze/internal/component/l2tp/subscriber/events"
	"github.com/ze-software/ze/internal/component/radius"
)

const gigaword = uint64(1) << 32

// gigawordCase is one reading above the baseline and the four attributes it
// must encode as.
type gigawordCase struct {
	above     uint64
	octets    uint32
	gigawords uint32 // 0 means the attribute is absent
}

var gigawordCases = []gigawordCase{
	{above: gigaword - 1, octets: 0xFFFFFFFF, gigawords: 0},
	{above: gigaword, octets: 0, gigawords: 1},
	{above: 3*gigaword + 7, octets: 7, gigawords: 3},
}

func attrUint32(t *testing.T, pkt *radius.Packet, attr uint8) (uint32, bool) {
	t.Helper()
	value := pkt.FindAttr(attr)
	if value == nil {
		return 0, false
	}
	if len(value) != 4 {
		t.Fatalf("attribute %d is %d octets, want 4", attr, len(value))
	}
	return binary.BigEndian.Uint32(value), true
}

func checkGigawords(t *testing.T, pkt *radius.Packet, what string, want gigawordCase) {
	t.Helper()
	for _, pair := range [][2]uint8{
		{radius.AttrAcctInputOctets, radius.AttrAcctInputGigawords},
		{radius.AttrAcctOutputOctets, radius.AttrAcctOutputGigawords},
	} {
		octets, present := attrUint32(t, pkt, pair[0])
		if !present || octets != want.octets {
			t.Fatalf("%s: attribute %d = %d (present %v), want %d", what, pair[0], octets, present, want.octets)
		}
		gigawords, present := attrUint32(t, pkt, pair[1])
		if want.gigawords == 0 {
			if present {
				t.Fatalf("%s: attribute %d present (%d) on a count that never wrapped", what, pair[1], gigawords)
			}
			continue
		}
		if !present || gigawords != want.gigawords {
			t.Fatalf("%s: attribute %d = %d (present %v), want %d", what, pair[1], gigawords, present, want.gigawords)
		}
	}
}

// startGigawordSession starts a PPPoE session whose source answers unit and
// whose baseline is base octets in each direction, and answers its record.
func startGigawordSession(t *testing.T, acct *radiusAcct, capture *acctCapture, bus *acctBus, sid uint16, base uint64) (*acctSession, subscriber.Session, l2tpevents.NetworkLifetime) {
	t.Helper()
	sess := pppoeAcctSession(4, "eth4", sid, "pppoe-giga")
	sess.Username += string(rune('a' + sid))
	network := firstNetworkLifetime(t)
	emitAssigned(t, bus, &subevents.SessionIPAssignedPayload{
		Session: sess, Address: acctFixtureAddress, NetworkLifetime: network,
		BaselineCounters: measuredSample(base, base, 1, 1),
	})
	waitSourceRecord(t, capture, radius.AcctStatusStart, sess.Username)
	acct.mu.Lock()
	held := acct.sessions[sess.ID]
	acct.mu.Unlock()
	if held == nil {
		t.Fatalf("no accounting record for %s", sess.ID)
	}
	return held, sess, network
}

// RFC requirement: RFC2869-x-2 positive -- a PPPoE session's Interim-Updates and Stop, counted from its registered counter source above the baseline, carry Acct-Input-Gigawords as the number of 2^32 wraps (none, 1, 3) and Acct-Input-Octets as the count modulo 2^32, for a baseline below and above 2^32.
// RFC requirement: RFC2869-5.2-1 positive -- the same records carry Acct-Output-Gigawords as the number of 2^32 wraps of the output count above the baseline and Acct-Output-Octets as the count modulo 2^32.
// VALIDATES: AC-32 -- Gigawords on PPPoE Interim-Update and Stop records count
// the wraps above the network's baseline, for a session whose baseline is
// itself above 2^32 as well.
// PREVENTS: Gigawords counted from the counter's zero, or a count truncated to
// 32 bits with no wrap reported.
func TestAcctPPPoEGigawordBoundary(t *testing.T) {
	for _, base := range []uint64{100, 5*gigaword + 3} {
		unit := newSettableUnit(unitCounters(base, base, 1, 1))
		var binds atomic.Int32
		useCounterSource(t, subscriber.AccessPPPoE, fixedCounterSource(unit, &binds))
		acct, capture, bus := subscribedAccounting(t, time.Hour)
		held, sess, network := startGigawordSession(t, acct, capture, bus, uint16(base%7)+1, base)
		for _, want := range gigawordCases {
			unit.set(unitCounters(base+want.above, base+want.above, 2, 2))
			pkt := acct.buildAcctPacket(held, "counter-nas", nil, radius.AcctStatusInterimUpdate, 0)
			checkGigawords(t, pkt, "Interim-Update", want)
		}
		last := gigawordCases[len(gigawordCases)-1]
		unit.measure(measuredSample(base+last.above, base+last.above, 2, 2))
		emitDown(t, bus, &sess, l2tpevents.TerminateCauseUserRequest, network)
		stop := waitSourceRecord(t, capture, radius.AcctStatusStop, sess.Username)
		assertCounterAttrs(t, stop, map[uint8]uint32{
			radius.AttrAcctInputOctets: last.octets, radius.AttrAcctOutputOctets: last.octets,
			radius.AttrAcctInputGigawords: last.gigawords, radius.AttrAcctOutputGigawords: last.gigawords,
			radius.AttrAcctInputPackets: 1, radius.AttrAcctOutputPackets: 1,
		})
	}
}

// RFC requirement: RFC2869-x-2 negative -- the Accounting-Start of a PPPoE session whose baseline counters are above 2^32 carries no Acct-Input-Gigawords.
// RFC requirement: RFC2869-5.2-1 negative -- the same Accounting-Start carries no Acct-Output-Gigawords.
// VALIDATES: AC-32 survivor -- both rows allow Gigawords only where
// Acct-Status-Type is Stop or Interim-Update.
// PREVENTS: a Start reporting the baseline's wraps as service delivered.
func TestAcctPPPoEStartCarriesNoGigawords(t *testing.T) {
	base := 5*gigaword + 3
	unit := newSettableUnit(unitCounters(base+3*gigaword, base+3*gigaword, 2, 2))
	var binds atomic.Int32
	useCounterSource(t, subscriber.AccessPPPoE, fixedCounterSource(unit, &binds))
	acct, capture, bus := subscribedAccounting(t, time.Hour)
	held, _, _ := startGigawordSession(t, acct, capture, bus, 1, base)
	start := waitSourceRecord(t, capture, radius.AcctStatusStart, held.username)
	for _, attr := range []uint8{radius.AttrAcctInputGigawords, radius.AttrAcctOutputGigawords} {
		if _, present := start.numericAttrs[attr]; present {
			t.Fatalf("Accounting-Start carries attribute %d", attr)
		}
	}
	pkt := acct.buildAcctPacket(held, "counter-nas", nil, radius.AcctStatusStart, 0)
	for _, attr := range []uint8{radius.AttrAcctInputGigawords, radius.AttrAcctOutputGigawords} {
		if value := pkt.FindAttr(attr); value != nil {
			t.Fatalf("a built Accounting-Start carries attribute %d = %x", attr, value)
		}
	}
}
