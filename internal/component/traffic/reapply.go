// Design: docs/architecture/traffic/fw-7-traffic-vpp.md -- the policing a restarted dataplane lost
// Related: register.go -- runEngine, which owns the engine state

package traffic

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"

	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// codeDoctorTrafficReapply names a dataplane that lost its traffic control and
// did not get it back.
const codeDoctorTrafficReapply = "doctor-traffic-reapply"

// CodeDoctorTrafficPending reports that the committed traffic-control
// configuration is waiting for VPP to connect.
const CodeDoctorTrafficPending = "doctor-traffic-pending"

const (
	reapplySubject = "dataplane"
	reapplyFix     = "ze request plugin restart traffic"

	pendingSubject = "dataplane"
	pendingFix     = "ze show diagnostic " + CodeDoctorTrafficPending
)

// engineState is what a running traffic engine shares with ReapplyBackend. mu
// serializes a reapply with the configure, apply and rollback handlers, which
// hold it for their whole run. active is the config that is to run. An undo stores
// it before it applies it, so after a failed undo the dataplane can hold another.
//
// loaded is the backend this engine loaded last, empty when it loaded none, and
// mu guards it. It can differ from the backend of active: a refused first reload
// leaves its backend loaded under a config that had none.
type engineState struct {
	ctx    context.Context //nolint:containedctx // the plugin lifetime every Apply of this engine runs under
	mu     sync.Mutex
	active atomic.Pointer[trafficConfig]
	loaded string
}

// stop ends what ReapplyBackend can do with this engine. It waits for a reapply
// in progress, so the caller can close the backend after it returns.
func (e *engineState) stop() {
	runningEngine.CompareAndSwap(e, nil)
	e.mu.Lock()
	defer e.mu.Unlock()
	e.active.Store(nil)
}

// runningEngine is the engine ReapplyBackend serves, nil while none runs.
var runningEngine atomic.Pointer[engineState]

// ReapplyBackend applies the running traffic-control config again, for a backend
// whose dataplane lost it while Ze kept running. backend is the name it
// registered under. Nothing is applied when no engine runs or the running config
// selects another backend. A commit in progress ends first. Safe for concurrent
// use.
//
// A failure is logged and raised under codeDoctorTrafficReapply, and the next
// apply that succeeds clears it. The error is returned for the caller's own use.
func ReapplyBackend(backend string) error {
	engine := runningEngine.Load()
	if engine == nil {
		return nil
	}
	err := engine.reapply(backend)
	if err == nil {
		return nil
	}
	loggerPtr.Load().Error("traffic-control: the restarted dataplane did not take the traffic control back, so its traffic is not policed",
		"backend", backend, "error", err,
		"code", codeDoctorTrafficReapply, "fix", reapplyFix)
	report.RaiseWarningFix(trafficReportSource, codeDoctorTrafficReapply, reapplySubject,
		report.FitMessage("the "+backend+" dataplane restarted and did not take its traffic control back, so its traffic is not policed: "+err.Error()),
		reapplyFix)
	return err
}

func (e *engineState) reapply(backend string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	cfg := e.active.Load()
	if cfg == nil {
		return nil
	}
	if cfg.Backend != backend {
		return nil
	}
	// A commit that changed the backend and could not put the old one back
	// leaves another backend loaded. The commit reported that.
	if e.loaded != backend {
		return nil
	}
	b := GetBackend()
	if b == nil {
		return nil
	}
	if err := applyAgain(e.ctx, b, cfg.Interfaces); err != nil {
		if errors.Is(err, ErrBackendNotReady) {
			raisePendingTraffic(backend)
			return nil
		}
		return fmt.Errorf("traffic-control reapply: %w", outsideCommit(err))
	}
	clearReapplyFailure()
	clearPendingTraffic()
	return nil
}

// outsideCommit answers the cause of a backend error that wraps
// sdk.ErrRunningConfigLost, for an Apply that no commit asked for. That error
// tells the operator that ze rolls the commit back, and here nothing does. Any
// other error is answered as it is.
func outsideCommit(err error) error {
	if !errors.Is(err, sdk.ErrRunningConfigLost) {
		return err
	}
	lost, ok := errors.AsType[*opererr.Error](err)
	if !ok {
		return err
	}
	if cause := lost.Unwrap(); cause != nil {
		return cause
	}
	return err
}

// clearReapplyFailure withdraws the finding of ReapplyBackend once the
// dataplane holds the running config.
func clearReapplyFailure() {
	report.ClearWarning(trafficReportSource, codeDoctorTrafficReapply, reapplySubject)
}

const trafficShowWarnings = "ze show warnings"

func raisePendingTraffic(backend string) {
	msg := "the committed traffic control configuration is not in " + backend + ", because " + backend + " is not connected. Ze applies it when " + backend + " connects. If " + backend + " still runs, it polices with the previous limits."
	loggerPtr.Load().Warn(msg,
		"backend", backend,
		"code", CodeDoctorTrafficPending, "fix", pendingFix)
	report.RaiseWarningFix(trafficReportSource, CodeDoctorTrafficPending, pendingSubject,
		report.FitMessage(msg), pendingFix)
}

func clearPendingTraffic() {
	report.ClearWarning(trafficReportSource, CodeDoctorTrafficPending, pendingSubject)
}

// registerPendingCode registers the finding raised when traffic control is
// recorded while the dataplane is not connected yet. Called once from init.
func registerPendingCode() {
	if err := diagnostic.Register(diagnostic.CodeMeta{
		Code:  CodeDoctorTrafficPending,
		Title: "Committed traffic control is waiting for VPP",
		Description: "The committed `traffic control` configuration is not in VPP yet, because VPP is not connected. " +
			"Ze recorded the configuration and applies it when VPP connects. " +
			"Read the VPP findings in `ze show doctor`, and start the VPP service when VPP is external (`vpp external true`). " +
			"If VPP still runs while disconnected, it continues policing with the previous limits. " +
			"The finding clears when VPP connects and the traffic control configuration applies, or when traffic control leaves VPP.",
		Examples: []string{"ze show doctor", trafficShowWarnings, pendingFix},
	}); err != nil {
		panic("BUG: traffic: register pending diagnostic code: " + err.Error())
	}
	if err := diagnostic.RegisterEventCode(diagnostic.EventCode{Code: CodeDoctorTrafficPending}); err != nil {
		panic("BUG: traffic: register pending event code: " + err.Error())
	}
}

// registerReapplyCode registers the finding ReapplyBackend raises. Called once,
// from this package's init.
func registerReapplyCode() {
	if err := diagnostic.Register(diagnostic.CodeMeta{
		Code:        codeDoctorTrafficReapply,
		Title:       "Restarted dataplane did not take its traffic control back",
		Description: "The dataplane restarted while Ze kept running, which removes every policer, and applying the running `traffic control` config again failed. Traffic passes with no rate limit until it is applied. The finding holds the dataplane's answer. When it is corrected, run `ze request plugin restart traffic`. That takes no limit from an L2TP or PPPoE session, because only `backend kernel` holds the limits of a session, and this finding is about `backend vpp`. An interface that does not exist is left out, and has the finding `doctor-traffic-interface-missing`. The finding clears when an apply succeeds.",
		Examples:    []string{"ze show doctor", reapplyFix, "ze show diagnostic " + codeDoctorTrafficReapply},
	}); err != nil {
		panic("BUG: traffic: register reapply diagnostic code: " + err.Error())
	}
	if err := diagnostic.RegisterEventCode(diagnostic.EventCode{Code: codeDoctorTrafficReapply}); err != nil {
		panic("BUG: traffic: register reapply event code: " + err.Error())
	}
}
