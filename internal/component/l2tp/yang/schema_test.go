package yang_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	_ "github.com/ze-software/ze/internal/component/cmd/clear/yang"
	_ "github.com/ze-software/ze/internal/component/cmd/show/yang"
	"github.com/ze-software/ze/internal/component/config/yang"
	_ "github.com/ze-software/ze/internal/component/l2tp/yang"
)

// TestSchema_ZeL2TPModule verifies ze-l2tp-conf.yang loads and has the
// expected top-level structure.
//
// VALIDATES: AC-1 -- minimal l2tp config parses via YANG schema.
// PREVENTS: Missing L2TP subsystem in YANG schema registry.
func TestSchema_ZeL2TPModule(t *testing.T) {
	schema, err := yang.DefaultLoader()
	require.NoError(t, err)

	mod, held := schema.Module("ze-l2tp-conf")
	require.True(t, held, "ze-l2tp-conf module should exist")
	assert.Equal(t, "urn:ze:l2tp:conf", mod.Namespace)
}

// TestSchema_ZeL2TPListingRPCsTakeOptionalID verifies the tunnel and session
// RPCs publish their ID input as optional, as `show l2tp tunnel` and
// `show l2tp session` answer: bare lists every one, an ID narrows to one.
//
// VALIDATES: the API declaration matches the one RPC that lists bare and
// narrows with an ID (handleTunnel, handleSession in l2tp/cmd).
// PREVENTS: API help and catalogues marking the ID REQUIRED for a call that
// answers without it.
func TestSchema_ZeL2TPListingRPCsTakeOptionalID(t *testing.T) {
	schema, err := yang.DefaultLoader()
	require.NoError(t, err)

	inputs := make(map[string]map[string]yang.LeafMeta)
	for _, rpc := range yang.ExtractRPCs(schema, "ze-l2tp-api") {
		leaves := make(map[string]yang.LeafMeta, len(rpc.Input))
		for _, leaf := range rpc.Input {
			leaves[leaf.Name] = leaf
		}
		inputs[rpc.Name] = leaves
	}
	for rpcName, idLeaf := range map[string]string{"tunnel": "tunnel-id", "session": "session-id"} {
		leaves, declared := inputs[rpcName]
		require.True(t, declared, "ze-l2tp-api declares rpc %s", rpcName)
		leaf, held := leaves[idLeaf]
		require.True(t, held, "rpc %s takes %s", rpcName, idLeaf)
		assert.False(t, leaf.Mandatory, "rpc %s lists every entry without %s", rpcName, idLeaf)
	}
	for _, retired := range []string{"tunnels", "sessions", "statistics"} {
		_, declared := inputs[retired]
		assert.False(t, declared, "retired rpc %s is folded into its singular subject", retired)
	}
}

// TestSchema_ZeL2TPEntry verifies the YANG entry has expected children.
//
// Protocol settings (enabled, max-tunnels, hello-interval, shared-secret)
// live under root l2tp{}. Listener endpoints live under environment{l2tp{}}.
//
// VALIDATES: AC-1 -- l2tp config leaves exist in schema at correct paths.
// PREVENTS: Config fields missing from YANG, causing parse rejection.
func TestSchema_ZeL2TPEntry(t *testing.T) {
	schema, err := yang.DefaultLoader()
	require.NoError(t, err)

	entry := schema.ModuleRoot("ze-l2tp-conf")
	require.True(t, entry.Valid(), "ze-l2tp-conf entry should exist")

	// Root-level l2tp{} has protocol settings.
	l2tpRoot := entry.Child("l2tp").Node()
	require.NotNil(t, l2tpRoot, "root l2tp container should exist")

	rootLeaves := []string{"enabled", "max-tunnels", "max-sessions", "auth-method", "allow-no-auth", "hello-interval", "shared-secret"}
	for _, name := range rootLeaves {
		assert.NotNil(t, l2tpRoot.Child(name), "root l2tp should have child %q", name)
	}

	// environment{l2tp{}} has listener endpoints only.
	hub := schema.ModuleRoot("ze-hub-conf")
	require.True(t, hub.Valid(), "ze-hub-conf entry should exist")
	environment := hub.Child("environment").Node()
	require.NotNil(t, environment, "environment container should exist")

	l2tpEnv := environment.Child("l2tp")
	require.NotNil(t, l2tpEnv, "l2tp container should exist under environment")
	owner, held := schema.Module(l2tpEnv.Module)
	require.True(t, held)
	assert.Equal(t, "urn:ze:l2tp:conf", owner.Namespace)

	server := l2tpEnv.Child("server")
	require.NotNil(t, server, "l2tp.server list should exist under environment")
	assert.Equal(t, "name", server.List.Key, "server list key should be 'name'")
}
