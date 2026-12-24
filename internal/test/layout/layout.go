// Design: docs/architecture/testing/ci-format.md -- test suite layout constants shared between runners and le tooling.
//
// Package layout holds the directory and suffix declarations that both
// internal/test/cli and internal/le packages need, without pulling
// internal/test/cli (and its product plugin/all import) into dev tools.
package layout

import "slices"

// EditorSuiteDir is the directory under test/ the editor runner walks, and
// EditorTestSuffix is the suffix of the files it discovers there, recursively.
const (
	EditorSuiteDir   = "editor"
	EditorTestSuffix = ".et"
)

// PredecessorPrefix and PredecessorTestDir name the predecessor-compatibility
// directory walked by `le test exabgp`.
const (
	PredecessorPrefix  = "exabgp-"
	PredecessorTestDir = PredecessorPrefix + "compat"
)

// bgpCIRunnerDirs is the set of "le test bgp <sub>" subcommands. Each name is
// also the test/<name> directory that subcommand walks.
var bgpCIRunnerDirs = map[string]bool{
	"encode":    true,
	"plugin":    true,
	"decode":    true,
	"parse":     true,
	"reload":    true,
	"chaos":     true,
	"chaos-web": true,
}

// BgpRunnerDir reports whether `le test bgp <dir>` walks test/<dir>.
func BgpRunnerDir(dir string) bool {
	return bgpCIRunnerDirs[dir]
}

// BigRunnerCIDirs answers the test/<dir> subdirectories the big runners walk
// as subcommands rather than as suites of their own: the `le test bgp <sub>`
// directories and the predecessor directory `le test exabgp` walks.
func BigRunnerCIDirs() []string {
	names := make([]string, 0, len(bgpCIRunnerDirs)+1)
	for name := range bgpCIRunnerDirs {
		names = append(names, name)
	}
	names = append(names, PredecessorTestDir)
	slices.Sort(names)
	return names
}
