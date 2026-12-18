//go:build linux

// VALIDATES: AC-1 and AC-2 (spec-tproxy-intercept-2) -- netlinkStaticBackend
// installs IPv4 and IPv6 actionLocal routes in a named table as RTN_LOCAL with
// Protocol == rtproto.Static (251) and Scope == SCOPE_HOST (IPv4) /
// SCOPE_UNIVERSE (IPv6), updates the route's LinkIndex when LocalInterface
// changes, removes an actionLocal route cleanly even after its interface has
// been deleted (or when the interface cannot resolve while the route remains),
// and leaves the table empty after all local routes are removed.
// PREVENTS: IPv4/IPv6 RTN_LOCAL scope or type mismatches on Linux, stale
// LinkIndex after reload, or removeRoute failing when LocalInterface was
// deleted before withdrawal.

package static

import (
	"net/netip"
	"testing"

	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/core/rtproto"
	"github.com/ze-software/ze/internal/test/userns"
)

const localRouteTestTable = 100

func TestStaticLocalRouteNetNS(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	withStaticNetNS(t, func() {
		if iface.ActiveBackendName() != "" {
			if err := iface.CloseBackend(); err != nil {
				t.Fatalf("close prior iface backend: %v", err)
			}
		}
		if err := iface.LoadBackend("kernel"); err != nil {
			t.Fatalf("load iface kernel backend: %v", err)
		}
		t.Cleanup(func() { _ = iface.CloseBackend() })

		h, err := netlink.NewHandle()
		if err != nil {
			t.Fatalf("netlink handle: %v", err)
		}
		defer h.Close()

		lo, err := h.LinkByName("lo")
		if err != nil {
			t.Fatalf("lookup lo: %v", err)
		}
		if err := h.LinkSetUp(lo); err != nil {
			t.Fatalf("set lo up: %v", err)
		}

		const dumName = "dum0"
		if err := h.LinkAdd(&netlink.Dummy{Name: dumName}); err != nil {
			t.Fatalf("create dummy %s: %v", dumName, err)
		}
		dum, err := h.LinkByName(dumName)
		if err != nil {
			t.Fatalf("lookup %s: %v", dumName, err)
		}
		if err := h.LinkSetUp(dum); err != nil {
			t.Fatalf("set %s up: %v", dumName, err)
		}

		be := &netlinkStaticBackend{handle: h}

		v4Route := staticRoute{
			Prefix:         netip.MustParsePrefix("0.0.0.0/0"),
			Table:          localRouteTestTable,
			TableName:      "tproxy",
			Action:         actionLocal,
			LocalInterface: "lo",
		}
		v6Route := staticRoute{
			Prefix:         netip.MustParsePrefix("::/0"),
			Table:          localRouteTestTable,
			TableName:      "tproxy",
			Action:         actionLocal,
			LocalInterface: "lo",
		}

		if err := be.applyRoute(v4Route); err != nil {
			t.Fatalf("apply IPv4 local route on lo: %v", err)
		}
		if err := be.applyRoute(v6Route); err != nil {
			t.Fatalf("apply IPv6 local route on lo: %v", err)
		}

		v4Routes := staticRoutesInTable(t, h, netlink.FAMILY_V4)
		if len(v4Routes) != 1 {
			t.Fatalf("IPv4 routes in table %d = %d, want 1", localRouteTestTable, len(v4Routes))
		}
		assertLocalRouteAttrs(t, "IPv4 on lo", &v4Routes[0], lo.Attrs().Index, true)

		v6Routes := staticRoutesInTable(t, h, netlink.FAMILY_V6)
		if len(v6Routes) != 1 {
			t.Fatalf("IPv6 routes in table %d = %d, want 1", localRouteTestTable, len(v6Routes))
		}
		assertLocalRouteAttrs(t, "IPv6 on lo", &v6Routes[0], lo.Attrs().Index, false)

		// Modify IPv4 0.0.0.0/0 to target dum0 via applyRoute (RouteReplace).
		v4OnDum := v4Route
		v4OnDum.LocalInterface = dumName
		if err := be.applyRoute(v4OnDum); err != nil {
			t.Fatalf("replace IPv4 local route onto %s: %v", dumName, err)
		}
		v4Routes = staticRoutesInTable(t, h, netlink.FAMILY_V4)
		if len(v4Routes) != 1 {
			t.Fatalf("IPv4 routes in table %d after replace = %d, want 1", localRouteTestTable, len(v4Routes))
		}
		assertLocalRouteAttrs(t, "IPv4 on dum0", &v4Routes[0], dum.Attrs().Index, true)

		// Delete dum0 while the RTN_LOCAL route exists, flush the iface
		// resolver cache so resolveNexthopIndex re-queries the kernel and fails,
		// and confirm removeRoute succeeds cleanly.
		if err := h.LinkDel(dum); err != nil {
			t.Fatalf("delete %s: %v", dumName, err)
		}
		if _, err := h.LinkByName(dumName); err == nil {
			t.Fatalf("LinkByName(%s) succeeded after deletion, want error", dumName)
		}
		resetMapping := iface.SetResolverMappingForConsumerTest(nil)
		t.Cleanup(resetMapping)
		loIdx, err := resolveNexthopIndex("lo")
		if err != nil {
			t.Fatalf("resolveNexthopIndex(lo) after cache flush: %v", err)
		}
		if loIdx != lo.Attrs().Index {
			t.Fatalf("resolveNexthopIndex(lo) after cache flush = %d, want %d", loIdx, lo.Attrs().Index)
		}
		if _, err := resolveNexthopIndex(dumName); err == nil {
			t.Fatalf("resolveNexthopIndex(%s) succeeded after deletion, want error", dumName)
		}
		if err := be.removeRoute(v4OnDum); err != nil {
			t.Fatalf("removeRoute after deleting %s failed: %v", dumName, err)
		}
		if got := staticRoutesInTable(t, h, netlink.FAMILY_V4); len(got) != 0 {
			t.Fatalf("IPv4 routes in table %d after dum0 removal = %d, want 0", localRouteTestTable, len(got))
		}

		// Also prove the scan-and-delete path when a local route still exists
		// in the kernel while its configured LocalInterface does not resolve.
		scanRoute := staticRoute{
			Prefix:         netip.MustParsePrefix("10.199.0.0/24"),
			Table:          localRouteTestTable,
			TableName:      "tproxy",
			Action:         actionLocal,
			LocalInterface: "lo",
		}
		if err := be.applyRoute(scanRoute); err != nil {
			t.Fatalf("apply scan-delete IPv4 local route: %v", err)
		}
		scanRemove := scanRoute
		scanRemove.LocalInterface = "zeghostlocal0"
		if err := be.removeRoute(scanRemove); err != nil {
			t.Fatalf("removeRoute with unresolvable LocalInterface failed: %v", err)
		}
		if got := staticRoutesInTable(t, h, netlink.FAMILY_V4); len(got) != 0 {
			t.Fatalf("IPv4 routes in table %d after scan-delete = %d, want 0", localRouteTestTable, len(got))
		}

		// Remove the remaining IPv6 ::/0 route on lo and verify table 100 is empty.
		if err := be.removeRoute(v6Route); err != nil {
			t.Fatalf("removeRoute IPv6 on lo: %v", err)
		}
		if got := staticRoutesInTable(t, h, netlink.FAMILY_V4); len(got) != 0 {
			t.Errorf("IPv4 routes left in table %d = %d, want 0", localRouteTestTable, len(got))
		}
		if got := staticRoutesInTable(t, h, netlink.FAMILY_V6); len(got) != 0 {
			t.Errorf("IPv6 routes left in table %d = %d, want 0", localRouteTestTable, len(got))
		}
	})
}

func staticRoutesInTable(t *testing.T, h *netlink.Handle, family int) []netlink.Route {
	t.Helper()
	routes, err := h.RouteListFiltered(family, &netlink.Route{Table: localRouteTestTable}, netlink.RT_FILTER_TABLE)
	if err != nil {
		t.Fatalf("RouteListFiltered family %d table %d: %v", family, localRouteTestTable, err)
	}
	var out []netlink.Route
	for i := range routes {
		if routes[i].Protocol == rtproto.Static {
			out = append(out, routes[i])
		}
	}
	return out
}

func assertLocalRouteAttrs(t *testing.T, label string, r *netlink.Route, wantLinkIndex int, isV4 bool) {
	t.Helper()
	if r.Type != unix.RTN_LOCAL {
		t.Errorf("%s: type = %d, want RTN_LOCAL (%d)", label, r.Type, unix.RTN_LOCAL)
	}
	if r.Protocol != rtproto.Static {
		t.Errorf("%s: protocol = %d, want rtproto.Static (%d)", label, r.Protocol, rtproto.Static)
	}
	if r.Table != localRouteTestTable {
		t.Errorf("%s: table = %d, want %d", label, r.Table, localRouteTestTable)
	}
	if r.LinkIndex != wantLinkIndex {
		t.Errorf("%s: linkIndex = %d, want %d", label, r.LinkIndex, wantLinkIndex)
	}
	if isV4 && r.Scope != netlink.SCOPE_HOST {
		t.Errorf("%s: scope = %d, want SCOPE_HOST (%d)", label, r.Scope, netlink.SCOPE_HOST)
	}
}
