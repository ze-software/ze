// Design: docs/architecture/l2tp/bng-5-pppoe.md -- the MTU of a subscriber's VPP interface
// Related: session.go -- SetMTU, which the PPP driver calls with the negotiated size
// Related: factory_test.go -- factoryHarness, which answers the VPP API
//
// VALIDATES: the MTU that reaches VPP for a session whose negotiated size is
// below the one the interface was created with.
// PREVENTS: an RFC 1332 Section 2.1 claim for the VPP data plane that rests on
// the 1492 of the creation, which every session gets before LCP.

package vpp

import (
	"context"
	"reflect"
	"testing"

	interfaces "go.fd.io/govpp/binapi/interface"
)

// TestRFC1332VPPIsAskedForTheNegotiatedMTU creates a session and then sets the
// MTU as the PPP driver does for a subscriber with an MRU of 1400.
//
// RFC requirement: RFC1332-2.1-3 negative -- on a PPPoE session that VPP created, SetMTU(1400) sends VPP one SwInterfaceSetMtu, for the interface of that session, with 1400 for L3, 1400 for IPv4 and 1400 for IPv6, not the 1492 of the creation. This test answers for VPP and sends no packet
func TestRFC1332VPPIsAskedForTheNegotiatedMTU(t *testing.T) {
	h := &factoryHarness{}
	opened, err := openWithOps(context.Background(), factoryRequest(), h.ops())
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := opened.Dataplane().Close(); err != nil {
			t.Error(err)
		}
	}()

	created := len(h.requests)
	if err := opened.Dataplane().SetMTU(1400); err != nil {
		t.Fatal(err)
	}
	var asked []interfaces.SwInterfaceSetMtu
	for _, message := range h.requests[created:] {
		if request, ok := message.(*interfaces.SwInterfaceSetMtu); ok {
			asked = append(asked, *request)
		}
	}
	// VPP reads the four values as L3, IPv4, IPv6 and MPLS.
	want := []interfaces.SwInterfaceSetMtu{{SwIfIndex: 73, Mtu: []uint32{1400, 1400, 1400, 0}}}
	if !reflect.DeepEqual(asked, want) {
		t.Fatalf("SetMTU(1400) asked VPP for %+v, want %+v", asked, want)
	}
}
