// Design: docs/guide/config-editor.md -- Commit Confirmed: the daemon owns the window
// Related: main.go -- runYANGConfig starts the window; boot recovers it
// Related: session_editor.go -- newSessionEditor hands the window to session editors

package hub

import (
	"context"
	"encoding/json"
	"fmt"
	"sync/atomic"

	"github.com/ze-software/ze/internal/component/config/confirm"
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/component/config/transaction"
	txevents "github.com/ze-software/ze/internal/component/config/transaction/events"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/slogutil"
)

// daemonConfirmWindow is the running daemon's confirmed-commit window, or nil
// before runYANGConfig starts it and after it stops. The SSH session factory
// registers before the window exists, so new editors resolve this public
// pointer. The mutation runtime keeps its own bound window through shutdown.
// One process runs one daemon, so there is one window.
var daemonConfirmWindow atomic.Pointer[confirm.Window]

// confirmRevertContext is the context of the reload that ends the window at its
// deadline or on an abort. It says that the reload brings an earlier config back.
func confirmRevertContext() context.Context {
	return transaction.WithReloadOrigin(withReloadTrigger(context.Background(), "confirm-revert"),
		transaction.ReloadOrigin{Cause: transaction.ReloadReverts})
}

// withOpenWindow adds the number of the open window to the origin of a reload.
// Every reload reads it, whoever started it: a revert undoes them all.
func withOpenWindow(ctx context.Context) context.Context {
	window := daemonConfirmWindow.Load()
	if window == nil {
		return ctx
	}
	origin := transaction.ReloadOriginFrom(ctx)
	origin.Trial = window.Trial()
	return transaction.WithReloadOrigin(ctx, origin)
}

// startConfirmWindow starts the window for the daemon's config and publishes
// it to session editors. It answers nil, starting nothing, with no store or
// for a config read from stdin, which has nothing to revert to. The caller
// MUST call stopConfirmWindow with the answer.
func startConfirmWindow(store storage.Storage, configPath string, reload func() error) *confirm.Window {
	if store == nil {
		return nil
	}
	if configPath == "" || configPath == "-" {
		return nil
	}
	recorder := &announcingRecorder{
		Recorder:   confirm.NewStoreRecorder(store, configPath),
		store:      store,
		configPath: configPath,
	}
	window := confirm.NewWindow(confirmRevert(store, configPath, reload), recorder)
	recorder.trial = window.Trial // Before the first request to the window, which its worker reads.
	if activeRescue.Load() != nil {
		window.SetRescueGate(newRescueGate(store))
	}
	if reg := registry.GetMetricsRegistry(); reg != nil {
		confirm.SetPanicMetrics(reg)
	}
	daemonConfirmWindow.Store(window)
	return window
}

// announcingRecorder is the recorder of the daemon's window. The window clears
// its record exactly when it is over, so a component that keeps state for the
// window learns the end from here.
type announcingRecorder struct {
	confirm.Recorder
	store      storage.Storage
	configPath string
	trial      func() uint64
}

// Clear deletes the record, moves the recovery pointer to the settled active
// version (unless in rescue mode), and then publishes the end of the window.
// An error of the event or pointer update does not keep the window open: its
// record is gone.
func (r *announcingRecorder) Clear() error {
	if err := r.Recorder.Clear(); err != nil {
		return err
	}
	if recErr := recordRecoveryIfSettled(r.store, r.configPath, nil); recErr != nil {
		slogutil.Logger("daemon").Warn("confirmed commit: could not record recovery config pointer after window ended", "source", r.configPath, "error", recErr, "code", diagnostic.CodeDoctorInternalDefect)
	}
	bus := registry.GetEventBus()
	if bus == nil {
		return nil
	}
	payload, err := json.Marshal(transaction.TrialEndedEvent{Trial: r.trial()})
	if err == nil {
		_, err = bus.Emit(txevents.Namespace, txevents.EventTrialEnded, string(payload))
	}
	if err != nil {
		slogutil.Logger("daemon").Warn("confirmed commit: could not tell the components that the window is over", "err", err,
			"code", diagnostic.CodeDoctorInternalDefect)
		report.RaiseError("hub", diagnostic.CodeDoctorInternalDefect, "confirmed commit",
			report.FitMessage("could not tell the components that the window of a confirmed commit is over: "+err.Error()))
	}
	return nil
}

// stopConfirmWindow stops the worker of the window and then withdraws the
// window from session editors. A revert that runs ends first, and until then
// its reload reads its number from the window (withOpenWindow). A window still
// open stays recorded, so the next start reverts it (AC-19). It MUST run before
// the commit reloads close, because a revert reloads. A nil window and a second
// call are no-ops.
func stopConfirmWindow(window *confirm.Window) {
	if window == nil {
		return
	}
	window.Stop()
	daemonConfirmWindow.CompareAndSwap(window, nil)
}

// confirmRevert is the running daemon's revert: the rollback is staged and
// accepted through the reload a commit uses (confirm.StagedReloadRevert).
// Editor.Rollback is not used: it writes the config without the candidate and
// reload path (A-6).
func confirmRevert(store storage.Storage, configPath string, reload func() error) confirm.Reverter {
	return confirm.StagedReloadRevert(store, configPath, reload, func(refusal, cleanup error) error {
		// The reload's error already names the reload; the cleanup failure
		// goes above any fix line the refusal carries.
		return withUnwind(refusal, unwindStep{unwindCandidateCleanup, cleanup})
	})
}

// recoverConfirmWindow reverts a window the last daemon left open, before the
// config is read, so the restored config is the one that boots (AC-19). It
// runs beside recoverFileCommit.
func recoverConfirmWindow(store storage.Storage, configPath string) error {
	if store == nil {
		return nil
	}
	if configPath == "" || configPath == "-" {
		return nil
	}
	recorder := confirm.NewStoreRecorder(store, configPath)
	record, err := recorder.Load()
	if err != nil {
		return err
	}
	_, err = confirm.RecoverOnStart(record, restoreConfirmOnStart(store, configPath), recorder)
	return err
}

// restoreConfirmOnStart is the boot revert: with no daemon running yet there
// is nothing to reload, so the rollback is published the way a recovered
// config is (publishRecoveredConfig), which writes the explicit file too when
// the daemon runs one. A candidate the stopped daemon left is the interrupted
// commit the revert undoes, so it is cleared first.
func restoreConfirmOnStart(store storage.Storage, configPath string) confirm.Reverter {
	return func(rollback []byte) error {
		if err := storage.ClearCandidate(store, configPath); err != nil {
			return fmt.Errorf("revert unconfirmed commit: %w", err)
		}
		current, err := storage.ReadConfigSource(store, configPath)
		if err != nil {
			return fmt.Errorf("revert unconfirmed commit: %w", err)
		}
		if err := publishRecoveredConfig(store, configPath, current, rollback); err != nil {
			return fmt.Errorf("revert unconfirmed commit: %w", err)
		}
		return nil
	}
}
