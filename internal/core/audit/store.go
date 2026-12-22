// Design: docs/architecture/core-design.md -- audit log persistence
// Related: audit.go -- core types and record append
// Related: refused.go -- the second file, for refused logins
// Related: move.go -- the refused logins an older Ze kept in the first file
// Related: damaged.go -- a file of refused logins that does not parse

package audit

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	// auditFileMode lets the user Ze runs as read the log, and no other.
	auditFileMode = 0o600
	// spacedRetryInterval is the least time between two retries of
	// recordFile.retrySpaced.
	spacedRetryInterval = time.Minute
)

// syncFile waits until a file or a directory is on the disk. A test replaces it
// to see what is synced, or to make a sync fail.
var syncFile = (*os.File).Sync

// recordFile is one bounded run of entries and the JSON-lines file that mirrors
// it. NOT safe for concurrent use: Log.mu guards it.
type recordFile struct {
	path       string // empty for an in-memory log
	maxEntries int
	entries    []Entry

	// unmoved is the refused logins this file still holds for the other file,
	// written before entries and as an older Ze wrote them (move.go).
	unmoved []Entry
	// flush makes each write reach the disk before it returns. The file of
	// changes always has it. The refused logins have it only while some move
	// between the two files (move.go), so a flood of them never waits for the
	// disk.
	flush bool
	// damage is why the file on disk could not be read whole, or nil. Such a
	// file gets a second name before it is replaced (damaged.go).
	damage error

	// failure is the outcome of the most recent failed write, cleared by a
	// write that lands (write_outcome.go).
	failure WriteFailure
	// retriedAt is when retrySpaced last failed, or zero when it may run at
	// once.
	retriedAt time.Time
}

// Open loads or creates a JSON-lines backed audit log. Refused logins live in
// a second file beside it (refusedLoginsPath).
//
// Open fails when the file of changes cannot be read, or cannot be cut to
// maxEntries. It never fails for the refused logins or for their move out of
// an older file: what could not be written stands as the log's WriteFailure,
// and each later record that is kept tries it again.
func Open(path string, maxEntries int) (*Log, error) {
	if err := validateMaxEntries(maxEntries); err != nil {
		return nil, err
	}
	log := newLog(path, maxEntries)
	if path == "" {
		return log, nil
	}
	if err := log.changes.load(); err != nil {
		return nil, err
	}
	log.refused.file.damage = log.refused.file.load()

	// The bounds are applied after the split, so a refused login the old file
	// held never costs a change its place.
	log.splitUnmoved()
	changesTrimmed := log.changes.cut()
	refusedBehind := log.refused.cut()
	if log.refused.file.damage != nil {
		refusedBehind = true
	}
	if len(log.changes.unmoved) > 0 {
		refusedBehind = true
	}
	if refusedBehind {
		log.refused.write(&moveEntry) //nolint:errcheck // kept as the file's WriteFailure
	}
	released := log.releaseUnmoved()
	if changesTrimmed {
		if err := log.changes.persist(); err != nil {
			return nil, err
		}
	} else if released {
		log.changes.write(&moveEntry) //nolint:errcheck // kept as the file's WriteFailure
	}
	log.endMove()
	return log, nil
}

// load reads the file's entries. A file that does not exist yet holds none. The
// error names the first line that does not parse, and every line that does is
// held all the same. The caller applies the bound (cut).
func (f *recordFile) load() error {
	data, err := os.ReadFile(f.path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("read audit log: %w", err)
	}
	var firstErr error
	for line := range bytes.Lines(data) {
		if len(bytes.TrimSpace(line)) == 0 {
			continue
		}
		var entry Entry
		if unmarshalErr := json.Unmarshal(line, &entry); unmarshalErr != nil {
			if firstErr == nil {
				firstErr = fmt.Errorf("read audit log entry in %s: %w", f.path, unmarshalErr)
			}
			continue
		}
		entry.Timestamp = entry.Timestamp.UTC()
		f.entries = append(f.entries, entry)
	}
	return firstErr
}

// cut drops the oldest entries past the bound and reports whether there were
// any.
func (f *recordFile) cut() bool {
	if len(f.entries) <= f.maxEntries {
		return false
	}
	f.entries = append([]Entry(nil), f.entries[len(f.entries)-f.maxEntries:]...)
	return true
}

// add appends entry and drops the oldest one past the bound.
func (f *recordFile) add(entry *Entry) {
	f.entries = append(f.entries, *entry)
	if len(f.entries) > f.maxEntries {
		copy(f.entries, f.entries[len(f.entries)-f.maxEntries:])
		f.entries = f.entries[:f.maxEntries]
	}
}

// write mirrors every held entry to the file and keeps the outcome. entry is
// the one that caused the write.
func (f *recordFile) write(entry *Entry) error {
	if f.path == "" {
		return nil
	}
	err := f.persist()
	f.recordWrite(entry, err)
	return err
}

// retry writes the file again when its last write failed, so the next record of
// either kind restores what this file missed. A retry that fails too is counted
// on the failure that stands, which keeps the entry it names.
func (f *recordFile) retry() {
	if f.failure.Failures == 0 {
		return
	}
	entry := Entry{Surface: f.failure.Surface, Action: f.failure.Action}
	f.write(&entry) //nolint:errcheck // kept as the file's WriteFailure
}

// retrySpaced is retry for a record that a client causes without logging in. The
// first retry after a failure runs at once, and the next one waits for
// spacedRetryInterval, so refused logins cannot rewrite the whole file of
// changes at a rate they choose while its disk fails.
func (f *recordFile) retrySpaced() {
	if f.failure.Failures == 0 {
		return
	}
	if !f.retriedAt.IsZero() {
		if time.Since(f.retriedAt) < spacedRetryInterval {
			return
		}
	}
	f.retry()
	f.retriedAt = time.Time{}
	if f.failure.Failures > 0 {
		f.retriedAt = time.Now()
	}
}

// persist publishes every held entry as the file: it writes a staging file and
// renames that over the old one. With flush set, or when the file replaces a
// damaged one, the staging file is on the disk before the rename, and the
// directory is synced after it.
func (f *recordFile) persist() error {
	buf, err := f.encode()
	if err != nil {
		return err
	}
	durable := f.flush || f.damage != nil
	staged := f.path + ".tmp"
	if err := stageFile(staged, buf, durable); err != nil {
		return err
	}
	if err := f.publish(staged, durable); err != nil {
		return errors.Join(err, os.Remove(staged))
	}
	return nil
}

// publish renames the staging file over the file. A damaged file gets a second
// name first (keepDamaged), and the damage ends only once the rename landed.
func (f *recordFile) publish(staged string, durable bool) error {
	aside := ""
	if f.damage != nil {
		kept, err := f.keepDamaged()
		if err != nil {
			return err
		}
		aside = kept
	}
	if err := os.Rename(staged, f.path); err != nil {
		return fmt.Errorf("replace audit log: %w", err)
	}
	if durable {
		syncDirectory(f.path)
	}
	if aside != "" {
		reportDamage(f.path, aside, f.damage)
	}
	f.damage = nil
	return nil
}

// stageFile writes data to the staging file at path, and with durable set waits
// until it is on the disk. The mode is set on the open file, because a file
// that was there already keeps the mode it had. A staging file that could not
// be written whole is removed.
func stageFile(path string, data []byte, durable bool) error {
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, auditFileMode) //nolint:gosec // the path is derived from the operator-configured audit log path
	if err != nil {
		return fmt.Errorf("write audit log: %w", err)
	}
	err = file.Chmod(auditFileMode)
	if err == nil {
		_, err = file.Write(data)
	}
	if err == nil {
		if durable {
			err = syncFile(file)
		}
	}
	if err := errors.Join(err, file.Close()); err != nil {
		return fmt.Errorf("write audit log: %w", errors.Join(err, os.Remove(path)))
	}
	return nil
}

// syncDirectory waits until the names in the directory of the file at path are
// on the disk. It runs once a name is in place, so a failure is not a failed
// write: the file holds every record, and writing it again would only meet the
// same failure. The operator is told instead, at most once a window.
func syncDirectory(path string) {
	dir := filepath.Dir(path)
	err := openAndSync(dir)
	if err == nil {
		return
	}
	var message, fix textbuf.Buffer
	message.Str("Ze wrote the audit log ").Str(path).
		Str(", but the disk did not confirm the change to its directory. After a power cut, the file can be an older one: ").Err(err)
	fix.Str("ls -ld ").Str(dir)
	if raiseAuditEvent(dir, message.String(), fix.String()) {
		slogutil.Logger("audit").Warn("audit log directory could not be flushed to the disk",
			"code", codeAuditRecordFailed, "path", path, "error", err, "fix", fix.String())
	}
}

// openAndSync syncs the directory at path.
func openAndSync(path string) error {
	dir, err := os.Open(path) //nolint:gosec // the path is derived from the operator-configured audit log path
	if err != nil {
		return err
	}
	return errors.Join(syncFile(dir), dir.Close())
}

// encode writes every entry the file must hold as one JSON line each.
func (f *recordFile) encode() ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	for _, entries := range [][]Entry{f.unmoved, f.entries} {
		for i := range entries {
			if err := enc.Encode(&entries[i]); err != nil {
				return nil, fmt.Errorf("encode audit entry: %w", err)
			}
		}
	}
	return buf.Bytes(), nil
}
