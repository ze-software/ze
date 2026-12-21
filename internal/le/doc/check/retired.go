// Design: docs/architecture/core-design.md -- native documentation verifier actions
// Related: repository.go -- the tracked-file walk this sweep shares with links
// Related: retired_selector.go -- the retired selector value sweep sharing retiredRecords
// Related: ../../le/retired/retired.go -- the retired tooling names the sweep reads
//
// The retired-name sweep finds every tracked line that still names a build
// tag, a harness file name or a harness variable le retired. It reads the one
// declaration package leretired holds, and holds no list of its own. The same
// walk judges every le command a line cites against what le holds
// (commandcitation.go, AC-25 of spec-le-cli-usability), so a citation of a
// command le does not hold, a former spelling of one included, is refused
// too. The declared historical records in retiredRecords (files and
// directories) are shared with retired_selector.go so both sweeps skip the
// same history from one declaration. It is a gate: a line that names one of
// those names, or cites a command le does not hold, outside the declared
// records and exceptions makes it exit 1, and it runs as a stage of the full
// verify (internal/le/verify/engine/stages.go).

package doccheck

import (
	"regexp"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/core/textbuf"
	leretired "github.com/ze-software/ze/internal/le/le/retired"
	specjournal "github.com/ze-software/ze/internal/le/spec/journal"
)

// retiredDeclarations are the files that declare the retired names, the sweep
// and its test. They name every retired name by necessity, so they are not
// callers.
var retiredDeclarations = [...]string{
	"internal/le/le/retired/retired.go",
	"internal/le/doc/check/retired.go",
	"internal/le/doc/check/retired_test.go",
}

// retiredRecord is one source of history the sweeps skip because it records
// what was true on the day the record was written (owner decision,
// 2026-09-24). A record takes one of two forms:
//   - a file: path without a trailing slash, or
//   - a directory: path ending in a slash, covering every file under it.
type retiredRecord struct {
	path string
	why  string
}

// retiredRecords are the historical records AC-16 declares. A record states
// what happened under the names of its day, so a rewrite would falsify it.
var retiredRecords = [...]retiredRecord{
	{path: "plan/journal/", why: "defect rows record the command a session ran when it met the defect"},
	{path: "plan/verification-debt/", why: "debt entries record the command that was not run"},
	{path: "plan/learned/", why: "closed-spec summaries record the commands of their day"},
	{path: "plan/handover/", why: "handovers are frozen session state"},
	{path: "plan/audits/", why: "audits record the commands they ran"},
	{path: "website/blog/", why: "published posts are the owner's authored prose"},
	{path: "website/changes/posts/", why: "published change posts are the owner's authored prose"},
	{path: "website/changes/discord/2026-08-03-weekly.md", why: "a published weekly update"},
	{path: "website/talks/", why: "published talks record the commands of their day"},
	{path: "plan/known-failures/", why: "known-failure shards record the command that failed on the day it failed"},
	{path: "standards/rfc/audit/", why: "RFC audit verdicts record the carrier commands they judged, and the renames those carriers went through"},
	{path: "standards/rfc/discrimination/", why: "discrimination records carry the break the recorder applied on the day it ran, the halt text naming the command of that day included"},
	{path: "plan/records/", why: "historical records retain the commands and paths of their day"},
	{path: "plan/post-release/engineering/tooling-one-off-evidence.md", why: "recovered historical diagnostics explicitly retain original producers, not rerun instructions"},
	{
		path: "internal/le/doc/check/testdata/doc_citation_baseline.txt",
		why:  "the link gate's baseline lists the dead paths that historical records already carried",
	},
	{
		path: "internal/le/verify/engine/testdata/",
		why:  "captured verify logs are parser fixtures that carry the harness output of their day",
	},
	{
		path: "internal/le/completeness_record_test.go",
		why:  "the Makefile migration record names each retired target and the recipe it ran",
	},
	{
		path: "cmd/ze/testdata/godebug-guidance-defect.txt",
		why:  "a verbatim copy of cmd/ze/main.go at a past commit, the defect the GODEBUG guidance test must go red on",
	},
	{
		path: "internal/le/site/testdata/published-health-record.json",
		why:  "a captured copy of a published health record, which the site renderer test replays as published",
	},
	{
		path: "internal/le/site/testdata/published-health-body.html",
		why:  "a captured copy of a published health page, which the site renderer test replays as published",
	},
}

// retiredException is one declared use of an old spelling that names
// something else: a word that happens to be spelled as a retired name.
type retiredException struct {
	file string
	old  string
	// lines are the lines the exception covers, each written as its text with
	// the indentation trimmed. A line is covered when it holds one of them, so
	// a live instruction elsewhere in the same file is still found.
	lines []string
	why   string
}

// retiredExceptions are the declared exceptions of AC-16. Each names the file,
// the old spelling it may keep, the lines that keep it, and why the spelling
// there is not the retired name.
var retiredExceptions = [...]retiredException{
	{
		file:  "internal/component/firewall/validate_test.go",
		old:   retiredZeTestTag,
		lines: []string{"Name:   \"ze_test\","},
		why:   "the nftables table named ze_test, not the build tag",
	},
	{
		file:  "internal/component/pki/rfc5280_issued_encoding_test.go",
		old:   retiredZeTestTag,
		lines: []string{"{\"ze_test\", asn1.TagUTF8String},"},
		why:   "a certificate name whose underscore needs UTF8String, not the build tag",
	},
	{
		file:  "docs/architecture/testing/qemu-integration.md",
		old:   retiredZeTestTag,
		lines: []string{"| Firewall table | nftables in netns | `nft add table ip ze_test` in an isolated namespace |"},
		why:   "the nftables table named ze_test, not the build tag",
	},
	{
		file:  "internal/le/doc/check/retired_selector.go",
		old:   retiredZeTestTag,
		lines: []string{"add table ip ze_test` in an isolated namespace |"},
		why:   "retired-selector exception quoting the nftables table named ze_test, not the build tag",
	},
	{
		file:  retiredGuestLeTestFile,
		old:   retiredLeTestBin,
		lines: []string{retiredGuestKeyLoopLine},
		why:   retiredVariableIgnoredWhy,
	},
	{
		file:  retiredGuestLeTestFile,
		old:   retiredZeTestBin,
		lines: []string{retiredGuestKeyLoopLine},
		why:   retiredVariableIgnoredWhy,
	},
	{
		file:  retiredGuestLeTestFile,
		old:   "le.qemu.test.bin",
		lines: []string{"// le.qemu.test.bin nor ze.qemu.test.bin is registered.", retiredGuestKeyLoopLine},
		why:   retiredVariableIgnoredWhy,
	},
	{
		file:  retiredGuestLeTestFile,
		old:   "ze.qemu.test.bin",
		lines: []string{"// le.qemu.test.bin nor ze.qemu.test.bin is registered.", retiredGuestKeyLoopLine},
		why:   retiredVariableIgnoredWhy,
	},
	{
		file:  retiredQEMUKnobsTestFile,
		old:   retiredLeTestBin,
		lines: []string{"\"ZE_BIN\", \"ZE_STRIPPED_BIN\", \"ZE_TEST_BIN\", \"LE_TEST_BIN\","},
		why:   retiredVariableIgnoredWhy,
	},
	{
		file:  retiredQEMUKnobsTestFile,
		old:   retiredZeTestBin,
		lines: []string{"\"ZE_BIN\", \"ZE_STRIPPED_BIN\", \"ZE_TEST_BIN\", \"LE_TEST_BIN\","},
		why:   retiredVariableIgnoredWhy,
	},
	{
		file:  retiredStressReproTestFile,
		old:   retiredLeTestBin,
		lines: []string{"for _, key := range []string{\"ze.bin\", \"ZE_BIN\", \"ze.test.bin\", \"ZE_TEST_BIN\", \"le.test.bin\", \"LE_TEST_BIN\"} {", "t.Setenv(\"LE_TEST_BIN\", absent)"},
		why:   retiredVariableIgnoredWhy,
	},
	{
		file:  retiredStressReproTestFile,
		old:   retiredZeTestBin,
		lines: []string{"for _, key := range []string{\"ze.bin\", \"ZE_BIN\", \"ze.test.bin\", \"ZE_TEST_BIN\", \"le.test.bin\", \"LE_TEST_BIN\"} {"},
		why:   retiredVariableIgnoredWhy,
	},
	{
		file:  "internal/le/test/functional/exabgp_test.go",
		old:   retiredLeTestBin,
		lines: []string{"if value, present := environment[\"LE_TEST_BIN\"]; present {", "t.Fatalf(\"LE_TEST_BIN = %q, want it unset: the harness is the set's le\", value)"},
		why:   retiredVariableIgnoredWhy,
	},
	{
		file:  retiredHostLoadTestFile,
		old:   "bin/le-test",
		lines: []string{"{\"/usr/bin/le-test ospf\", false},"},
		why:   retiredHarnessRefusedWhy,
	},
	{file: retiredOwnershipTestFile, old: retiredZeTestTag, lines: []string{"\"a retired ze_test tag\":  {\"//go:build ze_test\\n\\npackage main\\n\\nfunc f() { registry.MustRegisterRootHandler(\\\"bgp\\\", nil, m) }\\n\", 1},"}, why: retiredTagRefusedWhy},
	{file: retiredOwnershipTestFile, old: "ze_chaos", lines: []string{"// is allowlisted. No build tag exempts the file: the ze_chaos variant that once", "\"a retired ze_chaos tag\": {\"//go:build ze_chaos\\n\\npackage main\\n\\nfunc f() { registry.MustRegisterRootHandler(\\\"bgp\\\", nil, m) }\\n\", 1},"}, why: retiredTagRefusedWhy},
	{file: retiredHarnessEnvTestFile, old: retiredLeTestBin, lines: []string{"// Method: NewRunner with a stale LE_TEST_BIN exported, then read lePath and", "t.Setenv(\"LE_TEST_BIN\", \"/stale/harness\")"}, why: retiredVariableIgnoredWhy},
	{file: retiredHarnessEnvTestFile, old: "ze.test.no.build", lines: []string{"if env.IsRegistered(\"ze.test.no.build\") {", "t.Fatal(\"ze.test.no.build is still registered\")", "t.Setenv(\"ZE_TEST_NO_BUILD\", tc.retired)"}, why: retiredVariableIgnoredWhy},
	{file: retiredPerfRunnerTestFile, old: "bin/ze-perf", lines: []string{"// bin/ze-perf path. The Docker argv is read where the wrapper renders it.", "t.Errorf(\"a command names a bin/ze-perf path: %q\", argv)"}, why: retiredPerfPathWhy},
}

// retiredGuestKeyLoopLine is the guest-le test's loop over the four retired
// harness variables, which four rows declare.
const retiredGuestKeyLoopLine = "for _, key := range []string{\"le.qemu.test.bin\", \"ze.qemu.test.bin\", \"le.test.bin\", \"ze.test.bin\"} {"

// retiredZeTestTag is the retired build tag that several exceptions declare.
const retiredZeTestTag = "ze_test"

// Files that declare more than one exception, and the variable names that
// several of them declare.
const (
	retiredLeTestBin           = "le.test.bin"
	retiredZeTestBin           = "ze.test.bin"
	retiredGuestLeTestFile     = "internal/le/test/qemu/guestle_run_test.go"
	retiredQEMUKnobsTestFile   = "internal/le/test/qemu/alltests_knobs_test.go"
	retiredStressReproTestFile = "internal/le/test/stressrepro/stressrepro_test.go"
	retiredHostLoadTestFile    = "internal/core/hostload/hostload_test.go"
	retiredOwnershipTestFile   = "internal/le/cli/ownership/commandownership_test.go"
	retiredHarnessEnvTestFile  = "internal/test/runner/harness_env_test.go"
	retiredPerfRunnerTestFile  = "internal/test/perfrunner/run_test.go"
)

// retiredTagRefusedWhy is the reason of the ownership test that feeds a
// retired build tag to prove it no longer exempts a root handler.
const retiredTagRefusedWhy = "a test sample that proves a retired build tag no longer exempts a root handler"

// retiredPerfPathWhy is the reason of the perf runner test that proves no
// command it issues names the retired perf binary.
const retiredPerfPathWhy = "a test that proves no perf runner command names the retired perf binary"

// retiredVariableIgnoredWhy is the reason shared by the tests that export a
// retired variable to prove nothing reads it.
const retiredVariableIgnoredWhy = "a test that exports the retired variable to prove nothing reads it"

// retiredHarnessRefusedWhy is the reason of the test that feeds the retired
// harness file to a matcher to prove it no longer matches.
const retiredHarnessRefusedWhy = "a test sample that proves the retired harness name no longer matches"

// retiredWord is one spelling that contains a retired name and names something
// else wherever it appears. The sweep blanks it out of a line before matching.
type retiredWord struct {
	match *regexp.Regexp
	why   string
}

// retiredWords are the declared spellings of AC-16 that are not file-bound.
var retiredWords = [...]retiredWord{
	{
		match: regexp.MustCompile(`(^|\s)package ze_test(?:$|\s)`),
		why:   "the external test package of pkg/ze, which Go names ze_test, not the build tag",
	},
}

// retiredMasked answers the line with every declared word blanked out, byte
// for byte, so a pattern cannot match inside one.
func retiredMasked(line string) string {
	for _, word := range retiredWords {
		line = word.match.ReplaceAllStringFunc(line, func(found string) string {
			return strings.Repeat(" ", len(found))
		})
	}
	return line
}

// newRetiredRecordMatcher returns a predicate reporting whether a tracked
// relative path is covered by retiredRecords.
func newRetiredRecordMatcher() func(string) bool {
	exact := make(map[string]bool)
	var dirs []string
	for _, record := range &retiredRecords {
		if record.path == "" {
			panic("BUG: doccheck: retiredRecord has no path")
		}
		if strings.HasSuffix(record.path, "/") {
			dirs = append(dirs, record.path)
			continue
		}
		exact[record.path] = true
	}
	return func(rel string) bool {
		if exact[rel] {
			return true
		}
		for _, dir := range dirs {
			if strings.HasPrefix(rel, dir) {
				return true
			}
		}
		return false
	}
}

// retiredExcluded builds the exclusion predicate for sweepRetired: the vendored
// tree, which Ze does not write, the declarations themselves, and the
// historical records matched by recordMatch.
func retiredExcluded(recordMatch func(string) bool) func(string) bool {
	return func(rel string) bool {
		if strings.HasPrefix(rel, "vendor/") {
			return true
		}
		if slices.Contains(retiredDeclarations[:], rel) {
			return true
		}
		return recordMatch(rel)
	}
}

// retiredOwnsRows reports whether a tracked file is a spec under plan/, the
// only file whose owned journal rows section is a journal ownership table
// (plan/journal/README.md, "Owned rows").
func retiredOwnsRows(rel string) bool {
	if !strings.HasPrefix(rel, "plan/") {
		return false
	}
	base := rel[strings.LastIndexByte(rel, '/')+1:]
	if !strings.HasPrefix(base, "spec-") {
		return false
	}
	return strings.HasSuffix(base, ".md")
}

// retiredOwnedRowsAfter answers whether line sits inside a spec's owned
// journal rows section, given whether the line before it did. The section
// opens at its exact heading and runs to the next heading, as the journal
// owner check reads it. Its rows copy journal text verbatim, and plan/journal/
// is a historical record, so rewriting the copy would make it disagree with
// the row it names.
func retiredOwnedRowsAfter(inside bool, line string) bool {
	trimmed := strings.TrimRight(line, " \t\r")
	if trimmed == specjournal.OwnedRowsHeading {
		return true
	}
	if strings.HasPrefix(trimmed, "#") {
		return false
	}
	return inside
}

// retiredResealNotePrefix opens a reseal note: the comment that records why a
// sealed digest (internal/le/ai/hooks/fixtures.go, parity.go) was re-sealed.
const retiredResealNotePrefix = "// Re-sealed "

// retiredSealedDir is the package whose sources hold the sealed digests and
// their reseal notes. A reseal note is skipped only there: anywhere else a
// comment that happens to open with retiredResealNotePrefix is an ordinary
// comment, swept like every other line.
const retiredSealedDir = "internal/le/ai/hooks/"

// retiredSealed reports whether a tracked file is a source of the sealed
// package: a non-test Go file directly in retiredSealedDir. Its tests are not
// sealed, and neither is a package under it.
func retiredSealed(rel string) bool {
	name, found := strings.CutPrefix(rel, retiredSealedDir)
	if !found {
		return false
	}
	if strings.ContainsRune(name, '/') {
		return false
	}
	if strings.HasSuffix(name, "_test.go") {
		return false
	}
	return strings.HasSuffix(name, ".go")
}

// retiredResealNoteAfter answers whether line sits inside a reseal note in a
// sealed source (retiredSealed), given whether the line before it did. A note opens at a comment line
// that starts with retiredResealNotePrefix and runs through the comment lines
// after it, to a bare `//` line or the first line that is not a comment. A
// note records a past re-seal, so it names the spelling the source carried
// then: a historical record, like the journal. The digest values, the catalog
// rows and every other comment in the same file are still swept.
func retiredResealNoteAfter(inside bool, line string) bool {
	trimmed := strings.TrimSpace(line)
	if strings.HasPrefix(trimmed, retiredResealNotePrefix) {
		return true
	}
	if trimmed == "//" {
		return false
	}
	if strings.HasPrefix(trimmed, "//") {
		return inside
	}
	return false
}

// retiredExempt reports whether one old spelling is declared legitimate on one
// line of one file: an exception of that file and spelling lists the line.
func retiredExempt(rel, old, line string) bool {
	for _, exception := range &retiredExceptions {
		if exception.file != rel {
			continue
		}
		if exception.old != old {
			continue
		}
		for _, covered := range exception.lines {
			if strings.Contains(line, covered) {
				return true
			}
		}
	}
	return false
}

// retiredPattern is one retired name, compiled into what a tracked line would
// carry if it still named it.
type retiredPattern struct {
	kind        string
	old         string
	replacement string
	// needle is a normalized fragment every match contains. A file whose
	// normalized bytes lack it cannot match, so its lines are never scanned.
	needle string
	match  *regexp.Regexp
}

// normalizeRetired lowers a text and folds the three separators an env key is
// written with into one, so a single needle stands for every spelling. It works
// on bytes, so the answer has the length of the text and a line of one is at
// the same offsets in the other.
func normalizeRetired(text string) string {
	folded := []byte(text)
	for index, char := range folded {
		switch {
		case char == '-' || char == '_':
			folded[index] = '.'
		case char >= 'A' && char <= 'Z':
			folded[index] = char + ('a' - 'A')
		}
	}
	return string(folded)
}

// Word edges. A file ends at anything that cannot continue a name. A build tag
// ends at anything that cannot continue a Go identifier, so `ze_chaos_` metric
// names and the key spelling `ze_test_bgp_port` are not the tag.
const (
	edgeBefore     = `(?:^|[^A-Za-z0-9_])`
	edgeAfterName  = `(?:$|[^A-Za-z0-9_-])`
	edgeAfterIdent = `(?:$|[^A-Za-z0-9_])`
)

// namePattern compiles the form a retired build tag, file or variable is
// written in.
func namePattern(retired leretired.Retirement) retiredPattern {
	var tb textbuf.Buffer
	switch retired.Kind {
	case leretired.RetiredTag:
		tb.Str(edgeBefore).Str(regexp.QuoteMeta(retired.Old)).Str(edgeAfterIdent)
	case leretired.RetiredVariable:
		// A key is read as `ze.test.bin`, `ZE_TEST_BIN` or `ze-test-bin`, in
		// any case: the env registry treats them as one variable.
		parts := strings.Split(retired.Old, ".")
		for index, part := range parts {
			parts[index] = regexp.QuoteMeta(part)
		}
		tb.Str(`(?i)(?:^|[^a-z0-9])`).Join(parts, `[._-]`).Str(`(?:$|[^a-z0-9])`)
	case leretired.RetiredFile:
		// A name that ends in a separator is a prefix: `bin/ze-test-linux-`
		// takes every architecture after it.
		tb.Str(edgeBefore).Str(regexp.QuoteMeta(retired.Old))
		if !strings.HasSuffix(retired.Old, "-") {
			tb.Str(edgeAfterName)
		}
	case leretired.RetiredKindUnspecified:
		panic("BUG: doccheck.namePattern: a retired name declares no kind; see leretired.Retirements")
	default:
		panic("BUG: retired name has an unknown kind")
	}
	return retiredPattern{
		kind:        retired.Kind.String(),
		old:         retired.Old,
		replacement: retired.Replacement,
		needle:      normalizeRetired(retired.Old),
		match:       regexp.MustCompile(tb.String()),
	}
}

// retiredPatterns compiles every retired name, in the order package leretired
// declares it.
func retiredPatterns() []retiredPattern {
	names := leretired.Retirements()
	patterns := make([]retiredPattern, 0, len(names))
	for _, name := range names {
		patterns = append(patterns, namePattern(name))
	}
	return patterns
}

// RetiredMatch is one tracked line that names a retired name.
type RetiredMatch struct {
	File string `json:"file"`
	Line int    `json:"line"`
}

// RetiredRow is one retired name and every line that still names it.
type RetiredRow struct {
	Kind        string         `json:"kind"`
	Old         string         `json:"old"`
	Replacement string         `json:"replacement"`
	Matches     []RetiredMatch `json:"matches"`
}

// retiredReport is the answer of `le doc check retired-commands`: every
// retired name, with the lines that still name it, and every cited le command
// le does not hold.
type retiredReport struct {
	Rows       []RetiredRow     `json:"rows"`
	Lines      int              `json:"lines"`
	Unheld     []UnheldCitation `json:"unheld"`
	Unreadable []string         `json:"unreadable,omitempty"`
}

// Text renders the rows that still have callers, then the count.
func (r retiredReport) Text() string {
	var out textbuf.Buffer
	for _, row := range r.Rows {
		if len(row.Matches) == 0 {
			continue
		}
		out.Str(row.Kind).Byte(' ').Str(row.Old).Str(" -> ").Str(row.Replacement).
			Str(": ").Int(int64(len(row.Matches))).Str(" line(s)\n")
		for _, match := range row.Matches {
			out.Str("  ").Str(match.File).Byte(':').Int(int64(match.Line)).Byte('\n')
		}
	}
	for _, unheld := range r.Unheld {
		out.Str("unheld ").Str(unheld.File).Byte(':').Int(int64(unheld.Line)).Str(": ").
			Str(unheld.Cited).Str(": ").Str(unheld.Reason).Byte('\n')
	}
	for _, rel := range r.Unreadable {
		out.Str("unreadable: ").Str(rel).Byte('\n')
	}
	out.Int(int64(r.Lines)).Str(" tracked line(s) name a retired name\n")
	out.Int(int64(len(r.Unheld))).Str(" cited le command(s) le does not hold\n")
	return out.String()
}

// sweepRetired reads every tracked file and answers, per retired name, the
// lines that name it, and every cited le command le does not hold. Both read
// the same lines, so the history records, the owned journal rows and the
// reseal notes skip a citation exactly as they skip a retired name.
func sweepRetired(root string) (retiredReport, error) {
	recordMatch := newRetiredRecordMatcher()
	files, err := trackedFiles(root)
	if err != nil {
		return retiredReport{}, err
	}
	patterns := retiredPatterns()
	report := retiredReport{Rows: make([]RetiredRow, len(patterns)), Unheld: []UnheldCitation{}}
	for index, pattern := range patterns {
		report.Rows[index] = RetiredRow{
			Kind: pattern.kind, Old: pattern.old, Replacement: pattern.replacement,
			Matches: []RetiredMatch{},
		}
	}

	candidates := make([]int, 0, len(patterns))
	unreadable, err := walkTracked(root, files, retiredExcluded(recordMatch), func(rel string, raw []byte) error {
		if slices.Contains(raw, 0) {
			return nil
		}
		text := string(raw)
		normalized := normalizeRetired(text)
		candidates = candidates[:0]
		for index, pattern := range patterns {
			if strings.Contains(normalized, pattern.needle) {
				candidates = append(candidates, index)
			}
		}
		// A needle is checked on the line before its expression runs: most
		// lines of a file that names a retired name somewhere name none. Every
		// line is still read for a citation (commandCitationCandidate).
		ownsRows := retiredOwnsRows(rel)
		inOwnedRows := false
		sealed := retiredSealed(rel)
		inResealNote := false
		lineNo := 0
		for start := 0; start <= len(text); {
			end := strings.IndexByte(text[start:], '\n')
			if end < 0 {
				end = len(text)
			} else {
				end += start
			}
			lineNo++
			line, folded := text[start:end], normalized[start:end]
			start = end + 1
			if ownsRows {
				inOwnedRows = retiredOwnedRowsAfter(inOwnedRows, line)
				if inOwnedRows {
					continue
				}
			}
			if sealed {
				inResealNote = retiredResealNoteAfter(inResealNote, line)
				if inResealNote {
					continue
				}
			}
			report.Unheld = append(report.Unheld, unheldCitations(rel, lineNo, line)...)
			for _, index := range candidates {
				pattern := patterns[index]
				if !strings.Contains(folded, pattern.needle) {
					continue
				}
				if !pattern.match.MatchString(retiredMasked(line)) {
					continue
				}
				if retiredExempt(rel, pattern.old, line) {
					continue
				}
				row := &report.Rows[index]
				row.Matches = append(row.Matches, RetiredMatch{File: rel, Line: lineNo})
				report.Lines++
			}
		}
		return nil
	})
	if err != nil {
		return retiredReport{}, err
	}
	for _, file := range unreadable {
		var tb textbuf.Buffer
		report.Unreadable = append(report.Unreadable, tb.Str(file.rel).Str(": ").Err(file.err).String())
	}
	return report, nil
}

// runRetiredCheck is `le doc check retired-commands`, the gate AC-16 of
// spec-le-subject-first-command-tree and AC-25 of spec-le-cli-usability name.
// Every line that still names a retired name, or cites an le command le does
// not hold, makes it answer 1, and the report names each file and line. A
// file it could not read makes the answer incomplete, and that is said with 2
// rather than hidden behind a verdict the sweep cannot support.
func runRetiredCheck(root string) (any, int) {
	report, err := sweepRetired(root)
	if err != nil {
		return errorReport{Error: err.Error()}, 2
	}
	if len(report.Unreadable) != 0 {
		return report, 2
	}
	if report.Lines != 0 {
		return report, 1
	}
	if len(report.Unheld) != 0 {
		return report, 1
	}
	return report, 0
}
