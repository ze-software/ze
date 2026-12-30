// Design: docs/functional-tests.md -- a plugin whose event handler waits for its own export filter.
// Related: test/plugin/filter-question-during-event-forked.ci -- the daemon configuration and the wire proof.
// Related: atomic_aggregate_policy.go -- the same cached forward, with the filter in another process.
package fixture

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sync"
	"sync/atomic"

	"github.com/ze-software/ze/internal/core/bgp/wire"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

func init() {
	Register("plugin/filter-question-during-event", filterDuringEvent)
}

// filterDuringEvent forwards the source's route from its event handler, and
// does not return from that handler until Ze has asked its own export filter
// about the route. bgp-gr is in the same position when it resends stale routes
// from its handler of a lost session. Nothing but the question ends the wait,
// so a plugin that answers filters from its event loop never sends the route.
func filterDuringEvent(ctx context.Context, args []string) error {
	if len(args) != 0 {
		return fmt.Errorf("filter-question-during-event: unexpected arguments: %v", args)
	}
	declaration := &sdk.Registration{
		CacheConsumer: true,
		Sends:         []sdk.MessageSendDecl{{Message: busMsgBGPUpdate}},
		Receives:      bgpReceiveDecls([]string{eventUpdate}, []string{addrLoopbackSecond}),
		Filters: []sdk.FilterDecl{{
			Name: rsStepHeld, Direction: sdk.FilterExport,
			Reads: []string{sdk.FilterFieldRaw}, OnError: sdk.OnErrorReject,
		}},
	}
	if declared, err := answerQuery(declaration); declared {
		return err
	}
	plugin, err := newObserver("held-forwarder")
	if err != nil {
		return err
	}
	defer plugin.Close() //nolint:errcheck // The run result carries the useful transport error.

	asked := make(chan struct{})
	var askedOnce sync.Once
	var holding atomic.Bool
	plugin.OnFilter(func(route *sdk.FilterRoute) (*sdk.FilterUpdateOutput, error) {
		body := route.Raw()
		sections, err := wire.ParseUpdateSections(body)
		if err != nil {
			return nil, err
		}
		if len(sections.NLRI(body)) != 0 {
			askedOnce.Do(func() {
				if holding.Load() {
					fmt.Fprintln(os.Stderr, "OK: the export filter was asked while the event handler was held")
				} else {
					ReportFailure(errors.New("the export filter was asked with no event handler held"))
				}
				close(asked)
			})
		}
		return &sdk.FilterUpdateOutput{Action: sdk.FilterAccept}, nil
	})

	plugin.SetEventFormat("parsed")
	plugin.OnEvent(func(raw string) error {
		var event struct {
			BGP struct {
				Message struct {
					ID        uint64 `json:"id"`
					Direction string `json:"direction"`
				} `json:"message"`
				Update map[string]json.RawMessage `json:"update"`
			} `json:"bgp"`
		}
		if err := json.Unmarshal([]byte(raw), &event); err != nil {
			return err
		}
		if event.BGP.Message.Direction != directionReceived {
			return nil
		}
		id := []uint64{event.BGP.Message.ID}
		if _, eor := event.BGP.Update["eor"]; eor {
			return plugin.ReleaseCached(ctx, id)
		}
		holding.Store(true)
		defer holding.Store(false)
		if err := plugin.ForwardCached(ctx, rpc.ForwardCachedInput{IDs: id, Destinations: []string{addrLoopbackThird}}); err != nil {
			return fmt.Errorf("forward cached source update %d: %w", id[0], err)
		}
		select {
		case <-asked:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	})
	return plugin.Run(ctx, declaration)
}
