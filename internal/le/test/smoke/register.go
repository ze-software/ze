// Design: docs/functional-tests.md -- le test smoke registration
// Overview: actions.go -- fixed verbs and repeatable plugin keyword parameter
//
// One package, one register.go, one init(). Adding this tool to le also needs
// one blank import in internal/le/register.go.
package testsmoke

import (
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/registry"
	leroot "github.com/ze-software/ze/internal/le/le/root"
)

func init() {
	// Smoke runs compile a race-enabled daemon and start plugins under the
	// functional runner, so the tool claims a job slot like stress-repro.
	leroot.RegisterAdmitted(area)
	leroot.Register(area, leroot.GroupSuite, Answer, registry.Meta{
		Description: "Run plugin smoke tests by starting each registered plugin from its own smoke.ci fixture, holding it while background workers run, verifying it stays running via the daemon dispatcher, and failing on any crash, race, startup refusal, or unclean stop.",
		ShortHelp:   "run plugin smoke tests and check smoke fixtures",
		Mode:        "offline",
		Section:     registry.SectionTest,
		SubsFunc:    Subs,
	})
	leroot.RegisterActions(area, Actions)
	leroot.RegisterShape(area, command.ShapeDoc)
}
