// Helpers the RFC rollup cases share. Nothing here asserts; each function
// answers a corpus or a shape a case in testhealth_test.go then judges.

package testhealth

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/core/textbuf"
	lepath "github.com/ze-software/ze/internal/le/le/path"
	"github.com/ze-software/ze/internal/le/rfc"
)

// repoRoot answers the checkout the real-tree cases measure.
func repoRoot(t *testing.T) string {
	t.Helper()

	root, err := lepath.Root()
	if err != nil {
		t.Fatalf("resolve the checkout root: %v", err)
	}
	return root
}

// packageGoFiles answers one directory's Go source, test files excluded.
//
// The exclusion is what makes the case that reads these files mean anything: a
// case asserting that no file here names a path has to be allowed to name it
// itself.
func packageGoFiles(t *testing.T, directory string) []string {
	t.Helper()

	entries, err := os.ReadDir(directory)
	if err != nil {
		t.Fatalf("reading %s: %v", directory, err)
	}
	var found []string
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		found = append(found, filepath.Join(directory, name))
	}
	if len(found) == 0 {
		t.Fatalf("%s holds no Go source, so nothing was read", directory)
	}
	return found
}

// rowsByRFC keys coverage rows by their RFC stem, which is how two derivations
// of one population are compared: the render sorts by enrolment then by work
// outstanding, and the model answers in requirement order.
func rowsByRFC(rows []coverageRow) map[string]coverageRow {
	out := make(map[string]coverageRow, len(rows))
	for _, row := range rows {
		out[row.rfc] = row
	}
	return out
}

// addGatedRequirements appends one RFC's gated MUSTs to a corpus, in the four
// states rfc.CoverageRows partitions a gated population into: proven in both
// polarities, proven in one, annotated, and carrying no test at all.
//
// The four counts are written out rather than derived from each other, because
// the cases below exist to catch exactly the derivation that conflates two of
// them.
func addGatedRequirements(collected *rfc.Collected, stem string, both, one, annotated, noTest int) {
	next := 0
	nextRID := func() string {
		next++
		var tb textbuf.Buffer
		return tb.Str(rfc.Prefix(stem)).Str("-1-").Int(int64(next)).String()
	}
	gated := func(rid string) rfc.Requirement {
		return rfc.Requirement{RFC: stem, RID: rid, Level: "MUST", Section: "1"}
	}

	for range both {
		rid := nextRID()
		collected.Requirements = append(collected.Requirements, gated(rid))
		collected.Tags = append(collected.Tags,
			rfc.Tag{RID: rid, Polarity: rfc.PolarityPositive, File: "x_test.go"},
			rfc.Tag{RID: rid, Polarity: rfc.PolarityNegative, File: "x_test.go"})
	}
	for range one {
		rid := nextRID()
		collected.Requirements = append(collected.Requirements, gated(rid))
		collected.Tags = append(collected.Tags,
			rfc.Tag{RID: rid, Polarity: rfc.PolarityPositive, File: "x_test.go"})
	}
	for range annotated {
		requirement := gated(nextRID())
		requirement.Annotation = &rfc.Annotation{Kind: rfc.AnnotationGap, Reason: "unbuilt"}
		collected.Requirements = append(collected.Requirements, requirement)
	}
	for range noTest {
		collected.Requirements = append(collected.Requirements, gated(nextRID()))
	}
}

func TestPartialHealthExplainsScopedEvidence(t *testing.T) {
	for _, tc := range []struct{ name, padding string }{
		{"compact", ""},
		{"space", " "},
		{"tab", "\t"},
		{"nonbreaking-space", "\u00a0"},
		{"next-line", "\u0085"},
		{"em-space", "\u2003"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			const summaryPath = "standards/rfc/short/rfc9999.md"
			marker := "{" + tc.padding + "partial" + tc.padding + `: tested "ignored on receipt."; gap "MUST be zero when sent"; sending absent at internal/sample/widget.go::SendWidget}`
			summary := "# RFC 9999\n\n## Meta\n\n| Field | Value |\n|---|---|\n| Use cases | - |\n| Optional use cases | - |\n" +
				"| Title | Widgets |\n| Enrolment | enrolled |\n| Enrolment reason | isolated fixture |\n" +
				"| Implementation | ze |\n| Implementation reason | fixture production boundary |\n" +
				"| Support | bgp-core |\n| Support area | Widgets |\n\n" +
				"## Compliance Checklist\n\n- [ ] [RFC9999-2-1] [MUST] A widget MUST be zero when sent and ignored on receipt. (§2) " + marker + "\n"
			for rel, body := range map[string]string{
				".github/workflows/fixture.yml":  "name: fixture\non: push\njobs: {}\n",
				summaryPath:                      summary,
				rfc.FixtureAggregateRel:          rfc.FixtureAggregateProfile,
				"standards/rfc/full/rfc9999.txt": "Test RFC 9999\n\n2.  Widgets\n\nA widget MUST be zero when sent and ignored on receipt.\n",
				"test/plugin/widget.ci":          "# RFC requirement: RFC9999-2-1 positive -- receipt accepts zero\n# RFC requirement: RFC9999-2-1 negative -- receipt ignores nonzero\nexpect=stdout:contains=OK\n",
				"internal/sample/widget.go":      "package sample\n\nfunc SendWidget(n int) int { return n }\n",
			} {
				path := filepath.Join(root, filepath.FromSlash(rel))
				if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			// The stem is walked and the pair is recorded, so the whole row is
			// proven and the partial one is not: the scope alone moves the figure.
			var records []rfc.DiscriminationRecord
			for _, polarity := range []string{rfc.PolarityPositive, rfc.PolarityNegative} {
				records = append(records, rfc.DiscriminationRecord{RID: "RFC9999-2-1", Polarity: polarity,
					Unit: "test/plugin/widget.ci", Route: rfc.RouteRevert, Producer: "internal/sample/widget.go::SendWidget",
					Break: "return n -> return 0", Citation: "expect=stdout:contains=OK"})
			}
			if err := rfc.FixtureProof(root, "rfc9999", map[string]string{"2:1": "RFC9999-2-1"}, records...); err != nil {
				t.Fatal(err)
			}
			tree := newTree(root)
			tree.tracked = map[string]bool{summaryPath: true}
			metric, _, err := collectRFC(tree, qualityFloors{})
			if err != nil {
				t.Fatal(err)
			}
			density, ok := metric.Data.get("proof_density").(object)
			if !ok {
				t.Fatalf("proof_density is not an object: %T", metric.Data.get("proof_density"))
			}
			annotations, ok := metric.Data.get("annotations").(object)
			if !ok {
				t.Fatalf("annotations is not an object: %T", metric.Data.get("annotations"))
			}
			if density.get("numerator") != 0 || density.get("denominator") != 1 || annotations.get(rfc.AnnotationPartial) != 1 ||
				annotations.get(rfc.AnnotationGap) != 0 || metric.Data.get("gated_without_any_test") != 0 {
				t.Fatalf("health collection conflated scope, whole proof or untested gaps: %+v", metric)
			}
			if !strings.Contains(metric.Detail, "partial") || !strings.Contains(metric.Detail, "scoped evidence") {
				t.Fatal("health explanation lost the distinction between clause evidence and whole proof")
			}
			// Removing only the scope changes coverage interpretation, not the source
			// population; the collected metric must reflect that exact difference.
			if err := os.WriteFile(filepath.Join(root, summaryPath), []byte(strings.Replace(summary, " "+marker, "", 1)), 0o600); err != nil {
				t.Fatal(err)
			}
			whole, _, err := collectRFC(tree, qualityFloors{})
			if err != nil {
				t.Fatal(err)
			}
			wholeDensity, ok := whole.Data.get("proof_density").(object)
			if !ok {
				t.Fatalf("whole proof_density is not an object: %T", whole.Data.get("proof_density"))
			}
			if wholeDensity.get("numerator") != 1 || wholeDensity.get("denominator") != density.get("denominator") {
				t.Fatalf("health ignored authored scope or changed its denominator: %+v", whole)
			}
		})
	}
}

// TestProofDensityCountsOSVerifiedRows checks AC-4 and AC-5 on the health
// proof density: its numerator is the published proven count, Ze proven plus
// OS verified, the same the home card divides, and a lower-layer row with a
// tag and no record is in its denominator only.
//
// Method: one walked fixture RFC through collectRFC, whose three MUST rows
// are one Ze row with a recorded break, one {lower-layer} row whose record
// broke the producer its annotation names (OS verified), and one {lower-layer}
// row with a tagged test and no record (an OS testing gap). The density must
// read 2 / 3: Ze proven alone reads 1 / 3, and the unrecorded row counted
// reads 3 / 3. A row on the no-break or kernel-producer escape takes the same
// route as the unrecorded one, through the same figure pass, which
// rfc.TestProvenPercentCountsOSVerifiedRows drives with both escapes.
func TestProofDensityCountsOSVerifiedRows(t *testing.T) {
	root := t.TempDir()
	const summaryPath = "standards/rfc/short/rfc9999.md"
	const producer = "internal/sample/widget.go::SendWidget"
	lowerLayer := "{lower-layer: Linux kernel; " + producer + " installs the widget, and Linux kernel performs the behavior}"
	summary := "# RFC 9999\n\n## Meta\n\n| Field | Value |\n|---|---|\n| Use cases | - |\n| Optional use cases | - |\n" +
		"| Title | Widgets |\n| Enrolment | enrolled |\n| Enrolment reason | isolated fixture |\n" +
		"| Implementation | ze |\n| Implementation reason | fixture production boundary |\n" +
		"| Support | bgp-core |\n| Support area | Widgets |\n\n" +
		"## Compliance Checklist\n\n" +
		"- [ ] [RFC9999-2-1] [MUST] A widget MUST be zero when sent. (§2)\n" +
		"- [ ] [RFC9999-2-2] [MUST] A gadget MUST be one when sent. (§2) " + lowerLayer + "\n" +
		"- [ ] [RFC9999-2-3] [MUST] A gizmo MUST be two when sent. (§2) " + lowerLayer + "\n"
	for rel, body := range map[string]string{
		".github/workflows/fixture.yml": "name: fixture\non: push\njobs: {}\n",
		summaryPath:                     summary,
		rfc.FixtureAggregateRel:         rfc.FixtureAggregateProfile,
		"standards/rfc/full/rfc9999.txt": "Test RFC 9999\n\n2.  Widgets\n\nA widget MUST be zero when sent. " +
			"A gadget MUST be one when sent. A gizmo MUST be two when sent.\n",
		"test/plugin/widget.ci": "# RFC requirement: RFC9999-2-1 positive -- a widget is sent as zero\n" +
			"# RFC requirement: RFC9999-2-2 positive -- the installed gadget is one\n" +
			"# RFC requirement: RFC9999-2-3 positive -- the installed gizmo is two\n" +
			"expect=stdout:contains=OK\n",
		"internal/sample/widget.go": "package sample\n\nfunc SendWidget(n int) int { return n }\n",
	} {
		path := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	var records []rfc.DiscriminationRecord
	for _, rid := range []string{"RFC9999-2-1", "RFC9999-2-2"} {
		records = append(records, rfc.DiscriminationRecord{RID: rid, Polarity: rfc.PolarityPositive,
			Unit: "test/plugin/widget.ci", Route: rfc.RouteRevert, Producer: producer,
			Break: "return n -> return 0", Citation: "expect=stdout:contains=OK"})
	}
	mapped := map[string]string{"2:1": "RFC9999-2-1", "2:2": "RFC9999-2-2", "2:3": "RFC9999-2-3"}
	if err := rfc.FixtureProof(root, "rfc9999", mapped, records...); err != nil {
		t.Fatal(err)
	}
	tree := newTree(root)
	tree.tracked = map[string]bool{summaryPath: true}
	metric, _, err := collectRFC(tree, qualityFloors{})
	if err != nil {
		t.Fatal(err)
	}
	density, ok := metric.Data.get("proof_density").(object)
	if !ok {
		t.Fatalf("proof_density is not an object: %T", metric.Data.get("proof_density"))
	}
	if density.get("numerator") != 2 || density.get("denominator") != 3 || metric.Value != "2 / 3" {
		t.Fatalf("proof density = %v / %v (value %q), want 2 / 3: Ze proven 1 and OS verified 1 of the 3 MUST "+
			"rows owed, the unrecorded lower-layer row in the denominator only\n%s",
			density.get("numerator"), density.get("denominator"), metric.Value, metric.Detail)
	}
	for _, want := range []string{"1 of them are proven by ze, and 1 are performed by the OS with a verified test",
		"1 are performed by the OS with no verified test yet"} {
		if !strings.Contains(metric.Detail, want) {
			t.Errorf("the detail lacks %q:\n%s", want, metric.Detail)
		}
	}
}

// TestDensityDetailCountsAnExclusionNotOwedOnlyWithItsEvidence: the health
// page's proof-density explanation says what the published sections do with
// an annotated row, and what the figure before them counted.
//
// Method: render the metric over empty counts and read its prose. The
// sections count a {not-applicable}, {feature-declined} or {linux-limit} row
// not owed only when (*evidenceReader).notOwedGap accepts its evidence, and
// keep one it refuses among the rows ze owes: a {not-applicable} or
// {feature-declined} row as exclusion unchecked, a {linux-limit} row as not
// built. The backlog in
// standards/rfc/exclusion-evidence-backlog.txt shelters such rows from the ratchet, so
// the prose must not say every annotated row of a kind is counted not owed.
// The page published a percentage over every gated MUST row until
// 2026-10-31, so it says what that figure counted beside the new one
// (spec-rfc-figures-sectioned-presentation AC-15).
func TestDensityDetailCountsAnExclusionNotOwedOnlyWithItsEvidence(t *testing.T) {
	metric := densityMetric(nil, nil, annotationCounts{}, ratio(0, 0), qualityFloors{values: object{}},
		&rfc.ImplementedSections{}, rfcTotals{})
	for _, unconditional := range []string{
		"recorded as not binding ze, so counted not owed)",
		"nothing is owed and the row is counted not owed,",
		"no proof credit, and counted not owed as OS blocked,",
	} {
		if strings.Contains(metric.Detail, unconditional) {
			t.Errorf("the detail says every row of a kind is counted not owed (%q), "+
				"but a row whose evidence fails stays owed by ze:\n%s", unconditional, metric.Detail)
		}
	}
	for _, want := range []string{
		"counted not owed only once its evidence passes",
		"counted not owed as OS blocked only once its register entry verifies",
		"stays among the rows ze owes, as exclusion unchecked",
		"stays among the rows ze owes, as not built",
		"Until 2026-10-31 this figure was taken over every MUST row of those RFCs but rollups, annotated rows included",
	} {
		if !strings.Contains(metric.Detail, want) {
			t.Errorf("the detail lacks %q:\n%s", want, metric.Detail)
		}
	}
}

// VALIDATES: an untracked enrolled summary on disk under standards/rfc/short is excluded
// from both the model totals and the annotation split in collectRFC.
// PREVENTS: another session's untracked work-in-progress summary breaking the
// annotation partition check during site builds or test-health checks.
func TestCollectRFCIgnoresUntrackedEnrolledSummary(t *testing.T) {
	root := t.TempDir()
	const trackedPath = "standards/rfc/short/rfc9999.md"
	const untrackedPath = "standards/rfc/short/rfc9998.md"
	trackedSummary := "# RFC 9999\n\n## Meta\n\n| Field | Value |\n|---|---|\n| Use cases | - |\n| Optional use cases | - |\n" +
		"| Title | Widgets |\n| Enrolment | enrolled |\n| Enrolment reason | tracked fixture |\n" +
		"| Implementation | ze |\n| Implementation reason | fixture production boundary |\n" +
		"| Support | bgp-core |\n| Support area | Widgets |\n\n" +
		"## Compliance Checklist\n\n" +
		"- [ ] [RFC9999-2-1] [MUST] A widget MUST be zero when sent. (§2) {gap: not built yet}\n"
	untrackedSummary := "# RFC 9998\n\n## Meta\n\n| Field | Value |\n|---|---|\n| Use cases | - |\n| Optional use cases | - |\n" +
		"| Title | Draft Widgets |\n| Enrolment | enrolled |\n| Enrolment reason | untracked wip fixture |\n" +
		"| Implementation | ze |\n| Implementation reason | fixture production boundary |\n" +
		"| Aggregate | bgp-core |\n| Support | - |\n\n" +
		"## Compliance Checklist\n\n" +
		"- [ ] [RFC9998-2-1] [MUST] A draft widget MUST be one when sent. (§2) {gap: wip}\n"
	for rel, body := range map[string]string{
		".github/workflows/fixture.yml":  "name: fixture\non: push\njobs: {}\n",
		trackedPath:                      trackedSummary,
		untrackedPath:                    untrackedSummary,
		rfc.FixtureAggregateRel:          rfc.FixtureAggregateProfile,
		"standards/rfc/full/rfc9999.txt": "Test RFC 9999\n\n2.  Widgets\n\nA widget MUST be zero when sent.\n",
		"standards/rfc/full/rfc9998.txt": "Test RFC 9998\n\n2.  Draft Widgets\n\nA draft widget MUST be one when sent.\n",
	} {
		dst := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(dst), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(dst, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := rfc.FixtureProof(root, "rfc9999", map[string]string{"2:1": "RFC9999-2-1"}); err != nil {
		t.Fatal(err)
	}

	tree := newTree(root)
	tree.tracked = map[string]bool{trackedPath: true}
	metric, _, err := collectRFC(tree, qualityFloors{})
	if err != nil {
		t.Fatalf("collectRFC refused when an untracked enrolled summary was present: %v", err)
	}
	annotations, ok := metric.Data.get("annotations").(object)
	if !ok {
		t.Fatalf("annotations is not an object: %T", metric.Data.get("annotations"))
	}
	if annotations.get(rfc.AnnotationGap) != 1 {
		t.Fatalf("gap annotations = %v, want 1 (untracked summary must not be counted)", annotations.get(rfc.AnnotationGap))
	}
}
