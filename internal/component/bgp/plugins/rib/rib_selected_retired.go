// Design: docs/architecture/plugin/rib-storage-design.md -- selected refresh settlement.
// Design: docs/architecture/api/process-protocol.md -- update-route command and admission results.
// Related: rib_selected_dispatch.go -- the destination worker that settles the refusal.
// Related: rib_selected_refresh_configured.go -- the bound request that can meet it.
package rib

import (
	"errors"
	"fmt"

	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// sessionRetiredRefusal is the engine's definite refusal of one request bound
// to one destination Session: the result validated, it carries failure-cause 1,
// and its error answers rpc.ErrTargetSessionRetired. Nothing of the refused
// request reached the Session. It does not by itself prove that the Session is
// over: sessionEnded answers that. Only classifyRetiredSession (update-route)
// and classifyEndedSession (select-routes, select-refresh) build one, so the
// destination worker never reads this fact from a failure's text, a transport
// error, or a result that failed validation.
type sessionRetiredRefusal struct{ refusal error }

func (retired *sessionRetiredRefusal) Error() string { return retired.refusal.Error() }
func (retired *sessionRetiredRefusal) Unwrap() error { return retired.refusal }

// classifyRetiredSession answers a sessionRetiredRefusal for a bound request
// whose answer is the typed retired-session cause, and nil for every other
// answer. Each nil keeps today's unknown outcome and its retry:
//   - an unbound request: one retired Session among its targets says nothing
//     about the others, and the engine never classifies it;
//   - a transport failure: there is no result, so no cause;
//   - cause zero or absent: the engine did not say the Session retired;
//   - a result that failed validation: Err answers the validation error, never
//     rpc.ErrTargetSessionRetired, so its cause is not believed.
func classifyRetiredSession(destinationSession uint64, output *rpc.UpdateRouteOutput, answer error) error {
	if destinationSession == 0 {
		return nil
	}
	if output == nil {
		return nil
	}
	if output.FailureCause != rpc.UpdateRouteFailureTargetRetired {
		return nil
	}
	if !errors.Is(answer, rpc.ErrTargetSessionRetired) {
		return nil
	}
	return &sessionRetiredRefusal{refusal: answer}
}

// classifyEndedSession answers a sessionRetiredRefusal for a selected call whose
// validated answer is the typed ended-session cause, and the answer unchanged
// for every other one, nil included. The engine's other refusals of a selected
// call stay an unknown outcome and are retried: a reload that changes the owner
// snapshot refuses a batch for a Session that is still established, and a
// worker that stopped there would lose that Session's routes.
func classifyEndedSession(cause rpc.SelectedFailureCause, answer error) error {
	if cause != rpc.SelectedFailureSessionEnded {
		return answer
	}
	if !errors.Is(answer, rpc.ErrSelectedSessionEnded) {
		return answer
	}
	return &sessionRetiredRefusal{refusal: answer}
}

// settleRetiredLocked settles a sessionRetiredRefusal as a definite
// non-delivery, whichever cause it carries. The worker MUST NOT send that
// Session another request afterwards, neither a retry nor a probe: DOWN ends the
// worker. What the Session can still hold after the refusal depends on the cause
// (sessionEnded). It drops the active refresh run (its captured cut and its
// pending configured replay keys, including an unconfirmed write the run still
// held) and every queued refresh, so no End is ever sent for them and joiners
// read the refusal, never a successful End. Nothing transfers to a successor Session: its own worker
// starts from its own initial sync. The Session's held output still leaves
// through DOWN (destinationDown, then destinationFinished), which this
// settlement neither replaces nor waits for, because the engine can retire a
// Session before the plugin sees its DOWN.
//
// MUST be called by the destination's own worker, with d.mu held. NOT safe for
// concurrent use.
func (d *selectedDispatch) settleRetiredLocked(destination *selectedDestination, refusal error) {
	destination.retired = refusal
	destination.failure = refusal
	destination.refreshActive = nil
	destination.refreshPending = nil
	destination.refreshOrder = nil
	destination.reofferKeys = nil
	destination.first = nil // The retired worker reports nothing.
	destination.ahead = nil
}

// sessionEnded answers whether the engine proved that this destination's Session
// is over, so that its Adj-RIB-Out ended and nothing is owed to it any more. Only
// the cause classifyEndedSession accepts carries that proof. The update-route
// cause classifyRetiredSession accepts is wider (rpc.ErrTargetSessionRetired):
// its worker sends nothing more either, but the Session can still hold the
// routes it was sent, so that worker keeps its obligations until DOWN.
// MUST be called with d.mu held.
func (destination *selectedDestination) sessionEnded() bool {
	return errors.Is(destination.retired, rpc.ErrSelectedSessionEnded)
}

// selectedRetiredError reports a destination whose Session the engine retired
// to a caller joining its output.
func selectedRetiredError(id selectedDestinationID, refusal error) error {
	return fmt.Errorf("selected output to %s Session %d was refused because the engine retired that Session (%w); its routes leave with the Session's DOWN and its successor Session sends its own initial sync, so repeat the operation once the peer is established again", id.peer, id.session, refusal)
}
