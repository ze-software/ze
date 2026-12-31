// Design: docs/architecture/zefs-format.md -- transactional config pointers
// Related: storage.go -- Storage abstraction and version operations

package storage

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/pkg/zefs"
)

// ErrCandidateExists is returned when a new candidate would overwrite one already staged.
var ErrCandidateExists = errors.New("candidate config already staged")

// ErrActiveUnresolved marks a ReadActiveConfig failure where the active
// pointer EXISTS and names a version that does not resolve. It tells a
// repaired store apart from a store that never had an active version: both
// can carry fs.ErrNotExist, and only the first is a rebuild worth logging.
var ErrActiveUnresolved = errors.New("active config version does not resolve")

// pointerName identifies a named config version pointer.
type pointerName string

const (
	pointerActive    pointerName = "active"
	pointerCandidate pointerName = "candidate"
	pointerRollback  pointerName = "rollback"
	pointerRecovery  pointerName = "recovery"
)

func (p pointerName) valid() bool {
	switch p {
	case pointerActive, pointerCandidate, pointerRollback, pointerRecovery:
		return true
	default:
		// Pointer names can come from store keys; reject unknown names.
		return false
	}
}

// readPointer returns the timestamp stored in a named pointer.
func readPointer(store Storage, configPath string, pointer pointerName) (string, bool, error) {
	path, err := pointerPath(store, configPath, pointer)
	if err != nil {
		return "", false, err
	}
	data, err := store.ReadFile(path)
	if err != nil {
		if isNotExist(err) {
			return "", false, nil
		}
		return "", false, fmt.Errorf("read %s pointer: %w", pointer, err)
	}
	stamp := strings.TrimSpace(string(data))
	if _, err := parseVersionStamp(stamp); err != nil {
		return "", false, fmt.Errorf("read %s pointer: %w", pointer, err)
	}
	return stamp, true, nil
}

func writePointerLocked(store Storage, guard WriteGuard, configPath string, pointer pointerName, stamp string) error {
	path, err := pointerPath(store, configPath, pointer)
	if err != nil {
		return err
	}
	if _, err := parseVersionStamp(stamp); err != nil {
		return fmt.Errorf("write %s pointer: %w", pointer, err)
	}
	return guard.WriteFile(path, []byte(stamp+"\n"), 0o600)
}

// WriteCandidateVersion writes a timestamped candidate version and points candidate at it.
// It is the staging step of an operator's change, so it asks the freeze
// (WriteCandidateVersionWithGuard). A writer that is not an operator MUST use
// StageMachineCandidate.
func WriteCandidateVersion(store Storage, configPath string, data []byte, stamp time.Time) (stampStr string, err error) {
	guard, err := store.AcquireLock(configPath)
	if err != nil {
		return "", err
	}
	defer func() { err = releaseGuard(guard, err) }()
	return WriteCandidateVersionWithGuard(store, guard, configPath, data, stamp)
}

// WriteCandidateVersionWithGuard writes a candidate while the caller already holds the config lock.
//
// Every versioned write an operator makes passes here: a commit, an import, a
// restore and a rollback (restoreConfigLocked). So this is where the freeze
// is asked, before anything is written: a managed device's own stored
// configuration is refused with ErrConfigFrozen, and a refused write leaves
// no version and no candidate pointer (refuseFrozenConfigLocked, freeze.go).
func WriteCandidateVersionWithGuard(store Storage, guard WriteGuard, configPath string, data []byte, stamp time.Time) (stampStr string, err error) {
	if err := refuseFrozenConfigLocked(store, guard, configPath); err != nil {
		return "", err
	}
	return stageCandidateLocked(store, guard, configPath, data, stamp)
}

// StageMachineCandidate stages data as the candidate of configPath for a
// writer that is not an operator. It is WriteCandidateVersion without the
// freeze: it does not read meta/instance/managed, so it stages on a managed
// device too.
//
// The permitted callers are the writers that change a device's own
// configuration with no operator deciding it, all in cmd/ze/hub but the one
// in confirm:
//
//   - applyManagedPush: the hub's push, which is what a managed device follows,
//     an ordinary one and the revert its hub's operator decided, always
//     through StageMachineCandidateOver
//   - confirm.StagedReloadRevert: the revert of an unconfirmed commit on a
//     running daemon (cmd/ze/hub confirmRevert)
//   - publishRecoveredConfig: the same revert at boot (restoreConfirmOnStart)
//     and the schema recovery of a configuration an older Ze wrote
//   - publishBootText: the boot record of an explicit file, and the one of a
//     pushed file that Ze serves with
//
// StageSourceCandidate is the entry of the signal reload and skips the freeze
// the same way. An operator route (an editor commit, an import, a restore, a
// rollback, an upload) MUST NOT call either: it MUST stage through
// WriteCandidateVersion or WriteCandidateVersionWithGuard, so that a managed
// device refuses it. A machine writer the freeze refuses stops a managed
// device from following its hub or from recovering at boot.
func StageMachineCandidate(store Storage, configPath string, data []byte, stamp time.Time) (stampStr string, err error) {
	guard, err := store.AcquireLock(configPath)
	if err != nil {
		return "", err
	}
	defer func() { err = releaseGuard(guard, err) }()
	return stageCandidateLocked(store, guard, configPath, data, stamp)
}

// StageMachineCandidateOver is StageMachineCandidate for a machine writer that
// may replace only the configuration it decided to replace. Under the config
// lock of configPath, the lock every writer of that configuration takes, it
// reads the configuration active now (ReadActiveConfigWithGuard) and hands it
// to check, and it stages nothing when check refuses it, answering check's
// error as is. The read and the stage share the lock, so no commit lands
// between them; once staged, the candidate refuses every other stage until the
// reload promotes or clears it (ErrCandidateExists). check MUST NOT be nil and
// MUST NOT use store: it runs while the lock is held.
func StageMachineCandidateOver(store Storage, configPath string, data []byte, stamp time.Time, check func(active []byte) error) (stampStr string, err error) {
	guard, err := store.AcquireLock(configPath)
	if err != nil {
		return "", err
	}
	defer func() { err = releaseGuard(guard, err) }()
	active, err := ReadAuthorityConfigWithGuard(store, guard, configPath)
	if err != nil {
		return "", fmt.Errorf("read the active configuration of %s: %w", configPath, err)
	}
	if err := check(active); err != nil {
		return "", err
	}
	return stageCandidateLocked(store, guard, configPath, data, stamp)
}

// stageCandidateLocked writes the version and points candidate at it, for the
// operator entry once the freeze admitted it and for the machine entries. The
// caller MUST hold guard, the config lock of configPath.
func stageCandidateLocked(store Storage, guard WriteGuard, configPath string, data []byte, stamp time.Time) (stampStr string, err error) {
	if err := refuseConfigIntentLocked(guard, zefs.KeyConfigRestoreIntent.Key(), "filter restore"); err != nil {
		return "", restoreRecoveryError(configPath, err)
	}
	if _, ok, err := readPointerLocked(store, guard, configPath, pointerCandidate); err != nil || ok {
		if err != nil {
			return "", err
		}
		return "", ErrCandidateExists
	}
	stampStr, err = writeNewVersionLocked(store, guard, configPath, data, stamp)
	if err != nil {
		return "", err
	}
	if err := writePointerLocked(store, guard, configPath, pointerCandidate, stampStr); err != nil {
		_, removeErr := removeVersionLocked(store, guard, configPath, stampStr)
		return "", errors.Join(fmt.Errorf("write candidate pointer: %w", err), removeErr)
	}
	return stampStr, nil
}

// RecordVersion adds data to the history of configPath at stamp, or at the
// first free millisecond after it. WriteVersion replaces the entry its stamp
// names, so a writer that takes its stamp from the clock calls RecordVersion:
// two sessions writing in one millisecond then keep both versions. It takes the
// config lock, so a caller that holds it MUST call RecordVersionLocked instead.
// Safe for concurrent use.
func RecordVersion(store Storage, configPath string, data []byte, stamp time.Time) (err error) {
	guard, err := store.AcquireLock(configPath)
	if err != nil {
		return err
	}
	defer func() { err = releaseGuard(guard, err) }()
	return RecordVersionLocked(store, guard, configPath, data, stamp)
}

// RecordVersionLocked is RecordVersion for a caller that holds guard, the
// config lock of configPath, and MUST keep it until this returns.
func RecordVersionLocked(store Storage, guard WriteGuard, configPath string, data []byte, stamp time.Time) error {
	_, err := writeNewVersionLocked(store, guard, configPath, data, stamp)
	return err
}

// writeNewVersionLocked shares collision handling and content-addressed writes
// between candidate staging, artifact-only publication and backups
// (RecordVersionLocked). The caller MUST hold guard until it publishes the
// version or withdraws it on failure.
func writeNewVersionLocked(store Storage, guard WriteGuard, configPath string, data []byte, stamp time.Time) (stampStr string, err error) {
	stamp, err = freeVersionTimeLocked(store, guard, configPath, stamp, time.Millisecond)
	if err != nil {
		return "", err
	}
	if err := guard.WriteVersion(configPath, data, stamp); err != nil {
		return "", fmt.Errorf("add %s to the history: %w", configPath, err)
	}
	return FormatVersionStamp(stamp), nil
}

// freeVersionTimeLocked preserves every occupied raw history key, including an
// entry that cannot resolve. The caller MUST retain guard through its write.
// Both callers step by one millisecond, forward for a commit and backward for
// its adopted mirror. The fixed key census bounds the number of probes.
func freeVersionTimeLocked(store Storage, guard WriteGuard, configPath string, stamp time.Time, step time.Duration) (time.Time, error) {
	keys, err := guard.ListKeys(zefs.KeyFileVersion.Prefix())
	if err != nil {
		return time.Time{}, fmt.Errorf("allocate config version: list occupied keys: %w", err)
	}
	occupied := make(map[string]struct{}, len(keys))
	for _, key := range keys {
		occupied[key] = struct{}{}
	}
	// Each occupied key can block at most one probe in an ordinary timestamp
	// interval; one extra probe finds a free stamp. Refuse if a clock boundary
	// repeats formatted timestamps instead of searching without a bound.
	for range len(keys) + 1 {
		path, err := versionPath(store, configPath, FormatVersionStamp(stamp))
		if err != nil {
			return time.Time{}, err
		}
		if _, exists := occupied[path]; !exists {
			return stamp, nil
		}
		stamp = stamp.Add(step)
	}
	return time.Time{}, errors.New("allocate config version: occupied timestamp search exhausted")
}

// StageSourceCandidate stages the bound config source of configPath as the
// candidate, reading the source and writing the candidate under ONE hold of
// the config lock. It refuses with ErrCandidateExists when a candidate is
// already staged.
//
// The single hold is what keeps the staged bytes current. Every commit stages
// its own candidate and clears it only once the source holds the committed
// bytes, both under this lock, so a commit either ends before the source is
// read here or is refused afterwards by the candidate this stages. Reading the
// source before taking the lock let a whole commit land between the read and
// the write: the signal reload then staged and applied the configuration the
// commit had replaced, undoing it.
//
// It is the machine entry of the signal reload (cmd/ze/hub
// stageSIGHUPCandidate): it stages the bytes the source already holds, which
// changes nothing an operator decides here, so it does not ask the freeze. An
// operator route that carries new bytes MUST NOT call it (StageMachineCandidate).
func StageSourceCandidate(store Storage, configPath string, stamp time.Time) (stampStr string, err error) {
	guard, err := store.AcquireLock(configPath)
	if err != nil {
		return "", err
	}
	defer func() { err = releaseGuard(guard, err) }()

	_, exists, err := readPointerLocked(store, guard, configPath, pointerCandidate)
	if err != nil {
		return "", err
	}
	if exists {
		return "", ErrCandidateExists
	}
	data, err := readSourceLocked(store, guard, configPath)
	if err != nil {
		return "", fmt.Errorf("read config source: %w", err)
	}
	return stageCandidateLocked(store, guard, configPath, data, stamp)
}

// readSourceLocked is ReadConfigSource for a caller holding the config lock:
// the stored source is read through the guard, because a Storage read of a
// blob waits for the blob mutex the guard holds. An explicit file is read from disk, which the lock does
// not cover, but every daemon write of it happens while a candidate is staged.
// AcquireLock already waited for the boot record, so no boot bytes are pending.
func readSourceLocked(store Storage, guard WriteGuard, configPath string) ([]byte, error) {
	switch SourceMode(store) {
	case ConfigSourceFile:
		if configPath != SourcePath(store) {
			return nil, errors.New("configuration path does not match the explicit source")
		}
		return os.ReadFile(configPath) //nolint:gosec // explicit operator-supplied config
	case ConfigSourceStored:
		return ReadAuthorityConfigWithGuard(store, guard, configPath)
	case ConfigSourceStdin:
		return nil, errors.New("stdin configuration has no reload source")
	case ConfigSourceUnspecified:
		return nil, errors.New("configuration source mode is unspecified")
	default:
		panic("BUG: unknown bound configuration source mode")
	}
}

// ReadActiveConfigWithGuard is ReadActiveConfig under a configuration guard.
// During a rescue it returns the running (earlier) version bytes. The caller
// MUST hold a guard from store and retain it while consuming the returned
// bytes. AcquireLock already waits for a pending boot record.
// Not safe for concurrent use with another operation on that guard.
func ReadActiveConfigWithGuard(store Storage, guard WriteGuard, configPath string) ([]byte, error) {
	if running, _, active := rescueRunningConfigFor(store, configPath); active {
		return running, nil
	}
	return ReadAuthorityConfigWithGuard(store, guard, configPath)
}

// ReadAuthorityConfigWithGuard reads the real stored active version under a
// configuration guard, bypassing any rescue running overlay. The caller MUST
// hold a guard from store and retain it while consuming the returned bytes.
// Not safe for concurrent use with another operation on that guard.
func ReadAuthorityConfigWithGuard(store Storage, guard WriteGuard, configPath string) ([]byte, error) {
	stamp, ok, err := readPointerLocked(store, guard, configPath, pointerActive)
	if err != nil {
		return nil, err
	}
	if !ok {
		return guard.ReadFile(configPath)
	}
	data, err := readVersionLocked(store, guard, configPath, stamp)
	if err != nil {
		return nil, fmt.Errorf("%w: %s names %s: %w", ErrActiveUnresolved, activePointerKey(configPath), stamp, err)
	}
	return data, nil
}

// EnsureActiveVersion writes the current config as a version and points active at it
// when a legacy config has no active pointer yet.
func EnsureActiveVersion(store Storage, configPath string, data []byte, stamp time.Time) (stampStr string, wrote bool, err error) {
	guard, err := store.AcquireLock(configPath)
	if err != nil {
		return "", false, err
	}
	defer func() { err = releaseGuard(guard, err) }()

	existing, ok, err := readPointerLocked(store, guard, configPath, pointerActive)
	if err != nil || ok {
		return existing, false, err
	}

	stampStr = FormatVersionStamp(stamp)
	if err := guard.WriteVersion(configPath, data, stamp); err != nil {
		return "", false, fmt.Errorf("write active version: %w", err)
	}
	if err := writePointerLocked(store, guard, configPath, pointerActive, stampStr); err != nil {
		_, removeErr := removeVersionLocked(store, guard, configPath, stampStr)
		return "", false, errors.Join(fmt.Errorf("write active pointer: %w", err), removeErr)
	}
	return stampStr, true, nil
}

// readVersion reads a timestamped config version through its object.
func readVersion(store Storage, configPath, stamp string) ([]byte, error) {
	data, err := store.ReadVersion(configPath, stamp)
	if err != nil {
		return nil, fmt.Errorf("read config version %s: %w", stamp, err)
	}
	return data, nil
}

// ClearCandidate removes the transient pointer and an otherwise unreferenced
// version, and that version's object when no remaining entry names it. A
// candidate whose entry is already absent (a repaired store) clears cleanly.
func ClearCandidate(store Storage, configPath string) (err error) {
	guard, err := store.AcquireLock(configPath)
	if err != nil {
		return err
	}
	defer func() { err = releaseGuard(guard, err) }()
	return clearCandidateLocked(store, guard, configPath)
}

// clearCandidateLocked is ClearCandidate for a caller that holds guard, the
// config lock of configPath.
func clearCandidateLocked(store Storage, guard WriteGuard, configPath string) error {
	if err := refuseConfigIntentLocked(guard, zefs.KeyConfigRestoreIntent.Key(), "filter restore"); err != nil {
		return restoreRecoveryError(configPath, err)
	}
	stamp, ok, err := readPointerLocked(store, guard, configPath, pointerCandidate)
	if err != nil || !ok {
		return err
	}
	if err := clearPointerLocked(store, guard, configPath, pointerCandidate); err != nil {
		return err
	}
	_, err = removeVersionLocked(store, guard, configPath, stamp)
	return err
}

// ReadCandidateConfigWithGuard reads the staged candidate under a configuration
// guard. staged is false when there is none, and also when the version it names
// is gone from a repaired store: that candidate holds no text, and
// ClearCandidate clears it. The caller MUST hold a guard from store.
// Not safe for concurrent use with another operation on that guard.
func ReadCandidateConfigWithGuard(store Storage, guard WriteGuard, configPath string) (data []byte, staged bool, err error) {
	stamp, staged, err := readPointerLocked(store, guard, configPath, pointerCandidate)
	if err != nil {
		return nil, false, err
	}
	if !staged {
		return nil, false, nil
	}
	data, err = readVersionLocked(store, guard, configPath, stamp)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return data, true, nil
}

// ClearCandidateTextWithGuard is ClearCandidate for a caller that clears its own
// candidate only: it does nothing unless the staged text is the one that digest
// names, `sha256:` and 64 lowercase hex characters. The comparison and the
// removal share the hold of guard, so the candidate of another commit stays.
// It refuses while the commit of an explicit configuration file is half done
// (refuseHalfFileCommit). The caller MUST hold guard, the config lock of
// configPath.
func ClearCandidateTextWithGuard(store Storage, guard WriteGuard, configPath, digest string) error {
	wanted, err := entryDigest("the text of a commit", []byte(digest))
	if err != nil {
		return err
	}
	data, staged, err := ReadCandidateConfigWithGuard(store, guard, configPath)
	if err != nil {
		return err
	}
	// refuse-by-default: guards promoteCandidateLocked -- it clears the candidate that it publishes, so nothing is left to clear
	if !staged {
		return nil
	}
	if contentDigest(data) != wanted {
		return nil
	}
	if err := refuseHalfFileCommit(store, guard, configPath); err != nil {
		return err
	}
	return clearCandidateLocked(store, guard, configPath)
}

// ClearCandidateWithGuard is ClearCandidate for a caller that holds guard, the
// config lock of configPath. It clears a candidate whatever its text, also one
// whose version is gone, which ReadCandidateConfigWithGuard answers as none
// while its pointer still refuses every new candidate. The caller MUST know that
// nobody applies the candidate. It refuses while the commit of an explicit
// configuration file is half done (refuseHalfFileCommit).
func ClearCandidateWithGuard(store Storage, guard WriteGuard, configPath string) error {
	_, staged, err := readPointerLocked(store, guard, configPath, pointerCandidate)
	if err != nil {
		return err
	}
	if staged {
		if err := refuseHalfFileCommit(store, guard, configPath); err != nil {
			return err
		}
	}
	return clearCandidateLocked(store, guard, configPath)
}

// refuseHalfFileCommit refuses to clear a candidate that the commit of an
// explicit configuration file still needs. The file can hold the new text by
// then, and the next start finishes the commit from the candidate. Once the
// active pointer names the candidate, nothing needs it any more. The caller
// MUST hold guard, the config lock of configPath, and a candidate MUST be staged.
func refuseHalfFileCommit(store Storage, guard WriteGuard, configPath string) error {
	key := zefs.KeyConfigFileCommit.Key(filepath.Base(configPath))
	unfinished := refuseConfigIntentLocked(guard, key, "configuration file commit")
	if unfinished == nil {
		return nil
	}
	candidate, _, err := readPointerLocked(store, guard, configPath, pointerCandidate)
	if err != nil {
		return errors.Join(unfinished, err)
	}
	active, _, err := readPointerLocked(store, guard, configPath, pointerActive)
	if err != nil {
		return errors.Join(unfinished, err)
	}
	if active == candidate {
		return nil
	}
	return opererr.Wrap(unfinished,
		"the commit to "+configPath+" stopped before it was complete",
		"the file can already hold the new configuration, and ze finishes the commit when it starts",
		"restart ze")
}

// PromoteCandidate promotes candidate to active and stores the previous active in rollback.
func PromoteCandidate(store Storage, configPath string) (err error) {
	guard, err := store.AcquireLock(configPath)
	if err != nil {
		return err
	}
	defer func() { err = releaseGuard(guard, err) }()
	if err := refuseConfigIntentLocked(guard, zefs.KeyConfigRestoreIntent.Key(), "filter restore"); err != nil {
		return restoreRecoveryError(configPath, err)
	}
	return promoteCandidateLocked(store, guard, configPath)
}

// promoteCandidateLocked is PromoteCandidate for a caller that already holds
// the config lock, so a restore can write and promote under one guard.
func promoteCandidateLocked(store Storage, guard WriteGuard, configPath string) error {
	candidate, ok, err := readPointerLocked(store, guard, configPath, pointerCandidate)
	if err != nil {
		return err
	}
	if !ok {
		return errors.New("promote candidate: candidate pointer not set")
	}
	if err := promoteVersionLocked(store, guard, configPath, candidate); err != nil {
		return err
	}
	return clearPointerLocked(store, guard, configPath, pointerCandidate)
}

// promoteVersionLocked moves one stored version into active and rollback state
// without consuming a pending candidate. The caller MUST hold guard and either
// clear its own candidate or preserve the artifact's original candidate.
func promoteVersionLocked(store Storage, guard WriteGuard, configPath, candidate string) error {
	candidateData, err := readVersionLocked(store, guard, configPath, candidate)
	if err != nil {
		return err
	}
	if err := selectActiveVersionLocked(store, guard, configPath, candidate, ""); err != nil {
		return err
	}
	if err := guard.WriteFile(configPath, candidateData, 0o600); err != nil {
		slogutil.Logger("storage").Warn("mirror active config failed", "path", configPath, "error", err)
	}
	return nil
}

// selectActiveVersionLocked commits the active stamp without mirroring it.
// The caller MUST verify candidate content first and MUST settle the mirror.
// A retained restore may have already staged the adopted previous mirror.
func selectActiveVersionLocked(store Storage, guard WriteGuard, configPath, candidate, adopted string) error {
	active, hasActive, err := readPointerLocked(store, guard, configPath, pointerActive)
	if err != nil {
		return err
	}
	// A persisted active pointer is the commit point. Resuming after it MUST
	// preserve the previous rollback rather than replace it with candidate.
	if hasActive {
		if active == candidate {
			return nil
		}
	}
	// An active pointer whose version no longer resolves (repair dropped its
	// entry or object) is not a version anyone can go back to. Recording it
	// as rollback would overwrite the rollback that DOES resolve, so the
	// rollback pointer is left as it is. Any other failure aborts.
	preserveRollback := false
	if hasActive {
		if _, err := readVersionLocked(store, guard, configPath, active); err != nil {
			if !isNotExist(err) {
				return fmt.Errorf("promote candidate: resolve active %s: %w", active, err)
			}
			preserveRollback = true
		}
	}
	if !hasActive && adopted != "" {
		if _, err := readVersionLocked(store, guard, configPath, adopted); err != nil {
			return fmt.Errorf("promote candidate: read adopted rollback version: %w", err)
		}
		active, hasActive = adopted, true
	}
	if !hasActive {
		legacyData, readErr := guard.ReadFile(configPath)
		if readErr == nil {
			// The adopted config precedes the candidate in history. A pending
			// edit or older version may already occupy the previous millisecond,
			// so adoption must find a free earlier stamp rather than replace it.
			candidateTime, parseErr := parseVersionStamp(candidate)
			if parseErr != nil {
				return fmt.Errorf("promote candidate: %w", parseErr)
			}
			activeTime, timeErr := freeVersionTimeLocked(store, guard, configPath, candidateTime.Add(-time.Millisecond), -time.Millisecond)
			if timeErr != nil {
				return fmt.Errorf("promote candidate: allocate rollback version: %w", timeErr)
			}
			active = FormatVersionStamp(activeTime)
			if writeErr := guard.WriteVersion(configPath, legacyData, activeTime); writeErr != nil {
				return fmt.Errorf("promote candidate: write rollback version: %w", writeErr)
			}
			hasActive = true
		} else if !isNotExist(readErr) {
			return fmt.Errorf("promote candidate: read legacy active: %w", readErr)
		}
	}

	switch {
	case preserveRollback:
	case hasActive:
		if err := writePointerLocked(store, guard, configPath, pointerRollback, active); err != nil {
			return err
		}
	default:
		if err := clearPointerLocked(store, guard, configPath, pointerRollback); err != nil {
			return err
		}
	}
	return writePointerLocked(store, guard, configPath, pointerActive, candidate)
}

func readPointerLocked(store Storage, guard WriteGuard, configPath string, pointer pointerName) (string, bool, error) {
	path, err := pointerPath(store, configPath, pointer)
	if err != nil {
		return "", false, err
	}
	data, err := guard.ReadFile(path)
	if err != nil {
		if isNotExist(err) {
			return "", false, nil
		}
		return "", false, fmt.Errorf("read %s pointer: %w", pointer, err)
	}
	stamp := strings.TrimSpace(string(data))
	if _, err := parseVersionStamp(stamp); err != nil {
		return "", false, fmt.Errorf("read %s pointer: %w", pointer, err)
	}
	return stamp, true, nil
}

func clearPointerLocked(store Storage, guard WriteGuard, configPath string, pointer pointerName) error {
	path, err := pointerPath(store, configPath, pointer)
	if err != nil {
		return err
	}
	if err := guard.Remove(path); err != nil {
		if isNotExist(err) {
			return nil
		}
		return fmt.Errorf("clear %s pointer: %w", pointer, err)
	}
	return nil
}

// readVersionLocked is readVersion under a held guard. It reads through the
// guard's raw-key reader, because Storage.ReadVersion would wait forever on
// the lock this caller holds.
func readVersionLocked(store Storage, guard WriteGuard, configPath, stamp string) ([]byte, error) {
	path, err := versionPath(store, configPath, stamp)
	if err != nil {
		return nil, err
	}
	data, err := readVersionEntry(guard.ReadKey, path)
	if err != nil {
		return nil, fmt.Errorf("read config version %s: %w", stamp, err)
	}
	return data, nil
}

// removeVersionLocked deletes the history entry of configPath at stamp, then
// its object when no remaining entry of any name references it. It reports
// whether it deleted the entry. It deletes nothing, and reports false, when a
// pointer still names the stamp (the version is retained, entry and object)
// or when the entry is already absent. The object step runs only after a real
// deletion of an entry whose digest was read: a sweep regardless would delete
// the object of a version that is still there.
func removeVersionLocked(store Storage, guard WriteGuard, configPath, stamp string) (bool, error) {
	path, err := versionPath(store, configPath, stamp)
	if err != nil {
		return false, err
	}
	for _, pointer := range []pointerName{pointerActive, pointerRollback, pointerRecovery, pointerCandidate} {
		reference, present, err := readPointerLocked(store, guard, configPath, pointer)
		if err != nil {
			return false, err
		}
		if present {
			if reference == stamp {
				return false, nil
			}
		}
	}
	value, err := guard.ReadKey(path)
	if err != nil {
		if isNotExist(err) {
			return false, nil
		}
		return false, fmt.Errorf("remove config version %s: %w", stamp, err)
	}
	// A malformed entry names no object, so its removal has nothing to sweep;
	// `ze data check` reports any object it leaves unreferenced.
	digest, digestErr := entryDigest(path, value)
	if err := guard.RemoveKey(path); err != nil {
		if isNotExist(err) {
			return false, nil
		}
		return false, fmt.Errorf("remove config version %s: %w", stamp, err)
	}
	if digestErr != nil {
		return true, nil //nolint:nilerr // the entry is deleted; a malformed value names no object to sweep
	}
	return true, sweepObject(guard, digest)
}

func releaseGuard(guard WriteGuard, err error) error {
	if releaseErr := guard.Release(); releaseErr != nil {
		return errors.Join(err, fmt.Errorf("release storage lock: %w", releaseErr))
	}
	return err
}

// HasActivePointer reports whether configPath has an active pointer. A config
// that has one is read through it (ReadActiveConfig), so a raw write of its
// file key is shadowed: a writer that replaces such a config MUST go through
// RestoreConfig. A pointer that cannot be read is an error, never "no pointer".
func HasActivePointer(store Storage, configPath string) (bool, error) {
	_, pointed, err := readPointer(store, configPath, pointerActive)
	if err != nil {
		return false, fmt.Errorf("active pointer of %s: %w", configPath, err)
	}
	return pointed, nil
}

// ReadActiveConfig reads the config referenced by the active pointer, falling back to legacy active storage.
//
// While the boot record is pending (boot_record.go) the bound name answers the
// bytes the daemon booted from: they are the accepted configuration before
// they are durable. During a rescue it answers the running (earlier) version.
func ReadActiveConfig(store Storage, configPath string) ([]byte, error) {
	data, _, _, err := ReadActiveConfigStamped(store, configPath)
	return data, err
}

// ReadActiveConfigStamped is ReadActiveConfig that also answers the stamp of
// the version the active pointer names, from the same pointer read, so the
// bytes and the time always belong to one version. The stamp is when that
// version was written into the store: a commit writes the version it then
// points at, and a rollback points again at a version written earlier, whose
// stamp is that earlier time. stamped is false when no stamp describes the
// bytes: no active pointer (the plain file), or a pending boot record (the
// bytes the daemon booted from, not yet a version). During a rescue it answers
// the running (earlier) version and its stamp.
func ReadActiveConfigStamped(store Storage, configPath string) (data []byte, stamp time.Time, stamped bool, err error) {
	if booted, pending := pendingBootConfig(store, configPath); pending {
		return booted, time.Time{}, false, nil
	}
	if running, runningStamp, active := rescueRunningConfigFor(store, configPath); active {
		return running, runningStamp, !runningStamp.IsZero(), nil
	}
	return ReadAuthorityConfigStamped(store, configPath)
}

// ReadAuthorityConfig reads the real stored active version, bypassing any
// rescue running overlay. Callers that judge the text on trial (reload,
// managed hold, pre-replace comparison) MUST use this or ReadConfigSource.
func ReadAuthorityConfig(store Storage, configPath string) ([]byte, error) {
	data, _, _, err := ReadAuthorityConfigStamped(store, configPath)
	return data, err
}

// ReadAuthorityConfigStamped is ReadAuthorityConfig that also answers the
// stamp of the version the active pointer names, bypassing any rescue running
// overlay.
func ReadAuthorityConfigStamped(store Storage, configPath string) (data []byte, stamp time.Time, stamped bool, err error) {
	if booted, pending := pendingBootConfig(store, configPath); pending {
		return booted, time.Time{}, false, nil
	}
	pointed, ok, err := readPointer(store, configPath, pointerActive)
	if err != nil {
		return nil, time.Time{}, false, err
	}
	if !ok {
		data, err = store.ReadFile(configPath)
		return data, time.Time{}, false, err
	}
	data, err = store.ReadVersion(configPath, pointed)
	if err != nil {
		// An existing active pointer never falls back to the mirror: the
		// error names the pointer and the stamp that did not resolve, and
		// keeps fs.ErrNotExist when the entry or object is absent.
		return nil, time.Time{}, false, fmt.Errorf("%w: %s names %s: %w", ErrActiveUnresolved, activePointerKey(configPath), pointed, err)
	}
	stamp, err = parseVersionStamp(pointed)
	if err != nil {
		return nil, time.Time{}, false, fmt.Errorf("%s names %s, which is not a version stamp: %w", activePointerKey(configPath), pointed, err)
	}
	return data, stamp, true, nil
}

// activePointerKey names the active pointer of configPath for an error.
func activePointerKey(configPath string) string {
	return zefs.KeyConfigActive.Key(filepath.Base(configPath))
}

// ReadCandidateConfig reads the config version referenced by candidate.
//
// While the boot record is pending the bound name has no candidate: boot
// cleared any stale one, and the record's own transient candidate is not one.
func ReadCandidateConfig(store Storage, configPath string) ([]byte, string, bool, error) {
	if _, pending := pendingBootConfig(store, configPath); pending {
		return nil, "", false, nil
	}
	stamp, ok, err := readPointer(store, configPath, pointerCandidate)
	if err != nil || !ok {
		return nil, "", ok, err
	}
	data, err := readVersion(store, configPath, stamp)
	if err != nil {
		return nil, "", false, err
	}
	return data, stamp, true, nil
}

func pointerPath(backing Storage, configPath string, pointer pointerName) (string, error) {
	// The interface method reaches the store through every embedding wrapper.
	if err := backing.CheckName(configPath); err != nil {
		return "", err
	}
	if !pointer.valid() {
		return "", fmt.Errorf("unknown config pointer %q", pointer)
	}
	name := filepath.Base(configPath)
	if err := ValidKey(name); err != nil {
		return "", err
	}
	if strings.Contains(name, "..") {
		return "", fmt.Errorf("invalid config name %q", name)
	}
	switch pointer {
	case pointerActive:
		return zefs.KeyConfigActive.Key(name), nil
	case pointerCandidate:
		return zefs.KeyConfigCandidate.Key(name), nil
	case pointerRollback:
		return zefs.KeyConfigRollback.Key(name), nil
	case pointerRecovery:
		return zefs.KeyConfigRecovery.Key(name), nil
	default:
		panic("BUG: validated config pointer is unknown")
	}
}

func versionPath(backing Storage, configPath, stamp string) (string, error) {
	if err := backing.CheckName(configPath); err != nil {
		return "", err
	}
	name := filepath.Base(configPath)
	if err := ValidKey(name); err != nil {
		return "", err
	}
	if strings.Contains(name, "..") {
		return "", fmt.Errorf("invalid config name %q", name)
	}
	if _, err := parseVersionStamp(stamp); err != nil {
		return "", fmt.Errorf("config version path: %w", err)
	}
	return zefs.KeyFileVersion.Key(stamp, name), nil
}

func isNotExist(err error) bool {
	return errors.Is(err, fs.ErrNotExist) || errors.Is(err, os.ErrNotExist)
}
