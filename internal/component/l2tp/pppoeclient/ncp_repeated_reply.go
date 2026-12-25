// Design: docs/architecture/l2tp/cpe-1-pppoe-client.md -- the bound on requests that repeated replies draw
// Related: ipcp_independent.go -- reopenOnRepeatedReply, the IPCP use
// Related: ipv6cp_client.go -- receiveReply, the IPv6CP use
//
// RFC: standards/rfc/short/rfc1661.md

package pppoeclient

import "time"

// ncpRepeatsMax bounds the requests that repeated replies draw in a row. One
// duplicate is an accident of the link; a peer that answers every request
// twice would draw the next one for ever.
const ncpRepeatsMax = 3

// repeatedReplies counts the times in a row that a repeated reply made one NCP
// send a new Configure-Request: IPCP from Opened, IPv6CP from Opened or
// Ack-Rcvd. IPCP and IPv6CP each hold their own, so one cannot spend the budget
// of the other. Its zero value has admitted none. It is not safe for
// concurrent use.
type repeatedReplies struct {
	admitted   int
	admittedAt time.Time
	// refused is true once firstRefusal answered true for this count.
	refused bool
}

// admit reports whether one more repeated reply may draw a new
// Configure-Request, and counts it. The caller MUST ignore the reply
// otherwise. The count starts again ncpTimeout after the last reply admitted.
//
// RFC 1661 Section 4.5: "Implementors should keep this in mind and SHOULD
// implement loop detection mechanisms or higher level timeouts."
func (r *repeatedReplies) admit() bool {
	now := time.Now()
	if now.Sub(r.admittedAt) >= ncpTimeout {
		r.admitted = 0
		r.refused = false
	}
	if r.admitted >= ncpRepeatsMax {
		return false
	}
	r.admitted++
	r.admittedAt = now
	return true
}

// firstRefusal reports whether this is its first call since the count started.
// The caller MUST have been refused by admit. A negotiation that never
// completes meets a refusal in every Restart period, and one warning for each
// count is enough.
func (r *repeatedReplies) firstRefusal() bool {
	if r.refused {
		return false
	}
	r.refused = true
	return true
}
