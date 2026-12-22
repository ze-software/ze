package yang

import (
	"bytes"
	"go/parser"
	"go/token"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/config/yang/model"
)

// loadCmdModule is a test helper that loads a -cmd.yang file by path into a loader.
// The loader must already have LoadEmbedded() called (for ze-extensions import).
func loadCmdModule(t *testing.T, loader FixtureCompiler, path string) {
	t.Helper()
	content, err := os.ReadFile(path)
	require.NoError(t, err, "reading %s", path)
	err = loader.AddModuleFromText(path, string(content))
	require.NoError(t, err, "loading %s", path)
}

// Each consumer gets its own command tree, while its dispatch and help indexes
// describe the same aliases and typed arguments as that tree.
func TestBuildCommandMetadata(t *testing.T) {
	loader := newFixtureCompiler()
	require.NoError(t, loader.AddCoreSources())
	require.NoError(t, loader.AddModuleFromText("metadata-cmd.yang", `module metadata-cmd {
 namespace "urn:test:metadata"; prefix meta;
 import ze-extensions { prefix ze; }
 container show {
  config false;
  container zebra { config false; ze:command "meta:lookup"; }
  container antelope {
   config false; ze:command "meta:lookup"; ze:help "Lookup"; description "Explain lookup.";
   leaf count { type uint16; }
  }
 }
}`))
	schema, err := loader.Resolve()
	require.NoError(t, err)
	m := BuildCommandMetadata(schema)
	require.ElementsMatch(t, []string{"show antelope", "show zebra"}, m.WireToPaths["meta:lookup"])
	require.Equal(t, "show antelope", m.WireToPath["meta:lookup"])
	require.Equal(t, "Lookup", m.Descriptions["show antelope"])
	require.Equal(t, "Explain lookup.", m.Help["show antelope"])
	require.NotContains(t, m.Help, "show zebra")
	defs := m.ArgDefs["show antelope"]
	require.Len(t, defs, 1)
	require.Equal(t, "count", defs[0].Name())
	require.Equal(t, "uint16", defs[0].TypeName())

	delete(m.Tree.Children["show"].Children, "antelope")
	other := BuildCommandMetadata(schema)
	require.Contains(t, other.Tree.Children["show"].Children, "antelope")
}

// TestCommandExtension verifies ze:command extension is parsed from YANG with its WireMethod argument.
//
// VALIDATES: goyang parses ze:command with handler argument on config false containers.
// PREVENTS: Command tree walker missing executable command nodes or losing WireMethod.
func TestCommandExtension(t *testing.T) {
	loader := newFixtureCompiler()

	err := loader.AddCoreSources()
	require.NoError(t, err)

	yangText := `
module test-cmd {
    namespace "urn:test:cmd";
    prefix tcmd;

    import ze-extensions { prefix ze; }

    container peer {
        config false;
        ze:help "Peer operations";

        container list {
            config false;
            ze:command "ze-bgp:peer-list";
            ze:help "List all peers";
        }

        container add {
            config false;
            ze:command "ze-bgp:peer-create";
            ze:help "Add a new peer";

            leaf address {
                type string;
                ze:help "Peer address";
            }
        }

        container status {
            config false;
            ze:help "Status grouping (not a command, just a branch)";
        }
    }
}
`

	err = loader.AddModuleFromText("test-cmd.yang", yangText)
	require.NoError(t, err)
	schema, err := loader.Resolve()
	require.NoError(t, err)

	entry := schema.ModuleRoot("test-cmd").Module()
	require.NotNil(t, entry)

	peerEntry := entry.Root("peer")
	require.NotNil(t, peerEntry)
	assert.Equal(t, model.False, peerEntry.Config, "peer should be config false")
	assert.Equal(t, "", GetCommandExtension(peerEntry), "peer is a grouping, no handler")

	listEntry := peerEntry.Child("list")
	require.NotNil(t, listEntry)
	assert.Equal(t, "ze-bgp:peer-list", GetCommandExtension(listEntry))
	assert.True(t, hasCommandExtension(listEntry))

	addEntry := peerEntry.Child("add")
	require.NotNil(t, addEntry)
	assert.Equal(t, "ze-bgp:peer-create", GetCommandExtension(addEntry))
	assert.NotNil(t, addEntry.Child("address"), "add should have address leaf child")

	statusEntry := peerEntry.Child("status")
	require.NotNil(t, statusEntry)
	assert.False(t, hasCommandExtension(statusEntry), "status has no ze:command")
}

// TestEditShortcutExtension verifies ze:edit-shortcut extension is parsed from YANG.
//
// VALIDATES: goyang parses ze:edit-shortcut on command containers.
// PREVENTS: Edit mode missing shortcut commands.
func TestEditShortcutExtension(t *testing.T) {
	loader := newFixtureCompiler()

	err := loader.AddCoreSources()
	require.NoError(t, err)

	yangText := `
module test-shortcut {
    namespace "urn:test:shortcut";
    prefix ts;

    import ze-extensions { prefix ze; }

    container commit {
        config false;
        ze:command "ze-bgp:commit";
        ze:edit-shortcut;
        ze:help "Apply config changes";
    }

    container save {
        config false;
        ze:command "ze-bgp:save";
        ze:edit-shortcut;
        ze:help "Persist config";
    }

    container overview {
        config false;
        ze:command "ze-bgp:overview";
        ze:help "Show an overview (not an edit shortcut)";
    }
}
`

	err = loader.AddModuleFromText("test-shortcut.yang", yangText)
	require.NoError(t, err)
	schema, err := loader.Resolve()
	require.NoError(t, err)

	entry := schema.ModuleRoot("test-shortcut").Module()
	require.NotNil(t, entry)

	commitEntry := entry.Root("commit")
	require.NotNil(t, commitEntry)
	assert.Equal(t, "ze-bgp:commit", GetCommandExtension(commitEntry))
	assert.True(t, hasEditShortcutExtension(commitEntry), "commit should have ze:edit-shortcut")

	saveEntry := entry.Root("save")
	require.NotNil(t, saveEntry)
	assert.True(t, hasEditShortcutExtension(saveEntry), "save should have ze:edit-shortcut")

	overviewEntry := entry.Root("overview")
	require.NotNil(t, overviewEntry)
	assert.Equal(t, "ze-bgp:overview", GetCommandExtension(overviewEntry))
	assert.False(t, hasEditShortcutExtension(overviewEntry), "overview should NOT have ze:edit-shortcut")
}

// TestExtensionNilEntry verifies extension functions handle nil safely.
//
// VALIDATES: No panic on nil entry.
// PREVENTS: NPE in tree walker when entry is nil.
func TestExtensionNilEntry(t *testing.T) {
	assert.Equal(t, "", GetCommandExtension(nil))
	assert.False(t, hasCommandExtension(nil))
	assert.False(t, hasEditShortcutExtension(nil))
}

// cmdPluginBase is the relative path from this test package to the BGP plugins directory.
const cmdPluginBase = "../../../component/bgp/plugins/"

// cmdBase is the relative path from this test package to the general command plugins directory.
const cmdBase = "../../../component/cmd/"

// TestPeerCmdModule verifies ze-peer-cmd.yang (peer operations from cmd/peer plugin).
//
// VALIDATES: Peer command YANG module loads with correct hierarchy and WireMethod refs.
// PREVENTS: Peer commands missing or mislinked in the command tree.
func TestPeerCmdModule(t *testing.T) {
	loader := newFixtureCompiler()
	err := loader.AddCoreSources()
	require.NoError(t, err)
	loadCmdModule(t, loader, "../../../component/bgp/yang/ze-bgp-api.yang")
	loadCmdModule(t, loader, cmdPluginBase+"cmd/peer/yang/ze-peer-cmd.yang")
	schema, err := loader.Resolve()
	require.NoError(t, err)

	entry := schema.ModuleRoot("ze-peer-cmd").Module()
	require.NotNil(t, entry)

	show := entry.Root("show")
	require.NotNil(t, show)

	bgp := show.Child("bgp")
	require.NotNil(t, bgp)

	// Bare `show bgp` answers the whole BGP data, and the BGP peers are their own
	// subject, `show bgp peer`, answering the peer rows
	// (docs/architecture/api/commands.md, Design decisions, the three 2026-12-14
	// rows).
	assert.Equal(t, "ze-bgp:overview", GetCommandExtension(bgp), "`show bgp` carries the BGP overview command")
	require.NotNil(t, bgp.Child("peer"), "the `peer` container is the peer subject")
	assert.Equal(t, "ze-bgp:peers", GetCommandExtension(bgp.Child("peer")), "`show bgp peer` carries the peer rows command")
	assert.Nil(t, bgp.Child("summary"), "the `summary` container is retired in favor of `show bgp | summary`")
	assert.Nil(t, bgp.Child("health"), "the `health` container is retired in favor of `show bgp | status`")
	assert.Nil(t, bgp.Child("family"), "the `family` container is retired in favor of `show bgp peer | limit family`")
	assert.Equal(t, "ze-bgp:update-delay", GetCommandExtension(bgp.Child("update-delay")))

	request := entry.Root("request")
	require.NotNil(t, request)
	peer := request.Child("peer")
	require.NotNil(t, peer)
	assert.Equal(t, "", GetCommandExtension(peer), "peer grouping has no handler")
	assert.Equal(t, model.False, peer.Config)
	assert.Equal(t, "ze-bgp:peer-teardown", GetCommandExtension(peer.Child("teardown")))
	assert.Equal(t, "ze-bgp:peer-pause", GetCommandExtension(peer.Child("pause")))
	assert.Equal(t, "ze-bgp:peer-resume", GetCommandExtension(peer.Child("resume")))
	assert.Equal(t, "ze-bgp:peer-flush", GetCommandExtension(peer.Child("flush")))
	assert.Equal(t, "ze-bgp:plugin-session-peer-ready",
		GetCommandExtension(peer.Child("plugin").Child("session").Child("ready")))
}

// VALIDATES: The RPC and command trees expose the same notification inputs.
// PREVENTS: Clients enforcing the generic argument length on notification data.
func TestPeerNotificationInputLengths(t *testing.T) {
	loader := newFixtureCompiler()
	require.NoError(t, loader.AddCoreSources())
	loadCmdModule(t, loader, "../../../component/bgp/yang/ze-bgp-api.yang")
	loadCmdModule(t, loader, cmdPluginBase+"cmd/peer/yang/ze-peer-cmd.yang")
	schema, err := loader.Resolve()
	require.NoError(t, err)
	api := schema.ModuleRoot("ze-bgp-api").Module()
	peer := schema.ModuleRoot("ze-peer-cmd").Module().Root("request").Child("peer")
	for _, tc := range []struct {
		action, leaf string
		limit        uint64
	}{
		{"teardown", "message", 4075},
		{"disable", "message", 4075},
		{"notify", "text", 4075},
		{"notify", "hex", 8150},
	} {
		input := api.Root("peer-" + tc.action).Child("input")
		for _, parent := range []*model.Node{input, peer.Child(tc.action)} {
			leaf := parent.Child(tc.leaf)
			require.NotNil(t, leaf, "%s %s", tc.action, tc.leaf)
			require.NotNil(t, leaf.Type)
			assert.Equal(t, []model.Interval{{Max: model.Number{Magnitude: tc.limit}}}, leaf.Type.Lengths)
		}
	}
}

// TestRibCmdModule verifies ze-rib-cmd.yang (RIB operations from cmd/rib plugin).
//
// VALIDATES: RIB command YANG module loads with correct hierarchy and WireMethod refs.
// PREVENTS: RIB commands missing from the command tree.
func TestRibCmdModule(t *testing.T) {
	loader := newFixtureCompiler()
	err := loader.AddCoreSources()
	require.NoError(t, err)
	loadCmdModule(t, loader, cmdPluginBase+"rib/yang/ze-rib-api.yang")
	loadCmdModule(t, loader, cmdPluginBase+"cmd/rib/yang/ze-rib-cmd.yang")
	schema, err := loader.Resolve()
	require.NoError(t, err)

	entry := schema.ModuleRoot("ze-rib-cmd").Module()
	require.NotNil(t, entry)

	show := entry.Root("show")
	require.NotNil(t, show)
	// BGP's table is the bgp provider of show rib, and the RPF lookup is
	// sysrib's show rib rpf, so ze-rib-cmd.yang declares nothing under show bgp.
	assert.Nil(t, show.Child("bgp"), "ze-rib-cmd.yang declares nothing under show bgp")
	fleet := show.Child("fleet")
	require.NotNil(t, fleet)
	source := fleet.Child("source")
	require.NotNil(t, source)
	assert.Equal(t, "ze-bgp:fleet-source-bgp-rib", GetCommandExtension(source.Child("bgp-rib")))

	clear := entry.Root("clear")
	require.NotNil(t, clear)
	clearBGP := clear.Child("bgp")
	require.NotNil(t, clearBGP)
	ribClear := clearBGP.Child("rib")
	require.NotNil(t, ribClear)
	assert.Equal(t, "ze-bgp:rib-clear-in", GetCommandExtension(ribClear.Child("in")))
	assert.Equal(t, "ze-bgp:rib-clear-out", GetCommandExtension(ribClear.Child("out")))

	request := entry.Root("request")
	require.NotNil(t, request)
	requestBGP := request.Child("bgp")
	require.NotNil(t, requestBGP)
	ribRequest := requestBGP.Child("rib")
	require.NotNil(t, ribRequest)
	assert.Equal(t, "ze-bgp:rib-inject", GetCommandExtension(ribRequest.Child("inject")))
	assert.Equal(t, "ze-bgp:rib-withdraw", GetCommandExtension(ribRequest.Child("withdraw").Child("peer")))
	providerQuery := ribRequest.Child("provider-query")
	require.NotNil(t, providerQuery, "the bgp provider's hidden RPC has its node")
	assert.Equal(t, "ze-bgp:rib-provider-query", GetCommandExtension(providerQuery))
	assert.Equal(t, yangBooleanTrue, extensionArgument(providerQuery.Extensions, "hidden"))
	queryRoutes := ribRequest.Child("query-routes")
	require.NotNil(t, queryRoutes, "bgp-rib's hidden query command has its node")
	assert.Equal(t, "ze-bgp:rib-query-routes", GetCommandExtension(queryRoutes))
	assert.Equal(t, yangBooleanTrue, extensionArgument(queryRoutes.Extensions, "hidden"))
}

// VALIDATES: RIB clear and route mutation RPCs take the command's inputs in order.
// PREVENTS: A clear without a selector, a family on clear-in or a lost interface zone.
func TestRIBRPCInputsMatchCommands(t *testing.T) {
	loader := newFixtureCompiler()
	require.NoError(t, loader.AddCoreSources())
	loadCmdModule(t, loader, cmdPluginBase+"rib/yang/ze-rib-api.yang")
	loadCmdModule(t, loader, cmdPluginBase+"cmd/rib/yang/ze-rib-cmd.yang")
	schema, err := loader.Resolve()
	require.NoError(t, err)
	api := schema.ModuleRoot("ze-rib-api").Module()
	cmd := schema.ModuleRoot("ze-rib-cmd").Module()
	clearRIB := cmd.Root("clear").Child("bgp").Child("rib")
	request := cmd.Root("request").Child("bgp").Child("rib")
	for name, node := range map[string]*model.Node{
		"clear-in":  clearRIB.Child("in"),
		"clear-out": clearRIB.Child("out"),
		"inject":    request.Child("inject"),
		"withdraw":  request.Child("withdraw").Child("peer"),
	} {
		input := api.Root(name).Child("input")
		require.NotNil(t, input, name)
		require.NotNil(t, node, name)
		require.NotEmpty(t, node.Children, name)
		require.Len(t, input.Children, len(node.Children), name)
		for i, arg := range node.Children {
			leaf := input.Children[i]
			assert.Equal(t, arg.Name, leaf.Name, name)
			assert.Equal(t, arg.Mandatory, leaf.Mandatory, name)
			// Pattern indices belong to each module's own table. Compare
			// the shared declaration and its resolved base and typedefs.
			assert.Equal(t, arg.Origin, leaf.Origin, name)
			require.NotNil(t, arg.Type)
			require.NotNil(t, leaf.Type)
			assert.Equal(t, arg.Type.Kind, leaf.Type.Kind, name)
			assert.Equal(t, arg.Type.TypedefChain, leaf.Type.TypedefChain, name)
		}
	}
	for _, name := range []string{"clear-in", "clear-out"} {
		selector := api.Root(name).Child("input").Child("selector")
		require.NotNil(t, selector, name)
		assert.Equal(t, model.True, selector.Mandatory)
	}
	assert.Nil(t, api.Root("clear-in").Child("input").Child("family"))
	require.NotNil(t, api.Root("clear-out").Child("input").Child("family"))
}

// TestRefreshCmdModule verifies ze-refresh-cmd.yang (route refresh from route_refresh plugin).
//
// VALIDATES: Refresh command YANG module loads with correct hierarchy.
// PREVENTS: Route refresh commands missing from the command tree.
func TestRefreshCmdModule(t *testing.T) {
	loader := newFixtureCompiler()
	err := loader.AddCoreSources()
	require.NoError(t, err)
	loadCmdModule(t, loader, cmdPluginBase+"route_refresh/yang/ze-refresh-cmd.yang")
	schema, err := loader.Resolve()
	require.NoError(t, err)

	entry := schema.ModuleRoot("ze-refresh-cmd").Module()
	require.NotNil(t, entry)

	request := entry.Root("request")
	require.NotNil(t, request)
	peer := request.Child("peer")
	require.NotNil(t, peer)
	assert.Equal(t, "ze-bgp:peer-refresh", GetCommandExtension(peer.Child("refresh")))
	assert.Equal(t, "ze-bgp:peer-borr", GetCommandExtension(peer.Child("borr")))
	assert.Equal(t, "ze-bgp:peer-eorr", GetCommandExtension(peer.Child("eorr")))
	assert.Equal(t, "ze-bgp:peer-clear-soft", GetCommandExtension(peer.Child("clear").Child("soft")))
}

// TestMetaCmdModule verifies ze-command-meta-cmd.yang (introspection from command component).
//
// VALIDATES: Meta command YANG module loads with help, command, event, plugin groups.
// PREVENTS: Introspection commands missing from the command tree.
func TestMetaCmdModule(t *testing.T) {
	loader := newFixtureCompiler()
	err := loader.AddCoreSources()
	require.NoError(t, err)
	loadCmdModule(t, loader, "../../../plugins/meta/yang/ze-command-meta-cmd.yang")
	schema, err := loader.Resolve()
	require.NoError(t, err)

	entry := schema.ModuleRoot("ze-command-meta-cmd").Module()
	require.NotNil(t, entry)

	assert.Equal(t, "ze-meta:bgp-help", GetCommandExtension(entry.Root("help")))
	assert.Equal(t, "ze-meta:bgp-command-help", GetCommandExtension(entry.Root("show").Child("command").Child("help")))
	assert.Equal(t, "ze-meta:bgp-event-list", GetCommandExtension(entry.Root("show").Child("event").Child("list")))
	assert.Equal(t, "ze-meta:bgp-plugin-encoding", GetCommandExtension(entry.Root("plugin").Child("encoding")))
}

// TestSimpleCmdModules verifies cache, commit, subscribe, log, metrics cmd modules.
//
// VALIDATES: Simple command YANG modules load and have correct WireMethod refs.
// PREVENTS: Simple commands missing from the command tree.
func TestSimpleCmdModules(t *testing.T) {
	tests := []struct {
		name       string
		path       string
		module     string
		container  string
		wireMethod string
	}{
		{"commit", cmdPluginBase + "cmd/commit/yang/ze-cli-commit-cmd.yang", "ze-cli-commit-cmd", "request/commit", "ze-bgp:commit"},
		{"subscribe", cmdBase + "subscribe/yang/ze-cli-subscribe-cmd.yang", "ze-cli-subscribe-cmd", "request/subscribe", "ze-cmd:bgp-subscribe"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			loader := newFixtureCompiler()
			err := loader.AddCoreSources()
			require.NoError(t, err)
			loadCmdModule(t, loader, tt.path)
			schema, err := loader.Resolve()
			require.NoError(t, err)

			entry := schema.ModuleRoot(tt.module)
			require.True(t, entry.Valid())
			node := entry
			for seg := range strings.SplitSeq(tt.container, "/") {
				require.True(t, node.Child(seg).Valid(), "missing segment %q in path %q", seg, tt.container)
				node = node.Child(seg)
			}
			assert.Equal(t, tt.wireMethod, GetCommandExtension(node.Node()))
		})
	}
}

// TestCommitNoEditShortcut verifies ze-bgp:commit is NOT an edit shortcut.
// The editor's "commit" (config commit) is internal, not the ze-bgp:commit RPC (named route commits).
//
// VALIDATES: ze-bgp:commit does not have ze:edit-shortcut.
// PREVENTS: Confusion between editor commit and RPC commit.
func TestCommitNoEditShortcut(t *testing.T) {
	loader := newFixtureCompiler()
	err := loader.AddCoreSources()
	require.NoError(t, err)
	loadCmdModule(t, loader, cmdPluginBase+"cmd/commit/yang/ze-cli-commit-cmd.yang")
	schema, err := loader.Resolve()
	require.NoError(t, err)

	entry := schema.ModuleRoot("ze-cli-commit-cmd").Module()
	require.NotNil(t, entry)
	assert.False(t, hasEditShortcutExtension(entry.Root("commit")), "ze-bgp:commit is NOT an edit shortcut")
}

// TestLogCmdModule verifies the log plugin's command module.
//
// VALIDATES: ze-log-cmd, owned by the log plugin, declares show log levels,
// show log recent and request log level, each bound to its ze-log handler.
// PREVENTS: Plugin self-containment regressions for log commands.
func TestLogCmdModule(t *testing.T) {
	loader := newFixtureCompiler()
	err := loader.AddCoreSources()
	require.NoError(t, err)
	loadCmdModule(t, loader, "../../../plugins/log/yang/ze-log-cmd.yang")
	schema, err := loader.Resolve()
	require.NoError(t, err)

	entry := schema.ModuleRoot("ze-log-cmd").Module()
	require.NotNil(t, entry)

	show := entry.Root("show")
	require.NotNil(t, show)
	showLog := show.Child("log")
	require.NotNil(t, showLog)
	assert.Equal(t, "ze-log:bgp-log-levels", GetCommandExtension(showLog.Child("levels")))
	assert.Equal(t, "ze-log:bgp-log-recent", GetCommandExtension(showLog.Child("recent")))

	req := entry.Root("request")
	require.NotNil(t, req)
	reqLog := req.Child("log")
	require.NotNil(t, reqLog)
	assert.Equal(t, "ze-log:bgp-log-set", GetCommandExtension(reqLog.Child("level")))
}

// TestMetricsCmdModule verifies ze-cli-metrics-cmd.yang (metrics operations from cmd/metrics plugin).
//
// VALIDATES: Metrics command YANG module loads with metrics > values and metrics > list nodes.
// PREVENTS: Metrics commands missing from the command tree.
func TestMetricsCmdModule(t *testing.T) {
	loader := newFixtureCompiler()
	err := loader.AddCoreSources()
	require.NoError(t, err)
	loadCmdModule(t, loader, cmdBase+"metrics/yang/ze-cli-metrics-cmd.yang")
	schema, err := loader.Resolve()
	require.NoError(t, err)

	entry := schema.ModuleRoot("ze-cli-metrics-cmd").Module()
	require.NotNil(t, entry)

	showM := entry.Root("show")
	require.NotNil(t, showM)
	metrics := showM.Child("metrics")
	require.NotNil(t, metrics)
	assert.Equal(t, "ze-cmd:bgp-metrics-values", GetCommandExtension(metrics.Child("values")))
	assert.Equal(t, "ze-cmd:bgp-metrics-list", GetCommandExtension(metrics.Child("list")))
}

// TestRawCmdModule verifies ze-raw-cmd.yang (send bgp raw from cmd/raw plugin).
//
// VALIDATES: Raw command YANG module loads with send > bgp > raw node.
// PREVENTS: Raw command missing from the command tree.
func TestRawCmdModule(t *testing.T) {
	loader := newFixtureCompiler()
	err := loader.AddCoreSources()
	require.NoError(t, err)
	loadCmdModule(t, loader, cmdPluginBase+"cmd/raw/yang/ze-raw-cmd.yang")
	schema, err := loader.Resolve()
	require.NoError(t, err)

	entry := schema.ModuleRoot("ze-raw-cmd").Module()
	require.NotNil(t, entry)
	assert.Equal(t, "ze-bgp:peer-raw", GetCommandExtension(entry.Root("send").Child("bgp").Child("raw")))
	assert.Nil(t, entry.Root("peer"), "the path the form moved from must carry no node")
}

// TestUpdateCmdModule verifies ze-update-cmd.yang (send bgp update from cmd/update plugin).
//
// VALIDATES: Update command YANG module loads with send > bgp > update node.
// PREVENTS: Update command missing from the command tree.
func TestUpdateCmdModule(t *testing.T) {
	loader := newFixtureCompiler()
	err := loader.AddCoreSources()
	require.NoError(t, err)
	// ze-update-cmd imports ze-raw-cmd for the selector leaf send bgp update
	// inherits, so the module resolves only with it loaded.
	loadCmdModule(t, loader, cmdPluginBase+"cmd/raw/yang/ze-raw-cmd.yang")
	loadCmdModule(t, loader, cmdPluginBase+"cmd/update/yang/ze-update-cmd.yang")
	schema, err := loader.Resolve()
	require.NoError(t, err)

	entry := schema.ModuleRoot("ze-update-cmd").Module()
	require.NotNil(t, entry)
	assert.Equal(t, "ze-bgp:peer-update", GetCommandExtension(entry.Root("send").Child("bgp").Child("update")))
	assert.Nil(t, entry.Root("peer"), "the path the form moved from must carry no node")
}

// TestCliUpdateCmdModule verifies ze-cli-update-cmd.yang (update verb from cmd/update).
//
// VALIDATES: Update verb YANG module loads with update > system hierarchy (bgp peer removed).
// PREVENTS: Update verb missing from the command tree.
func TestCliUpdateCmdModule(t *testing.T) {
	loader := newFixtureCompiler()
	err := loader.AddCoreSources()
	require.NoError(t, err)
	loadCmdModule(t, loader, cmdBase+"update/yang/ze-cli-update-cmd.yang")
	schema, err := loader.Resolve()
	require.NoError(t, err)

	entry := schema.ModuleRoot("ze-cli-update-cmd").Module()
	require.NotNil(t, entry)

	update := entry.Root("update")
	require.NotNil(t, update, "update container must exist")
	assert.Equal(t, "", GetCommandExtension(update), "update is a grouping, no handler")

	assert.Nil(t, update.Child("bgp"), "update > bgp must not exist (update bgp peer prefix removed)")
	assert.Nil(t, update.Child("system"), "update anchor is bare after firmware command relocation")
}

// TestCliSetCmdModule verifies ze-cli-set-cmd.yang (set verb from cmd/set).
//
// VALIDATES: Set verb YANG module loads with set > system hierarchy (bgp peer removed).
// PREVENTS: Set verb missing from the command tree.
func TestCliSetCmdModule(t *testing.T) {
	loader := newFixtureCompiler()
	err := loader.AddCoreSources()
	require.NoError(t, err)
	loadCmdModule(t, loader, cmdBase+"set/yang/ze-cli-set-cmd.yang")
	schema, err := loader.Resolve()
	require.NoError(t, err)

	entry := schema.ModuleRoot("ze-cli-set-cmd").Module()
	require.NotNil(t, entry)

	set := entry.Root("set")
	require.NotNil(t, set, "set container must exist")
	assert.Equal(t, "", GetCommandExtension(set), "set is a grouping, no handler")

	assert.Nil(t, set.Child("bgp"), "set > bgp must not exist (set bgp peer with/save removed)")
	assert.Nil(t, set.Child("system"), "set anchor is bare after host command relocation")
}

// TestPeerCmdModuleOwnsDeleteBgpPeer verifies the BGP peer command owner declares
// delete > bgp > peer (ze-bgp:peer-delete), relocated out of the central delete
// schema, which is now a bare verb-root anchor.
func TestPeerCmdModuleOwnsDeleteBgpPeer(t *testing.T) {
	loader := newFixtureCompiler()
	require.NoError(t, loader.AddCoreSources())
	loadCmdModule(t, loader, "../../../component/bgp/yang/ze-bgp-api.yang")
	loadCmdModule(t, loader, "../../../component/bgp/plugins/cmd/peer/yang/ze-peer-cmd.yang")
	schema, err := loader.Resolve()
	require.NoError(t, err)

	entry := schema.ModuleRoot("ze-peer-cmd").Module()
	require.NotNil(t, entry)

	peer := entry.Root("delete").Child("bgp").Child("peer")
	require.NotNil(t, peer, "delete > bgp > peer must exist in the peer owner module")
	assert.Equal(t, "ze-bgp:peer-delete", GetCommandExtension(peer))
}

// TestCliDeleteCmdModule verifies the central delete verb module is a bare
// verb-root anchor: the `delete` container exists with no handler and no bgp
// subtree (delete bgp peer moved to the BGP peer command owner).
func TestCliDeleteCmdModule(t *testing.T) {
	loader := newFixtureCompiler()
	require.NoError(t, loader.AddCoreSources())
	loadCmdModule(t, loader, cmdBase+"delete/yang/ze-cli-delete-cmd.yang")
	schema, err := loader.Resolve()
	require.NoError(t, err)

	entry := schema.ModuleRoot("ze-cli-delete-cmd").Module()
	require.NotNil(t, entry)

	deleteRoot := entry.Root("delete")
	require.NotNil(t, deleteRoot, "delete container must exist")
	assert.Equal(t, "", GetCommandExtension(deleteRoot), "delete is a bare verb-root anchor, no handler")
	assert.Nil(t, deleteRoot.Child("bgp"), "delete > bgp must not exist in the central anchor (owned by the peer module)")
}

// TestBuildCommandTree verifies BuildCommandTree merges multiple -cmd modules into one command.Node tree.
//
// VALIDATES: Multiple YANG modules with overlapping containers merge correctly into command.Node.
// PREVENTS: Commands missing or duplicated when multiple plugins contribute to the same tree branch.
func TestBuildCommandTree(t *testing.T) {
	loader := newFixtureCompiler()
	err := loader.AddCoreSources()
	require.NoError(t, err)

	// Load 3 modules that all contribute to the "request > peer" container
	loadCmdModule(t, loader, "../../../component/bgp/yang/ze-bgp-api.yang")
	loadCmdModule(t, loader, cmdPluginBase+"cmd/peer/yang/ze-peer-cmd.yang")
	loadCmdModule(t, loader, cmdPluginBase+"cmd/raw/yang/ze-raw-cmd.yang")
	loadCmdModule(t, loader, cmdPluginBase+"route_refresh/yang/ze-refresh-cmd.yang")
	// Load a non-overlapping module
	loadCmdModule(t, loader, cmdPluginBase+"cmd/cache/yang/ze-cli-cache-cmd.yang")

	schema, err := loader.Resolve()
	require.NoError(t, err)

	tree := BuildCommandTree(schema)
	require.NotNil(t, tree)

	// "cache" moved under show and request verbs from ze-cli-cache-cmd
	assert.Nil(t, tree.Children["cache"])
	showCache := tree.Children["show"].Children["cache"]
	require.NotNil(t, showCache, "show > cache should exist")
	assert.Equal(t, "ze-bgp:cache-list", showCache.WireMethod)

	// "send" at top level from ze-raw-cmd, with the protocol keyword under it
	send := tree.Children["send"]
	require.NotNil(t, send, "send should exist (from ze-raw-cmd)")
	sendBGP := send.Children["bgp"]
	require.NotNil(t, sendBGP, "send > bgp from ze-raw-cmd")
	require.NotNil(t, sendBGP.Children["raw"], "send.bgp.raw from ze-raw-cmd")
	assert.Equal(t, "ze-bgp:peer-raw", sendBGP.Children["raw"].WireMethod)

	// Lifecycle actions moved under request > peer
	request := tree.Children["request"]
	require.NotNil(t, request, "request should exist")
	reqPeer := request.Children["peer"]
	require.NotNil(t, reqPeer, "request > peer should exist")

	// From ze-refresh-cmd
	require.NotNil(t, reqPeer.Children["refresh"], "request.peer.refresh from ze-refresh-cmd")
	assert.Equal(t, "ze-bgp:peer-refresh", reqPeer.Children["refresh"].WireMethod)
	assert.NotNil(t, reqPeer.Children["borr"], "request.peer.borr from ze-refresh-cmd")

	// Deep merge: request > peer > clear > soft from ze-refresh-cmd
	clearNode := reqPeer.Children["clear"]
	require.NotNil(t, clearNode, "request.peer.clear should exist")
	assert.Equal(t, "", clearNode.WireMethod, "request.peer.clear is grouping")
	require.NotNil(t, clearNode.Children["soft"], "request.peer.clear.soft from ze-refresh-cmd")
	assert.Equal(t, "ze-bgp:peer-clear-soft", clearNode.Children["soft"].WireMethod)

	assert.Nil(t, tree.Children["summary"])
}

// TestBuildCommandTreeEmpty verifies BuildCommandTree handles no -cmd modules.
//
// VALIDATES: Empty tree returned when no command modules are loaded.
// PREVENTS: Nil panic when no plugins are registered.
func TestBuildCommandTreeEmpty(t *testing.T) {
	loader := newFixtureCompiler()
	err := loader.AddCoreSources()
	require.NoError(t, err)
	schema, err := loader.Resolve()
	require.NoError(t, err)

	tree := BuildCommandTree(schema)
	require.NotNil(t, tree)
	assert.Empty(t, tree.Children)
}

// TestBuildCommandTreeCommandNodes verifies only ze:command nodes become leaves with descriptions.
//
// VALIDATES: Grouping containers (no ze:command) have no description; command nodes have their YANG description.
// PREVENTS: Grouping nodes showing up as executable commands in completions.
func TestBuildCommandTreeCommandNodes(t *testing.T) {
	loader := newFixtureCompiler()
	err := loader.AddCoreSources()
	require.NoError(t, err)
	loadCmdModule(t, loader, cmdPluginBase+"rib/yang/ze-rib-api.yang")
	loadCmdModule(t, loader, cmdPluginBase+"cmd/rib/yang/ze-rib-cmd.yang")
	// show rib is declared by the system RIB; BGP's table is its bgp provider.
	loadCmdModule(t, loader, "../../../component/sysrib/yang/ze-sysrib-cmd.yang")
	schema, err := loader.Resolve()
	require.NoError(t, err)

	tree := BuildCommandTree(schema)
	require.NotNil(t, tree)

	show := tree.Children["show"]
	require.NotNil(t, show)
	assert.Nil(t, show.Children["bgp"], "ze-rib-cmd.yang declares nothing under show bgp: BGP's table is the bgp provider of show rib")

	rib := show.Children["rib"]
	require.NotNil(t, rib)
	assert.Equal(t, "ze-sysrib:show-rib", rib.WireMethod, "show rib is the system RIB's command")
	require.NotEmpty(t, rib.ShortHelp, "show rib has its YANG summary")
	assert.NotContains(t, rib.ShortHelp, "\n", "a summary is one line")

	rpf := rib.Children["rpf"]
	require.NotNil(t, rpf)
	assert.Equal(t, "ze-sysrib:show-rib-rpf", rpf.WireMethod, "a command node carries its command children")
	assert.Nil(t, rib.Children["best"], "| best is a view of show rib, never a child command")
	assert.Nil(t, rib.Children["status"], "| status is a view, never a child command")
	assert.Nil(t, rib.Children["protocol"], "a protocol is selected with | limit protocol, never a child command")
	assert.Nil(t, rib.Children["bgp"], "show rib bgp is provider sugar and no schema node")

	clear := tree.Children["clear"]
	require.NotNil(t, clear)
	clearRIB := clear.Children["bgp"].Children["rib"]
	require.NotNil(t, clearRIB)
	// A grouping node still receives its module's declared SUMMARY. The
	// sentence itself is authored content that changes. So this asserts the
	// shape the spec guarantees rather than one string. A summary is present,
	// and it is one line. Pinning the sentence made this test fail the day an
	// author added the full stop the house style asks for.
	require.NotEmpty(t, clearRIB.ShortHelp, "clear bgp rib grouping gets its YANG description")
	assert.NotContains(t, clearRIB.ShortHelp, "\n", "a summary is one line, and the long form belongs in the description")
	assert.Equal(t, "", clearRIB.WireMethod, "clear bgp rib grouping has no WireMethod")
	assert.Equal(t, "ze-bgp:rib-clear-in", clearRIB.Children["in"].WireMethod)
	assert.Equal(t, "ze-bgp:rib-clear-out", clearRIB.Children["out"].WireMethod)

	request := tree.Children["request"]
	require.NotNil(t, request)
	requestRIB := request.Children["bgp"].Children["rib"]
	require.NotNil(t, requestRIB)
	// The bgp provider's hidden RPC (child 4 D-1, AC-14):
	// forwardRibRoutes answers it (child 4 D-1, AC-14).
	providerQuery := requestRIB.Children["provider-query"]
	require.NotNil(t, providerQuery)
	assert.Equal(t, "ze-bgp:rib-provider-query", providerQuery.WireMethod)
	assert.True(t, providerQuery.Hidden, "the provider's RPC is reached through show rib, never typed")
	assert.Contains(t, providerQuery.ShortHelp, "show rib bgp", "its summary names the line it answers")
	// bgp-rib's hidden query command, which carries the rpc the deleted node pointed at.
	queryRoutes := requestRIB.Children["query-routes"]
	require.NotNil(t, queryRoutes)
	assert.Equal(t, "ze-bgp:rib-query-routes", queryRoutes.WireMethod)
	assert.True(t, queryRoutes.Hidden)
	require.NotEmpty(t, queryRoutes.ShortHelp)
	assert.Equal(t, "ze-bgp:rib-inject", requestRIB.Children["inject"].WireMethod)
	assert.Equal(t, "", requestRIB.Children["withdraw"].WireMethod, "request bgp rib withdraw groups the withdraw actions and has no WireMethod")
	assert.Equal(t, "ze-bgp:rib-withdraw", requestRIB.Children["withdraw"].Children["peer"].WireMethod)
	// Verify command package is used (tree is *command.Node from BuildCommandTree)
	require.IsType(t, &command.Node{}, tree)
}

// TestSystemCmdModuleLoads verifies ze-system-cmd.yang loads and has expected structure.
//
// VALIDATES: System command YANG module loads with correct hierarchy and WireMethod refs.
// PREVENTS: System commands missing from the unified tree.
func TestSystemCmdModuleLoads(t *testing.T) {
	loader := newFixtureCompiler()

	err := loader.AddCoreSources()
	require.NoError(t, err)
	loadCmdModule(t, loader, "../../../core/ipc/yang/ze-system-cmd.yang")
	schema, err := loader.Resolve()
	require.NoError(t, err)

	entry := schema.ModuleRoot("ze-system-cmd").Module()
	require.NotNil(t, entry, "ze-system-cmd module should be loadable")

	// system group
	sys := entry.Root("system")
	require.NotNil(t, sys)
	assert.Equal(t, "ze-plugin:system-help", GetCommandExtension(sys.Child("help")))
	assert.Equal(t, "ze-plugin:system-dispatch", GetCommandExtension(sys.Child("dispatch")))

	// system > version
	ver := sys.Child("version")
	require.NotNil(t, ver)
	assert.Equal(t, "ze-plugin:system-version-software", GetCommandExtension(ver.Child("software")))
	assert.Equal(t, "ze-plugin:system-version-api", GetCommandExtension(ver.Child("api")))

	// system > command
	cmd := sys.Child("command")
	require.NotNil(t, cmd)
	assert.Equal(t, "ze-plugin:system-command-list", GetCommandExtension(cmd.Child("list")))

	// process status under show, lifecycle actions under request
	show := entry.Root("show")
	require.NotNil(t, show)
	assert.Equal(t, "ze-plugin:system-daemon-status", GetCommandExtension(show.Child("status")))

	request := entry.Root("request")
	require.NotNil(t, request)
	assert.Equal(t, "ze-plugin:system-daemon-shutdown", GetCommandExtension(request.Child("shutdown")))
	assert.Equal(t, "ze-plugin:system-daemon-quit", GetCommandExtension(request.Child("halt")))
	assert.Equal(t, "ze-plugin:system-daemon-reload", GetCommandExtension(request.Child("reload")))
}

// TestPluginCmdModuleLoads verifies ze-plugin-cmd.yang loads and has expected structure.
//
// VALIDATES: Plugin command YANG module loads with correct hierarchy and WireMethod refs.
// PREVENTS: Plugin commands missing from the unified tree.
func TestPluginCmdModuleLoads(t *testing.T) {
	loader := newFixtureCompiler()

	err := loader.AddCoreSources()
	require.NoError(t, err)
	loadCmdModule(t, loader, "../../../core/ipc/yang/ze-plugin-cmd.yang")
	schema, err := loader.Resolve()
	require.NoError(t, err)

	entry := schema.ModuleRoot("ze-plugin-cmd").Module()
	require.NotNil(t, entry, "ze-plugin-cmd module should be loadable")

	plugin := entry.Root("plugin")
	require.NotNil(t, plugin)
	assert.Equal(t, "ze-plugin:help", GetCommandExtension(plugin.Child("help")))

	// command subgroup
	cmd := plugin.Child("command")
	require.NotNil(t, cmd)
	assert.Equal(t, "ze-plugin:command-help", GetCommandExtension(cmd.Child("help")))
	assert.Equal(t, "ze-plugin:command-complete", GetCommandExtension(cmd.Child("complete")))

	// session subgroup
	session := plugin.Child("session")
	require.NotNil(t, session)
	assert.Equal(t, "ze-plugin:session-ready", GetCommandExtension(session.Child("ready")))
	assert.Equal(t, "ze-plugin:session-ping", GetCommandExtension(session.Child("ping")))
	assert.Equal(t, "ze-plugin:session-bye", GetCommandExtension(session.Child("bye")))
}

// TestGetBackendExtension_Absent verifies nil return when no ze:backend is present.
//
// VALIDATES: AC-8 — nil for entries without ze:backend.
// PREVENTS: false-positive backend restrictions on unannotated entries.
func TestGetBackendExtension_Absent(t *testing.T) {
	assert.Nil(t, GetBackendExtension(nil))

	entry := &model.Node{Name: "test"}
	assert.Nil(t, GetBackendExtension(entry))
}

// TestGetBackendExtension_Single verifies single backend name extraction.
//
// VALIDATES: AC-9 — ["kernel"] for ze:backend "kernel".
// PREVENTS: backend annotation silently ignored.
func TestGetBackendExtension_Single(t *testing.T) {
	loader := newFixtureCompiler()
	err := loader.AddCoreSources()
	require.NoError(t, err)

	yangText := `
module test-backend {
    namespace "urn:test:backend";
    prefix tb;
    import ze-extensions { prefix ze; }

    container tunnel {
        config false;
        ze:backend "kernel";
        ze:command "ze-test:tunnel";
        ze:help "Tunnel operations";
    }
}
`
	err = loader.AddModuleFromText("test-backend.yang", yangText)
	require.NoError(t, err)
	schema, err := loader.Resolve()
	require.NoError(t, err)

	entry := schema.ModuleRoot("test-backend").Module()
	require.NotNil(t, entry)

	tunnel := entry.Root("tunnel")
	require.NotNil(t, tunnel)
	assert.Equal(t, []string{"kernel"}, GetBackendExtension(tunnel))
}

// TestGetBackendExtension_Multi verifies multi-backend and deduplication.
//
// VALIDATES: AC-10 — ["kernel","vpp"] for ze:backend "kernel vpp", deduplicated.
// PREVENTS: duplicate backend entries or dropped backends.
func TestGetBackendExtension_Multi(t *testing.T) {
	loader := newFixtureCompiler()
	err := loader.AddCoreSources()
	require.NoError(t, err)

	yangText := `
module test-backend-multi {
    namespace "urn:test:backend:multi";
    prefix tbm;
    import ze-extensions { prefix ze; }

    container shared {
        config false;
        ze:backend "kernel vpp";
        ze:command "ze-test:shared";
        ze:help "Shared across backends";
    }

    container duped {
        config false;
        ze:backend "kernel kernel vpp";
        ze:command "ze-test:duped";
        ze:help "Has duplicates";
    }
}
`
	err = loader.AddModuleFromText("test-backend-multi.yang", yangText)
	require.NoError(t, err)
	schema, err := loader.Resolve()
	require.NoError(t, err)

	entry := schema.ModuleRoot("test-backend-multi").Module()
	require.NotNil(t, entry)

	shared := entry.Root("shared")
	require.NotNil(t, shared)
	assert.Equal(t, []string{"kernel", "vpp"}, GetBackendExtension(shared))

	duped := entry.Root("duped")
	require.NotNil(t, duped)
	assert.Equal(t, []string{"kernel", "vpp"}, GetBackendExtension(duped))
}

// TestBuildCommandTreeBackend verifies mergeYANGEntry stores Backend from ze:backend.
//
// VALIDATES: mergeYANGEntry reads ze:backend and populates command.Node.Backend.
// PREVENTS: command tree missing backend info for filtering.
func TestBuildCommandTreeBackend(t *testing.T) {
	loader := newFixtureCompiler()
	err := loader.AddCoreSources()
	require.NoError(t, err)

	yangText := `
module test-backend-tree-cmd {
    namespace "urn:test:backend:tree:cmd";
    prefix tbtc;
    import ze-extensions { prefix ze; }

    container vpp {
        config false;
        ze:backend "vpp";
        ze:help "VPP operations";

        container trace {
            config false;
            ze:command "ze-test:vpp-trace";
            ze:help "VPP trace";
        }
    }

    container general {
        config false;
        ze:command "ze-test:general";
        ze:help "Works on all backends";
    }
}
`
	err = loader.AddModuleFromText("test-backend-tree-cmd.yang", yangText)
	require.NoError(t, err)
	schema, err := loader.Resolve()
	require.NoError(t, err)

	tree := BuildCommandTree(schema)
	require.NotNil(t, tree)

	vpp := tree.Children["vpp"]
	require.NotNil(t, vpp)
	assert.Equal(t, []string{"vpp"}, vpp.Backend)

	// Child without its own annotation does not inherit (narrowest-wins: parent annotated, child nil)
	trace := vpp.Children["trace"]
	require.NotNil(t, trace)
	assert.Nil(t, trace.Backend)

	general := tree.Children["general"]
	require.NotNil(t, general)
	assert.Nil(t, general.Backend)
}

// TestArgDefFromEnumYANG verifies that enum leaves inside ze:command containers
// produce ArgDef entries with EnumValues populated.
//
// VALIDATES: AC-1 -- enum leaf produces ArgDef with EnumValues, in the order
// the module declares them.
// PREVENTS: a generated usage line stating a value set in an order no module
// chose. `[import|export]` is the order handleShowPolicyChain
// (internal/component/bgp/plugins/cmd/policy/handler.go) documents and the
// alphabet inverts it.
func TestArgDefFromEnumYANG(t *testing.T) {
	loader := newFixtureCompiler()
	require.NoError(t, loader.AddCoreSources())

	yangText := `
module test-enum-cmd {
    namespace "urn:test:enum:cmd";
    prefix tec;
    import ze-extensions { prefix ze; }

    container show {
        config false;
        container goroutines {
            config false;
            ze:command "ze-cmd:show-system-goroutines";
            ze:help "Show goroutines";
            leaf mode {
                type enumeration {
                    enum summary;
                    enum blocked;
                    enum full;
                }
                ze:help "Display mode";
            }
        }
    }
}
`
	require.NoError(t, loader.AddModuleFromText("test-enum-cmd.yang", yangText))
	schema, err := loader.Resolve()
	require.NoError(t, err)

	tree := BuildCommandTree(schema)
	goroutines := tree.Children["show"].Children["goroutines"]
	require.NotNil(t, goroutines)
	require.Len(t, goroutines.ArgDefs, 1)

	def := goroutines.ArgDefs[0]
	assert.Equal(t, "mode", def.Name())
	assert.Equal(t, command.ArgEnum, def.Kind())
	assert.Equal(t, []string{"summary", "blocked", "full"}, slices.Collect(def.EnumValues()))
}

// TestArgDefFromUnionYANG verifies that union(uint64, enum) leaves produce
// ArgDef with Kind=ArgUnion and enum values extracted.
//
// VALIDATES: AC-2 -- union leaf produces ArgDef with extracted enum values.
func TestArgDefFromUnionYANG(t *testing.T) {
	loader := newFixtureCompiler()
	require.NoError(t, loader.AddCoreSources())

	yangText := `
module test-union-cmd {
    namespace "urn:test:union:cmd";
    prefix tuc;
    import ze-extensions { prefix ze; }

    container set {
        config false;
        container file-descriptors {
            config false;
            ze:command "ze-host:set-system-file-descriptors";
            ze:help "Set FD limit";
            leaf limit {
                type union {
                    type uint64;
                    type enumeration {
                        enum max;
                    }
                }
                ze:help "New limit or max";
            }
        }
    }
}
`
	require.NoError(t, loader.AddModuleFromText("test-union-cmd.yang", yangText))
	schema, err := loader.Resolve()
	require.NoError(t, err)

	tree := BuildCommandTree(schema)
	fd := tree.Children["set"].Children["file-descriptors"]
	require.NotNil(t, fd)
	require.Len(t, fd.ArgDefs, 1)

	def := fd.ArgDefs[0]
	assert.Equal(t, "limit", def.Name())
	assert.Equal(t, command.ArgUnion, def.Kind())
	assert.Equal(t, []string{"max"}, slices.Collect(def.EnumValues()))
	members := slices.Collect(def.UnionDefs())
	require.Len(t, members, 2)
	assert.Equal(t, command.ArgUint, members[0].Kind())
	assert.Equal(t, command.ArgEnum, members[1].Kind())
}

// TestArgDefUnionSkipsUnknownKind preserves the supported member when schema metadata adds an unknown kind.
func TestArgDefUnionSkipsUnknownKind(t *testing.T) {
	def, ok := (&Resolved{}).yangTypeToArgDef("limit", nil, &model.Type{
		Kind: model.TypeUnion,
		Union: []*model.Type{
			{Kind: model.TypeKind(255)},
			{Kind: model.TypeUint8},
		},
	}, command.ArgOptions{})
	require.True(t, ok)
	members := slices.Collect(def.UnionDefs())
	require.Len(t, members, 1)
	assert.Equal(t, command.ArgUint, members[0].Kind())
	assert.Equal(t, 8, members[0].UintBits())
}

// TestArgDefFromUintRangeYANG verifies uint leaves with range constraints.
//
// VALIDATES: AC-3 -- uint leaf with range produces ArgDef with range metadata.
func TestArgDefFromUintRangeYANG(t *testing.T) {
	loader := newFixtureCompiler()
	require.NoError(t, loader.AddCoreSources())

	yangText := `
module test-uint-cmd {
    namespace "urn:test:uint:cmd";
    prefix turc;
    import ze-extensions { prefix ze; }

    container show {
        config false;
        container capture {
            config false;
            ze:command "ze-diag:show-capture";
            ze:help "Capture packets";
            leaf count {
                type uint32 {
                    range "1..10000";
                }
                ze:help "Packet count";
            }
        }
    }
}
`
	require.NoError(t, loader.AddModuleFromText("test-uint-cmd.yang", yangText))
	schema, err := loader.Resolve()
	require.NoError(t, err)

	tree := BuildCommandTree(schema)
	capture := tree.Children["show"].Children["capture"]
	require.NotNil(t, capture)
	require.Len(t, capture.ArgDefs, 1)

	def := capture.ArgDefs[0]
	assert.Equal(t, "count", def.Name())
	assert.Equal(t, command.ArgUint, def.Kind())
	assert.Equal(t, 32, def.UintBits())
	ranges := slices.Collect(def.Ranges())
	require.Len(t, ranges, 1)
	assert.Equal(t, uint64(1), ranges[0].Min)
	assert.Equal(t, uint64(10000), ranges[0].Max)
}

// TestArgDefFromPatternYANG verifies string leaves with pattern constraints.
//
// VALIDATES: AC-4 -- string leaf with pattern produces ArgDef with Pattern.
func TestArgDefFromPatternYANG(t *testing.T) {
	loader := newFixtureCompiler()
	require.NoError(t, loader.AddCoreSources())

	yangText := `
module test-pattern-cmd {
    namespace "urn:test:pattern:cmd";
    prefix tpc;
    import ze-extensions { prefix ze; }

    container show {
        config false;
        container ping {
            config false;
            ze:command "ze-ping:show-ping";
            ze:help "Ping host";
            leaf timeout {
                type string {
                    pattern '\d+[smh]?';
                }
                ze:help "Timeout duration";
            }
        }
    }
}
`
	require.NoError(t, loader.AddModuleFromText("test-pattern-cmd.yang", yangText))
	schema, err := loader.Resolve()
	require.NoError(t, err)

	tree := BuildCommandTree(schema)
	ping := tree.Children["show"].Children["ping"]
	require.NotNil(t, ping)
	require.Len(t, ping.ArgDefs, 1)

	def := ping.ArgDefs[0]
	assert.Equal(t, "timeout", def.Name())
	assert.Equal(t, command.ArgString, def.Kind())
	require.Len(t, slices.Collect(def.Patterns()), 1)
	assert.NoError(t, command.ValidateArgString("30s", &def))
	assert.Error(t, command.ValidateArgString("abc", &def))
}

// TestArgDefCarriesLengthAndEveryPattern: a string leaf's YANG length, and
// every pattern of its typedef chain, reach the argument definition, so the
// command validator refuses what the module refuses. Method: a typedef with a
// disjoint length and a pattern, a leaf deriving from it with a tighter
// length and a second pattern, and a union member with its own length; each
// definition is then judged by command.ValidateArgString.
//
// VALIDATES: RFC 7950 Sections 9.4.4 and 9.4.5 on command arguments.
// PREVENTS: a length or an inherited pattern that constrains nothing.
func TestArgDefCarriesLengthAndEveryPattern(t *testing.T) {
	loader := newFixtureCompiler()
	require.NoError(t, loader.AddCoreSources())

	yangText := `
module test-length-cmd {
    namespace "urn:test:length:cmd";
    prefix tlc;
    import ze-extensions { prefix ze; }

    typedef label {
        type string {
            length "1..4 | 8..12";
            pattern '[a-z|]+';
        }
    }

    container show {
        config false;
        container probe {
            config false;
            ze:command "ze-probe:show-probe";
            ze:help "Probe";
            leaf name {
                type label {
                    length "2..4 | 8..10";
                    pattern '[a-y|]+';
                }
                ze:help "Name";
            }
            leaf target {
                type union {
                    type uint8;
                    type string { length "3"; }
                }
                ze:help "Target";
            }
        }
    }
}
`
	require.NoError(t, loader.AddModuleFromText("test-length-cmd.yang", yangText))
	schema, err := loader.Resolve()
	require.NoError(t, err)

	probe := BuildCommandTree(schema).Children["show"].Children["probe"]
	require.NotNil(t, probe)
	require.Len(t, probe.ArgDefs, 2)
	name, target := &probe.ArgDefs[0], &probe.ArgDefs[1]
	require.Equal(t, "name", name.Name())
	require.Equal(t, "target", target.Name())

	for _, ok := range []string{"ab", "abcd", "abcdefgh", "abcdefghij"} {
		assert.NoError(t, command.ValidateArgString(ok, name), "in-bounds %q", ok)
	}
	for _, bad := range []string{"a", "abcde", "abcdefghijk", "abz", "AB"} {
		assert.Error(t, command.ValidateArgString(bad, name), "out-of-bounds %q", bad)
	}
	// The XSD pattern is the whole value, so an alternation inside it is not
	// an anchor escape: "|" is a literal inside the class, and the value
	// "ab|" matches both patterns.
	assert.NoError(t, command.ValidateArgString("ab|", name))

	assert.NoError(t, command.ValidateArgString("7", target))
	assert.NoError(t, command.ValidateArgString("abc", target))
	assert.Error(t, command.ValidateArgString("abcd", target))
}

// TestArgDefPatternAlternationIsWholeValue: a pattern whose alternation is
// not wrapped by the author still anchors to the whole value, as XSD reads
// it. The old translation wrote `^a|b$`, which matches any value that starts
// with "a" or ends with "b".
//
// VALIDATES: RFC 7950 Section 9.4.5 pattern restricts the value as a whole.
// PREVENTS: an alternation that admits a value either branch only touches.
func TestArgDefPatternAlternationIsWholeValue(t *testing.T) {
	loader := newFixtureCompiler()
	require.NoError(t, loader.AddCoreSources())

	yangText := `
module test-alt-cmd {
    namespace "urn:test:alt:cmd";
    prefix tac;
    import ze-extensions { prefix ze; }

    container show {
        config false;
        container alt {
            config false;
            ze:command "ze-alt:show-alt";
            ze:help "Alt";
            leaf mode {
                type string { pattern 'up|down'; }
                ze:help "Mode";
            }
        }
    }
}
`
	require.NoError(t, loader.AddModuleFromText("test-alt-cmd.yang", yangText))
	schema, err := loader.Resolve()
	require.NoError(t, err)

	alt := BuildCommandTree(schema).Children["show"].Children["alt"]
	require.NotNil(t, alt)
	require.Len(t, alt.ArgDefs, 1)
	def := &alt.ArgDefs[0]
	assert.NoError(t, command.ValidateArgString("up", def))
	assert.NoError(t, command.ValidateArgString("down", def))
	assert.Error(t, command.ValidateArgString("upwards", def))
	assert.Error(t, command.ValidateArgString("touchdown", def))
}

// TestArgDefsPopulated verifies that all commands with typed arguments have
// ArgDefs populated after BuildCommandTree using real YANG schemas.
//
// VALIDATES: AC-18 -- all commands with typed args have ArgDefs after BuildCommandTree.
func TestArgDefsPopulated(t *testing.T) {
	loader := newFixtureCompiler()
	require.NoError(t, loader.AddCoreSources())

	// Load all real -cmd YANG modules. The show route/neighbor/arp subtree
	// is owned by the iface component (it reads the kernel tables through the
	// iface backend), the show ping node is owned by the dedicated
	// ping feature module, the show traceroute / show probe-round nodes are
	// owned by the dedicated traceroute feature module, and the show dns
	// lookup/cache nodes are owned by the resolve component, so those command
	cmdFiles := []string{
		cmdBase + "show/yang/ze-cli-show-cmd.yang",
		cmdBase + "set/yang/ze-cli-set-cmd.yang",
		"../../../component/iface/yang/ze-iface-show-cmd.yang",
		"../../../plugins/crashes/yang/ze-crashes-cmd.yang",
		"../../../plugins/diag/yang/ze-diag-cmd.yang",
		"../../../plugins/host-cmd/yang/ze-host-cmd.yang",
		"../../../plugins/host-cmd/yang/ze-host-set-cmd.yang",
		"../../../plugins/log/yang/ze-log-cmd.yang",
		"../../mtu/yang/ze-mtu-cmd.yang",
		"../../ping/yang/ze-ping-cmd.yang",
		"../../../plugins/resolve-cmd/yang/ze-resolve-cmd.yang",
		"../../traceroute/yang/ze-traceroute-cmd.yang",
	}
	for _, path := range cmdFiles {
		loadCmdModule(t, loader, path)
	}
	schema, err := loader.Resolve()
	require.NoError(t, err)

	tree := BuildCommandTree(schema)

	// Commands that should have ArgDefs (from the Typed Argument Catalog).
	wantArgDefs := map[string]int{
		"show system goroutines":       0, // mode moved to | limit mode
		"show system file-descriptors": 0, // mode moved to | limit mode
		"show system sockets":          3, // protocol, state, port
		"show system kernel-log":       0, // level and count moved to | limit level and | first
		"show system profile":          2, // type, duration
		"show audit":                   0, // action, actor, surface, since, until moved to | limit; count to | first
		"show ping":                    5, // destination, count, size, timeout, do-not-fragment
		"show mtu":                     2, // host, search (view moved to | recursive)
		"show traceroute":              5, // destination, max-hops, timeout, probes, do-not-fragment
		"show tcp-check":               4, // host, port, source, timeout
		"show probe-round":             4, // destination, probes, max-hops, timeout
		"show dns lookup":              2, // hostname, type
		"show dns cache record":        0, // name moved to | limit name <name>
		"clear dns cache record":       2, // hostname, type
		"show capture":                 2, // protocol, tunnel-id (count and peer moved to pipes)
		"show capture raw":             3, // action, protocol, format (count moved to | first)
		"show capture interface":       5, // iface, duration, snap-len, format, filter (count moved to | first)
		"show route":                   0, // prefix and limit moved to | limit prefix and | first
		"show neighbor":                0, // family moved to | limit family
		"show crashes":                 0, // name moved to | limit name
		"set system file-descriptors":  1, // limit
		"request log level":            2, // logger, level
		"show log recent":              0, // level, component, count moved to pipes
	}

	for path, wantCount := range wantArgDefs {
		node := navigateTree(tree, path)
		if node == nil {
			t.Errorf("command %q not found in tree", path)
			continue
		}
		if len(node.ArgDefs) != wantCount {
			t.Errorf("command %q: want %d ArgDefs, got %d", path, wantCount, len(node.ArgDefs))
		}
	}

	// A count of zero no longer proves the node is a command, which a leaf
	// inside ze:command did, so commands whose leaves moved to pipes are
	// asserted by the handlers they still dispatch to.
	for _, tc := range []struct {
		path   string
		method string
	}{
		{"show dns cache record", "ze-resolve:show-dns-cache-record"},
		{"show system kernel-log", "ze-host:show-system-kernel-log"},
		{"show route", "ze-iface:show-route"},
		{"show neighbor", "ze-iface:show-neighbor"},
		{"show system goroutines", "ze-cmd:show-system-goroutines"},
		{"show system file-descriptors", "ze-cmd:show-system-file-descriptors"},
		{"show audit", "ze-cmd:show-audit"},
		{"show crashes", "ze-crashes:show-crashes"},
		{"show capture", "ze-diag:show-capture"},
		{"show capture raw", "ze-diag:show-capture-raw"},
		{"show capture interface", "ze-diag:show-capture-interface"},
		{"show log recent", "ze-log:bgp-log-recent"},
	} {
		node := navigateTree(tree, tc.path)
		if node == nil {
			t.Fatalf("command %q not found in tree", tc.path)
		}
		if node.WireMethod != tc.method {
			t.Errorf("command %q: want WireMethod %q, got %q", tc.path, tc.method, node.WireMethod)
		}
	}

	// The count above cannot tell one leaf from another, so the leaf the DF
	// spec added is asserted by name and by its two enumeration values on
	// both probe commands.
	for _, path := range []string{"show ping", "show traceroute"} {
		node := navigateTree(tree, path)
		if node == nil {
			t.Errorf("command %q not found in tree", path)
			continue
		}
		var def *command.ArgDef
		for i := range node.ArgDefs {
			if node.ArgDefs[i].Name() == "do-not-fragment" {
				def = &node.ArgDefs[i]
			}
		}
		if def == nil {
			t.Errorf("command %q: no ArgDef named do-not-fragment", path)
			continue
		}
		if def.Kind() != command.ArgEnum {
			t.Errorf("command %q: do-not-fragment kind = %v, want ArgEnum", path, def.Kind())
		}
		if !slices.Equal(slices.Collect(def.EnumValues()), []string{"honor-cache", "bypass-cache"}) {
			t.Errorf("command %q: do-not-fragment values = %v, want [honor-cache bypass-cache]", path, slices.Collect(def.EnumValues()))
		}
	}
}

// TestShowMTUArgDefsByName asserts the leaves of the mtu feature module by
// name, because the count in TestArgDefsPopulated cannot tell one leaf from
// another: host is the typed address, search is the enumeration whose value is
// exhaustive, and view has been retired onto | recursive.
func TestShowMTUArgDefsByName(t *testing.T) {
	loader := newFixtureCompiler()
	require.NoError(t, loader.AddCoreSources())
	loadCmdModule(t, loader, cmdBase+"show/yang/ze-cli-show-cmd.yang")
	loadCmdModule(t, loader, "../../mtu/yang/ze-mtu-cmd.yang")
	schema, err := loader.Resolve()
	require.NoError(t, err)
	node := navigateTree(BuildCommandTree(schema), "show mtu")
	require.NotNil(t, node, "show mtu not found in tree")
	byName := map[string]command.ArgDef{}
	for _, def := range node.ArgDefs {
		byName[def.Name()] = def
	}
	host, ok := byName["host"]
	require.True(t, ok, "no ArgDef named host: %v", node.ArgDefs)
	assert.NotEqual(t, command.ArgEnum, host.Kind(), "host is a typed address, not an enumeration")
	search, ok := byName["search"]
	require.True(t, ok, "no ArgDef named search: %v", node.ArgDefs)
	assert.Equal(t, command.ArgEnum, search.Kind(), "search kind")
	assert.Equal(t, []string{"exhaustive"}, slices.Collect(search.EnumValues()), "search values")
	_, hasView := byName["view"]
	assert.False(t, hasView, "retired view leaf must not be declared on show mtu")
}

// navigateTree walks a command tree by space-separated path.
func navigateTree(root *command.Node, path string) *command.Node {
	current := root
	for name := range strings.FieldsSeq(path) {
		if current == nil || current.Children == nil {
			return nil
		}
		child, ok := current.Children[name]
		if !ok {
			return nil
		}
		current = child
	}
	return current
}

// TestBuildCommandTreeEnsureExists verifies ze:ensure-exists is extracted from the iface YANG.
//
// VALIDATES: BuildCommandTree propagates EnsureExists (rollback wire method) to command.Node,
// on the typed `name` selector node that carries the executable create command
// (create interface dummy name <name>), per cli.md R6.
// PREVENTS: Compound commands silently losing auto-ensure behavior.
func TestBuildCommandTreeEnsureExists(t *testing.T) {
	loader := newFixtureCompiler()
	err := loader.AddCoreSources()
	require.NoError(t, err)
	loadCmdModule(t, loader, "../../../component/iface/yang/ze-iface-cmd.yang")
	schema, err := loader.Resolve()
	require.NoError(t, err)

	tree := BuildCommandTree(schema)
	require.NotNil(t, tree)

	create := tree.Children["create"]
	require.NotNil(t, create)
	ifc := create.Children["interface"]
	require.NotNil(t, ifc)

	// Typed name selector (cli.md, R6): the executable create command lives
	// on the `name` selector node (`create interface dummy name <name>`), not on the
	// `dummy` grouping container. The ensure-exists rollback handler travels with it.
	dummy := ifc.Children["dummy"]
	require.NotNil(t, dummy, "dummy container must exist")
	dummyName := dummy.Children["name"]
	require.NotNil(t, dummyName, "dummy > name selector must exist")
	assert.Equal(t, "ze-iface:interface-delete", dummyName.EnsureExists, "dummy name must have ze:ensure-exists with rollback handler")
	assert.Equal(t, "ze-iface:interface-create-dummy", dummyName.WireMethod)

	bridge := ifc.Children["bridge"]
	require.NotNil(t, bridge, "bridge container must exist")
	bridgeName := bridge.Children["name"]
	require.NotNil(t, bridgeName, "bridge > name selector must exist")
	assert.Equal(t, "ze-iface:interface-delete", bridgeName.EnsureExists, "bridge name must have ze:ensure-exists with rollback handler")

	// Nested unit under the dummy name-selector carries its own wire method and has
	// no ensure-exists of its own (the rollback handler lives on the create node).
	dummyUnit := dummyName.Children["unit"]
	require.NotNil(t, dummyUnit, "dummy > name > unit must exist")
	assert.Equal(t, "ze-iface:interface-unit-add", dummyUnit.WireMethod)
	assert.Empty(t, dummyUnit.EnsureExists, "unit itself has no ensure-exists")

	// The flat forms act on an interface that exists already, so they create
	// nothing to roll back. They sit under the `name` selector beside dummy, veth
	// and bridge (`create interface name <name> unit <vid>`, cli.md R11). That
	// selector only declares the name: it is no command, and neither it nor the
	// unit and address under it carries ensure-exists.
	existing := ifc.Children["name"]
	require.NotNil(t, existing, "interface > name selector must exist")
	assert.Empty(t, existing.WireMethod, "the name selector is no command of its own")
	assert.Empty(t, existing.EnsureExists, "the name selector has no ensure-exists")
	assert.Empty(t, existing.ArgDefs, "the name selector hands its name leaf down to the commands under it")

	flatUnit := existing.Children["unit"]
	require.NotNil(t, flatUnit, "flat unit must exist under interface > name")
	assert.Equal(t, "ze-iface:interface-unit-add", flatUnit.WireMethod)
	assert.Empty(t, flatUnit.EnsureExists, "flat unit has no ensure-exists")
	assert.Equal(t, []string{"name", "vid"}, argDefNames(flatUnit.ArgDefs), "flat unit takes the inherited name, then its vid")

	flatAddr := existing.Children["address"]
	require.NotNil(t, flatAddr, "flat address must exist under interface > name")
	assert.Equal(t, "ze-iface:interface-addr-add", flatAddr.WireMethod)
	assert.Empty(t, flatAddr.EnsureExists, "flat address has no ensure-exists")
	assert.Equal(t, []string{"name", "prefix"}, argDefNames(flatAddr.ArgDefs), "flat address takes the inherited name, then its prefix")

	assert.Nil(t, ifc.Children["unit"], "no unit directly under interface: its name would share a position with dummy, veth and bridge")
	assert.Nil(t, ifc.Children["address"], "no address directly under interface: its name would share a position with dummy, veth and bridge")

	// veth's create command exists but carries no ensure-exists (unlike dummy/bridge)
	veth := ifc.Children["veth"]
	require.NotNil(t, veth)
	vethName := veth.Children["name"]
	require.NotNil(t, vethName, "veth > name selector must exist")
	assert.Equal(t, "ze-iface:interface-create-veth", vethName.WireMethod)
	assert.Empty(t, vethName.EnsureExists, "veth has no ensure-exists")

	// Nested compound commands inherit backend restriction from parent
	assert.Equal(t, []string{"kernel"}, dummyUnit.Backend, "dummy > name > unit must have kernel backend")
	dummyAddr := dummyName.Children["address"]
	require.NotNil(t, dummyAddr, "dummy > name > address must exist")
	assert.Equal(t, []string{"kernel"}, dummyAddr.Backend, "dummy > name > address must have kernel backend")

	bridgeUnit := bridgeName.Children["unit"]
	require.NotNil(t, bridgeUnit, "bridge > name > unit must exist")
	assert.Equal(t, []string{"kernel"}, bridgeUnit.Backend, "bridge > name > unit must have kernel backend")
	bridgeAddr := bridgeName.Children["address"]
	require.NotNil(t, bridgeAddr, "bridge > name > address must exist")
	assert.Equal(t, []string{"kernel"}, bridgeAddr.Backend, "bridge > name > address must have kernel backend")
}

// argDefNames answers the leaf names of defs in their order.
func argDefNames(defs []command.ArgDef) []string {
	names := make([]string, 0, len(defs))
	for i := range defs {
		names = append(names, defs[i].Name())
	}
	return names
}

func TestMergeYANGEntryWarnsOnDescriptionMismatch(t *testing.T) {
	var buf bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelWarn})))
	defer slog.SetDefault(old)

	root := &command.Node{Children: map[string]*command.Node{
		"show": {Name: "show", ShortHelp: "First description"},
	}}

	entry := &model.Node{
		Children: []*model.Node{
			{
				Name:       "show",
				Config:     model.False,
				Extensions: []model.Extension{{Name: model.QualifiedName{Module: "ze-extensions", Local: "help"}, Argument: "Different description"}},
			},
		},
	}

	(&Resolved{}).mergeYANGEntry(root, NodeCursor(entry))

	assert.Contains(t, buf.String(), "YANG command help text mismatch")
	assert.Contains(t, buf.String(), "field=help")
	assert.Contains(t, buf.String(), "First description")
	assert.Contains(t, buf.String(), "Different description")
	assert.Equal(t, "First description", root.Children["show"].ShortHelp, "first description wins")
}

func TestMergeYANGEntrySilentOnMatchingDescription(t *testing.T) {
	var buf bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelWarn})))
	defer slog.SetDefault(old)

	root := &command.Node{Children: map[string]*command.Node{
		"show": {Name: "show", ShortHelp: "Same description"},
	}}

	entry := &model.Node{
		Children: []*model.Node{
			{
				Name:       "show",
				Config:     model.False,
				Extensions: []model.Extension{{Name: model.QualifiedName{Module: "ze-extensions", Local: "help"}, Argument: "Same description"}},
			},
		},
	}

	(&Resolved{}).mergeYANGEntry(root, NodeCursor(entry))

	assert.Empty(t, buf.String(), "no warning when descriptions match")
}

// declarationOrderModule declares four leaves in an order the alphabet inverts,
// so a sort on name cannot be mistaken for the declared order.
const declarationOrderModule = `
module test-order-cmd {
    namespace "urn:test:order:cmd";
    prefix toc;
    import ze-extensions { prefix ze; }

    container request {
        config false;
        container outgoing-call {
            config false;
            ze:command "ze-test:outgoing-call";
            ze:help "Place a call.";
            leaf remote { type string; mandatory true; ze:help "Remote name"; }
            leaf called { type string; mandatory true; ze:help "Called number"; }
            leaf zone { type string; ze:help "Zone"; }
            leaf attempts { type uint8; ze:help "Attempts"; }
        }
    }
}
`

// VALIDATES: an argument definition list follows the order the module declares,
// not the order the alphabet imposes.
// PREVENTS: `request outgoing-call called <called> remote <remote>`, which is
// what an alphabetical sort renders and what no operator reads in a document.
func TestArgDefsFollowDeclarationOrder(t *testing.T) {
	loader := newFixtureCompiler()
	require.NoError(t, loader.AddCoreSources())
	require.NoError(t, loader.AddModuleFromText("test-order-cmd.yang", declarationOrderModule))
	schema, err := loader.Resolve()
	require.NoError(t, err)

	node := BuildCommandTree(schema).Children["request"].Children["outgoing-call"]
	require.NotNil(t, node)

	names := make([]string, 0, len(node.ArgDefs))
	for _, def := range node.ArgDefs {
		names = append(names, def.Name())
	}
	assert.Equal(t, []string{"remote", "called", "zone", "attempts"}, names)
}

// VALIDATES: repeated builds of one module produce one order.
// PREVENTS: the entry directory being a Go map making the published grammar,
// the help line and the catalog differ between two runs of the same binary.
func TestArgDefsAreDeterministic(t *testing.T) {
	var first []string
	for run := range 12 {
		loader := newFixtureCompiler()
		require.NoError(t, loader.AddCoreSources())
		require.NoError(t, loader.AddModuleFromText("test-order-cmd.yang", declarationOrderModule))
		schema, err := loader.Resolve()
		require.NoError(t, err)

		node := BuildCommandTree(schema).Children["request"].Children["outgoing-call"]
		require.NotNil(t, node)
		names := make([]string, 0, len(node.ArgDefs))
		for _, def := range node.ArgDefs {
			names = append(names, def.Name())
		}
		if run == 0 {
			first = names
			continue
		}
		assert.Equal(t, first, names, "run %d produced a different order", run)
	}
}

// VALIDATES: Nested imports put arguments and modifiers at the uses statement.
// PREVENTS: Positional arguments moving behind a direct leaf and modifiers
// sorting by name with another module's augments.
func TestCommandOrderAcrossNestedUses(t *testing.T) {
	loader := newFixtureCompiler()
	require.NoError(t, loader.AddCoreSources())
	require.NoError(t, loader.AddModuleFromText("test-input.yang", `
module test-input {
    namespace "urn:test:input";
    prefix ti;
    import ze-extensions { prefix ze; }
    grouping identity {
        leaf peer { type string; mandatory true; }
        leaf family { type string; mandatory true; }
    }
    grouping route {
        uses identity;
        leaf prefix { type string; mandatory true; }
        container tag { config false; ze:modifier "once"; }
        container for { config false; ze:modifier "once"; }
    }
}`))
	require.NoError(t, loader.AddModuleFromText("test-route-cmd.yang", `
module test-route-cmd {
    namespace "urn:test:route:cmd";
    prefix tr;
    import ze-extensions { prefix ze; }
    import test-input { prefix ti; }
    container send {
        config false;
        ze:command "ze-test:send";
        uses ti:route;
        leaf message { type string; ze:rest-of-line; }
    }
}`))
	require.NoError(t, loader.AddModuleFromText("test-match-cmd.yang", `
module test-match-cmd {
    namespace "urn:test:match:cmd";
    prefix tm;
    import ze-extensions { prefix ze; }
    import test-route-cmd { prefix tr; }
    augment "/tr:send" {
        container match { config false; ze:modifier "repeat"; }
    }
}`))
	schema, err := loader.Resolve()
	require.NoError(t, err)
	send := BuildCommandTree(schema).Children["send"]
	require.NotNil(t, send)
	assert.Equal(t, []string{"peer", "family", "prefix", "message"}, argDefNames(send.ArgDefs))
	for name, order := range map[string]int{"tag": 1, "for": 2, "match": 0} {
		require.NotNil(t, send.Children[name], name)
		assert.Equal(t, order, send.Children[name].ModifierOrder, name)
	}
}

// TestModifierExtensionBuildsAGroup reads a module that declares two modifier
// groups and one subcommand under the same command.
//
// VALIDATES: ze:modifier reaches the tree with its occurrence, its declared
// position and its own leaves, and a container carrying ze:command stays a
// subcommand whatever else it says.
// PREVENTS: a group whose leaves are never extracted, which renders as a bare
// keyword; and a group whose order comes from the Children map, which renders
// differently between two runs of the same binary.
func TestModifierExtensionBuildsAGroup(t *testing.T) {
	loader := newFixtureCompiler()
	require.NoError(t, loader.AddCoreSources())

	yangText := `
module test-modifier-cmd {
    namespace "urn:test:modifier:cmd";
    prefix tmc;
    import ze-extensions { prefix ze; }

    container announce {
        config false;
        ze:command "ze-bgp:announce";
        ze:help "Announce a route.";
        leaf selector { type string; mandatory true; ze:help "Peer selector"; }

        container tag {
            config false;
            ze:modifier "once";
            ze:help "A key and a value carried with the announcement.";
            leaf key { type string; mandatory true; ze:help "Tag key"; }
            leaf value { type string; mandatory true; ze:help "Tag value"; }
        }

        container label {
            config false;
            ze:modifier "repeat";
            ze:help "A repeatable label.";
            leaf name { type string; mandatory true; ze:help "Label name"; }
        }

        container detail {
            config false;
            ze:command "ze-bgp:announce-detail";
            ze:modifier "once";
            ze:help "A subcommand, not a group.";
        }

        container typo {
            config false;
            ze:modifier "sometimes";
            ze:help "An occurrence nobody declared.";
        }
    }
}
`
	require.NoError(t, loader.AddModuleFromText("test-modifier-cmd.yang", yangText))
	schema, err := loader.Resolve()
	require.NoError(t, err)

	root := BuildCommandTree(schema)
	announce := root.Children["announce"]
	require.NotNil(t, announce)

	tag := announce.Children["tag"]
	require.NotNil(t, tag)
	assert.Equal(t, command.ModifierOnce, tag.Modifier)
	assert.Equal(t, 1, tag.ModifierOrder)
	require.Len(t, tag.ArgDefs, 2)
	assert.Equal(t, "key", tag.ArgDefs[0].Name())
	assert.Equal(t, "value", tag.ArgDefs[1].Name())

	label := announce.Children["label"]
	require.NotNil(t, label)
	assert.Equal(t, command.ModifierRepeat, label.Modifier)
	assert.Equal(t, 2, label.ModifierOrder)

	detail := announce.Children["detail"]
	require.NotNil(t, detail)
	assert.Equal(t, command.ModifierNone, detail.Modifier,
		"a container that runs a command of its own is a subcommand, never a group")
	assert.Equal(t, "ze-bgp:announce-detail", detail.WireMethod)

	typo := announce.Children["typo"]
	require.NotNil(t, typo)
	assert.Equal(t, command.ModifierNone, typo.Modifier,
		"an occurrence the vocabulary does not hold leaves a plain grouping node")

	assert.Equal(t, "announce <selector> [tag <key> <value>] [label <name> ...]",
		command.UsageLine(command.Usage([]string{"announce"}, announce)))
}

// inheritedArgModule declares the shape this spec's fifteen commands share: one
// container names the object, its leaf names the value the operator types after
// that keyword, and each command under it acts on that object. `list` acts on
// the whole set and says so, which is the only reason a command under the
// container does not take the value.
const inheritedArgModule = `
module test-inherit-cmd {
    namespace "urn:test:inherit:cmd";
    prefix tic;
    import ze-extensions { prefix ze; }

    container request {
        config false;

        container peer {
            config false;
            ze:help "Peer operations";
            leaf selector { type string; mandatory true; ze:help "Peer selector"; }

            container flush {
                config false;
                ze:command "test:peer-flush";
                ze:help "Flush a peer";
            }

            container teardown {
                config false;
                ze:command "test:peer-teardown";
                ze:help "Tear down a peer";
                leaf cease-subcode { type uint8; mandatory true; ze:help "Cease subcode"; }
            }

            container plugin {
                config false;
                ze:help "Plugin operations";

                container ready {
                    config false;
                    ze:command "test:peer-ready";
                    ze:help "Signal readiness";
                }
            }

            container list {
                config false;
                ze:command "test:peer-list";
                ze:inherit "none";
                ze:help "List every peer";
            }
        }
    }
}
`

// VALIDATES: a leaf a non-command container declares reaches every command
// under it, anchored to that container, and stays out of a command that
// declares ze:inherit "none".
// PREVENTS: the value being declared nowhere the command can see it, which is
// what made `request peer flush <selector>` the generated line while the
// operator types `request peer <selector> flush`; and the same leaf being
// forced onto `show bgp peer list`, whose Phase 3 mandatory check would then
// refuse the bare command every .ci in test/ui already runs.
func TestArgDefsInheritFromTheContainerThatDeclaresThem(t *testing.T) {
	loader := newFixtureCompiler()
	require.NoError(t, loader.AddCoreSources())
	require.NoError(t, loader.AddModuleFromText("test-inherit-cmd.yang", inheritedArgModule))
	schema, err := loader.Resolve()
	require.NoError(t, err)

	peer := BuildCommandTree(schema).Children["request"].Children["peer"]
	require.NotNil(t, peer)

	flush := peer.Children["flush"]
	require.NotNil(t, flush)
	require.Len(t, flush.ArgDefs, 1)
	assert.Equal(t, "selector", flush.ArgDefs[0].Name())
	assert.Equal(t, "peer", flush.ArgDefs[0].Anchor())
	assert.True(t, flush.ArgDefs[0].Mandatory())

	// The inherited value comes first, then the command's own, so an operator
	// reads the line in the order they type it.
	teardown := peer.Children["teardown"]
	require.NotNil(t, teardown)
	require.Len(t, teardown.ArgDefs, 2)
	assert.Equal(t, "selector", teardown.ArgDefs[0].Name())
	assert.Equal(t, "peer", teardown.ArgDefs[0].Anchor())
	assert.Equal(t, "cease-subcode", teardown.ArgDefs[1].Name())
	assert.Empty(t, teardown.ArgDefs[1].Anchor())

	// Depth is no limit: the container names the object however many keywords
	// follow it.
	ready := peer.Children["plugin"].Children["ready"]
	require.NotNil(t, ready)
	require.Len(t, ready.ArgDefs, 1)
	assert.Equal(t, "peer", ready.ArgDefs[0].Anchor())

	assert.Empty(t, peer.Children["list"].ArgDefs, "a command that states ze:inherit none takes none")

	// The container itself is a grouping node, so it runs no command and its
	// leaf is not an argument list of its own.
	assert.Empty(t, peer.ArgDefs, "the declaring container carries no argument list")
}

// VALIDATES: the rendered line of each shape the inheritance produces.
// PREVENTS: an anchor that reaches the tree but never reaches the line, which
// the argument assertions above alone would not catch.
func TestUsageRendersInheritedArguments(t *testing.T) {
	loader := newFixtureCompiler()
	require.NoError(t, loader.AddCoreSources())
	require.NoError(t, loader.AddModuleFromText("test-inherit-cmd.yang", inheritedArgModule))
	schema, err := loader.Resolve()
	require.NoError(t, err)

	peer := BuildCommandTree(schema).Children["request"].Children["peer"]
	require.NotNil(t, peer)

	for _, tc := range []struct {
		path []string
		node *command.Node
		want string
	}{
		{[]string{"request", "peer", "flush"}, peer.Children["flush"], "request peer <selector> flush"},
		{[]string{"request", "peer", "teardown"}, peer.Children["teardown"], "request peer <selector> teardown <cease-subcode>"},
		{
			[]string{"request", "peer", "plugin", "ready"},
			peer.Children["plugin"].Children["ready"],
			"request peer <selector> plugin ready",
		},
		{[]string{"request", "peer", "list"}, peer.Children["list"], "request peer list"},
	} {
		t.Run(tc.want, func(t *testing.T) {
			require.NotNil(t, tc.node)
			assert.Equal(t, tc.want, command.UsageLine(command.Usage(tc.path, tc.node)))
		})
	}
}

// VALIDATES: a container that declares a value no command below it can take is
// named in a warning rather than dropped in silence.
// PREVENTS: a leaf that reads as part of the grammar, renders nowhere and binds
// nothing, which is the shape ai/rules/evidence.md refuses: a declaration whose
// zero effect looks like a valid answer.
func TestGroupingContainerWarnsWhenNoCommandTakesItsValue(t *testing.T) {
	var buf bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelWarn})))
	defer slog.SetDefault(old)

	loader := newFixtureCompiler()
	require.NoError(t, loader.AddCoreSources())
	require.NoError(t, loader.AddModuleFromText("test-orphan-cmd.yang", `
module test-orphan-cmd {
    namespace "urn:test:orphan:cmd";
    prefix toc;
    import ze-extensions { prefix ze; }

    container request {
        config false;

        container orphan {
            config false;
            ze:help "Names an object no command below it acts on";
            leaf selector { type string; mandatory true; ze:help "Selector"; }

            container list {
                config false;
                ze:command "test:orphan-list";
                ze:inherit "none";
                ze:help "List every one of them";
            }
        }
    }
}
`))
	// The inheriting fixture rides along, so the silent half of the assertion
	// is over a container that is really there.
	require.NoError(t, loader.AddModuleFromText("test-inherit-cmd.yang", inheritedArgModule))
	schema, err := loader.Resolve()
	require.NoError(t, err)

	tree := BuildCommandTree(schema)
	require.NotNil(t, tree.Children["request"].Children["peer"], "the inheriting container is in this tree")

	assert.Contains(t, buf.String(), "YANG grouping container declares a value no command below it takes")
	assert.Contains(t, buf.String(), "node=orphan")
	assert.NotContains(t, buf.String(), "node=peer", "a container whose commands take its value is silent")
}

// helpExtensionModule declares one command carrying both help fields. The
// description argument spans three lines, because a long explanation is the reason
// the extension exists and goyang has to return it whole.
const helpExtensionModule = `
module test-help-cmd {
    namespace "urn:test:help:cmd";
    prefix thc;
    import ze-extensions { prefix ze; }

    container show {
        config false;
        ze:help "Read state from the daemon.";
        container widget {
            config false;
            ze:command "ze-test:widget-list";
            ze:help "List every widget the daemon holds.";
            description "Each row names one widget and the module that declared it.

                     A widget with no module is one a plugin registered at run
                     time, and it disappears when that plugin exits.";
        }
    }
}
`

// TestMergeYANGEntryReadsHelpExtension reads a module declaring both help
// fields and asserts each reaches its own field on the command node.
//
// VALIDATES: goyang returns a description argument whole, newlines included, and
// the merge writes it beside the ze:help summary rather than over it.
// PREVENTS: the long form and the short form sharing one field, which is the
// state every renderer guesses its way out of today.
func TestMergeYANGEntryReadsHelpExtension(t *testing.T) {
	loader := newFixtureCompiler()
	require.NoError(t, loader.AddCoreSources())
	require.NoError(t, loader.AddModuleFromText("test-help-cmd.yang", helpExtensionModule))
	schema, err := loader.Resolve()
	require.NoError(t, err)

	node := BuildCommandTree(schema).Children["show"].Children["widget"]
	require.NotNil(t, node)

	assert.Equal(t, "List every widget the daemon holds.", node.ShortHelp)
	assert.Contains(t, node.Description, "Each row names one widget")
	assert.Contains(t, node.Description, "it disappears when that plugin exits.")
	assert.Contains(t, node.Description, "\n", "a long explanation keeps the line breaks its author wrote")
	assert.NotContains(t, node.ShortHelp, node.Description, "neither field is derived from the other")
}

// TestMergeYANGEntryReadsNoHelpExtension reads a command declaring a
// description alone.
//
// VALIDATES: the long form is empty when nobody wrote one, and the summary is
// untouched.
// PREVENTS: an unconverted node answering its own summary as its explanation,
// which hides how much of the tree still needs an explanation written.
func TestMergeYANGEntryReadsNoHelpExtension(t *testing.T) {
	loader := newFixtureCompiler()
	require.NoError(t, loader.AddCoreSources())
	require.NoError(t, loader.AddModuleFromText("test-order-cmd.yang", declarationOrderModule))
	schema, err := loader.Resolve()
	require.NoError(t, err)

	node := BuildCommandTree(schema).Children["request"].Children["outgoing-call"]
	require.NotNil(t, node)

	assert.Equal(t, "Place a call.", node.ShortHelp)
	assert.Empty(t, node.Description, "no description statement means no long explanation")
}

// TestMergeYANGEntryWarnsPerFieldOnMismatch merges a second module over a node
// whose two help fields disagree one at a time.
//
// VALIDATES: each field is decided on its own, the first value survives both
// collisions, and the warning names the field that collided.
// PREVENTS: a summary collision being reported as a help collision, which
// sends the reader of the log to the wrong statement in the wrong module.
func TestMergeYANGEntryWarnsPerFieldOnMismatch(t *testing.T) {
	// The summary is the ze:help extension and the explanation is the YANG
	// description, so the entry carries the first in Extensions and the second in
	// Description.
	entryWith := func(summary, explanation string) *model.Node {
		child := &model.Node{Name: "show", Description: explanation, Config: model.False}
		if summary != "" {
			child.Extensions = []model.Extension{{Name: model.QualifiedName{Module: "ze-extensions", Local: "help"}, Argument: summary}}
		}
		return &model.Node{Children: []*model.Node{child}}
	}

	cases := []struct {
		name        string
		description string
		help        string
		warnFields  []string
		quietFields []string
	}{
		{
			name:        "only the summary collides",
			description: "Second summary.",
			help:        "First explanation.",
			warnFields:  []string{"help"},
			quietFields: []string{"description"},
		},
		{
			name:        "only the explanation collides",
			description: "First summary.",
			help:        "Second explanation.",
			warnFields:  []string{"description"},
			quietFields: []string{"help"},
		},
		{
			name:        "both collide",
			description: "Second summary.",
			help:        "Second explanation.",
			warnFields:  []string{"help", "description"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var buf bytes.Buffer
			old := slog.Default()
			slog.SetDefault(slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelWarn})))
			defer slog.SetDefault(old)

			root := &command.Node{Children: map[string]*command.Node{
				"show": {Name: "show", ShortHelp: "First summary.", Description: "First explanation."},
			}}

			(&Resolved{}).mergeYANGEntry(root, NodeCursor(entryWith(tc.description, tc.help)))

			for _, field := range tc.warnFields {
				assert.Contains(t, buf.String(), "YANG command help text mismatch")
				assert.Contains(t, buf.String(), "field="+field)
			}
			for _, field := range tc.quietFields {
				assert.NotContains(t, buf.String(), "field="+field, "a field that agrees is not reported")
			}
			assert.Equal(t, "First summary.", root.Children["show"].ShortHelp, "the first summary survives")
			assert.Equal(t, "First explanation.", root.Children["show"].Description, "the first explanation survives")
		})
	}
}

// TestMergeYANGEntryFillsEachFieldOnItsOwn merges a module that states only the
// explanation onto a node that holds only the summary.
//
// VALIDATES: an empty field takes what arrives while a filled one is left
// alone, with no warning either way.
// PREVENTS: one module having to state both halves to contribute either.
func TestMergeYANGEntryFillsEachFieldOnItsOwn(t *testing.T) {
	var buf bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelWarn})))
	defer slog.SetDefault(old)

	root := &command.Node{Children: map[string]*command.Node{
		"show": {Name: "show", ShortHelp: "First summary."},
	}}

	(&Resolved{}).mergeYANGEntry(root, NodeCursor(&model.Node{Children: []*model.Node{
		{
			Name:        "show",
			Description: "The long explanation.",
			Config:      model.False,
			Extensions:  []model.Extension{{Name: model.QualifiedName{Module: "ze-extensions", Local: "help"}, Argument: "First summary."}},
		},
	}}))

	assert.Equal(t, "First summary.", root.Children["show"].ShortHelp)
	assert.Equal(t, "The long explanation.", root.Children["show"].Description)
	assert.Empty(t, buf.String(), "filling an empty field is not a collision")
}

// TestMergeYANGEntryWireMethodOverwriteIsPerField merges the module that marks
// a node executable over a node that already holds both help fields.
//
// VALIDATES: the module declaring ze:command states both halves of that
// command's help, one field at a time, and a half it does not state is empty
// rather than inherited from a grouping container.
// PREVENTS: a command page built from two modules' text, where the summary
// comes from the command's own module and the explanation from whichever other
// module the alphabet merged first.
func TestMergeYANGEntryWireMethodOverwriteIsPerField(t *testing.T) {
	var buf bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelWarn})))
	defer slog.SetDefault(old)

	root := &command.Node{Children: map[string]*command.Node{
		"show": {Name: "show", ShortHelp: "Grouping summary.", Description: "Grouping explanation."},
	}}

	(&Resolved{}).mergeYANGEntry(root, NodeCursor(&model.Node{Children: []*model.Node{
		{
			Name:   "show",
			Config: model.False,
			Extensions: []model.Extension{
				{Name: model.QualifiedName{Module: "ze-extensions", Local: "command"}, Argument: "ze-test:show"},
				{Name: model.QualifiedName{Module: "ze-extensions", Local: "help"}, Argument: "Command summary."},
			},
		},
	}}))

	node := root.Children["show"]
	assert.Equal(t, "ze-test:show", node.WireMethod)
	assert.Equal(t, "Command summary.", node.ShortHelp, "the command's own module states the summary")
	assert.Empty(t, node.Description, "a half the command's module does not state is empty, not inherited")
	assert.Empty(t, buf.String(), "the command's own module is not in collision with a grouping container")
}

// TestArgDefForCarriesBothTexts proves argDefFor fills ArgDef.ShortHelp from
// the leaf's ze:help and ArgDef.Description from its description, and that a
// leaf declaring one text leaves the other empty rather than derived.
func TestArgDefForCarriesBothTexts(t *testing.T) {
	loader := newFixtureCompiler()
	require.NoError(t, loader.AddCoreSources())

	yangText := `
module texts-cmd {
    namespace "urn:test:texts-cmd";
    prefix tx;

    import ze-extensions { prefix ze; }

    container socket {
        config false;
        ze:help "Socket operations";

        container open {
            config false;
            ze:command "ze-test:socket-open";
            ze:help "Open a socket";

            leaf port {
                type uint16;
                mandatory true;
                ze:help "The TCP port to listen on";
                description
                    "The port the socket binds. A port below 1024 needs
                     the capability the service was started with.";
            }
            leaf label {
                type string;
                ze:help "A label for the socket";
            }
        }
    }
}
`
	require.NoError(t, loader.AddModuleFromText("texts-cmd.yang", yangText))
	schema, err := loader.Resolve()
	require.NoError(t, err)

	open := schema.ModuleRoot("texts-cmd").Child("socket").Child("open").Node()
	require.NotNil(t, open)

	port, ok := schema.argDefFor(open.Child("port"), "port")
	require.True(t, ok)
	assert.Equal(t, "The TCP port to listen on", port.ShortHelp())
	assert.Contains(t, port.Description(), "The port the socket binds.")
	assert.Contains(t, port.Description(), "\n", "the explanation keeps the line breaks its author wrote")
	assert.True(t, port.Mandatory())

	label, ok := schema.argDefFor(open.Child("label"), "label")
	require.True(t, ok)
	assert.Equal(t, "A label for the socket", label.ShortHelp())
	assert.Empty(t, label.Description(), "no description statement means no explanation")

	defs := schema.extractArgDefs(open)
	require.Len(t, defs, 2)
	assert.Equal(t, "The TCP port to listen on", defs[0].ShortHelp(), "extractArgDefs keeps the texts argDefFor read")
}

// enumValuesOf collects the enum names a definition yields, for assertions
// that compare them as a slice.
func enumValuesOf(def command.ArgDef) []string { //nolint:gocritic // hugeParam: Keep the fixture's value-copy signature consistent with ArgDef's immutable value API.
	return slices.Collect(def.EnumValues())
}

// alwaysOnCmdYANGFiles parses internal/component/plugin/all/all.go and returns
// every *-cmd.yang path owned by the always-on schema packages linked into a
// stripped ze_core build (without ze_bgp or other feature gates).
func alwaysOnCmdYANGFiles(t *testing.T) []string {
	t.Helper()
	const modulePrefix = "github.com/ze-software/ze/"
	allPath := filepath.Join("..", "..", "plugin", "all", "all.go")
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, allPath, nil, parser.ImportsOnly)
	require.NoError(t, err, "parse %s", allPath)

	var files []string
	for _, imp := range file.Imports {
		pkgPath, unquoteErr := strconv.Unquote(imp.Path.Value)
		require.NoError(t, unquoteErr)
		if !strings.HasPrefix(pkgPath, modulePrefix) {
			continue
		}
		if !strings.HasSuffix(pkgPath, "/yang") {
			continue
		}
		rel := strings.TrimPrefix(pkgPath, modulePrefix)
		dir := filepath.Join("..", "..", "..", "..", filepath.FromSlash(rel))
		matches, globErr := filepath.Glob(filepath.Join(dir, "*-cmd.yang"))
		require.NoError(t, globErr, "glob %s", dir)
		files = append(files, matches...)
	}
	slices.Sort(files)
	return files
}

// assertEveryCommandNodeHasSummary walks every node under root, through all
// Children at every depth, and fails for each node whose ShortHelp (the
// ze:help summary) is blank, naming the node by its space-joined path. root
// itself is the unnamed tree root and is not judged. The recursion is bounded
// by the nesting depth of the YANG command modules the tree was built from.
func assertEveryCommandNodeHasSummary(t *testing.T, root *command.Node, prefix string) {
	t.Helper()
	for name, child := range root.Children {
		path := name
		if prefix != "" {
			path = prefix + " " + name
		}
		assert.NotEmpty(t, strings.TrimSpace(child.ShortHelp), "command node %q must carry a ze:help summary", path)
		assertEveryCommandNodeHasSummary(t, child, path)
	}
}

// TestStrippedCoreCommandModulesCarryAllSummaries loads every always-on
// *-cmd.yang module from plugin/all/all.go (no ze_bgp or other feature gates)
// and verifies BuildCommandTree produces non-empty help texts on `request` and
// `show policy`, a ze:help summary on every node of the tree, and zero
// help-text mismatch warnings.
//
// VALIDATES: Stripped ze_core builds carry both ze:help and description for
// `request` and `show policy`, and the tree BuildCommandTree produces carries
// a ze:help summary on every node.
// PREVENTS: Regression where `request`, `show policy` or any other command
// node depends on a ze_bgp module for its summary, leaving a blank help cell
// on stripped builds for commands like `ze pipe json compact`.
func TestStrippedCoreCommandModulesCarryAllSummaries(t *testing.T) {
	cmdFiles := alwaysOnCmdYANGFiles(t)
	require.NotEmpty(t, cmdFiles, "always-on plugin/all/all.go must yield at least one *-cmd.yang module")

	loader := newFixtureCompiler()
	require.NoError(t, loader.AddCoreSources())
	for _, path := range cmdFiles {
		loadCmdModule(t, loader, path)
	}
	schema, err := loader.Resolve()
	require.NoError(t, err)

	var buf bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelWarn})))
	defer slog.SetDefault(old)

	tree := BuildCommandTree(schema)
	require.NotNil(t, tree)

	req := tree.Children["request"]
	require.NotNil(t, req, "always-on command tree must contain request")
	assert.NotEmpty(t, req.ShortHelp, "request must carry ze:help in stripped builds")
	assert.NotEmpty(t, req.Description, "request must carry description in stripped builds")
	assert.NotEqual(t, req.ShortHelp, req.Description, "request description must differ from ze:help")

	showNode := tree.Children["show"]
	require.NotNil(t, showNode, "always-on command tree must contain show")
	showPolicy := showNode.Children["policy"]
	require.NotNil(t, showPolicy, "always-on command tree must contain show policy")
	assert.NotEmpty(t, showPolicy.ShortHelp, "show policy must carry ze:help in stripped builds")
	assert.NotEmpty(t, showPolicy.Description, "show policy must carry description in stripped builds")
	assert.NotEqual(t, showPolicy.ShortHelp, showPolicy.Description, "show policy description must differ from ze:help")

	assertEveryCommandNodeHasSummary(t, tree, "")
	assert.NotContains(t, buf.String(), "YANG command help text mismatch")
}

// TestFullBuildRequestAndShowPolicyMergeCleanly merges the always-on owners of
// `request` and `show policy` together with the BGP and policy-routing modules
// that extend those containers.
//
// VALIDATES: Moving `request` text to ze-system-cmd and `show policy` text to
// ze-cli-show-cmd introduces zero help-text mismatch warnings and preserves
// every merged child subtree in a full build.
// PREVENTS: Duplicate or conflicting ze:help/description declarations between
// always-on core modules and gated protocol modules.
func TestFullBuildRequestAndShowPolicyMergeCleanly(t *testing.T) {
	loader := newFixtureCompiler()
	require.NoError(t, loader.AddCoreSources())
	for _, path := range []string{
		"../../../core/ipc/yang/ze-system-cmd.yang",
		cmdBase + "show/yang/ze-cli-show-cmd.yang",
		cmdPluginBase + "cmd/cache/yang/ze-cli-cache-cmd.yang",
		cmdPluginBase + "cmd/raw/yang/ze-raw-cmd.yang",
		cmdPluginBase + "cmd/policy/yang/ze-policy-cmd.yang",
		"../../../plugins/policyroute/yang/ze-policyroute-cmd.yang",
	} {
		loadCmdModule(t, loader, path)
	}
	schema, err := loader.Resolve()
	require.NoError(t, err)

	var buf bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelWarn})))
	defer slog.SetDefault(old)

	tree := BuildCommandTree(schema)
	require.NotNil(t, tree)

	req := tree.Children["request"]
	require.NotNil(t, req)
	assert.NotEmpty(t, req.ShortHelp)
	assert.NotEmpty(t, req.Description)
	assert.NotNil(t, req.Children["cache"], "ze-cli-cache-cmd children must still merge under request")

	showPolicy := tree.Children["show"].Children["policy"]
	require.NotNil(t, showPolicy)
	assert.NotEmpty(t, showPolicy.ShortHelp)
	assert.NotEmpty(t, showPolicy.Description)
	assert.NotNil(t, showPolicy.Children["list"], "ze-cli-show-cmd child must exist under show policy")
	assert.NotNil(t, showPolicy.Children["chain"], "ze-policy-cmd chain child must merge under show policy")
	assert.NotNil(t, showPolicy.Children["test"], "ze-policy-cmd test child must merge under show policy")
	assert.NotNil(t, showPolicy.Children["routes"], "ze-policyroute-cmd routes child must merge under show policy")

	assertEveryCommandNodeHasSummary(t, tree, "")
	assert.NotContains(t, buf.String(), "YANG command help text mismatch")
}

// TestCommandArgInvertMatchPattern proves that yangTypeToArgDef forwards
// model.PatternRef.Invert into command.ArgDef so command validation rejects
// matching strings and accepts non-matching strings.
//
// VALIDATES: command argument lowering preserves modifier invert-match.
// PREVENTS: inverted YANG patterns on -cmd leaves being enforced backwards.
func TestCommandArgInvertMatchPattern(t *testing.T) {
	const mod = `module invert-cmd {
		yang-version 1.1;
		namespace "urn:ze:test:invert-cmd";
		prefix ic;
		import ze-extensions { prefix ze; }
		container show {
			config false;
			container probe {
				config false;
				ze:command "test:show-probe";
				ze:help "Run probe";
				leaf target {
					type string {
						pattern '[a-z]+';
						pattern 'forbidden' {
							modifier invert-match;
							error-message "target must not be forbidden";
						}
					}
					mandatory true;
					ze:help "Probe target";
				}
			}
		}
	}`
	loader := newFixtureCompiler()
	require.NoError(t, loader.AddCoreSources())
	require.NoError(t, loader.AddModuleFromText("invert-cmd.yang", mod))
	resolved, err := loader.Resolve()
	require.NoError(t, err)

	tree := BuildCommandTree(resolved)
	probe := tree.Children["show"].Children["probe"]
	require.NotNil(t, probe)
	require.Len(t, probe.ArgDefs, 1)
	def := &probe.ArgDefs[0]

	assert.NoError(t, command.ValidateArgString("allowed", def))
	err = command.ValidateArgString("forbidden", def)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "target must not be forbidden")
	assert.Error(t, command.ValidateArgString("BAD", def))
}
