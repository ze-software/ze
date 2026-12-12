// Design: docs/architecture/api/commands.md — per-command answer shape
// Related: ../answer_shape.go — RegisterDeclaredShapes, the in-core declaration this checks

package commandtest

import (
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// RequireDeclaredShapesInCore holds a compiled-in plugin whose commands the
// daemon also serves through a builtin proxy to declaring, in its own init(),
// the answer shapes its Stage 1 declarations name (command.RegisterDeclaredShapes).
//
// The test binary runs no Stage 1, so every shape it finds was declared in-core.
// For each declaration that names a shape, the registries answer that shape,
// its column order and its address fields. The Stage 1 restatement of the same
// declarations is accepted, and withdrawing it leaves every value in place.
//
// The restatement is made under an owner name of the test's own, so it never
// withdraws what another test of the package declared under the plugin's name.
// declareFor records nothing for an equal value, so the owner is not read.
//
// A plugin whose declarations name no shape fails here: a check that found
// nothing to compare proves nothing.
func RequireDeclaredShapesInCore(t *testing.T, decls []rpc.CommandDecl) {
	t.Helper()

	declared, err := command.PluginShapesFromDecls(decls)
	if err != nil {
		t.Fatalf("the plugin's declarations hold a shape Stage 1 refuses: %v", err)
	}
	if len(declared) == 0 {
		t.Fatal("the plugin's declarations name no answer shape, so there is nothing declared in-core to check")
	}

	requireDeclared := func(when string) {
		t.Helper()
		for _, declaration := range declared {
			path := declaration.Command
			if shape, found := command.ShapeForCommand(path); !found || shape != declaration.Shape {
				t.Errorf("%s: %q resolves %v/%v, want %v declared from the plugin's own init()", when, path, shape, found, declaration.Shape)
			}
			columns := command.ColumnsForCommand(path)
			want := lowered(declaration.Columns)
			switch {
			case len(want) == 0 && len(columns) != 0:
				t.Errorf("%s: %q resolves columns %v and declares none", when, path, columns)
			case len(want) > 0 && (len(columns) != 1 || !slices.Equal([]string(columns[0]), want)):
				t.Errorf("%s: %q resolves columns %v, want [%v]", when, path, columns, want)
			}
			if fields := command.AddressFieldsForCommand(path); !slices.Equal(fields, lowered(declaration.AddressFields)) {
				t.Errorf("%s: %q resolves address fields %v, want %v", when, path, fields, declaration.AddressFields)
			}
		}
	}
	requireDeclared("before any Stage 1")

	owner := "commandtest:" + t.Name()
	if err := command.RegisterPluginShapes(owner, declared); err != nil {
		t.Fatalf("the Stage 1 restatement of the in-core declaration was refused: %v", err)
	}
	requireDeclared("after the Stage 1 restatement")

	command.UnregisterPluginShapes(owner)
	requireDeclared("after the plugin withdrew")
}

// lowered answers names in the one spelling the registries store them under,
// lowercase with no surrounding space, dropping a name that is only space.
func lowered(names []string) []string {
	out := make([]string, 0, len(names))
	for _, name := range names {
		if name = strings.ToLower(strings.TrimSpace(name)); name != "" {
			out = append(out, name)
		}
	}
	return out
}
