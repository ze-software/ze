// Design: docs/architecture/core-design.md -- the stale readvertise rail
// RFC: standards/rfc/short/rfc8893.md -- Section 1, validation after egress configuration and policy
// Related: stale_readvertise_chain.go -- evaluateStaleForwardWholeChain, which runs the validation members last
// Related: rfc8893_egress_validation_test.go -- the same rule on the other egress rails, and its helpers
// Related: rfc7947_stale_offer_test.go -- heldRoute, a received route that is offered again

package reactor

import (
	"net/netip"
	"slices"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/policychain"
	"github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// staleValidationCase is a route of 198.51.100.0/24, received with the AS_PATH
// received, that the external neighbor AS 65003 holds.
type staleValidationCase struct {
	received   []uint32
	asOverride bool
	// rewrite is what a plugin filter behind the drop of Invalid routes answers in
	// the new export policy. There is no such filter when it is nil.
	rewrite *rpc.FilterUpdateOutput
}

// staleVerdict is what the neighbor is sent when the route is offered again, and the
// origin AS numbers that the validator was asked about for it, each once.
type staleVerdict struct {
	announced, withdrawn []netip.Prefix
	path                 []uint32
	asked                []uint32
}

// offerUnder gives the neighbor a policy that drops Invalid routes first, by a
// reload after the real first send, and offers the route again at stale level 1. The
// one authorized origin of the prefix is authorized.
func (c *staleValidationCase) offerUnder(t *testing.T, authorized uint32) staleVerdict {
	t.Helper()
	queries := installRFC8893Validator(t, []rfc8893VRP{
		{prefix: netip.MustParsePrefix("198.51.100.0/24"), maxLen: 24, asn: authorized}})
	reg, err := policy.NewRegistry(policy.Instance{
		Name: "drop-invalid", Type: policy.StatementFilterType, Config: rfc8893DropInvalidConfig()})
	require.NoError(t, err)
	members := []policychain.Member{{Name: "drop-invalid"}}
	answers := map[string]rpc.FilterUpdateOutput{}
	if c.rewrite != nil {
		answers["rewrite"] = *c.rewrite
		members = append(members, policychain.Member{Plugin: answerPlugin, Name: "rewrite"})
	}
	members = append(members, policychain.Member{Plugin: answerPlugin, Name: "stale"})
	next := compileRFC8893ExportChain(t, reg, members)

	held := holdReceivedRoute(t, "general", family.IPv4Unicast, staleOfferRoute, staleOfferBody(c.received...), func(s *PeerSettings) {
		s.PeerAS, s.ASOverride = 65003, c.asOverride
	}, answers)
	require.Empty(t, *queries, "precondition: the first send was judged by no validation")
	body := held.offerAgain(t, 1, &next)

	verdict := staleVerdict{announced: updatePrefixes(t, body, false), withdrawn: updatePrefixes(t, body, true)}
	for _, query := range *queries {
		if !slices.Contains(verdict.asked, query.originAS) {
			verdict.asked = append(verdict.asked, query.originAS)
		}
	}
	if len(verdict.announced) != 0 {
		for _, segment := range pathSegments(t, body) {
			verdict.path = append(verdict.path, segment.ASNs...)
		}
	}
	return verdict
}

// TestRFC8893StaleReadvertiseWithdrawsRouteTurnedInvalid offers a stale route again
// to a neighbor with as-override. The received origin AS 65003 is the neighbor's
// own, and is the one authorized for the prefix. as-override writes Ze's AS 65000 in
// its place, which is not. The same route is then offered with the authorization
// moved to AS 65000 and nothing else changed.
//
// RFC 8893 Section 1: "A validating BGP speaker MUST apply Route Origin Validation
// policy semantics (see Section 2 of [RFC6811] and Section 4 of [RFC8481]) after
// applying any egress configuration and policy."
//
// VALIDATES: spec-rfc-weak-verdict-proof-gaps AC-12: the neighbor is sent a
// withdrawal. Under the other authorization it is sent the route, whose rightmost AS
// is the one the validator was asked about both times.
// PREVENTS: the stale rail judging no origin, or the received one, and announcing an
// Invalid route.
//
// RFC requirement: RFC8893-1-1 negative -- a received route at stale level 1, the conventional graceful restart period, offered again after the export policy changed to one that drops Invalid routes is withdrawn from the neighbor when its received origin AS 65003 is Valid and its origin after as-override, 65000, is Invalid; the validator is asked about 65000 alone.
func TestRFC8893StaleReadvertiseWithdrawsRouteTurnedInvalid(t *testing.T) {
	prefix := []netip.Prefix{netip.MustParsePrefix("198.51.100.0/24")}
	route := &staleValidationCase{received: []uint32{65001, 65003}, asOverride: true}

	invalid := route.offerUnder(t, 65003)
	require.Empty(t, invalid.announced, "the origin AS that would be sent is Invalid: the route is not announced")
	require.Equal(t, prefix, invalid.withdrawn, "the version the neighbor holds is withdrawn")

	valid := route.offerUnder(t, 65000)
	require.Equal(t, prefix, valid.announced, "the authorization is the only reason for the withdrawal")
	require.Equal(t, []uint32{65000, 65001, 65000}, valid.path)
	require.Equal(t, []uint32{valid.path[len(valid.path)-1]}, valid.asked, "the validator judges the origin AS that is sent")
	require.Equal(t, valid.asked, invalid.asked)
}

// TestRFC8893StaleReadvertiseKeepsRouteTurnedValid offers a stale route again
// through a chain that drops Invalid routes first, and then has a plugin filter take
// the private AS numbers off the AS_PATH. The received origin AS 65500 is not
// authorized for the prefix. AS 3356, the origin that the filter leaves, is. The
// same route is then offered with the authorization moved to AS 65500 and nothing
// else changed.
//
// RFC 8893 Section 1: "A validating BGP speaker MUST apply Route Origin Validation
// policy semantics (see Section 2 of [RFC6811] and Section 4 of [RFC8481]) after
// applying any egress configuration and policy."
//
// VALIDATES: spec-rfc-weak-verdict-proof-gaps AC-12: the neighbor is sent the route
// again, and its rightmost AS is the one the validator was asked about. Under the
// other authorization it is sent a withdrawal.
// PREVENTS: the first pass of the chain judging the received origin, and a route
// that leaves Valid being withdrawn.
//
// RFC requirement: RFC8893-1-1 positive -- a received route at stale level 1, the conventional graceful restart period, offered again after the export policy changed to one whose first member drops Invalid routes is announced with AS_PATH 65000 3356 when its received origin AS 65500 is Invalid and its origin after the policy's remove-private, 3356, is Valid; the validator is asked about 3356 alone.
func TestRFC8893StaleReadvertiseKeepsRouteTurnedValid(t *testing.T) {
	prefix := []netip.Prefix{netip.MustParsePrefix("198.51.100.0/24")}
	route := &staleValidationCase{received: []uint32{65001, 3356, 65500}, rewrite: &rpc.FilterUpdateOutput{
		Action: rpc.FilterModify,
		Sets:   []rpc.FilterSet{intentSet("as-path", rpc.FilterSetActionRemove, `"private"`)},
	}}

	valid := route.offerUnder(t, 3356)
	require.Equal(t, prefix, valid.announced, "the origin AS sent is Valid: the route is announced again")
	require.Equal(t, []uint32{65000, 3356}, valid.path, "Ze's AS, then the origin that the policy left")
	require.Equal(t, []uint32{valid.path[len(valid.path)-1]}, valid.asked, "the validator judges the origin AS that is sent")

	invalid := route.offerUnder(t, 65500)
	require.Empty(t, invalid.announced, "an authorization of the received origin does not keep the route")
	require.Equal(t, prefix, invalid.withdrawn)
}
