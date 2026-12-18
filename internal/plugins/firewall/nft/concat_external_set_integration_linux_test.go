//go:build linux

// Design: docs/architecture/firewall/table-ownership-and-shutdown-flush.md -- Linux nf_tables PIPAPO concatenated interval sets and external set preservation
// Related: lower_linux.go -- lowerSet, lowerPairSetLookup, lowerPairSetElements
// Related: backend_linux.go -- findSurvivingStatefulSets, applyTableInPlace
// Related: restore_linux.go -- PrepareTableRestore, stageNftRestoreBatchInPlace
// Related: readback_linux.go -- readTables, readLiveSetFromKernel, raiseKernelSet, raisePairLookupMatches
// Related: kernelcap_linux.go -- firewallConcatIntervalProbe
// Related: integration_linux_test.go -- withNftNetNS, newNftIntegrationBackend, nftIntegrationTableNames

package firewallnft

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/nftables"
	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/component/firewall"
	"github.com/ze-software/ze/internal/component/kernelcap"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/policygroup"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/test/kernelfeature"
	"github.com/ze-software/ze/internal/test/userns"
)

const (
	pairTestTable        = "ze_pair_match"
	pairTestChain        = "input"
	pairTestSetV4        = "pg2v4_intercept-pairs"
	pairTestSetV6        = "pg2v6_intercept-pairs"
	extTestTable         = "ze_ext"
	extTestSetUnary      = "pg4_ext_bypass"
	extTestSetPair       = "pg2v4_ext_pairs"
	extCollideTable      = "ze_ext_collide"
	extCollideSet        = "pg4_ext_collide"
	extTestUnaryExpected = "192.0.2.0/24"
	extCollideElemIP     = "10.10.10.1"
	pairTestPort         = "24801"
	udpAllowWait         = 500 * time.Millisecond
	udpDropWait          = 200 * time.Millisecond
)

// VALIDATES: spec-tproxy-intercept-3-composite-and-external-sets AC-1, AC-2,
// AC-5, and A-1 -- in isolated Linux network namespaces:
//  1. Correlated IPv4 and IPv6 (source, destination) CIDR pairs match live UDP
//     traffic via PIPAPO sets (NFT_REG32_00/01 for IPv4, NFT_REG_1/2 for IPv6,
//     inclusive [Key, KeyEnd]), reject cross-paired flows, read back cleanly
//     through ListTables (PairElements + MatchInSet{SetFieldSrcDstAddr}), and
//     report zero drift in firewall.AuditTables.
//  2. Out-of-band elements written over netlink to external unary and pair sets are
//     readable via readLiveSetFromKernel, report zero drift in AuditTables, survive both
//     unrelated Apply reloads and PrepareTableRestore rollback, and an
//     incompatible pre-existing external kernel set is refused without wiping
//     its live elements.
//  3. firewallConcatIntervalProbe returns StatePresent and leaves no stray
//     scratch table behind.
//
// PREVENTS: broken PIPAPO register packing or inclusive interval framing,
// Cartesian cross-pair leakage, readback drift on pair sets or external sets,
// reloads/rollbacks wiping external control-plane state, silent wiping of
// incompatible external kernel sets, or stray probe tables leaking in netns.
func TestPIPAPOAndExternalSetPreservationNetNS(t *testing.T) {
	if !userns.Enter(t) {
		return
	}

	// userns.Enter already isolated the entire test process (including helper
	// goroutines spawned by PrepareTableRestore/Select) inside its own network
	// namespace; do not wrap subtests in per-thread withNftNetNS.
	t.Run("pair_traffic", func(t *testing.T) {
		testPIPAPOPairTrafficAndReadback(t)
	})

	t.Run("ext_preserve", func(t *testing.T) {
		testExternalSetPreservationAndRefusal(t)
	})

	t.Run("kernelcap_probe", func(t *testing.T) {
		testConcatIntervalKernelcapProbe(t)
	})
}

func testPIPAPOPairTrafficAndReadback(t *testing.T) {
	t.Helper()

	loopbackUp(t)
	addLoopbackV6Addrs(t, "fd00:1::1/128", "fd00:2::1/128", "fd00:3::1/128", "fd00:4::1/128")

	groups := policygroup.FromSection(map[string]any{
		"address-pair-group": map[string]any{
			"intercept-pairs": map[string]any{
				"pair": map[string]any{
					"p1": map[string]any{"source": "127.0.1.0/24", "destination": "127.0.2.0/24"},
					"p2": map[string]any{"source": "127.0.3.0/24", "destination": "127.0.4.0/24"},
					"p3": map[string]any{"source": "fd00:1::/64", "destination": "fd00:2::/64"},
					"p4": map[string]any{"source": "fd00:3::/64", "destination": "fd00:4::/64"},
				},
			},
		},
	})

	const cfg = `{"firewall":{"table":{"pair_match":{"family":"inet","chain":{"input":{` +
		`"type":"filter","hook":"input","priority":"0","policy":"accept","@term":["accept-pairs","drop-unpaired"],"term":{` +
		`"accept-pairs":{"when":{"protocol":"udp","destination-port":"` + pairTestPort + `","source-destination-address":"@intercept-pairs"},"then":{"accept":""}},` +
		`"drop-unpaired":{"when":{"protocol":"udp","destination-port":"` + pairTestPort + `"},"then":{"drop":""}}` +
		`}}}}}}}`

	tables := parseAndValidateDynamic(t, cfg, groups)
	b := loadAuditBackend(t)
	t.Cleanup(func() { _ = b.Apply(nil) })
	if err := b.Apply(tables); err != nil {
		t.Fatalf("Apply pair_match table: %v%s", err, kernelfeature.Explain("CONFIG_NF_TABLES"))
	}
	firewall.StoreLastApplied(tables)

	lnV4A := bindUDPListenerOn(t, "udp4", "127.0.2.1:"+pairTestPort)
	lnV4B := bindUDPListenerOn(t, "udp4", "127.0.4.1:"+pairTestPort)
	lnV6A := bindUDPListenerOn(t, "udp6", "[fd00:2::1]:"+pairTestPort)
	lnV6B := bindUDPListenerOn(t, "udp6", "[fd00:4::1]:"+pairTestPort)

	// IPv4 matched pairs succeed; cross-pair (p1 src -> p2 dst) is dropped.
	if !sendAndCheckUDPOn(t, lnV4A, "udp4", "127.0.1.1", "127.0.2.1:"+pairTestPort, udpAllowWait) {
		t.Fatal("IPv4 matched pair (127.0.1.1 -> 127.0.2.1) was not accepted")
	}
	if !sendAndCheckUDPOn(t, lnV4B, "udp4", "127.0.3.1", "127.0.4.1:"+pairTestPort, udpAllowWait) {
		t.Fatal("IPv4 matched pair (127.0.3.1 -> 127.0.4.1) was not accepted")
	}
	if sendAndCheckUDPOn(t, lnV4B, "udp4", "127.0.1.1", "127.0.4.1:"+pairTestPort, udpDropWait) {
		t.Fatal("IPv4 cross-pair (127.0.1.1 -> 127.0.4.1) unexpectedly matched correlated pair set")
	}

	// IPv6 matched pairs succeed; cross-pair (p3 src -> p4 dst) is dropped.
	if !sendAndCheckUDPOn(t, lnV6A, "udp6", "fd00:1::1", "[fd00:2::1]:"+pairTestPort, udpAllowWait) {
		t.Fatal("IPv6 matched pair (fd00:1::1 -> fd00:2::1) was not accepted")
	}
	if !sendAndCheckUDPOn(t, lnV6B, "udp6", "fd00:3::1", "[fd00:4::1]:"+pairTestPort, udpAllowWait) {
		t.Fatal("IPv6 matched pair (fd00:3::1 -> fd00:4::1) was not accepted")
	}
	if sendAndCheckUDPOn(t, lnV6B, "udp6", "fd00:1::1", "[fd00:4::1]:"+pairTestPort, udpDropWait) {
		t.Fatal("IPv6 cross-pair (fd00:1::1 -> fd00:4::1) unexpectedly matched correlated pair set")
	}

	ctrs := chainTermCounters(t, b, pairTestTable, pairTestChain)
	if ctrs["accept-pairs"].Packets != 2 {
		t.Fatalf("accept-pairs packets = %d, want 2", ctrs["accept-pairs"].Packets)
	}
	if ctrs["accept-pairs_v6"].Packets != 2 {
		t.Fatalf("accept-pairs_v6 packets = %d, want 2", ctrs["accept-pairs_v6"].Packets)
	}
	if ctrs["drop-unpaired"].Packets != 2 {
		t.Fatalf("drop-unpaired packets = %d, want 2", ctrs["drop-unpaired"].Packets)
	}

	// Verify readback_linux.go decodes both PIPAPO sets and pair lookup matches.
	listed, err := b.ListTables()
	if err != nil {
		t.Fatalf("ListTables: %v", err)
	}
	if len(listed) != 1 || listed[0].Name != pairTestTable {
		t.Fatalf("ListTables = %+v, want single table %s", listed, pairTestTable)
	}
	setsByName := make(map[string]firewall.Set, len(listed[0].Sets))
	for i := range listed[0].Sets {
		setsByName[listed[0].Sets[i].Name] = listed[0].Sets[i]
	}

	wantV4Pairs := []firewall.SetElementPair{
		{Src: netip.MustParsePrefix("127.0.1.0/24"), Dst: netip.MustParsePrefix("127.0.2.0/24")},
		{Src: netip.MustParsePrefix("127.0.3.0/24"), Dst: netip.MustParsePrefix("127.0.4.0/24")},
	}
	gotV4Set, ok := setsByName[pairTestSetV4]
	if !ok || gotV4Set.Type != firewall.SetTypeIPv4Pair {
		t.Fatalf("readback missing %s (SetTypeIPv4Pair): %+v", pairTestSetV4, setsByName)
	}
	if !slices.Equal(gotV4Set.PairElements, wantV4Pairs) {
		t.Fatalf("readback %s PairElements = %+v, want %+v", pairTestSetV4, gotV4Set.PairElements, wantV4Pairs)
	}

	wantV6Pairs := []firewall.SetElementPair{
		{Src: netip.MustParsePrefix("fd00:1::/64"), Dst: netip.MustParsePrefix("fd00:2::/64")},
		{Src: netip.MustParsePrefix("fd00:3::/64"), Dst: netip.MustParsePrefix("fd00:4::/64")},
	}
	gotV6Set, ok := setsByName[pairTestSetV6]
	if !ok || gotV6Set.Type != firewall.SetTypeIPv6Pair {
		t.Fatalf("readback missing %s (SetTypeIPv6Pair): %+v", pairTestSetV6, setsByName)
	}
	if !slices.Equal(gotV6Set.PairElements, wantV6Pairs) {
		t.Fatalf("readback %s PairElements = %+v, want %+v", pairTestSetV6, gotV6Set.PairElements, wantV6Pairs)
	}

	if len(listed[0].Chains) != 1 || len(listed[0].Chains[0].Terms) != 3 {
		t.Fatalf("readback chains = %+v, want 1 chain with 3 terms", listed[0].Chains)
	}
	wantV4Match := firewall.MatchInSet{SetName: pairTestSetV4, MatchField: firewall.SetFieldSrcDstAddr}
	wantV6Match := firewall.MatchInSet{SetName: pairTestSetV6, MatchField: firewall.SetFieldSrcDstAddr}
	if !slices.Contains(listed[0].Chains[0].Terms[0].Matches, firewall.Match(wantV4Match)) {
		t.Fatalf("readback term[0].Matches = %+v, want %+v", listed[0].Chains[0].Terms[0].Matches, wantV4Match)
	}
	if !slices.Contains(listed[0].Chains[0].Terms[1].Matches, firewall.Match(wantV6Match)) {
		t.Fatalf("readback term[1].Matches = %+v, want %+v", listed[0].Chains[0].Terms[1].Matches, wantV6Match)
	}

	// Verify AuditTables reports zero drift for applied PIPAPO sets.
	findings, err := firewall.AuditTables()
	if err != nil {
		t.Fatalf("AuditTables: %v", err)
	}
	if findings != 0 {
		t.Fatalf("AuditTables findings = %d, want 0", findings)
	}
}

func testExternalSetPreservationAndRefusal(t *testing.T) {
	t.Helper()

	loopbackUp(t)

	buildExtTables := func(extraTerm string) []firewall.Table {
		t.Helper()
		groups := policygroup.FromSection(map[string]any{
			"address-group": map[string]any{
				"ext_bypass": map[string]any{
					"external": map[string]any{"family": "ipv4", "interval": true, "size": 1024},
				},
			},
			"address-pair-group": map[string]any{
				"ext_pairs": map[string]any{
					"external": map[string]any{"family": "ipv4", "interval": true, "size": 1024},
				},
			},
		})
		var tb textbuf.Buffer
		tb.Str(`{"firewall":{"table":{"ext":{"family":"inet","chain":{"input":{` +
			`"type":"filter","hook":"input","priority":"0","policy":"accept","@term":["match-ext-addr","match-ext-pair"`)
		if extraTerm != "" {
			tb.Str(`,"`).Str(extraTerm).Byte('"')
		}
		tb.Str(`],"term":{` +
			`"match-ext-addr":{"when":{"source-address":"@ext_bypass"},"then":{"accept":""}},` +
			`"match-ext-pair":{"when":{"source-destination-address":"@ext_pairs"},"then":{"accept":""}}`)
		if extraTerm != "" {
			tb.Str(`,"`).Str(extraTerm).Str(`":{"when":{"protocol":"udp","destination-port":"24999"},"then":{"accept":""}}`)
		}
		tb.Str(`}}}}}}}`)
		return parseAndValidateDynamic(t, tb.String(), groups)
	}

	b := loadAuditBackend(t)
	t.Cleanup(func() { _ = b.Apply(nil) })
	initialTables := buildExtTables("")
	if err := b.Apply(initialTables); err != nil {
		t.Fatalf("initial Apply(ext): %v", err)
	}
	firewall.StoreLastApplied(initialTables)

	// Populate both external sets directly via netlink (simulating an external daemon).
	extConn, err := nftables.New()
	if err != nil {
		t.Fatalf("nftables.New for external write: %v", err)
	}
	extTbl := &nftables.Table{Name: extTestTable, Family: nftables.TableFamilyINet}
	ksUnary, err := extConn.GetSetByName(extTbl, extTestSetUnary)
	if err != nil {
		t.Fatalf("GetSetByName(%s): %v", extTestSetUnary, err)
	}
	if err := extConn.SetAddElements(ksUnary, []nftables.SetElement{
		{Key: []byte{192, 0, 2, 0}},
		{Key: []byte{192, 0, 3, 0}, IntervalEnd: true},
	}); err != nil {
		t.Fatalf("SetAddElements(%s): %v", extTestSetUnary, err)
	}

	ksPair, err := extConn.GetSetByName(extTbl, extTestSetPair)
	if err != nil {
		t.Fatalf("GetSetByName(%s): %v", extTestSetPair, err)
	}
	if err := extConn.SetAddElements(ksPair, []nftables.SetElement{
		{
			Key:         []byte{198, 51, 100, 0, 203, 0, 113, 0},
			KeyEnd:      []byte{198, 51, 100, 255, 203, 0, 113, 255},
			IntervalEnd: false,
		},
	}); err != nil {
		t.Fatalf("SetAddElements(%s): %v", extTestSetPair, err)
	}
	if err := extConn.Flush(); err != nil {
		t.Fatalf("Flush external set elements: %v", err)
	}

	wantExtPair := firewall.SetElementPair{
		Src: netip.MustParsePrefix("198.51.100.0/24"),
		Dst: netip.MustParsePrefix("203.0.113.0/24"),
	}
	assertExternalElementsIntact := func(stage string) {
		t.Helper()
		gotUnary, err := b.readLiveSetFromKernel(extTestTable, firewall.FamilyInet, extTestSetUnary)
		if err != nil {
			t.Fatalf("%s: readLiveSetFromKernel(%s): %v", stage, extTestSetUnary, err)
		}
		if len(gotUnary.Elements) != 1 || gotUnary.Elements[0].Value != extTestUnaryExpected {
			t.Fatalf("%s: %s elements = %+v, want [%s]", stage, extTestSetUnary, gotUnary.Elements, extTestUnaryExpected)
		}
		gotPair, err := b.readLiveSetFromKernel(extTestTable, firewall.FamilyInet, extTestSetPair)
		if err != nil {
			t.Fatalf("%s: readLiveSetFromKernel(%s): %v", stage, extTestSetPair, err)
		}
		if len(gotPair.PairElements) != 1 || gotPair.PairElements[0] != wantExtPair {
			t.Fatalf("%s: %s PairElements = %+v, want [%+v]", stage, extTestSetPair, gotPair.PairElements, wantExtPair)
		}
	}

	assertExternalElementsIntact("after external netlink write")

	// Live externally populated elements must not cause drift.
	findings, err := firewall.AuditTables()
	if err != nil {
		t.Fatalf("AuditTables after external write: %v", err)
	}
	if findings != 0 {
		t.Fatalf("AuditTables findings after external write = %d, want 0", findings)
	}

	// Unrelated firewall reload preserves both external sets intact.
	reloadTables := buildExtTables("extra-allow")
	if err := b.Apply(reloadTables); err != nil {
		t.Fatalf("unrelated reload Apply: %v", err)
	}
	firewall.StoreLastApplied(reloadTables)
	assertExternalElementsIntact("after unrelated reload")

	findings, err = firewall.AuditTables()
	if err != nil {
		t.Fatalf("AuditTables after reload: %v", err)
	}
	if findings != 0 {
		t.Fatalf("AuditTables findings after reload = %d, want 0", findings)
	}

	// PrepareTableRestore candidate apply and rollback preserve both external sets.
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	candTables := buildExtTables("cand-term")
	plan, err := b.PrepareTableRestore(ctx, reloadTables, candTables, "fedcba9876543210fedcba9876543210")
	if err != nil {
		t.Fatalf("PrepareTableRestore: %v", err)
	}
	outcome, err := plan.Select(ctx, true)
	if err != nil {
		t.Fatalf("Select(candidate): %v", err)
	}
	if outcome != firewall.TableRestoreCandidate {
		t.Fatalf("Select(candidate) outcome = %v, want candidate", outcome)
	}
	assertExternalElementsIntact("after restore candidate")

	outcome, err = plan.Select(ctx, false)
	if err != nil {
		t.Fatalf("Select(rollback): %v", err)
	}
	if outcome != firewall.TableRestorePrevious {
		t.Fatalf("Select(rollback) outcome = %v, want previous", outcome)
	}
	assertExternalElementsIntact("after restore rollback")

	// Incompatible pre-existing out-of-band external kernel set is refused without wiping it.
	collideConn, err := nftables.New()
	if err != nil {
		t.Fatalf("nftables.New for collision setup: %v", err)
	}
	collideTbl := collideConn.AddTable(&nftables.Table{
		Name:   extCollideTable,
		Family: nftables.TableFamilyINet,
	})
	collideSet := &nftables.Set{
		Table:    collideTbl,
		Name:     extCollideSet,
		KeyType:  nftables.TypeIPAddr,
		Interval: false,
		Size:     64,
	}
	if err := collideConn.AddSet(collideSet, []nftables.SetElement{
		{Key: []byte{10, 10, 10, 1}},
	}); err != nil {
		t.Fatalf("AddSet(%s): %v", extCollideSet, err)
	}
	if err := collideConn.Flush(); err != nil {
		t.Fatalf("Flush(%s): %v", extCollideTable, err)
	}

	collideGroups := policygroup.FromSection(map[string]any{
		"address-group": map[string]any{
			"ext_collide": map[string]any{
				"external": map[string]any{"family": "ipv4", "interval": true, "size": 1024},
			},
		},
	})
	const collideCfg = `{"firewall":{"table":{"ext_collide":{"family":"inet","chain":{"input":{` +
		`"type":"filter","hook":"input","priority":"0","policy":"accept","term":{` +
		`"match-collide":{"when":{"source-address":"@ext_collide"},"then":{"accept":""}}` +
		`}}}}}}}`
	collideTables := parseAndValidateDynamic(t, collideCfg, collideGroups)

	fresh := newNftIntegrationBackend(t)
	applyErr := fresh.Apply(collideTables)
	if applyErr == nil {
		t.Fatal("fresh.Apply accepted incompatible pre-existing external kernel set, want refusal")
	}
	if _, isOp := errors.AsType[*opererr.Error](applyErr); !isOp {
		t.Fatalf("incompatible external set error = %T (%v), want *opererr.Error", applyErr, applyErr)
	}

	kept, err := fresh.readLiveSetFromKernel(extCollideTable, firewall.FamilyInet, extCollideSet)
	if err != nil {
		t.Fatalf("pre-existing incompatible set %s was deleted or unreadable after refusal: %v", extCollideSet, err)
	}
	if len(kept.Elements) != 1 || kept.Elements[0].Value != extCollideElemIP {
		t.Fatalf("pre-existing incompatible set elements = %+v, want [%s]", kept.Elements, extCollideElemIP)
	}
}

func testConcatIntervalKernelcapProbe(t *testing.T) {
	t.Helper()

	before := nftIntegrationTableNames(t)
	res := firewallConcatIntervalProbe()
	if res.State != kernelcap.StatePresent {
		t.Fatalf("firewallConcatIntervalProbe() = {State:%s Reason:%v}, want StatePresent%s",
			res.State, res.Reason, kernelfeature.Explain("CONFIG_NF_TABLES"))
	}
	if res.Reason != nil {
		t.Fatalf("firewallConcatIntervalProbe().Reason = %v, want nil", res.Reason)
	}
	after := nftIntegrationTableNames(t)
	for name := range after {
		if strings.HasPrefix(name, "_ze_probe_pipapo_") {
			t.Fatalf("firewallConcatIntervalProbe left stray scratch table %q behind", name)
		}
	}
	if len(after) != len(before) {
		t.Fatalf("table count changed after probe: before=%v after=%v", before, after)
	}
}

func loadAuditBackend(t *testing.T) *backend {
	t.Helper()

	if err := firewall.LoadBackend("kernel"); err != nil {
		t.Fatalf("firewall.LoadBackend(kernel): %v", err)
	}
	t.Cleanup(func() {
		firewall.StoreLastApplied(nil)
		_ = firewall.CloseBackend() //nolint:errcheck // test cleanup
	})
	be := firewall.GetBackend()
	b, ok := be.(*backend)
	if !ok {
		t.Fatalf("firewall.GetBackend() = %T, want *backend", be)
	}
	return b
}

func addLoopbackV6Addrs(t *testing.T, cidrs ...string) {
	t.Helper()

	lo, err := netlink.LinkByName("lo")
	if err != nil {
		t.Fatalf("find lo: %v", err)
	}
	for _, cidr := range cidrs {
		addr, err := netlink.ParseAddr(cidr)
		if err != nil {
			t.Fatalf("parse %s: %v", cidr, err)
		}
		addr.Flags = unix.IFA_F_NODAD
		if err := netlink.AddrAdd(lo, addr); err != nil {
			t.Fatalf("add %s to lo: %v", cidr, err)
		}
	}
}

func bindUDPListenerOn(t *testing.T, network, addr string) net.PacketConn {
	t.Helper()

	pc, err := new(net.ListenConfig).ListenPacket(t.Context(), network, addr)
	if err != nil {
		t.Fatalf("listen %s %s: %v", network, addr, err)
	}
	t.Cleanup(func() { pc.Close() }) //nolint:errcheck // test namespace cleanup
	return pc
}

func sendAndCheckUDPOn(t *testing.T, listener net.PacketConn, network, srcIP, dstAddr string, wait time.Duration) bool {
	t.Helper()

	dialer := net.Dialer{
		LocalAddr: &net.UDPAddr{IP: net.ParseIP(srcIP)},
	}
	conn, err := dialer.DialContext(t.Context(), network, dstAddr)
	if err != nil {
		t.Fatalf("dial %s %s -> %s: %v", network, srcIP, dstAddr, err)
	}
	defer conn.Close() //nolint:errcheck // test socket cleanup

	if _, err := conn.Write([]byte("ze-pipapo-probe")); err != nil {
		t.Fatalf("send %s %s -> %s: %v", network, srcIP, dstAddr, err)
	}
	if err := listener.SetReadDeadline(time.Now().Add(wait)); err != nil {
		t.Fatalf("set read deadline: %v", err)
	}
	buf := make([]byte, 64)
	_, _, err = listener.ReadFrom(buf)
	if err == nil {
		return true
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return false
	}
	t.Fatalf("unexpected %s read error: %v", network, err)
	return false
}
