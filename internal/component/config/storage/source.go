// Design: docs/architecture/hub-architecture.md -- explicit configuration authority

package storage

import (
	"errors"
	"os"
	"slices"
	"sync/atomic"
	"time"
)

// ConfigSource states which input remains authoritative throughout a daemon run.
type ConfigSource uint8

const (
	ConfigSourceUnspecified ConfigSource = iota
	ConfigSourceStored
	ConfigSourceFile
	ConfigSourceStdin
)

// rescueRunningConfig holds the earlier accepted configuration bytes and stamp
// served to active readers while the daemon runs in rescue mode.
type rescueRunningConfig struct {
	data  []byte
	stamp time.Time
}

// configStore carries source identity on the same owned handle every runtime
// consumer borrows. Embedding retains raw keys, observer and lifetime ownership.
type configStore struct {
	Storage
	path string
	mode ConfigSource
	// boot is the pending boot record (boot_record.go), nil when none is armed.
	boot atomic.Pointer[BootRecord]
	// rescueRunning holds the earlier accepted version bytes and stamp while
	// the daemon runs in rescue mode. Active readers answer it; authority
	// readers, raw ReadFile, and Exists bypass it so the refused text remains
	// visible where expected.
	rescueRunning atomic.Pointer[rescueRunningConfig]
	// recovery is installed by the outer launcher before any daemon borrower.
	// The launcher seals and withdraws it before releasing store ownership.
	recovery atomic.Pointer[RecoveryAdmission]
}

// covers reports whether a lock or read of path concerns the bound name. It
// compares the store key each path resolves to (resolveKey), not the base name
// alone, so a namespaced key that merely ends in the same name is not mistaken
// for the configuration, and file/active/<name> is.
func (c *configStore) covers(path string) bool {
	if path == "" {
		return false
	}
	return resolveKey(path) == resolveKey(c.path)
}

// SetRescueRunning installs the earlier accepted configuration bytes and stamp
// on the bound handle returned by BindConfigSource. Active readers return these
// bytes while authority readers continue to read the real stored active entry.
// The caller MUST call ClearRescueRunning when rescue ends or the daemon exits.
func SetRescueRunning(store Storage, configPath string, data []byte, stamp time.Time) error {
	bound, ok := store.(*configStore)
	if !ok {
		return errors.New("rescue running config needs the handle BindConfigSource returned")
	}
	if !bound.covers(configPath) {
		return errors.New("rescue running config path does not match the bound configuration")
	}
	bound.rescueRunning.Store(&rescueRunningConfig{
		data:  slices.Clone(data),
		stamp: stamp,
	})
	return nil
}

// ClearRescueRunning removes any rescue running overlay from store. Safe to
// call on a nil or unbound store.
func ClearRescueRunning(store Storage) {
	bound, ok := store.(*configStore)
	if !ok {
		return
	}
	bound.rescueRunning.Store(nil)
}

// rescueRunningConfigFor returns a clone of the rescue running bytes and stamp
// when store carries an active rescue overlay covering path.
func rescueRunningConfigFor(store Storage, path string) ([]byte, time.Time, bool) {
	bound, ok := store.(*configStore)
	if !ok {
		return nil, time.Time{}, false
	}
	running := bound.rescueRunning.Load()
	if running == nil {
		return nil, time.Time{}, false
	}
	if !bound.covers(path) {
		return nil, time.Time{}, false
	}
	return slices.Clone(running.data), running.stamp, true
}

// AcquireLock waits for the boot record before it hands out the lock of the
// bound configuration name: every config write takes that lock, so none can
// land before the boot configuration is durable, or race the record's own
// candidate. Other keys (runtime state, the SSH host key) never wait.
func (c *configStore) AcquireLock(path string) (WriteGuard, error) {
	if record := c.boot.Load(); record != nil && record.covers(path) {
		if err := record.await(); err != nil {
			return nil, err
		}
	}
	return c.Storage.AcquireLock(path)
}

// ReadFile answers the boot bytes for the bound configuration name while the
// boot record is pending, as ReadActiveConfig does: before the record lands
// the store holds no file/active entry for it, and an editor opened in that
// window (a runtime "update bgp config", an API session) would otherwise fail
// on a configuration the daemon is running. Other names read the store.
func (c *configStore) ReadFile(path string) ([]byte, error) {
	if data, pending := pendingBootConfig(c, path); pending {
		return data, nil
	}
	return c.Storage.ReadFile(path)
}

// Exists answers as ReadFile does: true for the bound configuration name while
// the boot record is pending. Answering the store's miss in that window told a
// caller that checks before it creates (the web server's startup, which writes
// a placeholder for a missing config) to write over the name the daemon boots
// from. Other names, and the bound name once the record landed, ask the store.
func (c *configStore) Exists(path string) bool {
	if _, pending := pendingBootConfig(c, path); pending {
		return true
	}
	return c.Storage.Exists(path)
}

// BindConfigSource records the launch decision without opening another store.
// Consumers borrow the result; only the original owner MUST close the handle.
func BindConfigSource(store Storage, path string, mode ConfigSource) Storage {
	if store == nil {
		return nil
	}
	return &configStore{Storage: store, path: path, mode: mode}
}

// SourceMode reports an explicit binding, never guessing authority from a path.
func SourceMode(store Storage) ConfigSource {
	if bound, ok := store.(*configStore); ok {
		return bound.mode
	}
	return ConfigSourceUnspecified
}

// SourcePath is the launch input, or empty when the handle is not source-bound.
func SourcePath(store Storage) string {
	if bound, ok := store.(*configStore); ok {
		return bound.path
	}
	return ""
}

// ReadConfigSource reads the chosen authority, not a fallback on read failure.
func ReadConfigSource(store Storage, path string) ([]byte, error) {
	switch SourceMode(store) {
	case ConfigSourceFile:
		if path != SourcePath(store) {
			return nil, errors.New("configuration path does not match the explicit source")
		}
		return os.ReadFile(path) //nolint:gosec // explicit operator-supplied config
	case ConfigSourceStored:
		return ReadAuthorityConfig(store, path)
	case ConfigSourceStdin:
		return nil, errors.New("stdin configuration has no reload source")
	case ConfigSourceUnspecified:
		return nil, errors.New("configuration source mode is unspecified")
	default:
		panic("BUG: unknown bound configuration source mode")
	}
}

// ReadReloadConfig prefers a staged candidate, preserving read failures rather
// than concealing a corrupt candidate behind the previous active configuration.
func ReadReloadConfig(store Storage, path string) ([]byte, error) {
	if store != nil {
		data, _, present, err := ReadCandidateConfig(store, path)
		if err != nil {
			return nil, err
		}
		if present {
			return data, nil
		}
	}
	return ReadConfigSource(store, path)
}
