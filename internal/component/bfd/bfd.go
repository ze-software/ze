// Design: standards/rfc/short/rfc5880.md -- BFD plugin entry point
// Design: docs/research/bfd-implementation-guide.md -- ze plugin layout
// Detail: config.go -- parser for the YANG bfd container
//
// Package bfd is the plugin entry point for Bidirectional Forwarding
// Detection. The implementation lives in sub-packages:
//
//   - packet  -- 24-byte Control packet codec, auth header parser, pool.
//   - session -- per-session state machine, timer arithmetic, Poll/Final.
//   - transport -- UDP transports + in-memory loopback for tests.
//   - engine -- express-loop runtime, session registry, Service interface.
//   - api -- public types (SessionRequest, Key, StateChange, Service).
//   - schema -- YANG module ze-bfd-conf.
//
// This file holds the plugin runtime hook (runBFDPlugin), the package-level
// logger, and the lifecycle that drives the engine package from parsed
// configuration.
package bfd

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/netip"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/ze-software/ze/internal/component/bfd/api"
	"github.com/ze-software/ze/internal/component/bfd/engine"
	"github.com/ze-software/ze/internal/component/bfd/packet"
	"github.com/ze-software/ze/internal/component/bfd/transport"
	ifcomp "github.com/ze-software/ze/internal/component/iface"
	zePlugin "github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/issuequeue"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/clock"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/textbuf"
	vppevents "github.com/ze-software/ze/internal/core/vpp/events"
	"github.com/ze-software/ze/internal/core/vrffollow"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
	"github.com/ze-software/ze/pkg/ze"
)

// pluginLogger is the package-level logger. Set via UseLogger from
// the plugin registration callback.
var pluginLogger atomic.Pointer[slog.Logger]

func init() {
	pluginLogger.Store(slogutil.DiscardLogger())
}

// logger returns the current package-level logger.
func logger() *slog.Logger { return pluginLogger.Load() }

// useLogger swaps in a new logger. Called from the plugin's CLI handler
// after the engine has resolved the per-plugin log level.
func useLogger(l *slog.Logger) {
	if l != nil {
		pluginLogger.Store(l)
	}
}

// loopKey identifies an engine.Loop instance. Each VRF/hop-mode pair has
// its own express loop because the underlying transport.UDP is bound to
// exactly one port and one routing instance.
type loopKey struct {
	vrf  string
	mode api.HopMode
}

// runtimeState owns the live engine.Loop instances and the handles for
// each pinned session. The SDK callbacks, the clients of pluginService and the
// follower (startReopener) all change it, so each of them holds
// runtimeStateGuard while it does.
type runtimeState struct {
	loops map[loopKey]*engine.Loop
	// loopDevices records the SO_BINDTODEVICE name each live loop was created
	// with. A socket cannot be re-bound, so a later apply that wants a
	// different device on an existing loop does not get one, and this is what
	// lets loopFor say so instead of returning a loop that transmits from
	// somewhere else in silence.
	loopDevices map[loopKey]string
	// loopIndexes records the interface index of the device that the sockets of each
	// bound loop are on (boundLoopKeys). It is 0 while the device does not exist, and
	// there is no entry while the sockets could not be opened on it. A socket stays on
	// its index when the device is deleted and made again, so a different index now
	// says that the sockets reach nothing.
	loopIndexes map[loopKey]int
	pinned      map[api.Key]api.SessionHandle
	// discriminators gives every session of every loop its number.
	discriminators *engine.Discriminators
	// linkIndexes reads the interface index of every link of this host, by
	// name. A test replaces it.
	linkIndexes func() (map[string]int, error)
	// subscribeLink subscribes to netlink-backed control-device link events so
	// recreated VPP TAP interfaces wake the follower without an EventBus down/created.
	subscribeLink func(name string) (<-chan ifcomp.LinkEvent, func())
	// newSockets builds the control transport of a loop, and its echo transport or
	// nil. Neither is started. A test replaces it, to open no socket.
	newSockets func(key loopKey, device string, bindV6 bool) (control, echo transport.Transport)
	// isVPPBacked reports whether a session key runs over VPP so form-2
	// VPP restarts reset only VPP-backed sessions. Defaults to
	// defaultIsVPPBacked; tests may override it.
	isVPPBacked    func(api.Key) bool
	cfg            *pluginConfig
	captureEnabled bool
	// undo is what a rollback of the open config transaction restores, nil
	// when no rollback is owed (commitConfig, rollbackConfig).
	undo *configUndo
	// issues is the report-bus reporter loopFor installs on every loop: the
	// plugin report queue (issuequeue.Queue) runBFDPlugin starts; nil in a
	// test that builds the state alone, whose loops then log each problem
	// with the reason it reached no bus.
	issues engine.IssueReporter
	// follower calls openOnDevice for each loop of boundLoopKeys, nil until
	// startReopener. It is atomic because the express loops read it (askLook).
	follower atomic.Pointer[vrffollow.Follower]
	// followed holds what ends the registration of each loop with follower
	// (followDevices).
	followed map[loopKey]func()
	// waitingLoops holds the loops whose warning is raised because their device does not
	// exist. settleWaitingLoops raises it and clears it.
	waitingLoops map[loopKey]bool
	// failedLook is the look whose warning is raised (reportFailedLook), nil when the last
	// look succeeded.
	failedLook *failedLook

	// retiredTxID and retired track named network instances retired during
	// Phase 2 OperationSectionRetire so OnConfigOperationRollback can restore
	// pinned sessions when OnConfigApply has not run or already self-undid.
	retiredTxID string
	retired     map[string]bool
}

// The plugin report queue is the engine's IssueReporter as it stands: the
// method sets match, so no adapter sits between them.
var _ engine.IssueReporter = (*issuequeue.Queue)(nil)

func newRuntimeState() *runtimeState {
	r := &runtimeState{
		loops:          make(map[loopKey]*engine.Loop),
		loopDevices:    make(map[loopKey]string),
		loopIndexes:    make(map[loopKey]int),
		pinned:         make(map[api.Key]api.SessionHandle),
		discriminators: engine.NewDiscriminators(),
		linkIndexes:    vrffollow.LinkIndexes,
		subscribeLink:  ifcomp.Subscribe,
		isVPPBacked:    defaultIsVPPBacked,
		followed:       make(map[loopKey]func()),
		waitingLoops:   make(map[loopKey]bool),
	}
	r.newSockets = r.udpSockets
	return r
}

// loopFor returns the Loop for the given VRF/mode, creating and starting
// it if necessary. Stage 2 extends the transport with SO_BINDTODEVICE
// support, so non-default VRFs bind the socket to the VRF device name.
// Single-hop loops also bind to a session interface when every pinned
// session in that (vrf, single-hop) pair names the same interface; a
// mismatch between pinned interfaces falls back to "no bind-to-device"
// and logs a warning so the operator notices the reduced GTSM depth.
//
// The loop of a named network instance whose VRF device does not exist starts with
// no socket, and its sessions are Down until openOnDevice opens the sockets. When
// the device exists and the sockets cannot be opened on it, loopFor answers the
// error and keeps no loop. A loop of the default instance whose interface does not
// exist has no such wait: the kernel refuses its sockets, and loopFor answers that.
//
// It never opens the sockets of a running loop again: openOnDevice does, on the device
// that the loop was made with.
func (r *runtimeState) loopFor(key loopKey, device string) (*engine.Loop, error) {
	if l, ok := r.loops[key]; ok {
		// The loop keeps the device it was made with: openOnDevice follows that
		// name, and nothing gives a loop another one. A reload that asks for a
		// different device therefore does NOT get it: every session on this loop
		// keeps transmitting from the device the loop was created with. Saying so
		// is the whole repair --
		// silently handing back the loop is how a pinned session moved to
		// another interface stopped coming up with nothing in the log to say
		// why. resolveLoopDevices only sees the sessions of ONE apply, so it
		// cannot answer this on its own.
		// Only a request that NAMES a device can go unapplied. A runtime
		// client asks for none (loopDeviceFor), so comparing every
		// EnsureSession against the loop's binding would warn on the healthy
		// path, on every BGP peer, for a loop applyPinned bound correctly.
		if bound := r.loopDevices[key]; device != "" && bound != device {
			logger().Warn("bfd loop is already bound and cannot be rebound; the new interface is not applied",
				keyNetworkInstance, key.vrf,
				"mode", key.mode.String(),
				"bound-device", bound,
				"requested-device", device,
				"effect", "every session on this loop transmits from the bound device",
				"action", "restart ze to rebind, or keep one interface per network instance for single-hop sessions")
		}
		return l, nil
	}

	// Read before the sockets are opened: a device made again between the two then has
	// another index than the one recorded, and the sockets are replaced.
	index, err := r.deviceIndex(device)
	if err != nil {
		return nil, fmt.Errorf("bfd: start engine loop for %s (network-instance=%s device=%s): %w", key.mode, key.vrf, device, err)
	}
	loop := engine.NewReplaceableLoop(clock.RealClock{})
	loop.SetDiscriminators(r.discriminators)
	attachMetricsHook(loop)
	loop.SetIssueReporter(r.issues)
	loop.SetProfileAuth(r.profileAuthFor(key.mode))
	named := key.vrf != api.DefaultVRF
	if named {
		loop.SetWhenEmpty(r.askLook)
	}
	if startErr := loop.Start(); startErr != nil {
		return nil, fmt.Errorf("bfd: start engine loop for %s (network-instance=%s device=%s): %w", key.mode, key.vrf, device, startErr)
	}
	waits := named && index == 0
	if !waits {
		if openErr := r.openSockets(loop, key, device); openErr != nil {
			return nil, fmt.Errorf("bfd: start engine loop for %s (network-instance=%s device=%s): %w", key.mode, key.vrf, device,
				errors.Join(openErr, loop.Stop()))
		}
	}
	if r.captureEnabled {
		loop.EnableRawCapture()
	}
	r.loops[key] = loop
	r.loopDevices[key] = device
	// An interface of the default instance that appears between the read and the opening has
	// index 0 here and open sockets. It gets no entry, so the next look opens them again.
	if waits || index != 0 {
		r.loopIndexes[key] = index
	}
	r.followDevices()
	logger().Info("bfd loop started",
		keyNetworkInstance, key.vrf,
		"mode", key.mode.String(),
		"device", device,
		"ipv6", r.bindsV6(),
		"sockets-open", !waits,
		"echo", key.mode == api.SingleHop)
	return loop, nil
}

// profileAuthFor returns the engine's profile lookup (engine.ProfileAuth) for
// the loop that runs mode sessions, answered from the config applied now: the
// authentication profile name resolves to, through the applyTo every client
// request goes through, and whether a client of that loop may name it. The
// engine calls the lookup from Loop.EnsureSession, which both of its callers
// (pluginService.EnsureSession and applyPinned) reach holding
// runtimeStateGuard, the lock r.cfg is written under; it MUST NOT be called
// without that lock held.
func (r *runtimeState) profileAuthFor(mode api.HopMode) engine.ProfileAuth {
	return func(name string) (*api.AuthSettings, bool) {
		if r.cfg == nil {
			return nil, false
		}
		p, ok := r.cfg.profiles[name]
		if !ok {
			return nil, false
		}
		// A profile this mode may not use is no fix for a session of the
		// loop: the commit refuses it for the client (permitsMode), so the
		// answer is the one for a profile the config does not define.
		if err := p.permitsMode(mode); err != nil {
			return nil, false
		}
		var req api.SessionRequest
		p.applyTo(&req)
		return req.Auth, true
	}
}

// stopAll tears down every running loop and forgets every pinned handle.
// Called from runBFDPlugin's deferred cleanup so a clean shutdown returns
// the UDP sockets to the kernel.
func (r *runtimeState) stopAll() {
	for key, loop := range r.loops {
		if err := loop.Stop(); err != nil {
			logger().Warn("bfd loop stop failed", keyNetworkInstance, key.vrf, "mode", key.mode.String(), "err", err)
		}
	}
	r.loops = map[loopKey]*engine.Loop{}
	r.loopDevices = map[loopKey]string{}
	r.loopIndexes = map[loopKey]int{}
	r.pinned = map[api.Key]api.SessionHandle{}
	r.settleWaitingLoops()
	r.followDevices()
}

// applyConfig installs cfg and makes the runtime match it. A disabled plugin
// stops every session it holds; an enabled one starts and stops the pinned
// sessions cfg names.
//
// Startup and reload read bfd > enabled here, so the master switch cannot
// mean one thing on the first apply and another on the second. The one other
// reader is commitConfig, which applies a disable the same way but defers its
// stopAll to the commit of the transaction. The caller MUST hold
// runtimeStateGuard.
func (r *runtimeState) applyConfig(cfg *pluginConfig) error {
	if !cfg.enabled {
		r.stopAll()
		r.cfg = cfg
		return nil
	}
	return r.applyPinned(cfg)
}

// applyPinned reconciles the live pinned-session set against cfg. Sessions
// missing from cfg are released; new entries are created. Every client of a
// live session takes the request its profile resolves to now
// (reprofileClients), and an existing pinned key takes its whole new request
// (engine.Loop.UpdateSession), so a profile edit reaches the live sessions of
// protocol clients and pinned sessions alike, in place. Pinned keys have their shutdown bit
// re-applied so an operator flipping `shutdown true/false` on a reload takes
// effect immediately.
//
// cfg is published before the sessions change, because loopFor and the
// loop's profile lookup (profileAuthFor) read it while this apply opens and
// joins sessions. A refused apply is undone by its caller (commitConfig),
// which applies the config that ran before, so cfg is not left published by
// a commit the transaction refused. No client a commit removes may fail this
// apply: a client naming a profile cfg deleted keeps its request
// (reprofileClients).
func (r *runtimeState) applyPinned(cfg *pluginConfig) error {

	// A pinned session is a client like any other, so its key goes through
	// the same canonicalization the protocol clients get (api.SessionRequest.Canonical).
	// A configured session and a strict-mode BGP peer to one neighbor then
	// share one session instead of racing for the link.
	links := connectedLinks()
	wanted := make(map[api.Key]sessionConfig, len(cfg.sessions))
	requests := make(map[api.Key]api.SessionRequest, len(cfg.sessions))
	for _, s := range cfg.sessions {
		req, err := canonicalRequest(s.toSessionRequest(cfg.profiles), links)
		if err != nil {
			return err
		}
		wanted[req.Key()] = s
		requests[req.Key()] = req
	}
	// Resolve the entire candidate before publishing any of it: a refused
	// selector must retain the active profiles, loop settings and handles.
	// loopFor still needs the accepted candidate before opening new sockets.
	r.cfg = cfg

	// Release sessions absent from the new config.
	for key, handle := range r.pinned {
		if _, keep := wanted[key]; keep {
			continue
		}
		loop := r.loops[loopKey{vrf: key.VRF, mode: key.Mode}]
		if loop != nil {
			if err := loop.ReleaseSession(handle); err != nil {
				logger().Warn("bfd release session failed", "key", key, "err", err)
			}
		}
		delete(r.pinned, key)
		logger().Info("bfd pinned session removed", "peer", key.Peer.String(), "mode", key.Mode.String())
	}

	// A profile edit reaches every client holding a session under it, the
	// protocol clients' and the pinned ones' alike. It runs before the pinned
	// refresh below, so a pinned session sharing a session with a protocol
	// client under an edited profile finds the session already agreeing.
	reprofileErr := r.reprofileClients(cfg)

	// Compute a per-loop device name from all wanted sessions sharing
	// the (vrf, mode) pair. If every single-hop pinned session in the
	// same VRF names the same interface, the loop binds to it;
	// otherwise Device stays empty and the engine-side TTL gate is the
	// only protection.
	deviceForLoop := resolveLoopDevices(wanted)

	// Create or refresh sessions present in the new config.
	for key, s := range wanted {
		lk := loopKey{vrf: key.VRF, mode: key.Mode}
		req := requests[key]
		req.PersistDir = cfg.persistDir
		loop, err := r.loopFor(lk, deviceForLoop[lk])
		if err != nil {
			return err
		}
		handle, ok := r.pinned[key]
		if ok {
			// A key already held takes the request its profile resolves to
			// now, so a profile edit reaches the live session in place.
			updateErr := loop.UpdateSession(handle, req)
			switch {
			case errors.Is(updateErr, engine.ErrSessionMoves):
				// The `local` leaf now pins the address the key held as a
				// derived one, or stops pinning it, and the session other
				// clients share is not this entry's any more.
				if err := loop.ReleaseSession(handle); err != nil {
					return fmt.Errorf("bfd: release session %s: %w", key.Peer, err)
				}
				delete(r.pinned, key)
				ok = false
			case updateErr != nil:
				return fmt.Errorf("bfd: update session %s: %w", key.Peer, updateErr)
			}
		}
		if !ok {
			h, ensureErr := loop.EnsureSession(req)
			if ensureErr != nil {
				return fmt.Errorf("bfd: ensure session %s: %w", key.Peer, ensureErr)
			}
			handle = h
			r.pinned[key] = handle
			logger().Info("bfd pinned session created", "peer", key.Peer.String(), "mode", key.Mode.String(), keyNetworkInstance, key.VRF)
		}
		if s.shutdown {
			if err := handle.Shutdown(); err != nil {
				return fmt.Errorf("bfd: shutdown session %s: %w", key.Peer, err)
			}
		} else {
			if err := handle.Enable(); err != nil {
				return fmt.Errorf("bfd: enable session %s: %w", key.Peer, err)
			}
		}
	}

	r.cfg = cfg
	r.settleWaitingLoops()
	r.followDevices()
	return reprofileErr
}

// reprofileClients re-resolves, against cfg's profiles, the request of every
// client holding a session on any loop (engine.Loop.Reprofile). A protocol
// client (BGP, a static route, OSPF) asks under a profile name and carries no
// timers of its own (resolveProfile), and is never asked again while it holds
// its session, so this is the only way a profile edit reaches it. Every loop
// is tried; the answer joins each loop's error. The caller MUST hold
// runtimeStateGuard.
//
// A client naming a profile cfg no longer defines keeps the request it holds.
// Every client is refused at commit when it names a profile the candidate
// does not define (api.CheckProfile, which BGP and static routes run), so a
// live client naming a deleted profile is leaving in the same commit: its
// BGP peer or static route was removed or changed with it, and releases the
// session when its own apply runs, which may be after this one.
func (r *runtimeState) reprofileClients(cfg *pluginConfig) error {
	resolve := func(req api.SessionRequest) (api.SessionRequest, error) {
		if _, defined := cfg.profiles[req.Profile]; !defined {
			logger().Info("bfd profile deleted while a client still holds a session under it; "+
				"the client keeps its session until it releases it in this commit",
				"profile", req.Profile, "peer", req.Peer.String(), "mode", req.Mode.String())
			return req, nil
		}
		return resolveProfile(req, cfg.profiles)
	}
	var errs []error
	for key, loop := range r.loops {
		// RFC 5882 Section 4.1
		if err := loop.Reprofile(resolve); err != nil {
			errs = append(errs, fmt.Errorf("bfd: the %s loop of network instance %s: profile edit: %w", key.mode, key.vrf, err))
		}
	}
	return errors.Join(errs...)
}

// resolveLoopDevices computes the SO_BINDTODEVICE name for each loop key
// based on the pinned sessions mapped to that key.
//
//   - Non-default VRF: the device is the VRF name (Linux binds the socket
//     to the VRF master device). On Linux SO_BINDTODEVICE can only name
//     one device, so any session `interface` leaf under a non-default
//     VRF is dropped and the override is logged once per affected loop.
//   - Default VRF single-hop with one or more pinned sessions all naming
//     the same interface: the device is that interface name.
//   - Default VRF single-hop with a mix of interfaces (or no interface
//     specified): empty device; the engine TTL gate still enforces GTSM,
//     and transport.UDP.Send pins each packet of a session that names an
//     interface to that interface with an ifindex control message (RFC 5881
//     Section 6). The full set of conflicting interfaces is logged once per
//     loop.
//   - Default VRF multi-hop: empty device (multi-hop does not bind to a
//     specific interface).
//
// The function iterates a Go map and therefore observes sessions in
// nondeterministic order. To keep log output deterministic and readable,
// all state-building runs first, then warnings are emitted once per loop
// with a sorted list of the conflicting interfaces.
func resolveLoopDevices(wanted map[api.Key]sessionConfig) map[loopKey]string {
	type loopState struct {
		ifaces          map[string]struct{} // distinct single-hop interface names in default VRF
		sawEmptyIface   bool                // at least one session omitted its interface
		overriddenByVRF []string            // interface leaves dropped because non-default VRF wins
		vrfBind         string              // non-empty when VRF overrides
	}
	states := make(map[loopKey]*loopState)
	getState := func(lk loopKey) *loopState {
		st, ok := states[lk]
		if !ok {
			st = &loopState{ifaces: make(map[string]struct{})}
			states[lk] = st
		}
		return st
	}

	for key, s := range wanted {
		lk := loopKey{vrf: key.VRF, mode: key.Mode}
		st := getState(lk)
		if key.VRF != api.DefaultVRF {
			st.vrfBind = key.VRF
			if s.iface != "" {
				st.overriddenByVRF = append(st.overriddenByVRF, s.iface)
			}
			continue
		}
		if s.mode != api.SingleHop {
			continue
		}
		if s.iface == "" {
			st.sawEmptyIface = true
			continue
		}
		st.ifaces[key.Interface] = struct{}{}
	}

	out := make(map[loopKey]string, len(states))
	for lk, st := range states {
		if st.vrfBind != "" {
			out[lk] = st.vrfBind
			if len(st.overriddenByVRF) > 0 {
				slices.Sort(st.overriddenByVRF)
				logger().Info("bfd binds the sessions of a network instance to its VRF device; session interface leaves ignored",
					keyNetworkInstance, lk.vrf,
					"mode", lk.mode.String(),
					"device", st.vrfBind,
					"dropped-interfaces", textbuf.Join(dedupSorted(st.overriddenByVRF), ","))
			}
			continue
		}
		// Default VRF single-hop: bind only when every session agrees
		// on one interface name AND no session omitted it.
		if st.sawEmptyIface || len(st.ifaces) != 1 {
			if len(st.ifaces) > 1 || (len(st.ifaces) >= 1 && st.sawEmptyIface) {
				logger().Warn("bfd single-hop loop interface mismatch, skipping SO_BINDTODEVICE",
					keyNetworkInstance, lk.vrf,
					"interfaces", textbuf.Join(sortedKeys(st.ifaces), ","),
					"sessions-without-interface", st.sawEmptyIface)
			}
			out[lk] = ""
			continue
		}
		for only := range st.ifaces {
			out[lk] = only
		}
	}
	return out
}

// sortedKeys returns the keys of a set as a sorted slice so log output
// is deterministic across Go map iteration orders.
func sortedKeys(set map[string]struct{}) []string {
	keys := make([]string, 0, len(set))
	for k := range set {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

// dedupSorted removes consecutive duplicates from an already-sorted
// string slice. Used to collapse repeated interface names in the
// "dropped under VRF" log line.
func dedupSorted(s []string) []string {
	if len(s) <= 1 {
		return s
	}
	out := s[:1]
	for _, v := range s[1:] {
		if v != out[len(out)-1] {
			out = append(out, v)
		}
	}
	return out
}

// newTransport allocates the BFD transport for the given (vrf, mode)
// loop. When bindV6 is true the function builds a transport.Dual
// wrapping a paired IPv4 + IPv6 UDP, both bound to the canonical RFC
// port; otherwise it returns a bare UDP (IPv4 only). Stage 2b
// (spec-bfd-2b-ipv6-transport) introduces the IPv6 half.
//
// This function does not start the transport: Loop.OpenSockets does,
// and answers a failure to bind (openSockets).
func newTransport(mode api.HopMode, vrf, device string, bindV6 bool) transport.Transport {
	v4 := newUDPTransport(mode, vrf, device)
	if !bindV6 {
		return v4
	}
	v6 := newUDPTransport6(mode, vrf, device)
	return &transport.Dual{V4: v4, V6: v6}
}

// newUDPTransport allocates an IPv4 transport.UDP on the canonical
// RFC port. Kept as its own helper so Dual can call it alongside
// newUDPTransport6.
func newUDPTransport(mode api.HopMode, vrf, device string) *transport.UDP {
	port := transport.UDPPortSingleHopControl
	if mode == api.MultiHop {
		port = transport.UDPPortMultiHopControl
	}
	bind := netip.AddrPortFrom(netip.IPv4Unspecified(), port)
	return &transport.UDP{
		Bind:   bind,
		Mode:   mode,
		VRF:    vrf,
		Device: device,
	}
}

// newUDPTransport6 allocates an IPv6 transport.UDP on the same
// canonical RFC port, bound to ::0 so the kernel accepts BFD
// packets on every configured IPv6 interface. IPV6_UNICAST_HOPS is
// applied by applySocketOptionsV6 inside UDP.Start.
func newUDPTransport6(mode api.HopMode, vrf, device string) *transport.UDP {
	port := transport.UDPPortSingleHopControl
	if mode == api.MultiHop {
		port = transport.UDPPortMultiHopControl
	}
	bind := netip.AddrPortFrom(netip.IPv6Unspecified(), port)
	return &transport.UDP{
		Bind:   bind,
		Mode:   mode,
		VRF:    vrf,
		Device: device,
	}
}

// newEchoTransport allocates an IPv4 UDP transport bound to the
// RFC 5881 echo port (3785). Single-hop loops only; the plugin
// config refuses multi-hop echo per RFC 5883 Section 3 (profileConfig.permitsMode).
// The transport is always created for single-hop loops so a
// reload that enables echo on an existing session can begin
// transmitting without a socket-level change.
func newEchoTransport(vrf, device string) *transport.UDP {
	bind := netip.AddrPortFrom(netip.IPv4Unspecified(), transport.UDPPortEcho)
	return &transport.UDP{
		Bind:   bind,
		Mode:   api.SingleHop,
		VRF:    vrf,
		Device: device,
	}
}

// runtimeStateGuard serializes access to the package-level runtime when
// the SDK delivers verify/configure/apply on different goroutines. The
// SDK currently calls them sequentially but we keep the guard so a
// future change cannot silently introduce a race.
//
// Stage 3 (BGP opt-in) also acquires this mutex from pluginService so a
// BGP peer's EnsureSession cannot race a config reload that is creating
// or tearing down the same loop.
var runtimeStateGuard sync.Mutex

// pluginService is the in-process implementation of api.Service that the
// bfd plugin publishes via api.SetService. BGP (and any future client)
// calls api.GetService().EnsureSession to obtain a SessionHandle; the
// dispatch picks the (vrf, mode) loop on runtimeState, lazily creating
// it if no pinned session had already triggered loopFor.
//
// Concurrency: every call takes runtimeStateGuard so that EnsureSession
// / ReleaseSession do not race a config reload. The runtimeState itself
// is not safe for concurrent use -- the lock is the contract.
//
// A runtime client does NOT choose the loop's device. One socket serves every
// session of a (vrf, mode) pair and cannot be rebound, so a device picked for
// one request would decide where every later session in that VRF transmits
// from: loopDeviceFor answers the VRF name in a non-default VRF, where every
// session wants the VRF master, and nothing at all in the default VRF. A
// session's own `interface` leaf stays part of its key and its per-session TTL
// gate. The only SO_BINDTODEVICE binding comes from the pinned path, which
// resolves it across a whole apply (resolveLoopDevices).
type pluginService struct {
	state *runtimeState
}

// errBfdNotConfigured says no configuration has reached the runtime state yet.
// It is distinct from errBfdDisabled on purpose: an absent config and an
// operator who turned the plugin off are two different answers, and a caller
// that cannot tell them apart reports the wrong one to the operator.
var errBfdNotConfigured = errors.New("bfd: no configuration applied")

// errBfdDisabled says the operator set bfd > enabled to false. The leaf is the
// master switch for the plugin, so it stops a runtime client's session as well
// as a pinned one.
var errBfdDisabled = errors.New("bfd: disabled by configuration (bfd > enabled false)")

// errBfdIPv6NotBound is returned by EnsureSession for an IPv6 peer while
// bfd > bind-v6 is false. The loop then owns only the IPv4 socket
// (newTransport), so every Control packet to the peer would fail to send and
// the session would sit Down with no reason the client can read.
var errBfdIPv6NotBound = errors.New("bfd: IPv6 peer refused because no IPv6 socket is bound " +
	"(bfd > bind-v6 is false); set `bfd { bind-v6 true; }` and commit")

// EnsureSession dispatches the request to the correct engine.Loop,
// creating the loop on demand. The returned SessionHandle is owned by
// the caller; callers MUST call ReleaseSession when finished.
//
// A disabled plugin answers with an error rather than a session. The Service
// stays published while bfd > enabled is false, because a client that asks for
// a session needs to be told why it does not get one: the BGP reactor logs the
// refusal, and a strict-mode peer stays down instead of coming up over a
// liveness check that nobody is running (peer_bfd.go).
//
// A request in a named network instance whose VRF device does not exist gets a
// session in state Down. It comes up after the device exists, on the same handle.
func (s *pluginService) EnsureSession(req api.SessionRequest) (api.SessionHandle, error) {
	runtimeStateGuard.Lock()
	defer runtimeStateGuard.Unlock()
	if s.state.cfg == nil {
		return nil, errBfdNotConfigured
	}
	if !s.state.cfg.enabled {
		return nil, errBfdDisabled
	}
	// RFC 5882 Section 4.4: "If multiple control protocols wish to establish
	// BFD sessions with the same remote system for the same data protocol,
	// all MUST share a single BFD session." Every client reaches the engine
	// through this method, so Canonical here is what makes the OSPF request
	// and the BGP request for one neighbor land on one key, and so on one
	// session (api/session_identity.go). Where Canonical cannot complete a
	// request, the engine joins it to the one session it shares
	// (engine.Loop.EnsureSession).
	// A protocol client names a profile and carries no timers (BGP's
	// `connection bfd { profile ... }`, a static route's next-hop), so the
	// profile is resolved here, the one place every client passes through.
	req, err := resolveProfile(req, s.state.cfg.profiles)
	if err != nil {
		return nil, err
	}
	normalized, err := canonicalRequest(req, connectedLinks())
	if err != nil {
		return nil, err
	}
	// Without bind-v6 the loop holds the IPv4 socket alone (newTransport), so an
	// IPv6 peer is refused here rather than given a session that cannot send.
	// An IPv4-mapped address travels on the IPv4 socket and needs no IPv6 one.
	if normalized.Peer.Is6() && !normalized.Peer.Is4In6() && !s.state.cfg.bindV6 {
		return nil, errBfdIPv6NotBound
	}
	lk := loopKey{vrf: normalized.VRF, mode: normalized.Mode}
	loop, err := s.state.loopFor(lk, loopDeviceFor(normalized))
	if err != nil {
		return nil, err
	}
	handle, err := loop.EnsureSession(normalized)
	s.state.settleWaitingLoops()
	return handle, err
}

// loopDeviceFor answers the SO_BINDTODEVICE name for the loop this request
// lands on. In the default VRF the answer is always none.
//
// A loop owns ONE socket and serves every session of its (vrf, mode) pair, and
// loopFor returns an existing loop with the device the FIRST caller gave it. A
// device chosen per request therefore decides where every later session in that
// VRF transmits from: a peer on eth1 joining a loop some earlier peer bound to
// eth0 sends out of eth0, its BFD session never comes up, and a strict-mode BGP
// peer then sits in OpenSent for as long as the daemon runs.
//
// So a runtime client does not get to bind the socket at all, and no request's
// `interface` leaf reaches this decision -- neither one the operator wrote nor
// one Canonical derived. The leaf keeps its real jobs: it is part of the
// session key (api.SessionRequest.Canonical) and the engine applies the
// RFC 5881 Section 5 TTL gate per session either way.
//
// The pinned path is where a device binding still comes from, computed over the
// whole pinned set of ONE apply (resolveLoopDevices). That is the only vantage
// point from which one socket's device can be chosen for the sessions created
// with it -- and it does not extend to a later apply, because loops outlive
// applyPinned: loopFor reports a rebind it cannot perform rather than pretending
// it did. A non-default VRF
// is the one case decided per request, because Linux binds the socket to the
// VRF master device and every session in that VRF wants exactly that.
func loopDeviceFor(normalized api.SessionRequest) string {
	if normalized.VRF != api.DefaultVRF {
		return normalized.VRF
	}
	return ""
}

// ReleaseSession hands the handle back to the owning loop. If the loop
// has already been torn down (config reload cleared it) the call is a
// no-op: the handle was already invalidated by Loop.Stop closing every
// subscriber channel.
func (s *pluginService) ReleaseSession(h api.SessionHandle) error {
	if h == nil {
		return nil
	}
	runtimeStateGuard.Lock()
	defer runtimeStateGuard.Unlock()
	key := h.Key()
	vrf := key.VRF
	if vrf == "" {
		vrf = api.DefaultVRF
	}
	loop, ok := s.state.loops[loopKey{vrf: vrf, mode: key.Mode}]
	if !ok {
		return nil
	}
	err := loop.ReleaseSession(h)
	s.state.settleWaitingLoops()
	return err
}

// Snapshot walks every live engine.Loop and returns the concatenation
// of their Loop.Snapshot() results. A stable sort is applied inside
// each Loop, but the combined slice is re-sorted by (mode, network
// instance, peer, interface, local address), so two calls give one order
// even when sessions span several loops.
//
// Safe for concurrent use. Takes runtimeStateGuard so a concurrent
// config reload cannot tear down a loop mid-iteration.
func (s *pluginService) Snapshot() []api.SessionState {
	runtimeStateGuard.Lock()
	loops := make([]*engine.Loop, 0, len(s.state.loops))
	for _, loop := range s.state.loops {
		loops = append(loops, loop)
	}
	runtimeStateGuard.Unlock()

	snapshots := make([][]api.SessionState, len(loops))
	total := 0
	for i, loop := range loops {
		snapshots[i] = loop.Snapshot()
		total += len(snapshots[i])
	}
	out := make([]api.SessionState, 0, total)
	for _, s := range snapshots {
		out = append(out, s...)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Mode != out[j].Mode {
			return out[i].Mode < out[j].Mode
		}
		if out[i].VRF != out[j].VRF {
			return out[i].VRF < out[j].VRF
		}
		if out[i].Peer != out[j].Peer {
			return out[i].Peer < out[j].Peer
		}
		// One peer can have a session on each of two links, or from each of two
		// local addresses.
		if out[i].Interface != out[j].Interface {
			return out[i].Interface < out[j].Interface
		}
		return out[i].Local < out[j].Local
	})
	return out
}

// SessionDetail answers every session whose peer address is peer, in the order
// of Snapshot, and none when no session has it. One address can be the peer of a
// session in each of several network instances, and on each of several links.
func (s *pluginService) SessionDetail(peer string) []api.SessionState {
	return slices.DeleteFunc(s.Snapshot(), func(session api.SessionState) bool {
		return !strings.EqualFold(session.Peer, peer)
	})
}

// Profiles returns every configured profile as an api.ProfileState
// sorted by Name. An empty slice is returned when no profiles are
// defined. Safe for concurrent use.
func (s *pluginService) Profiles() []api.ProfileState {
	runtimeStateGuard.Lock()
	var cfg *pluginConfig
	if s.state != nil {
		cfg = s.state.cfg
	}
	runtimeStateGuard.Unlock()
	if cfg == nil {
		return nil
	}
	out := make([]api.ProfileState, 0, len(cfg.profiles))
	for _, p := range cfg.profiles {
		out = append(out, api.ProfileState{
			Name:            p.name,
			DetectMult:      p.detectMult,
			DesiredMinTxUs:  p.desiredMinTxUs,
			RequiredMinRxUs: p.requiredMinRxUs,
			Passive:         p.passive,
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

func (s *pluginService) EnableRawCapture() {
	runtimeStateGuard.Lock()
	defer runtimeStateGuard.Unlock()
	s.state.captureEnabled = true
	for _, loop := range s.state.loops {
		loop.EnableRawCapture()
	}
}

func (s *pluginService) DisableRawCapture() {
	runtimeStateGuard.Lock()
	defer runtimeStateGuard.Unlock()
	s.state.captureEnabled = false
	for _, loop := range s.state.loops {
		loop.DisableRawCapture()
	}
}

func (s *pluginService) BFDRawCaptureSnapshot(limit int) []zePlugin.BGPRawCaptureEntry {
	runtimeStateGuard.Lock()
	defer runtimeStateGuard.Unlock()
	var all []zePlugin.BGPRawCaptureEntry
	for _, loop := range s.state.loops {
		entries := loop.RawCaptureSnapshot(0)
		for _, e := range entries {
			all = append(all, zePlugin.BGPRawCaptureEntry{
				Timestamp: e.Timestamp,
				Direction: e.Direction,
				Data:      e.Data,
			})
		}
	}
	sort.Slice(all, func(i, j int) bool {
		return all[i].Timestamp > all[j].Timestamp
	})
	if limit > 0 && len(all) > limit {
		all = all[:limit]
	}
	return all
}

func verifyBFDConfig(sections []sdk.ConfigSection) error {
	_, err := parseSections(sections)
	return err
}

// runBFDPlugin is the engine entry point. It uses the SDK 5-stage protocol
// to receive configuration, drives engine.Loop instances per (VRF, mode)
// for any pinned sessions, and blocks until shutdown.
func runBFDPlugin(conn net.Conn) int {
	log := logger()
	log.Debug("bfd plugin starting")

	p := sdk.NewWithConn("bfd", conn)
	defer func() { _ = p.Close() }()

	// The engine's problems reach the daemon's report bus through p, in the
	// daemon and forked alike, behind the plugin report queue, so the express
	// loop never waits for the daemon (issuequeue). Started once on first
	// Stage 2 configure (after Stage 1 succeeds) and stopped after every loop
	// in the deferred cleanup so clears queued by stopAll are still sent.
	var (
		configured   atomic.Bool
		svcPublished atomic.Bool
		issuesPtr    atomic.Pointer[issuequeue.Queue]
	)

	state := newRuntimeState()
	// stopReopener and stopVPPWatcher end the workers OnStarted started.
	// Both workers take runtimeStateGuard, so they stop before stopAll does
	// and outside the lock.
	var (
		stopReopener   atomic.Pointer[func()]
		stopVPPWatcher atomic.Pointer[func()]
	)
	defer func() {
		if stop := stopVPPWatcher.Load(); stop != nil {
			(*stop)()
		}
		if stop := stopReopener.Load(); stop != nil {
			(*stop)()
		}
		if svcPublished.Load() {
			// Clear the in-process Service publication FIRST so new
			// clients see nil and skip BFD wiring instead of receiving a
			// handle whose underlying loop is about to tear down.
			api.SetService(nil)
			api.SetRawCaptureProvider(nil)
		}
		if configured.Load() {
			runtimeStateGuard.Lock()
			state.stopAll()
			runtimeStateGuard.Unlock()
		}
		if q := issuesPtr.Load(); q != nil {
			q.Stop()
		}
	}()

	// pendingCfg holds the validated config between OnConfigVerify and
	// OnConfigApply. The SDK guarantees Configure runs before Verify on
	// startup; on reload, Verify runs and Apply consumes the result.
	// A transaction another participant's verify aborts leaves pendingCfg
	// set: the SDK gives a plugin no abort hook (the engine's verify-abort
	// event reaches no plugin), so nothing here can clear it. It is never
	// applied, because the orchestrator sends apply only to the participants
	// it sent verify to in the same transaction (TxCoordinator.runVerify,
	// then runApply or the section-apply nodes of operationNodes, each
	// selecting by filterDiffs over the same diffs), so the next apply this
	// plugin sees follows its own verify, which overwrote the stale value.
	var pendingCfg *pluginConfig

	p.OnConfigVerify(func(sections []sdk.ConfigSection) error {
		cfg, err := parseSections(sections)
		if err != nil {
			return err
		}
		pendingCfg = cfg
		log.Debug("bfd config verified",
			"profiles", len(cfg.profiles),
			"sessions", len(cfg.sessions),
			"enabled", cfg.enabled)
		return nil
	})

	p.OnConfigure(func(sections []sdk.ConfigSection) error {
		cfg, err := parseSections(sections)
		if err != nil {
			return fmt.Errorf("bfd: configure: %w", err)
		}
		runtimeStateGuard.Lock()
		defer runtimeStateGuard.Unlock()
		if issuesPtr.Load() == nil {
			q := issuequeue.Start(p)
			issuesPtr.Store(q)
			state.issues = q
		}
		configured.Store(true)
		if applyErr := state.applyConfig(cfg); applyErr != nil {
			return applyErr
		}
		if !cfg.enabled {
			log.Info("bfd plugin disabled by config")
			return nil
		}
		log.Info("bfd plugin configured",
			"profiles", len(cfg.profiles),
			"pinned-sessions", len(cfg.sessions))
		return nil
	})

	p.OnConfigApply(func(_ []sdk.ConfigDiffSection) error {
		cfg := pendingCfg
		pendingCfg = nil
		runtimeStateGuard.Lock()
		defer runtimeStateGuard.Unlock()
		if cfg == nil {
			state.dropUndo()
			return nil
		}
		if err := state.commitConfig(cfg); err != nil {
			return fmt.Errorf("bfd: apply: %w", err)
		}
		if !cfg.enabled {
			log.Info("bfd plugin disabled via reload")
			return nil
		}
		log.Info("bfd plugin reloaded",
			"profiles", len(cfg.profiles),
			"pinned-sessions", len(cfg.sessions))
		return nil
	})

	// Every participant applied: a disable this plugin accepted stops its
	// loops now (runtimeState.committedConfig).
	p.OnConfigCommitted(func(txID string) error {
		runtimeStateGuard.Lock()
		defer runtimeStateGuard.Unlock()
		state.clearRetired(txID)
		state.committedConfig()
		return nil
	})

	p.OnConfigOperationApply(func(input sdk.ConfigOperationApplyInput) (*sdk.ConfigOperationApplyOutput, error) {
		if input.Operation.Type != rpc.OperationSectionRetire {
			return nil, fmt.Errorf("bfd: unexpected config operation %q", input.Operation.Type)
		}
		names, err := retiredBFDInstanceNames(input.Operation.Params.Config)
		if err != nil {
			return nil, fmt.Errorf("bfd: decode section-retire payload: %w", err)
		}
		if len(names) > 0 {
			runtimeStateGuard.Lock()
			state.retireInstancesForTx(input.TransactionID, names)
			runtimeStateGuard.Unlock()
		}
		return &sdk.ConfigOperationApplyOutput{Status: rpc.StatusOK}, nil
	})

	p.OnConfigOperationRollback(func(input sdk.ConfigOperationRollbackInput) error {
		if !slices.ContainsFunc(input.Operations, func(op rpc.ConfigOperation) bool {
			return op.Type == rpc.OperationSectionRetire
		}) {
			return nil
		}
		runtimeStateGuard.Lock()
		defer runtimeStateGuard.Unlock()
		return state.rollbackRetired(input.TransactionID)
	})

	// Another participant's apply failed after this one was accepted: the
	// running config is the one before the transaction again.
	p.OnConfigRollback(func(_ string) error {
		runtimeStateGuard.Lock()
		defer runtimeStateGuard.Unlock()
		if err := state.rollbackConfig(); err != nil {
			return fmt.Errorf("bfd: rollback: %w", err)
		}
		log.Info("bfd config rolled back")
		return nil
	})

	p.OnStarted(func(_ context.Context) error {
		// Publish the in-process Service so BGP (and any future
		// client) can reach the engine via api.GetService() without
		// importing internal/component/bfd/engine. Published last,
		// after all configured loops have started, so an early BGP
		// EnsureSession does not race the loop creation.
		svc := &pluginService{state: state}
		api.SetService(svc)
		api.SetRawCaptureProvider(svc)
		svcPublished.Store(true)

		bus := daemonBus()
		stop := state.startReopener(bus, clock.RealClock{})
		stopReopener.Store(&stop)
		stopWatcher := state.startVPPWatcher(bus)
		stopVPPWatcher.Store(&stopWatcher)

		// Re-bind the Prometheus registry at OnStarted time in case
		// the registry was not yet installed when ConfigureMetrics
		// ran (the telemetry server is set up by the BGP loader,
		// which may finish after the BFD plugin's Configure phase).
		// Calling bindMetricsRegistry a second time with the live
		// registry replaces any earlier nil binding.
		if reg := registry.GetMetricsRegistry(); reg != nil {
			bindMetricsRegistry(reg)
			runtimeStateGuard.Lock()
			for _, loop := range state.loops {
				attachMetricsHook(loop)
			}
			runtimeStateGuard.Unlock()
		}
		log.Info("bfd plugin running")
		return nil
	})

	ctx, cancel := sdk.SignalContext()
	defer cancel()
	if err := p.Run(ctx, &sdk.Registration{
		WantsConfig:  []string{configRoot},
		VerifyBudget: 1,
		ApplyBudget:  2,
		ConfigOperations: []rpc.ConfigOperationDecl{{
			Root:       configRoot,
			Decompose:  false,
			Operations: []rpc.ConfigOperationType{rpc.OperationSectionRetire},
		}},
	}); err != nil {
		log.Error("bfd plugin failed", "error", err)
		return 1
	}
	return 0
}

// retireInstancesForTx flushes AdminDown packets, withdraws vrffollow, stops
// instance loops, and drops pinned session handles for every named network
// instance in names ahead of Zone 2 VRF teardown. The caller MUST hold
// runtimeStateGuard.
func (r *runtimeState) retireInstancesForTx(txID string, names []string) {
	retired := make(map[string]bool, len(names))
	for _, name := range names {
		if name == "" {
			continue
		}
		if name == ni.DefaultName {
			continue
		}
		if name == api.DefaultVRF {
			continue
		}
		for _, mode := range []api.HopMode{api.SingleHop, api.MultiHop} {
			lk := loopKey{vrf: name, mode: mode}
			loop, ok := r.loops[lk]
			if !ok {
				continue
			}
			loop.FlushAdminDown(packet.DiagAdminDown)
			r.retireInstanceLoop(loop, lk)
			retired[name] = true
		}
		for key := range r.pinned {
			if key.VRF == name {
				delete(r.pinned, key)
				retired[name] = true
			}
		}
	}
	r.retiredTxID = txID
	r.retired = retired
	r.settleWaitingLoops()
	if !r.hasBoundClient() {
		r.clearFailedLook()
	}
}

// rollbackRetired restores pinned sessions for instances retired during txID
// after Zone 2 recreates their VRF devices when OnConfigApply did not run (or
// already self-undid). When OnConfigApply succeeded (r.undo != nil),
// OnConfigRollback restores r.undo.previous directly. The caller MUST hold
// runtimeStateGuard.
func (r *runtimeState) rollbackRetired(txID string) error {
	if len(r.retired) == 0 {
		return nil
	}
	if txID != "" && r.retiredTxID != "" && r.retiredTxID != txID {
		return nil
	}
	r.retired = nil
	r.retiredTxID = ""
	if r.undo == nil && r.cfg != nil && r.cfg.enabled {
		return r.applyPinned(r.cfg)
	}
	return nil
}

// clearRetired drops any retained pre-teardown retire record once txID commits.
// The caller MUST hold runtimeStateGuard.
func (r *runtimeState) clearRetired(txID string) {
	if txID == "" || r.retiredTxID == txID {
		r.retired = nil
		r.retiredTxID = ""
	}
}

func retiredBFDInstanceNames(raw json.RawMessage) ([]string, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	var sections []rpc.ConfigDiffSection
	if err := json.Unmarshal(raw, &sections); err != nil {
		return nil, err
	}
	seen := make(map[string]struct{}, len(sections))
	names := make([]string, 0, len(sections))
	for _, s := range sections {
		if s.NetworkInstance == "" {
			continue
		}
		if s.NetworkInstance == ni.DefaultName {
			continue
		}
		if s.NetworkInstance == api.DefaultVRF {
			continue
		}
		if _, dup := seen[s.NetworkInstance]; dup {
			continue
		}
		seen[s.NetworkInstance] = struct{}{}
		names = append(names, s.NetworkInstance)
	}
	return names, nil
}

// vppBackendName is the registered name of the VPP interface backend.
const vppBackendName = "vpp"

// defaultIsVPPBacked reports whether key belongs to a VPP-backed session.
// Returns false when VPP is not the active iface backend, or when key names
// an interface whose resolved binding is a Linux kernel device rather than
// VPP. Otherwise returns true so sessions whose VPP interface has not yet
// reappeared during reconnect still reset.
func defaultIsVPPBacked(key api.Key) bool {
	if ifcomp.ActiveBackendName() != vppBackendName {
		return false
	}
	if key.Interface != "" {
		if binding, err := ifcomp.Resolve(key.Interface); err == nil {
			if _, kErr := binding.KernelIndex(); kErr == nil {
				return false
			}
		}
		if ifcomp.ActiveBackendName() != vppBackendName {
			return false
		}
	}
	return true
}

// handleVPPReconnected transitions every VPP-backed session still in Up or
// Init to Down with diagnostic 4 (Forwarding Plane Reset) on a form-2 VPP
// restart (vpp/reconnected). Form-1 adoption (vpp/adopted) preserves
// forwarding and never invokes this handler.
func (r *runtimeState) handleVPPReconnected() {
	runtimeStateGuard.Lock()
	defer runtimeStateGuard.Unlock()
	match := r.isVPPBacked
	if match == nil {
		match = defaultIsVPPBacked
	}
	total := 0
	for _, loop := range r.loops {
		total += loop.ForwardingPlaneReset(match)
	}
	if total > 0 {
		logger().Info("bfd forwarding plane reset after vpp reconnect", "sessions", total)
	}
	r.askLook()
}

// runVPPWatcher drains coalesced vpp/reconnected notifications until done closes.
func (r *runtimeState) runVPPWatcher(trigger, done <-chan struct{}, wg *sync.WaitGroup) {
	defer wg.Done()
	for {
		select {
		case <-done:
			return
		case <-trigger:
			r.handleVPPReconnected()
		}
	}
}

// startVPPWatcher starts one long-lived worker subscribed to vpp/reconnected
// (form-2 VPP restarts only, never vpp/adopted). The EventBus callback enqueues
// non-blockingly into a depth-1 buffered channel so the bus never blocks on
// runtimeStateGuard. The returned stop func unsubscribes, stops the worker, and
// waits for it to exit; callers MUST call it without runtimeStateGuard held.
func (r *runtimeState) startVPPWatcher(bus ze.EventBus) (stop func()) {
	if bus == nil {
		return func() {}
	}
	trigger := make(chan struct{}, 1)
	done := make(chan struct{})
	unsub := bus.Subscribe(vppevents.Namespace, vppevents.EventReconnected, func(_ any) {
		select {
		case trigger <- struct{}{}:
		case <-done:
		default:
		}
	})
	var wg sync.WaitGroup
	wg.Add(1)
	go r.runVPPWatcher(trigger, done, &wg)
	var once sync.Once
	return func() {
		once.Do(func() {
			unsub()
			close(done)
			wg.Wait()
		})
	}
}
