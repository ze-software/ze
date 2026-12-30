// Design: docs/architecture/bgp/structural-forwarding.md -- receive validation before export
// RFC: standards/rfc/short/draft-ietf-sidrops-aspa-verification.md -- Section 5.7 retained ineligible routes
// Related: reactor_api_forward.go -- common cached and stored-route egress
package reactor

import (
	"encoding/binary"
	"errors"
	"net/netip"
	"slices"
	"sync"

	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/bgp/nlri/nlrisplit"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/family"
)

// forwardUpdateCore judges an UPDATE and gives it its place in the queue of each
// destination under one hold of the dispatch lock. A validation relay that starts
// after a change therefore follows any forward that read the old verdict. An
// unbound forward is queued while it is staged, a bound one by admit. Both use the
// destination FIFO, and so does the reactor fast path whenever receive validation
// is enabled.
//
// The writes of a bound forward are joined after the unlock, because a client that
// does not read would otherwise hold the forwards of every source. A live change for
// a client behind its ordering hold is queued and not joined (handOver). The join runs
// on every exit, a panic included: the caller releases the stage and the cached
// UPDATE next, and an admitted worker still reads both.
func (a *reactorAPIAdapter) forwardUpdateCore(update *ReceivedUpdate, updateID uint64, matchingPeers []*Peer, srcInfo forwardSourceInfo) (failure error) {
	var result forwardResult
	defer func() { result.settle() }()
	stage := srcInfo.bound
	if stage != nil {
		stage.updates, stage.updateID = a.r.recentUpdates, updateID
		defer func() {
			if err := stage.join(); err != nil {
				failure = err
			}
		}()
	}
	a.r.aigp.dispatch.Lock()
	func() {
		defer a.r.aigp.dispatch.Unlock()
		result = a.forwardUpdateValidated(update, updateID, matchingPeers, srcInfo)
		if stage != nil {
			stage.admit()
		}
	}()
	return result.outcome()
}

func (a *reactorAPIAdapter) forwardUpdateValidated(update *ReceivedUpdate, updateID uint64, matchingPeers []*Peer, srcInfo forwardSourceInfo) forwardResult {
	var result forwardResult
	if peer := update.receivedPeer; peer != nil {
		if !forwardOriginalCurrent(update, srcInfo) {
			result.err = errForwardNoSource
			return result
		}
	}
	if !ribevents.ValidationEnabled() && !flowSpecUpdate(update.WireUpdate) {
		return a.forwardUpdateSelected(update, updateID, matchingPeers, srcInfo, update.WireUpdate, nil)
	}
	if srcInfo.peer != nil {
		srcInfo.peer.validationForwardMu.Lock()
		defer srcInfo.peer.validationForwardMu.Unlock()
	}
	selected, withdrawn, refused, err := forwardValidationWire(update)
	if err != nil {
		result.err = err
		return result
	}
	partitions := 0
	for _, part := range []*wireu.WireUpdate{withdrawn, selected, refused} {
		if part != nil {
			partitions++
		}
	}
	srcInfo.trackDelivery = partitions > 1
	result.trackDelivery = srcInfo.trackDelivery
	if withdrawn != nil {
		result.mergeSection(a.forwardUpdateSelected(update, updateID, matchingPeers, srcInfo, withdrawn, result.fatal))
	}
	if selected != nil {
		result.mergeSection(a.forwardUpdateSelected(update, updateID, matchingPeers, srcInfo, selected, result.fatal))
	}
	if refused != nil {
		// draft-simpson-idr-flowspec-redirect-02 Section 3: the rules whose
		// redirect-to-IP action the RIB refused leave without it.
		refusedInfo := srcInfo
		refusedInfo.flowSpecRedirectRefused = true
		result.mergeSection(a.forwardUpdateSelected(update, updateID, matchingPeers, refusedInfo, refused, result.fatal))
	}
	result.finishSections()
	return result
}

// forwardValidationWire partitions individual paths without changing the cache's
// received bytes. Output buffers MUST be adopted by update; cache eviction MUST
// return them after all destination workers release their references. The third
// UPDATE carries the announced FlowSpec rules whose redirect-to-IP action the
// RIB refused (ribevents.FlowSpecRedirectRefused), with the received
// attributes; the caller sends it without the action. It is nil when no rule
// was refused.
//
// Draft ASPA verification -28 Section 5.7: "If the AS_PATH is determined to be
// Invalid, then the route SHOULD be considered ineligible for route selection
// (see Section 3) and MUST be kept in the Adj-RIB-In for potential future
// re-evaluation (see [RFC9324]).".
func forwardValidationWire(update *ReceivedUpdate) (*wireu.WireUpdate, *wireu.WireUpdate, *wireu.WireUpdate, error) {
	wu := update.WireUpdate
	if !ribevents.ValidationEnabled() && !flowSpecUpdate(wu) {
		return wu, nil, nil, nil
	}
	if _, eor := wu.IsEOR(); eor {
		return wu, nil, nil, nil
	}
	payload := wu.Payload()
	withdrawn, err := wu.Withdrawn()
	if err != nil {
		return nil, nil, nil, err
	}
	announced, err := wu.NLRI()
	if err != nil {
		return nil, nil, nil, err
	}
	attrStart := 4 + len(withdrawn)
	if attrStart > len(payload) {
		return nil, nil, nil, wireu.ErrUpdateTruncated
	}
	attrEnd := attrStart + int(binary.BigEndian.Uint16(payload[attrStart-2:attrStart]))
	if attrEnd > len(payload) {
		return nil, nil, nil, wireu.ErrUpdateTruncated
	}
	var spanBuf [16]relayAttrSpan
	spans, ok := scanAttrBlock(spanBuf[:0], payload[attrStart:attrEnd])
	if !ok {
		return nil, nil, nil, wireu.ErrUpdateTruncated
	}
	mpReach, err := wu.MPReach()
	if err != nil {
		return nil, nil, nil, err
	}
	mpUnreach, err := wu.MPUnreach()
	if err != nil {
		return nil, nil, nil, err
	}

	scratch := getReadBuf(len(payload) > 4077)
	if scratch.Buf == nil {
		return nil, nil, nil, errRelayBufferPool
	}
	defer returnReadBuffer(scratch)
	selection := validationSelection{
		instance:     validationInstance(update),
		peer:         update.SourcePeerIP,
		peerOwner:    update.SourceOwner,
		connectionID: sourceReceipts.originalConnectionID(update.SourceReceipt, update.SourceOwner),
		msgID:        update.sourceMessageID(),
		ctx:          bgpctx.Registry.Get(wu.SourceCtxID()),
		scratch:      scratch.Buf,
		replay:       update.validationReplay,
	}
	v4Withdraw, _, err := selection.section(withdrawn, family.IPv4Unicast, false)
	if err != nil {
		return nil, nil, nil, err
	}
	v4Announce, v4Denied, err := selection.section(announced, family.IPv4Unicast, true)
	if err != nil {
		return nil, nil, nil, err
	}
	var mpAnnounce, mpWithdraw, mpDenied, nextHop []byte
	var reachFamily, unreachFamily family.Family
	if mpReach != nil {
		reachFamily = mpReach.Family()
		nextHop = mpReach.NextHopBytes()
		data := []byte(mpReach)
		off := 5 + len(nextHop)
		if off > len(data) {
			return nil, nil, nil, wireu.ErrUpdateTruncated
		}
		mpAnnounce, mpDenied, err = selection.section(data[off:], reachFamily, true)
		if err != nil {
			return nil, nil, nil, err
		}
	}
	if mpUnreach != nil {
		unreachFamily = mpUnreach.Family()
		data := []byte(mpUnreach)
		if len(data) < 3 {
			return nil, nil, nil, wireu.ErrUpdateTruncated
		}
		mpWithdraw, _, err = selection.section(data[3:], unreachFamily, false)
		if err != nil {
			return nil, nil, nil, err
		}
	}
	if selection.removalLeft {
		if !sourceReceipts.noteRemovalLeft(update.SourceReceipt) {
			// The session of the source has ended. The caller then takes the routes of
			// this UPDATE from the clients itself (withdrawAfterSourceEnd).
			if peer := update.receivedPeer; peer != nil && !forwardSourceCurrent(peer, update.receivedGeneration) {
				return nil, nil, nil, errForwardNoSource
			}
		}
	}
	if !selection.changed {
		return wu, nil, nil, nil
	}
	// A nil UPDATE is the outcome "nothing to send": selection removed every
	// NLRI from that side, so no UPDATE is built for it.
	var selected, denied *wireu.WireUpdate
	if len(v4Withdraw)+len(v4Announce)+len(mpWithdraw)+len(mpAnnounce) > 0 {
		selected, err = validationBuildWire(update, spans, payload[attrStart:attrEnd], v4Withdraw, v4Announce, mpWithdraw, mpAnnounce, unreachFamily, reachFamily, nextHop)
		if err != nil {
			return nil, nil, nil, err
		}
	}
	if len(v4Denied)+len(mpDenied) > 0 {
		denied, err = validationBuildWire(update, nil, nil, v4Denied, nil, mpDenied, nil, reachFamily, family.Family{}, nil)
		if err != nil {
			return nil, nil, nil, err
		}
	}
	var refused *wireu.WireUpdate
	if len(selection.refused) > 0 {
		refused, err = validationBuildWire(update, spans, payload[attrStart:attrEnd], nil, nil, nil, selection.refused, family.Family{}, reachFamily, nextHop)
	}
	return selected, denied, refused, err
}

// validationInstance names the network instance whose receive gate holds the
// routes of update: that of the peer they were received from.
func validationInstance(update *ReceivedUpdate) string {
	// refuse-by-default: guards forwardValidationWire -- an update no peer sent is asked for in the default instance, whose gate refuses a route it never received
	if update.receivedPeer == nil {
		return ""
	}
	return update.receivedPeer.networkInstance()
}

type validationSelection struct {
	instance     string
	peer         netip.Addr
	peerOwner    uint64
	connectionID uint64
	msgID        uint64
	ctx          *bgpctx.EncodingContext
	scratch      []byte
	changed      bool
	// replay is true for a stored-route relay (ReceivedUpdate.validationReplay)
	// and false for the live forward of a received UPDATE. Only a replay
	// carries FlowSpec rules (flowSpecSection).
	replay bool
	// removalLeft says that this live forward leaves a withdrawal to the relay of the
	// receive store or the RIB (sourceReceiptStore.noteRemovalLeft).
	removalLeft bool
	// refused holds the announced FlowSpec rules whose redirect-to-IP action
	// the RIB refused, framed as received, in a region of scratch.
	refused []byte
}

// section scans at most len(data) bytes. Kept prefixes grow from the front and
// denied prefixes from the back of one scratch region, so their combined size
// never exceeds the input. Path identifiers remain in the source's framing.
func (s *validationSelection) section(data []byte, fam family.Family, announce bool) ([]byte, []byte, error) {
	if ribevents.IsFlowSpec(fam) {
		return s.flowSpecSection(data, fam, announce)
	}
	if !ribevents.ValidationEnabled() {
		// Mandatory FlowSpec authorization supplies no verdict for siblings.
		// Their explicit withdrawals and announcements MUST remain unchanged.
		return data, nil, nil
	}
	switch fam {
	case family.IPv4Unicast, family.IPv4Multicast, family.IPv6Unicast, family.IPv6Multicast:
	default:
		return data, nil, nil
	}
	if len(data) > len(s.scratch) {
		return nil, nil, errRelayBufferPool
	}
	buf := s.scratch[:len(data)]
	s.scratch = s.scratch[len(data):]
	batch, ok := eligibilityBatchPool.Get().(*eligibilityBatch)
	if !ok {
		batch = new(eligibilityBatch)
	}
	defer eligibilityBatchPool.Put(batch)
	batch.reset(buf, announce)
	addPath := s.ctx != nil && s.ctx.AddPath(fam)
	for off := 0; off < len(data); {
		start := off
		var pathID uint32
		if addPath {
			if off+4 > len(data) {
				return nil, nil, wireu.ErrUpdateTruncated
			}
			pathID = binary.BigEndian.Uint32(data[off : off+4])
			off += 4
		}
		if off == len(data) {
			return nil, nil, wireu.ErrUpdateTruncated
		}
		bits := int(data[off])
		off++
		width := 4
		if fam.AFI == family.AFIIPv6 {
			width = 16
		}
		n := (bits + 7) / 8
		if bits > width*8 || off+n > len(data) {
			return nil, nil, wireu.ErrUpdateTruncated
		}
		var addr [16]byte
		copy(addr[:width], data[off:off+n])
		ip := netip.AddrFrom16(addr)
		if width == 4 {
			ip = netip.AddrFrom4([4]byte(addr[:4]))
		}
		off += n
		key := ribevents.ValidationRoute{NetworkInstance: s.instance, Peer: s.peer, PeerOwner: s.peerOwner, ConnectionID: s.connectionID, Family: fam, Prefix: netip.PrefixFrom(ip, bits).Masked(), PathID: pathID}
		if batch.add(key, s.msgID, data[start:off]) {
			s.changed = batch.flush() || s.changed
		}
	}
	s.changed = batch.flush() || s.changed
	if !announce && !s.replay && batch.front < len(data) {
		s.removalLeft = true
	}
	return buf[:batch.front], buf[batch.back:], nil
}

// eligibilityChunk bounds the prefixes one batched receive-gate query names,
// so a forked gate owner is asked once per chunk rather than once per prefix.
const eligibilityChunk = 256

// eligibilityBatch collects one section's prefixes and their gate queries,
// then sorts each prefix into the kept or the denied region of the section's
// scratch once the gate answered (ribevents.RouteEligibleBatch). An announced
// prefix asks two questions, a withdrawn one asks one.
//
// Kept prefixes grow from the front and denied prefixes from the back of buf,
// so their combined size never exceeds the input. Not safe for concurrent use:
// one section owns a batch from eligibilityBatchPool at a time.
type eligibilityBatch struct {
	queries  [2 * eligibilityChunk]ribevents.EligibilityQuery
	answers  [2 * eligibilityChunk]bool
	prefixes [eligibilityChunk][]byte
	count    int
	buf      []byte
	front    int
	back     int
	announce bool
}

var eligibilityBatchPool = sync.Pool{New: func() any { return new(eligibilityBatch) }}

func (b *eligibilityBatch) reset(buf []byte, announce bool) {
	b.count = 0
	b.buf = buf
	b.front = 0
	b.back = len(buf)
	b.announce = announce
}

// add queues one prefix, framed as received, and reports that the batch is
// full and MUST be flushed before the next add.
//
// An announcement is kept when the received generation (msgID) is eligible,
// and denied (withdrawn downstream) when no generation of the path is. A
// withdrawal is kept only when no generation of the path is still eligible.
func (b *eligibilityBatch) add(key ribevents.ValidationRoute, msgID uint64, framed []byte) bool {
	if b.announce {
		b.queries[2*b.count] = ribevents.EligibilityQuery{Route: key, MsgID: msgID}
		b.queries[2*b.count+1] = ribevents.EligibilityQuery{Route: key}
	} else {
		b.queries[b.count] = ribevents.EligibilityQuery{Route: key}
	}
	b.prefixes[b.count] = framed
	b.count++
	return b.count == eligibilityChunk
}

// flush asks the gate about every queued prefix, places each, and reports
// whether any was not kept as received.
func (b *eligibilityBatch) flush() bool {
	if b.count == 0 {
		return false
	}
	asked := b.count
	if b.announce {
		asked = 2 * b.count
	}
	ribevents.RouteEligibleBatch(b.queries[:asked], b.answers[:asked])
	changed := false
	for i := range b.count {
		framed := b.prefixes[i]
		b.prefixes[i] = nil
		if !b.announce {
			if !b.answers[i] {
				b.front += copy(b.buf[b.front:], framed)
				continue
			}
			changed = true
			continue
		}
		if b.answers[2*i] {
			b.front += copy(b.buf[b.front:], framed)
			continue
		}
		changed = true
		if !b.answers[2*i+1] {
			b.back -= len(framed)
			copy(b.buf[b.back:], framed)
		}
	}
	clear(b.queries[:asked])
	b.count = 0
	return changed
}

// flowSpecUpdate keeps mandatory authorization active even without RPKI.
func flowSpecUpdate(wu *wireu.WireUpdate) bool {
	if reach, err := wu.MPReach(); err == nil && reach != nil && ribevents.IsFlowSpec(reach.Family()) {
		return true
	}
	unreach, err := wu.MPUnreach()
	return err == nil && unreach != nil && ribevents.IsFlowSpec(unreach.Family())
}

// flowSpecSection keeps the rules a stored relay may send. A live forward of a
// received UPDATE keeps none: the selecting RIB judges each received generation
// after this forward may already have run, and its ValidationChange for that
// generation, for a removal, and for every later verdict change drives the
// export through RelayStoredRoute (validationReplay). Forwarding the rule live
// as well sent it twice, and when the gate asked before the RIB had judged the
// generation the live copy was a withdrawal, so a rule the RIB then accepted
// flapped on the wire. A forwarder that relays FlowSpec MUST therefore replay
// on ribevents.ValidationChange, as the route server and the reflector do.
func (s *validationSelection) flowSpecSection(data []byte, fam family.Family, announce bool) ([]byte, []byte, error) {
	if !s.replay {
		if len(data) > 0 {
			s.changed = true
			if !announce {
				s.removalLeft = true
			}
		}
		return nil, nil, nil
	}
	if len(data) > len(s.scratch) {
		return nil, nil, errRelayBufferPool
	}
	batch, ok := flowSpecRuleBatchPool.Get().(*flowSpecRuleBatch)
	if !ok {
		batch = new(flowSpecRuleBatch)
	}
	defer flowSpecRuleBatchPool.Put(batch)
	batch.reset(s.scratch[:len(data)], announce)
	s.scratch = s.scratch[len(data):]
	addPath := s.ctx != nil && s.ctx.AddPath(fam)
	var keyErr error
	_, err := nlrisplit.SplitFlowSpec(data, addPath, func(wire []byte) bool {
		if keyErr != nil {
			return true
		}
		raw := wire
		key := ribevents.ValidationRoute{NetworkInstance: s.instance, Peer: s.peer, PeerOwner: s.peerOwner, ConnectionID: s.connectionID, Family: fam}
		if addPath {
			key.PathID = binary.BigEndian.Uint32(raw[:4])
			raw = raw[4:]
		}
		key.NLRI = ribevents.FlowSpecKey(raw)
		if key.NLRI == "" {
			keyErr = errors.New("invalid FlowSpec route key")
			return true
		}
		if batch.add(key, s.msgID, wire) {
			s.changed = batch.flush() || s.changed
		}
		return true
	})
	if err != nil {
		batch.discard()
		return nil, nil, err
	}
	if keyErr != nil {
		batch.discard()
		return nil, nil, keyErr
	}
	s.changed = batch.flush() || s.changed
	buf := batch.buf
	if batch.split < batch.front {
		s.refused = buf[batch.split:batch.front]
		s.changed = true
	}
	kept, denied := buf[:batch.split], buf[batch.back:]
	batch.buf = nil
	return kept, denied, nil
}

// flowSpecRuleBatch collects one FlowSpec section's rules and their gate
// queries, then sorts each rule into the kept, the redirect-refused or the
// denied region of the section's scratch once the gate answered
// (ribevents.RouteEligibleBatch, then ribevents.FlowSpecRedirectRefusedBatch
// for the kept announcements). A selecting RIB in another process is thus
// asked twice per chunk of rules rather than up to four times per rule.
//
// Kept rules fill [0, split), redirect-refused ones [split, front), and denied
// ones grow down from back, so their combined size never exceeds the input.
// Not safe for concurrent use: one section owns a batch from
// flowSpecRuleBatchPool at a time.
type flowSpecRuleBatch struct {
	queries   [2 * eligibilityChunk]ribevents.EligibilityQuery
	answers   [2 * eligibilityChunk]bool
	redirects [eligibilityChunk]ribevents.EligibilityQuery
	refused   [eligibilityChunk]bool
	rules     [eligibilityChunk][]byte
	count     int
	buf       []byte
	split     int
	front     int
	back      int
	announce  bool
}

var flowSpecRuleBatchPool = sync.Pool{New: func() any { return new(flowSpecRuleBatch) }}

func (b *flowSpecRuleBatch) reset(buf []byte, announce bool) {
	b.count = 0
	b.buf = buf
	b.split = 0
	b.front = 0
	b.back = len(buf)
	b.announce = announce
}

// add queues one rule, framed as received, and reports that the batch is full
// and MUST be flushed before the next add.
//
// An announcement is kept when the received generation (msgID) is eligible,
// and denied (withdrawn downstream) when no generation of the rule is. A
// withdrawal is kept only when no generation of the rule is still eligible.
func (b *flowSpecRuleBatch) add(key ribevents.ValidationRoute, msgID uint64, framed []byte) bool {
	if b.announce {
		b.queries[2*b.count] = ribevents.EligibilityQuery{Route: key, MsgID: msgID}
		b.queries[2*b.count+1] = ribevents.EligibilityQuery{Route: key}
	} else {
		b.queries[b.count] = ribevents.EligibilityQuery{Route: key}
	}
	b.rules[b.count] = framed
	b.count++
	return b.count == eligibilityChunk
}

// flush asks the gate about every queued rule, places each, and reports
// whether any was not kept as received.
func (b *flowSpecRuleBatch) flush() bool {
	if b.count == 0 {
		return false
	}
	asked := b.count
	if b.announce {
		asked = 2 * b.count
	}
	ribevents.RouteEligibleBatch(b.queries[:asked], b.answers[:asked])
	redirects := 0
	if b.announce {
		for i := range b.count {
			if b.answers[2*i] {
				b.redirects[redirects] = b.queries[2*i]
				redirects++
			}
		}
		// draft-simpson-idr-flowspec-redirect-02 Section 3
		ribevents.FlowSpecRedirectRefusedBatch(b.redirects[:redirects], b.refused[:redirects])
	}
	changed := false
	next := 0
	for i := range b.count {
		framed := b.rules[i]
		if !b.announce {
			if !b.answers[i] {
				b.keep(framed)
				continue
			}
			changed = true
			continue
		}
		if b.answers[2*i] {
			refused := b.refused[next]
			next++
			if refused {
				b.front += copy(b.buf[b.front:], framed)
				continue
			}
			b.keep(framed)
			continue
		}
		changed = true
		if !b.answers[2*i+1] {
			b.back -= len(framed)
			copy(b.buf[b.back:], framed)
		}
	}
	b.discard()
	return changed
}

// keep places one kept rule at the end of the kept run, in front of the
// redirect-refused rules already placed.
func (b *flowSpecRuleBatch) keep(framed []byte) {
	n := copy(b.buf[b.front:], framed)
	rotateFlowSpecKept(b.buf[b.split:b.front+n], n)
	b.split += n
	b.front += n
}

// discard drops the queued rules without placing them, releasing the
// references into the section and the route keys.
func (b *flowSpecRuleBatch) discard() {
	clear(b.queries[:2*b.count])
	clear(b.redirects[:b.count])
	clear(b.rules[:b.count])
	b.count = 0
}

// rotateFlowSpecKept moves the last n bytes of region, a rule just kept, in
// front of the refused rules that precede it, keeping the order of both runs
// with three in-place reversals: no allocation, and the kept rules stay
// contiguous at the front of the scratch region while the refused ones follow
// them. With no refused rule before it the region is the rule alone and
// nothing moves.
func rotateFlowSpecKept(region []byte, n int) {
	if n == len(region) {
		return
	}
	slices.Reverse(region[:len(region)-n])
	slices.Reverse(region[len(region)-n:])
	slices.Reverse(region)
}

// validationBuildWire uses the RFC 4271 Section 4.3 body layout:
//
//	0: withdrawn length (2) | withdrawn | attribute length (2) | attributes | NLRI
//
// RFC 4760 Sections 3/4 carry MP NLRI in attributes 14/15. Existing attribute
// order and values are preserved; only the two NLRI-bearing values are replaced.
// The caller MUST pass at least one non-empty NLRI section: an UPDATE with no
// NLRI is not built, and the caller names that outcome itself.
func validationBuildWire(update *ReceivedUpdate, spans []relayAttrSpan, attrs, withdrawn, announced, mpWithdraw, mpAnnounce []byte, withdrawFamily, announceFamily family.Family, nextHop []byte) (*wireu.WireUpdate, error) {
	// Each output is at most the received body's size: selection removes NLRI,
	// and MP_UNREACH replaces MP_REACH's next-hop field with a shorter header.
	size := len(update.WireUpdate.Payload())
	h := getReadBuf(size > 4077)
	if h.Buf == nil {
		return nil, errRelayBufferPool
	}
	if size > len(h.Buf) {
		returnReadBuffer(h)
		return nil, errRelayTooLarge
	}
	buf := h.Buf
	binary.BigEndian.PutUint16(buf[:2], uint16(len(withdrawn)))
	off := 2 + copy(buf[2:], withdrawn)
	attrLenOffset := off
	off += 2
	// RFC 7606 Section 5.1: "The MP_REACH_NLRI or MP_UNREACH_NLRI attribute (if
	// present) SHALL be encoded as the very first path attribute in an UPDATE
	// message." The MP_UNREACH_NLRI this function adds therefore leads. A sourced
	// MP_REACH_NLRI keeps its sender's position here, and buildFwdBody moves it
	// first downstream when it trails (WireUpdate.MPAttributesTrail), as it does
	// for every relayed UPDATE.
	//
	//	+0 flags(1) type=15(1) length(1|2) | AFI(2) SAFI(1) | withdrawn NLRI
	if len(mpWithdraw) > 0 {
		off += writeAttrHeader(buf, off, byte(attribute.FlagOptional), attribute.AttrMPUnreachNLRI, 3+len(mpWithdraw))
		binary.BigEndian.PutUint16(buf[off:off+2], uint16(withdrawFamily.AFI))
		buf[off+2] = byte(withdrawFamily.SAFI)
		off += 3 + copy(buf[off+3:], mpWithdraw)
	}
	if len(announced)+len(mpAnnounce) > 0 {
		for _, span := range spans {
			// Only MP NLRI attributes are rebuilt; all other attribute spans are copied unchanged.
			//exhaustive:ignore
			switch span.code {
			case attribute.AttrMPReachNLRI:
				if len(mpAnnounce) > 0 {
					off += writeMPReach(buf, off, announceFamily, nextHop, mpAnnounce)
				}
			case attribute.AttrMPUnreachNLRI:
				// Written above even when every announcement was refused.
			default:
				off += copy(buf[off:], attrs[span.start:span.end])
			}
		}
	}
	binary.BigEndian.PutUint16(buf[attrLenOffset:attrLenOffset+2], uint16(off-attrLenOffset-2))
	off += copy(buf[off:], announced)
	wu := wireu.NewWireUpdate(buf[:off], update.WireUpdate.SourceCtxID())
	wu.SetSourceID(update.WireUpdate.SourceID())
	update.adoptFwdHandle(h)
	return wu, nil
}

// validationRetainsPath keeps the ADD-PATH identity of a pending or retained
// route until that route leaves the receive store. A stale cache withdrawal must
// not free the identity used by its replacement. instance is the network instance
// the route was received in.
func validationRetainsPath(instance string, peer netip.Addr, peerOwner, connectionID uint64, fam family.Family, pathID uint32, raw []byte) bool {
	if ribevents.IsFlowSpec(fam) {
		key := ribevents.FlowSpecKey(raw)
		if key == "" {
			return false
		}
		return ribevents.RoutePresent(ribevents.ValidationRoute{NetworkInstance: instance, Peer: peer, PeerOwner: peerOwner, ConnectionID: connectionID, Family: fam, PathID: pathID, NLRI: key})
	}
	if !ribevents.ValidationEnabled() {
		return false
	}
	switch fam {
	case family.IPv4Unicast, family.IPv4Multicast, family.IPv6Unicast, family.IPv6Multicast:
	default:
		return false
	}
	if len(raw) == 0 {
		return false
	}
	width := 4
	if fam.AFI == family.AFIIPv6 {
		width = 16
	}
	bits := int(raw[0])
	n := (bits + 7) / 8
	if bits > width*8 || len(raw) < 1+n {
		return false
	}
	var addr [16]byte
	copy(addr[:width], raw[1:1+n])
	ip := netip.AddrFrom16(addr)
	if width == 4 {
		ip = netip.AddrFrom4([4]byte(addr[:4]))
	}
	return ribevents.RoutePresent(ribevents.ValidationRoute{
		NetworkInstance: instance, Peer: peer, PeerOwner: peerOwner, ConnectionID: connectionID, Family: fam, Prefix: netip.PrefixFrom(ip, bits).Masked(), PathID: pathID,
	})
}
