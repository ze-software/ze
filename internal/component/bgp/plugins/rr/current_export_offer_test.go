// Design: docs/architecture/api/process-protocol.md -- current export-offer handler for bgp-rr.
// Related: stored_admission.go -- handleCurrentExportOffer and membership revalidation.
// Related: rr.go -- routeReflectorRegistration and OnCurrentExportOffer wiring.
package rr

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"net"
	"net/netip"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/format"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/bgp/msgtype"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/bgp/sourcepolicy"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

func rrOfferTestInput(dest string, destOwner, destSession uint64, fam family.Family, keyNLRI []byte) rpc.CurrentExportOfferInput {
	return rpc.CurrentExportOfferInput{
		Destination:        dest,
		DestinationOwner:   destOwner,
		DestinationSession: destSession,
		TxID:               15,
		Cut:                9,
		Family:             fam.String(),
		KeyNLRI:            bytes.Clone(keyNLRI),
		StaleLevel:         0,
		DeadlineMS:         time.Now().Add(5 * time.Second).UnixMilli(),
	}
}

func rrOfferAddPathKey(pathID uint32, bare []byte) []byte {
	out := make([]byte, 4+len(bare))
	binary.BigEndian.PutUint32(out[:4], pathID)
	copy(out[4:], bare)
	return out
}

func rrOfferReplayPageJSON(t *testing.T, routes ...rpc.StoredRoute) json.RawMessage {
	t.Helper()
	raw, err := json.Marshal(ribevents.ReplayPage{Routes: routes})
	require.NoError(t, err)
	return raw
}

func newRRTestOfferFixture(t *testing.T) (*routeReflector, peerIdentity, peerIdentity, rpc.StoredRoute) {
	t.Helper()
	srcID, err := newPeerIdentity("192.0.2.1", 101, 1001)
	require.NoError(t, err)
	destID, err := newPeerIdentity("192.0.2.2", 102, 1002)
	require.NoError(t, err)

	rr := &routeReflector{
		peers:       make(map[peerIdentity]*peerState),
		withdrawals: make(map[string]map[withdrawalKey]withdrawalInfo),
	}
	rr.peers[srcID] = &peerState{
		Address:            srcID.address.String(),
		Identity:           srcID,
		Up:                 true,
		Internal:           true,
		RRClient:           true,
		Leased:             true,
		SourceReceipt:      901,
		DestinationSession: 501,
		inventoryRevision:  1,
		processedMsgID:     401,
		Families:           map[family.Family]bool{family.IPv4Unicast: true},
	}
	rr.peers[destID] = &peerState{
		Address:            destID.address.String(),
		Identity:           destID,
		Up:                 true,
		Internal:           true,
		RRClient:           true,
		DestinationSession: 502,
		ReplayGen:          1,
		Families:           map[family.Family]bool{family.IPv4Unicast: true},
	}

	route := rpc.StoredRoute{
		SourcePeer:         srcID.address.String(),
		SourceOwner:        srcID.owner,
		SourceConnectionID: srcID.connection,
		SourceReceipt:      901,
		SourcePolicyEpoch:  3,
		MsgID:              401,
		Family:             family.IPv4Unicast.String(),
		NLRI:               []byte{0x18, 0xc6, 0x33, 0x64},
		NLRIFraming:        rpc.NLRIFramingPrefixOnly,
		Attr:               []byte{0x40, 0x01, 0x01, 0x00, 0x40, 0x02, 0x00, 0x40, 0x03, 0x04, 0xc0, 0x00, 0x02, 0x01},
		NextHop:            []byte{0xc0, 0x00, 0x02, 0x01},
	}
	raw := bytes.Clone(route.NLRI)
	info := withdrawalInfo{
		Family:            family.IPv4Unicast,
		PathID:            0,
		AddPath:           false,
		SourceOwner:       srcID.owner,
		ConnectionID:      srcID.connection,
		SourceReceipt:     901,
		MsgID:             401,
		SourcePolicyEpoch: 3,
	}
	record, err := nativeInventory(info, raw, false)
	require.NoError(t, err)
	rr.putWithdrawalLocked(srcID.address.String(), record.key, record.info)
	return rr, srcID, destID, route
}

// TestRRCurrentExportOfferDeclarationPurityAndParity verifies that compiled
// registration and Stage 1 sdk.Registration agree and stay pure in declare mode.
//
// VALIDATES: routeReflectorRegistration declares CurrentExportOffer=true with
// no workers started, and its commands, claims, dissemination, sends, receives,
// and dependencies match registry.Lookup("bgp-rr").
// PREVENTS: Stage 1 omitting current-export-offer or spawning goroutines during
// pure declaration construction.
func TestRRCurrentExportOfferDeclarationPurityAndParity(t *testing.T) {
	before := runtime.NumGoroutine()
	stage1 := routeReflectorRegistration()
	after := runtime.NumGoroutine()

	require.True(t, stage1.CurrentExportOffer, "Stage 1 routeReflectorRegistration must declare CurrentExportOffer")
	require.Equal(t, before, after, "pure Stage 1 declaration must not start goroutines")

	compiled := registry.Lookup(rrOfferPluginName)
	require.NotNil(t, compiled, "bgp-rr must be registered in compiled registry")
	require.Equal(t, compiled.Commands, stage1.Commands)
	require.Equal(t, compiled.Claims, stage1.Claims)
	require.Equal(t, compiled.Dissemination, stage1.Dissemination)
	require.Equal(t, compiled.Sends, stage1.Sends)
	require.Equal(t, compiled.Receives, stage1.Receives)
	require.Equal(t, compiled.Dependencies, stage1.Dependencies)
}

// TestRRCurrentExportOfferDirectAndFramedTransports runs the real
// runRouteReflector over both DirectBridge and framed MuxConn transports
// through five-stage startup, delivers peer-up and UPDATE events, and invokes
// CurrentExportOffer.
//
// VALIDATES: Stage 1 advertises current-export-offer=true, winning reflector
// answers offered with real source receipt and issuance on both transports, and
// zero physical writes are issued by the callback.
// PREVENTS: transport divergence or physical writes inside current-export-offer.
func TestRRCurrentExportOfferDirectAndFramedTransports(t *testing.T) {
	for _, tc := range []struct {
		name   string
		bridge bool
	}{
		{name: "direct_bridge", bridge: true},
		{name: "framed_rpc", bridge: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()

			pluginEnd, engineEnd := net.Pipe()
			mux := rpc.NewMuxConn(rpc.NewConn(engineEnd, engineEnd))
			var bridge *rpc.DirectBridge
			conn := pluginEnd

			srcPeer := plugin.PeerInfo{
				Address: netip.MustParseAddr("192.0.2.1"), PeerAS: rpc.RemoteASOf(65001),
				PeerOwner: 301, ConnectionID: 31, SessionGeneration: 3031, DestinationSession: 431,
				IsIBGP: true, RouteReflectorClient: true,
			}
			destPeer := plugin.PeerInfo{
				Address: netip.MustParseAddr("192.0.2.2"), PeerAS: rpc.RemoteASOf(65001),
				PeerOwner: 302, ConnectionID: 32, SessionGeneration: 3032, DestinationSession: 432,
				IsIBGP: true, RouteReflectorClient: true,
			}
			const sourceReceipt uint64 = 9007199254740994
			const msgID uint64 = 91
			const policyEpoch uint64 = 5
			rawNLRI := []byte{24, 198, 51, 100}
			attrs := []byte{0x40, 1, 1, 0, 0x40, 2, 0, 0x40, 3, 4, 192, 0, 2, 1}
			stored := rpc.StoredRoute{
				SourcePeer:         srcPeer.Address.String(),
				SourceOwner:        srcPeer.PeerOwner,
				SourceConnectionID: srcPeer.ConnectionID,
				SourceReceipt:      sourceReceipt,
				SourcePolicyEpoch:  policyEpoch,
				MsgID:              msgID,
				Family:             family.IPv4Unicast.String(),
				NLRI:               rawNLRI,
				NLRIFraming:        rpc.NLRIFramingPrefixOnly,
				Attr:               attrs,
				NextHop:            []byte{0xc0, 0x00, 0x02, 0x01},
			}

			var physicalWrites atomic.Int32
			var inOfferCall atomic.Bool

			handleRPC := func(method string, params json.RawMessage) (any, error) {
				switch method {
				case rpc.MethodSourceLease:
					var leaseIn rpc.SourceLeaseInput
					if err := json.Unmarshal(params, &leaseIn); err != nil {
						return nil, err
					}
					return &rpc.SourceLeaseOutput{
						Action:        leaseIn.Action,
						SourceReceipt: leaseIn.SourceReceipt,
						PeerOwner:     leaseIn.PeerOwner,
					}, nil
				case rpc.MethodForwardCached:
					if inOfferCall.Load() {
						physicalWrites.Add(1)
					}
					var cachedIn rpc.ForwardCachedInput
					if err := json.Unmarshal(params, &cachedIn); err != nil {
						return nil, err
					}
					return &rpc.CachedWriteOutput{Completed: true, DeadlineMS: cachedIn.DeadlineMS}, nil
				case rpc.MethodReleaseCached:
					if inOfferCall.Load() {
						physicalWrites.Add(1)
					}
					return map[string]any{}, nil
				case rpc.MethodRelayStoredRoute:
					if inOfferCall.Load() {
						physicalWrites.Add(1)
					}
					var relayIn rpc.RelayStoredRouteInput
					if err := json.Unmarshal(params, &relayIn); err != nil {
						return nil, err
					}
					return &rpc.CachedWriteOutput{Completed: true, DeadlineMS: relayIn.DeadlineMS}, nil
				case rpc.MethodUpdateRoute:
					if inOfferCall.Load() {
						physicalWrites.Add(1)
					}
					return &rpc.UpdateRouteOutput{}, nil
				case rpc.MethodDispatchCommandArgs:
					var cmd rpc.DispatchCommandArgsInput
					if err := json.Unmarshal(params, &cmd); err != nil {
						return nil, err
					}
					if cmd.Command == ribevents.ReplayPathCommand {
						return &rpc.DispatchCommandOutput{
							Status: rpc.StatusDone,
							Data:   rrOfferReplayPageJSON(t, stored),
						}, nil
					}
					return &rpc.DispatchCommandOutput{Status: rpc.StatusDone, Data: json.RawMessage(`{}`)}, nil
				default:
					return map[string]any{}, nil
				}
			}

			if tc.bridge {
				bridge = rpc.NewDirectBridge()
				bridge.SetDispatchRPC(func(_ context.Context, method string, params json.RawMessage) (json.RawMessage, error) {
					res, err := handleRPC(method, params)
					if err != nil {
						return nil, err
					}
					return json.Marshal(res)
				})
				conn = rpc.NewBridgedConn(pluginEnd, bridge)
			}

			exited := make(chan int, 1)
			go func() { exited <- runRouteReflector(conn) }()

			serveCtx, stopServe := context.WithCancel(context.Background())
			var serveWG sync.WaitGroup
			t.Cleanup(func() {
				stopServe()
				if bridge != nil {
					bridge.CloseCallbacks()
				}
				_ = mux.Close()
				_ = engineEnd.Close()
				_ = pluginEnd.Close()
				serveWG.Wait()
				if bridge != nil {
					bridge.StopDispatch()
					bridge.WaitDispatch()
				}
				select {
				case <-exited:
				case <-time.After(5 * time.Second):
					t.Error("runRouteReflector did not exit on connection close")
				}
			})

			// Stage 1: verify declare-registration carries CurrentExportOffer=true.
			req1 := <-mux.Requests()
			require.Equal(t, rpc.MethodDeclareRegistration, req1.Method)
			var decl rpc.DeclareRegistrationInput
			require.NoError(t, json.Unmarshal(req1.Params, &decl))
			require.True(t, decl.CurrentExportOffer, "Stage 1 wire declaration must set current-export-offer=true")
			require.NoError(t, mux.SendResult(ctx, req1.ID, &rpc.DeclareRegistrationOutput{
				ProtocolVersion:     rpc.ProtocolVersion,
				ReplayResultVersion: rpc.ReplayResultVersionV1,
			}))

			// Stage 2: configure.
			_, err := mux.CallRPC(ctx, "ze-plugin-callback:configure", &rpc.ConfigureInput{Sections: []rpc.ConfigSection{}})
			require.NoError(t, err)

			// Stage 3: declare-capabilities.
			req3 := <-mux.Requests()
			require.Equal(t, "ze-plugin-engine:declare-capabilities", req3.Method)
			require.NoError(t, mux.SendOK(ctx, req3.ID))

			// Stage 4: share-registry.
			_, err = mux.CallRPC(ctx, "ze-plugin-callback:share-registry", &rpc.ShareRegistryInput{})
			require.NoError(t, err)

			// Stage 5: ready.
			req5 := <-mux.Requests()
			require.Equal(t, "ze-plugin-engine:ready", req5.Method)
			require.NoError(t, mux.SendOK(ctx, req5.ID))

			if !tc.bridge {
				serveWG.Go(func() {
					for {
						select {
						case <-serveCtx.Done():
							return
						case req, ok := <-mux.Requests():
							if !ok {
								return
							}
							res, callErr := handleRPC(req.Method, req.Params)
							if req.Method == rpc.MethodDispatchCommandArgs {
								if callErr != nil {
									_ = rpc.WriteDocumentAnswer(mux.AnswerWriter(serveCtx), req.ID, rpc.AnswerTail{Message: callErr.Error()}, nil)
									continue
								}
								out, ok := res.(*rpc.DispatchCommandOutput)
								if !ok {
									_ = rpc.WriteDocumentAnswer(mux.AnswerWriter(serveCtx), req.ID, rpc.AnswerTail{Message: "unexpected dispatch output type"}, nil)
									continue
								}
								response := &plugin.Response{Status: out.Status, Error: out.Error, Warnings: out.Warnings}
								if len(out.Data) > 0 {
									response.Data = plugin.RawJSON(out.Data)
								}
								_ = plugin.WriteAnswer(mux.AnswerWriter(serveCtx), req.ID, response)
								continue
							}
							if callErr != nil {
								_ = mux.SendError(serveCtx, req.ID, callErr.Error())
								continue
							}
							_ = mux.SendResult(serveCtx, req.ID, res)
						}
					}
				})
			}

			// Wait for runtime readiness on the callback loop.
			if tc.bridge {
				_, err = bridge.SendCallback(ctx, rpc.MethodRuntimeReady, nil)
				require.NoError(t, err)
				require.True(t, bridge.HasCurrentExportOffer())
			} else {
				_, err = mux.CallRPC(ctx, rpc.MethodRuntimeReady, nil)
				require.NoError(t, err)
			}

			// Deliver UP for source and destination (attached so peer-up replay does not run).
			deliverUp := func(peer plugin.PeerInfo) {
				if tc.bridge {
					require.NoError(t, bridge.DeliverStructured([]any{&rpc.StructuredEvent{
						EventType:            rpc.EventKindState,
						PeerAddress:          peer.Address.String(),
						PeerOwner:            peer.PeerOwner,
						ConnectionID:         peer.ConnectionID,
						SessionGeneration:    peer.SessionGeneration,
						DestinationSession:   peer.DestinationSession,
						IsIBGP:               peer.IsIBGP,
						RouteReflectorClient: peer.RouteReflectorClient,
						State:                rpc.SessionStateUp,
						Reason:               rpc.ReasonAttached,
					}}))
					return
				}
				line := string(format.AppendStateChange(nil, &peer, rpc.SessionStateUp, rpc.ReasonAttached, nil, plugin.EncodingText))
				_, err := mux.CallRPC(ctx, "ze-plugin-callback:deliver-event", &rpc.DeliverEventInput{Event: line})
				require.NoError(t, err)
			}
			deliverUp(srcPeer)
			deliverUp(destPeer)

			// Deliver received UPDATE from source.
			body := append([]byte{0, 0, 0, byte(len(attrs))}, attrs...)
			body = append(body, rawNLRI...)
			encID, err := bgpctx.Registry.Register(bgpctx.EncodingContextForASN4(true))
			require.NoError(t, err)
			wu := wireu.NewWireUpdate(body, encID)
			wireAttrs, err := wu.Attrs()
			require.NoError(t, err)
			rawMsg := bgptypes.RawMessage{
				Type: msgtype.TypeUPDATE, Direction: rpc.DirectionReceived,
				RawBytes: body, WireUpdate: wu, AttrsWire: wireAttrs,
				MessageID: msgID, SourceOwner: srcPeer.PeerOwner, SourceConnectionID: srcPeer.ConnectionID,
				SourceReceipt: sourceReceipt, SourcePolicyEpoch: policyEpoch,
			}
			if tc.bridge {
				require.NoError(t, bridge.DeliverStructured([]any{&rpc.StructuredEvent{
					EventType: rpc.EventKindUpdate, PeerAddress: srcPeer.Address.String(),
					PeerOwner: srcPeer.PeerOwner, ConnectionID: srcPeer.ConnectionID,
					SourceReceipt: sourceReceipt, RawMessage: &rawMsg,
				}}))
			} else {
				text := string(format.AppendMessage(nil, &srcPeer, &rawMsg, bgptypes.ContentConfig{Encoding: plugin.EncodingText, Format: plugin.FormatParsed}))
				_, err := mux.CallRPC(ctx, "ze-plugin-callback:deliver-event", &rpc.DeliverEventInput{Event: text})
				require.NoError(t, err)
			}

			// Settle asynchronous reflection before invoking CurrentExportOffer.
			settleIn := rpc.EventSettlementInput{DeadlineMS: time.Now().Add(5 * time.Second).UnixMilli()}
			var settleRaw json.RawMessage
			if tc.bridge {
				rawSettle, mErr := json.Marshal(settleIn)
				require.NoError(t, mErr)
				settleRaw, err = bridge.SendCallback(ctx, rpc.MethodEventSettlement, rawSettle)
				require.NoError(t, err)
			} else {
				settleRaw, err = mux.CallRPC(ctx, rpc.MethodEventSettlement, settleIn)
				require.NoError(t, err)
			}
			var settleOut rpc.EventSettlementOutput
			require.NoError(t, json.Unmarshal(settleRaw, &settleOut))
			require.NoError(t, settleOut.Validate(settleIn))
			require.Equal(t, rpc.StatusOK, settleOut.Status, settleOut.Error)

			offerIn := rrOfferTestInput(destPeer.Address.String(), destPeer.PeerOwner, destPeer.DestinationSession, family.IPv4Unicast, rawNLRI)
			inOfferCall.Store(true)
			var out *rpc.CurrentExportOfferOutput
			if tc.bridge {
				out, err = bridge.CurrentExportOffer(ctx, offerIn)
			} else {
				out, err = mux.CurrentExportOffer(ctx, offerIn)
			}
			inOfferCall.Store(false)
			require.NoError(t, err)
			require.Equal(t, rpc.CurrentExportOfferOffered, out.Status)
			require.Equal(t, msgID, out.Revision)
			require.NotNil(t, out.Offer)
			require.Equal(t, sourceReceipt, out.Offer.SourceReceipt)
			require.False(t, out.Offer.SourceAddPath)
			require.False(t, out.Offer.Retained)
			require.Equal(t, stored.SourcePeer, out.Offer.Route.SourcePeer)
			require.Equal(t, stored.SourceOwner, out.Offer.Route.SourceOwner)
			require.Equal(t, stored.MsgID, out.Offer.Route.MsgID)
			require.Equal(t, stored.Attr, out.Offer.Route.Attr)
			require.Greater(t, out.Offer.ExpiresMS, int64(0))
			require.Zero(t, physicalWrites.Load(), "current-export-offer must never issue physical writes")
		})
	}
}

// TestRRCurrentExportOfferAbsentAndRoleExclusions verifies RFC 4456 reflection
// rules, role/owner exclusions, superseded/withdrawn routes, and NO_LLGR stale
// handling.
//
// VALIDATES: non-client to non-client reflection returns absent; role/owner
// exclusions, withdrawn routes, denied destinations, and NO_LLGR at LLGR stale
// level return absent.
// PREVENTS: violating RFC 4456 Section 6 or reviving excluded/withdrawn paths.
func TestRRCurrentExportOfferAbsentAndRoleExclusions(t *testing.T) {
	bareNLRI := []byte{24, 198, 51, 100}

	t.Run("rfc4456_non_client_to_non_client_excluded", func(t *testing.T) {
		rr, srcID, destID, route := newRRTestOfferFixture(t)
		rr.dispatchCommandHook = func(_ context.Context, _ string, _ []string) (string, json.RawMessage, error) {
			return statusDone, rrOfferReplayPageJSON(t, route), nil
		}
		// Both internal non-clients -> RFC 4456 forbids reflection -> absent.
		rr.peers[srcID].RRClient = false
		rr.peers[destID].RRClient = false
		out, err := rr.handleCurrentExportOffer(t.Context(), rrOfferTestInput(destID.address.String(), destID.owner, 502, family.IPv4Unicast, bareNLRI))
		require.NoError(t, err)
		require.Equal(t, rpc.CurrentExportOfferAbsent, out.Status)

		// Destination is a client -> non-client source reflects to client -> offered.
		rr.peers[destID].RRClient = true
		out, err = rr.handleCurrentExportOffer(t.Context(), rrOfferTestInput(destID.address.String(), destID.owner, 502, family.IPv4Unicast, bareNLRI))
		require.NoError(t, err)
		require.Equal(t, rpc.CurrentExportOfferOffered, out.Status)
	})

	t.Run("role_and_owner_exclusions", func(t *testing.T) {
		rr, srcID, destID, route := newRRTestOfferFixture(t)
		rr.dispatchCommandHook = func(_ context.Context, _ string, _ []string) (string, json.RawMessage, error) {
			return statusDone, rrOfferReplayPageJSON(t, route), nil
		}
		for _, excl := range []string{rrOfferPluginName, "101", srcID.address.String(), "102", destID.address.String()} {
			in := rrOfferTestInput(destID.address.String(), destID.owner, 502, family.IPv4Unicast, bareNLRI)
			in.ExcludedOwner = excl
			out, err := rr.handleCurrentExportOffer(t.Context(), in)
			require.NoError(t, err)
			require.Equal(t, rpc.CurrentExportOfferAbsent, out.Status)
			require.Zero(t, out.Revision)
			require.Nil(t, out.Offer)
		}
	})

	t.Run("withdrawn_and_no_llgr_stale", func(t *testing.T) {
		rr, srcID, destID, route := newRRTestOfferFixture(t)
		withdrawn := route
		withdrawn.Withdraw = true
		rr.dispatchCommandHook = func(_ context.Context, _ string, _ []string) (string, json.RawMessage, error) {
			return statusDone, rrOfferReplayPageJSON(t, withdrawn), nil
		}
		in := rrOfferTestInput(destID.address.String(), destID.owner, 502, family.IPv4Unicast, bareNLRI)
		out, err := rr.handleCurrentExportOffer(t.Context(), in)
		require.NoError(t, err)
		require.Equal(t, rpc.CurrentExportOfferAbsent, out.Status)

		// Retained NO_LLGR route excluded at LLGR stale level 2, offered at stale level 1.
		rr.dispatchCommandHook = func(_ context.Context, _ string, _ []string) (string, json.RawMessage, error) {
			return statusDone, rrOfferReplayPageJSON(t, route), nil
		}
		rr.peers[srcID].Up = false
		rr.peers[srcID].DownSeen = true
		for k, info := range rr.withdrawals[srcID.address.String()] {
			info.Retained = true
			info.NoLLGR = true
			rr.setWithdrawalEntryLocked(srcID.address.String(), k, info)
		}

		in.StaleLevel = 2
		out, err = rr.handleCurrentExportOffer(t.Context(), in)
		require.NoError(t, err)
		require.Equal(t, rpc.CurrentExportOfferAbsent, out.Status)

		in.StaleLevel = 1
		out, err = rr.handleCurrentExportOffer(t.Context(), in)
		require.NoError(t, err)
		require.Equal(t, rpc.CurrentExportOfferOffered, out.Status)
		require.True(t, out.Offer.Retained)
		require.Equal(t, uint8(1), out.Offer.StaleLevel)
	})
}

// TestRRCurrentExportOfferAddPathZeroVsAbsent verifies that ADD-PATH PathID=0
// and absent PathID are strictly distinguished in key matching and offer output.
//
// VALIDATES: ADD-PATH PathID=0 key matches only AddPath=true, PathID=0 routes
// with SourceAddPath=true; bare key matches only AddPath=false routes with
// SourceAddPath=false; non-zero PathID=7 matches only PathID=7.
// PREVENTS: conflating ADD-PATH identifier zero with non-ADD-PATH absence.
func TestRRCurrentExportOfferAddPathZeroVsAbsent(t *testing.T) {
	bareNLRI := []byte{24, 198, 51, 100}
	apZeroNLRI := rrOfferAddPathKey(0, bareNLRI)
	apSevenNLRI := rrOfferAddPathKey(7, bareNLRI)

	t.Run("stored_non_addpath_rejects_addpath_zero", func(t *testing.T) {
		rr, _, destID, route := newRRTestOfferFixture(t)
		rr.dispatchCommandHook = func(_ context.Context, _ string, _ []string) (string, json.RawMessage, error) {
			return statusDone, rrOfferReplayPageJSON(t, route), nil
		}
		out, err := rr.handleCurrentExportOffer(t.Context(), rrOfferTestInput(destID.address.String(), destID.owner, 502, family.IPv4Unicast, bareNLRI))
		require.NoError(t, err)
		require.Equal(t, rpc.CurrentExportOfferOffered, out.Status)
		require.False(t, out.Offer.SourceAddPath)
		require.Equal(t, uint32(0), out.Offer.Route.PathID)

		out, err = rr.handleCurrentExportOffer(t.Context(), rrOfferTestInput(destID.address.String(), destID.owner, 502, family.IPv4Unicast, apZeroNLRI))
		require.NoError(t, err)
		require.Equal(t, rpc.CurrentExportOfferAbsent, out.Status)
	})

	t.Run("stored_addpath_zero_rejects_non_addpath_and_path_seven", func(t *testing.T) {
		rr, srcID, destID, route := newRRTestOfferFixture(t)
		for k, info := range rr.withdrawals[srcID.address.String()] {
			info.AddPath = true
			info.PathID = 0
			rr.setWithdrawalEntryLocked(srcID.address.String(), k, info)
		}
		rr.dispatchCommandHook = func(_ context.Context, _ string, _ []string) (string, json.RawMessage, error) {
			return statusDone, rrOfferReplayPageJSON(t, route), nil
		}

		out, err := rr.handleCurrentExportOffer(t.Context(), rrOfferTestInput(destID.address.String(), destID.owner, 502, family.IPv4Unicast, apZeroNLRI))
		require.NoError(t, err)
		require.Equal(t, rpc.CurrentExportOfferOffered, out.Status)
		require.True(t, out.Offer.SourceAddPath)
		require.Equal(t, uint32(0), out.Offer.Route.PathID)

		out, err = rr.handleCurrentExportOffer(t.Context(), rrOfferTestInput(destID.address.String(), destID.owner, 502, family.IPv4Unicast, bareNLRI))
		require.NoError(t, err)
		require.Equal(t, rpc.CurrentExportOfferAbsent, out.Status)

		out, err = rr.handleCurrentExportOffer(t.Context(), rrOfferTestInput(destID.address.String(), destID.owner, 502, family.IPv4Unicast, apSevenNLRI))
		require.NoError(t, err)
		require.Equal(t, rpc.CurrentExportOfferAbsent, out.Status)
	})
}

// TestRRCurrentExportOfferUnsettledCancelAndRevocation verifies in-flux
// unsettled responses, context cancellation/deadline release, and mid-lookup
// enrollment revocation when source membership or client role changes.
//
// VALIDATES: RetainPending, StagePrepared source policy, and mid-lookup
// source/role revocation never emit stale offers, and forwards/replays
// enrollments always release.
// PREVENTS: leaked enrollments or offering a route revoked during store lookup.
func TestRRCurrentExportOfferUnsettledCancelAndRevocation(t *testing.T) {
	bareNLRI := []byte{24, 198, 51, 100}

	t.Run("in_flux_source_returns_unresolved", func(t *testing.T) {
		rr, srcID, destID, route := newRRTestOfferFixture(t)
		rr.dispatchCommandHook = func(_ context.Context, _ string, _ []string) (string, json.RawMessage, error) {
			return statusDone, rrOfferReplayPageJSON(t, route), nil
		}
		in := rrOfferTestInput(destID.address.String(), destID.owner, 502, family.IPv4Unicast, bareNLRI)

		// RetainPending -> unresolved.
		rr.peers[srcID].RetainPending = true
		out, err := rr.handleCurrentExportOffer(t.Context(), in)
		require.NoError(t, err)
		require.Equal(t, rpc.CurrentExportOfferUnresolved, out.Status)
		rr.peers[srcID].RetainPending = false

		// Prepared source-policy transaction covering route epoch -> unresolved.
		spIn := rpc.SourcePolicyInput{
			TransactionID: "tx-rr-1",
			Operation:     rpc.SourcePolicyPrepare,
			Source:        rpc.SourcePolicyIdentity{Peer: srcID.address.String(), PeerOwner: srcID.owner, PolicyEpoch: 3},
		}
		ledger := sourcepolicy.NewLedger(spIn)
		require.NoError(t, ledger.Record(spIn, sourcepolicy.StagePrepared, nil))
		rr.sourcePolicy = map[uint64]*sourcePolicyTxn{srcID.owner: {actor: srcID, ledger: ledger}}
		out, err = rr.handleCurrentExportOffer(t.Context(), in)
		require.NoError(t, err)
		require.Equal(t, rpc.CurrentExportOfferUnresolved, out.Status)
	})

	t.Run("mid_lookup_role_change_revokes_offer_and_releases_enrollment", func(t *testing.T) {
		rr, srcID, destID, route := newRRTestOfferFixture(t)
		entered := make(chan struct{})
		release := make(chan struct{})
		rr.dispatchCommandHook = func(_ context.Context, _ string, _ []string) (string, json.RawMessage, error) {
			close(entered)
			<-release
			return statusDone, rrOfferReplayPageJSON(t, route), nil
		}

		type result struct {
			out *rpc.CurrentExportOfferOutput
			err error
		}
		done := make(chan result, 1)
		go func() {
			out, err := rr.handleCurrentExportOffer(t.Context(), rrOfferTestInput(destID.address.String(), destID.owner, 502, family.IPv4Unicast, bareNLRI))
			done <- result{out: out, err: err}
		}()

		<-entered
		// Change both source and destination to non-client while lookup is in flight.
		rr.mu.Lock()
		rr.peers[srcID].RRClient = false
		rr.peers[destID].RRClient = false
		rr.mu.Unlock()
		close(release)

		got := <-done
		require.NoError(t, got.err)
		require.Equal(t, rpc.CurrentExportOfferAbsent, got.out.Status)
		require.Empty(t, rr.replays.snapshot())
		waitCtx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		require.NoError(t, rr.forwards.wait(waitCtx))
	})

	t.Run("cancel_and_stop_release_enrollment", func(t *testing.T) {
		rr, _, destID, route := newRRTestOfferFixture(t)
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		rr.dispatchCommandHook = func(_ context.Context, _ string, _ []string) (string, json.RawMessage, error) {
			return statusDone, rrOfferReplayPageJSON(t, route), nil
		}
		_, err := rr.handleCurrentExportOffer(ctx, rrOfferTestInput(destID.address.String(), destID.owner, 502, family.IPv4Unicast, bareNLRI))
		require.ErrorIs(t, err, context.Canceled)
		require.Empty(t, rr.replays.snapshot())
		waitCtx, waitCancel := context.WithTimeout(t.Context(), time.Second)
		defer waitCancel()
		require.NoError(t, rr.forwards.wait(waitCtx))

		// Stopped replays rejects new enrollment immediately.
		rr.replays.stop()
		_, err = rr.handleCurrentExportOffer(t.Context(), rrOfferTestInput(destID.address.String(), destID.owner, 502, family.IPv4Unicast, bareNLRI))
		require.Error(t, err)
		require.False(t, errors.Is(err, context.Canceled))
	})
}
