// VALIDATES: Canonical per-peer authorization on `show bgp peer` and
// `show bgp peer | session-facts` (AC-2, AC-4, AC-5, AC-8), live-only
// active-graph fast path (R-7), read-only preview for configured-only static
// peers, non-secret allowlisting, and refusal of staged/unsettled bus grants.
// PREVENTS: Cross-peer visibility leaks across same-IP peers, unguarded
// plugin `status` reads, leaking MD5 secrets, mutating the active delivery
// graph during preview, or reading staged candidate grants before commit.

package peer

import (
	"context"
	"encoding/json"
	"errors"
	"net/netip"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/process"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/bgp/fsmstate"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/instancekey/keytest"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

type inspectionMockReactor struct {
	mockReactor
	mu            sync.RWMutex
	appliedStatic []plugin.AppliedPeerInfo
	applyHook     func(tree map[string]any) error
}

var _ plugin.AppliedPeerSettingsProvider = (*inspectionMockReactor)(nil)

func (m *inspectionMockReactor) AppliedStaticPeers() ([]plugin.AppliedPeerInfo, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]plugin.AppliedPeerInfo, len(m.appliedStatic))
	copy(out, m.appliedStatic)
	return out, nil
}

func (m *inspectionMockReactor) ApplyConfigDiff(tree map[string]any) error {
	m.mu.RLock()
	hook := m.applyHook
	m.mu.RUnlock()
	if hook != nil {
		return hook(tree)
	}
	return m.mockReactor.ApplyConfigDiff(tree)
}

func (m *inspectionMockReactor) SetConfigTree(tree map[string]any) {
	m.mu.Lock()
	m.configTree = tree
	m.mu.Unlock()
}

func (m *inspectionMockReactor) GetConfigTree() map[string]any {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.configTree
}

func setupShowPeerServer(
	t *testing.T,
	reactor plugin.ReactorLifecycle,
	endpointNames []string,
	busCfg plugin.BusConfig,
	liveDelivery []pluginserver.DeliveryPeer,
) (*pluginserver.Server, map[string]*process.Process) {
	t.Helper()
	srv, err := pluginserver.NewServer(&pluginserver.ServerConfig{}, reactor)
	require.NoError(t, err)

	pm := process.NewProcessManager(nil)
	procs := make(map[string]*process.Process, len(endpointNames))
	for _, name := range endpointNames {
		proc := process.NewProcess(plugin.PluginConfig{Name: name})
		proc.SetRegistration(&plugin.PluginRegistration{
			Done:  true,
			Sends: []rpc.MessageSendDecl{{Message: "cli:show bgp peer"}},
		})
		require.NoError(t, pm.Add(keytest.Default(name), proc))
		procs[name] = proc
	}
	srv.SetProcessManagerForTest(pm)
	srv.SetBusConfig(busCfg)
	require.NoError(t, srv.SetDeliveryGraph("bgp", liveDelivery))
	return srv, procs
}

func dispatchSessionFactsRows(t *testing.T, ctx *pluginserver.CommandContext, line string) ([]map[string]any, string, error) {
	t.Helper()
	resp, err := ctx.Server.Dispatcher().Dispatch(ctx, line)
	if err != nil {
		return nil, "", err
	}
	require.Equal(t, plugin.StatusDone, resp.Status)
	raw, err := json.Marshal(resp.Data)
	require.NoError(t, err)
	var payload struct {
		Peers []map[string]any `json:"peers"`
	}
	require.NoError(t, json.Unmarshal(raw, &payload))
	return payload.Peers, string(raw), nil
}

func TestPeerInspectionRespectsShowGrant(t *testing.T) {
	sharedIP := netip.MustParseAddr("192.0.2.1")
	otherIP := netip.MustParseAddr("192.0.2.10")
	reactor := &inspectionMockReactor{
		peers: []plugin.PeerInfo{
			{
				Address:        sharedIP,
				ConfiguredPort: 179,
				RemotePort:     179,
				Name:           "edge-a",
				CanonicalPath:  "/bgp/peer/edge-a",
				LocalAS:        65000,
				PeerAS:         rpc.RemoteASOf(65001),
				FSMState:       fsmstate.Established,
				State:          plugin.PeerStateEstablished,
				Uptime:         30 * time.Second,
			},
			{
				Address:        sharedIP,
				ConfiguredPort: 1179,
				RemotePort:     1179,
				Name:           "edge-b",
				CanonicalPath:  "/bgp/peer/edge-b",
				LocalAS:        65000,
				PeerAS:         rpc.RemoteASOf(65002),
				FSMState:       fsmstate.Established,
				State:          plugin.PeerStateEstablished,
				Uptime:         60 * time.Second,
			},
			{
				Address:        otherIP,
				ConfiguredPort: 179,
				RemotePort:     179,
				Name:           "other",
				CanonicalPath:  "/bgp/peer/other",
				LocalAS:        65000,
				PeerAS:         rpc.RemoteASOf(65010),
				FSMState:       fsmstate.Idle,
				State:          plugin.PeerStateConnecting,
			},
		},
	}

	// Same-IP peers edge-a and edge-b share no secondary IP path (deduplicated).
	liveDelivery := []pluginserver.DeliveryPeer{
		{Addr: sharedIP.String(), Name: "edge-a", Path: "/bgp/peer/edge-a"},
		{Addr: sharedIP.String(), Name: "edge-b", Path: "/bgp/peer/edge-b"},
		{Addr: otherIP.String(), Name: "other", Path: "/bgp/peer/other", SecondaryPaths: []string{"/bgp/ip/" + otherIP.String()}},
	}

	busCfg := plugin.BusConfig{
		Endpoints: map[string]plugin.BusBlock{
			"script-a": {
				Send: plugin.BusDirectionBlock{
					TargetsPresent: true,
					Targets:        []string{"/bgp/peer/edge-a"},
				},
			},
			"script-ip-alias": {
				Send: plugin.BusDirectionBlock{
					TargetsPresent: true,
					Targets:        []string{"/bgp/ip/192.0.2.1"},
				},
			},
		},
	}

	srv, procs := setupShowPeerServer(t, reactor, []string{"script-a", "script-ip-alias"}, busCfg, liveDelivery)

	scriptCtx := &pluginserver.CommandContext{
		Server:              srv,
		Process:             procs["script-a"],
		Sender:              plugin.SenderOf(keytest.Default("script-a")),
		BusCLIMessage:       "cli:show bgp peer",
		BusCLIReportMessage: "cli:show bgp peer",
	}

	// Wildcard session-facts returns ONLY canonical target edge-a.
	rows, _, err := dispatchSessionFactsRows(t, scriptCtx, "show bgp peer | session-facts")
	require.NoError(t, err)
	require.Len(t, rows, 1)
	assert.Equal(t, "/bgp/peer/edge-a", rows[0]["canonical-path"])

	// Exact shared-IP query returns ONLY authorized edge-a, excluding edge-b.
	rows, _, err = dispatchSessionFactsRows(t, scriptCtx, "show bgp peer | limit ip 192.0.2.1 | session-facts")
	require.NoError(t, err)
	require.Len(t, rows, 1)
	assert.Equal(t, "/bgp/peer/edge-a", rows[0]["canonical-path"])

	// Restricted script calling `show bgp peer` sees ONLY edge-a.
	detailResp, err := srv.Dispatcher().Dispatch(scriptCtx, "show bgp peer")
	require.NoError(t, err)
	detailPeers := dispatchedPeerRows(t, detailResp)
	require.Len(t, detailPeers, 1)
	edgeRow := detailPeers[0]
	assert.Equal(t, sharedIP.String(), edgeRow[fieldAddress])
	assert.Equal(t, "edge-a", edgeRow[fieldName])

	// Operator caller still sees all peers on both detail and session-facts.
	opCtx := &pluginserver.CommandContext{Server: srv, Sender: plugin.OperatorSender()}
	opRows, _, err := dispatchSessionFactsRows(t, opCtx, "show bgp peer | session-facts")
	require.NoError(t, err)
	require.Len(t, opRows, 3)

	opDetailResp, err := srv.Dispatcher().Dispatch(opCtx, "show bgp peer")
	require.NoError(t, err)
	opDetailPeers := dispatchedPeerRows(t, opDetailResp)
	require.Len(t, opDetailPeers, 3)
	var opAddrs []string
	for _, peerMap := range opDetailPeers {
		addr, ok := peerMap[fieldAddress].(string)
		require.True(t, ok)
		opAddrs = append(opAddrs, addr)
	}
	assert.Contains(t, opAddrs, sharedIP.String())
	assert.Contains(t, opAddrs, otherIP.String())

	// Ambiguous secondary IP alias on shared-IP peers grants no read to either.
	aliasCtx := &pluginserver.CommandContext{
		Server:              srv,
		Process:             procs["script-ip-alias"],
		Sender:              plugin.SenderOf(keytest.Default("script-ip-alias")),
		BusCLIMessage:       "cli:show bgp peer",
		BusCLIReportMessage: "cli:show bgp peer",
	}
	aliasRows, _, err := dispatchSessionFactsRows(t, aliasCtx, "show bgp peer | session-facts")
	require.NoError(t, err)
	assert.Empty(t, aliasRows)

	// Zero-value Sender is refused fail-closed on both paths.
	unsetCtx := &pluginserver.CommandContext{Server: srv}
	_, err = srv.Dispatcher().Dispatch(unsetCtx, "show bgp peer")
	require.Error(t, err)
	_, err = srv.Dispatcher().Dispatch(unsetCtx, "show bgp peer | session-facts")
	require.Error(t, err)

	// Plugin sender without BusCLIMessage or with a non-`cli:show bgp peer` message is refused fail-closed.
	noMsgCtx := &pluginserver.CommandContext{Server: srv, Sender: plugin.SenderOf(keytest.Default("script-a"))}
	_, err = srv.Dispatcher().Dispatch(noMsgCtx, "show bgp peer | session-facts")
	require.Error(t, err)
	wrongMsgCtx := &pluginserver.CommandContext{
		Server:        srv,
		Sender:        plugin.SenderOf(keytest.Default("script-a")),
		BusCLIMessage: "cli:send bgp * update text",
	}
	_, err = srv.Dispatcher().Dispatch(wrongMsgCtx, "show bgp peer")
	require.Error(t, err)
	// A sibling subject's message is not peer inspection: `show bgp peer` is a
	// branch, and only `cli:show bgp peer` admits the peers.
	siblingMsgCtx := &pluginserver.CommandContext{
		Server:        srv,
		Sender:        plugin.SenderOf(keytest.Default("script-a")),
		BusCLIMessage: "cli:show bgp rpki",
	}
	_, err = srv.Dispatcher().Dispatch(siblingMsgCtx, "show bgp peer")
	require.Error(t, err)
	_, err = srv.Dispatcher().Dispatch(wrongMsgCtx, "show bgp peer | session-facts")
	require.Error(t, err)

	// Swapping the grant on reload from edge-a to edge-b swaps the returned peer.
	srv.SetBusConfig(plugin.BusConfig{
		Endpoints: map[string]plugin.BusBlock{
			"script-a": {
				Send: plugin.BusDirectionBlock{
					TargetsPresent: true,
					Targets:        []string{"/bgp/peer/edge-b"},
				},
			},
		},
	})
	srv.RefreshDeliveryGraph()

	swappedRows, _, err := dispatchSessionFactsRows(t, scriptCtx, "show bgp peer | session-facts")
	require.NoError(t, err)
	require.Len(t, swappedRows, 1)
	assert.Equal(t, "/bgp/peer/edge-b", swappedRows[0]["canonical-path"])
	assert.Equal(t, float64(1179), swappedRows[0]["configured-port"])
}

func TestPeerInspectionPreservesConfiguredOnlyRows(t *testing.T) {
	liveIP := netip.MustParseAddr("192.0.2.1")
	cfgOnlyGrantedIP := netip.MustParseAddr("192.0.2.2")
	cfgOnlyDeniedIP := netip.MustParseAddr("192.0.2.3")
	localIP := netip.MustParseAddr("192.0.2.100")

	reactor := &inspectionMockReactor{
		peers: []plugin.PeerInfo{
			{
				Address:                liveIP,
				ConfiguredPort:         179,
				RemotePort:             179,
				LocalAddress:           localIP,
				ConfiguredLocalAddress: localIP,
				Name:                   "p1",
				CanonicalPath:          "/bgp/peer/p1",
				LocalAS:                65000,
				PeerAS:                 rpc.RemoteASOf(65001),
				RouterID:               0x0a000001,
				FSMState:               fsmstate.Established,
				State:                  plugin.PeerStateEstablished,
				MD5Enabled:             true,
				ConfiguredFamilies:     []family.Family{family.IPv4Unicast},
			},
		},
		appliedStatic: []plugin.AppliedPeerInfo{
			{
				Name:                   "p1",
				CanonicalPath:          "/bgp/peer/p1",
				Address:                liveIP,
				ConfiguredPort:         179,
				ConfiguredLocalAddress: localIP,
				LocalAS:                65000,
				PeerAS:                 65001,
				RouterID:               0x0a000001,
				ConfiguredFamilies:     []family.Family{family.IPv4Unicast},
			},
			{
				Name:                   "p2",
				CanonicalPath:          "/bgp/peer/p2",
				Address:                cfgOnlyGrantedIP,
				ConfiguredPort:         179,
				ConfiguredLocalAddress: localIP,
				LocalAS:                65000,
				PeerAS:                 65002,
				RouterID:               0x0a000001,
				ConfiguredHoldTime:     90 * time.Second,
				ConfiguredFamilies:     []family.Family{family.IPv4Unicast, family.IPv6Unicast},
				ConfiguredCapabilities: plugin.PeerCapabilityOffer{AS4: true, RouteRefresh: true},
				Bus: plugin.AppliedPeerBusInfo{
					Path:           "/bgp/peer/p2",
					SecondaryPaths: []string{"/bgp/ip/" + cfgOnlyGrantedIP.String()},
				},
			},
			{
				Name:                   "p3",
				CanonicalPath:          "/bgp/peer/p3",
				Address:                cfgOnlyDeniedIP,
				ConfiguredPort:         179,
				ConfiguredLocalAddress: localIP,
				LocalAS:                65000,
				PeerAS:                 65003,
				RouterID:               0x0a000001,
				Bus: plugin.AppliedPeerBusInfo{
					Path:           "/bgp/peer/p3",
					SecondaryPaths: []string{"/bgp/ip/" + cfgOnlyDeniedIP.String()},
				},
			},
		},
	}

	busCfg := plugin.BusConfig{
		Endpoints: map[string]plugin.BusBlock{
			"script-a": {
				Send: plugin.BusDirectionBlock{
					TargetsPresent: true,
					Targets:        []string{"/bgp/peer/p1", "/bgp/peer/p2"},
				},
			},
		},
	}
	liveDelivery := []pluginserver.DeliveryPeer{
		{Addr: liveIP.String(), Name: "p1", Path: "/bgp/peer/p1", SecondaryPaths: []string{"/bgp/ip/" + liveIP.String()}},
	}
	srv, procs := setupShowPeerServer(t, reactor, []string{"script-a"}, busCfg, liveDelivery)

	scriptCtx := &pluginserver.CommandContext{
		Server:              srv,
		Process:             procs["script-a"],
		Sender:              plugin.SenderOf(keytest.Default("script-a")),
		BusCLIMessage:       "cli:show bgp peer",
		BusCLIReportMessage: "cli:show bgp peer",
	}

	// Ordinary live-only query (matching only p1) MUST NOT compile a preview graph (R-7).
	liveRows, liveRaw, err := dispatchSessionFactsRows(t, scriptCtx, "show bgp peer | limit ip 192.0.2.1 | session-facts")
	require.NoError(t, err)
	require.Len(t, liveRows, 1)
	assert.Equal(t, true, liveRows[0]["live"])
	assert.Equal(t, uint64(0), srv.ReadPreviewCompileCount(), "ordinary live-only query must compile zero read previews")
	assert.NotContains(t, liveRaw, "md5", "session-facts must never leak authentication material")

	// Wildcard query includes configured-only p2 via ONE request-local preview, omits ungranted p3.
	allRows, allRaw, err := dispatchSessionFactsRows(t, scriptCtx, "show bgp peer | session-facts")
	require.NoError(t, err)
	require.Len(t, allRows, 2)
	assert.Equal(t, uint64(1), srv.ReadPreviewCompileCount())
	assert.Equal(t, "/bgp/peer/p1", allRows[0]["canonical-path"])
	assert.Equal(t, true, allRows[0]["live"])
	assert.Equal(t, "/bgp/peer/p2", allRows[1]["canonical-path"])
	assert.Equal(t, false, allRows[1]["live"])
	assert.Equal(t, cfgOnlyGrantedIP.String(), allRows[1]["address"])
	assert.Equal(t, localIP.String(), allRows[1]["configured-local-address"])
	assert.Equal(t, float64(65000), allRows[1]["local-as"])
	assert.Equal(t, float64(65002), allRows[1]["peer-as"])
	assert.NotContains(t, allRaw, "md5")
	assert.NotContains(t, allRaw, cfgOnlyDeniedIP.String())

	// Active delivery graph MUST still contain ONLY live peer p1.
	assert.Equal(t, 1, srv.DeliveryGraph().Len())
	assert.Nil(t, srv.DeliveryGraph().Compiled().Filter("/bgp/peer/p2"))
}

func TestPeerInspectionRejectsStagedBusGrants(t *testing.T) {
	sharedIP := netip.MustParseAddr("192.0.2.1")
	localIP := netip.MustParseAddr("192.0.2.100")

	initialTree := map[string]any{
		"bus": map[string]any{
			"endpoint": map[string]any{
				"script-a": map[string]any{
					"send": map[string]any{
						"to": []string{"/bgp/peer/p1"},
					},
				},
				"script-alias": map[string]any{
					"send": map[string]any{
						"to": []string{"/bgp/ip/192.0.2.1"},
					},
				},
			},
		},
	}
	candidateTree := map[string]any{
		"bus": map[string]any{
			"endpoint": map[string]any{
				"script-a": map[string]any{
					"send": map[string]any{
						"to": []string{"/bgp/peer/p1", "/bgp/peer/p2"},
					},
				},
				"script-alias": map[string]any{
					"send": map[string]any{
						"to": []string{"/bgp/ip/192.0.2.1"},
					},
				},
			},
		},
	}

	reactor := &inspectionMockReactor{
		configTree: initialTree,
		peers: []plugin.PeerInfo{
			{
				Address:                sharedIP,
				ConfiguredPort:         179,
				RemotePort:             179,
				LocalAddress:           localIP,
				ConfiguredLocalAddress: localIP,
				Name:                   "p1",
				CanonicalPath:          "/bgp/peer/p1",
				LocalAS:                65000,
				PeerAS:                 rpc.RemoteASOf(65001),
				FSMState:               fsmstate.Established,
				State:                  plugin.PeerStateEstablished,
			},
		},
		appliedStatic: []plugin.AppliedPeerInfo{
			{
				Name:                   "p1",
				CanonicalPath:          "/bgp/peer/p1",
				Address:                sharedIP,
				ConfiguredPort:         179,
				ConfiguredLocalAddress: localIP,
				LocalAS:                65000,
				PeerAS:                 65001,
				Bus: plugin.AppliedPeerBusInfo{
					Path:           "/bgp/peer/p1",
					SecondaryPaths: []string{"/bgp/ip/" + sharedIP.String()},
				},
			},
			{
				Name:                   "p2",
				CanonicalPath:          "/bgp/peer/p2",
				Address:                sharedIP,
				ConfiguredPort:         1179,
				ConfiguredLocalAddress: localIP,
				LocalAS:                65000,
				PeerAS:                 65002,
				Bus: plugin.AppliedPeerBusInfo{
					Path:           "/bgp/peer/p2",
					SecondaryPaths: []string{"/bgp/ip/" + sharedIP.String()},
				},
			},
		},
	}

	initialBusMap, ok := initialTree["bus"].(map[string]any)
	require.True(t, ok)
	initialBusCfg, err := plugin.ParseBusConfigFromMap(initialBusMap)
	require.NoError(t, err)
	liveDelivery := []pluginserver.DeliveryPeer{
		{Addr: sharedIP.String(), Name: "p1", Path: "/bgp/peer/p1", SecondaryPaths: []string{"/bgp/ip/" + sharedIP.String()}},
	}
	srv, procs := setupShowPeerServer(t, reactor, []string{"script-a", "script-alias"}, initialBusCfg, liveDelivery)
	srv.SetBusConfigTree(initialTree)

	scriptCtx := &pluginserver.CommandContext{
		Server:              srv,
		Process:             procs["script-a"],
		Sender:              plugin.SenderOf(keytest.Default("script-a")),
		BusCLIMessage:       "cli:show bgp peer",
		BusCLIReportMessage: "cli:show bgp peer",
	}
	aliasCtx := &pluginserver.CommandContext{
		Server:              srv,
		Process:             procs["script-alias"],
		Sender:              plugin.SenderOf(keytest.Default("script-alias")),
		BusCLIMessage:       "cli:show bgp peer",
		BusCLIReportMessage: "cli:show bgp peer",
	}

	// Settled initial view: script-a sees canonical live p1 only; ambiguous IP alias sees NEITHER p1 nor p2.
	rows, _, err := dispatchSessionFactsRows(t, scriptCtx, "show bgp peer | session-facts")
	require.NoError(t, err)
	require.Len(t, rows, 1)
	assert.Equal(t, "/bgp/peer/p1", rows[0]["canonical-path"])

	aliasRows, _, err := dispatchSessionFactsRows(t, aliasCtx, "show bgp peer | session-facts")
	require.NoError(t, err)
	assert.Empty(t, aliasRows, "ambiguous secondary IP alias across live+configured-only peers must grant neither name")

	// Pause candidate reload AFTER staging candidate bus grants (inside ApplyConfigDiff).
	// Only intercept the candidate call; compensation rollback invokes ApplyConfigDiff a second time.
	stagedCh := make(chan struct{})
	releaseCh := make(chan error, 1)
	var stageOnce sync.Once
	reactor.mu.Lock()
	reactor.applyHook = func(_ map[string]any) error {
		intercepted := false
		stageOnce.Do(func() {
			intercepted = true
			close(stagedCh)
		})
		if !intercepted {
			return nil
		}
		return <-releaseCh
	}
	reactor.mu.Unlock()

	reloadDone := make(chan error, 1)
	go func() {
		reloadDone <- srv.ReloadConfig(context.Background(), candidateTree)
	}()

	<-stagedCh

	// Query during the paused reload MUST report reload-in-progress and expose ZERO candidate data.
	pausedRows, _, err := dispatchSessionFactsRows(t, scriptCtx, "show bgp peer | session-facts")
	require.Error(t, err)
	require.ErrorIs(t, err, pluginserver.ErrReloadInProgress)
	assert.Empty(t, pausedRows)
	// The refusal names the work the server reports, not a fixed "reload".
	unsettled, named := errors.AsType[*pluginserver.UnsettledConfigError](err)
	require.True(t, named, "the refusal must carry what ze is doing, got %v", err)
	require.Contains(t, err.Error(), "peer inspection refused for now: "+unsettled.Activity())
	require.Contains(t, err.Error(), "a config transaction is in flight")

	// Reject the candidate reload and wait for rollback to settle.
	releaseCh <- errors.New("simulated candidate failure")
	require.Error(t, <-reloadDone)

	// Rolled-back view returns ONLY originally granted live p1; candidate p2 is absent.
	afterRollbackRows, _, err := dispatchSessionFactsRows(t, scriptCtx, "show bgp peer | session-facts")
	require.NoError(t, err)
	require.Len(t, afterRollbackRows, 1)
	assert.Equal(t, "/bgp/peer/p1", afterRollbackRows[0]["canonical-path"])

	// Deferred acceptance: reload succeeds into unsettled deferred scope -> still refused until accepted.
	reactor.mu.Lock()
	reactor.applyHook = nil
	reactor.mu.Unlock()

	deferredCtx, acceptReload := srv.DeferReloadAcceptance(context.Background())
	require.NoError(t, srv.ReloadConfig(deferredCtx, candidateTree))

	deferredRows, _, err := dispatchSessionFactsRows(t, scriptCtx, "show bgp peer | session-facts")
	require.Error(t, err)
	require.ErrorIs(t, err, pluginserver.ErrReloadInProgress)
	assert.Empty(t, deferredRows)

	// Accept the deferred reload -> configured-only p2 now appears alongside live p1!
	require.NoError(t, acceptReload(true))

	acceptedRows, _, err := dispatchSessionFactsRows(t, scriptCtx, "show bgp peer | session-facts")
	require.NoError(t, err)
	require.Len(t, acceptedRows, 2)
	assert.Equal(t, "/bgp/peer/p1", acceptedRows[0]["canonical-path"])
	assert.Equal(t, true, acceptedRows[0]["live"])
	assert.Equal(t, "/bgp/peer/p2", acceptedRows[1]["canonical-path"])
	assert.Equal(t, false, acceptedRows[1]["live"])

	// Ambiguous secondary IP alias STILL grants neither peer even after acceptance,
	// whether queried with `*` or by a single peer's name (`p1` or `p2`).
	aliasRowsAfter, _, err := dispatchSessionFactsRows(t, aliasCtx, "show bgp peer | session-facts")
	require.NoError(t, err)
	assert.Empty(t, aliasRowsAfter)

	// The alias sees no peer, so a hidden p1 or p2 is refused exactly like a peer
	// that does not exist: no data, neither name nor their shared address revealed.
	d := aliasCtx.Server.Dispatcher()
	missing := dispatchRefused(t, d, aliasCtx, "show bgp peer | limit name ghost | session-facts")
	for _, tc := range []struct{ name, other string }{{"p1", "p2"}, {"p2", "p1"}} {
		hidden := dispatchRefused(t, d, aliasCtx, "show bgp peer | limit name "+tc.name+" | session-facts")
		assert.Equal(t, "no BGP peer matches "+strconv.Quote(tc.name), hidden.Problem())
		assert.Equal(t, missing.Why(), hidden.Why(), "%s: a hidden peer reads as a missing one", tc.name)
		assert.Equal(t, "show bgp peer", hidden.Fix(), "%s: the alias may see no peer", tc.name)
		assert.NotContains(t, hidden.Error(), sharedIP.String(), "%s", tc.name)
		assert.NotContains(t, hidden.Error(), tc.other, "%s", tc.name)
	}
}
