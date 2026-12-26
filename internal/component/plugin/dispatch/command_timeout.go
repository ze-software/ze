// Design: docs/architecture/diagnostics/production-diagnostics.md -- bounded handler execution and hung-handler tracking

package dispatch

import (
	"context"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ze-software/ze/internal/component/command"
	plugin "github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/flightrec"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	DefaultHandlerTimeout   = 60 * time.Second
	handlerCancelGrace      = 100 * time.Millisecond
	maxHungHandlerRecords   = 16
	maxActiveHungHandlers   = 8
	maxActiveHungPerCommand = 4
	hungHandlerFix          = "ze show system goroutines | limit mode blocked"
)

// HungHandlerRecord describes a builtin command handler invocation that
// exceeded its execution deadline without returning.
type HungHandlerRecord struct {
	Command    string    `json:"command"`
	OpID       string    `json:"operation-id,omitempty"`
	StartedAt  time.Time `json:"started-at"`
	TimedOutAt time.Time `json:"timed-out-at"`
	ElapsedMS  int64     `json:"elapsed-ms"`
	Surface    string    `json:"surface,omitempty"`
	Actor      string    `json:"actor,omitempty"`
}

// HungHandlerTracker records timed-out builtin command handlers under a leaf
// mutex and tracks currently active hung goroutines atomically. Safe for
// concurrent use.
type HungHandlerTracker struct {
	mu          sync.Mutex
	records     [maxHungHandlerRecords]HungHandlerRecord
	head        int
	count       int
	activeByCmd map[string]int
	active      atomic.Int64
}

func (t *HungHandlerTracker) addActive(cmdName string) {
	t.active.Add(1)
	t.mu.Lock()
	if t.activeByCmd == nil {
		t.activeByCmd = make(map[string]int)
	}
	t.activeByCmd[cmdName]++
	t.mu.Unlock()
}

func (t *HungHandlerTracker) decActive(cmdName string) {
	t.active.Add(-1)
	t.mu.Lock()
	if t.activeByCmd != nil {
		if n := t.activeByCmd[cmdName] - 1; n <= 0 {
			delete(t.activeByCmd, cmdName)
		} else {
			t.activeByCmd[cmdName] = n
		}
	}
	t.mu.Unlock()
}

func (t *HungHandlerTracker) shouldRefuse(cmdName string) bool {
	t.mu.Lock()
	perCmd := t.activeByCmd[cmdName]
	t.mu.Unlock()
	if perCmd == 0 {
		return false
	}
	if perCmd >= maxActiveHungPerCommand {
		return true
	}
	return t.activeCount() >= maxActiveHungHandlers
}

func (t *HungHandlerTracker) record(rec HungHandlerRecord) {
	t.mu.Lock()
	t.records[t.head] = rec
	t.head = (t.head + 1) % maxHungHandlerRecords
	if t.count < maxHungHandlerRecords {
		t.count++
	}
	t.mu.Unlock()
}

func (t *HungHandlerTracker) snapshot() []HungHandlerRecord {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.count == 0 {
		return []HungHandlerRecord{}
	}
	out := make([]HungHandlerRecord, 0, t.count)
	for i := range t.count {
		idx := (t.head - 1 - i + maxHungHandlerRecords) % maxHungHandlerRecords
		out = append(out, t.records[idx])
	}
	return out
}

func (t *HungHandlerTracker) activeCount() int {
	n := t.active.Load()
	if n < 0 {
		return 0
	}
	return int(n)
}

// HungHandlers returns the newest-first ring of timed-out builtin command
// handlers (up to 16 entries). Always returns a non-nil slice and acquires
// only the leaf hungHandlers.mu lock.
func (d *Dispatcher) HungHandlers() []HungHandlerRecord {
	if d == nil {
		return []HungHandlerRecord{}
	}
	return d.hungHandlers.snapshot()
}

// HungHandlerCount returns the number of timed-out builtin command handlers
// that are still blocked and have not returned yet. Lock-free atomic read.
func (d *Dispatcher) HungHandlerCount() int {
	if d == nil {
		return 0
	}
	return d.hungHandlers.activeCount()
}

// SetHandlerTimeout sets the default execution timeout for operator-originated
// builtin command dispatches on d. Zero restores the default 60s timeout.
func (d *Dispatcher) SetHandlerTimeout(timeout time.Duration) {
	d.handlerTimeoutMu.Lock()
	d.handlerTimeout = timeout
	d.handlerTimeoutMu.Unlock()
}

// ProxyDeadlineMargin is how much longer a builtin proxy runs than the bound
// of the plugin command it forwards to, so the plugin call's own deadline,
// which routeToProcess sets, ends the call first and its answer is the one the
// operator reads.
const ProxyDeadlineMargin = 5 * time.Second

// ProxyHandlerTimeout answers the Command.ProxyTimeout of a builtin RPC: for a
// proxy to a plugin command (RPCRegistration.PluginCommand), the bound that
// plugin declared for the command (CommandDecl.Timeout, read from the
// registry at each dispatch because the plugin registers after the builtins
// load) plus ProxyDeadlineMargin. resolveHandlerTimeout raises the operator
// default of an operator dispatch to that budget when it is longer, so the
// default does not cut the declared bound short. A builtin that proxies to
// nothing gets nil.
func (d *Dispatcher) ProxyHandlerTimeout(reg *RPCRegistration) func() time.Duration {
	if reg.PluginCommand == "" {
		return nil
	}
	pluginCommand := reg.PluginCommand
	return func() time.Duration {
		registered := d.registry.Lookup(pluginCommand)
		if registered == nil {
			// refuse-by-default: guards operatorHandlerTimeout -- zero leaves the operator default unraised, and ForwardToPlugin refuses the unregistered command at once.
			return 0
		}
		return registered.Timeout + ProxyDeadlineMargin
	}
}

func (d *Dispatcher) effectiveHandlerTimeout() time.Duration {
	d.handlerTimeoutMu.RLock()
	timeout := d.handlerTimeout
	d.handlerTimeoutMu.RUnlock()
	if timeout <= 0 {
		return DefaultHandlerTimeout
	}
	return timeout
}

// resolveHandlerTimeout determines the execution deadline for one builtin
// command dispatch. A HandlerTimeout hook that answers a budget binds every
// dispatch. Otherwise the operator default, raised for a plugin proxy
// (operatorHandlerTimeout), applies only to operator/external dispatches
// (ctx == nil || ctx.Process == nil); plugin-originated internal RPC
// dispatches (ctx.Process != nil) run under their caller/plugin lifecycle
// context alone, a plugin proxy included: routeToProcess already bounds the
// forwarded call by the bound the plugin declared.
func (d *Dispatcher) ResolveHandlerTimeout(ctx *CommandContext, cmd *Command, validated command.ValidatedArgs) time.Duration {
	if cmd.HandlerTimeout != nil {
		if budget := cmd.HandlerTimeout(validated); budget > 0 {
			return budget
		}
	}
	if ctx == nil {
		return d.operatorHandlerTimeout(cmd)
	}
	if ctx.Process == nil {
		return d.operatorHandlerTimeout(cmd)
	}
	return 0
}

// operatorHandlerTimeout answers the budget of an operator or external
// dispatch of cmd: the operator default, or the budget the plugin command a
// proxy forwards to needs (Command.ProxyTimeout) when that is longer.
func (d *Dispatcher) operatorHandlerTimeout(cmd *Command) time.Duration {
	budget := d.effectiveHandlerTimeout()
	if cmd.ProxyTimeout == nil {
		return budget
	}
	return max(budget, cmd.ProxyTimeout())
}

type handlerCallResult struct {
	resp *plugin.Response
	err  error
}

func (d *Dispatcher) invokeHandlerBounded(ctx *CommandContext, cmd *Command, validated command.ValidatedArgs) (*plugin.Response, error) {
	timeout := d.ResolveHandlerTimeout(ctx, cmd, validated)
	if timeout <= 0 {
		return cmd.Handler(ctx, validated)
	}

	var opID, surface, actor string
	if ctx != nil {
		opID = ctx.OpID()
		surface = ctx.Surface
		actor = ctx.Username
	}

	if d.hungHandlers.shouldRefuse(cmd.Name) {
		refusal := opererr.New(
			hungLimitProblem(cmd.Name, opID),
			"earlier invocations of this command handler are still blocked past their execution deadline",
			hungHandlerFix,
		)
		return plugin.OperatorErrorResponse(refusal), nil
	}

	parentCtx := context.Background()
	if ctx != nil {
		parentCtx = ctx.Context()
	}
	timedCtx, cancel := context.WithTimeout(parentCtx, timeout)

	var runCtx *CommandContext
	if ctx != nil {
		copied := *ctx
		copied.RequestContext = timedCtx
		runCtx = &copied
	}

	call := &boundedHandlerCall{
		tracker: &d.hungHandlers,
		cmdName: cmd.Name,
		done:    make(chan handlerCallResult, 1),
	}
	startedAt := time.Now().UTC()

	go call.run(cmd.Handler, runCtx, validated)

	select {
	case res := <-call.done:
		cancel()
		return res.resp, res.err
	case <-timedCtx.Done():
	}

	if parentCtx.Err() != nil {
		graceTimer := time.NewTimer(handlerCancelGrace)
		defer graceTimer.Stop()
		select {
		case res := <-call.done:
			cancel()
			return res.resp, res.err
		case <-graceTimer.C:
			cancel()
			return nil, parentCtx.Err()
		}
	}

	graceTimer := time.NewTimer(handlerCancelGrace)
	defer graceTimer.Stop()
	select {
	case res := <-call.done:
		cancel()
		return res.resp, res.err
	case <-graceTimer.C:
	}

	if call.markHung() {
		res := <-call.done
		cancel()
		return res.resp, res.err
	}

	timedOutAt := time.Now().UTC()
	elapsedMS := max(timedOutAt.Sub(startedAt).Milliseconds(), 0)

	d.hungHandlers.record(HungHandlerRecord{
		Command:    cmd.Name,
		OpID:       opID,
		StartedAt:  startedAt,
		TimedOutAt: timedOutAt,
		ElapsedMS:  elapsedMS,
		Surface:    surface,
		Actor:      actor,
	})

	msg := hungHandlerMessage(cmd.Name, opID, elapsedMS)
	report.RaiseErrorContext(
		timedCtx,
		"command",
		CodeDoctorCommandHandlerHung,
		fitSubject(cmd.Name),
		report.FitMessage(msg),
		hungHandlerFix,
	)
	logger().ErrorContext(
		timedCtx,
		"command handler timed out",
		"code", CodeDoctorCommandHandlerHung,
		"command", cmd.Name,
		"operation-id", opID,
		"elapsed-ms", elapsedMS,
		"fix", hungHandlerFix,
	)
	flightrec.CaptureAuto("hung-command", cmd.Name)
	cancel()

	refusal := opererr.New(
		hungTimeoutProblem(cmd.Name, opID),
		"the command handler did not return before its execution deadline",
		hungHandlerFix,
	)
	return plugin.OperatorErrorResponse(refusal), nil
}

func hungTimeoutProblem(cmdName, opID string) string {
	var tb textbuf.Buffer
	tb.Str("command handler timed out: ").Str(cmdName)
	if opID != "" {
		tb.Str(" (operation-id: ").Str(opID).Byte(')')
	}
	return tb.String()
}

func hungLimitProblem(cmdName, opID string) string {
	var tb textbuf.Buffer
	tb.Str("command handler refused: ").Str(cmdName)
	if opID != "" {
		tb.Str(" (operation-id: ").Str(opID).Byte(')')
	}
	return tb.String()
}

type boundedHandlerCall struct {
	tracker    *HungHandlerTracker
	cmdName    string
	done       chan handlerCallResult
	mu         sync.Mutex
	doneReady  bool
	markedHung bool
}

func (c *boundedHandlerCall) run(handler Handler, runCtx *CommandContext, validated command.ValidatedArgs) {
	resp, err := handler(runCtx, validated)
	c.mu.Lock()
	wasHung := c.markedHung
	c.doneReady = true
	c.mu.Unlock()
	if wasHung {
		if c.tracker != nil {
			c.tracker.decActive(c.cmdName)
		}
	}
	c.done <- handlerCallResult{resp: resp, err: err}
}

func (c *boundedHandlerCall) markHung() (alreadyDone bool) {
	c.mu.Lock()
	alreadyDone = c.doneReady
	if !alreadyDone {
		c.markedHung = true
		if c.tracker != nil {
			c.tracker.addActive(c.cmdName)
		}
	}
	c.mu.Unlock()
	return alreadyDone
}

func hungHandlerMessage(cmdName, opID string, elapsedMS int64) string {
	var tb textbuf.Buffer
	tb.Str("command handler ").Str(cmdName).Str(" exceeded its execution deadline after ").
		Int(elapsedMS).Str("ms")
	if opID != "" {
		tb.Str(" (operation-id: ").Str(opID).Byte(')')
	}
	return tb.String()
}
