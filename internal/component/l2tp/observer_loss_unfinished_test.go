// Design: docs/architecture/l2tp/l2tp-9-observer.md -- the echo loss of an unfinished bucket
// Related: observer_loss.go -- echoLoss, startEchoes, echoesDue
// Related: show_health.go -- handleShowL2TPHealth, which sorts by the loss

package l2tp

import (
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command/commandtest"
	l2tpevents "github.com/ze-software/ze/internal/component/l2tp/events"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/subscriberid"
)

// rigLogin is the login that the tests of one login follow.
const rigLogin = "alice"

// lossRig is a real observer that samples each login once a second, driven on
// the virtual clock of a synctest bubble.
type lossRig struct {
	t          *testing.T
	observer   *Observer
	generation l2tpevents.ObservationGeneration
}

func newLossRig(t *testing.T) *lossRig {
	t.Helper()
	observer, generation := newObserverFixture(t, observerConfig{
		MaxSessions: 8, EventRingSize: 4, MaxLogins: 8, BucketCount: 4, EchoInterval: time.Second,
	})
	return &lossRig{t: t, observer: observer, generation: generation}
}

func (r *lossRig) event(birth subscriberid.L2TPBirth, kind ObserverEventType, login string, rtt time.Duration) {
	r.t.Helper()
	require.NoError(r.t, r.observer.observeEvent(r.generation, cqmAPIEvent(birth, kind, time.Now(), rtt), login))
}

// up assigns an address to a new session of login, which sends echoes from
// then on, and answers its Birth.
func (r *lossRig) up(login string) subscriberid.L2TPBirth {
	r.t.Helper()
	birth := newObserverFixtureBirth(r.t)
	r.event(birth, ObserverEventSessionIPAssigned, login, 0)
	r.observer.startEchoes(r.generation, birth, login)
	return birth
}

// run lets seconds pass for a session of rigLogin. The peer answers the echo of
// each of the first answered seconds. One more second then passes, because the
// answer to the last echo is due an interval after it was sent.
func (r *lossRig) run(birth subscriberid.L2TPBirth, seconds, answered int) {
	r.t.Helper()
	for second := range seconds {
		time.Sleep(time.Second)
		if second < answered {
			r.event(birth, ObserverEventEchoRTT, rigLogin, time.Millisecond)
		}
	}
	time.Sleep(time.Second)
}

// requireLoss checks the loss of rigLogin in both views of the observer.
func (r *lossRig) requireLoss(want float64) {
	r.t.Helper()
	state := r.observer.EchoState(rigLogin)
	require.NotNil(r.t, state)
	require.NotNil(r.t, state.LossRatio, "show l2tp echo has no loss")
	assert.InDelta(r.t, want, *state.LossRatio, 1e-15, "show l2tp echo")
	for _, summary := range r.observer.LoginSummaries() {
		if summary.Login == rigLogin {
			require.NotNil(r.t, summary.LossRatio, "show l2tp health has no loss")
			assert.InDelta(r.t, want, *summary.LossRatio, 1e-15, "show l2tp health")
			return
		}
	}
	r.t.Errorf("no summary for %s", rigLogin)
}

// TestEchoLossOfAnUnfinishedBucket reads the loss ten seconds into a bucket.
//
// VALIDATES: the loss counts the echoes due so far, so a healthy login reads
// zero, one that lost half reads one half, and one with no echo due yet has no
// loss at all.
// PREVENTS: a healthy login that reads 90% loss because the bucket has 90
// seconds to go, and an unknown loss that reads zero.
func TestEchoLossOfAnUnfinishedBucket(t *testing.T) {
	for _, tc := range []struct {
		name     string
		answered int
		loss     float64
	}{
		{"healthy", 10, 0},
		{"half lost", 5, 0.5},
		{"all lost", 0, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				rig := newLossRig(t)
				alice := rig.up(rigLogin)
				assert.Nil(t, rig.observer.EchoState(rigLogin).LossRatio, "no echo was due yet")
				assert.Nil(t, rig.observer.LoginSummaries()[0].LossRatio, "no echo was due yet")
				rig.run(alice, 10, tc.answered)
				rig.requireLoss(tc.loss)
			})
		})
	}
}

// TestEchoLossAfterABucketCloses reads the loss of the second bucket, and of a
// first one that lasted its whole interval.
//
// VALIDATES: a new bucket counts its own echoes only, and a bucket read at its
// end gives the loss the Prometheus gauge gets when it closes.
// PREVENTS: a loss that starts again at 100% every 100 seconds.
func TestEchoLossAfterABucketCloses(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		rig := newLossRig(t)
		alice := rig.up(rigLogin)
		rig.run(alice, 100, 75)
		rig.requireLoss(0.25)
		closed, known := echoLoss(75, rig.observer.expectedEchoesPerBucket)
		require.True(t, known)
		rig.requireLoss(closed)

		rig.event(alice, ObserverEventEchoRTT, rigLogin, time.Millisecond)
		rig.run(alice, 20, 20)
		require.Len(t, rig.observer.LoginSamples(rigLogin), 1, "the first bucket closed")
		rig.requireLoss(0)
	})
}

// TestEchoLossSkipsTheTimeWithNoSession takes a login down twice, inside one
// bucket and over several, and stops the observer.
//
// VALIDATES: the seconds with no session up, and those after the observer
// stopped, owe no echo.
// PREVENTS: a login that lost nothing reading as the worst one because it
// disconnected or reconnected.
func TestEchoLossSkipsTheTimeWithNoSession(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		rig := newLossRig(t)
		alice := rig.up(rigLogin)
		rig.run(alice, 40, 40)
		rig.event(alice, ObserverEventSessionDown, rigLogin, 0)
		time.Sleep(20 * time.Second)
		rig.requireLoss(0)

		alice = rig.up(rigLogin)
		rig.run(alice, 10, 5)
		rig.requireLoss(0.1)

		rig.event(alice, ObserverEventSessionDown, rigLogin, 0)
		time.Sleep(260 * time.Second)
		alice = rig.up(rigLogin)
		rig.run(alice, 10, 10)
		rig.requireLoss(0)

		rig.observer.Stop()
		time.Sleep(50 * time.Second)
		rig.requireLoss(0)
	})
}

// TestShowL2TPHealthSortsByEchoLoss runs the registered command over a real
// observer whose logins lost different shares of their echoes. The login with
// the slowest answers lost none.
//
// VALIDATES: the worst loss comes first, equal losses keep the login order, a
// loss of zero is shown, and logins with no loss yet come last with no
// loss-ratio key.
// PREVENTS: a sort on the round-trip time, and an unknown loss shown as zero.
func TestShowL2TPHealthSortsByEchoLoss(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		rig := newLossRig(t)
		answered := map[string]int{"amy": 5, "ann": 8, "bob": 10, "cat": 8}
		births := map[string]subscriberid.L2TPBirth{}
		for login := range answered {
			births[login] = rig.up(login)
		}
		for second := range 10 {
			time.Sleep(time.Second)
			for login, birth := range births {
				rtt := time.Millisecond
				if login == "bob" {
					rtt = 90 * time.Millisecond
				}
				if second < answered[login] {
					rig.event(birth, ObserverEventEchoRTT, login, rtt)
				}
			}
		}
		time.Sleep(time.Second) // the answer to the last echo is due now
		rig.up("dan")
		rig.up("abe")

		PublishService(&Subsystem{observer: rig.observer})
		t.Cleanup(func() { PublishService(nil) })
		var health *plugindispatch.RPCRegistration
		registrations := plugindispatch.AllBuiltinRPCs()
		for i := range registrations {
			if registrations[i].WireMethod == "ze-l2tp:show-health" {
				health = &registrations[i]
			}
		}
		require.NotNil(t, health, "show l2tp health is not registered")
		resp, err := health.Handler(nil, commandtest.Args())
		require.NoError(t, err)
		require.Equal(t, plugin.StatusDone, resp.Status, resp.Error)
		data, isMap := resp.Data.(plugin.Map)
		require.True(t, isMap, "data is %T", resp.Data)
		rows, isRows := data["logins"].([]map[string]any)
		require.True(t, isRows, "logins is %T", data["logins"])

		want := []struct {
			login string
			loss  any
		}{{"amy", 0.5}, {"ann", 0.2}, {"cat", 0.2}, {"bob", 0.0}, {"abe", nil}, {"dan", nil}}
		require.Len(t, rows, len(want))
		for i, row := range rows {
			assert.Equal(t, want[i].login, row["login"], "row %d", i)
			loss, shown := row["loss-ratio"]
			assert.Equal(t, want[i].loss != nil, shown, "loss-ratio of %s", want[i].login)
			assert.Equal(t, want[i].loss, loss, "loss-ratio of %s", want[i].login)
		}
	})
}
