// Design: docs/plugin-development/handlers.md -- route filters, the one evaluator both transports call
// Related: register_filter_thirdparty.go -- the registration

package fixture

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	// filterThirdpartyPeersWant is how many peers send routes: one judged by
	// fakefilter running internal, one by the forked copy.
	filterThirdpartyPeersWant = 2
	// filterThirdpartyRoutesWant is how many routes the RIB holds once both
	// peers are done: each peer sends one route fakefilter accepts and one it
	// rejects.
	filterThirdpartyRoutesWant = 2
	// filterThirdpartyRejected is the prefix both peers send and fakefilter
	// rejects (the .ci sets ze_fakefilter_reject_prefix to it).
	filterThirdpartyRejected = "10.99.0.0/24"
)

// filterThirdpartyAccepted names the route each transport accepted: peer1's,
// judged through the internal copy's slot, and peer2's, judged by the forked
// copy over the batch.
var filterThirdpartyAccepted = []string{prefixTenZero, prefixTenOne}

// filterWireThirdpartyCompiledIn waits for every peer's End-of-RIB, which a
// session counts only after the import verdict of every UPDATE before it, so
// each route has been judged when the RIB is read. The accepted routes reach
// the RIB after that count, so it waits for them (waitRIBHoldsAll): each is the
// last route of its peer, so a rejected one installed before it is there too.
// It then checks the RIB holds exactly the routes fakefilter accepted, one
// per transport.
func filterWireThirdpartyCompiledIn(ctx context.Context, args []string) error {
	if len(args) != 0 {
		return errors.New("filter-wire-thirdparty-compiled-in takes no arguments")
	}
	return Observe(ctx, "filter-thirdparty-observer", &sdk.Registration{}, func(ctx context.Context, p *sdk.Plugin) error {
		if !Poll(ctx, 60, 250*time.Millisecond, func() bool { return everyPeerSentEndOfRIB(ctx, p, filterThirdpartyPeersWant) }) {
			return fmt.Errorf("not every one of the %d peers' End-of-RIB was received: their routes were never all judged",
				filterThirdpartyPeersWant)
		}
		if err := waitRIBHoldsAll(ctx, p, filterThirdpartyAccepted); err != nil {
			return err
		}
		var count int
		var readable bool
		if !Poll(ctx, 40, 250*time.Millisecond, func() bool {
			count, readable = routeCount(ctx, p, cmdShowBGPRIBReceivedCount)
			return readable
		}) {
			return errors.New(cmdShowBGPRIBReceivedCount + " never answered")
		}
		if count != filterThirdpartyRoutesWant {
			return fmt.Errorf("the RIB holds %d routes, want %d: a fakefilter verdict was not applied on one transport",
				count, filterThirdpartyRoutesWant)
		}
		rib, err := ribReceivedText(ctx, p)
		if err != nil {
			return err
		}
		for _, prefix := range filterThirdpartyAccepted {
			if !strings.Contains(rib, `"`+prefix+`"`) {
				return fmt.Errorf("the RIB lacks %s, which fakefilter accepts: %.400s", prefix, rib)
			}
		}
		if strings.Contains(rib, `"`+filterThirdpartyRejected+`"`) {
			return fmt.Errorf("the RIB holds %s, which fakefilter rejects: %.400s", filterThirdpartyRejected, rib)
		}
		os.Stderr.WriteString("OK: the RIB holds the 2 routes fakefilter accepted, none it rejected\n") //nolint:errcheck // stderr write; the runner reads it
		return nil
	})
}

// waitRIBHoldsAll waits until the received RIB holds every prefix. The RIB
// plugin installs a route some time after the session judged it, so an
// End-of-RIB counted by the session does not say the RIB has the route. Routes
// of one peer reach the RIB in the order it sent them: a caller that names the
// last route of each peer knows the RIB has every earlier one it will hold.
func waitRIBHoldsAll(ctx context.Context, p *sdk.Plugin, prefixes []string) error {
	last := "never read"
	if Poll(ctx, 40, 250*time.Millisecond, func() bool {
		rib, err := ribReceivedText(ctx, p)
		if err != nil {
			last = err.Error()
			return false
		}
		last = rib
		for _, prefix := range prefixes {
			if !strings.Contains(rib, `"`+prefix+`"`) {
				return false
			}
		}
		return true
	}) {
		return nil
	}
	return fmt.Errorf("the RIB never held all of %s, each the last route its peer sent and each accepted: %.600s",
		strings.Join(prefixes, " "), last)
}

// ribReceivedText answers the received RIB as JSON text, for a search by
// prefix.
func ribReceivedText(ctx context.Context, p *sdk.Plugin) (string, error) {
	status, value, err := dispatchValue(ctx, p, cmdShowBGPRIBReceived)
	if err != nil {
		return "", fmt.Errorf("%s: %w", cmdShowBGPRIBReceived, err)
	}
	if status != statusDone {
		return "", fmt.Errorf("%s answered status %s", cmdShowBGPRIBReceived, status)
	}
	text, err := json.Marshal(value)
	if err != nil {
		return "", fmt.Errorf("%s: encode the answer: %w", cmdShowBGPRIBReceived, err)
	}
	return string(text), nil
}

// everyPeerSentEndOfRIB answers whether want peers are listed and each has
// received an End-of-RIB. A command that does not answer is not yet ready.
func everyPeerSentEndOfRIB(ctx context.Context, p *sdk.Plugin, want int) bool {
	rows, err := dispatchBGPPeerRows(ctx, p, "")
	// refuse-by-default: guards Poll -- every caller is a Poll predicate: an answer that cannot be read is not yet ready, and the caller's poll refuses when no attempt is
	if err != nil {
		return false
	}
	if len(rows) != want {
		return false
	}
	for _, row := range rows {
		switch v := row["eor-received"].(type) {
		case bool:
			if !v {
				return false
			}
		case float64:
			if v < 1 {
				return false
			}
		default:
			return false
		}
	}
	return true
}
