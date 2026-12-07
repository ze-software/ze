// Design: docs/architecture/api/process-protocol.md -- replay-result version and current-export-offer worker.
package sdk

import (
	"context"
	"encoding/json"
	"net"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/pkg/plugin/rpc"
)

func sdkCurrentExportOfferInput() rpc.CurrentExportOfferInput {
	return rpc.CurrentExportOfferInput{
		Destination:        "192.0.2.7",
		DestinationOwner:   17,
		DestinationSession: 71,
		TxID:               12,
		Cut:                5,
		Family:             "ipv4/unicast",
		KeyNLRI:            []byte{24, 198, 51, 100},
		StaleLevel:         0,
		DeadlineMS:         time.Now().Add(5 * time.Second).UnixMilli(),
	}
}

// TestSDKReplayResultVersionAcceptance verifies that older hosts omitting
// replay-result-version and hosts advertising an unknown version both report
// SupportsReplayResult() == false, while version 1 reports true.
//
// VALIDATES: Stage 1 replay-result-version negotiation on sdk.Plugin.
// PREVENTS: a plugin issuing extended replay controls to an older host.
func TestSDKReplayResultVersionAcceptance(t *testing.T) {
	t.Parallel()

	p := &Plugin{name: "test-rib"}
	require.Equal(t, 0, p.ReplayResultVersion())
	require.False(t, p.SupportsReplayResult())

	// Older host omits replay-result-version.
	require.NoError(t, p.acceptReplayResultVersion(json.RawMessage(`{"protocol-version":1,"plugin-name":"bgp-rib"}`)))
	require.Equal(t, 0, p.ReplayResultVersion())
	require.False(t, p.SupportsReplayResult())

	// Capable host advertises version 1.
	require.NoError(t, p.acceptReplayResultVersion(json.RawMessage(`{"protocol-version":1,"plugin-name":"bgp-rib","replay-result-version":1}`)))
	require.Equal(t, rpc.ReplayResultVersionV1, p.ReplayResultVersion())
	require.True(t, p.SupportsReplayResult())

	// Unknown future version stays unsupported.
	require.NoError(t, p.acceptReplayResultVersion(json.RawMessage(`{"protocol-version":1,"plugin-name":"bgp-rib","replay-result-version":2}`)))
	require.Equal(t, 2, p.ReplayResultVersion())
	require.False(t, p.SupportsReplayResult())
}

// TestSDKCurrentExportOfferWorkerDirectAndFramed verifies the independent
// current-export-offer worker over DirectBridge and framed MuxConn transports.
//
// VALIDATES: OnCurrentExportOffer installs an independent worker on both
// transports and leaves CurrentSelection untouched.
// PREVENTS: current-export-offer blocking on ordinary callbacks or mutating CurrentSelection.
func TestSDKCurrentExportOfferWorkerDirectAndFramed(t *testing.T) {
	t.Run("direct_bridge", func(t *testing.T) {
		client, server := net.Pipe()
		defer client.Close() //nolint:errcheck // test cleanup
		defer server.Close() //nolint:errcheck // test cleanup
		bridge := rpc.NewDirectBridge()
		p := NewWithConn("rs-test", rpc.NewBridgedConn(client, bridge))
		defer p.Close() //nolint:errcheck // test cleanup

		p.OnCurrentExportOffer(func(_ context.Context, input rpc.CurrentExportOfferInput) (*rpc.CurrentExportOfferOutput, error) {
			return &rpc.CurrentExportOfferOutput{
				Destination:        input.Destination,
				DestinationOwner:   input.DestinationOwner,
				DestinationSession: input.DestinationSession,
				TxID:               input.TxID,
				Cut:                input.Cut,
				Family:             input.Family,
				KeyNLRI:            input.KeyNLRI,
				Status:             rpc.CurrentExportOfferAbsent,
				Revision:           0,
			}, nil
		})
		stop, err := p.startCurrentExportOfferWorker(t.Context())
		require.NoError(t, err)
		bridge.SetReady()
		require.True(t, bridge.HasCurrentExportOffer())
		require.False(t, bridge.HasCurrentSelection())

		out, err := bridge.CurrentExportOffer(t.Context(), sdkCurrentExportOfferInput())
		require.NoError(t, err)
		require.Equal(t, rpc.CurrentExportOfferAbsent, out.Status)
		require.NoError(t, stop())
	})

	t.Run("framed_mux", func(t *testing.T) {
		pluginEnd, engineEnd := net.Pipe()
		defer pluginEnd.Close() //nolint:errcheck // test cleanup
		defer engineEnd.Close() //nolint:errcheck // test cleanup
		p := NewWithConn("rs-framed", pluginEnd)
		defer p.Close() //nolint:errcheck // test cleanup
		engine := &engineSide{mux: rpc.NewMuxConn(rpc.NewConn(engineEnd, engineEnd))}
		defer engine.mux.Close() //nolint:errcheck // test cleanup

		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()

		p.OnCurrentExportOffer(func(_ context.Context, input rpc.CurrentExportOfferInput) (*rpc.CurrentExportOfferOutput, error) {
			return &rpc.CurrentExportOfferOutput{
				Destination:        input.Destination,
				DestinationOwner:   input.DestinationOwner,
				DestinationSession: input.DestinationSession,
				TxID:               input.TxID,
				Cut:                input.Cut,
				Family:             input.Family,
				KeyNLRI:            input.KeyNLRI,
				Status:             rpc.CurrentExportOfferUnresolved,
				Revision:           0,
			}, nil
		})
		runDone := make(chan error, 1)
		go func() { runDone <- p.Run(ctx, &Registration{}) }()
		completeStartup(t, ctx, engine)

		out, err := engine.mux.CurrentExportOffer(ctx, sdkCurrentExportOfferInput())
		require.NoError(t, err)
		require.Equal(t, rpc.CurrentExportOfferUnresolved, out.Status)

		cancel()
		_ = p.Close()
		require.NoError(t, <-runDone)
	})
}
