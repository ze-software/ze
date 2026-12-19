//go:build linux

// Design: docs/architecture/firewall/README.md -- nftables FIB route-type expression lowering
// Related: lower_linux.go -- lowerFIBTypeMatch, fibTypeRTNs, fibTypeSetElements
// Related: lower_local_test.go -- MatchDestinationLocal lowering unit test

package firewallnft

import (
	"bytes"
	"encoding/binary"
	"errors"
	"reflect"
	"slices"
	"testing"

	"github.com/google/nftables"
	"github.com/google/nftables/expr"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/component/firewall"
)

func nativeUint32Bytes(v uint32) []byte {
	out := make([]byte, 4)
	binary.NativeEndian.PutUint32(out, v)
	return out
}

// VALIDATES: spec-tproxy-intercept-4 AC-3 -- every single-type MatchFIBType
// across all 8 RTN_* route types, both FIBSideSrc and FIBSideDst, and both
// normal (CmpOpEq) and inverted (CmpOpNeq) modes lowers to expr.Fib with
// ResultADDRTYPE and a 4-byte host-order uint32 expr.Cmp.
// PREVENTS: wrong byte width (1-byte), wrong byte order (big-endian on LE),
// swapped saddr/daddr flags, or broken single-type invert semantics.
func TestLowerFIBTypeMatchSingleTypes(t *testing.T) {
	routeTypes := []struct {
		name string
		bit  firewall.FIBTypeMask
		rtn  uint32
	}{
		{"local", firewall.FIBTypeLocal, unix.RTN_LOCAL},
		{"unicast", firewall.FIBTypeUnicast, unix.RTN_UNICAST},
		{"broadcast", firewall.FIBTypeBroadcast, unix.RTN_BROADCAST},
		{"multicast", firewall.FIBTypeMulticast, unix.RTN_MULTICAST},
		{"anycast", firewall.FIBTypeAnycast, unix.RTN_ANYCAST},
		{"blackhole", firewall.FIBTypeBlackhole, unix.RTN_BLACKHOLE},
		{"unreachable", firewall.FIBTypeUnreachable, unix.RTN_UNREACHABLE},
		{"prohibit", firewall.FIBTypeProhibit, unix.RTN_PROHIBIT},
	}

	sides := []struct {
		name      string
		side      firewall.FIBSide
		flagSADDR bool
		flagDADDR bool
	}{
		{"src", firewall.FIBSideSrc, true, false},
		{"dst", firewall.FIBSideDst, false, true},
	}

	for _, rt := range routeTypes {
		for _, sd := range sides {
			for _, invert := range []bool{false, true} {
				wantOp := expr.CmpOpEq
				if invert {
					wantOp = expr.CmpOpNeq
				}
				match := firewall.MatchFIBType{
					Side:   sd.side,
					Types:  rt.bit,
					Invert: invert,
				}
				got, err := lowerMatch(nil, match)
				if err != nil {
					t.Fatalf("lowerMatch(%s/%s/invert=%t): %v", rt.name, sd.name, invert, err)
				}
				want := []expr.Any{
					&expr.Fib{
						Register:       1,
						FlagSADDR:      sd.flagSADDR,
						FlagDADDR:      sd.flagDADDR,
						ResultADDRTYPE: true,
					},
					&expr.Cmp{
						Op:       wantOp,
						Register: 1,
						Data:     nativeUint32Bytes(rt.rtn),
					},
				}
				if rt.bit&firewall.FIBTypeIPv6Only != 0 {
					want = append([]expr.Any{
						&expr.Meta{Key: expr.MetaKeyNFPROTO, Register: 1},
						&expr.Cmp{Op: expr.CmpOpEq, Register: 1, Data: []byte{unix.NFPROTO_IPV6}},
					}, want...)
				}
				if !reflect.DeepEqual(got, want) {
					t.Fatalf("lowerMatch(%s/%s/invert=%t) = %#v, want %#v", rt.name, sd.name, invert, got, want)
				}
			}
		}
	}
}

// VALIDATES: spec-tproxy-intercept-4 AC-3 -- multi-type MatchFIBType lowers to
// expr.Fib followed by expr.Lookup into a registered anonymous constant set
// carrying 4-byte native-endian uint32 unix.RTN_* keys in canonical order, with
// Invert propagated to Lookup.Invert.
// PREVENTS: multi-type FIB matches dropping route types, omitting set
// registration, encoding wrong key width/endianness, or losing invert.
func TestLowerFIBTypeMatchMultiTypeAnonymousSet(t *testing.T) {
	allRTNs := fibTypeRTNs(firewall.FIBTypeAll)
	wantAllRTNs := []uint32{
		unix.RTN_LOCAL,
		unix.RTN_UNICAST,
		unix.RTN_BROADCAST,
		unix.RTN_MULTICAST,
		unix.RTN_ANYCAST,
		unix.RTN_BLACKHOLE,
		unix.RTN_UNREACHABLE,
		unix.RTN_PROHIBIT,
	}
	if !slices.Equal(allRTNs, wantAllRTNs) {
		t.Fatalf("fibTypeRTNs(FIBTypeAll) = %v, want %v", allRTNs, wantAllRTNs)
	}
	elems := fibTypeSetElements(allRTNs)
	if len(elems) != len(wantAllRTNs) {
		t.Fatalf("len(fibTypeSetElements) = %d, want %d", len(elems), len(wantAllRTNs))
	}
	for i, rtn := range wantAllRTNs {
		wantKey := nativeUint32Bytes(rtn)
		if !bytes.Equal(elems[i].Key, wantKey) {
			t.Errorf("element %d key = %x, want 4-byte native-endian %x (rtn=%d)", i, elems[i].Key, wantKey, rtn)
		}
		if elems[i].IntervalEnd {
			t.Errorf("element %d unexpectedly marked IntervalEnd", i)
		}
	}

	cases := []struct {
		name      string
		family    nftables.TableFamily
		match     firewall.MatchFIBType
		flagSADDR bool
		flagDADDR bool
	}{
		{
			name:   "inet dst local+broadcast+multicast normal",
			family: nftables.TableFamilyINet,
			match: firewall.MatchFIBType{
				Side:   firewall.FIBSideDst,
				Types:  firewall.FIBTypeLocal | firewall.FIBTypeBroadcast | firewall.FIBTypeMulticast,
				Invert: false,
			},
			flagDADDR: true,
		},
		{
			name:   "inet dst local+broadcast+multicast inverted",
			family: nftables.TableFamilyINet,
			match: firewall.MatchFIBType{
				Side:   firewall.FIBSideDst,
				Types:  firewall.FIBTypeLocal | firewall.FIBTypeBroadcast | firewall.FIBTypeMulticast,
				Invert: true,
			},
			flagDADDR: true,
		},
		{
			name:   "ip6 src blackhole+unreachable+prohibit normal",
			family: nftables.TableFamilyIPv6,
			match: firewall.MatchFIBType{
				Side:   firewall.FIBSideSrc,
				Types:  firewall.FIBTypeBlackhole | firewall.FIBTypeUnreachable | firewall.FIBTypeProhibit,
				Invert: false,
			},
			flagSADDR: true,
		},
		{
			name:   "ip6 src all 8 types inverted",
			family: nftables.TableFamilyIPv6,
			match: firewall.MatchFIBType{
				Side:   firewall.FIBSideSrc,
				Types:  firewall.FIBTypeAll,
				Invert: true,
			},
			flagSADDR: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			conn, err := nftables.New()
			if err != nil {
				t.Fatalf("nftables.New: %v", err)
			}
			table := &nftables.Table{Name: "ze_fib_test", Family: tc.family}
			ctx := &lowerCtx{conn: conn, table: table, sets: map[string]*nftables.Set{}}

			exprs := lowerTermOneRule(t, ctx, &firewall.Term{
				Name:    "fib-multi",
				Matches: []firewall.Match{tc.match},
			})
			if len(exprs) != 2 {
				t.Fatalf("len(exprs) = %d, want 2 (Fib + Lookup): %#v", len(exprs), exprs)
			}
			fibExpr, ok := exprs[0].(*expr.Fib)
			if !ok {
				t.Fatalf("exprs[0] = %T, want *expr.Fib", exprs[0])
			}
			wantFib := &expr.Fib{
				Register:       1,
				FlagSADDR:      tc.flagSADDR,
				FlagDADDR:      tc.flagDADDR,
				ResultADDRTYPE: true,
			}
			if !reflect.DeepEqual(fibExpr, wantFib) {
				t.Fatalf("exprs[0] = %#v, want %#v", fibExpr, wantFib)
			}
			lookup, ok := exprs[1].(*expr.Lookup)
			if !ok {
				t.Fatalf("exprs[1] = %T, want *expr.Lookup", exprs[1])
			}
			if lookup.SourceRegister != 1 {
				t.Errorf("Lookup.SourceRegister = %d, want 1", lookup.SourceRegister)
			}
			if lookup.SetID == 0 {
				t.Error("Lookup.SetID = 0, want non-zero anonymous set ID")
			}
			if lookup.SetName != "__set%d" {
				t.Errorf("Lookup.SetName = %q, want %q", lookup.SetName, "__set%d")
			}
			if lookup.Invert != tc.match.Invert {
				t.Errorf("Lookup.Invert = %t, want %t", lookup.Invert, tc.match.Invert)
			}
		})
	}
}

// VALIDATES: spec-tproxy-intercept-4 AC-2, AC-3 -- lowerFIBTypeMatch refuses
// invalid sides, empty or unknown route-type masks, and multi-type matches when
// no lowering table context is supplied.
// PREVENTS: unvalidated or zero-valued MatchFIBType lowering into a degenerate
// expression or silently truncating multi-type lookups.
func TestLowerFIBTypeMatchRefusals(t *testing.T) {
	conn, err := nftables.New()
	if err != nil {
		t.Fatalf("nftables.New: %v", err)
	}
	table := &nftables.Table{Name: "ze_fib_test", Family: nftables.TableFamilyINet}
	fullCtx := &lowerCtx{conn: conn, table: table}

	if _, err := lowerMatch(fullCtx, firewall.MatchFIBType{Side: firewall.FIBSideUnspecified, Types: firewall.FIBTypeLocal}); !errors.Is(err, errFIBMatchSideUnspecified) {
		t.Errorf("unspecified side err = %v, want %v", err, errFIBMatchSideUnspecified)
	}
	if _, err := lowerMatch(fullCtx, firewall.MatchFIBType{Side: firewall.FIBSide(99), Types: firewall.FIBTypeLocal}); err == nil {
		t.Error("unknown side was lowered, want error")
	}
	if _, err := lowerMatch(fullCtx, firewall.MatchFIBType{Side: firewall.FIBSideDst, Types: 0}); !errors.Is(err, errFIBMatchEmptyTypes) {
		t.Errorf("empty types err = %v, want %v", err, errFIBMatchEmptyTypes)
	}
	if _, err := lowerMatch(fullCtx, firewall.MatchFIBType{Side: firewall.FIBSideDst, Types: firewall.FIBTypeMask(1 << 15)}); !errors.Is(err, errFIBMatchUnknownTypes) {
		t.Errorf("unknown types bit err = %v, want %v", err, errFIBMatchUnknownTypes)
	}

	multi := firewall.MatchFIBType{Side: firewall.FIBSideDst, Types: firewall.FIBTypeLocal | firewall.FIBTypeUnicast}
	for _, badCtx := range []*lowerCtx{nil, {table: table}, {conn: conn}} {
		if _, err := lowerMatch(badCtx, multi); !errors.Is(err, errMultiFIBTypeMatchRequiresA) {
			t.Errorf("multi-type with ctx=%#v err = %v, want %v", badCtx, err, errMultiFIBTypeMatchRequiresA)
		}
	}
}

// VALIDATES: spec-tproxy-intercept-4 AC-3 -- IPv6-only FIB discard types
// (blackhole, unreachable, prohibit) emit a leading `meta nfproto ipv6` guard
// in family inet (including when restricted via protocol icmpv6 or icmpv6-type,
// which only emit `meta l4proto == 58`), emit no redundant guard in family ip6,
// and deduplicate when the rule already carries an IPv6 nfproto guard.
// PREVENTS: crafted IPv4 packets with IP protocol 58 bypassing the IPv6-only
// restriction and hitting nft_fib4_eval_type, where Linux never reports
// blackhole/unreachable/prohibit (silently dropping matches or falsely
// matching under invert true).
func TestLowerFIBTypeMatchIPv6OnlyNFProtoGuard(t *testing.T) {
	conn, err := nftables.New()
	if err != nil {
		t.Fatalf("nftables.New: %v", err)
	}
	inetCtx := &lowerCtx{
		conn:  conn,
		table: &nftables.Table{Name: "ze_fib_inet", Family: nftables.TableFamilyINet},
		sets:  map[string]*nftables.Set{},
	}
	ip6Ctx := &lowerCtx{
		conn:  conn,
		table: &nftables.Table{Name: "ze_fib_ip6", Family: nftables.TableFamilyIPv6},
		sets:  map[string]*nftables.Set{},
	}

	singleDiscard := firewall.MatchFIBType{
		Side:   firewall.FIBSideSrc,
		Types:  firewall.FIBTypeBlackhole,
		Invert: true,
	}
	multiDiscard := firewall.MatchFIBType{
		Side:   firewall.FIBSideSrc,
		Types:  firewall.FIBTypeBlackhole | firewall.FIBTypeUnreachable | firewall.FIBTypeProhibit,
		Invert: false,
	}

	// Family ip6 needs no nfproto guard (2 expressions: Fib + Cmp/Lookup).
	for _, m := range []firewall.MatchFIBType{singleDiscard, multiDiscard} {
		got, err := lowerMatch(ip6Ctx, m)
		if err != nil {
			t.Fatalf("lowerMatch(ip6, %+v): %v", m, err)
		}
		if len(got) != 2 {
			t.Fatalf("ip6 len(exprs) = %d, want 2: %#v", len(got), got)
		}
		if _, ok := got[0].(*expr.Fib); !ok {
			t.Fatalf("ip6 exprs[0] = %T, want *expr.Fib", got[0])
		}
	}

	// Family inet with icmpv6 protocol/type restriction must still carry
	// `meta nfproto == ipv6` ahead of expr.Fib for both single and multi-type.
	for _, tc := range []struct {
		name  string
		match firewall.MatchFIBType
	}{
		{"single blackhole inverted", singleDiscard},
		{"multi blackhole+unreachable+prohibit", multiDiscard},
	} {
		t.Run(tc.name, func(t *testing.T) {
			exprs := lowerTermOneRule(t, inetCtx, &firewall.Term{
				Name: "icmpv6-fib-discard",
				Matches: []firewall.Match{
					firewall.MatchProtocol{Protocol: "icmpv6"},
					tc.match,
				},
			})
			// meta l4proto == 58 (2) + meta nfproto == ipv6 (2) + Fib + Cmp/Lookup (2) = 6
			if len(exprs) != 6 {
				t.Fatalf("len(exprs) = %d, want 6: %#v", len(exprs), exprs)
			}
			meta, ok := exprs[2].(*expr.Meta)
			if !ok || meta.Key != expr.MetaKeyNFPROTO {
				t.Fatalf("exprs[2] = %#v, want *expr.Meta{Key: MetaKeyNFPROTO}", exprs[2])
			}
			cmp, ok := exprs[3].(*expr.Cmp)
			if !ok || cmp.Op != expr.CmpOpEq || !bytes.Equal(cmp.Data, []byte{unix.NFPROTO_IPV6}) {
				t.Fatalf("exprs[3] = %#v, want CmpEq NFPROTO_IPV6", exprs[3])
			}
			if _, ok := exprs[4].(*expr.Fib); !ok {
				t.Fatalf("exprs[4] = %T, want *expr.Fib", exprs[4])
			}
		})
	}

	// When the term is already family-pinned (NFProto == FamilyIP6),
	// stripLeadingNFProtoGuard must deduplicate the guard so only one
	// `meta nfproto == ipv6` appears in the lowered rule.
	pinned := lowerTermOneRule(t, inetCtx, &firewall.Term{
		Name:    "pinned-ipv6-fib-discard",
		NFProto: firewall.FamilyIP6,
		Matches: []firewall.Match{multiDiscard},
	})
	if len(pinned) != 4 {
		t.Fatalf("pinned inet len(exprs) = %d, want 4 (1 nfproto guard + Fib + Lookup): %#v", len(pinned), pinned)
	}
	if _, ok := pinned[2].(*expr.Fib); !ok {
		t.Fatalf("pinned exprs[2] = %T, want *expr.Fib", pinned[2])
	}
}
