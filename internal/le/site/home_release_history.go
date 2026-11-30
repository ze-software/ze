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

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/le/repo/objects"
	"github.com/ze-software/ze/internal/le/site/components"
	sitehistory "github.com/ze-software/ze/internal/le/site/history"
	specstatus "github.com/ze-software/ze/internal/le/spec/status"
)

// releaseLastText is where the last text of one closed spec lies: a blob a
// day's tree held, or a text a commit of the closing day wrote. day is the
// index of the closing day among the quarter's days.
type releaseLastText struct {
	day     int
	blob    string
	written releaseWritten
}

// releaseClosureComponents sets the component of each closure in history,
// whose last text lasts[i] locates for history.Closed[i], and the closed count
// per component per day. A closure whose component components.Closed cannot
// resolve, and a closed-before-rows name the quarter never closes, stop the
// build: the record holds only the quarter's closures from before the rows.
func releaseClosureComponents(ctx context.Context, root string, catalog *releaseComponents, history *releaseHistory, lasts []releaseLastText) error {
	var blobs []string
	for _, last := range lasts {
		if last.blob != "" {
			blobs = append(blobs, last.blob)
		}
	}
	read, err := objects.Read(ctx, root, blobs)
	if err != nil {
		return fmt.Errorf("read the last text of the specs the quarter closed: %w", err)
	}
	perDay := make([]map[string]int, len(history.Days))
	closedNames := map[string]bool{}
	next := 0
	for index, last := range lasts {
		var text []byte
		if last.blob == "" {
			written, present, err := objects.ReadPath(ctx, root, last.written.tree, last.written.path)
			if err != nil {
				return fmt.Errorf("read %s as the day %s closed it: %w", last.written.path, history.Closed[index].Date, err)
			}
			if !present {
				return fmt.Errorf("the tree %s holds no %s, which the plan changes say it wrote; report this site build defect", last.written.tree, last.written.path)
			}
			text = written
		} else {
			text = read[next]
			next++
		}
		closure := &history.Closed[index]
		id, err := catalog.Closed(closure.Name, specstatus.SubsystemRows(string(text)))
		if err != nil {
			return err
		}
		closure.Component = id
		closedNames[closure.Name] = true
		if perDay[last.day] == nil {
			perDay[last.day] = map[string]int{}
		}
		perDay[last.day][id]++
	}
	for name := range catalog.ClosedBeforeRows {
		if !closedNames[name] {
			return opererr.New(name+" is in closed-before-rows in "+components.Path+", and the quarter that began "+history.Quarter+" never closes it",
				"the record holds only the release specs this quarter closed before specs carried a Subsystem row, so the name is misspelled or closed in an earlier quarter",
				"remove "+name+" from closed-before-rows in "+components.Path)
		}
	}
	for _, id := range catalog.ReleaseIDs() {
		count := 0
		series := make([]int, 0, len(history.Days))
		for day := range history.Days {
			count += perDay[day][id]
			series = append(series, count)
		}
		history.Components[id] = series
	}
	return nil
}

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
	release map[string]bool   // specs of the first release
	blobs   map[string]string // the blob of each spec of the first release
	plan    map[string]bool   // specs anywhere in the plan tree
}

func readReleaseTree(ctx context.Context, root, tree string) (releaseTree, error) {
	entries, err := objects.List(ctx, root, tree)
	if err != nil {
		return releaseTree{}, err
	}
	specs := releaseTree{release: map[string]bool{}, blobs: map[string]string{}, plan: map[string]bool{}}
	for _, entry := range entries {
		if !planSpecPath.MatchString(entry.Path) {
			continue
		}
		name := specName(entry.Path)
		specs.plan[name] = true
		if releaseSpecPath.MatchString(entry.Path) {
			specs.release[name] = true
			specs.blobs[name] = entry.ID
		}
	}
	return specs, nil
}

// releaseWritten is where the last text a day wrote of a release spec lies:
// the tree of the commit that wrote it, and its path there.
type releaseWritten struct {
	tree, path string
}

// releaseSpecsWritten answers, for each day from days[first] on, the specs a
// commit of that day added at a release path, each with where the day's last
// text of it lies, a day's commits being those after the previous day's last
// commit up to its own. A spec written and deleted again between two day
// snapshots is in neither tree, so only these changes show it. One git log
// reads the whole quarter.
func releaseSpecsWritten(ctx context.Context, root string, commits []objects.Commit, days []sitehistory.Day, first int) ([]map[string]releaseWritten, error) {
	base := days[first-1].Commit
	start := slices.IndexFunc(commits, func(commit objects.Commit) bool { return commit.ID == base })
	if start < 0 {
		return nil, fmt.Errorf("the last commit %s of %s is not in the first-parent history its days were selected from; report this site build defect", base, days[first-1].Date)
	}
	dayOf := make(map[string]int, len(commits)-start)
	treeOf := make(map[string]string, len(commits)-start)
	at := 0
	for _, commit := range commits[start+1:] {
		dayOf[commit.ID] = at
		treeOf[commit.ID] = commit.Tree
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
	written := make([]map[string]releaseWritten, len(days)-first)
	for _, commit := range changes {
		day, known := dayOf[commit.ID]
		if !known {
			return nil, fmt.Errorf("git answered the plan changes of commit %s, which is not on the first-parent line after %s; repair the repository", commit.ID, base)
		}
		for _, change := range commit.Changes {
			if !releaseSpecPath.MatchString(change.Path) {
				continue
			}
			name := specName(change.Path)
			// A spec the day added and then changed is found at its last change,
			// so its component comes from the last text it held.
			switch change.Kind {
			case objects.ChangeAdded:
			case objects.ChangeModified, objects.ChangeTypeChanged:
				if _, added := written[day][name]; !added {
					continue
				}
			case objects.ChangeDeleted, objects.ChangeUnspecified:
				continue
			}
			if written[day] == nil {
				written[day] = map[string]releaseWritten{}
			}
			written[day][name] = releaseWritten{tree: treeOf[commit.ID], path: change.Path}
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
// A closed spec counts for the component the Subsystem row of its last text
// names, or, for a spec closed before specs carried the row, the one
// closed-before-rows in the catalog gives it (components.Closed). Nothing
// else is recorded by hand, so every site build answers from the history as
// it stands.
func collectReleaseHistory(root, quarter string, catalog *releaseComponents) (releaseHistory, error) {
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
	written, err := releaseSpecsWritten(ctx, root, commits, days, first)
	if err != nil {
		return releaseHistory{}, err
	}
	previous, err := readReleaseTree(ctx, root, days[first-1].Tree)
	if err != nil {
		return releaseHistory{}, err
	}
	history := releaseHistory{Quarter: quarter, Start: len(previous.release), Components: map[string][]int{}, movedOut: map[string]bool{}}
	// Each closure's component is resolved once the quarter is read, from the
	// last text the spec held (releaseClosureComponents).
	var lasts []releaseLastText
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
				history.movedOut[name] = true
				continue
			}
			closed++
			lasts = append(lasts, releaseLastText{day: index, blob: previous.blobs[name]})
			history.Closed = append(history.Closed, releaseClosed{Date: day.Date.String(), Name: name})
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
		for name, text := range written[index] {
			if previous.release[name] {
				continue
			}
			if current.plan[name] {
				continue
			}
			added++
			closed++
			lasts = append(lasts, releaseLastText{day: index, written: text})
			history.Closed = append(history.Closed, releaseClosed{Date: day.Date.String(), Name: name})
		}
		history.Days = append(history.Days, releaseHistoryDay{Date: day.Date.String(), Open: len(current.release), Closed: closed, Added: added})
		previous = current
	}
	history.Added = added
	if err := releaseClosureComponents(ctx, root, catalog, &history, lasts); err != nil {
		return releaseHistory{}, err
	}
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
