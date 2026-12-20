// Design: docs/architecture/container/runtime.md -- supervisor periodic health-check loop and live reload
// Related: health_config.go -- healthConfig validation and healthCheckEqual
// Related: health_probe.go -- healthProbeLauncher and formatHealthProbeOutput
// Related: supervise.go -- lifecycle hooks (install, run, watch, stopTogether, drain, killRunning, close)
// Related: doctor.go -- container-unhealthy spanning check and codeUnhealthy
// Related: metrics.go -- ze_container_instance_healthy and ze_container_instance_health_checks_total

package container

import (
	"context"
	"errors"
	"slices"
	"sync/atomic"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
)

// Operator-visible health status strings reported on show container list,
// extensive detail, and health transitions. These are distinct from Table T-1's
// six container state values.
const (
	healthStatusStarting  = "starting"
	healthStatusHealthy   = "healthy"
	healthStatusUnhealthy = "unhealthy"
)

// healthRuntime holds the in-memory periodic health-check state for one
// configured container. Guarded by supervisor.mu. Never persisted in
// containerStateRecord (state.go).
type healthRuntime struct {
	status              string
	gen                 uint64
	startedAt           time.Time
	consecutiveFailures int
	lastCheck           time.Time
	lastExitStatus      *int
	lastOutput          string
	lastError           string
	timer               timerHandle
	probeCancel         context.CancelFunc
	probeInFlight       bool
	probeGen            uint64
	probePending        bool
	probeDone           chan struct{}
	issueRaised         bool
}

// healthOutcome classifies the result of one completed probe execution.
type healthOutcome struct {
	result     string
	exitStatus *int
	lastOutput string
	lastError  string
	canceled   bool
}

// healthLocked returns the healthRuntime entry for name, allocating one if
// absent. Caller MUST hold s.mu.
func (s *supervisor) healthLocked(name string) *healthRuntime {
	h, ok := s.health[name]
	if !ok {
		h = &healthRuntime{}
		s.health[name] = h
	}
	return h
}

// clearHealthIssueLocked resets issueRaised and queues a report-bus clear for
// codeUnhealthy if it was raised. Caller MUST hold s.mu.
func (s *supervisor) clearHealthIssueLocked(name string, h *healthRuntime) (pendingIssue, bool) {
	if h == nil {
		return pendingIssue{}, false
	}
	h.issueRaised = false
	return s.queueIssueClearLocked(codeUnhealthy, name)
}

// startHealthLoopLocked resets health state to starting for name, cancels any
// prior timer or in-flight probe by advancing gen, and schedules the first
// probe after hc.interval(). Caller MUST hold s.mu.
func (s *supervisor) startHealthLoopLocked(name string, startedAt time.Time, hc *healthConfig) {
	if hc == nil {
		return
	}
	h := s.healthLocked(name)
	if h.timer != nil {
		h.timer.Stop()
		h.timer = nil
	}
	if h.probeCancel != nil {
		h.probeCancel()
		h.probeCancel = nil
	}
	h.gen++
	h.probePending = false
	h.status = healthStatusStarting
	h.startedAt = startedAt
	h.consecutiveFailures = 0
	h.lastCheck = time.Time{}
	h.lastExitStatus = nil
	h.lastOutput = ""
	h.lastError = ""
	s.scheduleHealthProbeLocked(name, h, h.gen, hc.interval())
}

// stopHealthLoopLocked cancels any pending probe timer and active probe context,
// advances gen so late completions are ignored, clears live status, and queues
// a clear of codeUnhealthy if raised. Caller MUST hold s.mu.
func (s *supervisor) stopHealthLoopLocked(name string) (pendingIssue, bool, chan struct{}) {
	h, ok := s.health[name]
	if !ok {
		return pendingIssue{}, false, nil
	}
	if h.timer != nil {
		h.timer.Stop()
		h.timer = nil
	}
	h.gen++
	h.probePending = false
	if h.probeCancel != nil {
		h.probeCancel()
		h.probeCancel = nil
	}
	h.status = ""
	h.consecutiveFailures = 0
	var done chan struct{}
	if h.probeInFlight {
		done = h.probeDone
	}
	clear, cleared := s.clearHealthIssueLocked(name, h)
	return clear, cleared, done
}

// scheduleHealthProbeLocked installs the next interval timer for name at gen.
// Caller MUST hold s.mu.
func (s *supervisor) scheduleHealthProbeLocked(name string, h *healthRuntime, gen uint64, delay time.Duration) {
	if h.timer != nil {
		h.timer.Stop()
	}
	h.timer = s.afterFunc(delay, func() {
		s.fireHealthProbe(name, gen)
	})
}

// fireHealthProbe launches one probe for name if gen is still current, the
// container is still running, and no probe is already in flight.
func (s *supervisor) fireHealthProbe(name string, gen uint64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return
	}
	if s.stopping {
		return
	}
	h, ok := s.health[name]
	if !ok {
		return
	}
	if h.gen != gen {
		return
	}
	h.timer = nil
	running, isRunning := s.running[name]
	if !isRunning {
		return
	}
	if s.states[name] != StateRunning {
		return
	}
	cfg, configured := s.desired[name]
	if !configured {
		return
	}
	if cfg.healthCheck == nil {
		return
	}
	if h.probeInFlight {
		if h.probeGen != gen {
			h.probePending = true
		}
		return
	}
	s.launchHealthProbeLocked(name, h, gen, running, &cfg)
}

// launchHealthProbeLocked allocates probe cancellation and timeout state and
// spawns the single-flight execHealthProbe goroutine for this container.
// Caller MUST hold s.mu.
func (s *supervisor) launchHealthProbeLocked(name string, h *healthRuntime, gen uint64, running *runningContainer, cfg *instanceConfig) {
	hc := cfg.healthCheck
	var handle any
	if info, ok := running.created.(shellContainerInfo); ok {
		handle = info.shellHandle()
	}
	spec := healthProbeSpec{
		container:       name,
		initPid:         running.created.initProcessID(),
		containerHandle: handle,
		argv:            slices.Clone(hc.Argv),
		env:             slices.Clone(running.shellEnv),
		cwd:             running.shellCwd,
		uid:             running.shellUID,
		gid:             running.shellGID,
	}
	cfgCopy := *cfg
	hcCopy := *hc
	cfgCopy.healthCheck = &hcCopy

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	var timedOut atomic.Bool
	timeoutTimer := s.afterFunc(hcCopy.timeout(), func() {
		timedOut.Store(true)
		cancel()
	})

	h.probeInFlight = true
	h.probeGen = gen
	h.probePending = false
	h.probeCancel = cancel
	h.probeDone = done

	// One single-flight worker goroutine per running container with health-check
	// configured. Owned by supervisor; canceled through probeCancel on reload,
	// stop, exit, drain, or close; awaited through probeDone in drain.
	go s.execHealthProbe(name, gen, spec, &cfgCopy, ctx, cancel, timeoutTimer, &timedOut, done)
}

// execHealthProbe executes one probe outside s.mu, classifies the outcome,
// commits state transitions if gen still matches, updates metrics and report-bus
// issues, and schedules the next probe.
func (s *supervisor) execHealthProbe(
	name string,
	gen uint64,
	spec healthProbeSpec,
	cfg *instanceConfig,
	ctx context.Context,
	cancel context.CancelFunc,
	timeoutTimer timerHandle,
	timedOut *atomic.Bool,
	done chan struct{},
) {
	defer cancel()

	var res healthProbeResult
	if capName := traceCapableGrant(cfg); capName != "" {
		res = healthProbeResult{err: refuseHealthCheckTraceCapable(name, capName)}
	} else if s.healthProbes == nil {
		res = healthProbeResult{err: errors.New("container " + name + ": health probe launcher is not configured")}
	} else {
		res = s.healthProbes.runHealthProbe(ctx, spec)
	}
	if timeoutTimer != nil {
		timeoutTimer.Stop()
	}

	outcome := classifyHealthProbeResult(res, timedOut.Load(), cfg.healthCheck.timeout())

	var (
		issueChanges []pendingIssue
		recordMetric bool
		metricResult string
		healthyGauge bool
	)

	s.mu.Lock()
	h, ok := s.health[name]
	shouldRunPending := false
	if ok && h.probeDone == done {
		h.probeInFlight = false
		h.probeCancel = nil
		shouldRunPending = h.probePending
		h.probePending = false
	}

	running, isRunning := s.running[name]
	currentCfg, configured := s.desired[name]
	active := ok && h.gen == gen && !s.closed && !s.stopping && isRunning && s.states[name] == StateRunning && configured && currentCfg.healthCheck != nil

	if !active {
		if ok && h.probeDone == done {
			h.probeDone = nil
		}
		if shouldRunPending && ok && !s.closed && !s.stopping && isRunning && s.states[name] == StateRunning && configured && currentCfg.healthCheck != nil && h.status != "" && !h.probeInFlight {
			s.launchHealthProbeLocked(name, h, h.gen, running, &currentCfg)
		}
		s.mu.Unlock()
		close(done)
		return
	}

	if outcome.canceled {
		if ok && h.probeDone == done {
			h.probeDone = nil
		}
		s.mu.Unlock()
		close(done)
		return
	}

	now := s.now()
	issueChanges, healthyGauge = s.applyHealthOutcomeLocked(name, h, currentCfg.healthCheck, outcome, now)
	recordMetric = true
	metricResult = outcome.result

	if !s.closed && !s.stopping && h.gen == gen && s.states[name] == StateRunning && currentCfg.healthCheck != nil {
		s.scheduleHealthProbeLocked(name, h, gen, currentCfg.healthCheck.interval())
	}
	s.mu.Unlock()

	if recordMetric {
		incInstanceHealthCheck(name, metricResult)
		setInstanceHealthy(name, healthyGauge)
	}
	s.dispatchIssueChanges(issueChanges)
	s.mu.Lock()
	if cur, exists := s.health[name]; exists && cur.probeDone == done {
		cur.probeDone = nil
	}
	s.mu.Unlock()
	close(done)
}

// classifyHealthProbeResult maps a raw probe result and timeout flag into a
// typed healthOutcome with sanitized, bounded output and error snippets.
func classifyHealthProbeResult(res healthProbeResult, timedOut bool, timeout time.Duration) healthOutcome {
	out := healthOutcome{
		lastOutput: formatHealthProbeOutput(res.stdout, res.stderr),
	}
	if timedOut {
		return timeoutHealthOutcome(out, timeout)
	}
	if res.timedOut {
		return timeoutHealthOutcome(out, timeout)
	}
	if res.canceled {
		out.canceled = true
		return out
	}
	if res.err != nil {
		out.result = healthResultError
		out.lastError = sanitizeProbeError(res.err.Error())
		return out
	}
	if res.signaled {
		out.result = healthResultUnhealthy
		var tb textbuf.Buffer
		tb.Str("probe terminated by signal ").Int(int64(res.signal))
		out.lastError = tb.String()
		return out
	}
	if res.exitStatus != nil && *res.exitStatus == 0 {
		zero := 0
		out.result = healthResultHealthy
		out.exitStatus = &zero
		return out
	}
	out.result = healthResultUnhealthy
	out.exitStatus = copyExitStatus(res.exitStatus)
	return out
}

func timeoutHealthOutcome(out healthOutcome, timeout time.Duration) healthOutcome {
	out.result = healthResultTimeout
	secs := max(int64(timeout/time.Second), 0)
	var tb textbuf.Buffer
	tb.Str("health check timed out after ").Int(secs).Byte('s')
	out.lastError = tb.String()
	return out
}

func sanitizeProbeError(raw string) string {
	cleaned := sanitizeProbeStream(raw)
	if len(cleaned) <= endedOutputLineBytesMax {
		return cleaned
	}
	return cleaned[:runeCut([]byte(cleaned[:endedOutputLineBytesMax]))]
}

// applyHealthOutcomeLocked applies one non-canceled probe outcome according to
// Spec 6's Health State Transition Table. Caller MUST hold s.mu.
func (s *supervisor) applyHealthOutcomeLocked(name string, h *healthRuntime, hc *healthConfig, outcome healthOutcome, now time.Time) ([]pendingIssue, bool) {
	h.lastCheck = now
	h.lastExitStatus = copyExitStatus(outcome.exitStatus)
	h.lastOutput = outcome.lastOutput
	h.lastError = outcome.lastError

	if outcome.result == healthResultHealthy {
		h.status = healthStatusHealthy
		h.consecutiveFailures = 0
		if h.issueRaised {
			if change, changed := s.clearHealthIssueLocked(name, h); changed {
				return []pendingIssue{change}, true
			}
		}
		return nil, true
	}

	sp, hasSP := hc.startPeriod()
	inGrace := hasSP && now.Sub(h.startedAt) < sp
	switch h.status {
	case healthStatusStarting:
		if inGrace {
			return nil, false
		}
		return s.recordHealthFailureLocked(name, h, hc), false
	case healthStatusHealthy:
		changes := s.recordHealthFailureLocked(name, h, hc)
		return changes, h.status != healthStatusUnhealthy
	case healthStatusUnhealthy:
		h.consecutiveFailures++
		return nil, false
	default:
		h.status = healthStatusStarting
		if inGrace {
			return nil, false
		}
		return s.recordHealthFailureLocked(name, h, hc), false
	}
}

func (s *supervisor) recordHealthFailureLocked(name string, h *healthRuntime, hc *healthConfig) []pendingIssue {
	h.consecutiveFailures++
	if h.consecutiveFailures < int(hc.Retries) {
		return nil
	}
	h.status = healthStatusUnhealthy
	if h.issueRaised {
		return nil
	}
	h.issueRaised = true
	msg := unhealthyMessage(name, h.consecutiveFailures, h.lastError, h.lastOutput)
	change, changed := s.queueIssueRaiseLocked(codeUnhealthy, name, msg, extensiveListCommand(name))
	// refuse-by-default: guards applyHealthOutcomeLocked -- issue already raised in raisedIssues so no duplicate transition is emitted
	if !changed {
		return nil
	}
	return []pendingIssue{change}
}

// healthDetailSnapshot returns the health-check detail object for name under
// one hold of s.mu, or nil when health-check is not configured.
func (s *supervisor) healthDetailSnapshot(name string) *healthCheckDetail {
	s.mu.Lock()
	defer s.mu.Unlock()
	cfg, configured := s.desired[name]
	// refuse-by-default: guards buildDetailRow -- unconfigured container carries no health-check detail
	if !configured {
		return nil
	}
	// refuse-by-default: guards buildDetailRow -- container without health-check omits the detail object
	if cfg.healthCheck == nil {
		return nil
	}
	hc := cfg.healthCheck
	detail := &healthCheckDetail{
		Command:     hc.Command,
		Interval:    hc.IntervalSeconds,
		Timeout:     hc.TimeoutSeconds,
		Retries:     hc.Retries,
		StartPeriod: hc.StartPeriodSeconds,
	}
	if !hc.HasStartPeriod {
		detail.StartPeriod = 0
	}
	if h, ok := s.health[name]; ok {
		if s.states[name] == StateRunning && h.status != "" {
			detail.Status = h.status
		}
		detail.ConsecutiveFailures = h.consecutiveFailures
		detail.LastCheck = h.lastCheck
		detail.LastExitStatus = copyExitStatus(h.lastExitStatus)
		detail.LastOutput = h.lastOutput
		detail.LastError = h.lastError
	}
	return detail
}

// waitProbeDones waits for every channel in dones to close until deadline or
// ctx cancellation so drain never exceeds its pre-stop grace window.
func waitProbeDones(ctx context.Context, dones []chan struct{}, deadline time.Time) {
	if len(dones) == 0 {
		return
	}
	timer := time.NewTimer(time.Until(deadline))
	defer timer.Stop()
	for _, done := range dones {
		select {
		case <-done:
		case <-timer.C:
			return
		case <-ctx.Done():
			return
		}
	}
}
