// Related: inbound_admission.go -- the two budgets these tests spend

package engine

import (
	"encoding/binary"
	"testing"
)

// VALIDATES: datagrams that name no IKE SA are limited, and a datagram of an SA
// that Ze holds is still worked on when they spent their whole budget.
// PREVENTS: a flood of 100 junk datagrams a second stopping the liveness checks
// and rekeys of every tunnel.
func TestAFloodFromStrangersDoesNotStopATunnel(t *testing.T) {
	table := NewSATable()
	initiator, responder := [8]byte{1}, [8]byte{2}
	if !table.Insert(&SA{InitiatorSPI: initiator, ResponderSPI: responder}) {
		t.Fatal("the SA was not inserted")
	}
	admission := newInboundAdmission()

	admitted := 0
	for i := range 10 * strangerBurst {
		var unknown [8]byte
		binary.BigEndian.PutUint64(unknown[:], uint64(i)+1<<32)
		if admission.admits(table, unknown, [8]byte{}, false) {
			admitted++
		}
	}
	// The flood can last long enough to earn a few datagrams back.
	if admitted > strangerBurst+strangerRate {
		t.Errorf("%d datagrams of strangers were worked on, want about %d", admitted, strangerBurst)
	}
	if !admission.admits(table, initiator, responder, false) {
		t.Error("the flood stopped a datagram of a tunnel that is up")
	}
}

// VALIDATES: a zero-rSPI response (COOKIE or INVALID_KE_PAYLOAD) for a held
// initiator SA uses the known budget rather than the stranger budget, while a
// zero-rSPI request with the same initiator SPI or a zero-rSPI response with an
// unknown initiator SPI stays in the stranger budget.
// PREVENTS: stranger floods throttling RFC 7296 COOKIE and INVALID_KE_PAYLOAD
// responses to Ze's half-open initiator SAs.
func TestZeroRSPIResponseToHeldInitiatorSAIsAdmittedWhenStrangerIsDrained(t *testing.T) {
	table := NewSATable()
	initiator := [8]byte{10, 20, 30, 40, 50, 60, 70, 80}
	if !table.Insert(&SA{InitiatorSPI: initiator, ResponderSPI: [8]byte{}, IsInitiator: true}) {
		t.Fatal("the initiator SA was not inserted")
	}
	unknown := [8]byte{99, 98, 97, 96, 95, 94, 93, 92}

	admission := newInboundAdmission()
	for range strangerBurst + strangerRate {
		admission.stranger.allow()
	}
	if admission.stranger.allow() {
		t.Fatal("setup: stranger bucket was not drained")
	}

	if !admission.admits(table, initiator, [8]byte{}, true) {
		t.Error("zero-rSPI response for a held initiator SA was throttled by empty stranger bucket")
	}
	if admission.admits(table, initiator, [8]byte{}, false) {
		t.Error("zero-rSPI request with held initiator SPI was admitted despite empty stranger bucket")
	}
	if admission.admits(table, unknown, [8]byte{}, true) {
		t.Error("zero-rSPI response with unknown initiator SPI was admitted despite empty stranger bucket")
	}
}
