// Design: docs/guide/rpki.md -- an UPDATE in flight while validation starts still gets its verdict
// Related: rpki_reload.go -- replaceConfig and awaitDeliveredStored order the gate against delivery
// Related: rpki_reload_test.go -- startRPKIReloadReceiver owns the real Adj-RIB-In fixture

package rpki

import (
	"context"
	"encoding/hex"
	"errors"
	"net/netip"
	"slices"
	"testing"
	"time"

	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// activationUpdate is one UPDATE announcing 192.0.2.0/24 with AS_PATH
// [65001 64501], as the engine hands it to both plugins.
func activationUpdate(t *testing.T) (update *rpc.StructuredEvent, attributes string) {
	t.Helper()
	body := []byte{0, 0, 0, 24, 0x40, 1, 1, 0, 0x40, 2, 10, 2, 2,
		0, 0, 0xfd, 0xe9, 0, 0, 0xfb, 0xf5, 0x40, 3, 4, 192, 0, 2, 1, 24, 192, 0, 2}
	wu := wireu.NewWireUpdate(body, bgpctx.APIContextID)
	attrs, err := wu.Attrs()
	if err != nil {
		t.Fatal(err)
	}
	return &rpc.StructuredEvent{
		EventType: rpc.EventKindUpdate, PeerAddress: "192.0.2.1", PeerOwner: 1, ConnectionID: 1,
		PeerAS: rpc.RemoteASOf(65001), LocalAS: 65000, MessageID: 10,
		RawMessage: &bgptypes.RawMessage{MessageID: 10, RawBytes: body, WireUpdate: wu, AttrsWire: attrs},
	}, hex.EncodeToString(attrs.Packed())
}

// VALIDATES: an UPDATE the engine hands out while validation starts gets its
// verdict, whichever of the two plugins takes it in first.
// PREVENTS: the route staying pending until the validation timeout admits it
// unvalidated, with no rpki event, because bgp-rpki dropped the UPDATE while
// inactive and Adj-RIB-In stored it behind a gate that was already open
// (rpki-aspa-valid in the qemu nightly, 2026-12-17).
func TestRPKIActivationJudgesUpdateInFlight(t *testing.T) {
	for _, order := range []string{"store-behind-validator", "delivered-while-gate-opens"} {
		t.Run(order, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			adj := startRPKIReloadReceiver(t, ctx)
			rp, bridge := aspaRolePlugin(t, "provider")
			rp.active.Store(false)
			rp.cache.Add(makeVRP("192.0.2.0/24", 24, 64501))
			up := &rpc.StructuredEvent{
				EventType: rpc.EventKindState, State: rpc.SessionStateUp, Reason: rpc.ReasonAttached,
				PeerAddress: "192.0.2.1", PeerOwner: 1, ConnectionID: 1,
			}
			if err := adj.DeliverStructured([]any{up}); err != nil {
				t.Fatal(err)
			}
			rp.handleStructuredEvent(up)
			update, attributes := activationUpdate(t)

			published := 0
			bridge.SetEmitEvent(func(_, _, _, _, _ string) (int, error) {
				published++
				return 1, nil
			})
			bridge.SetBatchValidate(rpc.GetBatchValidator())
			judged := make(chan struct{})
			commands := 0
			bridge.SetDispatchCommandArgs(func(ctx context.Context, command string, args []string, peer string) (*rpc.DispatchCommandOutput, error) {
				out, err := adj.ExecuteCommand(ctx, "activation", command, args, peer, nil)
				if err != nil {
					return nil, err
				}
				// The store takes the UPDATE in only after it answered the first
				// command the activation sends under validationMu. The command
				// before it, sent with no lock held, only asks whether the store
				// answers (awaitStoreAnswer).
				commands++
				if commands == 2 {
					if err := adj.DeliverStructured([]any{update}); err != nil {
						return nil, err
					}
					if order == "delivered-while-gate-opens" {
						go func() {
							defer close(judged)
							rp.handleStructuredUpdate(update)
						}()
						// Validation is not active yet. A handler that decides on
						// that without the lock returns now and drops the UPDATE;
						// one that waits for the lock is still waiting, and the
						// activation goes on.
						select {
						case <-judged:
						case <-time.After(100 * time.Millisecond):
						}
					}
				}
				return &rpc.DispatchCommandOutput{Status: out.Status, Data: out.Data}, nil
			})
			if order == "store-behind-validator" {
				rp.handleStructuredUpdate(update)
				close(judged)
			}

			t.Cleanup(func() {
				rp.stopSessions()
				if rp.dataLease != nil {
					rp.dataLease.stop()
				}
			})
			if err := rp.replaceConfig(nil, oneCache(refusedPort(t))); err != nil {
				t.Fatal(err)
			}
			select {
			case <-judged:
			case <-ctx.Done():
				t.Fatal("the UPDATE delivered during activation was never handled")
			}
			if requests := drainRequests(rp.validateCh); len(requests) != 0 {
				rp.dispatchBatch(requests)
			}

			key := ribevents.ValidationRoute{Peer: netip.MustParseAddr("192.0.2.1"), PeerOwner: 1, ConnectionID: 1,
				Family: family.IPv4Unicast, Prefix: netip.MustParsePrefix("192.0.2.0/24")}
			assertRPKIReloadRoute(t, ctx, adj, key, true, ValidationValid, attributes)
			if published == 0 {
				t.Fatal("no rpki event was published for the UPDATE")
			}
		})
	}
}

type commandDispatch = func(context.Context, string, []string, string) (*rpc.DispatchCommandOutput, error)

// activationHarness is an inactive validator in front of the real Adj-RIB-In,
// with one established source and a VRP that makes activationUpdate's route
// Valid. forward sends a command to that store.
func activationHarness(t *testing.T, ctx context.Context) (rp *rPKIPlugin, adj, bridge *rpc.DirectBridge, forward commandDispatch) {
	t.Helper()
	adj = startRPKIReloadReceiver(t, ctx)
	rp, bridge = aspaRolePlugin(t, "provider")
	rp.active.Store(false)
	rp.cache.Add(makeVRP("192.0.2.0/24", 24, 64501))
	up := &rpc.StructuredEvent{
		EventType: rpc.EventKindState, State: rpc.SessionStateUp, Reason: rpc.ReasonAttached,
		PeerAddress: "192.0.2.1", PeerOwner: 1, ConnectionID: 1,
	}
	if err := adj.DeliverStructured([]any{up}); err != nil {
		t.Fatal(err)
	}
	rp.handleStructuredEvent(up)
	bridge.SetEmitEvent(func(_, _, _, _, _ string) (int, error) { return 1, nil })
	bridge.SetBatchValidate(rpc.GetBatchValidator())
	t.Cleanup(func() {
		rp.stopSessions()
		if rp.dataLease != nil {
			rp.dataLease.stop()
		}
	})
	forward = func(ctx context.Context, command string, args []string, peer string) (*rpc.DispatchCommandOutput, error) {
		out, err := adj.ExecuteCommand(ctx, "activation", command, args, peer, nil)
		if err != nil {
			return nil, err
		}
		return &rpc.DispatchCommandOutput{Status: out.Status, Data: out.Data}, nil
	}
	return rp, adj, bridge, forward
}

// VALIDATES: validation starts within the catch-up bound when the store never
// confirms an UPDATE already delivered, whether it refuses the progress query
// or never answers it.
// PREVENTS: one progress query holding validationMu, and every peer behind it,
// for the whole transition bound, and a refused query leaving validation off.
func TestRPKIActivationBoundsItsWaitForTheStore(t *testing.T) {
	for _, store := range []string{"refuses", "never-answers"} {
		t.Run(store, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), replaceConfigMax)
			defer cancel()
			rp, _, bridge, forward := activationHarness(t, ctx)
			// A bridge whose plugin loop takes no command: what the engine hands
			// a command to while the store is stuck.
			stuck := rpc.NewDirectBridge()
			stuck.SetExecuteCommand(func(string, string, []string, string, []rpc.PipeOperation) (*rpc.ExecuteCommandOutput, error) {
				return nil, errors.New("the stuck store ran a command")
			})
			stuck.SetReady()
			queries := 0
			bridge.SetDispatchCommandArgs(func(ctx context.Context, command string, args []string, peer string) (*rpc.DispatchCommandOutput, error) {
				if command != ribevents.ReplayRoutesCommand || args[len(args)-1] == "[]" {
					return forward(ctx, command, args, peer)
				}
				queries++
				if store == "refuses" {
					return nil, errors.New("progress names a different original address")
				}
				_, err := stuck.ExecuteCommand(ctx, "stuck", command, args, peer, nil)
				return nil, err
			})
			update, _ := activationUpdate(t)
			rp.handleStructuredUpdate(update)

			start := time.Now()
			if err := rp.replaceConfig(nil, oneCache(refusedPort(t))); err != nil {
				t.Fatalf("validation did not start: %v", err)
			}
			if elapsed := time.Since(start); elapsed > 5*time.Second {
				t.Fatalf("validation started after %s, want about %s", elapsed, storeCatchUpMax)
			}
			if queries == 0 {
				t.Fatal("the activation never asked for the store's progress")
			}
			if !rp.active.Load() {
				t.Fatal("validation is not active")
			}
		})
	}
}

// VALIDATES: a policy change with Adj-RIB-In not running asks it once, is
// refused, and the restore of the previous policy asks it once more, each
// without waiting for the UPDATE the store never confirmed.
// PREVENTS: a question every poll for the whole catch-up bound, each one logged
// as an error and accounted by the engine, with every peer held meanwhile.
func TestRPKIActivationDoesNotPollAnAbsentStore(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), replaceConfigMax)
	defer cancel()
	rp, _, bridge, forward := activationHarness(t, ctx)
	bridge.SetDispatchCommandArgs(forward)
	accept := oneCache(refusedPort(t))
	accept.OriginInvalidAction = ASPAPolicyAccept
	if err := rp.replaceConfig(nil, accept); err != nil {
		t.Fatal(err)
	}
	update, _ := activationUpdate(t)
	rp.handleStructuredUpdate(update)

	// The engine's own refusal of a command whose plugin is not running.
	server, err := pluginserver.NewServer(&pluginserver.ServerConfig{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	var sent []string
	bridge.SetDispatchCommandArgs(func(_ context.Context, command string, args []string, peer string) (*rpc.DispatchCommandOutput, error) {
		sent = append(sent, command)
		_, err := server.Dispatcher().ForwardToPlugin(&plugindispatch.CommandContext{Server: server}, command, args, peer)
		if err == nil {
			return nil, errors.New("a server with no plugin answered " + command)
		}
		return nil, err
	})
	const enable = "request bgp adj-rib-in enable-validation"
	reject := *accept
	reject.OriginInvalidAction = ASPAPolicyReject
	for _, change := range []struct {
		name string
		run  func() error
	}{
		{"change", func() error { return rp.replaceConfig(accept, &reject) }},
		{"restore", func() error { return rp.restoreConfig(&reject, accept) }},
	} {
		sent = nil
		start := time.Now()
		if err := change.run(); err == nil {
			t.Fatalf("%s: validation started with no store", change.name)
		}
		if elapsed := time.Since(start); elapsed >= storeCatchUpMax {
			t.Errorf("%s: refused after %s, the whole catch-up bound", change.name, elapsed)
		}
		if want := []string{ribevents.ReplayRoutesCommand, enable}; !slices.Equal(sent, want) {
			t.Errorf("%s: sent %d commands %q, want %q", change.name, len(sent), sent, want)
		}
	}
}

// VALIDATES: an UPDATE is taken in while the store is busy with another command
// when validation starts, and its route still gets its verdict.
// PREVENTS: every peer stalled for as long as a busy store takes to answer.
func TestRPKIActivationHoldsNoPeerWhileTheStoreIsBusy(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), replaceConfigMax)
	defer cancel()
	rp, adj, bridge, forward := activationHarness(t, ctx)
	busy, release := make(chan struct{}), make(chan struct{})
	first := true
	bridge.SetDispatchCommandArgs(func(ctx context.Context, command string, args []string, peer string) (*rpc.DispatchCommandOutput, error) {
		if first {
			first = false
			close(busy)
			<-release
		}
		return forward(ctx, command, args, peer)
	})
	activated := make(chan error, 1)
	next := oneCache(refusedPort(t))
	go func() { activated <- rp.replaceConfig(nil, next) }()
	<-busy

	update, attributes := activationUpdate(t)
	taken := make(chan struct{})
	go func() {
		defer close(taken)
		rp.handleStructuredUpdate(update)
	}()
	held := false
	select {
	case <-taken:
	case <-time.After(5 * time.Second):
		held = true
	}
	if err := adj.DeliverStructured([]any{update}); err != nil {
		t.Error(err)
	}
	close(release)
	if err := <-activated; err != nil {
		t.Fatal(err)
	}
	<-taken
	if held {
		t.Fatal("the UPDATE waited for the busy store")
	}
	if requests := drainRequests(rp.validateCh); len(requests) != 0 {
		rp.dispatchBatch(requests)
	}
	key := ribevents.ValidationRoute{Peer: netip.MustParseAddr("192.0.2.1"), PeerOwner: 1, ConnectionID: 1,
		Family: family.IPv4Unicast, Prefix: netip.MustParsePrefix("192.0.2.0/24")}
	assertRPKIReloadRoute(t, ctx, adj, key, true, ValidationValid, attributes)
}
