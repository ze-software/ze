// Related: change.go -- the change-set check these cases drive
// Related: check_test.go -- fixtureTree, the walked RFC the accepted entry names
//
// VALIDATES: `./le feature check` over a commit refuses a plugin or component
// directory that registers for the first time with no declaration naming it, a
// declaration that stops parsing, and an added `RFCs` entry nothing accounts
// for; it admits what the parent already held, and it answers an error, never
// an acceptance, when it cannot read an input.
// PREVENTS: a new plugin, or an RFC, that no tile of the website mentions, and
// a commit refused for debt it did not add.

package feature

import (
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/le/commit/changecheck"
	lepath "github.com/ze-software/ze/internal/le/le/path"
	"github.com/ze-software/ze/internal/le/rfc"
)

const (
	registeringGo = "package example\n\nfunc init() { register() }\n\nfunc register() {}\n"
	plainGo       = "package example\n\n// initial is no init.\nfunc initial() {}\n\ntype part struct{}\n\nfunc (part) init() {}\n"
	exampleDir    = "internal/plugins/example"
)

// changeOf is a commit over a parent holding the files of parent, carrying the
// files of carried and removing removed.
func changeOf(parent, carried map[string]string, removed ...string) changecheck.Change {
	change := changecheck.Change{
		Removed: removed,
		Before:  sideOf(parent),
		After:   sideOf(carried),
		BeforeUnder: func(dir string) (map[string]string, error) {
			held := map[string]string{}
			for rel, text := range parent {
				if strings.HasPrefix(rel, dir+"/") {
					held[rel] = text
				}
			}
			return held, nil
		},
	}
	for rel := range carried {
		change.Paths = append(change.Paths, rel)
	}
	return change
}

func sideOf(files map[string]string) changecheck.Side {
	return func(rel string) (string, bool, error) {
		text, held := files[rel]
		return text, held, nil
	}
}

// declarationOf is a declaration that parses, with the given Components and
// `RFCs` cells. scope is "partial", "future" or "rejected".
func declarationOf(scope, componentsCell, rfcs string) string {
	rows := "| Name | Example |\n| Kind | daemon |\n| Subsystem | daemon |\n| Scope | " + scope + " |\n"
	if scope == "partial" {
		rows += "| Scope gaps | the rest |\n| Level | experimental |\n"
	}
	return "# Example\n\n## Meta\n\n| Field | Value |\n|-------|-------|\n" + rows +
		"| Components | " + componentsCell + " |\n| RFCs | " + rfcs + " |\n\n## Description\n\nAn example.\n"
}

// undeclaredText is the whole refusal of a directory no declaration names.
func undeclaredText(directory, file string) string {
	return directory + " registers for the first time, in " + file +
		", and no features/*.md declaration that parses names it or a path below it (one naming a directory above it, or with Scope rejected, does not count)\n" +
		"the website lists what Ze ships from the declarations, so this directory would be missing from the feature status page and from its component\n" +
		"fix: add " + directory + " to the Components row of the features/*.md declaration it belongs to and renew that Doc review, " +
		"or write a new declaration with the row | Components | " + directory + " | and Scope future when the feature is not there yet, " +
		"and carry that file in this commit"
}

func requireJudged(t *testing.T, change changecheck.Change, want string) {
	t.Helper()
	got, err := judgeChange(change)
	if err != nil {
		t.Fatalf("the check could not judge: %v", err)
	}
	if got != want {
		t.Fatalf("the check answered:\n%s\n\nwant:\n%s", got, want)
	}
}

func TestFeatureCheckIsRegisteredForEveryCommit(t *testing.T) {
	if !slices.ContainsFunc(changecheck.Registered(), func(c changecheck.Check) bool { return c.Name == "feature check" }) {
		t.Fatalf("`feature check` is not registered: %+v", changecheck.Registered())
	}
}

func TestNewRegisteringDirectoryOwesAFeature(t *testing.T) {
	const file = exampleDir + "/register.go"
	const module = exampleDir + "/yang/ze-example-cmd.yang"
	const bgpFile = "internal/component/bgp/plugins/example/register.go"
	unlisted := map[string]string{"features/other.md": declarationOf("partial", "internal/plugins, internal/plugins/examples", "-")}
	refused := undeclaredText(exampleDir, file)
	cases := []struct {
		name            string
		parent, carried map[string]string
		removed         []string
		want            string
	}{
		{"a package init", unlisted, map[string]string{file: registeringGo}, nil, refused},
		{"a YANG module alone", unlisted, map[string]string{module: "module ze-example-cmd {}\n"}, nil, undeclaredText(exampleDir, module)},
		{"named by a carried declaration", unlisted,
			map[string]string{file: registeringGo, "features/example.md": declarationOf("partial", exampleDir, "-")}, nil, ""},
		{"named by a future declaration", unlisted,
			map[string]string{file: registeringGo, "features/example.md": declarationOf("future", exampleDir, "-")}, nil, ""},
		{"named by a rejected declaration", unlisted,
			map[string]string{file: registeringGo, "features/example.md": declarationOf("rejected", exampleDir, "-")}, nil, refused},
		{"named by the parent's declaration", map[string]string{"features/example.md": declarationOf("partial", exampleDir+"/", "-")},
			map[string]string{file: registeringGo}, nil, ""},
		{"a path below it is named", map[string]string{"features/example.md": declarationOf("partial", exampleDir+"/engine", "-")},
			map[string]string{file: registeringGo}, nil, ""},
		{"its declaration is removed by the commit", map[string]string{"features/example.md": declarationOf("partial", exampleDir, "-")},
			map[string]string{file: registeringGo}, []string{"features/example.md"}, refused},
		{"the parent registered an init", map[string]string{exampleDir + "/old.go": registeringGo},
			map[string]string{file: registeringGo}, nil, ""},
		{"the parent held a YANG module", map[string]string{module: "module ze-example-cmd {}\n"},
			map[string]string{file: registeringGo}, nil, ""},
		{"the parent held an init in a test alone", map[string]string{exampleDir + "/old_test.go": registeringGo},
			map[string]string{file: registeringGo}, nil, refused},
		{"a component", nil, map[string]string{"internal/component/example/register.go": registeringGo}, nil,
			undeclaredText("internal/component/example", "internal/component/example/register.go")},
		{"a BGP plugin, its whole directory named", map[string]string{"features/plugins.md": declarationOf("partial", "internal/component/bgp/plugins", "-")},
			map[string]string{bgpFile: registeringGo}, nil, undeclaredText("internal/component/bgp/plugins/example", bgpFile)},
		{"a BGP plugin at the parent does not register the BGP component", map[string]string{bgpFile: registeringGo},
			map[string]string{"internal/component/bgp/register.go": registeringGo}, nil,
			undeclaredText("internal/component/bgp", "internal/component/bgp/register.go")},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			requireJudged(t, changeOf(test.parent, test.carried, test.removed...), test.want)
		})
	}
}

func TestDirectoryWithoutInitOwesNoFeature(t *testing.T) {
	requireJudged(t, changeOf(nil, map[string]string{
		exampleDir + "/example.go":             plainGo,
		exampleDir + "/example_test.go":        registeringGo,
		exampleDir + "/testdata/register.go":   registeringGo,
		exampleDir + "/README.md":              "func init()\n",
		"internal/plugins/register.go":         registeringGo,
		"internal/core/example/register.go":    registeringGo,
		exampleDir + "/testdata/yang/ze.yang":  "module ze {}\n",
		exampleDir + "/schema/ze-example.yang": "module ze-example {}\n",
	}), "")
}

func TestNestedPluginDirectoryIsNotJudged(t *testing.T) {
	requireJudged(t, changeOf(
		map[string]string{exampleDir + "/register.go": registeringGo},
		map[string]string{exampleDir + "/backend/new/register.go": registeringGo}), "")
}

// TestRenamedDirectoryKeepsItsDebt: a directory that moves was registered with
// no declaration at the parent, so its new path adds nothing. One that is not
// shown to have moved is new, whatever else the commit removes.
func TestRenamedDirectoryKeepsItsDebt(t *testing.T) {
	const (
		old       = "internal/plugins/older"
		oldFile   = old + "/register.go"
		oldModule = old + "/yang/ze-older-cmd.yang"
		file      = exampleDir + "/register.go"
		moved     = "internal/component/older/register.go"
		module    = "module ze-older-cmd { prefix older; }\n"
		text      = "package older\n\nimport \"fixture/internal/plugins/older/yang\"\n\nfunc init() { register(\"bgp-older\", yang.Module) }\n"
	)
	const (
		refreshFile    = "internal/plugins/route_refresh/register.go"
		refreshText    = "package route_refresh\n\n// init offers a refresh.\nfunc init() { register(\"bgp-route-refresh\", yang.Module) }\n"
		refreshRenamed = "package refresh\n\n// init offers a refresh.\nfunc init() { register(\"bgp-refresh\", yang.Module) }\n"
	)
	renamed := func(text string) string { return strings.ReplaceAll(text, "older", "example") }
	unrelated := "package example\n\nimport \"fixture/internal/plugins/example/yang\"\n\nfunc init() { register(\"example\", yang.Other) }\n"
	refused := undeclaredText(exampleDir, file)
	cases := []struct {
		name            string
		parent, carried map[string]string
		removed         []string
		want            string
	}{
		{"renamed", map[string]string{oldFile: text}, map[string]string{file: renamed(text)}, []string{oldFile}, ""},
		{"moved below another parent", map[string]string{oldFile: text},
			map[string]string{moved: strings.ReplaceAll(text, old, "internal/component/older")}, []string{oldFile}, ""},
		{"renamed, its YANG module alone unedited", map[string]string{oldFile: text, oldModule: module},
			map[string]string{file: renamed(text) + "\nvar added = 1\n", exampleDir + "/yang/ze-example-cmd.yang": renamed(module)},
			[]string{oldFile, oldModule}, ""},
		{"renamed, registered with hyphens, the new name already a word", map[string]string{refreshFile: refreshText},
			map[string]string{"internal/plugins/refresh/register.go": refreshRenamed}, []string{refreshFile}, ""},
		{"the same, and it registers something else", map[string]string{refreshFile: refreshText},
			map[string]string{"internal/plugins/refresh/register.go": strings.ReplaceAll(refreshRenamed, "yang.Module", "yang.Other")},
			[]string{refreshFile}, undeclaredText("internal/plugins/refresh", "internal/plugins/refresh/register.go")},
		{"another plugin removed, one with the same file names added", map[string]string{oldFile: text},
			map[string]string{file: unrelated}, []string{oldFile}, refused},
		{"copied, and nothing removed", map[string]string{oldFile: text}, map[string]string{file: renamed(text)}, nil, refused},
		{"the old directory still registers", map[string]string{oldFile: text, oldModule: module},
			map[string]string{file: renamed(text)}, []string{oldFile}, refused},
		{"the old directory gains another registration", map[string]string{oldFile: text},
			map[string]string{file: renamed(text), old + "/init.go": registeringGo}, []string{oldFile}, refused},
		{"the old directory had a declaration", map[string]string{oldFile: text, "features/older.md": declarationOf("partial", old, "-")},
			map[string]string{file: renamed(text)}, []string{oldFile}, refused},
		{"one directory becomes two", map[string]string{oldFile: text},
			map[string]string{file: renamed(text), "internal/plugins/second/register.go": strings.ReplaceAll(text, "older", "second")},
			[]string{oldFile}, undeclaredText("internal/plugins/second", "internal/plugins/second/register.go")},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			requireJudged(t, changeOf(test.parent, test.carried, test.removed...), test.want)
		})
	}
}

// TestEditOfARegisteringFileReadsNoTree holds the cost of an ordinary commit:
// a file that registered at the parent answers for its directory, so neither
// the declarations nor the directory is listed there, whichever other file of
// the directory the commit carries.
func TestEditOfARegisteringFileReadsNoTree(t *testing.T) {
	const file = exampleDir + "/register.go"
	const module = exampleDir + "/yang/ze-example-cmd.yang"
	for _, edited := range []string{file, module} {
		t.Run(edited, func(t *testing.T) {
			text := registeringGo
			if edited == module {
				text = "module ze-example-cmd {}\n"
			}
			change := changeOf(map[string]string{edited: text}, map[string]string{
				edited: text + "\n", exampleDir + "/another.go": registeringGo,
			})
			change.BeforeUnder = func(dir string) (map[string]string, error) {
				t.Errorf("the check listed %s at the parent", dir)
				return map[string]string{}, nil
			}
			requireJudged(t, change, "")
		})
	}
}

// TestEveryShippedPluginDirectoryRegisters holds the assumption the check rests
// on, over the real tree: a directory that ships a feature registers at init,
// so only internal infrastructure escapes it. The generated register files need
// not be on disk, because a YANG module counts as the registration it generates.
func TestEveryShippedPluginDirectoryRegisters(t *testing.T) {
	root, err := lepath.Root()
	if err != nil {
		t.Fatal(err)
	}
	registers := map[string]bool{}
	for _, parent := range registrantParents {
		if err := filepath.WalkDir(filepath.Join(root, filepath.FromSlash(parent)), func(file string, entry fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if entry.IsDir() {
				return nil
			}
			extension := filepath.Ext(file)
			if extension != ".go" {
				if extension != ".yang" {
					return nil
				}
			}
			relative, err := filepath.Rel(root, file)
			if err != nil {
				return err
			}
			rel := filepath.ToSlash(relative)
			directory, placed := registrantOf(rel)
			if !placed {
				return nil
			}
			if registers[directory] {
				return nil
			}
			text, err := os.ReadFile(file) //nolint:gosec // file is under the checkout walked here
			if err != nil {
				return err
			}
			found, err := registersAtInit(rel, string(text))
			if err != nil {
				return err
			}
			registers[directory] = found
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	var silent []string
	for directory, found := range registers {
		if !found {
			silent = append(silent, directory)
		}
	}
	slices.Sort(silent)
	want := []string{"internal/component/aihelp", "internal/component/debug", "internal/component/engine", "internal/component/gokrazy"}
	if !slices.Equal(silent, want) {
		t.Fatalf("directories that register nothing at init: %v, want %v; one that ships a feature escapes `./le feature check` over a commit", silent, want)
	}
}

func TestDeclarationThatStopsParsingIsRefused(t *testing.T) {
	const rel = "features/example.md"
	parses := declarationOf("partial", exampleDir, "-")
	broken := strings.Replace(parses, "| Kind | daemon |\n", "", 1)
	refusal := func(problem string) string {
		return rel + problem + "\nthe feature status page is rendered from the declarations, and one that does not parse stops the render: " +
			rel + ": Kind is required\nfix: correct " + rel + " as the line above says, then prepare the commit again"
	}
	cases := []struct {
		name   string
		parent map[string]string
		text   string
		want   string
	}{
		{"it parsed at the parent", map[string]string{rel: parses}, broken, refusal(" no longer parses as a feature declaration")},
		{"it is new", nil, broken, refusal(" is new and does not parse as a feature declaration")},
		{"it was broken at the parent", map[string]string{rel: broken}, broken + "\nmore\n", ""},
		{"it is repaired", map[string]string{rel: broken}, parses, ""},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			requireJudged(t, changeOf(test.parent, map[string]string{rel: test.text}), test.want)
		})
	}
}

func TestAddedFeatureRFCEntryMustBeAccounted(t *testing.T) {
	const rel = "features/example.md"
	listing := func(entries string) string { return declarationOf("partial", exampleDir, entries) }
	unfinished := func(extra map[string]string) map[string]string {
		files := rfc.FixtureFiles()
		maps.Copy(files, extra)
		return files
	}
	account, err := rfc.AccountFor(rfc.LeavesReader(sideOf(rfc.FixtureFiles())), rfc.FixtureStem)
	if err != nil {
		t.Fatal(err)
	}
	if account.Detail == "" {
		t.Fatal("the fixture summary has no sign-off, yet its account names nothing missing")
	}
	unaccounted := rel + " adds rfc9999 to its RFCs row, and rfc9999 is not accounted for: " + account.Detail +
		"\nthe website would list the RFC for this feature while the published share of proven requirements leaves it out\nfix: " +
		rfc.AccountRepair(account)
	absent, err := rfc.AccountFor(rfc.LeavesReader(sideOf(nil)), "rfc7600")
	if err != nil {
		t.Fatal(err)
	}
	unsummarized := rel + " adds rfc7600 to its RFCs row, and " + absent.Detail +
		"\nthe website links each RFC a feature lists to its summary, and `./le feature check` accepts no RFC without one" +
		"\nfix: remove rfc7600 from the RFCs row of " + rel + " and renew its Doc review"
	cases := []struct {
		name            string
		parent, carried map[string]string
		removed         []string
		want            string
	}{
		{"no summary", nil, map[string]string{rel: listing("rfc7600, rfc7600")}, nil, unsummarized},
		{"an unfinished summary", unfinished(nil), map[string]string{rel: listing("rfc9999")}, nil, unaccounted},
		{"both", unfinished(nil), map[string]string{rel: listing("rfc7600, rfc9999")}, nil, unsummarized + "\n\n" + unaccounted},
		{"held by the parent", unfinished(map[string]string{rel: listing("rfc7600, rfc9999")}),
			map[string]string{rel: listing("rfc9999, rfc7600")}, nil, ""},
		{"held by the parent's broken text", map[string]string{rel: strings.Replace(listing("rfc7600"), "| Kind | daemon |\n", "", 1)},
			map[string]string{rel: listing("rfc7600")}, nil, ""},
		{"renamed with its declaration", map[string]string{"features/old.md": listing("rfc7600")},
			map[string]string{rel: listing("rfc7600")}, []string{"features/old.md"}, ""},
		{"moved between two declarations that stay",
			map[string]string{"features/old.md": listing("rfc7601, rfc7600"), rel: listing("-")},
			map[string]string{"features/old.md": listing("rfc7601"), rel: listing("rfc7600")}, nil, ""},
		{"added while another declaration loses another entry",
			map[string]string{"features/old.md": listing("rfc7601"), rel: listing("-")},
			map[string]string{"features/old.md": listing("-"), rel: listing("rfc7600")}, nil, unsummarized},
		{"added while another declaration keeps it",
			map[string]string{"features/old.md": listing("rfc7600"), rel: listing("-")},
			map[string]string{"features/old.md": listing("rfc7600, rfc7600"), rel: listing("rfc7600")}, nil, unsummarized},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			requireJudged(t, changeOf(test.parent, test.carried, test.removed...), test.want)
		})
	}

	t.Run("a walked and published summary", func(t *testing.T) {
		tree := fixtureTree(t, same)
		change := changeOf(nil, map[string]string{rel: listing(rfc.FixtureStem)})
		change.Before = func(path string) (string, bool, error) {
			text, err := os.ReadFile(filepath.Join(tree, filepath.FromSlash(path))) //nolint:gosec // a path of the fixture tree
			if errors.Is(err, os.ErrNotExist) {
				return "", false, nil
			}
			return string(text), err == nil, err
		}
		requireJudged(t, change, "")
		// The summary the commit removes no longer accounts for the entry.
		change.Removed = []string{"standards/rfc/short/" + rfc.FixtureStem + ".md"}
		if got, err := judgeChange(change); err != nil || !strings.Contains(got, "remove rfc9999 from the RFCs row") {
			t.Fatalf("an entry whose summary the commit removes was answered (%q, %v)", got, err)
		}
	})
}

// TestMisspelledRFCEntryIsRefused: a wrong name is the author's mistake, so it
// is refused with the right one and never answered as an input nobody could read.
func TestMisspelledRFCEntryIsRefused(t *testing.T) {
	const rel = "features/example.md"
	listing := func(entries string) map[string]string {
		return map[string]string{rel: declarationOf("partial", exampleDir, entries)}
	}
	refusal := func(entry, fix string) string {
		return rel + " lists " + entry + " in its RFCs row, and that names no document\n" +
			"an entry is the file name of a summary under standards/rfc/short/ without its .md, in small letters, so nothing finds the RFC this one means\n" +
			"fix: in the RFCs row of " + rel + ", " + fix + ", then renew its Doc review"
	}
	cases := []struct {
		name            string
		parent, carried map[string]string
		want            string
	}{
		{"capital letters", nil, listing("RFC7600"), refusal("RFC7600", "write rfc7600 in place of RFC7600")},
		{"a space", nil, listing("RFC 7600"), refusal("RFC 7600", "write rfc7600 in place of RFC 7600")},
		{"a hyphen", nil, listing("rfc-7600"), refusal("rfc-7600", "write rfc7600 in place of rfc-7600")},
		{"a draft in capital letters", nil, listing("Draft-Widget"), refusal("Draft-Widget", "write draft-widget in place of Draft-Widget")},
		{"a link", nil, listing("[RFC 7600](x)"), refusal("[RFC 7600](x)", "write the name of the RFC, such as rfc7600, in place of [RFC 7600](x)")},
		{"held by the parent", listing("RFC7600"), listing("RFC7600"), ""},
		{"corrected", listing("RFC7600"), listing("rfc7600"), ""},
		{"misspelled where the parent spelled it", listing("rfc7600"), listing("RFC7600"),
			refusal("RFC7600", "write rfc7600 in place of RFC7600")},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			requireJudged(t, changeOf(test.parent, test.carried), test.want)
		})
	}
}

// TestFeatureCheckAnswersAnErrorWhenAnInputCannotBeRead holds that each input
// the check reads, failing, ends as an error that names it.
func TestFeatureCheckAnswersAnErrorWhenAnInputCannotBeRead(t *testing.T) {
	const file = exampleDir + "/register.go"
	const rel = "features/example.md"
	lost := errors.New("the fixture disk is gone")
	failing := func(failed string, side changecheck.Side) changecheck.Side {
		return func(path string) (string, bool, error) {
			if path == failed {
				return "", false, lost
			}
			return side(path)
		}
	}
	registering := func() changecheck.Change { return changeOf(nil, map[string]string{file: registeringGo}) }
	declaring := func() changecheck.Change {
		return changeOf(nil, map[string]string{rel: declarationOf("partial", exampleDir, "rfc7600")})
	}
	cases := []struct {
		name  string
		build func() changecheck.Change
		names string
	}{
		{"the parent under a new directory", func() changecheck.Change {
			change := registering()
			change.BeforeUnder = func(dir string) (map[string]string, error) {
				if dir == exampleDir {
					return nil, lost
				}
				return map[string]string{}, nil
			}
			return change
		}, exampleDir},
		{"the parent's declarations", func() changecheck.Change {
			change := registering()
			change.BeforeUnder = func(string) (map[string]string, error) { return nil, lost }
			return change
		}, declarationDir},
		{"a declaration at the parent", func() changecheck.Change {
			change := declaring()
			change.Before = failing(rel, change.Before)
			return change
		}, rel},
		{"the summary of an added RFC", func() changecheck.Change {
			change := declaring()
			change.Before = failing("standards/rfc/short/rfc7600.md", change.Before)
			return change
		}, "standards/rfc/short/rfc7600.md"},
		{"carried Go that does not parse", func() changecheck.Change {
			return changeOf(nil, map[string]string{file: "package example\n\nfunc initial( {\n"})
		}, file},
		{"parent Go that does not parse", func() changecheck.Change {
			return changeOf(map[string]string{exampleDir + "/old.go": "package example\n\nfunc initial( {\n"}, map[string]string{file: registeringGo})
		}, exampleDir + "/old.go"},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			got, err := judgeChange(test.build())
			if err == nil {
				t.Fatalf("an unreadable input was answered with %q", got)
			}
			if !strings.Contains(err.Error(), test.names) {
				t.Fatalf("the error does not name %s: %v", test.names, err)
			}
		})
	}
}
