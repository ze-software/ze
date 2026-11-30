// Design: docs/contributing/gh-pages.md -- the homepage scenario card's history.
// Related: home_release_history.go -- the countdown, which walks the same days
// Related: facts/sitefacts.go -- InteropScenarios, the classifier the committed facts use too
// Related: home_interop_areas.go -- how the card names and groups each area
package site

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/le/repo/objects"
	sitefacts "github.com/ze-software/ze/internal/le/site/facts"
	sitehistory "github.com/ze-software/ze/internal/le/site/history"
)

// interopHistoryUnmatched is the reason a series has no end day: no day of the
// quarter holds the total and the partition the committed facts state.
const interopHistoryUnmatched = "the recorded facts describe no committed day; run ./le site facts update"

// interopTestRoot is the tree every interop suite sits under.
const interopTestRoot = "test/"

// interopHistoryGap names a day whose areas are unknown, and why.
type interopHistoryGap struct {
	Date   string `json:"date"`
	Reason string `json:"reason"`
}

// interopHistory is data/interop-history.json: the scenarios defined at the
// last commit of each day since the quarter began, classified by today's
// area map. homeInteropScenarios publishes it with the view of it the homepage
// card shows, and encodeInteropHistory answers its bytes.
//
// Days, Totals and every series of Areas run in step, one entry per day.
// Totals counts every visible scenario of the day. An area's entry is null on
// a day listed in Gaps, never zero. Through is the last day whose total and
// partition equal the committed facts, where the series ends; it is null when
// no day does, and Unmatched then states why. Start counts the scenarios of
// the day before the quarter. Added names the scenarios present on the last
// day and absent on the start day, Removed the reverse, each as its directory.
type interopHistory struct {
	Quarter   string              `json:"quarter"`
	Through   *string             `json:"through"`
	Unmatched string              `json:"unmatched,omitempty"`
	Start     int                 `json:"start"`
	Days      []string            `json:"days"`
	Totals    []int               `json:"totals"`
	Areas     map[string][]*int   `json:"areas"`
	Added     []string            `json:"added"`
	Removed   []string            `json:"removed"`
	Gaps      []interopHistoryGap `json:"gaps"`
	// View holds what the homepage card shows of this history, as the text it
	// prints: the one copy the card's markers are filled from. The collector
	// leaves it nil, and homeInteropScenarios sets it.
	View *interopView `json:"view,omitempty"`
}

// collectInteropHistory derives the quarter's scenario history from the
// committed history, at the last commit of each day since quarter began, the
// days the countdown reads (collectReleaseHistory); the caller passes the
// quarter of data/release-components.json. Each day's tree is classified by
// sitefacts.InteropScenarios, the function the committed facts are counted
// with, so a day and the facts cannot partition one tree two ways. recorded
// is the committed facts as the site reads them (factsFromInteropInventory).
// Facts that describe no day end the series with a reason, not a refusal.
func collectInteropHistory(root, quarter string, recorded *factsInterop) (interopHistory, error) {
	ctx, cancel := context.WithTimeout(context.Background(), releaseHistoryTimeout)
	defer cancel()
	head, days, first, err := quarterDays(ctx, root, quarter)
	if err != nil {
		return interopHistory{}, err
	}
	today, err := readInteropTree(ctx, root, head)
	if err != nil {
		return interopHistory{}, err
	}
	held := make(map[string]bool)
	for scenario := range today {
		held[scenario.Suite] = true
	}
	start, err := readInteropTree(ctx, root, days[first-1].Tree)
	if err != nil {
		return interopHistory{}, err
	}
	history := interopHistory{
		Quarter: quarter, Start: len(start), Areas: make(map[string][]*int),
		Days: []string{}, Totals: []int{}, Gaps: []interopHistoryGap{},
	}
	for _, key := range sitefacts.InteropProtocolKeys() {
		history.Areas[key] = []*int{}
	}
	end, last, endSet := -1, start, start
	for _, day := range days[first:] {
		scenarios, err := readInteropTree(ctx, root, day.Tree)
		if err != nil {
			return interopHistory{}, err
		}
		last = scenarios
		if history.record(day.Date.String(), scenarios, held, recorded) {
			end, endSet = len(history.Days)-1, scenarios
		}
	}
	if end < 0 {
		history.Unmatched = interopHistoryUnmatched
	} else {
		history.endAt(end)
		last = endSet
	}
	history.Added = interopDifference(last, start)
	history.Removed = interopDifference(start, last)
	return history, nil
}

// quarterDays answers HEAD, the recorded days of its first-parent history,
// oldest first, and the index of the first day of the quarter. The day before
// that index is the start, so a quarter with no day before it is refused, and
// so is a quarter after the last day.
func quarterDays(ctx context.Context, root, quarter string) (string, []sitehistory.Day, int, error) {
	start, err := sitehistory.ParseDate(quarter)
	if err != nil {
		return "", nil, 0, fmt.Errorf("data/%s: the quarter %w", releaseComponentsFile, err)
	}
	head, err := objects.Resolve(ctx, root, "HEAD")
	if err != nil {
		return "", nil, 0, err
	}
	commits, err := objects.FirstParents(ctx, root, head)
	if err != nil {
		return "", nil, 0, err
	}
	days, err := sitehistory.SelectDays(commits)
	if err != nil {
		return "", nil, 0, err
	}
	first := slices.IndexFunc(days, func(day sitehistory.Day) bool { return day.Date.Compare(start) >= 0 })
	if first < 0 {
		return "", nil, 0, fmt.Errorf("the history holds no day since the quarter that began %s; set quarter in data/%s to a day the history covers", quarter, releaseComponentsFile)
	}
	if first == 0 {
		return "", nil, 0, fmt.Errorf("the history holds no day before the quarter that began %s, so the scenarios defined when it began are unknown; set quarter in data/%s to a day the history covers", quarter, releaseComponentsFile)
	}
	return head, days, first, nil
}

// readInteropTree answers the visible scenarios of one committed tree, or
// commit, with their areas. The objects package lists a whole tree only, so
// the test subtree is taken from that listing. Every entry counts, as every
// path git ls-files names counts for the committed facts.
func readInteropTree(ctx context.Context, root, tree string) (map[sitefacts.InteropScenario]string, error) {
	entries, err := objects.List(ctx, root, tree)
	if err != nil {
		return nil, err
	}
	paths := make([]string, 0, len(entries))
	for _, entry := range entries {
		if strings.HasPrefix(entry.Path, interopTestRoot) {
			paths = append(paths, entry.Path)
		}
	}
	return sitefacts.InteropScenarios(paths), nil
}

// record appends one day to the series and answers whether its total and
// partition equal the committed facts. A day holding a case of a suite the
// area map does not know and HEAD no longer holds is a gap: its areas are
// null, and it never matches.
func (h *interopHistory) record(date string, scenarios map[sitefacts.InteropScenario]string, held map[string]bool, recorded *factsInterop) bool {
	h.Days = append(h.Days, date)
	h.Totals = append(h.Totals, len(scenarios))
	if reason, gap := interopGapReason(scenarios, held); gap {
		h.Gaps = append(h.Gaps, interopHistoryGap{Date: date, Reason: reason})
		for key := range h.Areas {
			h.Areas[key] = append(h.Areas[key], nil)
		}
		return false
	}
	counts := make(map[string]int, len(h.Areas))
	for key := range h.Areas {
		counts[key] = 0
	}
	for _, area := range scenarios {
		counts[area]++
	}
	for key := range h.Areas {
		count := counts[key]
		h.Areas[key] = append(h.Areas[key], &count)
	}
	if len(scenarios) != recorded.Scenarios {
		return false
	}
	return maps.Equal(counts, recorded.Protocols)
}

// endAt ends the series at the day at index, the last day the committed facts
// describe, and drops the days and gaps after it.
func (h *interopHistory) endAt(index int) {
	through := h.Days[index]
	h.Through = &through
	h.Days = h.Days[:index+1]
	h.Totals = h.Totals[:index+1]
	for key := range h.Areas {
		h.Areas[key] = h.Areas[key][:index+1]
	}
	h.Gaps = slices.DeleteFunc(h.Gaps, func(gap interopHistoryGap) bool { return gap.Date > through })
}

// interopGapReason answers why a day's areas are unknown, and whether they
// are: the day holds cases of a suite the area map does not know and today's
// tree no longer holds. Such a case would count as other, an area nobody
// reviewed it into. A suite the map does not know that HEAD still holds is
// counted as other, as the committed facts count it, and is no gap.
func interopGapReason(scenarios map[sitefacts.InteropScenario]string, held map[string]bool) (string, bool) {
	unknown := make(map[string]int)
	for scenario := range scenarios {
		if sitefacts.InteropSuiteKnown(scenario.Suite) {
			continue
		}
		if held[scenario.Suite] {
			continue
		}
		unknown[scenario.Suite]++
	}
	if len(unknown) == 0 {
		return "", false
	}
	var reason textbuf.Buffer
	reason.Str("the area map does not know ")
	for index, suite := range slices.Sorted(maps.Keys(unknown)) {
		if index > 0 {
			reason.Str(", ")
		}
		reason.Str(interopTestRoot).Str(suite).Str(" (").Int(int64(unknown[suite]))
		if unknown[suite] == 1 {
			reason.Str(" scenario)")
		} else {
			reason.Str(" scenarios)")
		}
	}
	reason.Str(", which today's tree no longer holds, so this day's areas are unknown")
	return reason.String(), true
}

// interopDifference names the scenarios of from absent from to, each as its
// directory, sorted.
func interopDifference(from, to map[sitefacts.InteropScenario]string) []string {
	names := []string{}
	for scenario := range from {
		if _, present := to[scenario]; present {
			continue
		}
		names = append(names, interopTestRoot+scenario.Suite+"/scenarios/"+scenario.Name)
	}
	slices.Sort(names)
	return names
}

// encodeInteropHistory answers the bytes of data/interop-history.json.
func encodeInteropHistory(history *interopHistory) (string, error) {
	encoded, err := json.MarshalIndent(history, "", " ")
	if err != nil {
		return "", fmt.Errorf("encode the scenario history: %w", err)
	}
	return string(encoded) + "\n", nil
}
