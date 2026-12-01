// Design: docs/architecture/config/yang-config-design.md -- immutable linked schema.

package yang

import (
	"sync"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config/yang/model"
)

// VALIDATES: Readers see the same immutable built-in nodes while the linker
// builds candidates that graft into the same module.
// PREVENTS: A writer racing with readers by modifying a shared node or
// writing into the spare capacity of a declaration's child slice.
func TestLinkedSchemaConcurrentReaders(t *testing.T) {
	const passes = 64
	root := model.QualifiedName{Module: "owner", Local: "root"}
	declared := linkTestLeaf(root.Module, "declared")
	spare := linkTestLeaf(root.Module, "unused")
	children := []*model.Node{declared, spare}
	owner := &model.Module{Name: root.Module, Nodes: []*model.Node{{
		Name: root.Local, Module: root.Module, Kind: model.NodeContainer, Children: children[:1],
	}}}
	graft := linkTestGraft("overlay", "overlay", []int{0}, root, "added")
	candidate := []*model.Module{owner, {Name: "overlay", Grafts: []model.Graft{graft}}}

	linked, err := Link([]*model.Module{owner})
	require.NoError(t, err)
	held := linked.ModuleRoot(root.Module).Child(root.Local)
	require.True(t, held.Valid())

	start := make(chan struct{})
	var workers sync.WaitGroup
	for range 4 {
		workers.Go(func() {
			<-start
			for range passes {
				if held.Child("declared").Node() != declared {
					t.Error("the held schema lost its declared child")
					return
				}
				if held.Child("added").Valid() {
					t.Error("the held schema gained the candidate's child")
					return
				}
				if children[1] != spare {
					t.Error("the linker overwrote the declaration's spare child slot")
					return
				}
			}
		})
	}
	workers.Go(func() {
		<-start
		for range passes {
			next, err := Link(candidate)
			if err != nil {
				t.Errorf("link candidate: %v", err)
				return
			}
			newRoot := next.ModuleRoot(root.Module).Child(root.Local)
			if newRoot.Child("added").Node() != graft.Nodes[0] {
				t.Error("the candidate's graft is missing")
				return
			}
		}
	})
	close(start)
	workers.Wait()
}

// VALIDATES: A missing generated graft target reaches the built-in loader
// boundary as a typed conflict with the originating declaration and path.
// PREVENTS: A broken compiled module appearing to link after its graft is lost.
func TestGraftMissingTargetIsBUG(t *testing.T) {
	root := model.QualifiedName{Module: "owner", Local: "root"}
	owner := &model.Module{Name: root.Module, Nodes: []*model.Node{{
		Name: root.Local, Module: root.Module, Kind: model.NodeContainer,
	}}}
	graft := linkTestGraft("overlay", "overlay", []int{0}, root, "added")
	graft.Target = append(graft.Target, model.QualifiedName{Module: root.Module, Local: "missing"})
	graft.Origin.Location = model.Location{File: "overlay.yang", Line: 9, Column: 5}
	overlay := &model.Module{Name: "overlay", Grafts: []model.Graft{graft}}

	// DefaultLoader reports this conflict as a built-in BUG. Use Link's
	// boundary to check it without changing the process's registrations.
	linked, err := Link([]*model.Module{owner, overlay})
	require.Nil(t, linked)
	var conflict *LinkConflict
	require.ErrorAs(t, err, &conflict)
	require.Equal(t, LinkMissingTarget, conflict.Kind)
	require.Equal(t, overlay.Name, conflict.Module)
	require.Equal(t, graft.Origin.Location, conflict.Location)
	require.Equal(t, graft.Target, conflict.Target)
	require.EqualError(t, err, `overlay.yang:9:5: module "overlay" graft target "/owner:root/owner:missing" does not exist`)
}
