// Design: docs/guide/config-editor.md -- Commit Confirmed: the daemon owns the window
// Overview: confirm.go -- the window this record persists

package confirm

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"time"

	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/core/configtext"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/pkg/zefs"
)

// pendingRecord is the stored form of Pending. It is JSON so the rollback
// bytes, which are a whole config, need no framing of their own.
type pendingRecord struct {
	User     string    `json:"user"`
	Deadline time.Time `json:"deadline"`
	Rollback []byte    `json:"rollback"`
}

// StoreRecorder keeps the open window's record under
// meta/config/<name>/confirm-pending in the daemon's store, beside the config's
// version pointers, so a restarted daemon finds it (AC-19). Safe for concurrent
// use as far as the store is.
type StoreRecorder struct {
	store storage.Storage
	key   string
}

var _ Recorder = (*StoreRecorder)(nil)

// NewStoreRecorder returns the recorder for the config at configPath.
func NewStoreRecorder(store storage.Storage, configPath string) *StoreRecorder {
	return &StoreRecorder{store: store, key: zefs.KeyConfigConfirmPending.Key(filepath.Base(configPath))}
}

// Save writes p as the open window's record, replacing any earlier one.
func (r *StoreRecorder) Save(p Pending) error {
	encoded, err := json.Marshal(pendingRecord(p))
	if err != nil {
		return fmt.Errorf("encode confirmed-commit record: %w", err)
	}
	if err := r.store.WriteKey(r.key, encoded); err != nil {
		return fmt.Errorf("persist confirmed-commit record: %w", err)
	}
	return nil
}

// Clear removes the record. No record is not an error.
func (r *StoreRecorder) Clear() error {
	err := r.store.RemoveKey(r.key)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("clear confirmed-commit record: %w", err)
	}
	return nil
}

// StagedReloadRevert is a running daemon's revert of an unconfirmed commit:
// the rollback is staged as the candidate of configPath and accepted through
// reload, the same reload a commit uses, so the daemon runs it before it is
// promoted. A reload that fails would leave that candidate staged, so it is
// cleared, and unwind answers the revert's error from the reload's refusal and
// the clearing's own error (nil when the candidate was cleared). A reload that
// panics answers nothing, and its candidate is cleared on the way out, so that the
// next try can stage the rollback again. The running
// daemon (cmd/ze/hub confirmRevert) and the headless editor harness's
// simulated daemon (internal/component/cli/testing) both revert through it.
//
// No operator decides a revert, so it stages through the store's machine
// entry: a device that joined a fleet while its window was open still reverts
// (storage.StageMachineCandidate).
func StagedReloadRevert(store storage.Storage, configPath string, reload func() error, unwind func(refusal, cleanup error) error) Reverter {
	return func(rollback []byte) error {
		if _, err := storage.StageMachineCandidate(store, configPath, rollback, time.Now()); err != nil {
			return fmt.Errorf("revert unconfirmed commit: %w", err)
		}
		answered := false
		defer func() {
			if answered {
				return
			}
			if err := storage.ClearCandidate(store, configPath); err != nil {
				confirmLog.Error("a Ze defect stopped the revert of a commit, and its candidate stays staged, so Ze cannot try the revert again until it restarts",
					"source", configPath, "error", err, "code", CodeDoctorCommitStuck)
			}
		}()
		err := reload()
		answered = true
		if err != nil {
			return unwind(fmt.Errorf("revert unconfirmed commit: %w", err), storage.ClearCandidate(store, configPath))
		}
		return nil
	}
}

// WriteOutsideRecorded is WriteOutside for a writer that runs outside the
// daemon, such as `ze config rollback`, and so cannot reach its window: it
// reads the window's persisted record for configPath instead. store MUST be
// opened as the store's owner (storage.Open): the owner lock refuses the open
// while a daemon runs, so no daemon can open a window between the check and
// apply, and a record found here is one a daemon left when it stopped during
// a window. That daemon reverts the window when it next starts, which would
// wipe the write, so the write is refused with StoppedWindowError. A record
// that cannot be read refuses too, because the write could not be shown safe.
func WriteOutsideRecorded(store storage.Storage, configPath string, apply func() error) error {
	pending, err := NewStoreRecorder(store, configPath).Load()
	if err != nil {
		return err
	}
	if pending != nil {
		return &StoppedWindowError{Owner: pending.User, ConfigPath: configPath}
	}
	return apply()
}

// StoppedWindowError refuses a write made outside the daemon while the store
// holds the record of a window a stopped daemon left open. Nobody can accept
// or abort that window until the daemon runs again, so the remedy it names is
// to start the daemon, whose boot reverts the window.
type StoppedWindowError struct {
	Owner      string
	ConfigPath string
}

func (e *StoppedWindowError) Error() string {
	return e.OperatorError().Error()
}

// OperatorError is the recorded window's complete recovery refusal. Its fix
// starts the selected configuration; no offline write can resolve the window.
func (e *StoppedWindowError) OperatorError() *opererr.Error {
	return opererr.New("a confirmed commit by "+e.Owner+" was not confirmed before the daemon stopped.",
		"That commit is reverted when the daemon starts, and the revert would undo this change.\n"+
			"Start the daemon to revert the commit, then make this change from its config editor:",
		"ze start "+configtext.QuoteCommandWord(e.ConfigPath))
}

// Unwrap exposes the native refusal while keeping this recorded-window error
// available to callers that judge its type or identity.
func (e *StoppedWindowError) Unwrap() error { return e.OperatorError() }

// Load reads the record a stopped daemon left. It answers nil only when no
// record exists; a record that does not decode, or names no user or deadline,
// is an error, because reading it as "no window" would boot the unconfirmed
// config.
func (r *StoreRecorder) Load() (*Pending, error) {
	encoded, err := r.store.ReadKey(r.key)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil //nolint:nilnil // nil record, nil error: no window was open
	}
	if err != nil {
		return nil, fmt.Errorf("read confirmed-commit record: %w", err)
	}
	var record pendingRecord
	if err := json.Unmarshal(encoded, &record); err != nil {
		return nil, fmt.Errorf("decode confirmed-commit record %s: %w", r.key, err)
	}
	if record.User == "" {
		return nil, fmt.Errorf("confirmed-commit record %s names no user", r.key)
	}
	if record.Deadline.IsZero() {
		return nil, fmt.Errorf("confirmed-commit record %s has no deadline", r.key)
	}
	pending := Pending(record)
	return &pending, nil
}
