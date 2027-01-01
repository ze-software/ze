// Design: docs/plugin-development/metrics.md -- an object that exists has all its series, always
// Related: monitor_metrics.go -- monitorSeries, the code under test
// Related: monitor_test.go -- the manual clock and the scrape helpers these tests use

package drift

import (
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/core/clock"
	"github.com/ze-software/ze/internal/core/metrics"
	"github.com/ze-software/ze/internal/core/report"
)

// stateWords are the states a dataplane can have, as an operator writes them in
// an alert. The test holds its own copy, so a renamed word fails it.
var stateWords = []string{"not-configured", "not-checked", "clean", "drifted", "unavailable", "unreadable"}

// resultWords are the results a check can have.
var resultWords = []string{"clean", "drifted", "unavailable", "unreadable"}

func stateSeries(dataplane, state string) string {
	return `ze_dataplane_state{about="drift",dataplane="` + dataplane + `",state="` + state + `"}`
}

func differencesSeries(dataplane string) string {
	return `ze_dataplane_differences{about="drift",dataplane="` + dataplane + `"}`
}

func checksSeries(dataplane, result string) string {
	return `ze_dataplane_checks_total{about="drift",dataplane="` + dataplane + `",result="` + result + `"}`
}

// requireState asserts that every state of dataplane has a series, that want is
// 1, and that each other one is 0.
func requireState(t *testing.T, reg *metrics.PrometheusRegistry, when, dataplane, want string) {
	t.Helper()
	lines := make([]string, 0, len(stateWords))
	for _, word := range stateWords {
		value := " 0"
		if word == want {
			value = " 1"
		}
		lines = append(lines, stateSeries(dataplane, word)+value)
	}
	requireSeries(t, reg, when, lines...)
}

// requireChecks asserts the count of each result, in the order of resultWords.
func requireChecks(t *testing.T, reg *metrics.PrometheusRegistry, when, dataplane string, counts ...string) {
	t.Helper()
	if len(counts) != len(resultWords) {
		t.Fatalf("requireChecks got %d counts, want %d", len(counts), len(resultWords))
	}
	for i, word := range resultWords {
		requireSeries(t, reg, when, checksSeries(dataplane, word)+" "+counts[i])
	}
}

// requireNoNumbers asserts that dataplane has neither of its two numbers.
func requireNoNumbers(t *testing.T, reg *metrics.PrometheusRegistry, when, dataplane string) {
	t.Helper()
	requireNoSeries(t, reg, when, differencesSeries(dataplane))
	for _, word := range resultWords {
		requireNoSeries(t, reg, when, checksSeries(dataplane, word))
	}
}

// awaitCondition waits for a change that the worker makes on a wake-up, which
// arms no timer a test could wait for.
func awaitCondition(t *testing.T, what string, met func() bool) {
	t.Helper()
	deadline := time.After(awaitLimit)
	for !met() {
		select {
		case <-deadline:
			t.Fatalf("waited %v for: %s", awaitLimit, what)
		default:
			runtime.Gosched()
		}
	}
}

func awaitState(t *testing.T, reg *metrics.PrometheusRegistry, dataplane, want string) {
	t.Helper()
	awaitCondition(t, dataplane+" is "+want, func() bool {
		return strings.Contains(scrape(t, reg), stateSeries(dataplane, want)+" 1\n")
	})
}

// VALIDATES: a dataplane has every series as soon as it is declared, one that is
// declared while the monitor runs included, and before any check ran.
// PREVENTS: an alert that finds no series for a full interval after a start. Red
// when the worker follows the declared names only in a sweep, or Register does
// not call DeclarationsChanged.
func TestDriftSeriesArePresentBeforeTheFirstSweep(t *testing.T) {
	registerAnswer(t, "ser-boot")
	_, _, _, reg := startMonitor(t)

	requireState(t, reg, "declared before the start", "ser-boot", "not-checked")
	requireSeries(t, reg, "declared before the start", differencesSeries("ser-boot")+" 0")
	requireChecks(t, reg, "declared before the start", "ser-boot", "0", "0", "0", "0")

	registerAnswer(t, "ser-late")
	awaitCondition(t, "the last series of ser-late", func() bool {
		return strings.Contains(scrape(t, reg), checksSeries("ser-late", "unreadable")+" 0\n")
	})
	requireState(t, reg, "declared while running", "ser-late", "not-checked")
	requireSeries(t, reg, "declared while running", differencesSeries("ser-late")+" 0")
	requireChecks(t, reg, "declared while running", "ser-late", "0", "0", "0", "0")
}

// VALIDATES: after each outcome exactly one state is 1, a check that could not
// read changes the state and keeps the number of differences, and each outcome
// is counted under its own result.
// PREVENTS: a series that goes with a failed read, and an unread dataplane shown
// as clean. Red when a failed read deletes or zeroes the differences, or when
// StatusError and StatusUnavailable give one state.
func TestDriftSeriesFollowEachOutcome(t *testing.T) {
	answer, _ := registerAnswer(t, "ser-outcome")
	_, clk, timer, reg := startMonitor(t)

	for _, step := range []struct {
		report      Report
		state       string
		differences string
		checks      []string
	}{
		{Report{Status: StatusClean}, "clean", "0", []string{"1", "0", "0", "0"}},
		{Report{Status: StatusDrifted, Drifted: 3}, "drifted", "3", []string{"1", "1", "0", "0"}},
		{Report{Status: StatusUnavailable}, "unavailable", "3", []string{"1", "1", "1", "0"}},
		{Report{Status: StatusError}, "unreadable", "3", []string{"1", "1", "1", "1"}},
		{Report{Status: "sideways"}, "unreadable", "3", []string{"1", "1", "1", "2"}},
		{Report{Status: StatusDrifted}, "drifted", "1", []string{"1", "2", "1", "2"}},
		{Report{Status: StatusClean}, "clean", "0", []string{"2", "2", "1", "2"}},
	} {
		when := "after a check that answered " + string(step.report.Status)
		answer.Store(&step.report)
		timer = clk.sweep(t, timer)
		requireState(t, reg, when, "ser-outcome", step.state)
		requireSeries(t, reg, when, differencesSeries("ser-outcome")+" "+step.differences)
		requireChecks(t, reg, when, "ser-outcome", step.checks...)
	}
}

// VALIDATES: interval 0 says not-configured and takes the numbers away, and a
// later interval brings them back at 0 with the state "no check ran yet".
// PREVENTS: the result of an old check shown while nothing checks. Red when the
// worker does not tell the series that the checks are off or on again.
func TestDriftSeriesFollowTheInterval(t *testing.T) {
	answer, _ := registerAnswer(t, "ser-interval")
	m, clk, timer, reg := startMonitor(t)
	answer.Store(&Report{Status: StatusDrifted, Drifted: 2})
	clk.sweep(t, timer)
	requireState(t, reg, "drifted", "ser-interval", "drifted")

	m.setInterval(0)
	awaitState(t, reg, "ser-interval", "not-configured")
	awaitCondition(t, "the state before interval 0 is 0", func() bool {
		return strings.Contains(scrape(t, reg), stateSeries("ser-interval", "drifted")+" 0\n")
	})
	requireState(t, reg, "checks off", "ser-interval", "not-configured")
	requireNoNumbers(t, reg, "checks off", "ser-interval")

	m.setInterval(120 * time.Second)
	clk.await(t, 120*time.Second)
	requireState(t, reg, "checks on again", "ser-interval", "not-checked")
	requireSeries(t, reg, "checks on again", differencesSeries("ser-interval")+" 0")
	requireChecks(t, reg, "checks on again", "ser-interval", "0", "0", "0", "0")
}

// VALIDATES: a dataplane whose plugin restarts within absenceGrace keeps every
// series, says unreadable when a sweep ran without it, and goes on counting. One
// that stays away loses every series.
// PREVENTS: a gap in each graph at a plugin restart, a stopped plugin that looks
// clean, and series of a removed plugin that stay for ever. Red when follow
// deletes at once or never, or publish leaves the state of a dataplane that did
// not answer.
func TestDriftSeriesSurviveAPluginRestart(t *testing.T) {
	answer, unregister := registerAnswer(t, "ser-restart")
	_, clk, timer, reg := startMonitor(t)
	answer.Store(&Report{Status: StatusDrifted, Drifted: 2})
	timer = clk.sweep(t, timer)

	unregister()
	timer = clk.sweep(t, timer)
	requireState(t, reg, "restarting", "ser-restart", "unreadable")
	requireSeries(t, reg, "restarting", differencesSeries("ser-restart")+" 2")
	requireChecks(t, reg, "restarting", "ser-restart", "0", "1", "0", "0")

	_, unregisterAgain := registerAnswer(t, "ser-restart")
	timer = clk.sweep(t, timer)
	requireState(t, reg, "back", "ser-restart", "clean")
	requireChecks(t, reg, "back", "ser-restart", "1", "1", "0", "0")

	unregisterAgain()
	timer = clk.sweep(t, timer)
	requireState(t, reg, "gone for one sweep", "ser-restart", "unreadable")
	// The worker saw the removal before or after the clock moved, so the grace
	// ends at the second or at the third sweep.
	timer = clk.sweep(t, timer)
	clk.sweep(t, timer)
	requireNoSeries(t, reg, "gone for longer than the grace", `"ser-restart"`)
}

// recheckClock is a manualClock that also hands the worker's AfterFunc calls to
// the test.
type recheckClock struct {
	*manualClock
	recheckMu sync.Mutex
	armedFor  []time.Duration
	wake      func()
}

type idleTimer struct{}

func (idleTimer) Stop() bool               { return true }
func (idleTimer) Reset(time.Duration) bool { panic("BUG: the monitor arms a new timer") }
func (idleTimer) C() <-chan time.Time      { return nil }

func (c *recheckClock) AfterFunc(d time.Duration, f func()) clock.Timer {
	c.recheckMu.Lock()
	defer c.recheckMu.Unlock()
	c.armedFor = append(c.armedFor, d)
	c.wake = f
	return idleTimer{}
}

func (c *recheckClock) armedCount() int {
	c.recheckMu.Lock()
	defer c.recheckMu.Unlock()
	return len(c.armedFor)
}

// recheck moves the clock by the delay the worker armed last, wakes the worker,
// and waits until it armed the next one.
func (c *recheckClock) recheck(t *testing.T) {
	t.Helper()
	awaitCondition(t, "the worker arms a recheck", func() bool { return c.armedCount() > 0 })
	c.recheckMu.Lock()
	before, delay, wake := len(c.armedFor), c.armedFor[len(c.armedFor)-1], c.wake
	c.recheckMu.Unlock()
	if delay != absenceGrace {
		t.Fatalf("the worker looks again after %v, want %v", delay, absenceGrace)
	}
	c.mu.Lock()
	c.now = c.now.Add(delay)
	c.mu.Unlock()
	wake()
	awaitCondition(t, "the worker looks again", func() bool { return c.armedCount() > before })
}

// VALIDATES: with the checks off, a dataplane has its state alone from its
// declaration on, and loses it when it is gone for longer than the grace,
// although no sweep runs.
// PREVENTS: the state of a removed plugin that stays until the daemon restarts.
// Red when run arms no recheck for interval 0.
func TestDriftSeriesWithoutSweeps(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)
	clk := &recheckClock{manualClock: newManualClock()}
	m := newMonitor(clk)
	reg := metrics.NewPrometheusRegistry()
	m.setMetricsRegistry(reg)
	m.setInterval(0)
	m.start()
	t.Cleanup(m.stop)

	_, unregister := registerAnswer(t, "ser-off")
	awaitCondition(t, "the last state of ser-off", func() bool {
		return strings.Contains(scrape(t, reg), stateSeries("ser-off", "unreadable")+" 0\n")
	})
	requireState(t, reg, "declared with the checks off", "ser-off", "not-configured")
	requireNoNumbers(t, reg, "declared with the checks off", "ser-off")

	unregister()
	// A pass of the worker that began before the clock moved can arm the timer
	// that recheck waits for, so one more pass than the grace needs is made.
	for range 3 {
		clk.recheck(t)
	}
	requireNoSeries(t, reg, "gone for longer than the grace", `"ser-off"`)
}

// VALIDATES: a registry that comes after a check, and one that replaces another,
// holds the whole set when setMetricsRegistry returns, with the result of the
// last check. The same registry given twice keeps its counts.
// PREVENTS: telemetry that a reload adds and that shows nothing until the next
// sweep. Red when setRegistry only creates the vectors.
func TestDriftSeriesComeWithALateRegistry(t *testing.T) {
	answer, _ := registerAnswer(t, "ser-registry")
	m, clk, timer, first := startMonitor(t)
	answer.Store(&Report{Status: StatusDrifted, Drifted: 4})
	m.setMetricsRegistry(nil)
	timer = clk.sweep(t, timer)
	requireState(t, first, "while no registry is set", "ser-registry", "not-checked")

	late := metrics.NewPrometheusRegistry()
	m.setMetricsRegistry(late)
	requireState(t, late, "a late registry", "ser-registry", "drifted")
	requireSeries(t, late, "a late registry", differencesSeries("ser-registry")+" 4")
	requireChecks(t, late, "a late registry", "ser-registry", "0", "0", "0", "0")

	clk.sweep(t, timer)
	m.setMetricsRegistry(late)
	requireChecks(t, late, "the same registry again", "ser-registry", "0", "1", "0", "0")

	replaced := metrics.NewPrometheusRegistry()
	m.setMetricsRegistry(replaced)
	requireState(t, replaced, "a replaced registry", "ser-registry", "drifted")
	requireSeries(t, replaced, "a replaced registry", differencesSeries("ser-registry")+" 4")
	requireChecks(t, replaced, "a replaced registry", "ser-registry", "0", "0", "0", "0")
}
