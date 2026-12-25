// Design: docs/contributing/committing.md -- the gates ./le commit create runs
// Overview: newssurface.go -- the questions these tests ask
// Related: newsfragment_test.go -- the shared fragment and closure fixtures

package commit

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	docsurface "github.com/ze-software/ze/internal/le/doc/surface"
)

const (
	showPackage = "internal/component/cmd/show"
	showFile    = showPackage + "/version.go"
	showBody    = `return "1"`
	thingModule = "ze-thing-conf"
	thingYANG   = "internal/component/thing/yang/" + thingModule + ".yang"
	blandReason = "tooling: no operator-visible change"
	directPath  = newsFragmentDirectory + "show-release.md"
	directFront = "change: show-release\ntopic: BGP\n"
)

// showCommand is a package that registers one command, and holds one function
// that declares nothing.
func showCommand(name, body string) string {
	return "package show\n\nimport \"fixture/internal/component/command\"\n\nfunc init() {\n\tcommand.Register(\"" +
		name + "\")\n}\n\n// Answer is what the command prints.\nfunc Answer() string {\n\t" + body + "\n}\n"
}

// thingSettings is a YANG module with one setting.
func thingSettings(name string) string {
	return "module " + thingModule + " {\n  namespace \"urn:ze:thing\";\n  prefix thing;\n  leaf " + name +
		" {\n    type uint8;\n  }\n}\n"
}

// assertRefusalNames fails when err is nil or leaves out one of wants.
func assertRefusalNames(t *testing.T, err error, wants ...string) {
	t.Helper()
	if err == nil {
		t.Fatal("the commit was prepared, want it refused")
	}
	for _, want := range wants {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the refusal does not name %q:\n%v", want, err)
		}
	}
}

// assertNoNewsLine fails when the prepared message lacks the reason's trailer.
func assertNoNewsLine(t *testing.T, root string, prepared *Prepared, reason string) {
	t.Helper()
	message := preparedMessage(t, root, prepared)
	if !slices.Contains(strings.Split(message, "\n"), trailerNoNews+reason) {
		t.Fatalf("the message carries no %q line:\n%s", trailerNoNews+reason, message)
	}
}

// TestNoNewsNamesEachChangedPackageAndModule closes spec x, whose landed work
// added a setting and a command, with a no-news reason.
//
// VALIDATES: AC-5. The closure is refused while the reason leaves out the
// module or the package, naming what is left out, what differs in it and the
// line to write. A reason that names both is prepared and becomes the trailer.
// PREVENTS: "no operator-visible change" recorded over a new command.
func TestNoNewsNamesEachChangedPackageAndModule(t *testing.T) {
	closing := func(t *testing.T, reason string) (string, Prepared, error) {
		t.Helper()
		root := newsFragmentRepository(t, "news-surface-closure")
		specWorkHistory(t, root)
		commitFixture(t, root, "x: a setting and a command\n\n"+trailerSpecWork+"x", map[string]string{
			thingYANG: thingSettings("limit"), showFile: showCommand("show version", showBody),
		}, nil)
		prepared, err := prepareFragmentClosure(t, root, nil, []string{thingYANG, showFile}, reason)
		return root, prepared, err
	}
	line := keywordNoNews + ` "` + thingModule + ", " + showPackage + ": "

	t.Run("neither named", func(t *testing.T) {
		_, _, err := closing(t, blandReason)
		assertRefusalNames(t, err, "YANG module "+thingModule, "Go package "+showPackage, "limit", `"show version"`,
			newsClosureFragmentPath, line)
	})
	t.Run("the module alone named", func(t *testing.T) {
		_, _, err := closing(t, thingModule+": the setting is for tests")
		assertRefusalNames(t, err, "Go package "+showPackage, line)
		if strings.Contains(err.Error(), "YANG module "+thingModule) {
			t.Errorf("the refusal lists the module the reason names:\n%v", err)
		}
	})
	t.Run("both named and the reason left to write", func(t *testing.T) {
		_, _, err := closing(t, thingModule+", "+showPackage+": "+newsReasonPlaceholder)
		assertRefusalNames(t, err, newsReasonPlaceholder, "replace it with why")
	})
	t.Run("both named", func(t *testing.T) {
		reason := thingModule + " and " + showPackage + ": both are for tests."
		root, prepared, err := closing(t, reason)
		if err != nil {
			t.Fatalf("a reason that names every change was refused: %v", err)
		}
		assertNoNewsLine(t, root, &prepared, reason)
	})
}

// TestNoNewsJudgesTheClosuresOwnFirstCommit closes spec x with a script whose
// commit A, not landed yet, renames a command. The command landed earlier in a
// commit no spec claims, so commit A is no first registration for the feature
// check to ask about, and no landed work of spec x touches the package.
//
// VALIDATES: AC-5. The closure compares the tree its script produces with the
// HEAD it starts from, so commit A's command is named.
// PREVENTS: a closure that judges only what has landed, and so misses the
// commit /ze-close writes in the same script.
func TestNoNewsJudgesTheClosuresOwnFirstCommit(t *testing.T) {
	closing := func(t *testing.T, reason string) error {
		t.Helper()
		root := newsFragmentRepository(t, "news-surface-first-commit")
		commitFixture(t, root, "the command before the spec",
			map[string]string{showFile: showCommand("show version", showBody)}, nil)
		specWorkHistory(t, root)
		_, err := prepareFragmentClosure(t, root, map[string]string{showFile: showCommand("show release", showBody)},
			[]string{showFile}, reason)
		return err
	}
	assertRefusalNames(t, closing(t, blandReason), "Go package "+showPackage, `"show release"`)
	if err := closing(t, showPackage+": the command is for tests"); err != nil {
		t.Fatalf("a reason that names commit A's command was refused: %v", err)
	}
}

// TestNoNewsMatchesWholeNames asserts when a reason names a module or package.
//
// VALIDATES: AC-5. A name counts only as a whole: a longer name, a longer path
// and a file inside a package do not name it. Punctuation around it does not
// hide it, and a later whole use counts after an earlier partial one.
// PREVENTS: ze-bgp-conf accepted as the name of ze-bgp.
func TestNoNewsMatchesWholeNames(t *testing.T) {
	for _, test := range []struct {
		reason, name string
		want         bool
	}{
		{reason: "ze-bgp: for tests", name: "ze-bgp", want: true},
		{reason: "for tests in ze-bgp", name: "ze-bgp", want: true},
		{reason: "for tests in ze-bgp.", name: "ze-bgp", want: true},
		{reason: "(`ze-bgp`, for tests)", name: "ze-bgp", want: true},
		{reason: "ze-bgp-conf and ze-bgp: for tests", name: "ze-bgp", want: true},
		{reason: "ze-bgp-conf: for tests", name: "ze-bgp"},
		{reason: "fuze-bgp: for tests", name: "ze-bgp"},
		{reason: "ze-bgp.yang: for tests", name: "ze-bgp"},
		{reason: "ze-bgp2: for tests", name: "ze-bgp"},
		{reason: showPackage + ": for tests", name: showPackage, want: true},
		{reason: showPackage + "/ is for tests", name: showPackage, want: true},
		{reason: showPackage + "/deep: for tests", name: showPackage},
		{reason: showFile + ": for tests", name: showPackage},
		{reason: "other/" + showPackage + ": for tests", name: showPackage},
		{reason: "", name: "ze-bgp"},
	} {
		if got := newsNamesWhole(test.reason, test.name); got != test.want {
			t.Errorf("newsNamesWhole(%q, %q) = %t, want %t", test.reason, test.name, got, test.want)
		}
	}
}

// directFixRepository is a checkout whose HEAD registers one command, and
// whose working tree renames it.
func directFixRepository(t *testing.T) string {
	t.Helper()
	root := newsFragmentRepository(t, "news-surface-direct-fix")
	commitFixture(t, root, "the command before the fix",
		map[string]string{showFile: showCommand("show version", showBody)}, nil)
	writeCommitFixture(t, root, showFile, showCommand("show release", showBody))
	return root
}

// TestCreateAcceptsADirectFixThatAnswers prepares a commit outside a spec that
// renames a command, with each answer it may give.
//
// VALIDATES: AC-6. A new `change` fragment, an edited fragment, or a no-news
// reason that names the package is accepted, and only the reason writes a
// No-news: line. A reason that leaves the package out is refused with the line
// to write, and a new fragment beside a reason is refused naming both.
// PREVENTS: a check that asks and then refuses the answer.
func TestCreateAcceptsADirectFixThatAnswers(t *testing.T) {
	const reason = showPackage + ": the command never shipped"
	fragment := newsFragmentText(directFront, newsValidSections())
	fixing := func(root, noNews string, extra ...string) (Prepared, error) {
		return Create(root, &Options{Subject: "show: rename a command", Files: append([]string{showFile}, extra...),
			NoTest: "the fixture carries no test", NoNews: noNews})
	}

	t.Run("a new fragment", func(t *testing.T) {
		root := directFixRepository(t)
		writeCommitFixture(t, root, directPath, fragment)
		prepared, err := fixing(root, "", directPath)
		if err != nil {
			t.Fatalf("a fix that carries its fragment was refused: %v", err)
		}
		assertNoNoNewsLine(t, root, &prepared)
	})
	t.Run("an edited fragment", func(t *testing.T) {
		root := directFixRepository(t)
		commitFixture(t, root, "an earlier fragment", map[string]string{directPath: fragment}, nil)
		writeCommitFixture(t, root, directPath, newsFragmentText(directFront+"found-by: review\n", newsValidSections()))
		if _, err := fixing(root, "", directPath); err != nil {
			t.Fatalf("a fix that edits a fragment was refused: %v", err)
		}
	})
	t.Run("a reason that names the package", func(t *testing.T) {
		root := directFixRepository(t)
		prepared, err := fixing(root, reason)
		if err != nil {
			t.Fatalf("a fix whose reason names its package was refused: %v", err)
		}
		assertNoNewsLine(t, root, &prepared, reason)
	})
	t.Run("a reason that names nothing", func(t *testing.T) {
		_, err := fixing(directFixRepository(t), blandReason)
		assertRefusalNames(t, err, "Go package "+showPackage, keywordNoNews+` "`+showPackage+": ")
	})
	t.Run("the printed line as it stands", func(t *testing.T) {
		root := directFixRepository(t)
		line := newsReasonLine([]docsurface.Change{{Kind: docsurface.KindPackage, Name: showPackage}})
		printed := strings.TrimSuffix(strings.TrimPrefix(line, keywordNoNews+` "`), `"`)
		_, err := fixing(root, printed)
		assertRefusalNames(t, err, newsReasonPlaceholder, "replace it with why", "carry a fragment")
	})
	t.Run("a new fragment and a reason", func(t *testing.T) {
		root := directFixRepository(t)
		writeCommitFixture(t, root, directPath, fragment)
		_, err := fixing(root, reason, directPath)
		assertRefusalNames(t, err, directPath, "drop "+keywordNoNews)
	})
}

// TestCreateAsksNothingOfALintCommit prepares a commit outside a spec that
// edits a command's package and leaves its declaration alone.
//
// VALIDATES: AC-6. A commit that changes no command and no setting owes no
// fragment and no reason, and its message says nothing of news.
// PREVENTS: every lint, refactor or performance commit asked for news.
func TestCreateAsksNothingOfALintCommit(t *testing.T) {
	root := newsFragmentRepository(t, "news-surface-lint")
	commitFixture(t, root, "the command", map[string]string{showFile: showCommand("show version", showBody)}, nil)
	writeCommitFixture(t, root, showFile, showCommand("show version", "const version = \"1\"\n\treturn version"))
	prepared, err := Create(root, &Options{Subject: "show: name the version", Files: []string{showFile},
		NoTest: "the fixture carries no test"})
	if err != nil {
		t.Fatalf("a commit that changes no command was refused: %v", err)
	}
	assertNoNoNewsLine(t, root, &prepared)
}

// TestCreateLeavesASpecsCommitToItsClosure prepares a commit that renames a
// command under a Spec-work: line.
//
// VALIDATES: AC-6. While the spec is open the commit owes nothing, and a
// no-news reason there is refused as stating nothing. A line that names a spec
// no longer open leaves nobody to answer, so the commit is asked and the
// refusal names the stale claim.
// PREVENTS: news asked twice for one change, or never, after a spec closed
// under a session that still claims it.
func TestCreateLeavesASpecsCommitToItsClosure(t *testing.T) {
	working := func(t *testing.T, stem, noNews string) error {
		t.Helper()
		root := directFixRepository(t)
		commitFixture(t, root, "the spec", map[string]string{specWorkSpecPath: "# Spec: x\n"}, nil)
		_, err := Create(root, &Options{Subject: "show: rename a command", Files: []string{showFile},
			NoTest: "the fixture carries no test", SpecWork: stem, NoNews: noNews})
		return err
	}
	if err := working(t, "x", ""); err != nil {
		t.Fatalf("a commit of an open spec was asked for news: %v", err)
	}
	assertRefusalNames(t, working(t, "x", showPackage+": for tests"), "open spec x", "drop "+keywordNoNews)
	assertRefusalNames(t, working(t, "gone", ""), "claims spec gone", showPackage)
}

// TestCreateAsksASplitThatChangesACommand splits a spec in a commit that also
// renames a command and carries no Spec-work: line.
//
// VALIDATES: AC-6 as written: such a commit is outside every open spec, so it
// owes a fragment or a reason. newsAnswersForItself is the one place that
// decides it.
// PREVENTS: a command renamed under a split with nobody asked for its news.
func TestCreateAsksASplitThatChangesACommand(t *testing.T) {
	splitting := func(t *testing.T, noNews string) error {
		t.Helper()
		root := commitRenameBaseline(t, "old-name")
		claimAs(t, root, "news-surface-split", "", "")
		commitFixture(t, root, "the command", map[string]string{showFile: showCommand("show version", showBody)}, nil)
		writeCommitFixture(t, root, showFile, showCommand("show release", showBody))
		pieces := writeSplitPieces(t, root, "spec-old-name", 2)
		_, err := Create(root, &Options{Subject: "plan: split a spec into a set",
			Files: append([]string{showFile}, pieces...), Remove: []string{splitOrigin},
			NoTest: "the fixture carries no test", NoNews: noNews})
		return err
	}
	assertRefusalNames(t, splitting(t, ""), showPackage, "change: ", keywordNoNews+` "`+showPackage+": ")
	if err := splitting(t, showPackage+": the command never shipped"); err != nil {
		t.Fatalf("a split whose reason names its package was refused: %v", err)
	}
}

// TestChangeFragmentIdentity carries fragments that name a change.
//
// VALIDATES: a fragment names exactly one of spec, journal and change; a change
// is named by its file; its name is free, so neither an open spec nor another
// fragment holds it. Editing a change's own fragment is accepted.
// PREVENTS: two changes published under one name, or a spec's closure finding
// its fragment path taken.
func TestChangeFragmentIdentity(t *testing.T) {
	const namesake = "plan/release/fixes/spec-show-release.md"
	for _, test := range []struct {
		name, front string
		landed      map[string]string
		wants       []string
	}{
		{name: "named by its file", front: directFront},
		{name: "its own fragment edited", front: directFront + "found-by: review\n",
			landed: map[string]string{directPath: newsFragmentText(directFront, newsValidSections())}},
		{name: "another name than its file", front: "change: other\ntopic: BGP\n",
			wants: []string{directPath, `"other"`, "change: show-release"}},
		{name: "a journal row as well", front: "journal: cli 2026-12-22\n" + directFront,
			wants: []string{directPath, "journal and change"}},
		{name: "no identity", front: "topic: BGP\n",
			wants: []string{directPath, "none of spec, journal, change"}},
		{name: "the name of an open spec", front: directFront,
			landed: map[string]string{namesake: "# Spec: show-release\n"},
			wants:  []string{directPath, namesake, "another name"}},
		{name: "the file of another fragment", front: directFront,
			landed: map[string]string{directPath: newsFragmentText("spec: show-release\ntopic: BGP\n", newsValidSections())},
			wants:  []string{directPath, "spec show-release", "another name"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			root := newsFragmentRepository(t, "news-surface-identity")
			if test.landed != nil {
				commitFixture(t, root, "what stood before", test.landed, nil)
			}
			_, err := createCarrying(t, root, map[string]string{directPath: newsFragmentText(test.front, newsValidSections())})
			if len(test.wants) != 0 {
				assertRefusalNames(t, err, test.wants...)
				return
			}
			if err != nil {
				t.Fatalf("the fragment was refused: %v", err)
			}
		})
	}
}

// TestReportNamesAChange asserts the weekly report's owner of a fragment that
// has neither a spec nor a journal row.
//
// VALIDATES: the fragments section lists it as `change <name>`.
// PREVENTS: an owner printed as a journal row with no name.
func TestReportNamesAChange(t *testing.T) {
	root := newCommitRepository(t)
	from := weeklyCommit(t, root, "the vocabulary", "", map[string]string{newsTopicsPath: newsVocabulary})
	weeklyCommit(t, root, "a direct fix", "", map[string]string{
		directPath: newsFragmentText(directFront+"found-by: review\n", newsValidSections()),
	})
	body, err := answerWeeklyFragments(t.Context(), weeklyRange(t, root, from))
	if err != nil {
		t.Fatalf("the fragments section failed: %v", err)
	}
	if items := weeklyFact(t, body, "found by review").Items; !slices.Equal(items, []string{"change show-release"}) {
		t.Fatalf("owners = %q, want the change's name", items)
	}
}

// TestNewsSurfaceComparesOnlyWhatCanMatter asks for the changes between two
// revisions git does not hold, so any comparison fails.
//
// VALIDATES: paths of docs, plans and tests run no comparison. A path that can
// matter runs one, and one that cannot be made exits 3.
// PREVENTS: a docs commit paying for two whole-tree reads, and a comparison
// that failed read as "nothing changed".
func TestNewsSurfaceComparesOnlyWhatCanMatter(t *testing.T) {
	root := newCommitRepository(t)
	changes, err := newsSurface(root, "no-such-tree", "no-such-tree",
		[]string{"docs/guide/thing.md", specWorkSpecPath, showPackage + "/version_test.go", ""})
	if err != nil || len(changes) != 0 {
		t.Fatalf("newsSurface = %v, %v; want no comparison", changes, err)
	}
	for _, path := range []string{showFile, thingYANG} {
		_, err := newsSurface(root, "no-such-tree", "no-such-tree", []string{path})
		if err == nil {
			t.Fatalf("a comparison for %s that could not be made answered nothing changed", path)
		}
		if code := exitCodeOf(err); code != 3 {
			t.Errorf("%s: exit code %d, want 3: %v", path, code, err)
		}
	}
}

// TestNewsLandedSurfaceReadsARootCommit judges a commit that has no parent.
//
// VALIDATES: a root commit is compared with git's empty tree, so everything it
// declares is new.
// PREVENTS: a closure that cannot run, or finds nothing, where the spec's work
// starts the history.
func TestNewsLandedSurfaceReadsARootCommit(t *testing.T) {
	root := t.TempDir()
	runCommitGit(t, root, "init", "-q")
	landed := commitFixture(t, root, "the first commit", map[string]string{
		"go.mod":            "module fixture\n",
		commandFixturePath:  commandFixture,
		registryFixturePath: registryFixture,
		thingYANG:           thingSettings("limit"),
		showFile:            showCommand("show version", showBody),
	}, nil)
	changes, err := newsLandedSurface(root, landed)
	if err != nil {
		t.Fatalf("a root commit could not be judged: %v", err)
	}
	names := make([]string, 0, len(changes))
	for _, change := range changes {
		names = append(names, change.Name)
	}
	slices.Sort(names)
	if want := []string{showPackage, thingModule}; !slices.Equal(names, want) {
		t.Fatalf("changed = %q, want %q", names, want)
	}
}

// TestNewsRefusalBoundsTheDifferences refuses a reason over three packages with
// five differences each.
//
// VALIDATES: the refusal shows at most three differences of a package and eight
// in all, says how many it left out of each, and still names every package.
// PREVENTS: a refusal too long to read, or one that hides a name the reason
// must hold.
func TestNewsRefusalBoundsTheDifferences(t *testing.T) {
	names := []string{"internal/one", "internal/two", "internal/three"}
	changes := make([]docsurface.Change, 0, len(names))
	for _, name := range names {
		change := docsurface.Change{Kind: docsurface.KindPackage, Name: name}
		for index := range 5 {
			change.Differences = append(change.Differences,
				docsurface.Difference{Where: fmt.Sprintf("%s/%d.go", name, index), After: "added"})
		}
		changes = append(changes, change)
	}
	err := newsReasonProblem("this commit", "carry a fragment", blandReason, changes)
	assertRefusalNames(t, err, "Go package internal/one", "Go package internal/two", "Go package internal/three",
		"before: (nothing)", keywordNoNews+` "internal/one, internal/two, internal/three: `)
	text := err.Error()
	if shown := strings.Count(text, "\n    at "); shown != newsDifferencesMax {
		t.Errorf("%d differences are shown, want %d:\n%s", shown, newsDifferencesMax, text)
	}
	if left := strings.Count(text, "\n    2 more difference(s) not shown"); left != 2 {
		t.Errorf("%d packages say that 2 differences are left, want 2:\n%s", left, text)
	}
	if !strings.Contains(text, "\n    3 more difference(s) not shown") {
		t.Errorf("the last package does not say that 3 differences are left:\n%s", text)
	}
}
