// Design: docs/architecture/core-design.md — community filter egress AttrModHandlers
// RFC: standards/rfc/short/rfc9494.md — Section 4.6, NO_EXPORT on stale routes
// Related: handler.go — genericCommunityHandler, the one caller

package filter_community

import (
	"sync/atomic"

	"github.com/ze-software/ze/internal/component/bgp/filterapi"
	"github.com/ze-software/ze/internal/component/plugin/issuequeue"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/diagnostic"
)

// attachBufDefectRaised makes the malformed-buffer defect of refuseMalformedAttach
// reach the daemon once rather than per route.
var attachBufDefectRaised atomic.Bool

// refuseMalformedAttach refuses the whole plan, and answers true, when an Attach
// operation's buffer is not a whole number of values. Writing it would put corrupt
// communities on the wire, and passing over it would send a route without a
// community its protocol obliges Ze to send.
func refuseMalformedAttach(p *filterapi.AttrPlan, code attribute.AttributeCode, valueSize int) bool {
	ops := p.Ops()
	for i := range ops {
		if ops[i].Action != filterapi.AttrModAttach {
			continue
		}
		if wholeValues(ops[i].Buf, valueSize) {
			continue
		}
		reportErr, raised := raiseHandlerInternalDefect(&attachBufDefectRaised,
			"handler/attach-buffer-size",
			"bgp-filter-community: attribute-modification attach buffer is not a whole number of wire values; modification refused")
		if raised {
			logger().Warn("attribute-modification attach buffer is not a whole number of wire values; modification refused",
				"code", diagnostic.CodeDoctorInternalDefect,
				"fix", fixShowErrors,
				"attribute-code", int(code),
				"value-size", valueSize,
				"buffer-length", len(ops[i].Buf),
				issuequeue.Outcome(reportErr))
		} else {
			logger().Warn("attribute-modification attach buffer is not a whole number of wire values; modification refused",
				"code", diagnostic.CodeDoctorInternalDefect,
				"fix", fixShowErrors,
				"attribute-code", int(code),
				"value-size", valueSize,
				"buffer-length", len(ops[i].Buf))
		}
		p.Fail()
		return true
	}
	return false
}

// emitAttached appends each value of each Attach operation that the plan does not
// hold yet. The caller MUST have planned every other value, and MUST have refused
// a malformed buffer (refuseMalformedAttach). setIdx is the operation that
// replaced the source, a Set or a Suppress, or -1.
//
// Each value costs one scan of the source and of the operations. Attached values
// come from a protocol's registration and not from a peer, so their number is
// small and the cost stays linear in what the peer sent.
//
// RFC 9494 Section 4.6: "The NO_EXPORT community [RFC1997] MUST be attached to the stale routes."
func emitAttached(p *filterapi.AttrPlan, code attribute.AttributeCode, valueSize, setIdx int) {
	ops := p.Ops()
	for i := range ops {
		if ops[i].Action != filterapi.AttrModAttach {
			continue
		}
		buf := ops[i].Buf
		for off := 0; off+valueSize <= len(buf); off += valueSize {
			value := buf[off : off+valueSize]
			if planHolds(p, code, valueSize, setIdx, value) {
				continue
			}
			if containsValue(buf[:off], valueSize, value) {
				continue
			}
			if attachedBefore(ops[:i], valueSize, value) {
				continue
			}
			p.OpRange(i, off, valueSize)
		}
	}
}

// planHolds reports whether the operations other than Attach leave value in the
// result, by the rules genericCommunityHandler planned them with.
func planHolds(p *filterapi.AttrPlan, code attribute.AttributeCode, valueSize, setIdx int, value []byte) bool {
	ops := p.Ops()
	source := p.Value()
	inSource := wholeValues(source, valueSize) && containsValue(source, valueSize, value)
	if inSource && isPreservedValue(code, value) {
		return true
	}
	if setIdx >= 0 {
		// A Suppress carries no buffer, so it holds nothing here.
		return containsValue(ops[setIdx].Buf, valueSize, value)
	}
	if inSource && !removedByAny(ops, valueSize, value) {
		return true
	}
	for i := range ops {
		if ops[i].Action != filterapi.AttrModAdd {
			continue
		}
		if containsValue(ops[i].Buf, valueSize, value) {
			return true
		}
	}
	return false
}

// attachedBefore reports whether an Attach operation of ops names value.
func attachedBefore(ops []filterapi.AttrOp, valueSize int, value []byte) bool {
	for i := range ops {
		if ops[i].Action != filterapi.AttrModAttach {
			continue
		}
		if containsValue(ops[i].Buf, valueSize, value) {
			return true
		}
	}
	return false
}
