// Design: docs/architecture/api/commands.md -- dynamic help generation
// Related: node.go -- command tree types

package command

import (
	"slices"
	"sort"

	"github.com/ze-software/ze/internal/core/textbuf"
)

// FindNode navigates the tree by the given path and returns the node,
// or nil if any segment is not found. Returns nil if root is nil.
func FindNode(root *Node, path []string) *Node {
	if root == nil {
		return nil
	}
	current := root
	for _, segment := range path {
		if current.Children == nil {
			return nil
		}
		child, ok := current.Children[segment]
		if !ok {
			return nil
		}
		current = child
	}
	return current
}

// HiddenAtPath reports whether a path crosses a hidden schema node. A path
// outside the schema has no visibility restriction unless an ancestor is hidden:
// plugins can register new commands under existing groupings.
func HiddenAtPath(root *Node, path []string) bool {
	node := root
	for _, name := range path {
		if node == nil {
			return false
		}
		if node.Hidden {
			return true
		}
		node = node.Children[name]
	}
	return node != nil && node.Hidden
}

// concealed reports whether help and completion keep n out: it is hidden
// (ze:hidden on it or an ancestor), or it is a grouping that is no command of
// its own and every one of whose children is concealed. Such a grouping leads
// only to hidden commands, so it is no word an operator can type: the
// dispatcher refuses it as an unknown command (its incomplete-command refusal
// lists no hidden command), and help and Tab do not offer it. A protocol
// provider's grouping that holds only the provider's hidden command is one,
// judged from the tree and never from a named path.
//
// A grouping with no children is not concealed: nothing says it leads only to
// hidden commands. The recursion walks the command schema tree Ze declares,
// never operator input, so its depth is the depth of that tree.
func (n *Node) concealed() bool {
	if n.Hidden {
		return true
	}
	if n.WireMethod != "" {
		return false
	}
	if n.completionCommand {
		return false
	}
	if n.DynamicChildren != nil {
		return false
	}
	if len(n.Children) == 0 {
		return false
	}
	for _, child := range n.Children {
		if child == nil {
			continue
		}
		if !child.concealed() {
			return false
		}
	}
	return true
}

// listedChildren names the children a help page lists, with the description
// each one shows, sorted by name.
//
// A `ze:modifier "choice"` child is left out: its name is never typed, so it is
// not a subcommand and not a token. The words its leaf declares reach the
// operator through the generated usage line and through completion
// (usage.go, completer.go). Every other child that is not concealed (hidden, or
// a grouping that leads only to hidden commands) is listed, including a
// modifier group whose keyword the operator does type.
//
// A `ze:modifier "one-of"` child is left out for the same reason, and its
// MEMBERS take its place: each member's keyword IS a token the operator types.
// Listing the group would name a word the handler rejects and hide the words it
// accepts.
func listedChildren(node *Node) []HelpEntry {
	if node == nil {
		return nil
	}
	if node.concealed() {
		return nil
	}
	entries := make([]HelpEntry, 0, len(node.Children))
	for name, child := range node.Children {
		if child == nil {
			continue
		}
		if child.concealed() {
			continue
		}
		if child.Modifier == ModifierChoice {
			continue
		}
		if child.Modifier == ModifierOneOf {
			for memberName, member := range child.Children {
				if member == nil {
					continue
				}
				if member.concealed() {
					continue
				}
				entries = append(entries, helpEntryFor(memberName, member))
			}
			continue
		}
		entries = append(entries, helpEntryFor(name, child))
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Name < entries[j].Name })
	return entries
}

// SubcommandNames answers the words an operator can type after node, sorted:
// the names a help page lists, so a `ze:modifier "choice"` child is left out
// and a `ze:modifier "one-of"` child is replaced by its members.
//
// The command catalogs (`ze help command '|' json` and the wiki catalog) read
// this rather than every child name, so they publish the words the handler
// accepts and never the name of a group the operator does not type. It answers
// nil for a node that lists nothing.
func SubcommandNames(node *Node) []string {
	entries := listedChildren(node)
	if len(entries) == 0 {
		return nil
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		names = append(names, entry.Name)
	}
	return names
}

// helpEntryFor answers the line one child shows: its own description, or a
// summary of its children when it states none.
func helpEntryFor(name string, node *Node) HelpEntry {
	if node == nil {
		return HelpEntry{Name: name}
	}
	desc := node.ShortHelp
	if desc == "" && len(node.Children) > 0 {
		desc = describeChildren(node)
	}
	return HelpEntry{Name: name, Desc: desc}
}

// HelpEntry is a name + summary pair for a help section row.
type HelpEntry struct {
	Name string
	Desc string
}

// HelpEntries returns the children of the node at path as name/description pairs.
// Returns nil if the path is not found or root is nil.
func HelpEntries(root *Node, path []string) []HelpEntry {
	if root == nil {
		return nil
	}
	node := root
	if len(path) > 0 {
		node = FindNode(root, path)
		if node == nil {
			return nil
		}
	}
	entries := listedChildren(node)
	if len(entries) == 0 {
		return nil
	}
	return entries
}

// describeChildren returns a summary of a node's children for grouping nodes
// that have no description of their own.
func describeChildren(node *Node) string {
	names := make([]string, 0, len(node.Children))
	for name, child := range node.Children {
		if child == nil {
			continue
		}
		if child.concealed() {
			continue
		}
		names = append(names, name)
	}
	slices.Sort(names)

	if len(names) > 4 {
		var b textbuf.Buffer
		return b.Reset().Str("subcommands: ").Str(names[0]).Str(", ").Str(names[1]).Str(", ").Str(names[2]).Str(", ... (").Int(int64(len(names))).Str(" total)").String()
	}

	var tb textbuf.Buffer
	return tb.Str("subcommands: ").Join(names, ", ").String()
}
