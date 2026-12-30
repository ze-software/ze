// Design: docs/architecture/testing/runner-architecture.md -- compiled fixtures that a .ci drives
// Related: register_hold_departure_round.go -- the same kind of hold, ended by an End-of-RIB.
// Related: hold_until.go -- holderRegistration and holdUntil, shared by the holds.
// Related: test/plugin/gr-election-gr-stopped-forked.ci -- the daemon configuration and the wire proof.
package fixture

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"
	"sync/atomic"
	"time"

	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	// deliverySourceLeaves exists once the restarting neighbor is about to end its session.
	deliverySourceLeaves = "a-leaves"
	// deliveryUndelivered is the report of a plugin that Ze stopped because it did not
	// finish with an event in time.
	deliveryUndelivered = "doctor-bgp-plugin-events-undelivered"

	// deliveryLimit bounds the hold, under the 5 seconds that Ze gives a filter. The test
	// lowers ze.plugin.delivery.timeout well below that.
	deliveryLimit = 4500 * time.Millisecond
)

func init() {
	Register("plugin/hold-plugin-delivery", holdPluginDelivery)
}

// holdPluginDelivery keeps its answer to the first question after the file a-leaves
// exists, until Ze reports a plugin whose delivery reached its time limit. bgp-gr deletes
// a route of the neighbor that was lost, and waits until the clients' elections for that
// prefix are decided. This filter is asked in such an election, so bgp-gr cannot finish.
func holdPluginDelivery(ctx context.Context, args []string) error {
	if len(args) != 0 {
		return fmt.Errorf("hold-plugin-delivery: unexpected arguments: %v", args)
	}
	declaration := holderRegistration()
	if declared, err := answerQuery(declaration); declared {
		return err
	}
	plugin, err := newObserver("delivery-holder")
	if err != nil {
		return err
	}
	defer plugin.Close() //nolint:errcheck // The run result carries the useful transport error.

	var held atomic.Bool
	plugin.OnFilter(func(*sdk.FilterRoute) (*sdk.FilterUpdateOutput, error) {
		accept := &sdk.FilterUpdateOutput{Action: sdk.FilterAccept}
		if held.Load() {
			return accept, nil
		}
		_, err := os.Stat(deliverySourceLeaves)
		if errors.Is(err, fs.ErrNotExist) {
			return accept, nil // The neighbor is up, so this is no election of its loss.
		}
		if err != nil {
			ReportFailure(err)
			return nil, err
		}
		held.Store(true)
		if err := holdUntil(ctx, deliveryLimit, func(ctx context.Context) error {
			raw, err := requireDone08(ctx, plugin, "show errors")
			if err != nil {
				return err
			}
			if !strings.Contains(string(raw), deliveryUndelivered) {
				return fmt.Errorf("show errors does not name %s: %.600s", deliveryUndelivered, raw)
			}
			return nil
		}); err != nil {
			err = fmt.Errorf("no plugin passed its delivery time limit while the election was held: %w", err)
			ReportFailure(err)
			return nil, err
		}
		fmt.Fprintln(os.Stderr, "OK: the election was held until Ze stopped a plugin")
		return accept, nil
	})
	return plugin.Run(ctx, declaration)
}
