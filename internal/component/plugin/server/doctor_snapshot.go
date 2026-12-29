// Design: docs/architecture/doctor-and-health-checks.md -- the runtime phase
// Related: server.go -- StartWithContext publishes the snapshot, Stop withdraws it
// Related: ../process/manager.go -- ConfiguredNames, Get, IsDisabled, the state it reads
// Related: doctor_delivery.go -- the server-side registration and delivery records
// Related: ../process/doctor_records.go -- the per-process records in PluginDoctorState.Records
//
// The plugin doctor snapshot is how a runtime doctor check reads the state of
// the plugins without a handle on the running Server: the check context is
// shared core and carries none (diagnostic.DoctorCheckContext). It follows
// the core-leaf registry shape (internal/core/ipsecinventory): the running
// Server publishes itself as the source, a reader asks PluginDoctorSnapshot
// and gets value types, and with no server published the answer is
// ErrDoctorSnapshotNotPublished, never an empty list that reads as "every
// plugin is fine" (ai/rules/principles.md).

package server

import (
	"errors"
	"fmt"
	"slices"
	"sync/atomic"
	"time"

	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/busgraph"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// ErrDoctorSnapshotNotPublished is the answer when no plugin server is
// running in this process: the local `ze doctor` process, a test, or a daemon
// before its server started or after it stopped.
var ErrDoctorSnapshotNotPublished = errors.New("plugin state is not published: no plugin server runs in this process")

// ErrDoctorSnapshotNotStarted is the answer when the server is published and is
// still to hand its first plugin to a process manager, so it holds no plugin
// state to report. A configuration that runs no plugin never makes a process
// manager: once its startup is complete, that server answers a snapshot with no
// plugin in it, which is the truth, and not this error.
var ErrDoctorSnapshotNotStarted = errors.New("plugin state is not available yet: plugin startup has not begun")

// DoctorSnapshot is the state of every plugin the running server knows of, as
// value types: it crosses into the doctor checks and carries no pointer into
// server state. Later problem classes add their records here, beside Plugins.
type DoctorSnapshot struct {
	// Plugins holds one entry per configured plugin, in configuration order,
	// then one per process the manager runs that no configuration names.
	Plugins []PluginDoctorState
	// DeliveryDisagreements is every finding of deliveryDisagreements(nil):
	// a peer's `bus` delivery filter and a plugin's declared events that do
	// not meet, so the event is never delivered.
	DeliveryDisagreements []DeliveryDisagreement
	// DormantReceptions is every declared bus reception in the compiled
	// delivery graph that currently produces no active edge (for example
	// because no sender of the message is configured or because a runtime
	// tag filter shares no value with the effective filter).
	DormantReceptions []busgraph.BusDormantReception
	// UnbackedClaims is every exclusive role advertised with no claimant
	// running (unbackedClaims), with the plugins that claimed it.
	UnbackedClaims []UnbackedClaim
	// HandlerPanics is the recovered engine event handler panics inside
	// HandlerPanicWindow, the newest serverRecordMax.
	HandlerPanics []EngineHandlerPanic
	// HandlerPanicsTruncated is true when more panicked inside the window than
	// HandlerPanics keeps.
	HandlerPanicsTruncated bool
	// LastCommittedTransaction is the daemon's last committed config
	// transaction, empty when none committed since the server started.
	LastCommittedTransaction string
}

// DeliveryDisagreement is one finding of deliveryDisagreements, as a value.
// Peer is empty for a process no peer attaches at all.
type DeliveryDisagreement struct {
	Peer     string
	Process  string
	Reason   string
	Granted  string
	Declared string
}

// Fix answers the `bus` configuration change that makes the two halves meet.
func (d *DeliveryDisagreement) Fix() string {
	var fix textbuf.Buffer
	switch d.Reason {
	case reasonUndeclared:
		fix.Str("remove ").Str(d.Granted).Str(" from the `bus` block for endpoint ").Str(d.Process).
			Str(" on peer ").Str(d.Peer).Str(", or run a plugin version that declares it")
	case reasonUngranted:
		fix.Str("allow ").Str(d.Declared).Str(" in the `bus` block for endpoint ").Str(d.Process).
			Str(" on peer ").Str(d.Peer)
	case reasonDirection:
		fix.Str("set ").Str(d.Granted).Str(" in the `bus` block for endpoint ").Str(d.Process).
			Str(" on peer ").Str(d.Peer).Str(" to the direction the plugin declared, ").Str(d.Declared)
	default:
		// reasonUnattached, and any reason this method does not name: the
		// endpoint has no bus delivery edge from any peer.
		fix.Str("allow /bus/endpoint/").Str(d.Process).Str(" in the `bus` configuration of each peer it serves")
	}
	return fix.String()
}

// UnbackedClaim is an exclusive role whose every claimant is not running.
type UnbackedClaim struct {
	Role      string
	Claimants []string
}

// PluginDoctorState is one plugin's state at the moment of the snapshot.
type PluginDoctorState struct {
	// Name is the plugin's configured name (its endpoint / process name).
	Name string
	// RegistrationName is the compiled registration identity this endpoint
	// runs (for example "ddos-flowspec" when configured under an alias), or
	// empty for a foreign external program. Populated even when the endpoint
	// is stopped or disabled so doctor checks and data commands can match by
	// compiled registration identity.
	RegistrationName string
	// Configured is true when the plugin is in the manager's configuration.
	Configured bool
	// Running is true while the plugin's engine runs (process.Process.Running).
	Running bool
	// HasProcess is true when the manager holds a process for the name. A
	// configured plugin with none was never spawned, or was removed.
	HasProcess bool
	// Stage is the startup stage the process last reached; meaningful only
	// when HasProcess is true.
	Stage plugin.PluginStage
	// Disabled is true when the respawn limit disabled the plugin.
	Disabled bool
	// LastError is the cause recorded for the plugin's failed startup
	// handshake (process.Process.StartupError). Empty means no cause was
	// recorded, never that the plugin is healthy: a reader decides that from
	// Running, Stage and Disabled.
	LastError string
	// Down is true when a path that leaves a configured plugin not running
	// recorded it (process.ProcessManager.RecordStop), and Stop then holds
	// why: the cause, the failure policy applied, the exit status, the
	// restart failure. A start that reached running, and a removal, clear it.
	Down bool
	Stop process.PluginStop
	// CleanupOwed is true while a process of the plugin that a restart
	// stopped has not run its runtime cleanup (lateCleanupRecord): every
	// restart and every start of the name is refused until it has, so the
	// restart command is not yet a fix that works.
	CleanupOwed bool
	// OpenPolicyOwed is true while the plugin holds kept per-peer OPEN-policy
	// declarations in openPolicyOwed: ze still advertises those capabilities
	// and refuses incoming OPENs for matching peers until a running generation
	// takes over or an accepted reload removes the plugin.
	OpenPolicyOwed bool
	// Records is the process's registration and delivery records
	// (process.DoctorRecord), with delivery problems over the window ending
	// at the snapshot; zero when HasProcess is false.
	Records process.DoctorRecord
	// Enrichers is the `show` enrichers of the plugin that failed to
	// register or whose last call failed, the first serverRecordMax kept.
	Enrichers []EnricherFailure
	// EnrichersDropped counts the plugin's failing enrichers past the ones
	// Enrichers keeps.
	EnrichersDropped int
}

// doctorSnapshotSource is the server PluginDoctorSnapshot reads, or nil.
var doctorSnapshotSource atomic.Pointer[Server]

// publishDoctorSnapshot makes s the source PluginDoctorSnapshot reads. The
// most recently started server wins, which in the daemon is the only one.
func publishDoctorSnapshot(s *Server) {
	doctorSnapshotSource.Store(s)
}

// withdrawDoctorSnapshot removes s as the source, and leaves a later server's
// publication in place.
func withdrawDoctorSnapshot(s *Server) {
	doctorSnapshotSource.CompareAndSwap(s, nil)
}

// PluginDoctorSnapshot answers the running server's plugin state, or
// ErrDoctorSnapshotNotPublished when no server runs in this process, or
// ErrDoctorSnapshotNotStarted when its plugins have not been started, or the
// error that ended a startup before the first plugin. Safe for concurrent use.
func PluginDoctorSnapshot() (DoctorSnapshot, error) {
	s := doctorSnapshotSource.Load()
	if s == nil {
		return DoctorSnapshot{}, ErrDoctorSnapshotNotPublished
	}
	return s.doctorSnapshot()
}

// doctorPluginStates answers the state of every plugin pm holds: the configured
// ones in configuration order, then each other process. pm is nil for a server
// whose configuration runs no plugin.
func (s *Server) doctorPluginStates(pm *process.ProcessManager) []PluginDoctorState {
	if pm == nil {
		return nil
	}
	configured := pm.ConfiguredNames()
	states := make([]PluginDoctorState, 0, len(configured))
	for _, name := range configured {
		states = append(states, s.pluginStateOf(name, true))
	}
	for _, proc := range pm.AllProcesses() {
		if slices.Contains(configured, proc.Name()) {
			continue
		}
		states = append(states, s.pluginStateOf(proc.Name(), false))
	}
	return states
}

// doctorSnapshot reads the state of every plugin and of the delivery graph.
func (s *Server) doctorSnapshot() (DoctorSnapshot, error) {
	// Read before the manager: a startup that completed has published the
	// manager of every phase it ran, so none here means it ran no phase.
	complete := s.startupComplete()
	pm := s.procManager.Load()
	if pm == nil {
		if !complete {
			return DoctorSnapshot{}, ErrDoctorSnapshotNotStarted
		}
		if s.startupErr != nil {
			return DoctorSnapshot{}, fmt.Errorf("plugin startup failed before the first plugin: %w", s.startupErr)
		}
	}
	snapshot := DoctorSnapshot{Plugins: s.doctorPluginStates(pm)}
	for _, d := range s.deliveryDisagreements(nil) {
		snapshot.DeliveryDisagreements = append(snapshot.DeliveryDisagreements, DeliveryDisagreement{
			Peer: d.peer, Process: d.process, Reason: d.reason, Granted: d.granted, Declared: d.declared,
		})
	}
	if compiled := s.DeliveryGraph().Compiled(); compiled != nil {
		for _, path := range compiled.Participants() {
			filter := compiled.Filter(path)
			if filter == nil {
				continue
			}
			snapshot.DormantReceptions = append(snapshot.DormantReceptions, filter.DormantReceptions...)
		}
	}
	if roles := s.unbackedClaims(); len(roles) != 0 {
		claimants := s.advertisedClaimants()
		for _, role := range roles {
			snapshot.UnbackedClaims = append(snapshot.UnbackedClaims, UnbackedClaim{
				Role: role, Claimants: slices.Clone(claimants[role]),
			})
		}
	}
	if s.engineSubscribers != nil {
		snapshot.HandlerPanics, snapshot.HandlerPanicsTruncated = s.engineSubscribers.handlerPanicsAt(time.Now())
	}
	snapshot.LastCommittedTransaction = s.lastCommittedTransaction()
	return snapshot, nil
}
