// Design: docs/architecture/traffic/tc-original-qdisc-restore.md -- unit-bound subscriber traffic control tests

//go:build linux

package trafficnetlink

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/vishvananda/netlink"

	"github.com/ze-software/ze/internal/component/traffic"
)

func testPPPLink(name string, index int) netlink.Link {
	l := &netlink.GenericLink{LinkType: "ppp"}
	l.Name = name
	l.Index = index
	return l
}

func newUnitTestOps(t *testing.T) (*backend, *restoreOps) {
	t.Helper()
	registerSnapshotStore(t)
	ops := &restoreOps{
		fakeTCOps: newFakeTCOps(),
		defaults:  map[string]netlink.Qdisc{},
		ingress:   map[int]netlink.Filter{},
	}
	b := newBackendWithOps(ops, nil, "boot-unit", nil)
	return b, ops
}

func pppQoS(rate uint64) traffic.InterfaceQoS {
	return traffic.InterfaceQoS{
		Interface: "ppp0",
		Qdisc:     traffic.Qdisc{Type: traffic.QdiscTBF, RateBps: rate},
		Ingress:   traffic.NewPolicer(rate / 2),
	}
}

// VALIDATES: ApplyToUnit follows a renamed PPP unit by original IfIndex and
// never touches a replacement device that reused the old pppN name.
func TestUnitTargetApplyFollowsRenamedOriginalAndIgnoresReplacementName(t *testing.T) {
	b, ops := newUnitTestOps(t)
	ops.links["ppp0"] = testPPPLink("ppp0", 42)
	ops.qdiscs["ppp0"] = []netlink.Qdisc{&netlink.Fq{QdiscAttrs: installedAttrs(42), Pacing: 1, Quantum: 1514}}

	target := traffic.UnitTarget{IfIndex: 42, Name: "ppp0"}
	if err := b.ApplyToUnit(context.Background(), target, pppQoS(10_000_000)); err != nil {
		t.Fatalf("initial ApplyToUnit: %v", err)
	}

	// Rename original unit 42 -> "ppp-orig", and reuse "ppp0" for index 43.
	ops.links["ppp-orig"] = testPPPLink("ppp-orig", 42)
	ops.qdiscs["ppp-orig"] = slices.Clone(ops.qdiscs["ppp0"])
	ops.filters["ppp-orig"] = slices.Clone(ops.filters["ppp0"])
	ops.links["ppp0"] = testPPPLink("ppp0", 43)
	ops.qdiscs["ppp0"] = []netlink.Qdisc{&netlink.Fq{QdiscAttrs: installedAttrs(43), Pacing: 1, Quantum: 9999}}
	ops.filters["ppp0"] = nil

	if err := b.ApplyToUnit(context.Background(), target, pppQoS(25_000_000)); err != nil {
		t.Fatalf("renamed ApplyToUnit: %v", err)
	}

	origRoot, err := rootQdisc(ops.qdiscs["ppp-orig"])
	if err != nil {
		t.Fatalf("orig root: %v", err)
	}
	if tbf, ok := origRoot.(*netlink.Tbf); !ok || tbf.Rate != 25_000_000/8 {
		t.Fatalf("ppp-orig root = %#v, want TBF at 25Mbps", origRoot)
	}
	ops.mustRoot(t, "ppp0", "fq", 9999)
	if len(ops.filters["ppp0"]) != 0 {
		t.Fatalf("replacement ppp0 received filters: %+v", ops.filters["ppp0"])
	}
}

// VALIDATES: ApplyToUnit returns MissingInterfaceError when the original unit's
// IfIndex is gone, even if a replacement PPP unit already took the same name.
func TestUnitTargetApplyRefusesDeletedOriginalWhenNameReused(t *testing.T) {
	b, ops := newUnitTestOps(t)
	ops.links["ppp0"] = testPPPLink("ppp0", 43)
	ops.qdiscs["ppp0"] = []netlink.Qdisc{&netlink.Fq{QdiscAttrs: installedAttrs(43), Pacing: 1, Quantum: 9999}}

	err := b.ApplyToUnit(context.Background(), traffic.UnitTarget{IfIndex: 42, Name: "ppp0"}, pppQoS(10_000_000))
	if _, ok := errors.AsType[*traffic.MissingInterfaceError](err); !ok {
		t.Fatalf("ApplyToUnit = %v, want *traffic.MissingInterfaceError", err)
	}
	ops.mustRoot(t, "ppp0", "fq", 9999)
}

// VALIDATES: ApplyToUnit refuses a non-PPP link even if its index matches.
func TestUnitTargetApplyRefusesNonPPPLinkAtIndex(t *testing.T) {
	b, ops := newUnitTestOps(t)
	ops.links["eth9"] = testLink("eth9", 42)
	ops.qdiscs["eth9"] = []netlink.Qdisc{&netlink.Fq{QdiscAttrs: installedAttrs(42), Pacing: 1, Quantum: 1514}}

	err := b.ApplyToUnit(context.Background(), traffic.UnitTarget{IfIndex: 42, Name: "ppp0"}, pppQoS(10_000_000))
	if err == nil {
		t.Fatal("ApplyToUnit accepted a non-ppp link")
	}
	ops.mustRoot(t, "eth9", "fq", 1514)
}

// VALIDATES: RestoreOriginalUnit restores the renamed original unit's pre-Ze
// qdisc and policer while leaving a shaped replacement sharing pppN untouched.
func TestUnitTargetRestoreFollowsRenameAndLeavesReplacementUntouched(t *testing.T) {
	b, ops := newUnitTestOps(t)
	ops.links["ppp0"] = testPPPLink("ppp0", 42)
	ops.qdiscs["ppp0"] = []netlink.Qdisc{&netlink.Fq{QdiscAttrs: installedAttrs(42), Pacing: 1, Quantum: 1514}}

	tgtA := traffic.UnitTarget{IfIndex: 42, Name: "ppp0"}
	if err := b.ApplyToUnit(context.Background(), tgtA, pppQoS(10_000_000)); err != nil {
		t.Fatalf("ApplyToUnit A: %v", err)
	}

	// Rename unit 42 -> ppp-orig, then create unit 43 with name ppp0 and shape it.
	ops.links["ppp-orig"] = testPPPLink("ppp-orig", 42)
	ops.qdiscs["ppp-orig"] = slices.Clone(ops.qdiscs["ppp0"])
	ops.filters["ppp-orig"] = slices.Clone(ops.filters["ppp0"])
	ops.links["ppp0"] = testPPPLink("ppp0", 43)
	ops.qdiscs["ppp0"] = []netlink.Qdisc{&netlink.Fq{QdiscAttrs: installedAttrs(43), Pacing: 1, Quantum: 2048}}
	ops.filters["ppp0"] = nil

	tgtB := traffic.UnitTarget{IfIndex: 43, Name: "ppp0"}
	if err := b.ApplyToUnit(context.Background(), tgtB, pppQoS(20_000_000)); err != nil {
		t.Fatalf("ApplyToUnit B: %v", err)
	}

	if err := b.RestoreOriginalUnit(context.Background(), tgtA); err != nil {
		t.Fatalf("RestoreOriginalUnit A: %v", err)
	}

	ops.mustRoot(t, "ppp-orig", "fq", 1514)
	if ops.ingress[42] != nil {
		t.Fatalf("ppp-orig kept ingress policer after restore: %+v", ops.ingress[42])
	}
	if !hasFilterForIndex(ops.deletedFilters, 42) {
		t.Fatalf("RestoreOriginalUnit did not delete policer on original unit 42: deleted=%+v", ops.deletedFilters)
	}
	rootB, err := rootQdisc(ops.qdiscs["ppp0"])
	if err != nil {
		t.Fatalf("ppp0 root: %v", err)
	}
	if tbf, ok := rootB.(*netlink.Tbf); !ok || tbf.Rate != 20_000_000/8 {
		t.Fatalf("replacement ppp0 root = %#v, want TBF at 20Mbps", rootB)
	}
	if ops.ingress[43] == nil {
		t.Fatalf("replacement ppp0 unit 43 lost ingress policer: ingress=%+v", ops.ingress)
	}
	if hasFilterForIndex(ops.deletedFilters, 43) {
		t.Fatalf("RestoreOriginalUnit deleted policer on replacement unit 43: deleted=%+v", ops.deletedFilters)
	}
}

// VALIDATES: RestoreOriginalUnit returns nil and forgets the gone unit when
// the original PPP unit was already deleted and pppN was reused and shaped.
func TestUnitTargetRestoreDeletedOriginalLeavesReusedNameShaped(t *testing.T) {
	b, ops := newUnitTestOps(t)
	ops.links["ppp0"] = testPPPLink("ppp0", 42)
	ops.qdiscs["ppp0"] = []netlink.Qdisc{&netlink.Fq{QdiscAttrs: installedAttrs(42), Pacing: 1, Quantum: 1514}}

	tgtA := traffic.UnitTarget{IfIndex: 42, Name: "ppp0"}
	if err := b.ApplyToUnit(context.Background(), tgtA, pppQoS(10_000_000)); err != nil {
		t.Fatalf("ApplyToUnit A: %v", err)
	}

	// Delete unit 42, reuse "ppp0" with unit 43, and shape unit 43.
	ops.links["ppp0"] = testPPPLink("ppp0", 43)
	ops.qdiscs["ppp0"] = []netlink.Qdisc{&netlink.Fq{QdiscAttrs: installedAttrs(43), Pacing: 1, Quantum: 2048}}
	ops.filters["ppp0"] = nil

	tgtB := traffic.UnitTarget{IfIndex: 43, Name: "ppp0"}
	if err := b.ApplyToUnit(context.Background(), tgtB, pppQoS(30_000_000)); err != nil {
		t.Fatalf("ApplyToUnit B: %v", err)
	}

	if err := b.RestoreOriginalUnit(context.Background(), tgtA); err != nil {
		t.Fatalf("RestoreOriginalUnit A: %v", err)
	}

	rootB, err := rootQdisc(ops.qdiscs["ppp0"])
	if err != nil {
		t.Fatalf("ppp0 root: %v", err)
	}
	if tbf, ok := rootB.(*netlink.Tbf); !ok || tbf.Rate != 30_000_000/8 {
		t.Fatalf("replacement ppp0 root = %#v, want TBF at 30Mbps", rootB)
	}
	if ops.ingress[43] == nil {
		t.Fatalf("replacement ppp0 unit 43 lost ingress policer: ingress=%+v", ops.ingress)
	}
	if hasFilterForIndex(ops.deletedFilters, 43) {
		t.Fatalf("RestoreOriginalUnit deleted policer on replacement unit 43: deleted=%+v", ops.deletedFilters)
	}
}

func hasFilterForIndex(filters []netlink.Filter, ifIndex int) bool {
	for _, f := range filters {
		if f.Attrs().LinkIndex == ifIndex {
			return true
		}
	}
	return false
}
