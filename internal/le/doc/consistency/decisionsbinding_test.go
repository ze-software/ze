// VALIDATES: `./le commit create`'s doc consistency gate refuses a newly added
// `## Design decisions` row on non-design pages (`docs/features/`, `docs/guide/`)
// and refuses shipped Go or YANG files changed beside a newly added decision row
// unless each is bound to that decision page by a `// Design:` header or a
// `<!-- source: -->` anchor on a `docs/architecture/` page.
// PREVENTS: design rulings landing on feature/guide pages or leaving affected
// shipped source files unbound, where neither the pre-edit hook nor spec
// derivation enforces reading them.
package docconsistency

import (
	"errors"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/le/commit/changecheck"
)

// multiFileChange constructs a changecheck.Change over arbitrary before/after
// file maps for unit-testing judgeDecisionRows.
func multiFileChange(root string, before, after map[string]string, paths []string) changecheck.Change {
	side := func(files map[string]string) changecheck.Side {
		return func(p string) (string, bool, error) {
			body, ok := files[p]
			return body, ok, nil
		}
	}
	return changecheck.Change{
		Root:   root,
		Paths:  paths,
		Before: side(before),
		After:  side(after),
	}
}

func TestCommitRefusesDecisionRowOnNonDesignPages(t *testing.T) {
	// VALIDATES: Adding a new `## Design decisions` row under `docs/features/`
	// or `docs/guide/` is refused, while editing unrelated prose on a page that
	// already held a decision row at HEAD is accepted.
	// PREVENTS: Rulings placed outside `docs/architecture/` where `sectionread.go`
	// and `spec/design/documents.go` ignore `<!-- source: -->` anchors.
	root := t.TempDir()
	writeDecisionsTree(t, root, map[string]string{decisionsSourceOK: "# Widget record\n"})
	check := decisionRowsCheck(t)

	for _, page := range []string{"docs/features/widget.md", "docs/guide/widget.md"} {
		t.Run("rejects new row on "+page, func(t *testing.T) {
			change := multiFileChange(
				root,
				map[string]string{page: "# Widget\n\nOverview.\n"},
				map[string]string{page: decisionsPageWith(decisionRow)},
				[]string{page},
			)
			refusal, err := check.Judge(change)
			if err != nil {
				t.Fatalf("Judge: %v", err)
			}
			for _, want := range []string{page, "outside docs/architecture/", "docs/features/ and docs/guide/"} {
				if !strings.Contains(refusal, want) {
					t.Errorf("refusal missing %q: %q", want, refusal)
				}
			}
		})

		t.Run("rejects empty new section on "+page, func(t *testing.T) {
			change := multiFileChange(
				root,
				map[string]string{page: "# Widget\n\nOverview.\n"},
				map[string]string{page: "# Widget\n\n## Design decisions\n\n| Decision | It forbids | Source | Date |\n|---|---|---|---|\n"},
				[]string{page},
			)
			refusal, err := check.Judge(change)
			if err != nil {
				t.Fatalf("Judge: %v", err)
			}
			for _, want := range []string{page, "outside docs/architecture/"} {
				if !strings.Contains(refusal, want) {
					t.Errorf("refusal missing %q: %q", want, refusal)
				}
			}
		})

		t.Run("grandfathers unchanged row on "+page, func(t *testing.T) {
			existing := decisionsPageWith(decisionRow)
			change := multiFileChange(
				root,
				map[string]string{page: existing},
				map[string]string{page: strings.Replace(existing, "JSON.", "JSON, framed.", 1)},
				[]string{page},
			)
			refusal, err := check.Judge(change)
			if err != nil {
				t.Fatalf("Judge: %v", err)
			}
			if refusal != "" {
				t.Errorf("unrelated prose edit on grandfathered %s was refused: %q", page, refusal)
			}
		})
	}
}

func TestCommitRequiresDecisionBindingForShippedSources(t *testing.T) {
	// VALIDATES: When a commit adds a `## Design decisions` row to a design page
	// and changes shipped Go or YANG files, every changed shipped file must be
	// bound via `// Design:` or a `<!-- source: -->` anchor on a
	// `docs/architecture/` page; tests, generated Go, and tooling/test trees are
	// exempt.
	// PREVENTS: Commits landing a ruling + code change without wiring the
	// affected source files into the pre-edit hook and spec derivation.
	root := t.TempDir()
	writeDecisionsTree(t, root, map[string]string{decisionsSourceOK: "# Widget record\n"})
	check := decisionRowsCheck(t)

	const (
		archPage       = "docs/architecture/widget.md"
		archPage2      = "docs/architecture/appliance-widget.md"
		goFile         = "internal/component/widget/widget.go"
		goFile2        = "internal/component/widget/helper.go"
		applianceGo    = "internal/appliance/widget/boot.go"
		yangFile       = "internal/component/widget/yang/ze-widget.yang"
		testFile       = "internal/component/widget/widget_test.go"
		testdataGo     = "internal/component/widget/testdata/fixture.go"
		testdataYang   = "internal/component/widget/testdata/fixture.yang"
		genFile        = "internal/component/widget/yang/compiled.go"
		genLongComment = "internal/component/widget/yang/compiled_long.go"
		spoofGenGo     = "internal/component/widget/spoof_gen.go"
		leFile         = "internal/le/interoplab/widget/check.go"
		fixture        = "internal/test/fixture/widget.go"
		otherGo        = "cmd/ze/hub/main.go"
	)

	t.Run("refuses unbound shipped Go and YANG files", func(t *testing.T) {
		longHeader := strings.Repeat("// license line\n", 12) + "// DO NOT EDIT.\npackage yang\n"
		spoofBody := "// Design: docs/architecture/other.md -- other\npackage widget\n\nconst msg = \"Code generated; DO NOT EDIT\"\n"
		change := multiFileChange(
			root,
			map[string]string{archPage: "# Widget\n"},
			map[string]string{
				archPage:       decisionsPageWith(decisionRow),
				goFile:         "// Design: docs/architecture/other.md -- other\npackage widget\n",
				applianceGo:    "// Design: docs/architecture/other.md -- other\npackage widget\n",
				spoofGenGo:     spoofBody,
				yangFile:       "module ze-widget {}\n",
				testFile:       "package widget\n",
				testdataGo:     "package fixture\n",
				testdataYang:   "module ze-fixture {}\n",
				genFile:        "// Code generated by test; DO NOT EDIT.\npackage yang\n",
				genLongComment: longHeader,
				leFile:         "// Design: docs/architecture/le-tooling.md -- tool\npackage widget\n",
				fixture:        "// Design: docs/architecture/testing/runner-architecture.md -- fix\npackage fixture\n",
			},
			[]string{
				archPage, goFile, applianceGo, spoofGenGo, yangFile,
				testFile, testdataGo, testdataYang, genFile, genLongComment, leFile, fixture,
			},
		)
		refusal, err := check.Judge(change)
		if err != nil {
			t.Fatalf("Judge: %v", err)
		}
		for _, want := range []string{goFile, applianceGo, spoofGenGo, yangFile, archPage, "// Design:"} {
			if !strings.Contains(refusal, want) {
				t.Errorf("refusal missing %q: %q", want, refusal)
			}
		}
		for _, exempt := range []string{testFile, testdataGo, testdataYang, genFile, genLongComment, leFile, fixture} {
			if strings.Contains(refusal, exempt) {
				t.Errorf("exempt file %q was refused: %q", exempt, refusal)
			}
		}
	})

	t.Run("accepts Design header and architecture source anchors", func(t *testing.T) {
		pageWithAnchors := decisionsPageWith(decisionRow) +
			"\n<!-- source: internal/component/widget/yang/ze-widget.yang:12 -- schema; " +
			"internal/component/widget/widget.go, helper.go -- widget helpers -->\n"
		change := multiFileChange(
			root,
			map[string]string{archPage: "# Widget\n"},
			map[string]string{
				archPage: pageWithAnchors,
				goFile:   "// Design: docs/architecture/other.md -- other\npackage widget\n",
				goFile2:  "// Design: docs/architecture/other.md -- other\npackage widget\n",
				yangFile: "module ze-widget {}\n",
				otherGo:  "// Design: docs/architecture/hub-architecture.md -- hub\n// Design: " + archPage + " -- widget wiring\npackage hub\n",
			},
			[]string{archPage, goFile, goFile2, yangFile, otherGo},
		)
		refusal, err := check.Judge(change)
		if err != nil {
			t.Fatalf("Judge: %v", err)
		}
		if refusal != "" {
			t.Errorf("bound shipped files were refused: %q", refusal)
		}
	})

	t.Run("source anchor outside docs/architecture/ does not bind YANG", func(t *testing.T) {
		contribPage := "docs/contributing/widget-process.md"
		pageWithAnchor := decisionsPageWith(decisionRow) +
			"\n<!-- source: " + yangFile + " -- schema -->\n"
		change := multiFileChange(
			root,
			map[string]string{contribPage: "# Widget Process\n"},
			map[string]string{
				contribPage: pageWithAnchor,
				goFile:      "// Design: " + contribPage + " -- bound by Design header\npackage widget\n",
				yangFile:    "module ze-widget {}\n",
			},
			[]string{contribPage, goFile, yangFile},
		)
		refusal, err := check.Judge(change)
		if err != nil {
			t.Fatalf("Judge: %v", err)
		}
		if !strings.Contains(refusal, yangFile) {
			t.Errorf("YANG anchored only under docs/contributing/ was not refused: %q", refusal)
		}
		if strings.Contains(refusal, goFile) {
			t.Errorf("Go file linked by // Design: header was unexpectedly refused: %q", refusal)
		}
	})

	t.Run("uncleaned source anchor paths do not satisfy binding", func(t *testing.T) {
		pageWithUncleanAnchors := decisionsPageWith(decisionRow) +
			"\n<!-- source: internal/component/widget//widget.go -- doubled slash; " +
			"internal/component/widget/a.go, ../widget/helper.go -- dotdot segment -->\n"
		change := multiFileChange(
			root,
			map[string]string{archPage: "# Widget\n"},
			map[string]string{
				archPage: pageWithUncleanAnchors,
				goFile:   "// Design: docs/architecture/other.md -- other\npackage widget\n",
				goFile2:  "// Design: docs/architecture/other.md -- other\npackage widget\n",
			},
			[]string{archPage, goFile, goFile2},
		)
		refusal, err := check.Judge(change)
		if err != nil {
			t.Fatalf("Judge: %v", err)
		}
		for _, want := range []string{goFile, goFile2} {
			if !strings.Contains(refusal, want) {
				t.Errorf("uncleaned anchor path unexpectedly satisfied binding for %q: %q", want, refusal)
			}
		}
	})

	t.Run("deleted shipped files beside a new decision row are not refused", func(t *testing.T) {
		change := multiFileChange(
			root,
			map[string]string{
				archPage: "# Widget\n",
				goFile:   "package widget\n",
			},
			map[string]string{
				archPage: decisionsPageWith(decisionRow),
			},
			[]string{archPage, goFile},
		)
		refusal, err := check.Judge(change)
		if err != nil {
			t.Fatalf("Judge: %v", err)
		}
		if refusal != "" {
			t.Errorf("deleted shipped file was unexpectedly refused: %q", refusal)
		}
	})

	t.Run("multiple decision pages in one commit accept binding to either and list all when unbound", func(t *testing.T) {
		change := multiFileChange(
			root,
			map[string]string{
				archPage:  "# Widget\n",
				archPage2: "# Appliance Widget\n",
			},
			map[string]string{
				archPage:    decisionsPageWith(decisionRow),
				archPage2:   decisionsPageWith(decisionRow) + "\n<!-- source: " + applianceGo + " -- boot -->\n",
				goFile:      "// Design: " + archPage + " -- bound to first page\npackage widget\n",
				applianceGo: "package widget\n",
				otherGo:     "// Design: docs/architecture/other.md -- unbound\npackage hub\n",
			},
			[]string{archPage, archPage2, goFile, applianceGo, otherGo},
		)
		refusal, err := check.Judge(change)
		if err != nil {
			t.Fatalf("Judge: %v", err)
		}
		for _, want := range []string{otherGo, archPage, archPage2} {
			if !strings.Contains(refusal, want) {
				t.Errorf("refusal missing %q: %q", want, refusal)
			}
		}
		for _, bound := range []string{goFile, applianceGo} {
			if strings.Contains(refusal, bound) {
				t.Errorf("bound file %q was unexpectedly refused: %q", bound, refusal)
			}
		}
	})

	t.Run("After read errors fail closed", func(t *testing.T) {
		readErr := errors.New("boom reading blob")
		base := multiFileChange(
			root,
			map[string]string{archPage: "# Widget\n"},
			map[string]string{
				archPage: decisionsPageWith(decisionRow),
				goFile:   "package widget\n",
			},
			[]string{archPage, goFile},
		)
		base.After = func(p string) (string, bool, error) {
			if p == goFile {
				return "", false, readErr
			}
			return decisionsPageWith(decisionRow), true, nil
		}
		_, err := check.Judge(base)
		if !errors.Is(err, readErr) {
			t.Fatalf("Judge error = %v, want %v", err, readErr)
		}
	})

	t.Run("commit without new decision row skips binding check", func(t *testing.T) {
		existing := decisionsPageWith(decisionRow)
		change := multiFileChange(
			root,
			map[string]string{archPage: existing},
			map[string]string{
				archPage: strings.Replace(existing, "JSON.", "JSON, framed.", 1),
				goFile:   "// Design: docs/architecture/other.md -- other\npackage widget\n",
			},
			[]string{archPage, goFile},
		)
		refusal, err := check.Judge(change)
		if err != nil {
			t.Fatalf("Judge: %v", err)
		}
		if refusal != "" {
			t.Errorf("commit adding no decision row was refused: %q", refusal)
		}
	})
}
