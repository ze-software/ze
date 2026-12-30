// Design: docs/architecture/api/process-protocol.md -- update-route failure-cause 4 and 5
// Related: session_ownership.go -- allow, which leaves a held route off the wire
// Related: replay_transition.go -- the offer and the commit of a replay transaction
// Related: source_receipt.go -- whether a source can still send its routes

package reactor

import (
	"errors"

	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// routeLeftAlone is why the engine left an offered route as the destination holds
// it. It answers errors.Is for rpc.ErrRouteUnsettled or rpc.ErrRouteSourceEnded, so
// the sender offers the route again instead of ending its refresh.
type routeLeftAlone struct {
	reason string
	cause  error
}

func (e *routeLeftAlone) Error() string { return e.reason }

func (e *routeLeftAlone) Unwrap() error { return e.cause }

// routeUnsettled says that an election owes the route or a newer write overtook it.
func routeUnsettled(reason string) error {
	return &routeLeftAlone{reason: reason, cause: rpc.ErrRouteUnsettled}
}

// routeSourceEnded says that the source of the route can no longer send it. Malformed
// provenance MUST NOT use it: no later offer repairs that.
func routeSourceEnded(reason string) error {
	return &routeLeftAlone{reason: reason, cause: rpc.ErrRouteSourceEnded}
}

var (
	errHeldRouteSkipped = routeUnsettled(heldRouteSkippedReason)
	errHeldRouteEnded   = routeSourceEnded("bound replay not sent: the source of the route was removed, or its import policy changed")
	errReplayKeyOwed    = routeUnsettled("an election owes this route and sends its own answer, so the route was not offered to the export policy; offer it again later")
)

// leftAlone reports whether err says that the engine left the route alone.
func leftAlone(err error) bool {
	return errors.Is(err, rpc.ErrRouteUnsettled) || errors.Is(err, rpc.ErrRouteSourceEnded)
}

// keysLeftAlone counts the keys of one bound re-send that the final writer kept off
// the wire (adjOutWrite.applyStaged), over all of its messages.
type keysLeftAlone struct {
	unsettled   int
	sourceEnded int
}

func (k *keysLeftAlone) add(item *fwdItem) {
	k.unsettled += item.expectedSkipped
	k.sourceEnded += item.sourceEnded
}

// err answers for the whole re-send, nil when the writer left no key alone. An
// unsettled key outranks one whose source ended, as in the plugin protocol.
func (k *keysLeftAlone) err() error {
	if k.unsettled != 0 {
		return errHeldRouteSkipped
	}
	if k.sourceEnded != 0 {
		return errHeldRouteEnded
	}
	return nil
}
