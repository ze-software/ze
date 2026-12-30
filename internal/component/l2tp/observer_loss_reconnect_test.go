// Design: docs/architecture/l2tp/l2tp-9-observer.md -- the echo loss of a session that starts after its login's bucket ended
// Related: observer_loss.go -- startEchoesLocked, echoesDue, lossLocked
// Related: observer_loss_unfinished_test.go -- lossRig, the observer these tests drive

package l2tp

import (
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// answeredThenGone gives rigLogin a session whose peer answers 40 echoes out of
// 40, then takes it down for good. It returns 300 seconds after the start of
// that login's bucket, which no later answer closed.
func (r *lossRig) answeredThenGone() {
	r.t.Helper()
	begun := time.Now()
	birth := r.up(rigLogin)
	r.run(birth, 40, 40)
	r.event(birth, ObserverEventSessionDown, rigLogin, 0)
	time.Sleep(300*time.Second - time.Since(begun))
	r.requireLoss(0)
}

// TestEchoLossOfASilentReconnect brings a login back 200 seconds after its last
// bucket ended, to a peer that answers nothing.
//
// VALIDATES: the loss is unknown until an echo of the new session is due, then
// it is one, and it stays one when that session goes down.
// PREVENTS: a dead line that shows the zero loss of the session before it.
func TestEchoLossOfASilentReconnect(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		rig := newLossRig(t)
		rig.answeredThenGone()

		birth := rig.up(rigLogin)
		rig.requireUnknownLoss("the new session sent no echo yet")
		time.Sleep(1900 * time.Millisecond)
		rig.requireUnknownLoss("the first echo is still on its way")
		time.Sleep(2 * time.Second)
		rig.requireLoss(1)

		rig.event(birth, ObserverEventSessionDown, rigLogin, 0)
		time.Sleep(time.Minute)
		rig.requireLoss(1)
	})
}

// TestEchoLossOfARedialLoop lets a login redial over and over, to a peer that
// answers nothing, beside a login whose peer answers every echo.
//
// VALIDATES: from the first silent session on, the login has a loss of one and
// comes first, both while a session is up and between two sessions.
// PREVENTS: each redial hiding the dead line again.
func TestEchoLossOfARedialLoop(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		rig := newLossRig(t)
		rig.answeredThenGone()
		bob := rig.up("bob")
		pass := func(seconds int) {
			for range seconds {
				time.Sleep(time.Second)
				rig.event(bob, ObserverEventEchoRTT, "bob", time.Millisecond)
			}
		}
		requireWorst := func() {
			t.Helper()
			rig.requireLoss(1)
			summaries := rig.observer.LoginSummaries()
			slices.SortStableFunc(summaries, compareEchoLoss)
			require.Len(t, summaries, 2)
			assert.Equal(t, rigLogin, summaries[0].Login, "the worst login")
			require.NotNil(t, summaries[1].LossRatio)
			assert.Zero(t, *summaries[1].LossRatio, "the loss of bob")
		}

		for redial := range 12 {
			birth := rig.up(rigLogin)
			if redial > 0 {
				requireWorst()
			}
			pass(5)
			requireWorst()
			rig.event(birth, ObserverEventSessionDown, rigLogin, 0)
			pass(10)
			requireWorst()
		}
	})
}

// TestEchoLossOfSessionsTooShortToMeasure redials with sessions that end before
// the answer to their first echo is due.
//
// VALIDATES: the loss is unknown, during those sessions and between them.
// PREVENTS: a loss of zero that no echo of these sessions measured.
func TestEchoLossOfSessionsTooShortToMeasure(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		rig := newLossRig(t)
		rig.answeredThenGone()
		for range 3 {
			birth := rig.up(rigLogin)
			time.Sleep(1500 * time.Millisecond)
			rig.requireUnknownLoss("no answer was due before the session ended")
			rig.event(birth, ObserverEventSessionDown, rigLogin, 0)
			time.Sleep(10 * time.Second)
			rig.requireUnknownLoss("no answer was due in the sessions so far")
		}
	})
}

// TestEchoLossOfAHealthyReconnect brings a login back 200 seconds after its
// last bucket ended, to a peer that answers every echo.
//
// VALIDATES: the loss is unknown before the first answer, then zero, and the
// buckets that answer closes hold the echoes they held before, which is what
// the Prometheus histograms read.
// PREVENTS: a healthy login that reads as dead until its first answer.
func TestEchoLossOfAHealthyReconnect(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		rig := newLossRig(t)
		rig.answeredThenGone()

		birth := rig.up(rigLogin)
		rig.requireUnknownLoss("the new session sent no echo yet")
		time.Sleep(time.Second + rigRTT)
		rig.requireUnknownLoss("the first echo is on its way")
		rig.event(birth, ObserverEventEchoRTT, rigLogin, rigRTT)

		var counts []uint64
		for _, bucket := range rig.observer.LoginSamples(rigLogin) {
			counts = append(counts, bucket.EchoCount)
		}
		assert.Equal(t, []uint64{40, 0, 0}, counts, "the echoes of the closed buckets")

		rig.run(birth, 10, 10)
		rig.requireLoss(0)
	})
}

// TestEchoLossUnknownForAnIntervalLongerThanABucket reconnects a login that is
// sampled every 150 seconds, to a peer that answers nothing.
//
// VALIDATES: the loss stays unknown, as it is for such an interval before any
// reconnect.
// PREVENTS: a login that has a loss only when it is a bad one.
func TestEchoLossUnknownForAnIntervalLongerThanABucket(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		observer, generation := newObserverFixture(t, observerConfig{
			MaxSessions: 1, EventRingSize: 4, MaxLogins: 1, BucketCount: 4, EchoInterval: 150 * time.Second,
		})
		rig := &lossRig{t: t, observer: observer, generation: generation}
		birth := rig.up(rigLogin)
		time.Sleep(400 * time.Second)
		rig.requireUnknownLoss("the first session")
		rig.event(birth, ObserverEventSessionDown, rigLogin, 0)
		rig.up(rigLogin)
		time.Sleep(400 * time.Second)
		rig.requireUnknownLoss("the reconnected session")
	})
}
