//go:build integration && linux

// Design: docs/architecture/iface/management.md -- When a router is lost
// Related: monitor_router_linux.go -- the subscription under test
// Related: default_routes_linux.go -- the list under test
// Related: nduseropt_integration_linux_test.go -- raSender and sendRA

package ifacenetlink

import (
	"encoding/json"
	"net"
	"os"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/component/iface"
	ifaceevents "github.com/ze-software/ze/internal/core/iface/events"
	"github.com/ze-software/ze/internal/core/ndp"
	"github.com/ze-software/ze/internal/core/rtproto"
	"github.com/ze-software/ze/internal/test/userns"
)

// awaitRouterEvents waits until the bus has these counts, and fails when it passes them.
func awaitRouterEvents(t *testing.T, bus *collectingEventBus, when string, wantDiscovered, wantLost int) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		discovered, lost := routerEvents(bus)
		if discovered == wantDiscovered && lost == wantLost {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("%s: %d discovered, %d lost; want %d and %d", when, discovered, lost, wantDiscovered, wantLost)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// routerAnnounced stands in a routerStory for a router-discovered event.
const routerAnnounced iface.RouterLostCause = "discovered"

// routerStory answers the router events of the bus in their order: routerAnnounced, or the
// cause of a loss.
func routerStory(t *testing.T, bus *collectingEventBus) []iface.RouterLostCause {
	t.Helper()
	var story []iface.RouterLostCause
	for _, event := range bus.snapshot() {
		if event.EventType == ifaceevents.EventRouterDiscovered {
			story = append(story, routerAnnounced)
			continue
		}
		if event.EventType != ifaceevents.EventRouterLost {
			continue
		}
		text, isText := event.Payload.(string)
		if !isText {
			t.Fatalf("the payload is a %T", event.Payload)
		}
		var payload iface.RouterEventPayload
		if err := json.Unmarshal([]byte(text), &payload); err != nil {
			t.Fatal(err)
		}
		story = append(story, payload.Cause)
	}
	return story
}

// storyQuiet is how long the router events have to stay the same before a step ends. The events
// of one packet come within a few milliseconds.
const storyQuiet = 300 * time.Millisecond

// awaitHost waits until the router is lost as a host after the first told events, and fails
// when it is announced after them. The kernel can delete its own route too, which is an event
// before that one or after it, so this then waits until no more event comes.
func awaitHost(t *testing.T, bus *collectingEventBus, when string, told int) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		since := routerStory(t, bus)[told:]
		if slices.Contains(since, routerAnnounced) {
			t.Fatalf("%s: the router was announced: %v", when, since)
		}
		if slices.Contains(since, iface.RouterBecameHost) {
			time.Sleep(storyQuiet)
			if len(routerStory(t, bus)) == told+len(since) {
				return
			}
			continue
		}
		if time.Now().After(deadline) {
			t.Fatalf("%s: the events are %v, want %q", when, since, iface.RouterBecameHost)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// awaitAnnounced waits until the last router event after the first told ones announces it, and
// fails when another event comes after that.
func awaitAnnounced(t *testing.T, bus *collectingEventBus, when string, told int) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		since := routerStory(t, bus)[told:]
		if len(since) > 0 && since[len(since)-1] == routerAnnounced {
			time.Sleep(storyQuiet)
			if later := routerStory(t, bus)[told:]; len(later) != len(since) {
				t.Fatalf("%s: the events are %v, want none after %v", when, later, since)
			}
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("%s: the events are %v, want an announcement at the end", when, since)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// hasLearnedRoute reports, and logs, whether the kernel has its own default route.
func hasLearnedRoute(t *testing.T, b *netlinkBackend, device, when string) bool {
	t.Helper()
	routes, err := b.ListDefaultRoutes(device, 0)
	if err != nil {
		t.Fatal(err)
	}
	kept := slices.ContainsFunc(routes, func(r iface.DefaultRoute) bool { return r.Proto == rtproto.RA })
	t.Logf("%s: the kernel has its learned default route: %v", when, kept)
	return kept
}

// awaitCarrier waits until the carrier of device is up, or until it is not.
func awaitCarrier(t *testing.T, device string, up bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		link, err := netlink.LinkByName(device)
		if err != nil {
			t.Fatal(err)
		}
		if isLinkUp(link.Attrs()) == up {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("the carrier of %s: up is %v, want %v", device, !up, up)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// sendEcho sends an ICMPv6 echo request from device to a neighbor, so that the kernel solicits
// the address of the neighbor.
func sendEcho(t *testing.T, fd int, device string, neighbor net.IP) {
	t.Helper()
	link, err := netlink.LinkByName(device)
	if err != nil {
		t.Fatal(err)
	}
	const echoRequest = 128
	to := &unix.SockaddrInet6{ZoneId: uint32(link.Attrs().Index), Addr: [16]byte(neighbor.To16())} //nolint:gosec // an interface index
	if err := unix.Sendto(fd, []byte{echoRequest, 0, 0, 0, 0, 1, 0, 1}, 0, to); err != nil {
		t.Fatal(err)
	}
}

// hostAdvertisement is an unsolicited Neighbor Advertisement of router that says it is a host:
// the Router flag is clear and the Override flag is set (RFC 4861 Section 4.4). The kernel
// fills the checksum of a raw ICMPv6 socket.
func hostAdvertisement(t *testing.T, router netlink.Link) []byte {
	t.Helper()
	const neighborAdvertisement, override, targetLinkLayer = 136, 0x20, 2
	message := []byte{neighborAdvertisement, 0, 0, 0, override, 0, 0, 0}
	message = append(message, linkLocalOf(t, router).IP.To16()...)
	message = append(message, targetLinkLayer, 1)
	return append(message, router.Attrs().HardwareAddr...)
}

// routerSolicitation is a Router Solicitation with the link-layer address of its sender
// (RFC 4861 Section 4.1).
func routerSolicitation(source net.HardwareAddr) []byte {
	const solicitation, sourceLinkLayer = 133, 1
	return append([]byte{solicitation, 0, 0, 0, 0, 0, 0, 0, sourceLinkLayer, 1}, source...)
}

// TestRouterRoutesFollowTheKernel has a router advertise over a veth pair to a kernel whose
// default route Ze demoted, with forwarding on and accept_ra 2.
//
// VALIDATES: the monitor announces the router with the route that the kernel writes, loses it
// at a Router Lifetime of 0 (RFC 4861 Section 6.3.4), and loses it when it is a host (RFC 4861
// Section 7.3.3): it says so in a Neighbor Advertisement, it sends a Router Solicitation, or it
// answers the kernel without the Router flag after its carrier was gone. In the last two cases
// the kernel keeps its route, so only the neighbor entry shows the loss, and the flag that the
// next advertisement sets on it is what announces the router again. A monitor that starts later
// announces the router that is there. The list has the route at the demoted metric with the time
// that is left, and the route of Ze beside it.
// PREVENTS: a filter that keeps the messages of the kernel back, and a default route through a
// router that is none any more.
//
// MUTATION: change an offset of routerRouteFilter, and it is red. Remove the flagSet test of
// routerUnflagged, and the first two losses as a host are. Remove its NUD_REACHABLE case, and
// the one after the bounce is. Remove the listRouterRoutes call of readRouterRoutes, and the
// last check is.
func TestRouterRoutesFollowTheKernel(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	const host, router = "learn-host", "learn-rtr"
	b := &netlinkBackend{}
	if err := b.CreateVeth(host, router); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := b.DeleteInterface(host); err != nil {
			t.Error(err)
		}
	})
	if _, err := os.Stat("/proc/sys/net/ipv6/conf/" + host + "/ra_defrtr_metric"); err != nil {
		t.Fatalf("the kernel has no metric for learned default routes, which Linux has from 5.12 on: %v", err)
	}
	writeSysctl(t, "net/ipv6/conf/all/accept_dad", "0")
	writeSysctl(t, "net/ipv6/conf/"+host+"/accept_dad", "0")
	writeSysctl(t, "net/ipv6/conf/"+router+"/accept_dad", "0")
	writeSysctl(t, "net/ipv6/conf/"+host+"/forwarding", "1")
	writeSysctl(t, "net/ipv6/conf/"+host+"/accept_ra", "2")
	writeSysctl(t, "net/ipv6/conf/"+host+"/ra_defrtr_metric", strconv.FormatUint(uint64(rtproto.DemotedRAMetric), 10))
	// For its own kernel the router end is a host, so that kernel answers without the Router
	// flag. The solicitations it would send at its own moments say that it is a host too.
	writeSysctl(t, "net/ipv6/conf/"+router+"/forwarding", "0")
	writeSysctl(t, "net/ipv6/conf/"+router+"/router_solicitations", "0")
	for _, name := range []string{host, router} {
		if err := b.SetAdminUp(name); err != nil {
			t.Fatal(err)
		}
	}
	sock := raSender(t, router)
	sender, err := netlink.LinkByName(router)
	if err != nil {
		t.Fatal(err)
	}
	advertise := func(lifetime uint16) {
		t.Helper()
		cfg := ndp.RAConfig{RouterLifetime: lifetime, SourceLinkLayerAddress: sender.Attrs().HardwareAddr}
		message := make([]byte, ndp.RALen(cfg))
		sendRA(t, sock, router, message[:ndp.BuildRA(message, 0, cfg)])
	}

	m, bus := newTestMonitor()
	if err := m.start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.stop)

	advertise(1800)
	awaitRouterEvents(t, bus, "an advertisement", 1, 0)
	routes, err := b.ListDefaultRoutes(host, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(routes) != 1 {
		t.Fatalf("the list has %+v, want one route", routes)
	}
	learnedRoute := routes[0]
	if learnedRoute.Proto != rtproto.RA || learnedRoute.Metric != rtproto.DemotedRAMetric {
		t.Fatalf("the learned route is %+v, want protocol %d at metric %d", learnedRoute, rtproto.RA, rtproto.DemotedRAMetric)
	}
	if learnedRoute.Left > 30*time.Minute || learnedRoute.Left < 29*time.Minute {
		t.Errorf("%v is left of a lifetime of half an hour", learnedRoute.Left)
	}

	// A route of Ze is no event of the monitor, and the list has both.
	if err := b.AddRoute(host, "::/0", learnedRoute.Gateway, 254, rtproto.Iface); err != nil {
		t.Fatal(err)
	}
	if routes, err = b.ListDefaultRoutes(host, 0); err != nil || len(routes) != 2 {
		t.Fatalf("the list has %+v, %v; want that of Ze and that of the kernel", routes, err)
	}

	advertise(0)
	awaitRouterEvents(t, bus, "Router Lifetime 0", 1, 1)
	if got := lastRouterCause(t, bus); got != iface.RouterRouteDeleted {
		t.Errorf("the cause is %q, want %q", got, iface.RouterRouteDeleted)
	}
	if routes, err = b.ListDefaultRoutes(host, 0); err != nil || len(routes) != 1 || routes[0].Proto != rtproto.Iface {
		t.Errorf("the list has %+v, %v; want the route of Ze alone", routes, err)
	}

	advertise(1800)
	awaitRouterEvents(t, bus, "a router again", 2, 1)

	// The solicitation comes first, while the monitor has seen the Router flag. The advertisement
	// makes the kernel delete its route, and with the next route the kernel sets the flag again
	// without a message (Linux 7.4). A loss of a flag that was not seen does not count.
	for _, step := range []struct {
		when    string
		message []byte
		// keeps says that the kernel must keep its route, or the step would not test that the
		// neighbor entry alone shows the loss and the return.
		keeps bool
	}{
		{"a Router Solicitation of the router", routerSolicitation(sender.Attrs().HardwareAddr), true},
		{"a Neighbor Advertisement without the Router flag", hostAdvertisement(t, sender), false},
	} {
		told := len(routerStory(t, bus))
		sendRA(t, sock, router, step.message)
		awaitHost(t, bus, step.when, told)
		if kept := hasLearnedRoute(t, b, host, "after "+step.when); step.keeps && !kept {
			t.Fatalf("after %s the kernel deleted its default route, and Ze counts on it", step.when)
		}

		told = len(routerStory(t, bus))
		advertise(1800)
		awaitAnnounced(t, bus, "an advertisement after "+step.when, told)
	}

	told := len(routerStory(t, bus))
	if err := b.SetAdminDown(router); err != nil {
		t.Fatal(err)
	}
	awaitCarrier(t, host, false)
	if err := b.SetAdminUp(router); err != nil {
		t.Fatal(err)
	}
	awaitCarrier(t, host, true)
	neighbor := linkLocalOf(t, sender).IP // The address went with the link, and this waits for it.
	if since := routerStory(t, bus)[told:]; len(since) != 0 {
		t.Fatalf("the carrier went and came back: %v, want no event", since)
	}
	sendEcho(t, raSender(t, host), host, neighbor)
	awaitHost(t, bus, "an answer without the Router flag after a carrier bounce", told)
	if !hasLearnedRoute(t, b, host, "after a carrier bounce and an answer without the Router flag") {
		t.Fatal("after a carrier bounce the kernel deleted its default route, and Ze counts on it")
	}

	told = len(routerStory(t, bus))
	advertise(1800)
	awaitAnnounced(t, bus, "an advertisement after the bounce", told)

	late, lateBus := newTestMonitor()
	if err := late.start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(late.stop)
	awaitRouterEvents(t, lateBus, "a monitor that starts after the advertisement", 1, 0)
}
