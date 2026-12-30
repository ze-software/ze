package registry

import (
	"slices"
	"testing"

	"github.com/ze-software/ze/internal/core/family"
)

// VALIDATES: ForwardingStatePreserved, the question the BGP engine asks
// instead of naming a forwarding plugin.
// PREVENTS: the RFC 4724 Forwarding State bit being decided by a hardcoded
// plugin name in the engine, and a tree no plugin answers for returning
// anything but false.

// preservingReg returns a registration that answers the forwarding-state
// question from its own root in the tree.
func preservingReg(name, root string) Registration {
	reg := validReg(name)
	reg.ConfigRoots = []string{root}
	reg.PreservesForwardingState = func(tree map[string]any) bool {
		section, _ := tree[root].(map[string]any)
		return section != nil && section["keeps"] == "yes"
	}
	return reg
}

// TestForwardingStatePreservedAsksTheDeclaringPlugin proves the routing: the
// answer comes from the plugin that declared it, over the tree handed in.
func TestForwardingStatePreservedAsksTheDeclaringPlugin(t *testing.T) {
	t.Cleanup(func() { Reset() })
	Reset()

	if err := Register(preservingReg("writer", "plane")); err != nil {
		t.Fatal(err)
	}

	if !ForwardingStatePreserved(map[string]any{"plane": map[string]any{"keeps": "yes"}}, []string{"writer"}) {
		t.Error("a plugin that says it keeps its routes must answer true")
	}
	if ForwardingStatePreserved(map[string]any{"plane": map[string]any{"keeps": "no"}}, []string{"writer"}) {
		t.Error("a plugin that says it flushes must answer false")
	}
}

// TestForwardingStatePreservedIsFalseWithNoDeclaringPlugin is the fail-closed
// half. Nothing installs routes into a plane that outlives ze, so nothing was
// preserved, and RFC 4724 Section 4.1 allows the bit only where the state
// "has indeed been preserved".
func TestForwardingStatePreservedIsFalseWithNoDeclaringPlugin(t *testing.T) {
	t.Cleanup(func() { Reset() })
	Reset()

	if err := Register(validReg("silent")); err != nil {
		t.Fatal(err)
	}

	if ForwardingStatePreserved(map[string]any{"plane": map[string]any{"keeps": "yes"}}, []string{"silent"}) {
		t.Error("a registry with no declaring plugin must answer false")
	}
}

// TestForwardingStatePreservedIsTrueWhenAnyPlaneKeeps states the OR. One
// forwarding plane retaining the routes is enough for them to be there when
// ze comes back, whatever a second plane does.
func TestForwardingStatePreservedIsTrueWhenAnyPlaneKeeps(t *testing.T) {
	t.Cleanup(func() { Reset() })
	Reset()

	for _, r := range []Registration{
		preservingReg("writer-a", "plane-a"),
		preservingReg("writer-b", "plane-b"),
	} {
		if err := Register(r); err != nil {
			t.Fatal(err)
		}
	}

	tree := map[string]any{
		"plane-a": map[string]any{"keeps": "no"},
		"plane-b": map[string]any{"keeps": "yes"},
	}
	if !ForwardingStatePreserved(tree, []string{"writer-a", "writer-b"}) {
		t.Error("one plane keeping its routes is enough")
	}
}

// TestForwardingStatePreservedAsksWritersThatRun proves that a plane which does not
// run answers for nothing.
//
// VALIDATES: spec-bgp-graceful-restart-rfc-defects D16, "The writer that runs".
// PREVENTS: a Forwarding State bit that rests on a plane the configuration does
// not run, and families of a plane that flushes its routes.
func TestForwardingStatePreservedAsksWritersThatRun(t *testing.T) {
	snap := Snapshot()
	t.Cleanup(func() { Restore(snap) })
	Reset()
	keeps, flushes := preservingReg("keeps", "plane-a"), preservingReg("flushes", "plane-b")
	keeps.ForwardingStateFamilies = []family.Family{family.IPv4Unicast}
	flushes.ForwardingStateFamilies = []family.Family{family.IPv6Unicast}
	for _, reg := range []Registration{keeps, flushes} {
		if err := Register(reg); err != nil {
			t.Fatal(err)
		}
	}
	tree := map[string]any{"plane-a": map[string]any{"keeps": "yes"}, "plane-b": map[string]any{"keeps": "no"}}
	for _, tc := range []struct {
		writers []string
		want    []family.Family
	}{
		{nil, nil},
		{[]string{"flushes"}, nil},
		{[]string{"not-registered"}, nil},
		{[]string{"keeps", "flushes"}, []family.Family{family.IPv4Unicast}},
	} {
		if got := ForwardingStatePreserved(tree, tc.writers); got != (tc.want != nil) {
			t.Errorf("writers %v: preserved = %v", tc.writers, got)
		}
		if got := PreservedFamilies(tree, tc.writers); !slices.Equal(got, tc.want) {
			t.Errorf("writers %v: families = %v, want %v", tc.writers, got, tc.want)
		}
	}
}

// Goal: a family counts as preserved only when every running writer that declares it
// keeps its routes, and the ones that do not are named.
// Method: run a writer that keeps two families beside others that keep nothing and
// declare one of the two, and ask the three questions.
//
// VALIDATES: spec-bgp-graceful-restart-rfc-defects D16, "The rule for F".
// PREVENTS: a Forwarding State bit that rests on the kernel while the plane beside it,
// which forwards for the neighbors, came back empty.
func TestPreservedFamiliesNeedEveryWriterOfTheFamily(t *testing.T) {
	snap := Snapshot()
	t.Cleanup(func() { Restore(snap) })
	Reset()
	keeps, flushes, never := preservingReg("keeps", "plane-a"), preservingReg("flushes", "plane-b"), validReg("never")
	keeps.ForwardingStateFamilies = []family.Family{family.IPv4Unicast, family.IPv6Unicast}
	flushes.ForwardingStateFamilies = []family.Family{family.IPv4Unicast}
	never.ForwardingStateFamilies = []family.Family{family.IPv4Unicast}
	for _, reg := range []Registration{keeps, flushes, never} {
		if err := Register(reg); err != nil {
			t.Fatal(err)
		}
	}
	tree := map[string]any{"plane-a": map[string]any{"keeps": "yes"}, "plane-b": map[string]any{"keeps": "no"}}
	for _, tc := range []struct {
		writers []string
		want    []family.Family
		losing  []string // the writers that lose IPv4 unicast
	}{
		{[]string{"keeps"}, []family.Family{family.IPv4Unicast, family.IPv6Unicast}, nil},
		{[]string{"keeps", "flushes"}, []family.Family{family.IPv6Unicast}, []string{"flushes"}},
		{[]string{"never", "keeps"}, []family.Family{family.IPv6Unicast}, []string{"never"}},
		{[]string{"never", "keeps", "flushes"}, []family.Family{family.IPv6Unicast}, []string{"flushes", "never"}},
	} {
		if got := PreservedFamilies(tree, tc.writers); !slices.Equal(got, tc.want) {
			t.Errorf("writers %v: families = %v, want %v", tc.writers, got, tc.want)
		}
		if got := WritersLosingFamily(tree, tc.writers, family.IPv4Unicast); !slices.Equal(got, tc.losing) {
			t.Errorf("writers %v: losing IPv4 unicast = %v, want %v", tc.writers, got, tc.losing)
		}
		if got := WritersLosingFamily(tree, tc.writers, family.IPv6Unicast); len(got) > 0 {
			t.Errorf("writers %v: losing IPv6 unicast = %v, want none", tc.writers, got)
		}
		if !ForwardingStatePreserved(tree, tc.writers) {
			t.Errorf("writers %v: the routes of the writer that keeps them must still count as there", tc.writers)
		}
	}
}

// Goal: a caller learns which running writer programs a family, also when that
// writer removes its routes at a stop.
// Method: ask about two families over a writer that declares one of them.
//
// VALIDATES: spec-bgp-graceful-restart-rfc-defects AC-33 (e1), the question to the
// registry.
// PREVENTS: a doctor that is silent about `flush-on-stop true`, where a claim of
// preserved forwarding does the most harm.
func TestWritersDeclaringFamilyIgnoresTheStop(t *testing.T) {
	snap := Snapshot()
	t.Cleanup(func() { Restore(snap) })
	Reset()
	flushes := preservingReg("flushes", "plane")
	flushes.ForwardingStateFamilies = []family.Family{family.IPv4Unicast}
	if err := Register(flushes); err != nil {
		t.Fatal(err)
	}
	if ForwardingStatePreserved(map[string]any{}, []string{"flushes"}) {
		t.Fatal("the writer of this test must keep nothing at a stop")
	}
	for _, tc := range []struct {
		writers []string
		fam     family.Family
		want    []string
	}{
		{[]string{"flushes", "not-registered"}, family.IPv4Unicast, []string{"flushes"}},
		{[]string{"flushes"}, family.IPv6Unicast, nil},
		{nil, family.IPv4Unicast, nil},
	} {
		if got := WritersDeclaringFamily(tc.writers, tc.fam); !slices.Equal(got, tc.want) {
			t.Errorf("writers %v, family %v: declaring = %v, want %v", tc.writers, tc.fam, got, tc.want)
		}
	}
}
