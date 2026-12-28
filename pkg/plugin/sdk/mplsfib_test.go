// VALIDATES: SDK ApplyMPLSEntries, ApplyMPLSReplayEntries, and
// RemoveMPLSLabelSource validate arguments locally before dispatch and round-trip
// cleanly over both DirectBridge and socket MuxConn transports.
// PREVENTS: zero replay tokens, zero label sources, or invalid 20-bit labels
// reaching the engine bus, or transport divergence between internal and forked SDK calls.

package sdk

import (
	"context"
	"encoding/json"
	"net"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/pkg/plugin/rpc"
)

func TestSDKMPLSFIBValidationRefusesLocally(t *testing.T) {
	t.Parallel()

	var rpcCalls atomic.Int32
	clientSide, engineSide := net.Pipe()
	bridge := rpc.NewDirectBridge()
	bridge.SetDeliverEvents(func([]string) error { return nil })
	bridge.SetDispatchRPC(func(context.Context, string, json.RawMessage) (json.RawMessage, error) {
		rpcCalls.Add(1)
		return json.RawMessage(`{"applied":1}`), nil
	})
	bridge.SetReady()

	p := NewWithConn("test-l3vpn", rpc.NewBridgedConn(clientSide, bridge))
	t.Cleanup(func() {
		_ = p.Close()
		_ = engineSide.Close()
	})

	ctx := t.Context()

	// Empty entries refused locally.
	_, err := p.ApplyMPLSEntries(ctx, nil)
	require.Error(t, err)

	// Replay token 0 refused locally.
	_, err = p.ApplyMPLSReplayEntries(ctx, 0, []rpc.MPLSFIBEntry{{
		Action:  rpc.MPLSFIBActionAdd,
		Op:      rpc.MPLSFIBOpPop,
		InLabel: 100000,
		FEC:     "0.0.0.0/0",
		TableID: 1001,
		Source:  6,
	}})
	require.Error(t, err)

	// Zero source refused locally.
	err = p.RemoveMPLSLabelSource(ctx, 0)
	require.Error(t, err)

	// Out-of-bounds InLabel (> 1048575) refused locally.
	_, err = p.ApplyMPLSEntries(ctx, []rpc.MPLSFIBEntry{{
		Action:  rpc.MPLSFIBActionAdd,
		Op:      rpc.MPLSFIBOpPop,
		InLabel: rpc.MPLSFIBMaxLabel + 1,
		FEC:     "0.0.0.0/0",
		TableID: 1001,
		Source:  6,
	}})
	require.Error(t, err)

	assert.Zero(t, rpcCalls.Load(), "invalid inputs must be rejected locally without sending an RPC")
}

func TestSDKMPLSFIBRoundTripBothTransports(t *testing.T) {
	t.Parallel()

	for _, direct := range []bool{false, true} {
		mode := "socket"
		if direct {
			mode = "direct"
		}
		t.Run(mode, func(t *testing.T) {
			t.Parallel()

			var lastInput rpc.MPLSFIBApplyInput
			handle := func(method string, params json.RawMessage) any {
				assert.Equal(t, rpc.MethodMPLSFIBApply, method)
				lastInput = rpc.MPLSFIBApplyInput{}
				require.NoError(t, json.Unmarshal(params, &lastInput))
				return rpc.MPLSFIBApplyOutput{Applied: uint32(len(lastInput.Entries))}
			}

			clientSide, engineSide := net.Pipe()
			var p *Plugin
			done := make(chan struct{})

			if direct {
				bridge := rpc.NewDirectBridge()
				bridge.SetDeliverEvents(func([]string) error { return nil })
				bridge.SetDispatchRPC(func(_ context.Context, method string, params json.RawMessage) (json.RawMessage, error) {
					return json.Marshal(handle(method, params))
				})
				bridge.SetReady()
				p = NewWithConn("test-l3vpn", rpc.NewBridgedConn(clientSide, bridge))
				close(done)
			} else {
				engineConn := rpc.NewConn(engineSide, engineSide)
				go func() {
					defer close(done)
					for {
						req, err := engineConn.ReadRequest(context.Background())
						if err != nil {
							return
						}
						_ = engineConn.SendResult(context.Background(), req.ID, handle(req.Method, req.Params))
					}
				}()
				p = NewWithConn("test-l3vpn", clientSide)
			}
			t.Cleanup(func() {
				_ = p.Close()
				_ = engineSide.Close()
				<-done
			})

			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()

			entries := []rpc.MPLSFIBEntry{
				{
					Action:  rpc.MPLSFIBActionAdd,
					Op:      rpc.MPLSFIBOpPop,
					InLabel: 100000,
					FEC:     "0.0.0.0/0",
					TableID: 1001,
					Source:  6,
				},
				{
					Action:  rpc.MPLSFIBActionAdd,
					Op:      rpc.MPLSFIBOpPop,
					InLabel: 100001,
					FEC:     "::/0",
					TableID: 1001,
					Source:  6,
				},
			}
			applied, err := p.ApplyMPLSEntries(ctx, entries)
			require.NoError(t, err)
			assert.Equal(t, uint32(2), applied)
			assert.Zero(t, lastInput.ReplayToken)
			assert.Equal(t, entries, lastInput.Entries)

			applied, err = p.ApplyMPLSReplayEntries(ctx, 77, entries)
			require.NoError(t, err)
			assert.Equal(t, uint32(2), applied)
			assert.Equal(t, uint64(77), lastInput.ReplayToken)
			assert.Equal(t, entries, lastInput.Entries)

			require.NoError(t, p.RemoveMPLSLabelSource(ctx, 6))
			assert.Zero(t, lastInput.ReplayToken)
			require.Len(t, lastInput.Entries, 1)
			assert.Equal(t, rpc.MPLSFIBActionRemoveLabelSource, lastInput.Entries[0].Action)
			assert.Equal(t, uint16(6), lastInput.Entries[0].Source)
		})
	}
}
