// Design: docs/architecture/config/syntax.md — config parsing and loading
// Related: tree.go — Tree data structure
// Related: serialize_annotated.go — column-aware annotated serialization
// Related: prune.go — inactive node pruning

package config

import (
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/core/textbuf"
)

// Form is the shape the hierarchical printer writes a tree in. The printer is
// one walk (serializeNode). The form decides whether to shorten list entries
// and containers holding a bare flag. The parser reads both forms back to
// the same tree.
//
// Thomas's ruling (voice-transcribed): "Show compare never collapse, Save
// document in the yang format don't collapse neither, The collapse is to help
// the operator when you read the screen".
type Form uint8

const (
	// formUnspecified is the zero value, which names no form. Printing in it
	// is a Ze defect (Form.folds).
	formUnspecified Form = iota
	// FormFile writes every list entry in its block: `next { hop 192.0.2.1 {
	// } }`, `next { interface { ppp0 2 } }`. It is the form of every saved or
	// formatted text (a commit, a backup, an archive, `ze config fmt`, `ze
	// config migrate`) and of the texts `show | compare` and the editor's
	// change view walk. Serialize, SerializeSubtree and the exported entry
	// writers print it.
	FormFile
	// FormScreen writes the short forms an operator reads on a screen, and
	// nothing saves: a list entry with nothing beneath it as its key line
	// (`hop 192.0.2.1`, keyOnlyListEntry), the one entry of a list the printer
	// groups as its row on the list's own line (`interface ppp0 2`,
	// ListPrintsOneRow), and a container holding only such an entry on that
	// line (`next hop 192.0.2.1`, `next interface ppp0 2`). A container with
	// only a bare presence flag also prints on one line (`then accept`).
	// The editor's `show`, with or without columns, `ze config show`, and the web
	// terminal's `show` print it. The blame view (`SerializeBlame`) writes
	// every container as a block while using the key-only and one-row list
	// forms.
	FormScreen
)

// folds reports whether f writes the short forms of FormScreen.
func (f Form) folds() bool {
	switch f {
	case FormFile:
		return false
	case FormScreen:
		return true
	case formUnspecified:
	}
	panic("BUG: config: the printer was given no form to print in")
}

// maxInlineDepth controls the maximum container inlining depth in serialized output.
// When set to 1, a container whose one statement is a leaf is serialized
// inline in every form ("local ip 1.2.3.4" instead of
// "local {\n\tip 1.2.3.4\n}"). FormScreen writes a container inline for one
// list entry too: a key-only entry ("next hop 192.0.2.1" instead of
// "next {\n\thop 192.0.2.1 {\n\t}\n}"), or the one row of a list the printer
// would group ("next interface ppp0 2", ListPrintsOneRow). A bare presence
// flag ("then accept") ends the path too. A child block never folds into
// its parent, even when the child itself prints on one line.
const maxInlineDepth = 1

// CanInlineContainer reports whether FormFile writes a container on one line:
// its only statement is a leaf, which can be written inline without losing
// values, deactivation markers or inner comments. A container holding a list
// entry keeps its block in that form. The answer also promises that
// SerializeSubtree prints the container's body as one line, which the
// editor's change view relies on to write the inline line itself.
func CanInlineContainer(tree *Tree, node *ContainerNode) bool {
	return FormFile.canInlineContainer(tree, node)
}

// canInlineContainer reports whether f writes a container on one line: its
// only statement is one f can write inline without losing values,
// deactivation markers or inner comments.
// The schema distinguishes a leaf-list's array from repeated Flex statements:
// both use multiValues, but only the former has a one-line representation.
func (f Form) canInlineContainer(tree *Tree, node *ContainerNode) bool {
	if maxInlineDepth < 1 {
		return false
	}
	// A presence container's block always prints as a block
	// (serializePresenceContainer): its brace-less spellings are its flag and
	// value forms, so the views that ask here must not fold it either.
	if node.Presence {
		return false
	}
	tree.mu.RLock()
	defer tree.mu.RUnlock()
	if len(tree.inactiveValues) > 0 {
		return false
	}
	// A deactivated leaf-list member needs its own `inactive: <leaf>
	// <member>` statement line, which inline form cannot carry.
	if len(tree.inactiveMembers) > 0 {
		return false
	}
	// A comment inside the container, the one on its leaf included, has no
	// line of its own in the inline form. The container's own comments do:
	// above the line and after it.
	if tree.hasInnerCommentsLocked() {
		return false
	}
	// The one statement is judged by what the block would print, as
	// keyOnlyListEntry judges an entry: a ze:ephemeral child holds data the
	// printer never writes, so it is no statement. Counting it would print a
	// block first and the inline line after one reparse, and a container
	// holding only such a child would print its value on the inline line.
	name, count := printedChildrenLocked(tree, node)
	if count != 1 {
		return false
	}
	// A known schema child must have a matching writeInlineLeaf arm. A name
	// the schema does not declare (ze:allow-unknown-fields, such as a
	// subsystem level under `environment { log }`) keeps its block:
	// parseContainer reads a brace-less child only when the container
	// declares it, so the inline form of an undeclared name would not parse.
	switch child := node.Get(name).(type) {
	case *ContainerNode:
		// A bare presence flag has no block beneath it. parseContainer
		// reads "then accept" as the same flag as "then { accept; }".
		return f.folds() && child.Presence && tree.values[name] == configTrue
	case *LeafNode:
		_, held := tree.values[name]
		return held
	case *MultiLeafNode:
		_, held := multiLeafText(tree, name)
		return held
	case *BracketLeafListNode:
		if child.Ephemeral {
			return false
		}
		_, held := bracketBody(tree, name)
		return held
	case *ValueOrArrayNode:
		if child.Ephemeral {
			return false
		}
		_, present := tree.multiValues[name]
		return present
	case *ListNode:
		// A list entry leaves its block on a screen only (FormScreen).
		if !f.folds() {
			return false
		}
		return canInlineListEntry(tree, name, child)
	}
	return false
}

// canInlineListEntry reports whether list name of tree, the only statement of a
// container, is one entry FormScreen writes on the container's line: a key-only
// entry, "next hop 192.0.2.1", or the one row of a list the printer would
// group, "next interface ppp0 2" (ListPrintsOneRow). parseContainer reads
// that line back through automatic brace insertion: the list name is a child
// the container declares, so parseList reads the key and
// parseListInlineEntry stores the entry the block or the group stores.
//
// The entry's own comments refuse the fold too: the parser gives a comment on
// the folded line to the container, the statement it reads, so a comment of
// the entry would move to the container. A positional list that
// ListPrintsOneRow refuses keeps its group, which does not print as one line,
// as the promise of CanInlineContainer needs. A ze:ephemeral list never
// reaches here: printedChildrenLocked does not count it. Caller holds the
// read lock of the tree that holds entries.
func canInlineListEntry(tree *Tree, name string, list *ListNode) bool {
	entries := tree.lists[name]
	if len(entries) != 1 {
		return false
	}
	for key, entry := range entries {
		if entry == nil {
			return false
		}
		if entry.hasStatementComments() {
			return false
		}
		if listPrintsOneRowForTree(tree, name, entries, list) {
			return true
		}
		if listUsesMultiBlockForTree(tree, name, entries, list) {
			return false
		}
		return keyOnlyListEntry(entry, tree.listEntryKeyLocked(name, key), list)
	}
	return false
}

// keyOnlyListEntry reports whether a list entry sits at the edge of the
// printed tree: a key with nothing beneath it. FormScreen prints such an
// entry as its statement alone, "hop 192.0.2.1", with no braces (syntax.md,
// "Design decisions"); FormFile keeps its block, "hop 192.0.2.1 {\n}".
// parseList reads the bare line through parseListInlineEntry, which
// stores an empty entry under the key through addParsedListEntry, as
// parseListFieldBlock does for `hop 192.0.2.1 { }`.
//
// Each refusal names something the bare line cannot carry: a keyless list's
// anonymous entry has no key to write (listKeyImplicit), and neither has a repeat of it in a
// keyless list that allows repeats, a deactivated entry keeps the block
// its `inactive:` line has always opened, and a statement or a comment inside
// the entry has no line of its own. The entry's comments above it and after
// it do: the line is the entry's statement, and the parser gives them back to
// it. The line writes the key as the block's opening line writes it
// (writeListKey), so it reads back to the key the block reads back to. key is
// the key as written (Tree.ListEntryKey), never the storage key of a repeat.
//
// "Nothing beneath it" means nothing the block would print, not an empty
// tree: an entry holding only a ze:ephemeral leaf (a write-only
// plaintext-password) prints an empty block, which reads back as an empty
// entry. Judging the tree instead would print `user alice { }` first and
// `user alice` after one reparse, so the editor's validated text and its
// reparse would disagree in line count.
func keyOnlyListEntry(entry *Tree, key string, node *ListNode) bool {
	// An incomplete row must keep its braces. A bare key goes to the codec.
	if node.RowCodec != "" {
		return false
	}
	if listKeyImplicit(node, key) {
		return false
	}
	entry.mu.RLock()
	defer entry.mu.RUnlock()
	if entry.inactive {
		return false
	}
	if entry.hasInnerCommentsLocked() {
		return false
	}
	_, count := printedChildrenLocked(entry, node)
	return count == 0
}

// printedChildrenLocked counts the statements serializeTree writes for tree
// under node, one per child name, and names the last one it counted. A name
// counts when serializeNode does not skip it (a ze:ephemeral leaf, container
// or list is skipped) or when serializeExtraValues writes it, a value outside
// the schema. It mirrors the guards of serializeNode's arms; a node kind it
// does not name counts as printed, which keeps the block, the form that is
// always valid. A name held twice (a value and a block) counts twice, which
// keeps the block too. Caller holds tree.mu.RLock.
func printedChildrenLocked(tree *Tree, node ChildProvider) (name string, count int) {
	for child := range tree.values {
		childNode := node.Get(child)
		// A mirrored leaf-list or multi-leaf value is already counted once in
		// the multiValues loop below when declared in the schema.
		if _, mirrored := tree.mirrored[child]; mirrored {
			if childNode != nil {
				continue
			}
		}
		if _, isLeafList := childNode.(*ValueOrArrayNode); isLeafList {
			continue
		}
		if _, isBracket := childNode.(*BracketLeafListNode); isBracket {
			if len(tree.multiValues[child]) > 0 {
				continue
			}
		}
		if childPrints(childNode, true) {
			name, count = child, count+1
		}
	}
	for child := range tree.multiValues {
		childNode := node.Get(child)
		// serializeNode for *LeafNode only reads tree.values, never multiValues.
		if _, isLeaf := childNode.(*LeafNode); isLeaf {
			continue
		}
		if _, isMultiLeaf := childNode.(*MultiLeafNode); isMultiLeaf {
			if _, mirrored := tree.mirrored[child]; !mirrored {
				if _, hasVal := tree.values[child]; hasVal {
					continue
				}
			}
		}
		if childPrints(childNode, false) {
			name, count = child, count+1
		}
	}
	for child := range tree.containers {
		if childPrints(node.Get(child), false) {
			name, count = child, count+1
		}
	}
	for child, entries := range tree.lists {
		if len(entries) > 0 && childPrints(node.Get(child), false) {
			name, count = child, count+1
		}
	}
	return name, count
}

// childPrints reports whether serializeNode writes a statement for data an
// entry holds under a child whose schema node is child. A value with no schema
// node prints through serializeExtraValues (extraValue true); any other data
// with no schema node is never printed.
func childPrints(child Node, extraValue bool) bool {
	switch n := child.(type) {
	case nil:
		return extraValue
	case *LeafNode:
		return !n.Ephemeral
	case *ContainerNode:
		return !n.Ephemeral
	case *ListNode:
		return !n.Ephemeral
	case *BracketLeafListNode:
		return !n.Ephemeral
	case *ValueOrArrayNode:
		return !n.Ephemeral
	}
	return true
}

// writeListKey writes " key" after a list entry's name, in the spelling the
// entry's opening line uses, and nothing for the implicit key of a keyless
// list's anonymous entry (listKeyImplicit).
func writeListKey(b *textbuf.Buffer, node *ListNode, key string) {
	if listKeyImplicit(node, key) {
		return
	}
	b.Str(" ")
	b.Str(QuoteIfNeeded(ListKeyOpeningValue(node, key)))
}

// listKeyImplicit reports whether key is an implicit key no printer writes:
// KeyDefault in a list where the word `default` cannot stand as the key. That
// is a keyless list, a list with no schema node, a list keyed by several
// leaves (whose address the parser builds from the body), and a list whose
// key type refuses `default`; there the entry prints as `name { ... }`, the
// anonymous form the parser reads back to KeyDefault.
//
// In any other keyed list `default` is the entry's key like any other: the
// parser stores `name default { ... }` and the anonymous `name { ... }` under
// the same key, so the two are one entry, and printing the key shows the
// operator the key the entry has. `public-keys default { ... }` reads back to
// the tree it was printed from.
func listKeyImplicit(node *ListNode, key string) bool {
	if key != KeyDefault {
		return false
	}
	if node == nil {
		return true
	}
	if node.KeyName == "" {
		return true
	}
	if node.HasMultiLeafKey() {
		return true
	}
	return ValidateListKey(node, nil, KeyDefault) != nil
}

// serializeContainerInline writes a container Form.canInlineContainer accepted
// on one line, without braces: "containerName childName value\n" for its one
// leaf, and in FormScreen "then accept\n" for a bare presence flag,
// "containerName listName key\n" for its one key-only
// list entry or "containerName listName key value\n" for the one row of a
// grouped list, with the container's own comments above the line and after it.
// It takes no form: the tree holds one printed statement, and the caller's
// form already accepted its kind.
func serializeContainerInline(b *textbuf.Buffer, child *Tree, name string, node *ContainerNode, indent int) {
	child.mu.RLock()
	defer child.mu.RUnlock()

	prefix := strings.Repeat("\t", indent)
	comments := child.comments.Statement
	writeCommentsAbove(b, prefix, comments)
	b.Str(prefix)
	if child.inactive {
		b.Str("inactive: ")
	}
	b.Str(name)
	writeInlineContainerChild(b, child, node, prefix)
	writeCommentAfter(b, comments.Trailing)
	b.Str("\n")
}

// writeInlineContainerChild writes the one statement of an inline container:
// " name" for a flag, " name value" for a leaf, " name key" for a key-only
// list entry, " name key value" for the one row of a grouped list. Caller
// holds child.mu.RLock. The child is always one the schema declares:
// Form.canInlineContainer refuses a container whose one statement is not.
func writeInlineContainerChild(b *textbuf.Buffer, child *Tree, node *ContainerNode, prefix string) {
	// Find the single printed child in schema order and write it inline. A
	// ze:ephemeral child may hold data beside it, and it is never written: it
	// is not the statement canInlineContainer counted (printedChildrenLocked).
	for _, childName := range node.Children() {
		childNode := node.Get(childName)
		if !childPrints(childNode, false) {
			continue
		}
		if list, ok := childNode.(*ListNode); ok {
			if writeInlineListEntryKey(b, child, childName, list, prefix) {
				return
			}
			continue
		}
		if writeInlineLeaf(b, child, childName, childNode) {
			return
		}
	}
}

// writeInlineListEntryKey writes " name key" for the one entry list name holds
// in tree, followed by its values when the list prints that entry as a
// positional row (ListPrintsOneRow), and reports whether it held one. Caller
// holds tree.mu.RLock and selected the form with FormScreen.canInlineContainer.
func writeInlineListEntryKey(b *textbuf.Buffer, tree *Tree, name string, node *ListNode, prefix string) bool {
	entries := tree.lists[name]
	for key, entry := range entries {
		if entry == nil {
			continue
		}
		written := tree.listEntryKeyLocked(name, key)
		b.Str(" ")
		b.Str(name)
		if len(entries) == 1 && !node.HasMultiLeafKey() {
			if rows, ok := listCompactRowsForTree(tree, name, entries, node); ok {
				words, precomputed := rows[key]
				b.Str(" ")
				writePositionalRow(b, entry, written, node, prefix, words, precomputed)
				return true
			}
		}
		writeListKey(b, node, written)
		return true
	}
	return false
}

// writeInlineLeaf writes a leaf value or a bare flag inline (without prefix or newline).
// Returns true if the child had data and was written.
//
// Caller MUST hold tree.mu.RLock() -- this helper reads tree.values and
// tree.multiValues directly rather than going through Get/GetSlice (which
// would attempt to re-acquire the lock).
func writeInlineLeaf(b *textbuf.Buffer, tree *Tree, name string, node Node) bool {
	switch n := node.(type) {
	case *ContainerNode:
		if n.Presence && tree.values[name] == configTrue {
			b.Str(" ").Str(name)
			return true
		}
	case *LeafNode:
		if v, ok := tree.values[name]; ok {
			b.Str(" ")
			b.Str(name)
			// "type empty" leaves inline as a bare flag with no value.
			if n.Type != TypeEmpty {
				b.Str(" ")
				b.Str(QuoteIfNeeded(n.valueText(v)))
			}
			return true
		}
	case *MultiLeafNode:
		if v, ok := multiLeafText(tree, name); ok {
			b.Str(" ")
			b.Str(name)
			b.Str(" ")
			b.Str(v)
			return true
		}
	case *BracketLeafListNode:
		if n.Ephemeral {
			return false
		}
		if body, ok := bracketBody(tree, name); ok {
			b.Str(" ")
			b.Str(name)
			b.Str(" [ ")
			b.Str(body)
			b.Str(" ]")
			return true
		}
	case *ValueOrArrayNode:
		if n.Ephemeral {
			return false
		}
		if items, present := tree.multiValues[name]; present {
			b.Str(" ")
			b.Str(name)
			if len(items) == 1 {
				b.Str(" ")
				b.Str(QuoteIfNeeded(items[0]))
			} else {
				b.Str(" [ ")
				for i, item := range items {
					if i > 0 {
						b.Str(" ")
					}
					b.Str(QuoteIfNeeded(item))
				}
				b.Str(" ]")
			}
			return true
		}
	}
	return false
}

// valueText converts a stored leaf value to the text config prints for it.
// A boolean leaf stores true or false and prints enable or disable. Every
// other leaf prints its value as stored: a string leaf holding "true" (a
// healthcheck probe's shell command, say) keeps it, because printing enable
// would change what the config says.
func (n *LeafNode) valueText(v string) string {
	if n.Type != TypeBool {
		return v
	}
	switch v {
	case configTrue:
		return configEnable
	case configFalse:
		return configDisable
	default:
		return v
	}
}

// Serialize converts a Tree back to config text in FormFile, the full block
// form every saved or formatted file holds. A screen an operator reads prints
// FormScreen.Serialize instead.
func Serialize(tree *Tree, schema *Schema) string {
	return FormFile.Serialize(tree, schema)
}

// Serialize converts a Tree back to config text format, in form f. A
// ze:sensitive leaf prints in its $9$ form (encodeSecrets), never in clear:
// every writer of config text (fmt, migrate, the editor) prints through here
// or SerializeSet.
//
// Every comment the tree carries is printed beside its statement
// (serialize_comments.go). The file's head comes first, so a schema stamp the
// parser read from line 1 stays on line 1 for ScanStampRelease.
func (f Form) Serialize(tree *Tree, schema *Schema) string {
	var b textbuf.Buffer
	encoded := encodedForPrint(tree, schema)
	writeBlockBody(&b, "", encoded.commentsOfBlock(), func(body *textbuf.Buffer) {
		f.serializeTree(body, encoded, schema.root, 0)
	})
	return b.String()
}

// ChildProvider is any schema node with children that can be iterated.
type ChildProvider interface {
	Children() []string
	Get(name string) Node
}

// SerializeSubtree serializes a subtree in FormFile, using the given schema
// node for ordering. A screen an operator reads prints
// FormScreen.SerializeSubtree instead.
func SerializeSubtree(tree *Tree, node Node) string {
	return FormFile.SerializeSubtree(tree, node)
}

// SerializeSubtree serializes a subtree in form f, using the given schema node
// for ordering. Works with *ContainerNode, *ListNode, or *FlexNode.
func (f Form) SerializeSubtree(tree *Tree, node Node) string {
	cp, ok := node.(ChildProvider)
	if !ok {
		return ""
	}
	var b textbuf.Buffer
	f.serializeWithChildren(&b, tree, cp, 0)
	return b.String()
}

// SerializeLeaf serializes the one leaf name of parent, the statement a show of
// a path that ends on that leaf prints. node is the leaf's schema node; ok is
// false when it is not a leaf, a leaf-list or a multi-value leaf, because
// SerializeSubtree renders every other node. An unset leaf answers "" with ok
// true: the path is known and holds no value. Like SerializeSubtree it writes
// the value the tree holds, so a display caller masks the tree first.
func SerializeLeaf(parent *Tree, name string, node Node) (content string, ok bool) {
	if !isLeafLike(node) {
		return "", false
	}
	var b textbuf.Buffer
	parent.mu.RLock()
	defer parent.mu.RUnlock()
	// A leaf's statement is the same line in every form.
	FormFile.serializeNode(&b, parent, name, node, 0)
	return b.String(), true
}

// serializeExtraValues writes tree values that are not in the schema's children list.
// This handles unknown/extra keys that appear in the config but aren't defined in schema.
func serializeExtraValues(b *textbuf.Buffer, tree *Tree, children []string, indent int) {
	prefix := strings.Repeat("\t", indent)

	schemaNames := make(map[string]bool, len(children))
	for _, name := range children {
		schemaNames[name] = true
	}

	var valueKeys []string
	for k := range tree.values {
		if !schemaNames[k] {
			valueKeys = append(valueKeys, k)
		}
	}
	slices.Sort(valueKeys)
	for _, k := range valueKeys {
		comments := tree.leafCommentsLocked(k, "")
		writeCommentsAbove(b, prefix, comments)
		b.Str(prefix)
		if tree.inactiveValues[k] {
			b.Str("inactive: ")
		}
		b.Str(k)
		b.Str(" ")
		b.Str(QuoteIfNeeded(tree.values[k]))
		writeCommentAfter(b, comments.Trailing)
		b.Str("\n")
	}
}

// serializeWithChildren serializes tree content using a schema node that provides
// Children() and Get() for ordering.
//
// Holds tree.mu.RLock for the duration so callees can read tree.values /
// tree.containers / tree.lists directly. Recursion into child trees acquires
// the child's own lock independently.
func (f Form) serializeWithChildren(b *textbuf.Buffer, tree *Tree, node ChildProvider, indent int) {
	tree.mu.RLock()
	defer tree.mu.RUnlock()
	for _, name := range node.Children() {
		child := node.Get(name)
		f.serializeNode(b, tree, name, child, indent)
	}

	serializeExtraValues(b, tree, node.Children(), indent)
}

// serializeTree is the primary walker entry; holds tree.mu.RLock across the
// schema-ordered walk. Recursion crosses to child trees via serializeNode,
// which re-enters serializeTree / serializeListEntry / etc. on a different
// tree that locks its own mutex.
func (f Form) serializeTree(b *textbuf.Buffer, tree *Tree, node *ContainerNode, indent int) {
	tree.mu.RLock()
	defer tree.mu.RUnlock()
	for _, name := range node.Children() {
		child := node.Get(name)
		f.serializeNode(b, tree, name, child, indent)
	}

	serializeExtraValues(b, tree, node.Children(), indent)
}

// serializeNode writes the statements tree holds under the child name of its
// schema node, in form f. It is the one walk every hierarchical text comes
// from: f decides only whether a list entry may leave its block (Form).
func (f Form) serializeNode(b *textbuf.Buffer, tree *Tree, name string, node Node, indent int) {
	prefix := strings.Repeat("\t", indent)

	// This walk writes the file form `ze config fmt` and `ze config migrate`
	// save, so a ze:hidden node the tree holds is printed: hidden keeps a
	// node out of completion and the web editor, and dropping it here would
	// delete operator config on write. Only ze:ephemeral is never persisted.
	switch n := node.(type) {
	case *LeafNode:
		if n.Ephemeral {
			break
		}
		if v, ok := tree.values[name]; ok {
			comments := tree.leafCommentsLocked(name, "")
			writeCommentsAbove(b, prefix, comments)
			b.Str(prefix)
			if tree.inactiveValues[name] {
				b.Str("inactive: ")
			}
			b.Str(name)
			// "type empty" leaves are bare presence flags ("no-default-route");
			// the tokenizer's ASI supplies the terminating ';' at the newline.
			if n.Type != TypeEmpty {
				b.Str(" ")
				b.Str(QuoteIfNeeded(n.valueText(v)))
			}
			writeCommentAfter(b, comments.Trailing)
			b.Str("\n")
		}

	case *MultiLeafNode:
		if v, ok := multiLeafText(tree, name); ok {
			comments := tree.leafCommentsLocked(name, "")
			writeCommentsAbove(b, prefix, comments)
			b.Str(prefix)
			if tree.inactiveValues[name] {
				b.Str("inactive: ")
			}
			b.Str(name)
			b.Str(" ")
			b.Str(v) // Already space-separated
			writeCommentAfter(b, comments.Trailing)
			b.Str("\n")
		}

	case *BracketLeafListNode:
		if n.Ephemeral {
			break
		}
		serializeBracketLeafList(b, tree, name, prefix)

	case *ValueOrArrayNode:
		if n.Ephemeral {
			break
		}
		// Direct access: caller holds tree.mu.RLock, calling GetSlice
		// would recursively RLock the same mutex (unsafe per Go docs).
		if items, present := tree.multiValues[name]; present {
			// Deactivated members render as the bare member in the leaf
			// line plus an `inactive: <leaf> <member>` statement (the
			// hierarchical analog of the set-format `nop <path> <member>`
			// line): the raw "inactive:" prefix would fail item validation
			// (e.g. ip-address) on reparse.
			bare, inactiveMembers := splitInactiveMembers(items, tree.inactiveMembers[name])
			comments := tree.leafCommentsLocked(name, "")
			writeCommentsAbove(b, prefix, comments)
			b.Str(prefix)
			if tree.inactiveValues[name] {
				b.Str("inactive: ")
			}
			b.Str(name)
			// A whole inactive leaf keeps its brackets even for one member:
			// `inactive: <leaf> <member>` is a member statement, like `nop`.
			if len(bare) == 1 && !tree.inactiveValues[name] {
				b.Str(" ")
				b.Str(QuoteIfNeeded(bare[0]))
			} else {
				b.Str(" [ ")
				for i, item := range bare {
					if i > 0 {
						b.Str(" ")
					}
					b.Str(QuoteIfNeeded(item))
				}
				b.Str(" ]")
			}
			writeCommentAfter(b, comments.Trailing)
			b.Str("\n")
			for _, member := range inactiveMembers {
				writeInactiveMemberLine(b, tree, name, member, prefix)
			}
		}

	case *ContainerNode:
		if n.Ephemeral {
			break
		}
		if n.Presence {
			f.serializePresenceContainer(b, tree, name, n, indent)
		} else if child := tree.containers[name]; child != nil {
			switch {
			case n.Flatten && canFlattenContainer(child, n):
				f.serializeFlattenedContainer(b, child, name, n, indent)
			case f.canInlineContainer(child, n):
				serializeContainerInline(b, child, name, n, indent)
			default:
				writeBlock(b, prefix, child.commentsOfBlock(), func(open *textbuf.Buffer) {
					if child.IsInactive() {
						open.Str("inactive: ")
					}
					open.Str(name)
				}, func(body *textbuf.Buffer) {
					f.serializeTree(body, child, n, indent+1)
				})
			}
		}

	case *ListNode:
		if n.Ephemeral {
			break
		}
		if entries := tree.lists[name]; entries != nil {
			rows, multi := listCompactRowsForTree(tree, name, entries, n)
			switch {
			case f.folds() && multi && len(entries) == 1 && !n.HasMultiLeafKey():
				// On a screen, the one row on the list's own line: name key val1 val2
				serializeListOneRow(b, tree, name, n, prefix, rows)
			case multi:
				// Multi-entry block: name { key1 val1; key2; ... }
				serializeListMultiBlock(b, tree, name, n, indent, rows)
			default:
				// Individual blocks: name key { ... }
				f.serializeListBlocks(b, tree, name, n, indent, "")
			}
		}

	case *FreeformNode:
		if child := tree.containers[name]; child != nil {
			writeBlock(b, prefix, child.commentsOfBlock(), func(open *textbuf.Buffer) {
				open.Str(name)
			}, func(body *textbuf.Buffer) {
				serializeFreeform(body, child, indent+1)
			})
		}

	case *FlexNode:
		// Check if it's a simple value, multiValue, container, or list.
		// The value lines are one leaf statement for the comments: its
		// comments go around the first line.
		comments := tree.leafCommentsLocked(name, "")
		if v, ok := tree.values[name]; ok {
			writeCommentsAbove(b, prefix, comments)
			b.Str(prefix)
			if tree.inactiveValues[name] {
				b.Str("inactive: ")
			}
			b.Str(name)
			if v != configTrue {
				b.Str(" ")
				b.Str(QuoteIfNeeded(v))
			}
			writeCommentAfter(b, comments.Trailing)
			b.Str("\n")
		} else if mv := tree.multiValues[name]; len(mv) > 0 {
			// Each occurrence is one decoded value, not executable config text.
			writeCommentsAbove(b, prefix, comments)
			for i, v := range mv {
				b.Str(prefix)
				if tree.inactiveValues[name] {
					b.Str("inactive: ")
				}
				b.Str(name)
				b.Str(" ")
				b.Str(QuoteIfNeeded(v))
				if i == 0 {
					writeCommentAfter(b, comments.Trailing)
				}
				b.Str("\n")
			}
		}
		// Also serialize container form
		if child := tree.containers[name]; child != nil {
			writeBlock(b, prefix, child.commentsOfBlock(), func(open *textbuf.Buffer) {
				if child.IsInactive() {
					open.Str("inactive: ")
				}
				open.Str(name)
			}, func(body *textbuf.Buffer) {
				f.serializeFlexContainer(body, child, n, indent+1)
			})
		}
		// Also serialize list entries (e.g., vpls site5 { ... })
		if entries := tree.lists[name]; entries != nil {
			keys := ListEntryKeys(entries, tree.listOrder[name])
			for _, key := range keys {
				f.writeFlexListEntry(b, entries[key], name, tree.listEntryKeyLocked(name, key), n, prefix)
			}
		}

	case *InlineListNode:
		if entries := tree.lists[name]; entries != nil {
			keys := ListEntryKeys(entries, tree.listOrder[name])

			for _, key := range keys {
				f.writeInlineListEntry(b, entries[key], name, tree.listEntryKeyLocked(name, key), n, prefix)
			}
		}
	}
}

// allChildrenAreLeaves reports whether all children of a ListNode are simple leaves.
// Used to decide between multi-entry block (positional inline) and individual block serialization.
func allChildrenAreLeaves(n *ListNode) bool {
	for _, name := range n.Children() {
		if _, ok := n.Get(name).(*LeafNode); !ok {
			return false
		}
	}
	return true
}

// ListUsesMultiBlock reports whether the whole list prints in positional
// form: one block of positional rows, or, in FormScreen for a list
// ListPrintsOneRow accepts, its one row on the list's own line. Callers MUST
// pass the complete entry map, not a singleton: one non-positional entry
// changes the form of every sibling. Callers of WritePositionalListEntry MUST
// select that form through this predicate.
func ListUsesMultiBlock(entries map[string]*Tree, node *ListNode) bool {
	return usesMultiBlockForm(node) && entriesArePositional(entries, node)
}

// ListPrintsOneRow reports whether a positional list (ListUsesMultiBlock)
// holds one entry, which FormScreen prints as its row on the list's own line,
// "interface ppp0 2", rather than as the group of one row FormFile keeps,
// "interface {\n\tppp0 2\n}" (syntax.md, "Design decisions"). The line is
// the group's row with the list's name in front, and parseList reads it
// through parseListInlineEntry, the reader parseListInlineBlock calls for
// each row of the group, so the line and the group read back to one tree.
// The entry's comments above the line and after it are the group's, which
// the parser gives to that entry in both forms.
//
// A list keyed by several leaves keeps its group: the row's first word is
// only the first part of the entry's address, and the fold is held to the
// lists whose key is one word. Every other refusal is ListUsesMultiBlock's,
// so a deactivated entry, a deactivated value, a comment inside the entry
// and a value missing before a later one never reach the line. Callers MUST
// pass the complete entry map.
func ListPrintsOneRow(entries map[string]*Tree, node *ListNode) bool {
	if len(entries) != 1 {
		return false
	}
	if node.HasMultiLeafKey() {
		return false
	}
	return ListUsesMultiBlock(entries, node)
}

// ListUsesMultiBlockForTree reports whether list name in tree prints in
// positional form (ListUsesMultiBlock), resolving generated storage keys of
// repeated entries to their written keys (Tree.ListEntryKey). Callers MUST
// use this instead of ListUsesMultiBlock when entries may hold repeated keys.
func ListUsesMultiBlockForTree(tree *Tree, name string, node *ListNode) bool {
	if tree == nil {
		return ListUsesMultiBlock(nil, node)
	}
	tree.mu.RLock()
	defer tree.mu.RUnlock()
	return listUsesMultiBlockForTree(tree, name, tree.lists[name], node)
}

// listUsesMultiBlockForTree is ListUsesMultiBlock when the caller holds tree's
// read lock and can check written keys recorded in tree.listWritten as well as
// storage keys.
func listUsesMultiBlockForTree(tree *Tree, name string, entries map[string]*Tree, node *ListNode) bool {
	return usesMultiBlockForm(node) && entriesArePositionalForTree(tree, name, entries, node)
}

// listCompactRowsForTree checks listUsesMultiBlockForTree and, for a list with
// a row codec, captures each entry's verified compact words keyed by storage
// key so printing does not run compactRow a second time. Caller holds
// tree.mu.RLock.
func listCompactRowsForTree(tree *Tree, name string, entries map[string]*Tree, node *ListNode) (map[string][]string, bool) {
	if !usesMultiBlockForm(node) {
		return nil, false
	}
	return collectPositionalRows(entries, node, func(key string) string {
		return tree.listEntryKeyLocked(name, key)
	}, true)
}

// listPrintsOneRowForTree is ListPrintsOneRow when the caller holds tree's read
// lock and can check written keys recorded in tree.listWritten as well as
// storage keys.
func listPrintsOneRowForTree(tree *Tree, name string, entries map[string]*Tree, node *ListNode) bool {
	if len(entries) != 1 {
		return false
	}
	if node.HasMultiLeafKey() {
		return false
	}
	return listUsesMultiBlockForTree(tree, name, entries, node)
}

// entriesArePositional reports whether every entry can be written in the
// positional multi-entry form. A value is read back by its position, so an
// entry that sets a later child while an earlier one is absent would print
// `key 1` for priority 1 and read back as link-local 1. Such a list is
// written one block per entry instead, where every value carries its name.
// So is a list with a comment inside an entry, which a positional line has no
// room for, a list with a keyless anonymous entry (which has no key to
// write, listKeyImplicit), a list with extra values outside the schema, and a list with an
// entry whose key is one of its child names: the parser reads
// `name { use 000 }` as an anonymous entry setting `use` (parseList), while
// `name use { ... }` keeps `use` as the key. A deactivated entry or value
// keeps the blocks too: a row has no place for an `inactive:` marker
// (parseListInlineBlock reads none), so the group printed it active.
func entriesArePositional(entries map[string]*Tree, n *ListNode) bool {
	return entriesArePositionalWithKeys(entries, n, nil)
}

// entriesArePositionalForTree checks entriesArePositional against both the
// storage key and the written key recorded in tree. Caller holds tree.mu.RLock.
func entriesArePositionalForTree(tree *Tree, name string, entries map[string]*Tree, n *ListNode) bool {
	return entriesArePositionalWithKeys(entries, n, func(key string) string {
		return tree.listEntryKeyLocked(name, key)
	})
}

func entriesArePositionalWithKeys(entries map[string]*Tree, n *ListNode, writtenKey func(string) string) bool {
	_, ok := collectPositionalRows(entries, n, writtenKey, false)
	return ok
}

func collectPositionalRows(entries map[string]*Tree, n *ListNode, writtenKey func(string) string, capture bool) (map[string][]string, bool) {
	var rows map[string][]string
	if capture && n.RowCodec != "" {
		rows = make(map[string][]string, len(entries))
	}
	for key, entry := range entries {
		if listKeyImplicit(n, key) {
			return nil, false
		}
		if n.Get(key) != nil {
			return nil, false
		}
		written := key
		if writtenKey != nil {
			written = writtenKey(key)
			if listKeyImplicit(n, written) {
				return nil, false
			}
			if n.Get(written) != nil {
				return nil, false
			}
		}
		if n.RowCodec != "" {
			words, ok := n.compactRow(written, entry)
			if !ok {
				return nil, false
			}
			if rows != nil {
				rows[key] = words
			}
			continue
		}
		if !entryIsPositional(entry, n) {
			return nil, false
		}
	}
	return rows, true
}

// entryIsPositional reports whether one entry can be serialized as a positional
// row under n without losing values, comments, or deactivation markers.
func entryIsPositional(entry *Tree, n *ListNode) bool {
	if entry == nil {
		return false
	}
	entry.mu.RLock()
	defer entry.mu.RUnlock()
	if entry.hasInnerCommentsLocked() {
		return false
	}
	if entry.inactive {
		return false
	}
	if len(entry.inactiveValues) > 0 {
		return false
	}
	if len(entry.inactiveMembers) > 0 {
		return false
	}
	if len(entry.containers) > 0 {
		return false
	}
	if len(entry.lists) > 0 {
		return false
	}
	for _, mv := range entry.multiValues {
		if len(mv) > 0 {
			return false
		}
	}
	for valName := range entry.values {
		if !n.Has(valName) {
			return false
		}
	}
	gap := false
	for _, name := range n.Children() {
		// An ephemeral child is never printed in a positional row; treat it as
		// absent so a later non-ephemeral value does not shift into its slot.
		if leaf, ok := n.Get(name).(*LeafNode); ok && leaf.Ephemeral {
			gap = true
			continue
		}
		if _, ok := entry.values[name]; !ok {
			gap = true
			continue
		}
		if gap {
			return false
		}
	}
	return true
}

// serializeListMultiBlock serializes list entries as a grouped block with positional inline entries.
// Output: name { key1; key2 val1; key3 val1 val2; }.
//
// The parser gives every comment of this statement to its last entry
// (parseListInlineBlock), so the printer writes the comments of all entries
// around the whole statement: above `name {` and after its `}`.
func serializeListMultiBlock(b *textbuf.Buffer, tree *Tree, name string, node *ListNode, indent int, rows map[string][]string) {
	entries := tree.lists[name]
	prefix := strings.Repeat("\t", indent)
	innerPrefix := strings.Repeat("\t", indent+1)

	keys := ListEntryKeys(entries, tree.listOrder[name])

	var comments statementComments
	for _, key := range keys {
		if entry := entries[key]; entry != nil {
			entryComments := entry.commentsOfBlock().Statement
			comments.Leading = append(comments.Leading, entryComments.Leading...)
			comments.Trailing = append(comments.Trailing, entryComments.Trailing...)
		}
	}
	writeCommentsAbove(b, prefix, comments)
	b.Str(prefix)
	b.Str(name)
	b.Str(" {\n")

	for _, key := range keys {
		entry := entries[key]
		if entry == nil {
			continue
		}
		words, precomputed := rows[key]
		writePositionalListEntry(b, entry, tree.listEntryKeyLocked(name, key), node, innerPrefix, words, precomputed)
	}

	b.Str(prefix)
	b.Str("}")
	writeCommentAfter(b, comments.Trailing)
	b.Str("\n")
}

// serializeListOneRow writes the one entry of a list ListPrintsOneRow accepted
// as its row on the list's own line (WriteOneRowListEntry). Caller holds
// tree.mu.RLock.
func serializeListOneRow(b *textbuf.Buffer, tree *Tree, name string, node *ListNode, prefix string, rows map[string][]string) {
	for key, entry := range tree.lists[name] {
		if entry == nil {
			continue
		}
		words, precomputed := rows[key]
		writeOneRowListEntry(b, entry, name, tree.listEntryKeyLocked(name, key), node, prefix, words, precomputed)
	}
}

// serializeListBlocks writes one block per list entry: "name key { ... }".
// keyword is empty for a plain list, and holds the parent container's name for
// a child of a ze:flatten container, which writes "bind target key { ... }"
// (flatten.go).
// Each entry is written under the key the operator wrote, in the order tree
// recorded. Caller holds tree.mu.RLock.
func (f Form) serializeListBlocks(b *textbuf.Buffer, tree *Tree, name string, node *ListNode, indent int, keyword string) {
	prefix := strings.Repeat("\t", indent)
	entries := tree.lists[name]

	for _, key := range ListEntryKeys(entries, tree.listOrder[name]) {
		entry := entries[key]
		if entry == nil {
			continue
		}
		f.writeListEntry(b, entry, name, tree.listEntryKeyLocked(name, key), node, prefix, keyword)
	}
}

// WriteListEntry writes one keyed list statement in its canonical file form
// (FormFile). It reports whether the statement uses a block rather than the
// one-line leaf-list form. The caller MUST pass the key as written
// (Tree.ListEntryKey) and a prefix consisting only of indentation tabs.
func WriteListEntry(b *textbuf.Buffer, entry *Tree, name, key string, node *ListNode, prefix, keyword string) bool {
	return FormFile.writeListEntry(b, entry, name, key, node, prefix, keyword)
}

// writeListEntry writes one keyed list statement in form f. It reports
// whether the statement uses a block rather than one line: the leaf-list
// form, or in FormScreen the key alone for an entry with nothing beneath it.
// The caller MUST pass the key as written (Tree.ListEntryKey) and a prefix
// consisting only of indentation tabs.
func (f Form) writeListEntry(b *textbuf.Buffer, entry *Tree, name, key string, node *ListNode, prefix, keyword string) bool {
	if entry == nil {
		return false
	}
	comments := entry.commentsOfBlock()
	open := func(line *textbuf.Buffer) {
		if entry.IsInactive() {
			line.Str("inactive: ")
		}
		if keyword != "" {
			line.Str(keyword)
			line.Str(" ")
		}
		line.Str(name)
		// A keyless list's anonymous entry has no key, so writeListKey writes
		// nothing for it (listKeyImplicit).
		writeListKey(line, node, key)
	}
	if members, ok := inlineLeafListEntry(entry, node, key); ok {
		writeCommentsAbove(b, prefix, comments.Statement)
		b.Str(prefix)
		open(b)
		writeInlineLeafListMembers(b, members)
		writeCommentAfter(b, comments.Statement.Trailing)
		b.Str("\n")
		return false
	}
	if f.folds() && keyOnlyListEntry(entry, key, node) {
		writeCommentsAbove(b, prefix, comments.Statement)
		b.Str(prefix)
		open(b)
		writeCommentAfter(b, comments.Statement.Trailing)
		b.Str("\n")
		return false
	}
	writeBlock(b, prefix, comments, open, func(body *textbuf.Buffer) {
		f.serializeListEntry(body, entry, node, len(prefix)+1)
	})
	return true
}

// WritePositionalListEntry writes one row inside a multi-entry list block.
// The caller MUST select the form with ListUsesMultiBlock or
// ListUsesMultiBlockForTree over the whole list and pass the key as written
// (Tree.ListEntryKey) and a prefix consisting only of indentation tabs.
func WritePositionalListEntry(b *textbuf.Buffer, entry *Tree, key string, node *ListNode, prefix string) {
	writePositionalListEntry(b, entry, key, node, prefix, nil, false)
}

func writePositionalListEntry(b *textbuf.Buffer, entry *Tree, key string, node *ListNode, prefix string, words []string, precomputed bool) {
	b.Str(prefix)
	writePositionalRow(b, entry, key, node, prefix, words, precomputed)
	b.Str("\n")
}

// WriteOneRowListEntry writes the one entry of a list on the list's own line,
// "interface ppp0 2", the form of FormScreen alone: the list name, then the
// row a group would hold, with
// the entry's comments above the line and after it. The caller MUST select
// the form with ListPrintsOneRow over the whole list and pass the key as
// written (Tree.ListEntryKey) and a prefix consisting only of indentation
// tabs.
func WriteOneRowListEntry(b *textbuf.Buffer, entry *Tree, name, key string, node *ListNode, prefix string) {
	writeOneRowListEntry(b, entry, name, key, node, prefix, nil, false)
}

func writeOneRowListEntry(b *textbuf.Buffer, entry *Tree, name, key string, node *ListNode, prefix string, words []string, precomputed bool) {
	comments := entry.commentsOfBlock().Statement
	writeCommentsAbove(b, prefix, comments)
	b.Str(prefix)
	b.Str(name)
	b.Str(" ")
	writePositionalRow(b, entry, key, node, prefix, words, precomputed)
	writeCommentAfter(b, comments.Trailing)
	b.Str("\n")
}

// writePositionalRow writes a positional row with no indentation and no line
// end: the key as written, then each value in the list's child order, each
// quoted where the tokenizer would split it. Write-only ze:ephemeral leaves
// are skipped, and boolean leaves print through LeafNode.valueText, matching serializeNode.
// prefix carries the current line's tab indentation for a codec fallback block.
// The caller MUST NOT hold entry.mu: Get takes it.
func writePositionalRow(b *textbuf.Buffer, entry *Tree, key string, node *ListNode, prefix string, words []string, precomputed bool) {
	b.Str(QuoteIfNeeded(ListKeyOpeningValue(node, key)))
	if node.RowCodec != "" {
		writeCodecRow(b, entry, key, node, prefix, words, precomputed)
		return
	}
	for _, childName := range node.Children() {
		leaf, isLeaf := node.Get(childName).(*LeafNode)
		if isLeaf && leaf.Ephemeral {
			continue
		}
		if v, ok := entry.Get(childName); ok {
			b.Str(" ")
			if isLeaf {
				v = leaf.valueText(v)
			}
			b.Str(QuoteIfNeeded(v))
		}
	}
}

// WriteFlexListEntry writes one named Flex block in its canonical file form
// (FormFile). The caller MUST pass the key as written (Tree.ListEntryKey) and
// a prefix consisting only of indentation tabs.
func WriteFlexListEntry(b *textbuf.Buffer, entry *Tree, name, key string, node *FlexNode, prefix string) {
	FormFile.writeFlexListEntry(b, entry, name, key, node, prefix)
}

// writeFlexListEntry writes one named Flex block, its body in form f.
// The caller MUST pass the key as written (Tree.ListEntryKey) and a prefix
// consisting only of indentation tabs.
func (f Form) writeFlexListEntry(b *textbuf.Buffer, entry *Tree, name, key string, node *FlexNode, prefix string) {
	if entry == nil {
		return
	}
	writeBlock(b, prefix, entry.commentsOfBlock(), func(open *textbuf.Buffer) {
		if entry.IsInactive() {
			open.Str("inactive: ")
		}
		open.Str(name).Str(" ").Str(QuoteIfNeeded(key))
	}, func(body *textbuf.Buffer) {
		f.serializeFlexContainer(body, entry, node, len(prefix)+1)
	})
}

// WriteInlineListEntry writes one InlineList statement in its canonical file
// form (FormFile), reporting whether it uses a block rather than the one-line
// form. The caller MUST pass the key as written (Tree.ListEntryKey) and a
// prefix consisting only of indentation tabs.
func WriteInlineListEntry(b *textbuf.Buffer, entry *Tree, name, key string, node *InlineListNode, prefix string) bool {
	return FormFile.writeInlineListEntry(b, entry, name, key, node, prefix)
}

// writeInlineListEntry writes one InlineList statement, a block body in form
// f, reporting whether it uses a block rather than the one-line form.
// The caller MUST pass the key as written (Tree.ListEntryKey) and a prefix
// consisting only of indentation tabs.
func (f Form) writeInlineListEntry(b *textbuf.Buffer, entry *Tree, name, key string, node *InlineListNode, prefix string) bool {
	if entry == nil {
		return false
	}
	// The block branch releases this lock before recursing through the entry.
	// Inner comments and deactivated child attributes need their own lines, so
	// they require the block form.
	entry.mu.RLock()
	useInline := len(entry.containers) == 0 && len(entry.lists) == 0 &&
		len(entry.inactiveValues) == 0 && len(entry.inactiveMembers) == 0 &&
		!entry.hasInnerCommentsLocked()
	hasValues := useInline && len(entry.values) > 0
	if hasValues {
		statement := entry.comments.Statement
		writeCommentsAbove(b, prefix, statement)
		b.Str(prefix)
		if entry.inactive {
			b.Str("inactive: ")
		}
		b.Str(name)
		b.Str(" ")
		b.Str(QuoteIfNeeded(key))
		for _, attrName := range node.Children() {
			if v, ok := entry.values[attrName]; ok {
				b.Str(" ")
				b.Str(attrName)
				b.Str(" ")
				b.Str(QuoteIfNeeded(v))
			}
		}
		// Also add any values not in schema order, sorted for stability.
		var extraKeys []string
		for k := range entry.values {
			if !node.Has(k) {
				extraKeys = append(extraKeys, k)
			}
		}
		slices.Sort(extraKeys)
		for _, k := range extraKeys {
			b.Str(" ")
			b.Str(k)
			b.Str(" ")
			b.Str(QuoteIfNeeded(entry.values[k]))
		}
		entry.mu.RUnlock()
		writeCommentAfter(b, statement.Trailing)
		b.Str("\n")
		return false
	}
	entry.mu.RUnlock()
	writeBlock(b, prefix, entry.commentsOfBlock(), func(open *textbuf.Buffer) {
		if entry.IsInactive() {
			open.Str("inactive: ")
		}
		open.Str(name).Str(" ").Str(QuoteIfNeeded(key))
	}, func(body *textbuf.Buffer) {
		f.serializeInlineListEntry(body, entry, node, len(prefix)+1)
	})
	return true
}

// writeInlineListOneLineBody writes one single-line InlineList entry with its
// prefix, optional inactive marker, schema attributes, sorted extra values, and
// trailing newline. Shared by annotated and blame views.
func writeInlineListOneLineBody(b *textbuf.Buffer, entry *Tree, name, displayKey string, node *InlineListNode, prefix string) {
	b.Str(prefix)
	entry.mu.RLock()
	if entry.inactive {
		b.Str("inactive: ")
	}
	b.Str(name)
	b.Str(" ")
	b.Str(QuoteIfNeeded(displayKey))
	for _, attrName := range node.Children() {
		if v, ok := entry.values[attrName]; ok {
			b.Str(" ")
			b.Str(attrName)
			b.Str(" ")
			b.Str(QuoteIfNeeded(v))
		}
	}
	var extraKeys []string
	for k := range entry.values {
		if !node.Has(k) {
			extraKeys = append(extraKeys, k)
		}
	}
	slices.Sort(extraKeys)
	for _, k := range extraKeys {
		b.Str(" ")
		b.Str(k)
		b.Str(" ")
		b.Str(QuoteIfNeeded(entry.values[k]))
	}
	entry.mu.RUnlock()
	b.Str("\n")
}

// ListEntryKeys returns every entry key once, in recorded order followed by
// unrecorded keys sorted by name. Removed keys in the record are ignored.
// The returned slice belongs to the caller; entries and order are not changed.
// Callers MUST prevent concurrent mutation of entries and order during this call.
func ListEntryKeys(entries map[string]*Tree, order []string) []string {
	keys := make([]string, 0, len(entries))
	if len(order) == 0 {
		for key := range entries {
			keys = append(keys, key)
		}
		slices.Sort(keys)
		return keys
	}

	seen := make(map[string]bool, len(entries))
	for _, key := range order {
		if _, ok := entries[key]; !ok {
			continue // The entry this key recorded was removed.
		}
		if seen[key] {
			continue // The record names this key twice.
		}
		seen[key] = true
		keys = append(keys, key)
	}
	if len(keys) == len(entries) {
		return keys
	}

	recorded := len(keys)
	for key := range entries {
		if !seen[key] {
			keys = append(keys, key)
		}
	}
	slices.Sort(keys[recorded:])
	return keys
}

// ListKeysAsPrinted returns the storage keys of list name in the order every
// printer writes its entries (ListEntryKeys), nil for a list with no entry.
// A reader that pairs the entries of a tree with those of the tree parsed
// back from its print pairs them by this order, never by storage key: the
// parser gives a repeated key the first free generated key, which need not be
// the one the printed tree stored the entry under.
func (t *Tree) ListKeysAsPrinted(name string) []string {
	t.mu.RLock()
	defer t.mu.RUnlock()
	if len(t.lists[name]) == 0 {
		return nil
	}
	return ListEntryKeys(t.lists[name], t.listOrder[name])
}

// inlineLeafListEntry reports whether a list entry renders as one line,
// "name key [ member member ]", and returns the members when it does.
//
// This is the writer half of parseListInlineEntry: that reader gives the bracket
// members to the LAST child of the entry, so the form is only unambiguous when
// the list has exactly ONE child. A list with more children keeps the block form,
// because the one-line form would drop the child NAME and leave a reader unable
// to tell which leaf the members landed in.
//
// The other four refusals each name something the one line cannot carry: the
// anonymous entry of a keyless list has no key to write the members after, a value
// outside the schema, a deactivated leaf and a deactivated member each own a
// line of their own.
func inlineLeafListEntry(entry *Tree, node *ListNode, key string) ([]string, bool) {
	if node.RowCodec != "" {
		return nil, false
	}
	if listKeyImplicit(node, key) {
		return nil, false
	}
	children := node.Children()
	if len(children) != 1 {
		return nil, false
	}
	name := children[0]
	if !isInlineLeafListChild(node.Get(name)) {
		return nil, false
	}

	entry.mu.RLock()
	defer entry.mu.RUnlock()

	if len(entry.containers) != 0 || len(entry.lists) != 0 {
		return nil, false
	}
	if len(entry.inactiveValues) != 0 || len(entry.inactiveMembers) != 0 {
		return nil, false
	}
	// A comment inside the entry has no line in the one-line form either.
	if entry.hasInnerCommentsLocked() {
		return nil, false
	}
	for valueName := range entry.values {
		if valueName != name {
			return nil, false
		}
	}
	members := entry.multiValues[name]
	if len(members) == 0 {
		return nil, false
	}
	return members, true
}

// writeInlineLeafListMembers writes the " [ a b ]" tail of an inline list entry.
// The caller ends the line, after the entry's trailing comment if it has one:
// the newline terminates the statement, the tokenizer inserting the ';' there
// the same way every other leaf line in this file ends.
func writeInlineLeafListMembers(b *textbuf.Buffer, members []string) {
	b.Str(" [ ")
	for i, member := range members {
		if i > 0 {
			b.Str(" ")
		}
		b.Str(QuoteIfNeeded(member))
	}
	b.Str(" ]")
}

func (f Form) serializeListEntry(b *textbuf.Buffer, tree *Tree, node *ListNode, indent int) {
	tree.mu.RLock()
	defer tree.mu.RUnlock()
	for _, name := range node.Children() {
		child := node.Get(name)
		f.serializeNode(b, tree, name, child, indent)
	}

	serializeExtraValues(b, tree, node.Children(), indent)
}

func serializeFreeform(b *textbuf.Buffer, tree *Tree, indent int) {
	tree.mu.RLock()
	defer tree.mu.RUnlock()
	prefix := strings.Repeat("\t", indent)

	// Sort keys for deterministic output
	keys := make([]string, 0, len(tree.values))
	for k := range tree.values {
		keys = append(keys, k)
	}
	slices.Sort(keys)

	for _, k := range keys {
		v := tree.values[k]
		b.Str(prefix)
		b.Str(k)
		if v != configTrue {
			if strings.HasPrefix(v, "[ ") && strings.HasSuffix(v, " ]") {
				// Already bracketed — output as-is
				b.Str(" ")
				b.Str(v)
			} else {
				// Wrap in brackets to preserve roundtrip
				b.Str(" [ ")
				b.Str(v)
				b.Str(" ]")
			}
		}
		b.Str("\n")
	}
}

// serializePresenceContainer serializes a presence container in flag, value, or block form.
// Mirrors FlexNode serialization: checks values, multiValues, containers, and lists.
func (f Form) serializePresenceContainer(b *textbuf.Buffer, tree *Tree, name string, node *ContainerNode, indent int) {
	prefix := strings.Repeat("\t", indent)

	// Check for simple value or flag. The value lines are one leaf statement
	// for the comments, as in the FlexNode branch of serializeNode.
	comments := tree.leafCommentsLocked(name, "")
	if v, ok := tree.values[name]; ok {
		writeCommentsAbove(b, prefix, comments)
		b.Str(prefix)
		if tree.inactiveValues[name] {
			b.Str("inactive: ")
		}
		b.Str(name)
		if v != configTrue {
			b.Str(" ")
			b.Str(QuoteIfNeeded(v))
		}
		writeCommentAfter(b, comments.Trailing)
		b.Str("\n")
	} else if mv := tree.multiValues[name]; len(mv) > 0 {
		writeCommentsAbove(b, prefix, comments)
		for i, v := range mv {
			b.Str(prefix)
			b.Str(name)
			b.Str(" ")
			b.Str(v)
			if i == 0 {
				writeCommentAfter(b, comments.Trailing)
			}
			b.Str("\n")
		}
	}

	// Block form (container children)
	if child := tree.containers[name]; child != nil {
		writeBlock(b, prefix, child.commentsOfBlock(), func(open *textbuf.Buffer) {
			if child.IsInactive() {
				open.Str("inactive: ")
			}
			open.Str(name)
		}, func(body *textbuf.Buffer) {
			f.serializeTree(body, child, node, indent+1)
		})
	}
}

func (f Form) serializeFlexContainer(b *textbuf.Buffer, tree *Tree, node *FlexNode, indent int) {
	tree.mu.RLock()
	defer tree.mu.RUnlock()
	for _, name := range node.Children() {
		child := node.Get(name)
		f.serializeNode(b, tree, name, child, indent)
	}

	serializeExtraValues(b, tree, node.Children(), indent)
}

func (f Form) serializeInlineListEntry(b *textbuf.Buffer, tree *Tree, node *InlineListNode, indent int) {
	tree.mu.RLock()
	defer tree.mu.RUnlock()
	for _, name := range node.Children() {
		child := node.Get(name)
		f.serializeNode(b, tree, name, child, indent)
	}

	serializeExtraValues(b, tree, node.Children(), indent)
}

// serializeBracketLeafList writes a bracket leaf-list from its member store:
// every member, active or not, then one `inactive: <leaf> <member>` statement
// for each deactivated member, the form parseNodeInactive reads back. The
// mirror names the active members only, so writing it would delete every
// deactivated member on the next save. Caller holds tree.mu.RLock.
func serializeBracketLeafList(b *textbuf.Buffer, tree *Tree, name, prefix string) {
	body, ok := bracketBody(tree, name)
	if !ok {
		return
	}
	comments := tree.leafCommentsLocked(name, "")
	writeCommentsAbove(b, prefix, comments)
	b.Str(prefix)
	if tree.inactiveValues[name] {
		b.Str("inactive: ")
	}
	b.Str(name).Str(" [ ").Str(body).Str(" ]")
	writeCommentAfter(b, comments.Trailing)
	b.Byte('\n')
	for _, member := range tree.multiValues[name] {
		if tree.inactiveMembers[name][member] {
			writeInactiveMemberLine(b, tree, name, member, prefix)
		}
	}
}

// writeInactiveMemberLine writes the statement `inactive: <name> <member>`
// with the comments the parser attached to that line. Caller holds
// tree.mu.RLock.
func writeInactiveMemberLine(b *textbuf.Buffer, tree *Tree, name, member, prefix string) {
	comments := tree.leafCommentsLocked(name, member)
	writeCommentsAbove(b, prefix, comments)
	b.Str(prefix).Str("inactive: ").Str(name).Byte(' ').Str(QuoteIfNeeded(member))
	writeCommentAfter(b, comments.Trailing)
	b.Byte('\n')
}

// bracketBody answers the text between a bracket leaf-list's brackets: every
// member, quoted when it needs it, so both parsers read the same members back.
// A value with no members (Tree.Set on a name no parser or editor stored as a
// leaf-list) is answered as it stands. Caller holds tree.mu.RLock.
func bracketBody(tree *Tree, name string) (string, bool) {
	if items, present := tree.multiValues[name]; present {
		return JoinLeafListMembers(items), true
	}
	v, ok := tree.values[name]
	return v, ok
}

// multiLeafText answers the quoted, space-joined text of a MultiLeafNode from
// multiValues (preserving token quoting across TreeFromPluginMap) or, when no
// multi-values are stored, from values. Caller holds tree.mu.RLock.
func multiLeafText(tree *Tree, name string) (string, bool) {
	if mv := tree.multiValues[name]; len(mv) > 0 {
		return JoinLeafListMembers(mv), true
	}
	v, ok := tree.values[name]
	return v, ok
}
