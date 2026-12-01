// Design: docs/architecture/storage-backends.md -- restore modes.
// Related: backup.go -- Backup writes the artifact a restore reads.
// Related: pointer.go -- the candidate and promote sequence a restore commits through.

package storage

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/pkg/zefs"
)

// ErrRestoreSource reports an artifact that holds no config a restore can
// select. The message names what the artifact does hold.
var ErrRestoreSource = errors.New("restore source")

// RestoreSource is the config a restore selected from an artifact.
type RestoreSource struct {
	Name string // the config name inside the artifact
	Data []byte // the bytes of its active version, or of its file/active mirror
}

// RestoreSelection binds parsed configuration bytes to their validated saved
// inputs. ReadRestoreSourceWithInputs is the only constructor.
type RestoreSelection struct {
	name   string
	data   []byte
	inputs []restoreInputRecord
}

// Name returns the selected name inside the artifact.
func (s RestoreSelection) Name() string { return s.name }

// Data returns a caller-owned copy of the selected configuration.
func (s RestoreSelection) Data() []byte { return slices.Clone(s.data) }

// HasFilterInputs reports whether selection retained any saved filter inputs.
func (s RestoreSelection) HasFilterInputs() bool { return len(s.inputs) != 0 }

// ReadRestoreSource checks the artifact at path and returns the config a
// config-mode restore commits. Selection follows the spec's R-4 order: the
// sourceName the operator named, else the artifact's only config, else the
// config named like the device, else a refusal that lists every name the
// artifact holds beside the device's name. The bytes are the selected
// config's active version, or its file/active mirror when the artifact has no
// pointer for it (a seed or a hand-built blob).
func ReadRestoreSource(path, sourceName, deviceName string) (RestoreSource, error) {
	var selected RestoreSource
	err := viewRestoreSource(path, sourceName, deviceName, openNode, func(_ Storage, name string, data []byte) error {
		selected = RestoreSource{Name: name, Data: data}
		return nil
	})
	return selected, err
}

// ReadRestoreSourceWithInputs verifies the selected configuration's saved
// filter data and owns it before releasing the archive. parse MUST use the
// available schema without executing programs named by the configuration.
func ReadRestoreSourceWithInputs(ctx context.Context, path, sourceName, deviceName string, parse RestoreSectionParser) (RestoreSelection, error) {
	if parse == nil {
		return RestoreSelection{}, errors.New("restore selection needs an available configuration schema")
	}
	var selected RestoreSelection
	err := viewRestoreSource(path, sourceName, deviceName, openNode, func(source Storage, name string, data []byte) error {
		inputs, err := selectRestoreInputs(ctx, source, data, parse)
		if err != nil {
			return opererr.Wrap(err, "cannot select saved filter inputs for configuration "+name+" in "+path,
				"restoring without those inputs could change the policy enforced by the destination",
				"ze data backup <new-backup-file>")
		}
		selected = RestoreSelection{name: name, data: data, inputs: inputs}
		return nil
	})
	return selected, err
}

func viewRestoreSource(path, sourceName, deviceName string, acquire func(*os.File, string, bool) (*os.File, error), use func(Storage, string, []byte) error) error {
	source, err := openBlobWithDescriptor(path, false, acquire, openCheckedBlobFile)
	if err != nil {
		return fmt.Errorf("restore %s: %w", path, err)
	}
	defer source.Close() //nolint:errcheck // read-only artifact handle.

	census, err := artifactConfigNames(source)
	if err != nil {
		return fmt.Errorf("restore %s: %w", path, err)
	}
	selected, err := selectRestoreName(census.names, sourceName, deviceName)
	if err != nil {
		return fmt.Errorf("restore %s: %w", path, err)
	}
	data, err := ReadActiveConfig(source, selected)
	if err != nil {
		return fmt.Errorf("restore %s: read config %s: %w", path, selected, err)
	}
	return use(source, selected, data)
}

// selectRestoreName applies R-4. A name is never guessed: every refusal lists
// what the artifact holds.
func selectRestoreName(names []string, sourceName, deviceName string) (string, error) {
	held := strings.Join(names, ", ")
	if len(names) == 0 {
		return "", fmt.Errorf("%w: the artifact holds no config", ErrRestoreSource)
	}
	if sourceName != "" {
		if slices.Contains(names, sourceName) {
			return sourceName, nil
		}
		return "", fmt.Errorf("%w: the artifact holds no config %s; it holds: %s", ErrRestoreSource, sourceName, held)
	}
	if len(names) == 1 {
		return names[0], nil
	}
	if slices.Contains(names, deviceName) {
		return deviceName, nil
	}
	return "", fmt.Errorf("%w: the artifact holds several configs (%s) and none is named %s like this device; select one with name <source-name>", ErrRestoreSource, held, deviceName)
}

// ArtifactConfigNames returns the sorted configuration names for the browser
// picker. Active pointers are authoritative. Mirror-only editor siblings of
// another name are omitted; standalone names remain accepted with any suffix.
// It reads the supplied handle and does not open or change another store.
func ArtifactConfigNames(source Storage) ([]string, error) {
	census, err := artifactConfigNames(source)
	if err != nil {
		return nil, err
	}
	all := make(map[string]bool, len(census.names))
	for _, name := range census.names {
		all[name] = true
	}
	names := make([]string, 0, len(census.names))
	for _, name := range census.names {
		if census.active[name] {
			names = append(names, name)
			continue
		}
		if artifactEditorRecord(name, all) {
			continue
		}
		names = append(names, name)
	}
	return names, nil
}

// artifactCensus keeps explicit active-pointer ownership beside the complete
// name list, so the browser and legacy restore share one key-grammar reader.
type artifactCensus struct {
	names  []string
	active map[string]bool
}

// artifactConfigNames preserves the restore reader's complete census: every
// active-pointer name and every active mirror, including editor-like names.
func artifactConfigNames(source Storage) (artifactCensus, error) {
	pointerPrefix := zefs.KeyConfigActive.Prefix()
	pointerSuffix := strings.TrimPrefix(zefs.KeyConfigActive.Pattern, pointerPrefix+"{name}")
	pointers, err := source.ListKeys(pointerPrefix)
	if err != nil {
		return artifactCensus{}, err
	}
	mirrorPrefix := zefs.KeyFileActive.Prefix()
	mirrors, err := source.ListKeys(mirrorPrefix)
	if err != nil {
		return artifactCensus{}, err
	}
	var names []string
	active := make(map[string]bool, len(pointers))
	for _, key := range pointers {
		name, ok := strings.CutSuffix(strings.TrimPrefix(key, pointerPrefix), pointerSuffix)
		if !ok {
			continue
		}
		if name == "" {
			continue
		}
		if strings.Contains(name, "/") {
			continue
		}
		names = append(names, name)
		active[name] = true
	}
	for _, key := range mirrors {
		name := strings.TrimPrefix(key, mirrorPrefix)
		if name == "" {
			continue
		}
		if strings.Contains(name, "/") {
			continue
		}
		names = append(names, name)
	}
	slices.Sort(names)
	return artifactCensus{names: slices.Compact(names), active: active}, nil
}

// RestoreConfig commits data as a new version of the config named
// deviceName, under one guard: the version is written, the active pointer
// moves to it, the previous active becomes rollback, and file/active/<name>
// mirrors the new bytes. Nothing else in the store changes. A pending
// candidate refuses with ErrCandidateExists, because promoting over it would
// discard an edit somebody staged. This is the offline path; a running daemon
// restores through its own reload so the new config is accepted before it is
// promoted.
func RestoreConfig(target Storage, deviceName string, data []byte) (stamp string, err error) {
	guard, err := target.AcquireLock(deviceName)
	if err != nil {
		return "", err
	}
	defer func() { err = releaseGuard(guard, err) }()

	return restoreConfigLocked(target, guard, deviceName, data)
}

// restoreConfigLocked is the versioned publication RestoreConfig and stored
// rollback share. The caller MUST hold guard until publication or withdrawal
// completes, and MUST run the daemon reload instead for its active source.
// HasActiveVersionWithGuard reports whether configPath has a recorded active
// version, for a caller that already holds the config lock. A config that has
// one is read through it (ReadActiveConfigWithGuard), so a writer that changes
// the config MUST record a version too, with CommitConfigWithGuard: a write to
// the plain file alone is invisible to the next reader.
func HasActiveVersionWithGuard(store Storage, guard WriteGuard, configPath string) (bool, error) {
	_, ok, err := readPointerLocked(store, guard, configPath, pointerActive)
	return ok, err
}

// CommitConfigWithGuard records data as a new version of configPath and makes
// it the active one, under a guard the caller already holds. It is what
// RestoreConfig does under its own guard: the previous active version becomes
// the rollback, and the plain active file is written with the same bytes. The
// caller MUST release guard for the commit to be published.
func CommitConfigWithGuard(target Storage, guard WriteGuard, configPath string, data []byte) (stamp string, err error) {
	return restoreConfigLocked(target, guard, configPath, data)
}

func restoreConfigLocked(target Storage, guard WriteGuard, deviceName string, data []byte) (stamp string, err error) {
	stamp, err = WriteCandidateVersionWithGuard(target, guard, deviceName, data, time.Now())
	if err != nil {
		return "", fmt.Errorf("restore config %s: %w", deviceName, err)
	}
	if err := promoteCandidateLocked(target, guard, deviceName); err != nil {
		// A written active pointer is the commit point: past it the version is
		// live and MUST stay. Before it, the candidate this restore staged is
		// withdrawn, so no later reload or startup applies a half-finished one.
		active, hasActive, readErr := readPointerLocked(target, guard, deviceName, pointerActive)
		if readErr != nil {
			return "", errors.Join(fmt.Errorf("restore config %s: %w", deviceName, err), readErr)
		}
		if hasActive {
			if active == stamp {
				return "", fmt.Errorf("restore config %s: %w", deviceName, err)
			}
		}
		clearErr := clearPointerLocked(target, guard, deviceName, pointerCandidate)
		_, removeErr := removeVersionLocked(target, guard, deviceName, stamp)
		return "", errors.Join(fmt.Errorf("restore config %s: %w", deviceName, err), clearErr, removeErr)
	}
	return stamp, nil
}
