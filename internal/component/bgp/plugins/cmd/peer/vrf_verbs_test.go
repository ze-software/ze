// Design: docs/architecture/cli/command-namespacing.md -- instance-first BGP CLI verbs
// Design: docs/architecture/api/commands.md -- BGP peer command network-instance routing
// Related: instance.go -- per-instance BGP peer CLI helpers

package peer

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/netip"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/authz"
	"github.com/ze-software/ze/internal/component/cli"
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/registry"
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/component/resolve/peeringdb"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/statestore"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

type vrfPeerAction struct {
	instance string
	addr     netip.Addr
}

type vrfMockReactor struct {
	*mockReactor
	peersByInstance map[string][]plugin.PeerInfo
	teardowns       []vrfPeerAction
	disables        []vrfPeerAction
	enables         []vrfPeerAction
	creates         []vrfPeerAction
	removes         []vrfPeerAction
	flushes         []struct {
		instance string
		addr     string
	}
}

func (r *vrfMockReactor) PeersInInstance(networkInstance string) []plugin.PeerInfo {
	if networkInstance == "default" {
		networkInstance = ""
	}
	return r.peersByInstance[networkInstance]
}

func (r *vrfMockReactor) TeardownPeerInInstance(networkInstance string, addr netip.Addr, _, _ uint8, _ []byte) error {
	r.teardowns = append(r.teardowns, vrfPeerAction{instance: networkInstance, addr: addr})
	return nil
}

func (r *vrfMockReactor) DisablePeerInInstance(networkInstance string, addr netip.Addr, _ string) error {
	r.disables = append(r.disables, vrfPeerAction{instance: networkInstance, addr: addr})
	return nil
}

func (r *vrfMockReactor) EnablePeerInInstance(networkInstance string, addr netip.Addr) error {
	r.enables = append(r.enables, vrfPeerAction{instance: networkInstance, addr: addr})
	return nil
}

func (r *vrfMockReactor) PausePeerInInstance(_ context.Context, _ string, _ netip.Addr, _, _ uint64) error {
	return nil
}

func (r *vrfMockReactor) ResumePeerInInstance(_ context.Context, _ string, _ netip.Addr, _, _ uint64) error {
	return nil
}

func (r *vrfMockReactor) AddDynamicPeerInInstance(networkInstance string, addr netip.Addr, _ map[string]any) error {
	r.creates = append(r.creates, vrfPeerAction{instance: networkInstance, addr: addr})
	return nil
}

func (r *vrfMockReactor) RemovePeerInInstance(networkInstance string, addr netip.Addr) error {
	r.removes = append(r.removes, vrfPeerAction{instance: networkInstance, addr: addr})
	return nil
}

func (r *vrfMockReactor) FlushForwardPoolPeerInInstance(_ context.Context, networkInstance, addr string) error {
	r.flushes = append(r.flushes, struct {
		instance string
		addr     string
	}{instance: networkInstance, addr: addr})
	return nil
}

type recordingAccountant struct {
	starts []string
	stops  []string
}

func (a *recordingAccountant) CommandStart(_, _, cmd string) string {
	a.starts = append(a.starts, cmd)
	return "task"
}

func (a *recordingAccountant) CommandStop(_, _, _, cmd string) {
	a.stops = append(a.stops, cmd)
}

func (a *recordingAccountant) SessionLogin(_, _, _ string)  {}
func (a *recordingAccountant) SessionLogout(_, _, _ string) {}

func registerDaemonStoreContent(t *testing.T, dir, path, content string) {
	t.Helper()
	owned, err := storage.Create(dir)
	require.NoError(t, err)
	store := storage.BindConfigSource(owned, path, storage.ConfigSourceFile)
	_, err = storage.WriteCandidateVersion(store, path, []byte(content), time.Now())
	require.NoError(t, err)
	require.NoError(t, storage.PromoteCandidate(store, path))
	statestore.SetStore(store)
	registry.SetRuntimeConfigCommit(func(commitPath string, expected, next []byte) error {
		current, readErr := os.ReadFile(commitPath) //nolint:gosec // test temp file
		if readErr != nil {
			return readErr
		}
		if !bytes.Equal(current, expected) {
			return errors.New("configuration changed since this edit began; reload before committing")
		}
		if _, writeErr := storage.WriteCandidateVersion(store, commitPath, next, time.Now()); writeErr != nil {
			return writeErr
		}
		if promoteErr := storage.PromoteCandidate(store, commitPath); promoteErr != nil {
			return promoteErr
		}
		return storage.WriteConfigFile(store, commitPath, next)
	})
	t.Cleanup(func() {
		registry.SetRuntimeConfigCommit(nil)
		statestore.SetStore(nil)
		_ = store.Close()
	})
}

// TestInstanceFormForEachVerb proves every BGP CLI verb declares Instance: true
// (`command.RegisterInstanceCommand`), routes instance-form invocations to the
// named network instance without leaking default-instance peers, writes
// `update` mutations under `network instance <name> bgp`, and for instance-form
// streams judges authorization on the bare command while recording the full
// instance-form line in START/STOP accounting.
//
// VALIDATES: AC-2, AC-22, AC-39.
// PREVENTS: BGP CLI verbs refusing `network instance <name>` or mutating the
// default `bgp` block when given a named instance.
func TestInstanceFormForEachVerb(t *testing.T) {
	restoreInstances := command.ReplaceNetworkInstancesForTest(func() []command.NetworkInstance {
		return []command.NetworkInstance{
			{Name: "default", TableID: 254},
			{Name: "red", TableID: 1001},
		}
	})
	t.Cleanup(restoreInstances)

	// 1. Every BGP CLI verb across show, clear, request, monitor, update,
	// create, delete, and send answers in a network instance.
	expectedInstanceCommands := []string{
		// show
		"show bgp",
		"show bgp peer",
		"show bgp update-delay",
		"show policy chain",
		"show policy test",
		"show announcements",
		"show cache",
		// clear
		"clear bgp rib advertised",
		"clear bgp rib in",
		"clear bgp rib out",
		"clear bgp rib out-excluding-owner",
		// request
		"request peer teardown",
		"request peer notify",
		"request peer disable",
		"request peer enable",
		"request peer pause",
		"request peer resume",
		"request peer flush",
		"request peer plugin session ready",
		"request bgp reset all",
		"request bgp reset external",
		"request bgp reset peer-group hard",
		"request bgp reset peer-group soft in",
		"request bgp reset peer-group soft out",
		"request bgp reset peer-group soft both",
		"request commit",
		"request cache retain",
		"request cache release",
		"request cache expire",
		"request bgp rib fastpath",
		// monitor
		"monitor bgp",
		"monitor event",
		// update
		"update bgp peer prefix",
		"update bgp config",
		// create / delete
		"create bgp peer",
		"delete bgp peer",
		// send
		"send bgp raw",
		"send bgp update",
		"send bgp cached",
		"send bgp unicast",
		"send bgp blackhole",
		"send bgp flowspec",
		"send bgp withdraw tag",
		"send bgp withdraw id",
		"send bgp withdraw all",
	}
	for _, path := range expectedInstanceCommands {
		assert.True(t, command.AnswersInInstance(path), "command %q must declare Instance: true", path)
	}

	// 2. Live dispatch isolation with overlapping peer IP 192.0.2.1 in default and red.
	overlapAddr := netip.MustParseAddr("192.0.2.1")
	reactor := &vrfMockReactor{
		mockReactor: &mockReactor{
			peers: []plugin.PeerInfo{{
				Address:            overlapAddr,
				Name:               "def-peer",
				PeerAS:             rpc.RemoteASOf(65001),
				ConfiguredFamilies: []family.Family{family.IPv4Unicast},
				State:              plugin.PeerStateEstablished,
				Uptime:             time.Minute,
			}},
		},
		peersByInstance: map[string][]plugin.PeerInfo{
			"": {{
				Address:            overlapAddr,
				Name:               "def-peer",
				PeerAS:             rpc.RemoteASOf(65001),
				ConfiguredFamilies: []family.Family{family.IPv4Unicast},
				State:              plugin.PeerStateEstablished,
				Uptime:             time.Minute,
			}},
			"red": {{
				Address:            overlapAddr,
				Name:               "red-peer",
				NetworkInstance:    "red",
				PeerAS:             rpc.RemoteASOf(65101),
				ConfiguredFamilies: []family.Family{family.IPv4Unicast},
				State:              plugin.PeerStateEstablished,
				Uptime:             time.Minute,
			}},
		},
	}
	ctx := newDispatchContext(reactor)
	d := ctx.Server.Dispatcher()

	// show bgp peer in red returns only red-peer.
	redResp, err := d.Dispatch(ctx, "show network instance red bgp peer | json")
	require.NoError(t, err)
	redRows := dispatchedPeerRows(t, redResp)
	require.Len(t, redRows, 1)
	assert.Equal(t, "red-peer", redRows[0]["name"])

	// bare show bgp peer returns only def-peer.
	defResp, err := d.Dispatch(ctx, "show bgp peer | json")
	require.NoError(t, err)
	defRows := dispatchedPeerRows(t, defResp)
	require.Len(t, defRows, 1)
	assert.Equal(t, "def-peer", defRows[0]["name"])

	// request peer teardown / disable / enable route to red.
	_, err = d.Dispatch(ctx, "request network instance red peer red-peer teardown 2")
	require.NoError(t, err)
	require.Equal(t, []vrfPeerAction{{instance: "red", addr: overlapAddr}}, reactor.teardowns)

	_, err = d.Dispatch(ctx, "request network instance red peer red-peer disable maintenance")
	require.NoError(t, err)
	require.Equal(t, []vrfPeerAction{{instance: "red", addr: overlapAddr}}, reactor.disables)

	_, err = d.Dispatch(ctx, "request network instance red peer red-peer enable")
	require.NoError(t, err)
	require.Equal(t, []vrfPeerAction{{instance: "red", addr: overlapAddr}}, reactor.enables)

	// create / delete bgp peer route to red (fresh CommandContext per command,
	// matching real dispatch where an earlier peer-targeted verb's ctx.Peer
	// never leaks into a subsequent command).
	ctx.Peer = ""
	_, err = d.Dispatch(ctx, "create network instance red bgp peer 192.0.2.9 asn 65109 local-address auto")
	require.NoError(t, err)
	require.Equal(t, []vrfPeerAction{{instance: "red", addr: netip.MustParseAddr("192.0.2.9")}}, reactor.creates)

	ctx.Peer = ""
	_, err = d.Dispatch(ctx, "delete network instance red bgp peer red-peer")
	require.NoError(t, err)
	require.Equal(t, []vrfPeerAction{{instance: "red", addr: overlapAddr}}, reactor.removes)

	// 3. `update network instance red bgp config` writes strictly under `network instance red bgp`.
	t.Run("update bgp config writes under network instance red bgp", func(t *testing.T) {
		dir := t.TempDir()
		path := filepath.Join(dir, "ze-vrf.conf")
		vrfConf := savedConfig + `network {
	instance red {
		table 1001;
		bgp {
			router-id 10.1.0.1;
			session {
				asn { local 65100; }
			}
		}
	}
}
`
		require.NoError(t, os.WriteFile(path, []byte(vrfConf), 0o600))
		registerDaemonStoreContent(t, dir, path, vrfConf)

		redRunning := map[string]any{
			"peer-192.0.2.7": runtimePeerTree(),
		}
		saveReactor := &vrfMockReactor{
			mockReactor: &mockReactor{
				configTree: map[string]any{
					"bgp": map[string]any{"peer": map[string]any{"peer1": configuredPeerTree()}},
					"network": map[string]any{
						"instance": map[string]any{
							"red": map[string]any{
								"bgp": map[string]any{
									"peer": redRunning,
								},
							},
						},
					},
				},
			},
		}
		srv, srvErr := pluginserver.NewServer(&pluginserver.ServerConfig{ConfigPath: path}, saveReactor)
		require.NoError(t, srvErr)
		saveCtx := &plugindispatch.CommandContext{
			Server:          srv,
			Sender:          plugin.OperatorSender(),
			Instance:        "red",
			NetworkInstance: "red",
		}
		resp, saveErr := handleBgpPeerSave(saveCtx, command.ValidatedArgs{})
		require.NoError(t, saveErr)
		require.Equal(t, plugin.StatusDone, resp.Status)

		ed, edErr := cli.NewEditorWithStorage(statestore.Store(), path)
		require.NoError(t, edErr)
		defer func() { _ = ed.Close() }()

		redPeers := filePeerConfig(ed, "red")
		assert.Contains(t, redPeers, "peer-192.0.2.7", "red peer must be written under network instance red bgp")
		defPeers := filePeerConfig(ed, "")
		assert.Contains(t, defPeers, "peer1", "default peer1 must remain untouched")
		assert.NotContains(t, defPeers, "peer-192.0.2.7", "red peer must never leak into default bgp")
	})

	// 4. `update network instance red bgp peer <sel> prefix` writes draft under `network instance red bgp`.
	t.Run("update bgp peer prefix writes under network instance red bgp", func(t *testing.T) {
		dir := t.TempDir()
		path := filepath.Join(dir, "ze-vrf-prefix.conf")
		prefixConf := `system {
	peeringdb {
		url "https://www.peeringdb.com";
		source-address auto;
	}
}
bgp {
	router-id 1.2.3.4;
	peer def-peer {
		connection {
			remote { ip 192.0.2.1; }
			local { ip 127.0.0.1; accept false; }
		}
		session {
			asn { local 65000; remote 65001; }
			family { ipv4/unicast { prefix { maximum 100; } } }
		}
	}
}
network {
	instance red {
		table 1001;
		bgp {
			router-id 10.1.0.1;
			peer red-peer {
				connection {
					remote { ip 192.0.2.1; }
					local { ip 127.0.0.1; accept false; }
				}
				session {
					asn { local 65100; remote 65101; }
					family { ipv4/unicast { prefix { maximum 50; } } }
				}
			}
		}
	}
}
`
		require.NoError(t, os.WriteFile(path, []byte(prefixConf), 0o600))
		registerDaemonStoreContent(t, dir, path, prefixConf)

		origClient := newPrefixLookupClient
		newPrefixLookupClient = func(_, _ string) (prefixLookupClient, error) {
			return &fakePDBClient{
				results: map[uint32]peeringdb.PrefixCounts{
					65101: {IPv4: 500},
				},
			}, nil
		}
		t.Cleanup(func() { newPrefixLookupClient = origClient })

		srv, srvErr := pluginserver.NewServer(&pluginserver.ServerConfig{ConfigPath: path}, reactor)
		require.NoError(t, srvErr)
		prefixCtx := &plugindispatch.CommandContext{
			Server:          srv,
			Sender:          plugin.OperatorSender(),
			Peer:            "red-peer",
			Instance:        "red",
			NetworkInstance: "red",
		}
		resp, prefErr := handleBgpPeerPrefixUpdate(prefixCtx, command.ValidatedArgs{})
		require.NoError(t, prefErr)
		require.Equal(t, plugin.StatusDone, resp.Status)

		ed, edErr := cli.NewEditorWithStorage(statestore.Store(), path)
		require.NoError(t, edErr)
		defer func() { _ = ed.Close() }()
		require.True(t, ed.LoadDraft())

		redPeer := filePeerConfig(ed, "red")["red-peer"]
		require.NotNil(t, redPeer)
		redSession, _ := redPeer["session"].(map[string]any)
		redFam, _ := redSession["family"].(map[string]any)
		redV4, _ := redFam["ipv4/unicast"].(map[string]any)
		redPrefix, _ := redV4["prefix"].(map[string]any)
		assert.NotEqual(t, "50", redPrefix["maximum"], "red peer prefix maximum must be updated")

		defPeer := filePeerConfig(ed, "")["def-peer"]
		require.NotNil(t, defPeer)
		defSession, _ := defPeer["session"].(map[string]any)
		defFam, _ := defSession["family"].(map[string]any)
		defV4, _ := defFam["ipv4/unicast"].(map[string]any)
		defPrefix, _ := defV4["prefix"].(map[string]any)
		assert.Equal(t, "100", defPrefix["maximum"], "default peer prefix maximum must remain untouched")
	})

	// 5. Instance-form stream (`monitor network instance red bgp`): authorization
	// judges bare command while START/STOP accounting records full instance-form line.
	t.Run("monitor stream auth judges bare line and accounting records instance line", func(t *testing.T) {
		const fullLine = "monitor network instance red bgp"
		streamLine, parseErr := d.ReadStreamLine(fullLine, command.StreamRenderingEngine)
		require.NoError(t, parseErr)
		assert.Equal(t, "red", streamLine.Instance())
		assert.Equal(t, fullLine, streamLine.Text())

		handler, validated, lookupErr := plugindispatch.GetStreamingHandlerRendered(&streamLine)
		require.NoError(t, lookupErr)
		require.NotNil(t, handler)
		assert.Equal(t, "red", validated.Instance())

		store := authz.NewStore()
		store.AddProfile(authz.Profile{
			Name: "bgp-monitor",
			Run: authz.Section{
				Default: authz.Deny,
				Entries: []authz.Entry{
					{Number: 10, Action: authz.Allow, Match: "monitor bgp"},
				},
			},
		})
		store.AssignProfiles("alice", []string{"bgp-monitor"})

		authCtx := &plugindispatch.CommandContext{
			Server:     ctx.Server,
			Sender:     plugin.OperatorSender(),
			Username:   "alice",
			RemoteAddr: "127.0.0.1:4242",
			Authorizer: authz.StoreAuthorizer{Store: store},
		}
		accountant := &recordingAccountant{}
		d.SetAccountingHook(accountant)
		t.Cleanup(func() { d.SetAccountingHook(nil) })

		endAccounting := d.BeginAccounting(authCtx, streamLine.Text())
		allowed := d.IsAuthorized(authCtx, fullLine, true)
		endAccounting()

		assert.True(t, allowed, "authorization must allow instance-form stream via bare command `monitor bgp`")
		assert.Equal(t, []string{fullLine}, accountant.starts, "START accounting must record full instance-form line")
		assert.Equal(t, []string{fullLine}, accountant.stops, "STOP accounting must record full instance-form line")
	})
}

// TestPrintedCommandNamesInstance proves every printed fix command includes
// `network instance <name>` whenever the command ran in a named instance, and
// stays bare for the default instance (AC-22).
//
// VALIDATES: AC-22.
// PREVENTS: operator fix hints dropping `network instance <name>` and pointing
// back at the default routing table.
func TestPrintedCommandNamesInstance(t *testing.T) {
	restoreInstances := command.ReplaceNetworkInstancesForTest(func() []command.NetworkInstance {
		return []command.NetworkInstance{
			{Name: "default", TableID: 254},
			{Name: "red", TableID: 1001},
		}
	})
	t.Cleanup(restoreInstances)

	overlapAddr := netip.MustParseAddr("192.0.2.1")
	reactor := &vrfMockReactor{
		mockReactor: &mockReactor{
			peers: []plugin.PeerInfo{{
				Address:            overlapAddr,
				Name:               "def-peer",
				PeerAS:             rpc.RemoteASOf(65001),
				ConfiguredFamilies: []family.Family{family.IPv4Unicast},
				State:              plugin.PeerStateEstablished,
			}},
		},
		peersByInstance: map[string][]plugin.PeerInfo{
			"": {{
				Address:            overlapAddr,
				Name:               "def-peer",
				PeerAS:             rpc.RemoteASOf(65001),
				ConfiguredFamilies: []family.Family{family.IPv4Unicast},
				State:              plugin.PeerStateEstablished,
			}},
			"red": {{
				Address:            overlapAddr,
				Name:               "red-peer",
				NetworkInstance:    "red",
				PeerAS:             rpc.RemoteASOf(65101),
				ConfiguredFamilies: []family.Family{family.IPv4Unicast},
				State:              plugin.PeerStateEstablished,
			}},
		},
	}

	assertFix := func(t *testing.T, label, defaultText, redText, wantSubstr string) {
		t.Helper()
		assert.NotContains(t, defaultText, "network instance", "%s default must stay bare", label)
		assert.Contains(t, redText, "network instance red", "%s red must include network instance red", label)
		if wantSubstr != "" {
			assert.Contains(t, redText, wantSubstr, "%s red must include %q", label, wantSubstr)
		}
	}

	// 1. Unmatched peer selector on `show bgp peer`.
	_, defSelErr := unmatchedSelectorResponse("ghost", []knownPeer{{name: "def-peer", address: overlapAddr}}, "")
	_, redSelErr := unmatchedSelectorResponse("ghost", []knownPeer{{name: "red-peer", address: overlapAddr}}, "red")
	require.Error(t, defSelErr)
	require.Error(t, redSelErr)
	defSelFault, ok := errors.AsType[*opererr.Error](defSelErr)
	require.True(t, ok)
	redSelFault, ok := errors.AsType[*opererr.Error](redSelErr)
	require.True(t, ok)
	assertFix(t, "unmatchedSelectorResponse", defSelFault.Fix(), redSelFault.Fix(), "show network instance red bgp peer")

	// 2. Invalid Cease subcode on `request peer teardown`.
	_, defTeardownErr := invalidCeaseSubcodeRefusal("192.0.2.1", "999", "")
	_, redTeardownErr := invalidCeaseSubcodeRefusal("192.0.2.1", "999", "red")
	defTdFault, ok := errors.AsType[*opererr.Error](defTeardownErr)
	require.True(t, ok)
	redTdFault, ok := errors.AsType[*opererr.Error](redTeardownErr)
	require.True(t, ok)
	assertFix(t, "invalidCeaseSubcodeRefusal", defTdFault.Fix(), redTdFault.Fix(), "request network instance red peer 192.0.2.1 teardown 2")

	// 3. Missing local-address on `create bgp peer`.
	_, defCreateErr := parsePeerCreateSpec("192.0.2.9", []string{"192.0.2.9", "asn", "65109"}, "")
	_, redCreateErr := parsePeerCreateSpec("192.0.2.9", []string{"192.0.2.9", "asn", "65109"}, "red")
	defCrFault, ok := errors.AsType[*opererr.Error](defCreateErr)
	require.True(t, ok)
	redCrFault, ok := errors.AsType[*opererr.Error](redCreateErr)
	require.True(t, ok)
	assertFix(t, "parsePeerCreateSpec missing local-address", defCrFault.Fix(), redCrFault.Fix(), "create network instance red bgp peer 192.0.2.9")

	// 4. Invalid `| get` path on `show bgp`.
	ctx := newDispatchContext(reactor)
	d := ctx.Server.Dispatcher()
	defGetResp, _ := d.Dispatch(ctx, "show bgp | get nonexistent")
	redGetResp, _ := d.Dispatch(ctx, "show network instance red bgp | get nonexistent")
	require.NotNil(t, defGetResp)
	require.NotNil(t, redGetResp)
	assertFix(t, "show bgp | get", defGetResp.Error, redGetResp.Error, "show network instance red bgp | get")

	// 5. Invalid `request peer notify` usage.
	defNotifyResp, _ := notifyUsageRefusal("no code was given", "")
	redNotifyResp, _ := notifyUsageRefusal("no code was given", "red")
	assertFix(t, "notifyUsageRefusal", defNotifyResp.Error, redNotifyResp.Error, "request network instance red peer <selector> notify")

	// 6. Missing group on `request bgp reset peer-group hard`.
	resetCmd := &resetCommand{path: resetPath + " peer-group hard", scope: resetGroup, directions: []resetDirection{resetHard}}
	_, defResetFault := resetCmd.selection(command.ValidatedArgs{}, "")
	_, redResetFault := resetCmd.selection(command.ValidatedArgs{}, "red")
	require.NotNil(t, defResetFault)
	require.NotNil(t, redResetFault)
	assertFix(t, "reset peer-group hard", defResetFault.Fix(), redResetFault.Fix(), "ze request network instance red bgp reset peer-group hard")

	// 7. Missing selector on `clear bgp rib advertised`.
	defClearResp, _ := handleRibClearAdvertised(&plugindispatch.CommandContext{Server: ctx.Server, Sender: plugin.OperatorSender()}, command.ValidatedArgs{})
	redClearResp, _ := handleRibClearAdvertised(&plugindispatch.CommandContext{Server: ctx.Server, Sender: plugin.OperatorSender(), Instance: "red"}, command.ValidatedArgs{})
	require.NotNil(t, defClearResp)
	require.NotNil(t, redClearResp)
	assertFix(t, "clear bgp rib advertised", defClearResp.Error, redClearResp.Error, "clear network instance red bgp rib advertised")

	// Verify `show bgp | json` in red parses cleanly as JSON.
	rawResp, err := d.Dispatch(ctx, "show network instance red bgp | json")
	require.NoError(t, err)
	raw, ok := rawResp.Data.(plugin.RawJSON)
	require.True(t, ok)
	var overview struct {
		Peers []map[string]any `json:"peers"`
	}
	require.NoError(t, json.Unmarshal([]byte(raw), &overview))
	require.Len(t, overview.Peers, 1)
	assert.Equal(t, "red-peer", overview.Peers[0]["name"])
}
