// Design: docs/architecture/pool-architecture.md -- Adj-RIB-Out wire attribute pool
// Related: ribout.go -- the pool that holds the blocks
// Related: reference.go -- Ref, and the marked read

package pool

import "errors"

// errNoSentBlock answers a caller that asks for the block of a route without one.
var errNoSentBlock = errors.New("the reference names no sent attribute block")

// sentBlock names the kind of value that a SentRef refers to.
type sentBlock struct{}

// SentRef names a sent attribute block, or the export input that it came from.
type SentRef = Ref[sentBlock]

// StoreSent stores block once, and answers with one reference to it. block is
// copied. The caller MUST give the reference back with ReleaseSent. An error
// says that the block is not stored, and the reference names none.
func StoreSent(block []byte) (SentRef, error) {
	h, err := RibOut.Intern(block)
	if err != nil {
		return SentRef{}, err
	}
	return refOf[sentBlock](h), nil
}

// SentBlock borrows a stored block. It is good while the caller holds a
// reference, or the lock that keeps the route in its store. It MUST NOT be
// written.
func SentBlock(ref SentRef) ([]byte, error) {
	if ref.IsNone() {
		return nil, errNoSentBlock
	}
	return RibOut.Get(ref.handle())
}

// RetainSent takes one more reference to a stored block.
func RetainSent(ref SentRef) error {
	if ref.IsNone() {
		return errNoSentBlock
	}
	return RibOut.AddRef(ref.handle())
}

// ReleaseSent gives one reference back. One that names no block does nothing.
func ReleaseSent(ref SentRef) { releaseRef(RibOut, ref) }
