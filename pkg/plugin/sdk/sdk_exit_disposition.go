// Design: docs/architecture/api/process-protocol.md -- runtime exit disposition RPC
// Related: ../rpc/exit_disposition.go -- MethodSetExitDisposition wire contract

package sdk

import (
	"context"

	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// SetExitDisposition states what happens to routes originated by this process
// incarnation when it exits ("keep" or "withdraw"). It is sent after Stage 5
// ready, works over both DirectBridge and framed MuxConn transports, and is
// overridden whenever the operator explicitly wrote on-exit on the endpoint.
func (p *Plugin) SetExitDisposition(ctx context.Context, disposition string) error {
	input := rpc.SetExitDispositionInput{Disposition: disposition}
	if err := input.Validate(); err != nil {
		return err
	}
	return p.callEngine(ctx, rpc.MethodSetExitDisposition, input)
}
