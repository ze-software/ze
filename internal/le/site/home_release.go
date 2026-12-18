// Design: docs/contributing/gh-pages.md -- the homepage countdown to the first release.
// Related: roadmap.go -- the same roadmap snapshot, published as the release roadmap page.
// Related: home_release_view.go -- the view of these rows, and the section it fills
package site

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"

	"github.com/ze-software/ze/internal/le/feature"
	"github.com/ze-software/ze/internal/le/site/components"
	"github.com/ze-software/ze/internal/le/spec/roadmap"
)

// releaseComponentsFile is the base name of components.File, the catalog of
// the components shown on the homepage and their order, for the messages that
// name it under data/. A spec names its component in its Subsystem row
// (components.Declared); the counts come from the specs themselves.
const releaseComponentsFile = "release-components.json"

// releaseHistoryArtifact publishes, per day since the quarter began, the
// release specs open, closed and added, derived from the history at each
// build, and the view of them the homepage section shows.
const releaseHistoryArtifact = "data/release-history.json"

// releaseComponent and releaseComponents are the catalog as the components
// package, its one reader, answers it: the site renders what the commit gate
// judges.
type (
	releaseComponent  = components.Component
	releaseComponents = components.Catalog
)

type releaseHistoryDay struct {
	Date   string `json:"date"`
	Open   int    `json:"open"`
	Closed int    `json:"closed"`
	Added  int    `json:"added"`
}

type releaseClosed struct {
	Date      string `json:"date"`
	Name      string `json:"name"`
	Component string `json:"component"`
}

type releaseHistory struct {
	Quarter string              `json:"quarter"`
	Days    []releaseHistoryDay `json:"days"`
	Closed  []releaseClosed     `json:"closed"`
	// Start counts the release specs open when the quarter began, Added the
	// specs written or moved into the release since, MovedOut the specs moved
	// out of it.
	Start    int `json:"start"`
	Added    int `json:"added"`
	MovedOut int `json:"moved_out"`
	// movedOut names each spec counted in MovedOut, so a component can tell
	// release work moved after the release this quarter from work that closed
	// before it began.
	movedOut map[string]bool
	// Components holds, per component, the specs closed since the quarter
	// began, counted up to each recorded day.
	Components map[string][]int `json:"components"`
	// View holds every value the homepage section shows, as the text it
	// prints: the one copy the page's markers are filled from. The collector
	// leaves it nil, and publishReleaseProgress sets it.
	View *releaseView `json:"view,omitempty"`
}

// releaseStageNames names each stage once. The section is a countdown: a
// closed spec leaves the plan tree, so its square leaves the tile and the
// counts only go down.
var releaseStageNames = [...]string{"ready", "designed", "outlined", "blocked"}

const (
	stageReady = iota
	stageDesigned
	stageOutlined
	stageBlocked
)

// releaseStages counts the specs of one component by stage.
type releaseStages [len(releaseStageNames)]int

func (s releaseStages) total() int {
	sum := 0
	for _, count := range s {
		sum += count
	}
	return sum
}

// releaseStageOf places every Status a spec may declare (specstatus.Vocabulary)
// on a stage, and refuses any other. A spec marked done stays in the plan tree
// until its closing commit deletes it, and the history counts it open until
// then, so it is counted with the specs being worked.
func releaseStageOf(status string) (int, error) {
	switch status {
	case "ready", "in-progress", "verification", "done":
		return stageReady, nil
	case "design":
		return stageDesigned, nil
	case "skeleton":
		return stageOutlined, nil
	case "blocked", "deferred":
		return stageBlocked, nil
	}
	return 0, fmt.Errorf("spec status %q has no stage on the homepage road to the first release", status)
}

// releaseSpec is one open spec of a component. rank orders the specs from the
// most important to the least.
type releaseSpec struct {
	title    string
	bucket   string
	priority string
	stage    int
	rank     int
}

// releaseFeatureSummary aggregates the implemented feature declarations
// (features/*.md) indexed under one homepage component.
type releaseFeatureSummary struct {
	total    int
	complete int
	partial  int
	tests    int
	interop  int
}

// releaseDependsName finds the specs a Depends cell names, in any of the forms
// the cells use (a bare stem, a file name or a path).
var releaseDependsName = regexp.MustCompile(`spec-([a-z0-9][a-z0-9-]*[a-z0-9])`)

// releaseRanks answers, for every open release spec, its place in the order
// of work: the roadmap's own order (priority, then bucket, then status), with a
// spec placed after every open spec it depends on.
func releaseRanks(items []roadmap.Item) map[string]int {
	index := map[string]int{}
	for position := range items {
		if components.PlacementOf(items[position].Path) == components.PlacementRelease {
			index[items[position].Name] = position
		}
	}
	ranks := make(map[string]int, len(index))
	visiting := map[string]bool{}
	var rank func(name string) int
	rank = func(name string) int {
		if known, ok := ranks[name]; ok {
			return known
		}
		// Positions are spaced so a spec placed right after a dependency never
		// ties with the spec the roadmap puts next.
		position := index[name] * len(items)
		if visiting[name] {
			return position // a dependency cycle: keep the roadmap's own place
		}
		visiting[name] = true
		result := position
		for _, match := range releaseDependsName.FindAllStringSubmatch(items[index[name]].Depends, -1) {
			if dependency := match[1]; dependency != name {
				if _, open := index[dependency]; open {
					result = max(result, rank(dependency)+1)
				}
			}
		}
		delete(visiting, name)
		ranks[name] = result
		return result
	}
	for name := range index {
		rank(name)
	}
	return ranks
}

type releaseRow struct {
	component *releaseComponent
	open      []releaseSpec
	closed    []string // specs of the component the quarter's history saw close
	delayed   int      // specs of the component filed after the first release
	movedOut  int      // of those, the specs the quarter moved out of the release
	stages    releaseStages
	features  releaseFeatureSummary
}

func (r *releaseRow) add(spec releaseSpec) {
	r.open = append(r.open, spec)
	r.stages[spec.stage]++
}

// readReleaseCatalog reads the components catalog of a website source
// through components.Parse, its one reader. The countdown and the scenario
// card both measure from the quarter it names.
func readReleaseCatalog(source string) (releaseComponents, error) {
	content, err := os.ReadFile(filepath.Join(source, filepath.FromSlash(components.File))) //nolint:gosec // a site build reads the source it was pointed at
	if err != nil {
		return releaseComponents{}, fmt.Errorf("read the homepage's components, website/%s: %w", components.File, err)
	}
	return components.Parse(components.Path, content)
}

// homeReleaseProgress renders the homepage countdown to the first release.
func homeReleaseProgress(paths Paths) (string, error) {
	catalog, err := readReleaseCatalog(paths.Source)
	if err != nil {
		return "", err
	}
	history, err := collectReleaseHistory(paths.Repository, catalog.Quarter, &catalog)
	if err != nil {
		return "", fmt.Errorf("homepage countdown history: %w", err)
	}
	snapshot, err := roadmap.Collect(context.Background(), paths.Repository, "HEAD")
	if err != nil {
		return "", fmt.Errorf("homepage countdown to the first release: %w", err)
	}
	items := make(map[string]*roadmap.Item, len(snapshot.Items))
	for index := range snapshot.Items {
		items[snapshot.Items[index].Name] = &snapshot.Items[index]
	}
	ranks := releaseRanks(snapshot.Items)
	rows := make([]releaseRow, len(catalog.Release))
	rowOf := make(map[string]int, len(catalog.Release))
	for index := range catalog.Release {
		rows[index].component = &catalog.Release[index]
		rowOf[catalog.Release[index].ID] = index
	}
	afterCounts := make([]int, len(catalog.After))
	afterOf := make(map[string]int, len(catalog.After))
	for index := range catalog.After {
		afterOf[catalog.After[index].ID] = index
	}
	for index := range snapshot.Items {
		item := &snapshot.Items[index]
		// The roadmap reads an empty Subsystem row as no row, so both are
		// refused for a release or post-release spec as the row a spec has
		// not written.
		var subsystem []string
		if item.Subsystem != "" {
			subsystem = []string{item.Subsystem}
		}
		id, declared, err := catalog.Declared(item.Name, item.Path, subsystem)
		if err != nil {
			return "", err
		}
		if !declared {
			continue // a proposal that names no component
		}
		// Only a release spec counts toward the release. A post-release spec
		// shows only in the marks the countdown leaves out of its figures: its
		// component's post-release count, or the strip of a component after
		// the release.
		switch components.PlacementOf(item.Path) {
		case components.PlacementProposal:
			continue // an unapproved proposal is scheduled in no release
		case components.PlacementPostRelease:
			if at, after := afterOf[id]; after {
				afterCounts[at]++
				continue
			}
			rows[rowOf[id]].delayed++ // filed after the first release: neither done nor left
			if history.movedOut[item.Name] {
				rows[rowOf[id]].movedOut++
			}
			continue
		case components.PlacementUnspecified:
			return "", fmt.Errorf("%s: components.Declared answered a spec filed in no tree it covers; report this site build defect", item.Path)
		case components.PlacementRelease:
		}
		row := &rows[rowOf[id]]
		stage, err := releaseStageOf(item.Status)
		if err != nil {
			return "", fmt.Errorf("%s: %w", item.Path, err)
		}
		row.add(releaseSpec{title: item.Title, bucket: item.Bucket, priority: item.Priority, stage: stage, rank: ranks[item.Name]})
	}
	featureIndex, err := collectReleaseFeatures(paths.Repository)
	if err != nil {
		return "", fmt.Errorf("homepage countdown features: %w", err)
	}
	for index := range rows {
		rows[index].features = featureIndex[rows[index].component.ID]
		open := rows[index].open
		sort.SliceStable(open, func(a, b int) bool { return open[a].rank < open[b].rank })
		// A spec closed, written again and closed again is one spec closed.
		seen := map[string]bool{}
		for _, closed := range history.Closed {
			if closed.Component == rows[index].component.ID && !seen[closed.Name] {
				seen[closed.Name] = true
				rows[index].closed = append(rows[index].closed, closed.Name)
			}
		}
	}
	return publishReleaseProgress(paths.Output, &catalog, &history, rows, afterCounts)
}

// collectReleaseFeatures indexes implemented feature declarations under
// features/*.md by their declared Subsystem id, deduplicating test and interop
// entries within each subsystem so shared evidence is counted once. A synthetic
// test repository without a features/ directory returns an empty map.
func collectReleaseFeatures(repository string) (map[string]releaseFeatureSummary, error) {
	if _, err := os.Stat(filepath.Join(repository, "features")); errors.Is(err, os.ErrNotExist) {
		return map[string]releaseFeatureSummary{}, nil
	} else if err != nil {
		return nil, err
	}
	declarations, err := feature.Declared(repository)
	if err != nil {
		return nil, err
	}
	type counts struct {
		total    int
		complete int
		partial  int
		tests    map[string]bool
		interop  map[string]bool
	}
	bySubsystem := map[string]*counts{}
	for index := range declarations {
		decl := &declarations[index]
		if decl.Subsystem == "" {
			continue
		}
		if !decl.Scope.Implemented() {
			continue
		}
		entry := bySubsystem[decl.Subsystem]
		if entry == nil {
			entry = &counts{tests: map[string]bool{}, interop: map[string]bool{}}
			bySubsystem[decl.Subsystem] = entry
		}
		entry.total++
		if decl.Scope == feature.ScopeComplete {
			entry.complete++
		} else {
			entry.partial++
		}
		for _, test := range decl.RealPathTests {
			entry.tests[test] = true
		}
		for _, scenario := range decl.Interop {
			entry.interop[scenario] = true
		}
	}
	result := make(map[string]releaseFeatureSummary, len(bySubsystem))
	for id, entry := range bySubsystem {
		result[id] = releaseFeatureSummary{
			total:    entry.total,
			complete: entry.complete,
			partial:  entry.partial,
			tests:    len(entry.tests),
			interop:  len(entry.interop),
		}
	}
	return result, nil
}
