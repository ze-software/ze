// Design: docs/architecture/le-tooling.md -- which commands and settings a change touches
// Overview: surface.go -- the two trees compared, and what a Change holds
// Detail: packages_source.go -- what one Go file declares and names
// Detail: packages_registering.go -- which functions register a command
// Detail: packages_follow.go -- declarations that name a value that changed

package docsurface

import (
	"path"
	"slices"
	"strconv"
	"strings"
)

// productRoots are the directories Ze's shipped Go is built from. Vendored
// modules, examples and the suites under test/ are outside them.
var productRoots = []string{"cmd", "internal", "pkg"}

// differenceLinesMax bounds the text one side of a Difference shows.
const differenceLinesMax = 12

// comparePackages answers the Go packages whose command, pipe or flag
// declarations differ between the two sides, in name order. Two sides of a
// package are equal when they hold the same declarations as often, wherever in
// the package each stands. Nothing is parsed when no product Go file changed.
func comparePackages(t *trees) ([]Change, error) {
	var carried []string
	for _, name := range t.changed {
		if isProductGo(name) {
			carried = append(carried, name)
		}
	}
	if len(carried) == 0 {
		return nil, nil
	}
	module, err := modulePath(t)
	if err != nil {
		return nil, err
	}
	registering, err := readRegisteringFunctions(t, module)
	if err != nil {
		return nil, err
	}
	c := &packageComparison{
		trees:       t,
		registering: registering,
		later:       make(map[string]*goSource),
		unparsed:    make(map[string]bool),
		differences: make(map[string][]Difference),
	}
	for _, name := range carried {
		if err := c.readCarried(name); err != nil {
			return nil, err
		}
	}
	c.compareDeclarations()
	if err := c.follow(c.changedValues()); err != nil {
		return nil, err
	}
	return c.changes(), nil
}

// isProductGo says whether name is a Go file whose declarations reach an
// operator: not a test, not the test-support tree, and not le.
func isProductGo(name string) bool {
	if path.Ext(name) != ".go" {
		return false
	}
	if strings.HasSuffix(name, "_test.go") {
		return false
	}
	segments := strings.Split(name, "/")
	if !slices.Contains(productRoots, segments[0]) {
		return false
	}
	if slices.Contains(segments, "testdata") {
		return false
	}
	if strings.HasPrefix(name, "internal/test/") {
		return false
	}
	return !strings.HasPrefix(name, "internal/le/")
}

// packageComparison is one run of comparePackages.
type packageComparison struct {
	trees       *trees
	registering registeringFunctions
	// before and after are the carried files, in path order.
	before, after []*goSource
	// later caches each file parsed from the later tree, by path.
	later map[string]*goSource
	// unparsed holds each file reported because it does not parse.
	unparsed map[string]bool
	// differences is keyed by package directory.
	differences map[string][]Difference
}

// readCarried parses both sides of a changed file. When either does not parse,
// the file is reported and neither side is compared.
func (c *packageComparison) readCarried(name string) error {
	var parsed [2]*goSource
	for index, s := range []side{sideBefore, sideAfter} {
		text, present, err := c.trees.read(s, name)
		if err != nil {
			return err
		}
		if !present {
			continue
		}
		source, err := parseGoSource(name, text, c.registering)
		if err != nil {
			c.reportUnparsed(name, s, err)
			continue
		}
		parsed[index] = source
	}
	if c.unparsed[name] {
		return nil
	}
	if parsed[0] != nil {
		c.before = append(c.before, parsed[0])
	}
	if parsed[1] != nil {
		c.after = append(c.after, parsed[1])
		c.later[name] = parsed[1]
	}
	return nil
}

// reportUnparsed reports a file whose declarations on side s are unknown.
func (c *packageComparison) reportUnparsed(name string, s side, problem error) {
	c.unparsed[name] = true
	difference := Difference{Where: name}
	text := "does not parse: " + problem.Error()
	if s == sideBefore {
		difference.Before = text
	} else {
		difference.After = text
	}
	c.report(path.Dir(name), difference)
}

// report adds one difference to a package, once.
func (c *packageComparison) report(directory string, difference Difference) {
	if slices.Contains(c.differences[directory], difference) {
		return
	}
	c.differences[directory] = append(c.differences[directory], difference)
}

func (c *packageComparison) changes() []Change {
	changes := make([]Change, 0, len(c.differences))
	for directory, differences := range c.differences {
		slices.SortStableFunc(differences, func(a, b Difference) int {
			return strings.Compare(a.Where, b.Where)
		})
		changes = append(changes, Change{Kind: KindPackage, Name: directory, Differences: differences})
	}
	slices.SortFunc(changes, func(a, b Change) int { return strings.Compare(a.Name, b.Name) })
	return changes
}

// compareDeclarations reports each declaration one side of a package holds
// more often than the other.
func (c *packageComparison) compareDeclarations() {
	removed := declarationsByDirectory(c.before)
	added := declarationsByDirectory(c.after)
	for directory := range removed {
		removed[directory], added[directory] = withoutCommon(removed[directory], added[directory])
	}
	for directory := range added {
		for _, difference := range pairDeclarations(removed[directory], added[directory]) {
			c.report(directory, difference)
		}
	}
}

func declarationsByDirectory(sources []*goSource) map[string][]declaration {
	byDirectory := make(map[string][]declaration)
	for _, source := range sources {
		byDirectory[source.directory] = append(byDirectory[source.directory], source.declarations...)
	}
	return byDirectory
}

// withoutCommon removes from both sides each declaration they share. One held
// twice before and once after leaves one behind: a second command that gains a
// flag the first already has is a change.
func withoutCommon(before, after []declaration) (removed, added []declaration) {
	added = slices.Clone(after)
	for _, earlier := range before {
		index := slices.IndexFunc(added, func(later declaration) bool {
			return later.spelling == earlier.spelling
		})
		if index < 0 {
			removed = append(removed, earlier)
			continue
		}
		added = slices.Delete(added, index, index+1)
	}
	return removed, added
}

// declarationPairings are the keys that match a removed declaration with the
// added one that replaced it, the closest first.
var declarationPairings = []func(declaration) string{
	func(d declaration) string { return d.path + "\x00" + d.title() },
	func(d declaration) string { return d.path + "\x00" + d.group() },
	func(d declaration) string { return d.group() },
}

// pairDeclarations answers one difference for each declaration that changed,
// was removed or was added.
func pairDeclarations(removed, added []declaration) []Difference {
	var differences []Difference
	added = slices.Clone(added)
	for _, key := range declarationPairings {
		var unpaired []declaration
		for _, earlier := range removed {
			index := slices.IndexFunc(added, func(later declaration) bool { return key(later) == key(earlier) })
			if index < 0 {
				unpaired = append(unpaired, earlier)
				continue
			}
			later := added[index]
			before, after := shortened(earlier.text, later.text)
			differences = append(differences, Difference{Where: later.where(), Before: before, After: after})
			added = slices.Delete(added, index, index+1)
		}
		removed = unpaired
	}
	for _, earlier := range removed {
		before, _ := shortened(earlier.text, "")
		differences = append(differences, Difference{Where: earlier.where(), Before: before})
	}
	for _, later := range added {
		_, after := shortened("", later.text)
		differences = append(differences, Difference{Where: later.where(), After: after})
	}
	return differences
}

// shortened leaves out the lines both texts begin and end with, and bounds
// what is left. The first line of each answer is where the two part.
func shortened(before, after string) (shortBefore, shortAfter string) {
	earlier, later := textLines(before), textLines(after)
	for len(earlier) > 0 && len(later) > 0 {
		if earlier[0] != later[0] {
			break
		}
		earlier, later = earlier[1:], later[1:]
	}
	for len(earlier) > 0 && len(later) > 0 {
		if earlier[len(earlier)-1] != later[len(later)-1] {
			break
		}
		earlier, later = earlier[:len(earlier)-1], later[:len(later)-1]
	}
	return boundedLines(earlier), boundedLines(later)
}

// textLines answers the lines of text that hold something, without the indent.
func textLines(text string) []string {
	var lines []string
	for line := range strings.Lines(text) {
		if trimmed := strings.TrimSpace(line); trimmed != "" {
			lines = append(lines, trimmed)
		}
	}
	return lines
}

func boundedLines(lines []string) string {
	left := len(lines) - differenceLinesMax
	if left <= 0 {
		return strings.Join(lines, "\n")
	}
	return strings.Join(lines[:differenceLinesMax], "\n") + "\n... and " + strconv.Itoa(left) + " more lines"
}
