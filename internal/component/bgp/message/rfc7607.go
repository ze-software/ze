// Design: docs/architecture/wire/messages.md — BGP message types
// RFC: standards/rfc/short/rfc7607.md — Codification of AS 0 Processing
// Related: rfc7606.go — the attribute walk this registers into, and the AS_PATH and
// AGGREGATOR validators that carry the other half of RFC 7607 Section 2
// Related: rfc9774.go — the AS_SET and AS_CONFED_SET scan validateAS4PathAttr calls
//
// RFC 7607 proscribes AS 0 in four attributes. AS_PATH and AGGREGATOR already have a
// validator in rfc7606.go and the AS 0 test was added there, beside the structural
// tests of the same attribute. AS4_PATH and AS4_AGGREGATOR had no validator at all,
// so this file registers theirs.

package message

import "github.com/ze-software/ze/internal/core/textbuf"

// Attribute type codes RFC 6793 Section 9 assigns to the four-octet AS attributes.
const (
	attrCodeAS4Path       uint8 = 17
	attrCodeAS4Aggregator uint8 = 18
)

// as4AggregatorASOctets is the width of the AS field that leads AS4_AGGREGATOR. The
// attribute exists to carry a four-octet AS, so the width is fixed rather than
// negotiated (RFC 6793 Section 3).
const as4AggregatorASOctets = 4

func init() {
	attrValidators[attrCodeAS4Path] = validateAS4PathAttr
	attrValidators[attrCodeAS4Aggregator] = validateAS4AggregatorAttr
}

// validateAS4PathAttr rejects AS 0 and set segments in AS4_PATH.
//
// RFC 7607 Section 2: "An UPDATE message that contains the AS number of zero in the
// AS4_PATH or AS4_AGGREGATOR attribute MUST be considered as malformed and be handled
// by the procedures specified in [RFC6793]."
//
// RFC 6793 Section 6 names that procedure: "the 'attribute discard' approach is chosen
// to handle a malformed AS4_PATH attribute."
//
// It also rejects an AS_SET or AS_CONFED_SET segment, as treat-as-withdraw, on every
// session whatever the negotiated AS width (RFC 9774 Section 3). That check runs first:
// RFC 7606 Section 3(h) says "the approach with the strongest action MUST be used", and
// treat-as-withdraw outranks the attribute discard AS 0 earns.
//
// Neither check judges structure. A structurally inconsistent AS4_PATH is a different
// malformation, owned by RFC 6793 Section 6's own length and segment conditions, and
// reported nowhere on this rail today; the set scan answers nothing for one. Widening
// this validator to report it would close that gap silently, under an RFC that does not
// ask for it.
//
// The receiving peer's policy decides the set scan: the zero receivePolicy is the RFCs'
// own behavior, and acceptASSet keeps a set segment (RFC 9774 Section 3).
func validateAS4PathAttr(code uint8, _ int, attrData []byte, _, _ bool, policy receivePolicy) *RFC7606ValidationResult {
	// RFC 9774 Section 3
	return validateAS4PathPolicy(code, attrData, policy.acceptASSet)
}

// validateAS4PathPolicy is the body of validateAS4PathAttr, given the peer's RFC 9774
// Section 3 operator configuration: acceptASSet true keeps a set segment, and the AS 0
// check still runs.
//
// RFC 9774 Section 3: "Unless explicitly configured by a network operator to do otherwise
// (e.g., during a transition phase), BGP speakers:" ... "MUST use the "treat-as-withdraw"
// error handling behavior per [RFC7606] upon reception of BGP UPDATE messages containing
// AS_SETs or AS_CONFED_SETs in the AS_PATH or AS4_PATH [RFC6793]."
func validateAS4PathPolicy(code uint8, attrData []byte, acceptASSet bool) *RFC7606ValidationResult {
	// RFC 9774 Section 3: the operator configuration keeps the set; AS 0 is still judged.
	if !acceptASSet {
		if segType, found := ASPathSetSegment(attrData, as4AggregatorASOctets); found {
			return asPathSetVerdict(code, "AS4_PATH", segType)
		}
	}
	if !asPathHoldsASZero(attrData, as4AggregatorASOctets) {
		return nil
	}
	var b textbuf.Buffer
	return &RFC7606ValidationResult{
		Action:      RFC7606ActionAttributeDiscard,
		AttrCode:    code,
		Reason:      DiscardReasonMalformedValue,
		Description: b.Reset().Str("RFC 7607 Section 2: AS 0 in AS4_PATH").String(),
	}
}

// validateAS4AggregatorAttr rejects AS 0 in AS4_AGGREGATOR.
//
// RFC 7607 Section 2 makes the attribute malformed, and RFC 6793 Section 6 names the
// procedure: "the 'attribute discard' approach is chosen to handle a malformed
// AS4_AGGREGATOR attribute."
//
// The attribute length is not policed here. RFC 6793 Section 6 owns that condition
// ("malformed if the attribute length is not 8"); canonical receive reconciliation
// in attribute.ReconcileASPathFamily discards that malformed attribute. The bound
// below only permits this separate AS-zero check to read the AS field.
func validateAS4AggregatorAttr(code uint8, _ int, attrData []byte, _, _ bool, _ receivePolicy) *RFC7606ValidationResult {
	if len(attrData) < as4AggregatorASOctets {
		return nil
	}
	if !asnIsZero(attrData[:as4AggregatorASOctets]) {
		return nil
	}
	var b textbuf.Buffer
	return &RFC7606ValidationResult{
		Action:      RFC7606ActionAttributeDiscard,
		AttrCode:    code,
		Reason:      DiscardReasonMalformedValue,
		Description: b.Reset().Str("RFC 7607 Section 2: AS 0 in AS4_AGGREGATOR").String(),
	}
}

// asPathHoldsASZero reports whether any AS number in AS_PATH-shaped segment data is
// zero. asnOctets is 2 for a two-octet encoding and 4 for a four-octet one.
//
// Segment data is <type><count> followed by count AS numbers, repeated. The walk is
// bounded by len(data), which the attribute length bounds, and pos rises by at least
// two on every iteration, so the loop cannot run forever on hostile input.
//
// It stops at the first structural inconsistency and reports no zero. A structural
// fault is a different malformation with a different owner: RFC 7606 Section 7.2 for
// AS_PATH, RFC 6793 Section 6 for AS4_PATH. This function answers one question.
func asPathHoldsASZero(data []byte, asnOctets int) bool {
	pos := 0
	for pos+2 <= len(data) {
		count := int(data[pos+1])
		pos += 2

		end := pos + count*asnOctets
		if end > len(data) {
			return false
		}
		for ; pos < end; pos += asnOctets {
			if asnIsZero(data[pos : pos+asnOctets]) {
				return true
			}
		}
	}
	return false
}

// asnIsZero reports whether an AS number, in its two-octet or four-octet wire form, is
// zero. Comparing the octets avoids branching on the width to pick a decoder.
func asnIsZero(asn []byte) bool {
	for _, octet := range asn {
		if octet != 0 {
			return false
		}
	}
	return true
}

// AttributeHasASZero reports an AS zero in one of the four attributes RFC 7607
// Section 2 names. The caller supplies the AS_PATH/AGGREGATOR width negotiated
// by the recipient; AS4 attributes always carry four-octet AS numbers.
//
// This shares the receive validators' ASN walkers, but assigns no receive-side
// error action: the outgoing prohibition also binds locally built routes and
// policy replacements. Zero octets in an address, another attribute or NLRI
// never reach the ASN comparison. Unframeable values remain the structural
// validators' responsibility rather than being guessed into an AS number.
//
// RFC 7607 Section 2: "A BGP speaker MUST NOT originate or propagate a route with an AS
// number of zero in the AS_PATH, AS4_PATH, AGGREGATOR, or
// AS4_AGGREGATOR attributes."
func AttributeHasASZero(code uint8, value []byte, asn4 bool) bool {
	asnOctets := 2
	if asn4 {
		asnOctets = 4
	}
	// Only the four attribute codes in RFC 7607 carry the AS being judged.
	//exhaustive:ignore
	switch code {
	case attrCodeASPath:
		return asPathHoldsASZero(value, asnOctets)
	case attrCodeAS4Path:
		return asPathHoldsASZero(value, as4AggregatorASOctets)
	case attrCodeAggregator:
		if len(value) < asnOctets {
			return false
		}
		return asnIsZero(value[:asnOctets])
	case attrCodeAS4Aggregator:
		if len(value) < as4AggregatorASOctets {
			return false
		}
		return asnIsZero(value[:as4AggregatorASOctets])
	}
	return false
}
