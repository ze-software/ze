// Design: docs/contributing/committing.md -- the gates ./le commit create runs
// Overview: newssurface.go -- the landed-commit comparison this replays
// Related: owed_answers.go -- commitCache, which reads the commits replayed

package commit

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	docsurface "github.com/ze-software/ze/internal/le/doc/surface"
	"github.com/ze-software/ze/internal/le/feature"
	specpath "github.com/ze-software/ze/internal/le/spec/path"
)

// How much the replay judges, how concurrently it runs, and how long it may
// take. A comparison under way is never cut short, so a run ends at most one
// comparison after its budget.
const (
	replaySince        = "2026-11-25"
	replayWalkMax      = 10000
	replayDirectBudget = 360 * time.Second
	replayBudget       = 900 * time.Second
	replayWorkers      = 8
	replayOwedMax      = 3
	replayFeatureNone  = "(none)"
)

// replayCommit is one landed commit to judge. stem is the spec it closes, or "".
type replayCommit struct {
	facts commitFacts
	stem  string
}

// replayUnchangedFragment records a judged commit or closure that carried a
// news fragment while surface detection found no command or setting change.
type replayUnchangedFragment struct {
	commit    replayCommit
	fragments []string
}

// replayGroup collects what one kind of commit was answered.
type replayGroup struct {
	name                  string
	sampled               int
	asked                 int
	took                  []time.Duration
	unchangedWithFragment []replayUnchangedFragment
}

// replayDirectResult holds the outcome of replaying one commit outside a spec.
type replayDirectResult struct {
	commit     replayCommit
	took       time.Duration
	changes    []docsurface.Change
	fragments  []string
	unjudged   bool
	surfaceErr error
	fragErr    error
}

// replayClosureResult holds the outcome of replaying one spec closure for both
// surface detection and owed-page evaluation.
type replayClosureResult struct {
	commit           replayCommit
	took             time.Duration
	landedCount      int
	changes          []docsurface.Change
	fragment         bool
	fragmentPath     string
	fragmentParseErr string
	feature          string
	owedEvaluated    bool
	owedTotal        int
	owedUnchanged    int
	declProblem      string
	unjudgedNote     string
	popErr           error
	surfaceSHA       string
	surfaceErr       error
	fragProblem      string
	reachStep        string
	reachErr         error
}

// TestReplayNewsGate replays the news gate's landed-commit comparison and
// closure owed-page evaluation over this checkout's history since 2026-11-25.
// It runs only with ZE_REPLAY=1, because its answer depends on that history. It
// reads git objects and writes nothing.
//
// VALIDATES: AC-7: over non-merge commits since 2026-11-25, how many direct
// commits and closures would be asked, each commit carrying a fragment where
// surface detection found zero changes, and the distribution of unchanged owed
// pages per closure (asserting median <= 3 and listing closures above 3 with
// their feature).
// PREVENTS: a gate judged only on fixtures, slow, noisy, or asking closures
// about too many pages on real work.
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
	t.Logf("sampled %d commits outside a spec and %d closures since %s in %.1fs",
		len(direct), len(closures), replaySince, time.Since(started).Seconds())

	directDeadline := time.Now().Add(replayDirectBudget)
	directResults := make([]replayDirectResult, len(direct))
	runReplayWorkers(len(direct), func(index int) {
		if time.Now().After(directDeadline) {
			directResults[index] = replayDirectResult{commit: direct[index], unjudged: true}
			return
		}
		directResults[index] = replayDirectOne(root, &direct[index])
	})

	fixes := replayGroup{name: "commits outside a spec", sampled: len(direct)}
	for index := range directResults {
		replayDirect(t, &directResults[index], &fixes)
	}

	closureResults := make([]replayClosureResult, len(closures))
	runReplayWorkers(len(closures), func(index int) {
		closureResults[index] = replayClosureOne(root, &closures[index], started)
	})

	closed := replayGroup{name: "closures", sampled: len(closures)}
	for index := range closureResults {
		replayClosure(t, &closureResults[index], &closed)
	}

	fixes.report(t)
	closed.report(t)
	reportClosureOwedPages(t, closureResults)
	t.Logf("the replay took %.1fs", time.Since(started).Seconds())
}

// runReplayWorkers executes run for each index below total using a bounded
// worker pool. Each index runs at most once; callers write only to disjoint
// result slots indexed by index.
func runReplayWorkers(total int, run func(index int)) {
	indexes := make(chan int, total)
	for index := range total {
		indexes <- index
	}
	close(indexes)

	workers := max(1, min(replayWorkers, runtime.GOMAXPROCS(0), total))
	var group sync.WaitGroup
	for range workers {
		group.Go(func() {
			for index := range indexes {
				run(index)
			}
		})
	}
	group.Wait()
}

// replaySample answers every non-merge commit outside a spec since replaySince
// that touches docsurface.Concerns, and every spec closure in that range,
// newest first. A commit counts as inside a spec when it holds any Spec-work:
// line.
func replaySample(t *testing.T, root string) (direct, closures []replayCommit) {
	t.Helper()
	shown, err := gitOutput(root, gitLog, gitNoShowSignature, gitNoColor, "--no-merges",
		"--since="+replaySince, "--max-count="+strconv.Itoa(replayWalkMax), "--format=%x1e%H%x00%B", "HEAD", "--")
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
			var stem string
			if slices.ContainsFunc(facts.Removed, specpath.IsSpec) {
				var stemErr error
				stem, stemErr = closedSpecStem(facts.Paths, facts.Removed, commitSides(root, facts))
				if stemErr != nil {
					t.Logf("%s left out, its closure cannot be read: %v", replayShort(sha), stemErr)
					continue
				}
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
	}
	return direct, closures
}

// replayDirectOne runs the surface comparison and fragment read for one commit
// outside a spec without mutating shared test state.
func replayDirectOne(root string, one *replayCommit) replayDirectResult {
	res := replayDirectResult{commit: *one}
	facts := &one.facts
	began := time.Now()
	changes, err := newsLandedSurface(root, facts.SHA)
	res.took = time.Since(began)
	if err != nil {
		res.surfaceErr = err
		return res
	}
	added, edited, err := newsFragmentsWritten(root, facts.Paths, prospectiveContent{before: facts.Parent, tree: facts.SHA})
	if err != nil {
		res.fragErr = err
		return res
	}
	res.changes = changes
	res.fragments = slices.Concat(added, edited)
	return res
}

// replayDirect judges one commit outside a spec: it is asked when a command or
// a setting changed and the commit carries no fragment.
func replayDirect(t *testing.T, res *replayDirectResult, group *replayGroup) {
	t.Helper()
	if res.unjudged {
		return
	}
	sha := replayShort(res.commit.facts.SHA)
	if res.surfaceErr != nil {
		t.Errorf("%s could not be compared: %v", sha, res.surfaceErr)
		return
	}
	if res.fragErr != nil {
		t.Errorf("%s: its fragments could not be read: %v", sha, res.fragErr)
		return
	}
	group.add(t, &res.commit, res.took, res.changes, len(res.fragments) != 0, res.fragments)
}

// replayClosureOne evaluates one closure over the commits attributed to its
// spec and the closure itself for surface changes, and evaluates its owed
// pages at facts.SHA when it carries a parseable fragment. A closure cut short
// by replayBudget returns with unjudgedNote set.
func replayClosureOne(root string, one *replayCommit, started time.Time) replayClosureResult {
	res := replayClosureResult{commit: *one}
	facts := &one.facts
	if time.Since(started) > replayBudget {
		res.unjudgedNote = fmt.Sprintf("%s closure of %s: unjudged, the time ran out before starting",
			replayShort(facts.SHA), one.stem)
		return res
	}
	began := time.Now()
	population, err := SpecWorkPopulation(root, one.stem, facts.SHA)
	if err != nil {
		res.popErr = err
		return res
	}
	landed := unique(slices.Concat(population.Commits, []string{facts.SHA}))
	res.landedCount = len(landed)
	var changes []docsurface.Change
	for index, sha := range landed {
		if time.Since(started) > replayBudget {
			res.unjudgedNote = fmt.Sprintf("%s closure of %s: unjudged, the time ran out after %d of its %d commits",
				replayShort(facts.SHA), one.stem, index, len(landed))
			return res
		}
		found, err := newsLandedSurface(root, sha)
		if err != nil {
			res.surfaceSHA = sha
			res.surfaceErr = err
			return res
		}
		changes = append(changes, found...)
	}
	res.took = time.Since(began)
	res.changes = newsMergedSurface(changes)

	fragPath := newsFragmentPath(one.stem)
	fragText, held, problem := committedText(root, facts.SHA, fragPath)
	if problem != "" {
		res.fragProblem = problem
		return res
	}
	res.fragment = held
	res.fragmentPath = fragPath
	if !held {
		return res
	}

	featureID, featureLabel, parseErr := replayClosureFeature(root, facts.SHA, fragPath, fragText)
	if parseErr != nil {
		res.fragmentParseErr = parseErr.Error()
		return res
	}
	changed := unique(slices.Concat(population.Paths, facts.Paths, facts.Removed))
	reach, err := newNewsReach(root, facts.SHA, changed, nil)
	if err != nil {
		res.reachStep = "read owed-page reach"
		res.reachErr = err
		return res
	}
	var decl *feature.Declaration
	switch {
	case featureID == "":
	case featureID == newsFeatureReadme || !plainStem(featureID):
		res.declProblem = "invalid feature id " + strconv.Quote(featureID)
	default:
		read, declProblem, err := reach.declaration(featureID)
		if err != nil {
			res.reachStep = "read feature " + featureID
			res.reachErr = err
			return res
		}
		decl = read
		res.declProblem = declProblem
	}
	owed, err := reach.owed(decl)
	if err != nil {
		res.reachStep = "derive owed pages"
		res.reachErr = err
		return res
	}
	unchanged := 0
	for index := range owed {
		if !owed[index].Changed {
			unchanged++
		}
	}
	res.owedEvaluated = true
	res.feature = featureLabel
	res.owedTotal = len(owed)
	res.owedUnchanged = unchanged
	return res
}

// replayClosure records one closure's surface comparison and owed-page result.
// A closure the budget cut short is not counted as judged.
func replayClosure(t *testing.T, res *replayClosureResult, group *replayGroup) {
	t.Helper()
	sha := replayShort(res.commit.facts.SHA)
	if res.unjudgedNote != "" {
		t.Logf("%s", res.unjudgedNote)
		return
	}
	if res.popErr != nil {
		t.Errorf("closure %s of %s: %v", sha, res.commit.stem, res.popErr)
		return
	}
	if res.surfaceErr != nil {
		t.Errorf("closure %s of %s, commit %s could not be compared: %v",
			sha, res.commit.stem, replayShort(res.surfaceSHA), res.surfaceErr)
		return
	}
	if res.fragProblem != "" {
		t.Errorf("closure %s of %s: its fragment could not be read: %s", sha, res.commit.stem, res.fragProblem)
		return
	}
	if res.reachErr != nil {
		t.Errorf("closure %s of %s: %s: %v", sha, res.commit.stem, res.reachStep, res.reachErr)
		return
	}
	replayLogClosure(t, res)
	var fragments []string
	if res.fragment {
		fragments = []string{res.fragmentPath}
	}
	group.add(t, &res.commit, res.took, res.changes, res.fragment, fragments)
}

// replayClosureFeature extracts the declared feature id and display label from
// a closure's news fragment at revision. It tries parseNewsFragment first, and
// falls back to newsFrontMatter for older fragments whose topic or headings
// predate current rules.
func replayClosureFeature(root, revision, fragPath, fragText string) (featureID, label string, err error) {
	normalized := strings.ReplaceAll(fragText, "\r\n", "\n")
	if vocabulary, vocabErr := newsTopicVocabulary(root, revision); vocabErr == nil {
		if fragment, parseErr := parseNewsFragment(fragPath, normalized, vocabulary); parseErr == nil {
			id := fragment.Feature()
			display := id
			if display == "" {
				display = fragment.featureAnswer
			}
			if display == "" {
				display = replayFeatureNone
			}
			return id, display, nil
		}
	}
	metadata, _, _ := newsFrontMatter(normalized)
	if metadata == nil {
		return "", "", errors.New("fragment front matter could not be parsed")
	}
	raw := metadata[newsKeyFeature]
	if none, _ := newsNoneAnswer(newsKeyFeature, raw); none {
		return "", raw, nil
	}
	display := raw
	if display == "" {
		display = replayFeatureNone
	}
	return raw, display, nil
}

// replayLogClosure logs the per-closure surface comparison and owed-page result.
func replayLogClosure(t *testing.T, res *replayClosureResult) {
	t.Helper()
	sha := replayShort(res.commit.facts.SHA)
	switch {
	case res.owedEvaluated:
		t.Logf("%s closes %s, %d commit(s) compared; feature=%s owed=%d unchanged=%d",
			sha, res.commit.stem, res.landedCount, res.feature, res.owedTotal, res.owedUnchanged)
	case !res.fragment:
		t.Logf("%s closes %s, %d commit(s) compared; no fragment",
			sha, res.commit.stem, res.landedCount)
	default:
		t.Logf("%s closes %s, %d commit(s) compared; unparseable fragment: %s",
			sha, res.commit.stem, res.landedCount, res.fragmentParseErr)
	}
	if res.declProblem != "" {
		t.Logf("%s closure of %s: feature declaration warning: %s", sha, res.commit.stem, res.declProblem)
	}
}

// add records one judged commit and prints its line. A fragment beside no
// change found is printed as such and recorded for the summary list: it may
// describe a change the comparison does not see, which a reader decides.
func (g *replayGroup) add(t *testing.T, one *replayCommit, took time.Duration, changes []docsurface.Change, fragment bool, fragments []string) {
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
		g.unchangedWithFragment = append(g.unchangedWithFragment, replayUnchangedFragment{
			commit:    *one,
			fragments: fragments,
		})
	case len(names) != 0 && fragment:
		verdict = "answered by its fragment"
	case len(names) != 0:
		verdict = "asked"
		g.asked++
	}
	t.Logf("%s %6.2fs %s [%s] %s", replayShort(one.facts.SHA), took.Seconds(), verdict,
		strings.Join(names, ", "), one.facts.Subject)
}

// report prints the group's totals, says how many of the sample the budget or
// a failure left unjudged, and lists every commit carrying a fragment where
// surface detection found zero changes.
func (g *replayGroup) report(t *testing.T) {
	t.Helper()
	if len(g.took) == 0 {
		t.Errorf("%s: none of the %d sampled was judged", g.name, g.sampled)
		return
	}
	slices.Sort(g.took)
	t.Logf("%s: %d judged, %d unjudged, %d asked; median %.2fs, worst %.2fs", g.name, len(g.took), g.sampled-len(g.took),
		g.asked, g.took[len(g.took)/2].Seconds(), g.took[len(g.took)-1].Seconds())
	if len(g.unchangedWithFragment) == 0 {
		t.Logf("%s with a fragment and 0 surface changes: none", g.name)
		return
	}
	t.Logf("%s with a fragment and 0 surface changes (%d):", g.name, len(g.unchangedWithFragment))
	for index := range g.unchangedWithFragment {
		item := &g.unchangedWithFragment[index]
		label := item.commit.stem
		if label == "" {
			label = strings.Join(item.fragments, ", ")
		}
		t.Logf("  %s (%s) %s", replayShort(item.commit.facts.SHA), label, item.commit.facts.Subject)
	}
}

// reportClosureOwedPages summarizes unchanged owed pages across all evaluated
// closures, lists every closure above replayOwedMax with its feature, and fails
// if the median exceeds replayOwedMax.
func reportClosureOwedPages(t *testing.T, results []replayClosureResult) {
	t.Helper()
	var counts []int
	var aboveThreshold []*replayClosureResult
	noFragment := 0
	unparseable := 0
	withUnchanged := 0
	sum := 0

	for index := range results {
		res := &results[index]
		if res.unjudgedNote != "" || res.popErr != nil || res.surfaceErr != nil || res.fragProblem != "" || res.reachErr != nil {
			continue
		}
		if !res.fragment {
			noFragment++
			continue
		}
		if !res.owedEvaluated {
			unparseable++
			continue
		}
		counts = append(counts, res.owedUnchanged)
		sum += res.owedUnchanged
		if res.owedUnchanged > 0 {
			withUnchanged++
		}
		if res.owedUnchanged > replayOwedMax {
			aboveThreshold = append(aboveThreshold, res)
		}
	}
	if len(counts) == 0 {
		t.Errorf("closures owed pages: none of the closures carried a parseable fragment to evaluate")
		return
	}
	slices.Sort(counts)
	median := medianInt(counts)
	mean := float64(sum) / float64(len(counts))
	worst := counts[len(counts)-1]
	t.Logf("closures owed pages: %d evaluated (%d no fragment, %d unparseable), %d with owedUnchanged>0; "+
		"sum %d, mean %.2f, median %.1f, worst %d",
		len(counts), noFragment, unparseable, withUnchanged, sum, mean, median, worst)

	if len(aboveThreshold) == 0 {
		t.Logf("closures with >%d owed unchanged pages: none", replayOwedMax)
	} else {
		t.Logf("closures with >%d owed unchanged pages (%d):", replayOwedMax, len(aboveThreshold))
		for _, item := range aboveThreshold {
			t.Logf("  %s %s feature=%s owedUnchanged=%d (owed=%d) %s",
				replayShort(item.commit.facts.SHA), item.commit.stem, item.feature,
				item.owedUnchanged, item.owedTotal, item.commit.facts.Subject)
		}
	}
	if median > replayOwedMax {
		t.Errorf("median closure owed unchanged pages = %.1f, want <= %d", median, replayOwedMax)
	}
}

func medianInt(sorted []int) float64 {
	n := len(sorted)
	if n == 0 {
		return 0
	}
	if n%2 == 1 {
		return float64(sorted[n/2])
	}
	return float64(sorted[n/2-1]+sorted[n/2]) / 2
}

func replayShort(sha string) string { return sha[:min(len(sha), 10)] }
