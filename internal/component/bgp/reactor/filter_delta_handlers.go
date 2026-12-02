// Design: docs/architecture/core-design.md -- generic attribute modification handlers
// RFC: standards/rfc/short/rfc4271.md -- path attribute flags and the Extended Length header class (Section 4.3)
// RFC: standards/rfc/short/rfc4456.md -- ORIGINATOR_ID set-if-absent and CLUSTER_LIST prepend (Section 8)
// RFC: standards/rfc/short/rfc4760.md -- MP_REACH_NLRI value layout (Section 3)
// RFC: standards/rfc/short/rfc7606.md -- the attribute-discard action a marker records (Section 7.7)
// RFC: standards/rfc/drafts/draft-mangin-idr-attr-tombstone-00.txt -- ATTR_TOMBSTONE flags (Section 4.2) and the rebuild marker (Section 5.1)
// Related: filter_library.go -- rewriteLibrary records the AttrModSet and AttrModSuppress ops these handlers consume
// Related: forward_build.go -- buildModifiedPayload dispatches to registered handlers

package reactor

import (
	"time"

	"github.com/ze-software/ze/internal/component/bgp/filterapi"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// lastSetOrSuppress is the package-local spelling of filterapi.LastSetOrSuppress.
//
// The fold moved to filterapi so the community and OTC handlers, which live in
// plugin packages and cannot see this one, apply the SAME rule instead of each
// re-deriving it. Two of the three re-derivations had already lost the Suppress
// case (see the filterapi doc comment).
func lastSetOrSuppress(ops []filterapi.AttrOp) (idx int, suppress bool) {
	return filterapi.LastSetOrSuppress(ops)
}

// keepOrDrop finishes a plan that has no modification to make: the source
// attribute is emitted unchanged when it exists, and nothing is emitted when it
// does not.
//
// KeepAll rather than a rebuilt copy, because rebuilding decides the header size
// class afresh and would normalize a legal-but-unusual source header, moving a
// byte on the wire for a route nobody asked to change. It is also the cheapest
// outcome: a verbatim slot coalesces into the surrounding copy run.
func keepOrDrop(p *filterapi.AttrPlan) {
	if p.Source() == nil {
		p.Drop()
		return
	}
	p.KeepAll()
}

// genericAttrSetHandler returns an AttrModHandler that supports AttrModSet for any
// attribute code. On Set it emits the operation's value bytes under a fresh header;
// on Suppress it drops the attribute; with neither it keeps the source unchanged.
//
// This enables the policy filter text-delta-to-wire bridge for attributes that don't
// have specialized handlers (community types and OTC have their own).
func genericAttrSetHandler(flags, code byte) filterapi.AttrModHandler {
	return func(p *filterapi.AttrPlan) {
		setIdx, suppress := lastSetOrSuppress(p.Ops())

		// Suppress: emit nothing, removing the attribute.
		if setIdx >= 0 && suppress {
			p.Drop()
			return
		}
		if setIdx < 0 {
			keepOrDrop(p)
			return
		}

		// The operation's bytes are named, not copied: they already exist in the
		// accumulator and stay valid for the whole rebuild.
		p.Op(setIdx)
		outputFlags := flags
		const optionalTransitive = byte(attribute.FlagOptional | attribute.FlagTransitive)
		if flags&optionalTransitive == optionalTransitive {
			// RFC 4271 Section 5: "If a path with a recognized, transitive optional attribute
			// is accepted and passed along to other BGP peers and the Partial bit in the
			// Attribute Flags octet is set to 1 by some previous AS, it MUST NOT be set back
			// to 0 by the current AS."
			if source := p.Source(); len(source) > 0 {
				outputFlags |= source[0] & byte(attribute.FlagPartial)
			}
		}
		p.Emit(outputFlags, code)
	}
}

// Attribute flags per RFC 4271 Section 4.3:
//   - 0x40 = Well-known, Transitive (ORIGIN, AS_PATH, NEXT_HOP, LOCAL_PREF, ATOMIC_AGGREGATE)
//   - 0x80 = Optional, Non-transitive (MED)
//   - 0xC0 = Optional, Transitive (AGGREGATOR, ORIGINATOR_ID, CLUSTER_LIST)

// genericAttrCodes lists attribute codes that need generic set handlers.
// Community types (8, 16, 32) and OTC (35) already have specialized handlers
// registered by their plugins.
var genericAttrCodes = []struct {
	code  attribute.AttributeCode
	flags byte
}{
	{attribute.AttrOrigin, 0x40},          // Well-known mandatory
	{attribute.AttrASPath, 0x40},          // Well-known mandatory
	{attribute.AttrAS4Path, 0xC0},         // Optional transitive (RFC 6793)
	{attribute.AttrNextHop, 0x40},         // Well-known mandatory
	{attribute.AttrMED, 0x80},             // Optional non-transitive
	{attribute.AttrLocalPref, 0x40},       // Well-known (IBGP)
	{attribute.AttrAtomicAggregate, 0x40}, // Well-known discretionary
	{attribute.AttrAggregator, 0xC0},      // Optional transitive
	{attribute.AttrAS4Aggregator, 0xC0},   // Optional transitive (RFC 6793 Section 3)
	{attribute.AttrOriginatorID, 0x80},    // Optional non-transitive (RFC 4456)
	{attribute.AttrClusterList, 0x80},     // Optional non-transitive (RFC 4456)
	{attribute.AttrAIGP, 0x80},            // Optional NON-transitive (RFC 7311 Section 3)
	{attribute.AttrPrefixSID, 0xC0},       // Optional transitive (RFC 8669)
}

// originatorIDHandler handles ORIGINATOR_ID (type 9, RFC 4456 Section 8).
// AttrModSet: set only if the attribute is absent in the source. If already present,
// the existing value is kept unchanged (the original originator is preserved).
func originatorIDHandler() filterapi.AttrModHandler {
	return func(p *filterapi.AttrPlan) {
		// One fold, read by both branches below: this runs once per destination
		// per route, so the scan is not repeated.
		_, suppress := filterapi.LastSetOrSuppress(p.Ops())

		// RFC 4456 Section 8: "the ORIGINATOR_ID SHOULD NOT be changed" by a
		// reflector that finds one already present.
		//
		// A Suppress operation is REFUSED here rather than honored, for the same
		// reason as OTC (plugins/role/otc.go): RFC4456-8-4 is a gated MUST, the
		// ORIGINATOR_ID value "MUST be preserved unchanged through the
		// reflection chain", and removing the attribute is a change.
		//
		// But it is refused OUT LOUD. Reading Set alone discarded the operation
		// in silence, which is precisely how the community handler shipped a
		// live fail-open: consumed, ignored, re-emitted, nothing said
		// (ai/rules/evidence.md). No producer suppresses code 9 today.
		if p.Source() != nil {
			if suppress {
				report.RaiseErrorFixOnce(reportSourceBGP, diagnostic.CodeDoctorPluginRequestRefused, "ORIGINATOR_ID",
					"BGP refused to remove an existing ORIGINATOR_ID. Check the filter that requested suppression. The route keeps its original identifier.", exampleShowErrors, time.Minute)
				fwdLogger().Warn("ORIGINATOR_ID suppression refused: RFC 4456 Section 8 requires the value to be preserved unchanged through the reflection chain",
					"code", diagnostic.CodeDoctorPluginRequestRefused, "fix", exampleShowErrors, "attribute-code", int(attribute.AttrOriginatorID))
			}
			p.KeepAll()
			return
		}
		// Absent source: a Suppress means the attribute must not be created. The
		// preservation clause above does not reach here, because there is
		// nothing yet to preserve.
		if suppress {
			p.Drop()
			return
		}
		for i, op := range p.Ops() {
			if op.Action != filterapi.AttrModSet || len(op.Buf) != 4 {
				continue
			}
			p.Op(i)
			// Flags: 0x80 = Optional, Non-transitive (RFC 4456).
			p.Emit(0x80, byte(attribute.AttrOriginatorID))
			return
		}
		p.Drop()
	}
}

// clusterListHandler handles CLUSTER_LIST (type 10, RFC 4456 Section 8).
// AttrModPrepend: prepends a 4-byte cluster-id before any existing cluster-list values.
// AttrModSet: replaces the entire cluster-list.
//
// The prepend path is a fragment list: the new cluster-ids come from their
// operation buffers and the existing list is named where it already sits, so a
// long cluster list is never copied into an intermediate.
func clusterListHandler() filterapi.AttrModHandler {
	code := byte(attribute.AttrClusterList)
	return func(p *filterapi.AttrPlan) {
		ops := p.Ops()
		setIdx := -1
		prepends := 0
		for i := range ops {
			switch {
			case ops[i].Action == filterapi.AttrModSet:
				setIdx = i
			case ops[i].Action == filterapi.AttrModPrepend && len(ops[i].Buf) == 4:
				prepends++
			}
		}

		// Suppress removes the attribute outright, and it beats a prepend the
		// same way it does in aspathHandler below: the last Set-or-Suppress
		// decides whether the attribute exists at all, and a prepend only shapes
		// one that does. Without this branch a lone Suppress left setIdx at -1
		// and prepends at 0, so keepOrDrop re-emitted the source CLUSTER_LIST
		// and the operation was discarded in silence -- the same fail-open the
		// community handler shipped for `session { community { send ... } }`.
		// CLUSTER_LIST is Optional Non-transitive, so removing it is legal and
		// no RFC 4456 preservation clause applies to the LIST itself.
		if sIdx, suppress := filterapi.LastSetOrSuppress(ops); sIdx >= 0 && suppress {
			p.Drop()
			return
		}

		// Set overrides everything.
		if setIdx >= 0 {
			p.Op(setIdx)
			p.Emit(0x80, code) // Optional, Non-transitive
			return
		}
		if prepends == 0 {
			keepOrDrop(p)
			return
		}

		for i := range ops {
			if ops[i].Action == filterapi.AttrModPrepend && len(ops[i].Buf) == 4 {
				p.Op(i)
			}
		}
		if val := p.Value(); len(val) > 0 {
			p.Keep(0, len(val))
		}
		p.Emit(0x80, code)
	}
}

// mpReachNextHopHandler handles next-hop rewriting inside MP_REACH_NLRI
// (type 14, RFC 4760 Section 3).
//
// The op Buf carries the new next-hop bytes (16 bytes for an IPv6 global
// address, or 32 bytes for a global + link-local pair per RFC 2545). This is the
// handler the fragment model was generalized from: the AFI/SAFI header and the
// whole NLRI tail are NAMED where they already sit, one synthesized byte carries
// the new next-hop length, and the next-hop itself comes from its operation
// buffer. The NLRI tail is therefore copied exactly once, straight into the
// output, however many prefixes the route carries.
//
// If the source attribute is absent or its value is too short to parse, the
// handler emits nothing: MP_REACH_NLRI carries the route's NLRI itself, so the
// rewrite only makes sense when a source attribute already exists.
//
// Only AttrModSet ops are honored (last-wins). AttrModSuppress on a
// MP_REACH_NLRI would strip the entire route, which is a withdraw -- that is
// expressed via ModAccumulator.SetWithdraw(), not via this handler.
// A Set with an empty buffer is a real rewrite for a family without next hops,
// not an absent operation. Such a family acquires a next hop only from a 4- or
// 16-octet Set, which applyNextHopFamily records for a FlowSpec redirect-to-IP
// route alone; it has cleared every other Set to empty by then, and a Set of
// any other width is written as the empty field.
//
// An AttrModReplaceNLRI op replaces the NLRI field and keeps AFI, SAFI and the
// next hop (or the next hop a Set writes). An empty replacement drops the
// attribute, because every NLRI it carried was refused.
func mpReachNextHopHandler() filterapi.AttrModHandler {
	return func(p *filterapi.AttrPlan) {
		val := p.Value()
		noNextHop := false
		if len(val) >= 3 {
			fam := family.Family{AFI: family.AFI(uint16(val[0])<<8 | uint16(val[1])), SAFI: family.SAFI(val[2])}
			noNextHop = !fam.NeedsNextHop()
		}
		// Pick the last Set op, and the last NLRI replacement.
		setIdx := -1
		ops := p.Ops()
		for i := range ops {
			if ops[i].Action == filterapi.AttrModSet && (len(ops[i].Buf) > 0 || noNextHop) {
				setIdx = i
			}
		}
		nlriIdx := lastReplaceNLRI(ops)

		// No rewrite requested: keep the source unchanged.
		if setIdx < 0 && nlriIdx < 0 {
			keepOrDrop(p)
			return
		}
		// Every NLRI of the attribute was dropped. An MP_REACH_NLRI announcing
		// nothing is never written, so the attribute goes.
		if nlriIdx >= 0 && len(ops[nlriIdx].Buf) == 0 {
			p.Drop()
			return
		}

		// Cannot construct MP_REACH_NLRI from nothing -- the NLRI portion lives
		// in the source attribute value.
		src := p.Source()
		if src == nil {
			p.Drop()
			return
		}

		// Value layout: AFI(2) + SAFI(1) + NHLen(1) + NH(NHLen) + Reserved(1) + NLRI.
		if len(val) < 5 {
			p.Drop()
			return
		}
		nhLen := int(val[3])
		nhEnd := 4 + nhLen
		if nhEnd+1 > len(val) { // +1 for the reserved byte
			p.Drop()
			return
		}

		// The shared profile owns complete-field width admission, including
		// the six generic fallback widths when no family table is declared.
		// An unsupported final Set retains the received field; it does not
		// revive a preceding replacement. RFC 4760 Section 3 identifies the
		// encoding by the source AFI/SAFI, not by a replacement's contents.
		nextHopKept := setIdx < 0
		newNHLen := nhLen
		if !nextHopKept {
			newNHLen = len(ops[setIdx].Buf)
		}
		switch {
		case nextHopKept:
		case noNextHop && (newNHLen == 4 || newNHLen == 16):
			// FlowSpec carries an address only as a redirect-to-IP target,
			// which applyNextHopFamily alone writes (a 4- or 16-octet
			// address, draft-simpson-idr-flowspec-redirect-02 Section 3).
		case noNextHop && newNHLen != 0:
			// Any other width is no redirect target, so it fails closed to the
			// RFC 8955 Section 4 zero length: "the Length of the Next-Hop
			// Network Address MUST be set to 0". Keeping the received field
			// would send an address no destination decision chose.
			newNHLen = 0
			nextHopKept = nhLen == 0
		case noNextHop:
			nextHopKept = nhLen == 0
		case !familyAdmitsNextHopOctets(val, newNHLen):
			nextHopKept = true
		}
		if nextHopKept && nlriIdx < 0 {
			p.KeepAll()
			return
		}

		// RFC 4760 Section 3: "Address Family Identifier (2 octets)", then
		// "Subsequent Address Family Identifier (1 octet)", "Length of Next Hop
		// Network Address (1 octet)", "Network Address of Next Hop (variable)",
		// "Reserved (1 octet)" and "Network Layer Reachability Information
		// (variable)".
		//
		//	+0 AFI(2) +2 SAFI(1) +3 NHLen(1) +4 NH(NHLen) +nhEnd Reserved(1) +nhEnd+1 NLRI
		if nextHopKept {
			p.Keep(0, nhEnd) // AFI + SAFI + length + next hop, already on the wire
		} else {
			p.Keep(0, 3)              // AFI + SAFI, already on the wire
			p.NewByte(byte(newNHLen)) // the one byte that exists nowhere else
			if newNHLen != 0 {
				p.Op(setIdx) // the new next-hop
			}
		}
		if nlriIdx < 0 {
			p.Keep(nhEnd, len(val)-nhEnd)
		} else {
			p.Keep(nhEnd, 1) // Reserved
			p.Op(nlriIdx)    // the NLRI the filter kept
		}

		// The source flags carry the attribute's optional/transitive bits; Emit
		// decides the Extended Length bit from the FINAL value length, which is
		// what a next-hop that grows or shrinks across the 255-octet boundary
		// needs (RFC 4271 Section 4.3).
		p.Emit(src[0], byte(attribute.AttrMPReachNLRI))
	}
}

// familyAdmitsNextHopOctets reports whether the AFI and SAFI at the head of an
// MP_REACH_NLRI value admit a Next Hop field of octets. The profile owns both
// the generic six-width contract and the family's declared table. val MUST
// hold at least three octets.
func familyAdmitsNextHopOctets(val []byte, octets int) bool {
	profile := attribute.MPNextHopProfile(attribute.AFI(uint16(val[0])<<8|uint16(val[1])), attribute.SAFI(val[2]))
	return profile.AdmitsNextHopOctets(octets)
}

// lastReplaceNLRI returns the index of the last AttrModReplaceNLRI op, or -1.
func lastReplaceNLRI(ops []filterapi.AttrOp) int {
	idx := -1
	for i := range ops {
		if ops[i].Action == filterapi.AttrModReplaceNLRI {
			idx = i
		}
	}
	return idx
}

// mpUnreachNLRIHandler rewrites the Withdrawn Routes field of MP_UNREACH_NLRI
// (type 15) from an AttrModReplaceNLRI op, keeping AFI and SAFI.
//
// An empty replacement drops the attribute rather than writing one with no
// withdrawn routes. RFC 4724 Section 2: "For any other address family, it is an
// UPDATE message that contains only the MP_UNREACH_NLRI attribute [BGP-MP] with
// no withdrawn routes for that <AFI, SAFI>." That is the End-of-RIB marker, which
// the source never sent.
func mpUnreachNLRIHandler() filterapi.AttrModHandler {
	return func(p *filterapi.AttrPlan) {
		ops := p.Ops()
		idx := lastReplaceNLRI(ops)
		if idx < 0 {
			keepOrDrop(p)
			return
		}
		src := p.Source()
		if src == nil {
			p.Drop()
			return
		}
		if len(p.Value()) < 3 {
			p.Drop()
			return
		}
		if len(ops[idx].Buf) == 0 {
			p.Drop()
			return
		}
		// RFC 4760 Section 4: "Address Family Identifier (2 octets)",
		// "Subsequent Address Family Identifier (1 octet)", "Withdrawn Routes
		// (variable)".
		//
		//	+0 AFI(2) +2 SAFI(1) +3 Withdrawn Routes
		p.Keep(0, 3)
		p.Op(idx)
		p.Emit(src[0], byte(attribute.AttrMPUnreachNLRI))
	}
}

// aspathHandler handles AS_PATH (type 2) with support for AttrModPrepend.
// Prepend adds the AS numbers of every prepend operation to the front of the
// base path: the Set value when one is present, otherwise the source value.
// Set replaces the entire attribute (via genericAttrSetHandler fallback).
//
// Each prepend operation is one AS_SEQUENCE segment as prependASPathOps writes
// it, encoded at the width of the payload it joins. The handler takes only the
// AS numbers out of it and lays them out the way attribute.ASPath.Prepend does
// one AS at a time, which is what the AS4_PATH derivation beside it
// (prependAS4PathValue) uses, so the two attributes agree on the segments.
//
// RFC 4271 Section 5.1.2: "if the first path segment of the AS_PATH is of type
// AS_SEQUENCE, the local system prepends its own AS number as the last element
// of the sequence (put it in the leftmost position with respect to the position
// of octets in the protocol message).  If the act of prepending will cause an
// overflow in the AS_PATH segment (i.e., more than 255 ASes), it SHOULD prepend
// a new segment of type AS_SEQUENCE and prepend its own AS number to this new
// segment."
//
// RFC 4271 Section 5.1.2: "if the first path segment of the AS_PATH is of type
// AS_SET, the local system prepends a new path segment of type AS_SEQUENCE to
// the AS_PATH, including its own AS number in that segment."
//
// RFC 4271 Section 5.1.2: "if the AS_PATH is empty, the local system creates a
// path segment of type AS_SEQUENCE, places its own AS into that segment, and
// places that segment into the AS_PATH."
func aspathHandler() filterapi.AttrModHandler {
	setHandler := genericAttrSetHandler(0x40, byte(attribute.AttrASPath))

	return func(p *filterapi.AttrPlan) {
		ops := p.Ops()
		count, width, ok := prependASNCount(ops)
		if !ok {
			p.Fail()
			return
		}
		if count == 0 {
			// No prepend: delegate to the generic set handler.
			setHandler(p)
			return
		}

		setIdx, suppress := lastSetOrSuppress(ops)
		if setIdx >= 0 && suppress {
			p.Drop()
			return
		}

		// The base path: the Set value when one is present, otherwise the
		// source value where it already sits. A generator Set has no bytes to
		// read here, so its first segment cannot be joined.
		var base []byte
		baseKnown := true
		if setIdx >= 0 {
			base = ops[setIdx].Buf
			baseKnown = ops[setIdx].GenIdx == 0
		} else {
			base = p.Value()
		}

		room := 0
		if baseKnown && leadingSequence(base, width) {
			room = attribute.MaxASPathSegmentLength - int(base[1])
		}
		joined := min(count, room)

		// The AS numbers that do not fit the leading sequence go into new
		// AS_SEQUENCE segments in front of it. Prepending one AS at a time
		// fills each new segment to 255 before the next one opens to its left,
		// so the leftmost segment is the partial one.
		rest := count - joined
		emitted := 0
		for rest > 0 {
			n := (rest-1)%attribute.MaxASPathSegmentLength + 1
			p.NewByte(byte(attribute.ASSequence))
			p.NewByte(byte(n))
			emitPrependASNs(p, ops, width, emitted, n)
			emitted += n
			rest -= n
		}

		if joined > 0 {
			p.NewByte(byte(attribute.ASSequence))
			p.NewByte(byte(int(base[1]) + joined))
			emitPrependASNs(p, ops, width, emitted, joined)
			emitBase(p, setIdx, 2, len(base)-2)
		} else {
			emitBase(p, setIdx, 0, len(base))
		}
		p.Emit(0x40, byte(attribute.AttrASPath)) // Well-known, Transitive
	}
}

// prependASNCount sums the AS numbers of every prepend operation and reads the
// width they are encoded at. Every one is a single AS_SEQUENCE segment at one
// width; anything else is not what prependASPathOps writes, and ok false makes
// the handler refuse the plan rather than splice bytes it cannot read.
func prependASNCount(ops []filterapi.AttrOp) (count, width int, ok bool) {
	for i := range ops {
		if ops[i].Action != filterapi.AttrModPrepend || len(ops[i].Buf) == 0 {
			continue
		}
		buf := ops[i].Buf
		if len(buf) < 2 || buf[0] != byte(attribute.ASSequence) || buf[1] == 0 {
			return 0, 0, false
		}
		w := (len(buf) - 2) / int(buf[1])
		if w != 2 && w != 4 {
			return 0, 0, false
		}
		if len(buf) != 2+int(buf[1])*w {
			return 0, 0, false
		}
		if width != 0 && w != width {
			return 0, 0, false
		}
		width = w
		count += int(buf[1])
	}
	return count, width, true
}

// leadingSequence reports whether the base path opens with a well-formed
// AS_SEQUENCE segment at width, the only first segment a prepend joins.
func leadingSequence(base []byte, width int) bool {
	if len(base) < 2 {
		return false
	}
	if base[0] != byte(attribute.ASSequence) || base[1] == 0 {
		return false
	}
	return len(base) >= 2+int(base[1])*width
}

// emitPrependASNs emits n AS numbers of the prepend operations, skipping the
// first skip, in operation order: the first operation's AS numbers are the
// leftmost, as the segments they came in were.
func emitPrependASNs(p *filterapi.AttrPlan, ops []filterapi.AttrOp, width, skip, n int) {
	for i := range ops {
		if n == 0 {
			return
		}
		if ops[i].Action != filterapi.AttrModPrepend || len(ops[i].Buf) == 0 {
			continue
		}
		have := int(ops[i].Buf[1])
		if skip >= have {
			skip -= have
			continue
		}
		take := min(have-skip, n)
		p.OpRange(i, 2+skip*width, take*width)
		skip = 0
		n -= take
	}
}

// emitBase emits n bytes of the base path from off: the Set operation's buffer
// when setIdx names one, otherwise the source value.
func emitBase(p *filterapi.AttrPlan, setIdx, off, n int) {
	if setIdx < 0 {
		p.Keep(off, n)
		return
	}
	if off == 0 {
		p.Op(setIdx)
		return
	}
	p.OpRange(setIdx, off, n)
}

// tombstoneHandler handles ATTR_TOMBSTONE (type 252,
// draft-mangin-idr-attr-tombstone-00), the marker a rebuild writes in place of
// an attribute it discarded. `wireu.ASPathEdit` records one for an AGGREGATOR
// whose length RFC 7606 Section 7.7 makes unreadable, and without a handler here
// the rebuild would suppress the whole route rather than emit the marker
// (planAttr, forward_build.go).
//
// It is not a generic set handler, because the flags of every other attribute
// follow its own type code and this one's do not: Section 4.2 derives the
// Transitive bit from the DISCARDED attributes. The value carries their codes,
// one (code, reason) pair each (Section 4.3), so tombstoneFlags reads them.
//
// A marker the SOURCE already carries is kept and the local pairs are dropped.
// Section 5.1 asks for the two to be merged into one marker, which no rail in Ze
// builds today; replacing the upstream marker would delete an upstream speaker's
// diagnostic from the wire, and that is the outcome worth refusing. The RFC 7606
// discard itself still lands, because it is a separate operation on the
// discarded attribute's own code.
func tombstoneHandler() filterapi.AttrModHandler {
	return func(p *filterapi.AttrPlan) {
		setIdx, suppress := lastSetOrSuppress(p.Ops())

		if setIdx >= 0 && suppress {
			p.Drop()
			return
		}
		if setIdx < 0 {
			keepOrDrop(p)
			return
		}
		if p.Source() != nil {
			local := p.Ops()[setIdx].Buf
			// Include the first lost (attribute, reason) pair even if a new
			// producer later supplies more pairs than the report can carry.
			preview := local[:min(len(local), 2)]
			report.RaiseErrorFixOnce(reportSourceBGP, codeDoctorBGPTombstoneIncomplete, "ATTR_TOMBSTONE",
				"BGP kept the upstream ATTR_TOMBSTONE. Local discard bytes omitted: "+textbuf.StringInt(int64(len(local)))+". First (attribute, reason) in hex: "+textbuf.StringHex(preview)+".", exampleShowErrors, time.Minute)
			fwdLogger().Warn("ATTR_TOMBSTONE already present, forwarding the upstream marker and dropping the local pairs",
				"code", codeDoctorBGPTombstoneIncomplete, "fix", exampleShowErrors, "upstreamValueLen", len(p.Value()), "localValueLen", len(p.Ops()[setIdx].Buf))
			p.KeepAll()
			return
		}

		p.Op(setIdx)
		p.Emit(tombstoneFlags(p.Ops()[setIdx].Buf), byte(attribute.AttrTombstone))
	}
}

// tombstoneFlags derives an ATTR_TOMBSTONE's flags from the attribute codes its
// value records.
//
// draft-mangin-idr-attr-tombstone-00 Section 4.2 fixes the Optional bit at 1 and
// derives the Transitive bit from the discarded attributes, and Section 5.7
// resolves a marker that names several: transitive only when every discarded
// attribute was transitive, and the conservative 0x80 otherwise. A code this
// speaker cannot place takes the same conservative answer, so an unknown code
// yields a marker that is ignored downstream rather than one propagated under a
// transitivity nobody established.
//
// The per-code flags come from genericAttrCodes, which is where this file already
// declares them, so the two cannot disagree (ai/rules/principles.md). The
// Extended Length bit is not set here: AttrPlan.Emit derives it from the final
// value length, which is what Section 4.2 asks of a marker written by rebuild.
//
// A marker whose value is produced by a GENERATOR reads as empty here, because
// those bytes exist only at write time, and it takes the conservative answer for
// the same reason an unknown code does. Every producer today records the pair as
// bytes (wireu.ASPathEdit.recordAggregatorDiscard), which is what a two-octet value
// costs nothing to do.
func tombstoneFlags(value []byte) byte {
	if len(value) < 2 {
		return byte(attribute.FlagOptional)
	}
	for off := 0; off+1 < len(value); off += 2 {
		declared, known := canonicalAttrFlags(value[off])
		if !known || declared&byte(attribute.FlagTransitive) == 0 {
			return byte(attribute.FlagOptional)
		}
	}
	return byte(attribute.FlagOptional | attribute.FlagTransitive)
}

// canonicalAttrFlags returns the flags genericAttrCodes declares for a type code,
// and whether that table names the code at all.
func canonicalAttrFlags(code byte) (flags byte, known bool) {
	for i := range genericAttrCodes {
		if byte(genericAttrCodes[i].code) == code {
			return genericAttrCodes[i].flags, true
		}
	}
	return 0, false
}

// attrModHandlersWithDefaults returns the registered AttrModHandler map with
// generic set handlers filled in for attribute codes that lack specialized handlers.
// Called by the reactor at startup instead of filterapi.AttrModHandlers() directly.
func attrModHandlersWithDefaults() map[uint8]filterapi.AttrModHandler {
	handlers := filterapi.AttrModHandlers()
	for _, entry := range genericAttrCodes {
		code := byte(entry.code)
		if handlers[code] == nil {
			handlers[code] = genericAttrSetHandler(entry.flags, code)
		}
	}
	// Override AS_PATH with handler supporting prepend (policy as-path-prepend).
	handlers[byte(attribute.AttrASPath)] = aspathHandler()
	// Override ORIGINATOR_ID and CLUSTER_LIST with specialized handlers
	// that support set-if-absent and prepend semantics (RFC 4456).
	handlers[byte(attribute.AttrOriginatorID)] = originatorIDHandler()
	handlers[byte(attribute.AttrClusterList)] = clusterListHandler()
	// MP_REACH_NLRI next-hop rewriting (RFC 4760 §3, RFC 2545 §3).
	handlers[byte(attribute.AttrMPReachNLRI)] = mpReachNextHopHandler()
	// MP_UNREACH_NLRI withdrawn-routes rewriting (RFC 4760 Section 4).
	handlers[byte(attribute.AttrMPUnreachNLRI)] = mpUnreachNLRIHandler()
	// ATTR_TOMBSTONE, whose flags are derived from the attributes it records
	// rather than from its own code (draft-mangin-idr-attr-tombstone-00).
	handlers[byte(attribute.AttrTombstone)] = tombstoneHandler()
	// BGP Prefix-SID: a next-hop change removes the SRv6 Service TLVs and keeps
	// every other TLV (RFC 8669 Section 3, RFC 9252 Section 2).
	handlers[byte(attribute.AttrPrefixSID)] = prefixSIDNextHopHandler()
	return handlers
}
