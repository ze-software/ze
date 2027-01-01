// Design: docs/architecture/rsvpte/mpls-rsvp-te.md -- what a sender that is not trusted can make RSVP-TE hold
// Related: fsm.go -- hasRoom, the bound on received LSPs
// Related: peer_identity.go -- refreshLocalAddresses, one read for many messages

package rsvpte

import (
	"errors"
	"net/netip"
	"testing"
	"time"
)

// VALIDATES: the table refuses a new received LSP at receivedLSPsMax, still takes
// the refresh of one it has, and has room again when one leaves.
// PREVENTS: forged PATH messages filling the memory of the router for two days.
func TestReceivedLSPsAreBounded(t *testing.T) {
	table := newLSPTable()
	key := func(i int) lspKey {
		return lspKey{TunnelEndpoint: netip.AddrFrom4([4]byte{10, 2, byte(i >> 8), byte(i)}), LSPID: 1}
	}
	for i := range receivedLSPsMax {
		if !table.hasRoom(key(i)) {
			t.Fatalf("LSP %d is refused below the bound", i)
		}
		table.GetOrCreate(key(i))
	}
	if table.hasRoom(key(receivedLSPsMax)) {
		t.Error("a new LSP past the bound has room")
	}
	if !table.hasRoom(key(0)) {
		t.Error("the refresh of an LSP the table holds is refused")
	}
	table.Remove(key(0))
	if !table.hasRoom(key(receivedLSPsMax)) {
		t.Error("the place of a removed LSP did not come back")
	}
}

// countingTransport counts the reads of the router's addresses.
type countingTransport struct {
	Transport
	reads int
	err   error
}

func (c *countingTransport) LocalAddresses() ([]InterfaceAddress, error) {
	c.reads++
	return nil, c.err
}

// VALIDATES: one read of the addresses serves the messages that follow it at once,
// and a failed read serves none.
func TestOneAddressReadServesManyMessages(t *testing.T) {
	transport := &countingTransport{}
	e := &engine{transport: transport}
	e.peers.fresh = time.Hour
	for range 100 {
		if err := e.refreshLocalAddresses(); err != nil {
			t.Fatal(err)
		}
	}
	if transport.reads != 1 {
		t.Errorf("100 messages read the addresses %d times", transport.reads)
	}

	e.peers.fresh = 0
	transport.err = errors.New("no answer")
	if err := e.refreshLocalAddresses(); !errors.Is(err, transport.err) {
		t.Errorf("a failed read answers %v", err)
	}
	e.peers.fresh = time.Hour
	if err := e.refreshLocalAddresses(); !errors.Is(err, transport.err) {
		t.Errorf("the message after a failed read gets %v, want another read", err)
	}
}
