// Design: docs/architecture/config/syntax.md — set-format entry writers
// Overview: setparser.go — config parser core
// Related: setparser_meta.go — metadata-annotated parsing (ParseWithMeta)

package config

import "github.com/ze-software/ze/internal/core/textbuf"

// setFreeformValue stores a freeform key-value pair.
// Format: set <path> <freeform-name> <key> [value]
// Stored as container[name] -> Tree with key=value (or key="true" for flags).
func setFreeformValue(tree *Tree, name string, tokens []string, lineNum int) error {
	if len(tokens) < 1 {
		return lineErrorf(lineNum, "freeform %s requires at least a key", name)
	}
	child := tree.GetOrCreateContainer(name)
	key := tokens[0]
	value := configTrue
	if len(tokens) > 1 {
		value = textbuf.Join(tokens[1:], " ")
	}
	child.Set(key, value)
	return nil
}

// setFlexValue handles FlexNode's forms: flag, container with children, named
// block entry, or value.
func (p *SetParser) setFlexValue(tree *Tree, flex *FlexNode, name string, tokens []string, lineNum int) error {
	if len(tokens) == 0 {
		if p.nopLine {
			if _, hasVal := tree.Get(name); !hasVal && len(tree.GetMultiValues(name)) == 0 && tree.GetContainer(name) != nil {
				return nil
			}
		}
		// Flag form: just the name with no value.
		tree.Set(name, configTrue)
		return nil
	}

	// If the first token matches a child in the flex schema, recurse into container form.
	// Checked before flexListKeyRecord because no YANG child name carries the `#N` suffix
	// a generated repeat storage key requires, so `set flex child "!list-key"` stays a leaf value.
	if flex.Get(tokens[0]) != nil {
		child := tree.GetOrCreateContainer(name)
		return p.walkAndSet(child, flex, tokens, lineNum)
	}

	// The record line of a repeat files the named entry under its storage key.
	if handled, err := p.flexListKeyRecord(tree, flex, name, tokens, lineNum); handled {
		return err
	}

	if p.nopLine && len(tokens) == 1 && tree.GetList(name)[tokens[0]] != nil {
		return nil
	}

	if isFlexListEntry(flex, tokens) {
		key := tokens[0]
		return p.walkAndSet(ensureFlexListEntry(tree, name, key), flex, tokens[1:], lineNum)
	}

	// File replay keeps each value line, unlike the editor's scalar Set.
	appendSetFlexValue(tree, name, textbuf.Join(tokens, " "))
	return nil
}

// appendSetFlexValue preserves repeated Flex lines in file order, duplicates
// included. A lone value stays scalar so the editor can replace it through Set;
// the second line promotes both values to the store the Flex printers enumerate.
func appendSetFlexValue(tree *Tree, name, value string) {
	tree.mu.Lock()
	defer tree.mu.Unlock()
	if previous, ok := tree.values[name]; ok {
		delete(tree.values, name)
		for i, key := range tree.valuesOrder {
			if key == name {
				tree.valuesOrder = append(tree.valuesOrder[:i], tree.valuesOrder[i+1:]...)
				break
			}
		}
		tree.multiValues[name] = append(tree.multiValues[name], previous, value)
		return
	}
	if len(tree.multiValues[name]) > 0 {
		tree.multiValues[name] = append(tree.multiValues[name], value)
		return
	}
	tree.storeValueLocked(name, value)
}

// isFlexListEntry reports whether the tokens after a Flex node's name address
// a named block entry, `<key> <field> ...`: the first token is no child of the
// Flex schema and the second one is. That is the line serializeSetFlex and
// writeFlexLines write for each list entry, which the hierarchical parser read
// from `<name> <key> { <field> ...; }` (parseFlexValue). Any other token run is
// the Flex value.
func isFlexListEntry(flex *FlexNode, tokens []string) bool {
	if len(tokens) < 2 {
		return false
	}
	if flex.Get(tokens[0]) != nil {
		return false
	}
	return flex.Get(tokens[1]) != nil
}

// ensureFlexListEntry returns the entry key of the Flex list name, recording a
// new one after the entries already read, so the entries keep their written
// order.
func ensureFlexListEntry(tree *Tree, name, key string) *Tree {
	if entry := tree.GetList(name)[key]; entry != nil {
		return entry
	}
	entry := NewTree()
	tree.AddListEntry(name, key, entry)
	return entry
}

// walkAndSetListEntry creates or finds a list entry and recurses.
func (p *SetParser) walkAndSetListEntry(tree *Tree, list *ListNode, name string, tokens []string, lineNum int) error {
	if err := p.lineKeyRefusal(tree, lineNum, list, name, tokens); err != nil {
		return err
	}
	addr, err := parseListAddressForTree(tree, name, list, tokens)
	if err != nil {
		return p.addressLineRefusal(lineNum, tokens, err)
	}
	// The creator judges the first key value as typed, `default` and `x#3`
	// included.
	entry, err := p.lineEntry(tree, list, tokens, addr)
	if err != nil {
		return p.keyLineRefusal(lineNum, name, tokens, err)
	}
	return p.walkAndSet(entry, list, tokens[addr.Tokens:], lineNum)
}

// walkAndSetInlineListEntry creates or finds an inline list entry and recurses.
func (p *SetParser) walkAndSetInlineListEntry(tree *Tree, il *InlineListNode, name string, tokens []string, lineNum int) error {
	key := tokens[0]
	entries := tree.GetList(name)
	var entry *Tree
	if entries != nil {
		entry = entries[key]
	}
	if entry == nil {
		if err := p.validateInlineListKey(tree, lineNum, il, name, key, tokens); err != nil {
			return err
		}
		entry = NewTree()
		tree.AddListEntry(name, key, entry)
	}
	return p.walkAndSet(entry, il, tokens[1:], lineNum)
}

// validateInlineListKey checks key against il.KeyType when key does not
// address an existing repeat entry in tree.
func (p *SetParser) validateInlineListKey(tree *Tree, lineNum int, il *InlineListNode, name, key string, tokens []string) error {
	if _, repeat := tree.listRepeat(name, key); repeat {
		return nil
	}
	if err := ValidateValue(il.KeyType, key); err != nil {
		return p.keyLineRefusal(lineNum, name, tokens, err)
	}
	return nil
}
