// Design: docs/architecture/meta/filter-community.md -- RFC 7999 BLACKHOLE agreement over egress-modified attributes
// RFC: standards/rfc/short/rfc7999.md -- Section 3.1 bilateral agreement before advertising BLACKHOLE
// Related: blackhole.go -- blackholeCommunitiesRefused and blackholeEgressRefused
// Related: community_filter.go -- blackhole-agreement JudgesFinal declaration and evaluator

package filter_community

import (
	"encoding/binary"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/filterapi"
	"github.com/ze-software/ze/internal/component/bgp/policyview"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

type communityViewRoute struct {
	view *policyview.View
	raw  []byte
}

func (r communityViewRoute) Fields() ([]byte, error) { return nil, nil }
func (r communityViewRoute) Raw() []byte             { return r.raw }
func (r communityViewRoute) Engine() any             { return r.view }

// TestBlackholeAgreementDeclaresFinalJudge verifies that blackhole-agreement
// opts into JudgesFinal and reads the route's community field so the engine
// re-runs it over egress-rewritten bodies (such as policy { statement } adds).
//
// VALIDATES: spec-bgp-one-off-defects-2-bgp-plugins AC-2 declaration wiring.
// PREVENTS: blackhole-agreement running only ahead of export policy or reading
// only the pre-policy raw body.
func TestBlackholeAgreementDeclaresFinalJudge(t *testing.T) {
	var found bool
	for _, decl := range communityFilterDecls() {
		if decl.Name != blackholeFilterName {
			continue
		}
		found = true
		assert.True(t, decl.JudgesFinal, "blackhole-agreement must judge egress-rewritten bodies")
		assert.Contains(t, decl.Reads, policy.FieldCommunity.String(),
			"blackhole-agreement must read the effective community field, not only raw")
	}
	require.True(t, found, "blackhole-agreement declaration must exist")
}

// TestBlackholeAgreementEvaluatesEgressModifiedCommunities proves that
// blackhole-agreement judges the egress COMMUNITIES Ze will transmit (both on
// the fast-path *policyview.View and over forked filter-update Fields JSON)
// even when the received raw payload carried no BLACKHOLE community.
//
// VALIDATES: spec-bgp-one-off-defects-2-bgp-plugins AC-2 -- policy-added
// 65535:666 is withheld from an unagreed bilateral eBGP peer and permitted to
// agreed eBGP, iBGP, and route-server-client peers.
// PREVENTS: inspecting only received route.Raw() bytes and leaking a
// policy-added BLACKHOLE community to an unagreed eBGP neighbor.
func TestBlackholeAgreementEvaluatesEgressModifiedCommunities(t *testing.T) {
	configureReadvertise(t)

	const peerWithoutContainer = "192.0.2.9"

	// Received body has no BLACKHOLE community; rewritten body carries 65535:666.
	untaggedRaw := blackholePayload(uint32(64496)<<16 | 1)
	rewrittenBody := blackholePayload(uint32(attribute.CommunityBlackhole))

	cases := []struct {
		name   string
		dest   filterapi.PeerFilterInfo
		fields string
		want   rpc.FilterAction
	}{
		{
			name:   "unagreed bilateral eBGP withheld when policy adds blackhole",
			dest:   ebgpDest("192.0.2.3"),
			fields: `{"peer-address":"192.0.2.3","ibgp":false,"rs-client":false,"community":["blackhole"]}`,
			want:   sdk.FilterReject,
		},
		{
			name:   "unagreed bilateral eBGP withheld with numeric 65535:666",
			dest:   ebgpDest(peerWithoutContainer),
			fields: `{"peer-address":"192.0.2.9","ibgp":false,"rs-client":false,"community":["65535:666"]}`,
			want:   sdk.FilterReject,
		},
		{
			name:   "agreed bilateral eBGP permitted",
			dest:   ebgpDest("192.0.2.2"),
			fields: `{"peer-address":"192.0.2.2","ibgp":false,"rs-client":false,"community":["blackhole"]}`,
			want:   sdk.FilterAccept,
		},
		{
			name:   "iBGP peer permitted without agreement",
			dest:   filterapi.PeerFilterInfo{Address: netip.MustParseAddr(peerWithoutContainer), IsIBGP: true},
			fields: `{"peer-address":"192.0.2.9","ibgp":true,"rs-client":false,"community":["blackhole"]}`,
			want:   sdk.FilterAccept,
		},
		{
			name:   "route-server client permitted without agreement",
			dest:   filterapi.PeerFilterInfo{Address: netip.MustParseAddr(peerWithoutContainer), RSClient: true},
			fields: `{"peer-address":"192.0.2.9","ibgp":false,"rs-client":true,"community":["blackhole"]}`,
			want:   sdk.FilterAccept,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var view policyview.View
			session := policyview.ExportSession(tc.dest, filterapi.PeerFilterInfo{}, false, filterapi.ExportExplicit)
			view.Reset(wireu.NewWireUpdate(rewrittenBody, 0), session)
			header := rpc.FilterUpdateInput{Filter: blackholeFilterName}

			// Fast path: raw is untagged (as in runFinalJudges chainInput), view holds rewritten body.
			fastRoute := rpc.ViewFilterRoute(&header, communityViewRoute{view: &view, raw: untaggedRaw})
			fastOut, err := evaluateCommunityFilter(&fastRoute)
			require.NoError(t, err, "fast path")
			assert.Equal(t, tc.want, fastOut.Action, "fast path")

			// Forked path: Raw is untagged, Fields holds rewritten communities.
			forkedRoute := rpc.InputFilterRoute(&rpc.FilterUpdateInput{
				Filter: blackholeFilterName,
				Raw:    untaggedRaw,
				Fields: []byte(tc.fields),
			})
			forkedOut, err := evaluateCommunityFilter(&forkedRoute)
			require.NoError(t, err, "forked path")
			assert.Equal(t, tc.want, forkedOut.Action, "forked path")
		})
	}
}

// TestEgressFilterWithholdsEgressTaggedBlackhole verifies that egressFilter
// itself evaluates egress community tag/strip ops when enforcing RFC 7999 §3.1.
//
// VALIDATES: spec-bgp-one-off-defects-2-bgp-plugins AC-2 -- egress tagging
// 65535:666 toward an unagreed eBGP peer is withheld, while agreed eBGP, iBGP,
// and RS-client peers remain permitted.
// PREVENTS: egressFilter checking only the pre-tag payload and letting an
// egress community tag attach 65535:666 toward an unagreed eBGP peer.
func TestEgressFilterWithholdsEgressTaggedBlackhole(t *testing.T) {
	withCleanConfig(t)
	bgpCfg := map[string]any{
		"community": map[string]any{
			"standard": map[string]any{
				"bh": map[string]any{"value": []any{"65535:666"}},
			},
		},
		"filter": map[string]any{
			"export": map[string]any{"filters": []any{"bgp-filter-community:egress"}},
		},
		"peer": map[string]any{
			"unagreed": map[string]any{
				"connection": map[string]any{"remote": map[string]any{"ip": "192.0.2.3"}},
				"filter": map[string]any{
					"egress": map[string]any{"community": map[string]any{"tag": []any{"bh"}}},
				},
			},
			"agreed": map[string]any{
				"connection": map[string]any{"remote": map[string]any{"ip": "192.0.2.2"}},
				"blackhole":  map[string]any{"communities": []any{"blackhole"}},
				"filter": map[string]any{
					"egress": map[string]any{"community": map[string]any{"tag": []any{"bh"}}},
				},
			},
			"internal": map[string]any{
				"connection": map[string]any{"remote": map[string]any{"ip": "192.0.2.4"}},
				"filter": map[string]any{
					"egress": map[string]any{"community": map[string]any{"tag": []any{"bh"}}},
				},
			},
			"rsclient": map[string]any{
				"connection": map[string]any{"remote": map[string]any{"ip": "192.0.2.5"}},
				"filter": map[string]any{
					"egress": map[string]any{"community": map[string]any{"tag": []any{"bh"}}},
				},
			},
		},
	}
	require.NoError(t, configureCommunityFilter(bgpCfg))

	untagged := blackholePayload(uint32(64496)<<16 | 1)

	var modsUnagreed filterapi.ModAccumulator
	assert.False(t, egressFilter(filterapi.PeerFilterInfo{}, filterapi.PeerFilterInfo{
		Name: "unagreed", Address: netip.MustParseAddr("192.0.2.3"),
	}, untagged, nil, &modsUnagreed), "unagreed eBGP peer must not receive egress-tagged BLACKHOLE")

	var modsAgreed filterapi.ModAccumulator
	assert.True(t, egressFilter(filterapi.PeerFilterInfo{}, filterapi.PeerFilterInfo{
		Name: "agreed", Address: netip.MustParseAddr("192.0.2.2"),
	}, untagged, nil, &modsAgreed), "agreed eBGP peer must receive egress-tagged BLACKHOLE")

	var modsIBGP filterapi.ModAccumulator
	assert.True(t, egressFilter(filterapi.PeerFilterInfo{}, filterapi.PeerFilterInfo{
		Name: "internal", Address: netip.MustParseAddr("192.0.2.4"), IsIBGP: true,
	}, untagged, nil, &modsIBGP), "iBGP peer must receive egress-tagged BLACKHOLE")

	var modsRS filterapi.ModAccumulator
	assert.True(t, egressFilter(filterapi.PeerFilterInfo{}, filterapi.PeerFilterInfo{
		Name: "rsclient", Address: netip.MustParseAddr("192.0.2.5"), RSClient: true,
	}, untagged, nil, &modsRS), "route-server client must receive egress-tagged BLACKHOLE")
}

// TestBlackholeEgressRefusedAllocatesNothing verifies the hot-path egress
// helpers allocate zero bytes per route evaluation.
//
// VALIDATES: zero-allocation wire-path discipline on blackholeCommunitiesRefused
// and blackholeEgressRefused.
// PREVENTS: introducing heap allocations on the per-destination export gate.
func TestBlackholeEgressRefusedAllocatesNothing(t *testing.T) {
	configureReadvertise(t)
	var bhWire [4]byte
	binary.BigEndian.PutUint32(bhWire[:], uint32(attribute.CommunityBlackhole))
	var mods filterapi.ModAccumulator
	mods.Op(byte(attribute.AttrCommunity), filterapi.AttrModAdd, bhWire[:])

	set := agreements
	dest := ebgpDest("192.0.2.3")
	allocsComm := testing.AllocsPerRun(100, func() {
		blackholeCommunitiesRefused(set, dest, bhWire[:])
	})
	assert.Zero(t, allocsComm, "blackholeCommunitiesRefused must allocate nothing")

	allocsEgress := testing.AllocsPerRun(100, func() {
		blackholeEgressRefused(set, dest, nil, &mods)
	})
	assert.Zero(t, allocsEgress, "blackholeEgressRefused must allocate nothing")
}
