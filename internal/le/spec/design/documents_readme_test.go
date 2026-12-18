// VALIDATES: `le spec design documents` and `DerivedPages` derive each
// declared subsystem's enclosing README.md and dedicated primary
// docs/architecture/ design document while keeping OwesRow true only when a
// derived page carries a ## Design decisions row (spec-docs-read-before-authoring,
// AC-13).
// PREVENTS: a spec declaring a subsystem whose architecture doc has no
// ## Design decisions section omitting its README.md and primary design doc
// from derivation, or forcing boilerplate table rows on decision-less pages.
package specdesign_test

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	specdesign "github.com/ze-software/ze/internal/le/spec/design"
	"github.com/ze-software/ze/internal/le/spec/design/designtest"
)

type derivedPageRow struct {
	Document    string   `json:"document"`
	DerivedFrom []string `json:"derived-from"`
	OwesRow     bool     `json:"owes-row"`
	Missing     bool     `json:"missing"`
}

type derivedDecisionRow struct {
	Document    string   `json:"document"`
	Decision    string   `json:"decision"`
	DerivedFrom []string `json:"derived-from"`
}

const (
	widgetSubsystemName      = "Widget"
	widgetSubsystemDir       = "internal/component/widget"
	widgetSubsystemSubpkgDir = "internal/component/widget/subpkg"
	widgetSubsystemReadme    = "internal/component/widget/README.md"
	widgetPrimaryDesignDoc   = "docs/architecture/widget/README.md"
	widgetPrimaryDecision    = "Widgets publish state through one snapshot"
	unrelatedSubsystemDir    = "internal/component/other"
	unrelatedSubsystemReadme = "internal/component/other/README.md"
	unrelatedPrimaryDoc      = "docs/architecture/other/README.md"
)

func gitAdd(t *testing.T, root string, paths ...string) {
	t.Helper()
	if err := designtest.Git(root, append([]string{"add", "--"}, paths...)...); err != nil {
		t.Fatal(err)
	}
}

func subsystemReadmeBody(name, dir, primaryDoc string) string {
	return "# " + name + " (" + dir + ")\n\n" +
		"Owns " + name + " logic.\n\n" +
		"## Primary design document (read first)\n\n" +
		"- `" + primaryDoc + "`\n\n" +
		"## What to read before editing\n\n" +
		"| Document | Why |\n|---|---|\n" +
		"| `" + widgetDoor + "` | platform boundaries |\n\n" +
		"## Packages here\n\n" +
		"- `" + dir + "` - core package\n"
}

func decodeDerivedPages(t *testing.T, rows owedRows) []derivedPageRow {
	t.Helper()
	var pages []derivedPageRow
	if err := json.Unmarshal(rows.Pages, &pages); err != nil {
		t.Fatalf("unmarshal derived pages: %v", err)
	}
	return pages
}

func decodeDerivedDecisions(t *testing.T, rows owedRows) []derivedDecisionRow {
	t.Helper()
	if string(rows.Decisions) == "null" {
		return nil
	}
	var decisions []derivedDecisionRow
	if err := json.Unmarshal(rows.Decisions, &decisions); err != nil {
		t.Fatalf("unmarshal derived decisions: %v", err)
	}
	return decisions
}

func findDerivedPage(pages []derivedPageRow, doc string) (derivedPageRow, bool) {
	for _, page := range pages {
		if page.Document == doc {
			return page, true
		}
	}
	return derivedPageRow{}, false
}

// TestSpecDesignDerivesSubsystemPrimaryDoc validates AC-13 of
// spec-docs-read-before-authoring. Method: run `documents` and `DerivedPages`
// over a spec declaring `internal/component/widget` (and a nested subpackage) <!-- doc-links: ignore (synthetic path of this test fixture, which exists only in its temporary checkout) -->
// beside an unrelated subsystem, checking both decision-less and
// decision-bearing primary design docs as well as catch-all core-design.md
// rejection.
func TestSpecDesignDerivesSubsystemPrimaryDoc(t *testing.T) {
	const (
		unrelatedCode = unrelatedSubsystemDir + "/other.go"
		coreCatchAll  = "docs/architecture/core-design.md"
		subpkgCode    = widgetSubsystemSubpkgDir + "/helper.go"
	)
	specForDir := func(dir string) string {
		return strings.Replace(
			widgetSpecText,
			"## Files to Modify\n- `"+widgetCode+"` - render in the surface\n",
			"## Subsystems changed\n- `"+dir+"` - render in the surface\n",
			1,
		)
	}

	t.Run("primary design doc without Design decisions keeps OwesRow false", func(t *testing.T) {
		root := trackedWidgetRoot(t, widgetCode)
		specText := specForDir(widgetSubsystemDir)
		writeTree(t, root, map[string]string{
			widgetSubsystemReadme:    subsystemReadmeBody(widgetSubsystemName, widgetSubsystemDir, widgetPrimaryDesignDoc),
			widgetPrimaryDesignDoc:   "# Widget Architecture\n\nDetailed architecture prose with no Design decisions table.\n",
			unrelatedCode:            "package other\n",
			unrelatedSubsystemReadme: subsystemReadmeBody("Other", unrelatedSubsystemDir, unrelatedPrimaryDoc),
			unrelatedPrimaryDoc:      "# Other Architecture\n\nUnrelated subsystem design.\n",
			dirsSpec:                 specText,
		})
		gitAdd(t, root, widgetSubsystemReadme, unrelatedCode, unrelatedSubsystemReadme)

		rows := documentsOf(t, dirsSpec)
		pages := decodeDerivedPages(t, rows)
		decisions := decodeDerivedDecisions(t, rows)

		readmeRow, found := findDerivedPage(pages, widgetSubsystemReadme)
		if !found {
			t.Fatalf("derived pages omitted %s: %+v", widgetSubsystemReadme, pages)
		}
		wantReadmeReason := "the subsystem README covering " + widgetSubsystemDir
		if !slices.Contains(readmeRow.DerivedFrom, wantReadmeReason) {
			t.Errorf("%s DerivedFrom = %q, want %q", widgetSubsystemReadme, readmeRow.DerivedFrom, wantReadmeReason)
		}
		if readmeRow.OwesRow {
			t.Errorf("%s OwesRow = true, want false when it has no Design decisions", widgetSubsystemReadme)
		}

		primaryRow, found := findDerivedPage(pages, widgetPrimaryDesignDoc)
		if !found {
			t.Fatalf("derived pages omitted %s: %+v", widgetPrimaryDesignDoc, pages)
		}
		wantPrimaryReason := "the primary design document of " + widgetSubsystemDir + " (" + widgetSubsystemReadme + ")"
		if !slices.Contains(primaryRow.DerivedFrom, wantPrimaryReason) {
			t.Errorf("%s DerivedFrom = %q, want %q", widgetPrimaryDesignDoc, primaryRow.DerivedFrom, wantPrimaryReason)
		}
		if primaryRow.OwesRow {
			t.Errorf("%s OwesRow = true, want false when it has no Design decisions", widgetPrimaryDesignDoc)
		}
		for _, decision := range decisions {
			if decision.Document == widgetPrimaryDesignDoc {
				t.Errorf("unexpected decision for decision-less %s: %+v", widgetPrimaryDesignDoc, decision)
			}
		}

		if _, found := findDerivedPage(pages, unrelatedSubsystemReadme); found {
			t.Errorf("unrelated %s appeared in derived pages: %+v", unrelatedSubsystemReadme, pages)
		}
		if _, found := findDerivedPage(pages, unrelatedPrimaryDoc); found {
			t.Errorf("unrelated %s appeared in derived pages: %+v", unrelatedPrimaryDoc, pages)
		}

		derivedList, err := specdesign.DerivedPages(root, dirsSpec, specText)
		if err != nil {
			t.Fatalf("DerivedPages: %v", err)
		}
		var derivedDocs []string
		for _, page := range derivedList {
			derivedDocs = append(derivedDocs, page.Document)
		}
		if !slices.Contains(derivedDocs, widgetSubsystemReadme) {
			t.Errorf("DerivedPages omitted %s: %q", widgetSubsystemReadme, derivedDocs)
		}
		if !slices.Contains(derivedDocs, widgetPrimaryDesignDoc) {
			t.Errorf("DerivedPages omitted %s: %q", widgetPrimaryDesignDoc, derivedDocs)
		}
	})

	t.Run("primary design doc with Design decisions sets OwesRow true and lists decision", func(t *testing.T) {
		root := trackedWidgetRoot(t, widgetCode)
		specText := specForDir(widgetSubsystemDir)
		primaryWithDecisions := "# Widget Architecture\n\n## Design decisions\n\n" +
			"| Decision | It forbids | Source | Date |\n|---|---|---|---|\n" +
			"| " + widgetPrimaryDecision + " | Multiple uncoordinated snapshots | " + widgetRecord + " | 2026-12-13 |\n"
		writeTree(t, root, map[string]string{
			widgetSubsystemReadme:    subsystemReadmeBody(widgetSubsystemName, widgetSubsystemDir, widgetPrimaryDesignDoc),
			widgetPrimaryDesignDoc:   primaryWithDecisions,
			unrelatedCode:            "package other\n",
			unrelatedSubsystemReadme: subsystemReadmeBody("Other", unrelatedSubsystemDir, unrelatedPrimaryDoc),
			unrelatedPrimaryDoc: "# Other Architecture\n\n## Design decisions\n\n" +
				"| Decision | It forbids | Source | Date |\n|---|---|---|---|\n" +
				"| Unrelated decision | Unrelated behavior | " + widgetRecord + " | 2026-12-13 |\n",
			dirsSpec: specText,
		})
		gitAdd(t, root, widgetSubsystemReadme, unrelatedCode, unrelatedSubsystemReadme)

		rows := documentsOf(t, dirsSpec)
		pages := decodeDerivedPages(t, rows)
		decisions := decodeDerivedDecisions(t, rows)

		primaryRow, found := findDerivedPage(pages, widgetPrimaryDesignDoc)
		if !found {
			t.Fatalf("derived pages omitted %s: %+v", widgetPrimaryDesignDoc, pages)
		}
		if !primaryRow.OwesRow {
			t.Errorf("%s OwesRow = false, want true when it carries a Design decisions row", widgetPrimaryDesignDoc)
		}
		foundDecision := false
		for _, decision := range decisions {
			if decision.Document != widgetPrimaryDesignDoc {
				continue
			}
			if decision.Decision == widgetPrimaryDecision {
				foundDecision = true
				break
			}
		}
		if !foundDecision {
			t.Errorf("derived decisions missing %q from %s: %+v", widgetPrimaryDecision, widgetPrimaryDesignDoc, decisions)
		}
		if _, found := findDerivedPage(pages, unrelatedPrimaryDoc); found {
			t.Errorf("unrelated %s appeared in derived pages: %+v", unrelatedPrimaryDoc, pages)
		}
	})

	t.Run("nested subpackage walks up to subsystem README and catch-all core-design.md is ignored", func(t *testing.T) {
		root := trackedWidgetRoot(t, widgetCode)
		specText := specForDir(widgetSubsystemSubpkgDir)
		writeTree(t, root, map[string]string{
			subpkgCode:            "package subpkg\n",
			widgetSubsystemReadme: subsystemReadmeBody(widgetSubsystemName, widgetSubsystemDir, coreCatchAll),
			coreCatchAll:          "# Core Design\n\nCatch-all document.\n",
			dirsSpec:              specText,
		})
		gitAdd(t, root, subpkgCode, widgetSubsystemReadme)

		rows := documentsOf(t, dirsSpec)
		pages := decodeDerivedPages(t, rows)

		readmeRow, found := findDerivedPage(pages, widgetSubsystemReadme)
		if !found {
			t.Fatalf("nested subpackage omitted enclosing %s: %+v", widgetSubsystemReadme, pages)
		}
		wantReadmeReason := "the subsystem README covering " + widgetSubsystemSubpkgDir
		if !slices.Contains(readmeRow.DerivedFrom, wantReadmeReason) {
			t.Errorf("%s DerivedFrom = %q, want %q", widgetSubsystemReadme, readmeRow.DerivedFrom, wantReadmeReason)
		}
		if _, found := findDerivedPage(pages, coreCatchAll); found {
			t.Errorf("catch-all %s must not be derived as primary design doc: %+v", coreCatchAll, pages)
		}
	})
}
