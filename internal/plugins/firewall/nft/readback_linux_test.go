//go:build linux

package firewallnft

import (
	"encoding/binary"
	"errors"
	"net/netip"
	"slices"
	"testing"
	"time"

	"github.com/google/nftables"
	"github.com/google/nftables/expr"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/component/firewall"
	"github.com/ze-software/ze/internal/core/policygroup"
)

// VALIDATES: P0 -- every valid (hook, family) pair that the forward
// path lowers produces a readable reverse mapping.
// PREVENTS: `ze firewall show` rendering "unknown hook" for configs we
// just applied.
func TestRaiseHookRoundTrip(t *testing.T) {
	type tc struct {
		hook   firewall.ChainHook
		family firewall.TableFamily
	}
	tests := []tc{
		{firewall.HookInput, firewall.FamilyInet},
		{firewall.HookOutput, firewall.FamilyInet},
		{firewall.HookForward, firewall.FamilyInet},
		{firewall.HookPrerouting, firewall.FamilyIP},
		{firewall.HookPostrouting, firewall.FamilyIP6},
		{firewall.HookIngress, firewall.FamilyNetdev},
		{firewall.HookEgress, firewall.FamilyNetdev},
		{firewall.HookInput, firewall.FamilyARP},
		{firewall.HookOutput, firewall.FamilyARP},
	}
	for _, tt := range tests {
		t.Run(tt.family.String()+"/"+tt.hook.String(), func(t *testing.T) {
			forwardFam, err := lowerFamily(tt.family)
			if err != nil {
				t.Fatalf("lowerFamily(%v): %v", tt.family, err)
			}
			forwardHook, err := lowerHook(forwardFam, tt.hook)
			if err != nil {
				t.Fatalf("lowerHook(%v): %v", tt.hook, err)
			}
			got, ok := raiseHook(forwardHook, forwardFam)
			if !ok {
				t.Fatalf("raiseHook(%v, %v) returned !ok", forwardHook, forwardFam)
			}
			if got != tt.hook {
				t.Errorf("round trip: got %v, want %v", got, tt.hook)
			}
		})
	}
}

// VALIDATES: nil / out-of-range inputs do not panic.
func TestRaiseHookNil(t *testing.T) {
	if _, ok := raiseHook(nil, nftables.TableFamilyINet); ok {
		t.Error("raiseHook(nil) must return !ok")
	}
	// 99 is not a known netfilter hook.
	bogus := nftables.ChainHook(99)
	if _, ok := raiseHook(&bogus, nftables.TableFamilyINet); ok {
		t.Error("raiseHook(bogus) must return !ok")
	}
}

// VALIDATES: netdev family disambiguates ingress/egress from the
// overlapping INET hook numbers (NF_INET_PRE_ROUTING and NF_NETDEV_INGRESS
// are both 0; NF_INET_LOCAL_IN and NF_NETDEV_EGRESS are both 1).
// PREVENTS: a netdev-family ingress chain being reported as `prerouting`.
func TestRaiseHookNetdevDisambiguation(t *testing.T) {
	ingress := nftables.ChainHook(unix.NF_NETDEV_INGRESS)
	egress := nftables.ChainHook(unix.NF_NETDEV_EGRESS)

	if got, ok := raiseHook(&ingress, nftables.TableFamilyNetdev); !ok || got != firewall.HookIngress {
		t.Errorf("netdev 0 = %v (ok=%v), want HookIngress", got, ok)
	}
	if got, ok := raiseHook(&ingress, nftables.TableFamilyINet); !ok || got != firewall.HookPrerouting {
		t.Errorf("inet 0 = %v (ok=%v), want HookPrerouting", got, ok)
	}
	if got, ok := raiseHook(&egress, nftables.TableFamilyNetdev); !ok || got != firewall.HookEgress {
		t.Errorf("netdev 1 = %v (ok=%v), want HookEgress", got, ok)
	}
	if got, ok := raiseHook(&egress, nftables.TableFamilyINet); !ok || got != firewall.HookInput {
		t.Errorf("inet 1 = %v (ok=%v), want HookInput", got, ok)
	}
}

// VALIDATES: every chain policy, chain type, and set type round-trips.
func TestRaiseEnumsRoundTrip(t *testing.T) {
	policies := []firewall.Policy{firewall.PolicyAccept, firewall.PolicyDrop}
	for _, p := range policies {
		raw, err := lowerPolicy(p)
		if err != nil {
			t.Fatalf("lowerPolicy(%v): %v", p, err)
		}
		got, ok := raisePolicy(&raw)
		if !ok || got != p {
			t.Errorf("policy round trip: %v -> %v (ok=%v)", p, got, ok)
		}
	}
	types := []firewall.ChainType{firewall.ChainFilter, firewall.ChainNAT, firewall.ChainRoute}
	for _, ct := range types {
		raw, err := lowerChainType(ct)
		if err != nil {
			t.Fatalf("lowerChainType(%v): %v", ct, err)
		}
		got, ok := raiseChainType(raw)
		if !ok || got != ct {
			t.Errorf("chain type round trip: %v -> %v (ok=%v)", ct, got, ok)
		}
	}
	setTypes := []firewall.SetType{
		firewall.SetTypeIPv4, firewall.SetTypeIPv6, firewall.SetTypeEther,
		firewall.SetTypeInetService, firewall.SetTypeMark, firewall.SetTypeIfname,
		firewall.SetTypeIPv4Pair, firewall.SetTypeIPv6Pair,
	}
	for _, st := range setTypes {
		raw, err := lowerSetType(st)
		if err != nil {
			t.Fatalf("lowerSetType(%v): %v", st, err)
		}
		got, ok := raiseSetType(raw)
		if !ok || got != st {
			t.Errorf("set type round trip: %v -> %v (ok=%v)", st, got, ok)
		}
	}
}

// TestRaiseEnumsRejectUnknown keeps kernel values outside the model from
// becoming valid families, policies or chain types during readback.
func TestRaiseEnumsRejectUnknown(t *testing.T) {
	if got, err := raiseFamily(nftables.TableFamilyUnspecified); got != 0 || !errors.Is(err, errKernelTableFamilyIsUnspecified) {
		t.Fatalf("unspecified family = %v, %v; want zero and unspecified error", got, err)
	}
	got, err := raiseFamily(nftables.TableFamily(255))
	if err == nil {
		t.Fatal("unknown family must return an error")
	}
	if got != 0 {
		t.Fatalf("unknown family = %v; want zero", got)
	}
	if err.Error() != "unknown kernel table family 255" {
		t.Fatalf("unknown family error = %q", err)
	}
	policy := nftables.ChainPolicy(255)
	if got, ok := raisePolicy(&policy); got != 0 || ok {
		t.Fatalf("unknown policy = %v, %v; want zero, false", got, ok)
	}
	if got, ok := raisePolicy(nil); got != 0 || ok {
		t.Fatalf("absent policy = %v, %v; want zero, false", got, ok)
	}
	if got, ok := raiseChainType(nftables.ChainType("future")); got != 0 || ok {
		t.Fatalf("unknown chain type = %v, %v; want zero, false", got, ok)
	}
}

// VALIDATES: P0 -- set element keys decoded from the kernel match the
// string form the operator wrote into config, closing the round-trip.
// PREVENTS: `ze firewall show group blocked` emitting hex blobs or
// malformed values.
func TestEncodeDecodeSetElementRoundTrip(t *testing.T) {
	tests := []struct {
		typ firewall.SetType
		in  string
	}{
		{firewall.SetTypeIPv4, "10.0.0.5"},
		{firewall.SetTypeIPv6, "2001:db8::1"},
		{firewall.SetTypeInetService, "443"},
		{firewall.SetTypeMark, "0x10"},
		{firewall.SetTypeEther, "aa:bb:cc:dd:ee:ff"},
		{firewall.SetTypeIfname, "eth0"},
	}
	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			key, err := encodeSetElementKey(tt.typ, tt.in)
			if err != nil {
				t.Fatalf("encodeSetElementKey(%v, %q): %v", tt.typ, tt.in, err)
			}
			got := decodeSetElementKey(tt.typ, key)
			if got != tt.in {
				t.Errorf("round trip: %q -> %q", tt.in, got)
			}
		})
	}
}

// TestDecodeSetElementKeyMalformed preserves the exact hex display for a
// malformed known key and an unrecognized kernel datatype.
func TestDecodeSetElementKeyMalformed(t *testing.T) {
	for _, typ := range []firewall.SetType{firewall.SetTypeIPv4, 0, firewall.SetType(255)} {
		if got := decodeSetElementKey(typ, []byte{0x01}); got != "0x01" {
			t.Errorf("type %d: got %q, want hex fallback 0x01", typ, got)
		}
	}
}

// TestGroupPortRangeTraceAndReadback proves that a policy port-group carrying
// both single ports and ranges (including a range ending at 65535) lowers into
// half-open nftables interval elements without 65535 wrap-around, reads back
// to identical inclusive port/range strings (even with nft_rbtree's leading
// 0x0000 IntervalEnd sentinel and reversed order), and evaluates identically
// in offline firewall.EvaluatePacket trace.
//
// VALIDATES: spec-address-group-consumers-1-forwarding AC-8 and Data Flow 5.
// PREVENTS: named port-range sets wrapping at 65535 or disagreeing between
// kernel lowering, readback/show, and offline packet trace.
func TestGroupPortRangeTraceAndReadback(t *testing.T) {
	groups := policygroup.FromSection(map[string]any{
		"port-group": map[string]any{
			"web": map[string]any{
				"port": []any{"80", "443", "8080-8090", "60000-65535"},
			},
		},
	})
	const cfg = `{"firewall":{"table":{"edge":{"family":"inet","chain":{"input":{` +
		`"type":"filter","hook":"input","priority":"0","policy":"drop",` +
		`"term":{"allow-web":{"when":{"protocol":"tcp","destination-port":"@web"},"then":{"accept":""}}}}}}}}}`

	tables, err := firewall.ParseFirewallConfig(cfg, groups)
	if err != nil {
		t.Fatalf("ParseFirewallConfig: %v", err)
	}
	if len(tables) != 1 || len(tables[0].Sets) != 1 {
		t.Fatalf("got %d tables / sets, want 1 table with 1 set", len(tables))
	}
	set := tables[0].Sets[0]
	if set.Name != "pgp_web" {
		t.Fatalf("set.Name = %q, want pgp_web", set.Name)
	}
	if set.Type != firewall.SetTypeInetService {
		t.Fatalf("set.Type = %v, want inet-service", set.Type)
	}
	if set.Flags&firewall.SetFlagInterval == 0 {
		t.Fatalf("set.Flags = %v, want SetFlagInterval for ranged port group", set.Flags)
	}

	kt := &nftables.Table{Name: tables[0].Name, Family: nftables.TableFamilyINet}
	nftSet, loweredElems, err := lowerSet(kt, &set)
	if err != nil {
		t.Fatalf("lowerSet: %v", err)
	}
	if !nftSet.Interval {
		t.Fatalf("nftSet.Interval = false, want true")
	}

	// Verify lowered half-open boundaries: 80..81, 443..444, 8080..8091, 60000 (unclosed -> 65535).
	type bound struct {
		port uint16
		end  bool
	}
	wantBounds := []bound{
		{80, false}, {81, true},
		{443, false}, {444, true},
		{8080, false}, {8091, true},
		{60000, false},
	}
	if len(loweredElems) != len(wantBounds) {
		t.Fatalf("lowered elements = %d, want %d: %+v", len(loweredElems), len(wantBounds), loweredElems)
	}
	for i, wb := range wantBounds {
		gotPort := binary.BigEndian.Uint16(loweredElems[i].Key)
		if gotPort != wb.port || loweredElems[i].IntervalEnd != wb.end {
			t.Errorf("lowered[%d] = {%d, end=%v}, want {%d, end=%v}", i, gotPort, loweredElems[i].IntervalEnd, wb.port, wb.end)
		}
	}

	// Simulate kernel nft_rbtree readback: reversed order plus leading 0x0000 IntervalEnd sentinel.
	kernelElems := slices.Clone(loweredElems)
	slices.Reverse(kernelElems)
	kernelElems = append(kernelElems, nftables.SetElement{Key: []byte{0, 0}, IntervalEnd: true})

	raised := raisePortIntervalElements(kernelElems)
	wantValues := []string{"80", "443", "8080-8090", "60000-65535"}
	if len(raised) != len(wantValues) {
		t.Fatalf("raised elements = %+v, want %v", raised, wantValues)
	}
	for i, wv := range wantValues {
		if raised[i].Value != wv || raised[i].IntervalEnd {
			t.Errorf("raised[%d] = %+v, want {Value:%q IntervalEnd:false}", i, raised[i], wv)
		}
	}

	// Build a second table holding the raw half-open elements directly to verify
	// EvaluatePacket agrees across both inclusive and raw interval forms.
	rawSet := set
	rawSet.RawIntervals = true
	rawSet.Elements = make([]firewall.SetElement, len(loweredElems))
	for i, le := range loweredElems {
		rawSet.Elements[i] = firewall.SetElement{
			Value:       decodeSetElementKey(firewall.SetTypeInetService, le.Key),
			IntervalEnd: le.IntervalEnd,
		}
	}
	rawTable := tables[0]
	rawTable.Sets = []firewall.Set{rawSet}

	raisedTable := tables[0]
	raisedSet := set
	raisedSet.Elements = raised
	raisedTable.Sets = []firewall.Set{raisedSet}

	portChecks := []struct {
		port    uint16
		verdict string
	}{
		{79, "drop"},
		{80, "accept"},
		{81, "drop"},
		{443, "accept"},
		{8079, "drop"},
		{8080, "accept"},
		{8085, "accept"},
		{8090, "accept"},
		{8091, "drop"},
		{59999, "drop"},
		{60000, "accept"},
		{65535, "accept"},
	}
	for _, pc := range portChecks {
		q := firewall.TraceQuery{
			Table:           "edge",
			Chain:           "input",
			Protocol:        "tcp",
			SourceIP:        netip.MustParseAddr("192.0.2.1"),
			DestinationIP:   netip.MustParseAddr("192.0.2.2"),
			SourcePort:      50000,
			DestinationPort: pc.port,
		}
		for label, tbl := range map[string]firewall.Table{"inclusive": raisedTable, "raw": rawTable} {
			res, err := firewall.EvaluatePacket([]firewall.Table{tbl}, q)
			if err != nil {
				t.Fatalf("%s port %d: EvaluatePacket: %v", label, pc.port, err)
			}
			if res.Verdict != pc.verdict {
				t.Errorf("%s port %d: verdict = %q, want %q", label, pc.port, res.Verdict, pc.verdict)
			}
		}
	}
}

// VALIDATES: spec-firewall-dynamic-address-group AC-15 -- readback filters
// synthetic _ze_dyn_ helper chains so operator chain and term counts stay
// aligned 1:1 with LastApplied for AuditTables/checkFirewallDrift, recovers
// operator term names and counters from _ze_dyn_*_act without double-counting
// across converging goto branches, and decodes Set.Size, Set.Timeout, and
// per-element Expires from kernel set readback.
// PREVENTS: false drift alarms from synthetic helper chains, phantom helper
// chains in counters, or dropped Size/Timeout/Expires metadata on readback.
func TestDynamicAuditSyntheticHelperChainsClean(t *testing.T) {
	kt := &nftables.Table{Name: "ze_edge", Family: nftables.TableFamilyINet}
	pol := nftables.ChainPolicyAccept
	prio := nftables.ChainPriority(0)
	chains := []*nftables.Chain{
		{Name: "input", Table: kt, Hooknum: nftables.ChainHookInput, Priority: &prio, Type: nftables.ChainTypeFilter, Policy: &pol},
		{Name: "_ze_dyn_abc123_src", Table: kt},
		{Name: "_ze_dyn_abc123_dst", Table: kt},
		{Name: "_ze_dyn_abc123_act", Table: kt},
	}
	rulesByChain := map[string][]*nftables.Rule{
		"input": {
			{Table: kt, Chain: chains[0], UserData: nil, Exprs: []expr.Any{&expr.Verdict{Kind: expr.VerdictJump, Chain: "_ze_dyn_abc123_src"}}},
			{Table: kt, Chain: chains[0], UserData: []byte("plain"), Exprs: []expr.Any{&expr.Counter{Packets: 3, Bytes: 180}, &expr.Verdict{Kind: expr.VerdictAccept}}},
		},
		"_ze_dyn_abc123_src": {
			{Table: kt, Chain: chains[1], Exprs: []expr.Any{&expr.Verdict{Kind: expr.VerdictGoto, Chain: "_ze_dyn_abc123_dst"}}},
			{Table: kt, Chain: chains[1], Exprs: []expr.Any{&expr.Verdict{Kind: expr.VerdictGoto, Chain: "_ze_dyn_abc123_dst"}}},
		},
		"_ze_dyn_abc123_dst": {
			{Table: kt, Chain: chains[2], Exprs: []expr.Any{&expr.Verdict{Kind: expr.VerdictGoto, Chain: "_ze_dyn_abc123_act"}}},
			{Table: kt, Chain: chains[2], Exprs: []expr.Any{&expr.Verdict{Kind: expr.VerdictGoto, Chain: "_ze_dyn_abc123_act"}}},
		},
		"_ze_dyn_abc123_act": {
			{Table: kt, Chain: chains[3], UserData: nil, Exprs: []expr.Any{&expr.Dynset{SrcRegKey: 1, SetName: "pg4_recent", Operation: unix.NFT_DYNSET_OP_UPDATE}}},
			{Table: kt, Chain: chains[3], UserData: []byte("learn-mixed"), Exprs: []expr.Any{&expr.Counter{Packets: 5, Bytes: 320}, &expr.Verdict{Kind: expr.VerdictDrop}}},
		},
	}

	raisedChains := raiseTableChains(nftables.TableFamilyINet, chains, rulesByChain)
	if len(raisedChains) != 1 {
		t.Fatalf("len(raisedChains) = %d, want 1 (synthetic _ze_dyn_ helper chains filtered)", len(raisedChains))
	}
	if raisedChains[0].Name != "input" {
		t.Fatalf("raisedChains[0].Name = %q, want input", raisedChains[0].Name)
	}
	if len(raisedChains[0].Terms) != 2 {
		t.Fatalf("len(Terms) = %d, want 2", len(raisedChains[0].Terms))
	}
	if raisedChains[0].Terms[0].Name != "learn-mixed" || raisedChains[0].Terms[1].Name != "plain" {
		t.Fatalf("term names = [%q, %q], want [\"learn-mixed\", \"plain\"]",
			raisedChains[0].Terms[0].Name, raisedChains[0].Terms[1].Name)
	}

	counters := collectChainCounters(chains, rulesByChain)
	if len(counters) != 1 {
		t.Fatalf("len(counters) = %d, want 1 (no synthetic helper chains)", len(counters))
	}
	if counters[0].Chain != "input" || len(counters[0].Terms) != 2 {
		t.Fatalf("counters[0] = %+v, want chain input with 2 terms", counters[0])
	}
	if counters[0].Terms[0] != (firewall.TermCounter{Name: "learn-mixed", Packets: 5, Bytes: 320}) {
		t.Fatalf("term 0 counter = %+v, want {learn-mixed 5 320}", counters[0].Terms[0])
	}
	if counters[0].Terms[1] != (firewall.TermCounter{Name: "plain", Packets: 3, Bytes: 180}) {
		t.Fatalf("term 1 counter = %+v, want {plain 3 180}", counters[0].Terms[1])
	}

	ks := &nftables.Set{
		Name:       "pg4_recent",
		Table:      kt,
		KeyType:    nftables.TypeIPAddr,
		Dynamic:    true,
		HasTimeout: true,
		Size:       4096,
		Timeout:    60 * time.Second,
	}
	raisedSet := raiseKernelSet(ks, []nftables.SetElement{
		{Key: []byte{192, 0, 2, 10}, Timeout: 60 * time.Second, Expires: 42 * time.Second},
	})
	if raisedSet.Flags != firewall.SetFlagDynamic|firewall.SetFlagTimeout {
		t.Fatalf("Flags = %v, want Dynamic|Timeout", raisedSet.Flags)
	}
	if raisedSet.Size != 4096 || raisedSet.Timeout != 60 {
		t.Fatalf("Size/Timeout = (%d, %d), want (4096, 60)", raisedSet.Size, raisedSet.Timeout)
	}
	if len(raisedSet.Elements) != 1 {
		t.Fatalf("len(Elements) = %d, want 1", len(raisedSet.Elements))
	}
	if raisedSet.Elements[0].Value != "192.0.2.10" || raisedSet.Elements[0].Expires != 42*time.Second {
		t.Fatalf("elem[0] = %+v, want {Value:192.0.2.10 Expires:42s}", raisedSet.Elements[0])
	}
}

// VALIDATES: code-3 -- raiseTableChains collapses consecutive kernel rules
// sharing a non-empty UserData term name (such as IPv4/IPv6 rules lowered from
// one address-less family inet TProxy or SetDSCP term) into one raised
// firewall.Term so ListTables stays aligned 1:1 with LastApplied for
// AuditTables and checkFirewallDrift, while keeping unnamed foreign rules ("")
// and distinct or non-consecutive names separate.
// PREVENTS: false doctor-dataplane-drift / `show system drift` alarms on a
// healthy family inet table carrying address-less tproxy rules, or hiding
// out-of-band unnamed kernel rules.
func TestRaiseTableChainsCollapsesSplitTProxyRules(t *testing.T) {
	kt := &nftables.Table{Name: "ze_intercept", Family: nftables.TableFamilyINet}
	pol := nftables.ChainPolicyAccept
	prio := nftables.ChainPriority(-150)
	ch := &nftables.Chain{
		Name:     "prerouting",
		Table:    kt,
		Hooknum:  nftables.ChainHookPrerouting,
		Priority: &prio,
		Type:     nftables.ChainTypeFilter,
		Policy:   &pol,
	}
	rulesByChain := map[string][]*nftables.Rule{
		"prerouting": {
			{Table: kt, Chain: ch, UserData: []byte("existing")},
			{Table: kt, Chain: ch, UserData: []byte("redirect-to-proxy")},
			{Table: kt, Chain: ch, UserData: []byte("redirect-to-proxy")},
			{Table: kt, Chain: ch, UserData: nil},
			{Table: kt, Chain: ch, UserData: nil},
			{Table: kt, Chain: ch, UserData: []byte("redirect-v4-group")},
			{Table: kt, Chain: ch, UserData: []byte("redirect-to-proxy")},
		},
	}

	raised := raiseTableChains(nftables.TableFamilyINet, []*nftables.Chain{ch}, rulesByChain)
	if len(raised) != 1 {
		t.Fatalf("len(raised) = %d, want 1", len(raised))
	}
	gotNames := make([]string, len(raised[0].Terms))
	for i, term := range raised[0].Terms {
		gotNames[i] = term.Name
	}
	wantNames := []string{
		"existing",
		"redirect-to-proxy",
		"",
		"",
		"redirect-v4-group",
		"redirect-to-proxy",
	}
	if !slices.Equal(gotNames, wantNames) {
		t.Fatalf("raised term names = %q, want %q", gotNames, wantNames)
	}
}
