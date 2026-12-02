// Design: docs/architecture/api/process-protocol.md -- plugin state transport parity.
package server

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/config/storage"
	plugin "github.com/ze-software/ze/internal/component/plugin"
	plugipc "github.com/ze-software/ze/internal/component/plugin/ipc"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/core/statestore"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
	"github.com/ze-software/ze/pkg/zefs"
)

func stateRPCClient(t *testing.T, direct bool) *sdk.Plugin {
	t.Helper()
	const owner = "state-rpc-test"
	statestore.RegisterPluginKeys(owner, zefs.KeyOSPFAuthBootCount, zefs.KeyOSPFGRFact)
	return stateRPCClientAs(t, direct, owner)
}

// stateRPCClientAs connects an SDK plugin named owner to a state dispatcher,
// over the socket (direct false) or DirectBridge (direct true). The caller
// registers the grants owner holds.
func stateRPCClientAs(t *testing.T, direct bool, owner string) *sdk.Plugin {
	t.Helper()
	s := &Server{}
	s.ctx, s.cancel = context.WithCancel(context.Background())
	t.Cleanup(s.cancel)
	proc := process.NewProcess(plugin.PluginConfig{Name: owner, CompiledPlugin: owner, Internal: true})
	proc.SetRegistration(&plugin.PluginRegistration{
		Sends: []rpc.MessageSendDecl{
			{Message: busMsgSystemRIBInstall},
			{Message: busMsgSystemRIBMetrics},
		},
	})
	client, engine := net.Pipe()
	conn := client
	if direct {
		bridge := rpc.NewDirectBridge()
		bridge.SetDeliverEvents(func([]string) error { return nil })
		bridge.SetDispatchRPC(func(ctx context.Context, method string, params json.RawMessage) (json.RawMessage, error) {
			return s.dispatchPluginRPCDirect(ctx, proc, method, params)
		})
		bridge.SetReady()
		conn = rpc.NewBridgedConn(client, bridge)
	}
	p := sdk.NewWithConn(owner, conn)
	done := make(chan struct{})
	if direct {
		close(done)
	} else {
		pc := plugipc.NewPluginConn(engine, engine)
		proc.SetConn(pc)
		go func() {
			defer close(done)
			for {
				req, err := pc.ReadRequest(s.ctx)
				if err != nil {
					return
				}
				s.serveEngineOpJSON(proc, pc, req, lookupEngineOp(req.Method))
			}
		}()
	}
	t.Cleanup(func() {
		if err := p.Close(); err != nil {
			t.Error(err)
		}
		if err := engine.Close(); err != nil {
			t.Error(err)
		}
		<-done
	})
	return p
}

// stateRPCContext bounds the state round trips by the test binary's own
// deadline, less a margin that leaves time to report the failing line rather
// than the binary's timeout panic. It is a hang guard and asserts no latency.
// Every state write is durable, committed through a file sync barrier.
// Measured under -race on a host saturated with fsync writers, those syncs
// took 99.9% of the round trip (dispatch and transport stayed near 5ms), so
// the round trips outran the fixed five seconds this replaced, on both
// transports.
func stateRPCContext(t *testing.T) (context.Context, context.CancelFunc) {
	t.Helper()
	const reportMargin = 5 * time.Second
	deadline, ok := t.Deadline()
	if !ok {
		// -timeout=0: the operator turned the binary's hang guard off.
		return context.WithCancel(t.Context())
	}
	remaining := time.Until(deadline)
	if remaining <= reportMargin {
		// Less than the margin is left: subtracting it would hand the round
		// trips an expired context, which fails the first call like a hang.
		// Half of what remains still leaves the other half to report.
		return context.WithTimeout(t.Context(), remaining/2)
	}
	return context.WithDeadline(t.Context(), deadline.Add(-reportMargin))
}

func requireStateStatus(t *testing.T, err error, want rpc.StateStatus) {
	t.Helper()
	var stateErr *rpc.StateError
	if !errors.As(err, &stateErr) {
		t.Fatalf("state error = %v, want %s", err, want)
	}
	if stateErr.Status != want {
		t.Fatalf("state status = %s, want %s", stateErr.Status, want)
	}
}

// Both transports must expose persisted bytes and explicit failures. The owner
// grant must protect credentials even when a plugin supplies a valid raw key.
func TestPluginStateTransportParity(t *testing.T) {
	for _, direct := range []bool{false, true} {
		name := "socket"
		if direct {
			name = "direct"
		}
		t.Run(name, func(t *testing.T) {
			p := stateRPCClient(t, direct)
			// The store is created before the round trips start, so a
			// failure in its creation is reported as such and never as an
			// RPC answer.
			statestore.SetStore(nil)
			t.Cleanup(func() { statestore.SetStore(nil) })
			dir := t.TempDir()
			store, err := storage.Create(dir)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				statestore.SetStore(nil)
				if err := store.Close(); err != nil {
					t.Error(err)
				}
			})
			ctx, cancel := stateRPCContext(t)
			defer cancel()
			key := zefs.KeyOSPFAuthBootCount.Key()
			requireStateStatus(t, p.StatePut(ctx, key, []byte{1}), rpc.StateUnavailable)
			_, _, err = p.StateGet(ctx, key)
			requireStateStatus(t, err, rpc.StateUnavailable)
			statestore.SetStore(store)
			if _, found, err := p.StateGet(ctx, key); err != nil || found {
				t.Fatalf("absent key: found=%v error=%v", found, err)
			}
			if err := p.StatePut(ctx, key, []byte{0, 0, 0, 9}); err != nil {
				t.Fatal(err)
			}
			if value, err := p.StateIncrement(ctx, key); err != nil || value != 10 {
				t.Fatalf("increment: value=%d error=%v", value, err)
			}
			data, found, err := p.StateGet(ctx, key)
			if err != nil || !found || string(data) != "\x00\x00\x00\x0a" {
				t.Fatalf("read persisted counter: data=%x found=%v error=%v", data, found, err)
			}
			keys, err := p.StateList(ctx, "meta/ospf/")
			if err != nil || len(keys) != 1 || keys[0] != key {
				t.Fatalf("owned list: %v %v", keys, err)
			}
			if _, _, err := p.StateGet(ctx, "meta/auth/local/password"); err == nil {
				t.Fatal("plugin read credentials outside its grant")
			}
			if err := p.StatePut(ctx, key, []byte{1}); err != nil {
				t.Fatal(err)
			}
			_, err = p.StateIncrement(ctx, key)
			requireStateStatus(t, err, rpc.StateCorrupt)
			if err := p.StateRemove(ctx, key); err != nil {
				t.Fatal(err)
			}
			if _, found, err := p.StateGet(ctx, key); err != nil || found {
				t.Fatalf("remove: %v %v", found, err)
			}
			statestore.SetStore(corruptStateStore{Storage: store})
			_, _, err = p.StateGet(ctx, key)
			requireStateStatus(t, err, rpc.StateCorrupt)
			readonly, err := storage.OpenReadOnly(dir, dir)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				statestore.SetStore(nil)
				if err := readonly.Close(); err != nil {
					t.Error(err)
				}
			})
			statestore.SetStore(readonly)
			requireStateStatus(t, p.StatePut(ctx, key, []byte{1}), rpc.StatePersistFailed)
			canceled, stop := context.WithCancel(ctx)
			stop()
			if err := p.StatePut(canceled, key, nil); !errors.Is(err, context.Canceled) {
				t.Fatalf("cancellation: %v", err)
			}
		})
	}
}

type corruptStateStore struct{ storage.Storage }

func (corruptStateStore) ReadKey(string) ([]byte, error) {
	return nil, storage.ErrCorrupt
}
