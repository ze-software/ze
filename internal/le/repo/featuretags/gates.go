// Design: ai/rules/principles.md -- feature-gates.txt is declared once and
// every surface derives from it
// Related: daemontags.go -- the tag list this row parse feeds
//
// gates.go holds the manifest PARSE. Everything else derives from Gates.
//
// Six surfaces each carried their own walk over this one file. The four
// generated tag lists, the daemon tag set, the change selector's package map,
// the plugin-imports generator, the tier gate, the staticcheck matrix. A copy
// that nothing compares is what lets one build carry a feature another does
// not.

package repofeaturetags

import (
	"errors"
	"os"
	pathpkg "path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/core/textbuf"
)

// Gate is one row of feature-gates.txt: a build tag, and the package that tag
// gates. A tag appears on as many rows as it has packages.
//
// Requires holds the parent gates a "<tag> requires <parent>" line declares
// for Tag, sorted. Every row of the tag carries the same list, so a reader
// holding any one row knows every tag that must also be set before the
// package can be linked. It is nil for an independent gate.
type Gate struct {
	Tag      string
	Package  string
	Requires []string
}

// requiresKeyword is the middle word of a dependency line:
// "<tag> requires <parent-tag>".
const requiresKeyword = "requires"

// dependency is one "<tag> requires <parent>" line, with the line number the
// refusals name.
type dependency struct {
	tag, parent string
	line        int
}

// packagePathPattern accepts a relative Go import path. The manifest's second
// column is a package inside this module, so it never carries a host name, a
// leading slash, or a dot segment.
var packagePathPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._~/-]*$`)

// Gates answers every row of the manifest under root, in the order the file
// declares them.
//
// A line the reader cannot understand is an ERROR rather than a skipped row.
// A skipped row leaves the package it names ungated in every consumer at once.
// The linker keeps it, the tier gate finds no violation for it, and the change
// selector never widens for it, all without one message.
//
// An EMPTY manifest is not an error here. The caller decides whether "no gate
// is declared" is permitted. It is normal for a tree that gates nothing. It is
// fatal for a build, which is why DaemonTags refuses it.
func Gates(root string) ([]Gate, error) {
	path := filepath.Join(root, manifestFile)

	raw, err := os.ReadFile(path) //nolint:gosec // a build tool reads the checkout it was pointed at
	if err != nil {
		return nil, err
	}
	return ParseGates(path, raw)
}

// ParseGates reads the same manifest grammar from retained source bytes. name
// identifies that source in diagnostics; it is never opened as a path.
//
// Two line shapes exist. "<tag> <package>" gates a package. "<tag> requires
// <parent>" declares that tag is a DEPENDENT gate: its packages are linked only
// when parent is set too. The dependency line is the only place the fact is
// stated, and ParseGates copies it onto every row of the tag (Gate.Requires).
func ParseGates(name string, raw []byte) ([]Gate, error) {
	var gates []Gate
	var dependencies []dependency
	for index, rawLine := range strings.Split(string(raw), "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}

		fields := strings.Fields(line)
		if len(fields) == 3 && fields[1] == requiresKeyword {
			dependencies = append(dependencies, dependency{tag: fields[0], parent: fields[2], line: index + 1})
			continue
		}
		if len(fields) != 2 {
			return nil, malformed(name, index+1, "want \"<tag> <package>\" or \"<tag> requires <parent-tag>\"")
		}
		// "requires" alone is a clean relative path, so a dependency line that
		// lost its parent would otherwise gate a package of that name.
		if fields[1] == requiresKeyword {
			return nil, malformed(name, index+1, "a dependency line names its parent: \"<tag> requires <parent-tag>\"")
		}
		if !validPackagePath(fields[1]) {
			return nil, malformed(name, index+1, "the package is not a clean relative import path")
		}

		gates = append(gates, Gate{Tag: fields[0], Package: fields[1]})
	}

	requires, err := resolveDependencies(name, gates, dependencies)
	if err != nil {
		return nil, err
	}
	for i := range gates {
		gates[i].Requires = requires[gates[i].Tag]
	}

	return gates, nil
}

// resolveDependencies answers each dependent tag's parent gates, sorted.
//
// A dependency line naming a tag no package row declares is refused, on either
// side: a dependency on a gate that gates nothing is a typo, and accepting it
// would put a tag into every dependent build line that no build list carries.
// A tag requiring itself and a repeated line are refused as well.
//
// A parent that is itself dependent is refused too. One level is what the
// readers apply: a build line ANDs the declared parents and nothing above
// them, so a chain would leave the grandparent out and fail open.
func resolveDependencies(name string, gates []Gate, dependencies []dependency) (map[string][]string, error) {
	declared := make(map[string]bool, len(gates))
	for _, gate := range gates {
		declared[gate.Tag] = true
	}

	requires := make(map[string][]string, len(dependencies))
	for _, one := range dependencies {
		if !declared[one.tag] {
			return nil, malformed(name, one.line, "the dependent tag gates no package on any line")
		}
		if !declared[one.parent] {
			return nil, malformed(name, one.line, "the required tag gates no package on any line")
		}
		if one.tag == one.parent {
			return nil, malformed(name, one.line, "a tag cannot require itself")
		}
		if slices.Contains(requires[one.tag], one.parent) {
			return nil, malformed(name, one.line, "this dependency is already declared")
		}
		requires[one.tag] = append(requires[one.tag], one.parent)
	}

	for _, one := range dependencies {
		if len(requires[one.parent]) > 0 {
			return nil, malformed(name, one.line, "the required tag is itself dependent; declare every parent on the dependent tag")
		}
	}
	for tag := range requires {
		slices.Sort(requires[tag])
	}

	return requires, nil
}

// RequiredGates answers each dependent tag's parent gates, read off the rows
// ParseGates produced. An independent tag has no entry.
func RequiredGates(gates []Gate) map[string][]string {
	requires := map[string][]string{}
	for _, gate := range gates {
		if len(gate.Requires) > 0 {
			requires[gate.Tag] = gate.Requires
		}
	}
	return requires
}

// malformed names the file, the line and what the line owes.
func malformed(path string, line int, want string) error {
	var tb textbuf.Buffer
	return errors.New(tb.Str(path).Byte(':').Int(int64(line)).Str(": ").Str(want).String())
}

// validPackagePath reports whether a manifest's second field is a clean
// relative Go import path.
func validPackagePath(packagePath string) bool {
	return packagePathPattern.MatchString(packagePath) &&
		pathpkg.Clean(packagePath) == packagePath &&
		!strings.Contains(packagePath, "//")
}
