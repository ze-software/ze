// Design: docs/architecture/core-design.md -- le's spec inventory
// Related: specset.go -- the grouping that answers each spec's Set
//
// Package specstatus reads the metadata table at the top of every spec
// specpath names and answers the inventory `./le spec status` prints: one
// record per spec, carrying its release bucket, its status, its status
// category, and whether a skeleton is past its TTL.
//
// It is the port of internal/le/spec/status/answer.go together with the two leaf
// packages that file kept beside it. Those two existed for one reason, stated in
// their own headers: the front end was a single-file `go run` script excluded
// from its own directory's package, so nothing could import it and its logic had
// to live somewhere a test could reach. A compiled package has no such problem,
// so the three are one here.
package specstatus

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
	specpath "github.com/ze-software/ze/internal/le/spec/path"
)

// Category names. The split separates committed backlog (work someone chose to
// start) from idea capture (skeleton stubs that are a title plus a template and
// may never be developed). Counting the two together inflates the apparent open
// backlog.
//
// A category is derived from a spec's STATUS. It is not the release bucket,
// which is derived from the directory the spec sits in and is declared once in
// internal/le/spec/path.
const (
	Backlog = "backlog" // committed work: design / ready / in-progress / verification
	Idea    = "idea"    // idea capture: skeleton stubs
	Other   = "other"   // blocked / deferred / done / unknown / unparsed
)

// SkeletonTTLWeeks is how long a skeleton may sit untouched before it is flagged
// for triage. Six weeks: long enough to survive a normal planning lull, short
// enough that a two-month-old stub trips it.
const SkeletonTTLWeeks = 6

// SkeletonTTLDays is the TTL expressed in days for age arithmetic.
const SkeletonTTLDays = SkeletonTTLWeeks * 7

// The statuses this package acts on. Naming them makes the three enumerations
// below -- the category, the sort key and the reporting position -- obviously
// about one vocabulary, and turns a typo in any of them into a compile error
// rather than a spec that is silently filed somewhere else.
//
// The constants are not the whole status vocabulary: Vocabulary below is, and
// it names `done`, which no enumeration here ranks. A status named nowhere here
// is still counted, still categorized and still printed: every reader below has
// a default.
//
// That default is the whole safety property, and it is what the session-start
// summary lacked until 2026-08-29: it kept a seven-name list of its own and
// counted only what the list named, so two `done` specs went unreported.
const (
	// StatusUnparsed is reported for a spec that carries no metadata table. It
	// is distinct from StatusUnknown, which means the table was read and the
	// Status row was absent from it.
	StatusUnparsed     = "unparsed"
	StatusUnknown      = "unknown"
	statusInProgress   = "in-progress"
	statusVerification = "verification"
	statusReady        = "ready"
	statusDesign       = "design"
	statusSkeleton     = "skeleton"
	statusBlocked      = "blocked"
	statusDeferred     = "deferred"
	statusDone         = "done"
)

// Vocabulary is every Status a spec may declare, as ai/rules/planning.md lists
// it. It is the one declaration: the spec validation hook
// (internal/le/hookruntime.validateSpecText) refuses a Status outside it, and the
// release roadmap flags one. The parse markers unparsed and unknown are answers
// this package gives about a spec, never a Status a spec declares.
var Vocabulary = []string{
	statusSkeleton, statusDesign, statusReady, statusInProgress, statusVerification,
	statusBlocked, statusDeferred, statusDone,
}

// Declared reports whether status is in Vocabulary.
func Declared(status string) bool { return slices.Contains(Vocabulary, status) }

// MetadataStatus reads one declared, unambiguous Status from the inventory's
// metadata table grammar. Callers MUST check the error before using the status
// to grant a lifecycle permission; missing or malformed metadata grants none.
func MetadataStatus(content string) (string, error) {
	rows, found := metaRows(content)
	if !found {
		return "", errors.New("the metadata table is missing: add a '| Field | Value |' header and one Status row")
	}
	status := ""
	count := 0
	for _, row := range rows {
		field, rest, separated := rowField(row)
		if !separated {
			continue
		}
		if field != "Status" {
			continue
		}
		count++
		value, trailing, closed := strings.Cut(rest, "|")
		if !closed {
			return "", errors.New("metadata Status row must have exactly one value cell and a closing '|'")
		}
		if strings.TrimSpace(trailing) != "" {
			return "", errors.New("metadata Status row must have exactly one value cell")
		}
		status = strings.TrimSpace(value)
	}
	if count == 0 {
		return "", errors.New("metadata table has no Status row; add one declared status")
	}
	if count != 1 {
		return "", fmt.Errorf("metadata table has %d Status rows; keep exactly one", count)
	}
	if !Declared(status) {
		return "", fmt.Errorf("the metadata Status '%s' is not a declared status; use one of: %s", status, strings.Join(Vocabulary, ", "))
	}
	return status, nil
}

// Category maps a spec status to its inventory category. A status named nowhere
// here lands in Other, which is correct for a terminal state such as `done` and
// for an unreadable spec.
func Category(status string) string {
	switch status {
	// `verification` is committed work waiting on a reviewer
	// (ai/rules/planning.md tells the implementing session to set it before it
	// commits), so it belongs with the work someone chose to start. Counting it
	// as Other filed finished-and-unreviewed work beside blocked and deferred,
	// which is where a reader looks for work nobody is carrying.
	case statusInProgress, statusVerification, statusReady, statusDesign:
		return Backlog
	case statusSkeleton:
		return Idea
	default:
		return Other
	}
}

// skeletonStale reports whether a skeleton last updated on `updated`
// (YYYY-MM-DD) is past the TTL relative to `now`. At exactly the TTL it is not
// yet stale (the flag boundary); beyond it, it is. An unparseable date is
// treated as not stale: it cannot be judged, and a false flag trains the reader
// to ignore the flag. TTL never deletes -- it promotes-or-flags; deletion stays
// a human action.
func skeletonStale(updated string, now time.Time) bool {
	t, err := time.Parse("2006-01-02", updated)
	if err != nil {
		return false
	}
	ageDays := now.Sub(t).Hours() / 24
	return ageDays > float64(SkeletonTTLDays)
}

// headerRE matches the header row of a spec's metadata table.
var headerRE = regexp.MustCompile(`^\|\s*Field\s*\|\s*Value\s*\|`)

// metaRows returns the body rows of a spec's metadata table and reports whether
// that table was found.
//
// The scan is anchored on the "| Field | Value |" header row rather than on a
// line count, because plan/templates/TEMPLATE.md opens with a six-line authoring comment
// that pushes the table past any fixed window. It stops at the first "## "
// heading and at the first line that leaves the table, so the trailing header
// rows of the Assumptions, TDD and Interop tables further down the file are
// never matched.
func metaRows(content string) ([]string, bool) {
	lines := strings.Split(content, "\n")
	first, end, found := metaSpan(lines)
	return lines[first:end], found
}

// metaSpan answers where the body rows metaRows returns sit in lines, as the
// half-open range first to end, and whether the table was found. The range is
// empty when it was not. The relocation rule (Relocated) reads it to tell a
// metadata row from a row of the same shape further down the file.
func metaSpan(lines []string) (first, end int, found bool) {
	for index, line := range lines {
		if strings.HasPrefix(line, "## ") {
			break
		}
		if !found {
			if headerRE.MatchString(line) {
				found = true
				first, end = index+1, index+1
			}
			continue
		}
		if !strings.HasPrefix(strings.TrimSpace(line), "|") {
			break
		}
		end = index + 1
	}
	return first, end, found
}

// rowField answers the field a metadata row names, the text after its first
// cell, and whether the row separates the two with a `|`.
func rowField(row string) (field, rest string, separated bool) {
	field, rest, separated = strings.Cut(strings.TrimPrefix(strings.TrimSpace(row), "|"), "|")
	return strings.TrimSpace(field), rest, separated
}

// metaField returns the value of one metadata field from the rows metaRows
// returned. The rows look like "| Status | design |". It returns "" when no row
// names the field.
//
// The pattern is built for each call, which is the shape the script this ports
// had and which is preserved: four fields over 228 specs is about 900 compiles
// for a whole run, against one git process per spec beside it. The git calls are
// three orders of magnitude more expensive, so caching the four patterns would
// buy nothing a reader could measure and would cost a second place for the field
// names to live.
func metaField(rows []string, field string) string {
	var tb textbuf.Buffer
	pattern := regexp.MustCompile(tb.Str(`^\|\s*`).Str(regexp.QuoteMeta(field)).Str(`\s*\|\s*([^|]*?)\s*\|`).String())
	for _, line := range rows {
		if m := pattern.FindStringSubmatch(line); m != nil {
			return strings.TrimSpace(m[1])
		}
	}
	return ""
}

// StatusOrder returns the shared inventory sort key. Unrecognized states sort last.
func StatusOrder(status string) int {
	switch status {
	case StatusUnparsed:
		// Sorted first: a spec the inventory cannot read is the one row a
		// reader must act on, and burying it reads as "nothing to see".
		return 0
	case statusInProgress:
		return 1
	case statusVerification:
		// Committed work waiting on a reviewer, so it sorts beside in-progress
		// rather than beside blocked. ai/rules/planning.md tells the
		// implementing session to set this status before it commits.
		return 2
	case statusReady:
		return 3
	case statusDesign:
		return 4
	case statusSkeleton:
		return 5
	case statusBlocked:
		return 6
	case statusDeferred:
		return 7
	}
	return 9
}

// gitDate returns git's last-modified date for a file (YYYY-MM-DD), falling
// back to "unknown" if git is unavailable or the file is untracked.
//
// "unknown" is an ANSWER rather than a swallowed error: the inventory reports on
// a tree whose specs are routinely untracked, so a spec git has never seen is
// the common case and not a failure to read anything.
func gitDate(ctx context.Context, root, rel string) string {
	//nolint:gosec // fixed binary; rel is a path the plan/ glob produced
	cmd := exec.CommandContext(ctx, "git", "log", "-1", "--format=%as", "--", rel)
	cmd.Dir = root
	out, err := cmd.Output()
	if err != nil {
		return StatusUnknown
	}
	s := strings.TrimSpace(string(out))
	if s == "" {
		return StatusUnknown
	}
	return s
}

// loadSpec reads metadata from a single spec file. rel is the path relative to
// root, which is what git is asked about and what an unreadable-spec warning
// names, so the warning reads the same however the caller reached the tree.
func loadSpec(ctx context.Context, root, rel string, warn func(string)) (Spec, error) {
	//nolint:gosec // the path comes from the plan/ glob under the repository root
	data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
	if err != nil {
		return Spec{}, err
	}
	s, err := Parse(data, rel, warn)
	if err != nil {
		return Spec{}, err
	}
	s.GitModified = gitDate(ctx, root, rel)
	if s.Updated == "" {
		s.Updated = s.GitModified
	}
	return s, nil
}

// Parse reads metadata from source bytes without consulting the filesystem or clock.
// Missing dates remain empty so historical callers cannot invent current dates.
// Set is left empty: which set a spec belongs to depends on the other files of
// its population, so the caller answers it through GroupSets, as Collect does.
func Parse(data []byte, rel string, warn func(string)) (Spec, error) {
	bucket, placed := specpath.Bucket(rel)
	if !placed {
		return Spec{}, fmt.Errorf("%s is not a spec in any current category", rel)
	}
	return parseMetadata(data, rel, bucket, warn), nil
}

// ParseHistorical reads a committed spec without reclassifying its old directory.
// Current filesystem callers MUST use Parse.
func ParseHistorical(data []byte, rel string, warn func(string)) (Spec, error) {
	bucket, placed := specpath.HistoricalBucket(rel)
	if !placed {
		return Spec{}, fmt.Errorf("%s is not a spec in any historical category", rel)
	}
	return parseMetadata(data, rel, bucket, warn), nil
}

func parseMetadata(data []byte, rel, bucket string, warn func(string)) Spec {
	content := string(data)
	base := path.Base(rel)
	rows, found := metaRows(content)
	s := Spec{
		Name:          specpath.Stem(base),
		Path:          rel,
		Bucket:        bucket,
		Priority:      metaField(rows, "Priority"),
		ReleaseReason: metaField(rows, "Release reason"),
		Subsystem:     metaField(rows, FieldSubsystem),
		Status:        metaField(rows, "Status"),
		Depends:       metaField(rows, "Depends"),
		Phase:         metaField(rows, "Phase"),
		Updated:       metaField(rows, "Updated"),
		RFCGaps:       rfcGaps(metaField(rows, "RFC gaps"), rel, warn),
	}
	for line := range strings.SplitSeq(content, "\n") {
		if strings.HasPrefix(line, "## ") {
			break
		}
		if title, ok := strings.CutPrefix(line, "# Spec:"); ok {
			s.Title = strings.TrimSpace(title)
			break
		}
	}
	// Fail closed: a spec with no metadata table at all is an authoring error,
	// not a spec whose Status row is merely absent. Reporting both as "unknown"
	// dresses a zero-information answer as data, so the two are kept distinct
	// and the unreadable one names itself.
	if !found {
		if warn != nil {
			var tb textbuf.Buffer
			warn(tb.Str("spec-status: ").Str(rel).Str(" has no '| Field | Value |' metadata table").String())
		}
		s.Status = StatusUnparsed
	}
	if s.Status == "" {
		s.Status = StatusUnknown
	}
	if s.Depends == "" {
		s.Depends = "-"
	}
	if s.Phase == "" {
		s.Phase = "-"
	}
	return s
}

// rfcGaps splits an `RFC gaps` cell into its items. `-` and an empty cell
// declare none and answer an empty list, which JSON renders as [] rather than
// null, as the roadmap's diagnostics do. An empty item between commas, or an item
// written twice, is an authoring error: it is reported through warn and left
// out, so the list never carries a blank or a repeat. Whether each item names
// a requirement or a stem the corpus holds is not judged here, because this
// parser reads one spec and never the RFC corpus: ResolveRFCGaps judges it
// over the index a caller read from the corpus.
func rfcGaps(cell, rel string, warn func(string)) []string {
	items := make([]string, 0)
	if cell == "" {
		return items
	}
	if cell == "-" {
		return items
	}
	for item := range strings.SplitSeq(cell, ",") {
		item = strings.TrimSpace(item)
		if item == "" {
			rfcGapsWarn(warn, rel, "holds an empty item between commas", "remove the extra comma")
			continue
		}
		if slices.Contains(items, item) {
			rfcGapsWarn(warn, rel, "names "+item+" twice", "keep one "+item)
			continue
		}
		items = append(items, item)
	}
	return items
}

// RFCGaps reads only the `RFC gaps` cell of a spec's metadata table, with the
// same split and the same warnings as Parse. The spec validation hook reads a
// spec through it before the file is placed in any category.
func RFCGaps(data []byte, rel string, warn func(string)) []string {
	rows, _ := metaRows(string(data))
	return rfcGaps(metaField(rows, "RFC gaps"), rel, warn)
}

// ResolveRFCGaps answers the summary stem each `RFC gaps` item names, and the
// items that name nothing in the corpus. An item is a stem when summaryStems
// holds it, else a requirement id when requirementStems maps it to its
// summary. The id's shape never answers: `SFLOW-V5-x-1` belongs to
// `sflow-v5`, so the lookup is the corpus's own index (rfc.RequirementStems).
// stems is sorted and holds each stem once; unknown keeps the cell's order.
func ResolveRFCGaps(gaps []string, requirementStems map[string]string, summaryStems map[string]bool) (stems, unknown []string) {
	stems = make([]string, 0, len(gaps))
	for _, item := range gaps {
		stem := item
		if !summaryStems[item] {
			owner, listed := requirementStems[item]
			if !listed {
				unknown = append(unknown, item)
				continue
			}
			stem = owner
		}
		if !slices.Contains(stems, stem) {
			stems = append(stems, stem)
		}
	}
	slices.Sort(stems)
	return stems, unknown
}

// UnknownRFCGap is the message for an `RFC gaps` item the corpus does not
// hold: the hook refuses the spec with it and the roadmap shows it as a
// diagnostic, so both surfaces say the same thing.
func UnknownRFCGap(rel, item string) string {
	var tb textbuf.Buffer
	return tb.Str(rel).Str(": the RFC gaps cell names ").Str(item).
		Str(", which is neither a requirement id listed in an standards/rfc/short/ summary nor a summary stem, ").
		Str("so no release profile can be found for it. Write the id exactly as the summary's checklist ").
		Str("does (`grep -rn '\\[").Str(item).Str("\\]' standards/rfc/short/` finds a listed one), or the stem ").
		Str("(`ls standards/rfc/short/` lists them), or remove it from the | RFC gaps | row").String()
}

// rfcGapsWarn reports one `RFC gaps` authoring error, naming the spec, the
// problem and the edit that fixes it.
func rfcGapsWarn(warn func(string), rel, problem, fix string) {
	if warn == nil {
		return
	}
	var tb textbuf.Buffer
	warn(tb.Str("spec-status: ").Str(rel).Str(": the RFC gaps cell ").Str(problem).
		Str("; ").Str(fix).Str(" in its | RFC gaps | row").String())
}

// StatusPhrases answers the population's per-status breakdown as
// "<count> <status>" phrases, in the print order the `./le spec status` summary
// line uses, WITHOUT consulting git.
//
// It exists beside Collect because the session-start hook prints this same
// breakdown and must stay fast. Collect calls gitDate for every spec, which is
// one git process per spec, and the hook needs no date at all.
//
// The hook previously kept its own seven-name status list and its own scan, so
// it dropped `done` silently: on 2026-08-29 it summarized 231 specs over counts
// summing to 229, the two missing ones being done-but-never-closed. That is the
// same under-report summaryOrder's comment records for 2026-08-22, in a second
// copy that the first fix did not reach.
func StatusPhrases(root string) ([]string, error) {
	specs, err := specpath.All(root)
	if err != nil {
		return nil, err
	}

	counts := map[string]int{}
	for _, rel := range specs {
		data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel))) //nolint:gosec // a spec path specpath matched under the repository root
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", rel, err)
		}
		rows, found := metaRows(string(data))
		status := metaField(rows, "Status")
		switch {
		case !found:
			// Same fail-closed split loadSpec makes: no table at all is an
			// authoring error, an absent Status row inside one is not.
			status = StatusUnparsed
		case status == "":
			status = StatusUnknown
		}
		counts[status]++
	}

	return statusPhrases(counts), nil
}

// Collect reads every spec in every release bucket and answers the inventory,
// sorted by status order and then by updated date descending.
//
// specpath declares the current categories, including proposals. Collect refuses
// obsolete placements and a tree with no plan/ directory through specpath.All.
//
// now is a parameter because the skeleton TTL is the one judgement here that
// reads a clock, and a caller that cannot fix the clock cannot test the flag.
func Collect(ctx context.Context, root string, now time.Time, warn func(string)) (Inventory, error) {
	if warn == nil {
		warn = func(string) {}
	}
	paths, err := specpath.All(root)
	if err != nil {
		return nil, err
	}

	specs := make(Inventory, 0, len(paths))
	for _, rel := range paths {
		s, err := loadSpec(ctx, root, rel, warn)
		if err != nil {
			return nil, fmt.Errorf("load %s: %w", rel, err)
		}
		specs = append(specs, s)
	}

	// A spec's set is a fact about the population, never about one file, so it
	// is answered once every spec is read.
	// The record of closed specs is not read here, so no set carries its
	// closed children: ClosedChildren answers not read for each.
	sets := GroupSets(specs, ClosedSpecs{})
	for i := range specs {
		specs[i].Set = sets.Name(specs[i].Path)
		specs[i].Category = Category(specs[i].Status)
		specs[i].Stale = specs[i].Category == Idea && skeletonStale(specs[i].Updated, now)
	}
	sort.SliceStable(specs, func(i, j int) bool {
		oi, oj := StatusOrder(specs[i].Status), StatusOrder(specs[j].Status)
		if oi != oj {
			return oi < oj
		}
		// Updated date descending.
		return specs[i].Updated > specs[j].Updated
	})
	return specs, nil
}
