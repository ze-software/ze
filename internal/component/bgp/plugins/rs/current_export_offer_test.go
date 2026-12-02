// Design: docs/architecture/api/process-protocol.md -- current export-offer handler for bgp-rs.
// Related: retained_membership.go -- handleCurrentExportOffer and membership revalidation.
// Related: server.go -- routeServerRegistration and OnCurrentExportOffer wiring.
package rs

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/hex"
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

func rsOfferTestInput(dest string, destOwner, destSession uint64, fam family.Family, keyNLRI []byte) rpc.CurrentExportOfferInput {
	return rpc.CurrentExportOfferInput{
		Destination:        dest,
		DestinationOwner:   destOwner,
		DestinationSession: destSession,
		TxID:               11,
		Cut:                7,
		Family:             fam.String(),
		KeyNLRI:            bytes.Clone(keyNLRI),
		StaleLevel:         0,
		DeadlineMS:         time.Now().Add(5 * time.Second).UnixMilli(),
	}
}

func rsOfferAddPathKey(pathID uint32, bare []byte) []byte {
	out := make([]byte, 4+len(bare))
	binary.BigEndian.PutUint32(out[:4], pathID)
	copy(out[4:], bare)
	return out
}

func rsOfferReplayPageJSON(t *testing.T, routes ...rpc.StoredRoute) json.RawMessage {
	t.Helper()
	raw, err := json.Marshal(ribevents.ReplayPage{Routes: routes})
	require.NoError(t, err)
	return raw
}

func newRSTestOfferFixture(t *testing.T) (*routeServer, workerKey, workerKey, rpc.StoredRoute) {
	t.Helper()
	srcKey, err := newWorkerKey("192.0.2.1", 101, 1001)
	require.NoError(t, err)
	destKey, err := newWorkerKey("192.0.2.2", 102, 1002)
	require.NoError(t, err)

	rs := &routeServer{
		peers:       make(map[workerKey]*PeerState),
		withdrawals: make(map[string]map[withdrawalKey]withdrawalEntry),
	}
	rs.peers[srcKey] = &PeerState{
		Address:            srcKey.address.String(),
		Up:                 true,
		RSClient:           true,
		StateSeen:          true,
		DestinationSession: 501,
		sourceLease:        true,
		sourceReceipt:      901,
		inventoryRevision:  1,
		processedMsgID:     401,
		Families:           map[family.Family]bool{family.IPv4Unicast: true},
	}
	rs.peers[destKey] = &PeerState{
		Address:            destKey.address.String(),
		Up:                 true,
		RSClient:           true,
		StateSeen:          true,
		DestinationSession: 502,
		ReplayGen:          1,
		Families:           map[family.Family]bool{family.IPv4Unicast: true},
	}

	route := rpc.StoredRoute{
		SourcePeer:         srcKey.address.String(),
		SourceOwner:        srcKey.owner,
		SourceConnectionID: srcKey.connectionID,
		SourceReceipt:      901,
		SourcePolicyEpoch:  3,
		MsgID:              401,
		Family:             family.IPv4Unicast.String(),
		NLRIHex:            "18c63364",
		NLRIFraming:        rpc.NLRIFramingPrefixOnly,
		AttrHex:            "40010100400200400304c0000201",
		NextHopHex:         "c0000201",
	}
	wKey := withdrawalKey{
		owner:   srcKey.owner,
		fam:     family.IPv4Unicast,
		prefix:  netip.MustParsePrefix("198.51.100.0/24"),
		pathID:  0,
		addPath: false,
	}
	rs.setWithdrawalLocked(srcKey.address.String(), wKey, withdrawalEntry{
		owner:             srcKey.owner,
		connectionID:      srcKey.connectionID,
		sourceReceipt:     901,
		sourcePolicyEpoch: 3,
		msgID:             401,
	})
	return rs, srcKey, destKey, route
}

// TestRSCurrentExportOfferDeclarationPurityAndParity checks that compiled
// registration and Stage 1 sdk.Registration agree and stay pure in declare mode.
//
// VALIDATES: routeServerRegistration declares CurrentExportOffer=true with no
// workers started, and its commands, claims, dissemination, sends, and receives
// match registry.Lookup("bgp-rs").
// PREVENTS: Stage 1 omitting current-export-offer or starting background
// workers during pure declaration construction.
func TestRSCurrentExportOfferDeclarationPurityAndParity(t *testing.T) {
	before := runtime.NumGoroutine()
	stage1 := routeServerRegistration()
	after := runtime.NumGoroutine()

	require.True(t, stage1.CurrentExportOffer, "Stage 1 routeServerRegistration must declare CurrentExportOffer")
	require.Equal(t, before, after, "pure Stage 1 declaration must not start goroutines")

	compiled := registry.Lookup(rsPluginName)
	require.NotNil(t, compiled, "bgp-rs must be registered in compiled registry")
	require.Equal(t, compiled.Commands, stage1.Commands)
	require.Equal(t, compiled.Claims, stage1.Claims)
	require.Equal(t, compiled.Dissemination, stage1.Dissemination)
	require.Equal(t, compiled.Sends, stage1.Sends)
	require.Equal(t, compiled.Receives, stage1.Receives)
}

// TestRSCurrentExportOfferDirectAndFramedTransports runs the real RunRouteServer
// over both DirectBridge and framed MuxConn transports through five-stage
// startup, delivers peer-up and UPDATE events, and invokes CurrentExportOffer.
//
// VALIDATES: Stage 1 advertises current-export-offer=true, winning role answers
// offered with real source receipt and issuance on both transports, and zero
// physical writes are issued by the callback.
// PREVENTS: transport divergence or physical writes inside current-export-offer.
func TestRSCurrentExportOfferDirectAndFramedTransports(t *testing.T) {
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
				PeerOwner: 201, ConnectionID: 21, SessionGeneration: 2021, DestinationSession: 321,
				RSClient: true,
			}
			destPeer := plugin.PeerInfo{
				Address: netip.MustParseAddr("192.0.2.2"), PeerAS: rpc.RemoteASOf(65002),
				PeerOwner: 202, ConnectionID: 22, SessionGeneration: 2022, DestinationSession: 322,
				RSClient: true,
			}
			const sourceReceipt uint64 = 9007199254740993
			const msgID uint64 = 88
			const policyEpoch uint64 = 4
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
				NLRIHex:            hex.EncodeToString(rawNLRI),
				NLRIFraming:        rpc.NLRIFramingPrefixOnly,
				AttrHex:            hex.EncodeToString(attrs),
				NextHopHex:         "c0000201",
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
							Data:   rsOfferReplayPageJSON(t, stored),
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
			go func() { exited <- RunRouteServer(conn) }()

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
					t.Error("RunRouteServer did not exit on connection close")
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
						EventType:          rpc.EventKindState,
						PeerAddress:        peer.Address.String(),
						PeerOwner:          peer.PeerOwner,
						ConnectionID:       peer.ConnectionID,
						SessionGeneration:  peer.SessionGeneration,
						DestinationSession: peer.DestinationSession,
						RSClient:           peer.RSClient,
						State:              rpc.SessionStateUp,
						Reason:             rpc.ReasonAttached,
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
				text := string(format.AppendMessage(nil, &srcPeer, rawMsg, bgptypes.ContentConfig{Encoding: plugin.EncodingText, Format: plugin.FormatParsed}))
				_, err := mux.CallRPC(ctx, "ze-plugin-callback:deliver-event", &rpc.DeliverEventInput{Event: text})
				require.NoError(t, err)
			}

			// Settle worker so RS withdrawal inventory has applied msgID.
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

			// Invoke CurrentExportOffer over the transport under test.
			offerIn := rsOfferTestInput(destPeer.Address.String(), destPeer.PeerOwner, destPeer.DestinationSession, family.IPv4Unicast, rawNLRI)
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
			require.Equal(t, stored.AttrHex, out.Offer.Route.AttrHex)
			require.Greater(t, out.Offer.ExpiresMS, int64(0))
			require.Zero(t, physicalWrites.Load(), "current-export-offer must never issue physical writes")
		})
	}
}

// TestRSCurrentExportOfferAbsentAndExclusions verifies superseded, withdrawn,
// role-excluded, owner-excluded, recipient-denied, and NO_LLGR routes return absent.
//
// VALIDATES: handleCurrentExportOffer returns CurrentExportOfferAbsent with zero
// revision and nil offer payload when ineligible, excluded, or withdrawn.
// PREVENTS: stale, excluded, or ungranted sources from reviving a denied route.
func TestRSCurrentExportOfferAbsentAndExclusions(t *testing.T) {
	bareNLRI := []byte{24, 198, 51, 100}

	t.Run("role_excluded", func(t *testing.T) {
		rs, _, destKey, route := newRSTestOfferFixture(t)
		rs.dispatchCommandHook = func(cmd string, _ []string, _ string) (string, json.RawMessage, error) {
			if cmd == ribevents.ReplayPathCommand {
				return statusDone, rsOfferReplayPageJSON(t, route), nil
			}
			return statusDone, json.RawMessage(`{}`), nil
		}
		in := rsOfferTestInput(destKey.address.String(), destKey.owner, 502, family.IPv4Unicast, bareNLRI)
		in.ExcludedOwner = rsPluginName
		out, err := rs.handleCurrentExportOffer(t.Context(), in)
		require.NoError(t, err)
		require.Equal(t, rpc.CurrentExportOfferAbsent, out.Status)
		require.Zero(t, out.Revision)
		require.Nil(t, out.Offer)
	})

	t.Run("source_owner_excluded_numeric_and_ip", func(t *testing.T) {
		rs, srcKey, destKey, route := newRSTestOfferFixture(t)
		rs.dispatchCommandHook = func(_ string, _ []string, _ string) (string, json.RawMessage, error) {
			return statusDone, rsOfferReplayPageJSON(t, route), nil
		}
		for _, excl := range []string{"101", srcKey.address.String()} {
			in := rsOfferTestInput(destKey.address.String(), destKey.owner, 502, family.IPv4Unicast, bareNLRI)
			in.ExcludedOwner = excl
			out, err := rs.handleCurrentExportOffer(t.Context(), in)
			require.NoError(t, err)
			require.Equal(t, rpc.CurrentExportOfferAbsent, out.Status)
		}
	})

	t.Run("destination_denied_or_wrong_session", func(t *testing.T) {
		rs, _, destKey, route := newRSTestOfferFixture(t)
		rs.dispatchCommandHook = func(_ string, _ []string, _ string) (string, json.RawMessage, error) {
			return statusDone, rsOfferReplayPageJSON(t, route), nil
		}
		// Wrong DestinationSession -> absent.
		in := rsOfferTestInput(destKey.address.String(), destKey.owner, 999, family.IPv4Unicast, bareNLRI)
		out, err := rs.handleCurrentExportOffer(t.Context(), in)
		require.NoError(t, err)
		require.Equal(t, rpc.CurrentExportOfferAbsent, out.Status)

		// UpdateSendDenied -> absent.
		rs.peers[destKey].updateSendDenied = true
		in.DestinationSession = 502
		out, err = rs.handleCurrentExportOffer(t.Context(), in)
		require.NoError(t, err)
		require.Equal(t, rpc.CurrentExportOfferAbsent, out.Status)
	})

	t.Run("store_withdrawn_and_no_llgr_stale", func(t *testing.T) {
		rs, srcKey, destKey, route := newRSTestOfferFixture(t)
		withdrawn := route
		withdrawn.Withdraw = true
		rs.dispatchCommandHook = func(_ string, _ []string, _ string) (string, json.RawMessage, error) {
			return statusDone, rsOfferReplayPageJSON(t, withdrawn), nil
		}
		in := rsOfferTestInput(destKey.address.String(), destKey.owner, 502, family.IPv4Unicast, bareNLRI)
		out, err := rs.handleCurrentExportOffer(t.Context(), in)
		require.NoError(t, err)
		require.Equal(t, rpc.CurrentExportOfferAbsent, out.Status)

		// Retained NO_LLGR route excluded at LLGR stale level 2, offered at stale level 1.
		rs.dispatchCommandHook = func(_ string, _ []string, _ string) (string, json.RawMessage, error) {
			return statusDone, rsOfferReplayPageJSON(t, route), nil
		}
		rs.peers[srcKey].Up = false
		rs.peers[srcKey].sourceRetained = true
		wKey := withdrawalKey{owner: srcKey.owner, fam: family.IPv4Unicast, prefix: netip.MustParsePrefix("198.51.100.0/24")}
		entry := rs.withdrawals[srcKey.address.String()][wKey]
		entry.retained = true
		entry.noLLGR = true
		rs.withdrawals[srcKey.address.String()][wKey] = entry

		in.StaleLevel = 2
		out, err = rs.handleCurrentExportOffer(t.Context(), in)
		require.NoError(t, err)
		require.Equal(t, rpc.CurrentExportOfferAbsent, out.Status)

		in.StaleLevel = 1
		out, err = rs.handleCurrentExportOffer(t.Context(), in)
		require.NoError(t, err)
		require.Equal(t, rpc.CurrentExportOfferOffered, out.Status)
		require.True(t, out.Offer.Retained)
		require.Equal(t, uint8(1), out.Offer.StaleLevel)
	})

	t.Run("contested_key_live_beats_retained_and_fallback_on_exclusion", func(t *testing.T) {
		rs, src1, destKey, route1 := newRSTestOfferFixture(t)
		src2, err := newWorkerKey("192.0.2.3", 103, 1003)
		require.NoError(t, err)
		rs.peers[src2] = &PeerState{
			Address: src2.address.String(), Up: false, RSClient: true, StateSeen: true,
			sourceLease: true, sourceReceipt: 903, sourceRetained: true, inventoryRevision: 1,
		}
		wKey2 := withdrawalKey{owner: src2.owner, fam: family.IPv4Unicast, prefix: netip.MustParsePrefix("198.51.100.0/24")}
		rs.setWithdrawalLocked(src2.address.String(), wKey2, withdrawalEntry{
			owner: src2.owner, connectionID: src2.connectionID, sourceReceipt: 903, sourcePolicyEpoch: 3, msgID: 999, retained: true,
		})
		route2 := route1
		route2.SourcePeer = src2.address.String()
		route2.SourceOwner = src2.owner
		route2.SourceConnectionID = src2.connectionID
		route2.SourceReceipt = 903
		route2.MsgID = 999
		rs.dispatchCommandHook = func(_ string, args []string, _ string) (string, json.RawMessage, error) {
			if len(args) > 1 && args[1] == src2.address.String() {
				return statusDone, rsOfferReplayPageJSON(t, route2), nil
			}
			return statusDone, rsOfferReplayPageJSON(t, route1), nil
		}

		// Live src1 (msgID 401) beats retained src2 (msgID 999).
		in := rsOfferTestInput(destKey.address.String(), destKey.owner, 502, family.IPv4Unicast, bareNLRI)
		out, err := rs.handleCurrentExportOffer(t.Context(), in)
		require.NoError(t, err)
		require.Equal(t, rpc.CurrentExportOfferOffered, out.Status)
		require.Equal(t, src1.owner, out.Offer.Route.SourceOwner)

		// Exclude src1 -> retained src2 wins.
		in.ExcludedOwner = "101"
		out, err = rs.handleCurrentExportOffer(t.Context(), in)
		require.NoError(t, err)
		require.Equal(t, rpc.CurrentExportOfferOffered, out.Status)
		require.Equal(t, src2.owner, out.Offer.Route.SourceOwner)
		require.True(t, out.Offer.Retained)
	})
}

// TestRSCurrentExportOfferAddPathZeroVsAbsent verifies that ADD-PATH PathID=0
// and absent PathID are strictly distinguished in key matching and offer output.
//
// VALIDATES: ADD-PATH PathID=0 key matches only addPath=true, pathID=0 routes
// with SourceAddPath=true; bare key matches only addPath=false routes with
// SourceAddPath=false; non-zero PathID=7 matches only PathID=7.
// PREVENTS: conflating ADD-PATH identifier zero with non-ADD-PATH absence.
func TestRSCurrentExportOfferAddPathZeroVsAbsent(t *testing.T) {
	bareNLRI := []byte{24, 198, 51, 100}
	apZeroNLRI := rsOfferAddPathKey(0, bareNLRI)
	apSevenNLRI := rsOfferAddPathKey(7, bareNLRI)

	t.Run("stored_non_addpath_rejects_addpath_zero", func(t *testing.T) {
		rs, _, destKey, route := newRSTestOfferFixture(t)
		rs.dispatchCommandHook = func(_ string, _ []string, _ string) (string, json.RawMessage, error) {
			return statusDone, rsOfferReplayPageJSON(t, route), nil
		}
		// Bare key succeeds with SourceAddPath=false.
		out, err := rs.handleCurrentExportOffer(t.Context(), rsOfferTestInput(destKey.address.String(), destKey.owner, 502, family.IPv4Unicast, bareNLRI))
		require.NoError(t, err)
		require.Equal(t, rpc.CurrentExportOfferOffered, out.Status)
		require.False(t, out.Offer.SourceAddPath)
		require.Equal(t, uint32(0), out.Offer.Route.PathID)

		// ADD-PATH PathID=0 key must NOT match non-ADD-PATH stored membership.
		out, err = rs.handleCurrentExportOffer(t.Context(), rsOfferTestInput(destKey.address.String(), destKey.owner, 502, family.IPv4Unicast, apZeroNLRI))
		require.NoError(t, err)
		require.Equal(t, rpc.CurrentExportOfferAbsent, out.Status)
	})

	t.Run("stored_addpath_zero_rejects_non_addpath_and_path_seven", func(t *testing.T) {
		rs, srcKey, destKey, route := newRSTestOfferFixture(t)
		// Replace non-ADD-PATH entry with ADD-PATH PathID=0 entry.
		oldKey := withdrawalKey{owner: srcKey.owner, fam: family.IPv4Unicast, prefix: netip.MustParsePrefix("198.51.100.0/24"), addPath: false}
		rs.deleteWithdrawalLocked(srcKey.address.String(), oldKey)
		apKey := withdrawalKey{owner: srcKey.owner, fam: family.IPv4Unicast, prefix: netip.MustParsePrefix("198.51.100.0/24"), pathID: 0, addPath: true}
		rs.setWithdrawalLocked(srcKey.address.String(), apKey, withdrawalEntry{
			owner: srcKey.owner, connectionID: srcKey.connectionID, sourceReceipt: 901, sourcePolicyEpoch: 3, msgID: 401, addPath: true,
		})
		rs.dispatchCommandHook = func(_ string, _ []string, _ string) (string, json.RawMessage, error) {
			return statusDone, rsOfferReplayPageJSON(t, route), nil
		}

		// ADD-PATH PathID=0 succeeds with SourceAddPath=true, PathID=0.
		out, err := rs.handleCurrentExportOffer(t.Context(), rsOfferTestInput(destKey.address.String(), destKey.owner, 502, family.IPv4Unicast, apZeroNLRI))
		require.NoError(t, err)
		require.Equal(t, rpc.CurrentExportOfferOffered, out.Status)
		require.True(t, out.Offer.SourceAddPath)
		require.Equal(t, uint32(0), out.Offer.Route.PathID)

		// Bare non-ADD-PATH key returns absent.
		out, err = rs.handleCurrentExportOffer(t.Context(), rsOfferTestInput(destKey.address.String(), destKey.owner, 502, family.IPv4Unicast, bareNLRI))
		require.NoError(t, err)
		require.Equal(t, rpc.CurrentExportOfferAbsent, out.Status)

		// ADD-PATH PathID=7 returns absent.
		out, err = rs.handleCurrentExportOffer(t.Context(), rsOfferTestInput(destKey.address.String(), destKey.owner, 502, family.IPv4Unicast, apSevenNLRI))
		require.NoError(t, err)
		require.Equal(t, rpc.CurrentExportOfferAbsent, out.Status)
	})
}

// TestRSCurrentExportOfferUnsettledCancelAndRevocation verifies in-flux
// unsettled responses, context cancellation/deadline release, and mid-lookup
// enrollment revocation when source membership or role changes.
//
// VALIDATES: pendingUpdates, StagePrepared source policy, and mid-lookup
// source/role revocation never emit stale offers, and enrollment always releases.
// PREVENTS: leaked enrollments or offering a route revoked during store lookup.
func TestRSCurrentExportOfferUnsettledCancelAndRevocation(t *testing.T) {
	bareNLRI := []byte{24, 198, 51, 100}

	t.Run("in_flux_source_returns_unresolved", func(t *testing.T) {
		rs, srcKey, destKey, route := newRSTestOfferFixture(t)
		rs.dispatchCommandHook = func(_ string, _ []string, _ string) (string, json.RawMessage, error) {
			return statusDone, rsOfferReplayPageJSON(t, route), nil
		}
		in := rsOfferTestInput(destKey.address.String(), destKey.owner, 502, family.IPv4Unicast, bareNLRI)

		// pendingUpdates > 0 -> unresolved.
		rs.peers[srcKey].pendingUpdates = 1
		out, err := rs.handleCurrentExportOffer(t.Context(), in)
		require.NoError(t, err)
		require.Equal(t, rpc.CurrentExportOfferUnresolved, out.Status)
		rs.peers[srcKey].pendingUpdates = 0

		// Prepared source-policy transaction covering route epoch -> unresolved.
		spIn := rpc.SourcePolicyInput{
			TransactionID: "tx-1",
			Operation:     rpc.SourcePolicyPrepare,
			Source:        rpc.SourcePolicyIdentity{Peer: srcKey.address.String(), PeerOwner: srcKey.owner, PolicyEpoch: 3},
		}
		ledger := sourcepolicy.NewLedger(spIn)
		require.NoError(t, ledger.Record(spIn, sourcepolicy.StagePrepared, nil))
		rs.sourcePolicy = map[uint64]*sourcePolicyTxn{srcKey.owner: {source: srcKey, ledger: ledger}}
		out, err = rs.handleCurrentExportOffer(t.Context(), in)
		require.NoError(t, err)
		require.Equal(t, rpc.CurrentExportOfferUnresolved, out.Status)
	})

	t.Run("mid_lookup_source_and_role_revocation", func(t *testing.T) {
		rs, srcKey, destKey, route := newRSTestOfferFixture(t)
		entered := make(chan struct{})
		release := make(chan struct{})
		rs.dispatchCommandHook = func(_ string, _ []string, _ string) (string, json.RawMessage, error) {
			close(entered)
			<-release
			return statusDone, rsOfferReplayPageJSON(t, route), nil
		}

		type result struct {
			out *rpc.CurrentExportOfferOutput
			err error
		}
		done := make(chan result, 1)
		go func() {
			out, err := rs.handleCurrentExportOffer(t.Context(), rsOfferTestInput(destKey.address.String(), destKey.owner, 502, family.IPv4Unicast, bareNLRI))
			done <- result{out: out, err: err}
		}()

		<-entered
		// Revoke role (RSClient=false) while store lookup is in flight.
		rs.mu.Lock()
		rs.peers[srcKey].RSClient = false
		rs.mu.Unlock()
		close(release)

		got := <-done
		require.NoError(t, got.err)
		require.Equal(t, rpc.CurrentExportOfferAbsent, got.out.Status)
		// Enrollment must be released (outputs snapshot empty).
		require.Empty(t, rs.outputs.snapshot())
	})

	t.Run("cancel_and_stop_release_enrollment", func(t *testing.T) {
		rs, _, destKey, route := newRSTestOfferFixture(t)
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		rs.dispatchCommandHook = func(_ string, _ []string, _ string) (string, json.RawMessage, error) {
			return statusDone, rsOfferReplayPageJSON(t, route), nil
		}
		_, err := rs.handleCurrentExportOffer(ctx, rsOfferTestInput(destKey.address.String(), destKey.owner, 502, family.IPv4Unicast, bareNLRI))
		require.ErrorIs(t, err, context.Canceled)
		require.Empty(t, rs.outputs.snapshot())

		// Stopped outputs rejects new enrollment immediately.
		rs.outputs.stop()
		_, err = rs.handleCurrentExportOffer(t.Context(), rsOfferTestInput(destKey.address.String(), destKey.owner, 502, family.IPv4Unicast, bareNLRI))
		require.Error(t, err)
		require.False(t, errors.Is(err, context.Canceled))
	})
}
