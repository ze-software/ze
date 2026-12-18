// Design: docs/architecture/plugin/rib-storage-design.md -- RFC 6811 validation state queries over the receive gate
// Related: rib_eligibility.go -- routeValidationState, eligibilityAnswerCommand
// Related: rib_publication_owner.go -- failValidationOwner, releaseValidationOwner, stoppedValidationError

package adj_rib_in

import (
	"context"
	"encoding/json"
	"errors"
	"net/netip"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	bgp "github.com/ze-software/ze/internal/component/bgp"
	"github.com/ze-software/ze/internal/component/bgp/format"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	pluginapi "github.com/ze-software/ze/internal/component/plugin"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/bgp/msgtype"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/test/pluginengine"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestGateQueryAnswersValidationState proves the receive store answers
// EligibilityQuery{State: true} with the exact RFC 6811 vocabulary in process
// and across the plugin command/JSON wire boundary, and that failValidationOwner
// refuses state queries with its validationFailure cause.
//
// VALIDATES: valid, invalid (accepted and retained-ineligible), not-found,
// not-validated (including fail-open timeout promotion), pending, and
// unavailable (absent route, wrong MsgID generation, wrong source owner, and
// zero provenance) are answered identically in process and over both SDK
// transports; disable-validation returns ValidationStateFailureDisabled;
// failValidationOwner and releaseValidationOwner return
// ValidationStateFailureStoreStopped wrapping validationFailure().
// PREVENTS: show rib bgp | limit rpki misreading validation state in process
// or forked, or silently returning empty results when the receive store stops.
// Method: exercise AdjRIBInManager directly for the in-process provider, and
// run runAdjRIBInPlugin through pluginengine on both DirectBridge and framed
// socket transports for the command/JSON wire boundary.
func TestGateQueryAnswersValidationState(t *testing.T) {
	t.Run("in_process", func(t *testing.T) {
		t.Cleanup(func() { ribevents.RegisterValidationLookup(nil, nil) })
		ribevents.RegisterValidationLookup(nil, nil)

		r := newTestManager(t)
		r.ingestTracked = true
		now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
		r.nowFn = func() time.Time { return now }

		peerAddr := netip.MustParseAddr("192.0.2.50")
		const (
			owner uint64 = 1701
			conn  uint64 = 41
		)
		peer := receivedPeerOf(peerAddr, owner, conn)
		r.handleStructuredState(&rpc.StructuredEvent{
			EventType:    rpc.EventKindState,
			PeerAddress:  peerAddr.String(),
			PeerOwner:    owner,
			ConnectionID: conn,
			State:        rpc.SessionStateUp,
			Reason:       rpc.ReasonAttached,
		})

		_, _, err := r.enableValidationCommand(nil)
		require.NoError(t, err)

		makeRoute := func(prefix string) ribevents.ValidationRoute {
			return ribevents.ValidationRoute{
				Peer:         peerAddr,
				PeerOwner:    owner,
				ConnectionID: conn,
				Family:       family.IPv4Unicast,
				Prefix:       netip.MustParsePrefix(prefix),
			}
		}

		// Install pending routes for each state we will transition to.
		const (
			famIPv4Unicast   = "ipv4/unicast"
			pfxValid         = "10.80.1.0/24"
			pfxInvalidAccept = "10.80.2.0/24"
			pfxInvalidRetain = "10.80.3.0/24"
			pfxNotFound      = "10.80.4.0/24"
		)
		rValid := makeRoute(pfxValid)
		rInvalidAccepted := makeRoute(pfxInvalidAccept)
		rInvalidRetained := makeRoute(pfxInvalidRetain)
		rNotFound := makeRoute(pfxNotFound)
		rTimedOut := makeRoute("10.80.5.0/24")
		rPending := makeRoute("10.80.6.0/24")
		rAbsent := makeRoute("10.80.7.0/24")

		addPending := func(rt ribevents.ValidationRoute, msgID uint64, receivedAt time.Time) {
			rk := compactRouteKey{Fam: rt.Family, Prefix: rt.Prefix, PathID: rt.PathID}
			r.pending[pendingKey(peer, rk)] = &pendingRoute{
				peerAddr:   peer,
				family:     rt.Family,
				prefix:     rt.Prefix.String(),
				routeKey:   rk,
				receivedAt: receivedAt,
				state:      ValidationPending,
				route: &RawRoute{
					Family:       rt.Family,
					MsgID:        msgID,
					SourceOwner:  owner,
					ConnectionID: conn,
				},
			}
		}

		r.mu.Lock()
		addPending(rValid, 101, now)
		addPending(rInvalidAccepted, 102, now)
		addPending(rInvalidRetained, 103, now)
		addPending(rNotFound, 104, now)
		addPending(rTimedOut, 105, now.Add(-defaultValidationTimeout-time.Second))
		addPending(rPending, 106, now)
		r.mu.Unlock()

		_, err = r.handleBatchValidateTyped([]rpc.ValidationDecision{
			{PeerAddr: peerAddr.String(), Family: famIPv4Unicast, Prefix: pfxValid, MsgID: 101, PeerOwner: owner, ConnectionID: conn, Accept: true, ValState: ValidationValid},
			{PeerAddr: peerAddr.String(), Family: famIPv4Unicast, Prefix: pfxInvalidAccept, MsgID: 102, PeerOwner: owner, ConnectionID: conn, Accept: true, ValState: ValidationInvalid},
			{PeerAddr: peerAddr.String(), Family: famIPv4Unicast, Prefix: pfxInvalidRetain, MsgID: 103, PeerOwner: owner, ConnectionID: conn, Ineligible: true, ValState: ValidationInvalid},
			{PeerAddr: peerAddr.String(), Family: famIPv4Unicast, Prefix: pfxNotFound, MsgID: 104, PeerOwner: owner, ConnectionID: conn, Accept: true, ValState: ValidationNotFound},
		})
		require.NoError(t, err)

		// Promote rTimedOut via fail-open timeout; rPending stays awaiting validation.
		r.mu.Lock()
		r.sweepExpiredPending()
		r.mu.Unlock()

		queries := []ribevents.EligibilityQuery{
			{Route: rValid, MsgID: 101, State: true},
			{Route: rInvalidAccepted, MsgID: 102, State: true},
			{Route: rInvalidRetained, MsgID: 103, State: true},
			{Route: rNotFound, MsgID: 104, State: true},
			{Route: rTimedOut, MsgID: 105, State: true},
			{Route: rPending, MsgID: 106, State: true},
		}
		states, err := ribevents.RouteValidationStateBatch(queries)
		require.NoError(t, err)
		require.Equal(t, []ribevents.RouteValidationState{
			ribevents.ValidationStateValid,
			ribevents.ValidationStateInvalid,
			ribevents.ValidationStateInvalid,
			ribevents.ValidationStateNotFound,
			ribevents.ValidationStateNotValidated,
			ribevents.ValidationStatePending,
		}, states)

		// Unavailable cases on direct callback and batch refusal.
		for _, tc := range []struct {
			name  string
			route ribevents.ValidationRoute
			msgID uint64
		}{
			{name: "absent_route", route: rAbsent, msgID: 107},
			{name: "wrong_generation", route: rValid, msgID: 999},
			{name: "wrong_owner", route: ribevents.ValidationRoute{Peer: peerAddr, PeerOwner: owner + 1, ConnectionID: conn, Family: family.IPv4Unicast, Prefix: rValid.Prefix}, msgID: 101},
			{name: "zero_owner", route: ribevents.ValidationRoute{Peer: peerAddr, PeerOwner: 0, ConnectionID: conn, Family: family.IPv4Unicast, Prefix: rValid.Prefix}, msgID: 101},
			{name: "zero_connection", route: ribevents.ValidationRoute{Peer: peerAddr, PeerOwner: owner, ConnectionID: 0, Family: family.IPv4Unicast, Prefix: rValid.Prefix}, msgID: 101},
		} {
			st, cbErr := r.routeValidationState(tc.route, tc.msgID)
			require.NoError(t, cbErr, tc.name)
			require.Equal(t, ribevents.ValidationStateUnavailable, st, tc.name)

			batchStates, batchErr := ribevents.RouteValidationStateBatch([]ribevents.EligibilityQuery{
				{Route: rValid, MsgID: 101, State: true},
				{Route: tc.route, MsgID: tc.msgID, State: true},
			})
			require.Nil(t, batchStates, tc.name)
			ve, ok := errors.AsType[*ribevents.ValidationStateError](batchErr)
			require.True(t, ok, tc.name)
			require.Equal(t, ribevents.ValidationStateFailureUnavailable, ve.Kind, tc.name)
		}

		// Pending update supersedes any installed generation: querying the old
		// installed MsgID must return Unavailable rather than falling through.
		r.mu.Lock()
		addPending(rValid, 201, now)
		r.mu.Unlock()
		supersededState, supersededErr := r.routeValidationState(rValid, 101)
		require.NoError(t, supersededErr)
		require.Equal(t, ribevents.ValidationStateUnavailable, supersededState)
		pendingCurrentState, pendingCurrentErr := r.routeValidationState(rValid, 201)
		require.NoError(t, pendingCurrentErr)
		require.Equal(t, ribevents.ValidationStatePending, pendingCurrentState)
		pendingAnyState, pendingAnyErr := r.routeValidationState(rValid, 0)
		require.NoError(t, pendingAnyErr)
		require.Equal(t, ribevents.ValidationStatePending, pendingAnyState)
		r.mu.Lock()
		delete(r.pending, pendingKey(peer, compactRouteKey{Fam: rValid.Family, Prefix: rValid.Prefix}))
		r.mu.Unlock()

		// Disabling validation in-process makes state batch fail with Disabled.
		_, _, err = r.disableValidationCommand()
		require.NoError(t, err)
		disabledStates, disabledErr := ribevents.RouteValidationStateBatch([]ribevents.EligibilityQuery{{Route: rValid, MsgID: 101, State: true}})
		require.Nil(t, disabledStates)
		ve, ok := errors.AsType[*ribevents.ValidationStateError](disabledErr)
		require.True(t, ok)
		require.Equal(t, ribevents.ValidationStateFailureDisabled, ve.Kind)

		emptyDisabledStates, emptyDisabledErr := ribevents.RouteValidationStateBatch(nil)
		require.Nil(t, emptyDisabledStates)
		ve, ok = errors.AsType[*ribevents.ValidationStateError](emptyDisabledErr)
		require.True(t, ok)
		require.Equal(t, ribevents.ValidationStateFailureDisabled, ve.Kind)

		// failValidationOwner registers the stopped refuser returning validationFailure().
		pubFailure := errors.New("validation-change publication refused")
		r.failValidationOwner(pubFailure)
		stoppedStates, stoppedErr := ribevents.RouteValidationStateBatch([]ribevents.EligibilityQuery{{Route: rValid, MsgID: 101, State: true}})
		require.Nil(t, stoppedStates)
		require.ErrorIs(t, stoppedErr, pubFailure)
		ve, ok = errors.AsType[*ribevents.ValidationStateError](stoppedErr)
		require.True(t, ok)
		require.Equal(t, ribevents.ValidationStateFailureStoreStopped, ve.Kind)

		// Terminal cause survives releaseValidationOwner teardown and empty batches.
		r.releaseValidationOwner()
		afterReleaseStates, afterReleaseErr := ribevents.RouteValidationStateBatch(nil)
		require.Nil(t, afterReleaseStates)
		require.ErrorIs(t, afterReleaseErr, pubFailure)
		ve, ok = errors.AsType[*ribevents.ValidationStateError](afterReleaseErr)
		require.True(t, ok)
		require.Equal(t, ribevents.ValidationStateFailureStoreStopped, ve.Kind)
	})

	t.Run("wire_boundary", func(t *testing.T) {
		for _, transport := range pluginengine.Transports() {
			t.Run(transport.String(), func(t *testing.T) {
				previous := rpc.GetBatchValidator()
				t.Cleanup(func() {
					rpc.RegisterBatchValidator(previous)
					ribevents.RegisterValidationLookup(nil, nil)
				})
				ribevents.RegisterValidationLookup(nil, nil)

				ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
				defer cancel()
				// Register before the plugin starts: the first registration wins,
				// and the plugin registers its own dispatch during startup in this
				// shared test process.
				var engine *pluginengine.Engine
				release := ribevents.RegisterGateDispatch(func(callCtx context.Context, cmd string, args ...string) (string, json.RawMessage, error) {
					data, execErr := engine.Execute(callCtx, cmd, args)
					if execErr != nil {
						return statusError, nil, execErr
					}
					return statusDone, data, nil
				})
				t.Cleanup(release)
				engine = pluginengine.Start(t, transport, runAdjRIBInPlugin)

				peerAddr := netip.MustParseAddr("192.0.2.51")
				const (
					owner uint64 = 1801
					conn  uint64 = 51
				)
				upEvent, err := json.Marshal(&bgp.Event{
					Type:         "state",
					State:        "up",
					Reason:       rpc.ReasonAttached,
					PeerOwner:    owner,
					ConnectionID: conn,
					Peer:         mustMarshal(t, bgp.PeerInfoJSON{Remote: bgp.PeerRemoteInfo{Address: peerAddr.String(), AS: 65001}}),
				})
				require.NoError(t, err)
				require.NoError(t, engine.Deliver(ctx, string(upEvent)))

				encCtx, err := bgpctx.Registry.Register(bgpctx.EncodingContextForASN4(true))
				require.NoError(t, err)
				deliverPrefix := func(thirdOctet byte, msgID uint64) {
					body := rfc4271Announce(1, 24, 10, 81, thirdOctet)
					update := wireu.NewWireUpdate(body, encCtx)
					attrs, err := update.Attrs()
					require.NoError(t, err)
					info := pluginapi.PeerInfo{
						Address:      peerAddr,
						AddressStr:   peerAddr.String(),
						PeerOwner:    owner,
						ConnectionID: conn,
						PeerAS:       rpc.RemoteASOf(65001),
						LocalAS:      65000,
					}
					msg := bgptypes.RawMessage{
						Type:       msgtype.TypeUPDATE,
						MessageID:  msgID,
						RawBytes:   body,
						WireUpdate: update,
						AttrsWire:  attrs,
					}
					line := format.AppendMessage(nil, &info, &msg, bgptypes.ContentConfig{
						Encoding: pluginapi.EncodingJSON,
						Format:   pluginapi.FormatFull,
					})
					require.NoError(t, engine.Deliver(ctx, string(line)))
				}

				// Deliver 10.81.4.0/24 before enabling validation so it stays installed
				// with ValidationNotValidated (0).
				deliverPrefix(4, 204)

				_, err = engine.Execute(ctx, "request bgp adj-rib-in enable-validation", nil)
				require.NoError(t, err)

				deliverPrefix(1, 201)
				deliverPrefix(2, 202)
				deliverPrefix(3, 203)
				deliverPrefix(5, 205)

				const (
					famIPv4Unicast = "ipv4/unicast"
					wirePfxValid   = "10.81.1.0/24"
					wirePfxInvalid = "10.81.2.0/24"
					wirePfxNotFnd  = "10.81.3.0/24"
				)
				batchArgs := []string{
					"a", peerAddr.String(), famIPv4Unicast, wirePfxValid, "0", "1", strconv.FormatUint(201, 10), strconv.FormatUint(owner, 10), strconv.FormatUint(conn, 10),
					"i", peerAddr.String(), famIPv4Unicast, wirePfxInvalid, "0", "3", strconv.FormatUint(202, 10), strconv.FormatUint(owner, 10), strconv.FormatUint(conn, 10),
					"a", peerAddr.String(), famIPv4Unicast, wirePfxNotFnd, "0", "2", strconv.FormatUint(203, 10), strconv.FormatUint(owner, 10), strconv.FormatUint(conn, 10),
				}
				_, err = engine.Execute(ctx, "request bgp adj-rib-in batch-validate", batchArgs)
				require.NoError(t, err)

				routeOf := func(prefix string) ribevents.ValidationRoute {
					return ribevents.ValidationRoute{
						Peer:         peerAddr,
						PeerOwner:    owner,
						ConnectionID: conn,
						Family:       family.IPv4Unicast,
						Prefix:       netip.MustParsePrefix(prefix),
					}
				}

				// 1. Direct JSON/command wire verification covering all 6 vocabulary words.
				wireReq := ribevents.EligibilityRequest{
					Queries: []ribevents.EligibilityQuery{
						{Route: routeOf(wirePfxValid), MsgID: 201, State: true},
						{Route: routeOf(wirePfxInvalid), MsgID: 202, State: true},
						{Route: routeOf(wirePfxNotFnd), MsgID: 203, State: true},
						{Route: routeOf("10.81.4.0/24"), MsgID: 204, State: true},
						{Route: routeOf("10.81.5.0/24"), MsgID: 205, State: true},
						{Route: routeOf("10.81.6.0/24"), MsgID: 206, State: true},
						{Route: routeOf(wirePfxValid), MsgID: 999, State: true},
					},
				}
				encodedReq, err := json.Marshal(wireReq)
				require.NoError(t, err)
				rawAnswer, err := engine.Execute(ctx, eligibilityCommand, []string{string(encodedReq)})
				require.NoError(t, err)

				var wireAns ribevents.EligibilityAnswer
				require.NoError(t, json.Unmarshal(rawAnswer, &wireAns))
				require.False(t, wireAns.Pending)
				require.Empty(t, wireAns.Answers)
				require.Equal(t, []string{
					ribevents.ValidationStateWordValid,
					ribevents.ValidationStateWordInvalid,
					ribevents.ValidationStateWordNotFound,
					ribevents.ValidationStateWordNotValidated,
					ribevents.ValidationStateWordPending,
					ribevents.ValidationStateWordUnavailable,
					ribevents.ValidationStateWordUnavailable,
				}, wireAns.States)

				// 2. End-to-end RouteValidationStateBatch through remoteValidation + GateDispatch.
				ribevents.RegisterValidationLookup(nil, nil)
				ribevents.NoteValidationGate(ribevents.ValidationGateState{
					Enabled: true,
					Command: eligibilityCommand,
				})

				presentQueries := wireReq.Queries[:5]
				gotStates, err := ribevents.RouteValidationStateBatch(presentQueries)
				require.NoError(t, err)
				require.Equal(t, []ribevents.RouteValidationState{
					ribevents.ValidationStateValid,
					ribevents.ValidationStateInvalid,
					ribevents.ValidationStateNotFound,
					ribevents.ValidationStateNotValidated,
					ribevents.ValidationStatePending,
				}, gotStates)

				// Including an unavailable route causes RouteValidationStateBatch to error.
				badStates, badErr := ribevents.RouteValidationStateBatch(wireReq.Queries[:6])
				require.Nil(t, badStates)
				ve, ok := errors.AsType[*ribevents.ValidationStateError](badErr)
				require.True(t, ok)
				require.Equal(t, ribevents.ValidationStateFailureUnavailable, ve.Kind)
				require.Equal(t, eligibilityCommand, ve.Command)

				// 3. Remote empty batch succeeds while validation is enabled.
				emptyReq, err := json.Marshal(ribevents.EligibilityRequest{State: true})
				require.NoError(t, err)
				rawEmptyAns, err := engine.Execute(ctx, eligibilityCommand, []string{string(emptyReq)})
				require.NoError(t, err)
				var emptyAns ribevents.EligibilityAnswer
				require.NoError(t, json.Unmarshal(rawEmptyAns, &emptyAns))
				require.False(t, emptyAns.Pending)
				require.Empty(t, emptyAns.Answers)
				require.Empty(t, emptyAns.States)

				emptyStates, emptyErr := ribevents.RouteValidationStateBatch(nil)
				require.NoError(t, emptyErr)
				require.Nil(t, emptyStates)

				// 4. Remote disable-validation fails closed for both empty and non-empty
				// state batches even before the remote reader drops its gate route.
				_, err = engine.Execute(ctx, "request bgp adj-rib-in disable-validation", nil)
				require.NoError(t, err)

				_, err = engine.Execute(ctx, eligibilityCommand, []string{string(emptyReq)})
				require.Error(t, err)
				_, err = engine.Execute(ctx, eligibilityCommand, []string{string(encodedReq)})
				require.Error(t, err)

				disabledEmpty, disabledEmptyErr := ribevents.RouteValidationStateBatch(nil)
				require.Nil(t, disabledEmpty)
				ve, ok = errors.AsType[*ribevents.ValidationStateError](disabledEmptyErr)
				require.True(t, ok)
				require.Equal(t, ribevents.ValidationStateFailureCommand, ve.Kind)
				require.Equal(t, eligibilityCommand, ve.Command)

				disabledBatch, disabledBatchErr := ribevents.RouteValidationStateBatch(presentQueries)
				require.Nil(t, disabledBatch)
				ve, ok = errors.AsType[*ribevents.ValidationStateError](disabledBatchErr)
				require.True(t, ok)
				require.Equal(t, ribevents.ValidationStateFailureCommand, ve.Kind)
				require.Equal(t, eligibilityCommand, ve.Command)
			})
		}
	})
}
