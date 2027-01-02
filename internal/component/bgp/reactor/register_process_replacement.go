// Design: docs/architecture/api/process-protocol.md -- a restarted endpoint is told of the sessions already up.
// Related: peer_derived_bindings.go -- the attached up and the catch-up a reload uses.
// Related: repeated_open.go -- the OPENs an OPEN validator is given before the attach.
// Related: receive_publication.go -- receiveHold, which makes the number on the up exact.
// Related: peer_up_delivery.go -- which processes took a session's up.
// Related: register_origin_runtime.go -- the other work joined to a replacement's start.
// RFC: standards/rfc/short/rfc2918.md -- ROUTE-REFRESH, how a replacement learns what the peer sent
package reactor

import (
	"context"
	"maps"
	"slices"
	"time"

	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/process"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
)

func init() {
	if err := pluginserver.RegisterProcessGenerationCleanup(processEnded); err != nil {
		panic("BUG: process replacement cleanup registration failed: " + err.Error())
	}
	if err := pluginserver.RegisterProcessGenerationReady(processReplaced); err != nil {
		panic("BUG: process replacement ready registration failed: " + err.Error())
	}
}

// processEnded runs before a replacement of proc exists.
func processEnded(server *pluginserver.Server, proc *process.Process) {
	if server.TearingDown() {
		return
	}
	adapter, ok := server.Reactor().(*reactorAPIAdapter)
	if !ok {
		return // No BGP reactor, so no session a replacement could miss.
	}
	adapter.r.forgetEndedProcess(proc.Name())
}

func processReplaced(ctx context.Context, server *pluginserver.Server, proc *process.Process) error {
	adapter, ok := server.Reactor().(*reactorAPIAdapter)
	// refuse-by-default: guards attachReplacedProcess -- with no BGP reactor there is no session to tell the replacement about
	if !ok {
		return nil
	}
	manager := server.ProcessManager()
	if manager == nil {
		return nil
	}
	if manager.Get(proc.Name()) != proc {
		return nil // Superseded: the sessions are its successor's to hear of.
	}
	// The OPENs come first and the filters answer before the attach: the attach
	// asks each peer for its routes, and the import filters judge the answers.
	if err := adapter.r.repeatOpens(ctx, proc); err != nil {
		return err
	}
	proc.AdmitOpenPolicy()
	return adapter.r.attachReplacedProcess(ctx, proc.Name())
}

// forgetEndedProcess drops the acknowledgement process name gave of each
// session's up. A session then lists only the processes that still run and were
// told it is up, so a replacement is told of every other one: the sessions its
// predecessor knew, and the ones that came up while no process ran.
func (r *Reactor) forgetEndedProcess(name string) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	for _, peer := range r.peers {
		if session := peer.currentSession(); session != nil {
			session.pluginReadiness.ForgetProcessPeerUp(name)
		}
	}
}

// attachReplacedProcess tells process name about every session that is up, that
// feeds it and that it was not told of, then asks their peers for their routes.
// Before that it sends the addresses of this router again, because a new bgp-rib
// heard none of the earlier events (announceLocalAddresses).
//
// Every session is told before the first peer is asked. A peer answers at once,
// and bgp-rs forwards an UPDATE only to the sessions it was told of: an answer
// ahead of a client's up would never reach that client. The answers would also
// stand in the process's queue ahead of the remaining ups.
//
// A peer that stopped reading can keep its write path busy for longer than ctx
// lasts, and a restart whose ctx ended is rolled back, which leaves the plugin
// down. So the requests wait for busy paths until refreshWaitEnd at most, and one
// that was not sent is reported.
// The caller MUST hold neither r.mu nor a peer's mu.
func (r *Reactor) attachReplacedProcess(ctx context.Context, name string) error {
	r.announceLocalAddresses()
	r.mu.RLock()
	peers := slices.Collect(maps.Values(r.peers))
	r.mu.RUnlock()
	told := make([]replacedAttach, 0, len(peers))
	for _, peer := range peers {
		if err := ctx.Err(); err != nil {
			return err
		}
		if attach, ok := peer.attachReplacedProcess(r, name); ok {
			told = append(told, attach)
		}
	}
	waitEnd := refreshWaitEnd(ctx, r.clock.Now(), len(told))
	for _, attach := range told {
		if err := ctx.Err(); err != nil {
			return err
		}
		attach.requestRoutes(name, waitEnd)
	}
	return nil
}

// refreshWaitMax is how long one ROUTE-REFRESH of attachReplacedProcess waits
// for another writer to give the session's write path back.
const refreshWaitMax = time.Second

// refreshWaitEnd answers when the requests to peers stop waiting for busy write
// paths: refreshWaitMax for each peer, and half of what ctx has left at now for
// all of them, so that ctx outlives the waits. A later request is still sent when
// its path is free.
func refreshWaitEnd(ctx context.Context, now time.Time, peers int) time.Time {
	wait := time.Duration(peers) * refreshWaitMax
	if deadline, ok := ctx.Deadline(); ok {
		wait = min(wait, deadline.Sub(now)/2)
	}
	return now.Add(wait)
}

// replacedAttach is one session that was attached to a replacement and whose
// peer was not yet asked for its routes.
type replacedAttach struct {
	peer     *Peer
	session  *Session
	received bool // the replacement is fed the UPDATEs the peer sends
}

// attachReplacedProcess gives a replacement the events a reload gives a process
// it attaches: a state up with reason rpc.ReasonAttached, then the negotiated
// event. The edge is published already, so an UPDATE can reach the replacement
// before the up. It answers false when the session owes the replacement nothing,
// or ended meanwhile.
//
// A session whose up is still being delivered is left alone: that delivery may
// reach the replacement, and a second up is worse than a missing one.
//
// A session is never restarted for the routes a replacement lacks: a plugin that
// keeps failing would take every peer down with it. When the peer announced
// routes and cannot send them again, the up names no UPDATE instead. The
// replacement holds none of those routes and then does not claim that it does.
func (p *Peer) attachReplacedProcess(r *Reactor, name string) (replacedAttach, bool) {
	p.mu.RLock()
	session := p.session
	phase := p.upPhaseLocked(session)
	p.mu.RUnlock()
	if phase != sessionUpDelivered {
		return replacedAttach{}, false
	}
	if session.pluginReadiness.toldPeerUp(name) {
		return replacedAttach{}, false
	}
	var tokens []string
	for _, edges := range r.DeliveryGraph().PeerProcessEdgesInInstance(p.networkInstance(), p.addrString) {
		if edges.Process == name {
			tokens = edges.Receive
		}
	}
	if len(tokens) == 0 {
		return replacedAttach{}, false
	}
	received, _ := receiveTokensRouteDirections(tokens)
	attach := replacedAttach{peer: p, session: session, received: received}
	processes := []string{name}
	stateNames, negotiatedNames := attachedEventProcesses(plugin.BusBlock{}, processes,
		&effectivePeerBusDiff{afterRecv: map[string][]string{name: tokens}})
	if len(stateNames) == 0 && len(negotiatedNames) == 0 {
		return attach, true // Fed UPDATEs alone: nothing to tell, so nothing to hold the peer for.
	}

	hold := p.holdReceive()
	defer hold.release()
	attachedAfter := p.publishedReceive()
	switch session.feedDirectionsCatchUp(received, false) {
	case feedCatchUpNothing, feedCatchUpRouteRefresh:
	case feedCatchUpUnspecified, feedCatchUpImpossible:
		attachedAfter = 0
	default:
		panic("BUG: invalid bus feed catch-up outcome")
	}
	p.sendAttachedUp(r, session, attachedAfter, stateNames, negotiatedNames)
	hold.release()

	p.mu.RLock()
	current := p.session
	phase = p.upPhaseLocked(current)
	p.mu.RUnlock()
	if current == session && phase == sessionUpDelivered {
		return attach, true
	}
	// The session ended while the replacement was told it is up, so its down may
	// have been delivered first. Whoever gave the up gives the down
	// (sessionUpClosing). That down can also follow the up of a successor, and
	// then only a new session tells the replacement again.
	p.unbindProcesses(r, processes)
	switch phase {
	case sessionUpUnspecified, sessionUpClosing:
	case sessionUpNegotiated, sessionUpDelivering, sessionUpDelivered:
		p.restartForBinding(current, processes, "session changed while a restarted process was told about it: restarting the session")
	default:
		panic("BUG: invalid session up phase")
	}
	return replacedAttach{}, false
}

// requestRoutes asks the peer for its routes again, for a replacement that was
// told of every session by now. Whether the peer owes any is judged here and not
// at the up: its first route can have arrived while another session was told. A
// session that ended since is not asked, because the next one brings the table.
// Each request waits for a busy write path until waitEnd, and no longer than
// refreshWaitMax.
func (attach replacedAttach) requestRoutes(name string, waitEnd time.Time) {
	p := attach.peer
	p.mu.RLock()
	current := p.session
	phase := p.upPhaseLocked(current)
	p.mu.RUnlock()
	if current != attach.session {
		return
	}
	if phase != sessionUpDelivered {
		return
	}
	switch attach.session.feedDirectionsCatchUp(attach.received, false) {
	case feedCatchUpNothing:
	case feedCatchUpRouteRefresh:
		p.requestCatchUpRefresh(attach.session, []string{name}, func(frame []byte) error {
			left := waitEnd.Sub(attach.session.clock.Now())
			return attach.session.sendRouteRefreshWithin(min(left, refreshWaitMax), frame)
		})
	case feedCatchUpUnspecified, feedCatchUpImpossible:
		// Nothing can send those routes again, and the up claimed none of them.
	default:
		panic("BUG: invalid bus feed catch-up outcome")
	}
}
