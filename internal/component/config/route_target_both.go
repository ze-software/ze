// Design: docs/architecture/config/syntax.md -- route-target both expansion
// Related: password_hash.go -- sibling ephemeral-input transform ApplyPasswordHashing
// RFC: standards/rfc/short/rfc4360.md -- Route Target extended community equivalence (Section 2)

package config

import (
	"fmt"

	"github.com/ze-software/ze/internal/core/bgp/attribute"
)

type parsedRouteTarget struct {
	ec        attribute.ExtendedCommunity
	canonical string
	inactive  bool
}

// ExpandRouteTargetBoth walks tree along schema and expands every ephemeral
// `route-target/both` leaf-list into canonical, deduplicated `import` and
// `export` leaf-lists, removing `both` so subsequent single-direction edits
// keep the other direction intact and serialized output stays canonical.
//
// An absent `both` list is a no-op, making repeated calls idempotent. An empty
// `both` list is removed without altering `import` or `export`. If any `both`
// member fails attribute.ParseRouteTarget, ExpandRouteTargetBoth returns an
// error and leaves `both` intact so the caller can abort safely.
func ExpandRouteTargetBoth(tree *Tree, schema *Schema) (bool, error) {
	if tree == nil {
		return false, nil
	}
	if schema == nil {
		return false, nil
	}
	return walkRouteTargetBoth(tree, schema.root)
}

func walkRouteTargetBoth(tree *Tree, node Node) (bool, error) {
	if isRouteTargetPolicyContainer(node) {
		return expandRouteTargetContainer(tree)
	}
	cp, ok := node.(ChildProvider)
	if !ok {
		return false, nil
	}
	changed := false
	for _, childName := range cp.Children() {
		child := cp.Get(childName)
		childChanged, err := descendRouteTargetBoth(tree, childName, child)
		if err != nil {
			return false, err
		}
		if childChanged {
			changed = true
		}
	}
	return changed, nil
}

func descendRouteTargetBoth(tree *Tree, name string, node Node) (bool, error) {
	switch node.(type) {
	case *ContainerNode, *FlexNode:
		sub := tree.GetContainer(name)
		if sub == nil {
			return false, nil
		}
		return walkRouteTargetBoth(sub, node)
	case *ListNode, *InlineListNode:
		changed := false
		for _, entry := range tree.GetList(name) {
			entryChanged, err := walkRouteTargetBoth(entry, node)
			if err != nil {
				return false, err
			}
			if entryChanged {
				changed = true
			}
		}
		return changed, nil
	case *LeafNode, *MultiLeafNode, *BracketLeafListNode, *ValueOrArrayNode, *FreeformNode:
		return false, nil
	default:
		return false, fmt.Errorf("route-target both walk: unsupported schema node %T", node)
	}
}

func isEphemeralRouteTargetNode(node Node) bool {
	switch n := node.(type) {
	case *ValueOrArrayNode:
		return n.Ephemeral
	case *BracketLeafListNode:
		return n.Ephemeral
	default:
		return false
	}
}

func isRouteTargetListNode(node Node) bool {
	switch node.(type) {
	case *ValueOrArrayNode, *BracketLeafListNode:
		return true
	default:
		return false
	}
}

func isRouteTargetPolicyContainer(node Node) bool {
	cn, ok := node.(*ContainerNode)
	if !ok {
		return false
	}
	if !isEphemeralRouteTargetNode(cn.Get("both")) {
		return false
	}
	if !isRouteTargetListNode(cn.Get("import")) {
		return false
	}
	return isRouteTargetListNode(cn.Get("export"))
}

func (t *Tree) hasMultiValue(name string) bool {
	t.mu.RLock()
	defer t.mu.RUnlock()
	_, ok := t.multiValues[name]
	return ok
}

func expandRouteTargetContainer(sub *Tree) (bool, error) {
	wholeInactive := sub.IsLeafInactive("both")
	present := sub.hasMultiValue("both")
	if !present {
		if !wholeInactive {
			return false, nil
		}
	}

	states := sub.GetMultiValuesState("both")
	if len(states) == 0 {
		sub.removeValue("both")
		return true, nil
	}

	additions := make([]parsedRouteTarget, 0, len(states))
	for _, ms := range states {
		ec, err := attribute.ParseRouteTarget(ms.Value)
		if err != nil {
			return false, fmt.Errorf("route-target both: %w", err)
		}
		canonical, err := attribute.FormatRouteTarget(ec)
		if err != nil {
			return false, fmt.Errorf("route-target both: %w", err)
		}
		inactive := ms.Inactive
		if wholeInactive {
			inactive = true
		}
		additions = append(additions, parsedRouteTarget{
			ec:        ec,
			canonical: canonical,
			inactive:  inactive,
		})
	}

	mergeRouteTargetList(sub, "import", additions)
	mergeRouteTargetList(sub, "export", additions)
	sub.removeValue("both")
	return true, nil
}

func mergeRouteTargetList(sub *Tree, leafName string, additions []parsedRouteTarget) {
	existing := sub.GetMultiValuesState(leafName)
	seen := make(map[attribute.ExtendedCommunity]int, len(existing)+len(additions))
	merged := make([]MemberState, 0, len(existing)+len(additions))

	for _, ms := range existing {
		idx := len(merged)
		merged = append(merged, ms)
		if ec, err := attribute.ParseRouteTarget(ms.Value); err == nil {
			seen[ec] = idx
		}
	}

	for _, add := range additions {
		if idx, exists := seen[add.ec]; exists {
			if !add.inactive {
				merged[idx].Inactive = false
			}
			continue
		}
		seen[add.ec] = len(merged)
		merged = append(merged, MemberState{
			Value:    add.canonical,
			Inactive: add.inactive,
		})
	}

	sub.SetMemberStates(leafName, merged)
}
