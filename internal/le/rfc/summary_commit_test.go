// Design: docs/contributing/rfc-conformance-gates.md -- what a commit is refused for
package rfc

import (
	"maps"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/le/commit/changecheck"
)

const (
	fixtureRow       = "- [ ] [" + FixtureRequirement + "] [MUST] A speaker MUST send the widget (§2)\n"
	secondRow        = "- [ ] [RFC9999-3-1] [MUST] A speaker MUST count the widget (§3)\n"
	enrolledRow      = "| Enrolment | enrolled |"
	publicRow        = "| Support | bgp-core |\n| Support area | Widgets |\n"
	privateRow       = "| Support | - |\n| Aggregate | bgp-core |\n"
	correctionRecord = "standards/rfc/corrections/" + FixtureStem + ".md"
	walkFix          = "This starts the walk:\n./le rfc extraction create stem rfc9999"
)

// judgeForm runs judgeSummaries over a commit that removes no summary, so the
// judge asks nobody whether the RFC is cited.
func judgeForm(t *testing.T, change changecheck.Change) string {
	t.Helper()
	text, err := judgeSummaries(change, func(stem string) (bool, error) {
		t.Errorf("the judge asked whether %s is cited, for a commit that removes no summary", stem)
		return false, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return text
}

// VALIDATES: AC-6 -- each problem a tree can hold of a summary is refused when
// the commit brings it, with the whole message, and passes when the parent
// already had it, so a partial repair lands.
// PREVENTS: an RFC leaving the published count in silence, and an author who
// cannot land half a repair.
func TestSummaryRefusesOnlyNewProblemKinds(t *testing.T) {
	counted := countedFiles(t)
	for _, one := range []struct {
		name  string
		bring func(*testing.T, map[string]string)
		want  string
	}{
		{"does not parse", func(t *testing.T, files map[string]string) {
			t.Helper()
			swap(t, files, accountSummaryRel, fixtureRow, fixtureRow+fixtureRow)
		}, accountSummaryRel + " does not parse: " + accountSummaryRel + ": duplicate requirement id RFC9999-2-1 (lines 19 and 20). IDs are permanent and unique.\n" +
			"no gate and no figure can read its requirements, so the published count would lose them\n" +
			"fix: correct " + accountSummaryRel + " as the first line says. This names what is still wrong:\n./le rfc check"},
		{"no longer enrolled", func(t *testing.T, files map[string]string) {
			t.Helper()
			swap(t, files, accountSummaryRel, enrolledRow, "| Enrolment | backlog |")
		}, accountSummaryRel + " was enrolled, and now declares Enrolment backlog and Implementation ze\n" +
			"its requirements were checked and counted, and this commit would take them out of both\n" +
			"fix: restore the rows `| Enrolment | enrolled |` and `| Implementation | ze |` in the Meta table of " + accountSummaryRel},
		{"no public row", func(t *testing.T, files map[string]string) {
			t.Helper()
			swap(t, files, accountSummaryRel, publicRow, privateRow)
		}, accountSummaryRel + " is enrolled, and its `Support` row is `-`, so it has no public row\n" +
			"an RFC with no public row leaves the published share, and its open requirements are shown nowhere\n" +
			"fix: write the row `| Support | bgp-core |` in the Meta table of " + accountSummaryRel +
			", with a `Support area` row beside it, and delete the `Aggregate` row"},
		{"no sign-off", func(t *testing.T, files map[string]string) {
			t.Helper()
			delete(files, accountSignOffRel)
		}, accountSummaryRel + " is enrolled, and it has no extraction sign-off, " + accountSignOffRel + "\n" +
			"nothing bounds the requirements the summary missed, so the published share leaves the RFC out\n" +
			"fix: walk the RFC's text into " + accountSignOffRel + " with /ze-rfc until every site is classified, and carry that file in this commit. " + walkFix},
	} {
		t.Run(one.name, func(t *testing.T) {
			broken := maps.Clone(counted)
			one.bring(t, broken)
			if got := judgeForm(t, commitOf(counted, broken)); got != one.want {
				t.Errorf("the judge answered:\n%s\nwant:\n%s", got, one.want)
			}
			edited := maps.Clone(broken)
			edited[accountSummaryRel] += "\nA note.\n"
			if got := judgeForm(t, commitOf(broken, edited)); got != "" {
				t.Errorf("a problem the parent already had was refused:\n%s", got)
			}
		})
	}
	t.Run("a repair in steps", func(t *testing.T) {
		broken := maps.Clone(counted)
		swap(t, broken, accountSummaryRel, fixtureRow, fixtureRow+fixtureRow)
		delete(broken, accountSignOffRel)
		repaired := maps.Clone(counted)
		delete(repaired, accountSignOffRel)
		if got := judgeForm(t, commitOf(broken, repaired)); got != "" {
			t.Errorf("a summary that parses again was refused for what its parent hid:\n%s", got)
		}
	})
}

// VALIDATES: AC-6 -- a new summary that lists gated requirements is enrolled, or
// declares a disposition that owes no gate. One that was enrolled may not take
// such a disposition. A draft's summary is held to its enrolment too.
// PREVENTS: requirements written down where no gate reads them.
func TestNewSummaryIsEnrolledOrOwesNoGate(t *testing.T) {
	counted := countedFiles(t)
	absent := maps.Clone(counted)
	delete(absent, accountSummaryRel)
	as := func(enrolment string) map[string]string {
		files := maps.Clone(counted)
		swap(t, files, accountSummaryRel, enrolledRow, "| Enrolment | "+enrolment+" |")
		return files
	}
	const draftRel = "standards/rfc/short/draft-x-widget.md"
	draft := func(files map[string]string) map[string]string {
		return map[string]string{FixtureAggregateRel: FixtureAggregateProfile,
			draftRel: strings.ReplaceAll(files[accountSummaryRel], FixtureRequirement, "DRAFT-X-WIDGET-2-1")}
	}
	restore := "its requirements were checked and counted, and this commit would take them out of both\n" +
		"fix: restore the rows `| Enrolment | enrolled |` and `| Implementation | ze |` in the Meta table of "
	for _, one := range []struct {
		name          string
		before, after map[string]string
		want          string
	}{
		{"new and finished", absent, counted, ""},
		{"new and out of scope", absent, as("out-of-scope"), ""},
		{"new in the backlog", absent, as("backlog"), accountSummaryRel + " is new and lists 1 gated requirement(s), and it declares Enrolment backlog\n" +
			"no gate would check those requirements, and the published count would not hold them\n" +
			"fix: write the row `| Enrolment | enrolled |` in the Meta table of " + accountSummaryRel + ", and walk the RFC's text into " +
			accountSignOffRel + " with /ze-rfc. " + walkFix},
		{"enrolled, then out of scope", counted, as("out-of-scope"),
			accountSummaryRel + " was enrolled, and now declares Enrolment out-of-scope and Implementation ze\n" + restore + accountSummaryRel},
		{"a draft no longer enrolled", draft(counted), draft(as("backlog")),
			draftRel + " was enrolled, and now declares Enrolment backlog and Implementation ze\n" + restore + draftRel},
	} {
		if got := judgeForm(t, commitOf(one.before, one.after)); got != one.want {
			t.Errorf("%s: the judge answered:\n%s\nwant:\n%s", one.name, got, one.want)
		}
	}
}

// VALIDATES: AC-6 -- a requirement row leaves a summary only with the paragraph
// that retires it, in the tree the commit leaves.
// PREVENTS: an obligation deleted because it was hard to meet.
func TestSummaryLosingARequirementIsRefused(t *testing.T) {
	summary := func(enrolment, rows string) map[string]string {
		files := FixtureFiles()
		swap(t, files, accountSummaryRel, enrolledRow, "| Enrolment | "+enrolment+" |")
		swap(t, files, accountSummaryRel, fixtureRow, rows)
		return files
	}
	refused := accountSummaryRel + " no longer lists RFC9999-3-1\n" +
		"a requirement id is permanent, and deleting its row drops the obligation with nothing to say so\n" +
		"fix: put each row back in " + accountSummaryRel + ". When no sentence of the RFC states it, carry instead a `Retired` paragraph for each id in " +
		correctionRecord + ", in the format standards/rfc/corrections/README.md shows"
	for _, one := range []struct {
		name, enrolment, record, want string
	}{
		{"no record", "backlog", "", refused},
		{"retired", "backlog", "# RFC 9999\n\nRetired 2026-12-21: `RFC9999-3-1` read §2 and §3.\n", ""},
		{"another id retired", "backlog", "# RFC 9999\n\nRetired 2026-12-21: `RFC9999-3-2` read §2 and §3.\n", refused},
		{"a summary that owes no gate", "out-of-scope", "", ""},
	} {
		after := summary(one.enrolment, fixtureRow)
		if one.record != "" {
			after[correctionRecord] = one.record
		}
		if got := judgeForm(t, commitOf(summary(one.enrolment, fixtureRow+secondRow), after)); got != one.want {
			t.Errorf("%s: the judge answered:\n%s\nwant:\n%s", one.name, got, one.want)
		}
	}
}

// wholeTreeRequirements answers the rows of the fixture summary in a checkout,
// as the whole-tree check reads them.
func wholeTreeRequirements(t *testing.T, root string) []Requirement {
	t.Helper()
	rows, err := parseSummaryFile(root, filepath.Join(root, filepath.FromSlash(accountSummaryRel)))
	if err != nil {
		t.Fatal(err)
	}
	return rows
}

// VALIDATES: AC-6 -- a gated row of an enrolled RFC keeps a gated level, unless
// the tree the commit leaves holds the correction that authorizes the lower one.
// Each verdict is compared with checkLevelRatchet's over the same tree.
// PREVENTS: a requirement leaving the published count under its own id, and a
// commit that passes here and is refused by `./le rfc check`.
func TestSummaryLoweringAGatedLevelIsRefused(t *testing.T) {
	const shouldRow = "- [ ] [" + FixtureRequirement + "] [SHOULD] A speaker MUST send the widget (§2)\n"
	const mayText = "2.  Widgets\n\n   A speaker SHOULD send the widget to each peer.\n"
	summary := func(enrolment, row, record string) map[string]string {
		files := FixtureFiles()
		files[accountSourceRel] = mayText
		swap(t, files, accountSummaryRel, enrolledRow, "| Enrolment | "+enrolment+" |")
		swap(t, files, accountSummaryRel, fixtureRow, row)
		if record != "" {
			files[correctionRecord] = "# RFC 9999\n\n" + record + "\n"
		}
		return files
	}
	refused := accountSummaryRel + " takes RFC9999-2-1 (MUST to SHOULD) out of the gated requirements\n" +
		"the row keeps its id and its tests, so nothing else would show that Ze no longer owes them\n" +
		"fix: restore each level in " + accountSummaryRel + ". When the document itself states the lower strength, carry instead a `Correction` paragraph for each id in " +
		correctionRecord + ", in the format standards/rfc/corrections/README.md shows"
	for _, one := range []struct {
		name, enrolment, from, to, record, want string
	}{
		{"no record", "enrolled", fixtureRow, shouldRow, "", refused},
		{"corrected", "enrolled", fixtureRow, shouldRow,
			"Correction 2026-12-21: `RFC9999-2-1` misread §2, which says \"A speaker SHOULD send the widget to each peer.\"", ""},
		{"a quote the RFC does not hold", "enrolled", fixtureRow, shouldRow,
			"Correction 2026-12-21: `RFC9999-2-1` misread §2, which says \"A speaker SHOULD keep the widget from each peer.\"", refused},
		{"another id corrected", "enrolled", fixtureRow, shouldRow,
			"Correction 2026-12-21: `RFC9999-2-2` misread §2, which says \"A speaker SHOULD send the widget to each peer.\"", refused},
		{"a retirement is no correction", "enrolled", fixtureRow, shouldRow,
			"Retired 2026-12-21: `RFC9999-2-1` read §2, \"A speaker SHOULD send the widget to each peer.\"", refused},
		{"raised", "enrolled", shouldRow, fixtureRow, "", ""},
		{"not enrolled", "backlog", fixtureRow, shouldRow, "", ""},
	} {
		before, after := summary(one.enrolment, one.from, ""), summary(one.enrolment, one.to, one.record)
		if got := judgeForm(t, commitOf(before, after)); got != one.want {
			t.Errorf("%s: the judge answered:\n%s\nwant:\n%s", one.name, got, one.want)
		}
		root := fixtureTree(t, after)
		enrolled := map[string]bool{FixtureStem: one.enrolment == "enrolled"}
		levels := map[string]string{FixtureRequirement: wholeTreeRequirements(t, fixtureTree(t, before))[0].Level}
		whole := checkLevelRatchet(root, wholeTreeRequirements(t, root), enrolled, levels, enrolled)
		if (len(whole) != 0) != (one.want != "") {
			t.Errorf("%s: the whole-tree check answered %q, and the commit judge %q", one.name, whole, one.want)
		}
	}
	t.Run("the RFC's text is absent", func(t *testing.T) {
		before, after := summary("enrolled", fixtureRow, ""), summary("enrolled", shouldRow, "")
		delete(before, accountSourceRel)
		delete(after, accountSourceRel)
		want := refused + ". The quote is compared with the document's own text, which the repository does not hold: " +
			"fetch it with `curl -o standards/rfc/full/rfc9999.txt https://www.rfc-editor.org/rfc/rfc9999.txt`"
		if got := judgeForm(t, commitOf(before, after)); got != want {
			t.Errorf("the judge answered:\n%s\nwant:\n%s", got, want)
		}
	})
}

// VALIDATES: AC-6 -- a new summary that is not enrolled is refused by the commit
// judge exactly when checkNewSummaries refuses it, over the same tree. A commit
// that adds an out-of-scope summary passes both.
// PREVENTS: a backlog summary that lists none of the obligations its RFC states
// landing, and `./le rfc check` going red after it did.
func TestNewSummaryIsJudgedAsTheWholeTreeJudgesIt(t *testing.T) {
	const mustText = "2.  Widgets\n\n   A speaker MUST send the widget.\n"
	const quietText = "2.  Widgets\n\n   A speaker sends the widget.\n"
	walk := "walk the RFC's text into " + accountSignOffRel + " with /ze-rfc. "
	uncheckedWhy := "no gate would check those requirements, and the published count would not hold them\n"
	uncounted := func(state string) string {
		return accountSummaryRel + " is new and lists 1 gated requirement(s), and it declares " + state + "\n" + uncheckedWhy +
			"fix: when Ze's own Go does not implement the RFC, write the row `| Enrolment | out-of-scope |` with a dated reason in the Meta table of " +
			accountSummaryRel + ". When it does, write the rows `| Enrolment | enrolled |` and `| Implementation | ze |` there, and " + walk + walkFix
	}
	rowless := accountSummaryRel + " is new and lists no gated requirement, and the RFC's text holds 1 MUST-level keyword(s)\n" +
		"a summary that missed its requirements reads the same as an RFC that has none\n" +
		"fix: list those obligations in " + accountSummaryRel + ", write the row `| Enrolment | enrolled |` in its Meta table, and " + walk +
		"Record a keyword that binds no speaker there as not-a-requirement. " + walkFix
	rowlessUncounted := accountSummaryRel + " is new and lists no gated requirement, and the RFC's text holds 1 MUST-level keyword(s)\n" +
		"a summary that missed its requirements reads the same as an RFC that has none\n" +
		"fix: list those obligations in " + accountSummaryRel + ". When Ze's own Go does not implement the RFC, write the row " +
		"`| Enrolment | out-of-scope |` with a dated reason in its Meta table. When it does, write the rows " +
		"`| Enrolment | enrolled |` and `| Implementation | ze |` there, and " + walk +
		"Record a keyword that binds no speaker there as not-a-requirement. " + walkFix
	emptyScope := accountSummaryRel + " is new, declares Enrolment out-of-scope, and lists no gated requirement\n" +
		"that disposition says the requirements are written down and the feature alone is declined, so an empty list records nothing\n" +
		"fix: list the RFC's MUST-level obligations in " + accountSummaryRel + " with /ze-rfc. When its text states none, declare " +
		"`| Enrolment | non-normative |` with a reason that cites the text"
	for _, one := range []struct {
		name, old, replacement, row, source, want string
	}{
		{"backlog, no rows, a MUST in the text", enrolledRow, "| Enrolment | backlog |", "", mustText, rowless},
		{"backlog, no rows, no MUST in the text", enrolledRow, "| Enrolment | backlog |", "", quietText, ""},
		{"non-normative, no rows, a MUST in the text", enrolledRow, "| Enrolment | non-normative |", "", mustText, rowlessUncounted},
		{"third-party, no rows, a MUST in the text", "| Implementation | ze |", "| Implementation | third-party |", "", mustText, rowlessUncounted},
		{"out of scope, no rows, a MUST in the text", enrolledRow, "| Enrolment | out-of-scope |", "", mustText, emptyScope},
		{"out of scope, no rows, no MUST in the text", enrolledRow, "| Enrolment | out-of-scope |", "", quietText, emptyScope},
		{"out of scope, with its rows", enrolledRow, "| Enrolment | out-of-scope |", fixtureRow, mustText, ""},
		{"non-normative, with gated rows", enrolledRow, "| Enrolment | non-normative |", fixtureRow, mustText, uncounted("Enrolment non-normative")},
		{"third-party, with gated rows", "| Implementation | ze |", "| Implementation | third-party |", fixtureRow, mustText,
			uncounted("Implementation third-party")},
	} {
		after := FixtureFiles()
		after[accountSourceRel] = one.source
		// A dated reason, so that checkOutOfScope below judges the list alone.
		swap(t, after, accountSummaryRel, "| Enrolment reason | the fixture RFC,", "| Enrolment reason | 2026-12-21: the fixture RFC,")
		swap(t, after, accountSummaryRel, one.old, one.replacement)
		swap(t, after, accountSummaryRel, fixtureRow, one.row)
		before := maps.Clone(after)
		delete(before, accountSummaryRel)
		if got := judgeForm(t, commitOf(before, after)); got != one.want {
			t.Errorf("%s: the judge answered:\n%s\nwant:\n%s", one.name, got, one.want)
		}
		root := fixtureTree(t, after)
		meta, err := ParseMeta(after[accountSummaryRel], FixtureStem, accountSummaryRel)
		if err != nil {
			t.Fatal(err)
		}
		whole := checkNewSummaries(NewDeriver(root), map[string]bool{FixtureStem: true}, map[string]bool{"rfc9998": true},
			map[string]bool{}, wholeTreeRequirements(t, root), map[string]string{}, true, map[string]Meta{FixtureStem: meta})
		if meta.OutOfScope() {
			whole = append(whole, checkOutOfScope(accountSummaryRel+": ", &meta, gatedCounts(wholeTreeRequirements(t, root))[FixtureStem])...)
		}
		if (len(whole) != 0) != (one.want != "") {
			t.Errorf("%s: the whole-tree check answered %q, and the commit judge %q", one.name, whole, one.want)
		}
	}
}

// VALIDATES: AC-6 -- a summary is removed only once no shipped Go of the tree
// the commit leaves cites the RFC.
// PREVENTS: the count emptied by deleting what it counts.
func TestSummaryRemovedWhileCitedIsRefused(t *testing.T) {
	refused := "this commit removes " + accountSummaryRel + ", and shipped Go still cites rfc9999\n" +
		"the code would follow an RFC whose requirements no file lists, and the published count would lose them\n" +
		"fix: take `remove " + accountSummaryRel + "` out of this commit, or carry in it the removal of the code that follows the RFC"
	const test = "internal/core/widget/widget_test.go"
	for _, one := range []struct {
		name          string
		before, after map[string]string
		want          string
	}{
		{"still cited", map[string]string{citedRel: citedText}, map[string]string{citedRel: citedText}, refused},
		{"cited by a file the commit edits", map[string]string{citedRel: citedText},
			map[string]string{citedRel: citedText + "\nfunc Count() {}\n"}, refused},
		{"the citation leaves with it", map[string]string{citedRel: citedText}, map[string]string{citedRel: plainText}, ""},
		{"the citing file leaves with it", map[string]string{citedRel: citedText}, nil, ""},
		{"only a test cites it", map[string]string{test: citedText}, map[string]string{test: citedText}, ""},
	} {
		before, after := FixtureFiles(), FixtureFiles()
		delete(after, accountSummaryRel)
		maps.Copy(before, one.before)
		maps.Copy(after, one.after)
		if got := judgeWhole(t, before, after, nil); got != one.want {
			t.Errorf("%s: the check answered:\n%s\nwant:\n%s", one.name, got, one.want)
		}
	}
}
