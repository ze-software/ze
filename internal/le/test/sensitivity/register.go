// Design: docs/architecture/core-design.md -- le's composition, one import per tool
//
// One package, one register.go, one init(). Adding a tool to le is this file
// plus a blank import in internal/le/register.go, and nothing else.

package testsensitivity

import (
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/registry"
	leroot "github.com/ze-software/ze/internal/le/le/root"
)

func init() {
	leroot.Register(area, leroot.GroupGate, Answer, registry.Meta{
		Description: "No more tests than the committed floor pass unconditionally, sit behind a build tag nothing supplies, check only what a loop reaches, or sleep without a reason, which no count of tests can reveal.",
		ShortHelp:   "refuse inert tests above the floor",
		Mode:        "offline",
		// SectionTest is where ze files a tool rather than a product command;
		// internal/perf/cli registers le perf under it for the same reason.
		Section: registry.SectionTest,
		// Derived from the action table, so help cannot disagree with the
		// listing about which action WRITES (actions.go, Subs).
		SubsFunc: Subs,
	})
	leroot.RegisterActions(area, Actions)

	// The scan answers ONE document holding one row set per detector, so the row operators are refused by name while
	// `| json`, `| yaml` and `| table` render it
	// (internal/component/command/answer_shape.go).
	leroot.RegisterShape(area, command.ShapeDoc)
	// The selftest is rows, not either scanning document. Run carries this
	// declared action verb to the shared pipe layer before checking operators.
	leroot.RegisterShape(area+" selftest", command.ShapeMap)

	// The census counts both gates as ported from here, in the same init() that
	// registers the command. A claim whose command never registered is red, so
	// the count cannot fall for a tool nothing can reach.

}
