// VALIDATES: `show bgp peer [| limit name <sel>] | session-facts` dispatches through the
// registered pipe filter, orders rows by numeric address/port/canonical path,
// preserves multiple peers sharing an IP on different ports, and refuses a
// selector that matches no visible peer.
// PREVENTS: dropping a second same-IP peer or mis-sorting rows in session-facts.

package peer

import (
	"encoding/json"
	"errors"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/bgp/fsmstate"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

func TestSessionFactsPipeDispatchesOrderedAndPreservesSameIPPeers(t *testing.T) {
	reactor := &mockReactor{
		peers: []plugin.PeerInfo{
			{
				Address:     netip.MustParseAddr("192.0.2.10"),
				RemotePort:  179,
				Name:        "ten",
				LocalAS:     65000,
				PeerAS:      rpc.RemoteASOf(65010),
				FSMState:    fsmstate.Idle,
				State:       plugin.PeerStateIdleHold,
				StateReason: plugin.PeerStateReasonOperatorShutdown,
			},
			{
				Address:    netip.MustParseAddr("192.0.2.2"),
				RemotePort: 1179,
				Name:       "edge-b",
				LocalAS:    65000,
				PeerAS:     rpc.RemoteASOf(65002),
				FSMState:   fsmstate.Established,
				State:      plugin.PeerStateEstablished,
				Uptime:     65 * time.Second,
			},
			{
				Address:    netip.MustParseAddr("192.0.2.2"),
				RemotePort: 179,
				Name:       "edge-a",
				LocalAS:    65000,
				PeerAS:     rpc.RemoteASOf(65001),
				FSMState:   fsmstate.Established,
				State:      plugin.PeerStateEstablished,
				Uptime:     30 * time.Second,
			},
		},
	}

	ctx := newDispatchContext(reactor)

	// Bare command returns all 3 peers sorted by numeric IP, then remote port, then canonical path.
	resp, err := ctx.Server.Dispatcher().Dispatch(ctx, "show bgp peer | session-facts")
	require.NoError(t, err)
	require.Equal(t, plugin.StatusDone, resp.Status)

	raw, err := json.Marshal(resp.Data)
	require.NoError(t, err)

	var all struct {
		Peers []map[string]any `json:"peers"`
	}
	require.NoError(t, json.Unmarshal(raw, &all))
	require.Len(t, all.Peers, 3)
	assert.Equal(t, "192.0.2.2", all.Peers[0]["address"])
	assert.Equal(t, float64(179), all.Peers[0]["remote-port"])
	assert.Equal(t, "/bgp/peer/edge-a", all.Peers[0]["canonical-path"])
	assert.Equal(t, "192.0.2.2", all.Peers[1]["address"])
	assert.Equal(t, float64(1179), all.Peers[1]["remote-port"])
	assert.Equal(t, "/bgp/peer/edge-b", all.Peers[1]["canonical-path"])
	assert.Equal(t, "192.0.2.10", all.Peers[2]["address"])
	assert.Equal(t, "operator-shutdown", all.Peers[2]["state-reason"])

	// Exact IP preserves BOTH same-IP peers on different ports.
	resp, err = ctx.Server.Dispatcher().Dispatch(ctx, "show bgp peer | limit name 192.0.2.2 | session-facts")
	require.NoError(t, err)
	raw, err = json.Marshal(resp.Data)
	require.NoError(t, err)
	var sameIP struct {
		Peers []map[string]any `json:"peers"`
	}
	require.NoError(t, json.Unmarshal(raw, &sameIP))
	require.Len(t, sameIP.Peers, 2)
	assert.Equal(t, "/bgp/peer/edge-a", sameIP.Peers[0]["canonical-path"])
	assert.Equal(t, "/bgp/peer/edge-b", sameIP.Peers[1]["canonical-path"])

	byIP, err := ctx.Server.Dispatcher().Dispatch(ctx, "show bgp peer | limit ip 192.0.2.2 | session-facts")
	require.NoError(t, err)
	require.Equal(t, plugin.StatusDone, byIP.Status)
	// Both queries must preserve the rows and echo the key the caller typed.
	const nameArg = `"arg":"name 192.0.2.2"`
	require.Contains(t, string(raw), nameArg)
	want := strings.Replace(string(raw), nameArg, `"arg":"ip 192.0.2.2"`, 1)
	got, err := json.Marshal(byIP.Data)
	require.NoError(t, err)
	assert.JSONEq(t, want, string(got))

	// A selector that selects no visible peer is refused, never answered with no rows.
	refusal := dispatchRefused(t, ctx.Server.Dispatcher(), ctx, "show bgp peer | limit name 198.51.100.1 | session-facts")
	assert.Equal(t, `no BGP peer matches "198.51.100.1"`, refusal.Problem())
	assert.Equal(t, "no configured BGP peer that you may see matches it, so the answer would hold no rows. The peers you may see are edge-a (192.0.2.2), edge-b (192.0.2.2), ten (192.0.2.10)", refusal.Why())
	assert.Equal(t, "show bgp peer | limit name edge-a", refusal.Fix())
}

// VALIDATES: the three refusals about the bus delivery graph name the registered
// command that shows it, with no argument left out.
// PREVENTS: a fix that ze answers with an unknown command.
func TestInspectionRefusalsNameTheDeliveryCommand(t *testing.T) {
	schema, err := yang.DefaultLoader()
	require.NoError(t, err)
	paths := yang.WireMethodToPaths(schema)["ze-cmd:show-event-delivery"]
	args := yang.PathToArgDefs(schema)
	_, noContext := peerInspectionMissingBusContextError()
	_, noMessage := peerInspectionBusMessageError("cli:show bgp peer")
	_, noPreview := peerInspectionPreviewError(errors.New("the graph did not compile"))
	for name, refused := range map[string]error{"context": noContext, "message": noMessage, "preview": noPreview} {
		refusal, operator := errors.AsType[*opererr.Error](refused)
		require.True(t, operator, name)
		path := strings.TrimPrefix(refusal.Fix(), "ze ")
		assert.Contains(t, paths, path, name)
		assert.Empty(t, args[path], name)
	}
}
