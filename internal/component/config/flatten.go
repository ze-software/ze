// Design: docs/architecture/config/syntax.md — config parsing and loading
// Related: serialize.go — hierarchical serialization
// Related: serialize_annotated.go — column-aware annotated serialization
// Related: parser.go — automatic brace insertion, which parses the flat form

package config

import (
	"strings"

	"github.com/ze-software/ze/internal/component/config/yang/model"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// A ze:flatten container is written with its own name as a leading keyword on
// each child statement:
//
//	bind target looking-glass { run x }
//
// rather than as a nested block:
//
//	bind { target looking-glass { run x } }
//
// The parser reads both spellings for every container already (parser.go,
// automatic brace insertion), so the extension changes what ze PRINTS, not what
// it accepts. It exists so an operator sees back the spelling the documentation
// teaches: a config that reads one way and prints another is a diff on every
// commit.

// hasFlattenExtension reports whether a YANG entry carries ze:flatten.
func hasFlattenExtension(entry *model.Node) bool {
	for _, ext := range entry.Extensions {
		if ext.Name.Local == "flatten" {
			return true
		}
	}
	return false
}

// CanFlattenContainer reports whether a container's data has the shape the flat
// form can carry.
func CanFlattenContainer(tree *Tree, node *ContainerNode) bool {
	return canFlattenContainer(tree, node)
}

// canFlattenContainer reports whether a container's DATA has the one shape the
// flat form can carry: active list entries and nothing else. A leaf, a nested
// container, an inactive marker on the container or any list entry, or a list
// the printer writes positionally (a group of rows, or on a screen its one row
// on its own line) has no flat spelling, so the caller falls back to the next
// form serializeNode tries: in FormScreen the inline line when the container
// holds that list's one row alone ("bind target lg x",
// Form.canInlineContainer), else the nested block, which is always valid.
func canFlattenContainer(tree *Tree, node *ContainerNode) bool {
	if tree == nil {
		return false
	}
	if node == nil {
		return false
	}
	tree.mu.RLock()
	defer tree.mu.RUnlock()

	if tree.inactive || len(tree.inactiveValues) > 0 || len(tree.inactiveMembers) > 0 {
		return false
	}
	if len(tree.values) > 0 || len(tree.multiValues) > 0 || len(tree.containers) > 0 {
		return false
	}
	if len(tree.lists) == 0 {
		return false
	}
	// A comment inside the container, or after it, has no line in the flat
	// form, and neither has one above or after an entry: each flat line is a
	// statement of the container, so the parser would give such a comment to
	// the container rather than to the entry. Only the container's own
	// comments above it are written, above its first flat line.
	if tree.hasInnerCommentsLocked() {
		return false
	}
	if len(tree.comments.Statement.Trailing) > 0 {
		return false
	}
	for name, entries := range tree.lists {
		for _, entry := range entries {
			if entry == nil {
				continue
			}
			if entry.IsInactive() {
				return false
			}
			if entry.hasStatementComments() {
				return false
			}
		}
		listNode, ok := node.Get(name).(*ListNode)
		if !ok {
			return false
		}
		if usesMultiBlockForm(listNode) {
			return false
		}
	}
	return true
}

// usesMultiBlockForm reports whether the schema lets serializeNode write this
// list positionally: one grouped block ("name { key1 val1; key2 val2; }"),
// or, for one entry, its row on the list's own line ("name key1 val1",
// ListPrintsOneRow), rather than one block per entry. The entries decide
// between those forms (ListUsesMultiBlock). Keep it in step with the ListNode
// branch of serializeNode.
func usesMultiBlockForm(node *ListNode) bool {
	if node.RowCodec != "" {
		return true
	}
	return node.KeyName != "" && len(node.Children()) <= 2 && allChildrenAreLeaves(node)
}

// serializeFlattenedContainer writes each entry of each list child with the
// container name in front: "bind target looking-glass { ... }".
func (f Form) serializeFlattenedContainer(b *textbuf.Buffer, tree *Tree, name string, node *ContainerNode, indent int) {
	tree.mu.RLock()
	defer tree.mu.RUnlock()

	writeCommentLines(b, strings.Repeat("\t", indent), tree.comments.Statement.Leading)

	for _, childName := range node.Children() {
		listNode, ok := node.Get(childName).(*ListNode)
		if !ok {
			continue // Only a list child prints with the container name in front.
		}
		if listNode.Ephemeral {
			continue // A hidden list is file content: see serializeNode.
		}
		if entries := tree.lists[childName]; entries != nil {
			f.serializeListBlocks(b, tree, childName, listNode, indent, name)
		}
	}
}

// serializeAnnotatedFlattenedContainer is serializeFlattenedContainer for the
// annotated view: same blocks, each line carrying its gutter.
func (f Form) serializeAnnotatedFlattenedContainer(b *textbuf.Buffer, tree *Tree, meta *MetaTree, name string, node *ContainerNode, columns ShowColumns, indent int) {
	tree.mu.RLock()
	defer tree.mu.RUnlock()
	if meta != nil {
		meta.mu.RLock()
		defer meta.mu.RUnlock()
	}

	for _, childName := range node.Children() {
		listNode, ok := node.Get(childName).(*ListNode)
		if !ok || listNode.Hidden || listNode.Ephemeral {
			continue
		}
		f.serializeAnnotatedList(b, tree, meta, childName, listNode, columns, indent, name)
	}
}
