// Design: docs/architecture/core-design.md -- audit component
// Related: store.go -- JSON-lines persistence
// Related: query.go -- audit entry filtering
// Detail: refused.go -- refused logins, their budget per surface and their bound
// Detail: move.go -- the refused logins an older Ze kept with the changes

// Package audit provides Ze's local, append-only structured audit log.
package audit

import (
	"fmt"
	"sync"
	"time"
)

const (
	MinMaxEntries     = 100
	DefaultMaxEntries = 10000
	MaxMaxEntries     = 100000
)

// The actions an entry records. A daemon command records one by declaring it
// on its builtin RPC registration (plugin/server RPCRegistration.AuditAction);
// the other surfaces name theirs where they record.
const (
	ActionConfigCommit   = "config-commit"
	ActionConfigDiscard  = "config-discard"
	ActionConfigDownload = "config-download"
	ActionConfigUpload   = "config-upload"
	ActionDaemonReload   = "daemon-reload"
	ActionAuthFail       = "auth-fail"
	// ActionDataKeyChange is a runtime-state key of the daemon's store removed
	// or written through the daemon, as `delete data key` removes one.
	ActionDataKeyChange = "data-key-change"
	// ActionDataConfigImport is a config imported into the daemon's store
	// through the daemon, as a new version of that config.
	ActionDataConfigImport = "data-config-import"
	// ActionSessionStart is an interactive command session opened through the
	// daemon. It records the session metadata and never session bytes.
	ActionSessionStart = "session-start"
	// ActionSessionEnd is an interactive command session ended through the
	// daemon, recording exit status or signal, duration, byte counts, and end
	// reason, never session bytes.
	ActionSessionEnd = "session-end"
)

const (
	OutcomeSuccess = "success"
	OutcomeDenied  = "denied"
	OutcomeError   = "error"
)

const (
	API          = "api"
	CLI          = "cli"
	GNMI         = "gnmi"
	GRPC         = "grpc"
	LookingGlass = "looking-glass"
	MCP          = "mcp"
	REST         = "rest"
	SSH          = "ssh"
	System       = "system"
	Web          = "web"
)

// Entry is one structured audit record.
type Entry struct {
	Timestamp  time.Time `json:"timestamp"`
	OpID       string    `json:"operation-id,omitempty"`
	Actor      string    `json:"actor,omitempty"`
	RemoteAddr string    `json:"remote-addr,omitempty"`
	Surface    string    `json:"surface"`
	Action     string    `json:"action"`
	Detail     string    `json:"detail,omitempty"`
	Outcome    string    `json:"outcome"`
}

// Recorder accepts audit entries. Implementations must not block user-facing
// operations on best-effort audit I/O failures.
type Recorder interface {
	Record(Entry) error
}

// Log stores audit entries in memory and optionally mirrors them to disk.
//
// Refused logins are held apart from every other record (refused.go). They are
// the only records a client can add without logging in, so they have their own
// retention and their own file, and never displace the record of who changed
// what. Safe for concurrent use.
type Log struct {
	mu      sync.Mutex
	changes recordFile
	refused refusedLogins

	// unmovedOnDisk is how many refused logins of an older Ze the file of
	// changes still holds on disk, zero once their move ended (move.go).
	unmovedOnDisk int
}

// newLog builds an empty log over a validated maxEntries. An empty path keeps
// the log in memory only.
func newLog(path string, maxEntries int) *Log {
	return &Log{
		changes: recordFile{path: path, maxEntries: maxEntries, flush: true},
		refused: refusedLogins{
			file:    recordFile{path: refusedLoginsPath(path), maxEntries: refusedLoginsMax},
			budgets: make(map[string]*surfaceBudget),
		},
	}
}

// validateMaxEntries verifies the configured audit retention bound.
func validateMaxEntries(maxEntries int) error {
	if maxEntries < MinMaxEntries {
		return fmt.Errorf("audit max entries must be >= %d", MinMaxEntries)
	}
	if maxEntries > MaxMaxEntries {
		return fmt.Errorf("audit max entries must be <= %d", MaxMaxEntries)
	}
	return nil
}

// NewMemory creates an in-memory audit log.
func NewMemory(maxEntries int) (*Log, error) {
	if err := validateMaxEntries(maxEntries); err != nil {
		return nil, err
	}
	return newLog("", maxEntries), nil
}

// Record appends one audit record. A failed write is returned to the writer
// and also kept on the log (WriteFailure), so `ze doctor` reports it under
// doctor-audit-record-failed whichever surface wrote.
//
// A refused login (ActionAuthFail) past the per-minute budget of its surface is
// counted on that surface's newest refused login instead of being kept on its
// own, and writes nothing (refusedLogins.admit).
//
// Each record that is kept also writes the other file when that one is behind:
// its last write failed, or refused logins still have to move (move.go). A
// refused login spaces its retries of the file of changes
// (recordFile.retrySpaced).
func (l *Log) Record(entry Entry) error {
	if entry.Timestamp.IsZero() {
		entry.Timestamp = time.Now().UTC()
	} else {
		entry.Timestamp = entry.Timestamp.UTC()
	}

	l.mu.Lock()
	defer l.mu.Unlock()
	defer l.endMove()

	if entry.Action != ActionAuthFail {
		l.changes.add(&entry)
		// The refused logins come first: while some still have to move, the
		// write of the changes leaves them out only once this one landed.
		l.refused.settle(entry.Timestamp)
		l.releaseUnmoved()
		return l.changes.write(&entry)
	}
	if !l.refused.admit(entry.Surface, entry.Timestamp) {
		return nil
	}
	entry.Actor = boundActor(entry.Actor)
	l.refused.add(&entry)
	err := l.refused.write(&entry)
	if l.releaseUnmoved() {
		l.changes.write(&moveEntry) //nolint:errcheck // kept as the file's WriteFailure
		return err
	}
	l.changes.retrySpaced()
	return err
}
