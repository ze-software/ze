// Design: docs/architecture/config/yang-config-design.md -- defaults in a compiled schema.
// RFC: standards/rfc/short/rfc7950.md -- Sections 7.6.1 and 7.9.3, defaults in use.

package yang

import (
	"slices"

	"github.com/ze-software/ze/internal/component/config/yang/model"
)

// CaseInEffect checks the choice ancestry between member and its data
// parent. A branch holds when it alone supplies data, or when the choice
// default names it and no branch supplies data.
func CaseInEffect(member Cursor, data map[string]any) bool {
	for node := member; node.Parent().Node().IsSchemaGroup(); {
		choice, branch := node.Parent(), node
		if choice.Node().Kind == model.NodeCase {
			branch = choice
			choice = choice.Parent()
		}
		if choice.Node() == nil {
			return false
		}
		active, holding := activeCase(choice.Node(), data)
		if holding > 1 {
			return false
		}
		if active == nil {
			if !slices.Contains(choice.Node().Defaults, branch.Node().Name) {
				return false
			}
		} else if active != branch.Node() {
			return false
		}
		node = choice
	}
	return true
}

func activeCase(choice *model.Node, data map[string]any) (*model.Node, int) {
	var active *model.Node
	holding := 0
	for _, branch := range choice.Children {
		if !choiceHoldsData(branch, data) {
			continue
		}
		active = branch
		holding++
		if holding > 1 {
			break
		}
	}
	return active, holding
}

// choiceHoldsData checks a schema group or the data nodes nested in it.
func choiceHoldsData(node *model.Node, data map[string]any) bool {
	if !node.IsSchemaGroup() {
		_, present := data[node.Name]
		return present
	}
	for _, child := range node.Children {
		if choiceHoldsData(child, data) {
			return true
		}
	}
	return false
}
