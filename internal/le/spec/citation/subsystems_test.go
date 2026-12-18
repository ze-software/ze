// VALIDATES: a spec's ## Subsystems changed section declares directories
// (SpecSubsystemDirs), each directory expands to the source files git tracks
// under it (SpecSubsystemSources), and the anchor audit reads those files
// without blocking on them.
// PREVENTS: a spec written from the current template owing no page because it
// names no file, a checklist line or a file another session has not added
// read as part of the spec's change, and a failed git query read as a
// directory with no file.
package speccitation

import (
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// subsystemsSpec declares two directories, one written with a trailing slash
// and declared twice, under a section that also holds prose, a bullet with no
// span and a checklist subsection; a Files to Modify section follows.
const subsystemsSpec = "# Spec: x\n\n## Subsystems changed\n\nThe change lies in two places.\n\n" +
	"- `internal/le/spec/design/` - the derivation, as `internal/le/doc/index` anchors it\n" +
	"- the reader in `internal/le/spec/citation`, beside the bullets\n" +
	"- `internal/le/spec/design` - named again\n" +
	"- no path at all\n" +
	"`internal/not/a/bullet`\n\n" + // <!-- doc-links: ignore (synthetic path of this test fixture, which exists only in its temporary checkout) -->
	"### Integration Checklist\n\n- [ ] `docs/contributing/spec-workflow.md` updated\n\n" +
	"## Files to Modify\n\n- `internal/old/file.go` - a file section of an older spec\n" // <!-- doc-links: ignore (synthetic path of this test fixture, which exists only in its temporary checkout) -->

// TestSpecSubsystemDirsReadsTheFirstSpanOfEachBullet pins the shared
// contract. Method: subsystemsSpec answers its two directories in order,
// without the trailing slash or the repetition, and nothing of its prose, its
// checklist or its file section; a spec with no such section answers none.
func TestSpecSubsystemDirsReadsTheFirstSpanOfEachBullet(t *testing.T) {
	want := []string{"internal/le/spec/design", "internal/le/spec/citation"}
	if got := SpecSubsystemDirs(subsystemsSpec); !slices.Equal(got, want) {
		t.Errorf("SpecSubsystemDirs = %q, want %q", got, want)
	}
	if got := SpecSubsystemDirs("## Files to Modify\n\n- `internal/old/file.go` - x\n"); len(got) != 0 { // <!-- doc-links: ignore (synthetic path of this test fixture, which exists only in its temporary checkout) -->
		t.Errorf("a spec with no %s section declared %q", SubsystemsHeading, got)
	}
}

// subsystemGit runs one git command of a fixture in root.
func subsystemGit(t *testing.T, root string, args ...string) {
	t.Helper()
	full := append([]string{"-C", root, "-c", "user.email=fixture@example.invalid", "-c", "user.name=fixture"}, args...)
	out, err := exec.CommandContext(t.Context(), "git", full...).CombinedOutput() //nolint:gosec // fixed binary, the fixture's own arguments
	if err != nil {
		t.Fatalf("git %q: %v: %s", args, err, out)
	}
}

// trackedTree lays files out under a fresh repository and adds tracked to its
// index.
func trackedTree(t *testing.T, files map[string]string, tracked ...string) string {
	t.Helper()
	root := citationTree(t, files)
	subsystemGit(t, root, "init", "-q")
	subsystemGit(t, root, append([]string{"add", "--"}, tracked...)...)
	return root
}

// TestSpecSubsystemSourcesListsTrackedSourceFiles pins the expansion. Method:
// a repository tracks two source files under internal/widget, a page there
// and a file of the sibling internal/widgets, and holds an untracked source
// file under internal/widget; a spec declaring internal/widget and the absent
// internal/gadget answers the two tracked source files and the page for the
// first and no file for the second.
func TestSpecSubsystemSourcesListsTrackedSourceFiles(t *testing.T) {
	root := trackedTree(t, map[string]string{
		"internal/widget/widget.go":    "package widget\n",
		"internal/widget/deep/deep.go": "package deep\n",
		"internal/widget/README.md":    "# Widget\n",
		"internal/widget/new.go":       "package widget\n",
		"internal/widgets/other.go":    "package widgets\n",
	}, "internal/widget/widget.go", "internal/widget/deep/deep.go", "internal/widget/README.md", "internal/widgets/other.go")
	spec := "## Subsystems changed\n\n- `internal/widget` - render\n- `internal/gadget` - created\n" // <!-- doc-links: ignore (synthetic path of this test fixture, which exists only in its temporary checkout) -->
	got, err := SpecSubsystemSources(root, spec)
	if err != nil {
		t.Fatalf("SpecSubsystemSources: %v", err)
	}
	want := []SubsystemSources{
		{
			Directory: "internal/widget", Files: []string{"internal/widget/deep/deep.go", "internal/widget/widget.go"},
			Pages: []string{"internal/widget/README.md"},
		},
		{Directory: "internal/gadget"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("SpecSubsystemSources = %#v, want %#v", got, want)
	}
}

// TestSpecSubsystemDirsCanonicalisesEachSpelling pins the spelling git
// ls-files prints. Method: one directory written five ways (a leading ./, a
// trailing slash, both, a climb that comes back, and plainly) declares it
// once, and the tracked files under it are found for the spellings a reader
// compares as strings; before the fix a leading ./ matched no path git lists.
func TestSpecSubsystemDirsCanonicalisesEachSpelling(t *testing.T) {
	spec := "## Subsystems changed\n\n- `./internal/widget` - a\n- `internal/widget/` - b\n- `./internal/widget/` - c\n" + // <!-- doc-links: ignore (synthetic path of this test fixture, which exists only in its temporary checkout) -->
		"- `internal/gadget/../widget` - d\n- `internal/widget` - e\n" // <!-- doc-links: ignore (synthetic path of this test fixture, which exists only in its temporary checkout) -->
	if got := SpecSubsystemDirs(spec); !slices.Equal(got, []string{"internal/widget"}) {
		t.Errorf("SpecSubsystemDirs = %q, want the one directory internal/widget", got)
	}
	root := trackedTree(t, map[string]string{"internal/widget/widget.go": "package widget\n"}, "internal/widget/widget.go")
	got, err := SpecSubsystemSources(root, "## Subsystems changed\n\n- `./internal/widget` - render\n")
	if err != nil {
		t.Fatalf("SpecSubsystemSources: %v", err)
	}
	want := []SubsystemSources{{Directory: "internal/widget", Files: []string{"internal/widget/widget.go"}}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("SpecSubsystemSources of ./internal/widget = %#v, want %#v", got, want)
	}
}

// TestSpecSubsystemSourcesRefusesWhatNamesNoDirectory pins the refusals that
// replace a silently empty derivation. Method: in a repository tracking
// internal/widget, each spelling no checkout path can take (absolute, a climb
// out of the repository, the root itself, a blank) and a misspelled directory
// whose parent does not exist are an error naming the directory and a fix;
// a new package under the existing internal/ is not.
func TestSpecSubsystemSourcesRefusesWhatNamesNoDirectory(t *testing.T) {
	root := trackedTree(t, map[string]string{"internal/widget/widget.go": "package widget\n"}, "internal/widget/widget.go")
	for name, declared := range map[string]string{
		"absolute":                "/internal/widget",
		"climbing out":            "../widget",
		"the root":                "./",
		"a blank":                 "internal/wid get",
		"a misspelled parent":     "internl/widget/sub",
		"a misspelled subtree":    "internal/widgte/deep",
		"a parent that is a file": "internal/widget/widget.go/x",
	} {
		t.Run(name, func(t *testing.T) {
			got, err := SpecSubsystemSources(root, "## Subsystems changed\n\n- `"+declared+"` - render\n")
			if err == nil {
				t.Fatalf("`%s` answered %#v and no error", declared, got)
			}
			if !strings.Contains(err.Error(), "fix: ") {
				t.Errorf("the refusal of `%s` names no fix: %v", declared, err)
			}
		})
	}
	got, err := SpecSubsystemSources(root, "## Subsystems changed\n\n- `internal/gadget` - created\n") // <!-- doc-links: ignore (synthetic path of this test fixture, which exists only in its temporary checkout) -->
	if err != nil {
		t.Fatalf("a new package under an existing directory was refused: %v", err)
	}
	if want := []SubsystemSources{{Directory: "internal/gadget"}}; !reflect.DeepEqual(got, want) {
		t.Errorf("SpecSubsystemSources = %#v, want %#v", got, want)
	}
}

// TestSpecSubsystemBulletsCountsThePathList pins what the subsystems check
// reads to refuse a bullet of two directories. Method: a bullet whose path
// list holds two slash spans answers both, one whose second span is in its
// description answers one, and the directory is the first span either way. A
// slashless span after the directory (`Peer`, a symbol) is no second path;
// before the fix BulletPaths read it as reactor/Peer and the bullet was
// refused. A bullet opening with prose answers every slash span from its
// declared one on; before the fix BulletPaths answered nothing for it, since
// the item does not open with a back quote, and the second directory went
// unrefused and underived.
func TestSpecSubsystemBulletsCountsThePathList(t *testing.T) {
	spec := "## Subsystems changed\n\n- `internal/a`, `internal/b` - both\n- `internal/c` - as `internal/d` does\n" + // <!-- doc-links: ignore (synthetic path of this test fixture, which exists only in its temporary checkout) -->
		"- `internal/component/bgp/reactor`, where `Peer` lives\n" +
		"- The reactor and wire: `internal/component/bgp/reactor`, `internal/component/bgp/wire`\n" // <!-- doc-links: ignore (synthetic path of this test fixture, which exists only in its temporary checkout) -->
	want := []SubsystemBullet{
		{Span: "internal/a", Directory: "internal/a", Paths: []string{"internal/a", "internal/b"}},
		{Span: "internal/c", Directory: "internal/c", Paths: []string{"internal/c"}},
		{Span: "internal/component/bgp/reactor", Directory: "internal/component/bgp/reactor",
			Paths: []string{"internal/component/bgp/reactor"}},
		{Span: "internal/component/bgp/reactor", Directory: "internal/component/bgp/reactor",
			Paths: []string{"internal/component/bgp/reactor", "internal/component/bgp/wire"}},
	}
	if got := SpecSubsystemBullets(spec); !reflect.DeepEqual(got, want) {
		t.Errorf("SpecSubsystemBullets = %#v, want %#v", got, want)
	}
}

// TestSpecSubsystemSourcesRefusesAnUnreadableIndex pins the refusal and the
// guard beside it. Method: in a directory git does not hold, with the
// repository search stopped at it, a spec declaring a directory is an error,
// never a directory with no file, and a spec with only file sections answers
// nothing with no error, since it runs no git.
func TestSpecSubsystemSourcesRefusesAnUnreadableIndex(t *testing.T) {
	root := citationTree(t, map[string]string{"internal/widget/widget.go": "package widget\n"})
	t.Setenv("GIT_CEILING_DIRECTORIES", filepath.Dir(root))
	if got, err := SpecSubsystemSources(root, "## Subsystems changed\n\n- `internal/widget` - render\n"); err == nil { // <!-- doc-links: ignore (synthetic path of this test fixture, which exists only in its temporary checkout) -->
		t.Errorf("a checkout with no git index answered %#v and no error", got)
	}
	got, err := SpecSubsystemSources(root, "## Files to Modify\n\n- `internal/widget/widget.go` - render\n") // <!-- doc-links: ignore (synthetic path of this test fixture, which exists only in its temporary checkout) -->
	if err != nil {
		t.Fatalf("a spec with only file sections ran git: %v", err)
	}
	if got != nil {
		t.Errorf("a spec with only file sections answered %#v", got)
	}
}

// TestAnchorAuditAdvisesOnTheFilesOfADeclaredDirectory pins that the audit
// reads a new-form spec's files and blocks on none of them. Method: a spec
// declaring internal/x, whose tracked x.go declares docs/x.md and is anchored
// by docs/y.md, names neither page; the audit lists x.go, reports docs/x.md as
// an advisory subsystem owner and docs/y.md as a mention, and no owner.
func TestAnchorAuditAdvisesOnTheFilesOfADeclaredDirectory(t *testing.T) {
	const spec = "plan/post-release/engineering/spec-a.md"
	root := trackedTree(t, map[string]string{
		"docs/x.md":       "# X\n",
		"docs/y.md":       "<!-- source: internal/x/x.go -- X -->\n",
		"internal/x/x.go": "// Design: docs/x.md -- x\npackage x\n",
		spec:              "## Subsystems changed\n\n- `internal/x` - x\n", // <!-- doc-links: ignore (synthetic path of this test fixture, which exists only in its temporary checkout) -->
	}, "internal/x/x.go")
	report, err := AuditAnchors(root, spec)
	if err != nil {
		t.Fatalf("AuditAnchors: %v", err)
	}
	if !slices.Equal(report.Files, []string{"internal/x/x.go"}) {
		t.Errorf("Files = %q, want the tracked file under the declared directory", report.Files)
	}
	if len(report.Owners) != 0 {
		t.Errorf("Owners = %#v, want none: a spec that names no file is not blocked", report.Owners)
	}
	wantAdvisory := []AnchorFinding{{Document: "docs/x.md", Sources: []string{"internal/x/x.go"}}}
	if !reflect.DeepEqual(report.SubsystemOwners, wantAdvisory) {
		t.Errorf("SubsystemOwners = %#v, want %#v", report.SubsystemOwners, wantAdvisory)
	}
	wantMentions := []AnchorFinding{{Document: "docs/y.md", Sources: []string{"internal/x/x.go"}}}
	if !reflect.DeepEqual(report.Mentions, wantMentions) {
		t.Errorf("Mentions = %#v, want %#v", report.Mentions, wantMentions)
	}
}
