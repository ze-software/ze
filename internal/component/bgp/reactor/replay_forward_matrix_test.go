// Design: docs/architecture/core-design.md -- Policy Filter Chain: a refresh of a received route runs the forwarding transformation over the input it first read
// Related: replay_forward.go -- replaysForwardInput, replayForwardInput
// Related: replay_forward_test.go -- forwardReplayBatch, replayForward, requireSameSend
// Related: forward_prepolicy_rails_test.go -- newPrePolicyRailFixture, prePolicyRailBody

package reactor

import (
	"bytes"
	"encoding/binary"
	"net/netip"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/filterapi"
	"github.com/ze-software/ze/internal/component/bgp/policychain"
	"github.com/ze-software/ze/internal/component/bgp/policyview"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/component/plugin"
	routepolicy "github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/bgp/nlri"
	"github.com/ze-software/ze/internal/core/bgp/wire"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/instancekey/keytest"
	"github.com/ze-software/ze/internal/core/selector"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	matrixRailGeneral     = "general"
	matrixRailRouteServer = "route-server"
	matrixFieldMED        = "med"
	matrixFieldLocalPref  = "local-preference"
	matrixMetaRoleKey     = "replay-matrix-test-role"
	matrixMetaCustomer    = "customer"
)

var (
	matrixForwardRails = []string{matrixRailGeneral, matrixRailRouteServer}

	// fieldReplayMatrixRole registers a route metadata text field so the export
	// chain reads replayed pre-policy metadata through policyview.MetadataNamed.
	fieldReplayMatrixRole = routepolicy.MustRegisterField(matrixMetaRoleKey, routepolicy.RouteView{})

	// matrixLocalPref150 is LOCAL_PREF 150 (code 5, well-known discretionary).
	matrixLocalPref150 = []byte{0x40, 0x05, 0x04, 0x00, 0x00, 0x00, 0x96}

	// matrixASPathWith4Octet is AS_PATH [65001, 4200000001] in four-octet form,
	// forcing AS_TRANS and AS4_PATH transcoding toward a two-octet destination.
	matrixASPathWith4Octet = makeAttr(0x40, byte(attribute.AttrASPath), asSequence4(65001, 4200000001))

	// matrixASPathWithDestAS is AS_PATH [65001, 65002] in four-octet form, for
	// exercising RS ASOverride toward client AS 65002.
	matrixASPathWithDestAS = makeAttr(0x40, byte(attribute.AttrASPath), asSequence4(65001, 65002))

	matrixSelfAddr4 = netip.MustParseAddr("192.0.2.10")
	matrixExplicit4 = netip.MustParseAddr("192.0.2.50")
	matrixOriginNH4 = netip.MustParseAddr("198.51.100.9")
)

func init() {
	policyview.MustRegisterMetadata(fieldReplayMatrixRole, policyview.MetadataText)
}

// matrixConfigDest configures the fixture's destination peer attributes,
// renegotiating its send context when asn4 is false, and refreshes forward facts.
func matrixConfigDest(t *testing.T, f *ownershipRailFixture, peerAS uint32, rsClient, asOverride, asn4 bool, localAddr netip.Addr) {
	t.Helper()
	f.destination.settings.LocalAS = 65000
	f.destination.settings.GlobalLocalAS = 65000
	f.destination.settings.PeerAS = peerAS
	f.destination.settings.RSClient = rsClient
	f.destination.settings.ASOverride = asOverride
	f.destination.settings.LocalAddress = localAddr
	if !asn4 {
		ctx2 := bgpctx.EncodingContextForASN4(false)
		ctx2ID, err := bgpctx.Registry.Register(ctx2)
		require.NoError(t, err)
		f.destination.sendCtx.Store(ctx2)
		f.destination.sendCtxID = ctx2ID
		f.destination.session.setSendCtxID(ctx2ID)
		f.destination.negotiated.Load().ASN4 = false
		f.destination.session.negotiated = forwardFixtureNegotiation(f.destination)
	}
	f.destination.refreshForwardFacts()
}

// matrixSetExportChain installs a compiled export chain backed by transport on
// the fixture's destination and refreshes its forward facts.
func matrixSetExportChain(t *testing.T, f *ownershipRailFixture, transport *answerTransport, members []policychain.Member) {
	t.Helper()
	f.r.filterTransportSeam = transport
	f.r.orderedEgressSteps = buildOrderedEgressSteps()
	f.destination.settings.ExportPolicy = exportNextHopPolicy(t, members)
	f.destination.refreshForwardFacts()
}

// matrixAttrValue returns the raw value slice of attribute code inside attrs.
func matrixAttrValue(attrs []byte, code attribute.AttributeCode) ([]byte, bool) {
	_, _, val, found := attribute.AttrFind(attrs, code)
	return val, found
}

// matrixMPReachNextHop extracts the raw next-hop octets from MP_REACH_NLRI
// inside attrs (RFC 4760 Section 3: AFI(2), SAFI(1), NH_Len(1), NextHop(N)).
func matrixMPReachNextHop(t *testing.T, attrs []byte) []byte {
	t.Helper()
	val, found := matrixAttrValue(attrs, attribute.AttrMPReachNLRI)
	require.True(t, found, "sent attributes carry no MP_REACH_NLRI: % x", attrs)
	require.GreaterOrEqual(t, len(val), 4, "truncated MP_REACH_NLRI: % x", val)
	nhLen := int(val[3])
	require.GreaterOrEqual(t, len(val), 4+nhLen, "truncated MP_REACH next hop: % x", val)
	return val[4 : 4+nhLen]
}

// matrixUpdateNLRI extracts the legacy IPv4 NLRI section from an UPDATE body.
func matrixUpdateNLRI(t *testing.T, body []byte) []byte {
	t.Helper()
	sections, err := wire.ParseUpdateSections(body)
	require.NoError(t, err)
	return bytes.Clone(sections.NLRI(body))
}

// matrixIngressPathID computes the deterministic destination Path Identifier
// assigned by the forward path for a source peer, received PathID and prefix.
func matrixIngressPathID(t *testing.T, src *Peer, fam family.Family, received uint32, rawPrefix []byte) uint32 {
	t.Helper()
	origin := fwdPathIDFixturePeerOrigin(src)
	if session := src.currentSession(); session != nil {
		origin.connectionID = session.connectionID
	}
	memo := fwdPathIDMemo{origin: origin}
	id, known, err := memo.framed(fam, received, rawPrefix, false)
	require.NoError(t, err)
	require.True(t, known, "an announcement always answers with an identifier")
	return id
}

// TestRefreshForwardedRouteDestinationMatrix forwards a received route across
// every destination rail and ASN-width combination, then refreshes it twice
// through update-route and verifies byte-identical wire attributes.
//
// VALIDATES: AC-4 -- destination rail and ASN-width matrix: iBGP preserves
// AS_PATH, MED and LOCAL_PREF; ordinary non-RS eBGP prepends local AS once
// (never doubled on refresh), removes LOCAL_PREF and suppresses received MED;
// two-octet eBGP re-encodes four-octet AS_PATH with AS_TRANS and AS4_PATH
// identically on refresh; transparent RS clients omit local-AS prepend and keep
// MED while RS configured exceptions (ASOverride, BCP 194 RS prepend control
// community, explicit policy prepend) reproduce their exact first-send AS_PATH
// on refresh without doubling.
// PREVENTS: a refresh losing destination-specific AS_PATH intent, doubling the
// local-AS prepend, skipping RFC 6793 two-octet transcoding, or breaking
// transparent RS versus RS configured exceptions.
func TestRefreshForwardedRouteDestinationMatrix(t *testing.T) {
	t.Run("iBGP destination", func(t *testing.T) {
		raw := []byte{24, 198, 51, 51}
		body := prePolicyRailBody(raw, prePolicyRailOrigin, prePolicyRailPath, prePolicyRailNextHop,
			prePolicyRailMED(42), matrixLocalPref150, prePolicyOpaque)
		wantPath := asSequence4(65001)
		for _, rail := range matrixForwardRails {
			t.Run(rail, func(t *testing.T) {
				f := newPrePolicyRailFixture(t, prePolicyRailAccepting())
				matrixConfigDest(t, f, 65000, false, false, true, matrixSelfAddr4)
				records := recordSentPrePolicy(f.destination.session)
				forwardPrePolicyRail(t, f, rail, body, nil)
				first := awaitSentPrePolicy(t, records)

				gotPath, found := matrixAttrValue(first.sentAttrs, attribute.AttrASPath)
				require.True(t, found)
				require.Equal(t, wantPath, gotPath, "iBGP must not prepend local AS")
				gotMED, found := matrixAttrValue(first.sentAttrs, attribute.AttrMED)
				require.True(t, found, "iBGP must preserve received MED")
				require.Equal(t, []byte{0, 0, 0, 42}, gotMED)
				gotLP, found := matrixAttrValue(first.sentAttrs, attribute.AttrLocalPref)
				require.True(t, found, "iBGP must keep LOCAL_PREF")
				require.Equal(t, []byte{0, 0, 0, 0x96}, gotLP)

				batch := forwardReplayBatch(t, f, family.IPv4Unicast, raw, first)
				for refresh := range 2 {
					require.NoError(t, replayForward(t, f, &batch), "refresh %d", refresh)
					requireSameSend(t, first, awaitSentPrePolicy(t, records))
				}
			})
		}
	})

	t.Run("ordinary non-RS eBGP destination", func(t *testing.T) {
		raw := []byte{24, 198, 51, 52}
		body := prePolicyRailBody(raw, prePolicyRailOrigin, prePolicyRailPath, prePolicyRailNextHop,
			prePolicyRailMED(42), matrixLocalPref150, prePolicyOpaque)
		wantPath := asSequence4(65000, 65001)
		for _, rail := range matrixForwardRails {
			t.Run(rail, func(t *testing.T) {
				f := newPrePolicyRailFixture(t, prePolicyRailAccepting())
				matrixConfigDest(t, f, 65002, false, false, true, matrixSelfAddr4)
				records := recordSentPrePolicy(f.destination.session)
				forwardPrePolicyRail(t, f, rail, body, nil)
				first := awaitSentPrePolicy(t, records)

				gotPath, found := matrixAttrValue(first.sentAttrs, attribute.AttrASPath)
				require.True(t, found)
				require.Equal(t, wantPath, gotPath, "ordinary eBGP must prepend local AS once")
				_, found = matrixAttrValue(first.sentAttrs, attribute.AttrLocalPref)
				require.False(t, found, "ordinary eBGP must remove LOCAL_PREF")
				_, found = matrixAttrValue(first.sentAttrs, attribute.AttrMED)
				require.False(t, found, "ordinary eBGP must suppress received MED")

				batch := forwardReplayBatch(t, f, family.IPv4Unicast, raw, first)
				for refresh := range 2 {
					require.NoError(t, replayForward(t, f, &batch), "refresh %d", refresh)
					again := awaitSentPrePolicy(t, records)
					requireSameSend(t, first, again)
					againPath, ok := matrixAttrValue(again.sentAttrs, attribute.AttrASPath)
					require.True(t, ok)
					require.Equal(t, wantPath, againPath, "refresh %d must not double local AS", refresh)
				}
			})
		}
	})

	t.Run("two-octet ASN destination", func(t *testing.T) {
		raw := []byte{24, 198, 51, 53}
		body := prePolicyRailBody(raw, prePolicyRailOrigin, matrixASPathWith4Octet, prePolicyRailNextHop, prePolicyOpaque)
		// RFC 6793 Section 4.2.2: two-octet AS_PATH replaces 4200000001 with AS_TRANS (23456 = 0x5ba0).
		wantPath2 := []byte{0x02, 0x03, 0xfd, 0xe8, 0xfd, 0xe9, 0x5b, 0xa0}
		for _, rail := range matrixForwardRails {
			t.Run(rail, func(t *testing.T) {
				f := newPrePolicyRailFixture(t, prePolicyRailAccepting())
				matrixConfigDest(t, f, 65002, false, false, false, matrixSelfAddr4)
				records := recordSentPrePolicy(f.destination.session)
				forwardPrePolicyRail(t, f, rail, body, nil)
				first := awaitSentPrePolicy(t, records)

				gotPath, found := matrixAttrValue(first.sentAttrs, attribute.AttrASPath)
				require.True(t, found)
				require.Equal(t, wantPath2, gotPath, "two-octet eBGP must transcode 4-octet AS to AS_TRANS")
				gotAS4, found := matrixAttrValue(first.sentAttrs, attribute.AttrAS4Path)
				require.True(t, found, "two-octet eBGP must emit AS4_PATH for 4-octet AS")
				require.Equal(t, asSequence4(65000, 65001, 4200000001), gotAS4)

				batch := forwardReplayBatch(t, f, family.IPv4Unicast, raw, first)
				for refresh := range 2 {
					require.NoError(t, replayForward(t, f, &batch), "refresh %d", refresh)
					requireSameSend(t, first, awaitSentPrePolicy(t, records))
				}
			})
		}
	})

	t.Run("transparent RS client", func(t *testing.T) {
		raw := []byte{24, 198, 51, 54}
		body := prePolicyRailBody(raw, prePolicyRailOrigin, prePolicyRailPath, prePolicyRailNextHop,
			prePolicyRailMED(42), matrixLocalPref150)
		wantPath := asSequence4(65001)
		for _, rail := range matrixForwardRails {
			t.Run(rail, func(t *testing.T) {
				f := newPrePolicyRailFixture(t, prePolicyRailAccepting())
				f.source.settings.RSClient = true
				f.source.settings.GlobalLocalAS = 65000
				f.source.refreshForwardFacts()
				matrixConfigDest(t, f, 65002, true, false, true, matrixSelfAddr4)
				f.destination.settings.ExportPolicy = exportNextHopPolicy(t, []policychain.Member{
					{Name: exportNHFilter, Plugin: answerPlugin},
					{Name: policychain.BuiltinNextHopAuto, AutoDefault: true},
				})
				f.destination.refreshForwardFacts()

				records := recordSentPrePolicy(f.destination.session)
				forwardPrePolicyRail(t, f, rail, body, nil)
				first := awaitSentPrePolicy(t, records)

				gotPath, found := matrixAttrValue(first.sentAttrs, attribute.AttrASPath)
				require.True(t, found)
				require.Equal(t, wantPath, gotPath, "transparent RS client must skip local-AS prepend")
				gotMED, found := matrixAttrValue(first.sentAttrs, attribute.AttrMED)
				require.True(t, found, "transparent RS client must preserve received MED")
				require.Equal(t, []byte{0, 0, 0, 42}, gotMED)
				gotNH, found := matrixAttrValue(first.sentAttrs, attribute.AttrNextHop)
				require.True(t, found)
				require.Equal(t, prePolicyRailNextHop[3:], gotNH, "transparent RS client must preserve NEXT_HOP under next-hop:auto")

				batch := forwardReplayBatch(t, f, family.IPv4Unicast, raw, first)
				for refresh := range 2 {
					require.NoError(t, replayForward(t, f, &batch), "refresh %d", refresh)
					requireSameSend(t, first, awaitSentPrePolicy(t, records))
				}
			})
		}
	})

	t.Run("RS configured exceptions", func(t *testing.T) {
		t.Run("ASOverride", func(t *testing.T) {
			raw := []byte{24, 198, 51, 55}
			body := prePolicyRailBody(raw, prePolicyRailOrigin, matrixASPathWithDestAS, prePolicyRailNextHop)
			wantPath := asSequence4(65001, 65000)
			for _, rail := range matrixForwardRails {
				t.Run(rail, func(t *testing.T) {
					f := newPrePolicyRailFixture(t, prePolicyRailAccepting())
					f.source.settings.RSClient = true
					f.source.settings.GlobalLocalAS = 65000
					f.source.refreshForwardFacts()
					matrixConfigDest(t, f, 65002, true, true, true, matrixSelfAddr4)

					records := recordSentPrePolicy(f.destination.session)
					forwardPrePolicyRail(t, f, rail, body, nil)
					first := awaitSentPrePolicy(t, records)

					gotPath, found := matrixAttrValue(first.sentAttrs, attribute.AttrASPath)
					require.True(t, found)
					require.Equal(t, wantPath, gotPath, "RS ASOverride replaces client AS with local AS without protocol prepend")

					batch := forwardReplayBatch(t, f, family.IPv4Unicast, raw, first)
					for refresh := range 2 {
						require.NoError(t, replayForward(t, f, &batch), "refresh %d", refresh)
						requireSameSend(t, first, awaitSentPrePolicy(t, records))
					}
				})
			}
		})

		t.Run("RS prepend control community", func(t *testing.T) {
			raw := []byte{24, 198, 51, 56}
			largeComm := makeAttr(0xc0, byte(attribute.AttrLargeCommunity), rsLarge(65000, 101, 65002))
			body := prePolicyRailBody(raw, prePolicyRailOrigin, prePolicyRailPath, prePolicyRailNextHop, largeComm)
			wantPath := asSequence4(65000, 65001)
			for _, rail := range matrixForwardRails {
				t.Run(rail, func(t *testing.T) {
					f := newPrePolicyRailFixture(t, prePolicyRailAccepting())
					f.source.settings.RSClient = true
					f.source.settings.GlobalLocalAS = 65000
					f.source.refreshForwardFacts()
					matrixConfigDest(t, f, 65002, true, false, true, matrixSelfAddr4)

					records := recordSentPrePolicy(f.destination.session)
					forwardPrePolicyRail(t, f, rail, body, nil)
					first := awaitSentPrePolicy(t, records)

					gotPath, found := matrixAttrValue(first.sentAttrs, attribute.AttrASPath)
					require.True(t, found)
					require.Equal(t, wantPath, gotPath, "RS control community must prepend RS AS once")
					_, found = matrixAttrValue(first.sentAttrs, attribute.AttrLargeCommunity)
					require.False(t, found, "consumed RS control community must be stripped")

					batch := forwardReplayBatch(t, f, family.IPv4Unicast, raw, first)
					for refresh := range 2 {
						require.NoError(t, replayForward(t, f, &batch), "refresh %d", refresh)
						requireSameSend(t, first, awaitSentPrePolicy(t, records))
					}
				})
			}
		})

		t.Run("RS explicit policy prepend", func(t *testing.T) {
			raw := []byte{24, 198, 51, 57}
			body := prePolicyRailBody(raw, prePolicyRailOrigin, prePolicyRailPath, prePolicyRailNextHop)
			wantPath := asSequence4(65000, 65000, 65001)
			for _, rail := range matrixForwardRails {
				t.Run(rail, func(t *testing.T) {
					f := newPrePolicyRailFixture(t, aspathEditTransport(t, "as-path-prepend 2"))
					f.source.settings.RSClient = true
					f.source.settings.GlobalLocalAS = 65000
					f.source.refreshForwardFacts()
					matrixConfigDest(t, f, 65002, true, false, true, matrixSelfAddr4)

					records := recordSentPrePolicy(f.destination.session)
					forwardPrePolicyRail(t, f, rail, body, nil)
					first := awaitSentPrePolicy(t, records)

					gotPath, found := matrixAttrValue(first.sentAttrs, attribute.AttrASPath)
					require.True(t, found)
					require.Equal(t, wantPath, gotPath, "RS client explicit export prepend applies policy copies only")

					batch := forwardReplayBatch(t, f, family.IPv4Unicast, raw, first)
					for refresh := range 2 {
						require.NoError(t, replayForward(t, f, &batch), "refresh %d", refresh)
						requireSameSend(t, first, awaitSentPrePolicy(t, records))
					}
				})
			}
		})
	})
}

// TestRefreshReceivedProvenanceMatrix exercises attribute provenance, registered
// export metadata, trailing next-hop:auto (forwarded vs local, unchanged vs
// changed raw override), explicit next-hop intents and VPN RD next hops across
// first send and refresh.
//
// VALIDATES: AC-2, AC-4 -- received MED is preserved on iBGP and suppressed on
// eBGP while policy-set MED is emitted on both first send and refresh;
// LOCAL_PREF is removed on eBGP even when policy sets it; registered route
// metadata carried in PrePolicyMeta reaches the export chain on refresh;
// trailing next-hop:auto rewrites forwarded eBGP to self while preserving a
// locally originated explicit next hop; a raw override that changes next-hop
// skips trailing auto while an unchanged raw next-hop still applies trailing
// auto; explicit next-hop:unchanged, next-hop:self and explicit IP reproduce
// identically; VPNv4 (12-octet) and VPNv6 (24-octet) next hops with 8-octet
// route distinguishers survive refresh byte-exact.
// PREVENTS: refresh losing received vs policy-authored attribute provenance,
// dropping registered policy metadata, misapplying trailing next-hop:auto, or
// truncating VPN route-distinguisher next hops.
func TestRefreshReceivedProvenanceMatrix(t *testing.T) {
	t.Run("MED provenance: iBGP preserve vs eBGP suppress vs eBGP policy-set", func(t *testing.T) {
		raw := []byte{24, 198, 51, 61}
		bodyWithMED := prePolicyRailBody(raw, prePolicyRailOrigin, prePolicyRailPath, prePolicyRailNextHop, prePolicyRailMED(42))
		bodyNoMED := prePolicyRailBody(raw, prePolicyRailOrigin, prePolicyRailPath, prePolicyRailNextHop)

		for _, tc := range []struct {
			name            string
			peerAS          uint32
			omitReceivedMED bool
			setsMED         uint32
			wantMED         []byte
		}{
			{name: "iBGP preserves received MED", peerAS: 65000, wantMED: []byte{0, 0, 0, 42}},
			{name: "eBGP suppresses received MED", peerAS: 65002, wantMED: nil},
			{name: "eBGP emits policy-changed MED", peerAS: 65002, setsMED: 99, wantMED: []byte{0, 0, 0, 99}},
			{name: "eBGP emits locally set MED when none received", peerAS: 65002, omitReceivedMED: true, setsMED: 42, wantMED: []byte{0, 0, 0, 42}},
		} {
			t.Run(tc.name, func(t *testing.T) {
				body := bodyWithMED
				if tc.omitReceivedMED {
					body = bodyNoMED
				}
				transport := prePolicyRailAccepting()
				if tc.setsMED != 0 {
					val := strconv.FormatUint(uint64(tc.setsMED), 10)
					transport = &answerTransport{
						reads: []string{rpc.FilterFieldRaw},
						sets:  []string{matrixFieldMED},
						answer: func(rpc.FilterUpdateInput) rpc.FilterUpdateOutput {
							return answerSet(matrixFieldMED, val)
						},
					}
				}
				f := newPrePolicyRailFixture(t, prePolicyRailAccepting())
				matrixConfigDest(t, f, tc.peerAS, false, false, true, matrixSelfAddr4)
				matrixSetExportChain(t, f, transport, []policychain.Member{{Name: exportNHFilter, Plugin: answerPlugin}})
				records := recordSentPrePolicy(f.destination.session)

				forwardPrePolicyRail(t, f, matrixRailGeneral, body, nil)
				first := awaitSentPrePolicy(t, records)
				gotMED, found := matrixAttrValue(first.sentAttrs, attribute.AttrMED)
				if tc.wantMED == nil {
					require.False(t, found, "received MED must be suppressed on eBGP")
				} else {
					require.True(t, found, "MED must be present")
					require.Equal(t, tc.wantMED, gotMED)
				}

				batch := forwardReplayBatch(t, f, family.IPv4Unicast, raw, first)
				require.NoError(t, replayForward(t, f, &batch))
				requireSameSend(t, first, awaitSentPrePolicy(t, records))
			})
		}
	})

	t.Run("eBGP removes LOCAL_PREF even when policy sets it", func(t *testing.T) {
		raw := []byte{24, 198, 51, 62}
		body := prePolicyRailBody(raw, prePolicyRailOrigin, prePolicyRailPath, prePolicyRailNextHop, matrixLocalPref150)
		transport := &answerTransport{
			reads: []string{rpc.FilterFieldRaw},
			sets:  []string{matrixFieldLocalPref},
			answer: func(rpc.FilterUpdateInput) rpc.FilterUpdateOutput {
				return answerSet(matrixFieldLocalPref, "250")
			},
		}
		f := newPrePolicyRailFixture(t, prePolicyRailAccepting())
		matrixConfigDest(t, f, 65002, false, false, true, matrixSelfAddr4)
		matrixSetExportChain(t, f, transport, []policychain.Member{{Name: exportNHFilter, Plugin: answerPlugin}})
		records := recordSentPrePolicy(f.destination.session)

		forwardPrePolicyRail(t, f, matrixRailGeneral, body, nil)
		first := awaitSentPrePolicy(t, records)
		_, found := matrixAttrValue(first.sentAttrs, attribute.AttrLocalPref)
		require.False(t, found, "RFC 4271 Section 5.1.5: eBGP must strip LOCAL_PREF even when policy sets it")

		batch := forwardReplayBatch(t, f, family.IPv4Unicast, raw, first)
		require.NoError(t, replayForward(t, f, &batch))
		again := awaitSentPrePolicy(t, records)
		requireSameSend(t, first, again)
		_, found = matrixAttrValue(again.sentAttrs, attribute.AttrLocalPref)
		require.False(t, found, "refresh must also strip policy-set LOCAL_PREF on eBGP")
	})

	t.Run("registered policy metadata read by export chain on refresh", func(t *testing.T) {
		raw := []byte{24, 198, 51, 63}
		body := prePolicyRailBody(raw, prePolicyRailOrigin, prePolicyRailPath, prePolicyRailNextHop)
		var observed []string
		transport := &answerTransport{
			reads: []string{matrixMetaRoleKey},
			sets:  []string{matrixFieldMED},
			answer: func(in rpc.FilterUpdateInput) rpc.FilterUpdateOutput {
				fields := string(in.Fields)
				observed = append(observed, fields)
				if strings.Contains(fields, strconv.Quote(matrixMetaCustomer)) {
					return answerSet(matrixFieldMED, "77")
				}
				return rpc.FilterUpdateOutput{Action: rpc.FilterReject}
			},
		}
		f := newPrePolicyRailFixture(t, prePolicyRailAccepting())
		matrixConfigDest(t, f, 65002, false, false, true, matrixSelfAddr4)
		matrixSetExportChain(t, f, transport, []policychain.Member{{Name: exportNHFilter, Plugin: answerPlugin}})
		records := recordSentPrePolicy(f.destination.session)

		firstMeta := map[string]any{matrixMetaRoleKey: matrixMetaCustomer}
		forwardPrePolicyRail(t, f, matrixRailGeneral, body, firstMeta)
		first := awaitSentPrePolicy(t, records)
		gotMED, found := matrixAttrValue(first.sentAttrs, attribute.AttrMED)
		require.True(t, found, "metadata-matching filter must emit MED 77 on first send")
		require.Equal(t, []byte{0, 0, 0, 77}, gotMED)
		require.Equal(t, matrixMetaCustomer, first.meta[matrixMetaRoleKey])

		batch := forwardReplayBatch(t, f, family.IPv4Unicast, raw, first)
		batch.PrePolicyMeta = map[string]any{matrixMetaRoleKey: matrixMetaCustomer}
		require.NoError(t, replayForward(t, f, &batch))
		again := awaitSentPrePolicy(t, records)
		requireSameSend(t, first, again)
		require.Equal(t, matrixMetaCustomer, again.meta[matrixMetaRoleKey])
		require.Len(t, observed, 2, "export chain must evaluate both first send and refresh")
		require.Contains(t, observed[1], strconv.Quote(matrixMetaCustomer), "refresh export chain must read PrePolicyMeta")
	})

	t.Run("trailing next-hop:auto on forwarded vs locally originated", func(t *testing.T) {
		members := []policychain.Member{
			{Name: exportNHFilter, Plugin: answerPlugin},
			{Name: policychain.BuiltinNextHopAuto, AutoDefault: true},
		}

		t.Run("forwarded eBGP rewrites to self", func(t *testing.T) {
			raw := []byte{24, 198, 51, 64}
			body := prePolicyRailBody(raw, prePolicyRailOrigin, prePolicyRailPath, prePolicyRailNextHop)
			f := newPrePolicyRailFixture(t, prePolicyRailAccepting())
			matrixConfigDest(t, f, 65002, false, false, true, matrixSelfAddr4)
			matrixSetExportChain(t, f, prePolicyRailAccepting(), members)
			records := recordSentPrePolicy(f.destination.session)

			forwardPrePolicyRail(t, f, matrixRailGeneral, body, nil)
			first := awaitSentPrePolicy(t, records)
			gotNH, found := matrixAttrValue(first.sentAttrs, attribute.AttrNextHop)
			require.True(t, found)
			require.Equal(t, matrixSelfAddr4.AsSlice(), gotNH, "forwarded eBGP under trailing next-hop:auto rewrites to self")

			batch := forwardReplayBatch(t, f, family.IPv4Unicast, raw, first)
			require.NoError(t, replayForward(t, f, &batch))
			requireSameSend(t, first, awaitSentPrePolicy(t, records))
		})

		t.Run("locally originated eBGP preserves explicit next hop", func(t *testing.T) {
			raw := []byte{24, 198, 51, 65}
			held, err := nlri.NewWireNLRI(family.IPv4Unicast, raw, false)
			require.NoError(t, err)
			f := newPrePolicyRailFixture(t, prePolicyRailAccepting())
			matrixConfigDest(t, f, 65002, false, false, true, matrixSelfAddr4)
			matrixSetExportChain(t, f, prePolicyRailAccepting(), members)
			records := recordSentPrePolicy(f.destination.session)

			origAttrs := append(bytes.Clone(prePolicyRailOrigin), prePolicyRailPath...)
			firstBatch := bgptypes.NLRIBatch{
				Family:  family.IPv4Unicast,
				NLRIs:   []nlri.NLRI{held},
				NextHop: bgptypes.NewNextHopExplicit(matrixOriginNH4),
				Wire:    attribute.NewAttributesWire(origAttrs, bgpctx.APIContextID),
			}
			require.NoError(t, replayForward(t, f, &firstBatch))
			first := awaitSentPrePolicy(t, records)
			require.Equal(t, wireu.PrePolicyRailAnnounce, first.input.Rail)
			gotNH, found := matrixAttrValue(first.sentAttrs, attribute.AttrNextHop)
			require.True(t, found)
			require.Equal(t, matrixOriginNH4.AsSlice(), gotNH, "locally originated route under trailing next-hop:auto preserves explicit next hop")

			destination := f.destination.session
			destination.writeMu.Lock()
			receipt := destination.sentReceipt.MessageID()
			destination.writeMu.Unlock()
			require.NotZero(t, receipt)

			refreshBatch := bgptypes.NLRIBatch{
				Family:           family.IPv4Unicast,
				NLRIs:            []nlri.NLRI{held},
				NextHop:          bgptypes.NewNextHopExplicit(matrixOriginNH4),
				Wire:             attribute.NewAttributesWire(first.sentAttrs, bgpctx.APIContextID),
				PrePolicy:        replayedInput(t, first),
				Replay:           bgptypes.ReplayRefresh,
				SentOwnerMessage: receipt,
			}
			require.NoError(t, replayForward(t, f, &refreshBatch))
			again := awaitSentPrePolicy(t, records)
			require.Equal(t, wireu.PrePolicyRailAnnounce, again.input.Rail)
			require.Equal(t, first.sentAttrs, again.sentAttrs, "local refresh must preserve originated attributes and next hop")
			requireSamePrePolicy(t, replayedInput(t, first), replayedInput(t, again))
		})
	})

	t.Run("raw override next hop: changed skips trailing auto vs unchanged applies trailing auto", func(t *testing.T) {
		members := []policychain.Member{
			{Name: exportNHFilter, Plugin: answerPlugin},
			{Name: policychain.BuiltinNextHopAuto, AutoDefault: true},
		}

		t.Run("changed raw next hop skips trailing auto", func(t *testing.T) {
			raw := []byte{24, 198, 51, 66}
			body := prePolicyRailBody(raw, prePolicyRailOrigin, prePolicyRailPath, prePolicyRailNextHop)
			f := newPrePolicyRailFixture(t, prePolicyRailAccepting())
			matrixConfigDest(t, f, 65002, false, false, true, matrixSelfAddr4)
			rawReply := rawLibraryEdit(t, f.r, body, func(mods *filterapi.ModAccumulator) {
				mods.OpCopy(uint8(attribute.AttrNextHop), filterapi.AttrModSet, matrixExplicit4.AsSlice())
			})
			transport := &answerTransport{
				reads:  []string{rpc.FilterFieldRaw},
				sets:   []string{exportNHField},
				answer: func(rpc.FilterUpdateInput) rpc.FilterUpdateOutput { return rawReply },
			}
			matrixSetExportChain(t, f, transport, members)
			records := recordSentPrePolicy(f.destination.session)

			forwardPrePolicyRail(t, f, matrixRailGeneral, body, nil)
			first := awaitSentPrePolicy(t, records)
			gotNH, found := matrixAttrValue(first.sentAttrs, attribute.AttrNextHop)
			require.True(t, found)
			require.Equal(t, matrixExplicit4.AsSlice(), gotNH, "changed raw override next hop must skip trailing auto")

			batch := forwardReplayBatch(t, f, family.IPv4Unicast, raw, first)
			require.NoError(t, replayForward(t, f, &batch))
			requireSameSend(t, first, awaitSentPrePolicy(t, records))
		})

		t.Run("unchanged raw next hop still applies trailing auto", func(t *testing.T) {
			raw := []byte{24, 198, 51, 67}
			body := prePolicyRailBody(raw, prePolicyRailOrigin, prePolicyRailPath, prePolicyRailNextHop)
			f := newPrePolicyRailFixture(t, prePolicyRailAccepting())
			matrixConfigDest(t, f, 65002, false, false, true, matrixSelfAddr4)
			rawReply := rawLibraryEdit(t, f.r, body, func(mods *filterapi.ModAccumulator) {
				mods.OpCopy(uint8(attribute.AttrMED), filterapi.AttrModSet, []byte{0, 0, 0, 88})
			})
			transport := &answerTransport{
				reads:  []string{rpc.FilterFieldRaw},
				sets:   []string{matrixFieldMED},
				answer: func(rpc.FilterUpdateInput) rpc.FilterUpdateOutput { return rawReply },
			}
			matrixSetExportChain(t, f, transport, members)
			records := recordSentPrePolicy(f.destination.session)

			forwardPrePolicyRail(t, f, matrixRailGeneral, body, nil)
			first := awaitSentPrePolicy(t, records)
			gotNH, found := matrixAttrValue(first.sentAttrs, attribute.AttrNextHop)
			require.True(t, found)
			require.Equal(t, matrixSelfAddr4.AsSlice(), gotNH, "unchanged raw override next hop must still apply trailing auto on eBGP")
			gotMED, found := matrixAttrValue(first.sentAttrs, attribute.AttrMED)
			require.True(t, found)
			require.Equal(t, []byte{0, 0, 0, 88}, gotMED)

			batch := forwardReplayBatch(t, f, family.IPv4Unicast, raw, first)
			require.NoError(t, replayForward(t, f, &batch))
			requireSameSend(t, first, awaitSentPrePolicy(t, records))
		})
	})

	t.Run("explicit next-hop choices", func(t *testing.T) {
		for _, tc := range []struct {
			name   string
			peerAS uint32
			setup  func(t *testing.T, f *ownershipRailFixture)
			wantNH []byte
		}{
			{
				name:   "next-hop:unchanged on eBGP",
				peerAS: 65002,
				setup: func(_ *testing.T, f *ownershipRailFixture) {
					f.destination.settings.ExportPolicy = setExportNextHopUnchanged(f.destination.settings.ExportPolicy)
					f.destination.refreshForwardFacts()
				},
				wantNH: prePolicyRailNextHop[3:],
			},
			{
				name:   "next-hop:self on iBGP",
				peerAS: 65000,
				setup: func(_ *testing.T, f *ownershipRailFixture) {
					f.destination.settings.ExportPolicy = setExportNextHopSelf(f.destination.settings.ExportPolicy)
					f.destination.refreshForwardFacts()
				},
				wantNH: matrixSelfAddr4.AsSlice(),
			},
			{
				name:   "explicit IP on eBGP",
				peerAS: 65002,
				setup: func(t *testing.T, f *ownershipRailFixture) {
					attachExplicitNextHop(t, f.r, f.destination, matrixExplicit4)
				},
				wantNH: matrixExplicit4.AsSlice(),
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				raw := []byte{24, 198, 51, 68}
				body := prePolicyRailBody(raw, prePolicyRailOrigin, prePolicyRailPath, prePolicyRailNextHop)
				f := newPrePolicyRailFixture(t, prePolicyRailAccepting())
				matrixConfigDest(t, f, tc.peerAS, false, false, true, matrixSelfAddr4)
				tc.setup(t, f)
				records := recordSentPrePolicy(f.destination.session)

				forwardPrePolicyRail(t, f, matrixRailGeneral, body, nil)
				first := awaitSentPrePolicy(t, records)
				gotNH, found := matrixAttrValue(first.sentAttrs, attribute.AttrNextHop)
				require.True(t, found)
				require.Equal(t, tc.wantNH, gotNH)

				batch := forwardReplayBatch(t, f, family.IPv4Unicast, raw, first)
				require.NoError(t, replayForward(t, f, &batch))
				requireSameSend(t, first, awaitSentPrePolicy(t, records))
			})
		}
	})

	t.Run("VPN next hop with 8-octet RD", func(t *testing.T) {
		rd := []byte{0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00}
		for _, tc := range []struct {
			name    string
			fam     family.Family
			nextHop []byte
		}{
			{
				name:    "IPv4 VPN 12-octet next hop",
				fam:     family.Family{AFI: family.AFIIPv4, SAFI: family.SAFIVPN},
				nextHop: append(bytes.Clone(rd), netip.MustParseAddr("10.0.0.1").AsSlice()...),
			},
			{
				name:    "IPv6 VPN 24-octet next hop",
				fam:     family.Family{AFI: family.AFIIPv6, SAFI: family.SAFIVPN},
				nextHop: append(bytes.Clone(rd), netip.MustParseAddr("2001:db8::1").AsSlice()...),
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				raw := ownershipRailNative(tc.fam, 0, 1, false, 0)[4:]
				field := append([]byte{byte(tc.fam.AFI >> 8), byte(tc.fam.AFI), byte(tc.fam.SAFI), byte(len(tc.nextHop))}, tc.nextHop...)
				mpValue := append(bytes.Clone(field), 0)
				mpValue = append(mpValue, raw...)
				// Compact 1-octet length header matches RFC 4760 canonical framing on writeRelayPayload.
				reach := append([]byte{0x80, 14, byte(len(mpValue))}, mpValue...)
				body := prePolicyRailBody(nil, prePolicyRailOrigin, prePolicyRailPath, prePolicyRailMED(48), reach)

				f := newPrePolicyRailFixture(t, prePolicyRailAccepting())
				f.destination.negotiated.Load().families[tc.fam] = true
				f.destination.session.negotiated = forwardFixtureNegotiation(f.destination)
				f.destination.refreshForwardFacts()
				records := recordSentPrePolicy(f.destination.session)

				forwardPrePolicyRail(t, f, matrixRailGeneral, body, nil)
				first := awaitSentPrePolicy(t, records)
				require.Equal(t, field, first.input.MPNextHop, "first send must capture the full VPN MP next-hop field")
				require.Equal(t, tc.nextHop, matrixMPReachNextHop(t, first.sentAttrs), "first send must emit the 8-octet RD plus address")

				batch := forwardReplayBatch(t, f, tc.fam, raw, first)
				require.NoError(t, replayForward(t, f, &batch))
				again := awaitSentPrePolicy(t, records)
				requireSameSend(t, first, again)
				require.Equal(t, field, again.input.MPNextHop)
				require.Equal(t, tc.nextHop, matrixMPReachNextHop(t, again.sentAttrs), "refresh must preserve the VPN RD next hop byte-exact")
			})
		}
	})
}

// TestRefreshForwardBoundAndAddPath exercises the bound live-source refresh
// request path and the ADD-PATH source/destination framing matrix, including
// fail-closed behavior on unrecorded or mismatched source Path Identifiers.
//
// VALIDATES: AC-4 -- a bound refresh request (`OriginProducerFromContext` +
// `newBoundForwardRequest` + `stage`) for a live source with a destination
// update grant reproduces first-send bytes; ADD-PATH source and destination
// combinations preserve deterministic destination PathID mapping across first
// send and refresh, refuse an unrecorded ADD-PATH framing with
// `errRelayNLRIFraming`, and write nothing when a replayed source PathID does
// not match the held destination PathID.
// PREVENTS: bound live refreshes failing or diverging from first-send bytes,
// ADD-PATH refreshes corrupting or inventing Path Identifiers, or a mismatched
// source PathID overwriting an unrelated destination path.
func TestRefreshForwardBoundAndAddPath(t *testing.T) {
	t.Run("bound request with live source and grant", func(t *testing.T) {
		raw := []byte{24, 198, 51, 71}
		body := prePolicyRailBody(raw, prePolicyRailOrigin, prePolicyRailPath, prePolicyRailNextHop, prePolicyOpaque)
		f := newPrePolicyRailFixture(t, aspathEditTransport(t, "as-path-prepend 2"))
		matrixConfigDest(t, f, 65002, false, false, true, matrixSelfAddr4)
		records := recordSentPrePolicy(f.destination.session)

		forwardPrePolicyRail(t, f, matrixRailGeneral, body, nil)
		first := awaitSentPrePolicy(t, records)
		f.flush(t)
		batch := forwardReplayBatch(t, f, family.IPv4Unicast, raw, first)

		done := make(chan struct{})
		t.Cleanup(func() { close(done) })
		owner, err := plugin.NewSelectedOwner(plugin.SenderOf(keytest.Default(rsFixtureRelay)), done, nil)
		require.NoError(t, err)

		addTestPeerBusGrant(f.source.settings, sourceLeaseGrant(rsFixtureRelay))
		addTestPeerBusGrant(f.destination.settings, testPeerEndpointGrant{Name: rsFixtureRelay, Send: []string{"update"}})
		publishTestBusGraph(t, f.r)
		f.destination.refreshForwardFacts()
		session := f.destination.session
		if session.initialReplay.Load() == 0 {
			session.initialReplay.Store(73)
		}
		f.destination.establishedSession.Store(session)
		sender, err := plugin.SenderOf(keytest.Default(rsFixtureRelay)).WithDestination(f.destination.sourceOwner, session.initialReplay.Load())
		require.NoError(t, err)

		api := &reactorAPIAdapter{r: f.r}
		destination := selector.Addr(f.destination.Settings().Address)
		written := len(f.conn.written())

		// Bound sender without OriginProducerFromContext fails closed.
		var missingProducer rpc.UpdateRouteOutput
		require.Error(t, api.announceNLRIBatch(t.Context(), destination, batch, sender, &missingProducer))
		f.flush(t)
		require.Len(t, f.conn.written(), written, "bound refresh without origin producer must write nothing")

		var output rpc.UpdateRouteOutput
		boundCtx := plugin.WithOriginProducerContext(t.Context(), owner, nil)
		require.NoError(t, api.announceNLRIBatch(boundCtx, destination, batch, sender, &output))
		require.Equal(t, uint32(1), output.Announced)
		requireSameSend(t, first, awaitSentPrePolicy(t, records))
		f.flush(t)
		require.Len(t, updateBodies(t, f.conn.written()[written:]), 1, "bound live refresh must write exactly one UPDATE")
	})

	t.Run("ADD-PATH source and destination matrix", func(t *testing.T) {
		const sourcePathID uint32 = 7
		rawPrefix := []byte{24, 198, 51, 72}

		for _, tc := range []struct {
			name        string
			srcAddPath  bool
			destAddPath bool
		}{
			{name: "source ADD-PATH to destination ADD-PATH", srcAddPath: true, destAddPath: true},
			{name: "source ADD-PATH to non-ADD-PATH destination", srcAddPath: true, destAddPath: false},
			{name: "non-ADD-PATH source to destination ADD-PATH", srcAddPath: false, destAddPath: true},
		} {
			t.Run(tc.name, func(t *testing.T) {
				f := newPrePolicyRailFixture(t, prePolicyRailAccepting())
				registerCtx := func(addPath bool) (*bgpctx.EncodingContext, bgpctx.ContextID) {
					ctx := bgpctx.EncodingContextForASN4(true)
					if addPath {
						ctx = bgpctx.EncodingContextWithAddPath(true, map[family.Family]bool{family.IPv4Unicast: true})
					}
					id, err := bgpctx.Registry.Register(ctx)
					require.NoError(t, err)
					return ctx, id
				}

				_, srcCtxID := registerCtx(tc.srcAddPath)
				f.source.recvCtxID = srcCtxID
				f.source.session.setRecvCtxID(srcCtxID)
				f.ctxID = srcCtxID

				dstCtx, dstCtxID := registerCtx(tc.destAddPath)
				f.destination.sendCtx.Store(dstCtx)
				f.destination.sendCtxID = dstCtxID
				f.destination.session.setSendCtxID(dstCtxID)
				f.destination.refreshForwardFacts()

				wireNLRI := rawPrefix
				if tc.srcAddPath {
					wireNLRI = make([]byte, 4+len(rawPrefix))
					binary.BigEndian.PutUint32(wireNLRI[:4], sourcePathID)
					copy(wireNLRI[4:], rawPrefix)
				}
				body := prePolicyRailBody(wireNLRI, prePolicyRailOrigin, prePolicyRailPath, prePolicyRailNextHop, prePolicyOpaque)

				records := recordSentPrePolicy(f.destination.session)
				beforeFirst := len(f.conn.written())
				forwardPrePolicyRail(t, f, matrixRailGeneral, body, nil)
				first := awaitSentPrePolicy(t, records)
				f.flush(t)

				firstBodies := updateBodies(t, f.conn.written()[beforeFirst:])
				require.Len(t, firstBodies, 1)
				firstNLRI := matrixUpdateNLRI(t, firstBodies[0])

				var wantDestNLRI []byte
				var held nlri.NLRI
				if tc.destAddPath {
					var wantPathID uint32
					if tc.srcAddPath {
						wantPathID = matrixIngressPathID(t, f.source, family.IPv4Unicast, sourcePathID, rawPrefix)
					} else {
						wantPathID = binary.BigEndian.Uint32(firstNLRI[:4])
					}
					wantDestNLRI = make([]byte, 4+len(rawPrefix))
					binary.BigEndian.PutUint32(wantDestNLRI[:4], wantPathID)
					copy(wantDestNLRI[4:], rawPrefix)
					require.Equal(t, wantDestNLRI, firstNLRI, "first send must carry mapped destination PathID")
					var err error
					held, err = nlri.NewWireNLRI(family.IPv4Unicast, bytes.Clone(wantDestNLRI), true)
					require.NoError(t, err)
				} else {
					wantDestNLRI = rawPrefix
					require.Equal(t, wantDestNLRI, firstNLRI, "non-ADD-PATH destination must receive bare prefix")
					var err error
					held, err = nlri.NewWireNLRI(family.IPv4Unicast, rawPrefix, false)
					require.NoError(t, err)
				}

				batch := forwardReplayBatch(t, f, family.IPv4Unicast, rawPrefix, first)
				batch.NLRIs = []nlri.NLRI{held}
				if tc.srcAddPath {
					batch.ReplaySource.AddPath = true
					batch.ReplaySource.Path = sourcePathID
				}

				beforeRefresh := len(f.conn.written())
				require.NoError(t, replayForward(t, f, &batch))
				requireSameSend(t, first, awaitSentPrePolicy(t, records))
				f.flush(t)
				refreshBodies := updateBodies(t, f.conn.written()[beforeRefresh:])
				require.Len(t, refreshBodies, 1)
				require.Equal(t, wantDestNLRI, matrixUpdateNLRI(t, refreshBodies[0]), "refresh must preserve destination ADD-PATH framing and PathID")

				if tc.srcAddPath {
					// Unrecorded source ADD-PATH framing fails closed.
					unrecorded := batch
					unrecorded.ReplaySource.AddPath = false
					unrecorded.ReplaySource.Path = 0
					beforeUnrecorded := len(f.conn.written())
					require.ErrorIs(t, replayForward(t, f, &unrecorded), errRelayNLRIFraming)
					f.flush(t)
					require.Len(t, f.conn.written(), beforeUnrecorded, "unrecorded ADD-PATH replay must write nothing")
				}

				if tc.srcAddPath && tc.destAddPath {
					// Mismatched source PathID maps to a destination PathID not held under
					// SentOwnerMessage, so the held-receipt fence writes nothing.
					mismatched := batch
					mismatched.ReplaySource.Path = sourcePathID + 92
					beforeMismatch := len(f.conn.written())
					require.NoError(t, replayForward(t, f, &mismatched))
					f.markerWithContext(t, "cached", srcCtxID, 79)
					f.flush(t)
					require.Len(t, updateBodies(t, f.conn.written()[beforeMismatch:]), 1,
						"replay with mismatched source PathID must be fenced and write only the marker")
				}
			})
		}
	})
}
