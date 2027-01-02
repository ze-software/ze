// Design: docs/architecture/iface/management.md -- a commit that changes the interface backend
// Related: instance_validate.go -- refuseInstanceBackend, the refusal this settles
// Related: freed_names.go -- verifyPendingOperation, which settles it before the first change
// Related: instance_undo.go -- configUndo.run, which goes back to the backend before
// Related: owned_macvlan.go -- removeOwnedMacvlans, which runs before the backend goes
// Related: operation.go -- the plan, which leaves the new devices to the configure operation

package iface

import (
	"errors"
	"fmt"

	tx "github.com/ze-software/ze/internal/component/config/transaction"
	"github.com/ze-software/ze/internal/core/report"
)

// comesBack reports whether a reload for origin brings a config from before a commit of r back.
func (r *adoptionRecord) comesBack(origin tx.ReloadOrigin) bool {
	if r == nil {
		return false
	}
	if origin.Cause == tx.ReloadRejected {
		return true
	}
	return origin.Cause == tx.ReloadReverts && origin.Trial != 0 && origin.Trial == r.trial
}

// judgeBackend refuses at the verify of the section what no reload can do. A named instance
// together with another backend is refused to the operator only. The section verify does not learn
// why the reload runs, so once a commit was applied that refusal waits for settleBackend.
func (cfg *ifaceConfig) judgeBackend(running *ifaceConfig) error {
	cfg.backendRefusal = nil
	refusal := cfg.refuseInstanceBackend(running)
	if refusal == nil {
		return nil
	}
	if err := cfg.refuseInstanceBackend(nil); err != nil {
		return err // This backend never holds an instance.
	}
	if adoptions.Load() == nil {
		return refusal
	}
	cfg.backendRefusal = refusal
	return nil
}

// settleBackend answers the refusal that judgeBackend left, now that origin is known.
func (cfg *ifaceConfig) settleBackend(origin tx.ReloadOrigin) error {
	if cfg == nil {
		return nil
	}
	if cfg.backendRefusal == nil {
		return nil
	}
	if adoptions.Load().comesBack(origin) {
		return nil
	}
	return cfg.backendRefusal
}

// monitorSubject is the subject of codeDoctorIfaceMonitor. One monitor runs at a time.
const monitorSubject = "monitor"

// changesBackend reports whether cfg runs on another backend than previous, a config that ran.
func (cfg *ifaceConfig) changesBackend(previous *ifaceConfig) bool {
	return previous != nil && previous.Backend != cfg.Backend
}

// backendFor answers the backend that cfg is applied to. It loads the one cfg names when
// previous, the running config or nil, has another. loaded reports that it did.
func backendFor(cfg, previous *ifaceConfig) (b Backend, loaded bool, err error) {
	was := ""
	if previous != nil {
		was = previous.Backend
	}
	if cfg.Backend != was && cfg.Backend != "" {
		if err := takeBackend(cfg.Backend); err != nil {
			return nil, false, fmt.Errorf("interface backend switch to %q: %w", cfg.Backend, err)
		}
		loaded = true
	}
	b = GetBackend()
	if b == nil {
		return nil, loaded, errInterfaceConfigApplyNoBackendLoaded
	}
	return b, loaded, nil
}

// takeBackend loads the backend name in the place of the active one, and watches the links of
// the one that is active afterwards. The macvlans of the plugins are deleted first: only the
// backend that made them can do it, and one that stays holds its address in Linux beside the
// router that the new backend runs. When the switch fails, the next device pass makes them
// again, and it is asked for here.
//
// The caller MUST hold the operations of the component (operationMu), because nothing else keeps
// two starts of a monitor apart.
func takeBackend(name string) error {
	stopActiveMonitor()
	removed, err := replaceBackend(name)
	watchLinksOf(GetBackend())
	if err != nil && removed {
		askForDevicePass()
	}
	return err
}

// stopActiveMonitor ends the monitor of the active backend, and waits for its end. It MUST run
// before LoadBackend or CloseBackend, with no lock of this package held. Both close the backend
// under backendsMu, the close waits for the monitor, and subscribers read the active backend
// atomically without backendsMu. A backend without a running monitor does nothing.
func stopActiveMonitor() {
	if b := GetBackend(); b != nil {
		b.StopMonitor()
	}
}

// replaceBackend is the part of takeBackend that no device pass can come between. removed
// reports that it deleted a macvlan, also beside an error.
func replaceBackend(name string) (removed bool, err error) {
	reconcileMu.Lock()
	defer reconcileMu.Unlock()
	// The same backend keeps its devices, and VPP makes no macvlan. VPP is not asked, because
	// one that does not answer must not hold a commit that leaves it.
	if active := ActiveBackendName(); active != name && active != vppBackendName {
		if removed, err = removeOwnedMacvlans(GetBackend()); err != nil {
			return removed, err
		}
	}
	return removed, LoadBackend(name)
}

// clearMonitorFailure withdraws codeDoctorIfaceMonitor. Each start of a monitor that succeeds
// after the one of a commit failed MUST call it.
func clearMonitorFailure() {
	report.ClearWarning(reportSourceIface, codeDoctorIfaceMonitor, monitorSubject)
}

// watchLinksOf starts the monitor of b, whose monitor MUST NOT run. VPP that does not answer yet
// gets it when it connects (reconcileOnVPPEvent). Any other failure does not fail the commit,
// whose interfaces can be made without it, and ze doctor says what Ze does not hear.
func watchLinksOf(b Backend) {
	if b == nil {
		return
	}
	eb := GetEventBus()
	if eb == nil {
		return
	}
	err := b.StartMonitor(eb)
	if err == nil {
		clearMonitorFailure()
		return
	}
	if errors.Is(err, ErrBackendNotReady) {
		loggerPtr.Load().Debug("iface monitor deferred, backend not ready")
		return
	}
	const fix = "restart ze"
	loggerPtr.Load().Error("Ze does not hear when a network card goes up or down, because the interface monitor did not start",
		"backend", ActiveBackendName(), "err", err, "code", codeDoctorIfaceMonitor, "fix", fix)
	report.RaiseWarningFix(reportSourceIface, codeDoctorIfaceMonitor, monitorSubject,
		report.FitMessage("Ze does not hear when a network card goes up or down, because the interface monitor did not start: "+err.Error()), fix)
}

// switchBack is run for a commit that changed the backend. The devices of previous are where the
// commit left them, on the backend before. It lacks only what the operations of the commit took
// there, so the apply of previous makes that again. The undo of each operation is dropped: it
// writes to a backend that is closed.
func (u *configUndo) switchBack(others otherOperations) error {
	u.cards = nil // They are of the backend that goes.
	b, _, err := backendFor(u.previous, u.refused)
	if err != nil {
		return err
	}
	u.backend = b
	if errs := applyAndPublish(u.previous, u.previous, b); len(errs) > 0 {
		return joinApplyErrors("interface rollback", errs)
	}
	others.drop()
	return nil
}

// leaveBackend goes back to the backend of previous after the apply of cfg failed, and answers
// failure with what went wrong on the way. It does nothing when both have one backend.
func leaveBackend(cfg, previous *ifaceConfig, others otherOperations, failure error) error {
	if !cfg.changesBackend(previous) {
		return failure
	}
	return errors.Join(failure, (&configUndo{refused: cfg, previous: previous}).switchBack(others))
}
