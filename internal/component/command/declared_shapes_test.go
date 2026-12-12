package command

import (
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestRegisterDeclaredShapesWritesWhatStage1Restates holds the in-core channel
// of a compiled-in plugin's answer shapes to the declaration its Stage 1 message
// sends.
//
// VALIDATES: RegisterDeclaredShapes writes the three registries from a plugin's
// command declarations, names normalized as RegisterPluginShapes normalizes
// them; the Stage 1 restatement of the same declarations is accepted with no
// record under the plugin's name, so withdrawing the plugin leaves the in-core
// declaration in place; a shape spelling no AnswerShape names is refused and
// writes nothing; another in-tree value for the same path panics.
// PREVENTS: a builtin proxy's command resolving no shape in a process that never
// receives the plugin's Stage 1 message, and a plugin stop erasing a shape the
// daemon declared for the proxy it keeps serving.
func TestRegisterDeclaredShapesWritesWhatStage1Restates(t *testing.T) {
	const (
		rows = "show declared-shapes-probe rows"
		one  = "show declared-shapes-probe one"
		none = "show declared-shapes-probe none"
	)
	decls := []rpc.CommandDecl{
		{Name: rows, Shape: rpc.AnswerTypeTable, Columns: []string{"Name", " state "}, AddressFields: []string{"Peer"}},
		{Name: one, Shape: "doc"},
		{Name: none},
	}
	if err := RegisterDeclaredShapes(decls); err != nil {
		t.Fatalf("RegisterDeclaredShapes: %v", err)
	}

	requireRows := func(when string) {
		t.Helper()
		if shape, declared := ShapeForCommand(rows); !declared || shape != ShapeTab {
			t.Errorf("%s: %s = %v/%v, want tab/declared", when, rows, shape, declared)
		}
		columns := ColumnsForCommand(rows)
		if len(columns) != 1 || !slices.Equal(columns[0], ColumnOrder{"name", "state"}) {
			t.Errorf("%s: %s columns = %v, want [[name state]]", when, rows, columns)
		}
		if fields := AddressFieldsForCommand(rows); !slices.Equal(fields, []string{"peer"}) {
			t.Errorf("%s: %s address fields = %v, want [peer]", when, rows, fields)
		}
		if shape, declared := ShapeForCommand(one); !declared || shape != ShapeDoc {
			t.Errorf("%s: %s = %v/%v, want doc/declared", when, one, shape, declared)
		}
		if columns := ColumnsForCommand(one); len(columns) != 0 {
			t.Errorf("%s: %s columns = %v, want none", when, one, columns)
		}
		if fields := AddressFieldsForCommand(one); len(fields) != 0 {
			t.Errorf("%s: %s address fields = %v, want none", when, one, fields)
		}
		if shape, declared := ShapeForCommand(none); declared {
			t.Errorf("%s: %s declares no shape and resolves %v", when, none, shape)
		}
	}
	requireRows("after init")

	// The plugin's Stage 1 message restates the same declarations under its
	// name. declareFor answers an equal value with nil and records nothing.
	const owner = "declared-shapes-probe-plugin"
	shapes, err := PluginShapesFromDecls(decls)
	if err != nil {
		t.Fatalf("PluginShapesFromDecls: %v", err)
	}
	if err := RegisterPluginShapes(owner, shapes); err != nil {
		t.Fatalf("the Stage 1 restatement of the in-core declaration was refused: %v", err)
	}
	if wrote := shapeRegistry.ownerOf(rows); wrote != "" {
		t.Errorf("the restatement recorded %q as the writer of %s; the in-core declaration is the value", wrote, rows)
	}
	requireRows("after the Stage 1 restatement")

	UnregisterPluginShapes(owner)
	requireRows("after the plugin withdrew")

	const typo = "show declared-shapes-probe typo"
	err = RegisterDeclaredShapes([]rpc.CommandDecl{{Name: typo, Shape: "Doc"}})
	if err == nil {
		t.Fatal("a misspelled shape was accepted")
	}
	if !strings.Contains(err.Error(), `"Doc"`) {
		t.Errorf("refusal %q does not name the spelling", err)
	}
	if shape, declared := ShapeForCommand(typo); declared {
		t.Errorf("a refused declaration wrote %s = %v", typo, shape)
	}

	defer func() {
		recovered := recover()
		message, isString := recovered.(string)
		if !isString || !strings.HasPrefix(message, "BUG: ") {
			t.Errorf("another in-tree shape for %s answered %v, want a BUG panic", rows, recovered)
		}
	}()
	RegisterShape([]string{rows}, ShapeMap)
}
