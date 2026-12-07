// Design: docs/architecture/config/syntax.md -- Child order.
// Related: ../yang_schema_order.go -- diagnostics for the configuration reader.

package compiler

import (
	"slices"

	gyang "github.com/openconfig/goyang/pkg/yang"

	"github.com/ze-software/ze/internal/component/config/yang/model"
)

// DefinitionChild identifies a direct member of a resolved schema block.
// Statement is the source declaration, which can be inside a grouping. For a
// shorthand case it is the declaration of the member that goyang wrapped.
// Augment is zero for the block's own declarations.
type DefinitionChild struct {
	Name      string
	Entry     *gyang.Entry
	Statement *gyang.Statement
	Augment   DefinitionAugment
}

// DefinitionAugment identifies the statement that adds a schema member and its
// full source order. Node.ParentNode identifies a uses-local augment.
type DefinitionAugment struct {
	Node  gyang.Node
	Order model.OrderKey
}

// SchemaChildrenInDefinitionOrder answers the direct Entry.Dir children,
// including choices and cases, and the sorted names it could not place.
// An operation stores its input and output separately in Entry.RPC. goyang
// does not insert shorthand case entries inside those sections.
func SchemaChildrenInDefinitionOrder(entry *gyang.Entry) (children []DefinitionChild, unplaced []string) {
	walk := childOrderWalk{
		keepChoices: true,
		placed:      make(map[*gyang.Entry]bool, len(entry.Dir)),
		visit: func(name string, child *gyang.Entry, stmt *gyang.Statement, augment DefinitionAugment) {
			children = append(children, DefinitionChild{Name: name, Entry: child, Statement: stmt, Augment: augment})
		},
	}
	if entry.IsChoice() {
		walk.choice(entry)
	} else {
		walk.block(entry)
	}
	unplaced = walk.unplaced(entry, nil)
	slices.Sort(unplaced)
	return children, unplaced
}

// WalkDataChildrenInDefinitionOrder visits the data children in definition
// order, expanding choices and cases. It answers the sorted names of the
// data children it could not place.
func WalkDataChildrenInDefinitionOrder(entry *gyang.Entry, visit func(string, *gyang.Entry)) []string {
	walk := childOrderWalk{
		placed: make(map[*gyang.Entry]bool, len(entry.Dir)),
		visit: func(name string, child *gyang.Entry, _ *gyang.Statement, _ DefinitionAugment) {
			visit(name, child)
		},
	}
	walk.block(entry)
	unplaced := walk.unplaced(entry, nil)
	slices.Sort(unplaced)
	return unplaced
}

// childOrderWalk visits the children of one block. Entry.Dir is an unordered
// map. Read the statements entries retain, expand uses and includes where
// they appear, and then read the statements of any applied augments.
type childOrderWalk struct {
	keepChoices bool
	placed      map[*gyang.Entry]bool
	included    map[*gyang.Module]bool
	visit       func(string, *gyang.Entry, *gyang.Statement, DefinitionAugment)
}

// block places the children of a module, container, list or case.
func (w *childOrderWalk) block(holder *gyang.Entry) {
	if holder.Node != nil {
		stmt := holder.Node.Statement()
		if w.keepChoices && holder.IsCase() && stmt.Keyword != keywordCase {
			// FixChoice gives each shorthand case its member's statement.
			w.place(stmt, holder.Dir[stmt.Argument], DefinitionAugment{})
		} else {
			w.statements(stmt, holder.Node, holder, DefinitionAugment{})
		}
	} else if !w.keepChoices {
		return // The configuration reader reports its children unplaced.
	}
	// Augments can populate an implicit input or output without a statement.
	for _, augment := range augmentsInOrder(holder) {
		w.statements(augment.Node.Statement(), augment.Node, holder, augment)
	}
}

// statements places the children declared by the substatements of stmt.
// A uses resolves its grouping from the scope that contains the statement.
func (w *childOrderWalk) statements(stmt *gyang.Statement, scope gyang.Node, holder *gyang.Entry, augment DefinitionAugment) {
	for _, sub := range stmt.SubStatements() {
		switch sub.Keyword {
		case keywordUses:
			grouping := gyang.FindGrouping(scope, sub.Argument, map[string]bool{})
			if grouping == nil {
				continue // goyang refused the module set already.
			}
			w.statements(grouping.Statement(), grouping, holder, augment)
		case "include":
			w.include(scope, sub.Argument, holder, augment)
		case keywordChoice:
			child := holder.Dir[sub.Argument]
			if w.keepChoices {
				w.place(sub, child, augment)
			} else {
				w.choice(child)
			}
		case keywordLeaf, keywordLeafList, keywordContainer, keywordList,
			keywordAnydata, keywordAnyxml, "action", "notification", "rpc":
			w.place(sub, holder.Dir[sub.Argument], augment)
		}
	}
}

// include places the top-level children declared by a submodule at the
// include statement. Each submodule is walked once, so an include cycle ends.
func (w *childOrderWalk) include(scope gyang.Node, name string, holder *gyang.Entry, augment DefinitionAugment) {
	module, ok := scope.(*gyang.Module)
	if !ok {
		return // Only a module or submodule can include a submodule.
	}
	for _, included := range module.Include {
		if included.Name != name {
			continue
		}
		if included.Module == nil {
			continue // goyang refused the module set already.
		}
		if w.included[included.Module] {
			continue
		}
		if w.included == nil {
			w.included = map[*gyang.Module]bool{}
		}
		w.included[included.Module] = true
		w.statements(included.Module.Statement(), included.Module, holder, augment)
	}
}

// choice places a choice's own cases and then the cases added by augments.
func (w *childOrderWalk) choice(choice *gyang.Entry) {
	if choice == nil {
		return // The module set removed the choice.
	}
	if choice.Node == nil {
		return // No statement to read. The children are reported unplaced.
	}
	w.choiceStatements(choice.Node.Statement(), choice, DefinitionAugment{})
	for _, augment := range augmentsInOrder(choice) {
		w.choiceStatements(augment.Node.Statement(), choice, augment)
	}
}

// choiceStatements visits the cases declared by stmt or expands them to
// data nodes. A data statement directly under a choice is a shorthand case.
func (w *childOrderWalk) choiceStatements(stmt *gyang.Statement, choice *gyang.Entry, augment DefinitionAugment) {
	for _, sub := range stmt.SubStatements() {
		member := choice.Dir[sub.Argument]
		if member == nil {
			continue
		}
		switch sub.Keyword {
		case keywordCase:
			if w.keepChoices {
				w.place(sub, member, augment)
			} else {
				w.block(member)
			}
		case keywordChoice:
			if w.keepChoices {
				w.place(sub, member, augment)
			} else {
				w.choice(shorthandMember(member, sub.Argument))
			}
		case keywordLeaf, keywordLeafList, keywordContainer, keywordList, keywordAnydata, keywordAnyxml:
			if w.keepChoices {
				w.place(sub, member, augment)
			} else {
				w.place(sub, shorthandMember(member, sub.Argument), augment)
			}
		}
	}
}

// shorthandMember answers the node a shorthand case holds. FixChoice wraps
// a directly named member in a case that bears the same name.
func shorthandMember(member *gyang.Entry, name string) *gyang.Entry {
	if member.IsCase() {
		return member.Dir[name]
	}
	return member
}

// place visits child once. A statement removed by the module set has no
// child to place.
func (w *childOrderWalk) place(stmt *gyang.Statement, child *gyang.Entry, augment DefinitionAugment) {
	if child == nil {
		return
	}
	if w.placed[child] {
		return
	}
	w.placed[child] = true
	w.visit(stmt.Argument, child, stmt, augment)
}

// unplaced appends the names of children the walk could not place, with the
// same choice and case expansion as the walk.
func (w *childOrderWalk) unplaced(holder *gyang.Entry, out []string) []string {
	for name, child := range holder.Dir {
		if child == nil {
			continue
		}
		if !w.keepChoices && child.IsChoice() {
			out = w.unplacedOfChoice(child, out)
			continue
		}
		if !w.placed[child] {
			out = append(out, name)
		}
	}
	return out
}

// unplacedOfChoice appends the unplaced data nodes of each case of choice.
func (w *childOrderWalk) unplacedOfChoice(choice *gyang.Entry, out []string) []string {
	for name, member := range choice.Dir {
		if member == nil {
			continue
		}
		if member.IsCase() {
			out = w.unplaced(member, out)
			continue
		}
		if member.IsChoice() {
			out = w.unplacedOfChoice(member, out)
			continue
		}
		if !w.placed[member] {
			out = append(out, name)
		}
	}
	return out
}

// augmentsInOrder orders the statements that goyang applied to target.
// goyang's processing order follows a map iteration. Children of an augment
// with no statement are reported unplaced.
func augmentsInOrder(target *gyang.Entry) []DefinitionAugment {
	augments := make([]DefinitionAugment, 0, len(target.Augmented))
	for _, augment := range target.Augmented {
		if augment.Node != nil {
			augments = append(augments, DefinitionAugment{Node: augment.Node, Order: StatementOrder(augment.Node)})
		}
	}
	slices.SortFunc(augments, func(a, b DefinitionAugment) int {
		return a.Order.Compare(b.Order)
	})
	return augments
}

// StatementOrder answers the source module, submodule, and statement indexes
// from the root of the source text to node.
func StatementOrder(node gyang.Node) model.OrderKey {
	var key model.OrderKey
	root := gyang.RootNode(node)
	if root != nil {
		key.Source = root.Name
		key.Module = root.Name
		if root.Kind() == "submodule" && root.BelongsTo != nil {
			key.Module = root.BelongsTo.Name
		}
	}
	for parent := node.ParentNode(); parent != nil; node, parent = parent, parent.ParentNode() {
		key.Position = append(key.Position, slices.Index(parent.Statement().SubStatements(), node.Statement()))
	}
	slices.Reverse(key.Position)
	return key
}
