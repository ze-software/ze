// Design: standards/rfc/short/rfc5880.md -- Section 6.7.3 / 6.8.1 (RcvAuthSeq)
//
// Sequence-number replay protection for Keyed and Meticulous Keyed
// authentication. RFC 5880 Section 6.8.1 describes bfd.RcvAuthSeq as
// the last sequence number received from the peer. Sections 6.7.3 and
// 6.7.4 open a window above it, in the unsigned 32-bit circular space:
//
//   - Keyed variants (MD5, SHA1): bfd.RcvAuthSeq to
//     bfd.RcvAuthSeq + 3 * Detect Mult inclusive.
//   - Meticulous variants: bfd.RcvAuthSeq + 1 to
//     bfd.RcvAuthSeq + 3 * Detect Mult inclusive.
//
// A packet outside the window is discarded. Check only inspects. The
// verifier calls Advance for the first packet before the digest step,
// as Section 6.7.3 orders, and afterwards only once the digest has
// matched, so once bfd.AuthSeqKnown is 1 a packet that fails
// authentication never moves bfd.RcvAuthSeq.
//
// Forget sets bfd.AuthSeqKnown back to 0, for a peer that has been
// silent for twice the Detection Time (Section 6.8.1).
package auth

import "sync/atomic"

// SeqState tracks bfd.RcvAuthSeq for one session. All methods are
// safe for concurrent use via sync/atomic; in ze the verifier runs
// from the single express-loop goroutine so the atomicity is
// defensive rather than performance-critical.
type SeqState struct {
	last atomic.Uint32
	// initialized is bfd.AuthSeqKnown: whether a packet has reached the
	// Sequence Number step since the session was created or since the last
	// Forget. While it is false any value is acceptable, Advance records
	// it, and last means nothing.
	initialized atomic.Bool
}

// Check reports whether seq lies in the replay window above
// bfd.RcvAuthSeq. detectMult is the Detect Mult field of the received
// packet. While bfd.AuthSeqKnown is 0, before the first packet and after
// Forget, every sequence passes.
//
// RFC 5880 Section 6.7.3: "For Keyed MD5, if the sequence number lies
// outside of the range of bfd.RcvAuthSeq to bfd.RcvAuthSeq+(3*Detect Mult)
// inclusive (when treated as an unsigned 32-bit circular number space), the
// received packet MUST be discarded. For Meticulous Keyed MD5, if the
// sequence number lies outside of the range of bfd.RcvAuthSeq+1 to
// bfd.RcvAuthSeq+(3*Detect Mult) inclusive (when treated as an unsigned
// 32-bit circular number space) the received packet MUST be discarded."
// Section 6.7.4 states the same for Keyed and Meticulous Keyed SHA1.
//
// Check does NOT mutate SeqState; a failing verify after a successful
// Check leaves the last-accepted sequence unchanged.
func (s *SeqState) Check(seq uint32, meticulous bool, detectMult uint8) error {
	if !s.initialized.Load() {
		return nil
	}
	// Unsigned subtraction wraps, so ahead is the distance forward from
	// bfd.RcvAuthSeq in the circular space, and a sequence behind it reads
	// as more than 2^31 ahead.
	ahead := seq - s.last.Load()
	if meticulous && ahead == 0 {
		return ErrSequenceOutsideWindow
	}
	if ahead > 3*uint32(detectMult) {
		return ErrSequenceOutsideWindow
	}
	return nil
}

// Advance records seq as bfd.RcvAuthSeq and sets bfd.AuthSeqKnown. The
// caller MUST have accepted seq through Check first: Check is what keeps
// the stored value inside the window, so Advance stores without comparing.
// The verifier calls it twice for a first packet: to seed the floor before
// the digest step and again once the digest has matched.
func (s *SeqState) Advance(seq uint32) {
	s.last.Store(seq)
	s.initialized.Store(true)
}

// Forget sets bfd.AuthSeqKnown to 0, so the next packet passes Check with
// any sequence number and sets bfd.RcvAuthSeq. Only the timer pass of the
// session may call it: a packet, accepted or not, never does.
//
// RFC 5880 Section 6.8.1: "This variable MUST be set to zero after no
// packets have been received on this session for at least twice the
// Detection Time."
func (s *SeqState) Forget() { s.initialized.Store(false) }

// Last returns the sequence number Advance stored last, or zero before
// the first call. Forget leaves it in place; it bounds nothing while
// Initialized answers false.
func (s *SeqState) Last() uint32 { return s.last.Load() }

// Initialized reports bfd.AuthSeqKnown: whether Advance has been called
// since the session was created or since the last Forget.
func (s *SeqState) Initialized() bool { return s.initialized.Load() }
