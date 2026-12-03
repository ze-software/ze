// Design: docs/architecture/plugin/rib-storage-design.md -- captured owner-excluded replay.
package rib

import (
	"context"
	"errors"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/pool"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// ownerExcludedResendFixture retains real immutable SENT bytes for two aliases
// and an independent destination. Tests MUST close their SDK through t.Cleanup;
// this fixture MUST release every pool reference after the question finishes.
func ownerExcludedResendFixture(t *testing.T) *RIBManager {
	t.Helper()
	r := newTestRIBManager(t)
	for _, item := range []struct {
		owner, session uint64
		address        string
		prefix         string
	}{
		{701, 41, "192.0.2.70", "198.51.100.0/24"},
		{702, 42, "192.0.2.70", "198.51.101.0/24"},
		{703, 43, "192.0.2.71", "198.51.102.0/24"},
	} {
		handle, err := pool.RibOut.Intern([]byte{0x40, 1, 1, 0, 0x40, 2, 0, 0x40, 3, 4, 192, 0, 2, 1})
		require.NoError(t, err)
		r.peerUp[item.owner] = true
		r.peerMeta[item.owner] = &peerMetadata{Address: netip.MustParseAddr(item.address), refreshOwner: item.owner, refreshSession: item.session}
		r.ribOut[item.owner] = map[family.Family]map[ribOutKey]ribOutEntry{family.IPv4Unicast: {
			{Prefix: netip.MustParsePrefix(item.prefix)}: {MsgID: item.owner + 1000, AttrHandle: handle, LocalOrigin: true,
				InputKind: ribOutInputSharesSent, InputRail: wireu.PrePolicyRailAnnounce, InputASN4: true},
		}}
		t.Cleanup(func() {
			for _, entries := range r.ribOut[item.owner] {
				for _, entry := range entries {
					entry.release()
				}
			}
		})
	}
	return r
}

// The registered command excludes only owner701. Owner702 shares its address
// but retains its distinct UP token; every marker and raw replay keeps that
// tuple. A recorder of unbound text commands cannot satisfy this question.
// MUTATION: exclude the address instead of owner, or erase a captured token.
func TestOwnerExcludedResendRegisteredKeepsSameAddressSibling(t *testing.T) {
	r := ownerExcludedResendFixture(t)
	var inputs []rpc.UpdateRouteInput
	r.updateRefuseHook = func(input rpc.UpdateRouteInput) error { inputs = append(inputs, input); return nil }
	r.updateHook = func(string, map[string]any) {}
	status, data, err := r.handleCommand(ownerExcludedResendCommand, "*", []string{"owner", "701", "family", "ipv4/unicast"})
	require.NoError(t, err)
	require.Equal(t, statusDone, status)
	require.Equal(t, map[string]any{"refreshed-destinations": 2, "refused-destinations": 0}, data)
	require.Len(t, inputs, 6)
	for i, owner := range []uint64{702, 703} {
		group := inputs[i*3 : i*3+3]
		for _, input := range group {
			require.Equal(t, owner, input.DestinationOwner)
			require.Equal(t, owner-660, input.DestinationSession)
			require.Positive(t, input.DeadlineMS)
			require.Equal(t, r.peerMeta[owner].Address.String(), input.PeerSelector)
		}
		require.Equal(t, "borr", group[0].PeerMarker)
		require.Equal(t, "ipv4/unicast", group[0].MarkerFamily)
		require.Contains(t, group[1].Command, "update hex ")
		require.Equal(t, true, group[1].Meta[metaKeyReplay])
		require.Equal(t, "eorr", group[2].PeerMarker)
	}
}

// A target replaced after its Begin cannot lend the successor to the remaining
// bytes or End. An independent target still completes its useful full bracket.
func TestOwnerExcludedResendDoesNotRebindLegacySuccessor(t *testing.T) {
	r := ownerExcludedResendFixture(t)
	var inputs []rpc.UpdateRouteInput
	r.updateHook = func(string, map[string]any) {}
	r.updateRefuseHook = func(input rpc.UpdateRouteInput) error {
		inputs = append(inputs, input)
		if input.DestinationOwner == 702 {
			r.peerMu.Lock()
			r.peerMeta[702].refreshSession = 99
			r.peerMu.Unlock()
		}
		return nil
	}
	status, data, err := r.handleCommand(ownerExcludedResendCommand, "*", []string{"owner", "701", "family", "ipv4/unicast"})
	require.Error(t, err)
	require.Equal(t, statusError, status)
	require.Equal(t, map[string]any{"refreshed-destinations": 1, "refused-destinations": 1}, data)
	require.Len(t, inputs, 4)
	require.Equal(t, "borr", inputs[0].PeerMarker)
	require.Equal(t, uint64(702), inputs[0].DestinationOwner)
	require.Equal(t, uint64(42), inputs[0].DestinationSession)
	for _, input := range inputs[1:] {
		require.Equal(t, uint64(703), input.DestinationOwner)
		require.Equal(t, uint64(43), input.DestinationSession)
	}
}

// Parser and snapshot refusals reach no writer. A missing original UP token
// cannot silently turn the new narrowing operation into a bare-address resend.
func TestOwnerExcludedResendRefusesIncompleteScopeBeforeOutput(t *testing.T) {
	for _, args := range [][]string{nil, {"701"}, {"owner", "0"}, {"owner", "-1"}, {"owner", "18446744073709551616"}, {"owner", "701", "family"}, {"owner", "701", "family", "bogus"}, {"owner", "701", "owner", "702"}} {
		t.Run(strings.Join(args, "/"), func(t *testing.T) {
			r := ownerExcludedResendFixture(t)
			calls := 0
			r.updateRefuseHook = func(rpc.UpdateRouteInput) error { calls++; return nil }
			_, _, err := r.handleCommand(ownerExcludedResendCommand, "*", args)
			require.Error(t, err)
			require.Zero(t, calls)
		})
	}
	r := ownerExcludedResendFixture(t)
	r.peerMeta[702].refreshSession = 0
	calls := 0
	r.updateRefuseHook = func(rpc.UpdateRouteInput) error { calls++; return nil }
	_, _, err := r.handleCommand(ownerExcludedResendCommand, "*", []string{"owner", "701"})
	require.Error(t, err)
	require.Zero(t, calls)
}

// A receive-only source without any SENT state is not an output recipient and
// cannot make a useful owner-excluded replay depend on a nonexistent send token.
func TestOwnerExcludedResendSkipsReceiveOnlySource(t *testing.T) {
	r := ownerExcludedResendFixture(t)
	r.peerUp[704] = true
	r.peerMeta[704] = &peerMetadata{Address: netip.MustParseAddr("192.0.2.72")}
	r.updateRefuseHook = func(input rpc.UpdateRouteInput) error {
		require.NotEqual(t, uint64(704), input.DestinationOwner)
		return nil
	}
	r.updateHook = func(string, map[string]any) {}
	status, data, err := r.handleCommand(ownerExcludedResendCommand, "*", []string{"owner", "701"})
	require.NoError(t, err)
	require.Equal(t, statusDone, status)
	require.Equal(t, map[string]any{"refreshed-destinations": 2, "refused-destinations": 0}, data)
}

// An ordinary destination runs its existing selected refresh worker, not SENT
// history. The command cannot report completion while End is held. Canceling
// the command returns a refusal; the worker still owns its real final receipt.
// MUTATION: return after queueing refresh instead of joining the captured worker.
func TestOwnerExcludedOrdinaryResendJoinsCapturedEnd(t *testing.T) {
	ctx := selectedDispatchContext(t)
	r := newTestRIBManager(t)
	entered, release := make(chan struct{}, 1), make(chan struct{})
	var once sync.Once
	d, err := newSelectedDispatch(ctx, func(_ context.Context, input rpc.SelectRoutesInput) (*rpc.SelectRoutesOutput, error) {
		return selectedDispatchAnswer(input, rpc.SelectedWritten), nil
	}, nil, nil)
	require.NoError(t, err)
	r.selectedDispatch = d
	t.Cleanup(func() { once.Do(func() { close(release) }); require.NoError(t, d.stop(ctx)) })
	var markersMu sync.Mutex
	var markers []rpc.SelectRefreshInput
	require.NoError(t, d.setRefreshSender(func(work context.Context, input rpc.SelectRefreshInput) (*rpc.SelectRefreshOutput, error) {
		markersMu.Lock()
		markers = append(markers, input)
		markersMu.Unlock()
		if input.Action == rpc.SelectedRefreshEnd {
			select {
			case entered <- struct{}{}:
			default:
			}
			select {
			case <-release:
			case <-work.Done():
				return nil, work.Err()
			}
		}
		return selectedRefreshReceipt(input), nil
	}))
	peer := netip.MustParseAddr("192.0.2.70")
	route := selectedDispatchRoute(88, 188)
	require.NoError(t, d.publish(&route))
	for _, entry := range []struct{ owner, session uint64 }{{701, 41}, {702, 42}} {
		r.peerUp[entry.owner] = true
		r.peerMeta[entry.owner] = &peerMetadata{Address: peer, refreshOwner: entry.owner, refreshSession: entry.session, refreshOrdinary: true}
		require.NoError(t, d.destinationOwnerUp(peer, entry.owner, entry.session))
	}
	require.NoError(t, d.barrier(ctx))
	request, err := parseOwnerExcludedResend([]string{"owner", "701", "family", "ipv4/unicast"})
	require.NoError(t, err)
	work, cancel := context.WithCancel(ctx)
	defer cancel()
	joined := make(chan struct{})
	result := make(chan error, 1)
	go func() { defer close(joined); _, err := request.resend(work, r); result <- err }()
	t.Cleanup(func() { cancel(); once.Do(func() { close(release) }); <-joined })
	selectedDispatchAwait(t, ctx, entered)
	cancel()
	require.ErrorIs(t, selectedDispatchAwait(t, ctx, result), context.Canceled)
	once.Do(func() { close(release) })
	require.NoError(t, d.barrier(ctx))
	markersMu.Lock()
	snapshot := append([]rpc.SelectRefreshInput(nil), markers...)
	markersMu.Unlock()
	require.Len(t, snapshot, 2)
	require.Equal(t, rpc.SelectedRefreshBegin, snapshot[0].Action)
	require.Equal(t, rpc.SelectedRefreshEnd, snapshot[1].Action)
	for _, marker := range snapshot {
		require.Equal(t, uint64(702), marker.PeerOwner)
		require.Equal(t, uint64(42), marker.DestinationSession)
	}
	status, _, err := r.handleCommand(ownerExcludedResendCommand, "*", []string{"owner", "701", "family", "ipv4/unicast"})
	require.NoError(t, err)
	require.Equal(t, statusDone, status)
	require.Empty(t, r.ribOut, "ordinary refresh must not need a SENT projection")
}

func ownerExcludedSingleAuxFixture(t *testing.T) (*RIBManager, ribOutKey) {
	t.Helper()
	family.RegisterTestFamilies()
	r := newTestRIBManager(t)
	handle, err := pool.RibOut.Intern([]byte{0x40, 1, 1, 0, 0x40, 2, 0, 0x40, 3, 4, 192, 0, 2, 1})
	require.NoError(t, err)
	r.peerUp[701] = true
	r.peerMeta[701] = &peerMetadata{Address: netip.MustParseAddr("192.0.2.69"), refreshOwner: 701, refreshSession: 41}
	r.peerUp[702] = true
	r.peerMeta[702] = &peerMetadata{Address: netip.MustParseAddr("192.0.2.70"), refreshOwner: 702, refreshSession: 42}
	key := ribOutKey{Prefix: netip.MustParsePrefix("198.51.101.0/24")}
	r.ribOut[702] = map[family.Family]map[ribOutKey]ribOutEntry{family.IPv4Unicast: {
		key: {
			MsgID: 1702, DestinationSession: 42, AttrHandle: handle, LocalOrigin: true,
			InputKind: ribOutInputSharesSent, InputRail: wireu.PrePolicyRailAnnounce, InputASN4: true,
		},
	}}
	t.Cleanup(func() {
		r.peerMu.Lock()
		for _, entries := range r.ribOut[702] {
			for _, entry := range entries {
				entry.release()
			}
		}
		r.peerMu.Unlock()
	})
	return r, key
}

func parseReplayTxID(t *testing.T, in rpc.UpdateRouteInput) uint64 {
	t.Helper()
	txStr, ok := in.Meta[bgptypes.ReplayTxMeta].(string)
	require.True(t, ok, "replay control must carry tx id")
	txID, err := strconv.ParseUint(txStr, 10, 64)
	require.NoError(t, err)
	return txID
}

// TestRIBOwnerExcludedResendRetriesOvertakenReplay proves AC-11 on both replay
// modes (production transactional ReplayPhaseCancelled -> errReplayReceiptOvertaken
// and non-transactional UpdateRouteOutput.Warnings with Announced == 1):
// overtaken rows are retried inside the same BoRR/EoRR bracket after 1 s,
// withdrawn rows finish cleanly with EoRR, exhausted budgets withhold EoRR and
// return AC-12's operator error, clean answers do not wait, and ended sessions
// stop immediately.
//
// VALIDATES: AC-11, AC-12 (rib_resend_excluding_owner.go, rib_replay_tx.go).
// PREVENTS: sending EoRR after an overtaken row on either replay path.
func TestRIBOwnerExcludedResendRetriesOvertakenReplay(t *testing.T) {
	candBody := buildTestIPv4UpdateBody(nil, []byte{0x40, 1, 1, 0, 0x40, 2, 0, 0x40, 3, 4, 192, 0, 2, 1}, []byte{24, 198, 51, 101})

	t.Run("transactional", func(t *testing.T) {
		t.Run("overtaken_then_updated_receipt", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				r, key := ownerExcludedSingleAuxFixture(t)
				setReplayTxSupport(r, true)
				var events []string
				overtakenOnce := false
				r.replaySendHook = func(_ context.Context, in rpc.UpdateRouteInput) (*rpc.UpdateRouteOutput, error) {
					if in.PeerMarker != "" {
						events = append(events, in.PeerMarker)
						return &rpc.UpdateRouteOutput{}, nil
					}
					act, _ := in.Meta[bgptypes.ReplayActionMeta].(string)
					txID := parseReplayTxID(t, in)
					switch act {
					case replayControlActionOffer:
						receipt, _ := in.Meta[bgptypes.SentOwnerMessageMeta].(string)
						events = append(events, "offer:"+receipt)
						if receipt == "1702" && !overtakenOnce {
							overtakenOnce = true
							return &rpc.UpdateRouteOutput{
								ReplayResult: &rpc.ReplayResult{
									Phase: rpc.ReplayPhaseCancelled, TxID: txID,
									Destination: "192.0.2.70", DestinationSession: 42,
									Cut: 10, Digest: "ov01", StatusOnly: true,
								},
							}, nil
						}
						return &rpc.UpdateRouteOutput{
							ReplayResult: &rpc.ReplayResult{
								Phase: rpc.ReplayPhasePrepared, TxID: txID,
								Destination: "192.0.2.70", DestinationSession: 42,
								Cut: 11, Digest: "ok01", Candidate: candBody,
							},
						}, nil
					case replayControlActionCommit:
						events = append(events, "commit")
						return &rpc.UpdateRouteOutput{
							Announced: 1,
							ReplayResult: &rpc.ReplayResult{
								Phase: rpc.ReplayPhaseCommitted, TxID: txID,
								Destination: "192.0.2.70", DestinationSession: 42,
								Cut: 12, Digest: "ok01", FinalMessageID: 9002,
							},
						}, nil
					case replayControlActionAck:
						events = append(events, "ack")
						if overtakenOnce {
							r.peerMu.Lock()
							entry := r.ribOut[702][family.IPv4Unicast][key]
							entry.MsgID = 9002
							r.ribOut[702][family.IPv4Unicast][key] = entry
							r.peerMu.Unlock()
						}
						return &rpc.UpdateRouteOutput{
							ReplayResult: &rpc.ReplayResult{
								Phase: rpc.ReplayPhaseCancelled, TxID: txID,
								Destination: "192.0.2.70", DestinationSession: 42,
								Cut: 12, Digest: "ok01", StatusOnly: true,
							},
						}, nil
					default:
						return nil, errors.New("unexpected action: " + act)
					}
				}
				start := time.Now()
				status, data, err := r.handleCommand(ownerExcludedResendCommand, "*", []string{"owner", "701", "family", "ipv4/unicast"})
				elapsed := time.Since(start)
				require.NoError(t, err)
				require.Equal(t, statusDone, status)
				require.Equal(t, map[string]any{"refreshed-destinations": 1, "refused-destinations": 0}, data)
				require.Equal(t, ownerExcludedRetryDelay, elapsed)
				require.Equal(t, []string{"borr", "offer:1702", "ack", "offer:9002", "commit", "ack", "eorr"}, events)
			})
		})

		t.Run("row_removed_before_retry", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				r, key := ownerExcludedSingleAuxFixture(t)
				setReplayTxSupport(r, true)
				var events []string
				r.replaySendHook = func(_ context.Context, in rpc.UpdateRouteInput) (*rpc.UpdateRouteOutput, error) {
					if in.PeerMarker != "" {
						events = append(events, in.PeerMarker)
						return &rpc.UpdateRouteOutput{}, nil
					}
					act, _ := in.Meta[bgptypes.ReplayActionMeta].(string)
					txID := parseReplayTxID(t, in)
					switch act {
					case replayControlActionOffer:
						receipt, _ := in.Meta[bgptypes.SentOwnerMessageMeta].(string)
						events = append(events, "offer:"+receipt)
						return &rpc.UpdateRouteOutput{
							ReplayResult: &rpc.ReplayResult{
								Phase: rpc.ReplayPhaseCancelled, TxID: txID,
								Destination: "192.0.2.70", DestinationSession: 42,
								Cut: 10, Digest: "ov02", StatusOnly: true,
							},
						}, nil
					case replayControlActionAck:
						events = append(events, "ack")
						r.peerMu.Lock()
						if entry, exists := r.ribOut[702][family.IPv4Unicast][key]; exists {
							entry.release()
							delete(r.ribOut[702][family.IPv4Unicast], key)
						}
						r.peerMu.Unlock()
						return &rpc.UpdateRouteOutput{
							ReplayResult: &rpc.ReplayResult{
								Phase: rpc.ReplayPhaseCancelled, TxID: txID,
								Destination: "192.0.2.70", DestinationSession: 42,
								Cut: 10, Digest: "ov02", StatusOnly: true,
							},
						}, nil
					default:
						return nil, errors.New("unexpected action: " + act)
					}
				}
				start := time.Now()
				status, data, err := r.handleCommand(ownerExcludedResendCommand, "*", []string{"owner", "701", "family", "ipv4/unicast"})
				elapsed := time.Since(start)
				require.NoError(t, err)
				require.Equal(t, statusDone, status)
				require.Equal(t, map[string]any{"refreshed-destinations": 1, "refused-destinations": 0}, data)
				require.Equal(t, ownerExcludedRetryDelay, elapsed)
				require.Equal(t, []string{"borr", "offer:1702", "ack", "eorr"}, events)
			})
		})

		t.Run("overtaken_until_budget_ends", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				r, _ := ownerExcludedSingleAuxFixture(t)
				setReplayTxSupport(r, true)
				sawEoRR := false
				offers := 0
				r.replaySendHook = func(_ context.Context, in rpc.UpdateRouteInput) (*rpc.UpdateRouteOutput, error) {
					if in.PeerMarker == peerMarkerEoRR {
						sawEoRR = true
					}
					if in.PeerMarker != "" {
						return &rpc.UpdateRouteOutput{}, nil
					}
					act, _ := in.Meta[bgptypes.ReplayActionMeta].(string)
					txID := parseReplayTxID(t, in)
					switch act {
					case replayControlActionOffer:
						offers++
						return &rpc.UpdateRouteOutput{
							ReplayResult: &rpc.ReplayResult{
								Phase: rpc.ReplayPhaseCancelled, TxID: txID,
								Destination: "192.0.2.70", DestinationSession: 42,
								Cut: 10, Digest: "ov03", StatusOnly: true,
							},
						}, nil
					case replayControlActionAck:
						return &rpc.UpdateRouteOutput{
							ReplayResult: &rpc.ReplayResult{
								Phase: rpc.ReplayPhaseCancelled, TxID: txID,
								Destination: "192.0.2.70", DestinationSession: 42,
								Cut: 10, Digest: "ov03", StatusOnly: true,
							},
						}, nil
					default:
						return nil, errors.New("unexpected action: " + act)
					}
				}
				start := time.Now()
				status, data, err := r.handleCommand(ownerExcludedResendCommand, "*", []string{"owner", "701", "family", "ipv4/unicast"})
				elapsed := time.Since(start)
				require.Error(t, err)
				require.Equal(t, statusError, status)
				require.Equal(t, map[string]any{"refreshed-destinations": 0, "refused-destinations": 1}, data)
				require.False(t, sawEoRR, "EoRR must not be sent when an overtaken row never settled")
				require.GreaterOrEqual(t, offers, 2)
				require.GreaterOrEqual(t, elapsed, rpc.CancellableRequestTimeout)

				rendered, parseErr := opererr.FromRendered(err.Error())
				require.NoError(t, parseErr)
				require.Contains(t, rendered.Problem(), "1 destination")
				require.Contains(t, rendered.Problem(), "ipv4/unicast")
				whyLines := strings.Split(rendered.Why(), "\n")
				require.Len(t, whyLines, 1)
				require.Contains(t, whyLines[0], "192.0.2.70")
				require.Contains(t, whyLines[0], "ipv4/unicast")
				require.Contains(t, whyLines[0], "198.51.101.0/24")
				require.Contains(t, whyLines[0], "no EoRR")
				require.Equal(t, "ze clear bgp rib out 192.0.2.70 ipv4/unicast", rendered.Fix())
			})
		})

		t.Run("clean_commit_no_wait", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				r, _ := ownerExcludedSingleAuxFixture(t)
				setReplayTxSupport(r, true)
				var events []string
				r.replaySendHook = func(_ context.Context, in rpc.UpdateRouteInput) (*rpc.UpdateRouteOutput, error) {
					if in.PeerMarker != "" {
						events = append(events, in.PeerMarker)
						return &rpc.UpdateRouteOutput{}, nil
					}
					act, _ := in.Meta[bgptypes.ReplayActionMeta].(string)
					txID := parseReplayTxID(t, in)
					switch act {
					case replayControlActionOffer:
						events = append(events, "offer")
						return &rpc.UpdateRouteOutput{
							ReplayResult: &rpc.ReplayResult{
								Phase: rpc.ReplayPhasePrepared, TxID: txID,
								Destination: "192.0.2.70", DestinationSession: 42,
								Cut: 10, Digest: "ok04", Candidate: candBody,
							},
						}, nil
					case replayControlActionCommit:
						events = append(events, "commit")
						return &rpc.UpdateRouteOutput{
							Announced: 1,
							ReplayResult: &rpc.ReplayResult{
								Phase: rpc.ReplayPhaseCommitted, TxID: txID,
								Destination: "192.0.2.70", DestinationSession: 42,
								Cut: 11, Digest: "ok04", FinalMessageID: 1702,
							},
						}, nil
					case replayControlActionAck:
						events = append(events, "ack")
						return &rpc.UpdateRouteOutput{
							ReplayResult: &rpc.ReplayResult{
								Phase: rpc.ReplayPhaseCancelled, TxID: txID,
								Destination: "192.0.2.70", DestinationSession: 42,
								Cut: 11, Digest: "ok04", StatusOnly: true,
							},
						}, nil
					default:
						return nil, errors.New("unexpected action: " + act)
					}
				}
				start := time.Now()
				status, data, err := r.handleCommand(ownerExcludedResendCommand, "*", []string{"owner", "701", "family", "ipv4/unicast"})
				elapsed := time.Since(start)
				require.NoError(t, err)
				require.Equal(t, statusDone, status)
				require.Equal(t, map[string]any{"refreshed-destinations": 1, "refused-destinations": 0}, data)
				require.Zero(t, elapsed)
				require.Equal(t, []string{"borr", "offer", "commit", "ack", "eorr"}, events)
			})
		})

		t.Run("destination_ends_during_wait", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				r, _ := ownerExcludedSingleAuxFixture(t)
				setReplayTxSupport(r, true)
				var events []string
				ackSeen := make(chan struct{})
				r.replaySendHook = func(_ context.Context, in rpc.UpdateRouteInput) (*rpc.UpdateRouteOutput, error) {
					if in.PeerMarker != "" {
						events = append(events, in.PeerMarker)
						return &rpc.UpdateRouteOutput{}, nil
					}
					act, _ := in.Meta[bgptypes.ReplayActionMeta].(string)
					txID := parseReplayTxID(t, in)
					switch act {
					case replayControlActionOffer:
						events = append(events, "offer")
						return &rpc.UpdateRouteOutput{
							ReplayResult: &rpc.ReplayResult{
								Phase: rpc.ReplayPhaseCancelled, TxID: txID,
								Destination: "192.0.2.70", DestinationSession: 42,
								Cut: 10, Digest: "ov05", StatusOnly: true,
							},
						}, nil
					case replayControlActionAck:
						events = append(events, "ack")
						close(ackSeen)
						return &rpc.UpdateRouteOutput{
							ReplayResult: &rpc.ReplayResult{
								Phase: rpc.ReplayPhaseCancelled, TxID: txID,
								Destination: "192.0.2.70", DestinationSession: 42,
								Cut: 10, Digest: "ov05", StatusOnly: true,
							},
						}, nil
					default:
						return nil, errors.New("unexpected action: " + act)
					}
				}
				ended := make(chan struct{})
				go func() {
					defer close(ended)
					<-ackSeen
					time.Sleep(ownerExcludedRetryDelay / 2)
					r.peerMu.Lock()
					r.peerMeta[702].refreshSession = 99
					r.peerMu.Unlock()
				}()
				status, data, err := r.handleCommand(ownerExcludedResendCommand, "*", []string{"owner", "701", "family", "ipv4/unicast"})
				<-ended
				require.Error(t, err)
				require.Equal(t, statusError, status)
				require.Equal(t, map[string]any{"refreshed-destinations": 0, "refused-destinations": 1}, data)
				require.Equal(t, []string{"borr", "offer", "ack"}, events, "no further request or EoRR may follow an ended destination")

				rendered, parseErr := opererr.FromRendered(err.Error())
				require.NoError(t, parseErr)
				require.Contains(t, rendered.Why(), "new session's initial advertisement")
				require.Equal(t, "ze show bgp peer 192.0.2.70 detail", rendered.Fix())
			})
		})
	})

	t.Run("non_transactional", func(t *testing.T) {
		t.Run("overtaken_then_updated_receipt", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				r, key := ownerExcludedSingleAuxFixture(t)
				setReplayTxSupport(r, false)
				var events []string
				warnedOnce := false
				r.replaySendHook = func(_ context.Context, in rpc.UpdateRouteInput) (*rpc.UpdateRouteOutput, error) {
					if in.PeerMarker != "" {
						events = append(events, in.PeerMarker)
						return &rpc.UpdateRouteOutput{}, nil
					}
					receipt, _ := in.Meta[bgptypes.SentOwnerMessageMeta].(string)
					events = append(events, "replay:"+receipt)
					if receipt == "1702" && !warnedOnce {
						warnedOnce = true
						r.peerMu.Lock()
						entry := r.ribOut[702][family.IPv4Unicast][key]
						entry.MsgID = 9102
						r.ribOut[702][family.IPv4Unicast][key] = entry
						r.peerMu.Unlock()
						return &rpc.UpdateRouteOutput{
							Announced: 1,
							Warnings:  []string{"bound replay skipped overtaken receipt"},
						}, nil
					}
					return &rpc.UpdateRouteOutput{Announced: 1}, nil
				}
				start := time.Now()
				status, data, err := r.handleCommand(ownerExcludedResendCommand, "*", []string{"owner", "701", "family", "ipv4/unicast"})
				elapsed := time.Since(start)
				require.NoError(t, err)
				require.Equal(t, statusDone, status)
				require.Equal(t, map[string]any{"refreshed-destinations": 1, "refused-destinations": 0}, data)
				require.Equal(t, ownerExcludedRetryDelay, elapsed)
				require.Equal(t, []string{"borr", "replay:1702", "replay:9102", "eorr"}, events)
			})
		})

		t.Run("row_removed_before_retry", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				r, key := ownerExcludedSingleAuxFixture(t)
				setReplayTxSupport(r, false)
				var events []string
				r.replaySendHook = func(_ context.Context, in rpc.UpdateRouteInput) (*rpc.UpdateRouteOutput, error) {
					if in.PeerMarker != "" {
						events = append(events, in.PeerMarker)
						return &rpc.UpdateRouteOutput{}, nil
					}
					receipt, _ := in.Meta[bgptypes.SentOwnerMessageMeta].(string)
					events = append(events, "replay:"+receipt)
					r.peerMu.Lock()
					if entry, exists := r.ribOut[702][family.IPv4Unicast][key]; exists {
						entry.release()
						delete(r.ribOut[702][family.IPv4Unicast], key)
					}
					r.peerMu.Unlock()
					return &rpc.UpdateRouteOutput{
						Announced: 1,
						Warnings:  []string{"bound replay skipped overtaken receipt"},
					}, nil
				}
				start := time.Now()
				status, data, err := r.handleCommand(ownerExcludedResendCommand, "*", []string{"owner", "701", "family", "ipv4/unicast"})
				elapsed := time.Since(start)
				require.NoError(t, err)
				require.Equal(t, statusDone, status)
				require.Equal(t, map[string]any{"refreshed-destinations": 1, "refused-destinations": 0}, data)
				require.Equal(t, ownerExcludedRetryDelay, elapsed)
				require.Equal(t, []string{"borr", "replay:1702", "eorr"}, events)
			})
		})

		t.Run("overtaken_until_budget_ends", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				r, _ := ownerExcludedSingleAuxFixture(t)
				setReplayTxSupport(r, false)
				sawEoRR := false
				replays := 0
				r.replaySendHook = func(_ context.Context, in rpc.UpdateRouteInput) (*rpc.UpdateRouteOutput, error) {
					if in.PeerMarker == peerMarkerEoRR {
						sawEoRR = true
					}
					if in.PeerMarker != "" {
						return &rpc.UpdateRouteOutput{}, nil
					}
					replays++
					return &rpc.UpdateRouteOutput{
						Announced: 1,
						Warnings:  []string{"bound replay skipped overtaken receipt"},
					}, nil
				}
				start := time.Now()
				status, data, err := r.handleCommand(ownerExcludedResendCommand, "*", []string{"owner", "701", "family", "ipv4/unicast"})
				elapsed := time.Since(start)
				require.Error(t, err)
				require.Equal(t, statusError, status)
				require.Equal(t, map[string]any{"refreshed-destinations": 0, "refused-destinations": 1}, data)
				require.False(t, sawEoRR, "EoRR must not be sent when warnings persist until budget expiry")
				require.GreaterOrEqual(t, replays, 2)
				require.GreaterOrEqual(t, elapsed, rpc.CancellableRequestTimeout)

				rendered, parseErr := opererr.FromRendered(err.Error())
				require.NoError(t, parseErr)
				require.Contains(t, rendered.Problem(), "1 destination")
				require.Contains(t, rendered.Problem(), "ipv4/unicast")
				whyLines := strings.Split(rendered.Why(), "\n")
				require.Len(t, whyLines, 1)
				require.Contains(t, whyLines[0], "192.0.2.70")
				require.Contains(t, whyLines[0], "ipv4/unicast")
				require.Contains(t, whyLines[0], "198.51.101.0/24")
				require.Contains(t, whyLines[0], "no EoRR")
				require.Equal(t, "ze clear bgp rib out 192.0.2.70 ipv4/unicast", rendered.Fix())
			})
		})

		t.Run("clean_answer_no_wait", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				r, _ := ownerExcludedSingleAuxFixture(t)
				setReplayTxSupport(r, false)
				var events []string
				r.replaySendHook = func(_ context.Context, in rpc.UpdateRouteInput) (*rpc.UpdateRouteOutput, error) {
					if in.PeerMarker != "" {
						events = append(events, in.PeerMarker)
						return &rpc.UpdateRouteOutput{}, nil
					}
					events = append(events, "replay")
					return &rpc.UpdateRouteOutput{Announced: 1}, nil
				}
				start := time.Now()
				status, data, err := r.handleCommand(ownerExcludedResendCommand, "*", []string{"owner", "701", "family", "ipv4/unicast"})
				elapsed := time.Since(start)
				require.NoError(t, err)
				require.Equal(t, statusDone, status)
				require.Equal(t, map[string]any{"refreshed-destinations": 1, "refused-destinations": 0}, data)
				require.Zero(t, elapsed)
				require.Equal(t, []string{"borr", "replay", "eorr"}, events)
			})
		})

		t.Run("destination_ends_during_wait", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				r, _ := ownerExcludedSingleAuxFixture(t)
				setReplayTxSupport(r, false)
				var events []string
				firstSeen := make(chan struct{})
				r.replaySendHook = func(_ context.Context, in rpc.UpdateRouteInput) (*rpc.UpdateRouteOutput, error) {
					if in.PeerMarker != "" {
						events = append(events, in.PeerMarker)
						return &rpc.UpdateRouteOutput{}, nil
					}
					events = append(events, "replay")
					close(firstSeen)
					return &rpc.UpdateRouteOutput{
						Announced: 1,
						Warnings:  []string{"bound replay skipped overtaken receipt"},
					}, nil
				}
				ended := make(chan struct{})
				go func() {
					defer close(ended)
					<-firstSeen
					time.Sleep(ownerExcludedRetryDelay / 2)
					r.peerMu.Lock()
					r.peerMeta[702].refreshSession = 99
					r.peerMu.Unlock()
				}()
				status, data, err := r.handleCommand(ownerExcludedResendCommand, "*", []string{"owner", "701", "family", "ipv4/unicast"})
				<-ended
				require.Error(t, err)
				require.Equal(t, statusError, status)
				require.Equal(t, map[string]any{"refreshed-destinations": 0, "refused-destinations": 1}, data)
				require.Equal(t, []string{"borr", "replay"}, events)

				rendered, parseErr := opererr.FromRendered(err.Error())
				require.NoError(t, parseErr)
				require.Contains(t, rendered.Why(), "new session's initial advertisement")
				require.Equal(t, "ze show bgp peer 192.0.2.70 detail", rendered.Fix())
			})
		})
	})
}

// TestOwnerExcludedResendOperatorErrorPrecedence proves all four AC-12 fix
// precedence rungs (i)-(iv) for groups (3) and (4) and confirms group (2)
// capture refusals preserve HEAD's ownerExcludedResendRefusal fix.
//
// VALIDATES: AC-12 (rib_resend_excluding_owner.go buildFailureError).
// PREVENTS: losing per-destination causes, misordering fix precedence, or
// changing group (2) capture refusals.
func TestOwnerExcludedResendOperatorErrorPrecedence(t *testing.T) {
	family.RegisterTestFamilies()

	t.Run("rung_i_fatal_dispatcher_precedes_live_failure", func(t *testing.T) {
		ctx := selectedDispatchContext(t)
		r := ownerExcludedResendFixture(t)
		d, err := newSelectedDispatch(ctx, func(_ context.Context, input rpc.SelectRoutesInput) (*rpc.SelectRoutesOutput, error) {
			return selectedDispatchAnswer(input, rpc.SelectedWritten), nil
		}, nil, nil)
		require.NoError(t, err)
		r.selectedDispatch = d
		t.Cleanup(func() { require.NoError(t, d.stop(ctx)) })
		require.NoError(t, d.setRefreshSender(func(_ context.Context, input rpc.SelectRefreshInput) (*rpc.SelectRefreshOutput, error) {
			return selectedRefreshReceipt(input), nil
		}))
		ordPeer := netip.MustParseAddr("192.0.2.79")
		r.peerUp[709] = true
		r.peerMeta[709] = &peerMetadata{Address: ordPeer, refreshOwner: 709, refreshSession: 49, refreshOrdinary: true}
		require.NoError(t, d.destinationOwnerUp(ordPeer, 709, 49))
		require.NoError(t, d.barrier(ctx))
		d.mu.Lock()
		d.failLocked(errors.New("selected worker crashed"))
		d.mu.Unlock()

		r.updateHook = func(string, map[string]any) {}
		r.updateRefuseHook = func(in rpc.UpdateRouteInput) error {
			if in.DestinationOwner == 702 {
				return errors.New("aux send refused")
			}
			return nil
		}

		status, data, cmdErr := r.handleCommand(ownerExcludedResendCommand, "*", []string{"owner", "701", "family", "ipv4/unicast"})
		require.Error(t, cmdErr)
		require.Equal(t, statusError, status)
		require.Equal(t, map[string]any{"refreshed-destinations": 1, "refused-destinations": 2}, data)

		rendered, parseErr := opererr.FromRendered(cmdErr.Error())
		require.NoError(t, parseErr)
		require.Contains(t, rendered.Problem(), "2 destinations")
		require.Contains(t, rendered.Problem(), "ipv4/unicast")
		whyLines := strings.Split(rendered.Why(), "\n")
		require.Len(t, whyLines, 2)
		require.Contains(t, whyLines[0], "192.0.2.70")
		require.Contains(t, whyLines[0], "aux send refused")
		require.Contains(t, whyLines[1], "192.0.2.79")
		require.Contains(t, whyLines[1], "selected worker crashed")
		require.Equal(t, r.advertiseRepair(), rendered.Fix())
	})

	t.Run("rung_ii_one_live_beside_one_ended_picks_live_peer", func(t *testing.T) {
		r := ownerExcludedResendFixture(t)
		r.updateHook = func(string, map[string]any) {}
		r.updateRefuseHook = func(in rpc.UpdateRouteInput) error {
			if in.DestinationOwner == 702 {
				r.peerMu.Lock()
				r.peerMeta[702].refreshSession = 99
				r.peerMu.Unlock()
				return nil
			}
			if in.DestinationOwner == 703 && in.PeerMarker == "" {
				return errors.New("transient peer write error")
			}
			return nil
		}

		status, data, cmdErr := r.handleCommand(ownerExcludedResendCommand, "*", []string{"owner", "701", "family", "ipv4/unicast"})
		require.Error(t, cmdErr)
		require.Equal(t, statusError, status)
		require.Equal(t, map[string]any{"refreshed-destinations": 0, "refused-destinations": 2}, data)

		rendered, parseErr := opererr.FromRendered(cmdErr.Error())
		require.NoError(t, parseErr)
		require.Contains(t, rendered.Problem(), "2 destinations")
		whyLines := strings.Split(rendered.Why(), "\n")
		require.Len(t, whyLines, 2)
		require.Contains(t, whyLines[0], "192.0.2.70")
		require.Contains(t, whyLines[0], "new session's initial advertisement")
		require.Contains(t, whyLines[1], "192.0.2.71")
		require.Contains(t, whyLines[1], "transient peer write error")
		require.Contains(t, whyLines[1], "no EoRR")
		require.Equal(t, "ze clear bgp rib out 192.0.2.71 ipv4/unicast", rendered.Fix())
	})

	t.Run("rung_iii_multiple_live_failures_repeats_typed_command", func(t *testing.T) {
		for _, tc := range []struct {
			name        string
			args        []string
			wantScope   string
			wantFixLine string
		}{
			{
				name:        "with_family",
				args:        []string{"owner", "701", "family", "ipv4/unicast"},
				wantScope:   "ipv4/unicast",
				wantFixLine: "ze clear bgp rib out-excluding-owner owner 701 family ipv4/unicast",
			},
			{
				name:        "all_families",
				args:        []string{"owner", "701"},
				wantScope:   "all families",
				wantFixLine: "ze clear bgp rib out-excluding-owner owner 701",
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				r := ownerExcludedResendFixture(t)
				r.updateHook = func(string, map[string]any) {}
				r.updateRefuseHook = func(in rpc.UpdateRouteInput) error {
					if in.PeerMarker == "" {
						return errors.New("write refused")
					}
					return nil
				}
				status, data, cmdErr := r.handleCommand(ownerExcludedResendCommand, "*", tc.args)
				require.Error(t, cmdErr)
				require.Equal(t, statusError, status)
				require.Equal(t, map[string]any{"refreshed-destinations": 0, "refused-destinations": 2}, data)

				rendered, parseErr := opererr.FromRendered(cmdErr.Error())
				require.NoError(t, parseErr)
				require.Contains(t, rendered.Problem(), "2 destinations")
				require.Contains(t, rendered.Problem(), tc.wantScope)
				require.Len(t, strings.Split(rendered.Why(), "\n"), 2)
				require.Equal(t, tc.wantFixLine, rendered.Fix())
			})
		}
	})

	t.Run("rung_iv_all_ended_sessions_picks_first_ended_peer", func(t *testing.T) {
		r := ownerExcludedResendFixture(t)
		r.updateHook = func(string, map[string]any) {}
		r.updateRefuseHook = func(in rpc.UpdateRouteInput) error {
			r.peerMu.Lock()
			r.peerMeta[in.DestinationOwner].refreshSession = 99
			r.peerMu.Unlock()
			return nil
		}
		status, data, cmdErr := r.handleCommand(ownerExcludedResendCommand, "*", []string{"owner", "701", "family", "ipv4/unicast"})
		require.Error(t, cmdErr)
		require.Equal(t, statusError, status)
		require.Equal(t, map[string]any{"refreshed-destinations": 0, "refused-destinations": 2}, data)

		rendered, parseErr := opererr.FromRendered(cmdErr.Error())
		require.NoError(t, parseErr)
		whyLines := strings.Split(rendered.Why(), "\n")
		require.Len(t, whyLines, 2)
		require.Contains(t, whyLines[0], "192.0.2.70")
		require.Contains(t, whyLines[0], "new session's initial advertisement")
		require.Contains(t, whyLines[1], "192.0.2.71")
		require.Contains(t, whyLines[1], "new session's initial advertisement")
		require.Equal(t, "ze show bgp peer 192.0.2.70 detail", rendered.Fix())
	})

	t.Run("group_2_capture_refusal_preserves_rib_status_fix", func(t *testing.T) {
		r := ownerExcludedResendFixture(t)
		r.peerMeta[702].refreshSession = 0
		status, _, cmdErr := r.handleCommand(ownerExcludedResendCommand, "*", []string{"owner", "701"})
		require.Error(t, cmdErr)
		require.Equal(t, statusError, status)
		rendered, parseErr := opererr.FromRendered(cmdErr.Error())
		require.NoError(t, parseErr)
		require.Equal(t, "ze show bgp rib status", rendered.Fix())
	})
}
