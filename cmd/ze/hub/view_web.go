//go:build ze_web

// Design: docs/architecture/web-interface.md -- admitted caller-bound browser views.
// Related: view_factory.go -- same factory composition used by SSH.

package hub

import (
	"context"

	"github.com/ze-software/ze/internal/component/cli"
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	zeweb "github.com/ze-software/ze/internal/component/web"
	"github.com/ze-software/ze/internal/core/opererr"
)

func webViewBinding(dispatch plugin.CommandDispatcher, resolve command.CommandResolver) zeweb.CLIViewBinding {
	return func(ctx context.Context, caller plugin.CallerIdentity, model *cli.Model) error {
		if dispatch == nil {
			return opererr.New("The daemon cannot answer live monitor requests.", "No command dispatcher is available for this web server.", "Start the daemon and open /cli again")
		}
		// The model renders the residual chain of every line it sends
		// (cli.CommandExecutor); the dashboard's own lines carry no chain.
		renderer := caller
		renderer.RendersResidualChain = true
		execute := func(input string) (*plugin.RenderedResponse, error) {
			return dispatch.JSON(ctx, renderer, input)
		}
		model.SetCommandExecutor(cliExecutor(execute))
		// The model reads a line with the resolver of the dispatcher it sends
		// the line to, as the SSH session models do.
		model.SetLineResolver(resolve)
		injectViewFactories(model, execute, nil)
		return nil
	}
}
