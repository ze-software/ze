// Design: docs/architecture/testing/interop.md -- unit proofs for SRv6 resolvability interop predicates.
// Related: check_srv6_resolvability.go -- predicates tested here.
package bgp

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestSRv6ResolvabilityPredicates validates the pure JSON parsers used by
// checkSRv6ResolvabilityFRR against excluded, resolved, empty, and malformed
// Ze and FRR outputs.
// VALIDATES: srv6ResolvabilityRequireRowExcluded, srv6ResolvabilityRequireBestVPN,
//
//	srv6ResolvabilityRequireDoctor, and srv6ResolvabilityRequireFRRVPN.
//
// PREVENTS: vacuous absence checks or mis-parsed FRR/Ze JSON envelopes.
func TestSRv6ResolvabilityPredicates(t *testing.T) {
	// received writes the `show rib bgp | received | json` document holding the
	// one IPv6 VPN row bgp-rib answers for peer, exclusion naming its hidden keys.
	const (
		unresolvable = `"hidden":true,"hidden-reason":"srv6-sid-unresolvable",`
		admitted     = `"hidden":false,"hidden-reason":null,`
		vpnKey       = "1:100:fd:e900:0:120:10d:b892/152"
	)
	received := func(peer, prefix, exclusion string) string {
		return zePipedRowsDocument(zeRIBRowsKey, zePipeReceived,
			`[{"family":"ipv6/mpls-vpn","prefix":"`+prefix+`",`+exclusion+`"attributes":{"peer":"`+peer+`","direction":"received"}}]`)
	}
	excludedJSON := received("172.30.0.3", vpnKey, unresolvable)
	excludedHumanJSON := received("172.30.0.3", "2001:db8:9252:1::/64", unresolvable)
	resolvedJSON := received("172.30.0.3", vpnKey, admitted)
	otherPeerJSON := received("172.30.0.9", vpnKey, unresolvable)
	wrongPrefixExcludedJSON := received("172.30.0.3", "1:100:fd:e900:0:120:10d:dead/152", unresolvable)
	wrongPrefixResolvedJSON := received("172.30.0.3", "fc00:0:1::/48", admitted)

	require.NoError(t, srv6ResolvabilityRequireRowExcluded(excludedJSON, "172.30.0.3", true))
	require.NoError(t, srv6ResolvabilityRequireRowExcluded(excludedHumanJSON, "172.30.0.3", true))
	require.Error(t, srv6ResolvabilityRequireRowExcluded(excludedJSON, "172.30.0.3", false))
	require.NoError(t, srv6ResolvabilityRequireRowExcluded(resolvedJSON, "172.30.0.3", false))
	require.Error(t, srv6ResolvabilityRequireRowExcluded(resolvedJSON, "172.30.0.3", true))
	require.Error(t, srv6ResolvabilityRequireRowExcluded(otherPeerJSON, "172.30.0.3", true))
	require.Error(t, srv6ResolvabilityRequireRowExcluded(wrongPrefixExcludedJSON, "172.30.0.3", true))
	require.Error(t, srv6ResolvabilityRequireRowExcluded(wrongPrefixResolvedJSON, "172.30.0.3", false))
	require.Error(t, srv6ResolvabilityRequireRowExcluded("not-json", "172.30.0.3", true))

	// A row hidden for another reason is neither excluded by its SID nor
	// resolved, and a row without one of the two keys answers neither question.
	otherReasonJSON := received("172.30.0.3", vpnKey, `"hidden":true,"hidden-reason":"next-hop-unresolvable",`)
	noHiddenJSON := received("172.30.0.3", vpnKey, `"hidden-reason":"srv6-sid-unresolvable",`)
	noHiddenNullReasonJSON := received("172.30.0.3", vpnKey, `"hidden-reason":null,`)
	noReasonJSON := received("172.30.0.3", vpnKey, `"hidden":false,`)
	for _, excluded := range []bool{true, false} {
		require.Error(t, srv6ResolvabilityRequireRowExcluded(otherReasonJSON, "172.30.0.3", excluded))
		require.Error(t, srv6ResolvabilityRequireRowExcluded(noHiddenJSON, "172.30.0.3", excluded))
		require.Error(t, srv6ResolvabilityRequireRowExcluded(noHiddenNullReasonJSON, "172.30.0.3", excluded))
		require.Error(t, srv6ResolvabilityRequireRowExcluded(noReasonJSON, "172.30.0.3", excluded))
	}

	bestRow := func(family, prefix string, won bool) string {
		return fmt.Sprintf(`{"family":%q,"prefix":%q,"attributes":{"peer":"172.30.0.3","direction":"received","best":%t}}`, family, prefix, won)
	}
	bestDoc := func(rows string) string {
		return zePipedRowsDocument(zeRIBRowsKey, zePipeBest, rows)
	}
	control := bestRow("ipv4/unicast", "10.92.52.0/24", true)
	vpnWinner := bestRow("ipv6/mpls-vpn", vpnKey, true)
	bestWithVPN := `{"routes":[` + control + `,` + vpnWinner + `],"pipe":[{"op":"limit","arg":"protocol bgp"},{"op":"best"}]}`
	bestArrayWithVPN := `[` + control + `,` + vpnWinner + `]`
	bestPipedWithVPN := bestDoc(bestArrayWithVPN)
	bestWrongPrefixVPN := bestDoc(`[` + bestRow("ipv6/mpls-vpn", "1:100:fd:e900:0:120:10d:dead/152", true) + `]`)
	bestNoVPN := bestDoc(`[` + control + `]`)
	bestEmpty := bestDoc(`[]`)
	// A multipath sibling is a best row that did not win.
	bestSiblingVPN := bestDoc(`[` + bestRow("ipv6/mpls-vpn", vpnKey, false) + `]`)
	require.Error(t, srv6ResolvabilityRequireBestVPN(bestSiblingVPN, "172.30.0.3", true))
	require.NoError(t, srv6ResolvabilityRequireBestVPN(bestSiblingVPN, "172.30.0.3", false))
	// A row that does not say whether it won, a row naming no peer, a bare
	// array, an answer with no routes list, a chainless routes object, and a
	// chain lacking `best` are no proof that the route is present or absent.
	bestUnsaidVPN := bestDoc(strings.Replace(bestArrayWithVPN, `"attributes":{"peer":"172.30.0.3","direction":"received","best":true}}]`, `"attributes":{"peer":"172.30.0.3","direction":"received"}}]`, 1))
	bestNoPeerVPN := bestDoc(`[{"family":"ipv6/mpls-vpn","prefix":"` + vpnKey + `","attributes":{"direction":"received","best":true}}]`)
	bestChainWithoutBest := zePipedRowsDocument(zeRIBRowsKey, zePipeReceived, bestArrayWithVPN)
	bestLimitOnlyChain := `{"routes":[` + control + `,` + vpnWinner + `],"pipe":[{"op":"limit","arg":"protocol bgp"}]}`
	for _, present := range []bool{true, false} {
		require.Error(t, srv6ResolvabilityRequireBestVPN(bestUnsaidVPN, "172.30.0.3", present))
		require.Error(t, srv6ResolvabilityRequireBestVPN(bestNoPeerVPN, "172.30.0.3", present))
		require.Error(t, srv6ResolvabilityRequireBestVPN(`{}`, "172.30.0.3", present))
		require.Error(t, srv6ResolvabilityRequireBestVPN(bestArrayWithVPN, "172.30.0.3", present))
		require.Error(t, srv6ResolvabilityRequireBestVPN(`[]`, "172.30.0.3", present))
		require.Error(t, srv6ResolvabilityRequireBestVPN(`{"routes":[]}`, "172.30.0.3", present))
		require.Error(t, srv6ResolvabilityRequireBestVPN(bestChainWithoutBest, "172.30.0.3", present))
		require.Error(t, srv6ResolvabilityRequireBestVPN(bestLimitOnlyChain, "172.30.0.3", present))
	}
	require.NoError(t, srv6ResolvabilityRequireBestVPN(bestWithVPN, "172.30.0.3", true))
	require.NoError(t, srv6ResolvabilityRequireBestVPN(bestPipedWithVPN, "172.30.0.3", true))
	require.Error(t, srv6ResolvabilityRequireBestVPN(bestPipedWithVPN, "172.30.0.3", false))
	require.NoError(t, srv6ResolvabilityRequireBestVPN(bestPipedWithVPN, "172.30.0.9", false))
	require.Error(t, srv6ResolvabilityRequireBestVPN(bestWrongPrefixVPN, "172.30.0.3", true))
	require.NoError(t, srv6ResolvabilityRequireBestVPN(bestWrongPrefixVPN, "172.30.0.3", false))
	require.NoError(t, srv6ResolvabilityRequireBestVPN(bestNoVPN, "172.30.0.3", false))
	require.Error(t, srv6ResolvabilityRequireBestVPN(bestNoVPN, "172.30.0.3", true))
	require.NoError(t, srv6ResolvabilityRequireBestVPN(bestEmpty, "172.30.0.3", false))
	require.Error(t, srv6ResolvabilityRequireBestVPN(bestEmpty, "172.30.0.3", true))
	require.Error(t, srv6ResolvabilityRequireBestVPN("not-json", "172.30.0.3", false))

	docWithFinding := `{"diagnostics":[{"code":"doctor-bgp-srv6-sid-unresolvable","severity":"warning","message":"1 BGP route excluded","fix":"ze show rib bgp | match srv6-sid-unresolvable"}]}`
	docEmpty := `{"diagnostics":[]}`
	require.NoError(t, srv6ResolvabilityRequireDoctor(docWithFinding, true))
	require.Error(t, srv6ResolvabilityRequireDoctor(docWithFinding, false))
	require.NoError(t, srv6ResolvabilityRequireDoctor(docEmpty, false))
	require.Error(t, srv6ResolvabilityRequireDoctor(docEmpty, true))
	require.Error(t, srv6ResolvabilityRequireDoctor("not-json", false))

	frrEmpty := `{}`
	frrPresent := `{"totalRoutes":1,"totalPaths":1,"routes":{"routeDistinguishers":{"65001:1":{"2001:db8:9252:1::/64":[{"peerId":"172.30.0.2","path":"65001"}]}}}}`
	frrWrongPeer := `{"totalRoutes":1,"totalPaths":1,"routes":{"routeDistinguishers":{"65001:1":{"2001:db8:9252:1::/64":[{"peerId":"172.30.0.9","path":"65001"}]}}}}`

	require.NoError(t, srv6ResolvabilityRequireFRRVPN(frrEmpty, "172.30.0.2", ""))
	require.Error(t, srv6ResolvabilityRequireFRRVPN(frrPresent, "172.30.0.2", ""))
	require.Error(t, srv6ResolvabilityRequireFRRVPN("null", "172.30.0.2", ""))

	require.NoError(t, srv6ResolvabilityRequireFRRVPN(frrPresent, "172.30.0.2", srv6IneligiblePrefix))
	require.Error(t, srv6ResolvabilityRequireFRRVPN(frrEmpty, "172.30.0.2", srv6IneligiblePrefix))
	require.Error(t, srv6ResolvabilityRequireFRRVPN(frrWrongPeer, "172.30.0.2", srv6IneligiblePrefix))
}
