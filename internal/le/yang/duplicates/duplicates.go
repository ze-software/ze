// Design: docs/architecture/le-tooling.md -- the duplicate YANG declaration check
// Detail: statement.go -- the canonical form two declarations are compared in
// Detail: canonical.go -- the form offered to a check that compares git versions
// Detail: allowlist.go -- the reasoned exceptions
//
// Package yangduplicates refuses a YANG declaration written twice in the
// shipped modules: two copies of a typedef, grouping, leaf, leaf-list,
// container, list or inline enumeration, and a typedef that only renames
// another. It compares parsed statements, never source text.

package yangduplicates

import (
	"slices"
	"strings"

	goyang "github.com/openconfig/goyang/pkg/yang"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// noParent marks a declaration no other declaration encloses.
const noParent = -1

// declaration is one compared statement.
type declaration struct {
	owner     module
	statement *goyang.Statement
	// parent is the index of the nearest enclosing declaration, or noParent.
	parent int
	// trail names every step from the module to this statement. below names the
	// steps from the parent declaration alone.
	trail string
	below string
}

// place names the declaration for a report and for the allowlist. It carries
// no line number, so an entry outlives an edit above the declaration.
func (d declaration) place() Place {
	return Place{Declaration: d.owner.name + ": " + d.trail, At: d.statement.Location()}
}

// keys answers the canonical forms that make another declaration a copy of
// this one: sharing any key is enough.
//
// A node is a copy when its whole tree agrees, name and prose included, since
// the same type under different prose is a different setting. A typedef or
// grouping is a shared definition already, so it is also a copy when its name
// and its constraints agree under different prose, or when all but its name
// agrees.
func (d declaration) keys() []string {
	switch d.statement.Keyword {
	case keywordTypedef, keywordGrouping:
		return []string{
			d.owner.head(d.statement) + d.owner.body(d.statement, isText, nil),
			d.statement.Keyword + d.owner.body(d.statement, nil, nil),
		}
	}
	return []string{d.owner.render(d.statement, nil)}
}

// isDeclaration reports whether the check compares statement. A type is
// compared only as an inline enumeration.
func isDeclaration(statement *goyang.Statement) bool {
	switch statement.Keyword {
	case keywordTypedef, keywordGrouping, keywordLeaf, keywordLeafList, keywordContainer, keywordList:
		return true
	case keywordType:
		return statement.Argument == keywordEnumeration
	}
	return false
}

// survey holds every declaration of the modules, in module path order and then
// source order, and the class of copies each belongs to.
type survey struct {
	declarations []declaration
	// classes maps a declaration to the first declaration it is a copy of,
	// directly or through others, and to itself when it is the first.
	classes []int
	// sizes counts the members of a class, at the index of its first member.
	sizes []int
}

func newSurvey(modules []module) *survey {
	s := &survey{}
	for _, owner := range modules {
		s.collect(owner, owner.statement, noParent, "", "")
	}
	s.classify()
	return s
}

// collect records the declarations inside statement. The recursion follows a
// source file of the checkout, never input from a peer.
func (s *survey) collect(owner module, statement *goyang.Statement, parent int, trail, below string) {
	for _, child := range statement.SubStatements() {
		step := child.Keyword
		if child.HasArgument {
			step += " " + strings.Join(strings.Fields(child.Argument), " ")
		}
		childTrail, childBelow := joinStep(trail, step), joinStep(below, step)
		if !isDeclaration(child) {
			s.collect(owner, child, parent, childTrail, childBelow)
			continue
		}
		s.declarations = append(s.declarations, declaration{
			owner: owner, statement: child, parent: parent, trail: childTrail, below: childBelow,
		})
		s.collect(owner, child, len(s.declarations)-1, childTrail, "")
	}
}

func joinStep(trail, step string) string {
	if trail == "" {
		return step
	}
	return trail + " / " + step
}

// classify puts declarations that share a key in one class. The first member
// of a class stands for it, so classes are numbered in source order.
func (s *survey) classify() {
	s.classes = make([]int, len(s.declarations))
	for index := range s.classes {
		s.classes[index] = index
	}
	first := make(map[string]int, len(s.declarations))
	for index, one := range s.declarations {
		for _, key := range one.keys() {
			earlier, seen := first[key]
			if !seen {
				first[key] = index
				continue
			}
			a, b := s.root(earlier), s.root(index)
			s.classes[max(a, b)] = min(a, b)
		}
	}
	s.sizes = make([]int, len(s.declarations))
	for index := range s.classes {
		s.classes[index] = s.root(index)
		s.sizes[s.classes[index]]++
	}
}

// root follows a declaration to the first member of its class. Every step
// goes to a lower index, so it ends.
func (s *survey) root(index int) int {
	for s.classes[index] != index {
		index = s.classes[index]
	}
	return index
}

// origin says which copied text a declaration belongs to: the outermost
// enclosing declaration that has copies of its own, and the path from there.
// Two declarations with one origin are copies only because their enclosing
// declarations are.
type origin struct {
	class int
	path  string
}

func (s *survey) originOf(index int) origin {
	// A declaration no copied declaration encloses is its own origin. Its
	// index is negated so it cannot equal a class.
	found := origin{class: noParent - index}
	steps := ""
	for at := index; s.declarations[at].parent != noParent; {
		steps = " / " + s.declarations[at].below + steps
		at = s.declarations[at].parent
		if class := s.classes[at]; s.sizes[class] > 1 {
			found = origin{class: class, path: steps}
		}
	}
	return found
}

// duplicates answers one finding for each class whose copies are not explained
// by a copy that encloses them.
func (s *survey) duplicates() []Finding {
	members := make(map[int][]int)
	for index, class := range s.classes {
		if s.sizes[class] > 1 {
			members[class] = append(members[class], index)
		}
	}
	var findings []Finding
	for class := range s.classes {
		seen := make(map[origin]bool)
		var copies []declaration
		for _, index := range members[class] {
			from := s.originOf(index)
			if seen[from] {
				continue
			}
			seen[from] = true
			copies = append(copies, s.declarations[index])
		}
		if len(copies) < 2 {
			continue
		}
		findings = append(findings, s.duplicate(copies))
	}
	return findings
}

func (s *survey) duplicate(copies []declaration) Finding {
	var tb textbuf.Buffer
	first := copies[0]
	finding := Finding{
		Kind: KindDuplicate,
		Err: opererr.New(
			tb.Str("the same ").Str(first.statement.Keyword).Byte(' ').Str(first.statement.Argument).
				Str(" is declared ").Int(int64(len(copies))).Str(" times").String(),
			"A change to one copy leaves the others as they were, and nothing says which one is right.",
			s.remedy(copies)),
	}
	for _, one := range copies {
		finding.Declarations = append(finding.Declarations, one.place())
	}
	return finding
}

// remedy names the shared definition to use when one of the copies is one, and
// says which kind to write when none is.
func (s *survey) remedy(copies []declaration) string {
	for _, one := range copies {
		holder, shared := s.definition(one)
		if !shared {
			continue
		}
		name := holder.statement.Keyword + " " + holder.owner.qualify(holder.statement.Argument)
		if holder.statement.Keyword == keywordTypedef {
			return "Give the other declarations the " + name + " as their type."
		}
		return "Replace the other declarations with a uses of the " + name + "."
	}
	switch copies[0].statement.Keyword {
	case keywordTypedef, keywordGrouping:
		return "Keep one definition, and name it with its module prefix in the other places."
	case keywordType:
		return "Move the enumeration to one typedef, and use that type in each place."
	}
	return "Move the declaration to one grouping, and write a uses of it in each place."
}

// definition answers the typedef or grouping that holds the declaration and
// nothing else but prose, which another module can use in the copy's place.
func (s *survey) definition(one declaration) (declaration, bool) {
	if one.parent == noParent {
		return declaration{}, false
	}
	holder := s.declarations[one.parent]
	switch holder.statement.Keyword {
	case keywordTypedef, keywordGrouping:
		return holder, slices.Equal(holder.owner.substance(holder.statement), []*goyang.Statement{one.statement})
	}
	return declaration{}, false
}

// aliases answers one finding for each typedef that gives another typedef a
// second name and adds nothing but prose.
func (s *survey) aliases() ([]Finding, error) {
	typedefs := make(map[string]declaration)
	for _, one := range s.declarations {
		if one.statement.Keyword == keywordTypedef {
			typedefs[one.owner.qualify(one.statement.Argument)] = one
		}
	}
	var findings []Finding
	for _, one := range s.declarations {
		target, alias := aliasTarget(one)
		if !alias {
			continue
		}
		original, declared := typedefs[target]
		if !declared {
			return nil, opererr.New("The typedef at "+one.statement.Location()+" uses the type "+target+", which no shipped module declares",
				"The check cannot name what the typedef repeats. Correct the type or its import, then run the check again.",
				checkCommand)
		}
		findings = append(findings, Finding{
			Kind:         KindAlias,
			Declarations: []Place{one.place(), original.place()},
			Err: opererr.New("the typedef "+one.statement.Argument+" only renames the typedef "+target,
				"A second name for one type reads as a second type, and a reader must open both to learn they are the same.",
				"Use the type "+target+" where the renamed typedef is used, and remove the renamed one."),
		})
	}
	return findings, nil
}

// aliasTarget answers the typedef that one renames, by its qualified name, and
// false when one is anything but a second name for a typedef.
func aliasTarget(one declaration) (string, bool) {
	if one.statement.Keyword != keywordTypedef {
		return "", false
	}
	substance := one.owner.substance(one.statement)
	if len(substance) != 1 {
		return "", false
	}
	base := substance[0]
	if base.Keyword != keywordType {
		return "", false
	}
	if len(base.SubStatements()) != 0 {
		return "", false
	}
	target := one.owner.argument(base)
	return target, !isBuiltinType(target)
}

// Check compares the shipped modules under root and answers every finding the
// exceptions do not excuse, then every exception that does no work.
func Check(root string, exceptions []exception) (Report, error) {
	modules, err := readModules(root)
	if err != nil {
		return Report{}, err
	}
	s := newSurvey(modules)
	aliases, err := s.aliases()
	if err != nil {
		return Report{}, err
	}
	findings, err := excuse(append(s.duplicates(), aliases...), exceptions)
	if err != nil {
		return Report{}, err
	}
	return Report{Modules: len(modules), Findings: findings}, nil
}
