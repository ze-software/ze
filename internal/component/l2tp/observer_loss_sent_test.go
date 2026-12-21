// Design: docs/architecture/l2tp/l2tp-9-observer.md -- which echoes are due, from the moment PPP sends them
// Related: observer_loss.go -- startEchoes, refuseEchoes, echoesDue
// Related: observer_loss_unfinished_test.go -- lossRig, the observer these tests drive

package l2tp

import (
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/subscriberid"
)

// rigRTT is how long the peer of these tests takes to answer an echo.
const rigRTT = 50 * time.Millisecond

// assign gives rigLogin a new session that has its IPv4 address and whose
// network phase is not over yet, and answers its Birth.
func (r *lossRig) assign() subscriberid.L2TPBirth {
	r.t.Helper()
	birth := newObserverFixtureBirth(r.t)
	r.event(birth, ObserverEventSessionIPAssigned, rigLogin, 0)
	return birth
}

// send lets PPP send count echoes, one a second, and the peer answer each one
// rigRTT later, but for the echo numbered lost. It returns just before the
// answer to one more echo arrives.
func (r *lossRig) send(birth subscriberid.L2TPBirth, count, lost int) {
	r.t.Helper()
	time.Sleep(time.Second)
	for echo := range count {
		time.Sleep(rigRTT)
		if echo != lost {
			r.event(birth, ObserverEventEchoRTT, rigLogin, rigRTT)
		}
		time.Sleep(time.Second - rigRTT)
	}
	time.Sleep(rigRTT / 2)
}

// requireUnknownLoss checks that neither view of the observer has a loss for
// rigLogin.
func (r *lossRig) requireUnknownLoss(why string) {
	r.t.Helper()
	require.Nil(r.t, r.observer.EchoState(rigLogin).LossRatio, "show l2tp echo: %s", why)
	for _, summary := range r.observer.LoginSummaries() {
		if summary.Login == rigLogin {
			require.Nil(r.t, summary.LossRatio, "show l2tp health: %s", why)
		}
	}
}

// TestEchoLossOfAHealthyLoginStaysZero reads the loss every 50 milliseconds,
// over several buckets, of a login whose peer answers every echo. Its session
// came up 300 milliseconds after its first bucket began.
//
// VALIDATES: the loss is unknown or zero at every moment, whatever the phase of
// the echoes in the bucket and on both sides of a bucket's end.
// PREVENTS: an echo that is still on its way being counted lost.
func TestEchoLossOfAHealthyLoginStaysZero(t *testing.T) {
	const step = rigRTT
	for _, interval := range []time.Duration{time.Second, 30 * time.Second} {
		t.Run(interval.String(), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				observer, generation := newObserverFixture(t, observerConfig{
					MaxSessions: 1, EventRingSize: 4, MaxLogins: 1, BucketCount: 4, EchoInterval: interval,
				})
				rig := &lossRig{t: t, observer: observer, generation: generation}
				birth := rig.assign()
				time.Sleep(6 * step)
				observer.startEchoes(generation, birth, rigLogin)
				up := time.Now()

				known := 0
				answer := up.Add(interval + rigRTT)
				for time.Since(up) < 3*BucketInterval+BucketInterval/2 {
					if loss := observer.EchoState(rigLogin).LossRatio; loss != nil {
						known++
						require.Zero(t, *loss, "%s after session-up", time.Since(up))
					}
					time.Sleep(step)
					if time.Now().Equal(answer) {
						rig.event(birth, ObserverEventEchoRTT, rigLogin, rigRTT)
						answer = answer.Add(interval)
					}
				}
				require.Len(t, observer.LoginSamples(rigLogin), 3, "the run crossed three bucket ends")
				require.Positive(t, known, "the loss was never known")
			})
		})
	}
}

// TestEchoLossShowsOneLostEcho drops one echo in the middle of a run.
//
// VALIDATES: an echo that did not come back within one interval is lost.
// PREVENTS: the wait for an answer on its way hiding a real loss.
func TestEchoLossShowsOneLostEcho(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		rig := newLossRig(t)
		birth := rig.assign()
		rig.observer.startEchoes(rig.generation, birth, rigLogin)
		rig.send(birth, 10, 4)
		rig.requireLoss(0.1)
	})
}

// TestEchoLossWaitsForTheWholeNetworkPhase assigns the IPv4 address five
// seconds before IPv6CP completes, which is when PPP starts its echoes.
//
// VALIDATES: the loss is unknown until PPP sends echoes, then counts them only:
// zero for a peer that answers, one for a peer that does not.
// PREVENTS: a new login that reads 100% loss, and is listed first, because its
// second address family is slow.
func TestEchoLossWaitsForTheWholeNetworkPhase(t *testing.T) {
	for _, tc := range []struct {
		name     string
		answered bool
		loss     float64
	}{
		{"peer answers", true, 0},
		{"peer is silent", false, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				rig := newLossRig(t)
				birth := rig.assign()
				time.Sleep(5 * time.Second)
				rig.requireUnknownLoss("PPP sent no echo yet")

				rig.observer.startEchoes(rig.generation, birth, rigLogin)
				if tc.answered {
					rig.send(birth, 10, -1)
				} else {
					time.Sleep(10 * time.Second)
				}
				rig.requireLoss(tc.loss)
			})
		})
	}
}

// TestEchoLossFollowsTheRestartedTicker renegotiates LCP inside a session, over
// the moment of its eleventh echo, which PPP then does not send. PPP starts its
// echo ticker again at the end.
//
// VALIDATES: the echoes after the renegotiation are due from the new start of
// the ticker, and those before it stay counted.
// PREVENTS: a healthy login that shows loss after a renegotiation.
func TestEchoLossFollowsTheRestartedTicker(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		rig := newLossRig(t)
		birth := rig.assign()
		rig.observer.startEchoes(rig.generation, birth, rigLogin)
		rig.send(birth, 9, -1)
		time.Sleep(rigRTT / 2)
		rig.event(birth, ObserverEventEchoRTT, rigLogin, rigRTT)

		time.Sleep(1450 * time.Millisecond)
		rig.observer.startEchoes(rig.generation, birth, rigLogin)
		rig.send(birth, 5, -1)
		rig.requireLoss(0)
	})
}

// TestEchoLossUnknownForAPeerWithoutEcho rejects Echo-Request, as a peer that
// does not implement it does, then connects the login again from another peer.
//
// VALIDATES: the loss is unknown for as long as that session has the login, a
// renegotiation included, and the login sorts after a healthy one. A later
// session of the login has its own loss.
// PREVENTS: a working login listed first with 100% loss of echoes that PPP
// does not send.
func TestEchoLossUnknownForAPeerWithoutEcho(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		rig := newLossRig(t)
		healthy := newObserverFixtureBirth(t)
		rig.event(healthy, ObserverEventSessionIPAssigned, "bob", 0)
		rig.observer.startEchoes(rig.generation, healthy, "bob")
		birth := rig.assign()
		rig.observer.startEchoes(rig.generation, birth, rigLogin)
		time.Sleep(2 * time.Second)
		rig.event(healthy, ObserverEventEchoRTT, "bob", rigRTT)
		rig.observer.refuseEchoes(rig.generation, birth, rigLogin)
		rig.requireUnknownLoss("the peer refused Echo-Request")

		summaries := rig.observer.LoginSummaries()
		slices.SortStableFunc(summaries, compareEchoLoss)
		require.Len(t, summaries, 2)
		assert.Equal(t, "bob", summaries[0].Login)
		assert.Equal(t, rigLogin, summaries[1].Login, "an unknown loss sorts last")

		rig.observer.startEchoes(rig.generation, birth, rigLogin)
		time.Sleep(10 * time.Second)
		rig.requireUnknownLoss("the same peer renegotiated LCP")

		rig.event(birth, ObserverEventSessionDown, rigLogin, 0)
		rig.observer.startEchoes(rig.generation, rig.assign(), rigLogin)
		time.Sleep(10 * time.Second)
		rig.requireLoss(1)
	})
}
