// Design: docs/contributing/spec-workflow.md -- the `RFC gaps` row, and what a closure asks about it
// Related: next.go -- rowOwes, the one rule of what a row still owes
// Related: check_core.go -- newRollupDeriver, the record of the rows a stem target of a {rollup} stands for
// Related: priority_export.go -- LoadRequirementStems, the index of every publisher's requirement ids
// Related: scope_commit.go -- uncountedState, the numbered RFCs whose rows owe nothing
//
// gapitems.go answers what each item of a spec's `RFC gaps` row still owes in
// one tree on disk, so `./le commit create` can hold a closure to it. The
// answer is the one the published figures give (rowOwes), so a closure and the
// website's count cannot disagree. Two populations have no such answer and get
// a rule here: a {rollup} row, which the figures leave out because the rows it
// sums carry the obligation, and a row of another publisher, which has no
// published figure.
package rfc

import (
	"path/filepath"
	"slices"
	"strings"

	specstatus "github.com/ze-software/ze/internal/le/spec/status"
)

// GapOwes is what one requirement row still owes.
type GapOwes uint8

const (
	// GapOwesUnspecified is the zero value. JudgeGaps never answers it.
	GapOwesUnspecified GapOwes = iota
	// GapOwesZeCode is a row Ze's own code owes until a record proves it.
	GapOwesZeCode
	// GapOwesOSTest is a row a layer under Ze performs, which owes a test of
	// that layer on the state Ze installs.
	GapOwesOSTest
	// GapOwesUnsettled is a {rollup} row that nothing can settle: it sums a
	// name no summary lists, an RFC that is not enrolled, or itself.
	GapOwesUnsettled
)

// GapRow is one requirement row that still owes work.
type GapRow struct {
	ID   string
	Owes GapOwes
	// Through is the name a {rollup} row waits for, among those it sums, and
	// empty for every other row.
	Through string
}

// GapItem is the answer for one item of an `RFC gaps` row. A listed item that
// is not Unwalked and has no Owed row is finished.
type GapItem struct {
	Name string
	// Unlisted says that no publisher's summary lists the item and that no
	// retirement paragraph retires it. The other fields then say nothing.
	Unlisted bool
	// Unwalked says that the item is an RFC with no valid extraction sign-off,
	// so its listed rows are not known to be all of its rows.
	Unwalked bool
	// Owed is the rows the item stands for that still owe work: the row itself
	// for a requirement id, the MUST rows of the summary for a stem.
	Owed []GapRow
}

// JudgeGaps answers, in the order of items, what each one still owes in the
// checkout or export at tree. A corpus that cannot be read is an error, never
// an item that owes nothing.
func JudgeGaps(tree string, items []string) ([]GapItem, error) {
	corpus, err := loadGapCorpus(tree)
	if err != nil {
		return nil, err
	}
	judged := make([]GapItem, 0, len(items))
	for _, item := range items {
		judged = append(judged, corpus.judge(item))
	}
	return judged, nil
}

// ListedGaps answers the items some publisher's summary in tree lists, as a
// requirement id or as a summary stem. It reads the summaries alone, so it
// costs no figure.
func ListedGaps(tree string, items []string) ([]string, error) {
	index, err := loadGapIndex(tree)
	if err != nil {
		return nil, err
	}
	var listed []string
	for _, item := range items {
		if index.lists(item) {
			listed = append(listed, item)
		}
	}
	return listed, nil
}

// GapNames reports whether the `RFC gaps` item named covers item: it is the
// same item, or the stem of the summary item is a requirement of. The id alone
// decides the second case, because validateID refuses a row whose id does not
// open with the prefix of its own summary.
func GapNames(named, item string) bool {
	if named == item {
		return true
	}
	stem, shaped := ridStem(item)
	return shaped && stem == named
}

// gapIndex is what every publisher's summaries in one tree list.
type gapIndex struct {
	// requirements maps each requirement id to its summary stem.
	requirements map[string]string
	// summaries maps each summary stem to its file.
	summaries map[string]string
}

func loadGapIndex(tree string) (gapIndex, error) {
	// LoadRequirementStems refuses a stem two publishers share, so the map of
	// files below holds every summary.
	requirements, err := LoadRequirementStems(tree)
	if err != nil {
		return gapIndex{}, err
	}
	paths, err := filepath.Glob(filepath.Join(tree, "standards", "*", "short", "*.md"))
	if err != nil {
		return gapIndex{}, err
	}
	summaries := make(map[string]string, len(paths))
	for _, path := range paths {
		summaries[strings.TrimSuffix(filepath.Base(path), ".md")] = path
	}
	return gapIndex{requirements: requirements, summaries: summaries}, nil
}

// lists reports whether item is a summary stem or a listed requirement id, by
// the one resolver of the cell (specstatus.ResolveRFCGaps).
func (g gapIndex) lists(item string) bool {
	_, isSummary := g.summaries[item]
	_, unknown := specstatus.ResolveRFCGaps([]string{item}, g.requirements, map[string]bool{item: isSummary})
	return len(unknown) == 0
}

// gapCorpus is one tree's requirement rows, indexed for JudgeGaps. Built only
// by loadGapCorpus; read-only after.
type gapCorpus struct {
	priority *priorityCorpus
	index    gapIndex
	// rows is every listed row by its id. A row standards/rfc/short/ lists is
	// the one the figures were computed from.
	rows map[string]*Requirement
	// mandatory is the ids of each summary's MUST rows, in summary order.
	mandatory map[string][]string
	// summed is what a stem named by a {rollup} stands for: the rows the
	// rollup derivation itself sums (rollupDeriver.stemRows).
	summed map[string][]string
	// rollups is the targets of every {rollup} row, by its id.
	rollups map[string][]string
	retired map[string]bool
	// uncounted is the numbered RFCs whose summary is accounted for and leaves
	// the published count (uncountedState). Their rows owe nothing.
	uncounted map[string]bool
}

func loadGapCorpus(tree string) (*gapCorpus, error) {
	priority, err := loadPriorityCorpus(tree)
	if err != nil {
		return nil, err
	}
	index, err := loadGapIndex(tree)
	if err != nil {
		return nil, err
	}
	retired, err := retiredIDs(tree)
	if err != nil {
		return nil, err
	}
	c := &gapCorpus{
		priority: priority, index: index,
		rows: map[string]*Requirement{}, mandatory: map[string][]string{}, rollups: map[string][]string{},
		summed:  newRollupDeriver(priority.requirements, nil, enrolledFrom(priority.metas)).stemRows,
		retired: retired, uncounted: map[string]bool{},
	}
	c.add(priority.requirements)
	for _, stem := range sortedKeysOf(index.summaries) {
		text, err := readFile(index.summaries[stem], relTo(tree, index.summaries[stem]))
		if err != nil {
			return nil, err
		}
		if uncountedState(text, stem) {
			c.uncounted[stem] = true
		}
		if c.figured(stem) {
			continue
		}
		requirements, err := parseSummaryFile(tree, index.summaries[stem])
		if err != nil {
			return nil, err
		}
		c.add(requirements)
	}
	return c, nil
}

// add indexes rows in the order given.
func (c *gapCorpus) add(rows []Requirement) {
	for index := range rows {
		row := &rows[index]
		c.rows[row.RID] = row
		if row.Gated() {
			c.mandatory[row.RFC] = append(c.mandatory[row.RFC], row.RID)
		}
		if row.Rollup() {
			c.rollups[row.RID] = row.Annotation.Targets
		}
	}
}

// figured reports whether the published figures judge the rows of stem: its
// summary is under standards/rfc/short/, the one directory Collect reads.
func (c *gapCorpus) figured(stem string) bool {
	_, held := c.priority.metas[stem]
	return held
}

// judge answers one item.
func (c *gapCorpus) judge(item string) GapItem {
	answer := GapItem{Name: item}
	if !c.index.lists(item) {
		answer.Unlisted = !c.retired[item]
		return answer
	}
	stem, ids := c.index.requirements[item], []string{item}
	if _, isSummary := c.index.summaries[item]; isSummary {
		stem = item
	}
	// AccountFor calls such an RFC accounted for, so neither fix the closure gate
	// prints applies: nothing is left to finish, and nothing to hand over.
	if c.uncounted[stem] {
		return answer
	}
	if stem == item {
		ids = c.mandatory[item]
		if c.figured(item) {
			answer.Unwalked = !c.priority.figures[item].Walked
		}
	}
	for _, id := range ids {
		if owed, owes := c.rowOwed(c.rows[id]); owes {
			answer.Owed = append(answer.Owed, owed)
		}
	}
	return answer
}

// rowOwed answers what one row still owes, and false when it owes nothing. A
// {rollup} row owes what the first row it sums that owes work does.
//
// The walk visits each name once, so it ends after at most one step per name of
// the corpus. A rollup whose targets lead back to it (leadsBackTo) is settled
// by nothing, and neither is one that sums such a rollup.
func (c *gapCorpus) rowOwed(row *Requirement) (GapRow, bool) {
	if !row.Rollup() {
		owes, owed := c.owes(row)
		return GapRow{ID: row.RID, Owes: owes}, owed
	}
	seen := map[string]bool{}
	queue := []string{row.RID}
	for len(queue) != 0 {
		target := queue[0]
		queue = queue[1:]
		if seen[target] {
			continue
		}
		seen[target] = true
		summed, isRow := c.rows[target]
		if !isRow {
			rows := c.summed[target]
			if len(rows) == 0 {
				return GapRow{ID: row.RID, Owes: GapOwesUnsettled, Through: target}, true
			}
			queue = append(queue, rows...)
			continue
		}
		if summed.Rollup() {
			if leadsBackTo(c.rollups, target, target) {
				return GapRow{ID: row.RID, Owes: GapOwesUnsettled, Through: target}, true
			}
			queue = append(queue, summed.Annotation.Targets...)
			continue
		}
		if owes, owed := c.owes(summed); owed {
			return GapRow{ID: row.RID, Owes: owes, Through: target}, true
		}
	}
	return GapRow{}, false
}

// owes answers what a row that is not a {rollup} still owes. A row of a numbered
// RFC the published count leaves out owes nothing, also when a {rollup} of another
// RFC sums it. A row of another publisher has no published figure, so it owes Ze
// code while its summary marks it {gap} or {partial}, and nothing otherwise.
func (c *gapCorpus) owes(row *Requirement) (GapOwes, bool) {
	if c.uncounted[row.RFC] {
		return GapOwesUnspecified, false
	}
	if !c.figured(row.RFC) {
		if row.Annotation == nil {
			return GapOwesUnspecified, false
		}
		unmet := []string{AnnotationGap, AnnotationPartial}
		return GapOwesZeCode, slices.Contains(unmet, row.Annotation.Kind)
	}
	owes, owed := c.priority.rowOwes(row)
	if owes == owesOSTest {
		return GapOwesOSTest, owed
	}
	return GapOwesZeCode, owed
}
