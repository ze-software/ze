// Design: docs/architecture/pool-architecture.md -- references to stored values, and marked reads
// Related: labels.go -- references to label stacks
// Related: ribout.go -- references to sent attribute blocks

package pool

import (
	"github.com/ze-software/ze/internal/component/bgp/attrpool"
	"github.com/ze-software/ze/internal/component/bgp/attrtable"
)

// readers counts the marked reads of this plugin process, and will hold the
// attribute tables. Over attrpool a mark protects nothing yet: attrpool never
// writes again over octets it handed out. The marks stand where the tables need
// them, so that the readers do not change again.
var readers = attrtable.NewGroup()

// Mark begins a marked read of stored attributes, labels or sent blocks. The
// caller MUST take it before the route it reads, MUST defer End on the result,
// and MUST end it before anything that can wait (attrtable.Mark).
func Mark(kind attrtable.ReaderKind) attrtable.Mark {
	return readers.Mark(kind)
}

// Ref names one stored value. K only names the kind of value, so the compiler
// refuses a reference to another kind. The zero value names none. Two
// references are equal when they name one value, for as long as it is held.
type Ref[K any] struct {
	// bits is the complement of the handle, so that zero is InvalidHandle.
	bits uint32
}

func refOf[K any](h attrpool.Handle) Ref[K] { return Ref[K]{bits: ^uint32(h)} }

func (r Ref[K]) handle() attrpool.Handle { return attrpool.Handle(^r.bits) }

// IsNone reports whether the reference names no value.
func (r Ref[K]) IsNone() bool { return r.bits == 0 }

// releaseRef gives one reference back. One that names none has nothing to give
// back. The pool refuses a wrong one and changes nothing, which no caller can
// repair, so there is no answer.
func releaseRef[K any](p *attrpool.Pool, r Ref[K]) {
	if r.IsNone() {
		return
	}
	_ = p.Release(r.handle())
}
