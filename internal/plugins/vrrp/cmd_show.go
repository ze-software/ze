// Design: docs/architecture/vrrp/vrrp-first-hop-redundancy.md -- show/clear command surface
//
// Three halves make a command work, and all three live in this plugin so the
// removal test holds: the YANG tree (yang/ze-vrrp-cmd.yang) declares the path
// and binds a wire method; the proxies below register those wire methods with
// the daemon and forward to this plugin's process; and the engine answers via
// OnExecuteCommand.
//
// The proxy MUST forward, never re-dispatch: dispatching the same command string
// would route it straight back to this handler and recurse until the stack dies
// (the isis contract, internal/plugins/isis/cmd_show.go:106-116).
package vrrp

import (
	"strings"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/plugins/vrrp/fsm"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	pipeOpLimit      = "limit"
	pipeOpStatistics = "statistics"
	pipeOpStatus     = "status"
	pipeOpSummary    = "summary"

	pipeArgNone = "none"
	pipeArgText = "text"

	shapeTab = "tab"

	// selectorKeyword names the registered limit key for `show vrrp`.
	selectorKeyword = "name"

	fixShowVRRPLimit      = "show vrrp | limit name <interface>"
	fixShowVRRPStatistics = "show vrrp | statistics"
)

type vrrpShowView uint8

const (
	vrrpViewDefault vrrpShowView = iota
	vrrpViewStatistics
	vrrpViewStatus
	vrrpViewSummary
)

type vrrpShowQuery struct {
	ifaceName string
	view      vrrpShowView
}

// errUnknownCommand names a command this plugin does not answer, giving
// actionable pipe guidance for retired subcommand paths.
func errUnknownCommand(cmdName string) error {
	switch cmdName {
	case retiredShowVRRPInterface:
		return opererr.New(
			"vrrp: show vrrp interface is retired",
			"narrow virtual routers by parent interface through the limit pipe operation",
			fixShowVRRPLimit,
		)
	case retiredShowVRRPStatistics:
		return opererr.New(
			"vrrp: show vrrp statistics is retired",
			"view per-virtual-router counters through the statistics pipe operation",
			fixShowVRRPStatistics,
		)
	default:
		var tb textbuf.Buffer
		tb.Str("vrrp: unknown command ").Quoted(cmdName)
		return opererr.New(
			tb.String(),
			"vrrp does not implement that command",
			cmdShowVRRP,
		)
	}
}

// Command paths. These strings are the contract between the YANG `ze:command`
// nodes, the proxy registrations, and the engine's dispatch switch.
const (
	cmdShowVRRP       = "show vrrp"
	cmdClearVRRPStats = "clear vrrp statistics all"

	retiredShowVRRPInterface  = "show vrrp interface"
	retiredShowVRRPStatistics = "show vrrp statistics"
)

// Wire methods, kebab-case per ai/patterns/cli-command.md.
const (
	wireShowVRRP       = "ze-vrrp:show-vrrp"
	wireClearVRRPStats = "ze-vrrp:clear-statistics"
)

func init() {
	pluginserver.RegisterRPCs(
		pluginserver.RPCRegistration{WireMethod: wireShowVRRP, Handler: forwardShowVRRP, PluginCommand: cmdShowVRRP},
		pluginserver.RPCRegistration{WireMethod: wireClearVRRPStats, Handler: forwardNoArgs(cmdClearVRRPStats), PluginCommand: cmdClearVRRPStats},
	)
}

// refuseVRRPExtraArgs rejects stray positional tokens on `show vrrp` with
// actionable pipe guidance for retired subcommand paths.
func refuseVRRPExtraArgs(args []string) *opererr.Error {
	if len(args) > 0 {
		switch strings.ToLower(args[0]) {
		case "interface":
			return opererr.New(
				"show vrrp interface is retired",
				"select virtual routers on one parent interface through | limit name",
				fixShowVRRPLimit,
			)
		case pipeOpStatistics:
			return opererr.New(
				"show vrrp statistics is retired",
				"view per-virtual-router counters through | statistics",
				fixShowVRRPStatistics,
			)
		}
	}
	return opererr.New(
		"unexpected argument on "+cmdShowVRRP,
		"show vrrp takes no positional arguments; narrow or select a view with pipes",
		fixShowVRRPLimit,
	)
}

// forwardShowVRRP proxies `show vrrp` and its declared pipe operations
// (carried automatically by ForwardToPlugin), refusing retired positional tokens.
func forwardShowVRRP(ctx *pluginserver.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	if tokens := validated.Tokens(); len(tokens) > 0 {
		return plugin.OperatorErrorResponse(refuseVRRPExtraArgs(tokens)), nil
	}
	return forward(ctx, cmdShowVRRP, nil)
}

// forwardNoArgs proxies a command that takes no arguments (the nouns are baked
// into the command string by the grammar), rejecting extras rather than
// silently ignoring them.
func forwardNoArgs(pluginCommand string) pluginserver.Handler {
	return func(ctx *pluginserver.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
		if len(validated.Tokens()) > 0 {
			return plugin.OperatorErrorResponse(opererr.New(
				"unexpected argument on "+pluginCommand,
				pluginCommand+" takes no arguments",
				pluginCommand,
			)), nil
		}
		return forward(ctx, pluginCommand, nil)
	}
}

// forward hands the command to this plugin's process.
//
// ForwardToPlugin, never Dispatch: dispatching the same command string would
// route it back to this handler and recurse (the isis contract,
// internal/plugins/isis/cmd_show.go:106-116).
func forward(ctx *pluginserver.CommandContext, cmdName string, args []string) (*plugin.Response, error) {
	d := ctx.Dispatcher()
	if d == nil {
		return plugin.OperatorErrorResponse(opererr.New(
			"vrrp: dispatcher unavailable",
			"command context holds no dispatcher",
			"ze show doctor",
		)), nil
	}
	return d.ForwardToPlugin(ctx, cmdName, args, ctx.PeerSelector())
}

// commandDecls are the commands this plugin answers (SDK Stage 1 and registry.Registration).
func commandDecls() []sdk.CommandDecl {
	return []sdk.CommandDecl{
		{
			Name:      cmdShowVRRP,
			ShortHelp: "Show every virtual router this system runs, with the state of each.",
			Description: "Lists VRRP virtual routers wrapped in an instances array. Narrow by " +
				"parent interface with | limit name <interface>, or view counters, health, or " +
				"compact totals with | statistics, | status, or | summary.",
			Shape: shapeTab,
			Columns: []string{
				"interface", "unit", "group", "vrid", "family", "state",
				"priority", "effective-priority", "virtual-addresses", "device",
				"version", "is-owner", "preempt", "accept-mode",
				"configured-interval-milliseconds", "active-interval-milliseconds", "since",
			},
			AddressFields: []string{"virtual-addresses"},
			Examples: []sdk.CommandExampleDecl{
				{Command: cmdShowVRRP, Summary: "Show all VRRP virtual routers"},
				{Command: cmdShowVRRP + " | limit name eth0", Summary: "Show virtual routers on parent interface eth0"},
				{Command: cmdShowVRRP + " | statistics", Summary: "Show per-virtual-router counters"},
				{Command: cmdShowVRRP + " | status", Summary: "Show VRRP operational health and virtual routers"},
				{Command: cmdShowVRRP + " | summary", Summary: "Show compact VRRP virtual-router totals"},
			},
		},
		{
			Name:      cmdClearVRRPStats,
			ShortHelp: "Set the counters of every virtual router back to zero.",
		},
	}
}

// pipeDecls declares the pipe operations owned by `show vrrp`. Both
// registry.Registration and sdk.Registration share this single declaration.
func pipeDecls() []sdk.PipeDecl {
	return []sdk.PipeDecl{
		{
			Command:     cmdShowVRRP,
			Name:        pipeOpLimit,
			Description: "Select virtual routers hosted on one parent interface",
			Argument:    pipeArgText,
			Keys:        []string{selectorKeyword},
		},
		{
			Command:     cmdShowVRRP,
			Name:        pipeOpStatistics,
			Description: "Show per-virtual-router advertisement and packet-error counters",
			Argument:    pipeArgNone,
		},
		{
			Command:     cmdShowVRRP,
			Name:        pipeOpStatus,
			Description: "Show VRRP operational health and instance counts",
			Argument:    pipeArgNone,
		},
		{
			Command:     cmdShowVRRP,
			Name:        pipeOpSummary,
			Description: "Show compact VRRP virtual-router totals",
			Argument:    pipeArgNone,
		},
	}
}

// handleCommand answers one command from the engine side.
func handleCommand(eng *engine, cmdName string, args []string, pipe []sdk.PipeOperation) (string, any, error) {
	switch cmdName {
	case cmdShowVRRP:
		if len(args) > 0 {
			return rpc.StatusError, nil, refuseVRRPExtraArgs(args)
		}
		query, err := parseVRRPShowPipe(pipe)
		if err != nil {
			return rpc.StatusError, nil, err
		}
		return rpc.StatusDone, buildVRRPShowPayload(eng, query), nil

	case cmdClearVRRPStats:
		cleared := eng.clearStatistics()
		return rpc.StatusDone, map[string]any{"cleared": cleared}, nil

	default:
		return rpc.StatusError, nil, errUnknownCommand(cmdName)
	}
}

func buildVRRPShowPayload(eng *engine, query vrrpShowQuery) map[string]any {
	switch query.view {
	case vrrpViewStatistics:
		stats := eng.statistics()
		if query.ifaceName != "" {
			filtered := make([]statisticsView, 0, len(stats))
			for i := range stats {
				if stats[i].Interface == query.ifaceName {
					filtered = append(filtered, stats[i])
				}
			}
			stats = filtered
		}
		return map[string]any{"statistics": stats}

	case vrrpViewStatus:
		views := selectVRRPViews(eng, query.ifaceName)
		counts := countVRRPViews(views)
		return map[string]any{
			"healthy":         counts.initialize == 0,
			"instances-total": counts.total,
			"master":          counts.master,
			"backup":          counts.backup,
			"initialize":      counts.initialize,
			"ipv4":            counts.ipv4,
			"ipv6":            counts.ipv6,
			"instances":       views,
		}

	case vrrpViewSummary:
		views := selectVRRPViews(eng, query.ifaceName)
		counts := countVRRPViews(views)
		return map[string]any{
			"instances-total": counts.total,
			"master":          counts.master,
			"backup":          counts.backup,
			"initialize":      counts.initialize,
			"ipv4":            counts.ipv4,
			"ipv6":            counts.ipv6,
		}

	case vrrpViewDefault:
		return map[string]any{"instances": selectVRRPViews(eng, query.ifaceName)}

	default:
		panic("BUG: vrrp: unknown show view")
	}
}

func selectVRRPViews(eng *engine, ifaceName string) []instanceView {
	if ifaceName != "" {
		return eng.snapshotsForInterface(ifaceName)
	}
	return eng.snapshots()
}

type vrrpViewCounts struct {
	total      int
	master     int
	backup     int
	initialize int
	ipv4       int
	ipv6       int
}

func countVRRPViews(views []instanceView) vrrpViewCounts {
	counts := vrrpViewCounts{total: len(views)}
	for i := range views {
		switch views[i].State {
		case viewState(fsm.StateMaster):
			counts.master++
		case viewState(fsm.StateBackup):
			counts.backup++
		case viewState(fsm.StateInitialize):
			counts.initialize++
		}
		switch views[i].Family {
		case familyIPv4:
			counts.ipv4++
		case familyIPv6:
			counts.ipv6++
		}
	}
	return counts
}

// parseVRRPShowPipe parses `show vrrp` declared pipe operations (`| limit name`,
// `| statistics`, `| status`, `| summary`), refusing unknown operations, invalid
// limit arguments, repeated limit filters, or conflicting views.
func parseVRRPShowPipe(pipe []sdk.PipeOperation) (vrrpShowQuery, error) {
	var query vrrpShowQuery
	var foundLimit bool
	for _, op := range pipe {
		switch strings.ToLower(op.Name) {
		case pipeOpLimit:
			if len(op.Args) != 2 {
				return vrrpShowQuery{}, opererr.New(
					"show vrrp: limit requires key and value",
					"provide limit name followed by a parent interface name",
					fixShowVRRPLimit,
				)
			}
			if !strings.EqualFold(op.Args[0], selectorKeyword) {
				return vrrpShowQuery{}, opererr.New(
					"show vrrp: unknown limit key "+op.Args[0],
					"valid limit keys for show vrrp: name",
					fixShowVRRPLimit,
				)
			}
			if op.Args[1] == "" {
				return vrrpShowQuery{}, opererr.New(
					"show vrrp: empty limit name value",
					"provide a non-empty parent interface name",
					fixShowVRRPLimit,
				)
			}
			if foundLimit {
				return vrrpShowQuery{}, opererr.New(
					"show vrrp: multiple limit name filters are not supported",
					"show vrrp selects one parent interface at a time",
					fixShowVRRPLimit,
				)
			}
			query.ifaceName = op.Args[1]
			foundLimit = true

		case pipeOpStatistics:
			if query.view != vrrpViewDefault && query.view != vrrpViewStatistics {
				return vrrpShowQuery{}, errConflictingVRRPViews()
			}
			query.view = vrrpViewStatistics

		case pipeOpStatus:
			if query.view != vrrpViewDefault && query.view != vrrpViewStatus {
				return vrrpShowQuery{}, errConflictingVRRPViews()
			}
			query.view = vrrpViewStatus

		case pipeOpSummary:
			if query.view != vrrpViewDefault && query.view != vrrpViewSummary {
				return vrrpShowQuery{}, errConflictingVRRPViews()
			}
			query.view = vrrpViewSummary

		default:
			return vrrpShowQuery{}, opererr.New(
				"show vrrp: unsupported pipe operation "+op.Name,
				"supported show vrrp pipe operations: limit name, statistics, status, summary",
				fixShowVRRPLimit,
			)
		}
	}
	return query, nil
}

func errConflictingVRRPViews() error {
	return opererr.New(
		"show vrrp: conflicting view pipe operations",
		"choose only one of | statistics, | status, or | summary per command",
		fixShowVRRPStatistics,
	)
}
