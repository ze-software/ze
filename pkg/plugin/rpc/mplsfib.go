// Design: docs/architecture/mpls/mpls-kernel.md -- synchronous MPLS FIB RPC contract
// Related: ../../../internal/core/mplsfib/events.go -- engine-side EntryBatch and ValidateEntry
// Related: ../sdk/mplsfib.go -- SDK MPLS FIB client helpers

package rpc

import (
	"errors"
	"fmt"
	"net/netip"
)

// MethodMPLSFIBApply synchronously applies or removes MPLS forwarding entries
// (or retires a label source) through the engine's active data-plane writer.
const MethodMPLSFIBApply = "ze-plugin:mpls-fib-apply"

// Wire action and operation spellings for MPLSFIBEntry.
const (
	MPLSFIBActionAdd               = "add"
	MPLSFIBActionRemove            = "remove"
	MPLSFIBActionRemoveLabelSource = "remove-label-source"

	MPLSFIBOpPush = "push"
	MPLSFIBOpSwap = "swap"
	MPLSFIBOpPop  = "pop"

	// MPLSFIBMaxLabel is the 20-bit MPLS label ceiling (RFC 3032 Section 2.1).
	MPLSFIBMaxLabel uint32 = 1<<20 - 1
)

// MPLSFIBEntry mirrors internal/core/mplsfib.Entry as a self-contained value
// type across the plugin RPC boundary (in-process DirectBridge and forked TLS).
type MPLSFIBEntry struct {
	Action    string   `json:"action"`
	Op        string   `json:"op,omitempty"`
	InLabel   uint32   `json:"in-label,omitempty"`
	FEC       string   `json:"fec,omitempty"`
	TableID   uint32   `json:"table-id,omitempty"`
	OutLabels []uint32 `json:"out-labels,omitempty"`
	NextHop   string   `json:"next-hop,omitempty"`
	PathMTU   uint32   `json:"path-mtu,omitempty"`
	Source    uint16   `json:"source"`
}

// MPLSFIBApplyInput is the request payload for MethodMPLSFIBApply.
type MPLSFIBApplyInput struct {
	ReplayToken uint64         `json:"replay-token,omitempty"`
	Entries     []MPLSFIBEntry `json:"entries"`
}

// MPLSFIBApplyOutput is the response payload for MethodMPLSFIBApply.
type MPLSFIBApplyOutput struct {
	Applied uint32 `json:"applied"`
}

// Validate checks that the batch and every entry satisfy the MPLS FIB RPC
// wire invariants before touching the engine event bus.
func (in *MPLSFIBApplyInput) Validate() error {
	if in == nil {
		return errors.New("mpls-fib-apply: request is nil")
	}
	if len(in.Entries) == 0 {
		return errors.New("mpls-fib-apply: entries must not be empty")
	}
	hasSourceRemoval := false
	for i := range in.Entries {
		if err := in.Entries[i].Validate(); err != nil {
			return fmt.Errorf("mpls-fib-apply: entry[%d]: %w", i, err)
		}
		if in.Entries[i].Action == MPLSFIBActionRemoveLabelSource {
			hasSourceRemoval = true
		}
	}
	if hasSourceRemoval {
		if in.ReplayToken != 0 {
			return errors.New("mpls-fib-apply: remove-label-source cannot carry a replay-token")
		}
		if len(in.Entries) != 1 {
			return errors.New("mpls-fib-apply: remove-label-source cannot be mixed with other entries")
		}
	}
	return nil
}

// Validate checks one MPLSFIBEntry against the wire contract.
func (e *MPLSFIBEntry) Validate() error {
	if e == nil {
		return errors.New("entry is nil")
	}
	if e.Source == 0 {
		return errors.New("source must be nonzero")
	}
	switch e.Action {
	case MPLSFIBActionAdd, MPLSFIBActionRemove:
		return e.validateRouteEntry()
	case MPLSFIBActionRemoveLabelSource:
		return e.validateRemoveLabelSource()
	default:
		// Open boundary: entries arrive over JSON from external plugins.
		return fmt.Errorf("unsupported action %q", e.Action)
	}
}

func (e *MPLSFIBEntry) validateRemoveLabelSource() error {
	if e.Op != "" {
		return errors.New("remove-label-source forbids op")
	}
	if e.InLabel != 0 {
		return errors.New("remove-label-source forbids in-label")
	}
	if e.FEC != "" {
		return errors.New("remove-label-source forbids fec")
	}
	if e.TableID != 0 {
		return errors.New("remove-label-source forbids table-id")
	}
	if len(e.OutLabels) != 0 {
		return errors.New("remove-label-source forbids out-labels")
	}
	if e.NextHop != "" {
		return errors.New("remove-label-source forbids next-hop")
	}
	if e.PathMTU != 0 {
		return errors.New("remove-label-source forbids path-mtu")
	}
	return nil
}

func (e *MPLSFIBEntry) validateRouteEntry() error {
	if e.InLabel > MPLSFIBMaxLabel {
		return fmt.Errorf("in-label %d exceeds 20-bit maximum %d", e.InLabel, MPLSFIBMaxLabel)
	}
	if e.FEC != "" {
		if _, err := netip.ParsePrefix(e.FEC); err != nil {
			return fmt.Errorf("invalid fec %q: %w", e.FEC, err)
		}
	}
	if e.NextHop != "" {
		if _, err := netip.ParseAddr(e.NextHop); err != nil {
			return fmt.Errorf("invalid next-hop %q: %w", e.NextHop, err)
		}
	}
	for i, lbl := range e.OutLabels {
		if lbl > MPLSFIBMaxLabel {
			return fmt.Errorf("out-labels[%d] %d exceeds 20-bit maximum %d", i, lbl, MPLSFIBMaxLabel)
		}
	}
	switch e.Op {
	case MPLSFIBOpPush:
		if e.TableID == 0 {
			return errors.New("push requires a nonzero table-id")
		}
		return nil
	case MPLSFIBOpSwap:
		if e.TableID != 0 {
			return errors.New("swap requires table-id zero")
		}
		if e.Action == MPLSFIBActionAdd {
			if len(e.OutLabels) == 0 {
				return errors.New("swap requires non-empty out-labels")
			}
		}
		return nil
	case MPLSFIBOpPop:
		if e.TableID != 0 {
			if e.NextHop != "" {
				return errors.New("pop with table-id requires no next-hop")
			}
		}
		if e.Action == MPLSFIBActionAdd {
			if len(e.OutLabels) != 0 {
				return errors.New("pop forbids out-labels")
			}
		}
		return nil
	default:
		// Open boundary: entries arrive over JSON from external plugins.
		return fmt.Errorf("unsupported op %q", e.Op)
	}
}
