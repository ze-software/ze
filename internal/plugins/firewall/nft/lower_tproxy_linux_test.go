//go:build linux

// Design: docs/architecture/firewall/README.md -- nftables lowering for TProxy and socket-transparent
// Related: lower_linux.go -- lowerSocketTransparentMatch, lowerTProxy, orderTProxyActions, lowerTermForNFProto

package firewallnft

import (
	"bytes"
	"net/netip"
	"reflect"
	"testing"

	"github.com/google/nftables"
	"github.com/google/nftables/expr"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/component/firewall"
	"github.com/ze-software/ze/internal/core/policygroup"
)

// VALIDATES: AC-2 -- MatchSocketTransparent lowers to expr.Socket{Key: SocketKeyTransparent, Register: 1}
// followed by expr.Cmp{Eq, [1]}; TProxy splits address-less inet terms into IPv4/IPv6 rules with
// AF_INET/AF_INET6, emits single rules for address-pinned inet terms with RegAddr=1 and RegPort=2,
// uses Family=AF_INET/AF_INET6 in ip/ip6 tables, hoists meta l4proto to exprs[0..1] before
// nfprotoGuard without duplication (preserving IPsec ESP fast-path exclusion), and enforces
// canonical action order (Counter/Log/Limit -> TProxy -> SetMark/SetConnMark/SetDSCP -> verdict).
// PREVENTS: TProxy failing nft_tproxy_init on inet or ip/ip6 tables, NFT_BREAK on missing
// IP_TRANSPARENT listeners still marking packets, or TProxy rules disabling the IPsec ESP fast path.
func TestLowerTProxyAndSocketTransparent(t *testing.T) {
	const (
		protoTCP   = "tcp"
		protoUDP   = "udp"
		testAddrV4 = "127.0.0.1"
		testAddrV6 = "::1"
	)
	port12345BE := []byte{0x30, 0x39}
	inetCtx := &lowerCtx{table: &nftables.Table{Name: "ze_intercept", Family: nftables.TableFamilyINet}}
	ipCtx := &lowerCtx{table: &nftables.Table{Name: "ze_intercept4", Family: nftables.TableFamilyIPv4}}
	ip6Ctx := &lowerCtx{table: &nftables.Table{Name: "ze_intercept6", Family: nftables.TableFamilyIPv6}}

	t.Run("MatchSocketTransparent lowers to socket transparent == 1", func(t *testing.T) {
		got, err := lowerMatch(inetCtx, firewall.MatchSocketTransparent{})
		if err != nil {
			t.Fatalf("lowerMatch(MatchSocketTransparent): %v", err)
		}
		want := []expr.Any{
			&expr.Socket{Key: expr.SocketKeyTransparent, Register: 1},
			&expr.Cmp{Op: expr.CmpOpEq, Register: 1, Data: []byte{1}},
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("MatchSocketTransparent exprs = %#v, want %#v", got, want)
		}
	})

	t.Run("inet TProxy without address splits into v4 and v6 rules", func(t *testing.T) {
		term := &firewall.Term{
			Name: "tproxy-dual",
			Matches: []firewall.Match{
				firewall.MatchProtocol{Protocol: protoTCP},
				firewall.MatchDestinationPort{Ranges: []firewall.PortRange{{Lo: 80, Hi: 80}}},
			},
			Actions: []firewall.Action{
				firewall.TProxy{Port: 12345},
				firewall.Accept{},
			},
		}
		rules, err := lowerTerm(inetCtx, term)
		if err != nil {
			t.Fatalf("lowerTerm: %v", err)
		}
		if len(rules) != 2 {
			t.Fatalf("len(rules) = %d, want 2 (v4 + v6 split)", len(rules))
		}

		wantCases := []struct {
			nfproto      byte
			tproxyFamily byte
		}{
			{nfproto: unix.NFPROTO_IPV4, tproxyFamily: unix.AF_INET},
			{nfproto: unix.NFPROTO_IPV6, tproxyFamily: unix.AF_INET6},
		}
		for idx, want := range wantCases {
			exprs := rules[idx].exprs
			assertLeadingL4ProtoBeforeNFProto(t, exprs, unix.IPPROTO_TCP, want.nfproto)
			assertSingleL4Proto(t, exprs)

			tpIdx, tpExpr := findTProxyExpr(t, exprs)
			if tpExpr.TableFamily != byte(nftables.TableFamilyINet) {
				t.Errorf("rule %d TableFamily = %d, want %d", idx, tpExpr.TableFamily, nftables.TableFamilyINet)
			}
			if tpExpr.Family != want.tproxyFamily {
				t.Errorf("rule %d Family = %d, want %d", idx, tpExpr.Family, want.tproxyFamily)
			}
			if tpExpr.RegAddr != 0 {
				t.Errorf("rule %d RegAddr = %d, want 0", idx, tpExpr.RegAddr)
			}
			if tpExpr.RegPort != 2 {
				t.Errorf("rule %d RegPort = %d, want 2", idx, tpExpr.RegPort)
			}
			immPort, ok := exprs[tpIdx-1].(*expr.Immediate)
			if !ok {
				t.Fatalf("rule %d expr before TProxy = %T, want *expr.Immediate", idx, exprs[tpIdx-1])
			}
			if immPort.Register != 2 {
				t.Errorf("rule %d port Immediate Register = %d, want 2", idx, immPort.Register)
			}
			if !bytes.Equal(immPort.Data, port12345BE) {
				t.Errorf("rule %d port Immediate Data = %x, want %x", idx, immPort.Data, port12345BE)
			}
		}
	})

	t.Run("inet TProxy with IPv4 address emits single IPv4 rule", func(t *testing.T) {
		addr := netip.MustParseAddr(testAddrV4)
		term := &firewall.Term{
			Name: "tproxy-v4",
			Matches: []firewall.Match{
				firewall.MatchProtocol{Protocol: protoTCP},
				firewall.MatchDestinationPort{Ranges: []firewall.PortRange{{Lo: 80, Hi: 80}}},
			},
			Actions: []firewall.Action{
				firewall.TProxy{Address: addr, Port: 12345},
				firewall.Accept{},
			},
		}
		rules, err := lowerTerm(inetCtx, term)
		if err != nil {
			t.Fatalf("lowerTerm: %v", err)
		}
		if len(rules) != 1 {
			t.Fatalf("len(rules) = %d, want 1", len(rules))
		}
		exprs := rules[0].exprs
		assertLeadingL4ProtoBeforeNFProto(t, exprs, unix.IPPROTO_TCP, unix.NFPROTO_IPV4)
		assertSingleL4Proto(t, exprs)

		tpIdx, tpExpr := findTProxyExpr(t, exprs)
		if tpExpr.TableFamily != byte(nftables.TableFamilyINet) {
			t.Errorf("TableFamily = %d, want %d", tpExpr.TableFamily, nftables.TableFamilyINet)
		}
		if tpExpr.Family != unix.AF_INET {
			t.Errorf("Family = %d, want %d", tpExpr.Family, unix.AF_INET)
		}
		if tpExpr.RegAddr != 1 {
			t.Errorf("RegAddr = %d, want 1", tpExpr.RegAddr)
		}
		if tpExpr.RegPort != 2 {
			t.Errorf("RegPort = %d, want 2", tpExpr.RegPort)
		}
		immAddr, ok := exprs[tpIdx-2].(*expr.Immediate)
		if !ok {
			t.Fatalf("expr[tpIdx-2] = %T, want *expr.Immediate", exprs[tpIdx-2])
		}
		if immAddr.Register != 1 {
			t.Errorf("addr Immediate Register = %d, want 1", immAddr.Register)
		}
		if !bytes.Equal(immAddr.Data, addr.AsSlice()) {
			t.Errorf("addr Immediate Data = %x, want %x", immAddr.Data, addr.AsSlice())
		}
		immPort, ok := exprs[tpIdx-1].(*expr.Immediate)
		if !ok {
			t.Fatalf("expr[tpIdx-1] = %T, want *expr.Immediate", exprs[tpIdx-1])
		}
		if immPort.Register != 2 {
			t.Errorf("port Immediate Register = %d, want 2", immPort.Register)
		}
		if !bytes.Equal(immPort.Data, port12345BE) {
			t.Errorf("port Immediate Data = %x, want %x", immPort.Data, port12345BE)
		}
	})

	t.Run("inet TProxy with IPv6 address emits single IPv6 rule", func(t *testing.T) {
		addr := netip.MustParseAddr(testAddrV6)
		term := &firewall.Term{
			Name: "tproxy-v6",
			Matches: []firewall.Match{
				firewall.MatchProtocol{Protocol: protoUDP},
				firewall.MatchDestinationPort{Ranges: []firewall.PortRange{{Lo: 53, Hi: 53}}},
			},
			Actions: []firewall.Action{
				firewall.TProxy{Address: addr, Port: 12345},
				firewall.Accept{},
			},
		}
		rules, err := lowerTerm(inetCtx, term)
		if err != nil {
			t.Fatalf("lowerTerm: %v", err)
		}
		if len(rules) != 1 {
			t.Fatalf("len(rules) = %d, want 1", len(rules))
		}
		exprs := rules[0].exprs
		assertLeadingL4ProtoBeforeNFProto(t, exprs, unix.IPPROTO_UDP, unix.NFPROTO_IPV6)
		assertSingleL4Proto(t, exprs)

		tpIdx, tpExpr := findTProxyExpr(t, exprs)
		if tpExpr.TableFamily != byte(nftables.TableFamilyINet) {
			t.Errorf("TableFamily = %d, want %d", tpExpr.TableFamily, nftables.TableFamilyINet)
		}
		if tpExpr.Family != unix.AF_INET6 {
			t.Errorf("Family = %d, want %d", tpExpr.Family, unix.AF_INET6)
		}
		if tpExpr.RegAddr != 1 {
			t.Errorf("RegAddr = %d, want 1", tpExpr.RegAddr)
		}
		if tpExpr.RegPort != 2 {
			t.Errorf("RegPort = %d, want 2", tpExpr.RegPort)
		}
		immAddr, ok := exprs[tpIdx-2].(*expr.Immediate)
		if !ok {
			t.Fatalf("expr[tpIdx-2] = %T, want *expr.Immediate", exprs[tpIdx-2])
		}
		if !bytes.Equal(immAddr.Data, addr.AsSlice()) {
			t.Errorf("addr Immediate Data = %x, want %x", immAddr.Data, addr.AsSlice())
		}
	})

	t.Run("ip and ip6 tables emit Family=AF_INET/AF_INET6", func(t *testing.T) {
		cases := []struct {
			name        string
			ctx         *lowerCtx
			tableFamily nftables.TableFamily
			wantFamily  byte
			addr        netip.Addr
			wantRegAddr uint32
		}{
			{
				name:        "ip without address",
				ctx:         ipCtx,
				tableFamily: nftables.TableFamilyIPv4,
				wantFamily:  unix.AF_INET,
				wantRegAddr: 0,
			},
			{
				name:        "ip with v4 address",
				ctx:         ipCtx,
				tableFamily: nftables.TableFamilyIPv4,
				wantFamily:  unix.AF_INET,
				addr:        netip.MustParseAddr(testAddrV4),
				wantRegAddr: 1,
			},
			{
				name:        "ip6 without address",
				ctx:         ip6Ctx,
				tableFamily: nftables.TableFamilyIPv6,
				wantFamily:  unix.AF_INET6,
				wantRegAddr: 0,
			},
			{
				name:        "ip6 with v6 address",
				ctx:         ip6Ctx,
				tableFamily: nftables.TableFamilyIPv6,
				wantFamily:  unix.AF_INET6,
				addr:        netip.MustParseAddr(testAddrV6),
				wantRegAddr: 1,
			},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				term := &firewall.Term{
					Name: "tp",
					Matches: []firewall.Match{
						firewall.MatchProtocol{Protocol: protoTCP},
					},
					Actions: []firewall.Action{
						firewall.TProxy{Address: tc.addr, Port: 12345},
						firewall.Accept{},
					},
				}
				rules, err := lowerTerm(tc.ctx, term)
				if err != nil {
					t.Fatalf("lowerTerm: %v", err)
				}
				if len(rules) != 1 {
					t.Fatalf("len(rules) = %d, want 1", len(rules))
				}
				exprs := rules[0].exprs
				assertLeadingL4Proto(t, exprs, unix.IPPROTO_TCP)
				for _, e := range exprs {
					if m, ok := e.(*expr.Meta); ok {
						if m.Key == expr.MetaKeyNFPROTO {
							t.Fatalf("single-family table must not emit nfproto guard: %#v", exprs)
						}
					}
				}
				_, tpExpr := findTProxyExpr(t, exprs)
				if tpExpr.TableFamily != byte(tc.tableFamily) {
					t.Errorf("TableFamily = %d, want %d", tpExpr.TableFamily, tc.tableFamily)
				}
				if tpExpr.Family != tc.wantFamily {
					t.Errorf("Family = %d, want %d", tpExpr.Family, tc.wantFamily)
				}
				if tpExpr.RegAddr != tc.wantRegAddr {
					t.Errorf("RegAddr = %d, want %d", tpExpr.RegAddr, tc.wantRegAddr)
				}
				if tpExpr.RegPort != 2 {
					t.Errorf("RegPort = %d, want 2", tpExpr.RegPort)
				}
			})
		}
	})

	t.Run("canonical action ordering puts observability before TProxy before mutations before verdict", func(t *testing.T) {
		term := &firewall.Term{
			Name: "canonical-order",
			Matches: []firewall.Match{
				firewall.MatchDestinationPort{Ranges: []firewall.PortRange{{Lo: 80, Hi: 80}}},
				firewall.MatchProtocol{Protocol: protoTCP},
			},
			Actions: []firewall.Action{
				firewall.Accept{},
				firewall.SetMark{Value: 0x1, Mask: 0xFFFFFFFF},
				firewall.SetConnMark{Value: 0x2, Mask: 0xFFFFFFFF},
				firewall.SetDSCP{Value: 10},
				firewall.TProxy{Port: 12345},
				firewall.Limit{Rate: 100, Unit: "second", Burst: 10, Dimension: firewall.RateDimensionPackets},
				firewall.Log{Prefix: "tp "},
				firewall.Counter{},
			},
		}
		origFirst := term.Actions[0]

		rules, err := lowerTerm(inetCtx, term)
		if err != nil {
			t.Fatalf("lowerTerm: %v", err)
		}
		if len(rules) != 2 {
			t.Fatalf("len(rules) = %d, want 2", len(rules))
		}
		if _, stillAccept := term.Actions[0].(firewall.Accept); !stillAccept || term.Actions[0] != origFirst {
			t.Fatalf("lowerTerm mutated caller term.Actions slice: got %T", term.Actions[0])
		}

		for idx, rule := range rules {
			exprs := rule.exprs
			wantNFProto := byte(unix.NFPROTO_IPV4)
			if idx == 1 {
				wantNFProto = unix.NFPROTO_IPV6
			}
			// Protocol listed second in Matches must still be hoisted to exprs[0..1] before nfprotoGuard.
			assertLeadingL4ProtoBeforeNFProto(t, exprs, unix.IPPROTO_TCP, wantNFProto)
			assertSingleL4Proto(t, exprs)

			// Verify withCounter keeps exprs[0..1] untouched.
			counted := rule.withCounter()
			assertLeadingL4ProtoBeforeNFProto(t, counted, unix.IPPROTO_TCP, wantNFProto)

			actionExprs := exprs[rule.actionsAt:]
			limitPos := -1
			logPos := -1
			counterPos := -1
			tproxyPos := -1
			markPos := -1
			connMarkPos := -1
			dscpWritePos := -1
			acceptPos := -1

			for i, e := range actionExprs {
				switch typed := e.(type) {
				case *expr.Limit:
					limitPos = i
				case *expr.Log:
					logPos = i
				case *expr.Counter:
					counterPos = i
				case *expr.TProxy:
					tproxyPos = i
				case *expr.Meta:
					if typed.Key == expr.MetaKeyMARK {
						if typed.SourceRegister {
							markPos = i
						}
					}
				case *expr.Ct:
					if typed.Key == expr.CtKeyMARK {
						if typed.SourceRegister {
							connMarkPos = i
						}
					}
				case *expr.Payload:
					if typed.OperationType == expr.PayloadWrite {
						dscpWritePos = i
					}
				case *expr.Verdict:
					if typed.Kind == expr.VerdictAccept {
						acceptPos = i
					}
				}
			}

			order := []struct {
				name string
				pos  int
			}{
				{"Limit", limitPos},
				{"Log", logPos},
				{"Counter", counterPos},
				{"TProxy", tproxyPos},
				{"SetMark", markPos},
				{"SetConnMark", connMarkPos},
				{"SetDSCP", dscpWritePos},
				{"Accept", acceptPos},
			}
			for _, item := range order {
				if item.pos < 0 {
					t.Fatalf("rule %d missing %s in action exprs: %#v", idx, item.name, actionExprs)
				}
			}
			for i := 1; i < len(order); i++ {
				if order[i-1].pos >= order[i].pos {
					t.Errorf("rule %d action order violated: %s (idx %d) must precede %s (idx %d)",
						idx, order[i-1].name, order[i-1].pos, order[i].name, order[i].pos)
				}
			}
		}
	})

	t.Run("terms without TProxy preserve caller action order", func(t *testing.T) {
		term := &firewall.Term{
			Name: "no-tproxy",
			Matches: []firewall.Match{
				firewall.MatchProtocol{Protocol: protoTCP},
			},
			Actions: []firewall.Action{
				firewall.SetMark{Value: 0x1, Mask: 0xFFFFFFFF},
				firewall.Log{Prefix: "after-mark "},
				firewall.Accept{},
			},
		}
		rules, err := lowerTerm(ipCtx, term)
		if err != nil {
			t.Fatalf("lowerTerm: %v", err)
		}
		actionExprs := rules[0].exprs[rules[0].actionsAt:]
		markPos, logPos := -1, -1
		for i, e := range actionExprs {
			if m, ok := e.(*expr.Meta); ok {
				if m.Key == expr.MetaKeyMARK && m.SourceRegister {
					markPos = i
				}
			}
			if _, ok := e.(*expr.Log); ok {
				logPos = i
			}
		}
		if markPos < 0 || logPos < 0 {
			t.Fatalf("missing SetMark (%d) or Log (%d) in %#v", markPos, logPos, actionExprs)
		}
		if markPos >= logPos {
			t.Fatalf("non-TProxy term reordered actions: SetMark (%d) should stay before Log (%d)", markPos, logPos)
		}
	})

	t.Run("inet single-family address match with address-less TProxy emits one rule without duplicate nfproto", func(t *testing.T) {
		v4Prefix := netip.MustParsePrefix("192.0.2.0/24")
		v6Prefix := netip.MustParsePrefix("2001:db8::/32")
		v4Set := &nftables.Set{Name: "pg4_clients", ID: 11, KeyType: nftables.TypeIPAddr}
		inetWithSet := &lowerCtx{
			table: &nftables.Table{Name: "ze_intercept", Family: nftables.TableFamilyINet},
			sets:  map[string]*nftables.Set{"pg4_clients": v4Set},
		}

		cases := []struct {
			name         string
			ctx          *lowerCtx
			term         *firewall.Term
			wantNFProto  byte
			wantTProxyAF byte
		}{
			{
				name: "ipv4 MatchSourceAddress with NFProto=FamilyIP",
				ctx:  inetCtx,
				term: &firewall.Term{
					Name:    "v4-pinned",
					NFProto: firewall.FamilyIP,
					Matches: []firewall.Match{
						firewall.MatchSourceAddress{Prefixes: []netip.Prefix{v4Prefix}},
						firewall.MatchProtocol{Protocol: protoTCP},
					},
					Actions: []firewall.Action{
						firewall.TProxy{Port: 12345},
						firewall.Accept{},
					},
				},
				wantNFProto:  unix.NFPROTO_IPV4,
				wantTProxyAF: unix.AF_INET,
			},
			{
				name: "ipv4 MatchSourceAddress with NFProto=0",
				ctx:  inetCtx,
				term: &firewall.Term{
					Name: "v4-go-constructed",
					Matches: []firewall.Match{
						firewall.MatchSourceAddress{Prefixes: []netip.Prefix{v4Prefix}},
						firewall.MatchProtocol{Protocol: protoTCP},
					},
					Actions: []firewall.Action{
						firewall.TProxy{Port: 12345},
						firewall.Accept{},
					},
				},
				wantNFProto:  unix.NFPROTO_IPV4,
				wantTProxyAF: unix.AF_INET,
			},
			{
				name: "ipv6 MatchSourceAddress with NFProto=0",
				ctx:  inetCtx,
				term: &firewall.Term{
					Name: "v6-go-constructed",
					Matches: []firewall.Match{
						firewall.MatchSourceAddress{Prefixes: []netip.Prefix{v6Prefix}},
						firewall.MatchProtocol{Protocol: protoTCP},
					},
					Actions: []firewall.Action{
						firewall.TProxy{Port: 12345},
						firewall.Accept{},
					},
				},
				wantNFProto:  unix.NFPROTO_IPV6,
				wantTProxyAF: unix.AF_INET6,
			},
			{
				name: "ipv4 MatchInSet with NFProto=0",
				ctx:  inetWithSet,
				term: &firewall.Term{
					Name: "v4-set-go-constructed",
					Matches: []firewall.Match{
						firewall.MatchInSet{SetName: "pg4_clients", MatchField: firewall.SetFieldSourceAddr},
						firewall.MatchProtocol{Protocol: protoTCP},
					},
					Actions: []firewall.Action{
						firewall.TProxy{Port: 12345},
						firewall.Accept{},
					},
				},
				wantNFProto:  unix.NFPROTO_IPV4,
				wantTProxyAF: unix.AF_INET,
			},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				rules, err := lowerTerm(tc.ctx, tc.term)
				if err != nil {
					t.Fatalf("lowerTerm: %v", err)
				}
				if len(rules) != 1 {
					t.Fatalf("len(rules) = %d, want 1 (must not double-split single-family address match)", len(rules))
				}
				exprs := rules[0].exprs
				assertLeadingL4ProtoBeforeNFProto(t, exprs, unix.IPPROTO_TCP, tc.wantNFProto)
				assertSingleL4Proto(t, exprs)
				assertSingleNFProto(t, exprs, tc.wantNFProto)
				_, tpExpr := findTProxyExpr(t, exprs)
				if tpExpr.Family != tc.wantTProxyAF {
					t.Errorf("TProxy.Family = %d, want %d", tpExpr.Family, tc.wantTProxyAF)
				}
			})
		}
	})

	t.Run("socket-transparent with protocol hoists l4proto to exprs[0..1] for ESP fast path", func(t *testing.T) {
		const existingCfg = `{
			"firewall": {
				"table": {
					"intercept": {
						"family": "inet",
						"chain": {
							"prerouting": {
								"type": "filter",
								"hook": "prerouting",
								"priority": "-150",
								"policy": "accept",
								"term": {
									"existing": {
										"when": {
											"protocol": "tcp",
											"socket-transparent": ""
										},
										"then": {
											"mark-set": {"value": "0x1"},
											"accept": ""
										}
									}
								}
							}
						}
					}
				}
			}
		}`
		tables, err := firewall.ParseFirewallConfig(existingCfg, policygroup.FromSection(map[string]any{}))
		if err != nil {
			t.Fatalf("ParseFirewallConfig: %v", err)
		}
		parsedTerm := &tables[0].Chains[0].Terms[0]
		rules, err := lowerTerm(inetCtx, parsedTerm)
		if err != nil {
			t.Fatalf("lowerTerm(parsed existing): %v", err)
		}
		if len(rules) != 1 {
			t.Fatalf("len(rules) = %d, want 1", len(rules))
		}
		assertLeadingL4Proto(t, rules[0].exprs, unix.IPPROTO_TCP)
		assertSingleL4Proto(t, rules[0].exprs)
		assertLeadingL4Proto(t, rules[0].withCounter(), unix.IPPROTO_TCP)

		// Also verify Go-constructed term with MatchSocketTransparent ahead of
		// MatchProtocol and NFProto=FamilyIP still hoists l4proto to exprs[0..1]
		// ahead of meta nfproto without duplicating either guard.
		goTerm := &firewall.Term{
			Name:    "existing-reordered",
			NFProto: firewall.FamilyIP,
			Matches: []firewall.Match{
				firewall.MatchSocketTransparent{},
				firewall.MatchSourceAddress{Prefixes: []netip.Prefix{netip.MustParsePrefix("192.0.2.0/24")}},
				firewall.MatchProtocol{Protocol: protoUDP},
			},
			Actions: []firewall.Action{
				firewall.SetMark{Value: 0x1, Mask: 0xFFFFFFFF},
				firewall.Accept{},
			},
		}
		goRules, err := lowerTerm(inetCtx, goTerm)
		if err != nil {
			t.Fatalf("lowerTerm(go-constructed existing): %v", err)
		}
		if len(goRules) != 1 {
			t.Fatalf("len(goRules) = %d, want 1", len(goRules))
		}
		assertLeadingL4ProtoBeforeNFProto(t, goRules[0].exprs, unix.IPPROTO_UDP, unix.NFPROTO_IPV4)
		assertSingleL4Proto(t, goRules[0].exprs)
		assertSingleNFProto(t, goRules[0].exprs, unix.NFPROTO_IPV4)
	})

	t.Run("fail-closed rejections on invalid TProxy inputs", func(t *testing.T) {
		bridgeCtx := &lowerCtx{table: &nftables.Table{Name: "ze_br", Family: nftables.TableFamilyBridge}}
		cases := []struct {
			name string
			ctx  *lowerCtx
			tp   firewall.TProxy
		}{
			{
				name: "zero port",
				ctx:  ipCtx,
				tp:   firewall.TProxy{Port: 0},
			},
			{
				name: "ipv6 address in ip table",
				ctx:  ipCtx,
				tp:   firewall.TProxy{Address: netip.MustParseAddr(testAddrV6), Port: 12345},
			},
			{
				name: "ipv4 address in ip6 table",
				ctx:  ip6Ctx,
				tp:   firewall.TProxy{Address: netip.MustParseAddr(testAddrV4), Port: 12345},
			},
			{
				name: "ipv4-mapped ipv6 address",
				ctx:  inetCtx,
				tp:   firewall.TProxy{Address: netip.MustParseAddr("::ffff:127.0.0.1"), Port: 12345},
			},
			{
				name: "bridge table family",
				ctx:  bridgeCtx,
				tp:   firewall.TProxy{Port: 12345},
			},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				term := &firewall.Term{
					Name:    "bad",
					Matches: []firewall.Match{firewall.MatchProtocol{Protocol: protoTCP}},
					Actions: []firewall.Action{tc.tp},
				}
				if _, err := lowerTerm(tc.ctx, term); err == nil {
					t.Fatalf("lowerTerm(%s) succeeded, want error", tc.name)
				}
			})
		}
	})
}

func assertLeadingL4Proto(t *testing.T, exprs []expr.Any, wantProto byte) {
	t.Helper()
	if len(exprs) < 2 {
		t.Fatalf("len(exprs) = %d, want >= 2", len(exprs))
	}
	wantMeta := &expr.Meta{Key: expr.MetaKeyL4PROTO, Register: 1}
	wantCmp := &expr.Cmp{Op: expr.CmpOpEq, Register: 1, Data: []byte{wantProto}}
	if !reflect.DeepEqual(exprs[0], wantMeta) {
		t.Fatalf("exprs[0] = %#v, want %#v", exprs[0], wantMeta)
	}
	if !reflect.DeepEqual(exprs[1], wantCmp) {
		t.Fatalf("exprs[1] = %#v, want %#v", exprs[1], wantCmp)
	}
}

func assertLeadingL4ProtoBeforeNFProto(t *testing.T, exprs []expr.Any, wantProto, wantNFProto byte) {
	t.Helper()
	assertLeadingL4Proto(t, exprs, wantProto)
	if len(exprs) < 4 {
		t.Fatalf("len(exprs) = %d, want >= 4", len(exprs))
	}
	wantNFMeta := &expr.Meta{Key: expr.MetaKeyNFPROTO, Register: 1}
	wantNFCmp := &expr.Cmp{Op: expr.CmpOpEq, Register: 1, Data: []byte{wantNFProto}}
	if !reflect.DeepEqual(exprs[2], wantNFMeta) {
		t.Fatalf("exprs[2] = %#v, want %#v", exprs[2], wantNFMeta)
	}
	if !reflect.DeepEqual(exprs[3], wantNFCmp) {
		t.Fatalf("exprs[3] = %#v, want %#v", exprs[3], wantNFCmp)
	}
}

func assertSingleL4Proto(t *testing.T, exprs []expr.Any) {
	t.Helper()
	count := 0
	for _, e := range exprs {
		if m, ok := e.(*expr.Meta); ok {
			if m.Key == expr.MetaKeyL4PROTO {
				count++
			}
		}
	}
	if count != 1 {
		t.Fatalf("MetaKeyL4PROTO count = %d, want 1 (must not duplicate hoisted protocol match)", count)
	}
}

func assertSingleNFProto(t *testing.T, exprs []expr.Any, wantNFProto byte) {
	t.Helper()
	count := 0
	for i, e := range exprs {
		m, ok := e.(*expr.Meta)
		if !ok {
			continue
		}
		if m.Key != expr.MetaKeyNFPROTO {
			continue
		}
		count++
		if i+1 >= len(exprs) {
			t.Fatalf("MetaKeyNFPROTO at %d has no following Cmp", i)
		}
		c, ok := exprs[i+1].(*expr.Cmp)
		if !ok || len(c.Data) != 1 || c.Data[0] != wantNFProto {
			t.Fatalf("MetaKeyNFPROTO compare at %d = %#v, want Cmp == %d", i+1, exprs[i+1], wantNFProto)
		}
	}
	if count != 1 {
		t.Fatalf("MetaKeyNFPROTO count = %d, want 1 (must not duplicate nfproto guard)", count)
	}
}

func findTProxyExpr(t *testing.T, exprs []expr.Any) (int, *expr.TProxy) {
	t.Helper()
	for i, e := range exprs {
		if tp, ok := e.(*expr.TProxy); ok {
			return i, tp
		}
	}
	t.Fatalf("no *expr.TProxy found in %#v", exprs)
	return -1, nil
}
