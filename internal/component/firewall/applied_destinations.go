// Design: docs/architecture/firewall/README.md -- Internal firewall commands for sourced address-group coordination
// Related: sourced_reader.go -- runtime sourced-group reader and clear-barrier reconcile
// Related: yang/ze-firewall-cmd.yang -- YANG declarations for hidden firewall commands

package firewall

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	cmdAppliedDestinations = "show firewall applied-destinations"
	cmdClearBarrier        = "request firewall address-group clear-barrier"

	wireMethodAppliedDestinations = "ze-firewall:applied-destinations"
	wireMethodClearBarrier        = "ze-firewall:address-group-clear-barrier"

	leafClearBarrierGroup      = "group"
	leafClearBarrierGeneration = "generation"

	pluginCmdStatusDone  = "done"
	pluginCmdStatusError = "error"
)

type clearBarrierResult struct {
	Group           string   `json:"group"`
	Generation      uint32   `json:"generation"`
	WithdrawnTables []string `json:"withdrawn-tables,omitempty"`
}

func firewallCommandDecls() []rpc.CommandDecl {
	return []rpc.CommandDecl{
		{
			Name:  cmdAppliedDestinations,
			Shape: "doc",
		},
		{
			Name:  cmdClearBarrier,
			Shape: "doc",
		},
	}
}

// appliedDestinations returns a read-only snapshot of every configured
// sourced firewall table and the concrete destination intervals currently
// applied to the kernel ruleset. Consumers such as container/network query
// this view instead of duplicating firewall lowering.
func (r *sourcedReader) appliedDestinations() AppliedDestinationsView {
	r.stateMu.RLock()
	defer r.stateMu.RUnlock()

	view := AppliedDestinationsView{
		Generation: r.appliedGen,
	}
	if r.cfg == nil {
		return view
	}
	if len(r.cfg.SourcedTables) == 0 {
		return view
	}

	tables := make([]AppliedDestTable, 0, len(r.cfg.SourcedTables))
	for _, meta := range r.cfg.SourcedTables {
		entry := AppliedDestTable{
			Table:  meta.BareName,
			Family: meta.Family.String(),
		}
		if held, isHeld := r.heldTables[meta.BareName]; isHeld {
			entry.HeldBack = true
			entry.HeldGroups = slices.Clone(held)
		} else if _, enforced := r.enforcedSourcedTables[meta.BareName]; enforced {
			entry.Terms = cloneAppliedDestTerms(r.destTermsByTable[meta.BareName])
		} else {
			entry.HeldBack = true
			entry.HeldGroups = slices.Clone(meta.SourcedGroups)
		}
		tables = append(tables, entry)
	}
	slices.SortFunc(tables, func(a, b AppliedDestTable) int {
		return strings.Compare(a.Table, b.Table)
	})
	view.Tables = tables
	return view
}

func cloneAppliedDestTerms(src []AppliedDestTerm) []AppliedDestTerm {
	if len(src) == 0 {
		return nil
	}
	out := make([]AppliedDestTerm, len(src))
	for i, t := range src {
		out[i] = AppliedDestTerm{
			Chain:         t.Chain,
			Term:          t.Term,
			SourcedGroups: slices.Clone(t.SourcedGroups),
			DynamicGroups: slices.Clone(t.DynamicGroups),
			Indeterminate: t.Indeterminate,
			IntervalsV4:   slices.Clone(t.IntervalsV4),
			IntervalsV6:   slices.Clone(t.IntervalsV6),
		}
	}
	return out
}

func handleFirewallPluginCommand(ctx context.Context, reader *sourcedReader, cmd string, args []string) (string, any, error) {
	switch cmd {
	case cmdAppliedDestinations:
		return pluginCmdStatusDone, reader.appliedDestinations(), nil
	case cmdClearBarrier:
		group, gen, err := parseClearBarrierArgs(args)
		if err != nil {
			return pluginCmdStatusError, nil, err
		}
		withdrawn, observedGen, err := reader.reconcileClearBarrier(ctx, group, gen)
		if err != nil {
			return pluginCmdStatusError, nil, err
		}
		return pluginCmdStatusDone, clearBarrierResult{
			Group:           group,
			Generation:      observedGen,
			WithdrawnTables: withdrawn,
		}, nil
	default:
		return pluginCmdStatusError, nil, errors.New("unknown firewall plugin command")
	}
}

func parseClearBarrierArgs(args []string) (string, uint32, error) {
	var group string
	var genStr string

	// Accept keyed form: ["group", <g>, "generation", <n>]
	for i := 0; i < len(args); i++ {
		if args[i] == leafClearBarrierGroup && i+1 < len(args) {
			group = args[i+1]
			i++
			continue
		}
		if args[i] == leafClearBarrierGeneration && i+1 < len(args) {
			genStr = args[i+1]
			i++
		}
	}
	// Accept positional form: [<g>, <n>]
	if group == "" && genStr == "" && len(args) == 2 {
		group = args[0]
		genStr = args[1]
	}

	if group == "" {
		return "", 0, opererr.New(
			"clear-barrier: missing required group argument",
			"A clear barrier requires the name of the cleared policy address-group.",
			"clear policy address-group <name>",
		)
	}
	if genStr == "" {
		return "", 0, opererr.New(
			"clear-barrier: missing required generation argument",
			"A clear barrier requires the generation number recorded when the group was cleared.",
			"clear policy address-group "+group,
		)
	}
	parsed, err := strconv.ParseUint(genStr, 10, 32)
	if err != nil {
		var tb textbuf.Buffer
		return "", 0, opererr.New(
			tb.Str("clear-barrier: invalid generation ").Quoted(genStr).String(),
			"A clear barrier generation must be a positive 32-bit integer.",
			"clear policy address-group "+group,
		)
	}
	if parsed == 0 {
		return "", 0, opererr.New(
			"clear-barrier: generation must be greater than zero",
			"A clear barrier generation must be a positive 32-bit integer.",
			"clear policy address-group "+group,
		)
	}
	return group, uint32(parsed), nil
}

func forwardAppliedDestinations(ctx *plugindispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
	return ctx.Dispatcher().ForwardToPlugin(ctx, cmdAppliedDestinations, nil, ctx.PeerSelector())
}

func forwardClearBarrier(ctx *plugindispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	var args []string
	if group, ok := traceArg(validated, leafClearBarrierGroup); ok {
		args = append(args, leafClearBarrierGroup, group)
	} else if sel := ctx.ArgsOrSelector(nil, leafClearBarrierGroup); len(sel) > 0 {
		args = append(args, leafClearBarrierGroup, sel[0])
	}
	if gen, ok := traceArg(validated, leafClearBarrierGeneration); ok {
		args = append(args, leafClearBarrierGeneration, gen)
	} else if sel := ctx.ArgsOrSelector(nil, leafClearBarrierGeneration); len(sel) > 0 {
		args = append(args, leafClearBarrierGeneration, sel[0])
	}
	if len(args) == 0 {
		args = validated.Tokens()
	}
	return ctx.Dispatcher().ForwardToPlugin(ctx, cmdClearBarrier, args, ctx.PeerSelector())
}
