// Design: docs/architecture/update-building.md — instance-scoped graceful shutdown drain
// Design: docs/architecture/config/apply-ordering.md — per-VRF dynamic add/remove/rebind operations
// RFC: standards/rfc/short/rfc8326.md — Graceful BGP Session Shutdown (Section 4)
// RFC: standards/rfc/short/rfc4486.md — Subcodes for BGP Cease Notification Message (Sections 4, 4.1)
// Related: drain.go — RunInstanceDrain, InstanceDrainScope, loadSessionDrainScope, clearInstanceDrainScope
// Related: instance.go — ConfigureInstance, RemoveInstance, SetDynamicGroupsInInstance
// Related: operation.go — ensureInstanceForOperation, removeInstanceForOperation
// Related: reactor_dynamic.go — installDynamicGroupsInInstanceLocked, stopUnclaimedListenersInInstanceLocked

package reactor

import (
	"context"
	"encoding/json"
	"net/netip"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/core/bgp/configop"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/bgp/msgtype"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

func vrfLifecycleExtractNotifications(t *testing.T, raw []byte) []struct {
	code    uint8
	subcode uint8
} {
	t.Helper()
	var notes []struct {
		code    uint8
		subcode uint8
	}
	off := 0
	for off < len(raw) {
		require.LessOrEqual(t, off+message.HeaderLen, len(raw), "truncated BGP header")
		msgLen := int(raw[off+16])<<8 | int(raw[off+17])
		require.GreaterOrEqual(t, msgLen, message.HeaderLen)
		require.LessOrEqual(t, off+msgLen, len(raw), "truncated BGP message")
		if raw[off+18] == byte(msgtype.TypeNOTIFICATION) {
			require.GreaterOrEqual(t, msgLen, message.HeaderLen+2, "truncated NOTIFICATION")
			notes = append(notes, struct {
				code    uint8
				subcode uint8
			}{
				code:    raw[off+message.HeaderLen],
				subcode: raw[off+message.HeaderLen+1],
			})
		}
		off += msgLen
	}
	return notes
}

// TestBGPLiveInstanceAddDrainRemove exercises Phase 3a dynamic BGP instance
// lifecycle on Reactor: live AddPeer/ReconcilePeers instance creation without
// ErrInstanceNotFound, scoped RunInstanceDrain isolating default and surviving
// VRFs, Cease Admin Shutdown (RFC 4486 subcode 2) vs Peer De-configured
// (subcode 3), journaled ReconcilePeers removal/rollback, same-name recreation,
// and dynamic-group/listener cleanup.
//
// VALIDATES: spec-vrf-5-dynamic.md Phase 3a, RFC 8326 Section 4, RFC 4486
// PREVENTS: ErrInstanceNotFound on live VRF add, whole-daemon drain spillover, wrong Cease subcodes, and leaked dynamic listeners/peers.
func TestBGPLiveInstanceAddDrainRemove(t *testing.T) {
	ctxID, err := bgpctx.Registry.Register(bgpctx.EncodingContextForASN4(true))
	require.NoError(t, err)

	r := New(&Config{
		LocalAS:            65000,
		RouterID:           0x0a000001,
		DrainOnShutdownSec: 5,
	})
	bus := &operationEventBus{}
	r.SetEventBus(bus)

	// 1. Seed default and surviving VRF "red" with established test sessions.
	defSettings := NewPeerSettings(mustParseAddr("192.0.2.10"), 65000, 65001, 0)
	defSettings.Name = "def-peer"
	defSettings.LocalAddress = mustParseAddr("192.0.2.1")
	defPeer, defSess, defConn := drainTestEstablishedPeer(t, r, defSettings, ctxID)
	r.mu.Lock()
	r.peers[defSettings.PeerKey()] = defPeer
	r.publishPeersLocked()
	r.mu.Unlock()

	require.NoError(t, r.ConfigureInstance("red", 1001, "red", []string{"eth1"}, &Config{LocalAS: 65100, RouterID: 0xc0000201}))
	redSettings := NewPeerSettings(mustParseAddr("192.0.2.20"), 65100, 65101, 0)
	redSettings.Name = "red-peer"
	redSettings.NetworkInstance = "red"
	redSettings.LocalAddress = mustParseAddr("192.0.2.2")
	redPeer, redSess, redConn := drainTestEstablishedPeer(t, r, redSettings, ctxID)
	r.mu.Lock()
	r.instances["red"].peers[redSettings.PeerKey()] = redPeer
	r.publishPeersLocked()
	r.mu.Unlock()

	// 2. Dynamically add VRF "blue" via AddPeer + ReconcilePeers carrying Params.Spec
	// (no pre-existing r.instances["blue"] entry — must NOT fail ErrInstanceNotFound).
	jAdd := sdk.NewJournal()
	blueSpec, err := json.Marshal(operationInstancePlacement{
		Table:      1002,
		Interfaces: []string{"vrf-blue0"},
	})
	require.NoError(t, err)
	bluePeerRaw, err := json.Marshal(map[string]any{
		"connection": map[string]any{
			"remote": map[string]any{"ip": "192.0.2.30"},
			"local":  map[string]any{"ip": "192.0.2.3"},
		},
		"session": map[string]any{
			"asn": map[string]any{"local": "65200", "remote": "65201"},
		},
	})
	require.NoError(t, err)
	addBlueOp := &rpc.ConfigOperation{
		ID:              "blue:bgp-add-peer-p1",
		Root:            "network-instances/network-instance/bgp",
		Owner:           "bgp",
		Type:            configop.AddPeer,
		NetworkInstance: "blue",
		Target:          rpc.ResourceRef{Kind: rpc.ResourcePeer, Peer: "p1", NetworkInstance: "blue"},
		Params:          rpc.ConfigOperationParams{Peer: "p1", Config: bluePeerRaw, Spec: blueSpec},
	}
	_, err = r.ApplyConfigOperation(addBlueOp, jAdd)
	require.NoError(t, err, "live AddPeer for a new VRF carrying placement spec must succeed without ErrInstanceNotFound")
	require.Len(t, r.PeersInInstance("blue"), 1)

	blueReconcileTree, err := json.Marshal(map[string]any{
		"router-id": "192.0.2.3",
		"session":   map[string]any{"asn": map[string]any{"local": "65200"}},
		"peer": map[string]any{
			"p1": map[string]any{
				"connection": map[string]any{
					"remote": map[string]any{"ip": "192.0.2.30"},
					"local":  map[string]any{"ip": "192.0.2.3"},
				},
				"session": map[string]any{
					"asn": map[string]any{"local": "65200", "remote": "65201"},
				},
			},
		},
	})
	require.NoError(t, err)
	reconcileAddOp := &rpc.ConfigOperation{
		ID:              "blue:bgp-reconcile-peers",
		Root:            "network-instances/network-instance/bgp",
		Owner:           "bgp",
		Type:            configop.ReconcilePeers,
		NetworkInstance: "blue",
		Target:          rpc.ResourceRef{Kind: rpc.ResourcePeer, NetworkInstance: "blue"},
		Params:          rpc.ConfigOperationParams{Config: blueReconcileTree, Spec: blueSpec},
	}
	require.NoError(t, r.VerifyConfigOperation("tx-add-blue", reconcileAddOp))
	_, err = r.ApplyConfigOperation(reconcileAddOp, jAdd)
	require.NoError(t, err)
	jAdd.Discard()

	r.mu.RLock()
	blueIC := r.instances["blue"]
	require.NotNil(t, blueIC)
	assert.Equal(t, uint32(1002), blueIC.TableID)
	assert.Equal(t, []string{"vrf-blue0"}, blueIC.MemberIfaces)
	r.mu.RUnlock()

	// Replace blue's running peer with an established test session so we can inspect
	// wire UPDATE graceful-shutdown communities and wire Cease NOTIFICATION subcodes.
	require.NoError(t, r.RemovePeerInInstance("blue", mustParseAddr("192.0.2.30")))
	blueSettings := NewPeerSettings(mustParseAddr("192.0.2.30"), 65200, 65201, 0)
	blueSettings.Name = "p1"
	blueSettings.NetworkInstance = "blue"
	blueSettings.LocalAddress = mustParseAddr("192.0.2.3")
	bluePeer, blueSess, blueConn := drainTestEstablishedPeer(t, r, blueSettings, ctxID)
	r.mu.Lock()
	r.instances["blue"].peers[blueSettings.PeerKey()] = bluePeer
	r.publishPeersLocked()
	r.mu.Unlock()

	// 3. Instance-scoped drain targets ONLY "blue"; "missing" is ignored cleanly;
	// default and "red" stay completely undrained.
	err = r.RunInstanceDrain(t.Context(), []string{"blue", "missing"}, 1, 5*time.Millisecond, time.Now().Add(time.Second))
	require.NoError(t, err)
	assert.False(t, r.DrainScope().Router, "whole-router drain scope must stay off")
	assert.False(t, r.InstanceDrainScope("red").Router, "surviving VRF must stay undrained")
	assert.True(t, r.InstanceDrainScope("blue").Router, "removed VRF must enter drain scope")
	assert.True(t, blueSess.loadDrainScope().Router)
	assert.False(t, defSess.loadDrainScope().Router)
	assert.False(t, redSess.loadDrainScope().Router)

	body := drainTestIPv4Body(nil, drainTestAttrBlock(nil, nil), []byte{24, 198, 51, 9})
	defConn.reset()
	redConn.reset()
	blueConn.reset()
	require.NoError(t, drainTestWriteWithItem(t, defSess, &fwdItem{peer: defPeer, session: defSess, originated: true}, nil, body))
	require.NoError(t, drainTestWriteWithItem(t, redSess, &fwdItem{peer: redPeer, session: redSess, originated: true}, nil, body))
	require.NoError(t, drainTestWriteWithItem(t, blueSess, &fwdItem{peer: bluePeer, session: blueSess, originated: true}, nil, body))

	defBodies := drainTestParseFrames(t, defConn.written())
	redBodies := drainTestParseFrames(t, redConn.written())
	blueBodies := drainTestParseFrames(t, blueConn.written())
	require.Len(t, defBodies, 1)
	require.Len(t, redBodies, 1)
	require.Len(t, blueBodies, 1)
	assert.Zero(t, drainTestCountGShut(t, defBodies[0]), "default must NOT receive GRACEFUL_SHUTDOWN")
	assert.Zero(t, drainTestCountGShut(t, redBodies[0]), "surviving VRF must NOT receive GRACEFUL_SHUTDOWN")
	assert.Equal(t, 1, drainTestCountGShut(t, blueBodies[0]), "draining VRF must receive GRACEFUL_SHUTDOWN")

	// Canceled parent context (whole-daemon stop preemption) stops RunInstanceDrain early.
	cancelCtx, cancel := context.WithCancel(t.Context())
	cancel()
	err = r.RunInstanceDrain(cancelCtx, []string{"blue"}, 2, time.Second, time.Now().Add(time.Second))
	require.ErrorIs(t, err, context.Canceled)

	// 4. Removing drained VRF via ReconcilePeers("{}") sends NotifyCeaseAdminShutdown (2),
	// clears r.instances["blue"] and drain scope, and rolls back cleanly on j.Rollback().
	blueConn.reset()
	jRmBlue := sdk.NewJournal()
	rmBlueOp := &rpc.ConfigOperation{
		ID:              "blue:bgp-reconcile-peers",
		Root:            "network-instances/network-instance/bgp",
		Owner:           "bgp",
		Verb:            rpc.VerbDestroy,
		Type:            configop.ReconcilePeers,
		NetworkInstance: "blue",
		Target:          rpc.ResourceRef{Kind: rpc.ResourcePeer, NetworkInstance: "blue"},
		Params:          rpc.ConfigOperationParams{Config: json.RawMessage(`{}`)},
	}
	require.NoError(t, r.VerifyConfigOperation("tx-rm-blue", rmBlueOp))
	_, err = r.ApplyConfigOperation(rmBlueOp, jRmBlue)
	require.NoError(t, err)

	notesBlue := vrfLifecycleExtractNotifications(t, blueConn.written())
	require.NotEmpty(t, notesBlue)
	assert.Equal(t, uint8(message.NotifyCease), notesBlue[len(notesBlue)-1].code)
	assert.Equal(t, message.NotifyCeaseAdminShutdown, notesBlue[len(notesBlue)-1].subcode,
		"drained instance teardown must send Cease Administrative Shutdown (RFC 4486 subcode 2)")
	assert.Empty(t, r.PeersInInstance("blue"))
	assert.False(t, r.isInstanceDraining("blue"), "RemoveInstance must clear per-instance drain scope")

	// Rollback restores blue; re-apply commits permanent removal.
	require.Empty(t, jRmBlue.Rollback())
	assert.Len(t, r.PeersInInstance("blue"), 1)
	jCommitRm := sdk.NewJournal()
	_, err = r.ApplyConfigOperation(rmBlueOp, jCommitRm)
	require.NoError(t, err)
	jCommitRm.Discard()
	r.mu.RLock()
	_, bluePresent := r.instances["blue"]
	r.mu.RUnlock()
	assert.False(t, bluePresent)

	// Undrained VRF removal sends NotifyCeasePeerDeconfigured (3).
	redConn.reset()
	require.NoError(t, r.RemoveInstance("red"))
	notesRed := vrfLifecycleExtractNotifications(t, redConn.written())
	require.NotEmpty(t, notesRed)
	assert.Equal(t, uint8(message.NotifyCease), notesRed[len(notesRed)-1].code)
	assert.Equal(t, message.NotifyCeasePeerDeconfigured, notesRed[len(notesRed)-1].subcode,
		"undrained instance teardown must send Cease Peer De-configured (RFC 4486 subcode 3)")

	// 5. Recreating the same instance name and table-id starts undrained, and removing
	// a dynamic group closes its unclaimed listener cleanly.
	jRecreate := sdk.NewJournal()
	_, err = r.ApplyConfigOperation(addBlueOp, jRecreate)
	require.NoError(t, err)
	jRecreate.Discard()
	assert.False(t, r.isInstanceDraining("blue"), "recreated instance must start undrained")

	listener := NewListener("127.0.0.1:0")
	require.NoError(t, listener.Start())
	t.Cleanup(listener.Stop)
	boundAddr := listener.Addr()
	require.NotNil(t, boundAddr)
	lkey := boundAddr.String()
	listenPort, err := listenerPortFromKeyOrAddr(lkey, listener)
	require.NoError(t, err)
	require.Positive(t, listenPort)

	r.mu.Lock()
	r.running = true
	r.config.Port = listenPort
	r.instances["blue"].Port = listenPort
	r.instances["blue"].listeners[lkey] = listener
	r.mu.Unlock()

	dg := &DynamicGroupConfig{
		GroupName: "dyn-blue",
		Ranges:    []netip.Prefix{netip.MustParsePrefix("192.0.2.0/24")},
		Settings: &PeerSettings{
			NetworkInstance: "blue",
			IsDynamic:       true,
			GroupName:       "dyn-blue",
			LocalAddress:    mustParseAddr("127.0.0.1"),
			LocalPort:       uint16(listenPort),
			Connection:      ConnectionPassive,
		},
	}
	r.SetDynamicGroupsInInstance("blue", []*DynamicGroupConfig{dg})
	r.mu.RLock()
	_, stillListening := r.instances["blue"].listeners[lkey]
	r.mu.RUnlock()
	assert.True(t, stillListening, "claimed dynamic listener must remain open while group exists")

	// Clear dynamic groups -> listener loses all claimants and must close.
	r.SetDynamicGroupsInInstance("blue", nil)
	r.mu.RLock()
	_, clearedListening := r.instances["blue"].listeners[lkey]
	r.mu.RUnlock()
	assert.False(t, clearedListening, "removing dynamic group must close unclaimed dynamic listener")
}

// TestTreeInstancePlacementAndResolveFallback verifies treeInstancePlacement
// and resolveOperationInstancePlacement fallback across table numeric forms,
// bounds checks, and interface leaf-list encodings.
//
// VALIDATES: spec-vrf-5-dynamic.
func TestTreeInstancePlacementAndResolveFallback(t *testing.T) {
	makeTree := func(table any, ifaces any) map[string]any {
		fields := map[string]any{}
		if table != nil {
			fields["table"] = table
		}
		if ifaces != nil {
			fields["interface"] = ifaces
		}
		return map[string]any{
			"network": map[string]any{
				"instance": map[string]any{
					"red": fields,
				},
			},
		}
	}

	cases := []struct {
		name       string
		tree       map[string]any
		inst       string
		wantOK     bool
		wantTable  uint32
		wantIfaces []string
	}{
		{
			name:       "string_table_single_interface",
			tree:       makeTree("1001", "eth0"),
			inst:       "red",
			wantOK:     true,
			wantTable:  1001,
			wantIfaces: []string{"eth0"},
		},
		{
			name:       "float64_table_string_slice_interfaces",
			tree:       makeTree(float64(1002), []string{"eth0", "eth1"}),
			inst:       "red",
			wantOK:     true,
			wantTable:  1002,
			wantIfaces: []string{"eth0", "eth1"},
		},
		{
			name:       "int_table_any_slice_interfaces",
			tree:       makeTree(int(1003), []any{"eth2", "eth3"}),
			inst:       "red",
			wantOK:     true,
			wantTable:  1003,
			wantIfaces: []string{"eth2", "eth3"},
		},
		{
			name:       "uint32_table_no_interfaces",
			tree:       makeTree(uint32(1004), nil),
			inst:       "red",
			wantOK:     true,
			wantTable:  1004,
			wantIfaces: nil,
		},
		{
			name:      "zero_string_table",
			tree:      makeTree("0", nil),
			inst:      "red",
			wantOK:    false,
			wantTable: 0,
		},
		{
			name:      "negative_string_table",
			tree:      makeTree("-5", nil),
			inst:      "red",
			wantOK:    false,
			wantTable: 0,
		},
		{
			name:      "non_numeric_string_table",
			tree:      makeTree("abc", nil),
			inst:      "red",
			wantOK:    false,
			wantTable: 0,
		},
		{
			name:      "overflow_string_table",
			tree:      makeTree("4294967296", nil),
			inst:      "red",
			wantOK:    false,
			wantTable: 0,
		},
		{
			name:      "fractional_float64_table",
			tree:      makeTree(float64(1001.5), nil),
			inst:      "red",
			wantOK:    false,
			wantTable: 0,
		},
		{
			name:      "negative_float64_table",
			tree:      makeTree(float64(-1), nil),
			inst:      "red",
			wantOK:    false,
			wantTable: 0,
		},
		{
			name:      "overflow_float64_table",
			tree:      makeTree(float64(1<<32), nil),
			inst:      "red",
			wantOK:    false,
			wantTable: 0,
		},
		{
			name:      "zero_int_table",
			tree:      makeTree(int(0), nil),
			inst:      "red",
			wantOK:    false,
			wantTable: 0,
		},
		{
			name:      "negative_int_table",
			tree:      makeTree(int(-7), nil),
			inst:      "red",
			wantOK:    false,
			wantTable: 0,
		},
		{
			name:      "zero_uint32_table",
			tree:      makeTree(uint32(0), nil),
			inst:      "red",
			wantOK:    false,
			wantTable: 0,
		},
		{
			name:   "unknown_instance",
			tree:   makeTree("1001", "eth0"),
			inst:   "blue",
			wantOK: false,
		},
		{
			name:   "empty_tree",
			tree:   nil,
			inst:   "red",
			wantOK: false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := treeInstancePlacement(tc.tree, tc.inst)
			assert.Equal(t, tc.wantOK, ok)
			assert.Equal(t, tc.wantTable, got.Table)
			assert.Equal(t, tc.wantIfaces, got.Interfaces)
		})
	}

	r := New(&Config{Port: 179})
	adapter := &reactorAPIAdapter{r: r}

	t.Run("resolve_fallback_single_and_multi_interfaces", func(t *testing.T) {
		r.operationCandidate.mu.Lock()
		r.operationCandidate.treeMap = makeTree("1001", []any{"eth0", "eth1"})
		r.operationCandidate.mu.Unlock()

		got, hasSpec, err := adapter.resolveOperationInstancePlacement("red", &rpc.ConfigOperation{Type: configop.AddPeer})
		require.NoError(t, err)
		assert.True(t, hasSpec)
		assert.Equal(t, uint32(1001), got.Table)
		assert.Equal(t, []string{"eth0", "eth1"}, got.Interfaces)

		r.operationCandidate.mu.Lock()
		r.operationCandidate.treeMap = makeTree(float64(1005), "eth9")
		r.operationCandidate.mu.Unlock()

		gotSingle, hasSpecSingle, err := adapter.resolveOperationInstancePlacement("red", nil)
		require.NoError(t, err)
		assert.True(t, hasSpecSingle)
		assert.Equal(t, uint32(1005), gotSingle.Table)
		assert.Equal(t, []string{"eth9"}, gotSingle.Interfaces)

		r.operationCandidate.mu.Lock()
		r.operationCandidate.treeMap = makeTree(int(1006), []string{"eth4", "eth5"})
		r.operationCandidate.mu.Unlock()

		partialSpec, err := json.Marshal(operationInstancePlacement{Interfaces: []string{"eth7"}})
		require.NoError(t, err)
		gotPartial, hasPartial, err := adapter.resolveOperationInstancePlacement("red", &rpc.ConfigOperation{
			Type:   configop.AddPeer,
			Params: rpc.ConfigOperationParams{Spec: partialSpec},
		})
		require.NoError(t, err)
		assert.True(t, hasPartial)
		assert.Equal(t, uint32(1006), gotPartial.Table)
		assert.Equal(t, []string{"eth7"}, gotPartial.Interfaces)

		explicitSpec, err := json.Marshal(operationInstancePlacement{Table: 1099, Interfaces: []string{"eth8"}})
		require.NoError(t, err)
		gotExplicit, hasExplicit, err := adapter.resolveOperationInstancePlacement("red", &rpc.ConfigOperation{
			Type:   configop.AddPeer,
			Params: rpc.ConfigOperationParams{Spec: explicitSpec},
		})
		require.NoError(t, err)
		assert.True(t, hasExplicit)
		assert.Equal(t, uint32(1099), gotExplicit.Table)
		assert.Equal(t, []string{"eth8"}, gotExplicit.Interfaces)
	})
}
