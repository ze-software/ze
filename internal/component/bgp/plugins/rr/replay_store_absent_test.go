// Design: docs/architecture/plugin/rib-storage-design.md -- an unregistered receive store leaves the FlowSpec replay available.
// Related: replay_sources.go -- waitReplaySources asks the store before any page
// Related: rr.go -- replayForPeer reads ribevents.ErrReplayStoreAbsent
package rr

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/netip"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// VALIDATES: a client that comes up while the receive store is not running gets
// the FlowSpec rule, End-of-RIB and session ready, although a source has sent an
// UPDATE the store was never asked to confirm. The missing store is an optional
// replay warning and no debt.
// PREVENTS: the dispatcher's refusal of a stopped store read as a store that
// lags, which withholds End-of-RIB and readiness from that client.
func TestPeerUpReplayGoesOnWithoutAReceiveStore(t *testing.T) {
	const sourceAddress, clientAddress = "192.0.2.1", "192.0.2.2"
	flow, err := family.RegisterFamily(family.AFIIPv4, family.SAFIFlowSpec, "ipv4", "flow")
	require.NoError(t, err)
	rule := ribevents.ValidationRoute{Peer: netip.MustParseAddr(sourceAddress), PeerOwner: 701, ConnectionID: 41, Family: flow,
		NLRI: string([]byte{5, 1, 24, 10, 0, 0})}
	attributes := []byte{0x40, 1, 1, 0, 0x40, 2, 0, 0x80, 14, 11,
		0, 1, 133, 0, 0, 5, 1, 24, 10, 0, 0}
	ribevents.RegisterFlowSpecLookup(
		func(route ribevents.ValidationRoute, id uint64) bool { return route == rule && id == 42 },
		func(route ribevents.ValidationRoute) bool { return route == rule },
		func(route ribevents.ValidationRoute) (ribevents.FlowSpecPath, bool) {
			return ribevents.FlowSpecPath{Attributes: attributes, MsgID: 42, SourceReceipt: 70, SourcePolicyEpoch: 5}, route == rule
		},
		func() []ribevents.ValidationRoute { return []ribevents.ValidationRoute{rule} },
		func(route ribevents.ValidationRoute, minimum uint64) (bool, error) {
			return route == rule && minimum <= 42, nil
		})
	t.Cleanup(func() { ribevents.RegisterFlowSpecLookup(nil, nil, nil, nil) })

	bridge := rpc.NewDirectBridge()
	pluginEnd, engineEnd := net.Pipe()
	t.Cleanup(func() { require.NoError(t, engineEnd.Close()) })
	plugin := sdk.NewWithConn("rr-store-absent", rpc.NewBridgedConn(pluginEnd, bridge))
	t.Cleanup(func() { require.NoError(t, plugin.Close()) })

	// The engine's own refusal of a command whose plugin is not running.
	server, err := pluginserver.NewServer(&pluginserver.ServerConfig{}, nil)
	require.NoError(t, err)
	var asked [][]string
	bridge.SetDispatchCommandArgs(func(_ context.Context, command string, args []string, peer string) (*rpc.DispatchCommandOutput, error) {
		asked = append(asked, append([]string{command}, args...))
		_, refusal := server.Dispatcher().ForwardToPlugin(&plugindispatch.CommandContext{Server: server}, command, args, peer)
		if refusal == nil {
			return nil, errors.New("a server with no plugin answered " + command)
		}
		return nil, refusal
	})
	var delivered []string
	bridge.SetRelayStoredRoute(func(_ context.Context, input rpc.RelayStoredRouteInput) (*rpc.CachedWriteOutput, error) {
		delivered = append(delivered, "rule")
		return rpc.CompletedCachedWrite(input.DeadlineMS, nil), nil
	})
	bridge.SetDispatchRPC(func(_ context.Context, method string, params json.RawMessage) (json.RawMessage, error) {
		if result, handled, err := rrFixtureLeaseRPC(method, params); handled {
			return result, err
		}
		if method == rpc.MethodUpdateRoute {
			delivered = append(delivered, "eor")
			return json.RawMessage(`{"result":{"announced":0,"withdrawn":0}}`), nil
		}
		if method != rpc.MethodDispatchCommand {
			return nil, errors.New("unexpected engine RPC " + method)
		}
		var input rpc.DispatchCommandInput
		if err := json.Unmarshal(params, &input); err != nil {
			return nil, err
		}
		delivered = append(delivered, "ready")
		return json.Marshal(rpc.DispatchCommandOutput{Status: statusDone, DestinationOwner: input.DestinationOwner, DestinationSession: input.DestinationSession, DeadlineMS: input.DeadlineMS})
	})
	bridge.SetReady()

	source := rrOriginalFixture(t, sourceAddress, 701, 41)
	client := rrOriginalFixture(t, clientAddress, 702, 42)
	rr := &routeReflector{plugin: plugin, peers: make(map[peerIdentity]*peerState), withdrawals: make(map[string]map[withdrawalKey]withdrawalInfo)}
	rrFixtureStart(t, rr, source, 70, 7, 141)
	rr.peers[source].processedMsgID = 42
	rrFixtureStart(t, rr, client, 0, 7, 142)
	rr.peers[client].ReplayGen = 1
	rr.peers[client].Families = map[family.Family]bool{flow: true}

	target := peerTarget{identity: client, session: 142, generation: 1}
	rr.captureReplaySources(target)
	require.Len(t, rr.peers[client].replaySources, 1, "the source's UPDATE must be owed by the store")
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	rr.replayForPeer(ctx, target, 17, make(chan struct{}))

	require.Equal(t, []string{"rule", "eor", "ready"}, delivered)
	require.Len(t, asked, 1, "an absent store is asked once and no page is read")
	require.Equal(t, ribevents.ReplayRoutesCommand, asked[0][0])
	require.Contains(t, asked[0], ribevents.ReplaySourceProgressArgument)
	require.ErrorIs(t, rr.peers[client].optionalReplayErr, ribevents.ErrReplayStoreAbsent)
	require.Nil(t, rr.peers[client].replayDebt, "an absent store owes no replay")
}
