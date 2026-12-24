// Design: docs/architecture/api/architecture.md -- API config session manager
// Related: engine.go -- engine that manages config sessions
// Related: types.go -- shared types (CallerIdentity)

package api

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"maps"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/confirm"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/sourceaccess"
)

// ErrSessionForbidden is returned when a user tries to access another user's session.
var ErrSessionForbidden = errors.New("session access forbidden")

// configSessionLogger writes the advisory lines a config commit produces over
// the API transports. It is lazy so a process that never commits config
// registers no subsystem.
var configSessionLogger = slogutil.LazyLogger("api.config")

// ConfigEditor abstracts the config editing operations the engine needs.
// Implemented by the composition root using the real Editor.
type ConfigEditor interface {
	SetValue(path []string, key, value string) error
	DeleteByPath(fullPath []string) error
	Diff() string
	Save() (warnings []string, err error)
	StageCandidate(stamp time.Time) (content string, version string, warnings []string, err error)
	// MarkCommittedContent's error names what the cleanup after a commit that
	// landed could not do; the commit itself succeeded.
	MarkCommittedContent(content string) error
	RestoreOriginalContent(content string) error
	Discard() error
	OriginalContent() string
	WorkingContent() string
}

// ConfigEditorFactory creates a new ConfigEditor for a session.
type ConfigEditorFactory func() (ConfigEditor, error)

// ConfigCommitHook applies a saved config to the running daemon.
type ConfigCommitHook func() error

// ConfigValidationHook validates a candidate config before it is saved.
type ConfigValidationHook func(previous, candidate string) error

// ConfigSession tracks a single config editing session.
type ConfigSession struct {
	mu           sync.Mutex
	ID           string
	Editor       ConfigEditor
	Username     string
	CreatedAt    time.Time
	LastActivity time.Time
	closed       bool
}

// DefaultSessionTimeout is the maximum age of an idle config session.
const DefaultSessionTimeout = 30 * time.Minute

// ConfigSessionManager manages config editing sessions for API use.
// Each session wraps a ConfigEditor with a unique ID and tracks ownership.
// Thread-safe for concurrent access.
// Idle sessions are automatically reaped by a background goroutine started
// via RunCleanup. Sessions idle beyond the timeout are discarded.
type ConfigSessionManager struct {
	mu         sync.RWMutex
	sessions   map[string]*ConfigSession
	factory    ConfigEditorFactory
	onCommit   ConfigCommitHook
	onValidate ConfigValidationHook
	timeout    time.Duration
	// confirmWindow returns the daemon's confirmed-commit window, nil when it
	// has none; SetConfirmWindow. Nil here too until the composition root sets it.
	confirmWindow func() *confirm.Window
}

// NewConfigSessionManager creates a session manager with the default timeout.
func NewConfigSessionManager(factory ConfigEditorFactory) *ConfigSessionManager {
	return &ConfigSessionManager{
		sessions: make(map[string]*ConfigSession),
		factory:  factory,
		timeout:  DefaultSessionTimeout,
	}
}

// SetCommitHook sets the hook called after a session save succeeds and before
// the session is removed. A hook error rolls the saved file back to its previous
// content and is returned to the client.
func (m *ConfigSessionManager) SetCommitHook(hook ConfigCommitHook) {
	m.mu.Lock()
	m.onCommit = hook
	m.mu.Unlock()
}

// SetConfirmWindow sets how a commit finds the daemon's confirmed-commit
// window. While one is open, every session's commit is refused with the
// window's own refusal naming its owner, because the window's revert would
// wipe the write (confirm.WriteOutside).
func (m *ConfigSessionManager) SetConfirmWindow(window func() *confirm.Window) {
	m.mu.Lock()
	m.confirmWindow = window
	m.mu.Unlock()
}

// SetValidationHook sets the hook called before a session save. Hook errors
// abort the commit before the config file is modified.
func (m *ConfigSessionManager) SetValidationHook(hook ConfigValidationHook) {
	m.mu.Lock()
	m.onValidate = hook
	m.mu.Unlock()
}

// CleanExpired discards sessions idle beyond the configured timeout.
// Returns the number of sessions cleaned. Safe for concurrent use.
func (m *ConfigSessionManager) CleanExpired() int {
	cutoff := time.Now().Add(-m.timeout)
	m.mu.RLock()
	sessions := make(map[string]*ConfigSession, len(m.sessions))
	maps.Copy(sessions, m.sessions)
	m.mu.RUnlock()

	var cleaned int
	for id, s := range sessions {
		expired := false
		s.mu.Lock()
		if !s.closed && s.LastActivity.Before(cutoff) {
			s.closed = true
			_ = s.Editor.Discard()
			expired = true
		}
		s.mu.Unlock()
		if expired {
			m.mu.Lock()
			if m.sessions[id] == s {
				delete(m.sessions, id)
				cleaned++
			}
			m.mu.Unlock()
		}
	}
	return cleaned
}

// RunCleanup starts a background goroutine that periodically reaps idle
// sessions. Blocks until ctx is canceled. Call as `go m.RunCleanup(ctx)`.
func (m *ConfigSessionManager) RunCleanup(ctx context.Context) {
	ticker := time.NewTicker(m.timeout / 2)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			m.CleanExpired()
		}
	}
}

// Enter creates a new config editing session.
func (m *ConfigSessionManager) Enter(username string) (string, error) {
	editor, err := m.factory()
	if err != nil {
		return "", fmt.Errorf("create editor: %w", err)
	}

	id, idErr := generateSessionID()
	if idErr != nil {
		return "", fmt.Errorf("generate session ID: %w", idErr)
	}

	now := time.Now()
	m.mu.Lock()
	m.sessions[id] = &ConfigSession{
		ID:           id,
		Editor:       editor,
		Username:     username,
		CreatedAt:    now,
		LastActivity: now,
	}
	m.mu.Unlock()

	return id, nil
}

// Set modifies a config path in the session's candidate.
func (m *ConfigSessionManager) Set(req *ConfigSetRequest) error {
	session, err := m.getLocked(req.Username, req.SessionID)
	if err != nil {
		return err
	}
	defer session.mu.Unlock()
	parts := splitPath(req.Path)
	if len(parts) < 2 { //nolint:mnd // path needs at least parent + leaf
		return fmt.Errorf("path too short: %q", req.Path)
	}
	return session.Editor.SetValue(parts[:len(parts)-1], parts[len(parts)-1], req.Value)
}

// SetSegments modifies a config path using pre-split path segments.
// Use instead of Set when the path contains dots that are not separators
// (e.g., IP addresses in YANG list keys from gNMI).
func (m *ConfigSessionManager) SetSegments(username, sessionID string, path []string, value string) error {
	session, err := m.getLocked(username, sessionID)
	if err != nil {
		return err
	}
	defer session.mu.Unlock()
	if len(path) < 2 { //nolint:mnd // path needs at least parent + leaf
		return fmt.Errorf("path too short: %d segments", len(path))
	}
	return session.Editor.SetValue(path[:len(path)-1], path[len(path)-1], value)
}

// DeleteSegments removes a config path using pre-split path segments.
func (m *ConfigSessionManager) DeleteSegments(username, sessionID string, path []string) error {
	session, err := m.getLocked(username, sessionID)
	if err != nil {
		return err
	}
	defer session.mu.Unlock()
	return session.Editor.DeleteByPath(path)
}

// Delete removes a config path from the session's candidate.
func (m *ConfigSessionManager) Delete(req *ConfigDeleteRequest) error {
	session, err := m.getLocked(req.Username, req.SessionID)
	if err != nil {
		return err
	}
	defer session.mu.Unlock()
	return session.Editor.DeleteByPath(splitPath(req.Path))
}

// Diff returns the pending changes for a session.
func (m *ConfigSessionManager) Diff(req *ConfigDiffRequest) (string, error) {
	session, err := m.getLocked(req.Username, req.SessionID)
	if err != nil {
		return "", err
	}
	defer session.mu.Unlock()
	return session.Editor.Diff(), nil
}

// Commit applies the pending changes.
func (m *ConfigSessionManager) Commit(req *ConfigCommitRequest) error {
	session, err := m.getLocked(req.Username, req.SessionID)
	if err != nil {
		return err
	}
	defer session.mu.Unlock()
	m.mu.RLock()
	onValidate := m.onValidate
	m.mu.RUnlock()
	previous := session.Editor.OriginalContent()
	candidate := session.Editor.WorkingContent()
	if onValidate != nil {
		if validateErr := onValidate(previous, candidate); validateErr != nil {
			return fmt.Errorf("commit validation: %w", validateErr)
		}
	}
	if lockErr := checkConfigSessionLockout(req.Origin, session.Editor, previous, candidate); lockErr != nil {
		return lockErr
	}
	m.mu.RLock()
	onCommit := m.onCommit
	confirmWindow := m.confirmWindow
	m.mu.RUnlock()
	var window *confirm.Window
	if confirmWindow != nil {
		window = confirmWindow()
	}
	writeErr := confirm.WriteOutside(window, confirm.WriteChange, func() error {
		return commitSession(session.Editor, req.Username, onCommit)
	})
	if writeErr != nil {
		return writeErr
	}
	session.closed = true
	m.mu.Lock()
	if m.sessions[req.SessionID] == session {
		delete(m.sessions, req.SessionID)
	}
	m.mu.Unlock()
	return nil
}

// checkConfigSessionLockout runs the management commit lockout guard before a
// config session writes or publishes its candidate. Editors that already hold
// parsed trees expose them via config.LockoutMapProvider; other editors fall
// back to parsing previous and candidate text against the YANG schema.
func checkConfigSessionLockout(origin sourceaccess.CommitOrigin, editor ConfigEditor, previous, candidate string) error {
	if provider, ok := editor.(config.LockoutMapProvider); ok {
		prevMap, candMap, err := provider.LockoutConfigMaps()
		if err != nil {
			return err
		}
		return sourceaccess.CheckCommitLockout(origin, prevMap, candMap)
	}
	return config.CheckCommitLockoutContent(origin, nil, previous, candidate)
}

// commitSession writes the session's candidate: staged and applied by the
// runtime reload hook when the daemon set one, else saved to the file.
func commitSession(editor ConfigEditor, username string, onCommit ConfigCommitHook) error {
	if onCommit == nil {
		warnings, saveErr := editor.Save()
		if saveErr != nil {
			return fmt.Errorf("commit: %w", saveErr)
		}
		logCommitWarnings(username, warnings)
		return nil
	}
	stageStart := time.Now()
	content, _, warnings, stageErr := editor.StageCandidate(stageStart)
	if stageErr != nil {
		return fmt.Errorf("commit candidate: %w", stageErr)
	}
	configSessionLogger().Debug("commit: candidate staged", "user", username, "elapsed", time.Since(stageStart))
	logCommitWarnings(username, warnings)
	hookStart := time.Now()
	if hookErr := onCommit(); hookErr != nil {
		return fmt.Errorf("commit runtime reload failed: %w", hookErr)
	}
	configSessionLogger().Debug("commit: runtime reload applied", "user", username, "elapsed", time.Since(hookStart))
	if err := editor.MarkCommittedContent(content); err != nil {
		// The commit landed; the responses carry no warning field, so the
		// daemon log is where the operator sees what the cleanup left undone.
		logCommitWarnings(username, []string{err.Error()})
	}
	return nil
}

// logCommitWarnings records the advisory lines a committed session produced,
// today one for each weak password it hashed. The REST, gRPC and gNMI commit
// responses carry no warning field, so the daemon log is where the operator can
// still see it. The commit itself SUCCEEDED: this call never changes the result.
func logCommitWarnings(username string, warnings []string) {
	for _, warning := range warnings {
		configSessionLogger().Warn(warning, "user", username)
	}
}

// Discard throws away the session's candidate changes.
func (m *ConfigSessionManager) Discard(req *ConfigDiscardRequest) error {
	session, err := m.getLocked(req.Username, req.SessionID)
	if err != nil {
		return err
	}
	defer session.mu.Unlock()
	if discardErr := session.Editor.Discard(); discardErr != nil {
		return fmt.Errorf("discard: %w", discardErr)
	}
	session.closed = true
	m.mu.Lock()
	if m.sessions[req.SessionID] == session {
		delete(m.sessions, req.SessionID)
	}
	m.mu.Unlock()
	return nil
}

// getLocked retrieves a session by ID, verifies the username owns it, and
// returns it with the per-session mutex held. Caller must unlock session.mu.
func (m *ConfigSessionManager) getLocked(username, id string) (*ConfigSession, error) {
	m.mu.RLock()
	session, ok := m.sessions[id]
	m.mu.RUnlock()
	if !ok {
		return nil, fmt.Errorf("session %q not found", id)
	}
	session.mu.Lock()
	if session.closed {
		session.mu.Unlock()
		return nil, fmt.Errorf("session %q not found", id)
	}
	if session.Username != username {
		session.mu.Unlock()
		return nil, ErrSessionForbidden
	}
	session.LastActivity = time.Now()
	return session, nil
}

// generateSessionID creates a random 8-byte hex session ID.
func generateSessionID() (string, error) {
	b := make([]byte, 8) //nolint:mnd // 8 bytes = 16 hex chars
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("crypto/rand: %w", err)
	}
	return hex.EncodeToString(b), nil
}

// splitPath splits a dot-separated config path into parts.
func splitPath(path string) []string {
	if path == "" {
		return nil
	}
	var parts []string
	start := 0
	for i := range path {
		if path[i] == '.' {
			if i > start {
				parts = append(parts, path[start:i])
			}
			start = i + 1
		}
	}
	if start < len(path) {
		parts = append(parts, path[start:])
	}
	return parts
}
