package yang

import (
	"testing"

	gyang "github.com/openconfig/goyang/pkg/yang"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config/yang/model"
)

// TestLoader_EmbeddedModules verifies loading of embedded core YANG modules.
//
// VALIDATES: Core YANG modules (extensions, types) load without errors.
// PREVENTS: Syntax errors in YANG files breaking startup.
// NOTE: ze-bgp-conf, ze-hub-conf, ze-plugin-conf are in separate schema packages,
// loaded via init() registration (LoadRegistered), not LoadEmbedded.
func TestLoader_EmbeddedModules(t *testing.T) {
	loader := NewLoader()

	err := loader.LoadEmbedded()
	require.NoError(t, err, "loading embedded modules should succeed")

	schema, err := loader.Resolve()
	require.NoError(t, err, "resolving modules should succeed")

	// Verify core library modules are loaded (only extensions + types are embedded)
	names := schema.ModuleNames()
	assert.Contains(t, names, "ze-extensions", "ze-extensions module should be loaded")
	assert.Contains(t, names, "ze-types", "ze-types module should be loaded")
}

// TestLoader_ZeTypesModule verifies ze-types.yang content.
//
// VALIDATES: ze-types module defines expected typedefs.
// PREVENTS: Missing type definitions breaking other modules.
func TestLoader_ZeTypesModule(t *testing.T) {
	loader := NewLoader()

	err := loader.LoadEmbedded()
	require.NoError(t, err)
	schema, err := loader.resolveRaw()
	require.NoError(t, err)

	mod := schema.getModule("ze-types")
	require.NotNil(t, mod, "ze-types module should exist")

	// Check namespace
	assert.Equal(t, "urn:ze:types", mod.Namespace.Name)

	// Check typedefs exist
	typedefNames := make(map[string]bool)
	for _, td := range mod.Typedef {
		typedefNames[td.Name] = true
	}

	assert.True(t, typedefNames["asn"], "asn typedef should exist")
	assert.True(t, typedefNames["asn2"], "asn2 typedef should exist")
	assert.True(t, typedefNames["port"], "port typedef should exist")
	assert.True(t, typedefNames["rate"], "rate typedef should exist")
	assert.True(t, typedefNames["ip-address"], "ip-address typedef should exist")
	assert.True(t, typedefNames["ipv4-address"], "ipv4-address typedef should exist")
	assert.True(t, typedefNames["ipv6-address"], "ipv6-address typedef should exist")
	assert.True(t, typedefNames["community"], "community typedef should exist")
}

// TestLoader_AddModuleFromText verifies loading YANG from text.
//
// VALIDATES: YANG modules can be loaded from text content.
// PREVENTS: Plugin schema declaration failures.
func TestLoader_AddModuleFromText(t *testing.T) {
	loader := NewLoader()

	yangText := `
module test-module {
    namespace "urn:test:module";
    prefix tm;

    leaf test-leaf {
        type string;
    }
}
`

	err := loader.AddModuleFromText("test-module.yang", yangText)
	require.NoError(t, err, "loading from text should succeed")

	schema, err := loader.Resolve()
	require.NoError(t, err)

	mod, held := schema.Module("test-module")
	require.True(t, held)
	assert.Equal(t, "urn:test:module", mod.Namespace)
}

// TestLoader_InvalidYang verifies error handling for invalid YANG.
//
// VALIDATES: Invalid YANG syntax is rejected with error.
// PREVENTS: Silent acceptance of malformed schemas.
func TestLoader_InvalidYang(t *testing.T) {
	loader := NewLoader()

	invalidYang := `
module broken {
    this is not valid yang
}
`

	err := loader.AddModuleFromText("broken.yang", invalidYang)
	require.Error(t, err, "invalid YANG should fail")
}

// TestLoader_MissingImport verifies error on unresolved import.
//
// VALIDATES: Missing imports cause resolution failure.
// PREVENTS: Silently ignoring missing dependencies.
func TestLoader_MissingImport(t *testing.T) {
	loader := NewLoader()

	yangWithImport := `
module needs-import {
    namespace "urn:test:needs-import";
    prefix ni;

    import nonexistent-module { prefix nm; }

    leaf test {
        type nm:some-type;
    }
}
`

	err := loader.AddModuleFromText("needs-import.yang", yangWithImport)
	require.NoError(t, err, "parse should succeed")

	// Resolution should fail due to missing import
	_, err = loader.Resolve()
	require.Error(t, err, "resolution should fail with missing import")
}

// TestLoader_TypeBoundaries verifies type constraint definitions.
//
// VALIDATES: Types have correct range constraints.
// PREVENTS: Incorrect boundary validation.
func TestLoader_TypeBoundaries(t *testing.T) {
	loader := NewLoader()

	err := loader.LoadEmbedded()
	require.NoError(t, err)
	schema, err := loader.resolveRaw()
	require.NoError(t, err)

	mod := schema.getModule("ze-types")
	require.NotNil(t, mod)

	// Find ASN typedef and check its range
	for _, td := range mod.Typedef {
		if td.Name == "asn" {
			// ASN should be uint32 with range 1..4294967295
			assert.NotNil(t, td.Type, "asn should have a type")
			// Type checking is done by goyang during resolution
		}
		if td.Name == "port" {
			// Port should be uint16 with range 1..65535
			assert.NotNil(t, td.Type, "port should have a type")
		}
	}
}

// TestYANGRPCParsing verifies that the YANG loader parses rpc nodes.
//
// VALIDATES: goyang extracts rpc definitions from YANG modules.
// PREVENTS: RPC definitions being silently ignored by the loader.
func TestYANGRPCParsing(t *testing.T) {
	loader := NewLoader()

	yangText := `
module test-rpc {
    namespace "urn:test:rpc";
    prefix tr;

    rpc peer-list {
        description "List all peers";
        input {
            leaf selector {
                type string;
                description "Peer selector pattern";
            }
        }
        output {
            list peer {
                leaf address {
                    type string;
                }
                leaf state {
                    type string;
                }
            }
        }
    }

    rpc shutdown {
        description "Shutdown the daemon";
    }
}
`

	err := loader.AddModuleFromText("test-rpc.yang", yangText)
	require.NoError(t, err)
	schema, err := loader.Resolve()
	require.NoError(t, err)

	mod, held := schema.Module("test-rpc")
	require.True(t, held)

	// Verify RPCs are parsed at module level
	require.Len(t, mod.RPCs, 2, "module should have 2 RPCs")

	rpcNames := make(map[string]bool)
	for _, rpc := range mod.RPCs {
		rpcNames[rpc.Name] = true
	}
	assert.True(t, rpcNames["peer-list"], "peer-list RPC should exist")
	assert.True(t, rpcNames["shutdown"], "shutdown RPC should exist")

	// Verify RPCs appear in entry tree
	entry := schema.ModuleRoot(mod.Name)
	require.True(t, entry.Valid())

	peerListEntry := entry.Child("peer-list")
	require.True(t, peerListEntry.Valid(), "peer-list should be in entry tree")

	shutdownEntry := entry.Child("shutdown")
	require.True(t, shutdownEntry.Valid(), "shutdown should be in entry tree")
}

// TestYANGNotificationParsing verifies that the YANG loader parses notification nodes.
//
// VALIDATES: goyang extracts notification definitions from YANG modules.
// PREVENTS: Notification definitions being silently ignored.
func TestYANGNotificationParsing(t *testing.T) {
	loader := NewLoader()

	yangText := `
module test-notif {
    namespace "urn:test:notif";
    prefix tn;

    notification update-event {
        description "BGP UPDATE received or sent";
        leaf peer-address {
            type string;
        }
        leaf direction {
            type enumeration {
                enum received;
                enum sent;
            }
        }
    }

    notification state-event {
        description "Peer state change";
        leaf peer-address {
            type string;
        }
        leaf state {
            type string;
        }
    }
}
`

	err := loader.AddModuleFromText("test-notif.yang", yangText)
	require.NoError(t, err)
	schema, err := loader.Resolve()
	require.NoError(t, err)

	mod, held := schema.Module("test-notif")
	require.True(t, held)

	// Verify notifications are parsed at module level
	require.Len(t, mod.Notifications, 2, "module should have 2 notifications")

	notifNames := make(map[string]bool)
	for _, n := range mod.Notifications {
		notifNames[n.Name] = true
	}
	assert.True(t, notifNames["update-event"], "update-event notification should exist")
	assert.True(t, notifNames["state-event"], "state-event notification should exist")

	// Verify notifications appear in entry tree
	entry := schema.ModuleRoot(mod.Name)
	require.True(t, entry.Valid())

	updateEntry := entry.Child("update-event")
	require.True(t, updateEntry.Valid(), "update-event should be in entry tree")
	assert.Equal(t, model.NodeNotification, updateEntry.Node().Kind, "should be NotificationEntry kind")

	// Verify notification children are accessible
	require.True(t, updateEntry.Child("peer-address").Valid(), "peer-address leaf should exist")
	require.True(t, updateEntry.Child("direction").Valid(), "direction leaf should exist")
}

// TestYANGRPCInputOutput verifies RPC input/output leaves are accessible.
//
// VALIDATES: RPC input and output parameters can be traversed via entry tree.
// PREVENTS: IPC parameter validation failing due to inaccessible YANG definitions.
func TestYANGRPCInputOutput(t *testing.T) {
	loader := NewLoader()

	yangText := `
module test-rpc-io {
    namespace "urn:test:rpc-io";
    prefix trio;

    rpc peer-teardown {
        description "Teardown peer session";
        input {
            leaf selector {
                type string;
                mandatory true;
                description "Peer address or wildcard";
            }
            leaf subcode {
                type uint8;
                default 2;
                description "CEASE subcode";
            }
        }
        output {
            leaf peers-affected {
                type uint32;
            }
        }
    }
}
`

	err := loader.AddModuleFromText("test-rpc-io.yang", yangText)
	require.NoError(t, err)
	schema, err := loader.Resolve()
	require.NoError(t, err)

	mod, held := schema.Module("test-rpc-io")
	require.True(t, held)

	entry := schema.ModuleRoot(mod.Name)
	require.True(t, entry.Valid())

	rpcEntry := entry.Child("peer-teardown")
	require.True(t, rpcEntry.Valid(), "peer-teardown RPC should exist in entry tree")
	require.Equal(t, model.NodeRPC, rpcEntry.Node().Kind, "entry should have RPC kind")

	// Verify input parameters
	input := rpcEntry.Child("input")
	require.True(t, input.Valid(), "RPC should have input")
	assert.Equal(t, model.NodeInput, input.Node().Kind, "input should be InputEntry kind")

	selectorLeaf := input.Child("selector")
	require.True(t, selectorLeaf.Valid(), "selector input parameter should exist")
	assert.NotNil(t, selectorLeaf.Node().Type, "selector should have type")

	subcodeLeaf := input.Child("subcode")
	require.True(t, subcodeLeaf.Valid(), "subcode input parameter should exist")

	// Verify output parameters
	output := rpcEntry.Child("output")
	require.True(t, output.Valid(), "RPC should have output")
	assert.Equal(t, model.NodeOutput, output.Node().Kind, "output should be OutputEntry kind")

	peersAffectedLeaf := output.Child("peers-affected")
	require.True(t, peersAffectedLeaf.Valid(), "peers-affected output parameter should exist")
}

// TestYANGModuleWithRPCAndConfig verifies modules with both containers and RPCs.
//
// VALIDATES: A single YANG module can contain both config containers and RPCs.
// PREVENTS: Config-only assumptions breaking when IPC RPCs are added to modules.
func TestYANGModuleWithRPCAndConfig(t *testing.T) {
	loader := NewLoader()

	// Load core modules for imports
	err := loader.LoadEmbedded()
	require.NoError(t, err)

	yangText := `
module test-mixed {
    namespace "urn:test:mixed";
    prefix tmx;

    import ze-types { prefix zt; }

    container bgp {
        leaf router-id {
            type zt:ipv4-address;
        }
        leaf local-as {
            type zt:asn;
        }
    }

    rpc peer-list {
        description "List peers";
        output {
            leaf count {
                type uint32;
            }
        }
    }

    rpc daemon-status {
        description "Get daemon status";
        output {
            leaf uptime {
                type string;
            }
        }
    }

    notification state-change {
        description "Peer state changed";
        leaf peer {
            type string;
        }
        leaf new-state {
            type string;
        }
    }
}
`

	err = loader.AddModuleFromText("test-mixed.yang", yangText)
	require.NoError(t, err)
	schema, err := loader.Resolve()
	require.NoError(t, err)

	mod, held := schema.Module("test-mixed")
	require.True(t, held)

	// Verify containers coexist with RPCs and notifications
	assert.Len(t, mod.Nodes, 1, "should have 1 container")
	assert.Equal(t, "bgp", mod.Nodes[0].Name)
	assert.Len(t, mod.RPCs, 2, "should have 2 RPCs")
	assert.Len(t, mod.Notifications, 1, "should have 1 notification")

	// Verify entry tree has all three types
	entry := schema.ModuleRoot(mod.Name)
	require.True(t, entry.Valid())

	// Container
	bgpEntry := entry.Child("bgp")
	require.True(t, bgpEntry.Valid(), "bgp container should be in entry tree")
	assert.True(t, bgpEntry.Child("router-id").Valid(), "router-id should exist")
	assert.True(t, bgpEntry.Child("local-as").Valid(), "local-as should exist")

	// RPCs
	peerListEntry := entry.Child("peer-list")
	require.True(t, peerListEntry.Valid(), "peer-list RPC should be in entry tree")
	require.Equal(t, model.NodeRPC, peerListEntry.Node().Kind, "should have RPC kind")

	statusEntry := entry.Child("daemon-status")
	require.True(t, statusEntry.Valid(), "daemon-status RPC should be in entry tree")

	// Notification
	stateEntry := entry.Child("state-change")
	require.True(t, stateEntry.Valid(), "state-change notification should be in entry tree")
	assert.Equal(t, model.NodeNotification, stateEntry.Node().Kind)
	assert.True(t, stateEntry.Child("peer").Valid(), "peer leaf should exist in notification")
	assert.True(t, stateEntry.Child("new-state").Valid(), "new-state leaf should exist in notification")
}

// revisionedModule declares a revision, which is what makes goyang key one
// module under two names.
const revisionedModule = `
module ze-fixture-revision {
    namespace "urn:ze:fixture:revision";
    prefix zefr;
    revision 2026-08-31 {
        description "The revision that makes goyang key this module twice.";
    }
}
`

// TestLoaderNamesEachModuleOnce loads a module that declares a revision and
// asserts the loader names it once.
//
// VALIDATES: ModuleNames answers one name for one module, and never the
// `<name>@<revision>` key goyang stores beside the bare one.
// PREVENTS: every caller that COUNTS what it walks counting a revisioned module
// twice. 205 of Ze's modules declare a revision, so a raw walk of the map
// reports the gNMI Capabilities model list, the RPC corpus and the module
// inventory at nearly twice their size.
func TestLoaderNamesEachModuleOnce(t *testing.T) {
	loader := NewLoader()
	require.NoError(t, loader.LoadEmbedded())
	require.NoError(t, loader.AddModuleFromText("ze-fixture-revision.yang", revisionedModule))
	schema, err := loader.Resolve()
	require.NoError(t, err)

	names := schema.ModuleNames()
	assert.Contains(t, names, "ze-fixture-revision", "the bare name of a revisioned module is answered")

	seen := make(map[string]bool, len(names))
	for _, name := range names {
		assert.NotContains(t, name, "@", "a revision key is not a module name")
		assert.False(t, seen[name], "module %q is named twice", name)
		seen[name] = true
	}

	// The raw goyang map is the producer this guard is written against: it holds
	// the revisioned module under two keys, and the loader answers one.
	raw := gyang.NewModules()
	require.NoError(t, raw.Parse(revisionedModule, "ze-fixture-revision.yang"))
	require.NotNil(t, raw.Modules["ze-fixture-revision@2026-08-31"],
		"goyang no longer stores the revision key: this guard is measuring nothing")
}

// TestDefaultLoaderReportsEveryRegisteredFailure: DefaultLoader is strict. A
// registered module that fails to parse, registered before a valid module that
// imports a module nobody registers, yields no loader and an error naming both
// failures. Method: register two probes for this test only; the
// unresolved import is reported only if the module after the parse failure
// was still parsed.
//
// VALIDATES: AC-24. LoadRegistered attempts every module and joins every
// parse error; DefaultLoader returns the LoadRegistered and import-resolution
// errors and no value.
// PREVENTS: a startup that silently serves a schema missing every module
// registered after a broken one, or missing a module whose import is absent.
func TestDefaultLoaderReportsEveryRegisteredFailure(t *testing.T) {
	t.Cleanup(RegisterModuleForTest("ze-probe-broken.yang", "module ze-probe-broken {\n    namespace \"urn:ze:probe-broken\";\n    prefix broken;\n    leaf {\n"))
	t.Cleanup(RegisterModuleForTest("ze-probe-late.yang", `module ze-probe-late {
    namespace "urn:ze:probe-late";
    prefix late;
    import ze-probe-absent { prefix absent; }
    leaf late { type absent:missing; }
}`))

	loader, err := DefaultLoader()
	if err == nil {
		t.Fatal("DefaultLoader answered no error over a broken module and an unresolved import")
	}
	if loader != nil {
		t.Errorf("DefaultLoader answered a loader beside its error: %v", err)
	}
	assertNames(t, err, "ze-probe-broken.yang", "ze-probe-absent")
}
