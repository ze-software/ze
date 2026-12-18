package command

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

// VALIDATES: a registered column order comes back for the exact command path.
// PREVENTS: a declaration that is stored but never resolved, which would leave
// every table alphabetical while the registration call looks correct.
func TestRegisterColumnsRoundTrip(t *testing.T) {
	ResetColumnsForTest()
	t.Cleanup(ResetColumnsForTest)

	RegisterColumns([]string{"show bgp"}, ColumnOrder{"address", "state", "uptime"})

	orders := ColumnsForCommand("show bgp")
	if len(orders) != 1 {
		t.Fatalf("orders = %v, want one order", orders)
	}
	want := []string{"address", "state", "uptime"}
	if !slices.Equal(orders[0], want) {
		t.Errorf("order = %v, want %v", orders[0], want)
	}
	if got := ColumnsForCommand("show version"); got != nil {
		t.Errorf("undeclared command returned %v, want nil", got)
	}
}

// VALIDATES: registration normalizes whitespace, case, and empty names.
// PREVENTS: a declaration typed with an upper-case key or a stray space
// matching nothing, which would be silently inert (A-2).
func TestRegisterColumnsNormalizes(t *testing.T) {
	ResetColumnsForTest()
	t.Cleanup(ResetColumnsForTest)

	RegisterColumns([]string{"  Show   BGP  Health "}, ColumnOrder{" Address ", "", "STATE"})

	orders := ColumnsForCommand("show bgp health")
	if len(orders) != 1 {
		t.Fatalf("orders = %v, want one order", orders)
	}
	want := []string{"address", "state"}
	if !slices.Equal(orders[0], want) {
		t.Errorf("order = %v, want %v", orders[0], want)
	}
}

// VALIDATES: the longest registered command path wins, and a command with no
// declaration of its own inherits the nearest registered ancestor's.
// PREVENTS: a child command rendering with a parent's order when it declares
// its own (AC-7).
func TestColumnsForCommandLongestPrefix(t *testing.T) {
	ResetColumnsForTest()
	t.Cleanup(ResetColumnsForTest)

	RegisterColumns([]string{"show bgp"}, ColumnOrder{"parent"})
	RegisterColumns([]string{"show bgp peer list"}, ColumnOrder{"child"})

	tests := []struct {
		command string
		want    []string
	}{
		{command: "show bgp", want: []string{"parent"}},
		{command: "show bgp health", want: []string{"parent"}},
		{command: "show bgp peer list", want: []string{"child"}},
		{command: "show bgp peer list detail", want: []string{"child"}},
		{command: "show bgp peer listing", want: []string{"parent"}},
		{command: "show version", want: nil},
	}
	for _, tt := range tests {
		orders := ColumnsForCommand(tt.command)
		if tt.want == nil {
			if orders != nil {
				t.Errorf("%q: orders = %v, want nil", tt.command, orders)
			}
			continue
		}
		if len(orders) != 1 || !slices.Equal(orders[0], tt.want) {
			t.Errorf("%q: orders = %v, want %v", tt.command, orders, tt.want)
		}
	}
}

// VALIDATES: an empty declaration on a child blocks the parent's order.
// PREVENTS: a command with unrelated keys inheriting an order it never asked
// for, which R-1 names as the trap the pipe-filter registry already carries.
func TestColumnsForCommandEmptyBlocksInheritance(t *testing.T) {
	ResetColumnsForTest()
	t.Cleanup(ResetColumnsForTest)

	RegisterColumns([]string{"show bgp"}, ColumnOrder{"parent"})
	RegisterColumns([]string{"show bgp statistics"})

	if orders := ColumnsForCommand("show bgp statistics"); len(orders) != 0 {
		t.Errorf("orders = %v, want none: an empty declaration must block inheritance", orders)
	}
	if orders := ColumnsForCommand("show bgp statistics family"); len(orders) != 0 {
		t.Errorf("orders = %v, want none: the block must reach the child's own children", orders)
	}
	if orders := ColumnsForCommand("show bgp health"); len(orders) != 1 {
		t.Errorf("orders = %v, want the parent's order for a sibling that declares nothing", orders)
	}
}

// VALIDATES: a command declares one order per record shape.
// PREVENTS: the outer record and the peer rows of `show bgp` having to
// share one flat list, which no single list can express because both carry
// "uptime" in a different position.
func TestRegisterColumnsMultipleShapes(t *testing.T) {
	ResetColumnsForTest()
	t.Cleanup(ResetColumnsForTest)

	RegisterColumns([]string{"show bgp"},
		ColumnOrder{"address", "state", "uptime"},
		ColumnOrder{"router-id", "uptime", "peers"},
	)

	orders := ColumnsForCommand("show bgp")
	if len(orders) != 2 {
		t.Fatalf("orders = %v, want two orders", orders)
	}
	if !slices.Equal(orders[0], []string{"address", "state", "uptime"}) {
		t.Errorf("first order = %v", orders[0])
	}
	if !slices.Equal(orders[1], []string{"router-id", "uptime", "peers"}) {
		t.Errorf("second order = %v", orders[1])
	}
}

// declarationCase is one of the registries that hold a single declaration for
// each command path. Every case declares on declaredPath alone, so the three
// tests below read the same rule through four different value types.
//
// The four public registrars are the entry points a package declares through,
// so the tests drive them rather than the registry underneath.
type declarationCase struct {
	// name is what the conflict report calls this registry.
	name string
	// reset clears the registry before and after a case.
	reset func()
	// none declares NOTHING on declaredPath: the floor.
	none func()
	// one and other declare two DIFFERENT non-empty values on declaredPath.
	one   func()
	other func()
	// oneText and otherText are how a conflict report renders those two values.
	oneText   string
	otherText string
	// resolved renders what declaredPath resolves to, so a test compares the
	// answer without knowing the value type. It answers resolvedNothing for a
	// path that resolves to nothing at all.
	resolved func() string
}

const (
	// declaredPath is the command path every declaration case declares on. It
	// names no real command, so a case never reads a declaration an init() left
	// behind.
	declaredPath = "show test rows"

	// resolvedNothing is what a case's resolved() answers for a path that
	// resolves to no declaration at all.
	resolvedNothing = "none"
)

func declarationCases() []declarationCase {
	return []declarationCase{
		{
			name:      "answer shape",
			reset:     ResetShapesForTest,
			none:      func() { RegisterShape([]string{declaredPath}) },
			one:       func() { RegisterShape([]string{declaredPath}, ShapeTab) },
			other:     func() { RegisterShape([]string{declaredPath}, ShapeDoc) },
			oneText:   "tab",
			otherText: "doc",
			resolved: func() string {
				shape, declared := ShapeForCommand(declaredPath)
				if !declared {
					return resolvedNothing
				}
				return shape.String()
			},
		},
		{
			name:      "column order",
			reset:     ResetColumnsForTest,
			none:      func() { RegisterColumns([]string{declaredPath}) },
			one:       func() { RegisterColumns([]string{declaredPath}, ColumnOrder{"address", "state"}) },
			other:     func() { RegisterColumns([]string{declaredPath}, ColumnOrder{"state", "address"}) },
			oneText:   "[address state]",
			otherText: "[state address]",
			resolved: func() string {
				orders := ColumnsForCommand(declaredPath)
				if len(orders) == 0 {
					return resolvedNothing
				}
				return fmt.Sprint(orders[0])
			},
		},
		{
			name:      "address field list",
			reset:     ResetAddressFieldsForTest,
			none:      func() { RegisterAddressFields([]string{declaredPath}) },
			one:       func() { RegisterAddressFields([]string{declaredPath}, "peer") },
			other:     func() { RegisterAddressFields([]string{declaredPath}, "next-hop") },
			oneText:   "peer",
			otherText: "next-hop",
			resolved: func() string {
				fields := AddressFieldsForCommand(declaredPath)
				if len(fields) == 0 {
					return resolvedNothing
				}
				return strings.Join(fields, " ")
			},
		},
		{
			name:  "pipe filter set",
			reset: ResetPipeFiltersForTest,
			none:  func() { RegisterPipeFilters([]string{declaredPath}) },
			one: func() {
				RegisterPipeFilters([]string{declaredPath}, PipeFilter{Name: "peer", Description: "Filter by peer", Argument: ArgText})
			},
			other: func() {
				RegisterPipeFilters([]string{declaredPath}, PipeFilter{Name: "family", Description: "Filter by family", Argument: ArgText})
			},
			oneText:   "peer",
			otherText: "family",
			resolved: func() string {
				filters := PipeFiltersForCommand(declaredPath)
				if len(filters) == 0 {
					return resolvedNothing
				}
				return filters[0].Name
			},
		},
		{
			name:  "command failures",
			reset: ResetFailuresForTest,
			none:  func() { RegisterFailures([]string{declaredPath}) },
			one: func() {
				RegisterFailures([]string{declaredPath}, CommandFailure{Message: "first failure", Fix: "ze show status"})
			},
			other: func() {
				RegisterFailures([]string{declaredPath}, CommandFailure{Message: "second failure", Fix: "ze show status"})
			},
			oneText:   "first failure",
			otherText: "second failure",
			resolved: func() string {
				failures := FailuresForCommand(declaredPath)
				if len(failures) == 0 {
					return resolvedNothing
				}
				return failures[0].Message
			},
		},
	}
}

// VALIDATES: AC-2. Two packages declaring two DIFFERENT non-empty values for
// one command path panic, and the report names the registry, the path and both
// values.
// PREVENTS: the last package to run its init() deciding what a command's answer
// holds, which is how a child of `show bgp` came to resolve to a shape neither package
// can predict.
func TestRegisterConflictPanics(t *testing.T) {
	for _, tt := range declarationCases() {
		t.Run(tt.name, func(t *testing.T) {
			tt.reset()
			t.Cleanup(tt.reset)

			tt.one()

			defer func() {
				raised := recover()
				if raised == nil {
					t.Fatalf("%s: a second, different declaration for %q did not panic", tt.name, declaredPath)
				}
				report, isText := raised.(string)
				if !isText {
					t.Fatalf("%s: panicked with %T, want the BUG report as a string", tt.name, raised)
				}
				for _, want := range []string{"BUG:", tt.name, declaredPath, tt.oneText, tt.otherText} {
					if !strings.Contains(report, want) {
						t.Errorf("%s: report %q does not name %q", tt.name, report, want)
					}
				}
			}()

			tt.other()
		})
	}
}

// VALIDATES: AC-1. An EMPTY declaration is a floor rather than a claim, so a
// non-empty declaration wins whatever the order the two are registered in.
// PREVENTS: the empty declaration the BGP peer command plugin puts on every
// child of `show bgp` erasing the `tab` a sibling command plugin declares for
// a child of `show bgp`, which package initialization order alone decided before.
func TestRegisterEmptyThenNonEmpty(t *testing.T) {
	for _, tt := range declarationCases() {
		t.Run(tt.name, func(t *testing.T) {
			tt.reset()
			t.Cleanup(tt.reset)

			tt.none()
			tt.one()
			if got := tt.resolved(); got != tt.oneText {
				t.Errorf("%s: empty then non-empty resolved to %q, want %q", tt.name, got, tt.oneText)
			}

			tt.reset()

			tt.one()
			tt.none()
			if got := tt.resolved(); got != tt.oneText {
				t.Errorf("%s: non-empty then empty resolved to %q, want %q", tt.name, got, tt.oneText)
			}
		})
	}
}

// VALIDATES: AC-3. One declaration made twice is a no-op, never a conflict.
// PREVENTS: the conflict guard firing on a package that restates its own
// declaration, which would make a correct registration stop the daemon.
func TestRegisterIdenticalIsNoOp(t *testing.T) {
	for _, tt := range declarationCases() {
		t.Run(tt.name, func(t *testing.T) {
			tt.reset()
			t.Cleanup(tt.reset)

			defer func() {
				if raised := recover(); raised != nil {
					t.Fatalf("%s: an identical second declaration panicked: %v", tt.name, raised)
				}
			}()

			tt.one()
			tt.one()
			if got := tt.resolved(); got != tt.oneText {
				t.Errorf("%s: resolved to %q, want %q", tt.name, got, tt.oneText)
			}
		})
	}
}

// VALIDATES: RegisterChildBoundary confines a parent command's declared pipe
// filters to the parent alone, never leaking them to child branches or to a
// one-word tail such as `show bgp ipv4`.
// PREVENTS: registering `| capabilities` or `| statistics` on `show bgp`
// leaking those pipe operations onto a family word or onto unrelated children
// such as `show bgp health` or `show bgp peer list`.
func TestRegisterChildBoundaryStopsPipeFilterInheritance(t *testing.T) {
	restoreFilters := pipeFilterRegistry.emptyForTest()
	t.Cleanup(restoreFilters)
	restoreShapes := shapeRegistry.emptyForTest()
	t.Cleanup(restoreShapes)
	restoreColumns := columnRegistry.emptyForTest()
	t.Cleanup(restoreColumns)
	restoreValues := tableCellRegistry.emptyForTest()
	t.Cleanup(restoreValues)
	restoreAddr := addressFieldRegistry.emptyForTest()
	t.Cleanup(restoreAddr)
	restoreAliases := aliasRegistry.emptyForTest()
	t.Cleanup(restoreAliases)

	RegisterChildBoundary("show bgp")
	RegisterPipeFilters([]string{"show bgp"},
		PipeFilter{Name: "capabilities", Description: "Show peer capabilities", Argument: ArgNone},
		PipeFilter{Name: "statistics", Description: "Show peer statistics", Argument: ArgNone},
	)
	RegisterPipeFilters([]string{"show bgp peer detail"},
		PipeFilter{Name: "capabilities", Description: "Show peer capabilities", Argument: ArgNone},
	)

	if got := PipeFiltersForCommand("show bgp"); len(got) != 2 {
		t.Fatalf("show bgp filters = %v, want 2", got)
	}
	if got := PipeFiltersForCommand("show bgp ipv4"); len(got) != 0 {
		t.Errorf("show bgp ipv4 filters = %v, want none: a one-word tail meets the child floor", got)
	}
	if got := PipeFiltersForCommand("show bgp health"); len(got) != 0 {
		t.Errorf("show bgp health filters = %v, want none across child boundary", got)
	}
	if got := PipeFiltersForCommand("show bgp peer list"); len(got) != 0 {
		t.Errorf("show bgp peer list filters = %v, want none across child boundary", got)
	}
	if got := PipeFiltersForCommand("show bgp peer detail"); len(got) != 1 || got[0].Name != "capabilities" {
		t.Errorf("show bgp peer detail filters = %v, want own declared [capabilities]", got)
	}
}

// ownedProbePath is the one command path the owner-record tests below declare on.
const ownedProbePath = "show p"

// newOwnedProbeRegistry is a declaration registry of string lists, empty when
// the list is, as the column-order and address-field registries are.
func newOwnedProbeRegistry() *declarationRegistry[[]string] {
	return newDeclarationRegistry("probe", func(v []string) bool { return len(v) == 0 })
}

// requireWriter asks ownerOf about ownedProbePath many times and requires want
// each time. A registry that answers from a walk of a map names one of two
// owners at random, so one question could pass by chance.
func requireWriter(t *testing.T, registry *declarationRegistry[[]string], want string) {
	t.Helper()
	for range 64 {
		if got := registry.ownerOf(ownedProbePath); got != want {
			t.Fatalf("ownerOf(%q) = %q, want %q", ownedProbePath, got, want)
		}
	}
}

// requireHeld requires ownedProbePath to hold want, a declaration of its own.
func requireHeld(t *testing.T, registry *declarationRegistry[[]string], want []string) {
	t.Helper()
	got, found := registry.get(ownedProbePath)
	if !found {
		t.Fatalf("%q holds no declaration, want %q", ownedProbePath, want)
	}
	if !slices.Equal(got, want) {
		t.Fatalf("%q holds %q, want %q", ownedProbePath, got, want)
	}
}

// requireUndeclared requires ownedProbePath to hold no declaration and no writer.
func requireUndeclared(t *testing.T, registry *declarationRegistry[[]string]) {
	t.Helper()
	if got, found := registry.get(ownedProbePath); found {
		t.Fatalf("%q still holds %q after every owner withdrew", ownedProbePath, got)
	}
	requireWriter(t, registry, "")
}

// VALIDATES: AC-21. Two owners outside this repository write on one path, the
// first a floor and the second a value. The path holds the value of the owner
// that wrote it last, ownerOf names that owner every time it is asked, and
// each owner's withdraw takes back its own write alone, whichever owner leaves
// first: the floor's owner leaving keeps the value, the value's owner leaving
// gives the floor back under its owner, and once both left the path is
// undeclared. Another owner restating a value an owner wrote is refused, naming
// the path and the owner that wrote it, as pluginPipeFilterCollision refuses it:
// only a compiled-in declaration's equal value is a restatement. A floor
// declared under a path another owner holds stays when that owner leaves, and
// a compiled-in floor outlives every owner, which no owner name withdraws.
// PREVENTS: a plugin's stop deleting the live declaration of a plugin still
// running (the floor's owner recorded "nothing held before" and deleted the
// path), an unowned floor left behind after both owners withdrew, ownerOf
// answering one of two owners at random, and an equal value restated with no
// record, which the first owner's withdraw then deletes from under the second.
func TestDeclarationWithdrawKeepsALaterOwnersValue(t *testing.T) {
	t.Run("the floor's owner withdraws first", func(t *testing.T) {
		registry := newOwnedProbeRegistry()
		if err := registry.declareFor("a", ownedProbePath, nil); err != nil {
			t.Fatalf("owner a's floor refused: %v", err)
		}
		if err := registry.declareFor("b", ownedProbePath, []string{"x"}); err != nil {
			t.Fatalf("owner b's value over a's floor refused: %v", err)
		}
		requireWriter(t, registry, "b")

		registry.withdraw("a")
		requireHeld(t, registry, []string{"x"})
		requireWriter(t, registry, "b")

		registry.withdraw("b")
		requireUndeclared(t, registry)
	})

	t.Run("the value's owner withdraws first", func(t *testing.T) {
		registry := newOwnedProbeRegistry()
		if err := registry.declareFor("a", ownedProbePath, nil); err != nil {
			t.Fatalf("owner a's floor refused: %v", err)
		}
		if err := registry.declareFor("b", ownedProbePath, []string{"x"}); err != nil {
			t.Fatalf("owner b's value over a's floor refused: %v", err)
		}
		requireWriter(t, registry, "b")

		registry.withdraw("b")
		requireHeld(t, registry, []string{})
		requireWriter(t, registry, "a")

		registry.withdraw("a")
		requireUndeclared(t, registry)
	})

	t.Run("another owner's equal value is refused", func(t *testing.T) {
		registry := newOwnedProbeRegistry()
		if err := registry.declareFor("a", ownedProbePath, []string{"x"}); err != nil {
			t.Fatalf("owner a's value refused: %v", err)
		}
		err := registry.declareFor("b", ownedProbePath, []string{"x"})
		if err == nil {
			t.Fatalf("owner b restating owner a's value on %q was accepted", ownedProbePath)
		}
		for _, want := range []string{`"show p"`, `plugin "a"`} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("refusal %q does not name %s", err, want)
			}
		}
		requireWriter(t, registry, "a")

		registry.withdraw("b")
		requireHeld(t, registry, []string{"x"})
		registry.withdraw("a")
		requireUndeclared(t, registry)
	})

	t.Run("a floor another owner declared under a held path survives", func(t *testing.T) {
		for _, held := range [][]string{nil, {"x"}} {
			registry := newOwnedProbeRegistry()
			if err := registry.declareFor("a", ownedProbePath, held); err != nil {
				t.Fatalf("owner a's declaration %q refused: %v", held, err)
			}
			if err := registry.declareFor("b", ownedProbePath, nil); err != nil {
				t.Fatalf("owner b's floor under %q refused: %v", held, err)
			}
			requireHeld(t, registry, held)
			requireWriter(t, registry, "a")

			registry.withdraw("a")
			requireHeld(t, registry, []string{})
			requireWriter(t, registry, "b")
			registry.withdraw("b")
			requireUndeclared(t, registry)
		}
	})

	t.Run("a compiled-in floor returns once every owner withdrew", func(t *testing.T) {
		registry := newOwnedProbeRegistry()
		registry.declare([]string{ownedProbePath}, nil)
		if err := registry.declareFor("a", ownedProbePath, nil); err != nil {
			t.Fatalf("owner a's floor refused: %v", err)
		}
		if err := registry.declareFor("b", ownedProbePath, []string{"x"}); err != nil {
			t.Fatalf("owner b's value over the floors refused: %v", err)
		}
		registry.withdraw("a")
		requireHeld(t, registry, []string{"x"})
		registry.withdraw("b")
		requireHeld(t, registry, []string{})
		requireWriter(t, registry, "")
		registry.withdraw("")
		requireHeld(t, registry, []string{})
	})

	t.Run("a declaration under no owner name is refused", func(t *testing.T) {
		registry := newOwnedProbeRegistry()
		err := registry.declareFor("", ownedProbePath, []string{"x"})
		if err == nil {
			t.Fatalf("a declaration on %q under no plugin name was accepted", ownedProbePath)
		}
		if !strings.Contains(err.Error(), `"show p"`) {
			t.Errorf("refusal %q does not name the path", err)
		}
		requireUndeclared(t, registry)
	})

	t.Run("a compiled-in declaration's equal value is a restatement", func(t *testing.T) {
		registry := newOwnedProbeRegistry()
		registry.declare([]string{ownedProbePath}, []string{"x"})
		if err := registry.declareFor("a", ownedProbePath, []string{"x"}); err != nil {
			t.Fatalf("owner a restating the compiled-in value refused: %v", err)
		}
		requireWriter(t, registry, "")

		registry.withdraw("a")
		requireHeld(t, registry, []string{"x"})
	})
}
