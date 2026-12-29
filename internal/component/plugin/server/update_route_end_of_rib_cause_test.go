// Design: docs/architecture/api/process-protocol.md -- plugin RPC dispatch.
package server

import (
	"errors"
	"fmt"
	"testing"

	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestClassifyBoRRRefusedBeforeEndOfRIB feeds the update-route classifier the
// engine's refusal of a BoRR before the End-of-RIB.
//
// VALIDATES: the refusal of a request bound to one session gets
// UpdateRouteFailureEndOfRIBNotSent and an output that is valid; a session that
// also retired gets the retired cause; an unbound request and an answer with no
// failure stay unclassified.
// PREVENTS: a forked bgp-rib that drops the refresh because the refusal has no
// name, or that waits for the End-of-RIB of a session that is gone.
// Break: drop the ErrEndOfRIBNotSent branch of classifyBoundUpdateRouteFailure.
func TestClassifyBoRRRefusedBeforeEndOfRIB(t *testing.T) {
	refused := fmt.Errorf("borr ipv4/unicast: %w", rpc.ErrEndOfRIBNotSent)
	for _, tc := range []struct {
		name    string
		session uint64
		failure string
		err     error
		want    rpc.UpdateRouteFailureCause
	}{
		{"bound", 21, refused.Error(), refused, rpc.UpdateRouteFailureEndOfRIBNotSent},
		{"bound and retired", 21, "joined", errors.Join(refused, rpc.ErrTargetSessionRetired), rpc.UpdateRouteFailureTargetRetired},
		{"unbound", 0, refused.Error(), refused, rpc.UpdateRouteFailureUnspecified},
		{"no failure", 21, "", refused, rpc.UpdateRouteFailureUnspecified},
	} {
		output := &rpc.UpdateRouteOutput{Failure: tc.failure}
		classifyBoundUpdateRouteFailure(output, tc.session, tc.err)
		if output.FailureCause != tc.want {
			t.Errorf("%s: cause %d, want %d", tc.name, output.FailureCause, tc.want)
		}
		if err := output.Validate(); err != nil {
			t.Errorf("%s: the output failed Validate: %v", tc.name, err)
		}
	}
}
