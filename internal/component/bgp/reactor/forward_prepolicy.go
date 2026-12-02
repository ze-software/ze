// Design: docs/architecture/buffer-architecture.md -- when a copy is deliberate: a forwarded export input outlives its read buffer
// Design: docs/architecture/bgp/replay-cursor.md -- what a held forward retains for its refresh
// RFC: standards/rfc/short/rfc2918.md -- Section 4, re-advertisement "based on its outbound route filtering policy"
// Related: sent_prepolicy.go -- prePolicyWrite, the input the sent callback reads
// Related: forward_body.go -- ownOverflowBodies detaches the input with the bodies
// Related: session_write.go -- writeUpdateBody names a forwarded item's input
package reactor

import (
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/core/bgp/wire"
)

// forwardPrePolicy is the export input a forwarded item carries to its sent
// event: the received section the destination's export chain judged, shared by
// every destination item forwarded from one update. input.attributes borrows
// that update's read storage, which the item's cache retain keeps alive on the
// channel and on the direct write. source names the update it borrows from,
// until own detaches the input for the overflow queue. The zero value carries
// no input: the item names no forward rail.
type forwardPrePolicy struct {
	input  prePolicyWrite
	source *ReceivedUpdate
}

// newForwardPrePolicy answers the forward rail's export input of update: its
// whole path-attribute section, MP_REACH_NLRI included, in the AS_PATH width
// srcASN4 the rail read it in. A validation partition and a route-server
// section of one update keep its attributes and next hop and drop only NLRI,
// so every section of it names the update's own section. Nothing is copied
// (buffer-architecture.md, "When a copy is deliberate"). A section that does
// not parse names no input, and is logged: a refresh of that route is then
// refused rather than replayed from bytes nobody checked.
func newForwardPrePolicy(update *ReceivedUpdate, srcASN4 bool) forwardPrePolicy {
	payload := update.WireUpdate.Payload()
	sections, err := wire.ParseUpdateSections(payload)
	if err != nil {
		source := update.SourcePeerIP.String()
		fwdLogger().Warn("forwarded UPDATE export input not recorded: the received UPDATE's sections do not parse, "+
			"so a route refresh of the routes forwarded from it will be refused rather than replay bytes nobody checked",
			"code", codeDoctorBGPExportInputUnusable, "source", source, "error", err, "fix", fixExportInputUnusable)
		raiseExportInputUnusable(source, "BGP export input of an UPDATE received from "+source+" and forwarded not recorded: "+err.Error())
		return forwardPrePolicy{}
	}
	return forwardPrePolicy{
		input:  prePolicyWrite{rail: wireu.PrePolicyRailForward, asn4: srcASN4, attributes: sections.Attrs(payload)},
		source: update,
	}
}

// own makes the input independent of the source update's read storage, which
// the recent-update cache's safety valve can recycle under an overflow item
// (ownOverflowBodies). Every item of one update shares the one copy
// ReceivedUpdate.ownedPrePolicy makes, and an input already owned is left as
// it is. Safe for concurrent use by items of one update; one item MUST NOT be
// owned from two goroutines at once.
func (p *forwardPrePolicy) own() {
	if p.source == nil {
		return
	}
	p.input.attributes = p.source.ownedPrePolicy(p.input.attributes)
	p.source = nil
}
