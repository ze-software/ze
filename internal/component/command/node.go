// Design: docs/architecture/api/commands.md — command tree types
// Related: completer.go — command completion using tree
// Related: help.go — dynamic help generation

// Package command provides shared types and logic for operational command execution.
// Both the standalone CLI (cmd/ze/cli) and the unified CLI model's command mode
// (internal/component/cli) use this package for command trees,
// completion, and pipe operators.
package command

import "maps"

// ArgKind identifies the type of a command argument from YANG leaf metadata.
type ArgKind uint8

const (
	ArgString ArgKind = iota
	ArgEnum
	ArgUint
	ArgUnion
	// ArgFlag is a YANG `type empty` leaf: the keyword alone is the argument,
	// and no value follows it (`force`).
	ArgFlag
)

// UintRange represents a contiguous range of unsigned integer values.
type UintRange struct {
	Min uint64
	Max uint64
}

// ArgInherit says whether a command takes the values the containers ABOVE it
// declare. The zero value takes them, because that is what every command under
// a container that names an object does: `request interface <name> up` and
// `request interface <name> down` both act on the interface `interface` names.
type ArgInherit uint8

const (
	// ArgInheritAncestors is the zero value: every leaf a non-command container
	// on this command's path declares is part of this command's grammar.
	ArgInheritAncestors ArgInherit = iota
	// ArgInheritNone says this command acts on none of the objects its
	// containers name, so their leaves are not its arguments (for example,
	// `show bgp peer list` reads the whole peer set).
	ArgInheritNone
)

// argInheritNoneWord is the word a module writes to take none of the values
// its containers declare. It is named because it is the only one of the two a
// module ever writes, so it is the vocabulary this package publishes.
const argInheritNoneWord = "none"

// argInheritNames names each mode for a reader and for the YANG argument that
// selects it. ParseArgInherit reads this one table, so a module and this
// package cannot disagree about what a mode is called.
var argInheritNames = [...]string{
	ArgInheritAncestors: "ancestors",
	ArgInheritNone:      argInheritNoneWord,
}

// ParseArgInherit answers the mode a ze:inherit argument names, and false for a
// word the table does not hold. A word nobody declared must not fall back to a
// mode that silently drops a command's arguments (ai/rules/evidence.md).
func ParseArgInherit(argument string) (ArgInherit, bool) {
	for i, name := range argInheritNames {
		if name == argument {
			// i is a range index over argInheritNames, so the conversion cannot
			// reach a mode the table does not hold.
			return ArgInherit(i), true //nolint:gosec // i indexes argInheritNames itself
		}
	}
	return ArgInheritAncestors, false
}

// String names the mode. A value outside the declared set names itself as the
// inheriting one rather than as a number.
func (a ArgInherit) String() string {
	if int(a) < len(argInheritNames) {
		return argInheritNames[a]
	}
	return argInheritNames[ArgInheritAncestors]
}

// The bounds on the two help texts a command declares, in one place so no gate
// disagrees with another about them. The owner set both on 2026-09-03
// (plan/spec-command-help-and-description.md, D-4).
//
// MaxSummaryChars is a RENDER bound. Every Ze overlay is clamped to [48, 96]
// characters by overlayInnerWidth (internal/component/cli/model_render.go), so
// a summary past 96 cannot render whole in any of them. The cli package imports
// this one, so the number is restated here rather than derived, and a change to
// overlayInnerWidth changes it here too.
//
// MaxDescriptionBytes is a SIZE bound. Only the command's own help page prints the
// explanation, and it arrives from another process for a plugin command, so it
// is bounded before it is stored (docs/contributing/ze-go-style.md, "A limit on
// everything").
const (
	MaxSummaryChars     = 96
	MaxDescriptionBytes = 4096
)

// Node represents a node in the operational command tree.
// Used for completion and command validation across CLI and editor command mode.
type Node struct {
	Name string
	// ShortHelp is the one-line summary of this node, from the YANG ze:help
	// extension. Every surface that shows a command on one line
	// reads it: a list row, a completion candidate, a table cell.
	ShortHelp string
	// Description is the long explanation of this node, from the YANG description
	// statement. Only the help
	// page for this one command reads it, and it holds the newlines its author
	// wrote. Empty means nobody has written an explanation for this command. The
	// help page then prints the summary alone, and `le doc yang-contract help-shape`
	// refuses the empty text on a node the commit under test added or changed
	// (plan/spec-command-help-and-description.md, AC-1).
	Description string
	// Hidden removes this node and its descendants from help and completion.
	// Execution still resolves their full paths through FindNode.
	Hidden       bool
	WireMethod   string   // Handler dispatch key (from ze:command argument). Empty for grouping nodes.
	TaskSupport  string   // MCP task-support level (from ze:task-support). Empty = optional.
	Backend      []string // Allowed backends (from ze:backend). Nil = unrestricted.
	EnsureExists string   // Rollback WireMethod from ze:ensure-exists. Empty = not a checkpoint.
	Children     map[string]*Node
	ArgDefs      []ArgDef // Typed argument definitions from YANG leaves inside ze:command.

	// Modifier says this node is an optional trailing GROUP of its parent's
	// command rather than a command of its own: `announce ... [tag <key>
	// <value>]`. It is set from ze:modifier and is ModifierNone everywhere else.
	//
	// A group earns the extension only when it carries more than one value or
	// repeats. One optional value is one optional leaf, which already renders
	// `[name <name>]`.
	Modifier Modifier
	// ModifierOrder is the position the module declares this group in, counting
	// from 1 among its siblings. Children is a map, so the declaration order is
	// carried here or it is lost.
	ModifierOrder int

	// Inherit says whether the leaves the containers above this command declare
	// are part of its grammar. It is set from ze:inherit and is
	// ArgInheritAncestors everywhere else.
	Inherit ArgInherit

	// DynamicChildren returns additional completion suggestions at this node.
	// Called alongside static Children when completing. Used for runtime data
	// like peer names/IPs that aren't known at tree build time.
	DynamicChildren func() []Suggestion

	// ValueHints returns terminal argument value suggestions at this node.
	// Unlike DynamicChildren (navigation targets), value hints complete an
	// argument and do not lead to further subcommands. Examples: address
	// families ("ipv4/unicast"), log levels ("debug", "warn").
	ValueHints func() []Suggestion

	// HintRequest carries the network instance, typed command path (with path
	// values in place), completed argument words, and current partial word for
	// live completion producers.
	//
	// ArgumentHints completes the terminal argument tail, preserving completed
	// values and the current partial. It may perform caller-bound I/O and MUST
	// return its failure. Static ValueHints win duplicate names on the first
	// argument; later arguments use ArgumentHints alone.
	ArgumentHints HintProducer

	// PathValueHints completes a value typed inside a command path on the node
	// that precedes the value (for example, `device ` in `request fleet command
	// device <name> run`). Unlike ArgumentHints, it does not accept an open
	// argument tail on container nodes.
	PathValueHints HintProducer

	// CompleteOnRequest marks a node whose live values are queried on explicit
	// Tab / `?` only, never while typing.
	CompleteOnRequest bool

	// ArgumentCommandLine marks a command whose ze:rest-of-line leaf carries
	// an inner operational command line.
	ArgumentCommandLine bool

	// completionCommand marks a registered completion-only command. Such a node
	// has no WireMethod, but its argument tail still belongs to that command.
	completionCommand bool
}

// HintRequest carries the context of one live completion request.
type HintRequest struct {
	Instance  string
	TypedPath string
	Completed []string
	Partial   string
}

// HintProducer answers live completion suggestions for one node.
type HintProducer func(HintRequest) ([]Suggestion, error)

// RPCInfo holds the fields needed to build a command tree from RPC registrations.
// Callers convert their domain-specific RPC types to this before calling BuildTree.
type RPCInfo struct {
	CLICommand string
	ReadOnly   bool
}

// BuildTree creates a command tree from RPC registrations.
// If readOnly is true, only RPCs marked ReadOnly are included.
func BuildTree(rpcs []RPCInfo, readOnly bool) *Node {
	root := &Node{Children: make(map[string]*Node)}

	for _, rpc := range rpcs {
		if readOnly && !rpc.ReadOnly {
			continue
		}

		parts := splitFields(rpc.CLICommand)
		if len(parts) == 0 {
			continue
		}

		current := root
		for _, part := range parts {
			if current.Children == nil {
				current.Children = make(map[string]*Node)
			}
			child, ok := current.Children[part]
			if !ok {
				child = &Node{Name: part, Hidden: current.Hidden}
				current.Children[part] = child
			}
			current = child
		}
		current.completionCommand = true
	}

	return root
}

// CommandEntry is a registered command as a command tree reads it: its path
// and the two help texts of its node. MergeCommandPaths grafts it onto a tree
// that may lack its node (a tree built from what one process holds, such as
// the `ze cli` client's from the daemon's rows); OverlayCommandPaths reads its
// path alone and copies the node a daemon tree already holds.
type CommandEntry struct {
	Name        string // full command path, space-separated (e.g. "show bgp irr")
	ShortHelp   string // the one-line summary shown alongside the completion
	Description string // the long explanation the command's own help page prints
}

// MergeCommandPaths inserts each entry's command path into the tree as
// completion-only nodes, creating any missing intermediate and leaf nodes.
//
// It is NON-DESTRUCTIVE: an existing node (a YANG-backed command or grouping
// node) is never modified. Its WireMethod, ArgDefs, and children are left
// intact. Each of the entry's two help fields is applied ONLY to a leaf node
// this call creates, or to one that holds nothing in THAT field. So a plugin
// command can never overwrite a builtin's metadata, and dispatch precedence
// (builtins win over plugin commands) holds at the completion layer too.
//
// The merge grafts the node of a command the tree lacks: the `ze cli`
// client's tree, built from the daemon's rows, and the local-data commands.
// The two texts an entry carries are the ones the daemon read from the
// command's own node (the ze:help and description of its ze:command
// container), never a text a plugin declared, so the merge is no second
// source of help (spec cli-command-rationalization-families AC-99, AC-102).
// Each field is still applied only where the node holds none, so a node the
// tree already holds keeps its own text.
//
// Entries whose Name is empty after whitespace splitting are skipped, and a nil
// root is a no-op. Called after the YANG-derived tree is built to surface
// commands that tree lacks (which are otherwise absent from tab-completion).
func MergeCommandPaths(root *Node, entries []CommandEntry) {
	if root == nil {
		return
	}
	for _, e := range entries {
		parts := splitFields(e.Name)
		if len(parts) == 0 {
			continue
		}
		current := root
		for i, part := range parts {
			if current.Children == nil {
				current.Children = make(map[string]*Node)
			}
			child, ok := current.Children[part]
			if !ok {
				child = &Node{Name: part, Hidden: current.Hidden}
				current.Children[part] = child
			}
			if i == len(parts)-1 {
				child.completionCommand = true
				if child.ShortHelp == "" {
					child.ShortHelp = e.ShortHelp
				}
				if child.Description == "" {
					child.Description = e.Description
				}
			}
			current = child
		}
	}
}

// OverlayCommandPaths answers base with a copy of the node each entry's path
// names, and leaves base untouched: every node on such a path is copied, and
// every other subtree is shared with base. A surface that keeps one long-lived
// tree reads the answer for one request only, so it never races another
// reader of base, and a writer of the answer (the argument hints
// WireArgCompletion hangs) never writes base.
//
// It adds no node. Every command a plugin registers is the path of a
// ze:command node (Stage 1 refuses one that is not: refuseNodelessCommands in
// plugin/server), so base already holds each entry's node, whether or not its
// plugin runs. An entry whose path base does not hold adds nothing, so a path
// a surface removed (WithoutCommandPaths, a streaming-only command on a
// one-shot surface) stays removed.
//
// It reads each entry's path alone. The copied node carries the base node's
// own texts: the node is the one declaration of a command's help, so no text
// an entry carries is written onto it (spec
// cli-command-rationalization-families AC-102). Its one caller is
// WithArgCompletion, which hangs a request's argument producers on the copy.
// A nil base answers a tree with no node.
func OverlayCommandPaths(base *Node, entries []CommandEntry) *Node {
	if base == nil {
		base = &Node{}
	}
	root := copyNodeForOverlay(base)
	copied := map[*Node]bool{root: true}
	for _, e := range entries {
		parts := splitFields(e.Name)
		if len(parts) == 0 {
			continue
		}
		if FindNode(root, parts) == nil {
			continue // no node: nothing to copy
		}
		current := root
		for _, part := range parts {
			child := current.Children[part]
			if !copied[child] {
				child = copyNodeForOverlay(child)
				copied[child] = true
			}
			current.Children[part] = child
			current = child
		}
	}
	return root
}

// WithoutCommandPaths answers base with each path's node, and the subtree
// under it, removed, and leaves base untouched: every node on a removed path
// is copied, and every other subtree is shared with base, as
// OverlayCommandPaths does, which adds back no path this removed. A path base does not hold removes nothing, and
// when base holds none of the paths the answer is base itself. A
// surface that must not offer a command the shared tree holds (a one-shot
// surface and a streaming-only command) reads the answer.
func WithoutCommandPaths(base *Node, paths []string) *Node {
	if base == nil {
		return nil
	}
	var held []string
	for _, path := range paths {
		if FindNode(base, splitFields(path)) != nil {
			held = append(held, path)
		}
	}
	if len(held) == 0 {
		return base // nothing to remove: the caller keeps base itself
	}
	root := copyNodeForOverlay(base)
	for _, path := range held {
		parts := splitFields(path)
		if len(parts) == 0 {
			continue
		}
		current := root
		for _, part := range parts[:len(parts)-1] {
			child, ok := current.Children[part]
			if !ok {
				current = nil
				break
			}
			child = copyNodeForOverlay(child)
			current.Children[part] = child
			current = child
		}
		if current != nil {
			delete(current.Children, parts[len(parts)-1])
		}
	}
	return root
}

// OnlyCommandPaths answers base keeping only the nodes along paths and their
// subtrees, leaving base untouched. Used by streaming relay completion so only
// streaming-only commands appear.
func OnlyCommandPaths(base *Node, paths []string) *Node {
	if base == nil {
		return nil
	}
	root := &Node{
		Name:              base.Name,
		ShortHelp:         base.ShortHelp,
		Description:       base.Description,
		Children:          make(map[string]*Node),
		DynamicChildren:   base.DynamicChildren,
		Inherit:           base.Inherit,
		CompleteOnRequest: base.CompleteOnRequest,
	}
	for _, path := range paths {
		parts := splitFields(path)
		if len(parts) == 0 {
			continue
		}
		orig := base
		dst := root
		for i, part := range parts {
			if orig.Children == nil {
				break
			}
			child, ok := orig.Children[part]
			if !ok {
				break
			}
			if i == len(parts)-1 {
				dst.Children[part] = child
				break
			}
			next, exists := dst.Children[part]
			if !exists {
				next = &Node{
					Name:        child.Name,
					ShortHelp:   child.ShortHelp,
					Description: child.Description,
					Children:    make(map[string]*Node),
					Inherit:     child.Inherit,
				}
				dst.Children[part] = next
			}
			orig = child
			dst = next
		}
	}
	return root
}

// copyNodeForOverlay copies n with a children map of its own, so the overlay
// can add a child without writing to n's map. The children themselves stay
// shared until the overlay walks through them.
func copyNodeForOverlay(n *Node) *Node {
	c := *n
	c.Children = make(map[string]*Node, len(n.Children)+1)
	maps.Copy(c.Children, n.Children)
	return &c
}

// splitFields splits a string by whitespace, like strings.Fields but avoids the import.
func splitFields(s string) []string {
	var fields []string
	start := -1
	for i, c := range s {
		if c == ' ' || c == '\t' {
			if start >= 0 {
				fields = append(fields, s[start:i])
				start = -1
			}
		} else if start < 0 {
			start = i
		}
	}
	if start >= 0 {
		fields = append(fields, s[start:])
	}
	return fields
}
