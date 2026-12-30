// Design: docs/architecture/api/process-protocol.md -- update-route failure-cause 4 and 5
// Related: dispatch_registry.go -- classifyBoundUpdateRouteFailure
// Related: update_route_filter_unanswered_test.go -- updateRoutePlugin, the two transports

package server

import (
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestRouteLeftAloneCrossesRPC answers an offer as the engine does when it left the
// held route alone.
//
// VALIDATES: spec-bgp-graceful-restart-rfc-defects AC-27, for an internal and a
// forked plugin: the failure answers errors.Is for its cause and keeps the engine's
// text. Of several causes in one error, an ended session wins, then a filter with no
// answer, then a route an election owes, then an ended source. Another refusal, and
// a request bound to no session, get no cause.
// PREVENTS: a bgp-rib that sends EoRR although a route was not sent, and one that
// drops the refresh of a family because the source of one route ended.
// Break: drop the ErrRouteUnsettled or the ErrRouteSourceEnded case of
// classifyBoundUpdateRouteFailure, or exchange the two.
func TestRouteLeftAloneCrossesRPC(t *testing.T) {
	const destination = "192.0.2.7"
	owed := fmt.Errorf("offer: %w", rpc.ErrRouteUnsettled)
	ended := fmt.Errorf("offer: %w", rpc.ErrRouteSourceEnded)
	cases := []struct {
		name    string
		session uint64
		err     error
		cause   rpc.UpdateRouteFailureCause
		named   error
	}{
		{"owed", 71, owed, rpc.UpdateRouteFailureUnsettled, rpc.ErrRouteUnsettled},
		{"source ended", 71, ended, rpc.UpdateRouteFailureSourceEnded, rpc.ErrRouteSourceEnded},
		{"owed before source ended", 71, errors.Join(ended, owed), rpc.UpdateRouteFailureUnsettled, rpc.ErrRouteUnsettled},
		{"no answer before both", 71, errors.Join(ended, owed, rpc.ErrExportFilterUnanswered),
			rpc.UpdateRouteFailureFilterUnanswered, rpc.ErrExportFilterUnanswered},
		{"the session before all", 71, errors.Join(ended, owed, rpc.ErrExportFilterUnanswered, rpc.ErrTargetSessionRetired),
			rpc.UpdateRouteFailureTargetRetired, rpc.ErrTargetSessionRetired},
		{"another refusal", 71, errors.New("malformed provenance"), rpc.UpdateRouteFailureUnspecified, nil},
		{"unbound", 0, owed, rpc.UpdateRouteFailureUnspecified, nil},
	}
	for transport, forked := range map[string]bool{"internal": false, "forked": true} {
		for _, tc := range cases {
			t.Run(transport+"/"+tc.name, func(t *testing.T) {
				p := updateRoutePlugin(t, forked, func(*dispatch.CommandContext, command.ValidatedArgs) (*plugin.Response, error) {
					return &plugin.Response{Status: plugin.StatusError, Error: tc.err.Error(), Data: &plugin.RouteResult{Announced: 1}}, tc.err
				})
				input := rpc.UpdateRouteInput{PeerSelector: destination, Command: "update text nlri add prefix 10.0.0.0/24"}
				if tc.session != 0 {
					input.DestinationOwner, input.DestinationSession = 17, tc.session
				}
				output, err := p.UpdateRouteRequestResult(t.Context(), input)
				require.EqualError(t, err, tc.err.Error())
				require.NotNil(t, output)
				require.Equal(t, tc.cause, output.FailureCause)
				require.EqualValues(t, 1, output.Announced, "the earlier count crosses beside the cause")
				for _, sentinel := range []error{rpc.ErrTargetSessionRetired, rpc.ErrExportFilterUnanswered, rpc.ErrRouteUnsettled, rpc.ErrRouteSourceEnded} {
					require.Equal(t, errors.Is(tc.named, sentinel), errors.Is(err, sentinel), "%v", sentinel)
				}
			})
		}
	}
}
