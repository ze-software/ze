// Design: docs/contributing/spec-workflow.md -- committed release roadmap.
// Package roadmap reports the spec population of one immutable Git tree.
package roadmap

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"os/exec"
	"slices"
	"strings"
	"time"

	repoobjects "github.com/ze-software/ze/internal/le/repo/objects"
	specpath "github.com/ze-software/ze/internal/le/spec/path"
	specstatus "github.com/ze-software/ze/internal/le/spec/status"
)

// Qualification states the release boundary without claiming readiness from counts.
const Qualification = "Every release category is required; post-release work and unapproved proposals are not release commitments. Dependencies take precedence over priority."

// Named failures distinguish an unreadable population from an empty one.
var (
	ErrRevision  = errors.New("roadmap revision unavailable")
	ErrPlan      = errors.New("roadmap plan tree missing")
	ErrRead      = errors.New("roadmap tree read failed")
	ErrDuplicate = errors.New("roadmap duplicate spec identity")
)

// Item contains only the metadata published by the roadmap, never a spec body.
type Item struct {
	Name          string   `json:"name"`
	Title         string   `json:"title"`
	Path          string   `json:"path"`
	Bucket        string   `json:"bucket"`
	Status        string   `json:"status"`
	Priority      string   `json:"priority"`
	ReleaseReason string   `json:"release-reason"`
	Subsystem     string   `json:"subsystem"` // the Subsystem Meta cell, "" when the spec has no such row
	Depends       string   `json:"depends"`
	Phase         string   `json:"phase"`
	Set           string   `json:"set"`
	Updated       string   `json:"updated"`
	SourceURL     string   `json:"source-url"`
	RFCGaps       []string `json:"rfc-gaps"` // the `RFC gaps` Meta cell, as specstatus parses it
	// Profiles names every use-case profile whose closure, read from the same
	// revision's standards/rfc/ tree, holds a stem RFCGaps names. Empty when the spec
	// declares no gaps; a gap the revision cannot place is a diagnostic.
	Profiles    []string `json:"profiles"`
	Diagnostics []string `json:"diagnostics"`
}

// Counts count files, including every malformed and parked item.
type Counts struct {
	Total      int            `json:"total"`
	Required   int            `json:"required"`
	NiceToHave int            `json:"nice-to-have"`
	Buckets    map[string]int `json:"buckets"`
	Statuses   map[string]int `json:"statuses"`
}

// Snapshot is the reproducible input shared by the repository, site, and news.
type Snapshot struct {
	SchemaVersion int                 `json:"schema-version"`
	Revision      string              `json:"revision"`
	InputDigest   string              `json:"input-digest"`
	Qualification string              `json:"qualification"`
	Measure       string              `json:"measure"`
	Counts        Counts              `json:"counts"`
	Items         []Item              `json:"items"`
	Categories    []specpath.Category `json:"categories"`
}

// Collect resolves revision once, then reads only objects reachable from that commit.
// An empty revision explicitly selects committed HEAD. No working-tree files are read.
func Collect(ctx context.Context, root, revision string) (Snapshot, error) {
	resolved, err := resolve(ctx, root, revision)
	if err != nil {
		return Snapshot{}, err
	}
	entries, err := tree(ctx, root, resolved)
	if err != nil {
		return Snapshot{}, err
	}
	blobs, err := readBlobs(ctx, root, entries)
	if err != nil {
		return Snapshot{}, err
	}
	snapshot := Snapshot{
		SchemaVersion: 2, Revision: resolved, Qualification: Qualification,
		Measure: "spec work items; counts do not measure effort or release readiness",
		Items:   make([]Item, 0, len(entries)),
		Counts:  Counts{Buckets: make(map[string]int), Statuses: make(map[string]int)},
	}
	snapshot.Categories = snapshotCategories(entries)
	for _, category := range snapshot.Categories {
		if category.Dir == specpath.Root {
			snapshot.Qualification = "Historical inventory: original directory classifications are preserved, not mapped to current queues. Counts do not establish release readiness."
			break
		}
	}
	order := make(map[string]int, len(snapshot.Categories))
	required := make(map[string]bool, len(snapshot.Categories))
	for index, category := range snapshot.Categories {
		snapshot.Counts.Buckets[category.Name] = 0
		order[category.Name] = index
		required[category.Name] = category.Required
	}
	identities := make(map[string]string, len(entries))
	digest := sha256.New()
	var corpus *rfcCorpus
	population := make([]specstatus.Spec, 0, len(entries))
	for index, entry := range entries {
		// A malformed cell the parser left out still reaches the reader: its
		// warning becomes this item's diagnostic.
		warnings := make([]string, 0)
		parsed, err := specstatus.ParseHistorical(blobs[index], entry.path, func(message string) { warnings = append(warnings, message) })
		if err != nil {
			return Snapshot{}, fmt.Errorf("%w: %s: %w", ErrRead, entry.path, err)
		}
		if previous, exists := identities[parsed.Name]; exists {
			return Snapshot{}, fmt.Errorf("%w: %s and %s", ErrDuplicate, previous, entry.path)
		}
		identities[parsed.Name] = entry.path
		population = append(population, parsed)
		// Hash writes cannot fail. Length framing prevents path/content ambiguity.
		fmt.Fprintf(digest, "%d:%s%d:", len(entry.path), entry.path, len(blobs[index])) //nolint:errcheck // hash.Hash writes cannot fail.
		digest.Write(blobs[index])                                                      //nolint:errcheck // hash.Hash writes cannot fail.
		item := Item{
			Name: parsed.Name, Title: parsed.Title, Path: parsed.Path, Bucket: parsed.Bucket,
			Status: parsed.Status, Depends: parsed.Depends, Phase: parsed.Phase,
			Priority: parsed.Priority, ReleaseReason: parsed.ReleaseReason,
			Subsystem: parsed.Subsystem,
			Updated:   parsed.Updated, SourceURL: sourceURL(resolved, entry.path),
			RFCGaps:     parsed.RFCGaps,
			Profiles:    make([]string, 0),
			Diagnostics: warnings,
		}
		itemDiagnostics(&item)
		if len(item.RFCGaps) != 0 {
			// The corpus is read once, and only for a revision whose specs
			// declare a gap: a historical tree with none never pays for it.
			if corpus == nil {
				corpus = loadRFCCorpus(ctx, root, resolved)
			}
			corpus.place(&item)
		}
		snapshot.Items = append(snapshot.Items, item)
		snapshot.Counts.Total++
		snapshot.Counts.Buckets[item.Bucket]++
		snapshot.Counts.Statuses[item.Status]++
		if required[item.Bucket] {
			snapshot.Counts.Required++
		} else {
			snapshot.Counts.NiceToHave++
		}
	}
	// A spec's set depends on the other files of the snapshot, so it is
	// answered once every spec is parsed, by the grouping the inventory and the
	// closure detector read too.
	// The snapshot is derived from what git tracks, so it reads no record
	// of closed specs from session scratch: ClosedChildren answers not read.
	sets := specstatus.GroupSets(population, specstatus.ClosedSpecs{})
	for index := range snapshot.Items {
		snapshot.Items[index].Set = sets.Name(snapshot.Items[index].Path)
	}
	// The standards/rfc/ corpus the Profiles column read is an input too, so a change
	// to it changes the digest even when no spec changed.
	if corpus != nil {
		corpus.digest(digest)
	}
	snapshot.InputDigest = hex.EncodeToString(digest.Sum(nil))
	slices.SortFunc(snapshot.Items, func(left, right Item) int {
		if result := cmp.Compare(priorityOrder(left.Priority), priorityOrder(right.Priority)); result != 0 {
			return result
		}
		if result := cmp.Compare(order[left.Bucket], order[right.Bucket]); result != 0 {
			return result
		}
		if result := cmp.Compare(specstatus.StatusOrder(left.Status), specstatus.StatusOrder(right.Status)); result != 0 {
			return result
		}
		return cmp.Compare(left.Name, right.Name)
	})
	return snapshot, nil
}

// A retired layout keeps its actual category names and obligations. A tree with
// both layouts reports both rather than silently relabeling old work.
func snapshotCategories(entries []treeEntry) []specpath.Category {
	current, historical := false, false
	for _, entry := range entries {
		if specpath.IsSpec(entry.path) {
			current = true
		} else {
			historical = true
		}
	}
	if !historical {
		return specpath.Categories()
	}
	categories := specpath.HistoricalCategories()
	if current {
		categories = append(categories, specpath.Categories()...)
	}
	return categories
}

// priorityOrder ranks a Priority cell by the vocabulary specstatus declares,
// and sorts a cell outside it after every ranked one.
func priorityOrder(priority string) int {
	if rank, ranked := specstatus.PriorityRank(priority); ranked {
		return rank
	}
	return len(specstatus.Priorities())
}

func itemDiagnostics(item *Item) {
	// The parse markers are checked before the vocabulary, because Parse writes
	// them in place of a Status the spec failed to declare.
	switch {
	case item.Status == specstatus.StatusUnparsed:
		item.Diagnostics = append(item.Diagnostics, "metadata table unavailable")
	case item.Status == specstatus.StatusUnknown:
		item.Diagnostics = append(item.Diagnostics, "status unavailable")
	case !specstatus.Declared(item.Status):
		item.Diagnostics = append(item.Diagnostics, "unrecognized declared status: "+item.Status)
	}
	if item.Title == "" {
		item.Diagnostics = append(item.Diagnostics, "title unavailable")
	}
	if _, err := time.Parse(time.DateOnly, item.Updated); err != nil {
		item.Diagnostics = append(item.Diagnostics, "updated date unavailable or invalid")
	}
	// The new metadata contract does not rewrite what old commits were required
	// to declare. Current-layout files keep missing or invalid values visible.
	if specpath.IsSpec(item.Path) {
		if priorityOrder(item.Priority) == 4 {
			item.Diagnostics = append(item.Diagnostics, "priority unavailable or invalid")
		}
		if strings.TrimSpace(item.ReleaseReason) == "" {
			item.Diagnostics = append(item.Diagnostics, "release reason unavailable")
		}
	}
}

func resolve(ctx context.Context, root, revision string) (string, error) {
	resolved, err := repoobjects.Resolve(ctx, root, revision)
	if err != nil {
		return "", fmt.Errorf("%w: %w", ErrRevision, err)
	}
	return resolved, nil
}

type treeEntry struct {
	path   string
	object string
}

func tree(ctx context.Context, root, revision string) ([]treeEntry, error) {
	output, err := git(ctx, root, nil, "ls-tree", "-r", "-t", "-z", "--full-tree", revision, "--", specpath.Root)
	if err != nil {
		return nil, fmt.Errorf("%w: %s: %w", ErrRead, revision, err)
	}
	entries := make([]treeEntry, 0)
	planFound := false
	for record := range bytes.SplitSeq(output, []byte{0}) {
		if len(record) == 0 {
			continue
		}
		header, name, ok := bytes.Cut(record, []byte{'\t'})
		if !ok {
			return nil, fmt.Errorf("%w: malformed tree entry at %s", ErrRead, revision)
		}
		fields := strings.Fields(string(header))
		if len(fields) != 3 {
			return nil, fmt.Errorf("%w: malformed tree header at %s", ErrRead, revision)
		}
		rel := string(name)
		if rel == specpath.Root {
			planFound = fields[1] == "tree"
		}
		bucket, recognized := specpath.HistoricalBucket(rel)
		if !recognized {
			continue
		}
		// Old proposals were not part of the historical roadmap population.
		if bucket == "to-review" {
			continue
		}
		if fields[1] != objectBlob {
			return nil, fmt.Errorf("%w: %s is not a regular spec blob", ErrRead, rel)
		}
		if fields[0] != "100644" {
			if fields[0] != "100755" {
				return nil, fmt.Errorf("%w: %s has unsupported mode %s", ErrRead, rel, fields[0])
			}
		}
		entries = append(entries, treeEntry{path: rel, object: fields[2]})
	}
	if !planFound {
		return nil, fmt.Errorf("%w: %s has no plan/ directory", ErrPlan, revision)
	}
	// Explicit path ordering also fixes the digest order independently of Git output.
	slices.SortFunc(entries, func(left, right treeEntry) int { return cmp.Compare(left.path, right.path) })
	return entries, nil
}

func readBlobs(ctx context.Context, root string, entries []treeEntry) ([][]byte, error) {
	ids := make([]string, len(entries))
	for index, entry := range entries {
		ids[index] = entry.object
	}
	blobs, err := repoobjects.Read(ctx, root, ids)
	if err != nil {
		return nil, fmt.Errorf("%w: blobs: %w", ErrRead, err)
	}
	return blobs, nil
}

func git(ctx context.Context, root string, input *strings.Reader, args ...string) ([]byte, error) {
	bounded, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	command := exec.CommandContext(bounded, "git", append([]string{"--no-replace-objects", "-C", root}, args...)...) //nolint:gosec // Internal Git subcommands use argv, not a shell; revision arguments are validated.
	if input != nil {
		command.Stdin = input
	}
	var stderr bytes.Buffer
	command.Stderr = &stderr
	output, err := command.Output()
	if err != nil {
		return nil, fmt.Errorf("git %s: %w: %s", args[0], err, strings.TrimSpace(stderr.String()))
	}
	return output, nil
}

func sourceURL(revision, rel string) string {
	return "https://github.com/ze-software/ze/blob/" + revision + "/" + escapedPath(rel)
}

func escapedPath(rel string) string {
	parts := strings.Split(rel, "/")
	for index := range parts {
		parts[index] = url.PathEscape(parts[index])
	}
	return strings.Join(parts, "/")
}
