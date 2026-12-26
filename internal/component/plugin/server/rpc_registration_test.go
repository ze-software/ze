package server

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/callsite"
	"github.com/ze-software/ze/internal/core/ipc"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestRPCRegistrationTable verifies the builtin RPC registration table.
//
// VALIDATES: All handlers mapped to valid wire methods and unique CLI commands.
// PREVENTS: Lost handlers during migration from RegisterBuiltin pattern.
func TestRPCRegistrationTable(t *testing.T) {
	rpcs := dispatch.AllBuiltinRPCs()

	// Only server-package init() RPCs are visible here (handler/editor register
	// from their own packages and can't be imported due to cycle).
	assert.GreaterOrEqual(t, len(rpcs), 19, "expected at least 19 server RPCs")

	// Track uniqueness
	wireMethodsSeen := make(map[string]bool)

	for _, reg := range rpcs {
		t.Run(reg.WireMethod, func(t *testing.T) {
			// Valid wire method format
			_, _, err := ipc.ParseMethod(reg.WireMethod)
			require.NoError(t, err, "invalid wire method format")

			// Editor RPCs register handlers from the cli package (import cycle
			// prevents this test binary from importing it).
			if !strings.HasPrefix(reg.WireMethod, "ze-cli:editor-") {
				assert.NotNil(t, reg.Handler, "nil handler for %s", reg.WireMethod)
			}

			// Unique wire method
			assert.False(t, wireMethodsSeen[reg.WireMethod], "duplicate wire method: %s", reg.WireMethod)
			wireMethodsSeen[reg.WireMethod] = true
		})
	}
}

// TestRPCRegistrationPerModule verifies each module registers the expected RPCs.
//
// VALIDATES: Every registration declares the wire-method prefix OwnerPrefix
// derives from the package that registered it, and the server package itself
// registers its fixed set of ze-plugin RPCs.
// PREVENTS: Commands accidentally placed in wrong module, and a server-package
// RPC silently dropped or added. The server count reads only the server
// package's own registrations: other packages under internal/component/plugin
// own ze-plugin too (plugin/conformance registers ze-plugin:request-conformance),
// and which of them this binary links depends on what plugin/all imports.
func TestRPCRegistrationPerModule(t *testing.T) {
	rpcs := dispatch.AllBuiltinRPCs()
	require.NotEmpty(t, rpcs, "no RPC registered: the registry the counts read is empty")

	// The package this test is compiled into is the server package, so its
	// import path is read from the call rather than spelled a second time.
	serverPackage := callsite.Package(1)
	require.NotEmpty(t, serverPackage, "the server package path was not read from the call stack")

	counts := make(map[string]int)
	serverCounts := make(map[string]int)
	for _, reg := range rpcs {
		module, _, err := ipc.ParseMethod(reg.WireMethod)
		require.NoError(t, err, "invalid wire method: %s", reg.WireMethod)
		counts[module]++

		owned, err := dispatch.OwnerPrefix(reg.Registrar())
		require.NoError(t, err, "%s: its registrar owns no prefix", reg.WireMethod)
		assert.Equal(t, owned, module, "%s is registered by %s, which owns %s", reg.WireMethod, reg.Registrar(), owned)

		if reg.Registrar() != serverPackage {
			continue
		}
		serverCounts[module]++
	}

	assert.Greater(t, counts["ze-bgp"], 0, "ze-bgp RPCs registered via plugin/all")
	assert.Equal(t, 21, serverCounts["ze-plugin"], "ze-plugin RPCs the server package registers: its 15 system-* and 6 plugin RPCs (stable count, incl. ze-plugin:system-quiesce barrier and ze-plugin:system-plugin-restart)")
	assert.Zero(t, counts["ze-system"], "ze-system is no subsystem: the server package registers under ze-plugin")
	// ze-editor RPCs may or may not be loaded depending on plugin/all
	// ze-rib RPCs may or may not be loaded depending on plugin/all
}

// TestRPCRegistrationExpectedMethods verifies specific critical wire methods are present.
//
// VALIDATES: Essential commands are not accidentally removed.
// PREVENTS: Missing critical handlers after refactoring.
func TestRPCRegistrationExpectedMethods(t *testing.T) {
	rpcs := dispatch.AllBuiltinRPCs()

	methodMap := make(map[string]*dispatch.RPCRegistration, len(rpcs))
	for i := range rpcs {
		methodMap[rpcs[i].WireMethod] = &rpcs[i]
	}

	// Only server-package RPCs are visible here.
	// BGP handler RPCs (subscribe, rib, peer ops) are tested in handler_test.go.
	expectedMethods := []string{
		"ze-plugin:system-daemon-shutdown",
		"ze-plugin:system-daemon-reboot",
		"ze-plugin:system-daemon-quit",
		"ze-plugin:system-daemon-status",
		"ze-plugin:system-daemon-reload",
		"ze-plugin:system-help",
		"ze-plugin:system-command-list",
		"ze-plugin:system-plugin-restart",
		"ze-plugin:session-ready",
		"ze-plugin:session-bye",
	}

	for _, method := range expectedMethods {
		_, exists := methodMap[method]
		assert.True(t, exists, "missing expected wire method: %s", method)
	}
}

// TestRPCRegistrationLoadDispatcher verifies handlers load into RPCDispatcher.
//
// VALIDATES: AllBuiltinRPCs register with RPCDispatcher successfully.
// PREVENTS: Registration errors from invalid wire methods.
func TestRPCRegistrationLoadDispatcher(t *testing.T) {
	dispatcher := ipc.NewRPCDispatcher()

	for _, reg := range dispatch.AllBuiltinRPCs() {
		err := dispatcher.Register(reg.WireMethod, func(_ string, _ json.RawMessage) (any, error) {
			return struct{}{}, nil
		})
		require.NoError(t, err, "failed to register %s", reg.WireMethod)
	}

	// Only server-package RPCs are registered in this test's scope
	assert.True(t, dispatcher.HasMethod("ze-plugin:system-help"))
	assert.True(t, dispatcher.HasMethod("ze-plugin:session-ready"))
	// With plugin/all loaded, all RPCs are in scope
}

// TestRPCRegistrationToRegistry verifies the full RPC→conversion→registry integration path.
//
// VALIDATES: DeclareRegistrationInput fields flow through registrationFromRPC() into
// PluginRegistry, with correct command routing and family decode lookups.
// PREVENTS: Regression where RPC fields are converted but never reach the registry.
func TestRPCRegistrationToRegistry(t *testing.T) {
	t.Parallel()
	registry := plugin.NewPluginRegistry()

	input := &rpc.DeclareRegistrationInput{
		ProtocolVersion: rpc.ProtocolVersion,
		Families: []rpc.FamilyDecl{
			{Name: "ipv4/unicast", Mode: "both"},
			{Name: "ipv4/flow", Mode: "decode"},
			{Name: "l2vpn/evpn", Mode: "decode"},
			{Name: "ipv6/unicast", Mode: "encode"},
		},
		Commands: []rpc.CommandDecl{
			{Name: "show fixture rib"},
			{Name: "request fixture refresh"},
		},
		WantsConfig: []string{"bgp"},
		ConfigOperations: []rpc.ConfigOperationDecl{
			{Root: "bgp", Decompose: true, Operations: []rpc.ConfigOperationType{testOpAddPeer}},
		},
		Schemas: []rpc.SchemaDecl{{
			Module:    "ze-rib-conf",
			Namespace: "urn:ze:rib:conf",
			YANGText:  "module ze-rib-conf { }",
			Handlers:  []string{"rib"},
		}},
	}

	reg := registrationFromRPC(input)
	reg.Name = "rib"
	require.NoError(t, registry.Register(reg))

	// Verify multi-word commands are routable
	assert.Equal(t, "rib", registry.LookupCommand("show fixture rib"))
	assert.Equal(t, "rib", registry.LookupCommand("request fixture refresh"))
	assert.Empty(t, registry.LookupCommand("unknown cmd"))
	assert.Equal(t, input.ConfigOperations, reg.ConfigOperations)

	// Verify decode families registered
	assert.Equal(t, "rib", registry.LookupFamily("ipv4/flow"))
	assert.Equal(t, "rib", registry.LookupFamily("l2vpn/evpn"))
	assert.Equal(t, "rib", registry.LookupFamily("ipv4/unicast")) // "both" → also in decode

	// Verify encode-only family is NOT in decode lookup
	assert.Empty(t, registry.LookupFamily("ipv6/unicast"))

	// Verify GetDecodeFamilies returns all decode-registered families
	decodeFamilies := registry.GetDecodeFamilies()
	assert.Contains(t, decodeFamilies, "ipv4/flow")
	assert.Contains(t, decodeFamilies, "l2vpn/evpn")
	assert.Contains(t, decodeFamilies, "ipv4/unicast")
	assert.NotContains(t, decodeFamilies, "ipv6/unicast")

	// Verify command info includes encoding default
	info := registry.BuildCommandInfo()
	require.Contains(t, info, "rib")
	assert.Len(t, info["rib"], 2)
}

// TestRPCCapabilityToInjector verifies the full RPC→conversion→injector integration path.
//
// VALIDATES: DeclareCapabilitiesInput fields flow through capabilitiesFromRPC() into
// CapabilityInjector with correct payload decoding and per-peer scoping.
// PREVENTS: Capability bytes lost or corrupted between RPC and OPEN injection.
func TestRPCCapabilityToInjector(t *testing.T) {
	t.Parallel()
	injector := plugin.NewCapabilityInjector()

	input := &rpc.DeclareCapabilitiesInput{
		Capabilities: []rpc.CapabilityDecl{
			{Code: 73, Encoding: rpc.CapEncodingBase64, Payload: "dGVzdA=="},                       // global
			{Code: 64, Encoding: rpc.CapEncodingHex, Payload: "0078", Peers: []string{"10.0.0.1"}}, // per-peer
		},
	}

	caps := capabilitiesFromRPC(input)
	caps.PluginName = "hostname"
	require.NoError(t, injector.AddPluginCapabilities(caps))

	// Global capability available for any peer
	allCaps := injector.GetCapabilitiesForSelectors("10.0.0.2")
	require.Len(t, allCaps, 1)
	assert.Equal(t, uint8(73), allCaps[0].Code)
	assert.Equal(t, []byte("test"), allCaps[0].Value) // b64 "dGVzdA==" → "test"

	// Specific peer gets both global and per-peer
	peerCaps := injector.GetCapabilitiesForSelectors("10.0.0.1")
	require.Len(t, peerCaps, 2)

	// Per-peer comes first (takes precedence)
	assert.Equal(t, uint8(64), peerCaps[0].Code)
	assert.Equal(t, []byte{0x00, 0x78}, peerCaps[0].Value) // hex "0078"
	// Global second
	assert.Equal(t, uint8(73), peerCaps[1].Code)
}

// removed TestConnectionHandlerDeclaration and
// TestConnectionHandlerNoDeclaration along with the connection-handoff feature.
// fd passing (SCM_RIGHTS) needs a unix-domain socket, but ze talks to plugins
// over TLS, so handoff was unbuildable and had no consumer (plugins bind their
// own sockets from config). The whole API surface was removed.

// TestRPCRegistrationConflictThroughConversion verifies conflicts are detected
// when two plugins register via the RPC path.
//
// VALIDATES: Command/family conflicts detected even when registration comes from RPC input.
// PREVENTS: Silent command overwrites when multiple plugins register via YANG RPC.
func TestRPCRegistrationConflictThroughConversion(t *testing.T) {
	t.Parallel()
	registry := plugin.NewPluginRegistry()

	// First plugin registers via RPC
	input1 := &rpc.DeclareRegistrationInput{
		ProtocolVersion: rpc.ProtocolVersion,
		Commands:        []rpc.CommandDecl{{Name: "show fixture rib"}},
		Families:        []rpc.FamilyDecl{{Name: "ipv4/flow", Mode: "decode"}},
	}
	reg1 := registrationFromRPC(input1)
	reg1.Name = "rib"
	require.NoError(t, registry.Register(reg1))

	// Second plugin tries same command
	input2 := &rpc.DeclareRegistrationInput{
		ProtocolVersion: rpc.ProtocolVersion,
		Commands:        []rpc.CommandDecl{{Name: "show fixture rib"}},
	}
	reg2 := registrationFromRPC(input2)
	reg2.Name = "rib2"
	err := registry.Register(reg2)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "command conflict")

	// Third plugin tries same decode family
	input3 := &rpc.DeclareRegistrationInput{
		ProtocolVersion: rpc.ProtocolVersion,
		Families:        []rpc.FamilyDecl{{Name: "ipv4/flow", Mode: "decode"}},
	}
	reg3 := registrationFromRPC(input3)
	reg3.Name = "flowspec"
	err = registry.Register(reg3)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "family conflict")
}
