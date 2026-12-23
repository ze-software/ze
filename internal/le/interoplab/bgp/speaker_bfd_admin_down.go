// Design: docs/architecture/testing/interop.md -- the interop suites and their peers
// RFC: standards/rfc/full/rfc5882.txt -- Section 4.1, the adjacency under AdminDown
// Related: speaker_bfd.go -- the responder whose verdict this is
package bgp

import "time"

// judgeBFDAdminDown is the speaker's verdict when it answers BFD with AdminDown
// (--bfd-admin-down) instead of a handshake. zeOpen and firstKeepalive are when
// this end read ze's OPEN and ze's first KEEPALIVE, zero when it read none.
//
// RFC 5882 Section 4.1: "If the session state on either the local or remote
// system (if known) is AdminDown, BFD has been administratively disabled, and
// the establishment of a control protocol adjacency MUST be allowed."
//
// Ze must hold its KEEPALIVE while this end is silent, as for any strict peer,
// and send it once this end has said AdminDown. Two orders prove that. Ze's OPEN
// came before the silence ended: a ze that opened later never waited, and its
// KEEPALIVE says nothing about a release. The KEEPALIVE came after the first
// AdminDown that was really sent: the end of the silence is one transmit interval
// earlier, and a KEEPALIVE between the two was not held.
func judgeBFDAdminDown(responder *bfdResponder, zeOpen, firstKeepalive time.Time, verdict *speakerVerdict) {
	if up, _ := responder.isUp(); up {
		verdict.notes = append(verdict.notes, "bfd-up: yes")
		verdict.fail("the BFD session reached Up although this end only sent AdminDown")
		return
	}
	verdict.notes = append(verdict.notes, "bfd-up: no")
	if responder.delay <= 0 {
		verdict.fail("--bfd-admin-down needs a --bfd-delay: without a silent window ze never waits for BFD")
		return
	}
	silenceEndedAt := responder.silenceEndedAt.Load()
	firstSentAt := responder.firstSentAt.Load()
	if silenceEndedAt == 0 {
		verdict.fail("the silent window never ended and this end never sent AdminDown, so nothing was proven about it; check the responder notes")
		return
	}
	if firstSentAt == 0 {
		verdict.fail("this end never sent AdminDown, so nothing was proven about it; check the responder notes")
		return
	}
	verdict.notes = append(verdict.notes, "bfd-sent: AdminDown")
	if zeOpen.IsZero() {
		verdict.fail("ze sent no OPEN, so it never waited for BFD")
		return
	}
	waited := time.Unix(0, silenceEndedAt).Sub(zeOpen)
	if waited <= 0 {
		verdict.fail("ze sent its OPEN " + (-waited).String() +
			" after the silence ended, so it never waited for BFD; give the scenario a longer --bfd-delay")
		return
	}
	verdict.notes = append(verdict.notes, "ze-open-before-silence-ended: "+waited.String())
	if firstKeepalive.IsZero() {
		verdict.notes = append(verdict.notes, "ze-keepalive: none")
		verdict.fail("RFC 5882 Section 4.1: this end is in AdminDown and ze sent no KEEPALIVE, " +
			"so ze still blocks the session")
		return
	}
	verdict.notes = append(verdict.notes, "ze-keepalive: yes")
	released := firstKeepalive.Sub(time.Unix(0, firstSentAt))
	if released < 0 {
		verdict.fail("draft-ietf-idr-bgp-bfd-strict-mode Section 8.5.5: ze sent its KEEPALIVE " +
			(-released).String() + " before this end sent a BFD packet, so the session was not held")
		return
	}
	verdict.notes = append(verdict.notes, "keepalive-after-admin-down: "+released.String())
}
