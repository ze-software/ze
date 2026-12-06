// Design: docs/architecture/api/update-syntax.md -- complete partial command results.
package update

import (
	"context"
	"errors"

	"github.com/ze-software/ze/internal/component/bgp/route"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/selector"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// updateRouteAdmissionFailure answers a command refused before any of its
// routes was sent: no route was announced or withdrawn yet, so its counts are
// zero, and the failure cannot erase the warnings or admitted loser receipts
// gathered so far.
func updateRouteAdmissionFailure(warnings []string, admissions []rpc.RouteAdmission, cause error) (*plugin.Response, error) {
	return updateRouteReplayFailure(0, 0, warnings, admissions, nil, cause)
}

// updateRouteReplayFailure preserves partial counts, warnings, admissions, and
// any non-retired replay-result beside a command failure. A retired-session
// refusal drops replay-result because the settlement register ended with that
// session (AC-14).
func updateRouteReplayFailure(announced, withdrawn int, warnings []string, admissions []rpc.RouteAdmission, replay *rpc.ReplayResult, cause error) (*plugin.Response, error) {
	if errors.Is(cause, rpc.ErrTargetSessionRetired) {
		replay = nil
	}
	return &plugin.Response{Status: plugin.StatusError, Error: cause.Error(), Data: &plugin.RouteResult{
		Announced: uint32(announced), Withdrawn: uint32(withdrawn), //nolint:gosec // bounded parsed native count
		Warnings: warnings, Admissions: admissions, Failure: cause.Error(), ReplayResult: replay,
	}}, cause
}

func mergeReplayResult(dst **rpc.ReplayResult, src *rpc.ReplayResult) error {
	if src == nil {
		return nil
	}
	if *dst != nil {
		return errors.New("update-route command produced more than one replay-result; split replay controls to one path per request")
	}
	*dst = src
	return nil
}

func announceBatchResult(ctx context.Context, reactor bgptypes.BGPReactor, sel *selector.Selector, batch *bgptypes.NLRIBatch, sender plugin.Sender) (*rpc.UpdateRouteOutput, error) {
	if complete, ok := reactor.(bgptypes.BatchResultReactor); ok {
		output, err := complete.AnnounceNLRIBatchResult(ctx, sel, *batch, sender)
		if output == nil && err == nil {
			return nil, errors.New("announce batch returned no result")
		}
		return output, err
	}
	err := reactor.AnnounceNLRIBatch(ctx, sel, *batch, sender)
	if err != nil {
		return nil, err
	}
	return &rpc.UpdateRouteOutput{Announced: uint32(len(batch.NLRIs))}, nil //nolint:gosec // bounded parsed native count
}

func withdrawBatchResult(ctx context.Context, reactor bgptypes.BGPReactor, sel *selector.Selector, batch *bgptypes.NLRIBatch, sender plugin.Sender) (*rpc.UpdateRouteOutput, error) {
	if complete, ok := reactor.(bgptypes.BatchResultReactor); ok {
		output, err := complete.WithdrawNLRIBatchResult(ctx, sel, *batch, sender)
		if output == nil && err == nil {
			return nil, errors.New("withdraw batch returned no result")
		}
		return output, err
	}
	err := reactor.WithdrawNLRIBatch(ctx, sel, *batch, sender)
	switch {
	case err == nil:
	case errors.Is(err, route.ErrWithdrawWithheld):
	case errors.Is(err, route.ErrWithdrawHeldForRIB):
	default:
		return nil, err
	}
	return &rpc.UpdateRouteOutput{Withdrawn: uint32(len(batch.NLRIs))}, err //nolint:gosec // completed withheld or held-for-RIB command count
}
