// Design: docs/architecture/api/commands.md -- per-command answer shape
// Related: cmd_show.go -- the builtin proxy that serves `show fib vpp`
// Related: register.go -- commandDecls, the declaration Stage 1 sends

package fibvpp

import "github.com/ze-software/ze/internal/component/command"

// The daemon serves `show fib vpp` through its builtin proxy whether or not
// this plugin has run, so its answer shape is declared in-core too, from the
// same commandDecls() Stage 1 sends: the Stage 1 restatement is equal and
// changes nothing, and the plugin stopping leaves it in place.
func init() {
	if err := command.RegisterDeclaredShapes(commandDecls()); err != nil {
		panic("BUG: fib-vpp: answer shapes: " + err.Error())
	}
}
