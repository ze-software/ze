package rfc

import (
	"bytes"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// stampProducerKey is the producer an unimplemented verdict cites in the fixture.
const stampProducerKey = selftestProducerPath + "::SendWidget"

// stampPendingRel is where the fixture's pending verdicts live, outside standards/rfc/audit/.
const stampPendingRel = "scratch/pending/rfc9999.json"

// stampTree lays a two-row enrolled summary, a carrier tagging the first row in
// both polarities, and a producer. An audit file is written only when recorded
// verdicts are given, one file per requirement in the writer's own canonical form so a byte comparison
// means something.
func stampTree(t *testing.T, recorded map[string]any) string {
	t.Helper()

	files := map[string]string{
		FixtureAggregateRel: FixtureAggregateProfile,
		selftestWorkflowRel: selftestWorkflow,
		selftestSummaryRel: "# RFC 9999\n\n" + selftestMeta + "\n## Compliance Checklist\n\n" +
			"- [ ] [" + selftestRIDSend + "] [MUST] A speaker MUST send the widget (§2)\n" +
			"- [ ] [" + selftestRIDDrop + "] [MUST] A speaker MUST drop the gadget (§2)\n",
		"standards/rfc/full/rfc9999.txt": checkFixtureSource,
		"feature-gates.txt":              "ze_widget  internal/widget\n",
		selftestCIPath:                   fixtureWidgetCI,
		selftestProducerPath:             selftestProducerSource,
	}
	for rid, verdict := range recorded {
		files[auditRecordRel("rfc9999", rid)] = string(renderAuditVerdict(verdict))
	}
	root := t.TempDir()
	writeFixtureFiles(t, root, files)
	return root
}

// stampPending writes a pending file naming the given stem and verdicts, and
// answers its path.
func stampPending(t *testing.T, root, stem string, verdicts map[string]any) string {
	t.Helper()

	writeFixtureFiles(t, root, map[string]string{
		stampPendingRel: pyDump(map[string]any{"rfc": stem, "requirements": verdicts}),
	})
	return filepath.Join(root, filepath.FromSlash(stampPendingRel))
}

// readStampAudit answers the bytes of every rfc9999 verdict file, each named,
// and nil when there is none.
func readStampAudit(t *testing.T, root string) []byte {
	t.Helper()

	files, err := listEvidence(root, auditRel)
	if err != nil {
		t.Fatalf("list the audit files: %v", err)
	}
	var out []byte
	for _, file := range files {
		raw, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(file.Rel)))
		if err != nil {
			t.Fatalf("read %s: %v", file.Rel, err)
		}
		out = append(out, file.Rel...)
		out = append(out, raw...)
	}
	return out
}

// stampFreshness answers the state `./le rfc check` derives for every verdict
// of the tree, through the same load and the same derivation it uses.
func stampFreshness(t *testing.T, root string) map[string]Freshness {
	t.Helper()

	collected, err := Collect(root)
	if err != nil {
		t.Fatalf("collect the fixture: %v", err)
	}
	audits, err := loadAudits(root, collected.Enrolled)
	if err != nil {
		t.Fatalf("the stamped audit file does not load: %v", err)
	}
	return auditFreshness(auditFreshnessInput{
		Tree: root, Requirements: collected.Requirements, Tags: collected.Tags,
		Enrolled: collected.Enrolled, Audits: audits,
	})
}

// VALIDATES: verdicts an author has just judged, carrying only the verdict, the
// note and the producer keys they cite, are stamped with the requirement's
// fingerprint, one tests and units entry per tag, and a fingerprint for each
// cited producer, into an audit file the command creates, and `./le rfc check`
// then judges them fresh.
// METHOD: stamp an enforced verdict over a row tagged twice in one .ci file and
// an unimplemented verdict over an untagged row citing one producer, into a tree
// with no audit file, then load it through the validating reader and derive
// freshness the way the gate does.
// PREVENTS: fingerprints computed by hand, which the audit skill forbids, and a
// stamp that writes something the gate then reads as stale.
func TestAuditStampFillsNewVerdictsAndTheyReadFresh(t *testing.T) {
	root := stampTree(t, nil)
	from := stampPending(t, root, "rfc9999", map[string]any{
		selftestRIDSend: map[string]any{"verdict": VerdictEnforced, "note": "both polarities assert the widget"},
		selftestRIDDrop: map[string]any{
			"verdict": VerdictUnimplemented, "note": "SendWidget never drops a gadget",
			fingerprintCode: map[string]any{stampProducerKey: ""},
		},
	})

	report, err := auditStamp(root, "rfc9999", from, stampModeNew)
	if err != nil {
		t.Fatalf("stamp refused: %v", err)
	}
	if want := []string{selftestRIDSend, selftestRIDDrop}; !slices.Equal(report.Stamped, want) {
		t.Fatalf("stamped %v, want %v", report.Stamped, want)
	}

	audit, err := loadAudit(root, "rfc9999")
	if err != nil {
		t.Fatalf("the stamped file does not load: %v", err)
	}
	send, _ := audit.Record(selftestRIDSend)
	wantKeys := []string{selftestCIPath, selftestCIPath + "#2"}
	if got := sortedKeysOf(send.Tests); !slices.Equal(got, wantKeys) {
		t.Errorf("tests keys are %v, want %v", got, wantKeys)
	}
	if got := sortedKeysOf(send.Units); !slices.Equal(got, wantKeys) {
		t.Errorf("units keys are %v, want %v", got, wantKeys)
	}
	drop, _ := audit.Record(selftestRIDDrop)
	if len(drop.Tests) != 0 || len(drop.Units) != 0 {
		t.Errorf("an untagged row was given tests %v and units %v", drop.Tests, drop.Units)
	}
	if drop.Code[stampProducerKey] == "" {
		t.Errorf("the cited producer was not fingerprinted: %v", drop.Code)
	}

	states := stampFreshness(t, root)
	for _, rid := range []string{selftestRIDSend, selftestRIDDrop} {
		if states[rid].State != FreshState {
			t.Errorf("%s reads %q after the stamp, want %q", rid, states[rid].State, FreshState)
		}
	}
}

// VALIDATES: a merge into an existing audit file leaves every recorded verdict
// byte-identical, even a stale one, and the stale one stays stale. The file
// takes the pending file's audited date.
// METHOD: plant a recorded verdict whose requirement_sha no longer matches its
// row, stamp a not-applicable verdict for the other row, and compare the
// recorded verdict's rendering and its freshness.
// PREVENTS: the stamp laundering a stale verdict into a fresh one, which is a
// re-judgement nobody made.
func TestAuditStampLeavesARecordedVerdictUntouched(t *testing.T) {
	stale := map[string]any{
		"verdict": VerdictWeak, "note": "judged against an older text",
		"requirement_sha": "0000000000000000",
	}
	root := stampTree(t, map[string]any{selftestRIDSend: stale})
	before := pyDump(stale)
	writeFixtureFiles(t, root, map[string]string{stampPendingRel: pyDump(map[string]any{
		"rfc": "rfc9999",
		"requirements": map[string]any{selftestRIDDrop: map[string]any{
			"verdict": VerdictNotApplicable, "note": "binds the document's authors",
			"no_code_path": "no code runs for an obligation on authors",
		}},
	})})
	from := filepath.Join(root, filepath.FromSlash(stampPendingRel))

	report, err := auditStamp(root, "rfc9999", from, stampModeNew)
	if err != nil {
		t.Fatalf("stamp refused: %v", err)
	}
	if want := []string{selftestRIDDrop}; !slices.Equal(report.Stamped, want) {
		t.Fatalf("stamped %v, want %v", report.Stamped, want)
	}
	audit, err := loadAudit(root, "rfc9999")
	if err != nil {
		t.Fatalf("the merged file does not load: %v", err)
	}
	after, _ := audit.Verdict(selftestRIDSend)
	if got := pyDump(after); got != before {
		t.Errorf("the recorded verdict changed:\nbefore %s\nafter  %s", before, got)
	}
	states := stampFreshness(t, root)
	if state := states[selftestRIDSend].State; state != StaleRequirementState {
		t.Errorf("the stale verdict reads %q, want %q: the stamp laundered it", state, StaleRequirementState)
	}
	if state := states[selftestRIDDrop].State; state != FreshState {
		t.Errorf("the stamped verdict reads %q, want %q", state, FreshState)
	}
}

// VALIDATES: a pending verdict for a row that already has one, for no row, with
// a word outside the closed vocabulary, claiming enforced over an untagged row,
// claiming not-applicable over a tagged row, or carrying a computed field, is
// refused by id and nothing is written. So is a pending file for another stem,
// and a stem that is not enrolled.
// METHOD: one pending file per defect over a tree holding one recorded verdict,
// each beside a valid entry where the row allows one, and the audit file's
// bytes compared before and after.
// PREVENTS: a re-judgement disguised as a stamp, a stamp that makes an
// unreadable claim look fingerprinted, and a partial write that merges the
// valid half of a refused file.
func TestAuditStampRefusesAndWritesNothing(t *testing.T) {
	recorded := map[string]any{
		"verdict": VerdictWeak, "note": "judged against an older text",
		"requirement_sha": "0000000000000000",
	}
	valid := map[string]any{
		"verdict": VerdictNotApplicable, "note": "binds the document's authors",
		"no_code_path": "no code runs for an obligation on authors",
	}
	cases := []struct {
		name     string
		stem     string
		verdicts map[string]any
		want     string
	}{
		{"row already judged", "rfc9999", map[string]any{
			selftestRIDSend: map[string]any{"verdict": VerdictEnforced, "note": "re-judged"},
			selftestRIDDrop: valid,
		}, selftestRIDSend},
		{"unknown id", "rfc9999", map[string]any{
			"RFC9999-9-9":   map[string]any{"verdict": VerdictWeak, "note": "no such row"},
			selftestRIDDrop: valid,
		}, "RFC9999-9-9"},
		{"verdict outside the enum", "rfc9999", map[string]any{
			selftestRIDDrop: map[string]any{"verdict": "implemented", "note": "drift"},
		}, selftestRIDDrop},
		{"enforced with no tags", "rfc9999", map[string]any{
			selftestRIDDrop: map[string]any{"verdict": VerdictEnforced, "note": "nothing tags it"},
		}, selftestRIDDrop},
		{"computed field written by hand", "rfc9999", map[string]any{
			selftestRIDDrop: map[string]any{
				"verdict": VerdictWeak, "note": "hand sha", "requirement_sha": "0123456789abcdef",
			},
		}, selftestRIDDrop},
		{"code sha written by hand", "rfc9999", map[string]any{
			selftestRIDDrop: map[string]any{
				"verdict": VerdictUnimplemented, "note": "hand sha",
				fingerprintCode: map[string]any{stampProducerKey: "0123456789abcdef"},
			},
		}, selftestRIDDrop},
		{"pending file for another stem", "rfc8888", map[string]any{selftestRIDDrop: valid}, "rfc8888"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root := stampTree(t, map[string]any{selftestRIDSend: recorded})
			before := readStampAudit(t, root)
			from := stampPending(t, root, tc.stem, tc.verdicts)

			_, err := auditStamp(root, "rfc9999", from, stampModeNew)
			if err == nil {
				t.Fatal("the stamp accepted the pending file")
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Errorf("the refusal does not name %s: %v", tc.want, err)
			}
			if got := readStampAudit(t, root); !bytes.Equal(got, before) {
				t.Errorf("a refused stamp wrote the file:\n%s", got)
			}
		})
	}

	t.Run("not-applicable over a tagged row", func(t *testing.T) {
		root := stampTree(t, nil)
		from := stampPending(t, root, "rfc9999", map[string]any{selftestRIDSend: valid})
		if _, err := auditStamp(root, "rfc9999", from, stampModeNew); err == nil ||
			!strings.Contains(err.Error(), selftestRIDSend) {
			t.Errorf("the refusal does not name %s: %v", selftestRIDSend, err)
		}
		if got := readStampAudit(t, root); got != nil {
			t.Errorf("a refused stamp created the file:\n%s", got)
		}
	})

	t.Run("stem not enrolled", func(t *testing.T) {
		root := stampTree(t, nil)
		from := stampPending(t, root, "rfc8888", map[string]any{selftestRIDDrop: valid})
		if _, err := auditStamp(root, "rfc8888", from, stampModeNew); err == nil {
			t.Error("a stem with no summary was accepted")
		}
	})
}

// stampRecorded stamps the given verdicts in the default mode, so a re-judge
// test starts from recorded verdicts that carry the fingerprints the command
// computes, not ones a test wrote by hand.
func stampRecorded(t *testing.T, root string, verdicts map[string]any) {
	t.Helper()

	from := stampPending(t, root, "rfc9999", verdicts)
	if _, err := auditStamp(root, "rfc9999", from, stampModeNew); err != nil {
		t.Fatalf("stamp the recorded verdicts: %v", err)
	}
}

// auditIDOrder answers the requirement ids of the audit file in the order the
// file holds them.
func auditIDOrder(t *testing.T, root string) []string {
	t.Helper()

	audit, err := loadAudit(root, "rfc9999")
	if err != nil {
		t.Fatalf("the audit file does not load: %v", err)
	}
	return slices.Clone(audit.Order)
}

// VALIDATES: AC-1. A re-judge replaces a recorded verdict at its position in
// the file, recomputes its fingerprints, leaves every other verdict
// byte-identical, and `./le rfc check`'s freshness reads it fresh.
// METHOD: record a weak verdict whose requirement_sha no longer matches its row
// and which carries no units, beside a not-applicable verdict, then re-judge the
// weak one as enforced. Its units move from none to two, so no upgrade_reason is
// owed.
// PREVENTS: a re-judge that appends a second entry, drops the first, keeps the
// stale fingerprints, or touches a verdict it was not given.
func TestAuditStampRejudgeReplacesInPlaceAndReadsFresh(t *testing.T) {
	root := stampTree(t, map[string]any{selftestRIDSend: map[string]any{
		"verdict": VerdictWeak, "note": "judged against an older text",
		"requirement_sha": "0000000000000000",
	}})
	stampRecorded(t, root, map[string]any{selftestRIDDrop: map[string]any{
		"verdict": VerdictNotApplicable, "note": "binds the document's authors",
		"no_code_path": "no code runs for an obligation on authors",
	}})
	orderBefore := auditIDOrder(t, root)
	audit, err := loadAudit(root, "rfc9999")
	if err != nil {
		t.Fatalf("the recorded file does not load: %v", err)
	}
	untouched, _ := audit.Verdict(selftestRIDDrop)
	untouchedBefore := pyDump(untouched)

	from := stampPending(t, root, "rfc9999", map[string]any{
		selftestRIDSend: map[string]any{"verdict": VerdictEnforced, "note": "both polarities assert the widget"},
	})
	report, err := auditStamp(root, "rfc9999", from, stampModeRejudge)
	if err != nil {
		t.Fatalf("re-judge refused: %v", err)
	}
	if want := []string{selftestRIDSend}; !slices.Equal(report.Stamped, want) {
		t.Fatalf("re-judged %v, want %v", report.Stamped, want)
	}

	if got := auditIDOrder(t, root); !slices.Equal(got, orderBefore) {
		t.Errorf("the ids are %v after the re-judge, want the recorded order %v", got, orderBefore)
	}
	audit, err = loadAudit(root, "rfc9999")
	if err != nil {
		t.Fatalf("the re-judged file does not load: %v", err)
	}
	send, _ := audit.Record(selftestRIDSend)
	if send.Verdict != VerdictEnforced || send.Note != "both polarities assert the widget" {
		t.Errorf("the entry reads %q %q, want the re-judged verdict and note", send.Verdict, send.Note)
	}
	wantKeys := []string{selftestCIPath, selftestCIPath + "#2"}
	if got := sortedKeysOf(send.Units); !slices.Equal(got, wantKeys) {
		t.Errorf("units keys are %v, want the recomputed %v", got, wantKeys)
	}
	after, _ := audit.Verdict(selftestRIDDrop)
	if got := pyDump(after); got != untouchedBefore {
		t.Errorf("a verdict the re-judge was not given changed:\nbefore %s\nafter  %s", untouchedBefore, got)
	}
	states := stampFreshness(t, root)
	for _, rid := range []string{selftestRIDSend, selftestRIDDrop} {
		if states[rid].State != FreshState {
			t.Errorf("%s reads %q after the re-judge, want %q", rid, states[rid].State, FreshState)
		}
	}
}

// VALIDATES: AC-2. In re-judge mode a pending id that carries no verdict
// refuses the whole file by id and writes nothing, and the refusals the default
// mode makes for a row, the vocabulary and the computed fields still hold.
// METHOD: one pending file per defect, each beside a valid re-judge of the
// recorded row, and the audit file's bytes compared before and after.
// PREVENTS: a re-judge that doubles as a first stamp, which would let a first
// judgement carry an upgrade_reason, and a partial write of the valid half.
func TestAuditStampRejudgeRefusesAndWritesNothing(t *testing.T) {
	rejudged := map[string]any{"verdict": VerdictWrong, "note": "the negative asserts nothing"}
	cases := []struct {
		name     string
		verdicts map[string]any
		want     string
	}{
		{"row not yet judged", map[string]any{
			selftestRIDSend: rejudged,
			selftestRIDDrop: map[string]any{
				"verdict": VerdictNotApplicable, "note": "binds the document's authors",
				"no_code_path": "no code runs for an obligation on authors",
			},
		}, selftestRIDDrop},
		{"unknown id", map[string]any{
			selftestRIDSend: rejudged,
			"RFC9999-9-9":   map[string]any{"verdict": VerdictWeak, "note": "no such row"},
		}, "RFC9999-9-9"},
		{"verdict outside the enum", map[string]any{
			selftestRIDSend: map[string]any{"verdict": "implemented", "note": "drift"},
		}, selftestRIDSend},
		{"computed field written by hand", map[string]any{
			selftestRIDSend: map[string]any{
				"verdict": VerdictWrong, "note": "hand sha", "requirement_sha": "0123456789abcdef",
			},
		}, selftestRIDSend},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root := stampTree(t, nil)
			stampRecorded(t, root, map[string]any{
				selftestRIDSend: map[string]any{"verdict": VerdictWeak, "note": "a floor assertion"},
			})
			before := readStampAudit(t, root)
			from := stampPending(t, root, "rfc9999", tc.verdicts)

			_, err := auditStamp(root, "rfc9999", from, stampModeRejudge)
			if err == nil {
				t.Fatal("the re-judge accepted the pending file")
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Errorf("the refusal does not name %s: %v", tc.want, err)
			}
			if got := readStampAudit(t, root); !bytes.Equal(got, before) {
				t.Errorf("a refused re-judge wrote the file:\n%s", got)
			}
		})
	}
}

// VALIDATES: AC-3. A weak or wrong verdict re-judged enforced while every
// tagged unit is byte-identical to the recorded one is refused without an
// upgrade_reason, and stamped with one, which survives in the audit file. The
// same move after a unit change owes no reason.
// METHOD: record weak and wrong verdicts with the fingerprints the command
// computes, then re-judge them enforced with and without a reason; for the unit
// change, record units that no longer match the tags.
// PREVENTS: the stamp writing an upgrade that the commit gate
// (checkAuditFindings) then refuses, and a reason demanded where the test
// itself changed.
func TestAuditStampRejudgeUpgradeNeedsAReasonWhenUnitsAreUnchanged(t *testing.T) {
	enforced := map[string]any{"verdict": VerdictEnforced, "note": "both polarities assert the widget"}
	for _, finding := range []string{VerdictWeak, VerdictWrong} {
		t.Run(finding+" without a reason", func(t *testing.T) {
			root := stampTree(t, nil)
			stampRecorded(t, root, map[string]any{
				selftestRIDSend: map[string]any{"verdict": finding, "note": "a floor assertion"},
			})
			before := readStampAudit(t, root)
			from := stampPending(t, root, "rfc9999", map[string]any{selftestRIDSend: enforced})
			_, err := auditStamp(root, "rfc9999", from, stampModeRejudge)
			if err == nil || !strings.Contains(err.Error(), selftestRIDSend) {
				t.Fatalf("the unchanged-units upgrade was not refused by id: %v", err)
			}
			if !strings.Contains(err.Error(), verdictFieldUpgradeReason) {
				t.Errorf("the refusal does not name %s: %v", verdictFieldUpgradeReason, err)
			}
			if got := readStampAudit(t, root); !bytes.Equal(got, before) {
				t.Errorf("a refused re-judge wrote the file:\n%s", got)
			}
		})
		t.Run(finding+" with a reason", func(t *testing.T) {
			root := stampTree(t, nil)
			stampRecorded(t, root, map[string]any{
				selftestRIDSend: map[string]any{"verdict": finding, "note": "a floor assertion"},
			})
			const reason = "re-read the negative: it asserts the exact gadget octets"
			from := stampPending(t, root, "rfc9999", map[string]any{selftestRIDSend: map[string]any{
				"verdict": VerdictEnforced, "note": "both polarities assert the widget",
				verdictFieldUpgradeReason: reason,
			}})
			if _, err := auditStamp(root, "rfc9999", from, stampModeRejudge); err != nil {
				t.Fatalf("the upgrade with a reason was refused: %v", err)
			}
			audit, err := loadAudit(root, "rfc9999")
			if err != nil {
				t.Fatalf("the re-judged file does not load: %v", err)
			}
			send, _ := audit.Record(selftestRIDSend)
			if send.Verdict != VerdictEnforced || send.UpgradeReason != reason {
				t.Errorf("the entry reads %q with reason %q, want enforced with %q",
					send.Verdict, send.UpgradeReason, reason)
			}
		})
	}
	t.Run("weak after a unit change", func(t *testing.T) {
		root := stampTree(t, map[string]any{selftestRIDSend: map[string]any{
			"verdict": VerdictWeak, "note": "a floor assertion",
			"requirement_sha": "0000000000000000",
			fingerprintUnits:  map[string]any{selftestCIPath: "0000000000000000"},
		}})
		from := stampPending(t, root, "rfc9999", map[string]any{selftestRIDSend: enforced})
		if _, err := auditStamp(root, "rfc9999", from, stampModeRejudge); err != nil {
			t.Fatalf("an upgrade over changed units was refused: %v", err)
		}
	})
}

// VALIDATES: AC-4. An upgrade_reason on any move other than weak or wrong to
// enforced is refused by id, and nothing is written.
// METHOD: record a verdict with the command's own fingerprints, then re-judge
// it with a reason for enforced to weak, weak to weak and weak to wrong.
// PREVENTS: a reason that reads, in the file, as the justification of an
// upgrade that never happened.
func TestAuditStampRejudgeRefusesAReasonOffAnUpgrade(t *testing.T) {
	cases := []struct{ from, to string }{
		{VerdictEnforced, VerdictWeak},
		{VerdictWeak, VerdictWeak},
		{VerdictWeak, VerdictWrong},
	}
	for _, tc := range cases {
		t.Run(tc.from+" to "+tc.to, func(t *testing.T) {
			root := stampTree(t, nil)
			stampRecorded(t, root, map[string]any{
				selftestRIDSend: map[string]any{"verdict": tc.from, "note": "the first judgement"},
			})
			before := readStampAudit(t, root)
			from := stampPending(t, root, "rfc9999", map[string]any{selftestRIDSend: map[string]any{
				"verdict": tc.to, "note": "the second judgement",
				verdictFieldUpgradeReason: "no upgrade happened",
			}})
			_, err := auditStamp(root, "rfc9999", from, stampModeRejudge)
			if err == nil || !strings.Contains(err.Error(), selftestRIDSend) {
				t.Fatalf("a reason off an upgrade was not refused by id: %v", err)
			}
			if got := readStampAudit(t, root); !bytes.Equal(got, before) {
				t.Errorf("a refused re-judge wrote the file:\n%s", got)
			}
		})
	}
}

// VALIDATES: AC-5. The default mode still refuses an upgrade_reason, because a
// first judgement upgrades nothing.
// METHOD: stamp a new verdict carrying a reason into a tree with no audit file.
// PREVENTS: the re-judge mode's extra authored key leaking into the default.
func TestAuditStampRefusesAReasonInNewMode(t *testing.T) {
	root := stampTree(t, nil)
	from := stampPending(t, root, "rfc9999", map[string]any{selftestRIDSend: map[string]any{
		"verdict": VerdictEnforced, "note": "both polarities assert the widget",
		verdictFieldUpgradeReason: "a first judgement upgrades nothing",
	}})
	_, err := auditStamp(root, "rfc9999", from, stampModeNew)
	if err == nil || !strings.Contains(err.Error(), selftestRIDSend) {
		t.Fatalf("a reason in the default mode was not refused by id: %v", err)
	}
	if got := readStampAudit(t, root); got != nil {
		t.Errorf("a refused stamp created the file:\n%s", got)
	}
}

func partialPending() map[string]any {
	return map[string]any{
		"verdict":       VerdictPartial,
		"note":          "Tested ignored on receipt.; missing MUST be zero when sent; native sending boundary " + stampProducerKey,
		fingerprintCode: map[string]any{stampProducerKey: ""},
	}
}

func partialRecords(t *testing.T, files map[string]string) []DiscriminationRecord {
	t.Helper()
	var records []DiscriminationRecord
	for _, polarity := range []string{PolarityPositive, PolarityNegative} {
		records = append(records, sealFixture(t, files, &DiscriminationRecord{RID: selftestRIDSend, Polarity: polarity, Unit: selftestCIPath, Route: RouteRevert, Producer: stampProducerKey, Break: selftestBreak, Citation: "expect=stdout:contains=OK"}))
	}
	return records
}

func partialStampTree(t *testing.T) string {
	t.Helper()
	files := partialFiles()
	putDiscrimination(t, files, partialRecords(t, files)...)
	root := stampTree(t, nil)
	writeFixtureFiles(t, root, files)
	return root
}

func stampPartial(t *testing.T, root string) {
	t.Helper()
	pending := stampPending(t, root, selftestStem, map[string]any{selftestRIDSend: partialPending()})
	if _, err := auditStamp(root, selftestStem, pending, stampModeNew); err != nil {
		t.Fatal(err)
	}
}

// The stamp does not authorize whole-sentence credit while a scope remains.
func TestPartialAuditStampRefusesWholeEnforced(t *testing.T) {
	for name, mode := range stampModeNames {
		t.Run(name, func(t *testing.T) {
			root := partialStampTree(t)
			if mode == stampModeRejudge {
				stampPartial(t, root)
			}
			before := string(readStampAudit(t, root))
			verdict := partialPending()
			verdict["verdict"] = VerdictEnforced
			if mode == stampModeRejudge {
				verdict[verdictFieldUpgradeReason] = "The unchanged units supposedly prove more."
			}
			from := stampPending(t, root, selftestStem, map[string]any{selftestRIDSend: verdict})
			_, err := auditStamp(root, selftestStem, from, mode)
			if err == nil || !strings.Contains(err.Error(), "cannot be 'enforced'") {
				t.Fatalf("whole verdict accepted or wrong refusal: %v", err)
			}
			if string(readStampAudit(t, root)) != before {
				t.Fatal("refused stamp wrote audit")
			}
		})
	}
}

// Every cover needs its own current producer-break record, not merely two tag words.
func TestPartialAuditRequiresVerifiedClaims(t *testing.T) {
	root := partialStampTree(t)
	stampPartial(t, root)
	if state := stampFreshness(t, root)[selftestRIDSend].State; state != FreshState {
		t.Fatal(state)
	}
	collected, err := Collect(root)
	if err != nil {
		t.Fatal(err)
	}
	verdict, err := loadAudit(root, selftestStem)
	if err != nil {
		t.Fatal(err)
	}
	entry, _ := verdict.Verdict(selftestRIDSend)
	if errs := verdictClaims(selftestStem, selftestRIDSend, entry, collected.Requirements[0], collected.Tags); len(errs) != 0 {
		t.Fatal(errs)
	}
	for _, field := range []string{fingerprintTests, fingerprintUnits, fingerprintCode, verdictFieldNote} {
		t.Run(field, func(t *testing.T) {
			copy := map[string]any{}
			maps.Copy(copy, entry)
			delete(copy, field)
			if len(verdictClaims(selftestStem, selftestRIDSend, copy, collected.Requirements[0], collected.Tags)) == 0 {
				t.Fatal("missing prerequisite accepted")
			}
		})
	}
	// The proof belongs to its test (ai/META-DECISIONS.md, "Test changes"): the
	// producer the records broke rewritten after they were sealed leaves both
	// covers verified, so the partial audit still stamps. It is the case just
	// outside changed-claim and changed-unit below, which stale a cover and refuse.
	t.Run("changed-producer-stands", func(t *testing.T) {
		files := partialFiles()
		records := partialRecords(t, files)
		changed := strings.Replace(files[selftestProducerPath], "return count", "return count + 1", 1)
		if changed == files[selftestProducerPath] {
			t.Fatal("the producer rewrite changed nothing, so the case tests nothing")
		}
		files[selftestProducerPath] = changed
		putDiscrimination(t, files, records...)
		root := stampTree(t, nil)
		writeFixtureFiles(t, root, files)
		from := stampPending(t, root, selftestStem, map[string]any{selftestRIDSend: partialPending()})
		if _, err := auditStamp(root, selftestStem, from, stampModeNew); err != nil {
			t.Fatalf("a changed producer refused a partial audit whose tests and claims are unchanged: %v", err)
		}
		if len(readStampAudit(t, root)) == 0 {
			t.Fatal("the admitted stamp wrote no audit")
		}
	})
	for _, failure := range []string{"no-records", "one-cover", "changed-claim", "changed-unit", "no-marker", "bad-source", "no-break"} {
		t.Run(failure, func(t *testing.T) {
			files := partialFiles()
			records := partialRecords(t, files)
			switch failure {
			case "no-records":
				records = nil
			case "one-cover":
				records = records[:1]
			case "changed-claim":
				files[selftestCIPath] = strings.Replace(files[selftestCIPath], "receipt accepts zero", "receipt accepts all", 1)
			case "changed-unit":
				files[selftestCIPath] += "expect=stdout:contains=other\n"
			case "no-marker":
				files[selftestSummaryRel] = strings.Replace(files[selftestSummaryRel], " "+partialMarker, "", 1)
			case "bad-source":
				files["standards/rfc/full/rfc9999.txt"] = "2.  Widgets\n\nA widget MUST be green.\n"
			case "no-break":
				// Closed escape validation need not be forged: the claim-level predicate
				// refuses even a structurally verified escape as partial proof.
				cover := Cover{RID: selftestRIDSend, Polarity: PolarityPositive, Unit: selftestCIPath}
				record := records[0]
				record.Route = RouteNoBreak
				if len(partialCoverRefusals(selftestRIDSend, map[Cover][]Tag{cover: nil}, []DiscriminationVerdict{{Record: record, State: ProofVerified}})) == 0 {
					t.Fatal("escape counted as scoped proof")
				}
				return
			}
			putDiscrimination(t, files, records...)
			root := stampTree(t, nil)
			writeFixtureFiles(t, root, files)
			from := stampPending(t, root, selftestStem, map[string]any{selftestRIDSend: partialPending()})
			if _, err := auditStamp(root, selftestStem, from, stampModeNew); err == nil {
				t.Fatal("invalid partial audit stamped")
			}
			if len(readStampAudit(t, root)) != 0 {
				t.Fatal("refusal wrote audit")
			}
		})
	}
}
