// Design: docs/architecture/doctor-and-health-checks.md -- count malformed input by its final disposition.
package reactor

import (
	"time"

	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/core/clock"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	// malformedEventBurst bounds the immediate per-peer burst of distinct
	// connection malformed-message events so normal reconnects remain visible
	// in show doctor while a flapping peer cannot evict the global 256-slot
	// error report ring.
	malformedEventBurst = 8
	// malformedEventRefill restores one malformed-message event slot per minute
	// after a peer exhausts its burst.
	malformedEventRefill = time.Minute
)

type malformedEventBudget struct {
	initialized bool
	tokens      int
	lastRefill  time.Time
}

func (b *malformedEventBudget) allow(now time.Time) bool {
	if !b.initialized {
		b.initialized = true
		b.tokens = malformedEventBurst
		b.lastRefill = now
	} else if elapsed := now.Sub(b.lastRefill); elapsed >= malformedEventRefill {
		added := elapsed / malformedEventRefill
		if added >= time.Duration(malformedEventBurst-b.tokens) {
			b.tokens = malformedEventBurst
			b.lastRefill = now
		} else {
			b.tokens += int(added)
			b.lastRefill = b.lastRefill.Add(added * malformedEventRefill)
		}
	}
	if b.tokens <= 0 {
		return false
	}
	b.tokens--
	return true
}

func (p *Peer) allowMalformedEvent() bool {
	p.refusals.mu.Lock()
	defer p.refusals.mu.Unlock()
	c := p.clock
	if c == nil {
		c = clock.RealClock{}
	}
	return p.refusals.malformedEvents.allow(c.Now())
}

// recordValidationAction distinguishes the synthetic empty-UPDATE return
// from the action actually taken on the peer's routes. An unknown but valid
// NLRI type or a withdrawal of a route never held is not malformed input.
func (s *Session) recordValidationAction(action message.RFC7606Action, validation *rfc7606Validation) {
	if validation.onlyTypedDiscard && action == message.RFC7606ActionTreatAsWithdraw {
		action = validation.result.Action
	}
	if strongest := max(action, validation.observedAction); strongest != message.RFC7606ActionNone {
		s.recordMalformedAction(strongest)
	} else if validation.typedDiscard {
		s.recordReceivedDisposition(malformedNLRIDiscard)
	}
}

// recordMalformedAction is called after the strongest semantic action is known.
// Its bitset belongs to the physical connection, whereas the totals belong to the peer.
func (s *Session) recordMalformedAction(action message.RFC7606Action) {
	if s.doctorPeer == nil {
		return
	}
	var reason refusalReason
	switch action {
	case message.RFC7606ActionAttributeDiscard:
		reason = malformedAttributeDiscard
	case message.RFC7606ActionTreatAsWithdraw:
		reason = malformedTreatAsWithdraw
	case message.RFC7606ActionSessionReset:
		reason = malformedSessionReset
	case message.RFC7606ActionNone:
		// No disposition was taken, so nothing was refused.
		return
	default:
		return
	}
	s.recordReceivedDisposition(reason)
}

// recordReceivedDisposition counts a message once for this disposition and
// announces the first occurrence on this physical connection while the peer's
// malformed-event budget allows it. Recent events group by subject, so the
// subject identifies both the connection and action; bounding raises per peer
// stops a flapping peer from evicting unrelated entries from the global error
// ring while preserving cumulative per-peer counts.
func (s *Session) recordReceivedDisposition(reason refusalReason) {
	p := s.doctorPeer
	if p == nil {
		return
	}
	p.recordRefusal(reason, 1, refusalDetail{})
	bit := uint32(1) << (reason - malformedAttributeDiscard)
	if s.malformedActions.Or(bit)&bit != 0 {
		return
	}
	if !p.allowMalformedEvent() {
		return
	}
	action := refusalReasons[reason].name
	var subject textbuf.Buffer
	subject.Str(p.addrString).Str(" connection ").Uint(s.connectionID).Str(" (").Str(action).Byte(')')
	report.RaiseErrorFix(reportSourceBGP, codeDoctorBGPMalformedFromPeer, subject.String(),
		"BGP peer "+p.addrString+" sent a message requiring this action: "+action+".", peerShowFix(p.addrString))
}
