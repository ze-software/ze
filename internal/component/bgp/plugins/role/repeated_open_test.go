// Design: docs/architecture/meta/role.md -- what a restarted run learns from the repeated OPENs
// Related: role.go -- learnRepeatedOpen, the code under test
// Related: run_twice_test.go -- roleCopy, one run of the real plugin

package role

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/test/pluginengine"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestRepeatedOpenTeachesTheRole gives a run that just started the OPENs of
// sessions that were up before it, on both transports. The peer edge is a
// Provider that exports to customers only, and plain has no role of its own.
//
// VALIDATES: the run knows plain's role after its repeated OPEN; a repeated OPEN
// does not replace the role of a newer OPEN; and a repeated OPEN that breaks the
// role pair is refused, but records no Role Mismatch finding, because the
// session is up.
// PREVENTS: a run that reads each peer as unknown after a restart, a late repeat
// that puts back the role of a session that ended, and a finding that says a
// running session cannot establish.
//
// MUTATION: remove the filterRemoteRoles write of learnRepeatedOpen (role.go):
// the first route is refused. Remove its comparison of generations: the last
// route is refused. Remove the input.Repeated branch of applyValidateOpen: the
// Role Mismatch finding appears.
func TestRepeatedOpenTeachesTheRole(t *testing.T) {
	for _, transport := range pluginengine.Transports() {
		t.Run(transport.String(), func(t *testing.T) {
			c := startRoleCopy(t, transport, rolePluginName)
			const bgp = `{"bgp":{"peer":{` +
				`"edge":{"connection":{"remote":{"ip":"192.0.2.1"}},"role":{"import":"customer","export":["customer"]}},` +
				`"plain":{"connection":{"remote":{"ip":"192.0.2.3"}}}}}}`
			var verified rpc.ConfigVerifyOutput
			c.call(twiceConfigVerify, &rpc.ConfigVerifyInput{
				Sections: []rpc.ConfigSection{{Root: configRootBGP, Data: bgp}},
			}, &verified)
			require.Empty(t, verified.Error)
			var applied rpc.ConfigApplyOutput
			c.call(twiceConfigApply, &rpc.ConfigApplyInput{
				Sections: []rpc.ConfigDiffSection{{Root: configRootBGP, Changed: bgp}},
			}, &applied)
			require.Empty(t, applied.Error)
			c.call(twiceConfigCommitted, map[string]string{"transaction-id": "1"}, nil)

			open := func(peer string, role uint8, generation uint64, repeated bool) rpc.ValidateOpenOutput {
				input := openWithRole(peer, role)
				input.Generation = generation
				input.Repeated = repeated
				var out rpc.ValidateOpenOutput
				c.call(twiceValidateOpen, input, &out)
				return out
			}
			toPlain := func() rpc.FilterAction {
				return c.filter(&rpc.FilterUpdateInput{
					Filter: otcEgressFilterName, Direction: "export", Peer: "192.0.2.3", PeerAS: 65003,
					Fields: json.RawMessage(`{"peer-name":"plain","peer-address":"192.0.2.3","local-as":64512,` +
						`"source-peer-name":"edge","source-peer-address":"192.0.2.1"}`),
					Raw: buildTestPayload(buildTestAttrs(0), []byte{24, 10, 1, 0}),
				}).Action
			}

			require.Equal(t, rpc.FilterReject, toPlain(), "precondition: a new run knows no role")
			require.True(t, open("plain", 3, 4, true).Accept)
			require.Equal(t, rpc.FilterAccept, toPlain(), "the repeated OPEN declared Customer")

			require.True(t, open("plain", 3, 6, false).Accept)
			require.True(t, open("plain", 0, 5, true).Accept)
			require.Equal(t, rpc.FilterAccept, toPlain(), "a newer OPEN already declared Customer")

			// RFC 9234 Section 4.2, Table 2: a Customer accepts a Provider only.
			require.False(t, open("edge", 3, 7, true).Accept)
			require.NotContains(t, c.findings(), codeDoctorBGPRoleMismatch)
		})
	}
}
