// Design: docs/architecture/exabgp-bridge.md -- one ExaBGP script's process lifecycle.
// Overview: fleet.go -- the Fleet that owns every script.
//
// One script is one child process, a bounded queue of lines bound for its
// stdin, a stdout reader that translates its ExaBGP commands into Ze CLI
// dispatches, and a single-run watcher that reports the script's exit code to
// its Fleet so the wrapper exits with its script (E-6).

package bridgerun

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"maps"
	"net/netip"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/exabgp/bridge"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// queueDepth bounds the lines held for one script's stdin.
//
// ExaBGP holds the same number for the same reason and calls it
// WRITE_QUEUE_HIGH_WATER (src/exabgp/reactor/api/processes.py).
const queueDepth = 1000

// negotiatedScope describes which peers grant `bgp:negotiated` to a script.
type negotiatedScope uint8

const (
	negotiatedUnspecified negotiatedScope = iota
	negotiatedAll
	negotiatedNone
	negotiatedPeers
)

// queuedEvent pairs one BGP event line with the hold generation active when
// sendOwned queued it so writeLoop flushes each refresh's events behind its
// own answer even when a second refresh holds immediately after.
type queuedEvent struct {
	line []byte
	hold uint64
}

// script is one running ExaBGP API process.
//
// It owns two goroutines for as long as the Fleet runs: runOnce, which reads
// the child's stdout until EOF and reaps the child once, and writeLoop, which
// drains the queue into the child's stdin.
type script struct {
	name  string
	argv  []string
	log   *slog.Logger
	forms FormSpecs

	// filterMu guards translator, negScope, negPeers, peerRouterIDs,
	// wildcardPeers, routerIDsLoaded, and filterGen across concurrent
	// ApplyFilter, Broadcast, and batch calls.
	filterMu        sync.RWMutex
	translator      bridge.Translator
	negScope        negotiatedScope
	negPeers        map[netip.Addr]bool
	peerRouterIDs   map[netip.Addr]netip.Addr
	wildcardPeers   []string
	routerIDsLoaded bool
	filterGen       uint64

	// api is the API version this script is held to and the format its events
	// are written in (bridge.ScriptVersion).
	api *bridge.ScriptVersion

	// ack answers this script after each dispatched command.
	ack bridge.AckMode

	// group is the script's `group start` buffer (bridge.Group).
	group bridge.Group

	// queue carries BGP events bound for the child's stdin (lossy when full so
	// a slow script cannot backpressure event delivery). control carries
	// command acknowledgments and replies, which are prioritized over events
	// and never dropped when the event queue fills. A nil control line ends one
	// hold (Release). closing signals writeLoop to drain pending lines, emit
	// shutdownLine (if any), and close stdin.
	queue   chan queuedEvent
	control chan []byte
	closing chan struct{}

	// holdGen counts route refreshes that entered Hold; sendOwned tags each
	// event with it. writeLoop advances releasedGen on each nil Release and
	// buffers events with hold > releasedGen in held until their Release arrives.
	holdGen     atomic.Uint64
	releasedGen uint64
	held        []queuedEvent

	// drained is closed by writeLoop once it has written its last queued line
	// and closed the child's stdin; reaped is closed by runOnce once the child
	// has been reaped.
	drained chan struct{}
	reaped  chan struct{}

	dropped atomic.Uint64

	// mu guards the child, its pipes, closed, and shutdownLine across runOnce,
	// writeLoop, and Stop. No write into a pipe is performed while it is held.
	mu           sync.Mutex
	closed       bool
	shutdownLine []byte
	child        *exec.Cmd
	stdin        io.WriteCloser
	stdout       io.ReadCloser
}

func newScript(log *slog.Logger, translator bridge.Translator, setting *atomic.Uint32, s Script) *script {
	return &script{
		api:        bridge.NewScriptVersion(s.Name, log, s.Encoder, setting),
		name:       s.Name,
		argv:       s.Argv,
		log:        log,
		forms:      s.Forms,
		translator: translator,
		negScope:   negotiatedAll,
		ack:        bridge.NewAckMode(),
		queue:      make(chan queuedEvent, queueDepth),
		control:    make(chan []byte, queueDepth),
		closing:    make(chan struct{}),
	}
}

// setFilter updates the script's send scope and negotiated-block grant set
// atomically under filterMu, invalidating cached peer router-IDs so the next
// `next-hop self` batch refreshes against the updated bus scope.
func (s *script) setFilter(peers []string, noPeers bool, negScope negotiatedScope, negPeers map[netip.Addr]bool) {
	s.filterMu.Lock()
	s.translator.Peers = slices.Clone(peers)
	s.translator.NoPeers = noPeers
	s.negScope = negScope
	s.negPeers = negPeers
	s.peerRouterIDs = nil
	s.wildcardPeers = nil
	s.routerIDsLoaded = false
	s.filterGen++
	s.filterMu.Unlock()
}

// setAPIEndpointMap updates the script's ExaBGP process-name to Ze bus
// endpoint-name map under filterMu.
func (s *script) setAPIEndpointMap(endpoints map[string]string) {
	s.filterMu.Lock()
	s.translator.SetAPIEndpointMap(endpoints)
	s.filterMu.Unlock()
}

// bindExitDisposition wires ScriptVersion.SetOnAdopt so adopting API 4 states
// "keep" and adopting API 6 states "withdraw" through SetExitDisposition before
// any route from that command is dispatched.
func (s *script) bindExitDisposition(ctx context.Context, d Dispatcher) {
	setter, ok := d.(ExitDispositionSetter)
	if !ok {
		s.api.SetOnAdopt(nil)
		return
	}
	s.api.SetOnAdopt(func(version bridge.APIVersion) {
		var disposition string
		switch version {
		case bridge.APIV4:
			disposition = rpc.ExitDispositionKeep
		case bridge.APIV6:
			disposition = rpc.ExitDispositionWithdraw
		case bridge.APIVersionUnspecified, bridge.APIVersionAuto:
			return
		default:
			panic("BUG: bridgerun: invalid bridge API version")
		}
		if err := setter.SetExitDisposition(ctx, disposition); err != nil {
			if ctx.Err() == nil {
				s.log.Warn("exabgp-bridge: set exit disposition failed",
					"code", codeDoctorExitDispositionFailed,
					"script", s.name, "disposition", disposition, "error", err)
			}
		}
	})
}

// snapshotTranslator returns a safe copy of the script's current Translator.
func (s *script) snapshotTranslator() bridge.Translator {
	s.filterMu.RLock()
	tr := s.translator
	if len(s.peerRouterIDs) > 0 {
		tr.PeerRouterIDs = maps.Clone(s.peerRouterIDs)
	}
	if len(s.wildcardPeers) > 0 {
		tr.WildcardPeers = slices.Clone(s.wildcardPeers)
	}
	s.filterMu.RUnlock()
	return tr
}

// invalidateRouterIDs clears cached peer router-IDs and wildcard peer lists
// after a neighbor create or delete so the next `next-hop self` batch sees the
// updated peer set.
func (s *script) invalidateRouterIDs() {
	s.filterMu.Lock()
	s.peerRouterIDs = nil
	s.wildcardPeers = nil
	s.routerIDsLoaded = false
	s.filterGen++
	s.filterMu.Unlock()
}

// ensurePeerRouterIDs lazily populates cached per-peer IPv4 router-IDs and
// wildcard peers from `show bgp peer | session-facts` when a batch uses
// `next-hop self` and may reach an IPv6 peer whose router-ID is not yet cached.
// Lookup errors are logged and never fail the batch so non-IPv6 paths and
// callers without session-facts support stay unaffected.
func (s *script) ensurePeerRouterIDs(ctx context.Context, d Dispatcher, lines []string) {
	need, gen := s.needsRouterIDLookup(lines)
	if !need {
		return
	}
	cmd := bridge.ShowNeighborCommand(&bridge.ShowNeighborQuery{Mode: bridge.ShowNeighborModeSummary})
	_, detail, err := d.DispatchCommand(ctx, cmd)
	if err != nil {
		s.log.Warn("exabgp-bridge: peer router-id lookup failed; IPv4 next-hop self will pass through unchanged",
			"code", codeDoctorRouterIDLookupFailed, "script", s.name, "error", err, "cmd", cmd)
		return
	}
	peers, err := bridge.ParseShowNeighborPeers(detail)
	if err != nil {
		s.log.Warn("exabgp-bridge: peer router-id lookup returned unreadable session facts; IPv4 next-hop self will pass through unchanged",
			"code", codeDoctorRouterIDLookupFailed, "script", s.name, "error", err, "cmd", cmd)
		return
	}

	routerIDs := make(map[netip.Addr]netip.Addr, len(peers))
	wildcard := make([]string, 0, len(peers))
	for i := range peers {
		if !peers[i].Address.IsValid() {
			continue
		}
		addrText := peers[i].Address.String()
		if !slices.Contains(wildcard, addrText) {
			wildcard = append(wildcard, addrText)
		}
		if peers[i].RouterID.IsValid() && peers[i].RouterID.Is4() {
			routerIDs[peers[i].Address] = peers[i].RouterID
		}
	}

	s.filterMu.Lock()
	if s.filterGen == gen {
		s.peerRouterIDs = routerIDs
		s.wildcardPeers = wildcard
		s.routerIDsLoaded = true
	}
	s.filterMu.Unlock()
}

// needsRouterIDLookup reports whether a `next-hop self` batch needs a fresh
// `show bgp peer | session-facts` query together with the filterGen snapshot.
func (s *script) needsRouterIDLookup(lines []string) (bool, uint64) {
	s.filterMu.RLock()
	defer s.filterMu.RUnlock()

	if s.translator.NoPeers {
		return false, s.filterGen
	}
	if len(s.translator.Peers) == 0 {
		if !s.routerIDsLoaded {
			return true, s.filterGen
		}
		if len(s.wildcardPeers) == 0 {
			return true, s.filterGen
		}
	} else {
		for _, peer := range s.translator.Peers {
			addr, err := netip.ParseAddr(peer)
			if err != nil {
				continue
			}
			if !addr.Is6() {
				continue
			}
			if !s.routerIDsLoaded {
				return true, s.filterGen
			}
			if !s.peerRouterIDs[addr].IsValid() {
				return true, s.filterGen
			}
		}
	}
	for _, line := range lines {
		if !lineHasNextHopSelf(line) {
			continue
		}
		if lineHasUncachedIPv6Peer(line, s.peerRouterIDs) {
			return true, s.filterGen
		}
	}
	return false, s.filterGen
}

// batchHasNextHopSelf reports whether any line in lines contains both the
// `next-hop` and `self` words (case-insensitive).
func batchHasNextHopSelf(lines []string) bool {
	return slices.ContainsFunc(lines, lineHasNextHopSelf)
}

func lineHasNextHopSelf(line string) bool {
	hasNextHop := false
	hasSelf := false
	for word := range strings.FieldsSeq(line) {
		trimmed := strings.Trim(word, ";{}")
		if strings.EqualFold(trimmed, "next-hop") {
			hasNextHop = true
		}
		if strings.EqualFold(trimmed, "self") {
			hasSelf = true
		}
		if hasNextHop && hasSelf {
			return true
		}
	}
	return false
}

// lineHasUncachedIPv6Peer scans the peer-selector prefix of line (before
// `announce` or `withdraw`) for an IPv6 remote peer address absent from cached.
func lineHasUncachedIPv6Peer(line string, cached map[netip.Addr]netip.Addr) bool {
	skipValue := false
	for word := range strings.FieldsSeq(line) {
		cleaned := strings.Trim(word, "[],")
		if skipValue {
			skipValue = false
			continue
		}
		switch strings.ToLower(cleaned) {
		case "announce", "withdraw":
			return false
		case "local-ip", "local-address", "router-id":
			skipValue = true
			continue
		}
		addr, err := netip.ParseAddr(cleaned)
		if err != nil {
			continue
		}
		if !addr.Is6() {
			continue
		}
		if !cached[addr].IsValid() {
			return true
		}
	}
	return false
}

// batchMutatesNeighbors reports whether any line creates or deletes a neighbor
// in either API 4 (`create|delete neighbor`) or API 6 (`peer create|delete`).
func batchMutatesNeighbors(lines []string) bool {
	return slices.ContainsFunc(lines, lineMutatesNeighbor)
}

func lineMutatesNeighbor(line string) bool {
	fields := strings.Fields(line)
	if len(fields) < 2 {
		return false
	}
	first := strings.ToLower(fields[0])
	second := strings.ToLower(fields[1])
	switch first {
	case "create", "delete":
		return second == "neighbor"
	case "peer":
		if second == "create" {
			return true
		}
		return second == "delete"
	default:
		return false
	}
}

// grantsNegotiated reports whether peer grants `bgp:negotiated` to this script.
func (s *script) grantsNegotiated(peer string) bool {
	s.filterMu.RLock()
	scope := s.negScope
	peers := s.negPeers
	s.filterMu.RUnlock()

	switch scope {
	case negotiatedAll:
		return true
	case negotiatedNone:
		return false
	case negotiatedPeers:
		addr, err := netip.ParseAddr(peer)
		if err != nil {
			return false
		}
		return peers[addr]
	case negotiatedUnspecified:
		panic("BUG: bridgerun: negotiated scope unspecified")
	default:
		panic("BUG: bridgerun: invalid negotiated scope")
	}
}

// start forks the child process once.
func (s *script) start(ctx context.Context) error {
	if len(s.argv) == 0 {
		return errors.New("no run command")
	}

	//nolint:gosec // G204: the operator's own script command is what the wrapper exists to run.
	c := exec.CommandContext(ctx, s.argv[0], s.argv[1:]...)
	sin, err := c.StdinPipe()
	if err != nil {
		return err
	}
	sout, err := c.StdoutPipe()
	if err != nil {
		//nolint:errcheck // best-effort cleanup of stdin pipe on StdoutPipe failure.
		_ = sin.Close()
		return err
	}
	c.Stderr = os.Stderr

	if err := c.Start(); err != nil {
		return err
	}

	s.mu.Lock()
	s.child = c
	s.stdin = sin
	s.stdout = sout
	s.mu.Unlock()
	s.api.Reset()
	s.group = bridge.Group{}
	return nil
}

// logStartFailure tells the operator that the script could not be forked.
func (s *script) logStartFailure(err error) {
	program := "the program"
	if len(s.argv) > 0 {
		program = s.argv[0]
	}
	s.log.Error("exabgp-bridge script could not start, so no route it announces or withdraws reaches any peer",
		"script", s.name,
		"run", strings.Join(s.argv, " "),
		"error", err,
		"path", os.Getenv("PATH"),
		"action", "give the full path of "+program+" in the endpoint external run command, or put the directory that holds "+program+" on ze's PATH, and make "+program+" executable")
}

// runOnce is the script's single-run watcher goroutine. It reads the child's
// stdout until EOF, reaps the child once without respawning it (E-6), and
// notifies the Fleet with the script's exit status when the exit was not
// caused by Shutdown/Stop or context cancellation.
func (s *script) runOnce(ctx context.Context, f *Fleet, d Dispatcher, reaped chan<- struct{}) {
	defer close(reaped)

	s.read(ctx, d)
	exitErr := s.reap()

	if ctx.Err() != nil {
		return
	}
	if f.stopped() {
		return
	}

	exitCode := 0
	if exitErr != nil {
		if ee, ok := errors.AsType[*exec.ExitError](exitErr); ok {
			exitCode = ee.ExitCode()
		} else {
			exitCode = 1
		}
	}
	s.log.Info("exabgp-bridge script exited", "script", s.name, "exit_code", exitCode)
	f.notifyScriptExit(exitCode)
}

// read consumes the child's stdout until the pipe closes, turning each read
// into one batch of commands.
func (s *script) read(ctx context.Context, d Dispatcher) {
	s.mu.Lock()
	sout := s.stdout
	s.mu.Unlock()
	if sout == nil {
		return
	}

	batches := make(chan []string, bridge.BatchQueueDepth)

	var dispatching sync.WaitGroup
	dispatching.Go(func() {
		for lines := range batches {
			s.batch(ctx, d, lines)
		}
	})

	defer func() {
		close(batches)
		dispatching.Wait()
	}()

	reader := bridge.NewBatchReader(sout)
	for {
		if ctx.Err() != nil {
			return
		}
		lines, err := reader.Next()
		if len(lines) > 0 {
			select {
			case batches <- lines:
			case <-ctx.Done():
				return
			}
		}
		if err == nil {
			continue
		}
		if !errors.Is(err, io.EOF) {
			s.log.Warn("exabgp-bridge script stdout read error", "script", s.name, "error", err)
		}
		return
	}
}

// batch translates, nets, dispatches, flushes, and answers the lines of one
// read through bridge.ScriptLines.Batch.
func (s *script) batch(ctx context.Context, d Dispatcher, lines []string) {
	if batchHasNextHopSelf(lines) {
		s.ensurePeerRouterIDs(ctx, d, lines)
	}
	bridge.ScriptLines{
		Name:       s.name,
		Log:        s.log,
		Translator: s.snapshotTranslator(),
		API:        s.api,
		Ack:        &s.ack,
		Group:      &s.group,
		Events:     s,
	}.Batch(ctx, scriptRunner{s: s, d: d}, s.writer(ctx), lines)
	if batchMutatesNeighbors(lines) {
		s.invalidateRouterIDs()
	}
}

// scriptRunner is how bridgerun reaches ze for one script's batch.
type scriptRunner struct {
	s *script
	d Dispatcher
}

// Dispatch hands ze one command through the plugin dispatcher.
func (r scriptRunner) Dispatch(ctx context.Context, command string) error {
	_, _, err := r.d.DispatchCommand(ctx, command)
	return err
}

// Flush drains the forward pool of the peers selector names.
func (r scriptRunner) Flush(ctx context.Context, selector string) error {
	return r.s.flush(ctx, r.d, selector)
}

// Status performs a `status` line.
func (r scriptRunner) Status(ctx context.Context, asJSON bool) ([]byte, bridge.BatchAnswer) {
	return r.s.status(ctx, r.d, asJSON)
}

// ShowNeighbor performs a `show neighbor` or `peer [<sel>] show` line.
func (r scriptRunner) ShowNeighbor(ctx context.Context, version bridge.APIVersion, query *bridge.ShowNeighborQuery) ([]byte, bridge.BatchAnswer) {
	return r.s.showNeighbor(ctx, r.d, version, query)
}

// flush drains the forward pool of the peers selector names.
func (s *script) flush(ctx context.Context, d Dispatcher, selector string) error {
	var tb textbuf.Buffer
	flush := tb.Str("request peer ").Str(selector).Str(" flush").String()
	_, _, err := d.DispatchCommand(ctx, flush)
	return err
}

// status performs a `status` line from ze's peer list.
func (s *script) status(ctx context.Context, d Dispatcher, asJSON bool) ([]byte, bridge.BatchAnswer) {
	_, detail, err := d.DispatchCommand(ctx, bridge.StatusPeerCommand)
	if err != nil {
		s.log.Warn("exabgp-bridge status: peer list refused", "script", s.name, "error", err, "cmd", bridge.StatusPeerCommand)
		return nil, bridge.BatchAnswer{Failed: true, Error: err.Error()}
	}
	peers, err := bridge.StatusPeers(detail)
	if err != nil {
		s.log.Warn("exabgp-bridge status: peer list unreadable", "script", s.name, "error", err)
		return nil, bridge.BatchAnswer{Failed: true, Error: err.Error()}
	}
	return bridge.StatusReply(peers, asJSON), bridge.BatchAnswer{}
}

// showNeighbor performs a `show neighbor` or `peer [<sel>] show` line via ze's
// `session-facts` peer command projection. Unreadable daemon replies are
// normalized into the failure path without echoing raw reply data.
func (s *script) showNeighbor(ctx context.Context, d Dispatcher, version bridge.APIVersion, query *bridge.ShowNeighborQuery) ([]byte, bridge.BatchAnswer) {
	cmd := bridge.ShowNeighborCommand(query)
	_, detail, err := d.DispatchCommand(ctx, cmd)
	if err != nil {
		s.log.Warn("exabgp-bridge show neighbor: peer query refused",
			"code", diagnostic.CodeDoctorPluginRequestRefused,
			"script", s.name, "error", err, "cmd", cmd)
		return nil, bridge.BatchAnswer{Failed: true, Error: err.Error()}
	}
	peers, err := bridge.ParseShowNeighborPeers(detail)
	if err != nil {
		s.log.Warn("exabgp-bridge show neighbor: peer data unreadable",
			"code", diagnostic.CodeDoctorPluginRequestRefused,
			"script", s.name, "error", err)
		return nil, bridge.BatchAnswer{Failed: true, Error: err.Error()}
	}
	reply, err := bridge.ShowNeighborReply(version, query, peers)
	if err != nil {
		s.log.Warn("exabgp-bridge show neighbor: query matched no peer",
			"code", diagnostic.CodeDoctorPluginRequestRefused,
			"script", s.name, "error", err)
		return nil, bridge.BatchAnswer{Failed: true, Error: err.Error()}
	}
	return reply, bridge.BatchAnswer{}
}

// reap waits for the exited child, forgets its pipes, and returns Wait's error.
func (s *script) reap() error {
	s.mu.Lock()
	c := s.child
	s.mu.Unlock()

	var exitErr error
	if c != nil {
		exitErr = c.Wait()
	}

	s.mu.Lock()
	s.child = nil
	s.stdin = nil
	s.stdout = nil
	s.mu.Unlock()
	return exitErr
}

// writeLoop drains control replies (prioritized) and BGP events into the
// child's stdin, writes any shutdown line once closing is signaled, and closes
// drained after closing the child's stdin.
//
// The priority alone does not put an answer before the events its command
// caused: an event can arrive while the answer is not queued yet. Hold covers
// that gap for a route refresh.
func (s *script) writeLoop(drained chan<- struct{}) {
	defer close(drained)

	for {
		// Prioritize command acks/replies so an UPDATE burst cannot starve a
		// script waiting synchronously for `done` or `error`.
		s.drainControl()

		select {
		case line := <-s.control:
			s.writeControl(line)
		case ev := <-s.queue:
			s.writeQueuedEvent(ev)
		case <-s.closing:
			s.drainAndClose()
			return
		}
	}
}

// drainControl handles every queued command reply or release before the next
// queued BGP event is processed.
func (s *script) drainControl() {
	for {
		select {
		case line := <-s.control:
			s.writeControl(line)
		default:
			return
		}
	}
}

// writeControl writes one command reply, or, for the nil line Release queues,
// advances releasedGen and flushes events held from that generation or earlier.
func (s *script) writeControl(line []byte) {
	if line != nil {
		s.writeLine(line)
		return
	}
	s.releasedGen++
	s.writeHeldUpTo(s.releasedGen)
}

// writeEvent writes one event, or keeps it while holdGen exceeds releasedGen.
func (s *script) writeEvent(line []byte) {
	s.writeQueuedEvent(queuedEvent{line: line, hold: s.holdGen.Load()})
}

// writeQueuedEvent writes ev at once when its hold generation has already been
// released, or buffers it up to bridge.HeldEventsMax until that Release runs.
func (s *script) writeQueuedEvent(ev queuedEvent) {
	if ev.hold <= s.releasedGen {
		s.writeLine(ev.line)
		return
	}
	s.held = append(s.held, ev)
	if len(s.held) < bridge.HeldEventsMax {
		return
	}
	s.log.Warn("exabgp-bridge: a route refresh is still unanswered and its held events reached the limit, so they are written before its answer",
		"code", codeDoctorRefreshAnswerLate, "script", s.name, "events", len(s.held))
	s.writeHeld()
}

// writeHeldUpTo writes every held event from hold generation gen or earlier in
// arrival order, keeping later-generation events buffered.
func (s *script) writeHeldUpTo(gen uint64) {
	n := 0
	for _, ev := range s.held {
		if ev.hold <= gen {
			s.writeLine(ev.line)
			continue
		}
		s.held[n] = ev
		n++
	}
	clear(s.held[n:])
	if n == 0 {
		s.held = nil
		return
	}
	s.held = s.held[:n]
}

// writeHeld writes the held events in the order they arrived.
func (s *script) writeHeld() {
	for _, ev := range s.held {
		s.writeLine(ev.line)
	}
	clear(s.held)
	s.held = nil
}

// drainAndClose flushes buffered replies and events, writes the ExaBGP
// shutdown line (if any) behind them, and closes the child's stdin. It ends
// every hold, because no later reply is written.
func (s *script) drainAndClose() {
	s.drainControl()
	s.writeHeld()
	for {
		select {
		case ev := <-s.queue:
			s.writeLine(ev.line)
		default:
			goto writeShutdown
		}
	}
writeShutdown:
	s.mu.Lock()
	shutdownLine := s.shutdownLine
	w := s.stdin
	s.mu.Unlock()

	if len(shutdownLine) > 0 {
		s.writeLine(shutdownLine)
	}
	if w != nil {
		// refuse-by-default: guards script.closeQueue -- teardown close of child stdin after queue closed
		if err := w.Close(); err != nil {
			s.log.Debug("exabgp-bridge close script stdin", "script", s.name, "error", err)
		}
	}
}

// writeLine writes one complete line to the child's stdin pipe.
func (s *script) writeLine(line []byte) {
	s.mu.Lock()
	w := s.stdin
	s.mu.Unlock()
	if w == nil {
		s.dropped.Add(1)
		return
	}
	// refuse-by-default: guards script.runOnce -- broken stdin pipe means the script exited; runOnce reads stdout to EOF, calls script.reap, and reports exit to Fleet.notifyScriptExit
	if _, err := w.Write(line); err != nil {
		s.log.Debug("exabgp-bridge write to script failed", "script", s.name, "error", err)
	}
}

// send copies and queues one BGP event line for this script's stdin (lossy if full).
func (s *script) send(line []byte) {
	held := make([]byte, len(line))
	copy(held, line)
	s.sendOwned(held)
}

// sendOwned queues a caller-owned BGP event line without allocating a copy.
// The caller MUST NOT mutate line after passing it to sendOwned.
func (s *script) sendOwned(line []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return
	}
	ev := queuedEvent{line: line, hold: s.holdGen.Load()}
	select {
	case s.queue <- ev:
	default:
		if s.dropped.Add(1) == 1 {
			s.log.Warn("exabgp-bridge script is not reading its stdin; lines are dropped",
				"script", s.name, "depth", queueDepth)
		}
	}
}

// sendControl queues one command reply or acknowledgment without dropping it
// when the BGP event queue is full.
func (s *script) sendControl(ctx context.Context, line []byte) {
	held := make([]byte, len(line))
	copy(held, line)
	s.queueControl(ctx, held)
}

// Hold implements bridge.EventHolder. It is set at once rather than queued, so
// it never waits for a script that does not read.
func (s *script) Hold() { s.holdGen.Add(1) }

// Release implements bridge.EventHolder. It travels behind the replies already
// queued, so the held events follow them.
func (s *script) Release(ctx context.Context, _ io.Writer) { s.queueControl(ctx, nil) }

// queueControl queues one caller-owned control line for writeLoop, unless the
// script is closing.
func (s *script) queueControl(ctx context.Context, line []byte) {
	select {
	case <-s.closing:
		return
	default:
	}
	select {
	case s.control <- line:
	case <-s.closing:
	case <-ctx.Done():
	}
}

// ended answers the channels the writer and watcher close when each ends.
func (s *script) ended() (drained, reaped <-chan struct{}) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.drained, s.reaped
}

// closeQueue ends the writer goroutine, which closes the child's stdin.
func (s *script) closeQueue() {
	s.closeWithShutdown(nil)
}

// closeWithShutdown records an optional ExaBGP shutdown line to be written
// behind all buffered output, then signals writeLoop to drain and close stdin.
func (s *script) closeWithShutdown(line []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return
	}
	if len(line) > 0 {
		s.shutdownLine = make([]byte, len(line))
		copy(s.shutdownLine, line)
	}
	s.closed = true
	close(s.closing)
}

// reportDrops logs lines dropped when the script stopped reading stdin.
func (s *script) reportDrops() {
	if n := s.dropped.Load(); n > 0 {
		s.log.Warn("exabgp-bridge script missed lines", "script", s.name, "lines", n)
	}
}

// writer answers an io.Writer that queues command replies and acknowledgments
// onto the prioritized lossless control channel.
func (s *script) writer(ctx context.Context) io.Writer { return queueWriter{s: s, ctx: ctx} }

type queueWriter struct {
	s   *script
	ctx context.Context
}

func (w queueWriter) Write(p []byte) (int, error) {
	w.s.sendControl(w.ctx, p)
	return len(p), nil
}
