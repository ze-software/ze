// Design: docs/contributing/rfc-conformance-gates.md -- the scope record and who writes it
package rfc

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/le/commit/changecheck"
	"github.com/ze-software/ze/internal/le/le/human/humantest"
)

const accountReceiptRel = "tmp/spec-design/scope/" + FixtureStem + ".md"

// scopeRewrite is the last two lines of every refusal whose record Thomas has to
// write again.
const scopeRewrite = "\nfix: give Thomas this line to run from his own terminal, which writes the record and its receipt:\n" + accountScopeLine

// isisProfile is a second aggregate, which the fixture summary does not name.
const isisProfile = "# Profile: isis\n\n| Field | Value |\n|-------|-------|\n| Kind | technology |\n" +
	"| Title | IS-IS |\n| Heading | IS-IS |\n| Intro | - |\n| Shape | wide |\n| Release | n/a |\n"

// fixtureScope is the decision these tests record.
func fixtureScope(profile string) *scopeRecord {
	return &scopeRecord{Stem: FixtureStem, Profile: profile, Use: "sends the widget",
		Decision: "leave it as I said", Date: "2026-12-21"}
}

// digestOf answers a receipt spelled out from the record's text, apart from the
// function under test.
func digestOf(text string) string {
	sum := sha256.Sum256([]byte(text))
	return "Record: " + accountScopeRel + "\nDigest: " + hex.EncodeToString(sum[:]) + "\n"
}

// readTreeFile answers one file of a fixture checkout.
func readTreeFile(t *testing.T, root, rel string) string {
	t.Helper()
	body, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
	if err != nil {
		t.Fatal(err)
	}
	return string(body)
}

// VALIDATES: AC-2 -- the scope decision run without an interactive terminal
// writes nothing and prints the exact line for Thomas, his values quoted.
// PREVENTS: an agent recording the owner's decision.
func TestScopeNeedsAnInteractiveTerminal(t *testing.T) {
	for _, mode := range []string{"piped-stdin", "piped-stdout", "piped-both"} {
		t.Run(mode, func(t *testing.T) {
			humantest.Streams(t, mode)
			root := fixtureTree(t, map[string]string{FixtureAggregateRel: FixtureAggregateProfile})
			before := humantest.Snapshot(t, root)
			_, err := writeScope(root, fixtureScope("none"))
			if err == nil {
				t.Fatal("writeScope recorded a decision with no terminal")
			}
			const refusal = "the scope of " + FixtureStem + " was not recorded\n" +
				"the decision is Thomas's, so only his own terminal records it\n" +
				"fix: owner authorization requires interactive stdin and stdout: "
			if !strings.HasPrefix(err.Error(), refusal) {
				t.Fatalf("writeScope answered %v, want the terminal refusal", err)
			}
			if !maps.Equal(before, humantest.Snapshot(t, root)) {
				t.Error("a refused scope decision changed files or directories")
			}
			want := []string{"./le", "rfc", "scope", "stem", FixtureStem, "profile", "none",
				"use", "sends the widget", "words", "leave it as I said"}
			if got := humantest.RetryArguments(t, err); !slices.Equal(got, want) {
				t.Errorf("the line for Thomas is %q, want %q", got, want)
			}
		})
	}
}

// VALIDATES: AC-2 -- from his terminal the action writes the five fields and a
// receipt holding the digest of that text, and a second run replaces both.
// PREVENTS: a record whose receipt binds something other than its own text.
func TestScopeWritesTheRecordAndItsReceipt(t *testing.T) {
	humantest.Streams(t, "terminal")
	root := fixtureTree(t, map[string]string{FixtureAggregateRel: FixtureAggregateProfile})
	for _, one := range []struct {
		profile  string
		replaced bool
	}{{"none", false}, {FixtureAggregate, true}} {
		report, err := writeScope(root, fixtureScope(one.profile))
		if err != nil {
			t.Fatal(err)
		}
		if report.Replaced != one.replaced {
			t.Errorf("profile %s: Replaced = %v, want %v", one.profile, report.Replaced, one.replaced)
		}
		want := "# Scope: rfc9999\n\nThomas's decision on the scope of this RFC, written by `./le rfc scope` from his\n" +
			"terminal. It is no summary: it holds no requirement and enters no figure\n(`standards/rfc/scope/README.md`).\n\n" +
			"| Field | Value |\n|-------|-------|\n| RFC | rfc9999 |\n| Profile | " + one.profile + " |\n" +
			"| Use | sends the widget |\n| Decision | leave it as I said |\n| Date | 2026-12-21 |\n"
		text := readTreeFile(t, root, accountScopeRel)
		if text != want {
			t.Errorf("the record is %q\nwant %q", text, want)
		}
		if receipt := readTreeFile(t, root, accountReceiptRel); receipt != digestOf(want) {
			t.Errorf("the receipt is %q\nwant %q", receipt, digestOf(want))
		}
		read, problem := parseScopeRecord(text, FixtureStem, accountScopeRel)
		if problem != nil {
			t.Fatalf("the record the action wrote does not read back: %v", problem)
		}
		if read != *fixtureScope(one.profile) {
			t.Errorf("the record reads back as %+v", read)
		}
	}
}

// VALIDATES: AC-2 -- `./le rfc scope`, typed whole at a terminal, puts each value
// in the field its keyword names, dates the record today, and answers what it
// wrote.
// PREVENTS: Thomas's words filed as what the code does, and the reverse, which a
// test of writeScope cannot see because it fills the record itself.
func TestScopeActionFilesEachTypedValue(t *testing.T) {
	humantest.Streams(t, "terminal")
	root := fixtureTree(t, map[string]string{FixtureAggregateRel: FixtureAggregateProfile})
	t.Setenv("ZE_REPO_ROOT", root)
	env.ResetCache()
	t.Cleanup(env.ResetCache)
	opened := time.Now().Format(time.DateOnly)
	answer, code := Answer([]string{"scope", "stem", FixtureStem, "profile", FixtureAggregate,
		"use", "sends the widget", "words", "leave it as I said"})
	closed := time.Now().Format(time.DateOnly)
	if code != 0 {
		t.Fatalf("the action answered %d, want 0", code)
	}
	text := readTreeFile(t, root, accountScopeRel)
	read, problem := parseScopeRecord(text, FixtureStem, accountScopeRel)
	if problem != nil {
		t.Fatalf("the record the action wrote does not read back: %v", problem)
	}
	for _, field := range []struct{ name, got, want string }{
		{"RFC", read.Stem, FixtureStem},
		{"Profile", read.Profile, FixtureAggregate},
		{"Use", read.Use, "sends the widget"},
		{"Decision", read.Decision, "leave it as I said"},
	} {
		if field.got != field.want {
			t.Errorf("the record holds %s %q, want %q", field.name, field.got, field.want)
		}
		if row := "| " + field.name + " | " + field.want + " |\n"; !strings.Contains(text, row) {
			t.Errorf("the record holds no row %q:\n%s", row, text)
		}
	}
	// The day may turn between the two readings of the clock.
	if read.Date != opened && read.Date != closed {
		t.Errorf("the record is dated %q, want %q or %q", read.Date, opened, closed)
	}
	if receipt := readTreeFile(t, root, accountReceiptRel); receipt != digestOf(text) {
		t.Errorf("the receipt is %q\nwant %q", receipt, digestOf(text))
	}
	if want := (ScopeReport{Record: read, Path: accountScopeRel, Receipt: accountReceiptRel}); answer != any(want) {
		t.Errorf("the action answered %+v\nwant %+v", answer, want)
	}
}

// VALIDATES: AC-2 -- a decision the record cannot hold, or that the checkout
// contradicts, is refused before the terminal is asked, and writes nothing.
// PREVENTS: Thomas being handed a line that fails when he runs it.
func TestScopeRefusesAValueTheRecordCannotHold(t *testing.T) {
	humantest.Streams(t, "piped-both")
	for _, one := range []struct {
		name   string
		change func(*scopeRecord)
		want   string
	}{
		{"a draft", func(r *scopeRecord) { r.Stem = "draft-x-widget" },
			"`draft-x-widget` is not the stem of a numbered RFC\na scope decision is about one RFC; a draft and another publisher's contract take none\n" +
				"fix: write stem as rfc and the number, such as rfc7600"},
		{"no words", func(r *scopeRecord) { r.Decision = "" },
			"words is empty\nthe record holds every field, and an empty one decides nothing\nfix: " + accountScopeLine},
		{"the printed words", func(r *scopeRecord) { r.Decision = "<his decision>" },
			"words is still the placeholder `<his decision>`\nthe printed line is a form, and a form nobody filled in decides nothing\n" +
				"fix: write the text itself in place of the placeholder, with no '<' and '>' around it, and run the command again"},
		{"the printed use", func(r *scopeRecord) { r.Use = "<what Ze's code does under the RFC>" },
			"use is still the placeholder `<what Ze's code does under the RFC>`\nthe printed line is a form, and a form nobody filled in decides nothing\n" +
				"fix: write the text itself in place of the placeholder, with no '<' and '>' around it, and run the command again"},
		{"a cell break", func(r *scopeRecord) { r.Use = "sends | drops" },
			"use holds a line break or a '|'\neach value is one cell of the record's table\n" +
				"fix: write the value on one line, with no '|', and run the command again"},
		{"no such profile", func(r *scopeRecord) { r.Profile = "bgp-cor" },
			"the scope record of rfc9999 names the profile bgp-cor, and standards/rfc/profiles/bgp-cor.md does not exist\n" +
				"an RFC in scope counts in the profile that owes it, and no such profile does\n" +
				"fix: name a file of standards/rfc/profiles/ without its .md, or none; Thomas runs this from his own terminal:\n" + accountScopeLine},
	} {
		t.Run(one.name, func(t *testing.T) {
			root := fixtureTree(t, map[string]string{FixtureAggregateRel: FixtureAggregateProfile})
			before := humantest.Snapshot(t, root)
			record := fixtureScope("none")
			one.change(record)
			if _, err := writeScope(root, record); err == nil || err.Error() != one.want {
				t.Errorf("writeScope answered %v\nwant %q", err, one.want)
			}
			if !maps.Equal(before, humantest.Snapshot(t, root)) {
				t.Error("a refused scope decision changed files or directories")
			}
		})
	}
}

// VALIDATES: AC-2 -- a record that lacks any one of its five fields is refused
// naming that field.
// PREVENTS: a decision with no words, or no day, standing as Thomas's.
func TestScopeRecordNeedsItsFiveFields(t *testing.T) {
	for _, field := range []string{"RFC", "Profile", "Use", "Decision", "Date"} {
		var kept []string
		for line := range strings.SplitSeq(scopeText("none"), "\n") {
			if !strings.HasPrefix(line, "| "+field+" |") {
				kept = append(kept, line)
			}
		}
		text := strings.Join(kept, "\n")
		if text == scopeText("none") {
			t.Fatalf("the fixture record holds no %s row to drop", field)
		}
		want := accountScopeRel + " has no value for `" + field + "`\n" +
			"a scope record is Thomas's decision on one RFC, and one that is incomplete decides nothing" + scopeRewrite
		if got := judgeScope(t, nil, map[string]string{accountScopeRel: text}, digestOf(text)); got != want {
			t.Errorf("without %s the commit judge answered %q\nwant %q", field, got, want)
		}
	}
}

// judgeScope runs judgeScopeRecords over the commit from before to after, in a
// checkout whose receipt is receipt ("" for none). It fails the test when the
// judge asks whether the RFC is cited: no carried record needs that answer.
func judgeScope(t *testing.T, before, after map[string]string, receipt string) string {
	t.Helper()
	files := map[string]string{}
	if receipt != "" {
		files[accountReceiptRel] = receipt
	}
	change := commitOf(before, after)
	change.Root = fixtureTree(t, files)
	text, err := judgeScopeRecords(change, func(stem string) (bool, error) {
		t.Errorf("the judge asked whether %s is cited, for a commit that removes no record", stem)
		return false, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return text
}

// VALIDATES: AC-2 -- a carried record passes only when the receipt Thomas's
// terminal wrote matches its text, and one the parent already held is not judged.
// PREVENTS: a record an agent wrote, or edited after he ran the line, standing
// as his decision.
func TestScopeRecordWithoutItsReceiptIsRefused(t *testing.T) {
	text := scopeText("none")
	carried := map[string]string{accountScopeRel: text}
	const why = "\nonly `./le rfc scope`, run from Thomas's terminal, writes both, so a record without its receipt is not his decision"
	for _, one := range []struct {
		name, receipt, want string
	}{
		{"its own receipt", digestOf(text), ""},
		{"no receipt", "", accountScopeRel + " has no receipt, " + accountReceiptRel + why + scopeRewrite},
		{"the receipt of another text", digestOf(scopeText(FixtureAggregate)),
			accountScopeRel + " does not match its receipt, " + accountReceiptRel + why + scopeRewrite},
	} {
		if got := judgeScope(t, nil, carried, one.receipt); got != one.want {
			t.Errorf("%s: the judge answered %q\nwant %q", one.name, got, one.want)
		}
	}
	moved := map[string]string{accountScopeRel: text, "docs/x.md": "x"}
	if got := judgeScope(t, carried, moved, ""); got != "" {
		t.Errorf("a record the parent holds unchanged was judged: %q", got)
	}
}

// VALIDATES: AC-2 -- `none` beside an enrolled summary, and a profile the
// summary does not name, are refused by the commit judge even with a receipt,
// and by the whole-tree check. A record the summary agrees with passes both.
// PREVENTS: a decision and a count that say opposite things of one RFC.
func TestScopeRecordThatContradictsTheTreeIsRefused(t *testing.T) {
	const isis = "standards/rfc/profiles/isis.md"
	for _, one := range []struct{ name, profile, problem, why, fix string }{
		{name: "the profile the summary names", profile: FixtureAggregate},
		{"none beside an enrolled summary", "none",
			"the scope record of rfc9999 says none, and " + accountSummaryRel + " is enrolled",
			"an RFC out of scope owes nothing, and an enrolled summary counts in the published share",
			"ask Thomas which one holds. When the RFC is in scope, he names its profile from his own terminal:\n" + accountScopeLine},
		{"a profile the summary does not name", "isis",
			"the scope record of rfc9999 names the profile isis, and " + accountSummaryRel + " does not",
			"the summary would count in other figures than those of the profile Thomas put the RFC in",
			"name isis in the summary's `Support` or `Aggregate` row when it is a technology aggregate, or in its `Use cases` row when it is a use case"},
	} {
		t.Run(one.name, func(t *testing.T) {
			before := FixtureFiles()
			before[isis] = isisProfile
			after := maps.Clone(before)
			after[accountScopeRel] = scopeText(one.profile)
			refusal, finding := "", []string(nil)
			if one.problem != "" {
				refusal = one.problem + "\n" + one.why + "\nfix: " + one.fix
				finding = []string{one.problem + ". " + one.why + ". Fix: " + strings.ReplaceAll(one.fix, "\n", " ")}
			}
			if got := judgeScope(t, before, after, digestOf(scopeText(one.profile))); got != refusal {
				t.Errorf("the commit judge answered %q\nwant %q", got, refusal)
			}
			got, err := checkScopeRecords(fixtureTree(t, after))
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(got, finding) {
				t.Errorf("the whole-tree check answered %q\nwant %q", got, finding)
			}
		})
	}
}

// VALIDATES: AC-2 -- `./le rfc check` runs the scope stage and never asks for the
// receipt, which CI does not hold.
// PREVENTS: a stage nothing calls, and a green tree going red on another machine.
func TestRFCCheckJudgesTheScopeRecords(t *testing.T) {
	files := fixtureCorpus()
	files["standards/rfc/scope/README.md"] = "# Scope records\n"
	files[accountScopeRel] = scopeText(FixtureAggregate)
	files["standards/rfc/scope/notes.md"] = "a note\n"
	report, _ := Check(checkFixtureTree(t, files), nil)
	if report.CannotRun != "" {
		t.Fatalf("cannot check the fixture: %s", report.CannotRun)
	}
	want := "standards/rfc/scope/notes.md is not a scope record. that directory holds one record per numbered RFC, named for it as rfc7600.md is, and its README. " +
		"Fix: move standards/rfc/scope/notes.md out of the directory"
	if !slices.Contains(report.Violations, want) {
		t.Errorf("the check did not report %q:\n%s", want, strings.Join(report.Violations, "\n"))
	}
	for _, violation := range report.Violations {
		if strings.Contains(violation, accountScopeRel) || strings.Contains(violation, "receipt") {
			t.Errorf("a record the tree agrees with was refused: %s", violation)
		}
	}
}

// VALIDATES: AC-2 -- a commit cannot remove the record of an RFC shipped Go still
// cites while nothing else accounts for it.
// PREVENTS: the decision disappearing with the code that needed it still there.
func TestScopeRecordOfACitedRFCIsNotRemoved(t *testing.T) {
	recorded := map[string]string{accountScopeRel: scopeText("none")}
	refusal := "this commit removes " + accountScopeRel + ", and shipped Go still cites rfc9999\n" +
		"nothing else accounts for the RFC: " + accountSummaryRel + " does not exist, and neither does a scope record, " + accountScopeRel + "\n" +
		"fix: take `remove " + accountScopeRel + "` out of this commit. When the decision has changed, " +
		strings.TrimPrefix(scopeRewrite, "\nfix: ")
	finished := countedFiles(t)
	both := maps.Clone(finished)
	both[accountScopeRel] = scopeText(FixtureAggregate)
	for _, one := range []struct {
		name          string
		before, after map[string]string
		cited         bool
		want          string
	}{
		{"cited", recorded, map[string]string{}, true, refusal},
		{"no longer cited", recorded, map[string]string{}, false, ""},
		{"cited, and a finished summary counts it", both, finished, true, ""},
	} {
		change := commitOf(one.before, one.after)
		change.Root = t.TempDir()
		got, err := judgeScopeRecords(change, func(stem string) (bool, error) { return one.cited && stem == FixtureStem, nil })
		if err != nil {
			t.Fatalf("%s: %v", one.name, err)
		}
		if got != one.want {
			t.Errorf("%s: the judge answered %q\nwant %q", one.name, got, one.want)
		}
	}
	unread := errors.New("the citations could not be read")
	change := commitOf(recorded, map[string]string{})
	if text, err := judgeScopeRecords(change, func(string) (bool, error) { return false, unread }); !errors.Is(err, unread) {
		t.Errorf("a citation search that failed answered %q, %v, want its error", text, err)
	}
}

// summaryAs answers the fixture summary with one row of its Meta table changed.
func summaryAs(t *testing.T, old, replacement string) string {
	t.Helper()
	files := FixtureFiles()
	swap(t, files, accountSummaryRel, old, replacement)
	return files[accountSummaryRel]
}

// judgeSummary runs judgeSummaryScope and fails the test when it cannot judge.
func judgeSummary(t *testing.T, change changecheck.Change) string {
	t.Helper()
	text, err := judgeSummaryScope(change)
	if err != nil {
		t.Fatal(err)
	}
	return text
}

// undecided is the refusal of a summary, opened by entry, with no scope record.
func undecided(entry string) string {
	return accountSummaryRel + " " + entry + ", and Thomas has not decided on the scope of rfc9999: " + accountScopeRel + " does not exist\n" +
		"whether an RFC is in scope is his decision, and a summary that settles it alone takes its place\n" +
		"fix: ask him, and carry in this commit the record he writes from his own terminal with this line:\n" + accountScopeLine
}

// inScopeElsewhere is the refusal of a summary that declares state, beside a
// record that puts the RFC in bgp-core.
func inScopeElsewhere(state string) string {
	return accountSummaryRel + " declares " + state + ", and " + accountScopeRel + " puts the RFC in the profile bgp-core\n" +
		"that state leaves the RFC out of the published count, and Thomas decided that it counts\n" +
		"fix: finish the summary in that profile with /ze-rfc. When he now keeps the RFC out of scope, he runs this from his own terminal with none as the profile:\n" +
		accountScopeLine
}

// VALIDATES: AC-2, AC-6 -- a commit that adds the summary of a numbered RFC needs
// his record, and the summary must agree with it. A summary that moves, a draft
// and a contract need none.
// PREVENTS: an author landing an out-of-scope summary and citing the RFC after.
func TestNewSummaryDoesNotReplaceTheScopeDecision(t *testing.T) {
	enrolled := FixtureFiles()[accountSummaryRel]
	outOfScope := summaryAs(t, "| Enrolment | enrolled |", "| Enrolment | out-of-scope |")
	const old = "standards/rfc/short/old/rfc9999.md"
	for _, one := range []struct {
		name, summary, record, want string
	}{
		{"out of scope, no record", outOfScope, "", undecided("is a new summary")},
		{"enrolled, no record", enrolled, "", undecided("is a new summary")},
		{"out of scope, kept out by him", outOfScope, scopeText("none"), ""},
		{"enrolled in the profile he named", enrolled, scopeText(FixtureAggregate), ""},
		{"out of scope, in the profile he named", outOfScope, scopeText(FixtureAggregate), inScopeElsewhere("Enrolment out-of-scope")},
		{"in another profile than he named", enrolled, scopeText("isis"),
			"the scope record of rfc9999 names the profile isis, and " + accountSummaryRel + " does not\n" +
				"the summary would count in other figures than those of the profile Thomas put the RFC in\n" +
				"fix: name isis in the summary's `Support` or `Aggregate` row when it is a technology aggregate, or in its `Use cases` row when it is a use case"},
	} {
		before := map[string]string{FixtureAggregateRel: FixtureAggregateProfile, "standards/rfc/profiles/isis.md": isisProfile}
		after := maps.Clone(before)
		after[accountSummaryRel] = one.summary
		if one.record != "" {
			after[accountScopeRel] = one.record
		}
		if got := judgeSummary(t, commitOf(before, after)); got != one.want {
			t.Errorf("%s: the judge answered %q\nwant %q", one.name, got, one.want)
		}
	}
	for name, change := range map[string]changecheck.Change{
		"a summary that moves": commitOf(map[string]string{old: enrolled}, map[string]string{accountSummaryRel: enrolled}),
		"a draft":              commitOf(nil, map[string]string{"standards/rfc/short/draft-x-widget.md": enrolled}),
		"a contract":           commitOf(nil, map[string]string{"standards/rfc/short/widget-layout.md": enrolled}),
	} {
		if got := judgeSummary(t, change); got != "" {
			t.Errorf("%s was refused: %q", name, got)
		}
	}
}

// VALIDATES: AC-6 -- a summary moved into a state the published count leaves out
// needs a record that says none. One that keeps its state needs nothing.
// PREVENTS: an author marking a blocked summary out of scope and then citing it.
func TestSummaryMovedOutOfScopeNeedsTheRecord(t *testing.T) {
	blocked := summaryAs(t, "| Enrolment | enrolled |", "| Enrolment | blocked |")
	outOfScope := summaryAs(t, "| Enrolment | enrolled |", "| Enrolment | out-of-scope |")
	thirdParty := summaryAs(t, "| Implementation | ze |", "| Implementation | third-party |")
	for _, one := range []struct {
		name, before, after, record, want string
	}{
		{"marked out of scope", blocked, outOfScope, "", undecided("moves to Enrolment out-of-scope")},
		{"given to other code", blocked, thirdParty, "", undecided("moves to Implementation third-party")},
		{"marked out of scope, in the profile he named", blocked, outOfScope, scopeText(FixtureAggregate), inScopeElsewhere("Enrolment out-of-scope")},
		{"kept out by him", blocked, outOfScope, scopeText("none"), ""},
		{"edited in the state it keeps", outOfScope, outOfScope + "\nA note.\n", "", ""},
		{"finished", blocked, FixtureFiles()[accountSummaryRel], "", ""},
	} {
		profile := map[string]string{FixtureAggregateRel: FixtureAggregateProfile}
		before, after := maps.Clone(profile), maps.Clone(profile)
		before[accountSummaryRel] = one.before
		after[accountSummaryRel] = one.after
		if one.record != "" {
			after[accountScopeRel] = one.record
		}
		if got := judgeSummary(t, commitOf(before, after)); got != one.want {
			t.Errorf("%s: the judge answered %q\nwant %q", one.name, got, one.want)
		}
	}
}

// VALIDATES: AC-2, AC-6, risk R-5 -- the repair of a summary whose Meta table did
// not parse keeps its scope when the broken table already declared that state,
// and lands with no record. The state the broken table spells is what an edit is
// compared with, so breaking a summary, or editing a broken one, moves nothing
// out of scope.
// PREVENTS: a broken out-of-scope summary nobody can repair without Thomas, and
// an enrolled one taken out of scope in two commits.
func TestRepairOfABrokenSummaryKeepsItsScope(t *testing.T) {
	enrolled := FixtureFiles()[accountSummaryRel]
	outOfScope := summaryAs(t, enrolledRow, "| Enrolment | out-of-scope |")
	thirdParty := summaryAs(t, "| Implementation | ze |", "| Implementation | third-party |")
	// broken drops a row ParseMeta refuses a summary without.
	broken := func(text string) string { return strings.Replace(text, "| Use cases | - |\n", "", 1) }
	// unreadable repeats a row, so no reader can say which value stands.
	unreadable := func(text string) string {
		return strings.Replace(text, "| Title | Widgets |\n", "| Title | Widgets |\n| Enrolment | out-of-scope |\n", 1)
	}
	for _, text := range []string{broken(enrolled), unreadable(enrolled)} {
		if _, err := ParseMeta(text, FixtureStem, accountSummaryRel); err == nil {
			t.Fatal("the broken fixture parses, so it proves nothing")
		}
	}
	const moves = "moves to Enrolment out-of-scope"
	for _, one := range []struct{ name, before, after, want string }{
		{"an out-of-scope summary repaired", broken(outOfScope), outOfScope, ""},
		{"a third-party summary repaired", broken(thirdParty), thirdParty, ""},
		{"an out-of-scope summary edited and still broken", broken(outOfScope), broken(outOfScope) + "\nA note.\n", ""},
		{"an enrolled summary repaired", broken(enrolled), enrolled, ""},
		{"an enrolled summary broken", enrolled, broken(enrolled), ""},
		{"an enrolled summary broken and moved at once", enrolled, broken(outOfScope), undecided(moves)},
		{"a broken enrolled summary moved while it stays broken", broken(enrolled), broken(outOfScope), undecided(moves)},
		{"a broken enrolled summary repaired out of scope", broken(enrolled), outOfScope, undecided(moves)},
		{"a table with two answers repaired out of scope", unreadable(enrolled), outOfScope, undecided(moves)},
	} {
		profile := map[string]string{FixtureAggregateRel: FixtureAggregateProfile}
		before, after := maps.Clone(profile), maps.Clone(profile)
		before[accountSummaryRel], after[accountSummaryRel] = one.before, one.after
		if got := judgeSummary(t, commitOf(before, after)); got != one.want {
			t.Errorf("%s: the judge answered %q\nwant %q", one.name, got, one.want)
		}
	}
}

// VALIDATES: AC-9 -- a scope judge that cannot read a file it needs answers an
// error naming it, never an acceptance.
// PREVENTS: a parent nobody could read passing for one with no summary.
func TestScopeJudgesAnswerAnErrorForAnUnreadableInput(t *testing.T) {
	broken := func(rel string) (string, bool, error) { return "", false, errors.New("input/output error") }
	want := func(rel string) string {
		return rel + " cannot be read\na check that could not read its input has judged nothing: input/output error\n" +
			"fix: make " + rel + " readable, then run the same command again"
	}
	record := commitOf(nil, map[string]string{accountScopeRel: scopeText("none")})
	record.Root = t.TempDir()
	record.Before = broken
	text, err := judgeScopeRecords(record, func(string) (bool, error) { return false, nil })
	if err == nil || err.Error() != want(accountScopeRel) {
		t.Errorf("judgeScopeRecords answered %q, %v\nwant the error %q", text, err, want(accountScopeRel))
	}
	summary := commitOf(nil, map[string]string{accountSummaryRel: FixtureFiles()[accountSummaryRel]})
	summary.Before = broken
	text, err = judgeSummaryScope(summary)
	if err == nil || err.Error() != want(accountSummaryRel) {
		t.Errorf("judgeSummaryScope answered %q, %v\nwant the error %q", text, err, want(accountSummaryRel))
	}
}

// VALIDATES: `./le rfc check` cannot run on a source text it cannot read, and
// says which one. The stem has no sign-off, so no other stage would name it.
// PREVENTS: an unreadable text reported as one the repository does not hold.
func TestUnreadableSourceTextIsAnError(t *testing.T) {
	root := checkFixtureTree(t, fixtureCorpus())
	source := filepath.Join(root, filepath.FromSlash(accountSourceRel))
	if err := os.Remove(source); err != nil {
		t.Fatal(err)
	}
	// A directory at the path is a read every user fails, root included.
	if err := os.Mkdir(source, 0o750); err != nil {
		t.Fatal(err)
	}
	report, code := Check(root, nil)
	want := accountSourceRel + ": cannot read: read " + source + ": is a directory"
	if code != 3 || report.CannotRun != want {
		t.Errorf("the check answered %d %q\nwant 3 %q", code, report.CannotRun, want)
	}
}

// VALIDATES: AC-6 -- an enrolled summary moved out of scope gets the one refusal
// that says what repairs it, with Thomas's record and without it.
// PREVENTS: a refusal that asks for his record beside one the record cannot end.
func TestLeavingEnrolmentIsRefusedOnce(t *testing.T) {
	counted := countedFiles(t)
	want := accountSummaryRel + " was enrolled, and now declares Enrolment out-of-scope and Implementation ze\n" +
		"its requirements were checked and counted, and this commit would take them out of both\n" +
		"fix: restore the rows `| Enrolment | enrolled |` and `| Implementation | ze |` in the Meta table of " + accountSummaryRel
	none := scopeText(scopeNone)
	for name, one := range map[string]struct{ record, receipt map[string]string }{
		"no record":  {},
		"his record": {map[string]string{accountScopeRel: none}, map[string]string{accountReceiptRel: digestOf(none)}},
	} {
		moved := maps.Clone(counted)
		swap(t, moved, accountSummaryRel, enrolledRow, "| Enrolment | out-of-scope |")
		maps.Copy(moved, one.record)
		if got := judgeWhole(t, counted, moved, one.receipt); got != want {
			t.Errorf("%s: the check answered:\n%s\nwant:\n%s", name, got, want)
		}
	}
}
