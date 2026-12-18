// Design: docs/architecture/firewall/README.md -- PIPAPO concatenated pair and external set lowering tests
// Related: lower_linux.go -- PIPAPO set/lookup lowering
// Related: backend_linux.go -- stateful external set preservation
// Related: readback_linux.go -- concatenated pair set and rule readback

//go:build linux

package firewallnft

import (
	"bytes"
	"errors"
	"net/netip"
	"slices"
	"testing"
	"time"

	"github.com/google/nftables"
	"github.com/google/nftables/expr"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/component/firewall"
	"github.com/ze-software/ze/internal/core/opererr"
)

// VALIDATES: spec-tproxy-intercept-3 AC-1, AC-2 -- PIPAPO concatenated
// interval set creation (SetTypeIPv4Pair / SetTypeIPv6Pair, Concatenation: true,
// Constant: false, inclusive [Key, KeyEnd] with IntervalEnd: false), pair
// lookup register packing (NFT_REG32_00/01 for IPv4, NFT_REG_1/2 for IPv6,
// Invert flag, family inet NFPROTO guards), SetFlagExternal lowering
// (Constant: false, Dynamic: false, Interval/Timeout/Size), stateful
// preservation and incompatible external set refusal, and readback_linux.go
// round-trip decoding.
// PREVENTS: double-NFTA_SET_DESC from Constant: true on concatenated sets,
// 16-byte register padding bugs on IPv4 pairs, half-open IntervalEnd framing on
// PIPAPO sets, silent wiping of incompatible pre-existing external sets, or
// readback drift on pair sets and pair lookup rules.
func TestLowerPIPAPOAndExternalSets(t *testing.T) {
	t.Run("lower IPv4 pair PIPAPO set and inclusive elements", func(t *testing.T) {
		kt := &nftables.Table{Name: "ze_intercept", Family: nftables.TableFamilyINet}
		src1 := netip.MustParsePrefix("192.0.2.0/24")
		dst1 := netip.MustParsePrefix("198.51.100.0/24")
		src2 := netip.MustParsePrefix("10.0.0.1/32")
		dst2 := netip.MustParsePrefix("203.0.113.5/32")
		s := firewall.Set{
			Name:  "pg2v4_pairs",
			Type:  firewall.SetTypeIPv4Pair,
			Flags: firewall.SetFlagInterval,
			PairElements: []firewall.SetElementPair{
				{Src: src1, Dst: dst1},
				{Src: src2, Dst: dst2},
			},
		}

		nftSet, elems, err := lowerSet(kt, &s)
		if err != nil {
			t.Fatalf("lowerSet(IPv4Pair): %v", err)
		}
		wantKT := nftables.MustConcatSetType(nftables.TypeIPAddr, nftables.TypeIPAddr)
		if nftSet.KeyType.Name != wantKT.Name || nftSet.KeyType.Bytes != 8 {
			t.Fatalf("KeyType = {%q, %d}, want {%q, 8}", nftSet.KeyType.Name, nftSet.KeyType.Bytes, wantKT.Name)
		}
		if !nftSet.Concatenation {
			t.Fatal("Concatenation = false, want true")
		}
		if !nftSet.Interval {
			t.Fatal("Interval = false, want true")
		}
		if nftSet.Constant {
			t.Fatal("Constant = true, want false (avoids double NFTA_SET_DESC)")
		}
		if nftSet.Dynamic {
			t.Fatal("Dynamic = true, want false")
		}

		if len(elems) != 2 {
			t.Fatalf("len(elems) = %d, want 2 inclusive PIPAPO elements", len(elems))
		}
		wantKey0 := []byte{192, 0, 2, 0, 198, 51, 100, 0}
		wantEnd0 := []byte{192, 0, 2, 255, 198, 51, 100, 255}
		if !bytes.Equal(elems[0].Key, wantKey0) || !bytes.Equal(elems[0].KeyEnd, wantEnd0) || elems[0].IntervalEnd {
			t.Fatalf("elem[0] = {Key:%x KeyEnd:%x IntervalEnd:%v}, want {Key:%x KeyEnd:%x IntervalEnd:false}",
				elems[0].Key, elems[0].KeyEnd, elems[0].IntervalEnd, wantKey0, wantEnd0)
		}
		wantKey1 := []byte{10, 0, 0, 1, 203, 0, 113, 5}
		if !bytes.Equal(elems[1].Key, wantKey1) || !bytes.Equal(elems[1].KeyEnd, wantKey1) || elems[1].IntervalEnd {
			t.Fatalf("elem[1] = {Key:%x KeyEnd:%x IntervalEnd:%v}, want {Key:%x KeyEnd:%x IntervalEnd:false}",
				elems[1].Key, elems[1].KeyEnd, elems[1].IntervalEnd, wantKey1, wantKey1)
		}

		// Refuses Constant flag on concatenated set.
		badConst := s
		badConst.Flags |= firewall.SetFlagConstant
		if _, _, err := lowerSet(kt, &badConst); err == nil {
			t.Fatal("lowerSet accepted SetFlagConstant on SetTypeIPv4Pair")
		}
	})

	t.Run("lower IPv6 pair PIPAPO set and inclusive elements", func(t *testing.T) {
		kt := &nftables.Table{Name: "ze_intercept", Family: nftables.TableFamilyINet}
		src := netip.MustParsePrefix("2001:db8:1::/48")
		dst := netip.MustParsePrefix("2001:db8:2::/48")
		s := firewall.Set{
			Name:  "pg2v6_pairs",
			Type:  firewall.SetTypeIPv6Pair,
			Flags: firewall.SetFlagInterval,
			PairElements: []firewall.SetElementPair{
				{Src: src, Dst: dst},
			},
		}

		nftSet, elems, err := lowerSet(kt, &s)
		if err != nil {
			t.Fatalf("lowerSet(IPv6Pair): %v", err)
		}
		wantKT := nftables.MustConcatSetType(nftables.TypeIP6Addr, nftables.TypeIP6Addr)
		if nftSet.KeyType.Name != wantKT.Name || nftSet.KeyType.Bytes != 32 {
			t.Fatalf("KeyType = {%q, %d}, want {%q, 32}", nftSet.KeyType.Name, nftSet.KeyType.Bytes, wantKT.Name)
		}
		if !nftSet.Concatenation || !nftSet.Interval || nftSet.Constant || nftSet.Dynamic {
			t.Fatalf("flags = {Concat:%v Interval:%v Constant:%v Dynamic:%v}, want {true true false false}",
				nftSet.Concatenation, nftSet.Interval, nftSet.Constant, nftSet.Dynamic)
		}
		if len(elems) != 1 {
			t.Fatalf("len(elems) = %d, want 1", len(elems))
		}
		wantKey := concatAddrBytes(netip.MustParseAddr("2001:db8:1::"), netip.MustParseAddr("2001:db8:2::"))
		wantEnd := concatAddrBytes(
			netip.MustParseAddr("2001:db8:1:ffff:ffff:ffff:ffff:ffff"),
			netip.MustParseAddr("2001:db8:2:ffff:ffff:ffff:ffff:ffff"),
		)
		if !bytes.Equal(elems[0].Key, wantKey) || !bytes.Equal(elems[0].KeyEnd, wantEnd) || elems[0].IntervalEnd {
			t.Fatalf("IPv6 elem[0] mismatch: Key=%x KeyEnd=%x IntervalEnd=%v", elems[0].Key, elems[0].KeyEnd, elems[0].IntervalEnd)
		}
	})

	t.Run("lower IPv4 pair lookup registers and invert", func(t *testing.T) {
		inetTable := &nftables.Table{Name: "ze_intercept", Family: nftables.TableFamilyINet}
		v4Set := &nftables.Set{
			Table:         inetTable,
			ID:            7,
			Name:          "pg2v4_pairs",
			KeyType:       nftables.MustConcatSetType(nftables.TypeIPAddr, nftables.TypeIPAddr),
			Concatenation: true,
			Interval:      true,
		}
		ctx := &lowerCtx{
			table: inetTable,
			sets:  map[string]*nftables.Set{v4Set.Name: v4Set},
		}

		for _, invert := range []bool{false, true} {
			exprs, err := lowerMatch(ctx, firewall.MatchInSet{
				SetName:    v4Set.Name,
				MatchField: firewall.SetFieldSrcDstAddr,
				Invert:     invert,
			})
			if err != nil {
				t.Fatalf("lowerMatch(invert=%v): %v", invert, err)
			}
			// inet table: Meta(NFPROTO) + Cmp(IPV4) + Payload(REG32_00) + Payload(REG32_01) + Lookup(REG32_00)
			if len(exprs) != 5 {
				t.Fatalf("len(exprs) = %d, want 5: %#v", len(exprs), exprs)
			}
			meta, ok := exprs[0].(*expr.Meta)
			if !ok || meta.Key != expr.MetaKeyNFPROTO {
				t.Fatalf("exprs[0] = %#v, want Meta(NFPROTO)", exprs[0])
			}
			cmpE, ok := exprs[1].(*expr.Cmp)
			if !ok || !bytes.Equal(cmpE.Data, []byte{unix.NFPROTO_IPV4}) {
				t.Fatalf("exprs[1] = %#v, want Cmp(NFPROTO_IPV4)", exprs[1])
			}
			p1, ok := exprs[2].(*expr.Payload)
			if !ok || p1.DestRegister != unix.NFT_REG32_00 || p1.Base != expr.PayloadBaseNetworkHeader || p1.Offset != 12 || p1.Len != 4 {
				t.Fatalf("exprs[2] = %#v, want Payload(REG32_00, NH, 12, 4)", exprs[2])
			}
			p2, ok := exprs[3].(*expr.Payload)
			if !ok || p2.DestRegister != unix.NFT_REG32_01 || p2.Base != expr.PayloadBaseNetworkHeader || p2.Offset != 16 || p2.Len != 4 {
				t.Fatalf("exprs[3] = %#v, want Payload(REG32_01, NH, 16, 4)", exprs[3])
			}
			lk, ok := exprs[4].(*expr.Lookup)
			if !ok || lk.SourceRegister != unix.NFT_REG32_00 || lk.SetName != v4Set.Name || lk.SetID != v4Set.ID || lk.Invert != invert {
				t.Fatalf("exprs[4] = %#v, want Lookup(REG32_00, %s, ID=%d, Invert=%v)", exprs[4], v4Set.Name, v4Set.ID, invert)
			}
		}

		// Term with IPv4 pair match + TProxy pins to single IPv4 rule (no family split).
		rules, err := lowerTerm(ctx, &firewall.Term{
			Name: "tproxy-pairs",
			Matches: []firewall.Match{
				firewall.MatchProtocol{Protocol: "tcp"},
				firewall.MatchInSet{SetName: v4Set.Name, MatchField: firewall.SetFieldSrcDstAddr},
			},
			Actions: []firewall.Action{firewall.TProxy{Port: 12345}, firewall.Accept{}},
		})
		if err != nil {
			t.Fatalf("lowerTerm(v4 pair + tproxy): %v", err)
		}
		if len(rules) != 1 {
			t.Fatalf("len(rules) = %d, want 1 (pinned to IPv4 by pair set)", len(rules))
		}
	})

	t.Run("lower IPv6 pair lookup registers and invert", func(t *testing.T) {
		inetTable := &nftables.Table{Name: "ze_intercept", Family: nftables.TableFamilyINet}
		v6Set := &nftables.Set{
			Table:         inetTable,
			ID:            9,
			Name:          "pg2v6_pairs",
			KeyType:       nftables.MustConcatSetType(nftables.TypeIP6Addr, nftables.TypeIP6Addr),
			Concatenation: true,
			Interval:      true,
		}
		ctx := &lowerCtx{
			table: inetTable,
			sets:  map[string]*nftables.Set{v6Set.Name: v6Set},
		}

		for _, invert := range []bool{false, true} {
			exprs, err := lowerMatch(ctx, firewall.MatchInSet{
				SetName:    v6Set.Name,
				MatchField: firewall.SetFieldSrcDstAddr,
				Invert:     invert,
			})
			if err != nil {
				t.Fatalf("lowerMatch(invert=%v): %v", invert, err)
			}
			if len(exprs) != 5 {
				t.Fatalf("len(exprs) = %d, want 5: %#v", len(exprs), exprs)
			}
			cmpE, ok := exprs[1].(*expr.Cmp)
			if !ok || !bytes.Equal(cmpE.Data, []byte{unix.NFPROTO_IPV6}) {
				t.Fatalf("exprs[1] = %#v, want Cmp(NFPROTO_IPV6)", exprs[1])
			}
			p1, ok := exprs[2].(*expr.Payload)
			if !ok || p1.DestRegister != unix.NFT_REG_1 || p1.Base != expr.PayloadBaseNetworkHeader || p1.Offset != 8 || p1.Len != 16 {
				t.Fatalf("exprs[2] = %#v, want Payload(REG_1, NH, 8, 16)", exprs[2])
			}
			p2, ok := exprs[3].(*expr.Payload)
			if !ok || p2.DestRegister != unix.NFT_REG_2 || p2.Base != expr.PayloadBaseNetworkHeader || p2.Offset != 24 || p2.Len != 16 {
				t.Fatalf("exprs[3] = %#v, want Payload(REG_2, NH, 24, 16)", exprs[3])
			}
			lk, ok := exprs[4].(*expr.Lookup)
			if !ok || lk.SourceRegister != unix.NFT_REG_1 || lk.SetName != v6Set.Name || lk.SetID != v6Set.ID || lk.Invert != invert {
				t.Fatalf("exprs[4] = %#v, want Lookup(REG_1, %s, ID=%d, Invert=%v)", exprs[4], v6Set.Name, v6Set.ID, invert)
			}
		}

		// Family ip6 table omits leading NFPROTO guard.
		ip6Table := &nftables.Table{Name: "ze_v6", Family: nftables.TableFamilyIPv6}
		ip6Ctx := &lowerCtx{
			table: ip6Table,
			sets:  map[string]*nftables.Set{v6Set.Name: v6Set},
		}
		exprs, err := lowerMatch(ip6Ctx, firewall.MatchInSet{
			SetName:    v6Set.Name,
			MatchField: firewall.SetFieldSrcDstAddr,
		})
		if err != nil {
			t.Fatalf("lowerMatch(ip6): %v", err)
		}
		if len(exprs) != 3 {
			t.Fatalf("len(exprs) in ip6 = %d, want 3 (no NFPROTO guard)", len(exprs))
		}
	})

	t.Run("lower SetFlagExternal unary and pair sets", func(t *testing.T) {
		kt := &nftables.Table{Name: "ze_edge", Family: nftables.TableFamilyINet}
		cases := []struct {
			name         string
			set          firewall.Set
			wantConcat   bool
			wantInterval bool
			wantTimeout  time.Duration
			wantSize     uint32
		}{
			{
				name: "external unary v4 interval with size and timeout",
				set: firewall.Set{
					Name:    "pg4_bypass",
					Type:    firewall.SetTypeIPv4,
					Flags:   firewall.SetFlagExternal | firewall.SetFlagInterval | firewall.SetFlagTimeout,
					Size:    65536,
					Timeout: 300,
				},
				wantConcat:   false,
				wantInterval: true,
				wantTimeout:  300 * time.Second,
				wantSize:     65536,
			},
			{
				name: "external unary v6 non-interval no timeout",
				set: firewall.Set{
					Name:  "pg6_exact",
					Type:  firewall.SetTypeIPv6,
					Flags: firewall.SetFlagExternal,
					Size:  1024,
				},
				wantConcat:   false,
				wantInterval: false,
				wantTimeout:  0,
				wantSize:     1024,
			},
			{
				name: "external pair v4 interval",
				set: firewall.Set{
					Name:    "pg2v4_extpairs",
					Type:    firewall.SetTypeIPv4Pair,
					Flags:   firewall.SetFlagExternal | firewall.SetFlagInterval | firewall.SetFlagTimeout,
					Size:    4096,
					Timeout: 120,
				},
				wantConcat:   true,
				wantInterval: true,
				wantTimeout:  120 * time.Second,
				wantSize:     4096,
			},
			{
				name: "external pair v6 non-interval",
				set: firewall.Set{
					Name:  "pg2v6_extpairs",
					Type:  firewall.SetTypeIPv6Pair,
					Flags: firewall.SetFlagExternal,
				},
				wantConcat:   true,
				wantInterval: false,
				wantTimeout:  0,
				wantSize:     0,
			},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				nftSet, elems, err := lowerSet(kt, &tc.set)
				if err != nil {
					t.Fatalf("lowerSet: %v", err)
				}
				if len(elems) != 0 {
					t.Fatalf("external set lowered with %d initial elements, want 0", len(elems))
				}
				if nftSet.Constant {
					t.Fatal("external set Constant = true, want false")
				}
				if nftSet.Dynamic {
					t.Fatal("external set Dynamic = true, want false (populated via netlink, not dynset)")
				}
				if nftSet.Concatenation != tc.wantConcat {
					t.Errorf("Concatenation = %v, want %v", nftSet.Concatenation, tc.wantConcat)
				}
				if nftSet.Interval != tc.wantInterval {
					t.Errorf("Interval = %v, want %v", nftSet.Interval, tc.wantInterval)
				}
				if nftSet.HasTimeout != (tc.wantTimeout > 0) || nftSet.Timeout != tc.wantTimeout {
					t.Errorf("HasTimeout/Timeout = (%v, %v), want (%v, %v)", nftSet.HasTimeout, nftSet.Timeout, tc.wantTimeout > 0, tc.wantTimeout)
				}
				if nftSet.Size != tc.wantSize {
					t.Errorf("Size = %d, want %d", nftSet.Size, tc.wantSize)
				}
			})
		}

		// Refuses Constant or Dynamic combined with External.
		for _, badFlags := range []firewall.SetFlags{
			firewall.SetFlagExternal | firewall.SetFlagConstant,
			firewall.SetFlagExternal | firewall.SetFlagDynamic,
		} {
			_, _, err := lowerSet(kt, &firewall.Set{Name: "pg4_bad", Type: firewall.SetTypeIPv4, Flags: badFlags})
			if err == nil {
				t.Fatalf("lowerSet accepted invalid external flags %v", badFlags)
			}
		}
	})

	t.Run("stateful preservation and incompatible external set refusal", func(t *testing.T) {
		kt := &nftables.Table{Name: "ze_edge", Family: nftables.TableFamilyINet}
		extUnary := firewall.Set{
			Name:      "pg4_bypass",
			Type:      firewall.SetTypeIPv4,
			Flags:     firewall.SetFlagExternal | firewall.SetFlagInterval | firewall.SetFlagTimeout,
			Size:      4096,
			Timeout:   300,
			GroupName: "bypass",
		}
		extPair := firewall.Set{
			Name:      "pg2v4_extpairs",
			Type:      firewall.SetTypeIPv4Pair,
			Flags:     firewall.SetFlagExternal | firewall.SetFlagInterval,
			Size:      2048,
			GroupName: "extpairs",
		}
		desiredTbl := &firewall.Table{
			Name:   "ze_edge",
			Family: firewall.FamilyInet,
			Sets:   []firewall.Set{extUnary, extPair},
		}

		ksUnary, _, err := lowerSet(kt, &extUnary)
		if err != nil {
			t.Fatalf("lowerSet(extUnary): %v", err)
		}
		ksPair, _, err := lowerSet(kt, &extPair)
		if err != nil {
			t.Fatalf("lowerSet(extPair): %v", err)
		}

		// 1. Compatible external sets survive in place.
		surviving, err := findSurvivingStatefulSets(desiredTbl, nil, []*nftables.Set{ksUnary, ksPair})
		if err != nil {
			t.Fatalf("findSurvivingStatefulSets(compatible): %v", err)
		}
		if len(surviving) != 2 || surviving[extUnary.Name] != ksUnary || surviving[extPair.Name] != ksPair {
			t.Fatalf("surviving = %+v, want both external sets preserved", surviving)
		}

		// 2. Rollback snapshotFromModelTable preserves surviving external sets.
		snap, ok, err := snapshotFromModelTable(desiredTbl, desiredTbl)
		if err != nil || !ok {
			t.Fatalf("snapshotFromModelTable = (%v, %v, %v), want ok=true", snap, ok, err)
		}
		if len(snap.survivingStatefulSets) != 2 {
			t.Fatalf("rollback survivingStatefulSets = %d, want 2", len(snap.survivingStatefulSets))
		}

		// 3. Operator explicitly changes size/interval/timeout in config -> recreated cleanly when prevSets matches kernel.
		resized := extUnary
		resized.Size = 8192
		resizedTbl := &firewall.Table{
			Name:   "ze_edge",
			Family: firewall.FamilyInet,
			Sets:   []firewall.Set{resized, extPair},
		}
		surviving, err = findSurvivingStatefulSets(resizedTbl, desiredTbl.Sets, []*nftables.Set{ksUnary, ksPair})
		if err != nil {
			t.Fatalf("findSurvivingStatefulSets(config-changed): unexpected error %v", err)
		}
		if _, kept := surviving[resized.Name]; kept {
			t.Fatal("resized external set must be recreated, not kept surviving")
		}
		if _, kept := surviving[extPair.Name]; !kept {
			t.Fatal("unchanged sibling external set must still survive")
		}

		// 4. Unexpected out-of-band incompatible kernel set (prevSets nil or non-matching) -> refused with opererr.Error.
		incompatCases := []struct {
			name   string
			mutate func(s *nftables.Set)
		}{
			{name: "size mismatch", mutate: func(s *nftables.Set) { s.Size = 512 }},
			{name: "interval mismatch", mutate: func(s *nftables.Set) { s.Interval = false }},
			{name: "timeout mismatch", mutate: func(s *nftables.Set) { s.Timeout = 60 * time.Second }},
			{name: "dynamic mismatch", mutate: func(s *nftables.Set) { s.Dynamic = true }},
			{name: "key type mismatch", mutate: func(s *nftables.Set) { s.KeyType = nftables.TypeIP6Addr }},
			{name: "concatenation mismatch", mutate: func(s *nftables.Set) { s.Concatenation = true }},
		}
		for _, tc := range incompatCases {
			t.Run("refuse "+tc.name, func(t *testing.T) {
				badKS := *ksUnary
				tc.mutate(&badKS)
				_, err := findSurvivingStatefulSets(desiredTbl, nil, []*nftables.Set{&badKS, ksPair})
				if err == nil {
					t.Fatalf("expected refusal for unexpected incompatible kernel set (%s)", tc.name)
				}
				if _, isOp := errors.AsType[*opererr.Error](err); !isOp {
					t.Fatalf("expected *opererr.Error, got %T: %v", err, err)
				}
			})
		}
	})

	t.Run("readback round-trip for pair sets, rules, and unary interval addresses", func(t *testing.T) {
		kt := &nftables.Table{Name: "ze_intercept", Family: nftables.TableFamilyINet}
		origV4 := firewall.Set{
			Name:  "pg2v4_pairs",
			Type:  firewall.SetTypeIPv4Pair,
			Flags: firewall.SetFlagInterval,
			PairElements: []firewall.SetElementPair{
				{Src: netip.MustParsePrefix("10.0.0.1/32"), Dst: netip.MustParsePrefix("203.0.113.5/32")},
				{Src: netip.MustParsePrefix("192.0.2.0/24"), Dst: netip.MustParsePrefix("198.51.100.0/24")},
			},
		}
		nftV4, loweredV4, err := lowerSet(kt, &origV4)
		if err != nil {
			t.Fatalf("lowerSet(origV4): %v", err)
		}
		// Reverse order and drop KeyEnd on the single-host element to simulate kernel readback.
		kernelV4 := []nftables.SetElement{
			loweredV4[1],
			{Key: loweredV4[0].Key},
		}
		raisedV4 := raiseKernelSet(nftV4, kernelV4)
		if raisedV4.Type != firewall.SetTypeIPv4Pair {
			t.Fatalf("raisedV4.Type = %v, want SetTypeIPv4Pair", raisedV4.Type)
		}
		if !slices.Equal(raisedV4.PairElements, origV4.PairElements) {
			t.Fatalf("raisedV4.PairElements = %+v, want %+v", raisedV4.PairElements, origV4.PairElements)
		}

		origV6 := firewall.Set{
			Name:  "pg2v6_pairs",
			Type:  firewall.SetTypeIPv6Pair,
			Flags: firewall.SetFlagInterval,
			PairElements: []firewall.SetElementPair{
				{Src: netip.MustParsePrefix("2001:db8:1::/48"), Dst: netip.MustParsePrefix("2001:db8:2::/48")},
			},
		}
		nftV6, loweredV6, err := lowerSet(kt, &origV6)
		if err != nil {
			t.Fatalf("lowerSet(origV6): %v", err)
		}
		raisedV6 := raiseKernelSet(nftV6, loweredV6)
		if raisedV6.Type != firewall.SetTypeIPv6Pair || !slices.Equal(raisedV6.PairElements, origV6.PairElements) {
			t.Fatalf("raisedV6 = %+v, want PairElements %+v", raisedV6, origV6.PairElements)
		}

		// Rule readback: lower IPv4 and IPv6 pair lookup rules, then decode via raiseRule / raiseTableChains.
		ctx := &lowerCtx{
			table: kt,
			sets: map[string]*nftables.Set{
				nftV4.Name: nftV4,
				nftV6.Name: nftV6,
			},
		}
		v4Rules, err := lowerTerm(ctx, &firewall.Term{
			Name:    "match-pairs",
			Matches: []firewall.Match{firewall.MatchInSet{SetName: nftV4.Name, MatchField: firewall.SetFieldSrcDstAddr, Invert: true}},
			Actions: []firewall.Action{firewall.Accept{}},
		})
		if err != nil {
			t.Fatalf("lowerTerm(v4): %v", err)
		}
		v6Rules, err := lowerTerm(ctx, &firewall.Term{
			Name:    "match-pairs",
			Matches: []firewall.Match{firewall.MatchInSet{SetName: nftV6.Name, MatchField: firewall.SetFieldSrcDstAddr}},
			Actions: []firewall.Action{firewall.Accept{}},
		})
		if err != nil {
			t.Fatalf("lowerTerm(v6): %v", err)
		}

		ch := &nftables.Chain{Name: "prerouting", Table: kt}
		raisedChains := raiseTableChains(nftables.TableFamilyINet, []*nftables.Chain{ch}, map[string][]*nftables.Rule{
			"prerouting": {
				{Table: kt, Chain: ch, UserData: []byte("match-pairs"), Exprs: v4Rules[0].withCounter()},
				{Table: kt, Chain: ch, UserData: []byte("match-pairs"), Exprs: v6Rules[0].withCounter()},
			},
		})
		if len(raisedChains) != 1 || len(raisedChains[0].Terms) != 1 {
			t.Fatalf("raisedChains = %+v, want 1 chain with 1 collapsed term", raisedChains)
		}
		wantMatches := []firewall.Match{
			firewall.MatchInSet{SetName: "pg2v4_pairs", MatchField: firewall.SetFieldSrcDstAddr, Invert: true},
			firewall.MatchInSet{SetName: "pg2v6_pairs", MatchField: firewall.SetFieldSrcDstAddr, Invert: false},
		}
		if !slices.Equal(raisedChains[0].Terms[0].Matches, wantMatches) {
			t.Fatalf("raised Matches = %+v, want %+v", raisedChains[0].Terms[0].Matches, wantMatches)
		}

		// Unary interval address readback (external interval set).
		kernelAddrElems := []nftables.SetElement{
			{Key: []byte{0, 0, 0, 0}, IntervalEnd: true},
			{Key: []byte{192, 0, 3, 0}, IntervalEnd: true},
			{Key: []byte{192, 0, 2, 0}, Timeout: 60 * time.Second, Expires: 45 * time.Second},
			{Key: []byte{198, 51, 100, 5}},
			{Key: []byte{198, 51, 100, 6}, IntervalEnd: true},
			{Key: []byte{255, 255, 255, 0}},
		}
		raisedAddrs := raiseAddressIntervalElements(firewall.SetTypeIPv4, kernelAddrElems)
		wantVals := []string{"192.0.2.0/24", "198.51.100.5", "255.255.255.0/24"}
		if len(raisedAddrs) != len(wantVals) {
			t.Fatalf("raisedAddrs = %+v, want %v", raisedAddrs, wantVals)
		}
		for i, wv := range wantVals {
			if raisedAddrs[i].Value != wv {
				t.Errorf("raisedAddrs[%d].Value = %q, want %q", i, raisedAddrs[i].Value, wv)
			}
		}
		if raisedAddrs[0].Expires != 45*time.Second {
			t.Errorf("raisedAddrs[0].Expires = %v, want 45s", raisedAddrs[0].Expires)
		}
	})
}
