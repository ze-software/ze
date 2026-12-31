// Design: docs/architecture/api/process-protocol.md — ad-hoc plugin sessions
// Overview: server.go — Server struct and lifecycle
// Related: startup.go — handleProcessStartupRPC used for 5-stage handshake
// Related: restart.go — releasePluginRegistrationsWithOpenPolicy, which takes back what a session registered
// Related: operator_session.go — who may open a session, and whose its commands are

package server

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"slices"

	plugin "github.com/ze-software/ze/internal/component/plugin"
	pluginipc "github.com/ze-software/ze/internal/component/plugin/ipc"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/sourceaccess"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// HandleAdHocPluginSession runs the 5-stage plugin handshake and runtime
// command loop over an arbitrary bidirectional stream (e.g., an SSH channel).
// The session uses coordinator == nil, so all stage barriers are skipped.
//
// caller is the person who opened the stream, as the transport authenticated
// them. The session opens only when their authorizer grants it
// (admitAdHocSession), and each command it gives is judged and accounted as
// theirs (identifyCommand), so what the client declares only narrows what they
// may do. Operations and declarations outside the short list of such a session
// are refused (refuseOperatorOperation, refuseOperatorDeclaration). ctx is the transport's context, which says where a commit comes from.
//
// Blocks until the connection closes or the server shuts down.
// Caller MUST close reader and writer after this returns.
func (s *Server) HandleAdHocPluginSession(ctx context.Context, caller plugin.CallerIdentity, reader io.ReadCloser, writer io.WriteCloser) error {
	defer s.accountAdHocSession(ctx, &caller)()
	if err := s.admitAdHocSession(ctx, &caller); err != nil {
		return err
	}
	operator := process.Operator{Caller: caller}
	if origin, known := sourceaccess.CommitOriginFromContext(ctx); known {
		operator.CommitOrigin = &origin
	}
	name, err := generateAdHocName()
	if err != nil {
		return fmt.Errorf("generate session name: %w", err)
	}
	logger().Info("plugin debug session opened", "user", caller.Username, "remote", caller.RemoteAddr, "plugin", name)

	proc := process.NewOperatorProcess(plugin.PluginConfig{
		Name:     name,
		Internal: true, // No external process to manage.
	}, operator)
	// The initializer may issue commands before the handshake returns. Reserve
	// its identity here; lookupPluginCommandProfile admits it only after ready.
	if err := s.reserveAdHocProfileOwner(proc); err != nil {
		return err
	}
	defer s.endAdHocSession(proc)

	// Build PluginConn from the raw reader/writer — same stack as InitConns
	// but without requiring net.Conn (SSH channels are not net.Conn).
	rpcConn := rpc.NewConn(reader, writer)
	// SSH channels do not implement SetWriteDeadline, so writes here are
	// governed by the rpc write watchdog; label it for watchdog logs/metrics.
	rpcConn.SetLabel(name)
	mux := rpc.NewMuxConn(rpcConn)
	proc.SetConn(pluginipc.NewMuxPluginConn(mux))
	proc.SetRunning(true)

	// From here Stage 1 may register under the session's name. This defer runs
	// after the runtime loop's own cleanup and before endAdHocSession drops the
	// owner entry, so the name stays reserved until its registrations are gone.
	defer s.releaseAdHocRegistrations(proc)

	// Run the 5-stage handshake outside any tier barrier: an ad-hoc session is
	// not part of tier-ordered startup, so every stageTransition returns true
	// immediately (runUnbarrieredStartupHandshake, restart.go).
	s.runUnbarrieredStartupHandshake(s.ctx, proc)

	if proc.Stage() < plugin.StageRunning {
		// The person reads this text and not the answer the client got.
		if cause := proc.StartupError(); cause != nil {
			return fmt.Errorf("handshake incomplete: reached stage %d: %w", proc.Stage(), cause)
		}
		return fmt.Errorf("handshake incomplete: reached stage %d", proc.Stage())
	}

	// Enter runtime command loop (blocks until disconnect).
	s.handleSingleProcessCommandsRPC(proc)
	return nil
}

// reserveAdHocProfileOwner keeps a random collision from taking another
// session's identity or a configured endpoint's declarations during startup.
func (s *Server) reserveAdHocProfileOwner(proc *process.Process) error {
	name := proc.Name()
	occupied := s.hasManagedProfileOwner(name)
	if !occupied {
		_, occupied = s.adHocOwners.LoadOrStore(name, proc)
	}
	if occupied {
		return fmt.Errorf("generated plugin session name %q is already in use: reconnect to generate a new name", name)
	}
	return nil
}

// A configured endpoint owns its identity even while it is stopped or still
// waiting to start. Check at reservation and at authorization because a reload
// may introduce a matching name while an SSH session is open.
func (s *Server) hasManagedProfileOwner(name string) bool {
	if registry.Has(name) {
		return true
	}
	if s.hasConfiguredPlugin(name) {
		return true
	}
	if findEndpointFilter(s.DeliveryGraph().Compiled(), name, plugin.EndpointPath(name)) != nil {
		return true
	}
	pm := s.procManager.Load()
	if pm == nil {
		return false
	}
	if pm.Get(name) != nil {
		return true
	}
	return slices.Contains(pm.ConfiguredNames(), name)
}

// releaseAdHocRegistrations takes back everything an ad-hoc session registered:
// its registry row and its sends. No other session reuses the random name, so
// what stayed would be held until the daemon stops.
//
// It takes the road of every plugin that ends, which also covers the families,
// commands and capabilities that refuseOperatorDeclaration and
// refuseOperatorCapabilities refuse a person. It never puts the session into openPolicyOwed: an ad-hoc
// session has no successor, so it must never leave a fail-closed OPEN-policy
// window behind.
//
// The caller MUST call it after the handshake and the runtime loop have
// returned. Both serve the session's calls into the engine before they return,
// so the release waits for nothing: the runtime loop has run the cleanup of a
// session that reached running, and the release runs it for one that did not.
func (s *Server) releaseAdHocRegistrations(proc *process.Process) {
	s.releasePluginRegistrationsWithOpenPolicy(proc, false)
}

// endAdHocSession forgets an ad-hoc session that ended, on every return, a
// failed handshake included: its name is random and never comes back. It also
// clears the active warnings and the report-issue rate window of that name. A
// session has neither while report-issue is closed to a person
// (refuseOperatorOperation), and no process manager would clear them for it.
func (s *Server) endAdHocSession(proc *process.Process) {
	name := proc.Name()
	if owner, _ := s.adHocOwners.Load(name); owner != proc {
		return
	}
	report.ClearSource(name)
	s.forgetPluginReports(name)
	s.adHocOwners.CompareAndDelete(name, proc)
}

// generateAdHocName creates a unique name for an ad-hoc plugin session.
// Uses "cli-debug-" prefix with 8 random hex chars to avoid collisions
// with real plugin names.
func generateAdHocName() (string, error) {
	var b [4]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return "cli-debug-" + hex.EncodeToString(b[:]), nil
}
