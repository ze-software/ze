// VALIDATES: spec-release-build AC-25 — GenerateChangelog emits one entry per
// news fragment added between the previous release tag and the current tag,
// grouped and sorted by topic, excludes earlier fragments and README.md, takes
// no lines from git commit subjects, refuses malformed fragments naming their
// path, and emits a single first-release line when no earlier tag exists.
// PREVENTS: leaking commit subjects into release notes, duplicating fragments
// from earlier releases, silently skipping broken fragments, or duplicating
// fragment parsing outside internal/le/commit/newsfragment.go.
package buildrelease

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/le/commit"
)

const (
	testChangelogPrevTag = "26.11.01"
	testChangelogTag     = "26.12.03"
	testTopicBGP         = "BGP"

	testTopicsJSON = `{
  "categories": ["routing", "operate", "platform"],
  "tags": {
    "BGP": "routing",
    "CLI": "operate",
    "Installer": "platform"
  }
}
`
)

func validFragmentBody(spec, topic, after string) string {
	return "---\n" +
		"spec: " + spec + "\n" +
		"topic: " + topic + "\n" +
		"---\n\n" +
		"## Before\n\nPrevious operator behavior for " + spec + ".\n\n" +
		"## After\n\n" + after + "\n\n" +
		"## Corrects\n\nnone\n\n" +
		"## Exposure\n\nnone\n\n" +
		"## Upstream\n\nnone\n\n" +
		"## Asked by\n\nnone\n"
}

type changelogGitRepo struct {
	t    *testing.T
	dir  string
	when time.Time
}

func newChangelogGitRepo(t *testing.T) *changelogGitRepo {
	t.Helper()
	r := &changelogGitRepo{
		t:    t,
		dir:  t.TempDir(),
		when: time.Date(2026, 11, 1, 10, 0, 0, 0, time.UTC),
	}
	r.git("init", "-b", "main")
	r.git("config", "user.name", "Ze Test")
	r.git("config", "user.email", "test@ze.invalid")
	r.git("config", "commit.gpgsign", "false")
	r.git("config", "tag.gpgsign", "false")
	r.writeFile(commit.NewsTopicsPath, testTopicsJSON)
	r.writeFile(commit.NewsFragmentReadme, "# News fragments\n")
	return r
}

func (r *changelogGitRepo) writeFile(relPath, content string) {
	r.t.Helper()
	full := filepath.Join(r.dir, filepath.FromSlash(relPath))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		r.t.Fatalf("mkdir %s: %v", relPath, err)
	}
	if err := os.WriteFile(full, []byte(content), 0o600); err != nil {
		r.t.Fatalf("write %s: %v", relPath, err)
	}
}

func (r *changelogGitRepo) git(args ...string) {
	r.t.Helper()
	r.when = r.when.Add(time.Minute)
	cmd := exec.CommandContext(r.t.Context(), "git", append([]string{"-C", r.dir}, args...)...)
	cmd.Env = append(
		os.Environ(),
		"GIT_AUTHOR_DATE="+r.when.Format(time.RFC3339),
		"GIT_COMMITTER_DATE="+r.when.Format(time.RFC3339),
	)
	out, err := cmd.CombinedOutput()
	if err != nil {
		r.t.Fatalf("git %v failed: %v\n%s", args, err, out)
	}
}

func (r *changelogGitRepo) commitAll(message string) {
	r.t.Helper()
	r.git("add", "-A")
	r.git("commit", "-m", message)
}

func (r *changelogGitRepo) tag(name string) {
	r.t.Helper()
	r.git("tag", name)
}

func TestChangelogGroupsFragmentsByTopic(t *testing.T) {
	repo := newChangelogGitRepo(t)

	// Fragment added BEFORE the previous tag must NOT appear in the next release notes.
	repo.writeFile(
		commit.NewsFragmentDirectory+"earlier-bgp.md",
		validFragmentBody("earlier-bgp", testTopicBGP, "Earlier BGP behavior before previous release."),
	)
	repo.commitAll("release " + testChangelogPrevTag + " base")
	repo.tag(testChangelogPrevTag)
	repo.tag("non-calver-tag") // non-CalVer tag must be ignored by PreviousReleaseTag

	// Fragments added AFTER 26.11.01 and before 26.12.03.
	repo.writeFile(
		commit.NewsFragmentDirectory+"installer-layout.md",
		validFragmentBody("installer-layout", "Installer", "Versioned directory layout under /usr/local/lib/ze/."),
	)
	repo.writeFile(
		commit.NewsFragmentDirectory+"cli-pipe.md",
		validFragmentBody("cli-pipe", "CLI", "Pipe operators now render version listings cleanly.\n<!-- source: internal/plugins/local/versions.go -- listVersions -->"),
	)
	repo.writeFile(
		commit.NewsFragmentDirectory+"bgp-route-advert.md",
		validFragmentBody("bgp-route-advert", testTopicBGP, "Ze advertises selected BGP routes between ordinary peers."),
	)
	// Editing README.md in range must not be treated as a fragment.
	repo.writeFile(commit.NewsFragmentReadme, "# News fragments (updated)\n")
	repo.commitAll("feat: add release fragments")
	repo.tag(testChangelogTag)

	prev, err := PreviousReleaseTag(t.Context(), repo.dir, testChangelogTag)
	if err != nil {
		t.Fatalf("PreviousReleaseTag: %v", err)
	}
	if prev != testChangelogPrevTag {
		t.Fatalf("PreviousReleaseTag = %q, want %s", prev, testChangelogPrevTag)
	}

	got, err := GenerateChangelog(t.Context(), &ChangelogOptions{
		RepoRoot: repo.dir,
		Tag:      testChangelogTag,
	})
	if err != nil {
		t.Fatalf("GenerateChangelog: %v", err)
	}

	// Earlier fragment and README must stay out; HTML source anchor stripped.
	if strings.Contains(got, "Earlier BGP behavior") {
		t.Errorf("changelog included fragment from before previous tag:\n%s", got)
	}
	if strings.Contains(got, "News fragments") {
		t.Errorf("changelog included README.md:\n%s", got)
	}
	if strings.Contains(got, "<!-- source:") {
		t.Errorf("changelog leaked internal source anchor comment:\n%s", got)
	}

	// Topics sorted alphabetically: BGP < CLI < Installer.
	idxBGP := strings.Index(got, "## "+testTopicBGP)
	idxCLI := strings.Index(got, "## CLI")
	idxInstaller := strings.Index(got, "## Installer")
	if idxBGP < 0 || idxCLI < 0 || idxInstaller < 0 {
		t.Fatalf("changelog missing one or more topic headings:\n%s", got)
	}
	if idxBGP >= idxCLI || idxCLI >= idxInstaller {
		t.Errorf("topic headings not sorted alphabetically (BGP=%d CLI=%d Installer=%d):\n%s", idxBGP, idxCLI, idxInstaller, got)
	}
	for _, want := range []string{
		"- Ze advertises selected BGP routes between ordinary peers.",
		"- Pipe operators now render version listings cleanly.",
		"- Versioned directory layout under /usr/local/lib/ze/.",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("changelog missing entry %q:\n%s", want, got)
		}
	}
}

func TestChangelogIgnoresCommitSubjects(t *testing.T) {
	repo := newChangelogGitRepo(t)
	repo.commitAll("initial release")
	repo.tag(testChangelogPrevTag)

	repo.writeFile("docs/note.txt", "internal refactor note\n")
	repo.commitAll("feat: SECRET_COMMIT_SUBJECT_MUST_NOT_APPEAR")
	repo.tag(testChangelogTag)

	got, err := GenerateChangelog(t.Context(), &ChangelogOptions{
		RepoRoot: repo.dir,
		Tag:      testChangelogTag,
	})
	if err != nil {
		t.Fatalf("GenerateChangelog: %v", err)
	}
	if strings.Contains(got, "SECRET_COMMIT_SUBJECT_MUST_NOT_APPEAR") {
		t.Errorf("changelog took text from a git commit subject:\n%s", got)
	}
	if strings.Contains(got, "- ") {
		t.Errorf("changelog emitted bullet entry when no fragment was added:\n%s", got)
	}
}

func TestChangelogRefusesUnparsableFragment(t *testing.T) {
	repo := newChangelogGitRepo(t)
	repo.commitAll("initial release")
	repo.tag(testChangelogPrevTag)

	badPath := commit.NewsFragmentDirectory + "broken-fragment.md"
	repo.writeFile(badPath, "---\nspec: broken-fragment\ntopic: UnknownTopic\n---\n\n## Before\n\nonly before\n")
	repo.commitAll("add malformed fragment")
	repo.tag(testChangelogTag)

	_, err := GenerateChangelog(t.Context(), &ChangelogOptions{
		RepoRoot: repo.dir,
		Tag:      testChangelogTag,
	})
	if err == nil {
		t.Fatal("GenerateChangelog accepted malformed fragment, want refusal")
	}
	if _, ok := errors.AsType[*opererr.Error](err); !ok {
		t.Errorf("error is %T, want *opererr.Error", err)
	}
	if !strings.Contains(err.Error(), badPath) {
		t.Errorf("refusal does not name malformed fragment path %q:\n%s", badPath, err.Error())
	}
}

func TestChangelogFirstRelease(t *testing.T) {
	repo := newChangelogGitRepo(t)
	repo.commitAll("feat: VERY_FIRST_COMMIT_SUBJECT")
	repo.tag(testChangelogTag)

	prev, err := PreviousReleaseTag(t.Context(), repo.dir, testChangelogTag)
	if err != nil {
		t.Fatalf("PreviousReleaseTag: %v", err)
	}
	if prev != "" {
		t.Fatalf("PreviousReleaseTag on first release = %q, want empty", prev)
	}

	got, err := GenerateChangelog(t.Context(), &ChangelogOptions{
		RepoRoot: repo.dir,
		Tag:      testChangelogTag,
	})
	if err != nil {
		t.Fatalf("GenerateChangelog: %v", err)
	}
	if !strings.Contains(strings.ToLower(got), "first release") {
		t.Errorf("first-release changelog missing first release statement:\n%s", got)
	}
	if strings.Contains(got, "VERY_FIRST_COMMIT_SUBJECT") {
		t.Errorf("first-release changelog leaked commit subject:\n%s", got)
	}
}
