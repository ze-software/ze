// Design: docs/architecture/hub-architecture.md -- explicit-file commit authority

package hub

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/ze-software/ze/internal/component/config/confirm"
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/pkg/zefs"
)

// fileCommit is durable before either authority is changed. A restart can finish
// this exact publication, but cannot overwrite a third value an operator wrote.
type fileCommit struct {
	Path     string `json:"path"`
	Expected []byte `json:"expected"`
	Content  []byte `json:"content"`
	Stamp    string `json:"stamp"`
}

func initializeConfigSource(store storage.Storage, path string, content []byte) error {
	if storage.SourceMode(store) != storage.ConfigSourceFile {
		_, _, err := storage.EnsureActiveVersion(store, path, content, time.Now())
		return err
	}
	return publishBootText(store, path, content)
}

// publishBootText makes content, which this start runs, the active version of
// path, and the version it replaces the rollback. It does nothing when content
// is the active version already. It is the publication of a text the stored
// configuration does not hold: the one of an explicit file, and the one of a
// pushed file (PushedTry.Record).
func publishBootText(store storage.Storage, path string, content []byte) error {
	active, err := storage.ReadActiveConfig(store, path)
	if err == nil {
		if bytes.Equal(active, content) {
			return nil
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	unresolved := err
	// The boot record is the daemon's own write, never an operator's change,
	// so it stages through the machine entry the freeze does not refuse.
	if _, err := storage.StageMachineCandidate(store, path, content, time.Now()); err != nil {
		return err
	}
	if err := storage.PromoteCandidate(store, path); err != nil {
		return err
	}
	// A repaired store keeps an active pointer whose version repair dropped.
	// Promotion left rollback where it was; the operator learns which stamp
	// would not resolve and which file replaced it.
	if errors.Is(unresolved, storage.ErrActiveUnresolved) {
		slogutil.Logger("config").Warn("rebuilt active config from explicit file", "code", diagnostic.CodeDoctorStoreIntegrity, "unresolved", unresolved.Error(), "source", path)
	}
	return nil
}

// bootRecordHold is nil in every shipped build. A test DUT build (zetest) sets
// it to hold the store's configuration lock for the duration ze.test.boot.record.hold
// names before the record writes, the way a record whose syncs wait behind
// another writer on a slow disk holds it (register_boot_record_hold_zetest.go).
var bootRecordHold func(storage.Storage)

// recordBootConfig is the boot record runYANGConfig starts once it serves. A
// failure is logged here, with the fix, and the record keeps it: every later
// config change is refused with it (storage.BootRecord), while the daemon keeps
// running the configuration it booted from.
func recordBootConfig(store storage.Storage, path string, content []byte) error {
	if bootRecordHold != nil {
		bootRecordHold(store)
	}
	err := initializeConfigSource(store, path, content)
	if err != nil {
		slogutil.Logger("config").Error("boot configuration not recorded in the store; configuration changes are refused until ze restarts", "code", diagnostic.CodeDoctorStoreIntegrity, "source", path, "error", err, "fix", "run `ze data check`, then restart ze")
		return err
	}
	recordBootRecovery(store, path)
	return nil
}

// recordBootRecovery is the last step of a boot record: the version that runs
// becomes the recovery version. A failure is logged and does not fail the
// record, because the configuration itself is recorded.
func recordBootRecovery(store storage.Storage, path string) {
	if err := recordRecoveryIfSettled(store, path, daemonConfirmWindow.Load()); err != nil {
		slogutil.Logger("config").Warn("could not record recovery config pointer after boot", "source", path, "error", err, "code", diagnostic.CodeDoctorInternalDefect)
	}
}

// awaitBootRecordAtStop holds a stop until the boot record has returned.
// MUST be called before the stop reports that ze stopped, so the report is true
// only once the store holds the boot configuration. The wait is not bounded:
// abandoning the record would leave the store naming the previous configuration
// for every offline reader. A record still running is announced first, because
// on a slow disk its syncs can hold the stop for many seconds. A second signal
// still forces the exit. The next start then records the same source, but sets
// the file of a pushed text aside (PushedTry), so the announcement says which.
func awaitBootRecordAtStop(record *storage.BootRecord, out io.Writer) {
	if record == nil {
		return
	}
	select {
	case <-record.Done():
		return
	default:
	}
	forced := "the next start records it"
	if try := activePushedTry.Load(); try != nil {
		forced = "the next start can then run the configuration before the pushed one, and keep the file as " + try.KeptPath
	}
	_, _ = io.WriteString(out, "Stopping: the store is still recording the boot configuration, because the disk is slow; waiting for it (Ctrl+C again to force, "+forced+")...\n") //nolint:errcheck // operator notice on stdout, nothing to do if it fails
	record.Wait()
}

// promoteConfigCandidate publishes a candidate the daemon authored: an SSH,
// web, API or managed commit, or a schema migration. With an explicit file it
// writes the candidate to that file through a file-commit intent, and refuses
// when the file no longer holds the accepted bytes. A candidate staged by
// SIGHUP or `request reload` (signalReload) is never published here: the
// operator wrote that file, so promoteSignalCandidate records it without
// touching the file.
func promoteConfigCandidate(store storage.Storage, path string) error {
	if storage.SourceMode(store) != storage.ConfigSourceFile {
		return storage.PromoteCandidate(store, path)
	}
	content, stamp, present, err := storage.ReadCandidateConfig(store, path)
	if err != nil {
		return err
	}
	if !present {
		return errors.New("explicit config commit has no candidate")
	}
	expected, err := storage.ReadActiveConfig(store, path)
	if err != nil {
		return err
	}
	disk, err := os.ReadFile(path) //nolint:gosec // explicit operator config path
	if err != nil {
		return err
	}
	if !bytes.Equal(disk, expected) {
		return fmt.Errorf("explicit config changed externally: %s; reload the file before committing", path)
	}
	intent := fileCommit{Path: path, Expected: expected, Content: content, Stamp: stamp}
	encoded, err := json.Marshal(intent)
	if err != nil {
		return err
	}
	key := zefs.KeyConfigFileCommit.Key(filepath.Base(path))
	if err := store.WriteKey(key, encoded); err != nil {
		return fmt.Errorf("persist explicit config commit intent: %w", err)
	}
	return recoverFileCommit(store, path)
}

// promoteSignalCandidate records the candidate signalReload staged from the
// config source (SIGHUP or `request reload`) as the accepted version, after
// its reload applied. It writes no
// file-commit intent and never writes the file, because the operator owns the
// file and the candidate was read from it. The file may have changed since the
// candidate was staged: that edit belongs to the SIGHUP that announced it,
// which stages the file again when this reload returns, so it neither fails
// nor rolls back this one. Comparing bytes cannot tell "unchanged" from
// "written back to the accepted bytes", which is how a reload once overwrote
// an operator's edit with its own candidate.
func promoteSignalCandidate(store storage.Storage, path string) error {
	return storage.PromoteCandidate(store, path)
}

// recoverFileCommit MUST run before stale-candidate cleanup and before the
// explicit source is read. An intent surviving pointer publication is harmless:
// the active bytes prove completion, then only the intent is retired.
func recoverFileCommit(store storage.Storage, path string) error {
	if store == nil {
		return nil
	}
	if path == "" || path == "-" {
		return nil
	}
	key := zefs.KeyConfigFileCommit.Key(filepath.Base(path))
	encoded, err := store.ReadKey(key)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var intent fileCommit
	if err := json.Unmarshal(encoded, &intent); err != nil {
		return fmt.Errorf("decode explicit config commit intent: %w", err)
	}
	if !filepath.IsAbs(intent.Path) || filepath.Base(intent.Path) != filepath.Base(path) || intent.Stamp == "" {
		return errors.New("invalid explicit config commit intent")
	}
	if storage.SourceMode(store) == storage.ConfigSourceFile {
		if intent.Path != path {
			return errors.New("explicit config commit intent names another source")
		}
	}
	// Ask the store's path mapper to enforce the selected folder boundary.
	// A missing active entry is valid here; an out-of-folder path is not.
	if _, err := store.ReadFile(intent.Path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("invalid explicit config commit source: %w", err)
	}
	candidate, stamp, present, err := storage.ReadCandidateConfig(store, path)
	if err != nil {
		return err
	}
	if present {
		if stamp != intent.Stamp || !bytes.Equal(candidate, intent.Content) {
			return errors.New("explicit config commit intent does not match candidate")
		}
	} else {
		active, readErr := storage.ReadActiveConfig(store, path)
		if readErr != nil {
			return readErr
		}
		if !bytes.Equal(active, intent.Content) {
			return errors.New("explicit config commit intent has neither candidate nor matching active version")
		}
	}
	disk, err := os.ReadFile(intent.Path) //nolint:gosec // recorded explicit source
	if err != nil {
		return err
	}
	if !bytes.Equal(disk, intent.Content) {
		if !bytes.Equal(disk, intent.Expected) {
			return fmt.Errorf("explicit config changed externally: %s; pending commit retained", intent.Path)
		}
		if err := storage.WriteConfigFile(store, intent.Path, intent.Content); err != nil {
			return fmt.Errorf("publish explicit config file: %w", err)
		}
	}
	if present {
		if err := storage.PromoteCandidate(store, path); err != nil {
			return fmt.Errorf("publish explicit config history (intent retained): %w", err)
		}
	}
	if err := store.RemoveKey(key); err != nil {
		return fmt.Errorf("retire explicit config commit intent: %w", err)
	}
	return nil
}

// commitRuntimeConfig commits content as the daemon's config through reload,
// the commit behind `update bgp config`, SSH upload and the web source editor.
// kind classifies whether the caller brings a change or a full-text
// replacement for the rescue gate. While window, the daemon's confirmed-commit
// window, is open it is refused with the window's refusal: the window's revert
// would wipe it (confirm.WriteOutside).
func commitRuntimeConfig(store storage.Storage, kind confirm.WriteKind, sourcePath, path string, expected, content []byte, reload func() error, window *confirm.Window) error {
	if store == nil {
		return errors.New("configuration commits require a persistent store")
	}
	if reload == nil {
		return errors.New("configuration commit has no daemon reload handler")
	}
	return confirm.WriteOutside(window, kind, func() error {
		return writeRuntimeConfig(store, sourcePath, path, expected, content, reload)
	})
}

// writeRuntimeConfig is commitRuntimeConfig once the window allows it.
func writeRuntimeConfig(store storage.Storage, sourcePath, path string, expected, content []byte, reload func() error) error {
	if err := recoverFileCommit(store, sourcePath); err != nil {
		return err
	}
	if path != sourcePath {
		return errors.New("configuration commit names a different daemon source")
	}
	current, err := storage.ReadConfigSource(store, path)
	if err != nil {
		return err
	}
	if !bytes.Equal(current, expected) {
		return errors.New("configuration changed since this edit began; reload before committing")
	}
	if _, err := storage.WriteCandidateVersion(store, path, content, time.Now()); err != nil {
		return err
	}
	return reload()
}

func publishRecoveredConfig(store storage.Storage, path string, expected, content []byte) error {
	current, err := storage.ReadConfigSource(store, path)
	if err != nil {
		return err
	}
	if !bytes.Equal(current, expected) {
		return errors.New("configuration changed externally during schema recovery")
	}
	if err := initializeConfigSource(store, path, expected); err != nil {
		return err
	}
	// A recovery at boot (a schema migration, the revert of an unconfirmed
	// commit) runs with no operator deciding it, on a managed device too, so
	// it stages through the machine entry the freeze does not refuse.
	if _, err := storage.StageMachineCandidate(store, path, content, time.Now()); err != nil {
		return err
	}
	return promoteConfigCandidate(store, path)
}

// Once intent exists, its candidate is recovery evidence, not stale editing
// state. Ordinary reload rejection may discard only an uncommitted candidate.
func clearUncommittedCandidate(store storage.Storage, path string) error {
	_, err := store.ReadKey(zefs.KeyConfigFileCommit.Key(filepath.Base(path)))
	if err == nil {
		return nil
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return storage.ClearCandidate(store, path)
}

func warnStorelessFeatures() {
	for _, feature := range []string{
		"configuration editing, drafts and history", "runtime state persistence",
		"persistent machine identity", "graceful-restart marker persistence",
		"stored SSH credentials and host keys", "managed configuration client",
		"managed configuration server", "web configuration editor",
		"persistent looking-glass certificates",
	} {
		fmt.Fprintf(os.Stderr, "warning: %s unavailable: stdin has no persistent store (run ze init first)\n", feature)
	}
}
