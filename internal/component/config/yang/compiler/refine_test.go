// Design: docs/architecture/config/yang-config-design.md -- a use of a grouping can refine its nodes
// Related: refine.go -- the refines these tests resolve through the production loader

package compiler

import (
	"os"
	"testing"

	gyang "github.com/openconfig/goyang/pkg/yang"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	configyang "github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/config/yang/model"
)

// refineGrouping is the grouping every table below refines.
const refineGrouping = `
	yang-version 1.1; prefix r;
	import ze-extensions { prefix ze; }
	feature extra;
	grouping g {
		leaf a { type string; default "old"; description "old text"; reference "old reference"; ze:help "old help"; ze:listener; }
		leaf required { type string; }
		leaf-list many { type string; default "one"; must "true()"; }
		list rows { key "id"; leaf id { type string; } }
		container box { leaf inside { type string; } }
		choice pick { case first { leaf f { type string; } } case second { leaf s { type string; } } }
	}
`

// refineLoader loads the extension module beside texts and resolves them.
func refineLoader(t *testing.T, texts ...string) (*Loader, *configyang.Resolved, error) {
	t.Helper()
	extensions, err := os.ReadFile("../coreyang/ze-extensions.yang")
	require.NoError(t, err)
	loader := NewLoader()
	require.NoError(t, loader.AddModuleFromText("ze-extensions.yang", string(extensions)))
	for index, text := range texts {
		require.NoError(t, loader.AddModuleFromText("module-"+string(rune('a'+index))+".yang", text))
	}
	resolved, err := loader.Resolve()
	return loader, resolved, err
}

// TestRefineAppliesEverySubstatement refines each property RFC 7950 Section
// 7.13.2 lists on one use of a grouping, and reads the other use of the same
// grouping back unchanged.
//
// RFC 7950 Section 7.13: "The effect of a "uses" reference to a grouping is
// that the nodes defined by the grouping are copied into the current schema
// tree and are then updated according to the "refine" and "augment"
// statements."
//
// VALIDATES: every admitted refinement reaches the linked schema.
// PREVENTS: a refine dropped in silence, or one written through to the grouping.
func TestRefineAppliesEverySubstatement(t *testing.T) {
	loader, resolved, err := refineLoader(t, `module r { namespace "urn:ze:test:refine";`+refineGrouping+`
	container refined { uses g {
		refine a { default "new"; description "new text"; reference "new reference"; config false; must "1"; if-feature extra; ze:help "new help"; }
		refine required { mandatory true; }
		refine many { default "two"; must "2"; }
		refine rows { min-elements 1; max-elements 4; }
		refine box { presence "on"; }
		refine pick { default "second"; }
		refine pick/first/f { default "deep"; }
	} }
	container plain { uses g; }
}`)
	require.NoError(t, err)
	refined := resolved.ModuleRoot("r").Child("refined")
	plain := resolved.ModuleRoot("r").Child("plain")
	help := func(node *model.Node) []string {
		var values []string
		for _, extension := range node.Extensions {
			if extension.Name.Local == "help" {
				values = append(values, extension.Argument)
			}
		}
		return values
	}

	leaf, untouched := refined.Child("a").Node(), plain.Child("a").Node()
	require.NotNil(t, leaf)
	require.NotNil(t, untouched)
	assert.Equal(t, []string{"new"}, leaf.Defaults)
	assert.Equal(t, "new text", leaf.Description)
	assert.Equal(t, model.False, leaf.EffectiveConfig)
	assert.Equal(t, []string{"1"}, leaf.Must)
	assert.Equal(t, []string{"new help"}, help(leaf), "a refined extension replaces the declared one")
	assert.NotZero(t, leaf.Declared&model.PropertyConfig, "a deviation reads the refined property as declared")
	assert.Equal(t, []string{"old"}, untouched.Defaults)
	assert.Equal(t, "old text", untouched.Description)
	assert.Equal(t, model.True, untouched.EffectiveConfig)
	assert.Empty(t, untouched.Must)
	assert.Equal(t, []string{"old help"}, help(untouched))

	assert.Equal(t, model.True, refined.Child("required").Node().Mandatory)
	assert.Equal(t, model.Unspecified, plain.Child("required").Node().Mandatory)

	// RFC 7950 Section 7.13.2: "the set of refined default values replaces the
	// defaults already given."
	assert.Equal(t, []string{"two"}, refined.Child("many").Node().Defaults)
	assert.Equal(t, []string{"true()", "2"}, refined.Child("many").Node().Must, "a refined must is additional")
	assert.Equal(t, []string{"one"}, plain.Child("many").Node().Defaults)
	assert.Equal(t, []string{"true()"}, plain.Child("many").Node().Must)

	assert.Equal(t, uint64(1), refined.Child("rows").Node().List.MinElements)
	assert.Equal(t, uint64(4), refined.Child("rows").Node().List.MaxElements)
	assert.Equal(t, uint64(0), plain.Child("rows").Node().List.MinElements)
	assert.NotEqual(t, uint64(4), plain.Child("rows").Node().List.MaxElements)

	assert.True(t, refined.Child("box").Node().Presence)
	assert.False(t, plain.Child("box").Node().Presence)
	assert.Equal(t, []string{"second"}, refined.Child("pick").Node().Defaults)
	assert.Empty(t, plain.Child("pick").Node().Defaults)
	assert.Equal(t, []string{"deep"}, refined.Child("pick").Child("first").Child("f").Node().Defaults)
	assert.Empty(t, plain.Child("pick").Child("first").Child("f").Node().Defaults)

	// The linked model holds no reference and no if-feature, so the entries the
	// emitter reads are asked.
	root := gyang.ToEntry(loader.modules.Modules.Modules["r"])
	assert.Equal(t, []string{"new reference"}, extraArguments(root.Dir["refined"].Dir["a"], "reference"))
	assert.Equal(t, []string{"old reference"}, extraArguments(root.Dir["plain"].Dir["a"], "reference"))
	assert.Equal(t, []string{"extra"}, extraArguments(root.Dir["refined"].Dir["a"], "if-feature"))
	assert.Empty(t, extraArguments(root.Dir["plain"].Dir["a"], "if-feature"))
}

// TestRefineOfNestedUsesAppliesInnerFirst refines one leaf at two levels.
//
// RFC 7950 Section 7.13.2: "The argument is a string that identifies a node in
// the grouping."
//
// VALIDATES: the inner refine changes the outer grouping's copy, the outer
// refine wins on its own use, and the inner grouping stays as declared.
// PREVENTS: a refine order that lets the inner statement overwrite the outer.
func TestRefineOfNestedUsesAppliesInnerFirst(t *testing.T) {
	_, resolved, err := refineLoader(t, `module n {
	yang-version 1.1; namespace "urn:ze:test:nested"; prefix n;
	grouping inner { leaf x { type string; default "inner"; } }
	grouping boxed { container box { uses inner { refine x { default "middle"; } } } }
	grouping flat { uses inner { refine x { default "middle"; } } }
	container outer { uses boxed { refine box/x { default "outer"; } } }
	container middle { uses boxed; }
	container flat-outer { uses flat { refine x { default "outer"; } } }
	container flat-middle { uses flat; }
	container low { uses inner; }
}`)
	require.NoError(t, err)
	root := resolved.ModuleRoot("n")
	assert.Equal(t, []string{"outer"}, root.Child("outer").Child("box").Child("x").Node().Defaults)
	assert.Equal(t, []string{"middle"}, root.Child("middle").Child("box").Child("x").Node().Defaults)
	assert.Equal(t, []string{"outer"}, root.Child("flat-outer").Child("x").Node().Defaults)
	assert.Equal(t, []string{"middle"}, root.Child("flat-middle").Child("x").Node().Defaults)
	assert.Equal(t, []string{"inner"}, root.Child("low").Child("x").Node().Defaults)
}

// TestRefineReachesUsesInAugmentsAndOperations refines nodes whose uses sits in
// an augment of another module and in an rpc input.
//
// VALIDATES: every statement that may hold a uses has its refines applied.
// PREVENTS: a refine dropped because its holder is not a container.
func TestRefineReachesUsesInAugmentsAndOperations(t *testing.T) {
	_, resolved, err := refineLoader(t,
		`module base { namespace "urn:ze:test:base"; prefix b; container top { } }`,
		`module more {
	yang-version 1.1; namespace "urn:ze:test:more"; prefix m;
	import base { prefix b; }
	grouping g { leaf x { type string; default "old"; } }
	augment "/b:top" { uses g { refine x { default "augmented"; } } }
	rpc act { input { uses g { refine x { default "input"; } } } }
}`)
	require.NoError(t, err)
	assert.Equal(t, []string{"augmented"}, resolved.ModuleRoot("base").Child("top").Child("x").Node().Defaults)
	assert.Equal(t, []string{"input"}, resolved.ModuleRoot("more").Child("act").Child("input").Child("x").Node().Defaults)
}

// TestDeviationReadsTheRefinedNode deletes a default that only a refine states.
//
// VALIDATES: refines apply before deviations.
// PREVENTS: a deviation judged against the grouping's own property.
func TestDeviationReadsTheRefinedNode(t *testing.T) {
	_, resolved, err := refineLoader(t,
		`module target {
	yang-version 1.1; namespace "urn:ze:test:target"; prefix t;
	grouping g { leaf x { type string; } leaf y { type string; default "old"; } }
	container top { uses g { refine x { default "refined"; } refine y { default "refined"; } } }
}`,
		`module change {
	yang-version 1.1; namespace "urn:ze:test:change"; prefix c;
	import target { prefix t; }
	deviation "/t:top/t:x" { deviate delete { default "refined"; } }
	deviation "/t:top/t:y" { deviate replace { default "deviated"; } }
}`)
	require.NoError(t, err)
	top := resolved.ModuleRoot("target").Child("top")
	assert.Empty(t, top.Child("x").Node().Defaults)
	assert.Equal(t, []string{"deviated"}, top.Child("y").Node().Defaults)
}

// TestRefineRefusesWhatItCannotApply loads one refine per case and requires the
// refusal to name the statement and the fault.
//
// VALIDATES: a refine is applied or refused, never ignored.
// PREVENTS: a typo in a target, or a substatement its kind does not take,
// loading as a module that states a default nothing reads.
func TestRefineRefusesWhatItCannotApply(t *testing.T) {
	for _, tc := range []struct{ name, uses, fault string }{
		{"unknown target", `uses g { refine absent { default "x"; } }`, `refine "absent" names no node of grouping "g"`},
		{"unknown nested target", `uses g { refine box/absent { default "x"; } }`, `names no node of grouping "g"`},
		{"node an augment added", `uses g { refine box/added { default "x"; } augment box { leaf added { type string; } } }`, `refine "box/added" names no node of grouping "g"`},
		{"case left out of the path", `uses g { refine pick/f { default "x"; } }`, `names no node of grouping "g"`},
		{"absolute path", `uses g { refine /a { default "x"; } }`, "empty step"},
		{"prefix of another module", `uses g { refine ze:a { default "x"; } }`, "names module ze-extensions"},
		{"default on a container", `uses g { refine box { default "x"; } }`, "default cannot refine a container"},
		{"default naming no case", `uses g { refine pick { default "third"; } }`, `default "third" names no case`},
		{"mandatory on a leaf-list", `uses g { refine many { mandatory true; } }`, "mandatory cannot refine a leaf-list"},
		{"mandatory with another word", `uses g { refine a { mandatory maybe; } }`, "neither true nor false"},
		{"presence on a leaf", `uses g { refine a { presence "x"; } }`, "presence cannot refine a leaf"},
		{"must on a choice", `uses g { refine pick { must "1"; } }`, "must cannot refine a choice"},
		{"min-elements on a leaf", `uses g { refine a { min-elements 1; } }`, "min-elements cannot refine a leaf"},
		{"max-elements zero", `uses g { refine rows { max-elements 0; } }`, "max-elements 0"},
		{"if-feature on a list key", `uses g { refine rows/id { if-feature extra; } }`, "cannot refine a list key"},
		{"extension that allows no refinement", `uses g { refine a { ze:listener; } }`, "ze:listener does not allow refinement"},
		{"mandatory choice with a default", `uses g { refine pick { default "first"; mandatory true; } }`, "both a default and mandatory true"},
		{"config true under config false", `config false; uses g { refine a { config true; } }`, "config true is under a node with config false"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, _, err := refineLoader(t, `module r { namespace "urn:ze:test:refine";`+refineGrouping+`
	container top { `+tc.uses+` }
}`)
			require.Error(t, err)
			assert.ErrorContains(t, err, tc.fault)
			assert.ErrorContains(t, err, "module-a.yang", "the refusal must name the file")
		})
	}
}

// TestRefineConfigOfAShorthandMember refines the config of choice members
// written without their case, one declared config false and one config true.
//
// RFC 7950 Section 7.21.1: "If a node has "config" set to "false", no node
// underneath it can have "config" set to "true"."
//
// VALIDATES: the member is judged against the choice, and against its case only
// when a refine gave the case a config.
// PREVENTS: a refusal that blames the config goyang copied from the member onto
// the case it invents, which no module states.
func TestRefineConfigOfAShorthandMember(t *testing.T) {
	const above = "config true is under a node with config false"
	for _, tc := range []struct {
		name, refines string
		member        string // the refined member, which is also its case's name
		want          model.TriState
		fault         string
	}{
		{"false to true", `refine pick/f/f { config true; }`, "f", model.True, ""},
		{"true to false below a false choice", `refine pick { config false; } refine pick/f/f { config false; } refine pick/s/s { config false; }`, "s", model.False, ""},
		{"true below a false choice", `refine pick/f/f { config true; } refine pick/s/s { config false; } refine pick { config false; }`, "", model.Unspecified, above},
		{"true below a false case", `refine pick/f { config false; } refine pick/f/f { config true; }`, "", model.Unspecified, above},
		{"true below a case made false later", `refine pick/f/f { config true; } refine pick/f { config false; }`, "", model.Unspecified, above},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, resolved, err := refineLoader(t, `module c {
	yang-version 1.1; namespace "urn:ze:test:shorthand"; prefix c;
	grouping g { choice pick {
		leaf f { type string; config false; }
		leaf s { type string; config true; }
	} }
	container top { uses g { `+tc.refines+` } }
}`)
			if tc.fault != "" {
				require.ErrorContains(t, err, tc.fault)
				return
			}
			require.NoError(t, err)
			member := resolved.ModuleRoot("c").Child("top").Child("pick").Child(tc.member).Child(tc.member).Node()
			require.NotNil(t, member)
			assert.Equal(t, tc.want, member.EffectiveConfig)
		})
	}
}

// TestRefineConfigIsJudgedAfterEveryRefineOfTheTarget refines one target twice,
// the config once and another property once.
//
// VALIDATES: the config conflict is refused in either order, and the refusal
// names the statement that set the config.
// PREVENTS: a second refine of the target hiding what the first one broke.
func TestRefineConfigIsJudgedAfterEveryRefineOfTheTarget(t *testing.T) {
	const config, must = `		refine box { config false; }`, `		refine box { must "1"; }`
	for _, tc := range []struct{ name, first, second, at string }{
		{"config first", config, must, "module-a.yang:5:"},
		{"config last", must, config, "module-a.yang:6:"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, _, err := refineLoader(t, `module t {
	yang-version 1.1; namespace "urn:ze:test:twice"; prefix t;
	grouping g { container box { leaf inside { type string; config true; } } }
	container top { uses g {
`+tc.first+`
`+tc.second+`
	} }
}`)
			require.ErrorContains(t, err, "config false is above a node with config true")
			assert.ErrorContains(t, err, tc.at)
		})
	}
}

// TestRefineJudgesOnlyTheNodesInTheSchemaTree refines nodes whose config
// conflict is in no schema tree.
//
// VALIDATES: an outer refine repairs what an inner one left in its grouping,
// and a config statement inside a notification conflicts with nothing.
// PREVENTS: a valid module refused for a grouping's own entries.
func TestRefineJudgesOnlyTheNodesInTheSchemaTree(t *testing.T) {
	for name, body := range map[string]string{
		"config repaired by the outer refine": `
	grouping base { container box { leaf inside { type string; config true; } } }
	grouping mid { uses base { refine box { config false; } } }
	container top { uses mid { refine box/inside { config false; } } }`,
		"mandatory repaired by the outer refine": `
	grouping base { choice kind { default a; case a { leaf a { type string; } } case b { leaf b { type string; } } } }
	grouping mid { uses base { refine kind { mandatory true; } } }
	container top { uses mid { refine kind { mandatory false; } } }`,
		"config true inside a notification": `
	grouping g { container box { notification n { leaf z { type string; config true; } } } }
	container top { uses g { refine box { config false; } } }`,
	} {
		t.Run(name, func(t *testing.T) {
			_, _, err := refineLoader(t, `module s {
	yang-version 1.1; namespace "urn:ze:test:tree"; prefix s;`+body+`
}`)
			require.NoError(t, err)
		})
	}
}

// TestRefineKeepsEveryUseOfOneExtension carries one extension twice in a refine.
//
// RFC 7950 Section 7.13.2: "Any node can get refined extensions, if the
// extension allows refinement."
//
// VALIDATES: both uses replace the grouping's one, in the order written, and
// the target keeps its other extensions.
// PREVENTS: the second use dropping the first in silence.
func TestRefineKeepsEveryUseOfOneExtension(t *testing.T) {
	_, resolved, err := refineLoader(t, `module r { namespace "urn:ze:test:refine";`+refineGrouping+`
	container refined { uses g { refine a { ze:help "first"; ze:help "second"; } } }
	container plain { uses g; }
}`)
	require.NoError(t, err)
	uses := func(container string) []string {
		var values []string
		for _, extension := range resolved.ModuleRoot("r").Child(container).Child("a").Node().Extensions {
			values = append(values, extension.Name.Local+" "+extension.Argument)
		}
		return values
	}
	assert.Equal(t, []string{"listener ", "help first", "help second"}, uses("refined"))
	assert.Equal(t, []string{"help old help", "listener "}, uses("plain"))
}

// TestRefineInAnUnusedGroupingIsJudged refines a missing node in a grouping no
// uses reaches.
//
// VALIDATES: the refusal does not wait for the grouping to be used.
// PREVENTS: a shared module shipping a broken refine its first user discovers.
func TestRefineInAnUnusedGroupingIsJudged(t *testing.T) {
	_, _, err := refineLoader(t, `module u {
	yang-version 1.1; namespace "urn:ze:test:unused"; prefix u;
	grouping inner { leaf x { type string; } }
	grouping outer { uses inner { refine y { default "x"; } } }
}`)
	require.ErrorContains(t, err, `refine "y" names no node of grouping "inner"`)
}
