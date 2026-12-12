// Design: docs/architecture/cli/root-namespace-grammar.md -- the flag-register feeder
// Related: resolve.go -- the declaration shapes these fixtures write.
// Related: flags.go -- the registration walk that reads them.

package cligrammar

import (
	"maps"
	"testing"

	"github.com/ze-software/ze/internal/component/command/grammar"
)

// declarationShapeParser is the parser every shape fixture declares flags for:
// `fixture dump` reads --user and --depth, and --stray when the case asks for
// a flag no registration declares.
func declarationShapeParser(stray bool) string {
	extra := ""
	if stray {
		extra = "\tfs.Bool(\"stray\", false, \"declared by nothing\")\n"
	}
	return "package fixture\n\n" +
		"func dump(args []string) int {\n" +
		"\tfs := flag.NewFlagSet(\"fixture dump\", flag.ContinueOnError)\n" +
		"\tfs.String(\"user\", \"\", \"account\")\n" +
		"\tfs.Int(\"depth\", 0, \"how deep\")\n" + extra +
		"\treturn use(fs.Parse(args))\n" +
		"}\n"
}

// declarationShapes is one fixture per shape a RegisterCommandFlags call is
// written in across this tree, each declaring exactly --user and --depth for
// `fixture dump`. Every shape keeps the declaring names in files other than the
// registration, because a package's names are spread across its files.
var declarationShapes = []struct {
	name  string
	files map[string]string
}{
	{
		// register_inspection_flags.go: `fmtFlags = []registry.FlagSpec{...}`
		// in a var block, given to the call by name.
		name: "package variable slice",
		files: map[string]string{
			"internal/fixture/specs.go": "package fixture\n\n" +
				"var (\n" +
				"\tdumpFlags = []registry.FlagSpec{\n" +
				"\t\t{Name: \"--user\", Description: \"account\"},\n" +
				"\t\t{Name: \"--depth\", Description: \"how deep\"},\n" +
				"\t}\n" +
				")\n",
			"internal/fixture/register.go": "package fixture\n\n" +
				"func init() { registry.RegisterCommandFlags(\"fixture dump\", dumpFlags) }\n",
		},
	},
	{
		// register_inspection_flags.go: `inspectionAccountFlag`, one FlagSpec
		// held by a variable and named as an element of several slices.
		name: "element named by a package variable",
		files: map[string]string{
			"internal/fixture/specs.go": "package fixture\n\n" +
				"var userFlag = registry.FlagSpec{Name: flagUser, Description: \"account\"}\n",
			"internal/fixture/names.go": "package fixture\n\nconst flagUser = \"--user\"\n",
			"internal/fixture/register.go": "package fixture\n\n" +
				"func init() {\n" +
				"\tregistry.RegisterCommandFlags(\"fixture dump\", []registry.FlagSpec{\n" +
				"\t\tuserFlag,\n" +
				"\t\t{Name: \"--depth\", Description: \"how deep\"},\n" +
				"\t})\n" +
				"}\n",
		},
	},
	{
		// yang/cli/register_flags.go: `"--" + leafCompletionDepth`, and a
		// constant built from another constant.
		name: "name concatenated from constants",
		files: map[string]string{
			"internal/fixture/names.go": "package fixture\n\n" +
				"const (\n" +
				"\tdashes    = \"--\"\n" +
				"\tflagUser  = dashes + \"user\"\n" +
				"\tleafDepth = \"depth\"\n" +
				")\n",
			"internal/fixture/register.go": "package fixture\n\n" +
				"func init() {\n" +
				"\tregistry.RegisterCommandFlags(\"fixture dump\", []registry.FlagSpec{\n" +
				"\t\t{Name: flagUser, Description: \"account\"},\n" +
				"\t\t{Name: (\"--\" + leafDepth), Description: \"how deep\"},\n" +
				"\t})\n" +
				"}\n",
		},
	},
	{
		// bgp/cli/register.go: `"bgp "+bgpCmdDecode`, a path built from
		// constants outside any loop.
		name: "path concatenated from constants",
		files: map[string]string{
			"internal/fixture/names.go": "package fixture\n\n" +
				"const (\n" +
				"\trootName = \"fixture\"\n" +
				"\tsubDump  = \"dump\"\n" +
				")\n",
			"internal/fixture/register.go": "package fixture\n\n" +
				"func init() {\n" +
				"\tregistry.RegisterCommandFlags(rootName+\" \"+subDump, []registry.FlagSpec{\n" +
				"\t\t{Name: \"--user\", Description: \"account\"},\n" +
				"\t\t{Name: \"--depth\", Description: \"how deep\"},\n" +
				"\t})\n" +
				"}\n",
		},
	},
	{
		// yang/cli/register_flags.go: `"yang "+tool.name` with `tool.flags`,
		// one registration per row of a table of struct literals, the rows
		// written by position and by key.
		name: "path and slice from a range over a struct table",
		files: map[string]string{
			"internal/fixture/names.go": "package fixture\n\nconst subDump = \"dump\"\n",
			"internal/fixture/specs.go": "package fixture\n\n" +
				"var (\n" +
				"\tuserFlags  = []registry.FlagSpec{{Name: \"--user\", Description: \"account\"}}\n" +
				"\tdepthFlags = []registry.FlagSpec{{Name: \"--depth\", Description: \"how deep\"}}\n" +
				")\n",
			"internal/fixture/register.go": "package fixture\n\n" +
				"func init() {\n" +
				"\tfor _, tool := range []struct {\n" +
				"\t\tname  string\n" +
				"\t\tflags []registry.FlagSpec\n" +
				"\t}{\n" +
				"\t\t{subDump, userFlags},\n" +
				"\t\t{flags: depthFlags, name: subDump},\n" +
				"\t} {\n" +
				"\t\tregistry.RegisterCommandFlags(\"fixture \"+tool.name, tool.flags)\n" +
				"\t}\n" +
				"}\n",
		},
	},
	{
		// A range over a package variable holding a slice of path words.
		name: "path from a range over a package variable",
		files: map[string]string{
			"internal/fixture/names.go": "package fixture\n\nconst subDump = \"dump\"\n",
			"internal/fixture/specs.go": "package fixture\n\n" +
				"var words = []string{subDump}\n",
			"internal/fixture/register.go": "package fixture\n\n" +
				"func init() {\n" +
				"\tfor _, word := range words {\n" +
				"\t\tregistry.RegisterCommandFlags(\"fixture \"+word, []registry.FlagSpec{\n" +
				"\t\t\t{Name: \"--user\", Description: \"account\"},\n" +
				"\t\t\t{Name: \"--depth\", Description: \"how deep\"},\n" +
				"\t\t})\n" +
				"\t}\n" +
				"}\n",
		},
	},
	{
		// A slice assigned with `=` to a variable declared earlier in the
		// function that registers it.
		name: "function variable assigned with =",
		files: map[string]string{
			"internal/fixture/register.go": "package fixture\n\n" +
				"func init() {\n" +
				"\tvar flags []registry.FlagSpec\n" +
				"\tflags = []registry.FlagSpec{\n" +
				"\t\t{Name: \"--user\", Description: \"account\"},\n" +
				"\t\t{Name: \"--depth\", Description: \"how deep\"},\n" +
				"\t}\n" +
				"\tregistry.RegisterCommandFlags(\"fixture dump\", flags)\n" +
				"}\n",
		},
	},
}

// declarationShapeTree writes one shape's fixture, with the parser reading the
// stray flag when asked.
func declarationShapeTree(t *testing.T, shape map[string]string, stray bool) string {
	t.Helper()
	files := cleanFixture(t)
	files["cmd/ze/roots.go"] = "package main\n\n" +
		"func wire() {\n" +
		"\tregistry.MustRegisterRootHandler(\"env\", nil, meta)\n" +
		"\tregistry.MustRegisterRootHandler(\"fixture\", nil, meta)\n" +
		"}\n"
	files["internal/fixture/main.go"] = declarationShapeParser(stray)
	maps.Copy(files, shape)
	return writeTree(t, files)
}

// VALIDATES: each shape a RegisterCommandFlags call is written in (a package
// variable slice, a FlagSpec element held by a variable, a Name or a path
// concatenated from constants, a path and slice bound by a range over a table,
// a slice assigned with `=`) declares its flags to F4, and the scan reports
// nothing it could not read.
// PREVENTS: F4 reporting a flag the registry declares at runtime as
// undeclared. The scan read literals and function assignments only, so the
// thirteen flags config and yang declare through these shapes read as
// undeclared (2026-12-11).
func TestEachDeclarationShapeDeclaresItsFlags(t *testing.T) {
	for _, shape := range declarationShapes {
		t.Run(shape.name, func(t *testing.T) {
			result, err := Check(declarationShapeTree(t, shape.files, false), Floor{}, leProbeRoots())
			if err != nil {
				t.Fatalf("the gate failed over the fixture: %v", err)
			}
			if got := rulesFound(&result)[grammar.RuleFlagUndeclared]; got != 0 {
				t.Errorf("F4 findings = %d, want none for flags this shape declares:\n%s", got, result.Text())
			}
			if result.FlagSetsInScope != 1 {
				t.Errorf("flag sets in scope = %d, want the one fixture dump parser judged", result.FlagSetsInScope)
			}
			if result.FlagNamesUnresolved != 0 {
				t.Errorf("unresolved flag names = %d, want 0", result.FlagNamesUnresolved)
			}
			if result.FlagRegistrationsUnresolved != 0 {
				t.Errorf("unresolved registrations = %d, want 0", result.FlagRegistrationsUnresolved)
			}
		})
	}
}

// VALIDATES: under every declaration shape the scan now reads, a flag the
// parser reads and no registration declares is still one F4 finding, naming
// that flag and its command.
// PREVENTS: a resolver that declares too much. Reading a variable, a binding
// or a concatenation wrongly could put every parsed flag in the declared set,
// and F4 would pass a flag completion never offers.
func TestAnUndeclaredFlagIsStillReportedUnderEveryShape(t *testing.T) {
	for _, shape := range declarationShapes {
		t.Run(shape.name, func(t *testing.T) {
			result, err := Check(declarationShapeTree(t, shape.files, true), Floor{}, leProbeRoots())
			if err != nil {
				t.Fatalf("the gate failed over the fixture: %v", err)
			}
			if got := rulesFound(&result)[grammar.RuleFlagUndeclared]; got != 1 {
				t.Fatalf("F4 findings = %d, want only --stray:\n%s", got, result.Text())
			}
			for _, finding := range result.FlagFindings {
				if finding.Rule != grammar.RuleFlagUndeclared {
					continue
				}
				if finding.Command != "fixture dump" {
					t.Errorf("F4 command = %q, want fixture dump", finding.Command)
				}
				if finding.Flag != "--stray" {
					t.Errorf("F4 flag = %q, want --stray", finding.Flag)
				}
			}
		})
	}
}

// VALIDATES: a RegisterCommandFlags call whose path is decided at runtime is
// counted in flag-registrations-unresolved, and the flags it would have
// declared are reported by F4 rather than passed.
// PREVENTS: a registration dropped in silence. A path this scan cannot read
// was skipped with no count, so nothing said which declarations no feeder saw.
func TestARegistrationTheScanCannotReadIsCounted(t *testing.T) {
	shape := map[string]string{
		"internal/fixture/register.go": "package fixture\n\n" +
			"func init() {\n" +
			"\tregistry.RegisterCommandFlags(runtimePath(), []registry.FlagSpec{\n" +
			"\t\t{Name: \"--user\", Description: \"account\"},\n" +
			"\t\t{Name: \"--depth\", Description: \"how deep\"},\n" +
			"\t})\n" +
			"\tfor _, word := range runtimeWords() {\n" +
			"\t\tregistry.RegisterCommandFlags(\"fixture \"+word, nil)\n" +
			"\t}\n" +
			"}\n",
	}
	result, err := Check(declarationShapeTree(t, shape, false), Floor{}, leProbeRoots())
	if err != nil {
		t.Fatalf("the gate failed over the fixture: %v", err)
	}
	if result.FlagRegistrationsUnresolved != 2 {
		t.Errorf("unresolved registrations = %d, want the runtime path and the runtime range", result.FlagRegistrationsUnresolved)
	}
	if got := rulesFound(&result)[grammar.RuleFlagUndeclared]; got != 2 {
		t.Errorf("F4 findings = %d, want --user and --depth, which nothing the scan read declares:\n%s", got, result.Text())
	}
}
