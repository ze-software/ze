package rfc

import (
	"encoding/json"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	lepath "github.com/ze-software/ze/internal/le/le/path"
	"github.com/ze-software/ze/internal/le/rfc/graph"
)

// checkFixtureTree writes the smallest checkout Check can judge: one enrolled RFC whose
// summary declares one gated MUST, the nightly workflow the carrier scanner reads, and the
// public status row enrolment obliges. The caller adds or replaces files to plant what the
// test is about.
func checkFixtureTree(t *testing.T, extra map[string]string) string {
	t.Helper()

	files := map[string]string{
		FixtureAggregateRel: FixtureAggregateProfile,
		selftestWorkflowRel: selftestWorkflow,
		selftestSummaryRel: "# RFC 9999\n\n" + selftestMeta + "\n## Compliance Checklist\n\n" +
			"- [ ] [" + selftestRIDSend + "] [MUST] A speaker MUST send the widget (§2)\n",
		"standards/rfc/full/rfc9999.txt": checkFixtureSource,
		"standards/rfc/drain-budget.txt": "start 2026-07-29\nrate 0\n",
		evidenceBacklogRel:               fixtureEvidenceBacklog,
		// The tag scanner type-checks the packages carrying tags under every feature gate,
		// so the manifest must name at least one. This fixture's one gated package holds
		// nothing.
		"feature-gates.txt": "ze_widget  internal/widget\n",
	}
	maps.Copy(files, extra)

	root := t.TempDir()
	// A fixture owns its history; Git must not discover a repository or
	// sandbox marker above its temporary directory.
	t.Setenv("GIT_CEILING_DIRECTORIES", filepath.Dir(root))
	for rel, body := range files {
		path := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatalf("fixture directory: %v", err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatalf("fixture file: %v", err)
		}
	}

	// A module fixture uses the same content-addressed Go build cache as the
	// checkout. The toolchain still derives its environment from the fixture;
	// only cache storage is shared, never a Check verdict or source tree.
	if _, module := files["go.mod"]; module {
		cache := filepath.Join(checkoutRoot(t), "cache")
		if err := os.MkdirAll(cache, 0o750); err != nil {
			t.Fatalf("prepare the shared fixture Go cache: %v", err)
		}
		if err := os.Symlink(cache, filepath.Join(root, "cache")); err != nil {
			t.Fatalf("link the fixture Go cache: %v", err)
		}
	}

	// Every enrolled RFC owes an extraction sign-off (02b164de51, owner directive
	// 2026-09-21), so a tree whose only violation is the planted one carries a valid
	// artifact. A caller that plants its own artifact keeps it.
	if _, planted := extra[checkFixtureExtractionRel]; !planted {
		signCheckFixture(t, root)
	}

	// The two generated ledger pages are written by the production writer rather than typed
	// here, so the fixture cannot drift from what the freshness check derives, and so a
	// planted violation is the only violation the tree carries.
	if _, err := IndexUpdate(root); err != nil {
		t.Fatalf("write the fixture ledger pages: %v", err)
	}
	return root
}

// checkFixtureSource is the fixture RFC's source text. Its one site sits in section 2,
// which is where the fixture summary's requirement says it comes from.
const checkFixtureSource = "Test RFC 9999\n\n1.  Introduction\n\n    This document describes widgets.\n\n" +
	"2.  Widgets\n\n    A speaker MUST send the widget.\n"

// checkFixtureExtractionRel is where the fixture RFC's extraction sign-off lives.
const checkFixtureExtractionRel = "standards/rfc/extraction/rfc9999.json"

// signCheckFixture writes the extraction sign-off for the summary and source text the
// fixture tree holds, through the selftest's own artifact writer. A site the writer maps
// to a requirement this summary does not declare is excluded instead, so the artifact
// agrees with whichever summary the caller planted.
func signCheckFixture(t *testing.T, root string) {
	t.Helper()

	body, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(selftestSummaryRel)))
	if err != nil {
		t.Fatalf("read the fixture summary: %v", err)
	}
	requirements, err := ParseSummaryText(string(body), selftestStem, selftestSummaryRel, registerByNumber(selftestStem))
	if err != nil {
		t.Fatalf("parse the fixture summary: %v", err)
	}
	inventory, err := NewDeriver(root).Inventory(selftestStem, gatedCounts(requirements)[selftestStem])
	if err != nil {
		t.Fatalf("derive the fixture inventory: %v", err)
	}
	if inventory == nil {
		t.Fatal("the fixture source text derived no inventory")
	}

	declared := map[string]bool{}
	for _, req := range requirements {
		declared[req.RID] = true
	}
	document := extractionSelftestArtifact(inventory)
	sites, isSites := document[keySites].([]map[string]any)
	if !isSites {
		t.Fatalf("the selftest artifact holds %T sites", document[keySites])
	}
	for _, site := range sites {
		mappedTo, isMapped := site["mapped-to"].(string)
		if !isMapped || declared[mappedTo] {
			continue
		}
		delete(site, "mapped-to")
		site[keyDisposition] = DispositionExcluded
		site["excluded-kind"] = "not-a-requirement"
		site[keyReason] = "the fixture summary does not declare this site"
	}
	artifact, err := marshalSelftestJSON(document)
	if err != nil {
		t.Fatalf("marshal the fixture artifact: %v", err)
	}
	if err := writeSelftestFiles(root, map[string]string{checkFixtureExtractionRel: artifact}); err != nil {
		t.Fatalf("write the fixture artifact: %v", err)
	}
}

// VALIDATES: the public Check entry point reports the SHAPE of a violation -- exit 2, no
// cannot-run diagnostic, and one violation naming the requirement it planted and that
// requirement's level.
// PREVENTS: a partial driver that omits a check or invents a diagnostic.
//
// This test used to assert against the real checkout: that Check answered exactly five
// violations, and that each one matched a hardcoded RFC 9552 id, positionally. Its subject
// is the CHECKER, so making the working tree's conformance state its oracle meant every
// RFC anyone closed broke a test about `internal/le/rfc`'s plumbing, and the repair was
// always to retype the tree's new failure list here. Closing RFC9552-8.2.2-9 on 2026-08-28
// was the last time. The planted fixture asserts the same properties and costs a future
// conformance fix nothing. The real tree keeps the assertions below that survive it.
func TestRFCCheckReportsThePlantedViolation(t *testing.T) {
	root := checkFixtureTree(t, nil)

	report, code := Check(root, nil)
	if code != 1 {
		t.Fatalf("a gated MUST with no test and no annotation answered %d, want 1:\n%s", code, report.Text())
	}
	if report.CannotRun != "" {
		t.Fatalf("the fixture tree could not run: %s", report.CannotRun)
	}
	if len(report.Violations) != 1 {
		t.Fatalf("the fixture reported %d violations, want 1:\n%s", len(report.Violations), report.Text())
	}
	violation := report.Violations[0]
	for _, want := range []string{selftestSummaryRel, selftestRIDSend, "[MUST]", "no test and no annotation"} {
		if !strings.Contains(violation, want) {
			t.Errorf("the violation does not name %q:\n%s", want, violation)
		}
	}
}

// VALIDATES: the same requirement stops being a violation once a tagged test covers both
// polarities, so the driver's verdict follows the evidence rather than the file list.
// PREVENTS: a checker that counts rows and never reads the tags, which would report the
// same number whatever the tests say.
func TestRFCCheckClearsTheViolationWhenBothPolaritiesAreProven(t *testing.T) {
	// A functional carrier rather than a Go one: a Go tag sends the driver to type-check the
	// package that holds it, and a fixture tree is not a Go module.
	root := checkFixtureTree(t, map[string]string{
		"test/plugin/widget.ci": "# RFC requirement: " + selftestRIDSend + " positive\n" +
			"# RFC requirement: " + selftestRIDSend + " negative\n",
	})

	report, code := Check(root, nil)
	if report.CannotRun != "" {
		t.Fatalf("the fixture tree could not run: %s", report.CannotRun)
	}
	if code != 0 || len(report.Violations) != 0 {
		t.Fatalf("a proven requirement answered %d with %d violation(s):\n%s",
			code, len(report.Violations), report.Text())
	}
}

// VALIDATES: Check preserves allocated IDs when citations are corrected, while
// refusing a new misanchored ID and retaining the form and high-water guards.
// PREVENTS: one corrected citation erasing a checklist and turning its existing
// test tags into unknown IDs, or a parser relaxation accepting new bad IDs.
func TestRFCCheckEnforcesPermanentIDAllocation(t *testing.T) {
	const checklist = "# RFC 9999\n\n" + selftestMeta + "\n## Compliance Checklist\n\n"
	const original = "- [ ] [RFC9999-2-1] [MUST] A speaker MUST send the widget (§2)\n"
	const corrected = "- [ ] [RFC9999-2-1] [MUST] A speaker MUST send the widget (§2.1)\n"
	const highWater = "- [ ] [RFC9999-2-3] [SHOULD] A speaker SHOULD count widgets (§2)\n"
	for _, one := range []struct {
		name      string
		baseline  string
		current   string
		violation string
	}{
		{name: "corrected citation", baseline: original, current: corrected},
		{name: "correction already at HEAD", baseline: corrected, current: corrected},
		{
			name: "new matching ID", baseline: original,
			current: corrected + "- [ ] [RFC9999-2-4] [SHOULD] A speaker SHOULD count widgets (§2)\n",
		},
		{
			name: "new mismatched ID", baseline: original,
			current:   corrected + "- [ ] [RFC9999-5.3-1] [SHOULD] A speaker SHOULD count widgets (§2)\n",
			violation: "new id 'RFC9999-5.3-1'",
		},
		{
			name: "new missing citation", baseline: original,
			current:   corrected + "- [ ] [RFC9999-2-4] [SHOULD] A speaker SHOULD count widgets\n",
			violation: "new id 'RFC9999-2-4'",
		},
		{
			name: "malformed section", baseline: original,
			current:   corrected + "- [ ] [RFC9999-2..1-4] [SHOULD] A speaker SHOULD count widgets (§2)\n",
			violation: "malformed requirement id",
		},
		{
			name: "wrong stem", baseline: original,
			current:   corrected + "- [ ] [RFC99990-2-4] [SHOULD] A speaker SHOULD count widgets (§2)\n",
			violation: "RFC99990-2-4",
		},
		{
			name: "zero ordinal", baseline: original,
			current:   corrected + "- [ ] [RFC9999-2-0] [SHOULD] A speaker SHOULD count widgets (§2)\n",
			violation: "ordinal starts at 1",
		},
		{
			name: "duplicate allocated ID", baseline: original,
			current:   corrected + original,
			violation: "duplicate requirement id",
		},
		{
			name: "retired ordinal", baseline: original,
			current:   corrected + "- [ ] [RFC9999-2-2] [SHOULD] A speaker SHOULD count widgets (§2)\n",
			violation: "reuses a retired id",
		},
	} {
		t.Run(one.name, func(t *testing.T) {
			files := fixtureCorpus()
			files[selftestSummaryRel] = checklist + one.baseline + highWater
			// The row quote rule judges every row, so the RFC text carries the SHOULD
			// sentence the high-water and new rows quote.
			files[selftestSourceRel] = checkFixtureSource + "\n    A speaker SHOULD count widgets.\n"
			root := commitFixtureTree(t, files, nil)
			commitFixtureEmptyTip(t, root)
			baseline, baselineCode := Check(root, nil)
			if baseline.CannotRun != "" {
				t.Fatalf("the baseline fixture could not run: %s", baseline.CannotRun)
			}
			// Write the overlay without rendering: malformed cases must reach
			// Check itself rather than fail in the fixture's ledger generator.
			writeFixtureFiles(t, root, map[string]string{
				selftestSummaryRel: checklist + one.current + highWater,
			})
			report, code := Check(root, nil)
			if report.CannotRun != "" {
				t.Fatalf("the fixture tree could not run: %s", report.CannotRun)
			}
			if one.violation != "" {
				if code != 1 || !strings.Contains(strings.Join(report.Violations, "\n"), one.violation) {
					t.Fatalf("want a refusal naming %q, got exit %d:\n%s", one.violation, code, report.Text())
				}
				return
			}
			if code != baselineCode || !slices.Equal(report.Violations, baseline.Violations) {
				t.Fatalf("ID allocation changed the baseline refusals, exit %d:\n%s", code, report.Text())
			}
			assertPermanentIDCoverage(t, root)
			// The fixture signs its baseline, so "invented" is measured against what
			// the baseline already held rather than against zero.
			if report.Signed != baseline.Signed || report.DiscriminationProven != baseline.DiscriminationProven {
				t.Fatalf("a citation correction invented extraction or discrimination evidence:\n%s", report.Text())
			}
		})
	}
}

// assertPermanentIDCoverage reads the population directly because Check returns
// before filling its counters when the independent extraction gate refuses it.
func assertPermanentIDCoverage(t *testing.T, root string) {
	t.Helper()
	collected, err := Collect(root)
	if err != nil {
		t.Fatalf("collect the corrected checklist: %v", err)
	}
	if len(collected.ParseErrors) != 0 {
		t.Fatalf("corrected checklist failed to parse: %v", collected.ParseErrors)
	}
	var gated []string
	for _, req := range collected.Requirements {
		if req.Gated() && collected.Enrolled[req.RFC] {
			gated = append(gated, req.RID)
		}
	}
	if !slices.Equal(gated, []string{selftestRIDSend}) || len(collected.Tags) != 2 {
		t.Fatalf("citation correction lost coverage: gated %v, tags %v", gated, collected.Tags)
	}
	if findings := evaluate(collected.Requirements, collected.Tags, collected.Enrolled); len(findings) != 0 {
		t.Fatalf("retained tags no longer cover the corrected checklist: %v", findingMessages(findings))
	}
}

// VALIDATES: unavailable allocation history cannot classify permanent IDs as
// new, while coverage and structural validation still read the working tree.
func TestRFCCheckIDAllocationUnknownHistory(t *testing.T) {
	const checklist = "# RFC 9999\n\n" + selftestMeta + "\n## Compliance Checklist\n\n"
	const original = "- [ ] [RFC9999-2-1] [MUST] A speaker MUST send the widget (§2)\n"
	const corrected = "- [ ] [RFC9999-2-1] [MUST] A speaker MUST send the widget (§2.1)\n"
	for _, history := range []string{"no git", "unparsable summary", "non-blob summary"} {
		t.Run(history, func(t *testing.T) {
			root := checkFixtureTree(t, fixtureCorpus())
			if history != "no git" {
				gitFixture(t, root, []string{"init", "-q"})
				if history == "unparsable summary" {
					writeFixtureFiles(t, root, map[string]string{
						selftestSummaryRel: checklist + original + original,
					})
				}
				commitFixture(t, root, "allocation history")
				if history == "non-blob summary" {
					head, ok := gitOutput(root, "rev-parse", "HEAD")
					if !ok {
						t.Fatal("cannot resolve the fixture commit")
					}
					// A gitlink is listed at the summary path but has no blob
					// the baseline reader can parse.
					gitFixture(t, root, []string{"update-index", "--add", "--cacheinfo",
						"160000," + strings.TrimSpace(string(head)) + "," + selftestSummaryRel})
					gitFixture(t, root, []string{"-c", "user.email=fixture@example.invalid",
						"-c", "user.name=rfc-fixture", "commit", "-q", "-m", "unreadable summary"})
				}
				commitFixtureEmptyTip(t, root)
			}
			writeFixtureFiles(t, root, map[string]string{selftestSummaryRel: checklist + original})
			baseline, baselineCode := Check(root, nil)
			if baseline.CannotRun != "" {
				t.Fatalf("cannot check the control: %s", baseline.CannotRun)
			}
			writeFixtureFiles(t, root, map[string]string{selftestSummaryRel: checklist + corrected})
			report, code := Check(root, nil)
			if report.CannotRun != "" || code != baselineCode || !slices.Equal(report.Violations, baseline.Violations) {
				t.Fatalf("unknown history accused a corrected ID, exit %d:\n%s", code, report.Text())
			}
			assertPermanentIDCoverage(t, root)

			writeFixtureFiles(t, root, map[string]string{selftestSummaryRel: checklist + corrected +
				"- [ ] [RFC9999-2-0] [SHOULD] A speaker SHOULD count widgets (§2)\n"})
			report, code = Check(root, nil)
			if report.CannotRun != "" || code != 1 ||
				!strings.Contains(strings.Join(report.Violations, "\n"), "ordinal starts at 1") {
				t.Fatalf("unknown history bypassed structural validation, exit %d:\n%s", code, report.Text())
			}
		})
	}
}

// VALIDATES: an empty but readable HEAD still anchors every newly allocated ID.
func TestRFCCheckIDAllocationKnownEmptyHistory(t *testing.T) {
	const checklist = "# RFC 9999\n\n" + selftestMeta + "\n## Compliance Checklist\n\n"
	for _, history := range []string{"empty summary", "absent summary"} {
		t.Run(history, func(t *testing.T) {
			root := checkFixtureTree(t, fixtureCorpus())
			gitFixture(t, root, []string{"init", "-q"})
			body := checklist
			if history == "absent summary" {
				body = fixtureRemoved
			}
			writeFixtureFiles(t, root, map[string]string{selftestSummaryRel: body})
			commitFixture(t, root, "known empty allocation history")
			commitFixtureEmptyTip(t, root)
			writeFixtureFiles(t, root, map[string]string{selftestSummaryRel: checklist +
				"- [ ] [RFC9999-2-1] [MUST] A speaker MUST send the widget (§2.1)\n"})
			report, code := Check(root, nil)
			if report.CannotRun != "" || code != 1 ||
				!strings.Contains(strings.Join(report.Violations, "\n"), "new id 'RFC9999-2-1'") {
				t.Fatalf("known-empty history failed to anchor a new ID, exit %d:\n%s", code, report.Text())
			}
			assertPermanentIDCoverage(t, root)
		})
	}
}

// VALIDATES: one unreadable baseline summary cannot disarm allocation guards
// for a different summary whose history is readable.
func TestRFCCheckIDAllocationScopesUnreadableHistory(t *testing.T) {
	const checklist = "# RFC 9999\n\n" + selftestMeta + "\n## Compliance Checklist\n\n"
	const original = "- [ ] [RFC9999-2-1] [MUST] A speaker MUST send the widget (§2)\n"
	const otherRel = "standards/rfc/short/rfc9998.md"
	const other = "# RFC 9998\n\n" + selftestMeta + "\n## Compliance Checklist\n\n" +
		"- [ ] [RFC9998-2-3] [SHOULD] A speaker SHOULD count widgets (§2)\n"
	root := checkFixtureTree(t, fixtureCorpus())
	gitFixture(t, root, []string{"init", "-q"})
	writeFixtureFiles(t, root, map[string]string{
		selftestSummaryRel: checklist + original + original,
		otherRel:           other,
	})
	commitFixture(t, root, "partially unreadable allocation history")
	commitFixtureEmptyTip(t, root)
	writeFixtureFiles(t, root, map[string]string{
		selftestSummaryRel: checklist + strings.Replace(original, "(§2)", "(§2.1)", 1),
		otherRel: other +
			"- [ ] [RFC9998-5-1] [SHOULD] A speaker SHOULD count widgets (§2)\n" +
			"- [ ] [RFC9998-2-2] [SHOULD] A speaker SHOULD count widgets (§2)\n",
	})
	report, code := Check(root, nil)
	violations := strings.Join(report.Violations, "\n")
	if report.CannotRun != "" || code != 1 ||
		!strings.Contains(violations, "new id 'RFC9998-5-1'") ||
		!strings.Contains(violations, "RFC9998-2-2 reuses a retired id") ||
		strings.Contains(violations, "new id 'RFC9999-2-1'") {
		t.Fatalf("unreadable history escaped its summary, exit %d:\n%s", code, report.Text())
	}
}

// VALIDATES: preserving an allocated ID through a citation correction does not
// permit removing another obligation from the same enrolled summary.
func TestRFCCheckCitationCorrectionPreservesRetirementGuard(t *testing.T) {
	const checklist = "# RFC 9999\n\n" + selftestMeta + "\n## Compliance Checklist\n\n"
	const original = "- [ ] [RFC9999-2-1] [MUST] A speaker MUST send the widget (§2)\n"
	files := fixtureCorpus()
	files[selftestSummaryRel] = checklist + original +
		"- [ ] [RFC9999-2-3] [SHOULD] A speaker SHOULD count widgets (§2)\n"
	root := commitFixtureTree(t, files, nil)
	commitFixtureEmptyTip(t, root)
	writeFixtureFiles(t, root, map[string]string{
		selftestSummaryRel: checklist + strings.Replace(original, "(§2)", "(§2.1)", 1),
	})
	report, code := Check(root, nil)
	violations := strings.Join(report.Violations, "\n")
	if report.CannotRun != "" || code != 1 ||
		!strings.Contains(violations, "RFC9999-2-3 was in standards/rfc/short/rfc9999.md at HEAD^ and is now gone") ||
		strings.Contains(violations, "new id 'RFC9999-2-1'") {
		t.Fatalf("citation correction lost the retirement guard, exit %d:\n%s", code, report.Text())
	}
	assertPermanentIDCoverage(t, root)
}

// retireFixtureChecklist is an enrolled summary holding a gated row and an
// advisory row that the retirement tests below delete.
const retireFixtureChecklist = "# RFC 9999\n\n" + selftestMeta + "\n## Compliance Checklist\n\n" +
	"- [ ] [RFC9999-2-1] [MUST] A speaker MUST send the widget (§2)\n"

const retireFixtureRow = "- [ ] [RFC9999-2-3] [SHOULD] A speaker SHOULD count widgets (§2)\n"

var retireFixtureRecord = filepath.ToSlash(filepath.Join(correctionRel, "rfc9999.md"))

// VALIDATES: AC-5 refuse, D-2 -- deleting an enrolled id with no retirement
// paragraph is refused, and so is deleting it under a paragraph that does not
// retire it: one naming a neighbor, a level correction, or one that records
// no section read.
// PREVENTS: the retirement route becoming the cheap silent delete that
// checkRetiredRequirements exists to stop.
func TestCheckRefusesRetiredRowWithoutCorrection(t *testing.T) {
	for _, one := range []struct {
		name   string
		record string
	}{
		{"no record", ""},
		{"a neighbor", "Retired 2026-09-26: `RFC9999-2-2` read §2 and §3.\n"},
		{"a level correction", "Correction 2026-09-26: `RFC9999-2-3` read §2: \"A speaker MUST send the widget\".\n"},
		{"no section read", "Retired 2026-09-26: `RFC9999-2-3` states nothing the RFC carries.\n"},
	} {
		t.Run(one.name, func(t *testing.T) {
			files := fixtureCorpus()
			files[selftestSummaryRel] = retireFixtureChecklist + retireFixtureRow
			root := commitFixtureTree(t, files, nil)
			commitFixtureEmptyTip(t, root)
			working := map[string]string{selftestSummaryRel: retireFixtureChecklist}
			if one.record != "" {
				working[retireFixtureRecord] = one.record
			}
			writeFixtureFiles(t, root, working)
			report, code := Check(root, nil)
			violations := strings.Join(report.Violations, "\n")
			if report.CannotRun != "" || code != 1 ||
				!strings.Contains(violations, "RFC9999-2-3 was in standards/rfc/short/rfc9999.md at HEAD^ and is now gone") ||
				!strings.Contains(violations, "Retired <YYYY-MM-DD>:") {
				t.Fatalf("the unretired delete was not refused with the retirement route named, exit %d:\n%s",
					code, report.Text())
			}
		})
	}
}

// VALIDATES: AC-5 accept, D-2 -- deleting an enrolled id is accepted when
// standards/rfc/corrections/<stem>.md carries a dated retirement paragraph naming it.
func TestCheckAcceptsRetiredRowWithCorrection(t *testing.T) {
	files := fixtureCorpus()
	files[selftestSummaryRel] = retireFixtureChecklist + retireFixtureRow
	root := commitFixtureTree(t, files, nil)
	commitFixtureEmptyTip(t, root)
	writeFixtureFiles(t, root, map[string]string{
		selftestSummaryRel:  retireFixtureChecklist,
		retireFixtureRecord: retirementParagraph,
	})
	report, code := Check(root, nil)
	if report.CannotRun != "" || code != 0 || strings.Contains(strings.Join(report.Violations, "\n"), "RFC9999-2-3") {
		t.Fatalf("the recorded retirement was refused, exit %d:\n%s", code, report.Text())
	}
}

// VALIDATES: AC-5 reuse, D-2 -- a retired id is never allocated again: not in
// a later commit, and not by keeping the row in the commit that retires it.
// PREVENTS: the high-water hole. The allocation mark is derived from the ids
// HEAD^ holds, so retiring the highest ordinal of a section lowers the mark
// and the next commit could take that id back, re-pointing every test and
// record that ever named it at a different obligation.
func TestCheckRefusesRetiredIDReuse(t *testing.T) {
	t.Run("a later commit", func(t *testing.T) {
		files := fixtureCorpus()
		files[selftestSummaryRel] = retireFixtureChecklist + retireFixtureRow
		root := commitFixtureTree(t, files, nil)
		writeFixtureFiles(t, root, map[string]string{
			selftestSummaryRel:  retireFixtureChecklist,
			retireFixtureRecord: retirementParagraph,
		})
		commitFixture(t, root, "retire RFC9999-2-3")
		commitFixtureEmptyTip(t, root)
		writeFixtureFiles(t, root, map[string]string{
			selftestSummaryRel: retireFixtureChecklist + retireFixtureRow,
		})
		report, code := Check(root, nil)
		if report.CannotRun != "" || code != 1 ||
			!strings.Contains(strings.Join(report.Violations, "\n"), "RFC9999-2-3 reuses a retired id") {
			t.Fatalf("the retired id was allocated again, exit %d:\n%s", code, report.Text())
		}
	})
	t.Run("the retiring commit", func(t *testing.T) {
		files := fixtureCorpus()
		files[selftestSummaryRel] = retireFixtureChecklist + retireFixtureRow
		root := commitFixtureTree(t, files, nil)
		commitFixtureEmptyTip(t, root)
		writeFixtureFiles(t, root, map[string]string{retireFixtureRecord: retirementParagraph})
		report, code := Check(root, nil)
		if report.CannotRun != "" || code != 1 ||
			!strings.Contains(strings.Join(report.Violations, "\n"), "RFC9999-2-3 reuses a retired id") {
			t.Fatalf("a row kept its id after the record retired it, exit %d:\n%s", code, report.Text())
		}
	})
}

func TestRFCCheckReportsUnknownRequirementInCommandTests(t *testing.T) {
	const path = "cmd/widget/widget_test.go"
	const requirement = "RFC9999-99-1"
	files := fixtureCorpus()
	files["go.mod"] = "module example.com/widget\n\ngo 1.27.0\n"
	files[path] = "package widget\n\nimport \"testing\"\n\n" +
		"// RFC requirement: " + requirement + " positive -- the command rejects invalid input.\n" +
		"func TestReject(t *testing.T) { t.Fatal(\"invalid input\") }\n"
	report, code := Check(checkFixtureTree(t, files), nil)
	if report.CannotRun != "" {
		t.Fatalf("cannot check command fixture: %s", report.CannotRun)
	}
	if code != 1 {
		t.Fatalf("unknown command-test requirement answered %d, want 1:\n%s", code, report.Text())
	}
	for _, violation := range report.Violations {
		if strings.Contains(violation, path) && strings.Contains(violation, requirement) {
			return
		}
	}
	t.Fatalf("unknown command-test requirement was not reported:\n%s", report.Text())
}

// VALIDATES: a test tag naming a requirement listed under
// standards/<publisher>/short/ is no unknown id, and the report names it as not
// judged; an id no publisher lists stays refused in the same tree.
// PREVENTS: a contract's own test tag reading as a mistyped RFC id, and that
// tag passing with nothing in the report to say no row of it was judged.
func TestRFCCheckNamesThePublisherTagsItDoesNotJudge(t *testing.T) {
	const path = "cmd/widget/widget_test.go"
	const listed = "WIDGET-LAYOUT-Header-1"
	const mistyped = "WIDGET-LAYOUT-Header-2"
	files := fixtureCorpus()
	files["go.mod"] = "module example.com/widget\n\ngo 1.27.0\n"
	files["standards/widget/short/widget-layout.md"] = strings.NewReplacer(
		FixtureRequirement, listed, FixtureStem, "widget-layout").Replace(fixtureSummary)
	files[path] = "package widget\n\nimport \"testing\"\n\n" +
		"// RFC requirement: " + listed + " positive -- the header is read.\n" +
		"// RFC requirement: " + mistyped + " positive -- no summary lists this id.\n" +
		"func TestHeader(t *testing.T) { t.Fatal(\"no header\") }\n"
	report, code := Check(checkFixtureTree(t, files), nil)
	if report.CannotRun != "" {
		t.Fatalf("cannot check the publisher fixture: %s", report.CannotRun)
	}
	if code != 1 {
		t.Fatalf("a mistyped publisher id answered %d, want 1:\n%s", code, report.Text())
	}
	violations := strings.Join(report.Violations, "\n")
	if !strings.Contains(violations, "unknown RFC requirement: "+mistyped) {
		t.Errorf("the id no publisher lists was not refused:\n%s", violations)
	}
	if strings.Contains(violations, listed) {
		t.Errorf("the id standards/widget/short/ lists was refused:\n%s", violations)
	}
	if !slices.Equal(report.PublisherTags, []string{listed}) {
		t.Errorf("not judged = %v, want %v", report.PublisherTags, []string{listed})
	}
	if !strings.Contains(report.Text(), "not judged: 1 tagged requirement(s)") {
		t.Errorf("the report does not say the tag was not judged:\n%s", report.Text())
	}
}

// VALIDATES: AC-1 -- an armed drain schedule reds `./le rfc check` at its public entry
// point, and the one violation it answers names the floor, the rate, the start date, the
// enrolled cap, the credited total and the remaining backlog.
// PREVENTS: a schedule that computes a floor and never compares it. The rate ships at 0
// (owner decision D5), so every other test in this package runs against an inert budget,
// and nothing anywhere showed that a non-zero rate can fail a tree.
//
// The armed budget is planted BESIDE the inert one checkFixtureTree writes, never in place
// of it: re-pointing the shared fixture would arm the schedule under every other check
// test. The tagged carrier clears the planted requirement violation, so the drain floor is
// the only thing left that can red this tree, and "exactly one violation" is then an
// assertion about the drain floor rather than about a count.
//
// Since 02b164de51 every enrolled RFC owes a sign-off, and the floor is capped at the
// enrolled count, so a tree under its floor always holds an unsigned enrolled RFC too.
// The drain violation therefore never stands alone: the tree answers exactly two, the
// enrolment violation for rfc9999 and the drain floor.
func TestRFCCheckReportsTheDrainFloorViolation(t *testing.T) {
	// Check reads the wall clock, so the start date is old enough that the verdict cannot
	// depend on the day the test runs: at rate 1 the floor is min(1, ceil(1 x months)),
	// which is 1 from 2020-02-01 onward. The fixture carries no sign-off, so the credited
	// total is 0 and the tree owes one walk it has not done.
	root := checkFixtureTree(t, map[string]string{
		"standards/rfc/drain-budget.txt": "start 2020-01-01\nrate 1\n",
		"test/plugin/widget.ci": "# RFC requirement: " + selftestRIDSend + " positive\n" +
			"# RFC requirement: " + selftestRIDSend + " negative\n",
	})
	if err := os.Remove(filepath.Join(root, filepath.FromSlash(checkFixtureExtractionRel))); err != nil {
		t.Fatalf("remove the fixture sign-off: %v", err)
	}
	if _, err := IndexUpdate(root); err != nil {
		t.Fatalf("rewrite the fixture ledger pages: %v", err)
	}

	report, code := Check(root, nil)
	if report.CannotRun != "" {
		t.Fatalf("the fixture tree could not run: %s", report.CannotRun)
	}
	if code != 1 {
		t.Fatalf("an under-quota tree answered %d, want 1:\n%s", code, report.Text())
	}
	if len(report.Violations) != 2 {
		t.Fatalf("the fixture reported %d violation(s), want the enrolment and the drain floor:\n%s",
			len(report.Violations), report.Text())
	}
	if !strings.Contains(report.Violations[0]+report.Violations[1], "rfc9999 is enrolled with no valid extraction sign-off") {
		t.Errorf("the unsigned enrolled RFC was not reported:\n%s", report.Text())
	}
	violation := report.Violations[0]
	if !strings.HasPrefix(violation, "standards/rfc/drain-budget.txt") {
		violation = report.Violations[1]
	}
	for _, want := range []string{
		"standards/rfc/drain-budget.txt",
		"requires 1 extraction sign-off(s) by now",
		"rate 1.0/calendar month",
		"since 2020-01-01",
		"capped at the 1 enrolled RFC(s)",
		"and there are 0 (rfc2119 0, prose 0, manual-walk 0",
		"leaving 1 unsigned",
		"./le rfc extraction create stem <stem>",
	} {
		if !strings.Contains(violation, want) {
			t.Errorf("the drain violation does not name %q:\n%s", want, violation)
		}
	}
}

// VALIDATES: Check runs end to end over the real checkout and answers about it, whatever
// the tree's conformance state is.
// PREVENTS: a driver that only works on a fixture: the real corpus is two orders of
// magnitude larger, and a parser that refuses one of its summaries would show up here as a
// cannot-run rather than as a verdict.
//
// It asserts nothing about HOW MANY requirements are unproven, because that number is what
// the rest of the repository is meant to change.
//
// It runs beside TestRFCTreeOverRealCorpus once every sequential test is done: each loads
// the whole corpus through its own entry point, and neither writes.
func TestRFCCheckRunsOverTheRealCheckout(t *testing.T) {
	t.Parallel()
	root, err := lepath.Root()
	if err != nil {
		t.Fatalf("resolve checkout: %v", err)
	}

	report, code := Check(root, nil)
	if report.CannotRun != "" {
		t.Fatalf("the real tree could not run: %s", report.CannotRun)
	}
	if code != 0 && code != 1 {
		t.Fatalf("the real tree answered %d, want 0 or 1:\n%s", code, report.Text())
	}
	if (code == 1) != (len(report.Violations) > 0) {
		t.Fatalf("exit code %d disagrees with %d violation(s)", code, len(report.Violations))
	}
	for _, violation := range report.Violations {
		if strings.TrimSpace(violation) == "" {
			t.Error("a violation carries no diagnostic")
		}
	}
	if code != 0 {
		// The summary counts are populated only on the clean path, so a tree with an open
		// violation has nothing more to assert than the diagnostics above.
		return
	}
	if report.Enrolled == 0 || report.Gated == 0 || report.Tags == 0 {
		t.Fatalf("a clean real tree reported %d enrolled RFC(s), %d gated requirement(s) and %d tag(s)",
			report.Enrolled, report.Gated, report.Tags)
	}
}

// VALIDATES: `ze-rfc-check` is a claimed read-only action reached as `le rfc check`.
// PREVENTS: A gate claim with no action, or a check incorrectly marked as writing.
func TestRFCCheckActionIsClaimedReadOnly(t *testing.T) {
	for _, action := range Actions().Actions {
		if action.Verb != "check" {
			continue
		}
		if action.Writes {
			t.Error("the check action is marked as writing")
		}
		return
	}
	t.Error("check is not claimed by the rfc action table")
}

// VALIDATES: HEAD's functional Gating slice is resolved from Go constants.
// PREVENTS: A baseline reader that silently falls back because it cannot parse the real source shape.
func TestFunctionalSuitesFromGoResolvesTheGatingConstants(t *testing.T) {
	source := `package functional
const (
	suiteParse = "parse"
	suiteUi = "ui"
)
var Gating = []string{suiteParse, suiteUi}
`
	suites, err := functionalSuitesFromGo(source, "HEAD:internal/le/test/functional/suites.go")
	if err != nil {
		t.Fatalf("parsing the suite source: %v", err)
	}
	if strings.Join(suites, ",") != "parse,ui" {
		t.Fatalf("the parsed Gating list is %v", suites)
	}
}

// signedExtractionFixture answers what evaluateExtractions returned over the smallest
// checkout it will sign off: the selftest summary, the source text its requirements were
// extracted from, and the artifact the selftest writer derives from that source.
//
// The map comes from the producer rather than being typed here, because the property
// under test is what the sign-off evaluator itself counts as "signed". When skeleton is
// true every site carries a null disposition, which is the state
// `./le rfc extraction create` writes and the state R-1 predicts a session will generate
// in bulk. The evaluator refuses it, so the stem is absent from the map.
func signedExtractionFixture(t *testing.T, skeleton bool) map[string]Extraction {
	t.Helper()

	root := t.TempDir()
	if err := writeSelftestFiles(root, map[string]string{
		selftestSummaryRel:               selftestSummary,
		"standards/rfc/full/rfc9999.txt": selftestRFCSource,
	}); err != nil {
		t.Fatalf("fixture files: %v", err)
	}
	requirements, err := ParseSummaryText(selftestSummary, selftestStem, selftestSummaryRel, registerByNumber(selftestStem))
	if err != nil {
		t.Fatalf("parse the fixture summary: %v", err)
	}
	inventory, err := NewDeriver(root).Inventory(selftestStem, gatedCounts(requirements)[selftestStem])
	if err != nil {
		t.Fatalf("derive the fixture inventory: %v", err)
	}
	if inventory == nil {
		t.Fatal("the fixture source text derived no inventory")
	}

	document := extractionSelftestArtifact(inventory)
	if skeleton {
		sites, isSites := document[keySites].([]map[string]any)
		if !isSites {
			t.Fatalf("the selftest artifact holds %T sites", document[keySites])
		}
		for _, site := range sites {
			delete(site, "mapped-to")
			delete(site, "excluded-kind")
			delete(site, keyReason)
			site[keyDisposition] = nil
		}
	}
	body, err := marshalSelftestJSON(document)
	if err != nil {
		t.Fatalf("marshal the fixture artifact: %v", err)
	}
	if err := writeSelftestFiles(root, map[string]string{"standards/rfc/extraction/rfc9999.json": body}); err != nil {
		t.Fatalf("write the fixture artifact: %v", err)
	}

	signed, _, err := evaluateExtractions(NewDeriver(root), requirements)
	if err != nil {
		t.Fatalf("evaluate the fixture artifact: %v", err)
	}
	return signed
}

// VALIDATES: evaluateExtractions holds the artifact the selftest writer derives in its
// signed set, and holds no stem whose artifact is an unclassified skeleton, whether the
// skeleton is the writer's own document with every disposition nulled or one typed as
// JSON. These are the halves of the retired support sign-off tests that judged the
// evaluator rather than the retired Status cell.
// PREVENTS: risk R-1, a session generating skeletons in bulk to show progress.
// StemFiguresOf counts a stem walked exactly when evaluateExtractions holds it, so a
// skeleton the evaluator accepted would publish a Proof figure over a requirement list
// nobody bounded against the RFC's text, where the page must say "not walked".
func TestEvaluateExtractionsSignsOnlyAClassifiedArtifact(t *testing.T) {
	t.Run("the writer's artifact is signed", func(t *testing.T) {
		if _, held := signedExtractionFixture(t, false)[selftestStem]; !held {
			t.Fatal("the artifact the selftest writer derives earned no sign-off from evaluateExtractions")
		}
	})
	t.Run("the generated skeleton is not signed", func(t *testing.T) {
		if _, held := signedExtractionFixture(t, true)[selftestStem]; held {
			t.Fatal("a skeleton artifact earned a sign-off from evaluateExtractions")
		}
	})
	t.Run("a typed skeleton is not signed", func(t *testing.T) {
		tree := fixtureTree(t, map[string]string{
			"standards/rfc/full/rfc9999.txt": derivedFixture,
			"standards/rfc/extraction/rfc9999.json": `{"schema-version": 1, "stem": "rfc9999",
 "register": "rfc2119", "source-path": "standards/rfc/full/rfc9999.txt",
 "source-sha": "` + RequirementSHA(derivedFixture) + `",
 "signed-off": "", "reviewer": "",
 "sections": [{"id": "front", "sites": 0, "disposition": null},
              {"id": "1", "sites": 0, "disposition": null},
              {"id": "2", "sites": 1, "disposition": null}],
 "sites": [{"id": "2:1", "quote": "A speaker MUST send the widget.", "disposition": null}]}`,
		})

		signed, extractionErrors, err := evaluateExtractions(NewDeriver(tree), nil)
		if err != nil {
			t.Fatalf("evaluate the fixture sign-off: %v", err)
		}
		if len(extractionErrors) == 0 {
			t.Error("the skeleton produced no extraction violation")
		}
		if _, held := signed[selftestStem]; held {
			t.Fatal("a typed skeleton artifact earned a sign-off from evaluateExtractions")
		}
	})
}

// VALIDATES: the public page renders every declared row exactly once, in the section of
// the aggregate it declares, and renders no row nobody declared. Read over the real
// corpus and the page `./le rfc update` writes from it.
// METHOD: compare row identities (name and Area, the cells a summary declares) and
// sections with the rendered page; the derived proof cells after them are not identity.
func TestEveryPublicRowRendersOnceInItsSection(t *testing.T) {
	files, metas, root := ledgerFixture(t)
	profiles, profileProblems, err := LoadProfiles(root)
	if err != nil {
		t.Fatalf("read the profiles: %v", err)
	}
	if len(profileProblems) > 0 {
		t.Fatalf("the corpus holds unparsable profiles: %v", profileProblems)
	}
	if problems := publicRowPlacementProblems(metas, profiles.Aggregates, files[statusRel]); len(problems) != 0 {
		t.Fatalf("public row accounting: %v", problems)
	}
}

// publicRowHeaders is the header line each table shape renders, so a section whose
// table carries the other shape's header is refused rather than skipped.
var publicRowHeaders = map[Shape]string{
	ShapeWide:  "| RFC | Area | Proof | Evidence | Unmet |",
	ShapeBrief: "| Standard | Area | Proof | Unmet |",
}

// publicRowPlacementProblems checks identities before counting: an omitted row cannot be
// hidden by duplicating another. A row's identity is the prefix `| name | area | `,
// which the summary declares; everything after it is derived proof.
func publicRowPlacementProblems(metas map[string]Meta, aggregates map[string]Aggregate, page string) []string {
	var problems []string
	expected := map[string]string{}
	for stem := range metas {
		meta := metas[stem]
		if !meta.HasRow() {
			continue
		}
		prefix := "| " + publicRowName(stem, &meta) + " | " + meta.Area + " | "
		if _, held := expected[prefix]; held {
			problems = append(problems, "duplicate declared identity: "+stem)
		}
		expected[prefix] = meta.Aggregate
	}
	if len(expected) == 0 {
		return append(problems, "no summary declares a public row, so nothing was checked")
	}
	sections := map[string]string{}
	for name, aggregate := range aggregates {
		sections["## "+aggregate.Heading] = name
	}
	seen := map[string]int{}
	section := ""
	for line := range strings.SplitSeq(page, "\n") {
		if strings.HasPrefix(line, "## ") {
			section = sections[line]
			continue
		}
		if !strings.HasPrefix(line, "| ") {
			continue
		}
		if line == publicRowHeaders[aggregates[section].Shape] {
			continue
		}
		if strings.HasPrefix(line, "| RFC |") || strings.HasPrefix(line, "| Standard |") {
			problems = append(problems, "header does not match the section's table shape: "+line)
			continue
		}
		matched := false
		for prefix, wantSection := range expected {
			if !strings.HasPrefix(line, prefix) {
				continue
			}
			matched = true
			seen[prefix]++
			if section != wantSection {
				problems = append(problems, "wrong section: "+prefix)
			}
		}
		if !matched {
			problems = append(problems, "undeclared row: "+line)
		}
	}
	for prefix := range expected {
		if seen[prefix] != 1 {
			problems = append(problems, "row missing or duplicated: "+prefix)
		}
	}
	return problems
}

// TestPublicRowPlacementFixtures plants each way a rendered population can be broken:
// an omission, a duplication, a balanced substitution (one row dropped, another stated
// twice, so the total is unchanged) and a row under the wrong section, which a
// total-only oracle would miss.
func TestPublicRowPlacementFixtures(t *testing.T) {
	metas := map[string]Meta{
		"rfc1000":      {Aggregate: "bgp-core", Row: true, Area: "Widgets"},
		"rfc1001":      {Aggregate: "bgp-core", Row: true, Area: "Gadgets"},
		"rfc1002":      {Aggregate: "bgp-core", Row: true, Area: "Sprockets"},
		"draft-widget": {Aggregate: "drafts", Row: true, Area: "Draft widgets"},
		"rfc1005":      {Aggregate: "bgp-core", Area: "Unrowed"},
	}
	aggregates := map[string]Aggregate{
		"bgp-core": {Name: "bgp-core", Heading: "BGP core", Shape: ShapeWide},
		"drafts":   {Name: "drafts", Heading: "Drafts", Shape: ShapeBrief},
	}
	figures := map[string]StemFigures{
		"rfc1000":      {Stem: "rfc1000", Walked: true, Mandatory: Figure{Proven: 1, Total: 2}},
		"rfc1001":      {Stem: "rfc1001"},
		"rfc1002":      {Stem: "rfc1002", Walked: true},
		"draft-widget": {Stem: "draft-widget"},
	}
	page, err := renderStatusPage(metas, aggregates, graph.Build(nil), figures)
	if err != nil {
		t.Fatal(err)
	}
	if problems := publicRowPlacementProblems(metas, aggregates, page); len(problems) != 0 {
		t.Fatalf("valid fixture: %v", problems)
	}
	rfc1000, rfc1001 := metas["rfc1000"], metas["rfc1001"]
	var rows []string
	for line := range strings.SplitSeq(page, "\n") {
		if strings.HasPrefix(line, "| "+publicRowName("rfc1000", &rfc1000)+" |") {
			rows = append(rows, line)
		}
		if strings.HasPrefix(line, "| "+publicRowName("rfc1001", &rfc1001)+" |") {
			rows = append(rows, line)
		}
	}
	if len(rows) != 2 {
		t.Fatalf("fixture needs two distinct rendered RFC rows, got %v", rows)
	}
	// Each broken page names the problem kind that must catch it, so a subtest cannot
	// pass on an adjacent problem: the wrong-section page also carries a header no
	// declared section owns, and that alone must not satisfy it.
	for name, broken := range map[string]struct{ page, problem string }{
		"omission":              {strings.Replace(page, rows[0]+"\n", "", 1), "row missing or duplicated: "},
		"duplication":           {page + rows[0] + "\n", "row missing or duplicated: "},
		"balanced substitution": {strings.Replace(page, rows[0], rows[1], 1), "row missing or duplicated: "},
		"wrong section": {strings.Replace(page, "## "+aggregates["bgp-core"].Heading, "## Unknown", 1),
			"wrong section: "},
	} {
		t.Run(name, func(t *testing.T) {
			problems := publicRowPlacementProblems(metas, aggregates, broken.page)
			if !slices.ContainsFunc(problems, func(problem string) bool {
				return strings.HasPrefix(problem, broken.problem)
			}) {
				t.Fatalf("broken rendered population accepted without a %q problem: %v", broken.problem, problems)
			}
		})
	}
}

// VALIDATES: AC-4 -- every summary renders at most one row, and a row naming an
// aggregate no profile declares is refused rather than dropped.
// PREVENTS: the duplicate-key defect the authored page could hold and its parser hid. A
// stem stated twice kept only its LAST row, so a support promise could sit in public with
// no check in this package able to see it.
func TestOneSummaryRendersExactlyOneStatusRow(t *testing.T) {
	root, err := lepath.Root()
	if err != nil {
		t.Fatalf("resolve checkout: %v", err)
	}
	profiles, profileProblems, err := LoadProfiles(root)
	if err != nil {
		t.Fatalf("read the profiles: %v", err)
	}
	if len(profileProblems) > 0 {
		t.Fatalf("the corpus holds unparsable profiles: %v", profileProblems)
	}
	metas, metaProblems, err := summaryMetas(root, nil, profiles)
	if err != nil {
		t.Fatalf("read the summaries: %v", err)
	}
	if len(metaProblems) > 0 {
		t.Fatalf("the corpus holds %d unparsable Meta table(s): %v", len(metaProblems), metaProblems)
	}
	placed, err := placeRows(metas, profiles.Aggregates, graph.Build(nil))
	if err != nil {
		t.Fatalf("place the rows: %v", err)
	}
	rows := 0
	for _, section := range placed {
		for range section {
			rows++
		}
	}

	// The wrong row a summary CAN still write is one under an aggregate no
	// profile declares. It has no heading to render under, and dropping it
	// would take a public claim off the page in silence. Asserting "no stem
	// appears twice" over the real corpus proves nothing: placeRows appends
	// each stem once under its single aggregate, so that loop cannot fail
	// whatever the corpus says.
	stray := map[string]Meta{
		"rfc1000": {Enrolment: enrolmentEnrolled, Implementation: implementationZe, EnrolmentReason: "gated",
			Aggregate: "no-such-aggregate", Row: true, Area: "a"},
	}
	if _, err := placeRows(stray, profiles.Aggregates, graph.Build(nil)); err == nil {
		t.Error("a row under an undeclared aggregate was placed, so it would render under no heading")
	} else if !strings.Contains(err.Error(), "standards/rfc/profiles/no-such-aggregate.md") {
		t.Errorf("the refusal does not name the missing profile: %v", err)
	}
	declared := 0
	for _, meta := range metas {
		if meta.HasRow() {
			declared++
		}
	}
	if rows != declared {
		t.Errorf("%d summaries declare a row and %d were placed", declared, rows)
	}
}

// VALIDATES: AC-10 -- a clean tree publishes the three discrimination figures, in the
// report envelope and on the summary line, and each one counts what its name says.
// PREVENTS: a line that prints three constants. The fixture carries one proof record and
// one escape, so a counter that ignored the route would report 2 proven or 0 escaped.
func TestCheckReportCarriesDiscriminationCounters(t *testing.T) {
	// A functional carrier rather than a Go one for the TAGS: a Go tag sends the
	// driver to type-check the package that holds it, and a fixture tree is not a
	// Go module. The producer is a plain Go file carrying no tag, which the driver
	// never type-checks.
	// The negative tag CLAIMS what the escape's producer file declares. An escape
	// is tied to its claim by that name, so a claim naming nothing in the file it
	// points at would escape every tag equally (R-9).
	files := map[string]string{
		selftestCIPath: "# RFC requirement: " + selftestRIDSend + " positive\n" +
			"# RFC requirement: " + selftestRIDSend +
			" negative -- a widget outside the Widgets table is dropped\n" +
			selftestCIDirective + "\n",
		selftestProducerPath: selftestProducerSource,
		selftestTablePath:    selftestTableSource,
		selftestCITablePath:  selftestCITableSource,
	}
	// One proof and one escape over the one requirement this fixture declares, so
	// the two figures cannot be read off a single row.
	proof := sealFixture(t, files, &DiscriminationRecord{
		RID: selftestRIDSend, Polarity: PolarityPositive,
		Unit: selftestCIPath, Route: RouteMutant, Citation: selftestCIDirective,
		Producer: selftestProducerUnit, Break: selftestBreak,
	})
	escape := sealFixture(t, files, &DiscriminationRecord{
		RID: selftestRIDSend, Polarity: PolarityNegative,
		Unit: selftestCIPath, Route: RouteNoBreak,
		Reason: escapeDeclaration, Producer: selftestCITablePath,
	})
	putDiscrimination(t, files, proof, escape)
	root := checkFixtureTree(t, files)

	report, code := Check(root, nil)
	if report.CannotRun != "" {
		t.Fatalf("the fixture tree could not run: %s", report.CannotRun)
	}
	if code != 0 || len(report.Violations) != 0 {
		t.Fatalf("a proven fixture answered %d with %d violation(s):\n%s",
			code, len(report.Violations), report.Text())
	}
	if report.DiscriminationProven != 1 {
		t.Errorf("proven is %d, want the 1 mutant record the fixture carries", report.DiscriminationProven)
	}
	if report.DiscriminationProvenMutant != 1 {
		t.Errorf("proven-mutant is %d, want 1", report.DiscriminationProvenMutant)
	}
	if report.DiscriminationProvenRevert != 0 {
		t.Errorf("proven-revert is %d, want 0", report.DiscriminationProvenRevert)
	}
	if report.DiscriminationEscaped != 1 {
		t.Errorf("escaped is %d, want the 1 no-break record the fixture carries", report.DiscriminationEscaped)
	}
	if report.DiscriminationOwed != 0 {
		t.Errorf("owed is %d, want 0: a fixture tree has no HEAD, and a baseline that cannot be read accuses nobody", report.DiscriminationOwed)
	}
	if line := "discrimination: 1 proven (1 mutant, 0 revert), 0 owed, 1 escaped"; !strings.Contains(report.Text(), line) {
		t.Errorf("the summary omits %q:\n%s", line, report.Text())
	}
}

// VALIDATES: a record naming a requirement no summary declares reds the public gate, and
// the violation names the record and the file it was read from.
// PREVENTS: an artifact that is loaded, counted as proven, and never judged.
func TestCheckRefusesADiscriminationRecordForAnUndeclaredRequirement(t *testing.T) {
	files := map[string]string{
		selftestCIPath: "# RFC requirement: " + selftestRIDSend + " positive\n" +
			"# RFC requirement: " + selftestRIDSend + " negative\n" +
			selftestCIDirective + "\n",
		selftestProducerPath: selftestProducerSource,
	}
	// Sealed against the requirement the fixture DOES declare, then re-pointed:
	// a record for an id nothing declares has no tag to take a claim
	// fingerprint from, so the minter refuses it before the ratchet can. What is
	// under test here is the ratchet's own refusal, reached with fingerprints
	// that are otherwise sound.
	undeclared := sealFixture(t, files, &DiscriminationRecord{
		RID: selftestRIDSend, Polarity: PolarityPositive,
		Unit: selftestCIPath, Route: RouteMutant, Citation: selftestCIDirective,
		Producer: selftestProducerUnit, Break: selftestBreak,
	})
	undeclared.RID = "RFC9999-9-9"
	putDiscrimination(t, files, undeclared)
	root := checkFixtureTree(t, files)

	report, code := Check(root, nil)
	if report.CannotRun != "" {
		t.Fatalf("the fixture tree could not run: %s", report.CannotRun)
	}
	if code != 1 || len(report.Violations) != 1 {
		t.Fatalf("an undeclared requirement answered %d with %d violation(s):\n%s",
			code, len(report.Violations), report.Text())
	}
	if !strings.Contains(report.Violations[0], "RFC9999-9-9") ||
		!strings.Contains(report.Violations[0], discriminationRecordRel(selftestStem, "RFC9999-9-9")) {
		t.Errorf("the violation names neither the record nor its file: %q", report.Violations[0])
	}
}

// VALIDATES: AC-1 -- a record whose stored break no longer reddens its tagged unit reds
// the public gate with exit 2, and the violation names the requirement, the polarity, the
// tagged unit key, the mutated text and the producer function.
// METHOD: one record recorded against the fixture's tagged unit, then that unit's behavior
// rewritten under it: a proof belongs to the test, so the test changing is what stales it
// (ai/META-DECISIONS.md, "Test changes"). The proven count is checked to stay at zero, so
// the figure a reader trusts
// cannot be derived from a claim the gate refused.
// PREVENTS: the hole Phase 1 left standing -- a record that passes the schema and the
// corpus check counted as proven, so a hand-written record publishes a red nobody observed
// (ai/rules/principles.md).
func TestCheckDiscriminationRatchetReportsBrokenProof(t *testing.T) {
	files := map[string]string{
		selftestCIPath: "# RFC requirement: " + selftestRIDSend + " positive\n" +
			"# RFC requirement: " + selftestRIDSend + " negative\n" +
			selftestCIDirective + "\n",
		selftestProducerPath: selftestProducerSource,
	}
	proof := sealFixture(t, files, &DiscriminationRecord{
		RID: selftestRIDSend, Polarity: PolarityPositive,
		Unit: selftestCIPath, Route: RouteMutant, Citation: selftestCIDirective,
		Producer: selftestProducerUnit, Break: selftestBreak,
	})
	putDiscrimination(t, files, proof)

	if report, code := Check(checkFixtureTree(t, files), nil); code != 0 || len(report.Violations) > 0 {
		t.Fatalf("the intact proof answered %d with %d violation(s):\n%s",
			code, len(report.Violations), report.Text())
	}

	// The tagged unit is rewritten under the record, which is exactly the state a
	// hand-written record starts in: a fingerprint nothing was observed against.
	// COMMITTED, because that is the only drift the ratchet refuses since the owner
	// decision of 2026-08-31; the uncommitted half is its own test.
	files[selftestCIPath] += "expect=stdout:contains=a-line-the-red-never-saw\n"
	report, code := Check(commitFixtureTree(t, files, nil), nil)
	if code != 1 || len(report.Violations) != 1 {
		t.Fatalf("a broken proof answered %d with %d violation(s):\n%s",
			code, len(report.Violations), report.Text())
	}
	for _, want := range []string{selftestRIDSend, PolarityPositive, selftestCIPath,
		selftestBreak, selftestProducerUnit, ProofUnitChanged} {
		if !strings.Contains(report.Violations[0], want) {
			t.Errorf("the violation omits %q: %s", want, report.Violations[0])
		}
	}
	if report.DiscriminationProven != 0 {
		t.Errorf("proven is %d beside a refused record, want 0", report.DiscriminationProven)
	}
}

// VALIDATES: a record file that exists and cannot be parsed refuses the whole gate, naming
// the file, rather than reading as a corpus with nothing proven.
// PREVENTS: the fail-open shape a corrupt artifact takes -- zero records, zero violations,
// and a green bar (ai/rules/principles.md).
func TestCheckRefusesAnUnreadableDiscriminationRecord(t *testing.T) {
	root := checkFixtureTree(t, map[string]string{
		"test/plugin/widget.ci": "# RFC requirement: " + selftestRIDSend + " positive\n" +
			"# RFC requirement: " + selftestRIDSend + " negative\n",
	})
	// Planted AFTER the fixture's generated pages are written. The ledger
	// render reads the record corpus too, so a corrupt file present during the
	// write refuses the writer instead of the gate, and this test would prove
	// nothing about Check.
	writeFixtureFiles(t, root, map[string]string{
		selftestDiscriminationRel: `[{"rid":"RFC9999-2-1","polarity":"positive",` +
			`"unit":"internal/sample/widget_test.go::TestWidget","rout":"mutant"}]`,
	})

	report, code := Check(root, nil)
	if code != 3 {
		t.Fatalf("a malformed record answered %d, want 3:\n%s", code, report.Text())
	}
	if !strings.Contains(report.CannotRun, selftestDiscriminationRel) {
		t.Fatalf("the refusal does not name the file: %q", report.CannotRun)
	}
}

// commitFixtureTree writes the fixture, commits it as HEAD, then lays the
// working-tree overlay on top and rewrites the generated ledger pages.
//
// The discrimination obligation is HEAD-relative, so a fixture with no commit
// proves only that the ratchet judges nothing where git cannot answer. What
// needs a commit is the other half: that a tagged unit this change ADDED is
// billed and one the tree has carried all along is not.
//
// The fixture repository is cut off from the developer's own git configuration,
// because a global commit.gpgsign would ask this test for a passphrase.
func commitFixtureTree(t *testing.T, committed, working map[string]string) string {
	t.Helper()

	root := checkFixtureTree(t, committed)
	gitFixture(t, root, []string{"init", "-q"})
	commitFixture(t, root, "fixture")
	layFixture(t, root, working)
	return root
}

// commitFixtureEmptyTip commits nothing on top of what the fixture holds, so
// its last commit becomes HEAD^: the revision the id allocation, level and
// retirement ratchets read as their baseline (baselineLevels).
func commitFixtureEmptyTip(t *testing.T, root string) {
	t.Helper()

	gitFixture(t, root, []string{"-c", "user.email=fixture@example.invalid",
		"-c", "user.name=rfc-fixture", "commit", "-q", "--allow-empty", "-m", "empty tip"})
}

// commitFixtureTip commits base, commits tip on top of it, then lays working
// over the result without committing it.
//
// Two commits are what an obligation scoped to the TIP commit needs: base is
// HEAD^, tip is HEAD, and working is the edit nobody committed. A fixture with
// one commit has no HEAD^, so the obligation judges nothing there -- which is
// its own case and has its own row.
func commitFixtureTip(t *testing.T, base, tip, working map[string]string) string {
	t.Helper()

	root := checkFixtureTree(t, base)
	gitFixture(t, root, []string{"init", "-q"})
	commitFixture(t, root, "base")
	layFixture(t, root, tip)
	commitFixture(t, root, "tip")
	layFixture(t, root, working)
	return root
}

// layFixture writes files over a fixture tree and rewrites the generated ledger
// pages, which the freshness check compares byte for byte against the corpus.
func layFixture(t *testing.T, root string, files map[string]string) {
	t.Helper()

	writeFixtureFiles(t, root, files)
	if _, err := IndexUpdate(root); err != nil {
		t.Fatalf("rewrite the fixture ledger pages: %v", err)
	}
}

// commitFixture stages and commits whatever the fixture tree holds.
func commitFixture(t *testing.T, root, message string) {
	t.Helper()

	gitFixture(t, root, []string{"add", "-A"})
	gitFixture(t, root, []string{"-c", "user.email=fixture@example.invalid",
		"-c", "user.name=rfc-fixture", "commit", "-q", "-m", message})
}

// gitFixture runs one git command in the fixture's own throwaway repository.
func gitFixture(t *testing.T, root string, args []string) {
	t.Helper()

	command := exec.CommandContext(t.Context(), "git", append([]string{"-C", root}, args...)...) //nolint:gosec // this test's own throwaway fixture repository
	command.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null")
	if out, err := command.CombinedOutput(); err != nil {
		t.Fatalf("git %s: %v: %s", strings.Join(args, " "), err, out)
	}
}

// writeFixtureFiles lays files over a fixture tree, deleting the ones whose
// body is the removal marker.
func writeFixtureFiles(t *testing.T, root string, files map[string]string) {
	t.Helper()

	for rel, body := range files {
		path := filepath.Join(root, filepath.FromSlash(rel))
		if body == fixtureRemoved {
			if err := os.Remove(path); err != nil {
				t.Fatalf("remove the fixture file %s: %v", rel, err)
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatalf("fixture directory: %v", err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatalf("fixture file: %v", err)
		}
	}
}

// fixtureRemoved is the body that says "this committed file is gone from the
// working tree", which is the state both halves of AC-4 are about.
const fixtureRemoved = "\x00removed"

// The fixture corpus these tests share. widget.ci carries both polarities of
// the one gated requirement, so it alone satisfies the coverage ratchet and a
// test may add or remove gadget.ci without moving any figure but this one's.
const (
	fixtureWidgetCI = "# RFC requirement: " + selftestRIDSend + " positive -- the daemon sends\n" +
		"# the widget when it is asked for one.\n" +
		"# RFC requirement: " + selftestRIDSend + " negative -- it sends none otherwise.\n" +
		selftestCIDirective + "\n"
	fixtureGadgetCIPath = "test/plugin/gadget.ci"
	fixtureGadgetClaim  = "-- a second carrier sends the widget too."
	fixtureGadgetCI     = "# RFC requirement: " + selftestRIDSend + " positive " + fixtureGadgetClaim + "\n" +
		selftestCIDirective + "\nexpect=stdout:contains=gadget\n"
)

// fixtureCorpus is the committed side every test below starts from.
func fixtureCorpus() map[string]string {
	return map[string]string{
		selftestCIPath:       fixtureWidgetCI,
		selftestProducerPath: selftestProducerSource,
		FixtureAggregateRel:  FixtureAggregateProfile,
	}
}

// VALIDATES: AC-2 -- a tagged unit the TIP COMMIT added, on an enrolled RFC's gated
// requirement, reds the gate with exit 2, and the violation names the file, the line, the
// requirement, the polarity and the proof route its carrier kind admits.
// VALIDATES: owner decision of 2026-09-01 -- the same tag left UNCOMMITTED is nobody's
// violation. Several sessions share this checkout, and `./le verify worktree` checks the
// commit under test out detached, where a tag that commit added IS the tip. Billing the
// working tree instead fires for every bystander and never in the one place it must.
// METHOD: three trees over one corpus. Two commits with the tag in the second, two commits
// with nothing added on top, and two commits with the tag laid over them uncommitted. The
// three together say the ratchet follows the tip COMMIT, rather than the corpus or the
// working tree.
// PREVENTS: an inert ratchet on one side (R-2: a floor that starts at zero and only forbids
// going below zero proves nothing) and, on the other, the cross-session red that gets a
// ratchet removed rather than obeyed (R-8).
func TestCheckDiscriminationRequiresProofForNewTag(t *testing.T) {
	unchanged := commitFixtureTip(t, fixtureCorpus(), fixtureCorpusNudge(), nil)
	if report, code := Check(unchanged, nil); code != 0 || len(report.Violations) != 0 {
		t.Fatalf("the unchanged corpus answered %d with %d violation(s):\n%s",
			code, len(report.Violations), report.Text())
	} else if report.DiscriminationOwed != 0 {
		t.Fatalf("owed is %d on a tip commit that added no tag, want 0", report.DiscriminationOwed)
	}

	added := commitFixtureTip(t, fixtureCorpus(),
		map[string]string{fixtureGadgetCIPath: fixtureGadgetCI}, nil)
	report, code := Check(added, nil)
	if code != 1 || len(report.Violations) != 1 {
		t.Fatalf("a tag the tip commit added answered %d with %d violation(s):\n%s",
			code, len(report.Violations), report.Text())
	}
	for _, want := range []string{fixtureGadgetCIPath + ":1", selftestRIDSend, PolarityPositive,
		RouteRevert, kindFunctional} {
		if !strings.Contains(report.Violations[0], want) {
			t.Errorf("the violation omits %q: %s", want, report.Violations[0])
		}
	}

	// The same tag, in the working tree and committed by nobody. It bills nobody
	// until whoever wrote it commits it, which is the whole point of the rule:
	// every other session sharing this checkout would meet it as its own.
	uncommitted := commitFixtureTip(t, fixtureCorpus(), fixtureCorpusNudge(),
		map[string]string{fixtureGadgetCIPath: fixtureGadgetCI})
	quiet, code := Check(uncommitted, nil)
	if code != 0 || len(quiet.Violations) != 0 {
		t.Fatalf("a tag nobody committed answered %d with %d violation(s):\n%s",
			code, len(quiet.Violations), quiet.Text())
	}
	if quiet.DiscriminationOwed != 0 {
		t.Errorf("owed is %d over an uncommitted tag, want 0", quiet.DiscriminationOwed)
	}
}

// fixtureCorpusNudge is a tip commit that adds no tag.
//
// git refuses an empty commit, so a two-commit fixture whose subject is "the tip
// added nothing tagged" still has to put SOMETHING in that commit. An untagged
// note under docs/ is the smallest thing no carrier scans.
func fixtureCorpusNudge() map[string]string {
	return map[string]string{"docs/fixture-note.md": "# Fixture\n\nThe tip commit added no tag.\n"}
}

// VALIDATES: AC-3, positive half -- a tagged unit whose behavior changed under a record
// reds the gate, and the violation names the unit and the record that went stale.
// VALIDATES: AC-3, negative half -- a comment added inside that same unit produces NO
// violation, because behaviorBytes strips comments and the record hashes behavior.
// METHOD: one sealed record, two edits to the unit it names. The pair is what makes it a
// property: a rule that fired on every edit would satisfy the first half alone.
func TestCheckDiscriminationFiresOnChangedUnit(t *testing.T) {
	files := fixtureCorpus()
	files[fixtureGadgetCIPath] = fixtureGadgetCI
	proof := sealFixture(t, files, &DiscriminationRecord{
		RID: selftestRIDSend, Polarity: PolarityPositive,
		Unit: fixtureGadgetCIPath, Route: RouteRevert, Citation: selftestCIDirective,
		Producer: selftestProducerUnit, Break: selftestBreak,
	})
	putDiscrimination(t, files, proof)

	if report, code := Check(checkFixtureTree(t, files), nil); code != 0 || len(report.Violations) != 0 {
		t.Fatalf("the intact proof answered %d with %d violation(s):\n%s",
			code, len(report.Violations), report.Text())
	}

	changed := maps.Clone(files)
	changed[fixtureGadgetCIPath] = strings.Replace(fixtureGadgetCI,
		"expect=stdout:contains=gadget", "expect=stdout:contains=widget", 1)
	// COMMITTED, because the ratchet judges the drift against HEAD: an edit
	// nobody has committed is reported instead (owner decision, 2026-08-31).
	report, code := Check(commitFixtureTree(t, changed, nil), nil)
	if code != 1 || len(report.Violations) != 1 {
		t.Fatalf("a changed tagged unit answered %d with %d violation(s):\n%s",
			code, len(report.Violations), report.Text())
	}
	for _, want := range []string{fixtureGadgetCIPath, selftestRIDSend, ProofUnitChanged} {
		if !strings.Contains(report.Violations[0], want) {
			t.Errorf("the violation omits %q: %s", want, report.Violations[0])
		}
	}
}

// VALIDATES: AC-3, negative half -- a comment edit inside a tagged unit that is not the
// tag's own claim leaves its record verifying, and the gate stays green.
// PREVENTS: the false-stale class the audit artifact already pays for, where a mechanical
// edit voided a verdict and cost two paragraphs of re-stamping (R-6).
func TestCheckDiscriminationIgnoresCommentOnlyEdit(t *testing.T) {
	files := fixtureCorpus()
	files[fixtureGadgetCIPath] = fixtureGadgetCI
	proof := sealFixture(t, files, &DiscriminationRecord{
		RID: selftestRIDSend, Polarity: PolarityPositive,
		Unit: fixtureGadgetCIPath, Route: RouteRevert, Citation: selftestCIDirective,
		Producer: selftestProducerUnit, Break: selftestBreak,
	})
	putDiscrimination(t, files, proof)

	// The comment goes UNDER a directive rather than under the tag: a comment
	// line directly below a tag continues that tag's claim, and this test is
	// about the other kind of comment.
	files[fixtureGadgetCIPath] = fixtureGadgetCI + "# The gadget carrier also prints its name.\n"
	report, code := Check(checkFixtureTree(t, files), nil)
	if code != 0 || len(report.Violations) != 0 {
		t.Fatalf("a comment-only edit answered %d with %d violation(s):\n%s",
			code, len(report.Violations), report.Text())
	}
	if report.DiscriminationProven != 1 {
		t.Errorf("proven is %d after a comment-only edit, want the 1 record the fixture carries",
			report.DiscriminationProven)
	}
}

// VALIDATES: AC-13 -- rewording a tag's CLAIM stales its record, even though the unit's
// behavior is untouched, so a proof of a modest claim cannot be widened into a proof of a
// larger one with no code edit at all (owner decision, 2026-08-31).
// METHOD: one sealed record, then the claim sentence widened and nothing else. The green
// pair is TestCheckDiscriminationIgnoresCommentOnlyEdit above: an unrelated comment inside
// the same unit leaves the same record verifying.
// PREVENTS: the exact over-claim this spec exists to stop, in its cheapest form. It needs
// no test edit, so every mechanism that watches for a changed assertion misses it.
func TestCheckDiscriminationStalesOnRewordedClaim(t *testing.T) {
	files := fixtureCorpus()
	files[fixtureGadgetCIPath] = fixtureGadgetCI
	proof := sealFixture(t, files, &DiscriminationRecord{
		RID: selftestRIDSend, Polarity: PolarityPositive,
		Unit: fixtureGadgetCIPath, Route: RouteRevert, Citation: selftestCIDirective,
		Producer: selftestProducerUnit, Break: selftestBreak,
	})
	putDiscrimination(t, files, proof)

	widened := maps.Clone(files)
	widened[fixtureGadgetCIPath] = strings.Replace(fixtureGadgetCI, fixtureGadgetClaim,
		fixtureGadgetClaim+" and never sends a second one.", 1)
	// COMMITTED, for the reason TestCheckDiscriminationFiresOnChangedUnit states.
	report, code := Check(commitFixtureTree(t, widened, nil), nil)
	if code != 1 || len(report.Violations) != 1 {
		t.Fatalf("a reworded claim answered %d with %d violation(s):\n%s",
			code, len(report.Violations), report.Text())
	}
	for _, want := range []string{selftestRIDSend, fixtureGadgetCIPath, ProofClaimChanged} {
		if !strings.Contains(report.Violations[0], want) {
			t.Errorf("the violation omits %q: %s", want, report.Violations[0])
		}
	}
	if report.DiscriminationProven != 0 {
		t.Errorf("proven is %d beside a refused record, want 0", report.DiscriminationProven)
	}

	// The claim put back, byte for byte: the record verifies again, so what the
	// gate followed was the sentence and not the edit.
	if restored, code := Check(checkFixtureTree(t, files), nil); code != 0 || len(restored.Violations) != 0 {
		t.Fatalf("the restored claim answered %d with %d violation(s):\n%s",
			code, len(restored.Violations), restored.Text())
	}
}

// VALIDATES: AC-4, first half -- a record committed and then deleted while the tag it
// proved is still in the tree reds the gate: the proven set only goes up.
// VALIDATES: AC-4, second half -- the same deletion beside the tag's own removal is legal,
// because a record dies with the tag it proves.
// PREVENTS: a proof withdrawn from the published ledger with the claim left standing.
func TestCheckDiscriminationProvenSetIsMonotonic(t *testing.T) {
	committed := fixtureCorpus()
	committed[fixtureGadgetCIPath] = fixtureGadgetCI
	proof := sealFixture(t, committed, &DiscriminationRecord{
		RID: selftestRIDSend, Polarity: PolarityPositive,
		Unit: fixtureGadgetCIPath, Route: RouteRevert, Citation: selftestCIDirective,
		Producer: selftestProducerUnit, Break: selftestBreak,
	})
	putDiscrimination(t, committed, proof)

	withdrawn := commitFixtureTree(t, committed,
		map[string]string{selftestDiscriminationRel: fixtureRemoved})
	report, code := Check(withdrawn, nil)
	if code != 1 || len(report.Violations) != 1 {
		t.Fatalf("a withdrawn record answered %d with %d violation(s):\n%s",
			code, len(report.Violations), report.Text())
	}
	for _, want := range []string{selftestRIDSend, PolarityPositive, fixtureGadgetCIPath} {
		if !strings.Contains(report.Violations[0], want) {
			t.Errorf("the violation omits %q: %s", want, report.Violations[0])
		}
	}

	// The tag deleted with its record. widget.ci still carries both polarities,
	// so no coverage figure moves and this branch is the only thing under test.
	both := commitFixtureTree(t, committed, map[string]string{
		selftestDiscriminationRel: fixtureRemoved,
		fixtureGadgetCIPath:       fixtureRemoved,
	})
	if restored, code := Check(both, nil); code != 0 || len(restored.Violations) != 0 {
		t.Fatalf("a record deleted beside its own tag answered %d with %d violation(s):\n%s",
			code, len(restored.Violations), restored.Text())
	}
}

// VALIDATES: AC-4 -- a record whose TAG is gone while its unit stands is REPORTED as
// removable rather than refused, and it is counted as proven by nothing.
// METHOD: the tag removed from a carrier the record names, the carrier kept. Phase 2 made
// every unresolvable record a violation; this is the exemption AC-4 asks for.
// PREVENTS: a session that deleted a tag being billed for the record it correctly orphaned.
func TestCheckDiscriminationOrphanRecordIsRemovable(t *testing.T) {
	files := fixtureCorpus()
	files[fixtureGadgetCIPath] = fixtureGadgetCI
	proof := sealFixture(t, files, &DiscriminationRecord{
		RID: selftestRIDSend, Polarity: PolarityPositive,
		Unit: fixtureGadgetCIPath, Route: RouteRevert, Citation: selftestCIDirective,
		Producer: selftestProducerUnit, Break: selftestBreak,
	})
	putDiscrimination(t, files, proof)
	files[fixtureGadgetCIPath] = selftestCIDirective + "\nexpect=stdout:contains=gadget\n"

	report, code := Check(checkFixtureTree(t, files), nil)
	if code != 0 || len(report.Violations) != 0 {
		t.Fatalf("an orphaned record answered %d with %d violation(s):\n%s",
			code, len(report.Violations), report.Text())
	}
	if len(report.DiscriminationRemovable) != 1 ||
		!strings.Contains(report.DiscriminationRemovable[0], fixtureGadgetCIPath) {
		t.Fatalf("the orphan was not reported as removable: %v", report.DiscriminationRemovable)
	}
	if report.DiscriminationProven != 0 {
		t.Errorf("proven is %d beside an orphaned record, want 0", report.DiscriminationProven)
	}
	if !strings.Contains(report.Text(), "record(s) can be removed") {
		t.Errorf("the summary says nothing about the removable record:\n%s", report.Text())
	}
}

// VALIDATES: AC-9 -- an `RFC requirement:` comment in a non-test Go file that no carrier
// claims is reported, with the ones no scanner could read counted apart.
// METHOD: two production tags, one well formed and one with no polarity, in a file the
// carrier table refuses. The gate stays GREEN: these predate the check, and a ratchet that
// reds the tree over standing debt gets removed rather than obeyed (R-8).
// PREVENTS: what this spec found while measuring its own population -- ten such tags in
// the checkout, read by no scanner and counted by no gate, that look like evidence to a
// person opening the file.
func TestCheckReportsUnscannedProductionTags(t *testing.T) {
	files := fixtureCorpus()
	files[selftestProducerPath] = selftestProducerSource +
		"\n// RFC requirement: " + selftestRIDSend + " positive -- the sender emits it.\n" +
		"func SendAgain(count int) int { return SendWidget(count) }\n" +
		"\n// RFC requirement: " + selftestRIDSend + " -- no polarity at all.\n" +
		"func SendOnce(count int) int { return SendWidget(count) }\n"

	report, code := Check(checkFixtureTree(t, files), nil)
	if code != 0 || len(report.Violations) != 0 {
		t.Fatalf("production tags answered %d with %d violation(s):\n%s",
			code, len(report.Violations), report.Text())
	}
	if len(report.UnscannedTags) != 2 {
		t.Fatalf("the report names %d unscanned tag(s), want the 2 the fixture plants: %+v",
			len(report.UnscannedTags), report.UnscannedTags)
	}
	if report.UnscannedTags[0].File != selftestProducerPath || report.UnscannedTags[0].Refusal != "" ||
		report.UnscannedTags[0].Polarity != PolarityPositive {
		t.Errorf("the well-formed production tag was misread: %+v", report.UnscannedTags[0])
	}
	if report.UnscannedTags[1].Refusal == "" {
		t.Errorf("the production tag with no polarity carries no refusal: %+v", report.UnscannedTags[1])
	}
	if !strings.Contains(report.Text(), "unscanned: 2 ") ||
		!strings.Contains(report.Text(), "1 of those would be refused") {
		t.Errorf("the summary does not publish the unscanned population:\n%s", report.Text())
	}
}

// VALIDATES: owner decision of 2026-08-31 -- a record staled by an edit NOBODY HAS
// COMMITTED is reported, never refused, and the same edit committed reds the gate.
// METHOD: one sealed record and one rewrite of its tagged unit, run twice over the same fixture:
// once as a working-tree overlay on a commit that still holds the original, and once as
// the commit itself. The pair is the property. A rule that reported everything would
// satisfy the first half alone, and the rule this replaced refused both.
// PREVENTS: one session's uncommitted edit redding `./le rfc check` for every session
// sharing this checkout, at a 576-second re-record to clear an interop one. A rule that
// reds the tree on unrelated work gets removed rather than obeyed.
func TestCheckDiscriminationDriftIsJudgedAgainstHead(t *testing.T) {
	committed := fixtureCorpus()
	committed[fixtureGadgetCIPath] = fixtureGadgetCI
	proof := sealFixture(t, committed, &DiscriminationRecord{
		RID: selftestRIDSend, Polarity: PolarityPositive,
		Unit: fixtureGadgetCIPath, Route: RouteRevert, Citation: selftestCIDirective,
		Producer: selftestProducerUnit, Break: selftestBreak,
	})
	putDiscrimination(t, committed, proof)
	broken := strings.Replace(fixtureGadgetCI, "contains=gadget", "contains=gizmo", 1)

	report, code := Check(commitFixtureTree(t, committed,
		map[string]string{fixtureGadgetCIPath: broken}), nil)
	if code != 0 || len(report.Violations) != 0 {
		t.Fatalf("an uncommitted edit under a record answered %d with %d violation(s):\n%s",
			code, len(report.Violations), report.Text())
	}
	if len(report.DiscriminationDrifted) != 1 {
		t.Fatalf("the drifted list carries %d record(s), want the 1 the edit staled:\n%s",
			len(report.DiscriminationDrifted), report.Text())
	}
	for _, want := range []string{selftestRIDSend, fixtureGadgetCIPath, ProofUnitChanged} {
		if !strings.Contains(report.DiscriminationDrifted[0], want) {
			t.Errorf("the drifted line omits %q: %s", want, report.DiscriminationDrifted[0])
		}
	}
	if report.DiscriminationProven != 0 {
		t.Errorf("proven is %d beside a record the working tree contradicts, want 0",
			report.DiscriminationProven)
	}

	// The same edit, committed. It is now the author's, and it reds.
	committed[fixtureGadgetCIPath] = broken
	refused, code := Check(commitFixtureTree(t, committed, nil), nil)
	if code != 1 || len(refused.Violations) != 1 {
		t.Fatalf("a committed edit under a record answered %d with %d violation(s):\n%s",
			code, len(refused.Violations), refused.Text())
	}
	if !strings.Contains(refused.Violations[0], ProofUnitChanged) {
		t.Errorf("the violation does not name the fingerprint that moved: %s", refused.Violations[0])
	}
}

// VALIDATES: owner decision of 2026-09-01, second half -- the WIDER obligation is measured
// against the pushed branch and REPORTED, never billed: it moves no violation, changes no
// exit code, and its report line says in its own words that it enforces nothing.
// METHOD: three commits and a remote-tracking ref. origin/main is the first, the second
// adds one tagged carrier, and the third adds nothing tagged. The tip commit therefore
// owes nothing and the tree is green, while the branch is one tagged unit ahead of what
// was pushed. A tree whose ref does not resolve is the pair, and it prints no line at all
// rather than a figure taken against nothing.
// PREVENTS: billing a backlog nobody can clear inside the change in hand, which is the R-8
// failure at the scale that gets a ratchet removed rather than obeyed, and its opposite --
// publishing a count against a baseline that was never read.
func TestCheckDiscriminationBacklogIsMeasuredNotBilled(t *testing.T) {
	root := checkFixtureTree(t, fixtureCorpus())
	gitFixture(t, root, []string{"init", "-q"})
	commitFixture(t, root, "pushed")
	layFixture(t, root, map[string]string{fixtureGadgetCIPath: fixtureGadgetCI})
	commitFixture(t, root, "unpushed, one tagged carrier added")
	layFixture(t, root, fixtureCorpusNudge())
	commitFixture(t, root, "unpushed, nothing tagged")

	// Before the ref exists the branch is measured against nothing, and the
	// report says nothing rather than guessing a baseline.
	silent, code := Check(root, nil)
	if code != 0 || len(silent.Violations) != 0 {
		t.Fatalf("a tip commit that added no tag answered %d with %d violation(s):\n%s",
			code, len(silent.Violations), silent.Text())
	}
	if silent.DiscriminationBacklog != nil {
		t.Fatalf("an unresolvable ref measured %d, want no measurement at all",
			*silent.DiscriminationBacklog)
	}
	if strings.Contains(silent.Text(), "added since") {
		t.Errorf("the report published a backlog line with no baseline to take it against:\n%s",
			silent.Text())
	}

	gitFixture(t, root, []string{"update-ref", "refs/remotes/origin/main", "HEAD~2"})
	report, code := Check(root, nil)
	if code != 0 || len(report.Violations) != 0 {
		t.Fatalf("the measured backlog answered %d with %d violation(s), and it enforces "+
			"nothing:\n%s", code, len(report.Violations), report.Text())
	}
	if report.DiscriminationOwed != 0 {
		t.Errorf("owed is %d, want 0: the tip commit added no tag, so the backlog sits "+
			"behind the obligation rather than inside it", report.DiscriminationOwed)
	}
	if report.DiscriminationBacklog == nil || *report.DiscriminationBacklog != 1 {
		t.Fatalf("the backlog did not measure the 1 tagged unit the unpushed commits added "+
			"against origin/main:\n%s", report.Text())
	}
	want := "discrimination: 1 tagged unit(s) carry a tag added since origin/main with no proof recorded"
	if !strings.Contains(report.Text(), want) {
		t.Errorf("the report omits %q:\n%s", want, report.Text())
	}
}

// fixtureTestPair is the tagged test file with a SECOND function beside the tagged
// unit a record fingerprints. Two functions are what tells a file-level comparison
// from a unit-level one: an edit to the second says nothing about the first. The
// tagged unit is the compiling form renameTestSource holds, because Check vets every
// tagged Go package and `func TestWidget()` is a signature the go command refuses.
const fixtureTestPair = renameTestSource + "\n" +
	"// widgetLabel answers the label the test prints.\n" +
	"func widgetLabel() string {\n\treturn \"widget\"\n}\n"

// VALIDATES: the drift a record went stale against is judged at the granularity the record
// FINGERPRINTS -- the tagged unit FUNCTION -- so an unrelated uncommitted edit elsewhere in
// the tagged unit's file cannot downgrade a committed drift from a violation to a report.
// METHOD: one record sealed against TestWidget, that function rewritten and COMMITTED, and
// a second function in the same file rewritten and left uncommitted. The pair beside
// TestCheckDiscriminationDriftIsJudgedAgainstHead is what makes it a property: an
// uncommitted edit to the fingerprinted function itself still only reports. The unit and
// not the producer, because a proof goes stale only when its test or claim changes
// (ai/META-DECISIONS.md, "Test changes").
// PREVENTS: the fail-open shape the file-level comparison had. Any session editing any
// line of a tagged unit's file silenced the author's own violation, and the record went on
// being published as unproven with nobody billed for re-recording it.
func TestCheckDiscriminationDriftIsJudgedAtUnitGranularity(t *testing.T) {
	sealed := fixtureCorpus()
	// A compiling Go test file whose every tag cites rfc9999 must be named for
	// it, or Check's file-name rule adds a second violation, so the unit lives
	// at the name that rule asks for.
	delete(sealed, selftestTestPath)
	unitPath := "internal/sample/rfc9999_widget_test.go"
	sealed[unitPath] = fixtureTestPair
	// Check type-checks every Go package that carries a tag (check_compile.go),
	// which needs a module; it is committed with the rest, so HEAD carries it too.
	sealed["go.mod"] = "module example.com/widget\n\ngo 1.27.0\n"
	proof := sealFixture(t, sealed, &DiscriminationRecord{
		RID: selftestRIDSend, Polarity: PolarityPositive,
		Unit: unitPath + "::TestWidget", Route: RouteMutant,
		Producer: selftestProducerUnit, Break: selftestBreak,
	})
	putDiscrimination(t, sealed, proof)

	// The fingerprinted unit rewritten, and COMMITTED. The drift is the
	// commit's, so the author owes a re-record and the gate says so.
	committed := maps.Clone(sealed)
	committed[unitPath] = strings.Replace(fixtureTestPair, "!= 1", "!= 2", 1)
	// A DIFFERENT function in the same file, edited and left uncommitted. It
	// explains none of the drift above it.
	elsewhere := strings.Replace(committed[unitPath], `return "widget"`, `return "gadget"`, 1)

	report, code := Check(commitFixtureTree(t, committed,
		map[string]string{unitPath: elsewhere}), nil)
	if code != 1 || len(report.Violations) != 1 {
		t.Fatalf("a committed drift beside an unrelated uncommitted edit answered %d with "+
			"%d violation(s), want exit 1 and the one violation the commit owes:\n%s",
			code, len(report.Violations), report.Text())
	}
	if !strings.Contains(report.Violations[0], ProofUnitChanged) {
		t.Errorf("the violation does not name the fingerprint that moved: %s", report.Violations[0])
	}
	if len(report.DiscriminationDrifted) != 0 {
		t.Errorf("the drifted list carries %d record(s), want 0: the drift was committed, so "+
			"it is a violation rather than somebody's working copy:\n%s",
			len(report.DiscriminationDrifted), report.Text())
	}
}

// VALIDATES: ai/META-DECISIONS.md, "Test changes" -- an RFC proof record belongs to its
// tagged test, so a COMMITTED change to the producer the break was applied to, a rewrite of
// its behavior or a rename that takes the function out of the tree, leaves the record
// verified and counted as proven by `./le rfc check`.
// METHOD: one sealed record over the gadget carrier, its proven count read over the tree it
// was sealed against, then the producer rewritten and, separately, renamed, each committed.
// Committed, because a committed drift is the one the ratchet refuses: an uncommitted one
// would pass whatever the verifier answered.
// PREVENTS: a refactor of production code staling every proof whose test still catches
// what it caught, which bills the refactor for re-records the rule does not owe.
func TestCheckDiscriminationProducerChangeLeavesTheProofStanding(t *testing.T) {
	committed := fixtureCorpus()
	committed[fixtureGadgetCIPath] = fixtureGadgetCI
	proof := sealFixture(t, committed, &DiscriminationRecord{
		RID: selftestRIDSend, Polarity: PolarityPositive,
		Unit: fixtureGadgetCIPath, Route: RouteRevert, Citation: selftestCIDirective,
		Producer: selftestProducerUnit, Break: selftestBreak,
	})
	putDiscrimination(t, committed, proof)
	intact, code := Check(commitFixtureTree(t, committed, nil), nil)
	if code != 0 || len(intact.Violations) != 0 || intact.DiscriminationProven == 0 {
		t.Fatalf("the intact proof answered %d with %d violation(s) and %d proven, want 0, 0 "+
			"and at least 1:\n%s", code, len(intact.Violations), intact.DiscriminationProven, intact.Text())
	}

	producerEdits := map[string]string{
		"the producer rewritten": strings.Replace(selftestProducerSource, "return count", "return 0", 1),
		"the producer renamed":   strings.Replace(selftestProducerSource, "SendWidget", "EmitWidget", 2),
	}
	for name, producer := range producerEdits {
		t.Run(name, func(t *testing.T) {
			if producer == selftestProducerSource {
				t.Fatal("the fixture edit changed nothing")
			}
			tree := maps.Clone(committed)
			tree[selftestProducerPath] = producer
			report, code := Check(commitFixtureTree(t, tree, nil), nil)
			if code != 0 || len(report.Violations) != 0 {
				t.Fatalf("%s and committed answered %d with %d violation(s), want 0 and none: "+
					"the tagged unit and its claim are unchanged:\n%s",
					name, code, len(report.Violations), report.Text())
			}
			if len(report.DiscriminationDrifted) != 0 {
				t.Errorf("%s drifted %d record(s), want 0:\n%s",
					name, len(report.DiscriminationDrifted), report.Text())
			}
			if report.DiscriminationProven != intact.DiscriminationProven {
				t.Errorf("%s left %d proven, want the %d the intact tree counts",
					name, report.DiscriminationProven, intact.DiscriminationProven)
			}
		})
	}
}

// VALIDATES: owner decision of 2026-08-31 -- the WIDE reading of the obligation is
// MEASURED and published, and enforces nothing: a grandfathered tagged unit whose behavior
// changed since HEAD with no record counts on the report line and adds no violation.
// METHOD: one committed tagged unit with no record, changed in the working tree, beside a
// comment-only edit to a second one. The pair is what proves the predicate is ChangedTags
// and not "the file was touched".
// PREVENTS: publishing a number nobody can act on, and the opposite failure of enforcing a
// backlog before anyone has measured it.
func TestCheckDiscriminationMeasuresChangedGrandfatheredUnits(t *testing.T) {
	committed := fixtureCorpus()
	committed[fixtureGadgetCIPath] = fixtureGadgetCI

	clean, code := Check(commitFixtureTree(t, committed, nil), nil)
	if code != 0 || len(clean.Violations) != 0 {
		t.Fatalf("the committed corpus answered %d with %d violation(s):\n%s",
			code, len(clean.Violations), clean.Text())
	}
	if clean.DiscriminationChanged != 0 {
		t.Fatalf("an unchanged corpus measured %d changed unit(s), want 0", clean.DiscriminationChanged)
	}

	changed, code := Check(commitFixtureTree(t, committed, map[string]string{
		fixtureGadgetCIPath: strings.Replace(fixtureGadgetCI,
			"expect=stdout:contains=gadget", "expect=stdout:contains=widget", 1),
	}), nil)
	if code != 0 || len(changed.Violations) != 0 {
		t.Fatalf("a changed grandfathered unit answered %d with %d violation(s), and the "+
			"measurement enforces nothing:\n%s", code, len(changed.Violations), changed.Text())
	}
	if changed.DiscriminationChanged != 1 {
		t.Errorf("the measurement is %d, want the 1 grandfathered unit whose behavior changed:\n%s",
			changed.DiscriminationChanged, changed.Text())
	}

	commented, code := Check(commitFixtureTree(t, committed, map[string]string{
		fixtureGadgetCIPath: fixtureGadgetCI + "# The gadget carrier also prints its name.\n",
	}), nil)
	if code != 0 || commented.DiscriminationChanged != 0 {
		t.Errorf("a comment-only edit measured %d changed unit(s) and answered %d, want 0 and 0",
			commented.DiscriminationChanged, code)
	}
}

// VALIDATES: owner decision B's measurement over the path 3,802 of the in-scope tags
// take -- a unit key naming a FUNCTION, resolved through resolveKeyText and judged by
// ChangedTags over the function body alone.
// VALIDATES: a unit the walk cannot read at both revisions is counted apart and published,
// never dropped into the changed count's zero.
// METHOD: one Go function tagged at HEAD, then four working trees: unchanged, its body
// inverted, a comment added inside it, and the function renamed away. Driven through
// discriminationChangedUnits directly, because a Go tag inside the Check fixture would
// send checkTagPackagesCompile to a `go vet` over a tree that carries no go.mod.
// PREVENTS: a measurement that reports a clean corpus it never opened. Every failure on
// this path was a silent continue, so a resolver answering nothing looked exactly like a
// backlog of zero (ai/rules/principles.md).
func TestDiscriminationMeasuresChangedGoFunctionUnits(t *testing.T) {
	unit := selftestTestPath + "::TestWidget"
	key := Cover{RID: selftestRIDSend, Polarity: PolarityPositive, Unit: unit}
	head := map[string]string{selftestTestPath: selftestTestSource}
	measure := func(working map[string]string) (int, int) {
		return discriminationChangedUnits(discriminationInput{
			Gated:      map[string]bool{selftestRIDSend: true},
			Covers:     map[Cover][]Tag{key: {{RID: selftestRIDSend, Polarity: PolarityPositive}}},
			HeadCovers: map[Cover][]Tag{key: {{RID: selftestRIDSend, Polarity: PolarityPositive}}},
			Sources:    newTextReader(working), Index: newScopeIndex(), HeadTagBlobs: head})
	}

	for name, working := range map[string]map[string]string{
		"an unchanged function": head,
		"a comment added inside the function": {selftestTestPath: strings.Replace(selftestTestSource,
			"func TestWidget() {\n", "func TestWidget() {\n\t// The widget count is one.\n", 1)},
	} {
		if changed, unresolved := measure(working); changed != 0 || unresolved != 0 {
			t.Errorf("%s measured %d changed and %d unresolved, want 0 and 0", name, changed, unresolved)
		}
	}

	inverted := map[string]string{selftestTestPath: strings.Replace(selftestTestSource, "!= 1", "== 1", 1)}
	if changed, unresolved := measure(inverted); changed != 1 || unresolved != 0 {
		t.Errorf("an inverted assertion measured %d changed and %d unresolved, want 1 and 0",
			changed, unresolved)
	}

	renamed := map[string]string{selftestTestPath: strings.Replace(selftestTestSource,
		"TestWidget", "TestGadget", 1)}
	if changed, unresolved := measure(renamed); changed != 0 || unresolved != 1 {
		t.Errorf("a unit the working tree no longer holds measured %d changed and %d unresolved, "+
			"want 0 and 1: a unit nobody could read is not a unit nobody changed", changed, unresolved)
	}
}

// VALIDATES: a `source-restricted` reason must name what stops the text being copied, and
// must not judge what Ze owes.
// PREVENTS: an unfalsifiable escape. This kind excuses a public support promise, so its
// reason carries the weight a non-normative reason carries and is held to the same
// discipline: a reviewer can check "published by ISO" and cannot check "we do not need it".
func TestSourceRestrictedReasonMustNameWhatStopsTheCopy(t *testing.T) {
	for _, one := range []struct {
		name   string
		reason string
		want   string
	}{
		{"names the publisher", "Published by ISO/IEC and not freely redistributable.", ""},
		{"names the license", "The copyright holder forbids redistribution.", ""},
		{"cites nothing", "We never got round to it.", "names nothing a reviewer can check"},
		{"judges what ze owes", "Ze does not need this standard.", "judges what ZE owes"},
	} {
		t.Run(one.name, func(t *testing.T) {
			errs := checkSummaryDisposition("", map[string]Meta{"iso-iec-10589": {
				Enrolment: dispositionSourceRestricted, EnrolmentReason: one.reason,
			}}, gatedFixture())
			if one.want == "" {
				if len(errs) != 0 {
					t.Fatalf("a checkable reason was refused: %v", errs)
				}
				return
			}
			if len(errs) != 1 {
				t.Fatalf("answered %d violation(s), want 1: %v", len(errs), errs)
			}
			if !strings.Contains(errs[0], one.want) {
				t.Errorf("the refusal does not say %q:\n%s", one.want, errs[0])
			}
		})
	}
}

// preMigrationSummary is the fixture summary in the shape it had before
// enrolment moved into the Meta table: a checklist and no `## Meta` at all.
const preMigrationSummary = "# RFC 9999\n\n## Compliance Checklist\n\n" +
	"- [ ] [" + selftestRIDSend + "] [MUST] A speaker MUST send the widget (§2)\n"

// postMigrationSummary is the same document after the move, declaring its own
// enrolment and its own public row.
const postMigrationSummary = "# RFC 9999\n\n" + selftestMeta + "\n## Compliance Checklist\n\n" +
	"- [ ] [" + selftestRIDSend + "] [MUST] A speaker MUST send the widget (§2)\n"

// VALIDATES: AC-6 and risk R-1 -- the four gated ratchets keep running across
// the commit that moves enrolment into the summaries, so a coverage regression
// carried by that commit is still reported.
// PREVENTS: the hazard that made this the dangerous half of the change. `check`
// runs checkRetiredRequirements, checkLevelRatchet, checkCoverageRatchet and
// checkEvidenceRatchet only where the current enrolled set INTERSECTS the
// baseline one. A baseline read from HEAD's summaries is EMPTY at the migration
// commit, because HEAD's summaries predate the Meta field, so all four would
// stop running over exactly the change they exist to judge -- and a run that
// judges nothing looks identical to a run that found nothing.
func TestRatchetsFireWhenEnrolmentMovesToMeta(t *testing.T) {
	const carrier = "test/plugin/widget.ci"
	both := "# RFC requirement: " + selftestRIDSend + " positive\n" +
		"# RFC requirement: " + selftestRIDSend + " negative\n"

	// HEAD carries the FILE shape: a summary with no Meta table, and the
	// enrolment in standards/rfc/enrolled.txt beside it. Written by hand rather than
	// through checkFixtureTree, because that helper regenerates the ledger
	// pages and a summary with no Meta table does not parse.
	root := t.TempDir()
	writeFixtureFiles(t, root, map[string]string{
		selftestWorkflowRel:              selftestWorkflow,
		selftestSummaryRel:               preMigrationSummary,
		"standards/rfc/enrolled.txt":     "# the retired shape\nrfc9999\tthe fixture RFC\n",
		"standards/rfc/full/rfc9999.txt": checkFixtureSource,
		"standards/rfc/drain-budget.txt": "start 2026-07-29\nrate 0\n",
		evidenceBacklogRel:               fixtureEvidenceBacklog,
		"feature-gates.txt":              "ze_widget  internal/widget\n",
		carrier:                          both,
	})
	gitFixture(t, root, []string{"init", "-q"})
	commitFixture(t, root, "before the migration")
	commitFixtureEmptyTip(t, root)

	// The baseline reads that shape rather than answering empty, which is the
	// one fact the ratchets stand on here.
	baseline, known := baselineMetas(root)
	selftest := baseline[selftestStem]
	if !known || !selftest.Enrolled() {
		t.Fatalf("the baseline read %d stem(s) from HEAD's retired ledger, known=%v",
			len(baseline), known)
	}

	// The working tree carries the META shape, and drops the negative tag with
	// it. That is the regression the ratchet exists to catch.
	writeFixtureFiles(t, root, map[string]string{
		selftestSummaryRel:  postMigrationSummary,
		FixtureAggregateRel: FixtureAggregateProfile,
		carrier:             "# RFC requirement: " + selftestRIDSend + " positive\n",
	})
	if _, err := IndexUpdate(root); err != nil {
		t.Fatalf("regenerate the fixture ledger pages: %v", err)
	}

	report, code := Check(root, nil)
	if code == 0 {
		t.Fatalf("the migration commit hid a coverage regression:\n%s", report.Text())
	}
	var found string
	for _, violation := range report.Violations {
		if strings.Contains(violation, selftestRIDSend) && strings.Contains(violation, PolarityNegative) {
			found = violation
		}
	}
	if found == "" {
		t.Fatalf("no violation names %s losing its %s polarity:\n%s",
			selftestRIDSend, PolarityNegative, report.Text())
	}
}

// VALIDATES: AC-10 -- every refusal that states a property of ONE document
// still fires after the move, on a fixture of its own.
// PREVENTS: a migration that retires more than it meant to. Five refusals died
// with the second copy they compared, and it would be easy to lose a sixth that
// was never about agreement at all. Each case here is a property of a single
// summary, so none of them could have been retired by having one copy.
func TestSurvivingDispositionRefusalsStillFire(t *testing.T) {
	gap := Requirement{
		RFC: selftestStem, RID: selftestRIDSend, Level: levelMust, Text: "MUST send",
		Section: "2", Annotation: &Annotation{Kind: AnnotationGap, Reason: "not implemented"},
	}

	for _, one := range []struct {
		name string
		errs []string
		want string
	}{
		{
			"a non-normative reason judging what ze owes",
			checkSummaryDisposition("", map[string]Meta{selftestStem: {
				Enrolment: dispositionNonNormative, EnrolmentReason: "ze does not implement it",
			}}, gatedFixture()),
			"judges what ZE owes",
		},
		{
			"a non-normative reason citing nothing about the document",
			checkSummaryDisposition("", map[string]Meta{selftestStem: {
				Enrolment: dispositionNonNormative, EnrolmentReason: "nobody got to it",
			}}, gatedFixture()),
			"cites nothing about the DOCUMENT",
		},
		{
			"a source-restricted reason naming no publisher",
			checkSummaryDisposition("", map[string]Meta{selftestStem: {
				Enrolment: dispositionSourceRestricted, EnrolmentReason: "we never fetched it",
			}}, gatedFixture()),
			"names nothing a reviewer can check",
		},

		{
			"a gap on a summary that declares no public row",
			checkStatusAgreement([]Requirement{gap}, map[string]LedgerRow{},
				map[string]bool{selftestStem: true}),
			"the public ledger must disclose it",
		},
	} {
		t.Run(one.name, func(t *testing.T) {
			if len(one.errs) != 1 {
				t.Fatalf("answered %d violation(s), want 1: %v", len(one.errs), one.errs)
			}
			if !strings.Contains(one.errs[0], one.want) {
				t.Errorf("the refusal does not say %q:\n%s", one.want, one.errs[0])
			}
		})
	}
}

// gatedFixture answers one MUST-level requirement for the fixture stem, so a
// disposition test that is not ABOUT the empty-checklist refusal does not trip
// it. checkOutOfScope reds an out-of-scope summary declaring nothing.
func gatedFixture() []Requirement {
	return []Requirement{{RFC: selftestStem, RID: selftestRIDSend, Level: levelMust}}
}

// VALIDATES: the guard an independent review found missing on 2026-09-01 -- a
// public row that DISAPPEARS while its RFC stays enrolled is refused, and so is
// a newly enrolled RFC that arrives with none.
// PREVENTS: the cheapest way to silence a ledger check. A row is a summary's
// `Support` declaration now, so deleting one is a single cell's edit; the stem
// then leaves rowsFrom and every check reading the public page stops seeing it,
// including the unsigned-support-claim refusal an author under pressure would
// most want gone. checkRetiredRequirements does NOT cover it: that ratchet
// compares requirement ids and never reads a Support cell, which the commit
// message wrongly claimed it did.
func TestAPublicRowCannotBeDeletedWhileItsRFCStaysEnrolled(t *testing.T) {
	rowed := Meta{Enrolment: enrolmentEnrolled, Implementation: implementationZe, EnrolmentReason: "gated",
		Aggregate: FixtureAggregate, Row: true}
	unrowed := Meta{Enrolment: enrolmentEnrolled, Implementation: implementationZe, EnrolmentReason: "gated"}

	deleted := checkPublicRowMonotonic(
		map[string]Meta{selftestStem: unrowed}, map[string]Meta{selftestStem: rowed},
		true, map[string]bool{})
	if len(deleted) != 1 {
		t.Fatalf("deleting a row answered %d violation(s), want 1: %v", len(deleted), deleted)
	}
	if !strings.Contains(deleted[0], "rendered a row") {
		t.Errorf("the refusal does not name what was lost:\n%s", deleted[0])
	}

	// The same edit on a stem that never had a row is the grandfathered state,
	// and stays silent: 32 enrolled RFCs have no public row by decision.
	grandfathered := checkPublicRowMonotonic(
		map[string]Meta{selftestStem: unrowed}, map[string]Meta{selftestStem: unrowed},
		true, map[string]bool{})
	if len(grandfathered) != 0 {
		t.Errorf("an RFC that never had a row was billed: %v", grandfathered)
	}

	// A NEW enrolment owes one.
	arriving := checkPublicRowMonotonic(
		map[string]Meta{selftestStem: unrowed}, map[string]Meta{}, true,
		map[string]bool{selftestStem: true})
	if len(arriving) != 1 || !strings.Contains(arriving[0], "newly enrolled") {
		t.Fatalf("a new enrolment with no row answered %d violation(s): %v",
			len(arriving), arriving)
	}

	// Where git cannot answer, the HEAD comparison judges nothing rather than
	// judging everything, exactly as the other ratchets do.
	unknown := checkPublicRowMonotonic(
		map[string]Meta{selftestStem: unrowed}, map[string]Meta{selftestStem: rowed},
		false, map[string]bool{})
	if len(unknown) != 0 {
		t.Errorf("an unreadable baseline accused somebody: %v", unknown)
	}
}

// VALIDATES: the two premises `out-of-scope` rests on are checked, in the
// FAILING direction.
// PREVENTS: an escape that costs nothing to write. checkNewSummaries asks an
// out-of-scope summary for no enrolment, which is only right where the
// obligations are written down, so a summary declaring none under it records
// nothing and bills nobody. The date is the other half: a scope decision nobody
// can age reads forever as one somebody still stands behind.
func TestOutOfScopeMustCarryItsExtractionAndItsDate(t *testing.T) {
	for _, one := range []struct {
		name   string
		reason string
		gated  int
		want   string
	}{
		{"dated, extracted", "declined by the owner 2026-09-01", 1, ""},
		{"no date", "declined by the owner", 1, "carrying no date"},
		{"no extraction", "declined by the owner 2026-09-01", 0, "NO MUST-level requirement"},
		{"neither", "declined by the owner", 0, "NO MUST-level requirement"},
	} {
		t.Run(one.name, func(t *testing.T) {
			errs := checkOutOfScope("standards/rfc/short/rfc9999.md: ", &Meta{
				Enrolment: dispositionOutOfScope, EnrolmentReason: one.reason,
			}, one.gated)
			if one.want == "" {
				if len(errs) != 0 {
					t.Fatalf("a complete declaration was refused: %v", errs)
				}
				return
			}
			if len(errs) == 0 {
				t.Fatalf("%s was accepted", one.name)
			}
			if !strings.Contains(strings.Join(errs, "\n"), one.want) {
				t.Errorf("the refusal does not say %q:\n%v", one.want, errs)
			}
		})
	}
}

// VALIDATES: the row guard is WIRED -- it fires through Check over a real
// checkout, not only when a test calls it directly.
// PREVENTS: the shape an independent review found on 2026-09-02. The guard
// itself had four unit cases and one production call site, and deleting those
// two lines in `check` left the whole suite green. `ai/rules/evidence.md` asks
// for a guard to be driven from its entry point precisely because a guard
// nothing reaches is indistinguishable from one that never fires.
//
// The fixture is deliberately NOT enrolled: the population this guard has to
// cover is the ROW population, enrolled or not -- which is the half the first
// fix got wrong, and standards/rfc/short/rfc9384.md is the live instance of it.
func TestCheckReportsAPublicRowDeletedThroughItsEntryPoint(t *testing.T) {
	const stem = "rfc9999"
	declared := "# RFC 9999\n\n## Meta\n\n| Field | Value |\n|-------|-------|\n| Use cases | - |\n| Optional use cases | - |\n" +
		"| Title | Widgets |\n| Enrolment | non-normative |\n" +
		"| Enrolment reason | Informational, and it invokes no RFC 2119 key-words machinery |\n" +
		"| Implementation | ze |\n| Implementation reason | the fixture Go answers it |\n" +
		"| Support | bgp-core |\n| Support area | Widgets |\n\n## Compliance Checklist\n\n" +
		"- [ ] [" + selftestRIDSend + "] [MUST] A speaker MUST send the widget (§2)\n"
	retired := strings.Replace(declared, "| Support | bgp-core |", "| Support | - |\n| Aggregate | bgp-core |", 1)
	retired = strings.Replace(retired, "| Support area | Widgets |\n", "", 1)

	root := commitFixtureTree(t, map[string]string{selftestSummaryRel: declared}, nil)
	commitFixtureEmptyTip(t, root)
	layFixture(t, root, map[string]string{selftestSummaryRel: retired})

	report, code := Check(root, nil)
	if code == 0 {
		t.Fatalf("a deleted public row was not reported:\n%s", report.Text())
	}
	var found string
	for _, violation := range report.Violations {
		if strings.Contains(violation, "rendered a row") {
			found = violation
		}
	}
	if found == "" {
		t.Fatalf("no violation names the retired row:\n%s", report.Text())
	}
	if !strings.Contains(found, stem) {
		t.Errorf("the violation does not name %s:\n%s", stem, found)
	}
}

// VALIDATES: `source-restricted` cannot be written over a source text that IS in
// the tree, exercised against a real file rather than an empty tree path.
// PREVENTS: a refusal that has never executed. The first test of this guard
// passed an empty tree, so `treePath("", ...)` resolved beside the package, the
// file never existed, and the branch was never entered -- and the corpus reaches
// it in zero of 198 summaries, so nothing else did either.
func TestSourceRestrictedIsRefusedWhenTheTextIsPresent(t *testing.T) {
	root := t.TempDir()
	writeFixtureFiles(t, root, map[string]string{
		"standards/rfc/full/rfc9999.txt": "A speaker MUST send the widget.\n",
	})
	meta := Meta{Enrolment: dispositionSourceRestricted,
		EnrolmentReason: "Published by ISO/IEC and not freely redistributable."}

	present := checkSummaryDisposition(root, map[string]Meta{"rfc9999": meta}, gatedFixture())
	if len(present) != 1 {
		t.Fatalf("a source-restricted claim over a text in the tree answered %d violation(s): %v",
			len(present), present)
	}
	if !strings.Contains(present[0], "that text IS in this repository") {
		t.Errorf("the refusal does not name the contradiction:\n%s", present[0])
	}

	// The same declaration over a stem whose text is genuinely absent is the
	// state the disposition exists for, and stays silent.
	absent := checkSummaryDisposition(root, map[string]Meta{"iso-iec-10589": meta}, gatedFixture())
	if len(absent) != 0 {
		t.Errorf("a standard whose text is absent was refused: %v", absent)
	}
}

// VALIDATES: the id allocation and level ratchets see what the COMMIT UNDER TEST did.
// `./le verify worktree` checks that commit out detached, where the tree equals HEAD, so a
// baseline read at HEAD already held the new id and the demotion, and both ratchets judged
// nothing at the one gate that runs (plan/journal/check-cannot-see-the-change-it-looks-for.md).
// METHOD: the tip commit adds a misanchored id, or demotes the one gated row, and the fixture
// is checked out detached with no working-tree edit.
func TestCheckBaselineRatchetsSeeTipCommit(t *testing.T) {
	const checklist = "# RFC 9999\n\n" + selftestMeta + "\n## Compliance Checklist\n\n"
	for _, one := range []struct{ name, rows, violation string }{
		{
			name: "misanchored id", violation: "new id 'RFC9999-5.3-1'",
			rows: "- [ ] [" + selftestRIDSend + "] [MUST] A speaker MUST send the widget (§2)\n" +
				"- [ ] [RFC9999-5.3-1] [SHOULD] A speaker MUST send the widget. (§2)\n",
		},
		{
			name: "demotion", violation: selftestRIDSend + " (section 2) moved [MUST] -> [SHOULD]",
			rows: "- [ ] [" + selftestRIDSend + "] [SHOULD] A speaker MUST send the widget (§2)\n",
		},
	} {
		t.Run(one.name, func(t *testing.T) {
			root := commitFixtureTip(t, fixtureCorpus(), map[string]string{selftestSummaryRel: checklist + one.rows}, nil)
			gitFixture(t, root, []string{"checkout", "-q", "--detach"})
			report, code := Check(root, nil)
			if code != 1 || !strings.Contains(strings.Join(report.Violations, "\n"), one.violation) {
				t.Fatalf("the tip commit's change was not seen, want %q, exit %d:\n%s", one.violation, code, report.Text())
			}
		})
	}
}

// VALIDATES: the enrolment, new-summary and public-row ratchets see what the COMMIT UNDER
// TEST did. baselineMetas and baselineSummaryStems read HEAD until 2026-09-26, and in the
// detached verify worktree the tree equals HEAD, so each of these answered clean at the gate
// (plan/journal/check-cannot-see-the-change-it-looks-for.md).
// METHOD: the tip commit makes the change, and the fixture is checked out detached with no
// working-tree edit.
func TestCheckMetaRatchetsSeeTipCommit(t *testing.T) {
	base := "# RFC 9999\n\n" + selftestMeta + "\n## Compliance Checklist\n\n" +
		"- [ ] [" + selftestRIDSend + "] [MUST] A speaker MUST send the widget (§2)\n"
	unrowed := strings.Replace(base, "| Support | bgp-core |", "| Support | - |\n| Aggregate | bgp-core |", 1)
	unrowed = strings.Replace(unrowed, "| Support area | Widgets |\n", "", 1)
	second := strings.NewReplacer("RFC 9999", "RFC 8888", "RFC9999", "RFC8888",
		"| Enrolment | enrolled |", "| Enrolment | non-normative |").Replace(unrowed)
	for _, one := range []struct {
		name, violation string
		tip             map[string]string
	}{
		{
			name: "un-enrolment", violation: selftestStem + " was un-enrolled",
			tip: map[string]string{selftestSummaryRel: strings.Replace(base,
				"| Enrolment | enrolled |", "| Enrolment | non-normative |", 1)},
		},
		{
			name: "new summary", violation: "does not declare `| Enrolment | enrolled |`",
			tip: map[string]string{selftestSummaryRelSecond: second,
				"standards/rfc/full/rfc8888.txt": checkFixtureSource},
		},
		{
			name: "public row dropped", violation: "rfc9999.md rendered a row on",
			tip: map[string]string{selftestSummaryRel: unrowed},
		},
	} {
		t.Run(one.name, func(t *testing.T) {
			files := fixtureCorpus()
			files[selftestSummaryRel] = base
			root := commitFixtureTip(t, files, one.tip, nil)
			gitFixture(t, root, []string{"checkout", "-q", "--detach"})
			report, code := Check(root, nil)
			if code != 1 || !strings.Contains(strings.Join(report.Violations, "\n"), one.violation) {
				t.Fatalf("the tip commit's change was not seen, want %q, exit %d:\n%s", one.violation, code, report.Text())
			}
		})
	}
}

// VALIDATES: AC-19 wiring -- `./le rfc check` runs the naming rule over the whole
// tree: an untagged file named for an enrolled RFC is a violation naming the file
// and the marker, and the same file carrying the marker with a reason is not.
// PREVENTS: checkTestFileNames existing, tested, and never called by Check.
func TestCheckReportsTestFileNameFindings(t *testing.T) {
	const rel = "internal/widget/rfc9999_widget_test.go"

	root := checkFixtureTree(t, map[string]string{rel: "package widget\n"})
	report, code := Check(root, nil)
	violations := strings.Join(report.Violations, "\n")
	if report.CannotRun != "" || code != 1 ||
		!strings.Contains(violations, rel+": test file name: it is named for rfc9999") ||
		!strings.Contains(violations, namingMarkerText) {
		t.Fatalf("the untagged rfc9999 file was not reported, exit %d:\n%s", code, report.Text())
	}

	marked := checkFixtureTree(t, map[string]string{
		rel: "package widget\n\n" + namingMarkerText + " a fixture that proves nothing.\n",
	})
	report, _ = Check(marked, nil)
	if strings.Contains(strings.Join(report.Violations, "\n"), "test file name") {
		t.Fatalf("a file carrying the marker with a reason was reported:\n%s", report.Text())
	}
}

const (
	routeRatchetUnitPath   = "internal/sample/rfc9999_widget_test.go"
	routeRatchetUnitKey    = routeRatchetUnitPath + "::TestWidget"
	routeRatchetUnitSource = "package sample\n\nimport \"testing\"\n\n" +
		"// RFC requirement: " + selftestRIDSend + " positive -- SendWidget answers the count it\n" +
		"// was given, so a speaker that sends one widget sends exactly one.\n" +
		"func TestWidget(t *testing.T) {\n\tif SendWidget(1) != 1 {\n\t\tt.Fatal(\"the widget was not sent\")\n\t}\n}\n"
	routeRatchetInteropPath   = "internal/le/interoplab/bgp/check_widget.go"
	routeRatchetInteropKey    = routeRatchetInteropPath + "::CheckWidget"
	routeRatchetInteropSource = "package bgp\n\nfunc fail(int, error) error { return nil }\n\n" +
		"// RFC requirement: " + selftestRIDSend + " positive -- interop peer receives the widget.\n" +
		"func CheckWidget() error {\n\treturn fail(1, nil)\n}\n"
)

// VALIDATES: AC-1 (gate refusal) -- a tip commit adding a route: revert record
// on a unit carrier whose producer gomu mutates is refused by Check naming rid,
// polarity, unit, mutant, and the discriminate command; an unreadable producer
// file also fails closed instead of being admitted.
// PREVENTS: new whole-function panic-halt proofs accumulating on mutatable unit
// tests or a missing producer file bypassing the route ratchet.
func TestCheckRefusesNewRevertOnMutatableUnit(t *testing.T) {
	base := goRenameCorpus()
	tipFiles := maps.Clone(base)
	tipFiles[routeRatchetUnitPath] = routeRatchetUnitSource
	record := sealFixture(t, tipFiles, &DiscriminationRecord{
		RID: selftestRIDSend, Polarity: PolarityPositive,
		Unit: routeRatchetUnitKey, Route: RouteRevert,
		Producer: selftestProducerUnit, Break: "body of SendWidget replaced by " + revertBody,
	})
	tip := map[string]string{routeRatchetUnitPath: routeRatchetUnitSource}
	putDiscrimination(t, tip, record)

	root := commitFixtureTip(t, base, tip, nil)
	report, code := Check(root, nil)
	if report.CannotRun != "" {
		t.Fatalf("fixture could not run: %s", report.CannotRun)
	}
	if code != 1 || len(report.Violations) != 1 {
		t.Fatalf("new revert on mutatable unit answered %d with %d violation(s):\n%s",
			code, len(report.Violations), report.Text())
	}
	for _, want := range []string{
		selftestRIDSend, PolarityPositive, routeRatchetUnitKey, RouteMutant,
		"./le rfc discriminate id " + selftestRIDSend + " report <gomu.json>",
	} {
		if !strings.Contains(report.Violations[0], want) {
			t.Errorf("violation omits %q: %s", want, report.Violations[0])
		}
	}

	// Security checklist: an unreadable producer file fails closed rather than
	// reading as unmutatable.
	missingVerdict := DiscriminationVerdict{
		State: ProofVerified,
		Record: DiscriminationRecord{
			RID: selftestRIDSend, Polarity: PolarityPositive,
			Unit: routeRatchetUnitKey, Route: RouteRevert,
			Producer: "internal/sample/missing_producer.go::SendMissing",
			Break:    revertBody, Source: selftestDiscriminationRel,
		},
	}
	errs := checkDiscriminationRatchet(discriminationInput{
		Verdicts:          []DiscriminationVerdict{missingVerdict},
		Requirements:      []Requirement{{RFC: selftestStem, RID: selftestRIDSend, Level: levelMust}},
		Carriers:          selftestCarriers(),
		Sources:           newTextReader(map[string]string{}),
		Index:             newScopeIndex(),
		PriorRecords:      map[Cover]DiscriminationRecord{},
		PriorRecordsKnown: true,
	})
	if len(errs) != 1 || !strings.Contains(errs[0], "internal/sample/missing_producer.go") {
		t.Errorf("unreadable producer did not fail closed naming the file: %v", errs)
	}
}

// VALIDATES: AC-2 -- downgrading a verified cover from route: mutant at HEAD^
// or HEAD to route: revert is refused naming the cover, mutant, and revert,
// even when the replacement producer is unmutatable.
// PREVENTS: proof strength regressing from targeted mutant to whole-function
// revert on an already-proven cover.
func TestCheckRefusesMutantDowngradedToRevert(t *testing.T) {
	const linuxProducerPath = "internal/sample/widget_linux.go"
	const linuxProducerSource = "package sample\n\nfunc SendLinux() int { return 1 }\n"
	const linuxProducerUnit = linuxProducerPath + "::SendLinux"

	base := goRenameCorpus()
	base[routeRatchetUnitPath] = routeRatchetUnitSource
	base[linuxProducerPath] = linuxProducerSource
	mutantRecord := sealFixture(t, base, &DiscriminationRecord{
		RID: selftestRIDSend, Polarity: PolarityPositive,
		Unit: routeRatchetUnitKey, Route: RouteMutant,
		Producer: selftestProducerUnit, Break: selftestBreak,
	})
	revertRecord := sealFixture(t, base, &DiscriminationRecord{
		RID: selftestRIDSend, Polarity: PolarityPositive,
		Unit: routeRatchetUnitKey, Route: RouteRevert,
		Producer: linuxProducerUnit, Break: "body of SendLinux replaced by " + revertBody,
	})

	t.Run("committed downgrade since HEAD^", func(t *testing.T) {
		committedBase := maps.Clone(base)
		putDiscrimination(t, committedBase, mutantRecord)
		tip := map[string]string{}
		putDiscrimination(t, tip, revertRecord)

		root := commitFixtureTip(t, committedBase, tip, nil)
		report, code := Check(root, nil)
		if report.CannotRun != "" {
			t.Fatalf("fixture could not run: %s", report.CannotRun)
		}
		if code != 1 || len(report.Violations) != 1 {
			t.Fatalf("mutant->revert downgrade answered %d with %d violation(s):\n%s",
				code, len(report.Violations), report.Text())
		}
		for _, want := range []string{selftestRIDSend, PolarityPositive, routeRatchetUnitKey, RouteMutant, RouteRevert, priorRevision} {
			if !strings.Contains(report.Violations[0], want) {
				t.Errorf("downgrade violation omits %q: %s", want, report.Violations[0])
			}
		}
	})

	t.Run("uncommitted downgrade against HEAD", func(t *testing.T) {
		tip := map[string]string{}
		putDiscrimination(t, tip, mutantRecord)
		working := map[string]string{}
		putDiscrimination(t, working, revertRecord)

		root := commitFixtureTip(t, base, tip, working)
		report, code := Check(root, nil)
		if report.CannotRun != "" {
			t.Fatalf("fixture could not run: %s", report.CannotRun)
		}
		if code != 1 || len(report.Violations) != 1 {
			t.Fatalf("uncommitted mutant->revert downgrade answered %d with %d violation(s):\n%s",
				code, len(report.Violations), report.Text())
		}
		for _, want := range []string{selftestRIDSend, PolarityPositive, routeRatchetUnitKey, RouteMutant, RouteRevert, headRevision} {
			if !strings.Contains(report.Violations[0], want) {
				t.Errorf("downgrade violation omits %q: %s", want, report.Violations[0])
			}
		}
	})
}

// VALIDATES: AC-3 -- new route: revert records on functional (.ci) and interop
// carriers with valid citations remain admitted by Check and count under their
// respective route-mix buckets.
// PREVENTS: the unit-carrier mutant ratchet breaking .ci and interop carriers
// that gomu cannot mutate.
func TestCheckAdmitsRevertOnFunctionalAndInteropCarriers(t *testing.T) {
	base := goRenameCorpus()
	base[selftestWorkflowRel] = selftestWorkflow
	tipFiles := maps.Clone(base)
	tipFiles[fixtureGadgetCIPath] = fixtureGadgetCI
	tipFiles[routeRatchetInteropPath] = routeRatchetInteropSource

	ciRecord := sealFixture(t, tipFiles, &DiscriminationRecord{
		RID: selftestRIDSend, Polarity: PolarityPositive,
		Unit: fixtureGadgetCIPath, Route: RouteRevert, Citation: selftestCIDirective,
		Producer: selftestProducerUnit, Break: "body of SendWidget replaced by " + revertBody,
	})
	interopRecord := sealFixture(t, tipFiles, &DiscriminationRecord{
		RID: selftestRIDSend, Polarity: PolarityPositive,
		Unit: routeRatchetInteropKey, Route: RouteRevert, Citation: "1",
		Producer: selftestProducerUnit, Break: "body of SendWidget replaced by " + revertBody,
	})
	tip := map[string]string{
		fixtureGadgetCIPath:     fixtureGadgetCI,
		routeRatchetInteropPath: routeRatchetInteropSource,
	}
	putDiscrimination(t, tip, ciRecord, interopRecord)

	root := commitFixtureTip(t, base, tip, nil)
	report, code := Check(root, nil)
	if report.CannotRun != "" {
		t.Fatalf("fixture could not run: %s", report.CannotRun)
	}
	if code != 0 || len(report.Violations) != 0 {
		t.Fatalf("functional and interop reverts answered %d with %d violation(s):\n%s",
			code, len(report.Violations), report.Text())
	}
	if report.DiscriminationRevertFunctional != 1 || report.DiscriminationRevertInterop != 1 {
		t.Errorf("route mix = functional:%d interop:%d, want 1 and 1",
			report.DiscriminationRevertFunctional, report.DiscriminationRevertInterop)
	}
	if report.DiscriminationUpgradeBacklog != 0 {
		t.Errorf("upgrade backlog = %d, want 0", report.DiscriminationUpgradeBacklog)
	}
}

// VALIDATES: AC-4 -- new route: revert records on unit carriers whose producer
// carries a Go build constraint (//go:build, // +build), a GOOS/GOARCH filename
// suffix (_linux.go), or a .gomuignore exclusion are admitted and counted under
// revert unit not mutatable rather than upgrade backlog.
// PREVENTS: refusing revert proofs where gomu cannot generate mutations.
func TestCheckAdmitsRevertOnUnmutatableProducer(t *testing.T) {
	cases := []struct {
		name         string
		producerPath string
		producerSrc  string
		producerKey  string
		gomuignore   string
	}{
		{
			name:         "go:build constraint",
			producerPath: "internal/sample/widget_tagged.go",
			producerSrc:  "//go:build ze_custom\n\npackage sample\n\nfunc SendTagged() int { return 1 }\n",
			producerKey:  "internal/sample/widget_tagged.go::SendTagged",
		},
		{
			name:         "plus-build constraint",
			producerPath: "internal/sample/widget_oldtag.go",
			producerSrc:  "// +build ze_custom\n\npackage sample\n\nfunc SendOldTag() int { return 1 }\n",
			producerKey:  "internal/sample/widget_oldtag.go::SendOldTag",
		},
		{
			name:         "GOOS filename suffix",
			producerPath: "internal/sample/widget_linux.go",
			producerSrc:  "package sample\n\nfunc SendLinux() int { return 1 }\n",
			producerKey:  "internal/sample/widget_linux.go::SendLinux",
		},
		{
			name:         "gomuignore directory",
			producerPath: "internal/ignored/widget.go",
			producerSrc:  "package ignored\n\nfunc SendIgnored() int { return 1 }\n",
			producerKey:  "internal/ignored/widget.go::SendIgnored",
			gomuignore:   "internal/ignored/\n",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			base := goRenameCorpus()
			tipFiles := maps.Clone(base)
			tipFiles[routeRatchetUnitPath] = routeRatchetUnitSource
			tipFiles[tc.producerPath] = tc.producerSrc
			if tc.gomuignore != "" {
				tipFiles[".gomuignore"] = tc.gomuignore
			}
			record := sealFixture(t, tipFiles, &DiscriminationRecord{
				RID: selftestRIDSend, Polarity: PolarityPositive,
				Unit: routeRatchetUnitKey, Route: RouteRevert,
				Producer: tc.producerKey, Break: "body replaced by " + revertBody,
			})
			tip := map[string]string{
				routeRatchetUnitPath: routeRatchetUnitSource,
				tc.producerPath:      tc.producerSrc,
			}
			if tc.gomuignore != "" {
				tip[".gomuignore"] = tc.gomuignore
			}
			putDiscrimination(t, tip, record)

			root := commitFixtureTip(t, base, tip, nil)
			report, code := Check(root, nil)
			if report.CannotRun != "" {
				t.Fatalf("fixture could not run: %s", report.CannotRun)
			}
			if code != 0 || len(report.Violations) != 0 {
				t.Fatalf("unmutatable producer (%s) answered %d with %d violation(s):\n%s",
					tc.name, code, len(report.Violations), report.Text())
			}
			if report.DiscriminationRevertUnitNotMutatable != 1 {
				t.Errorf("revert-unit-not-mutatable = %d, want 1", report.DiscriminationRevertUnitNotMutatable)
			}
			if report.DiscriminationRevertUnitMutatable != 0 || report.DiscriminationUpgradeBacklog != 0 {
				t.Errorf("revert-unit-mutatable=%d backlog=%d, want 0 and 0",
					report.DiscriminationRevertUnitMutatable, report.DiscriminationUpgradeBacklog)
			}
		})
	}
}

// VALIDATES: AC-5 -- an untouched grandfathered route: revert record matching
// HEAD^ stays verified with zero violations and counts in upgrade backlog;
// when HEAD^ cannot be read, Check prints a dedicated baseline notice line
// rather than staying green by silence.
// PREVENTS: standing revert debt breaking unrelated commits, and an unreadable
// baseline silently hiding that the change-scoped route ratchet did not judge.
func TestCheckGrandfathersUntouchedRevertRecords(t *testing.T) {
	base := goRenameCorpus()
	base[routeRatchetUnitPath] = routeRatchetUnitSource
	record := sealFixture(t, base, &DiscriminationRecord{
		RID: selftestRIDSend, Polarity: PolarityPositive,
		Unit: routeRatchetUnitKey, Route: RouteRevert,
		Producer: selftestProducerUnit, Break: "body of SendWidget replaced by " + revertBody,
	})
	putDiscrimination(t, base, record)

	root := commitFixtureTip(t, base, fixtureCorpusNudge(), nil)
	report, code := Check(root, nil)
	if report.CannotRun != "" {
		t.Fatalf("fixture could not run: %s", report.CannotRun)
	}
	if code != 0 || len(report.Violations) != 0 {
		t.Fatalf("grandfathered revert answered %d with %d violation(s):\n%s",
			code, len(report.Violations), report.Text())
	}
	if report.DiscriminationProvenRevert != 1 || report.DiscriminationRevertUnitMutatable != 1 || report.DiscriminationUpgradeBacklog != 1 {
		t.Errorf("counts = revert:%d unit-mutatable:%d backlog:%d, want 1, 1, 1",
			report.DiscriminationProvenRevert, report.DiscriminationRevertUnitMutatable, report.DiscriminationUpgradeBacklog)
	}
	if report.DiscriminationRouteBaseline != "" {
		t.Errorf("expected empty route baseline notice when HEAD^ is readable, got %q", report.DiscriminationRouteBaseline)
	}

	// Unreadable baseline (no git / no HEAD^): prints its own notice line.
	noGitRoot := checkFixtureTree(t, base)
	noGitReport, noGitCode := Check(noGitRoot, nil)
	if noGitReport.CannotRun != "" || noGitCode != 0 {
		t.Fatalf("non-git fixture answered %d (cannot-run=%q):\n%s", noGitCode, noGitReport.CannotRun, noGitReport.Text())
	}
	if noGitReport.DiscriminationRouteBaseline == "" {
		t.Fatal("missing route baseline notice when HEAD^ could not be read")
	}
	if !strings.Contains(noGitReport.Text(), noGitReport.DiscriminationRouteBaseline+".\n") {
		t.Errorf("route baseline notice not printed on its own line:\n%s", noGitReport.Text())
	}
}

// VALIDATES: AC-6 -- an owed violation for a newly added Go unit tag names only
// the mutant route and `./le rfc discriminate id <ID> report <gomu.json>`,
// while functional and interop carriers still name revert with a citation.
// PREVENTS: owed diagnostics steering authors of new unit tests toward the
// disallowed route: revert path.
func TestOwedMessageNamesOnlyMutantForUnitCarrier(t *testing.T) {
	base := goRenameCorpus()
	tip := map[string]string{routeRatchetUnitPath: routeRatchetUnitSource}
	root := commitFixtureTip(t, base, tip, nil)

	report, code := Check(root, nil)
	if report.CannotRun != "" {
		t.Fatalf("fixture could not run: %s", report.CannotRun)
	}
	if code != 1 || len(report.Violations) != 1 {
		t.Fatalf("unproven unit tag answered %d with %d violation(s):\n%s",
			code, len(report.Violations), report.Text())
	}
	violation := report.Violations[0]
	for _, want := range []string{
		RouteMutant,
		"./le rfc discriminate id " + selftestRIDSend + " report <gomu.json>",
	} {
		if !strings.Contains(violation, want) {
			t.Errorf("unit owed violation omits %q: %s", want, violation)
		}
	}
	if strings.Contains(violation, RouteRevert) {
		t.Errorf("unit owed violation must not offer %q: %s", RouteRevert, violation)
	}
	for _, kind := range []string{kindFunctional, kindInterop} {
		advice := proofRouteFor(Carrier{Kind: kind}, true, selftestRIDSend)
		if !strings.Contains(advice, RouteRevert) || !strings.Contains(advice, "citation") {
			t.Errorf("proofRouteFor(%s) = %q, want revert with citation", kind, advice)
		}
	}
}

// VALIDATES: AC-7 -- CheckReport computes and prints the full discrimination
// route mix and upgrade backlog in both text and JSON (including at zero) while
// preserving the existing discrimination summary line.
// PREVENTS: hiding mutatable unit revert debt inside an undifferentiated revert
// total or omitting zero counts from JSON output.
func TestCheckPrintsDiscriminationRouteMix(t *testing.T) {
	const (
		linuxProducerPath = "internal/sample/widget_linux.go"
		linuxProducerSrc  = "package sample\n\nfunc SendLinux() int { return 1 }\n"
		linuxProducerUnit = linuxProducerPath + "::SendLinux"
		multiUnitSource   = "package sample\n\nimport \"testing\"\n\n" +
			"// RFC requirement: " + selftestRIDSend + " positive -- SendWidget returns count (mutant).\n" +
			"func TestWidgetMutant(t *testing.T) {\n\tif SendWidget(1) != 1 { t.Fatal(\"fail\") }\n}\n\n" +
			"// RFC requirement: " + selftestRIDSend + " positive -- SendWidget returns count (mutatable revert).\n" +
			"func TestWidgetRevertMutatable(t *testing.T) {\n\tif SendWidget(1) != 1 { t.Fatal(\"fail\") }\n}\n\n" +
			"// RFC requirement: " + selftestRIDSend + " positive -- SendWidget returns count (unmutatable revert).\n" +
			"func TestWidgetRevertLinux(t *testing.T) {\n\tif SendWidget(1) != 1 { t.Fatal(\"fail\") }\n}\n"
	)
	base := goRenameCorpus()
	base[selftestWorkflowRel] = selftestWorkflow
	base[selftestCIPath] = "# RFC requirement: " + selftestRIDSend + " positive\n" +
		"# RFC requirement: " + selftestRIDSend + " negative -- a widget outside the Widgets table is dropped\n" +
		selftestCIDirective + "\n"
	base[selftestCITablePath] = selftestCITableSource
	base[routeRatchetUnitPath] = multiUnitSource
	base[linuxProducerPath] = linuxProducerSrc
	base[fixtureGadgetCIPath] = fixtureGadgetCI
	base[routeRatchetInteropPath] = routeRatchetInteropSource

	records := []DiscriminationRecord{
		sealFixture(t, base, &DiscriminationRecord{
			RID: selftestRIDSend, Polarity: PolarityPositive,
			Unit: routeRatchetUnitPath + "::TestWidgetMutant", Route: RouteMutant,
			Producer: selftestProducerUnit, Break: selftestBreak,
		}),
		sealFixture(t, base, &DiscriminationRecord{
			RID: selftestRIDSend, Polarity: PolarityPositive,
			Unit: routeRatchetUnitPath + "::TestWidgetRevertMutatable", Route: RouteRevert,
			Producer: selftestProducerUnit, Break: "body of SendWidget replaced by " + revertBody,
		}),
		sealFixture(t, base, &DiscriminationRecord{
			RID: selftestRIDSend, Polarity: PolarityPositive,
			Unit: routeRatchetUnitPath + "::TestWidgetRevertLinux", Route: RouteRevert,
			Producer: linuxProducerUnit, Break: "body of SendLinux replaced by " + revertBody,
		}),
		sealFixture(t, base, &DiscriminationRecord{
			RID: selftestRIDSend, Polarity: PolarityPositive,
			Unit: fixtureGadgetCIPath, Route: RouteRevert, Citation: selftestCIDirective,
			Producer: selftestProducerUnit, Break: "body of SendWidget replaced by " + revertBody,
		}),
		sealFixture(t, base, &DiscriminationRecord{
			RID: selftestRIDSend, Polarity: PolarityPositive,
			Unit: routeRatchetInteropKey, Route: RouteRevert, Citation: "1",
			Producer: selftestProducerUnit, Break: "body of SendWidget replaced by " + revertBody,
		}),
		sealFixture(t, base, &DiscriminationRecord{
			RID: selftestRIDSend, Polarity: PolarityNegative,
			Unit: selftestCIPath, Route: RouteNoBreak,
			Reason: escapeDeclaration, Producer: selftestCITablePath,
		}),
	}
	putDiscrimination(t, base, records...)

	root := commitFixtureTip(t, base, fixtureCorpusNudge(), nil)
	report, code := Check(root, nil)
	if report.CannotRun != "" {
		t.Fatalf("fixture could not run: %s", report.CannotRun)
	}
	if code != 0 || len(report.Violations) != 0 {
		t.Fatalf("route-mix fixture answered %d with %d violation(s):\n%s",
			code, len(report.Violations), report.Text())
	}
	if report.DiscriminationProven != 5 || report.DiscriminationProvenMutant != 1 || report.DiscriminationProvenRevert != 4 || report.DiscriminationEscaped != 1 {
		t.Fatalf("totals = proven:%d (mutant:%d revert:%d) escaped:%d, want 5 (1, 4) and 1",
			report.DiscriminationProven, report.DiscriminationProvenMutant,
			report.DiscriminationProvenRevert, report.DiscriminationEscaped)
	}
	if report.DiscriminationRevertUnitMutatable != 1 || report.DiscriminationRevertUnitNotMutatable != 1 ||
		report.DiscriminationRevertFunctional != 1 || report.DiscriminationRevertInterop != 1 ||
		report.DiscriminationUpgradeBacklog != 1 {
		t.Fatalf("route mix = mutatable:%d not-mutatable:%d functional:%d interop:%d backlog:%d, want all 1",
			report.DiscriminationRevertUnitMutatable, report.DiscriminationRevertUnitNotMutatable,
			report.DiscriminationRevertFunctional, report.DiscriminationRevertInterop,
			report.DiscriminationUpgradeBacklog)
	}
	wantSummary := "discrimination: 5 proven (1 mutant, 4 revert), 0 owed, 1 escaped"
	wantMix := "discrimination route mix: 1 mutant, 1 revert unit mutatable, 1 revert unit not mutatable, 1 revert functional, 1 revert interop, 1 escaped; upgrade backlog: 1."
	text := report.Text()
	if !strings.Contains(text, wantSummary) {
		t.Errorf("summary omits %q:\n%s", wantSummary, text)
	}
	if !strings.Contains(text, wantMix) {
		t.Errorf("route-mix line omits %q:\n%s", wantMix, text)
	}
	raw, err := json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{
		`"discrimination-revert-unit-mutatable":1`,
		`"discrimination-revert-unit-not-mutatable":1`,
		`"discrimination-revert-functional":1`,
		`"discrimination-revert-interop":1`,
		`"discrimination-upgrade-backlog":1`,
	} {
		if !strings.Contains(string(raw), key) {
			t.Errorf("JSON envelope missing %s:\n%s", key, raw)
		}
	}

	// Zero counts still render in JSON so consumers distinguish zero from absent.
	zeroRaw, err := json.Marshal(CheckReport{})
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{
		`"discrimination-revert-unit-mutatable":0`,
		`"discrimination-revert-unit-not-mutatable":0`,
		`"discrimination-revert-functional":0`,
		`"discrimination-revert-interop":0`,
		`"discrimination-upgrade-backlog":0`,
	} {
		if !strings.Contains(string(zeroRaw), key) {
			t.Errorf("zero CheckReport JSON omits %s:\n%s", key, zeroRaw)
		}
	}
}
