// VALIDATES: spec-ospf-ext-5 AC-6/AC-8/AC-9/AC-10/AC-11 -- the reception->install
// driver computes the outgoing label from the NEXT-HOP router's SRGB (RFC 8665 §5:
// SRGB(next-hop).Label(index), not the originator's), applies the NP/E/M PHP rules
// only at the penultimate hop (next-hop == originator) and swaps unconditionally at a
// transit hop, attaches primary ingress labels onto RouteEntry.Labels and emits transit
// swap/pop on mpls-fib toward the SPF next-hop, ignores unknown-algorithm and duplicate
// Prefix-SIDs, and withdraws stale transit in-labels.
// PREVENTS: a mislabelled push (originator SRGB used at a transit hop), an install for
// a non-SR next hop, PHP applied at a transit hop, a leaked entry.
package ospf

import (
	"context"
	"encoding/json"
	"net"
	"net/netip"
	"slices"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/core/family"
	mplsfibevents "github.com/ze-software/ze/internal/core/mplsfib"
	"github.com/ze-software/ze/internal/core/rib/locrib"
	ospfneighbor "github.com/ze-software/ze/internal/plugins/ospf/neighbor"
	"github.com/ze-software/ze/internal/plugins/ospf/packet"
	ospfspf "github.com/ze-software/ze/internal/plugins/ospf/spf"
	"github.com/ze-software/ze/internal/plugins/ospf/sr"
	"github.com/ze-software/ze/internal/plugins/ospf/types"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

func newTestInstaller(bus *srCaptureBus) *srInstaller {
	return &srInstaller{fib: newSRFIB(bus, mplsSourceOSPFSR), af: "ipv4", explicitNull: sr.ExplicitNullV4}
}

func TestSRInstallPrefixSIDPushAndSwap(t *testing.T) {
	bus := &srCaptureBus{}
	inst := newTestInstaller(bus)
	orig := types.RouterID{10, 0, 0, 9}
	fec := netip.MustParsePrefix("10.0.0.9/32")
	nh := netip.MustParseAddr("10.0.0.2")
	// RFC 8665 §5: the label is SRGB(next-hop).Label(index). Here the SPF next-hop router
	// IS the SID originator (the destination is directly attached: this node is the
	// penultimate hop), so the next-hop SRGB is the originator's and the label is 16009 --
	// the same value as before, but now for the RFC-correct reason (next-hop SRGB, not a
	// hard-coded "originator SRGB"). The heterogeneous-SRGB transit case is covered by
	// TestSRInstallHeterogeneousSRGB.
	routes := []srRoute{{Prefix: fec, Origin: orig, NextHops: []srNextHop{{Addr: nh, Router: orig}}}}
	sids := map[netip.Prefix]srRemotePrefixSID{
		fec: {Originator: orig, SID: sr.PrefixSID{Flags: sr.SIDFlags{NP: true}, Index: 9}},
	}
	// Next-hop (== originator) SRGB base 16000 -> label 16009; my SRGB base 16500 -> in-label 16509.
	caps := map[types.RouterID]sr.SRGB{orig: sr.NewSRGB([]sr.LabelRange{{Base: 16000, Size: 100}})}
	algos := map[types.RouterID][]uint8{orig: {0}}
	mySRGB := sr.NewSRGB([]sr.LabelRange{{Base: 16500, Size: 100}})

	spfRoutes := []ospfspf.RouteEntry{{
		Prefix:   fec,
		Origin:   orig,
		Type:     ospfspf.RouteIntraArea,
		NextHops: []ospfspf.NextHop{{Addr: nh, Router: orig}},
	}}
	inst.attachPrimaryLabels(spfRoutes, nil, sids, caps, algos)
	if len(spfRoutes[0].Labels) != 1 || !slices.Equal(spfRoutes[0].Labels[0], []uint32{16009}) {
		t.Fatalf("primary Labels = %v, want [[16009]]", spfRoutes[0].Labels)
	}

	inst.installRoutes(routes, sids, caps, algos, mySRGB)
	var swap *mplsfibevents.Entry
	for i := range bus.entries {
		if bus.entries[i].Op == mplsfibevents.OpPush {
			t.Fatalf("srInstaller must emit zero OpPush, got %+v", bus.entries[i])
		}
		if bus.entries[i].Op == mplsfibevents.OpSwap {
			swap = &bus.entries[i]
		}
	}
	if swap == nil || swap.InLabel != 16509 || len(swap.OutLabels) != 1 || swap.OutLabels[0] != 16009 || swap.NextHop != nh {
		t.Fatalf("transit swap wrong: %+v", swap)
	}
}

func TestSRInstallUnknownAlgorithmIgnored(t *testing.T) {
	bus := &srCaptureBus{}
	inst := newTestInstaller(bus)
	orig := types.RouterID{10, 0, 0, 9}
	fec := netip.MustParsePrefix("10.0.0.9/32")
	routes := []srRoute{{Prefix: fec, Origin: orig, NextHops: []srNextHop{{Addr: netip.MustParseAddr("10.0.0.2"), Router: orig}}}}
	// Algorithm 1 (Strict SPF) is not computed by Ze -> recorded, not installed (AC-10).
	sids := map[netip.Prefix]srRemotePrefixSID{fec: {Originator: orig, SID: sr.PrefixSID{Algorithm: 1, Index: 9}}}
	caps := map[types.RouterID]sr.SRGB{orig: sr.NewSRGB([]sr.LabelRange{{Base: 16000, Size: 100}})}
	algos := map[types.RouterID][]uint8{orig: {0, 1}}
	inst.installRoutes(routes, sids, caps, algos, sr.SRGB{})
	if len(bus.entries) != 0 {
		t.Fatalf("unsupported-algorithm Prefix-SID must not install: %+v", bus.entries)
	}
}

func TestSRInstallDuplicateIgnored(t *testing.T) {
	bus := &srCaptureBus{}
	inst := newTestInstaller(bus)
	orig := types.RouterID{10, 0, 0, 9}
	fec := netip.MustParsePrefix("10.0.0.9/32")
	routes := []srRoute{{Prefix: fec, Origin: orig, NextHops: []srNextHop{{Addr: netip.MustParseAddr("10.0.0.2"), Router: orig}}}}
	sids := map[netip.Prefix]srRemotePrefixSID{fec: {Originator: orig, SID: sr.PrefixSID{Index: 9}, Duplicate: true}}
	caps := map[types.RouterID]sr.SRGB{orig: sr.NewSRGB([]sr.LabelRange{{Base: 16000, Size: 100}})}
	algos := map[types.RouterID][]uint8{orig: {0}}
	inst.installRoutes(routes, sids, caps, algos, sr.SRGB{})
	if len(bus.entries) != 0 {
		t.Fatalf("duplicate Prefix-SID must not install: %+v", bus.entries)
	}
}

func TestSRInstallNonSRNextHop(t *testing.T) {
	bus := &srCaptureBus{}
	inst := newTestInstaller(bus)
	orig := types.RouterID{10, 0, 0, 9}
	fec := netip.MustParsePrefix("10.0.0.9/32")
	routes := []srRoute{{Prefix: fec, Origin: orig, NextHops: []srNextHop{{Addr: netip.MustParseAddr("10.0.0.2"), Router: orig}}}}
	sids := map[netip.Prefix]srRemotePrefixSID{fec: {Originator: orig, SID: sr.PrefixSID{Index: 9}}}
	// No capabilities for the next-hop router -> non-SR next hop, nothing installed.
	inst.installRoutes(routes, sids, map[types.RouterID]sr.SRGB{}, map[types.RouterID][]uint8{}, sr.SRGB{})
	if len(bus.entries) != 0 {
		t.Fatalf("must not install toward a non-SR originator: %+v", bus.entries)
	}
}

func TestSRInstallIndexOutOfRange(t *testing.T) {
	bus := &srCaptureBus{}
	inst := newTestInstaller(bus)
	orig := types.RouterID{10, 0, 0, 9}
	fec := netip.MustParsePrefix("10.0.0.9/32")
	routes := []srRoute{{Prefix: fec, Origin: orig, NextHops: []srNextHop{{Addr: netip.MustParseAddr("10.0.0.2"), Router: orig}}}}
	// Index 500 beyond the SRGB size 100 -> rejected (AC-6).
	sids := map[netip.Prefix]srRemotePrefixSID{fec: {Originator: orig, SID: sr.PrefixSID{Index: 500}}}
	caps := map[types.RouterID]sr.SRGB{orig: sr.NewSRGB([]sr.LabelRange{{Base: 16000, Size: 100}})}
	algos := map[types.RouterID][]uint8{orig: {0}}
	inst.installRoutes(routes, sids, caps, algos, sr.SRGB{})
	if len(bus.entries) != 0 {
		t.Fatalf("out-of-range index must not install: %+v", bus.entries)
	}
}

func TestSRInstallWithdrawsStale(t *testing.T) {
	bus := &srCaptureBus{}
	inst := newTestInstaller(bus)
	orig := types.RouterID{10, 0, 0, 9}
	fec := netip.MustParsePrefix("10.0.0.9/32")
	nh := netip.MustParseAddr("10.0.0.2")
	routes := []srRoute{{Prefix: fec, Origin: orig, NextHops: []srNextHop{{Addr: nh, Router: orig}}}}
	sids := map[netip.Prefix]srRemotePrefixSID{fec: {Originator: orig, SID: sr.PrefixSID{Flags: NPtrue(), Index: 9}}}
	caps := map[types.RouterID]sr.SRGB{orig: sr.NewSRGB([]sr.LabelRange{{Base: 16000, Size: 100}})}
	algos := map[types.RouterID][]uint8{orig: {0}}
	mySRGB := sr.NewSRGB([]sr.LabelRange{{Base: 16500, Size: 100}})
	spfRoutes := []ospfspf.RouteEntry{{
		Prefix:   fec,
		Origin:   orig,
		Type:     ospfspf.RouteIntraArea,
		NextHops: []ospfspf.NextHop{{Addr: nh, Router: orig}},
	}}
	inst.attachPrimaryLabels(spfRoutes, nil, sids, caps, algos)
	if len(spfRoutes[0].Labels) != 1 || !slices.Equal(spfRoutes[0].Labels[0], []uint32{16009}) {
		t.Fatalf("initial primary Labels = %v, want [[16009]]", spfRoutes[0].Labels)
	}
	// With no SIDs on the next run, attachPrimaryLabels clears RouteEntry.Labels to nil.
	inst.attachPrimaryLabels(spfRoutes, nil, nil, caps, algos)
	if spfRoutes[0].Labels != nil {
		t.Fatalf("stale primary Labels must be cleared to nil, got %v", spfRoutes[0].Labels)
	}

	inst.installRoutes(routes, sids, caps, algos, mySRGB)
	before := len(bus.entries)
	// Next run: the route is gone -> the transit swap in-label 16509 must be withdrawn.
	inst.installRoutes(nil, nil, caps, algos, mySRGB)
	for _, e := range bus.entries {
		if e.Op == mplsfibevents.OpPush {
			t.Fatalf("srInstaller must emit zero OpPush, got %+v", e)
		}
	}
	var sawRemoveSwap bool
	for _, e := range bus.entries[before:] {
		if e.Action == mplsfibevents.ActionRemove && e.Op == mplsfibevents.OpSwap && e.InLabel == 16509 {
			sawRemoveSwap = true
		}
	}
	if !sawRemoveSwap {
		t.Fatalf("stale transit swap 16509 must be withdrawn on the next run: %+v", bus.entries[before:])
	}
}

// TestSRInstallHeterogeneousSRGB is the RFC 8665 §5 regression: the pushed/swapped label
// is SRGB(NEXT-HOP router).Label(index), NOT the originator's SRGB, and the NP/E/M
// PHP/Explicit-NULL rules apply ONLY at the penultimate hop (next-hop == originator).
// Topology I -> T2 -> E: E (originator) SRGB base 16000 index 9 -> its own label 16009;
// T2 (transit) SRGB base 17000 -> label 17009. At the ingress the SPF next-hop is T2, so
// the pushed label is T2's 17009 (a homogeneous-SRGB fix would wrongly push 16009), and
// E's NP flag is ignored at the transit hop (swap on unconditionally, no PHP).
func TestSRInstallHeterogeneousSRGB(t *testing.T) {
	e := types.RouterID{10, 0, 0, 9}  // originator / egress
	t2 := types.RouterID{10, 0, 0, 2} // transit next-hop router
	fec := netip.MustParsePrefix("10.0.0.9/32")
	nhT2 := netip.MustParseAddr("10.0.0.2") // interface address that resolves to T2
	// NP set on the Prefix-SID: it MUST be ignored at the transit hop (next-hop != originator).
	sids := map[netip.Prefix]srRemotePrefixSID{fec: {Originator: e, SID: sr.PrefixSID{Flags: sr.SIDFlags{NP: true}, Index: 9}}}
	caps := map[types.RouterID]sr.SRGB{
		e:  sr.NewSRGB([]sr.LabelRange{{Base: 16000, Size: 100}}),
		t2: sr.NewSRGB([]sr.LabelRange{{Base: 17000, Size: 100}}),
	}
	algos := map[types.RouterID][]uint8{e: {0}, t2: {0}}
	mySRGB := sr.NewSRGB([]sr.LabelRange{{Base: 18000, Size: 100}}) // my in-label 18009

	// Transit case: next-hop is T2 (T2 != E) -> label from T2's SRGB, NP ignored.
	busTransit := &srCaptureBus{}
	instTransit := newTestInstaller(busTransit)
	spfTransit := []ospfspf.RouteEntry{{Prefix: fec, Origin: e, NextHops: []ospfspf.NextHop{{Addr: nhT2, Router: t2}}}}
	instTransit.attachPrimaryLabels(spfTransit, nil, sids, caps, algos)
	if len(spfTransit[0].Labels) != 1 || !slices.Equal(spfTransit[0].Labels[0], []uint32{17009}) {
		t.Fatalf("transit primary Labels must use T2's SRGB label 17009 (not the originator's 16009): %v", spfTransit[0].Labels)
	}
	instTransit.installRoutes(
		[]srRoute{{Prefix: fec, Origin: e, NextHops: []srNextHop{{Addr: nhT2, Router: t2}}}},
		sids, caps, algos, mySRGB)
	var swap *mplsfibevents.Entry
	for i := range busTransit.entries {
		if busTransit.entries[i].Op == mplsfibevents.OpPush {
			t.Fatalf("srInstaller must emit zero OpPush, got %+v", busTransit.entries[i])
		}
		if busTransit.entries[i].Op == mplsfibevents.OpSwap {
			swap = &busTransit.entries[i]
		}
	}
	if swap == nil || swap.InLabel != 18009 || len(swap.OutLabels) != 1 || swap.OutLabels[0] != 17009 || swap.NextHop != nhT2 {
		t.Fatalf("transit swap must be 18009 -> T2's 17009: %+v", swap)
	}

	// Penultimate case: next-hop IS E (E == originator) with NP clear -> PHP: nil primary Labels, transit OpPop.
	// This proves the NP/E/M rules apply only at the penultimate hop.
	sidsPHP := map[netip.Prefix]srRemotePrefixSID{fec: {Originator: e, SID: sr.PrefixSID{Index: 9}}}
	nhE := netip.MustParseAddr("10.0.9.9") // interface address that resolves to E
	busPHP := &srCaptureBus{}
	instPHP := newTestInstaller(busPHP)
	spfPHP := []ospfspf.RouteEntry{{Prefix: fec, Origin: e, NextHops: []ospfspf.NextHop{{Addr: nhE, Router: e}}}}
	instPHP.attachPrimaryLabels(spfPHP, nil, sidsPHP, caps, algos)
	if spfPHP[0].Labels != nil {
		t.Fatalf("penultimate hop with NP=0 must PHP (nil primary Labels): %v", spfPHP[0].Labels)
	}
	instPHP.installRoutes(
		[]srRoute{{Prefix: fec, Origin: e, NextHops: []srNextHop{{Addr: nhE, Router: e}}}},
		sidsPHP, caps, algos, mySRGB)
	var pop *mplsfibevents.Entry
	for i := range busPHP.entries {
		if busPHP.entries[i].Op == mplsfibevents.OpPush {
			t.Fatalf("penultimate hop with NP=0 must emit zero OpPush: %+v", busPHP.entries[i])
		}
		if busPHP.entries[i].Op == mplsfibevents.OpPop && busPHP.entries[i].Action == mplsfibevents.ActionAdd {
			pop = &busPHP.entries[i]
		}
	}
	if pop == nil || pop.InLabel != 18009 || pop.NextHop != nhE {
		t.Fatalf("penultimate hop with NP=0 must program transit OpPop 18009 toward %v: %+v", nhE, busPHP.entries)
	}
}

// NPtrue returns a SIDFlags with NP set (test helper avoiding an inline struct literal).
func NPtrue() sr.SIDFlags { return sr.SIDFlags{NP: true} }

// TestOSPFSRLabelsAttachedToLocRIBPath validates spec-fib-kernel-label-ownership
// AC-6 end-to-end across srInstaller, spf.Computer, locrib.RIB, and forked
// routeinstall.Sink:
//   - ActionKeep attaches [outLabel] onto RouteEntry.Labels -> locrib.Path.Labels,
//   - ActionExplicitNull attaches [explicitNull] (0 for IPv4, 2 for IPv6),
//   - ActionPHP leaves Labels nil (RFC 3032 Section 2.1: no Implicit NULL on wire),
//   - srInstaller emits zero OpPush on mpls-fib while keeping transit OpSwap / OpPop
//     and Adj-SID OpPop entries on mpls-fib,
//   - Prefix-SID flag/SRGB changes without topology changes update locrib.Path.Labels,
//   - Forked OSPF (initSPFWithLocRIB(nil) + routeinstall.Sink) ships primary SR labels
//     in rpc.RouteInstallEntry.Labels.
func TestOSPFSRLabelsAttachedToLocRIBPath(t *testing.T) {
	t.Run("actions-and-no-mpls-fib-push", func(t *testing.T) {
		orig := types.RouterID{10, 0, 0, 9}
		transit := types.RouterID{10, 0, 0, 2}
		fec4 := netip.MustParsePrefix("10.0.0.9/32")
		nhOrig := netip.MustParseAddr("10.0.9.9")
		nhTransit := netip.MustParseAddr("10.0.0.2")
		caps := map[types.RouterID]sr.SRGB{
			orig:    sr.NewSRGB([]sr.LabelRange{{Base: 16000, Size: 100}}),
			transit: sr.NewSRGB([]sr.LabelRange{{Base: 17000, Size: 100}}),
		}
		algos := map[types.RouterID][]uint8{orig: {0}, transit: {0}}
		mySRGB := sr.NewSRGB([]sr.LabelRange{{Base: 18000, Size: 100}})

		cases := []struct {
			name        string
			flags       sr.SIDFlags
			wantPrimary []uint32
			wantOp      mplsfibevents.Op
			wantSwapOut uint32
		}{
			{name: "keep", flags: sr.SIDFlags{NP: true}, wantPrimary: []uint32{16009}, wantOp: mplsfibevents.OpSwap, wantSwapOut: 16009},
			{name: "explicit-null-v4", flags: sr.SIDFlags{NP: true, E: true}, wantPrimary: []uint32{sr.ExplicitNullV4}, wantOp: mplsfibevents.OpSwap, wantSwapOut: sr.ExplicitNullV4},
			{name: "php", flags: sr.SIDFlags{}, wantPrimary: nil, wantOp: mplsfibevents.OpPop},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				bus := &srCaptureBus{}
				inst := newTestInstaller(bus)
				sids := map[netip.Prefix]srRemotePrefixSID{
					fec4: {Originator: orig, SID: sr.PrefixSID{Flags: tc.flags, Index: 9}},
				}
				spfRoutes := []ospfspf.RouteEntry{{
					Prefix: fec4, Origin: orig, Type: ospfspf.RouteIntraArea,
					NextHops: []ospfspf.NextHop{{Addr: nhOrig, Router: orig}},
				}}
				inst.attachPrimaryLabels(spfRoutes, nil, sids, caps, algos)
				var gotPrimary []uint32
				if len(spfRoutes[0].Labels) > 0 {
					gotPrimary = spfRoutes[0].Labels[0]
				}
				if !slices.Equal(gotPrimary, tc.wantPrimary) {
					t.Fatalf("primary Labels = %v, want %v", gotPrimary, tc.wantPrimary)
				}

				srRoutes := []srRoute{{Prefix: fec4, Origin: orig, Type: ospfspf.RouteIntraArea, NextHops: []srNextHop{{Addr: nhOrig, Router: orig}}}}
				inst.installRoutes(srRoutes, sids, caps, algos, mySRGB)
				var sawTransit bool
				for _, e := range bus.entries {
					if e.Op == mplsfibevents.OpPush {
						t.Fatalf("srInstaller must emit zero OpPush on mpls-fib, got %+v", e)
					}
					if e.Action == mplsfibevents.ActionAdd && e.Op == tc.wantOp && e.InLabel == 18009 {
						if tc.wantOp == mplsfibevents.OpSwap && (len(e.OutLabels) != 1 || e.OutLabels[0] != tc.wantSwapOut) {
							t.Fatalf("transit swap OutLabels = %v, want [%d]", e.OutLabels, tc.wantSwapOut)
						}
						sawTransit = true
					}
				}
				if !sawTransit {
					t.Fatalf("expected transit %v for in-label 18009, got %+v", tc.wantOp, bus.entries)
				}
			})
		}

		// ECMP with one transit hop (ActionKeep -> [17009]) and one PHP originator hop (nil).
		bus := &srCaptureBus{}
		inst := newTestInstaller(bus)
		sids := map[netip.Prefix]srRemotePrefixSID{
			fec4: {Originator: orig, SID: sr.PrefixSID{Index: 9}},
		}
		ecmpRoutes := []ospfspf.RouteEntry{{
			Prefix: fec4, Origin: orig, Type: ospfspf.RouteIntraArea,
			NextHops: []ospfspf.NextHop{{Addr: nhTransit, Router: transit}, {Addr: nhOrig, Router: orig}},
		}}
		inst.attachPrimaryLabels(ecmpRoutes, nil, sids, caps, algos)
		if len(ecmpRoutes[0].Labels) != 2 || !slices.Equal(ecmpRoutes[0].Labels[0], []uint32{17009}) || len(ecmpRoutes[0].Labels[1]) != 0 {
			t.Fatalf("ECMP Labels = %v, want [[17009] nil]", ecmpRoutes[0].Labels)
		}

		// IPv6 Explicit NULL attaches [2] on primary RouteEntry.Labels and swaps to [2] with zero OpPush.
		busV6 := &srCaptureBus{}
		instV6 := newTestInstallerV6(busV6)
		fec6 := netip.MustParsePrefix("2001:db8::9/128")
		nh6 := netip.MustParseAddr("fe80::2")
		sidsV6 := map[netip.Prefix]srRemotePrefixSID{
			fec6: {Originator: orig, SID: sr.PrefixSID{Flags: sr.SIDFlags{NP: true, E: true}, Index: 9}},
		}
		v6Routes := []ospfspf.RouteEntry{{
			Prefix: fec6, Origin: orig, Type: ospfspf.RouteIntraArea,
			NextHops: []ospfspf.NextHop{{Addr: nh6, Router: orig}},
		}}
		instV6.attachPrimaryLabels(v6Routes, nil, sidsV6, caps, algos)
		if len(v6Routes[0].Labels) != 1 || !slices.Equal(v6Routes[0].Labels[0], []uint32{sr.ExplicitNullV6}) {
			t.Fatalf("IPv6 Explicit NULL primary Labels = %v, want [2]", v6Routes[0].Labels)
		}
		instV6.installRoutes([]srRoute{{Prefix: fec6, Origin: orig, NextHops: []srNextHop{{Addr: nh6, Router: orig}}}}, sidsV6, caps, algos, mySRGB)
		for _, e := range busV6.entries {
			if e.Op == mplsfibevents.OpPush {
				t.Fatalf("OSPFv3 srInstaller must emit zero OpPush, got %+v", e)
			}
		}

		// Adj-SID pop continues to use mpls-fib.
		inst.fib.installAdjSID(40001, nhTransit)
		var sawAdjPop bool
		for _, e := range bus.entries {
			if e.Op == mplsfibevents.OpPop && e.InLabel == 40001 && e.NextHop == nhTransit {
				sawAdjPop = true
			}
		}
		if !sawAdjPop {
			t.Fatalf("Adj-SID pop 40001 missing from mpls-fib: %+v", bus.entries)
		}
	})

	t.Run("engine-in-process-and-label-update", func(t *testing.T) {
		srTestReset(t)
		self := types.RouterID{10, 0, 0, 1}
		peer := types.RouterID{10, 0, 0, 2}
		stubPfx := netip.MustParsePrefix("203.0.113.0/24")
		srWire.set(self, sr.SRConfig{Enabled: true, SRGB: []sr.LabelRange{{Base: 18000, Size: 100}}})

		loc := locrib.NewRIB()
		e := newEngine(nil)
		if e.srReplayUnsub != nil {
			e.srReplayUnsub()
			e.srReplayUnsub = nil
		}
		e.spf.Stop()
		e.cfg.RouterID = self
		e.initSPFWithLocRIB(loc)
		bus := &srCaptureBus{}
		e.srInstaller = newTestInstaller(bus)
		t.Cleanup(e.shutdown)

		e.spf.SetTimers(time.Hour, time.Hour, time.Hour)
		e.spf.SetRoot(self)
		e.spf.SetAreas([]types.AreaID{types.BackboneArea})

		toPeer := packet.RouterLink{Type: packet.RouterLinkTypeP2P, LinkID: types.LinkStateID(peer), LinkData: [4]byte{10, 0, 0, 1}, Metric: 10}
		toSelf := packet.RouterLink{Type: packet.RouterLinkTypeP2P, LinkID: types.LinkStateID(self), LinkData: [4]byte{10, 0, 0, 2}, Metric: 10}
		stub := packet.RouterLink{Type: packet.RouterLinkTypeStub, LinkID: types.LinkStateID{203, 0, 113, 0}, LinkData: [4]byte{255, 255, 255, 0}, Metric: 5}
		if !e.lsdb.Install(types.BackboneArea, bgplsReachabilityRouter(self, toPeer)) {
			t.Fatal("install self Router-LSA")
		}
		if !e.lsdb.Install(types.BackboneArea, bgplsReachabilityRouter(peer, toSelf, stub)) {
			t.Fatal("install peer Router-LSA")
		}
		ri := packet.EncodeRITLVs([]packet.RITLV{
			{Type: sr.V4TypeSRAlgorithm, Value: []byte{0}},
			{Type: sr.V4TypeSRGB, Value: sr.EncodeRangeValue(sr.LabelRange{Base: 16000, Size: 100})},
		})
		rfc8665SPFOriginate(t, e, peer, packet.RIOpaqueType, 0, ri)

		seq := types.InitialSequenceNumber
		originateSID := func(flags sr.SIDFlags, index uint32) {
			t.Helper()
			sidVal := sr.EncodePrefixSIDValue(sr.PrefixSID{Flags: flags, Index: index})
			body := packet.EncodeExtPrefixLSA(packet.ExtPrefixLSA{Prefixes: []packet.ExtPrefixTLV{{
				RouteType:     packet.ExtRouteTypeIntraArea,
				PrefixLength:  24,
				AF:            packet.ExtPrefixAFIPv4Unicast,
				AddressPrefix: [4]byte{203, 0, 113, 0},
				SubTLVs:       []packet.ExtSubTLV{{Type: sr.V4TypePrefixSID, Value: sidVal}},
			}}})
			lsa := packet.LSA{
				Header: packet.LSAHeader{
					Options:           types.OptionO,
					Type:              types.LSTypeOpaqueArea,
					LinkStateID:       packet.OpaqueLinkStateID(packet.ExtPrefixOpaqueType, 1),
					AdvertisingRouter: peer,
					Sequence:          seq,
				},
				Opaque: &packet.OpaqueLSA{Type: types.LSTypeOpaqueArea, Data: body},
			}
			seq = seq.Next()
			if !e.lsdb.Install(types.BackboneArea, lsa) {
				t.Fatal("install Extended Prefix LSA")
			}
		}

		// 1. ActionKeep (NP=1): locrib.Path.Labels == [16009], transit OpSwap 18009->16009, zero OpPush.
		originateSID(sr.SIDFlags{NP: true}, 9)
		e.spf.Run()
		best, ok := loc.Best(family.IPv4Unicast, stubPfx)
		if !ok || !slices.Equal(best.Labels, []uint32{16009}) {
			t.Fatalf("ActionKeep locrib.Best = %+v (ok=%v), want Labels [16009]", best, ok)
		}
		for _, entry := range bus.entries {
			if entry.Op == mplsfibevents.OpPush {
				t.Fatalf("engine SPF must emit zero OpPush, got %+v", entry)
			}
		}

		// 2. ActionExplicitNull (NP=1, E=1) with unchanged topology -> DiffRoutes updates locrib.Path.Labels to [0].
		originateSID(sr.SIDFlags{NP: true, E: true}, 9)
		delta := e.spf.Run()
		if len(delta.Changed) != 1 {
			t.Fatalf("Explicit NULL label change delta Changed = %d, want 1", len(delta.Changed))
		}
		best, ok = loc.Best(family.IPv4Unicast, stubPfx)
		if !ok || !slices.Equal(best.Labels, []uint32{sr.ExplicitNullV4}) {
			t.Fatalf("ActionExplicitNull locrib.Best = %+v (ok=%v), want Labels [0]", best, ok)
		}

		// 3. ActionPHP (NP=0) -> locrib.Path.Labels cleared to nil (RFC 3032 Section 2.1), transit OpPop 18009.
		beforePHP := len(bus.entries)
		originateSID(sr.SIDFlags{}, 9)
		delta = e.spf.Run()
		if len(delta.Changed) != 1 {
			t.Fatalf("PHP label change delta Changed = %d, want 1", len(delta.Changed))
		}
		best, ok = loc.Best(family.IPv4Unicast, stubPfx)
		if !ok || len(best.Labels) != 0 {
			t.Fatalf("ActionPHP locrib.Best = %+v (ok=%v), want nil Labels", best, ok)
		}
		var sawPop bool
		for _, entry := range bus.entries[beforePHP:] {
			if entry.Op == mplsfibevents.OpPush {
				t.Fatalf("PHP SPF must emit zero OpPush, got %+v", entry)
			}
			if entry.Op == mplsfibevents.OpPop && entry.InLabel == 18009 {
				sawPop = true
			}
		}
		if !sawPop {
			t.Fatalf("PHP SPF must program transit OpPop 18009, got %+v", bus.entries[beforePHP:])
		}
	})

	t.Run("forked-routeinstall-sink-carries-labels", func(t *testing.T) {
		srTestReset(t)
		prevTarget := routeInstallPtr.Load()
		t.Cleanup(func() { routeInstallPtr.Store(prevTarget) })

		clientSide, engineSide := net.Pipe()
		client := sdk.NewWithConn(Namespace, clientSide)
		engineMux := rpc.NewMuxConn(rpc.NewConn(engineSide, engineSide))

		runCtx, cancelRun := context.WithCancel(context.Background())
		gotRoutes := make(chan []rpc.RouteInstallEntry, 1)
		serverDone := make(chan struct{})
		go func() {
			defer close(serverDone)
			for req := range engineMux.Requests() {
				if req.Method == rpc.MethodRouteInstall {
					var in rpc.RouteInstallInput
					if err := json.Unmarshal(req.Params, &in); err == nil {
						gotRoutes <- in.Routes
					}
					_ = engineMux.SendResult(runCtx, req.ID, rpc.RouteInstallOutput{Installed: uint32(len(in.Routes))})
					continue
				}
				_ = engineMux.SendOK(runCtx, req.ID)
			}
		}()
		setRouteInstallClient(runCtx, client)

		self := types.RouterID{10, 0, 0, 1}
		peer := types.RouterID{10, 0, 0, 2}
		srWire.set(self, sr.SRConfig{Enabled: true, SRGB: []sr.LabelRange{{Base: 18000, Size: 100}}})

		e := newEngine(nil)
		if e.srReplayUnsub != nil {
			e.srReplayUnsub()
			e.srReplayUnsub = nil
		}
		e.spf.Stop()
		e.cfg.RouterID = self
		e.initSPFWithLocRIB(nil)
		bus := &srCaptureBus{}
		e.srInstaller = newTestInstaller(bus)

		t.Cleanup(func() {
			cancelRun()
			e.shutdown()
			_ = client.Close()
			_ = engineMux.Close()
			<-serverDone
		})

		e.neighbors.ConfigureInterface(ospfneighbor.InterfaceConfig{
			Name: bfdTestIface, AreaID: types.BackboneArea, RouterID: self,
			NetworkType: types.NetworkPointToPoint, Options: types.OptionE, DeadInterval: 40, InterfaceMTU: 1500,
		})
		driveNeighborFull(t, e, peer, netip.MustParseAddr("10.0.0.2"))
		e.spf.SetTimers(time.Hour, time.Hour, time.Hour)
		e.spf.SetRoot(self)
		e.spf.SetAreas([]types.AreaID{types.BackboneArea})

		toPeer := packet.RouterLink{Type: packet.RouterLinkTypeP2P, LinkID: types.LinkStateID(peer), LinkData: [4]byte{10, 0, 0, 1}, Metric: 10}
		toSelf := packet.RouterLink{Type: packet.RouterLinkTypeP2P, LinkID: types.LinkStateID(self), LinkData: [4]byte{10, 0, 0, 2}, Metric: 10}
		stub := packet.RouterLink{Type: packet.RouterLinkTypeStub, LinkID: types.LinkStateID{203, 0, 113, 0}, LinkData: [4]byte{255, 255, 255, 0}, Metric: 5}
		if !e.lsdb.Install(types.BackboneArea, bgplsReachabilityRouter(self, toPeer)) {
			t.Fatal("install self Router-LSA")
		}
		if !e.lsdb.Install(types.BackboneArea, bgplsReachabilityRouter(peer, toSelf, stub)) {
			t.Fatal("install peer Router-LSA")
		}
		ri := packet.EncodeRITLVs([]packet.RITLV{
			{Type: sr.V4TypeSRAlgorithm, Value: []byte{0}},
			{Type: sr.V4TypeSRGB, Value: sr.EncodeRangeValue(sr.LabelRange{Base: 16000, Size: 100})},
		})
		rfc8665SPFOriginate(t, e, peer, packet.RIOpaqueType, 0, ri)
		sidVal := sr.EncodePrefixSIDValue(sr.PrefixSID{Flags: sr.SIDFlags{NP: true}, Index: 9})
		body := packet.EncodeExtPrefixLSA(packet.ExtPrefixLSA{Prefixes: []packet.ExtPrefixTLV{{
			RouteType: packet.ExtRouteTypeIntraArea, PrefixLength: 24, AF: packet.ExtPrefixAFIPv4Unicast,
			AddressPrefix: [4]byte{203, 0, 113, 0},
			SubTLVs:       []packet.ExtSubTLV{{Type: sr.V4TypePrefixSID, Value: sidVal}},
		}}})
		rfc8665SPFOriginate(t, e, peer, packet.ExtPrefixOpaqueType, 1, body)

		e.spf.Run()
		select {
		case routes := <-gotRoutes:
			if len(routes) != 1 || routes[0].Prefix != "203.0.113.0/24" || !slices.Equal(routes[0].Labels, []uint32{16009}) {
				t.Fatalf("forked route-install routes = %+v, want 203.0.113.0/24 with Labels [16009]", routes)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("timed out waiting for forked route-install RPC")
		}
	})
}
