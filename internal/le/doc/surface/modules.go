// Design: docs/architecture/le-tooling.md -- which commands and settings a change touches
// Overview: surface.go -- the two git trees, and the answer both halves give
//
// modules.go finds the settings a change touches. It compares the parsed
// statements of each shipped YANG module that differs between the two trees.

package docsurface

import (
	"maps"
	"path"
	"slices"
	"strings"
	"unicode/utf8"

	yangduplicates "github.com/ze-software/ze/internal/le/yang/duplicates"
	yangglue "github.com/ze-software/ze/internal/le/yang/glue"
)

// statementStep joins the steps of a statement path.
const statementStep = " / "

// shownBytesMax bounds one side of a Difference, and one step of its path.
const shownBytesMax = 120

// cutMark stands for text left out of a Difference.
const cutMark = "..."

// sourceState says what one side holds at the path of a YANG file.
type sourceState uint8

const (
	// The zero value names no state, so an unset one is never read as absent.
	_ sourceState = iota
	// sourceAbsent is a path that side does not hold.
	sourceAbsent
	// sourceParsed is a file whose modules can be compared.
	sourceParsed
	// sourceUnusable is a file that declares nothing that can be compared.
	sourceUnusable
)

// moduleSource is one YANG file on one side.
type moduleSource struct {
	state sourceState
	// modules is what a parsed file declares, one or more.
	modules []yangduplicates.Statement
	// fault says why a file is unusable.
	fault string
}

// moduleUnits holds the modules and submodules of one side by their head.
type moduleUnits map[string][]yangduplicates.Statement

// compareModules answers each shipped module whose statements differ, in name
// order. A module is known by its name and not by its path, so one that moved
// between two shipped directories did not change, and one that left them did.
// It parses the shipped modules that differ and nothing else.
func compareModules(t *trees) ([]Change, error) {
	found := make(map[string][]Difference)
	before, after := make(moduleUnits), make(moduleUnits)
	for _, name := range t.changed {
		if !yangglue.IsDaemonModule(name) {
			continue
		}
		earlier, err := readModuleSource(t, sideBefore, name)
		if err != nil {
			return nil, err
		}
		later, err := readModuleSource(t, sideAfter, name)
		if err != nil {
			return nil, err
		}
		if slices.Contains([]sourceState{earlier.state, later.state}, sourceUnusable) {
			// One side cannot be compared, so the file counts as changed.
			module := moduleNameOf(name, later, earlier)
			found[module] = append(found[module],
				Difference{Where: name, Before: earlier.shown(), After: later.shown()})
			continue
		}
		before.record(earlier.modules)
		after.record(later.modules)
	}
	for _, head := range headsOf(before, after) {
		compareUnits(before[head], after[head], found)
	}

	var changes []Change
	for _, module := range slices.Sorted(maps.Keys(found)) {
		changes = append(changes, Change{Kind: KindModule, Name: module, Differences: found[module]})
	}
	return changes, nil
}

// record files each module under its keyword and name, so a submodule is
// compared with itself and never with the module it belongs to.
func (u moduleUnits) record(modules []yangduplicates.Statement) {
	for _, module := range modules {
		u[module.Head()] = append(u[module.Head()], module)
	}
}

func headsOf(before, after moduleUnits) []string {
	heads := slices.AppendSeq(slices.Collect(maps.Keys(before)), maps.Keys(after))
	slices.Sort(heads)
	return slices.Compact(heads)
}

// compareUnits adds to found what differs between the declarations of one
// module. A side holds several when several files each hold a revision of it,
// and those are compared in path order.
func compareUnits(before, after []yangduplicates.Statement, found map[string][]Difference) {
	shared := min(len(before), len(after))
	for index, later := range after[:shared] {
		differences := statementDifferences(later.Head(), before[index], later)
		if len(differences) > 0 {
			found[later.Module()] = append(found[later.Module()], differences...)
		}
	}
	for _, removed := range before[shared:] {
		found[removed.Module()] = append(found[removed.Module()],
			Difference{Where: removed.Head(), Before: cut(shown(removed), 0)})
	}
	for _, added := range after[shared:] {
		found[added.Module()] = append(found[added.Module()],
			Difference{Where: added.Head(), After: cut(shown(added), 0)})
	}
}

func readModuleSource(t *trees, s side, name string) (moduleSource, error) {
	text, present, err := t.read(s, name)
	if err != nil {
		return moduleSource{}, err
	}
	// refuse-by-default: guards compareModules -- sourceAbsent names the miss, and a module one side lacks reads as changed.
	if !present {
		return moduleSource{state: sourceAbsent}, nil
	}
	modules, err := yangduplicates.Parse(text, name, isProseOrSpelling)
	// refuse-by-default: guards compareModules -- sourceUnusable carries the parse failure, and its file reads as changed.
	if err != nil {
		first, _, _ := strings.Cut(err.Error(), "\n")
		return moduleSource{state: sourceUnusable, fault: "does not parse: " + first}, nil
	}
	if len(modules) == 0 {
		return moduleSource{state: sourceUnusable, fault: "declares no module"}, nil
	}
	return moduleSource{state: sourceParsed, modules: modules}, nil
}

// shown answers what the file holds, and nothing for a file that side lacks.
func (s moduleSource) shown() string {
	if s.state == sourceUnusable {
		return cut(s.fault, 0)
	}
	heads := make([]string, 0, len(s.modules))
	for _, module := range s.modules {
		heads = append(heads, module.Head())
	}
	return cut(strings.Join(heads, "; "), 0)
}

// moduleNameOf names the module of a file one side of which cannot be
// compared: by what the other side declares, and otherwise by the file name,
// which holds the module name and perhaps its revision after an @.
func moduleNameOf(name string, sources ...moduleSource) string {
	for _, source := range sources {
		if len(source.modules) > 0 {
			return source.modules[0].Module()
		}
	}
	module, _, _ := strings.Cut(strings.TrimSuffix(path.Base(name), ".yang"), "@")
	return module
}

// isProseOrSpelling reports whether a statement says nothing an operator's
// configuration depends on: text for a reader, a revision note, or the prefix a
// module chose, which the canonical form already resolves where it is used.
func isProseOrSpelling(keyword string) bool {
	switch keyword {
	case "description", "reference", "contact", "organization", "revision", "prefix", "ze-extensions:help":
		return true
	}
	return false
}

// statementDifferences answers where two statements with one head disagree,
// and nothing when they mean the same. where is the path of both. The recursion
// follows a source file of the checkout, never input from a peer.
func statementDifferences(where string, before, after yangduplicates.Statement) []Difference {
	if before.Text() == after.Text() {
		return nil
	}
	earlier, later := before.Substatements(), after.Substatements()
	removed, added := without(earlier, later), without(later, earlier)
	if len(removed)+len(added) == 0 {
		return []Difference{orderDifference(where, earlier, later)}
	}

	var found []Difference
	var gone []yangduplicates.Statement
	for _, one := range removed {
		head := one.Head()
		index := slices.IndexFunc(added, func(other yangduplicates.Statement) bool { return other.Head() == head })
		if index < 0 {
			gone = append(gone, one)
			continue
		}
		found = append(found, statementDifferences(where+statementStep+cut(head, 0), one, added[index])...)
		added = slices.Delete(added, index, index+1)
	}
	for _, one := range gone {
		difference := Difference{Where: where, Before: cut(shown(one), 0)}
		if other, replaced := replacement(one, gone, added); replaced {
			difference.Before, difference.After = cutBoth(shown(one), shown(other))
		}
		found = append(found, difference)
	}
	for _, one := range added {
		if _, replaces := replacement(one, added, gone); !replaces {
			found = append(found, Difference{Where: where, After: cut(shown(one), 0)})
		}
	}
	return found
}

// without answers the statements whose text others does not hold, each text of
// others accounting for one statement.
func without(statements, others []yangduplicates.Statement) []yangduplicates.Statement {
	matched := make(map[string]int, len(others))
	for _, other := range others {
		matched[other.Text()]++
	}
	var rest []yangduplicates.Statement
	for _, one := range statements {
		text := one.Text()
		if matched[text] > 0 {
			matched[text]--
			continue
		}
		rest = append(rest, one)
	}
	return rest
}

// replacement answers the statement of others that stands in one's place: each
// side holds a single statement of that keyword, such as a default that changed
// its value or a leaf that changed its name.
func replacement(one yangduplicates.Statement, own, others []yangduplicates.Statement) (yangduplicates.Statement, bool) {
	if len(withKeyword(own, one.Keyword())) != 1 {
		return yangduplicates.Statement{}, false
	}
	candidates := withKeyword(others, one.Keyword())
	if len(candidates) != 1 {
		return yangduplicates.Statement{}, false
	}
	return candidates[0], true
}

func withKeyword(statements []yangduplicates.Statement, keyword string) []yangduplicates.Statement {
	var held []yangduplicates.Statement
	for _, one := range statements {
		if one.Keyword() == keyword {
			held = append(held, one)
		}
	}
	return held
}

// orderDifference names the first place where two statements that hold the same
// substatements hold them in another order. MUST be called with such a pair.
func orderDifference(where string, before, after []yangduplicates.Statement) Difference {
	for index, later := range after {
		if before[index].Text() == later.Text() {
			continue
		}
		difference := Difference{Where: where + statementStep + "order"}
		difference.Before, difference.After = cutBoth(shown(before[index]), shown(later))
		return difference
	}
	panic("BUG: docsurface: two statements that differ hold the same substatements in the same order")
}

// shown answers a statement as a reader writes one. It is for a message and is
// never compared. The recursion follows a source file of the checkout.
func shown(statement yangduplicates.Statement) string {
	substatements := statement.Substatements()
	if len(substatements) == 0 {
		return statement.Head()
	}
	parts := make([]string, 0, len(substatements))
	for _, one := range substatements {
		parts = append(parts, shown(one))
	}
	return statement.Head() + " { " + strings.Join(parts, "; ") + " }"
}

// cutBoth cuts two texts that differ to the bound, and keeps what differs in
// view when both begin with the same long text.
func cutBoth(before, after string) (earlier, later string) {
	if max(len(before), len(after)) <= shownBytesMax {
		return before, after
	}
	shared := 0
	for shared < min(len(before), len(after)) && before[shared] == after[shared] {
		shared++
	}
	from := 0
	if shared > shownBytesMax/2 {
		from = shared - shownBytesMax/4
	}
	return cut(before, from), cut(after, from)
}

// cut answers at most shownBytesMax bytes of text from the byte from, moved to
// the start of a character, and marks each end where text was left out.
func cut(text string, from int) string {
	for from > 0 && !utf8.RuneStart(text[from]) {
		from--
	}
	kept, end := text[from:], ""
	if len(kept) > shownBytesMax {
		bound := shownBytesMax
		for !utf8.RuneStart(kept[bound]) {
			bound--
		}
		kept, end = kept[:bound], cutMark
	}
	if from > 0 {
		kept = cutMark + kept
	}
	return kept + end
}
