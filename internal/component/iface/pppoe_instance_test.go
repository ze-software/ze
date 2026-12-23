// Design: docs/architecture/iface/management.md -- a PPPoE session in a named network instance
// Related: instance_route_test.go -- tableKernel, which holds routes for each table

package iface

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"sync"
	"testing"
	"testing/synctest"

	"github.com/ze-software/ze/internal/component/config/system"
	"github.com/ze-software/ze/internal/core/rtproto"
)

const pppSessionDevice = "pppoe0"

// tableWriter is the writer of a session whose device is in a tableKernel. It logs each
// write in the log of the kernel, beside the join.
type tableWriter struct {
	logicalNativeWriter
	k *tableKernel
}

func (w tableWriter) SetMTU(context.Context, int) error { return w.k.write("mtu") }
func (w tableWriter) SetAdminUp(context.Context) error  { return w.k.write("session up") }
func (w tableWriter) AddAddressP2P(context.Context, netip.Prefix, netip.Prefix) error {
	return w.k.write("address")
}

func (w tableWriter) AddRoute(ctx context.Context, destination netip.Prefix, gateway netip.Addr, metric int, proto rtproto.Proto) error {
	return w.AddRouteInTable(ctx, destination, gateway, metric, proto, mainRouteTable)
}

func (w tableWriter) RemoveRoute(ctx context.Context, destination netip.Prefix, gateway netip.Addr, metric int, proto rtproto.Proto) error {
	return w.RemoveRouteInTable(ctx, destination, gateway, metric, proto, mainRouteTable)
}

func (w tableWriter) AddRouteInTable(_ context.Context, destination netip.Prefix, gateway netip.Addr, metric int, proto rtproto.Proto, table uint32) error {
	if err := w.k.write("route", fmt.Sprint(table)); err != nil {
		return err
	}
	return w.k.AddRouteInTable(pppSessionDevice, destination.String(), gateway.String(), metric, proto, table)
}

func (w tableWriter) RemoveRouteInTable(_ context.Context, destination netip.Prefix, gateway netip.Addr, metric int, proto rtproto.Proto, table uint32) error {
	return w.k.RemoveRouteInTable(pppSessionDevice, destination.String(), gateway.String(), metric, proto, table)
}

func newSessionKernel(t *testing.T) *tableKernel {
	t.Helper()
	k := newTableKernel(t, fakeIface{name: pppSessionDevice, linkType: "ppp", index: 9, state: LinkStateDown})
	SetEventBus(&testEventBus{}) // newInstanceKernel puts the bus of before back.
	return k
}

// startSession starts a client in place, with a session that has a DNS server.
func startSession(t *testing.T, k *tableKernel, place instancePlace) (*PPPoEClient, *system.Resolvers) {
	t.Helper()
	session := pppoeTestSession(make(chan struct{}))
	session.NativeWriter = tableWriter{k: k}
	session.PrimaryDNS = netip.MustParseAddr("192.0.2.53")
	resolvers := &system.Resolvers{}
	client := NewPPPoEClient(PPPoEClientConfig{
		Name: pppSessionDevice, RoutePriority: 73, Timing: testPPPoETiming,
		Instance: place.Instance, InstanceTable: place.Table,
	}, &fakeDialer{sess: session}, discardLog())
	client.resolvers = resolvers
	client.Start()
	t.Cleanup(func() {
		if err := client.Stop(); err != nil {
			t.Error(err)
		}
	})
	synctest.Wait()
	return client, resolvers
}

func sessionRoute() routeCall {
	return routeCall{pppSessionDevice, defaultRouteV4, "192.0.2.1", 73, rtproto.Iface}
}

// TestPPPoESessionJoinsInstance starts a session in an instance, and drops its route as a
// move of the device does.
//
// VALIDATES: spec-vrf-3 AC-18 -- the device is in the instance before it is up and before it
// has an address, and the default route is in the table of the instance.
// PREVENTS: an uplink that runs in the default instance first, and a DNS server of a
// customer that the router asks.
// MUTATION: move the joinInstance call of runSession after SetAdminUp, remove the instance
// branch of addNativeRoute, the guard of leaseDNS, or the addNativeRoute call of
// recheckInstance: each is red.
func TestPPPoESessionJoinsInstance(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		k := newSessionKernel(t)
		client, resolvers := startSession(t, k, instancePlace{Instance: "red", Table: redTable})
		want := []string{"join " + pppSessionDevice + " red", "mtu", "session up", "address", "route 1001"}
		if !slices.Equal(k.log, want) {
			t.Fatalf("writes %q, want %q", k.log, want)
		}
		k.wantRoutes("session up", redTable, sessionRoute())
		if got := recordsOf(resolvers, "ppp"); got != 0 {
			t.Fatalf("%d DNS leases of a member, want 0", got)
		}

		clear(k.routes)
		var mu sync.Mutex
		recheckPPPoEClients(map[string]*PPPoEClient{pppSessionDevice: client}, &mu)
		synctest.Wait()
		k.wantRoutes("checked again", redTable, sessionRoute())
	})
}

// TestPPPoESessionEndsOutsideInstance refuses the join, and then moves the device of a
// client away.
//
// VALIDATES: spec-vrf-3 AC-18 -- a session that cannot join ends, with the reason.
// PREVENTS: a customer uplink that carries packets in the default instance.
// MUTATION: ignore the error of joinInstance in runSession, or remove the table comparison
// of recheckInstance, and it is red.
func TestPPPoESessionEndsOutsideInstance(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		k := newSessionKernel(t)
		k.fail = func(int, string) bool { return true }
		client, _ := startSession(t, k, instancePlace{Instance: "red", Table: redTable})
		if slices.Contains(k.log, "mtu") || slices.Contains(k.log, "session up") {
			t.Fatalf("writes %q after a refused join, want none", k.log)
		}
		if err := client.joinInstance(); !errors.Is(err, errInstanceWrite) {
			t.Fatalf("join answers %v, want the cause %v", err, errInstanceWrite)
		}
		var route netip.Addr
		if err := client.recheckInstance(&route, netip.Addr{}); !errors.Is(err, errOutsideInstance) {
			t.Fatalf("a device outside its instance answers %v, want %v", err, errOutsideInstance)
		}
	})
}

// TestPPPoESessionWithoutInstance starts a session in the default instance.
//
// VALIDATES: spec-vrf-3 step 5 -- with no instance the writes are those of before.
// PREVENTS: a join, or a read of the interfaces, for a session of the default instance.
// MUTATION: remove the guard on an empty Instance in joinInstance, and it is red.
func TestPPPoESessionWithoutInstance(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		k := newSessionKernel(t)
		_, resolvers := startSession(t, k, instancePlace{})
		if want := []string{"mtu", "session up", "address", "route 0"}; !slices.Equal(k.log, want) {
			t.Fatalf("writes %q, want %q", k.log, want)
		}
		if k.reads != 0 {
			t.Fatalf("%d reads of the interfaces, want 0", k.reads)
		}
		if got := recordsOf(resolvers, "ppp"); got != 1 {
			t.Fatalf("%d DNS leases, want 1", got)
		}
	})
}

// TestPPPoEClientRestartsForInstance compares a running client with a new config.
//
// VALIDATES: spec-vrf-3 AC-11 -- a client that moves to another instance starts again.
// PREVENTS: a session that stays in the instance the config took it out of.
// MUTATION: remove the comparison of the place in pppoeNeedsRestart, and it is red.
func TestPPPoEClientRestartsForInstance(t *testing.T) {
	entry := &pppoeClientEntry{Name: pppSessionDevice, SourceInterface: "eth1"}
	red, blue := instancePlace{Instance: "red", Table: redTable}, instancePlace{Instance: "blue", Table: blueTable}
	for _, step := range []struct {
		name     string
		from, to instancePlace
		restart  bool
	}{
		{"stays in red", red, red, false},
		{"stays in the default instance", instancePlace{}, instancePlace{}, false},
		{"red to blue", red, blue, true},
		{"red to the default instance", red, instancePlace{}, true},
		{"another table", red, instancePlace{Instance: "red", Table: blueTable}, true},
	} {
		running := pppoeConfigIn(step.from, entry)
		if got := pppoeNeedsRestart(&running, step.to, entry); got != step.restart {
			t.Errorf("%s: restart %v, want %v", step.name, got, step.restart)
		}
	}
}

// TestRARDNSSIgnoresMember receives the same DNS option on a session of an instance and on
// one of the default instance.
//
// VALIDATES: spec-vrf-3 AC-18 -- a DNS server learned on a member is not one of the router.
// PREVENTS: the router asking the server of a customer.
// MUTATION: remove the DeleteFunc of setTargets, and it is red.
func TestRARDNSSIgnoresMember(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p, resolvers := newTestRARDNSS(t)
		cfg := pppoeRATargets()
		p.setTargets(cfg)
		option := userOptEvent(t, pppSessionDevice, rdnssOption(t, 600, "2001:db8::53"))
		p.handle(option)
		if got := len(raRecords(resolvers)); got != 1 {
			t.Fatalf("%d records in the default instance, want 1", got)
		}
		cfg.Instances = instancesConfig(t, instance("red", redTable, pppSessionDevice)).Instances
		p.setTargets(cfg)
		p.handle(option)
		if got := len(raRecords(resolvers)); got != 0 {
			t.Fatalf("%d records after the session joined an instance, want 0", got)
		}
	})
}
