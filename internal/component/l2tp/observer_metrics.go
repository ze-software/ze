// Design: docs/architecture/l2tp/l2tp-10-metrics.md -- echo quality added up over all logins
// Related: observer.go -- maybeCloseBucket, which finishes a bucket

package l2tp

import (
	"log/slog"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/report"
)

// observeCQMBucket adds one finished bucket, in which echoesDue answers were due,
// to the quality histograms. The observer MUST call it on the binding it holds,
// never on the replaceable global pointer.
func (m *l2tpMetrics) observeCQMBucket(bucket CQMBucket, echoesDue uint64) {
	if m == nil {
		return
	}
	if bucket.EchoCount > 0 {
		m.lcpEchoRTTSecs.Observe(bucket.AvgRTT().Seconds())
	}
	if loss, known := echoLoss(bucket.EchoCount, echoesDue); known {
		m.lcpEchoLossRatio.Observe(loss)
	}
}

// addBucketState adds count to the logins whose last finished bucket has the
// state of the newest bucket of ring. A ring with no finished bucket is not
// counted. The observer MUST add 1 after a bucket joins the ring, and MUST take 1
// away before the next one does and before it gives the ring up. An observer takes
// away only what it added, so two observers on one registry do not disturb each
// other's counts.
func (m *l2tpMetrics) addBucketState(ring *sampleRing, count float64) {
	if m == nil {
		return
	}
	if last, finished := ring.last(); finished {
		m.bucketState.With(last.State.String()).Add(count)
	}
}

// reportObserverStartFailure MUST run after Subsystem.mu is released; startup
// MUST retain the actual cause without publishing a partially admitted root.
func reportObserverStartFailure(logger *slog.Logger, cause error) {
	const problem = "L2TP could not start session monitoring"
	const why = "Sessions need an original observation scope before publication"
	const fix = "ze doctor"
	refusal := opererr.Wrap(cause, problem, why, fix)
	logger.Warn(refusal.Error(), "code", report.CodeInternalDefect)
	report.RaiseWarningFix(SubsystemName, report.CodeInternalDefect, "session monitoring", problem+": "+why, fix,
		map[string]any{reportFieldCause: cause.Error()})
}
