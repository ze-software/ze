// Design: docs/architecture/l2tp/l2tp-9-observer.md -- the echo loss of an unfinished bucket
// Related: observer.go -- Observer, LoginSummaries and EchoState, which show the loss
// Related: observer_metrics.go -- observeCQMBucket, the loss histogram of finished buckets
// Related: reactor_kernel.go -- handleSessionUp, handleSessionParamsChanged and handleEchoUnsupported, which say when PPP sends echoes

package l2tp

import (
	"time"

	l2tpevents "github.com/ze-software/ze/internal/component/l2tp/events"
	"github.com/ze-software/ze/internal/core/subscriberid"
)

// echoLoss answers the share of the due echoes that did not arrive. It answers
// false when no echo was due: that loss is unknown, and it is not zero.
func echoLoss(received, due uint64) (float64, bool) {
	if due == 0 {
		return 0, false
	}
	if received >= due {
		return 0, true
	}
	return float64(due-received) / float64(due), true
}

// startEchoes records that the PPP session of birth sends its echoes from now
// on, the first one an interval later. The reactor MUST call it when PPP
// completed the network phase, where the echo ticker starts. An address
// assignment is too early: the other address family can still be negotiating.
func (o *Observer) startEchoes(generation l2tpevents.ObservationGeneration, birth subscriberid.L2TPBirth, login string) {
	if o == nil {
		return
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	if entry, live := o.liveLoginLocked(generation, birth, login); live {
		o.startEchoesLocked(entry, time.Now())
	}
}

// refuseEchoes records that the peer of birth implements no Echo-Request, so
// PPP sends it none. The answers that never came say nothing about the line:
// the login's loss is unknown until another session takes the login over.
func (o *Observer) refuseEchoes(generation l2tpevents.ObservationGeneration, birth subscriberid.L2TPBirth, login string) {
	if o == nil {
		return
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	if entry, live := o.liveLoginLocked(generation, birth, login); live {
		entry.echoRefused = true
		entry.echoFrom = time.Time{}
	}
}

// liveLoginLocked answers the tracked login whose current session is birth. It
// answers false when the observer is closed or has another generation, and when
// the login is untracked, belongs to another session by now, or is down. Its
// caller MUST hold Observer.mu.
func (o *Observer) liveLoginLocked(generation l2tpevents.ObservationGeneration, birth subscriberid.L2TPBirth, login string) (*lruEntry, bool) {
	if generation != o.generation {
		return nil, false
	}
	if o.admission == observerUnspecified {
		return nil, false
	}
	if o.admission == observerClosed {
		return nil, false
	}
	entry := o.logins[login]
	if entry == nil {
		return nil, false
	}
	if entry.contributor != birth {
		return nil, false
	}
	return entry, !entry.downConsumed
}

// startEchoesLocked counts the due echoes from at on, and keeps those an
// earlier run of echoes left in the current bucket. Only an answer closes a
// bucket, so a run can start after the bucket ended. The count then starts over
// without the echoes of that bucket, and later runs add to it until an answer
// comes: a login that redials and stays silent is not as healthy as its last
// answers were. Its caller MUST hold Observer.mu.
func (o *Observer) startEchoesLocked(entry *lruEntry, at time.Time) {
	// Sampling is off, or no echo fits in a bucket and the loss is never known.
	// No login starts then, so echoesDue never divides by zero.
	if o.expectedEchoesPerBucket == 0 {
		return
	}
	if entry.echoRefused {
		return
	}
	o.stopEchoesLocked(entry, at)
	if !entry.echoesLate {
		if at.Sub(entry.current.Start) >= BucketInterval {
			entry.echoesLate = true
			entry.echoesBefore = 0
		}
	}
	entry.echoFrom = at
}

// stopEchoesLocked records that no echo is sent from at on. It changes nothing
// when none was being sent. Its caller MUST hold Observer.mu.
func (o *Observer) stopEchoesLocked(entry *lruEntry, at time.Time) {
	entry.echoesBefore = entry.echoesDue(at, o.echoInterval)
	entry.echoFrom = time.Time{}
}

// echoesDue counts the echoes of the current bucket whose answer is due at now.
// An answer is due one interval after its echo was sent, so an echo still on
// its way is not counted lost. An echo that a run of the bucket sent after its
// end is not counted, so a bucket that ended and that no later answer closed yet
// counts as a full one. Late runs count all of their echoes.
func (entry *lruEntry) echoesDue(now time.Time, interval time.Duration) uint64 {
	if entry.echoFrom.IsZero() {
		return entry.echoesBefore
	}
	begin := entry.current.Start
	if entry.echoFrom.After(begin) {
		begin = entry.echoFrom
	}
	end := now.Add(-interval)
	if !entry.echoesLate {
		if bucketEnd := entry.current.Start.Add(BucketInterval); end.After(bucketEnd) {
			end = bucketEnd
		}
	}
	return entry.echoesBefore + uint64(max(end.Sub(begin), 0)/interval)
}

// echoesDueAtClose answers the echoes that were due in the current bucket, which
// has ended and is about to close. A bucket with an answer owes those of the whole
// interval. One without an answer owes them only when the session that sends
// echoes now was up before the bucket ended: PPP ends a session whose echoes stay
// unanswered, so an older silent bucket is time in which the login had no session.
// Its caller MUST hold Observer.mu.
func (o *Observer) echoesDueAtClose(entry *lruEntry) uint64 {
	if entry.current.EchoCount > 0 {
		return o.expectedEchoesPerBucket
	}
	if entry.echoFrom.IsZero() {
		return 0
	}
	if entry.echoFrom.Before(entry.current.Start.Add(BucketInterval)) {
		return o.expectedEchoesPerBucket
	}
	return 0
}

// lossLocked answers the echo loss of the login's current bucket at now, or of
// the runs that began after that bucket ended. It is nil when the loss is
// unknown: no answer is due yet, or the peer implements no Echo-Request. Its
// caller MUST hold Observer.mu.
func (o *Observer) lossLocked(entry *lruEntry, now time.Time) *float64 {
	// refuse-by-default: guards compareEchoLoss -- nil is the unknown loss it sorts last
	if entry.echoRefused {
		return nil
	}
	received := entry.current.EchoCount
	if entry.echoesLate {
		// An answer closes the bucket and ends this case, so none came yet.
		received = 0
	}
	loss, known := echoLoss(received, entry.echoesDue(now, o.echoInterval))
	// refuse-by-default: guards compareEchoLoss -- nil is the unknown loss it sorts last
	if !known {
		return nil
	}
	return &loss
}
