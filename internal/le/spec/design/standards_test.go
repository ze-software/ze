// VALIDATES: governing-standard derivation, Floor and Cited-Standard Lineage
// Closure checks, 3-harness standard-read judge verification (approve vs
// refuse), and carry handling of standard rows and .txt quote renames
// (spec-governing-rfc-design-gate, AC-1, AC-2, AC-3, AC-5).
// PREVENTS: protocol specs omitting governing standards or obsoleting
// replacements, judges approving without reading cited .txt sections or
// updating RFCs across Claude Code/Antigravity/Codex, and carry silently
// accepting newly added standard rows.
package specdesign_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/le/doc/readrecord"
	specdesign "github.com/ze-software/ze/internal/le/spec/design"
)

type derivedStandardRow struct {
	Publisher   string   `json:"publisher"`
	Stem        string   `json:"stem"`
	Summary     string   `json:"summary"`
	FullText    string   `json:"full-text"`
	Relation    string   `json:"relation"`
	DerivedFrom []string `json:"derived-from"`
}

type documentsStandardPayload struct {
	Spec      string               `json:"spec"`
	Standards []derivedStandardRow `json:"standards"`
	Reads     []struct {
		Document string `json:"document"`
		Section  string `json:"section"`
		Whole    bool   `json:"whole"`
		Parts    []struct {
			Offset int `json:"offset"`
			Limit  int `json:"limit"`
		} `json:"parts"`
	} `json:"reads"`
}

const (
	protoDir         = "internal/component/proto"
	protoCode        = protoDir + "/proto.go"
	protoTest        = protoDir + "/proto_test.go"
	protoReadme      = protoDir + "/README.md"
	protoDesignDoc   = "docs/architecture/proto/README.md"
	protoSpec        = "plan/release/fixes/spec-proto.md"
	protoJudgedPath  = "tmp/spec-design/judged/spec-proto.md"
	rfc4271Summary   = "standards/rfc/short/rfc4271.md"
	rfc4271Full      = "standards/rfc/full/rfc4271.txt"
	rfc7606Summary   = "standards/rfc/short/rfc7606.md"
	rfc7606Full      = "standards/rfc/full/rfc7606.txt"
	rfc8654Full      = "standards/rfc/full/rfc8654.txt"
	rfc9000Summary   = "standards/rfc/short/rfc9000.md"
	rfc9000Full      = "standards/rfc/full/rfc9000.txt"
	rfc9002Summary   = "standards/rfc/short/rfc9002.md"
	rfc9002Full      = "standards/rfc/full/rfc9002.txt"
	rfc9003Full      = "standards/rfc/full/rfc9003.txt"
	draftExampleFull = "standards/rfc/drafts/draft-ietf-idr-example.txt"
	onieSummary      = "standards/onie/short/onie-nos-interface.md"
	onieFull         = "standards/onie/full/onie-nos-interface.txt"
	grubSummary      = "standards/grub/short/grub-envblk.md"
	isoSummary       = "standards/iso/short/iso10589.md"
	declinedSummary  = "standards/rfc/declined/short/rfc9998.md"
	referenceSummary = "standards/reference/short/ref-guide.md"
)

const (
	rfc4271ChecklistLine = "[RFC4271-4.1-1] [MUST] The minimum message length is 19 octets."
	rfc7606ChecklistLine = "[RFC7606-3-1] [MUST] Treat-as-withdraw discards malformed UPDATE attributes."
	rfc9000ChecklistLine = "[RFC9000-1-1] [MUST] Legacy framing uses 16-bit lengths."
	rfc9002ChecklistLine = "[RFC9002-1-1] [MUST] Extended framing replaces RFC 9000."
	grubChecklistLine    = "[GRUB-ENVBLK-x-1] [MUST] The environment block starts with the GRUB signature."
)

const rfc4271FullText = "Network Working Group                                        Y. Rekhter\n" +
	"Request for Comments: 4271                                 January 2006\n" +
	"\n" +
	"1. Introduction\n" +
	"\n" +
	"   This document defines BGP-4.\n" +
	"\n" +
	"4.1. Message Header Format\n" +
	"\n" +
	"   Each message has a fixed-size header.\n" +
	"   The minimum length of the OPEN message is 29 octets.\n" +
	"\n" +
	"4.2. OPEN Message Format\n" +
	"\n" +
	"   After a TCP connection is established, the first message sent is OPEN.\n"

const rfc7606FullText = "Internet Engineering Task Force (IETF)                          E. Chen\n" +
	"Request for Comments: 7606                                    June 2015\n" +
	"Updates: 4271\n" +
	"\n" +
	"1. Introduction\n" +
	"\n" +
	"   Revised error handling for BGP UPDATE messages.\n" +
	"\n" +
	"3. Error Handling\n" +
	"\n" +
	"   Treat-as-withdraw MUST be used for malformed optional transitive attributes.\n" +
	"\n" +
	"4. Conclusion\n" +
	"\n" +
	"   Done.\n"

const rfc9000FullText = "Internet Engineering Task Force (IETF)                        A. Author\n" +
	"Request for Comments: 9000                                 January 2020\n" +
	"\n" +
	"1. Legacy Framing\n" +
	"\n" +
	"   Legacy framing uses 16-bit lengths.\n"

const rfc9002FullText = "Internet Engineering Task Force (IETF)                        B. Author\n" +
	"Request for Comments: 9002                                 January 2021\n" +
	"Obsoletes: 9000\n" +
	"\n" +
	"1. Extended Framing\n" +
	"\n" +
	"   Extended framing replaces RFC 9000.\n"

const rfc9003FullText = "Internet Engineering Task Force (IETF)                        C. Author\n" +
	"Request for Comments: 9003                                 January 2022\n" +
	"Obsoletes: 9002\n" +
	"\n" +
	"1. Current Framing\n" +
	"\n" +
	"   Current framing replaces RFC 9002 with 32-bit lengths.\n"

const draftExampleFullText = "Network Working Group                                        D. Author\n" +
	"Internet-Draft\n" +
	"\n" +
	"1. Overview\n" +
	"\n" +
	"   Draft overview text.\n" +
	"\n" +
	"2. Behavior\n" +
	"\n" +
	"   Strict BFD mode waits for BFD Up before sending OPEN.\n"

const onieFullText = "ONIE NOS Interface Specification\n" +
	"Line two explains the installer environment variables.\n" +
	"Line three specifies exit code zero on successful installation.\n" +
	"Line four specifies reboot cleanup.\n"

const (
	rfc4271SummaryText = "# RFC 4271\n\n## Compliance Checklist\n\n- [ ] " + rfc4271ChecklistLine + "\n"
	rfc7606SummaryText = "# RFC 7606\n\n## Compliance Checklist\n\n- [ ] " + rfc7606ChecklistLine + "\n"
	rfc9000SummaryText = "# RFC 9000\n\n## Compliance Checklist\n\n- [ ] " + rfc9000ChecklistLine + "\n"
	rfc9002SummaryText = "# RFC 9002\n\n## Compliance Checklist\n\n- [ ] " + rfc9002ChecklistLine + "\n"
	grubSummaryText    = "# GRUB Envblk\n\n## Block Format\n\nFixed 1024-byte block.\n\n## Compliance Checklist\n\n- [ ] " + grubChecklistLine + "\n"
	isoSummaryText     = "# ISO 10589\n\n## Levels\n\nIS-IS supports Level 1 and Level 2 routing domains.\n"
	onieSummaryText    = "# ONIE NOS Interface\n\n## Roles\n\nONIE runs the NOS installer image.\n"
)

func buildLongRFC8654Text() string {
	var tb textbuf.Buffer
	tb.Str("Internet Engineering Task Force (IETF)                        R. Bush\n").
		Str("Request for Comments: 8654                                  July 2019\n").
		Str("Updates: 4271\n\n").
		Str("1. Introduction\n\n").
		Str("   Extended BGP message size raises the limit to 65535 octets.\n")
	for lineNum := 8; lineNum <= 240; lineNum++ {
		tb.Str("   Extended message body line ").Int(int64(lineNum)).Byte('\n')
	}
	return tb.String()
}

func protoSpecText(scopeRow, extraRows string) string {
	var tb textbuf.Buffer
	tb.Str("# Spec: proto\n\n| Field | Value |\n|-------|-------|\n| Status | design |\n")
	if scopeRow != "" {
		tb.Str("| Scope | ").Str(scopeRow).Str(" |\n")
	}
	tb.Str("| Priority | P2 |\n| Updated | 2026-12-13 |\n\n## Task\n\nUpdate protocol handling.\n\n").
		Str("## Acceptance Criteria\n\n| AC ID | Input | Expected |\n|---|---|---|\n| AC-1 | frame | validated |\n\n").
		Str("## Subsystems changed\n- `").Str(protoDir).Str("` - protocol state\n\n").
		Str("## Design documents\n\n| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |\n").
		Str("|---|---|---|---|---|---|\n").
		Str(widgetDoorRow).
		Str(extraRows).
		Str("\n## Design presentation\n\n### What changes\n\nUpdates protocol framing.\n\n").
		Str("### Before and after\n\nBefore: old framing. After: new framing.\n\n").
		Str("### Alternatives set aside\n\nSkipping validation.\n\n").
		Str("### Documents departed from\n\nnone\n\n").
		Str("### Choices for Thomas\n\nNone.\n\n").
		Str("## Implementation Steps\n\n1. Update proto.\n")
	return tb.String()
}

func setupProtoFixture(t *testing.T, specBody string) string {
	t.Helper()
	root := widgetRoot(t)
	gitInit(t, root)
	writeTree(t, root, map[string]string{
		protoCode: "// Design: " + protoDesignDoc + " -- proto\n\npackage proto\n",
		protoTest: "package proto\n\n// RFC requirement: RFC4271-4.1-1 positive -- accepts valid message header\nfunc TestProto() {}\n",
		protoReadme: "# Proto (" + protoDir + ")\n\nOwns proto.\n\n" +
			"## Primary design document (read first)\n\n- `" + protoDesignDoc + "`\n\n" +
			"## What to read before editing\n\n| Document | Why |\n|---|---|\n" +
			"| `" + onieSummary + "` | installer contract |\n" +
			"| `" + declinedSummary + "` | declined historical doc |\n" +
			"| `" + referenceSummary + "` | non-normative reference |\n\n" +
			"## Packages here\n\n- `" + protoDir + "` - proto\n",
		protoDesignDoc:   "# Proto Architecture\n\nProtocol design with no decision table.\n",
		rfc4271Summary:   rfc4271SummaryText,
		rfc4271Full:      rfc4271FullText,
		rfc7606Summary:   rfc7606SummaryText,
		rfc7606Full:      rfc7606FullText,
		rfc8654Full:      buildLongRFC8654Text(),
		rfc9000Summary:   rfc9000SummaryText,
		rfc9000Full:      rfc9000FullText,
		rfc9002Summary:   rfc9002SummaryText,
		rfc9002Full:      rfc9002FullText,
		rfc9003Full:      rfc9003FullText,
		draftExampleFull: draftExampleFullText,
		onieSummary:      onieSummaryText,
		onieFull:         onieFullText,
		grubSummary:      grubSummaryText,
		isoSummary:       isoSummaryText,
		declinedSummary:  "# Declined RFC 9998\n",
		referenceSummary: "# Reference Guide\n",
		protoSpec:        specBody,
	})
	gitAdd(t, root, protoCode, protoTest, protoReadme, protoDesignDoc)
	return root
}

func runProtoCheckWithJudge(t *testing.T, root, specBody string) (string, int) {
	t.Helper()
	writeTree(t, root, map[string]string{
		protoSpec: specBody,
		protoJudgedPath: "Spec: spec-proto.md\nDigest: " + specdesign.DesignDigest(specBody) +
			"\nVerdict: approve\nSentence: every verdict holds\nJudge: judge-session+judge-agent\nDate: 2026-12-13\n",
	})
	var answer any
	var code int
	stderr := captureStderr(t, func() {
		answer, code = specdesign.Answer([]string{"check", "spec", protoSpec})
	})
	if rendered, ok := answer.(interface{ Text() string }); ok {
		return rendered.Text() + stderr, code
	}
	return answerText(t, answer) + stderr, code
}

func runProtoJudge(t *testing.T, verdict, reason string) (string, int) {
	t.Helper()
	var answer any
	var code int
	stderr := captureStderr(t, func() {
		answer, code = specdesign.Answer([]string{"judge", "spec", protoSpec, "verdict", verdict, "reason", reason})
	})
	return answerText(t, answer) + stderr, code
}

// TestDesignDocumentsDerivesGoverningStandardsAndLineage validates AC-1 and AC-5:
// deriving governing standards and transitive lineage in-process without
// standards/rfc/graph.tsv on disk, while keeping non-protocol output identical.
func TestDesignDocumentsDerivesGoverningStandardsAndLineage(t *testing.T) {
	t.Run("non-protocol fixture keeps byte-identical text and omits standards", func(t *testing.T) {
		root := widgetRoot(t)
		writeTree(t, root, map[string]string{widgetSpec: completeSpecText})
		useJudge(t, "judge-agent")

		person, published := documentsText(t)
		if strings.Contains(published, `"standards"`) {
			t.Errorf("non-protocol documents JSON included standards field:\n%s", published)
		}
		if strings.Contains(person, "governing standards") {
			t.Errorf("non-protocol documents text included governing standards block:\n%s", person)
		}
		requireContains(t, "non-protocol text", person,
			widgetSpec+": 2 design pages, 1 decision rows owe a verdict in ## Design documents",
			widgetDecisionsRead,
		)
	})

	t.Run("protocol subsystem derives tags, README standards, and lineage with graph.tsv absent", func(t *testing.T) {
		rfc4271Row := "| `" + rfc4271Summary + "` | Compliance Checklist | tag in `" + protoTest + "` | \"" +
			rfc4271ChecklistLine + "\" | agrees | Header check enforces 19-octet floor |\n"
		root := setupProtoFixture(t, protoSpecText("protocol", rfc4271Row))
		useJudge(t, "judge-agent")
		requireAbsent(t, root, "standards/rfc/graph.tsv")

		answer, code := specdesign.Answer([]string{"documents", "spec", protoSpec})
		if code != 0 {
			t.Fatalf("documents answered (%#v, %d), want exit 0", answer, code)
		}
		raw := answerText(t, answer)
		var payload documentsStandardPayload
		if err := json.Unmarshal([]byte(raw), &payload); err != nil {
			t.Fatalf("unmarshal documents JSON: %v\n%s", err, raw)
		}

		byStem := map[string]derivedStandardRow{}
		for _, std := range payload.Standards {
			byStem[std.Stem] = std
		}
		wantDirect, ok := byStem["rfc4271"]
		if !ok {
			t.Fatalf("missing direct rfc4271 in %+v", payload.Standards)
		}
		if wantDirect.Relation != "direct" || wantDirect.Summary != rfc4271Summary || wantDirect.FullText != rfc4271Full {
			t.Errorf("rfc4271 = %+v, want direct with summary and full-text", wantDirect)
		}
		want7606, ok := byStem["rfc7606"]
		if !ok || want7606.Relation != "updates" || want7606.Summary != rfc7606Summary || want7606.FullText != rfc7606Full {
			t.Errorf("rfc7606 = %+v, want updates with summary and full-text", want7606)
		}
		want8654, ok := byStem["rfc8654"]
		if !ok || want8654.Relation != "updates" || want8654.Summary != "" || want8654.FullText != rfc8654Full {
			t.Errorf("rfc8654 = %+v, want updates with empty summary and full-text", want8654)
		}
		wantOnie, ok := byStem["onie-nos-interface"]
		if !ok || wantOnie.Publisher != "onie" || wantOnie.Relation != "direct" || wantOnie.Summary != onieSummary {
			t.Errorf("onie-nos-interface = %+v, want direct onie publisher standard", wantOnie)
		}
		if _, leaked := byStem["rfc9998"]; leaked {
			t.Errorf("declined standard rfc9998 leaked into derived standards: %+v", payload.Standards)
		}
		if _, leaked := byStem["ref-guide"]; leaked {
			t.Errorf("reference standard ref-guide leaked into derived standards: %+v", payload.Standards)
		}

		person, isText := answer.(interface{ Text() string })
		if !isText {
			t.Fatalf("documents answer %T lacks Text()", answer)
		}
		rendered := person.Text()
		requireContains(t, "documents text", rendered,
			"governing standards derived for this spec",
			"rfc4271 [direct] summary="+rfc4271Summary+" full-text="+rfc4271Full,
			"rfc7606 [updates] summary="+rfc7606Summary+" full-text="+rfc7606Full,
			"rfc8654 [updates] full-text="+rfc8654Full,
			rfc7606Summary+", Compliance Checklist: Read it with",
			rfc8654Full+", lines 1-200: Read it with offset 1 and limit 200",
		)
		requireAbsent(t, root, "standards/rfc/graph.tsv")
	})
}

// TestDesignCheckEnforcesFloorAndObsoleterClosure validates AC-2 across Scope
// exemptions, silent refusals, obsoletes closure, publisher summaries with and
// without Compliance Checklist, and full-text standard citations.
func TestDesignCheckEnforcesFloorAndObsoleterClosure(t *testing.T) {
	rfc4271Row := "| `" + rfc4271Summary + "` | Compliance Checklist | tag in `" + protoTest + "` | \"" +
		rfc4271ChecklistLine + "\" | agrees | Header check enforces 19-octet floor |\n"

	for _, scope := range []string{"protocol", "config", "plugin", "", "protocol \\| docs"} {
		name := "floor refuses missing standard for scope=" + scope
		if scope == "" {
			name = "floor refuses missing standard for omitted scope"
		}
		t.Run(name, func(t *testing.T) {
			root := setupProtoFixture(t, protoSpecText(scope, ""))
			output, code := runProtoCheckWithJudge(t, root, protoSpecText(scope, ""))
			if code != 1 {
				t.Fatalf("answered %d, want 1:\n%s", code, output)
			}
			requireContains(t, "floor refusal", output,
				"cites no derived governing standard",
				"rfc4271",
				"run ./le spec design documents spec "+protoSpec,
			)
		})
	}

	for _, scope := range []string{"cli", "tooling", "docs", "cli \\| tooling \\| docs"} {
		t.Run("strictly non-protocol scope exempt from floor: "+scope, func(t *testing.T) {
			specBody := protoSpecText(scope, "")
			root := setupProtoFixture(t, specBody)
			output, code := runProtoCheckWithJudge(t, root, specBody)
			if code != 0 {
				t.Fatalf("scope %q answered %d, want 0:\n%s", scope, code, output)
			}
			requireContains(t, "clean non-protocol check", output, "ready to present")
		})
	}

	t.Run("silent verdict refused on contract summaries and full-text standards", func(t *testing.T) {
		for _, tc := range []struct {
			name string
			row  string
			want string
		}{
			{
				"rfc short summary",
				"| `" + rfc4271Summary + "` | Compliance Checklist | tag | \"" + rfc4271ChecklistLine + "\" | silent | not applicable |\n",
				"a contract row cannot be silent",
			},
			{
				"publisher short summary without checklist",
				"| `" + isoSummary + "` | Levels | contract | \"IS-IS supports Level 1 and Level 2 routing domains.\" | silent | not applicable |\n",
				"a contract row cannot be silent",
			},
			{
				"rfc full txt standard",
				"| `" + rfc7606Full + "` | 3 | updater | \"Treat-as-withdraw MUST be used\" | silent | not applicable |\n",
				"a standard row cannot be silent",
			},
			{
				"publisher full txt standard",
				"| `" + onieFull + "` | Whole | contract | \"exit code zero\" | silent | not applicable |\n",
				"a standard row cannot be silent",
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				specBody := protoSpecText("tooling", tc.row)
				root := setupProtoFixture(t, specBody)
				output, code := runProtoCheckWithJudge(t, root, specBody)
				if code != 1 {
					t.Fatalf("silent %s answered %d, want 1:\n%s", tc.name, code, output)
				}
				requireContains(t, "silent refusal", output, tc.want)
			})
		}
	})

	t.Run("obsoletes successor closure refused until replacements are cited", func(t *testing.T) {
		rfc9000Row := "| `" + rfc9000Summary + "` | Compliance Checklist | framing | \"" + rfc9000ChecklistLine + "\" | agrees | Legacy framing |\n"
		rfc9002Row := "| `" + rfc9002Summary + "` | Compliance Checklist | obsoletes rfc9000 | \"" + rfc9002ChecklistLine + "\" | agrees | Extended framing |\n"
		rfc9003Row := "| `" + rfc9003Full + "` | 1 | obsoletes rfc9002 | \"Current framing replaces RFC 9002 with 32-bit lengths.\" | agrees | Current framing |\n"

		specMissing := protoSpecText("protocol", rfc4271Row+rfc9000Row)
		root := setupProtoFixture(t, specMissing)
		output, code := runProtoCheckWithJudge(t, root, specMissing)
		if code != 1 {
			t.Fatalf("missing obsoleters answered %d, want 1:\n%s", code, output)
		}
		requireContains(t, "obsoletes refusal", output,
			"cites obsoleted standard rfc9000",
			"rfc9002",
			"rfc9003",
		)

		specComplete := protoSpecText("protocol", rfc4271Row+rfc9000Row+rfc9002Row+rfc9003Row)
		output, code = runProtoCheckWithJudge(t, root, specComplete)
		if code != 0 {
			t.Fatalf("with obsoleters cited answered %d, want 0:\n%s", code, output)
		}
		requireContains(t, "closed obsoletes check", output, "ready to present")
	})

	t.Run("publisher summaries with and without Compliance Checklist", func(t *testing.T) {
		isoRow := "| `" + isoSummary + "` | Levels | contract | \"IS-IS supports Level 1 and Level 2 routing domains.\" | agrees | Uses L1/L2 |\n"
		grubValidRow := "| `" + grubSummary + "` | Compliance Checklist | contract | \"" + grubChecklistLine + "\" | agrees | Preserves signature |\n"
		grubNoIDRow := "| `" + grubSummary + "` | Block Format | contract | \"Fixed 1024-byte block.\" | agrees | Preserves block |\n"

		specISO := protoSpecText("protocol", rfc4271Row+isoRow+grubValidRow)
		root := setupProtoFixture(t, specISO)
		output, code := runProtoCheckWithJudge(t, root, specISO)
		if code != 0 {
			t.Fatalf("valid publisher summaries answered %d, want 0:\n%s", code, output)
		}

		specGrubBad := protoSpecText("protocol", rfc4271Row+grubNoIDRow)
		output, code = runProtoCheckWithJudge(t, root, specGrubBad)
		if code != 1 {
			t.Fatalf("checklist summary without requirement id answered %d, want 1:\n%s", code, output)
		}
		requireContains(t, "missing requirement id", output, "does not open with a requirement id [GRUB-ENVBLK-")
	})

	t.Run("full-text standard numbered section, draft, lines S-E, and Whole citations", func(t *testing.T) {
		validRows := "| `" + rfc7606Full + "` | 3 | updates rfc4271 | \"Treat-as-withdraw MUST be used for malformed optional transitive attributes.\" | agrees | Follows RFC 7606 |\n" +
			"| `" + draftExampleFull + "` | 2 | draft contract | \"Strict BFD mode waits for BFD Up before sending OPEN.\" | agrees | Follows draft |\n" +
			"| `" + onieFull + "` | lines 2-3 | installer | \"exit code zero on successful installation.\" | agrees | Exits zero |\n" +
			"| `" + onieFull + "` | Whole | installer | \"Line four specifies reboot cleanup.\" | agrees | Cleans up |\n"
		specValid := protoSpecText("protocol", validRows)
		root := setupProtoFixture(t, specValid)
		output, code := runProtoCheckWithJudge(t, root, specValid)
		if code != 0 {
			t.Fatalf("valid full-text citations answered %d, want 0:\n%s", code, output)
		}

		badRangeRow := "| `" + onieFull + "` | lines 1-999 | installer | \"exit code zero\" | agrees | Exits zero |\n"
		output, code = runProtoCheckWithJudge(t, root, protoSpecText("protocol", rfc4271Row+badRangeRow))
		if code != 1 {
			t.Fatalf("out-of-range lines S-E answered %d, want 1:\n%s", code, output)
		}
		requireContains(t, "invalid range refusal", output, "holds no section \"lines 1-999\"")

		badQuoteRow := "| `" + rfc7606Full + "` | 3 | updates rfc4271 | \"Invented text not in section 3\" | agrees | Wrong quote |\n"
		output, code = runProtoCheckWithJudge(t, root, protoSpecText("protocol", rfc4271Row+badQuoteRow))
		if code != 1 {
			t.Fatalf("non-verbatim full-text quote answered %d, want 1:\n%s", code, output)
		}
		requireContains(t, "non-verbatim refusal", output, "not a verbatim span of "+rfc7606Full+", 3")
	})
}

// TestDesignJudgeVerifiesStandardReadsAcrossHarnesses validates AC-3 across
// Claude Code, Antigravity, and Codex: approve is refused until every cited
// standard section and every updater of a cited RFC is read, approve passes
// once read, and refuse succeeds without reading derived-but-uncited updaters.
func TestDesignJudgeVerifiesStandardReadsAcrossHarnesses(t *testing.T) {
	citedRows := "| `" + rfc4271Full + "` | 4.1 | tag in `" + protoTest + "` | \"The minimum length of the OPEN message is 29 octets.\" | agrees | Enforces 29-octet OPEN |\n" +
		"| `" + onieFull + "` | Whole | installer | \"Line three specifies exit code zero on successful installation.\" | agrees | Exits zero |\n"
	specBody := protoSpecText("protocol", citedRows)
	long8654 := buildLongRFC8654Text()
	rfc4271Lines := strings.Split(strings.TrimSuffix(rfc4271FullText, "\n"), "\n")
	long8654Lines := strings.Split(strings.TrimSuffix(long8654, "\n"), "\n")

	t.Run("Claude Code", func(t *testing.T) {
		root := setupProtoFixture(t, specBody)
		useJudge(t, "judge-claude")
		sessionDir := readrecord.SessionDir(root)
		if err := os.MkdirAll(sessionDir, 0o750); err != nil {
			t.Fatal(err)
		}
		fp := judgeSession + "+judge-claude"
		if err := os.WriteFile(readrecord.WholeReadMarker(sessionDir, widgetDoor, fp), nil, 0o600); err != nil {
			t.Fatal(err)
		}
		// Without cited rfc4271.txt section 4.1, both refuse and approve are refused.
		out, code := runProtoJudge(t, "refuse", "design violates RFC 4271")
		if code != 2 {
			t.Fatalf("refuse without cited .txt read answered %d, want 2:\n%s", code, out)
		}
		requireContains(t, "missing cited section", out, rfc4271Full, onieFull)

		// Record cited reads (partial .txt for 4.1 + whole plain-text for onieFull).
		sec41Slice := strings.Join(rfc4271Lines[7:13], "\n")
		if err := readrecord.RecordRead(readrecord.SectionMarker(sessionDir, rfc4271Full, fp), sec41Slice, 8, len(rfc4271Lines)); err != nil {
			t.Fatal(err)
		}
		if err := readrecord.RecordRead(readrecord.SectionMarker(sessionDir, onieFull, fp), onieFullText, 1, 4); err != nil {
			t.Fatal(err)
		}

		// Approve is still refused for unread updaters rfc7606.md and rfc8654.txt.
		out, code = runProtoJudge(t, "approve", "design matches cited sections")
		if code != 2 {
			t.Fatalf("approve without updater reads answered %d, want 2:\n%s", code, out)
		}
		requireContains(t, "missing updaters", out, rfc7606Summary, rfc8654Full, "offset 1 and limit 200")
		requireAbsent(t, root, protoJudgedPath)

		// Immediate refuse succeeds without reading derived-but-uncited updaters.
		out, code = runProtoJudge(t, "refuse", "choice asks a question settled by RFC 4271")
		if code != 0 {
			t.Fatalf("refuse without uncited updaters answered %d, want 0:\n%s", code, out)
		}

		// Read both updaters: summary Compliance Checklist and .txt lines 1..200.
		if err := readrecord.RecordRead(readrecord.SectionMarker(sessionDir, rfc7606Summary, fp), rfc7606SummaryText, 1, strings.Count(rfc7606SummaryText, "\n")); err != nil {
			t.Fatal(err)
		}
		first200 := strings.Join(long8654Lines[:200], "\n")
		if err := readrecord.RecordRead(readrecord.SectionMarker(sessionDir, rfc8654Full, fp), first200, 1, len(long8654Lines)); err != nil {
			t.Fatal(err)
		}
		out, code = runProtoJudge(t, "approve", "every cited section and updater verified")
		if code != 0 {
			t.Fatalf("approve after all standard reads answered %d, want 0:\n%s", code, out)
		}
	})

	t.Run("Antigravity", func(t *testing.T) {
		root := setupProtoFixture(t, specBody)
		appData := t.TempDir()
		useAntigravity(t, appData, agyConvID)
		doorBytes, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(widgetDoor)))
		if err != nil {
			t.Fatal(err)
		}

		// Cited reads only (partial Showing lines for rfc4271.txt §4.1 + Whole for onieFull).
		citedCalls := []agyTestCall{
			{name: "read_file", path: filepath.Join(root, filepath.FromSlash(widgetDoor)), content: agyFormatWhole(string(doorBytes))},
			{name: "read_file", path: filepath.Join(root, filepath.FromSlash(rfc4271Full)), content: agyFormatShowing(rfc4271FullText, 8, 13, len(rfc4271Lines))},
			{name: "read_file", path: filepath.Join(root, filepath.FromSlash(onieFull)), content: agyFormatWhole(onieFullText)},
		}
		writeAgyTranscript(t, appData, "transcript_full.jsonl", citedCalls, false)

		out, code := runProtoJudge(t, "approve", "design matches cited sections")
		if code != 2 {
			t.Fatalf("Antigravity approve without updaters answered %d, want 2:\n%s", code, out)
		}
		requireContains(t, "Antigravity missing updaters", out, rfc7606Summary, rfc8654Full, "StartLine 1 and EndLine 200")

		out, code = runProtoJudge(t, "refuse", "contradicts RFC 4271 section 4.1")
		if code != 0 {
			t.Fatalf("Antigravity refuse without uncited updaters answered %d, want 0:\n%s", code, out)
		}

		// Add updater reads (including two Showing lines chunks for rfc8654 lines 1..200).
		allCalls := append(slices.Clone(citedCalls),
			agyTestCall{name: "read_file", path: filepath.Join(root, filepath.FromSlash(rfc7606Summary)), content: agyFormatWhole(rfc7606SummaryText)},
			agyTestCall{name: "read_file", path: filepath.Join(root, filepath.FromSlash(rfc8654Full)), content: agyFormatShowing(long8654, 1, 100, len(long8654Lines))},
			agyTestCall{name: "read_file", path: filepath.Join(root, filepath.FromSlash(rfc8654Full)), content: agyFormatShowing(long8654, 101, 200, len(long8654Lines))},
		)
		writeAgyTranscript(t, appData, "transcript_full.jsonl", allCalls, false)
		out, code = runProtoJudge(t, "approve", "all cited sections and updaters read in Antigravity")
		if code != 0 {
			t.Fatalf("Antigravity approve after all reads answered %d, want 0:\n%s", code, out)
		}

		// A gap in rfc4271.txt §4.1 (missing line 10) must refuse approve.
		gappedCalls := []agyTestCall{
			{name: "read_file", path: filepath.Join(root, filepath.FromSlash(widgetDoor)), content: agyFormatWhole(string(doorBytes))},
			{name: "read_file", path: filepath.Join(root, filepath.FromSlash(rfc4271Full)), content: agyFormatShowing(rfc4271FullText, 8, 9, len(rfc4271Lines))},
			{name: "read_file", path: filepath.Join(root, filepath.FromSlash(rfc4271Full)), content: agyFormatShowing(rfc4271FullText, 11, 13, len(rfc4271Lines))},
			{name: "read_file", path: filepath.Join(root, filepath.FromSlash(onieFull)), content: agyFormatWhole(onieFullText)},
			{name: "read_file", path: filepath.Join(root, filepath.FromSlash(rfc7606Summary)), content: agyFormatWhole(rfc7606SummaryText)},
			{name: "read_file", path: filepath.Join(root, filepath.FromSlash(rfc8654Full)), content: agyFormatShowing(long8654, 1, 200, len(long8654Lines))},
		}
		writeAgyTranscript(t, appData, "transcript_full.jsonl", gappedCalls, false)
		out, code = runProtoJudge(t, "approve", "gapped read")
		if code != 2 {
			t.Fatalf("Antigravity gapped .txt read answered %d, want 2:\n%s", code, out)
		}
		requireContains(t, "Antigravity gap refusal", out, rfc4271Full)
	})

	t.Run("Codex", func(t *testing.T) {
		root := setupProtoFixture(t, specBody)
		home := t.TempDir()
		useJudge(t, "")
		t.Setenv("CLAUDE_CODE_SESSION_ID", "")
		t.Setenv("CODEX_HOME", home)
		t.Setenv("CODEX_THREAD_ID", codexChild)

		buildCodexLog := func(cmds [][2]string) string {
			var log strings.Builder
			enc := json.NewEncoder(&log)
			rec := func(kind string, payload map[string]any) {
				if err := enc.Encode(map[string]any{"type": kind, "payload": payload}); err != nil {
					t.Fatal(err)
				}
			}
			rec("session_meta", map[string]any{
				"id": codexChild, "cwd": root,
				"source": map[string]any{"subagent": map[string]any{
					"thread_spawn": map[string]any{"parent_thread_id": codexParent, "depth": 1},
				}},
			})
			rec("event_msg", map[string]any{"type": "thread_settings_applied", "thread_id": codexChild})
			for idx, pair := range cmds {
				rec("event_msg", map[string]any{
					"type": "item_completed", "thread_id": codexChild,
					"item": map[string]any{
						"type": "CommandExecution", "command": []string{"/bin/bash", "-lc", pair[0]},
						"cwd": "file://" + root, "status": "completed", "exit_code": 0, "aggregated_output": pair[1],
					},
				})
				rec("response_item", map[string]any{
					"type": "custom_tool_call_output", "call_id": "call-" + strconv.Itoa(idx),
					"output": []map[string]string{
						{"type": "input_text", "text": pair[1]},
					},
				})
			}
			return log.String()
		}

		sedSlice := func(rel string, start, end int) [2]string {
			raw := readFixture(t, root, rel)
			lines := strings.SplitAfter(raw, "\n")
			if len(lines) > 0 && lines[len(lines)-1] == "" {
				lines = lines[:len(lines)-1]
			}
			var cmd textbuf.Buffer
			cmd.Str("sed -n '").Int(int64(start)).Byte(',').Int(int64(end)).Str("p' ").Str(rel)
			return [2]string{cmd.String(), strings.Join(lines[start-1:end], "")}
		}

		doorLines := strings.SplitAfter(readFixture(t, root, widgetDoor), "\n")
		if len(doorLines) > 0 && doorLines[len(doorLines)-1] == "" {
			doorLines = doorLines[:len(doorLines)-1]
		}
		// Prove stitched sed -n ranges cover doorRead as well as .txt sections.
		citedCmds := [][2]string{
			sedSlice(widgetDoor, 1, 2),
			sedSlice(widgetDoor, 3, len(doorLines)),
			sedSlice(rfc4271Full, 8, 13),
			sedSlice(onieFull, 1, 2),
			sedSlice(onieFull, 3, 4),
		}
		writeTree(t, home, map[string]string{codexLog: buildCodexLog(citedCmds)})

		out, code := runProtoJudge(t, "approve", "cited sections read")
		if code != 2 {
			t.Fatalf("Codex approve without updaters answered %d, want 2:\n%s", code, out)
		}
		requireContains(t, "Codex missing updaters", out, "sed -n '1,200p' "+rfc8654Full, rfc7606Summary)

		out, code = runProtoJudge(t, "refuse", "design conflicts with RFC 4271")
		if code != 0 {
			t.Fatalf("Codex refuse without uncited updaters answered %d, want 0:\n%s", code, out)
		}

		allCmds := append(slices.Clone(citedCmds),
			[2]string{"cat " + rfc7606Summary, readFixture(t, root, rfc7606Summary)},
			sedSlice(rfc8654Full, 1, 100),
			sedSlice(rfc8654Full, 101, 200),
		)
		writeTree(t, home, map[string]string{codexLog: buildCodexLog(allCmds)})
		out, code = runProtoJudge(t, "approve", "all cited sections and updaters read in Codex")
		if code != 0 {
			t.Fatalf("Codex approve after all reads answered %d, want 0:\n%s", code, out)
		}
	})
}

// TestDesignCarryRejectsAddedStandardAndAllowsTxtRename validates AC-5:
// carry refuses added governing-standard rows and departs rows, while allowing
// renamed quotes inside cited .txt standard sections.
func TestDesignCarryRejectsAddedStandardAndAllowsTxtRename(t *testing.T) {
	txtRowOld := "| `" + rfc7606Full + "` | 3 | updates rfc4271 | \"Treat-as-withdraw MUST be used for malformed optional transitive attributes.\" | agrees | Follows RFC 7606 |\n"
	txtRowRenamed := "| `" + rfc7606Full + "` | 3 | updates rfc4271 | \"Treat-as-withdraw MUST be applied to malformed optional transitive attributes.\" | agrees | Follows RFC 7606 |\n"
	addedStdRow := "| `" + rfc4271Summary + "` | Compliance Checklist | added standard | \"" + rfc4271ChecklistLine + "\" | agrees | Added after approval |\n"

	baseText := withRow(completeSpecText, txtRowOld)

	setupApprovedTxtRoot := func(t *testing.T) string {
		t.Helper()
		root := widgetRoot(t)
		writeTree(t, root, map[string]string{
			rfc7606Full:    rfc7606FullText,
			rfc4271Summary: rfc4271SummaryText,
		})
		gitInit(t, root)
		commitApproval(t, root, baseText)
		return root
	}

	t.Run("added governing standard row is refused by carry", func(t *testing.T) {
		root := setupApprovedTxtRoot(t)
		changed := withRow(baseText, addedStdRow)
		writeJudgeRecord(t, root, changed, "approve")
		out, code := runCarry(t, root, changed)
		if code != 2 {
			t.Fatalf("carry with added standard row answered %d, want 2:\n%s", code, out)
		}
		requireContains(t, "carry refusal", out, "is not about a row of a page's ## Design decisions section")
		requireAbsent(t, root, carriedRecord)
	})

	t.Run("added departs standard row is refused by carry", func(t *testing.T) {
		root := setupApprovedTxtRoot(t)
		departsStdRow := "| `" + rfc4271Summary + "` | Compliance Checklist | added standard | \"" + rfc4271ChecklistLine + "\" | departs | Departs from RFC 4271 |\n"
		changed := strings.Replace(withRow(baseText, departsStdRow),
			"### Documents departed from\n\nnone\n",
			"### Documents departed from\n\n`"+rfc4271Summary+"`: departs.\n", 1)
		writeJudgeRecord(t, root, changed, "approve")
		out, code := runCarry(t, root, changed)
		if code != 2 {
			t.Fatalf("carry with added departs standard row answered %d, want 2:\n%s", code, out)
		}
		requireContains(t, "carry departs refusal", out, "is not about a row of a page's ## Design decisions section")
		requireAbsent(t, root, carriedRecord)
	})

	t.Run("renamed quote in cited .txt section carries cleanly", func(t *testing.T) {
		root := setupApprovedTxtRoot(t)
		renamedTxt := strings.Replace(rfc7606FullText,
			"Treat-as-withdraw MUST be used for malformed optional transitive attributes.",
			"Treat-as-withdraw MUST be applied to malformed optional transitive attributes.", 1)
		writeTree(t, root, map[string]string{rfc7606Full: renamedTxt})
		changed := strings.Replace(baseText, txtRowOld, txtRowRenamed, 1)
		writeJudgeRecord(t, root, changed, "approve")

		out, code := runCarry(t, root, changed)
		if code != 0 {
			t.Fatalf("carry with renamed .txt quote answered %d, want 0:\n%s", code, out)
		}
		requireContains(t, "carry success", out, `"status":"carried"`, `"quotes-renamed":1`)
	})
}
