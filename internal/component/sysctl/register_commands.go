// Design: docs/architecture/api/commands.md -- set sysctl dispatched through its YANG tree
// Related: yang/ze-sysctl-cmd.yang -- the command node this handler serves
// Related: register.go -- commandDecls still names the command, so the engine knows which process answers it
//
// The YANG node states the grammar of `set sysctl <key> <value>`, so the
// dispatcher judges both words and refuses a word typed after them, the
// catalog, help and completion derive the arguments from it, and the handler
// below hands the plugin's process the two values the dispatcher bound.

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

func init() {
	pluginserver.RegisterRPCs(pluginserver.RPCRegistration{
		WireMethod:    wireSetSysctl,
		Handler:       forwardSetSysctl,
		PluginCommand: cmdSetSysctl,
	})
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
