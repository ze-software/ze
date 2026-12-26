// Design: docs/architecture/firewall/table-ownership-and-shutdown-flush.md -- what an owner tells the operator after a change that failed
// Related: engine.go -- answerRefusedApply
// Related: backend.go -- ErrApplyUnconfirmed

package firewall

import (
	"errors"
	"fmt"

	"github.com/ze-software/ze/internal/core/opererr"
)

// CauseOf answers the cause inside the operator error err holds, without the
// explanation and the fix of that error. Both describe the moment of the failure: "the
// new rules may already be active" is false once the previous rules are applied again.
// An operator error with no cause becomes its problem, and any other error comes back as
// it is.
func CauseOf(err error) error {
	for {
		operator, ok := errors.AsType[*opererr.Error](err)
		if !ok {
			return err
		}
		cause := operator.Unwrap()
		if cause == nil {
			return errors.New(operator.Problem())
		}
		err = cause
	}
}

// JoinPutBackFailure is the evidence of a change that failed with err when applying the
// previous tables again failed with putBackErr. It has one line, because the operator
// error that carries it ends with a fix of its own. errors.Is finds both causes.
func JoinPutBackFailure(err, putBackErr error) error {
	return fmt.Errorf("%w; applying the previous tables again failed: %w", CauseOf(err), CauseOf(putBackErr))
}

// AnswerPutBack is the operator error of a commit that the dataplane did not confirm
// (cause), after the previous tables were registered and reconciled again with result.
// rules names what the commit changed, in the plural: "firewall rules".
func AnswerPutBack(rules string, cause error, result ReconcileResult) error {
	why := "The firewall did not confirm the new ones, so Ze applied the previous " + rules + " again and they are active"
	if result == ReconcileQueued {
		switch LastQueuedReason() {
		case QueuedNotConnected:
			why = "The firewall did not confirm the new ones and may hold them. VPP is not connected, and Ze applies the previous " +
				rules + " when VPP connects"
		case QueuedRestore, QueuedNone:
			why = "The firewall did not confirm the new ones and may hold them. A filter restore is in progress, and Ze applies the previous " +
				rules + " when it ends"
		default:
			panic("BUG: firewall: unknown QueuedReason")
		}
	}
	return opererr.Wrap(CauseOf(cause), "The commit did not change the "+rules, why,
		"ze show firewall ruleset lists the active rules; then commit the change again")
}
