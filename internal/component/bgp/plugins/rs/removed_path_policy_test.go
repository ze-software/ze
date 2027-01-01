// Design: docs/architecture/bgp/structural-forwarding.md -- receive validation and cache changes
// Related: source_lifetime.go -- rememberRelayResult
// Related: source_policy.go -- applySourcePolicy, which refuses while a relay is owed

package rs

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestRemovedPathDoesNotFailThePolicyChange relays the withdrawal of a removed path, or
// the announcement of a path that validation now accepts, while the engine replaces the
// import policy of its source. The relay names the earlier policy, so the engine refuses
// it.
//
// VALIDATES: the policy change goes on, because the engine takes the routes of the
// earlier policy from the client itself, and an abort publishes the paths again. The
// announcement of another offer, refused in the same way, still fails the change, and so
// does each relay that is refused for another reason.
// PREVENTS: a configuration reload that is rolled back because a source withdrew a route
// during it, or because a verdict of RPKI came during it.
func TestRemovedPathDoesNotFailThePolicyChange(t *testing.T) {
	replaced := errors.New("outbound path was admitted under an import policy that is no longer current")
	for _, tc := range []struct {
		name     string
		withdraw bool
		offer    bool // No validation change caused the relay.
		refusal  error
		fails    bool
	}{
		{name: "withdrawal under the earlier policy", withdraw: true, refusal: replaced},
		{name: "announcement under the earlier policy", refusal: replaced},
		{name: "another offer under the earlier policy", offer: true, refusal: replaced, fails: true},
		{name: "announcement refused for another reason", refusal: errors.New("the writer stopped"), fails: true},
		{name: "withdrawal refused for another reason", withdraw: true, refusal: errors.New("the writer stopped"), fails: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rs, _ := newPolicyRouteServer(t)
			require.NoError(t, policyPhase(t, rs, rpc.SourcePolicyPrepare, 0))
			route := rpc.StoredRoute{SourcePeer: policySource, SourceOwner: 1, SourceConnectionID: 101, SourceReceipt: 301,
				SourcePolicyEpoch: 5, MsgID: 90, Family: "ipv4/unicast", NLRI: []byte{0x18, 0xcb, 0x00, 0x71},
				NLRIFraming: rpc.NLRIFramingPrefixOnly, Withdraw: tc.withdraw, ValidationChange: !tc.offer}
			rs.rememberRelayResult(rsFixtureTarget(policyOther, 2, 202), []rpc.StoredRoute{route}, tc.refusal)
			err := policyPhase(t, rs, rpc.SourcePolicyApply, 6)
			if tc.fails {
				require.ErrorContains(t, err, tc.refusal.Error())
				return
			}
			require.NoError(t, err)
		})
	}
}
