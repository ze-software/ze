//go:build linux

package ifacenetlink

import (
	"encoding/binary"
	"encoding/json"
	"net"
	"slices"
	"testing"
	"time"

	"github.com/vishvananda/netlink"
	"github.com/vishvananda/netlink/nl"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/component/iface"
	ifaceevents "github.com/ze-software/ze/internal/core/iface/events"
	"github.com/ze-software/ze/internal/core/rtproto"
)

// routerEvents counts the router-discovered and router-lost events the bus
// recorded.
func routerEvents(bus *collectingEventBus) (discovered, lost int) {
	for _, event := range bus.snapshot() {
		switch event.EventType {
		case ifaceevents.EventRouterDiscovered:
			discovered++
		case ifaceevents.EventRouterLost:
			lost++
		}
	}
	return discovered, lost
}

// TestNeighbourUpdateRouterEvents drives the monitor's handleNeighUpdate with
// the neighbor updates the neighbor table watch also reads: none of the
// updates of a neighbor that the kernel has no default route through, a named
// Link-Local PERMANENT entry included, emits a router event. The default route
// emits one discovered event, and the deletion of the neighbor entry by an
// operator one lost event.
func TestNeighbourUpdateRouterEvents(t *testing.T) {
	m, bus := newTestMonitor()
	m.linkNames.Store(7, "eth0")

	const global, mac, other = "2001:db8:1::9", "02:00:00:00:00:09", "02:00:00:00:00:0a"
	for _, update := range []netlink.NeighUpdate{
		neighUpdate(unix.RTM_NEWNEIGH, global, mac, netlink.NUD_REACHABLE),
		neighUpdate(unix.RTM_NEWNEIGH, global, mac, netlink.NUD_STALE),
		neighUpdate(unix.RTM_NEWNEIGH, global, other, netlink.NUD_STALE),
		neighUpdate(unix.RTM_NEWNEIGH, global, "", netlink.NUD_FAILED),
		neighUpdate(unix.RTM_NEWNEIGH, "fe80::9", other, netlink.NUD_PERMANENT),
		neighUpdate(unix.RTM_DELNEIGH, global, other, netlink.NUD_REACHABLE),
		neighUpdate(unix.RTM_NEWNEIGH, "192.0.2.9", mac, netlink.NUD_REACHABLE),
	} {
		m.handleNeighUpdate(update)
	}
	if discovered, lost := routerEvents(bus); discovered != 0 || lost != 0 {
		t.Fatalf("updates without a default route emitted %d discovered and %d lost router events, want none", discovered, lost)
	}

	router := neighUpdate(unix.RTM_NEWNEIGH, "fe80::9", other, netlink.NUD_REACHABLE)
	router.Flags = netlink.NTF_ROUTER
	m.handleNeighUpdate(router) // the flag alone is no default route
	m.handleRouterRoutes(learned("fe80::9"))
	m.handleNeighUpdate(router) // a repeat announces nothing new
	if discovered, lost := routerEvents(bus); discovered != 1 || lost != 0 {
		t.Fatalf("after the default route: %d discovered, %d lost; want 1 and 0", discovered, lost)
	}

	// The two messages of "ip neigh del", in the order the kernel sends them. The failure
	// leaves the router flag on the entry.
	for _, message := range []uint16{unix.RTM_NEWNEIGH, unix.RTM_DELNEIGH} {
		failed := neighUpdate(message, "fe80::9", "", netlink.NUD_FAILED)
		failed.Flags = netlink.NTF_ROUTER
		m.handleNeighUpdate(failed)
	}
	if discovered, lost := routerEvents(bus); discovered != 1 || lost != 1 {
		t.Fatalf("after delete: %d discovered, %d lost; want 1 and 1", discovered, lost)
	}
}

const routerLinkIndex = 7 // The link of neighUpdate.

// routerUpdate is the neighbor entry of the router ip after its advertisement.
func routerUpdate(ip string) netlink.NeighUpdate {
	update := neighUpdate(unix.RTM_NEWNEIGH, ip, "02:00:00:00:00:0a", netlink.NUD_STALE)
	update.Flags = netlink.NTF_ROUTER
	return update
}

// learned is the default route that the kernel writes for an advertisement of the router ip.
func learned(ip string) routerRoutes {
	return routerRoutes{changes: []routerRoute{{index: routerLinkIndex, gateway: ip, added: true}}}
}

// unlearned is the deletion of that route.
func unlearned(ip string) routerRoutes {
	return routerRoutes{changes: []routerRoute{{index: routerLinkIndex, gateway: ip}}}
}

func routerLink(state netlink.LinkOperState) netlink.Link {
	return &netlink.Dummy{Name: "eth0", Index: routerLinkIndex, OperState: state}
}

func wantRouterEvents(t *testing.T, bus *collectingEventBus, when string, wantDiscovered, wantLost int) {
	t.Helper()
	if discovered, lost := routerEvents(bus); discovered != wantDiscovered || lost != wantLost {
		t.Fatalf("%s: %d discovered, %d lost; want %d and %d", when, discovered, lost, wantDiscovered, wantLost)
	}
}

// TestCarrierLossLosesNoRouter gives the monitor the messages of a cable that is taken out
// and put back, in the order of the kernel: the neighbor goes before the link message.
//
// VALIDATES: a router is lost only when its resolution fails with the link up, and not by a
// failure that can have begun while the link was down.
// PREVENTS: the default route removed at a carrier loss, before it can move to its metric
// plus 1024, and a router that is gone but keeps its route after the link came back.
//
// MUTATION: take RTM_DELNEIGH for a failure in handleNeighUpdate, and the first check is
// red. Remove the downLinks check of routerFailed, and the second is. Remove its doubtful
// check, or the loop of recordCarrier, and the third is.
func TestCarrierLossLosesNoRouter(t *testing.T) {
	const router = "fe80::9"
	m, bus := newTestMonitor()
	tellLink(m, unix.RTM_NEWLINK, routerLink(netlink.OperUp))
	m.handleRouterRoutes(learned(router))

	m.handleNeighUpdate(neighUpdate(unix.RTM_DELNEIGH, router, "", netlink.NUD_REACHABLE))
	tellLink(m, unix.RTM_NEWLINK, routerLink(netlink.OperDown))
	wantRouterEvents(t, bus, "carrier lost", 1, 0)

	failed := neighUpdate(unix.RTM_NEWNEIGH, router, "", netlink.NUD_FAILED)
	m.handleNeighUpdate(failed)
	m.handleNeighUpdate(failed)
	wantRouterEvents(t, bus, "packets to the router with the link down", 1, 0)

	tellLink(m, unix.RTM_NEWLINK, routerLink(netlink.OperUp))
	m.handleNeighUpdate(failed)
	wantRouterEvents(t, bus, "a resolution that began with the link down", 1, 0)
	m.handleNeighUpdate(failed)
	wantRouterEvents(t, bus, "the next resolution", 1, 1)
}

// TestRouterHeardAfterTheLinkCameBack gives the monitor a router that is there again. The
// kernel kept its route, so its advertisement shows only in the neighbor entry.
//
// VALIDATES: a neighbor entry that the router's own packet made, with no router flag yet,
// loses nothing. The flag on the new entry announces the router again, and the next failure
// counts at once.
// PREVENTS: the default route removed by the first packet of the router after a cable is
// back, and one that failed to install and is never tried again.
//
// MUTATION: set host for each entry without the flag in routerUnflagged, and the first check is
// red. Leave `flagClear` out of the RTM_DELNEIGH branch of handleNeighUpdate, and it is red too.
// Leave advertised out of announce in routerFlagged, and the second is. Keep doubtful both there
// and in routerUnflagged, and the last is.
func TestRouterHeardAfterTheLinkCameBack(t *testing.T) {
	const router, mac = "fe80::9", "02:00:00:00:00:0a"
	m, bus := newTestMonitor()
	tellLink(m, unix.RTM_NEWLINK, routerLink(netlink.OperUp))
	m.handleRouterRoutes(learned(router))
	m.handleNeighUpdate(routerUpdate(router)) // The entry has the flag, as after each advertisement.
	m.handleNeighUpdate(neighUpdate(unix.RTM_DELNEIGH, router, "", netlink.NUD_REACHABLE))
	tellLink(m, unix.RTM_NEWLINK, routerLink(netlink.OperDown))
	tellLink(m, unix.RTM_NEWLINK, routerLink(netlink.OperUp))

	m.handleNeighUpdate(neighUpdate(unix.RTM_NEWNEIGH, router, mac, netlink.NUD_STALE))
	wantRouterEvents(t, bus, "a solicitation of the router", 1, 0)
	m.handleNeighUpdate(routerUpdate(router))
	wantRouterEvents(t, bus, "its advertisement", 2, 0)
	m.handleNeighUpdate(neighUpdate(unix.RTM_NEWNEIGH, router, "", netlink.NUD_FAILED))
	wantRouterEvents(t, bus, "the router is gone", 2, 1)
}

// TestSilentRouterIsHeardAgain has a router that did not answer send a packet.
//
// VALIDATES: a router that the kernel has a route for is announced again when it is heard, with
// the router flag and without it. One that has no route waits for its advertisement.
// PREVENTS: a router that answers again and stays unused until its lifetime ends, and one that
// is used again after a Router Lifetime of 0, which sets the flag too.
//
// MUTATION: leave answersAgain out of announce in routerFlagged, and "flagged" is red. Remove
// the lossNone branch of routerUnflagged, and "no flag" is. Leave routed out of either, and "no
// route" is.
func TestSilentRouterIsHeardAgain(t *testing.T) {
	const router, mac = "fe80::9", "02:00:00:00:00:0a"
	unflagged := neighUpdate(unix.RTM_NEWNEIGH, router, mac, netlink.NUD_STALE)
	silent := func(t *testing.T) (*monitor, *collectingEventBus) {
		t.Helper()
		m, bus := newTestMonitor()
		tellLink(m, unix.RTM_NEWLINK, routerLink(netlink.OperUp))
		m.handleRouterRoutes(learned(router))
		m.handleNeighUpdate(neighUpdate(unix.RTM_NEWNEIGH, router, "", netlink.NUD_FAILED))
		wantRouterEvents(t, bus, "it does not answer", 1, 1)
		return m, bus
	}
	t.Run("flagged", func(t *testing.T) {
		m, bus := silent(t)
		m.handleNeighUpdate(routerUpdate(router))
		wantRouterEvents(t, bus, "it is heard", 2, 1)
	})
	t.Run("no flag", func(t *testing.T) {
		m, bus := silent(t)
		m.handleNeighUpdate(neighUpdate(unix.RTM_DELNEIGH, router, "", netlink.NUD_FAILED))
		m.handleNeighUpdate(unflagged)
		wantRouterEvents(t, bus, "it is heard", 2, 1)
	})
	t.Run("no route", func(t *testing.T) {
		m, bus := silent(t)
		m.handleRouterRoutes(unlearned(router))
		m.handleNeighUpdate(neighUpdate(unix.RTM_DELNEIGH, router, "", netlink.NUD_FAILED))
		m.handleNeighUpdate(unflagged)
		m.handleNeighUpdate(routerUpdate(router))
		wantRouterEvents(t, bus, "it is heard, and the kernel has no route", 1, 2)
		m.handleRouterRoutes(learned(router))
		wantRouterEvents(t, bus, "its advertisement", 2, 2)
	})
}

// TestRouterThatBecomesAHost clears the router flag of an entry, once while the kernel has its
// route and once after Ze removed that route.
//
// VALIDATES: RFC 4861 Section 7.3.3 -- such a neighbor is no default router any more. The flag
// alone does not make it one again when the kernel has no route for it.
// PREVENTS: packets sent to a host that does not forward them.
//
// MUTATION: remove the flagSet test of routerUnflagged, and both parts are red. Return for a
// router that is not routed in handleNeighUpdate, and the second is. Leave routed out of
// announce in routerFlagged, and its last check is.
func TestRouterThatBecomesAHost(t *testing.T) {
	const router = "fe80::9"
	unflagged := neighUpdate(unix.RTM_NEWNEIGH, router, "02:00:00:00:00:0a", netlink.NUD_STALE)
	t.Run("the kernel has its route", func(t *testing.T) {
		m, bus := newTestMonitor()
		tellLink(m, unix.RTM_NEWLINK, routerLink(netlink.OperUp))
		m.handleRouterRoutes(learned(router))
		m.handleNeighUpdate(routerUpdate(router))
		m.handleNeighUpdate(unflagged)
		wantRouterEvents(t, bus, "the flag is gone", 1, 1)
		m.handleNeighUpdate(routerUpdate(router))
		wantRouterEvents(t, bus, "it advertises again", 2, 1)
	})
	t.Run("the kernel has none", func(t *testing.T) {
		m, bus := newTestMonitor()
		tellLink(m, unix.RTM_NEWLINK, routerLink(netlink.OperUp))
		m.handleRouterRoutes(learned(router))
		m.handleNeighUpdate(routerUpdate(router))
		m.handleRouterRoutes(unlearned(router))
		wantRouterEvents(t, bus, "Ze removed the route", 1, 1)
		m.handleNeighUpdate(unflagged)
		wantRouterEvents(t, bus, "the flag is gone", 1, 2)
		m.handleNeighUpdate(routerUpdate(router))
		wantRouterEvents(t, bus, "Router Lifetime 0", 1, 2)
	})
}

// TestRouterThatReturnsAsAHost restarts a router with forwarding off: its cable goes down, so
// the kernel deletes the entry, and the new entry has no router flag. The kernel keeps its
// default route, so nothing but the entry shows it.
//
// VALIDATES: the router is lost when it answers the kernel without the flag, at once or at a
// later probe. An entry that its own packet made loses nothing, and neither does one that
// upper-layer traffic then confirmed. An advertisement announces the router again.
// PREVENTS: a default route through a host that drops the packets, and one that is removed
// from a living router because a TCP session answered before its next advertisement.
//
// MUTATION: remove the NUD_REACHABLE case of routerUnflagged, and "answers" and "is probed"
// are red. Remove its NUD_STALE case, or keep unasked out of the test there, and "is
// confirmed by traffic" is. Remove its NUD_PROBE case, and "is probed" is. Leave
// unasked out of the RTM_DELNEIGH branch of handleNeighUpdate, and "goes again" is.
func TestRouterThatReturnsAsAHost(t *testing.T) {
	const router, mac = "fe80::9", "02:00:00:00:00:0a"
	for name, tc := range map[string]struct {
		states []int // 0 deletes the entry
		lost   int
	}{
		"answers":                 {[]int{netlink.NUD_REACHABLE}, 1},
		"sends a packet":          {[]int{netlink.NUD_STALE}, 0},
		"is confirmed by traffic": {[]int{netlink.NUD_STALE, netlink.NUD_REACHABLE}, 0},
		"is probed":               {[]int{netlink.NUD_STALE, netlink.NUD_PROBE, netlink.NUD_REACHABLE}, 1},
		"goes again":              {[]int{netlink.NUD_STALE, 0, netlink.NUD_REACHABLE}, 1},
	} {
		t.Run(name, func(t *testing.T) {
			m, bus := newTestMonitor()
			tellLink(m, unix.RTM_NEWLINK, routerLink(netlink.OperUp))
			m.handleRouterRoutes(learned(router))
			m.handleNeighUpdate(neighUpdate(unix.RTM_DELNEIGH, router, "", netlink.NUD_REACHABLE))
			tellLink(m, unix.RTM_NEWLINK, routerLink(netlink.OperDown))
			tellLink(m, unix.RTM_NEWLINK, routerLink(netlink.OperUp))

			for _, state := range tc.states {
				if state == 0 {
					m.handleNeighUpdate(neighUpdate(unix.RTM_DELNEIGH, router, "", netlink.NUD_STALE))
					continue
				}
				m.handleNeighUpdate(neighUpdate(unix.RTM_NEWNEIGH, router, mac, state))
			}
			wantRouterEvents(t, bus, "back with no router flag", 1, tc.lost)
			m.handleNeighUpdate(routerUpdate(router))
			wantRouterEvents(t, bus, "its advertisement", 2, tc.lost)
		})
	}
}

// TestLossAfterAnAdminDown sets the link down and up, and the router does not come back as a
// router. The kernel deleted its route with the link, so it has none to delete now.
//
// VALIDATES: a router that does not answer and one that answers as a host are lost. The first
// failure after the link came back does not count.
// PREVENTS: Ze, which kept its own route, sending every packet to a dead router or to a host
// until the lifetime ends.
//
// MUTATION: return for a router that is not routed in handleNeighUpdate, and both parts are red.
// Forget doubtful in routeDeleted, and "dead" is.
func TestLossAfterAnAdminDown(t *testing.T) {
	const router, mac = "fe80::9", "02:00:00:00:00:0a"
	bounced := func(t *testing.T) (*monitor, *collectingEventBus) {
		t.Helper()
		m, bus := newTestMonitor()
		tellLink(m, unix.RTM_NEWLINK, routerLink(netlink.OperUp))
		m.handleRouterRoutes(learned(router))
		tellLink(m, unix.RTM_NEWLINK, routerLink(netlink.OperDown))
		m.handleNeighUpdate(neighUpdate(unix.RTM_DELNEIGH, router, "", netlink.NUD_STALE))
		tellLink(m, unix.RTM_NEWLINK, routerLink(netlink.OperUp))
		m.handleRouterRoutes(unlearned(router)) // The routes have a queue of their own.
		wantRouterEvents(t, bus, "down and up", 1, 1)
		return m, bus
	}
	t.Run("dead", func(t *testing.T) {
		m, bus := bounced(t)
		failed := neighUpdate(unix.RTM_NEWNEIGH, router, "", netlink.NUD_FAILED)
		m.handleNeighUpdate(failed)
		wantRouterEvents(t, bus, "a resolution that can have begun with the link down", 1, 1)
		m.handleNeighUpdate(failed)
		wantRouterEvents(t, bus, "the next resolution", 1, 2)
		if got := lastRouterCause(t, bus); got != iface.RouterUnreachable {
			t.Errorf("the cause is %q, want %q", got, iface.RouterUnreachable)
		}
	})
	t.Run("a host", func(t *testing.T) {
		m, bus := bounced(t)
		m.handleNeighUpdate(neighUpdate(unix.RTM_NEWNEIGH, router, mac, netlink.NUD_REACHABLE))
		wantRouterEvents(t, bus, "it answers without the flag", 1, 2)
		if got := lastRouterCause(t, bus); got != iface.RouterBecameHost {
			t.Errorf("the cause is %q, want %q", got, iface.RouterBecameHost)
		}
	})
}

// TestDeletedLinkLosesItsRouters deletes the link of a router, whose neighbor goes first.
//
// VALIDATES: the router is lost with its link.
// PREVENTS: a default route written over a new device of the same name, through a router
// that nobody saw there.
//
// MUTATION: remove the loop over m.routers for RTM_DELLINK in handleLinkUpdate, and it is red.
func TestDeletedLinkLosesItsRouters(t *testing.T) {
	m, bus := newTestMonitor()
	tellLink(m, unix.RTM_NEWLINK, routerLink(netlink.OperUp))
	m.handleRouterRoutes(learned("fe80::9"))
	m.handleNeighUpdate(neighUpdate(unix.RTM_DELNEIGH, "fe80::9", "", netlink.NUD_REACHABLE))
	tellLink(m, unix.RTM_DELLINK, routerLink(netlink.OperDown))
	wantRouterEvents(t, bus, "the link is deleted", 1, 1)
}

// TestRoutersKeptAreBounded has more routers advertise than the monitor remembers.
//
// VALIDATES: the monitor remembers routersKeptMax routers of a link, with a route in the kernel or
// without one. A newcomer takes the place of a router without a route, and never that of one
// with a route. One beyond the limit is announced, and so is the deletion of its route.
// PREVENTS: memory that a host fills by advertising from ever new addresses, a router in use that
// such a host pushes out, and a link whose places are taken by routers that left.
//
// MUTATION: remove the roomForRouter test of rememberRouter, and the first two parts are red.
// Remove the routed test of roomForRouter, and "every route is there" is. Leave the loss out of
// goesBefore, and "places of routers that left" is.
func TestRoutersKeptAreBounded(t *testing.T) {
	const announced = routersKeptMax + 5
	address := func(i int) string { return net.IP{0xfe, 0x80, 14: 1, 15: byte(i)}.String() }
	remembers := func(m *monitor, i int) bool {
		_, known := m.routers[neighKey{linkIndex: routerLinkIndex, ip: address(i)}]
		return known
	}
	start := func() (*monitor, *collectingEventBus) {
		m, bus := newTestMonitor()
		tellLink(m, unix.RTM_NEWLINK, routerLink(netlink.OperUp))
		return m, bus
	}
	wantKept := func(t *testing.T, m *monitor) {
		t.Helper()
		if len(m.routers) != routersKeptMax {
			t.Fatalf("the monitor keeps %d routers, want %d", len(m.routers), routersKeptMax)
		}
	}
	t.Run("every route is there", func(t *testing.T) {
		m, bus := start()
		for i := range announced {
			m.handleRouterRoutes(learned(address(i)))
			m.handleNeighUpdate(routerUpdate(address(i)))
		}
		wantRouterEvents(t, bus, "every router advertised", announced, 0)
		wantKept(t, m)
		for i := range routersKeptMax {
			if !remembers(m, i) {
				t.Errorf("router %d was pushed out", i)
			}
		}
		m.handleRouterRoutes(unlearned(address(routersKeptMax)))
		wantRouterEvents(t, bus, "one beyond the limit left", announced, 1)
		wantKept(t, m)
		if len(m.flagged) > routersKeptMax {
			t.Errorf("the monitor keeps the flag of %d other neighbors, want %d at most", len(m.flagged), routersKeptMax)
		}
	})
	t.Run("every route is deleted", func(t *testing.T) {
		m, bus := start()
		for i := range announced {
			m.handleRouterRoutes(learned(address(i)))
			m.handleRouterRoutes(unlearned(address(i)))
		}
		wantRouterEvents(t, bus, "every route deleted", announced, announced)
		wantKept(t, m)
	})
	t.Run("places of routers that left", func(t *testing.T) {
		m, _ := start()
		for i := range routersKeptMax {
			m.handleRouterRoutes(learned(address(i)))
		}
		m.handleRouterRoutes(unlearned(address(1)))
		m.handleRouterRoutes(unlearned(address(2)))
		m.handleNeighUpdate(neighUpdate(unix.RTM_NEWNEIGH, address(2), "", netlink.NUD_FAILED))
		m.handleRouterRoutes(learned(address(routersKeptMax)))
		wantKept(t, m)
		if !remembers(m, routersKeptMax) || remembers(m, 2) || !remembers(m, 1) {
			t.Error("a new router has to take the place of the one that does not answer")
		}
	})
}

// TestRouteOvertakesTheNeighborMessages gives the monitor the route of an advertisement and the
// messages of the neighbor entry in an order other than that of the kernel. They come on two
// channels.
//
// VALIDATES: a message without the router flag that is older than the advertisement loses nothing.
// A flag that was seen before the route counts when it goes later.
// PREVENTS: a living router called a host because its first packet was handled late, and a host
// that is missed because the flag was handled early.
//
// MUTATION: set the flag for each route in rememberRouter, and "an older packet" and "an older
// answer" are red. Remove the noteFlag call of handleNeighUpdate, and "the flag first" is.
func TestRouteOvertakesTheNeighborMessages(t *testing.T) {
	const router, mac = "fe80::9", "02:00:00:00:00:0a"
	for name, state := range map[string]int{"an older packet": netlink.NUD_STALE, "an older answer": netlink.NUD_REACHABLE} {
		t.Run(name, func(t *testing.T) {
			m, bus := newTestMonitor()
			tellLink(m, unix.RTM_NEWLINK, routerLink(netlink.OperUp))
			unflagged := neighUpdate(unix.RTM_NEWNEIGH, router, mac, state)
			m.handleRouterRoutes(learned(router))
			m.handleNeighUpdate(unflagged)
			wantRouterEvents(t, bus, "a message from before the advertisement", 1, 0)
			m.handleNeighUpdate(routerUpdate(router))
			wantRouterEvents(t, bus, "the flag of the advertisement", 2, 0)
			m.handleNeighUpdate(unflagged)
			wantRouterEvents(t, bus, "the flag that was seen is gone", 2, 1)
		})
	}
	t.Run("the flag first", func(t *testing.T) {
		m, bus := newTestMonitor()
		tellLink(m, unix.RTM_NEWLINK, routerLink(netlink.OperUp))
		m.handleNeighUpdate(routerUpdate(router))
		m.handleRouterRoutes(learned(router))
		wantRouterEvents(t, bus, "the route after the flag", 1, 0)
		m.handleNeighUpdate(neighUpdate(unix.RTM_NEWNEIGH, router, mac, netlink.NUD_STALE))
		wantRouterEvents(t, bus, "the flag is gone", 1, 1)
	})
}

// TestLinkDownAtTheStart starts the monitor on a link that is down already.
//
// VALIDATES: the first link list says which links are down.
// PREVENTS: a failure with the link down that counts, because no link message came yet.
//
// MUTATION: remove the recordCarrier call of seedLinkNames, and it is red.
func TestLinkDownAtTheStart(t *testing.T) {
	m, bus := newTestMonitor()
	m.listLinks = func() ([]netlink.Link, error) { return []netlink.Link{routerLink(netlink.OperDown)}, nil }
	m.seedLinkNames()
	t.Cleanup(m.watching.lose)
	m.handleRouterRoutes(learned("fe80::9"))
	m.handleNeighUpdate(neighUpdate(unix.RTM_NEWNEIGH, "fe80::9", "", netlink.NUD_FAILED))
	wantRouterEvents(t, bus, "a failure with the link down", 1, 0)
}

// lastRouterCause answers the cause of the last router-lost event.
func lastRouterCause(t *testing.T, bus *collectingEventBus) iface.RouterLostCause {
	t.Helper()
	var last iface.RouterEventPayload
	for _, event := range bus.snapshot() {
		if event.EventType != ifaceevents.EventRouterLost {
			continue
		}
		last = iface.RouterEventPayload{}
		text, isText := event.Payload.(string)
		if !isText {
			t.Fatalf("the payload is a %T", event.Payload)
		}
		if err := json.Unmarshal([]byte(text), &last); err != nil {
			t.Fatal(err)
		}
	}
	return last.Cause
}

// TestLostRouterNamesItsCause loses a router in each way there is.
//
// VALIDATES: the event says which one it was. The interface component keeps a router whose
// route went with its link, and leaves one that does not answer.
// PREVENTS: a router that is taken for another kind of loss, and loses or keeps its route.
//
// MUTATION: leave Cause out of any of the four emit calls, and it is red.
func TestLostRouterNamesItsCause(t *testing.T) {
	const router = "fe80::9"
	for want, lose := range map[iface.RouterLostCause]func(m *monitor){
		iface.RouterRouteDeleted: func(m *monitor) { m.handleRouterRoutes(unlearned(router)) },
		iface.RouterUnreachable: func(m *monitor) {
			m.handleNeighUpdate(neighUpdate(unix.RTM_NEWNEIGH, router, "", netlink.NUD_FAILED))
		},
		iface.RouterBecameHost: func(m *monitor) {
			m.handleNeighUpdate(routerUpdate(router))
			m.handleNeighUpdate(neighUpdate(unix.RTM_NEWNEIGH, router, "02:00:00:00:00:0a", netlink.NUD_STALE))
		},
		iface.RouterDeviceDeleted: func(m *monitor) { tellLink(m, unix.RTM_DELLINK, routerLink(netlink.OperDown)) },
	} {
		m, bus := newTestMonitor()
		tellLink(m, unix.RTM_NEWLINK, routerLink(netlink.OperUp))
		m.handleRouterRoutes(learned(router))
		lose(m)
		if got := lastRouterCause(t, bus); got != want {
			t.Errorf("the cause is %q, want %q", got, want)
		}
	}
}

// TestCompleteListLosesTheRoutersItLacks gives the monitor a list after messages were dropped.
//
// VALIDATES: a router that the list does not have is lost, and one that it has is announced.
// PREVENTS: a router that stays because the message that ended it was dropped.
//
// MUTATION: remove the loop over m.routers from handleRouterRoutes, and it is red.
func TestCompleteListLosesTheRoutersItLacks(t *testing.T) {
	m, bus := newTestMonitor()
	tellLink(m, unix.RTM_NEWLINK, routerLink(netlink.OperUp))
	m.handleRouterRoutes(learned("fe80::9"))
	list := learned("fe80::a")
	list.complete = true
	m.handleRouterRoutes(list)
	wantRouterEvents(t, bus, "the list has another router", 2, 1)
}

// TestCompleteListKeepsWhatIsKnown gives the monitor a list that has a router whose neighbor
// entry says that it is a host, and one whose entry went with the carrier.
//
// VALIDATES: the first stays lost, and the second is not lost by its own packet.
// PREVENTS: dropped route messages that bring a host back as a router, or lose a living one.
//
// MUTATION: write the knownRouter of an advertisement for a complete list in
// handleRouterRoutes, and it is red.
func TestCompleteListKeepsWhatIsKnown(t *testing.T) {
	const host, living, mac = "fe80::9", "fe80::a", "02:00:00:00:00:0a"
	m, bus := newTestMonitor()
	tellLink(m, unix.RTM_NEWLINK, routerLink(netlink.OperUp))
	m.handleRouterRoutes(learned(host))
	m.handleRouterRoutes(learned(living))
	m.handleNeighUpdate(routerUpdate(host))
	m.handleNeighUpdate(neighUpdate(unix.RTM_NEWNEIGH, host, mac, netlink.NUD_STALE))
	m.handleNeighUpdate(neighUpdate(unix.RTM_DELNEIGH, living, "", netlink.NUD_STALE))
	wantRouterEvents(t, bus, "before the list", 2, 1)

	list := learned(host)
	list.complete = true
	list.changes = append(list.changes, learned(living).changes...)
	m.handleRouterRoutes(list)
	wantRouterEvents(t, bus, "the list has both", 3, 1)
	m.handleNeighUpdate(neighUpdate(unix.RTM_NEWNEIGH, living, mac, netlink.NUD_STALE))
	wantRouterEvents(t, bus, "a packet of the living one", 3, 1)
}

// learnedMessage builds the message of an IPv6 default route over the link of the tests.
func learnedMessage(proto, dstLen uint8, expires int32) []byte {
	header := nl.NewRtMsg()
	header.Family, header.Protocol, header.Dst_len, header.Table = unix.AF_INET6, proto, dstLen, 0
	message := slices.Clone(header.Serialize())
	cache := make([]byte, 32)
	binary.NativeEndian.PutUint32(cache[8:], uint32(expires)) //nolint:gosec // the kernel writes a signed number
	for _, attr := range []*nl.RtAttr{
		nl.NewRtAttr(unix.RTA_TABLE, nl.Uint32Attr(1001)),
		nl.NewRtAttr(unix.RTA_PRIORITY, nl.Uint32Attr(rtproto.DemotedRAMetric)),
		nl.NewRtAttr(unix.RTA_GATEWAY, net.ParseIP("fe80::9").To16()),
		nl.NewRtAttr(unix.RTA_OIF, nl.Uint32Attr(routerLinkIndex)),
		nl.NewRtAttr(unix.RTA_CACHEINFO, cache),
	} {
		message = append(message, attr.Serialize()...)
	}
	return message
}

// TestReadDefaultRoute reads the messages of routes.
//
// VALIDATES: the table above 255, the metric, the router and the time that is left, negative
// for a route that ended. Another prefix is no default route, and another protocol no router.
// PREVENTS: a lifetime of 497 days for a route that ended a second ago.
//
// MUTATION: read the lifetime as an unsigned number in timeLeft, and it is red. Leave out the
// RTA_TABLE attribute, the Dst_len guard, or the protocol guard of learnedRoutes, and it is.
func TestReadDefaultRoute(t *testing.T) {
	for _, tc := range []struct {
		expires int32
		left    time.Duration
	}{{180000, 30 * time.Minute}, {-100, -time.Second}, {0, 0}} {
		route, isDefault, err := readDefaultRoute(learnedMessage(unix.RTPROT_RA, 0, tc.expires))
		if err != nil || !isDefault {
			t.Fatalf("a learned default route: %v, %v", isDefault, err)
		}
		if route.table != 1001 || route.metric != rtproto.DemotedRAMetric || route.left != tc.left {
			t.Errorf("read table %d, metric %d, left %v; want 1001, %d, %v",
				route.table, route.metric, route.left, rtproto.DemotedRAMetric, tc.left)
		}
	}
	changes, err := learnedRoutes(learnedMessage(unix.RTPROT_RA, 0, 100), true)
	if err != nil || !slices.Equal(changes, learned("fe80::9").changes) {
		t.Errorf("a learned route gives %+v, %v", changes, err)
	}
	for name, message := range map[string][]byte{
		"another prefix":   learnedMessage(unix.RTPROT_RA, 64, 100),
		"another protocol": learnedMessage(uint8(rtproto.Iface), 0, 0),
	} {
		if changes, err := learnedRoutes(message, true); err != nil || len(changes) != 0 {
			t.Errorf("%s gives %+v, %v", name, changes, err)
		}
	}
}
