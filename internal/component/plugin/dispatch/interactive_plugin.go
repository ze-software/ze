// Design: docs/architecture/api/process-protocol.md -- interactive command session RPC messages
// Design: docs/architecture/api/commands.md -- a command that holds a session
// Related: interactive.go -- sibling interactive registry and SessionManager
// Related: ../server/interactive_plugin.go -- server engine-op wrappers for interactive-output and interactive-exit

package dispatch

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/component/command"
	plugipc "github.com/ze-software/ze/internal/component/plugin/ipc"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/core/audit"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// dynamicInteractiveEntry records one interactive command prefix declared at
// Stage 1 by a live plugin process.
type dynamicInteractiveEntry struct {
	pluginName string
	prefix     string
	oneShot    InteractiveOneShotForm
}

// pluginInteractiveState holds server-scoped dynamic interactive command
// declarations and active plugin-forwarded sessions.
// Safe for concurrent use.
type pluginInteractiveState struct {
	mu      sync.RWMutex
	dynamic map[string]dynamicInteractiveEntry
	active  map[string]*pluginInteractiveHandle
}

// RegisterPluginInteractiveProxy registers a static proxy for an interactive
// command served by pluginName so ze cli -c and surface parity checks see the
// command before Stage 1 completes, while Stage 1 restatement from the same
// plugin remains idempotent.
func RegisterPluginInteractiveProxy(pluginName, commandPrefix string, oneShot InteractiveOneShotForm) error {
	owner := strings.TrimSpace(pluginName)
	if owner == "" {
		return errors.New("interactive command plugin name is empty")
	}
	prefix := strings.TrimSpace(commandPrefix)
	if prefix == "" {
		return fmt.Errorf("plugin %q: interactive command prefix is empty", owner)
	}
	return registerInteractive(prefix, oneShot, prefix, owner, func(ctx context.Context, srv Runtime, req InteractiveRequest, ioSink InteractiveSessionIO) (InteractiveSessionHandle, error) {
		return OpenPluginInteractiveSession(ctx, srv, owner, prefix, &req, ioSink)
	})
}

// RegisterDynamicPluginInteractive registers commandPrefix for pluginName on
// this server's session manager. oneShot MUST be InteractiveOneShotBounded.
func (m *SessionManager) RegisterDynamicPluginInteractive(pluginName, commandPrefix string, oneShot InteractiveOneShotForm) error {
	if m == nil {
		return errors.New("session manager is nil")
	}
	owner := strings.TrimSpace(pluginName)
	if owner == "" {
		return errors.New("interactive command plugin name is empty")
	}
	prefix := strings.TrimSpace(commandPrefix)
	if prefix == "" {
		return fmt.Errorf("plugin %q: interactive command prefix is empty", owner)
	}
	if err := validateInteractiveOneShot(prefix, oneShot); err != nil {
		return err
	}

	key := strings.ToLower(prefix)

	interactiveHandlersMu.RLock()
	staticReg, staticExists := interactiveHandlers[key]
	interactiveHandlersMu.RUnlock()
	if staticExists {
		if staticReg.pluginName != "" && staticReg.pluginName == owner && staticReg.oneShot == oneShot {
			return nil
		}
		return fmt.Errorf("interactive command %q is already registered as a built-in", prefix)
	}

	m.plugin.mu.Lock()
	defer m.plugin.mu.Unlock()
	if m.plugin.dynamic == nil {
		m.plugin.dynamic = make(map[string]dynamicInteractiveEntry)
	}
	if existing, exists := m.plugin.dynamic[key]; exists {
		return fmt.Errorf("interactive command %q is already registered by plugin %q", prefix, existing.pluginName)
	}
	m.plugin.dynamic[key] = dynamicInteractiveEntry{
		pluginName: owner,
		prefix:     prefix,
		oneShot:    oneShot,
	}
	return nil
}

// RegisterPluginInteractiveCommands registers every interactive command in
// commands on m for pluginName, rolling back any earlier entries in commands
// if a later registration is refused.
func (m *SessionManager) RegisterPluginInteractiveCommands(pluginName string, commands []rpc.CommandDecl) error {
	if m == nil {
		return nil
	}
	var registered bool
	for i := range commands {
		decl := &commands[i]
		if !decl.Interactive {
			continue
		}
		if err := m.RegisterDynamicPluginInteractive(pluginName, decl.Name, InteractiveOneShotForm(decl.InteractiveOneShot)); err != nil {
			if registered {
				m.UnregisterDynamicPluginInteractive(pluginName)
			}
			return err
		}
		registered = true
	}
	return nil
}

// UnregisterDynamicPluginInteractive removes every dynamic interactive command
// registered by pluginName.
func (m *SessionManager) UnregisterDynamicPluginInteractive(pluginName string) {
	if m == nil {
		return
	}
	owner := strings.TrimSpace(pluginName)
	if owner == "" {
		return
	}
	m.plugin.mu.Lock()
	defer m.plugin.mu.Unlock()
	for key, entry := range m.plugin.dynamic {
		if entry.pluginName == owner {
			delete(m.plugin.dynamic, key)
		}
	}
}

// matchDynamicInteractive returns the longest dynamic interactive command
// registration matching commandPart on a word boundary.
func (m *SessionManager) matchDynamicInteractive(commandPart string) (dynamicInteractiveEntry, string) {
	if m == nil {
		return dynamicInteractiveEntry{}, ""
	}
	lower := strings.ToLower(strings.TrimSpace(commandPart))
	m.plugin.mu.RLock()
	defer m.plugin.mu.RUnlock()

	var bestKey string
	var bestEntry dynamicInteractiveEntry
	for candidate, entry := range m.plugin.dynamic {
		if matchesPrefix(lower, candidate) {
			if len(candidate) > len(bestKey) {
				bestKey = candidate
				bestEntry = entry
			}
		}
	}
	return bestEntry, bestKey
}

func (m *SessionManager) lookupDynamicInteractiveExact(prefix string) (dynamicInteractiveEntry, bool) {
	if m == nil {
		return dynamicInteractiveEntry{}, false
	}
	key := strings.ToLower(strings.TrimSpace(prefix))
	m.plugin.mu.RLock()
	entry, ok := m.plugin.dynamic[key]
	m.plugin.mu.RUnlock()
	return entry, ok
}

// IsInteractiveCommand reports whether the command part of input matches any
// static or dynamic Stage 1 interactive command registered on m.
func (m *SessionManager) IsInteractiveCommand(input string) bool {
	if m == nil {
		return IsInteractiveCommand(input)
	}
	input, _ = command.BareLine(input)
	commandPart := input
	if _, pipeAt, err := command.ScanExecution(input); err == nil && pipeAt >= 0 {
		commandPart = input[:pipeAt]
	}
	_, prefix := m.lookupInteractive("", commandPart)
	return prefix != ""
}

// LookupInteractiveInfo reports the matched prefix, one-shot form, and whether
// a handler is registered for commandPart.
func (m *SessionManager) LookupInteractiveInfo(matchedPrefix, commandPart string) (prefix string, oneShot InteractiveOneShotForm, hasHandler bool) {
	reg, matched := m.lookupInteractive(matchedPrefix, commandPart)
	return matched, reg.oneShot, reg.handler != nil
}

// HasActivePluginSession reports whether sessionID is still registered as an
// active plugin-hosted session on m.
func (m *SessionManager) HasActivePluginSession(sessionID string) bool {
	if m == nil {
		return false
	}
	m.plugin.mu.RLock()
	_, ok := m.plugin.active[sessionID]
	m.plugin.mu.RUnlock()
	return ok
}

func (m *SessionManager) lookupInteractive(matchedPrefix, commandPart string) (interactiveRegistration, string) {
	if reg, prefix := lookupInteractiveRegistration(matchedPrefix, commandPart); prefix != "" {
		return reg, prefix
	}
	var entry dynamicInteractiveEntry
	var key string
	if matchedPrefix == "" {
		entry, key = m.matchDynamicInteractive(commandPart)
		if key == "" {
			return interactiveRegistration{}, ""
		}
	} else {
		var ok bool
		entry, ok = m.lookupDynamicInteractiveExact(matchedPrefix)
		if !ok {
			return interactiveRegistration{}, ""
		}
		key = strings.ToLower(strings.TrimSpace(matchedPrefix))
	}
	pluginName := entry.pluginName
	pluginCmd := entry.prefix
	return interactiveRegistration{
		oneShot:       entry.oneShot,
		pluginCommand: pluginCmd,
		handler: func(ctx context.Context, srv Runtime, req InteractiveRequest, ioSink InteractiveSessionIO) (InteractiveSessionHandle, error) {
			return OpenPluginInteractiveSession(ctx, srv, pluginName, pluginCmd, &req, ioSink)
		},
	}, key
}

// EndPluginSessions terminates every active plugin-forwarded session owned by
// pluginName with InteractiveEndPluginStopped, unblocking Wait cleanly.
func (m *SessionManager) EndPluginSessions(pluginName string) {
	if m == nil {
		return
	}
	owner := strings.TrimSpace(pluginName)
	if owner == "" {
		return
	}
	m.plugin.mu.Lock()
	var ended []*pluginInteractiveHandle
	for id, handle := range m.plugin.active {
		if handle.pluginName == owner {
			ended = append(ended, handle)
			delete(m.plugin.active, id)
		}
	}
	m.plugin.mu.Unlock()

	if len(ended) == 0 {
		return
	}
	stopErr := fmt.Errorf("plugin %q stopped during interactive session", owner)
	for _, handle := range ended {
		handle.deliverExit(InteractiveExit{
			Reason: InteractiveEndPluginStopped,
			Err:    stopErr,
		})
	}
}

// HandlePluginOutput delivers one acknowledged output chunk from proc to the
// active plugin-hosted session identified by in.SessionID.
func (m *SessionManager) HandlePluginOutput(proc *process.Process, in rpc.InteractiveOutputInput) error {
	if err := in.Validate(); err != nil {
		return err
	}
	handle, err := m.lookupActivePluginSession(in.SessionID, proc)
	if err != nil {
		return err
	}
	stream, err := ParseInteractiveStream(in.Stream)
	if err != nil {
		return err
	}
	raw, err := rpc.DecodeInteractiveChunk(in.Data, false)
	if err != nil {
		return fmt.Errorf("interactive-output: %w", err)
	}
	if handle.ioSink == nil {
		return ErrSessionClosed
	}
	return handle.ioSink.WriteOutput(stream, raw)
}

// HandlePluginExit records session termination reported by proc for the active
// plugin-hosted session identified by in.SessionID.
func (m *SessionManager) HandlePluginExit(proc *process.Process, in rpc.InteractiveExitInput) error {
	if err := in.Validate(); err != nil {
		return err
	}
	handle, err := m.lookupActivePluginSession(in.SessionID, proc)
	if err != nil {
		return err
	}
	reason, err := ParseInteractiveEndReason(in.Reason)
	if err != nil {
		return err
	}
	exit := InteractiveExit{Reason: reason}
	if in.Signal != "" {
		sig, sigErr := ParseInteractiveSignal(in.Signal)
		if sigErr != nil {
			return sigErr
		}
		exit.Signal = sig
	}
	if in.ExitStatus != nil {
		exit.ExitStatus = *in.ExitStatus
	}
	handle.deliverExit(exit)
	m.removeActivePluginSession(in.SessionID, handle)
	return nil
}

func (m *SessionManager) registerActivePluginSession(handle *pluginInteractiveHandle) error {
	m.plugin.mu.Lock()
	defer m.plugin.mu.Unlock()
	if m.plugin.active == nil {
		m.plugin.active = make(map[string]*pluginInteractiveHandle)
	}
	if _, exists := m.plugin.active[handle.sessionID]; exists {
		return fmt.Errorf("interactive session %q is already active", handle.sessionID)
	}
	m.plugin.active[handle.sessionID] = handle
	return nil
}

func (m *SessionManager) removeActivePluginSession(sessionID string, target *pluginInteractiveHandle) {
	m.plugin.mu.Lock()
	if current, ok := m.plugin.active[sessionID]; ok && current == target {
		delete(m.plugin.active, sessionID)
	}
	m.plugin.mu.Unlock()
}

// lookupActivePluginSession fails closed unless proc matches the exact process
// generation that opened sessionID.
func (m *SessionManager) lookupActivePluginSession(sessionID string, proc *process.Process) (*pluginInteractiveHandle, error) {
	if m == nil {
		return nil, errors.New("session manager is nil")
	}
	if sessionID == "" {
		return nil, errors.New("interactive session-id is required")
	}
	if proc == nil {
		return nil, fmt.Errorf("interactive session %q has no calling plugin process", sessionID)
	}
	m.plugin.mu.RLock()
	handle, ok := m.plugin.active[sessionID]
	m.plugin.mu.RUnlock()
	if !ok {
		return nil, fmt.Errorf("unknown interactive session %q", sessionID)
	}
	if handle.proc != proc {
		return nil, fmt.Errorf("plugin %q does not own interactive session %q", proc.Name(), sessionID)
	}
	return handle, nil
}

// pluginInteractiveHandle implements InteractiveSessionHandle for a session
// hosted by an internal or external plugin process. Safe for concurrent use.
type pluginInteractiveHandle struct {
	manager    *SessionManager
	sessionID  string
	pluginName string
	proc       *process.Process
	conn       *plugipc.PluginConn
	bridge     *rpc.DirectBridge
	ioSink     InteractiveSessionIO
	limits     InteractiveLimits

	done      chan struct{}
	exitOnce  sync.Once
	closeOnce sync.Once

	mu   sync.Mutex
	exit InteractiveExit
}

func (h *pluginInteractiveHandle) Limits() InteractiveLimits {
	return h.limits
}

func (h *pluginInteractiveHandle) WriteInput(data []byte) error {
	if len(data) == 0 {
		return nil
	}
	for offset := 0; offset < len(data); offset += rpc.InteractiveChunkMaxBytes {
		end := min(offset+rpc.InteractiveChunkMaxBytes, len(data))
		encoded, err := rpc.EncodeInteractiveChunk(data[offset:end])
		if err != nil {
			return err
		}
		in := rpc.InteractiveInputInput{
			SessionID: h.sessionID,
			Data:      encoded,
		}
		if err := h.sendInput(in); err != nil {
			return err
		}
	}
	return nil
}

func (h *pluginInteractiveHandle) CloseInput() error {
	return h.sendInput(rpc.InteractiveInputInput{
		SessionID: h.sessionID,
		EOF:       true,
	})
}

func (h *pluginInteractiveHandle) Resize(cols, rows int) error {
	in := rpc.InteractiveResizeInput{
		SessionID: h.sessionID,
		Cols:      cols,
		Rows:      rows,
	}
	ctx, cancel := context.WithTimeout(context.Background(), DefaultCommandTimeout)
	defer cancel()
	if h.bridge != nil && h.bridge.HasInteractiveResize() {
		return h.bridge.InteractiveResize(ctx, in)
	}
	if h.conn == nil {
		return ErrPluginProcessNotRunning
	}
	_, err := h.conn.CallRPC(ctx, rpc.MethodInteractiveResize, in)
	return err
}

func (h *pluginInteractiveHandle) Signal(sig InteractiveSignal) error {
	in := rpc.InteractiveSignalInput{
		SessionID: h.sessionID,
		Signal:    sig.String(),
	}
	ctx, cancel := context.WithTimeout(context.Background(), DefaultCommandTimeout)
	defer cancel()
	if h.bridge != nil && h.bridge.HasInteractiveSignal() {
		return h.bridge.InteractiveSignal(ctx, in)
	}
	if h.conn == nil {
		return ErrPluginProcessNotRunning
	}
	_, err := h.conn.CallRPC(ctx, rpc.MethodInteractiveSignal, in)
	return err
}

func (h *pluginInteractiveHandle) Close(reason InteractiveEndReason) error {
	if reason == InteractiveEndUnspecified {
		reason = InteractiveEndClientClosed
	}
	var closeErr error
	h.closeOnce.Do(func() {
		in := rpc.InteractiveCloseInput{
			SessionID: h.sessionID,
			Reason:    reason.String(),
		}
		// Use a fresh bounded context because SessionManager.beginClose cancels
		// runCtx before invoking handle.Close.
		ctx, cancel := context.WithTimeout(context.Background(), DefaultCommandTimeout)
		defer cancel()
		switch {
		case h.bridge != nil && h.bridge.HasInteractiveClose():
			closeErr = h.bridge.InteractiveClose(ctx, in)
		case h.conn != nil:
			_, closeErr = h.conn.CallRPC(ctx, rpc.MethodInteractiveClose, in)
		default:
			closeErr = ErrPluginProcessNotRunning
		}
		if closeErr != nil {
			h.deliverExit(InteractiveExit{
				Reason: reason,
				Err:    closeErr,
			})
		}
	})
	return closeErr
}

func (h *pluginInteractiveHandle) Wait() InteractiveExit {
	<-h.done
	if h.manager != nil {
		h.manager.removeActivePluginSession(h.sessionID, h)
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.exit
}

func (h *pluginInteractiveHandle) sendInput(in rpc.InteractiveInputInput) error {
	ctx, cancel := context.WithTimeout(context.Background(), DefaultCommandTimeout)
	defer cancel()
	if h.bridge != nil && h.bridge.HasInteractiveInput() {
		return h.bridge.InteractiveInput(ctx, in)
	}
	if h.conn == nil {
		return ErrPluginProcessNotRunning
	}
	_, err := h.conn.CallRPC(ctx, rpc.MethodInteractiveInput, in)
	return err
}

func (h *pluginInteractiveHandle) deliverExit(exit InteractiveExit) {
	h.exitOnce.Do(func() {
		h.mu.Lock()
		h.exit = exit
		h.mu.Unlock()
		close(h.done)
	})
}

func lookupPluginProcessForInteractive(srv Runtime, pluginName, pluginCmd string) *process.Process {
	if srv == nil {
		return nil
	}
	if pm := srv.ProcessManager(); pm != nil && pluginName != "" {
		if proc := pm.Get(pluginName); proc != nil {
			return proc
		}
	}
	if d := srv.Dispatcher(); d != nil && pluginCmd != "" {
		if cmd := d.Registry().Lookup(pluginCmd); cmd != nil {
			return cmd.Process
		}
	}
	return nil
}

// RegisterActivePluginSession registers a pre-wired plugin interactive handle
// on m and returns it for callers driving transport-level interactive tests.
func (m *SessionManager) RegisterActivePluginSession(
	sessionID string,
	proc *process.Process,
	bridge *rpc.DirectBridge,
	ioSink InteractiveSessionIO,
	limits InteractiveLimits,
) (InteractiveSessionHandle, error) {
	var pluginName string
	if proc != nil {
		pluginName = proc.Name()
	}
	handle := &pluginInteractiveHandle{
		manager:    m,
		sessionID:  sessionID,
		pluginName: pluginName,
		proc:       proc,
		bridge:     bridge,
		ioSink:     ioSink,
		limits:     limits,
		done:       make(chan struct{}),
	}
	if err := m.registerActivePluginSession(handle); err != nil {
		return nil, err
	}
	return handle, nil
}

// OpenPluginInteractiveSession opens an interactive session hosted by pluginName.
func OpenPluginInteractiveSession(
	ctx context.Context,
	srv Runtime,
	pluginName, pluginCmd string,
	req *InteractiveRequest,
	ioSink InteractiveSessionIO,
) (InteractiveSessionHandle, error) {
	proc := lookupPluginProcessForInteractive(srv, pluginName, pluginCmd)
	if proc == nil {
		var what textbuf.Buffer
		what.Str("plugin ").Quoted(pluginName).Str(" is not running")
		var why textbuf.Buffer
		why.Str("interactive command ").Quoted(pluginCmd).Str(" cannot open a session without its owning plugin process")
		return nil, opererr.New(
			what.String(),
			why.String(),
			"check plugin status with show plugin status and restart or enable the plugin",
		)
	}

	bridge := proc.Bridge()
	conn := proc.Conn()
	useBridge := bridge != nil && bridge.HasInteractiveOpen()
	if !useBridge && conn == nil {
		var what textbuf.Buffer
		what.Str("plugin ").Quoted(pluginName).Str(" has no active transport")
		var why textbuf.Buffer
		why.Str("interactive command ").Quoted(pluginCmd).Str(" cannot reach its owning plugin process")
		return nil, opererr.New(
			what.String(),
			why.String(),
			"check plugin status with show plugin status and restart the plugin",
		)
	}

	sessions := srv.Sessions()
	if sessions == nil {
		return nil, errors.New("server session manager is nil")
	}

	owner := proc.Name()
	if owner == "" {
		owner = pluginName
	}
	handle := &pluginInteractiveHandle{
		manager:    sessions,
		sessionID:  req.SessionID,
		pluginName: owner,
		proc:       proc,
		conn:       conn,
		bridge:     bridge,
		ioSink:     ioSink,
		done:       make(chan struct{}),
	}

	// Register before calling interactive-open so early interactive-output or
	// interactive-exit frames sent before the open ack returns find the session.
	if err := sessions.registerActivePluginSession(handle); err != nil {
		return nil, err
	}

	caller := req.Username
	if caller == "" {
		caller = "local"
	}
	surface := req.Surface
	if surface == "" {
		surface = audit.CLI
	}
	openIn := rpc.InteractiveOpenInput{
		SessionID:     req.SessionID,
		Command:       pluginCmd,
		Args:          interactiveOpenArgs(req, pluginCmd),
		Caller:        caller,
		Surface:       surface,
		RemoteAddress: req.RemoteAddr,
		Instance:      req.Instance,
	}
	if req.Terminal != nil {
		openIn.Terminal = &rpc.InteractiveTerminalDecl{
			Term: req.Terminal.Term,
			Cols: req.Terminal.Cols,
			Rows: req.Terminal.Rows,
		}
	}

	out, err := callInteractiveOpen(ctx, useBridge, bridge, conn, openIn)
	if err != nil {
		sessions.removeActivePluginSession(req.SessionID, handle)
		return nil, err
	}
	if err := out.Validate(); err != nil {
		sessions.removeActivePluginSession(req.SessionID, handle)
		return nil, err
	}
	handle.limits = InteractiveLimits{
		IdleTimeout:     time.Duration(out.IdleTimeoutSeconds) * time.Second,
		AbsoluteTimeout: time.Duration(out.AbsoluteTimeoutSeconds) * time.Second,
	}
	return handle, nil
}

// interactiveOpenArgs preserves full keyword-value pairs (including inline
// selectors extracted by matchCommandTokens before ValidateCommandArgs runs)
// by rescanning req.CommandLine when present, falling back to req.Args.Tokens()
// for direct callers that populate only req.Args.
func interactiveOpenArgs(req *InteractiveRequest, pluginCmd string) []string {
	if req.CommandLine != "" {
		if tokens, _, err := command.ScanExecution(req.CommandLine); err == nil {
			tokens, _ = command.SplitInstance(tokens)
			return interactiveArgWords(tokens, pluginCmd)
		}
	}
	return req.Args.Tokens()
}

func callInteractiveOpen(
	ctx context.Context,
	useBridge bool,
	bridge *rpc.DirectBridge,
	conn *plugipc.PluginConn,
	in rpc.InteractiveOpenInput,
) (*rpc.InteractiveOpenOutput, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	callCtx, cancel := context.WithTimeout(ctx, DefaultCommandTimeout)
	defer cancel()

	if useBridge {
		out, err := bridge.InteractiveOpen(callCtx, in)
		if err != nil {
			return nil, err
		}
		if out == nil {
			return nil, errors.New("interactive-open returned no limits")
		}
		return out, nil
	}

	raw, err := conn.CallRPC(callCtx, rpc.MethodInteractiveOpen, in)
	if err != nil {
		return nil, err
	}
	var out rpc.InteractiveOpenOutput
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("decode interactive-open output: %w", err)
	}
	return &out, nil
}
