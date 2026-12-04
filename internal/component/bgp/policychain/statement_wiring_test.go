// Design: docs/architecture/core-design.md -- in-process BGP policy statement and inline prefix condition
// Related: statement.go -- BGP statement evaluator and inline prefix condition registrations
// Related: chain.go -- policychain.Compile and Chain.Run

package policychain_test

import (
	"net/netip"
	"testing"

	"github.com/ze-software/ze/internal/component/bgp/policychain"
	"github.com/ze-software/ze/internal/component/bgp/policyview"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	_ "github.com/ze-software/ze/internal/component/bgp/yang"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/policy"
	_ "github.com/ze-software/ze/internal/component/policy/yang"
	"github.com/ze-software/ze/internal/core/bgp/capability"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/family"
	ribpolicy "github.com/ze-software/ze/internal/core/rib/policy"
)

const (
	testStatementBGPAttach   = "statement-wiring-test bgp import"
	testStatementRouteAttach = "statement-wiring-test rib import"
)

func init() {
	policy.MustRegisterAttachment("bgp", testStatementBGPAttach,
		[]policy.Field{policy.FieldPrefix, policy.FieldFamily}, nil)
	policy.MustRegisterRouteAttachment("test-statement-bgp-parity", testStatementRouteAttach,
		[]policy.Field{policy.FieldPrefix, policy.FieldFamily}, nil)
}

func bgpPrefixUpdate(t *testing.T, prefix netip.Prefix) *wireu.WireUpdate {
	t.Helper()
	addr := prefix.Addr().As4()
	octets := (prefix.Bits() + 7) / 8
	nlri := append([]byte{byte(prefix.Bits())}, addr[:octets]...)
	payload := []byte{0, 0, 0, 0}
	payload = append(payload, nlri...)
	id, err := bgpctx.Registry.Register(bgpctx.NewEncodingContext(
		&capability.PeerIdentity{LocalASN: 65000, PeerASN: 65001},
		&capability.EncodingCaps{ASN4: true}, bgpctx.DirectionRecv))
	if err != nil {
		t.Fatalf("register encoding context: %v", err)
	}
	return wireu.NewWireUpdate(payload, id)
}

// TestStatementInlinePrefixConditionBGPAndLocRIB verifies that one parsed
// policy statement with inline prefix conditions produces identical verdicts
// across BGP policychain and Loc-RIB RouteChain evaluation.
//
// VALIDATES: Inline when { prefix 0.0.0.0/0 { le 7; } } and exact
// when { prefix 192.168.10.0/24; } evaluate identically on BGP UPDATEs and
// Loc-RIB routes.
// PREVENTS: Divergence between BGP and Loc-RIB inline prefix matching or
// silent fallback to /32 upper bounds.
func TestStatementInlinePrefixConditionBGPAndLocRIB(t *testing.T) {
	family.RegisterTestFamilies()
	const cfgText = `
policy {
	statement INLINE-PARITY {
		rule too-short {
			when {
				prefix 0.0.0.0/0 { le 7; }
			}
			action deny;
		}
		rule exact-lan {
			when {
				prefix 192.168.10.0/24;
			}
			action accept;
		}
		default deny;
	}
}
`
	tree, err := config.ParseTreeWithYANG(cfgText, nil)
	if err != nil {
		t.Fatalf("parse config: %v", err)
	}
	policyTree := tree.GetContainer(policy.RootName)
	if policyTree == nil {
		t.Fatal("parsed config missing policy container")
	}
	schema, err := config.YANGSchema()
	if err != nil {
		t.Fatalf("YANGSchema: %v", err)
	}
	policySchema, ok := schema.Get(policy.RootName).(*config.ContainerNode)
	if !ok {
		t.Fatal("policy root is not a container in loaded schema")
	}
	reg, err := policy.BuildRegistry(policyTree, policySchema)
	if err != nil {
		t.Fatalf("BuildRegistry: %v", err)
	}

	bgpChain, err := policychain.Compile(testStatementBGPAttach, reg,
		[]policychain.Member{{Name: "INLINE-PARITY"}}, policy.FinalReject, policychain.Bases{})
	if err != nil {
		t.Fatalf("compile BGP chain: %v", err)
	}
	ribChain, err := policy.CompileRouteChain(testStatementRouteAttach,
		[]string{"INLINE-PARITY"}, policy.FinalReject, policyTree.ToPluginMap())
	if err != nil {
		t.Fatalf("compile Loc-RIB chain: %v", err)
	}

	for _, tc := range []struct {
		prefix     string
		wantAccept bool
	}{
		{"10.0.0.0/6", false},
		{"192.168.10.0/24", true},
		{"192.168.10.0/25", false},
	} {
		t.Run(tc.prefix, func(t *testing.T) {
			prefix := netip.MustParsePrefix(tc.prefix)
			var view policyview.View
			view.Reset(bgpPrefixUpdate(t, prefix), policyview.Session{})
			defer view.Clear()
			var sets policychain.RunSets
			outcome := bgpChain.Run(&view, &sets)
			if outcome.Failed {
				t.Fatalf("BGP chain failed unexpectedly on %s", tc.prefix)
			}
			bgpAccept := outcome.Action == policychain.OutcomeAccept
			if bgpAccept != tc.wantAccept {
				t.Errorf("BGP accept = %v, want %v", bgpAccept, tc.wantAccept)
			}

			verdict := ribChain.Evaluate(ribpolicy.Route{Family: family.IPv4Unicast, Prefix: prefix})
			ribAccept := verdict.Action == ribpolicy.ActionAccept
			if ribAccept != tc.wantAccept {
				t.Errorf("Loc-RIB accept = %v, want %v", ribAccept, tc.wantAccept)
			}
		})
	}
}
