// Related: optin_schema.go -- the rule these tests judge

package pluginimports

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	lepath "github.com/ze-software/ze/internal/le/le/path"
	"github.com/ze-software/ze/internal/test/buildflavor"
)

const (
	// optionalYANG holds a .yang source and no register.go, as a fresh checkout does.
	optionalYANG = "internal/plugins/optional/yang"
	// handWrittenYANG is the schema package of fixture, a register.go alone.
	handWrittenYANG = "internal/plugins/host/yang"
	// gatedYANG sits under the package fixture gates with ze_lg.
	gatedYANG = "internal/plugins/looking/yang"
	// optInFile is a hand-written file outside every scanned plugin root.
	optInFile = "cmd/ze/hub/register_optional.go"
	// optInLine holds in no shipped flavor of optInFixture.
	optInLine = "//go:build ze_lg && ze_optin"
)

// optInFixture adds to fixture two shipped flavors, which no build sets
// together, and two schema packages found from their .yang sources.
func optInFixture(t *testing.T) string {
	t.Helper()

	root := fixture(t)
	write(t, root, "cmd/ze/build_tag_distro_test.go", "//go:build ze_core && ze_distro && !ze_setup\n\npackage main\n")
	write(t, root, "cmd/ze/build_tag_setup_test.go", "//go:build ze_setup && !ze_core\n\npackage main\n")
	write(t, root, optionalYANG+"/ze-optional.yang", "module ze-optional { namespace \"urn:ze:optional\"; prefix o; }\n")
	write(t, root, gatedYANG+"/ze-looking.yang", "module ze-looking { namespace \"urn:ze:looking\"; prefix l; }\n")

	return root
}

// importerSource is a file that carries header and blank-imports each package.
func importerSource(header string, packages ...string) string {
	source := header + "\n\npackage hub\n\nimport (\n"
	for _, pkg := range packages {
		source += "\t_ \"" + module + "/" + pkg + "\"\n"
	}

	return source + ")\n"
}

// generatedNaming writes the composition root and answers every generated file
// that names the package.
func generatedNaming(t *testing.T, root, pkg string) []string {
	t.Helper()

	if _, err := Write(root); err != nil {
		t.Fatalf("write the composition root: %v", err)
	}
	entries, err := os.ReadDir(filepath.Join(root, allDir))
	if err != nil {
		t.Fatalf("list the composition root: %v", err)
	}
	var naming []string
	for _, entry := range entries {
		if strings.Contains(readFile(t, root, filepath.Join(allDir, entry.Name())), `"`+module+"/"+pkg+`"`) {
			naming = append(naming, entry.Name())
		}
	}

	return naming
}

// optInSurprises compares the schema packages the rule leaves out of the tree
// at root with the ones expected, and answers one message for each difference.
func optInSurprises(t *testing.T, root, modulePath string, expected []string) []string {
	t.Helper()

	packages, err := schemaPackages(root, modulePath)
	if err != nil {
		t.Fatalf("list the schema packages: %v", err)
	}
	if len(packages) == 0 {
		t.Fatalf("%s holds no schema package, so the comparison read nothing", root)
	}
	optIn, err := optInSchemas(root, packages)
	if err != nil {
		t.Fatalf("read the opt-in schema packages: %v", err)
	}

	var surprises []string
	for _, pkg := range slices.Sorted(maps.Keys(optIn)) {
		if slices.Contains(expected, pkg) {
			continue
		}
		surprises = append(surprises, "no shipped ze links "+pkg+", because "+strings.Join(optIn[pkg], ", ")+
			" imports it under a tag no shipped build sets; remove that import, because the composition root links the package already")
	}
	for _, pkg := range expected {
		if _, left := optIn[pkg]; !left {
			surprises = append(surprises, "the composition root links "+pkg+
				" into every ze; blank-import it from a file whose build line holds in no shipped build, and from no other tagged file")
		}
	}

	return surprises
}

// VALIDATES: a schema package that a hand-written file links under a tag no
// shipped build sets is in no generated file, and every other schema package
// stays in one. The real tree leaves out exactly the packages expected.
// PREVENTS: an opt-in feature's YANG module reaching every shipped ze, and an
// ordinary module vanishing from every shipped ze because a tool or an opt-in
// file imports it too.
// METHOD: Write over fixture trees, then a read of the generated files; the
// real tree through schemaPackages and optInSchemas.
func TestOptInSchemaLeftToItsTaggedImport(t *testing.T) {
	t.Run("an opt-in import takes the package out of every generated file", func(t *testing.T) {
		root := optInFixture(t)
		packages := []string{optionalYANG, handWrittenYANG, gatedYANG}
		for _, pkg := range packages {
			if naming := generatedNaming(t, root, pkg); len(naming) != 1 {
				t.Fatalf("%s is in %v before any file imports it, want one generated file", pkg, naming)
			}
		}

		write(t, root, optInFile, importerSource(optInLine, packages...))
		report, err := Check(root)
		if err != nil {
			t.Fatalf("check: %v", err)
		}
		if report.Stale == "" {
			t.Error("check accepts a composition root that still names an opt-in schema package")
		}
		for _, pkg := range packages {
			if naming := generatedNaming(t, root, pkg); len(naming) != 0 {
				t.Errorf("%s is in %v, want it left to %s", pkg, naming, optInFile)
			}
		}
		report, err = Check(root)
		if err != nil {
			t.Fatalf("check after write: %v", err)
		}
		if report.Stale != "" {
			t.Errorf("check reports %s as stale right after write", report.Stale)
		}
	})

	// Each line is judged whole, against each flavor apart, with every gate set.
	lines := []struct {
		line string
		left bool
	}{
		{"ze_optin", true},
		{"ze_core && ze_optin", true},
		{"!ze_lg", true},
		{"ze_core && ze_setup", true}, // each is shipped, and no flavor sets both
		{"linux && ze_optin", true},
		{"!linux && ze_optin", true},
		{"ze_lg", false},
		{"ze_core && ze_lg", false},
		{"ze_optin || ze_lg", false},
		{"!ze_optin", false},
		{"!(ze_optin && ze_lg)", false},
		{"!ze_core", false}, // holds in the setup flavor
		{"linux", false},
		{"!linux", false},
		{"!(linux && amd64)", false},
		{"ze_optin || !linux", false},
		{"linux && !linux", false}, // not judged, so the package stays
		{"zetest", false},
	}
	for _, one := range lines {
		t.Run("go:build "+one.line, func(t *testing.T) {
			root := optInFixture(t)
			write(t, root, optInFile, importerSource("//go:build "+one.line, optionalYANG))
			naming := generatedNaming(t, root, optionalYANG)
			if one.left && len(naming) != 0 {
				t.Errorf("the package is in %v, want it left to its tagged import", naming)
			}
			if !one.left && len(naming) != 1 {
				t.Errorf("the package is in %v, want it in one generated file", naming)
			}
		})
	}

	// A file the rule does not read never takes a package out.
	unread := []struct{ name, file, source string }{
		{"a test file", "cmd/ze/hub/optional_test.go", importerSource(optInLine, optionalYANG)},
		{"a testdata file", "cmd/ze/testdata/optional.go", importerSource(optInLine, optionalYANG)},
		{"a file of the test harness", "internal/test/optional/optional.go", importerSource(optInLine, optionalYANG)},
		{"a generated file", optInFile, importerSource("// Code generated by a tool; DO NOT EDIT.\n\n"+optInLine, optionalYANG)},
		{"a file of the composition root", allDir + "/optional.go", importerSource(optInLine, optionalYANG)},
		{"a file with no build line", optInFile, importerSource("// Links the module.", optionalYANG)},
		{"a build line inside the code", optInFile, importerSource("", optionalYANG) + "\nconst line = `\n" + optInLine + "\n`\n"},
		{"a named import", optInFile, optInLine + "\n\npackage hub\n\nimport optional \"" + module + "/" + optionalYANG + "\"\n"},
		{"an import of a package below it", optInFile, importerSource(optInLine, optionalYANG+"/extra")},
	}
	for _, one := range unread {
		t.Run(one.name, func(t *testing.T) {
			root := optInFixture(t)
			write(t, root, one.file, one.source)
			if surprises := optInSurprises(t, root, module, nil); len(surprises) != 0 {
				t.Errorf("the rule read %s: %v", one.file, surprises)
			}
			if naming := generatedNaming(t, root, optionalYANG); !slices.Contains(naming, "all.go") {
				t.Errorf("the package is in %v, want it in all.go", naming)
			}
		})
	}

	t.Run("a tagged import of a shipped build keeps the package", func(t *testing.T) {
		root := optInFixture(t)
		write(t, root, optInFile, importerSource(optInLine, optionalYANG))
		write(t, root, "internal/plugins/zlast/link.go", importerSource("//go:build ze_lg", optionalYANG))
		if naming := generatedNaming(t, root, optionalYANG); len(naming) != 1 {
			t.Errorf("the package is in %v, want it in one generated file", naming)
		}
	})

	t.Run("an untagged import does not keep the package", func(t *testing.T) {
		root := optInFixture(t)
		write(t, root, optInFile, importerSource(optInLine, optionalYANG))
		write(t, root, "internal/le/tool/link.go", importerSource("// Links the module.", optionalYANG))
		if naming := generatedNaming(t, root, optionalYANG); len(naming) != 0 {
			t.Errorf("the package is in %v, want it left to %s", naming, optInFile)
		}
	})

	t.Run("an ordinary package a later opt-in file imports is reported", func(t *testing.T) {
		root := optInFixture(t)
		const later = "internal/le/tool/link.go"
		write(t, root, optInFile, importerSource(optInLine, optionalYANG))
		write(t, root, later, importerSource("//go:build ze_le", handWrittenYANG))
		surprises := optInSurprises(t, root, module, []string{module + "/" + optionalYANG})
		if len(surprises) != 1 {
			t.Fatalf("the comparison answered %v, want one message about %s", surprises, handWrittenYANG)
		}
		for _, part := range []string{module + "/" + handWrittenYANG, later, "remove that import"} {
			if !strings.Contains(surprises[0], part) {
				t.Errorf("the message %q does not hold %q", surprises[0], part)
			}
		}
	})

	t.Run("an expected package that stays linked is reported", func(t *testing.T) {
		root := optInFixture(t)
		surprises := optInSurprises(t, root, module, []string{module + "/" + optionalYANG})
		if len(surprises) != 1 {
			t.Fatalf("the comparison answered %v, want one message about %s", surprises, optionalYANG)
		}
		if !strings.Contains(surprises[0], module+"/"+optionalYANG) {
			t.Errorf("the message %q does not name the package", surprises[0])
		}
	})

	t.Run("the real tree", func(t *testing.T) {
		root := treeRoot(t)
		modulePath, err := lepath.Module(root)
		if err != nil {
			t.Fatalf("read the module path: %v", err)
		}
		// Every opt-in schema package of the tree, by import path.
		expected := []string{modulePath + "/internal/component/web/fleetui/yang"}
		for _, surprise := range optInSurprises(t, root, modulePath, expected) {
			t.Error(surprise)
		}
	})
}

// VALIDATES: a tagged file or a flavor list that cannot be read stops the run
// with an error naming the file, and the flavor list is read only when a tagged
// file imports a schema package.
// PREVENTS: a file nobody could read passing for one that links nothing, which
// either ships an opt-in module or drops an ordinary one without a message.
func TestOptInSchemaReadFailureStops(t *testing.T) {
	const flavorFile = "cmd/ze/build_tag_distro_test.go"
	dangling := func(t *testing.T, root, rel string) {
		t.Helper()
		link := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
			t.Fatalf("create the fixture directory: %v", err)
		}
		if err := os.Remove(link); err != nil && !os.IsNotExist(err) {
			t.Fatalf("remove the fixture file: %v", err)
		}
		if err := os.Symlink(filepath.Join(root, "nowhere"), link); err != nil {
			t.Fatalf("create the dangling link: %v", err)
		}
	}

	failures := []struct {
		name  string
		names string
		spoil func(t *testing.T, root string)
	}{
		{"an unreadable file", "cmd/ze/hub/ghost.go", func(t *testing.T, root string) {
			dangling(t, root, "cmd/ze/hub/ghost.go")
		}},
		{"a tagged file that does not parse", "cmd/ze/hub/broken.go", func(t *testing.T, root string) {
			write(t, root, "cmd/ze/hub/broken.go", optInLine+"\n\npackage hub\n\nimport (\n")
		}},
		{"a build line that does not parse", optInFile, func(t *testing.T, root string) {
			write(t, root, optInFile, importerSource("//go:build ze_optin &&", optionalYANG))
		}},
		{"an unreadable flavor file", flavorFile, func(t *testing.T, root string) {
			dangling(t, root, flavorFile)
		}},
		{"a flavor file whose tags cannot be told", flavorFile, func(t *testing.T, root string) {
			write(t, root, flavorFile, "//go:build ze_core || ze_distro\n\npackage main\n")
		}},
		{"no flavor file", buildflavor.Glob, func(t *testing.T, root string) {
			for _, rel := range []string{flavorFile, "cmd/ze/build_tag_setup_test.go"} {
				if err := os.Remove(filepath.Join(root, rel)); err != nil {
					t.Fatalf("remove %s: %v", rel, err)
				}
			}
		}},
		{"a manifest with no gate", featureGatesManifest, func(t *testing.T, root string) {
			write(t, root, featureGatesManifest, "")
		}},
	}
	for _, one := range failures {
		t.Run(one.name, func(t *testing.T) {
			root := optInFixture(t)
			write(t, root, optInFile, importerSource(optInLine, optionalYANG))
			if _, err := derive(root); err != nil {
				t.Fatalf("derive before the failure: %v", err)
			}
			one.spoil(t, root)
			_, err := derive(root)
			if err == nil {
				t.Fatal("derive passed over what it could not read")
			}
			if !strings.Contains(err.Error(), one.names) {
				t.Errorf("the error %q does not name %s", err, one.names)
			}
		})
	}

	t.Run("no flavor is read when no tagged file imports a schema package", func(t *testing.T) {
		root := optInFixture(t)
		dangling(t, root, flavorFile)
		write(t, root, optInFile, importerSource(optInLine, "internal/plugins/host"))
		if naming := generatedNaming(t, root, optionalYANG); len(naming) != 1 {
			t.Errorf("the package is in %v, want it in one generated file", naming)
		}
	})
}
