// Design: docs/architecture/api/process-protocol.md — plugin process management
// Related: startup_driver.go — shared 5-stage handshake driver (hubStartupSink)
// Related: ../acceptor.go — NewHubAcceptor, the shared TLS acceptor the hub injects here

package server

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"strings"
	"sync"
	"sync/atomic"

	plugin "github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/dispatch"
	pluginipc "github.com/ze-software/ze/internal/component/plugin/ipc"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/component/plugin/stage1"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

var (
	_ dispatch.SubsystemRouter = (*SubsystemManager)(nil)
	_ dispatch.SubsystemTarget = (*SubsystemHandler)(nil)
)

var errSubsystemConnectionClosedBeforeProtocol = errors.New("subsystem connection closed before protocol")

// frozenSubsystems holds an immutable snapshot of the SubsystemManager's
// handler map and maxTokens bound. Created by Freeze() after startup, used by
// Get(), FindHandler(), hasCommandPath(), and maxCommandTokens() on the hot
// path to avoid RLock.
type frozenSubsystems struct {
	handlers  map[string]*SubsystemHandler
	maxTokens int
}

// ErrSubsystemNotRunning is returned when a command targets a non-running subsystem.
var ErrSubsystemNotRunning = errors.New("subsystem not running")

// ErrSubsystemConnectionClosed is returned when the subsystem's connection is no longer available.
var ErrSubsystemConnectionClosed = errors.New("subsystem connection closed")

// SubsystemConfig describes a forked subsystem process.
type SubsystemConfig struct {
	Name       string   // Subsystem name (cache, route, session)
	Binary     string   // Path to binary or full command
	Commands   []string // Commands this subsystem handles (for pre-registration)
	ConfigPath string   // Config file path (passed to child process)
}

// SubsystemHandler wraps a forked process that handles a subset of commands.
// It spawns the subprocess, completes the 5-stage protocol, and routes
// commands to it via pipes.
//
// A subsystem is ALWAYS an external fork (Start builds a PluginConfig with no
// Internal flag), so Start requires a TLS acceptor for the child's connect-back.
// Callers MUST call SetAcceptor before Start; SubsystemManager does this for
// every handler it owns.
type SubsystemHandler struct {
	config   SubsystemConfig
	proc     *process.Process
	acceptor *pluginipc.PluginAcceptor // TLS connect-back listener; MUST be set before Start
	commands []string                  // Owned pre-registration list, replaced by the Stage-1 declaration.
	schemas  []plugin.PluginSchemaDecl // YANG modules declared during Stage 1
	mu       sync.RWMutex
}

// NewSubsystemHandler creates a handler backed by a forked process.
//
// The returned handler has no TLS acceptor: the caller MUST call SetAcceptor
// before Start, or Start fails closed. Prefer SubsystemManager.NewHandler,
// which injects the manager's acceptor.
func NewSubsystemHandler(config SubsystemConfig) *SubsystemHandler {
	return &SubsystemHandler{
		config:   config,
		commands: append([]string(nil), config.Commands...),
	}
}

// SetAcceptor sets the TLS acceptor the forked subsystem connects back to.
// MUST be called before Start.
func (h *SubsystemHandler) SetAcceptor(a *pluginipc.PluginAcceptor) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.acceptor = a
}

// Name returns the subsystem name.
func (h *SubsystemHandler) Name() string {
	return h.config.Name
}

// Commands returns the commands this subsystem handles.
func (h *SubsystemHandler) Commands() []string {
	h.mu.RLock()
	defer h.mu.RUnlock()
	result := make([]string, len(h.commands))
	copy(result, h.commands)
	return result
}

// Schemas returns the YANG modules declared by this subsystem, none when it
// declared none. The slice is shared and MUST NOT be written.
func (h *SubsystemHandler) Schemas() []plugin.PluginSchemaDecl {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.schemas
}

// Start spawns the subsystem process and completes the 5-stage protocol.
func (h *SubsystemHandler) Start(ctx context.Context) error {
	h.mu.Lock()
	defer h.mu.Unlock()

	// Fail closed: a subsystem is always an external fork, and an external
	// plugin with no acceptor has nowhere to connect back to. Refuse here, where
	// the subsystem is still nameable, rather than letting the process layer
	// report a bare plugin name (ai/rules/evidence.md).
	//
	// The wording is operator-facing on purpose: this error reaches the console
	// through cmd/ze/hub/main.go, and a reader there cannot act on Go symbols.
	// For maintainers: the owner must build one with plugin.NewHubAcceptor and
	// install it via SubsystemManager.SetAcceptor before any Start. The
	// "no TLS acceptor configured" phrase is deliberately shared with
	// process.startExternal so one log/test needle catches either layer.
	if h.acceptor == nil {
		return fmt.Errorf("start subsystem %s: no TLS acceptor configured; "+
			"the hub did not open the plugin connect-back listener before forking -- "+
			"this is an internal wiring fault, not a config error; "+
			"restart ze and report it with the config that triggered it", h.config.Name)
	}

	// Build command:
	// - If Binary contains spaces (full command), use as-is
	// - Otherwise, add --mode=<name>
	var tb textbuf.Buffer
	tb.Str(h.config.Binary)
	if !strings.Contains(h.config.Binary, " ") {
		tb.Str(" --mode=").Str(h.config.Name)
	}

	// Append config path if provided
	if h.config.ConfigPath != "" {
		tb.Str(" --config ").Str(h.config.ConfigPath)
	}
	cmd := tb.String()

	// Create process config
	procConfig := plugin.PluginConfig{
		Name: tb.Reset().Str("subsystem-").Str(h.config.Name).String(),
		Run:  cmd,
	}

	h.proc = process.NewProcess(procConfig)
	h.proc.SetAcceptor(h.acceptor)
	if err := h.proc.StartWithContext(ctx); err != nil {
		return fmt.Errorf("start subsystem %s: %w", h.config.Name, err)
	}

	// Each real protocol stage has a bounded wait. Configuration and a declared
	// initializer each receive their accepted allowance within the caller's
	// context, rather than sharing an unrelated total handshake deadline.
	if err := h.completeProtocol(ctx); err != nil {
		h.proc.Stop()
		return fmt.Errorf("subsystem %s protocol: %w", h.config.Name, err)
	}

	return nil
}

// completeProtocol runs the shared 5-stage startup protocol with the subsystem
// process. It initializes the connection, then drives runStartupHandshake with a
// hubStartupSink that harvests the plugin's declared commands and schema,
// delivers nil config and nil registry, and runs with no barrier.
func (h *SubsystemHandler) completeProtocol(ctx context.Context) error {
	// Publish the connection to the subsystem handshake.
	if err := h.proc.InitConns(); err != nil {
		return fmt.Errorf("init connections: %w", err)
	}
	if h.proc.Conn() == nil {
		return errSubsystemConnectionClosedBeforeProtocol
	}
	return runStartupHandshake(ctx, &hubStartupSink{h: h})
}

// hubStartupSink is the minimal startup sink for forked hub subsystems. The hub
// orchestrator has no reactor, capability injector, dispatcher command registry
// or config tree, so it only harvests the plugin's declared commands (for command
// routing via FindHandler) and YANG schema (for RegisterSchemas), delivers nil
// config and nil registry, and runs a single connection with no barrier.
type hubStartupSink struct {
	h *SubsystemHandler
}

func (hs *hubStartupSink) conn() *pluginipc.PluginConn { return hs.h.proc.Conn() }

func (hs *hubStartupSink) pluginName() string { return hs.h.config.Name }

// registrationName is the subsystem's own name: a subsystem block carries no
// `use` alias, so the name it runs under is the name it declares under.
func (hs *hubStartupSink) registrationName() string { return hs.h.config.Name }

// onRegistration harvests the declared commands and YANG schema into the
// handler-local fields that FindHandler and RegisterSchemas read.
func (hs *hubStartupSink) onRegistration(input *rpc.DeclareRegistrationInput) error {
	h := hs.h
	if err := h.proc.AdmitTerminalCleanup(input.ExitConfirmsCleanup); err != nil {
		return err
	}
	// Stage 1 replaces the provisional command list with what this child
	// actually declares, including an empty declaration. Start holds h.mu.
	h.commands = h.commands[:0]
	for i := range input.Commands {
		cmd := &input.Commands[i]
		h.commands = append(h.commands, cmd.Name)
	}
	for i := range input.Schemas {
		schema := &input.Schemas[i]
		h.schemas = append(h.schemas, plugin.PluginSchemaDecl{
			Yang:      schema.YANGText,
			Module:    schema.Module,
			Namespace: schema.Namespace,
			Handlers:  schema.Handlers,
		})
	}
	return nil
}

// deliverConfig delivers nil config: the hub has no config tree to share.
func (hs *hubStartupSink) deliverConfig(ctx context.Context) error {
	if err := hs.h.proc.Conn().SendConfigure(ctx, nil, nil, nil, nil); err != nil {
		return fmt.Errorf("stage 2 configure: %w", err)
	}
	return nil
}

// onCapabilities accepts Stage 3 and keeps nothing from it. The BGP capability
// declarations are dropped, because the hub has no capability injector to give
// them to, and the message names no wire shape: one answer has one encoding, so
// the hub reads this subsystem's command answers as a head, its records and a
// terminator whatever the subsystem declared (SendExecuteCommand,
// internal/component/plugin/ipc/rpc.go).
func (hs *hubStartupSink) onCapabilities(*rpc.DeclareCapabilitiesInput) error {
	return nil
}

// deliverRegistry delivers nil registry: the hub has no command registry to share.
func (hs *hubStartupSink) deliverRegistry(ctx context.Context) error {
	if err := hs.h.proc.Conn().SendShareRegistry(ctx, nil); err != nil {
		return fmt.Errorf("stage 4 share-registry: %w", err)
	}
	return nil
}

// onReady, onRunning, and publishTransport are no-ops: the hub registers no
// subscriptions, wires no bridge, and signals no reactor.
func (hs *hubStartupSink) onReady(*rpc.ReadyInput) error { return nil }
func (hs *hubStartupSink) onRunning()                    {}

// readyParamsRefused records the unparsable ready parameters on the
// subsystem's process, as the engine sink does.
func (hs *hubStartupSink) readyParamsRefused(err error) {
	hs.h.proc.RecordSubscriptionDrop(process.SubscriptionDrop{
		Cause: process.SubscriptionDropReadyParamsUnparsable, Detail: err.Error(),
	})
}
func (hs *hubStartupSink) publishTransport(*pluginipc.PluginConn, *rpc.ReadyInput) {}

// transition is an unconditional success: the hub runs one connection at a time
// with no barrier.
func (hs *hubStartupSink) transition(_, _ plugin.PluginStage) bool { return true }

// replayResultVersion is zero: the hub does not serve update-route.
func (hs *hubStartupSink) replayResultVersion() int { return 0 }

// Signal sends an OS signal to the subsystem's external process.
// Returns an error if the process is not running or is internal (goroutine).
func (h *SubsystemHandler) Signal(sig os.Signal) error {
	h.mu.RLock()
	defer h.mu.RUnlock()

	if h.proc == nil || !h.proc.Running() {
		return fmt.Errorf("subsystem %s: not running", h.config.Name)
	}
	if h.proc.Cmd() == nil || h.proc.Cmd().Process == nil {
		return fmt.Errorf("subsystem %s: internal plugin, cannot signal", h.config.Name)
	}
	return h.proc.Cmd().Process.Signal(sig)
}

// Stop terminates the subsystem process.
func (h *SubsystemHandler) Stop() {
	h.mu.Lock()
	defer h.mu.Unlock()

	if h.proc != nil {
		h.proc.SendShutdown()
		h.proc.Stop()
	}
}

// Running returns true if the subsystem process is running.
func (h *SubsystemHandler) Running() bool {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.proc != nil && h.proc.Running()
}

// Handle sends a command to the subsystem via RPC and returns the response.
// pipe is the command's declared pipe operations (ExecuteCommandInput.Pipe),
// nil when the line declared none.
func (h *SubsystemHandler) Handle(ctx context.Context, command string, pipe []rpc.PipeOperation) (*plugin.Response, error) {
	h.mu.RLock()
	proc := h.proc
	h.mu.RUnlock()

	if proc == nil || !proc.Running() {
		return nil, ErrSubsystemNotRunning
	}

	// Send command via RPC execute-command
	conn := proc.Conn()
	if conn == nil {
		return nil, ErrSubsystemConnectionClosed
	}
	input := &rpc.ExecuteCommandInput{Command: command, Pipe: pipe}
	out, err := conn.SendExecuteCommand(ctx, input)
	if err != nil {
		return &plugin.Response{Status: plugin.StatusError, Error: err.Error()}, err
	}
	if out.Status == plugin.StatusError {
		return &plugin.Response{Status: plugin.StatusError, Error: string(out.Data)}, nil
	}
	return &plugin.Response{Status: out.Status, Data: plugin.RawJSON(out.Data)}, nil
}

// SubsystemManager manages multiple subsystem handlers.
type SubsystemManager struct {
	handlers map[string]*SubsystemHandler

	// acceptor is the TLS connect-back listener every forked subsystem shares.
	// The owner (hub Orchestrator) creates it with plugin.NewHubAcceptor and
	// installs it via SetAcceptor; the manager only hands it to handlers.
	acceptor *pluginipc.PluginAcceptor

	// frozen holds an immutable snapshot for lock-free Get/FindHandler after startup.
	// nil before Freeze() is called.
	frozen atomic.Pointer[frozenSubsystems]

	mu sync.RWMutex
}

// NewSubsystemManager creates a new subsystem manager.
func NewSubsystemManager() *SubsystemManager {
	return &SubsystemManager{
		handlers: make(map[string]*SubsystemHandler),
	}
}

// SetAcceptor installs the TLS acceptor every forked subsystem connects back
// to, and back-fills handlers registered before it existed (the orchestrator
// registers subsystems at construction but can only bind a listener at Start).
// MUST be called before any handler is started.
//
// The manager does NOT own the acceptor's lifecycle: the caller that created it
// MUST Stop it.
func (m *SubsystemManager) SetAcceptor(a *pluginipc.PluginAcceptor) {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.acceptor = a
	for _, handler := range m.handlers {
		handler.SetAcceptor(a)
	}
}

// NewHandler builds a handler already wired to the manager's acceptor, for
// callers that must start a replacement before publishing it (hub reload).
// Use this rather than the bare NewSubsystemHandler, which leaves the handler
// with no acceptor and therefore unable to start.
func (m *SubsystemManager) NewHandler(config SubsystemConfig) *SubsystemHandler {
	m.mu.RLock()
	acceptor := m.acceptor
	m.mu.RUnlock()

	handler := NewSubsystemHandler(config)
	handler.SetAcceptor(acceptor)
	return handler
}

// Register adds a subsystem configuration.
func (m *SubsystemManager) Register(config SubsystemConfig) {
	m.mu.Lock()
	defer m.mu.Unlock()
	handler := NewSubsystemHandler(config)
	handler.SetAcceptor(m.acceptor)
	m.handlers[config.Name] = handler
	m.publishFrozenLocked(false)
}

// Replace swaps in an already-constructed handler and stops the previous one
// after publishing the replacement. Used by reload paths that pre-start a
// replacement before disrupting the old subsystem.
func (m *SubsystemManager) Replace(name string, handler *SubsystemHandler) {
	m.mu.Lock()
	old := m.handlers[name]
	m.handlers[name] = handler
	m.publishFrozenLocked(false)
	m.mu.Unlock()

	if old != nil {
		old.Stop()
	}
}

// StartAll starts all registered subsystems.
func (m *SubsystemManager) StartAll(ctx context.Context) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	for name, handler := range m.handlers {
		if err := handler.Start(ctx); err != nil {
			// Stop already started handlers
			for _, h := range m.handlers {
				if h.Running() {
					h.Stop()
				}
			}
			m.publishFrozenLocked(false)
			return fmt.Errorf("start subsystem %s: %w", name, err)
		}
	}
	m.publishFrozenLocked(false)
	return nil
}

// StopAll stops all subsystems.
func (m *SubsystemManager) StopAll() {
	m.mu.Lock()
	defer m.mu.Unlock()

	for _, handler := range m.handlers {
		handler.Stop()
	}
}

// Freeze creates an immutable snapshot of the handler map.
// After Freeze(), Get and FindHandler use atomic.Load instead of RLock.
// MUST be called after all Register calls complete (after startup barrier).
// Safe to call multiple times (each call overwrites the previous snapshot).
func (m *SubsystemManager) Freeze() {
	m.mu.RLock()
	defer m.mu.RUnlock()

	m.publishFrozenLocked(true)
}

func (m *SubsystemManager) publishFrozenLocked(force bool) {
	if !force && m.frozen.Load() == nil {
		return
	}
	snap := &frozenSubsystems{
		handlers:  make(map[string]*SubsystemHandler, len(m.handlers)),
		maxTokens: handlersMaxTokens(m.handlers),
	}
	maps.Copy(snap.handlers, m.handlers)

	m.frozen.Store(snap)
}

// Get returns a subsystem handler by name.
// After Freeze(), uses lock-free atomic.Load on the frozen snapshot.
func (m *SubsystemManager) Get(name string) *SubsystemHandler {
	if snap := m.frozen.Load(); snap != nil {
		return snap.handlers[name]
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.handlers[name]
}

// Unregister stops and removes a subsystem by name.
// No-op if the name is not registered.
// If frozen, publishes a new snapshot reflecting the removal.
func (m *SubsystemManager) Unregister(name string) {
	m.mu.Lock()
	defer m.mu.Unlock()

	handler, ok := m.handlers[name]
	if !ok {
		return
	}
	handler.Stop()
	delete(m.handlers, name)

	m.publishFrozenLocked(false)
}

// Names returns the names of all registered subsystems.
func (m *SubsystemManager) Names() []string {
	m.mu.RLock()
	defer m.mu.RUnlock()

	names := make([]string, 0, len(m.handlers))
	for name := range m.handlers {
		names = append(names, name)
	}
	return names
}

// FindHandler returns the handler for a given command, or nil if not found.
// After Freeze(), uses lock-free atomic.Load on the frozen snapshot.
func (m *SubsystemManager) FindHandler(command string) *SubsystemHandler {
	if snap := m.frozen.Load(); snap != nil {
		return findHandlerByCommand(snap.handlers, command)
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	return findHandlerByCommand(m.handlers, command)
}

// FindSubsystemHandler implements dispatch.SubsystemRouter. It returns a true
// nil interface when no subsystem handles command.
func (m *SubsystemManager) FindSubsystemHandler(command string) dispatch.SubsystemTarget {
	h := m.FindHandler(command)
	if h == nil {
		return nil
	}
	return h
}

// MaxCommandTokens implements dispatch.SubsystemRouter.
func (m *SubsystemManager) MaxCommandTokens() int {
	return m.maxCommandTokens()
}

// HasCommandPath implements dispatch.SubsystemRouter.
func (m *SubsystemManager) HasCommandPath(path string) bool {
	return m.hasCommandPath(path)
}

// maxCommandTokens returns the maximum token count among all commands declared
// by registered subsystems. After Freeze(), uses lock-free atomic.Load on the
// frozen snapshot. Before Freeze(), computes directly under RLock without
// allocating so tests that populate handlers directly still see an accurate
// bound. Safe for concurrent use.
func (m *SubsystemManager) maxCommandTokens() int {
	if snap := m.frozen.Load(); snap != nil {
		return snap.maxTokens
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	if len(m.handlers) == 0 {
		return 0
	}
	return handlersMaxTokens(m.handlers)
}

// handlersMaxTokens returns the maximum token count across all subsystem
// handlers without allocating.
func handlersMaxTokens(handlers map[string]*SubsystemHandler) int {
	maxTok := 0
	for _, handler := range handlers {
		if n := handler.maxCommandTokens(); n > maxTok {
			maxTok = n
		}
	}
	return maxTok
}

// maxCommandTokens returns the maximum token count among the commands this
// subsystem declares without allocating. Safe for concurrent use.
func (h *SubsystemHandler) maxCommandTokens() int {
	h.mu.RLock()
	defer h.mu.RUnlock()
	maxTok := 0
	for _, cmd := range h.commands {
		if n := dispatch.CommandTokenCount(cmd); n > maxTok {
			maxTok = n
		}
	}
	return maxTok
}

// hasCommandPath reports whether a subsystem declares path as one of its
// commands. It answers the dispatch guard in matchBuiltinTokens.
//
// The comparison is exact, where FindHandler matches a prefix. A prefix answer
// would make the guard refuse a parent command for a child nobody registered.
func (m *SubsystemManager) hasCommandPath(path string) bool {
	if snap := m.frozen.Load(); snap != nil {
		return handlersDeclareCommand(snap.handlers, path)
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	return handlersDeclareCommand(m.handlers, path)
}

// handlersDeclareCommand reports whether any handler declares path exactly.
func handlersDeclareCommand(handlers map[string]*SubsystemHandler, path string) bool {
	for _, handler := range handlers {
		if handler.declaresCommand(path) {
			return true
		}
	}
	return false
}

// declaresCommand reports whether this subsystem declares command exactly.
// It reads the slice under the lock instead of copying it through Commands().
// The dispatch guard asks this on every command that leaves tokens over.
func (h *SubsystemHandler) declaresCommand(command string) bool {
	h.mu.RLock()
	defer h.mu.RUnlock()
	for _, cmd := range h.commands {
		if strings.EqualFold(cmd, command) {
			return true
		}
	}
	return false
}

// findHandlerByCommand performs command prefix match on a handler map.
func findHandlerByCommand(handlers map[string]*SubsystemHandler, command string) *SubsystemHandler {
	for _, handler := range handlers {
		if handler.matchCommand(command) != "" {
			return handler
		}
	}
	return nil
}

// MatchCommand implements dispatch.SubsystemTarget.
func (h *SubsystemHandler) MatchCommand(input string) string {
	return h.matchCommand(input)
}

// matchCommand answers the longest command this subsystem declares that
// prefixes input on a word boundary, lowercased as the model keys it, and ""
// when none matches: input then names no command of this subsystem. The words
// after it are read with wordsAfterCommand.
func (h *SubsystemHandler) matchCommand(input string) string {
	lower := strings.ToLower(strings.TrimSpace(input))
	path := ""
	for _, cmd := range h.Commands() {
		key := strings.ToLower(strings.TrimSpace(cmd))
		if len(key) <= len(path) {
			continue
		}
		if lower == key {
			path = key
			continue
		}
		if strings.HasPrefix(lower, key+" ") {
			path = key
		}
		if strings.HasPrefix(lower, key+"\t") {
			path = key
		}
	}
	return path
}

// allCommands returns all commands from all subsystems.
func (m *SubsystemManager) allCommands() []string {
	m.mu.RLock()
	defer m.mu.RUnlock()

	// Collect per-handler command slices first (thread-safe via handler.Commands()).
	perHandler := make([][]string, 0, len(m.handlers))
	total := 0
	for _, handler := range m.handlers {
		cmds := handler.Commands()
		perHandler = append(perHandler, cmds)
		total += len(cmds)
	}

	commands := make([]string, 0, total)
	for _, cmds := range perHandler {
		commands = append(commands, cmds...)
	}
	return commands
}

// AllSchemas returns all schemas from all subsystems.
func (m *SubsystemManager) AllSchemas() []*stage1.Schema {
	m.mu.RLock()
	defer m.mu.RUnlock()

	var schemas []*stage1.Schema
	for _, handler := range m.handlers {
		for _, s := range handler.Schemas() {
			priority := s.Priority
			if priority == 0 {
				priority = 1000 // Default priority
			}
			schemas = append(schemas, &stage1.Schema{
				Module:    s.Module,
				Namespace: s.Namespace,
				Yang:      s.Yang,
				Handlers:  s.Handlers,
				Plugin:    handler.Name(),
				Priority:  priority,
			})
		}
	}
	return schemas
}

// RegisterSchemas registers all subsystem schemas with the given registry.
func (m *SubsystemManager) RegisterSchemas(registry *stage1.SchemaRegistry) error {
	schemas := m.AllSchemas()
	for _, s := range schemas {
		if err := registry.Register(s); err != nil {
			return err
		}
	}
	return nil
}
