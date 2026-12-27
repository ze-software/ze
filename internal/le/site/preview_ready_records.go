// Design: website/AI.md -- a new page is reviewed at its own address before it replaces one
// Related: preview_ready.go joins these records with the declarations.
package site

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// readyRecordsFile holds what no program can compute: plain names, one-line
// gaps, the needs of each job, and what each test with other software proves.
const readyRecordsFile = previewSource + "/ready.json"

// readyRecords is the whole of website/preview/ready.json.
type readyRecords struct {
	Sources  []string     `json:"sources"`
	Notes    []readyNote  `json:"notes"`
	Places   []readyPlace `json:"places"`
	Features []readyWords `json:"features"`
	Compared []readyRow   `json:"compared"`
	Proofs   []readyProof `json:"proofs"`
	Base     []readyNeed  `json:"base"`
	Jobs     []readyJob   `json:"jobs"`
}

// readyNote explains the changes around its date.
type readyNote struct {
	Date string `json:"date"`
	Text string `json:"text"`
}

// readyPlace is one part of the router on the map. Areas and Groups place the
// features and the comparison rows that nobody has described yet.
type readyPlace struct {
	ID     string   `json:"id"`
	Name   string   `json:"name"`
	Note   string   `json:"note"`
	Areas  []string `json:"areas"`
	Groups []string `json:"groups"`
}

// readyWords describes one feature. Short is how a sentence names it once it
// has passed all release checks.
type readyWords struct {
	ID    string   `json:"id"`
	Place string   `json:"place"`
	Name  string   `json:"name"`
	Does  string   `json:"does"`
	Gaps  []string `json:"gaps"`
	Short string   `json:"short"`
}

// readyRow describes one row of the comparison.
type readyRow struct {
	Row   string `json:"row"`
	Place string `json:"place"`
	Name  string `json:"name"`
	Does  string `json:"does"`
	Gap   string `json:"gap"`
}

// readyProof says what the tests of one feature with other software check.
type readyProof struct {
	Feature string   `json:"feature"`
	With    []string `json:"with"`
	Proves  string   `json:"proves"`
	Limit   string   `json:"limit"`
	Tests   []string `json:"tests"`
}

// readyNeed is one thing a job needs. Use is a feature or a comparison row.
type readyNeed struct {
	Use  string `json:"use"`
	Name string `json:"name"`
	// Part marks one part of a wider feature.
	Part bool `json:"part"`
	// Added marks our own judgement: the page of the job does not use it.
	Added bool `json:"added"`
	// Missing says that Ze does not have this part at all.
	Missing bool   `json:"missing"`
	Gap     string `json:"gap"`
	// Written is the page that states the gap.
	Written string `json:"written"`
}

// readyJob is one role a reader can choose.
type readyJob struct {
	ID    string      `json:"id"`
	Label string      `json:"label"`
	Who   string      `json:"who"`
	Page  string      `json:"page"`
	Title string      `json:"title"`
	Needs []readyNeed `json:"needs"`
}

// readyDecode refuses a field the record does not have, so a misspelled name
// cannot drop a gap in silence.
func readyDecode(source, name string, into any) error {
	content, err := os.ReadFile(filepath.Join(source, filepath.FromSlash(name))) //nolint:gosec // a site build reads the source it was pointed at
	if err != nil {
		return fmt.Errorf("read website/%s: %w", name, err)
	}
	decoder := json.NewDecoder(bytes.NewReader(content))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(into); err != nil {
		return fmt.Errorf("read website/%s: %w", name, err)
	}
	if len(bytes.TrimSpace(content[decoder.InputOffset():])) != 0 {
		return fmt.Errorf("read website/%s: there is text after the records", name)
	}
	return nil
}

func readReadyRecords(source string) (*readyRecords, error) {
	records := &readyRecords{}
	if err := readyDecode(source, readyRecordsFile, records); err != nil {
		return nil, err
	}
	if err := records.check(); err != nil {
		return nil, fmt.Errorf("website/%s: %w", readyRecordsFile, err)
	}
	return records, nil
}

func readReadyComparison(source string) (comparisonData, error) {
	var data comparisonData
	err := readyDecode(source, nosJSON, &data)
	return data, err
}

// check refuses what the records alone show to be wrong. The joins with the
// declarations and the comparison check the rest.
func (r *readyRecords) check() error {
	if len(r.Sources) == 0 {
		return errors.New("name the sources of the records")
	}
	if len(r.Places) == 0 {
		return errors.New("name at least one place")
	}
	for _, note := range r.Notes {
		if _, err := displayDate(note.Date); err != nil {
			return fmt.Errorf("note %q: %w", note.Text, err)
		}
	}
	seen := map[string]bool{}
	for index := range r.Features {
		words := &r.Features[index]
		if err := r.checkWords("feature", words.ID, words.Place, words.Name, words.Does, seen); err != nil {
			return err
		}
	}
	for index := range r.Compared {
		row := &r.Compared[index]
		if err := r.checkWords("comparison row", row.Row, row.Place, row.Name, row.Does, seen); err != nil {
			return err
		}
	}
	for index := range r.Jobs {
		job := &r.Jobs[index]
		if job.ID != readySlug(job.ID) {
			return fmt.Errorf("job %q: its id is an address, so use small letters, digits and hyphens", job.ID)
		}
		needs := slices.Concat(job.Needs, r.Base)
		for at := range needs {
			if err := needs[at].check(); err != nil {
				return fmt.Errorf("job %q: need %q: %w", job.ID, needs[at].Use, err)
			}
		}
	}
	return nil
}

func (r *readyRecords) checkWords(kind, id, place, name, does string, seen map[string]bool) error {
	if seen[id] {
		return fmt.Errorf("%s %q has two records", kind, id)
	}
	seen[id] = true
	if !slices.ContainsFunc(r.Places, func(known readyPlace) bool { return known.ID == place }) {
		return fmt.Errorf("%s %q: the router has no place %q", kind, id, place)
	}
	if name == "" {
		return fmt.Errorf("%s %q has no name", kind, id)
	}
	if does == "" {
		return fmt.Errorf("%s %q does not say what it does", kind, id)
	}
	return nil
}

func (n *readyNeed) check() error {
	if n.Gap != "" {
		if n.Written == "" {
			return errors.New("name the page that states its gap")
		}
		return nil
	}
	if n.Missing {
		return errors.New("say what is missing")
	}
	if n.Written != "" {
		return errors.New("it names a page for a gap, and has no gap")
	}
	return nil
}

// placeOfArea places a feature that has no record.
func (r *readyRecords) placeOfArea(area string) string {
	return r.placeWhere(func(place *readyPlace) bool { return slices.Contains(place.Areas, area) })
}

// placeOfGroup places a comparison row that has no record.
func (r *readyRecords) placeOfGroup(group string) string {
	return r.placeWhere(func(place *readyPlace) bool { return slices.Contains(place.Groups, group) })
}

// placeWhere answers the last place, the box itself, when no place matches.
func (r *readyRecords) placeWhere(matches func(*readyPlace) bool) string {
	for index := range r.Places {
		if matches(&r.Places[index]) {
			return r.Places[index].ID
		}
	}
	return r.Places[len(r.Places)-1].ID
}

var readyNotAddress = regexp.MustCompile(`[^a-z0-9]+`)

// readySlug is the rule of slug() in ready.js: "Prefix limits" is the address
// prefix-limits.
func readySlug(text string) string {
	return strings.Trim(readyNotAddress.ReplaceAllString(strings.ToLower(text), "-"), "-")
}
