// Design: docs/architecture/api/commands.md -- per-command answer shape
// Related: cmd_show.go -- the builtin proxies that serve the OSPF commands
// Related: register.go -- commandDecls, the declaration Stage 1 sends

package ospf

import "github.com/ze-software/ze/internal/component/command"

// The daemon serves the OSPF commands through its builtin proxies whether or
// not this plugin has run, so their answer shapes, and that they answer in a
// network instance, are declared in-core too, from the same commandDecls()
// Stage 1 sends: the Stage 1 restatement is equal and changes nothing, and the
// plugin stopping leaves it in place.
func init() {
	if err := command.RegisterDeclaredShapes(commandDecls()); err != nil {
		panic("BUG: ospf: answer shapes: " + err.Error())
	}
	if err := command.RegisterDeclaredCommandDeclarations(commandDecls()); err != nil {
		panic("BUG: ospf: command declarations: " + err.Error())
	}
}
