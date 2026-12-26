// Design: docs/architecture/core-design.md -- the RFC engine proved against fixtures
// Overview: selftest.go -- fixture-suite orchestration and action answer
// Related: check_extraction.go -- the pure extraction-ratchet comparison this suite drives
//
// selftest_state.go exercises the authored audit and extraction records, their
// freshness and ratchets, and the generated-page writer and ownership rules.
package rfc

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"

	"github.com/ze-software/ze/internal/core/textbuf"
	leroot "github.com/ze-software/ze/internal/le/le/root"
)

const selftestRFCSource = `Test RFC 9999

1.  Introduction

    This document describes widgets.

2.  Widgets

    A speaker MUST send the widget. A receiver MUST NOT drop the widget.
`

func runAuditSelftest() ([]leroot.SelftestResult, error) {
	const testPath = selftestTestPath
	const rid = selftestRIDDrop
	root, err := newSelftestTree("rfc-selftest-audit-", map[string]string{
		selftestWorkflowRel: selftestWorkflow,

		selftestSummaryRel: selftestSummary,
		testPath: "package sample\nfunc TestWidget() {\n" +
			"\t// RFC requirement: RFC9999-2-2 positive\n" +
			"\t// RFC requirement: RFC9999-2-2 negative\n}\n",
	})
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(root) //nolint:errcheck // temporary fixture checkout

	collected, err := Collect(root)
	if err != nil {
		return nil, err
	}
	var requirement Requirement
	for _, candidate := range collected.Requirements {
		if candidate.RID == rid {
			requirement = candidate
			break
		}
	}
	tags := tagsByRID(collected.Tags)[rid]
	reader := newSourceReader(root)
	index := newScopeIndex()
	keys := tagKeys(tags, reader, index)
	tests := taggedUnitSHAs(tags, reader, index)
	units, err := unitSHAs(keys, reader, index, "rfc selftest")
	if err != nil {
		return nil, err
	}
	verdict := map[string]any{
		verdictFieldVerdict: VerdictEnforced,
		verdictFieldNote:    "TestWidget exercises accepted and rejected widget input.",
		"requirement_sha":   RequirementSHA(requirement.Text),
		fingerprintTests:    tests,
		fingerprintUnits:    units,
		fingerprintCode:     map[string]string{},
	}
	body, err := marshalSelftestJSON(verdict)
	if err != nil {
		return nil, err
	}
	if err := writeSelftestFiles(root, map[string]string{auditRecordRel(selftestStem, rid): body}); err != nil {
		return nil, err
	}

	audits, err := loadAudits(root, collected.Enrolled)
	if err != nil {
		return nil, err
	}
	schemaErrors := checkAuditSchema(collected.Requirements, collected.Tags, audits)
	fresh := auditFreshness(auditFreshnessInput{
		Tree: root, Requirements: collected.Requirements, Tags: collected.Tags,
		Enrolled: collected.Enrolled, Audits: audits,
	})

	path := filepath.Join(root, filepath.FromSlash(testPath))
	original, err := os.ReadFile(path) // #nosec G304 -- path is constructed inside the temporary selftest fixture
	if err != nil {
		return nil, err
	}
	var shiftedFile textbuf.Buffer
	shiftedFile.Str("// File header inserted by the fixture.\n").Str(string(original))
	if err := os.WriteFile(path, []byte(shiftedFile.String()), 0o600); err != nil {
		return nil, err
	}
	shiftedTags, err := ScanTree(root)
	if err != nil {
		return nil, err
	}
	shifted := auditFreshness(auditFreshnessInput{
		Tree: root, Requirements: collected.Requirements, Tags: shiftedTags,
		Enrolled: collected.Enrolled, Audits: audits,
	})
	resealReport, err := resealStems(root, []string{selftestStem})
	if err != nil {
		return nil, err
	}
	resealedAudits, err := loadAudits(root, collected.Enrolled)
	if err != nil {
		return nil, err
	}
	resealed := auditFreshness(auditFreshnessInput{
		Tree: root, Requirements: collected.Requirements, Tags: shiftedTags,
		Enrolled: collected.Enrolled, Audits: resealedAudits,
	})

	return []leroot.SelftestResult{
		selftestResult("audit/schema", len(schemaErrors) == 0 && len(audits[selftestStem].Verdicts) == 1,
			"the complete enforced verdict did not satisfy the audit schema"),
		selftestResult("audit/freshness", fresh[rid].State == FreshState,
			"a verdict over unchanged requirement and test units was not fresh"),
		selftestResult("audit/file-shift", shifted[rid].State == ShiftedState,
			"a file-only movement was not distinguished from a changed test unit"),
		selftestResult("audit/reseal", len(resealReport.Resealed) == 1 && len(resealReport.Refused) == 0 && resealed[rid].State == FreshState,
			"the reseal writer did not re-stamp only the shifted verdict"),
	}, nil
}

func runExtractionSelftest() ([]leroot.SelftestResult, error) {
	root, err := newSelftestTree("rfc-selftest-extraction-", map[string]string{

		selftestSummaryRel: selftestSummary,
		selftestSourceRel:  selftestRFCSource,
	})
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(root) //nolint:errcheck // temporary fixture checkout

	requirements, err := ParseSummaryText(selftestSummary, selftestStem, selftestSummaryRel, registerByNumber(selftestStem))
	if err != nil {
		return nil, err
	}
	inventory, err := NewDeriver(root).Inventory(selftestStem, gatedCounts(requirements)[selftestStem])
	if err != nil {
		return nil, err
	}
	if inventory == nil {
		return nil, &ParseError{msg: "rfc selftest: extraction inventory is absent"}
	}
	artifact := extractionSelftestArtifact(inventory)
	body, err := marshalSelftestJSON(artifact)
	if err != nil {
		return nil, err
	}
	if err := writeSelftestFiles(root, map[string]string{"standards/rfc/extraction/rfc9999.json": body}); err != nil {
		return nil, err
	}
	parsed, err := parseExtractionArtifact(root, filepath.Join(root, "standards", "rfc", "extraction", "rfc9999.json"))
	if err != nil {
		return nil, err
	}
	signed, violations, err := evaluateExtractions(NewDeriver(root), requirements)
	if err != nil {
		return nil, err
	}
	ratchet := checkExtractionRatchetAgainst(
		map[string]Extraction{},
		map[string]baselineExtraction{selftestStem: {excluded: 0, signedOff: selftestCorrectionDate}},
		true,
	)

	return []leroot.SelftestResult{
		selftestResult("extraction/inventory", inventory.Register == registerRFC2119 && inventory.KeywordSites == 2 && len(inventory.Sites) == 2,
			"the source walk did not derive two RFC 2119 sites"),
		selftestResult("extraction/artifact", parsed.Mapped() == 2 && parsed.SourceSHA == inventory.SourceSHA,
			"the authored artifact did not retain both mapped sites and its source fingerprint"),
		selftestResult("extraction/evaluation", len(violations) == 0 && len(signed) == 1,
			"a complete extraction artifact did not earn sign-off"),
		selftestResult("extraction/ratchet", len(ratchet) == 1 && strings.Contains(ratchet[0], "had an extraction sign-off at HEAD^"),
			"removing a baseline extraction sign-off did not fail the ratchet"),
	}, nil
}

func extractionSelftestArtifact(inventory *Inventory) map[string]any {
	return signOffArtifact(inventory, map[string]string{
		"2:1": selftestRIDSend,
		"2:2": selftestRIDDrop,
	})
}

// signOffArtifact answers the extraction artifact that signs inventory off:
// every section walked, each site in mapped (keyed by site id) mapped to its
// requirement, and every other site excluded as not a requirement.
func signOffArtifact(inventory *Inventory, mapped map[string]string) map[string]any {
	sections := make([]map[string]any, 0, len(inventory.Sections))
	for _, section := range inventory.Sections {
		sections = append(sections, map[string]any{
			"id": section.ID, keySites: section.Sites, keyDisposition: dispositionWalked,
		})
	}
	sites := make([]map[string]any, 0, len(inventory.Sites))
	for _, site := range inventory.Sites {
		entry := map[string]any{
			"id": site.ID, keyQuote: site.Quote,
			keyDisposition:  DispositionExcluded,
			"excluded-kind": "not-a-requirement",
			keyReason:       "the fixture did not declare this site",
		}
		if mappedTo := mapped[site.ID]; mappedTo != "" {
			entry = map[string]any{
				"id": site.ID, keyQuote: site.Quote,
				keyDisposition: DispositionMapped, "mapped-to": mappedTo,
			}
		}
		sites = append(sites, entry)
	}
	return map[string]any{
		keySchemaVersion: extractionSchemaVersion,
		keyStem:          inventory.Stem,
		"register":       inventory.Register,
		"source-path":    inventory.SourcePath,
		"source-sha":     inventory.SourceSHA,
		keySignedOff:     selftestCorrectionDate,
		keyReviewer:      "RFC selftest",
		"sections":       sections,
		keySites:         sites,
	}
}

func runRenderSelftest() ([]leroot.SelftestResult, error) {
	root, err := newSelftestTree("rfc-selftest-render-", map[string]string{
		selftestWorkflowRel: selftestWorkflow,

		selftestSummaryRel:            selftestSummary,
		selftestSourceRel:             selftestRFCSource,
		"docs/features/rfc-status.md": "| RFC 9999 | Widgets | Partial | selftest | one MUST gap |\n",
	})
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(root) //nolint:errcheck // temporary fixture checkout

	first, err := IndexUpdate(root)
	if err != nil {
		return nil, err
	}
	indexPath := filepath.Join(root, filepath.FromSlash(ledgerRel))
	shardPath := filepath.Join(root, filepath.FromSlash(shardRel(selftestStem)))
	indexBody, err := os.ReadFile(indexPath) // #nosec G304 -- path is constructed inside the temporary selftest fixture
	if err != nil {
		return nil, err
	}
	shardBody, err := os.ReadFile(shardPath) // #nosec G304 -- path is constructed inside the temporary selftest fixture
	if err != nil {
		return nil, err
	}

	if err := writeSelftestFiles(root, map[string]string{"standards/rfc/requirements/orphan.md": "generated orphan\n"}); err != nil {
		return nil, err
	}
	second, err := IndexUpdate(root)
	if err != nil {
		return nil, err
	}
	_, prunedErr := os.Stat(filepath.Join(root, "standards", "rfc", "requirements", "orphan.md"))

	if err := writeSelftestFiles(root, map[string]string{
		"standards/rfc/requirements/kept-on-refusal.md": "must survive\n",
		"standards/rfc/short/rfc-broken.md":             "## Compliance Checklist\n- [ ] [MUST] missing id (§2)\n",
	}); err != nil {
		return nil, err
	}
	before, err := os.ReadFile(indexPath) // #nosec G304 -- path is constructed inside the temporary selftest fixture
	if err != nil {
		return nil, err
	}
	_, refusal := IndexUpdate(root)
	after, readErr := os.ReadFile(indexPath) // #nosec G304 -- path is constructed inside the temporary selftest fixture
	if readErr != nil {
		return nil, readErr
	}
	_, keptErr := os.Stat(filepath.Join(root, "standards", "rfc", "requirements", "kept-on-refusal.md"))

	written := first.Ledger == ledgerRel && first.Shards == 1
	written = written && strings.Contains(string(indexBody), "# RFC Requirement Ledger")
	written = written && strings.Contains(string(shardBody), selftestRIDSend)
	pruned := len(second.Deleted) == 1 && second.Deleted[0] == "orphan" && os.IsNotExist(prunedErr)
	refused := refusal != nil && bytes.Equal(before, after) && keptErr == nil

	return []leroot.SelftestResult{
		selftestResult("render/pages", written,
			"the index and per-RFC shard were not produced from the shared render input"),
		selftestResult("render/generated-ownership", pruned,
			"the writer did not remove exactly the generated orphan shard"),
		selftestResult("render/write-refusal", refused,
			"a malformed summary changed a generated page or pruned an owned file"),
	}, nil
}

func marshalSelftestJSON(document any) (string, error) {
	body, err := json.MarshalIndent(document, "", "  ")
	if err != nil {
		return "", err
	}
	var out textbuf.Buffer
	return out.Str(string(body)).Byte('\n').String(), nil
}

// discriminationRouteRatchetSelftestRows proves the change-scoped route ratchet
// and mutant-downgrade guard inside `./le rfc selftest` without invoking git or
// external binaries:
//   - a new revert on a mutatable Go unit carrier is refused naming mutant;
//   - a new revert on a .ci carrier or an unmutatable Go unit producer
//     (//go:build, _linux.go, .gomuignore) is admitted;
//   - downgrading a HEAD^ mutant record to revert is refused;
//   - an untouched grandfathered revert matching HEAD^ stays admitted.
func discriminationRouteRatchetSelftestRows() ([]leroot.SelftestResult, error) {
	requirements, err := ParseSummaryText(selftestSummary, selftestStem, selftestSummaryRel, registerByNumber(selftestStem))
	if err != nil {
		return nil, err
	}
	const (
		linuxPath   = "internal/sample/widget_linux.go"
		taggedPath  = "internal/sample/widget_tagged.go"
		ignoredPath = "internal/ignored/widget.go"
	)
	files := selftestDiscriminationSources()
	files[linuxPath] = "package sample\n\nfunc SendLinux() int { return 1 }\n"
	files[taggedPath] = "//go:build ze_custom\n\npackage sample\n\nfunc SendTagged() int { return 1 }\n"
	files[ignoredPath] = "package ignored\n\nfunc SendIgnored() int { return 1 }\n"
	files[".gomuignore"] = "internal/ignored/\n"
	reader := newTextReader(files)
	index := newScopeIndex()
	table := selftestCarriers()

	makeRevertVerdict := func(unit, producer, citation string) *DiscriminationVerdict {
		return &DiscriminationVerdict{
			State: ProofVerified,
			Record: DiscriminationRecord{
				RID: selftestRIDSend, Polarity: PolarityPositive,
				Unit: unit, UnitSHA: "0123456789abcdef", ClaimSHA: "fedcba9876543210",
				Route: RouteRevert, Producer: producer, Break: selftestBreak,
				Citation: citation, Source: selftestDiscriminationRel,
			},
		}
	}
	run := func(verdict *DiscriminationVerdict, prior map[Cover]DiscriminationRecord) []string {
		return checkDiscriminationRatchet(discriminationInput{
			Verdicts:          []DiscriminationVerdict{*verdict},
			Requirements:      requirements,
			Carriers:          table,
			Sources:           reader,
			Index:             index,
			PriorRecords:      prior,
			PriorRecordsKnown: true,
		})
	}

	emptyPrior := map[Cover]DiscriminationRecord{}
	unitRevert := makeRevertVerdict(selftestDiscriminationUnit, selftestProducerUnit, "")
	refusedMutatable := run(unitRevert, emptyPrior)

	ciRevert := makeRevertVerdict(selftestCIPath, selftestProducerUnit, selftestCIDirective)
	admittedCI := run(ciRevert, emptyPrior)
	admittedLinux := run(makeRevertVerdict(selftestDiscriminationUnit, linuxPath+"::SendLinux", ""), emptyPrior)
	admittedTagged := run(makeRevertVerdict(selftestDiscriminationUnit, taggedPath+"::SendTagged", ""), emptyPrior)
	admittedIgnored := run(makeRevertVerdict(selftestDiscriminationUnit, ignoredPath+"::SendIgnored", ""), emptyPrior)

	priorMutant := map[Cover]DiscriminationRecord{
		unitRevert.Record.Cover(): {
			RID: selftestRIDSend, Polarity: PolarityPositive,
			Unit: selftestDiscriminationUnit, Route: RouteMutant,
			Producer: selftestProducerUnit, Break: selftestBreak,
		},
	}
	downgraded := run(unitRevert, priorMutant)

	priorRevert := map[Cover]DiscriminationRecord{
		unitRevert.Record.Cover(): unitRevert.Record,
	}
	grandfathered := run(unitRevert, priorRevert)

	return []leroot.SelftestResult{
		selftestResult("discrimination/route-ratchet-refuses-mutatable-unit-revert",
			len(refusedMutatable) == 1 &&
				strings.Contains(refusedMutatable[0], RouteMutant) &&
				strings.Contains(refusedMutatable[0], "./le rfc discriminate id "+selftestRIDSend+" report <gomu.json>"),
			"a new revert proof on a mutatable Go unit carrier was not refused naming the mutant route"),
		selftestResult("discrimination/route-ratchet-admits-non-unit-and-unmutatable-revert",
			len(admittedCI) == 0 && len(admittedLinux) == 0 && len(admittedTagged) == 0 && len(admittedIgnored) == 0,
			"a .ci revert proof or an unmutatable-producer unit revert was refused by the route ratchet"),
		selftestResult("discrimination/route-ratchet-refuses-mutant-downgrade",
			len(downgraded) == 1 &&
				strings.Contains(downgraded[0], RouteMutant) &&
				strings.Contains(downgraded[0], RouteRevert),
			"downgrading a HEAD^ mutant record to revert was allowed"),
		selftestResult("discrimination/route-ratchet-grandfathers-untouched-revert",
			len(grandfathered) == 0,
			"an untouched grandfathered revert record matching HEAD^ was refused"),
	}, nil
}
