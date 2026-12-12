// Design: docs/architecture/api/commands.md — show bmp proxy handler.
// Related: cmd_show_view.go — the plugin-side tree and its pipe views
//
// Owned by the bgp-bmp plugin so that removing the BMP surface removes the
// `show bmp` command, its schema, and this handler together. See
// ai/rules/plugins.md.

package bmp

import (
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/opererr"
)

// wireShowBMP is the wire method the `show bmp` YANG node binds.
const wireShowBMP = "ze-bgp:show-bmp"

func init() {
	pluginserver.RegisterRPCs(
		pluginserver.RPCRegistration{
			WireMethod:    wireShowBMP,
			Handler:       forwardShowBMP,
			PluginCommand: cmdShowBMP,
		},
	)
}

// forwardShowBMP proxies `show bmp` and its declared pipe operations (carried
// by ForwardToPlugin) to the plugin. It forwards no argument: the model
// declares no leaf for `show bmp`, so the dispatcher judges every word typed
// after it before this handler runs, a view word becoming its pipe (`show bmp
// peers` runs as `show bmp | peers`) and any other word refused.
//
// ForwardToPlugin, never Dispatch: dispatching the same command string would
// route it back to this handler and recurse.
func forwardShowBMP(ctx *pluginserver.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
	d := ctx.Dispatcher()
	if d == nil {
		return plugin.OperatorErrorResponse(opererr.New(
			"bmp: dispatcher unavailable",
			"the command context holds no dispatcher to reach the bgp-bmp plugin",
			"ze show doctor",
		)), nil
	}
	return d.ForwardToPlugin(ctx, cmdShowBMP, nil, ctx.PeerSelector())
}
