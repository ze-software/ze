// Design: docs/research/vpp-deployment-reference.md -- startup configuration transactions
// Related: register.go -- SDK lifecycle and configuration transaction wiring
// Related: startup_requirements.go -- settings the running VPP already satisfies
// Related: stopforcommit.go -- stops the VPP in its systemd unit for a commit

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
	// prepareStop answers how to stop the VPP that runs now, which a manager can leave
	// running, or refuses the commit. It is nil where no VPP outlives its manager.
	prepareStop func() (vppStop, error)
	// endLeftVPP ends the VPP that runs although the manager ended, when ze stops and
	// plans no restart. It is nil where no VPP outlives its manager.
	endLeftVPP vppStop
	// startedFor holds the settings that the running VPP can have read at its start.
	// It is nil before the first start, where a VPP that an earlier daemon left is
	// adopted and never stopped.
	startedFor *VPPSettings
	// started guards the SDK phase boundary: Configure records settings, but
	// only OnStarted may create the manager and make runtime engine calls.
	started   bool
	everReady bool
	linkHold  *LinkHold
	history   *lifecycleHistory
}

// startupSignal reports the outcome of a VPP manager's initial startup attempt.
// Only startupRetrying means the manager entered its retry loop and remains alive;
// startupFailed means startup failed fatally and the manager is exiting.
type startupSignal interface {
	isStartupSignal()
}

type startupReady struct{}

type startupRetrying struct{ err error }

type startupFailed struct{ err error }

func (startupReady) isStartupSignal()    {}
func (startupRetrying) isStartupSignal() {}
func (startupFailed) isStartupSignal()   {}

// vppRun runs one manager for its whole lifetime. It MUST check the messages of
// requirements, not those of the settings it started with, on every VPP it
// connects to, because Install can replace them while the manager runs.
type vppRun func(ctx context.Context, settings *VPPSettings, requirements *startupRequirements,
	reconnected bool, ready chan<- startupSignal) error

type vppLifetime struct {
	requirements *startupRequirements
	cancel       context.CancelFunc
	done         chan struct{}
	result       error // published by closing done, then immutable
	// refused marks a manager that stays although its first start failed, or still waits
	// for the VPP of an earlier ze. Only replace sets it, before the lifecycle's lock is
	// released.
	refused bool
	// cleanup is installed only after the original worker has joined. Its
	// receipt keeps the original manager alive through explicit cleanup retry.
	cleanup *nativeCleanupError
}

const startupReadyTimeout = 45 * time.Second

// oldVPPWaitMax bounds how long the start of the plugin waits for what becomes of the VPP
// of an earlier ze. The limits of a silent VPP are configured and can add up to 599
// seconds, and the plugin declares its budget before it knows the configuration. So the
// manager goes on alone after this time, and the start of the plugin does not fail. The
// default limits, 30 seconds, and the end of that VPP fit in it.
var oldVPPWaitMax = 60 * time.Second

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
	err := r.replace(r.settings, nil, true)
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
// refusal leaves the process and the previous settings in force. Any other settings
// stop that process, in its systemd unit too, before the next one starts.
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
	// A start that was refused at boot is tried again by its manager. A commit that
	// is refused too MUST NOT end that.
	retryPrevious := r.active != nil && r.active.refused
	// A refusal here disturbs nothing: the manager and its VPP go on.
	stopVPP, err := r.vppStopFor(settings)
	if err != nil {
		return err
	}
	if err := r.replace(settings, stopVPP, false); err != nil {
		if refusal, ok := errors.AsType[*bundleRefusalError](err); ok {
			raiseBundleRefusalReport(refusal)
		}
		if r.active != nil {
			return sdk.RunningConfigLost(err,
				"VPP could not restore its original native resources", "ze doctor")
		}
		if r.ctx.Err() != nil {
			return err
		}
		stopCandidate, restoreErr := r.vppStopFor(previous)
		if restoreErr == nil {
			restoreErr = r.replace(previous, stopCandidate, retryPrevious)
		}
		if refusal, still := errors.AsType[*bundleRefusalError](restoreErr); still && r.active != nil && r.active.refused {
			// As before the commit: refused, with a manager that tries again.
			raiseBundleRefusalReport(refusal)
			restoreErr = nil
		}
		if restoreErr != nil {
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
		if r.active.requirements.needsAnotherVPP(settings) {
			return false
		}
		return startsSameVPP(r.settings, settings)
	}
}

// replace ends the running manager and starts one for settings. stopVPP is the answer of
// vppStopFor, or nil. retryStart keeps the new manager when its first start of VPP failed:
// at boot nothing is there to go back to, and ze MUST come up so that a person can reach it.
// So the manager goes on trying, as after any later failed start. A commit goes back to the
// settings before it instead.
func (r *vppLifecycle) replace(settings *VPPSettings, stopVPP vppStop, retryStart bool) error {
	if err := r.stop(); err != nil {
		return err
	}
	if stopVPP != nil {
		// Once ze ends, Stop decides what becomes of VPP, also in the middle of a commit.
		if err := r.ctx.Err(); err != nil {
			return err
		}
		if err := stopVPP(r.ctx); err != nil {
			return err
		}
	}
	r.startedFor = settings
	if !settings.Enabled {
		r.setDesiredHold(false)
		return nil
	}
	if err := r.ctx.Err(); err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(r.ctx)
	done := make(chan struct{})
	ready := make(chan startupSignal, 1)
	active := &vppLifetime{requirements: newStartupRequirements(settings), cancel: cancel, done: done}
	r.active = active
	runCtx := context.WithValue(ctx, lifecycleHistoryContextKey{}, r.history)
	// The manager reports an old VPP twice at most before it reports its start.
	startClock := make(chan bool, 4)
	runCtx = context.WithValue(runCtx, startClockContextKey{}, chan<- bool(startClock))
	// One worker owns one complete VPP connection lifetime.
	// Every result path below cancels and joins it before a replacement starts.
	go func() {
		defer close(done)
		active.result = r.run(runCtx, settings, active.requirements, r.everReady, ready)
	}()
	timer := time.NewTimer(startupReadyTimeout)
	defer timer.Stop()
	var failure error
	onOldVPP := false
	var oldVPPDeadline time.Time
	for failure == nil {
		select {
		case sig := <-ready:
			switch sig := sig.(type) {
			case startupReady:
				r.everReady = true
				r.setDesiredHold(settings.HoldsLinks())
				return nil
			case startupRetrying:
				if retryStart && r.ctx.Err() == nil {
					active.refused = true
					if _, refused := errors.AsType[*bundleRefusalError](sig.err); refused {
						return sig.err
					}
					// The manager reported the failure, and reports each later one.
					return nil
				}
				failure = sig.err
				if failure == nil {
					failure = errors.New("VPP manager failed before publishing readiness")
				}
			case startupFailed:
				failure = sig.err
				if failure == nil {
					failure = errors.New("VPP manager ended before publishing readiness")
				}
			default:
				panic("BUG: vpp: unexpected startup signal")
			}
		case <-done:
			failure = active.result
			if failure == nil {
				failure = errors.New("VPP manager ended before publishing readiness")
			}
		case <-r.ctx.Done():
			failure = r.ctx.Err()
		case onOldVPP = <-startClock:
			if !onOldVPP {
				// The start of VPP gets its whole time once the old VPP is settled.
				timer.Reset(startupReadyTimeout)
				continue
			}
			// The wait for old VPPs has one end, however often the manager looks at one.
			if oldVPPDeadline.IsZero() {
				oldVPPDeadline = time.Now().Add(oldVPPWaitMax)
			}
			timer.Reset(time.Until(oldVPPDeadline))
		case <-timer.C:
			if retryStart {
				active.refused = true
				message, why := "vpp: Ze starts without VPP, and still waits for it", "VPP did not become ready within 45 seconds"
				if onOldVPP {
					message = "vpp: Ze starts without VPP, and still waits for the VPP of an earlier ze"
					why = "vpp recovery alive-time and verify-time say how long"
				}
				logger().Warn(message, "code", codeDoctorVPPProcess, "why", why, "follow", followVPPCommand)
				return nil
			}
			failure = errors.New("VPP did not publish readiness within 45 seconds")
		}
	}
	return errors.Join(failure, r.stop())
}

// vppStopFor answers how to stop the running VPP when settings need another one, and
// nil when it can stay. VPP reads startup.conf only while it starts. An error refuses the
// commit of settings, and nothing was changed.
func (r *vppLifecycle) vppStopFor(settings *VPPSettings) (vppStop, error) {
	if r.prepareStop == nil {
		return nil, nil //nolint:nilnil // No VPP outlives its manager here, so nothing has to stop.
	}
	if r.startedFor == nil {
		return nil, nil //nolint:nilnil // At boot Ze adopts a VPP that runs, and stops none for a configuration.
	}
	if !r.startedFor.Enabled && !settings.Enabled {
		return nil, nil //nolint:nilnil // Neither configuration has a VPP.
	}
	lacksPlugin := r.active != nil && r.active.requirements.needsAnotherVPP(settings)
	if !lacksPlugin && startsSameVPP(r.startedFor, settings) {
		return nil, nil //nolint:nilnil // The running VPP can stay.
	}
	return r.prepareStop()
}

// CheckStop refuses the commit of settings when it needs another VPP and the running one
// cannot be stopped for it. It changes nothing. Safe for concurrent use.
func (r *vppLifecycle) CheckStop(settings *VPPSettings) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	_, err := r.vppStopFor(settings)
	return err
}

type lifecycleHistoryContextKey struct{}

// startClockContextKey carries the channel of VPPManager.startClock.
type startClockContextKey struct{}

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
	if _, unfinished := errors.AsType[nativeCleanupError](err); unfinished {
		return err // The manager could not end its VPP, or that VPP still has the cards.
	}
	// A ze that never started VPP, or that runs none, ends none.
	// Check both settings and startedFor so shutdown mid-commit or mid-rollback
	// still cleans up any VPP started for an enabled candidate/previous config.
	needsStop := r.settings.Enabled
	if r.startedFor != nil && r.startedFor.Enabled {
		needsStop = true
	}
	if r.endLeftVPP != nil && r.started && needsStop {
		err = errors.Join(err, r.endLeftVPP(r.ctx))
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
