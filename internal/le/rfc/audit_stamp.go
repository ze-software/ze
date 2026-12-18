// Design: docs/architecture/core-design.md -- the one writer of standards/rfc/audit/
// Overview: rfc.go -- the types, the paths and the closed sets every reader here shares
// Related: reseal.go -- the writer this shares, and the re-stamp this never performs
//
// audit_stamp.go is `./le rfc audit-stamp`: it adds the verdicts an author has
// just judged to standards/rfc/audit/<stem>/<requirement-id>.json. The author writes the judgement in a
// pending file outside standards/rfc/audit/: the verdict word, the note, the producer keys
// a `code` map cites, and `no_code_path`. This fills the fingerprints the audit
// skill forbids computing by hand -- requirement_sha from the row's text, `tests`
// and `units` from the row's tags, a sha for each cited producer -- and merges
// each stamped verdict into its own file.
//
// The pending file lives OUTSIDE standards/rfc/audit/ because an unstamped verdict there
// fails the validating load, and that load feeds `./le rfc check` and the
// derived standards/rfc/enrolled.txt every session's shell hook builds. One half-written
// verdict would stop every session in the checkout.
//
// By default a requirement that already has a verdict is refused, never
// re-stamped: re-fingerprinting it would declare a judgement fresh that nobody
// re-made. `mode rejudge` is the route for a judgement somebody DID re-make:
// every pending id must already have a verdict, the new entry replaces the old
// one in place with fresh fingerprints, and an `upgrade_reason` is admitted for
// a weak, wrong or partial verdict raised to enforced. reseal owns the mechanical case,
// where nothing was re-judged.
package rfc

import (
	"errors"
	"maps"

	"github.com/ze-software/ze/internal/core/cliio"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// keyFrom is the parameter naming the pending verdicts file.
const keyFrom = "from"

// keyMode is the parameter choosing whether a stamp adds first judgements or
// replaces recorded ones.
const keyMode = "mode"

// stampMode is what one stamp does to the audit file. The zero value is no
// mode, so a caller that never chose one is refused rather than read as either.
type stampMode uint8

const (
	stampModeUnspecified stampMode = iota
	// stampModeNew adds first judgements and refuses an id that has a verdict.
	stampModeNew
	// stampModeRejudge replaces recorded verdicts and refuses an id that has none.
	stampModeRejudge
)

// stampModeWordNew and stampModeWordRejudge are the words the `mode`
// parameter takes, which its declaration in actions.go lists and describes.
const (
	stampModeWordNew     = "new"
	stampModeWordRejudge = "rejudge"
)

// stampModeNames are the words the `mode` parameter takes, one per mode.
var stampModeNames = map[string]stampMode{stampModeWordNew: stampModeNew, stampModeWordRejudge: stampModeRejudge}

// parseStampMode reads the typed `mode` word. An absent word is the default,
// `new`; any word that names no mode is refused, so a typo never falls back to
// the default and refuses what the author meant to replace.
func parseStampMode(word string, given bool) (stampMode, error) {
	if !given {
		return stampModeNew, nil
	}
	mode, known := stampModeNames[word]
	if !known {
		var tb textbuf.Buffer
		return stampModeUnspecified, parseErr(tb.Str("rfc audit-stamp: mode ").Str(pyRepr(word)).
			Str(" is not one of ").Str(pyRepr(sortedKeysOf(stampModeNames))))
	}
	return mode, nil
}

// pendingFileKeys are the keys a pending file may carry. The re-stamp notes
// belong to reseal.
var pendingFileKeys = map[string]bool{
	auditFieldRFC: true, auditFieldRequirements: true,
}

// pendingVerdicts is one pending file, read: its verdicts in the order the
// author wrote them.
type pendingVerdicts struct {
	Verdicts map[string]any
	Order    []string
}

// authoredVerdictKeys are the fields an author writes. Every other verdict
// field is computed by this command or belongs to a re-judgement.
var authoredVerdictKeys = map[string]bool{
	verdictFieldVerdict: true, verdictFieldNote: true, fingerprintCode: true, "no_code_path": true,
}

// rejudgeVerdictKeys are the fields an author writes in re-judge mode: the
// authored ones, and the reason a finding became proof.
var rejudgeVerdictKeys = func() map[string]bool {
	keys := maps.Clone(authoredVerdictKeys)
	keys[verdictFieldUpgradeReason] = true
	return keys
}()

// AuditStampReport is what the command answers: the stem, and the verdicts it
// stamped in the pending file's order.
type AuditStampReport struct {
	Stem     string   `json:"stem"`
	Stamped  []string `json:"stamped"`
	Revision string   `json:"revision,omitempty"`
}

// Text renders one line per stamped verdict, then the count.
func (r AuditStampReport) Text() string {
	var tb textbuf.Buffer
	if r.Revision != "" {
		tb.Str("source ").Str(r.Revision).Byte('\n')
	}
	for _, rid := range r.Stamped {
		tb.Str("stamped ").Str(rid).Byte('\n')
	}
	return tb.Str("stamped ").Int(int64(len(r.Stamped))).Str(" verdict(s) into ").Str(auditRel).
		Byte('/').Str(r.Stem).Str("/. The ledger now needs: ./le rfc update\n").String()
}

// auditStamp stamps every verdict of one pending file and merges them into the
// stem's audit file, creating it when absent.
//
// All or nothing: a refusal of any entry names every refused id and writes
// nothing, so a half-merged file never lands and the author fixes the whole
// list in one pass. The write itself is staged and renamed by replaceAudit,
// which validates the merged file before it replaces the old one.
func auditStamp(tree, rfcStem, fromPath string, mode stampMode) (AuditStampReport, error) {
	return auditStampSource(tree, rfcStem, fromPath, mode, "")
}

// auditStampSource keeps the existing writer and its refusals while choosing
// one source snapshot for the requirement, tags, units and cited code.
func auditStampSource(tree, rfcStem, fromPath string, mode stampMode, source string) (AuditStampReport, error) {
	if mode == stampModeUnspecified {
		return AuditStampReport{}, parseErr(new(textbuf.Buffer).Str("BUG: rfc audit-stamp called with no mode"))
	}
	snapshot, pending, err := auditStampInputs(tree, rfcStem, fromPath, source)
	if err != nil {
		return AuditStampReport{}, err
	}
	collected := snapshot.collected
	audit := snapshot.audits[rfcStem]
	if audit.Verdicts == nil {
		audit.Verdicts = map[string]any{}
	}

	rows := map[string]Requirement{}
	for i := range collected.Requirements {
		req := &collected.Requirements[i]
		if req.RFC == rfcStem {
			rows[req.RID] = *req
		}
	}
	byRID := map[string][]Tag{}
	for _, tag := range collected.Tags {
		byRID[tag.RID] = append(byRID[tag.RID], tag)
	}
	reader := snapshot.reader
	index := newScopeIndex()

	var refused []string
	for _, rid := range pending.Order {
		recorded, judged := audit.Verdict(rid)
		req, held := rows[rid]
		why := stampRefusal(rid, pending.Verdicts[rid], mode, judged, held, len(byRID[rid]), rfcStem)
		if why != "" {
			refused = append(refused, why)
			continue
		}
		verdict, _ := pending.Verdicts[rid].(map[string]any)
		if snapshot.revision != "" {
			partial := verdictValue(verdict) == VerdictPartial
			if req.Annotation != nil {
				partial = partial || req.Annotation.Kind == AnnotationPartial
			}
			if partial {
				refused = append(refused, rid+" source head cannot stamp a partial row or verdict: quotation and discrimination checks need coherent working source; rejudge without source head after that source is ready")
				continue
			}
		}
		if err := stampFingerprints(verdict, req, byRID[rid], reader, index); err != nil {
			refused = append(refused, err.Error())
			continue
		}
		if verdictValue(verdict) == VerdictPartial || (req.Annotation != nil && req.Annotation.Kind == AnnotationPartial) {
			refused = append(refused, verdictClaims(rfcStem, rid, verdict, req, byRID[rid])...)
		}
		if verdictValue(verdict) == VerdictPartial {
			refused = append(refused, checkPartialScopes(reader, []Requirement{req})...)
			refused = append(refused, checkRowQuotes(newEvidenceReader(tree), []Requirement{req})...)
			claims, err := partialProofClaims(tree, req, byRID[rid])
			if err != nil {
				refused = append(refused, err.Error())
			} else {
				refused = append(refused, claims...)
			}
		}
		// The upgrade test compares units, so it runs on the fingerprints just
		// computed. A default-mode entry reaching here has no recorded verdict
		// to move from, because stampRefusal refused every judged one.
		if !judged {
			continue
		}
		if why := rejudgeRefusal(rid, recorded, verdict); why != "" {
			refused = append(refused, why)
		}
	}
	if len(refused) > 0 {
		var tb textbuf.Buffer
		tb.Str(relTo(tree, fromPath)).Str(": refused ").Int(int64(len(refused))).
			Str(" verdict(s), nothing written to ").Str(auditRel).Byte('/').Str(rfcStem).Str("/:")
		for _, why := range refused {
			tb.Str("\n  ").Str(why)
		}
		return AuditStampReport{}, parseErr(&tb)
	}

	// Only the stamped ids are written: each lands in its own file, so a
	// re-judge shows as that one file changed, never as a deletion beside an
	// addition, which the findings ratchet would read as a deleted finding.
	stamped := Audit{Verdicts: map[string]any{}, Order: pending.Order}
	for _, rid := range pending.Order {
		stamped.Verdicts[rid] = pending.Verdicts[rid]
	}
	if err := replaceAudit(tree, rfcStem, stamped); err != nil {
		return AuditStampReport{}, err
	}
	return AuditStampReport{Stem: rfcStem, Stamped: pending.Order, Revision: snapshot.revision}, nil
}

// auditStampInputs retains the normal read order for a working-tree stamp.
// A committed stamp reads its pending code keys first so newly cited producers
// are loaded from the same immutable revision as the tagged units.
func auditStampInputs(tree, stem, fromPath, source string) (auditSource, pendingVerdicts, error) {
	var snapshot auditSource
	var pending pendingVerdicts
	var err error
	if source == "" {
		snapshot.collected, err = Collect(tree)
		if err != nil {
			return auditSource{}, pendingVerdicts{}, err
		}
		snapshot.reader = newSourceReader(tree)
	} else {
		if source != auditSourceHead {
			return auditSource{}, pendingVerdicts{}, errors.New("rfc audit-stamp: source takes only head; omit source to read working-tree source")
		}
		pending, err = readPendingVerdicts(tree, stem, fromPath)
		if err != nil {
			return auditSource{}, pendingVerdicts{}, err
		}
		paths := map[string]bool{}
		for _, rid := range pending.Order {
			verdict, isObject := pending.Verdicts[rid].(map[string]any)
			if !isObject {
				continue // stampRefusal reports the malformed pending entry.
			}
			for _, key := range verdictFingerprintKeys(verdict[fingerprintCode]) {
				rel, _, err := fingerprintKey(key, fromPath)
				if err != nil {
					return auditSource{}, pendingVerdicts{}, err
				}
				paths[rel] = true
			}
		}
		snapshot, err = committedAuditSource(tree, map[string]bool{stem: true}, sortedSet(paths))
		if err != nil {
			return auditSource{}, pendingVerdicts{}, err
		}
	}
	if !snapshot.collected.Enrolled[stem] {
		var tb textbuf.Buffer
		return auditSource{}, pendingVerdicts{}, parseErr(tb.Str(pyRepr(stem)).
			Str(" is not an enrolled stem. `./le rfc check` refuses an audit file for a stem ").
			Str("it does not gate, so a verdict for it has nowhere durable to live"))
	}
	if source == "" {
		pending, err = readPendingVerdicts(tree, stem, fromPath)
		if err != nil {
			return auditSource{}, pendingVerdicts{}, err
		}
	}
	audit, err := loadAudit(tree, stem)
	if err != nil {
		return auditSource{}, pendingVerdicts{}, err
	}
	snapshot.audits = map[string]Audit{stem: audit}
	return snapshot, pending, nil
}

// readPendingVerdicts reads the pending file and answers its verdicts in the
// order the author wrote them.
//
// The file is one object, `rfc` and `requirements` keyed by id, so one pending
// file judges many rows of one RFC, and it must name the stem the command was given: a file for another RFC merged here
// would judge rows it never read. It carries no date: each verdict's history
// is its own file's git log.
func readPendingVerdicts(tree, rfcStem, fromPath string) (pendingVerdicts, error) {
	rel := relTo(tree, fromPath)
	var tb textbuf.Buffer
	raw, err := cliio.ReadFile(fromPath)
	if err != nil {
		return pendingVerdicts{}, parseErr(tb.Str(rel).Str(": cannot read: ").Err(err))
	}
	document, order, err := decodeOrdered(raw)
	if err != nil {
		return pendingVerdicts{}, parseErr(tb.Str(rel).Str(": cannot read: ").Err(err))
	}
	data, isObject := document.(map[string]any)
	if !isObject {
		return pendingVerdicts{}, parseErr(tb.Str(rel).Str(": expected a JSON object, got ").
			Str(pyTypeName(document)))
	}
	if err := rejectUnknownKeys(data, pendingFileKeys, rel); err != nil {
		return pendingVerdicts{}, err
	}
	stem, _ := data["rfc"].(string)
	if stem != rfcStem {
		return pendingVerdicts{}, parseErr(tb.Str(rel).Str(": 'rfc' is ").Str(pyRepr(data["rfc"])).
			Str(" but the command names ").Str(pyRepr(rfcStem)).
			Str(". A pending file judges one RFC's rows, and it merges into that RFC's file alone"))
	}
	verdicts, isObject := data["requirements"].(map[string]any)
	if !isObject {
		return pendingVerdicts{}, parseErr(tb.Str(rel).Str(": 'requirements' must be an object"))
	}
	if len(verdicts) == 0 {
		return pendingVerdicts{}, parseErr(tb.Str(rel).Str(": 'requirements' names no verdict. A pending ").
			Str("file that judges nothing cannot be told from one whose verdicts went to the wrong key"))
	}
	return pendingVerdicts{
		Verdicts: verdicts,
		Order:    order.child("requirements").orderOf(verdicts),
	}, nil
}

// stampRefusal answers why one pending verdict cannot be stamped, or "" when it
// can.
//
// Each refusal is an entry the gate would read as a claim nobody can check, or
// as a judgement nobody made: a row that already has a verdict, a row that does
// not exist, a field the author does not own, a word outside the closed
// vocabulary, `enforced` over no test, and `not-applicable` over a row a test
// exercises. The remaining schema -- a non-empty note, `no_code_path` only on
// `not-applicable` -- is judged by validateVerdict when the merged file is
// staged, before anything is written.
//
// The mode decides only the first test and the authored keys. The default mode
// refuses a row that already has a verdict, and re-judge mode refuses a row that
// has none, so a first judgement never carries an `upgrade_reason`.
func stampRefusal(rid string, entry any, mode stampMode, judged, held bool, tagCount int, rfcStem string) string {
	var tb textbuf.Buffer
	if judged && mode == stampModeNew {
		return tb.Str(rid).Str(" already has a verdict in ").Str(auditRecordRel(rfcStem, rid)).
			Str(". A re-judgement nobody made must not look fresh: re-read the tests, then ").
			Str("replace the verdict with `mode rejudge`").String()
	}
	if !judged && mode == stampModeRejudge {
		return tb.Str(rid).Str(" has no verdict in ").Str(auditRecordRel(rfcStem, rid)).
			Str(" to re-judge. A first judgement is stamped without `mode rejudge`").String()
	}
	if !held {
		return tb.Str(rid).Str(" is not a requirement row of standards/rfc/short/").Str(rfcStem).
			Str(".md. A verdict judges a row, so fix the id or add the row first").String()
	}
	verdict, isObject := entry.(map[string]any)
	if !isObject {
		return tb.Str(rid).Str(" must be an object, got ").Str(pyTypeName(entry)).String()
	}
	authored := authoredVerdictKeys
	if mode == stampModeRejudge {
		authored = rejudgeVerdictKeys
	}
	for _, key := range sortedKeysOf(verdict) {
		if !authored[key] {
			return tb.Str(rid).Str(" carries ").Str(pyRepr(key)).Str(", which an author does not ").
				Str("write here: the fingerprints are computed by this command, and 'upgrade_reason' ").
				Str("belongs to `mode rejudge`. Write only ").Str(pyRepr(sortedKeysOf(authored))).String()
		}
	}
	if code, isMap := verdict[fingerprintCode].(map[string]any); isMap {
		for _, key := range sortedKeysOf(code) {
			if code[key] != "" {
				return tb.Str(rid).Str(" code ").Str(pyRepr(key)).Str(" carries a value. Leave it ").
					Str("empty: a fingerprint is computed, never written by hand").String()
			}
		}
	}
	word, _ := verdict["verdict"].(string)
	if _, known := auditVerdicts[word]; !known {
		return tb.Str(rid).Str(" has verdict ").Str(pyRepr(verdict["verdict"])).
			Str(", which is not one of ").Str(pyRepr(AuditVerdicts())).
			Str(". The vocabulary is closed (ai/skills/ze-rfc-audit.md)").String()
	}
	if word == VerdictEnforced && tagCount == 0 {
		return tb.Str(rid).Str(" is 'enforced' but no `RFC requirement:` tag names it, so there is ").
			Str("no test to fingerprint. Tag the tests first, or record the verdict the evidence ").
			Str("supports").String()
	}
	if word == VerdictNotApplicable && tagCount > 0 {
		return tb.Str(rid).Str(" is 'not-applicable' but ").Int(int64(tagCount)).
			Str(" tag(s) name it. If a test can exercise it, a reachable code path exists, and ").
			Str("a verdict citing no test would read stale over the tests that do").String()
	}
	return ""
}

// rejudgeRefusal answers why one re-judged verdict cannot replace the recorded
// one, or "" when it can. It reads the fingerprints stampFingerprints has just
// computed, because the upgrade test compares units.
//
// A weak, wrong or partial verdict raised to `enforced` over units byte-identical to the
// recorded ones needs an `upgrade_reason`: upgradeOverUnchangedUnits is the
// test `./le rfc check` applies to the same move, so the stamp refuses here
// what the gate would refuse at commit. A reason is accepted on any weak, wrong
// or partial verdict raised to `enforced`, units changed or not, and refused on
// a move that is not such an upgrade, because in the file it reads as the
// justification of an upgrade that never happened.
func rejudgeRefusal(rid string, recorded, verdict map[string]any) string {
	var tb textbuf.Buffer
	_, carriesReason := verdict[verdictFieldUpgradeReason]
	if !findingUpgrade(recorded, verdict) {
		if !carriesReason {
			return ""
		}
		return tb.Str(rid).Str(" carries 'upgrade_reason' but moves ").Str(pyRepr(verdictValue(recorded))).
			Str(" to ").Str(pyRepr(verdictValue(verdict))).Str(". A reason is written only when a ").
			Str("'weak', 'wrong' or 'partial' verdict becomes 'enforced'").String()
	}
	if !upgradeOverUnchangedUnits(recorded, verdict) {
		return ""
	}
	if upgradeReasonGiven(verdict) {
		return ""
	}
	return tb.Str(rid).Str(" moves ").Str(pyRepr(verdictValue(recorded))).Str(" to 'enforced' while every ").
		Str("tagged unit is byte-identical to the recorded one. Fix the test, which moves its unit ").
		Str("fingerprint, or write 'upgrade_reason': what you re-read and why the earlier judgement ").
		Str("was wrong").String()
}

// stampFingerprints writes the fingerprints of one pending verdict in place.
//
// `not-applicable` cites no test, so it records no `tests` and no `units`,
// which the gate reads as the same state as empty ones. Every other verdict
// records one entry per tag, keyed as the freshness rule keys them, so the
// first `./le rfc check` after the stamp reads it fresh.
func stampFingerprints(verdict map[string]any, req Requirement, tags []Tag,
	reader *sourceReader, index *scopeIndex) error {
	verdict["requirement_sha"] = AuditRequirementSHA(req)
	if verdict["verdict"] != VerdictNotApplicable && len(tags) > 0 {
		units, err := unitSHAs(tagKeys(tags, reader, index), reader, index, auditWhere(req, fingerprintUnits))
		if err != nil {
			return err
		}
		verdict[fingerprintTests] = anyMap(taggedUnitSHAs(tags, reader, index))
		verdict[fingerprintUnits] = anyMap(units)
	}
	code, isObject := verdict[fingerprintCode].(map[string]any)
	if !isObject {
		return nil
	}
	for _, key := range sortedKeysOf(code) {
		sha, err := unitSHAs([]string{key}, reader, index, auditWhere(req, fingerprintCode))
		if err != nil {
			return err
		}
		code[key] = sha[key]
	}
	return nil
}
