// Design: docs/architecture/core-design.md -- audit component
// Related: store.go -- JSON-lines persistence
// Related: query.go -- audit entry filtering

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
type Log struct {
	mu         sync.Mutex
	path       string
	maxEntries int
	entries    []Entry
	// failure is the outcome of the most recent failed write, cleared by a
	// write that lands (write_outcome.go). Protected by mu.
	failure WriteFailure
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
	return &Log{maxEntries: maxEntries}, nil
}

// Record appends one audit record. A failed write is returned to the writer
// and also kept on the log (WriteFailure), so `ze doctor` reports it under
// doctor-audit-record-failed whichever surface wrote.
func (l *Log) Record(entry Entry) error {
	if entry.Timestamp.IsZero() {
		entry.Timestamp = time.Now().UTC()
	} else {
		entry.Timestamp = entry.Timestamp.UTC()
	}

	l.mu.Lock()
	defer l.mu.Unlock()

	l.entries = append(l.entries, entry)
	if len(l.entries) > l.maxEntries {
		copy(l.entries, l.entries[len(l.entries)-l.maxEntries:])
		l.entries = l.entries[:l.maxEntries]
	}
	if l.path == "" {
		return nil
	}
	err := l.persistLocked()
	l.recordWriteLocked(&entry, err)
	return err
}
