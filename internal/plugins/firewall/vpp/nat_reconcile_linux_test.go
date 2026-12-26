// Design: docs/architecture/firewall/fw-6-firewall-vpp.md -- Phase 3 NAT44-ED read, write, undo, and removal unit tests
// Related: nat_fake_linux_test.go -- realistic VPP v26.06 NAT44-ED fake (natVPP)
// Related: nat_read_linux.go -- readNATState, ownership records, and foreign refusals
// Related: nat_linux.go -- writeNAT, undo, and removeDepartedNAT

//go:build linux

package firewallvpp

import (
	"errors"
	"net/netip"
	"slices"
	"strings"
	"testing"

	"go.fd.io/govpp/api"
	"go.fd.io/govpp/binapi/interface_types"
	"go.fd.io/govpp/binapi/nat44_ed"
	"go.fd.io/govpp/binapi/nat_types"
	"go.fd.io/govpp/core"

	"github.com/ze-software/ze/internal/component/firewall"
	vppcomp "github.com/ze-software/ze/internal/component/vpp"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

func testMasqTable(dnats ...firewall.Term) []firewall.Table {
	chains := []firewall.Chain{{
		Name:   "post",
		IsBase: true,
		Type:   firewall.ChainNAT,
		Hook:   firewall.HookPostrouting,
		Policy: firewall.PolicyAccept,
		Terms: []firewall.Term{{
			Name:    "masq",
			Matches: []firewall.Match{firewall.MatchOutputInterface{Name: "wan0"}},
			Actions: []firewall.Action{firewall.Masquerade{}},
		}},
	}}
	if len(dnats) > 0 {
		chains = append(chains, firewall.Chain{
			Name:   "pre",
			IsBase: true,
			Type:   firewall.ChainNAT,
			Hook:   firewall.HookPrerouting,
			Policy: firewall.PolicyAccept,
			Terms:  dnats,
		})
	}
	return []firewall.Table{{Name: "ze_nat", Family: firewall.FamilyIP, Chains: chains}}
}

func testSNATTable(oif, start, end string, dnats ...firewall.Term) []firewall.Table {
	snat := firewall.SNAT{Address: netip.MustParseAddr(start)}
	if end != "" && end != start {
		snat.AddressEnd = netip.MustParseAddr(end)
	}
	chains := []firewall.Chain{{
		Name:   "post",
		IsBase: true,
		Type:   firewall.ChainNAT,
		Hook:   firewall.HookPostrouting,
		Policy: firewall.PolicyAccept,
		Terms: []firewall.Term{{
			Name:    "snat",
			Matches: []firewall.Match{firewall.MatchOutputInterface{Name: oif}},
			Actions: []firewall.Action{snat},
		}},
	}}
	if len(dnats) > 0 {
		chains = append(chains, firewall.Chain{
			Name:   "pre",
			IsBase: true,
			Type:   firewall.ChainNAT,
			Hook:   firewall.HookPrerouting,
			Policy: firewall.PolicyAccept,
			Terms:  dnats,
		})
	}
	return []firewall.Table{{Name: "ze_nat", Family: firewall.FamilyIP, Chains: chains}}
}

func testWebDNATTerm(localIP string, localPort uint16) firewall.Term {
	return firewall.Term{
		Name: "web",
		Matches: []firewall.Match{
			firewall.MatchInputInterface{Name: "wan0"},
			firewall.MatchDestinationAddress{Prefixes: []netip.Prefix{netip.PrefixFrom(netip.MustParseAddr("203.0.113.10"), 32)}},
			firewall.MatchProtocol{Protocol: "tcp"},
			firewall.MatchDestinationPort{Ranges: []firewall.PortRange{{Lo: 443, Hi: 443}}},
		},
		Actions: []firewall.Action{firewall.DNAT{
			Address: netip.MustParseAddr(localIP),
			Port:    localPort,
		}},
	}
}

// VALIDATES: AC-5, AC-10(b), AC-10(c) -- a second apply with unchanged NAT
// (same backend or fresh backend over the same VPP) sends zero NAT writes, and
// outside interface resolution prefers Ze's ze:<name> interface tag.
// PREVENTS: rewriting pool addresses, interface bindings, or static mappings on
// unrelated commits or daemon restarts, which drops live NAT sessions.
func TestApplyNATUnchangedWritesNothing(t *testing.T) {
	dnat := testWebDNATTerm("10.0.0.5", 8443)

	for _, tc := range []struct {
		name   string
		tables []firewall.Table
		addrs  []string
	}{
		{"masquerade with address and dnat", testMasqTable(dnat), []string{"203.0.113.10"}},
		{"masquerade with no address yet", testMasqTable(), nil},
		{"snat range and dnat", testSNATTable("wan0", "203.0.113.10", "203.0.113.12", dnat), []string{"203.0.113.10"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			v := newNATVPP()
			// VPP native name is tap0, tagged ze:wan0 so we prove tag resolution.
			v.addInterface(5, "tap0", vppcomp.InterfaceTag("wan0"), tc.addrs...)
			v.addInterface(6, "tap1", vppcomp.InterfaceTag("lan0"), "10.0.0.1")

			b1 := newOpsBackend()
			if err := applyWithOpsLocked(b1, v, tc.tables); err != nil {
				t.Fatalf("first apply: %v", err)
			}
			afterFirst := v.snapshot()
			if !afterFirst.cfg.enabled || !afterFirst.cfg.forwarding {
				t.Fatalf("expected NAT44 enabled and forwarding on, got %+v", afterFirst.cfg)
			}

			// Second apply on the same backend MUST send zero NAT writes.
			v.resetWriteLog()
			if err := applyWithOpsLocked(b1, v, tc.tables); err != nil {
				t.Fatalf("second apply: %v", err)
			}
			if len(v.natWrites) != 0 {
				t.Errorf("second apply wrote %v, want zero NAT writes", v.natWrites)
			}

			// Fresh backend over the same VPP (Ze restart with NAT kept) MUST send zero NAT writes.
			b2 := newOpsBackend()
			v.resetWriteLog()
			if err := applyWithOpsLocked(b2, v, tc.tables); err != nil {
				t.Fatalf("restart apply: %v", err)
			}
			if len(v.natWrites) != 0 {
				t.Errorf("restart apply wrote %v, want zero NAT writes", v.natWrites)
			}
			assertSnapshotEqual(t, "after restart", afterFirst, v.snapshot())
		})
	}
}

// VALIDATES: AC-10(a), AC-11(a) -- applying no tables deletes every Ze NAT
// object while preserving foreign static mappings and keeping NAT44 enabled,
// and a new backend over the same VPP writes NAT cleanly again.
// PREVENTS: leaving Ze pool addresses, features, or records behind on shutdown
// flush, or deleting foreign static mappings.
func TestApplyNATFlush(t *testing.T) {
	v := newNATVPP()
	v.addInterface(5, "eth0", vppcomp.InterfaceTag("wan0"), "203.0.113.10")

	foreign := natStaticMapping{
		Flags:             nat_types.NAT_IS_OUT2IN_ONLY,
		Tag:               "other-controller/dns",
		Protocol:          17,
		LocalAddr:         addrToIP4(netip.MustParseAddr("10.0.0.53")),
		LocalPort:         53,
		ExternalAddr:      addrToIP4(netip.MustParseAddr("203.0.113.99")),
		ExternalPort:      53,
		ExternalSwIfIndex: noSwIfIndex,
	}
	v.mappings = append(v.mappings, foreign)

	dnat := testWebDNATTerm("10.0.0.5", 8443)
	tables := testSNATTable("wan0", "203.0.113.20", "203.0.113.22", dnat)

	b1 := newOpsBackend()
	if err := applyWithOpsLocked(b1, v, tables); err != nil {
		t.Fatalf("initial apply: %v", err)
	}

	// Orderly flush (empty tables).
	v.resetWriteLog()
	if err := applyWithOpsLocked(b1, v, nil); err != nil {
		t.Fatalf("flush apply: %v", err)
	}
	snap := v.snapshot()
	if !snap.cfg.enabled {
		t.Error("flush must keep NAT44 enabled (AC-8)")
	}
	if len(snap.pool) != 0 || len(snap.ifaceAddrs) != 0 || len(snap.outputIfaces) != 0 || len(snap.ifaceFeatures) != 0 {
		t.Errorf("flush left Ze NAT state behind: %+v", snap)
	}
	if len(snap.mappings) != 1 || snap.mappings[0].Tag != foreign.Tag {
		t.Errorf("flush mappings = %+v, want only foreign %q", snap.mappings, foreign.Tag)
	}

	// New backend starts up over the flushed VPP and reprograms NAT cleanly.
	b2 := newOpsBackend()
	if err := applyWithOpsLocked(b2, v, tables); err != nil {
		t.Fatalf("reprogram after flush: %v", err)
	}
	if len(v.pool) != 3 {
		t.Errorf("pool len = %d, want 3", len(v.pool))
	}
	if !v.outputIfaces[5] {
		t.Error("outside interface output feature not restored after restart")
	}
}

// VALIDATES: AC-6, AC-7, AC-8, AC-11(b), AC-11(c) -- shrinking/overlapping SNAT
// ranges only add/delete the diff without touching kept addresses, modified
// DNAT replaces its colliding mapping, and removing NAT leaves filter ACLs and
// foreign static mappings intact.
// PREVENTS: VALUE_EXIST on overlapping ranges, stale DNAT targets, or leaked
// NAT state when the last NAT chain is removed.
func TestApplyNATReconcile(t *testing.T) {
	v := newNATVPP()
	v.addInterface(5, "eth0", vppcomp.InterfaceTag("wan0"), "203.0.113.10")

	dnat1 := testWebDNATTerm("10.0.0.5", 8443)
	b := newOpsBackend()
	if err := applyWithOpsLocked(b, v, testSNATTable("wan0", "198.51.100.1", "198.51.100.5", dnat1)); err != nil {
		t.Fatalf("initial apply: %v", err)
	}

	// Shrink range 1..5 -> 2..4: only .1 and .5 are deleted, .2..4 untouched.
	v.resetWriteLog()
	if err := applyWithOpsLocked(b, v, testSNATTable("wan0", "198.51.100.2", "198.51.100.4", dnat1)); err != nil {
		t.Fatalf("shrink apply: %v", err)
	}
	wantShrinkWrites := []string{
		"mapping:ze-nat/pool:proto=255:eport=1:add=true",
		"pool:198.51.100.1-198.51.100.1:add=false",
		"pool:198.51.100.5-198.51.100.5:add=false",
		"mapping:ze-nat/pool:proto=255:eport=1:add=false",
	}
	if !slices.Equal(v.natWrites, wantShrinkWrites) {
		t.Errorf("shrink writes =\n  got:  %v\n  want: %v", v.natWrites, wantShrinkWrites)
	}

	// Overlapping move 2..4 -> 3..6 AND modify DNAT target (AC-6 + AC-7).
	dnat2 := testWebDNATTerm("10.0.0.9", 9443)
	v.resetWriteLog()
	if err := applyWithOpsLocked(b, v, testSNATTable("wan0", "198.51.100.3", "198.51.100.6", dnat2)); err != nil {
		t.Fatalf("overlap + dnat change: %v", err)
	}
	wantMoveWrites := []string{
		"mapping:ze-nat/pool:proto=255:eport=1:add=true",
		"mapping:ze/ze_nat/pre/web:proto=6:eport=443:add=false",
		"pool:198.51.100.5-198.51.100.6:add=true",
		"mapping:ze/ze_nat/pre/web:proto=6:eport=443:add=true",
		"pool:198.51.100.2-198.51.100.2:add=false",
		"mapping:ze-nat/pool:proto=255:eport=1:add=false",
	}
	if !slices.Equal(v.natWrites, wantMoveWrites) {
		t.Errorf("overlap+dnat writes =\n  got:  %v\n  want: %v", v.natWrites, wantMoveWrites)
	}

	// New backend after crash drops DNAT and shrinks SNAT to a single .255 address (AC-11(b)/(c) + boundary).
	b2 := newOpsBackend()
	if err := applyWithOpsLocked(b2, v, testSNATTable("wan0", "198.51.100.255", "198.51.100.255")); err != nil {
		t.Fatalf("crash-restart reduced NAT: %v", err)
	}
	snap := v.snapshot()
	wantPool := []netip.Addr{netip.MustParseAddr("198.51.100.255")}
	if !slices.Equal(snap.pool, wantPool) {
		t.Errorf("pool = %v, want %v", snap.pool, wantPool)
	}

	// Remove last NAT chain while keeping a filter table (AC-8).
	if err := applyWithOpsLocked(b2, v, oneChainTable()); err != nil {
		t.Fatalf("remove last NAT chain: %v", err)
	}
	snap = v.snapshot()
	if len(snap.pool) != 0 || len(snap.outputIfaces) != 0 || len(snap.mappings) != 0 {
		t.Errorf("after removing NAT, VPP still holds: %+v", snap)
	}
	if !snap.cfg.enabled {
		t.Error("removing last NAT chain must keep NAT44 enabled")
	}
}

// VALIDATES: AC-22 -- swapping between snat and masquerade follows VPP's exact
// ordering when the range holds the outside interface's address (delete before
// add), adds the new object first when it does not, and restores both pool and
// entry on a failure at every write.
// PREVENTS: VALUE_EXIST when binding an interface whose address is in the pool,
// or leaving an empty pool on a failed swap.
func TestApplyNATSwapSourceKind(t *testing.T) {
	const ifaceIP = "203.0.113.10"

	type swapCase struct {
		name       string
		from       []firewall.Table
		to         []firewall.Table
		wantWrites []string
		wantPool   []string
		wantBound  bool
	}
	cases := []swapCase{
		{
			name: "snat with iface addr to masquerade",
			from: testSNATTable("wan0", "203.0.113.10", "203.0.113.12"),
			to:   testMasqTable(),
			wantWrites: []string{
				"pool:203.0.113.10-203.0.113.10:add=false",
				"ifaceAddr:5:add=true",
				"pool:203.0.113.11-203.0.113.12:add=false",
				"mapping:ze-nat/pool:proto=255:eport=1:add=false",
			},
			wantPool:  []string{ifaceIP},
			wantBound: true,
		},
		{
			name: "masquerade to snat with iface addr",
			from: testMasqTable(),
			to:   testSNATTable("wan0", "203.0.113.10", "203.0.113.12"),
			wantWrites: []string{
				"mapping:ze-nat/pool:proto=255:eport=1:add=true",
				"ifaceAddr:5:add=false",
				"pool:203.0.113.10-203.0.113.12:add=true",
			},
			wantPool:  []string{"203.0.113.10", "203.0.113.11", "203.0.113.12"},
			wantBound: false,
		},
		{
			name: "snat only iface addr to masquerade",
			from: testSNATTable("wan0", ifaceIP, ifaceIP),
			to:   testMasqTable(),
			wantWrites: []string{
				"pool:203.0.113.10-203.0.113.10:add=false",
				"ifaceAddr:5:add=true",
				"mapping:ze-nat/pool:proto=255:eport=1:add=false",
			},
			wantPool:  []string{ifaceIP},
			wantBound: true,
		},
		{
			name: "masquerade to snat only iface addr",
			from: testMasqTable(),
			to:   testSNATTable("wan0", ifaceIP, ifaceIP),
			wantWrites: []string{
				"mapping:ze-nat/pool:proto=255:eport=1:add=true",
				"ifaceAddr:5:add=false",
				"pool:203.0.113.10-203.0.113.10:add=true",
			},
			wantPool:  []string{ifaceIP},
			wantBound: false,
		},
		{
			name: "snat disjoint from iface addr to masquerade",
			from: testSNATTable("wan0", "198.51.100.1", "198.51.100.2"),
			to:   testMasqTable(),
			wantWrites: []string{
				"ifaceAddr:5:add=true",
				"pool:198.51.100.1-198.51.100.2:add=false",
				"mapping:ze-nat/pool:proto=255:eport=1:add=false",
			},
			wantPool:  []string{ifaceIP},
			wantBound: true,
		},
		{
			name: "masquerade to snat disjoint from iface addr",
			from: testMasqTable(),
			to:   testSNATTable("wan0", "198.51.100.1", "198.51.100.2"),
			wantWrites: []string{
				"mapping:ze-nat/pool:proto=255:eport=1:add=true",
				"pool:198.51.100.1-198.51.100.2:add=true",
				"ifaceAddr:5:add=false",
			},
			wantPool:  []string{"198.51.100.1", "198.51.100.2"},
			wantBound: false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			v := newNATVPP()
			v.addInterface(5, "eth0", vppcomp.InterfaceTag("wan0"), ifaceIP)
			b := newOpsBackend()
			if err := applyWithOpsLocked(b, v, tc.from); err != nil {
				t.Fatalf("setup apply: %v", err)
			}
			before := v.snapshot()

			v.resetWriteLog()
			if err := applyWithOpsLocked(b, v, tc.to); err != nil {
				t.Fatalf("swap apply: %v", err)
			}
			if !slices.Equal(v.natWrites, tc.wantWrites) {
				t.Errorf("swap writes =\n  got:  %v\n  want: %v", v.natWrites, tc.wantWrites)
			}
			got := v.snapshot()
			var wantPool []netip.Addr
			for _, s := range tc.wantPool {
				wantPool = append(wantPool, netip.MustParseAddr(s))
			}
			if !slices.Equal(got.pool, wantPool) {
				t.Errorf("pool = %v, want %v", got.pool, wantPool)
			}
			if gotBound := len(got.ifaceAddrs) == 1 && got.ifaceAddrs[0] == 5; gotBound != tc.wantBound {
				t.Errorf("ifaceAddr bound = %v, want %v", gotBound, tc.wantBound)
			}

			// Inject failure at each write of the write phase (steps 1-6) and
			// confirm pool and interface-bound entry are restored to before.
			writePhaseCount := 0
			for _, w := range tc.wantWrites {
				if strings.HasPrefix(w, "pool:203.0.113.11") ||
					strings.HasPrefix(w, "pool:198.51.100.1-198.51.100.2:add=false") ||
					strings.HasPrefix(w, "mapping:ze-nat/pool:proto=255:eport=1:add=false") {
					continue
				}
				if tc.name == "masquerade to snat disjoint from iface addr" && w == "ifaceAddr:5:add=false" {
					continue
				}
				writePhaseCount++
			}
			for failAt := 1; failAt <= writePhaseCount; failAt++ {
				vf := newNATVPP()
				vf.addInterface(5, "eth0", vppcomp.InterfaceTag("wan0"), ifaceIP)
				bf := newOpsBackend()
				if err := applyWithOpsLocked(bf, vf, tc.from); err != nil {
					t.Fatalf("failAt=%d setup: %v", failAt, err)
				}
				vf.resetWriteLog()
				vf.failWriteAt = failAt
				err := applyWithOpsLocked(bf, vf, tc.to)
				if err == nil {
					t.Fatalf("failAt=%d: expected error", failAt)
				}
				if errors.Is(err, sdk.ErrRunningConfigLost) {
					t.Fatalf("failAt=%d: complete undo should not wrap ErrRunningConfigLost: %v", failAt, err)
				}
				assertSnapshotEqual(t, tc.name+" rollback", before, vf.snapshot())
			}
		})
	}
}

// VALIDATES: AC-23 -- leftover ze-nat/pool records from an interrupted
// replacement (A-B port 1 and A-C port 2, with A also on the outside interface)
// are resolved cleanly for A-D (allocating port 3), A-C (reusing port 2),
// masquerade, and no NAT.
// PREVENTS: port collision with leftover records or refusing Ze's own pool
// addresses as foreign after a crash mid-replacement.
func TestApplyNATLeftoverRecords(t *testing.T) {
	const (
		addrA = "203.0.113.10"
		addrB = "203.0.113.11"
		addrC = "203.0.113.12"
		addrD = "203.0.113.13"
	)

	seedLeftover := func(ifaceHasA bool) *natVPP {
		v := newNATVPP()
		if ifaceHasA {
			v.addInterface(5, "eth0", vppcomp.InterfaceTag("wan0"), addrA)
		} else {
			v.addInterface(5, "eth0", vppcomp.InterfaceTag("wan0"), "203.0.113.1")
		}
		v.cfg.enabled = true
		v.cfg.forwarding = true
		v.outputIfaces[5] = true
		v.pool[netip.MustParseAddr(addrA)] = true
		v.pool[netip.MustParseAddr(addrB)] = true
		v.pool[netip.MustParseAddr(addrC)] = true
		v.mappings = append(v.mappings,
			makeOutsideRecord(5),
			makePoolRecord(netip.MustParseAddr(addrA), netip.MustParseAddr(addrB), 1),
			makePoolRecord(netip.MustParseAddr(addrA), netip.MustParseAddr(addrC), 2),
		)
		return v
	}

	for _, ifaceHasA := range []bool{false, true} {
		label := "other-iface-addr"
		if ifaceHasA {
			label = "A-is-iface-addr"
		}
		t.Run(label+"/wanted A-D allocates port 3", func(t *testing.T) {
			v := seedLeftover(ifaceHasA)
			b := newOpsBackend()
			if err := applyWithOpsLocked(b, v, testSNATTable("wan0", addrA, addrD)); err != nil {
				t.Fatalf("apply A-D: %v", err)
			}
			snap := v.snapshot()
			wantPool := []netip.Addr{
				netip.MustParseAddr(addrA), netip.MustParseAddr(addrB),
				netip.MustParseAddr(addrC), netip.MustParseAddr(addrD),
			}
			if !slices.Equal(snap.pool, wantPool) {
				t.Errorf("pool = %v, want %v", snap.pool, wantPool)
			}
			var poolRecs, outRecs []natStaticMapping
			for _, m := range snap.mappings {
				switch m.Tag {
				case natPoolRecordTag:
					poolRecs = append(poolRecs, m)
				case natOutsideRecordTag:
					outRecs = append(outRecs, m)
				}
			}
			if len(outRecs) != 1 || len(poolRecs) != 1 || poolRecs[0].ExternalPort != 3 {
				t.Errorf("records: outside=%+v pool=%+v, want 1 outside and 1 pool at port 3", outRecs, poolRecs)
			}
		})

		t.Run(label+"/wanted A-C reuses port 2", func(t *testing.T) {
			v := seedLeftover(ifaceHasA)
			b := newOpsBackend()
			if err := applyWithOpsLocked(b, v, testSNATTable("wan0", addrA, addrC)); err != nil {
				t.Fatalf("apply A-C: %v", err)
			}
			for _, w := range v.natWrites {
				if strings.HasPrefix(w, "mapping:ze-nat/pool:") && strings.HasSuffix(w, ":add=true") {
					t.Errorf("must reuse existing A-C record, but wrote %s", w)
				}
			}
			var poolRecs []natStaticMapping
			for _, m := range v.mappings {
				if m.Tag == natPoolRecordTag {
					poolRecs = append(poolRecs, m)
				}
			}
			if len(poolRecs) != 1 || poolRecs[0].ExternalPort != 2 {
				t.Errorf("pool records = %+v, want only port 2", poolRecs)
			}
		})

		t.Run(label+"/wanted masquerade", func(t *testing.T) {
			v := seedLeftover(ifaceHasA)
			b := newOpsBackend()
			if err := applyWithOpsLocked(b, v, testMasqTable()); err != nil {
				t.Fatalf("apply masquerade: %v", err)
			}
			wantAddr := netip.MustParseAddr("203.0.113.1")
			if ifaceHasA {
				wantAddr = netip.MustParseAddr(addrA)
			}
			snap := v.snapshot()
			if !slices.Equal(snap.pool, []netip.Addr{wantAddr}) {
				t.Errorf("pool = %v, want [%s]", snap.pool, wantAddr)
			}
			if !slices.Equal(snap.ifaceAddrs, []interface_types.InterfaceIndex{5}) {
				t.Errorf("ifaceAddrs = %v, want [5]", snap.ifaceAddrs)
			}
			for _, m := range snap.mappings {
				if m.Tag == natPoolRecordTag {
					t.Errorf("leftover pool record not deleted: %+v", m)
				}
			}
		})

		t.Run(label+"/wanted no NAT", func(t *testing.T) {
			v := seedLeftover(ifaceHasA)
			b := newOpsBackend()
			if err := applyWithOpsLocked(b, v, nil); err != nil {
				t.Fatalf("apply nil: %v", err)
			}
			snap := v.snapshot()
			if len(snap.pool) != 0 || len(snap.outputIfaces) != 0 || len(snap.mappings) != 0 {
				t.Errorf("leftover NAT state not removed: %+v", snap)
			}
		})
	}
}

// VALIDATES: AC-9 -- injecting a failure at every NAT write (and inside a pool
// range) restores VPP to its exact prior state with a plain error; when undo
// fails too, the error joins both errors and wraps sdk.ErrRunningConfigLost,
// and the next apply repairs VPP cleanly.
// PREVENTS: half-programmed NAT state or silent undo errors.
func TestApplyNATFailureAtEachWrite(t *testing.T) {
	dnat := testWebDNATTerm("10.0.0.5", 8443)
	tables := testSNATTable("wan0", "198.51.100.1", "198.51.100.4", dnat)

	// Measure how many writes a fresh apply makes.
	probe := newNATVPP()
	probe.addInterface(5, "eth0", vppcomp.InterfaceTag("wan0"), "203.0.113.10")
	if err := applyWithOpsLocked(newOpsBackend(), probe, tables); err != nil {
		t.Fatalf("probe apply: %v", err)
	}
	totalWrites := len(probe.natWrites)
	if totalWrites < 6 {
		t.Fatalf("expected at least 6 NAT writes, got %d (%v)", totalWrites, probe.natWrites)
	}

	// Failure at every write from 1..totalWrites restores empty VPP identically.
	for failAt := 1; failAt <= totalWrites; failAt++ {
		v := newNATVPP()
		v.addInterface(5, "eth0", vppcomp.InterfaceTag("wan0"), "203.0.113.10")
		before := v.snapshot()
		v.failWriteAt = failAt

		err := applyWithOpsLocked(newOpsBackend(), v, tables)
		if err == nil {
			t.Fatalf("failAt=%d: expected error", failAt)
		}
		if errors.Is(err, sdk.ErrRunningConfigLost) {
			t.Fatalf("failAt=%d: complete undo must not report running config lost: %v", failAt, err)
		}
		assertSnapshotEqual(t, "fresh failAt", before, v.snapshot())
	}

	// Partial range add failure: 3rd address (.3) fails, leaving .1 and .2 in pool
	// before undo re-dumps pool and deletes exactly .1 and .2.
	t.Run("partial range add failure", func(t *testing.T) {
		v := newNATVPP()
		v.addInterface(5, "eth0", vppcomp.InterfaceTag("wan0"), "203.0.113.10")
		b := newOpsBackend()
		if err := applyWithOpsLocked(b, v, testSNATTable("wan0", "198.51.100.1", "198.51.100.1")); err != nil {
			t.Fatalf("initial apply: %v", err)
		}
		before := v.snapshot()

		v.resetWriteLog()
		v.failRangeAtAddr = netip.MustParseAddr("198.51.100.4")
		err := applyWithOpsLocked(b, v, testSNATTable("wan0", "198.51.100.1", "198.51.100.5"))
		if err == nil {
			t.Fatal("expected partial range failure")
		}
		if errors.Is(err, sdk.ErrRunningConfigLost) {
			t.Fatalf("partial range undo succeeded; must not wrap ErrRunningConfigLost: %v", err)
		}
		// .1 was pre-existing and MUST remain; .2 and .3 landed and were deleted by undo.
		assertSnapshotEqual(t, "partial range rollback", before, v.snapshot())
	})

	// Failed undo wraps sdk.ErrRunningConfigLost, joins both errors, and next apply repairs.
	t.Run("failed undo reports lost and next apply repairs", func(t *testing.T) {
		v := newNATVPP()
		v.addInterface(5, "eth0", vppcomp.InterfaceTag("wan0"), "203.0.113.10")
		v.failWriteAt = totalWrites - 1 // fail on output feature add (after pool range)
		v.failWriteErr = errors.New("write-boom")
		v.failAddrDumpOnUndo = true

		err := applyWithOpsLocked(newOpsBackend(), v, tables)
		if err == nil {
			t.Fatal("expected error")
		}
		if !errors.Is(err, sdk.ErrRunningConfigLost) {
			t.Fatalf("failed undo must wrap sdk.ErrRunningConfigLost, got: %v", err)
		}
		if !strings.Contains(err.Error(), "write-boom") || !strings.Contains(err.Error(), "rollback:") {
			t.Errorf("error must carry both write and rollback errors, got: %v", err)
		}

		// Clear faults and re-apply on a fresh backend: VPP is repaired cleanly.
		v.failWriteAt = 0
		v.failAddrDumpOnUndo = false
		if err := applyWithOpsLocked(newOpsBackend(), v, tables); err != nil {
			t.Fatalf("repair apply after failed undo: %v", err)
		}
		assertSnapshotEqual(t, "repaired after failed undo", probe.snapshot(), v.snapshot())
	})
}

// VALIDATES: AC-9 lost-answer path -- a write whose reply times out is undone
// whether it took effect in VPP or not, and an already-absent object does not
// fail the undo.
// PREVENTS: reporting running config lost when VPP never applied an unanswered
// write, or leaking an unanswered write that did take effect.
func TestApplyNATLostAnswer(t *testing.T) {
	dnat := testWebDNATTerm("10.0.0.5", 8443)
	configs := []struct {
		name   string
		tables []firewall.Table
	}{
		{"snat", testSNATTable("wan0", "198.51.100.1", "198.51.100.2", dnat)},
		{"masquerade", testMasqTable(dnat)},
	}

	for _, cfg := range configs {
		probe := newNATVPP()
		probe.addInterface(5, "eth0", vppcomp.InterfaceTag("wan0"), "203.0.113.10")
		if err := applyWithOpsLocked(newOpsBackend(), probe, cfg.tables); err != nil {
			t.Fatalf("%s probe apply: %v", cfg.name, err)
		}
		totalWrites := len(probe.natWrites)

		for _, noEffect := range []bool{false, true} {
			mode := cfg.name + "/took-effect"
			if noEffect {
				mode = cfg.name + "/no-effect"
			}
			for loseAt := 1; loseAt <= totalWrites; loseAt++ {
				t.Run(mode, func(t *testing.T) {
					v := newNATVPP()
					v.addInterface(5, "eth0", vppcomp.InterfaceTag("wan0"), "203.0.113.10")
					before := v.snapshot()
					v.loseReplyAt = loseAt
					v.loseReplyNoEffect = noEffect

					err := applyWithOpsLocked(newOpsBackend(), v, cfg.tables)
					if err == nil {
						t.Fatalf("loseAt=%d (%s): expected timeout error", loseAt, mode)
					}
					if !errors.Is(err, firewall.ErrKernelTimeout) {
						t.Fatalf("loseAt=%d (%s): expected ErrKernelTimeout, got %v", loseAt, mode, err)
					}
					if errors.Is(err, sdk.ErrRunningConfigLost) {
						t.Fatalf("loseAt=%d (%s): undo should succeed cleanly even when absent, got %v", loseAt, mode, err)
					}
					assertSnapshotEqual(t, mode, before, v.snapshot())
				})
			}
		}
	}
}

// VALIDATES: AC-13 -- every kind of foreign NAT44 state (pool address,
// interface-bound pool entry, inside/outside/output NAT interface, colliding
// foreign static mapping, non-default NAT44 mode, non-zero VRF, multi-IP
// masquerade interface) is refused BEFORE any write with an opererr naming the
// object and exact vppctl fix; non-colliding foreign static mappings stay.
// PREVENTS: silently mixing Ze's NAT with foreign NAT44 state or modifying VPP
// before refusing.
func TestApplyNATForeignState(t *testing.T) {
	dnat := testWebDNATTerm("10.0.0.5", 8443)
	tables := testMasqTable(dnat)

	for _, tc := range []struct {
		name     string
		setup    func(v *natVPP)
		wantWhat string
		wantFix  string
	}{
		{
			name: "foreign pool address",
			setup: func(v *natVPP) {
				v.cfg.enabled = true
				v.pool[netip.MustParseAddr("198.51.100.77")] = true
			},
			wantWhat: "198.51.100.77",
			wantFix:  "vppctl nat44 add address 198.51.100.77 del",
		},
		{
			name: "foreign interface-bound pool entry",
			setup: func(v *natVPP) {
				v.cfg.enabled = true
				v.ifaceAddrs[6] = true
			},
			wantWhat: "lan0",
			wantFix:  "vppctl nat44 add interface address tap1 del",
		},
		{
			name: "foreign NAT inside interface",
			setup: func(v *natVPP) {
				v.cfg.enabled = true
				v.ifaceFeatures[6] = nat_types.NAT_IS_INSIDE
			},
			wantWhat: "lan0",
			wantFix:  "vppctl set interface nat44 in tap1 del",
		},
		{
			name: "foreign NAT outside interface",
			setup: func(v *natVPP) {
				v.cfg.enabled = true
				v.ifaceFeatures[6] = nat_types.NAT_IS_OUTSIDE
			},
			wantWhat: "lan0",
			wantFix:  "vppctl set interface nat44 out tap1 del",
		},
		{
			name: "foreign NAT output interface",
			setup: func(v *natVPP) {
				v.cfg.enabled = true
				v.outputIfaces[6] = true
			},
			wantWhat: "lan0",
			wantFix:  "vppctl set interface nat44 out tap1 output-feature del",
		},
		{
			name: "colliding foreign static mapping",
			setup: func(v *natVPP) {
				v.cfg.enabled = true
				v.mappings = append(v.mappings, natStaticMapping{
					Flags:             nat_types.NAT_IS_OUT2IN_ONLY,
					Tag:               "foreign-app",
					Protocol:          6,
					LocalAddr:         addrToIP4(netip.MustParseAddr("10.0.0.99")),
					LocalPort:         8080,
					ExternalAddr:      addrToIP4(netip.MustParseAddr("203.0.113.10")),
					ExternalPort:      443,
					ExternalSwIfIndex: noSwIfIndex,
				})
			},
			wantWhat: "foreign-app",
			wantFix:  "vppctl nat44 add static mapping tcp local 10.0.0.99 8080 external 203.0.113.10 443 del",
		},
		{
			name: "non-default NAT44 mode",
			setup: func(v *natVPP) {
				v.cfg.enabled = true
				v.cfg.flags = nat44_ed.NAT44_IS_STATIC_MAPPING_ONLY
			},
			wantWhat: "NAT44_IS_STATIC_MAPPING_ONLY",
			wantFix:  "vppctl nat44 plugin disable",
		},
		{
			name: "non-zero VRF",
			setup: func(v *natVPP) {
				v.cfg.enabled = true
				v.cfg.insideVrf = 7
			},
			wantWhat: "inside 7",
			wantFix:  "vppctl nat44 plugin disable",
		},
		{
			name: "masquerade interface with two live IPv4 addresses",
			setup: func(v *natVPP) {
				v.liveIPv4s[5] = []netip.Addr{
					netip.MustParseAddr("203.0.113.10"),
					netip.MustParseAddr("203.0.113.11"),
				}
			},
			wantWhat: "2 live IPv4 addresses",
			wantFix:  "replace masquerade with snat",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			v := newNATVPP()
			v.addInterface(5, "tap0", vppcomp.InterfaceTag("wan0"), "203.0.113.10")
			v.addInterface(6, "tap1", vppcomp.InterfaceTag("lan0"), "10.0.0.1")
			tc.setup(v)
			before := v.snapshot()

			err := applyWithOpsLocked(newOpsBackend(), v, tables)
			if err == nil {
				t.Fatalf("%s: expected refusal", tc.name)
			}
			opErr, isOp := errors.AsType[*opererr.Error](err)
			if !isOp {
				t.Fatalf("%s: expected *opererr.Error, got %T (%v)", tc.name, err, err)
			}
			if !strings.Contains(err.Error(), tc.wantWhat) {
				t.Errorf("%s: error %q missing %q", tc.name, err.Error(), tc.wantWhat)
			}
			if !strings.Contains(opErr.Fix(), tc.wantFix) {
				t.Errorf("%s: fix %q missing %q", tc.name, opErr.Fix(), tc.wantFix)
			}
			if len(v.natWrites) != 0 {
				t.Errorf("%s: refused apply wrote %v, want zero writes", tc.name, v.natWrites)
			}
			assertSnapshotEqual(t, tc.name, before, v.snapshot())
		})
	}

	// Non-colliding foreign static mapping MUST be accepted and preserved.
	t.Run("non-colliding foreign static mapping kept", func(t *testing.T) {
		v := newNATVPP()
		v.addInterface(5, "tap0", vppcomp.InterfaceTag("wan0"), "203.0.113.10")
		v.cfg.enabled = true
		v.cfg.forwarding = true
		foreign := natStaticMapping{
			Flags:             nat_types.NAT_IS_OUT2IN_ONLY,
			Tag:               "other-app",
			Protocol:          17,
			LocalAddr:         addrToIP4(netip.MustParseAddr("10.0.0.53")),
			LocalPort:         53,
			ExternalAddr:      addrToIP4(netip.MustParseAddr("203.0.113.10")),
			ExternalPort:      53,
			ExternalSwIfIndex: noSwIfIndex,
		}
		v.mappings = append(v.mappings, foreign)
		if err := applyWithOpsLocked(newOpsBackend(), v, tables); err != nil {
			t.Fatalf("non-colliding foreign mapping must be accepted: %v", err)
		}
		found := false
		for _, m := range v.mappings {
			if m.Tag == foreign.Tag {
				found = true
			}
		}
		if !found {
			t.Error("non-colliding foreign static mapping was deleted")
		}
	})
}

// VALIDATES: AC-24 -- when a masquerade outside interface is deleted in VPP
// alongside its NAT term, Ze retains ze-nat/outside while no interface has that
// index (setting hasStaleInterfaceRecord), and once a new interface reuses the
// index, the next apply deletes the stale binding, removes that new interface's
// address from the pool, and deletes the outside record.
// PREVENTS: failing apply with INVALID_SW_IF_INDEX (-2) or leaking a pool
// binding onto a future interface that reuses the sw_if_index.
func TestApplyNATStaleInterfaceRecord(t *testing.T) {
	v := newNATVPP()
	v.addInterface(5, "tap0", vppcomp.InterfaceTag("wan0"), "203.0.113.10")
	b := newOpsBackend()
	if err := applyWithOpsLocked(b, v, testMasqTable()); err != nil {
		t.Fatalf("initial masquerade apply: %v", err)
	}

	// Delete the interface in VPP (VPP keeps ifaceAddr(5) and ze-nat/outside(5)),
	// and remove the NAT term in Ze.
	v.deleteInterface(5)
	delete(v.pool, netip.MustParseAddr("203.0.113.10"))

	if err := applyWithOpsLocked(b, v, nil); err != nil {
		t.Fatalf("apply after interface deleted: %v", err)
	}
	if !b.hasStaleInterfaceRecord {
		t.Fatal("expected hasStaleInterfaceRecord = true while index 5 is gone")
	}
	if !v.ifaceAddrs[5] {
		t.Error("ifaceAddr(5) should remain until index 5 is reused")
	}
	if len(v.mappings) != 1 || v.mappings[0].Tag != natOutsideRecordTag {
		t.Errorf("ze-nat/outside record must stay while ifaceAddr(5) stays, got %+v", v.mappings)
	}

	// A new interface reuses index 5 and gets IP 10.0.5.1 (stale binding adds it to pool).
	v.addInterface(5, "tap9", vppcomp.InterfaceTag("lan9"), "10.0.5.1")
	if !v.pool[netip.MustParseAddr("10.0.5.1")] {
		t.Fatal("fake VPP precondition: stale binding should have pooled 10.0.5.1")
	}

	// Next apply deletes the stale binding (taking 10.0.5.1 out of pool) and the record.
	if err := applyWithOpsLocked(b, v, nil); err != nil {
		t.Fatalf("cleanup apply after index reuse: %v", err)
	}
	if b.hasStaleInterfaceRecord {
		t.Error("expected hasStaleInterfaceRecord = false after cleanup")
	}
	snap := v.snapshot()
	if len(snap.pool) != 0 || len(snap.ifaceAddrs) != 0 || len(snap.mappings) != 0 {
		t.Errorf("stale NAT state not cleaned up after index reuse: %+v", snap)
	}

	// Control: SNAT on a deleted interface has no interface-bound entry, so its
	// outside record is deleted immediately with hasStaleInterfaceRecord = false.
	v2 := newNATVPP()
	v2.addInterface(7, "tap7", vppcomp.InterfaceTag("wan7"), "203.0.113.1")
	b2 := newOpsBackend()
	if err := applyWithOpsLocked(b2, v2, testSNATTable("wan7", "198.51.100.1", "198.51.100.2")); err != nil {
		t.Fatalf("snat apply: %v", err)
	}
	v2.deleteInterface(7)
	if err := applyWithOpsLocked(b2, v2, nil); err != nil {
		t.Fatalf("snat cleanup after interface delete: %v", err)
	}
	if b2.hasStaleInterfaceRecord {
		t.Error("SNAT cleanup must not set hasStaleInterfaceRecord")
	}
	if len(v2.mappings) != 0 {
		t.Errorf("SNAT outside record should be deleted immediately, got %+v", v2.mappings)
	}
}

// VALIDATES: AC-21 -- deleting an interface-bound pool entry when VPP returns
// -6 (NO_SUCH_ENTRY) re-dumps interface bindings and succeeds when gone, fails
// when still listed, fails when the re-dump fails, and fails directly on any
// other error across repair (step 3), removal (step 7), and undo.
// PREVENTS: failing a masquerade address repair or removal on VPP's normal -6
// answer, or silently ignoring a real deletion failure.
func TestApplyNATEntryDeleteAnswer(t *testing.T) {
	type answerMode string
	const (
		modeGone       answerMode = "minus6-gone"
		modeStillThere answerMode = "minus6-still-listed"
		modeDumpFail   answerMode = "minus6-dump-timeout"
		modeOtherErr   answerMode = "other-error"
	)

	configureHook := func(v *natVPP, mode answerMode) {
		switch mode {
		case modeGone:
			v.ifaceAddrDelHook = func(idx interface_types.InterfaceIndex) (bool, error) {
				delete(v.ifaceAddrs, idx)
				return true, api.NO_SUCH_ENTRY
			}
		case modeStillThere:
			v.ifaceAddrDelHook = func(interface_types.InterfaceIndex) (bool, error) {
				return true, api.NO_SUCH_ENTRY
			}
		case modeDumpFail:
			v.ifaceAddrDelHook = func(idx interface_types.InterfaceIndex) (bool, error) {
				delete(v.ifaceAddrs, idx)
				return true, api.NO_SUCH_ENTRY
			}
			v.ifaceAddrDumpHook = func() (bool, []interface_types.InterfaceIndex, error) {
				// Only fail after delete has been invoked (i.e. on the re-dump).
				if len(v.natWrites) > 0 {
					return true, nil, core.ErrReplyTimeout
				}
				return false, nil, nil
			}
		case modeOtherErr:
			v.ifaceAddrDelHook = func(interface_types.InterfaceIndex) (bool, error) {
				return true, api.INVALID_SW_IF_INDEX
			}
		}
	}

	for _, mode := range []answerMode{modeGone, modeStillThere, modeDumpFail, modeOtherErr} {
		wantOK := mode == modeGone

		// 1. Repair in step 3 (AC-20(b) broken masquerade binding).
		t.Run("repair/"+string(mode), func(t *testing.T) {
			v := newNATVPP()
			v.addInterface(5, "tap0", vppcomp.InterfaceTag("wan0"), "203.0.113.20")
			v.cfg.enabled = true
			v.cfg.forwarding = true
			v.outputIfaces[5] = true
			v.ifaceAddrs[5] = true
			v.mappings = append(v.mappings, makeOutsideRecord(5))
			// Pool is empty while interface holds 203.0.113.20 -> triggers step 3d repair.
			configureHook(v, mode)

			err := applyWithOpsLocked(newOpsBackend(), v, testMasqTable())
			if wantOK && err != nil {
				t.Fatalf("repair(%s): unexpected error: %v", mode, err)
			}
			if !wantOK && err == nil {
				t.Fatalf("repair(%s): expected error, got nil", mode)
			}
			if wantOK && !v.pool[netip.MustParseAddr("203.0.113.20")] {
				t.Error("repair succeeded but pool does not hold 203.0.113.20")
			}
		})

		// 2. Removal in step 7 (removing masquerade).
		t.Run("removal/"+string(mode), func(t *testing.T) {
			v := newNATVPP()
			v.addInterface(5, "tap0", vppcomp.InterfaceTag("wan0"), "203.0.113.10")
			b := newOpsBackend()
			if err := applyWithOpsLocked(b, v, testMasqTable()); err != nil {
				t.Fatalf("setup: %v", err)
			}
			delete(v.pool, netip.MustParseAddr("203.0.113.10"))
			v.resetWriteLog()
			configureHook(v, mode)

			err := applyWithOpsLocked(b, v, nil)
			if wantOK && err != nil {
				t.Fatalf("removal(%s): unexpected error: %v", mode, err)
			}
			if !wantOK {
				if err == nil {
					t.Fatalf("removal(%s): expected error, got nil", mode)
				}
				if !errors.Is(err, sdk.ErrRunningConfigLost) {
					t.Errorf("removal(%s): step 7 failure must wrap ErrRunningConfigLost, got %v", mode, err)
				}
			}
		})

		// 3. Undo of adding an interface-bound entry (step 5 output feature fails).
		t.Run("undo/"+string(mode), func(t *testing.T) {
			v := newNATVPP()
			v.addInterface(5, "tap0", vppcomp.InterfaceTag("wan0"), "203.0.113.10")
			// Writes for fresh masquerade: 1=enable, 2=fwd, 3=outside rec, 4=ifaceAddr, 5=outIface.
			v.failWriteAt = 5
			configureHook(v, mode)

			err := applyWithOpsLocked(newOpsBackend(), v, testMasqTable())
			if err == nil {
				t.Fatalf("undo(%s): expected error from output feature failure", mode)
			}
			if wantOK && errors.Is(err, sdk.ErrRunningConfigLost) {
				t.Errorf("undo(%s): undo succeeded cleanly, must not wrap ErrRunningConfigLost: %v", mode, err)
			}
			if !wantOK && !errors.Is(err, sdk.ErrRunningConfigLost) {
				t.Errorf("undo(%s): failed undo must wrap ErrRunningConfigLost, got: %v", mode, err)
			}
		})
	}
}

// VALIDATES: AC-19 -- a VPP without nat_plugin.so (UnknownMsgError on
// Nat44ShowRunningConfig) succeeds for filter-only tables and empty flushes
// with zero NAT writes, and refuses a NAT table before any ACL write.
// PREVENTS: breaking non-NAT VPP firewalls where nat_plugin.so is not loaded.
func TestApplyWithoutNATPlugin(t *testing.T) {
	v := newNATVPP()
	v.cfg.pluginAbsent = true
	v.addInterface(5, "tap0", vppcomp.InterfaceTag("wan0"), "203.0.113.10")

	b := newOpsBackend()
	if err := applyWithOpsLocked(b, v, oneChainTable()); err != nil {
		t.Fatalf("filter-only apply without NAT plugin: %v", err)
	}
	if len(v.natWrites) != 0 {
		t.Errorf("filter-only apply made NAT writes: %v", v.natWrites)
	}

	if err := applyWithOpsLocked(b, v, nil); err != nil {
		t.Fatalf("empty flush without NAT plugin: %v", err)
	}
	if len(v.natWrites) != 0 {
		t.Errorf("empty flush made NAT writes: %v", v.natWrites)
	}

	// A table with NAT MUST fail with an opererr naming nat_plugin.so and before any write.
	v.calls = nil
	err := applyWithOpsLocked(newOpsBackend(), v, testMasqTable())
	if err == nil {
		t.Fatal("expected error applying NAT without nat_plugin.so")
	}
	opErr, isOp := errors.AsType[*opererr.Error](err)
	if !isOp {
		t.Fatalf("expected *opererr.Error, got %T (%v)", err, err)
	}
	if !strings.Contains(opErr.Fix(), codeDoctorVPPNATPlugin) {
		t.Errorf("fix %q must name %s", opErr.Fix(), codeDoctorVPPNATPlugin)
	}
	if len(v.natWrites) != 0 {
		t.Errorf("refused apply made NAT writes: %v", v.natWrites)
	}
}

// VALIDATES: nat44ConfigFromReply derives enabled strictly from Sessions > 0.
// PREVENTS: treating a fresh or disabled VPP v26.06 (where
// Nat44ShowRunningConfig unconditionally sets NAT44_IS_ENDPOINT_DEPENDENT and
// may keep non-zero TranslationBuckets) as already enabled and failing the
// first NAT44 write with VNET_API_ERROR_UNSUPPORTED (-126).
func TestNAT44ConfigFromReplyEnabledState(t *testing.T) {
	for _, tc := range []struct {
		name        string
		reply       nat44_ed.Nat44ShowRunningConfigReply
		wantEnabled bool
	}{
		{
			name: "fresh disabled VPP sets ED flag and buckets with sessions zero",
			reply: nat44_ed.Nat44ShowRunningConfigReply{
				Sessions:           0,
				TranslationBuckets: 1024,
				Flags:              nat44_ed.NAT44_IS_ENDPOINT_DEPENDENT,
				ForwardingEnabled:  false,
			},
			wantEnabled: false,
		},
		{
			name:        "all zero reply is disabled",
			reply:       nat44_ed.Nat44ShowRunningConfigReply{},
			wantEnabled: false,
		},
		{
			name: "enabled default ED reports sessions > 0",
			reply: nat44_ed.Nat44ShowRunningConfigReply{
				Sessions:          64512,
				Flags:             nat44_ed.NAT44_IS_ENDPOINT_DEPENDENT,
				ForwardingEnabled: true,
				InsideVrf:         0,
				OutsideVrf:        0,
			},
			wantEnabled: true,
		},
		{
			name: "enabled with non-default flags and VRF preserves fields",
			reply: nat44_ed.Nat44ShowRunningConfigReply{
				Sessions:   64512,
				Flags:      nat44_ed.NAT44_IS_ENDPOINT_DEPENDENT | nat44_ed.NAT44_IS_STATIC_MAPPING_ONLY,
				InsideVrf:  3,
				OutsideVrf: 4,
			},
			wantEnabled: true,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := nat44ConfigFromReply(&tc.reply)
			if got.enabled != tc.wantEnabled {
				t.Errorf("enabled = %v, want %v", got.enabled, tc.wantEnabled)
			}
			if got.forwarding != tc.reply.ForwardingEnabled {
				t.Errorf("forwarding = %v, want %v", got.forwarding, tc.reply.ForwardingEnabled)
			}
			if got.flags != tc.reply.Flags {
				t.Errorf("flags = %v, want %v", got.flags, tc.reply.Flags)
			}
			if got.insideVrf != tc.reply.InsideVrf || got.outsideVrf != tc.reply.OutsideVrf {
				t.Errorf("vrfs = (%d, %d), want (%d, %d)", got.insideVrf, got.outsideVrf, tc.reply.InsideVrf, tc.reply.OutsideVrf)
			}
		})
	}
}
