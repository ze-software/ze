// Design: docs/architecture/resolve.md -- forked plugin DNS lookup registration
// Related: sdk.go -- Plugin.Run installs p.ResolveDNS for forked plugins only
// Related: sdk_engine.go -- Plugin.ResolveDNS engine RPC

package sdk

import (
	"context"
	"encoding/json"
	"net"
	"net/netip"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/network"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestSDKRegistersTheHubLookup proves that a forked external plugin registers
// its ResolveDNS RPC client into internal/core/network so network.LookupHost
// asks the hub and restores the slot on shutdown, while an in-process plugin
// leaves the daemon's registered DNS client untouched.
//
// VALIDATES: spec-names-never-through-resolv-conf AC-7 -- a forked plugin
// resolves names through the hub's single DNS client, and an in-process plugin
// registers nothing.
// PREVENTS: a forked plugin failing closed on LookupHost or an in-process
// plugin overwriting or clearing the daemon's hub DNS client on shutdown.
func TestSDKRegistersTheHubLookup(t *testing.T) {
	t.Run("forked external plugin registers hub lookup", func(t *testing.T) {
		restoreInitial := network.RegisterDNSClient(nil)
		t.Cleanup(restoreInitial)

		p, engine := newTestPair(t)
		require.False(t, p.IsInternal(), "plain net.Pipe connection represents a forked external plugin")

		startedCh := make(chan struct{}, 1)
		p.OnStarted(func(context.Context) error {
			startedCh <- struct{}{}
			return nil
		})

		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()

		errCh := make(chan error, 1)
		go func() {
			errCh <- p.Run(ctx, &Registration{})
		}()

		completeStartup(t, ctx, engine)

		select {
		case <-startedCh:
		case <-ctx.Done():
			t.Fatal("timed out waiting for forked plugin OnStarted")
		}

		require.NotNil(t, network.CurrentDNSClient(), "forked plugin must register its hub lookup into network")

		var rpcCalls atomic.Int32
		engineDone := make(chan struct{})
		go func() {
			defer close(engineDone)
			for range 2 {
				var req *rpc.Request
				select {
				case req = <-engine.mux.Requests():
				case <-ctx.Done():
					return
				}
				if req.Method != rpc.MethodResolveDNS {
					return
				}
				var input rpc.ResolveDNSInput
				if err := json.Unmarshal(req.Params, &input); err != nil {
					return
				}
				rpcCalls.Add(1)
				var out rpc.ResolveDNSOutput
				if input.Name == "radius.example.net" && input.Type == network.DNSTypeA {
					out = rpc.ResolveDNSOutput{Records: []string{"192.0.2.42"}, TTL: 60, Status: "NOERROR"}
				} else {
					out = rpc.ResolveDNSOutput{Status: "NOERROR"}
				}
				if err := engine.mux.SendResult(ctx, req.ID, &out); err != nil {
					return
				}
			}
		}()

		addrs, err := network.LookupHost(ctx, "radius.example.net")
		require.NoError(t, err)
		assert.Equal(t, []netip.Addr{netip.MustParseAddr("192.0.2.42")}, addrs)

		select {
		case <-engineDone:
		case <-ctx.Done():
			t.Fatal("timed out waiting for engine resolve-dns handler")
		}
		assert.Equal(t, int32(2), rpcCalls.Load(), "LookupHost must query A and AAAA through the hub resolve-dns RPC")

		byeInput := struct {
			Reason string `json:"reason"`
		}{Reason: "test-done"}
		require.NoError(t, callAndExpectOK(ctx, engine.mux, "ze-plugin-callback:bye", byeInput))

		select {
		case runErr := <-errCh:
			require.NoError(t, runErr)
		case <-ctx.Done():
			t.Fatal("forked plugin did not exit after bye")
		}

		assert.Nil(t, network.CurrentDNSClient(), "forked plugin shutdown must clear its registered DNS client")
	})

	t.Run("in-process plugin leaves daemon client intact", func(t *testing.T) {
		var daemonCalls atomic.Int32
		daemonClient := network.DNSClientFunc(func(_ context.Context, name string, qtype uint16) ([]string, uint32, string, error) {
			daemonCalls.Add(1)
			if name == "daemon.example.net" && qtype == network.DNSTypeA {
				return []string{"198.51.100.7"}, 60, "NOERROR", nil
			}
			return nil, 0, "NOERROR", nil
		})
		restoreInitial := network.RegisterDNSClient(daemonClient)
		t.Cleanup(restoreInitial)

		bridge := rpc.NewDirectBridge()
		pluginEnd, engineEnd := net.Pipe()
		t.Cleanup(func() {
			pluginEnd.Close() //nolint:errcheck // test cleanup
			engineEnd.Close() //nolint:errcheck // test cleanup
		})
		p := NewWithConn("test-inprocess", rpc.NewBridgedConn(pluginEnd, bridge))
		require.True(t, p.IsInternal(), "bridged connection represents an in-process plugin")

		engineConn := rpc.NewConn(engineEnd, engineEnd)
		engineMux := rpc.NewMuxConn(engineConn)
		t.Cleanup(func() {
			engineMux.Close() //nolint:errcheck // test cleanup
		})
		engine := &engineSide{mux: engineMux}

		bridge.SetDispatchRPC(func(context.Context, string, json.RawMessage) (json.RawMessage, error) {
			t.Error("in-process plugin LookupHost must use the daemon client directly, not resolve-dns RPC")
			return nil, nil
		})

		startedCh := make(chan struct{}, 1)
		p.OnStarted(func(startCtx context.Context) error {
			addrs, lookupErr := network.LookupHost(startCtx, "daemon.example.net")
			if lookupErr != nil {
				return lookupErr
			}
			assert.Equal(t, []netip.Addr{netip.MustParseAddr("198.51.100.7")}, addrs)
			startedCh <- struct{}{}
			return nil
		})

		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()

		errCh := make(chan error, 1)
		go func() {
			errCh <- p.Run(ctx, &Registration{})
		}()

		completeStartup(t, ctx, engine)

		select {
		case <-startedCh:
		case <-ctx.Done():
			t.Fatal("timed out waiting for in-process plugin OnStarted")
		}

		assert.GreaterOrEqual(t, daemonCalls.Load(), int32(2), "LookupHost inside in-process plugin must hit the daemon client")

		bridge.CloseCallbacks()
		select {
		case runErr := <-errCh:
			require.NoError(t, runErr)
		case <-ctx.Done():
			t.Fatal("in-process plugin did not exit after bridge close")
		}

		// After the in-process plugin exits, the daemon's client is still intact.
		before := daemonCalls.Load()
		addrs, err := network.LookupHost(ctx, "daemon.example.net")
		require.NoError(t, err)
		assert.Equal(t, []netip.Addr{netip.MustParseAddr("198.51.100.7")}, addrs)
		assert.Greater(t, daemonCalls.Load(), before, "daemon client must remain registered after in-process plugin exits")
	})
}
