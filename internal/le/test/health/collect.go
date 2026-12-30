// Design: docs/architecture/testing/test-health.md -- the metrics on the page
// Overview: testhealth.go -- the package doc these collectors serve
//
// collect.go holds the eight collectors that are not the RFC ledger's. Each
// one answers a metric, and each one REFUSES rather than returning a zero it
// did not measure: a guard that reports a permissive value on a miss is worse
// than no guard (ai/rules/evidence.md).
//
// Two of them answer `unknown` instead, and the distinction is deliberate. An
// input that is absent because nobody has run the thing yet -- no mutation
// sample, no known-failures directory -- is unmeasured, and unmeasured sorts
// ABOVE a bad number on the page. An input that is present and unreadable is a
// broken measurement, and that is an error.
package testhealth

import (
	"os"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
	testsensitivity "github.com/ze-software/ze/internal/le/test/sensitivity"
)

// collectInert answers the metrics of the sensitivity scan: the assert-nothing,
// loop-only, unexplained-sleep and tag-orphan counts, in that order.
//
// The scan is a FUNCTION CALL rather than a `go run` of the same detector.
// That is what closes the fail-open the script carries here: it read the
// detector's JSON by string key with an `or []` fallback, so a renamed or
// missing key answered an empty list -- zero inert tests and zero stranded
// files, which is the goal state for both, on a fact `check` gates.
//
// Status comes from the committed ratchet floor, not from an invented absolute
// threshold. A count sitting exactly at its agreed floor is recorded debt under
// an enforced contract, not a new problem, and coloring it red would make the
// page cry wolf on every run until the debt is fully paid.
func collectInert(t *tree) (sensitivityMetrics, error) {
	scan, err := testsensitivity.Scan(t.root, testsensitivity.Tracked)
	if err != nil {
		return sensitivityMetrics{}, collectErrorf("the sensitivity scan failed: %w", err)
	}
	if scan.TestsScanned == 0 {
		return sensitivityMetrics{}, collectErrorf("the sensitivity scan scanned zero tests")
	}

	// Read through the same validation the tighten path uses. Reading it raw
	// here meant a corrupt baseline crashed long before those guards could
	// report it.
	floors, err := readSensitivityFloors(t.root)
	if err != nil {
		return sensitivityMetrics{}, err
	}

	return sensitivityMetrics{
		inert:  inertMetric(scan, floors),
		loop:   loopMetric(scan, floors),
		sleep:  goSleepMetric(scan, floors),
		orphan: orphanMetric(scan, floors),
	}, nil
}

// sensitivityMetrics is what one sensitivity scan measures.
type sensitivityMetrics struct{ inert, loop, sleep, orphan Metric }

// countedMetric fills the parts that every counted finding list shares: the
// count, the first ten findings, the value and the status against the floor.
func countedMetric(metric Metric, findings []testsensitivity.Finding, limit floor) Metric {
	worst := make([]any, 0, 10)
	for _, finding := range findings[:min(10, len(findings))] {
		entry := object{}
		entry.set("file", finding.File)
		entry.set("test", finding.Test)
		worst = append(worst, entry)
	}
	metric.Data = object{}
	metric.Data.set("count", len(findings))
	metric.Data.set("worst", worst)

	var tb textbuf.Buffer
	metric.Value = tb.Int(int64(len(findings))).Str(floorSuffix(limit)).String()
	metric.Status = ratchetStatus(len(findings), limit)
	return metric
}

// loopMetric renders the loop-only row.
func loopMetric(scan testsensitivity.Result, floors sensitivityFloors) Metric {
	return countedMetric(Metric{
		Key:      keyLoopOnly,
		Question: "Q1",
		Label:    "Tests that check only inside a loop over a product answer",
		Detail: "When the product answers nothing, the loop does not run and the test " +
			"passes without a check.",
		Action: "Check that the answer holds what the test expects before the loop, " +
			"such as its length.",
	}, scan.LoopOnly, floors[keyLoopOnly])
}

// goSleepMetric renders the unexplained-sleep row.
func goSleepMetric(scan testsensitivity.Result, floors sensitivityFloors) Metric {
	return countedMetric(Metric{
		Key:      keyGoSleeps,
		Question: "Q1",
		Label:    "time.Sleep() calls in Go tests with no reason",
		Detail: "Each one guesses how long something takes. A wait for a condition, a " +
			"sleep on a synctest clock and a sleep with a `// sleep(<kind>): <reason>` " +
			"comment are not counted.",
		Action: "Wait for the condition, use a synctest bubble, or give the reason " +
			"above the sleep.",
	}, scan.Sleeps, floors[keyGoSleeps])
}

// inertMetric renders the assert-nothing row.
func inertMetric(scan testsensitivity.Result, floors sensitivityFloors) Metric {
	found := len(scan.AssertNothing)

	worst := make([]any, 0, 10)
	for index, finding := range scan.AssertNothing {
		if index >= 10 {
			break
		}
		entry := object{}
		entry.set("file", finding.File)
		entry.set("test", finding.Test)
		worst = append(worst, entry)
	}

	data := object{}
	data.set("inert", ratio(found, scan.TestsScanned))
	data.set("worst", worst)

	var tb textbuf.Buffer
	value := tb.Int(int64(found)).Str(" / ").Int(int64(scan.TestsScanned)).
		Str(floorSuffix(floors[keyAssertNothing])).String()

	return Metric{
		Key:      keyAssertNothing,
		Question: "Q1",
		Label:    "Tests with no reachable failure call",
		Status:   ratchetStatus(found, floors[keyAssertNothing]),
		Value:    value,
		Detail: "These execute code and pass unconditionally. Breaking the code under test " +
			"would not turn them red.",
		Action: "Add a real assertion, or annotate with `// test-asserts-nothing: <why>` " +
			"when the oracle is genuinely implicit (a must-not-panic smoke test).",
		Data: data,
	}
}

// orphanMetric renders the tag-orphan row, and NAMES every stranded file: the
// list is what `check` gates, so a display slice would hide the eleventh.
func orphanMetric(scan testsensitivity.Result, floors sensitivityFloors) Metric {
	orphans := make([]any, 0, len(scan.TagOrphan))
	for _, finding := range scan.TagOrphan {
		entry := object{}
		entry.set("file", finding.File)
		entry.set("requires", finding.Detail)
		orphans = append(orphans, entry)
	}

	data := object{}
	data.set("orphan_count", len(scan.TagOrphan))
	data.set("orphans", orphans)

	var tb textbuf.Buffer
	value := tb.Int(int64(len(scan.TagOrphan))).Str(floorSuffix(floors[keyTagOrphan])).String()

	return Metric{
		Key:      keyTagOrphan,
		Question: "Q3",
		Label:    "Test files no native test action can build",
		Status:   ratchetStatus(len(scan.TagOrphan), floors[keyTagOrphan]),
		Value:    value,
		Detail: "No registered Go test action supplies these build tags, so the " +
			"tests exist but never run.",
		Action: "Add the tag to a native Go test action, or delete the file. " +
			"Either way the false inventory shrinks.",
		Data: data,
	}
}

// collectInventory answers the honest in-repo test counts, with the counting
// boundary stated.
func collectInventory(t *tree) (Metric, error) {
	counts := object{}
	testFuncs, fuzzFuncs, benchFuncs, testFiles := 0, 0, 0, 0

	for _, subtree := range testRoots {
		listed, err := t.trackedMatching(subtree, inventoryGoTestSuffix)
		if err != nil {
			return Metric{}, err
		}
		for _, rel := range listed {
			body, readErr := t.readBody(rel)
			if readErr != nil {
				return Metric{}, readErr
			}
			// goTestDeclared is the rule GoTestDeclarations applies to a blob of
			// a committed tree (inventory.go).
			declared := goTestDeclared(body)
			testFiles++
			testFuncs += declared.Tests
			fuzzFuncs += declared.Fuzz
			benchFuncs += declared.Benchmarks
		}
	}
	if testFuncs == 0 {
		return Metric{}, collectErrorf("counted zero test functions in the repository")
	}

	ciFiles, err := t.trackedMatching(inventoryFunctionalRoot, inventoryCISuffix)
	if err != nil {
		return Metric{}, err
	}
	etFiles, err := t.trackedMatching(inventoryFunctionalRoot, inventoryEditorSuffix)
	if err != nil {
		return Metric{}, err
	}

	// The insertion order is the script's, which is what the page's table
	// columns would read if this metric ever grew one. The JSON sorts anyway.
	counts.set("test_funcs", testFuncs)
	counts.set("fuzz_funcs", fuzzFuncs)
	counts.set("bench_funcs", benchFuncs)
	counts.set("test_files", testFiles)
	counts.set("ci_files", len(ciFiles))
	counts.set("et_files", len(etFiles))

	data := object{}
	data.set("counts", counts)

	var tb textbuf.Buffer
	value := tb.Int(int64(testFuncs)).Str(" test functions").String()
	tb.Reset()
	detail := tb.Int(int64(testFiles)).Str(" Go test files, ").Int(int64(fuzzFuncs)).
		Str(" fuzz targets, ").Int(int64(benchFuncs)).Str(" benchmarks, ").
		Int(int64(len(ciFiles))).Str(" .ci scenarios, ").Int(int64(len(etFiles))).
		Str(" .et editor tests. Counts cover ").Join(testRoots[:], ", ").
		Str(" only: vendor/ and third_party/gokrazy/modcache/ are third-party module trees and are excluded.").
		String()

	return Metric{
		Key:      "inventory",
		Question: "Q2",
		Label:    "In-repo test inventory",
		Status:   statusOK,
		Value:    value,
		Detail:   detail,
		Action: "This is volume, not health. It is here to state the counting boundary, " +
			"because a count that silently includes vendored tests inflates by ~6x.",
		Data: data,
	}, nil
}

// collectSleepRatchet answers the .ci sleep ratchet headroom. Sleeps hide the
// races they paper over.
func collectSleepRatchet(t *tree) (Metric, error) {
	var tb textbuf.Buffer
	if !exists(filepath.Join(t.root, filepath.FromSlash(sleepBaseline))) {
		return Metric{
			Key:      keySleeps,
			Question: "Q1",
			Label:    "time.sleep() in .ci tests",
			Status:   statusUnknown,
			Value:    statusUnknown,
			Detail:   tb.Str(sleepBaseline).Str(" does not exist.").String(),
			Action:   "Restore the baseline file; the ratchet is unenforced without it.",
		}, nil
	}

	raw, err := t.readBody(sleepBaseline)
	if err != nil {
		return Metric{}, err
	}
	// The baseline is the composable delta form: full-line `#` comments plus
	// signed-integer lines that sum to the ceiling. A file with no parseable
	// integer line is malformed and must fail closed -- a garbage baseline may
	// not silently disable the ratchet (ai/rules/evidence.md).
	ceiling, active := parseSleepBaseline(raw)
	if !active {
		tb.Reset()
		return Metric{}, collectErrorf("%s has no parseable ceiling (delta form: `#` comments "+
			"+ signed-int lines): %s", sleepBaseline, tb.Quoted(strings.TrimSpace(raw)).String())
	}

	listed, err := t.trackedMatching("test", ".ci")
	if err != nil {
		return Metric{}, err
	}
	actual := 0
	for _, rel := range listed {
		body, readErr := t.readBody(rel)
		if readErr != nil {
			return Metric{}, readErr
		}
		actual += strings.Count(body, "time.sleep(")
	}

	status := statusWarn
	if actual <= ceiling {
		status = statusOK
	}

	data := object{}
	data.set("actual", actual)
	data.set("baseline", ceiling)
	data.set("headroom", ceiling-actual)

	tb.Reset()
	return Metric{
		Key:      keySleeps,
		Question: "Q1",
		Label:    "time.sleep() calls in .ci tests",
		Status:   status,
		Value:    tb.Int(int64(actual)).Str(" (floor ").Int(int64(ceiling)).Byte(')').String(),
		Detail: "A sleep is a guess about timing that hides the race it was added to mask. " +
			"The ratchet allows the count to fall, never rise.",
		Action: "Replace a sleep with a payload-predicate wait (wait_until, dispatch_until), " +
			"then lower the floor in the same change.",
		Data: data,
	}, nil
}

// declaredFuncs counts the top-level `func <kind><Name>(` declarations in a Go
// body, the lines the script's `(?m)^func (Test[A-Z_][A-Za-z0-9_]*)\(` matches
// for kind Test, and likewise for Fuzz and Benchmark.
//
// It reads by hand rather than through that pattern: the line anchor leaves the
// regexp engine no literal to seek to, so it walked every byte of every test
// file in the repository, three times. Only a line that opens "func " is read.
func declaredFuncs(body, kind string) int {
	declared := 0
	for rest := body; ; {
		if declaresFunc(rest, kind) {
			declared++
		}
		next := strings.IndexByte(rest, '\n')
		if next < 0 {
			return declared
		}
		rest = rest[next+1:]
	}
}

// declaresFunc reports whether text opens with `func <kind><Name>(`, where the
// name's first byte is from [A-Z_] and the rest from [A-Za-z0-9_]. The name is
// read greedily and must end at the bracket, which is the only reading the
// pattern admits: a shorter name would end on a name byte, not on "(".
func declaresFunc(text, kind string) bool {
	rest, opens := strings.CutPrefix(text, "func ")
	if !opens {
		return false
	}
	rest, opens = strings.CutPrefix(rest, kind)
	if !opens {
		return false
	}
	if rest == "" {
		return false
	}
	if rest[0] != '_' && (rest[0] < 'A' || rest[0] > 'Z') {
		return false
	}
	end := 1
	for end < len(rest) && isNameByte(rest[end]) {
		end++
	}
	return end < len(rest) && rest[end] == '('
}

// isNameByte reports whether a byte is in [A-Za-z0-9_].
func isNameByte(char byte) bool {
	switch {
	case char == '_':
		return true
	case 'a' <= char && char <= 'z':
		return true
	case 'A' <= char && char <= 'Z':
		return true
	default:
		return '0' <= char && char <= '9'
	}
}

// assertsAnError reports whether comment-free test code holds a token that
// expects an error: a negative word, a negative call, or an errNilGuard.
func assertsAnError(code string) bool {
	for _, word := range negativeWords {
		if containsWord(code, word) {
			return true
		}
	}
	for _, call := range negativeCalls {
		if strings.Contains(code, call) {
			return true
		}
	}
	return errNilGuard.MatchString(code)
}

// containsWord reports whether word occurs in text with no name byte directly
// before or after it. Every word opens and closes on a name byte, so that is
// the whole of RE2's `\b` on both sides.
func containsWord(text, word string) bool {
	for at := 0; ; {
		found := strings.Index(text[at:], word)
		if found < 0 {
			return false
		}
		begin := at + found
		end := begin + len(word)
		before := begin == 0 || !isNameByte(text[begin-1])
		after := end == len(text) || !isNameByte(text[end])
		if before && after {
			return true
		}
		at = begin + 1
	}
}

// dropLineComments removes every `//` and the rest of its line, keeping the
// newline: what the script's `//[^\n]*` replaced with nothing. It runs before
// dropBlockComments, so a `/*` inside a line comment opens nothing, as it did.
func dropLineComments(text string) string {
	if !strings.Contains(text, "//") {
		return text
	}
	var kept strings.Builder
	kept.Grow(len(text))
	for {
		at := strings.Index(text, "//")
		if at < 0 {
			kept.WriteString(text)
			return kept.String()
		}
		kept.WriteString(text[:at])
		end := strings.IndexByte(text[at:], '\n')
		if end < 0 {
			return kept.String()
		}
		text = text[at+end:]
	}
}

// dropBlockComments removes every `/*` through the first `*/` after it: what
// the script's `(?s)/\*.*?\*/` replaced with nothing. A `/*` with no close
// stays, and so does everything after it, because no later `/*` can find a
// close the first one could not.
func dropBlockComments(text string) string {
	if !strings.Contains(text, "/*") {
		return text
	}
	var kept strings.Builder
	kept.Grow(len(text))
	for {
		at := strings.Index(text, "/*")
		if at < 0 {
			kept.WriteString(text)
			return kept.String()
		}
		end := strings.Index(text[at+2:], "*/")
		if end < 0 {
			kept.WriteString(text)
			return kept.String()
		}
		kept.WriteString(text[:at])
		text = text[at+2+end+2:]
	}
}

// areaCount is one subsystem's share of the negative-test ratio.
type areaCount struct {
	name     string
	files    int
	negative int
}

// collectNegativeTests answers the share of test files that assert an error
// path, per subsystem.
func collectNegativeTests(t *tree, floors qualityFloors) (Metric, error) {
	order := make([]string, 0)
	perArea := make(map[string]*areaCount)

	for _, subtree := range testRoots {
		listed, err := t.trackedMatching(subtree, "_test.go")
		if err != nil {
			return Metric{}, err
		}
		for _, rel := range listed {
			body, readErr := t.readBody(rel)
			if readErr != nil {
				return Metric{}, readErr
			}
			name := areaOf(rel)
			area, seen := perArea[name]
			if !seen {
				area = &areaCount{name: name}
				perArea[name] = area
				order = append(order, name)
			}
			area.files++
			code := dropBlockComments(dropLineComments(body))
			if assertsAnError(code) {
				area.negative++
			}
		}
	}

	totalFiles, totalNegative := 0, 0
	for _, name := range order {
		totalFiles += perArea[name].files
		totalNegative += perArea[name].negative
	}
	if totalFiles == 0 {
		return Metric{}, collectErrorf("no test files found while measuring negative-test ratio")
	}

	// Only areas with enough files for the ratio to mean anything. The sort is
	// STABLE over that ratio, so the many ties break on the order the files
	// arrived in -- which is why tracked_matching orders paths the way Python
	// orders them (tracked.go, lessByPathParts).
	ranked := make([]string, 0, len(order))
	for _, name := range order {
		if perArea[name].files >= 5 {
			ranked = append(ranked, name)
		}
	}
	sort.SliceStable(ranked, func(i, j int) bool {
		left, right := perArea[ranked[i]], perArea[ranked[j]]
		return float64(left.negative)/float64(left.files) < float64(right.negative)/float64(right.files)
	})

	worst := make([]any, 0, 10)
	for index, name := range ranked {
		if index >= 10 {
			break
		}
		area := perArea[name]
		entry := object{}
		entry.set("area", area.name)
		entry.set("negative", area.negative)
		entry.set("files", area.files)
		entry.set("percent", roundTo1(100.0*float64(area.negative)/float64(area.files)))
		worst = append(worst, entry)
	}

	overall := ratio(totalNegative, totalFiles)
	data := object{}
	data.set("overall", overall)
	data.set("worst", worst)

	var tb textbuf.Buffer
	return Metric{
		Key:      keyNegative,
		Question: "Q2",
		Label:    "Test files that expect a specific error",
		Status:   floors.status(keyNegative, percentOf(overall)),
		Value:    tb.Int(int64(totalNegative)).Str(" / ").Int(int64(totalFiles)).String(),
		Detail: "Counts files using an error-expectation token (wantErr, ErrorIs, " +
			"assert.Error, ...), with comments stripped. Setup guards of the form " +
			"`if err != nil { t.Fatal(err) }` are deliberately NOT counted: those assert the " +
			"happy path. Blind spot: expecting *an* error is weaker than pinning the right one.",
		Action: "Take the lowest-ranked subsystem and add malformed-input or fault-injection cases.",
		Data:   data,
	}, nil
}

// areaOf answers the subsystem a test file belongs to.
//
// The first three path components of the DIRECTORY, never of the file: taking
// them from the path made 117 of 318 "areas" single files, and the five-file
// filter then dropped every one of them, so whole trees could never appear in
// the table this metric's own action tells you to act on.
func areaOf(rel string) string {
	parent := path.Dir(rel)
	if parent == "." {
		return parent
	}
	parts := strings.Split(parent, "/")
	if len(parts) > 3 {
		parts = parts[:3]
	}
	return strings.Join(parts, "/")
}

// bucket is one package-age bucket of the adoption metric.
type bucket struct {
	packages    int
	withFuzz    int
	withRFCTag  int
	withCI      int
	fuzzSeen    map[string]bool
	rfcSeen     map[string]bool
	packageSeen map[string]bool
}

// newBucket declares an empty bucket with its per-directory memories.
func newBucket() *bucket {
	return &bucket{
		fuzzSeen:    map[string]bool{},
		rfcSeen:     map[string]bool{},
		packageSeen: map[string]bool{},
	}
}

// collectAdoption answers age-bucketed technique adoption: the
// forward-only-adoption detector.
//
// A technique introduced in year N and never back-filled shows as a step: new
// packages carry it, older ones never do. Global counts cannot see this, which
// is why back-filling is a BLOCKING rule.
//
// Package age uses each directory's first-commit date. Coarse year buckets keep
// the generated page stable: a new commit to an existing package does not move
// its first-commit year, so the page does not churn.
func collectAdoption(t *tree) (Metric, error) {
	shallow, err := t.gitOutput("rev-parse", "--is-shallow-repository")
	if err == nil && strings.TrimSpace(shallow) == "true" {
		// In a shallow clone git attributes every file to the graft commit, so
		// every package lands in one bucket. Rendering that would make the page
		// differ from the committed one and red the staleness gate with no
		// escape: the diagnostic would say "regenerate and commit", which then
		// breaks every full clone. Unmeasured is the honest answer.
		return Metric{
			Key:      "adoption",
			Question: "Q2",
			Label:    "Technique adoption by package age",
			Status:   statusUnknown,
			Value:    statusUnknown,
			Detail: "This is a shallow clone, so git attributes every file to the graft " +
				"commit and package age cannot be derived. Re-run in a full clone " +
				"(`git fetch --unshallow`).",
			Action: "Nothing to do here; the metric needs full history.",
		}, nil
	}

	firstSeen, err := firstCommitByDirectory(t)
	if err != nil {
		return Metric{}, err
	}

	buckets := map[string]*bucket{}
	var undated []string
	undatedSeen := map[string]bool{}

	for _, subtree := range testRoots {
		listed, listErr := t.trackedMatching(subtree, "_test.go")
		if listErr != nil {
			return Metric{}, listErr
		}
		for _, rel := range listed {
			directory := path.Dir(rel)
			stamp, dated := firstSeen[directory]
			if !dated {
				if !undatedSeen[directory] {
					undatedSeen[directory] = true
					undated = append(undated, directory)
				}
				continue
			}
			year := yearOf(stamp)
			slot, ok := buckets[year]
			if !ok {
				slot = newBucket()
				buckets[year] = slot
			}
			// Track seen directories as a SET per bucket. A single-slot
			// sentinel over-counted plenty: sorting by full path puts a
			// subdirectory between two files of its parent, the parent is
			// re-entered, and its package is counted again -- 70 re-entries on
			// this repository, publishing 490 packages where 481 exist.
			if !slot.packageSeen[directory] {
				slot.packages++
				slot.packageSeen[directory] = true
			}
			body, readErr := t.readBody(rel)
			if readErr != nil {
				return Metric{}, readErr
			}
			if !slot.fuzzSeen[directory] && declaredFuncs(body, "Fuzz") > 0 {
				slot.withFuzz++
				slot.fuzzSeen[directory] = true
			}
			if !slot.rfcSeen[directory] && strings.Contains(body, "RFC requirement:") {
				slot.withRFCTag++
				slot.rfcSeen[directory] = true
			}
		}
	}

	// .ci functional tests live under test/, not beside the Go test files, so
	// they carry their own adoption story: counting a directory as having .ci
	// coverage lets the step-detector show whether functional testing was
	// back-filled to older subsystems too.
	listed, err := t.trackedMatching("test", ".ci")
	if err != nil {
		return Metric{}, err
	}
	ciSeen := map[string]bool{}
	for _, rel := range listed {
		directory := path.Dir(rel)
		stamp, dated := firstSeen[directory]
		if !dated {
			if !undatedSeen[directory] {
				undatedSeen[directory] = true
				undated = append(undated, directory)
			}
			continue
		}
		year := yearOf(stamp)
		var tb textbuf.Buffer
		key := tb.Str(year).Byte('\x00').Str(directory).String()
		if ciSeen[key] {
			continue
		}
		ciSeen[key] = true
		slot, ok := buckets[year]
		if !ok {
			slot = newBucket()
			buckets[year] = slot
		}
		slot.withCI++
	}

	if len(buckets) == 0 {
		return Metric{}, collectErrorf("could not bucket any package by first-commit date")
	}

	return adoptionMetric(buckets, undated), nil
}

// adoptionMetric renders the bucket table.
func adoptionMetric(buckets map[string]*bucket, undated []string) Metric {
	years := make([]string, 0, len(buckets))
	for year := range buckets {
		years = append(years, year)
	}
	slices.Sort(years)

	clean := object{}
	for _, year := range years {
		slot := buckets[year]
		entry := object{}
		entry.set("packages", slot.packages)
		entry.set("with_fuzz", slot.withFuzz)
		entry.set("with_rfc_tag", slot.withRFCTag)
		entry.set("with_ci", slot.withCI)
		clean.set(year, entry)
	}

	detail := "A technique adopted only forward from its introduction shows here as a step: " +
		"recent buckets carry it, older ones never do."
	status := statusOK
	if len(undated) > 0 {
		// Silently dropping these would shrink the denominator with no signal,
		// which is the fail-open this page exists to avoid.
		status = statusWarn
		var tb textbuf.Buffer
		detail = tb.Str(detail).Byte(' ').Int(int64(len(undated))).
			Str(" directory(ies) have no add-commit in this history and are excluded; " +
				"a shallow clone is the usual cause.").String()
	}

	data := object{}
	data.set("buckets", clean)
	data.set("undated_directories", len(undated))

	var tb textbuf.Buffer
	return Metric{
		Key:      "adoption",
		Question: "Q2",
		Label:    "Technique adoption by package age",
		Status:   status,
		Value:    tb.Int(int64(len(years))).Str(" age buckets").String(),
		Detail:   detail,
		Action: "Back-fill the oldest bucket, or record the uncovered remainder as tracked " +
			"backlog (ai/rules/testing.md, Back-Fill New Test Types).",
		Data: data,
	}
}

// firstCommitByDirectory answers each directory's first-commit timestamp.
//
// Both diff knobs are PINNED. Rename detection is controlled by the user's
// diff.renames config, and with it on a renamed file's add is not reported: 515
// directories got a different first-commit stamp and 258 moved year bucket, so
// one commit rendered two different pages on two machines.
func firstCommitByDirectory(t *tree) (map[string]int64, error) {
	out, err := t.gitOutput(
		"-c", "diff.renames=false", "-c", "core.quotePath=false",
		"log", "--reverse", "--diff-filter=A", "--format=%H %at", "--name-only", "--no-renames")
	if err != nil {
		return nil, collectErrorf("git log failed: %w", err)
	}

	firstSeen := map[string]int64{}
	var stamp int64
	for line := range strings.SplitSeq(out, "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		if when, header := commitHeader(line); header {
			stamp = when
			continue
		}
		directory := path.Dir(line)
		if directory == "." || directory == "" {
			continue
		}
		if _, seen := firstSeen[directory]; !seen {
			firstSeen[directory] = stamp
		}
	}
	return firstSeen, nil
}

// commitHeader reads a `<sha> <unix-time>` line, and reports false for a file
// name. The shape is the discriminator the script used: two whitespace-split
// fields, the first forty characters long and the second all digits.
func commitHeader(line string) (int64, bool) {
	fields := strings.Fields(line)
	if len(fields) != 2 || len(fields[0]) != 40 || !allDigits(fields[1]) {
		return 0, false
	}
	stamp := int64(0)
	for index := range len(fields[1]) {
		stamp = stamp*10 + int64(fields[1][index]-'0')
	}
	return stamp, true
}

// allDigits reports whether every byte is an ASCII digit, and refuses an empty
// string the way Python's str.isdigit does.
func allDigits(value string) bool {
	if value == "" {
		return false
	}
	for index := range len(value) {
		if value[index] < '0' || value[index] > '9' {
			return false
		}
	}
	return true
}

// yearOf answers the UTC year of a unix timestamp.
func yearOf(stamp int64) string {
	var tb textbuf.Buffer
	return tb.Int(int64(time.Unix(stamp, 0).UTC().Year())).String()
}

// knownFailuresLabel names the metric for what it counts: failures somebody
// filed because nobody could diagnose them, not tests that fail.
const knownFailuresLabel = "Undiagnosed test failures on file"

// collectKnownFailures answers the undiagnosed test failures on file. Debt that is
// tracked but still debt.
//
// One file per LIVE failure; RESOLVED.md archives the history verbatim;
// README.md holds the logging instructions. Neither of those two is a live
// failure. The aggregate is folded on read here, never stored.
func collectKnownFailures(t *tree) (Metric, error) {
	directory := filepath.Join(t.root, filepath.FromSlash(knownFailures))
	info, err := os.Stat(directory)
	//nolint:nilerr // an absent directory is UNMEASURED, which is a metric value
	// rather than a failure of this run: reporting "0 known failures" for a
	// directory nobody could read is the sensor rot the page exists to expose.
	if err != nil || !info.IsDir() {
		// An absent input is unmeasured, never healthy. Reporting "0 known
		// failures" for a directory nobody could read is the sensor-rot failure
		// the page exists to expose.
		return Metric{
			Key:      "known-failures",
			Question: "Q3",
			Label:    knownFailuresLabel,
			Status:   statusUnknown,
			Value:    statusUnknown,
			Detail:   "plan/known-failures/ does not exist, so nothing was measured.",
			Action:   "Restore the directory, or drop this metric if the log was retired.",
		}, nil
	}

	entries, err := os.ReadDir(directory)
	if err != nil {
		return Metric{}, collectErrorf("%s cannot be listed: %w", knownFailures, err)
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		if strings.HasSuffix(entry.Name(), ".md") {
			names = append(names, entry.Name())
		}
	}
	slices.Sort(names)

	// LIVE = one shard file per live failure, excluding the two bookkeeping
	// files. Counting the RESOLVED archive would report the debt this project
	// has already paid off.
	live, struck := 0, 0
	for _, name := range names {
		if name == "README.md" || name == "RESOLVED.md" {
			continue
		}
		body, readErr := t.readBody(path.Join(knownFailures, name))
		if readErr != nil {
			return Metric{}, readErr
		}
		if shardIsStruck(body) {
			struck++
			continue
		}
		live++
	}

	resolved := struck
	if exists(filepath.Join(directory, "RESOLVED.md")) {
		body, readErr := t.readBody(path.Join(knownFailures, "RESOLVED.md"))
		if readErr != nil {
			return Metric{}, readErr
		}
		for line := range strings.SplitSeq(body, "\n") {
			if strings.HasPrefix(line, "### ") {
				resolved++
			}
		}
	}

	status := statusWarn
	if live == 0 {
		status = statusOK
	}

	data := object{}
	data.set("live", live)
	data.set("resolved", resolved)

	var tb textbuf.Buffer
	detail := tb.Str("Test failures nobody could reproduce or diagnose, one file for each (").
		Int(int64(resolved)).
		Str(" resolved entries are not counted). This is not the number of tests that fail in CI: " +
			"GitHub Actions shows the result of each pushed commit at " +
			"https://github.com/ze-software/ze/actions/workflows/verify.yml.").String()
	tb.Reset()

	return Metric{
		Key:      "known-failures",
		Question: "Q3",
		Label:    knownFailuresLabel,
		Status:   status,
		Value:    tb.Int(int64(live)).String(),
		Detail:   detail,
		Action: "Fix or delete the oldest entry; a permanently logged failure is a deleted " +
			"test with extra steps.",
		Data: data,
	}, nil
}

// shardIsStruck reports whether a live shard's first `### ` heading is struck
// through.
//
// The sharded model never writes a struck live shard -- a cleared red is moved
// to RESOLVED.md and its shard deleted -- but a stray strike must not be able
// to inflate the live-debt figure, so it is treated as resolved.
func shardIsStruck(body string) bool {
	for line := range strings.SplitSeq(body, "\n") {
		if strings.HasPrefix(line, "### ") {
			return strings.HasPrefix(strings.TrimSpace(line[4:]), "~~")
		}
	}
	return false
}
