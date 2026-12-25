// Design: docs/architecture/api/process-protocol.md — the post-startup callback
// Overview: startup.go — signalStartupComplete, which makes the once-per-daemon fan-out or leaves it owed to a hold
// Related: startup_claims.go — the DECLARATIVE channel this callback must not replace
// Related: startup_autoload.go — autoLoadForNewConfigPaths, the mid-life fan-out

package server

import (
	"context"
	"errors"
	"time"

	plugipc "github.com/ze-software/ze/internal/component/plugin/ipc"
	"github.com/ze-software/ze/internal/component/plugin/process"
)

// postStartupTimeout bounds the wait for a plugin to process the post-startup
// callback. Plugins with expensive OnAllPluginsReady handlers (e.g., those
// that issue a DispatchCommand to another plugin) must complete within this
// window or the callback is abandoned; this prevents one slow handler from
// blocking engine bookkeeping.
const postStartupTimeout = 10 * time.Second

// sendPostStartupToAll delivers the post-startup callback to every running
// plugin. Each delivery runs in its own goroutine with a bounded timeout, so
// one slow or broken plugin cannot delay notification to the rest. A failure
// is reported by recordPostStartupOutcome: at Warn while the daemon runs, at
// Debug only once it is stopping, where a closed connection is expected.
//
// It deliberately does NOT wait. Waiting was tried (2026-07-25) to make
// OnAllPluginsReady handlers ordered before peer startup, so that a handler
// configuring how peer-up is processed could not lose a race against session
// establishment. It DEADLOCKS: this function was then called immediately before
// SignalPluginStartupComplete -> StartPeers, and a handler that waits on peer
// activity (a test observer waiting for routes to reach Adj-RIB-In, for
// instance) then blocks the very peers it is waiting for, until the
// postStartupTimeout fires. Three functional tests failed that way.
//
// So the ordering between a post-startup handler and peer startup is NOT
// guaranteed, and anything that needs to be in place before the first peer-up
// must not rely on this callback. That state is DECLARED instead: a plugin puts
// it in its registration (registry.Registration.Claims) and the engine delivers
// the resolved set on the Stage-2 configure callback, which is part of the
// sequential handshake and therefore completes before peers start. See
// startup_claims.go. Do not move such a decision back onto this fan-out.
func (s *Server) sendPostStartupToAll() {
	// A replacement admitted while this fan-out runs owes its own delivery,
	// even before startupDone closes. Process admission makes it single-shot.
	s.postStartupStarted.Store(true)
	pm := s.procManager.Load()
	if pm == nil {
		return
	}
	for _, proc := range pm.AllProcesses() {
		s.sendPostStartupTo(proc)
	}
}

// HoldPostStartup makes the daemon-wide post-startup fan-out, and every single
// delivery, wait for the release it returns. It exists for the daemon whose
// engine starts subsystems after the plugins: a subsystem registers its
// commands at init and answers them only once it has started, so a plugin told
// that all plugins are ready before then dispatches a command that refuses.
//
// The caller MUST arm the hold before the fan-out begins, which in the daemon
// is before StartWithContext, and MUST call the release once what it waited for
// has started. startupDone and WaitForStartupComplete do not wait for the
// release: the engine joins them before it starts its subsystems. A hold that
// is never released delivers no post-startup callback, which is right for a
// start that failed and is being rolled back.
//
// The release is safe for concurrent use, and a second call does nothing. A
// hold armed while another is armed, or after the fan-out began, is refused.
func (s *Server) HoldPostStartup() (func(), error) {
	s.lifecycleMu.Lock()
	defer s.lifecycleMu.Unlock()
	if s.postStartupStarted.Load() {
		return nil, errors.New("the post-startup fan-out has already begun")
	}
	if s.postStartupHeld.Load() {
		return nil, errors.New("the post-startup fan-out is already held")
	}
	s.postStartupHeld.Store(true)
	return s.releasePostStartup, nil
}

// owePostStartup reports whether the fan-out is held, and records that the
// release now owes it. signalStartupComplete calls it where it would fan out.
// The record and the release share lifecycleMu, so exactly one of the two makes
// the fan-out: a release that came first lifted the hold and this answers false.
func (s *Server) owePostStartup() bool {
	s.lifecycleMu.Lock()
	defer s.lifecycleMu.Unlock()
	held := s.postStartupHeld.Load()
	if held {
		s.postStartupOwed = true
	}
	return held
}

// releasePostStartup ends the hold and makes the fan-out a completed startup
// left owed. A release that comes before startup completes only lifts the
// hold, and signalStartupComplete then fans out itself.
//
// The release runs on its caller's goroutine, which s.wg does not count, so it
// holds one count of s.wg for as long as it starts deliveries: Wait cannot
// return between two of them and leave a delivery running behind it. The
// fan-out itself runs without lifecycleMu, as every other fan-out does.
//
// The hold is cleared before the process list is read. A plugin that becomes
// deliverable after that read finds no hold in sendPostStartupTo and is
// delivered there, so no plugin falls between the two.
func (s *Server) releasePostStartup() {
	if !s.admitReleasedPostStartup() {
		return
	}
	defer s.wg.Done()
	s.sendPostStartupToAll()
}

// admitReleasedPostStartup ends the hold and reports whether the release owes
// the fan-out. On true it has added one count to s.wg, which the caller MUST
// release with Done once the fan-out returned. The count is taken under
// lifecycleMu with Stop not entered: Stop takes that lock to enter, so the
// count is in place before Stop can cancel the server and let Wait drain.
func (s *Server) admitReleasedPostStartup() bool {
	s.lifecycleMu.Lock()
	defer s.lifecycleMu.Unlock()
	if !s.postStartupHeld.Swap(false) {
		return false
	}
	if !s.postStartupOwed {
		return false
	}
	s.postStartupOwed = false
	if !s.postStartupAdmittedLocked() {
		return false
	}
	s.wg.Add(1)
	return true
}

// postStartupAdmittedLocked reports whether a released fan-out may still be
// made: startup succeeded, Stop has not entered and the server context has not
// ended. The caller MUST hold lifecycleMu. A server that was never started
// carries no context and nothing has ended it.
func (s *Server) postStartupAdmittedLocked() bool {
	if s.stopEntered.Load() {
		return false
	}
	if s.startupErr != nil {
		return false
	}
	if s.ctx == nil {
		return true
	}
	return context.Cause(s.ctx) == nil
}

// sendPostStartupToNames delivers the post-startup callback to the named
// plugins and to nobody else.
//
// It exists for the plugins a config reload starts MID-LIFE
// (autoLoadForNewConfigPaths). Those plugins reach no other post-startup
// delivery: sendPostStartupToAll runs once, from signalStartupComplete or from
// the release of a held fan-out, and a later phase does not call it. A reload
// that lands while the fan-out is still held is the exception: nothing is
// delivered here, and the release reaches its plugins (sendPostStartupTo).
// Without this delivery their OnAllPluginsReady handlers therefore never
// ran, and the handler is where a plugin that takes an exclusive role over from
// another one tells the plugin that already holds it (bgp-rs
// claimReplayOwnership, bgp/plugins/rs/server_handlers.go). The declarative
// Stage-2 channel cannot carry that direction: Stage 2 runs per handshake, so a
// plugin configured before the claimant joined is never re-told.
//
// The names, not every running process, because a second delivery re-runs the
// OnAllPluginsReady handler of a plugin that already ran it. Those handlers are
// written for a single call.
//
// The deadlock sendPostStartupToAll records does not reach here: peers are
// already running when a reload lands, so a handler that waits on peer activity
// waits on peers nothing is holding back.
func (s *Server) sendPostStartupToNames(names []string) {
	pm := s.procManager.Load()
	if pm == nil {
		return
	}
	for _, name := range names {
		s.sendPostStartupTo(pm.Get(reloadKey(name)))
	}
}

// sendPostStartupTo delivers the callback to one plugin, on its own goroutine
// with a bounded timeout. A process that is nil or stopped is skipped: there
// is nothing to deliver to. A running process with no connection is recorded
// undelivered, because it will never get the callback.
//
// The server owns that goroutine: it runs on s.wg, the server context ends
// its send when the server stops, and Wait joins it with the runtime
// handlers. Nothing here waits for it, so the fan-out stays unordered against
// peer startup. A delivery that outlived Wait would still read the server and
// the package logger after the daemon believes the plugin server is gone.
//
// While the daemon-wide fan-out is held (HoldPostStartup) no delivery is made
// here either, whoever asks: a restarted plugin, one a reload started, one
// whose peer declarations were just admitted. The release fans out to every
// running plugin, so it reaches that plugin too, and no earlier than the rest.
func (s *Server) sendPostStartupTo(proc *process.Process) {
	if proc == nil || !proc.Running() {
		return
	}
	if s.postStartupHeld.Load() {
		return
	}
	if err := proc.RequirePeerDeclarations(); err != nil {
		return
	}
	conn := proc.Conn()
	if !proc.BeginPostStartupOn(conn) {
		return
	}
	if conn == nil {
		s.recordPostStartupOn(proc, conn, errPostStartupNoConn)
		return
	}
	proc.SetPostStartupOn(conn, process.PostStartupPending, nil)
	s.wg.Go(func() { s.deliverPostStartup(conn, proc) })
}

// errPostStartupNoConn is the post-startup outcome of a running plugin with
// no connection to send the callback on.
var errPostStartupNoConn = errors.New("the plugin has no connection to send the post-startup callback on")

// deliverPostStartup sends the callback to one plugin and records the
// outcome. It is the body of the one goroutine sendPostStartupTo starts per
// plugin on s.wg, bounded by postStartupTimeout and by the server context.
func (s *Server) deliverPostStartup(conn *plugipc.PluginConn, proc *process.Process) {
	ctx, cancel := context.WithTimeout(s.ctx, postStartupTimeout)
	defer cancel()
	err := s.admitParticipantFilter(ctx, proc, conn)
	if err == nil {
		// A handler can await a later live filter. Its execution must never
		// hold the scope delivery slot that the live callback needs.
		err = conn.SendPostStartup(ctx)
	}
	if err == nil {
		err = s.currentFilterConnection(ctx, proc, conn)
	}
	s.recordPostStartupOn(proc, conn, err)
}

// recordPostStartupOutcome records whether a plugin received its post-startup
// callback, for the doctor (AC-17), and says when it did not. While the daemon
// runs a failure is a Warn naming the plugin, the cause and where to look: a
// plugin that misses the callback never starts the work it defers to
// post-startup, and a Debug line left the operator nothing at the default
// level. Once the server context is done the daemon is stopping, a closed
// connection is the expected race, and the line stays at Debug with nothing
// recorded.
func (s *Server) recordPostStartupOutcome(proc *process.Process, err error) {
	s.recordPostStartupOn(proc, proc.Conn(), err)
}

func (s *Server) recordPostStartupOn(proc *process.Process, conn *plugipc.PluginConn, err error) {
	if err == nil {
		proc.SetPostStartupOn(conn, process.PostStartupDelivered, nil)
		return
	}
	if s.ctx.Err() != nil {
		logger().Debug("post-startup callback not delivered: the daemon is stopping",
			"plugin", proc.Name(), "error", err)
		return
	}
	if !proc.SetPostStartupOn(conn, process.PostStartupUndelivered, err) {
		return
	}
	logger().Warn("plugin did not receive its post-startup callback, so work it starts after "+
		"startup is not running; check it is running with `ze show system subsystem list` and read its log",
		"plugin", proc.Name(), "error", err, "code", CodeDoctorPluginPostStartupUndelivered)
}
