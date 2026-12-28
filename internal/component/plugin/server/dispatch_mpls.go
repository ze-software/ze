// Design: docs/architecture/mpls/mpls-kernel.md -- synchronous mpls-fib-apply RPC handler
// Related: dispatch_registry.go -- engineOps registration for MethodMPLSFIBApply
// Related: bus_op_gate.go -- busMsgMPLSFIBEntry send authorization

package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"slices"

	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/core/mplsfib"
	"github.com/ze-software/ze/internal/core/replay"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

func (s *Server) opMPLSFIBApply(_ context.Context, _ *process.Process, params json.RawMessage) (any, error) {
	if s == nil {
		return nil, errors.New("mpls-fib-apply: plugin server is nil")
	}
	var input rpc.MPLSFIBApplyInput
	if err := json.Unmarshal(params, &input); err != nil {
		var tb textbuf.Buffer
		return nil, &rpc.RPCCallError{Message: tb.Str("invalid mpls-fib-apply params: ").Err(err).String()}
	}
	entries, err := parseMPLSFIBInput(&input)
	if err != nil {
		return nil, &rpc.RPCCallError{Message: err.Error()}
	}
	if replay.IsReplay(input.ReplayToken) {
		if err := mplsfib.ApplyReplay(s, input.ReplayToken, entries); err != nil {
			return nil, err
		}
		return &rpc.MPLSFIBApplyOutput{Applied: uint32(len(entries))}, nil
	}
	if err := mplsfib.Apply(s, entries); err != nil {
		return nil, err
	}
	return &rpc.MPLSFIBApplyOutput{Applied: uint32(len(entries))}, nil
}

func parseMPLSFIBInput(input *rpc.MPLSFIBApplyInput) ([]mplsfib.Entry, error) {
	if len(input.Entries) == 0 {
		return nil, errors.New("mpls-fib-apply: entries must not be empty")
	}
	entries := make([]mplsfib.Entry, 0, len(input.Entries))
	hasRemoveSource := false
	for i := range input.Entries {
		entry, err := convertMPLSFIBEntry(&input.Entries[i])
		if err != nil {
			return nil, fmt.Errorf("mpls-fib-apply: entry[%d]: %w", i, err)
		}
		if entry.Action == mplsfib.ActionRemoveLabelSource {
			hasRemoveSource = true
		}
		entries = append(entries, entry)
	}
	if hasRemoveSource {
		if replay.IsReplay(input.ReplayToken) {
			return nil, errors.New("mpls-fib-apply: remove-label-source cannot carry a replay-token")
		}
		if len(entries) != 1 {
			return nil, errors.New("mpls-fib-apply: remove-label-source cannot be mixed with other entries")
		}
	}
	return entries, nil
}

func convertMPLSFIBEntry(wire *rpc.MPLSFIBEntry) (mplsfib.Entry, error) {
	if wire.Source == 0 {
		return mplsfib.Entry{}, errors.New("source must be nonzero")
	}
	action, err := parseMPLSFIBAction(wire.Action)
	if err != nil {
		return mplsfib.Entry{}, err
	}
	if action == mplsfib.ActionRemoveLabelSource {
		if err := validateWireRemoveSourceFields(wire); err != nil {
			return mplsfib.Entry{}, err
		}
		return mplsfib.Entry{
			Action: mplsfib.ActionRemoveLabelSource,
			Source: wire.Source,
		}, nil
	}
	op, err := parseMPLSFIBOp(wire.Op)
	if err != nil {
		return mplsfib.Entry{}, err
	}
	if wire.InLabel > mplsfib.MaxLabel {
		return mplsfib.Entry{}, fmt.Errorf("in-label %d exceeds 20-bit maximum %d", wire.InLabel, mplsfib.MaxLabel)
	}
	var fec netip.Prefix
	if wire.FEC != "" {
		fec, err = netip.ParsePrefix(wire.FEC)
		if err != nil {
			return mplsfib.Entry{}, fmt.Errorf("invalid fec %q: %w", wire.FEC, err)
		}
	}
	var nextHop netip.Addr
	if wire.NextHop != "" {
		nextHop, err = netip.ParseAddr(wire.NextHop)
		if err != nil {
			return mplsfib.Entry{}, fmt.Errorf("invalid next-hop %q: %w", wire.NextHop, err)
		}
	}
	for i, lbl := range wire.OutLabels {
		if lbl > mplsfib.MaxLabel {
			return mplsfib.Entry{}, fmt.Errorf("out-labels[%d] %d exceeds 20-bit maximum %d", i, lbl, mplsfib.MaxLabel)
		}
	}
	entry := mplsfib.Entry{
		Action:    action,
		Op:        op,
		InLabel:   wire.InLabel,
		FEC:       fec,
		TableID:   wire.TableID,
		OutLabels: slices.Clone(wire.OutLabels),
		NextHop:   nextHop,
		PathMTU:   wire.PathMTU,
		Source:    wire.Source,
	}
	if err := mplsfib.ValidateEntry(&entry); err != nil {
		return mplsfib.Entry{}, err
	}
	return entry, nil
}

func validateWireRemoveSourceFields(wire *rpc.MPLSFIBEntry) error {
	if wire.Op != "" {
		return errors.New("remove-label-source forbids op")
	}
	if wire.InLabel != 0 {
		return errors.New("remove-label-source forbids in-label")
	}
	if wire.FEC != "" {
		return errors.New("remove-label-source forbids fec")
	}
	if wire.TableID != 0 {
		return errors.New("remove-label-source forbids table-id")
	}
	if len(wire.OutLabels) != 0 {
		return errors.New("remove-label-source forbids out-labels")
	}
	if wire.NextHop != "" {
		return errors.New("remove-label-source forbids next-hop")
	}
	if wire.PathMTU != 0 {
		return errors.New("remove-label-source forbids path-mtu")
	}
	return nil
}

func parseMPLSFIBAction(action string) (mplsfib.Action, error) {
	switch action {
	case rpc.MPLSFIBActionAdd:
		return mplsfib.ActionAdd, nil
	case rpc.MPLSFIBActionRemove:
		return mplsfib.ActionRemove, nil
	case rpc.MPLSFIBActionRemoveLabelSource:
		return mplsfib.ActionRemoveLabelSource, nil
	default:
		// Open boundary: wire entries arrive over JSON from external plugins.
		return mplsfib.ActionUnspecified, fmt.Errorf("unsupported action %q", action)
	}
}

func parseMPLSFIBOp(op string) (mplsfib.Op, error) {
	switch op {
	case rpc.MPLSFIBOpPush:
		return mplsfib.OpPush, nil
	case rpc.MPLSFIBOpSwap:
		return mplsfib.OpSwap, nil
	case rpc.MPLSFIBOpPop:
		return mplsfib.OpPop, nil
	default:
		// Open boundary: wire entries arrive over JSON from external plugins.
		return mplsfib.OpUnspecified, fmt.Errorf("unsupported op %q", op)
	}
}
