// Design: docs/contributing/gh-pages.md -- the fleet interface demonstration: a le without the fleet interface
// Related: render_absent.go -- render in a le built without the fleet interface, which answers this refusal

package sitefleetdemo

import (
	"path/filepath"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/core/opererr"
	repofeaturetags "github.com/ze-software/ze/internal/le/repo/featuretags"
)

// fleetGate is one row of feature-gates.txt a le that records the
// demonstration is built with: the tag, and the package the tag gates.
type fleetGate struct {
	tag         string
	packagePath string
}

// fleetGates holds the feature-gates.txt row the fleet demonstration needs. It
// is a copy of that row, kept so a refusal can name the line to restore when
// the manifest lost it; TestFleetDemoGatesAreRowsOfTheManifest holds it to the
// checkout's manifest. The demonstration imports internal/component/web/fleetui
// directly under //go:build ze_web, because ze_fleet_ui is outside
// feature-gates.txt.
var fleetGates = []fleetGate{
	{tag: "ze_web", packagePath: "internal/component/web"},
}

// absentProblem is the first line of every refusal of a le built without the
// fleet interface.
const absentProblem = "This le was built without the fleet interface, so it has no fleet pages to record"

// absentRefusal answers why a le of the checkout at repository was built
// without the web package (ze_web), and the command that gives it one. The
// launcher (./le) builds le with every tag feature-gates.txt declares, so the
// answer turns on the manifest: when it lacks the ze_web row, the fix restores
// the row; when it declares it, this le was built by hand, and the fix is to
// run the action through the launcher.
func absentRefusal(repository string) *opererr.Error {
	manifest := filepath.Join(repository, "feature-gates.txt")
	declared, err := repofeaturetags.DaemonTags(repository)
	if err != nil {
		return opererr.Wrap(err, absentProblem,
			"The launcher builds le with every tag "+manifest+" declares, and that manifest cannot be read.",
			"git -C "+shellQuote(repository)+" status -- feature-gates.txt")
	}
	for _, gate := range fleetGates {
		if !slices.Contains(declared, gate.tag) {
			return opererr.New(absentProblem,
				"The launcher builds le with every tag "+manifest+" declares, and it declares no "+gate.tag+" row, which links "+gate.packagePath+". Restore the row, then run ./le site fleet-demo render again.",
				"printf '%s\\n' '"+gate.tag+"  "+gate.packagePath+"' >> "+shellQuote(manifest))
		}
	}
	return opererr.New(absentProblem,
		"The demonstration records the fleet package's own handlers, which the ze_web tag links into le. "+manifest+
			" declares it, and the launcher builds le with every tag it declares, so this le was built by hand without it.",
		"cd "+shellQuote(repository)+" && ./le site fleet-demo render")
}

// shellQuote answers value as one shell word, so a fix command stays one
// command when the checkout's path holds a space or a quote: the value in
// single quotes, each single quote of it closed, escaped and reopened.
func shellQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", `'\''`) + "'"
}
