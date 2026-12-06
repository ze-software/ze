// Design: docs/architecture/plugin/component-boundaries.md -- Engine supervisor

package engine

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/ze-software/ze/pkg/ze"
)

const startRollbackTimeout = 3 * time.Second

var errAlreadyStarted = errors.New("already started")

// Engine implements ze.Engine.
// It composes EventBus, ConfigProvider, and PluginManager, and manages
// subsystem registration and lifecycle in correct startup/shutdown order.
// The engine has no knowledge of BGP or any specific protocol.
type Engine struct {
	mu         sync.RWMutex
	eventBus   ze.EventBus
	config     ze.ConfigProvider
	plugins    ze.PluginManager
	subsystems []ze.Subsystem
	names      map[string]struct{}
	onStarted  func()
	started    bool
	stopped    bool
}

// NewEngine creates a new Engine with the given components.
func NewEngine(eventBus ze.EventBus, config ze.ConfigProvider, plugins ze.PluginManager) *Engine {
	return &Engine{
		eventBus: eventBus,
		config:   config,
		plugins:  plugins,
		names:    make(map[string]struct{}),
	}
}

// RegisterSubsystem adds a subsystem to be started by Start.
// Caller MUST call before Start. Returns error if the name is already
// registered or if Start has been called.
func (e *Engine) RegisterSubsystem(sub ze.Subsystem) error {
	e.mu.Lock()
	defer e.mu.Unlock()

	if e.started {
		return fmt.Errorf("cannot register subsystem %q: already started", sub.Name())
	}

	name := sub.Name()
	if _, exists := e.names[name]; exists {
		return fmt.Errorf("subsystem %q already registered", name)
	}

	e.names[name] = struct{}{}
	e.subsystems = append(e.subsystems, sub)
	return nil
}

// OnStarted binds fn, which Start runs once after the last registered
// subsystem started, and never when Start fails. It is where the daemon is
// announced as started: the hub binds the release of the plugins'
// post-startup callback here, so a plugin told that everything is ready can
// reach a subsystem's commands. fn MUST return without waiting and MUST NOT
// call the Engine: Start holds the Engine lock while it runs. Caller MUST
// call before Start. A nil fn and a second binding are refused.
func (e *Engine) OnStarted(fn func()) error {
	e.mu.Lock()
	defer e.mu.Unlock()

	if e.started {
		return errors.New("cannot bind the started callback: already started")
	}
	if fn == nil {
		return errors.New("cannot bind the started callback: it is nil")
	}
	if e.onStarted != nil {
		return errors.New("cannot bind the started callback: one is already bound")
	}
	e.onStarted = fn
	return nil
}

// Start launches all components in order:
// plugins start → subsystems start (in registration order) → the started
// callback bound by OnStarted. The callback runs last so that nothing is told
// the daemon started while a subsystem is still to start.
// EventBus and config are provided at construction time.
// If a subsystem fails to start, already-started subsystems (in reverse order)
// and plugins are stopped under a detached, bounded context, and every cleanup
// failure is joined with the startup error.
func (e *Engine) Start(ctx context.Context) error {
	e.mu.Lock()
	defer e.mu.Unlock()

	if e.started {
		return errAlreadyStarted
	}

	// Start plugins via PluginManager.
	if err := e.plugins.StartAll(ctx, e.eventBus, e.config); err != nil {
		return fmt.Errorf("start plugins: %w", err)
	}

	// Start subsystems in registration order.
	for i, sub := range e.subsystems {
		err := sub.Start(ctx, e.eventBus, e.config)
		if err == nil {
			continue
		}
		return e.rollbackStart(ctx, i, fmt.Errorf("start subsystem %q: %w", sub.Name(), err))
	}

	e.started = true
	e.stopped = false
	// Every registered subsystem has started: only now is the daemon announced
	// as started. Announcing before the loop above let a plugin dispatch a
	// subsystem's command while that subsystem was still to start.
	if e.onStarted != nil {
		e.onStarted()
	}
	return nil
}

// rollbackStart stops the started subsystems, the first started of them, in
// reverse order, then the plugins, after a subsystem start failed with
// startErr. It answers startErr joined with every cleanup failure.
func (e *Engine) rollbackStart(ctx context.Context, started int, startErr error) error {
	rollbackCtx, rollbackCancel := context.WithTimeout(context.WithoutCancel(ctx), startRollbackTimeout)
	defer rollbackCancel()
	var cleanupFailure error
	for j := started - 1; j >= 0; j-- {
		startedSub := e.subsystems[j]
		if stopErr := startedSub.Stop(rollbackCtx); stopErr != nil {
			cleanupFailure = errors.Join(cleanupFailure, fmt.Errorf("stop subsystem %q: %w", startedSub.Name(), stopErr))
		}
	}
	if stopErr := e.plugins.StopAll(rollbackCtx); stopErr != nil {
		cleanupFailure = errors.Join(cleanupFailure, fmt.Errorf("stop plugins: %w", stopErr))
	}
	return errors.Join(startErr, cleanupFailure)
}

// Stop gracefully shuts down all components in reverse order:
// subsystems stop (reverse registration order) → plugins stop.
// Every owner runs after another fails, and the result retains every failure.
// The result is nil only when every owner succeeds.
// Idempotent — second call returns nil.
func (e *Engine) Stop(ctx context.Context) error {
	e.mu.Lock()
	defer e.mu.Unlock()

	if e.stopped || !e.started {
		return nil
	}

	// Stop subsystems in reverse registration order.
	var cleanupFailure error
	for _, sub := range slices.Backward(e.subsystems) {
		if err := sub.Stop(ctx); err != nil {
			cleanupFailure = errors.Join(cleanupFailure, fmt.Errorf("stop subsystem %q: %w", sub.Name(), err))
		}
	}

	// Stop plugins.
	if err := e.plugins.StopAll(ctx); err != nil {
		cleanupFailure = errors.Join(cleanupFailure, fmt.Errorf("stop plugins: %w", err))
	}

	e.stopped = true
	return cleanupFailure
}

// Reload re-reads config and notifies all subsystems in registration order.
// Every subsystem is visited even after a refusal, so rollback can reapply the
// restored config everywhere. The returned error retains every failure.
func (e *Engine) Reload(ctx context.Context) error {
	e.mu.RLock()
	defer e.mu.RUnlock()

	var reloadErrs []error
	for _, sub := range e.subsystems {
		if err := sub.Reload(ctx, e.config); err != nil {
			reloadErrs = append(reloadErrs, fmt.Errorf("reload subsystem %q: %w", sub.Name(), err))
		}
	}
	return errors.Join(reloadErrs...)
}

// EventBus returns the namespaced event bus.
func (e *Engine) EventBus() ze.EventBus {
	return e.eventBus
}

// Config returns the config provider.
func (e *Engine) Config() ze.ConfigProvider {
	return e.config
}

// Plugins returns the plugin manager.
func (e *Engine) Plugins() ze.PluginManager {
	return e.plugins
}
