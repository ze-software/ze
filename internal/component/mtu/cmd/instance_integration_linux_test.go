//go:build linux

// Design: docs/architecture/diagnostics/path-mtu.md -- the run in a network instance, proven against the kernel

package cmd

import (
	"context"
	"net"
	"net/netip"
	"strings"
	"testing"

	"github.com/vishvananda/netlink"

	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/probe"
	"github.com/ze-software/ze/internal/test/userns"
	"github.com/ze-software/ze/internal/test/vrftest"
)

// redLinkMTU is the MTU of the link of red, and so its path MTU to the far address.
const redLinkMTU = 1300

// addRedPath gives the sender the VRF device red, with a second link to the same router
// and a route over it to the far network. red gets no unreachable default route. It
// answers the route.
func addRedPath(t *testing.T, p *clampedPath) *netlink.Route {
	t.Helper()
	const redTable = 1001 // publishInstances numbers from here
	redRouter := netip.MustParseAddr("10.99.3.2")
	red := vrftest.AddDevice(t, "red", redTable, "")
	addVeth(t, p.senderHandle, "sr1", "rs1", p.router)
	link, err := p.senderHandle.LinkByName("sr1")
	if err != nil {
		t.Fatalf("link sr1: %v", err)
	}
	// The master comes before the addresses: the kernel puts their routes in
	// the table of the master.
	if err := p.senderHandle.LinkSetMaster(link, red); err != nil {
		t.Fatalf("put sr1 in red: %v", err)
	}
	configureLink(t, p.senderHandle, "sr1", redLinkMTU, netip.MustParseAddr("10.99.3.1"), netip.MustParseAddr("fd99:3::1"))
	configureLink(t, p.routerHandle, "rs1", redLinkMTU, redRouter, netip.MustParseAddr("fd99:3::2"))
	route := &netlink.Route{
		LinkIndex: link.Attrs().Index,
		Dst:       &net.IPNet{IP: net.IPv4(10, 99, 2, 0).To4(), Mask: net.CIDRMask(24, 32)},
		Gw:        redRouter.AsSlice(),
		Table:     redTable,
	}
	if err := p.senderHandle.RouteAdd(route); err != nil {
		t.Fatalf("add the route of red: %v", err)
	}
	addRoute(t, p.farHandle, "fr0", netip.MustParsePrefix("10.99.3.0/24"), routerFarAddr)
	return route
}

// VALIDATES: spec-vrf-4a AC-12, K-12 and A-4: one address is in two tables, and
// the kernel holds another path MTU in each. `show network instance red mtu host`
// answers the route, the probes and the estimate of red, and the bare command
// those of the main table. An instance with no device measures nothing, although
// the main table reaches the address.
// PREVENTS: a figure of the default instance in the answer for red.
// METHOD: the handler with its production reads, over the clamped path of
// search_integration_linux_test.go. The main table goes over sr0: its link has
// 1500 and the router clamps to 1400. The VRF device red goes over sr1, a second
// link to the same router with 1300.
//
// MUTATION: run.go, liveDepsIn: hand networkinstance.Ref{} to openLiveProber
// (path-mtu 1400), hand "" to probe.KernelPathMTU (cached-path-mtu 1500), or
// hand networkinstance.Ref{} to routeInterfaceOf (underlay sr0).
func TestShowMTUInInstanceUsesItsTable(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	withClampedPath(t, func(p *clampedPath) {
		addRedPath(t, p)

		// blue is configured and has no device.
		publishInstances(t, "red", "blue")

		requireFigures(t, payloadOf(t, showMTUIn(t, "red", argHost, farAddr4.String())), redLinkMTU, redLinkMTU, "sr1")
		requireFigures(t, payloadOf(t, showMTUIn(t, "", argHost, farAddr4.String())), pathClampMTU, pathLinkMTU, "sr0")

		lost := payloadOf(t, showMTUIn(t, "blue", argHost, farAddr4.String()))
		if got := text(t, lost, fieldStatus); got != runStatusNothingMeasured.String() {
			t.Errorf("the status in blue, which has no device, is %q, want %q", got, runStatusNothingMeasured)
		}
		if !hasNoteContaining(t, lost, `"blue"`) {
			t.Errorf("no note names the instance with no device: %v", noteTexts(t, lost))
		}
	})
}

// VALIDATES: spec-vrf-4a K-12 against the kernel: with no route in red, and no unreachable
// default route there, `show network instance red mtu host` is refused, although the main
// table reaches the address and the kernel would send the probes there.
// PREVENTS: the path MTU 1400 of the main table under the name of red.
//
// MUTATION: instance.go, runMTUInInstance: remove both tests of the route.
func TestShowMTUInInstanceWithoutRouteIsRefused(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	withClampedPath(t, func(p *clampedPath) {
		route := addRedPath(t, p)
		publishInstances(t, "red")
		requireFigures(t, payloadOf(t, showMTUIn(t, "red", argHost, farAddr4.String())), redLinkMTU, redLinkMTU, "sr1")

		if err := p.senderHandle.RouteDel(route); err != nil {
			t.Fatalf("delete the route of red: %v", err)
		}
		resp := showMTUIn(t, "red", argHost, farAddr4.String())
		if resp.Status != plugin.StatusError {
			t.Fatalf("red has no route to %s and answered %q: %v", farAddr4, resp.Status, resp.Data)
		}
		for _, want := range []string{
			"no route to " + farAddr4.String() + ` in network instance "red"`,
			"fix: show network instance red route",
		} {
			if !strings.Contains(resp.Error, want) {
				t.Errorf("refusal %q does not say %q", resp.Error, want)
			}
		}
	})
}

// VALIDATES: spec-vrf-4a K-12: when the kernel refuses a send and queues no figure, the
// prober of red reads the estimate in the table of red.
// PREVENTS: the 1500 of the main table as the figure of a refusal in red.
//
// MUTATION: search.go, localRefusal: hand "" to probe.KernelPathMTU in place of w.device.
func TestLocalRefusalReadsTheEstimateOfTheInstance(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	withClampedPath(t, func(p *clampedPath) {
		addRedPath(t, p)
		for device, want := range map[string]uint32{"red": redLinkMTU, "": pathLinkMTU} {
			w, err := openWireProber(context.Background(), farAddr4, netip.Addr{}, probe.DFHonorCache, device)
			if err != nil {
				t.Fatalf("open the prober of %q: %v", device, err)
			}
			answer, err := w.localRefusal(context.Background())
			if err != nil {
				t.Errorf("the refusal in %q: %v", device, err)
			}
			if answer.outcome != probeRefusedReported || !answer.local || answer.mtu != want {
				t.Errorf("the refusal in %q is %+v, want a local one that reports %d", device, answer, want)
			}
			if err := w.close(); err != nil {
				t.Errorf("close the prober of %q: %v", device, err)
			}
		}
	})
}
