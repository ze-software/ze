// Related: ../rfc/change.go -- the `rfc check` change-set check Create runs
// Related: ../rfc/fixture.go -- FixtureFiles, FixtureProof
//
// The goal is one rule: shipped Go starts to follow an RFC, and a summary
// changes, only while the published count or a decision of Thomas's speaks for
// the RFC. Every test runs over a temporary repository holding the synthetic
// RFC 9999, and the scope record and its receipt are written inside it.
//
// VALIDATES: spec-commits-keep-website-counts-honest AC-1, AC-2 and AC-6 through
// `./le commit create`, and AC-8 and AC-9 for the citation judge. A refusal test
// compares the whole message.
// PREVENTS: a judge that is written and that no commit reaches, and a correct
// commit held.
package commit

import (
	"crypto/sha256"
	"encoding/hex"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/le/commit/changecheck"
	"github.com/ze-software/ze/internal/le/rfc"
)

const (
	citingPath   = "internal/core/widget/widget.go"
	citingText   = "package widget\n\n// RFC 9999 Section 2: the widget is sent.\nfunc Send() {}\n"
	scopePath    = "standards/rfc/scope/" + rfc.FixtureStem + ".md"
	scopeReceipt = "tmp/spec-design/scope/" + rfc.FixtureStem + ".md"
	signOffPath  = "standards/rfc/extraction/" + rfc.FixtureStem + ".json"
	walkedText   = "2.  Widgets\n\n   A speaker MUST send the widget.\n"
	rfcRefused   = "./le rfc check refused what this commit adds:\n"
)

// uncountedCitation is the whole refusal of a commit that cites the synthetic
// RFC at site, over a tree that holds files.
func uncountedCitation(t *testing.T, site string, files map[string]string) string {
	t.Helper()
	account, err := rfc.AccountFor(func(rel string) (string, bool, error) {
		text, held := files[rel]
		return text, held, nil
	}, rfc.FixtureStem)
	if err != nil {
		t.Fatal(err)
	}
	return rfcRefused + "shipped Go cites " + rfc.FixtureStem + " by section for the first time, at " + site +
		", and the RFC is not accounted for: " + account.Detail +
		"\nthe published share of proven requirements would leave out an RFC the code follows, and no page would say so" +
		"\nfix: " + rfc.AccountRepair(account)
}

// writeScopeDecision writes the scope record of the synthetic RFC and the
// receipt his terminal would have left, both inside the fixture at root.
func writeScopeDecision(t *testing.T, root, profile string) {
	t.Helper()
	record := "# Scope: " + rfc.FixtureStem + "\n\n| Field | Value |\n|-------|-------|\n| RFC | " + rfc.FixtureStem +
		" |\n| Profile | " + profile + " |\n| Use | sends the widget |\n| Decision | as I said |\n| Date | 2026-12-21 |\n"
	digest := sha256.Sum256([]byte(record))
	writeCommitFixture(t, root, scopePath, record)
	writeCommitFixture(t, root, scopeReceipt, "Record: "+scopePath+"\nDigest: "+hex.EncodeToString(digest[:])+"\n")
}

// requirePrepared fails unless Create prepared a commit of exactly files.
func requirePrepared(t *testing.T, added []string, err error, files []string) {
	t.Helper()
	if err != nil {
		t.Fatalf("the commit was refused:\n%v", err)
	}
	if got, want := slices.Sorted(slices.Values(added)), slices.Sorted(slices.Values(files)); !slices.Equal(got, want) {
		t.Fatalf("the prepared commit carries %v, want %v", got, want)
	}
}

func TestCreateRefusesANewCitationOfAnUnaccountedRFC(t *testing.T) {
	t.Setenv("CLAUDE_CODE_SESSION_ID", "rfc-new-citation-fixture")
	root := newCommitRepository(t)
	writeCommitFixture(t, root, citingPath, citingText)

	_, err := Create(root, &Options{Subject: "send the widget", Files: []string{citingPath}, NoTest: "a fixture", DryRun: true})

	requireRefusal(t, err, uncountedCitation(t, citingPath+":3", nil))
}

func TestCreateAcceptsACitationWithItsScopeRecord(t *testing.T) {
	create := func(t *testing.T, root string, files []string) {
		t.Helper()
		t.Setenv("CLAUDE_CODE_SESSION_ID", "rfc-scoped-citation-fixture")
		prepared, err := Create(root, &Options{Subject: "send the widget", Files: files,
			NoTest: "a fixture", NoCompile: "a fixture", DryRun: true})
		requirePrepared(t, prepared.Added, err, files)
	}
	t.Run("none", func(t *testing.T) {
		root := newCommitRepository(t)
		writeCommitFixture(t, root, citingPath, citingText)
		writeScopeDecision(t, root, "none")
		create(t, root, []string{citingPath, scopePath})
	})
	t.Run("a profile, with its finished summary", func(t *testing.T) {
		root := newCommitRepository(t)
		files := rfc.FixtureFiles()
		files[gapFullText] = walkedText
		summary := files[gapSummary]
		delete(files, gapSummary)
		commitFixture(t, root, "the corpus without the summary", files, nil)
		writeCommitFixture(t, root, gapSummary, summary)
		if err := rfc.FixtureProof(root, rfc.FixtureStem, map[string]string{"2:1": rfc.FixtureRequirement}); err != nil {
			t.Fatal(err)
		}
		writeCommitFixture(t, root, citingPath, citingText)
		writeScopeDecision(t, root, rfc.FixtureAggregate)
		create(t, root, []string{citingPath, scopePath, gapSummary, signOffPath})
	})
}

func TestCreateRefusesAnUnwalkedSummary(t *testing.T) {
	t.Setenv("CLAUDE_CODE_SESSION_ID", "rfc-unwalked-summary-fixture")
	root := newCommitRepository(t)
	files := rfc.FixtureFiles()
	enrolled := files[gapSummary]
	files[gapSummary] = strings.Replace(enrolled, "| Enrolment | enrolled |", "| Enrolment | backlog |", 1)
	commitFixture(t, root, "a summary in the backlog", files, nil)
	writeCommitFixture(t, root, gapSummary, enrolled)

	_, err := Create(root, &Options{Subject: "enroll the widget RFC", Files: []string{gapSummary}, DryRun: true})

	requireRefusal(t, err, rfcRefused+gapSummary+" is enrolled, and it has no extraction sign-off, "+signOffPath+
		"\nnothing bounds the requirements the summary missed, so the published share leaves the RFC out"+
		"\nfix: walk the RFC's text into "+signOffPath+" with /ze-rfc until every site is classified, and carry that file in this commit. "+
		"This starts the walk:\n./le rfc extraction create stem "+rfc.FixtureStem)
}

func TestCreateRefusesASummaryLeavingThePublishedCount(t *testing.T) {
	t.Setenv("CLAUDE_CODE_SESSION_ID", "rfc-uncounted-summary-fixture")
	root := newCommitRepository(t)
	files := rfc.FixtureFiles()
	files[gapFullText] = walkedText
	for path, text := range files {
		writeCommitFixture(t, root, path, text)
	}
	if err := rfc.FixtureProof(root, rfc.FixtureStem, map[string]string{"2:1": rfc.FixtureRequirement}); err != nil {
		t.Fatal(err)
	}
	files[signOffPath] = readGapFile(t, root, signOffPath)
	commitFixture(t, root, "a counted RFC", files, nil)
	const row = "| Support | bgp-core |\n| Support area | Widgets |\n"
	if !strings.Contains(files[gapSummary], row) {
		t.Fatal("the fixture summary holds no public row to remove")
	}
	writeCommitFixture(t, root, gapSummary, strings.Replace(files[gapSummary], row, "| Support | - |\n| Aggregate | bgp-core |\n", 1))

	_, err := Create(root, &Options{Subject: "drop the public row", Files: []string{gapSummary}, DryRun: true})

	requireRefusal(t, err, rfcRefused+gapSummary+" is enrolled, and its `Support` row is `-`, so it has no public row"+
		"\nan RFC with no public row leaves the published share, and its open requirements are shown nowhere"+
		"\nfix: write the row `| Support | bgp-core |` in the Meta table of "+gapSummary+
		", with a `Support area` row beside it, and delete the `Aggregate` row")
}

// TestCitationJudgeReadsTheCarriedHunks is AC-8 through Create: a citation that
// stays in the working tree holds nothing, and one the hunks carry is refused.
func TestCitationJudgeReadsTheCarriedHunks(t *testing.T) {
	head := "package widget\n\n// " + strings.ReplaceAll(strings.TrimSpace(hunkPadding), "\n", "\n// ") + "\n\nfunc Send() {}\n"
	cite := func(text string) string {
		return strings.Replace(text, "package widget\n\n", "package widget\n\n// RFC 9999 Section 2: the widget is sent.\nconst Count = 1\n\n", 1)
	}
	harmless := head + "\n// mine\n"
	for name, tc := range map[string]struct {
		carried string
		refused bool
	}{
		"the citation is outside the hunks": {carried: harmless},
		"the hunks hold the citation":       {carried: cite(head), refused: true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("CLAUDE_CODE_SESSION_ID", "rfc-citation-hunks-fixture")
			root := newCommitRepository(t)
			commitFixture(t, root, "the widget", map[string]string{citingPath: head}, nil)
			patch := writeHunkPatch(t, root, citingPath, tc.carried, cite(harmless))

			prepared, err := Create(root, &Options{Subject: "edit the widget", NoTest: "a fixture", NoCompile: "a fixture", DryRun: true,
				Hunks: []HunkSelection{{Path: citingPath, Patch: patch}}})

			if !tc.refused {
				requirePrepared(t, prepared.Added, err, []string{citingPath})
				return
			}
			requireRefusal(t, err, uncountedCitation(t, citingPath+":3", nil))
		})
	}
}

// TestRFCCheckAnswersExitThreeOnAnUnreadableParent is AC-9 at the exit code: it
// removes the blob of one shipped file from the object database, so nobody can
// say whether the parent already cites the RFC.
func TestRFCCheckAnswersExitThreeOnAnUnreadableParent(t *testing.T) {
	const other = "internal/core/other/other.go"
	root := newCommitRepository(t)
	commitFixture(t, root, "another package", map[string]string{other: "package other\n"}, nil)
	blob := strings.TrimSpace(runCommitGitOutput(t, root, "rev-parse", "HEAD:"+other))
	if err := os.Remove(filepath.Join(root, ".git", "objects", blob[:2], blob[2:])); err != nil {
		t.Fatal(err)
	}
	writeCommitFixture(t, root, citingPath, citingText)
	checks := slices.DeleteFunc(changecheck.Registered(), func(check changecheck.Check) bool { return check.Name != "rfc check" })
	if len(checks) != 1 {
		t.Fatalf("%d checks are named `rfc check`, want 1", len(checks))
	}

	err := judgeChange(changeOf(root, []string{citingPath}, nil, nil, "HEAD"), checks)

	if err == nil {
		t.Fatal("a commit was admitted whose parent could not be read")
	}
	if code := exitCodeOf(err); code != 3 {
		t.Errorf("exit code = %d, want 3 (could not run): %v", code, err)
	}
	if !strings.Contains(err.Error(), "the shipped Go under internal/core cannot be read at the commit's parent") {
		t.Errorf("the answer does not name what could not be read: %v", err)
	}
}

// TestRFCCheckReadsNoTreeForAnAccountedRFC holds the cost control: a commit that
// cites an RFC his record keeps out of scope never lists the parent's shipped
// Go, which is thousands of files.
func TestRFCCheckReadsNoTreeForAnAccountedRFC(t *testing.T) {
	root := newCommitRepository(t)
	writeCommitFixture(t, root, citingPath, citingText)
	writeScopeDecision(t, root, "none")
	change := changeOf(root, []string{citingPath, scopePath}, nil, nil, "HEAD")
	listed := map[string]bool{}
	under := change.BeforeUnder
	change.BeforeUnder = func(dir string) (map[string]string, error) {
		listed[dir] = true
		return under(dir)
	}
	checks := slices.DeleteFunc(changecheck.Registered(), func(check changecheck.Check) bool { return check.Name != "rfc check" })

	if err := judgeChange(change, checks); err != nil {
		t.Fatal(err)
	}
	if len(listed) != 0 {
		t.Errorf("the check listed %v at the parent for an RFC that is accounted for", slices.Sorted(maps.Keys(listed)))
	}
}
