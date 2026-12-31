// VALIDATES: specSubsystemRefusal refuses a carried release spec whose
// Subsystem row is missing, empty, repeated, unknown or names a component
// after the release, a carried post-release spec whose row is missing (a
// catalog list naming it included), empty, repeated or unknown, a spec
// declared both by a row and by a catalog list, a move into the release
// without the row, and a catalog edit that orphans a spec it does not carry;
// it admits a post-release spec naming a release component or one after the
// release, and a proposal with no row; and a spec edit that only adds the row
// owes no Existing Mechanisms section.
// PREVENTS: a release spec landing with no component, which the homepage
// countdown could not count, a post-release spec landing without the
// component the next release's objective counts it in, and the row backfill
// tripping the mechanisms gate.
package commit

import (
	"strings"
	"testing"
)

const subsystemCatalog = `{
  "quarter": "2026-10-01",
  "release": [
    {"id": "bgp", "short": "BGP", "title": "BGP", "specs": ["listed-later"]},
    {"id": "bmp", "short": "BMP", "title": "BGP Monitoring Protocol", "specs": []}
  ],
  "after": [{"id": "fleet", "short": "Fleet", "title": "Fleet", "note": "after", "specs": []}]
}
`

// subsystemSpec is a skeleton spec with the given header rows after Status.
func subsystemSpec(rows string) string {
	return "# Spec: widget\n\n| Field | Value |\n|---|---|\n| Status | skeleton |\n" + rows + "\n## Task\n\nwork\n"
}

// subsystemRepository is a Ze checkout whose HEAD holds the catalog and, at
// each path given, the text given.
func subsystemRepository(t *testing.T, committed map[string]string) string {
	t.Helper()
	root := newCommitRepository(t)
	committed["website/data/release-components.json"] = subsystemCatalog
	for path, text := range committed {
		writeCommitFixture(t, root, path, text)
		runCommitGit(t, root, "add", "--", path)
	}
	runCommitGit(t, root, "-c", "user.email=t@t", "-c", "user.name=t", "-c", "commit.gpgsign=false", "commit", "-q", "-m", "catalog")
	return root
}

func TestCommitRefusesAReleaseSpecWithoutAKnownSubsystem(t *testing.T) {
	root := subsystemRepository(t, map[string]string{})
	spec := "plan/release/fixes/spec-widget.md"
	post := "plan/post-release/features/spec-listed-later.md"
	other := "plan/post-release/features/spec-other.md"
	cases := []struct {
		name, path, rows, refusal string
	}{
		{"missing", spec, "", "has no Subsystem row"},
		{"empty", spec, "| Subsystem |  |\n", "has an empty Subsystem row"},
		{"repeated", spec, "| Subsystem | bgp |\n| Subsystem | bmp |\n", "has 2 Subsystem rows"},
		{"unknown", spec, "| Subsystem | bfd |\n", "names bfd in its Subsystem row, which website/data/release-components.json does not hold"},
		{"after-the-release", spec, "| Subsystem | fleet |\n", "a component that comes after the first release"},
		{"declared-twice", post, "| Subsystem | bmp |\n", "declares its component twice"},
		{"known", spec, "| Subsystem | bgp |\n", ""},
		{"post-release-missing", other, "", "has no Subsystem row"},
		{"post-release-listed-missing", post, "", "still lists it under bgp"},
		{"post-release-empty", other, "| Subsystem |  |\n", "has an empty Subsystem row"},
		{"post-release-repeated", other, "| Subsystem | bgp |\n| Subsystem | fleet |\n", "has 2 Subsystem rows"},
		{"post-release-unknown", other, "| Subsystem | bfd |\n", "names bfd in its Subsystem row, which website/data/release-components.json does not hold"},
		{"post-release-release-row", other, "| Subsystem | bgp |\n", ""},
		{"post-release-after-row", "plan/post-release/features/spec-dataplane.md", "| Subsystem | fleet |\n", ""},
		{"proposal-undeclared", "plan/proposals/spec-idea.md", "", ""},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			writeCommitFixture(t, root, test.path, subsystemSpec(test.rows))
			err := specSubsystemRefusal(root, []string{test.path}, nil, nil, "HEAD")
			if test.refusal == "" {
				if err != nil {
					t.Fatalf("a spec declared once was refused:\n%v", err)
				}
				return
			}
			if err == nil {
				t.Fatalf("a spec with rows %q at %s was admitted", test.rows, test.path)
			}
			if !strings.Contains(err.Error(), test.refusal) || !strings.Contains(err.Error(), test.path) {
				t.Fatalf("the refusal does not name the spec and %q:\n%v", test.refusal, err)
			}
		})
	}
}

func TestCommitRefusesAMoveIntoReleaseWithoutTheRow(t *testing.T) {
	old := "plan/post-release/features/spec-widget.md"
	root := subsystemRepository(t, map[string]string{old: subsystemSpec("")})
	moved := "plan/release/fixes/spec-widget.md"
	writeCommitFixture(t, root, moved, subsystemSpec(""))
	err := specSubsystemRefusal(root, []string{moved, old}, []string{old}, nil, "HEAD")
	if err == nil || !strings.Contains(err.Error(), moved+" has no Subsystem row") {
		t.Fatalf("a move into the release with no Subsystem row was admitted: %v", err)
	}
	writeCommitFixture(t, root, moved, subsystemSpec("| Subsystem | bmp |\n"))
	if err := specSubsystemRefusal(root, []string{moved, old}, []string{old}, nil, "HEAD"); err != nil {
		t.Fatalf("a move into the release with its row was refused:\n%v", err)
	}
}

func TestCommitRefusesACatalogEditThatOrphansASpec(t *testing.T) {
	spec := "plan/release/fixes/spec-monitor.md"
	root := subsystemRepository(t, map[string]string{spec: subsystemSpec("| Subsystem | bmp |\n")})
	catalog := "website/data/release-components.json"
	if err := specSubsystemRefusal(root, []string{"docs/widget.md"}, nil, nil, "HEAD"); err != nil {
		t.Fatalf("a commit carrying no spec and no catalog was judged:\n%v", err)
	}
	dropped := strings.Replace(subsystemCatalog, `,
    {"id": "bmp", "short": "BMP", "title": "BGP Monitoring Protocol", "specs": []}`, "", 1)
	if dropped == subsystemCatalog {
		t.Fatal("the fixture catalog no longer holds the bmp component")
	}
	writeCommitFixture(t, root, catalog, dropped)
	err := specSubsystemRefusal(root, []string{catalog}, nil, nil, "HEAD")
	if err == nil || !strings.Contains(err.Error(), spec+" names bmp in its Subsystem row") {
		t.Fatalf("a catalog edit that orphans an untouched spec was admitted: %v", err)
	}
	listed := strings.Replace(subsystemCatalog, `"specs": []}
  ],`, `"specs": ["monitor"]}
  ],`, 1)
	writeCommitFixture(t, root, catalog, listed)
	err = specSubsystemRefusal(root, []string{catalog}, nil, nil, "HEAD")
	if err == nil || !strings.Contains(err.Error(), "declares its component twice") {
		t.Fatalf("a catalog edit that lists a spec carrying a row was admitted: %v", err)
	}
	if err := specSubsystemRefusal(root, nil, []string{catalog}, nil, "HEAD"); err == nil {
		t.Fatal("a commit removing the catalog was admitted")
	}
}

func TestRowOnlyEditOwesNoMechanismsSection(t *testing.T) {
	root := commitRenameBaseline(t, "old-name")
	old := "plan/post-release/engineering/spec-old-name.md"
	row := "| Status | in-progress |\n| Subsystem | bgp |\n"
	rowed := strings.Replace(renameFixtureSpec("old-name"), "| Status | in-progress |\n", row, 1)
	writeCommitFixture(t, root, old, rowed)
	if err := specMechanismsRefusal(root, []string{old}, nil, nil, "HEAD"); err != nil {
		t.Fatalf("an edit that only adds the Subsystem row owed the mechanisms section:\n%v", err)
	}
	moved := "plan/release/fixes/spec-old-name.md"
	writeCommitFixture(t, root, moved, strings.ReplaceAll(rowed, "plan/post-release/engineering/spec-old-name.md", moved))
	if err := specMechanismsRefusal(root, []string{moved, old}, []string{old}, nil, "HEAD"); err != nil {
		t.Fatalf("a move that adds the Subsystem row owed the mechanisms section:\n%v", err)
	}
	writeCommitFixture(t, root, old, rowed+"\nOne more acceptance criterion.\n")
	err := specMechanismsRefusal(root, []string{old}, nil, nil, "HEAD")
	if err == nil || !strings.Contains(err.Error(), "Missing required section: ## Existing Mechanisms -- "+old) {
		t.Fatalf("an edit that adds the row and prose was admitted: %v", err)
	}
	twice := strings.Replace(rowed, "| Subsystem | bgp |\n", "| Subsystem | bgp |\n| Subsystem | bmp |\n", 1)
	writeCommitFixture(t, root, old, twice)
	if err := specMechanismsRefusal(root, []string{old}, nil, nil, "HEAD"); err == nil {
		t.Fatal("an edit that adds two Subsystem rows was admitted as a row-only edit")
	}
}
