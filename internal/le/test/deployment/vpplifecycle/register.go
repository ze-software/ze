// Design: docs/architecture/testing/interop.md -- real-VPP failure lifecycle lab and FRR interop command registration.
// Related: report.go -- scenario selection and structured proof report rendering.
// Related: docker_lab.go -- real-VPP Docker exec harness.

package vpplifecycle

import (
	"context"
	"errors"
	"os"
	"os/signal"
	"syscall"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/registry"
	"github.com/ze-software/ze/internal/core/opererr"
	leaction "github.com/ze-software/ze/internal/le/le/action"
	lepath "github.com/ze-software/ze/internal/le/le/path"
	leroot "github.com/ze-software/ze/internal/le/le/root"
)

const (
	area            = "test deployment vpp-lifecycle"
	verbRun         = "run"
	scenarioKeyword = "scenario"
)

func runParameters() []leaction.Parameter {
	return []leaction.Parameter{
		{
			Keyword:     scenarioKeyword,
			Kind:        leaction.KindString,
			Value:       "name",
			Requirement: leaction.Optional,
			Repeat:      true,
			Help:        "run only the named scenario; repeat for several",
		},
	}
}

var actions = leaction.New(area,
	leaction.Action{
		Verb:       verbRun,
		Does:       "run",
		Heavy:      true,
		Writes:     true,
		Summary:    "run real-VPP failure lifecycle lab and FRR interop scenarios",
		Why:        "Run real-VPP v26.06 failure lifecycle scenarios (Docker exec, FRR interop, and systemd QEMU guest) from spec-vpp-failure-lifecycle Phase 8. Pass `scenario <name>` one or more times to run a subset in declaration order; omit to run all declared scenarios.",
		Parameters: runParameters(),
		AnswerArgs: answerRun,
	},
)

func init() {
	leroot.Register(area, leroot.GroupSuite, actions.Answer, registry.Meta{
		Description: "Real-VPP failure lifecycle lab and FRR interop proofs.",
		ShortHelp:   "prove VPP failure lifecycle against real VPP and FRR",
		Mode:        "offline",
		Section:     registry.SectionTest,
		SubsFunc:    actions.Subs,
	})
	leroot.RegisterActions(area, actions.Actions)
	leroot.RegisterShape(area, command.ShapeDoc)
}

func answerRun(args leaction.Arguments) (any, int) {
	scenarios := args.Values(scenarioKeyword)
	if _, err := SelectScenarios(scenarios); err != nil {
		leaction.ReportError(err)
		return nil, 2
	}
	root, err := lepath.Root()
	if err != nil {
		leaction.ReportError(opererr.Wrap(err,
			"the vpp-lifecycle lab cannot find the Ze checkout",
			"Run from the Ze repository checkout or set ZE_REPO_ROOT.",
			"./le test deployment vpp-lifecycle run"))
		return nil, 1
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	report, err := Run(ctx, root, scenarios)
	if err != nil {
		if _, ok := errors.AsType[*opererr.Error](err); !ok {
			err = opererr.Wrap(err,
				"vpp-lifecycle lab failed",
				"Inspect the scenario error and container logs, then retry.",
				"./le test deployment vpp-lifecycle run")
		}
		leaction.ReportError(err)
		return report, 1
	}
	if report.HasCleanupError() {
		return report, 1
	}
	if !report.Passed {
		return report, 1
	}
	return report, 0
}
