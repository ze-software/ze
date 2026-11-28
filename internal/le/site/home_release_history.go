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
// per day of the quarter.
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

// collectReleaseHistory derives the quarter's countdown from the committed
// history, at the last commit of each day since the quarter began: the
// release specs open that day, and between one day and the next the specs
// added (written or moved into the release), closed (gone from the plan
// tree) and moved out (still in the plan tree, outside the release). A closed
// spec counts for the component whose list names it. Nothing is recorded by
// hand, so every site build answers from the history as it stands.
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
	previous, err := readReleaseTree(ctx, root, days[first-1].Tree)
	if err != nil {
		return releaseHistory{}, err
	}
	history := releaseHistory{Quarter: quarter, Start: len(previous.release), Components: map[string][]int{}}
	closedSoFar := map[string]int{}
	closed, added := 0, 0
	for _, day := range days[first:] {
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
