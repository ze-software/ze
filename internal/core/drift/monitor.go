// Design: docs/architecture/diagnostics/production-diagnostics.md -- background dataplane drift monitor
// Related: drift.go -- CheckAll and Subsystems, which the worker reads, and DeclarationsChanged, which wakes it
// Related: monitor_metrics.go -- the metric series the worker publishes
// Related: register.go -- CodeDoctorDataplaneDrift, the code of the warnings raised here

package drift

import (
	"context"
	"slices"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/core/clock"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	// absenceGrace is how long a subsystem must stay undeclared before its
	// warning goes. A plugin that restarts is undeclared too, and the plugin manager
	// gives up on a failing plugin after 20 respawns, at most 5 a minute. Ten
	// minutes is longer than that cycle, so a subsystem absent for this long was
	// removed or has stopped for good. The metrics of a dataplane wait as long
	// only when no configured plugin declared it, because nothing then says
	// whether its checker comes back (monitorSeries.follow).
	absenceGrace = 10 * time.Minute

	// notArmed marks a worker pass that must read the interval again. No
	// interval has this value: SetInterval stores zero or more.
	notArmed = time.Duration(-1)

	// intervalUnset is the stored interval until the first SetInterval, so a
	// missing call is not mistaken for an operator who wrote zero.
	intervalUnset = time.Duration(-1)

	reportSource = "drift"
)

var driftLog = slogutil.LazyLoggerWithDesc("drift", "Background dataplane drift monitor")

// warnedSubsystem is one subsystem with an active drift warning.
type warnedSubsystem struct {
	message string
	// absentSince is the first sweep that found the subsystem undeclared. Zero
	// while it is declared.
	absentSince time.Time
}

// monitorState is the background drift monitor: one worker goroutine that runs
// one sweep at a time. Start creates the worker, SetInterval and
// DeclarationsChanged wake it through wake, and Stop cancels it and waits for its
// end.
type monitorState struct {
	clk    clock.Clock
	wake   chan struct{} // capacity 1: several changes need one wake-up
	series monitorSeries

	// lifecycleMu serializes start and stop, which wait for the worker. The
	// worker takes only mu, so that wait cannot deadlock.
	lifecycleMu sync.Mutex

	mu          sync.Mutex
	interval    time.Duration // intervalUnset until the first setInterval
	cancel      context.CancelFunc
	sweepCancel context.CancelFunc
	done        chan struct{}
	unwatch     func() // ends the wake-ups of DeclarationsChanged

	// The worker alone uses this map. It survives stop, so a later start can
	// still clear what the earlier worker raised.
	warned map[string]warnedSubsystem
}

var monitor = newMonitor(clock.RealClock{})

func newMonitor(clk clock.Clock) *monitorState {
	return &monitorState{
		clk:      clk,
		wake:     make(chan struct{}, 1),
		series:   monitorSeries{dataplanes: make(map[string]*publishedDataplane)},
		interval: intervalUnset,
		warned:   make(map[string]warnedSubsystem),
	}
}

// Start launches the background drift monitor. It sweeps nothing until
// SetInterval gave it an interval above zero. The first sweep runs one full
// interval after Start, because the dataplane of a daemon that is still
// starting does not match yet. The metrics of each declared subsystem are there
// before that sweep. Repeated calls while running do nothing.
// Callers MUST pair Start with Stop. Safe for concurrent use.
func Start() { monitor.start() }

// Stop cancels the monitor, a running sweep included, and waits until its
// goroutine ends. A canceled sweep publishes nothing. Active warnings and the
// metrics stay. Repeated calls while stopped do nothing. Callers MUST call Stop
// after Start, before the plugin server stops. Safe for concurrent use.
func Stop() { monitor.stop() }

// SetInterval sets the time between the end of one background sweep and the
// start of the next. Zero turns background sweeps off, cancels any sweep in
// flight, and withdraws the warnings and the numbers of the monitor, because
// nothing would correct them any more: the state of each dataplane is then
// not-configured. A new interval starts a full wait. The interval already set
// changes nothing, so the running wait continues. It works before Start and
// while stopped. A negative interval is a defect of the caller. Safe for
// concurrent use.
func SetInterval(interval time.Duration) { monitor.setInterval(interval) }

// Interval answers the interval last set, and false when none was set. Zero
// with true means that background sweeps are off. Safe for concurrent use.
func Interval() (time.Duration, bool) { return monitor.currentInterval() }

func (m *monitorState) start() {
	m.lifecycleMu.Lock()
	defer m.lifecycleMu.Unlock()

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.cancel != nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	m.cancel = cancel
	m.done = make(chan struct{})
	m.unwatch = watchDeclarations(m.wakeUp)
	go m.run(ctx, m.done)
}

func (m *monitorState) stop() {
	m.lifecycleMu.Lock()
	defer m.lifecycleMu.Unlock()

	m.mu.Lock()
	cancel, done, unwatch := m.cancel, m.done, m.unwatch
	m.cancel, m.done, m.unwatch = nil, nil, nil
	m.mu.Unlock()
	if cancel == nil {
		return
	}
	unwatch()
	cancel()
	<-done
}

func (m *monitorState) setInterval(interval time.Duration) {
	if interval < 0 {
		panic("BUG: drift.SetInterval called with a negative interval")
	}
	m.mu.Lock()
	unchanged := m.interval == interval
	m.interval = interval
	var cancelSweep context.CancelFunc
	if interval == 0 {
		cancelSweep = m.sweepCancel
	}
	m.mu.Unlock()
	if cancelSweep != nil {
		cancelSweep()
	}
	if unchanged {
		return
	}
	m.wakeUp()
}

// wakeUp makes the worker read the interval and the declared names again. It
// never waits.
func (m *monitorState) wakeUp() {
	select {
	case m.wake <- struct{}{}:
	default: // A wake-up is already waiting, and the worker reads the newest values.
	}
}

func (m *monitorState) currentInterval() (time.Duration, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.interval == intervalUnset {
		return 0, false
	}
	return m.interval, true
}

// run is the worker. The loop has no end of its own: it returns when ctx is
// canceled.
func (m *monitorState) run(ctx context.Context, done chan struct{}) {
	defer close(done)

	var timer clock.Timer
	var due <-chan time.Time // nil while sweeps are off, so its case never fires
	var recheck clock.Timer  // nil while sweeps come often enough to see a removal
	armed := notArmed
	for {
		// An interval nobody set is zero, which waits for SetInterval.
		interval, _ := m.currentInterval()
		m.series.follow(readDataplaneNames(), interval > 0, m.clk.Now())
		if interval != armed {
			if timer != nil {
				timer.Stop()
			}
			timer, due = nil, nil
			if interval == 0 {
				m.withdraw()
			} else {
				timer = m.clk.NewTimer(interval)
				due = timer.C()
			}
			armed = interval
		}

		// The metrics that wait for absenceGrace go also when no sweep comes by
		// then, so the worker looks again by itself.
		if recheck != nil {
			recheck.Stop()
			recheck = nil
		}
		if interval == 0 || interval > absenceGrace {
			recheck = m.clk.AfterFunc(absenceGrace, m.wakeUp)
		}

		select {
		case <-ctx.Done():
			if timer != nil {
				timer.Stop()
			}
			if recheck != nil {
				recheck.Stop()
			}
			return
		case <-m.wake:
		case <-due:
			m.sweep(ctx)
			armed = notArmed
		}
	}
}

// sweep checks every subsystem once and publishes the outcome. A sweep that
// Stop or SetInterval(0) canceled publishes nothing: its reports describe the
// cancellation.
func (m *monitorState) sweep(ctx context.Context) {
	m.mu.Lock()
	if m.interval == 0 {
		m.mu.Unlock()
		return
	}
	sweepCtx, sweepCancel := context.WithCancel(ctx)
	m.sweepCancel = sweepCancel
	m.mu.Unlock()
	defer func() {
		m.mu.Lock()
		m.sweepCancel = nil
		m.mu.Unlock()
		sweepCancel()
	}()

	before := readDataplaneNames()
	reports := CheckAll(sweepCtx)
	if sweepCtx.Err() != nil {
		return
	}

	// Read the declared and configured sets after CheckAll finishes so a
	// subsystem that started during the sweep is accepted and one that left
	// during it is removed without flashing unreadable.
	names := readDataplaneNames()
	declared := names.answering

	// Only a declared name becomes a metric label or a warning subject, so an
	// answer under any other name cannot grow both without a limit.
	outcomes := make(map[string]checkOutcome, len(reports))
	for i := range reports {
		r := &reports[i]
		if !slices.Contains(declared, r.Subsystem) {
			continue
		}
		switch knownStatus(r.Status) {
		case StatusClean:
			outcomes[r.Subsystem] = checkOutcome{state: stateClean}
		case StatusDrifted:
			outcomes[r.Subsystem] = checkOutcome{state: stateDrifted, differences: findingCount(r)}
		case StatusUnavailable:
			// Nobody measured the dataplane. A warning stays, here and below,
			// because nothing shows that the drift ended.
			outcomes[r.Subsystem] = checkOutcome{state: stateUnavailable}
		case StatusError:
			outcomes[r.Subsystem] = checkOutcome{state: stateUnreadable}
		}
	}
	if sweepCtx.Err() != nil {
		return
	}

	for subsystem, outcome := range outcomes {
		// Only clean clears a warning and drifted raises one; unreadable and
		// unavailable keep any active warning until a read succeeds.
		//exhaustive:ignore
		switch outcome.state {
		case stateClean:
			m.clearWarning(subsystem)
		case stateDrifted:
			m.raiseWarning(subsystem, outcome.differences)
		}
	}

	// A name declared since the worker last looked has no series yet.
	m.series.follow(names, true, m.clk.Now())
	m.series.publish(outcomes, before)
	m.expireAbsent(declared)
}

// knownStatus answers s when it is one of the four statuses, and StatusError
// otherwise. A plugin writes the status, and it becomes a metric label.
func knownStatus(s Status) Status {
	switch s {
	case StatusClean, StatusDrifted, StatusUnavailable, StatusError:
		return s
	default: // The set is open: plugins send the string over RPC.
		return StatusError
	}
}

// findingCount answers how many divergences a drifted report stands for. A
// drifted report has one or more by definition, so a report that counts none
// still answers one: zero would read as clean.
func findingCount(r *Report) int {
	return max(r.Drifted, len(r.Findings), 1)
}

// driftMessage names the subsystem and its number of divergences.
func driftMessage(subsystem string, count int) string {
	var tb textbuf.Buffer
	return tb.Str("subsystem ").Str(subsystem).Str(" has dataplane drift: ").
		Int(int64(count)).Str(" finding(s)").String()
}

// raiseWarning raises the warning of subsystem when it enters drift or its
// message changed. An unchanged warning is left alone.
func (m *monitorState) raiseWarning(subsystem string, count int) {
	var tb textbuf.Buffer
	message := report.FitMessage(tb.Str(driftMessage(subsystem, count)).
		Str(". The dataplane does not hold what Ze programmed, so traffic may not follow the configuration").String())

	current, active := m.warned[subsystem]
	m.warned[subsystem] = warnedSubsystem{message: message}
	if active && current.message == message {
		return
	}
	report.RaiseWarningFix(reportSource, CodeDoctorDataplaneDrift, subsystem, message, dataplaneDriftFix)
	if !active {
		driftLog().Warn(message, "code", CodeDoctorDataplaneDrift, "subsystem", subsystem, "fix", dataplaneDriftFix)
	}
}

func (m *monitorState) clearWarning(subsystem string) {
	if _, active := m.warned[subsystem]; !active {
		return
	}
	delete(m.warned, subsystem)
	report.ClearWarning(reportSource, CodeDoctorDataplaneDrift, subsystem)
	driftLog().Info("dataplane drift warning cleared", "subsystem", subsystem)
}

// expireAbsent clears the warning of each subsystem that completed sweeps found
// undeclared for absenceGrace. One sweep cannot tell a removed plugin from one
// that is restarting.
func (m *monitorState) expireAbsent(declared []string) {
	now := m.clk.Now()
	for name, state := range m.warned {
		if slices.Contains(declared, name) {
			state.absentSince = time.Time{}
			m.warned[name] = state
			continue
		}
		if state.absentSince.IsZero() {
			state.absentSince = now
			m.warned[name] = state
			continue
		}
		if now.Sub(state.absentSince) >= absenceGrace {
			m.clearWarning(name)
		}
	}
}

// withdraw removes every warning of the monitor. It runs when sweeps are off,
// because nothing would correct them any more.
func (m *monitorState) withdraw() {
	for name := range m.warned {
		m.clearWarning(name)
	}
}
