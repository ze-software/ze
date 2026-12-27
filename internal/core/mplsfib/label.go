// Design: docs/architecture/mpls/mpls-kernel.md -- the one label validation every label writer applies
// Related: events.go -- Entry, the value this file judges
// Related: pathmtu.go -- MaxLabelStack, the stack depth bound
// RFC: standards/rfc/short/rfc3031.md
// RFC: standards/rfc/short/rfc3032.md

package mplsfib

import (
	"errors"
	"fmt"

	"github.com/ze-software/ze/internal/core/networkinstance"
)

// MaxLabel is the largest label value a label stack entry can carry.
//
// RFC 3032 Section 2.1: "Label:  Label Value, 20 bits".
const MaxLabel uint32 = 1<<20 - 1

// ErrEmptyLabelStack refuses a swap, or a labeled route, that imposes no label.
var ErrEmptyLabelStack = errors.New("mpls: empty label stack")

// errImplicitNullImposed refuses an outgoing stack that holds Implicit NULL.
var errImplicitNullImposed = errors.New("mpls: label 3 is Implicit NULL, which never travels in a packet (RFC 3032 Section 2.1): the producer must send the stack without it")

// ValidateOutLabels judges an outgoing label stack: one to MaxLabelStack
// labels, each within 20 bits and none of them Implicit NULL. Every label
// writer (fib-kernel, fib-vpp) calls it, for a swap entry, a labeled push entry
// and a labeled best change alike, and so does the system RIB's publication
// check (sysrib routeViewValidateOutputTarget), for a labeled best change before
// a writer is sent it, so the rule is declared once. An empty stack is refused:
// a caller that accepts one (an Implicit NULL push) decides that before it
// calls.
//
// RFC 3032 Section 2.1: "A value of 3 represents the \"Implicit NULL Label\".
// This is a label that an LSR may assign and distribute, but which never
// actually appears in the encapsulation."
//
// A producer drops label 3 before it reaches a writer (sysrib imposedLabels,
// rsvpte imposedLabels), so a stack refused for it is a producer defect. A
// writer refuses the one entry. The publication check refuses the whole batch,
// which stops the system RIB's plugin (sysrib routeViewWorker.fail).
func ValidateOutLabels(labels []uint32) error {
	if len(labels) == 0 {
		return ErrEmptyLabelStack
	}
	// MaxLabelStack also sizes the path MTU floor producers apply.
	if len(labels) > MaxLabelStack {
		return fmt.Errorf("mpls: label stack depth %d exceeds limit %d", len(labels), MaxLabelStack)
	}
	for _, label := range labels {
		if label > MaxLabel {
			return fmt.Errorf("mpls: label %d exceeds 20-bit maximum %d", label, MaxLabel)
		}
		if label == labelImplicitNull {
			return errImplicitNullImposed
		}
	}
	return nil
}

// ValidateEntry judges one entry with the rules every label writer shares,
// before the writer looks at its own ownership map or programs anything. A
// writer adds only what its own data plane cannot do (fib-kernel's private
// table namespace, fib-vpp's refusal of a private table) after this returns
// nil.
//
// An add is judged in full. A remove is judged on its key alone, because it
// carries no stack. ActionRemoveLabelSource names only a source and passes.
func ValidateEntry(e *Entry) error {
	switch e.Action {
	case ActionAdd:
		if err := validateEntryKey(e); err != nil {
			return err
		}
		return validateEntryStack(e)
	case ActionRemove:
		return validateEntryKey(e)
	case ActionRemoveLabelSource:
		return nil
	case ActionUnspecified:
		return fmt.Errorf("mpls-fib: unsupported entry action %d", e.Action)
	default:
		// Entry actions are open inputs from MPLS forwarding producers.
		return fmt.Errorf("mpls-fib: unsupported entry action %d", e.Action)
	}
}

// validateEntryKey judges what identifies an entry: a swap is keyed by its
// incoming label in the global label space, so it requires table zero and a
// label within 20 bits. A pop carries a 20-bit incoming label and either table
// zero (default lookup) or, with no next-hop, a valid IP route table (254 or a
// VRF table 1000..1999) for VRF termination. A push is keyed by its FEC and a
// nonzero private table (such as an RSVP-TE facility-backup context); table-0 IP
// pushes flow through sysrib rather than (mpls-fib, entry).
func validateEntryKey(e *Entry) error {
	switch e.Op {
	case OpPush:
		if e.TableID == 0 {
			return errors.New("mpls-fib: table-0 push is refused; table-0 MPLS pushes flow through sysrib")
		}
		return nil
	case OpSwap:
		if e.TableID != 0 {
			return errors.New("mpls-fib: swap requires table zero")
		}
		if e.InLabel > MaxLabel {
			return fmt.Errorf("mpls-fib: in-label %d exceeds 20 bits", e.InLabel)
		}
		return nil
	case OpPop:
		if e.InLabel > MaxLabel {
			return fmt.Errorf("mpls-fib: in-label %d exceeds 20 bits", e.InLabel)
		}
		if e.TableID == 0 {
			return nil
		}
		if e.NextHop.IsValid() {
			return errors.New("mpls-fib: pop with table requires no next-hop")
		}
		if err := networkinstance.ValidateRouteTable(e.TableID); err != nil {
			return fmt.Errorf("mpls-fib: pop table %d invalid: %w", e.TableID, err)
		}
		return nil
	case OpUnspecified:
		return fmt.Errorf("mpls-fib: unsupported label operation %d", e.Op)
	default:
		// Label operations are open inputs from MPLS forwarding producers.
		return fmt.Errorf("mpls-fib: unsupported label operation %d", e.Op)
	}
}

// validateEntryStack judges the outgoing stack an add imposes.
func validateEntryStack(e *Entry) error {
	switch e.Op {
	case OpPush:
		// RFC 3032 Section 2.1: Implicit NULL is a label "which never actually
		// appears in the encapsulation". An empty push stack forwards the FEC
		// as plain IP toward the next hop, so only a non-empty one is judged.
		if len(e.OutLabels) == 0 {
			return nil
		}
		return ValidateOutLabels(e.OutLabels)
	case OpSwap:
		// RFC 3031 Section 3.10: "replace the label at the top of the label
		// stack with a specified new label, and then push one or more
		// specified new labels onto the label stack."
		return ValidateOutLabels(e.OutLabels)
	case OpPop:
		// RFC 3031 Section 3.10: "pop the label stack". A pop imposes nothing,
		// so a pop that carries an out-label is a producer defect.
		if len(e.OutLabels) != 0 {
			return fmt.Errorf("mpls-fib: pop of in-label %d carries %d out-labels", e.InLabel, len(e.OutLabels))
		}
		return nil
	case OpUnspecified:
		return fmt.Errorf("mpls-fib: unsupported label operation %d", e.Op)
	default:
		// Label operations are open inputs from MPLS forwarding producers.
		return fmt.Errorf("mpls-fib: unsupported label operation %d", e.Op)
	}
}
