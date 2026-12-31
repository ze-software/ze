// Design: docs/architecture/fib/fib-vpp-route-ownership.md -- fib-vpp does not flush on stop
// Related: register.go -- runFibVPPWithOpeners, which starts each writer
// Related: fibvpp.go -- run, whose flushOnStop removes every route
// Related: config_tx_test.go -- tableProbe, the plugin run over a pipe
// RFC 4724 Section 4.1 -- see standards/rfc/short/rfc4724.md

package fibvpp

import (
	"testing"

	"github.com/stretchr/testify/require"

	sysribevents "github.com/ze-software/ze/internal/component/sysrib/events"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/bgp/routeaction"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/ze"
)

// writerEndBus closes ended when the one writer that runs over it ends. The stale
// sweep of the writer is the only subscriber of bgp-rib/selection-complete here,
// and run drops that subscription after everything it sends VPP.
type writerEndBus struct {
	ze.EventBus
	ended chan struct{}
}

func (b *writerEndBus) Subscribe(namespace, eventType string, handler func(any)) func() {
	unsubscribe := b.EventBus.Subscribe(namespace, eventType, handler)
	if namespace+"/"+eventType != ribevents.Namespace+"/"+ribevents.EventSelectionComplete {
		return unsubscribe
	}
	return func() {
		unsubscribe()
		close(b.ended)
	}
}

// VALIDATES: a stop of Ze leaves the BGP routes in VPP, so VPP goes on forwarding
// by them until the next start.
// Method: run the plugin over a pipe as the engine does, pass a BGP route on as the
// system RIB does, and require the add in VPP. Then say bye, as a stop does, and
// read what VPP was sent once the writer has ended. With a batch size of 1 the
// writer sends the route before Emit returns.
//
// PREVENTS: runFibVPPWithOpeners starting its writer with a flush at the stop.
// RFC requirement: RFC4724-4.1-1 positive -- when the fib-vpp plugin stops, its writer sends VPP no request that deletes the BGP route it installed.
func TestVPPKeepsItsRoutesWhenThePluginStops(t *testing.T) {
	ch := &testChannel{}
	ended := make(chan struct{})
	var writer *fibVPP
	p := startTableProbeWith(t, func(uint32) (*fibVPP, error) {
		// The writer reads the bus when it runs, which is after this returns.
		setFibVPPEventBus(&writerEndBus{EventBus: getEventBus(), ended: ended})
		writer = openBoundWriter(t, ch, stillConnected)
		return writer, nil
	})
	p.requireTable("start", 0)
	// The answer needs the lifecycle lock, so the writer is published by then.
	require.Empty(t, p.tableFindings())
	p.commit(fibTree(map[string]any{"table-id": "0"}), fibTree(map[string]any{"table-id": "0", "batch-size": "1"}))

	route := mainRoute(routeaction.Add, sweepKept)
	route.Protocol = "bgp"
	_, err := sysribevents.BestChange.Emit(p.bus, makeBatch(route))
	require.NoError(t, err)
	requireOneAdd(t, &testChannel{requests: ch.snapshotRequests()}, 0, 0)
	rows := showRows(t, writer)
	require.Len(t, rows, 1, "the writer holds the route as installed")
	require.Equal(t, sweepKept, rows[0].Prefix)

	p.call("ze-plugin-callback:bye", rpc.ByeInput{Reason: "shutdown"})
	select {
	case <-ended:
	case <-p.ctx.Done():
		t.Fatalf("the writer did not end with the plugin: %v", p.ctx.Err())
	}
	require.Empty(t, routeDeletesMatching(ch, 0), "the stop removed a route from VPP")
}
