// Design: docs/architecture/bgp/structural-forwarding.md -- shared body-building for forwarding
// RFC: standards/rfc/short/rfc7911.md — Section 2, a re-advertised route carries the speaker's own Path Identifier
// RFC: standards/rfc/short/rfc7606.md — Section 5.1, one NLRI-bearing field per emitted UPDATE
// Related: forward_path_id.go -- the Path Identifier generator both branches read
// Related: reactor_api_forward.go -- ForwardUpdate (caller)
// Related: forward_rs.go -- reactorForwardRS (caller)
package reactor

import (
	"encoding/binary"
	"errors"
	"fmt"
	"net/netip"

	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/bgp/nlri/nlrisplit"
	"github.com/ze-software/ze/internal/core/bgp/wire"
	"github.com/ze-software/ze/internal/core/family"
)

// fwdBodyResult holds the output of buildFwdBody.
type fwdBodyResult struct {
	rawBodies [][]byte
	updates   []*message.Update

	// transcodeBuf is the read-pool buffer backing the cross-context RFC 6793
	// transcode, when one ran. The updates above alias it zero-copy, and they are
	// written to TCP by a forward-pool worker AFTER buildFwdBody returns, so the
	// caller MUST adopt it onto the ReceivedUpdate (adoptFwdHandle) rather than
	// release it at end of call. It is then returned exactly once at cache
	// eviction. Zero when no transcode ran, or when the transcode fell back to a
	// collector-owned buffer; adoptFwdHandle ignores a zero handle.
	transcodeBuf BufHandle

	supersedeKey uint64

	// withdraw is read only when buildFwdBody answered ok=false. True means the
	// refused UPDATE announced routes, so the caller MUST send the destination
	// their withdrawal instead (refuse).
	withdraw bool

	// rejudged copies fwdParseCache.rejudged for this destination.
	rejudged bool
}

// The two outcomes a refused body reports beside its reason, so the operator
// reads what the peer was left with and not only that something failed. The rail
// does not know whether the peer holds an earlier version: the destination's
// writer decides that later and drops the withdrawal of a route it never sent,
// so the first text claims no more than that. A conversion that fails logs its
// own line after it.
const (
	fwdOutcomeWithdrawn   = "any earlier version the peer holds is withdrawn"
	fwdOutcomeNothingSent = "nothing is sent to the peer"
)

// fwdRetryOutcome is the outcome a rail logs when it refuses an item outside
// buildFwdBody: a refused announcement is retried as the withdrawal of its
// routes, and a refused withdrawal is dropped.
func fwdRetryOutcome(withdrawing bool) string {
	if withdrawing {
		return fwdOutcomeNothingSent
	}
	return fwdOutcomeWithdrawn
}

// What an operator can change when a route's attributes do not fit the
// destination's maximum message size (RFC 8654). A session that already has the
// largest maximum has no capability left to enable.
const (
	fixForwardOversize   = "enable the extended-message capability on both ends of the session, or reduce the attributes the route carries"
	fixForwardAttributes = "reduce the attributes the route carries"
)

// fixForwardSize returns the advice that can help a session whose maximum
// message size is maxMsgSize.
func fixForwardSize(maxMsgSize int) string {
	if maxMsgSize >= message.ExtMsgLen {
		return fixForwardAttributes
	}
	return fixForwardOversize
}

// fwdSizeRefusal reports whether err, returned by either splitter, says that the
// UPDATE does not fit. Every other split error is a body that could not be read.
func fwdSizeRefusal(err error) bool {
	return errors.Is(err, message.ErrAttributesTooLarge) ||
		errors.Is(err, message.ErrNLRITooLarge) ||
		errors.Is(err, message.ErrMPOverheadTooLarge)
}

// refuseSplit counts and logs an UPDATE that could not be divided into messages
// the peer accepts, under the cause err names.
//
// RFC 8654 Section 4: "If the message is still too big, then it must not be sent
// to the neighbor ([RFC4271], Section 9.2). Additionally, if the NLRI was
// previously advertised to that peer, it must be withdrawn from service
// ([RFC4271], Section 9.1.3)."
func (result *fwdBodyResult) refuseSplit(update *wireu.WireUpdate, maxMsgSize int, peer *Peer, peerAddr netip.Addr, err error) {
	outcome := result.refuse(update)
	if result.reportedLater() {
		return
	}
	if !fwdSizeRefusal(err) {
		peer.recordForwardRefusal(forwardBadAttributes, update)
		fwdLogger().Warn("dividing update for forward",
			"code", codeDoctorBGPForwardSuppressed, "fix", peerShowFix(peerAddr.String()),
			"peer", peerAddr, "outcome", outcome, "err", err)
		return
	}
	peer.recordForwardRefusal(forwardSizeExceeded, update)
	fwdLogger().Warn("UPDATE does not fit the peer's maximum message size and is not sent",
		"code", codeDoctorBGPForwardSuppressed, "fix", fixForwardSize(maxMsgSize),
		"peer", peerAddr, "maximum", maxMsgSize, "outcome", outcome, "err", err)
}

// refuse records that update cannot be sent as it is, and returns the outcome to
// log. A refused announcement leaves whatever the peer held before it, so the
// caller sends the withdrawal of its routes; a refused withdrawal has nothing to
// convert to, which is also what stops a caller from converting twice.
//
// RFC 4271 Section 9.1.3: "If a route in Loc-RIB is excluded from a particular
// Adj-RIB-Out, the previously advertised route in that Adj-RIB-Out MUST be
// withdrawn from service by means of an UPDATE message (see 9.2)."
func (result *fwdBodyResult) refuse(update *wireu.WireUpdate) string {
	announces, err := sentAnnounces(update)
	result.withdraw = err == nil && announces
	if result.withdraw {
		return fwdOutcomeWithdrawn
	}
	return fwdOutcomeNothingSent
}

// reportedLater reports whether the refusal refuse just recorded is counted and
// logged by the pass that judges the UPDATE again (fwdParseCache.rejudged). A
// body that has nothing to withdraw meets no second pass, so it is reported
// here. MUST be called after refuse.
func (result *fwdBodyResult) reportedLater() bool {
	return result.withdraw && result.rejudged
}

// returnPeerBuf returns the buffer idx names to the destination pool that lent
// it. A zero index or a nil pool names no loan, so it does nothing.
func returnPeerBuf(pool *peerPool, idx int) {
	if pool == nil {
		return
	}
	if idx > 0 {
		pool.Return(idx)
	}
}

// fwdBodyCacheKey identifies output by framing and effective attribute treatment.
// Both rails MUST use this treatment for shared input and owned materialization.
type fwdBodyCacheKey struct {
	destCtxID      bgpctx.ContextID
	wire           *wireu.WireUpdate
	extended       bool
	preserveOpaque bool
}

// fwdParseCache caches a parsed UPDATE across peers to avoid redundant parsing.
// Shared across the per-peer loop in both ForwardUpdate and reactorForwardRS.
type fwdParseCache struct {
	update          *message.Update
	wire            *wireu.WireUpdate
	sanitizedSource *wireu.WireUpdate
	sanitizedWire   *wireu.WireUpdate

	// rejudged says that the caller judges a refused announcement again, one
	// NLRI-bearing field at a time or on another rail, and that the refusal is
	// counted and logged there. buildFwdBody then stays silent, so one refusal
	// is reported once. The caller MUST set it before each build.
	rejudged bool
}

// forwardWire applies destination treatment to shared input on a body-cache miss.
// The input MUST remain immutable: other destinations may preserve its attributes.
// A changed payload borrows a read buffer; owner MUST retain it through async
// dispatch and return it at cache eviction via returnFwdHandles.
func (cache *fwdParseCache) forwardWire(base *wireu.WireUpdate, preserveOpaque bool, owner *ReceivedUpdate) (*wireu.WireUpdate, error) {
	if preserveOpaque {
		return base, nil
	}
	if cache.sanitizedSource == base {
		return cache.sanitizedWire, nil
	}
	// RFC 4271 Section 5.
	payload, handle, err := forwardOpaquePayload(base.Payload(), false)
	if err != nil {
		return nil, err
	}
	normalized := base
	if payload != nil {
		normalized = wireu.NewWireUpdate(payload, base.SourceCtxID())
		normalized.SetSourceID(base.SourceID())
		owner.adoptFwdHandle(handle)
	}
	cache.sanitizedSource, cache.sanitizedWire = base, normalized
	return normalized, nil
}

// forwardOpaquePayload returns nil when treatment leaves the payload unchanged.
// owned MUST be true only for unpublished, exclusively owned materializations.
// Otherwise changed bytes borrow a read buffer: the caller MUST adopt the
// returned handle before dispatch and MUST NOT return it until readers finish.
// Errors return any borrowed handle here and hand out no buffer.
// RFC 4271 Section 5: "Unrecognized non-transitive optional attributes MUST be
// quietly ignored and not passed along to other BGP peers."
// RFC 4271 Section 5: "If a path with an unrecognized transitive optional attribute
// is accepted and passed to other BGP peers, then the unrecognized transitive
// optional attribute of that path MUST be passed, along with the path, to other
// BGP peers with the Partial bit in the Attribute Flags octet set to 1."
//
// RFC 4271 Section 4.3 attribute header (octet offsets):
//
//	0: flags | 1: code | 2: length (1 octet, or 2 with Extended Length) | value.
//
// Only flags and section length change; opaque values retain their received bytes.
func forwardOpaquePayload(payload []byte, owned bool) ([]byte, BufHandle, error) {
	sections, err := wire.ParseUpdateSections(payload)
	if err != nil {
		return nil, BufHandle{}, err
	}
	attrs := sections.Attrs(payload)
	attrStart := 4 + sections.WithdrawnLen()
	iter := attribute.NewAttrIterator(attrs)
	var out []byte
	var handle BufHandle
	written := 0
	for iter.Remaining() != 0 {
		start := iter.Offset()
		code, flags, _, ok := iter.Next()
		if !ok {
			returnReadBuffer(handle)
			return nil, BufHandle{}, fmt.Errorf("malformed attributes at forwarding boundary")
		}
		unknown := flags&attribute.FlagOptional != 0 && !code.Recognized()
		drop := unknown && flags&attribute.FlagTransitive == 0
		stamp := unknown && flags&attribute.FlagTransitive != 0 && flags&attribute.FlagPartial == 0
		if out == nil && (drop || stamp) {
			if owned {
				out = payload
				written = attrStart + start
			} else {
				handle = getReadBuf(len(payload) > message.MaxMsgLen-message.HeaderLen)
				out = handle.Buf
				if len(out) < len(payload) {
					returnReadBuffer(handle)
					handle = BufHandle{}
					out = make([]byte, len(payload)) // pool-fallback
				}
				written = copy(out, payload[:attrStart+start])
			}
		}
		if out == nil {
			continue
		}
		if drop {
			continue
		}
		n := iter.Offset() - start
		if !owned || written != attrStart+start {
			copy(out[written:], attrs[start:iter.Offset()])
		}
		if stamp {
			out[written] |= byte(attribute.FlagPartial)
		}
		written += n
	}
	if out == nil {
		return nil, BufHandle{}, nil
	}
	attrLen := written - attrStart
	// The compacted section cannot exceed the input's uint16 wire length.
	binary.BigEndian.PutUint16(out[attrStart-2:], uint16(attrLen)) //nolint:gosec // G115: bounded by parsed input
	nlri := sections.NLRI(payload)
	if !owned || written != attrStart+len(attrs) {
		copy(out[written:], nlri)
	}
	written += len(nlri)
	return out[:written], handle, nil
}

// buildFwdBody builds the rawBodies/updates for a single destination peer.
// Handles wire-level splitting (RFC 8654), zero-copy forwarding, and re-encode.
// Returns ok=false if this UPDATE cannot be sent to the peer (parse/split error),
// counted and logged here unless a second pass reports it (cache.rejudged). The
// caller MUST then send the withdrawal of its routes
// when result.withdraw says so, because the peer may hold an earlier version.
// The caller MUST pass effective bytes from forwardWire or buildForwardPayload
// and key cached results by that treatment, so a cache hit and a fresh build agree.
func buildFwdBody(
	peerWire *wireu.WireUpdate,
	maxMsgSize int,
	destCtxID bgpctx.ContextID,
	peer *Peer,
	peerAddr netip.Addr,
	cache *fwdParseCache,
	origin fwdPathOrigin,
) (result fwdBodyResult, ok bool) {
	result.rejudged = cache.rejudged
	updateSize := message.HeaderLen + len(peerWire.Payload())
	srcCtxID := peerWire.SourceCtxID()
	sameCtx := srcCtxID != 0 && destCtxID != 0 && srcCtxID == destCtxID

	// SINGLE point that decides a borrowed buffer's fate, whichever branch
	// borrowed it: the RFC 7911 Path Identifier rewrite in the raw branch, or
	// the RFC 6793 transcode in fwdUpdateForDestination. Both hand their bytes
	// to a forward-pool worker that writes them to TCP AFTER this call returns,
	// so on success the handle travels out on result for the caller to adopt
	// onto the ReceivedUpdate (adoptFwdHandle), and on any failure it goes
	// straight back to the pool. Never both -- a caller that sees ok=false never
	// adopts.
	var ownedBuf BufHandle
	defer func() {
		if ok {
			result.transcodeBuf = ownedBuf
			return
		}
		returnReadBuffer(ownedBuf)
	}()

	// Preserve the same-context raw-split path before any parse or re-encode.
	// RFC 7911 ADD-PATH and RFC 6793 ASN4 differences are encoded in ContextID,
	// so raw splitting is safe only when the source and destination IDs match.
	if sameCtx {
		// Matching contexts mean matching FRAMING, never a right to relay the
		// identifiers inside that framing. RFC 7911 Section 2 makes a
		// re-advertised route carry ze's own Path Identifier, and this is the
		// branch a route server between like-configured clients takes, so it is
		// the branch where relaying the source's identifier loses a route. The
		// rewrite is length-preserving and lands in a copy, so the split below
		// stays raw. A session that negotiated ADD-PATH for nothing gets a nil
		// patch and keeps its zero-copy forward.
		//
		// The ADD-PATH answer comes from peer.sendContext(), an atomic load, and
		// not from a registry lookup on destCtxID: sameCtx already says the two
		// IDs are one, and a peer sets and clears sendCtx beside sendCtxID
		// (peer.go). A re-negotiation between the forwardFacts snapshot and this
		// call nulls sendCtx, which reads as no ADD-PATH -- and those bytes are
		// bound for a session that is being torn down. The parsed branch below
		// takes the same reading for its split decision.
		bodyOut := peerWire.Payload()
		patched, patchBuf, patchErr := fwdRegenerateRawPathIDs(peerWire, peer.sendContext(), origin)
		if patchErr != nil {
			outcome := result.refuse(peerWire)
			if result.reportedLater() {
				return result, false
			}
			if errors.Is(patchErr, errFwdPathOriginIncomplete) {
				peer.recordForwardRefusal(forwardPathOriginMissing, peerWire)
				reportForwardPathOriginFailure(peerAddr.String(), patchErr)
				return result, false
			}
			peer.recordForwardRefusal(forwardBadAttributes, peerWire)
			fwdLogger().Warn("rewriting path identifiers for forward", "code", codeDoctorBGPForwardSuppressed,
				"fix", peerShowFix(peerAddr.String()), "peer", peerAddr, "outcome", outcome, "err", patchErr)
			return result, false
		}
		if patched != nil {
			bodyOut = patched
			ownedBuf = patchBuf
		}

		// Size is not the only reason to re-chunk. RFC 7606 Section 5.1: "An UPDATE
		// message MUST NOT contain more than one of the following: non-empty Withdrawn
		// Routes field, non-empty Network Layer Reachability Information field,
		// MP_REACH_NLRI attribute, and MP_UNREACH_NLRI attribute." Ze is the sender of
		// the bytes it relays, so a mixed shape received from a peer must be split before
		// it goes back out. The verdict is cached on the WireUpdate, which is shared
		// across this loop's destinations, so the common single-field UPDATE costs one
		// bool read and keeps the raw append below. The copy has the source's shape
		// byte for byte, so the source's cached verdict is the copy's verdict.
		switch {
		case updateSize > maxMsgSize || peerWire.MixesNLRIFields():
			srcCtx := bgpctx.Registry.Get(srcCtxID)
			maxBodySize := maxMsgSize - message.HeaderLen
			// The splitter reads a WireUpdate, so the rewritten payload gets one
			// here rather than on every forward.
			splitWire := peerWire
			if patched != nil {
				var rewritten wireu.WireUpdate
				wireu.InitWireUpdate(&rewritten, patched, srcCtxID)
				splitWire = &rewritten
			}
			splits, err := wireu.SplitWireUpdate(splitWire, maxBodySize, srcCtx)
			if err != nil {
				// RFC 8654 Section 4: an UPDATE still too big is not sent, and its
				// routes are withdrawn (refuseSplit carries the quote).
				result.refuseSplit(peerWire, maxMsgSize, peer, peerAddr, err)
				return result, false
			}
			for _, split := range splits {
				result.rawBodies = append(result.rawBodies, split.Payload())
			}
		case peerWire.MPAttributesTrail():
			// RFC 7606 Section 5.1: "The MP_REACH_NLRI or MP_UNREACH_NLRI attribute (if
			// present) SHALL be encoded as the very first path attribute in an UPDATE
			// message." Ze is the sender of what it relays, so a sender that put the MP
			// attribute elsewhere is corrected here; a compliant UPDATE never reaches this
			// branch and keeps the raw append below. The verdict shares the cached shape
			// read above, so it costs one bool read per destination. The rewrite only
			// moves attributes, so the path identifier copy, when there is one, has the
			// source's order and the source's verdict.
			reordered, reorderBuf, reorderErr := fwdReorderMPFirst(bodyOut)
			if reorderErr != nil {
				outcome := result.refuse(peerWire)
				if result.reportedLater() {
					return result, false
				}
				peer.recordForwardRefusal(forwardBadAttributes, peerWire)
				fwdLogger().Warn("forward MP attribute reorder failed", "code", codeDoctorBGPForwardSuppressed,
					"peer", peerAddr, "outcome", outcome, "err", reorderErr)
				return result, false
			}
			returnReadBuffer(ownedBuf)
			ownedBuf = reorderBuf
			result.rawBodies = append(result.rawBodies, reordered)
		default:
			result.rawBodies = append(result.rawBodies, bodyOut)
		}
	} else {
		if cache.update == nil || cache.wire != peerWire {
			var parseErr error
			cache.update, parseErr = message.UnpackUpdate(peerWire.Payload())
			if parseErr != nil {
				outcome := result.refuse(peerWire)
				if result.reportedLater() {
					return result, false
				}
				peer.recordForwardRefusal(forwardBadAttributes, peerWire)
				fwdLogger().Warn("parsing update for forward",
					"code", codeDoctorBGPForwardSuppressed,
					"peer", peerAddr, "outcome", outcome, "error", parseErr)
				return result, false
			}
			cache.wire = peerWire
		}

		// Context mismatch means source wire bytes may carry RFC 7911 path IDs
		// or RFC 6793 four-octet ASNs the destination did not negotiate. Convert
		// to destination-context UPDATE sections before applying RFC 8654 size
		// splitting so every emitted chunk is valid for the recipient.
		destUpdate, transcodeBuf, encodeErr := fwdUpdateForDestination(cache.update, srcCtxID, destCtxID, origin)
		if encodeErr != nil {
			outcome := result.refuse(peerWire)
			if result.reportedLater() {
				return result, false
			}
			peer.recordForwardRefusal(forwardFamilyFailed, peerWire)
			fwdLogger().Warn("encoding update for forward",
				"code", codeDoctorBGPForwardSuppressed,
				"peer", peerAddr, "outcome", outcome, "error", encodeErr)
			return result, false
		}
		// destUpdate aliases transcodeBuf zero-copy (see fwdUpdateForDestination).
		// The handle joins the one ownership point declared at the top of this
		// function, which decides its fate for both branches.
		ownedBuf = transcodeBuf

		// Same RFC 7606 Section 5.1 restriction as the raw branch above. This UPDATE is
		// ze's own composition -- fwdUpdateForDestination rebuilt its sections for the
		// destination context -- so emitting a mixed shape here is the plainer violation
		// of the two.
		switch {
		case destUpdate.Len(nil) > maxMsgSize || destUpdate.MixesNLRIFields():
			splitErr := fwdSplitParsedUpdate(destUpdate, maxMsgSize, peer.sendContext(), &result)
			if splitErr != nil {
				// RFC 8654 Section 4, as in the raw branch above. The chunks an earlier
				// field already produced go with the UPDATE: its routes are withdrawn
				// whole, so none of them may be announced beside that.
				result.updates = nil
				result.refuseSplit(peerWire, maxMsgSize, peer, peerAddr, splitErr)
				return result, false
			}
		case peerWire.MPAttributesTrail():
			// RFC 7606 Section 5.1, as in the raw branch above. The re-encode keeps the
			// source's attribute order (fwdReencodeMPAttributes re-frames in place and
			// wireu.TranscodeASPath appends AS4_PATH last), so the source's cached verdict
			// is this UPDATE's verdict and a compliant one pays one bool read.
			result.updates = append(result.updates, fwdMPFirstUpdate(destUpdate))
		default:
			result.updates = append(result.updates, destUpdate)
		}
	}

	result.supersedeKey = fwdSupersedeKey(result.rawBodies)
	return result, true
}

// fwdReorderMPFirst returns a copy of the UPDATE body payload whose path
// attributes are in the order message.WriteMPAttributesFirst writes, with every
// other byte unchanged. The copy lands in a read-pool buffer whose handle the
// caller owns, as fwdRegenerateRawPathIDs' does; a zero handle means the pool
// fell back to an allocation that needs no return.
//
// RFC 7606 Section 5.1: "The MP_REACH_NLRI or MP_UNREACH_NLRI attribute (if
// present) SHALL be encoded as the very first path attribute in an UPDATE
// message."
//
// UPDATE body offsets (w = withdrawn length, a = total attribute length):
//
//	0       2       2+w     4+w             4+w+a
//	+-------+-------+-------+---------------+-------------+
//	| w (2) | routes| a (2) | attributes(a) | NLRI        |
//	+-------+-------+-------+---------------+-------------+
func fwdReorderMPFirst(payload []byte) ([]byte, BufHandle, error) {
	if len(payload) < 4 {
		return nil, BufHandle{}, fmt.Errorf("reorder MP attributes: body of %d bytes: %w", len(payload), wireu.ErrUpdateMalformed)
	}
	attrStart := 4 + int(binary.BigEndian.Uint16(payload))
	if attrStart > len(payload) {
		return nil, BufHandle{}, fmt.Errorf("reorder MP attributes: withdrawn routes overrun the body: %w", wireu.ErrUpdateMalformed)
	}
	attrEnd := attrStart + int(binary.BigEndian.Uint16(payload[attrStart-2:]))
	if attrEnd > len(payload) {
		return nil, BufHandle{}, fmt.Errorf("reorder MP attributes: path attributes overrun the body: %w", wireu.ErrUpdateMalformed)
	}

	handle := getReadBuf(len(payload) > message.MaxMsgLen-message.HeaderLen)
	dst := handle.Buf
	if len(dst) < len(payload) {
		// pool-fallback, for the reason fwdRegenerateRawPathIDs takes one: a
		// collector-owned buffer is safe to alias into the async write without a
		// handle, and an allocation on the exhausted-pool path is the correct trade
		// against dropping a route.
		returnReadBuffer(handle)
		handle = BufHandle{}
		dst = make([]byte, len(payload))
	}
	dst = dst[:len(payload)]
	copy(dst[:attrStart], payload[:attrStart])
	message.WriteMPAttributesFirst(dst[attrStart:attrEnd], payload[attrStart:attrEnd])
	copy(dst[attrEnd:], payload[attrEnd:])
	return dst, handle, nil
}

// fwdMPFirstUpdate returns update with its path attributes in the order
// message.WriteMPAttributesFirst writes.
//
// RFC 7606 Section 5.1: "The MP_REACH_NLRI or MP_UNREACH_NLRI attribute (if
// present) SHALL be encoded as the very first path attribute in an UPDATE
// message."
//
// The withdrawn routes and NLRI keep aliasing update's sections, whose lifetime
// the caller already manages; only the attribute section is copied.
func fwdMPFirstUpdate(update *message.Update) *message.Update {
	attrs := make([]byte, len(update.PathAttributes))
	message.WriteMPAttributesFirst(attrs, update.PathAttributes)
	return &message.Update{
		WithdrawnRoutes: update.WithdrawnRoutes,
		PathAttributes:  attrs,
		NLRI:            update.NLRI,
	}
}

func fwdSplitParsedUpdate(update *message.Update, maxMsgSize int, sendCtx *bgpctx.EncodingContext, result *fwdBodyResult) error {
	splitter := message.GetSplitter()
	defer message.PutSplitter(splitter)
	// SplitCompliant rather than Split: this path also has to break up an UPDATE that
	// fits but carries more than one NLRI-bearing field (RFC 7606 Section 5.1).
	return splitter.SplitCompliant(update, maxMsgSize, sendCtx.AddPath, func(c *message.Update) error {
		result.updates = append(result.updates, &message.Update{
			WithdrawnRoutes: append([]byte(nil), c.WithdrawnRoutes...),
			PathAttributes:  append([]byte(nil), c.PathAttributes...),
			NLRI:            append([]byte(nil), c.NLRI...),
		})
		return nil
	})
}

// fwdUpdateForDestination re-encodes update for the destination encoding context.
//
// Lifetime contract (docs/architecture/memory/lifetime-contracts.md, contract A).
// The returned *message.Update ALIASES the returned BufHandle. message.UnpackUpdate
// is zero-copy: it keeps its input as rawData and slices WithdrawnRoutes, PathAttributes
// and NLRI out of that same array. fwdReencodeNLRIs returns its input unchanged when
// source and destination agree on RFC 7911 ADD-PATH, and fwdReencodeMPAttributes returns
// its input unchanged when nothing needed re-framing -- both the ordinary case here,
// because this branch is entered on an RFC 6793 ASN4 mismatch, not an ADD-PATH one. So
// every section of the result can point into the transcode buffer, and that buffer is
// written to TCP by a forward-pool worker long after this call returns.
//
// The caller therefore MUST NOT release the handle at end of call. It adopts it onto the
// ReceivedUpdate (adoptFwdHandle), which returns it exactly once at cache eviction. A
// zero handle means there is nothing to adopt: either no transcode ran, or the transcode
// wrote into a collector-owned buffer that needs no handle.
func fwdUpdateForDestination(update *message.Update, srcCtxID, destCtxID bgpctx.ContextID, origin fwdPathOrigin) (destUpdate *message.Update, transcodeBuf BufHandle, err error) {
	if srcCtxID == 0 || destCtxID == 0 || srcCtxID == destCtxID {
		return update, BufHandle{}, nil
	}

	srcCtx := bgpctx.Registry.Get(srcCtxID)
	if srcCtx == nil {
		return nil, BufHandle{}, fmt.Errorf("unknown source context ID: %d", srcCtxID)
	}
	destCtx := bgpctx.Registry.Get(destCtxID)
	if destCtx == nil {
		return nil, BufHandle{}, fmt.Errorf("unknown destination context ID: %d", destCtxID)
	}

	// RFC 6793 ASN width changes live in AS_PATH/AS4_PATH attributes. Transcode
	// the full payload first, then adjust NLRI ADD-PATH framing below.
	baseUpdate := update
	if srcCtx.ASN4() != destCtx.ASN4() {
		payload := update.RawData()
		if payload == nil {
			payload = fwdPackUpdateBody(update)
		}

		// wireu.TranscodeASPath bounds-checks dst and refuses an undersized buffer.
		// Size dst to twice the payload plus slack, which leaves headroom for
		// appending AS4_PATH and AS4_AGGREGATOR, and take the smallest pool class
		// holding it.
		need := len(payload)*2 + 1024
		var handle BufHandle
		switch {
		case need <= message.MaxMsgLen:
			handle = getReadBuf(false)
		case need <= message.ExtMsgLen:
			handle = getReadBuf(true)
		}
		dst := handle.Buf
		if dst == nil {
			// pool-fallback: the requirement is above the largest pool class, or the
			// read pools are at budget. A collector-owned buffer is safe to alias into
			// the async write without a handle, which is exactly how this site worked
			// before it was pooled, so falling back never drops a route.
			dst = make([]byte, need)
		}

		// SINGLE return point for handle. It goes back to the pool here unless
		// ownership leaves with the successful return below, where the caller adopts
		// it. Zeroing the named handle on error first means no future edit can hand a
		// buffer out beside an error and have it returned twice.
		defer func() {
			if err != nil {
				transcodeBuf = BufHandle{}
			}
			if transcodeBuf.Buf == nil {
				returnReadBuffer(handle)
			}
		}()

		n, transErr := wireu.TranscodeASPath(dst, payload, srcCtx.ASN4(), destCtx.ASN4())
		if transErr != nil {
			return nil, BufHandle{}, fmt.Errorf("path attributes: %w", transErr)
		}
		if n > 0 {
			transcoded, unpackErr := message.UnpackUpdate(dst[:n])
			if unpackErr != nil {
				return nil, BufHandle{}, fmt.Errorf("transcoded update: %w", unpackErr)
			}
			// The parse is zero-copy, so baseUpdate now aliases dst. Carry the handle
			// out only when dst came from the pool; a collector-owned dst keeps the
			// zero handle and is kept alive by the reference in baseUpdate.
			baseUpdate = transcoded
			transcodeBuf = handle
		}
	}

	// One memo for every section of this UPDATE, so the identifier a withdrawn
	// route leaves under is the one its announcement left under: both sections
	// ask the same table with the same ingress key. Every announcement is
	// re-encoded before any withdrawal, because a withdrawal only looks its
	// identifier up and would miss a path this UPDATE announces for the first
	// time. The split's RFC 4271 Section 4.3 dedup compares these identifiers,
	// and prepareFwdProvenance mirrors it on the received ones
	// (fwdRegenerateRawPathIDs keeps the same order on the raw rail).
	memo := fwdPathIDMemo{origin: origin}

	announced, err := fwdReencodeNLRIs(baseUpdate.NLRI, family.IPv4Unicast, srcCtx, destCtx, &memo, false)
	if err != nil {
		return nil, BufHandle{}, fmt.Errorf("nlri: %w", err)
	}
	attrs, err := fwdReencodeMPAttributes(baseUpdate.PathAttributes, srcCtx, destCtx, &memo, false)
	if err != nil {
		return nil, BufHandle{}, fmt.Errorf("multiprotocol attributes: %w", err)
	}
	withdrawn, err := fwdReencodeNLRIs(baseUpdate.WithdrawnRoutes, family.IPv4Unicast, srcCtx, destCtx, &memo, true)
	if err != nil {
		return nil, BufHandle{}, fmt.Errorf("withdrawn routes: %w", err)
	}
	attrs, err = fwdReencodeMPAttributes(attrs, srcCtx, destCtx, &memo, true)
	if err != nil {
		return nil, BufHandle{}, fmt.Errorf("multiprotocol attributes: %w", err)
	}

	return &message.Update{
		WithdrawnRoutes: withdrawn,
		PathAttributes:  attrs,
		NLRI:            announced,
	}, transcodeBuf, nil
}

// ownOverflowBodies makes an item's payload bytes its own before it enters the
// forward worker's overflow queue.
//
// A fast-path item aliases the source cache entry's buffers safely: it reaches
// the channel and drains in microseconds. An overflow item cannot. It sits in
// w.overflow for as long as the destination stays behind, and the recent-update
// cache's safety valve force-evicts a passed-over entry after the valve elapses
// (recent_cache.go runGapScan -> evictLocked: 5 minutes, or 30 seconds while the
// read pool is under pressure). Eviction returns exactly the memory these bodies
// point into -- poolBuf, the EBGP patched slots, and every per-forward handle
// adopted onto the entry -- and the retain the item holds does not protect it,
// because isGapEvictable force-evicts precisely the entries that still have
// consumers. The worker would then write another session's bytes to the peer.
// See plan/spec-fixit-forward-rail-initial-sync-ordering.md D-5.
//
// The copy goes into the tier 2 MixedBufMux handle the item already holds, which
// is sized and byte-budgeted for exactly these bytes and was until now an
// accounting token over borrowed memory. When there is no handle (mux absent,
// congestion denial, or pool exhaustion) or the bodies do not fit one, the copy
// goes on the heap: an allocation on the exhausted-pool path is the correct
// trade against sending wrong bytes, and no route is dropped either way. The
// handle stays with the item, so releaseItem returns it exactly once as before.
func ownOverflowBodies(item *fwdItem) {
	// The constructor bounds groups to two non-nesting children. Each child's
	// manifest and private encoded bytes remain its own, under the parent hold.
	for i := range item.policyRemovals {
		removal := &item.policyRemovals[i]
		child := policyRemovalItem(item, removal)
		ownOverflowBodies(&child)
		removal.rawBodies, removal.updates = child.rawBodies, child.updates
	}
	// The export input borrows the same read buffer the valve recycles, and
	// the sent event of this item reads it after the wait.
	item.prePolicy.own()
	total := 0
	for _, b := range item.rawBodies {
		total += len(b)
	}
	for _, u := range item.updates {
		total += len(u.WithdrawnRoutes) + len(u.PathAttributes) + len(u.NLRI)
	}
	if total == 0 {
		return
	}

	dst := item.overflowBuf.Buf
	if len(dst) < total {
		dst = make([]byte, total)
	}
	off := 0
	own := func(src []byte) []byte {
		if len(src) == 0 {
			return nil
		}
		n := copy(dst[off:], src)
		out := dst[off : off+n]
		off += n
		return out
	}

	if len(item.rawBodies) > 0 {
		// A fresh header slice, never a write into the caller's: one [][]byte is
		// shared across every destination of an UPDATE through the forward body
		// cache (reactor_api_forward.go, forward_rs.go), so re-pointing in place
		// would repoint the other destinations' items too.
		bodies := make([][]byte, len(item.rawBodies))
		for i, b := range item.rawBodies {
			bodies[i] = own(b)
		}
		item.rawBodies = bodies
	}

	if len(item.updates) > 0 {
		// Same sharing, and the sections alias the entry's read buffer or the
		// transcode handle adopted onto it. rawData is not carried: nothing on
		// the send path reads it (RawData has one caller, fwdUpdateForDestination,
		// which ran before this item was built).
		updates := make([]*message.Update, len(item.updates))
		for i, u := range item.updates {
			updates[i] = &message.Update{
				WithdrawnRoutes: own(u.WithdrawnRoutes),
				PathAttributes:  own(u.PathAttributes),
				NLRI:            own(u.NLRI),
			}
		}
		item.updates = updates
	}
}

func fwdPackUpdateBody(update *message.Update) []byte {
	body := make([]byte, 2+len(update.WithdrawnRoutes)+2+len(update.PathAttributes)+len(update.NLRI))
	off := 0
	binary.BigEndian.PutUint16(body[off:], uint16(len(update.WithdrawnRoutes))) //nolint:gosec // UPDATE body length fields are BGP-bounded.
	off += 2
	off += copy(body[off:], update.WithdrawnRoutes)
	binary.BigEndian.PutUint16(body[off:], uint16(len(update.PathAttributes))) //nolint:gosec // UPDATE body length fields are BGP-bounded.
	off += 2
	off += copy(body[off:], update.PathAttributes)
	copy(body[off:], update.NLRI)
	return body
}

// fwdReencodeMPAttributes re-frames the NLRIs of MP_UNREACH_NLRI when withdraw
// is true and of MP_REACH_NLRI when it is false, and copies every other
// attribute unchanged. fwdUpdateForDestination calls it once per kind so every
// announcement takes its identifier before any withdrawal looks one up.
func fwdReencodeMPAttributes(attrs []byte, srcCtx, destCtx *bgpctx.EncodingContext, memo *fwdPathIDMemo, withdraw bool) ([]byte, error) {
	selected := attribute.AttrMPReachNLRI
	if withdraw {
		selected = attribute.AttrMPUnreachNLRI
	}
	var out []byte
	changed := false
	for off := 0; off < len(attrs); {
		flags, code, length, hdrLen, err := attribute.ParseHeader(attrs[off:])
		if err != nil {
			return nil, err
		}
		end := off + hdrLen + int(length)
		if end > len(attrs) {
			return nil, fmt.Errorf("attribute %s length exceeds buffer", code)
		}

		value := attrs[off+hdrLen : end]
		newValue := value
		// Each pass rewrites only the MP attribute it selected; every other
		// attribute, the other MP attribute included, is copied as it stands.
		if code == selected {
			// Only MP_REACH and MP_UNREACH carry NLRI framing that this conversion rewrites.
			//exhaustive:ignore
			switch code {
			case attribute.AttrMPReachNLRI:
				mp, err := attribute.ParseMPReachNLRI(value)
				if err != nil {
					return nil, err
				}
				fam := family.Family{AFI: family.AFI(mp.AFI), SAFI: family.SAFI(mp.SAFI)}
				reencoded, err := fwdReencodeNLRIs(mp.NLRI, fam, srcCtx, destCtx, memo, false)
				if err != nil {
					return nil, err
				}
				if len(reencoded) != len(mp.NLRI) || (len(reencoded) > 0 && &reencoded[0] != &mp.NLRI[0]) {
					mp.NLRI = reencoded
					newValue = make([]byte, mp.Len())
					mp.WriteTo(newValue, 0)
				}
			case attribute.AttrMPUnreachNLRI:
				mp, err := attribute.ParseMPUnreachNLRI(value)
				if err != nil {
					return nil, err
				}
				fam := family.Family{AFI: family.AFI(mp.AFI), SAFI: family.SAFI(mp.SAFI)}
				reencoded, err := fwdReencodeNLRIs(mp.NLRI, fam, srcCtx, destCtx, memo, true)
				if err != nil {
					return nil, err
				}
				if len(reencoded) != len(mp.NLRI) || (len(reencoded) > 0 && &reencoded[0] != &mp.NLRI[0]) {
					mp.NLRI = reencoded
					newValue = make([]byte, mp.Len())
					mp.WriteTo(newValue, 0)
				}
			default:
				// Other attributes do not carry NLRI framing and need no context conversion.
			}
		}

		if len(newValue) != len(value) || (len(newValue) > 0 && &newValue[0] != &value[0]) {
			if !changed {
				out = append(out, attrs[:off]...)
			}
			hdr := make([]byte, 4)
			n := attribute.WriteHeaderTo(hdr, 0, flags, code, uint16(len(newValue))) //nolint:gosec // BGP attr value length is bounded by uint16.
			out = append(out, hdr[:n]...)
			out = append(out, newValue...)
			changed = true
		} else if changed {
			out = append(out, attrs[off:end]...)
		}
		off = end
	}
	if !changed {
		return attrs, nil
	}
	return out, nil
}

func fwdReencodeNLRIs(data []byte, fam family.Family, srcCtx, destCtx *bgpctx.EncodingContext, memo *fwdPathIDMemo, withdraw bool) ([]byte, error) {
	srcAddPath := srcCtx.AddPath(fam)
	destAddPath := destCtx.AddPath(fam)
	if len(data) == 0 || (!srcAddPath && !destAddPath) {
		return data, nil
	}

	// RFC 7911 path IDs are present per family and direction. Re-frame each NLRI
	// before size splitting so message.Splitter sees destination-context bytes.
	//
	// A destination that reads path IDs gets ze's own, never the source's (RFC
	// 7911 Section 2), so this runs even when both contexts frame alike and only
	// the value changes. What the ingress path is keyed on follows what the
	// SOURCE framed. A source that negotiated no ADD-PATH sends every prefix
	// under identifier 0, so one key and one identifier serve that source's whole
	// session, which is what separates two such sources at the destination. A
	// source that did negotiate it names a path by (identifier, prefix), so each
	// pair is keyed and freed on its own withdraw (forward_path_id.go).
	split := nlrisplit.Get(fam)
	if withdraw {
		split = nlrisplit.GetWithdraw(fam)
	}
	if split == nil {
		return nil, nlrisplit.ErrUnsupported
	}
	count, err := split(data, srcAddPath, nil)
	if err != nil {
		return nil, err
	}
	size := len(data)
	if srcAddPath {
		size -= count * 4
	}
	if destAddPath {
		size += count * 4
	}
	out := make([]byte, size)
	off := 0
	var keyErr error
	_, err = split(data, srcAddPath, func(raw []byte) bool {
		if keyErr != nil {
			return true
		}
		var received uint32
		if srcAddPath {
			received = binary.BigEndian.Uint32(raw[:4])
			raw = raw[4:]
		}
		if destAddPath {
			var id uint32
			var known bool
			if srcAddPath {
				id, known, keyErr = memo.framed(fam, received, raw, withdraw)
				if keyErr != nil {
					return true
				}
			} else {
				id, known = memo.unframed(withdraw)
			}
			// A withdrawal of a path with no source mapping leaves as the
			// reserved placeholder; the final writer resolves or drops it.
			if !known {
				id = fwdPathIDUnassigned
			}
			binary.BigEndian.PutUint32(out[off:off+4], id)
			off += 4
		}
		off += copy(out[off:], raw)
		return true
	})
	if err != nil {
		return nil, err
	}
	if keyErr != nil {
		return nil, keyErr
	}
	return out, nil
}
