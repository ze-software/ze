// Design: docs/architecture/vpp-direct-start.md -- the library that answers a program's file calls from memory files
// Overview: memorylibrary.go -- the two actions this registration exposes

package buildmemorylibrary

import (
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/registry"
	leaction "github.com/ze-software/ze/internal/le/le/action"
	leroot "github.com/ze-software/ze/internal/le/le/root"
)

// areaDescription is what the area is for. Its long help and the page both read it.
const areaDescription = "the small C library, ready built and embedded in a ze that starts a program from memory, which answers that program's file calls"

var table = leaction.New(name,
	leaction.Action{
		Verb:    updateVerb,
		Heavy:   true,
		Writes:  true,
		Summary: "compile the memory library for amd64 and arm64",
		Why:     "compile memlib.c for both architectures with the pinned zig, then write the two libraries and their record beside it",
		Answer:  answerUpdate,
	},
	leaction.Action{
		Verb:    checkVerb,
		Heavy:   true,
		Summary: "check the built memory library comes from its source",
		Why:     "compile memlib.c again with the pinned zig, compare the bytes with the committed libraries, and on Linux run the C tests of the library",
		Answer:  answerCheck,
	},
)

func init() {
	leroot.Register(name, leroot.GroupGate, table.Answer, registry.Meta{
		ShortHelp:   "build and check the memory library",
		Description: areaDescription,
		Mode:        "offline",
		Section:     registry.SectionTest,
		SubsFunc:    table.Subs,
	})
	leroot.RegisterActions(name, table.Actions)
	leroot.RegisterShape(name, command.ShapeMap)
}
