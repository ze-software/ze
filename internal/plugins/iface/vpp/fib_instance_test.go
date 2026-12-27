package ifacevpp

import (
	"net/netip"
	"strings"
	"testing"

	"go.fd.io/govpp/binapi/ip"

	"github.com/ze-software/ze/internal/core/networkinstance"
)

// VALIDATES: spec-vrf Phase A (AC-4) -- the VPP backend resolves a named
// instance to its configured VPP FIB table, refuses when VPP does not hold
// that table, and queries that table when present.
// PREVENTS: an empty table, or the default FIB, shown as the routes of the instance.
func TestVPPRefusesNamedInstance(t *testing.T) {
	ch := newVRFMockChannel()
	b := &vppBackendImpl{ch: ch, backendState: &backendState{names: newNameMap()}}
	b.populate.Do(func() {})
	registry, err := networkinstance.NewRegistry([]networkinstance.Instance{{Name: "red", TableID: 1001}})
	if err != nil {
		t.Fatal(err)
	}
	red, err := registry.Ref("red")
	if err != nil {
		t.Fatal(err)
	}
	address := netip.MustParseAddr("192.0.2.1")

	_, listErr := b.ListKernelRoutes(red, "", 10)
	_, lookupErr := b.RouteLookup(red, address)
	_, localErr := b.AddressIsLocal(red, address)
	for name, err := range map[string]error{"ListKernelRoutes": listErr, "RouteLookup": lookupErr, "AddressIsLocal": localErr} {
		if err == nil {
			t.Errorf("%s answered for red when VPP lacked table 1001", name)
			continue
		}
		for _, want := range []string{`"red"`, "IPv4 FIB table 1001", "ze show network instance"} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("%s: the refusal lacks %q: %v", name, want, err)
			}
		}
	}

	if _, err := b.ListKernelRoutes(networkinstance.Ref{}, "", 10); err != nil {
		t.Errorf("the default instance was refused: %v", err)
	}

	ch.tables[vrfTableKey{tableID: 1001, isIP6: false}] = ip.IPTable{TableID: 1001, IsIP6: false, Name: "red"}
	ch.tables[vrfTableKey{tableID: 1001, isIP6: true}] = ip.IPTable{TableID: 1001, IsIP6: true, Name: "red"}
	rRed := makeIP4Route(t, "192.0.2.0/24", "", 2, 1)
	rRed.Route.TableID = 1001
	ch.v4Details = []ip.IPRouteV2Details{rRed}

	routes, err := b.ListKernelRoutes(red, "", 10)
	if err != nil {
		t.Fatalf("ListKernelRoutes(red) failed once table 1001 existed: %v", err)
	}
	if len(routes) != 1 || routes[0].Destination != "192.0.2.0/24" {
		t.Fatalf("ListKernelRoutes(red) = %+v, want table 1001 route", routes)
	}
}
