// Design: docs/architecture/storage-backends.md -- host-local restart reservation.
package storage

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"time"
)

// RestartMarkerStorage owns one router's restart authorization outside the
// restorable key space. Only the live writable store may publish or consume it.
type RestartMarkerStorage interface {
	ReserveRestartMarker() error
	PrepareRestartMarker(expiry time.Time, recoveryID string) error
	ConsumeRestartMarker(now time.Time) (time.Time, error)
}

type restartMarkerState struct {
	// Suppress a publication whose durability could not be established.
	suppressed bool
	memory     *restartMarkerRecord
}

// RestartMarkerFor unwraps the daemon's borrowed configuration handle. Artifact
// writers, read-only inspections and an unpublished initialization stage have
// no authority over the live router's restart record.
func RestartMarkerFor(source Storage) (RestartMarkerStorage, error) {
	s, ok := ownedStore(source)
	if !ok {
		return nil, errors.New("restart marker requires the live store owner")
	}
	if s == nil {
		return nil, errors.New("restart marker requires the live store owner")
	}
	s.runtime.Lock()
	defer s.runtime.Unlock()
	if err := s.restartMarkerAccess(); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *store) restartMarkerAccess() error {
	switch {
	case s.closed:
		return fs.ErrClosed
	case s.readonly:
		return ErrReadOnly
	case s.blob != nil:
		return errors.New("a store artifact cannot authorize a router restart")
	case s.tree != nil:
		return s.requireLiveTreeOwner()
	}
	if _, ok := s.keys.(*memoryEncoding); ok {
		return nil
	}
	return errors.New("restart marker requires a live database or an in-memory store")
}

// ReserveRestartMarker provisions both inodes before a disk-full restart. It
// preserves an intact pair. A missing or damaged private pair is rebuilt cold.
func (s *store) ReserveRestartMarker() error {
	s.runtime.Lock()
	defer s.runtime.Unlock()
	if err := s.restartMarkerAccess(); err != nil {
		return err
	}
	if s.tree == nil {
		if s.marker.memory == nil {
			s.marker.memory = new(restartMarkerRecord)
		}
		return nil
	}
	return reserveRestartFiles(s.tree)
}

// PrepareRestartMarker durably publishes one local restart. A recoveryID
// binds the grant to an accepted private restore and prevents its use on the
// original tree if the daemon stops before the replacement takes effect.
func (s *store) PrepareRestartMarker(expiry time.Time, recoveryID string) error {
	if expiry.Unix() <= 0 {
		return errors.New("restart marker expiry must be after the Unix epoch")
	}
	record := restartMarkerRecord{mode: markerLocal, expiry: expiry.Unix()}
	if recoveryID != "" {
		if len(recoveryID) != sha256.Size*2 {
			return errors.New("restart marker has an invalid private recovery identity")
		}
		if _, err := hex.Decode(record.recovery[:], []byte(recoveryID)); err != nil {
			return fmt.Errorf("restart marker has an invalid private recovery identity: %w", err)
		}
		if record.recovery == [sha256.Size]byte{} {
			return errors.New("restart marker has an invalid private recovery identity")
		}
		record.mode = markerPendingRestore
	}
	s.runtime.Lock()
	defer s.runtime.Unlock()
	if err := s.restartMarkerAccess(); err != nil {
		return err
	}
	if s.tree == nil {
		if s.marker.memory == nil {
			return errMarkerNotReserved
		}
		*s.marker.memory = record
		return nil
	}
	root, err := recoveryIdentity(s.tree.root)
	if err != nil {
		return err
	}
	record.tree = root
	if _, err := readRestartPair(s.tree.folder); err != nil {
		return err
	}
	if err := publishRestartFile(s.tree, record); err != nil {
		if !errors.Is(err, errRestartExchangeNotSynced) {
			return err
		}
		s.marker.suppressed = true
		// A failed directory sync may still have installed the armed inode.
		// Persist cold before allowing another consumer to trust the store.
		if coldErr := makeRestartFileCold(s.tree); coldErr != nil {
			return errors.Join(err, fmt.Errorf("restart marker durability is indeterminate: %w", coldErr))
		}
		return err
	}
	s.marker.suppressed = false
	return nil
}

// ConsumeRestartMarker returns an unexpired grant only after cold was made
// durable. The target tree must match the one the storage owner armed.
func (s *store) ConsumeRestartMarker(now time.Time) (time.Time, error) {
	s.runtime.Lock()
	defer s.runtime.Unlock()
	if err := s.restartMarkerAccess(); err != nil {
		return time.Time{}, err
	}
	if s.tree == nil {
		if s.marker.memory == nil {
			return time.Time{}, nil
		}
		record := *s.marker.memory
		*s.marker.memory = restartMarkerRecord{}
		return record.localExpiry(now, nodeIdentity{}), nil
	}
	record, err := readRestartPair(s.tree.folder)
	if errors.Is(err, errMarkerNotReserved) {
		return time.Time{}, nil
	}
	if err != nil {
		return time.Time{}, err
	}
	if record.mode == markerCold {
		return time.Time{}, nil
	}
	root, err := recoveryIdentity(s.tree.root)
	if err != nil {
		return time.Time{}, err
	}
	// An accepted restore still on the old tree can be replayed by its owner.
	if record.mode == markerPendingRestore {
		return time.Time{}, nil
	}
	if record.tree != root {
		return time.Time{}, errors.New("the restart record belongs to another database; check which database should be live before retrying")
	}
	if err := makeRestartFileCold(s.tree); err != nil {
		if !errors.Is(err, errRestartExchangeNotSynced) {
			return time.Time{}, err
		}
		s.marker.suppressed = true
		if coldErr := makeRestartFileCold(s.tree); coldErr != nil {
			return time.Time{}, errors.Join(err, fmt.Errorf("restart marker durability is indeterminate: %w", coldErr))
		}
		return time.Time{}, err
	}
	if s.marker.suppressed {
		return time.Time{}, nil
	}
	return record.localExpiry(now, root), nil
}

func (r restartMarkerRecord) localExpiry(now time.Time, root nodeIdentity) time.Time {
	switch r.mode {
	case markerLocal, markerRestored:
	case markerCold, markerPendingRestore:
		return time.Time{}
	}
	if r.tree != root {
		return time.Time{}
	}
	expiry := time.Unix(r.expiry, 0)
	if !expiry.After(now) {
		return time.Time{}
	}
	return expiry
}
