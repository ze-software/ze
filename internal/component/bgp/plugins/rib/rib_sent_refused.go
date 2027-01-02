// Design: docs/architecture/plugin/rib-storage-design.md -- a sent route whose attributes the tables have no room for
// RFC: standards/rfc/short/rfc2918.md -- Section 4, a refresh re-advertises the Adj-RIB-Out
// RFC: standards/rfc/short/rfc7313.md -- Section 4, no EoRR before the entire Adj-RIB-Out is sent again
// Overview: rib_sent_input.go -- the two blocks of a sent route
// Related: rib_refused_routes.go -- the same for received routes, and the counts

package rib

import (
	"errors"
	"time"

	bgp "github.com/ze-software/ze/internal/component/bgp"
	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/pool"
	"github.com/ze-software/ze/internal/component/plugin/issuequeue"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// errSentBlockRefused says why a sent route cannot be announced again from its
// record.
var errSentBlockRefused = errors.New("the attribute tables had no room for what was sent, so the route cannot be sent again from its record")

// storeSentBlock stores the attributes of an UPDATE sent to peer. stored is false
// when the table refuses them, which is then reported. Each route of that UPDATE
// MUST then be recorded as refused, with no input. An empty block needs no room.
func (r *RIBManager) storeSentBlock(peer string, block []byte) (ref pool.SentRef, stored bool) {
	if len(block) == 0 {
		return pool.SentRef{}, true
	}
	ref, err := pool.StoreSent(block)
	if err != nil {
		r.noteSentRefused(peer, err)
		return pool.SentRef{}, false
	}
	return ref, true
}

// forgetBlocks makes e the record of a route that was sent and whose attributes
// are not stored. The route stays in the Adj-RIB-Out, because the peer holds it:
// it is shown and withdrawn by its key. No replay offers it, and a refresh of its
// family sends no EoRR, so the peer keeps what it has. e MUST own no reference.
//
// RFC 7313 Section 4: "After the speaker completes the re-advertisement of the entire Adj-RIB-Out to the peer, it MUST send an EoRR message."
func (e *ribOutEntry) forgetBlocks() {
	e.AttrHandle, e.InputHandle = pool.SentRef{}, pool.SentRef{}
	e.InputKind = ribOutInputUnrecorded
	e.refused = true
}

// blocksRefused reports whether the tables refused the attributes of e. Every reader
// that announces a route from its sent attributes alone MUST ask first: without
// them the announcement could take the attributes of the route sent before it.
func (e *ribOutEntry) blocksRefused() bool {
	return e.refused
}

// sentHoldRefusals bounds the log of holdSent to one line a minute.
var sentHoldRefusals refusedRoutes

// holdSent takes one more reference to a stored block, for a new holder. The
// answer names none when the table refuses it. The holder then MUST NOT keep ref:
// its release would take the reference of another route.
func holdSent(ref pool.SentRef) pool.SentRef {
	if ref.IsNone() {
		return ref
	}
	err := pool.RetainSent(ref)
	if err == nil {
		return ref
	}
	if _, report := sentHoldRefusals.note("", err, time.Now()); report {
		logger().Error("bgp-rib could not keep the attributes of a sent route once more, so Ze does not send that route again in a route refresh. The peer keeps it",
			"code", codeDoctorBGPRIBTableFull, "error", err, "fix", fixShowMetricsPool)
	}
	return pool.SentRef{}
}

// holdInput is holdSent for a distinct export input. A refused one is an input that
// was not recorded, which every replay refuses.
func holdInput(ref pool.SentRef) (ribOutInputKind, pool.SentRef) {
	held := holdSent(ref)
	if held.IsNone() {
		return ribOutInputUnrecorded, held
	}
	return ribOutInputDistinct, held
}

// noteSentRefused counts one UPDATE sent to peer whose attributes or export input
// the tables have no room for, and reports it once a minute.
func (r *RIBManager) noteSentRefused(peer string, err error) {
	entry, report := r.refusedSent.note(peer, err, time.Now())
	if !report {
		return
	}
	message := r.sentRefusedMessage(&entry)
	fix := bgp.ResetPeerCommand(r.networkInstance, peer)
	var subject textbuf.Buffer
	reportErr := raiseTransientIssue(r.issues, codeDoctorBGPRIBTableFull, subject.Str("sent to ").Str(peer).String(), message, fix)
	logger().Error(message, "code", codeDoctorBGPRIBTableFull, "fix", fix, "peer", peer, issuequeue.Outcome(reportErr))
}

// sentRefusedMessage says what was not stored, and what it costs.
func (r *RIBManager) sentRefusedMessage(entry *refusedRoute) string {
	var text textbuf.Buffer
	text.Str("The BGP RIB is full and did not store the attributes of ").Uint(entry.routes)
	if entry.routes == 1 {
		text.Str(" UPDATE message")
	} else {
		text.Str(" UPDATE messages")
	}
	return text.Str(" sent to peer ").Str(bgp.PeerInInstance(r.networkInstance, entry.peer)).
		Str(" (").Str(entry.reason).Str("). The peer has these routes and keeps them, but Ze cannot send them again when the peer ").
		Str("asks for a route refresh. Reduce the routes that Ze holds, then reset the session so that Ze sends them all again. ").
		Str("A route that a command announced does not come back with the session: announce it again.").String()
}

// sentRefusedDiagnostics returns one doctor finding for each peer with sent routes
// whose attributes are not stored.
func (r *RIBManager) sentRefusedDiagnostics() []rpc.DoctorCheckDiagnostic {
	entries := r.refusedSent.snapshot()
	findings := make([]rpc.DoctorCheckDiagnostic, 0, len(entries))
	for i := range entries {
		findings = append(findings, rpc.DoctorCheckDiagnostic{
			Code:     codeDoctorBGPRIBTableFull,
			Severity: doctorSeverityError,
			Message:  r.sentRefusedMessage(&entries[i]),
			Fix:      bgp.ResetPeerCommand(r.networkInstance, entries[i].peer),
		})
	}
	return findings
}
