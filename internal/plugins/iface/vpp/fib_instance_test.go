package ifacevpp

import (
	"net/netip"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/core/networkinstance"
)

// VALIDATES: spec-vrf-4a AC-12 -- the VPP backend refuses each read of a named instance,
// names it, says why and how to get the answer, and asks VPP nothing.
// PREVENTS: an empty table, or the default FIB, shown as the routes of the instance.
//
// MUTATION: have refuseNamedInstance return nil, or take its call out of one reader.
func TestVPPRefusesNamedInstance(t *testing.T) {
	channel := &routeChannel{}
	b := &vppBackendImpl{ch: channel, backendState: &backendState{names: newNameMap()}}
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
			t.Errorf("%s answered for red", name)
			continue
		}
		for _, want := range []string{`"red"`, "default FIB table", "set interface backend kernel"} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("%s: the refusal lacks %q: %v", name, want, err)
			}
		}
	}
	if len(channel.allRequests) != 0 {
		t.Errorf("a refused read sent VPP %d requests", len(channel.allRequests))
	}

	if _, err := b.ListKernelRoutes(networkinstance.Ref{}, "", 10); err != nil {
		t.Errorf("the default instance was refused: %v", err)
	}
}
