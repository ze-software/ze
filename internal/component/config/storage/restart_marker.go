// Design: docs/architecture/storage-backends.md -- host-local restart reservation.
// Related: restart_routes.go -- the retained-routes file that a record names.
package storage

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"time"

	"github.com/ze-software/ze/internal/core/iprule"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/slogutil"
)

// RestartMarkerStorage owns one router's restart authorization outside the
// restorable key space. Only the live writable store may publish or consume it.
type RestartMarkerStorage interface {
	ReserveRestartMarker() error
	// PrepareRestartMarkerTables publishes one planned restart. err refuses it.
	// With a nil err the restart is published, and a non-nil routesFailure says
	// that it carries no routes, or that a file no record names is left behind.
	PrepareRestartMarkerTables(restartAt time.Time, tables map[uint32]uint32, routes []byte, recoveryID string) (routesFailure, err error)
	ConsumeRestartMarkerTables(now time.Time) (RestartGrant, error)
}

// RestartGrant is what one planned restart gives the start that consumes it.
// Its zero value grants nothing.
type RestartGrant struct {
	// Deadlines holds the end of each unexpired restart window, by route table.
	Deadlines map[uint32]time.Time
	// Routes holds the bytes given to PrepareRestartMarkerTables. It is nil
	// when the restart was published without routes, and when RoutesFailure is
	// set.
	Routes []byte
	// RoutesFailure says why the routes that the restart names are withheld.
	// The deadlines stay valid. The caller MUST report it.
	RoutesFailure error
}

type restartMarkerState struct {
	// Suppress a publication whose durability could not be established.
	suppressed bool
	memory     *restartMarkerRecord
	// memoryRoutes are the retained routes of memory, in a store with no disk.
	memoryRoutes []byte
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

// PrepareRestartMarkerTables durably publishes one local restart carrying
// per-table restart windows inside the 8 KiB ZGR3 record. restartAt records the
// router restart time; each entry maps a valid routing table (254 for default,
// or 1000..1999 for a named network instance) to its restart window in seconds
// (0..MaxRestartWindowSeconds, where 0 means no restart window).
//
// routes are the retained routes of every table, opaque to the store. Empty
// routes name no file. A disk too full for them still publishes the restart,
// because only the record's space is reserved: routesFailure reports it.
//
// A recoveryID binds the grant to an accepted private restore and prevents its
// use on the original tree if the daemon stops before the replacement takes
// effect.
func (s *store) PrepareRestartMarkerTables(restartAt time.Time, tables map[uint32]uint32, routes []byte, recoveryID string) (routesFailure, err error) {
	if restartAt.Unix() <= 0 {
		return nil, errors.New("restart marker timestamp must be after the Unix epoch")
	}
	record := restartMarkerRecord{
		mode:      markerLocal,
		restartAt: restartAt.Unix(),
	}
	for tableID, seconds := range tables {
		slot, ok := restartTableSlot(tableID)
		if !ok {
			return nil, fmt.Errorf(
				"restart marker table %d is outside valid tables (%d or %d..%d)",
				tableID, networkinstance.DefaultTableID, iprule.VRFTables.First, iprule.VRFTables.Last,
			)
		}
		if seconds > MaxRestartWindowSeconds {
			return nil, fmt.Errorf(
				"restart marker table %d restart window %d exceeds maximum %d seconds",
				tableID, seconds, MaxRestartWindowSeconds,
			)
		}
		record.tables[slot] = seconds
	}
	return s.prepareRestartRecord(&record, routes, recoveryID)
}

func (s *store) prepareRestartRecord(record *restartMarkerRecord, routes []byte, recoveryID string) (routesFailure, err error) {
	if recoveryID != "" {
		if len(recoveryID) != sha256.Size*2 {
			return nil, errors.New("restart marker has an invalid private recovery identity")
		}
		if _, err := hex.Decode(record.recovery[:], []byte(recoveryID)); err != nil {
			return nil, fmt.Errorf("restart marker has an invalid private recovery identity: %w", err)
		}
		if record.recovery == [sha256.Size]byte{} {
			return nil, errors.New("restart marker has an invalid private recovery identity")
		}
		record.mode = markerPendingRestore
	}
	s.runtime.Lock()
	defer s.runtime.Unlock()
	if err := s.restartMarkerAccess(); err != nil {
		return nil, err
	}
	if s.tree == nil {
		if s.marker.memory == nil {
			return nil, errMarkerNotReserved
		}
		*s.marker.memory = *record
		s.marker.memoryRoutes = bytes.Clone(routes)
		return nil, nil
	}
	root, err := recoveryIdentity(s.tree.root)
	if err != nil {
		return nil, err
	}
	record.tree = root
	if _, err := readRestartPair(s.tree.folder); err != nil {
		return nil, err
	}
	// The file is durable before the record that names it. Until then the
	// former record names another digest, so it cannot return these bytes.
	if len(routes) > 0 {
		routesFailure = installRestartRoutes(s.tree, routes)
		if routesFailure == nil {
			record.nameRoutes(routes)
		}
	}
	if err := s.publishPreparedRestart(record); err != nil {
		return nil, errors.Join(err, routesFailure, removeRestartRoutes(s.tree))
	}
	if !record.namesRoutes() {
		routesFailure = errors.Join(routesFailure, removeRestartRoutes(s.tree))
	}
	return routesFailure, nil
}

func (s *store) publishPreparedRestart(record *restartMarkerRecord) error {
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

// ConsumeRestartMarkerTables returns each routing table's unexpired restart
// deadline, and the retained routes while at least one is left, only after cold
// was made durable. Whatever it answers, it removes the retained-routes file,
// except the one of a restore that is still pending. An intact record carrying
// another format version (such as ZGR2 or a future version) logs at WARN and
// cold-starts with an empty grant and a nil error.
func (s *store) ConsumeRestartMarkerTables(now time.Time) (RestartGrant, error) {
	return s.consumeRestartMarkerTables(now, slogutil.Logger("storage"))
}

func (s *store) consumeRestartMarkerTables(now time.Time, log *slog.Logger) (RestartGrant, error) {
	s.runtime.Lock()
	defer s.runtime.Unlock()
	if err := s.restartMarkerAccess(); err != nil {
		return RestartGrant{}, err
	}
	if s.tree == nil {
		return s.consumeMemoryRestart(now), nil
	}
	record, err := readRestartPair(s.tree.folder)
	if err == nil {
		// An accepted restore still on the old tree can be replayed by its owner.
		if record.mode == markerPendingRestore {
			return RestartGrant{}, nil
		}
	}
	var grant RestartGrant
	if err == nil {
		grant, err = s.consumeRestartRecord(&record, now)
	}
	removeErr := removeRestartRoutes(s.tree)
	if errors.Is(err, errMarkerNotReserved) {
		err = nil
	}
	if unknown, ok := errors.AsType[*unknownRestartVersionError](err); ok {
		warnUnknownRestartVersion(log, unknown)
		err = nil
	}
	if err != nil {
		return RestartGrant{}, errors.Join(err, removeErr)
	}
	if removeErr != nil {
		grant.Routes = nil
		grant.RoutesFailure = errors.Join(grant.RoutesFailure, removeErr)
	}
	return grant, nil
}

func (s *store) consumeMemoryRestart(now time.Time) RestartGrant {
	if s.marker.memory == nil {
		return RestartGrant{}
	}
	grant := RestartGrant{Deadlines: s.marker.memory.localDeadlines(now, nodeIdentity{})}
	if len(grant.Deadlines) > 0 {
		grant.Routes = s.marker.memoryRoutes
	}
	*s.marker.memory = restartMarkerRecord{}
	s.marker.memoryRoutes = nil
	return grant
}

// consumeRestartRecord reads the grant of record, then uses it up on disk. It
// answers the grant only after that publication is durable.
func (s *store) consumeRestartRecord(record *restartMarkerRecord, now time.Time) (RestartGrant, error) {
	if record.mode == markerCold {
		return RestartGrant{}, nil
	}
	root, err := recoveryIdentity(s.tree.root)
	if err != nil {
		return RestartGrant{}, err
	}
	if record.tree != root {
		return RestartGrant{}, errors.New("the restart record belongs to another database; check which database should be live before retrying")
	}
	grant := RestartGrant{Deadlines: record.localDeadlines(now, root)}
	if len(grant.Deadlines) > 0 {
		if record.namesRoutes() {
			grant.Routes, grant.RoutesFailure = readRestartRoutes(s.tree.folder, record)
		}
	}
	if err := makeRestartFileCold(s.tree); err != nil {
		if !errors.Is(err, errRestartExchangeNotSynced) {
			return RestartGrant{}, err
		}
		s.marker.suppressed = true
		if coldErr := makeRestartFileCold(s.tree); coldErr != nil {
			return RestartGrant{}, errors.Join(err, fmt.Errorf("restart marker durability is indeterminate: %w", coldErr))
		}
		return RestartGrant{}, err
	}
	if s.marker.suppressed {
		return RestartGrant{}, nil
	}
	return grant, nil
}

func warnUnknownRestartVersion(log *slog.Logger, unknown *unknownRestartVersionError) {
	if log == nil {
		return
	}
	// Literal doctor code avoids importing internal/core/diagnostic, which
	// imports this package (doctor_registry.go).
	log.Warn("unknown BGP graceful-restart marker version; starting cold",
		"code", "doctor-store-integrity",
		"path", unknown.path,
		"version", unknown.version,
		"expected", restartMagic,
		"why", "the restart marker was written by another Ze version whose layout this binary does not read, so BGP starts cold without setting the Restart State bit",
		"fix", "no action needed; Ze refreshes the marker automatically on the next startup reservation")
}

func (r *restartMarkerRecord) localDeadlines(now time.Time, root nodeIdentity) map[uint32]time.Time {
	switch r.mode {
	case markerLocal, markerRestored:
	case markerCold, markerPendingRestore:
		return nil
	}
	if r.tree != root {
		return nil
	}
	var deadlines map[uint32]time.Time
	for slot := range restartTableSlots {
		seconds := r.tables[slot]
		if seconds == 0 {
			continue
		}
		expiry := time.Unix(r.restartAt+int64(seconds), 0)
		if !expiry.After(now) {
			continue
		}
		if deadlines == nil {
			deadlines = make(map[uint32]time.Time)
		}
		deadlines[restartSlotTableID(slot)] = expiry
	}
	return deadlines
}
