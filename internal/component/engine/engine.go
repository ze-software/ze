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

var (
	errAlreadyStarted = errors.New("already started")
	errStopped        = errors.New("ze is stopping")
	errReloadReplaced = errors.New("a later reload replaced this one")
	errReloadApplied  = errors.New("BUG: this reload was already applied")
)

// refusal is one reason why an optional subsystem is down. A registration
// compares the pointers: two refusals with the same text are still two.
type refusal struct{ reason error }

// registration is one subsystem and what its owner said about a refused start.
type registration struct {
	sub ze.Subsystem
	// onAvailability is set for a subsystem that may stay down
	// (RegisterOptionalSubsystem). Nil means that its refusal fails the start.
	onAvailability func(refusal error)
	// down says that the subsystem refused to start and nothing has brought it
	// up since. Only an optional subsystem is ever down.
	down bool
	// refusal is why the subsystem last went or stayed down. It outlives the
	// reload that brings the subsystem up, so a rollback can report it again.
	refusal *refusal
	// told is the refusal that onAvailability last got, and nil when it last got
	// nil. It is nil too for a subsystem that is down while the configuration
	// does not ask for it.
	told *refusal
	// raisedIn is the trial whose reload last brought the subsystem up, and 0
	// when a reload outside a trial did. It is read only while down is false.
	raisedIn uint64
}

// keepDown records that an optional subsystem does not run and tells its owner
// why. reason replaces the one that the owner got before.
func (r *registration) keepDown(reason error) {
	r.down = true
	r.refusal = &refusal{reason: reason}
	r.report(r.refusal)
}

// report tells the owner of an optional subsystem why it is down, or with nil
// that nothing is wrong any more. The owner is told of a change only.
func (r *registration) report(current *refusal) {
	if r.told == current {
		return
	}
	r.told = current
	if current == nil {
		r.onAvailability(nil)
		return
	}
	r.onAvailability(current.reason)
}

// reload hands config to the subsystem and answers the error that refuses the
// reload. The two answers of a subsystem that stays down refuse nothing.
func (r *registration) reload(ctx context.Context, config ze.ConfigProvider) error {
	err := r.sub.Reload(ctx, config)
	if !r.down {
		return err
	}
	if errors.Is(err, ze.ErrSubsystemAwaitsRestart) {
		r.report(r.refusal)
		return nil
	}
	if errors.Is(err, ze.ErrSubsystemNotConfigured) {
		r.report(nil)
		return nil
	}
	if err != nil {
		return err
	}
	r.down = false
	r.report(nil)
	return nil
}

// staysDown reports whether the revert of trial leaves the subsystem down
// instead of being refused by it. That is so for a subsystem that is down, and
// for one that a reload of the same trial brought up: before the trial it was
// down too. Any other subsystem ran before the trial.
func (r *registration) staysDown(trial uint64) bool {
	if r.down {
		return true
	}
	return trial != 0 && r.raisedIn == trial
}

// putDown leaves an optional subsystem down because it refused the config that
// is now in force, and reports it with reason. One that runs is stopped first,
// and the error of a Stop that failed is reported too.
func (r *registration) putDown(ctx context.Context, reason error) {
	if !r.down {
		if err := r.sub.Stop(ctx); err != nil {
			reason = errors.Join(reason, fmt.Errorf("stop: %w", err))
		}
	}
	r.keepDown(reason)
}

// Engine implements ze.Engine.
// It composes EventBus, ConfigProvider, and PluginManager, and manages
// subsystem registration and lifecycle in correct startup/shutdown order.
// The engine has no knowledge of BGP or any specific protocol.
type Engine struct {
	mu         sync.RWMutex
	eventBus   ze.EventBus
	config     ze.ConfigProvider
	plugins    ze.PluginManager
	subsystems []*registration
	names      map[string]struct{}
	onStarted  func()
	started    bool
	stopped    bool
	// latest is the last attempt that was applied, the only one Rollback
	// serves. Nil before the first reload.
	latest *ReloadAttempt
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

// RegisterSubsystem adds a subsystem to be started by Start. The start of the
// daemon depends on it: when it refuses to start, Start rolls back and fails.
// Caller MUST call before Start. Returns error if the name is already
// registered or if Start has been called.
func (e *Engine) RegisterSubsystem(sub ze.Subsystem) error {
	return e.register(&registration{sub: sub})
}

// RegisterOptionalSubsystem adds a subsystem that may stay down: when it
// refuses to start, Start goes on without it. The Engine calls onAvailability
// with the refusal when the subsystem is down while the config asks for it, and
// with nil when that ends: a reload brought it up, or the config stopped asking
// for it. A refusal that follows another with no nil between replaces it: another
// config is in force. onAvailability MUST return without waiting and MUST NOT
// call the Engine, which holds its lock meanwhile. A nil onAvailability is
// refused, because nobody would learn that the subsystem is down. The other
// refusals and the call order are those of RegisterSubsystem.
func (e *Engine) RegisterOptionalSubsystem(sub ze.Subsystem, onAvailability func(refusal error)) error {
	if onAvailability == nil {
		return fmt.Errorf("cannot register optional subsystem %q: no availability callback", sub.Name())
	}
	return e.register(&registration{sub: sub, onAvailability: onAvailability})
}

func (e *Engine) register(entry *registration) error {
	e.mu.Lock()
	defer e.mu.Unlock()

	name := entry.sub.Name()
	if e.started {
		return fmt.Errorf("cannot register subsystem %q: already started", name)
	}
	if _, exists := e.names[name]; exists {
		return fmt.Errorf("subsystem %q already registered", name)
	}

	e.names[name] = struct{}{}
	e.subsystems = append(e.subsystems, entry)
	return nil
}

// OnStarted binds fn, which Start runs once after the last registered
// subsystem started or was left down, and never when Start fails. It is where
// the daemon is announced as started: the hub binds the release of the plugins'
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
// An optional subsystem that refuses to start is left down and the start goes
// on. If any other subsystem fails to start, or ctx is canceled, the
// subsystems before it (in reverse order) and the plugins are stopped under a
// detached, bounded context, and every cleanup failure is joined with the
// startup error.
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
	for i, entry := range e.subsystems {
		err := entry.sub.Start(ctx, e.eventBus, e.config)
		if err == nil {
			continue
		}
		startErr := fmt.Errorf("start subsystem %q: %w", entry.sub.Name(), err)
		if entry.onAvailability == nil {
			return e.rollbackStart(ctx, i, startErr)
		}
		// A canceled start says nothing about the subsystem: the whole start
		// was given up.
		if ctx.Err() != nil {
			return e.rollbackStart(ctx, i, startErr)
		}
		entry.keepDown(err)
	}

	e.started = true
	e.stopped = false
	// Every registered subsystem has started or stays down: only now is the
	// daemon announced as started. Announcing before the loop above let a
	// plugin dispatch a subsystem's command while that subsystem was still to
	// start.
	if e.onStarted != nil {
		e.onStarted()
	}
	return nil
}

// rollbackStart stops the first `visited` subsystems in reverse order, then
// the plugins, after a subsystem start failed with startErr. It answers
// startErr joined with every cleanup failure.
func (e *Engine) rollbackStart(ctx context.Context, visited int, startErr error) error {
	rollbackCtx, rollbackCancel := context.WithTimeout(context.WithoutCancel(ctx), startRollbackTimeout)
	defer rollbackCancel()
	var cleanupFailure error
	for _, entry := range slices.Backward(e.subsystems[:visited]) {
		if stopErr := entry.sub.Stop(rollbackCtx); stopErr != nil {
			cleanupFailure = errors.Join(cleanupFailure, fmt.Errorf("stop subsystem %q: %w", entry.sub.Name(), stopErr))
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

	// Stop subsystems in reverse registration order. One that is down is
	// visited too: it can hold a cleanup its refused start could not finish.
	var cleanupFailure error
	for _, entry := range slices.Backward(e.subsystems) {
		if err := entry.sub.Stop(ctx); err != nil {
			cleanupFailure = errors.Join(cleanupFailure, fmt.Errorf("stop subsystem %q: %w", entry.sub.Name(), err))
		}
	}

	// Stop plugins.
	if err := e.plugins.StopAll(ctx); err != nil {
		cleanupFailure = errors.Join(cleanupFailure, fmt.Errorf("stop plugins: %w", err))
	}

	e.stopped = true
	return cleanupFailure
}

// Reload re-reads config and notifies all subsystems in registration order, for
// a caller that never gives the reload up. One that can MUST use BeginReload.
// The answer is that of ReloadAttempt.Apply.
func (e *Engine) Reload(ctx context.Context) error {
	return e.BeginReload().Apply(ctx)
}

// BeginReload answers one reload that its caller can give up. It changes
// nothing itself: Apply does, and Rollback undoes that Apply alone.
func (e *Engine) BeginReload() *ReloadAttempt {
	return &ReloadAttempt{engine: e}
}

// BeginTrialReload answers one reload that belongs to a trial: a config that is
// taken back unless somebody confirms it. trial is the number that every reload
// of one trial has and no other trial has, and 0 when none is open. reverts
// says that this reload takes the trial back.
//
// An optional subsystem that was down before the trial does not refuse the
// revert: Apply leaves it down, or stops it when the trial brought it up. The
// config from before the trial is in force again, with what ran under it.
func (e *Engine) BeginTrialReload(trial uint64, reverts bool) *ReloadAttempt {
	return &ReloadAttempt{engine: e, trial: trial, reverts: reverts}
}

// ReloadAttempt is one reload of the registered subsystems. It holds what Apply
// found, so that Rollback can only undo what this attempt did: a subsystem that
// an earlier, accepted reload brought up is never stopped by it.
//
// The caller MUST call Apply at most once, and MUST restore the config before
// it calls Rollback. Safe for concurrent use: the Engine lock guards it.
type ReloadAttempt struct {
	engine *Engine
	// trial and reverts are those of BeginTrialReload.
	trial   uint64
	reverts bool
	// found is the state of each subsystem before Apply. Nil until Apply runs.
	found []foundSubsystem
}

// foundSubsystem is one subsystem as an attempt found it.
type foundSubsystem struct {
	entry   *registration
	down    bool
	refusal *refusal
	told    *refusal
}

// Apply hands the config to every subsystem. Every subsystem is visited even
// after a refusal, so Rollback can reapply the restored config everywhere. The
// returned error retains every failure.
//
// A subsystem that is down is visited too. It comes up when it answers nil. It
// stays down without failing the reload when it answers
// ze.ErrSubsystemAwaitsRestart, which reports it, or
// ze.ErrSubsystemNotConfigured, which stops the report. Any other error refuses
// the reload, as every error of a running subsystem does, except in the revert
// of a trial (BeginTrialReload). An Engine that stopped refuses the reload and
// calls no subsystem.
func (r *ReloadAttempt) Apply(ctx context.Context) error {
	e := r.engine
	e.mu.Lock()
	defer e.mu.Unlock()

	if e.stopped {
		return errStopped
	}
	if r.found != nil {
		return errReloadApplied
	}
	r.found = make([]foundSubsystem, 0, len(e.subsystems))
	for _, entry := range e.subsystems {
		r.found = append(r.found, foundSubsystem{entry: entry, down: entry.down, refusal: entry.refusal, told: entry.told})
	}
	e.latest = r

	var reloadErrs []error
	for i, entry := range e.subsystems {
		err := entry.reload(ctx, e.config)
		if err == nil {
			if r.found[i].down && !entry.down {
				entry.raisedIn = r.trial
			}
			continue
		}
		// A canceled revert says nothing about the subsystem.
		if r.reverts && ctx.Err() == nil && entry.staysDown(r.trial) {
			entry.putDown(ctx, err)
			continue
		}
		reloadErrs = append(reloadErrs, fmt.Errorf("reload subsystem %q: %w", entry.sub.Name(), err))
	}
	return errors.Join(reloadErrs...)
}

// Rollback applies the restored config after the attempt was given up. A
// subsystem that Apply brought up is stopped and left down, one that Apply
// stopped is brought up again, and one that was down gets back the report it had
// before. One that cannot be brought up again stays down and is reported with
// the refusal of the restored config. A Stop that fails still leaves the
// subsystem down: Rollback answers its error once, and the Engine's own Stop
// calls the subsystem again.
//
// It does nothing when Apply never ran. It is refused once the Engine stopped,
// or once a later attempt was applied. The returned error retains every failure.
func (r *ReloadAttempt) Rollback(ctx context.Context) error {
	e := r.engine
	e.mu.Lock()
	defer e.mu.Unlock()

	if r.found == nil {
		return nil
	}
	if e.stopped {
		return errStopped
	}
	if e.latest != r {
		return errReloadReplaced
	}

	var rollbackErrs []error
	for _, found := range r.found {
		entry := found.entry
		if !found.down {
			// A revert can have stopped it: reload then brings it up again.
			if err := entry.reload(ctx, e.config); err != nil {
				if entry.down {
					entry.keepDown(err)
				}
				rollbackErrs = append(rollbackErrs, fmt.Errorf("reload subsystem %q: %w", entry.sub.Name(), err))
			}
			continue
		}
		if !entry.down {
			if err := entry.sub.Stop(ctx); err != nil {
				rollbackErrs = append(rollbackErrs, fmt.Errorf("stop subsystem %q: %w", entry.sub.Name(), err))
			}
			entry.down = true
		}
		entry.refusal = found.refusal
		entry.report(found.told)
	}
	return errors.Join(rollbackErrs...)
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
