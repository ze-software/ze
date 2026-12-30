// Design: docs/architecture/core-design.md — peer lifecycle events and message receiver dispatch
// Overview: reactor.go — BGP reactor event loop and peer management
// Related: received_update.go — ReceivedUpdate created on inbound UPDATE
// Related: forward_build.go — progressive build for egress attribute modification
// Related: update_group.go — update group Add/Remove on peer lifecycle

package reactor

import (
	"bytes"
	"net/netip"
	"sync/atomic"

	"github.com/ze-software/ze/internal/component/bgp/filterapi"
	"github.com/ze-software/ze/internal/component/bgp/format"
	"github.com/ze-software/ze/internal/component/bgp/message"
	bgpserver "github.com/ze-software/ze/internal/component/bgp/server"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/bgp/capability"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	bgpevents "github.com/ze-software/ze/internal/core/bgp/events"
	"github.com/ze-software/ze/internal/core/bgp/msgtype"
	"github.com/ze-software/ze/internal/core/events"
	"github.com/ze-software/ze/internal/core/source"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

var (
	reactorCachedBGPNS        atomic.Uint32 //nolint:gochecknoglobals // cached BGP namespace ID avoids per-message global RLock
	reactorCachedEventOpen    atomic.Uint32 //nolint:gochecknoglobals // cached event type ID avoids per-message global RLock
	reactorCachedEventUpdate  atomic.Uint32 //nolint:gochecknoglobals // cached event type ID avoids per-message global RLock
	reactorCachedEventNotify  atomic.Uint32 //nolint:gochecknoglobals // cached event type ID avoids per-message global RLock
	reactorCachedEventKA      atomic.Uint32 //nolint:gochecknoglobals // cached event type ID avoids per-message global RLock
	reactorCachedEventRefresh atomic.Uint32 //nolint:gochecknoglobals // cached event type ID avoids per-message global RLock
	reactorCachedEventFilt    atomic.Uint32 //nolint:gochecknoglobals // cached event type ID avoids per-message global RLock
	reactorCachedEventPreOut  atomic.Uint32 //nolint:gochecknoglobals // cached event type ID avoids per-message global RLock
)

// reactorBGPNamespaceID returns the cached NamespaceID for bgp, looking it up
// until registered so tests that register the namespace after init still
// resolve.
func reactorBGPNamespaceID() events.NamespaceID {
	if id := events.NamespaceID(reactorCachedBGPNS.Load()); id != events.NamespaceUnknown {
		return id
	}
	id := events.LookupNamespaceID(bgpevents.Namespace)
	if id != events.NamespaceUnknown {
		reactorCachedBGPNS.Store(uint32(id))
	}
	return id
}

// cachedEventTypeID loads a cached EventTypeID from slot, populating it once
// events.LookupEventTypeID resolves to a non-zero ID.
func cachedEventTypeID(slot *atomic.Uint32, name string) events.EventTypeID {
	if id := events.EventTypeID(slot.Load()); id != events.EventTypeUnknown {
		return id
	}
	id := events.LookupEventTypeID(name)
	if id != events.EventTypeUnknown {
		slot.Store(uint32(id))
	}
	return id
}

// sentEventTypeID maps a BGP message type to its EventTypeID for sent delivery
// subscriber checks.
func sentEventTypeID(msgType msgtype.MessageType, filtered bool) events.EventTypeID {
	switch msgType {
	case msgtype.TypeUPDATE:
		if filtered {
			return cachedEventTypeID(&reactorCachedEventFilt, bgpevents.EventUpdateFiltered)
		}
		return cachedEventTypeID(&reactorCachedEventUpdate, bgpevents.EventUpdate)
	case msgtype.TypeOPEN:
		return cachedEventTypeID(&reactorCachedEventOpen, bgpevents.EventOpen)
	case msgtype.TypeNOTIFICATION:
		return cachedEventTypeID(&reactorCachedEventNotify, bgpevents.EventNotification)
	case msgtype.TypeKEEPALIVE:
		return cachedEventTypeID(&reactorCachedEventKA, bgpevents.EventKeepalive)
	case msgtype.TypeROUTEREFRESH:
		return cachedEventTypeID(&reactorCachedEventRefresh, bgpevents.EventRefresh)
	default:
		// BGP message types are an open wire set; unknown types have no event type.
		return events.EventTypeUnknown
	}
}

// skipSentDelivery reports whether a sent BGP message has no plugin subscriber
// and no active CLI monitor, allowing notifyOneMessage to bypass eager raw-byte
// copying, WireUpdate/AttrsWire allocation, and callbackPeer heap escape.
//
// Returns false whenever r.api or r.eventDispatcher is nil, or receiver is not
// r.eventDispatcher, so unit tests with mock or wrapping MessageReceivers keep
// receiving every sent callback unchanged.
func (r *Reactor) skipSentDelivery(receiver MessageReceiver, msgType msgtype.MessageType, filtered bool, networkInstance, peerAddr, peerName string) bool {
	if r.api == nil {
		return false
	}
	if r.eventDispatcher == nil {
		return false
	}
	if receiver != r.eventDispatcher {
		return false
	}
	if ctx := r.api.Context(); ctx != nil {
		if ctx.Err() != nil {
			return true
		}
	}
	if monitors := r.api.Monitors(); monitors != nil {
		if monitors.HasMonitors() {
			return false
		}
	}
	nsID := reactorBGPNamespaceID()
	if nsID == events.NamespaceUnknown {
		return false
	}
	etID := sentEventTypeID(msgType, filtered)
	if etID == events.EventTypeUnknown {
		return true
	}
	return len(r.api.PeerScopedProcsInInstance(networkInstance, nsID, etID, events.DirSent, peerAddr, peerName)) == 0
}

// safeIngressFilter calls an engine ingress step with panic recovery.
// Fail-closed: a panicking step rejects the route (drops the UPDATE).
func safeIngressFilter(filter engineIngressFunc, src filterapi.PeerFilterInfo, payload []byte, meta map[string]any) (accept bool, modified []byte, panicked bool) {
	defer func() {
		if r := recover(); r != nil {
			sessionLogger().Error("ingress filter panic, rejecting route", "code", codeDoctorBGPFilterFailing, "fix", exampleShowDoctor, "peer", src.Address, "panic", r)
			accept = false // fail-closed: reject route on filter panic
			modified = nil
			panicked = true
		}
	}()
	accept, modified = filter(src, payload, meta)
	return accept, modified, false
}

// addPeerObserver registers an observer for peer lifecycle events.
// Observers are called synchronously in registration order.
// MUST NOT block; use goroutine for slow processing.
func (r *Reactor) addPeerObserver(obs peerLifecycleObserver) {
	r.observersMu.Lock()
	defer r.observersMu.Unlock()
	r.peerObservers = append(r.peerObservers, obs)
}

// addMessageObserver registers an observer for raw BGP messages.
// Observers are called synchronously on the session goroutine.
// MUST NOT block; buffer internally if I/O is needed.
func (r *Reactor) addMessageObserver(obs MessageObserver) {
	r.observersMu.Lock()
	defer r.observersMu.Unlock()
	r.msgObservers = append(r.msgObservers, obs)
}

// messageCallbackAdapter wraps a registry.MessageCallback as a MessageObserver.
type messageCallbackAdapter struct {
	cb registry.MessageCallback
}

func (a *messageCallbackAdapter) WantsBGPMessage() bool {
	interest, ok := a.cb.(registry.MessageCallbackInterest)
	return !ok || interest.WantsBGPMessage()
}

func (a *messageCallbackAdapter) OnBGPMessage(peer *plugin.PeerInfo, msgType msgtype.MessageType, sent bool, rawBytes []byte) {
	a.cb.OnBGPMessage(peer, uint8(msgType), sent, rawBytes)
}

// AddMessageCallback registers an external callback via the any-typed interface.
func (r *Reactor) AddMessageCallback(cb registry.MessageCallback) {
	r.addMessageObserver(&messageCallbackAdapter{cb: cb})
}

// callbackAdapter wraps a registry.PeerLifecycleCallback as a peerLifecycleObserver.
type callbackAdapter struct {
	cb registry.PeerLifecycleCallback
}

// The callback is told the peer as a *plugin.PeerInfo, the type
// registry.PeerLifecycleCallback promises: a *Peer cannot cross to a receiver
// that does not import this package, and MRT's handlers asserted PeerInfo and
// dropped every state change in silence while a *Peer was passed.
func (a *callbackAdapter) OnPeerEstablished(peer *Peer) {
	info := establishedPeerInfo(peer)
	a.cb.OnPeerEstablished(&info)
}

func (a *callbackAdapter) OnPeerClosed(peer *Peer, closed sessionClose) {
	info := fsmEventPeerInfo(peer)
	a.cb.OnPeerClosed(&info, closed.reason)
}

// AddPeerLifecycleCallback registers an external callback via the any-typed interface.
func (r *Reactor) AddPeerLifecycleCallback(cb registry.PeerLifecycleCallback) {
	r.addPeerObserver(&callbackAdapter{cb: cb})
}

// notifyPeerEstablished calls all observers when peer reaches Established.
func (r *Reactor) notifyPeerEstablished(peer *Peer) {
	r.openImportObservation(peer)
	// Update weight tracker with actual negotiated family count (AC-28).
	// Config-declared familyCount may differ from negotiated families.
	// RFC 8654: update ExtMsg flag and per-peer pool buffer size.
	if nc := peer.negotiated.Load(); nc != nil {
		if r.fwdWeights != nil {
			r.fwdWeights.updateFamilyCount(peer.peerAddrLabel(), len(nc.Families()))
			r.fwdWeights.updateExtMsg(peer.peerAddrLabel(), nc.ExtendedMessage)
		}
		if r.fwdPool != nil && nc.ExtendedMessage {
			r.fwdPool.registerOutgoingPool(fwdKeyForSettings(peer.Settings()), message.ExtMsgLen)
		}
	}

	// Register peer in update group index by sendCtxID.
	if r.updateGroups != nil {
		r.updateGroups.Add(peer)
	}

	r.observersMu.RLock()
	observers := r.peerObservers
	r.observersMu.RUnlock()

	for _, obs := range observers {
		obs.OnPeerEstablished(peer)
	}
}

// notifyPeerNegotiated sends negotiated capabilities to subscribed plugins.
// Called once the OPENs are exchanged (Peer.announceNegotiated), before the
// peer's up is announced.
func (r *Reactor) notifyPeerNegotiated(peer *Peer, session *Session, neg *capability.Negotiated) {
	if r.eventDispatcher == nil || neg == nil {
		return
	}

	// Dynamic settings still carry AS 0 until Established. Negotiation
	// already resolved the current OPEN's full-width remote identity.
	peer.mu.RLock()
	peerInfo := plugin.PeerInfo{
		NetworkInstance:      canonicalInstance(peer.settings.NetworkInstance),
		ConnectionID:         connectionIDOf(session),
		PeerOwner:            peer.sourceOwner,
		Address:              peer.settings.Address,
		LocalAddress:         peer.settings.LocalAddress,
		AddressStr:           peer.addrString,
		LocalAddressStr:      peer.localAddrString,
		Name:                 peer.settings.Name,
		GroupName:            peer.settings.GroupName,
		PeerAS:               rpc.RemoteASOf(neg.PeerASN),
		LocalAS:              peer.settings.LocalAS,
		IsIBGP:               peer.settings.isIBGPWith(neg.PeerASN),
		RSClient:             peer.settings.RSClient,
		RouteReflectorClient: peer.settings.RouteReflectorClient,
	}
	peer.mu.RUnlock()

	decoded := format.NegotiatedToDecoded(neg)
	r.eventDispatcher.OnPeerNegotiated(&peerInfo, decoded)
}

// forgetClosedPeer is the reactor bookkeeping for a peer whose session left
// Established. It runs in the FSM leave-Established callback, before
// clearEncodingContexts resets sendCtxID to 0, which the update group index
// is keyed on.
func (r *Reactor) forgetClosedPeer(peer *Peer, session *Session) {
	r.forgetAIGPPeer(peer, session)
	if peer.currentSession() != session {
		return
	} // An old DOWN cannot retire a successor group.
	if r.updateGroups != nil {
		r.updateGroups.Remove(peer)
	}
}

// notifyPeerClosed calls all observers when peer's session is down: after the
// leave-Established callback ran and after every UPDATE the session buffered
// was published, so a plugin hears a session's UPDATEs before its down. Only
// Peer.runOnce's down calls it (peer_run.go).
func (r *Reactor) notifyPeerClosed(peer *Peer, closed sessionClose) {
	r.closeImportObservation(peer, closed.connectionID)
	r.observersMu.RLock()
	observers := r.peerObservers
	r.observersMu.RUnlock()

	for _, obs := range observers {
		obs.OnPeerClosed(peer, closed)
	}
}

// emitCongestionEvent emits a congestion state change event to subscribed plugins.
// Called from fwdPool congestion callbacks. peerAddr is the destination peer address.
// eventType is bgpevents.EventCongested or bgpevents.EventResumed.
// Safe to call before the eventDispatcher is initialized (nil check after peer lookup).
//
// Looks up peer before checking eventDispatcher, so that missing peers are
// caught independently of dispatcher state.
func (r *Reactor) emitCongestionEvent(peerAddr netip.Addr, eventType string) {
	r.mu.RLock()
	peer, ok := r.findPeerByAddr(peerAddr)
	if !ok {
		r.mu.RUnlock()
		return
	}
	s := peer.Settings()
	addrStr := peer.addrString
	peerAS := peer.PeerAS()
	peerInfo := plugin.PeerInfo{
		NetworkInstance: canonicalInstance(s.NetworkInstance),
		PeerOwner:       peer.sourceOwner,
		Address:         s.Address,
		LocalAddress:    s.LocalAddress,
		AddressStr:      addrStr,
		LocalAddressStr: peer.localAddrString,
		Name:            s.Name,
		GroupName:       s.GroupName,
		LocalAS:         s.LocalAS,
		// PeerAS via the guarded accessor: this runs on the congestion controller
		// goroutine, which can race a dynamic peer's establishment write of PeerAS.
		PeerAS:               rpc.RemoteASOf(peerAS),
		RouterID:             s.RouterID,
		State:                peer.State().PluginState(),
		IsIBGP:               s.isIBGPWith(peerAS),
		RSClient:             s.RSClient,
		RouteReflectorClient: s.RouteReflectorClient,
	}
	r.mu.RUnlock()

	if r.eventDispatcher == nil {
		return
	}
	r.eventDispatcher.OnPeerCongestionChange(&peerInfo, eventType)

	// Cross-component consumers receive (bgp, congested) or (bgp, resumed) via the EventBus.
	// eventType is bgpevents.EventCongested or bgpevents.EventResumed -- pass through directly.
	r.emitCongestionEventBus(addrStr, eventType)
}

// notifyMessageReceiver notifies the message receiver of a raw BGP message.
// Called from session when a BGP message is sent or received.
// peerAddr is used to look up full PeerInfo from the peers map.
// wireUpdate owns received UPDATE bytes, or borrows only the sent message-ID
// receipt. A sent receipt MUST NOT be parsed or retained.
// ctxID is the encoding context for zero-copy decisions.
// direction is rpc.DirectionSent or rpc.DirectionReceived.
// buf is the pool buffer for received messages (nil for sent).
// Returns true if buf ownership was taken (caller should not return to pool).
//
// An import step can owe the RIB a second UPDATE after this one
// (ingressStepResult.followWithdrawal: a withdraw verdict on an UPDATE naming
// two MP families). It is delivered here, after the first returned and so
// after its lock and publication ended, as a received UPDATE of its own: a
// fresh heap body under the noPoolBufID sentinel, the way the session
// delivers RFC 7606 treat-as-withdraw extras (processValidatedMessage), so
// the forward cache finds it and eviction frees no pool slot. The follow-up
// carries the original policy decision: notifyOneMessage MUST NOT run ingress
// again on that generated body. It owes no further continuation, so the loop
// ends without giving ordinary received messages any bypass authority.
//
//nolint:unparam // keeps notifyMessageReceiverFrom signature stable for RFC-tagged test callers
func (r *Reactor) notifyMessageReceiver(peerAddr netip.Addr, msgType msgtype.MessageType, rawBytes []byte, wireUpdate *wireu.WireUpdate, ctxID bgpctx.ContextID, direction rpc.MessageDirection, buf BufHandle, meta map[string]any, sentSourcePeerStr string, sourceMessageID uint64) bool {
	return r.notifyMessageReceiverFrom(nil, nil, peerAddr, msgType, rawBytes, wireUpdate, ctxID, direction, buf, meta, sentSourcePeerStr, sourceMessageID)
}

// notifyMessageReceiverFrom retains an exact configured Peer when the Session
// factory supplies one. Legacy callers supply nil and remain unrecorded unless
// their original WireUpdate already carries a source receipt.
func (r *Reactor) notifyMessageReceiverFrom(originalPeer *Peer, captured *Session, peerAddr netip.Addr, msgType msgtype.MessageType, rawBytes []byte, wireUpdate *wireu.WireUpdate, ctxID bgpctx.ContextID, direction rpc.MessageDirection, buf BufHandle, meta map[string]any, sentSourcePeerStr string, sourceMessageID uint64) bool {
	r.observeBeforeImport(originalPeer, captured, msgType, direction, rawBytes, wireUpdate)
	var follow []ingressPolicyContinuation
	var sourceCtxID bgpctx.ContextID
	var sourceID source.SourceID
	var sourceReceipt, sourceOwner uint64
	if wireUpdate != nil {
		// Read before the call: the UPDATE's ownership may leave with it.
		sourceCtxID, sourceID = wireUpdate.SourceCtxID(), wireUpdate.SourceID()
		sourceReceipt, sourceOwner = wireUpdate.SourceReceipt(), wireUpdate.SourceOwner()
	}
	var kept bool
	defer func() {
		cause := recover()
		if cause == nil {
			return
		}
		if !kept {
			panic(cause)
		}
		// A successful primary already transferred the original receipt. A
		// later heap-backed continuation can fail independently; carry the
		// original ownership back to the reader without aborting that primary.
		if transferred, ok := cause.(transferredReadBufferPanic); ok {
			cause = transferred.cause
		}
		panic(transferredReadBufferPanic{cause: cause, buffer: buf})
	}()
	kept = r.notifyOneMessage(originalPeer, captured, peerAddr, msgType, rawBytes, wireUpdate, ctxID, direction, buf, meta, sentSourcePeerStr, sourceMessageID, ingressPolicyUndecided, 0, false, "", &follow)
	// One source decision yields at most two removal bodies, its surviving
	// output (plus any multi-prefix policy split groups, bounded by the
	// received UPDATE's prefix count), and any rs-client filtered retention.
	// Already-judged continuations cannot enqueue another policy run.
	for len(follow) > 0 {
		next := follow[0]
		follow[0] = ingressPolicyContinuation{}
		follow = follow[1:]
		var followUpdate *wireu.WireUpdate
		if next.ownsBody {
			followUpdate = wireu.NewOwnedWireUpdate(next.body, sourceCtxID)
		} else {
			followUpdate = wireu.NewWireUpdate(next.body, sourceCtxID)
		}
		followUpdate.SetSourceID(sourceID)
		followUpdate.SetSourceReceipt(sourceReceipt)
		followUpdate.SetSourceOwner(sourceOwner)
		buffer := next.buffer
		if buffer.Buf == nil {
			buffer = BufHandle{ID: noPoolBufID, Buf: next.body}
		}
		continuationKept := r.notifyOneMessage(originalPeer, captured, peerAddr, msgtype.TypeUPDATE, next.body, followUpdate, ctxID, direction,
			buffer, next.meta, "", 0, ingressPolicyAlreadyApplied, next.epoch, next.filtered, next.filterStep, &follow)
		if next.buffer.Buf != nil {
			kept = continuationKept // Only the effective replacement owns the original receipt buffer.
		}
	}
	return kept
}

// ingressPolicyDisposition keeps accepted-continuation authority inside the
// notification path. Only the owned follow-up of an accepted withdraw verdict
// has already run ingress; zero or any other value grants no bypass.
type ingressPolicyDisposition uint8

// ingressPolicyContinuation owns an already-admitted body and its original
// policy epoch. It is not a wire receipt and MUST NOT increment peer counters.
type ingressPolicyContinuation struct {
	body       []byte
	ownsBody   bool // GC-owned bytes, independent of any accompanying receipt.
	epoch      uint64
	meta       map[string]any
	buffer     BufHandle // Original receipt ownership transfers to the effective replacement once.
	filtered   bool      // RFC 7947 Section 2.1: deliver on update-filtered to Adj-RIB-In only.
	filterStep string    // Denying ingress step name when filtered is true.
}

const (
	ingressPolicyUnspecified ingressPolicyDisposition = iota
	ingressPolicyUndecided
	ingressPolicyAlreadyApplied
)

// retainDeniedIngress reports whether an ingress-denied UPDATE from src MUST be
// retained in Adj-RIB-In on the update-filtered rail (RFC 7947 Section 2.1).
func retainDeniedIngress(hasPeer bool, src filterapi.PeerFilterInfo) bool {
	return hasPeer && src.RSClient
}

// enqueueFilteredIngress queues the FIFO continuations an ingress denial owes,
// for every source peer, whichever step denied the UPDATE (loop detection, the
// import policy, a filter that failed closed):
//  1. Withdrawal(s) of every route the denied UPDATE names, on the ordinary
//     update rail, so the version the peer sent earlier for the same NLRI
//     leaves Adj-RIB-In, Loc-RIB and every recipient. The explicit
//     withdrawals of a mixed UPDATE ride the same body. For an NLRI the peer
//     never announced the withdrawal removes nothing.
//  2. When retain is true (a route-server client, retainDeniedIngress), the
//     original pre-policy UPDATE bytes on the distinct update-filtered rail
//     so Adj-RIB-In retains the denied UPDATE marked import-filtered.
//
// The withdrawals are built by buildWithdrawalPayloads, the conversion a
// filter's withdraw verdict uses (ingressChainWithdrawal), and are published
// as already-judged continuations: policy never runs on them again. When the
// conversion refuses the body (an unreadable layout, or a labeled family whose
// ADD-PATH framing srcCtx cannot answer, srcCtx being nil for a context id
// never registered), the explicit withdrawals the body carries are still
// published as they arrived (policyWithdrawals), because they are already in
// withdrawal framing and need no conversion. Only the announced routes are then
// lost to the withdrawal, and that is reported under
// codeIngressDenialNotWithdrawn, because their earlier version stays.
func enqueueFilteredIngress(originalBody []byte, srcCtx *bgpctx.EncodingContext, sourcePolicyEpoch uint64, filterStep string, retain bool, peerAddr netip.Addr, follow *[]ingressPolicyContinuation) {
	if len(originalBody) == 0 {
		return
	}
	buf := make([]byte, 2*(len(originalBody)+4))
	first, second := buf[:len(originalBody)+4], buf[len(originalBody)+4:]
	// RFC 4271 Section 9: "if the NLRI of the new route is identical to the one
	// the route currently has stored in the Adj-RIB-In, then the new route SHALL
	// replace the older route in the Adj-RIB-In, thus implicitly withdrawing the
	// older route from service."
	// The denied UPDATE is that new route: its denial keeps it out of Phase 2
	// (RFC 4271 Section 9.1.2), and the older route it replaced is withdrawn.
	firstN, secondN := buildWithdrawalPayloads(originalBody, first, second, srcCtx)
	if firstN > 0 {
		*follow = append(*follow, ingressPolicyContinuation{body: first[:firstN], ownsBody: true, epoch: sourcePolicyEpoch})
		if secondN > 0 {
			*follow = append(*follow, ingressPolicyContinuation{body: second[:secondN], ownsBody: true, epoch: sourcePolicyEpoch})
		}
	} else {
		enqueueExplicitWithdrawals(originalBody, sourcePolicyEpoch, filterStep, peerAddr, follow)
	}
	if !retain {
		return
	}
	// RFC 7947 Section 2.1: "A route server MUST accept all UPDATE messages
	// received from each of its clients for inclusion in its Adj-RIB-In."
	*follow = append(*follow, ingressPolicyContinuation{
		body:       bytes.Clone(originalBody),
		ownsBody:   true,
		epoch:      sourcePolicyEpoch,
		filtered:   true,
		filterStep: filterStep,
	})
}

// enqueueExplicitWithdrawals is enqueueFilteredIngress's answer for a denied
// body buildWithdrawalPayloads refused: it queues the withdrawals the body
// itself carries, its Withdrawn Routes and its MP_UNREACH_NLRI, and reports
// when the body also announced routes, which then stay at their earlier
// version. A body naming no route at all queues and reports nothing.
func enqueueExplicitWithdrawals(originalBody []byte, sourcePolicyEpoch uint64, filterStep string, peerAddr netip.Addr, follow *[]ingressPolicyContinuation) {
	// policyWithdrawals answers originalBody itself for a body that announces
	// nothing, a strictly shorter owned projection for a mixed one, and nil
	// for an unreadable body or one with announcements and no withdrawal.
	explicit := policyWithdrawals(originalBody)
	announces := explicit == nil || len(explicit) != len(originalBody)
	if explicit != nil {
		// withdrawalLayout answers false for a projection that names no route
		// (an MP_UNREACH_NLRI holding only its family), which withdraws nothing.
		if _, _, _, _, names := withdrawalLayout(explicit); names {
			if !announces {
				explicit = bytes.Clone(explicit) // it is the borrowed receive buffer
			}
			// RFC 4271 Section 9: "If the UPDATE message contains a non-empty
			// WITHDRAWN ROUTES field, the previously advertised routes, whose
			// destinations (expressed as IP prefixes) are contained in this
			// field, SHALL be removed from the Adj-RIB-In."
			*follow = append(*follow, ingressPolicyContinuation{body: explicit, ownsBody: true, epoch: sourcePolicyEpoch})
		}
	}
	if announces {
		reportIngressDenialNotWithdrawn(peerAddr, filterStep)
	}
}

// adoptIngressBody makes wu, the UPDATE an ingress step left of the received one,
// the message msg describes. wu takes the identity of the original receipt. step
// names the ingress step. A wu that does not parse is still published, with the
// error in msg.ParseError and no attributes, so every receiver can refuse it. The
// session judged the received UPDATE before the steps ran, so only the log line
// here tells the operator that a step left a body Ze cannot read.
func adoptIngressBody(msg *bgptypes.RawMessage, wu *wireu.WireUpdate, peerAddr netip.Addr, step string) {
	wu.SetMessageID(msg.MessageID)
	wu.SetSourceReceipt(msg.SourceReceipt)
	wu.SetSourceOwner(msg.SourceOwner)
	attrsWire, parseErr := wu.Attrs()
	msg.RawBytes = wu.Payload()
	msg.WireUpdate = wu
	msg.AttrsWire = attrsWire
	msg.ParseError = parseErr
	if parseErr != nil {
		sessionLogger().Warn("an import step changed a received UPDATE into one ze cannot read",
			"code", codeDoctorBGPFilterFailing, "fix", peerShowFix(peerAddr.String()),
			"peer", peerAddr, "step", step, "error", parseErr,
			"effect", "every plugin receives this UPDATE with the error, and the BGP RIB stores none of its routes")
	}
}

// notifyOneMessage is notifyMessageReceiver for one message. follow receives
// owned source removals and the effective replacement, or the second family of
// a whole-source withdrawal. The caller MUST pass
// ingressPolicyAlreadyApplied only for that accepted policy continuation:
// it uses the same cache and publication path without judging ingress twice.
func (r *Reactor) notifyOneMessage(originalPeer *Peer, captured *Session, peerAddr netip.Addr, msgType msgtype.MessageType, rawBytes []byte, wireUpdate *wireu.WireUpdate, ctxID bgpctx.ContextID, direction rpc.MessageDirection, buf BufHandle, meta map[string]any, sentSourcePeerStr string, sourceMessageID uint64, policyDisposition ingressPolicyDisposition, admissionEpoch uint64, filtered bool, filterStep string, follow *[]ingressPolicyContinuation) bool {
	r.mu.RLock()
	// The region below decodes the peer's UPDATE (IsEOR) and runs per-peer
	// hooks under the reactor-wide lock. A panic there unwinds to the read
	// task's boundary in Session.Run, and a read lock it left held would stall
	// every writer of r.mu and, behind that writer, every peer's read path. The
	// deferred release runs only when the unwind passes it (lock audit A-1).
	reactorLockHeld := true
	defer func() {
		if reactorLockHeld {
			r.mu.RUnlock()
		}
	}()
	receiver := r.messageReceiver
	peer, hasPeer := originalPeer, originalPeer != nil
	if !hasPeer {
		peer, hasPeer = r.findPeerByAddr(peerAddr)
	}
	// Capture before any ingress policy evaluation. A delayed filter result must
	// never acquire the epoch current when caching or publishing finally finishes.
	sourcePolicyEpoch := admissionEpoch
	if policyDisposition != ingressPolicyAlreadyApplied {
		if hasPeer && direction == rpc.DirectionReceived && msgType == msgtype.TypeUPDATE {
			sourcePolicyEpoch = peer.sourcePolicyEpoch.Load()
		}
	}

	// Build PeerInfo while holding lock to avoid race on state
	var peerInfo plugin.PeerInfo
	// peerAS is 0 until a dynamic peer's OPEN is negotiated; peerInfo carries
	// it as rpc.RemoteAS, which names that state. A received UPDATE, the only
	// reader below, arrives in Established, where it is always resolved.
	var peerAS uint32
	// llgrAdvertised is read from the session only on the received direction,
	// which runs on that session's read goroutine, after negotiateWith stored
	// localLLGR; the atomic load takes no session lock.
	var llgrAdvertised bool
	var endOfRIB bool
	var eorChecked bool
	var deliverChan chan deliveryItem
	if hasPeer {
		s := peer.Settings()
		peer.mu.RLock()
		session := peer.session
		deliverChan = peer.deliverChan
		peer.mu.RUnlock()
		if captured != nil {
			session = captured
		}
		// PeerAS via the guarded accessor: the sent direction runs on forward-pool /
		// timer / plugin-RPC goroutines, which can race a dynamic peer's establishment
		// write of PeerAS. (On the received direction this is the peer's own read
		// goroutine, where the accessor is merely redundant, not wrong.)
		//
		// A dynamic peer's settings learn its AS only at Established, while the
		// session's negotiation resolved it from the peer's OPEN in OpenConfirm, so
		// the KEEPALIVEs exchanged in between name the negotiated AS rather than 0,
		// and never the AS the settings still hold of the session before (peerASOn).
		//
		// The atomic and not Session.Negotiated: this runs under r.mu, and on the
		// sent direction under the session's writeMu, so it waits for no s.mu.
		peerAS = peer.peerASOn(session)
		if peerAS == 0 && session != nil {
			peerAS = session.negotiatedPeerASNoWait()
		}
		peerInfo = plugin.PeerInfo{
			NetworkInstance: canonicalInstance(s.NetworkInstance),
			PeerOwner:       peer.sourceOwner,
			ConnectionID:    connectionIDOf(captured),
			Address:         s.Address,
			LocalAddress:    s.LocalAddress,
			AddressStr:      peer.addrString,
			LocalAddressStr: peer.localAddrString,
			Name:            s.Name,
			GroupName:       s.GroupName,
			LocalAS:         s.LocalAS,
			PeerAS:          rpc.RemoteASOf(peerAS),
			RouterID:        s.RouterID,
			// The peer's own BGP Identifier, which RouterID above is NOT: that
			// one is this speaker's. RFC 4271 Section 9.1.2.2 step f) compares
			// this one, and it reaches best-path selection only through the
			// UPDATE events built here (rib.peerMetadata.RemoteRouterID).
			// An atomic load, so it is safe on every goroutine this runs on.
			RemoteRouterID:       peer.RemoteRouterID(),
			State:                peer.State().PluginState(),
			IsIBGP:               s.isIBGPWith(peerAS),
			RSClient:             s.RSClient,
			RouteReflectorClient: s.RouteReflectorClient,
		}
		if direction == rpc.DirectionSent {
			if msgType == msgtype.TypeUPDATE {
				if captured != nil {
					peerInfo.DestinationSession = captured.initialReplay.Load()
				}
			}
		}
		if msgType == msgtype.TypeROUTEREFRESH {
			if direction == rpc.DirectionReceived {
				peerInfo.DestinationSession, peerInfo.SelectedOwner, peerInfo.RIBFromDisable, peerInfo.RIBToDisable = peer.selectedDestinationStateForSession(captured)
			}
		}
		if session != nil {
			if direction == rpc.DirectionReceived {
				llgrAdvertised = session.localLLGR.Load()
			}
			if endpoints := session.transport.Load(); endpoints != nil {
				if endpoints.local.IsValid() {
					peerInfo.LocalAddress = endpoints.local
					peerInfo.LocalAddressStr = endpoints.localString
				}
				peerInfo.LocalPort = endpoints.localPort
				peerInfo.RemotePort = endpoints.remotePort
			}
		}
		// Increment per-peer counters (lock-free atomics).
		// Engine counts updates, keepalives, and EOR. NLRI-level counters
		// (announce vs withdraw per prefix) belong in the RIB plugin.
		if direction == rpc.DirectionReceived {
			if policyDisposition != ingressPolicyAlreadyApplied {
				// Only received UPDATE and KEEPALIVE messages contribute to these counters.
				//exhaustive:ignore
				switch msgType {
				case msgtype.TypeUPDATE:
					peer.incrUpdatesReceived()
					// Additionally count EOR as a subset of updates.
					if wireUpdate != nil {
						eorFamily, isEOR := wireUpdate.IsEOR()
						endOfRIB = isEOR
						eorChecked = true
						if isEOR {
							peer.incrEORReceived()
							// RFC 4724 Section 4.1 defers the initial routing
							// update until the End-of-RIB marker has arrived from
							// every peer it waits for. The reactor decodes the
							// inbound marker here, beside the peer's own EOR
							// counter, so the startup convergence hold learns about
							// it from that decode rather than keeping one of its own
							// (update_delay.go). The plugin server decodes the
							// marker again for its `eor` event (server/events.go,
							// onMessageReceived and onMessageBatchReceived); that
							// path feeds subscribers and never reaches the hold.
							//
							// It is the ONLY production caller. Without it the hold
							// releases on establish-wait or max-delay alone and can
							// never converge, and no unit test sees that: they call
							// Peer.updateDelayEndOfRIB directly.
							peer.updateDelayEndOfRIB(eorFamily)
							// RFC 4724 Section 4.2: the marker removes the stale
							// routes of its family, and their held generations.
							peer.typedNLRIHeld.endOfRIB(eorFamily)
							// Cancel EOR timeout warning (AC-11).
							if peer.health != nil {
								peer.health.onEORReceived()
							}
							// Notify weight tracker: may transition pre-EOR to
							// post-EOR when all family EORs received, shrinking
							// pool allocation (AC-28).
							if r.fwdWeights != nil {
								r.fwdWeights.PeerEORReceived(peer.peerAddrLabel())
							}
						}
					}
				case msgtype.TypeKEEPALIVE:
					peer.incrKeepalivesReceived()
				}
			}
		} else {
			// Only sent UPDATE and KEEPALIVE messages contribute to these counters.
			//exhaustive:ignore
			switch msgType {
			case msgtype.TypeUPDATE:
				peer.incrUpdatesSent()
				// EOR sent is counted at BuildEOR call sites via incrEORSent()
				// because wireUpdate is nil for sent messages.
			case msgtype.TypeKEEPALIVE:
				peer.incrKeepalivesSent()
			}
		}
	} else {
		peerInfo = plugin.PeerInfo{Address: peerAddr, AddressStr: peerAddr.String()}
	}

	reactorLockHeld = false
	r.mu.RUnlock()

	// Sent UPDATEs reuse the exact writer-owned receipt; received messages and
	// control messages allocate their own identity here.
	var messageID uint64
	if direction == rpc.DirectionSent && msgType == msgtype.TypeUPDATE && wireUpdate != nil {
		messageID = wireUpdate.MessageID()
	} else {
		messageID = nextMsgID()
	}
	if receiver == nil {
		return false
	}
	if direction == rpc.DirectionSent {
		if r.skipSentDelivery(receiver, msgType, filtered, peerInfo.NetworkInstance, peerInfo.AddressStr, peerInfo.Name) {
			if msgType == msgtype.TypeUPDATE && !filtered && r.eventBus != nil {
				addrStr := peerInfo.AddressStr
				if addrStr == "" {
					addrStr = peerAddr.String()
				}
				r.emitUpdateNotificationEvent(addrStr, direction.String())
			}
			return false
		}
	}
	timestamp := r.clock.Now()

	var msg bgptypes.RawMessage
	var kept bool
	defer func() {
		cause := recover()
		if cause == nil {
			return
		}
		if kept {
			r.recentUpdates.abortPublication(messageID)
			// Ownership already left the read call. Its deferred finalizer
			// needs that result even though this callback cannot return it.
			panic(transferredReadBufferPanic{cause: cause, buffer: buf})
		}
		panic(cause)
	}()

	// Zero-copy path for received UPDATE messages
	if wireUpdate != nil && direction == rpc.DirectionReceived {
		// Set messageID on WireUpdate (single source of truth for UPDATEs)
		wireUpdate.SetMessageID(messageID)
		r.invalidateAIGPReceived(peerAddr, wireUpdate)

		// Derive AttrsWire for the observation callback. The session validates
		// received UPDATEs before handing their ownership to this callback;
		// retain any later parse failure in the message the reader receives.
		attrsWire, parseErr := wireUpdate.Attrs()

		// RawMessage uses zero-copy for synchronous callback processing
		msg = bgptypes.RawMessage{
			Type:               msgType,
			RawBytes:           wireUpdate.Payload(), // Zero-copy: valid during callback
			Timestamp:          timestamp,
			Direction:          direction,
			MessageID:          messageID,
			SourcePolicyEpoch:  sourcePolicyEpoch,
			SourceReceipt:      wireUpdate.SourceReceipt(),
			SourceOwner:        wireUpdate.SourceOwner(),
			SourceConnectionID: connectionIDOf(captured),
			WireUpdate:         wireUpdate,
			AttrsWire:          attrsWire, // Derived from WireUpdate
			Filtered:           filtered,
			FilterStep:         filterStep,
		}
		if parseErr != nil {
			msg.ParseError = parseErr
			sessionLogger().Debug("WireUpdate.Attrs error", "peer", peerAddr, "error", parseErr)
		}
	} else {
		var origin *wireu.SentOrigin
		if wireUpdate != nil {
			origin = wireUpdate.SentOrigin()
		}
		// Non-UPDATE or sent messages: copy bytes for async processing safety.
		// When the stop-drain rewrite changed the wire body, copy the wire
		// bytes and the non-MP undrained attribute block U into one allocation.
		var rawCopy, undrainedCopy []byte
		if origin != nil && len(origin.UndrainedAttrs) > 0 {
			undrainedLen := nonMPAttrsLen(origin.UndrainedAttrs)
			combined := make([]byte, len(rawBytes)+undrainedLen)
			copy(combined, rawBytes)
			rawCopy = combined[:len(rawBytes):len(rawBytes)]
			if undrainedLen > 0 {
				copyNonMPAttrs(combined[len(rawBytes):], origin.UndrainedAttrs)
				undrainedCopy = combined[len(rawBytes):]
			}
		} else {
			rawCopy = make([]byte, len(rawBytes))
			copy(rawCopy, rawBytes)
		}

		// Source peer for ribOut stale-scoping on sent forward-pool writes. The value
		// is captured at the sender's write site inside its writeMu critical section
		// (session_write.go) and arrives as the sentSourcePeerStr argument. This
		// replaces an unlocked double-read of peer.session here, which raced the peer
		// run goroutine that nils/replaces peer.session under peer.mu (non-nil-then-nil
		// panic, or reading a reconnected session's writeMu-guarded field without its
		// writeMu). "" for received and non-forward sends.
		msg = bgptypes.RawMessage{
			Type:            msgType,
			RawBytes:        rawCopy,
			UndrainedAttrs:  undrainedCopy,
			Timestamp:       timestamp,
			Direction:       direction,
			MessageID:       messageID,
			Meta:            meta,
			SourcePeerStr:   sentSourcePeerStr,
			SourceMessageID: sourceMessageID,
		}
		if wireUpdate != nil {
			msg.SourceID = uint32(wireUpdate.SourceID())
			if origin != nil {
				msg.SourceOwner = origin.SourceOwner
				msg.SourcePolicyEpoch = origin.SourcePolicyEpoch
				msg.SourceReceipt = origin.SourceReceipt
				msg.SourceConnectionID = origin.SourceConnectionID
				msg.SourceLocal = origin.Local
				msg.ConfigStatic = origin.ConfigStatic
				msg.NextHopSelf = origin.NextHopSelf
				msg.Selected = origin.Selected
				msg.DirectOrigin = origin.DirectOrigin
				msg.SentPathSources = origin.Paths
				msg.ReplayTransition = origin.ReplayTransition
				msg.ReplayPriorReceipt = origin.ReplayPriorReceipt
			}
		}

		// For sent UPDATE messages, create WireUpdate + AttrsWire from body.
		// WireUpdate is needed by structured handlers (e.g., RIB plugin's
		// handleSentStructured) to extract NLRIs via wu.NLRI()/MPReach().
		// AttrsWire is needed to extract path attributes for ribOut storage.
		if msgType == msgtype.TypeUPDATE && len(rawCopy) >= 4 {
			wu := wireu.NewOwnedWireUpdate(rawCopy, ctxID)
			wu.SetMessageID(messageID)
			msg.WireUpdate = wu
			if aw, parseErr := wu.Attrs(); parseErr == nil {
				msg.AttrsWire = aw
			}
			msg.PrePolicy = sentPrePolicyInput(origin, wu, peerInfo.NetworkInstance, peerAddr)
		}
	}

	// Unified ingress filter pass: ONE stage-ordered pipeline over the engine's
	// loop-detection step and the reactor-bound per-peer policy chain
	// (FilterStagePeerChain, which sorts LAST and runs every plugin filter as a
	// member). The cross-system order is a declared Stage, not code position. Only for received UPDATEs, and never
	// for an End-of-RIB marker.
	//
	// RFC 4724 Section 2: "An UPDATE message with no reachable Network Layer
	// Reachability Information (NLRI) and empty withdrawn NLRI is specified as
	// the End-of-RIB marker that can be used by a BGP speaker to indicate to its
	// peer the completion of the initial routing update after the session is
	// established." The marker carries no route for a filter to judge: judged,
	// an import member that rejects or fails closed would drop it, and the
	// plugins attached to the peer would never see its initial update complete.
	//
	// Guard on DirectionReceived (and reuse the result already computed above
	// when hasPeer is true): sent UPDATEs pass the writer's payload-less
	// sentReceipt, which MUST NOT be parsed.
	if !eorChecked && policyDisposition != ingressPolicyAlreadyApplied && direction == rpc.DirectionReceived && wireUpdate != nil {
		_, endOfRIB = wireUpdate.IsEOR()
	}
	var routeMeta map[string]any
	if policyDisposition == ingressPolicyAlreadyApplied {
		routeMeta = meta
		msg.Meta = meta
	}
	// partialDeniedIngress is the denied subset of one partial accept: body is
	// the pre-policy UPDATE of the refused routes alone (deniedPayload), retain
	// whether the source is a route-server client (retainDeniedIngress).
	type partialDeniedIngress struct {
		body   []byte
		step   string
		retain bool
	}
	var partialDenied []partialDeniedIngress
	var policyRemovals [][]byte
	var extraAccepted [][]byte
	// receivedBody is the UPDATE before any ingress step edited it.
	var receivedBody []byte
	if direction == rpc.DirectionReceived && wireUpdate != nil {
		receivedBody = wireUpdate.Payload()
	}
	if policyDisposition != ingressPolicyAlreadyApplied && direction == rpc.DirectionReceived && wireUpdate != nil && !endOfRIB && len(r.orderedIngressSteps) > 0 {
		src := filterapi.PeerFilterInfo{
			Address:  peerAddr,
			PeerAS:   peerAS,
			LocalAS:  peerInfo.LocalAS,
			RouterID: peerInfo.RouterID,
			// RFC 9494 Section 4.3: the LLGR_STALE step binds only a speaker that
			// advertised the capability on this session.
			LLGRAdvertised: llgrAdvertised,
		}
		if hasPeer {
			src.NetworkInstance = canonicalInstance(peer.settings.NetworkInstance)
			src.PeerOwner = peer.sourceOwner
			src.ConnectionID = connectionIDOf(captured)
			src.Name = peer.settings.Name
			src.GroupName = peer.settings.GroupName
			src.AllowOwnAS = peer.settings.LoopAllowOwnAS
			src.ClusterID = peer.settings.LoopClusterID
			src.LoopDisabled = peer.settings.LoopDisabled
			// The source's rs-client setting, and the ASN the route server acts
			// on for it: the RFC 7454 Section 11 scrub keeps a route-server
			// client's control communities, which the forward rails read from
			// the payload this pass produces. The ASN is the one those rails
			// match on (reactorForwardRSSection's rsLocalAS,
			// forwardUpdateSection's srcInfo.globalLocalAS), never the
			// session's possibly overridden LocalAS.
			src.RSClient = peer.settings.RSClient
			if peer.settings.RSClient {
				src.RouteServerAS = peer.settings.GlobalLocalAS
			}
			// The one IBGP rule (PeerSettings.IsIBGP), which an RFC 7705
			// migration session needs; PeerAS == LocalAS gets it wrong. The
			// guarded accessor, as for PeerAS above.
			src.IsIBGP = peer.IsIBGP()
		}
		// ASN4 describes the PAYLOAD the filters are about to parse, so it is
		// read from that payload's own encoding context and not from the
		// negotiated capability. The ingest reconciliation rewrites a
		// mixed-width UPDATE into four-octet truth and relabels it
		// (collapseASPathFamily, session_read.go), so the session and the bytes
		// disagree on width for exactly the peers this matters for. Its one
		// reader is LoopIngress (filter/loop.go), which iterates AS_PATH at this
		// width; reading the session there would make it compare ze's own AS
		// against a path it decoded at the wrong stride.
		//
		// A payload with no registered context leaves the field as it was: the
		// width is unknown rather than four-octet, and nothing here invents one.
		if srcCtx := bgpctx.Registry.Get(wireUpdate.SourceCtxID()); srcCtx != nil {
			src.ASN4 = srcCtx.ASN4()
		}
		originalBody := wireUpdate.Payload()
		payload := originalBody
		var ingressMeta map[string]any
		for i := range r.orderedIngressSteps {
			step := &r.orderedIngressSteps[i]
			var res ingressStepResult
			if step.policyChain {
				// The per-peer chain runs last, on the (possibly
				// engine-step-modified) payload. No-op accept when the peer has no
				// import filters or no API server (hot-path gate inside).
				// It shares the pass's metadata map, so a member's metadata
				// set reaches the received event (policyview.SetMetadata).
				res = r.runIngressPolicyChainMeta(peer, peerAddr, &src, &ingressMeta, wireUpdate, payload)
			} else {
				if ingressMeta == nil {
					ingressMeta = make(map[string]any, 2)
				}
				accept, modifiedPayload, panicked := safeIngressFilter(step.inproc, src, payload, ingressMeta)
				if panicked && hasPeer {
					peer.recordRefusal(filterMemberFailed, refusalUnits(payload, wireUpdate.SourceCtxID()),
						refusalDetail{subject: step.name, direction: directionImport, outcome: refusalOutcomeReject, wholeChain: true})
				}
				res = ingressStepResult{accept: accept, modifiedPayload: modifiedPayload}
			}
			// Honor a policy teardown request (e.g. filter_family tear-down):
			// queue a NOTIFICATION + session close for the session read loop to
			// run after this callback (session_read.go), and drop the route.
			// AC-5 verified-benign unlocked peer.session read: peer.session is the
			// session whose read goroutine invoked us — the same goroutine that writes
			// p.session under p.mu (peer_run.go), so program order gives happens-before
			// and no lock is needed (received path only).
			if res.teardown {
				if hasPeer && peer.session != nil {
					code := message.NotifyErrorCode(res.notifyCode)
					subcode := res.notifySubcode
					if res.notifyCode == 0 {
						code = message.NotifyCease
						subcode = message.NotifyCeaseConnectionRejected
					}
					peer.session.requestPolicyTeardown(code, subcode)
				}
				return false
			}
			if !res.accept {
				// Every non-teardown denial passes here: the loop step, an import
				// policy reject (a mixed UPDATE included, ingressPolicyDenial), a
				// filter that failed closed. The denied UPDATE is not cached or
				// dispatched; the withdrawal of every route it names is.
				// RFC 4271 Section 9 (enqueueFilteredIngress). RFC 7947 Section 2.1
				// binds route servers, so pre-policy retention follows the
				// rs-client role rather than every peer.
				enqueueFilteredIngress(originalBody, bgpctx.Registry.Get(wireUpdate.SourceCtxID()), sourcePolicyEpoch, step.name,
					retainDeniedIngress(hasPeer, src), peerAddr, follow)
				return false
			}
			if res.modifiedPayload != nil {
				payload = res.modifiedPayload
				// The policy chain's encoder and filter transports hand over
				// owned bodies. Engine steps have the general borrow contract.
				sourceID := wireUpdate.SourceID()
				sourceCtx := wireUpdate.SourceCtxID()
				if res.ownsModifiedBody {
					wireUpdate = wireu.NewOwnedWireUpdate(payload, sourceCtx)
				} else {
					wireUpdate = wireu.NewWireUpdate(payload, sourceCtx)
				}
				wireUpdate.SetSourceID(sourceID)
				adoptIngressBody(&msg, wireUpdate, peerAddr, step.name)
			}
			if len(res.extraPayloads) > 0 {
				extraAccepted = append(extraAccepted, res.extraPayloads...)
			}
			if res.deniedPayload != nil {
				// Partial-accept policy rewrite (e.g. a prefix-list dropping a
				// subset of prefixes from a multi-NLRI UPDATE): after the
				// accepted subset and any source removals, the refused routes
				// are withdrawn for every source peer, because each replaced the
				// version the peer sent earlier (RFC 4271 Section 9,
				// enqueueFilteredIngress). A route-server client's refused
				// routes are also retained on update-filtered (RFC 7947
				// Section 2.1).
				partialDenied = append(partialDenied, partialDeniedIngress{body: res.deniedPayload, step: step.name,
					retain: retainDeniedIngress(hasPeer, src)})
			}
			if res.followWithdrawal != nil {
				*follow = append(*follow, ingressPolicyContinuation{body: res.followWithdrawal, ownsBody: true, epoch: sourcePolicyEpoch})
			}
			if len(res.removals) > 0 {
				policyRemovals = res.removals
			}
		}
		if len(ingressMeta) > 0 {
			routeMeta = ingressMeta
			// The received event carries what the ingress steps decided, so an
			// in-process consumer reads it with no second scan: the RIB stores a
			// received LLGR_STALE route least preferred from meta["stale"]
			// (RFC 9494 Section 4.3).
			msg.Meta = routeMeta
		}
	}
	// nothingAccepted says the check below left no route in wireUpdate.
	nothingAccepted := false
	if policyDisposition != ingressPolicyAlreadyApplied && receivedBody != nil && captured != nil && captured.judgesLinkLocalNextHops() {
		// RFC 4271 Section 9.1.2, draft-ietf-idr-linklocal-capability Section 4
		// (offLinkLinkLocalNextHop). This runs on what the import policy
		// accepted, because an import filter may set a next hop Ze resolves, and
		// before anything caches or delivers it. Each accepted body passes here
		// once: the main one, and the groups a policy split it into.
		retain := hasPeer && peer.settings.RSClient
		if keep, refused, found := captured.refuseOffLinkRoutes(receivedBody, wireUpdate); found {
			partialDenied = append(partialDenied, partialDeniedIngress{body: refused, step: offLinkNextHopStep, retain: retain})
			if hasPeer {
				peer.recordOffLinkRefusal(refused, wireUpdate.SourceCtxID())
			}
			if keep == nil {
				nothingAccepted = true
			} else {
				sourceID := wireUpdate.SourceID()
				wireUpdate = wireu.NewOwnedWireUpdate(keep, wireUpdate.SourceCtxID())
				wireUpdate.SetSourceID(sourceID)
				adoptIngressBody(&msg, wireUpdate, peerAddr, offLinkNextHopStep)
			}
		}
		accepted := extraAccepted[:0]
		for _, body := range extraAccepted {
			keep, refused, found := captured.refuseOffLinkRoutes(receivedBody, wireu.NewWireUpdate(body, wireUpdate.SourceCtxID()))
			if !found {
				accepted = append(accepted, body)
				continue
			}
			partialDenied = append(partialDenied, partialDeniedIngress{body: refused, step: offLinkNextHopStep, retain: retain})
			if hasPeer {
				peer.recordOffLinkRefusal(refused, wireUpdate.SourceCtxID())
			}
			if keep != nil {
				accepted = append(accepted, keep)
			}
		}
		extraAccepted = accepted
	}
	if len(policyRemovals) > 0 {
		// RFC 4271 Section 9.1.3. Publish source removals before the useful
		// replacement or EOR. Each receives a fresh monotonic message ID;
		// the original borrowed buffer has not entered the cache and stays
		// with its caller. The replacement and removals own their bytes.
		for _, body := range policyRemovals {
			*follow = append(*follow, ingressPolicyContinuation{body: body, ownsBody: true, epoch: sourcePolicyEpoch, meta: routeMeta})
		}
		if !nothingAccepted {
			*follow = append(*follow, ingressPolicyContinuation{
				body: wireUpdate.Payload(), ownsBody: wireUpdate.OwnsPayload(),
				epoch: sourcePolicyEpoch, meta: routeMeta, buffer: buf,
			})
		}
		for _, body := range extraAccepted {
			*follow = append(*follow, ingressPolicyContinuation{body: body, ownsBody: true, epoch: sourcePolicyEpoch, meta: routeMeta})
		}
		for _, denied := range partialDenied {
			// RFC 4271 Section 9 (enqueueFilteredIngress).
			enqueueFilteredIngress(denied.body, bgpctx.Registry.Get(wireUpdate.SourceCtxID()), sourcePolicyEpoch, denied.step, denied.retain, peerAddr, follow)
		}
		return false
	}
	for _, body := range extraAccepted {
		*follow = append(*follow, ingressPolicyContinuation{body: body, ownsBody: true, epoch: sourcePolicyEpoch, meta: routeMeta})
	}
	for _, denied := range partialDenied {
		// RFC 4271 Section 9 (enqueueFilteredIngress).
		enqueueFilteredIngress(denied.body, bgpctx.Registry.Get(wireUpdate.SourceCtxID()), sourcePolicyEpoch, denied.step, denied.retain, peerAddr, follow)
	}
	if nothingAccepted {
		return false
	}
	if !filtered && direction == rpc.DirectionReceived && wireUpdate != nil {
		r.retainAIGPReceived(peerAddr, wireUpdate, routeMeta, sourcePolicyEpoch)
	}

	// Source peer identity for ribOut stale-scoping.
	// Stored as typed field on ReceivedUpdate (SourcePeerStr) instead of
	// allocating a map per UPDATE. The forward path threads it into
	// fwdItem.sourcePeerStr for sent event callbacks.
	var sourcePeerStr string
	if direction == rpc.DirectionReceived {
		if hasPeer {
			sourcePeerStr = peer.addrString
		} else {
			sourcePeerStr = peerAddr.String()
		}
	}

	// Cache BEFORE event delivery (only accepted received UPDATEs).
	// Filtered UPDATEs are retained in Adj-RIB-In only and never cached for forwarding.
	if !filtered && direction == rpc.DirectionReceived && wireUpdate != nil && buf.Buf != nil {
		ru := &ReceivedUpdate{
			WireUpdate:        wireUpdate,
			poolBuf:           buf, // Cache owns buf
			SourcePeerIP:      peerAddr,
			SourcePeerStr:     sourcePeerStr,
			ReceivedAt:        timestamp,
			Meta:              routeMeta,
			SourcePolicyEpoch: sourcePolicyEpoch,
			SourceReceipt:     msg.SourceReceipt,
			SourceOwner:       msg.SourceOwner,
		}
		if hasPeer {
			ru.receivedPeer = peer
			ru.receivedGeneration = peer.forwardGeneration.Load()
			sourceUsesCachedForward(peer, wireUpdate)
		}
		r.recentUpdates.Add(ru)
		msg.CacheDelivery = r.recentUpdates
		kept = true // Cache always accepts
	}

	// Bus notification for cross-component consumers.
	// Skip map allocation entirely when no bus is configured.
	// (bgp, update) lightweight notification on the EventBus. Cross-component
	// consumers that just want to know an UPDATE arrived (without the wire
	// payload) subscribe here. Plugins that need the full UPDATE go through
	// the EventDispatcher delivery path instead.
	if msgType == msgtype.TypeUPDATE && !filtered && r.eventBus != nil {
		// Use cached addrString when available to avoid per-message String() allocation.
		var addrStr string
		if hasPeer {
			addrStr = peer.addrString
		} else {
			addrStr = peerAddr.String()
		}
		r.emitUpdateNotificationEvent(addrStr, direction.String())
	}

	// Sent messages: synchronous delivery, no async channel.
	if direction == rpc.DirectionSent {
		if r.eventDispatcher != nil && receiver == r.eventDispatcher {
			// Direct call on the concrete *bgpserver.EventDispatcher avoids the
			// interface-call heap escape of PeerInfo; SentObservation stays scoped
			// to this sent branch because we return immediately.
			if originalPeer != nil && msgType == msgtype.TypeUPDATE {
				peerInfo.SentObservation = originalPeer
			}
			r.eventDispatcher.OnMessageSent(&peerInfo, msg)
			return kept
		}
		// Give a custom/mock MessageReceiver its own copy so the queued path's
		// value does not escape through this interface call.
		callbackPeer := peerInfo
		if originalPeer != nil && msgType == msgtype.TypeUPDATE {
			callbackPeer.SentObservation = originalPeer
		}
		receiver.OnMessageSent(&callbackPeer, msg)
		return kept
	}
	var publication *receivePublication
	if hasPeer && msgType == msgtype.TypeUPDATE {
		publication = peer.acceptedReceive(messageID)
		defer func() {
			if publication != nil {
				publication.fail()
			}
		}()
	}

	// Reactor RS fast path: forward UPDATE directly from the session read
	// goroutine, bypassing the delivery goroutine and plugin dispatch chain.
	// Runs after cache Add (buffer lifetime via cache entry) and before
	// deliverChan enqueue (plugins still get fire-and-forget delivery).
	// Activate is NOT called here -- the delivery goroutine calls it after
	// OnMessageBatchReceived returns the cache consumer count.
	//
	// r.rsForwardingEnabled is defense-in-depth. rs-fast-path/rs-client are
	// plugin-owned YANG leaves, so with the rs plugin absent they are rejected at
	// config load and peer.settings.RSFastPath can never become true. The cached
	// capability bool (set once in New from the filterapi seam the rs plugin
	// activates) makes the fast path inert even if that field were somehow set
	// without the plugin, keeping the "delete the plugin, RS forwarding vanishes"
	// invariant enforced at this gate and not only by the schema. The
	// peer_forward_facts RSClient AS-path-skip reader stays schema-gated only,
	// which suffices because it is unreachable without the plugin-owned config.
	if kept && hasPeer && r.rsForwardingEnabled && peer.settings.RSFastPath && msgType == msgtype.TypeUPDATE {
		// ReactorForwarded claims that this rail decided for a peer and handed it
		// a message, the withdrawal of a refused route included, and bgp-rs
		// believes it: with
		// the flag set and no FastPathSkipped it takes `default: releaseCache`
		// (rs/server_withdrawal.go) and forwards to nobody. So set it ONLY when
		// this rail actually dispatched to someone, and say something on every
		// path that declines -- a guard that neither denies nor speaks does not
		// exist (ai/rules/evidence.md). Both branches below used to be
		// silent, which is why a rail switch was invisible in the logs.
		update, ok := r.recentUpdates.Get(messageID)
		facts := peer.forwardFacts()
		switch {
		case facts == nil:
			fwdLogger().Debug("rs fast path declined: the source has no forwarding snapshot",
				"id", messageID, "peer", peer.addrString)
		case !facts.rsRelayReceive:
			// The fast path forwards in place of the route server's cached
			// forward, and that forward relays only what the route server
			// receives. A source whose attach block feeds no RelaysOnRSFastPath
			// process its UPDATEs is relayed by nobody on the cached rail, so it
			// is relayed by nobody here either; the flag stays clear and the
			// cache entry is released by the delivery count. It says nothing
			// per UPDATE: reportRSRelayGrants warned once, with the fix, when
			// the snapshot was built without the grant.
		case !ok:
			// The entry was Add()ed a few lines above, so a miss means it was
			// evicted under concurrent load. bgp-rs still delivers via
			// ForwardCached -> forwardUpdateCore, which applies the same egress
			// policy, so this is a performance fallback and not a delivery gap.
			reportCacheFallback(peer.addrString, messageID)
			fwdLogger().Warn("rs fast path declined: update evicted from cache before forwarding", "code", codeDoctorBGPCachePressure, "fix", fixCachePressure,
				"id", messageID, "peer", peer.addrString)
		default:
			skipped, dispatched := reactorForwardRS(r, update, messageID, peerAddr, peer)
			if dispatched == 0 && len(skipped) == 0 {
				// Matched no destination at all. Leaving the flag clear hands the
				// UPDATE to bgp-rs's own target selection, which releases the
				// cache itself when it likewise finds no target. Claiming
				// "forwarded" here is what turned "no eligible peer yet" into a
				// silently dropped UPDATE.
				fwdLogger().Debug("rs fast path matched no destination; deferring to the rs plugin",
					"id", messageID, "peer", peer.addrString)
				break
			}
			msg.ReactorForwarded = true
			if len(skipped) > 0 {
				msg.FastPathSkipped = skipped
			}
		}
	}

	if hasPeer && msgType == msgtype.TypeUPDATE {
		peer.sessionEndHooks.Load().runBeforeHandOff()
	}

	// Received UPDATE with per-peer delivery channel: enqueue for async delivery.
	// The delivery goroutine (started by Peer.runOnce) drains a batch and calls
	// OnMessageBatchReceived + Activate per message. This decouples the TCP read
	// goroutine from plugin processing.
	// Non-UPDATE messages (OPEN, KEEPALIVE, NOTIFICATION) stay synchronous
	// because they are infrequent and FSM-critical.
	if hasPeer && deliverChan != nil && msgType == msgtype.TypeUPDATE {
		select {
		case deliverChan <- deliveryItem{peerInfo: peerInfo, msg: msg}:
			publication = nil // The delivery worker owns completion.
		case <-publication.done:
			reportMissedPeerEvent(peer.addrString, "The receive worker ended before plugins received UPDATE "+textbuf.StringUint(messageID)+".")
			fwdLogger().Error("received UPDATE publication failed", "code", bgpserver.CodeDoctorBGPPluginEventsUndelivered, "fix", bgpserver.PluginEventsUndeliveredFix, "peer", peerAddr, "message-id", messageID)
			if kept {
				r.recentUpdates.abortPublication(messageID)
			}
		}
		return kept
	}

	// A terminal received event must not overtake earlier accepted UPDATEs,
	// including policy continuations. KEEPALIVE remains outside this wait so
	// publication cannot delay its HoldTimer restart. A failed wait skips only
	// this observer event: the session must still handle the NOTIFICATION.
	if hasPeer {
		if deliverChan != nil {
			if msgType == msgtype.TypeNOTIFICATION {
				if err := peer.receiveCut().wait(peer.ctx); err != nil {
					reportReceivedNotificationSkipped(peer.ctx, peer.addrString, err)
					return kept
				}
			}
		}
	}

	// Give the synchronous fallback its own addressable copy too.
	callbackPeer := peerInfo
	consumerCount := receiver.OnMessageReceived(&callbackPeer, msg)
	if publication != nil {
		publication.complete(messageID)
		publication = nil
	}
	if kept {
		r.recentUpdates.Activate(messageID, consumerCount)
	}

	return kept
}
