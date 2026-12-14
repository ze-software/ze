// Design: docs/architecture/config/yang-config-design.md -- external reference projections.
// Related: projection.go -- callbacks and paths belong to one schema generation.

package yang

import (
	"net/netip"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/opererr"
)

func fixtureProjection(t *testing.T, schema *Resolved, source ProjectionSource) *ProjectionPlan {
	t.Helper()
	const name = "probe-paint"
	previous, found := projectionSources[name]
	t.Cleanup(func() {
		if found {
			projectionSources[name] = previous
			return
		}
		delete(projectionSources, name)
	})
	projectionSources[name] = projectionSource{read: "colors", resolve: source}
	plan, err := NewProjectionPlan(schema, []string{"ze-typed-probe-conf"}, []string{"probe"})
	require.NoError(t, err)
	return plan
}

// VALIDATES: An active plan retains its original schema and resolver.
// PREVENTS: A replacement changing the answer used for rollback.
func TestProjectionPlanGeneration(t *testing.T) {
	schema, err := compileTypedProbe(t, typedProbeModule)
	require.NoError(t, err)
	active := fixtureProjection(t, schema, func(map[string]any, string, ReferenceContext) ([]ProjectionAnswer, error) {
		return []ProjectionAnswer{{Kind: "original"}}, nil
	})
	changed, err := compileTypedProbe(t, strings.Replace(typedProbeModule, "enum any", "enum blue", 1))
	require.NoError(t, err)
	replacement := fixtureProjection(t, changed, func(map[string]any, string, ReferenceContext) ([]ProjectionAnswer, error) {
		return []ProjectionAnswer{{Kind: "new"}}, nil
	})
	root := map[string]any{"probe": map[string]any{"choice": "blue"}}
	answer, err := replacement.Project("probe", root)
	require.NoError(t, err)
	require.Equal(t, "[]", answer)
	answer, err = active.Project("probe", root)
	require.NoError(t, err)
	require.Contains(t, answer, `"kind":"original"`)
}

// VALIDATES: Each selected token needs a corresponding typed answer.
// PREVENTS: Interpreting a broken resolver as removal of a restriction.
func TestProjectionPlanMalformedAnswer(t *testing.T) {
	schema, err := compileTypedProbe(t, typedProbeModule)
	require.NoError(t, err)
	for _, answers := range [][]ProjectionAnswer{nil, {{}}} {
		plan := fixtureProjection(t, schema, func(map[string]any, string, ReferenceContext) ([]ProjectionAnswer, error) {
			return answers, nil
		})
		answer, err := plan.Project("probe", map[string]any{"probe": map[string]any{"shade": "blue"}})
		require.ErrorContains(t, err, "shade")
		require.Empty(t, answer)
	}
}

// VALIDATES: Every delivered value retains its original index.
// PREVENTS: A malformed token disappearing and shifting all subsequent answers.
func TestProjectionPlanMalformedToken(t *testing.T) {
	schema, err := compileTypedProbe(t, typedProbeModule)
	require.NoError(t, err)
	plan := fixtureProjection(t, schema, func(map[string]any, string, ReferenceContext) ([]ProjectionAnswer, error) {
		return []ProjectionAnswer{{Kind: "selected"}}, nil
	})
	root := map[string]any{"probe": map[string]any{"choice": []any{42, "blue"}}}
	answer, err := plan.Project("probe", root)
	require.ErrorContains(t, err, "choice")
	require.Empty(t, answer)
}

// VALIDATES: A projection contains canonical prefixes of the specified family.
// PREVENTS: Serializing a malformed answer as an empty or misleading restriction.
func TestProjectionPlanMalformedPrefix(t *testing.T) {
	schema, err := compileTypedProbe(t, typedProbeModule)
	require.NoError(t, err)
	for _, bad := range []ProjectionAnswer{
		{IPv4: []netip.Prefix{{}}},
		{IPv4: []netip.Prefix{netip.MustParsePrefix("192.0.2.1/24")}},
		{IPv4: []netip.Prefix{netip.MustParsePrefix("2001:db8::/64")}},
		{IPv6: []netip.Prefix{netip.MustParsePrefix("192.0.2.0/24")}},
	} {
		bad.Kind = "selected"
		plan := fixtureProjection(t, schema, func(map[string]any, string, ReferenceContext) ([]ProjectionAnswer, error) {
			return []ProjectionAnswer{bad}, nil
		})
		answer, err := plan.Project("probe", map[string]any{"probe": map[string]any{"shade": "blue"}})
		require.ErrorContains(t, err, "shade")
		require.Empty(t, answer)
	}
}

const serviceBaseProjectionModule = `module acme-service-base-conf {
	namespace "urn:acme:service:base";
	prefix svc;
	container service {
		leaf existing { type string; }
	}
}`

const serviceAugmentProjectionModule = `module acme-monitor-conf {
	namespace "urn:acme:monitor";
	prefix mon;
	import ze-extensions { prefix ze; }
	import acme-service-base-conf { prefix svc; }
	typedef paint-member {
		type string;
		ze:reference "probe-paint";
	}
	augment "/svc:service" {
		container acme-monitor {
			leaf allow { type paint-member; }
		}
		leaf global { type paint-member; }
	}
}`

const serviceSubRootOnlyProjectionModule = `module acme-monitor-conf {
	namespace "urn:acme:monitor";
	prefix mon;
	import ze-extensions { prefix ze; }
	import acme-service-base-conf { prefix svc; }
	typedef paint-member {
		type string;
		ze:reference "probe-paint";
	}
	augment "/svc:service" {
		container acme-monitor {
			leaf allow { type paint-member; }
		}
	}
}`

const (
	testMonitorModule  = "acme-monitor-conf"
	testServiceRoot    = "service"
	testMonitorSubRoot = "service/acme-monitor"
	testProjectionRead = "colors"
	testBlueTokenJSON  = `"token":"blue"`
	testGreenTokenJSON = `"token":"green"`
)

func compileAugmentProjection(t *testing.T, augmentModule string) *Resolved {
	t.Helper()
	loader := newFixtureCompiler()
	require.NoError(t, loader.AddCoreSources())
	require.NoError(t, loader.AddModuleFromText("acme-service-base-conf.yang", serviceBaseProjectionModule))
	require.NoError(t, loader.AddModuleFromText("acme-monitor-conf.yang", augmentModule))
	schema, err := loader.Resolve()
	require.NoError(t, err)
	return schema
}

func registerProbeProjectionSource(t *testing.T, source ProjectionSource) {
	t.Helper()
	const name = "probe-paint"
	previous, found := projectionSources[name]
	t.Cleanup(func() {
		if found {
			projectionSources[name] = previous
			return
		}
		delete(projectionSources, name)
	})
	projectionSources[name] = projectionSource{read: testProjectionRead, resolve: source}
}

// VALIDATES: An external augment below a shared container binds to the most
// specific sub-root in wants-config and projects accurately under that root.
// PREVENTS: Rejecting sub-root requests such as service/acme-monitor or
// duplicating a sub-root leaf into a broader ancestor section.
func TestProjectionPlanSubRootAugment(t *testing.T) {
	registerProbeProjectionSource(t, func(_ map[string]any, _ string, ctx ReferenceContext) ([]ProjectionAnswer, error) {
		out := make([]ProjectionAnswer, len(ctx.Values))
		for i := range ctx.Values {
			out[i] = ProjectionAnswer{Kind: "matched"}
		}
		return out, nil
	})
	snapshot := map[string]any{
		testServiceRoot: map[string]any{
			"acme-monitor": map[string]any{"allow": "blue"},
			"global":       "green",
		},
	}

	subSchema := compileAugmentProjection(t, serviceSubRootOnlyProjectionModule)
	plan, err := NewProjectionPlan(subSchema, []string{testMonitorModule}, []string{testMonitorSubRoot})
	require.NoError(t, err)
	require.Equal(t, []string{testMonitorSubRoot}, plan.Roots())
	require.Equal(t, []string{testProjectionRead}, plan.Reads(testMonitorSubRoot))
	require.NoError(t, plan.CheckRoots([]string{testMonitorSubRoot}))
	require.ErrorContains(t, plan.CheckRoots(nil), testMonitorSubRoot)

	answer, err := plan.Project(testMonitorSubRoot, snapshot)
	require.NoError(t, err)
	require.Contains(t, answer, `"acme-monitor"`)
	require.Contains(t, answer, testBlueTokenJSON)
	require.Contains(t, answer, `"kind":"matched"`)

	empty, err := plan.Project(testServiceRoot, snapshot)
	require.NoError(t, err)
	require.Empty(t, empty)

	// When both a parent root and a sub-root are requested, each leaf attaches
	// only to the most specific covering root.
	bothSchema := compileAugmentProjection(t, serviceAugmentProjectionModule)
	bothPlan, err := NewProjectionPlan(bothSchema, []string{testMonitorModule}, []string{testServiceRoot, testMonitorSubRoot})
	require.NoError(t, err)
	require.Equal(t, []string{testServiceRoot, testMonitorSubRoot}, bothPlan.Roots())

	subAnswer, err := bothPlan.Project(testMonitorSubRoot, snapshot)
	require.NoError(t, err)
	require.Contains(t, subAnswer, testBlueTokenJSON)
	require.NotContains(t, subAnswer, testGreenTokenJSON)

	parentAnswer, err := bothPlan.Project(testServiceRoot, snapshot)
	require.NoError(t, err)
	require.Contains(t, parentAnswer, testGreenTokenJSON)
	require.NotContains(t, parentAnswer, testBlueTokenJSON)
}

// VALIDATES: A wildcard "*" wants-config request covers all projected paths
// while losing specificity to any explicit root that covers the same path.
// PREVENTS: Rejecting plugins that request "*" or dropping their projections.
func TestProjectionPlanWildcardRoot(t *testing.T) {
	registerProbeProjectionSource(t, func(_ map[string]any, _ string, ctx ReferenceContext) ([]ProjectionAnswer, error) {
		out := make([]ProjectionAnswer, len(ctx.Values))
		for i := range ctx.Values {
			out[i] = ProjectionAnswer{Kind: "wild"}
		}
		return out, nil
	})
	schema := compileAugmentProjection(t, serviceAugmentProjectionModule)
	snapshot := map[string]any{
		testServiceRoot: map[string]any{
			"acme-monitor": map[string]any{"allow": "blue"},
			"global":       "green",
		},
	}

	plan, err := NewProjectionPlan(schema, []string{testMonitorModule}, []string{"*"})
	require.NoError(t, err)
	require.Equal(t, []string{"*"}, plan.Roots())
	require.Equal(t, []string{testProjectionRead}, plan.Reads("*"))
	require.NoError(t, plan.CheckRoots([]string{"*"}))
	require.ErrorContains(t, plan.CheckRoots(nil), `"*"`)

	answer, err := plan.Project("*", snapshot)
	require.NoError(t, err)
	require.Contains(t, answer, testBlueTokenJSON)
	require.Contains(t, answer, testGreenTokenJSON)

	mixed, err := NewProjectionPlan(schema, []string{testMonitorModule}, []string{"*", testMonitorSubRoot})
	require.NoError(t, err)
	require.Equal(t, []string{"*", testMonitorSubRoot}, mixed.Roots())

	subAnswer, err := mixed.Project(testMonitorSubRoot, snapshot)
	require.NoError(t, err)
	require.Contains(t, subAnswer, testBlueTokenJSON)
	require.NotContains(t, subAnswer, testGreenTokenJSON)

	wildAnswer, err := mixed.Project("*", snapshot)
	require.NoError(t, err)
	require.Contains(t, wildAnswer, testGreenTokenJSON)
	require.NotContains(t, wildAnswer, testBlueTokenJSON)
}

// VALIDATES: A projected leaf with no covering root in wants-config (including
// a partial segment prefix like "service/acme") fails with an operator error
// naming the module, leaf path, and needed root.
// PREVENTS: Accepting a partial prefix match or returning an opaque error.
func TestProjectionPlanMissingRootRefusal(t *testing.T) {
	registerProbeProjectionSource(t, func(_ map[string]any, _ string, _ ReferenceContext) ([]ProjectionAnswer, error) {
		return nil, nil
	})
	schema := compileAugmentProjection(t, serviceSubRootOnlyProjectionModule)
	for _, roots := range [][]string{nil, {"other"}, {"service/acme"}} {
		_, err := NewProjectionPlan(schema, []string{testMonitorModule}, roots)
		require.Error(t, err, "roots=%v", roots)
		var refusal *opererr.Error
		require.ErrorAs(t, err, &refusal, "expected opererr.Error for roots=%v, got %T", roots, err)
		require.Contains(t, refusal.Problem(), testMonitorModule)
		require.Contains(t, refusal.Problem(), "acme-monitor-conf:allow")
		require.Contains(t, refusal.Problem(), testMonitorSubRoot)
		require.Contains(t, refusal.Fix(), "wants-config")
		require.Contains(t, refusal.Fix(), testMonitorSubRoot)
	}
}

const listParentProjectionModule = `module acme-list-base-conf {
	namespace "urn:acme:list:base";
	prefix base;
	container fixture {
		list zone {
			key "name";
			leaf name { type string; }
		}
	}
}`

const listChildAugmentProjectionModule = `module acme-list-guard-conf {
	namespace "urn:acme:list:guard";
	prefix guard;
	import ze-extensions { prefix ze; }
	import acme-list-base-conf { prefix base; }
	typedef paint-member {
		type string;
		ze:reference "probe-paint";
	}
	augment "/base:fixture/base:zone" {
		container guard {
			leaf allow { type paint-member; }
		}
	}
}`

// VALIDATES: NewProjectionPlan rejects any wants-config sub-root deeper than a
// YANG list ancestor, suggests the path stopping at that list, and accepts the
// list path or an enclosing container.
// PREVENTS: Accepting a sub-root below a list key map that extractVisibleSubtree
// would silently drop at Stage 2.
func TestProjectionPlanRejectsSubRootBelowList(t *testing.T) {
	const (
		guardModule   = "acme-list-guard-conf"
		listRoot      = "fixture/zone"
		containerRoot = "fixture"
	)
	registerProbeProjectionSource(t, func(_ map[string]any, _ string, ctx ReferenceContext) ([]ProjectionAnswer, error) {
		out := make([]ProjectionAnswer, len(ctx.Values))
		for i := range ctx.Values {
			out[i] = ProjectionAnswer{Kind: "listed"}
		}
		return out, nil
	})
	loader := newFixtureCompiler()
	require.NoError(t, loader.AddCoreSources())
	require.NoError(t, loader.AddModuleFromText("acme-list-base-conf.yang", listParentProjectionModule))
	require.NoError(t, loader.AddModuleFromText("acme-list-guard-conf.yang", listChildAugmentProjectionModule))
	schema, err := loader.Resolve()
	require.NoError(t, err)

	_, err = NewProjectionPlan(schema, []string{guardModule}, []string{"fixture/zone/guard"})
	require.Error(t, err)
	var refusal *opererr.Error
	require.ErrorAs(t, err, &refusal)
	require.Contains(t, refusal.Problem(), guardModule)
	require.Contains(t, refusal.Problem(), "acme-list-guard-conf:allow")
	require.Contains(t, refusal.Problem(), `"`+listRoot+`"`)
	require.Contains(t, refusal.Fix(), `add "`+listRoot+`" to wants-config`)
	require.NotContains(t, refusal.Fix(), "fixture/zone/guard")

	snapshot := map[string]any{
		containerRoot: map[string]any{
			"zone": map[string]any{
				"west": map[string]any{
					"guard": map[string]any{"allow": "blue"},
				},
			},
		},
	}
	for _, root := range []string{listRoot, containerRoot} {
		plan, planErr := NewProjectionPlan(schema, []string{guardModule}, []string{root})
		require.NoError(t, planErr, "root=%s", root)
		require.Equal(t, []string{root}, plan.Roots())
		answer, projErr := plan.Project(root, snapshot)
		require.NoError(t, projErr, "root=%s", root)
		require.Contains(t, answer, testBlueTokenJSON)
		require.Contains(t, answer, `"kind":"listed"`)
	}
}

// VALIDATES: ReferenceContext.SiblingCount reports the total number of sibling
// values across all union branches for both mixed-union list keys and mixed-union
// leaf-lists during validation and projection.
// PREVENTS: Reading LeafListSize==0 on a mixed-union list key and mistaking an
// entry beside another union branch for a sole entry.
func TestSiblingCountForMixedUnionKeyAndLeafList(t *testing.T) {
	const (
		mixedSource = "probe-mixed-sibling"
		mixedRoot   = "mixed"
		mixedModule = `module acme-mixed-sibling-conf {
			namespace "urn:acme:mixed:sibling";
			prefix mix;
			import ze-extensions { prefix ze; }
			typedef ref-token {
				type string;
				ze:reference "probe-mixed-sibling";
			}
			typedef mixed-member {
				type union {
					type enumeration { enum any; }
					type ref-token;
				}
			}
			container mixed {
				list entry {
					key "target";
					leaf target { type mixed-member; }
				}
				leaf-list items { type mixed-member; }
			}
		}`
	)
	var seenWalkKey, seenWalkList ReferenceContext
	prevRef, hadRef := referenceSources[mixedSource]
	t.Cleanup(func() {
		if hadRef {
			referenceSources[mixedSource] = prevRef
			return
		}
		delete(referenceSources, mixedSource)
	})
	referenceSources[mixedSource] = func(_ map[string]any, _ []string, ctx ReferenceContext) ReferenceAnswer {
		if ctx.IsKey {
			seenWalkKey = ctx
		} else {
			seenWalkList = ctx
		}
		return ReferenceAnswer{Check: func(string) error { return nil }}
	}

	var seenProjKey, seenProjList ReferenceContext
	prevProj, hadProj := projectionSources[mixedSource]
	t.Cleanup(func() {
		if hadProj {
			projectionSources[mixedSource] = prevProj
			return
		}
		delete(projectionSources, mixedSource)
	})
	projectionSources[mixedSource] = projectionSource{
		read: testProjectionRead,
		resolve: func(_ map[string]any, _ string, ctx ReferenceContext) ([]ProjectionAnswer, error) {
			if ctx.IsKey {
				seenProjKey = ctx
			} else {
				seenProjList = ctx
			}
			out := make([]ProjectionAnswer, len(ctx.Values))
			for i := range ctx.Values {
				out[i] = ProjectionAnswer{Kind: "selected"}
			}
			return out, nil
		},
	}

	loader := newFixtureCompiler()
	require.NoError(t, loader.AddCoreSources())
	require.NoError(t, loader.AddModuleFromText("acme-mixed-sibling-conf.yang", mixedModule))
	schema, err := loader.Resolve()
	require.NoError(t, err)

	snapshot := map[string]any{
		mixedRoot: map[string]any{
			"entry": map[string]any{
				"any":  map[string]any{},
				"blue": map[string]any{},
			},
			"items": []string{"any", "blue"},
		},
	}

	v := NewValidator(schema)
	require.Empty(t, v.ValidateReferences(snapshot))
	require.True(t, seenWalkKey.IsKey)
	require.Zero(t, seenWalkKey.LeafListSize)
	require.Equal(t, 2, seenWalkKey.SiblingCount)
	require.Equal(t, []string{"blue"}, seenWalkKey.Values)
	require.False(t, seenWalkList.IsKey)
	require.Equal(t, 2, seenWalkList.LeafListSize)
	require.Equal(t, 2, seenWalkList.SiblingCount)
	require.Equal(t, []string{"blue"}, seenWalkList.Values)

	plan, err := NewProjectionPlan(schema, []string{"acme-mixed-sibling-conf"}, []string{mixedRoot})
	require.NoError(t, err)
	answer, err := plan.Project(mixedRoot, snapshot)
	require.NoError(t, err)
	require.Contains(t, answer, testBlueTokenJSON)
	require.True(t, seenProjKey.IsKey)
	require.Zero(t, seenProjKey.LeafListSize)
	require.Equal(t, 2, seenProjKey.SiblingCount)
	require.Equal(t, []string{"blue"}, seenProjKey.Values)
	require.False(t, seenProjList.IsKey)
	require.Equal(t, 2, seenProjList.LeafListSize)
	require.Equal(t, 2, seenProjList.SiblingCount)
	require.Equal(t, []string{"blue"}, seenProjList.Values)
}
