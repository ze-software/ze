// Design: docs/architecture/storage-backends.md -- the installed active stamp selects restore recovery.
// Related: restore_manifest.go -- immutable native records held until publication settles.

package storage

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/pkg/zefs"
)

// ErrRestoreRecoveryRequired marks a configuration restore whose durable
// selection or materialization has not yet settled.
var ErrRestoreRecoveryRequired = errors.New("filter restore recovery required")

type looseRestoreInput struct {
	Path     string `json:"path"`
	Previous []byte `json:"previous"`
}

type restoreFirewallIntent struct {
	Backend string `json:"backend"`
	Receipt string `json:"receipt"`
}

type restoreIntent struct {
	Config           string                 `json:"config"`
	Stamp            string                 `json:"stamp"`
	ConfigDigest     string                 `json:"config-digest"`
	ManifestDigest   string                 `json:"manifest-digest"`
	PreviousActive   string                 `json:"previous-active"`
	PreviousRollback []byte                 `json:"previous-rollback"`
	HadRollback      bool                   `json:"had-rollback"`
	AdoptedRollback  string                 `json:"adopted-rollback,omitempty"`
	Loose            *looseRestoreInput     `json:"loose,omitempty"`
	Firewall         *restoreFirewallIntent `json:"firewall,omitempty"`
}

// RestoreSelectedConfig publishes a verified configuration and its selected
// inputs on a stopped target. The caller MUST hold offline ownership and
// admit the operation through the confirmed-commit guard.
func RestoreSelectedConfig(target Storage, configPath string, selected RestoreSelection) (string, error) {
	if selected.name == "" {
		return "", errors.New("restore source has no validated selection")
	}
	if err := recoverConfigFilterRestore(target, configPath); err != nil {
		return "", err
	}
	if !selected.HasFilterInputs() {
		return RestoreConfig(target, configPath, selected.data)
	}
	guard, err := target.AcquireLock(configPath)
	if err != nil {
		return "", err
	}
	blob, atomic := restoreBlobGuard(guard)

	intent, err := stageRestorePublication(target, guard, configPath, selected, true, nil)
	if err == nil {
		err = selectRestorePublication(target, guard, configPath, intent)
	}
	if atomic {
		if err != nil {
			return "", errors.Join(err, blob.release(blobReleaseDiscard))
		}
		if err := blob.release(blobReleaseAtomic); err != nil {
			if errors.Is(err, zefs.ErrAtomicPublicationUncertain) {
				return "", restoreRecoveryError(configPath, err)
			}
			return "", err
		}
		// The image containing the version, active pointer and all native
		// records is durable. Retirement is its own atomic housekeeping.
		if err := recoverConfigFilterRestore(target, configPath); err != nil {
			return "", err
		}
		return intent.Stamp, nil
	}
	if err == nil {
		err = retireRestoreIntent(guard, intent.Stamp)
	}
	if releaseErr := guard.Release(); releaseErr != nil {
		err = errors.Join(err, releaseErr)
	}
	if err != nil {
		return "", err
	}
	return intent.Stamp, nil
}

func stageRestorePublication(target Storage, guard WriteGuard, configPath string, selected RestoreSelection, prepareNative bool, firewall *restoreFirewallIntent) (restoreIntent, error) {
	var intent restoreIntent
	if err := refuseFrozenConfigLocked(target, guard, configPath); err != nil {
		return intent, err
	}
	if err := refuseConfigIntentLocked(guard, zefs.KeyConfigRestoreIntent.Key(), "filter restore"); err != nil {
		return intent, err
	}
	name := filepath.Base(configPath)
	if err := refuseConfigIntentLocked(guard, zefs.KeyConfigFileCommit.Key(name), "explicit file commit"); err != nil {
		return intent, err
	}
	_, exists, err := readPointerLocked(target, guard, configPath, pointerCandidate)
	if err != nil {
		return intent, err
	}
	if exists {
		return intent, ErrCandidateExists
	}
	previous, _, err := readPointerLocked(target, guard, configPath, pointerActive)
	if err != nil {
		return intent, err
	}
	rollback, hadRollback, err := readAdmissionKeyLocked(guard, zefs.KeyConfigRollback.Key(name))
	if err != nil {
		return intent, err
	}
	stamp, err := freeVersionTimeLocked(target, guard, configPath, time.Now(), time.Millisecond)
	if err != nil {
		return intent, err
	}
	var native []restoreInputRecord
	if prepareNative {
		native, err = prepareRestoreNativeInputs(guard, selected.inputs)
		if err != nil {
			return intent, err
		}
	}
	objects, err := buildRestoreObjects(FormatVersionStamp(stamp), selected.inputs, native)
	if err != nil {
		return intent, err
	}
	intent = restoreIntent{
		Config: name, Stamp: FormatVersionStamp(stamp), ConfigDigest: contentDigest(selected.data),
		ManifestDigest: contentDigest(objects.manifest), PreviousActive: previous, PreviousRollback: bytes.Clone(rollback),
		HadRollback: hadRollback,
		Firewall:    firewall,
	}
	var adopted []byte
	if previous == "" {
		adopted, intent.AdoptedRollback, err = prepareRestorePreviousMirror(target, guard, configPath, stamp)
		if err != nil {
			return restoreIntent{}, err
		}
	}
	if SourceMode(target) == ConfigSourceFile {
		previous, err := readRestoredConfigFile(target, configPath)
		if err != nil {
			return restoreIntent{}, err
		}
		intent.Loose = &looseRestoreInput{Path: configPath, Previous: previous}
	}
	encoded, err := json.Marshal(intent)
	if err != nil {
		return restoreIntent{}, err
	}
	if err := guard.WriteKey(zefs.KeyConfigRestoreIntent.Key(), encoded); err != nil {
		return restoreIntent{}, restoreRecoveryError(name, err)
	}
	if err := stageRestoreObjects(target, guard, configPath, stamp, selected.data, objects, intent.AdoptedRollback, adopted); err != nil {
		return intent, errors.Join(err, recoverRestoreIntent(target, guard, configPath, intent))
	}
	return intent, nil
}

func prepareRestorePreviousMirror(target Storage, guard WriteGuard, configPath string, candidate time.Time) ([]byte, string, error) {
	data, err := guard.ReadFile(configPath)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, "", nil
	}
	if err != nil {
		return nil, "", err
	}
	stamp, err := freeVersionTimeLocked(target, guard, configPath, candidate.Add(-time.Millisecond), -time.Millisecond)
	if err != nil {
		return nil, "", err
	}
	return bytes.Clone(data), FormatVersionStamp(stamp), nil
}

func stageRestoreObjects(target Storage, guard WriteGuard, configPath string, stamp time.Time, data []byte, objects restoreObjects, adoptedStamp string, adopted []byte) error {
	if adoptedStamp != "" {
		stamp, err := parseVersionStamp(adoptedStamp)
		if err != nil {
			return err
		}
		if err := guard.WriteVersion(configPath, adopted, stamp); err != nil {
			return err
		}
	}
	if err := guard.WriteVersion(configPath, data, stamp); err != nil {
		return err
	}
	version := FormatVersionStamp(stamp)
	if err := objects.write(guard, version); err != nil {
		return err
	}
	return writePointerLocked(target, guard, configPath, pointerCandidate, version)
}

func selectRestorePublication(target Storage, guard WriteGuard, configPath string, intent restoreIntent) error {
	candidate, err := readRestoreCandidate(target, guard, configPath, intent)
	if err != nil {
		return restoreRecoveryError(configPath, err)
	}
	if _, err := checkRestoreLooseFile(target, intent, candidate); err != nil {
		return errors.Join(err, recoverRestoreIntent(target, guard, configPath, intent))
	}
	if err := selectActiveVersionLocked(target, guard, configPath, intent.Stamp, intent.AdoptedRollback); err != nil {
		active, _, readErr := readPointerLocked(target, guard, configPath, pointerActive)
		if readErr != nil {
			return restoreRecoveryError(configPath, errors.Join(err, readErr))
		}
		if active != intent.Stamp {
			return errors.Join(err, recoverRestoreIntent(target, guard, configPath, intent))
		}
		if barrierErr := syncRestoreActivePointer(target, configPath); barrierErr != nil {
			return restoreRecoveryError(configPath, errors.Join(err, barrierErr))
		}
	}
	if err := settleSelectedRestore(target, guard, configPath, intent, candidate); err != nil {
		return restoreRecoveryError(configPath, err)
	}
	return nil
}

// recoverConfigFilterRestore settles an interrupted selected restore before
// consumers open their native filter keys. The caller MUST run it before
// ordinary candidate cleanup, file-commit recovery and daemon startup.
func recoverConfigFilterRestore(target Storage, configPath string) error {
	return RecoverConfigFilterRestoreBeforeStart(target, configPath, nil)
}

// RecoverConfigFilterRestoreBeforeStart first removes any candidate-only
// tables named by this live intent if the installed stamp kept the old config.
func RecoverConfigFilterRestoreBeforeStart(target Storage, configPath string, recoverFirewall func(backend, receipt string) error) error {
	if target == nil {
		return nil
	}
	switch configPath {
	case "", "-":
		return nil
	}
	guard, err := target.AcquireLock(configPath)
	if err != nil {
		return err
	}
	value, exists, err := readAdmissionKeyLocked(guard, zefs.KeyConfigRestoreIntent.Key())
	if err == nil && exists {
		var intent restoreIntent
		intent, err = decodeRestoreIntent(value, configPath)
		if err == nil {
			if intent.Firewall != nil {
				active, _, readErr := readPointerLocked(target, guard, configPath, pointerActive)
				err = readErr
				if err == nil && active == intent.PreviousActive {
					if recoverFirewall == nil {
						err = errors.New("the retained live restore needs its firewall recovery owner")
					} else {
						err = recoverFirewall(intent.Firewall.Backend, intent.Firewall.Receipt)
					}
				}
			}
			if err == nil {
				err = recoverRestoreIntent(target, guard, configPath, intent)
			}
		}
	}
	if blob, ok := restoreBlobGuard(guard); ok {
		mode := blobReleaseAtomic
		if err != nil {
			mode = blobReleaseDiscard
		}
		return restoreRecoveryError(configPath, errors.Join(err, blob.release(mode)))
	}
	return restoreRecoveryError(configPath, errors.Join(err, guard.Release()))
}

func restoreBlobGuard(held WriteGuard) (*guard, bool) {
	concrete, ok := held.(*guard)
	return concrete, ok && concrete.blobLock != nil
}

func decodeRestoreIntent(data []byte, configPath string) (restoreIntent, error) {
	var intent restoreIntent
	if err := json.Unmarshal(data, &intent); err != nil {
		return intent, err
	}
	if intent.Config != filepath.Base(configPath) {
		return intent, fmt.Errorf("the pending restore is for configuration %s", intent.Config)
	}
	if _, err := parseVersionStamp(intent.Stamp); err != nil {
		return intent, err
	}
	if err := validateRestoreDigest(intent.ConfigDigest); err != nil {
		return intent, fmt.Errorf("invalid configuration digest in pending filter publication: %w", err)
	}
	if err := validateRestoreDigest(intent.ManifestDigest); err != nil {
		return intent, fmt.Errorf("invalid manifest digest in pending filter publication: %w", err)
	}
	if intent.PreviousActive != "" {
		if _, err := parseVersionStamp(intent.PreviousActive); err != nil {
			return intent, err
		}
	}
	if intent.AdoptedRollback != "" {
		if _, err := parseVersionStamp(intent.AdoptedRollback); err != nil {
			return intent, err
		}
	}
	if intent.Firewall != nil {
		if intent.Firewall.Backend == "" {
			return intent, errors.New("pending filter restore has no firewall backend identity")
		}
		if len(intent.Firewall.Receipt) != 32 {
			return intent, errors.New("pending filter restore has an invalid firewall receipt identity")
		}
		if _, err := hex.DecodeString(intent.Firewall.Receipt); err != nil {
			return intent, err
		}
	}
	return intent, nil
}

func recoverRestoreIntent(target Storage, guard WriteGuard, configPath string, intent restoreIntent) error {
	active, _, err := readPointerLocked(target, guard, configPath, pointerActive)
	if err != nil {
		return err
	}
	switch active {
	case intent.Stamp:
		if err := syncRestoreActivePointer(target, configPath); err != nil {
			return err
		}
		candidate, err := readRestoreCandidate(target, guard, configPath, intent)
		if err != nil {
			return err
		}
		if err := settleSelectedRestore(target, guard, configPath, intent, candidate); err != nil {
			return err
		}
	case intent.PreviousActive:
		if err := withdrawRestorePublication(target, guard, configPath, intent); err != nil {
			return err
		}
	default:
		return fmt.Errorf("active version %q matches neither side of the pending restore", active)
	}
	return retireRestoreIntent(guard, intent.Stamp)
}

func readRestoreCandidate(target Storage, guard WriteGuard, configPath string, intent restoreIntent) ([]byte, error) {
	data, err := readVersionLocked(target, guard, configPath, intent.Stamp)
	if err != nil {
		return nil, err
	}
	if contentDigest(data) != intent.ConfigDigest {
		return nil, errors.New("restore candidate differs from the retained configuration digest")
	}
	return data, nil
}

func settleSelectedRestore(target Storage, guard WriteGuard, configPath string, intent restoreIntent, candidate []byte) error {
	manifest, err := readRestoreManifest(guard.ReadKey, intent.Stamp, intent.ManifestDigest)
	if err != nil {
		return err
	}
	if err := publishRestoreLooseFile(target, intent, candidate, candidate); err != nil {
		return err
	}
	if err := manifest.materialize(target, guard); err != nil {
		return err
	}
	if err := ensureRestoreMirror(target, guard, configPath, candidate); err != nil {
		return err
	}
	return clearOwnedRestoreCandidate(target, guard, configPath, intent.Stamp)
}

func ensureRestoreMirror(target Storage, guard WriteGuard, configPath string, candidate []byte) error {
	current, err := guard.ReadFile(configPath)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if err == nil && bytes.Equal(current, candidate) {
		return syncRestoreTreeKey(target, resolveKey(configPath))
	}
	return guard.WriteFile(configPath, candidate, 0o600)
}

func withdrawRestorePublication(target Storage, guard WriteGuard, configPath string, intent restoreIntent) error {
	if intent.Loose != nil {
		candidate, err := readRestoreCandidate(target, guard, configPath, intent)
		if errors.Is(err, fs.ErrNotExist) {
			// Staging may have stopped before it wrote the new version.
			candidate = intent.Loose.Previous
		} else if err != nil {
			return err
		}
		if err := publishRestoreLooseFile(target, intent, candidate, intent.Loose.Previous); err != nil {
			return err
		}
	}
	rollback := zefs.KeyConfigRollback.Key(intent.Config)
	if intent.HadRollback {
		if err := guard.WriteKey(rollback, intent.PreviousRollback); err != nil {
			return err
		}
	} else if err := removeRestoreKey(guard, rollback); err != nil {
		return err
	}
	if err := clearOwnedRestoreCandidate(target, guard, configPath, intent.Stamp); err != nil {
		return err
	}
	if _, err := removeVersionLocked(target, guard, configPath, intent.Stamp); err != nil {
		return err
	}
	if intent.AdoptedRollback != "" {
		_, err := removeVersionLocked(target, guard, configPath, intent.AdoptedRollback)
		return err
	}
	return nil
}

func clearOwnedRestoreCandidate(target Storage, guard WriteGuard, configPath, stamp string) error {
	current, exists, err := readPointerLocked(target, guard, configPath, pointerCandidate)
	if err != nil {
		return err
	}
	// refuse-by-default: guards recoverRestoreIntent -- staging or cleanup can stop with no candidate pointer to remove
	if !exists {
		return nil
	}
	if current != stamp {
		return fmt.Errorf("candidate %s does not belong to filter restore %s", current, stamp)
	}
	return clearPointerLocked(target, guard, configPath, pointerCandidate)
}

func retireRestoreIntent(guard WriteGuard, stamp string) error {
	// No key is removed while recovery can still need its bytes. Orphaned
	// private keys remain harmless if shutdown interrupts this cleanup.
	if err := removeRestoreKey(guard, zefs.KeyConfigRestoreIntent.Key()); err != nil {
		return err
	}
	manifestKey := zefs.KeyConfigRestoreManifest.Key(stamp)
	keys, err := guard.ListKeys(strings.TrimSuffix(manifestKey, "manifest"))
	if err != nil {
		return err
	}
	for _, key := range keys {
		if err := removeRestoreKey(guard, key); err != nil {
			return err
		}
	}
	return nil
}

func removeRestoreKey(guard WriteGuard, key string) error {
	err := guard.RemoveKey(key)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}

func syncRestoreActivePointer(target Storage, configPath string) error {
	return syncRestoreTreeKey(target, zefs.KeyConfigActive.Key(filepath.Base(configPath)))
}

func syncRestoreTreeKey(target Storage, key string) error {
	owned, ok := ownedStore(target)
	// refuse-by-default: guards settleSelectedRestore -- other Storage implementations own their write barriers
	if !ok {
		return nil
	}
	if owned.tree == nil {
		// A blob guard syncs on release, and memory has no directory entry.
		return nil
	}
	parent, _, err := owned.tree.parent(key, false)
	if err != nil {
		return err
	}
	return errors.Join(owned.tree.barrier(parent), parent.Close())
}

func checkRestoreLooseFile(target Storage, intent restoreIntent, candidate []byte) ([]byte, error) {
	if intent.Loose == nil {
		return nil, nil
	}
	path := intent.Loose.Path
	if !filepath.IsAbs(path) {
		return nil, fmt.Errorf("restore names invalid explicit configuration file %q", path)
	}
	if filepath.Base(path) != intent.Config {
		return nil, fmt.Errorf("restore names invalid explicit configuration file %q", path)
	}
	if SourceMode(target) == ConfigSourceFile && SourcePath(target) != path {
		return nil, fmt.Errorf("restore names another explicit configuration file %q", path)
	}
	if err := target.CheckName(path); err != nil {
		return nil, err
	}
	disk, err := readRestoredConfigFile(target, path)
	if err != nil {
		return nil, err
	}
	if !bytes.Equal(disk, candidate) && !bytes.Equal(disk, intent.Loose.Previous) {
		return nil, fmt.Errorf("explicit configuration file %s was edited externally, so its restore intent is retained", path)
	}
	return disk, nil
}

func publishRestoreLooseFile(target Storage, intent restoreIntent, candidate, wanted []byte) error {
	if intent.Loose == nil {
		return nil
	}
	disk, err := checkRestoreLooseFile(target, intent, candidate)
	if err != nil {
		return err
	}
	return publishRestoredConfigFile(target, intent.Loose.Path, disk, wanted)
}

func restoreRecoveryError(path string, err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, ErrRestoreRecoveryRequired) {
		return err
	}
	return opererr.Wrap(errors.Join(ErrRestoreRecoveryRequired, err),
		"the restore of "+path+" requires recovery",
		"the selected configuration and filter inputs cannot yet be confirmed as a complete policy",
		"ze start")
}
