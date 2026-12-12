// Design: docs/architecture/api/commands.md -- show sysctl and set sysctl dispatched through their YANG tree
// Related: yang/ze-sysctl-cmd.yang -- the command nodes these handlers serve
// Related: register.go -- commandDecls still names the commands, so the engine knows which process answers them
//
// The YANG node states the grammar of `set sysctl <key> <value>`, so the
// dispatcher judges both words and refuses a word typed after them, the
// catalog, help and completion derive the arguments from it, and the handler
// below hands the plugin's process the two values the dispatcher bound. The
// show nodes declare no leaf, so the dispatcher judges every word typed after
// them against each command's default selector and retired spellings.

package sysctl

import (
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/opererr"
)

// The command, the wire method its YANG node binds, and its two leaves
// (yang/ze-sysctl-cmd.yang). The strings are the contract between the schema,
// the proxy registration and the plugin's command handler (runSysctlPlugin).
const (
	cmdSetSysctl    = "set sysctl"
	wireSetSysctl   = "ze-sysctl:set-sysctl"
	leafSysctlKey   = "key"
	leafSysctlValue = "value"
	fixSetSysctl    = "set sysctl <key> <value>"
	whySetUnbound   = "the dispatcher binds the key and the value before this handler runs, so a line that reaches it without both is a Ze defect"
	whyNoForwarder  = "the command is answered by the sysctl plugin's process, and nothing can forward it there while the daemon starts or stops"
)

// The wire methods of the three show nodes (yang/ze-sysctl-cmd.yang), none of
// which declares a leaf.
const (
	wireShowSysctl         = "ze-sysctl:show-sysctl"
	wireShowSysctlKeys     = "ze-sysctl:show-sysctl-keys"
	wireShowSysctlProfiles = "ze-sysctl:show-sysctl-profiles"
)

func init() {
	pluginserver.RegisterRPCs(
		showSysctlRPC(wireShowSysctl, cmdShowSysctl),
		showSysctlRPC(wireShowSysctlKeys, cmdShowSysctlKeys),
		showSysctlRPC(wireShowSysctlProfiles, cmdShowSysctlProfiles),
		pluginserver.RPCRegistration{
			WireMethod:    wireSetSysctl,
			Handler:       forwardSetSysctl,
			PluginCommand: cmdSetSysctl,
		},
	)
}

// showSysctlRPC is the proxy the show node at path binds, under the node's
// wire method. It reads no word typed after the command: the node declares no
// leaf, so the dispatcher rewrites a lone key or profile into its `| limit`,
// answers a retired spelling with its pipe form, and refuses every other word
// before the handler runs. The declared operations travel with the context
// (CommandContext.PipeOperations). It MUST forward, never dispatch:
// dispatching the same command string would route it straight back here.
func showSysctlRPC(wireMethod, path string) pluginserver.RPCRegistration {
	return pluginserver.RPCRegistration{
		WireMethod: wireMethod,
		Handler: func(ctx *pluginserver.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
			dispatcher := ctx.Dispatcher()
			if dispatcher == nil {
				return plugin.OperatorErrorResponse(opererr.New(
					path+" was not run: the daemon's command dispatcher is not available", whyNoForwarder, "ze show doctor")), nil
			}
			return dispatcher.ForwardToPlugin(ctx, path, nil, ctx.PeerSelector())
		},
		PluginCommand: path,
	}
}

// forwardSetSysctl forwards `set sysctl <key> <value>` to the sysctl plugin's
// process, internal or forked. It hands over the values the dispatcher bound
// to the key and value leaves, in the order answerSetSysctl reads them, never
// the words as typed. It MUST forward, never dispatch: dispatching the same
// command string would route it straight back here.
func forwardSetSysctl(ctx *pluginserver.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	key, found := validated.Value(leafSysctlKey)
	if !found {
		return plugin.OperatorErrorResponse(opererr.New(cmdSetSysctl+" was not run: no key was bound", whySetUnbound, fixSetSysctl)), nil
	}
	value, found := validated.Value(leafSysctlValue)
	if !found {
		return plugin.OperatorErrorResponse(opererr.New(cmdSetSysctl+" was not run: no value was bound", whySetUnbound, fixSetSysctl)), nil
	}
	dispatcher := ctx.Dispatcher()
	if dispatcher == nil {
		return plugin.OperatorErrorResponse(opererr.New(
			cmdSetSysctl+" was not run: the daemon's command dispatcher is not available", whyNoForwarder, "ze show doctor")), nil
	}
	return dispatcher.ForwardToPlugin(ctx, cmdSetSysctl, []string{key, value}, ctx.PeerSelector())
}
