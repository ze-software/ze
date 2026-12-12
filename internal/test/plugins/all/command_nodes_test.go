// Design: docs/architecture/plugin/plugin-system.md -- one plugin, two ways to reach the bus
// Related: all.go -- the composition that links each test plugin and its YANG
// Related: ../../../component/plugin/server/grammar_audit_test.go -- TestEveryPluginCommandIsItsNodePath, the same rule over the production root

package all_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/test/plugins/fakeenrich"
	"github.com/ze-software/ze/internal/test/plugins/fakelifecycleignore"
	"github.com/ze-software/ze/internal/test/plugins/fakeopenpolicy"
	"github.com/ze-software/ze/internal/test/plugins/fakeowner"

	// The production composition root: a functional-test daemon links it
	// beside the test plugins, and a test plugin links production components
	// (fakeowner links interface and firewall) whose registrations need their
	// own modules to be judged.
	_ "github.com/ze-software/ze/internal/component/plugin/all"
)

// TestEveryTestPluginCommandIsItsNodePath validates that every command a
// plugin of the functional-test composition declares is the path of a YANG
// node holding ze:command, across every module that composition links: the
// production root and the test plugins with their -cmd modules.
//
// VALIDATES: for each registry.Registration of the composition a zetest ze
// links, every name in Commands is one of the paths yang.WireMethodToPaths
// answers. A test plugin is held to the rule a shipped plugin is held to by
// TestEveryPluginCommandIsItsNodePath, which links the production root alone
// and so never sees a test plugin.
// PREVENTS: a test plugin declaring a command with no node. Run forked, as
// `ze plugin <name>`, its Stage 1 declaration is refused by commands-are-nodes
// (refuseNodelessCommands), so every .ci that forks it fails at startup; run
// internal, the dispatcher has no node to judge the words typed after the
// command against.
func TestEveryTestPluginCommandIsItsNodePath(t *testing.T) {
	loader, err := yang.DefaultLoader()
	require.NoError(t, err, "load YANG")
	nodePaths := make(map[string]bool)
	for _, paths := range yang.WireMethodToPaths(loader) {
		for _, path := range paths {
			nodePaths[path] = true
		}
	}

	declared := 0
	for _, reg := range registry.AllWithoutYANG() {
		for _, decl := range reg.Commands {
			declared++
			if !nodePaths[decl.Name] {
				t.Errorf("plugin %q declares command %q, and no ze:command node has that path; "+
					"declare the node in the plugin's -cmd YANG module (internal/test/plugins/<plugin>/yang), "+
					"with a leaf for each word its handler reads, run ./le yang glue update, and blank-import "+
					"the yang package in internal/test/plugins/all/all.go",
					reg.Name, decl.Name)
			}
		}
	}

	// Non-vacuous: the test plugins that once declared a command with no node
	// are registered and declare commands, so the loop above judged them, and
	// the production plugins add their many declarations to the count.
	for _, name := range []string{fakeowner.Name, fakeenrich.Name, fakeopenpolicy.Name, fakelifecycleignore.Name} {
		reg := registry.Lookup(name)
		require.NotNil(t, reg, "test plugin %q is not registered; the test composition stopped feeding this test", name)
		require.NotEmpty(t, reg.Commands, "test plugin %q declares no command; this test no longer judges it", name)
	}
	if declared < 20 {
		t.Fatalf("checked too few declared plugin commands (%d); plugin registration is broken", declared)
	}
	t.Logf("checked %d declared plugin commands against their node paths", declared)
}
