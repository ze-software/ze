// Design: docs/architecture/diagnostics/production-diagnostics.md -- background dataplane drift monitor
// Related: drift.go -- CheckAll and Subsystems, which each sweep reads
// Related: monitor_metrics.go -- the metric series a sweep publishes
// Related: register.go -- CodeDoctorDataplaneDrift, the code of the warnings raised here

package drift

import (
	"context"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ze-software/ze/internal/core/clock"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	// sweepTimeout bounds one background sweep over every subsystem. A
	// subsystem the sweep did not reach in time answers StatusError.
	sweepTimeout = 30 * time.Second

	// absenceGrace is how long a warned subsystem must stay undeclared before
	// its warning is cleared. A plugin that restarts is undeclared too, and the
	// plugin manager gives up on a failing plugin after 20 respawns, at most 5
	// a minute. Ten minutes is longer than that cycle, so a subsystem absent
	// for this long was removed or has stopped for good.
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
// one sweep at a time. Start creates the worker, SetInterval wakes it through
// wake, and Stop cancels it and waits for its end.
type monitorState struct {
	clk     clock.Clock
	wake    chan struct{} // capacity 1: several interval changes need one wake-up
	metrics atomic.Pointer[monitorMetrics]

	// lifecycleMu serializes start and stop, which wait for the worker. The
	// worker takes only mu, so that wait cannot deadlock.
	lifecycleMu sync.Mutex

	mu       sync.Mutex
	interval time.Duration // intervalUnset until the first setInterval
	cancel   context.CancelFunc
	done     chan struct{}

	// The worker alone uses these two maps. They survive stop, so a later
	// start can still clear what the earlier worker raised.
	warned    map[string]warnedSubsystem
	published map[string]struct{}
}

var monitor = newMonitor(clock.RealClock{})

func newMonitor(clk clock.Clock) *monitorState {
	return &monitorState{
		clk:       clk,
		wake:      make(chan struct{}, 1),
		interval:  intervalUnset,
		warned:    make(map[string]warnedSubsystem),
		published: make(map[string]struct{}),
	}
}

// Start launches the background drift monitor. It sweeps nothing until
// SetInterval gave it an interval above zero. The first sweep runs one full
// interval after Start, because the dataplane of a daemon that is still
// starting does not match yet. Repeated calls while running do nothing.
// Callers MUST pair Start with Stop. Safe for concurrent use.
func Start() { monitor.start() }

// Stop cancels the monitor, a running sweep included, and waits until its
// goroutine ends. A canceled sweep publishes nothing. Active warnings stay.
// Repeated calls while stopped do nothing. Callers MUST call Stop after Start,
// before the plugin server stops. Safe for concurrent use.
func Stop() { monitor.stop() }

// SetInterval sets the time between the end of one background sweep and the
// start of the next. Zero turns background sweeps off and withdraws the
// warnings and findings series of the monitor, because nothing would correct
// them any more. A new interval starts a full wait. The interval already set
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
	go m.run(ctx, m.done)
}

func (m *monitorState) stop() {
	m.lifecycleMu.Lock()
	defer m.lifecycleMu.Unlock()

	m.mu.Lock()
	cancel, done := m.cancel, m.done
	m.cancel, m.done = nil, nil
	m.mu.Unlock()
	if cancel == nil {
		return
	}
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
	m.mu.Unlock()
	if unchanged {
		return
	}
	select {
	case m.wake <- struct{}{}:
	default: // A wake-up is already waiting, and the worker reads the newest interval.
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
	armed := notArmed
	for {
		// An interval nobody set is zero, which waits for SetInterval.
		interval, _ := m.currentInterval()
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

		select {
		case <-ctx.Done():
			if timer != nil {
				timer.Stop()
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
// Stop canceled publishes nothing: its reports describe the cancellation.
func (m *monitorState) sweep(ctx context.Context) {
	// Only a declared name becomes a metric label or a warning subject. A
	// plugin writes the name in its answer itself, so any other name could grow
	// both without a limit.
	declared := Subsystems()

	sweepCtx, cancel := context.WithTimeout(ctx, sweepTimeout)
	defer cancel()
	reports := CheckAll(sweepCtx)
	if ctx.Err() != nil {
		return
	}

	meters := m.metrics.Load()
	measured := make(map[string]struct{}, len(reports))
	for i := range reports {
		r := &reports[i]
		if !slices.Contains(declared, r.Subsystem) {
			continue
		}
		status := knownStatus(r.Status)
		meters.countCheck(r.Subsystem, status)
		switch status {
		case StatusClean:
			meters.setFindings(r.Subsystem, 0)
			measured[r.Subsystem] = struct{}{}
			m.clearWarning(r.Subsystem)
		case StatusDrifted:
			count := findingCount(r)
			meters.setFindings(r.Subsystem, count)
			measured[r.Subsystem] = struct{}{}
			m.raiseWarning(r.Subsystem, count)
		case StatusUnavailable, StatusError:
			// Nobody measured the dataplane: the series goes below, and a
			// warning stays, because nothing shows that the drift ended.
		}
	}

	for name := range m.published {
		if _, ok := measured[name]; !ok {
			meters.deleteFindings(name)
		}
	}
	m.published = measured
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

// withdraw removes every findings series and warning of the monitor. It runs
// when sweeps are off, because nothing would correct them any more.
func (m *monitorState) withdraw() {
	meters := m.metrics.Load()
	for name := range m.published {
		meters.deleteFindings(name)
	}
	clear(m.published)
	for name := range m.warned {
		m.clearWarning(name)
	}
}
