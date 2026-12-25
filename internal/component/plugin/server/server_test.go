package server

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin"
	plugipc "github.com/ze-software/ze/internal/component/plugin/ipc"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/core/instancekey"
	"github.com/ze-software/ze/internal/core/instancekey/keytest"
	coremetrics "github.com/ze-software/ze/internal/core/metrics"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

type metricsTestSpawner struct {
	reg coremetrics.Registry
}

func (s *metricsTestSpawner) SetMetricsRegistry(reg coremetrics.Registry) { s.reg = reg }
func (s *metricsTestSpawner) SpawnMore([]plugin.PluginConfig) error       { return nil }
func (s *metricsTestSpawner) GetProcessManager() any                      { return nil }
func (s *metricsTestSpawner) SealProcessAdmission() func()                { return func() {} }

func TestLateMetricsRegistryReachesProcessSpawner(t *testing.T) {
	server, err := NewServer(&ServerConfig{}, nil)
	require.NoError(t, err)
	spawner := &metricsTestSpawner{}
	server.SetProcessSpawner(spawner)
	reg := coremetrics.NewPrometheusRegistry()
	server.SetMetricsRegistry(reg)
	assert.Same(t, reg, spawner.reg)
	assert.Same(t, reg, server.config.MetricsRegistry)
}

// TestServerStartStop verifies server lifecycle.
//
// VALIDATES: Server starts and stops cleanly.
//
// PREVENTS: Resource leaks on shutdown.
func TestServerStartStop(t *testing.T) {
	reactor := &mockReactor{}
	server, _ := NewServer(&ServerConfig{}, reactor)

	// Start server
	err := server.Start()
	require.NoError(t, err)
	assert.True(t, server.Running())

	// Stop server
	server.Stop()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	err = server.Wait(ctx)
	require.NoError(t, err)
	assert.False(t, server.Running())
}

// TestNoUnixSocket verifies the server starts without creating a Unix socket.
//
// VALIDATES: Server operates without Unix socket listener (SSH-only interface).
// PREVENTS: Regression re-introducing socket listener.
func TestNoUnixSocket(t *testing.T) {
	dir := t.TempDir()
	sockPath := filepath.Join(dir, "test.sock")

	reactor := &mockReactor{}
	server, _ := NewServer(&ServerConfig{}, reactor)

	err := server.Start()
	require.NoError(t, err)

	// Socket file must NOT be created (socket listener removed)
	_, statErr := os.Stat(sockPath)
	assert.True(t, os.IsNotExist(statErr), "socket file must not exist")

	server.Stop()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	require.NoError(t, server.Wait(ctx))
}

// Socket-specific tests removed: Unix socket replaced by SSH (spec-zefs-socket-locking).

// TestHandleProcessStartupRPC verifies the engine-side RPC handling of the 5-stage
// plugin startup protocol using per-socket PluginConns.
//
// VALIDATES: Engine correctly handles all 5 stages via YANG RPC protocol.
// PREVENTS: RPC infrastructure broken when plugins are converted from text protocol.
func TestHandleProcessStartupRPC(t *testing.T) {
	t.Parallel()

	// Create single pipe for bidirectional IPC.
	engineEnd, pluginEnd := net.Pipe()
	defer engineEnd.Close() //nolint:errcheck // test cleanup
	defer pluginEnd.Close() //nolint:errcheck // test cleanup

	// Engine side: MuxPluginConn for the Process.
	engineConn := rpc.NewConn(engineEnd, engineEnd)
	engineMux := rpc.NewMuxConn(engineConn)
	defer engineMux.Close() //nolint:errcheck // test cleanup

	proc := process.NewProcess(plugin.PluginConfig{
		Name:     "test-rpc",
		Internal: true,
		Encoder:  "json",
	})
	proc.SetConn(plugipc.NewMuxPluginConn(engineMux))
	proc.SetRunning(true)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	reactor := &mockReactor{}
	server, _ := NewServer(&ServerConfig{}, reactor)
	server.ctx, server.cancel = context.WithCancel(ctx)
	server.coordinator = plugin.NewStartupCoordinator(1)

	// Plugin side: single MuxConn for bidirectional RPC.
	pluginConn := rpc.NewConn(pluginEnd, pluginEnd)
	pluginMux := rpc.NewMuxConn(pluginConn)
	defer pluginMux.Close() //nolint:errcheck // test cleanup

	// Run plugin protocol in goroutine (simulates SDK 5-stage startup via MuxConn)
	pluginDone := make(chan struct{})
	go func() {
		defer close(pluginDone)

		// Stage 1: Send declare-registration
		if _, err := pluginMux.CallRPC(ctx, rpc.MethodDeclareRegistration, &rpc.DeclareRegistrationInput{
			ProtocolVersion: rpc.ProtocolVersion,
			Families:        []rpc.FamilyDecl{{Name: "ipv4/unicast", Mode: "both"}},
			WantsConfig:     []string{"bgp"},
		}); err != nil {
			return
		}

		// Stage 2: Receive configure, respond OK
		select {
		case req := <-pluginMux.Requests():
			_ = pluginMux.SendResult(ctx, req.ID, &rpc.DeclareRegistrationOutput{ProtocolVersion: rpc.ProtocolVersion})
		case <-ctx.Done():
			return
		}

		// Stage 3: Send declare-capabilities
		if _, err := pluginMux.CallRPC(ctx, "ze-plugin-engine:declare-capabilities", &rpc.DeclareCapabilitiesInput{}); err != nil {
			return
		}

		// Stage 4: Receive share-registry, respond OK
		select {
		case req := <-pluginMux.Requests():
			_ = pluginMux.SendOK(ctx, req.ID)
		case <-ctx.Done():
			return
		}

		// Stage 5: Send ready
		if _, err := pluginMux.CallRPC(ctx, "ze-plugin-engine:ready", nil); err != nil {
			return
		}
	}()

	// Run engine-side RPC startup handler
	server.handleProcessStartupRPC(proc)

	// Verify process reached StageRunning
	assert.Equal(t, plugin.StageRunning, proc.Stage())

	// Verify registration was recorded
	reg := proc.Registration()
	assert.True(t, reg.Done, "registration should be marked done")
	assert.Contains(t, reg.Families, "ipv4/unicast")
	assert.Contains(t, reg.DecodeFamilies, "ipv4/unicast")
	assert.Equal(t, []string{"bgp"}, reg.WantsConfigRoots)
	assert.Equal(t, "test-rpc", reg.Name)

	// Clean up
	cancel()
	<-pluginDone
}

// TestStartupRPC_DependencyValidation verifies that missing deps are rejected
// at stage 1 on the production startup path (handleProcessStartupRPC).
//
// VALIDATES: Plugin declaring dep on missing plugin gets rejected at stage 1.
// PREVENTS: Plugins starting without required dependencies on the production path.
func TestStartupRPC_DependencyValidation(t *testing.T) {
	t.Parallel()

	engineEnd, pluginEnd := net.Pipe()
	defer engineEnd.Close() //nolint:errcheck // test cleanup
	defer pluginEnd.Close() //nolint:errcheck // test cleanup

	engineMux := rpc.NewMuxConn(rpc.NewConn(engineEnd, engineEnd))
	defer engineMux.Close() //nolint:errcheck // test cleanup

	proc := process.NewProcess(plugin.PluginConfig{
		Name:     "test-dep-missing",
		Internal: true,
		Encoder:  "json",
	})
	proc.SetConn(plugipc.NewMuxPluginConn(engineMux))
	proc.SetRunning(true)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	reactor := &mockReactor{}
	server, _ := NewServer(&ServerConfig{
		Plugins: []plugin.PluginConfig{
			{Name: "bgp-rs"},
		},
	}, reactor)
	server.ctx, server.cancel = context.WithCancel(ctx)
	server.coordinator = plugin.NewStartupCoordinator(1)

	pluginMux := rpc.NewMuxConn(rpc.NewConn(pluginEnd, pluginEnd))
	defer pluginMux.Close() //nolint:errcheck // test cleanup

	pluginDone := make(chan struct{})
	go func() {
		defer close(pluginDone)
		if _, err := pluginMux.CallRPC(ctx, rpc.MethodDeclareRegistration, &rpc.DeclareRegistrationInput{
			ProtocolVersion: rpc.ProtocolVersion,
			Dependencies:    []string{"bgp-adj-rib-in"},
		}); err != nil {
			return // expected: server rejects
		}
	}()

	server.handleProcessStartupRPC(proc)
	assert.Less(t, proc.Stage(), plugin.StageRunning)

	cancel()
	<-pluginDone
}

// TestStartupRPC_DependencySatisfied verifies that satisfied deps pass stage 1
// on the production startup path (handleProcessStartupRPC).
//
// VALIDATES: Plugin declaring dep on configured plugin passes stage 1.
// PREVENTS: False rejection of valid dependency declarations.
func TestStartupRPC_DependencySatisfied(t *testing.T) {
	t.Parallel()

	engineEnd, pluginEnd := net.Pipe()
	defer engineEnd.Close() //nolint:errcheck // test cleanup
	defer pluginEnd.Close() //nolint:errcheck // test cleanup

	engineMux := rpc.NewMuxConn(rpc.NewConn(engineEnd, engineEnd))
	defer engineMux.Close() //nolint:errcheck // test cleanup

	proc := process.NewProcess(plugin.PluginConfig{
		Name:     "test-dep-ok",
		Internal: true,
		Encoder:  "json",
	})
	proc.SetConn(plugipc.NewMuxPluginConn(engineMux))
	proc.SetRunning(true)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	reactor := &mockReactor{}
	server, _ := NewServer(&ServerConfig{
		Plugins: []plugin.PluginConfig{
			{Name: "test-dep-ok"},
			{Name: "bgp-adj-rib-in"},
		},
	}, reactor)
	server.ctx, server.cancel = context.WithCancel(ctx)
	server.coordinator = plugin.NewStartupCoordinator(1)

	pluginMux := rpc.NewMuxConn(rpc.NewConn(pluginEnd, pluginEnd))
	defer pluginMux.Close() //nolint:errcheck // test cleanup

	pluginDone := make(chan struct{})
	go func() {
		defer close(pluginDone)

		if _, err := pluginMux.CallRPC(ctx, rpc.MethodDeclareRegistration, &rpc.DeclareRegistrationInput{
			ProtocolVersion: rpc.ProtocolVersion,
			Dependencies:    []string{"bgp-adj-rib-in"},
		}); err != nil {
			return
		}

		select {
		case req := <-pluginMux.Requests():
			_ = pluginMux.SendResult(ctx, req.ID, &rpc.DeclareRegistrationOutput{ProtocolVersion: rpc.ProtocolVersion}) //nolint:errcheck // test
		case <-ctx.Done():
			return
		}

		if _, err := pluginMux.CallRPC(ctx, "ze-plugin-engine:declare-capabilities", &rpc.DeclareCapabilitiesInput{}); err != nil {
			return
		}

		select {
		case req := <-pluginMux.Requests():
			_ = pluginMux.SendOK(ctx, req.ID) //nolint:errcheck // test
		case <-ctx.Done():
			return
		}

		if _, err := pluginMux.CallRPC(ctx, "ze-plugin-engine:ready", nil); err != nil {
			return
		}
	}()

	server.handleProcessStartupRPC(proc)
	assert.Equal(t, plugin.StageRunning, proc.Stage())

	cancel()
	<-pluginDone
}

// TestRegistrationFromRPC verifies conversion from RPC types to engine types.
//
// VALIDATES: DeclareRegistrationInput correctly maps to PluginRegistration.
// PREVENTS: Lost fields or incorrect family mode mapping during conversion.
func TestRegistrationFromRPC(t *testing.T) {
	t.Parallel()

	input := &rpc.DeclareRegistrationInput{
		ProtocolVersion: rpc.ProtocolVersion,
		Families: []rpc.FamilyDecl{
			{Name: "ipv4/unicast", Mode: "both"},
			{Name: "ipv4/flow", Mode: "decode"},
			{Name: "ipv6/unicast", Mode: "encode"},
		},
		Commands:    []rpc.CommandDecl{{Name: "show-routes"}},
		WantsConfig: []string{"bgp", "environment"},
		Schemas: []rpc.SchemaDecl{{
			Module:    "ze-test",
			Namespace: "urn:ze:test",
			YANGText:  "module ze-test { }",
			Handlers:  []string{"test", "test/sub"},
		}},
	}

	reg := registrationFromRPC(input)

	assert.True(t, reg.Done)
	// "both" → appears in both lists
	assert.Contains(t, reg.Families, "ipv4/unicast")
	assert.Contains(t, reg.DecodeFamilies, "ipv4/unicast")
	// "decode" → only in DecodeFamilies
	assert.NotContains(t, reg.Families, "ipv4/flow")
	assert.Contains(t, reg.DecodeFamilies, "ipv4/flow")
	// "encode" → only in Families
	assert.Contains(t, reg.Families, "ipv6/unicast")
	assert.NotContains(t, reg.DecodeFamilies, "ipv6/unicast")

	assert.Equal(t, []string{"show-routes"}, reg.Commands)
	assert.Equal(t, []string{"bgp", "environment"}, reg.WantsConfigRoots)
}

// TestCapabilitiesFromRPC verifies conversion of capability declarations.
//
// VALIDATES: DeclareCapabilitiesInput correctly maps to PluginCapabilities.
// PREVENTS: Lost capability fields during conversion.
func TestCapabilitiesFromRPC(t *testing.T) {
	t.Parallel()

	input := &rpc.DeclareCapabilitiesInput{
		Capabilities: []rpc.CapabilityDecl{
			{Code: 73, Encoding: rpc.CapEncodingText, Payload: "router.example.com"},
			{Code: 64, Encoding: rpc.CapEncodingHex, Payload: "0078", Peers: []string{"192.168.1.1"}},
		},
	}

	caps := capabilitiesFromRPC(input)

	assert.True(t, caps.Done)
	require.Len(t, caps.Capabilities, 2)

	assert.Equal(t, uint8(73), caps.Capabilities[0].Code)
	assert.Equal(t, rpc.CapEncodingText, caps.Capabilities[0].Encoding)
	assert.Equal(t, "router.example.com", caps.Capabilities[0].Payload)
	assert.Empty(t, caps.Capabilities[0].Peers)

	assert.Equal(t, uint8(64), caps.Capabilities[1].Code)
	assert.Equal(t, rpc.CapEncodingHex, caps.Capabilities[1].Encoding)
	assert.Equal(t, "0078", caps.Capabilities[1].Payload)
	assert.Equal(t, []string{"192.168.1.1"}, caps.Capabilities[1].Peers)
}

// TestRegistrationFromRPCEdgeCases verifies edge cases in RPC-to-engine conversion.
//
// VALIDATES: Nil/empty inputs and unknown modes are handled gracefully.
// PREVENTS: Nil pointer dereference on empty input; silent misrouting on unknown mode.
func TestRegistrationFromRPCEdgeCases(t *testing.T) {
	t.Parallel()

	t.Run("nil_schema", func(t *testing.T) {
		t.Parallel()
		input := &rpc.DeclareRegistrationInput{
			ProtocolVersion: rpc.ProtocolVersion,
			Commands:        []rpc.CommandDecl{{Name: "status"}},
		}
		reg := registrationFromRPC(input)
		assert.Equal(t, []string{"status"}, reg.Commands)
		assert.True(t, reg.Done)
	})

	t.Run("empty_input", func(t *testing.T) {
		t.Parallel()
		input := &rpc.DeclareRegistrationInput{ProtocolVersion: rpc.ProtocolVersion}
		reg := registrationFromRPC(input)
		assert.True(t, reg.Done)
		assert.Empty(t, reg.Families)
		assert.Empty(t, reg.DecodeFamilies)
		assert.Empty(t, reg.Commands)
		assert.Empty(t, reg.WantsConfigRoots)
	})

	t.Run("unknown_mode_defaults_to_encode", func(t *testing.T) {
		t.Parallel()
		input := &rpc.DeclareRegistrationInput{
			ProtocolVersion: rpc.ProtocolVersion,
			Families: []rpc.FamilyDecl{
				{Name: "ipv4/unicast", Mode: "unknown-mode"},
			},
		}
		reg := registrationFromRPC(input)
		// Unknown mode falls into default case, treated as encode-only
		assert.Contains(t, reg.Families, "ipv4/unicast")
		assert.NotContains(t, reg.DecodeFamilies, "ipv4/unicast")
	})

	t.Run("empty_mode_defaults_to_encode", func(t *testing.T) {
		t.Parallel()
		input := &rpc.DeclareRegistrationInput{
			ProtocolVersion: rpc.ProtocolVersion,
			Families: []rpc.FamilyDecl{
				{Name: "ipv6/unicast", Mode: ""},
			},
		}
		reg := registrationFromRPC(input)
		assert.Contains(t, reg.Families, "ipv6/unicast")
		assert.NotContains(t, reg.DecodeFamilies, "ipv6/unicast")
	})

	t.Run("multi_word_commands", func(t *testing.T) {
		t.Parallel()
		input := &rpc.DeclareRegistrationInput{
			ProtocolVersion: rpc.ProtocolVersion,
			Commands: []rpc.CommandDecl{
				{Name: "show fixture rib"},
				{Name: "request fixture refresh"},
			},
		}
		reg := registrationFromRPC(input)
		assert.Equal(t, []string{"show fixture rib", "request fixture refresh"}, reg.Commands)
	})
}

// TestCapabilitiesFromRPCEdgeCases verifies edge cases in capability conversion.
//
// VALIDATES: Empty capability list and empty payload are handled.
// PREVENTS: Nil slice issues when plugin declares no capabilities.
func TestCapabilitiesFromRPCEdgeCases(t *testing.T) {
	t.Parallel()

	t.Run("empty_capabilities", func(t *testing.T) {
		t.Parallel()
		input := &rpc.DeclareCapabilitiesInput{}
		caps := capabilitiesFromRPC(input)
		assert.True(t, caps.Done)
		assert.Empty(t, caps.Capabilities)
	})

	t.Run("empty_payload", func(t *testing.T) {
		t.Parallel()
		// Empty payload is valid (e.g., RFC 2918 route-refresh)
		input := &rpc.DeclareCapabilitiesInput{
			Capabilities: []rpc.CapabilityDecl{
				{Code: 2, Encoding: rpc.CapEncodingText, Payload: ""},
			},
		}
		caps := capabilitiesFromRPC(input)
		require.Len(t, caps.Capabilities, 1)
		assert.Equal(t, uint8(2), caps.Capabilities[0].Code)
		assert.Empty(t, caps.Capabilities[0].Payload)
	})
}

// TestDispatchDecodeMPReach_Malformed verifies error handling for truncated MP_REACH_NLRI.
//
// VALIDATES: Engine returns RPC error for malformed hex input.
// PREVENTS: Panic or silent failure on truncated MP_REACH_NLRI data.
func TestDispatchDecodeMPReach_Malformed(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// Build a minimal CodecRPCHandler for decode-mp-reach that validates length.
	// Cannot import bgpserver (import cycle), so provide inline handler.
	s := &Server{ctx: ctx, rpcHandlers: map[string]func(json.RawMessage) (any, error){
		"ze-plugin-engine:decode-mp-reach": func(params json.RawMessage) (any, error) { //nolint:unparam // test stub returns nil result
			var input rpc.DecodeMPReachInput
			if err := json.Unmarshal(params, &input); err != nil {
				return nil, fmt.Errorf("invalid params: %w", err)
			}
			data, err := hex.DecodeString(input.Hex)
			if err != nil {
				return nil, fmt.Errorf("invalid hex: %w", err)
			}
			if len(data) < 5 {
				return nil, fmt.Errorf("MP_REACH_NLRI too short: %d bytes", len(data))
			}
			return map[string]string{"status": "ok"}, nil //nolint:nilnil // test stub
		},
	}}

	pluginEnd, engineEnd := net.Pipe()
	t.Cleanup(func() { _ = pluginEnd.Close(); _ = engineEnd.Close() })

	engineConn := plugipc.NewPluginConn(engineEnd, engineEnd)
	pluginConn := rpc.NewConn(pluginEnd, pluginEnd)
	proc := &process.Process{}

	// Only 2 bytes — too short for MP_REACH_NLRI (need at least AFI+SAFI+NHLen = 4)
	type errResult struct {
		err error
	}
	done := make(chan errResult, 1)
	go func() {
		// CallRPC returns RPC errors as Go errors directly.
		_, err := pluginConn.CallRPC(ctx, "ze-plugin-engine:decode-mp-reach", &rpc.DecodeMPReachInput{
			Hex: "0001",
		})
		done <- errResult{err}
	}()

	req, err := engineConn.ReadRequest(ctx)
	require.NoError(t, err)
	s.dispatchPluginRPC(proc, engineConn, req)

	malR := <-done
	require.Error(t, malR.err)
	assert.Contains(t, malR.err.Error(), "too short")
}

// TestDispatchAnswersRequestThatStoppedTheServer verifies that a plugin RPC whose
// own handler stops the server is still answered.
//
// VALIDATES: The reply travels on replyContext, which Stop does not cancel.
//
// PREVENTS: `request shutdown` stranding its caller. handleDaemonShutdown stops
//
//	the reactor, that reaches Server.Stop and cancels s.ctx, and writeAppended
//	returns ctx.Err() without writing a byte on a canceled context. The observer
//	in 35 functional tests then died on "no response for
//	ze-plugin-engine:dispatch-command" after every assertion had passed.
func TestDispatchAnswersRequestThatStoppedTheServer(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	callCtx, callCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer callCancel()

	// The handler cancels the server context, which is what Server.Stop does on
	// the shutdown path, and it does so BEFORE the reply is written.
	s := &Server{ctx: ctx, rpcHandlers: map[string]func(json.RawMessage) (any, error){
		"ze-plugin-engine:decode-mp-reach": func(json.RawMessage) (any, error) { //nolint:unparam // test stub: the success path is the case under test
			cancel()
			return map[string]string{"status": "ok"}, nil
		},
	}}

	pluginEnd, engineEnd := net.Pipe()
	t.Cleanup(func() { _ = pluginEnd.Close(); _ = engineEnd.Close() })

	engineConn := plugipc.NewPluginConn(engineEnd, engineEnd)
	pluginConn := rpc.NewConn(pluginEnd, pluginEnd)
	proc := &process.Process{}

	done := make(chan error, 1)
	go func() {
		_, err := pluginConn.CallRPC(callCtx, "ze-plugin-engine:decode-mp-reach", &rpc.DecodeMPReachInput{Hex: "0001"})
		done <- err
	}()

	req, err := engineConn.ReadRequest(callCtx)
	require.NoError(t, err)
	s.dispatchPluginRPC(proc, engineConn, req)

	require.NoError(t, <-done, "a request the engine already ran must be answered even though it stopped the server")
}

// TestHasConfiguredPluginRunCommand verifies that hasConfiguredPlugin matches
// compiled plugins by CompiledIdentity as well as by configured endpoint name,
// and never derives a compiled identity from a foreign external Run string.
//
// VALIDATES: Aliased compiled plugins (in-daemon and separate-process) match
// both their endpoint name and compiled registration identity.
// PREVENTS: Auto-loader launching duplicate plugin instances when config uses
// short endpoint aliases for compiled registrations.
func TestHasConfiguredPluginRunCommand(t *testing.T) {
	// A registered name keeps the case independent of which features this
	// binary was built with (registerSessionReadyPlugin restores the registry).
	const dottedImplementation = "test-has-configured-plugin-implementation"
	registerSessionReadyPlugin(t, dottedImplementation, false)

	s := &Server{
		config: &ServerConfig{
			Plugins: []plugin.PluginConfig{
				{Name: "adj-rib-in", CompiledPlugin: "bgp-adj-rib-in", SeparateProcess: true, Encoder: "json"},
				{Name: "rpki-decorator", CompiledPlugin: "bgp-rpki-decorator", SeparateProcess: true, Encoder: "json"},
				{Name: "ribout", Internal: true, Run: "ze." + dottedImplementation, Encoder: "json"},
				{Name: "my-custom-plugin", Encoder: "json", Internal: true},
				{Name: "foreign-watcher", Run: "/usr/local/bin/watcher bgp-rib", Encoder: "json"},
			},
		},
	}

	// Exact endpoint name match
	assert.True(t, s.hasConfiguredPlugin(keytest.Default("adj-rib-in")), "exact config name should match")
	assert.True(t, s.hasConfiguredPlugin(keytest.Default("my-custom-plugin")), "exact internal name should match")
	assert.True(t, s.hasConfiguredPlugin(keytest.Default("foreign-watcher")), "exact foreign endpoint name should match")

	// Compiled registration identity match under aliases and transports
	assert.True(t, s.hasConfiguredPlugin(keytest.Default("bgp-adj-rib-in")), "compiled registration identity should match")
	assert.True(t, s.hasConfiguredPlugin(keytest.Default("bgp-rpki-decorator")), "compiled registration identity should match")
	assert.True(t, s.hasConfiguredPlugin(keytest.Default(dottedImplementation)),
		"the ze. spelling on an internal config names the same implementation")

	// Foreign external Run arguments never confer compiled identity
	assert.False(t, s.hasConfiguredPlugin(keytest.Default("bgp-rib")), "foreign Run string must not match compiled identity")

	// No match
	assert.False(t, s.hasConfiguredPlugin(keytest.Default("bgp-nonexistent")), "non-existent plugin should not match")
	assert.False(t, s.hasConfiguredPlugin(instancekey.Key{}), "empty name should not match")
}

// TestByNameSendersRefuseHandshakingProcess verifies that every runtime by-name
// sender refuses a process still in its handshake without touching its bridge
// or wire connection, and that all-slot runtime walks omit it until StageRunning.
//
// VALIDATES: spec-single-owner-lifecycle-1-plugin-process AC-7 --
// CallFilterUpdate (compiled and foreign), CallResolverCacheClear,
// CaptureSourcePolicyOwners, EncodeNLRI, DecodeNLRI, and InspectPlugin refuse a
// handshaking process, while DoctorCheckPlugins, ResolverCacheOwners, and drift
// target collection omit it until StageRunning.
// PREVENTS: runtime callbacks interrupting a replacement's five-stage handshake.
func TestByNameSendersRefuseHandshakingProcess(t *testing.T) {
	s, err := NewServer(&ServerConfig{}, nil)
	require.NoError(t, err)
	require.NoError(t, s.StartWithContext(t.Context()))
	t.Cleanup(s.Stop)

	pm := process.NewProcessManager(nil)
	s.procManager.Store(pm)

	const (
		handshakingName = "handshaking-sender-target"
		handshakingReg  = "handshaking-sender-reg"
		foreignName     = "handshaking-foreign-filter"
		readyName       = "ready-sender-target"
		testFamily      = "ipv4/handshaking-test"
	)

	engineEnd, pluginEnd := net.Pipe()
	var wireBytes atomic.Int64
	readDone := make(chan struct{})
	go func() {
		defer close(readDone)
		buf := make([]byte, 256)
		for {
			n, readErr := pluginEnd.Read(buf)
			if n > 0 {
				wireBytes.Add(int64(n))
			}
			if readErr != nil {
				return
			}
		}
	}()
	t.Cleanup(func() {
		_ = engineEnd.Close()
		_ = pluginEnd.Close()
		<-readDone
	})

	var filterCalls, inspectCalls atomic.Int32
	conn := plugipc.NewPluginConn(engineEnd, engineEnd)
	bridge := rpc.NewDirectBridge()
	bridge.SetFilterSlot(func(*rpc.FilterRoute) (*rpc.FilterUpdateOutput, error) {
		filterCalls.Add(1)
		return &rpc.FilterUpdateOutput{Action: rpc.FilterAccept}, nil
	})
	bridge.SetRuntimeInspect(func(_ context.Context, input rpc.RuntimeInspectInput) (*rpc.RuntimeInspectOutput, error) {
		inspectCalls.Add(1)
		return &rpc.RuntimeInspectOutput{
			Kind:         input.Kind,
			PID:          os.Getpid(),
			RuntimeStats: &rpc.RuntimeInspectStats{NumGoroutines: 1},
		}, nil
	})
	bridge.SetReady()
	conn.SetBridge(bridge)

	handshaking := process.NewProcess(plugin.PluginConfig{
		Name:           handshakingName,
		Internal:       true,
		CompiledPlugin: handshakingReg,
	})
	markProcessRunning(t, handshaking)
	handshaking.SetStage(plugin.StageConfig)
	handshaking.SetConn(conn)
	handshakingRegData := &plugin.PluginRegistration{
		Name:              handshakingName,
		Done:              true,
		DecodeFamilies:    []string{testFamily},
		ResolverCaches:    []string{rpc.ResolverCacheIRR},
		SourcePolicyOwner: true,
		SourcePolicy:      true,
		DoctorChecks:      []plugin.DoctorCheckRegistration{{Name: "check-handshaking"}},
	}
	handshaking.SetRegistration(handshakingRegData)
	require.NoError(t, s.registry.Register(handshakingRegData))
	require.NoError(t, pm.Add(keytest.Default(handshakingName), handshaking))
	require.NoError(t, s.registerPluginDriftSubsystems(handshaking, []string{"drift-handshaking"}))

	// Foreign external filter endpoint (RegistrationName == "") also mid-handshake.
	foreignEngine, foreignPlugin := net.Pipe()
	t.Cleanup(func() {
		_ = foreignEngine.Close()
		_ = foreignPlugin.Close()
	})
	foreignConn := plugipc.NewPluginConn(foreignEngine, foreignEngine)
	foreignBridge := rpc.NewDirectBridge()
	foreignBridge.SetFilterSlot(func(*rpc.FilterRoute) (*rpc.FilterUpdateOutput, error) {
		filterCalls.Add(1)
		return &rpc.FilterUpdateOutput{Action: rpc.FilterAccept}, nil
	})
	foreignBridge.SetReady()
	foreignConn.SetBridge(foreignBridge)
	foreignProc := process.NewProcess(plugin.PluginConfig{Name: foreignName, Run: "/usr/bin/false"})
	foreignProc.SetStage(plugin.StageReady)
	foreignProc.SetConn(foreignConn)
	require.NoError(t, pm.Add(keytest.Default(foreignName), foreignProc))

	// Second truly running process to prove all-slot walks keep StageRunning plugins.
	readyProc := process.NewProcess(plugin.PluginConfig{Name: readyName, Internal: true})
	markProcessRunning(t, readyProc)
	readyProc.SetStage(plugin.StageRunning)
	readyProc.SetRegistration(&plugin.PluginRegistration{
		Name:           readyName,
		Done:           true,
		ResolverCaches: []string{rpc.ResolverCacheIRR},
		DoctorChecks:   []plugin.DoctorCheckRegistration{{Name: "check-ready"}},
	})
	require.NoError(t, pm.Add(keytest.Default(readyName), readyProc))
	require.NoError(t, s.registerPluginDriftSubsystems(readyProc, []string{"drift-ready"}))

	filterInput := rpc.FilterUpdateInput{Filter: "ingress"}
	filterRoute := rpc.InputFilterRoute(&filterInput)

	byNameCases := []struct {
		name    string
		call    func() error
		wantSub string
	}{
		{
			name: "CallFilterUpdate_compiled",
			call: func() error {
				_, callErr := s.CallFilterUpdate(t.Context(), handshakingReg, &filterRoute)
				return callErr
			},
			wantSub: "unknown plugin",
		},
		{
			name: "CallFilterUpdate_foreign",
			call: func() error {
				_, callErr := s.CallFilterUpdate(t.Context(), foreignName, &filterRoute)
				return callErr
			},
			wantSub: "unknown plugin",
		},
		{
			name: "CallResolverCacheClear",
			call: func() error {
				_, callErr := s.CallResolverCacheClear(t.Context(), handshakingName, &rpc.ResolverCacheClearInput{Cache: rpc.ResolverCacheIRR})
				return callErr
			},
			wantSub: "not running",
		},
		{
			name: "CaptureSourcePolicyOwners",
			call: func() error {
				_, callErr := s.CaptureSourcePolicyOwnersOf(keytest.Defaults(handshakingName))
				return callErr
			},
			wantSub: "unavailable",
		},
		{
			name: "EncodeNLRI",
			call: func() error {
				_, callErr := s.EncodeNLRI(testFamily, []string{"10.0.0.0/24"})
				return callErr
			},
			wantSub: "not running",
		},
		{
			name: "DecodeNLRI",
			call: func() error {
				_, callErr := s.DecodeNLRI(testFamily, "180a0000", false, false)
				return callErr
			},
			wantSub: "not running",
		},
		{
			name: "InspectPlugin",
			call: func() error {
				_, opErr := s.InspectPlugin(t.Context(), handshakingName, rpc.RuntimeInspectInput{Kind: rpc.RuntimeInspectRuntimeStats})
				if opErr == nil {
					return nil
				}
				return opErr
			},
			wantSub: "not running",
		},
	}

	for _, tc := range byNameCases {
		t.Run(tc.name, func(t *testing.T) {
			callErr := tc.call()
			require.Error(t, callErr)
			assert.Contains(t, callErr.Error(), tc.wantSub)
		})
	}

	assert.Zero(t, filterCalls.Load(), "handshaking process must not receive filter-update")
	assert.Zero(t, inspectCalls.Load(), "handshaking process must not receive runtime-inspect")
	assert.Zero(t, wireBytes.Load(), "handshaking process must receive zero RPC bytes before StageRunning")

	// All-slot runtime walks omit the handshaking process and keep the running one.
	doctorPlugins := s.DoctorCheckPlugins()
	assert.NotContains(t, doctorPlugins, handshakingName)
	assert.Contains(t, doctorPlugins, readyName)
	assert.Equal(t, []string{readyName}, s.ResolverCacheOwners(rpc.ResolverCacheIRR))
	assert.Equal(t, []string{"drift-ready"}, s.listPluginDriftSubsystems())
	assert.Empty(t, s.snapshotDriftTargets("drift-handshaking"))

	// Once the replacement reaches StageRunning, every sender and walk sees it.
	handshaking.SetStage(plugin.StageRunning)

	out, err := s.CallFilterUpdate(t.Context(), handshakingReg, &filterRoute)
	require.NoError(t, err)
	assert.Equal(t, rpc.FilterAccept, out.Action)
	assert.Equal(t, int32(1), filterCalls.Load())

	inspectRes, inspectErr := s.InspectPlugin(t.Context(), handshakingName, rpc.RuntimeInspectInput{Kind: rpc.RuntimeInspectRuntimeStats})
	require.Nil(t, inspectErr)
	require.NotNil(t, inspectRes)
	assert.Equal(t, int32(1), inspectCalls.Load())

	assert.Contains(t, s.DoctorCheckPlugins(), handshakingName)
	assert.Equal(t, []string{handshakingName, readyName}, s.ResolverCacheOwners(rpc.ResolverCacheIRR))
	assert.Equal(t, []string{"drift-handshaking", "drift-ready"}, s.listPluginDriftSubsystems())
}
