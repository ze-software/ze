// Design: docs/contributing/feature-maturity.md -- the declaration a new plugin owes, and who owns a directory
// Related: change.go -- DeclarationsLeft, the declarations a commit leaves
// Related: ../commit/specsubsystem.go -- compares a spec's Subsystem with these owners

package feature

import (
	"path"
	"slices"
)

// OwnersOf answers the declarations that own directory, a root-relative path:
// those whose Components path is the longest one that holds it, else those
// with a path below it. Several declarations naming that one path are several
// owners, in the order given. A directory no declaration reaches has none, and
// an umbrella owns nothing, because it carries no Components.
func OwnersOf(declarations []Declaration, directory string) []*Declaration {
	var above, below []*Declaration
	nearest := 0
	for i := range declarations {
		declaration := &declarations[i]
		reach := 0
		holds := false
		for _, component := range declaration.Components {
			named := path.Clean(component)
			if holdsDirectory(named, directory) {
				reach = max(reach, len(named))
			}
			if pathWithin(named, directory) {
				holds = true
			}
		}
		if holds {
			below = append(below, declaration)
		}
		if reach == 0 {
			continue
		}
		if reach < nearest {
			continue
		}
		if reach > nearest {
			above = nil
			nearest = reach
		}
		above = append(above, declaration)
	}
	if len(above) != 0 {
		return above
	}
	return below
}

// holdsDirectory reports whether an entry naming the path named owns directory:
// it is that path or one above it. An entry that names one of registrantParents
// owns that directory alone, and no plugin or component below it, because it
// speaks of all of them and says nothing of one: features/plugins.md, a
// `daemon` declaration, names the directory of every BGP plugin.
func holdsDirectory(named, directory string) bool {
	if named == directory {
		return true
	}
	if slices.Contains(registrantParents, named) {
		return false
	}
	return pathWithin(directory, named)
}
