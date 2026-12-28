// Design: docs/architecture/mpls/mpls-kernel.md -- synchronous MPLS FIB SDK methods
// Related: ../rpc/mplsfib.go -- wire RPC types and MethodMPLSFIBApply

package sdk

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// ApplyMPLSEntries synchronously installs or removes a batch of MPLS
// forwarding entries through the engine's active data-plane writer and returns
// the acknowledged entry count.
func (p *Plugin) ApplyMPLSEntries(ctx context.Context, entries []rpc.MPLSFIBEntry) (uint32, error) {
	input := &rpc.MPLSFIBApplyInput{
		Entries: entries,
	}
	if err := input.Validate(); err != nil {
		return 0, err
	}
	return p.applyMPLSFIB(ctx, input)
}

// ApplyMPLSReplayEntries synchronously re-applies a batch of MPLS forwarding
// entries tagged with a nonzero replay token from (mpls-fib, replay-request).
func (p *Plugin) ApplyMPLSReplayEntries(ctx context.Context, replayToken uint64, entries []rpc.MPLSFIBEntry) (uint32, error) {
	if replayToken == 0 {
		return 0, errors.New("mpls-fib-apply: replay requires a nonzero replay-token")
	}
	input := &rpc.MPLSFIBApplyInput{
		ReplayToken: replayToken,
		Entries:     entries,
	}
	if err := input.Validate(); err != nil {
		return 0, err
	}
	return p.applyMPLSFIB(ctx, input)
}

// RemoveMPLSLabelSource synchronously retires all AF_MPLS swap/pop labels
// retained by the native forwarding owner for source.
func (p *Plugin) RemoveMPLSLabelSource(ctx context.Context, source uint16) error {
	if source == 0 {
		return errors.New("mpls-fib-apply: remove-label-source requires a nonzero source")
	}
	input := &rpc.MPLSFIBApplyInput{
		Entries: []rpc.MPLSFIBEntry{{
			Action: rpc.MPLSFIBActionRemoveLabelSource,
			Source: source,
		}},
	}
	_, err := p.applyMPLSFIB(ctx, input)
	return err
}

func (p *Plugin) applyMPLSFIB(ctx context.Context, input *rpc.MPLSFIBApplyInput) (uint32, error) {
	if p == nil {
		return 0, errors.New("mpls-fib-apply: plugin is nil")
	}
	result, err := p.callEngineWithResult(ctx, rpc.MethodMPLSFIBApply, input)
	if err != nil {
		return 0, err
	}
	var out rpc.MPLSFIBApplyOutput
	if err := json.Unmarshal(result, &out); err != nil {
		return 0, fmt.Errorf("unmarshal mpls-fib-apply result: %w", err)
	}
	return out.Applied, nil
}
