// Design: docs/architecture/testing/runner-architecture.md -- what the export filters that hold Ze share
// Related: register_hold_refresh_answer.go -- a hold around the queue of bgp-rib.
// Related: register_hold_departure_round.go -- a hold of one round of an election.
// Related: register_hold_plugin_delivery.go -- a hold that lasts until Ze stops a plugin.
package fixture

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// holdDelay is the time between two reads of a hold.
const holdDelay = 50 * time.Millisecond

// holderRegistration declares the export filter `held`, and the show commands that the
// filter sends while Ze waits for its answer. Ze refuses each command that a plugin did
// not declare, so without Sends a hold reads nothing.
func holderRegistration() *sdk.Registration {
	return &sdk.Registration{
		Sends: []sdk.MessageSendDecl{{Message: "cli:show"}},
		Filters: []sdk.FilterDecl{{
			Name: rsStepHeld, Direction: sdk.FilterExport,
			Reads: []string{sdk.FilterFieldRaw}, OnError: sdk.OnErrorReject,
		}},
	}
}

// holdUntil calls check until it returns nil, for at most limit, and otherwise returns
// the last error of check. check says what it read, so that a hold that fails names the
// last answer or refusal of Ze. limit also ends a command that Ze does not answer. The
// limits of one hold MUST stay under rpc.FilterUpdateTimeout together.
func holdUntil(ctx context.Context, limit time.Duration, check func(context.Context) error) error {
	holdCtx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	last := errors.New("nothing was read")
	if Poll(holdCtx, int(limit/holdDelay), holdDelay, func() bool {
		err := check(holdCtx)
		if err == nil {
			return true
		}
		if holdCtx.Err() != nil {
			// The limit ended this read, so the one before it says more.
			err = fmt.Errorf("%w; the read before: %w", err, last)
		}
		last = err
		return false
	}) {
		return nil
	}
	return last
}
