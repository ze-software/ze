// Design: docs/architecture/pool-architecture.md -- the table of label stacks
// Related: reference.go -- the group that holds the table, and the marked read

package pool

import (
	"encoding/binary"
	"errors"
	"slices"

	"github.com/ze-software/ze/internal/component/bgp/attrtable"
)

// labelStack names the kind of value that a LabelsRef refers to.
type labelStack struct{}

// Labels holds each MPLS label stack once, with four octets for each label.
// Prefixes of one PE often have the same stack.
var Labels = attrtable.NewValues[labelStack](tables, "labels")

// errNoLabels answers a caller that asks for one more reference to no stack.
var errNoLabels = errors.New("the reference names no label stack")

// LabelsRef names a stored label stack. The zero value says that a path carries
// no labels.
type LabelsRef = attrtable.ValueRef[labelStack]

// InternLabels stores a label stack once, and answers with one reference to it,
// which the caller MUST give back with ReleaseLabels. An empty stack is not
// stored: its reference names none. An error says that the stack is not stored,
// and the reference names none.
func InternLabels(labels []uint32) (LabelsRef, error) {
	if len(labels) == 0 {
		return LabelsRef{}, nil
	}
	stack := make([]byte, 0, len(labels)*4)
	for _, label := range labels {
		stack = binary.LittleEndian.AppendUint32(stack, label)
	}
	return Labels.Store(stack)
}

// RetainLabels takes one more reference to a stored label stack.
func RetainLabels(ref LabelsRef) error {
	if ref.IsNone() {
		return errNoLabels
	}
	return Labels.Retain(ref)
}

// ReleaseLabels gives one reference back. One that names no stack does nothing.
func ReleaseLabels(ref LabelsRef) { release(Labels, ref) }

// ResolveLabels answers with a copy of the label stack ref names, and nil when
// it names none. The caller holds the path.
func ResolveLabels(ref LabelsRef) []uint32 {
	return AppendLabels(nil, ref)
}

// AppendLabels appends to dst the label stack ref names, top of stack first, and
// returns the extended slice. It appends nothing for a reference that names no
// stack or that the table cannot read, so a caller reads "no label stack" from an
// unchanged length. A dst with room for the stack makes the call allocate
// nothing, which is what a walk over a whole table needs (the MRT snapshot,
// storage.PeerRIB.IterateFamilyWire); ResolveLabels is the owned-copy form.
// The caller holds the path.
func AppendLabels(dst []uint32, ref LabelsRef) []uint32 {
	if ref.IsNone() {
		return dst
	}
	stack, err := Labels.Value(ref)
	if err != nil {
		return dst
	}
	entries := len(stack) / 4
	dst = slices.Grow(dst, entries)
	for i := range entries {
		dst = append(dst, binary.LittleEndian.Uint32(stack[i*4:]))
	}
	return dst
}
