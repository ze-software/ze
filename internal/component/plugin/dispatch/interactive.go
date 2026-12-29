// Design: docs/architecture/api/commands.md -- a command that holds a session
// Design: docs/architecture/api/process-protocol.md -- plugin process management
// Related: handler.go -- sibling streaming registry
// Related: interactive_bounded.go -- derived bounded one-shot run

package dispatch

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/audit"
	"github.com/ze-software/ze/internal/core/clock"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/opid"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// InteractiveOneShotForm names what an interactive command answers on a
// one-shot surface where no live terminal or duplex stream is carried.
type InteractiveOneShotForm string

const (
	// InteractiveOneShotBounded derives a bounded one-shot run from the
	// interactive handler: no terminal, optional input leaf, bounded time
	// and per-stream output bytes.
	InteractiveOneShotBounded InteractiveOneShotForm = "bounded"
)

// Bounds enforced on interactive sessions and derived bounded runs.
const (
	InteractiveTerminalDimMin = 1
	InteractiveTerminalDimMax = 1000

	InteractiveIdleTimeoutMin     = 30 * time.Second
	InteractiveIdleTimeoutMax     = 86400 * time.Second
	InteractiveIdleTimeoutDefault = 15 * time.Minute

	InteractiveAbsoluteTimeoutMin     = 60 * time.Second
	InteractiveAbsoluteTimeoutMax     = 86400 * time.Second
	InteractiveAbsoluteTimeoutDefault = 8 * time.Hour

	InteractiveBoundedTimeoutMinSec     = 1
	InteractiveBoundedTimeoutMaxSec     = 600
	InteractiveBoundedTimeoutDefaultSec = 30
	InteractiveBoundedTimeoutMin        = InteractiveBoundedTimeoutMinSec * time.Second
	InteractiveBoundedTimeoutMax        = InteractiveBoundedTimeoutMaxSec * time.Second
	InteractiveBoundedTimeoutDefault    = InteractiveBoundedTimeoutDefaultSec * time.Second

	InteractiveBoundedStreamLimitBytes = 1 << 20 // 1 MiB per output stream
)

// interactiveUnspecified names the zero value of interactive enums.
const (
	interactiveUnspecified = "unspecified"
	interactiveEndError    = "error"
)

// InteractiveEndReason names why an interactive session ended. The zero value
// is InteractiveEndUnspecified and is never a recorded end reason.
type InteractiveEndReason uint8

const (
	InteractiveEndUnspecified InteractiveEndReason = iota
	InteractiveEndExited
	InteractiveEndSignaled
	InteractiveEndClientClosed
	InteractiveEndIdleTimeout
	InteractiveEndAbsoluteTimeout
	InteractiveEndDaemonStopping
	InteractiveEndPluginStopped
	InteractiveEndOperatorClosed
	InteractiveEndContainerStopped
	InteractiveEndError
)

// String returns the wire name for r.
func (r InteractiveEndReason) String() string {
	switch r {
	case InteractiveEndUnspecified:
		return interactiveUnspecified
	case InteractiveEndExited:
		return "exited"
	case InteractiveEndSignaled:
		return "signaled"
	case InteractiveEndClientClosed:
		return "client-closed"
	case InteractiveEndIdleTimeout:
		return "idle-timeout"
	case InteractiveEndAbsoluteTimeout:
		return "absolute-timeout"
	case InteractiveEndDaemonStopping:
		return "daemon-stopping"
	case InteractiveEndPluginStopped:
		return "plugin-stopped"
	case InteractiveEndOperatorClosed:
		return "operator-closed"
	case InteractiveEndContainerStopped:
		return "container-stopped"
	case InteractiveEndError:
		return interactiveEndError
	}
	return "end-reason(" + strconv.Itoa(int(r)) + ")"
}

// ParseInteractiveEndReason parses a wire end reason from the closed set.
func ParseInteractiveEndReason(name string) (InteractiveEndReason, error) {
	switch name {
	case "exited":
		return InteractiveEndExited, nil
	case "signaled":
		return InteractiveEndSignaled, nil
	case "client-closed":
		return InteractiveEndClientClosed, nil
	case "idle-timeout":
		return InteractiveEndIdleTimeout, nil
	case "absolute-timeout":
		return InteractiveEndAbsoluteTimeout, nil
	case "daemon-stopping":
		return InteractiveEndDaemonStopping, nil
	case "plugin-stopped":
		return InteractiveEndPluginStopped, nil
	case "operator-closed":
		return InteractiveEndOperatorClosed, nil
	case "container-stopped":
		return InteractiveEndContainerStopped, nil
	case "error":
		return InteractiveEndError, nil
	}
	return InteractiveEndUnspecified, fmt.Errorf("unknown interactive end reason %q", name)
}

// InteractiveStream identifies one output stream of an interactive session.
type InteractiveStream uint8

const (
	InteractiveStreamUnspecified InteractiveStream = iota
	InteractiveStreamPTY
	InteractiveStreamStdout
	InteractiveStreamStderr
)

// String returns the wire name for s.
func (s InteractiveStream) String() string {
	switch s {
	case InteractiveStreamUnspecified:
		return interactiveUnspecified
	case InteractiveStreamPTY:
		return "pty"
	case InteractiveStreamStdout:
		return "stdout"
	case InteractiveStreamStderr:
		return "stderr"
	}
	return "stream(" + strconv.Itoa(int(s)) + ")"
}

// ParseInteractiveStream parses a wire stream name from the closed set.
func ParseInteractiveStream(name string) (InteractiveStream, error) {
	switch name {
	case "pty":
		return InteractiveStreamPTY, nil
	case "stdout":
		return InteractiveStreamStdout, nil
	case "stderr":
		return InteractiveStreamStderr, nil
	}
	return InteractiveStreamUnspecified, fmt.Errorf("unknown interactive stream %q", name)
}

// InteractiveSignal names a signal from the closed set accepted by an
// interactive session.
type InteractiveSignal uint8

const (
	InteractiveSignalUnspecified InteractiveSignal = iota
	InteractiveSignalHUP
	InteractiveSignalINT
	InteractiveSignalQUIT
	InteractiveSignalTERM
	InteractiveSignalKILL
	InteractiveSignalUSR1
	InteractiveSignalUSR2
	InteractiveSignalWINCH
	InteractiveSignalSTOP
	InteractiveSignalCONT
)

// String returns the wire name for s.
func (s InteractiveSignal) String() string {
	switch s {
	case InteractiveSignalUnspecified:
		return interactiveUnspecified
	case InteractiveSignalHUP:
		return "HUP"
	case InteractiveSignalINT:
		return "INT"
	case InteractiveSignalQUIT:
		return "QUIT"
	case InteractiveSignalTERM:
		return "TERM"
	case InteractiveSignalKILL:
		return "KILL"
	case InteractiveSignalUSR1:
		return "USR1"
	case InteractiveSignalUSR2:
		return "USR2"
	case InteractiveSignalWINCH:
		return "WINCH"
	case InteractiveSignalSTOP:
		return "STOP"
	case InteractiveSignalCONT:
		return "CONT"
	}
	return "signal(" + strconv.Itoa(int(s)) + ")"
}

// ParseInteractiveSignal parses a signal name from the closed set.
func ParseInteractiveSignal(name string) (InteractiveSignal, error) {
	switch name {
	case "HUP":
		return InteractiveSignalHUP, nil
	case "INT":
		return InteractiveSignalINT, nil
	case "QUIT":
		return InteractiveSignalQUIT, nil
	case "TERM":
		return InteractiveSignalTERM, nil
	case "KILL":
		return InteractiveSignalKILL, nil
	case "USR1":
		return InteractiveSignalUSR1, nil
	case "USR2":
		return InteractiveSignalUSR2, nil
	case "WINCH":
		return InteractiveSignalWINCH, nil
	case "STOP":
		return InteractiveSignalSTOP, nil
	case "CONT":
		return InteractiveSignalCONT, nil
	}
	return InteractiveSignalUnspecified, fmt.Errorf("unknown interactive signal %q", name)
}

// InteractiveTerminal describes the terminal requested for an interactive
// session.
type InteractiveTerminal struct {
	Cols int
	Rows int
	Term string
}

// Validate checks terminal dimensions against the closed range 1..1000.
func (t InteractiveTerminal) Validate() error {
	if t.Cols < InteractiveTerminalDimMin {
		var tb textbuf.Buffer
		tb.Str("terminal columns ").Int(int64(t.Cols)).Str(" is below minimum ").Int(InteractiveTerminalDimMin)
		return opererr.New(
			tb.String(),
			"terminal width must be between 1 and 1000 columns",
			"request a terminal with columns between 1 and 1000",
		)
	}
	if t.Cols > InteractiveTerminalDimMax {
		var tb textbuf.Buffer
		tb.Str("terminal columns ").Int(int64(t.Cols)).Str(" exceeds maximum ").Int(InteractiveTerminalDimMax)
		return opererr.New(
			tb.String(),
			"terminal width must be between 1 and 1000 columns",
			"request a terminal with columns between 1 and 1000",
		)
	}
	if t.Rows < InteractiveTerminalDimMin {
		var tb textbuf.Buffer
		tb.Str("terminal rows ").Int(int64(t.Rows)).Str(" is below minimum ").Int(InteractiveTerminalDimMin)
		return opererr.New(
			tb.String(),
			"terminal height must be between 1 and 1000 rows",
			"request a terminal with rows between 1 and 1000",
		)
	}
	if t.Rows > InteractiveTerminalDimMax {
		var tb textbuf.Buffer
		tb.Str("terminal rows ").Int(int64(t.Rows)).Str(" exceeds maximum ").Int(InteractiveTerminalDimMax)
		return opererr.New(
			tb.String(),
			"terminal height must be between 1 and 1000 rows",
			"request a terminal with rows between 1 and 1000",
		)
	}
	return nil
}

// InteractiveLimits carries the idle and absolute session durations held by
// the session owner and enforced by the engine.
type InteractiveLimits struct {
	IdleTimeout     time.Duration
	AbsoluteTimeout time.Duration
}

// DefaultInteractiveLimits returns the default session timeouts.
func DefaultInteractiveLimits() InteractiveLimits {
	return InteractiveLimits{
		IdleTimeout:     InteractiveIdleTimeoutDefault,
		AbsoluteTimeout: InteractiveAbsoluteTimeoutDefault,
	}
}

// Validate checks idle timeout (30..86400s) and absolute timeout (60..86400s).
func (l InteractiveLimits) Validate() error {
	if l.IdleTimeout < InteractiveIdleTimeoutMin {
		return fmt.Errorf("interactive idle timeout %s is below minimum %s", l.IdleTimeout, InteractiveIdleTimeoutMin)
	}
	if l.IdleTimeout > InteractiveIdleTimeoutMax {
		return fmt.Errorf("interactive idle timeout %s exceeds maximum %s", l.IdleTimeout, InteractiveIdleTimeoutMax)
	}
	if l.AbsoluteTimeout < InteractiveAbsoluteTimeoutMin {
		return fmt.Errorf("interactive absolute timeout %s is below minimum %s", l.AbsoluteTimeout, InteractiveAbsoluteTimeoutMin)
	}
	if l.AbsoluteTimeout > InteractiveAbsoluteTimeoutMax {
		return fmt.Errorf("interactive absolute timeout %s exceeds maximum %s", l.AbsoluteTimeout, InteractiveAbsoluteTimeoutMax)
	}
	return nil
}

// InteractiveExit describes how a session's underlying process ended.
// When Signal is InteractiveSignalUnspecified, ExitStatus holds the exit
// status; when Signal is set, the process ended by that signal.
type InteractiveExit struct {
	ExitStatus int
	Signal     InteractiveSignal
	Reason     InteractiveEndReason
	Err        error
}

// InteractiveSessionIO carries output and cancellation between the engine and
// an interactive handler. Implementations are safe for concurrent use.
type InteractiveSessionIO interface {
	WriteOutput(stream InteractiveStream, data []byte) error
	Done() <-chan struct{}
	EndReason() InteractiveEndReason
}

// InteractiveSessionHandle is the owner-side handle returned by an
// InteractiveHandler when it accepts a session open request.
type InteractiveSessionHandle interface {
	Limits() InteractiveLimits
	WriteInput(data []byte) error
	CloseInput() error
	Resize(cols, rows int) error
	Signal(sig InteractiveSignal) error
	Close(reason InteractiveEndReason) error
	Wait() InteractiveExit
}

// InteractiveRequest carries the validated metadata for opening one
// interactive session.
type InteractiveRequest struct {
	SessionID   string
	Command     string
	CommandLine string
	Args        command.ValidatedArgs
	Username    string
	RemoteAddr  string
	Surface     string
	Terminal    *InteractiveTerminal
	// Instance is the network instance the line names, and "" for a bare
	// command. Only a command that declares the instance form receives one.
	Instance string
}

// InteractiveHandler opens a live interactive session against ioSink and
// returns its owner-side handle. handle.Wait MUST return only after every
// relay goroutine owned by the handler has exited.
type InteractiveHandler func(ctx context.Context, s Runtime, req InteractiveRequest, ioSink InteractiveSessionIO) (InteractiveSessionHandle, error)

// InteractiveOutputFunc receives ordered output chunks from a session.
type InteractiveOutputFunc func(stream InteractiveStream, data []byte) error

// interactiveRegistration holds one registered interactive command.
type interactiveRegistration struct {
	handler       InteractiveHandler
	oneShot       InteractiveOneShotForm
	pluginCommand string
	pluginName    string
}

var (
	interactiveHandlersMu sync.RWMutex
	interactiveHandlers   = make(map[string]interactiveRegistration)
)

// RegisterInteractiveHandler registers an interactive command handler for
// prefix. oneShot MUST be InteractiveOneShotBounded; empty or unknown forms
// are refused with an error.
func RegisterInteractiveHandler(prefix string, oneShot InteractiveOneShotForm, h InteractiveHandler) error {
	return registerInteractive(prefix, oneShot, "", "", h)
}

// RegisterPluginInteractiveHandler registers an interactive command whose
// handler forwards to pluginCommand, a command a plugin serves.
func RegisterPluginInteractiveHandler(prefix string, oneShot InteractiveOneShotForm, pluginCommand string, h InteractiveHandler) error {
	if strings.TrimSpace(pluginCommand) == "" {
		return fmt.Errorf("interactive command %q: plugin command is empty", prefix)
	}
	return registerInteractive(prefix, oneShot, strings.TrimSpace(pluginCommand), "", h)
}

func registerInteractive(prefix string, oneShot InteractiveOneShotForm, pluginCommand, pluginName string, h InteractiveHandler) error {
	trimmed := strings.TrimSpace(prefix)
	if trimmed == "" {
		return errors.New("interactive command prefix is empty")
	}
	if h == nil {
		return fmt.Errorf("interactive command %q: handler is nil", trimmed)
	}
	if err := validateInteractiveOneShot(trimmed, oneShot); err != nil {
		return err
	}
	key := strings.ToLower(trimmed)
	interactiveHandlersMu.Lock()
	defer interactiveHandlersMu.Unlock()
	if _, exists := interactiveHandlers[key]; exists {
		return fmt.Errorf("interactive command %q is already registered", trimmed)
	}
	interactiveHandlers[key] = interactiveRegistration{
		handler:       h,
		oneShot:       oneShot,
		pluginCommand: pluginCommand,
		pluginName:    pluginName,
	}
	return nil
}

// validateInteractiveOneShot verifies that a Stage 1 or in-process
// interactive declaration names a supported one-shot form.
func validateInteractiveOneShot(prefix string, oneShot InteractiveOneShotForm) error {
	switch oneShot {
	case InteractiveOneShotBounded:
		return nil
	case "":
		return fmt.Errorf("interactive command %q: one-shot form is required (declare %q)", prefix, InteractiveOneShotBounded)
	default:
		return fmt.Errorf("interactive command %q: unknown one-shot form %q (want %q)", prefix, oneShot, InteractiveOneShotBounded)
	}
}

// UnregisterInteractiveHandler removes a registered interactive handler so
// tests leave the process-wide registry clean.
func UnregisterInteractiveHandler(prefix string) {
	key := strings.ToLower(strings.TrimSpace(prefix))
	interactiveHandlersMu.Lock()
	delete(interactiveHandlers, key)
	interactiveHandlersMu.Unlock()
}

// InteractiveOneShot returns the declared one-shot form for prefix and false
// when no interactive command is registered at exactly prefix.
func InteractiveOneShot(prefix string) (InteractiveOneShotForm, bool) {
	key := strings.ToLower(strings.TrimSpace(prefix))
	interactiveHandlersMu.RLock()
	reg, ok := interactiveHandlers[key]
	interactiveHandlersMu.RUnlock()
	return reg.oneShot, ok
}

// InteractivePluginCommand returns the plugin command prefix forwards to and
// false when no interactive command is registered at exactly prefix.
func InteractivePluginCommand(prefix string) (string, bool) {
	key := strings.ToLower(strings.TrimSpace(prefix))
	interactiveHandlersMu.RLock()
	reg, ok := interactiveHandlers[key]
	interactiveHandlersMu.RUnlock()
	return reg.pluginCommand, ok
}

// InteractivePrefixes returns the registered interactive command prefixes,
// sorted.
func InteractivePrefixes() []string {
	interactiveHandlersMu.RLock()
	defer interactiveHandlersMu.RUnlock()
	prefixes := make([]string, 0, len(interactiveHandlers))
	for p := range interactiveHandlers {
		prefixes = append(prefixes, p)
	}
	slices.Sort(prefixes)
	return prefixes
}

// matchInteractiveCommand returns the registration at the longest prefix of
// commandPart (lowercased).
func matchInteractiveCommand(commandPart string) (interactiveRegistration, string) {
	lower := strings.ToLower(strings.TrimSpace(commandPart))
	interactiveHandlersMu.RLock()
	defer interactiveHandlersMu.RUnlock()

	var bestPrefix string
	var bestReg interactiveRegistration
	for candidate, reg := range interactiveHandlers {
		if matchesPrefix(lower, candidate) {
			if len(candidate) > len(bestPrefix) {
				bestPrefix = candidate
				bestReg = reg
			}
		}
	}
	return bestReg, bestPrefix
}

// IsInteractiveCommand reports whether the command part of input matches any
// registered interactive prefix. A line of the instance form is judged by its
// bare command.
func IsInteractiveCommand(input string) bool {
	input, _ = command.BareLine(input)
	commandPart := input
	if _, pipeAt, err := command.ScanExecution(input); err == nil && pipeAt >= 0 {
		commandPart = input[:pipeAt]
	}
	_, prefix := matchInteractiveCommand(commandPart)
	return prefix != ""
}

// ErrSessionClosed is returned when a caller writes to or controls a session
// that has already begun closing.
var ErrSessionClosed = errors.New("interactive session is closed")

// InteractiveOpenOptions configures SessionManager.Open.
type InteractiveOpenOptions struct {
	CommandLine string
	Terminal    *InteractiveTerminal
	Output      InteractiveOutputFunc
	// internal fields set only by RunInteractiveBounded after Dispatch already
	// accounted, authorized, and validated the command line.
	alreadyAuthorized bool
	alreadyAccounted  bool
	validatedArgs     *command.ValidatedArgs
	matchedPrefix     string
	surfaceOverride   string
}

// SessionManager tracks active interactive command sessions, enforces idle and
// absolute limits, records session audit entries, and ends every session on
// Stop. Safe for concurrent use.
type SessionManager struct {
	mu       sync.Mutex
	sessions map[string]*InteractiveSession
	nextID   atomic.Uint64
	stopped  bool
	wg       sync.WaitGroup
	clk      clock.Clock
	plugin   pluginInteractiveState
}

func newSessionManager() *SessionManager {
	return &SessionManager{
		sessions: make(map[string]*InteractiveSession),
		clk:      clock.RealClock{},
	}
}

// Sessions returns the dispatcher's session manager.
func (d *Dispatcher) Sessions() *SessionManager {
	return d.sessions
}

// ActiveCount returns the number of currently open interactive sessions.
func (m *SessionManager) ActiveCount() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.sessions)
}

// Open executes the session route (accounting, pipe refusal, longest-prefix
// match, state-changing authorization with readOnly=false, argument validation,
// admission check, owner open, limit validation, session-start audit) and
// returns the live session.
func (m *SessionManager) Open(ctx *CommandContext, opts InteractiveOpenOptions) (*InteractiveSession, error) {
	if ctx != nil {
		enrichedCtx, _ := opid.Ensure(ctx.Context())
		ctx.RequestContext = enrichedCtx
	}
	var d *Dispatcher
	var srv Runtime
	if ctx != nil {
		srv = ctx.Server
		if srv != nil {
			d = srv.Dispatcher()
		}
	}
	return m.openWithDispatcher(ctx, srv, d, opts)
}

// openWithDispatcher opens the session opts asks for. A line refused before the
// handler of its command starts is reported to the observer the command declares,
// here and nowhere else.
func (m *SessionManager) openWithDispatcher(ctx *CommandContext, srv Runtime, d *Dispatcher, opts InteractiveOpenOptions) (_ *InteractiveSession, refused error) {
	input := strings.TrimSpace(opts.CommandLine)
	if input == "" {
		return nil, ErrEmptyCommand
	}
	var handoff lineHandoff
	defer func() {
		if !handoff.started {
			d.ReportRefusedLine(ctx, input, handoff.refusal(refused))
		}
	}()
	surface := sessionSurface(ctx, opts.surfaceOverride)

	stopAccounting := func() {}
	if !opts.alreadyAccounted && d != nil {
		// RFC 8907 Section 8.3: account for every command entered, including
		// commands refused by validation or authorization.
		stopAccounting = d.BeginAccounting(ctx, input)
	}
	accountingOwned := false
	defer func() {
		if !accountingOwned {
			stopAccounting()
		}
	}()

	cmdTokens, pipeAt, scanErr := command.ScanExecution(input)
	if scanErr != nil {
		return nil, scanErr
	}
	if pipeAt >= 0 {
		return nil, opererr.New(
			"a live interactive session does not accept a pipe chain",
			"live sessions stream raw terminal or program bytes rather than structured records",
			"remove the pipe chain from the interactive command, or use a one-shot surface for the bounded record",
		)
	}
	cmdTokens, instance := command.SplitInstance(cmdTokens)
	commandPart := strings.Join(cmdTokens, " ")

	reg, prefix := m.lookupInteractive(opts.matchedPrefix, commandPart)
	if prefix == "" {
		handoff.kind = RefusalEndpoint
		return nil, fmt.Errorf("%w: %s", ErrUnknownCommand, input)
	}
	if reg.handler == nil {
		handoff.kind = RefusalEndpoint
		return nil, fmt.Errorf("%w: %s", ErrUnknownCommand, input)
	}

	if opts.Terminal != nil {
		if err := opts.Terminal.Validate(); err != nil {
			return nil, err
		}
	}

	if !opts.alreadyAuthorized && d != nil {
		tokens, tokErr := command.TypedLineTokens(input)
		if tokErr != nil {
			tokens = nil
		}
		// Interactive commands change state on the target; authorize with readOnly=false.
		if !d.isAuthorized(ctx, input, tokens, false) {
			recordSessionAudit(d, ctx, surface, audit.ActionSessionStart, input, audit.OutcomeDenied)
			return nil, ErrUnauthorized
		}
	}

	if instance != "" {
		bareLine, _ := command.BareLine(input)
		if refusal := d.InstanceRefusal(ctx, instance, prefix, bareLine); refusal != nil {
			return nil, refusal
		}
	}
	instance = RunningInstance(ctx, instance, prefix)

	var validated command.ValidatedArgs
	if opts.validatedArgs != nil {
		validated = *opts.validatedArgs
	} else {
		argWords := interactiveArgWords(cmdTokens, prefix)
		var argErr error
		validated, argErr = validateInteractiveArgs(d, prefix, argWords)
		if argErr != nil {
			return nil, argErr
		}
	}

	if srv != nil {
		if err := srv.CheckAdmission(); err != nil {
			handoff.kind = RefusalUnavailable
			return nil, err
		}
	}
	m.mu.Lock()
	if m.stopped {
		m.mu.Unlock()
		handoff.kind = RefusalUnavailable
		return nil, ErrServerStopped
	}
	m.mu.Unlock()

	var idBuf textbuf.Buffer
	idBuf.Uint(m.nextID.Add(1))
	sessionID := idBuf.String()
	parentCtx := context.Background()
	if ctx != nil {
		parentCtx = ctx.Context()
	}
	runCtx, cancelRun := context.WithCancel(parentCtx)

	started := m.clk.Now().UTC()
	var username, remoteAddr string
	if ctx != nil {
		username = ctx.Username
		remoteAddr = ctx.RemoteAddr
	}
	sess := &InteractiveSession{
		manager:        m,
		dispatcher:     d,
		ctx:            ctx,
		id:             sessionID,
		command:        prefix,
		commandLine:    input,
		username:       username,
		remoteAddr:     remoteAddr,
		surface:        surface,
		startedAt:      started,
		lastActivity:   started,
		output:         opts.Output,
		cancelRun:      cancelRun,
		startGate:      make(chan struct{}),
		done:           make(chan struct{}),
		exited:         make(chan struct{}),
		stopAccounting: stopAccounting,
	}

	req := InteractiveRequest{
		SessionID:   sessionID,
		Command:     prefix,
		CommandLine: input,
		Args:        validated,
		Username:    username,
		RemoteAddr:  remoteAddr,
		Surface:     surface,
		Terminal:    opts.Terminal,
		Instance:    instance,
	}

	// startGate prevents any output byte from leaving before ActionSessionStart
	// is written to the audit log.
	ioSink := &sessionIO{session: sess}
	handoff.started = true
	handle, openErr := reg.handler(runCtx, srv, req, ioSink)
	if openErr != nil {
		close(sess.startGate)
		cancelRun()
		recordSessionAudit(d, ctx, surface, audit.ActionSessionStart, formatSessionStartDetail(sessionID, input), audit.OutcomeError)
		return nil, openErr
	}
	if handle == nil {
		close(sess.startGate)
		cancelRun()
		recordSessionAudit(d, ctx, surface, audit.ActionSessionStart, formatSessionStartDetail(sessionID, input), audit.OutcomeError)
		return nil, fmt.Errorf("interactive command %q: handler returned a nil session handle", prefix)
	}

	limits := handle.Limits()
	if err := limits.Validate(); err != nil {
		sess.mu.Lock()
		if !sess.closing {
			sess.closing = true
			close(sess.done)
		}
		sess.mu.Unlock()
		close(sess.startGate)
		cancelRun()
		if closeErr := handle.Close(InteractiveEndError); closeErr != nil {
			logger().Warn("interactive session close after invalid limits failed",
				"code", "doctor-internal-defect",
				"command", prefix,
				"error", closeErr)
		}
		_ = handle.Wait()
		recordSessionAudit(d, ctx, surface, audit.ActionSessionStart, formatSessionStartDetail(sessionID, input), audit.OutcomeError)
		return nil, fmt.Errorf("interactive command %q: %w", prefix, err)
	}

	sess.handle = handle
	sess.limits = limits

	m.mu.Lock()
	if m.stopped {
		m.mu.Unlock()
		sess.mu.Lock()
		if !sess.closing {
			sess.closing = true
			close(sess.done)
		}
		sess.mu.Unlock()
		close(sess.startGate)
		cancelRun()
		if closeErr := handle.Close(InteractiveEndDaemonStopping); closeErr != nil {
			logger().Warn("interactive session close during daemon stop failed",
				"code", "doctor-internal-defect",
				"command", prefix,
				"error", closeErr)
		}
		_ = handle.Wait()
		return nil, ErrServerStopped
	}
	m.sessions[sessionID] = sess
	m.wg.Add(1)
	m.mu.Unlock()

	accountingOwned = true
	// Record session-start BEFORE releasing startGate so the start entry is
	// guaranteed to exist before the first output byte flows.
	recordSessionAudit(d, ctx, surface, audit.ActionSessionStart, formatSessionStartDetail(sessionID, input), audit.OutcomeSuccess)

	sess.mu.Lock()
	sess.idleTimer = m.clk.AfterFunc(limits.IdleTimeout, sess.onIdleTimer)
	sess.absTimer = m.clk.AfterFunc(limits.AbsoluteTimeout, sess.onAbsoluteTimer)
	sess.mu.Unlock()

	close(sess.startGate)
	go sess.watch()
	return sess, nil
}

func lookupInteractiveRegistration(matchedPrefix, commandPart string) (interactiveRegistration, string) {
	if matchedPrefix == "" {
		return matchInteractiveCommand(commandPart)
	}
	key := strings.ToLower(strings.TrimSpace(matchedPrefix))
	interactiveHandlersMu.RLock()
	reg, ok := interactiveHandlers[key]
	interactiveHandlersMu.RUnlock()
	if !ok {
		return interactiveRegistration{}, ""
	}
	return reg, key
}

// Stop ends every active session with InteractiveEndDaemonStopping and blocks
// until every session relay, audit entry, and accounting stop has completed.
// Safe for concurrent and repeated calls.
func (m *SessionManager) Stop() error {
	if m == nil {
		return nil
	}
	m.mu.Lock()
	m.stopped = true
	active := make([]*InteractiveSession, 0, len(m.sessions))
	for _, sess := range m.sessions {
		active = append(active, sess)
	}
	m.mu.Unlock()

	var errs []error
	for _, sess := range active {
		if err := sess.beginClose(InteractiveEndDaemonStopping); err != nil {
			errs = append(errs, err)
		}
	}
	for _, sess := range active {
		<-sess.exited
	}
	m.wg.Wait()
	return errors.Join(errs...)
}

// InteractiveSession represents one live interactive command session managed
// by SessionManager. Safe for concurrent use.
type InteractiveSession struct {
	manager    *SessionManager
	dispatcher *Dispatcher
	ctx        *CommandContext

	id          string
	command     string
	commandLine string
	username    string
	remoteAddr  string
	surface     string
	startedAt   time.Time
	limits      InteractiveLimits

	handle         InteractiveSessionHandle
	output         InteractiveOutputFunc
	cancelRun      context.CancelFunc
	startGate      chan struct{}
	done           chan struct{}
	exited         chan struct{}
	stopAccounting func()

	mu           sync.Mutex
	closing      bool
	endReason    InteractiveEndReason
	lastActivity time.Time
	idleTimer    clock.Timer
	absTimer     clock.Timer
	bytesIn      uint64
	bytesOut     uint64
	exit         InteractiveExit
	finalizeOnce sync.Once
}

// ID returns the session's identifier.
func (s *InteractiveSession) ID() string { return s.id }

// Limits returns the validated limits active for this session.
func (s *InteractiveSession) Limits() InteractiveLimits { return s.limits }

// Done is closed when the session begins closing or has exited.
func (s *InteractiveSession) Done() <-chan struct{} { return s.done }

// WriteInput sends data to the session and resets the idle timer.
func (s *InteractiveSession) WriteInput(data []byte) error {
	s.mu.Lock()
	if s.closing {
		s.mu.Unlock()
		return ErrSessionClosed
	}
	s.bytesIn += uint64(len(data))
	s.lastActivity = s.manager.clk.Now().UTC()
	s.mu.Unlock()
	return s.handle.WriteInput(data)
}

// CloseInput signals end-of-input to the underlying session handle.
func (s *InteractiveSession) CloseInput() error {
	s.mu.Lock()
	closing := s.closing
	s.mu.Unlock()
	if closing {
		return ErrSessionClosed
	}
	return s.handle.CloseInput()
}

// Resize validates cols/rows (1..1000) and forwards the resize to the handle.
func (s *InteractiveSession) Resize(cols, rows int) error {
	if err := (InteractiveTerminal{Cols: cols, Rows: rows}).Validate(); err != nil {
		return err
	}
	s.mu.Lock()
	closing := s.closing
	s.mu.Unlock()
	if closing {
		return ErrSessionClosed
	}
	return s.handle.Resize(cols, rows)
}

// Signal validates sig is in the closed set and forwards it to the handle.
func (s *InteractiveSession) Signal(sig InteractiveSignal) error {
	if sig == InteractiveSignalUnspecified {
		return errors.New("interactive signal is unspecified")
	}
	if _, err := ParseInteractiveSignal(sig.String()); err != nil {
		return err
	}
	s.mu.Lock()
	closing := s.closing
	s.mu.Unlock()
	if closing {
		return ErrSessionClosed
	}
	return s.handle.Signal(sig)
}

// Close requests session termination for reason and waits until the relay and
// cleanup have finished. Idempotent: the first reason wins.
func (s *InteractiveSession) Close(reason InteractiveEndReason) error {
	err := s.beginClose(reason)
	<-s.exited
	return err
}

// Wait blocks until the session relay and cleanup have finished and returns
// its exit description.
func (s *InteractiveSession) Wait() InteractiveExit {
	<-s.exited
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.exit
}

func (s *InteractiveSession) beginClose(reason InteractiveEndReason) error {
	if reason == InteractiveEndUnspecified {
		reason = InteractiveEndClientClosed
	}
	s.mu.Lock()
	first := !s.closing
	if first {
		s.closing = true
		s.endReason = reason
		close(s.done)
	}
	s.mu.Unlock()

	if !first {
		return nil
	}
	s.cancelRun()
	return s.handle.Close(reason)
}

func (s *InteractiveSession) onIdleTimer() {
	s.mu.Lock()
	if s.closing {
		s.mu.Unlock()
		return
	}
	elapsed := s.manager.clk.Now().UTC().Sub(s.lastActivity)
	if elapsed < s.limits.IdleTimeout {
		remaining := s.limits.IdleTimeout - elapsed
		s.idleTimer = s.manager.clk.AfterFunc(remaining, s.onIdleTimer)
		s.mu.Unlock()
		return
	}
	s.mu.Unlock()
	// handle.Close MUST unblock handle.Wait without waiting for timers.
	if err := s.Close(InteractiveEndIdleTimeout); err != nil {
		logger().Warn("interactive session idle close failed",
			"code", "doctor-internal-defect",
			"session", s.id,
			"error", err)
	}
}

func (s *InteractiveSession) onAbsoluteTimer() {
	s.mu.Lock()
	if s.closing {
		s.mu.Unlock()
		return
	}
	s.mu.Unlock()
	if err := s.Close(InteractiveEndAbsoluteTimeout); err != nil {
		logger().Warn("interactive session absolute timeout close failed",
			"code", "doctor-internal-defect",
			"session", s.id,
			"error", err)
	}
}

func (s *InteractiveSession) watch() {
	defer s.manager.wg.Done()
	exit := s.handle.Wait()
	s.finalize(exit)
}

func (s *InteractiveSession) finalize(exit InteractiveExit) {
	s.finalizeOnce.Do(func() {
		s.mu.Lock()
		if !s.closing {
			s.closing = true
			close(s.done)
		}
		if s.endReason == InteractiveEndUnspecified {
			switch {
			case exit.Reason != InteractiveEndUnspecified:
				s.endReason = exit.Reason
			case exit.Signal != InteractiveSignalUnspecified:
				s.endReason = InteractiveEndSignaled
			case exit.Err != nil:
				s.endReason = InteractiveEndError
			default:
				s.endReason = InteractiveEndExited
			}
		}
		if s.endReason != InteractiveEndUnspecified {
			exit.Reason = s.endReason
		}
		s.exit = exit
		idleTimer := s.idleTimer
		absTimer := s.absTimer
		s.idleTimer = nil
		s.absTimer = nil
		bytesIn := s.bytesIn
		bytesOut := s.bytesOut
		endReason := s.endReason
		s.mu.Unlock()

		if idleTimer != nil {
			idleTimer.Stop()
		}
		if absTimer != nil {
			absTimer.Stop()
		}
		s.cancelRun()

		s.manager.mu.Lock()
		delete(s.manager.sessions, s.id)
		s.manager.mu.Unlock()

		duration := s.manager.clk.Now().UTC().Sub(s.startedAt)
		outcome := audit.OutcomeSuccess
		if endReason == InteractiveEndError {
			outcome = audit.OutcomeError
		}
		recordSessionAudit(
			s.dispatcher,
			s.ctx,
			s.surface,
			audit.ActionSessionEnd,
			formatSessionEndDetail(s.id, s.commandLine, endReason, exit, duration, bytesIn, bytesOut),
			outcome,
		)
		s.stopAccounting()
		close(s.exited)
	})
}

type sessionIO struct {
	session *InteractiveSession
}

func (io *sessionIO) WriteOutput(stream InteractiveStream, data []byte) error {
	if stream == InteractiveStreamUnspecified {
		return errors.New("interactive output stream is unspecified")
	}
	<-io.session.startGate
	s := io.session
	s.mu.Lock()
	if s.closing {
		s.mu.Unlock()
		return ErrSessionClosed
	}
	s.bytesOut += uint64(len(data))
	s.lastActivity = s.manager.clk.Now().UTC()
	out := s.output
	s.mu.Unlock()
	// refuse-by-default: guards SessionManager.Open -- callers that supply no output sink still advance activity timers and byte counts while discarding bytes.
	if out == nil {
		return nil
	}
	return out(stream, data)
}

func (io *sessionIO) Done() <-chan struct{} {
	return io.session.done
}

func (io *sessionIO) EndReason() InteractiveEndReason {
	io.session.mu.Lock()
	defer io.session.mu.Unlock()
	return io.session.endReason
}

func sessionSurface(ctx *CommandContext, override string) string {
	if override != "" {
		return override
	}
	if ctx != nil && ctx.Surface != "" {
		return ctx.Surface
	}
	return audit.CLI
}

func interactiveArgWords(words []string, prefix string) []string {
	prefixWords := len(strings.Fields(prefix))
	if prefixWords >= len(words) {
		return nil
	}
	return words[prefixWords:]
}

func validateInteractiveArgs(d *Dispatcher, prefix string, args []string) (command.ValidatedArgs, error) {
	if d != nil {
		if cmd, ok := d.commands[strings.ToLower(prefix)]; ok {
			return command.ValidateCommandArgs(cmd.Name, args, cmd.ArgDefs, nil)
		}
	}
	return command.ValidateModelArgs(prefix, args, nil)
}

func recordSessionAudit(d *Dispatcher, ctx *CommandContext, surface, action, detail, outcome string) {
	if d == nil {
		return
	}
	if d.audit == nil {
		return
	}
	if action == "" {
		return
	}
	entry := audit.Entry{
		Surface: surface,
		Action:  action,
		Detail:  detail,
		Outcome: outcome,
	}
	if ctx != nil {
		entry.Actor = ctx.Username
		entry.RemoteAddr = ctx.RemoteAddr
		entry.OpID = ctx.OpID()
	}
	if err := d.audit.Record(entry); err != nil {
		logger().Warn("session audit record failed",
			"code", "doctor-audit-record-failed",
			"action", action,
			"error", err)
	}
}

func formatSessionStartDetail(sessionID, commandLine string) string {
	var tb textbuf.Buffer
	tb.Str("session=").Str(sessionID)
	tb.Str(" command=").Str(config.DisplayCommand(commandLine))
	return tb.String()
}

func formatSessionEndDetail(
	sessionID, commandLine string,
	reason InteractiveEndReason,
	exit InteractiveExit,
	duration time.Duration,
	bytesIn, bytesOut uint64,
) string {
	var tb textbuf.Buffer
	tb.Str("session=").Str(sessionID)
	tb.Str(" command=").Str(config.DisplayCommand(commandLine))
	tb.Str(" reason=").Str(reason.String())
	if exit.Signal == InteractiveSignalUnspecified {
		tb.Str(" exit-status=").Int(int64(exit.ExitStatus))
	} else {
		tb.Str(" signal=").Str(exit.Signal.String())
	}
	tb.Str(" duration=").Str(duration.String())
	tb.Str(" bytes-in=").Uint(bytesIn)
	tb.Str(" bytes-out=").Uint(bytesOut)
	return tb.String()
}
