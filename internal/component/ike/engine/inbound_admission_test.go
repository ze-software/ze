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
		if admission.admits(table, unknown, [8]byte{}) {
			admitted++
		}
	}
	// The flood can last long enough to earn a few datagrams back.
	if admitted > strangerBurst+strangerRate {
		t.Errorf("%d datagrams of strangers were worked on, want about %d", admitted, strangerBurst)
	}
	if !admission.admits(table, initiator, responder) {
		t.Error("the flood stopped a datagram of a tunnel that is up")
	}
}
