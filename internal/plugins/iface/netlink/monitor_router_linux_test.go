//go:build linux

package ifacenetlink

import (
	"net"
	"testing"

	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"

	ifaceevents "github.com/ze-software/ze/internal/core/iface/events"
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
// updates without NTF_ROUTER, a named Link-Local PERMANENT entry included,
// emits a router event, and a Link-Local that gains NTF_ROUTER emits one
// discovered event, then one lost event when an operator deletes it.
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
		t.Fatalf("updates without NTF_ROUTER emitted %d discovered and %d lost router events, want none", discovered, lost)
	}

	router := neighUpdate(unix.RTM_NEWNEIGH, "fe80::9", other, netlink.NUD_REACHABLE)
	router.Flags = netlink.NTF_ROUTER
	m.handleNeighUpdate(router)
	m.handleNeighUpdate(router) // a repeat announces nothing new
	if discovered, lost := routerEvents(bus); discovered != 1 || lost != 0 {
		t.Fatalf("after NTF_ROUTER: %d discovered, %d lost; want 1 and 0", discovered, lost)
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

func routerUpdate(ip string) netlink.NeighUpdate {
	update := neighUpdate(unix.RTM_NEWNEIGH, ip, "02:00:00:00:00:0a", netlink.NUD_STALE)
	update.Flags = netlink.NTF_ROUTER
	return update
}

func routerLink(state netlink.LinkOperState) netlink.Link {
	return &netlink.Dummy{LinkAttrs: netlink.LinkAttrs{Name: "eth0", Index: routerLinkIndex, OperState: state}}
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
// MUTATION: call loseRouter for RTM_DELNEIGH in handleNeighUpdate, and the first check is
// red. Remove the downLinks check of routerFailed, and the second is. Remove its doubtful
// check, or the loop of recordCarrier, and the third is.
func TestCarrierLossLosesNoRouter(t *testing.T) {
	const router = "fe80::9"
	m, bus := newTestMonitor()
	tellLink(m, unix.RTM_NEWLINK, routerLink(netlink.OperUp))
	m.handleNeighUpdate(routerUpdate(router))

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

// TestRouterHeardAfterTheLinkCameBack gives the monitor a router that is there again.
//
// VALIDATES: a neighbor entry that the router's own packet made, with no router flag yet,
// loses nothing. The flag on the new entry announces the router again, and the next failure
// counts at once.
// PREVENTS: the default route removed by the first packet of the router after a cable is
// back, and one that failed to install and is never tried again.
//
// MUTATION: call loseRouter for each entry without the flag, and the first check is red.
// Leave `flagged = false` out of keepRouter, and it is red too. Keep doubtful when the flag
// is seen, and the last check is red.
func TestRouterHeardAfterTheLinkCameBack(t *testing.T) {
	const router, mac = "fe80::9", "02:00:00:00:00:0a"
	m, bus := newTestMonitor()
	tellLink(m, unix.RTM_NEWLINK, routerLink(netlink.OperUp))
	m.handleNeighUpdate(routerUpdate(router))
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

// TestRouterThatBecomesAHost clears the router flag of an entry.
//
// VALIDATES: RFC 4861 Section 7.3.3 -- such a neighbor is no default router any more.
// PREVENTS: packets sent to a host that does not forward them.
//
// MUTATION: remove the first loseRouter call of routerUnflagged, and it is red.
func TestRouterThatBecomesAHost(t *testing.T) {
	m, bus := newTestMonitor()
	tellLink(m, unix.RTM_NEWLINK, routerLink(netlink.OperUp))
	m.handleNeighUpdate(routerUpdate("fe80::9"))
	m.handleNeighUpdate(neighUpdate(unix.RTM_NEWNEIGH, "fe80::9", "02:00:00:00:00:0a", netlink.NUD_STALE))
	wantRouterEvents(t, bus, "the flag is gone", 1, 1)
}

// TestRouterThatReturnsAsAHost restarts a router with forwarding off: its cable goes down, so
// the kernel deletes the entry, and the new entry has no router flag.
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
// `unasked = false` out of keepRouter, and "goes again" is.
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
			m.handleNeighUpdate(routerUpdate(router))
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
	m.handleNeighUpdate(routerUpdate("fe80::9"))
	m.handleNeighUpdate(neighUpdate(unix.RTM_DELNEIGH, "fe80::9", "", netlink.NUD_REACHABLE))
	tellLink(m, unix.RTM_DELLINK, routerLink(netlink.OperDown))
	wantRouterEvents(t, bus, "the link is deleted", 1, 1)
}

// TestRoutersKeptAreBounded announces more routers than the monitor keeps, and then deletes
// the neighbor entry of each.
//
// VALIDATES: the monitor keeps routersKeptMax routers of a link without an entry.
// PREVENTS: memory that a host fills by advertising from ever new addresses.
//
// MUTATION: remove the limit from keepRouter, and it is red.
func TestRoutersKeptAreBounded(t *testing.T) {
	const announced = routersKeptMax + 5
	m, bus := newTestMonitor()
	tellLink(m, unix.RTM_NEWLINK, routerLink(netlink.OperUp))
	for i := range announced {
		router := net.IP{0xfe, 0x80, 14: 1, 15: byte(i)}.String()
		m.handleNeighUpdate(routerUpdate(router))
		m.handleNeighUpdate(neighUpdate(unix.RTM_DELNEIGH, router, "", netlink.NUD_STALE))
	}
	wantRouterEvents(t, bus, "every entry deleted", announced, announced-routersKeptMax)
	if len(m.routers) != routersKeptMax {
		t.Fatalf("the monitor keeps %d routers, want %d", len(m.routers), routersKeptMax)
	}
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
	m.handleNeighUpdate(routerUpdate("fe80::9"))
	m.handleNeighUpdate(neighUpdate(unix.RTM_NEWNEIGH, "fe80::9", "", netlink.NUD_FAILED))
	wantRouterEvents(t, bus, "a failure with the link down", 1, 0)
}
