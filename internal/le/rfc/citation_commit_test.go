// Design: docs/contributing/rfc-conformance-gates.md -- what a commit is refused for
package rfc

import (
	"errors"
	"maps"
	"slices"
	"testing"

	"github.com/ze-software/ze/internal/le/commit/changecheck"
)

const (
	citedRel  = "internal/core/widget/widget.go"
	citedText = "package widget\n\n// RFC 9999 Section 2: the widget is sent.\nfunc Send() {}\n"
	plainText = "package widget\n\nfunc Send() {}\n"
	countWhy  = "\nthe published share of proven requirements would leave out an RFC the code follows, and no page would say so"
	askThomas = "ask Thomas whether rfc9999 is in scope. Removing the comment is not a fix: the code would still follow the RFC. " +
		"He answers from his own terminal with the line below, and this commit carries the record it writes, " + accountScopeRel +
		". With none, the record is enough. With a profile's name, the commit also carries " + accountSummaryRel +
		", written and finished in that profile with /ze-rfc.\n" + accountScopeLine
)

// firstCitation is the whole refusal of a commit that cites the fixture RFC at
// sites, over a tree that holds nothing of it.
func firstCitation(sites string) string {
	return "shipped Go cites rfc9999 by section for the first time, at " + sites + ", and the RFC is not accounted for: " +
		accountSummaryRel + " does not exist, and neither does a scope record, " + accountScopeRel + countWhy + "\nfix: " + askThomas
}

// judgeWhole runs every judge of `rfc check` over the commit from before to
// after, in a checkout that holds disk.
func judgeWhole(t *testing.T, before, after, disk map[string]string) string {
	t.Helper()
	change := commitOf(before, after)
	change.Root = fixtureTree(t, disk)
	text, err := judgeChange(change)
	if err != nil {
		t.Fatal(err)
	}
	return text
}

// VALIDATES: AC-1 -- a citation is a line comment that opens with the RFC and
// its section or appendix, wherever the comment sits, in a file that parses or
// not.
// PREVENTS: a refusal over prose, over a string, or a citation that goes unseen.
func TestCitationShapeIgnoresIncidentalProse(t *testing.T) {
	for _, one := range []struct {
		name, text string
		want       []rfcCitation
	}{
		{"a section", citedText, []rfcCitation{{"rfc9999", 3}}},
		{"an appendix", "package widget\n// RFC 7600 Appendix A\n", []rfcCitation{{"rfc7600", 2}}},
		{"several sections", "package widget\n// RFC 7600 Sections 5 and 6\n", []rfcCitation{{"rfc7600", 2}}},
		{"after code", "package widget\n\nconst hold = 90 // RFC 7600 Section 5\n", []rfcCitation{{"rfc7600", 3}}},
		{"a number with a leading zero", "package widget\n// RFC 0791 Section 3\n", []rfcCitation{{"rfc791", 2}}},
		{"a file that does not parse", "package widget\n\nfunc (\n// RFC 7600 Section 5\n", []rfcCitation{{"rfc7600", 4}}},
		{"under a line directive", "package widget\n//line other.go:90\n// RFC 7600 Section 5\n", []rfcCitation{{"rfc7600", 3}}},
		{"requirement wording", "package widget\n// RFC 2119 wording is used here.\n", nil},
		{"a timestamp format", "package widget\n// RFC 3339 timestamps, as RFC 3339 Section 5.6 has them.\n", nil},
		{"a mention inside a sentence", "package widget\n// The hold time of RFC 7600 Section 5.\n", nil},
		{"a string literal", "package widget\n\nconst s = \"// RFC 7600 Section 5\"\n", nil},
		{"a raw string literal", "package widget\n\nconst s = `\n// RFC 7600 Section 5\n`\n", nil},
		{"inside a block comment", "package widget\n/*\n// RFC 7600 Section 5\n*/\n", nil},
		{"no number an RFC has", "package widget\n// RFC 0 Section 5\n", nil},
	} {
		if got := citationsIn(one.text); !slices.Equal(got, one.want) {
			t.Errorf("%s: citationsIn = %v, want %v", one.name, got, one.want)
		}
	}
}

// VALIDATES: AC-1 -- the first citation of an RFC nothing accounts for is
// refused, once per RFC, naming every file and line. An RFC the parent's shipped
// Go cites, and a file that is not shipped Go, are not judged.
// PREVENTS: existing debt or a moved comment holding a commit, and a test that
// cites an RFC passing for shipped code that already did.
func TestCitationJudgesOnlyAnRFCTheParentDoesNotCite(t *testing.T) {
	const other = "internal/core/other/other.go"
	otherCites := "package other\n\n\n// RFC 9999 Appendix A\nfunc Other() {}\n"
	for _, one := range []struct {
		name          string
		before, after map[string]string
		want          string
	}{
		{"new file", nil, map[string]string{citedRel: citedText}, firstCitation(citedRel + ":3")},
		{"new comment in a held file", map[string]string{citedRel: plainText}, map[string]string{citedRel: citedText}, firstCitation(citedRel + ":3")},
		{"two files", nil, map[string]string{citedRel: citedText, other: otherCites}, firstCitation(other + ":4, " + citedRel + ":3")},
		{"only a test of the parent cites it", map[string]string{"internal/core/widget/widget_test.go": citedText},
			map[string]string{"internal/core/widget/widget_test.go": citedText, citedRel: citedText}, firstCitation(citedRel + ":3")},
		{"another shipped file of the parent cites it", map[string]string{other: otherCites},
			map[string]string{other: otherCites, citedRel: citedText}, ""},
		{"the comment moves with its file", map[string]string{other: citedText}, map[string]string{citedRel: citedText}, ""},
		{"the comment stays while the file changes", map[string]string{citedRel: citedText}, map[string]string{citedRel: citedText + "\nfunc Count() {}\n"}, ""},
		{"a test file", nil, map[string]string{"internal/core/widget/widget_test.go": citedText}, ""},
		{"a fixture", nil, map[string]string{"internal/core/widget/testdata/widget.go": citedText}, ""},
		{"outside the shipped trees", nil, map[string]string{"internal/le/widget/widget.go": citedText}, ""},
		{"a string literal", nil, map[string]string{citedRel: "package widget\n\nconst s = \"// RFC 9999 Section 2\"\n"}, ""},
	} {
		if got := judgeWhole(t, one.before, one.after, nil); got != one.want {
			t.Errorf("%s: the check answered:\n%s\nwant:\n%s", one.name, got, one.want)
		}
	}
}

// VALIDATES: AC-1, AC-2 -- the refusal states what the tree holds of the RFC and
// the fix that state owes, and an RFC that is accounted for is accepted.
// PREVENTS: an author who has a summary to finish being sent to Thomas.
func TestCitationRefusalFollowsTheStateOfTheRFC(t *testing.T) {
	counted := countedFiles(t)
	backlog := maps.Clone(counted)
	swap(t, backlog, accountSummaryRel, "| Enrolment | enrolled |", "| Enrolment | backlog |")
	for name, one := range map[string]struct {
		before map[string]string
		want   string
	}{
		"counted": {before: counted},
		"in the backlog": {before: backlog, want: "shipped Go cites rfc9999 by section for the first time, at " + citedRel +
			":3, and the RFC is not accounted for: " + accountSummaryRel + " declares Enrolment backlog, so none of its requirements is checked" +
			countWhy + "\nfix: finish " + accountSummaryRel + " with /ze-rfc: enroll it, walk the RFC's text into " + accountSignOffRel +
			", and name its aggregate in the `Support` row. Carry both files in this commit. This names what is still missing:\n./le rfc check"},
	} {
		after := maps.Clone(one.before)
		after[citedRel] = citedText
		if got := judgeWhole(t, one.before, after, nil); got != one.want {
			t.Errorf("%s: the check answered:\n%s\nwant:\n%s", name, got, one.want)
		}
	}
}

// VALIDATES: the judges run in one order, their refusals stand a blank line
// apart, and the contradiction both scope judges find is printed once.
// PREVENTS: an author reading one problem as two.
func TestRFCCheckJoinsItsRefusals(t *testing.T) {
	counted := countedFiles(t)
	before := maps.Clone(counted)
	delete(before, accountSummaryRel)
	delete(before, accountSignOffRel)
	after := maps.Clone(counted)
	after[accountScopeRel] = scopeText("none")
	after[citedRel] = "package widget\n\n// RFC 7600 Section 5: the hold time.\nfunc Send() {}\n"
	want := "the scope record of rfc9999 says none, and " + accountSummaryRel + " is enrolled\n" +
		"an RFC out of scope owes nothing, and an enrolled summary counts in the published share\n" +
		"fix: ask Thomas which one holds. When the RFC is in scope, he names its profile from his own terminal:\n" + accountScopeLine +
		"\n\nshipped Go cites rfc7600 by section for the first time, at " + citedRel + ":3, and the RFC is not accounted for: " +
		"standards/rfc/short/rfc7600.md does not exist, and neither does a scope record, standards/rfc/scope/rfc7600.md" + countWhy +
		"\nfix: ask Thomas whether rfc7600 is in scope. Removing the comment is not a fix: the code would still follow the RFC. " +
		"He answers from his own terminal with the line below, and this commit carries the record it writes, standards/rfc/scope/rfc7600.md" +
		". With none, the record is enough. With a profile's name, the commit also carries standards/rfc/short/rfc7600.md" +
		", written and finished in that profile with /ze-rfc.\n" +
		`./le rfc scope stem rfc7600 profile <name or none> use "<what Ze's code does under the RFC>" words "<his decision>"`
	if got := judgeWhole(t, before, after, map[string]string{accountReceiptRel: digestOf(scopeText("none"))}); got != want {
		t.Errorf("the check answered:\n%s\nwant:\n%s", got, want)
	}
}

// VALIDATES: AC-8 -- each judge reads the text the commit carries. The checkout
// holds what a `hunks` selection left behind, and it changes no verdict.
// PREVENTS: another session's edit holding a commit, or hiding its drift.
func TestNewChecksJudgeTheCarriedHunks(t *testing.T) {
	counted := countedFiles(t)
	uncounted := maps.Clone(counted)
	swap(t, uncounted, accountSummaryRel, "| Enrolment | enrolled |", "| Enrolment | backlog |")
	edited := maps.Clone(counted)
	edited[accountSummaryRel] += "\nA note.\n"
	for _, one := range []struct {
		name                 string
		before, after, drift map[string]string
		want                 string
	}{
		{"a citation", map[string]string{citedRel: plainText}, map[string]string{citedRel: plainText + "\n// mine\n"},
			map[string]string{citedRel: citedText}, firstCitation(citedRel + ":3")},
		{"a summary", counted, edited, uncounted,
			accountSummaryRel + " was enrolled, and now declares Enrolment backlog and Implementation ze\n" +
				"its requirements were checked and counted, and this commit would take them out of both\n" +
				"fix: restore the rows `| Enrolment | enrolled |` and `| Implementation | ze |` in the Meta table of " + accountSummaryRel},
	} {
		if got := judgeWhole(t, one.before, one.after, one.drift); got != "" {
			t.Errorf("%s: drift the commit does not carry was refused:\n%s", one.name, got)
		}
		if got := judgeWhole(t, one.before, one.drift, one.after); got != one.want {
			t.Errorf("%s: the drift the commit carries was answered:\n%s\nwant:\n%s", one.name, got, one.want)
		}
	}
}

// VALIDATES: AC-9 -- a side of the commit nobody can read is an error naming the
// input, for the citation judge and for the summary judge.
// PREVENTS: a parent nobody could read passing for one that cites nothing.
func TestNewChecksAnswerAnErrorWhenAnInputCannotBeRead(t *testing.T) {
	failed := errors.New("input/output error")
	broken := func(string) (string, bool, error) { return "", false, failed }
	unread := func(rel string) string {
		return rel + " cannot be read\na check that could not read its input has judged nothing: input/output error\n" +
			"fix: make " + rel + " readable, then run the same command again"
	}
	cites := func() changecheck.Change { return commitOf(nil, map[string]string{citedRel: citedText}) }
	counted := countedFiles(t)
	edited := maps.Clone(counted)
	edited[accountSummaryRel] += "\nA note.\n"
	for _, one := range []struct {
		name   string
		change changecheck.Change
		cut    func(*changecheck.Change)
		want   string
	}{
		{"the carried Go", cites(), func(c *changecheck.Change) { c.After = broken }, unread(citedRel)},
		{"the parent's text of the Go", cites(), func(c *changecheck.Change) { c.Before = broken }, unread(citedRel)},
		{"the parent's shipped Go", cites(), func(c *changecheck.Change) {
			c.BeforeUnder = func(string) (map[string]string, error) { return nil, failed }
		}, "the shipped Go under api/proto cannot be read at the commit's parent\n" +
			"a check that could not read its input has judged nothing: input/output error\n" +
			"fix: repair the repository until this lists its objects, then run the same command again:\ngit fsck --connectivity-only"},
		{"the carried summary", commitOf(counted, edited), func(c *changecheck.Change) { c.After = broken }, unread(accountSummaryRel)},
		{"the sign-off beside it", commitOf(counted, edited), func(c *changecheck.Change) {
			held := c.Before
			c.Before = func(rel string) (string, bool, error) {
				if rel == accountSignOffRel {
					return "", false, failed
				}
				return held(rel)
			}
		}, unread(accountSignOffRel)},
	} {
		one.change.Root = t.TempDir()
		one.cut(&one.change)
		text, err := judgeChange(one.change)
		if err == nil || err.Error() != one.want {
			t.Errorf("%s: the check answered %q, %v\nwant the error %q", one.name, text, err, one.want)
		}
	}
}
