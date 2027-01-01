// Design: docs/architecture/pool-architecture.md -- per-attribute pool instances
// Related: reference.go -- Ref, and the marked read

package pool

import (
	"encoding/binary"
	"errors"
	"slices"

	"github.com/ze-software/ze/internal/component/bgp/attrpool"
)

// Labels stores MPLS label stacks as pooled byte slices. Each label is
// 4 bytes (uint32, little-endian). The pool deduplicates identical label
// stacks across routes (common for PE-originated prefixes sharing a label).
var Labels *attrpool.Pool

func init() {
	Labels = mustPool(15, 1<<12, shardsHot) // label stacks diverse across prefixes
}

// errNoLabels answers a caller that asks for one more reference to no stack.
var errNoLabels = errors.New("the reference names no label stack")

// labelStack names the kind of value that a LabelsRef refers to.
type labelStack struct{}

// LabelsRef names a stored label stack. The zero value says that a path carries
// no labels.
type LabelsRef = Ref[labelStack]

// InternLabels stores a label stack once, and answers with one reference to it,
// which the caller MUST give back with ReleaseLabels. An empty stack is not
// stored: its reference names none. An error says that the stack is not stored,
// and the reference names none.
func InternLabels(labels []uint32) (LabelsRef, error) {
	if len(labels) == 0 {
		return LabelsRef{}, nil
	}
	buf := make([]byte, len(labels)*4)
	for i, l := range labels {
		binary.LittleEndian.PutUint32(buf[i*4:], l)
	}
	h, err := Labels.Intern(buf)
	if err != nil {
		return LabelsRef{}, err
	}
	return refOf[labelStack](h), nil
}

// RetainLabels takes one more reference to a stored label stack.
func RetainLabels(ref LabelsRef) error {
	if ref.IsNone() {
		return errNoLabels
	}
	return Labels.AddRef(ref.handle())
}

// ReleaseLabels gives one reference back. One that names no stack does nothing.
func ReleaseLabels(ref LabelsRef) { releaseRef(Labels, ref) }

// ResolveLabels answers with a copy of the label stack ref names, and nil when
// it names none. The caller holds the path.
func ResolveLabels(ref LabelsRef) []uint32 {
	return AppendLabels(nil, ref)
}

// AppendLabels appends to dst the label stack ref names, top of stack first, and
// returns the extended slice. It appends nothing for a reference that names no
// stack or that the pool cannot read, so a caller reads "no label stack" from an
// unchanged length. A dst with room for the stack makes the call allocate
// nothing, which is what a walk over a whole table needs (the MRT snapshot,
// storage.PeerRIB.IterateFamilyWire); ResolveLabels is the owned-copy form.
// The caller holds the path.
func AppendLabels(dst []uint32, ref LabelsRef) []uint32 {
	if ref.IsNone() {
		return dst
	}
	data, err := Labels.Get(ref.handle())
	if err != nil {
		return dst
	}
	entries := len(data) / 4
	dst = slices.Grow(dst, entries)
	for i := range entries {
		dst = append(dst, binary.LittleEndian.Uint32(data[i*4:]))
	}
	return dst
}
