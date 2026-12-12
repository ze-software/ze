// Design: docs/architecture/api/commands.md -- per-command answer shape
// Related: register_cmd.go -- the builtin proxies that serve the domain-group commands
// Related: domain.go -- commandDecls, the declaration Stage 1 sends

package domain

import "github.com/ze-software/ze/internal/component/command"

// The daemon serves the domain-group commands through its builtin proxies
// whether or not this plugin has run, so their answer shapes are declared
// in-core too, from the same commandDecls() Stage 1 sends: the Stage 1
// restatement is equal and changes nothing, and the plugin stopping leaves it
// in place.
func init() {
	if err := command.RegisterDeclaredShapes(commandDecls()); err != nil {
		panic("BUG: firewall-domain: answer shapes: " + err.Error())
	}
}
