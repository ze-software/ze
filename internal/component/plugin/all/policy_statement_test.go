//go:build ze_bgp

// Design: docs/architecture/core-design.md -- end-to-end BGP policy statement integration with pure-data match lists
// Related: internal/component/bgp/policychain/statement.go -- BGP statement evaluator
// Related: internal/component/bgp/config/peers.go -- PeersFromConfigTree and library chain compilation

package all

import (
	"encoding/binary"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/require"

	bgpconfig "github.com/ze-software/ze/internal/component/bgp/config"
	"github.com/ze-software/ze/internal/component/bgp/filterapi"
	"github.com/ze-software/ze/internal/component/bgp/policychain"
	"github.com/ze-software/ze/internal/component/bgp/policyview"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/bgp/capability"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/family"
)

// TestBGPStatementWithNamedPureDataLists verifies that a full YANG-parsed BGP
// configuration compiling a policy statement referencing pure-data prefix-list,
// as-path-list, and community-match lists evaluates accurately in policychain.
//
// VALIDATES: Named prefix-list, as-path-list, and community-match lists work
// inside policy statement `when` alongside inline `prefix` and `community`
// conditions, and compile cleanly through bgpconfig.PeersFromConfigTree.
// PREVENTS: Wiring drift between pure-data match plugins, YANG schema,
// bgpconfig, and policychain statement compilation.
func TestBGPStatementWithNamedPureDataLists(t *testing.T) {
	family.RegisterTestFamilies()

	const cfgText = `
policy {
	prefix-list BAD-LEN {
		entry too-short { prefix 0.0.0.0/0; le 7; }
		entry too-long { prefix 0.0.0.0/0; ge 25; }
	}
	as-path-list BAD-AS {
		entry "(^| )65500( |$)" { }
	}
	community-match CUSTOMER-TAG {
		entry 65001:100 { }
	}
	statement PEER-IN {
		rule drop-bad-len {
			when { prefix-list BAD-LEN; }
			action deny;
		}
		rule drop-bad-as {
			when { as-path BAD-AS; }
			action deny;
		}
		rule prefer-customer {
			when { community-match CUSTOMER-TAG; }
			set { local-preference 250; }
			action accept;
		}
		rule regional {
			when { prefix 198.51.100.0/22 { le 24; } }
			set { local-preference 150; }
			action accept;
		}
		default deny;
	}
}
bgp {
	router-id 1.2.3.4;
	session { asn { local 65000; } }
	peer upstream {
		connection { remote { ip 10.0.0.1; } local { ip 10.0.0.2; } }
		session { asn { remote 65001; } }
		filter {
			import { filters [ PEER-IN ]; final reject; }
			export { final accept; }
		}
	}
}
`
	tree, err := config.ParseTreeWithYANG(cfgText, nil)
	require.NoError(t, err)

	peers, err := bgpconfig.PeersFromConfigTree(tree)
	require.NoError(t, err)
	require.Len(t, peers, 1)

	chain, ok := peers[0].ImportPolicy.Library().(*policychain.Chain)
	require.True(t, ok, "import policy must compile into a *policychain.Chain")

	ctxID, err := bgpctx.Registry.Register(bgpctx.NewEncodingContext(
		&capability.PeerIdentity{LocalASN: 65000, PeerASN: 65001},
		&capability.EncodingCaps{ASN4: true}, bgpctx.DirectionRecv))
	require.NoError(t, err)

	makeUpdate := func(prefixStr string, asns []uint32, comm uint32) *wireu.WireUpdate {
		p := netip.MustParsePrefix(prefixStr)
		var attrs []byte
		asVal := []byte{0x02, byte(len(asns))}
		for _, asn := range asns {
			asVal = binary.BigEndian.AppendUint32(asVal, asn)
		}
		attrs = append(attrs, 0x40, byte(attribute.AttrASPath), byte(len(asVal)))
		attrs = append(attrs, asVal...)
		if comm != 0 {
			attrs = append(attrs, 0xc0, byte(attribute.AttrCommunity), 4)
			attrs = binary.BigEndian.AppendUint32(attrs, comm)
		}
		payload := binary.BigEndian.AppendUint16([]byte{0, 0}, uint16(len(attrs)))
		payload = append(payload, attrs...)
		addr := p.Addr().As4()
		octets := (p.Bits() + 7) / 8
		payload = append(payload, byte(p.Bits()))
		payload = append(payload, addr[:octets]...)
		return wireu.NewWireUpdate(payload, ctxID)
	}

	for _, tc := range []struct {
		name       string
		prefix     string
		asns       []uint32
		comm       uint32
		wantAccept bool
		wantLP     uint32
	}{
		{"too_short_prefix_denied", "10.0.0.0/6", []uint32{65001}, (65001 << 16) | 100, false, 0},
		{"too_long_prefix_denied", "198.51.100.128/25", []uint32{65001}, (65001 << 16) | 100, false, 0},
		{"bad_as_path_denied", "198.51.100.0/24", []uint32{65001, 65500}, (65001 << 16) | 100, false, 0},
		{"customer_community_match_accepted", "203.0.113.0/24", []uint32{65001}, (65001 << 16) | 100, true, 250},
		{"regional_inline_prefix_accepted", "198.51.100.0/24", []uint32{65001}, 0, true, 150},
		{"unmatched_hits_default_deny", "203.0.113.0/24", []uint32{65001}, 0, false, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var view policyview.View
			view.Reset(makeUpdate(tc.prefix, tc.asns, tc.comm), policyview.Session{})
			defer view.Clear()
			var sets policychain.RunSets
			outcome := chain.Run(&view, &sets)
			require.False(t, outcome.Failed)
			require.Equal(t, tc.wantAccept, outcome.Action == policychain.OutcomeAccept)
			if tc.wantAccept {
				var acc filterapi.ModAccumulator
				require.NoError(t, chain.Apply(&view, &sets, &acc))
				var gotLP uint32
				for _, op := range acc.Ops() {
					if op.Code == uint8(attribute.AttrLocalPref) && op.Action == filterapi.AttrModSet {
						gotLP = binary.BigEndian.Uint32(op.Buf)
					}
				}
				require.Equal(t, tc.wantLP, gotLP)
			}
		})
	}
}
