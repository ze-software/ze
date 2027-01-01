// Design: docs/architecture/api/process-protocol.md -- replay-result negotiation and current-export-offer.
package server

import (
	"context"
	"encoding/json"
	"net"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config/yang/compiler"
	"github.com/ze-software/ze/internal/component/config/yang/coreyang"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/ipc"
	"github.com/ze-software/ze/internal/component/plugin/process"
	engineyang "github.com/ze-software/ze/internal/core/ipc/yang"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

func currentExportOfferServerInput() rpc.CurrentExportOfferInput {
	return rpc.CurrentExportOfferInput{
		Destination:        "192.0.2.7",
		DestinationOwner:   17,
		DestinationSession: 71,
		TxID:               11,
		Cut:                4,
		Family:             "ipv4/unicast",
		KeyNLRI:            []byte{24, 198, 51, 100},
		StaleLevel:         0,
		DeadlineMS:         time.Now().Add(5 * time.Second).UnixMilli(),
	}
}

func currentExportOfferServerAnswer(input rpc.CurrentExportOfferInput) *rpc.CurrentExportOfferOutput {
	return &rpc.CurrentExportOfferOutput{
		Destination:        input.Destination,
		DestinationOwner:   input.DestinationOwner,
		DestinationSession: input.DestinationSession,
		TxID:               input.TxID,
		Cut:                input.Cut,
		Family:             input.Family,
		KeyNLRI:            input.KeyNLRI,
		Status:             rpc.CurrentExportOfferOffered,
		Revision:           9,
		Offer: &rpc.CurrentExportOfferPayload{
			SourceReceipt: 44,
			Route: rpc.StoredRoute{
				SourcePeer:  "192.0.2.1",
				Family:      input.Family,
				Attr:        []byte{0x40, 0x01, 0x01, 0x00},
				NLRI:        []byte{0x18, 0xc6, 0x33, 0x64},
				NLRIFraming: rpc.NLRIFramingPrefixOnly,
			},
		},
	}
}

// TestStage1ReplayResultVersionParity checks that the engine sink advertises
// ReplayResultVersionV1 while the hub sink advertises zero, and that the Stage
// 1 handshake transmits the advertised value over the wire.
//
// VALIDATES: Stage 1 replay-result-version is advertised only by the engine
// host serving update-route, and omitted by the hub host.
// PREVENTS: a non-engine host advertising replay-result support it does not serve.
func TestStage1ReplayResultVersionParity(t *testing.T) {
	t.Parallel()

	engineSink := &engineStartupSink{s: &Server{}}
	require.Equal(t, rpc.ReplayResultVersionV1, engineSink.replayResultVersion())

	hubSink := &hubStartupSink{}
	require.Equal(t, 0, hubSink.replayResultVersion())

	for _, tc := range []struct {
		name    string
		version int
		wantKey bool
	}{
		{"engine_v1", rpc.ReplayResultVersionV1, true},
		{"hub_zero", 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			engineConn, pluginMux := newDriverPipe(t)
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()

			rawCh := make(chan json.RawMessage, 1)
			go func() {
				raw, err := pluginMux.CallRPC(ctx, rpc.MethodDeclareRegistration, &rpc.DeclareRegistrationInput{
					ProtocolVersion:    rpc.ProtocolVersion,
					CurrentExportOffer: true,
				})
				if err == nil {
					rawCh <- raw
				}
			}()
			sink := &recordingSink{pc: engineConn, replayVersion: tc.version}
			go runAbandonedHandshake(ctx, sink)

			select {
			case raw := <-rawCh:
				var out rpc.DeclareRegistrationOutput
				require.NoError(t, json.Unmarshal(raw, &out))
				require.Equal(t, tc.version, out.ReplayResultVersion)
				var fields map[string]json.RawMessage
				require.NoError(t, json.Unmarshal(raw, &fields))
				_, hasKey := fields["replay-result-version"]
				require.Equal(t, tc.wantKey, hasKey)
			case <-time.After(2 * time.Second):
				t.Fatal("timed out waiting for Stage 1 answer")
			}
		})
	}
}

// TestServerCurrentExportOfferDirectAndFramed verifies Server.CurrentExportOffer
// on both DirectBridge and framed MuxConn transports, and confirms refusal when
// the process omitted current-export-offer at Stage 1 or its incarnation changed.
//
// VALIDATES: Stage 1 current-export-offer gating, DirectBridge and framed
// round-trips, and fail-closed refusal for undeclared or replaced processes.
// PREVENTS: an undeclared or replacement process answering current-export-offer.
func TestServerCurrentExportOfferDirectAndFramed(t *testing.T) {
	t.Run("direct_bridge", func(t *testing.T) {
		host := &Server{ctx: t.Context()}
		proc := selectedCurrentProcess(t, host)
		proc.SetRegistration(&plugin.PluginRegistration{Name: proc.Name(), CurrentExportOffer: true})
		manager := process.NewProcessManager(nil)
		require.NoError(t, manager.Add(proc.Name(), proc))
		host.procManager.Store(manager)

		owner, err := plugin.NewSelectedOwner(plugin.SenderOf(proc.Name()), proc.Done(), proc.EngineDone())
		require.NoError(t, err)

		calls := 0
		proc.Bridge().SetCurrentExportOffer(func(_ context.Context, input rpc.CurrentExportOfferInput) (*rpc.CurrentExportOfferOutput, error) {
			calls++
			return currentExportOfferServerAnswer(input), nil
		})
		proc.Bridge().SetReady()

		got, err := host.CurrentExportOffer(t.Context(), owner, currentExportOfferServerInput())
		require.NoError(t, err)
		require.Equal(t, rpc.CurrentExportOfferOffered, got.Status)
		require.Equal(t, uint64(9), got.Revision)
		require.Equal(t, 1, calls)

		// Replacement process with the same name must not inherit authority.
		replacement := selectedCurrentProcess(t, host)
		replacement.SetRegistration(&plugin.PluginRegistration{Name: proc.Name(), CurrentExportOffer: true})
		require.NoError(t, manager.Add(proc.Name(), replacement))
		replacement.Bridge().SetCurrentExportOffer(func(_ context.Context, input rpc.CurrentExportOfferInput) (*rpc.CurrentExportOfferOutput, error) {
			return currentExportOfferServerAnswer(input), nil
		})
		replacement.Bridge().SetReady()
		_, err = host.CurrentExportOffer(t.Context(), owner, currentExportOfferServerInput())
		require.ErrorContains(t, err, "incarnation")
	})

	t.Run("undeclared_refused", func(t *testing.T) {
		host := &Server{ctx: t.Context()}
		proc := selectedCurrentProcess(t, host)
		proc.SetRegistration(&plugin.PluginRegistration{Name: proc.Name(), CurrentExportOffer: false})
		manager := process.NewProcessManager(nil)
		require.NoError(t, manager.Add(proc.Name(), proc))
		host.procManager.Store(manager)

		owner, err := plugin.NewSelectedOwner(plugin.SenderOf(proc.Name()), proc.Done(), proc.EngineDone())
		require.NoError(t, err)

		proc.Bridge().SetCurrentExportOffer(func(_ context.Context, input rpc.CurrentExportOfferInput) (*rpc.CurrentExportOfferOutput, error) {
			return currentExportOfferServerAnswer(input), nil
		})
		proc.Bridge().SetReady()

		_, err = host.CurrentExportOffer(t.Context(), owner, currentExportOfferServerInput())
		require.ErrorContains(t, err, "did not declare current-export-offer")
	})

	t.Run("framed_mux", func(t *testing.T) {
		engineEnd, pluginEnd := net.Pipe()
		defer engineEnd.Close() //nolint:errcheck // test cleanup
		defer pluginEnd.Close() //nolint:errcheck // test cleanup
		engineMux := rpc.NewMuxConn(rpc.NewConn(engineEnd, engineEnd))
		pluginMux := rpc.NewMuxConn(rpc.NewConn(pluginEnd, pluginEnd))
		defer engineMux.Close() //nolint:errcheck // test cleanup
		defer pluginMux.Close() //nolint:errcheck // test cleanup

		done := make(chan error, 1)
		go func() {
			req := <-pluginMux.Requests()
			var in rpc.CurrentExportOfferInput
			if err := json.Unmarshal(req.Params, &in); err != nil {
				done <- err
				return
			}
			done <- pluginMux.SendResult(t.Context(), req.ID, currentExportOfferServerAnswer(in))
		}()

		conn := ipc.NewMuxPluginConn(engineMux)
		got, err := conn.SendCurrentExportOffer(t.Context(), currentExportOfferServerInput())
		require.NoError(t, err)
		require.Equal(t, rpc.CurrentExportOfferOffered, got.Status)
		require.NoError(t, <-done)
	})
}

// TestIPCReplayAndCurrentExportOfferYANGSchema verifies both modified IPC YANG
// modules load and resolve cleanly through Ze's YANG loader.
//
// VALIDATES: ze-plugin-engine.yang (current-export-offer, replay-result-version,
// replay-result) and ze-plugin-callback.yang (current-export-offer) are valid YANG.
// PREVENTS: broken YANG syntax or unresolved references in embedded IPC schemas.
func TestIPCReplayAndCurrentExportOfferYANGSchema(t *testing.T) {
	loader := compiler.NewLoader()
	require.NoError(t, loader.AddModuleSources(coreyang.ZeTypes, coreyang.ZeExtensions))
	require.NoError(t, loader.AddModuleFromText("ze-plugin-engine.yang", engineyang.ZePluginEngine.SourceText()))
	require.NoError(t, loader.AddModuleFromText("ze-plugin-callback.yang", engineyang.ZePluginCallback.SourceText()))
	schema, err := loader.Resolve()
	require.NoError(t, err)

	engineMod := schema.ModuleRoot("ze-plugin-engine")
	require.True(t, engineMod.Valid())
	declRPC := engineMod.Child("declare-registration")
	require.True(t, declRPC.Valid())
	require.True(t, declRPC.Child("input").Child("current-export-offer").Valid())
	require.True(t, declRPC.Child("output").Child("replay-result-version").Valid())

	updateRPC := engineMod.Child("update-route")
	require.True(t, updateRPC.Valid())
	replayContainer := updateRPC.Child("output").Child("replay-result")
	require.True(t, replayContainer.Valid())
	require.True(t, replayContainer.Child("phase").Valid())
	require.True(t, replayContainer.Child("tx-id").Valid())
	require.True(t, replayContainer.Child("denial-receipt").Valid())

	cbMod := schema.ModuleRoot("ze-plugin-callback")
	require.True(t, cbMod.Valid())
	offerRPC := cbMod.Child("current-export-offer")
	require.True(t, offerRPC.Valid())
	require.True(t, offerRPC.Child("input").Child("tx-id").Valid())
	require.True(t, offerRPC.Child("output").Child("status").Valid())
	require.True(t, offerRPC.Child("output").Child("offer").Valid())
}
