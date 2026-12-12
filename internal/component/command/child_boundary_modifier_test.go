package command

import (
	"errors"
	"testing"
)

// probeCommand is the command whose child boundary the tests below read.
const probeCommand = "show probe"

// probeGroupCommand builds `show probe` as the model's command tree holds a
// command with a repeat group `label <key> <value>` and no leaf of its own,
// shaped like `show metrics`.
func probeGroupCommand(t *testing.T) *Node {
	t.Helper()
	mandatory := ArgOptions{Mandatory: true}
	key, err := NewStringArg("key", nil, nil, mandatory)
	if err != nil {
		t.Fatalf("build a definition: %v", err)
	}
	value, err := NewStringArg("value", nil, nil, mandatory)
	if err != nil {
		t.Fatalf("build a definition: %v", err)
	}
	return &Node{
		Name:       "probe",
		WireMethod: "test:probe",
		Children: map[string]*Node{
			"label": {Name: "label", Modifier: ModifierRepeat, ModifierOrder: 1, ArgDefs: []ArgDef{key, value}},
		},
	}
}

// probeBoundaryFixture empties every registry a child boundary confines,
// declares a shape, a column order and one pipe filter on `show probe`, and
// installs its child boundary with no argument predicate.
func probeBoundaryFixture(t *testing.T) {
	t.Helper()
	t.Cleanup(pipeFilterRegistry.emptyForTest())
	t.Cleanup(shapeRegistry.emptyForTest())
	t.Cleanup(columnRegistry.emptyForTest())
	t.Cleanup(tableColumnValues.emptyForTest())
	t.Cleanup(tableColumnLabels.emptyForTest())
	t.Cleanup(addressFieldRegistry.emptyForTest())
	t.Cleanup(aliasRegistry.emptyForTest())

	RegisterChildBoundary(probeCommand, nil)
	RegisterShape([]string{probeCommand}, ShapeTab)
	RegisterColumns([]string{probeCommand}, ColumnOrder{"line"})
	RegisterPipeFilters([]string{probeCommand},
		PipeFilter{Name: "probes", Description: "Show every probe", Argument: ArgNone},
	)
}

// keepsProbeDeclarations reports whether line resolves to the declarations of
// `show probe`: its shape, its column order and its pipe filter.
func keepsProbeDeclarations(t *testing.T, line string) bool {
	t.Helper()
	shape, declared := ShapeForCommand(line)
	if !declared || shape != ShapeTab {
		return false
	}
	columns := ColumnsForCommand(line)
	if len(columns) != 1 || len(columns[0]) != 1 || columns[0][0] != "line" {
		return false
	}
	filters := PipeFiltersForCommand(line)
	return len(filters) == 1 && filters[0].Name == "probes"
}

// meetsProbeFloor reports whether line resolves to the empty child floor of
// `show probe`: no shape, no column order and no pipe filter.
func meetsProbeFloor(t *testing.T, line string) bool {
	t.Helper()
	if _, declared := ShapeForCommand(line); declared {
		return false
	}
	if columns := ColumnsForCommand(line); len(columns) != 0 {
		return false
	}
	return len(PipeFiltersForCommand(line)) == 0
}

// VALIDATES: a word a `ze:modifier` group of a child-boundary parent claims
// (the group's keyword, typed once or repeated, in any case) is the parent's
// own grammar, so the line keeps the parent's shape, columns and pipe filters
// with no declaration made on the group; a word no group claims still meets
// the child floor.
// PREVENTS: a modifier group declared on as if it were a command
// (`show metrics label`), and the child floor hiding a command's declarations
// from a line that types one of its groups.
func TestChildBoundaryKeepsModifierGroupWithParent(t *testing.T) {
	probeBoundaryFixture(t)
	claims := ModifierClaimsOf(probeGroupCommand(t))
	withModifierClaimSource(t, func(path string) (ModifierClaims, error) {
		if path != probeCommand {
			return ModifierClaims{}, nil
		}
		return claims, nil
	})

	for _, line := range []string{
		probeCommand,
		"show probe label a b",
		"show probe label a b label c d",
		"show probe LABEL a b",
		"show probe label a",
	} {
		if !keepsProbeDeclarations(t, line) {
			t.Errorf("%q: want the declarations of show probe, the group's words are its own grammar", line)
		}
	}
	for _, line := range []string{"show probe other", "show probe other label a b", "show probe a label"} {
		if !meetsProbeFloor(t, line) {
			t.Errorf("%q: want the child floor, no group claims the first word", line)
		}
	}
}

// VALIDATES: the guards of claimedByParentGroup: with no model source, or a
// model that cannot answer, no word is claimed and every word below the
// boundary meets the child floor, as before the model was read.
// PREVENTS: a model that cannot answer exposing a parent's declarations to a
// child branch it cannot tell from a group.
func TestChildBoundaryFloorWithoutModelClaims(t *testing.T) {
	probeBoundaryFixture(t)

	t.Run("no source", func(t *testing.T) {
		withModifierClaimSource(t, nil)
		if !meetsProbeFloor(t, "show probe label a b") {
			t.Error("with no model source the group keyword must meet the child floor")
		}
	})
	t.Run("the source fails", func(t *testing.T) {
		withModifierClaimSource(t, func(string) (ModifierClaims, error) {
			return ModifierClaims{}, errors.New("model not loaded")
		})
		if !meetsProbeFloor(t, "show probe label a b") {
			t.Error("with a failing model source the group keyword must meet the child floor")
		}
	})
	if !keepsProbeDeclarations(t, probeCommand) {
		t.Error("the parent itself must keep its declarations whatever the source answers")
	}
}
