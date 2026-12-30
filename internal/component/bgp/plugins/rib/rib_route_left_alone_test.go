// Design: docs/architecture/plugin/rib-storage-design.md -- owner-excluded replay and direct-row refeed of a route the engine left alone.
// Related: rib_resend_excluding_owner_test.go -- ownerExcludedSingleAuxFixture, and the same command after an overtaken receipt
// Related: rib_refresh_offers_test.go -- the same answers in a refresh
package rib

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/require"

	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// leftAloneCauses are the two answers of an engine that left an offered route alone.
var leftAloneCauses = map[string]struct {
	cause rpc.UpdateRouteFailureCause
}{
	"unsettled":    {rpc.UpdateRouteFailureUnsettled},
	"source ended": {rpc.UpdateRouteFailureSourceEnded},
}

// leftAloneAnswer is the engine's answer to a command whose route it left alone.
func leftAloneAnswer(cause rpc.UpdateRouteFailureCause) (*rpc.UpdateRouteOutput, error) {
	output := &rpc.UpdateRouteOutput{Failure: "the engine left the route alone", FailureCause: cause}
	refusal := output.Err()
	return output, refusal
}

// TestOwnerExcludedResendRetriesRouteLeftAlone leaves the first plain resend of a held
// route alone, and takes the second.
//
// VALIDATES: the command offers the route again after a second, between the same
// markers, and sends one EoRR after it.
// PREVENTS: a family that fails at the first such answer, and an EoRR before the route.
// Break: drop the isRouteHeldBack branch of the first loop of resendExcludedGroupLegacy.
func TestOwnerExcludedResendRetriesRouteLeftAlone(t *testing.T) {
	for name, tc := range leftAloneCauses {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				r, _ := ownerExcludedSingleAuxFixture(t)
				setReplayTxSupport(r, false)
				var events []string
				offers := 0
				r.replaySendHook = func(_ context.Context, in rpc.UpdateRouteInput) (*rpc.UpdateRouteOutput, error) {
					if in.PeerMarker != "" {
						events = append(events, in.PeerMarker)
						return &rpc.UpdateRouteOutput{}, nil
					}
					events = append(events, "replay")
					offers++
					if offers == 1 {
						return leftAloneAnswer(tc.cause)
					}
					return &rpc.UpdateRouteOutput{Announced: 1}, nil
				}
				start := time.Now()
				status, data, err := r.handleCommand(ownerExcludedResendCommand, "*", []string{"owner", "701", "family", "ipv4/unicast"})
				require.NoError(t, err)
				require.Equal(t, statusDone, status)
				require.Equal(t, map[string]any{"refreshed-destinations": 1, "refused-destinations": 0}, data)
				require.Equal(t, ownerExcludedRetryDelay, time.Since(start))
				require.Equal(t, []string{"borr", "replay", "replay", "eorr"}, events)
			})
		})
	}
}

// TestOwnerExcludedTransactionWaitsForRouteLeftAlone leaves the offers of a held route
// alone, with replay transactions. An election still owes the route after the eight
// tries of the first transaction and one more, and an ended source is answered once.
//
// VALIDATES: the command waits a second, reads the row again and offers it between the
// same markers, and sends one EoRR after it.
// PREVENTS: a family that fails while an election is decided, which leaves its later
// routes unsent and the peer without an EoRR.
// Break: in resendExcludedKeyTransactional, test errReplayReceiptOvertaken alone.
func TestOwnerExcludedTransactionWaitsForRouteLeftAlone(t *testing.T) {
	for name, leftAlone := range map[string]int{"unsettled": replayMaxAdmissionAttempts + 1, "source ended": 1} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				r, key := ownerExcludedSingleAuxFixture(t)
				setReplayTxSupport(r, true)
				var markers, receipts []string
				r.replaySendHook = func(_ context.Context, in rpc.UpdateRouteInput) (*rpc.UpdateRouteOutput, error) {
					if in.PeerMarker != "" {
						markers = append(markers, in.PeerMarker)
						return &rpc.UpdateRouteOutput{}, nil
					}
					result := &rpc.ReplayResult{TxID: parseReplayTxID(t, in), Destination: "192.0.2.70", DestinationSession: 42,
						Phase: rpc.ReplayPhaseCancelled, Cut: 11, Digest: "aa01", StatusOnly: true}
					if in.Meta[bgptypes.ReplayActionMeta] != replayControlActionOffer {
						return &rpc.UpdateRouteOutput{ReplayResult: result}, nil
					}
					receipt, _ := in.Meta[bgptypes.SentOwnerMessageMeta].(string)
					receipts = append(receipts, receipt)
					if len(receipts) <= leftAlone {
						r.peerMu.Lock()
						row := testRibOutGet(&r.ribOut, 702, family.IPv4Unicast, key)
						row.MsgID = 9002
						r.ribOut.Set(702, family.IPv4Unicast, key, row)
						r.peerMu.Unlock()
						return leftAloneAnswer(leftAloneCauses[name].cause)
					}
					result.Phase, result.StatusOnly, result.FinalMessageID = rpc.ReplayPhaseCommitted, false, 9003
					return &rpc.UpdateRouteOutput{Announced: 1, ReplayResult: result}, nil
				}
				start := time.Now()
				status, data, err := r.handleCommand(ownerExcludedResendCommand, "*", []string{"owner", "701", "family", "ipv4/unicast"})
				require.NoError(t, err)
				require.Equal(t, statusDone, status)
				require.Equal(t, map[string]any{"refreshed-destinations": 1, "refused-destinations": 0}, data)
				require.Equal(t, ownerExcludedRetryDelay, time.Since(start))
				require.Equal(t, []string{peerMarkerBoRR, peerMarkerEoRR}, markers)
				require.Len(t, receipts, leftAlone+1)
				require.Equal(t, "1702", receipts[0])
				require.Equal(t, "9002", receipts[leftAlone], "the row of that moment")
			})
		})
	}
}

// TestUnsettledCommitCancelsPreparedTransaction answers a commit with
// rpc.ErrRouteUnsettled and leaves its transaction prepared, as the engine does when
// the destination's slot changed before the commit.
//
// VALIDATES: bgp-rib reads the phase, cancels and acknowledges the transaction, and
// then prepares the route again under a new one.
// PREVENTS: an open transaction, for which the engine refuses every later offer to
// that session.
// Break: in reconcileInFlightStage, acknowledge a prepared transaction without the
// cancel.
func TestUnsettledCommitCancelsPreparedTransaction(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, _ := ownerExcludedSingleAuxFixture(t)
		setReplayTxSupport(r, true)
		candidate := buildTestIPv4UpdateBody(nil, []byte{0x40, 1, 1, 0, 0x40, 2, 0, 0x40, 3, 4, 192, 0, 2, 1}, []byte{24, 198, 51, 101})
		var events []string
		var transactions []uint64
		commits := 0
		r.replaySendHook = func(_ context.Context, in rpc.UpdateRouteInput) (*rpc.UpdateRouteOutput, error) {
			if in.PeerMarker != "" {
				events = append(events, in.PeerMarker)
				return &rpc.UpdateRouteOutput{}, nil
			}
			action, _ := in.Meta[bgptypes.ReplayActionMeta].(string)
			events = append(events, action)
			result := &rpc.ReplayResult{TxID: parseReplayTxID(t, in), Destination: "192.0.2.70", DestinationSession: 42,
				Cut: 11, Digest: "aa01"}
			output := &rpc.UpdateRouteOutput{ReplayResult: result}
			switch action {
			case replayControlActionOffer:
				transactions = append(transactions, result.TxID)
				result.Phase, result.Candidate = rpc.ReplayPhasePrepared, candidate
			case replayControlActionCommit:
				commits++
				if commits == 1 {
					return leftAloneAnswer(rpc.UpdateRouteFailureUnsettled)
				}
				result.Phase, result.Cut, result.FinalMessageID = rpc.ReplayPhaseCommitted, 12, 9002
				output.Announced = 1
			case replayControlActionStatus:
				result.Phase, result.StatusOnly = rpc.ReplayPhasePrepared, true
			case replayControlActionCancel, replayControlActionAck:
				result.Phase, result.StatusOnly = rpc.ReplayPhaseCancelled, true
			default:
				return nil, errors.New("unexpected action: " + action)
			}
			return output, nil
		}
		status, _, err := r.handleCommand(ownerExcludedResendCommand, "*", []string{"owner", "701", "family", "ipv4/unicast"})
		require.NoError(t, err)
		require.Equal(t, statusDone, status)
		require.Equal(t, []string{"borr", "offer", "commit", "status", "cancel", "ack", "offer", "commit", "ack", "eorr"}, events)
		require.Len(t, transactions, 2)
		require.Greater(t, transactions[1], transactions[0])
	})
}

// TestRefeedLocalPassesOverRouteLeftAlone rebuilds the only direct row of a family,
// and the engine leaves it alone. TestRefeedLocalGoesOnPastHeldBackRow has a second row.
//
// VALIDATES: the command succeeds with no row rebuilt, and offers the row once.
// PREVENTS: a held-back row that ends the reactor's pass, and one counted as rebuilt.
// Break: in refeedLocal, drop the isRouteHeldBack branch.
func TestRefeedLocalPassesOverRouteLeftAlone(t *testing.T) {
	for name, tc := range leftAloneCauses {
		t.Run(name, func(t *testing.T) {
			r, _ := ownerExcludedSingleAuxFixture(t)
			offers := 0
			r.replaySendHook = func(context.Context, rpc.UpdateRouteInput) (*rpc.UpdateRouteOutput, error) {
				offers++
				return leftAloneAnswer(tc.cause)
			}
			status, answer, err := r.handleCommand(ribevents.RefeedLocalCommand, "", []string{
				"192.0.2.70", "owner", "702", "session", "42", "family", "ipv4/unicast",
			})
			require.NoError(t, err)
			require.Equal(t, statusDone, status)
			rows, isObject := answer.(map[string]any)
			require.True(t, isObject)
			require.Equal(t, 0, rows["rebuilt"])
			require.Equal(t, 1, offers)
		})
	}
}
