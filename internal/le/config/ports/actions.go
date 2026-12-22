// Design: docs/architecture/core-design.md -- the port-defaults area, as one command
//
// actions.go is the area's action table. The dispatch, the listing, the help
// line and the two refusals live in internal/le/le/action.

package configports

import (
	leaction "github.com/ze-software/ze/internal/le/le/action"
)

// area is the name this command is typed as, and the prefix leaction removes
// from each gate name to derive its verb.
const area = "config ports"

// actions is the whole command surface.
var actions = leaction.New(area,
	leaction.Action{Verb: "check", Summary: "check every listener service resolves its schema defaults", Why: "each ze:listener service of the compiled schema resolves the ip and port its module refines, so an entry that omits one still has an endpoint to bind",
		Answer: runCheck},
	leaction.Action{Verb: "selftest", Summary: "prove the default check against synthetic schemas", Why: "the check itself still works, proved against synthetic schemas rather than against the one it judges",
		Answer: runSelftest},
)

// Actions answers the command surface as data, so the listing, the Subs line
// help renders, and the test that checks them all read one table.
func Actions() leaction.List { return actions.Actions() }

// Subs is the one-line hint help renders under the command.
func Subs() string { return actions.Subs() }

// Answer is the `le config ports` command.
func Answer(args []string) (any, int) { return actions.Answer(args) }
