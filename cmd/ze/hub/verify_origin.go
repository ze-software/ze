// Design: docs/architecture/config/transaction-protocol.md -- hub SessionRoute resolution and verify-only hook
// Related: main_reload.go -- attaches verify origin before plugin reload transactions

package hub

import (
	"context"
	"net/netip"

	"github.com/ze-software/ze/internal/component/iface"
	zePlugin "github.com/ze-software/ze/internal/component/plugin"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/sourceaccess"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

type sessionRouteResolverFunc func(netip.Addr) rpc.SessionRoute

var defaultSessionRouteResolver sessionRouteResolverFunc = iface.ResolveSessionRoute

func hasSessionRouteFields(route rpc.SessionRoute) bool {
	return route.EgressInterface != "" ||
		route.VRF != "" ||
		route.RoutePrefix != "" ||
		route.RouteProtocol != "" ||
		route.NextHop != ""
}

// resolveVerifyOrigin converts origin into a VerifyOrigin and resolves its
// SessionRoute once when the commit is remote and no SessionRoute is attached yet.
func resolveVerifyOrigin(origin sourceaccess.CommitOrigin) *rpc.VerifyOrigin {
	return resolveVerifyOriginWith(origin, defaultSessionRouteResolver)
}

func resolveVerifyOriginWith(origin sourceaccess.CommitOrigin, resolver sessionRouteResolverFunc) *rpc.VerifyOrigin {
	if !origin.LocalVerified && origin.RemoteAddr.IsValid() && origin.SessionRoute == nil && resolver != nil {
		route := resolver(origin.RemoteAddr)
		if hasSessionRouteFields(route) {
			origin = origin.WithSessionRoute(&route)
		}
	}
	return origin.ToVerifyOrigin()
}

// attachVerifyOrigin reads sourceaccess.CommitOrigin from ctx, resolves its
// SessionRoute once for remote commits, and stores the resulting VerifyOrigin
// via pluginserver.WithVerifyOrigin. When ctx carries no CommitOrigin it leaves
// ctx unchanged so TxCoordinator fails closed on risk warnings.
func attachVerifyOrigin(ctx context.Context) context.Context {
	if ctx == nil {
		return nil
	}
	origin, ok := sourceaccess.CommitOriginFromContext(ctx)
	if !ok {
		return ctx
	}
	return pluginserver.WithVerifyOrigin(ctx, resolveVerifyOrigin(origin))
}

// VerifyCandidateConfig executes the daemon's live verify-only pipeline against
// candidate without mutating running state or installing staged capabilities.
// It resolves SessionRoute once from ctx's CommitOrigin before dispatching.
func VerifyCandidateConfig(
	ctx context.Context,
	s *pluginserver.Server,
	candidate map[string]any,
	selection []zePlugin.PluginConfig,
) ([]rpc.VerifyWarning, error) {
	if s == nil {
		return nil, nil
	}
	verifyCtx := attachVerifyOrigin(ctx)
	return s.VerifyConfigWithSelection(verifyCtx, candidate, selection)
}
