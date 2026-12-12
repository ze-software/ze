// Design: docs/architecture/config/syntax.md — inline config arg parsing
// Overview: setparser.go — config parser core

package config

import (
	"errors"
	"fmt"
	"strings"
)

var errParseinlineargsParentSchemaNodeMustNot = errors.New("ParseInlineArgs: parent schema node must not be nil")

// ParseInlineArgs builds a Tree from a flat sequence of schema-driven key-value
// tokens. The schema determines how many tokens each field consumes:
// a leaf consumes name + value (2 tokens), a container consumes name + recurse.
//
// Example: ["remote", "as", "65001", "receive-hold-time", "90"] with a peer-fields
// schema node produces a Tree with remote.as=65001 and receive-hold-time=90.
//
// Unlike Parse which handles "set path value" lines, this handles inline
// args where multiple fields are concatenated without delimiters.
// parent MUST NOT be nil.
func ParseInlineArgs(parent Node, args []string) (*Tree, error) {
	if parent == nil {
		return nil, errParseinlineargsParentSchemaNodeMustNot
	}
	tree := NewTree()
	remaining := args
	for len(remaining) > 0 {
		consumed, err := consumeOneField(tree, parent, remaining)
		if err != nil {
			return nil, err
		}
		remaining = remaining[consumed:]
	}
	return tree, nil
}

// consumeOneField uses the schema to greedily consume tokens for one field
// setting and stores the result in tree. Returns the number of tokens consumed.
//
// Supported schema node types:
//   - NodeLeaf: name + value (2 tokens)
//   - NodeContainer: name + recurse into children
//   - NodeList: name + key + recurse into list entry children
//   - NodeFlex: like container (recurse if next token is a known child), else name + value (2 tokens)
func consumeOneField(tree *Tree, parent Node, tokens []string) (int, error) {
	name := strings.ToLower(tokens[0])

	child := resolveSchemaNode(nil, parent, name)
	if child == nil {
		return 0, fmt.Errorf("unknown option: %s", tokens[0])
	}

	switch child.Kind() {
	case NodeLeaf:
		if len(tokens) < 2 {
			return 0, fmt.Errorf("missing value for %s", name)
		}
		// A $9$ key decodes as it does in the hierarchical form (parseLeaf).
		secretLeaf, _ := child.(*LeafNode)
		value, err := decodeSecretLeaf(tree, name, secretLeaf, tokens[1])
		if err != nil {
			return 0, err
		}
		if err := validateLeafValue(child, name, value); err != nil {
			return 0, err
		}
		if leaf, ok := child.(*LeafNode); ok {
			value = NormalizeLeafNodeValue(leaf, value)
		}
		if RejectsEmptyList(child) {
			tree.KeepEmptyList(name)
			tree.AddMultiValueMember(name, NormalizeLeafListMember(child, value))
			return 2, nil
		}
		if _, multi := child.(*MultiLeafNode); multi {
			tree.SetSlice(name, []string{value})
			return 2, nil
		}
		tree.Set(name, value)
		return 2, nil

	case NodeContainer:
		if len(tokens) < 2 {
			return 0, fmt.Errorf("%s requires a sub-key", name)
		}
		childTree := tree.GetOrCreateContainer(name)
		innerConsumed, err := consumeOneField(childTree, child, tokens[1:])
		if err != nil {
			return 0, err
		}
		return 1 + innerConsumed, nil

	case NodeList:
		// List: name + key + field path. E.g., "family ipv4/unicast mode enable"
		if len(tokens) < 3 {
			return 0, fmt.Errorf("%s requires key and field", name)
		}
		key := tokens[1]
		if list, ok := child.(*ListNode); ok {
			key = list.normalizeFirstKey(key)
		}
		entries := tree.GetList(name)
		if entries == nil {
			entries = make(map[string]*Tree)
		}
		entry := entries[key]
		if entry == nil {
			entry = NewTree()
			tree.AddListEntry(name, key, entry)
		}
		innerConsumed, err := consumeOneField(entry, child, tokens[2:])
		if err != nil {
			return 0, err
		}
		return 2 + innerConsumed, nil

	case NodeFlex:
		// Flex: if next token is a known child, recurse. Otherwise treat as value.
		if len(tokens) < 2 {
			return 0, fmt.Errorf("missing value for %s", name)
		}
		nextChild := resolveSchemaNode(nil, child, strings.ToLower(tokens[1]))
		if nextChild != nil {
			childTree := tree.GetOrCreateContainer(name)
			innerConsumed, err := consumeOneField(childTree, child, tokens[1:])
			if err != nil {
				return 0, err
			}
			return 1 + innerConsumed, nil
		}
		// No matching child: treat as simple value
		tree.Set(name, tokens[1])
		return 2, nil

	case NodeFreeform, NodeInlineList:
		return 0, fmt.Errorf("unsupported schema type for inline arg: %s", name)
	default:
		// Caller-supplied schema nodes form an open set of kinds.
		return 0, fmt.Errorf("unsupported schema type for inline arg: %s (%d)", name, child.Kind())
	}
}

// validateLeafValue validates a value against any leaf-like schema node type.
// Returns nil for non-leaf types (validation not applicable).
func validateLeafValue(node Node, name, value string) error {
	var typ ValueType
	//nolint:gocritic // exhaustive leaf-type dispatch, not a config switch
	if leaf, ok := node.(*LeafNode); ok {
		typ = leaf.Type
	} else if ml, ok := node.(*MultiLeafNode); ok {
		typ = ml.Type
	} else if bl, ok := node.(*BracketLeafListNode); ok {
		typ = bl.Type
	} else if va, ok := node.(*ValueOrArrayNode); ok {
		typ = va.Type
	} else {
		return nil // enum nodes and non-leaf types: no type validation here
	}
	if err := ValidateValue(typ, value); err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	return nil
}
