// Design: docs/architecture/core-design.md -- le's composition, one import per tool
//
// One package, one register.go, one init(). Adding a tool to le is this file
// plus a blank import in internal/le/register.go, and nothing else.

package docindex

import (
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/registry"
	"github.com/ze-software/ze/internal/le/derived"
	leroot "github.com/ze-software/ze/internal/le/le/root"
)

func init() {
	leroot.Register(area, leroot.GroupGenerate, Answer, registry.Meta{
		Description: "The two generated doc indexes, ai/DOCS-TO-CODE.md and its reverse ai/CODE-TO-DOCS.md: check either against the tree, or rewrite it.",
		ShortHelp:   "check or rewrite the doc-to-code indexes",
		Mode:        "offline",
		// SectionTest is where ze files a tool rather than a product command;
		// internal/perf/cli registers le perf under it for the same reason.
		Section: registry.SectionTest,
		// Derived from the action table, so help cannot disagree with the
		// listing about which action WRITES (actions.go, Subs).
		SubsFunc: Subs,
	})
	leroot.RegisterActions(area, Actions)

	// Every answer this command can give carries one row set, the actions or
	// the references, so the row operators act on them.
	leroot.RegisterShape(area, command.ShapeMap)

	// Both indexes are derived and untracked. Each renders the same unified
	// bidirectional edge graph (Go `// Design:` headers union doc
	// `<!-- source: -->` anchors), so an edit matching IsIndexSource invalidates
	// both files and derived.Ensure rebuilds them on demand.
	derived.Register(derived.Artifact{
		Path:         OutputRel,
		Feeds:        func(_, path string) bool { return IsIndexSource(path) },
		Rebuild:      func(root string) error { _, err := Update(root); return err },
		SessionStart: derived.SessionStartBuild,
	})
	derived.Register(derived.Artifact{
		Path:         CodeOutputRel,
		Feeds:        func(_, path string) bool { return IsIndexSource(path) },
		Rebuild:      func(root string) error { _, err := UpdateCodeIndex(root); return err },
		SessionStart: derived.SessionStartBuild,
	})
}

// IsIndexSource reports whether writing path can change either generated doc
// index (ai/DOCS-TO-CODE.md or ai/CODE-TO-DOCS.md).
func IsIndexSource(path string) bool {
	return IsDesignSource(path) || IsAnchorSource(path)
}
