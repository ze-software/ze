// Design: docs/architecture/plugin/rib-storage-design.md -- the export input a sent advertisement retains
// RFC: standards/rfc/short/rfc2918.md -- Section 4, re-advertisement "based on its outbound route filtering policy"
// Related: reactor_notify.go -- onMessageReceived builds the sent RawMessage
// Related: session_write.go -- writeUpdateGated names the originated input
package reactor

import (
	"net/netip"

	"github.com/ze-software/ze/internal/component/bgp"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/bgp/wire"
	"github.com/ze-software/ze/internal/core/report"
)

// sentPrePolicyInput answers the owned export input of a sent UPDATE, read from
// the writer's borrowed receipt before the callback returns. A write that
// named no input, and one that announces nothing, answer the zero input. An
// input whose framing cannot be walked is refused and logged, never recorded:
// a refresh then has no input to judge, which it refuses in turn. instance is the
// network instance of the peer, "" for the default one: the report names it.
func sentPrePolicyInput(origin *wireu.SentOrigin, sent *wireu.WireUpdate, instance string, peerAddr netip.Addr) wireu.PrePolicyInput {
	if origin == nil {
		return wireu.PrePolicyInput{}
	}
	if origin.PrePolicyRail == wireu.PrePolicyRailUnspecified {
		return wireu.PrePolicyInput{}
	}
	announces, err := sentAnnounces(sent)
	// refuse-by-default: guards wireu.PrePolicyRailUnspecified -- the zero input is unrecorded, so a refresh refuses it
	if err != nil {
		reportSentInputUnrecorded(instance, peerAddr, origin.PrePolicyRail, err)
		return wireu.PrePolicyInput{}
	}
	if !announces {
		return wireu.PrePolicyInput{}
	}
	attrs, err := sent.Attrs()
	// refuse-by-default: guards wireu.PrePolicyRailUnspecified -- the zero input is unrecorded, so a refresh refuses it
	if err != nil {
		reportSentInputUnrecorded(instance, peerAddr, origin.PrePolicyRail, err)
		return wireu.PrePolicyInput{}
	}
	var sentAttrs []byte
	if attrs != nil {
		// A nil AttributesWire is an UPDATE with an empty attribute section.
		sentAttrs = attrs.Packed()
	}
	input, err := wireu.NewPrePolicyInput(origin.PrePolicyRail, origin.PrePolicyASN4, origin.PrePolicyAttributes, sentAttrs)
	// refuse-by-default: guards wireu.PrePolicyRailUnspecified -- the zero input is unrecorded, so a refresh refuses it
	if err != nil {
		reportSentInputUnrecorded(instance, peerAddr, origin.PrePolicyRail, err)
		return wireu.PrePolicyInput{}
	}
	return input
}

// reportSentInputUnrecorded logs and raises a sent UPDATE whose export input
// cannot be recorded: a refresh of its routes is then refused. Two instances can
// hold a peer at one address, so the report and its fix name the instance.
func reportSentInputUnrecorded(instance string, peerAddr netip.Addr, rail wireu.PrePolicyRail, err error) {
	const problem = "sent UPDATE export input not recorded: the UPDATE written to the peer could not be read back, " +
		"so a route refresh of its routes will be refused rather than apply export policy to the sent attributes a second time"
	peer := peerAddr.String()
	fix := bgp.ResetPeerCommand(instance, peer)
	sessionLogger().Warn(problem, "code", codeDoctorBGPExportInputUnusable,
		"network-instance", instance, "peer", peer, "rail", rail.String(), "error", err, "fix", fix)
	message := "BGP export input of an UPDATE sent to " + bgp.PeerInInstance(instance, peer) + " not recorded: " + err.Error()
	report.RaiseWarningFixInInstance(canonicalInstance(instance), reportSourceBGP, codeDoctorBGPExportInputUnusable,
		peer, report.FitMessage(message), fix)
}

// prePolicyWrite is the export input of one write: the producer, the AS_PATH
// width and the path-attribute section policy read. attributes is owned by the
// write (capturePrePolicy copies it when a filter could overwrite it), or, on a
// forward, borrows a received section pinned for as long as the item lives
// (forwardPrePolicy). It is read under writeMu only, by the sent callback and by
// the AS boundary filter (communityBoundary).
type prePolicyWrite struct {
	rail       wireu.PrePolicyRail
	asn4       bool
	attributes []byte
}

// capturePrePolicy answers the originate rail's input for body, the UPDATE the
// originate gate is about to judge. body points into s.writeBuf, which a
// filter's nested write, the AIGP rewrite and a split can each reuse before the
// sent callback reads the input, so the attribute section is copied once here
// (buffer-architecture.md, "When a copy is deliberate"). A body whose sections
// cannot be parsed has no input to record. Caller MUST hold writeMu.
func (s *Session) capturePrePolicy(body []byte, asn4 bool) prePolicyWrite {
	sections, err := wire.ParseUpdateSections(body)
	if err != nil {
		return prePolicyWrite{}
	}
	attributes := sections.Attrs(body)
	attributes = append(make([]byte, 0, len(attributes)), attributes...)
	return prePolicyWrite{rail: wireu.PrePolicyRailAnnounce, asn4: asn4, attributes: attributes}
}

// installPrePolicy makes input the export input of the writes that follow, up
// to the returned restore, which puts back what it replaced. The caller MUST
// call the restore before its write returns (defer), and MUST hold writeMu
// across both.
func (s *Session) installPrePolicy(input prePolicyWrite) func() {
	saved := s.prePolicy
	s.prePolicy = input
	return func() { s.prePolicy = saved }
}

// sendASN4 answers the AS number width this session encodes its own UPDATEs
// in: its send context when registered, its negotiation otherwise, and false
// (two-octet) before either exists.
func (s *Session) sendASN4() bool {
	if ctx := bgpctx.Registry.Get(s.sendCtxID); ctx != nil {
		return ctx.ASN4()
	}
	if neg := s.Negotiated(); neg != nil {
		return neg.ASN4
	}
	return false
}

// sentAnnounces reports whether the sent UPDATE carries reachable NLRI, in the
// body or in MP_REACH_NLRI: only an announcement retains an export input. A
// body whose sections do not parse answers the error, never "no".
func sentAnnounces(sent *wireu.WireUpdate) (bool, error) {
	nlri, err := sent.NLRI()
	if err != nil {
		return false, err
	}
	if len(nlri) > 0 {
		return true, nil
	}
	mpReach, err := sent.MPReach()
	if err != nil {
		return false, err
	}
	if mpReach == nil {
		return false, nil
	}
	return len(mpReach.NLRIBytes()) > 0, nil
}
