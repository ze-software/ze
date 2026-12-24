package iface_test

import (
	"errors"
	"net/netip"
	"testing"

	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/test/instanceroutes"
)

// VALIDATES: spec-vrf-4a AC-12 -- each reader of the routes and of the local addresses
// answers for the instance it is asked for, and the default instance keeps its answer.
// PREVENTS: a reader that drops its instance and answers from the main table, and a
// failed read that looks like an empty table.
//
// MUTATION: pass networkinstance.Ref{} to the backend in ListKernelRoutes, RouteLookup
// or AddressIsLocal of dispatch.go.
func TestReadersAnswerInstanceTable(t *testing.T) {
	const prefix = "198.51.100.0/24"
	mainAddress, redAddress := netip.MustParseAddr("192.0.2.1"), netip.MustParseAddr("192.0.2.2")
	unread := errors.New("the table of blue cannot be read")
	backend := &instanceroutes.Backend{
		Routes: map[string][]iface.KernelRoute{
			networkinstance.DefaultName: {{Destination: prefix, Device: "main0"}},
			"red":                       {{Destination: prefix, Device: "red0"}},
		},
		Local: map[string][]netip.Addr{networkinstance.DefaultName: {mainAddress}, "red": {redAddress}},
		Fail:  map[string]error{"blue": unread},
	}
	instanceroutes.Load(t, backend, "red", "blue")

	for _, want := range []struct {
		instance networkinstance.Ref
		device   string
		table    uint32
		own      netip.Addr
		other    netip.Addr
	}{
		{networkinstance.Ref{}, "main0", networkinstance.DefaultTableID, mainAddress, redAddress},
		{instanceroutes.Ref(t, "red"), "red0", 1001, redAddress, mainAddress},
	} {
		name := want.instance.Name()
		routes, err := iface.ListKernelRoutes(want.instance, "", 10)
		if err != nil {
			t.Fatal(err)
		}
		if len(routes) != 1 || routes[0].Device != want.device {
			t.Errorf("routes of %s = %+v, want the one of %s", name, routes, want.device)
		}
		route, err := iface.RouteLookup(want.instance, netip.MustParseAddr("198.51.100.7"))
		if err != nil {
			t.Fatal(err)
		}
		if route["interface"] != want.device || route["table"] != want.table {
			t.Errorf("lookup in %s = %v, want %s in table %d", name, route, want.device, want.table)
		}
		for address, isLocal := range map[netip.Addr]bool{want.own: true, want.other: false} {
			got, err := iface.AddressIsLocal(want.instance, address)
			if err != nil {
				t.Fatal(err)
			}
			if got != isLocal {
				t.Errorf("%s is local to %s = %v, want %v", address, name, got, isLocal)
			}
		}
	}

	blue := instanceroutes.Ref(t, "blue")
	if _, err := iface.ListKernelRoutes(blue, "", 10); !errors.Is(err, unread) {
		t.Errorf("list of an instance that cannot be read: %v", err)
	}
	if _, err := iface.RouteLookup(blue, mainAddress); !errors.Is(err, unread) {
		t.Errorf("lookup in an instance that cannot be read: %v", err)
	}
	if _, err := iface.AddressIsLocal(blue, mainAddress); !errors.Is(err, unread) {
		t.Errorf("address of an instance that cannot be read: %v", err)
	}
}
