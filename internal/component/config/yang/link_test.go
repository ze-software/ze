// Design: docs/architecture/config/yang-config-design.md -- Decided, not built: modules compiled at build time.

package yang

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config/yang/model"
)

// TestLinkOrderIsIndependentOfRegistrationOrder compares the same set in two orders.
// VALIDATES: Declared children precede grafts, which follow module, source, and statement order.
// PREVENTS: Go initialization order changing the order of the configuration.
func TestLinkOrderIsIndependentOfRegistrationOrder(t *testing.T) {
	const (
		base  = "base"
		alpha = "alpha"
		zulu  = "zulu"
	)
	root := model.QualifiedName{Module: base, Local: "root"}
	owner := &model.Module{Name: base, Nodes: []*model.Node{{
		Name: root.Local, Module: base, Kind: model.NodeContainer,
		Children: []*model.Node{linkTestLeaf(base, "declared-z"), linkTestLeaf(base, "declared-a")},
	}}}
	augmenter := &model.Module{Name: alpha, Grafts: []model.Graft{
		linkTestGraft(alpha, "sub-z", []int{1}, root, "sub-z-child"),
		linkTestGraft(alpha, "sub-a", []int{1, 10}, root, "later-statement"),
		linkTestGraft(alpha, "sub-a", []int{1, 2}, root, "z-before-a", "a-after-z"),
		linkTestGraft(alpha, alpha, []int{9}, root, "module-child"),
	}}
	last := &model.Module{Name: zulu, Grafts: []model.Graft{
		linkTestGraft(zulu, zulu, []int{0}, root, "last-augmenter"),
	}}
	want := []string{
		"declared-z", "declared-a", "module-child", "z-before-a", "a-after-z",
		"later-statement", "sub-z-child", "last-augmenter",
	}

	for _, modules := range [][]*model.Module{{last, owner, augmenter}, {augmenter, last, owner}} {
		linked, err := Link(modules)
		require.NoError(t, err)
		require.Equal(t, []string{alpha, base, zulu}, linked.ModuleNames())
		module, ok := linked.Module(base)
		require.True(t, ok)
		require.Equal(t, want, linkTestChildNames(module.Nodes[0]))
	}
}

// TestLinkResolvesGraftTargetsAddedByLaterGrafts uses two same-name module roots.
// VALIDATES: Qualified paths reach a node another graft adds, including under an RPC input.
// PREVENTS: Missing targets or graft order changing with namespaces and dependencies.
func TestLinkResolvesGraftTargetsAddedByLaterGrafts(t *testing.T) {
	const (
		ownerName  = "owner"
		otherName  = "other"
		parentName = "middle-parent"
		earlyName  = "alpha-child"
		lateName   = "zulu-child"
	)
	rpc := model.QualifiedName{Module: ownerName, Local: "request"}
	input := model.QualifiedName{Module: ownerName, Local: "input"}
	bucket := model.QualifiedName{Module: parentName, Local: "bucket"}
	owner := &model.Module{Name: ownerName, RPCs: []*model.Node{{
		Name: rpc.Local, Module: ownerName, Kind: model.NodeRPC,
		Children: []*model.Node{{Name: input.Local, Module: ownerName, Kind: model.NodeInput}},
	}}}
	other := &model.Module{Name: otherName, RPCs: []*model.Node{{
		Name: rpc.Local, Module: otherName, Kind: model.NodeRPC,
		Children: []*model.Node{{Name: input.Local, Module: otherName, Kind: model.NodeInput}},
	}}}
	parent := &model.Module{Name: parentName, Grafts: []model.Graft{{
		Target: []model.QualifiedName{rpc, input},
		Order:  model.OrderKey{Module: parentName, Source: parentName, Position: []int{1}},
		Nodes:  []*model.Node{{Name: bucket.Local, Module: parentName, Kind: model.NodeContainer}},
	}}}
	early := &model.Module{Name: earlyName, Grafts: []model.Graft{{
		Target: []model.QualifiedName{rpc, input, bucket},
		Order:  model.OrderKey{Module: earlyName, Source: earlyName, Position: []int{2}},
		Nodes:  []*model.Node{linkTestLeaf(earlyName, "first")},
	}}}
	late := &model.Module{Name: lateName, Grafts: []model.Graft{{
		Target: []model.QualifiedName{rpc, input, bucket},
		Order:  model.OrderKey{Module: lateName, Source: lateName, Position: []int{3}},
		Nodes:  []*model.Node{linkTestLeaf(lateName, "second")},
	}}}

	linked, err := Link([]*model.Module{late, parent, other, early, owner})
	require.NoError(t, err)
	linkedOwner, ok := linked.Module(ownerName)
	require.True(t, ok)
	linkedOther, ok := linked.Module(otherName)
	require.True(t, ok)
	require.Same(t, other, linkedOther)
	children := linkedOwner.RPCs[0].Children[0].Children
	require.Len(t, children, 1)
	require.Equal(t, parentName, children[0].Module)
	require.Equal(t, []string{"first", "second"}, linkTestChildNames(children[0]))
}

// TestLinkReportsConflictsAsValues exercises invalid model assembly.
// VALIDATES: Unresolvable targets, duplicate children, and invalid patterns return typed errors.
// PREVENTS: A bad external graft panicking, binding to a different namespace, or hiding a conflict.
func TestLinkReportsConflictsAsValues(t *testing.T) {
	const (
		ownerName = "owner"
		external  = "external"
	)
	root := model.QualifiedName{Module: ownerName, Local: "root"}
	owner := &model.Module{Name: ownerName, Nodes: []*model.Node{{
		Name: root.Local, Module: ownerName, Kind: model.NodeContainer,
		Children: []*model.Node{linkTestLeaf(ownerName, "present")},
	}}}
	cases := []struct {
		name  string
		kind  LinkConflictKind
		graft model.Graft
		child string
	}{
		{"empty target", LinkInvalidTarget, model.Graft{}, ""},
		{"missing qualified root", LinkMissingTarget, linkTestGraft(external, external, []int{0},
			model.QualifiedName{Module: "absent", Local: root.Local}, "added"), ""},
		{"missing nested namespace", LinkMissingTarget, model.Graft{
			Target: []model.QualifiedName{root, {Module: external, Local: "present"}},
			Nodes:  []*model.Node{linkTestLeaf(external, "added")},
		}, ""},
		{"leaf target", LinkNonAugmentableTarget, model.Graft{
			Target: []model.QualifiedName{root, {Module: ownerName, Local: "present"}},
			Nodes:  []*model.Node{linkTestLeaf(external, "added")},
		}, ""},
		{"existing child", LinkDuplicateChild, linkTestGraft(external, external, []int{0},
			root, "present"), "present"},
		{"repeated child in one graft", LinkDuplicateChild, linkTestGraft(external, external, []int{0},
			root, "added", "added"), "added"},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			test.graft.Origin.Location = model.Location{File: "external.yang", Line: 11, Column: 3}
			linked, err := Link([]*model.Module{owner, {Name: external, Grafts: []model.Graft{test.graft}}})
			require.Nil(t, linked)
			var conflict *LinkConflict
			require.ErrorAs(t, err, &conflict)
			require.Equal(t, test.kind, conflict.Kind)
			require.Equal(t, external, conflict.Module)
			require.Equal(t, test.graft.Target, conflict.Target)
			require.Equal(t, test.child, conflict.Child)
			require.ErrorContains(t, err, "external.yang:11:3")
		})
	}

	linked, err := Link([]*model.Module{{Name: external, Patterns: []model.Pattern{{Expression: "("}}}})
	require.Nil(t, linked)
	var conflict *LinkConflict
	require.ErrorAs(t, err, &conflict)
	require.Equal(t, LinkInvalidPattern, conflict.Kind)
	require.Equal(t, external, conflict.Module)
	require.ErrorContains(t, err, "pattern")
}

// TestLinkNeverWritesItsInput compares candidates before and after a failed join.
// VALIDATES: Link copies only modified paths and leaves the input's spare slice capacity untouched.
// PREVENTS: A contributed child leaking into a previously published schema.
func TestLinkNeverWritesItsInput(t *testing.T) {
	const (
		ownerName = "owner"
		author    = "author"
	)
	root := model.QualifiedName{Module: ownerName, Local: "root"}
	unchanged := linkTestLeaf(ownerName, "existing")
	spare := linkTestLeaf(ownerName, "outside-length")
	children := []*model.Node{unchanged, spare}
	owner := &model.Module{Name: ownerName, Nodes: []*model.Node{
		{Name: root.Local, Module: ownerName, Kind: model.NodeContainer, Children: children[:1]},
		linkTestLeaf(ownerName, "other-root"),
	}}
	builtins, err := Link([]*model.Module{owner})
	require.NoError(t, err)

	module := &model.Module{Name: author, Grafts: []model.Graft{
		linkTestGraft(author, author, []int{1}, root, "new"),
	}}
	linked, err := Link([]*model.Module{owner, module})
	require.NoError(t, err)
	updated, ok := linked.Module(ownerName)
	require.True(t, ok)
	require.NotSame(t, owner, updated)
	require.NotSame(t, owner.Nodes[0], updated.Nodes[0])
	require.Same(t, owner.Nodes[1], updated.Nodes[1])
	require.Same(t, unchanged, updated.Nodes[0].Children[0])
	require.Equal(t, []string{"existing", "new"}, linkTestChildNames(updated.Nodes[0]))

	conflict := &model.Module{Name: "zulu", Grafts: []model.Graft{
		linkTestGraft("zulu", "zulu", []int{1}, root, "new"),
	}}
	bad, err := Link([]*model.Module{owner, module, conflict})
	require.Error(t, err)
	require.Nil(t, bad)
	original, ok := builtins.Module(ownerName)
	require.True(t, ok)
	require.Same(t, owner, original)
	require.Equal(t, []string{"existing"}, linkTestChildNames(original.Nodes[0]))
	require.Equal(t, []string{"existing", "new"}, linkTestChildNames(updated.Nodes[0]))
	require.Same(t, spare, children[1])
	require.Equal(t, author, module.Grafts[0].Nodes[0].Module)
}

// TestLinkImplicitOperationSectionsFollowDefinitionOrder gives the output
// graft the earlier key, then checks both implicit section order and an
// explicit output that must retain its declaration position.
func TestLinkImplicitOperationSectionsFollowDefinitionOrder(t *testing.T) {
	const ownerName = "owner"
	declaredOutput := &model.Node{
		Name: "output", Module: ownerName, Kind: model.NodeOutput,
		Origin: model.Origin{Module: ownerName, Source: ownerName},
	}
	bare := &model.Node{Name: "bare", Module: ownerName, Kind: model.NodeRPC}
	declared := &model.Node{
		Name: "declared", Module: ownerName, Kind: model.NodeRPC, Children: []*model.Node{declaredOutput},
	}
	owner := &model.Module{Name: ownerName, RPCs: []*model.Node{bare, declared}}
	graft := func(module, operation, section string) model.Graft {
		return model.Graft{
			Order: model.OrderKey{Module: module, Source: module, Position: []int{0}},
			Target: []model.QualifiedName{
				{Module: ownerName, Local: operation},
				{Module: ownerName, Local: section},
			},
			Nodes: []*model.Node{linkTestLeaf(module, "parameter")},
		}
	}
	output := &model.Module{Name: "alpha", Grafts: []model.Graft{graft("alpha", "bare", "output")}}
	input := &model.Module{Name: "beta", Grafts: []model.Graft{
		graft("beta", "bare", "input"), graft("beta", "declared", "input"),
	}}

	linked, err := Link([]*model.Module{input, owner, output})
	require.NoError(t, err)
	updated, found := linked.Module(ownerName)
	require.True(t, found)
	require.Equal(t, []string{"input", "output"}, linkTestChildNames(updated.RPCs[0]))
	require.Equal(t, []string{"output", "input"}, linkTestChildNames(updated.RPCs[1]))
	require.Empty(t, bare.Children)
	require.Equal(t, []string{"output"}, linkTestChildNames(declared))
	require.Same(t, declaredOutput, updated.RPCs[1].Children[0])
}

func linkTestLeaf(module, name string) *model.Node {
	return &model.Node{Name: name, Module: module, Kind: model.NodeLeaf}
}

func linkTestGraft(module, source string, position []int, target model.QualifiedName, names ...string) model.Graft {
	graft := model.Graft{
		Target: []model.QualifiedName{target},
		Order:  model.OrderKey{Module: module, Source: source, Position: position},
		Nodes:  make([]*model.Node, 0, len(names)),
	}
	for _, name := range names {
		graft.Nodes = append(graft.Nodes, linkTestLeaf(module, name))
	}
	return graft
}

func linkTestChildNames(node *model.Node) []string {
	names := make([]string, 0, len(node.Children))
	for _, child := range node.Children {
		names = append(names, child.Name)
	}
	return names
}
