// Design: docs/architecture/config/syntax.md -- which differences between two trees are configuration changes
// Overview: prune.go -- the comparison this file names the result of
// Related: change_file.go -- PendingChange, the record a difference is listed with

package config

import (
	"slices"
)

// SubtreeDifference lists what tree holds differently from baseline, two states
// of the node at path: baseline is the old one and tree the new one. It answers
// nothing exactly when SubtreesEqual(tree, baseline, node) is true, because every
// step asks the comparison of prune.go first and names only what that refuses.
//
// A nil tree means the node was removed, a nil baseline that it was added. path
// is the address of the node itself, list keys included. To compare one whole
// list, pass Tree.ListSubtree of both trees with the node and the path of the
// parent that holds the list.
//
// changes holds one record for each setting, with its old value in Previous and
// its new one in Value. An added or removed list entry or presence container has
// a record of its own, with no value, before those of its settings. A leaf-list
// has one record for each member, and an inactive mark one of its own kind.
//
// reordered holds the address of each list and leaf-list whose common entries
// changed their order. An order is no setting, so no record can carry it, and
// the caller MUST say it in words.
//
// The values are raw. The caller MUST mask secrets before it shows them. User
// and SessionID stay empty, because a tree does not say who changed it. The
// caller MUST NOT change either tree during the call.
func SubtreeDifference(tree, baseline *Tree, node Node, path EditTokens) (changes []PendingChange, reordered []EditTokens) {
	var found subtreeDifference
	if !SubtreesEqual(tree, baseline, node) {
		found.addNode(tree, baseline, node, path)
	}
	return found.changes, found.reordered
}

// subtreeDifference collects what one SubtreeDifference call finds.
type subtreeDifference struct {
	changes   []PendingChange
	reordered []EditTokens
}

// size counts the findings, so a step can tell whether it named its difference.
func (d *subtreeDifference) size() int {
	return len(d.changes) + len(d.reordered)
}

func (d *subtreeDifference) add(kind PendingChangeKind, path EditTokens, previous, value, member string) {
	d.changes = append(d.changes, PendingChange{
		Kind: kind, Path: path.String(), Previous: previous, Value: value, Member: member,
	})
}

// addNode names the difference of a container or of one list entry. The caller
// MUST have found the two unequal. Recursion follows the finite parsed tree.
func (d *subtreeDifference) addNode(tree, baseline *Tree, node Node, path EditTokens) {
	kind := PendingChangeSet
	if tree == nil {
		kind = PendingChangeDelete
	}
	oneSided := tree == nil || baseline == nil
	before := d.size()
	if oneSided && standsAlone(node) {
		d.add(kind, path, "", "", "")
	}
	// An empty tree in place of the missing one lists every setting of the other.
	if baseline == nil {
		baseline = NewTree()
	}
	if tree == nil {
		tree = NewTree()
	} else if tree.IsInactive() != baseline.IsInactive() {
		d.add(toggleKind(tree.IsInactive()), path, "", "", "")
	}

	parent, modeled := node.(ChildProvider)
	if modeled {
		for _, name := range parent.Children() {
			child := parent.Get(name)
			if pruneChildEqual(tree, baseline, name, child) {
				continue
			}
			if oneSided && addressHolds(node, path, name, tree, baseline) {
				continue
			}
			d.addChild(tree, baseline, name, child, path)
		}
	}
	d.addExtraValues(tree, baseline, node, path)

	if d.size() == before {
		// A container that holds nothing: its presence is the whole difference.
		d.add(kind, path, "", "", "")
	}
}

// standsAlone reports whether the presence of the node is configuration by
// itself. Any other container is there only for what it holds.
func standsAlone(node Node) bool {
	switch n := node.(type) {
	case *ListNode, *InlineListNode:
		return true
	case *ContainerNode:
		return n.Presence
	}
	return false
}

// addressHolds reports whether path, the address of a list entry, already names
// the key leaf name with the value one of the trees holds. A list keyed by
// several leaves stores them in the entry too, and the record of the entry shows
// them.
func addressHolds(node Node, path EditTokens, name string, tree, baseline *Tree) bool {
	list, isList := node.(*ListNode)
	if !isList {
		return false
	}
	if !list.isNonFirstKeyLeaf(name) {
		return false
	}
	value, held := tree.Get(name)
	if !held {
		value, _ = baseline.Get(name)
	}
	for i := len(path) - 2; i > 0; i -= 2 {
		if path[i] == name && path[i+1] == value {
			return true
		}
	}
	return false
}

// addChild names the difference of the child name of two trees. The caller MUST
// have found it unequal with pruneChildEqual.
func (d *subtreeDifference) addChild(tree, baseline *Tree, name string, node Node, parent EditTokens) {
	path := childPath(parent, name)
	before := d.size()

	value, base := differenceValueOf(tree, name, node), differenceValueOf(baseline, name, node)
	if value.membersOnly() && base.membersOnly() {
		d.addMembers(path, value.members, base.members)
	} else {
		d.addValue(path, value, base)
	}
	d.addLeafMarks(tree, baseline, name, path, value.held, base.held)

	sub, baseSub := tree.GetContainer(name), baseline.GetContainer(name)
	if !SubtreesEqual(sub, baseSub, node) {
		d.addNode(sub, baseSub, node, path)
	}
	d.addEntries(tree, baseline, name, node, path)

	if d.size() == before {
		// The comparison refused the child for a state no record can hold, such as
		// a mark on a member neither tree has. Its address says where to look.
		d.add(PendingChangeSet, path, "", "", "")
	}
}

// differenceValue is the value a tree holds under one name, as its printer
// reads it.
type differenceValue struct {
	text    string
	held    bool
	members []string // leaf-lists only
}

// membersOnly reports whether the value can be compared one member at a time: a
// leaf-list with members, or no value at all. An empty leaf-list that is present
// is a value of its own.
func (v differenceValue) membersOnly() bool {
	if len(v.members) > 0 {
		return true
	}
	return !v.held
}

// differenceValueOf reads the store that pruneScalarEqual compares for the kind
// of node. A kind with no value on its parent answers one that is not held.
func differenceValueOf(tree *Tree, name string, node Node) differenceValue {
	tree.mu.RLock()
	defer tree.mu.RUnlock()
	text, held := tree.values[name]
	switch n := node.(type) {
	case *LeafNode:
		if n.Type == TypeEmpty {
			text = "" // The leaf is a flag, and its name is all config prints.
		}
		return differenceValue{text: n.valueText(text), held: held}
	case *MultiLeafNode:
		text, held = multiLeafText(tree, name)
	case *BracketLeafListNode:
		text, held = bracketBody(tree, name)
		return leafListValue(text, held, tree.multiValues[name])
	case *ValueOrArrayNode:
		members, present := tree.multiValues[name]
		return leafListValue(JoinLeafListMembers(members), present, members)
	case *FlexNode:
		return flexDifferenceValue(tree, name)
	case *ContainerNode:
		if n.Presence {
			return flexDifferenceValue(tree, name)
		}
		return differenceValue{}
	case *ListNode, *InlineListNode, *FreeformNode:
		return differenceValue{}
	}
	return differenceValue{text: text, held: held}
}

func leafListValue(text string, held bool, members []string) differenceValue {
	if held && text == "" {
		text = EmptyLeafList
	}
	return differenceValue{text: text, held: held, members: slices.Clone(members)}
}

// flexDifferenceValue follows pruneFlexValuesEqual: the scalar hides the
// sequence, and one scalar is the same as a sequence of one. The caller holds
// the read lock of tree.
func flexDifferenceValue(tree *Tree, name string) differenceValue {
	if value, held := tree.values[name]; held {
		return differenceValue{text: JoinLeafListMembers([]string{value}), held: true}
	}
	members := tree.multiValues[name]
	return differenceValue{text: JoinLeafListMembers(members), held: len(members) > 0}
}

func (d *subtreeDifference) addValue(path EditTokens, value, base differenceValue) {
	if value.held {
		if !base.held || value.text != base.text {
			d.add(PendingChangeSet, path, base.text, value.text, "")
		}
		return
	}
	if base.held {
		d.add(PendingChangeDelete, path, base.text, "", "")
	}
}

// addMembers names the members of a leaf-list that came and went. A sequence can
// hold a member several times, so occurrences are counted. The members both hold
// are taken from the front of each list, and those in another order are a
// reordering.
func (d *subtreeDifference) addMembers(path EditTokens, members, baseMembers []string) {
	baseKept, removed := splitMembers(baseMembers, members)
	kept, added := splitMembers(members, baseMembers)
	for _, member := range removed {
		d.add(PendingChangeDelete, path, member, "", member)
	}
	for _, member := range added {
		d.add(PendingChangeSet, path, "", member, member)
	}
	if !slices.Equal(kept, baseKept) {
		d.reordered = append(d.reordered, path)
	}
}

// splitMembers divides members into those other holds as well and the rest.
func splitMembers(members, other []string) (common, rest []string) {
	available := make(map[string]int, len(other))
	for _, member := range other {
		available[member]++
	}
	for _, member := range members {
		if available[member] == 0 {
			rest = append(rest, member)
			continue
		}
		available[member]--
		common = append(common, member)
	}
	return common, rest
}

// addLeafMarks names the inactive marks that came and went on a leaf and on the
// members of a leaf-list. A mark that went with its value is not named, because
// the record of the removed value says it.
func (d *subtreeDifference) addLeafMarks(tree, baseline *Tree, name string, path EditTokens, held, baseHeld bool) {
	inactive := tree.IsLeafInactive(name)
	if inactive != baseline.IsLeafInactive(name) {
		if held || !baseHeld {
			d.add(toggleKind(inactive), path, "", "", "")
		}
	}
	named := make(map[string]bool)
	for _, member := range tree.GetMultiValuesState(name) {
		if named[member.Value] {
			continue
		}
		named[member.Value] = true
		if _, was := baseline.MultiValueMemberState(name, member.Value); was != member.Inactive {
			d.add(toggleKind(member.Inactive), path, "", "", member.Value)
		}
	}
}

func toggleKind(inactive bool) PendingChangeKind {
	if inactive {
		return PendingChangeDeactivate
	}
	return PendingChangeActivate
}

// addEntries names the entries of list name that went, then those that came or
// changed, each in the order of its own tree.
func (d *subtreeDifference) addEntries(tree, baseline *Tree, name string, node Node, path EditTokens) {
	entries, baseEntries := tree.GetList(name), baseline.GetList(name)
	for _, key := range orderedListKeys(baseline, name) {
		if entries[key] == nil {
			d.addNode(nil, baseEntries[key], node, entryPath(path, node, key))
		}
	}
	for _, key := range orderedListKeys(tree, name) {
		entry, base, at := entries[key], baseEntries[key], entryPath(path, node, key)
		if base != nil && tree.ListEntryKey(name, key) != baseline.ListEntryKey(name, key) {
			// One storage key written under two keys is two entries.
			d.addNode(nil, base, node, at)
			base = nil
		}
		if !SubtreesEqual(entry, base, node) {
			d.addNode(entry, base, node, at)
		}
	}
	list, isList := node.(*ListNode)
	if !isList {
		return
	}
	if list.UserOrdered && pruneListReordered(tree, baseline, name) {
		d.reordered = append(d.reordered, path)
	}
}

func orderedListKeys(tree *Tree, name string) []string {
	tree.mu.RLock()
	defer tree.mu.RUnlock()
	return ListEntryKeys(tree.lists[name], tree.listOrder[name])
}

// addExtraValues names the differences of the values the schema does not list,
// which pruneExtraValuesEqual compares: the lines of a freeform block and the
// unknown fields of a container that accepts them.
func (d *subtreeDifference) addExtraValues(tree, baseline *Tree, node Node, parent EditTokens) {
	schema, modeled := node.(ChildProvider)
	_, freeform := node.(*FreeformNode)
	names := tree.Values()
	for _, name := range baseline.Values() {
		if !slices.Contains(names, name) {
			names = append(names, name)
		}
	}
	for _, name := range names {
		if modeled && schema.Get(name) != nil {
			continue
		}
		path := childPath(parent, name)
		text, held := tree.Get(name)
		baseText, baseHeld := baseline.Get(name)
		if freeform && held && baseHeld && pruneFreeformEqual(text, baseText) {
			baseText = text
		}
		d.addValue(path, differenceValue{text: text, held: held}, differenceValue{text: baseText, held: baseHeld})
		inactive := tree.IsLeafInactive(name)
		if held && inactive != baseline.IsLeafInactive(name) {
			d.add(toggleKind(inactive), path, "", "", "")
		}
	}
}

// childPath and entryPath answer a path with storage of its own, so that two
// children never write to one array.
func childPath(parent EditTokens, name string) EditTokens {
	return slices.Concat(parent, EditTokens{name})
}

func entryPath(list EditTokens, node Node, key string) EditTokens {
	if keyed, isList := node.(*ListNode); isList {
		return slices.Concat(list, EditTokens(ListKeyTokens(keyed, key)))
	}
	return slices.Concat(list, EditTokens{key})
}
