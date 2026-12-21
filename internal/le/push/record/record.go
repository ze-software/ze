// Design: docs/contributing/committing.md -- the push check record and the push-check= line
//
// Package pushrecord holds the record `./le push check` leaves of its last
// verdict, and the one line `./le commit push` prints from it. It is a package
// of its own so the commit tooling reads the record without linking the stage
// runner that writes it.
package pushrecord

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/le/derived"
)

// Path is where the record lives, relative to the checkout root. It sits
// beside the verify records, under the tmp/ every session shares, because the
// session that checks and the session that pushes are often two.
const Path = "tmp/ze-push-check.status"

// Command is the line that runs the push check, which every answer here that
// asks for a run names.
const Command = "./le push check"

// ErrMalformed says the file at Path holds no record this package wrote.
var ErrMalformed = errors.New("the push check record is malformed")

// Verdict is what a recorded push check found.
type Verdict uint8

const (
	// VerdictUnspecified is no verdict; no record carries it.
	VerdictUnspecified Verdict = iota
	// VerdictClean says every stage passed.
	VerdictClean
	// VerdictRed says at least one stage was red.
	VerdictRed
)

// The spellings of a verdict in the record.
const (
	spellClean = "clean"
	spellRed   = "red"
)

// The keys of the record, one per line, in this order.
const (
	keyCommit  = "commit"
	keyTree    = "working-tree"
	keyVerdict = "verdict"
	keyStages  = "stages"
	keyReds    = "red-stages"
	keyNotRun  = "not-run-stages"
	keyAt      = "timestamp"
)

// The spellings of the working tree's state in the record.
const (
	treeClean       = "clean"
	treeUncommitted = "uncommitted-changes"
)

// shortLength is how much of a commit the push-check= line prints.
const shortLength = 12

// Record is one push check's verdict, about the commit it judged and whether
// the working tree held uncommitted changes then. Its zero value is no record:
// only New and Read answer one.
type Record struct {
	commit  string
	clean   bool
	verdict Verdict
	stages  int
	reds    int
	notRun  int
	at      time.Time
}

// New answers a record, or why its values cannot be one: a commit that is not a
// full hexadecimal object name, no stage, a clean verdict with a red stage, or
// a red verdict with none.
func New(commit string, clean bool, verdict Verdict, stages, reds, notRun int, at time.Time) (Record, error) {
	record := Record{commit: commit, clean: clean, verdict: verdict, stages: stages, reds: reds, notRun: notRun, at: at.UTC()}
	if err := record.valid(); err != nil {
		return Record{}, err
	}
	return record, nil
}

// Commit is the commit the check judged.
func (r Record) Commit() string { return r.commit }

// Clean says the working tree held no uncommitted change while the check ran.
func (r Record) Clean() bool { return r.clean }

// Verdict is what the check found.
func (r Record) Verdict() Verdict { return r.verdict }

// Reds is how many stages were red.
func (r Record) Reds() int { return r.reds }

func (r Record) valid() error {
	if !objectName(r.commit) {
		return fmt.Errorf("%w: commit %q is not a full object name", ErrMalformed, r.commit)
	}
	if r.stages <= 0 {
		return fmt.Errorf("%w: it records no stage", ErrMalformed)
	}
	if r.reds < 0 {
		return fmt.Errorf("%w: it records %d red stages", ErrMalformed, r.reds)
	}
	if r.notRun < 0 {
		return fmt.Errorf("%w: it records %d stages that could not run", ErrMalformed, r.notRun)
	}
	if r.reds+r.notRun > r.stages {
		return fmt.Errorf("%w: it records more red and unrun stages than stages", ErrMalformed)
	}
	switch r.verdict {
	case VerdictClean:
		if r.reds != 0 {
			return fmt.Errorf("%w: a clean verdict with %d red stages", ErrMalformed, r.reds)
		}
		if r.notRun != 0 {
			return fmt.Errorf("%w: a clean verdict with %d stages that could not run", ErrMalformed, r.notRun)
		}
	case VerdictRed:
		if r.reds == 0 {
			return fmt.Errorf("%w: a red verdict with no red stage", ErrMalformed)
		}
	case VerdictUnspecified:
		return fmt.Errorf("%w: it records no verdict", ErrMalformed)
	}
	return nil
}

// objectName reports whether value is a full SHA-1 or SHA-256 object name.
func objectName(value string) bool {
	if len(value) != 40 && len(value) != 64 {
		return false
	}
	for index := range len(value) {
		c := value[index]
		if c >= '0' && c <= '9' {
			continue
		}
		if c >= 'a' && c <= 'f' {
			continue
		}
		return false
	}
	return true
}

// Text is the record as it is written: one key=value line per field.
func (r Record) Text() string {
	var text textbuf.Buffer
	tree := treeUncommitted
	if r.clean {
		tree = treeClean
	}
	verdict := spellRed
	if r.verdict == VerdictClean {
		verdict = spellClean
	}
	text.Str(keyCommit).Byte('=').Str(r.commit).Byte('\n').
		Str(keyTree).Byte('=').Str(tree).Byte('\n').
		Str(keyVerdict).Byte('=').Str(verdict).Byte('\n').
		Str(keyStages).Byte('=').Int(int64(r.stages)).Byte('\n').
		Str(keyReds).Byte('=').Int(int64(r.reds)).Byte('\n').
		Str(keyNotRun).Byte('=').Int(int64(r.notRun)).Byte('\n').
		Str(keyAt).Byte('=').Str(r.at.Format(time.RFC3339)).Byte('\n')
	return text.String()
}

// Write publishes the record at root by one rename, so a session reading it
// meets the previous record or this one whole.
func Write(root string, record Record) error {
	if err := record.valid(); err != nil {
		return err
	}
	path := filepath.Join(root, filepath.FromSlash(Path))
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return fmt.Errorf("write the push check record: %w", err)
	}
	if err := derived.WriteAtomic(path, []byte(record.Text())); err != nil {
		return fmt.Errorf("write the push check record: %w", err)
	}
	return nil
}

// Read answers the record at root. An absent record is an error wrapping
// os.ErrNotExist, the state of a checkout no push check ran in; a file that
// holds no record is one wrapping ErrMalformed. A caller MUST NOT read either
// as a verdict.
func Read(root string) (Record, error) {
	content, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(Path))) //nolint:gosec // a fixed path under the checkout root
	if err != nil {
		return Record{}, err
	}
	return Parse(string(content))
}

// Parse reads a record's text. Every key appears exactly once and no other
// line does, so a file another writer truncated or extended is refused.
func Parse(content string) (Record, error) {
	values := map[string]string{}
	for line := range strings.SplitSeq(strings.TrimRight(content, "\n"), "\n") {
		key, value, found := strings.Cut(line, "=")
		if !found {
			return Record{}, fmt.Errorf("%w: line %q holds no key=value", ErrMalformed, line)
		}
		if _, seen := values[key]; seen {
			return Record{}, fmt.Errorf("%w: key %q appears twice", ErrMalformed, key)
		}
		values[key] = value
	}
	keys := []string{keyCommit, keyTree, keyVerdict, keyStages, keyReds, keyNotRun, keyAt}
	if len(values) != len(keys) {
		return Record{}, fmt.Errorf("%w: it holds %d keys, want %d", ErrMalformed, len(values), len(keys))
	}
	var record Record
	record.commit = values[keyCommit]
	switch values[keyTree] {
	case treeClean:
		record.clean = true
	case treeUncommitted:
		record.clean = false
	default:
		return Record{}, fmt.Errorf("%w: %s=%q", ErrMalformed, keyTree, values[keyTree])
	}
	switch values[keyVerdict] {
	case spellClean:
		record.verdict = VerdictClean
	case spellRed:
		record.verdict = VerdictRed
	default:
		return Record{}, fmt.Errorf("%w: %s=%q", ErrMalformed, keyVerdict, values[keyVerdict])
	}
	counts := []struct {
		key  string
		into *int
	}{{keyStages, &record.stages}, {keyReds, &record.reds}, {keyNotRun, &record.notRun}}
	for _, count := range counts {
		number, err := strconv.Atoi(values[count.key])
		if err != nil {
			return Record{}, fmt.Errorf("%w: %s=%q is not a number", ErrMalformed, count.key, values[count.key])
		}
		*count.into = number
	}
	at, err := time.Parse(time.RFC3339, values[keyAt])
	if err != nil {
		return Record{}, fmt.Errorf("%w: %s=%q is not a time", ErrMalformed, keyAt, values[keyAt])
	}
	record.at = at
	if err := record.valid(); err != nil {
		return Record{}, err
	}
	return record, nil
}

// Line answers the value of the push-check= line `./le commit push` prints for
// a push of target: CLEAN or RED when the record judged target, NOT RUN when it
// judged another commit, is absent or cannot be read. It refuses nothing; it
// tells the reader what the last check found before CI does.
func Line(root, target string) string {
	record, err := Read(root)
	if err != nil {
		return lineWithoutRecord(target, err)
	}
	return lineOf(record, target)
}

// lineWithoutRecord is the line when no record can be read.
func lineWithoutRecord(target string, err error) string {
	var text textbuf.Buffer
	text.Str("NOT RUN on ").Str(short(target))
	if errors.Is(err, os.ErrNotExist) {
		text.Str(" (no push check is recorded in this checkout)")
	} else {
		text.Str(" (the record ").Str(Path).Str(" could not be read: ").Str(oneLine(err.Error())).Byte(')')
	}
	return text.Str("; run: ").Str(Command).String()
}

// lineOf is the line for a record that was read.
func lineOf(record Record, target string) string {
	var text textbuf.Buffer
	if record.commit != target {
		return text.Str("NOT RUN on ").Str(short(target)).Str(" (last run on ").Str(short(record.commit)).
			Str("); run: ").Str(Command).String()
	}
	note := ""
	if !record.clean {
		note = ", working tree had uncommitted changes"
	}
	if record.verdict == VerdictClean {
		text.Str("CLEAN at ").Str(short(record.commit))
		if note != "" {
			text.Str(" (").Str(note[2:]).Byte(')')
		}
		return text.String()
	}
	return text.Str("RED at ").Str(short(record.commit)).Str(" (").Int(int64(record.reds)).Str(" stage(s)").
		Str(note).Str("); fix each red, then run: ").Str(Command).String()
}

// short answers the leading shortLength characters of a commit.
func short(commit string) string {
	if len(commit) > shortLength {
		return commit[:shortLength]
	}
	return commit
}

// oneLine keeps a message on the line it is printed in.
func oneLine(message string) string {
	return strings.Join(strings.Fields(message), " ")
}
