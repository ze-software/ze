// Design: docs/architecture/core-design.md — reactor API adapter for plugin integration
// Overview: reactor.go — Reactor struct, lifecycle, and connection management
// Related: reactor_wire.go — zero-allocation wire UPDATE builders
// Detail: reactor_api_batch.go — NLRI batch operations and wire attribute building
// Detail: reactor_api_forward.go — UPDATE forwarding, grouped sending, cache ops
package reactor

import (
	"bytes"
	"context"
	"fmt"
	"maps"
	"net/netip"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/component/bgp/filterapi"
	"github.com/ze-software/ze/internal/component/bgp/fsm"
	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/component/bgp/rib"
	bgpserver "github.com/ze-software/ze/internal/component/bgp/server"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/busgraph"
	"github.com/ze-software/ze/internal/core/bgp/asn"
	"github.com/ze-software/ze/internal/core/bgp/capability"
	bgpevents "github.com/ze-software/ze/internal/core/bgp/events"
	"github.com/ze-software/ze/internal/core/configorder"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/selector"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// addPathSendDirection is the ADD-PATH direction value for families where we send path-IDs.
// RFC 7911 Section 4: "send" means we include a Path Identifier when advertising.
const addPathSendDirection = "send"

// addPathReceiveDirection is the ADD-PATH receive direction keyword.
const addPathReceiveDirection = "receive"

// apiStateObserver emits peer state change messages via the EventDispatcher.
type apiStateObserver struct {
	dispatcher *bgpserver.EventDispatcher
	reactor    *Reactor
}

func (o *apiStateObserver) OnPeerEstablished(peer *Peer) {
	if o.dispatcher == nil {
		return
	}
	peerInfo := establishedPeerInfo(peer)
	o.dispatcher.OnPeerStateChange(&peerInfo, rpc.SessionStateUp, "")
}

// establishedPeerInfo reports the connected endpoint, including when the
// configured local IP is "auto". Settings describe the request, not necessarily
// the address selected by the kernel for this live session.
func establishedPeerInfo(peer *Peer) plugin.PeerInfo {
	session := peer.currentSession()
	info := boundPeerInfo(peer, session)
	if session == nil {
		return info
	}
	info.PeerUpReceipt = &session.pluginReadiness
	if session.initialSyncEOROwed.Load() {
		info.InitialReplay = session.initialReplay.Load()
		return info
	}
	if peer.initialUpdateOwed.Load() {
		info.InitialReplay = session.initialReplay.Load()
	}
	return info
}

func connectedLocalEndpoint(peer *Peer, local netip.Addr, localString string) (netip.Addr, string) {
	peer.mu.RLock()
	session := peer.session
	peer.mu.RUnlock()
	if session != nil {
		if conn := session.Conn(); conn != nil {
			if endpoint, ok := unwrapTCPAddr(conn.LocalAddr()); ok {
				actual := endpoint.AddrPort().Addr().Unmap()
				if actual.IsValid() && actual != local {
					return actual, actual.String()
				}
			}
		}
	}
	return local, localString
}

func (o *apiStateObserver) OnPeerClosed(peer *Peer, closed sessionClose) {
	if o.dispatcher == nil {
		return
	}
	s := peer.Settings()
	// A dynamic peer's session that ends before Established never published
	// its AS, and the settings can hold the one of the session before it.
	peerAS := peer.peerASOn(peer.currentSession())
	peerInfo := plugin.PeerInfo{
		NetworkInstance: canonicalInstance(s.NetworkInstance),
		PeerOwner:       peer.sourceOwner,
		Address:         s.Address,
		LocalAddress:    s.LocalAddress,
		AddressStr:      peer.addrString,
		LocalAddressStr: peer.localAddrString,
		Name:            s.Name,
		GroupName:       s.GroupName,
		LocalAS:         s.LocalAS,
		// PeerAS via the guarded accessor: unlike OnPeerEstablished (whose callback is always
		// drained on the read goroutine that also writes PeerAS), a from-Established teardown
		// can be drained on the hold-timer goroutine, racing a dynamic peer's reconnect
		// resolveDynamicPeerSettings write (reactor_dynamic.go). Other fields are immutable
		// post-construction (PeerAS/ImportPolicy/ExportPolicy use guarded accessors).
		PeerAS:               rpc.RemoteASOf(peerAS),
		RouterID:             s.RouterID,
		Connect:              s.Connection.Connect,
		Accept:               s.Connection.Accept,
		State:                peer.State().PluginState(),
		IsIBGP:               s.isIBGPWith(peerAS),
		RSClient:             s.RSClient,
		RouteReflectorClient: s.RouteReflectorClient,
		// The FSM event travels beside the reason so a plugin that has to
		// name it (BMP Peer Down reason 2) reads what closed the session.
		CloseFSMEvent: closed.fsmEvent,
		// The NOTIFICATION's direction and codes travel too, so a plugin that
		// names the close (`notification sent (6,4)`) needs no NOTIFICATION
		// event of its own.
		CloseNotification: closed.notification,
		// The ended session, which a forwarding plugin's departure names so
		// the engine owes none of a newer session's routes.
		SessionGeneration:  closed.generation,
		NegotiatedOnly:     closed.negotiatedOnly,
		DestinationSession: closed.destinationSession,
		ConnectionID:       closed.connectionID,
	}
	if closed.receipt != nil { // A nil pointer in the interface would not read as nil.
		peerInfo.PeerDownReceipt = closed.receipt
	}
	o.dispatcher.OnPeerStateChange(&peerInfo, rpc.SessionStateDown, closed.reason)
}

// reactorAPIAdapter implements plugin.ReactorLifecycle + bgptypes.BGPReactor for the Reactor.
type reactorAPIAdapter struct {
	r *Reactor
	// rebuild marks a reconcile that re-derives the running configuration
	// rather than applying a document (RebuildRunningPeers). It keeps the
	// operator's live `subscribe` overrides, which only an apply discards
	// (R-10): a plugin respawning with a new filter declaration changed no
	// config.
	rebuild bool
}

var _ plugin.FSMHistoryProvider = (*reactorAPIAdapter)(nil)

// Peers returns peer information for the API, in ascending peer-key order.
//
// The order is sorted rather than the Go map iteration order so that the row
// operators of a shaped answer -- "first", "last", "display" -- select the same
// peer on every call (answer_shape.go, rowSet). The key is the netip.AddrPort
// rather than the address alone because two peers can share an address on
// different ports (peer_settings.go, PeerKey). The sort costs one
// []netip.AddrPort beside a []plugin.PeerInfo that is already far larger, and
// this snapshot runs on a command goroutine, never on a wire path.
func (a *reactorAPIAdapter) Peers() []plugin.PeerInfo {
	result, peerKeys := a.peerSnapshots()
	// Sample the forward workers after releasing the reactor lock. Workers
	// can publish congestion events that look peers up in the reactor.
	if pool := a.r.fwdPool; pool != nil {
		for i, key := range peerKeys {
			info := &result[i]
			info.OutgoingQueueWorkItems, info.OutgoingBufferBytes, info.OutgoingQueueMeasured = pool.outboundSnapshotForKey(key)
			info.OutgoingBufferMeasured = true
		}
	}
	return result
}

func (a *reactorAPIAdapter) peerSnapshots() ([]plugin.PeerInfo, []fwdKey) {
	return a.peerSnapshotsFiltered(false, "")
}

func (a *reactorAPIAdapter) peerSnapshotsInInstance(instance string) ([]plugin.PeerInfo, []fwdKey) {
	return a.peerSnapshotsFiltered(true, canonicalInstance(instance))
}

func (a *reactorAPIAdapter) peerSnapshotsFiltered(filterInstance bool, inst string) ([]plugin.PeerInfo, []fwdKey) {
	a.r.mu.RLock()
	defer a.r.mu.RUnlock()

	type peerEntry struct {
		key  peerKey
		peer *Peer
	}
	var entries []peerEntry
	if filterInstance {
		pm := a.r.peerMapLocked(inst)
		entries = make([]peerEntry, 0, len(pm))
		for addr, p := range pm {
			entries = append(entries, peerEntry{key: peerKey{instance: inst, addr: addr}, peer: p})
		}
	} else {
		entries = make([]peerEntry, 0, a.r.totalPeerCountLocked())
		a.r.forEachPeerLocked(func(k peerKey, p *Peer) {
			entries = append(entries, peerEntry{key: k, peer: p})
		})
	}
	slices.SortFunc(entries, func(x, y peerEntry) int {
		if cmp := strings.Compare(x.key.instance, y.key.instance); cmp != 0 {
			return cmp
		}
		return x.key.addr.Compare(y.key.addr)
	})
	keys := make([]fwdKey, 0, len(entries))
	result := make([]plugin.PeerInfo, 0, len(entries))
	for _, entry := range entries {
		p := entry.peer
		keys = append(keys, fwdKey{instance: entry.key.instance, peerAddr: entry.key.addr})
		s := p.Settings()
		// PeerAS, the label, the filter chains and the prefix dates via the guarded
		// accessors: this API snapshot runs on a command goroutine that can race a
		// dynamic peer's establishment write and a reload's hot swap. All other
		// PeerSettings fields are immutable after construction.
		peerAS := p.PeerAS()
		description := p.Description()
		prefixUpdated := p.oldestPrefixUpdated()
		// The one rule (session_as_migration.go, isIBGPWith), taken over the guarded peerAS
		// snapshot rather than off the shared settings. A session running under the RFC 7705
		// Section 4.2 migration ASN reports internal here for the same reason it takes the
		// internal branch everywhere else, so what a plugin reads about a peer agrees with
		// what the forward path did to that peer's routes.
		isIBGP := s.isIBGPWith(peerAS)
		peerType := "external"
		if isIBGP {
			peerType = "internal"
		}
		localPort, remotePort := p.tCPPorts()
		local, localString := connectedLocalEndpoint(p, s.LocalAddress, p.localAddrString)
		importPolicy, exportPolicy := p.policyStatus()
		p.mu.RLock()
		session := p.session
		incomingQueueUpdates := len(p.deliverChan)
		stats := p.Stats()
		fsmState := fsm.StateIdle
		if session != nil {
			fsmState = session.State()
		}
		state := p.State()
		adminDown := p.adminDown.Load()
		bfdSubState := p.bfdSubState()
		reason, reasonDetail, nextRetry := p.stateReasonLocked(state, fsmState, bfdSubState, &stats)
		p.mu.RUnlock()
		info := plugin.PeerInfo{
			NetworkInstance:      canonicalInstance(s.NetworkInstance),
			PeerOwner:            p.sourceOwner,
			Address:              s.Address,
			LocalAddress:         local,
			AddressStr:           p.addrString,
			LocalAddressStr:      localString,
			Name:                 s.Name,
			GroupName:            s.GroupName,
			Description:          description,
			LocalAS:              s.LocalAS,
			PeerAS:               rpc.RemoteASOf(peerAS),
			RouterID:             s.RouterID,
			RemoteRouterID:       p.RemoteRouterID(),
			ReceiveHoldTime:      s.ReceiveHoldTime,
			SendHoldTime:         s.SendHoldTime,
			KeepaliveTime:        s.KeepaliveTime,
			ConnectRetry:         s.ConnectRetry,
			Connect:              s.Connection.Connect,
			Accept:               s.Connection.Accept,
			State:                state.PluginState(),
			FSMState:             fsmState,
			StateReason:          reason,
			ReasonDetail:         reasonDetail,
			NextRetry:            nextRetry,
			AdministrativeDown:   adminDown,
			ConfiguredFamilies:   p.offeredFamilies(),
			HasEstablished:       stats.ConnectionsEstablished > 0,
			InitialReplay:        p.initialReplayToken(),
			BFDSubState:          bfdSubState,
			UpdatesReceived:      stats.UpdatesReceived,
			UpdatesSent:          stats.UpdatesSent,
			KeepalivesReceived:   stats.KeepalivesReceived,
			KeepalivesSent:       stats.KeepalivesSent,
			EORReceived:          stats.EORReceived,
			EORSent:              stats.EORSent,
			PrefixUpdated:        prefixUpdated,
			IsIBGP:               isIBGP,
			RSClient:             s.RSClient,
			RouteReflectorClient: s.RouteReflectorClient,
			ClusterID:            s.ClusterID,
			ImportPolicy:         importPolicy,
			ExportPolicy:         exportPolicy,

			OpensReceived:         stats.OpensReceived,
			OpensSent:             stats.OpensSent,
			NotificationsReceived: stats.NotificationsReceived,
			NotificationsSent:     stats.NotificationsSent,
			RefreshReceived:       stats.RefreshReceived,
			RefreshSent:           stats.RefreshSent,

			ConnectionsEstablished: stats.ConnectionsEstablished,
			ConnectionsDropped:     stats.ConnectionsDropped,
			ConnectRetryCounter:    stats.ConnectRetryCounter,
			LastNotifCode:          stats.LastNotifCode,
			LastNotifSubcode:       stats.LastNotifSubcode,
			LastNotifDirection:     stats.LastNotifDirection,
			LastNotifTime:          stats.LastNotifTime,
			LastCloseCause:         stats.LastCloseCause,
			LastCloseCauseTime:     stats.LastCloseCauseTime,
			LastReadTime:           stats.LastReadTime,
			LastWriteTime:          stats.LastWriteTime,
			LastStateChange:        p.LastStateChange(),

			PeerType:                peerType,
			LocalPort:               localPort,
			RemotePort:              remotePort,
			MD5Enabled:              s.MD5Key != "",
			BFDEnabled:              p.bfdSettings() != nil,
			GTSMOutTTL:              s.OutTTL,
			GTSMMinTTL:              s.MinTTL,
			NegotiatedHoldTime:      time.Duration(p.NegotiatedHoldTime()) * time.Second,
			NegotiatedKeepaliveTime: time.Duration(p.NegotiatedKeepaliveTime()) * time.Second,
		}
		if estAt := p.EstablishedAt(); fsmState == fsm.StateEstablished && !estAt.IsZero() {
			info.EstablishedAt = estAt
			info.Uptime = max(p.clock.Now().Sub(estAt), 0)
		} else if downSince := p.counters.lastEstablishedExit.Load(); downSince != 0 {
			info.Downtime = max(p.clock.Now().Sub(time.Unix(0, downSince)), 0)
		}
		info.WireMessagesMeasured = true
		info.WireMessagesReceived = p.counters.wireMessages.received.Load()
		info.WireMessagesSent = p.counters.wireMessages.sent.Load()
		info.IncomingQueueMeasured = true
		info.IncomingQueueUpdates = incomingQueueUpdates
		if session != nil {
			info.SessionMessagesMeasured = true
			info.SessionMessagesReceived = session.wireMessages.received.Load()
			info.SessionMessagesSent = session.wireMessages.sent.Load()
			if session == p.establishedSession.Load() {
				info.ConnectionID = connectionIDOf(session)
				info.DestinationSession = session.initialReplay.Load()
			}
		}
		if p.health != nil {
			info.FlapCount = p.health.FlapCount()
		}
		neg := p.negotiated.Load()
		if neg != nil {
			info.NegotiatedFamilies = neg.Families()
			info.NegotiationComplete = true
			info.NegotiatedASN4 = neg.ASN4
			info.NegotiatedExtMsg = neg.ExtendedMessage
			info.NegotiatedRouteRefresh = neg.RouteRefresh
			info.NegotiatedEnhancedRR = neg.EnhancedRouteRefresh
			info.NegotiatedPathsLimitSend = maps.Clone(neg.pathsLimitSend)
			info.NegotiatedPathsLimitReceive = maps.Clone(neg.pathsLimitReceive)
			for _, f := range neg.Families() {
				if p.addPathFor(f) {
					if info.NegotiatedAddPath == nil {
						info.NegotiatedAddPath = make(map[string]string)
					}
					info.NegotiatedAddPath[f.String()] = addPathSendDirection
				}
			}
			if neg.GracefulRestart != nil {
				info.GracefulRestart = true
				info.GRRestartTime = neg.GracefulRestart.RestartTime
			}
			if neg.PeerFQDN != nil {
				info.PeerHostname = neg.PeerFQDN.Hostname
				info.PeerDomainName = neg.PeerFQDN.DomainName
			}
		}
		populateSessionFactsSnapshot(&info, s, session, neg)
		result = append(result, info)
	}
	return result, keys
}

// policyStatus reports both directions' effective policy from one p.mu
// snapshot, so a dynamic peer's remote AS and the two policies
// publishDynamicResolution writes with it under the same lock always agree.
func (p *Peer) policyStatus() (importPolicy, exportPolicy *plugin.PolicyInfo) {
	p.mu.RLock()
	defer p.mu.RUnlock()
	session := policySessionOf(p.settings.PeerAS, p.settings.IsIBGP())
	return policyInfo(p.settings.ImportPolicy, session), policyInfo(p.settings.ExportPolicy, session)
}

// policyInfo reports one direction's effective policy for a classified session.
func policyInfo(policy filterapi.Policy, session policySession) *plugin.PolicyInfo {
	filters := filterapi.FilterRefStrings(policy.Filters())
	if !policy.Configured() {
		return absentPolicyInfo(policy, filters, session)
	}
	// A configured final does not depend on the session type, so an unresolved
	// dynamic peer still reports the final its operator wrote.
	return &plugin.PolicyInfo{Filters: filters, Final: policyFinalWord(policy.AcceptsAtEnd(session == policySessionExternal))}
}

// absentPolicyInfo reports a direction with no operator policy. The verdict is
// filterapi.Policy.AcceptsAtEnd, the same call the ingress and egress paths make,
// so status cannot disagree with what the session does to a route.
func absentPolicyInfo(policy filterapi.Policy, filters []string, session policySession) *plugin.PolicyInfo {
	switch session {
	case policySessionUnresolved:
		// Remote AS zero is a dynamic peer before establishment, not an EBGP
		// session: isIBGPWith(0) is false, so asking AcceptsAtEnd here would
		// report reject for a session that may resolve to IBGP.
		return &plugin.PolicyInfo{Filters: filters, Final: plugin.PolicyFinalUndetermined}
	case policySessionInternal, policySessionExternal:
	case policySessionUnspecified:
		panic("BUG: policyInfo called without a session type")
	}
	if policy.AcceptsAtEnd(session == policySessionExternal) {
		// IBGP with no policy: no final to report. An empty direction stays
		// omitted, and automatic filters are reported on their own.
		if len(filters) == 0 {
			return nil
		}
		return &plugin.PolicyInfo{Filters: filters}
	}
	return &plugin.PolicyInfo{
		Filters:     filters,
		Final:       plugin.PolicyFinalReject,
		FinalSource: plugin.PolicyFinalSourceRFC8212,
	}
}

// policyFinalWord names an exhaustion verdict in the PolicyInfo vocabulary.
func policyFinalWord(accepts bool) string {
	if accepts {
		return plugin.PolicyFinalAccept
	}
	return plugin.PolicyFinalReject
}

// policySession is the session type a policy status is reported for. The zero
// value is not a session type, so a caller that forgets to classify is caught.
type policySession uint8

const (
	policySessionUnspecified policySession = iota
	// policySessionUnresolved is a dynamic peer whose remote AS is not known yet.
	policySessionUnresolved
	policySessionInternal
	policySessionExternal
)

// policySessionOf classifies a session from one coherent snapshot of the peer's
// remote AS and its IBGP verdict (isIBGPWith). A remote AS of zero is only ever
// a dynamic peer before establishment: buildDynamicPeerSettings leaves it zero
// and resolveDynamicPeerSettings fills it.
func policySessionOf(peerAS uint32, internal bool) policySession {
	if peerAS == 0 {
		return policySessionUnresolved
	}
	if internal {
		return policySessionInternal
	}
	return policySessionExternal
}

// SoftClearPeer sends ROUTE-REFRESH for all negotiated families of matching peers.
// RFC 2918 Section 4: soft reset via route refresh.
//
// sender is who asks for the clear: an attached process, or the operator. It
// is gated on `send [ refresh ]` and not on `send [ update ]`: a
// soft clear puts ROUTE-REFRESH messages on the wire and originates no route of
// its own. A process that may ask a peer to re-advertise is not thereby allowed
// to announce to it, and the two permissions are separately writable.
//
// It writes to the sessions chosen at its start and holds no reactor lock
// meanwhile (chooseRefreshTargets).
func (a *reactorAPIAdapter) SoftClearPeer(sel *selector.Selector, sender plugin.Sender) ([]string, error) {
	return a.SoftClearPeerInInstance("", sel, sender)
}

// SoftClearPeerInInstance sends ROUTE-REFRESH for all negotiated families of
// matching peers strictly within networkInstance.
func (a *reactorAPIAdapter) SoftClearPeerInInstance(networkInstance string, sel *selector.Selector, sender plugin.Sender) ([]string, error) {
	targets, err := a.chooseRefreshTargetsInInstance(networkInstance, sel, sender)
	if err != nil {
		return nil, err
	}
	if len(targets) == 0 {
		return nil, ErrPeerNotFound
	}

	familySet := make(map[string]bool)
	var lastErr error

	for _, target := range targets {
		if target.state != PeerStateEstablished {
			continue
		}

		neg := target.negotiated
		if neg == nil {
			continue
		}

		if !neg.RouteRefresh {
			continue
		}
		if target.session == nil {
			lastErr = ErrNotConnected
			continue
		}

		for _, f := range neg.Families() {
			rr := &message.RouteRefresh{
				AFI:     f.AFI,
				SAFI:    f.SAFI,
				Subtype: message.RouteRefreshNormal,
			}
			data := message.PackTo(rr, nil)
			if err := target.session.sendRouteRefresh(data); err != nil {
				lastErr = err
			} else {
				target.peer.incrRefreshSent()
				familySet[f.String()] = true
			}
		}
	}

	// Sorted for the same reason Peers is: this slice reaches an operator as the
	// "families-refreshed" key of the `clear bgp <peer> soft` answer
	// (clear_soft.go), and a Go map range answers a different order on every
	// call, so `| json` over one unchanged clear differed run to run.
	families := slices.Sorted(maps.Keys(familySet))

	return families, lastErr
}

// GetConfigTree returns the immutable running map; public sections MUST project it to active data.
func (a *reactorAPIAdapter) GetConfigTree() map[string]any {
	if snap := a.r.configTreeSnap.Load(); snap != nil {
		return *snap
	}
	a.r.mu.RLock()
	defer a.r.mu.RUnlock()
	return a.r.configTree
}

// configRootNameBGP is the key the BGP block sits under in a full config tree.
const configRootNameBGP = "bgp"

// SetConfigTree replaces the running config tree after a successful reload.
//
// This is where a candidate BECOMES the running configuration. The reload
// coordinator calls it last: after verify, after every plugin has applied, and
// after ApplyConfigDiff (reloadConfig, ../../plugin/server/reload.go). Every
// refusal has had its chance by then.
//
// That is why the AS notation is recorded here, and nowhere else on the reload
// path. It is a process-wide display setting, so a write anywhere earlier
// survives a refusal. `ze config validate`, `ze doctor`, the web commit path
// and the coordinator's own verify phase each parse a candidate. An operator
// whose commit was refused would be left reading a notation that never took
// effect. The daemon's FIRST configuration is recorded by applyASNotation
// (../config/asn_notation.go), which no refusal follows.
//
// A peer `create bgp peer` built that the new tree does not declare is carried
// into it from the tree it replaces, because the candidate came from a file the
// peer is not in yet (createdPeers, reactor.go). One the new tree declares, by
// its name or by its address, is the configuration's from here on, so a later
// tree that drops it removes it.
func (a *reactorAPIAdapter) SetConfigTree(tree map[string]any) {
	recordASNotation(tree)

	a.r.mu.Lock()
	defer a.r.mu.Unlock()
	if len(a.r.createdPeers) == 0 {
		a.r.configTree = tree
		if tree == nil {
			a.r.configTreeSnap.Store(nil)
		} else {
			t := tree
			a.r.configTreeSnap.Store(&t)
		}
		return
	}
	_, _, declared := copyToPeerList(tree)
	_, _, running := copyToPeerList(a.r.configTree)
	var carried []string
	for addr, name := range a.r.createdPeers {
		if peerListDeclares(declared, name, addr) {
			delete(a.r.createdPeers, addr)
			continue
		}
		carried = append(carried, name)
	}
	merged := withPeerEntries(tree, running, carried)
	a.r.configTree = merged
	a.r.configTreeSnap.Store(&merged)
}

// ReloadRunning answers the running configuration a reload compares candidate
// against: the running tree without the peers `create bgp peer` built that
// candidate does not declare.
//
// Those peers are in the running tree, which is what `update bgp config`
// writes out, and not in the file the candidate was read from. Compared as
// they are, every commit and every SIGHUP reload would plan their removal.
// Left out, the diff and the decomposer see no change to them, and
// SetConfigTree carries them into the tree that replaces this one. The running
// tree itself is not changed.
func (a *reactorAPIAdapter) ReloadRunning(candidate map[string]any) map[string]any {
	a.r.mu.RLock()
	defer a.r.mu.RUnlock()

	if len(a.r.createdPeers) == 0 {
		return a.r.configTree
	}
	_, _, declared := copyToPeerList(candidate)
	root, bgp, peers := copyToPeerList(a.r.configTree)
	order := peerEntryOrder(bgp, peers)
	for addr, name := range a.r.createdPeers {
		if peerListDeclares(declared, name, addr) {
			continue
		}
		delete(peers, name)
		order = slices.DeleteFunc(order, func(key string) bool { return key == name })
	}
	writePeerList(bgp, peers, order)
	// A list the created peers alone made is not compared as an empty list
	// against a candidate that holds none: copyToPeerList created it for them.
	if len(peers) == 0 {
		delete(bgp, configListNamePeer)
	}
	return root
}

// CreatedPeers answers a copy of createdPeers (reactor.go).
func (a *reactorAPIAdapter) CreatedPeers() map[netip.Addr]string {
	a.r.mu.RLock()
	defer a.r.mu.RUnlock()

	return maps.Clone(a.r.createdPeers)
}

// RestoreCreatedPeers marks again the created peers a compensated reload took
// over, and rebuilds the ones it removed (restoreReload,
// ../../plugin/server/reload_compensation.go). before is the tree the
// compensation restores, and created the marks held when it was recorded.
//
// A peer still running at its address under the name it was recorded under is
// marked. A configured peer of another name at that address is not the peer
// the mark named: it is left alone, and a mark on it would keep a configured
// peer out of the next reload's removals. A takeover under another name is
// undone in two calls: the reconcile of the restored tree removes the
// operator's peer, and the call after SetConfigTree finds the address free.
//
// A recorded peer no longer running at a free address is rebuilt from its
// entry in before, through the builder `create bgp peer` uses
// (createdPeerSettings, reactor_peers.go), then published, recorded and marked
// in one critical section as AddDynamicPeer does. The reconcile cannot rebuild
// it: a file-configured daemon reloads the file, and a created peer is never
// in the file. A recorded peer before holds no entry for was not taken over
// by the reload (ReloadRunning leaves out every created peer the candidate does
// not declare), so `delete bgp peer` removed it, and it stays removed.
//
// The settings are built before r.mu is taken, because the builder reads the
// defaults under it; the address is checked again under the lock, so a peer
// that reached it in between is kept and the rebuilt one discarded.
func (a *reactorAPIAdapter) RestoreCreatedPeers(before map[string]any, created map[netip.Addr]string) error {
	rebuilt, err := a.createdPeersToRebuild(before, created)
	if err != nil {
		return err
	}
	if len(rebuilt) != 0 {
		joining := make([]*PeerSettings, 0, len(rebuilt))
		for _, peer := range rebuilt {
			joining = append(joining, peer.settings)
		}
		// RFC 5082 Section 3: the route and the filter rules are back before
		// addPeerLocked starts the peer. The second publication reads the set
		// this call left, because some peers can be back when one fails.
		defer a.r.publishGTSMWithJoining(joining)()
	}

	a.r.mu.Lock()
	defer a.r.mu.Unlock()

	restoredAny := false
	for _, peer := range rebuilt {
		if _, taken := a.r.findPeerByAddr(peer.settings.Address); taken {
			continue
		}
		if err := a.r.createdPeerNameCollisionLocked(peer.settings.Address, peer.settings.Name); err != nil {
			continue
		}
		norm := peer.settings.Address.Unmap()
		if a.r.createdPeers == nil {
			a.r.createdPeers = make(map[netip.Addr]string)
		}
		a.r.createdPeers[norm] = peer.settings.Name
		if err := a.r.addPeerLocked(peer.settings); err != nil {
			delete(a.r.createdPeers, norm)
			return fmt.Errorf("restore created peer %s: %w", peer.settings.Name, err)
		}
		if err := a.r.recordCreatedPeerLocked(peer.settings.Address, peer.settings.Name, peer.entry); err != nil {
			delete(a.r.createdPeers, norm)
			a.r.dropPeerLocked(peer.settings.PeerKey())
			return fmt.Errorf("restore created peer %s: %w", peer.settings.Name, err)
		}
		restoredAny = true
	}
	for addr, name := range created {
		peer, running := a.r.findPeerByAddr(addr)
		if !running {
			continue
		}
		if peer.Settings().Name != name {
			continue
		}
		if a.r.createdPeers == nil {
			a.r.createdPeers = make(map[netip.Addr]string)
		}
		a.r.createdPeers[addr] = name
		restoredAny = true
	}
	if restoredAny && a.r.deliveryPublished {
		a.r.publishDeliveryGraphLocked()
	}
	return nil
}

// restoredPeer is one created peer RestoreCreatedPeers rebuilds: its settings,
// and the entry of the restored tree they were built from.
type restoredPeer struct {
	settings *PeerSettings
	entry    map[string]any
}

// createdPeersToRebuild answers the recorded created peers no peer runs at the
// address of, which before holds an entry for, built from that entry. An address
// a running group's range contains is left out: it belongs to the group, the
// build would refuse it, and that refusal would hold the compensation back. The
// caller MUST NOT hold r.mu.
func (a *reactorAPIAdapter) createdPeersToRebuild(before map[string]any, created map[netip.Addr]string) ([]restoredPeer, error) {
	var missing map[netip.Addr]string
	a.r.mu.RLock()
	for addr, name := range created {
		if _, running := a.r.findPeerByAddr(addr); running {
			continue
		}
		if a.r.createdPeerInRangeLocked(addr) != nil {
			continue
		}
		if missing == nil {
			missing = make(map[netip.Addr]string)
		}
		missing[addr] = name
	}
	a.r.mu.RUnlock()
	if len(missing) == 0 {
		return nil, nil
	}

	bgp, _ := before[configRootNameBGP].(map[string]any)
	peers, _ := bgp[configListNamePeer].(map[string]any)
	var rebuilt []restoredPeer
	for addr, name := range missing {
		entry, recorded := peers[name].(map[string]any)
		if !recorded {
			continue
		}
		settings, err := a.r.createdPeerSettings(addr, entry)
		if err != nil {
			return nil, fmt.Errorf("restore created peer %s: %w", name, err)
		}
		rebuilt = append(rebuilt, restoredPeer{settings: settings, entry: entry})
	}
	return rebuilt, nil
}

// peerListDeclares answers whether a peer list declares the peer created at
// addr: an entry under its name, or an entry of any name whose remote address
// is addr.
func peerListDeclares(peers map[string]any, name string, addr netip.Addr) bool {
	if _, named := peers[name]; named {
		return true
	}
	for _, entry := range peers {
		peer, isMap := entry.(map[string]any)
		if !isMap {
			continue
		}
		connection, _ := peer["connection"].(map[string]any)
		remote, _ := connection["remote"].(map[string]any)
		ip, _ := remote["ip"].(string)
		declaredAddr, err := netip.ParseAddr(ip)
		if err != nil {
			continue
		}
		if declaredAddr == addr {
			return true
		}
	}
	return false
}

// withPeerEntries answers tree with the named entries of source added to its
// peer list, after the entries tree already holds. tree is not written to.
func withPeerEntries(tree, source map[string]any, names []string) map[string]any {
	if len(names) == 0 {
		return tree
	}
	slices.Sort(names)
	root, bgp, peers := copyToPeerList(tree)
	order := peerEntryOrder(bgp, peers)
	for _, name := range names {
		entry, held := source[name]
		if !held {
			continue
		}
		peers[name] = entry
		order = append(order, name)
	}
	writePeerList(bgp, peers, order)
	return root
}

// configListNamePeer is the key the peer list sits under in the BGP block of a
// config tree. It is the YANG list name, so it is also the name an editor path
// takes for that level (`bgp > peer > <name>`).
const configListNamePeer = "peer"

// recordCreatedPeerLocked writes one peer's own configuration into the running
// configuration, under bgp > peer > name.
//
// The running configuration is what the daemon is RUNNING, so a peer an
// operator created at runtime belongs in it. The configuration FILE is left
// alone: `update bgp config` is what writes the running peer set out to it
// (handleBgpPeerSave, ../plugins/cmd/peer/save.go), and the leaves recorded
// here are the ones it writes.
//
// The tree is REPLACED rather than edited, for the reason SetConfigTree
// replaces it on a reload: GetConfigTree hands the live map to readers holding
// no lock, so an entry added in place is a concurrent map write. Only the two
// maps on the path to the peer list are copied, and every other subtree is
// shared with the tree that was running a moment ago, which no longer changes.
//
// The peer is also entered in createdPeers. The caller MUST hold r.mu for
// writing and MUST call this in the critical section that published the peer
// (Reactor.AddDynamicPeer), so no reload sees the peer without its mark and its
// entry, and none replaces the tree between the entry and the mark.
//
// Refuses with an operator error when name already belongs to another peer at a
// different address, leaving r.createdPeers and r.configTree untouched.
func (r *Reactor) recordCreatedPeerLocked(addr netip.Addr, name string, peerTree map[string]any) error {
	return r.recordCreatedPeerInInstanceLocked("", addr, name, peerTree)
}

// recordCreatedPeerInInstanceLocked writes one peer's configuration into the
// running configuration under bgp > peer > name (default) or
// network > instance > <instance> > bgp > peer > name (named VRF).
// Caller MUST hold r.mu for writing.
func (r *Reactor) recordCreatedPeerInInstanceLocked(instance string, addr netip.Addr, name string, peerTree map[string]any) error {
	inst := canonicalInstance(instance)
	addr = addr.Unmap()
	if err := r.createdPeerNameCollisionInInstanceLocked(inst, addr, name); err != nil {
		return err
	}
	created := r.ensureCreatedPeersLocked(inst)
	if created != nil {
		created[addr] = name
	}

	root, bgp, peers := copyToPeerListInInstance(r.configTree, inst)
	order := peerEntryOrder(bgp, peers)
	if _, known := peers[name]; !known {
		// Last, because the operator created it after everything the file
		// already named. That is the order it is written out in too.
		order = append(order, name)
	}
	peers[name] = peerTree
	writePeerList(bgp, peers, order)
	r.configTree = root
	r.configTreeSnap.Store(&root)
	return nil
}

// createdPeerNameCollisionLocked reports an operator error when name already
// belongs to a configured or running peer in the default instance at an address
// other than addr. Caller MUST hold r.mu (read or write).
func (r *Reactor) createdPeerNameCollisionLocked(addr netip.Addr, name string) error {
	return r.createdPeerNameCollisionInInstanceLocked("", addr, name)
}

// createdPeerNameCollisionInInstanceLocked reports an operator error when name
// already belongs to a configured or running peer in instance at an address
// other than addr. Caller MUST hold r.mu (read or write).
func (r *Reactor) createdPeerNameCollisionInInstanceLocked(instance string, addr netip.Addr, name string) error {
	inst := canonicalInstance(instance)
	target := addr.Unmap()
	for _, peer := range r.peerMapLocked(inst) {
		s := peer.Settings()
		if s.Name == name && s.Address.Unmap() != target {
			return createdPeerNameCollisionError(target, name, s.Address.Unmap())
		}
	}
	if bgp, ok := bgpSubtreeInConfigTree(r.configTree, inst); ok {
		if peers, ok := bgp[configListNamePeer].(map[string]any); ok {
			if entry, exists := peers[name]; exists {
				existingAddr, hasAddr := peerEntryRemoteAddr(entry)
				if !hasAddr {
					return createdPeerNameCollisionError(target, name, existingAddr)
				}
				if existingAddr != target {
					return createdPeerNameCollisionError(target, name, existingAddr)
				}
			}
		}
	}
	return nil
}

// peerEntryRemoteAddr extracts connection > remote > ip from a running config
// peer entry, returning the normalized address when valid.
func peerEntryRemoteAddr(entry any) (netip.Addr, bool) {
	peer, isMap := entry.(map[string]any)
	if !isMap {
		return netip.Addr{}, false
	}
	connection, _ := peer["connection"].(map[string]any)
	remote, _ := connection["remote"].(map[string]any)
	ip, _ := remote["ip"].(string)
	addr, err := netip.ParseAddr(ip)
	if err != nil {
		return netip.Addr{}, false
	}
	return addr.Unmap(), true
}

func createdPeerNameCollisionError(addr netip.Addr, name string, existingAddr netip.Addr) error {
	var problem, why, fix textbuf.Buffer
	problem.Str("cannot create BGP peer ").Str(addr.String()).
		Str(": derived peer name ").Quoted(name).
		Str(" already belongs to configured peer")
	if existingAddr.IsValid() {
		problem.Str(" at ").Str(existingAddr.String())
	}
	why.Str("create bgp peer stores runtime peers under bgp peer ").Str(name).
		Str("; continuing would overwrite the existing configured peer in the running configuration.")
	fix.Str("set bgp peer <name> connection remote ip ").Str(addr.String())
	return opererr.New(problem.String(), why.String(), fix.String())
}

// dropPeerConfig takes one peer's configuration out of the running
// configuration. The configuration file keeps the peer until `update bgp
// config` writes the running set out, for the reason recordCreatedPeerLocked states.
func (a *reactorAPIAdapter) dropPeerConfig(name string) {
	a.dropPeerConfigInInstance("", name)
}

func (a *reactorAPIAdapter) dropPeerConfigInInstance(instance, name string) {
	a.r.mu.Lock()
	defer a.r.mu.Unlock()

	a.r.dropPeerConfigInInstanceLocked(instance, name)
}

// dropPeerConfigLocked is dropPeerConfig for a caller that holds r.mu for
// writing.
func (r *Reactor) dropPeerConfigLocked(name string) {
	r.dropPeerConfigInInstanceLocked("", name)
}

func (r *Reactor) dropPeerConfigInInstanceLocked(instance, name string) {
	root, bgp, peers := copyToPeerListInInstance(r.configTree, instance)
	if _, known := peers[name]; !known {
		return
	}
	order := slices.DeleteFunc(peerEntryOrder(bgp, peers), func(key string) bool { return key == name })
	delete(peers, name)
	writePeerList(bgp, peers, order)
	r.configTree = root
	r.configTreeSnap.Store(&root)
}

// peerConfigName answers the name the running configuration declares a peer
// under, which is the key of its entry in the peer list. false says the reactor
// holds no peer at that address.
func (a *reactorAPIAdapter) peerConfigName(addr netip.Addr) (string, bool) {
	return a.peerConfigNameInInstance("", addr)
}

func (a *reactorAPIAdapter) peerConfigNameInInstance(instance string, addr netip.Addr) (string, bool) {
	a.r.mu.RLock()
	defer a.r.mu.RUnlock()

	peer, exists := a.r.findPeerByAddrInInstance(instance, addr)
	if !exists {
		return "", false
	}
	// Every route that builds a peer names it: the configuration by its key, a
	// listen range by the address it connected from, and `create bgp peer` by
	// peerConfigNameFor (Reactor.AddDynamicPeer, reactor_peers.go).
	return peer.Settings().Name, true
}

// peerConfigNameFor answers the name a peer that has none of its own is
// declared under, derived from its address.
//
// The address itself cannot be the name. A standalone peer's key leaf takes the
// pattern `[a-zA-Z_][a-zA-Z0-9_.\-]*` (`list peer`, ../yang/ze-bgp-conf.yang),
// so a name starting with a digit is refused and every IPv4 address starts with
// one. Recording the address as the name produces a configuration file the
// parser refuses on the next read, which is a peer saved and lost.
//
// The colon is the one character an address carries that the pattern does not
// take, and an address text carries no hyphen, so the substitution is
// reversible and two addresses never derive one name. A zone would break that,
// and no address reaching here carries one: `zt:ip-address` (ze-types.yang)
// declares the two address forms and neither admits a `%`.
func peerConfigNameFor(addr netip.Addr) string {
	var name textbuf.Buffer
	return name.Str("peer-").Str(strings.ReplaceAll(addr.String(), ":", "-")).String()
}

// copyToPeerList answers a copy of a config tree whose bgp block and peer list
// are fresh maps the caller may write, every other subtree shared.
//
// A level the tree does not hold yet is created, so a reactor that was given no
// configuration tree still records the peers a command creates.
func copyToPeerList(tree map[string]any) (root, bgp, peers map[string]any) {
	return copyToPeerListInInstance(tree, "")
}

// bgpSubtreeInConfigTree reads the BGP block for instance from tree without
// mutating it: tree["bgp"] for default, tree["network"]["instance"][inst]["bgp"]
// for a named VRF.
func bgpSubtreeInConfigTree(tree map[string]any, instance string) (map[string]any, bool) {
	inst := canonicalInstance(instance)
	if inst == "" {
		bgp, ok := tree[configRootNameBGP].(map[string]any)
		return bgp, ok
	}
	netMap, ok := tree["network"].(map[string]any)
	if !ok {
		return nil, false
	}
	instances, ok := netMap["instance"].(map[string]any)
	if !ok {
		return nil, false
	}
	instMap, ok := instances[inst].(map[string]any)
	if !ok {
		return nil, false
	}
	bgp, ok := instMap[configRootNameBGP].(map[string]any)
	return bgp, ok
}

// copyToPeerListInInstance answers a copy of a config tree whose target
// instance's bgp block and peer list are fresh maps the caller may write, every
// other subtree shared.
func copyToPeerListInInstance(tree map[string]any, instance string) (root, bgp, peers map[string]any) {
	inst := canonicalInstance(instance)
	root = maps.Clone(tree)
	if root == nil {
		root = make(map[string]any)
	}

	if inst == "" {
		bgp, _ = root[configRootNameBGP].(map[string]any)
		bgp = maps.Clone(bgp)
		if bgp == nil {
			bgp = make(map[string]any)
		}
		root[configRootNameBGP] = bgp
	} else {
		netMap, _ := root["network"].(map[string]any)
		netMap = maps.Clone(netMap)
		if netMap == nil {
			netMap = make(map[string]any)
		}
		root["network"] = netMap

		instances, _ := netMap["instance"].(map[string]any)
		instances = maps.Clone(instances)
		if instances == nil {
			instances = make(map[string]any)
		}
		netMap["instance"] = instances

		instMap, _ := instances[inst].(map[string]any)
		instMap = maps.Clone(instMap)
		if instMap == nil {
			instMap = make(map[string]any)
		}
		instances[inst] = instMap

		bgp, _ = instMap[configRootNameBGP].(map[string]any)
		bgp = maps.Clone(bgp)
		if bgp == nil {
			bgp = make(map[string]any)
		}
		instMap[configRootNameBGP] = bgp
	}

	peers, _ = bgp[configListNamePeer].(map[string]any)
	peers = maps.Clone(peers)
	if peers == nil {
		peers = make(map[string]any)
	}
	return root, bgp, peers
}

// peerEntryOrder answers the order the peer list is delivered in, as
// Tree.ToPluginMap lowered it.
//
// A single-entry list carries no order key and its one key IS its order, so
// that case is completed here: the entry was there first, so it comes first.
// Above one entry an absent key says the lowering could not account for every
// entry, nothing here can account for it either, and the answer is empty.
func peerEntryOrder(bgp, peers map[string]any) []string {
	if order, recorded := bgp[configorder.OrderKey(configListNamePeer)].([]string); recorded {
		return slices.Clone(order)
	}
	if len(peers) == 1 {
		for key := range peers {
			return []string{key}
		}
	}
	return nil
}

// writePeerList puts the peer list and its entry order back into the bgp block,
// in the shape Tree.ToPluginMap lowers and configorder.Entries reads: no order
// key below two entries, and an order naming every entry exactly once above
// that. An order that does not account for the list is DROPPED rather than
// half-written, because configorder.Entries refuses a partial order and names
// the list, while a partial one would drop an entry in silence.
func writePeerList(bgp, peers map[string]any, order []string) {
	bgp[configListNamePeer] = peers

	if len(peers) > 1 && len(order) == len(peers) {
		bgp[configorder.OrderKey(configListNamePeer)] = order
		return
	}
	delete(bgp, configorder.OrderKey(configListNamePeer))
}

// recordASNotation records the notation this process writes an AS number in.
// It reads the bgp subtree of a config tree that has just become the running
// one.
//
// A tree with no bgp block leaves the previous value in place, and so does a
// leaf naming no notation. The schema and applyASNotation refuse both earlier.
// Reaching either here means the tree was not the one the loader accepted, and
// the notation already in force is the better answer.
func recordASNotation(tree map[string]any) {
	bgp, ok := tree[configRootNameBGP].(map[string]any)
	if !ok {
		return
	}
	if err := asn.ConfigureFromBGP(bgp); err != nil {
		reportEngineDefect("AS number display",
			"Ze could not apply the AS number notation from the running configuration.")
		reactorLogger().Warn("as-notation not recorded from the running config", "code", diagnostic.CodeDoctorInternalDefect, "error", err.Error())
	}
}

// UpdateDelayStatus reports the startup convergence hold across the plugin
// boundary. The Reactor owns the state; this adapter is what the CLI reaches
// (Reactor.UpdateDelayStatus, update_delay.go).
func (a *reactorAPIAdapter) UpdateDelayStatus() plugin.UpdateDelayStatus {
	return a.r.UpdateDelayStatus()
}

// PeerFSMHistory exposes the retained transitions through the adapter registered
// with the coordinator, which is the reactor the command dispatcher receives.
func (a *reactorAPIAdapter) PeerFSMHistory(key netip.AddrPort) ([]plugin.FSMTransitionRecord, bool) {
	return a.r.PeerFSMHistory(key)
}

// Stats returns reactor statistics for the API.
func (a *reactorAPIAdapter) Stats() plugin.ReactorStats {
	stats := a.r.Stats()
	return plugin.ReactorStats{
		StartTime:           stats.StartTime,
		Uptime:              stats.Uptime,
		PeerCount:           stats.PeerCount,
		RouterID:            stats.RouterID,
		LocalAS:             stats.LocalAS,
		PeerRecordSizeBytes: uint64(reflect.TypeFor[Peer]().Size()),
	}
}

// Stop signals the reactor to stop.
func (a *reactorAPIAdapter) Stop() {
	a.r.Stop()
}

// Reload reloads the configuration.
// It re-parses the config file and diffs peers:
// - New peers in config are added
// - Peers not in new config are removed
// - Peers with changed settings are removed and re-added
// Requires ConfigPath to be set and SetReloadFunc to be called.
func (a *reactorAPIAdapter) Reload() (result error) {
	defer func() { a.r.configIssues.recordReconcileResult(result, false) }()
	r := a.r

	// Check config path is set.
	configPath := r.config.ConfigPath
	if configPath == "" {
		return ErrNoConfigPath
	}

	// Check reload function is set.
	r.mu.RLock()
	reloadFn := r.reloadFunc
	r.mu.RUnlock()
	if reloadFn == nil {
		return ErrNoReloadFunc
	}

	// Get new peer configs from config file.
	newPeers, globals, groups, err := reloadFn(configPath)
	if err != nil {
		if r.rmetrics != nil {
			r.rmetrics.configReloadErrors.With("parse").Inc()
		}
		return fmt.Errorf("reload config: %w", err)
	}

	if err := a.reconcilePeers(newPeers, globals, dynamicGroupsReadAs(groups), "reload"); err != nil {
		if r.rmetrics != nil {
			r.rmetrics.configReloadErrors.With("apply").Inc()
		}
		return fmt.Errorf("reconcile peers: %w", err)
	}
	if r.rmetrics != nil {
		r.rmetrics.configReloads.Inc()
	}
	return nil
}

// VerifyConfig validates peer settings without modifying reactor state. The
// load applies nothing, the dynamic groups included (ReloadFunc).
// tree is the whole configuration tree, as SetConfigTree takes it. Peer
// parsing uses the configured file loader or, on a fileless daemon, the
// complete candidate tree. Called by the reload coordinator during verify.
func (a *reactorAPIAdapter) VerifyConfig(tree map[string]any) error {
	bgpTree, err := configBGPBlock(tree)
	if err != nil {
		return err
	}
	a.r.mu.RLock()
	fileless := a.r.treeReloadFunc != nil && (a.r.reloadFunc == nil || a.r.config.ConfigPath == "")
	a.r.mu.RUnlock()
	var loaded loadedConfig
	if fileless {
		loaded, err = a.loadPeersFromConfig(tree)
	} else {
		loaded, err = a.loadPeersFullOrTree(bgpTree)
	}
	if err != nil {
		return err
	}
	if err := a.r.resolveDisseminationSettings(loaded.peers, loaded.groups); err != nil {
		return err
	}
	if err := validateConfigOpenSizes(loaded); err != nil {
		return err
	}
	if err := a.r.verifyRangesOverCreatedPeers(loaded.groups); err != nil {
		return err
	}
	// RFC 8212 Section 3
	return a.verifyImportRelaxations(loaded)
}

// ApplyConfigDiff applies peer changes from config.
// tree is the whole configuration tree, as SetConfigTree takes it. Peer
// parsing goes through loadPeersFromConfig, over this tree and never the file:
// an outer compensation hands it the prior tree while the rejected candidate
// is still staged (reload_tree.go).
// Called by the reload coordinator during the apply phase.
func (a *reactorAPIAdapter) ApplyConfigDiff(tree map[string]any) (result error) {
	defer func() { a.r.configIssues.recordReconcileResult(result, a.rebuild) }()
	loaded, err := a.loadPeersFromConfig(tree)
	if err != nil {
		return fmt.Errorf("apply config diff: %w", err)
	}

	return a.reconcilePeers(loaded.peers, loaded.globals, loaded.groups, "apply config diff")
}

// configBGPBlock answers the bgp block of a whole configuration tree. A tree
// with no bgp block declares no peer, so the answer is nil. A bgp block that
// is not a container is refused: read as absent, it would tear every session
// down.
func configBGPBlock(tree map[string]any) (map[string]any, error) {
	block, present := tree[configRootNameBGP]
	if !present {
		return nil, nil //nolint:nilnil // No bgp block is a tree declaring no peer, which PeersFromTree reads as none.
	}
	container, isMap := block.(map[string]any)
	if !isMap {
		return nil, fmt.Errorf("%s: not a container", configRootNameBGP)
	}
	return container, nil
}

// loadPeersFullOrTree loads peers from a BGP config tree.
//
// A file-configured daemon has both a config path and a reload function
// (CreateReactor, ../config/loader.go, sets the two together), so it re-reads
// and re-parses the file. That route runs the full pipeline: PruneInactive,
// ResolveBGPTree, CheckRequiredFields and applyPeerSchemaDefaults before the
// parse, and patchRoutes after it (peersAndDynamicGroups, ../config/peers.go).
// It is what populates every field, including YANG defaults, group inheritance
// and static routes, and a PeerSettings missing them reads as a change to
// peerSettingsEqual. It also reads the dynamic peer groups, which the tree
// alone cannot do, and installs none of them: the reconcile's journaled
// dynamic step does (reconcileDynamicGroupsJournaled, reactor_dynamic.go).
//
// A fileless daemon's transaction borrows its complete tree from the
// coordinator and goes through the same pipeline. A standalone caller with
// only a BGP block and no transaction can supply only peer leaves. Its parse
// leaves the dynamic groups alone. ApplyConfigDiff takes a complete tree
// directly (loadPeersFromConfig, reload_tree.go).
func (a *reactorAPIAdapter) loadPeersFullOrTree(bgpTree map[string]any) (loadedConfig, error) {
	if loaded, held, err := a.r.operationCandidate.fromTree(""); held {
		return copyOperationCandidate(loaded), err
	}
	return a.loadPeersFromFileOrBlock(bgpTree)
}

// loadOperationPeers resolves a residual against its own transaction. A
// legacy direct operation with no ID consumes its supplied block or file.
func (a *reactorAPIAdapter) loadOperationPeers(txID string, bgpTree map[string]any) (loadedConfig, error) {
	if txID != "" {
		if loaded, held, err := a.r.operationCandidate.fromTree(txID); held {
			return copyOperationCandidate(loaded), err
		}
	}
	return a.loadPeersFromFileOrBlock(bgpTree)
}

func (a *reactorAPIAdapter) loadPeersFromFileOrBlock(bgpTree map[string]any) (loadedConfig, error) {
	r := a.r

	configPath := r.config.ConfigPath
	r.mu.RLock()
	reloadFn := r.reloadFunc
	r.mu.RUnlock()

	if reloadFn != nil && configPath != "" {
		peers, globals, groups, err := reloadFn(configPath)
		if err != nil {
			return loadedConfig{}, err
		}
		return loadedConfig{peers: peers, globals: globals, groups: dynamicGroupsReadAs(groups)}, nil
	}

	globals, err := GlobalsFromTree(bgpTree)
	if err != nil {
		return loadedConfig{}, err
	}
	peers, err := PeersFromTree(bgpTree)
	if err != nil {
		return loadedConfig{}, err
	}
	return loadedConfig{peers: peers, globals: globals, groups: dynamicGroupsNotRead}, nil
}

// loadedConfig is one configuration load: the peers, the global defaults, and
// what the load says about the dynamic groups (dynamicGroupsLoad).
type loadedConfig struct {
	peers   []*PeerSettings
	globals Globals
	groups  dynamicGroupsLoad
}

// configJournal records transactional apply/undo operations.
// Matches registry.ConfigJournal and pkg/plugin/sdk.Journal.
type configJournal interface {
	Record(apply, undo func() error) error
	Rollback() []error
	Discard()
}

// reconcilePeers diffs newPeers against the reactor's current peers and
// stops removed/changed peers, adds new/changed peers.
// Uses an internal journal for automatic rollback on failure.
// The label parameter is used for log messages (e.g., "reload", "apply config diff").
func (a *reactorAPIAdapter) reconcilePeers(newPeers []*PeerSettings, globals Globals, groups dynamicGroupsLoad, label string) error {
	j := &internalJournal{}
	if err := a.reconcilePeersJournaled(newPeers, globals, groups, label, j); err != nil {
		if rollbackErrs := j.Rollback(); len(rollbackErrs) > 0 {
			a.r.RecordRollbackFailure()
			reactorLogger().Error(label+": rollback errors", "code", codeDoctorBGPConfigNotInEffect, "count", len(rollbackErrs))
		}
		a.r.CompleteExportReconcileTx("", false)
		return err
	}
	j.Discard()
	a.r.CompleteExportReconcileTx("", true)
	return nil
}

// reconcilePeersJournaled diffs newPeers against current peers, wrapping each
// remove and add operation in journal.Record for rollback support.
// Removes happen before adds (existing order preserved).
// On failure, the caller is responsible for calling journal.Rollback().
//
// The global defaults are applied first, through applyGlobalsJournaled. A peer
// whose effective BGP Identifier changed carries a new RouterID in its
// settings, which peerSettingsEqual reads as a change and peerSettingsSwapPlan
// as a restart, so the new Identifier reaches that peer in a new OPEN. A peer
// whose own router-id overrides the global keeps its settings and its session.
func (a *reactorAPIAdapter) reconcilePeersJournaled(newPeers []*PeerSettings, globals Globals, groups dynamicGroupsLoad, label string, j configJournal) error {
	r := a.r
	// Only candidate commits and reloads refuse oversized OPENs here.
	// RebuildRunningPeers (a.rebuild == true) rebuilds the running boot config
	// before StartPeers, where startPeerOrHoldOpenTooLarge isolates only the
	// oversized peer under CodeDoctorBGPOpenTooLarge (2026-12-01 rulings).
	if !a.rebuild {
		if err := r.validateCandidateOpenSizes(newPeers); err != nil {
			return err
		}
		if groups.read {
			for _, g := range groups.groups {
				if g != nil && g.Settings != nil {
					if err := r.validateCandidatePeerOpenSize(g.Settings); err != nil {
						return err
					}
				}
			}
		}
	}
	candidateRIB, err := r.resolveDisseminationSettingsWithRIB(newPeers, groups)
	if err != nil {
		return err
	}
	beforeGraph := r.DeliveryGraph()

	// RFC 4271 Section 4.2: the global BGP Identifier the reactor reports.
	if err := a.applyGlobalsJournaled(globals, j); err != nil {
		return err
	}

	// The dynamic population first, so the snapshot below holds only the
	// dynamic peers the step kept. A load that read no group (the tree route)
	// leaves the group set and every dynamic peer as they are.
	if groups.read {
		if err := a.reconcileDynamicGroupsJournaled(groups.groups, label, j); err != nil {
			return err
		}
	}

	// Build map of new peer settings for quick lookup.
	newPeerSettings := make(map[netip.AddrPort]*PeerSettings)
	for _, p := range newPeers {
		newPeerSettings[p.PeerKey()] = p
	}
	var afterGraph *busgraph.DeliveryGraph
	if r.api != nil && r.deliveryPublished {
		if preview, err := r.api.PreviewDeliveryGraph(bgpevents.Namespace, r.previewDeliveryPeers(newPeers, groups)); err == nil {
			afterGraph = preview
		}
	}

	// Get current peer addresses and settings snapshot. The session goes with the
	// settings because the swap-or-restart decision is taken against what the
	// RUNNING session negotiated, not against config alone
	// (peer_settings_negotiation.go). A peer with no session yields nil, which the
	// decision reads as "nothing to preserve" and restarts.
	//
	// settingsSnapshot, not Settings: everything below reads the struct as a whole
	// (peerSettingsEqual here, and the struct copy plus the Capabilities read inside
	// peerSettingsSwapPlan), and the running peer's struct has two writers on two
	// goroutines -- applyHotSwappableSettings on this one, resolveDynamicPeerSettings
	// on the establishment one (peer.go, Settings). Reading the live pointer here
	// races the second, which would decide swap-or-restart from a torn slice header.
	// The snapshot is taken under p.mu and is immutable from here on, so the decision
	// stays a pure function of two PeerSettings and needs no lock of its own.
	r.mu.RLock()
	currentPeers := make(map[netip.AddrPort]*PeerSettings)
	currentRIB := make(map[netip.AddrPort]busgraph.PeerRIBState)
	currentSessions := make(map[netip.AddrPort]*Session)
	openSnapshots := make(map[netip.AddrPort]peerOpenSnapshot)
	openSizeHeld := make(map[netip.AddrPort]bool)
	for key, peer := range r.peers {
		currentPeers[key] = peer.reloadSettingsSnapshot()
		if snap := peer.selectedOwnerSnapshot(); snap != nil && snap.err == nil {
			currentRIB[key] = busgraph.PeerRIBState{
				FromDisabled: snap.ribFromDisable,
				ToDisabled:   snap.ribToDisable,
			}
		} else if beforeGraph != nil {
			currentRIB[key] = beforeGraph.PeerRIBState(key.Addr().String())
		}
		snapshot := peer.snapshotOpenSessions()
		currentSessions[key] = snapshot.current
		openSnapshots[key] = snapshot
		if peer.openTooLargeRefusal() != nil {
			openSizeHeld[key] = true
		}
	}
	created := maps.Clone(r.createdPeers)
	r.mu.RUnlock()

	// Plugin declarations were atomically published before BGP reconciliation.
	// Check every retained connection, including pending and inbound handoffs.
	// Constructors whose OPEN proposal is still in flight are rechecked at takeover.
	for key, snapshot := range openSnapshots {
		if _, configured := newPeerSettings[key]; configured {
			snapshot.reconcilePluginOffers()
			continue
		}
		if currentPeers[key].IsDynamic {
			snapshot.reconcilePluginOffers()
			continue
		}
		if _, runtime := created[key.Addr()]; runtime {
			snapshot.reconcilePluginOffers()
		}
	}

	// Categorize peers: to remove, to add, to swap in place, unchanged.
	var toRemove []netip.AddrPort
	// restarted marks the keys in toRemove that come back in toAdd, so the
	// removal loop can tell the peer which RFC 4486 Cease subcode applies.
	restarted := make(map[netip.AddrPort]bool)
	var toAdd []*PeerSettings
	var toSwap []peerSettingsSwap

	for key := range currentPeers {
		newSettings, exists := newPeerSettings[key]

		// A dynamic peer is not in newPeerSettings and never can be: its key is the
		// AddrPort it CONNECTED FROM, while the configuration names a template and a
		// prefix range (createDynamicPeer, reactor_dynamic.go). Reading that absence
		// as "no longer configured" tore down every established dynamic session on
		// every reload, including a reload that changed nothing about it.
		//
		// The dynamic population is reconciled by the journaled dynamic step
		// instead (reconcileDynamicGroupsJournaled, reactor_dynamic.go), which ran
		// at the top of this function, before the snapshot. It removed the peers
		// whose group is gone or whose address left every range, restarted those
		// whose template change a running session cannot take, and swapped the
		// rest in place. What reaches this loop is the population it decided to
		// keep, so the answer here is to keep it.
		if currentPeers[key].IsDynamic {
			if !exists {
				continue
			}
			// The new configuration names this address as a peer of its own, so the
			// operator's entry replaces the template-built one. Restart rather than
			// swap: the running settings were resolved at establishment (PeerAS from
			// the OPEN, $remote_as and $remote_ip in the filter chains,
			// resolveDynamicPeerSettings), so they are not the template a config
			// entry can be diffed against: the diff would read every resolved chain
			// and the learned AS as a change the operator made.
			toRemove = append(toRemove, key)
			toAdd = append(toAdd, newSettings)
			reactorLogger().Info("dynamic peer replaced by configured peer", "phase", label, "peer", key)
			continue
		}

		if !exists {
			// A peer `create bgp peer` built is in no configuration until one
			// declares it, so the candidate's silence about it is not a
			// removal (createdPeers, reactor.go). `delete bgp peer` is how it
			// leaves.
			if _, runtime := created[key.Addr()]; runtime {
				continue
			}
			toRemove = append(toRemove, key)
			continue
		}
		// A peer held unstarted at boot for an oversized OPEN is always retried
		// once a candidate commit passes validateCandidateOpenSizes above, without
		// disturbing unrelated established peers (2026-12-01 ruling).
		if !a.rebuild && openSizeHeld[key] {
			toRemove = append(toRemove, key)
			restarted[key] = true
			toAdd = append(toAdd, newSettings)
			continue
		}
		// Equal settings are not yet an unchanged peer: a plugin capability the
		// running OPEN carried may have changed in the injector store, which no
		// PeerSettings field holds (Session.pluginCapabilitiesKept), or a central
		// bus > endpoint filter edit may have changed this peer's effective edges.
		effDiff := diffEffectivePeerEdges(beforeGraph, afterGraph, key.Addr().String())
		if nextRIB, hasRIB := candidateRIB[key]; hasRIB && currentRIB[key] != nextRIB {
			effDiff.changed = true
			effDiff.ribChanged = true
		}
		if !effDiff.changed && peerSettingsEqual(currentPeers[key], newSettings) && currentSessions[key].pluginCapabilitiesKept() {
			continue
		}
		if effDiff.changed && !effectiveBusDeliverable(&effDiff, currentSessions[key]) {
			if session := currentSessions[key]; session != nil && bfdStrictConfigChanged(currentPeers[key], newSettings) {
				session.raiseBFDStrictConfigChanged()
			}
			toRemove = append(toRemove, key)
			restarted[key] = true
			toAdd = append(toAdd, newSettings)
			if r.peersStarted {
				reactorLogger().Info("peer restart required", "phase", label, "peer", key, "changed", "Bus")
			}
			continue
		}
		// A change the running session can take applies WITHOUT a restart: the
		// FSM, the TCP connection and the negotiated capabilities all survive
		// (peer_settings_apply.go). Anything else still costs a bounce, and the
		// reason names the fields that forced it, so an operator watching a
		// session flap on reload can see why.
		apply, reason := peerSettingsSwapPlan(currentPeers[key], newSettings, currentSessions[key])
		if reason != "" {
			// draft-ietf-idr-bgp-bfd-strict-mode Section 4, Event 35
			// (BfdStrictConfigChanged). The restart below reaches Idle by
			// stopping the peer, which is the outcome every Section 8 clause
			// for this event asks for, but it reaches it with no NOTIFICATION
			// naming the reason. Raising the event first is what puts Cease /
			// Other Configuration Change on the wire, so the peer learns that
			// a configuration change and not a fault ended the session.
			if session := currentSessions[key]; session != nil && bfdStrictConfigChanged(currentPeers[key], newSettings) {
				session.raiseBFDStrictConfigChanged()
			}
			toRemove = append(toRemove, key)
			restarted[key] = true
			toAdd = append(toAdd, newSettings)
			if r.peersStarted {
				reactorLogger().Info("peer restart required", "phase", label, "peer", key, "changed", reason)
			}
			continue
		}
		swapEntry := peerSettingsSwap{key: key, next: newSettings, apply: apply}
		if effDiff.changed {
			diffCopy := effDiff
			swapEntry.effBusDiff = &diffCopy
		}
		toSwap = append(toSwap, swapEntry)
		reactorLogger().Debug("peer settings swapped in place", "phase", label, "peer", key)
	}

	// Swaps first: they change no map membership, so they neither see nor disturb
	// the add and remove loops below.
	if err := a.swapPeerSettingsJournaled(toSwap, j); err != nil {
		return err
	}

	for key, settings := range newPeerSettings {
		if _, exists := currentPeers[key]; !exists {
			toAdd = append(toAdd, settings)
		}
	}

	// heldInbound carries, from the remove loop to the add loop, the connection
	// a restarted peer held without ever having started: one the listener
	// accepted before the start barrier opened (acceptOrReject). The neighbor
	// opened it to a peer that stays configured, so the replacement answers it
	// (handHeldInbound). An entry no add took, because the apply failed first,
	// is refused on the way out so that no connection is left without an owner.
	heldInbound := make(map[netip.AddrPort]inboundConnection)
	defer func() {
		for _, held := range heldInbound {
			rejectHeldInbound(held, r.clock)
		}
	}()

	// A peer that leaves while one is added at its address is being replaced:
	// its neighbor stays configured, and no map holds it until the add. Every
	// removal runs before the first add and can wait on a Cease or a plugin, so
	// a connection the neighbor opens meanwhile waits for the new peer
	// (awaitPeerReplacement), and no dynamic group takes the address
	// (tryCreateDynamicPeerEligible). The address decides and not the key,
	// because a changed remote port changes the key. The removal marks the
	// replacement and the add ends it. Their undo steps do the same in the
	// other direction, so after a failed add the mark stays until the rollback
	// has put the old peer back.
	vacated := make(map[netip.Addr]bool, len(toRemove))
	for _, key := range toRemove {
		vacated[key.Addr()] = true
	}
	addedAt := make(map[netip.Addr][]netip.AddrPort)
	for _, settings := range toAdd {
		key := settings.PeerKey()
		if vacated[key.Addr()] {
			addedAt[key.Addr()] = append(addedAt[key.Addr()], key)
		}
	}

	// A rollback publishes the GTSM kernel state once the previous peers are
	// back. The dynamic step's undo runs after these and does it (restore,
	// reconcileDynamicGroupsJournaled). A load that read no groups took no such
	// step, so the undo of the first static change does it instead.
	restoring := func(undo func() error) func() error { return undo }
	if !groups.read {
		restoring = r.publishGTSMAfterUndo()
	}

	// Remove peers with journal recording (undo = re-add with old settings). The
	// undo does not rebuild a dynamic member: its settings hold the AS and the
	// chains one session learned, and a Peer built from them would read those as
	// configured. The neighbor's next connection creates it from its group, as
	// for a member the dynamic step removed (reconcileDynamicGroupsJournaled).
	for _, key := range toRemove {
		peerKey := key
		oldSettings := currentPeers[peerKey]
		// The replacements this removal began. Another peer removed at the same
		// address later began none, and the undo steps run in reverse, so they
		// end when the last of those peers is back.
		var began []netip.AddrPort
		err := j.Record(
			func() error {
				for _, addKey := range addedAt[peerKey.Addr()] {
					if r.beginPeerReplacement(addKey) {
						began = append(began, addKey)
					}
				}
				// Deferred first so it runs AFTER the deferred unlock below: the
				// Cease and the removal down are sent with r.mu released
				// (completeRemovals). They still run before this closure
				// returns, so before the add loop.
				var removal peerRemoval
				defer func() {
					if removal.removed != nil {
						r.completeRemovals(removal)
					}
				}()
				r.mu.Lock()
				defer r.mu.Unlock()
				if peer, ok := r.peers[peerKey]; ok {
					// RFC 4486 Section 4: a removed peer is told "Peer
					// De-configured", a restarted one "Other Configuration
					// Change" (stopWithCease, peer.go).
					subcode := message.NotifyCeasePeerDeconfigured
					if restarted[peerKey] {
						subcode = message.NotifyCeaseOtherConfigChange
					}
					if peer.Settings().IsDynamic {
						// This also gives back the member's place under its
						// group's max-peers.
						removal = r.removeDynamicPeer(peer, subcode)
						reactorLogger().Debug(label+": removed dynamic peer", "peer", peerKey)
						return nil
					}
					stop := peerStop{peer: peer, subcode: subcode}
					// Stop only cancels the peer's context (Peer.Stop, peer.go);
					// the peer's own goroutine gives up its AS-wide BGP Identifier
					// claim later, from cleanup (peer_run.go). A reload that MOVES
					// an identifier between peers -- any router-id rotation or swap,
					// and any re-address that points a new peer at the router an
					// outgoing one served -- would then reach the add loop below and
					// dial the new holder while the outgoing peer still holds the
					// claim. routerIDClaims.claim refuses it (routerid_unique.go),
					// so ze answers a legitimate peer with OPEN Message Error / Bad
					// BGP Identifier and that session never establishes; whether it
					// happens is pure scheduling luck. Releasing synchronously here
					// removes the claim before the add loop runs, which closes the
					// ordinary window. The registry is a leaf lock, and the peer's
					// own later release is then a no-op that cannot touch the new
					// holder's entry (routerIDClaims.release checks holder.peer == p).
					//
					// It NARROWS the race rather than closing it, and the difference
					// matters: Stop only cancels a context and does not wait, so an
					// outgoing peer whose session goroutine is already inside
					// validateOpen can re-claim after this line. Nothing tombstones
					// it. Closing that fully needs the peer marked as removed so a
					// late claim is refused -- not done here, and it is the residual
					// this comment must not paper over.
					inst := peer.networkInstance()
					peer.releaseRouterIDClaimWith(inst, r.routerIDsForLocked(inst))
					// Clear any prefix-stale warning for this peer from the
					// report bus. Threshold warnings are cleared by the session
					// teardown defer in peer_run.go via Session.ClearReportedWarnings.
					// This mirrors the explicit RemovePeer path; without it,
					// stale entries leak when peers are removed via config reload.
					clearPrefixStale(peerKey.Addr().String())
					if peer.health != nil {
						peer.health.stop()
					}
					r.dropPeerLocked(peerKey)
					r.releasePeerForwardingLocked(peerKey, peer)
					// The removal down with a fresh generation, as every
					// removal path emits it (removalLocked).
					removal = r.removalLocked(peer, stop)
					// After removalLocked, which marks the peer stopping:
					// from here the peer stores no later arrival
					// (setInboundConnection), so this take is the last.
					if restarted[peerKey] {
						if held := peer.takeUnstartedInbound(); held != nil {
							heldInbound[peerKey] = held
						}
					}
					reactorLogger().Debug(label+": removed peer", "peer", peerKey)
				}
				return nil
			},
			restoring(func() error {
				var addErr error
				if !oldSettings.IsDynamic {
					addErr = r.AddPeer(oldSettings)
				}
				for _, addKey := range began {
					r.endPeerReplacement(addKey)
				}
				return addErr
			}),
		)
		if err != nil {
			return fmt.Errorf("remove peer %s: %w", peerKey, err)
		}
	}

	// Add peers with journal recording (undo = stop and remove).
	for _, settings := range toAdd {
		addSettings := settings
		addKey := addSettings.PeerKey()
		err := j.Record(
			func() error {
				if addErr := r.AddPeer(addSettings); addErr != nil {
					return fmt.Errorf("add peer %s: %w", addSettings.Address, addErr)
				}
				if held, kept := heldInbound[addKey]; kept {
					delete(heldInbound, addKey)
					r.handHeldInbound(addKey, held)
				}
				// After the handover: a connection that waited is the later
				// one, and the later one wins the slot.
				r.endPeerReplacement(addKey)
				reactorLogger().Debug(label+": added peer", "peer", addSettings.Address)
				return nil
			},
			restoring(func() error {
				// The undo of the removal ends it.
				if vacated[addKey.Addr()] {
					r.beginPeerReplacement(addKey)
				}
				r.mu.Lock()
				peer, ok := r.peers[addKey]
				// refuse-by-default: guards rollback undo -- if the peer is already absent from r.peers, undoing its addition is already satisfied.
				if !ok {
					r.mu.Unlock()
					return nil
				}
				peer.Stop()
				// Not removePeerLocked: it also closes a listener no peer claims
				// any more. The undo of the removal then opens it again for the
				// old peer, and the kernel resets what was queued on it.
				r.dropPeerLocked(addKey)
				r.releasePeerForwardingLocked(addKey, peer)
				// An OPEN this peer validated before the rollback left
				// state in the filters; the peer is gone, so is that.
				// The removal down with a fresh generation, as every removal
				// path emits it, so a plugin frees what that OPEN left
				// (removalLocked). The peer stopped itself above, so the
				// removal owes no Cease.
				removal := r.removalLocked(peer, peerStop{})
				r.mu.Unlock()
				r.completeRemovals(removal)
				return nil
			}),
		)
		if err != nil {
			return err
		}
	}

	// One publish for the whole apply (delivery_graph.go). AddPeer republishes
	// per peer it adds and completeRemovals per peer the remove loop drops;
	// this one publish leaves the index matching the whole apply, whatever its
	// steps published on their own.
	r.mu.Lock()
	if r.deliveryPublished {
		r.publishDeliveryGraphLocked()
	}
	r.mu.Unlock()

	// This is the APPLY, and it is the only thing that discards an operator's
	// live `subscribe` overrides: a reload's job is to make the daemon match the
	// document (R-10). It is unconditional, unlike the publish above, because an
	// operator can subscribe before any peer exists. It used to hang off the
	// publish instead, which meant a dynamic peer connecting deleted the
	// subscription too. A rebuild of the running config is no apply.
	if r.api != nil && !a.rebuild {
		r.api.DiscardRuntimeSubscriptions()
	}

	// The GTSM kernel state is derived from the peer set, so it is republished
	// once the set has stopped moving: a peer this apply removed takes its host
	// route and its ICMP and listen-port filter terms with it (gtsm.go).
	r.publishGTSMKernelState()

	// A created peer the returning configuration removed can have owned the
	// dissemination of a peer that stays, as `delete bgp peer` can.
	if r.configReturns.Load() > 0 {
		r.reconcileRunningDisseminationOwners(nil)
	}

	return nil
}

// peerDiffCount computes the number of peer changes (adds + removes) between
// current peers and a new BGP config tree. Used for budget estimation.
func (a *reactorAPIAdapter) peerDiffCount(bgpTree map[string]any) (int, error) {
	loaded, err := a.loadPeersFullOrTree(bgpTree)
	if err != nil {
		return 0, err
	}
	newPeers := loaded.peers

	newPeerSettings := make(map[netip.AddrPort]*PeerSettings)
	for _, p := range newPeers {
		newPeerSettings[p.PeerKey()] = p
	}

	// settingsSnapshot for the same reason reconcilePeersJournaled uses it: the two
	// judgements below, peerSettingsEqual and peerSettingsRestartRequired, are
	// whole-struct reads of a struct with writers on two goroutines (peer.go,
	// Settings). This count is only a budget estimate, but an estimate read from a
	// torn slice header still disagrees with the reconcile it is estimating.
	a.r.mu.RLock()
	currentPeers := make(map[netip.AddrPort]*PeerSettings)
	currentSessions := make(map[netip.AddrPort]*Session)
	for key, peer := range a.r.peers {
		currentPeers[key] = peer.settingsSnapshot()
		currentSessions[key] = peer.currentSession()
	}
	a.r.mu.RUnlock()

	count := 0
	for key := range currentPeers {
		newSettings, exists := newPeerSettings[key]
		switch {
		case currentPeers[key].IsDynamic:
			// Mirrors reconcilePeersJournaled: a dynamic peer the configuration does
			// not name is left alone (SetDynamicGroups owns it), and one the
			// configuration DOES name is removed and re-added from the entry.
			if exists {
				count += 2
			}
		case !exists:
			count++ // remove
		case peerSettingsEqual(currentPeers[key], newSettings) && currentSessions[key].pluginCapabilitiesKept():
			// No change.
		case peerSettingsRestartRequired(currentPeers[key], newSettings, currentSessions[key]):
			count += 2 // remove + re-add
		default:
			count++ // swap in place: one apply, no session reset
		}
	}
	for key := range newPeerSettings {
		if _, exists := currentPeers[key]; !exists {
			count++ // add
		}
	}
	return count, nil
}

// internalJournal is a minimal journal for the non-transaction reconcilePeers path.
type internalJournal struct {
	entries []func() error
}

func (j *internalJournal) Record(apply, undo func() error) error {
	if err := apply(); err != nil {
		return err
	}
	j.entries = append(j.entries, undo)
	return nil
}

func (j *internalJournal) Rollback() []error {
	var errs []error
	for _, v := range slices.Backward(j.entries) {
		if err := v(); err != nil {
			errs = append(errs, err)
		}
	}
	j.entries = nil
	return errs
}

func (j *internalJournal) Discard() {
	j.entries = nil
}

// parseUint32FromString parses a decimal string into a uint32.
func parseUint32FromString(s string, out *uint32) {
	var n uint64
	for _, c := range s {
		if c < '0' || c > '9' {
			return
		}
		n = n*10 + uint64(c-'0')
	}
	if n <= 0xFFFFFFFF {
		*out = uint32(n)
	}
}

// peerSettingsEqual compares two PeerSettings for reload diffing.
// Returns true if the settings are functionally equivalent.
//
// FAIL-CLOSED BY CONSTRUCTION (ai/rules/evidence.md): every field of
// PeerSettings participates via reflect.DeepEqual unless it is explicitly
// neutralized below with a stated reason. A field added to PeerSettings is
// therefore compared automatically and cannot be silently ignored on reload.
//
// This replaces a hand-maintained field list that compared ~15 fields and ignored
// ~35, including ImportPolicy/ExportPolicy (import/export policy), MD5Key (RFC
// 2385 TCP-MD5), RouteReflectorClient/ClusterID (RFC 4456), the prefix-limit maps,
// and the loop-detection fields. Because reconcilePeersJournaled only reconciles a
// peer this predicate reports as changed, and Peer.settings is assigned once in
// NewPeer (peer.go:318) with no setter, every omission meant the operator's edit
// was silently discarded until the daemon restarted. Regression coverage:
// peer_settings_reload_test.go.
//
// Cost: reflection on a ~50-field struct, once per peer per reload. Reload is rare
// (the pre-existing capability comparison already accepted this trade-off).
func peerSettingsEqual(a, b *PeerSettings) bool {
	if a == nil || b == nil {
		return a == b
	}

	// Capabilities compare SEMANTICALLY by wire encoding, not structurally: two
	// capability values may differ in Go representation yet encode identically.
	// Reload is rare, capabilities are small (<20 bytes each, <10 per peer).
	if !capabilitiesEqual(a.Capabilities, b.Capabilities) {
		return false
	}
	if !plugin.BusBlockEqual(a.Bus, b.Bus) {
		return false
	}
	if !plugin.BusBlockEqual(a.OwnBus, b.OwnBus) {
		return false
	}
	if !plugin.BusBlockEqual(a.GroupBus, b.GroupBus) {
		return false
	}
	// Policies compare by what they decide (policiesEqual): a reload rebuilds
	// every chain, so DeepEqual over them would read every reload as a change.
	if !policiesEqual(a.ImportPolicy, b.ImportPolicy) {
		return false
	}
	if !policiesEqual(a.ExportPolicy, b.ExportPolicy) {
		return false
	}

	// Compare every remaining field structurally. Copy so the exclusions below do
	// not mutate the caller's settings. With the two policies excluded, the fields
	// left hold no locks, funcs, or channels (only scalars, slices, maps, and
	// pointers), so DeepEqual over them is well-defined. The policies are the
	// exception: a compiled library chain holds evaluator funcs, which DeepEqual
	// never finds equal, and refused counters a running chain writes.
	ac, bc := *a, *b

	// Excluded: compared semantically above.
	ac.Capabilities, bc.Capabilities = nil, nil
	ac.Bus, bc.Bus = plugin.BusBlock{}, plugin.BusBlock{}
	ac.OwnBus, bc.OwnBus = plugin.BusBlock{}, plugin.BusBlock{}
	ac.GroupBus, bc.GroupBus = plugin.BusBlock{}, plugin.BusBlock{}
	ac.ImportPolicy, bc.ImportPolicy = filterapi.Policy{}, filterapi.Policy{}
	ac.ExportPolicy, bc.ExportPolicy = filterapi.Policy{}, filterapi.Policy{}

	// PrefixUpdated is NOT excluded. It holds the per-family ISO dates the prefix
	// maximums were last refreshed from PeeringDB (peer_settings.go), and it drives
	// the prefix-stale warning and the ze_bgp_prefix_stale gauge. It was excluded
	// here until 2026-08-07 to stop a dates-only edit bouncing the session, which
	// also stopped the dates ever reaching a running peer: the alarm a PeeringDB
	// refresh was meant to clear stayed raised until the daemon restarted
	// (plan/deferrals/fixit-bgp-per-family-prefix-enforcement.md). The bounce is
	// now answered where it belongs: the field is hot-swappable
	// (hotSwappableSettings, peer_settings_apply.go), so the change is delivered
	// to the running session and the FSM is never touched.
	return reflect.DeepEqual(&ac, &bc)
}

// policiesEqual reports whether two policies judge every route alike and
// publish the same implied members. A reload rebuilds every policy: a rebuilt
// library chain holds new evaluator funcs, which reflect.DeepEqual never finds
// equal, and its own refused counter, which says nothing of what it decides, so
// the decision is asked of filterapi.Policy.SameDecisions. The implied entries
// are pure values that `| implied` and `show bgp` display, so a changed one
// is a change to deliver even when the decisions are the same.
func policiesEqual(a, b filterapi.Policy) bool {
	if !a.SameDecisions(b) {
		return false
	}
	return slices.Equal(a.Implied(), b.Implied())
}

// capabilitiesEqual compares two capability slices by wire encoding.
// Capabilities are sorted by code, then serialized and compared byte-by-byte.
func capabilitiesEqual(a, b []capability.Capability) bool {
	if len(a) != len(b) {
		return false
	}
	if len(a) == 0 {
		return true
	}

	// Serialize each capability and compare.
	// Capabilities are small (typically <20 bytes each).
	encodeAll := func(caps []capability.Capability) []byte {
		// Sort by code for deterministic comparison.
		sorted := make([]capability.Capability, len(caps))
		copy(sorted, caps)
		slices.SortFunc(sorted, func(x, y capability.Capability) int {
			return int(x.Code()) - int(y.Code())
		})

		var total int
		for _, c := range sorted {
			total += c.Len()
		}
		buf := make([]byte, total)
		off := 0
		for _, c := range sorted {
			off += c.WriteTo(buf, off)
		}
		return buf[:off]
	}

	return bytes.Equal(encodeAll(a), encodeAll(b))
}

// TeardownPeer closes a peer session with the NOTIFICATION an operator named
// (Peer.TeardownNotification): code, subcode and Data field.
func (a *reactorAPIAdapter) TeardownPeer(addr netip.Addr, code, subcode uint8, data []byte) error {
	return a.TeardownPeerInInstance("", addr, code, subcode, data)
}

// DisablePeer holds a peer administratively down (Peer.Disable).
func (a *reactorAPIAdapter) DisablePeer(addr netip.Addr, shutdownMsg string) error {
	return a.DisablePeerInInstance("", addr, shutdownMsg)
}

// EnablePeer releases a peer's administrative hold (Peer.Enable).
func (a *reactorAPIAdapter) EnablePeer(addr netip.Addr) error {
	return a.EnablePeerInInstance("", addr)
}

// PausePeer pauses reading from a specific peer's session.
func (a *reactorAPIAdapter) PausePeer(ctx context.Context, addr netip.Addr, owner, connection uint64) error {
	return a.PausePeerInInstance(ctx, "", addr, owner, connection)
}

// ResumePeer resumes reading from a specific peer's session.
func (a *reactorAPIAdapter) ResumePeer(ctx context.Context, addr netip.Addr, owner, connection uint64) error {
	return a.ResumePeerInInstance(ctx, "", addr, owner, connection)
}

// FlushForwardPool blocks until all forward pool workers have drained their queued items.
// Used by plugins to ensure route delivery before proceeding with dependent operations.
func (a *reactorAPIAdapter) FlushForwardPool(ctx context.Context) error {
	return a.r.fwdPool.Barrier(ctx)
}

// FlushForwardPoolPeer blocks until the forward pool worker for a specific peer
// address has drained its queued items. Returns nil immediately if no worker exists.
func (a *reactorAPIAdapter) FlushForwardPoolPeer(ctx context.Context, addr string) error {
	return a.FlushForwardPoolPeerInInstance(ctx, "", addr)
}

// DrainPeerSync blocks until no peer has pending route work -- for every peer,
// !pendingSync(): its session's initial-sync gate open and End-of-RIB no longer
// owed (Session.sendingInitialRoutes, Session.initialSyncEOROwed) AND its opQueue
// drained (peer_initial_sync.go). A peer that is still establishing but already has
// routes queued IS waited on: those routes drain when it comes up, so a test's
// send() reaches the wire before its next send(). Unlike shouldQueue, the
// condition does NOT gate on peer state -- gating on state would let a route
// queued before establishment race ahead of the initial-sync EOR (the
// nexthop.ci ordering).
//
// A peer HOLDING A HANDSHAKE is waited on too, with an empty queue and none of
// the initial-sync facts set: OpenSent and OpenConfirm mean the socket is up and
// the far end answered, so that peer's whole initial routing update is owed
// (pendingSync, peer.go). What is still skipped is a peer with no session and a
// peer whose TCP connect has not completed, which is where a peer nobody is
// listening for lives permanently.
//
// This complements FlushForwardPool. Routes sent during a peer's initial-sync
// window are diverted into the opQueue and drained DIRECT to the session (not
// through the forward pool), so a "routes on the wire" guarantee needs BOTH
// barriers. Registered as the bgp-peer-sync quiescer alongside bgp-forward-pool.
//
// The session's initial-sync completion signal (Session.initialSyncDone) closes
// only when the sync goroutine returns, which is not this condition: the opQueue
// and a handshake in flight count too, and the facts are cleared at several sites.
// So this polls the cheap pendingSync() condition rather than a fixed sleep: it
// returns as soon as the condition holds, and ctx bounds it.
//
// A peer is also waited on while a peer-up replay to it has not reported done
// (the replay fence), while a policy change re-sends its routes, and while its
// forward queue holds items the worker has not written (Peer.syncOwed). The
// bgp-forward-pool quiescer runs beside this one (quiesceAll), so it can settle
// before a replay has enqueued its routes; this one still waits for them.
//
// When ctx ends first, the error names each peer still owed work and what it
// is owed (peerSyncOwedError), so a caller can tell a replay still passing
// from an End-of-RIB still owed.
func (a *reactorAPIAdapter) DrainPeerSync(ctx context.Context) error {
	if err := waitForCondition(ctx, time.Millisecond, a.peerSyncDrained); err != nil {
		return peerSyncOwedError(a.r.Peers(), err)
	}
	return nil
}

// peerSyncDrained reports whether no peer has pending route work (see peersSynced):
// a still-establishing peer with queued routes is waited on, and so is one holding
// a live handshake; a peer with no session, or one whose TCP connect has not
// completed, is not.
func (a *reactorAPIAdapter) peerSyncDrained() bool {
	return peersSynced(a.r.Peers())
}

// peersSynced reports whether no peer has pending route work (!pendingSync for
// every peer): a peer with routes queued while establishing IS waited on (those
// routes drain when it comes up, and a test's send() must reach the wire before
// the next send), and so is one whose handshake is in flight, whose initial
// routing update is owed in its entirety. A peer with no session, or one still
// waiting for its TCP connect, is skipped.
func peersSynced(peers []*Peer) bool {
	for _, p := range peers {
		if p.pendingSync() {
			return false
		}
	}
	return true
}

// waitForCondition returns nil as soon as cond() is true, or ctx.Err() if the
// deadline hits first. It checks once up front, then polls on a ticker. Used for
// draining barriers that have no completion signal to await.
func waitForCondition(ctx context.Context, tick time.Duration, cond func() bool) error {
	if cond() {
		return nil
	}
	ticker := time.NewTicker(tick)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
			if cond() {
				return nil
			}
		}
	}
}

// RemovePeer removes a peer by address.
//
// The peer leaves the running configuration with the running peer set, so the
// two still agree afterwards. The reload path removes a peer through
// Reactor.RemovePeer instead (applyPeerOperation, operation.go), which leaves
// the tree alone: a reload REPLACES the running configuration when it succeeds
// (SetConfigTree above), and a reload that fails partway must not leave a peer
// the file still declares missing from it.
func (a *reactorAPIAdapter) RemovePeer(addr netip.Addr) error {
	return a.RemovePeerInInstance("", addr)
}

// AddDynamicPeer adds a peer from a YANG-parsed config tree.
//
// Reactor.AddDynamicPeer also records the tree in the running configuration,
// which is what `update bgp config` writes out to the configuration file
// (recordCreatedPeerLocked above), in the critical section that publishes the
// peer. It is recorded AFTER the peer is built, so a tree the parser refuses is
// recorded nowhere, and it carries the two leaves Reactor.AddDynamicPeer fills
// in (the remote address, and `auto` for the local one).
func (a *reactorAPIAdapter) AddDynamicPeer(addr netip.Addr, tree map[string]any) error {
	return a.r.AddDynamicPeer(addr, tree)
}

// AddDynamicPeerWithGrant adds a peer from a YANG-parsed config tree while
// recording its runtime creator, granted endpoints, and inherited RIB policy.
func (a *reactorAPIAdapter) AddDynamicPeerWithGrant(addr netip.Addr, tree map[string]any, createdBy string, grantedEndpoints []string) error {
	return a.r.AddDynamicPeerWithGrant(addr, tree, createdBy, grantedEndpoints)
}

// CreatedPeerInheritedRIB returns the inherited RIB exchange policy and origin
// recorded when the runtime peer at addr was created, if any.
func (a *reactorAPIAdapter) CreatedPeerInheritedRIB(addr netip.Addr) (plugin.BusRIBConfig, string, bool) {
	return a.r.CreatedPeerInheritedRIB(addr)
}

// CreatedPeerInheritedRIBInInstance is CreatedPeerInheritedRIB for the runtime
// peer created at addr in network instance.
func (a *reactorAPIAdapter) CreatedPeerInheritedRIBInInstance(instance string, addr netip.Addr) (plugin.BusRIBConfig, string, bool) {
	return a.r.CreatedPeerInheritedRIBInInstance(instance, addr)
}

// CreatedPeerBusPath returns the canonical short bus path of the runtime peer
// created at addr, if it is currently tracked as a runtime-created peer.
func (a *reactorAPIAdapter) CreatedPeerBusPath(addr netip.Addr) (string, bool) {
	return a.r.CreatedPeerBusPath(addr)
}

// RIBInRoutes returns routes from Adj-RIB-In.
// Engine has no RIB — route storage is owned by plugins (bgp-rib, bgp-adj-rib-in).
func (a *reactorAPIAdapter) RIBInRoutes(_ string) []rib.RouteJSON {
	return nil
}

// RIBStats returns RIB statistics.
// Engine has no RIB — route storage is owned by plugins.
func (a *reactorAPIAdapter) RIBStats() bgptypes.RIBStatsInfo {
	return bgptypes.RIBStatsInfo{}
}

// ClearRIBIn clears all routes from Adj-RIB-In.
// Engine has no RIB — route storage is owned by plugins.
func (a *reactorAPIAdapter) ClearRIBIn() int {
	return 0
}

// getMatchingPeersSel resolves the peers a send command may reach: the peers
// the selector names, minus the peers whose config does not permit this process
// to generate this message type toward them.
//
// The permission is applied HERE rather than at the six commands that resolve a
// selector, because the selector is what makes the hole: `peer *` from a
// process reached every peer, including peers that never attached it, so a
// process could inject routes into a session the operator never linked it to.
// One resolver closes it once for every command that uses one.
//
// It is not the only rail, and treating it as one was the defect the Review Gate
// found: ForwardUpdate, ForwardUpdatesDirect, RelayStoredRoute and SendRawMessage
// reach a peer's wire without resolving a selector. Each of those applies the
// same guard through filterPermittedPeers (send_permission.go).
//
// The error says the whole selector was refused, so a caller can tell "you may
// not send to these peers" from "no peer matched" and from "no peer is
// established". A partial refusal is NOT an error: peer A that grants the
// permission is served, peer B that does not is dropped and reported, which is
// what an operator asking for `peer *` means (AC-9).
//
// A command that names no sender is refused whole, before the selector runs.
// That is a defect in the dispatch path rather than a permission decision, and
// errSendNoSender says so.
//
// Caller must hold a.r.mu (read or write).
func (a *reactorAPIAdapter) getMatchingPeersSel(sel *selector.Selector, origin sendOrigin, routes ...permissionRoutes) ([]*Peer, error) {
	return a.getMatchingPeersSelInInstance("", sel, origin, routes...)
}

// getMatchingPeersSelInInstance resolves the peers a send command may reach,
// scoped strictly to instance ("" or "default" = default instance).
// Caller must hold a.r.mu (read or write).
func (a *reactorAPIAdapter) getMatchingPeersSelInInstance(instance string, sel *selector.Selector, origin sendOrigin, routes ...permissionRoutes) ([]*Peer, error) {
	inst := canonicalInstance(instance)
	// Refused before the selector runs, and before the operator exemption below.
	// A command nobody claimed has no attach block to consult, and the operator's
	// exemption is the operator's: granting it here would give a dispatch path
	// that forgot to name its sender the authority this guard exists to withhold
	// (ai/rules/evidence.md, send_permission.go).
	if !origin.sender.IsSet() {
		sendNoSenderDenied(selectorTarget(sel), origin)
		return nil, fmt.Errorf("%w: selector %s, send type %s", errSendNoSender, sel, origin.sendType)
	}

	if owner, _ := origin.sender.Destination(); owner != 0 {
		return a.matchBoundDestinationInInstance(inst, sel, origin, routes...)
	}
	peerMap := a.r.peerMapLocked(inst)
	var matched []*Peer
	if sel.IsExclude() {
		included := a.matchPositiveInInstance(inst, sel)
		excludeSet := make(map[*Peer]struct{}, len(included))
		for _, p := range included {
			excludeSet[p] = struct{}{}
		}
		matched = make([]*Peer, 0, len(peerMap)-len(included))
		for _, peer := range peerMap {
			if _, skip := excludeSet[peer]; !skip {
				matched = append(matched, peer)
			}
		}
	} else {
		matched = a.matchPositiveInInstance(inst, sel)
	}

	// An operator said this, so there is no attach block to consult and nothing
	// to filter; filterPermittedPeers returns the set unchanged for one. See
	// sendOrigin.sender.
	permitted, refused := filterPermittedPeers(matched, origin, routes...)
	if len(permitted) == 0 && refused > 0 {
		return nil, sendNotPermitted("selector "+sel.String(), origin)
	}
	return permitted, nil
}

// matchPositiveInInstance resolves the positive (non-excluded) peers for a
// selector strictly within instance. Caller must hold a.r.mu (read or write).
func (a *reactorAPIAdapter) matchPositiveInInstance(instance string, sel *selector.Selector) []*Peer {
	inst := canonicalInstance(instance)
	peerMap := a.r.peerMapLocked(inst)
	switch sel.SelectorKind() {
	case 0:
		// A zero Selector matches no peers.
		return nil
	case selector.KindAll:
		peers := make([]*Peer, 0, len(peerMap))
		for _, peer := range peerMap {
			peers = append(peers, peer)
		}
		return peers

	case selector.KindAddr:
		if peer := a.peerAtAddrInInstance(inst, sel.IP()); peer != nil {
			return []*Peer{peer}
		}
		return nil

	case selector.KindAddrs:
		var peers []*Peer
		for _, ip := range sel.IPs() {
			if peer := a.peerAtAddrInInstance(inst, ip); peer != nil {
				peers = append(peers, peer)
			}
		}
		return peers

	case selector.KindName:
		name := sel.NameValue()
		for _, peer := range peerMap {
			if peer.settings.Name == name {
				return []*Peer{peer}
			}
		}
		return nil

	case selector.KindASN:
		// Name has priority over ASN: a peer named "as65001" matches before ASN 65001.
		// Use a fresh non-excluded ASN selector for the name string (sel.String() would include "!" for excluded selectors).
		asnName := selector.ASN(sel.ASNValue()).String()
		for _, peer := range peerMap {
			if peer.settings.Name == asnName {
				return []*Peer{peer}
			}
		}
		asn := sel.ASNValue()
		var peers []*Peer
		for _, peer := range peerMap {
			// Guarded PeerAS read: peer selection runs on an API/plugin goroutine that
			// can race a dynamic peer's establishment write (caller holds r.mu).
			if peer.PeerAS() == asn {
				peers = append(peers, peer)
			}
		}
		return peers

	case selector.KindGlob:
		var peers []*Peer
		for addrPort, peer := range peerMap {
			if sel.Matches(addrPort.Addr()) {
				peers = append(peers, peer)
			}
		}
		return peers
	default:
		panic("BUG: invalid peer selector kind")
	}
}

// peerAtAddrInInstance returns the peer an address selector names strictly
// within instance, or nil when no peer in that instance has that address.
// Caller must hold a.r.mu (read or write).
func (a *reactorAPIAdapter) peerAtAddrInInstance(instance string, ip netip.Addr) *Peer {
	peerMap := a.r.peerMapLocked(instance)
	if key := addrToKey(ip); key.IsValid() {
		if peer, ok := peerMap[key]; ok {
			return peer
		}
	}
	addrStr := ip.String()
	for _, peer := range peerMap {
		if peer.settings.Name == addrStr || peer.settings.Address == ip {
			return peer
		}
	}
	return nil
}

// addrToKey converts a netip.Addr to the AddrPort key format used by the reactor.
func addrToKey(addr netip.Addr) netip.AddrPort {
	return netip.AddrPortFrom(addr, DefaultBGPPort)
}

// SignalAPIReady signals that an API process is ready.
func (a *reactorAPIAdapter) SignalAPIReady() {
	a.r.SignalAPIReady()
}

// AddAPIProcessCount adds to the number of API processes to wait for.
func (a *reactorAPIAdapter) AddAPIProcessCount(count int) {
	a.r.AddAPIProcessCount(count)
}

// SignalPluginStartupComplete signals that all plugin phases are done.
func (a *reactorAPIAdapter) SignalPluginStartupComplete() error {
	a.r.SignalPluginStartupComplete()
	return nil
}

// SignalPeerAPIReady signals that a peer-specific API initialization is
// complete. sender names the process that reported it.
func (a *reactorAPIAdapter) SignalPeerAPIReady(ctx context.Context, peerAddr string, sender plugin.Sender, initialReplay uint64) error {
	return a.r.SignalPeerAPIReady(ctx, peerAddr, sender, initialReplay)
}

// SetPeerUpBarrier declares how many barrier plugins a peer's peer-up event is
// being delivered to.
func (a *reactorAPIAdapter) SetPeerUpBarrier(peerAddr string, expected int) {
	a.r.SetPeerUpBarrier(peerAddr, expected)
}

// SignalPeerUpBarrier records that one barrier plugin has taken delivery of a
// peer's peer-up event.
func (a *reactorAPIAdapter) SignalPeerUpBarrier(peerAddr string) {
	a.r.SignalPeerUpBarrier(peerAddr)
}

// SendRawMessage sends raw bytes to a peer.
// If msgType is 0, payload is a full BGP packet (user provides marker+header).
// If msgType is non-zero, payload is message body (we add the header).
//
// The peer must attach the process with `send [ raw ]`, the word the owner added
// to the send vocabulary on 2026-08-30 for a message of the caller's choosing
// (send_permission.go, rawOrigin). Until then this rail was gated on ATTACHMENT
// alone, which left a raw-capable binding invisible to the initial-sync barrier
// that holds the peer's End-of-RIB. An operator is exempt, as on every other
// rail, and an unnamed sender is refused.
func (a *reactorAPIAdapter) SendRawMessage(peerAddr netip.Addr, msgType uint8, payload []byte, sender plugin.Sender) error {
	return a.SendRawMessageInInstance("", peerAddr, msgType, payload, sender)
}
