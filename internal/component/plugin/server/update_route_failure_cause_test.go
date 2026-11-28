// Design: docs/architecture/api/process-protocol.md -- plugin RPC dispatch.
package server

import (
	"errors"
	"fmt"
	"testing"

	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestClassifyBoundUpdateRouteFailure feeds the update-route engine op's
// classifier the command errors it can meet.
//
// VALIDATES: only a request bound to one destination session, whose command
// error wraps rpc.ErrTargetSessionRetired and whose answer carries a failure,
// gets UpdateRouteFailureTargetRetired; an unbound request, another error and
// an answer with no failure stay unclassified.
// PREVENTS: a retired session among many targets, or a failure from another
// cause, read by a plugin as a definite non-delivery.
func TestClassifyBoundUpdateRouteFailure(t *testing.T) {
	retired := fmt.Errorf("withdraw ipv4/unicast: %w", rpc.ErrTargetSessionRetired)
	cases := []struct {
		name    string
		session uint64
		failure string
		err     error
		want    rpc.UpdateRouteFailureCause
	}{
		{"bound retired", 21, retired.Error(), retired, rpc.UpdateRouteFailureTargetRetired},
		{"bound retired among joined errors", 21, "joined", errors.Join(errors.New("other"), retired), rpc.UpdateRouteFailureTargetRetired},
		{"unbound retired", 0, retired.Error(), retired, rpc.UpdateRouteFailureUnspecified},
		{"bound other error", 21, "not established", errors.New("not established"), rpc.UpdateRouteFailureUnspecified},
		{"bound retired with no failure", 21, "", retired, rpc.UpdateRouteFailureUnspecified},
	}
	for _, tc := range cases {
		output := &rpc.UpdateRouteOutput{Failure: tc.failure}
		classifyBoundUpdateRouteFailure(output, tc.session, tc.err)
		if output.FailureCause != tc.want {
			t.Errorf("%s: cause %d, want %d", tc.name, output.FailureCause, tc.want)
		}
	}
}
