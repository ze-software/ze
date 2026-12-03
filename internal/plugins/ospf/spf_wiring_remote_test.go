// Design: docs/architecture/forked-route-install.md -- forked OSPF Sink stops with plugin run context
// Related: spf_wiring.go -- initSPFWithLocRIB binds routeinstall.New to the plugin run context
//
// VALIDATES: ending the OSPF plugin's run context unblocks an in-flight forked
// route-install Flush driven by initSPFWithLocRIB and lets engine shutdown finish
// cleanly (AC-18).
// PREVENTS: a forked OSPF plugin hanging on stop while its SPF route-install
// Sink waits on a background context for an unanswered engine RPC.
package ospf

import (
	"context"
	"net"
	"net/netip"
	"testing"
	"time"

	ospfneighbor "github.com/ze-software/ze/internal/plugins/ospf/neighbor"
	"github.com/ze-software/ze/internal/plugins/ospf/packet"
	"github.com/ze-software/ze/internal/plugins/ospf/types"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

func TestOSPFRemoteSinkStopsWithPluginContext(t *testing.T) {
	prevTarget := routeInstallPtr.Load()
	t.Cleanup(func() { routeInstallPtr.Store(prevTarget) })

	clientSide, engineSide := net.Pipe()
	client := sdk.NewWithConn(Namespace, clientSide)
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

	setRouteInstallClient(runCtx, client)

	e := newEngine(nil)
	if e.srReplayUnsub != nil {
		e.srReplayUnsub()
		e.srReplayUnsub = nil
	}
	e.spf.Stop()
	e.initSPFWithLocRIB(nil)

	t.Cleanup(func() {
		cancelRun()
		e.shutdown()
		_ = client.Close()
		_ = engineMux.Close()
		<-serverDone
	})

	self := types.RouterID{10, 0, 0, 1}
	peer := types.RouterID{10, 0, 0, 2}
	e.neighbors.ConfigureInterface(ospfneighbor.InterfaceConfig{
		Name: bfdTestIface, AreaID: types.BackboneArea, RouterID: self,
		NetworkType: types.NetworkPointToPoint, Options: types.OptionE, DeadInterval: 40, InterfaceMTU: 1500,
	})
	driveNeighborFull(t, e, peer, netip.MustParseAddr("10.0.0.2"))
	e.spf.SetTimers(time.Hour, time.Hour, time.Hour)
	e.spf.SetRoot(self)
	e.spf.SetAreas([]types.AreaID{types.BackboneArea})

	toPeer := packet.RouterLink{
		Type: packet.RouterLinkTypeP2P, LinkID: types.LinkStateID(peer),
		LinkData: [4]byte{10, 0, 0, 1}, Metric: 10,
	}
	toSelf := packet.RouterLink{
		Type: packet.RouterLinkTypeP2P, LinkID: types.LinkStateID(self),
		LinkData: [4]byte{10, 0, 0, 2}, Metric: 10,
	}
	stub := packet.RouterLink{
		Type: packet.RouterLinkTypeStub, LinkID: types.LinkStateID{203, 0, 113, 0},
		LinkData: [4]byte{255, 255, 255, 0}, Metric: 5,
	}
	if !e.lsdb.Install(types.BackboneArea, bgplsReachabilityRouter(self, toPeer)) {
		t.Fatal("install self Router-LSA")
	}
	if !e.lsdb.Install(types.BackboneArea, bgplsReachabilityRouter(peer, toSelf, stub)) {
		t.Fatal("install peer Router-LSA")
	}

	spfDone := make(chan struct{})
	go func() {
		defer close(spfDone)
		e.spf.Run()
	}()

	select {
	case <-installSeen:
	case <-time.After(2 * time.Second):
		t.Fatal("forked OSPF SPF never sent route-install RPC")
	}

	cancelRun()

	select {
	case <-spfDone:
	case <-time.After(2 * time.Second):
		t.Fatal("forked OSPF SPF Flush did not return after plugin run context was canceled")
	}
}
