// Design: docs/architecture/api/process-protocol.md -- current export-offer callback.
// Related: rpc.go -- PluginConn owns the exact authenticated exporting connection.
package ipc

import (
	"context"

	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// SendCurrentExportOffer invokes ze-plugin-callback:current-export-offer on
// this exact connection, separate from ordinary callbacks and CurrentSelection.
// A published bridge commits cutover: an unready or missing bridge handler
// fails closed without falling back to the socket.
func (pc *PluginConn) SendCurrentExportOffer(ctx context.Context, input rpc.CurrentExportOfferInput) (*rpc.CurrentExportOfferOutput, error) {
	if bridge := pc.bridge.Load(); bridge != nil {
		return bridge.CurrentExportOffer(ctx, input)
	}
	if pc.mux != nil {
		return pc.mux.CurrentExportOffer(ctx, input)
	}
	return callReadSnapshot(ctx, pc.Conn, input, rpc.CurrentExportOfferCallContext,
		rpc.MethodCurrentExportOffer, (*rpc.CurrentExportOfferOutput).Validate)
}
