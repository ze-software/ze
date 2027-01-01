// Design: docs/research/vpp-deployment-reference.md -- startup configuration transactions
// Related: register.go -- SDK lifecycle and configuration transaction wiring
// Related: startup_requirements.go -- settings the running VPP already satisfies

package vpp

import (
	"context"
	"errors"
	"sync"
	"time"

	"go.fd.io/govpp/api"

	"github.com/ze-software/ze/internal/core/opererr"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// vppLifecycle owns exactly one manager worker. Start opens its boot lifetime;
// Install cancels and joins that worker before replacing it, or keeps it when
// the new settings start the same VPP. Stop MUST join the final worker before
// the plugin returns. Safe for concurrent use.
type vppLifecycle struct {
	mu       sync.Mutex
	ctx      context.Context
	run      vppRun
	settings *VPPSettings
	active   *vppLifetime
	// started guards the SDK phase boundary: Configure records settings, but
	// only OnStarted may create the manager and make runtime engine calls.
	started   bool
	everReady bool
	linkHold  *LinkHold
	history   *lifecycleHistory
}

// vppRun runs one manager for its whole lifetime. It MUST check the messages of
// requirements, not those of the settings it started with, on every VPP it
// connects to, because Install can replace them while the manager runs.
type vppRun func(ctx context.Context, settings *VPPSettings, requirements *startupRequirements,
	reconnected bool, ready chan<- error) error

type vppLifetime struct {
	requirements *startupRequirements
	cancel       context.CancelFunc
	done         chan struct{}
	result       error // published by closing done, then immutable
	// refused marks a manager that stays although its first start was refused. Only
	// replace sets it, before the lifecycle's lock is released.
	refused bool
	// cleanup is installed only after the original worker has joined. Its
	// receipt keeps the original manager alive through explicit cleanup retry.
	cleanup *nativeCleanupError
}

const startupReadyTimeout = 45 * time.Second

// newVPPLifecycle starts no worker. The caller MUST Stop it before returning.
// Unresolved cleanup MUST block replacement for this lifecycle's lifetime.
func newVPPLifecycle(ctx context.Context, run vppRun) *vppLifecycle {
	return &vppLifecycle{
		ctx:      ctx,
		run:      run,
		settings: &VPPSettings{Enabled: false},
		linkHold: ActiveLinkHold(),
		history:  &lifecycleHistory{},
	}
}

func (r *vppLifecycle) setDesiredHold(enabled bool) {
	hold := r.linkHold
	if hold == nil {
		hold = ActiveLinkHold()
	}
	hold.SetDesiredHold(enabled)
}

func newVPPConfigTx(runtime *vppLifecycle) *sdk.ConfigTx[*VPPSettings] {
	return sdk.NewConfigTx(&VPPSettings{Enabled: false}, parseVPPTransaction, runtime.Install)
}

func parseVPPTransaction(sections []sdk.ConfigSection) (*VPPSettings, bool, error) {
	if len(sections) == 0 {
		return nil, false, nil
	}
	settings, err := ParseConfigSections(sections)
	if err != nil {
		return nil, false, err
	}
	if err := settings.Validate(); err != nil {
		return nil, false, err
	}
	return settings, true, nil
}

func (r *vppLifecycle) Start() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.started {
		return errors.New("VPP lifecycle already started")
	}
	r.started = true
	setActiveVPPSettings(r.settings)
	r.setDesiredHold(r.settings.HoldsLinks())
	if !r.settings.Enabled {
		forgetVPPStart(vppStartFiles{dir: vppRunDir()})
	}
	err := r.replace(r.settings, true)
	if refusal, ok := errors.AsType[*bundleRefusalError](err); ok {
		raiseBundleRefusalReport(refusal)
		return nil
	}
	return err
}

// Install MUST restore the old manager after a failed candidate's confirmed
// cleanup. Unresolved cleanup MUST retain the original owner and block both
// candidate and restoration. ConfigTx's broken-state retry keeps the old
// settings as its target when the running configuration could not be restored.
//
// Settings that start the VPP that already runs keep that process: only its
// messages are checked for them and telemetry settings hot-reload in place. A
// refusal leaves the process and the previous settings in force.
func (r *vppLifecycle) Install(settings *VPPSettings) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.started {
		r.settings = settings
		setActiveVPPSettings(settings)
		r.setDesiredHold(settings.HoldsLinks())
		return nil
	}
	if r.runs(settings) {
		err := r.active.requirements.adopt(r.ctx, settings)
		if err == nil {
			r.settings = settings
			setActiveVPPSettings(settings)
			r.setDesiredHold(settings.HoldsLinks())
			updateActiveStatsSettings(settings.Stats)
			return nil
		}
		if _, incompatible := errors.AsType[*api.CompatibilityError](err); incompatible {
			return opererr.Wrap(err, "VPP could not apply the candidate configuration",
				"The running VPP and its previous configuration are unchanged.", "ze doctor")
		}
		// No connected VPP could be asked, as between a crash and the restart.
		// A replacement answers when it becomes ready.
	}
	previous := r.settings
	if err := r.replace(settings, false); err != nil {
		if refusal, ok := errors.AsType[*bundleRefusalError](err); ok {
			raiseBundleRefusalReport(refusal)
		}
		if r.active != nil {
			return sdk.RunningConfigLost(err,
				"VPP could not restore its original native resources", "ze doctor")
		}
		if restoreErr := r.replace(previous, false); restoreErr != nil {
			return sdk.RunningConfigLost(errors.Join(err, restoreErr),
				"VPP could not apply the candidate configuration or restore its running configuration", "ze doctor")
		}
		setActiveVPPSettings(previous)
		return opererr.Wrap(err, "VPP could not apply the candidate configuration",
			"The previous VPP configuration has been installed again.", "ze doctor")
	}
	r.settings = settings
	setActiveVPPSettings(settings)
	if !settings.Enabled {
		forgetVPPStart(vppStartFiles{dir: vppRunDir()})
	}
	return nil
}

// runs answers whether the active worker runs the VPP that settings ask for. A
// worker that ended runs none, so its settings are never adopted.
func (r *vppLifecycle) runs(settings *VPPSettings) bool {
	if r.active == nil {
		return false
	}
	select {
	case <-r.active.done:
		return false
	default:
		return startsSameVPP(r.settings, settings)
	}
}

// replace ends the running manager and starts one for settings. retryRefusal keeps
// the new manager when its first start of VPP was refused: at boot nothing is there
// to go back to, so the manager goes on trying, as after any later failed start. A
// commit goes back to the settings before it instead.
func (r *vppLifecycle) replace(settings *VPPSettings, retryRefusal bool) error {
	if err := r.stop(); err != nil {
		return err
	}
	if !settings.Enabled {
		r.setDesiredHold(false)
		return nil
	}
	if err := r.ctx.Err(); err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(r.ctx)
	done := make(chan struct{})
	ready := make(chan error, 1)
	active := &vppLifetime{requirements: newStartupRequirements(settings), cancel: cancel, done: done}
	r.active = active
	runCtx := context.WithValue(ctx, lifecycleHistoryContextKey{}, r.history)
	// One worker owns one complete VPP connection lifetime.
	// Every result path below cancels and joins it before a replacement starts.
	go func() {
		defer close(done)
		active.result = r.run(runCtx, settings, active.requirements, r.everReady, ready)
	}()
	timer := time.NewTimer(startupReadyTimeout)
	defer timer.Stop()
	var failure error
	select {
	case failure = <-ready:
		if failure == nil {
			r.everReady = true
			r.setDesiredHold(settings.HoldsLinks())
			return nil
		}
		if _, refused := errors.AsType[*bundleRefusalError](failure); refused && retryRefusal {
			active.refused = true
			return failure
		}
	case <-done:
		failure = active.result
		if failure == nil {
			failure = errors.New("VPP manager ended before publishing readiness")
		}
	case <-r.ctx.Done():
		failure = r.ctx.Err()
	case <-timer.C:
		failure = errors.New("VPP did not publish readiness within 45 seconds")
	}
	return errors.Join(failure, r.stop())
}

type lifecycleHistoryContextKey struct{}

// Stop MUST be called before the owning plugin returns; it cancels and joins
// the worker rather than letting a replaced process outlive its owner. An
// unresolved result retains its owner; the caller MUST treat that cleanup as
// unfinished unless a later Stop against this same lifecycle confirms it.
func (r *vppLifecycle) Stop() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	err := r.stop()
	if err == nil {
		setActiveVPPSettings(nil)
	}
	return err
}

func (r *vppLifecycle) stop() error {
	if r.active == nil {
		return nil
	}
	active := r.active
	if active.cleanup != nil {
		if active.cleanup.receipt == nil {
			return active.result
		}
		if err := active.cleanup.receipt.retry(); err != nil {
			return err
		}
		r.active = nil
		return nil
	}
	active.cancel()
	<-active.done
	if cleanup, ok := errors.AsType[nativeCleanupError](active.result); ok {
		active.cleanup = &cleanup
		return active.result
	}
	r.active = nil
	if active.refused {
		// The refusal was reported when it happened, and each one after it by the
		// manager. It MUST NOT fail the commit that corrects its cause.
		return nil
	}
	return active.result
}
