// Design: docs/architecture/api/commands.md -- per-command answer shape
// Related: cmd_show.go -- the builtin proxies that serve the RSVP-TE show commands
// Related: register.go -- commandDecls, the declaration Stage 1 sends

package rsvpte

import "github.com/ze-software/ze/internal/component/command"

// The daemon serves the RSVP-TE show commands through its builtin proxies
// whether or not this plugin has run, so their answer shapes are declared
// in-core too, from the same commandDecls() Stage 1 sends: the Stage 1
// restatement is equal and changes nothing, and the plugin stopping leaves it
// in place.
func init() {
	if err := command.RegisterDeclaredShapes(commandDecls()); err != nil {
		panic("BUG: rsvpte: answer shapes: " + err.Error())
	}
}
