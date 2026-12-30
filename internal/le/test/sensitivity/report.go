// Design: docs/architecture/testing/test-health.md -- the sensitivity gate's answers
//
// report.go holds what the actions of `le test sensitivity` ANSWER, apart from
// what produced them.
//
// One payload, two renderings. A SCAN renders the whole page: the counts, the
// tag universe, and every finding. A CHECK renders the one verdict line, and
// its breach detail goes to stderr, which is where the script put it. Both
// encode as the same JSON document, so `| json` answers one shape whichever
// action produced it.

package testsensitivity

import "github.com/ze-software/ze/internal/core/textbuf"

// The reasons a test is reported. The first two are the script's own spellings,
// and they are what `| match tag-orphan` selects on.
const (
	// ReasonAssertNothing is a Test with no reachable failure call.
	ReasonAssertNothing = "assert-nothing"
	// ReasonTagOrphan is a test file no native test tag set can build.
	ReasonTagOrphan = "tag-orphan"
	// ReasonLoopOnly is a Test whose every check sits in a loop over a product
	// answer, which can be empty.
	ReasonLoopOnly = "loop-only"
	// ReasonUnexplainedSleep is a time.Sleep that does not say what it waits for.
	ReasonUnexplainedSleep = "unexplained-sleep"
)

// Finding is one reported test or sleep, and it is one ROW of its list.
type Finding struct {
	File string `json:"file"`
	Test string `json:"test,omitempty"`
	Line int    `json:"line"`
	// Kind is which detector reported it, one of the reasons above. The sentence
	// that says what is wrong and how to fix it is the detector's (ratchets).
	Kind   string `json:"reason"`
	Detail string `json:"detail,omitempty"`
}

// Result is the whole answer of one scan. The keys are the script's,
// unchanged.
type Result struct {
	AssertNothing []Finding `json:"assert-nothing"`
	TagOrphan     []Finding `json:"tag-orphan"`
	LoopOnly      []Finding `json:"loop-only"`
	Sleeps        []Finding `json:"unexplained-sleep"`
	FilesScanned  int       `json:"files-scanned"`
	TestsScanned  int       `json:"tests-scanned"`
	TagUniverse   []string  `json:"test-tag-universe"`
	Valid         bool      `json:"valid"`
}

// Verdict is one ratchet run: the scan, and the floors it was judged against.
//
// It marshals as the SCAN, so `le test sensitivity check | json` answers the
// same document as the report. The floors are a fact about the judgement rather
// than about the tree, and they are rendered instead.
type Verdict struct {
	Result   Result
	Baseline Baseline
}

// Text renders the scan for a person: the counts, the tag universe, and every
// list. It ends in a newline.
func (r Result) Text() string {
	var tb textbuf.Buffer
	tb.Str("# Test Sensitivity\n\n")
	tb.Str("Test files scanned: ").Int(int64(r.FilesScanned)).Byte('\n')
	tb.Str("Test functions scanned: ").Int(int64(r.TestsScanned)).Byte('\n')
	tb.Str("Test tag universe: ").Join(r.TagUniverse, " ").Byte('\n')

	for _, counted := range (Verdict{Result: r}).ratchets() {
		tb.Str("\n## ").Str(counted.heading).Str(" (").Int(int64(len(counted.findings))).Str(")\n\n")
		counted.list(&tb, "  ")
	}
	return tb.String()
}

// ratchet is one counted list beside its floor, with the words that explain a
// breach. Every rendering and the verdict read this one table, so a detector
// added here reaches all of them.
type ratchet struct {
	reason   string
	heading  string
	findings []Finding
	floor    int
	// problem says what is wrong with the listed findings, and fix what to do.
	problem string
	fix     string
}

// ratchets answers the four counted lists, in the order a reader meets them.
func (v Verdict) ratchets() []ratchet {
	return []ratchet{
		{
			reason: ReasonAssertNothing, heading: "Assert-nothing",
			findings: v.Result.AssertNothing, floor: v.Baseline.AssertNothing,
			problem: "These tests contain no reachable Error/Fatal/Fail call and cannot go red:",
			fix: "Add a real assertion, or annotate the test with a reason:\n" +
				"    // " + escapeComment + " <why this test cannot assert>",
		},
		{
			reason: ReasonTagOrphan, heading: "Tag-orphan",
			findings: v.Result.TagOrphan, floor: v.Baseline.TagOrphan,
			problem: "No native test action can build these files with their required tags:",
			fix:     "Add the tag to a native test action, or delete the file.",
		},
		{
			reason: ReasonLoopOnly, heading: "Loop-only",
			findings: v.Result.LoopOnly, floor: v.Baseline.LoopOnly,
			problem: "Every check of these tests is in a loop over a product answer, so an empty answer passes:",
			fix:     "Check that the answer holds what the test expects before the loop, such as its length.",
		},
		{
			reason: ReasonUnexplainedSleep, heading: "Unexplained-sleep",
			findings: v.Result.Sleeps, floor: v.Baseline.Sleeps,
			problem: "These sleeps do not say what they wait for, so the test guesses at timing:",
			fix: "Wait for the condition, or run the test in a synctest bubble. When the delay is needed, say why above it:\n" +
				"    // sleep(<kind>): <reason> (docs/architecture/testing/ci-format.md lists the kinds)",
		},
	}
}

// list writes one line for each finding.
func (r ratchet) list(tb *textbuf.Buffer, indent string) {
	for _, finding := range r.findings {
		tb.Str(indent).Str(finding.File).Byte(':').Int(int64(finding.Line))
		if finding.Test != "" {
			tb.Byte(' ').Str(finding.Test)
		}
		if finding.Detail != "" {
			tb.Str(" requires ").Str(finding.Detail)
		}
		tb.Byte('\n')
	}
}

// MarshalJSON answers the scan, so one payload shape reaches every caller of
// `| json` whichever action produced it.
func (v Verdict) MarshalJSON() ([]byte, error) { return marshalResult(v.Result) }

// Text renders the one line a passing ratchet prints, and nothing for a failing
// one: a breach is rendered by breach, on stderr, because it is advice rather
// than an answer. It ends in a newline.
func (v Verdict) Text() string {
	if !v.Result.Valid {
		return ""
	}
	var tb textbuf.Buffer
	counts := v.ratchets()
	tb.Str("test-sensitivity: OK (")
	for _, counted := range counts[:2] {
		counted.count(&tb)
		tb.Str(", ")
	}
	tb.Int(int64(v.Result.FilesScanned)).Str(" test files)")
	for _, counted := range counts[2:] {
		tb.Str(", ")
		counted.count(&tb)
	}
	return tb.Byte('\n').String()
}

// count writes the measured number over its floor.
func (r ratchet) count(tb *textbuf.Buffer) {
	tb.Str(r.reason).Byte(' ').Int(int64(len(r.findings))).Byte('/').Int(int64(r.floor))
}

// breach renders what a reader does next about a ratchet that fired, or about a
// floor that has gone slack. It is empty when the counts sit exactly on their
// floors, and it ends in a newline.
func (v Verdict) breach() string {
	var tb textbuf.Buffer
	for _, counted := range v.ratchets() {
		if len(counted.findings) <= counted.floor {
			continue
		}
		tb.Str("\ntest-sensitivity: ").Str(counted.reason).Str(" count ").Int(int64(len(counted.findings))).
			Str(" exceeds baseline ").Int(int64(counted.floor)).Byte('\n')
		tb.Str("  ").Str(counted.problem).Byte('\n')
		counted.list(&tb, "    ")
		tb.Str("  ").Str(counted.fix).Byte('\n')
	}
	if !v.Result.Valid {
		tb.Str("\n  Refresh the floors only when the count went DOWN: ./le test health update\n")
		return tb.String()
	}

	// A floor that is now slack is reported so it gets lowered in the change
	// that earned it, which is what keeps a ratchet tight.
	for _, counted := range v.ratchets() {
		if len(counted.findings) < counted.floor {
			tb.Str("test-sensitivity: baseline is slack (").Str(counted.reason).Byte(' ').
				Int(int64(len(counted.findings))).Byte('<').Int(int64(counted.floor)).
				Str("). Run `./le test health update` to tighten it.\n")
		}
	}
	return tb.String()
}
