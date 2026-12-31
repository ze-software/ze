// Design: docs/functional-tests.md -- an export filter that holds bgp-rib inside its handler of a ROUTE-REFRESH.
// Related: register_filter_during_event.go -- an export filter that a handler waits for.
// Related: hold_until.go -- holderRegistration and holdUntil, shared by the holds.
// Related: gr_manual_purge_fixture.go -- grPurgeCycle, which reads the restart cycle of a peer.
package fixture

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"sync/atomic"
	"time"

	"github.com/ze-software/ze/internal/core/bgp/wire"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	// holdAnswerLost is the peer whose routes the held queue contains.
	holdAnswerLost = addrLoopbackFourth
	// holdAnswerPrefix is what that peer sends while bgp-rib is held.
	holdAnswerPrefix = "10.9.0.0/24"

	// holdAnswerSeen bounds the wait for what the peer sends. With holdAnswerOvertake
	// it stays under the 5 seconds that Ze gives a filter.
	holdAnswerSeen = 2 * time.Second
	// holdAnswerOvertake is how long a command of bgp-gr gets to overtake the queue. No
	// state shows a command that waits, so this wait has to end by itself.
	holdAnswerOvertake = 1500 * time.Millisecond
)

// holdAnswerRoute is the NLRI of 10.7.0.0/24, the route whose resend is held.
var holdAnswerRoute = []byte{24, 10, 7, 0}

// holdAnswerRound is one hold: the file that arms it, the file that reports it, and
// the wait that ends it.
type holdAnswerRound struct {
	armed, held string
	until       func(context.Context, *sdk.Plugin) error
}

func init() {
	Register("plugin/hold-refresh-answer", holdRefreshAnswer)
}

// holdRefreshAnswer holds bgp-rib inside its handler of a ROUTE-REFRESH, twice.
// bgp-rib resends its routes in that handler and waits until each one passed the
// export list. This filter keeps the first resend of 10.7.0.0/24 after the file
// refresh-1 exists, and again after refresh-2, so the UPDATEs that arrive meanwhile
// wait in bgp-rib's queue. It writes rib-held-1 and rib-held-2 at those moments.
//
// The first hold ends after the peer's session was lost, the second one after its
// UPDATE and its End-of-RIB arrived. Each one ends early when a command of bgp-gr
// overtook the queue.
func holdRefreshAnswer(ctx context.Context, args []string) error {
	if len(args) != 0 {
		return fmt.Errorf("hold-refresh-answer: unexpected arguments: %v", args)
	}
	declaration := holderRegistration()
	if declared, err := answerQuery(declaration); declared {
		return err
	}
	plugin, err := newObserver("refresh-holder")
	if err != nil {
		return err
	}
	defer plugin.Close() //nolint:errcheck // The run result carries the useful transport error.

	rounds := []holdAnswerRound{
		{armed: "refresh-1", held: "rib-held-1", until: holdUntilLost},
		{armed: "refresh-2", held: "rib-held-2", until: holdUntilEndOfRIB},
	}
	var done atomic.Int64
	plugin.OnFilter(func(route *sdk.FilterRoute) (*sdk.FilterUpdateOutput, error) {
		accept := &sdk.FilterUpdateOutput{Action: sdk.FilterAccept}
		body := route.Raw()
		sections, err := wire.ParseUpdateSections(body)
		if err != nil {
			return nil, err
		}
		if !bytes.Contains(sections.NLRI(body), holdAnswerRoute) {
			return accept, nil
		}
		// The filter worker asks one question at a time, so nothing else moves done.
		next := done.Load()
		if next == int64(len(rounds)) {
			return accept, nil
		}
		round := rounds[next]
		_, err = os.Stat(round.armed)
		if errors.Is(err, fs.ErrNotExist) {
			return accept, nil // This is not the resend to hold.
		}
		if err != nil {
			ReportFailure(err)
			return nil, err
		}
		done.Add(1)
		if err := os.WriteFile(round.held, []byte("ok"), 0o600); err != nil {
			ReportFailure(err)
			return nil, err
		}
		if err := round.until(ctx, plugin); err != nil {
			ReportFailure(err)
			return nil, err
		}
		fmt.Fprintln(os.Stderr, "OK: bgp-rib was held in round", next+1)
		return accept, nil
	})
	return plugin.Run(ctx, declaration)
}

// holdUntilLost returns once the peer's session was lost and bgp-gr had its turn.
func holdUntilLost(ctx context.Context, p *sdk.Plugin) error {
	if err := holdUntil(ctx, holdAnswerSeen, func(ctx context.Context) error {
		state, err := holdPeerState(ctx, p, holdAnswerLost)
		if err != nil {
			return err
		}
		if state == stateEstablished {
			return errors.New("its session is " + state)
		}
		return nil
	}); err != nil {
		return fmt.Errorf("the session of %s was not lost while bgp-rib was held: %w", holdAnswerLost, err)
	}
	reportOvertake(holdUntil(ctx, holdAnswerOvertake, func(ctx context.Context) error {
		_, running, err := grPurgeCycle(ctx, p, holdAnswerLost)
		if err != nil {
			return err
		}
		if !running {
			return errors.New("no restart cycle runs for " + holdAnswerLost)
		}
		return nil
	}))
	return nil
}

// holdPeerState answers the session state that Ze shows for peer.
func holdPeerState(ctx context.Context, p *sdk.Plugin, peer string) (string, error) {
	command := bgpPeerRowsCommand(peer)
	raw, err := requireDone08(ctx, p, command)
	if err != nil {
		return "", err
	}
	rows, err := bgpPeerRowsAnswer(raw)
	if err != nil {
		return "", err
	}
	if len(rows) != 1 {
		return "", fmt.Errorf("%s answered %d rows, want 1", command, len(rows))
	}
	state, known := rows[0][fieldState].(string)
	if !known {
		return "", fmt.Errorf("%s answered a row with no state: %v", command, rows[0])
	}
	return state, nil
}

// reportOvertake prints how the wait for a command of bgp-gr ended, and fails for
// neither end. An overtake is the defect: the .ci rejects its line. The other line is
// what a correct run prints.
func reportOvertake(err error) {
	if err == nil {
		fmt.Fprintln(os.Stderr, "a command of bgp-gr overtook the queue of bgp-rib")
		return
	}
	fmt.Fprintln(os.Stderr, "no command of bgp-gr was seen to overtake the queue of bgp-rib:", err)
}

// holdUntilEndOfRIB returns once the returned peer's UPDATE and its End-of-RIB, an
// empty UPDATE, arrived and bgp-gr had its turn.
func holdUntilEndOfRIB(ctx context.Context, p *sdk.Plugin) error {
	if err := holdUntil(ctx, holdAnswerSeen, func(ctx context.Context) error {
		received, err := peerCounter03(ctx, p, holdAnswerLost, "updates-received")
		if err != nil {
			return err
		}
		if received < 2 {
			return fmt.Errorf("ze counts %d UPDATEs, want 2", received)
		}
		return nil
	}); err != nil {
		return fmt.Errorf("the UPDATE and the End-of-RIB of %s did not arrive while bgp-rib was held: %w", holdAnswerLost, err)
	}
	reportOvertake(holdUntil(ctx, holdAnswerOvertake, func(ctx context.Context) error {
		held, err := grASChangeRoutes(ctx, p, holdAnswerPrefix)
		if err != nil {
			return err
		}
		if len(held) != 0 {
			return errors.New("bgp-rib holds " + holdAnswerPrefix)
		}
		return nil
	}))
	return nil
}
