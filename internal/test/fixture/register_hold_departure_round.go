// Design: docs/functional-tests.md -- an export filter that holds one round of an election.
// Related: register_hold_refresh_answer.go -- the same kind of hold, around the queue of bgp-rib.
// Related: hold_until.go -- holderRegistration and holdUntil, shared by the holds.
// Related: plugin_fixture_03.go -- peerCounter03, which reads the End-of-RIB counter of a peer.
package fixture

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"sync/atomic"
	"time"

	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	// departureLeaves exists once the source is about to end its session. From then on
	// Ze offers this client nothing but the routes that replace the ones of that source.
	departureLeaves = "source-leaves"
	// departureHeld tells the returned neighbor that the round is held.
	departureHeld = "departure-held"
	// departureReturned is the neighbor whose End-of-RIB ends the hold.
	departureReturned = addrLoopbackFourth
	departureCounter  = "eor-received"

	// departureLimit bounds the hold, under the 5 seconds that Ze gives a filter.
	departureLimit = 4 * time.Second
)

func init() {
	Register("plugin/hold-departure-round", holdDepartureRound)
}

// holdDepartureRound holds the first election round of a departure. An election asks
// the export filters of the client about each route it offers, and this filter keeps
// its answer to the first question after the file source-leaves exists. It writes
// departure-held at that moment, and answers when Ze counts the End-of-RIB of the
// returned neighbor. The next round of the departure starts after that, so it waits
// until the worker of that neighbor has handed the End-of-RIB over.
func holdDepartureRound(ctx context.Context, args []string) error {
	if len(args) != 0 {
		return fmt.Errorf("hold-departure-round: unexpected arguments: %v", args)
	}
	declaration := holderRegistration()
	if declared, err := answerQuery(declaration); declared {
		return err
	}
	plugin, err := newObserver("departure-holder")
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
		_, err := os.Stat(departureLeaves)
		if errors.Is(err, fs.ErrNotExist) {
			return accept, nil // The source is up, so this is no election of its departure.
		}
		if err != nil {
			ReportFailure(err)
			return nil, err
		}
		held.Store(true)
		if err := holdUntilEORCounted(ctx, plugin); err != nil {
			ReportFailure(err)
			return nil, err
		}
		fmt.Fprintln(os.Stderr, "OK: the first round was held until the End-of-RIB arrived")
		return accept, nil
	})
	return plugin.Run(ctx, declaration)
}

// holdUntilEORCounted reports the hold and returns once Ze counts an End-of-RIB of the
// returned neighbor. That neighbor sends none before the hold is reported, which the
// first read proves.
func holdUntilEORCounted(ctx context.Context, p *sdk.Plugin) error {
	early, err := peerCounter03(ctx, p, departureReturned, departureCounter)
	if err != nil {
		return fmt.Errorf("ze did not answer the counters of %s: %w", departureReturned, err)
	}
	if early != 0 {
		return fmt.Errorf("%s sent %d End-of-RIB before the round was held", departureReturned, early)
	}
	if err := os.WriteFile(departureHeld, []byte("ok"), 0o600); err != nil {
		return err
	}
	if err := holdUntil(ctx, departureLimit, func(ctx context.Context) error {
		received, err := peerCounter03(ctx, p, departureReturned, departureCounter)
		if err != nil {
			return err
		}
		if received == 0 {
			return errors.New("ze counts no End-of-RIB")
		}
		return nil
	}); err != nil {
		return fmt.Errorf("the End-of-RIB of %s did not arrive while the round was held: %w", departureReturned, err)
	}
	return nil
}
