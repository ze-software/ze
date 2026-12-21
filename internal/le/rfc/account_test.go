// Design: docs/contributing/rfc-conformance-gates.md -- the accounted-for answer
package rfc

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The paths of the one RFC these fixtures hold, and the line Thomas runs for it.
const (
	accountSummaryRel = "standards/rfc/short/" + FixtureStem + ".md"
	accountSignOffRel = "standards/rfc/extraction/" + FixtureStem + ".json"
	accountSourceRel  = "standards/rfc/full/" + FixtureStem + ".txt"
	accountScopeRel   = "standards/rfc/scope/" + FixtureStem + ".md"
	accountScopeLine  = `./le rfc scope stem rfc9999 profile <name or none> use "<what Ze's code does under the RFC>" words "<his decision>"`
)

// scopeText is a scope record of the fixture RFC naming profile.
func scopeText(profile string) string {
	record := scopeRecord{Stem: FixtureStem, Profile: profile, Use: "sends the widget",
		Decision: "leave it as I said", Date: "2026-12-21"}
	return record.render()
}

// countedFiles answers a tree whose one RFC is enrolled, walked and published.
// The sign-off is written by the production walk over a temporary checkout.
func countedFiles(t *testing.T) map[string]string {
	t.Helper()
	files := FixtureFiles()
	files[accountSourceRel] = "2.  Widgets\n\n   A speaker MUST send the widget.\n"
	root := fixtureTree(t, files)
	if err := FixtureProof(root, FixtureStem, map[string]string{"2:1": FixtureRequirement}); err != nil {
		t.Fatalf("the fixture sign-off: %v", err)
	}
	signOff, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(accountSignOffRel)))
	if err != nil {
		t.Fatal(err)
	}
	files[accountSignOffRel] = string(signOff)
	return files
}

// swap replaces the one occurrence of old in files[rel], failing when the
// fixture no longer holds it: a mutation that changes nothing proves nothing.
func swap(t *testing.T, files map[string]string, rel, old, replacement string) {
	t.Helper()
	if strings.Count(files[rel], old) != 1 {
		t.Fatalf("%s holds %q %d times, want once", rel, old, strings.Count(files[rel], old))
	}
	files[rel] = strings.Replace(files[rel], old, replacement, 1)
}

// VALIDATES: AC-2 -- each row of the accounted-for table, read through a
// LeavesReader alone, with the sentence a refusal quotes.
// PREVENTS: a declined or a reference copy, a broken summary, or a profile with
// no summary yet passing for an RFC the count speaks for.
func TestAccountForEachState(t *testing.T) {
	const enrolled, ze = "| Enrolment | enrolled |", "| Implementation | ze |"
	enrolment := func(kind string) func(*testing.T, map[string]string) {
		return func(t *testing.T, files map[string]string) {
			t.Helper()
			swap(t, files, accountSummaryRel, enrolled, "| Enrolment | "+kind+" |")
		}
	}
	only := func(rel, text string) func(*testing.T, map[string]string) {
		return func(_ *testing.T, files map[string]string) {
			delete(files, accountSummaryRel)
			delete(files, accountSignOffRel)
			delete(files, accountSourceRel)
			if rel != "" {
				files[rel] = text
			}
		}
	}
	const absent = accountSummaryRel + " does not exist, and neither does a scope record, " + accountScopeRel
	for _, one := range []struct {
		name       string
		change     func(*testing.T, map[string]string)
		state      AccountState
		detail     string
		accounted  bool
		hasSummary bool
	}{
		{"counted", func(*testing.T, map[string]string) {}, accountCounted,
			accountSummaryRel + " is enrolled, walked and published", true, true},
		{"third-party in backlog", func(t *testing.T, files map[string]string) {
			t.Helper()
			enrolment("backlog")(t, files)
			swap(t, files, accountSummaryRel, ze, "| Implementation | third-party |")
		}, accountOtherImplementer, accountSummaryRel + " declares Implementation third-party", true, true},
		{"foundation", func(t *testing.T, files map[string]string) {
			t.Helper()
			swap(t, files, accountSummaryRel, ze, "| Implementation | foundation |")
		}, accountOtherImplementer, accountSummaryRel + " declares Implementation foundation", true, true},
		{"out of scope", enrolment("out-of-scope"), accountNotGated,
			accountSummaryRel + " declares Enrolment out-of-scope", true, true},
		{"non-normative", enrolment("non-normative"), accountNotGated,
			accountSummaryRel + " declares Enrolment non-normative", true, true},
		{"source-restricted", enrolment("source-restricted"), accountNotGated,
			accountSummaryRel + " declares Enrolment source-restricted", true, true},
		{"backlog", enrolment("backlog"), accountUnfinished,
			accountSummaryRel + " declares Enrolment backlog, so none of its requirements is checked", false, true},
		{"blocked", enrolment("blocked"), accountUnfinished,
			accountSummaryRel + " declares Enrolment blocked, so none of its requirements is checked", false, true},
		{"no sign-off", func(_ *testing.T, files map[string]string) { delete(files, accountSignOffRel) }, accountUnfinished,
			accountSummaryRel + " is enrolled and not finished: it has no extraction sign-off, " + accountSignOffRel, false, true},
		{"a sign-off the text moved under", func(t *testing.T, files map[string]string) {
			t.Helper()
			swap(t, files, accountSourceRel, "the widget", "the new widget")
		}, accountUnfinished, accountSummaryRel + " is enrolled and not finished: its extraction sign-off has 1 problem(s), the first being: " +
			accountSignOffRel + ": source-sha no longer matches " + accountSourceRel +
			". The source text changed under this sign-off, so the walk no longer bounds what the summary missed. " +
			"Re-run: ./le rfc extraction create stem rfc9999, re-classify any site that moved, and bump signed-off", false, true},
		{"no public row", func(t *testing.T, files map[string]string) {
			t.Helper()
			swap(t, files, accountSummaryRel, "| Support | bgp-core |\n| Support area | Widgets |\n",
				"| Support | - |\n| Aggregate | bgp-core |\n")
		}, accountUnfinished, accountSummaryRel + " is enrolled and not finished: its `Support` row is `-`, so it has no public row", false, true},
		{"a summary that does not parse", func(_ *testing.T, files map[string]string) { delete(files, FixtureAggregateRel) }, accountUnparsed,
			accountSummaryRel + " does not parse: it names the profile bgp-core, and " + FixtureAggregateRel + " does not exist", false, true},
		{"kept out of scope", only(accountScopeRel, scopeText("none")), accountScopedOut,
			accountScopeRel + " keeps the RFC out of scope", true, false},
		{"put in a profile, no summary yet", only(accountScopeRel, scopeText("bgp-core")), accountSummaryOwed,
			accountSummaryRel + " does not exist, and " + accountScopeRel + " puts the RFC in the profile bgp-core", false, false},
		{"an incomplete record", only(accountScopeRel, strings.Replace(scopeText("none"), "| Use | sends the widget |\n", "", 1)), accountNone,
			accountSummaryRel + " does not exist, and the scope record decides nothing: " + accountScopeRel + " has no value for `Use`", false, false},
		{"declined only", only("standards/rfc/declined/texts/rfc9999.txt", "text"), accountNone, absent, false, false},
		{"reference only", only("standards/reference/ietf/idr/rfc9999.txt", "text"), accountNone, absent, false, false},
		{"nothing", only("", ""), accountNone, absent, false, false},
	} {
		t.Run(one.name, func(t *testing.T) {
			files := countedFiles(t)
			one.change(t, files)
			account, err := AccountFor(LeavesReader(mapSide(files)), FixtureStem)
			if err != nil {
				t.Fatal(err)
			}
			if want := (Account{Stem: FixtureStem, State: one.state, Detail: one.detail}); account != want {
				t.Errorf("AccountFor = %+v\nwant %+v", account, want)
			}
			if account.Accounted() != one.accounted {
				t.Errorf("Accounted() = %v, want %v", account.Accounted(), one.accounted)
			}
			if account.HasSummary() != one.hasSummary {
				t.Errorf("HasSummary() = %v, want %v", account.HasSummary(), one.hasSummary)
			}
		})
	}
}

// VALIDATES: AC-1, AC-6 -- a summary that names a profile of the wrong kind is
// told so: a use case in its Support or Aggregate row, an aggregate in either
// use-case row. The commit reads only the profiles the summary names, so its
// message lists none, and the whole-tree check says the same of the name.
// PREVENTS: an author told that a file in front of him does not exist, and that
// Ze declares no aggregate at all.
func TestAProfileOfTheWrongKindIsNamedAsSuch(t *testing.T) {
	const useCase = "# Profile: route-server\n\n| Field | Value |\n|-------|-------|\n| Kind | use-case |\n| Title | Route server |\n| Release | yes |\n"
	const isUseCase = "'route-server', which is a use-case profile, not a technology aggregate: a use case is named in `Use cases` or `Optional use cases`"
	const isAggregate = "'bgp-core', which is a technology aggregate, not a use-case profile: an aggregate is named in `Support` or `Aggregate`, " +
		"and `| Aggregate tier | optional |` lists the RFC in that aggregate's optional tier"
	for _, one := range []struct{ name, old, replacement, want, listed string }{
		{"Support names a use case", "| Support | bgp-core |", "| Support | route-server |", "`Support` names " + isUseCase, ""},
		{"Aggregate names a use case", publicRow, "| Support | - |\n| Aggregate | route-server |\n", "`Aggregate` names " + isUseCase, ""},
		{"Use cases names an aggregate", "| Use cases | - |", "| Use cases | bgp-core |", "`Use cases` names " + isAggregate, ". The use cases are ['route-server']"},
		{"Optional use cases names an aggregate", "| Optional use cases | - |", "| Optional use cases | bgp-core |",
			"`Optional use cases` names " + isAggregate, ". The use cases are ['route-server']"},
	} {
		files := countedFiles(t)
		files["standards/rfc/profiles/route-server.md"] = useCase
		swap(t, files, accountSummaryRel, one.old, one.replacement)
		account, err := AccountFor(LeavesReader(mapSide(files)), FixtureStem)
		if err != nil {
			t.Fatal(err)
		}
		problem := accountSummaryRel + ": " + one.want
		if want := (Account{FixtureStem, accountUnparsed, accountSummaryRel + " does not parse: " + problem}); account != want {
			t.Errorf("%s: AccountFor = %+v\nwant %+v", one.name, account, want)
		}
		tree := fixtureTree(t, files)
		profiles, _, err := LoadProfiles(tree)
		if err != nil {
			t.Fatal(err)
		}
		_, problems, err := summaryMetas(tree, nil, profiles)
		if err != nil {
			t.Fatal(err)
		}
		if got := problems[FixtureStem]; got != problem+one.listed {
			t.Errorf("%s: the whole tree answers %q\nwant %q", one.name, got, problem+one.listed)
		}
	}
}

// VALIDATES: AC-9 -- an input AccountFor cannot read is an error naming it, for
// every file of the counted answer, and a stem that is no name reads no path.
// PREVENTS: a failed read passing for an absent file, or a stem from a comment
// becoming a path outside the store.
func TestAccountForAnswersAnErrorForAnUnreadableInput(t *testing.T) {
	files := countedFiles(t)
	for _, broken := range []string{accountSummaryRel, FixtureAggregateRel, accountSignOffRel, accountSourceRel} {
		reader := func(rel string) (string, bool, error) {
			if rel == broken {
				return "", false, errors.New("input/output error")
			}
			return mapSide(files)(rel)
		}
		account, err := AccountFor(reader, FixtureStem)
		want := broken + " cannot be read\na check that could not read its input has judged nothing: input/output error\n" +
			"fix: make " + broken + " readable, then run the same command again"
		if err == nil || err.Error() != want {
			t.Errorf("%s: AccountFor answered %+v, %v\nwant the error %q", broken, account, err, want)
		}
	}
	_, err := AccountFor(func(rel string) (string, bool, error) {
		t.Errorf("a stem that is no name was read as the path %s", rel)
		return "", false, nil
	}, "../../etc/passwd")
	want := "`../../etc/passwd` is not the stem of a document\na stem becomes a path under standards/rfc/, so only a plain name is read\n" +
		"fix: write rfc and the number, such as rfc7600"
	if err == nil || err.Error() != want {
		t.Errorf("AccountFor answered %v, want %q", err, want)
	}
}

// VALIDATES: AC-1 -- the fix an unaccounted RFC is refused with: finish the
// summary there is, write the one his record asks for, or ask him first.
// PREVENTS: an author sent back to Thomas for a decision he already took, or
// told that dropping the citation settles anything.
func TestAccountRepairSaysWhatTheStateOwes(t *testing.T) {
	const finish = "with /ze-rfc: enroll it, walk the RFC's text into " + accountSignOffRel +
		", and name its aggregate in the `Support` row. Carry both files in this commit. This names what is still missing:\n./le rfc check"
	for state, want := range map[AccountState]string{
		accountCounted:     "",
		accountScopedOut:   "",
		accountUnfinished:  "finish " + accountSummaryRel + " " + finish,
		accountUnparsed:    "finish " + accountSummaryRel + " " + finish,
		accountSummaryOwed: "write " + accountSummaryRel + " in the profile " + accountScopeRel + " names, and finish it " + finish,
		accountNone: "ask Thomas whether rfc9999 is in scope. Removing the comment is not a fix: the code would still follow the RFC. " +
			"He answers from his own terminal with the line below, and this commit carries the record it writes, " + accountScopeRel +
			". With none, the record is enough. With a profile's name, the commit also carries " + accountSummaryRel +
			", written and finished in that profile with /ze-rfc.\n" + accountScopeLine,
	} {
		if got := AccountRepair(Account{Stem: FixtureStem, State: state}); got != want {
			t.Errorf("state %d: AccountRepair = %q\nwant %q", state, got, want)
		}
	}
}
