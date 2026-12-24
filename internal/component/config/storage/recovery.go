// Design: docs/architecture/storage-backends.md -- the recovery pointer for the last version that ran.
// Related: pointer.go -- pointerRecovery, pointerPath, readPointer, writePointerLocked, readVersionLocked.

package storage

import (
	"errors"
	"fmt"
	"time"
)

// ReadRecoveryConfig reads the configuration version named by the recovery
// pointer of configPath. It answers ok=false and nil error when no recovery
// pointer is recorded; an unreadable pointer, invalid stamp, or missing target
// version returns an error.
func ReadRecoveryConfig(store Storage, configPath string) (data []byte, stamp time.Time, ok bool, err error) {
	if store == nil {
		return nil, time.Time{}, false, errors.New("read recovery config: store is nil")
	}
	pointed, present, err := readPointer(store, configPath, pointerRecovery)
	if err != nil {
		return nil, time.Time{}, false, err
	}
	if !present {
		return nil, time.Time{}, false, nil
	}
	data, err = readVersion(store, configPath, pointed)
	if err != nil {
		return nil, time.Time{}, false, err
	}
	stamp, err = parseVersionStamp(pointed)
	if err != nil {
		return nil, time.Time{}, false, fmt.Errorf("read recovery config: parse stamp %s: %w", pointed, err)
	}
	return data, stamp, true, nil
}

// RecordActiveAsRecovery points the recovery pointer of configPath at the
// version currently named by its active pointer. It reports recorded=false and
// nil error when no active pointer is set; an unreadable pointer or missing
// target version returns an error.
func RecordActiveAsRecovery(store Storage, configPath string) (recorded bool, err error) {
	if store == nil {
		return false, errors.New("record active as recovery: store is nil")
	}
	guard, err := store.AcquireLock(configPath)
	if err != nil {
		return false, err
	}
	defer func() { err = releaseGuard(guard, err) }()
	stamp, ok, err := readPointerLocked(store, guard, configPath, pointerActive)
	if err != nil {
		return false, err
	}
	if !ok {
		return false, nil
	}
	if _, err := readVersionLocked(store, guard, configPath, stamp); err != nil {
		return false, fmt.Errorf("record active as recovery: %w", err)
	}
	if err := writePointerLocked(store, guard, configPath, pointerRecovery, stamp); err != nil {
		return false, err
	}
	return true, nil
}
