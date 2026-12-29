// Design: docs/architecture/config/yang-config-design.md -- config tree mutation commands
// Overview: completer.go -- complete dispatches `insert` here
// Related: model_commands_insert.go -- the list entry form this completes
// Related: model_commands_insert_path.go -- insertTargets, the children a path can take

package cli

import (
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/config"
)

// insertPositions are the positions of a leaf-list member. A list entry takes
// the first two only.
var insertPositions = []Completion{
	{Text: config.InsertBefore, ShortHelp: "Place it before another", Type: completionKeyword},
	{Text: config.InsertAfter, ShortHelp: "Place it after another", Type: completionKeyword},
	{Text: config.InsertFirst, ShortHelp: "Place it first", Type: completionKeyword},
	{Text: config.InsertLast, ShortHelp: "Place it last", Type: completionKeyword},
}

// completeInsertPath completes the two forms of insert. It walks the words to
// the first leaf-list, or to the first list entry no child of the list follows,
// so a position word is recognized by its place and never by its spelling.
func (c *completion) completeInsertPath(tokens, contextPath []string, endsWithSpace bool) []Completion {
	typed, prefix := tokens, ""
	if !endsWithSpace && len(tokens) > 0 {
		typed, prefix = tokens[:len(tokens)-1], tokens[len(tokens)-1]
	}

	if listPath, address, inside := c.insertInsideEntry(contextPath, typed); inside {
		return c.insertEntryCompletions(listPath, address, typed, prefix)
	}
	path := slices.Clone(contextPath)
	for len(typed) > 0 {
		if c.isLeafList(path) {
			return c.insertMemberCompletions(path, typed, prefix)
		}
		if !c.isListNeedingKey(path) {
			path = append(path, typed[0])
			typed = typed[1:]
			continue
		}
		list := c.getEntry(path)
		if !listRestStartsWithKey(list, typed) {
			path = append(path, typed[0])
			typed = typed[1:]
			continue
		}
		span := config.ListAddressSpan(strings.Fields(list.List.Key), typed, func(string) bool { return false })
		if span < len(typed) && effectiveChild(list, typed[span]) != nil {
			path = append(path, typed[:span]...)
			typed = typed[span:]
			continue
		}
		return c.insertEntryCompletions(path, typed[:span], typed[span:], prefix)
	}
	if c.isListNeedingKey(path) {
		return c.insertEntryKeys(path, nil, prefix)
	}
	return c.insertPathWords(path, prefix)
}

// insertInsideEntry splits contextPath into its list and the address of the entry
// it ends at. inside reports that typed goes on with the place of that entry:
// nothing is typed yet, or a position word that is no child of the entry.
func (c *completion) insertInsideEntry(contextPath, typed []string) (listPath, address []string, inside bool) {
	schema, err := c.valueSchema()
	// refuse-by-default: guards completeInsertPath -- without the schema the position is no known entry, and insertPathWords then offers nothing
	if err != nil {
		return nil, nil, false
	}
	entry, ok, err := config.WalkListEntryPath(schema, contextPath)
	// refuse-by-default: guards completeInsertPath -- a position that names no entry has none to move, so the words are completed as a path
	if err != nil {
		return nil, nil, false
	}
	// refuse-by-default: guards completeInsertPath -- the position is no entry, so there is none to move and the words are completed as a path
	if !ok {
		return nil, nil, false
	}
	if entry.End != len(contextPath) {
		return nil, nil, false
	}
	at := len(entry.ParentPath) + 1
	if len(typed) == 0 {
		return contextPath[:at], contextPath[at:], true
	}
	if !isInsertSide(typed[0]) {
		return nil, nil, false
	}
	if effectiveChild(c.getEntry(contextPath[:at]), typed[0]) != nil {
		return nil, nil, false
	}
	return contextPath[:at], contextPath[at:], true
}

// insertPathWords completes the word behind path: a child that insertTargets
// accepts there, a value of the leaf-list path ends at, or a value of the key
// leaf path ends at inside an entry address. A plain leaf is refused by insert,
// so neither its name nor its value is offered.
func (c *completion) insertPathWords(path []string, prefix string) []Completion {
	schema, err := c.valueSchema()
	// refuse-by-default: guards completeInsertPath -- without the schema no word is known to be one insert accepts, so Tab offers none
	if err != nil {
		return nil
	}
	if isLeafListNode(schema.LookupTokenPath(path)) {
		return c.matchChildren(path, prefix)
	}
	if c.isInsertKeyLeaf(path) {
		return c.matchChildren(path, prefix)
	}
	scope, holds := insertScopeIn(schema, path)
	// refuse-by-default: guards completeInsertPath -- nothing stands under a plain leaf or an unknown path, and insert refuses both
	if !holds {
		return nil
	}
	targets := insertTargets(scope)
	return slices.DeleteFunc(c.matchChildren(path, prefix), func(child Completion) bool {
		return !slices.Contains(targets, child.Text)
	})
}

// isInsertKeyLeaf reports whether path ends at a key leaf behind the first of
// its list, named inside an entry: its value goes on with the entry address.
func (c *completion) isInsertKeyLeaf(path []string) bool {
	if len(path) == 0 {
		return false
	}
	entry := path[:len(path)-1]
	list := c.getEntry(entry)
	if !list.IsList() {
		return false
	}
	if c.isListNeedingKey(entry) {
		return false // the entry is not named yet
	}
	return slices.Index(strings.Fields(list.List.Key), path[len(path)-1]) > 0
}

// insertKeyLeafNames completes the name of a key leaf that goes on with an
// entry address: address holds its finished words, the first key value first.
// A list with one key leaf has none.
func insertKeyLeafNames(keyLeaves, address []string, prefix string) []Completion {
	if len(keyLeaves) < 2 {
		return nil
	}
	pairs := address[1:]
	if prefix != "" {
		pairs = append(slices.Clone(pairs), prefix)
	}
	return keyLeafNameCompletions(keyLeaves[1:], pairs, prefix == "")
}

// insertMemberCompletions completes what follows the leaf-list at path: words
// are the finished ones, the member first.
func (c *completion) insertMemberCompletions(path, words []string, prefix string) []Completion {
	switch len(words) {
	case 1:
		return filterCompletions(insertPositions, prefix)
	case 2:
		if words[1] != config.InsertBefore && words[1] != config.InsertAfter {
			return nil
		}
	default:
		return nil
	}
	holder := c.navigateTreeToPath(path[:len(path)-1])
	if holder == nil {
		return nil
	}
	name := path[len(path)-1]
	var members []Completion
	for _, member := range holder.GetMultiValues(name) {
		if member != words[0] {
			members = append(members, Completion{Text: member, ShortHelp: name, Type: completionKeyword})
		}
	}
	return filterCompletions(members, prefix)
}

// insertEntryCompletions completes what follows an entry of the list at
// listPath: address holds the words of the entry, and rest the finished words
// after it, the position first.
func (c *completion) insertEntryCompletions(listPath, address, rest []string, prefix string) []Completion {
	keyLeaves := strings.Fields(c.getEntry(listPath).List.Key)
	if len(rest) == 0 {
		// The address can go on with another key leaf, and the path into the
		// entry, to a leaf-list or a list it holds.
		var positions []Completion
		if c.insertEntryHeld(listPath, address) {
			positions = insertPositions[:2]
		}
		return slices.Concat(
			filterCompletions(positions, prefix),
			insertKeyLeafNames(keyLeaves, address, prefix),
			c.insertPathWords(slices.Concat(listPath, address), prefix))
	}
	if rest[0] != config.InsertBefore && rest[0] != config.InsertAfter {
		return nil
	}
	reference := rest[1:]
	if len(reference) == 0 {
		return c.insertEntryKeys(listPath, address, prefix)
	}
	return insertKeyLeafNames(keyLeaves, reference, prefix)
}

// insertEntryKeys offers the entries the list at listPath holds, each first key
// value once, without the entry moved addresses. It offers no new key: insert
// moves an entry that exists. An entry written without a key has no address,
// so it is left out.
func (c *completion) insertEntryKeys(listPath, moved []string, prefix string) []Completion {
	holder := c.navigateTreeToPath(listPath[:len(listPath)-1])
	if holder == nil {
		return nil
	}
	listName := listPath[len(listPath)-1]
	movedKey, hasMoved := c.insertStorageKey(listPath, moved)
	keyLeaves := strings.Fields(c.getEntry(listPath).List.Key)
	var keys []Completion
	offered := make(map[string]bool)
	for _, entry := range holder.GetListOrdered(listName) {
		first := config.ListKeyFirstValue(keyLeaves, entry.Key)
		if offered[first] {
			continue
		}
		if hasMoved && entry.Key == movedKey {
			continue
		}
		if holder.ListEntryKey(listName, entry.Key) == config.KeyDefault {
			continue
		}
		offered[first] = true
		keys = append(keys, Completion{Text: first, ShortHelp: listName, Type: completionListKey})
	}
	return filterCompletions(keys, prefix)
}

// insertEntryHeld reports whether the list at listPath holds the entry address
// names: insert moves no other, and in a list with several key leaves the first
// value alone can name none.
func (c *completion) insertEntryHeld(listPath, address []string) bool {
	key, named := c.insertStorageKey(listPath, address)
	if !named {
		return false
	}
	holder := c.navigateTreeToPath(listPath[:len(listPath)-1])
	if holder == nil {
		return false
	}
	_, held := holder.GetList(listPath[len(listPath)-1])[key]
	return held
}

// insertStorageKey answers the key the entry address names is stored under, and
// false when address is empty or the list refuses it.
func (c *completion) insertStorageKey(listPath, address []string) (string, bool) {
	if len(address) == 0 {
		return "", false
	}
	schema, err := c.valueSchema()
	if err != nil {
		return "", false
	}
	list, isList := schema.LookupTokenPath(listPath).(*config.ListNode)
	if !isList {
		return "", false
	}
	parsed, err := config.ParseListAddress(listPath[len(listPath)-1], list, address)
	if err != nil {
		return "", false
	}
	return parsed.Key, true
}
