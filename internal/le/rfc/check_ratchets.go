// Design: docs/architecture/core-design.md -- the rfc area, as one command
// Related: check.go -- the centralized check driver that orders these ratchets
// Related: check_baseline.go -- the committed snapshots each ratchet compares
//
// check_ratchets.go holds the monotonic checks over requirements and evidence.
package rfc

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/core/textbuf"
)

const minCorrectionQuote = 24

var (
	correctionOpenRE    = regexp.MustCompile(`^(Correction|Retired)\s+(\d{4}-\d{2}-\d{2})\s*:`)
	correctionRIDRE     = regexp.MustCompile("`([A-Za-z0-9][A-Za-z0-9.\\-]*-\\d+)`")
	correctionQuoteRE   = regexp.MustCompile(`"([^"]+)"`)
	correctionSectionRE = regexp.MustCompile(`§\s*([0-9A-Za-z]+(?:\.[0-9A-Za-z]+)*)`)
)

func requirementWhere(req Requirement) string {
	if req.Source == "" {
		return req.RID
	}
	var tb textbuf.Buffer
	return tb.Str(req.Source).Byte(':').Int(int64(req.Line)).String()
}

func highWater(ids map[string]bool) map[string]int {
	out := map[string]int{}
	for rid := range ids {
		match := idRE.FindStringSubmatch(rid)
		if match == nil {
			continue
		}
		ordinal, err := strconv.Atoi(match[2])
		if err == nil && ordinal > out[match[1]] {
			out[match[1]] = ordinal
		}
	}
	return out
}

// checkIDAllocation anchors new IDs to their citations and preserves allocated
// IDs through citation corrections. The section encoded in a permanent ID also
// keeps its original high-water mark, even when the citation changes.
//
// A retired id (retired, from retiredIDs) is refused wherever a row carries it,
// including a row HEAD^ already held. The high-water mark alone cannot catch
// it: the mark is derived from the ids HEAD^ holds, so retiring the highest
// ordinal of a section lowers the mark, and the next commit could allocate
// that id again. Only the retirement record still remembers it.
func checkIDAllocation(requirements []Requirement, baseline, unreadable, retired map[string]bool, known bool) []string {
	var errs []string
	for reqIndex := range requirements {
		req := &requirements[reqIndex]
		if !retired[req.RID] {
			continue
		}
		var tb textbuf.Buffer
		errs = append(errs, tb.Str(requirementWhere(*req)).Str(": ").Str(req.RID).
			Str(" reuses a retired id. A `Retired` paragraph in ").Str(correctionRel).Byte('/').Str(req.RFC).
			Str(".md retired it, and a retired id is never allocated again: every test, extraction mapping and audit verdict that ever named it would silently point at a different obligation. Take the next free ordinal of the section").String())
	}
	if !known {
		return errs
	}
	marks := highWater(baseline)
	for reqIndex := range requirements {
		req := &requirements[reqIndex]
		if baseline[req.RID] || unreadable[req.RFC] {
			continue
		}
		if retired[req.RID] {
			continue
		}
		match := idRE.FindStringSubmatch(req.RID)
		if match == nil {
			continue
		}
		section := req.Section
		if section == "" {
			section = noSection
		}
		var want textbuf.Buffer
		wantHead := want.Str(Prefix(req.RFC)).Byte('-').Str(section).String()
		if match[1] != wantHead {
			var tb textbuf.Buffer
			errs = append(errs, tb.Str(requirementWhere(*req)).Str(": new id ").Str(pyRepr(req.RID)).
				Str(" disagrees with its section (").Str(section).Str("); expected ").
				Str(wantHead).Str("-<n>. A new id must be anchored to the section it cites.").String())
		}
		ordinal, err := strconv.Atoi(match[2])
		if err != nil {
			continue
		}
		mark, held := marks[match[1]]
		if !held || ordinal > mark {
			continue
		}
		var tb textbuf.Buffer
		errs = append(errs, tb.Str(req.Source).Byte(':').Int(int64(req.Line)).Str(": ").
			Str(req.RID).Str(" reuses a retired id. ").Str(match[1]).Str(" has allocated up to -").
			Int(int64(mark)).Str("; a new requirement must take -").Int(int64(mark+1)).
			Str(" or higher. Reusing an id silently re-points every test tagged ").Str(req.RID).
			Str(" at a different obligation.").String())
	}
	return errs
}

func checkEnrolment(tree string, current, baseline, summaries, signed map[string]bool) []string {
	var errs []string
	if len(current) == 0 {
		errs = append(errs, "nothing is enrolled: no summary under standards/rfc/short/ declares `| Enrolment | enrolled |`. The gate refuses to report clean while enforcing nothing (ai/rules/evidence.md)")
	}
	for _, rfc := range sortedMissing(baseline, current) {
		var tb textbuf.Buffer
		errs = append(errs, tb.Str(rfc).Str(" was un-enrolled. Enrolment is monotonic: an RFC whose MUSTs were gated cannot stop being gated. Restore `| Enrolment | enrolled |` in its summary's Meta table").String())
	}
	for _, rfc := range sortedMissing(current, summaries) {
		var tb textbuf.Buffer
		errs = append(errs, tb.Str(rfc).Str(" is enrolled but standards/rfc/short/").Str(rfc).Str(".md does not exist -- there is no requirement list to enforce").String())
	}
	for _, rfc := range sortedSet(current) {
		if _, held := SourceText(tree, rfc); held {
			continue
		}
		var tb textbuf.Buffer
		errs = append(errs, tb.Str(rfc).Str(" is enrolled but there is no source text at ").Str(sourceTextHomes(rfc)).
			Str(" -- without it the summary is validated only against itself, so a requirement the document does not contain cannot be caught and a requirement it does contain can be missing invisibly. Before enrolling, ").
			Str(sourceFetchAdvice(tree, rfc)).String())
	}
	// Every enrolled RFC owes a sign-off, not only the ones this commit
	// enrolled. The clause said "newly" until 2026-09-21 and grandfathered the
	// rest, which is how 125 documents came to be gated on a requirement list
	// nobody had read against the RFC (owner directive, 2026-09-21).
	for _, rfc := range sortedSet(current) {
		if signed[rfc] {
			continue
		}
		var tb textbuf.Buffer
		errs = append(errs, tb.Str(rfc).Str(" is enrolled with no valid extraction sign-off at standards/rfc/extraction/").Str(rfc).
			Str(".json. Enrolling gates the requirements the summary LISTS; nothing bounds what it MISSED until the source text has been walked site by site (ai/rules/rfc-conformance.md, the walk of a requirement list). Run: ./le rfc extraction create stem ").Str(rfc).
			Str(", then classify every site and section").String())
	}
	return errs
}

// checkCoverageRatchet refuses a requirement that lost a polarity it held at
// HEAD. held is HEAD's cover set, keyed by the unit each tag sat in, and
// approvals is this commit session's `./le rfc approve` rows, unit to reason.
//
// Two losses are accepted. One is owner-ruled: a tag move to a
// {single-polarity} row (OWNER RULING 6(b), 2026-10-02) or an absent feature
// recorded as a {gap} (OWNER RULING 8(g)). ownerRuledMove says which. The other
// is the negative test of a {lower-layer} row, which does not owe one. heldOwed
// has already taken that cover out of held, so it is not judged here.
func checkCoverageRatchet(requirements []Requirement, tags []Tag, enrolled map[string]bool,
	held map[Cover][]Tag, baselineEnrolled map[string]bool, approvals map[string]string) []string {
	current := baselinePolarities(tags)
	baseline := heldPolarities(held)
	seen := map[string]bool{}
	var errs []string
	for _, req := range requirements {
		if !enrolled[req.RFC] || !baselineEnrolled[req.RFC] || seen[req.RID] {
			continue
		}
		was := baseline[req.RID]
		var lost []string
		for polarity := range was {
			if current[req.RID][polarity] {
				continue
			}
			if ownerRuledMove(req, polarity, held, approvals) {
				continue
			}
			lost = append(lost, polarity)
		}
		if len(lost) == 0 {
			continue
		}
		slices.Sort(lost)
		seen[req.RID] = true
		var tb textbuf.Buffer
		errs = append(errs, tb.Str(requirementWhere(req)).Str(": ").Str(req.RID).
			Str(" is no longer proven -- the ").Str(strings.Join(lost, "/")).
			Str(" test(s) that covered it at HEAD are gone. Coverage is monotonic: evidence that existed cannot quietly stop existing. Restore the test, or retire the requirement id if the obligation itself is gone. An annotation does not substitute for proof that was already there, with two exceptions. The first is a loss the owner ruled, which needs both an `./le rfc approve` row for every unit that lost the tag and a {single-polarity} (a tag move) or {gap} (an absent feature) annotation on this row, each citing the same `owner ruling <id>`. The second is the negative test of a {lower-layer} row that carried the same annotation at HEAD^, when no `mutant` or `revert` record at HEAD proves that test").String())
	}
	return errs
}

func checkEvidenceRatchet(requirements []Requirement, tags []Tag, enrolled map[string]bool,
	carriers []Carrier, baseline map[string]map[string]bool, baselineEnrolled map[string]bool) []string {
	current := nonunitEvidence(tags, carriers)
	seen := map[string]bool{}
	var errs []string
	for _, req := range requirements {
		if !enrolled[req.RFC] || !baselineEnrolled[req.RFC] || seen[req.RID] {
			continue
		}
		var lost, kept []string
		for label := range baseline[req.RID] {
			if !current[req.RID][label] {
				lost = append(lost, label)
			}
		}
		if len(lost) == 0 {
			continue
		}
		for label := range current[req.RID] {
			kept = append(kept, label)
		}
		slices.Sort(lost)
		slices.Sort(kept)
		still := "nothing but unit tests"
		if len(kept) > 0 {
			still = strings.Join(kept, ", ")
		}
		seen[req.RID] = true
		var tb textbuf.Buffer
		errs = append(errs, tb.Str(requirementWhere(req)).Str(": ").Str(req.RID).
			Str(" has lost its ").Str(strings.Join(lost, "/")).Str(" evidence -- the test(s) of that kind that proved it at HEAD are gone, leaving ").Str(still).
			Str(". Non-unit evidence is monotonic and each tier ratchets on its own: a unit test proves the algorithm, a functional test proves the daemon exposes the behavior, an interop test proves a peer accepts it, and a nightly-tier binding never substitutes for a verify-tier one. Restore the test, or retire the requirement id if the obligation itself is gone. No annotation satisfies this").String())
	}
	return errs
}

// lostRequirementIDs answers, sorted, the ids of held that no row carries now
// and that no paragraph retires. It is the one rule of a lost requirement, asked
// by checkRetiredRequirements over a tree and by the commit judge over a summary.
func lostRequirementIDs(held, live, retired map[string]bool) []string {
	return slices.DeleteFunc(sortedSet(held), func(rid string) bool {
		if live[rid] {
			return true
		}
		return retired[rid]
	})
}

// checkRetiredRequirements refuses an id of an enrolled RFC that HEAD^ held and
// the summary no longer carries. The one accepted disappearance is an id in
// retired (retiredIDs): a row no sentence of the RFC states, retired by a
// dated paragraph that records the sections read (owner decision D-2,
// 2026-09-26).
func checkRetiredRequirements(requirements []Requirement, enrolled, baselineIDs,
	baselineEnrolled, stems, baselineStems map[string]bool, parseByStem map[string]string,
	retired map[string]bool) []string {
	live := map[string]bool{}
	for _, req := range requirements {
		live[req.RID] = true
	}
	known := map[string]bool{}
	for stem := range stems {
		known[stem] = true
	}
	for stem := range baselineStems {
		known[stem] = true
	}
	ordered := sortedSet(known)
	sort.Slice(ordered, func(i, j int) bool { return len(ordered[i]) > len(ordered[j]) })
	silent := map[string]bool{}
	for stem := range parseByStem {
		silent[stem] = true
	}
	for stem := range baselineStems {
		if !stems[stem] {
			silent[stem] = true
		}
	}
	var errs []string
	for _, rid := range lostRequirementIDs(baselineIDs, live, retired) {
		stem := ""
		for _, candidate := range ordered {
			if hasRIDStem(rid, candidate) {
				stem = candidate
				break
			}
		}
		if stem == "" || !enrolled[stem] || !baselineEnrolled[stem] || silent[stem] {
			continue
		}
		var tb textbuf.Buffer
		errs = append(errs, tb.Str(rid).Str(" was in standards/rfc/short/").Str(stem).
			Str(".md at ").Str(priorRevision).Str(" and is now gone. Requirement ids are permanent: deleting the line retires the obligation silently, which is exactly the move that makes a compliance claim rot. Restore the line (edit its TEXT under the same id if the wording was wrong), and annotate it if it is not met. A row that no sentence of the RFC states is retired by a `Retired <YYYY-MM-DD>:` paragraph in ").
			Str(correctionRel).Byte('/').Str(stem).Str(".md naming the id in backticks and every section read as §<n>, after its tags have moved (standards/rfc/corrections/README.md)").String())
	}
	return errs
}

// correctionRel is where a level correction is RECORDED, beside the audit
// verdicts and the extraction sign-offs rather than inside the summary.
//
// A summary is a working reference: an implementer opens it to learn what the
// RFC obliges, and every line that instead narrates what this repository once
// got wrong is a line they have to read past (owner directive, 2026-09-21).
// The record still has to exist, because a row leaving the gated population
// with nothing recorded is the silent loss checkLevelRatchet exists to catch.
// So it moves rather than going away.
const correctionRel = CorrectionRel

// loadCorrections reads one RFC's correction record.
//
// An absent file is not an error: most RFCs have never had a level corrected,
// and the ratchet's own refusal is what reports a correction that is owed.
func loadCorrections(tree, stem string) []correction {
	var tb textbuf.Buffer
	path := treePath(tree, correctionRel, tb.Str(stem).Str(".md").String())
	text, err := os.ReadFile(path) // #nosec G304 -- a record under the checkout
	if err != nil {
		return nil
	}
	return parseCorrections(string(text))
}

// retires reports whether this paragraph retires rid: a `Retired` paragraph
// whose FIRST backticked id is rid and that records at least one section read.
// No quote is asked for, because the row is retired for having no sentence to
// quote; the § references are the record of the search that found none.
//
// Only the first id, because the ids after it are where the retired row's tags
// moved, the row that states the obligation instead. Read as retired, each
// would be a live row the gate refuses to keep and an id it frees.
func (c *correction) retires(rid string) bool {
	if c.Kind != correctionRetirement {
		return false
	}
	if len(c.Sections) == 0 {
		return false
	}
	if len(c.RIDs) == 0 {
		return false
	}
	return c.RIDs[0] == rid
}

// retiredIDs reads every standards/rfc/corrections/<stem>.md of the tree and answers the
// ids a retirement paragraph there retires. An id counts only from the record
// of its own stem, so a paragraph filed under another RFC retires nothing. An
// absent directory is no retirement; any other read failure is an error,
// because an unread record would turn every retirement into a refusal and,
// worse, every retired id back into a free one.
func retiredIDs(tree string) (map[string]bool, error) {
	retired := map[string]bool{}
	entries, err := os.ReadDir(treePath(tree, correctionRel))
	if errors.Is(err, fs.ErrNotExist) {
		return retired, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", correctionRel, err)
	}
	for _, entry := range entries {
		stem, isRecord := strings.CutSuffix(entry.Name(), ".md")
		if !isRecord {
			continue
		}
		if entry.IsDir() {
			continue
		}
		if stem == "README" {
			continue
		}
		text, err := os.ReadFile(treePath(tree, correctionRel, entry.Name())) // #nosec G304 -- a record under the checkout
		if err != nil {
			return nil, fmt.Errorf("read %s/%s: %w", correctionRel, entry.Name(), err)
		}
		maps.Copy(retired, retiredBy(string(text), stem))
	}
	return retired, nil
}

// retiredBy answers the ids the correction record of stem retires. An id of
// another document counts for nothing there.
func retiredBy(record, stem string) map[string]bool {
	retired := map[string]bool{}
	for _, correction := range parseCorrections(record) {
		for _, rid := range correction.RIDs {
			if hasRIDStem(rid, stem) && correction.retires(rid) {
				retired[rid] = true
			}
		}
	}
	return retired
}

func parseCorrections(text string) []correction {
	lines := strings.Split(text, "\n")
	var out []correction
	for start := 0; start < len(lines); {
		if strings.TrimSpace(lines[start]) == "" {
			start++
			continue
		}
		end := start
		for end < len(lines) && strings.TrimSpace(lines[end]) != "" {
			end++
		}
		body := make([]string, 0, end-start)
		for _, line := range lines[start:end] {
			body = append(body, strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), ">")))
		}
		open := correctionOpenRE.FindStringSubmatch(body[0])
		if open != nil {
			joined := strings.Join(body, " ")
			correction := correction{Kind: correctionLevel, Date: open[2], Line: start + 1}
			if open[1] == "Retired" {
				correction.Kind = correctionRetirement
			}
			for _, match := range correctionRIDRE.FindAllStringSubmatch(joined, -1) {
				correction.RIDs = append(correction.RIDs, match[1])
			}
			for _, match := range correctionQuoteRE.FindAllStringSubmatch(joined, -1) {
				correction.Quotes = append(correction.Quotes, match[1])
			}
			for _, match := range correctionSectionRE.FindAllStringSubmatch(joined, -1) {
				correction.Sections = append(correction.Sections, match[1])
			}
			out = append(out, correction)
		}
		start = end
	}
	return out
}

func squashWhitespace(text string) string { return strings.Join(strings.Fields(text), " ") }

func correctionAuthorizes(rid string, corrections []correction, source string) bool {
	haystack := quoteHaystack(source)
	for _, correction := range corrections {
		if correction.Kind != correctionLevel {
			continue
		}
		named := false
		for _, one := range correction.RIDs {
			if one == rid {
				named = true
			}
		}
		if !named {
			continue
		}
		for _, quote := range correction.Quotes {
			quote = quoteNeedle(quote)
			if len(quote) >= minCorrectionQuote && strings.Contains(haystack, quote) {
				return true
			}
		}
	}
	return false
}

// leftGatedLevels reports whether a row that stood at the level was is gated no
// longer. An empty was is a row nobody held, which left nothing. Such a row
// passes only with a correction correctionAuthorizes accepts. checkLevelRatchet
// and the commit judge share both functions, over an RFC enrolled before and
// after.
func leftGatedLevels(was string, now *Requirement) bool {
	if !gatedLevels[was] {
		return false
	}
	return !now.Gated()
}

func checkLevelRatchet(tree string, requirements []Requirement, enrolled map[string]bool,
	levels map[string]string, baselineEnrolled map[string]bool) []string {
	seen := map[string]bool{}
	corrections := map[string][]correction{}
	sources := map[string]string{}
	var errs []string
	for index := range requirements {
		req := requirements[index]
		was := levels[req.RID]
		if !enrolled[req.RFC] {
			continue
		}
		if !baselineEnrolled[req.RFC] {
			continue
		}
		if !leftGatedLevels(was, &req) {
			continue
		}
		if seen[req.RID] {
			continue
		}
		seen[req.RID] = true
		if _, loaded := corrections[req.RFC]; !loaded {
			corrections[req.RFC] = loadCorrections(tree, req.RFC)
			sources[req.RFC], _ = SourceText(tree, req.RFC)
		}
		var tb textbuf.Buffer
		section := tb.Str("section ").Str(req.Section).String()
		if req.Section == noSection {
			section = "no section cited"
		}
		if sources[req.RFC] == "" {
			errs = append(errs, tb.Reset().Str(requirementWhere(req)).Str(": ").Str(req.RID).Str(" (").Str(section).
				Str(") moved [").Str(was).Str("] -> [").Str(req.Level).
				Str("] and the RFC's own text is not in the repository, so no correction can be checked against it. Fetch it to standards/rfc/full/").Str(req.RFC).Str(".txt or standards/rfc/drafts/").Str(req.RFC).Str(".txt, then record the correction").String())
			continue
		}
		if correctionAuthorizes(req.RID, corrections[req.RFC], sources[req.RFC]) {
			continue
		}
		errs = append(errs, tb.Reset().Str(requirementWhere(req)).Str(": ").Str(req.RID).Str(" (").Str(section).
			Str(") moved [").Str(was).Str("] -> [").Str(req.Level).
			Str("] and left the gated MUST-level population with nothing recorded. Gating is monotonic: the row keeps its id and its tests, so no other ratchet sees the loss, while every coverage obligation attached to it disappears. Record the correction in ").Str(correctionRel).Str("/").Str(req.RFC).
			Str(".md as a paragraph opening 'Correction <YYYY-MM-DD>:', naming `").Str(req.RID).
			Str("` and quoting, in double quotes, at least 24 characters of the RFC sentence that states the lower strength. If the RFC does say MUST, restore the level instead").String())
	}
	return errs
}

// newSummaryDebt is what a summary owes when its tree gains it and does not
// enroll it. Zero is no answer.
type newSummaryDebt uint8

const (
	newSummaryUnspecified newSummaryDebt = iota
	// newSummarySettled is a summary that may stand as it is.
	newSummarySettled
	// newSummaryUnread is one whose Meta table or checklist does not parse.
	newSummaryUnread
	// newSummaryUngated is one with gated requirements no gate checks.
	newSummaryUngated
	// newSummaryEmpty is one with no gated requirement over a text that states
	// MUST-level obligations.
	newSummaryEmpty
)

// newSummaryOwes judges one summary that is new to its tree and not enrolled.
// checkNewSummaries asks it over a tree and the commit judge over a commit, so
// the two cannot disagree. parseProblem is what no reader could parse, and gated
// the count of gated rows. count is the number a refusal states: the gated rows,
// or the MUST-level keywords of the source text. inventory is asked only for a
// summary with no gated row.
func newSummaryOwes(meta *Meta, parseProblem string, gated int,
	inventory func() (*Inventory, error)) (debt newSummaryDebt, count int) {
	// An out-of-scope summary is the one un-enrolled shape that is
	// allowed to declare gated MUSTs. It declares them precisely so
	// they are not lost: the extraction is done and the FEATURE is
	// what the owner declined, so demanding enrolment here would
	// pressure the next author to delete the checklist instead, which
	// is the failure checkRetiredRequirements exists to prevent.
	// checkOutOfScope holds the other half: such a summary may not
	// claim public support.
	if meta.OutOfScope() {
		return newSummarySettled, 0
	}
	if parseProblem != "" {
		return newSummaryUnread, 0
	}
	if gated > 0 {
		return newSummaryUngated, gated
	}
	found, err := inventory()
	if err != nil {
		// refuse-by-default: guards checkNewSummaries -- an unreadable text is an error of its own, from checkSourcesReadable over a tree and from trackedLeaves.failed over a commit
		return newSummarySettled, 0
	}
	if found == nil {
		return newSummarySettled, 0
	}
	if found.KeywordSites == 0 {
		return newSummarySettled, 0
	}
	return newSummaryEmpty, found.KeywordSites
}

func checkNewSummaries(deriver *Deriver, stems, baselineStems, enrolled map[string]bool,
	requirements []Requirement, parseByStem map[string]string, baselineKnown bool,
	metas map[string]Meta) []string {
	if !baselineKnown || len(baselineStems) == 0 {
		return nil
	}
	gated := gatedCounts(requirements)
	var errs []string
	for _, stem := range sortedMissing(stems, baselineStems) {
		if enrolled[stem] {
			continue
		}
		meta := metas[stem]
		debt, count := newSummaryOwes(&meta, parseByStem[stem], gated[stem], func() (*Inventory, error) {
			return deriver.Inventory(stem, gated[stem])
		})
		var tb textbuf.Buffer
		switch debt {
		case newSummarySettled:
		case newSummaryUnread:
			errs = append(errs, tb.Str("standards/rfc/short/").Str(stem).Str(".md is new and does not parse: ").Str(parseByStem[stem]).Str(". A new summary must parse before it can be enrolled").String())
		case newSummaryUngated:
			errs = append(errs, tb.Str("standards/rfc/short/").Str(stem).Str(".md is new and declares ").Int(int64(count)).
				Str(" gated MUST-level requirement(s), but does not declare `| Enrolment | enrolled |` -- so none of them is checked. Enroll it in its own Meta table (see ai/skills/ze-rfc.md), classifying each requirement as tested or with one declared annotation kind: ").
				Str(strings.Join(AnnotationKinds(), ", ")).Str(". A derived annotation names rows already classified").String())
		case newSummaryEmpty:
			errs = append(errs, tb.Str("standards/rfc/short/").Str(stem).Str(".md is new and declares NO MUST-level requirement, but the source text has ").Int(int64(count)).
				Str(" MUST-level keyword(s) outside any RFC 2119 key-words paragraph this gate recognizes. An absent summary is indistinguishable from a compliant one. Enroll the stem, with the obligations extracted; when those keywords are not requirements on a speaker (a key-words paragraph written \"keywords\", or \"defined in RFC 2119\", is invisible to the exclusion), record that at each site as not-a-requirement in standards/rfc/extraction/").Str(stem).
				Str(".json -- the sign-off enrolling requires anyway").String())
		case newSummaryUnspecified:
			panic("BUG: checkNewSummaries: newSummaryOwes answered no debt")
		}
	}
	return errs
}

// discriminationInput is everything the ninth ratchet compares: what the tree
// proves, what it claims, and what HEAD held of both.
//
// A struct rather than eight parameters, in the shape auditFreshnessInput
// already has: the ratchet reads five sets and a caller passing them
// positionally can swap two maps of the same type with nothing to catch it.
type discriminationInput struct {
	Verdicts     []DiscriminationVerdict
	Requirements []Requirement
	// Gated is the requirement ids a tag can owe a proof of: MUST-level, and
	// declared by an enrolled RFC.
	Gated map[string]bool
	// Covers is every tagged unit in the working tree, with the tags that sit
	// in it.
	Covers map[Cover][]Tag
	// HeadCovers is that same set at the tip commit, carrying the tags so a
	// violation can name a file and a line. The obligation is computed FROM it
	// and never from the working tree, so one session's uncommitted tag is
	// nobody else's violation.
	HeadCovers map[Cover][]Tag
	// PriorCovers is the cover set of the commit BEFORE the tip, and PriorKnown
	// is false where git could not answer. A tag the tip commit added against
	// it owes its proof in that commit.
	PriorCovers map[Cover]bool
	PriorKnown  bool
	// BacklogCovers is the cover set of the pushed branch and BacklogRef names
	// it, empty when that ref does not resolve. The unproven backlog is
	// MEASURED against it and never billed.
	BacklogCovers map[Cover]bool
	BacklogRef    string
	// HeadRecords is the recorded set at HEAD, one key per recorded cover, with
	// a value that says whether a record proves it (baselineDiscrimination).
	// Only the keys are read here. HeadKnown is false when git could not answer,
	// where the monotonic branch judges nothing.
	HeadRecords map[Cover]bool
	// HeadRecordDetails holds the full discrimination records at HEAD, keyed by
	// Cover, when HeadKnown is true. Used alongside PriorRecords to refuse any
	// downgrade from RouteMutant to RouteRevert.
	HeadRecordDetails map[Cover]DiscriminationRecord
	HeadKnown         bool
	// PriorRecords holds the full discrimination records at HEAD^, keyed by
	// Cover, and PriorRecordsKnown is false when HEAD^ does not exist or could
	// not be read. Used by the change-scoped route ratchet and downgrade check.
	PriorRecords      map[Cover]DiscriminationRecord
	PriorRecordsKnown bool
	// Carriers decides which proof route a new tag's violation names.
	Carriers []Carrier
	// Sources reads the working tree and Index resolves a unit key inside one
	// text, so a stale record can be compared with what HEAD holds for the same
	// file and a tagged unit can be read at both revisions.
	Sources *sourceReader
	Index   *scopeIndex
	// HeadSources reads the HEAD text of every file a record fingerprints, and
	// HeadBlobsKnown is false when git could not answer, where the stale branch
	// judges nothing. A reader rather than the map, because the stale branch
	// resolves a fingerprint key inside that text and resolveKeyText takes the
	// same lookup for either revision.
	HeadSources    *sourceReader
	HeadBlobsKnown bool
	// HeadTagBlobs is the HEAD text of every file carrying a tag at HEAD. It is
	// read by the changed-unit MEASUREMENT, which reports and never refuses.
	HeadTagBlobs map[string]string
}

// checkDiscriminationRatchet judges the recorded proofs against the corpus.
//
// Five refusals. One names a requirement no summary declares, so it proves an
// obligation nobody has written down. One claims a tagged unit a second record
// already claims, and a duplicate is not cosmetic: the proven count is
// published, and two rows for one unit inflate it. The third is the one that
// makes the artifact worth having -- a record whose stored fingerprints no
// longer match COMMITTED code. Nothing observed the red over the code that was
// committed, so the record is a claim rather than a proof, and a hand-written
// record is refused by the same rule that catches a real drift.
//
// HEAD decides that one, not the working tree (owner decision, 2026-08-31). A
// record staled by an edit nobody has committed is REPORTED instead: several
// sessions share this checkout, one session's uncommitted edit to a producer
// would otherwise red the gate for all of them, and clearing an interop record
// costs a 576-second re-record. The author still meets the violation, at their
// own commit, where the drift is theirs. It is never counted as proven in the
// meantime, because an unverified verdict is counted by nothing.
//
// The last two are the obligation itself. A tagged unit the TIP COMMIT added
// owes its proof in that commit, and a record that was committed and has been
// deleted while its tag stands takes back a proof the ledger published. Both
// compare two committed revisions and both judge nothing where git cannot
// answer, which is what keeps the ratchet silent on work that touched no tag
// and on every other session's uncommitted edits.
//
// A record whose TAG is gone is none of these. It is REMOVABLE: the record dies
// with the tag it proves, so there is nothing left for it to be wrong about,
// and check.go reports it rather than refusing it.
//
// Records arrive in file order, so the FIRST offending row is the one named.
func checkDiscriminationRatchet(in discriminationInput) []string {
	declared := make(map[string]bool, len(in.Requirements))
	for _, req := range in.Requirements {
		declared[req.RID] = true
	}

	claimed := make(map[Cover]string, len(in.Verdicts))
	recorded := make(map[Cover]bool, len(in.Verdicts))
	var errs []string
	// Indexed rather than ranged by value: a verdict carries a whole record, and
	// the linter counts the copy at every iteration.
	for index := range in.Verdicts {
		verdict := &in.Verdicts[index]
		record := &verdict.Record
		recorded[record.Cover()] = true
		var tb textbuf.Buffer
		tb.Str(record.Source).Str(": the record for ").Str(record.RID).Byte(' ').Str(record.Polarity).
			Str(" at ").Str(record.Unit)
		if !declared[record.RID] {
			errs = append(errs, tb.Str(" names a requirement no summary in standards/rfc/short/ declares. A proof of an obligation nobody wrote down proves nothing, so the record is refused rather than counted").String())
			continue
		}
		key := record.Cover()
		if first, held := claimed[key]; held {
			errs = append(errs, tb.Str(" repeats the claim ").Str(first).
				Str(" already carries. Each requirement, polarity and tagged unit is proven once; a second row inflates the published proven count without proving anything twice").String())
			continue
		}
		claimed[key] = record.Source
		if verdict.removable() {
			continue
		}
		// A pair with no solo runs is wrong in the record itself, not in any
		// tree it was taken over, so no working-tree edit can explain it and it
		// is refused wherever it stands.
		if verdict.State == ProofSoloOwed {
			errs = append(errs, discriminationSoloOwedError(verdict))
			continue
		}
		if !verdict.Verified() && driftIsCommitted(in, verdict) {
			errs = append(errs, discriminationStaleError(verdict))
			continue
		}
		if verdict.Verified() {
			if refusal, refused := discriminationRouteRefusal(&in, record); refused {
				errs = append(errs, refusal)
			}
		}
	}

	errs = append(errs, discriminationOwedErrors(in)...)
	return append(errs, discriminationWithdrawnErrors(in, recorded)...)
}

// discriminationRouteRefusal enforces the route ratchet and route-monotonicity
// rule on one verified record:
//   - A cover holding RouteMutant at HEAD^ or HEAD MUST NOT downgrade to
//     RouteRevert (AC-2).
//   - A RouteRevert record added or changed since HEAD^ on a unit carrier whose
//     producer gomu can mutate (or cannot be read to judge) is refused (AC-1).
//   - Untouched grandfathered revert records (AC-5), non-unit carriers (AC-3),
//     and unmutatable unit producers (AC-4) remain admitted.
func discriminationRouteRefusal(in *discriminationInput, record *DiscriminationRecord) (string, bool) {
	if record.Route != RouteRevert {
		return "", false
	}
	cover := record.Cover()
	if in.PriorRecordsKnown {
		if prior, held := in.PriorRecords[cover]; held && prior.Route == RouteMutant {
			return discriminationDowngradeError(record, priorRevision), true
		}
	}
	if in.HeadKnown {
		if head, held := in.HeadRecordDetails[cover]; held && head.Route == RouteMutant {
			return discriminationDowngradeError(record, headRevision), true
		}
	}
	if !in.PriorRecordsKnown {
		return "", false
	}
	table := in.Carriers
	if len(table) == 0 {
		table = carriersFor(FunctionalSuites(), nil)
	}
	carrier, carried := CarrierFor(keyFile(record.Unit), table)
	if !carried {
		return "", false
	}
	if carrier.Kind != kindUnit {
		return "", false
	}
	if prior, existed := in.PriorRecords[cover]; existed && !discriminationRecordChanged(&prior, record) {
		return "", false
	}
	state, detail := judgeProducerMutability(in.Sources, in.Index, carrier, record.Producer)
	switch state {
	case producerMutatable:
		return discriminationMutatableRevertError(record), true
	case producerUnreadable:
		return discriminationUnreadableProducerError(record, detail), true
	case producerNotMutatable:
		return "", false
	case producerMutabilityUnspecified:
		panic("BUG: discriminationRouteRefusal: judgeProducerMutability answered unspecified")
	default:
		panic("BUG: discriminationRouteRefusal: unexpected producerMutability")
	}
}

// discriminationRecordChanged reports whether any identity or proof field of
// current differs from its HEAD^ copy. An untouched grandfathered record
// matches on every field and stays admitted.
func discriminationRecordChanged(prior, current *DiscriminationRecord) bool {
	if prior.Route != current.Route {
		return true
	}
	if prior.Producer != current.Producer {
		return true
	}
	if prior.Break != current.Break {
		return true
	}
	if prior.UnitSHA != current.UnitSHA {
		return true
	}
	return prior.ClaimSHA != current.ClaimSHA
}

func discriminateCandidateCmd(rid string) string {
	var tb textbuf.Buffer
	return tb.Str("`./le rfc discriminate id ").Str(rid).Str(" report <gomu.json>`").String()
}

func discriminationDowngradeError(record *DiscriminationRecord, revision string) string {
	var tb textbuf.Buffer
	return tb.Str(record.Source).Str(": the ").Str(RouteRevert).Str(" record for ").
		Str(record.RID).Byte(' ').Str(record.Polarity).Str(" at ").Str(record.Unit).
		Str(" downgrades a ").Str(RouteMutant).Str(" proof held at ").Str(revision).
		Str(" to ").Str(RouteRevert).
		Str(". Proof strength is monotonic: a cover proven by a targeted ").Str(RouteMutant).
		Str(" break cannot be replaced by a whole-function ").Str(RouteRevert).
		Str(" halt. Restore the ").Str(RouteMutant).
		Str(" record or record a fresh one via ").Str(discriminateCandidateCmd(record.RID)).
		Str(" and `./le rfc record`").String()
}

func discriminationMutatableRevertError(record *DiscriminationRecord) string {
	var tb textbuf.Buffer
	return tb.Str(record.Source).Str(": the ").Str(RouteRevert).Str(" record for ").
		Str(record.RID).Byte(' ').Str(record.Polarity).Str(" at ").Str(record.Unit).
		Str(" names mutatable unit producer ").Str(keyFile(record.Producer)).
		Str(". A new or changed proof on a Go unit carrier whose producer gomu mutates must take the ").
		Str(RouteMutant).Str(" route rather than a whole-function panic halt. Run ").
		Str(discriminateCandidateCmd(record.RID)).
		Str(" to list candidates, then record one with `./le rfc record id ").
		Str(record.RID).Str(" polarity ").Str(record.Polarity).Str(" unit ").Str(record.Unit).
		Str(" route ").Str(RouteMutant).Str(" report <gomu.json> mutant <selector>`").String()
}

func discriminationUnreadableProducerError(record *DiscriminationRecord, detail string) string {
	var tb textbuf.Buffer
	return tb.Str(record.Source).Str(": the ").Str(RouteRevert).Str(" record for ").
		Str(record.RID).Byte(' ').Str(record.Polarity).Str(" at ").Str(record.Unit).
		Str(" cannot be admitted because ").Str(detail).
		Str(". Restore the producer file so the gate can determine whether gomu mutates it, or record a ").
		Str(RouteMutant).Str(" proof via ").Str(discriminateCandidateCmd(record.RID)).String()
}

// proofGated answers the requirement ids whose tags owe a discrimination
// record: the MUST-level rows of the enrolled RFCs that Ze's own code performs.
//
// A row a layer under Ze performs (osMet) is left out. The kernel or a library
// decides that behavior, so no break of Ze's code can falsify the test, and a
// positive tagged test is what proves the row (osVerified).
func proofGated(requirements []Requirement, enrolled map[string]bool) map[string]bool {
	gated := map[string]bool{}
	for index := range requirements {
		requirement := &requirements[index]
		if !requirement.Gated() {
			continue
		}
		if !enrolled[requirement.RFC] {
			continue
		}
		if osMet(requirement) {
			continue
		}
		gated[requirement.RID] = true
	}
	return gated
}

// owedAgainst answers the tags the tip commit added against one baseline and
// has not proven.
//
// Two baselines are asked of the same predicate: the commit before the tip,
// which is the obligation, and the pushed branch, which is the published
// backlog. A second predicate for the measurement would let the number drift
// from the rule it measures.
func (in discriminationInput) owedAgainst(baseline map[Cover]bool, known bool) []Tag {
	return discriminationOwedTags(in.HeadCovers, baseline, known, in.Verdicts, in.Gated)
}

// discriminationOwed answers the tags the TIP COMMIT owes a proof for.
func discriminationOwed(in discriminationInput) []Tag {
	return in.owedAgainst(in.PriorCovers, in.PriorKnown)
}

// discriminationBacklog counts the tagged units the unpushed commits added
// without proving, and answers nil when the branch it measures against was not
// read.
//
// A MEASUREMENT and never a violation. The unpushed set on this checkout is
// hundreds of commits deep, its tags were added by sessions that have finished,
// and nobody can clear it inside the change in hand: billing it is the R-8
// failure at the scale that gets a ratchet removed rather than obeyed. The
// obligation stays on the tip commit, which is the one change its author can
// still record a proof in, and this line says how much sits behind it.
//
// An unresolvable ref answers nil, and the report prints no line rather than a
// figure taken against nothing.
func discriminationBacklog(in discriminationInput) *int {
	if in.BacklogRef == "" {
		return nil
	}
	count := len(in.owedAgainst(in.BacklogCovers, true))
	return &count
}

// discriminationOwedErrors refuses a tagged unit the tip commit added and did
// not prove.
//
// The violation names the file and the line so the author can open it, and the
// proof route its carrier kind admits so the next command is obvious. A
// generated break reaches unit tests only, which is why the route a functional
// or an interop tag gets is the recorded revert rather than the mutant.
func discriminationOwedErrors(in discriminationInput) []string {
	owed := discriminationOwed(in)
	errs := make([]string, 0, len(owed))
	for _, tag := range owed {
		carrier, carried := CarrierFor(tag.File, in.Carriers)
		var tb textbuf.Buffer
		errs = append(errs, tb.Str(tag.File).Byte(':').Int(int64(tag.Line)).
			Str(": the tag for ").Str(tag.RID).Byte(' ').Str(tag.Polarity).
			Str(" was added by the commit under test and carries no discrimination proof. ").
			Str("A tag states what its test demonstrates and nothing reads that sentence, so ").
			Str("the proof is a recorded break ").
			Str("under which this tagged unit itself goes red. Record one with `./le rfc record` ").
			Str("by the ").Str(proofRouteFor(carrier, carried, tag.RID)).String())
	}
	return errs
}

// proofRouteFor names the route one carrier kind admits, and says why.
func proofRouteFor(carrier Carrier, carried bool, rid string) string {
	if carried && carrier.Kind != kindUnit {
		var tb textbuf.Buffer
		return tb.Str(RouteRevert).Str(" route with a citation, because gomu mutates unit tests only and no generated break reaches a ").
			Str(carrier.Kind).Str(" carrier").String()
	}
	var tb textbuf.Buffer
	return tb.Str(RouteMutant).Str(" route from a gomu report: ").
		Str(discriminateCandidateCmd(rid)).Str(" proposes the candidates").String()
}

// discriminationWithdrawnErrors refuses the deletion of a committed proof whose
// tag is still in the tree.
//
// The proven set is monotonic. A record deleted beside the tag it proved is the
// orphan case and is legal; a record deleted while the tag stands takes a proof
// off the published ledger and leaves the claim behind it.
func discriminationWithdrawnErrors(in discriminationInput, recorded map[Cover]bool) []string {
	if !in.HeadKnown {
		return nil
	}
	var withdrawn []Cover
	for key := range in.HeadRecords {
		if recorded[key] || len(in.Covers[key]) == 0 {
			continue
		}
		withdrawn = append(withdrawn, key)
	}
	sort.Slice(withdrawn, func(left, right int) bool {
		if withdrawn[left].Unit != withdrawn[right].Unit {
			return withdrawn[left].Unit < withdrawn[right].Unit
		}
		if withdrawn[left].RID != withdrawn[right].RID {
			return withdrawn[left].RID < withdrawn[right].RID
		}
		return withdrawn[left].Polarity < withdrawn[right].Polarity
	})

	errs := make([]string, 0, len(withdrawn))
	for _, key := range withdrawn {
		var tb textbuf.Buffer
		errs = append(errs, tb.Str(discriminationRel).Str(": the record for ").Str(key.RID).
			Byte(' ').Str(key.Polarity).Str(" at ").Str(key.Unit).
			Str(" was committed and is gone from the tree while that tag is still there. The proven ").
			Str("set only goes up: a record dies with the tag it proves, so deleting one beside a ").
			Str("standing tag takes a proof off the published ledger and leaves the claim behind it. ").
			Str("Restore the record, or delete the tag it proved").String())
	}
	return errs
}

// discriminationSoloOwedError refuses a paired record that never ran its breaks
// one at a time.
//
// It is not a drift: no fingerprint moved, so the stale text and its repair
// would both be wrong. The repair is the re-take, which runs every break alone
// and stores each green beside the pair.
func discriminationSoloOwedError(verdict *DiscriminationVerdict) string {
	record := &verdict.Record
	var tb textbuf.Buffer
	return tb.Str(record.Source).Str(": the ").Str(record.Route).Str(" record for ").Str(record.RID).
		Byte(' ').Str(record.Polarity).Str(" at ").Str(record.Unit).Str(" is refused (").
		Str(verdict.State).Str("): ").Str(verdict.Detail).
		Str(". Without one green run per break, the red may come from a single break, and the ").
		Str("record would name a producer the property does not depend on").String()
}

// discriminationStaleError says which fingerprint moved and what was recorded
// against it.
//
// It names the break and the producer as well as the unit, because the reader's
// next action is to judge whether that break still discriminates the claim, and
// re-running it is what `./le rfc discriminate` does. The gate itself replays
// nothing.
func discriminationStaleError(verdict *DiscriminationVerdict) string {
	record := &verdict.Record
	var tb textbuf.Buffer
	tb.Str(record.Source).Str(": the ").Str(record.Route).Str(" record for ").Str(record.RID).
		Byte(' ').Str(record.Polarity).Str(" at ").Str(record.Unit).
		Str(" no longer verifies (").Str(verdict.State).Str("): ").Str(verdict.Detail)
	if record.Proves() {
		tb.Str(". The break ").Quoted(record.Break).Str(" was observed to redden that unit ").
			Str("when applied to ").Str(record.Producer)
	}
	return tb.Str(". `./le rfc check` replays nothing: it compares the tagged unit and ").
		Str("claim fingerprints the proof was taken against, so a moved fingerprint means the ").
		Str("red was never observed by the test, or for the claim, that is there now. Re-record it with ").
		Str("`./le rfc discriminate`, or delete the record with the tag it proved").String()
}

// driftedKey answers which fingerprint key of a non-verifying record moved.
//
// The producer for an escape whose precondition the producer no longer holds,
// because that is the text the escape check reads, and the tagged unit for
// everything else: a proof goes stale only when its tagged unit or claim
// changes, never its producer (ai/META-DECISIONS.md, "Test changes"). An escape
// that names no producer -- foreign-producer, whose facts are the carrier kind
// and the citation -- is judged over its unit for the same reason.
func driftedKey(verdict *DiscriminationVerdict) string {
	record, state := &verdict.Record, verdict.State
	if state == ProofEscapeUnfounded && record.Producer != "" {
		return record.Producer
	}
	return record.Unit
}

// driftIsCommitted answers whether a stale record's drift is in the COMMIT
// rather than in somebody's working tree.
//
// The comparison is the record's OWN key at both revisions, resolved by
// resolveKeyText and normalized by behaviorBytes, which is what the fingerprint
// it went stale against was taken over. A unit whose behavior at HEAD equals its
// behavior here explains no drift, so the record was already wrong about the
// commit. One that differs carries an uncommitted edit, and that edit is what
// staled the record.
//
// The key and not its FILE. A record fingerprints one function, so comparing
// whole files answers a wider question than the record asks: any unrelated
// uncommitted edit anywhere else in the producer's file made a genuinely
// committed drift look like somebody's working copy, and the violation the
// author owed was downgraded to a report. discriminationChangedUnits already
// resolves the key for the same reason.
//
// Where git cannot answer, nothing is committed as far as this gate can tell,
// and it judges nothing -- the rule every other branch of this ratchet follows.
// A key that does not parse is the same answer: the record is refused elsewhere
// for that, and guessing here would red the tree over somebody else's edit.
func driftIsCommitted(in discriminationInput, verdict *DiscriminationVerdict) bool {
	if !in.HeadBlobsKnown || in.HeadSources == nil || in.Sources == nil || in.Index == nil {
		return false
	}
	record := &verdict.Record
	key := driftedKey(verdict)
	rel := keyFile(key)
	was, atHead, err := resolveKeyText(in.HeadSources.read, in.Index, key, record.Source)
	// refuse-by-default: guards discriminationDrifted -- a drift not known to be committed is reported there, and never counted as proven
	if err != nil {
		return false
	}
	now, here, err := resolveKeyText(in.Sources.read, in.Index, key, record.Source)
	// refuse-by-default: guards discriminationDrifted -- a drift not known to be committed is reported there, and never counted as proven
	if err != nil {
		return false
	}
	if !atHead {
		// Absent at HEAD and absent here: no working-tree edit explains the
		// drift, so the commit does. Absent at HEAD and present here is a unit
		// this session added, which is uncommitted by definition.
		return !here
	}
	if !here {
		return false
	}
	return behaviorSHA(rel, was) == behaviorSHA(rel, now)
}

// discriminationDrifted names the records an UNCOMMITTED edit contradicts.
//
// Reported rather than refused, and never counted as proven: the tree holds code
// the stored red was not observed over, so the record answers nothing right now,
// and saying so is what keeps an unreliable observation from reading as a proof
// (ai/rules/principles.md).
func discriminationDrifted(in discriminationInput) []string {
	var out []string
	for index := range in.Verdicts {
		verdict := &in.Verdicts[index]
		// A pair owing its solo runs is the ratchet's violation, never a drift.
		if verdict.Verified() || verdict.removable() || verdict.State == ProofSoloOwed ||
			driftIsCommitted(in, verdict) {
			continue
		}
		var tb textbuf.Buffer
		out = append(out, tb.Str(verdict.Record.RID).Byte(' ').Str(verdict.Record.Polarity).
			Str(" at ").Str(verdict.Record.Unit).Str(" (").Str(verdict.State).Byte(')').String())
	}
	return out
}

// discriminationChangedUnits MEASURES the tagged units whose behavior changed
// since HEAD and that carry no verifying record.
//
// The spec answers "which tags owe a proof" twice. R-2 reads it wide: a tag
// added since HEAD, OR a tagged unit whose behavior changed. AC-3 reads it
// narrow, because its violation names "the stale record", which only a unit that
// already has one can have. Phase 4 implemented the narrow one, so a
// grandfathered tagged test can be gutted today and nothing bills it.
//
// The owner's decision of 2026-08-31 is to DETECT the wide set and PUBLISH it,
// and to enforce nothing yet. The count is what says whether enforcing it is
// affordable, and a ratchet that reds the tree over a backlog nobody has
// measured gets removed rather than obeyed. Nothing here is a violation and the
// exit code is untouched.
//
// ChangedTags is the predicate rather than a second one, so a comment-only,
// whitespace-only or Go import-only edit answers nothing. The population is the
// narrow obligation's own: a GATED requirement of an enrolled RFC, on a unit
// that HEAD already carried.
//
// The second answer is the units the walk could NOT read at both revisions, and
// it is published beside the first. 3,802 of the in-scope tags key on a
// function rather than on a whole file, so the resolver is what almost every
// unit goes through, and a resolver that answered nothing would report zero
// changed units over a corpus it never opened. A scan that cannot see is not a
// clean corpus (ai/rules/principles.md).
func discriminationChangedUnits(in discriminationInput) (changed, unresolved int) {
	if len(in.HeadTagBlobs) == 0 || in.Sources == nil {
		return 0, 0
	}
	head := newTextReader(in.HeadTagBlobs)
	proven := provenCovers(in.Verdicts)
	for key := range in.Covers {
		if proven[key] || len(in.HeadCovers[key]) == 0 || !in.Gated[key.RID] {
			continue
		}
		rel := keyFile(key.Unit)
		was, atHead, err := resolveKeyText(head.read, in.Index, key.Unit, rel)
		if err != nil || !atHead {
			unresolved++
			continue
		}
		now, here, err := resolveKeyText(in.Sources.read, in.Index, key.Unit, rel)
		if err != nil || !here {
			unresolved++
			continue
		}
		if len(ChangedTags(rel, was, now)) > 0 {
			changed++
		}
	}
	return changed, unresolved
}
