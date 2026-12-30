// Design: docs/architecture/config/yang-config-design.md -- "Refining a grouping", read a second way for the oracle.
// Related: equivalence_test.go -- resolveTextOracle, which applies these refines

package yangglue

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"

	gyang "github.com/openconfig/goyang/pkg/yang"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// textRefines applies to goyang's entries the refine statements goyang parses
// and drops. It is written apart from the compiler's own refine step and MUST
// NOT call it: the equivalence test compares the two.
//
// It walks from the root of each module down and carries the refines whose
// target is still below. The compiler starts at the deepest node instead, and
// looks each target up from the node that holds the uses.
type textRefines struct {
	extensions map[*gyang.Statement]*gyang.Module
	reached    map[*gyang.Statement]bool
	errs       []error
}

// pendingRefine is one refine statement on its way down to its target.
type pendingRefine struct {
	statement *gyang.Statement
	steps     []string // the part of the target path not walked yet
	matched   *bool
}

// applyTextRefines refines the entries of modules, which goyang has processed.
// It models the properties the shipped modules refine, and answers an error for
// anything else, so a property nobody compares can never read as equal.
//
// RFC 7950 Section 7.13: "The effect of a "uses" reference to a grouping is
// that the nodes defined by the grouping are copied into the current schema
// tree and are then updated according to the "refine" and "augment"
// statements."
func applyTextRefines(modules *gyang.Modules) error {
	r := &textRefines{extensions: oracleExtensionSources(modules), reached: make(map[*gyang.Statement]bool)}
	for _, name := range oracleNames(modules) {
		r.visit(gyang.ToEntry(modules.Modules[name]), nil)
	}
	for _, group := range [...]map[string]*gyang.Module{modules.Modules, modules.SubModules} {
		for _, name := range slices.Sorted(maps.Keys(group)) {
			r.requireReached(group[name].Statement())
		}
	}
	return errors.Join(r.errs...)
}

// visit refines the children of entry. inherited holds the refines written
// above entry, the outermost first, and those entry's own uses carry follow it.
func (r *textRefines) visit(entry *gyang.Entry, inherited []pendingRefine) {
	written := r.written(entry.Node, make(map[*gyang.Module]bool))
	for _, augment := range entry.Augmented {
		written = append(written, r.written(augment.Node, make(map[*gyang.Module]bool))...)
	}
	pending := slices.Concat(inherited, written)

	children := make([]*gyang.Entry, 0, len(entry.Dir))
	for _, name := range slices.Sorted(maps.Keys(entry.Dir)) {
		children = append(children, entry.Dir[name])
	}
	if entry.RPC != nil {
		for _, section := range [...]*gyang.Entry{entry.RPC.Input, entry.RPC.Output} {
			if section != nil {
				children = append(children, section)
			}
		}
	}
	for _, child := range children {
		var below, here []pendingRefine
		for _, refine := range pending {
			if refine.steps[0] != child.Name {
				continue
			}
			if len(refine.steps) == 1 {
				here = append(here, refine)
				continue
			}
			refine.steps = refine.steps[1:]
			below = append(below, refine)
		}
		// A grouping is refined where it is used before the grouping that uses
		// it is copied on, so the outermost refine is the last to write.
		for _, refine := range slices.Backward(here) {
			*refine.matched = true
			r.apply(refine.statement, child)
		}
		r.visit(child, below)
	}
	for _, refine := range written {
		if !*refine.matched {
			r.fail(refine.statement, "matched no node under "+entry.Path())
		}
	}
}

// written answers the refines of the uses statements directly under scope, the
// ones that would write last first: a uses before the uses its grouping holds
// at its own top level, whose nodes land in the same place.
func (r *textRefines) written(scope gyang.Node, included map[*gyang.Module]bool) []pendingRefine {
	var found []pendingRefine
	if module, ok := scope.(*gyang.Module); ok {
		for _, include := range module.Include {
			if include.Module != nil && !included[include.Module] {
				included[include.Module] = true
				found = append(found, r.written(include.Module, included)...)
			}
		}
	}
	for _, uses := range textUses(scope) {
		for _, refine := range slices.Backward(uses.Refine) {
			statement := refine.Statement()
			r.reached[statement] = true
			steps := strings.Split(refine.Name, "/")
			for index, step := range steps {
				if _, local, prefixed := strings.Cut(step, ":"); prefixed {
					steps[index] = local
				}
			}
			found = append(found, pendingRefine{statement: statement, steps: steps, matched: new(bool)})
		}
		grouping := gyang.FindGrouping(uses, uses.Name, make(map[string]bool))
		if grouping == nil {
			r.fail(uses.Statement(), "names no grouping")
			continue
		}
		found = append(found, r.written(grouping, included)...)
	}
	return found
}

// textUses answers the uses statements written directly under node, for every
// statement RFC 7950 lets hold one.
func textUses(node gyang.Node) []*gyang.Uses {
	switch scope := node.(type) {
	case *gyang.Module:
		return scope.Uses
	case *gyang.Grouping:
		return scope.Uses
	case *gyang.Container:
		return scope.Uses
	case *gyang.List:
		return scope.Uses
	case *gyang.Case:
		return scope.Uses
	case *gyang.Input:
		return scope.Uses
	case *gyang.Output:
		return scope.Uses
	case *gyang.Notification:
		return scope.Uses
	case *gyang.Augment:
		return scope.Uses
	}
	return nil
}

// apply writes one refine statement to its target. Copies of an entry share
// their slices, so each slice is replaced and never written through.
//
// RFC 7950 Section 7.13.2: "A leaf or choice node may get a default value, or a
// new default value if it already had one." "Any node may get a specialized
// "description" string." "Any node can get refined extensions, if the extension
// allows refinement."
func (r *textRefines) apply(refine *gyang.Statement, target *gyang.Entry) {
	replaced := make(map[string]bool)
	var extensions []*gyang.Statement
	for _, property := range refine.SubStatements() {
		switch {
		case property.Keyword == "description":
			target.Description = property.Argument
		case property.Keyword == "default":
			target.Default = []string{property.Argument}
		case property.Keyword == "mandatory":
			switch property.Argument {
			case "true":
				target.Mandatory = gyang.TSTrue
			case "false":
				target.Mandatory = gyang.TSFalse
			default:
				r.fail(refine, "carries mandatory "+property.Argument+", want true or false")
			}
		case strings.Contains(property.Keyword, ":"):
			replaced[r.extensionName(property)] = true
			extensions = append(extensions, property)
		default:
			r.fail(refine, "carries "+property.Keyword+", which the oracle does not model: add it to apply")
		}
	}
	if len(extensions) == 0 {
		return
	}
	kept := make([]*gyang.Statement, 0, len(target.Exts)+len(extensions))
	for _, held := range target.Exts {
		if !replaced[r.extensionName(held)] {
			kept = append(kept, held)
		}
	}
	kept = append(kept, extensions...)
	target.Exts = kept
}

// extensionName answers the declaring module and the name of an extension, so
// two modules that import it under different prefixes name the same one.
func (r *textRefines) extensionName(statement *gyang.Statement) string {
	alias, name, _ := strings.Cut(statement.Keyword, ":")
	scope := r.extensions[statement]
	if scope == nil {
		r.fail(statement, "is an extension of no known module")
		return statement.Keyword
	}
	declaring := gyang.FindModuleByPrefix(scope, alias)
	if declaring == nil {
		r.fail(statement, "has a prefix that names no module")
		return statement.Keyword
	}
	return textOwner(declaring) + ":" + name
}

// requireReached fails on a refine the walk never met, and on a deviation. A
// deviation reads the refined property, and goyang applied it before these
// refines. A grouping may go unused, so a refine inside one is not required.
func (r *textRefines) requireReached(statement *gyang.Statement) {
	switch statement.Keyword {
	case "grouping":
		return
	case "deviation":
		r.fail(statement, "would apply before the refines: teach the oracle that order first")
		return
	case "refine":
		if !r.reached[statement] {
			r.fail(statement, "was never reached by the oracle")
		}
		return
	}
	for _, child := range statement.SubStatements() {
		r.requireReached(child)
	}
}

func (r *textRefines) fail(statement *gyang.Statement, reason string) {
	r.errs = append(r.errs, fmt.Errorf("%s: %s %q %s", statement.Location(), statement.Keyword, statement.Argument, reason))
}

const textRefineFixture = `module text-refine {
	yang-version 1.1;
	namespace "urn:ze:test:text-refine";
	prefix t;
	extension help { argument text; }
	extension mark;
	grouping inner {
		leaf a { type string; default "declared"; description "declared text"; t:help "declared help"; t:mark; }
		leaf b { type string; mandatory true; description "declared b"; }
		container box;
		choice pick { case first { leaf f { type string; } } }
	}
	grouping middle {
		uses inner {
			refine a { default "middle"; description "middle text"; t:help "middle help"; }
			refine b { description "middle b"; }
		}
	}
	container plain { uses inner; }
	container nested {
		uses middle {
			refine a { description "outer text"; t:help "outer help"; }
			refine b { mandatory false; }
		}
	}
	container deep { uses inner { refine pick/first/f { default "deep"; } } }
	container grafted;
	augment "/t:grafted" { uses inner { refine a { default "grafted"; } } }
	%s
}`

// TestTextOracleAppliesRefines reads the oracle against values written here, so
// the expected side of the equivalence test is itself checked.
// VALIDATES: a refine reaches the one use that carries it, an outer refine wins
// over an inner one property by property, and an extension replaces only itself.
// PREVENTS: an oracle that is wrong the way the compiler is wrong.
func TestTextOracleAppliesRefines(t *testing.T) {
	modules, err := resolveTextOracle([]*sourceFile{{path: "text-refine.yang", text: fmt.Sprintf(textRefineFixture, "")}})
	require.NoError(t, err)
	root := gyang.ToEntry(modules.Modules["text-refine"])
	for _, want := range []struct {
		holder, defaultValue, description string
		extensions                        []string
		siblingDescription                string
		siblingMandatory                  gyang.TriState
	}{
		{"plain", "declared", "declared text", []string{"t:help declared help", "t:mark "}, "declared b", gyang.TSTrue},
		{"nested", "middle", "outer text", []string{"t:mark ", "t:help outer help"}, "middle b", gyang.TSFalse},
		{"deep", "declared", "declared text", []string{"t:help declared help", "t:mark "}, "declared b", gyang.TSTrue},
		{"grafted", "grafted", "declared text", []string{"t:help declared help", "t:mark "}, "declared b", gyang.TSTrue},
	} {
		t.Run(want.holder, func(t *testing.T) {
			holder := root.Dir[want.holder]
			require.NotNil(t, holder)
			leaf := holder.Dir["a"]
			require.NotNil(t, leaf)
			assert.Equal(t, []string{want.defaultValue}, leaf.Default)
			assert.Equal(t, want.description, leaf.Description)
			var extensions []string
			for _, statement := range leaf.Exts {
				extensions = append(extensions, statement.Keyword+" "+statement.Argument)
			}
			assert.Equal(t, want.extensions, extensions)
			assert.Equal(t, want.siblingDescription, holder.Dir["b"].Description)
			assert.Equal(t, want.siblingMandatory, holder.Dir["b"].Mandatory)
		})
	}
	assert.Equal(t, []string{"deep"}, root.Dir["deep"].Dir["pick"].Dir["first"].Dir["f"].Default)
	assert.Empty(t, root.Dir["plain"].Dir["pick"].Dir["first"].Dir["f"].Default)
}

// TestTextOracleRefusesWhatItDoesNotModel gives the oracle each statement it
// would otherwise compare without having applied it.
// VALIDATES: such a statement is an error that names it.
// PREVENTS: the equivalence test passing over a refine neither side applied.
func TestTextOracleRefusesWhatItDoesNotModel(t *testing.T) {
	for _, refused := range []struct{ name, statement, message string }{
		{"property", `container x { uses inner { refine box { presence "present"; } } }`, "carries presence"},
		{"target", `container x { uses inner { refine absent { description "x"; } } }`, "matched no node"},
		{"deviation", `deviation "/t:plain/t:b" { deviate add { default "x"; } }`, "would apply before the refines"},
	} {
		t.Run(refused.name, func(t *testing.T) {
			_, err := resolveTextOracle([]*sourceFile{{path: "text-refine.yang", text: fmt.Sprintf(textRefineFixture, refused.statement)}})
			require.ErrorContains(t, err, refused.message)
		})
	}
}
