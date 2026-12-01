// Design: docs/architecture/config/yang-config-design.md -- ownership of configuration nodes.
// Related: link.go -- graft assembly before the candidate is published.

package yang

import (
	"slices"

	"github.com/ze-software/ze/internal/component/config/yang/model"
)

// checkEffectiveConfigChildren checks the nearest container or list affected
// by a graft. Choice and case steps do not give their children a separate
// namespace in Ze config. The raw graft has already found its complete
// target, but the caller still holds the original tree for provenance.
func (g pendingGraft) checkEffectiveConfigChildren(roots []*model.Node) error {
	var namespace *model.Node
	var depth int
	children := roots
	for index, step := range g.graft.Target {
		node := children[compiledNodeIndex(children, step)]
		if !node.IsSchemaGroup() {
			// This check applies to config data. Operations and their
			// parameter sections retain their own raw namespaces.
			configParent := node.Kind == model.NodeContainer || node.Kind == model.NodeList
			if !configParent {
				return nil
			}
			namespace, depth = node, index+1
		}
		children = node.Children
	}
	// refuse-by-default: guards applyToModule -- a module-level choice contributes to the existing root census
	if namespace == nil {
		return nil
	}
	if previous := g.duplicateEffectiveChild(namespace); previous != nil {
		conflict := g.conflict(LinkDuplicateEffectiveChild, previous.Name)
		conflict.ConfigParent = effectiveConfigGraftPath(roots, g.graft.Target[:depth])
		conflict.PreviousModule = previous.Module
		return conflict
	}
	return nil
}

func (g pendingGraft) duplicateEffectiveChild(namespace *model.Node) *model.Node {
	hasChoice := slices.ContainsFunc(namespace.Children, (*model.Node).IsSchemaGroup) ||
		slices.ContainsFunc(g.graft.Nodes, (*model.Node).IsSchemaGroup)
	if !hasChoice {
		// Direct-sibling collisions were already checked by appendChildren.
		return nil
	}
	added := model.Node{Children: g.graft.Nodes}
	incoming := make(map[string]*model.Node)
	for child := range added.DefinitionChildren() {
		if !occupiesConfigChildName(child) {
			continue
		}
		if previous := incoming[child.Name]; previous != nil {
			return previous
		}
		incoming[child.Name] = child
	}
	for child := range namespace.DefinitionChildren() {
		if !occupiesConfigChildName(child) {
			continue
		}
		if incoming[child.Name] != nil {
			return child
		}
	}
	return nil
}

// Actions occupy a name in the config projection. Notification bodies and
// operation parameters do not occupy names in their parent config block.
func occupiesConfigChildName(node *model.Node) bool {
	return node.Kind != model.NodeNotification && !node.IsOperationSection()
}

// effectiveConfigGraftPath omits the schema-only steps from the diagnostic.
func effectiveConfigGraftPath(children []*model.Node, path []model.QualifiedName) []model.QualifiedName {
	effective := make([]model.QualifiedName, 0, len(path))
	for _, step := range path {
		node := children[compiledNodeIndex(children, step)]
		if !node.IsSchemaGroup() {
			effective = append(effective, step)
		}
		children = node.Children
	}
	return effective
}
