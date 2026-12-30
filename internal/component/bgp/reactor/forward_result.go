// Design: docs/architecture/bgp/structural-forwarding.md -- failed source-removal preparation ends its captured session.
// Related: forward_validation.go -- settlement after forwarding locks are released.
// Related: aigp_readvertise.go -- the replay's separate dispatch-lock owner.
package reactor

import (
	"errors"

	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
)

// errForwardWithdrawn reports that no destination was announced the UPDATE,
// because it could not be sent to them as it is, and that the withdrawal of its
// routes was queued or staged in its place (RFC 4271 Section 9.1.3). The
// destination's writer sends that withdrawal only where the peer holds an
// earlier version.
//
// It covers the UPDATE as a whole: when the UPDATE is forwarded in sections and
// one of them is announced to a destination, the forward is a success
// (finishSections).
//
// It is not errAllDestinationsSuppressed: no policy decided it. It is not
// errNoEstablishedPeersToForwardTo either: the same UPDATE would be refused
// again, so nothing is owed a retry. A caller that writes what a forward staged
// MUST write it on this error too, or the peer keeps the earlier version.
var errForwardWithdrawn = errors.New("route not announced: the update could not be sent as it is, and any earlier version is withdrawn")

// forwardTally counts what one section of a fan-out did with the messages it
// owed its destinations.
type forwardTally struct {
	owed       int // messages the destinations should be sent, dropped ones included
	dispatched int // messages a worker, a stage or a replay plan took
	refused    int // staged withdrawals that stand in for a refused announcement
}

// outcome answers what the section reports when it dispatched something.
// Anything beyond the refused announcements is a delivery, and partial delivery
// is success. With none, a message that was dropped outranks the withdrawals,
// because a retry is owed for it.
func (t forwardTally) outcome() error {
	if t.refused == 0 {
		return nil
	}
	if t.dispatched > t.refused {
		return nil
	}
	if t.dispatched < t.owed {
		return errNoEstablishedPeersToForwardTo
	}
	return errForwardWithdrawn
}

// forwardResult keeps ordinary forwarding outcomes separate from sessions
// whose accepted source removals could not be prepared. The zero value is an
// undecided result: a producer sets err, a sent receipt or fatal before returning.
// fatal is private to one synchronous fan-out, shared across its partitions;
// nil means no failed session and allocates nothing on the normal path.
type forwardResult struct {
	err           error
	dispatched    bool
	trackDelivery bool
	// announced says that a section naming reachable routes was delivered, not
	// only withdrawn in place of a refused announcement. Only a partitioned
	// fan-out sets it (tallied).
	announced bool
	sent      [4]*Session
	extra     map[*Session]struct{}
	fatal     map[*Session]error
}

func (r *forwardResult) fail(session *Session, cause error) {
	if session == nil {
		return // No captured connection remains to retire.
	}
	if r.fatal == nil {
		r.fatal = make(map[*Session]error)
	}
	if _, exists := r.fatal[session]; exists {
		return
	}
	r.fatal[session] = cause
}

func (r forwardResult) failed(session *Session) bool {
	_, failed := r.fatal[session]
	return failed
}

// tallied settles what one section did with the messages it owed. section is the
// UPDATE it forwarded, read only when the fan-out is partitioned (trackDelivery,
// the AIGP partitions): there a section that only withdraws announces nothing,
// so it cannot answer for a refused one.
func (r *forwardResult) tallied(tally forwardTally, section *wireu.WireUpdate) {
	r.err = tally.outcome()
	if !r.trackDelivery {
		return
	}
	if tally.dispatched <= tally.refused {
		return
	}
	announces, err := sentAnnounces(section)
	r.announced = err == nil && announces
}

func (r *forwardResult) merge(part forwardResult) {
	r.dispatched = r.dispatched || part.dispatched
	r.announced = r.announced || part.announced
	r.trackDelivery = r.trackDelivery || part.trackDelivery
	if r.fatal == nil {
		r.fatal = part.fatal
	}
	for session, cause := range part.fatal {
		r.fail(session, cause)
	}
	for _, session := range part.sent {
		r.sentTo(session)
	}
	for session := range part.extra {
		r.sentTo(session)
	}
}

// mergeSection merges part, the result of one section of the UPDATE, and keeps
// its error for the end of the fan-out. A section that failed does not stop the
// later ones: each can carry withdrawals the destinations are owed. The first
// failure that is owed a retry outranks errForwardWithdrawn, and a policy
// suppression is no failure.
func (r *forwardResult) mergeSection(part forwardResult) {
	r.merge(part)
	if part.err == nil {
		return
	}
	if errors.Is(part.err, errAllDestinationsSuppressed) {
		return
	}
	if r.err != nil {
		if !errors.Is(r.err, errForwardWithdrawn) {
			return
		}
	}
	r.err = part.err
}

// finishSections settles a result every section was merged into.
//
// errForwardWithdrawn says that nothing was announced, so a section that was
// announced clears it, as a delivery does within one section
// (forwardTally.outcome). An error that is owed a retry stays.
func (r *forwardResult) finishSections() {
	if r.err != nil {
		if r.announced {
			if errors.Is(r.err, errForwardWithdrawn) {
				r.err = nil
			}
		}
		return
	}
	if r.delivered() {
		return
	}
	if len(r.fatal) == 0 {
		r.err = errAllDestinationsSuppressed
	}
}

// sentTo records captured connection identity. Four common destinations need
// no allocation; additional receipts are bounded by this call's actual fan-out.
func (r *forwardResult) sentTo(session *Session) {
	if session == nil {
		return
	}
	r.dispatched = true
	if !r.trackDelivery {
		return
	}
	for i, sent := range r.sent {
		if sent == session {
			return
		}
		if sent == nil {
			r.sent[i] = session
			return
		}
	}
	if r.extra == nil {
		r.extra = make(map[*Session]struct{})
	}
	r.extra[session] = struct{}{}
}

func (r forwardResult) delivered() bool {
	if !r.trackDelivery {
		return r.dispatched
	}
	return r.deliveries() != 0
}

func (r forwardResult) deliveries() int {
	count := 0
	for _, session := range r.sent {
		if session != nil {
			if !r.failed(session) {
				count++
			}
		}
	}
	for session := range r.extra {
		if !r.failed(session) {
			count++
		}
	}
	return count
}

// outcome preserves partial-delivery success. A fatal-only result must not
// claim that any survivor reached a destination, and a fatal session is not
// hidden by the withdrawals other destinations were sent.
func (r forwardResult) outcome() error {
	if r.err != nil {
		if len(r.fatal) != 0 {
			if errors.Is(r.err, errForwardWithdrawn) {
				return errNoEstablishedPeersToForwardTo
			}
		}
		return r.err
	}
	if r.delivered() {
		return nil
	}
	if len(r.fatal) != 0 {
		return errNoEstablishedPeersToForwardTo
	}
	return nil
}

// settle MUST run after the source validation and AIGP dispatch locks are
// released: the close writes a NOTIFICATION to a client that may not read, and
// the forwards of every source would wait for it. It closes
// only captured sessions, never a replacement found through the peer. The
// notified close intentionally takes normal BGP removal rather than GR retention.
// Not safe for concurrent use with this fan-out's producers.
func (r forwardResult) settle() {
	for session := range r.fatal {
		session.teardownAutomatic(message.NotifyCeaseOutOfResources, "") //nolint:errcheck // teardownSession always returns nil after closing this captured connection.
	}
}
