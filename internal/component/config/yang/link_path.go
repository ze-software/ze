// Design: docs/architecture/config/yang-config-design.md -- modules compiled at build time.
// Related: link.go -- graft targets in the assembled schema.

package yang

import (
	"slices"

	"github.com/ze-software/ze/internal/component/config/yang/model"
)

func compiledNodeIndex(nodes []*model.Node, name model.QualifiedName) int {
	return slices.IndexFunc(nodes, func(node *model.Node) bool {
		return node != nil && node.Module == name.Module && node.Name == name.Local
	})
}

// childrenForTarget creates an undeclared input or output when an augment or
// deviation addresses it. The caller only publishes the new slice after the
// complete target has been found and the edit has succeeded.
func childrenForTarget(node *model.Node, target model.QualifiedName) []*model.Node {
	children := node.Children
	if node.Module != target.Module {
		return children
	}
	// Only an operation carries input and output children to link; every other
	// kind keeps its children.
	//exhaustive:ignore
	switch node.Kind {
	case model.NodeRPC, model.NodeAction:
	default:
		return children
	}
	if compiledNodeIndex(children, target) >= 0 {
		return children
	}
	var section model.Node
	switch target.Local {
	case "input":
		section.Kind = model.NodeInput
		section.EffectiveConfig = node.EffectiveConfig
	case "output":
		section.Kind = model.NodeOutput
		section.EffectiveConfig = model.False
	default:
		return children
	}
	section.Name = target.Local
	section.Module = node.Module
	position := len(children)
	if section.Kind == model.NodeInput {
		// Implicit sections follow the declarations, with input before
		// output. An earlier graft may have already created output.
		if output := slices.IndexFunc(children, func(child *model.Node) bool {
			return child != nil && child.Kind == model.NodeOutput && child.Origin == (model.Origin{})
		}); output >= 0 {
			position = output
		}
	}
	return slices.Insert(slices.Clone(children), position, &section)
}
