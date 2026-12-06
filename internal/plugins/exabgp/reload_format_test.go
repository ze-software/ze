// Design: docs/architecture/exabgp-bridge.md -- live reload of bus receive filters upgrades UPDATE wire format.
// Related: main_sdk.go -- runSDKWithPlugin and OnParticipantFilter.

package exabgp

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/exabgp/bridge"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// TestWrapperLiveReloadUpgradesEventFormat verifies that when an ExaBGP wrapper
// starts without `bgp:update` (selecting FormatParsed at Stage 5) and a live
// config reload pushes a ParticipantFilter that admits `bgp:update`, the
// wrapper notifies the engine via subscribe-events so UPDATE delivery switches
// to FormatBase64 (or FormatFull without raw wire support) without restarting.
//
// VALIDATES: live OnParticipantFilter updates propagate new wire event format
// to the engine via rpc.MethodSubscribeEvents after Stage 5 ready.
// PREVENTS: endpoints reloaded to receive bgp:update staying stuck on
// FormatParsed with missing wire bytes until daemon restart.
func TestWrapperLiveReloadUpgradesEventFormat(t *testing.T) {
	dir := t.TempDir()
	scriptPath := filepath.Join(dir, "wait.sh")
	require.NoError(t, os.WriteFile(scriptPath, []byte("#!/bin/sh\nwhile IFS= read -r _; do :; done\n"), 0o700))

	opts, _, err := parsePluginArgs([]string{"--family", "ipv4/unicast", "--encoder", "json", scriptPath}, io.Discard)
	require.NoError(t, err)
	reg, err := buildRegistration(opts.Families)
	require.NoError(t, err)

	engineEnd, pluginEnd := net.Pipe()
	t.Cleanup(func() {
		_ = engineEnd.Close()
		_ = pluginEnd.Close()
	})

	p := sdk.NewWithConn("reload-watcher", pluginEnd)
	engineMux := rpc.NewMuxConn(rpc.NewConn(engineEnd, engineEnd))
	t.Cleanup(func() { _ = engineMux.Close() })

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	codeCh := make(chan int, 1)
	go func() {
		codeCh <- runSDKWithPlugin(ctx, p, "reload-watcher", opts, &reg)
	}()

	readReq := func() *rpc.Request {
		t.Helper()
		select {
		case req, ok := <-engineMux.Requests():
			require.True(t, ok, "engine mux closed before request arrived")
			return req
		case <-ctx.Done():
			t.Fatalf("timed out waiting for plugin request: %v", ctx.Err())
			return nil
		}
	}

	// Stage 1: declaration.
	req := readReq()
	require.Equal(t, rpc.MethodDeclareRegistration, req.Method)
	require.NoError(t, engineMux.SendResult(ctx, req.ID, &rpc.DeclareRegistrationOutput{
		ProtocolVersion: rpc.ProtocolVersion,
	}))

	// Stage 2: configure with only bgp:state (no bgp:update -> FormatParsed).
	_, err = engineMux.CallRPC(ctx, "ze-plugin-callback:configure", &rpc.ConfigureInput{
		Sections: []rpc.ConfigSection{{Root: "bgp", Data: `{}`}},
		ParticipantFilter: &rpc.BusParticipantFilter{
			ParticipantPath: "/bus/endpoint/reload-watcher",
			EndpointName:    "reload-watcher",
			ReceiveRules: []rpc.BusFilterRule{{
				Message:   "bgp:state",
				Allowed:   true,
				TargetAll: true,
			}},
		},
	})
	require.NoError(t, err)

	// Stage 3: capabilities.
	req = readReq()
	require.Equal(t, "ze-plugin-engine:declare-capabilities", req.Method)
	require.NoError(t, engineMux.SendOK(ctx, req.ID))

	// Stage 4: share-registry.
	_, err = engineMux.CallRPC(ctx, "ze-plugin-callback:share-registry", &rpc.ShareRegistryInput{})
	require.NoError(t, err)

	// Stage 5: ready starts in FormatParsed.
	req = readReq()
	require.Equal(t, "ze-plugin-engine:ready", req.Method)
	var readyIn rpc.ReadyInput
	require.NoError(t, json.Unmarshal(req.Params, &readyIn))
	assert.Equal(t, plugin.FormatParsed, readyIn.Format)
	require.NoError(t, engineMux.SendOK(ctx, req.ID))

	// Post-startup starts the child script.
	_, err = engineMux.CallRPC(ctx, "ze-plugin-callback:post-startup", struct{}{})
	require.NoError(t, err)

	// Live reload widens the filter to admit bgp:update.
	_, err = engineMux.CallRPC(ctx, "ze-plugin-callback:participant-filter", &rpc.ParticipantFilterInput{
		Filter: &rpc.BusParticipantFilter{
			ParticipantPath: "/bus/endpoint/reload-watcher",
			EndpointName:    "reload-watcher",
			ReceiveRules: []rpc.BusFilterRule{
				{Message: "bgp:state", Allowed: true, TargetAll: true},
				{Message: "bgp:update", Allowed: true, TargetAll: true},
			},
		},
	})
	require.NoError(t, err)

	// The wrapper must push the upgraded wire format to the engine.
	wantFormat := plugin.FormatFull
	if bridge.SupportsRawWire() {
		wantFormat = plugin.FormatBase64
	}
	select {
	case req, ok := <-engineMux.Requests():
		require.True(t, ok, "engine mux closed without format update")
		require.Equal(t, rpc.MethodSubscribeEvents, req.Method)
		var subIn rpc.SubscribeEventsInput
		require.NoError(t, json.Unmarshal(req.Params, &subIn))
		assert.Equal(t, "bgp", subIn.Namespace)
		assert.Equal(t, wantFormat, subIn.Format)
		assert.Empty(t, subIn.Events)
		require.NoError(t, engineMux.SendOK(ctx, req.ID))
	case <-time.After(3 * time.Second):
		t.Fatal("wrapper did not send runtime subscribe-events format upgrade after OnParticipantFilter")
	}

	cancel()
	select {
	case <-codeCh:
	case <-time.After(5 * time.Second):
		t.Fatal("wrapper did not exit after cancel")
	}
}
