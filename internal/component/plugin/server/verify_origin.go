// Design: docs/architecture/config/transaction-protocol.md -- verify origin context plumbing
// Related: reload_tx.go -- reads verify origin from context and attaches it to TxCoordinator
// Related: verify_only.go -- reads verify origin from context for verify-only transactions

package server

import (
	"context"

	"github.com/ze-software/ze/pkg/plugin/rpc"
)

type verifyOriginKey struct{}

// WithVerifyOrigin attaches a trusted VerifyOrigin (including any hub-resolved
// SessionRoute) to ctx for delivery during config verification.
func WithVerifyOrigin(ctx context.Context, origin *rpc.VerifyOrigin) context.Context {
	if origin == nil {
		return ctx
	}
	copied := *origin
	if origin.SessionRoute != nil {
		route := *origin.SessionRoute
		copied.SessionRoute = &route
	}
	return context.WithValue(ctx, verifyOriginKey{}, &copied)
}

func verifyOriginFrom(ctx context.Context) *rpc.VerifyOrigin {
	if ctx == nil {
		return nil
	}
	origin, _ := ctx.Value(verifyOriginKey{}).(*rpc.VerifyOrigin)
	return origin
}
