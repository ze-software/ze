// Design: docs/architecture/api/commands.md -- per-command answer shape
// Related: cmd_show.go -- the builtin proxy of the hidden command `show rib connected` is forwarded to
// Related: register.go -- commandDecls, the declaration Stage 1 sends

package connected

import "github.com/ze-software/ze/internal/component/command"

// The daemon serves the connected provider's hidden command through its
// builtin proxy whether or not this plugin has run, so its answer shape,
// and that it answers in a network instance, are declared in-core too, from the same commandDecls() Stage 1 sends: the
// Stage 1 restatement is equal and changes nothing, and the plugin stopping
// leaves it in place.
func init() {
	if err := command.RegisterDeclaredShapes(commandDecls()); err != nil {
		panic("BUG: connected: answer shapes: " + err.Error())
	}
	if err := command.RegisterDeclaredCommandDeclarations(commandDecls()); err != nil {
		panic("BUG: connected: command declarations: " + err.Error())
	}
}
