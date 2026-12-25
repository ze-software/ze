// Design: docs/contributing/committing.md -- the gates ./le commit create runs
// Overview: newssurface.go -- the landed-commit comparison this replays
// Related: owed_answers.go -- commitCache, which reads the commits replayed

package commit

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	docsurface "github.com/ze-software/ze/internal/le/doc/surface"
)

// How much the replay judges, and how long it may take. A comparison under way
// is never cut short, so a run ends at most one comparison after replayBudget.
const (
	replayDirectMax    = 50
	replayClosureMax   = 5
	replayWalkMax      = 4000
	replayDirectBudget = 70 * time.Second
	replayBudget       = 110 * time.Second
)

// replayCommit is one landed commit to judge. stem is the spec it closes, or "".
type replayCommit struct {
	facts commitFacts
	stem  string
}

// replayGroup collects what one kind of commit was answered.
type replayGroup struct {
	name    string
	sampled int
	asked   int
	took    []time.Duration
}

// TestReplayNewsGate replays the news gate's landed-commit comparison over this
// checkout's own history, and prints what each commit would have been asked. It
// runs only with ZE_REPLAY=1, because its answer depends on that history. It
// reads git objects and writes nothing.
//
// VALIDATES: the first part of AC-7: how many of the newest commits outside a
// spec, and of the newest closures, would be asked, about what, and how long
// each comparison takes. A comparison that cannot be made fails the test.
// PREVENTS: a gate judged only on fixtures, slow or noisy on real work.
func TestReplayNewsGate(t *testing.T) {
	if os.Getenv("ZE_REPLAY") != "1" {
		return
	}
	started := time.Now()
	root, err := filepath.Abs("../../..")
	if err != nil {
		t.Fatal(err)
	}
	direct, closures := replaySample(t, root)
	if len(direct) == 0 {
		t.Fatal("no commit outside a spec that carries product Go or YANG was found to replay")
	}
	if len(closures) == 0 {
		t.Fatal("no spec closure was found to replay")
	}
	t.Logf("sampled %d commits outside a spec and %d closures in %.1fs", len(direct), len(closures), time.Since(started).Seconds())

	fixes := replayGroup{name: "commits outside a spec", sampled: len(direct)}
	for index := range direct {
		if time.Since(started) > replayDirectBudget {
			break
		}
		replayDirect(t, root, &direct[index], &fixes)
	}
	closed := replayGroup{name: "closures", sampled: len(closures)}
	for index := range closures {
		if time.Since(started) > replayBudget {
			break
		}
		replayClosure(t, root, &closures[index], started, &closed)
	}
	fixes.report(t)
	closed.report(t)
	t.Logf("the replay took %.1fs", time.Since(started).Seconds())
}

// replaySample answers the newest commits outside a spec that the gate would
// compare, and the newest spec closures, newest first. A commit counts as
// inside a spec when it holds any Spec-work: line.
func replaySample(t *testing.T, root string) (direct, closures []replayCommit) {
	t.Helper()
	shown, err := gitOutput(root, gitLog, gitNoShowSignature, gitNoColor, "--no-merges",
		"--max-count="+strconv.Itoa(replayWalkMax), "--format=%x1e%H%x00%B", "HEAD", "--")
	if err != nil {
		t.Fatal(err)
	}
	var walked []string
	attributed := make(map[string]bool)
	for record := range strings.SplitSeq(shown, "\x1e") {
		sha, message, found := strings.Cut(record, "\x00")
		if !found {
			continue
		}
		walked = append(walked, sha)
		attributed[sha] = strings.Contains("\n"+message, "\n"+trailerSpecWork)
	}
	cache := newCommitCache()
	for shas := range slices.Chunk(walked, commitLoadMax) {
		cache.load(root, shas)
		for _, sha := range shas {
			facts, err := cache.read(root, sha)
			if err != nil {
				t.Fatalf("read commit %s: %v", sha, err)
			}
			stem, err := closedSpecStem(facts.Paths, facts.Removed, commitSides(root, facts))
			if err != nil {
				t.Logf("%s left out, its closure cannot be read: %v", replayShort(sha), err)
				continue
			}
			if stem != "" {
				closures = append(closures, replayCommit{facts: facts, stem: stem})
				continue
			}
			if attributed[sha] {
				continue
			}
			if slices.ContainsFunc(slices.Concat(facts.Paths, facts.Removed), docsurface.Concerns) {
				direct = append(direct, replayCommit{facts: facts})
			}
		}
		if len(direct) >= replayDirectMax && len(closures) >= replayClosureMax {
			break
		}
	}
	return direct[:min(len(direct), replayDirectMax)], closures[:min(len(closures), replayClosureMax)]
}

// replayDirect judges one commit outside a spec: it is asked when a command or
// a setting changed and the commit carries no fragment.
func replayDirect(t *testing.T, root string, one *replayCommit, group *replayGroup) {
	t.Helper()
	facts := &one.facts
	began := time.Now()
	changes, err := newsLandedSurface(root, facts.SHA)
	took := time.Since(began)
	if err != nil {
		t.Errorf("%s could not be compared: %v", replayShort(facts.SHA), err)
		return
	}
	added, edited, err := newsFragmentsWritten(root, facts.Paths, prospectiveContent{before: facts.Parent, tree: facts.SHA})
	if err != nil {
		t.Errorf("%s: its fragments could not be read: %v", replayShort(facts.SHA), err)
		return
	}
	group.add(t, one, took, changes, len(added)+len(edited) != 0)
}

// replayClosure judges one closure over the commits attributed to its spec and
// the closure itself. A no-news reason is asked for the names when the closure
// holds no fragment. A closure the budget cuts short is not counted as judged.
func replayClosure(t *testing.T, root string, one *replayCommit, started time.Time, group *replayGroup) {
	t.Helper()
	facts := &one.facts
	began := time.Now()
	population, err := SpecWorkPopulation(root, one.stem, facts.SHA)
	if err != nil {
		t.Errorf("closure %s of %s: %v", replayShort(facts.SHA), one.stem, err)
		return
	}
	landed := unique(slices.Concat(population.Commits, []string{facts.SHA}))
	var changes []docsurface.Change
	for index, sha := range landed {
		if time.Since(started) > replayBudget {
			t.Logf("%s closure of %s: unjudged, the time ran out after %d of its %d commits",
				replayShort(facts.SHA), one.stem, index, len(landed))
			return
		}
		found, err := newsLandedSurface(root, sha)
		if err != nil {
			t.Errorf("closure %s of %s, commit %s could not be compared: %v", replayShort(facts.SHA), one.stem, replayShort(sha), err)
			return
		}
		changes = append(changes, found...)
	}
	took := time.Since(began)
	_, held, problem := committedText(root, facts.SHA, newsFragmentPath(one.stem))
	if problem != "" {
		t.Errorf("closure %s of %s: its fragment could not be read: %s", replayShort(facts.SHA), one.stem, problem)
		return
	}
	t.Logf("%s closes %s, %d commit(s) compared", replayShort(facts.SHA), one.stem, len(landed))
	group.add(t, one, took, newsMergedSurface(changes), held)
}

// add records one judged commit and prints its line. A fragment beside no
// change found is printed as such: it may describe a change the comparison
// does not see, which a reader decides.
func (g *replayGroup) add(t *testing.T, one *replayCommit, took time.Duration, changes []docsurface.Change, fragment bool) {
	t.Helper()
	g.took = append(g.took, took)
	names := make([]string, 0, len(changes))
	for _, change := range changes {
		names = append(names, change.Name)
	}
	verdict := "not asked"
	switch {
	case len(names) == 0 && fragment:
		verdict = "not asked, nothing found changed beside its fragment"
	case len(names) != 0 && fragment:
		verdict = "answered by its fragment"
	case len(names) != 0:
		verdict = "asked"
		g.asked++
	}
	t.Logf("%s %6.2fs %s [%s] %s", replayShort(one.facts.SHA), took.Seconds(), verdict,
		strings.Join(names, ", "), one.facts.Subject)
}

// report prints the group's totals, and says how many of the sample the budget
// or a failure left unjudged.
func (g *replayGroup) report(t *testing.T) {
	t.Helper()
	if len(g.took) == 0 {
		t.Errorf("%s: none of the %d sampled was judged", g.name, g.sampled)
		return
	}
	slices.Sort(g.took)
	t.Logf("%s: %d judged, %d unjudged, %d asked; median %.2fs, worst %.2fs", g.name, len(g.took), g.sampled-len(g.took),
		g.asked, g.took[len(g.took)/2].Seconds(), g.took[len(g.took)-1].Seconds())
}

func replayShort(sha string) string { return sha[:min(len(sha), 10)] }
