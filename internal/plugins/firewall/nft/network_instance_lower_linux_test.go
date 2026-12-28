//go:build linux

// Design: docs/architecture/firewall/README.md -- Linux nftables lowering for network instances, sdifname, and ct zones
// Related: lower_linux.go -- lowerMatchBranches, lowerSetCtZone, chainReachableHooks
// Related: backend_linux.go -- addChainRules, collectChainCounters
// Related: readback_linux.go -- raiseTableChains

package firewallnft

import (
	"encoding/binary"
	"reflect"
	"testing"

	"github.com/google/nftables"
	"github.com/google/nftables/expr"
	"github.com/mdlayher/netlink"

	"github.com/ze-software/ze/internal/component/firewall"
)

func newMockNftConn(t *testing.T) *nftables.Conn {
	t.Helper()
	conn, err := nftables.New(nftables.WithTestDial(func(_ []netlink.Message) ([]netlink.Message, error) {
		return nil, nil
	}))
	if err != nil {
		t.Fatalf("nftables.New: %v", err)
	}
	return conn
}

func assertNoNegatedIifkind(t *testing.T, exprs []expr.Any) {
	t.Helper()
	const nftMetaOIFKIND expr.MetaKey = 27
	for i := 0; i+1 < len(exprs); i++ {
		meta, ok := exprs[i].(*expr.Meta)
		if !ok {
			continue
		}
		if meta.Key != nftMetaIIFKIND && meta.Key != nftMetaOIFKIND {
			continue
		}
		cmpExpr, ok := exprs[i+1].(*expr.Cmp)
		if !ok {
			continue
		}
		if cmpExpr.Op == expr.CmpOpNeq {
			t.Fatalf("forbidden negated iifkind/oifkind compare emitted: %#v", exprs)
		}
	}
}

// VALIDATES: spec-vrf-7-firewall-and-conntrack -- MatchInputNetworkInstance and
// MatchOutputNetworkInstance lower to exact kernel expressions for named VRFs
// (pre-L3 ingress members vs post-L3 VRF master / output master+members) and
// "default" (omitted with 0 VRFs, positive iifname/oifname exclusion set with
// >=1 VRFs, never negated iifkind).
// PREVENTS: broken VRF matching on ingress/prerouting/input/forward/output/
// postrouting/egress or NFT_BREAK drops on kindless NICs and loopback.
func TestNetworkInstanceMatchLowering(t *testing.T) {
	topoTwo := &firewall.NetworkTopology{
		Instances: []firewall.NetworkInstanceTopology{
			{Name: "blue", TableID: 1002, Members: []string{"eth2"}},
			{Name: "red", TableID: 1001, Members: []string{"eth0.100", "eth1"}},
		},
		DefaultInterfaces: []string{"eth0", "eth3"},
	}

	t.Run("input-network-instance named VRF post-L3 and prerouting", func(t *testing.T) {
		for _, hook := range []firewall.ChainHook{firewall.HookPrerouting, firewall.HookInput, firewall.HookForward} {
			conn := newMockNftConn(t)
			tbl := &nftables.Table{Name: "ze_f", Family: nftables.TableFamilyINet}
			ctx := &lowerCtx{
				conn:       conn,
				table:      tbl,
				topology:   topoTwo,
				chainHooks: map[firewall.ChainHook]struct{}{hook: {}},
				hasHooks:   true,
			}
			rules, err := lowerTerm(ctx, &firewall.Term{
				Name:    "in-red",
				Matches: []firewall.Match{firewall.MatchInputNetworkInstance{Name: "red"}},
				Actions: []firewall.Action{firewall.Accept{}},
			})
			if err != nil {
				t.Fatalf("hook %s: lowerTerm: %v", hook, err)
			}
			if len(rules) != 1 {
				t.Fatalf("hook %s: rules = %d, want 1", hook, len(rules))
			}
			assertNoNegatedIifkind(t, rules[0].exprs)
			want := []expr.Any{
				&expr.Meta{Key: expr.MetaKeyIIFNAME, Register: 1},
				&expr.Cmp{Op: expr.CmpOpEq, Register: 1, Data: ifnameBytes("red")},
				&expr.Verdict{Kind: expr.VerdictAccept},
			}
			if !reflect.DeepEqual(rules[0].exprs, want) {
				t.Fatalf("hook %s: exprs = %#v, want %#v", hook, rules[0].exprs, want)
			}
		}
	})

	t.Run("input-network-instance named VRF on ingress matches members", func(t *testing.T) {
		conn := newMockNftConn(t)
		tbl := &nftables.Table{Name: "ze_netdev", Family: nftables.TableFamilyNetdev}
		ctx := &lowerCtx{
			conn:       conn,
			table:      tbl,
			topology:   topoTwo,
			chainHooks: map[firewall.ChainHook]struct{}{firewall.HookIngress: {}},
			hasHooks:   true,
		}
		rules, err := lowerTerm(ctx, &firewall.Term{
			Name:    "in-red-ingress",
			Matches: []firewall.Match{firewall.MatchInputNetworkInstance{Name: "red"}},
			Actions: []firewall.Action{firewall.Accept{}},
		})
		if err != nil {
			t.Fatalf("lowerTerm: %v", err)
		}
		if len(rules) != 1 {
			t.Fatalf("rules = %d, want 1", len(rules))
		}
		meta, ok := rules[0].exprs[0].(*expr.Meta)
		if !ok || meta.Key != expr.MetaKeyIIFNAME {
			t.Fatalf("expr[0] = %#v, want Meta(IIFNAME)", rules[0].exprs[0])
		}
		lookup, ok := rules[0].exprs[1].(*expr.Lookup)
		if !ok || lookup.Invert {
			t.Fatalf("expr[1] = %#v, want non-inverted Lookup", rules[0].exprs[1])
		}
	})

	t.Run("input-network-instance default omits with 0 VRFs and excludes with >=1 VRFs", func(t *testing.T) {
		// 0 VRFs -> omitted.
		ctxEmpty := &lowerCtx{
			conn:       newMockNftConn(t),
			table:      &nftables.Table{Name: "ze_f", Family: nftables.TableFamilyINet},
			topology:   &firewall.NetworkTopology{DefaultInterfaces: []string{"eth0"}},
			chainHooks: map[firewall.ChainHook]struct{}{firewall.HookInput: {}},
			hasHooks:   true,
		}
		rulesEmpty, err := lowerTerm(ctxEmpty, &firewall.Term{
			Name:    "in-default",
			Matches: []firewall.Match{firewall.MatchInputNetworkInstance{Name: "default"}},
			Actions: []firewall.Action{firewall.Accept{}},
		})
		if err != nil {
			t.Fatalf("0 VRFs lowerTerm: %v", err)
		}
		if len(rulesEmpty) != 1 || len(rulesEmpty[0].exprs) != 1 {
			t.Fatalf("0 VRFs exprs = %#v, want single Accept verdict", rulesEmpty)
		}

		// >=1 VRFs -> inverted Lookup against masters+members (no iifkind !=).
		ctxVRFs := &lowerCtx{
			conn:       newMockNftConn(t),
			table:      &nftables.Table{Name: "ze_f", Family: nftables.TableFamilyINet},
			topology:   topoTwo,
			chainHooks: map[firewall.ChainHook]struct{}{firewall.HookInput: {}},
			hasHooks:   true,
		}
		rulesVRFs, err := lowerTerm(ctxVRFs, &firewall.Term{
			Name:    "in-default",
			Matches: []firewall.Match{firewall.MatchInputNetworkInstance{Name: "default"}},
			Actions: []firewall.Action{firewall.Accept{}},
		})
		if err != nil {
			t.Fatalf("VRFs lowerTerm: %v", err)
		}
		if len(rulesVRFs) != 1 {
			t.Fatalf("rules = %d, want 1", len(rulesVRFs))
		}
		assertNoNegatedIifkind(t, rulesVRFs[0].exprs)
		meta, ok := rulesVRFs[0].exprs[0].(*expr.Meta)
		if !ok || meta.Key != expr.MetaKeyIIFNAME {
			t.Fatalf("expr[0] = %#v, want Meta(IIFNAME)", rulesVRFs[0].exprs[0])
		}
		lookup, ok := rulesVRFs[0].exprs[1].(*expr.Lookup)
		if !ok || !lookup.Invert {
			t.Fatalf("expr[1] = %#v, want inverted Lookup", rulesVRFs[0].exprs[1])
		}
	})

	t.Run("output-network-instance named VRF and default", func(t *testing.T) {
		ctx := &lowerCtx{
			conn:       newMockNftConn(t),
			table:      &nftables.Table{Name: "ze_f", Family: nftables.TableFamilyINet},
			topology:   topoTwo,
			chainHooks: map[firewall.ChainHook]struct{}{firewall.HookOutput: {}},
			hasHooks:   true,
		}
		rulesVRF, err := lowerTerm(ctx, &firewall.Term{
			Name:    "out-red",
			Matches: []firewall.Match{firewall.MatchOutputNetworkInstance{Name: "red"}},
			Actions: []firewall.Action{firewall.Accept{}},
		})
		if err != nil {
			t.Fatalf("out-red lowerTerm: %v", err)
		}
		assertNoNegatedIifkind(t, rulesVRF[0].exprs)
		metaOut, ok := rulesVRF[0].exprs[0].(*expr.Meta)
		if !ok || metaOut.Key != expr.MetaKeyOIFNAME {
			t.Fatalf("expr[0] = %#v, want Meta(OIFNAME)", rulesVRF[0].exprs[0])
		}
		lookupOut, ok := rulesVRF[0].exprs[1].(*expr.Lookup)
		if !ok || lookupOut.Invert {
			t.Fatalf("expr[1] = %#v, want non-inverted Lookup", rulesVRF[0].exprs[1])
		}

		rulesDef, err := lowerTerm(ctx, &firewall.Term{
			Name:    "out-def",
			Matches: []firewall.Match{firewall.MatchOutputNetworkInstance{Name: "default"}},
			Actions: []firewall.Action{firewall.Accept{}},
		})
		if err != nil {
			t.Fatalf("out-def lowerTerm: %v", err)
		}
		assertNoNegatedIifkind(t, rulesDef[0].exprs)
		lookupDef, ok := rulesDef[0].exprs[1].(*expr.Lookup)
		if !ok || !lookupDef.Invert {
			t.Fatalf("default expr[1] = %#v, want inverted Lookup", rulesDef[0].exprs[1])
		}
	})

	t.Run("unknown network instance rejected", func(t *testing.T) {
		ctx := &lowerCtx{conn: newMockNftConn(t), table: &nftables.Table{Name: "ze_f", Family: nftables.TableFamilyINet}, topology: topoTwo}
		if _, err := lowerMatch(ctx, firewall.MatchInputNetworkInstance{Name: "ghost"}); err == nil {
			t.Fatal("expected error for unknown input-network-instance")
		}
		if _, err := lowerMatch(ctx, firewall.MatchOutputNetworkInstance{Name: "ghost"}); err == nil {
			t.Fatal("expected error for unknown output-network-instance")
		}
	})
}

// VALIDATES: spec-vrf-7-firewall-and-conntrack -- MatchInputInterface and
// MatchInSet(SetFieldInputIface) lower via meta sdifname (34) and positive
// iifkind == "vrf" twin rules (zero iifkind !=) on post-L3 and mixed hooks,
// while preserving plain meta iifname on pre-L3 hooks.
// PREVENTS: post-L3 enslaved matches failing after vrf_l3_rcv, kindless NICs
// breaking on iifkind != "vrf", or double-counted twin helper chains.
func TestInputInterfaceSdifnameAndTwinRules(t *testing.T) {
	topo := &firewall.NetworkTopology{
		Instances: []firewall.NetworkInstanceTopology{
			{Name: "blue", TableID: 1002, Members: []string{"eth2"}},
			{Name: "red", TableID: 1001, Members: []string{"eth0.100", "eth1"}},
		},
		DefaultInterfaces: []string{"eth0", "eth3"},
	}
	tbl := &nftables.Table{Name: "ze_f", Family: nftables.TableFamilyINet}

	t.Run("pre-L3 prerouting uses plain iifname", func(t *testing.T) {
		ctx := &lowerCtx{
			conn:       newMockNftConn(t),
			table:      tbl,
			topology:   topo,
			chainHooks: map[firewall.ChainHook]struct{}{firewall.HookPrerouting: {}},
			hasHooks:   true,
		}
		rules, err := lowerTerm(ctx, &firewall.Term{
			Name:    "pre-enslaved",
			Matches: []firewall.Match{firewall.MatchInputInterface{Name: "eth1"}},
			Actions: []firewall.Action{firewall.Accept{}},
		})
		if err != nil {
			t.Fatalf("lowerTerm: %v", err)
		}
		if len(rules) != 1 {
			t.Fatalf("rules = %d, want 1", len(rules))
		}
		want := []expr.Any{
			&expr.Meta{Key: expr.MetaKeyIIFNAME, Register: 1},
			&expr.Cmp{Op: expr.CmpOpEq, Register: 1, Data: ifnameBytes("eth1")},
			&expr.Verdict{Kind: expr.VerdictAccept},
		}
		if !reflect.DeepEqual(rules[0].exprs, want) {
			t.Fatalf("exprs = %#v, want %#v", rules[0].exprs, want)
		}
	})

	t.Run("post-L3 exact enslaved uses iifkind==vrf + sdifname", func(t *testing.T) {
		ctx := &lowerCtx{
			conn:       newMockNftConn(t),
			table:      tbl,
			topology:   topo,
			chainHooks: map[firewall.ChainHook]struct{}{firewall.HookInput: {}},
			hasHooks:   true,
		}
		rules, err := lowerTerm(ctx, &firewall.Term{
			Name:    "in-enslaved",
			Matches: []firewall.Match{firewall.MatchInputInterface{Name: "eth1"}},
			Actions: []firewall.Action{firewall.Accept{}},
		})
		if err != nil {
			t.Fatalf("lowerTerm: %v", err)
		}
		if len(rules) != 1 {
			t.Fatalf("rules = %d, want 1", len(rules))
		}
		assertNoNegatedIifkind(t, rules[0].exprs)
		want := []expr.Any{
			&expr.Meta{Key: nftMetaIIFKIND, Register: 1},
			&expr.Cmp{Op: expr.CmpOpEq, Register: 1, Data: ifnameBytes("vrf")},
			&expr.Meta{Key: nftMetaSDIFNAME, Register: 1},
			&expr.Cmp{Op: expr.CmpOpEq, Register: 1, Data: ifnameBytes("eth1")},
			&expr.Verdict{Kind: expr.VerdictAccept},
		}
		if !reflect.DeepEqual(rules[0].exprs, want) {
			t.Fatalf("exprs = %#v, want %#v", rules[0].exprs, want)
		}
	})

	t.Run("post-L3 exact default uses plain iifname", func(t *testing.T) {
		ctx := &lowerCtx{
			conn:       newMockNftConn(t),
			table:      tbl,
			topology:   topo,
			chainHooks: map[firewall.ChainHook]struct{}{firewall.HookForward: {}},
			hasHooks:   true,
		}
		rules, err := lowerTerm(ctx, &firewall.Term{
			Name:    "in-default",
			Matches: []firewall.Match{firewall.MatchInputInterface{Name: "eth0"}},
			Actions: []firewall.Action{firewall.Accept{}},
		})
		if err != nil {
			t.Fatalf("lowerTerm: %v", err)
		}
		if len(rules) != 1 {
			t.Fatalf("rules = %d, want 1", len(rules))
		}
		want := []expr.Any{
			&expr.Meta{Key: expr.MetaKeyIIFNAME, Register: 1},
			&expr.Cmp{Op: expr.CmpOpEq, Register: 1, Data: ifnameBytes("eth0")},
			&expr.Verdict{Kind: expr.VerdictAccept},
		}
		if !reflect.DeepEqual(rules[0].exprs, want) {
			t.Fatalf("exprs = %#v, want %#v", rules[0].exprs, want)
		}
	})

	t.Run("post-L3 wildcard emits positive-guard twin rules without iifkind !=", func(t *testing.T) {
		ctx := &lowerCtx{
			conn:       newMockNftConn(t),
			table:      tbl,
			topology:   topo,
			chainHooks: map[firewall.ChainHook]struct{}{firewall.HookInput: {}},
			hasHooks:   true,
		}
		rules, err := lowerTerm(ctx, &firewall.Term{
			Name:    "in-wild",
			Matches: []firewall.Match{firewall.MatchInputInterface{Name: "eth", Wildcard: true}},
			Actions: []firewall.Action{firewall.Accept{}},
		})
		if err != nil {
			t.Fatalf("lowerTerm: %v", err)
		}
		if len(rules) != 2 {
			t.Fatalf("rules = %d, want 2 twin rules", len(rules))
		}
		assertNoNegatedIifkind(t, rules[0].exprs)
		assertNoNegatedIifkind(t, rules[1].exprs)

		// Rule A: iifname != {blue, red} + iifname prefix "eth" + Accept
		if meta, ok := rules[0].exprs[0].(*expr.Meta); !ok || meta.Key != expr.MetaKeyIIFNAME {
			t.Fatalf("ruleA[0] = %#v, want Meta(IIFNAME)", rules[0].exprs[0])
		}
		if lkp, ok := rules[0].exprs[1].(*expr.Lookup); !ok || !lkp.Invert {
			t.Fatalf("ruleA[1] = %#v, want inverted Lookup against VRF masters", rules[0].exprs[1])
		}
		wantTailA := []expr.Any{
			&expr.Meta{Key: expr.MetaKeyIIFNAME, Register: 1},
			&expr.Cmp{Op: expr.CmpOpEq, Register: 1, Data: []byte("eth")},
			&expr.Verdict{Kind: expr.VerdictAccept},
		}
		if !reflect.DeepEqual(rules[0].exprs[2:], wantTailA) {
			t.Fatalf("ruleA tail = %#v, want %#v", rules[0].exprs[2:], wantTailA)
		}

		// Rule B: iifkind == "vrf" + sdifname prefix "eth" + Accept
		wantB := []expr.Any{
			&expr.Meta{Key: nftMetaIIFKIND, Register: 1},
			&expr.Cmp{Op: expr.CmpOpEq, Register: 1, Data: ifnameBytes("vrf")},
			&expr.Meta{Key: nftMetaSDIFNAME, Register: 1},
			&expr.Cmp{Op: expr.CmpOpEq, Register: 1, Data: []byte("eth")},
			&expr.Verdict{Kind: expr.VerdictAccept},
		}
		if !reflect.DeepEqual(rules[1].exprs, wantB) {
			t.Fatalf("ruleB = %#v, want %#v", rules[1].exprs, wantB)
		}
	})

	t.Run("mixed prerouting+input regular chain exact enslaved emits twin rules", func(t *testing.T) {
		fwTbl := firewall.Table{
			Name:     "ze_f",
			Family:   firewall.FamilyInet,
			Topology: topo,
			Chains: []firewall.Chain{
				{
					Name: "pre", IsBase: true, Type: firewall.ChainFilter, Hook: firewall.HookPrerouting, Policy: firewall.PolicyAccept,
					Terms: []firewall.Term{{Name: "j1", Actions: []firewall.Action{firewall.Jump{Target: "sub"}}}},
				},
				{
					Name: "in", IsBase: true, Type: firewall.ChainFilter, Hook: firewall.HookInput, Policy: firewall.PolicyAccept,
					Terms: []firewall.Term{{Name: "j2", Actions: []firewall.Action{firewall.Goto{Target: "sub"}}}},
				},
				{
					Name: "sub",
					Terms: []firewall.Term{{
						Name:    "m",
						Matches: []firewall.Match{firewall.MatchInputInterface{Name: "eth1"}},
						Actions: []firewall.Action{firewall.Accept{}},
					}},
				},
			},
		}
		hooks := chainReachableHooks(&fwTbl, &fwTbl.Chains[2])
		ctx := &lowerCtx{
			conn:       newMockNftConn(t),
			table:      tbl,
			topology:   topo,
			chainHooks: hooks,
			hasHooks:   true,
		}
		rules, err := lowerTerm(ctx, &fwTbl.Chains[2].Terms[0])
		if err != nil {
			t.Fatalf("lowerTerm: %v", err)
		}
		if len(rules) != 2 {
			t.Fatalf("mixed regular chain rules = %d, want 2 twin rules", len(rules))
		}
		assertNoNegatedIifkind(t, rules[0].exprs)
		assertNoNegatedIifkind(t, rules[1].exprs)
	})

	t.Run("interface-group MatchInSet on post-L3 emits twin rules", func(t *testing.T) {
		pgiSet := &nftables.Set{Name: "pgi_lan", ID: 7, Table: tbl, KeyType: nftables.TypeIFName}
		ctx := &lowerCtx{
			conn:       newMockNftConn(t),
			table:      tbl,
			sets:       map[string]*nftables.Set{"pgi_lan": pgiSet},
			topology:   topo,
			chainHooks: map[firewall.ChainHook]struct{}{firewall.HookInput: {}},
			hasHooks:   true,
		}
		rules, err := lowerTerm(ctx, &firewall.Term{
			Name:    "in-group",
			Matches: []firewall.Match{firewall.MatchInSet{SetName: "pgi_lan", MatchField: firewall.SetFieldInputIface}},
			Actions: []firewall.Action{firewall.Accept{}},
		})
		if err != nil {
			t.Fatalf("lowerTerm: %v", err)
		}
		if len(rules) != 2 {
			t.Fatalf("rules = %d, want 2 twin rules", len(rules))
		}
		assertNoNegatedIifkind(t, rules[0].exprs)
		assertNoNegatedIifkind(t, rules[1].exprs)
		wantB := []expr.Any{
			&expr.Meta{Key: nftMetaIIFKIND, Register: 1},
			&expr.Cmp{Op: expr.CmpOpEq, Register: 1, Data: ifnameBytes("vrf")},
			&expr.Meta{Key: nftMetaSDIFNAME, Register: 1},
			&expr.Lookup{SourceRegister: 1, SetID: pgiSet.ID, SetName: pgiSet.Name},
			&expr.Verdict{Kind: expr.VerdictAccept},
		}
		if !reflect.DeepEqual(rules[1].exprs, wantB) {
			t.Fatalf("ruleB = %#v, want %#v", rules[1].exprs, wantB)
		}
	})
}

// VALIDATES: lowerSetCtZone emits 16-bit native-endian Immediate + CtKeyZONE
// with SourceRegister=true and rejects zone 0 or CtZoneDirBoth.
func TestLowerSetCtZone(t *testing.T) {
	got, err := lowerAction(nil, firewall.SetCtZone{Zone: 1001, Direction: firewall.CtZoneDirOriginal}, 0)
	if err != nil {
		t.Fatalf("lowerAction(SetCtZone original): %v", err)
	}
	wantZone := make([]byte, 2)
	binary.NativeEndian.PutUint16(wantZone, 1001)
	want := []expr.Any{
		&expr.Immediate{Register: 1, Data: wantZone},
		&expr.Ct{Register: 1, SourceRegister: true, Key: expr.CtKeyZONE, Direction: 0},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got = %#v, want %#v", got, want)
	}

	gotReply, err := lowerAction(nil, firewall.SetCtZone{Zone: 1002, Direction: firewall.CtZoneDirReply}, 0)
	if err != nil {
		t.Fatalf("lowerAction(SetCtZone reply): %v", err)
	}
	ctExpr, ok := gotReply[1].(*expr.Ct)
	if !ok {
		t.Fatalf("reply expr[1] = %T, want *expr.Ct", gotReply[1])
	}
	if ctExpr.Direction != 1 {
		t.Fatalf("reply Direction = %d, want 1", ctExpr.Direction)
	}

	if _, err := lowerAction(nil, firewall.SetCtZone{Zone: 0, Direction: firewall.CtZoneDirOriginal}, 0); err == nil {
		t.Fatal("expected error for zone 0")
	}
	if _, err := lowerAction(nil, firewall.SetCtZone{Zone: 1001, Direction: firewall.CtZoneDirBoth}, 0); err == nil {
		t.Fatal("expected error for CtZoneDirBoth")
	}
}

// VALIDATES: raiseTableChains and collectChainCounters collapse twin rules
// into one operator term and do not double-count _ze_dyn_ helper targets.
func TestReadbackAndCounterDedupForTwinRules(t *testing.T) {
	kt := &nftables.Table{Name: "ze_edge", Family: nftables.TableFamilyINet}
	pol := nftables.ChainPolicyAccept
	prio := nftables.ChainPriority(0)
	chains := []*nftables.Chain{
		{Name: "input", Table: kt, Hooknum: nftables.ChainHookInput, Priority: &prio, Type: nftables.ChainTypeFilter, Policy: &pol},
		{Name: "_ze_dyn_twin_act", Table: kt},
	}
	rulesByChain := map[string][]*nftables.Rule{
		"input": {
			{Table: kt, Chain: chains[0], UserData: []byte("twin-wild"), Exprs: []expr.Any{&expr.Counter{Packets: 3, Bytes: 180}, &expr.Verdict{Kind: expr.VerdictAccept}}},
			{Table: kt, Chain: chains[0], UserData: []byte("twin-wild"), Exprs: []expr.Any{&expr.Counter{Packets: 4, Bytes: 240}, &expr.Verdict{Kind: expr.VerdictAccept}}},
			{Table: kt, Chain: chains[0], UserData: nil, Exprs: []expr.Any{&expr.Verdict{Kind: expr.VerdictJump, Chain: "_ze_dyn_twin_act"}}},
			{Table: kt, Chain: chains[0], UserData: nil, Exprs: []expr.Any{&expr.Verdict{Kind: expr.VerdictJump, Chain: "_ze_dyn_twin_act"}}},
		},
		"_ze_dyn_twin_act": {
			{Table: kt, Chain: chains[1], UserData: []byte("dyn-twin"), Exprs: []expr.Any{&expr.Counter{Packets: 5, Bytes: 320}, &expr.Verdict{Kind: expr.VerdictDrop}}},
		},
	}

	raised := raiseTableChains(nftables.TableFamilyINet, chains, rulesByChain)
	if len(raised) != 1 || len(raised[0].Terms) != 2 {
		t.Fatalf("raised = %+v, want 1 chain with 2 collapsed terms", raised)
	}
	if raised[0].Terms[0].Name != "twin-wild" || raised[0].Terms[1].Name != "dyn-twin" {
		t.Fatalf("raised terms = %+v, want [twin-wild, dyn-twin]", raised[0].Terms)
	}

	counters := collectChainCounters(chains, rulesByChain)
	if len(counters) != 1 || len(counters[0].Terms) != 2 {
		t.Fatalf("counters = %+v, want 1 chain with 2 terms", counters)
	}
	if counters[0].Terms[0] != (firewall.TermCounter{Name: "twin-wild", Packets: 7, Bytes: 420}) {
		t.Fatalf("twin-wild counter = %+v, want {twin-wild 7 420}", counters[0].Terms[0])
	}
	if counters[0].Terms[1] != (firewall.TermCounter{Name: "dyn-twin", Packets: 5, Bytes: 320}) {
		t.Fatalf("dyn-twin counter = %+v, want {dyn-twin 5 320}", counters[0].Terms[1])
	}
}
