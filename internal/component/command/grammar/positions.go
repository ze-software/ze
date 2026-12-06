// Design: docs/architecture/cli/root-namespace-grammar.md — shared command positions.
// Related: internal/component/command/usage.go — declared argument placement.
package grammar

import (
	"cmp"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/command"
)

// PositionConflict names two declarations offering different roles at one
// position. A value's type constraints do not turn it into a keyword.
type PositionConflict struct {
	Prefix         string `json:"prefix"`
	Value          string `json:"value"`
	ValueCommand   string `json:"value-command"`
	Keyword        string `json:"keyword"`
	KeywordCommand string `json:"keyword-command"`
}

// Finding renders the declarations that share the position.
func (c PositionConflict) Finding() Finding {
	return Finding{Command: c.Prefix, Rule: "R11", Message: msg(
		"keyword ", c.Keyword, " in `", c.KeywordCommand, "` shares a position with <",
		c.Value, "> in `", c.ValueCommand, "`")}
}

// PositionConflicts checks reachable branches of the merged model, including
// executable descendants of navigation-only containers. Literal paths and
// argument placements come from the same usage model as help and completion.
func PositionConflicts(root *command.Node) []PositionConflict {
	if root == nil {
		return nil
	}
	conflicts := make(map[PositionConflict]struct{})
	for name, verb := range root.Children {
		var declarations []positionDeclaration
		collectPositionDeclarations(verb, []string{name}, &declarations)
		slices.SortFunc(declarations, func(a, b positionDeclaration) int { return cmp.Compare(a.path, b.path) })
		for i, left := range declarations {
			for _, right := range declarations[i+1:] {
				findPositionConflicts(left, right, conflicts)
			}
		}
	}
	return sortedPositionConflicts(conflicts)
}

// AddedPositionConflicts finds mixed positions introduced by a candidate
// model, using both declarations as identity. A new branch cannot borrow a
// debt entry belonging to a different command in the installed grammar.
func AddedPositionConflicts(base, candidate *command.Node) []PositionConflict {
	known := make(map[PositionConflict]bool)
	for _, conflict := range PositionConflicts(base) {
		known[conflict] = true
	}
	return slices.DeleteFunc(PositionConflicts(candidate), func(conflict PositionConflict) bool {
		return known[conflict]
	})
}

type positionDeclaration struct {
	path  string
	start *positionState
}

func collectPositionDeclarations(node *command.Node, path []string, result *[]positionDeclaration) {
	if node == nil {
		return
	}
	if node.WireMethod != "" && node.Modifier == command.ModifierNone {
		if _, exempt := ExemptCategory(node.WireMethod); !exempt {
			usage := command.Usage(path, node)
			start := buildPositions(usage, node, len(path), nil)
			*result = append(*result, positionDeclaration{path: strings.Join(path, " "), start: start})
		}
	}
	for name, child := range node.Children {
		if child != nil && child.Modifier == command.ModifierNone {
			collectPositionDeclarations(child, append(path, name), result)
		}
	}
}

type positionState struct {
	edges []positionEdge
	skip  *positionState
}

type positionEdge struct {
	label string
	value bool
	next  *positionState
}

// buildPositions lowers each usage entry into the next words it offers. The
// state after a keyword-only leaf or a modifier is owned by that keyword.
// Usage labels a legacy optional positional leaf as an option, so use its
// ArgDef to tell whether the binder also accepts it unlabelled.
func buildPositions(tokens []command.UsageToken, node *command.Node, pathWords int, next *positionState) *positionState {
	if len(tokens) == 0 {
		return next
	}
	token := tokens[0]
	tail := tokens[1:]
	if token.Kind == command.UsageKeyword && pathWords > 0 {
		return literalPosition(token.Text, buildPositions(tail, node, pathWords-1, next))
	}
	if token.Kind == command.UsageKeyword {
		if group := node.Children[token.Text]; group != nil && group.Modifier == command.ModifierRequired {
			values := len(group.ArgDefs)
			return literalPosition(token.Text, buildPositions(tail[:values], group, 0,
				buildPositions(tail[values:], node, 0, next)))
		}
	}
	rest := buildPositions(tail, node, pathWords, next)
	switch token.Kind {
	case command.UsageKeyword:
		return literalPosition(token.Text, rest)
	case command.UsageFlag:
		state := literalPosition(token.Text, rest)
		state.skip = rest
		return state
	case command.UsageGroup, command.UsageGroupRepeat, command.UsageGroupOneOf, command.UsageChoice:
		return modifierPosition(token, node, rest)
	case command.UsageValue, command.UsageOption:
		return argumentPosition(token, node, rest)
	case command.UsageUnspecified:
		// A token the usage parser did not classify adds no position.
		return rest
	default:
		return rest
	}
}

func literalPosition(keyword string, next *positionState) *positionState {
	return &positionState{edges: []positionEdge{{label: keyword, next: next}}}
}

func modifierPosition(token command.UsageToken, node *command.Node, rest *positionState) *positionState {
	group := node.Children[token.Text]
	state := &positionState{}
	switch token.Kind {
	case command.UsageChoice:
		keywords := slices.Clone(token.Values)
		slices.Sort(keywords)
		for _, keyword := range keywords {
			state.edges = append(state.edges, positionEdge{label: keyword, next: rest})
		}
		state.skip = rest
	case command.UsageGroupOneOf:
		for _, member := range token.Group {
			state.edges = append(state.edges, positionEdge{label: member.Text,
				next: buildPositions(member.Group, group.Children[member.Text], 0, rest)})
		}
	case command.UsageGroup, command.UsageGroupRepeat:
		end := rest
		if token.Kind == command.UsageGroupRepeat {
			end = state
		}
		state.edges = []positionEdge{{label: token.Text, next: buildPositions(token.Group, group, 0, end)}}
		state.skip = rest
	case command.UsageUnspecified, command.UsageKeyword, command.UsageValue, command.UsageOption, command.UsageFlag:
		// buildPositions hands this function a group or a choice token only.
		panic("BUG: grammar: modifierPosition called for the non-group token " + token.Text)
	}
	return state
}

func argumentPosition(token command.UsageToken, node *command.Node, rest *positionState) *positionState {
	state := &positionState{}
	index := slices.IndexFunc(node.ArgDefs, func(def command.ArgDef) bool { return def.Name() == token.Text })
	if index < 0 {
		state.edges = []positionEdge{{label: token.Text, value: true, next: rest}}
		return state
	}
	def := &node.ArgDefs[index]
	open := appendArgumentEdges(state, def, rest)
	if open {
		state.edges = []positionEdge{{label: token.Text, value: true, next: rest}}
	} else {
		slices.SortFunc(state.edges, func(a, b positionEdge) int { return cmp.Compare(a.label, b.label) })
	}
	if token.Kind == command.UsageOption && def.KeywordOnly() {
		state = literalPosition(token.Text, state)
	}
	if !def.Mandatory() {
		state.skip = rest
	}
	return state
}

// appendArgumentEdges adds each closed enumeration branch. Its caller uses
// only the value edge if a union has an open member. A pattern or range still
// describes an open value slot.
func appendArgumentEdges(state *positionState, def *command.ArgDef, rest *positionState) (open bool) {
	switch def.Kind() {
	case command.ArgEnum:
		for keyword := range def.EnumValues() {
			state.edges = append(state.edges, positionEdge{label: keyword, next: rest})
		}
	case command.ArgUnion:
		for member := range def.UnionDefs() {
			open = appendArgumentEdges(state, &member, rest) || open
		}
	case command.ArgString, command.ArgUint, command.ArgFlag:
		open = true
	}
	return open
}

type positionPair struct {
	left, right *positionState
}

func findPositionConflicts(left, right positionDeclaration, result map[PositionConflict]struct{}) {
	seen := make(map[positionPair]bool)
	var match func(positionPair, string)
	match = func(pair positionPair, prefix string) {
		if pair.left == nil {
			return
		}
		if pair.right == nil {
			return
		}
		if seen[pair] {
			return
		}
		seen[pair] = true
		match(positionPair{pair.left.skip, pair.right}, prefix)
		match(positionPair{pair.left, pair.right.skip}, prefix)
		for _, a := range pair.left.edges {
			for _, b := range pair.right.edges {
				switch {
				case a.value && b.value:
					match(positionPair{a.next, b.next}, joinPath(prefix, "<"+a.label+">"))
				case !a.value && !b.value && a.label == b.label:
					match(positionPair{a.next, b.next}, joinPath(prefix, a.label))
				case a.value && !b.value:
					result[PositionConflict{prefix, a.label, left.path, b.label, right.path}] = struct{}{}
				case !a.value && b.value:
					result[PositionConflict{prefix, b.label, right.path, a.label, left.path}] = struct{}{}
				}
			}
		}
	}
	match(positionPair{left.start, right.start}, "")
}

func sortedPositionConflicts(result map[PositionConflict]struct{}) []PositionConflict {
	out := make([]PositionConflict, 0, len(result))
	for conflict := range result {
		out = append(out, conflict)
	}
	slices.SortFunc(out, func(a, b PositionConflict) int {
		return cmp.Or(cmp.Compare(a.Prefix, b.Prefix), cmp.Compare(a.Keyword, b.Keyword),
			cmp.Compare(a.Value, b.Value), cmp.Compare(a.KeywordCommand, b.KeywordCommand),
			cmp.Compare(a.ValueCommand, b.ValueCommand))
	})
	return out
}
