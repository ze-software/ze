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
	// ConsumeRestartMarkerTables answers what the record says to a start. The
	// caller MUST read RanBefore beside a non-nil err too.
	ConsumeRestartMarkerTables(now time.Time) (RestartGrant, error)
}

// RestartGrant is what the restart record says to the start that consumes it.
// Its zero value is a cold start: nothing says that BGP ran before, and nothing
// is granted.
type RestartGrant struct {
	// RanBefore says that BGP ran with graceful restart on this database before,
	// however that run ended. It depends on no window. It is valid beside an
	// error too: the record was read, and only its use could not be saved.
	RanBefore bool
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
	// withheld says that the disk can hold a permission that this process already
	// used, or refused. The store grants nothing from it, and the next write first
	// replaces it with a running record (finishConsumption).
	withheld bool
	memory   *restartMarkerRecord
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

// ReserveRestartMarker provisions both inodes before a disk-full restart. The
// caller runs BGP with graceful restart, so a missing or damaged private pair is
// created running. An intact pair is preserved, whatever it says. The one
// exception is a permission whose consumption failed in this process: that
// consumption is finished here.
func (s *store) ReserveRestartMarker() error {
	s.runtime.Lock()
	defer s.runtime.Unlock()
	if err := s.restartMarkerAccess(); err != nil {
		return err
	}
	if s.tree == nil {
		if s.marker.memory == nil {
			s.marker.memory = &restartMarkerRecord{mode: markerRunning}
		}
		return nil
	}
	if err := reserveRestartFiles(s.tree); err != nil {
		return err
	}
	return s.finishConsumption()
}

// finishConsumption uses up the permission that an earlier call could not. The
// caller MUST hold s.runtime.
func (s *store) finishConsumption() error {
	if !s.marker.withheld {
		return nil
	}
	durable, err := publishRunning(s.tree)
	s.marker.withheld = !durable
	if err != nil {
		return err
	}
	return removeRestartRoutes(s.tree)
}

// PrepareRestartMarkerTables durably publishes one local restart carrying
// per-table restart windows inside the 8 KiB ZGR3 record. restartAt records the
// router restart time; each entry maps a valid routing table (254 for default,
// or 1000..1999 for a named network instance) to its restart window in seconds
// (0..MaxRestartWindowSeconds, where 0 means no restart window). A restart with
// no window at all is still recorded: the next start learns that BGP ran.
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
	if err := s.finishConsumption(); err != nil {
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
	err := publishRestartFile(s.tree, record)
	if !errors.Is(err, errRestartExchangeNotSynced) {
		return err
	}
	// A failed directory sync may still have installed the armed inode. Persist
	// running before allowing another consumer to trust the store.
	durable, runningErr := publishRunning(s.tree)
	s.marker.withheld = !durable
	return errors.Join(err, runningErr)
}

// ConsumeRestartMarkerTables answers whether BGP ran before on this database,
// each routing table's unexpired restart deadline, and the retained routes while
// at least one deadline is left. It grants the deadlines and the routes only
// after a running record is durable in place of the one it read. When that
// publication fails, it answers RanBefore with the failure and grants nothing.
//
// A restore that is still pending says that BGP ran, grants nothing, and stays as
// it is with its routes. In every other case the retained-routes file is removed.
// A missing pair is a cold start, and is left to the reservation. An intact
// record carrying another format version (such as ZGR2 or a future version) logs
// at WARN and cold-starts with an empty grant and a nil error.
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
	// The staging inode is not judged here: a record that can be read says that
	// BGP ran, also when nothing can be published in its place.
	record, err := readActiveRestart(s.tree.folder)
	var grant RestartGrant
	if err == nil {
		grant, err = s.consumeRestartRecord(&record, now)
		if record.mode == markerPendingRestore {
			return grant, err
		}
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
		return RestartGrant{RanBefore: grant.RanBefore}, errors.Join(err, removeErr)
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
	grant := RestartGrant{
		RanBefore: s.marker.memory.saysBGPRan(),
		Deadlines: s.marker.memory.localDeadlines(now, nodeIdentity{}),
	}
	if len(grant.Deadlines) > 0 {
		grant.Routes = s.marker.memoryRoutes
	}
	*s.marker.memory = restartMarkerRecord{mode: markerRunning}
	s.marker.memoryRoutes = nil
	return grant
}

// consumeRestartRecord reads what record says, then publishes a running record in
// its place. It answers a grant only after that publication is durable, and
// RanBefore whether or not it succeeds.
func (s *store) consumeRestartRecord(record *restartMarkerRecord, now time.Time) (RestartGrant, error) {
	root, err := recoveryIdentity(s.tree.root)
	if err != nil {
		return RestartGrant{}, err
	}
	// A cold record, which an older Ze left, names no database tree. It proves
	// nothing about the last run.
	if record.mode != markerCold {
		if record.tree != root {
			return RestartGrant{}, errors.New("the restart record belongs to another database; check which database should be live before retrying")
		}
	}
	ran := RestartGrant{RanBefore: record.saysBGPRan()}
	// An accepted restore still on the old tree can be replayed by its owner.
	if record.mode == markerPendingRestore {
		return ran, nil
	}
	grant := RestartGrant{RanBefore: ran.RanBefore, Deadlines: record.localDeadlines(now, root)}
	if len(grant.Deadlines) > 0 {
		if record.namesRoutes() {
			grant.Routes, grant.RoutesFailure = readRestartRoutes(s.tree.folder, record)
		}
	}
	withheld := s.marker.withheld
	durable, err := publishRunning(s.tree)
	s.marker.withheld = !durable
	if err != nil {
		return ran, err
	}
	if withheld {
		return ran, nil
	}
	return grant, nil
}

// saysBGPRan reports whether the record proves that BGP ran with graceful restart
// before. The caller MUST have checked that it names this database tree.
func (r *restartMarkerRecord) saysBGPRan() bool {
	switch r.mode {
	case markerLocal, markerPendingRestore, markerRestored, markerRunning:
		return true
	case markerCold:
		return false
	default:
		panic("BUG: a restart record with an unknown mode passed valid")
	}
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
	case markerCold, markerPendingRestore, markerRunning:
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
