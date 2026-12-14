//go:build linux

package firewallnft

import (
	"encoding/binary"
	"errors"
	"net/netip"
	"slices"
	"testing"

	"github.com/google/nftables"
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
