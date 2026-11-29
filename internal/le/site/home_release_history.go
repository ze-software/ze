// Design: docs/contributing/gh-pages.md -- the homepage countdown to the first release.
// Related: home_release.go -- renders what this derives
// Related: history/days.go -- the day selection this shares with the size history
package site

import (
	"context"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/le/repo/objects"
	sitehistory "github.com/ze-software/ze/internal/le/site/history"
)

// releaseHistoryTimeout bounds reading the quarter's history: one tree listing
// per day of the quarter, and one log of the quarter's changes under plan/.
const releaseHistoryTimeout = 5 * time.Minute

// releaseSpecPath matches a spec of the first release. Before the plan tree
// took its current layout on 23 October 2026, the release's specs lived under
// plan/immediate and plan/pre-release.
var releaseSpecPath = regexp.MustCompile(`^plan/(release|immediate|pre-release)/(.+/)?spec-[^/]+\.md$`)

// planSpecPath matches a spec anywhere in the plan tree.
var planSpecPath = regexp.MustCompile(`^plan/(.+/)?spec-[^/]+\.md$`)

// specName answers the name a spec is known by: its file name without the
// spec- prefix and the .md suffix, as the roadmap names it.
func specName(file string) string {
	return strings.TrimSuffix(strings.TrimPrefix(path.Base(file), "spec-"), ".md")
}

// releaseTree is the specs one day's tree holds.
type releaseTree struct {
	release map[string]bool // specs of the first release
	plan    map[string]bool // specs anywhere in the plan tree
}

func readReleaseTree(ctx context.Context, root, tree string) (releaseTree, error) {
	entries, err := objects.List(ctx, root, tree)
	if err != nil {
		return releaseTree{}, err
	}
	specs := releaseTree{release: map[string]bool{}, plan: map[string]bool{}}
	for _, entry := range entries {
		if !planSpecPath.MatchString(entry.Path) {
			continue
		}
		name := specName(entry.Path)
		specs.plan[name] = true
		if releaseSpecPath.MatchString(entry.Path) {
			specs.release[name] = true
		}
	}
	return specs, nil
}

// releaseSpecsWritten answers, for each day from days[first] on, the names of
// the specs a commit of that day wrote at a release path, a day's commits
// being those after the previous day's last commit up to its own. A spec
// written and deleted again between two day snapshots is in neither tree, so
// only these changes show it. One git log reads the whole quarter.
func releaseSpecsWritten(ctx context.Context, root string, commits []objects.Commit, days []sitehistory.Day, first int) ([]map[string]bool, error) {
	base := days[first-1].Commit
	start := slices.IndexFunc(commits, func(commit objects.Commit) bool { return commit.ID == base })
	if start < 0 {
		return nil, fmt.Errorf("the last commit %s of %s is not in the first-parent history its days were selected from; report this site build defect", base, days[first-1].Date)
	}
	dayOf := make(map[string]int, len(commits)-start)
	at := 0
	for _, commit := range commits[start+1:] {
		dayOf[commit.ID] = at
		if first+at < len(days) {
			if commit.ID == days[first+at].Commit {
				at++
			}
		}
	}
	changes, err := objects.FirstParentChanges(ctx, root, base, days[len(days)-1].Commit, "plan")
	if err != nil {
		return nil, err
	}
	written := make([]map[string]bool, len(days)-first)
	for _, commit := range changes {
		day, known := dayOf[commit.ID]
		if !known {
			return nil, fmt.Errorf("git answered the plan changes of commit %s, which is not on the first-parent line after %s; repair the repository", commit.ID, base)
		}
		for _, change := range commit.Changes {
			if change.Kind != objects.ChangeAdded {
				continue
			}
			if !releaseSpecPath.MatchString(change.Path) {
				continue
			}
			if written[day] == nil {
				written[day] = map[string]bool{}
			}
			written[day][specName(change.Path)] = true
		}
	}
	return written, nil
}

// collectReleaseHistory derives the quarter's countdown from the committed
// history, at the last commit of each day since the quarter began: the
// release specs open that day, and between one day and the next the specs
// added (written or moved into the release), closed (gone from the plan
// tree) and moved out (still in the plan tree, outside the release). A spec
// written at a release path and closed again within one day is in neither
// day's tree, so the day's changes under plan/ count it as added and closed.
// A closed spec counts for the component whose list names it. Nothing is
// recorded by hand, so every site build answers from the history as it
// stands.
func collectReleaseHistory(root, quarter string, components *releaseComponents) (releaseHistory, error) {
	ctx, cancel := context.WithTimeout(context.Background(), releaseHistoryTimeout)
	defer cancel()
	start, err := sitehistory.ParseDate(quarter)
	if err != nil {
		return releaseHistory{}, fmt.Errorf("data/%s: the quarter %w", releaseComponentsFile, err)
	}
	head, err := objects.Resolve(ctx, root, "HEAD")
	if err != nil {
		return releaseHistory{}, err
	}
	commits, err := objects.FirstParents(ctx, root, head)
	if err != nil {
		return releaseHistory{}, err
	}
	days, err := sitehistory.SelectDays(commits)
	if err != nil {
		return releaseHistory{}, err
	}
	first := slices.IndexFunc(days, func(day sitehistory.Day) bool { return day.Date.Compare(start) >= 0 })
	if first < 1 {
		return releaseHistory{}, fmt.Errorf("the history holds no day before the quarter that began %s, so the specs open when it began are unknown; set quarter in data/%s to a day the history covers", quarter, releaseComponentsFile)
	}
	owner := map[string]string{}
	for index := range components.Release {
		for _, name := range components.Release[index].Specs {
			owner[name] = components.Release[index].ID
		}
	}
	written, err := releaseSpecsWritten(ctx, root, commits, days, first)
	if err != nil {
		return releaseHistory{}, err
	}
	previous, err := readReleaseTree(ctx, root, days[first-1].Tree)
	if err != nil {
		return releaseHistory{}, err
	}
	history := releaseHistory{Quarter: quarter, Start: len(previous.release), Components: map[string][]int{}}
	closedSoFar := map[string]int{}
	closed, added := 0, 0
	for index, day := range days[first:] {
		current, err := readReleaseTree(ctx, root, day.Tree)
		if err != nil {
			return releaseHistory{}, err
		}
		for name := range previous.release {
			if current.release[name] {
				continue
			}
			if current.plan[name] {
				history.MovedOut++
				continue
			}
			closed++
			closedSoFar[owner[name]]++
			history.Closed = append(history.Closed, releaseClosed{Date: day.Date.String(), Name: name, Component: owner[name]})
		}
		for name := range current.release {
			if !previous.release[name] {
				added++
			}
		}
		// A spec the day wrote at a release path, absent from the previous
		// day's release and from the whole of the day's plan tree, was added
		// and closed within the day. One the previous day's release held closed
		// through the comparison above, and one the day's tree still holds
		// elsewhere in the plan moved, so it counts as neither.
		for name := range written[index] {
			if previous.release[name] {
				continue
			}
			if current.plan[name] {
				continue
			}
			added++
			closed++
			closedSoFar[owner[name]]++
			history.Closed = append(history.Closed, releaseClosed{Date: day.Date.String(), Name: name, Component: owner[name]})
		}
		history.Days = append(history.Days, releaseHistoryDay{Date: day.Date.String(), Open: len(current.release), Closed: closed, Added: added})
		for index := range components.Release {
			id := components.Release[index].ID
			history.Components[id] = append(history.Components[id], closedSoFar[id])
		}
		previous = current
	}
	history.Added = added
	// Newest first, so the list of closed specs reads from the top. The specs
	// one day closed were found in map order, so they are sorted by name: every
	// build of the same history writes the same file and names the same spec
	// as the last closed.
	slices.SortFunc(history.Closed, func(a, b releaseClosed) int {
		if order := strings.Compare(b.Date, a.Date); order != 0 {
			return order
		}
		return strings.Compare(a.Name, b.Name)
	})
	return history, nil
}
