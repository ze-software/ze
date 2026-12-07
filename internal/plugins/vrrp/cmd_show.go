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
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	pipeOpLimit            = "limit"
	fixShowVRRPInterface   = "show vrrp interface | limit name <interface>"
	errMsgMissingVRRPIface = "vrrp: show vrrp interface requires a parent interface name"
)

// errNoInterfaceSelector is returned when `show vrrp interface` is called
// without `| limit name <interface>`.
var errNoInterfaceSelector = opererr.New(
	errMsgMissingVRRPIface,
	"use show vrrp for every virtual router, or narrow to one parent interface with | limit name",
	fixShowVRRPInterface,
)

// errUnknownCommand names a command this plugin declared but does not answer,
// which can only mean the CommandDecl list and this switch drifted apart.
func errUnknownCommand(cmdName string) error {
	var tb textbuf.Buffer
	tb.Str("vrrp: unknown command ").Quoted(cmdName)
	return opererr.New(
		tb.String(),
		"vrrp does not implement that command",
		cmdShowVRRP,
	)
}

// Command paths. These strings are the contract between the YANG `ze:command`
// nodes, the proxy registrations, and the engine's dispatch switch.
const (
	cmdShowVRRP           = "show vrrp"
	cmdShowVRRPInterface  = "show vrrp interface"
	cmdShowVRRPStatistics = "show vrrp statistics"
	cmdClearVRRPStats     = "clear vrrp statistics all"
)

// Wire methods, kebab-case per ai/patterns/cli-command.md.
const (
	wireShowVRRP           = "ze-vrrp:show-vrrp"
	wireShowVRRPInterface  = "ze-vrrp:show-interface"
	wireShowVRRPStatistics = "ze-vrrp:show-statistics"
	wireClearVRRPStats     = "ze-vrrp:clear-statistics"
)

func init() {
	command.RegisterPipeFilters([]string{cmdShowVRRPInterface}, command.PipeFilter{
		Name:        pipeOpLimit,
		Description: "Select one parent interface by name",
		Argument:    command.ArgText,
		Keys:        []string{selectorKeyword},
	})

	pluginserver.RegisterRPCs(
		pluginserver.RPCRegistration{WireMethod: wireShowVRRP, Handler: forwardNoArgs(cmdShowVRRP), PluginCommand: cmdShowVRRP},
		pluginserver.RPCRegistration{WireMethod: wireShowVRRPInterface, Handler: forwardShowInterface, PluginCommand: cmdShowVRRPInterface},
		pluginserver.RPCRegistration{WireMethod: wireShowVRRPStatistics, Handler: forwardNoArgs(cmdShowVRRPStatistics), PluginCommand: cmdShowVRRPStatistics},
		pluginserver.RPCRegistration{WireMethod: wireClearVRRPStats, Handler: forwardNoArgs(cmdClearVRRPStats), PluginCommand: cmdClearVRRPStats},
	)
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

// forwardShowInterface proxies `show vrrp interface` and its `| limit name`
// pipe operation (carried automatically by ForwardToPlugin from
// ctx.PipeOperations()), refusing retired positional tokens.
func forwardShowInterface(ctx *pluginserver.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	if len(validated.Tokens()) > 0 {
		return plugin.OperatorErrorResponse(opererr.New(
			"show vrrp interface: unexpected positional argument",
			"select the parent interface through the limit pipe operation",
			fixShowVRRPInterface,
		)), nil
	}
	return forward(ctx, cmdShowVRRPInterface, nil)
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

// commandDecls are the commands this plugin answers (SDK Stage 1).
func commandDecls() []sdk.CommandDecl {
	return []sdk.CommandDecl{
		{
			Name:      cmdShowVRRP,
			ShortHelp: "Show every virtual router this system runs, with the state of each.",
		},
		{
			Name:      cmdShowVRRPInterface,
			ShortHelp: "Show the virtual routers of one parent interface, narrowed by | limit name <interface>.",
		},
		{
			Name:      cmdShowVRRPStatistics,
			ShortHelp: "Show the advertisement and packet-error counters of each virtual router.",
		},
		{
			Name:      cmdClearVRRPStats,
			ShortHelp: "Set the counters of every virtual router back to zero.",
		},
	}
}

// handleCommand answers one command from the engine side.
func handleCommand(eng *engine, cmdName string, args []string, pipe []sdk.PipeOperation) (string, any, error) {
	switch cmdName {
	case cmdShowVRRP:
		return rpc.StatusDone, map[string]any{"vrrp": eng.snapshots()}, nil

	case cmdShowVRRPInterface:
		if len(args) > 0 {
			return rpc.StatusError, nil, opererr.New(
				"show vrrp interface: unexpected positional argument",
				"select the parent interface through the limit pipe operation",
				fixShowVRRPInterface,
			)
		}
		name, err := limitInterfaceName(pipe)
		if err != nil {
			return rpc.StatusError, nil, err
		}
		if name == "" {
			return rpc.StatusError, nil, errNoInterfaceSelector
		}
		return rpc.StatusDone, map[string]any{"vrrp": eng.snapshotsForInterface(name)}, nil

	case cmdShowVRRPStatistics:
		return rpc.StatusDone, map[string]any{"vrrp-statistics": eng.statistics()}, nil

	case cmdClearVRRPStats:
		cleared := eng.clearStatistics()
		return rpc.StatusDone, map[string]any{"cleared": cleared}, nil

	default:
		return rpc.StatusError, nil, errUnknownCommand(cmdName)
	}
}

// limitInterfaceName extracts the single `| limit name <interface>` value from
// pipe, refusing unsupported operations, unknown keys, empty values, or
// repeated limit filters. Returns ("", nil) when no limit pipe was supplied.
func limitInterfaceName(pipe []sdk.PipeOperation) (string, error) {
	var wanted string
	var found bool
	for _, op := range pipe {
		if !strings.EqualFold(op.Name, pipeOpLimit) {
			return "", opererr.New(
				"show vrrp interface: unsupported pipe operation "+op.Name,
				"only limit name is supported on show vrrp interface",
				fixShowVRRPInterface,
			)
		}
		if len(op.Args) != 2 {
			return "", opererr.New(
				"show vrrp interface: limit requires key and value",
				"provide limit name followed by a parent interface name",
				fixShowVRRPInterface,
			)
		}
		if !strings.EqualFold(op.Args[0], selectorKeyword) {
			return "", opererr.New(
				"show vrrp interface: unknown limit key "+op.Args[0],
				"valid limit keys for show vrrp interface: name",
				fixShowVRRPInterface,
			)
		}
		if op.Args[1] == "" {
			return "", opererr.New(
				"show vrrp interface: empty limit name value",
				"provide a non-empty parent interface name",
				fixShowVRRPInterface,
			)
		}
		if found {
			return "", opererr.New(
				"show vrrp interface: multiple limit name filters are not supported",
				"show vrrp interface selects one parent interface at a time",
				fixShowVRRPInterface,
			)
		}
		wanted = op.Args[1]
		found = true
	}
	return wanted, nil
}

// selectorKeyword names the registered limit key for `show vrrp interface`.
const selectorKeyword = "name"
