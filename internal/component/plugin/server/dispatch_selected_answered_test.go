// Design: docs/architecture/api/process-protocol.md -- selected-route final completion.
// Related: dispatch_selected.go -- a completed write keeps its receipt.
package server

import (
	"context"
	"testing"

	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// selectedAnsweredReactor completes every write, and the caller's request is
// canceled before the completed answer leaves the reactor.
type selectedAnsweredReactor struct {
	*mockReactor
	cancel context.CancelFunc
}

func (reactor *selectedAnsweredReactor) SelectRoutes(_ context.Context, batch *plugin.SelectedBatch, _ plugin.SelectedOwner) (*rpc.SelectRoutesOutput, error) {
	input := batch.Input()
	output := &rpc.SelectRoutesOutput{Results: make([]rpc.SelectedRouteResult, len(input.Routes))}
	for i, route := range input.Routes {
		output.Results[i] = rpc.SelectedRouteResult{Family: route.Family, KeyNLRI: route.KeyNLRI,
			Revision: route.Revision, CurrentRevision: route.Revision, Outcome: rpc.SelectedWritten}
	}
	reactor.cancel()
	return output, nil
}

// VALIDATES: a batch whose writes completed answers its receipts although the
// request was canceled before the answer returned, as it is when the peer
// closes its session on receiving the route.
// PREVENTS: a deciding plugin that reads "canceled" for a route the peer
// received, and so cannot tell its producer that the route was announced.
func TestSelectedCompletedWriteKeepsItsReceiptUnderCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	host := &Server{ctx: t.Context(), reactor: &selectedAnsweredReactor{mockReactor: &mockReactor{}, cancel: cancel}}
	proc := nativeOwnerProcess(t, host)
	bridge := proc.Bridge()
	bridge.SetReady()

	output, err := bridge.SelectRoutes(ctx, selectedServerInput())
	if err != nil {
		t.Fatalf("a completed batch lost its receipts: %v", err)
	}
	if ctx.Err() == nil {
		t.Fatal("the request was not canceled before the answer")
	}
	if got := output.Results[0].Outcome; got != rpc.SelectedWritten {
		t.Fatalf("writer outcome = %v, want written", got)
	}
}
