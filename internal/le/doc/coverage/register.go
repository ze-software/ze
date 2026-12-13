// Design: docs/contributing/navigating-the-code.md -- le doc coverage command registration
// Related: actions.go -- command action table and CLI handlers
//
// Package doccoverage owns the `./le doc coverage` command surface, subsystem
// documentation coverage reporting, and the shrink-only baseline ratchet.
package doccoverage

import (
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/registry"
	"github.com/ze-software/ze/internal/core/textbuf"
	docindex "github.com/ze-software/ze/internal/le/doc/index"
	leroot "github.com/ze-software/ze/internal/le/le/root"
)

func init() {
	leroot.Register(area, leroot.GroupGate, Answer, registry.Meta{
		Description: "Report subsystem and file documentation coverage, inspect required docs for a path, maintain the shrink-only baseline, and refuse new undocumented subsystems or files.",
		ShortHelp:   "report and check subsystem documentation coverage",
		Mode:        "offline",
		Section:     registry.SectionTest,
		SubsFunc:    Subs,
	})
	leroot.RegisterActions(area, Actions)
	leroot.RegisterShape(area, command.ShapeMap)
	docindex.RegisterCoverageCheck(checkCoverageForIndex)
}

func checkCoverageForIndex(root string) ([]string, error) {
	report, err := CheckBaseline(root)
	if err != nil {
		return nil, err
	}
	if len(report.Violations) == 0 {
		return nil, nil
	}
	lines := make([]string, 0, len(report.Violations))
	for _, v := range report.Violations {
		var tb textbuf.Buffer
		lines = append(lines, tb.Str(v.Kind).Str(": ").Str(v.Path).Str(": ").Str(v.Message).String())
	}
	return lines, nil
}
