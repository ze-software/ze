// Design: docs/architecture/plugin/rib-storage-design.md -- selected refresh settlement.
package rib

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/pool"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// retiredSessionAnswer is one engine answer to the destination worker's bound
// configured replay, as the SDK hands it to the worker: the result beside the
// error its Err returned, or no result beside a transport error.
type retiredSessionAnswer struct {
	name    string
	output  *rpc.UpdateRouteOutput
	err     error
	settles bool
}

// retiredSessionAnswers builds each answer on the typed transport (the result
// as the engine built it) and on the framed transport (the result as a forked
// plugin decodes it), reading Err the way sdk.Plugin.UpdateRouteRequestResult
// does on both.
func retiredSessionAnswers(t *testing.T) []retiredSessionAnswer {
	t.Helper()
	const refusal = "native announcement refused: outbound work belongs to a retired session"
	results := []struct {
		name    string
		output  rpc.UpdateRouteOutput
		settles bool
	}{
		{name: "cause 1 beside a failure", settles: true,
			output: rpc.UpdateRouteOutput{Failure: refusal, FailureCause: rpc.UpdateRouteFailureTargetRetired}},
		{name: "cause zero", output: rpc.UpdateRouteOutput{Failure: refusal}},
		{name: "cause with no failure fails validation",
			output: rpc.UpdateRouteOutput{FailureCause: rpc.UpdateRouteFailureTargetRetired}},
		{name: "unknown cause fails validation",
			output: rpc.UpdateRouteOutput{Failure: refusal, FailureCause: rpc.UpdateRouteFailureTargetRetired + 1}},
	}
	var answers []retiredSessionAnswer
	for _, result := range results {
		typed := result.output
		answers = append(answers, retiredSessionAnswer{name: "typed/" + result.name,
			output: &typed, err: typed.Err(), settles: result.settles})
		encoded, err := json.Marshal(&result.output)
		require.NoError(t, err)
		var framed *rpc.UpdateRouteOutput
		require.NoError(t, json.Unmarshal(encoded, &framed))
		answers = append(answers, retiredSessionAnswer{name: "framed/" + result.name,
			output: framed, err: framed.Err(), settles: result.settles})
	}
	// A transport failure has no result and so no cause, even when the error
	// it carries answers rpc.ErrTargetSessionRetired.
	answers = append(answers,
		retiredSessionAnswer{name: "transport failure", err: errors.New("engine connection closed")},
		retiredSessionAnswer{name: "transport failure naming a retired session",
			err: fmt.Errorf("engine call failed: %w", rpc.ErrTargetSessionRetired)})
	return answers
}

// TestReplayRetiredSessionCauseSettlesAsNonDelivery drives an ordinary refresh
// through the destination worker until its bound configured replay meets each
// engine answer.
//
// VALIDATES: AC-13 for the bound replay request that exists today. A validated
// failure-cause 1, on the typed and the framed transport, settles as a
// definite non-delivery: the worker sends that Session no retry and no End,
// drops the refresh run and every queued refresh, a join reports the
// destination refused at once instead of waiting, a new refresh for the
// Session is refused, and a successor Session starts from an empty worker
// state. Cause zero, a result that fails validation and a transport failure
// stay unknown: the worker keeps the refresh run and retries it.
// PREVENTS: a worker retrying an ended Session until its DOWN arrives, a join
// that counts a refused destination as refreshed, and a cause read from a
// failure's text or from an unvalidated result.
func TestReplayRetiredSessionCauseSettlesAsNonDelivery(t *testing.T) {
	family.RegisterTestFamilies()
	for _, answer := range retiredSessionAnswers(t) {
		t.Run(answer.name, func(t *testing.T) {
			ctx := selectedDispatchContext(t)
			r := newTestRIBManager(t)
			t.Cleanup(r.shutdownReceivedSources)
			peer := netip.MustParseAddr("192.0.2.252")
			const session uint64 = 2252
			const owner uint64 = 1252
			r.peerUp[owner] = true
			r.peerMeta[owner] = &peerMetadata{Address: peer, Session: session,
				refreshOwner: owner, refreshSession: session, refreshOrdinary: true}
			encoding, err := bgpctx.Registry.Register(bgpctx.EncodingContextForASN4(true))
			require.NoError(t, err)
			body := []byte{0, 0, 0, 14, 0x40, 1, 1, 0, 0x40, 2, 0,
				0x40, 3, 4, 192, 0, 2, 1, 24, 198, 51, 100}
			wire := wireu.NewWireUpdate(body, encoding)
			attrs, err := wire.Attrs()
			require.NoError(t, err)
			r.handleSentStructured(&rpc.StructuredEvent{PeerAddress: peer.String(), PeerOwner: owner,
				DestinationSession: session, MessageID: 3252, Meta: map[string]any{"config-static": true},
				RawMessage: &bgptypes.RawMessage{WireUpdate: wire, AttrsWire: attrs, SourceLocal: true,
					PrePolicy: wireu.PrePolicyInput{Rail: wireu.PrePolicyRailAnnounce, ASN4: true}}})

			d, err := newSelectedDispatch(ctx, func(_ context.Context, in rpc.SelectRoutesInput) (*rpc.SelectRoutesOutput, error) {
				return selectedDispatchAnswer(in, rpc.SelectedWritten), nil
			}, nil, nil)
			require.NoError(t, err)
			r.selectedDispatch = d
			t.Cleanup(func() { require.NoError(t, d.stop(ctx)) })
			markers := make(chan rpc.SelectRefreshInput, 16)
			writes := make(chan rpc.UpdateRouteInput, 64)
			send := func(_ context.Context, in rpc.UpdateRouteInput) (*rpc.UpdateRouteOutput, error) {
				select {
				case writes <- in:
				default: // The count only has to show a second request, never every one.
				}
				return answer.output, answer.err
			}
			require.NoError(t, d.setRefreshWriters(func(_ context.Context, in rpc.SelectRefreshInput) (*rpc.SelectRefreshOutput, error) {
				markers <- in
				return selectedRefreshReceipt(in), nil
			}, func(work context.Context, in rpc.SelectRefreshInput, state *selectedConfiguredRefresh) error {
				return r.replayConfiguredSent(work, in, state, send)
			}))
			require.NoError(t, d.destinationOwnerUp(peer, owner, session))
			require.NoError(t, d.barrier(ctx, peer))

			v4 := family.IPv4Unicast
			require.NoError(t, d.requestRefresh(peer, owner, session, v4))
			begin := selectedDispatchAwait(t, ctx, markers)
			require.Equal(t, rpc.SelectedRefreshBegin, begin.Action)
			first := selectedDispatchAwait(t, ctx, writes)
			// The selector and the bound tuple come from the one stored capture.
			require.Equal(t, peer.String(), first.PeerSelector)
			require.Equal(t, owner, first.DestinationOwner)
			require.Equal(t, session, first.DestinationSession)
			id := selectedDestinationID{peer: peer, session: session}

			if !answer.settles {
				// An unknown outcome keeps the run and retries the same request.
				second := selectedDispatchAwait(t, ctx, writes)
				require.Equal(t, first.Meta[bgptypes.SentOwnerMessageMeta], second.Meta[bgptypes.SentOwnerMessageMeta])
				d.mu.Lock()
				destination := d.destinations[id]
				require.NotNil(t, destination)
				require.NoError(t, destination.retired, "an unknown outcome was settled as a retired Session")
				require.NotNil(t, destination.refreshActive, "an unknown outcome dropped the refresh run")
				d.mu.Unlock()
				require.Empty(t, markers, "End was sent for a replay with an unknown outcome")
				return
			}

			join, cancel := context.WithTimeout(ctx, 5*time.Second)
			err = d.barrier(join, peer)
			cancel()
			require.ErrorIs(t, err, rpc.ErrTargetSessionRetired, "the join did not report the destination refused")
			require.NotErrorIs(t, err, context.DeadlineExceeded, "the join waited for a retired Session instead of reporting it")
			require.ErrorIs(t, d.requestRefresh(peer, owner, session, v4), rpc.ErrTargetSessionRetired)
			d.mu.Lock()
			destination := d.destinations[id]
			require.NotNil(t, destination, "the settlement replaced the Session's DOWN handling")
			require.ErrorIs(t, destination.retired, rpc.ErrTargetSessionRetired)
			require.Nil(t, destination.refreshActive, "the refresh run outlived the retired Session")
			require.Empty(t, destination.refreshOrder)
			require.Empty(t, destination.refreshPending)
			d.signalLocked()
			d.mu.Unlock()
			// Outlast the worker's one-second retry interval after a wake.
			select {
			case in := <-writes:
				t.Fatalf("the worker sent %+v to a Session the engine retired", in)
			case <-time.After(1500 * time.Millisecond):
			}
			require.Empty(t, markers, "End was sent for a refused destination")

			require.NoError(t, d.destinationDown(ctx, peer, session))
			const successor = session + 1
			r.peerMu.Lock()
			r.peerMeta[owner].Session, r.peerMeta[owner].refreshSession = successor, successor
			r.peerMu.Unlock()
			require.NoError(t, d.destinationOwnerUp(peer, owner, successor))
			require.NoError(t, d.barrier(ctx, peer))
			d.mu.Lock()
			next := d.destinations[selectedDestinationID{peer: peer, session: successor}]
			require.NotNil(t, next)
			require.NoError(t, next.retired, "the retired Session's settlement transferred to its successor")
			require.NoError(t, next.failure)
			require.Nil(t, next.refreshActive)
			require.Empty(t, next.refreshOrder)
			d.mu.Unlock()
			require.Empty(t, writes, "the successor inherited replay work from the retired Session")
		})
	}
	settled := &rpc.UpdateRouteOutput{Failure: "refused", FailureCause: rpc.UpdateRouteFailureTargetRetired}
	require.NoError(t, classifyRetiredSession(0, settled, settled.Err()), "an unbound request was classified")

	// Full AC-13 coverage across all 7 replay controls (renew, offer, commit,
	// status, cancel, ack, positive held reoffer) on both typed and framed
	// JSON transports, including an unconfirmed commit(T), zero status(T)
	// probes after cause 1, pool ref return to baseline, and contrast rows
	// (cause 0, absent cause, transport failure, validation failures including
	// cause 1 beside ReplayResult).
	t.Run("all-seven-controls-and-contrasts", func(t *testing.T) {
		const (
			refusalText        = "native announcement refused: outbound work belongs to a retired session"
			destOwner   uint64 = 1352
			destSession uint64 = 2352
			receiptS    uint64 = 3352
		)
		peer := netip.MustParseAddr("192.0.2.253")
		prefix := netip.MustParsePrefix("198.51.100.0/24")
		key := ribOutKey{Prefix: prefix}
		target := replayDestination{peer: peer, owner: destOwner, session: destSession}
		candidateBody := buildTestIPv4UpdateBody(nil, prePolicySentAttrs, []byte{24, 198, 51, 100})

		makeAnswer := func(out *rpc.UpdateRouteOutput, transportErr error, framed bool) (*rpc.UpdateRouteOutput, error) {
			if out == nil {
				return nil, transportErr
			}
			if !framed {
				cp := *out
				return &cp, cp.Err()
			}
			raw, err := json.Marshal(out)
			require.NoError(t, err)
			var decoded *rpc.UpdateRouteOutput
			require.NoError(t, json.Unmarshal(raw, &decoded))
			decErr := decoded.Err()
			return decoded, decErr
		}

		setupPendingAndStage := func(t *testing.T) (*RIBManager, *pendingDesiredEntry, int32) {
			t.Helper()
			r := newTestRIBManager(t)
			t.Cleanup(r.shutdownReceivedSources)
			setReplayTxSupport(r, true)
			baseline := pool.RibOut.Metrics().LiveSlots

			r.peerMu.Lock()
			r.peerUp[destOwner] = true
			r.peerMeta[destOwner] = &peerMetadata{
				Address: peer, Session: destSession,
				refreshOwner: destOwner, refreshSession: destSession, refreshOrdinary: true,
			}
			r.peerMu.Unlock()

			handle, err := pool.RibOut.Intern(prePolicyInputAttrs)
			require.NoError(t, err)
			pending := &pendingDesiredEntry{
				destinationOwner: destOwner, destinationSession: destSession,
				family: family.IPv4Unicast, key: key, nextHop: "192.0.2.1",
				configStatic: true, localOrigin: true,
				inputKind: ribOutInputDistinct, inputRail: wireu.PrePolicyRailAnnounce,
				inputASN4: true, inputHandle: handle,
				priorReceipt: receiptS, denialReceipt: "v1:w:cert", denialCut: 40,
			}
			r.peerMu.Lock()
			r.storePendingDesiredLocked(pending)
			r.peerMu.Unlock()
			return r, pending, baseline
		}

		controls := []string{
			replayControlActionRenew,
			replayControlActionOffer,
			replayControlActionCommit,
			replayControlActionStatus,
			replayControlActionCancel,
			replayControlActionAck,
			"positive-held-reoffer",
		}
		for _, ctrl := range controls {
			for _, framed := range []bool{false, true} {
				transport := "typed"
				if framed {
					transport = "framed"
				}
				t.Run(ctrl+"/"+transport, func(t *testing.T) {
					r, pending, baseline := setupPendingAndStage(t)
					retiredOut, retiredErr := makeAnswer(&rpc.UpdateRouteOutput{
						Failure: refusalText, FailureCause: rpc.UpdateRouteFailureTargetRetired,
					}, nil, framed)

					route := pending.toRoute(0)
					require.NotNil(t, route)
					var statusProbes int
					var withdrawals int
					var req *replayTransitionRequest
					var send replaySendFunc

					switch ctrl {
					case replayControlActionRenew:
						pending.denialReceipt = "" // forces renew path
						req = &replayTransitionRequest{target: target, family: family.IPv4Unicast, key: key, configuredKey: true, route: route, pending: pending}
						send = func(_ context.Context, in rpc.UpdateRouteInput) (*rpc.UpdateRouteOutput, error) {
							act, _ := in.Meta[bgptypes.ReplayActionMeta].(string)
							if act == replayControlActionStatus {
								statusProbes++
							}
							if act == replayControlActionRenew {
								return retiredOut, retiredErr
							}
							t.Fatalf("unexpected control %q", act)
							return nil, fmt.Errorf("unexpected control %q", act)
						}
					case replayControlActionOffer:
						req = &replayTransitionRequest{target: target, family: family.IPv4Unicast, key: key, configuredKey: true, route: route, pending: pending}
						send = func(_ context.Context, in rpc.UpdateRouteInput) (*rpc.UpdateRouteOutput, error) {
							act, _ := in.Meta[bgptypes.ReplayActionMeta].(string)
							if act == replayControlActionStatus {
								statusProbes++
							}
							if act == replayControlActionOffer {
								return retiredOut, retiredErr
							}
							t.Fatalf("unexpected control %q", act)
							return nil, fmt.Errorf("unexpected control %q", act)
						}
					case replayControlActionCommit:
						req = &replayTransitionRequest{target: target, family: family.IPv4Unicast, key: key, configuredKey: true, route: route, pending: pending}
						send = func(_ context.Context, in rpc.UpdateRouteInput) (*rpc.UpdateRouteOutput, error) {
							act, _ := in.Meta[bgptypes.ReplayActionMeta].(string)
							switch act {
							case replayControlActionOffer:
								return &rpc.UpdateRouteOutput{ReplayResult: &rpc.ReplayResult{
									Phase: rpc.ReplayPhasePrepared, TxID: 1, Destination: peer.String(),
									DestinationSession: destSession, Cut: 40, Digest: "aa11", Candidate: candidateBody, Restored: true,
								}}, nil
							case replayControlActionCommit:
								return retiredOut, retiredErr
							case replayControlActionStatus:
								statusProbes++
								return nil, errors.New("must not probe status after cause 1")
							default:
								t.Fatalf("unexpected control %q", act)
								return nil, fmt.Errorf("unexpected control %q", act)
							}
						}
					case replayControlActionStatus:
						// Unconfirmed commit(T) (transport drop) followed by status(T) answering cause 1!
						req = &replayTransitionRequest{target: target, family: family.IPv4Unicast, key: key, configuredKey: true, route: route, pending: pending}
						statusCalls := 0
						send = func(_ context.Context, in rpc.UpdateRouteInput) (*rpc.UpdateRouteOutput, error) {
							act, _ := in.Meta[bgptypes.ReplayActionMeta].(string)
							switch act {
							case replayControlActionOffer:
								return &rpc.UpdateRouteOutput{ReplayResult: &rpc.ReplayResult{
									Phase: rpc.ReplayPhasePrepared, TxID: 1, Destination: peer.String(),
									DestinationSession: destSession, Cut: 40, Digest: "aa22", Candidate: candidateBody, Restored: true,
								}}, nil
							case replayControlActionCommit:
								return nil, errors.New("unconfirmed commit transport error")
							case replayControlActionStatus:
								statusCalls++
								if statusCalls > 1 {
									statusProbes++
								}
								return retiredOut, retiredErr
							default:
								if _, isLifecycle := in.Meta["rib-lifecycle"]; isLifecycle {
									withdrawals++
								}
								t.Fatalf("unexpected control %q", act)
								return nil, fmt.Errorf("unexpected control %q", act)
							}
						}
					case replayControlActionCancel:
						// Lost prepare triggers cancel(T) which answers cause 1!
						req = &replayTransitionRequest{target: target, family: family.IPv4Unicast, key: key, configuredKey: true, route: route, pending: pending}
						send = func(_ context.Context, in rpc.UpdateRouteInput) (*rpc.UpdateRouteOutput, error) {
							act, _ := in.Meta[bgptypes.ReplayActionMeta].(string)
							switch act {
							case replayControlActionOffer:
								return nil, errors.New("lost offer reply")
							case replayControlActionCancel:
								return retiredOut, retiredErr
							case replayControlActionStatus:
								statusProbes++
								return nil, errors.New("must not probe status after cause 1")
							default:
								t.Fatalf("unexpected control %q", act)
								return nil, fmt.Errorf("unexpected control %q", act)
							}
						}
					case replayControlActionAck:
						// Offer returns continued denial Committed, then ack(T) answers cause 1!
						req = &replayTransitionRequest{target: target, family: family.IPv4Unicast, key: key, configuredKey: true, route: route, pending: pending}
						send = func(_ context.Context, in rpc.UpdateRouteInput) (*rpc.UpdateRouteOutput, error) {
							act, _ := in.Meta[bgptypes.ReplayActionMeta].(string)
							switch act {
							case replayControlActionOffer:
								return &rpc.UpdateRouteOutput{ReplayResult: &rpc.ReplayResult{
									Phase: rpc.ReplayPhaseCommitted, TxID: 1, Destination: peer.String(),
									DestinationSession: destSession, Cut: 40, Digest: "aa33", Denied: true, DenialReceipt: "v1:w:new",
								}}, nil
							case replayControlActionAck:
								return retiredOut, retiredErr
							case replayControlActionStatus:
								statusProbes++
								return nil, errors.New("must not probe status after cause 1")
							default:
								t.Fatalf("unexpected control %q", act)
								return nil, fmt.Errorf("unexpected control %q", act)
							}
						}
					case "positive-held-reoffer":
						// Positive held reoffer on ordinary non-transactional rail receives cause 1.
						setReplayTxSupport(r, false)
						in := rpc.SelectRefreshInput{
							Destination: peer.String(), PeerOwner: destOwner,
							DestinationSession: destSession, Family: family.IPv4Unicast.String(),
						}
						heldErr := sendConfiguredRefreshRoute(context.Background(), in, route, func(_ context.Context, reqIn rpc.UpdateRouteInput) (*rpc.UpdateRouteOutput, error) {
							if act, _ := reqIn.Meta[bgptypes.ReplayActionMeta].(string); act == replayControlActionStatus {
								statusProbes++
							}
							return retiredOut, retiredErr
						})
						require.ErrorIs(t, heldErr, rpc.ErrTargetSessionRetired)
						r.settleReplaySessionRetired(destOwner, destSession, heldErr)
						require.Zero(t, statusProbes)
						require.Equal(t, baseline, pool.RibOut.Metrics().LiveSlots, "pool refs must return to baseline")
						return
					}

					err := r.executeReplayTransition(context.Background(), req, send)
					require.ErrorIs(t, err, rpc.ErrTargetSessionRetired)
					_, isRetired := errors.AsType[*sessionRetiredRefusal](err)
					require.True(t, isRetired)
					require.Zero(t, statusProbes, "cause 1 must issue zero status(T) probes")
					require.Zero(t, withdrawals, "cause 1 must issue zero withdrawals")

					// Verify in-flight T, staged bytes, pending desired entry, W cert, and unconfirmed commit obligation are gone.
					r.peerMu.RLock()
					tracker := r.replaySessions[replayDestSession{owner: destOwner, session: destSession}]
					require.NotNil(t, tracker)
					require.ErrorIs(t, tracker.retired, rpc.ErrTargetSessionRetired)
					require.Nil(t, tracker.stage, "in-flight stage and candidate must be released")
					require.Zero(t, tracker.pendingAckTxID)
					require.Zero(t, r.replayPending.count, "pending desired entry and W certificate must be dropped")
					_, hasS2 := r.ribOut[destOwner][family.IPv4Unicast][key]
					r.peerMu.RUnlock()
					require.False(t, hasS2, "no S2 or receipt may be installed on retired-session refusal")
					require.Equal(t, baseline, pool.RibOut.Metrics().LiveSlots, "pool references must return to exact baseline")

					// Successor session starts with completely empty state.
					r.peerMu.RLock()
					succTracker := r.replaySessions[replayDestSession{owner: destOwner, session: destSession + 1}]
					r.peerMu.RUnlock()
					require.Nil(t, succTracker, "nothing transfers to successor session")
				})
			}
		}

		// Contrast rows on commit(T): cause 0, absent cause, transport failure,
		// and validation failures (cause 1 with no failure, cause 1 beside
		// ReplayResult, unknown cause 2) MUST stay unknown, keep T/stage, and
		// issue status(T)!
		contrasts := []struct {
			name string
			out  *rpc.UpdateRouteOutput
			err  error
		}{
			{"cause-zero", &rpc.UpdateRouteOutput{Failure: refusalText, FailureCause: rpc.UpdateRouteFailureUnspecified}, nil},
			{"absent-cause", &rpc.UpdateRouteOutput{Failure: refusalText}, nil},
			{"transport-failure", nil, fmt.Errorf("transport lost: %w", rpc.ErrTargetSessionRetired)},
			{"validation-cause-no-failure", &rpc.UpdateRouteOutput{FailureCause: rpc.UpdateRouteFailureTargetRetired}, nil},
			{"validation-cause-1-beside-replay-result", &rpc.UpdateRouteOutput{
				Failure: refusalText, FailureCause: rpc.UpdateRouteFailureTargetRetired,
				ReplayResult: &rpc.ReplayResult{
					Phase: rpc.ReplayPhaseCancelled, TxID: 1, Destination: peer.String(),
					DestinationSession: destSession, Cut: 40, Digest: "aa99", StatusOnly: true,
				},
			}, nil},
			{"validation-unknown-cause", &rpc.UpdateRouteOutput{Failure: refusalText, FailureCause: rpc.UpdateRouteFailureTargetRetired + 1}, nil},
		}
		for _, tc := range contrasts {
			for _, framed := range []bool{false, true} {
				transport := "typed"
				if framed {
					transport = "framed"
				}
				t.Run("contrast/"+tc.name+"/"+transport, func(t *testing.T) {
					r, pending, _ := setupPendingAndStage(t)
					route := pending.toRoute(0)
					require.NotNil(t, route)
					ansOut, ansErr := makeAnswer(tc.out, tc.err, framed)
					statusProbes := 0
					err := r.executeReplayTransition(context.Background(), &replayTransitionRequest{
						target: target, family: family.IPv4Unicast, key: key, configuredKey: true, route: route, pending: pending,
					}, func(_ context.Context, in rpc.UpdateRouteInput) (*rpc.UpdateRouteOutput, error) {
						act, _ := in.Meta[bgptypes.ReplayActionMeta].(string)
						switch act {
						case replayControlActionOffer:
							return &rpc.UpdateRouteOutput{ReplayResult: &rpc.ReplayResult{
								Phase: rpc.ReplayPhasePrepared, TxID: 1, Destination: peer.String(),
								DestinationSession: destSession, Cut: 40, Digest: "bb11", Candidate: candidateBody, Restored: true,
							}}, nil
						case replayControlActionCommit:
							return ansOut, ansErr
						case replayControlActionStatus:
							statusProbes++
							return nil, errors.New("status still unreachable")
						default:
							t.Fatalf("unexpected action %q", act)
							return nil, fmt.Errorf("unexpected action %q", act)
						}
					})
					require.Error(t, err)
					_, isRetired := errors.AsType[*sessionRetiredRefusal](err)
					require.False(t, isRetired, "contrast case must NOT settle as retired")
					require.Equal(t, 1, statusProbes, "contrast case must keep T and issue status(T)")
					r.peerMu.RLock()
					tracker := r.replaySessions[replayDestSession{owner: destOwner, session: destSession}]
					require.NotNil(t, tracker)
					require.NoError(t, tracker.retired)
					require.NotNil(t, tracker.stage, "unknown outcome must retain in-flight T and retirement obligation")
					require.Equal(t, uint64(1), tracker.stage.txID)
					r.peerMu.RUnlock()
				})
			}
		}
	})
}
