// VALIDATES: ze-plugin:mpls-fib-apply RPC works identically over in-process
// DirectBridge and framed JSON/socket transports, validates 20-bit label bounds
// and entry fields via mplsfib.ValidateEntry before touching the bus, enforces
// bus send gate mpls-fib:entry, fails closed when no native writer acknowledges
// or when a writer refuses, and supports replay tokens and remove-label-source.
// PREVENTS: forked plugins being unable to install acknowledged MPLS VRF pop
// entries, ungated MPLS FIB writes, or unvalidated entries reaching the bus.

package server

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/netip"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	plugin "github.com/ze-software/ze/internal/component/plugin"
	plugipc "github.com/ze-software/ze/internal/component/plugin/ipc"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/core/mplsfib"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

func newMPLSFIBTestServer(t *testing.T) *Server {
	t.Helper()
	s := &Server{
		subscriptions:     newSubscriptionManager(),
		engineSubscribers: newEngineEventSubscribers(),
	}
	s.ctx, s.cancel = context.WithCancel(t.Context())
	t.Cleanup(s.cancel)
	return s
}

func newMPLSFIBTestSDKClient(t *testing.T, s *Server, proc *process.Process, direct bool) *sdk.Plugin {
	t.Helper()
	clientSide, engineSide := net.Pipe()
	var p *sdk.Plugin
	done := make(chan struct{})
	if direct {
		bridge := rpc.NewDirectBridge()
		bridge.SetDeliverEvents(func([]string) error { return nil })
		bridge.SetDispatchRPC(func(ctx context.Context, method string, params json.RawMessage) (json.RawMessage, error) {
			return s.dispatchPluginRPCDirect(ctx, proc, method, params)
		})
		bridge.SetReady()
		p = sdk.NewWithConn(proc.Name(), rpc.NewBridgedConn(clientSide, bridge))
		close(done)
	} else {
		pc := plugipc.NewPluginConn(engineSide, engineSide)
		proc.SetConn(pc)
		go func() {
			defer close(done)
			for {
				req, err := pc.ReadRequest(s.ctx)
				if err != nil {
					return
				}
				s.dispatchPluginRPC(proc, pc, req)
			}
		}()
		p = sdk.NewWithConn(proc.Name(), clientSide)
	}
	t.Cleanup(func() {
		_ = p.Close()
		_ = engineSide.Close()
		<-done
	})
	return p
}

func TestMPLSFIBApplyRPCAcknowledgedInProcessAndForked(t *testing.T) {
	t.Parallel()

	for _, direct := range []bool{false, true} {
		mode := "socket"
		if direct {
			mode = "direct"
		}
		t.Run(mode, func(t *testing.T) {
			t.Parallel()

			s := newMPLSFIBTestServer(t)

			// 1. Bus gate refuses undeclared caller before touching bus.
			undeclared := process.NewProcess(plugin.PluginConfig{Name: "mpls-undeclared"})
			undeclared.SetRegistration(&plugin.PluginRegistration{})
			undeclaredClient := newMPLSFIBTestSDKClient(t, s, undeclared, direct)

			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()

			validEntry := rpc.MPLSFIBEntry{
				Action:  rpc.MPLSFIBActionAdd,
				Op:      rpc.MPLSFIBOpPop,
				InLabel: 100000,
				FEC:     "0.0.0.0/0",
				TableID: 1001,
				Source:  mplsfib.SourceL3VPN,
			}
			_, err := undeclaredClient.ApplyMPLSEntries(ctx, []rpc.MPLSFIBEntry{validEntry})
			require.Error(t, err)
			assert.Contains(t, err.Error(), busMsgMPLSFIBEntry)

			// Declared caller for all subsequent tests.
			proc := process.NewProcess(plugin.PluginConfig{Name: "bgp-rib"})
			proc.SetRegistration(&plugin.PluginRegistration{
				Sends: []rpc.MessageSendDecl{{Message: busMsgMPLSFIBEntry}},
			})
			client := newMPLSFIBTestSDKClient(t, s, proc, direct)

			// 2. Fails closed when no native forwarding writer is subscribed.
			_, err = client.ApplyMPLSEntries(ctx, []rpc.MPLSFIBEntry{validEntry})
			require.Error(t, err)
			assert.Contains(t, err.Error(), "no native forwarding owner")

			// Subscribe a mock native MPLS forwarding writer.
			var (
				mu          sync.Mutex
				writerToken uint64 = 55
				ackErr      error
				batches     []*mplsfib.EntryBatch
			)
			unsub := mplsfib.EntryChange.Subscribe(s, func(batch *mplsfib.EntryBatch) {
				mu.Lock()
				defer mu.Unlock()
				if !batch.Addresses(writerToken) {
					return
				}
				batches = append(batches, batch)
				if batch.Acknowledge != nil {
					batch.Acknowledge(ackErr)
				}
			})
			t.Cleanup(unsub)

			// 3. Successful synchronous add for IPv4 + IPv6 VRF OpPop.
			v6Entry := rpc.MPLSFIBEntry{
				Action:  rpc.MPLSFIBActionAdd,
				Op:      rpc.MPLSFIBOpPop,
				InLabel: 100001,
				FEC:     "::/0",
				TableID: 1001,
				Source:  mplsfib.SourceL3VPN,
			}
			applied, err := client.ApplyMPLSEntries(ctx, []rpc.MPLSFIBEntry{validEntry, v6Entry})
			require.NoError(t, err)
			assert.Equal(t, uint32(2), applied)

			mu.Lock()
			require.Len(t, batches, 1)
			require.Len(t, batches[0].Entries, 2)
			assert.Equal(t, uint64(0), batches[0].ReplayID)
			assert.Equal(t, mplsfib.ActionAdd, batches[0].Entries[0].Action)
			assert.Equal(t, mplsfib.OpPop, batches[0].Entries[0].Op)
			assert.Equal(t, uint32(100000), batches[0].Entries[0].InLabel)
			assert.Equal(t, netip.MustParsePrefix("0.0.0.0/0"), batches[0].Entries[0].FEC)
			assert.Equal(t, uint32(1001), batches[0].Entries[0].TableID)
			assert.Equal(t, mplsfib.SourceL3VPN, batches[0].Entries[0].Source)
			assert.Equal(t, netip.MustParsePrefix("::/0"), batches[0].Entries[1].FEC)
			mu.Unlock()

			// 4. Writer refusal fails closed synchronously.
			mu.Lock()
			ackErr = errors.New("kernel EEXIST simulated")
			mu.Unlock()
			_, err = client.ApplyMPLSEntries(ctx, []rpc.MPLSFIBEntry{validEntry})
			require.Error(t, err)
			assert.Contains(t, err.Error(), "kernel EEXIST simulated")

			// 5. Replay token handling: matching token acknowledged, non-matching ignored (fails closed).
			mu.Lock()
			ackErr = nil
			mu.Unlock()
			applied, err = client.ApplyMPLSReplayEntries(ctx, 55, []rpc.MPLSFIBEntry{validEntry})
			require.NoError(t, err)
			assert.Equal(t, uint32(1), applied)

			// Replay with token for another writer is not acknowledged by writerToken=55 -> fails closed.
			_, err = client.ApplyMPLSReplayEntries(ctx, 99, []rpc.MPLSFIBEntry{validEntry})
			require.Error(t, err)
			assert.Contains(t, err.Error(), "no native forwarding owner")

			// Replay token 0 refused locally by SDK.
			_, err = client.ApplyMPLSReplayEntries(ctx, 0, []rpc.MPLSFIBEntry{validEntry})
			require.Error(t, err)

			// 6. RemoveMPLSLabelSource retires source synchronously; zero source refused.
			require.Error(t, client.RemoveMPLSLabelSource(ctx, 0))
			require.NoError(t, client.RemoveMPLSLabelSource(ctx, mplsfib.SourceL3VPN))
			mu.Lock()
			last := batches[len(batches)-1]
			require.Len(t, last.Entries, 1)
			assert.Equal(t, mplsfib.ActionRemoveLabelSource, last.Entries[0].Action)
			assert.Equal(t, mplsfib.SourceL3VPN, last.Entries[0].Source)
			mu.Unlock()

			// 7. Boundary & server-side validation checks before touching the bus.
			mu.Lock()
			beforeCount := len(batches)
			mu.Unlock()

			// Boundary InLabel=1048575 valid.
			maxValid := validEntry
			maxValid.InLabel = mplsfib.MaxLabel
			applied, err = client.ApplyMPLSEntries(ctx, []rpc.MPLSFIBEntry{maxValid})
			require.NoError(t, err)
			assert.Equal(t, uint32(1), applied)

			mu.Lock()
			beforeBadCount := len(batches)
			assert.Equal(t, beforeCount+1, beforeBadCount)
			mu.Unlock()

			// Direct server RPC validation rejects bad inputs before touching bus.
			badPayloads := []string{
				`{"entries":[]}`,
				`{"entries":[{"action":"add","op":"pop","in-label":1048576,"fec":"0.0.0.0/0","table-id":1001,"source":6}]}`,
				`{"entries":[{"action":"bogus","op":"pop","in-label":100000,"fec":"0.0.0.0/0","table-id":1001,"source":6}]}`,
				`{"entries":[{"action":"add","op":"bogus","in-label":100000,"fec":"0.0.0.0/0","table-id":1001,"source":6}]}`,
				`{"entries":[{"action":"add","op":"pop","in-label":100000,"fec":"0.0.0.0/0","table-id":1001,"source":0}]}`,
				`{"entries":[{"action":"add","op":"pop","in-label":100000,"fec":"0.0.0.0/0","table-id":0,"source":6,"out-labels":[20]}]}`,
				`{"replay-token":12,"entries":[{"action":"remove-label-source","source":6}]}`,
				`{"entries":[{"action":"remove-label-source","op":"pop","source":6}]}`,
				`{"entries":[{"action":"remove-label-source","source":6},{"action":"add","op":"pop","in-label":100000,"fec":"0.0.0.0/0","table-id":1001,"source":6}]}`,
			}
			for _, raw := range badPayloads {
				_, rpcErr := s.dispatchPluginRPCDirect(ctx, proc, rpc.MethodMPLSFIBApply, json.RawMessage(raw))
				require.Error(t, rpcErr, "payload %s must fail validation", raw)
			}
			mu.Lock()
			assert.Equal(t, beforeBadCount, len(batches), "invalid entries must be rejected before touching the event bus")
			mu.Unlock()
		})
	}
}
