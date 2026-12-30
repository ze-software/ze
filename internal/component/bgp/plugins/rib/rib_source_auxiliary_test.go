// Design: docs/architecture/plugin/rib-storage-design.md -- captured auxiliary source output debt.
package rib

import (
	"errors"
	"net/netip"
	"strconv"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/format"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	pluginapi "github.com/ze-software/ze/internal/component/plugin"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/bgp/msgtype"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// With no ordinary selected worker, the real registered purge/release and
// safety expiry must join their captured auxiliary SDK writer before releasing
// the original source lease. Same-address and same-owner successor routes stay
// useful. A missing source/output join makes this whole question go red.
// MUTATION: omit holdPhysicalSentOutput in removePhysicalSource; the held or
// unknown auxiliary output then ceases to protect its original source receipt.
func TestGRSourceAuxiliaryOutputOwnsOriginalLease(t *testing.T) {
	for _, native := range []bool{false, true} {
		for _, operation := range []string{"purge-stale", "release-routes", "expiry"} {
			for _, mode := range []string{"joined", "not-dispatched", "unknown", "session-retired", "retired-without-cause"} {
				// Only the engine's typed answer proves that the destination's Session
				// is over. The same words with no cause leave the outcome unknown.
				unknown := mode == "unknown" || mode == "retired-without-cause"
				t.Run(strconv.FormatBool(native)+"/"+operation+"/"+mode, func(t *testing.T) {
					ctx := selectedDispatchContext(t)
					entered, unblock := make(chan rpc.UpdateRouteInput, 1), make(chan struct{})
					var once sync.Once
					var mu sync.Mutex
					attempts := 0
					writer := func(input rpc.UpdateRouteInput) (*rpc.UpdateRouteOutput, error) {
						mu.Lock()
						attempts++
						mu.Unlock()
						entered <- input
						<-unblock
						switch mode {
						case "unknown":
							return nil, errors.New("original auxiliary writer completion is unknown")
						case "session-retired":
							return &rpc.UpdateRouteOutput{Failure: rpc.ErrTargetSessionRetired.Error(),
								FailureCause: rpc.UpdateRouteFailureTargetRetired}, nil
						case "retired-without-cause":
							return &rpc.UpdateRouteOutput{Failure: rpc.ErrTargetSessionRetired.Error()}, nil
						}
						return &rpc.UpdateRouteOutput{Withdrawn: 1}, nil
					}
					r, calls := sourceLeaseTestRIBWithOutput(t, native, true, writer)
					if mode == "not-dispatched" {
						var refusal sync.Once
						r.updateRefuseHook = func(rpc.UpdateRouteInput) error {
							var refused error
							refusal.Do(func() {
								refused = rpc.CachedWriteNotDispatched(errors.New("local auxiliary request was not dispatched"))
							})
							return refused
						}
					}
					source := netip.MustParseAddr("192.0.2.251")
					grSourceCommandRoute(t, r, source, 1270, 41, 8270, 70, nil)
					grSourceCommandRoute(t, r, source, 1271, 51, 8271, 71, nil)
					grSourceCommandRun(t, r, "retain-routes", 1270, 41, "on-down", "families", "ipv4/unicast")
					grSourceCommandRun(t, r, "mark-stale", 1270, 41, "restart-time", "0")
					grSourceCommandRoute(t, r, source, 1270, 42, 8272, 72, nil)
					grAuxSent(t, r, !native, 2270, 91, 1270, 41, 9270, 170, 70)
					grAuxSent(t, r, !native, 2271, 92, 1271, 51, 9271, 171, 71)
					grAuxSent(t, r, !native, 2270, 91, 1270, 42, 9272, 172, 72)
					// Current metadata deliberately names another session. The
					// old SENT projection, not this lookup, owns withdrawal.
					r.peerMeta[2270].Session = 93
					state := r.grState[1270]
					done := make(chan error, 1)
					joined := false
					t.Cleanup(func() {
						once.Do(func() { close(unblock) })
						if !joined {
							if err := selectedDispatchAwait(t, ctx, done); err != nil {
								t.Logf("joined the goroutine of an aborted run, which returned: %v", err)
							}
						}
						// Unknown debt is intentionally retained until owner
						// shutdown; fixture teardown MUST NOT manufacture join.
						r.sourceLeases.stop()
						r.sourceLeases = nil
						r.ribOut.ReleaseAll()
					})
					go func() {
						if operation == "expiry" {
							r.autoExpireStale(1270, state)
							done <- nil
							return
						}
						_, _, err := r.handleCommand("request bgp rib source "+operation, "*", []string{"owner", "1270", "connection", "41"})
						done <- err
					}()
					captured := selectedDispatchAwait(t, ctx, entered)
					require.Equal(t, uint64(2270), captured.DestinationOwner)
					require.Equal(t, uint64(91), captured.DestinationSession)
					require.Positive(t, captured.DeadlineMS)
					require.Equal(t, "170", captured.Meta[bgptypes.SentOwnerMessageMeta])
					require.Contains(t, captured.Command, "70.0.0.0/8")
					require.Zero(t, calls.count(rpc.SourceLeaseRelease, 8270), "held auxiliary final output still owns the source lease")
					once.Do(func() { close(unblock) })
					result := selectedDispatchAwait(t, ctx, done)
					joined = true
					if unknown {
						if operation != "expiry" {
							require.Error(t, result)
						}
						require.Error(t, r.sourceLeases.settle(ctx), "a second call cannot convert an unknown original completion into proof")
						require.Zero(t, calls.count(rpc.SourceLeaseRelease, 8270))
						mu.Lock()
						observed := attempts
						mu.Unlock()
						require.Equal(t, 1, observed, "unknown original write must not be blindly retried")
					} else {
						if mode == "not-dispatched" {
							if operation != "expiry" {
								require.Error(t, result, "the first local refusal remains reported")
							}
						} else {
							require.NoError(t, result)
						}
						require.NoError(t, r.sourceLeases.settle(ctx))
						require.Equal(t, 1, calls.count(rpc.SourceLeaseRelease, 8270))
					}
					sameAddress := grSourceCommandRead(t, r, 1271, 71)
					require.Equal(t, uint64(51), sameAddress.SourceConnectionID())
					successor := grSourceCommandRead(t, r, 1270, 72)
					require.Equal(t, uint64(42), successor.SourceConnectionID())
					require.Contains(t, testRibOutFamilySnapshot(&r.ribOut, 2271, family.IPv4Unicast), ribOutKey{Prefix: netip.MustParsePrefix("71.0.0.0/8")})
					require.Contains(t, testRibOutFamilySnapshot(&r.ribOut, 2270, family.IPv4Unicast), ribOutKey{Prefix: netip.MustParsePrefix("72.0.0.0/8")})
					require.Zero(t, calls.count(rpc.SourceLeaseRelease, 8271))
					require.Zero(t, calls.count(rpc.SourceLeaseRelease, 8272))
				})
			}
		}
	}
}

// TestRemovedPathTakesOlderSentCopy ends the retention of a route whose last change
// one destination was not sent.
//
// VALIDATES: the destination that was sent an older version of the removed path loses
// it, also when an earlier connection of the peer received that version. A copy of a
// newer version stays, and so do the copies of other paths and of other peers.
// PREVENTS: a destination left on a dead route, with nothing in Ze to remove it.
// MUTATION: removedReceivedPaths.ended answers names; the older copies then stay.
// MUTATION: matchesSentThrough asks for the same connection; the copy that the earlier
// connection received then stays after both source commands and the expiry.
// MUTATION: ended answers true for each removed path; the newer copy is then withdrawn.
func TestRemovedPathTakesOlderSentCopy(t *testing.T) {
	const source, other, destination, session = uint64(1290), uint64(1291), uint64(2290), uint64(94)
	address := netip.MustParseAddr("192.0.2.236")
	for _, jsonRail := range []bool{false, true} {
		for _, operation := range []string{"purge-stale", "release-routes", "expiry", "operator purge"} {
			for _, tc := range []struct {
				name             string
				connection, sent uint64 // The connection and the received message of the sent copy.
				withdrawn        bool
			}{
				{"the removed version", 42, 9292, true},
				{"an older version of the same connection", 42, 9291, true},
				{"an older version of an earlier connection", 41, 9290, true},
				{"a newer version of the next connection", 43, 9293, false},
			} {
				t.Run(strconv.FormatBool(jsonRail)+"/"+operation+"/"+tc.name, func(t *testing.T) {
					var mu sync.Mutex
					var receipts []any
					r, _ := sourceLeaseTestRIBWithOutput(t, true, true, func(input rpc.UpdateRouteInput) (*rpc.UpdateRouteOutput, error) {
						mu.Lock()
						defer mu.Unlock()
						receipts = append(receipts, input.Meta[bgptypes.SentOwnerMessageMeta])
						return &rpc.UpdateRouteOutput{Withdrawn: 1}, nil
					})
					t.Cleanup(r.ribOut.ReleaseAll)
					// The store holds message 9292 of connection 42 for 80.0.0.0/8.
					grSourceCommandRoute(t, r, address, source, 42, 8292, 80, nil)
					grSourceCommandRoute(t, r, address, other, 51, 8295, 80, nil)
					r.peerMeta[source] = &peerMetadata{Address: address, ConnectionID: 42, Session: 8292}
					grSourceCommandRun(t, r, "retain-routes", source, 42, "on-down", "families", "ipv4/unicast")
					grSourceCommandRun(t, r, "mark-stale", source, 42, "restart-time", "120")
					grAuxSent(t, r, jsonRail, destination, session, source, tc.connection, tc.sent, 180, 80)
					grAuxSent(t, r, jsonRail, destination+1, session, other, 51, 9295, 181, 80)
					grAuxSent(t, r, jsonRail, destination, session, source, 42, 9289, 182, 81) // Its path was not removed.

					switch operation {
					case "expiry":
						r.autoExpireStale(source, r.grState[source])
					case "operator purge":
						// The two peers share the address, and the route of the other one is fresh.
						status, _, err := r.handleCommand("request bgp rib purge-stale", "*", []string{address.String()})
						require.NoError(t, err)
						require.Equal(t, statusDone, status)
					default:
						grSourceCommandRun(t, r, operation, source, 42)
					}

					route := ribOutKey{Prefix: netip.MustParsePrefix("80.0.0.0/8")}
					mu.Lock()
					defer mu.Unlock()
					if tc.withdrawn {
						require.Equal(t, []any{"180"}, receipts, "the withdrawal names the copy the destination was sent")
						require.NotContains(t, testRibOutFamilySnapshot(&r.ribOut, destination, family.IPv4Unicast), route)
					} else {
						require.Empty(t, receipts)
						require.Contains(t, testRibOutFamilySnapshot(&r.ribOut, destination, family.IPv4Unicast), route)
					}
					require.Contains(t, testRibOutFamilySnapshot(&r.ribOut, destination+1, family.IPv4Unicast), route)
					require.Contains(t, testRibOutFamilySnapshot(&r.ribOut, destination, family.IPv4Unicast),
						ribOutKey{Prefix: netip.MustParsePrefix("81.0.0.0/8")})
				})
			}
		}
	}
}

// TestCleanupWithoutRoutesIsNotRefused purges a lost connection that holds no
// received route any more, while a destination still holds a copy of one.
//
// VALIDATES: the purge at the End-of-RIB succeeds when the returned peer sent its
// routes again, the last route of the lost connection released its lease, and the sent
// event of the new version still waits. It also succeeds for a connection that
// delivered nothing, beside an earlier one that is still retained. The copies stay.
// PREVENTS: "Original auxiliary output has no pending source lease" at an End-of-RIB,
// which leaves the cleanup of bgp-gr reported as failed.
// MUTATION: physicalSentOutputReadyLocked asks no physicalSourceHasRoutesLocked; both
// purges are then refused.
func TestCleanupWithoutRoutesIsNotRefused(t *testing.T) {
	const source, destination, session = uint64(1292), uint64(2292), uint64(95)
	address := netip.MustParseAddr("192.0.2.237")
	route := ribOutKey{Prefix: netip.MustParsePrefix("80.0.0.0/8")}
	lost := ribPhysicalSource{owner: source, connection: 42}
	fixture := func(t *testing.T) (*RIBManager, *sourceLeaseCalls) {
		t.Helper()
		r, calls := sourceLeaseTestRIBWithOutput(t, true, true, func(rpc.UpdateRouteInput) (*rpc.UpdateRouteOutput, error) {
			return nil, errors.New("the purge of a connection without routes wrote to a destination")
		})
		t.Cleanup(r.ribOut.ReleaseAll)
		return r, calls
	}
	for _, jsonRail := range []bool{false, true} {
		t.Run(strconv.FormatBool(jsonRail)+"/the peer sent its route again", func(t *testing.T) {
			r, calls := fixture(t)
			grSourceCommandRoute(t, r, address, source, 42, 8292, 80, nil)
			grSourceCommandRun(t, r, "retain-routes", source, 42, "on-down", "families", "ipv4/unicast")
			grSourceCommandRun(t, r, "mark-stale", source, 42, "restart-time", "120")
			grAuxSent(t, r, jsonRail, destination, session, source, 42, 9292, 180, 80)
			grSourceCommandRoute(t, r, address, source, 43, 8293, 80, nil)
			require.NoError(t, r.sourceLeases.settle(t.Context()))
			require.Equal(t, 1, calls.count(rpc.SourceLeaseRelease, 8292), "control: the replaced route released the lease")
			require.Empty(t, r.sourceLeases.receiptsForPhysical(lost))

			grSourceCommandRun(t, r, "purge-stale", source, 42, "family", "ipv4/unicast")

			fresh := grSourceCommandRead(t, r, source, 80)
			require.Equal(t, uint64(43), fresh.SourceConnectionID())
			require.Contains(t, testRibOutFamilySnapshot(&r.ribOut, destination, family.IPv4Unicast), route)
			require.Zero(t, calls.count(rpc.SourceLeaseRelease, 8293))
		})
		t.Run(strconv.FormatBool(jsonRail)+"/an earlier connection is still retained", func(t *testing.T) {
			r, calls := fixture(t)
			grSourceCommandRoute(t, r, address, source, 41, 8291, 80, nil)
			grSourceCommandRun(t, r, "retain-routes", source, 41, "on-down", "families", "ipv4/unicast")
			grSourceCommandRun(t, r, "mark-stale", source, 41, "restart-time", "120")
			grAuxSent(t, r, jsonRail, destination, session, source, 41, 9291, 180, 80)
			r.peerMeta[source] = &peerMetadata{Address: address, ConnectionID: 42, Session: 8292}
			grSourceCommandRun(t, r, "retain-routes", source, 42, "on-down", "families", "ipv4/unicast")
			require.Empty(t, r.sourceLeases.receiptsForPhysical(lost), "control: the second connection delivered nothing")

			grSourceCommandRun(t, r, "purge-stale", source, 42, "family", "ipv4/unicast")

			retained := grSourceCommandRead(t, r, source, 80)
			require.Equal(t, uint64(41), retained.SourceConnectionID())
			require.Contains(t, testRibOutFamilySnapshot(&r.ribOut, destination, family.IPv4Unicast), route)
			require.Zero(t, calls.count(rpc.SourceLeaseRelease, 8291))
		})
	}
}

// grAuxSent publishes a real SENT event through the native or full-JSON
// constructor. No current destination metadata supplies its captured session.
func grAuxSent(t *testing.T, r *RIBManager, jsonRail bool, destination, session, source, connection, receipt, message uint64, prefix byte) {
	t.Helper()
	address := netip.MustParseAddr("192.0.2.252")
	attrs := unicastAttrs([4]byte{192, 0, 2, 1}, 30, 100)
	body := append([]byte{0, 0, byte(len(attrs) >> 8), byte(len(attrs))}, attrs...)
	body = append(body, 8, prefix)
	encoding, err := bgpctx.Registry.Register(bgpctx.EncodingContextForASN4(true))
	require.NoError(t, err)
	update := wireu.NewWireUpdate(body, encoding)
	aw, err := update.Attrs()
	require.NoError(t, err)
	msg := bgptypes.RawMessage{Type: msgtype.TypeUPDATE, Direction: rpc.DirectionSent, MessageID: message,
		SourceOwner: source, SourceConnectionID: connection, SourceReceipt: receipt - 1000, SourceMessageID: receipt,
		RawBytes: body, WireUpdate: update, AttrsWire: aw}
	r.peerMeta[destination] = &peerMetadata{Address: address, Session: session}
	if jsonRail {
		peer := pluginapi.PeerInfo{PeerOwner: destination, DestinationSession: session, Address: address}
		event, err := parseEvent(format.AppendSentMessage(nil, &peer, &msg, bgptypes.ContentConfig{Encoding: pluginapi.EncodingJSON, Format: pluginapi.FormatFull}))
		require.NoError(t, err)
		r.handleSent(event)
		return
	}
	r.handleSentStructured(&rpc.StructuredEvent{PeerOwner: destination, DestinationSession: session, PeerAddress: address.String(), MessageID: message, RawMessage: &msg})
}
