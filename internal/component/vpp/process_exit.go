// Design: docs/research/vpp-deployment-reference.md -- confirmed process retirement
// Related: process_peer.go -- retained kernel physical exit creates this proof
package vpp

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"sync/atomic"

	"github.com/ze-software/ze/internal/core/naming"
)

var connectorIdentities atomic.Uint64

func nextConnectorIdentity() uint64 { return connectorIdentities.Add(1) }

// ProcessExit is a sealed value proving that an exact VPP process exited
// through its retained kernel pidfd. Reconnects, claimed PIDs and completed
// waits alone cannot create it. Covers names the original logical epoch;
// retained physical leases MUST additionally validate their exact witness.
type ProcessExit interface {
	Covers(connectorIdentity, generation uint64) bool
	processExit()
}
type exitedProcess struct {
	connector, generation uint64
	physical              processIdentity
}

func (exitedProcess) processExit() {}
func (p exitedProcess) Covers(connectorIdentity, generation uint64) bool {
	if p.connector == 0 {
		return false
	}
	if generation == 0 {
		return false
	}
	return p.connector == connectorIdentity && generation == p.generation
}

// Identity returns an immutable process-local owner identity, never an OS PID.
func (c *Connector) Identity() uint64 { return c.identity }

// managedConnection identifies a transport physically matched to the descriptor
// obtained atomically when its child was spawned. Its zero value is invalid.
type managedConnection struct {
	connector, generation uint64
	physical              processIdentity
	// spawned says that this manager started the process as its child just now.
	spawned bool
}

// bindManagedProcess MUST precede readiness. The caller retains child until its
// original process has been joined. Reported PIDs carry no physical authority.
func (c *Connector) bindManagedProcess(ctx context.Context, child *processWitness) (managedConnection, error) {
	if ctx == nil {
		return managedConnection{}, errors.New("vpp: managed peer check requires a context")
	}
	if err := ctx.Err(); err != nil {
		return managedConnection{}, err
	}
	if child == nil {
		return managedConnection{}, errors.New("vpp: managed child has no atomic process descriptor")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	peer, err := c.processForGenerationLocked(c.generation)
	if err != nil {
		return managedConnection{}, err
	}
	if peer.identity != child.identity {
		return managedConnection{}, errors.New("vpp: API socket belongs to a different physical process; configure vpp api-socket for the supervised VPP child")
	}
	if err := child.alive(); err != nil {
		return managedConnection{}, err
	}
	if err := peer.alive(); err != nil {
		return managedConnection{}, err
	}
	if err := ctx.Err(); err != nil {
		return managedConnection{}, err
	}
	return managedConnection{connector: c.identity, generation: c.generation, physical: child.identity, spawned: true}, nil
}

// retireManagedConnection follows the completed original child wait and closes
// only its matched transport. The independent pidfd observer alone notifies
// physical death; a logical wait never retires a live or foreign Unix peer.
func (c *Connector) retireManagedConnection(owned managedConnection) {
	c.mu.Lock()
	if owned.connector != c.identity {
		c.mu.Unlock()
		return
	}
	if owned.generation == 0 {
		c.mu.Unlock()
		return
	}
	if owned.physical.inode == 0 {
		c.mu.Unlock()
		return
	}
	if c.generation != owned.generation {
		c.mu.Unlock()
		return
	}
	conn, health := c.conn, c.health
	c.generation++
	c.conn, c.health, c.connected = nil, nil, false
	c.mu.Unlock()
	stopConnectorHealth(conn, health)
}

type processExitObservers struct {
	sync.Mutex
	byName    map[string]func(ProcessExit)
	peerSlots chan struct{}
}

var processObservers = processExitObservers{byName: make(map[string]func(ProcessExit)), peerSlots: make(chan struct{}, processWitnessMax)}

// RegisterProcessExitObserver declares an in-process resource owner's retirement
// hook at initialization. Hooks MUST perform bounded bookkeeping only, with no
// I/O or workers; they MUST NOT treat connection loss as process death. Safe for
// concurrent registration and notification. The fixed bound is not a packet path.
func RegisterProcessExitObserver(name string, observer func(ProcessExit)) error {
	if err := naming.ValidateNodeName("VPP process-exit observer", name, 63); err != nil {
		return err
	}
	if observer == nil {
		return errors.New("vpp: process-exit observer is nil")
	}
	processObservers.Lock()
	defer processObservers.Unlock()
	if _, exists := processObservers.byName[name]; exists {
		return fmt.Errorf("vpp: duplicate process-exit observer %q", name)
	}
	const observerMax = 128
	if len(processObservers.byName) >= observerMax {
		return errors.New("vpp: process-exit observer limit reached")
	}
	processObservers.byName[name] = observer
	return nil
}
func notifyProcessExit(proof ProcessExit) {
	processObservers.Lock()
	observers := make([]func(ProcessExit), 0, len(processObservers.byName))
	for _, observer := range processObservers.byName {
		observers = append(observers, observer)
	}
	processObservers.Unlock()
	for _, observer := range observers {
		observer(proof)
	}
}

// PresenceCheck verifies that a VPP owner's previously configured objects are
// still present after a transport interruption on the same physical process.
type PresenceCheck func(ctx context.Context, conn *Connector) error

// RecoveryCondition reports whether a VPP owner still owes recovery work
// (pending true) and a human-readable detail when still waiting.
type RecoveryCondition func(ctx context.Context) (pending bool, detail string)

type namedPresenceCheck struct {
	name  string
	check PresenceCheck
}

type namedRecoveryCondition struct {
	name string
	cond RecoveryCondition
}

var presenceChecksState = struct {
	sync.Mutex
	byName map[string]PresenceCheck
}{byName: make(map[string]PresenceCheck)}

var recoveryConditionsState = struct {
	sync.Mutex
	byName map[string]RecoveryCondition
}{byName: make(map[string]RecoveryCondition)}

// RegisterPresenceCheck registers a named, bounded presence check called by
// the VPP manager during form (1) verification. Hooks MUST live in the daemon's
// process (alongside Connector access) and perform bounded API checks only.
func RegisterPresenceCheck(name string, check PresenceCheck) error {
	if err := naming.ValidateNodeName("VPP presence check", name, 63); err != nil {
		return err
	}
	if check == nil {
		return errors.New("vpp: presence check is nil")
	}
	presenceChecksState.Lock()
	defer presenceChecksState.Unlock()
	if _, exists := presenceChecksState.byName[name]; exists {
		return fmt.Errorf("vpp: duplicate presence check %q", name)
	}
	const checkMax = 128
	if len(presenceChecksState.byName) >= checkMax {
		return errors.New("vpp: presence check limit reached")
	}
	presenceChecksState.byName[name] = check
	return nil
}

func snapshotPresenceChecks() []namedPresenceCheck {
	presenceChecksState.Lock()
	names := make([]string, 0, len(presenceChecksState.byName))
	for name := range presenceChecksState.byName {
		names = append(names, name)
	}
	slices.Sort(names)
	out := make([]namedPresenceCheck, 0, len(names))
	for _, name := range names {
		out = append(out, namedPresenceCheck{name: name, check: presenceChecksState.byName[name]})
	}
	presenceChecksState.Unlock()
	return out
}

func runPresenceChecks(ctx context.Context, conn *Connector) error {
	for _, item := range snapshotPresenceChecks() {
		if err := item.check(ctx, conn); err != nil {
			return fmt.Errorf("presence check %s: %w", item.name, err)
		}
	}
	return nil
}

// RegisterRecoveryCondition registers a named condition that must be settled
// (pending=false) before VPP recovery is declared complete.
func RegisterRecoveryCondition(name string, cond RecoveryCondition) error {
	if err := naming.ValidateNodeName("VPP recovery condition", name, 63); err != nil {
		return err
	}
	if cond == nil {
		return errors.New("vpp: recovery condition is nil")
	}
	recoveryConditionsState.Lock()
	defer recoveryConditionsState.Unlock()
	if _, exists := recoveryConditionsState.byName[name]; exists {
		return fmt.Errorf("vpp: duplicate recovery condition %q", name)
	}
	const condMax = 128
	if len(recoveryConditionsState.byName) >= condMax {
		return errors.New("vpp: recovery condition limit reached")
	}
	recoveryConditionsState.byName[name] = cond
	return nil
}

func snapshotRecoveryConditions() []namedRecoveryCondition {
	recoveryConditionsState.Lock()
	names := make([]string, 0, len(recoveryConditionsState.byName))
	for name := range recoveryConditionsState.byName {
		names = append(names, name)
	}
	slices.Sort(names)
	out := make([]namedRecoveryCondition, 0, len(names))
	for _, name := range names {
		out = append(out, namedRecoveryCondition{name: name, cond: recoveryConditionsState.byName[name]})
	}
	recoveryConditionsState.Unlock()
	return out
}

func checkRecoveryConditions(ctx context.Context) (bool, string) {
	for _, item := range snapshotRecoveryConditions() {
		if pending, detail := item.cond(ctx); pending {
			if detail == "" {
				return true, item.name
			}
			return true, item.name + ": " + detail
		}
	}
	return false, ""
}
