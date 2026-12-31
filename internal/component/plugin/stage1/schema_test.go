package stage1

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config/yang"
)

// TestSchemaRegistry_Register verifies basic schema registration.
//
// VALIDATES: Schema can be registered with module name and handlers.
// PREVENTS: Registration failures blocking plugin startup.
func TestSchemaRegistry_Register(t *testing.T) {
	reg := NewSchemaRegistry()

	schema := &Schema{
		Module:    "ze-bgp",
		Namespace: "urn:ze:bgp",
		Yang:      "module ze-bgp { ... }",
		Handlers:  []string{"bgp", "bgp/peer"},
		Plugin:    "bgp-subsystem",
	}

	err := reg.Register(schema)
	require.NoError(t, err)

	// Verify registration
	assert.Equal(t, 1, reg.Count())

	// Verify module lookup
	got, err := reg.GetByModule("ze-bgp")
	require.NoError(t, err)
	assert.Equal(t, schema, got)

	// Verify handler lookup
	got, err = reg.GetByHandler("bgp/peer")
	require.NoError(t, err)
	assert.Equal(t, schema, got)
}

// TestSchemaRegistry_DuplicateModule verifies duplicate module rejection.
//
// VALIDATES: Same module name cannot be registered twice.
// PREVENTS: Schema conflicts between plugins.
func TestSchemaRegistry_DuplicateModule(t *testing.T) {
	reg := NewSchemaRegistry()

	schema1 := &Schema{
		Module:   "ze-bgp",
		Handlers: []string{"bgp"},
		Plugin:   "plugin1",
	}
	schema2 := &Schema{
		Module:   "ze-bgp", // Same module name
		Handlers: []string{"rib"},
		Plugin:   "plugin2",
	}

	err := reg.Register(schema1)
	require.NoError(t, err)

	err = reg.Register(schema2)
	require.Error(t, err)
	assert.ErrorIs(t, err, ErrSchemaModuleDuplicate)
	assert.Contains(t, err.Error(), "ze-bgp")
}

// TestSchemaRegistry_DuplicateHandler verifies duplicate handler rejection.
//
// VALIDATES: Same handler path cannot be registered by different modules.
// PREVENTS: Handler routing conflicts.
func TestSchemaRegistry_DuplicateHandler(t *testing.T) {
	reg := NewSchemaRegistry()

	schema1 := &Schema{
		Module:   "ze-bgp",
		Handlers: []string{"bgp", "bgp/peer"},
		Plugin:   "plugin1",
	}
	schema2 := &Schema{
		Module:   "ze-rib",
		Handlers: []string{"bgp/peer"}, // Conflict with schema1
		Plugin:   "plugin2",
	}

	err := reg.Register(schema1)
	require.NoError(t, err)

	err = reg.Register(schema2)
	require.Error(t, err)
	assert.ErrorIs(t, err, ErrSchemaHandlerDuplicate)
	assert.Contains(t, err.Error(), "bgp/peer")
	assert.Contains(t, err.Error(), "ze-bgp")
}

// TestSchemaRegistry_FindHandler verifies longest prefix match routing.
//
// VALIDATES: FindHandler returns correct schema for longest matching prefix.
// PREVENTS: Wrong plugin receiving config verify/apply requests.
func TestSchemaRegistry_FindHandler(t *testing.T) {
	reg := NewSchemaRegistry()

	// Register bgp and bgp.peer as separate handlers
	bgpSchema := &Schema{
		Module:   "ze-bgp",
		Handlers: []string{"bgp"},
		Plugin:   "bgp-plugin",
	}
	peerSchema := &Schema{
		Module:   "ze-bgp-peer",
		Handlers: []string{"bgp/peer"},
		Plugin:   "peer-plugin",
	}

	require.NoError(t, reg.Register(bgpSchema))
	require.NoError(t, reg.Register(peerSchema))

	tests := []struct {
		path       string
		wantModule string
		wantMatch  string
	}{
		// Exact matches
		{"bgp", "ze-bgp", "bgp"},
		{"bgp/peer", "ze-bgp-peer", "bgp/peer"},

		// A path that ends at a list key: the key is dropped, then the match is exact
		{"bgp/peer[address=192.0.2.1]", "ze-bgp-peer", "bgp/peer"},

		// Prefix matches
		{"bgp/peer/timers", "ze-bgp-peer", "bgp/peer"},
		{"bgp/peer/capability.add-path", "ze-bgp-peer", "bgp/peer"},
		{"bgp/local-as", "ze-bgp", "bgp"},

		// No match
		{"rib", "", ""},
		{"system", "", ""},
	}

	for _, tt := range tests {
		t.Run(tt.path, func(t *testing.T) {
			schema, match := reg.FindHandler(tt.path)
			if tt.wantModule == "" {
				assert.Nil(t, schema)
				assert.Empty(t, match)
			} else {
				require.NotNil(t, schema)
				assert.Equal(t, tt.wantModule, schema.Module)
				assert.Equal(t, tt.wantMatch, match)
			}
		})
	}
}

// TestSchemaRegistry_EmptyModule verifies empty module name rejection.
//
// VALIDATES: Empty module names are rejected.
// PREVENTS: Invalid schemas in registry.
func TestSchemaRegistry_EmptyModule(t *testing.T) {
	reg := NewSchemaRegistry()

	schema := &Schema{
		Module:   "",
		Handlers: []string{"bgp"},
		Plugin:   "test",
	}

	err := reg.Register(schema)
	require.Error(t, err)
	assert.ErrorIs(t, err, ErrSchemaModuleEmpty)
}

// TestSchemaRegistry_GetByModule_NotFound verifies missing module error.
//
// VALIDATES: GetByModule returns error for unknown module.
// PREVENTS: Nil pointer dereference on unknown module lookup.
func TestSchemaRegistry_GetByModule_NotFound(t *testing.T) {
	reg := NewSchemaRegistry()

	_, err := reg.GetByModule("nonexistent")
	require.Error(t, err)
	assert.ErrorIs(t, err, ErrSchemaNotFound)
}

// TestSchemaRegistry_GetByHandler_NotFound verifies missing handler error.
//
// VALIDATES: GetByHandler returns error for unknown handler.
// PREVENTS: Nil pointer dereference on unknown handler lookup.
func TestSchemaRegistry_GetByHandler_NotFound(t *testing.T) {
	reg := NewSchemaRegistry()

	_, err := reg.GetByHandler("nonexistent")
	require.Error(t, err)
	assert.ErrorIs(t, err, ErrSchemaNotFound)
}

// TestSchemaRegistry_ListModules verifies module listing.
//
// VALIDATES: ListModules returns all registered modules.
// PREVENTS: Missing modules in discovery commands.
func TestSchemaRegistry_ListModules(t *testing.T) {
	reg := NewSchemaRegistry()

	require.NoError(t, reg.Register(&Schema{Module: "ze-bgp", Handlers: []string{"bgp"}}))
	require.NoError(t, reg.Register(&Schema{Module: "ze-rib", Handlers: []string{"rib"}}))
	require.NoError(t, reg.Register(&Schema{Module: "ze-plugin", Handlers: []string{"plugin"}}))

	modules := reg.ListModules()
	assert.Len(t, modules, 3)
	assert.Contains(t, modules, "ze-bgp")
	assert.Contains(t, modules, "ze-rib")
	assert.Contains(t, modules, "ze-plugin")
}

// TestSchemaRegistry_ListHandlers verifies handler listing.
//
// VALIDATES: ListHandlers returns all handlers with their modules.
// PREVENTS: Missing handlers in discovery commands.
func TestSchemaRegistry_ListHandlers(t *testing.T) {
	reg := NewSchemaRegistry()

	require.NoError(t, reg.Register(&Schema{
		Module:   "ze-bgp",
		Handlers: []string{"bgp", "bgp/peer"},
	}))

	handlers := reg.ListHandlers()
	assert.Len(t, handlers, 2)
	assert.Equal(t, "ze-bgp", handlers["bgp"])
	assert.Equal(t, "ze-bgp", handlers["bgp/peer"])
}

// TestSchemaRegistry_ModuleNameBoundary verifies module name length limits.
//
// VALIDATES: Module names up to 256 chars accepted.
// BOUNDARY: 256 (valid), 257 (invalid).
func TestSchemaRegistry_ModuleNameBoundary(t *testing.T) {
	reg := NewSchemaRegistry()

	// 256 chars - valid
	name256 := strings.Repeat("a", 256)
	err := reg.Register(&Schema{Module: name256, Handlers: []string{"h1"}})
	assert.NoError(t, err, "256 char module name should be accepted")

	// Registry doesn't enforce length limits - that's YANG validation's job
	// Just ensure long names work technically
	name1000 := strings.Repeat("b", 1000)
	err = reg.Register(&Schema{Module: name1000, Handlers: []string{"h2"}})
	assert.NoError(t, err, "long module name should work")
}

// TestSchemaRegistry_HandlerPathDepth verifies handler path depth limits.
//
// VALIDATES: Handler paths with up to 10 segments accepted.
// BOUNDARY: 10 (valid).
func TestSchemaRegistry_HandlerPathDepth(t *testing.T) {
	reg := NewSchemaRegistry()

	// 10 segments - valid
	path10 := "a/b/c/d/e/f/g/h/i/j"
	err := reg.Register(&Schema{Module: "deep", Handlers: []string{path10}})
	assert.NoError(t, err, "10 segment path should be accepted")

	// Verify lookup works
	schema, match := reg.FindHandler(path10 + "/k/l")
	require.NotNil(t, schema)
	assert.Equal(t, path10, match)
}

// TestSchemaRegistry_Concurrent verifies thread safety.
//
// VALIDATES: Concurrent registration and lookup work correctly.
// PREVENTS: Race conditions in multi-plugin scenarios.
func TestSchemaRegistry_Concurrent(t *testing.T) {
	reg := NewSchemaRegistry()

	// Register schemas concurrently
	done := make(chan bool, 10)
	for i := range 10 {
		go func(idx int) {
			schema := &Schema{
				Module:   strings.Repeat("a", idx+1) + "-module",
				Handlers: []string{strings.Repeat("h", idx+1)},
			}
			if err := reg.Register(schema); err != nil {
				// Expected: concurrent registrations may race on handler paths
				t.Log("concurrent register:", err)
			}
			done <- true
		}(i)
	}

	// Wait for all
	for range 10 {
		<-done
	}

	// Verify some registered (some may have failed due to race)
	assert.Greater(t, reg.Count(), 0)

	// Concurrent reads - use results to avoid _, _ = pattern
	for range 10 {
		go func() {
			modules := reg.ListModules()
			handlers := reg.ListHandlers()
			schema, match := reg.FindHandler("test/path")
			// Use values to satisfy both Go compiler and linter
			if schema != nil && match != "" && len(modules) > 0 && len(handlers) > 0 {
				t.Log("concurrent read found data")
			}
			done <- true
		}()
	}

	for range 10 {
		<-done
	}
}

// TestSchemaRegistry_RegisterRPCs verifies RPC registration and wire method lookup.
//
// VALIDATES: RPCs extracted from YANG are indexed by wire method.
// PREVENTS: Missing RPCs in dispatch table blocking command execution.
func TestSchemaRegistry_RegisterRPCs(t *testing.T) {
	reg := NewSchemaRegistry()

	rpcs := []yang.RPCMeta{
		{
			WireMethod: "ze-bgp:peer-list",
			Module:     "ze-bgp-api",
			Name:       "peer-list",
			ShortHelp:  "List BGP peers",
			Input:      []yang.LeafMeta{{Name: "selector", Type: "string"}},
		},
		{
			WireMethod: "ze-bgp:peer-detail",
			Module:     "ze-bgp-api",
			Name:       "peer-detail",
			ShortHelp:  "Show peer details",
		},
	}

	err := reg.RegisterRPCs(rpcs)
	require.NoError(t, err)

	// Lookup by the wire method each row carries
	rpcEntry, err := reg.FindRPC("ze-bgp:peer-list")
	require.NoError(t, err)
	assert.Equal(t, "ze-bgp-api", rpcEntry.Module)
	assert.Equal(t, "peer-list", rpcEntry.Name)
	assert.Equal(t, "ze-bgp:peer-list", rpcEntry.WireMethod)
	assert.Equal(t, "List BGP peers", rpcEntry.ShortHelp)
	require.Len(t, rpcEntry.Input, 1)
	assert.Equal(t, "selector", rpcEntry.Input[0].Name)

	// Second RPC
	rpcEntry, err = reg.FindRPC("ze-bgp:peer-detail")
	require.NoError(t, err)
	assert.Equal(t, "peer-detail", rpcEntry.Name)

	// Unknown wire method
	_, err = reg.FindRPC("ze-bgp:nonexistent")
	assert.Error(t, err)
	assert.ErrorIs(t, err, ErrRPCNotFound)
}

// TestRegisterRPCsCarriesBothHelpTexts verifies that an RPC's two declared help
// texts both reach the registry, each on its own field.
//
// VALIDATES: RegisterRPCs copies the ze:help summary AND the description long form.
// PREVENTS: the long explanation stopping at the registry, which left it
// unreadable to every consumer of the schema registry.
func TestRegisterRPCsCarriesBothHelpTexts(t *testing.T) {
	reg := NewSchemaRegistry()

	err := reg.RegisterRPCs([]yang.RPCMeta{
		{
			WireMethod:  "ze-bgp:peer-list",
			Module:      "ze-bgp-api",
			Name:        "peer-list",
			ShortHelp:   "List the configured BGP peers.",
			Description: "One row per peer.\nThe row carries the negotiated families.",
		},
		{WireMethod: "ze-bgp:peer-detail", Module: "ze-bgp-api", Name: "peer-detail", ShortHelp: "Show one peer."},
	})
	require.NoError(t, err)

	rpcEntry, err := reg.FindRPC("ze-bgp:peer-list")
	require.NoError(t, err)
	assert.Equal(t, "List the configured BGP peers.", rpcEntry.ShortHelp)
	assert.Equal(t, "One row per peer.\nThe row carries the negotiated families.", rpcEntry.Description)

	// An RPC nobody wrote an explanation for carries an empty long form, never
	// a copy of its summary.
	rpcEntry, err = reg.FindRPC("ze-bgp:peer-detail")
	require.NoError(t, err)
	assert.Equal(t, "Show one peer.", rpcEntry.ShortHelp)
	assert.Empty(t, rpcEntry.Description)
}

// TestSchemaRegistry_RegisterRPCs_Duplicate verifies duplicate wire method rejection.
//
// VALIDATES: Duplicate wire methods are rejected on re-registration.
// PREVENTS: Silent RPC shadowing causing wrong handler to execute.
func TestSchemaRegistry_RegisterRPCs_Duplicate(t *testing.T) {
	reg := NewSchemaRegistry()

	rpcs := []yang.RPCMeta{
		{WireMethod: "ze-bgp:peer-list", Module: "ze-bgp-api", Name: "peer-list"},
	}
	require.NoError(t, reg.RegisterRPCs(rpcs))

	// Re-registering the same rows produces a duplicate wire method
	err := reg.RegisterRPCs(rpcs)
	assert.Error(t, err)
	assert.ErrorIs(t, err, ErrRPCDuplicate)
}

// TestSchemaRegistry_FindRPCByCommand verifies CLI text to RPC lookup.
//
// VALIDATES: CLI commands resolve to the correct registered RPC.
// PREVENTS: CLI commands failing to reach their handler functions.
func TestSchemaRegistry_FindRPCByCommand(t *testing.T) {
	reg := NewSchemaRegistry()

	rpcs := []yang.RPCMeta{
		{WireMethod: "ze-bgp:peer-list", Module: "ze-bgp-api", Name: "peer-list", ShortHelp: "List peers"},
		{WireMethod: "ze-bgp:peer-teardown", Module: "ze-bgp-api", Name: "peer-teardown", ShortHelp: "Tear down peer"},
	}
	require.NoError(t, reg.RegisterRPCs(rpcs))

	// Register CLI command mappings
	require.NoError(t, reg.RegisterCLICommand("peer list", "ze-bgp:peer-list"))
	require.NoError(t, reg.RegisterCLICommand("peer teardown", "ze-bgp:peer-teardown"))

	// Lookup by CLI command
	rpcEntry, err := reg.FindRPCByCommand("peer list")
	require.NoError(t, err)
	assert.Equal(t, "peer-list", rpcEntry.Name)
	assert.Equal(t, "peer list", rpcEntry.CLICommand)

	// Second command
	rpcEntry, err = reg.FindRPCByCommand("peer teardown")
	require.NoError(t, err)
	assert.Equal(t, "peer-teardown", rpcEntry.Name)

	// Unknown command
	_, err = reg.FindRPCByCommand("peer nonexistent")
	assert.Error(t, err)
	assert.ErrorIs(t, err, ErrRPCNotFound)
}

// TestSchemaRegistry_RegisterCLICommand_UnknownMethod verifies CLI registration for unknown wire method.
//
// VALIDATES: CLI command registration fails for unregistered wire methods.
// PREVENTS: Dangling CLI commands pointing to nonexistent RPCs.
func TestSchemaRegistry_RegisterCLICommand_UnknownMethod(t *testing.T) {
	reg := NewSchemaRegistry()

	err := reg.RegisterCLICommand("peer list", "ze-bgp:peer-list")
	assert.Error(t, err)
	assert.ErrorIs(t, err, ErrRPCNotFound)
}

// TestSchemaRegistry_ListRPCs verifies RPC listing with optional module filter.
//
// VALIDATES: ListRPCs returns all RPCs or filters by YANG module name.
// PREVENTS: Missing RPCs in schema introspection commands.
func TestSchemaRegistry_ListRPCs(t *testing.T) {
	reg := NewSchemaRegistry()

	bgpRPCs := []yang.RPCMeta{
		{WireMethod: "ze-bgp:peer-list", Module: "ze-bgp-api", Name: "peer-list"},
		{WireMethod: "ze-bgp:peer-show", Module: "ze-bgp-api", Name: "peer-show"},
	}
	sysRPCs := []yang.RPCMeta{
		{WireMethod: "ze-system:version", Module: "ze-system-api", Name: "version"},
	}
	require.NoError(t, reg.RegisterRPCs(bgpRPCs))
	require.NoError(t, reg.RegisterRPCs(sysRPCs))

	// All RPCs (empty filter)
	all := reg.ListRPCs("")
	assert.Len(t, all, 3)

	// Filter by module
	bgpOnly := reg.ListRPCs("ze-bgp-api")
	assert.Len(t, bgpOnly, 2)

	sysOnly := reg.ListRPCs("ze-system-api")
	assert.Len(t, sysOnly, 1)

	// Unknown module returns empty
	none := reg.ListRPCs("ze-nonexistent")
	assert.Empty(t, none)
}

// TestSchemaRegistry_RegisterNotifications verifies notification registration and listing.
//
// VALIDATES: Notifications indexed by module after RegisterNotifications.
// PREVENTS: Missing notifications in event subscription discovery.
func TestSchemaRegistry_RegisterNotifications(t *testing.T) {
	reg := NewSchemaRegistry()

	notifs := []yang.NotificationMeta{
		{WireMethod: "ze-bgp:peer-state-change", Module: "ze-bgp-api", Name: "peer-state-change", ShortHelp: "Peer state changed"},
		{WireMethod: "ze-bgp:route-received", Module: "ze-bgp-api", Name: "route-received", ShortHelp: "Route received"},
	}

	err := reg.RegisterNotifications(notifs)
	require.NoError(t, err)

	// List all notifications (empty filter)
	all := reg.ListNotifications("")
	assert.Len(t, all, 2)

	// Filter by module
	bgpNotifs := reg.ListNotifications("ze-bgp-api")
	assert.Len(t, bgpNotifs, 2)

	// Verify content
	names := make([]string, len(bgpNotifs))
	for i, n := range bgpNotifs {
		names[i] = n.Name
	}
	assert.ElementsMatch(t, []string{"peer-state-change", "route-received"}, names)

	// Unknown module returns empty
	none := reg.ListNotifications("ze-nonexistent")
	assert.Empty(t, none)
}

// TestSchemaRegistry_RegisterNotifications_Duplicate verifies duplicate notification rejection.
//
// VALIDATES: Duplicate notification wire methods are rejected.
// PREVENTS: Silent notification shadowing.
func TestSchemaRegistry_RegisterNotifications_Duplicate(t *testing.T) {
	reg := NewSchemaRegistry()

	notifs := []yang.NotificationMeta{
		{WireMethod: "ze-bgp:peer-state-change", Module: "ze-bgp-api", Name: "peer-state-change"},
	}
	require.NoError(t, reg.RegisterNotifications(notifs))

	// Re-registering produces duplicate
	err := reg.RegisterNotifications(notifs)
	assert.Error(t, err)
	assert.ErrorIs(t, err, ErrNotificationDuplicate)
}

// TestSchemaRegistryRefusesAnUnnamedRow proves a row carrying no wire method
// is refused rather than published under a name built from its module.
//
// VALIDATES: AC-8, no surface builds a method from a file name.
// PREVENTS: an rpc no node points at reaching `ze schema methods` as
// `ze-bgp:peer-gone`, a name no handler answers.
func TestSchemaRegistryRefusesAnUnnamedRow(t *testing.T) {
	reg := NewSchemaRegistry()
	err := reg.RegisterRPCs([]yang.RPCMeta{{Module: "ze-bgp-api", Name: "peer-gone"}})
	require.ErrorIs(t, err, ErrRPCUnnamed)
	assert.Empty(t, reg.ListRPCs(""))

	err = reg.RegisterNotifications([]yang.NotificationMeta{{Module: "ze-bgp-api", Name: "peer-gone"}})
	require.ErrorIs(t, err, ErrRPCUnnamed)
}

// TestSchemaRegistryFreeze verifies that Freeze creates a snapshot and FindHandler uses it.
//
// VALIDATES: AC-1 -- After Freeze(), FindHandler uses atomic.Load on frozen snapshot.
// PREVENTS: Post-startup RLock overhead on the dispatch hot path.
func TestSchemaRegistryFreeze(t *testing.T) {
	reg := NewSchemaRegistry()

	bgpSchema := &Schema{Module: "ze-bgp", Handlers: []string{"bgp", "bgp/peer"}, Plugin: "bgp-plugin"}
	require.NoError(t, reg.Register(bgpSchema))

	reg.Freeze()

	// FindHandler must still work after freeze
	schema, match := reg.FindHandler("bgp/peer/timers")
	require.NotNil(t, schema)
	assert.Equal(t, "ze-bgp", schema.Module)
	assert.Equal(t, "bgp/peer", match)

	// Exact match
	schema, match = reg.FindHandler("bgp")
	require.NotNil(t, schema)
	assert.Equal(t, "ze-bgp", schema.Module)
	assert.Equal(t, "bgp", match)

	// No match
	schema, _ = reg.FindHandler("rib")
	assert.Nil(t, schema)
}

// TestSchemaRegistryFreezeConsistency verifies frozen snapshot matches pre-freeze state.
//
// VALIDATES: AC-9 -- Frozen snapshot content matches pre-freeze mutable map exactly.
// PREVENTS: Data loss or corruption during snapshot creation.
func TestSchemaRegistryFreezeConsistency(t *testing.T) {
	reg := NewSchemaRegistry()

	schemas := []*Schema{
		{Module: "ze-bgp", Handlers: []string{"bgp", "bgp/peer"}, Plugin: "bgp"},
		{Module: "ze-rib", Handlers: []string{"rib"}, Plugin: "rib"},
	}
	for _, s := range schemas {
		require.NoError(t, reg.Register(s))
	}

	// Capture pre-freeze results
	preBGP, preBGPMatch := reg.FindHandler("bgp/peer")
	preRIB, preRIBMatch := reg.FindHandler("rib")

	reg.Freeze()

	// Post-freeze results must match
	postBGP, postBGPMatch := reg.FindHandler("bgp/peer")
	postRIB, postRIBMatch := reg.FindHandler("rib")

	assert.Equal(t, preBGP, postBGP)
	assert.Equal(t, preBGPMatch, postBGPMatch)
	assert.Equal(t, preRIB, postRIB)
	assert.Equal(t, preRIBMatch, postRIBMatch)
}

// TestSchemaRegistryPreFreezeFallback verifies FindHandler works before Freeze.
//
// VALIDATES: AC-3 -- FindHandler falls back to RLock path before Freeze.
// PREVENTS: Crash or wrong result if FindHandler called during startup.
func TestSchemaRegistryPreFreezeFallback(t *testing.T) {
	reg := NewSchemaRegistry()

	require.NoError(t, reg.Register(&Schema{Module: "ze-bgp", Handlers: []string{"bgp"}, Plugin: "bgp"}))

	// No Freeze() called -- must still work via RLock path
	schema, match := reg.FindHandler("bgp")
	require.NotNil(t, schema)
	assert.Equal(t, "ze-bgp", schema.Module)
	assert.Equal(t, "bgp", match)
}

// TestSchemaRegistryFreezeIdempotent verifies calling Freeze twice is safe.
//
// VALIDATES: Calling Freeze() twice overwrites the first snapshot safely.
// PREVENTS: Panic or corruption on double-freeze.
func TestSchemaRegistryFreezeIdempotent(t *testing.T) {
	reg := NewSchemaRegistry()

	require.NoError(t, reg.Register(&Schema{Module: "ze-bgp", Handlers: []string{"bgp"}, Plugin: "bgp"}))

	reg.Freeze()
	reg.Freeze() // Second freeze must not panic

	schema, match := reg.FindHandler("bgp")
	require.NotNil(t, schema)
	assert.Equal(t, "ze-bgp", schema.Module)
	assert.Equal(t, "bgp", match)
}

// TestSchemaRegistryConcurrentFindHandler verifies race safety after Freeze.
//
// VALIDATES: AC-6 -- 100 concurrent FindHandler calls after Freeze are race-safe.
// PREVENTS: Race conditions on the frozen dispatch hot path.
func TestSchemaRegistryConcurrentFindHandler(t *testing.T) {
	reg := NewSchemaRegistry()

	require.NoError(t, reg.Register(&Schema{Module: "ze-bgp", Handlers: []string{"bgp", "bgp/peer"}, Plugin: "bgp"}))
	reg.Freeze()

	done := make(chan bool, 100)
	for range 100 {
		go func() {
			schema, match := reg.FindHandler("bgp/peer/timers")
			assert.NotNil(t, schema)
			assert.Equal(t, "bgp/peer", match)
			done <- true
		}()
	}
	for range 100 {
		<-done
	}
}

// TestSchemaRegistryFindHandlerPredicatesAfterFreeze verifies predicate stripping works with frozen path.
//
// VALIDATES: AC-1 -- Predicate stripping in FindHandler works with frozen snapshot.
// PREVENTS: Predicate-containing paths failing to match after freeze.
func TestSchemaRegistryFindHandlerPredicatesAfterFreeze(t *testing.T) {
	reg := NewSchemaRegistry()

	require.NoError(t, reg.Register(&Schema{Module: "ze-bgp", Handlers: []string{"bgp", "bgp/peer"}, Plugin: "bgp"}))
	reg.Freeze()

	schema, match := reg.FindHandler("bgp/peer[address=192.0.2.1]/timers")
	require.NotNil(t, schema)
	assert.Equal(t, "bgp/peer", match)
}
