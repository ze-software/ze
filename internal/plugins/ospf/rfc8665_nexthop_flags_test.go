// Design: docs/architecture/wire/ospf.md -- OSPF Segment Routing forwarding.
// Related: sr_install.go -- srInstaller.installRoutes and forwarding, the producer this drives.
//
// VALIDATES: RFC 8665 section 5 on the outgoing label toward a next-hop that advertised the
// Prefix-SID: its E-Flag selects Explicit NULL, and its M-Flag makes NP and E ignored, PHP
// then following the prefix type (intra-area toward the prefix originator).
// PREVENTS: an installer that reads only the NP-Flag of the advertising next-hop.
package ospf

import (
	"net/netip"
	"testing"

	mplsfibevents "github.com/ze-software/ze/internal/core/mplsfib"
	ospfspf "github.com/ze-software/ze/internal/plugins/ospf/spf"
	"github.com/ze-software/ze/internal/plugins/ospf/sr"
	"github.com/ze-software/ze/internal/plugins/ospf/types"
)

// rfc8665PushTowardOriginator attaches primary Prefix-SID labels onto RouteEntry.Labels
// and installs transit mpls-fib entries for the intra-area prefix 10.0.0.9/32 whose only
// next-hop is its originator 10.0.0.9, advertising index 9 with flags. It verifies the
// matching transit swap/pop and zero OpPush on mpls-fib, and returns the primary label
// imposed toward the originator, or false when no label is imposed (penultimate-hop popping).
func rfc8665PushTowardOriginator(t *testing.T, flags sr.SIDFlags) (uint32, bool) {
	t.Helper()
	bus := &srCaptureBus{}
	inst := newTestInstaller(bus)
	orig := types.RouterID{10, 0, 0, 9}
	fec := netip.MustParsePrefix("10.0.0.9/32")
	nhOrig := netip.MustParseAddr("10.0.9.9")
	sids := map[netip.Prefix]srRemotePrefixSID{fec: {Originator: orig, SID: sr.PrefixSID{Flags: flags, Index: 9}}}
	caps := map[types.RouterID]sr.SRGB{orig: sr.NewSRGB([]sr.LabelRange{{Base: 16000, Size: 100}})}
	algos := map[types.RouterID][]uint8{orig: {0}}
	spfRoutes := []ospfspf.RouteEntry{{Prefix: fec, Origin: orig, Type: ospfspf.RouteIntraArea, NextHops: []ospfspf.NextHop{{Addr: nhOrig, Router: orig}}}}
	inst.attachPrimaryLabels(spfRoutes, nil, sids, caps, algos)
	var primary uint32
	var hasPrimary bool
	if len(spfRoutes[0].Labels) > 0 && len(spfRoutes[0].Labels[0]) > 0 {
		if len(spfRoutes[0].Labels[0]) != 1 {
			t.Fatalf("primary label stack toward the originator carries %d labels, want 1: %v", len(spfRoutes[0].Labels[0]), spfRoutes[0].Labels[0])
		}
		primary, hasPrimary = spfRoutes[0].Labels[0][0], true
	}

	routes := []srRoute{{Prefix: fec, Origin: orig, Type: ospfspf.RouteIntraArea, NextHops: []srNextHop{{Addr: nhOrig, Router: orig}}}}
	inst.installRoutes(routes, sids, caps, algos, sr.NewSRGB([]sr.LabelRange{{Base: 18000, Size: 100}}))
	var sawSwap, sawPop bool
	for _, e := range bus.entries {
		if e.Action != mplsfibevents.ActionAdd {
			continue
		}
		if e.Op == mplsfibevents.OpPush {
			t.Fatalf("srInstaller must emit zero OpPush, got %+v", e)
		}
		if e.NextHop != nhOrig {
			continue
		}
		if e.Op == mplsfibevents.OpSwap && e.InLabel == 18009 {
			if len(e.OutLabels) != 1 || e.OutLabels[0] != primary {
				t.Fatalf("transit swap OutLabels = %v, want [%d]: %+v", e.OutLabels, primary, e)
			}
			sawSwap = true
		}
		if e.Op == mplsfibevents.OpPop && e.InLabel == 18009 {
			sawPop = true
		}
	}
	if hasPrimary {
		if !sawSwap || sawPop {
			t.Fatalf("expected transit OpSwap 18009->%d (sawSwap=%v, sawPop=%v): %+v", primary, sawSwap, sawPop, bus.entries)
		}
		return primary, true
	}
	if !sawPop || sawSwap {
		t.Fatalf("expected transit OpPop 18009 for PHP (sawPop=%v, sawSwap=%v): %+v", sawPop, sawSwap, bus.entries)
	}
	return 0, false
}

// RFC requirement: RFC8665-5-7 positive -- toward the next-hop router that advertised the SID,
// its E-Flag and M-Flag are applied: NP=1 and E=0 pushes the SRGB label 16009, NP=1 and E=1
// pushes IPv4 Explicit NULL (0) instead, and M=1 ignores NP and E, so for this intra-area
// prefix whose originator is the next-hop both NP=0 and NP=1 with E=1 pop the label (PHP)
// rather than push 16009 or Explicit NULL.
func TestRFC8665NextHopEAndMFlagsApplied(t *testing.T) {
	// Goal: the installer reads E and M, not only NP. Method: one originator next-hop, one
	// flag set per case, the pushed label (or its absence, PHP) read from the mpls-fib entries.
	cases := []struct {
		name  string
		flags sr.SIDFlags
		push  bool
		want  uint32
	}{
		{"np-set", sr.SIDFlags{NP: true}, true, 16009},
		{"np-set-e-set", sr.SIDFlags{NP: true, E: true}, true, sr.ExplicitNullV4},
		{"m-set-np-clear", sr.SIDFlags{M: true}, false, 0},
		{"m-set-np-set-e-set", sr.SIDFlags{M: true, NP: true, E: true}, false, 0},
	}
	for _, c := range cases {
		label, ok := rfc8665PushTowardOriginator(t, c.flags)
		if ok != c.push {
			t.Fatalf("%s: label pushed = %v (label %d), want pushed = %v", c.name, ok, label, c.push)
		}
		if label != c.want {
			t.Fatalf("%s: pushed label %d, want %d", c.name, label, c.want)
		}
	}
}
