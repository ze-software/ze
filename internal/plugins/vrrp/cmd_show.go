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
	"slices"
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

	// The column* constants name the `show vrrp` columns, each the JSON name
	// of the instanceView field it reads, and every column has one. The same
	// words recur in the package as log keys, config keys and Prometheus
	// labels; those keep their own literals because they name something else.
	// columnInterface is the column, never the `interface` config section this
	// plugin consumes (configRoot).
	columnInterface            = "interface"
	columnUnit                 = "unit"
	columnGroup                = "group"
	columnVRID                 = "vrid"
	columnFamily               = "family"
	columnState                = "state"
	columnPriority             = "priority"
	columnEffectivePriority    = "effective-priority"
	columnVirtualAddresses     = "virtual-addresses"
	columnDevice               = "device"
	columnVersion              = "version"
	columnIsOwner              = "is-owner"
	columnPreempt              = "preempt"
	columnAcceptMode           = "accept-mode"
	columnConfiguredIntervalMs = "configured-interval-milliseconds"
	columnActiveIntervalMs     = "active-interval-milliseconds"
	columnSince                = "since"

	// selectorKeyword names the registered limit key for `show vrrp`.
	selectorKeyword = "name"

	fixShowVRRPLimit      = "show vrrp | limit name <interface>"
	fixShowVRRPStatistics = "show vrrp | statistics"

	whyRetiredShowVRRPInterface = "show vrrp interface is retired: virtual routers on one parent interface are selected through | limit name"

	// heldParentsListed bounds the parent interfaces a refusal lists.
	heldParentsListed = 16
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

// forwardShowVRRP proxies `show vrrp` and its declared pipe operations
// (carried automatically by ForwardToPlugin). It reads no positional word: the
// dispatcher judges every word typed after `show vrrp` from the declarations
// below (a view word runs its view, one word is the parent interface of the
// default `| limit name`, `interface` is a retired spelling) before this
// handler runs.
func forwardShowVRRP(ctx *pluginserver.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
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
				columnInterface, columnUnit, columnGroup, columnVRID, columnFamily, columnState,
				columnPriority, columnEffectivePriority, columnVirtualAddresses, columnDevice,
				columnVersion, columnIsOwner, columnPreempt, columnAcceptMode,
				columnConfiguredIntervalMs, columnActiveIntervalMs, columnSince,
			},
			AddressFields: []string{columnVirtualAddresses},
			// One word after `show vrrp` is the parent interface:
			// `show vrrp eth0` runs as `show vrrp | limit name eth0`.
			DefaultSelector: selectorKeyword,
			// The retired `show vrrp interface` subcommand, refused by the
			// dispatcher with the pipe form that replaced it. `statistics` is
			// a view word of `show vrrp` and runs as `| statistics`.
			RetiredSpellings: []rpc.RetiredSpellingDecl{
				{Pattern: "interface", Why: whyRetiredShowVRRPInterface, Replacement: fixShowVRRPLimit},
				{Pattern: "interface <" + selectorKeyword + ">", Why: whyRetiredShowVRRPInterface, Replacement: cmdShowVRRP + " | limit name <" + selectorKeyword + ">"},
			},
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
			// The parent interface is a name; this plugin refuses one that
			// hosts no virtual router (refuseUnhostedParent).
			KeyValues: []rpc.KeyValueDecl{{Key: selectorKeyword, Kind: command.ValueKindName}},
		},
		{
			Command:     cmdShowVRRP,
			Name:        pipeOpStatistics,
			Description: "Show per-virtual-router advertisement and packet-error counters",
			Argument:    pipeArgNone,
			// The counters replace the virtual-router rows: a view, so the
			// partition refuses `| status | statistics` with the later view
			// and hands this plugin one view per line.
			ReplacesAnswer: true,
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
// It takes no positional word: the dispatcher judged every word typed after
// the command against the declarations above, and the proxies forward none.
func handleCommand(eng *engine, cmdName string, pipe []sdk.PipeOperation) (string, any, error) {
	switch cmdName {
	case cmdShowVRRP:
		query, err := parseVRRPShowPipe(pipe)
		if err != nil {
			return rpc.StatusError, nil, err
		}
		if query.ifaceName != "" {
			if refusal := refuseUnhostedParent(eng, query.ifaceName); refusal != nil {
				return rpc.StatusError, nil, refusal
			}
		}
		return rpc.StatusDone, buildVRRPShowPayload(eng, query), nil

	case cmdClearVRRPStats:
		cleared := eng.clearStatistics()
		return rpc.StatusDone, map[string]any{"cleared": cleared}, nil

	default:
		return rpc.StatusError, nil, errUnknownCommand(cmdName)
	}
}

// refuseUnhostedParent refuses `| limit name <interface>` naming a parent
// interface that hosts no virtual router, listing the parents that do (at
// most heldParentsListed), so a mistyped or unconfigured parent is never
// answered with an empty list. It answers nil when the parent hosts one.
func refuseUnhostedParent(eng *engine, ifaceName string) error {
	views := eng.snapshots()
	parents := make([]string, 0, len(views))
	for i := range views {
		if views[i].Interface == ifaceName {
			return nil
		}
		if !slices.Contains(parents, views[i].Interface) {
			parents = append(parents, views[i].Interface)
		}
	}
	var problem textbuf.Buffer
	problem.Str("show vrrp: no virtual router runs on parent interface ").Quoted(ifaceName)
	var why textbuf.Buffer
	if len(parents) == 0 {
		why.Str("this system runs no virtual router")
	} else {
		slices.Sort(parents)
		why.Str("the parent interfaces hosting virtual routers are ")
		for i, parent := range parents[:min(len(parents), heldParentsListed)] {
			if i > 0 {
				why.Str(", ")
			}
			why.Str(parent)
		}
		if len(parents) > heldParentsListed {
			why.Str(" and ").Int(int64(len(parents) - heldParentsListed)).Str(" more")
		}
	}
	return opererr.New(problem.String(), why.String(), cmdShowVRRP)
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
		payload := counts.payload()
		payload["healthy"] = counts.initialize == 0
		payload["instances"] = views
		return payload

	case vrrpViewSummary:
		return countVRRPViews(selectVRRPViews(eng, query.ifaceName)).payload()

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

// payload renders the totals `| status` and `| summary` share. Each per-state
// key is the state value viewState renders, so a key and the state it counts
// are spelled once.
func (c vrrpViewCounts) payload() map[string]any {
	return map[string]any{
		"instances-total":              c.total,
		viewState(fsm.StateMaster):     c.master,
		viewState(fsm.StateBackup):     c.backup,
		viewState(fsm.StateInitialize): c.initialize,
		"ipv4":                         c.ipv4,
		"ipv6":                         c.ipv6,
	}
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
// limit arguments or repeated limit filters. It is handed one view at most:
// each of the three replaces the answer, so the dispatcher's partition hands
// the command no operation typed after the first view and refuses a line
// typing `| statistics` after another view (pipeDecls, ReplacesAnswer). Two
// different views handed anyway are refused as an internal fault (setView).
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
			// The dispatcher judged the value with the `name` kind the key
			// declares, which refuses an empty word, so an empty value here
			// is a fault between the two, never the operator's typing.
			if op.Args[1] == "" {
				return vrrpShowQuery{}, opererr.New(
					"show vrrp: the dispatcher passed an empty | limit name value",
					"the name kind the key declares refuses an empty word, so the dispatcher and this plugin disagree",
					"ze show doctor",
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
			if fault := query.setView(vrrpViewStatistics); fault != nil {
				return vrrpShowQuery{}, fault
			}

		case pipeOpStatus:
			if fault := query.setView(vrrpViewStatus); fault != nil {
				return vrrpShowQuery{}, fault
			}

		case pipeOpSummary:
			if fault := query.setView(vrrpViewSummary); fault != nil {
				return vrrpShowQuery{}, fault
			}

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

// setView records view, the view one operation selects. The same view typed
// twice is one view. A second, different view is a fault between the
// dispatcher and this plugin, answered as one (command.TwoViewsFault) rather
// than answering the later view and dropping the first.
func (q *vrrpShowQuery) setView(view vrrpShowView) error {
	if q.view != vrrpViewDefault && q.view != view {
		return command.TwoViewsFault(cmdShowVRRP, q.view.operation(), view.operation())
	}
	q.view = view
	return nil
}

// operation answers the pipe operation that selects view. The default view
// has none: no operation selects it (setView).
func (v vrrpShowView) operation() string {
	switch v {
	case vrrpViewStatistics:
		return pipeOpStatistics
	case vrrpViewStatus:
		return pipeOpStatus
	case vrrpViewSummary:
		return pipeOpSummary
	case vrrpViewDefault:
		panic("BUG: vrrp: the default show vrrp view has no operation")
	default:
		panic("BUG: vrrp: unknown show vrrp view")
	}
}
