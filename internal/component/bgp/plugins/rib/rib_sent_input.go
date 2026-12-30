// Design: docs/architecture/plugin/rib-storage-design.md -- the export input an Adj-RIB-Out entry retains
// RFC: standards/rfc/short/rfc2918.md -- Section 4, re-advertisement "based on its outbound route filtering policy"
// Related: ribout_entry.go -- ribOutEntry, which holds the input beside the sent view
// Related: rib.go -- handleSent; rib_structured.go -- handleSentStructured
package rib

import (
	"github.com/ze-software/ze/internal/component/bgp"
	"github.com/ze-software/ze/internal/component/bgp/attrpool"
	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/pool"
	"github.com/ze-software/ze/internal/component/bgp/policyview"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/core/family"
)

// ribOutInputKind says where an entry's export input attributes live. The zero
// kind records no input: a refresh has nothing to judge and MUST refuse the
// route rather than judge its sent bytes a second time.
type ribOutInputKind uint8

const (
	ribOutInputUnrecorded ribOutInputKind = iota
	// ribOutInputSharesSent: the input equals the sent attributes with
	// MP_REACH_NLRI and MP_UNREACH_NLRI excluded, so AttrHandle serves both
	// views and the entry holds no second reference.
	ribOutInputSharesSent
	// ribOutInputDistinct: InputHandle holds the distinct, nonempty input, one
	// pool reference per entry.
	ribOutInputDistinct
	// ribOutInputEmpty: the input attribute block was empty. No handle.
	ribOutInputEmpty
)

const (
	attrCodeMPReach   = 14
	attrCodeMPUnreach = 15
	attrFlagExtLength = 0x10
)

// sentInput is one sent event's export input, interned once and stamped onto
// every entry the event stores. MUST be built before peerMu is taken
// (pool.RibOut.mu is never acquired under peerMu), and MUST be released after
// the last entry is stored: each entry takes its own reference.
type sentInput struct {
	kind      ribOutInputKind
	handle    attrpool.Handle
	rail      wireu.PrePolicyRail
	asn4      bool
	mpNextHop string
	mpFamily  family.Family
	meta      map[string]any
}

// sentInputUnrecorded is the problem every sent export input the RIB cannot
// store is logged as, before the cause.
const sentInputUnrecorded = "sent export input not stored, so a route refresh of these routes will be refused " +
	"rather than apply export policy to the sent attributes a second time"

// sentInputFix is the command that ends a report about the export input of the
// routes sent to peer: the reset of that peer, in the instance of r, sends it every
// route again with its input recorded anew.
func (r *RIBManager) sentInputFix(peer string) string {
	return bgp.ResetPeerCommand(r.networkInstance, peer)
}

// newSentInput interns input, of an UPDATE sent to peer, for storage. sentAttrsEmpty
// says the event's sent attributes, MP excluded, are empty: a shared input is then the
// empty block, never a display reconstruction the entry's AttrHandle may hold.
// routeMeta is the event's route metadata, from which only registered policy metadata
// is kept (policyMetadataSnapshot).
func (r *RIBManager) newSentInput(peer string, input wireu.PrePolicyInput, sentAttrsEmpty bool, routeMeta map[string]any) sentInput {
	if !input.Recorded() {
		return sentInput{}
	}
	result := sentInput{rail: input.Rail, asn4: input.ASN4, meta: r.policyMetadataSnapshot(peer, routeMeta)}
	if len(input.MPNextHop) >= 4 {
		result.mpNextHop = string(input.MPNextHop)
		result.mpFamily = family.Family{
			AFI:  family.AFI(uint16(input.MPNextHop[0])<<8 | uint16(input.MPNextHop[1])),
			SAFI: family.SAFI(input.MPNextHop[2]),
		}
	}
	switch {
	case !input.AttributesDistinct && sentAttrsEmpty:
		result.kind = ribOutInputEmpty
	case !input.AttributesDistinct:
		result.kind = ribOutInputSharesSent
	case len(input.Attributes) == 0:
		result.kind = ribOutInputEmpty
	default:
		handle, err := pool.RibOut.Intern(input.Attributes)
		// An input the pool cannot hold is stored as no input, which a refresh
		// refuses rather than judge the sent bytes.
		// refuse-by-default: guards prePolicyAttributes -- Unrecorded makes it refuse
		if err != nil {
			logger().Warn(sentInputUnrecorded+": the attribute pool cannot hold it",
				"code", codeDoctorBGPSelectedOutput, "network-instance", r.networkInstance, "peer", peer,
				"error", err, "fix", r.sentInputFix(peer))
			return sentInput{}
		}
		result.kind = ribOutInputDistinct
		result.handle = handle
	}
	return result
}

// stamp writes the input onto entry, a template for routes of fam. Only a
// route of the input MP_REACH_NLRI's family carries its next-hop field; a body
// NLRI route is a legacy section. stamp takes no reference: the code that
// stores each entry MUST AddRef its InputHandle as it does its AttrHandle.
// Only a distinct input names a handle; every other kind stores InvalidHandle,
// because the zero handle is a valid handle of pool 0.
func (in sentInput) stamp(entry *ribOutEntry, fam family.Family) {
	entry.InputKind = in.kind
	entry.InputHandle = attrpool.InvalidHandle
	if in.kind == ribOutInputDistinct {
		entry.InputHandle = in.handle
	}
	entry.InputRail = in.rail
	entry.InputASN4 = in.asn4
	entry.InputMeta = in.meta
	entry.InputMPNextHop = ""
	if in.mpNextHop != "" && in.mpFamily == fam {
		entry.InputMPNextHop = in.mpNextHop
	}
}

// addRefs takes the stored entry's own pool references, on its sent view and
// its distinct input. Called once per entry stored into ribOut, which then
// owns what release drops.
func (e ribOutEntry) addRefs() {
	if e.AttrHandle.IsValid() {
		_ = pool.RibOut.AddRef(e.AttrHandle)
	}
	// The kind, not the handle, says the entry owns an input reference: the
	// zero handle is a valid handle of pool 0, and every other kind leaves it.
	if e.InputKind == ribOutInputDistinct {
		_ = pool.RibOut.AddRef(e.InputHandle)
	}
}

// replaceSentHandle makes handle, whose reference the caller hands over, the
// entry's sent view, and drops the reference of the view it replaces. An input
// that shares the sent view (SharesSent) follows it to the new view: the one
// caller replaces the view to attach a community to the retained route
// (attachSentCommunity), and that community belongs to the input as well.
func (e *ribOutEntry) replaceSentHandle(handle attrpool.Handle) {
	old := e.AttrHandle
	e.AttrHandle = handle
	if old.IsValid() {
		_ = pool.RibOut.Release(old)
	}
}

// replaceInputHandle makes handle, whose reference the caller hands over, the
// entry's distinct export input, and drops the reference of a distinct input
// it replaces. An entry whose input was empty becomes a distinct one.
func (e *ribOutEntry) replaceInputHandle(handle attrpool.Handle) {
	if e.InputKind == ribOutInputDistinct {
		_ = pool.RibOut.Release(e.InputHandle)
	}
	e.InputKind = ribOutInputDistinct
	e.InputHandle = handle
}

// inputWithCommunity answers the entry's own export input block with community
// attached (blockWithCommunity), for the caller to intern and hand to
// replaceInputHandle. changed is false when the entry holds no block of its
// own to move: the input already holds the community, it reads the sent view
// the caller decorates (SharesSent), or none was recorded (Unrecorded), which
// a replay refuses and an attachment MUST NOT turn into an input. ok is false
// when the stored block cannot be read back or does not walk.
func (e ribOutEntry) inputWithCommunity(community []byte) (block []byte, changed, ok bool) {
	switch e.InputKind {
	case ribOutInputUnrecorded, ribOutInputSharesSent:
		return nil, false, true
	case ribOutInputEmpty:
		return blockWithCommunity(nil, community)
	case ribOutInputDistinct:
		stored, err := pool.RibOut.Get(e.InputHandle)
		if err != nil {
			return nil, false, false
		}
		return blockWithCommunity(stored, community)
	}
	// The kind set is closed: only this file assigns it.
	return nil, false, false
}

// release drops the event's intern reference. MUST be called once, after
// every entry is stamped.
func (in sentInput) release() {
	if in.kind == ribOutInputDistinct {
		_ = pool.RibOut.Release(in.handle)
	}
}

// policyMetadataSnapshot answers the registered policy metadata of a route (the
// fields policyview.MetadataNamed knows), each in its registered kind, and nil
// when the route carries none: a route with only control keys allocates no
// map. A JSON number of an octet field arrives as a float64 and is kept as the
// uint8 the structured event carries; a value outside its kind is dropped, and the
// report names peer, which the route was sent to.
func (r *RIBManager) policyMetadataSnapshot(peer string, routeMeta map[string]any) map[string]any {
	var snapshot map[string]any
	for name, value := range routeMeta {
		field, registered := policyview.MetadataNamed(name)
		if !registered {
			continue
		}
		typed, ok := metadataValueOfKind(field.Kind(), value)
		if !ok {
			logger().Warn("sent route metadata value dropped from its export input: the value is not of the kind its key registers, "+
				"so a route refresh of the route runs export policy without it",
				"code", codeDoctorBGPSelectedOutput, "network-instance", r.networkInstance, "peer", peer,
				"key", name, "fix", r.sentInputFix(peer))
			continue
		}
		if snapshot == nil {
			snapshot = make(map[string]any, 1)
		}
		snapshot[name] = typed
	}
	return snapshot
}

// metadataValueOfKind answers value as the Go type kind names.
func metadataValueOfKind(kind policyview.MetadataKind, value any) (any, bool) {
	switch kind {
	case policyview.MetadataText:
		text, ok := value.(string)
		return text, ok
	case policyview.MetadataFlag:
		flag, ok := value.(bool)
		return flag, ok
	case policyview.MetadataOctet:
		switch octet := value.(type) {
		case uint8:
			return octet, true
		case float64:
			if octet < 0 {
				return nil, false
			}
			if octet > 255 {
				return nil, false
			}
			if octet != float64(uint8(octet)) {
				return nil, false
			}
			return uint8(octet), true
		}
		return nil, false
	case policyview.MetadataUnspecified:
		return nil, false
	}
	// The kind set is closed: MustRegisterMetadata refuses any other.
	return nil, false
}

// prePolicyAttributes answers the entry's export input attributes, MP_REACH_NLRI
// and MP_UNREACH_NLRI excluded, and false when the entry recorded no input or
// its pooled bytes are gone. The answer is a fresh slice the caller owns.
func (e ribOutEntry) prePolicyAttributes() ([]byte, bool) {
	switch e.InputKind {
	case ribOutInputEmpty:
		return []byte{}, true
	case ribOutInputDistinct:
		stored, err := pool.RibOut.Get(e.InputHandle)
		if err != nil {
			return nil, false
		}
		// A pending desired entry keeps a shared input by its sent view's
		// handle (pendingDesiredFromRibOut), and that view may carry MP attributes.
		return nonMPAttributes(stored)
	case ribOutInputSharesSent:
		if !e.AttrHandle.IsValid() {
			return []byte{}, true
		}
		stored, err := pool.RibOut.Get(e.AttrHandle)
		if err != nil {
			return nil, false
		}
		return nonMPAttributes(stored)
	case ribOutInputUnrecorded:
		return nil, false
	}
	// The kind set is closed: only this file assigns it.
	return nil, false
}

// nonMPAttributes copies section without MP_REACH_NLRI and MP_UNREACH_NLRI,
// and answers false for a section whose framing does not walk.
func nonMPAttributes(section []byte) ([]byte, bool) {
	out := make([]byte, 0, len(section))
	// Bounded by len(section): every pass consumes one whole attribute.
	for offset := 0; offset < len(section); {
		if offset+3 > len(section) {
			return nil, false
		}
		header, length := 3, int(section[offset+2])
		if section[offset]&attrFlagExtLength != 0 {
			if offset+4 > len(section) {
				return nil, false
			}
			header, length = 4, int(section[offset+2])<<8|int(section[offset+3])
		}
		end := offset + header + length
		if end > len(section) {
			return nil, false
		}
		if code := section[offset+1]; code != attrCodeMPReach && code != attrCodeMPUnreach {
			out = append(out, section[offset:end]...)
		}
		offset = end
	}
	return out, true
}
