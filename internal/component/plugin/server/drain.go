// Design: docs/architecture/api/process-protocol.md — the stop drain RPC
// Overview: server.go — plugin server lifecycle
// Related: failure_policy.go — superviseProcess, which owns each drain caller

package server

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// drainCallFunc makes one blocking drain call to a plugin. The production
// call is the plugin connection's SendDrain; a test passes its own.
type drainCallFunc func(ctx context.Context, input *rpc.DrainInput) error

// drainRequest is one drain the fan-out hands to a caller, with the reply
// channel the caller posts the call's result to. The channel has capacity 1,
// so the post never blocks, even after the fan-out stopped reading.
type drainRequest struct {
	input rpc.DrainInput
	reply chan drainReply
}

// drainReply is the result of one drain call and the moment the call
// returned, by which the round judges whether the plugin answered by its
// deadline, however late the round reads it.
type drainReply struct {
	err      error
	answered time.Time
}

// drainCaller makes the drain calls to one plugin generation, so the fan-out
// overlaps every plugin's drain without starting a goroutine per stop: a
// drain call blocks until the answer or its context ends, and a call made
// under the drain deadline would drop an answer that arrives after it.
//
// Lifecycle: superviseProcess builds it with newDrainCaller when the
// generation's Stage 1 registration declared a DrainBudget, starts run on the
// server's WaitGroup, and adds it to the server's caller set before the
// generation serves its RPCs. When the generation ends, superviseProcess
// removes it from the set, cancels run's context and waits for done, all
// before applyFailurePolicy, so no caller outlives its generation and a
// respawn's caller is never a second caller for one plugin. Safe for
// concurrent use.
type drainCaller struct {
	plugin string
	budget time.Duration
	call   drainCallFunc
	// stop is the stop slot. A stop drain is sent once per daemon stop, so
	// capacity 1 always holds it.
	stop chan drainRequest
	done chan struct{}
}

// drainDeadline is when the round stops waiting for this plugin's answer: its
// own budget counted from the drain start, never later than the round's
// deadline. It is also the deadline the plugin's request carries.
func (c *drainCaller) drainDeadline(drainStart, roundDeadline time.Time) time.Time {
	own := drainStart.Add(c.budget)
	if roundDeadline.Before(own) {
		return roundDeadline
	}
	return own
}

func newDrainCaller(plugin string, budget time.Duration, call drainCallFunc) *drainCaller {
	return &drainCaller{
		plugin: plugin,
		budget: budget,
		call:   call,
		stop:   make(chan drainRequest, 1),
		done:   make(chan struct{}),
	}
}

// run serves drain requests until ctx ends. Each call runs under ctx, which
// lives as long as the generation, never under the drain deadline. The call
// also returns when the connection closes, which ends the generation.
func (c *drainCaller) run(ctx context.Context) {
	defer close(c.done)
	for {
		select {
		case request := <-c.stop:
			err := c.call(ctx, &request.input)
			request.reply <- drainReply{err: err, answered: time.Now()}
		case <-ctx.Done():
			return
		}
	}
}

// startDrainCaller starts the generation's drain caller when its registration
// declared a DrainBudget and returns the function superviseProcess MUST call
// when the generation ends, before applyFailurePolicy. A generation with no
// budget gets no caller and a no-op stop.
func (s *Server) startDrainCaller(proc *process.Process) func() {
	reg := proc.Registration()
	if reg == nil || reg.DrainBudget <= 0 {
		return func() {}
	}
	conn := proc.Conn()
	if conn == nil {
		return func() {}
	}

	caller := newDrainCaller(proc.Name(), reg.DrainBudget, conn.SendDrain)
	ctx, cancel := context.WithCancel(s.ctx)
	s.wg.Go(func() { caller.run(ctx) })
	s.addDrainCaller(proc, caller)

	return func() {
		s.removeDrainCaller(proc)
		cancel()
		<-caller.done
	}
}

func (s *Server) addDrainCaller(proc *process.Process, caller *drainCaller) {
	s.drainMu.Lock()
	defer s.drainMu.Unlock()
	if s.drainCallers == nil {
		s.drainCallers = make(map[*process.Process]*drainCaller)
	}
	s.drainCallers[proc] = caller
}

func (s *Server) removeDrainCaller(proc *process.Process) {
	s.drainMu.Lock()
	defer s.drainMu.Unlock()
	delete(s.drainCallers, proc)
}

// DrainRound is one stop drain over the plugins whose generation was live,
// with a DrainBudget, when BeginDrain took its snapshot. The hub reads its
// size and its largest budget to set the round's deadline, then runs it once;
// Run waits for each plugin only until that plugin's own deadline
// (drainCaller.drainDeadline).
type DrainRound struct {
	callers []*drainCaller
}

// BeginDrain snapshots the live drain callers, ordered by plugin name so the
// logs read the same on every stop. A plugin whose process has exited is not
// in the snapshot.
//
// The hub calls BeginDrain once on the stop path, after the config fence
// (awaitReloadWorker and fenceCommitReloads) and before running or skipping
// the drain round. Respawn refusal and retirement suppression already began at
// SignalShutdownRequested (stopUnderWay, covering the config fence as well as
// the drain and teardown); BeginDrain ensures SignalShutdownRequested has run,
// seals post-fence reload and startup-phase admission (drainBegan and
// txLock.closeAdmission, so reloadConfig and runPluginPhaseWithin refuse with
// transaction.ErrShutdown and start or restart no plugin), and calls
// ProcessManager.RefuseRespawns as the manager's own terminal stop-drain guard.
func (s *Server) BeginDrain() *DrainRound {
	s.SignalShutdownRequested()
	s.drainBegan.Store(true)
	_, _ = s.txLock.closeAdmission()
	if pm := s.procManager.Load(); pm != nil {
		pm.RefuseRespawns()
	}

	s.drainMu.Lock()
	callers := make([]*drainCaller, 0, len(s.drainCallers))
	for _, caller := range s.drainCallers {
		callers = append(callers, caller)
	}
	s.drainMu.Unlock()

	slices.SortFunc(callers, func(a, b *drainCaller) int { return strings.Compare(a.plugin, b.plugin) })
	return &DrainRound{callers: callers}
}

// Plugins is the number of plugins the round drains.
func (r *DrainRound) Plugins() int { return len(r.callers) }

// BudgetMax is the largest DrainBudget among the round's plugins, zero for
// an empty round.
func (r *DrainRound) BudgetMax() time.Duration {
	var budgetMax time.Duration
	for _, caller := range r.callers {
		budgetMax = max(budgetMax, caller.budget)
	}
	return budgetMax
}

// DrainResult names, by plugin, how each plugin's drain ended.
type DrainResult struct {
	Answered []string // Answered with success by the plugin's own deadline.
	Failed   []string // Answered with an error, or its caller ended first.
	Late     []string // No answer by the plugin's own deadline.
	// Aborted is true when ctx was canceled before the deadline (a signal
	// during the drain), which ends the reading at once.
	Aborted bool
}

// errDrainConnectionClosed is the failure of a plugin whose drain caller
// returned before answering: its generation ended, so nobody will answer.
var errDrainConnectionClosed = errors.New("plugin connection closed")

// drainOutcome is how the round's wait for one plugin's answer ended.
type drainOutcome uint8

const (
	drainOutcomeUnspecified drainOutcome = iota
	// drainOutcomeAnswered is a success answer by the plugin's deadline.
	drainOutcomeAnswered
	// drainOutcomeFailed is an error answer, or a caller that ended first.
	drainOutcomeFailed
	// drainOutcomeLate is no answer by the plugin's deadline, or by the
	// moment a signal aborted the drain.
	drainOutcomeLate
)

// pendingDrain is one drain request the round sent, whose answer the round
// waits for until deadline, the plugin's own drain deadline.
type pendingDrain struct {
	caller   *drainCaller
	reply    chan drainReply
	deadline time.Time
}

// outcome judges an answer by the moment its call returned, never by the
// moment the round read it: an answer after the plugin's deadline is late,
// whatever it says.
func (p pendingDrain) outcome(reply drainReply) (drainOutcome, drainReply) {
	if reply.answered.After(p.deadline) {
		return drainOutcomeLate, reply
	}
	if reply.err != nil {
		return drainOutcomeFailed, reply
	}
	return drainOutcomeAnswered, reply
}

// outcomeUnlessAnswered is the outcome of the answer already waiting in the
// reply channel, or outcome and reply when none is.
func (p pendingDrain) outcomeUnlessAnswered(outcome drainOutcome, reply drainReply) (drainOutcome, drainReply) {
	select {
	case answer := <-p.reply:
		return p.outcome(answer)
	default:
		return outcome, reply
	}
}

// Run sends one drain request to every plugin of the round and reads the
// answers until every plugin answered or reached its own deadline, or ctx is
// canceled. A plugin's deadline is its DrainBudget counted from the start of
// the round, never later than input.Deadline, and it is the deadline that
// plugin's request carries: a plugin that never answers holds the stop only
// for its own budget, while a plugin with a longer budget is still waited for
// until its answer. ctx carries the round's deadline and is canceled by a
// signal that aborts the drain; input.Deadline MUST be that same deadline.
// Run starts no goroutine and blocks on nothing a plugin can hold past ctx.
func (r *DrainRound) Run(ctx context.Context, input rpc.DrainInput) DrainResult {
	start := time.Now()
	var result DrainResult
	pending := make([]pendingDrain, 0, len(r.callers))

	for _, caller := range r.callers {
		request := drainRequest{input: input, reply: make(chan drainReply, 1)}
		request.input.Deadline = caller.drainDeadline(start, input.Deadline)
		select {
		case caller.stop <- request:
			pending = append(pending, pendingDrain{caller: caller, reply: request.reply, deadline: request.input.Deadline})
			logger().Info("drain started", "plugin", caller.plugin, "kind", input.Kind.String())
		case <-caller.done:
			result.Failed = append(result.Failed, caller.plugin)
			logDrainFailed(caller.plugin, errDrainConnectionClosed)
		case <-ctx.Done():
			result.Late = append(result.Late, caller.plugin)
		}
	}

	// Each answer is judged by the moment its call returned
	// (pendingDrain.outcome), so the order the answers are read in changes
	// neither which plugins answered in time nor when the round ends: when the
	// last plugin has answered or reached its own deadline.
	for _, p := range pending {
		outcome, reply := awaitDrainAnswer(ctx, p)
		switch outcome {
		case drainOutcomeAnswered:
			result.Answered = append(result.Answered, p.caller.plugin)
			logger().Info("drain finished", "plugin", p.caller.plugin, "elapsed", drainElapsed(start, reply.answered))
		case drainOutcomeFailed:
			result.Failed = append(result.Failed, p.caller.plugin)
			logDrainFailed(p.caller.plugin, reply.err)
		case drainOutcomeLate:
			result.Late = append(result.Late, p.caller.plugin)
		case drainOutcomeUnspecified:
			panic("BUG: server: a drain wait ended with no outcome")
		}
	}
	// By name, so the warning reads the same on every stop.
	slices.Sort(result.Answered)
	slices.Sort(result.Failed)
	slices.Sort(result.Late)

	if errors.Is(ctx.Err(), context.Canceled) {
		result.Aborted = true
		logger().Warn("drain aborted by signal", "elapsed", drainElapsed(start, time.Now()), "code", CodeDoctorPluginDrainIncomplete)
		raiseServerEvent(CodeDoctorPluginDrainIncomplete, drainSubject, "drain aborted by signal")
		return result
	}
	if len(result.Late) > 0 {
		logger().Warn("drain deadline passed with no answer", "plugins", strings.Join(result.Late, ","),
			"elapsed", drainElapsed(start, time.Now()), "code", CodeDoctorPluginDrainIncomplete)
		raiseServerEvent(CodeDoctorPluginDrainIncomplete, drainSubject, "drain deadline passed with no answer: "+strings.Join(result.Late, ","))
	}
	return result
}

// awaitDrainAnswer waits for one plugin's answer until the plugin's deadline
// passes or ctx ends. The deadline and the answer can be ready together, and
// select picks among ready cases at random, so the reply channel is read once
// more before the plugin is named late or failed: an answer that arrived by
// the deadline counts.
func awaitDrainAnswer(ctx context.Context, p pendingDrain) (drainOutcome, drainReply) {
	timer := time.NewTimer(time.Until(p.deadline))
	defer timer.Stop()
	select {
	case reply := <-p.reply:
		return p.outcome(reply)
	case <-p.caller.done:
		// A request can land in the stop slot of a caller that has already
		// returned; nobody will answer it.
		return p.outcomeUnlessAnswered(drainOutcomeFailed, drainReply{err: errDrainConnectionClosed})
	case <-ctx.Done():
	case <-timer.C:
	}
	return p.outcomeUnlessAnswered(drainOutcomeLate, drainReply{})
}

// logDrainFailed reports one plugin's failed drain in the log and as a doctor
// event.
func logDrainFailed(plugin string, err error) {
	logger().Warn("drain failed", "plugin", plugin, "error", err, "code", CodeDoctorPluginDrainIncomplete)
	raiseServerEvent(CodeDoctorPluginDrainIncomplete, plugin, "drain failed: "+err.Error())
}

// drainElapsed is the time from start to end, as an operator reads it in a
// drain log line. At a millisecond or more it rounds to the millisecond. Below
// that it keeps the full precision, because a drain that answered in 300 µs
// rounded to the millisecond would log "0s", which reads as no time at all.
func drainElapsed(start, end time.Time) time.Duration {
	elapsed := end.Sub(start)
	if elapsed < time.Millisecond {
		return elapsed
	}
	return elapsed.Round(time.Millisecond)
}
