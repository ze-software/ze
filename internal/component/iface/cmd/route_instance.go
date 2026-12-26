// Design: docs/architecture/cli/command-namespacing.md -- the route commands in a network instance
// Related: show_route.go -- show route
// Related: show_route_lookup.go -- show route lookup

package cmd

import (
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/networkinstance"
)

// routeInstance answers the network instance a route command was typed for, and
// the default one for the bare command. The dispatcher has refused an unknown name
// already. It is refused here again, because a commit can remove an instance
// between the two.
func routeInstance(ctx *plugindispatch.CommandContext) (networkinstance.Ref, error) {
	if ctx == nil {
		return networkinstance.Ref{}, nil
	}
	return networkinstance.GetRegistry().Ref(ctx.Instance)
}
