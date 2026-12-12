//go:build ze_web

// Design: docs/architecture/cli/command-completion.md -- request-bound browser hints.

package hub

import (
	"context"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	zeweb "github.com/ze-software/ze/internal/component/web"
)

// webCompletionSource shares immutable metadata, binding I/O only to the caller
// authenticated for this request. Web-only mode has no runtime producer: a nil
// arguments hangs no argument hint, and the tree still answers every command
// and its help.
func webCompletionSource(tree *command.Node, arguments func(*command.Node, command.ArgumentQuery) *command.Node, dispatch plugin.CommandDispatcher) zeweb.CommandCompleterFactory {
	return func(ctx context.Context, caller plugin.CallerIdentity) zeweb.CommandCompleter {
		var hints func(*command.Node) *command.Node
		if arguments != nil {
			query := func(line string) (string, error) {
				answer, err := dispatch.JSON(ctx, caller, line)
				defer answer.TransportComplete()
				return answer.Output, err
			}
			hints = func(base *command.Node) *command.Node { return arguments(base, query) }
		}
		return newPluginAwareCommandCompleter(tree, hints, command.SurfaceWebCompletion)
	}
}
