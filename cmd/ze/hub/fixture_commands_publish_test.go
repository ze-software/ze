//go:build ze_ssh || ze_web

// Design: docs/plugin-development/commands.md -- every declared command is the path of a ze:command node
// Related: surface_parity_test.go -- the surface fixture plugin's commands
// Related: ssh_completion_identity_test.go -- the completable SSH fixture command
// Related: web_completion_identity_test.go -- the completable web fixture command

package hub

import (
	"testing"

	zeconfig "github.com/ze-software/ze/internal/component/config"
	yangloader "github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/test/externalyang"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// publishFixtureCommands publishes the -cmd module the external plugin named
// fixture brings for commands (externalyang.FixtureCommands), as the daemon
// publishes an external plugin's modules before it builds its command trees.
// Each command is then the path of a ze:command node of every command tree the
// test builds, as Stage 1 requires of every plugin command
// (refuseNodelessCommands in plugin/server): a command tree adds no node for a
// registered command (command.OverlayCommandPaths).
//
// The module set is put back at cleanup. MUST be called before the test builds
// its plugin server, which keeps the module set it was built with. A test that
// calls it MUST NOT run in parallel with another test that loads YANG.
func publishFixtureCommands(t *testing.T, fixture string, commands []rpc.CommandDecl, nodes map[string]externalyang.FixtureNode) {
	t.Helper()
	t.Cleanup(yangloader.ResetPublishedModulesForTest())
	module := externalyang.FixtureCommands(fixture, commands, nodes)
	external := yangloader.ExternalModule{Plugin: fixture, Module: module.Name, Namespace: module.Namespace, Text: module.Text}
	if err := zeconfig.PublishExternalModules([]yangloader.ExternalModule{external}); err != nil {
		t.Fatalf("publish the commands of the %s fixture: %v", fixture, err)
	}
}
