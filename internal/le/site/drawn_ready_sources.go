// Design: website/AI.md -- a drawn page is its own markup, style and script around computed parts
// Related: drawn_ready.go joins these figures with the features.
// Related: home_release.go counts the same work for the home page.
package site

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/le/feature"
	"github.com/ze-software/ze/internal/le/interoplab"
	"github.com/ze-software/ze/internal/le/repo/objects"
	"github.com/ze-software/ze/internal/le/site/components"
	sitehistory "github.com/ze-software/ze/internal/le/site/history"
	specpath "github.com/ze-software/ze/internal/le/spec/path"
	"github.com/ze-software/ze/internal/le/spec/roadmap"
)

const (
	// readyFeaturesDirectory holds the declarations in every tree of the history.
	readyFeaturesDirectory = "features"
	readyRunsDirectory     = "features/runs"
	readyRunPassed         = "pass"
	// readyNew marks a feature that had no declaration at the start of the period.
	readyNew = "new"
)

// readyInterop is what we know of a feature with other software. A test that
// is written and a test with a recorded pass are different kinds.
type readyInterop struct {
	Kind   string   `json:"k"`
	With   []string `json:"who,omitempty"`
	Proves string   `json:"p,omitempty"`
	Limit  string   `json:"not,omitempty"`
	Tests  int      `json:"of,omitempty"`
	Passed int      `json:"n,omitempty"`
	Day    string   `json:"day,omitempty"`
	// Changed says that a test differs from the one that passed.
	Changed bool `json:"ch,omitempty"`
}

const (
	readyMetRun     = "run"     // at least one test has a recorded pass
	readyMetWritten = "written" // tests are written, and no pass is recorded
	readyMetOwn     = "own"     // it speaks to other software, and only our own tests check it
	readyMetNothing = "none"    // there is no other software to run it against
)

// addInterop gives each declared feature its tests with other software.
func (p *readyPage) addInterop(ctx context.Context, repository string, declarations []feature.Declaration, proofs []readyProof) error {
	passed, err := readyPasses(repository)
	if err != nil {
		return err
	}
	byID := feature.ByID(declarations)
	proofOf := map[string]*readyProof{}
	for index := range proofs {
		proof := &proofs[index]
		if err := proof.check(repository, byID[proof.Feature]); err != nil {
			return fmt.Errorf("website/%s: proof of %q: %w", readyRecordsFile, proof.Feature, err)
		}
		if proofOf[proof.Feature] != nil {
			return fmt.Errorf("website/%s: proof of %q: it is there twice", readyRecordsFile, proof.Feature)
		}
		proofOf[proof.Feature] = proof
	}
	for index := range p.Items[:p.Declared] {
		item := &p.Items[index]
		if item.Interop, err = readyMet(ctx, repository, byID[item.Key], proofOf[item.Key], passed); err != nil {
			return fmt.Errorf("features/%s.md: %w", item.Key, err)
		}
	}
	return nil
}

// check refuses a line about a test that the repository or the feature lacks.
func (r *readyProof) check(repository string, declaration *feature.Declaration) error {
	if declaration == nil {
		return errors.New("no feature has this name")
	}
	if len(r.Tests) == 0 {
		return errors.New("name the tests that it describes")
	}
	if len(r.With) == 0 {
		return errors.New("name the other software")
	}
	for _, test := range r.Tests {
		directory, err := readyScenario(test)
		if err != nil {
			return err
		}
		if _, err := os.Stat(filepath.Join(repository, filepath.FromSlash(directory))); err != nil {
			return fmt.Errorf("the test %s is gone: %w", test, err)
		}
		if !slices.Contains(declaration.Interop, test) {
			return fmt.Errorf("features/%s.md does not name the test %s", r.Feature, test)
		}
	}
	return nil
}

// readyScenario answers the directory of a test named suite/scenario.
func readyScenario(test string) (string, error) {
	suite, name, _ := strings.Cut(test, "/")
	meta, known := interoplab.SuiteMetaNamed(suite)
	if !known {
		return "", fmt.Errorf("the test %q names no suite", test)
	}
	return path.Join(meta.ScenarioRoot, name), nil
}

// readyMet reads one feature. Only a recorded pass makes it readyMetRun.
func readyMet(ctx context.Context, repository string, declaration *feature.Declaration, proof *readyProof, passed map[string]feature.ScenarioRun) (*readyInterop, error) {
	tests := make([]string, 0, len(declaration.Interop))
	for _, test := range declaration.Interop {
		if !slices.Contains(declaration.StubEvidence, test) {
			tests = append(tests, test)
		}
	}
	if len(tests) == 0 {
		return &readyInterop{Kind: readyMetAlone(declaration)}, nil
	}
	met := &readyInterop{Kind: readyMetWritten, Tests: len(tests)}
	if proof != nil {
		met.With, met.Proves, met.Limit = proof.With, proof.Proves, proof.Limit
	}
	last := ""
	for _, test := range tests {
		run, held := passed[test]
		if !held {
			continue
		}
		met.Kind = readyMetRun
		met.Passed++
		last = max(last, run.Date)
		directory, err := readyScenario(test)
		if err != nil {
			return nil, err
		}
		output, err := publicationGit(ctx, repository, "rev-parse", "--verify", "--end-of-options", "HEAD:"+directory)
		if err != nil {
			return nil, fmt.Errorf("the test %s has a recorded pass and no committed directory: %w", test, err)
		}
		if strings.TrimSpace(string(output)) != run.ScenarioTree {
			met.Changed = true
		}
	}
	if last == "" {
		return met, nil
	}
	var err error
	met.Day, err = displayDate(last)
	return met, err
}

// readyMetAlone answers for a feature that names no test with other software. A
// protocol, a stand-in and an RFC each mean that other software exists.
func readyMetAlone(declaration *feature.Declaration) string {
	switch {
	case declaration.Kind == feature.KindProtocol, len(declaration.StubEvidence) > 0, len(declaration.RFCs) > 0:
		return readyMetOwn
	default:
		return readyMetNothing
	}
}

// readyPasses answers the last recorded pass of each test.
func readyPasses(repository string) (map[string]feature.ScenarioRun, error) {
	passed := map[string]feature.ScenarioRun{}
	directory := filepath.Join(repository, filepath.FromSlash(readyRunsDirectory))
	entries, err := os.ReadDir(directory)
	if errors.Is(err, fs.ErrNotExist) {
		return passed, nil // nothing has been recorded
	}
	if err != nil {
		return nil, err
	}
	for _, entry := range entries {
		if path.Ext(entry.Name()) != ".json" {
			continue
		}
		content, err := os.ReadFile(filepath.Join(directory, entry.Name())) //nolint:gosec // a site build reads the checkout it was pointed at
		if err != nil {
			return nil, err
		}
		var record feature.RunRecord
		if err := json.Unmarshal(content, &record); err != nil {
			return nil, fmt.Errorf("%s/%s: %w", readyRunsDirectory, entry.Name(), err)
		}
		for _, run := range record.Interop {
			if run.Result == readyRunPassed && run.Date >= passed[run.Scenario].Date {
				passed[run.Scenario] = run
			}
		}
	}
	return passed, nil
}

// readyArea is the work left in one area before the first release.
type readyArea struct {
	ID   string `json:"id"`
	Name string `json:"n"`
	Left int    `json:"left"`
	// The four kinds of work, which Left adds up.
	Build int `json:"build"`
	Fix   int `json:"fix"`
	Prove int `json:"prove"`
	Ship  int `json:"ship"`
}

func (a *readyArea) add(bucket string) error {
	switch bucket {
	case specpath.ReleaseFeatures:
		a.Build++
	case specpath.Fixes:
		a.Fix++
	case specpath.Validation:
		a.Prove++
	case specpath.Delivery:
		a.Ship++
	default:
		return fmt.Errorf("the bucket %q is not release work", bucket)
	}
	a.Left++
	return nil
}

// readyFlow is how the release work moved since the quarter began.
type readyFlow struct {
	Since  string `json:"since"`
	Closed int    `json:"closed"`
	Added  int    `json:"added"`
	Moved  int    `json:"moved"`
}

// addWork counts the committed release work by area, through the readers of the
// home page's countdown.
func (p *readyPage) addWork(ctx context.Context, paths Paths) error {
	catalog, err := readReleaseCatalog(paths.Source)
	if err != nil {
		return err
	}
	snapshot, err := roadmap.Collect(ctx, paths.Repository, "HEAD")
	if err != nil {
		return err
	}
	if err := p.countWork(&catalog, snapshot.Items); err != nil {
		return err
	}
	history, err := collectReleaseHistory(paths.Repository, catalog.Quarter, &catalog)
	if err != nil {
		return readyWarn("how the release work moved", err)
	}
	if len(history.Days) == 0 {
		return nil
	}
	p.Flow = &readyFlow{
		Since: releaseDay(history.Quarter), Closed: history.Days[len(history.Days)-1].Closed,
		Added: history.Added, Moved: history.MovedOut,
	}
	return nil
}

func (p *readyPage) countWork(catalog *releaseComponents, items []roadmap.Item) error {
	p.Areas, p.Left = make([]readyArea, 0, len(catalog.Release)), 0
	at := map[string]int{}
	for index := range catalog.Release {
		component := &catalog.Release[index]
		name, _, _ := strings.Cut(component.Title, " (")
		at[component.ID] = index
		p.Areas = append(p.Areas, readyArea{ID: component.ID, Name: name})
	}
	for index := range items {
		item := &items[index]
		if components.PlacementOf(item.Path) != components.PlacementRelease {
			continue
		}
		var subsystem []string
		if item.Subsystem != "" {
			subsystem = []string{item.Subsystem}
		}
		id, _, err := catalog.Declared(item.Name, item.Path, subsystem)
		if err != nil {
			return err
		}
		area, held := at[id]
		if !held {
			return fmt.Errorf("%s: the release has no area %q", item.Path, id)
		}
		if err := p.Areas[area].add(item.Bucket); err != nil {
			return fmt.Errorf("%s: %w", item.Path, err)
		}
		p.Left++
	}
	return nil
}

// addHistory gives each feature the state it had readyDays ago. A shallow clone
// does not know, so the page then says nothing about changes.
func (p *readyPage) addHistory(ctx context.Context, repository string, now time.Time, notes []readyNote) error {
	start := now.AddDate(0, 0, -readyDays)
	then, err := readyStatesOn(ctx, repository, start)
	if err != nil {
		return readyWarn("what changed in the last month", err)
	}
	p.Dated = true
	for index := range p.Items[:p.Declared] {
		item := &p.Items[index]
		state, held := then[item.Key]
		if held {
			item.Before = readyStateWords[state]
			continue
		}
		item.Before = readyNew
	}
	first, last := start.Format(dataDateLayout), now.Format(dataDateLayout)
	for _, note := range notes {
		if note.Date > first && note.Date <= last {
			p.Note = note.Text
		}
	}
	return nil
}

// readyStatesOn reads the declarations as they were at the end of a day. One
// that today's reader cannot read is unspecified, and never missing.
func readyStatesOn(ctx context.Context, repository string, on time.Time) (map[string]readyState, error) {
	head, err := objects.Resolve(ctx, repository, "HEAD")
	if err != nil {
		return nil, err
	}
	commits, err := objects.FirstParents(ctx, repository, head)
	if err != nil {
		return nil, err
	}
	days, err := sitehistory.SelectDays(commits)
	if err != nil {
		return nil, err
	}
	limit, tree := sitehistory.DateOf(on), ""
	for _, day := range days {
		if day.Date.Compare(limit) > 0 {
			break
		}
		tree = day.Tree
	}
	if tree == "" {
		return nil, fmt.Errorf("the history has no commit on or before %s", limit)
	}
	entries, err := objects.List(ctx, repository, tree)
	if err != nil {
		return nil, err
	}
	var names, blobs []string
	for _, entry := range entries {
		if path.Dir(entry.Path) != readyFeaturesDirectory {
			continue
		}
		name, markdown := strings.CutSuffix(path.Base(entry.Path), ".md")
		if markdown && name != "README" {
			names, blobs = append(names, name), append(blobs, entry.ID)
		}
	}
	if len(names) == 0 {
		return nil, fmt.Errorf("the tree of %s holds no feature declaration", limit)
	}
	texts, err := objects.Read(ctx, repository, blobs)
	if err != nil {
		return nil, err
	}
	states := make(map[string]readyState, len(names))
	for index, name := range names {
		states[name] = readyUnspecified
		if declaration, err := feature.Parse(string(texts[index]), name, readyFeaturesDirectory+"/"+name+".md"); err == nil {
			states[name] = readyStateOf(declaration.Scope, declaration.Level)
		}
	}
	return states, nil
}

// readyWarn reports a sentence the page leaves out, and answers only a failure
// to report it.
func readyWarn(what string, cause error) error {
	var line textbuf.Buffer
	line.Str("warning: the page \"What is ready?\" does not say ").Str(what).Str(": ").Str(cause.Error()).Byte('\n')
	_, err := os.Stderr.Write(line.Bytes())
	return err
}
