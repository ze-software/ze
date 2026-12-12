// Design: docs/plugin-development/commands.md -- every declared command is the path of a ze:command node
// Related: ../externalyang/fixture_commands.go -- FixtureCommands, the module text

package fixture

import (
	"github.com/ze-software/ze/internal/test/externalyang"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// fixtureCommandSchemas answers the Stage 1 schema declaration of the -cmd
// module that makes each of commands the path of a ze:command node
// (externalyang.FixtureCommands), for the fixture named fixture. No command
// answers no module, so a fixture that owns none brings none.
func fixtureCommandSchemas(fixture string, commands []sdk.CommandDecl) []sdk.SchemaDecl {
	return fixtureCommandSchemasWithNodes(fixture, commands, nil)
}

func fixtureCommandSchemasWithNodes(fixture string, commands []sdk.CommandDecl, nodes map[string]externalyang.FixtureNode) []sdk.SchemaDecl {
	if len(commands) == 0 {
		return nil
	}
	module := externalyang.FixtureCommands(fixture, commands, nodes)
	return []sdk.SchemaDecl{{Module: module.Name, Namespace: module.Namespace, YANGText: module.Text}}
}
