// Design: docs/architecture/traffic/fw-7-traffic-vpp.md -- what a backend may still trust after a VPP reconnect

// Package incarnation tells a VPP backend whether the VPP it talks to now is the
// process its remembered indexes came from. A new VPP process numbers policers,
// classify tables and interfaces from the start again, so an index remembered
// from the old one names nothing, or names another object. A lost connection
// alone proves nothing: with an external VPP the same process can answer again
// with everything still in place.
package incarnation

import (
	"errors"
	"fmt"
	"sync"

	vppcomp "github.com/ze-software/ze/internal/component/vpp"
)

// Source is the part of *vppcomp.Connector a Tracker reads.
type Source interface {
	ConnectionGeneration() (uint64, error)
	RetainProcessForGeneration(generation uint64) (*vppcomp.ProcessLease, error)
}

// Tracker remembers one VPP process. The zero value remembers none and is ready
// for use. It holds a process lease, so its owner MUST call Close. Safe for
// concurrent use.
type Tracker struct {
	mu    sync.Mutex
	lease *vppcomp.ProcessLease
}

// Same reports whether source is connected to the process Record remembered. It
// answers false when none is remembered, when that process is gone, and when the
// comparison fails: an owner that then programs everything again repeats work,
// while one that trusted a stale index would lose state in silence.
func (t *Tracker) Same(source Source) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.lease == nil {
		return false
	}
	same, err := t.compareLocked(source)
	return err == nil && same
}

func (t *Tracker) compareLocked(source Source) (bool, error) {
	current, err := retain(source)
	if err != nil {
		return false, err
	}
	same, compareErr := t.lease.SameProcess(current)
	return same, errors.Join(compareErr, current.Close())
}

// Record remembers the process source is connected to now, and forgets the one
// before it. On an error it remembers none.
func (t *Tracker) Record(source Source) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if err := t.forgetLocked(); err != nil {
		return fmt.Errorf("release the lease of the previous VPP process: %w", err)
	}
	current, err := retain(source)
	if err != nil {
		return err
	}
	t.lease = current
	return nil
}

// Close forgets the remembered process. Idempotent.
func (t *Tracker) Close() error {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.forgetLocked()
}

func (t *Tracker) forgetLocked() error {
	if t.lease == nil {
		return nil
	}
	err := t.lease.Close()
	t.lease = nil
	return err
}

func retain(source Source) (*vppcomp.ProcessLease, error) {
	generation, err := source.ConnectionGeneration()
	if err != nil {
		return nil, fmt.Errorf("read the VPP connection generation: %w", err)
	}
	current, err := source.RetainProcessForGeneration(generation)
	if err != nil {
		return nil, fmt.Errorf("identify the connected VPP process: %w", err)
	}
	return current, nil
}
