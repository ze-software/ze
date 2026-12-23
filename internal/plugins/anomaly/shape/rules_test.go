// Design: docs/architecture/anomaly/anomaly-2-shape.md -- what a change the firewall did not take leaves behind
// Related: rules.go -- settle, refuse, repair, release, adopt
// Related: doctor_rules.go -- answerRulesCheck

package shape

import (
	"errors"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command/commandtest"
	"github.com/ze-software/ze/internal/component/firewall"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/anomalyevent"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	srcA = "198.51.100.1/32"
	srcB = "198.51.100.2/32"
	srcC = "198.51.100.3/32"
)

var errDataplaneRefused = errors.New("the data plane refused the tables")

// ruleBackend is a kernel in memory. It refuses every set that holds the source in
// refuses, and answers failNext once in place of an apply. Safe for concurrent use.
type ruleBackend struct {
	mu       sync.Mutex
	sources  []string
	refuses  string
	failNext error
}

func (b *ruleBackend) Apply(tables []firewall.Table) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if err := b.failNext; err != nil {
		b.failNext = nil
		if errors.Is(err, sdk.ErrRunningConfigLost) {
			b.sources = nil
		}
		return err
	}
	wanted := sourcesOf(tables)
	if slices.Contains(wanted, b.refuses) {
		return errDataplaneRefused
	}
	b.sources = wanted
	return nil
}

func (*ruleBackend) ListTables() ([]firewall.Table, error)                { return nil, nil }
func (*ruleBackend) GetCounters(string) ([]firewall.ChainCounters, error) { return nil, nil }
func (*ruleBackend) Close() error                                         { return nil }

func (b *ruleBackend) fail(err error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.failNext = err
}

func (b *ruleBackend) refuse(source string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.refuses = source
}

// sourcesOf returns the sorted sources that the terms of tables match.
func sourcesOf(tables []firewall.Table) []string {
	var sources []string
	for _, table := range tables {
		for _, term := range table.Chains[0].Terms {
			for _, match := range term.Matches {
				if source, ok := match.(firewall.MatchSourceAddress); ok {
					sources = append(sources, source.Prefixes[0].String())
				}
			}
		}
	}
	slices.Sort(sources)
	return sources
}

type clockTimer struct {
	after   time.Duration
	fn      func()
	stopped bool
}

func (t *clockTimer) Stop() bool {
	was := t.stopped
	t.stopped = true
	return !was
}

// ruleHarness is a published responder over the real firewall registry and a kernel
// in memory. Its timers run when the test fires them.
type ruleHarness struct {
	t       *testing.T
	kernel  *ruleBackend
	r       *responder
	timers  []*clockTimer
	reverts *fakeCounter
}

var ruleBackendID atomic.Uint64

func useFirewall(t *testing.T) *ruleHarness {
	t.Helper()
	h := &ruleHarness{t: t, kernel: &ruleBackend{}, reverts: &fakeCounter{}}
	name := "anomaly-rules-" + strconv.FormatUint(ruleBackendID.Add(1), 10)
	require.NoError(t, firewall.RegisterBackend(name, func() (firewall.Backend, error) { return h.kernel, nil }))
	require.NoError(t, firewall.LoadBackend(name))
	seam := applyTables
	applyTables = productionApplyTables
	metricsPtr.Store(&shapeMetrics{
		armed: fakeGauge{}, reverted: h.reverts, armRefused: &fakeCounter{}, killswitch: &fakeCounter{},
	})
	t.Cleanup(func() {
		applyTables = seam
		metricsPtr.Store(nil)
		setGlobalResponder(nil)
		assert.NoError(t, firewall.RegisterTables(owner, nil))
		assert.NoError(t, firewall.CloseBackend())
	})
	h.publish()
	return h
}

// publish puts a new armed responder in service, as activate does.
func (h *ruleHarness) publish() {
	h.r = newResponder(armedCfg())
	h.r.afterFunc = func(d time.Duration, fn func()) stopper {
		timer := &clockTimer{after: d, fn: fn}
		h.timers = append(h.timers, timer)
		return timer
	}
	setGlobalResponder(h.r)
}

// running returns the timers with this wait that are not stopped.
func (h *ruleHarness) running(wait time.Duration) []*clockTimer {
	var timers []*clockTimer
	for _, timer := range h.timers {
		if !timer.stopped && timer.after == wait {
			timers = append(timers, timer)
		}
	}
	return timers
}

// retry fires the one retry timer.
func (h *ruleHarness) retry() {
	h.t.Helper()
	timers := h.running(retryInterval)
	require.Len(h.t, timers, 1, "one retry must be waiting")
	timers[0].stopped = true
	timers[0].fn()
}

func (h *ruleHarness) clear(source string) {
	h.r.onCleared(&anomalyevent.AnomalyCleared{Entity: netip.MustParsePrefix(source)})
}

func (h *ruleHarness) requireKernel(sources ...string) {
	h.t.Helper()
	h.kernel.mu.Lock()
	defer h.kernel.mu.Unlock()
	require.Equal(h.t, strings.Join(sources, " "), strings.Join(h.kernel.sources, " "), "sources in the kernel")
}

// requireReconcile applies the registry as any other firewall owner does.
func (h *ruleHarness) requireReconcile() {
	h.t.Helper()
	require.NoError(h.t, firewall.ApplyAll(), "the reconcile of another firewall owner")
}

// shown is what `show anomaly shape` answers about the sources.
type shown struct {
	armed, unconfirmed, withdrawing, refused string
}

func showData(t *testing.T) plugin.Map {
	t.Helper()
	resp, err := handleShowAnomalyShape(nil, commandtest.Args())
	require.NoError(t, err)
	data, ok := resp.Data.(plugin.Map)
	require.True(t, ok, "Data is %T", resp.Data)
	return data
}

// requireShown checks the sources that show answers, and that the doctor reports a
// finding exactly when show answers an error.
func requireShown(t *testing.T, want shown, finding bool) {
	t.Helper()
	data := showData(t)
	list := func(key string) string {
		sources, _ := data[key].([]string)
		return strings.Join(sources, " ")
	}
	require.Equal(t, want, shown{
		armed: list("armed"), unconfirmed: list("unconfirmed"), withdrawing: list("withdrawing"), refused: list("refused"),
	})
	_, hasError := data["error"]
	require.Equal(t, finding, hasError, "show answers %v", data)

	findings, err := answerRulesCheck(rulesCheck, loadGlobalResponder())
	require.NoError(t, err)
	if !finding {
		require.Empty(t, findings)
		return
	}
	require.Len(t, findings, 1)
	require.Equal(t, codeDoctorAnomalyShapeRulesNotApplied, findings[0].Code)
	for _, sources := range []string{want.unconfirmed, want.withdrawing, want.refused} {
		for source := range strings.FieldsSeq(sources) {
			require.Contains(t, findings[0].Message, source)
		}
	}
}

// VALIDATES: a source the firewall refuses is not armed, holds no place under the cap
// and starts no TTL. The sources beside it stay armed, and the next one is accepted.
// PREVENTS: one refused source staying registered, which fails every later firewall
// change and blocks every later source.
func TestRefusedSourceLeavesTheOthersArmed(t *testing.T) {
	h := useFirewall(t) // The cap is 2.
	h.r.onDetected(det(srcA))
	h.kernel.refuse(srcB)
	h.r.onDetected(det(srcB))

	h.requireKernel(srcA)
	requireShown(t, shown{armed: srcA, refused: srcB}, true)
	assert.Equal(t, 1, h.r.armedCount)
	assert.Len(t, h.running(h.r.ttl()), 1, "the refused source must start no TTL")
	waiting := h.running(retryInterval)
	require.Len(t, waiting, 1, "the refused source must be tried again")
	h.requireReconcile()

	h.r.onDetected(det(srcC))
	h.requireKernel(srcA, srcC)
	requireShown(t, shown{armed: srcA + " " + srcC, refused: srcB}, true)
	assert.Equal(t, waiting, h.running(retryInterval), "the change of another source must not put the retry off")
}

// VALIDATES: a refused source is armed by the retry once the firewall takes its rule,
// with a TTL of its own, and the finding ends then.
// PREVENTS: one refusal leaving a source without a limit for its whole incident, because
// the detector reports a detection once.
// MUTATION: retryFire that only calls settle turns this red.
func TestRefusedSourceIsRetried(t *testing.T) {
	h := useFirewall(t)
	h.r.onDetected(det(srcA))
	h.kernel.refuse(srcB)
	h.r.onDetected(det(srcB))
	h.retry()
	h.requireKernel(srcA)
	requireShown(t, shown{armed: srcA, refused: srcB}, true)

	h.kernel.refuse("")
	h.retry()
	h.requireKernel(srcA, srcB)
	requireShown(t, shown{armed: srcA + " " + srcB}, false)
	assert.Len(t, h.running(h.r.ttl()), 2, "the retried source must have a TTL")
	assert.Empty(t, h.running(retryInterval))
}

// VALIDATES: a source that stays refused goes behind the others that wait, so each of
// them gets its turn.
// PREVENTS: one source the firewall never takes holding back every other refused one.
// MUTATION: retryRefused that puts a refused source back at the front turns this red.
func TestSourceThatStaysRefusedHoldsNoOtherBack(t *testing.T) {
	h := useFirewall(t)
	h.kernel.refuse(srcA)
	h.r.onDetected(det(srcA))
	h.kernel.fail(errDataplaneRefused)
	h.r.onDetected(det(srcB))
	requireShown(t, shown{refused: srcA + " " + srcB}, true)

	h.retry() // A is refused again.
	requireShown(t, shown{refused: srcA + " " + srcB}, true)
	h.retry()
	h.requireKernel(srcB)
	requireShown(t, shown{armed: srcB, refused: srcA}, true)
}

// VALIDATES: a refused source waits while the armed ones fill the blast-radius cap, and
// takes the place that one of them leaves.
// PREVENTS: a retry arming more sources than the operator allows.
// MUTATION: retryRefused without its test of the cap turns this red.
func TestRetryOfARefusedSourceKeepsTheCap(t *testing.T) {
	h := useFirewall(t) // The cap is 2.
	h.kernel.refuse(srcA)
	h.r.onDetected(det(srcA))
	h.kernel.refuse("")
	h.r.onDetected(det(srcB))
	h.r.onDetected(det(srcC))
	h.retry()
	h.requireKernel(srcB, srcC)
	requireShown(t, shown{armed: srcB + " " + srcC, refused: srcA}, true)

	h.clear(srcB)
	h.retry()
	h.requireKernel(srcA, srcC)
	requireShown(t, shown{armed: srcA + " " + srcC}, false)
}

// VALIDATES: a refused source is given up when no signal about it came for the TTL, and
// an ongoing signal keeps it.
// PREVENTS: a retry for ever for a source that went silent, which the detector drops
// without a clear.
// MUTATION: onOngoing without its loop over refused turns this red.
func TestSilentRefusedSourceIsGivenUp(t *testing.T) {
	h := useFirewall(t)
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	h.r.now = func() time.Time { return now }
	h.kernel.refuse(srcA)
	h.r.onDetected(det(srcA))

	now = now.Add(h.r.ttl() - time.Second)
	h.r.onOngoing(&anomalyevent.AnomalyOngoing{Entity: netip.MustParsePrefix(srcA)})
	now = now.Add(time.Second)
	h.retry()
	requireShown(t, shown{refused: srcA}, true)

	now = now.Add(h.r.ttl() - time.Second)
	h.kernel.refuse("")
	h.retry()
	h.requireKernel()
	requireShown(t, shown{}, false)
	assert.Empty(t, h.running(retryInterval))
}

// VALIDATES: the kill switch and Stop end the retry of a refused source.
// PREVENTS: a retry arming a source after the operator forced the plugin to shadow.
// MUTATION: withdrawAll that keeps refused turns this red.
func TestWithdrawalOfEverythingEndsTheRetries(t *testing.T) {
	for name, withdraw := range map[string]func(*responder){
		"kill switch": (*responder).killSwitch,
		"stop":        (*responder).Stop,
	} {
		t.Run(name, func(t *testing.T) {
			h := useFirewall(t)
			h.kernel.refuse(srcA)
			h.r.onDetected(det(srcA))
			withdraw(h.r)
			requireShown(t, shown{}, false)
			assert.Empty(t, h.running(retryInterval))
		})
	}
}

// VALIDATES: a withdrawal that fails while the responder has no source is tried again, and
// its finding ends when the kernel confirms it.
// PREVENTS: the doctor reporting for ever a change that nothing tries again.
// MUTATION: scheduleRetry that does not read failure turns this red.
func TestFailedWithdrawalWithoutASourceIsRetried(t *testing.T) {
	h := useFirewall(t)
	h.kernel.fail(firewall.ErrKernelTimeout)
	h.r.killSwitch()
	requireShown(t, shown{}, true)
	h.retry()
	requireShown(t, shown{}, false)
	assert.Empty(t, h.running(retryInterval))
}

// VALIDATES: the retry of a refused source and the finding about it end with its incident.
// PREVENTS: the doctor reporting a source for ever that is no longer anomalous, and a
// retry that limits it.
func TestClearEndsTheFindingOfARefusedSource(t *testing.T) {
	h := useFirewall(t)
	h.kernel.refuse(srcA)
	h.r.onDetected(det(srcA))
	requireShown(t, shown{refused: srcA}, true)
	h.clear(srcA)
	requireShown(t, shown{}, false)
	assert.Empty(t, h.running(retryInterval))
}

// VALIDATES: a rule the kernel did not confirm is not reported armed, is tried again,
// and is still withdrawn by its TTL when no retry succeeded before.
// PREVENTS: show claiming a limit that is not there, and a registered rule nobody owns.
func TestUnconfirmedRuleIsOwned(t *testing.T) {
	for _, failure := range []error{firewall.ErrKernelTimeout, firewall.ErrApplyUnconfirmed} {
		t.Run(failure.Error(), func(t *testing.T) {
			h := useFirewall(t)
			h.kernel.fail(failure)
			h.r.onDetected(det(srcA))
			h.requireKernel()
			requireShown(t, shown{unconfirmed: srcA}, true)

			h.retry()
			h.requireKernel(srcA)
			requireShown(t, shown{armed: srcA}, false)
			assert.Empty(t, h.running(retryInterval))

			h.kernel.fail(failure)
			h.r.onDetected(det(srcB))
			h.requireReconcile() // Another owner's reconcile installs the registered rule.
			h.requireKernel(srcA, srcB)
			ttls := h.running(h.r.ttl())
			require.Len(t, ttls, 2, "the unconfirmed rule must have a TTL")
			ttls[1].fn()
			h.requireKernel(srcA)
			requireShown(t, shown{armed: srcA}, false)
		})
	}
}

// VALIDATES: an unconfirmed rule that the retry finds refused leaves the registry at
// once, and its removal is owed because the kernel can hold it.
// PREVENTS: that rule failing the firewall changes of every other owner.
func TestUnconfirmedRuleThatIsRefusedLater(t *testing.T) {
	h := useFirewall(t)
	h.r.onDetected(det(srcA))
	h.kernel.fail(firewall.ErrKernelTimeout)
	h.r.onDetected(det(srcB))
	h.kernel.refuse(srcB)
	h.retry()
	requireShown(t, shown{armed: srcA, withdrawing: srcB, refused: srcB}, true)
	h.requireReconcile()

	h.retry()
	h.requireKernel(srcA)
	requireShown(t, shown{armed: srcA, refused: srcB}, true)
}

// VALIDATES: a removal the kernel refused or did not confirm stays owed, whatever asked
// for it, and the retry completes it. show and the doctor report it until then. The
// reverted counter counts a TTL or a clear once, when the rule is gone.
// PREVENTS: show answering that nothing is armed while a source stays limited.
func TestFailedRemovalIsRetried(t *testing.T) {
	both := srcA + " " + srcB
	ways := map[string]struct {
		withdraw func(*ruleHarness)
		gone     string
		stays    []string
		reverted int
	}{
		"clear":       {func(h *ruleHarness) { h.clear(srcA) }, srcA, []string{srcB}, 1},
		"TTL":         {func(h *ruleHarness) { h.running(h.r.ttl())[0].fn() }, srcA, []string{srcB}, 1},
		"kill switch": {func(h *ruleHarness) { h.r.killSwitch() }, both, nil, 0},
		"stop": {func(h *ruleHarness) {
			h.r.Stop()
			owed := h.r.release()
			require.Empty(h.t, h.running(retryInterval), "a released responder must not retry")
			h.publish()
			h.r.adopt(owed)
		}, both, nil, 0},
	}
	for _, failure := range []error{errDataplaneRefused, firewall.ErrKernelTimeout, firewall.ErrApplyUnconfirmed} {
		for name, way := range ways {
			t.Run(name+"/"+failure.Error(), func(t *testing.T) {
				h := useFirewall(t)
				h.r.onDetected(det(srcA))
				h.r.onDetected(det(srcB))
				h.kernel.fail(failure)
				way.withdraw(h)
				h.requireKernel(srcA, srcB)
				requireShown(t, shown{armed: both, withdrawing: way.gone}, true)
				assert.Zero(t, h.reverts.n, "nothing is reverted yet")

				h.retry()
				h.requireKernel(way.stays...)
				requireShown(t, shown{armed: strings.Join(way.stays, " ")}, false)
				assert.Equal(t, way.reverted, h.reverts.n)
				assert.Empty(t, h.running(retryInterval))
			})
		}
	}
}

// VALIDATES: the kill switch forces shadow although its removals failed, and an engaged
// one is not undone by the retry.
// PREVENTS: a wedged kernel keeping the responder armed after the kill switch.
func TestKillSwitchHoldsWhenTheRemovalFails(t *testing.T) {
	h := useFirewall(t)
	h.r.onDetected(det(srcA))
	h.kernel.fail(firewall.ErrKernelTimeout)
	h.r.killSwitch()
	assert.Equal(t, true, showData(t)["kill-switch"])

	h.r.onDetected(det(srcB))
	h.requireKernel(srcA)
	h.retry()
	h.requireKernel()
	assert.Equal(t, true, showData(t)["kill-switch"])
}

// VALIDATES: a source that is anomalous again while its removal waits is armed again,
// with a TTL of its own.
// PREVENTS: the retry of the old removal withdrawing the new rule.
func TestSourceDetectedWhileItsRemovalWaits(t *testing.T) {
	h := useFirewall(t)
	h.r.onDetected(det(srcA))
	h.kernel.fail(firewall.ErrKernelTimeout)
	h.clear(srcA)
	h.r.onDetected(det(srcA))
	h.requireKernel(srcA)
	requireShown(t, shown{armed: srcA}, false)
	assert.Empty(t, h.running(retryInterval))

	ttls := h.running(h.r.ttl())
	require.Len(t, ttls, 1)
	ttls[0].fn()
	h.requireKernel()
	assert.Equal(t, 1, h.reverts.n, "the source was reverted once")
}

// VALIDATES: after the kernel lost the rules of every owner, the accepted sources are
// applied again and count as armed only when the kernel confirmed them.
// PREVENTS: show reporting rules that a failed undo removed.
func TestLostRulesAreAppliedAgain(t *testing.T) {
	h := useFirewall(t)
	h.r.onDetected(det(srcA))
	h.kernel.fail(sdk.RunningConfigLost(errDataplaneRefused, "the undo failed", "ze show firewall ruleset"))
	h.r.onDetected(det(srcB))
	h.requireKernel(srcA)
	requireShown(t, shown{unconfirmed: srcA, refused: srcB}, true)

	h.retry()
	requireShown(t, shown{armed: srcA, refused: srcB}, true)
	h.retry() // The accepted rules first, then the refused source.
	requireShown(t, shown{armed: srcA + " " + srcB}, false)
}

// VALIDATES: through the engine, deleting `anomaly shape` while the kernel does not
// answer keeps the owed removal visible and hands it to the next configuration.
// PREVENTS: the deletion forgetting a rule that is still in the kernel.
func TestDeletedConfigurationKeepsTheOwedRemoval(t *testing.T) {
	armed := rpc.ConfigSection{Root: configRoot, Data: `{"anomaly":{"shape":{"mode":"armed"}}}`}
	h := startShapeEngine(t, []rpc.ConfigSection{armed})
	loadGlobalResponder().onDetected(det(srcA))
	requireShown(t, shown{armed: srcA}, false)
	applyAll = func() error { return firewall.ErrKernelTimeout }

	commit := func(section rpc.ConfigSection) {
		t.Helper()
		verified := h.verify([]rpc.ConfigSection{section})
		require.Equal(t, "ok", verified.Status, verified.Error)
		applied := h.apply()
		require.Equal(t, "ok", applied.Status, applied.Error)
		h.committed("tx")
	}
	commit(rpc.ConfigSection{Root: configRoot, Data: "{}"})
	assert.Equal(t, false, showData(t)["enabled"])
	requireShown(t, shown{armed: srcA, withdrawing: srcA}, true)

	commit(armed)
	assert.Equal(t, true, showData(t)["enabled"])
	requireShown(t, shown{armed: srcA, withdrawing: srcA}, true)
}
