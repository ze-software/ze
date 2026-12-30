// Design: docs/architecture/route-selection.md -- source-bound metric re-advertisement
// RFC: standards/rfc/short/rfc7311.md -- Section 3.4.3
package reactor

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"net/netip"
	"sync"

	"github.com/ze-software/ze/internal/component/bgp/fsm"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/component/plugin"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/bgp/nlri/nlrisplit"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/rib/igpcost"
	"github.com/ze-software/ze/internal/core/rib/locrib"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

type aigpNLRI struct {
	family family.Family
	key    string
	pathID uint32
}

type aigpSourceKey struct {
	peer   netip.Addr
	source aigpSourceIdentity
	nlri   aigpNLRI
}

type aigpRoute struct {
	key               aigpSourceKey
	wire              *wireu.WireUpdate
	raw               []byte
	nextHop           []byte
	order             uint32
	meta              map[string]any
	sourcePolicyEpoch uint64
}

type aigpRecipientKey struct {
	peer *Peer
	nlri aigpNLRI
}

type aigpAdvertisement struct {
	key       aigpRecipientKey
	route     *aigpRoute
	session   *Session
	sender    plugin.Sender
	revision  uint64
	metric    uint64
	hasMetric bool
	// source is the peer whose route the write carried, invalid for a write
	// with no source. withdrawal marks a write that took the key back.
	source         aigpSourceIdentity
	receivedSource bool // A missing received identity never becomes local removal authority.
	withdrawal     bool
	// A cost-withheld withdrawal retains this recipient for recovery, whether
	// or not the adj-out filter let it reach the wire (writeUpdateBody).
	costWithheld bool
	// queued is the outcome of the replay a forward worker still holds for
	// this record, guarded by aigpState.mu. The worker clears it when its
	// batch ends, written or not (releaseAIGPReplays).
	queued aigpOutcome
	// undecided marks a pending withdrawal written with no AIGP origin, such
	// as a relay recovery's withdrawal of an obsolete owner. It decides
	// nothing about the route's cost, so it never removes a cost-withheld
	// record: that recipient already holds nothing and stays owed the route.
	undecided bool
}

// aigpOutcome is what one replay computes for a recipient. set is false until
// a replay is queued, so the zero value matches no computed outcome.
type aigpOutcome struct {
	metric       uint64
	hasMetric    bool
	costWithheld bool
	set          bool
}

// aigpReplayTicket is the forward queue's claim on a replay: the record it
// re-advertises and the outcome it was queued for. The worker that holds it
// MUST release it when its batch ends (releaseAIGPReplays).
type aigpReplayTicket struct {
	state   *aigpState
	record  *aigpAdvertisement
	outcome aigpOutcome
}

// dispatch puts the forwards, elections and metric replays of all sources in one
// order. Its holder runs the export filters of every destination, and a filter
// may answer late, so the receive path and the end of a session MUST NOT take
// it: each neighbor would then wait for the slow filter of one client.
//
// mu protects only retained generations and write receipts; it never enters the
// reactor, RIB or session write locks, and no filter runs under it. It alone
// guards the removal of a received route, which can therefore happen while a
// replay of that route is in its export policy. The replay is then queued after
// the removal, and the destination's worker drops it (currentAIGPAdvertisement).
// A write that ends after the removal records no recipient (commitAIGPWrites).
// State is bounded by live received paths, and per recipient by the keys
// written to it: an advertisement, or a cost-withheld withdrawal that may
// never have reached the wire.
type aigpState struct {
	dispatch   sync.Mutex
	mu         sync.Mutex
	routes     map[aigpSourceKey]*aigpRoute
	messages   map[uint64]map[aigpSourceKey]*aigpRoute
	advertised map[aigpRecipientKey]*aigpAdvertisement
	changed    chan struct{}
}

// walkAIGPNLRI keeps native family identity and both ADD-PATH directions. raw
// excludes the identifier; retaining slices requires preserving the wire payload.
func walkAIGPNLRI(wu *wireu.WireUpdate, fn func(aigpNLRI, []byte, []byte, bool)) {
	ctx := bgpctx.Registry.Get(wu.SourceCtxID())
	walk := func(fam family.Family, data, nh []byte, withdraw bool) {
		split := nlrisplit.Get(fam)
		if withdraw {
			split = nlrisplit.GetWithdraw(fam)
		}
		if split == nil {
			return
		}
		addPath := ctx != nil && ctx.AddPath(fam)
		keyFor := nlrisplit.GetPrefixKey(fam)
		_, _ = split(data, addPath, func(raw []byte) bool {
			var id uint32
			if addPath {
				id = binary.BigEndian.Uint32(raw[:4])
				raw = raw[4:]
			}
			var scratch [nlrisplit.PrefixKeyScratchSize]byte
			key, err := keyFor(raw, scratch[:], withdraw)
			if err == nil {
				fn(aigpNLRI{family: fam, key: string(key), pathID: id}, raw, nh, withdraw)
			}
			return true
		})
	}
	if wd, err := wu.Withdrawn(); err == nil {
		walk(family.IPv4Unicast, wd, nil, true)
	}
	if mp, err := wu.MPUnreach(); err == nil && mp != nil && len(mp) >= 3 {
		walk(mp.Family(), mp[3:], nil, true)
	}
	if announced, err := wu.NLRI(); err == nil {
		nh := payloadNextHop(wu.Payload()).legacy
		walk(family.IPv4Unicast, announced, nh.AsSlice(), false)
	}
	if mp, err := wu.MPReach(); err == nil && mp != nil {
		nh := mp.NextHopBytes()
		if off := 5 + len(nh); off <= len(mp) {
			walk(mp.Family(), mp[off:], nh, false)
		}
	}
}

func (s *aigpState) signalLocked() {
	if s.changed != nil {
		select {
		case s.changed <- struct{}{}:
		default:
		}
	}
}

func (s *aigpState) removeLocked(key aigpSourceKey) {
	old := s.routes[key]
	if old == nil {
		return
	}
	delete(s.routes, key)
	id := old.wire.MessageID()
	delete(s.messages[id], key)
	if len(s.messages[id]) == 0 {
		delete(s.messages, id)
	}
}

// invalidateAIGPReceived runs before import policy, so a rejected replacement
// cannot leave its previous generation available to metric replay. It runs on the
// source's read goroutine and MUST NOT wait for an export filter (aigpState).
func (r *Reactor) invalidateAIGPReceived(peer netip.Addr, wu *wireu.WireUpdate) {
	original, err := aigpOriginalSource(peer, wu)
	if err != nil {
		// An unrecorded observation cannot invalidate any authenticated source.
		// Only retained AIGP input needs a refusal report; ordinary UPDATEs do not.
		if wu != nil {
			if len(payloadAIGP(wu.Payload())) == 0 {
				return
			}
		}
		reportAIGPOriginalSourceFailure(peer, err)
		return
	}
	identity := aigpIdentity(&original)
	s := &r.aigp
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.routes) == 0 {
		return
	}
	walkAIGPNLRI(wu, func(key aigpNLRI, _, _ []byte, _ bool) {
		s.removeLocked(aigpSourceKey{peer: peer, source: identity, nlri: key})
	})
	s.signalLocked()
}

func (r *Reactor) retainAIGPReceived(peer netip.Addr, wu *wireu.WireUpdate, meta map[string]any, sourcePolicyEpoch uint64) {
	if len(payloadAIGP(wu.Payload())) == 0 {
		return
	}
	original, err := aigpOriginalSource(peer, wu)
	if err != nil {
		reportAIGPOriginalSourceFailure(peer, err)
		return
	}
	identity := aigpIdentity(&original)
	body := bytes.Clone(wu.Payload())
	retained := wireu.NewWireUpdate(body, wu.SourceCtxID())
	retained.SetMessageID(wu.MessageID())
	retained.SetSourceID(wu.SourceID())
	retained.SetSourceReceipt(wu.SourceReceipt())
	retained.SetSourceOwner(wu.SourceOwner())
	s := &r.aigp
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.routes == nil {
		s.routes = make(map[aigpSourceKey]*aigpRoute)
		s.messages = make(map[uint64]map[aigpSourceKey]*aigpRoute)
		s.advertised = make(map[aigpRecipientKey]*aigpAdvertisement)
	}
	var order uint32
	walkAIGPNLRI(retained, func(nlri aigpNLRI, raw, nh []byte, withdrawn bool) {
		if withdrawn {
			return
		}
		key := aigpSourceKey{peer: peer, source: identity, nlri: nlri}
		s.removeLocked(key)
		order++
		route := &aigpRoute{key: key, wire: retained, raw: raw, nextHop: nh, meta: meta, order: order}
		route.sourcePolicyEpoch = sourcePolicyEpoch
		s.routes[key] = route
		id := wu.MessageID()
		if s.messages[id] == nil {
			s.messages[id] = make(map[aigpSourceKey]*aigpRoute)
		}
		s.messages[id][key] = route
	})
}

func aigpRevision() uint64 {
	if loc := locrib.Default(); loc != nil {
		return loc.Revision()
	}
	return 0
}

// noteAIGPWrite records the final, policy-filtered body. With withheldOnly it
// records a cost-withheld withdrawal before the adj-out filter drops the keys
// this recipient was never advertised, and keeps only the entries that retain
// a route, so a key that never reaches the wire never removes a record. A
// withdrawal written with no AIGP origin never removes a cost-withheld record
// either (aigpAdvertisement.undecided), and no withdrawal removes another
// source's live record (commitAIGPWrites). The pending entries MUST be
// committed only after flush succeeds; failed flushes MUST discard them.
func (s *Session) noteAIGPWrite(body []byte, withheldOnly bool) {
	if s.aigpReactor == nil || s.aigpPeer == nil {
		return
	}
	state := &s.aigpReactor.aigp
	state.mu.Lock()
	defer state.mu.Unlock()
	if len(state.routes) == 0 && len(state.advertised) == 0 {
		return
	}
	metric, hasMetric := aigpMetricValue(payloadAIGP(body))
	localNextHop := isLocalAIGPNextHop(payloadNextHop(body), s.settings.LocalAddress, s.nextHopScope.Load())

	var sourceIdentity aigpSourceIdentity
	var sourceAddress netip.Addr
	receivedSource := s.sentSourcePeerStr != ""
	if s.sentForward != nil {
		if original := s.sentForward.receivedPeer; original != nil {
			receivedSource = true
			source := sourceReceipts.recoverySource(s.sentForward.sourceReceipt, original.sourceOwner)
			if source.ok {
				sourceIdentity = aigpIdentity(&source)
				sourceAddress = source.addr
			}
		}
	}
	sources := state.messages[s.sentSourceMessageID]
	sendCtx := bgpctx.Registry.Get(s.sendCtxID)
	var mapped map[aigpNLRI]*aigpRoute
	if s.sentAIGPOrigin.sender.IsSet() && s.settings.AIGPEnabled() {
		var keyScratch [nlrisplit.PrefixKeyScratchSize]byte
		for _, route := range sources {
			sourceCtx := bgpctx.Registry.Get(route.wire.SourceCtxID())
			sourceAdd := sourceCtx != nil && sourceCtx.AddPath(route.key.nlri.family)
			destAdd := sendCtx != nil && sendCtx.AddPath(route.key.nlri.family)
			if !sourceAdd && !destAdd {
				continue
			}
			key := route.key.nlri
			key.pathID = 0
			if destAdd {
				origin, err := newFwdPathOrigin(&ReceivedUpdate{WireUpdate: route.wire, SourceReceipt: route.wire.SourceReceipt(), SourceOwner: route.wire.SourceOwner()})
				if err != nil {
					reportForwardPathOriginFailure(route.key.peer.String(), err)
					continue
				}
				if sourceAdd {
					var pathKey fwdPathKey
					if fwdPathKeyFor(&pathKey, key.family, route.key.nlri.pathID, route.raw, false, keyScratch[:]) != nil {
						continue
					}
					key.pathID = fwdPathIDs.generatePath(origin, &pathKey)
				} else {
					key.pathID = fwdPathIDs.generate(origin, 0)
				}
			}
			if mapped == nil {
				mapped = make(map[aigpNLRI]*aigpRoute)
			}
			if previous := mapped[key]; previous == nil || previous.order < route.order {
				mapped[key] = route
			}
		}
	}

	out := wireu.NewWireUpdate(body, s.sendCtxID)
	walkAIGPNLRI(out, func(key aigpNLRI, _, nextHop []byte, withdrawn bool) {
		entry := aigpAdvertisement{key: aigpRecipientKey{peer: s.aigpPeer, nlri: key}, session: s, sender: s.sentAIGPOrigin.sender, revision: s.sentAIGPRevision, metric: metric, hasMetric: hasMetric}
		entry.source, entry.receivedSource, entry.withdrawal = sourceIdentity, receivedSource, withdrawn
		entry.costWithheld = withdrawn && s.sentAIGPCostWithheld
		track := !withdrawn && localNextHop
		if entry.costWithheld {
			track = true
		}
		if track && s.sentAIGPOrigin.sender.IsSet() && s.settings.AIGPEnabled() {
			route := sources[aigpSourceKey{peer: sourceAddress, source: sourceIdentity, nlri: key}]
			if remapped := mapped[key]; remapped != nil {
				route = remapped
			}
			if route != nil && !bytes.Equal(route.nextHop, nextHop) {
				entry.route = route
			}
		}
		if withheldOnly && entry.route == nil {
			return
		}
		entry.undecided = withdrawn && !s.sentAIGPOrigin.sender.IsSet()
		s.aigpPending = append(s.aigpPending, entry)
	})
}

func (s *Session) commitAIGPWrites(ok bool) {
	if len(s.aigpPending) == 0 {
		return
	}
	state := &s.aigpReactor.aigp
	// Released by defer: the lock is reactor-wide, so a panic that left it
	// held would stall every session's AIGP writes (lock audit A-1).
	state.mu.Lock()
	defer state.mu.Unlock()
	if ok && s.State() == fsm.StateEstablished {
		for i := range s.aigpPending {
			sent := &s.aigpPending[i]
			current := state.advertised[sent.key]
			live := current != nil && state.routes[current.route.key] == current.route
			// RFC 7311 Section 3.4.3: the withheld route stays owed until a
			// write that decides its AIGP replaces the record.
			if sent.undecided && live && current.costWithheld {
				continue
			}
			// RFC 7311 Section 3.4.3: "R1 MUST increase the value of the AIGP
			// TLV by adding to A the distance from R1 to R2." Without ADD-PATH
			// every source shares the recipient's key, so a withdrawal from
			// one source, withheld or written, decides nothing about the live
			// record of another: replacing it would stop that route's
			// re-advertisement when its own distance changes.
			if sent.withdrawal && live && sent.receivedSource && current.route.key.source != sent.source {
				continue
			}
			delete(state.advertised, sent.key)
			if sent.route != nil && state.routes[sent.route.key] == sent.route {
				entry := *sent
				state.advertised[sent.key] = &entry
			}
		}
		state.signalLocked()
	}
	clear(s.aigpPending)
	s.aigpPending = s.aigpPending[:0]
}

// forgetAIGPPeer removes what the ended session received and what it was sent. It
// runs in the FSM leave arm, after the FSM left Established, so a write of this
// session that commits later records nothing. It MUST NOT wait for an export
// filter (aigpState).
func (r *Reactor) forgetAIGPPeer(peer *Peer, session *Session) {
	s := &r.aigp
	s.mu.Lock()
	defer s.mu.Unlock()
	for key := range s.routes {
		if session == nil {
			continue
		}
		if key.source.owner != peer.sourceOwner {
			continue
		}
		if key.source.connection != session.connectionID {
			continue
		}
		s.removeLocked(key)
	}
	for key, ad := range s.advertised {
		if key.peer == peer {
			if ad.session == session {
				delete(s.advertised, key)
				continue
			}
		}
		if s.routes[ad.route.key] != ad.route {
			delete(s.advertised, key)
		}
	}
}

// currentAIGPAdvertisement reports whether ad still describes what its recipient
// holds and its received route is still retained. The answer can expire at once,
// so a replay asks before its policy runs and the worker asks again before the
// write.
func (r *Reactor) currentAIGPAdvertisement(ad *aigpAdvertisement) bool {
	r.aigp.mu.Lock()
	defer r.aigp.mu.Unlock()
	return r.aigp.advertised[ad.key] == ad && r.aigp.routes[ad.route.key] == ad.route
}

func (r *Reactor) runAIGPAdvertisements(ctx context.Context) {
	loc := locrib.Default()
	if loc == nil {
		return
	}
	changed := make(chan struct{}, 1)
	r.aigp.mu.Lock()
	r.aigp.changed = changed
	r.aigp.mu.Unlock()
	unsubscribe := loc.OnChange(func(_ locrib.Change) {
		select {
		case changed <- struct{}{}:
		default:
		}
	})
	defer unsubscribe()
	r.readvertiseAIGP()
	for {
		select {
		case <-ctx.Done():
			return
		case <-changed:
			r.readvertiseAIGP()
		}
	}
}

func (r *Reactor) readvertiseAIGP() {
	revision := aigpRevision()
	r.aigp.mu.Lock()
	var pending []*aigpAdvertisement
	for key, ad := range r.aigp.advertised {
		if r.aigp.routes[ad.route.key] != ad.route {
			delete(r.aigp.advertised, key)
			continue
		}
		if ad.revision != revision {
			pending = append(pending, ad)
		}
	}
	r.aigp.mu.Unlock()
	for _, ad := range pending {
		r.replayAIGP(ad, revision)
	}
}

func (r *Reactor) replayAIGP(ad *aigpAdvertisement, revision uint64) {
	adapter := &reactorAPIAdapter{r: r}
	src, sourceErr := aigpOriginalSource(ad.route.key.peer, ad.route.wire)
	if sourceErr != nil {
		// A pass can wait in one recipient's export filter while the source of a
		// later record ends. Its receipt goes after its routes (forgetAIGPPeer,
		// then closeSourceReceipt), so only a route still retained lost facts that
		// it needs.
		if r.currentAIGPAdvertisement(ad) {
			reportAIGPOriginalSourceFailure(ad.route.key.peer, sourceErr)
		}
		return
	}
	if ad.key.peer.currentSession() != ad.session {
		return
	}
	var result forwardResult
	defer func() { result.settle() }()
	r.aigp.dispatch.Lock()
	defer r.aigp.dispatch.Unlock()
	if !r.currentAIGPAdvertisement(ad) {
		return
	}
	r.mu.RLock()
	peers, _ := filterPermittedPeers([]*Peer{ad.key.peer}, announceOrigin(ad.sender))
	r.mu.RUnlock()
	if len(peers) == 0 {
		return
	}
	metric, present := aigpMetricValue(payloadAIGP(ad.route.wire.Payload()))
	// A family can arrive in either legacy or MP framing. The retained route
	// records the next hop from the field that carried this particular NLRI.
	nextHop, _, _ := nextHopAddr(ad.route.nextHop, ad.route.key.nlri.family)
	distance := aigpIncrement(nextHop, src.addr, sourceAIGPLinkMetric(src.info.peer))
	costWithheld := present && !distance.Resolved && !distance.MissingAIGP
	present = present && distance.Resolved && !distance.MissingAIGP
	if present {
		metric = igpcost.Add(metric, distance.Cost)
	}
	if costWithheld == ad.costWithheld && present == ad.hasMetric && (!present || metric == ad.metric) {
		r.aigp.mu.Lock()
		if r.aigp.advertised[ad.key] == ad {
			ad.revision = revision
		}
		r.aigp.mu.Unlock()
		return
	}
	// Every committed write signals a new pass, so a pass for another
	// recipient can run before this recipient's replay is written. The same
	// outcome a worker still holds is not queued again: two replays of one
	// record in one batch would both pass currentAIGPAdvertisement before the
	// flush commits, and put the same UPDATE on the wire twice. The claim is
	// taken before dispatch, so the worker cannot release it first.
	outcome := aigpOutcome{metric: metric, hasMetric: present, costWithheld: costWithheld, set: true}
	r.aigp.mu.Lock()
	previous := ad.queued
	inFlight := previous == outcome
	if !inFlight {
		ad.queued = outcome
	}
	r.aigp.mu.Unlock()
	if inFlight {
		return
	}
	queued := false
	defer func() {
		if queued {
			return
		}
		r.aigp.mu.Lock()
		if ad.queued == outcome {
			ad.queued = previous
		}
		r.aigp.mu.Unlock()
	}()
	wu := ad.route.wire
	withdrawn, err := wu.Withdrawn()
	if err != nil {
		return
	}
	start := 4 + len(withdrawn)
	end := start + int(binary.BigEndian.Uint16(wu.Payload()[start-2:start]))
	route := rpc.StoredRoute{SourcePeer: ad.route.key.peer.String(), Family: ad.route.key.nlri.family.String(),
		MsgID: wu.MessageID(), PathID: ad.route.key.nlri.pathID, NLRIFraming: rpc.NLRIFramingPrefixOnly,
		SourcePolicyEpoch: ad.route.sourcePolicyEpoch,
		SourceOwner:       ad.route.key.source.owner, SourceReceipt: wu.SourceReceipt(), SourceConnectionID: ad.route.key.source.connection,
		NLRIHex: hex.EncodeToString(ad.route.raw), AttrHex: hex.EncodeToString(wu.Payload()[start:end]), NextHopHex: hex.EncodeToString(ad.route.nextHop)}
	var spans []relayAttrSpan
	update, id, _, err := adapter.buildRelayUpdate([]rpc.StoredRoute{route}, &src, &spans)
	if err != nil {
		return
	}
	defer r.recentUpdates.Release(id)
	// The ingress steps' own map from receipt (retainAIGPReceived), in place of
	// relayRebuiltMeta: the ingress steps DID run on this route, so its
	// meta["stale"] is the RFC 9494 Section 4.3 answer and needs no recovery.
	update.Meta = ad.route.meta
	update.aigpReplay = &aigpReplayTicket{state: &r.aigp, record: ad, outcome: outcome}
	src.info.sender = ad.sender
	result = adapter.forwardUpdateValidated(update, id, peers, src.info)
	// refuse-by-default: guards Reactor.readvertiseAIGP -- queued stays false so the deferred claim rollback leaves an undecided live advertisement eligible for another pass
	if err := result.outcome(); err != nil {
		fwdLogger().Debug("AIGP metric re-advertisement withheld", "source", src.addr, "error", err)
		// A refused re-advertisement was queued as a withdrawal that carries the
		// claim (errForwardWithdrawn), so the worker releases it. Giving it back
		// here as well would let a second replay of the record join the batch.
		if !errors.Is(err, errForwardWithdrawn) {
			return
		}
	}
	queued = result.delivered()
}

// releaseAIGPReplays ends the forward queue's claim on every replay of a
// finished batch, whether its write emitted the UPDATE, emitted nothing
// (PATHS-LIMIT, the adj-out filter, a dropped policy withdrawal) or was
// skipped. A written replay's commit has already replaced its record by then;
// one that emitted nothing leaves the record as it was, so a later pass with
// the same outcome queues it again. fwdBatchHandler MUST call it after its
// flush, on every exit. A requeued item was zeroed and keeps its claim.
func releaseAIGPReplays(items []fwdItem) {
	for i := range items {
		ticket := items[i].aigpReplay
		if ticket == nil {
			continue
		}
		ticket.state.mu.Lock()
		if ticket.record.queued == ticket.outcome {
			ticket.record.queued = aigpOutcome{}
		}
		ticket.state.mu.Unlock()
	}
}
