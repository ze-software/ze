// VALIDATES: `./le doc consistency` judges the `## Facts` section of every page
// under docs/architecture/, whether or not a // Design: header names it, and of
// every other page a header names: its columns, one heading, no empty table,
// and each cell rule of docs/architecture/README.md, "Page format".
// PREVENTS: a fact a design rests on recorded with no source a reader can
// follow, or with no word on whether anybody checked it.
package docconsistency

import (
	"strings"
	"testing"
)

// The facts fixture: a design page no // Design: header names, and the
// repository file its rows cite.
const (
	factsPage   = "docs/architecture/appliance/board.md"
	factsRecord = "internal/appliance/board.go"
)

// factRow is the one well-formed fact row of the fixture page.
const factRow = "| The board boots in legacy BIOS mode | " + factsRecord +
	" | verified: read the boot log of the unit | 2026-11-28 |\n"

// factsPageWith is the fixture page whose Facts section holds rows.
func factsPageWith(rows string) string {
	return "# Board\n\n## Facts\n\n| Fact | Source | Status | Date |\n|---|---|---|---|\n" +
		rows + "\n## Wire format\n\nNone.\n"
}

// factWith is one fact row of the four cells given.
func factWith(fact, source, status, date string) string {
	return "| " + fact + " | " + source + " | " + status + " | " + date + " |\n"
}

// TestFactsSectionJudged is the wiring row "`./le doc consistency` over a page
// with a malformed Facts section". Method: one tree per case, the page under
// docs/architecture/ named by no header; each rule broken is a facts error on
// the page, and each accepted form is none.
func TestFactsSectionJudged(t *testing.T) {
	const (
		fact     = "The board boots in legacy BIOS mode"
		verified = "verified: read the boot log of the unit"
		date     = "2026-11-28"
		upstream = "https://github.com/opencomputeproject/onie"
	)
	for _, tc := range []struct {
		name  string
		page  string
		error bool
	}{
		{"a well-formed row", factsPageWith(factRow), false},
		{"no section at all", "# Board\n\n## Wire format\n\nNone.\n", false},
		{"the format shown in a fence", "# Board\n\n```\n## Facts\n```\n", false},
		{"an external source", factsPageWith(factWith(fact, upstream+" 2024.08 installer/exec_installer run_installer", verified, date)), false},
		{"a repository path and its function", factsPageWith(factWith(fact, "`"+factsRecord+"` `Boot`", verified, date)), false},
		{"a repository directory", factsPageWith(factWith(fact, "internal/appliance", verified, date)), false},
		{"two sources", factsPageWith(factWith(fact, factsRecord+", "+upstream+" 2024.08 init.d/makedev.sh", verified, date)), false},
		{"a commit the repository holds", factsPageWith(factWith(fact, "COMMIT", verified, date)), false},
		{"an unverified fact with what settles it", factsPageWith(factWith(fact, factsRecord, "unverified: show boot on the unit settles it", date)), false},
		{"the wrong columns", "# Board\n\n## Facts\n\n| Fact | Source | Date |\n|---|---|---|\n" + factRow, true},
		{"no separator row", "# Board\n\n## Facts\n\n| Fact | Source | Status | Date |\n" + factRow + factRow, true},
		{"the heading twice", factsPageWith(factRow) + "\n## Facts\n\nMore.\n", true},
		{"a heading with no row", factsPageWith(""), true},
		{"an empty Fact", factsPageWith(factWith("", factsRecord, verified, date)), true},
		{"an empty Source", factsPageWith(factWith(fact, "", verified, date)), true},
		{"a Source under tmp", factsPageWith(factWith(fact, "tmp/notes.md", verified, date)), true},
		{"a Source leaving the checkout", factsPageWith(factWith(fact, "../outside.md", verified, date)), true},
		{"a Source naming no file", factsPageWith(factWith(fact, "internal/appliance/absent.go", verified, date)), true},
		{"a bare upstream file name", factsPageWith(factWith(fact, "`exec_installer`", verified, date)), true},
		{"a URL with no revision", factsPageWith(factWith(fact, upstream, verified, date)), true},
		{"a URL with no file or function", factsPageWith(factWith(fact, upstream+" 2024.08", verified, date)), true},
		{"a URL with no host", factsPageWith(factWith(fact, "https:///onie 2024.08 installer/exec_installer", verified, date)), true},
		{"a commit the repository lacks", factsPageWith(factWith(fact, "0123456789abcdef0123456789abcdef01234567", verified, date)), true},
		{"a Status of neither form", factsPageWith(factWith(fact, factsRecord, "checked", date)), true},
		{"verified with no how", factsPageWith(factWith(fact, factsRecord, "verified:", date)), true},
		{"unverified with nothing that settles it", factsPageWith(factWith(fact, factsRecord, "unverified:  ", date)), true},
		{"a Date not YYYY-MM-DD", factsPageWith(factWith(fact, factsRecord, verified, "2026/11/28")), true},
		{"a row of three cells", factsPageWith("| " + fact + " | " + factsRecord + " | " + verified + " |\n"), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			caseRoot := t.TempDir()
			commit := fixtureCommit(t, caseRoot)
			writeDecisionsTree(t, caseRoot, map[string]string{
				factsPage:   strings.ReplaceAll(tc.page, "COMMIT", commit),
				factsRecord: "package appliance\n",
			})
			report := Check(caseRoot)
			if got := findingFor(report, "facts", factsPage); got != tc.error {
				t.Errorf("facts error = %v, want %v: %#v", got, tc.error, report.Findings)
			}
		})
	}
}

// TestFactsOnADesignPageOutsideArchitecture pins the second half of the page
// set: a page a // Design: header names is judged wherever it lives. Method: a
// header names a page under docs/contributing/ whose Facts row has no Source;
// it is a facts error on that page.
func TestFactsOnADesignPageOutsideArchitecture(t *testing.T) {
	const page = "docs/contributing/board.md"
	root := t.TempDir()
	writeDecisionsTree(t, root, map[string]string{
		"internal/appliance/board.go": "// Design: " + page + " -- the board\n\npackage appliance\n",
		page:                          factsPageWith(factWith("The board boots in BIOS mode", "", "verified: the boot log", "2026-11-28")),
	})
	if report := Check(root); !findingFor(report, "facts", page) {
		t.Errorf("no facts error for the row with no Source on %s: %#v", page, report.Findings)
	}
}

// TestFactSourceRefusalNamesTheForms pins what an author reads when a Source
// names an upstream file by its bare name, the form research notes write.
// Method: judge such a row; the problem names the three forms a Source takes,
// the external one with its URL, revision and file or function.
func TestFactSourceRefusalNamesTheForms(t *testing.T) {
	root := t.TempDir()
	section := ParseFacts(factsPageWith(factWith("ONIE runs the file", "exec_installer", "verified: read it", "2026-11-28")))
	if len(section.Rows) != 1 {
		t.Fatalf("parsed %d rows, want 1: %#v", len(section.Rows), section)
	}
	problems := JudgeFactRow(root, section.Rows[0])
	if len(problems) != 1 {
		t.Fatalf("problems = %#v, want one", problems)
	}
	for _, want := range []string{`"exec_installer"`, "repository root", "commit", "URL", "revision", "file or function"} {
		if !strings.Contains(problems[0].Text, want) {
			t.Errorf("the refusal does not name %q: %q", want, problems[0].Text)
		}
	}
}

// TestFactVerification pins the typed reading of a Status cell, which the spec
// check asks rather than matching the text itself. Method: each form answers
// its value, and a cell of neither form answers the unspecified zero.
func TestFactVerification(t *testing.T) {
	for status, want := range map[string]FactStatus{
		"verified: read the log":            FactVerified,
		"unverified: the unit settles it":   FactUnverified,
		"Verified: read the log":            FactStatusUnspecified,
		"verified":                          FactStatusUnspecified,
		"verified:":                         FactStatusUnspecified,
		"checked":                           FactStatusUnspecified,
		"unverified:   ":                    FactStatusUnspecified,
		" unverified : the unit settles it": FactUnverified,
	} {
		row := FactRow{Status: strings.TrimSpace(status)}
		if got := row.Verification(); got != want {
			t.Errorf("Verification of %q = %v, want %v", status, got, want)
		}
	}
}
