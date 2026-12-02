// VALIDATES: spec-daemon-drain-before-stop AC-32 (a) and Q-8 -- during a stop
// drain (MaxMetricStub true), routerLinks raises every OSPFv2 type-3 stub link
// (broadcast, NBMA, P2P subnet stubs, loopback host stub, and PtMP 255.255.255.255
// host stub) to 0xffff, while MaxMetric alone (RFC 6987 Section 2) leaves stub
// link metrics at their configured values.
// PREVENTS: a stop drain leaving stub prefixes at low cost so traffic continues to
// choose the draining router, or max-metric router-lsa always violating RFC 6987
// Section 2 by raising stub costs outside a stop drain.
package lsdb

import (
	"testing"
	"time"

	"github.com/ze-software/ze/internal/plugins/ospf/packet"
	"github.com/ze-software/ze/internal/plugins/ospf/types"
)

func TestOSPFDrainStubLinksMaxMetric(t *testing.T) {
	self := rid("1.1.1.1")
	peer := rid("2.2.2.2")
	area0 := area("0.0.0.0")

	ifaces := []InterfaceInfo{
		{
			Name:        "lo0",
			AreaID:      area0,
			AreaType:    types.AreaTypeNormal,
			NetworkType: types.NetworkLoopback,
			State:       "loopback",
			Address:     ip4("198.51.100.1"),
			NetworkMask: ip4("255.255.255.255"),
			Cost:        1,
			RouterID:    self,
			Options:     types.OptionE,
		},
		{
			Name:        "eth0",
			AreaID:      area0,
			AreaType:    types.AreaTypeNormal,
			NetworkType: types.NetworkBroadcast,
			State:       InterfaceStateDR,
			Address:     ip4("10.0.1.1"),
			NetworkMask: ip4("255.255.255.0"),
			Cost:        10,
			RouterID:    self,
			DR:          self,
			Options:     types.OptionE,
			Neighbors:   []NeighborInfo{{RouterID: peer, Address: naddr4("10.0.1.2"), State: NeighborStateFull}},
		},
		{
			Name:        "nbma0",
			AreaID:      area0,
			AreaType:    types.AreaTypeNormal,
			NetworkType: types.NetworkNBMA,
			State:       InterfaceStateDR,
			Address:     ip4("10.0.2.1"),
			NetworkMask: ip4("255.255.255.0"),
			Cost:        15,
			RouterID:    self,
			DR:          self,
			Options:     types.OptionE,
			Neighbors:   []NeighborInfo{{RouterID: peer, Address: naddr4("10.0.2.2"), State: NeighborStateFull}},
		},
		{
			Name:        "ptp0",
			AreaID:      area0,
			AreaType:    types.AreaTypeNormal,
			NetworkType: types.NetworkPointToPoint,
			State:       "point-to-point",
			Address:     ip4("10.0.3.1"),
			NetworkMask: ip4("255.255.255.252"),
			Cost:        20,
			RouterID:    self,
			Options:     types.OptionE,
			Neighbors:   []NeighborInfo{{RouterID: peer, Address: naddr4("10.0.3.2"), State: NeighborStateFull}},
		},
		{
			Name:        "ptmp0",
			AreaID:      area0,
			AreaType:    types.AreaTypeNormal,
			NetworkType: types.NetworkPointToMultipoint,
			State:       "point-to-point",
			Address:     ip4("10.0.4.1"),
			NetworkMask: ip4("255.255.255.0"),
			Cost:        25,
			RouterID:    self,
			Options:     types.OptionE,
			Neighbors:   []NeighborInfo{{RouterID: peer, Address: naddr4("10.0.4.2"), State: NeighborStateFull}},
		},
	}

	originateAndDecode := func(maxMetric, maxMetricStub bool) packet.RouterLSA {
		clock := &fakeClock{now: time.Unix(100, 0)}
		db := newTestDB(clock)
		db.SetTopology(func() []InterfaceInfo { return ifaces })
		if n := db.OriginateFromTopology(self, maxMetric, maxMetricStub); n == 0 {
			t.Fatalf("OriginateFromTopology(maxMetric=%v, maxMetricStub=%v) returned 0", maxMetric, maxMetricStub)
		}
		key := types.LSAKey{Type: types.LSTypeRouter, LinkStateID: types.LinkStateID(self), AdvertisingRouter: self}
		lsa, ok := db.LookupLSA(area0, key)
		if !ok {
			t.Fatalf("Router-LSA not installed")
		}
		body, err := lsa.DecodeRouter()
		if err != nil {
			t.Fatalf("DecodeRouter: %v", err)
		}
		return body
	}

	// Expected stub links (LinkID -> configured non-drain metric).
	wantConfigured := map[types.LinkStateID]types.Metric{
		lsid("198.51.100.1"): 0,  // loopback host stub
		lsid("10.0.1.0"):     10, // broadcast subnet stub
		lsid("10.0.2.0"):     15, // NBMA subnet stub
		lsid("10.0.3.0"):     20, // P2P subnet stub
		lsid("10.0.4.1"):     0,  // PtMP 255.255.255.255 host stub
	}

	// RFC 6987 Section 2 control: MaxMetric alone raises non-stub links to 0xffff and
	// keeps every type-3 stub link at its configured cost.
	rf6987Body := originateAndDecode(true, false)
	seenStub := make(map[types.LinkStateID]types.Metric)
	for _, l := range rf6987Body.Links {
		if l.Type == packet.RouterLinkTypeStub {
			seenStub[l.LinkID] = l.Metric
			continue
		}
		if l.Metric != LSInfinity {
			t.Errorf("MaxMetric=true, MaxMetricStub=false: non-stub link %+v metric = %d, want %d", l, l.Metric, LSInfinity)
		}
	}
	if len(seenStub) != len(wantConfigured) {
		t.Fatalf("RFC 6987 control saw %d stub links (%+v), want %d", len(seenStub), seenStub, len(wantConfigured))
	}
	for id, want := range wantConfigured {
		if got := seenStub[id]; got != want {
			t.Errorf("MaxMetric=true, MaxMetricStub=false: stub %s metric = %d, want configured %d", id, got, want)
		}
	}

	// Stop drain (Q-8): MaxMetric + MaxMetricStub raises every non-stub AND every type-3
	// stub link (including loopback and PtMP 255.255.255.255 host stubs) to 0xffff.
	drainBody := originateAndDecode(true, true)
	seenDrainStub := make(map[types.LinkStateID]types.Metric)
	for _, l := range drainBody.Links {
		if l.Metric != LSInfinity {
			t.Errorf("MaxMetric=true, MaxMetricStub=true: link %+v metric = %d, want %d", l, l.Metric, LSInfinity)
		}
		if l.Type == packet.RouterLinkTypeStub {
			seenDrainStub[l.LinkID] = l.Metric
			if l.LinkID == lsid("10.0.4.1") && l.LinkData != ip4("255.255.255.255") {
				t.Errorf("PtMP host stub LinkData = %v, want 255.255.255.255", l.LinkData)
			}
		}
	}
	if len(seenDrainStub) != len(wantConfigured) {
		t.Fatalf("drain saw %d stub links (%+v), want %d", len(seenDrainStub), seenDrainStub, len(wantConfigured))
	}
	for id := range wantConfigured {
		if got := seenDrainStub[id]; got != LSInfinity {
			t.Errorf("drain stub %s metric = %d, want %d", id, got, LSInfinity)
		}
	}
}
