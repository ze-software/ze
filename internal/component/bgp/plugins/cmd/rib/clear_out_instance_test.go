// Design: docs/architecture/api/commands.md -- clear bgp rib out in one network instance, and a selector that names no peer.
// Related: rib.go -- forwardRibClearOut, clearOutNoPeer
package rib

import (
	"encoding/json"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestClearRIBOutAsksTheReactorForItsInstance types the clear bare, for red and with
// a family, over two peers that have one address.
//
// VALIDATES: the reactor is asked for the network instance that the line names. A
// selector that names no peer of that instance is refused, with the command that
// lists its peers. One that names a peer with nothing to resend is not, and `*` in an
// instance that has no peer answers zero counts.
// PREVENTS: `clear network instance red bgp rib out <peer>`, which resent to the peers
// of the default instance, a success for a selector that matched nobody, and an error
// for `*` in an instance whose dynamic groups have no member at this moment.
// MUTATION: in resendRIBFromDisabledForClearOut (rib.go), pass "" in place of instance.
// MUTATION: in forwardRibClearOut (rib.go), return resp in place of the refusal.
// MUTATION: in forwardRibClearOut (rib.go), drop the selectorEveryPeer guard.
func TestClearRIBOutAsksTheReactorForItsInstance(t *testing.T) {
	t.Cleanup(command.ReplaceNetworkInstancesForTest(func() []command.NetworkInstance {
		return []command.NetworkInstance{{Name: "default", TableID: 254}, {Name: "red", TableID: 1001}, {Name: "blue", TableID: 1002}}
	}))
	address := netip.MustParseAddr("192.0.2.10")
	configured := map[string][]plugin.PeerInfo{
		"":    {{Address: address, Name: "edge-main", PeerAS: rpc.RemoteASOf(65001)}},
		"red": {{Address: address, Name: "edge-red", PeerAS: rpc.RemoteASOf(65101), NetworkInstance: "red"}},
	}
	const red = "clear network instance red bgp rib out "
	const blue = "clear network instance blue bgp rib out " // It has no peer.
	const noCounts = `{"resent":0,"refused":0,"peers":0}`
	for _, tc := range []struct {
		name, line   string
		resent       int
		wantInstance string
		wantFix      string // The command of the refusal, "" when the clear succeeds.
	}{
		{name: "bare", line: cmdRibClearOut + " 192.0.2.10", resent: 1},
		{name: "red", line: red + "192.0.2.10", resent: 1, wantInstance: "red"},
		{name: "red with a family", line: red + "192.0.2.10 family ipv4/unicast", resent: 1, wantInstance: "red"},
		{name: "red by name, nothing to resend", line: red + "edge-red", wantInstance: "red"},
		{name: "red by AS, nothing to resend", line: red + "as65101", wantInstance: "red"},
		{name: "red, a name of the default instance", line: red + "edge-main", wantInstance: "red",
			wantFix: "ze show network instance red bgp peer"},
		{name: "bare, a name of red", line: cmdRibClearOut + " edge-red", wantFix: "ze show bgp peer"},
		{name: "blue, every peer of none", line: blue + "*", wantInstance: "blue"},
		{name: "blue, every peer of none with a family", line: blue + "* family ipv4/unicast", wantInstance: "blue"},
		{name: "blue, an address", line: blue + "192.0.2.10", wantInstance: "blue",
			wantFix: "ze show network instance blue bgp peer"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mock := &mockClearOutResender{resent: tc.resent, peers: tc.resent, configured: configured}
			srv, err := pluginserver.NewServer(&pluginserver.ServerConfig{}, mock)
			require.NoError(t, err)
			attachMockRIBClearOut(t, srv, noCounts)

			resp, err := srv.Dispatcher().Dispatch(
				&plugindispatch.CommandContext{Server: srv, Sender: plugin.OperatorSender()}, tc.line)
			require.Equal(t, 1, mock.callCnt)
			require.Equal(t, tc.wantInstance, mock.gotInstance)
			require.NotNil(t, resp)
			if tc.wantFix == "" {
				require.NoError(t, err)
				require.Equal(t, plugin.StatusDone, resp.Status)
				if tc.resent == 0 {
					counts, err := json.Marshal(resp.Data)
					require.NoError(t, err)
					require.JSONEq(t, noCounts, string(counts))
				}
				return
			}
			var refusal *opererr.Error
			require.ErrorAs(t, err, &refusal)
			require.Equal(t, plugin.StatusError, resp.Status)
			require.Contains(t, refusal.Problem(), "no peer matches")
			require.Equal(t, tc.wantFix, refusal.Fix())
		})
	}
}
