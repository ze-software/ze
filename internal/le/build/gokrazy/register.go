// Design: docs/guide/appliance.md -- gokrazy build tool wrapper
// Overview: gokrazy.go -- the gok run this registration exposes
//
// One package owns one command. Composition imports it from
// internal/le/register.go.

package buildgokrazy

import (
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/registry"
	lepath "github.com/ze-software/ze/internal/le/le/path"
	leroot "github.com/ze-software/ze/internal/le/le/root"
)

func init() {
	leroot.Register(name, leroot.GroupWorkflow, Answer, registry.Meta{
		ShortHelp: "run gokrazy's gok offline from a prepared instance",
		Description: "Run gokrazy's gok with the checked-in module cache, offline, from a prepared instance. " +
			"Takes gok's own arguments, for example " +
			"`--parent_dir deploy/appliance -i ze overwrite --full ze.img`. " +
			"`overwrite` builds from a prepared copy of the instance under tmp/, so the tracked deploy/appliance/ directory is never written.",
		Mode:    "offline",
		Section: registry.SectionTest,
	})

	// The command answers no payload: the program it runs writes its own
	// output. The document shape is declared so no shape is inherited, and it
	// renders nothing when the payload is nil.
	leroot.RegisterShape(name, command.ShapeDoc)

	// Every word after the name is the program's own command line, so a
	// trailing help word reaches the program and it prints its own help.
	leroot.RegisterForwarding(name, "gokrazy's gok")
	// gok compiles the appliance and writes its image, so the area declares
	// itself heavy and the main thread schedules it (leroot.HeavyLine).
	leroot.RegisterHeavy(name)
}

// Answer runs gok with args and answers its exit code. The payload is nil
// because gok writes its own progress and image: a build is a program, not a
// value for a pipe operator to render.
func Answer(args []string) (any, int) {
	root, err := lepath.Root()
	if err != nil {
		return nil, fail(err)
	}
	return nil, Run(root, args)
}
