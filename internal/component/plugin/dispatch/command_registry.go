// Design: docs/architecture/api/process-protocol.md — plugin process management

package dispatch

import (
	"maps"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/component/plugin/stage1"
)

// frozenCommands holds an immutable snapshot of the CommandRegistry's command
// maps and maxTokens bound. Created by Freeze() after startup, used by
// Lookup(), hasCommandPath(), and maxCommandTokens() on the hot path to avoid
// RLock.
type frozenCommands struct {
	commands  map[string]*RegisteredCommand
	maxTokens int
}

// Default timeouts for plugin commands.
const (
	DefaultCommandTimeout = stage1.DefaultCommandTimeout
	CompletionTimeout     = 500 * time.Millisecond
)

// Completion represents a single completion suggestion.
// Used for both command and argument completion.
type Completion struct {
	Value string `json:"value"` // The completion text
	// ShortHelp is the one-line SUMMARY of the command. Every surface that
	// shows the command on one line reads it.
	ShortHelp string `json:"short-help,omitempty"`
	Source    string `json:"source,omitempty"` // "builtin" or process name (verbose mode)
	Hidden    bool   `json:"hidden,omitempty"` // Hidden from completion tree (works when typed in full)
	// Description is the explanation the command's own help page prints. Empty
	// means the command declares none, and the key is then absent. It is NEVER
	// read as a summary, and no one-line surface reads it at all.
	Description string `json:"description,omitempty"`
	// Completable says the daemon completes the command's argument from its
	// runtime state, through `system command complete args <cmd>`. Only a
	// `system command list` row carries it; absent means it does not.
	Completable bool `json:"completable,omitempty"`
	// CompleteOnRequest says live candidates are asked only on explicit Tab or
	// '?', not while typing.
	CompleteOnRequest bool `json:"complete-on-request,omitempty"`
	// ArgumentCommandLine says the command's ze:rest-of-line leaf holds an
	// inner operational command line.
	ArgumentCommandLine bool `json:"argument-command-line,omitempty"`
	// CompletePathValues lists path-value leaves on ancestors completed by the
	// daemon for this command.
	CompletePathValues []string `json:"complete-path-values,omitempty"`
}

// CommandDef describes a command to register.
// Passed from process to registry during registration.
//
// Register derives help and visibility from the command's node.
type CommandDef struct {
	Name        string        // Command name (e.g., "myapp status")
	Completable bool          // Process handles arg completion
	Timeout     time.Duration // Per-command timeout (0 = default 30s)
	// AfterQueuedEvents says the command runs after the events queued for the
	// process (rpc.CommandDecl.AfterQueuedEvents).
	AfterQueuedEvents bool
}

// RegisterResult holds the result of a single command registration.
type RegisterResult struct {
	Name  string // Command that was registered
	OK    bool   // True if registration succeeded
	Error string // Error message if failed
	// Owner names who holds the name when the refusal is a conflict: another
	// plugin's process name, or "builtin". Empty for any other refusal.
	Owner string
}

// RegisteredCommand represents a plugin command in the registry.
type RegisteredCommand struct {
	Name      string
	LowerName string // Pre-lowercased at registration for dispatch matching (zero alloc per lookup)
	ShortHelp string // One-line summary: the ze:help of the command's node in the bound tree
	// Description is the explanation this command's own help page prints: the
	// description statement of the command's node in the bound tree. Empty
	// means the node declares none, and the help page then prints the summary
	// alone. It is NEVER read as a summary, and no one-line surface reads it.
	Description string
	Completable bool // Process handles arg completion
	// Hidden is HiddenAtPath over the bound tree: the command's node or an
	// ancestor carries ze:hidden. Hidden from completion and help, and still
	// dispatched when typed in full.
	Hidden       bool
	Timeout      time.Duration    // Per-command timeout
	Process      *process.Process // Owning process
	RegisteredAt time.Time
	// AfterQueuedEvents says routeToProcessWithEvents waits for the events queued
	// for Process before it sends the command.
	AfterQueuedEvents bool
}

// CommandRegistry manages plugin commands.
// Thread-safe for concurrent registration and lookup.
type CommandRegistry struct {
	mu       sync.RWMutex
	commands map[string]*RegisteredCommand // lowercase name → registration
	builtins map[string]bool               // lowercase builtin names (cannot be shadowed)
	// commandTree is immutable schema metadata, bound before process commands
	// register. The node of a command's path is the only source of its two help
	// texts and its hidden flag.
	commandTree *command.Node

	// frozen holds an immutable snapshot for lock-free Lookup after startup.
	// nil before Freeze() is called.
	frozen atomic.Pointer[frozenCommands]

	// maxTokens is the maximum token count among all registered commands.
	// Updated under mu; read lock-free before Freeze.
	maxTokens atomic.Int64
}

// NewCommandRegistry creates a new command registry.
func NewCommandRegistry() *CommandRegistry {
	return &CommandRegistry{
		commands: make(map[string]*RegisteredCommand),
		builtins: make(map[string]bool),
	}
}

// setCommandTree binds the shared schema before plugin startup. The caller
// MUST finish this before Register accepts any process declarations.
func (r *CommandRegistry) SetCommandTree(tree *command.Node) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.commandTree = tree
}

// UsageLine renders the command's path and arguments from the bound schema.
// Without a modeled invocation the path alone is all the registry knows.
func (r *CommandRegistry) UsageLine(name string) string {
	r.mu.RLock()
	tree := r.commandTree
	r.mu.RUnlock()

	path := strings.Fields(name)
	tokens := command.Usage(path, command.FindNode(tree, path))
	if len(tokens) == 0 {
		return name
	}
	return command.UsageLine(tokens)
}

// AddBuiltin marks a command name as builtin (cannot be shadowed).
// Called during dispatcher initialization.
func (r *CommandRegistry) AddBuiltin(name string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.builtins[strings.ToLower(name)] = true
}

// HasBuiltin reports whether name is reserved as a builtin command.
func (r *CommandRegistry) HasBuiltin(name string) bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.builtins[strings.ToLower(name)]
}

// Register adds commands for a process.
// Returns results for each command (success or failure reason).
// A loader binding schema visibility MUST call setCommandTree before this.
//
// If frozen, publishes a new snapshot reflecting the addition, exactly as
// Unregister does for a removal. Freeze happens once startup's phases are over
// (signalStartupComplete, startup.go), and registration does NOT stop there: a
// plugin auto-loaded by a config reload and a plugin restarted after a broken
// rollback both declare their commands afterwards. Without the republish, Lookup
// keeps answering from a snapshot those commands are not in, so the plugin runs
// with every command it declared invisible.
func (r *CommandRegistry) Register(proc *process.Process, defs []CommandDef) []RegisterResult {
	r.mu.Lock()
	defer r.mu.Unlock()
	defer r.republishFrozen()

	results := make([]RegisterResult, len(defs))
	now := time.Now()
	maxTok := int(r.maxTokens.Load())

	ownerOf := func(lowerKey string) (string, bool) {
		if existing, held := r.commands[lowerKey]; held {
			return existing.Process.Config().Name, true
		}
		return "", false
	}

	for i, def := range defs {
		key := strings.ToLower(def.Name)
		results[i].Name = def.Name

		if refusal, owner, refused := stage1.CommandNameRefusal(def.Name, r.builtins, ownerOf); refused {
			results[i].OK = false
			results[i].Error = refusal
			results[i].Owner = owner
			continue
		}

		// Apply default timeout
		timeout := def.Timeout
		if timeout == 0 {
			timeout = DefaultCommandTimeout
		}

		// The node of the command's path is the one declaration of its two
		// help texts and its hidden flag (spec
		// cli-command-rationalization-families AC-99, AC-100). Stage 1
		// refuses a command without a node (refuseNodelessCommands).
		path := strings.Fields(def.Name)
		var shortHelp, description string
		if node := command.FindNode(r.commandTree, path); node != nil {
			shortHelp, description = node.ShortHelp, node.Description
		}
		// Register
		r.commands[key] = &RegisteredCommand{
			Name:         def.Name,
			LowerName:    key,
			ShortHelp:    shortHelp,
			Description:  description,
			Completable:  def.Completable,
			Hidden:       command.HiddenAtPath(r.commandTree, path),
			Timeout:      timeout,
			Process:      proc,
			RegisteredAt: now,

			AfterQueuedEvents: def.AfterQueuedEvents,
		}
		if n := CommandTokenCount(key); n > maxTok {
			maxTok = n
		}
		results[i].OK = true
	}

	r.maxTokens.Store(int64(maxTok))

	return results
}

// RoutingBeside answers what the registry holds now beside the plugin named
// name: every builtin name, and the commands of every other plugin. At Stage 1
// that is the commands of the plugins that reached Stage 5 before this one, in
// an earlier tier or before this plugin was started again; a plugin of the same
// tier that has not reached Stage 5 registered nothing yet, so a command it
// declares is not seen here. The plugin's own commands are left out: a plugin
// started again registers them again at its own Stage 5. Safe for concurrent
// use: the answer is a copy.
func (r *CommandRegistry) RoutingBeside(name string) stage1.CommandRouting {
	r.mu.RLock()
	defer r.mu.RUnlock()
	routing := stage1.CommandRouting{
		Builtins: maps.Clone(r.builtins),
		Commands: make(map[string]string, len(r.commands)),
	}
	for key, cmd := range r.commands {
		holder := cmd.Process.Config().Name
		if holder == name {
			continue
		}
		routing.Commands[key] = holder
	}
	return routing
}

// Unregister removes commands owned by the process.
// Only the owning process can unregister a command.
// Unknown commands are silently ignored.
// If frozen, publishes a new snapshot reflecting the removal.
func (r *CommandRegistry) Unregister(proc *process.Process, names []string) {
	r.mu.Lock()
	defer r.mu.Unlock()

	for _, name := range names {
		key := strings.ToLower(name)
		if cmd, ok := r.commands[key]; ok && cmd.Process == proc {
			delete(r.commands, key)
		}
	}

	r.recomputeMaxTokensLocked()
	r.republishFrozen()
}

// unregisterAll removes all commands owned by the process.
// Called when a process dies.
// If frozen, publishes a new snapshot reflecting the removal.
func (r *CommandRegistry) UnregisterAll(proc *process.Process) {
	r.mu.Lock()
	defer r.mu.Unlock()

	for key, cmd := range r.commands {
		if cmd.Process == proc {
			delete(r.commands, key)
		}
	}

	r.recomputeMaxTokensLocked()
	r.republishFrozen()
}

// recomputeMaxTokensLocked recalculates the maximum token count across all
// registered commands and stores it in maxTokens.
// Caller MUST hold r.mu.Lock.
func (r *CommandRegistry) recomputeMaxTokensLocked() {
	maxTok := 0
	for key := range r.commands {
		if n := CommandTokenCount(key); n > maxTok {
			maxTok = n
		}
	}
	r.maxTokens.Store(int64(maxTok))
}

// maxCommandTokens returns the maximum token count among registered plugin
// commands. Safe for concurrent use; lock-free.
func (r *CommandRegistry) MaxCommandTokens() int {
	if snap := r.frozen.Load(); snap != nil {
		return snap.maxTokens
	}
	return int(r.maxTokens.Load())
}

// republishFrozen rebuilds and stores a new frozen snapshot from the current
// mutable map. Must be called under r.mu.Lock. No-op if Freeze was never called.
func (r *CommandRegistry) republishFrozen() {
	if r.frozen.Load() == nil {
		return
	}
	snap := &frozenCommands{
		commands:  make(map[string]*RegisteredCommand, len(r.commands)),
		maxTokens: int(r.maxTokens.Load()),
	}
	maps.Copy(snap.commands, r.commands)
	r.frozen.Store(snap)
}

// Freeze creates an immutable snapshot of the commands map.
// After Freeze(), Lookup uses atomic.Load instead of RLock.
// MUST be called after all Register calls complete (after startup barrier).
// Safe to call multiple times (each call overwrites the previous snapshot).
func (r *CommandRegistry) Freeze() {
	r.mu.RLock()
	defer r.mu.RUnlock()

	snap := &frozenCommands{
		commands:  make(map[string]*RegisteredCommand, len(r.commands)),
		maxTokens: int(r.maxTokens.Load()),
	}
	maps.Copy(snap.commands, r.commands)

	r.frozen.Store(snap)
}

// Lookup finds a command by exact name (case-insensitive).
// After Freeze(), uses lock-free atomic.Load on the frozen snapshot.
func (r *CommandRegistry) Lookup(name string) *RegisteredCommand {
	return r.ProviderAt(strings.ToLower(name))
}

// hasCommandPath reports whether lowerName is registered. lowerName must
// already be lowercased by the caller, which registration keys always are.
// It answers the dispatch guard in matchBuiltinTokens.
func (r *CommandRegistry) hasCommandPath(lowerName string) bool {
	return r.ProviderAt(lowerName) != nil
}

// providerAt answers the command registered under lowerName, already
// lowercased by the caller, or nil when none is.
func (r *CommandRegistry) ProviderAt(lowerName string) *RegisteredCommand {
	if snap := r.frozen.Load(); snap != nil {
		return snap.commands[lowerName]
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.commands[lowerName]
}

// registeredPaths gives discovery one view for matching proxies and listing
// providers. A registration during the walk must not duplicate or hide a path.
// The caller MUST treat the map as read-only, as Freeze shares its snapshot.
func (r *CommandRegistry) RegisteredPaths() map[string]*RegisteredCommand {
	if snap := r.frozen.Load(); snap != nil {
		return snap.commands
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	return maps.Clone(r.commands)
}

// All returns all registered commands.
func (r *CommandRegistry) All() []*RegisteredCommand {
	r.mu.RLock()
	defer r.mu.RUnlock()

	result := make([]*RegisteredCommand, 0, len(r.commands))
	for _, cmd := range r.commands {
		result = append(result, cmd)
	}
	return result
}

// CommandCountsByProcess returns how many registered commands each process owns,
// keyed by process name.
//
// This registry is the answer, not a list kept on the Process. Process carried a
// registeredCommands mirror until 2026-08-18. Its writers were the text-protocol
// register and unregister handlers. The YANG RPC migration deleted those handlers
// and registered here instead, so the mirror stayed empty and every reader of it
// saw zero. Counting the entries dispatch resolves against cannot drift from what
// dispatch does.
//
// A command with no owning process is skipped. Nothing registers one today, and a
// count attributed to no plugin would be a number with no row to sit in.
func (r *CommandRegistry) CommandCountsByProcess() map[string]int {
	r.mu.RLock()
	defer r.mu.RUnlock()

	counts := make(map[string]int)
	for _, cmd := range r.commands {
		if cmd.Process == nil {
			continue
		}
		counts[cmd.Process.Name()]++
	}
	return counts
}

// Complete returns commands matching the partial input.
// Used for CLI command completion.
func (r *CommandRegistry) Complete(partial string) []Completion {
	r.mu.RLock()
	defer r.mu.RUnlock()

	partial = strings.ToLower(partial)
	var completions []Completion

	for key, cmd := range r.commands {
		if cmd.Hidden {
			continue
		}
		if strings.HasPrefix(key, partial) {
			completions = append(completions, Completion{
				Value:     cmd.Name,
				ShortHelp: cmd.ShortHelp,
				Source:    cmd.Process.Config().Name,
			})
		}
	}

	return completions
}
