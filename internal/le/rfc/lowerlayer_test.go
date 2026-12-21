// VALIDATES: the {lower-layer} annotation kind -- its format, the producer its
// reason must name, its place inside the gated denominator and outside the
// proven numerator, and its inability to take a {gap}'s slot.
// PREVENTS: a second {not-applicable}. That kind says "this never bound Ze" and
// nothing in the tree can contradict it; this one says "a layer under Ze does
// it, and THIS function installs into that layer", which the gate goes and
// checks. Drop the producer demand and the difference is gone.

package rfc

import (
	"strings"
	"testing"
)

// lowerLayerLine is one well-formed {lower-layer} checklist line.
const lowerLayerLine = "- [ ] [RFC9999-2-1] [MUST] The RESERVED field MUST be set to zero (§2) " +
	"{lower-layer: Linux XFRM; internal/plugins/ospf/ipsec_install.go::buildIPsecSA installs " +
	"the AH SA and the kernel builds every AH header, so no value Ze writes decides this field}"

func TestALowerLayerAnnotationCarriesItsLayerAndItsProducer(t *testing.T) {
	req, err := oneLine(t, lowerLayerLine)
	if err != nil {
		t.Fatalf("a well-formed lower-layer annotation: %v", err)
	}
	if req.Annotation == nil || req.Annotation.Kind != AnnotationLowerLayer {
		t.Fatalf("the annotation was lost: %+v", req.Annotation)
	}
	if req.Annotation.Layer != "Linux XFRM" {
		t.Errorf("layer: %q, want %q", req.Annotation.Layer, "Linux XFRM")
	}
	want := "internal/plugins/ospf/ipsec_install.go::buildIPsecSA"
	if req.Annotation.Producer != want {
		t.Errorf("producer: %q, want %q", req.Annotation.Producer, want)
	}
	// Reason keeps the whole body, so a renderer that knows only `{kind} reason`
	// still publishes the layer and the producer.
	if !strings.HasPrefix(req.Annotation.Reason, "Linux XFRM; ") ||
		!strings.Contains(req.Annotation.Reason, want) {
		t.Errorf("reason: %q, want the layer and the producer", req.Annotation.Reason)
	}
	if strings.Contains(req.Text, "{") {
		t.Errorf("the marker was left inside the requirement text: %q", req.Text)
	}
	if req.Section != "2" {
		t.Errorf("the marker moved the anchor: %q", req.Section)
	}
}

// TestALowerLayerReasonIsRefusedWithoutBothFacts drives the two halves of the
// format apart, because a reason naming a layer and no producer is exactly the
// assertable claim this kind may not become.
func TestALowerLayerReasonIsRefusedWithoutBothFacts(t *testing.T) {
	cases := []struct {
		name, body, refused string
	}{
		{
			name:    "a layer and prose, but no producer",
			body:    "{lower-layer: Linux XFRM; the kernel builds every AH header}",
			refused: "names no producer",
		},
		{
			name:    "a producer with no layer before it",
			body:    "{lower-layer: internal/plugins/ospf/ipsec_install.go::buildIPsecSA installs the SA}",
			refused: "needs the layer that performs the behavior",
		},
		{
			name:    "a layer with nothing after it",
			body:    "{lower-layer: Linux XFRM;}",
			refused: "needs the layer that performs the behavior",
		},
		{
			name: "a test named as the producer",
			body: "{lower-layer: Linux XFRM; internal/plugins/ospf/ipsec_install_test.go::TestBuildIPsecSA " +
				"proves the SA Ze installs}",
			refused: "installs nothing into Linux XFRM",
		},
		{
			name: "a producer naming no symbol",
			body: "{lower-layer: Linux XFRM; internal/plugins/ospf/ipsec_install.go installs " +
				"the SA the kernel then uses}",
			refused: "names no producer",
		},
	}
	for _, one := range cases {
		t.Run(one.name, func(t *testing.T) {
			_, err := oneLine(t, "- [ ] [RFC9999-2-1] [MUST] A speaker MUST send it (§2) "+one.body)
			if err == nil {
				t.Fatalf("%s parsed, want a refusal", one.body)
			}
			if !strings.Contains(err.Error(), one.refused) {
				t.Errorf("refusal %q does not say %q", err.Error(), one.refused)
			}
			if !strings.Contains(err.Error(), "Format: {lower-layer:") {
				t.Errorf("refusal %q shows the author no format", err.Error())
			}
		})
	}
}

// TestALowerLayerAnnotationCannotDisplaceAGap holds the property the note above
// SupersededKind records: a way OUT of the gated population must not be
// creatable by adding a marker beside the one already there.
//
// The kind sits in the coverage register, where one line carries one
// disposition, so a {gap} and a {lower-layer} on one line is a contradiction
// the parser refuses. Had it been a composing marker instead, writing it beside
// a gap would have silently retired the gap.
func TestALowerLayerAnnotationCannotDisplaceAGap(t *testing.T) {
	const producer = "internal/plugins/ospf/ipsec_install.go::buildIPsecSA"
	for _, line := range []string{
		"- [ ] [RFC9999-2-1] [MUST] A speaker MUST send it (§2) {gap: no producer yet} " +
			"{lower-layer: Linux XFRM; " + producer + " installs the SA}",
		"- [ ] [RFC9999-2-1] [MUST] A speaker MUST send it (§2) " +
			"{lower-layer: Linux XFRM; " + producer + " installs the SA} {gap: no producer yet}",
	} {
		req, err := oneLine(t, line)
		if err == nil {
			t.Fatalf("a line carrying both annotations parsed as %+v, want a refusal", req.Annotation)
		}
		if !strings.Contains(err.Error(), "two coverage annotations on one line") {
			t.Errorf("refusal %q does not name the collision", err.Error())
		}
	}
}

// TestALowerLayerRequirementIsAnnotatedAndNotProven runs the same corpus twice,
// once with the annotation and once without it, and demands the published
// proven percentage be identical.
//
// The requirement is MET, by a layer under Ze, and it is not proven BY ZE. So
// it stays in the MUST rows Ze and the OS owe both times, moving from Ze gap to
// the OS sections, and in Ze proven neither time: annotating a row may not move the
// published percentage by a point, which is what would happen if the kind's
// declared traits let a verified record prove it. The annotated corpus carries
// a record on that row to show it does not.
func TestALowerLayerRequirementIsAnnotatedAndNotProven(t *testing.T) {
	metas := map[string]Meta{"rfc1": {Enrolment: enrolmentEnrolled, Implementation: implementationZe, Aggregate: "bgp-core", Row: true}}
	tags := []Tag{
		{RID: "RFC1-1-1", Polarity: PolarityPositive, File: "a_test.go"},
		{RID: "RFC1-1-1", Polarity: PolarityNegative, File: "a_test.go"},
	}
	bare := []Requirement{
		{RFC: "rfc1", RID: "RFC1-1-1", Level: levelMust},
		{RFC: "rfc1", RID: "RFC1-1-2", Level: levelMust},
	}
	annotated := []Requirement{
		{RFC: "rfc1", RID: "RFC1-1-1", Level: levelMust},
		{RFC: "rfc1", RID: "RFC1-1-2", Level: levelMust, Annotation: &Annotation{
			Kind: AnnotationLowerLayer, Layer: "Linux XFRM",
			Producer: "internal/plugins/ospf/ipsec_install.go::buildIPsecSA",
			Reason:   "the kernel performs it",
		}},
	}

	rows := CoverageRows(annotated, tags, nil)
	if len(rows) != 1 {
		t.Fatalf("CoverageRows answered %d rows, want 1", len(rows))
	}
	row := rows[0]
	if row.Annotated != 1 {
		t.Errorf("Annotated = %d, want 1: a lower-layer requirement is annotated", row.Annotated)
	}
	if row.Both != 1 || row.One != 0 || row.Missing != 0 {
		t.Errorf("both=%d one=%d missing=%d, want the annotated requirement in none of them",
			row.Both, row.One, row.Missing)
	}
	if row.Gated != 2 {
		t.Errorf("Gated = %d, want 2: the annotation does not leave the population", row.Gated)
	}

	before, err := sectionsOver(t, metas, bare, map[string]bool{"rfc1": true}, map[string]bool{"RFC1-1-1": true})
	if err != nil {
		t.Fatalf("ImplementedSectionsOf over the bare corpus: %v", err)
	}
	after, err := sectionsOver(t, metas, annotated, map[string]bool{"rfc1": true}, map[string]bool{"RFC1-1-1": true, "RFC1-1-2": true})
	if err != nil {
		t.Fatalf("ImplementedSectionsOf over the annotated corpus: %v", err)
	}
	if after.ProvenPercent() != before.ProvenPercent() {
		t.Errorf("the published percentage moved when a requirement gained {lower-layer}: %s%%, was %s%%",
			after.ProvenPercent(), before.ProvenPercent())
	}
	must := after.Sections.Must
	if must.ZeProven != 1 || must.Kept != 2 || before.Sections.Must.Kept != 2 {
		t.Errorf("Ze proven=%d Kept=%d (bare Kept=%d), want 1 of 2 both times: met below Ze is not proven by Ze",
			must.ZeProven, must.Kept, before.Sections.Must.Kept)
	}
	// The record alone verifies nothing of the OS: no tagged unit of the
	// layer below stands behind it here, so the row is an OS testing gap.
	if must.OSGap != 1 || must.OSVerified != 0 ||
		must.ProofPending != 0 || must.ExclusionUnchecked != 0 || must.NotAssessed != 0 || must.NotBuilt != 0 ||
		must.NotOwed != 0 {
		t.Errorf("MUST sections = %+v, want OS gap 1 and no other open or not-owed row: the row performed by "+
			"the OS, owed by the stack", must)
	}
}

// TestALowerLayerRowAcceptsATaggedTest checks AC-3 on the gate. Goal: a test
// tagged on a {lower-layer} row is the test of the OS behavior on the state Ze
// installs, which the owner rule asks for, so evaluate does not refuse the
// annotation as stale; a positive tag makes the row OS verified. Method:
// the row with one tagged test, and the same row untagged, each through
// evaluate: neither raises a finding, because an untested row is an OS testing
// gap the figures count, not a refusal.
func TestALowerLayerRowAcceptsATaggedTest(t *testing.T) {
	requirements := []Requirement{{RFC: "rfc1", RID: "RFC1-1-1", Level: levelMust,
		Source: "standards/rfc/short/rfc1.md", Line: 7, Annotation: &Annotation{
			Kind: AnnotationLowerLayer, Layer: "Linux XFRM",
			Producer: "internal/plugins/ospf/ipsec_install.go::buildIPsecSA",
			Reason:   "the kernel performs it",
		}}}
	tags := []Tag{{RID: "RFC1-1-1", Polarity: PolarityPositive, File: "a_test.go", Line: 3}}

	if findings := evaluate(requirements, tags, map[string]bool{"rfc1": true}); len(findings) != 0 {
		t.Errorf("a tagged lower-layer row raised findings: %+v", findings)
	}
	if findings := evaluate(requirements, nil, map[string]bool{"rfc1": true}); len(findings) != 0 {
		t.Errorf("an untagged lower-layer row raised findings: %+v", findings)
	}
}

// VALIDATES: an `enforced` verdict over a {lower-layer} row needs a positive
// test alone, by the ruling of 2026-12-21 (plan/records/
// ruling-positive-test-proves-lower-layer-requirement.md), and every other row
// keeps the demand for both polarities.
// PREVENTS: the audit gate refusing a row the figures count as OS verified, and
// the exception reaching a row Ze's own code performs.
//
// Method: one complete `enforced` verdict through verdictClaims, and the same
// row and tags through polarityCovered, over each annotation and tag set. The
// two answers must agree, because the audit rollup publishes what the schema
// accepts.
func TestAnEnforcedVerdictOverALowerLayerRowNeedsAPositiveTestAlone(t *testing.T) {
	const rid = "RFC1-1-1"
	positive := Tag{RID: rid, Polarity: PolarityPositive, File: "a_test.go"}
	negative := Tag{RID: rid, Polarity: PolarityNegative, File: "a_test.go"}
	verdict := map[string]any{"verdict": VerdictEnforced, "note": "read",
		fingerprintTests: map[string]any{"a_test.go::TestA": "sha"}}
	lower := lowerLayerRow(rid)
	bare := Requirement{RFC: "rfc1", RID: rid, Level: levelMust}
	rollup := Requirement{RFC: "rfc1", RID: rid, Level: levelMust, Annotation: &Annotation{Kind: AnnotationRollup}}

	cases := []struct {
		name    string
		req     Requirement
		tags    []Tag
		missing string
	}{
		{"lower-layer with a positive test alone", lower, []Tag{positive}, ""},
		{"lower-layer with both", lower, []Tag{positive, negative}, ""},
		{"lower-layer with a negative test alone", lower, []Tag{negative}, "has no positive test (only negative)"},
		{"lower-layer with no tag", lower, nil, "has no positive test (only none)"},
		{"a row Ze performs with a positive test alone", bare, []Tag{positive}, "has no negative test (only positive)"},
		{"another annotation with a positive test alone", rollup, []Tag{positive}, "has no negative test (only positive)"},
	}
	for _, one := range cases {
		t.Run(one.name, func(t *testing.T) {
			errs := verdictClaims("rfc1", rid, verdict, one.req, one.tags)
			if covered := polarityCovered(one.req, one.tags); covered != (one.missing == "") {
				t.Errorf("polarityCovered = %v, and the audit gate answered %v", covered, errs)
			}
			if one.missing == "" {
				if len(errs) != 0 {
					t.Fatalf("the verdict was refused: %v", errs)
				}
				return
			}
			if len(errs) != 1 || !strings.Contains(errs[0], one.missing) {
				t.Fatalf("want one refusal saying %q, got %v", one.missing, errs)
			}
		})
	}
}

// VALIDATES: the coverage ratchet lets a row that was {lower-layer} at HEAD^,
// and still is, lose its negative test, and refuses every other lost polarity.
// PREVENTS: annotating a row Ze performs {lower-layer} becoming a way to drop
// its negative test, a {lower-layer} row losing the test that proves it, and a
// negative test a recorded break proved leaving with the rest.
//
// Method: a row holding both polarities at HEAD, through heldOwed and
// checkCoverageRatchet, with the tags, the HEAD^ fingerprint and the records at
// HEAD varied.
func TestTheCoverageRatchetAsksALowerLayerRowForItsPositiveTestAlone(t *testing.T) {
	const rid = "RFC1-1-1"
	row := lowerLayerRow(rid)
	bare := Requirement{RFC: "rfc1", RID: rid, Level: levelMust}
	positiveCover := Cover{RID: rid, Polarity: PolarityPositive, Unit: "a_test.go::TestA"}
	negativeCover := Cover{RID: rid, Polarity: PolarityNegative, Unit: "a_test.go::TestB"}
	held := map[Cover][]Tag{positiveCover: nil, negativeCover: nil}
	before := lowerLayerRow(rid)
	before.Annotation.Reason += ", and more"
	reworded := map[string]string{rid: evidenceFingerprint(&before)}
	positive := []Tag{{RID: rid, Polarity: PolarityPositive, File: "a_test.go"}}
	negative := []Tag{{RID: rid, Polarity: PolarityNegative, File: "a_test.go"}}
	same := map[string]string{rid: evidenceFingerprint(&row)}
	unannotated := map[string]string{rid: ""}
	enrolled := map[string]bool{"rfc1": true}

	cases := []struct {
		name   string
		req    Requirement
		tags   []Tag
		prints map[string]string
		proven map[Cover]bool
		lost   string
	}{
		{"a lower-layer row loses its negative", row, positive, same, nil, ""},
		{"a lower-layer row loses its positive", row, negative, same, nil, "the positive test(s)"},
		{"a row newly annotated lower-layer loses its negative", row, positive, unannotated, nil, "the negative test(s)"},
		{"a row whose annotation was reworded loses its negative", row, positive, reworded, nil, "the negative test(s)"},
		{"a row HEAD^ does not hold loses its negative", row, positive, nil, nil, "the negative test(s)"},
		{"a row Ze performs loses its negative", bare, positive, unannotated, nil, "the negative test(s)"},
		{"a lower-layer row loses a negative a break proved", row, positive, same,
			map[Cover]bool{negativeCover: true}, "the negative test(s)"},
		{"a lower-layer row loses a negative an escape covered", row, positive, same,
			map[Cover]bool{negativeCover: false}, ""},
		{"a lower-layer row loses a negative beside a proven positive", row, positive, same,
			map[Cover]bool{positiveCover: true}, ""},
	}
	for _, one := range cases {
		t.Run(one.name, func(t *testing.T) {
			requirements := []Requirement{one.req}
			errs := checkCoverageRatchet(requirements, one.tags, enrolled,
				heldOwed(held, requirements, one.prints, one.proven), enrolled, nil)
			if one.lost == "" {
				if len(errs) != 0 {
					t.Fatalf("the ratchet refused it: %v", errs)
				}
				return
			}
			if len(errs) != 1 || !strings.Contains(errs[0], one.lost) {
				t.Fatalf("want one refusal naming %q, got %v", one.lost, errs)
			}
		})
	}
}

// lowerLayerFixtureSummary is checkFixtureTree's summary with its one row
// annotated {lower-layer}.
const lowerLayerFixtureSummary = "# RFC 9999\n\n" + selftestMeta + "\n## Compliance Checklist\n\n" +
	"- [ ] [" + selftestRIDSend + "] [MUST] A speaker MUST send the widget (§2) {lower-layer: Linux; " +
	selftestProducerUnit + " installs the state and the kernel sends the widget}\n"

// VALIDATES: `./le rfc check` hands the coverage ratchet the right revision of
// each input: the tags and the proof records of HEAD, and the row's annotation
// of HEAD^.
// PREVENTS: a commit that annotates a row {lower-layer} freeing its negative
// test, and a proven negative test leaving with its record.
//
// Method: a base commit, a tip commit, and a working tree that drops the
// negative tag, through Check. Each refused case turns green when check reads
// one input at the other revision, or does not read it.
func TestCheckJudgesALostNegativeAgainstTheRightRevision(t *testing.T) {
	const positiveOnly = "# RFC requirement: " + selftestRIDSend + " positive -- the daemon sends\n" +
		"# the widget when it is asked for one.\n" + selftestCIDirective + "\n"
	annotated := func(files map[string]string) map[string]string {
		files[selftestSummaryRel] = lowerLayerFixtureSummary
		return files
	}
	baseWithoutNegative := fixtureCorpus()
	baseWithoutNegative[selftestCIPath] = positiveOnly

	proven := fixtureCorpus()
	putDiscrimination(t, proven, sealFixture(t, proven, &DiscriminationRecord{
		RID: selftestRIDSend, Polarity: PolarityNegative,
		Unit: selftestCIPath, Route: RouteRevert, Citation: selftestCIDirective,
		Producer: selftestProducerUnit, Break: selftestBreak,
	}))
	tipWithRecord := map[string]string{selftestDiscriminationRel: proven[selftestDiscriminationRel]}

	dropped := map[string]string{selftestCIPath: positiveOnly}
	for _, one := range []struct {
		name               string
		base, tip, working map[string]string
		refused            bool
	}{
		{"annotated in the base commit", annotated(fixtureCorpus()), fixtureCorpusNudge(), dropped, false},
		{"annotated by the tip commit", fixtureCorpus(), annotated(fixtureCorpusNudge()), dropped, true},
		{"negative added by the tip commit", baseWithoutNegative, map[string]string{selftestCIPath: fixtureWidgetCI}, dropped, true},
		{"negative proven by the tip commit", annotated(fixtureCorpus()), tipWithRecord,
			map[string]string{selftestCIPath: positiveOnly, selftestDiscriminationRel: fixtureRemoved}, true},
	} {
		t.Run(one.name, func(t *testing.T) {
			report, _ := Check(commitFixtureTip(t, one.base, one.tip, one.working), nil)
			if report.CannotRun != "" {
				t.Fatalf("the check did not run: %s", report.CannotRun)
			}
			const lost = selftestRIDSend + " is no longer proven -- the negative test(s)"
			if refused := strings.Contains(strings.Join(report.Violations, "\n"), lost); refused != one.refused {
				t.Errorf("refused = %v, want %v:\n%s", refused, one.refused, report.Text())
			}
		})
	}
}

// VALIDATES: a verdict given before its row became {lower-layer} is refused
// until somebody judges the row again, in the commit that annotates the row.
// PREVENTS: an old verdict read as fresh over a row that now owes another
// proof, because the requirement fingerprint leaves this annotation out.
//
// Method: the base commit records a verdict, the tip commit annotates the row
// and keeps or rewrites the note, and the tree is judged detached.
func TestCheckRefusesAVerdictOlderThanTheLowerLayerAnnotation(t *testing.T) {
	const refusal = selftestRIDSend + " became {lower-layer} since HEAD^ and keeps the 'weak' verdict"
	for _, one := range []struct {
		name    string
		tip     func(t *testing.T, document map[string]any) map[string]string
		refused bool
	}{
		{"annotated, verdict kept", func(*testing.T, map[string]any) map[string]string {
			return map[string]string{selftestSummaryRel: lowerLayerFixtureSummary}
		}, true},
		{"annotated, judged again", func(t *testing.T, document map[string]any) map[string]string {
			_, verdict := checkAuditBaselineSendVerdict(t, document)
			verdict[verdictFieldNote] = "the widget test does not watch the kernel send"
			files := checkAuditBaselineFiles(t, document)
			files[selftestSummaryRel] = lowerLayerFixtureSummary
			return files
		}, false},
		{"not annotated", func(*testing.T, map[string]any) map[string]string {
			return fixtureCorpusNudge()
		}, false},
	} {
		t.Run(one.name, func(t *testing.T) {
			report, _ := Check(checkAuditBaselineTree(t, func(document map[string]any) map[string]string {
				return one.tip(t, document)
			}), nil)
			if report.CannotRun != "" {
				t.Fatalf("the check did not run: %s", report.CannotRun)
			}
			if refused := strings.Contains(strings.Join(report.Violations, "\n"), refusal); refused != one.refused {
				t.Errorf("refused = %v, want %v:\n%s", refused, one.refused, report.Text())
			}
		})
	}
}

// VALIDATES: checkAuditLowerLayer judges a change of annotation kind alone.
// PREVENTS: a reworded reason, or a row HEAD^ does not hold, asking for a new
// judgement of every verdict over a {lower-layer} row.
//
// Method: one row and one unchanged verdict, with the HEAD^ fingerprint varied.
func TestOnlyANewLowerLayerAnnotationAsksForANewVerdict(t *testing.T) {
	const rid = "RFC1-1-1"
	row := lowerLayerRow(rid)
	reworded := lowerLayerRow(rid)
	reworded.Annotation.Reason += ", and more"
	declined := lowerLayerRow(rid)
	declined.Annotation.Kind = AnnotationNotApplicable
	verdict := map[string]any{"verdict": VerdictEnforced, verdictFieldNote: "read"}
	audits := map[string]Audit{"rfc1": {Verdicts: map[string]any{rid: verdict}}}
	baseline := map[string]map[string]map[string]any{"rfc1": {rid: verdict}}

	for _, one := range []struct {
		name    string
		prints  map[string]string
		refused int
	}{
		{"same annotation", map[string]string{rid: evidenceFingerprint(&row)}, 0},
		{"reworded reason", map[string]string{rid: evidenceFingerprint(&reworded)}, 0},
		{"row absent at HEAD^", nil, 0},
		{"no annotation at HEAD^", map[string]string{rid: ""}, 1},
		{"another kind at HEAD^", map[string]string{rid: evidenceFingerprint(&declined)}, 1},
	} {
		t.Run(one.name, func(t *testing.T) {
			errs := checkAuditLowerLayer([]Requirement{row}, map[string]bool{"rfc1": true}, audits, baseline, one.prints)
			if len(errs) != one.refused {
				t.Fatalf("answered %d refusals, want %d: %v", len(errs), one.refused, errs)
			}
		})
	}
}

// TestCheckLowerLayerProducerReadsTheTree is the check that makes the kind
// checkable rather than assertable: the named producer has to be findable, and
// a rename or a deletion under the annotation is the event it catches.
func TestCheckLowerLayerProducerReadsTheTree(t *testing.T) {
	const file = "internal/plugins/ospf/ipsec_install.go"
	source := "package ospf\n\nfunc buildIPsecSA(ifindex int) int {\n\treturn ifindex\n}\n"

	cases := []struct {
		name, producer, refused string
	}{
		{name: "a producer the tree holds", producer: file + "::buildIPsecSA"},
		{
			name: "a symbol the file no longer declares", producer: file + "::buildIPsecSAOld",
			refused: "declares no buildIPsecSAOld",
		},
		{
			name: "a file this checkout does not carry", producer: "internal/gone/away.go::buildIPsecSA",
			refused: "this checkout does not carry",
		},
		{
			// Unreachable through the parser, which refuses the line first. The
			// check still refuses it, because a guard that skips the one state
			// it exists to catch is not a guard.
			name: "an annotation carrying no producer at all", producer: "",
			refused: "names no producer",
		},
	}
	for _, one := range cases {
		t.Run(one.name, func(t *testing.T) {
			requirements := []Requirement{{RFC: "rfc1", RID: "RFC1-1-1", Level: levelMust,
				Source: "standards/rfc/short/rfc1.md", Line: 7, Annotation: &Annotation{
					Kind: AnnotationLowerLayer, Layer: "Linux XFRM",
					Producer: one.producer, Reason: one.producer + " installs the SA",
				}}}
			errs := checkLowerLayerProducer(newTextReader(map[string]string{file: source}), requirements)
			if one.refused == "" {
				if len(errs) != 0 {
					t.Fatalf("a producer the tree holds was refused: %v", errs)
				}
				return
			}
			if len(errs) != 1 {
				t.Fatalf("checkLowerLayerProducer answered %d errors, want 1: %v", len(errs), errs)
			}
			if !strings.Contains(errs[0], one.refused) {
				t.Errorf("refusal %q does not say %q", errs[0], one.refused)
			}
		})
	}
}

// TestAMethodIsAProducerToo checks the receiver form, because the function that
// installs into a layer is as often a method as a plain function: `Type.Method`
// resolves to that receiver's method, and the method expression
// `(*Type).Method` is refused naming that spelling.
func TestAMethodIsAProducerToo(t *testing.T) {
	const file = "internal/component/ike/dataplane/xfrm_linux.go"
	source := "package dataplane\n\nfunc (d *dataplane) InstallSA(p SAParams) error {\n\treturn nil\n}\n"
	requirements := []Requirement{{RFC: "rfc1", RID: "RFC1-1-1", Level: levelMust,
		Source: "standards/rfc/short/rfc1.md", Line: 7, Annotation: &Annotation{
			Kind: AnnotationLowerLayer, Layer: "Linux XFRM",
			Producer: file + "::dataplane.InstallSA",
			Reason:   file + "::dataplane.InstallSA writes the state",
		}}}
	if errs := checkLowerLayerProducer(newTextReader(map[string]string{file: source}), requirements); len(errs) != 0 {
		t.Errorf("a method producer was refused: %v", errs)
	}

	// The Go method expression is the one other spelling of the same method,
	// and it is refused naming the key spelling, so one method has one key.
	requirements[0].Annotation.Producer = file + "::(*dataplane).InstallSA"
	requirements[0].Annotation.Reason = file + "::(*dataplane).InstallSA writes the state"
	errs := checkLowerLayerProducer(newTextReader(map[string]string{file: source}), requirements)
	if len(errs) != 1 || !strings.Contains(errs[0], "write "+file+"::dataplane.InstallSA") {
		t.Errorf("the method expression was not refused naming the key spelling: %v", errs)
	}
}
