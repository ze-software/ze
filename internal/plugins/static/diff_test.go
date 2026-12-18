package static

import (
	"net/netip"
	"testing"
)

func pfx(s string) netip.Prefix { return netip.MustParsePrefix(s) }
func addr(s string) netip.Addr  { return netip.MustParseAddr(s) }

func TestRoutesEqualIdentical(t *testing.T) {
	a := staticRoute{
		Prefix: pfx("10.0.0.0/8"), Action: actionForward, Metric: 10, Tag: 1,
		NextHops: []nextHop{{Address: addr("1.1.1.1"), Weight: 1}},
	}
	if !routesEqual(a, a) {
		t.Error("identical routes should be equal")
	}
}

func TestRoutesEqualNextHopChange(t *testing.T) {
	a := staticRoute{Prefix: pfx("10.0.0.0/8"), Action: actionForward, NextHops: []nextHop{{Address: addr("1.1.1.1"), Weight: 1}}}
	b := staticRoute{Prefix: pfx("10.0.0.0/8"), Action: actionForward, NextHops: []nextHop{{Address: addr("2.2.2.2"), Weight: 1}}}
	if routesEqual(a, b) {
		t.Error("different next-hop should not be equal")
	}
}

func TestRoutesEqualWeightChange(t *testing.T) {
	a := staticRoute{Prefix: pfx("10.0.0.0/8"), Action: actionForward, NextHops: []nextHop{{Address: addr("1.1.1.1"), Weight: 1}}}
	b := staticRoute{Prefix: pfx("10.0.0.0/8"), Action: actionForward, NextHops: []nextHop{{Address: addr("1.1.1.1"), Weight: 5}}}
	if routesEqual(a, b) {
		t.Error("different weight should not be equal")
	}
}

func TestRoutesEqualNHAdded(t *testing.T) {
	a := staticRoute{Prefix: pfx("10.0.0.0/8"), Action: actionForward, NextHops: []nextHop{{Address: addr("1.1.1.1"), Weight: 1}}}
	b := staticRoute{Prefix: pfx("10.0.0.0/8"), Action: actionForward, NextHops: []nextHop{
		{Address: addr("1.1.1.1"), Weight: 1},
		{Address: addr("2.2.2.2"), Weight: 1},
	}}
	if routesEqual(a, b) {
		t.Error("added NH should not be equal")
	}
}

func TestRoutesEqualNHOrderIndependent(t *testing.T) {
	a := staticRoute{Prefix: pfx("10.0.0.0/8"), Action: actionForward, NextHops: []nextHop{
		{Address: addr("2.2.2.2"), Weight: 1},
		{Address: addr("1.1.1.1"), Weight: 3},
	}}
	b := staticRoute{Prefix: pfx("10.0.0.0/8"), Action: actionForward, NextHops: []nextHop{
		{Address: addr("1.1.1.1"), Weight: 3},
		{Address: addr("2.2.2.2"), Weight: 1},
	}}
	if !routesEqual(a, b) {
		t.Error("same NHs in different order should be equal")
	}
}

func TestRoutesEqualBlackholes(t *testing.T) {
	a := staticRoute{Prefix: pfx("192.168.0.0/16"), Action: actionBlackhole}
	b := staticRoute{Prefix: pfx("192.168.0.0/16"), Action: actionBlackhole}
	if !routesEqual(a, b) {
		t.Error("identical blackholes should be equal")
	}
}

func TestRoutesEqualActionDiffers(t *testing.T) {
	a := staticRoute{Prefix: pfx("10.0.0.0/8"), Action: actionBlackhole}
	b := staticRoute{Prefix: pfx("10.0.0.0/8"), Action: actionReject}
	if routesEqual(a, b) {
		t.Error("different actions should not be equal")
	}
}

func TestRoutesEqualWithTable(t *testing.T) {
	a := staticRoute{Prefix: pfx("10.0.0.0/8"), Table: 0, Action: actionForward, NextHops: []nextHop{{Address: addr("1.1.1.1"), Weight: 1}}}
	b := staticRoute{Prefix: pfx("10.0.0.0/8"), Table: 100, Action: actionForward, NextHops: []nextHop{{Address: addr("1.1.1.1"), Weight: 1}}}
	if routesEqual(a, b) {
		t.Error("routes differing only by Table should not be equal")
	}
}

func TestSortedNextHopsInterfaceTiebreak(t *testing.T) {
	nhs := []nextHop{
		{Interface: "pppoe1", Weight: 1},
		{Interface: "pppoe0", Weight: 1},
	}
	sorted := sortedNextHops(nhs)
	if sorted[0].Interface != "pppoe0" {
		t.Errorf("sorted[0].Interface = %q, want pppoe0", sorted[0].Interface)
	}
	if sorted[1].Interface != "pppoe1" {
		t.Errorf("sorted[1].Interface = %q, want pppoe1", sorted[1].Interface)
	}
}

// VALIDATES: routesEqual compares LocalInterface for actionLocal routes so
// editing `local { interface ... }` triggers reconciliation on reload.
// PREVENTS: a reload changing a local route's interface being short-circuited
// as unchanged.
func TestRoutesEqualLocalInterfaceChange(t *testing.T) {
	a := staticRoute{Prefix: pfx("0.0.0.0/0"), Table: 100, Action: actionLocal, LocalInterface: "lo"}
	b := staticRoute{Prefix: pfx("0.0.0.0/0"), Table: 100, Action: actionLocal, LocalInterface: "lo"}
	if !routesEqual(a, b) {
		t.Error("identical local routes should be equal")
	}
	b.LocalInterface = "dum0"
	if routesEqual(a, b) {
		t.Error("local routes with different LocalInterface must not be equal")
	}
}
