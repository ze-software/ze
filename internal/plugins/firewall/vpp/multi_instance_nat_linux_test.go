// Design: docs/architecture/firewall/fw-6-firewall-vpp.md -- Multi-instance VPP NAT44-ED write, reactive masquerade, rollback, and teardown tests

//go:build linux

package firewallvpp

import (
	"errors"
	"net/netip"
	"slices"
	"strings"
	"testing"

	"go.fd.io/govpp/core"

	"github.com/ze-software/ze/internal/component/firewall"
	vppcomp "github.com/ze-software/ze/internal/component/vpp"
	ifaceevents "github.com/ze-software/ze/internal/core/iface/events"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

func testMultiInstanceNATConfig(masqBlueAddr string) []firewall.Table {
	topo := &firewall.NetworkTopology{
		Instances: []firewall.NetworkInstanceTopology{
			{Name: "red", TableID: 1001, Members: []string{"wan-red"}},
			{Name: "blue", TableID: 1002, Members: []string{"wan-blue"}},
		},
	}
	redTerms := []firewall.Term{{
		Name:    "red-snat",
		Matches: []firewall.Match{firewall.MatchOutputInterface{Name: "wan-red"}},
		Actions: []firewall.Action{firewall.SNAT{
			Address:    netip.MustParseAddr("198.51.100.10"),
			AddressEnd: netip.MustParseAddr("198.51.100.11"),
		}},
	}}
	if masqBlueAddr == "" {
		return []firewall.Table{{
			Name:     "ze_nat",
			Family:   firewall.FamilyIP,
			Topology: topo,
			Chains: []firewall.Chain{
				vppNATChain("post", firewall.HookPostrouting, 100, redTerms...),
			},
		}}
	}
	blueMasq := firewall.Term{
		Name:    "blue-masq",
		Matches: []firewall.Match{firewall.MatchOutputInterface{Name: "wan-blue"}},
		Actions: []firewall.Action{firewall.Masquerade{}},
	}
	return []firewall.Table{{
		Name:     "ze_nat",
		Family:   firewall.FamilyIP,
		Topology: topo,
		Chains: []firewall.Chain{
			vppNATChain("post", firewall.HookPostrouting, 100, append(redTerms, blueMasq)...),
			vppNATChain("pre", firewall.HookPrerouting, -100,
				firewall.Term{
					Name: "red-dnat",
					Matches: []firewall.Match{
						firewall.MatchInputInterface{Name: "wan-red"},
						destination("198.51.100.10/32"),
						firewall.MatchProtocol{Protocol: "tcp"},
						destinationPort(443),
					},
					Actions: []firewall.Action{firewall.DNAT{Address: netip.MustParseAddr("10.0.0.2"), Port: 8443}},
				},
				firewall.Term{
					Name: "blue-dnat",
					Matches: []firewall.Match{
						firewall.MatchInputInterface{Name: "wan-blue"},
						destination(masqBlueAddr + "/32"),
						firewall.MatchProtocol{Protocol: "tcp"},
						destinationPort(443),
					},
					Actions: []firewall.Action{firewall.DNAT{Address: netip.MustParseAddr("10.0.0.2"), Port: 9443}},
				},
			),
		},
	}}
}

// VALIDATES: spec-vrf-vpp-advanced AC-5 -- programs per-VRF NAT44-ED tables
// and intra-VRF routes, ownership records (ze-nat/outside, ze-nat/pool),
// VRF-keyed pools and DNAT mappings, reactive per-VRF AddressRange masquerade
// on IPv4 add/change/remove events, exact rollback at every write step,
// foreign VRF table refusal, and clean departed VRF route/table removal.
// PREVENTS: leaking VRF pools into global ^uint32(0), leaving orphaned VRF
// tables on rollback or removal, or using untagged InterfaceAddr in non-default VRFs.
func TestVPPMultiInstanceNATWriteAndUndo(t *testing.T) {
	t.Run("writes VRF tables, routes, VrfID pools, reactive masquerade, and tears down cleanly", func(t *testing.T) {
		v := newNATVPP()
		v.addInterface(10, "pipe10.0", vppcomp.InterfaceTag("wan-red"), "198.51.100.1")
		v.addInterface(11, "pipe11.0", vppcomp.InterfaceTag("wan-blue"), "203.0.113.20")

		tables := testMultiInstanceNATConfig("203.0.113.20")
		b := newOpsBackend()
		if err := applyWithOpsLocked(b, v, tables); err != nil {
			t.Fatalf("multi-instance apply: %v", err)
		}

		// Ownership records must be written before VRF tables/pools/output features.
		firstPool := -1
		firstVRF := -1
		firstOutsideRec := -1
		for i, op := range v.natWrites {
			if strings.HasPrefix(op, "mapping:ze-nat/outside:") && firstOutsideRec == -1 {
				firstOutsideRec = i
			}
			if strings.HasPrefix(op, "vrfTable:") && firstVRF == -1 {
				firstVRF = i
			}
			if strings.HasPrefix(op, "pool:") && firstPool == -1 {
				firstPool = i
			}
		}
		if firstOutsideRec < 0 || firstVRF < 0 || firstPool < 0 || firstOutsideRec > firstVRF || firstVRF > firstPool {
			t.Fatalf("unexpected NAT write ordering: %v", v.natWrites)
		}

		// Non-default masquerade on VRF 1002 must use VrfID pool range rather than InterfaceAddr.
		snap := v.snapshot()
		if len(snap.ifaceAddrs) != 0 {
			t.Errorf("non-default masquerade must not use global InterfaceAddr, got %v", snap.ifaceAddrs)
		}
		if !slices.Equal(snap.vrfPools[1001], []netip.Addr{
			netip.MustParseAddr("198.51.100.10"),
			netip.MustParseAddr("198.51.100.11"),
		}) {
			t.Errorf("VRF 1001 pool = %v", snap.vrfPools[1001])
		}
		if !slices.Equal(snap.vrfPools[1002], []netip.Addr{netip.MustParseAddr("203.0.113.20")}) {
			t.Errorf("VRF 1002 reactive masquerade pool = %v", snap.vrfPools[1002])
		}
		if !slices.Equal(snap.vrfTables[1001], []uint32{1001}) || !slices.Equal(snap.vrfTables[1002], []uint32{1002}) {
			t.Errorf("vrfTables = %v, want 1001->[1001] and 1002->[1002]", snap.vrfTables)
		}

		// Idempotent second apply writes nothing.
		v.resetWriteLog()
		if err := applyWithOpsLocked(b, v, tables); err != nil {
			t.Fatalf("idempotent apply: %v", err)
		}
		if len(v.natWrites) != 0 {
			t.Errorf("unchanged apply wrote %v, want 0 writes", v.natWrites)
		}

		// Remove blue instance: only red remains and VRF 1002 route/table/pool/records are removed.
		redOnly := testMultiInstanceNATConfig("")
		if err := applyWithOpsLocked(b, v, redOnly); err != nil {
			t.Fatalf("shrink to red-only: %v", err)
		}
		afterShrink := v.snapshot()
		if _, has1002 := afterShrink.vrfTables[1002]; has1002 {
			t.Errorf("VRF 1002 table survived removal: %v", afterShrink.vrfTables)
		}
		if _, has1002Pool := afterShrink.vrfPools[1002]; has1002Pool {
			t.Errorf("VRF 1002 pool survived removal: %v", afterShrink.vrfPools)
		}
		if !slices.Equal(afterShrink.vrfTables[1001], []uint32{1001}) {
			t.Errorf("VRF 1001 lost during blue removal: %v", afterShrink.vrfTables)
		}

		// Full teardown removes VRF 1001 table/route/pool/mappings cleanly.
		if err := applyWithOpsLocked(b, v, nil); err != nil {
			t.Fatalf("full teardown: %v", err)
		}
		final := v.snapshot()
		if len(final.vrfTables) != 0 || len(final.vrfPools) != 0 || len(final.mappings) != 0 || len(final.outputIfaces) != 0 {
			t.Fatalf("teardown leaked state: %+v", final)
		}
	})

	t.Run("rolls back every write step cleanly", func(t *testing.T) {
		tables := testMultiInstanceNATConfig("203.0.113.20")
		probe := newNATVPP()
		probe.addInterface(10, "pipe10.0", vppcomp.InterfaceTag("wan-red"), "198.51.100.1")
		probe.addInterface(11, "pipe11.0", vppcomp.InterfaceTag("wan-blue"), "203.0.113.20")
		if err := applyWithOpsLocked(newOpsBackend(), probe, tables); err != nil {
			t.Fatalf("probe apply: %v", err)
		}
		total := len(probe.natWrites)
		for failAt := 1; failAt <= total; failAt++ {
			v := newNATVPP()
			v.addInterface(10, "pipe10.0", vppcomp.InterfaceTag("wan-red"), "198.51.100.1")
			v.addInterface(11, "pipe11.0", vppcomp.InterfaceTag("wan-blue"), "203.0.113.20")
			before := v.snapshot()
			v.failWriteAt = failAt
			v.failWriteErr = core.ErrReplyTimeout
			err := applyWithOpsLocked(newOpsBackend(), v, tables)
			if err == nil {
				t.Fatalf("failAt=%d: expected error", failAt)
			}
			if errors.Is(err, sdk.ErrRunningConfigLost) {
				t.Fatalf("failAt=%d: unexpected running config lost: %v", failAt, err)
			}
			assertSnapshotEqual(t, "rollback", before, v.snapshot())
		}
	})

	t.Run("reactive masquerade reacts to IPv4 add and remove events", func(t *testing.T) {
		v := newNATVPP()
		v.addInterface(10, "pipe10.0", vppcomp.InterfaceTag("wan-red"), "198.51.100.1")
		v.addInterface(11, "pipe11.0", vppcomp.InterfaceTag("wan-blue"))

		nb, bus := setupNATEventHarness(t, "test-fw-multi-ni-events", v, nil)
		tables := testMultiInstanceNATConfig("203.0.113.20")
		// Remove DNAT for blue first so blue starts with 0 IPv4 addrs cleanly.
		tables[0].Chains = tables[0].Chains[:1]
		if err := firewall.RegisterTables("firewall", tables); err != nil {
			t.Fatalf("RegisterTables: %v", err)
		}
		if err := firewall.ApplyAll(); err != nil {
			t.Fatalf("initial ApplyAll: %v", err)
		}
		if len(v.vrfPools[1002]) != 0 {
			t.Fatalf("expected empty VRF 1002 pool before address appears, got %v", v.vrfPools[1002])
		}

		// Simulate IPv4 address appearing on wan-blue and firing EventAddrAdded.
		v.addInterfaceAddr(11, "203.0.113.20")
		emitIfaceEvent(t, bus, ifaceevents.EventAddrAdded, "wan-blue")
		if err := waitReapplyOutcome(t, nb); err != nil {
			t.Fatalf("reapply after EventAddrAdded: %v", err)
		}
		if !v.vrfPools[1002][netip.MustParseAddr("203.0.113.20")] {
			t.Fatalf("VRF 1002 reactive pool missing 203.0.113.20 after EventAddrAdded: %+v", v.vrfPools)
		}

		// Simulate address removal and EventAddrRemoved.
		v.delInterfaceAddr(11, "203.0.113.20")
		emitIfaceEvent(t, bus, ifaceevents.EventAddrRemoved, "wan-blue")
		if err := waitReapplyOutcome(t, nb); err != nil {
			t.Fatalf("reapply after EventAddrRemoved: %v", err)
		}
		if len(v.vrfPools[1002]) != 0 {
			t.Fatalf("VRF 1002 reactive pool not cleaned after EventAddrRemoved: %+v", v.vrfPools)
		}
	})

	t.Run("refuses foreign VRF table", func(t *testing.T) {
		v := newNATVPP()
		v.cfg.enabled = true
		v.vrfTables[1099] = map[uint32]bool{1099: true}
		v.addInterface(10, "pipe10.0", vppcomp.InterfaceTag("wan-red"), "198.51.100.1")

		redOnly := testMultiInstanceNATConfig("")
		before := v.snapshot()
		err := applyWithOpsLocked(newOpsBackend(), v, redOnly)
		if err == nil || !strings.Contains(err.Error(), "foreign VRF table 1099") || !strings.Contains(err.Error(), "vppctl nat44 del vrf table 1099") {
			t.Fatalf("expected foreign VRF table refusal, got %v", err)
		}
		assertSnapshotEqual(t, "foreign VRF unchanged", before, v.snapshot())
	})
}
