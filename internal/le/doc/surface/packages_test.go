// Design: docs/architecture/le-tooling.md -- which commands and settings a change touches
// Related: packages.go -- the Go half these fixtures drive

// VALIDATES: a changed command, pipe or flag declaration is found from two git
// trees, in every form Ze writes one, with its package and both texts.
// PREVENTS: a renamed command landing with nobody asked for its news, and
// prose, layout or a handler's own body being read as a changed command.
package docsurface

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const (
	showFile    = "internal/show/register.go"
	showPackage = "internal/show"
	namesFile   = "internal/show/names.go"
)

// goFixture is what every fixture tree holds: a module path and the two
// packages the registering functions are read from.
var goFixture = map[string]string{
	"go.mod": "module example.test/ze\n\ngo 1.27\n",
	"internal/component/command/command.go": `package command

type Alias struct{ Name, Description, Expansion string }

func MustRegisterLocal(path string, handler func() int)        {}
func RegisterAliases(commands []string, aliases ...Alias)      {}
func RegisterColumns(commands []string, columns ...string)     {}
func RegisterDefaultSelector(commands []string, key string)    {}
func RegisterPipeFilters(commands []string, filters ...string) {}
`,
	"internal/component/command/registry/registry.go": `package registry

type Meta struct{ ShortHelp, Description, Mode string }

func MustRegisterRootHandler(name string, handler func() int, meta Meta) {}
`,
}

// showSource answers a file of the fixture package that imports everything a
// declaration can need, with body after the imports.
func showSource(body string) string {
	return `package show

import (
	"flag"

	"example.test/ze/internal/component/command"
	cmdregistry "example.test/ze/internal/component/command/registry"
	"example.test/ze/pkg/plugin/sdk"
)

` + body
}

// packagesBetween commits the fixture with the files of before, then with
// those of after on top, and answers the Go half of the comparison. An empty
// text removes the file.
func packagesBetween(t *testing.T, before, after map[string]string) []Change {
	t.Helper()
	r := newYANGRepository(t)
	for name, text := range goFixture {
		r.write(name, text)
	}
	for name, text := range before {
		r.write(name, text)
	}
	earlier := r.commit()
	for name, text := range after {
		if text == "" {
			r.remove(name)
			continue
		}
		r.write(name, text)
	}
	compared, err := newTrees(r.root, earlier, r.commit())
	if err != nil {
		t.Fatal(err)
	}
	changes, err := comparePackages(compared)
	if err != nil {
		t.Fatal(err)
	}
	return changes
}

// editedShow answers the changes when the one file of the fixture package goes
// from one body to another.
func editedShow(t *testing.T, before, after string) []Change {
	t.Helper()
	return packagesBetween(t, map[string]string{showFile: showSource(before)}, map[string]string{showFile: showSource(after)})
}

// wantDifference refuses anything but one changed package, name, and answers
// the difference whose place holds where.
func wantDifference(t *testing.T, changes []Change, name, where string) Difference {
	t.Helper()
	if len(changes) != 1 {
		t.Fatalf("changes = %+v, want one, to %s", changes, name)
	}
	if changes[0].Kind != KindPackage {
		t.Fatalf("kind = %d, want a package", changes[0].Kind)
	}
	if changes[0].Name != name {
		t.Fatalf("name = %q, want %q", changes[0].Name, name)
	}
	for _, difference := range changes[0].Differences {
		if strings.Contains(difference.Where, where) {
			return difference
		}
	}
	t.Fatalf("differences = %+v, want one at %q", changes[0].Differences, where)
	return Difference{}
}

func wantNoChange(t *testing.T, changes []Change) {
	t.Helper()
	if len(changes) != 0 {
		t.Fatalf("changes = %+v, want none", changes)
	}
}

func TestDetectionReadsALoopOverATable(t *testing.T) {
	const packageTable = "var rows = []struct{ name string }{{\"ROW\"}}\n\n"
	const localTable = "\trows := []struct{ name string }{{\"ROW\"}}\n"
	registration := func(local string) string {
		return "func init() {\n" + local +
			"\tfor _, row := range rows {\n\t\tcommand.MustRegisterLocal(row.name, nil)\n\t}\n}\n"
	}
	flags := func(local string) string {
		return "func run(fs *flag.FlagSet) {\n" + local +
			"\tfor _, row := range rows {\n\t\tfs.Bool(row.name, false, \"usage\")\n\t}\n}\n"
	}
	for name, test := range map[string]struct{ body, where string }{
		"registration over a package table": {packageTable + registration(""), "init"},
		"registration over a local table":   {registration(localTable), "init"},
		"flag over a package table":         {packageTable + flags(""), "flag row.name in run"},
		"flag over a local table":           {flags(localTable), "flag row.name in run"},
	} {
		t.Run(name, func(t *testing.T) {
			changes := editedShow(t, strings.Replace(test.body, "ROW", "old", 1), strings.Replace(test.body, "ROW", "new", 1))
			difference := wantDifference(t, changes, showPackage, test.where)
			if !strings.Contains(difference.Before, "old") {
				t.Errorf("before = %q, want the old row", difference.Before)
			}
			if !strings.Contains(difference.After, "new") {
				t.Errorf("after = %q, want the new row", difference.After)
			}
		})
	}
}

func TestDetectionReadsAFlagInsideAFunctionLiteral(t *testing.T) {
	const body = `func init() {
	cfg.ExtraFlags = func(fs *flag.FlagSet) {
		fs.Bool("text", false, "usage")
	}
}
`
	changes := editedShow(t, body, strings.Replace(body, `"text"`, `"plain"`, 1))
	got := wantDifference(t, changes, showPackage, `flag "plain" in init`)
	want := Difference{
		Where: showFile + `: flag "plain" in init`, Before: `fs.Bool("text", false)`, After: `fs.Bool("plain", false)`,
	}
	if got != want {
		t.Errorf("difference = %+v, want %+v", got, want)
	}
}

func TestDetectionReadsEachFormOfDeclaration(t *testing.T) {
	for name, body := range map[string]string{
		"plugin command":       `func decls() []sdk.CommandDecl { return []sdk.CommandDecl{{Name: "OLD"}} }`,
		"plugin command alone": `var decl = sdk.CommandDecl{Name: "OLD"}`,
		"plugin pipe":          `var pipe = &sdk.PipeDecl{Command: "show x", Name: "OLD"}`,
		"compiled-in pipe":     `func init() { command.RegisterPipeFilters([]string{"show x"}, "OLD") }`,
		"alias":                `func init() { command.RegisterAliases([]string{"show x"}, command.Alias{Name: "OLD"}) }`,
		"default selector":     `func init() { command.RegisterDefaultSelector([]string{"show x"}, "OLD") }`,
		"local command":        `func init() { command.MustRegisterLocal("OLD", nil) }`,
		"root":                 `func init() { cmdregistry.MustRegisterRootHandler("OLD", nil, cmdregistry.Meta{}) }`,
		"flag":                 `func run(fs *flag.FlagSet) { fs.String("OLD", "", "usage") }`,
		"flag with a pointer":  `func run(fs *flag.FlagSet, to *string) { fs.StringVar(to, "OLD", "", "usage") }`,
		"flag with a callback": `func run(fs *flag.FlagSet) { fs.Func("OLD", "usage", nil) }`,
	} {
		t.Run(name, func(t *testing.T) {
			// The file is not register.go: a declaration counts wherever it is.
			const file = "internal/show/version.go"
			changes := packagesBetween(t,
				map[string]string{file: showSource(body + "\n")},
				map[string]string{file: showSource(strings.Replace(body, "OLD", "NEW", 1) + "\n")})
			difference := wantDifference(t, changes, showPackage, file)
			if !strings.Contains(difference.Before, "OLD") {
				t.Errorf("before = %q, want the old name", difference.Before)
			}
			if !strings.Contains(difference.After, "NEW") {
				t.Errorf("after = %q, want the new name", difference.After)
			}
		})
	}
}

// VALIDATES: the registering functions come from Ze's own two packages.
// PREVENTS: a moved or renamed package leaving the detection with a shorter
// list and no failure.
func TestDetectionReadsEveryRegisteringFunction(t *testing.T) {
	root := moduleRoot(t)
	compared, err := newTrees(root, "HEAD", "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	module, err := modulePath(compared)
	if err != nil {
		t.Fatal(err)
	}
	found, err := readRegisteringFunctions(compared, module)
	if err != nil {
		t.Fatal(err)
	}
	repository := yangRepository{t: t, root: root}
	for _, pkg := range found.packages {
		listed := repository.git("grep", "-hoE", "^func (Must)?Register[A-Za-z0-9_]*", "HEAD", "--",
			":(glob)"+pkg.directory+"/*.go", ":(exclude,glob)"+pkg.directory+"/*_test.go")
		want := strings.Fields(strings.ReplaceAll(listed, "func ", ""))
		slices.Sort(want)
		if got := slices.Sorted(maps.Keys(pkg.functions)); !slices.Equal(got, want) {
			t.Errorf("%s: functions = %v, want %v", pkg.directory, got, want)
		}
	}
}

// moduleRoot answers the checkout this test runs in.
func moduleRoot(t *testing.T) string {
	t.Helper()
	directory, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		if _, err := os.Stat(filepath.Join(directory, "go.mod")); err == nil {
			return directory
		}
		parent := filepath.Dir(directory)
		if parent == directory {
			t.Fatal("no go.mod above the test's directory")
		}
		directory = parent
	}
}

func TestDetectionRefusesATreeWhereNothingRegisters(t *testing.T) {
	r := newYANGRepository(t)
	r.write("go.mod", goFixture["go.mod"])
	r.write(showFile, "package show\n")
	before := r.commit()
	r.write(showFile, "package show\n\nvar shown = 1\n")
	compared, err := newTrees(r.root, before, r.commit())
	if err != nil {
		t.Fatal(err)
	}
	changes, err := comparePackages(compared)
	if err == nil {
		t.Fatalf("changes = %+v with no error, want a refusal", changes)
	}
	if !strings.Contains(err.Error(), "internal/component/command") {
		t.Errorf("error = %q, want the directories it read", err)
	}
}

// TestDetectionRefusesADirectoryThatRegistersNothing compares two trees where
// one of the two command packages declares no registering function.
//
// VALIDATES: each directory that yields none is an error that names it, while
// the other still yields some.
// PREVENTS: one of the two packages moving, and every command registered
// through it reading as unchanged.
func TestDetectionRefusesADirectoryThatRegistersNothing(t *testing.T) {
	for directory, file := range map[string]string{
		"internal/component/command":          "internal/component/command/command.go",
		"internal/component/command/registry": "internal/component/command/registry/registry.go",
	} {
		t.Run(directory, func(t *testing.T) {
			r := newYANGRepository(t)
			for name, text := range goFixture {
				if name != file {
					r.write(name, text)
				}
			}
			r.write(showFile, "package show\n")
			before := r.commit()
			r.write(showFile, "package show\n\nvar shown = 1\n")
			compared, err := newTrees(r.root, before, r.commit())
			if err != nil {
				t.Fatal(err)
			}
			changes, err := comparePackages(compared)
			if err == nil {
				t.Fatalf("changes = %+v with no error, want a refusal", changes)
			}
			if want := " was found in " + directory + ","; !strings.Contains(err.Error(), want) {
				t.Errorf("error = %q, want it to hold %q", err, want)
			}
		})
	}
}

func TestDetectionFollowsAVariable(t *testing.T) {
	for name, test := range map[string]struct{ value, use string }{
		"shared pipe":     {`shared = command.Alias{Name: "OLD"}`, `command.RegisterAliases([]string{"show x"}, shared)`},
		"column list":     {`shared = []string{"name", "OLD"}`, `command.RegisterColumns([]string{"show x"}, shared...)`},
		"list of strings": {`shared = []string{"show OLD"}`, `command.RegisterDefaultSelector(shared, "name")`},
	} {
		packageLevel := "var " + test.value + "\n\nfunc init() {\n\t" + test.use + "\n}\n"
		local := "func init() {\n\tvar " + test.value + "\n\t" + test.use + "\n}\n"
		for place, body := range map[string]string{"package": packageLevel, "local": local} {
			t.Run(name+", "+place, func(t *testing.T) {
				changes := editedShow(t, body, strings.Replace(body, "OLD", "NEW", 1))
				difference := wantDifference(t, changes, showPackage, ": init")
				if !strings.Contains(difference.After, "NEW") {
					t.Errorf("after = %q, want the new value", difference.After)
				}
			})
		}
	}
}

func TestDetectionFollowsALocalNameOfAFlag(t *testing.T) {
	const body = `func run(fs *flag.FlagSet) {
	name := "old"
	fs.Bool(name, false, "usage")
}
`
	changes := editedShow(t, body, strings.Replace(body, "old", "new", 1))
	wantDifference(t, changes, showPackage, "flag name in run")
}

func TestDetectionFollowsNamesInsideAValue(t *testing.T) {
	register := showSource("var columns = []string{\"name\", columnState}\n\n" +
		"func init() { command.RegisterColumns([]string{\"show x\"}, columns...) }\n")
	changes := packagesBetween(t,
		map[string]string{showFile: register, namesFile: "package show\n\nconst columnState = \"state\"\n"},
		map[string]string{namesFile: "package show\n\nconst columnState = \"status\"\n"})
	got := wantDifference(t, changes, showPackage, ": init")
	want := Difference{
		Where:  showFile + ": init, through " + namesFile + ": columnState",
		Before: `columnState = "state"`, After: `columnState = "status"`,
	}
	if got != want {
		t.Errorf("difference = %+v, want %+v", got, want)
	}
}

func TestDetectionEntersNoOtherFunction(t *testing.T) {
	const body = `func init() { command.RegisterColumns([]string{"show x"}, columns()...) }

func columns() []string { return []string{"OLD"} }
`
	wantNoChange(t, editedShow(t, body, strings.Replace(body, "OLD", "NEW", 1)))
}

func TestDetectionFollowsAChangedConstant(t *testing.T) {
	const wordsFile = "internal/words/words.go"
	inPackage := showSource("func init() { command.MustRegisterLocal(shown, nil) }\n")
	imported := func(line, use string) string {
		return "package show\n\nimport (\n\t\"example.test/ze/internal/component/command\"\n\t" + line +
			"\n)\n\nfunc init() { command.MustRegisterLocal(" + use + ", nil) }\n"
	}
	for name, test := range map[string]struct{ register, file, text string }{
		"another file":             {inPackage, namesFile, "package show\n\nconst shown = \"OLD\"\n"},
		"imported package":         {imported(`"example.test/ze/internal/words"`, "words.Shown"), wordsFile, "package words\n\nconst Shown = \"OLD\"\n"},
		"imported under an alias":  {imported(`w "example.test/ze/internal/words"`, "w.Shown"), wordsFile, "package words\n\nconst Shown = \"OLD\"\n"},
		"package of another name":  {imported(`"example.test/ze/internal/words"`, "vocabulary.Shown"), wordsFile, "package vocabulary\n\nconst Shown = \"OLD\"\n"},
		"imported with a bare dot": {imported(`. "example.test/ze/internal/words"`, "Shown"), wordsFile, "package words\n\nconst Shown = \"OLD\"\n"},
	} {
		t.Run(name, func(t *testing.T) {
			changes := packagesBetween(t,
				map[string]string{showFile: test.register, test.file: test.text},
				map[string]string{test.file: strings.Replace(test.text, "OLD", "NEW", 1)})
			difference := wantDifference(t, changes, showPackage, showFile+": init, through "+test.file)
			if !strings.Contains(difference.After, "NEW") {
				t.Errorf("after = %q, want the new value", difference.After)
			}
		})
	}
}

func TestDetectionReadsAConstantMovedByIota(t *testing.T) {
	register := showSource("func init() { command.RegisterDefaultSelector(nil, choices[second]) }\n")
	changes := packagesBetween(t,
		map[string]string{showFile: register, namesFile: "package show\n\nconst (\n\tfirst = iota\n\tsecond\n)\n"},
		map[string]string{namesFile: "package show\n\nconst (\n\tfirst = iota\n\tinserted\n\tsecond\n)\n"})
	wantDifference(t, changes, showPackage, "through "+namesFile+": second")
}

func TestDetectionIgnoresProseAndSpelling(t *testing.T) {
	const registration = `func init() { command.MustRegisterLocal("show x", show) }
`
	for name, test := range map[string]struct{ before, after map[string]string }{
		"description of a declaration": {
			map[string]string{showFile: showSource(`var pipe = sdk.PipeDecl{Name: "x", Description: "Old."}` + "\n")},
			map[string]string{showFile: showSource(`var pipe = sdk.PipeDecl{Name: "x", Description: "New."}` + "\n")},
		},
		"help of a root": {
			map[string]string{showFile: showSource(`func init() { cmdregistry.MustRegisterRootHandler("x", nil, cmdregistry.Meta{ShortHelp: "Old."}) }` + "\n")},
			map[string]string{showFile: showSource(`func init() { cmdregistry.MustRegisterRootHandler("x", nil, cmdregistry.Meta{ShortHelp: "New."}) }` + "\n")},
		},
		"description held by a constant": {
			map[string]string{showFile: showSource("const text = \"Old.\"\n\nvar pipe = sdk.PipeDecl{Name: \"x\", Description: text}\n")},
			map[string]string{showFile: showSource("const text = \"New.\"\n\nvar pipe = sdk.PipeDecl{Name: \"x\", Description: text}\n")},
		},
		"usage of a flag": {
			map[string]string{showFile: showSource(`func run(fs *flag.FlagSet) { fs.Bool("x", false, "old") }` + "\n")},
			map[string]string{showFile: showSource(`func run(fs *flag.FlagSet) { fs.Bool("x", false, "new") }` + "\n")},
		},
		"handler in a function of its own": {
			map[string]string{showFile: showSource(registration + "\nfunc show() int { return 0 }\n")},
			map[string]string{showFile: showSource(registration + "\nfunc show() int { return 1 }\n")},
		},
		"function moved to another file": {
			map[string]string{showFile: showSource(registration)},
			map[string]string{showFile: "", "internal/show/moved.go": showSource(registration)},
		},
		"layout, comment and quoting": {
			map[string]string{showFile: showSource("var pipe = sdk.PipeDecl{Name: \"x\", Expansion: \"table\"}\n")},
			map[string]string{showFile: showSource("// pipe is new here.\nvar pipe = sdk.PipeDecl{\n\tName: `x`, // the word\n\tExpansion: \"table\",\n}\n")},
		},
	} {
		t.Run(name, func(t *testing.T) {
			wantNoChange(t, packagesBetween(t, test.before, test.after))
		})
	}
}

func TestDetectionCountsAFlagASecondCommandGains(t *testing.T) {
	const first = "func first(fs *flag.FlagSet) { fs.Bool(\"json\", false, \"usage\") }\n\n"
	changes := editedShow(t,
		first+"func second(fs *flag.FlagSet) {}\n",
		first+"func second(fs *flag.FlagSet) { fs.Bool(\"json\", false, \"usage\") }\n")
	wantDifference(t, changes, showPackage, `flag "json" in`)
}

func TestDetectionReadsThePackageLocalForm(t *testing.T) {
	const file = "internal/component/command/register_local.go"
	const text = "package command\n\nfunc init() { RegisterColumns([]string{\"OLD\"}) }\n"
	changes := packagesBetween(t, map[string]string{file: text},
		map[string]string{file: strings.Replace(text, "OLD", "NEW", 1)})
	wantDifference(t, changes, "internal/component/command", file+": init")
}

func TestDetectionReportsAFileThatDoesNotParse(t *testing.T) {
	changes := packagesBetween(t, map[string]string{showFile: "package show\n"},
		map[string]string{showFile: "package show\n\nfunc {\n"})
	difference := wantDifference(t, changes, showPackage, showFile)
	if !strings.Contains(difference.After, "does not parse") {
		t.Errorf("after = %q, want it to say the file does not parse", difference.After)
	}
}

func TestDetectionLeavesOutTestsAndTooling(t *testing.T) {
	const text = "package p\n\nimport \"example.test/ze/internal/component/command\"\n\nfunc init() { command.MustRegisterLocal(\"OLD\", nil) }\n"
	before, after := make(map[string]string), make(map[string]string)
	for _, name := range []string{
		"internal/show/show_test.go", "internal/test/tool/tool.go", "internal/le/tool/tool.go",
		"internal/show/testdata/sample.go", "vendor/example.test/other/other.go",
	} {
		before[name], after[name] = text, strings.Replace(text, "OLD", "NEW", 1)
	}
	wantNoChange(t, packagesBetween(t, before, after))
}

// VALIDATES: files the change does not carry are read only after a constant
// or a variable changed value. The unreadable neighbor is the witness: it is
// reported as soon as it is parsed.
func TestDetectionReadsANeighborOnlyAfterAValueChanged(t *testing.T) {
	const neighbor = "internal/show/broken.go"
	before := map[string]string{
		neighbor:  "package show\n\nfunc { shown }\n",
		namesFile: "package show\n\nconst shown = \"OLD\"\n\nfunc unrelated() int { return 0 }\n",
	}
	t.Run("a function changed", func(t *testing.T) {
		wantNoChange(t, packagesBetween(t, before,
			map[string]string{namesFile: strings.Replace(before[namesFile], "return 0", "return 1", 1)}))
	})
	t.Run("a constant changed", func(t *testing.T) {
		changes := packagesBetween(t, before,
			map[string]string{namesFile: strings.Replace(before[namesFile], "OLD", "NEW", 1)})
		wantDifference(t, changes, showPackage, neighbor)
	})
}

// VALIDATES: a change with no product Go parses nothing. The tree holds no
// go.mod and no registering package, and each would refuse if it were read.
func TestDetectionParsesNoGoTheChangeDoesNotCarry(t *testing.T) {
	r := newYANGRepository(t)
	r.write("README.md", "one\n")
	before := r.commit()
	r.write("README.md", "two\n")
	compared, err := newTrees(r.root, before, r.commit())
	if err != nil {
		t.Fatal(err)
	}
	changes, err := comparePackages(compared)
	if err != nil {
		t.Fatal(err)
	}
	wantNoChange(t, changes)
}

func TestCompareAnswersAChangedCommand(t *testing.T) {
	r := newYANGRepository(t)
	for name, text := range goFixture {
		r.write(name, text)
	}
	r.write(showFile, showSource("func init() { command.MustRegisterLocal(\"show x\", nil) }\n"))
	before := r.commit()
	r.write(showFile, showSource("func init() { command.MustRegisterLocal(\"show y\", nil) }\n"))
	changes, err := Compare(r.root, before, r.commit())
	if err != nil {
		t.Fatal(err)
	}
	wantDifference(t, changes, showPackage, showFile+": init")
}
