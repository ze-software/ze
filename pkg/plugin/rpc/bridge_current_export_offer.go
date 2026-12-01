// Design: docs/architecture/api/process-protocol.md -- current export-offer callback.
// Related: bridge.go -- delivery lifetime fencing for typed callbacks.
package rpc

import "context"

// CurrentExportOfferHandler evaluates current owner authority for one native
// key after a cut gap on the original exporting connection. It MUST honor ctx
// and MUST NOT await a physical write. Input is borrowed until return. Output
// ownership passes to the caller; the handler MUST NOT subsequently modify its
// output or any referenced bytes.
type CurrentExportOfferHandler func(context.Context, CurrentExportOfferInput) (*CurrentExportOfferOutput, error)

// SetCurrentExportOffer installs the independent typed callback before SetReady.
func (b *DirectBridge) SetCurrentExportOffer(handler CurrentExportOfferHandler) {
	b.currentExportOffer = handler
	b.hasCurrentExportOffer.Store(handler != nil)
}

// HasCurrentExportOffer reports handler support, never a peer permission grant.
func (b *DirectBridge) HasCurrentExportOffer() bool {
	return b.ready.Load() && b.hasCurrentExportOffer.Load()
}

// CurrentExportOffer bypasses the ordinary callback queue and CurrentSelection.
// The SDK slot enqueues on its own independent worker.
func (b *DirectBridge) CurrentExportOffer(ctx context.Context, input CurrentExportOfferInput) (*CurrentExportOfferOutput, error) {
	return bridgeReadSnapshot(b, ctx, input, CurrentExportOfferCallContext,
		&b.hasCurrentExportOffer, &b.currentExportOffer,
		"current-export-offer handler is not installed; register OnCurrentExportOffer before Run",
		(*CurrentExportOfferOutput).Validate)
}
