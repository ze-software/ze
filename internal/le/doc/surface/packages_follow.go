// Design: docs/architecture/le-tooling.md -- which commands and settings a change touches
// Overview: packages.go -- the comparison of the Go packages
// Related: packages_source.go -- the names a declaration and a value read

package docsurface

import (
	"go/ast"
	"maps"
	"path"
	"slices"
	"strconv"
	"strings"
)

// changedName is a package-level constant or variable whose value changed, or
// one whose value reads such a name.
type changedName struct {
	directory, packageName, name string
	// importPath is what another package imports to read the name.
	importPath string
	// origin is the value that changed where it is written.
	origin Difference
}

// valueKey names a constant or variable by the package that declares it.
type valueKey struct{ directory, name string }

// changedValues answers the constants and variables the carried files declare
// on both sides with different values, in name order. A name only one side
// declares changed no value: whatever reads it changed too.
func (c *packageComparison) changedValues() []changedName {
	before, after := valuesByName(c.before), valuesByName(c.after)
	packageNames := make(map[string]string)
	for _, source := range c.after {
		packageNames[source.directory] = source.packageName
	}
	keys := slices.SortedFunc(maps.Keys(after), func(a, b valueKey) int {
		if order := strings.Compare(a.directory, b.directory); order != 0 {
			return order
		}
		return strings.Compare(a.name, b.name)
	})
	var changed []changedName
	for _, key := range keys {
		earlier, held := before[key]
		if !held {
			continue
		}
		later := after[key]
		if slices.Equal(spellings(earlier), spellings(later)) {
			continue
		}
		origin := Difference{Where: later[0].path + ": " + key.name}
		origin.Before, origin.After = shortened(valueTexts(earlier), valueTexts(later))
		changed = append(changed, changedName{
			directory: key.directory, packageName: packageNames[key.directory], name: key.name,
			importPath: c.registering.module + "/" + key.directory, origin: origin,
		})
	}
	return changed
}

// valuesByName keeps each value of a name: files built for different systems
// may declare it once each.
func valuesByName(sources []*goSource) map[valueKey][]packageValue {
	values := make(map[valueKey][]packageValue)
	for _, source := range sources {
		for _, value := range source.values {
			key := valueKey{directory: source.directory, name: value.name}
			values[key] = append(values[key], value)
		}
	}
	return values
}

func spellings(values []packageValue) []string {
	spelled := make([]string, 0, len(values))
	for _, value := range values {
		spelled = append(spelled, value.spelling)
	}
	slices.Sort(spelled)
	return spelled
}

func valueTexts(values []packageValue) string {
	texts := make([]string, 0, len(values))
	for _, value := range values {
		texts = append(texts, value.text)
	}
	return strings.Join(texts, "\n")
}

// follow reports each declaration of the later tree that names a changed
// value, directly or through the values of other constants and variables. No
// file is read when nothing changed. Each name is followed once, so the
// constants and variables of the tree bound the walk.
func (c *packageComparison) follow(pending []changedName) error {
	seen := make(map[valueKey]bool)
	for _, changed := range pending {
		seen[valueKey{directory: changed.directory, name: changed.name}] = true
	}
	for len(pending) > 0 {
		changed := pending[0]
		pending = pending[1:]
		sources, err := c.sourcesNaming(changed)
		if err != nil {
			return err
		}
		for _, source := range sources {
			for _, declared := range source.declarations {
				if !source.reads(declared.names, changed) {
					continue
				}
				difference := changed.origin
				difference.Where = declared.where() + ", through " + changed.origin.Where
				c.report(source.directory, difference)
			}
			for _, value := range source.values {
				key := valueKey{directory: source.directory, name: value.name}
				if seen[key] {
					continue
				}
				if !source.reads(value.names, changed) {
					continue
				}
				seen[key] = true
				pending = append(pending, changedName{
					directory: source.directory, packageName: source.packageName, name: value.name,
					importPath: c.registering.module + "/" + source.directory, origin: changed.origin,
				})
			}
		}
	}
	return nil
}

// sourcesNaming answers the files of the later tree that may read a name: those
// of its package, and those that import it. A text search finds them first.
func (c *packageComparison) sourcesNaming(changed changedName) ([]*goSource, error) {
	found, err := c.trees.naming(sideAfter, changed.name, changed.directory)
	if err != nil {
		return nil, err
	}
	names := slices.DeleteFunc(found, func(name string) bool { return path.Dir(name) != changed.directory })
	if ast.IsExported(changed.name) && changed.packageName != "main" {
		imported := strconv.Quote(changed.importPath)
		for _, root := range productRoots {
			found, err := c.trees.naming(sideAfter, changed.name, root)
			if err != nil {
				return nil, err
			}
			for _, name := range found {
				if path.Dir(name) == changed.directory {
					continue
				}
				text, _, err := c.trees.read(sideAfter, name)
				if err != nil {
					return nil, err
				}
				if strings.Contains(text, imported) {
					names = append(names, name)
				}
			}
		}
	}
	var sources []*goSource
	for _, name := range names {
		if !isProductGo(name) {
			continue
		}
		source, parsed, err := c.laterSource(name)
		if err != nil {
			return nil, err
		}
		if parsed {
			sources = append(sources, source)
		}
	}
	return sources, nil
}

// laterSource parses one file of the later tree, once. A file that does not
// parse is reported as a changed declaration, because what it names is unknown.
func (c *packageComparison) laterSource(name string) (source *goSource, parsed bool, err error) {
	if known, cached := c.later[name]; cached {
		return known, true, nil
	}
	if c.unparsed[name] {
		return nil, false, nil
	}
	text, _, err := c.trees.read(sideAfter, name)
	if err != nil {
		return nil, false, err
	}
	source, problem := parseGoSource(name, text, c.registering)
	if problem != nil {
		c.reportUnparsed(name, sideAfter, problem)
		return nil, false, nil
	}
	c.later[name] = source
	return source, true, nil
}

// reads says whether names, collected in this file, hold the changed name.
func (s *goSource) reads(names nameUses, changed changedName) bool {
	if s.directory == changed.directory {
		return names.plain[changed.name]
	}
	local, imported := s.importedAs(changed.importPath, changed.packageName)
	if !imported {
		return false
	}
	if local == "." {
		return names.plain[changed.name]
	}
	return names.qualified[qualifiedName{qualifier: local, name: changed.name}]
}
