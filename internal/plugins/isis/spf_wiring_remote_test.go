// Design: docs/architecture/forked-route-install.md -- forked IS-IS Sink stops with plugin run context
// Related: spf_wiring.go -- initSPFWithLocRIB binds routeinstall.New to the plugin run context
//
// VALIDATES: ending the IS-IS plugin's run context unblocks an in-flight forked
// route-install Flush driven by initSPFWithLocRIB and lets engine shutdown finish
// cleanly (AC-18).
// PREVENTS: a forked IS-IS plugin hanging on stop while its SPF route-install
// Sink waits on a background context for an unanswered engine RPC.
package isis

import (
	"context"
	"net"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/plugins/isis/adjacency"
	"github.com/ze-software/ze/internal/plugins/isis/lsdb"
	"github.com/ze-software/ze/internal/plugins/isis/types"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

func TestISISRemoteSinkStopsWithPluginContext(t *testing.T) {
	prevTarget := routeInstallPtr.Load()
	t.Cleanup(func() { routeInstallPtr.Store(prevTarget) })

	clientSide, engineSide := net.Pipe()
	client := sdk.NewWithConn(componentName, clientSide)
	engineMux := rpc.NewMuxConn(rpc.NewConn(engineSide, engineSide))

	runCtx, cancelRun := context.WithCancel(context.Background())
	installSeen := make(chan struct{})
	serverDone := make(chan struct{})
	go func() {
		defer close(serverDone)
		for req := range engineMux.Requests() {
			if req.Method == rpc.MethodRouteInstall {
				// Leave the RPC unanswered so Sink.Flush blocks until runCtx ends.
				close(installSeen)
				return
			}
		}
	}()

	eng := startedEngine(t, `{"isis":{"net":"49.0001.0000.0000.0001.00","level":"l2","interfaces":{"interface":{"eth0":{"circuit-type":"point-to-point","metric":"15"},"lo":{"passive":"true"}}}}}`)
	t.Cleanup(func() {
		cancelRun()
		eng.shutdown()
		_ = client.Close()
		_ = engineMux.Close()
		<-serverDone
	})

	eng.circuitsMu.RLock()
	c := eng.circuitByName["eth0"]
	eng.circuitsMu.RUnlock()
	if c == nil {
		t.Fatal("eth0 circuit not built")
	}
	neighbor := types.SystemID{0, 0, 0, 0, 0, 2}
	tr := c.Receive(adjacency.SNPA{}, p2pHelloPDU(t, neighbor, eng.cfg.NETs[0].AreaID()))
	if !tr.SessionUp {
		t.Fatalf("point-to-point adjacency did not reach Up: %+v", tr)
	}
	metricReceive(t, eng, metricAdvertisement{level: lsdb.Level2, id: 2, cost: 15, metric: 7}, 1, true)

	// Rebind SPF through the forked loc==nil branch with the plugin run context.
	setRouteInstallClient(runCtx, client)
	eng.spf.Stop()
	eng.initSPFWithLocRIB(nil)
	eng.spf.SetRoot(eng.cfg.SystemID)
	eng.spf.SetLevels(spfLevelsFor(eng.cfg.Level))

	spfDone := make(chan struct{})
	go func() {
		defer close(spfDone)
		eng.spf.Run()
	}()

	select {
	case <-installSeen:
	case <-time.After(2 * time.Second):
		t.Fatal("forked IS-IS SPF never sent route-install RPC")
	}

	cancelRun()

	select {
	case <-spfDone:
	case <-time.After(2 * time.Second):
		t.Fatal("forked IS-IS SPF Flush did not return after plugin run context was canceled")
	}
}
