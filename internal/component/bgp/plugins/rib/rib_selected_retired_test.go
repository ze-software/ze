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
}
