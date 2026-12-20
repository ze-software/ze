// Design: docs/architecture/container/runtime.md -- persistent container runtime state
// Related: supervise.go -- calls persistState and loadSavedStates across daemon restarts
// Related: register.go -- grants KeyContainerState to the container plugin

package container

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/ze-software/ze/pkg/zefs"
)

// containerStateRecord is the JSON document stored under
// meta/container/state/{name}. It carries the durable lifecycle facts needed
// to preserve stopped exit status and time across daemon restarts (AC-20).
// LastExitStatus is a pointer so a clean exit (0) is distinct from no exit yet.
type containerStateRecord struct {
	State          string    `json:"state,omitempty"`
	LastExitStatus *int      `json:"last-exit-status,omitempty"`
	LastExitTime   time.Time `json:"last-exit-time,omitzero"`
	RestartCount   uint64    `json:"restart-count,omitempty"`
	LastCause      string    `json:"last-cause,omitempty"`
}

// ContainerFacts holds the runtime facts of one configured container for the
// operator-surface child's state views (spec-container-1-runtime, seams).
type ContainerFacts struct {
	Name           string
	State          State
	Reason         string
	Digest         string
	ProcessID      int
	RestartCount   uint64
	LastExitStatus *int
	LastExitTime   time.Time
	Since          time.Time
	LastCause      string
}

// stateStore is the minimal subset of EngineClient used to persist container
// runtime state. Both internal and forked plugins reach the daemon store
// through the same SDK RPCs.
type stateStore interface {
	StateGet(ctx context.Context, key string) ([]byte, bool, error)
	StatePut(ctx context.Context, key string, data []byte) error
}

// containerStateKey validates name and builds the registered ZeFS key for one
// container's state record.
func containerStateKey(name string) (string, error) {
	if err := checkInstanceName(name); err != nil {
		return "", err
	}
	return zefs.KeyContainerState.Key(name), nil
}

// saveStateRecord encodes and writes rec to meta/container/state/{name}.
func saveStateRecord(ctx context.Context, store stateStore, name string, rec *containerStateRecord) error {
	if store == nil {
		return errors.New("container state store is not configured")
	}
	key, err := containerStateKey(name)
	if err != nil {
		return err
	}
	data, err := json.Marshal(rec)
	if err != nil {
		return err
	}
	return store.StatePut(ctx, key, data)
}

// loadStateRecord reads and decodes meta/container/state/{name}. An absent key
// answers the zero record, false, and a nil error.
func loadStateRecord(ctx context.Context, store stateStore, name string) (containerStateRecord, bool, error) {
	if store == nil {
		return containerStateRecord{}, false, errors.New("container state store is not configured")
	}
	key, err := containerStateKey(name)
	if err != nil {
		return containerStateRecord{}, false, err
	}
	data, found, err := store.StateGet(ctx, key)
	if err != nil {
		return containerStateRecord{}, false, err
	}
	if !found {
		return containerStateRecord{}, false, nil
	}
	var rec containerStateRecord
	if err := json.Unmarshal(data, &rec); err != nil {
		return containerStateRecord{}, false, err
	}
	return rec, true, nil
}

// copyExitStatus returns an independent copy of status, or nil when unset.
func copyExitStatus(status *int) *int {
	if status == nil {
		return nil
	}
	v := *status
	return &v
}

// stateRecordLocked snapshots the persistent state record of name.
// Caller MUST hold s.mu.
func (s *supervisor) stateRecordLocked(name string) containerStateRecord {
	var rec containerStateRecord
	if state, known := s.states[name]; known {
		rec.State = state.String()
	}
	if m, ok := s.meta[name]; ok {
		rec.LastExitStatus = copyExitStatus(m.lastExitStatus)
		rec.LastExitTime = m.lastExitTime
		rec.RestartCount = m.restartCount
		rec.LastCause = m.lastCause
	}
	return rec
}

// persistState writes the container's current runtime state record through the
// engine state store when wired and started.
func (s *supervisor) persistState(name string) {
	s.mu.Lock()
	store := s.stateEngine
	if store == nil {
		s.mu.Unlock()
		return
	}
	if !s.started {
		s.mu.Unlock()
		return
	}
	if _, configured := s.desired[name]; !configured {
		s.mu.Unlock()
		return
	}
	rec := s.stateRecordLocked(name)
	s.mu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), participantCallTimeout)
	defer cancel()
	if err := saveStateRecord(ctx, store, name, &rec); err != nil {
		s.log.Warn("container: state record could not be saved", "name", name, "error", err, "code", codeStoreUnwritable)
	}
}

// loadSavedStates restores prior exit metadata (and the stopped latch for
// containers that ended under policy before a daemon restart) for configured
// containers. Running containers are never re-adopted: they always start as
// new processes with new start times (AC-20).
func (s *supervisor) loadSavedStates() {
	s.mu.Lock()
	store := s.stateEngine
	if store == nil {
		s.mu.Unlock()
		return
	}
	names := make([]string, 0, len(s.desired))
	for name := range s.desired {
		names = append(names, name)
	}
	s.mu.Unlock()

	for _, name := range names {
		ctx, cancel := context.WithTimeout(context.Background(), participantCallTimeout)
		rec, found, err := loadStateRecord(ctx, store, name)
		cancel()
		if err != nil {
			s.log.Warn("container: saved state record could not be loaded", "name", name, "error", err, "code", codeStoreUnwritable)
			continue
		}
		if !found {
			continue
		}
		s.applySavedState(name, &rec)
	}
}

// applySavedState merges one loaded record into supervisor memory without
// ever re-adopting a running container.
func (s *supervisor) applySavedState(name string, rec *containerStateRecord) {
	s.mu.Lock()
	instance, configured := s.desired[name]
	if !configured {
		s.mu.Unlock()
		return
	}
	if !instance.enabled {
		s.mu.Unlock()
		return
	}
	if _, running := s.running[name]; running {
		s.mu.Unlock()
		return
	}
	m := s.metaLocked(name)
	m.lastExitStatus = copyExitStatus(rec.LastExitStatus)
	m.lastExitTime = rec.LastExitTime
	m.lastCause = rec.LastCause
	// Only restore stopped state when the container actually exited under its
	// policy (or cleanly under on-failure) before the restart. Running
	// containers are always started fresh with a new start time.
	savedState, known := parseState(rec.State)
	if known && savedState == StateStopped && rec.LastExitStatus != nil {
		s.states[name] = StateStopped
		m.restartCount = rec.RestartCount
		m.haltedByPolicy = true
	}
	counts, snaps := s.metricSnapshotLocked()
	s.mu.Unlock()
	syncStateMetrics(counts, snaps)
}

// containerFacts answers the runtime facts for one configured container.
// The second result is false when name is not in the configuration.
func (s *supervisor) containerFacts(name string) (ContainerFacts, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, configured := s.desired[name]; !configured {
		return ContainerFacts{}, false
	}
	return s.containerFactsLocked(name), true
}

// containerFactsLocked builds ContainerFacts for name. Caller MUST hold s.mu.
func (s *supervisor) containerFactsLocked(name string) ContainerFacts {
	row := s.containerRowLocked(name)
	facts := ContainerFacts{
		Name:   name,
		State:  s.states[name],
		Reason: row.Reason,
		Digest: row.Digest,
		Since:  row.Since,
	}
	if running, ok := s.running[name]; ok {
		facts.ProcessID = running.created.initProcessID()
	}
	if m, ok := s.meta[name]; ok {
		facts.RestartCount = m.restartCount
		facts.LastExitStatus = copyExitStatus(m.lastExitStatus)
		facts.LastExitTime = m.lastExitTime
		facts.LastCause = m.lastCause
	}
	return facts
}
