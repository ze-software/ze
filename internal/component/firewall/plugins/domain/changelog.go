// Design: docs/architecture/firewall/firewall-domain-group.md -- DNS change log
//
// The log answers one operator question: what did this name point at last
// week, and when did it move. That is a question about a name's history, so
// only an actual CHANGE is recorded. A refresh that confirmed the same
// addresses appends nothing here (AC-2), which is what keeps a name refreshed every
// 60 seconds from filling the disk with a record of nothing happening.
//
// It is JSON-lines in a separate file, so changing the record count never
// rewrites the daemon's state store. Each update publishes one complete log.
//
// It is NOT the operator audit log (internal/core/audit,
// <config>.audit.jsonl). That log records operator ACTIONS and is bounded by
// how often a person acts; a name whose addresses rotate is neither, and
// sharing the file would evict commit history to record DNS churn.

package domain

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/core/paths"
)

const (
	// changeLogMaxEntries is how many records the log keeps. Past it the oldest
	// are dropped, because the recent history is what an operator asks about
	// and an unbounded log on an appliance fills a partition the rest of Ze
	// needs (R-3).
	changeLogMaxEntries = 10000
	// changeLogFileName sits beside the operator audit log that openAuditLog
	// (cmd/ze/hub/audit.go) writes as <config-dir>/<name>.audit.jsonl, and is
	// deliberately a different file. See the package comment above.
	changeLogFileName = "firewall-domain-group.dns.jsonl"
)

// changeRecord is one line of the log: what a name resolved to before, what it
// resolves to now, and when it moved.
//
// Old and New are both written even when one is empty, so a reader never has
// to infer a direction from an absent field: an empty New with a non-empty Old
// is a name that went away, and the reverse is one that arrived.
type changeRecord struct {
	Time   time.Time `json:"time"`
	Group  string    `json:"group"`
	Name   string    `json:"name"`
	Family string    `json:"family"`
	Status string    `json:"status"`
	Old    []string  `json:"old"`
	New    []string  `json:"new"`
}

// changeLog publishes a bounded JSON-lines file.
// Safe for concurrent use.
type changeLog struct {
	path string

	mu           sync.Mutex
	entries      int
	issues       unsavedIssues
	issueState   changeLogIssueState
	appendFailed bool
}

// newChangeLog builds a log over path. It performs no I/O; open counts what is
// already there so the bound is enforced across a restart.
func newChangeLog(path string) *changeLog {
	return &changeLog{path: path}
}

// open counts the records already on disk, so the entry bound is enforced over
// the file's whole life rather than over this process's share of it. A missing
// file is not an error: the first record creates it.
func (l *changeLog) open() (result error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	defer func() {
		if result != nil {
			l.reportAccessLocked("read", result)
			return
		}
		if !l.appendFailed {
			l.reportAccessLocked("read", nil)
		}
	}()
	if l.path == "" {
		return errors.New("firewall domain-group: no config directory, the change log cannot be written")
	}

	f, err := os.Open(l.path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			l.entries = 0
			return nil
		}
		return fmt.Errorf("firewall domain-group: open change log: %w", err)
	}
	defer f.Close() //nolint:errcheck // read-only handle, nothing to flush

	count := 0
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 0, 64*1024), maxChangeLogLineBytes)
	for scanner.Scan() {
		if len(scanner.Bytes()) == 0 {
			continue
		}
		count++
	}
	if err := scanner.Err(); err != nil {
		return fmt.Errorf("firewall domain-group: read change log: %w", err)
	}

	l.entries = count
	return nil
}

// maxChangeLogLineBytes bounds one line. A record holds at most 64 addresses
// per family plus its fields, so 64 KiB is far above any line Ze writes; the
// bound exists so a corrupted file cannot make the scanner allocate without
// limit.
const maxChangeLogLineBytes = 64 * 1024

// append publishes one record and evicts the oldest when the file is full.
func (l *changeLog) append(record changeRecord) (result error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	defer func() {
		l.appendFailed = result != nil
		l.reportAccessLocked("write", result)
	}()

	if l.path == "" {
		return errors.New("firewall domain-group: no config directory, the change log cannot be written")
	}
	if record.Old == nil {
		record.Old = []string{}
	}
	if record.New == nil {
		record.New = []string{}
	}
	line, err := json.Marshal(&record)
	if err != nil {
		return fmt.Errorf("firewall domain-group: encode change record: %w", err)
	}

	if l.entries >= changeLogMaxEntries {
		return l.replaceLocked(changeLogMaxEntries-1, line)
	}
	return l.replaceLocked(-1, line)
}

// evictOldestLocked makes room for one more record. The caller MUST hold l.mu.
func (l *changeLog) evictOldestLocked() error {
	return l.keepNewest(changeLogMaxEntries - 1)
}

// keepNewest rewrites the file keeping at most the last `keep` records. The
// caller MUST hold l.mu.
//
// It goes through a temp file and a rename so a crash mid-rewrite leaves the
// previous log whole rather than a truncated one: the log exists to be read
// after something went wrong, so losing it to the same event defeats it.
//
// The entry count is recomputed from what was written, never carried forward.
// A count that drifted from the file would let the log grow past its bound,
// which is the one thing the bound exists to stop.
func (l *changeLog) keepNewest(keep int) error {
	return l.replaceLocked(keep, nil)
}

// replaceLocked writes a complete log to a private same-directory file.
// keep < 0 streams the whole preceding file. A nonnegative keep limits the
// predecessor to its newest entries. The caller holds l.mu.
func (l *changeLog) replaceLocked(keep int, line []byte) error {
	parent, err := os.Open(filepath.Dir(l.path))
	if err != nil {
		return fmt.Errorf("firewall domain-group: open change log directory: %w", err)
	}
	defer parent.Close() //nolint:errcheck // the directory sync is checked below

	tmp, err := os.CreateTemp(parent.Name(), ".firewall-domain-log-*")
	if err != nil {
		return fmt.Errorf("firewall domain-group: create private change log: %w", err)
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	defer func() { _ = tmp.Close() }()

	writer := bufio.NewWriter(tmp)
	count, err := l.writePrior(writer, keep)
	if err != nil {
		return err
	}
	if line != nil {
		if _, err := writer.Write(line); err != nil {
			return fmt.Errorf("firewall domain-group: write change record: %w", err)
		}
		if err := writer.WriteByte('\n'); err != nil {
			return fmt.Errorf("firewall domain-group: terminate change record: %w", err)
		}
		count++
	}
	if err := writer.Flush(); err != nil {
		return fmt.Errorf("firewall domain-group: flush change log: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		return fmt.Errorf("firewall domain-group: sync change log: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("firewall domain-group: close private change log: %w", err)
	}
	if err := os.Rename(tmp.Name(), l.path); err != nil {
		return fmt.Errorf("firewall domain-group: replace change log: %w", err)
	}
	// The installation is already visible even if the directory sync fails.
	l.entries = count
	if err := parent.Sync(); err != nil {
		return fmt.Errorf("firewall domain-group: sync change log directory: %w", err)
	}
	return nil
}

func (l *changeLog) writePrior(dst *bufio.Writer, keep int) (int, error) {
	prior, err := os.Open(l.path) //nolint:gosec // the path is built from the daemon's config directory
	if errors.Is(err, os.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("firewall domain-group: read change log: %w", err)
	}
	defer prior.Close() //nolint:errcheck // read-only predecessor
	if keep < 0 {
		count, err := copyChangeLog(dst, prior)
		if err != nil {
			return 0, fmt.Errorf("firewall domain-group: copy change log: %w", err)
		}
		return count, nil
	}
	var lines []string
	scanner := bufio.NewScanner(prior)
	scanner.Buffer(make([]byte, 0, 64*1024), maxChangeLogLineBytes)
	for scanner.Scan() {
		if len(scanner.Bytes()) != 0 {
			lines = append(lines, scanner.Text())
		}
	}
	if err := scanner.Err(); err != nil {
		return 0, fmt.Errorf("firewall domain-group: read change log: %w", err)
	}
	lines = lines[max(len(lines)-keep, 0):]
	for _, line := range lines {
		if _, err := dst.WriteString(line); err != nil {
			return 0, fmt.Errorf("firewall domain-group: trim change log: %w", err)
		}
		if err := dst.WriteByte('\n'); err != nil {
			return 0, fmt.Errorf("firewall domain-group: trim change log: %w", err)
		}
	}
	return len(lines), nil
}

func copyChangeLog(dst *bufio.Writer, source *os.File) (int, error) {
	var buf [32 * 1024]byte
	count := 0
	lineHasBytes := false
	wroteAny := false
	lastByte := byte('\n')
	for {
		n, readErr := source.Read(buf[:])
		if n > 0 {
			wroteAny = true
			chunk := buf[:n]
			if _, err := dst.Write(chunk); err != nil {
				return 0, err
			}
			for _, b := range chunk {
				if b == '\n' {
					if lineHasBytes {
						count++
						lineHasBytes = false
					}
				} else {
					lineHasBytes = true
				}
			}
			lastByte = chunk[n-1]
		}
		if errors.Is(readErr, io.EOF) {
			break
		}
		if readErr != nil {
			return 0, readErr
		}
	}
	if lineHasBytes {
		count++
	}
	if wroteAny && lastByte != '\n' {
		// Keep an interrupted final record of the old implementation on its own
		// line so the next complete record can still be decoded.
		if err := dst.WriteByte('\n'); err != nil {
			return 0, err
		}
	}
	return count, nil
}

// records reads the log back, newest last. limit caps how many are returned,
// counting from the end, so a caller asking for the recent history does not
// load the whole file.
func (l *changeLog) records(limit int) ([]changeRecord, error) {
	if l.path == "" {
		return nil, nil
	}
	f, err := os.Open(l.path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("firewall domain-group: read change log: %w", err)
	}
	defer f.Close() //nolint:errcheck // read-only handle, nothing to flush

	var out []changeRecord
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 0, 64*1024), maxChangeLogLineBytes)
	for scanner.Scan() {
		if len(scanner.Bytes()) == 0 {
			continue
		}
		var record changeRecord
		if json.Unmarshal(scanner.Bytes(), &record) != nil {
			continue // a truncated tail from an interrupted write is skipped, not fatal
		}
		out = append(out, record)
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("firewall domain-group: read change log: %w", err)
	}
	if limit > 0 && len(out) > limit {
		out = out[len(out)-limit:]
	}
	return out, nil
}

// changeLogPath is where the log lives: beside the operator audit log, in the
// config directory, and not inside the zefs store.
func changeLogPath() string {
	configDir := paths.DefaultConfigDir()
	if configDir == "" {
		return ""
	}
	return filepath.Join(configDir, changeLogFileName)
}
