// Design: docs/contributing/committing.md -- the push check, run before a push

package push

import (
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/registry"
	leaction "github.com/ze-software/ze/internal/le/le/action"
	leroot "github.com/ze-software/ze/internal/le/le/root"
)

// area is the word the command group is typed as.
const area = "push"

// areaDescription is what the group is for. The group's long help and the
// action's Why both read it, so the two cannot drift.
const areaDescription = "check before a push what CI's verify would refuse in minutes: run in this checkout, " +
	"over the change set the next push publishes plus the uncommitted work, every verify stage that judges " +
	"structure or text (the doc, arch, plugin, config, rule and RFC gates, and the lint of the packages the " +
	"change set reaches), report every red with the line that reruns it, and record, against the commit the " +
	"check started on even when HEAD moves meanwhile, the verdict that ./le commit push prints; the tests, " +
	"the Staticcheck matrix, the whole-tree compile and the stages that need the network stay CI's; it " +
	"refuses nothing, and its exit code is 0 clean, 1 red, 3 could not run"

var actions = leaction.New(area, leaction.Action{
	Verb:    "check",
	Summary: "run the minutes-long CI gates before a push",
	Why:     areaDescription,
	// It runs a lint and a set of gates, so the main thread schedules it, and
	// it takes its own job slot (machine's admit, check.go).
	Heavy:        true,
	AdmitsItself: true,
	Answer:       answerCheck,
})

func init() {
	leroot.Register(area, leroot.GroupGate, Answer, registry.Meta{
		ShortHelp:   "check what CI would refuse in minutes, before a push",
		Description: areaDescription,
		Mode:        "offline",
		Section:     registry.SectionTest,
		SubsFunc:    Subs,
	})
	leroot.RegisterActions(area, Actions)
	leroot.RegisterShape(area, command.ShapeDoc)
}

// Actions returns the command surface as structured data.
func Actions() leaction.List { return actions.Actions() }

// Subs returns the one-line command help derived from the action table.
func Subs() string { return actions.Subs() }

// Answer is the `le push` command.
func Answer(args []string) (any, int) { return actions.Answer(args) }
