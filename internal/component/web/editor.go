// Design: docs/architecture/web-interface.md -- Per-user editor management
// Related: handler_config.go -- Config view and edit handlers
// Related: cli.go -- CLI bar command dispatch using Editor
// Related: auth.go -- Session authentication

package web

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/component/cli"
	"github.com/ze-software/ze/internal/component/cli/contract"
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/confirm"
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/sourceaccess"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// userSession holds the per-user editor state for web-based config editing.
// Each authenticated user gets an independent Editor instance with its own
// working tree and change tracking.
type userSession struct {
	showHints    bool
	cliFormat    string // Empty inherits the configured operational output format.
	editor       contract.Editor
	mu           sync.Mutex // Serializes Editor method calls for this user.
	lastActivity time.Time
	// draftUnread says why editor does not show the saved draft, while nobody can
	// read it (resumeAgain). Guarded by mu.
	draftUnread error
}

// EditorManager manages per-user Editor instances for the web interface.
// Each user gets an independent Editor with its own working tree and session.
// The manager handles creation, eviction of idle sessions, and serialized
// access to each user's Editor.
//
// NOT safe for use without initialization via NewEditorManager.
type EditorManager struct {
	mu       sync.RWMutex
	sessions map[string]*userSession // Keyed by username.
	// lineResolver is the resolver of the dispatcher the web's lines go to
	// (SetLineResolver), the one every web formatter reads a line with.
	// Guarded by mu.
	lineResolver command.CommandResolver
	// refusalReporter reports resolved commands refused by a web surface
	// before reaching the dispatcher. Guarded by mu.
	refusalReporter plugin.RefusedLineReporter
	store           storage.Storage
	configPath      string
	// prefix is what the addresses in this manager's refusals start with: the
	// prefix of the mount that serves it, or empty for the hub's own editor.
	// claimed is true once a mount has stated it. claim writes both, before
	// the first request.
	prefix  string
	claimed bool
	// file is the name of the configuration this manager edits when it is not
	// the hub's own, and empty for the hub's own. claimFile writes it, before
	// the first request.
	file string
	// commitScope runs every commit of this manager (SetCommitScope). Nil runs
	// it as it is. Guarded by mu.
	commitScope        CommitScope
	editorFactory      contract.EditorFactory
	editSessionFactory contract.EditSessionFactory
	// validator judges a terminal commit the way the SSH editor's commit
	// does (validateTransition); built once, at the first commit.
	validatorOnce    sync.Once
	validator        *cli.ConfigValidator
	validatorErr     error
	validateMu       sync.Mutex // one validation at a time: ConfigValidator is not safe for concurrent use
	schema           *config.Schema
	maxSessions      int
	idleTimeout      time.Duration
	commitHook       func() error
	commitOriginHook func(origin sourceaccess.CommitOrigin) error
	liveVerifyHook   func(origin sourceaccess.CommitOrigin, candidate string) ([]rpc.VerifyWarning, error)
	readSource       func() ([]byte, error)
	commitSource     func(ctx context.Context, expected, content []byte) error
	confirmWindow    func() *confirm.Window // The daemon's window; SetConfirmWindow.
	watchMu          sync.Mutex
	windowWatches    map[string]*cli.WindowWatch // Per user, what WindowNotices saw of the window.
	// commitsInFlight counts, per user, the window commits runCommit holds:
	// a guard, so pollWindow never reads a window the user's own commit is
	// closing as closed by another session. Guarded by watchMu.
	commitsInFlight        map[string]int
	historyMu              sync.Mutex
	histories              map[string]*historyOwner
	historyClosed          bool
	historyCloseOnce       sync.Once
	historyCloseError      error
	historyRetirementError error
}

// resumeAgain takes in the saved draft once it can be read, in an editor that
// opened without it, and answers what the user has to be told until then. While
// the draft is the text that was refused, it parses nothing. The caller MUST
// hold us.mu.
func (m *EditorManager) resumeAgain(us *userSession) string {
	if us.draftUnread == nil {
		return ""
	}
	if !cli.DraftStillUnreadable(m.store, m.configPath, us.draftUnread) {
		us.draftUnread = us.editor.ResumeSession()
	}
	if us.draftUnread == nil {
		return ""
	}
	return cli.UnreadDraftNotice(m.sessionRefusal(us.draftUnread))
}

// NewEditorManager creates an EditorManager for the given storage backend and config path.
// Default limits: 50 concurrent sessions, 1 hour idle timeout.
// The owner MUST join HTTP handlers, then call Close before releasing store.
func NewEditorManager(store storage.Storage, configPath string, schema *config.Schema, editorFactory contract.EditorFactory, editSessionFactory contract.EditSessionFactory) *EditorManager {
	return &EditorManager{
		sessions:           make(map[string]*userSession),
		windowWatches:      make(map[string]*cli.WindowWatch),
		commitsInFlight:    make(map[string]int),
		store:              store,
		configPath:         configPath,
		schema:             schema,
		maxSessions:        50,
		editorFactory:      editorFactory,
		editSessionFactory: editSessionFactory,
		idleTimeout:        time.Hour,
		histories:          make(map[string]*historyOwner),
	}
}

// SetCommitHook sets a hook called after a successful web commit. The hook
// typically triggers a config reload so changes take effect without SIGHUP.
func (m *EditorManager) SetCommitHook(hook func() error) {
	m.mu.Lock()
	m.commitHook = hook
	m.mu.Unlock()
}

// SetCommitOriginHook sets an origin-carrying reload hook called after staging
// a web commit candidate. When set, it takes precedence over SetCommitHook.
func (m *EditorManager) SetCommitOriginHook(hook func(origin sourceaccess.CommitOrigin) error) {
	m.mu.Lock()
	m.commitOriginHook = hook
	m.mu.Unlock()
}

// SetLiveVerifyHook sets a non-mutating live verify-only hook invoked by
// `commit verify` after static validation succeeds.
func (m *EditorManager) SetLiveVerifyHook(hook func(origin sourceaccess.CommitOrigin, candidate string) ([]rpc.VerifyWarning, error)) {
	m.mu.Lock()
	m.liveVerifyHook = hook
	m.mu.Unlock()
}

// SetConfigSource binds downloads and uploads to the daemon's selected source.
// The caller MUST install both callbacks before serving requests. The commit
// callback MUST check expected bytes and publish history and the source through
// the owning daemon, including reload; the manager does not reload it twice.
func (m *EditorManager) SetConfigSource(read func() ([]byte, error), commit func(ctx context.Context, expected, content []byte) error) {
	m.mu.Lock()
	m.readSource = read
	m.commitSource = commit
	m.mu.Unlock()
}

// GetOrCreate returns the existing userSession for the given username, or creates
// a new one backed by a fresh Editor and EditSession. When the session count exceeds
// maxSessions, idle sessions older than idleTimeout are evicted.
//
// A saved draft that nobody can read does not stop the editor from opening: it
// shows the committed configuration with what the user has not saved, and
// WindowNotices tells the user. Each later call looks whether the draft changed,
// and only then tries it again (resumeAgain).
func (m *EditorManager) GetOrCreate(username string) (*userSession, error) {
	if err := validateEditorUsername(username); err != nil {
		return nil, err
	}
	// Fast path: session already exists. Uses write lock because
	// lastActivity update is a write that races under RLock.
	m.mu.Lock()
	if us, ok := m.sessions[username]; ok {
		us.lastActivity = time.Now()
		m.mu.Unlock()
		// Another request that has the editor now goes first; it, or the next
		// notice, tries the draft in place of this one.
		if us.mu.TryLock() {
			m.resumeAgain(us)
			us.mu.Unlock()
		}
		return us, nil
	}

	// Slow path: create new session (already holding write lock).
	defer m.mu.Unlock()

	// Evict idle sessions if over capacity.
	if len(m.sessions) >= m.maxSessions {
		m.evictInactive()
	}

	// Recheck after eviction: still at capacity means no idle sessions were freed.
	if len(m.sessions) >= m.maxSessions {
		return nil, fmt.Errorf("maximum concurrent editor sessions reached (%d)", m.maxSessions)
	}

	ed, err := m.editorFactory(m.store, m.configPath)
	if err != nil {
		return nil, fmt.Errorf("editor create for %s: %w", username, err)
	}

	session := m.editSessionFactory(username, "web")
	ed.SetSession(session)
	resumeErr := ed.ResumeSession()
	if resumeErr != nil && !cli.IsUnreadableDraft(resumeErr) {
		return nil, m.mountedRefusal(resumeErr)
	}

	us := &userSession{
		showHints:    true,
		editor:       ed,
		lastActivity: time.Now(),
		draftUnread:  resumeErr,
	}
	m.sessions[username] = us

	return us, nil
}

// ConfigCommand runs a shared editor producer with this user's display state.
// A whole load holds the same lock as a field edit or commit.
func (m *EditorManager) ConfigCommand(username string, request contract.ConfigCommandRequest) (contract.ConfigCommandResult, error) {
	us, err := m.GetOrCreate(username)
	if err != nil {
		return contract.ConfigCommandResult{}, err
	}
	us.mu.Lock()
	defer us.mu.Unlock()
	request.ShowHints = us.showHints
	answer, err := us.editor.ExecuteConfigCommand(request)
	if err != nil {
		return answer, err
	}
	us.showHints = answer.ShowHints
	answer.Output = ansiStrip(answer.Output)
	return answer, nil
}

// CreateEntry creates an empty list entry at the given path in the user's working tree.
func (m *EditorManager) CreateEntry(username string, path []string) error {
	us, err := m.GetOrCreate(username)
	if err != nil {
		return err
	}

	us.mu.Lock()
	defer us.mu.Unlock()

	return us.editor.CreateEntry(path)
}

// SetValue sets a leaf value at the given path in the user's working tree.
// The value is judged first (judgeValue), so every web surface that sets a
// value refuses at set what a commit would refuse (Q-6).
func (m *EditorManager) SetValue(username string, path []string, key, value string) error {
	// Never write the display placeholder back onto a secret leaf: the web form
	// prefills one with SecretDataPlaceholder (secret.go), so submitting the
	// field unchanged must be a no-op, not a clobber of the stored value. A new
	// bcrypt password is set through the plaintext-<name> sibling instead. The
	// commit-time guard (config.RejectMaskedSecretLeaves) is the backstop, and
	// it covers every secret leaf this one does.
	if m.untouchedSecret(path, key, value) {
		return nil
	}
	if m.isConfigTemplateLeaf(path, key) {
		value = normalizeTemplateBrowserText(value)
		us, err := m.GetOrCreate(username)
		if err != nil {
			return err
		}
		us.mu.Lock()
		defer us.mu.Unlock()
		tree, _ := us.editor.Tree().(*config.Tree)
		if m.untouchedTemplate(tree, path, key, value) {
			return nil
		}
		if err := m.judgeValue(path, key, value); err != nil {
			return err
		}
		return us.editor.SetValue(path, key, value)
	}
	if err := m.judgeValue(path, key, value); err != nil {
		return err
	}

	us, err := m.GetOrCreate(username)
	if err != nil {
		return err
	}

	us.mu.Lock()
	defer us.mu.Unlock()

	return us.editor.SetValue(path, key, value)
}

// judgeValue refuses value for the leaf or leaf-list at path+key with the
// checks the parsers apply (config.ValidateNodeValue: type, union, enum,
// range, length, pattern, each leaf-list member), the check the SSH editor's
// `set` makes (cli.Completer.ValidateValueAtPath). The refusal is the
// schema's operator error, masked on a secret leaf where it is built, with
// the root-form `set` fix a caller holding a position frames again
// (framedWebSetRefusal). A path the schema does not resolve is not judged
// here: the editor refuses it in its own words.
func (m *EditorManager) judgeValue(path []string, key, value string) error {
	if m.schema == nil {
		return nil
	}
	leafPath := slices.Concat(path, []string{key})
	node := m.schema.LookupTokenPath(leafPath)
	if node == nil {
		// refuse-by-default: guards SetValue -- the editor refuses a path the schema does not resolve, in its own words
		return nil
	}
	if err := config.ValidateNodeValue(node, leafPath, value); err != nil {
		return err
	}
	if leaf, ok := node.(*config.LeafNode); ok && leaf.ConfigTemplate {
		return rejectMaskedTemplateValue(m.schema, path, key, value)
	}
	return nil
}

// isConfigTemplateLeaf reports whether path+key resolves to a leaf marked
// ze:config-template in m.schema.
func (m *EditorManager) isConfigTemplateLeaf(path []string, key string) bool {
	if m.schema == nil {
		return false
	}
	leaf := findLeafNode(m.schema, path, key)
	return leaf != nil && leaf.ConfigTemplate
}

// untouchedSecret reports whether value is the display placeholder posted back
// onto a secret leaf, which is the operator leaving the field alone.
func (m *EditorManager) untouchedSecret(path []string, key, value string) bool {
	if value != config.SecretDataPlaceholder {
		return false
	}
	if m.schema == nil {
		return false
	}
	return config.LeafHoldsSecret(findLeafNode(m.schema, path, key))
}

// untouchedTemplate reports whether value for a ze:config-template leaf at
// path+key equals the masked display form of the currently stored source
// (ignoring leading/trailing whitespace after CRLF->LF normalization).
func (m *EditorManager) untouchedTemplate(tree *config.Tree, path []string, key, value string) bool {
	if tree == nil {
		return false
	}
	if !m.isConfigTemplateLeaf(path, key) {
		return false
	}
	subtree := walkTree(tree, m.schema, path)
	if subtree == nil {
		return false
	}
	stored, present := subtree.Get(key)
	if !present {
		return false
	}
	if stored == "" {
		return false
	}
	return templateMatchesMaskedSource(m.schema, stored, value)
}

// ApplyFormEdits applies one form save to the user's working tree as one edit.
// The session lock is held across every field, so no reader (the review diff,
// a commit) sees part of a save, and two overlapping saves cannot interleave
// field by field and leave one save's value beside the other's. A cleared field
// deletes its leaf, and one the tree does not hold is skipped.
//
// The edits apply in the order given, which parseConfigFormFields sorts by
// path. On a refused field it returns that field and the error. The fields
// before it stay applied, because the editor holds no rollback. Safe for concurrent use.
func (m *EditorManager) ApplyFormEdits(username string, edits []configFormField) (configFormField, error) {
	us, err := m.GetOrCreate(username)
	if err != nil {
		return configFormField{}, err
	}

	us.mu.Lock()
	defer us.mu.Unlock()

	// A cleared field is skipped only on the tree's own answer that the leaf is
	// absent, so a tree this editor cannot read refuses the save rather than
	// reading as one that holds nothing.
	tree, ok := us.editor.Tree().(*config.Tree)
	if !ok {
		return configFormField{}, fmt.Errorf("BUG: the working config of %s is not a config tree, so the save cannot tell which cleared fields to delete; reload the page, and if it persists report it with the server log", username)
	}
	if tree == nil {
		return configFormField{}, fmt.Errorf("BUG: %s has an editor with no working config, so the save cannot tell which cleared fields to delete; reload the page, and if it persists report it with the server log", username)
	}
	for _, f := range edits {
		var editErr error
		if f.delete {
			subtree := walkTree(tree, m.schema, f.path)
			if subtree == nil {
				continue
			}
			if _, present := subtree.Get(f.leaf); !present {
				continue
			}
			editErr = us.editor.DeleteValue(f.path, f.leaf)
		} else {
			if m.untouchedSecret(f.path, f.leaf, f.value) {
				continue
			}
			if m.untouchedTemplate(tree, f.path, f.leaf, f.value) {
				continue
			}
			editErr = m.judgeValue(f.path, f.leaf, f.value)
			if editErr == nil {
				editErr = us.editor.SetValue(f.path, f.leaf, f.value)
			}
		}
		if editErr != nil {
			return f, editErr
		}
	}
	return configFormField{}, nil
}

// DeleteValue removes a leaf value at the given path in the user's working tree.
func (m *EditorManager) DeleteValue(username string, path []string, key string) error {
	us, err := m.GetOrCreate(username)
	if err != nil {
		return err
	}

	us.mu.Lock()
	defer us.mu.Unlock()

	return us.editor.DeleteValue(path, key)
}

// DeleteByPath removes whatever the schema says lives at path+leaf in the
// user's working tree: a leaf, a leaf-list member, a container, a whole list, or
// a single list entry. Every web surface that deletes an operator-named node
// (the list-table delete button, the CLI bar, the terminal) MUST use this rather
// than DeleteValue, which only ever removes a scalar leaf and silently no-ops on
// a list entry. Errors -- including the editor's schema guard -- are returned
// unchanged; there is deliberately no fallback to DeleteValue.
func (m *EditorManager) DeleteByPath(username string, path []string, leaf string) error {
	us, err := m.GetOrCreate(username)
	if err != nil {
		return err
	}

	// Copy rather than append: path is a sub-slice of the parsed request URL,
	// and appending into its spare capacity would rewrite the caller's segments.
	fullPath := make([]string, 0, len(path)+1)
	fullPath = append(fullPath, path...)
	fullPath = append(fullPath, leaf)

	us.mu.Lock()
	defer us.mu.Unlock()

	return us.editor.DeleteByPath(fullPath)
}

// RenameListEntry renames a list entry key in the user's working tree; dst
// is the destination address as tokens.
func (m *EditorManager) RenameListEntry(username string, parentPath []string, listName, oldKey string, dst []string) error {
	us, err := m.GetOrCreate(username)
	if err != nil {
		return err
	}

	us.mu.Lock()
	defer us.mu.Unlock()

	return us.editor.RenameListEntry(parentPath, listName, oldKey, dst)
}

// editorHasPendingChanges reports whether ed has any uncommitted draft changes.
func editorHasPendingChanges(ed contract.Editor) bool {
	if sid := ed.SessionID(); sid != "" {
		if len(ed.PendingChanges(sid)) > 0 {
			return true
		}
	}
	return ed.Dirty()
}

// originCommitEditor is implemented by *cli.Editor so web commits pass the
// committing request's transport identity into the pre-commit lockout guard.
type originCommitEditor interface {
	CommitSessionWithOrigin(origin sourceaccess.CommitOrigin) (*contract.CommitResult, error)
	CommitSessionForceWithOrigin(origin sourceaccess.CommitOrigin) (*contract.CommitResult, error)
	CommitSessionCandidateWithOrigin(now time.Time, origin sourceaccess.CommitOrigin) (*contract.CommitResult, string, error)
	CommitSessionCandidateForceWithOrigin(now time.Time, origin sourceaccess.CommitOrigin) (*contract.CommitResult, string, error)
}

// commitWithOrigin commits username's session with the committing request's
// trusted transport identity for the management commit lockout guard. With
// force a LIVE or STALE conflict applies instead of refusing: the editor
// discards the other users' overridden changes and leaves them a notice
// (cli.Editor.CommitSessionForce, AC-32). check, when set, judges the user's
// editor under the same lock the commit holds, so the view it judged is the
// view that commits; its error refuses the commit.
//
// written is the content the commit wrote, taken under that lock, and empty
// when it wrote none.
func (m *EditorManager) commitWithOrigin(username string, force bool, origin sourceaccess.CommitOrigin, check func(contract.Editor) error) (result *contract.CommitResult, written string, err error) {
	us, err := m.GetOrCreate(username)
	if err != nil {
		return nil, "", err
	}

	us.mu.Lock()
	defer us.mu.Unlock()

	if check != nil {
		if err := check(us.editor); err != nil {
			return nil, "", err
		}
	}

	originEd, hasOrigin := us.editor.(originCommitEditor)
	if !hasOrigin {
		if editorHasPendingChanges(us.editor) {
			if lockErr := config.CheckCommitLockoutContent(origin, m.schema, us.editor.OriginalContent(), us.editor.WorkingContent()); lockErr != nil {
				return nil, "", lockErr
			}
		}
	}

	m.mu.RLock()
	hook := m.commitHook
	originHook := m.commitOriginHook
	m.mu.RUnlock()
	if hook == nil && originHook == nil {
		result, err = commitDirectly(us.editor, force, origin)
		if !commitApplied(result, err) {
			return result, "", err
		}
		// The editor keeps the exact content it wrote, and us.mu holds off the
		// next commit of this session.
		return result, us.editor.OriginalContent(), nil
	}
	var content string
	if hasOrigin {
		if force {
			result, content, err = originEd.CommitSessionCandidateForceWithOrigin(time.Now(), origin)
		} else {
			result, content, err = originEd.CommitSessionCandidateWithOrigin(time.Now(), origin)
		}
	} else {
		commitCandidate := us.editor.CommitSessionCandidate
		if force {
			commitCandidate = us.editor.CommitSessionCandidateForce
		}
		result, content, err = commitCandidate(time.Now())
	}
	if !commitApplied(result, err) {
		return result, "", err
	}
	var hookErr error
	if originHook != nil {
		hookErr = originHook(origin)
	} else {
		hookErr = hook()
	}
	if hookErr != nil {
		warning, err := us.editor.SettleFailedCommit(hookErr)
		if err != nil {
			return nil, "", err
		}
		result.Warnings = append(result.Warnings, warning)
	}
	result.Warnings = append(result.Warnings, cli.PostReloadCommitWarnings()...)
	if err := us.editor.MarkCommittedContent(content); err != nil {
		// The commit landed: what its cleanup left undone is a warning on it.
		result.Warnings = append(result.Warnings, err.Error())
	}
	return result, content, nil
}

// commitDirectly commits the session of ed into the stored file, with no
// candidate for a daemon to take first.
func commitDirectly(ed contract.Editor, force bool, origin sourceaccess.CommitOrigin) (*contract.CommitResult, error) {
	if originEd, hasOrigin := ed.(originCommitEditor); hasOrigin {
		if force {
			return originEd.CommitSessionForceWithOrigin(origin)
		}
		return originEd.CommitSessionWithOrigin(origin)
	}
	if force {
		return ed.CommitSessionForce()
	}
	return ed.CommitSession()
}

// commitApplied reports whether an editor's answer says it wrote the change.
func commitApplied(result *contract.CommitResult, err error) bool {
	// refuse-by-default: guards commitWithOrigin -- caller returns result and err immediately when commitApplied returns false
	if err != nil {
		return false
	}
	if result == nil {
		return false
	}
	return len(result.Conflicts) == 0 && result.Applied != 0
}

// storedName answers the name of the configuration this manager edits, as the
// store holds it: "other.conf". The permissions of a named configuration carry
// this name.
func (m *EditorManager) storedName() (string, error) {
	return storage.StoredConfigName(m.store, m.configPath)
}

// committedConfig returns the current committed configuration file content.
// This is the on-disk config (the baseline the daemon runs), not any user's
// pending draft. Used by the web config-download endpoint (AC-3).
func (m *EditorManager) committedConfig() ([]byte, error) {
	m.mu.RLock()
	read := m.readSource
	m.mu.RUnlock()
	if read != nil {
		return read()
	}
	data, err := storage.ReadActiveConfig(m.store, m.configPath)
	if err != nil {
		return nil, fmt.Errorf("reading committed config %s: %w", m.configPath, err)
	}
	return data, nil
}

// applyCommittedContent publishes a complete, already-validated configuration.
// A daemon owns source publication and reload through commitSource. Standalone
// managers stage a candidate so rejection leaves the active config untouched.
func (m *EditorManager) applyCommittedContent(ctx context.Context, content string) error {
	m.mu.RLock()
	commit := m.commitSource
	originHook := m.commitOriginHook
	hook := m.commitHook
	m.mu.RUnlock()

	if commit != nil {
		expected, err := m.committedConfig()
		if err != nil {
			return err
		}
		return commit(ctx, expected, []byte(content))
	}
	if _, err := storage.WriteCandidateVersion(m.store, m.configPath, []byte(content), time.Now()); err != nil {
		return fmt.Errorf("staging config %s: %w", m.configPath, err)
	}
	if originHook != nil {
		if origin, ok := sourceaccess.CommitOriginFromContext(ctx); ok {
			if err := originHook(origin); err != nil {
				if clearErr := storage.ClearCandidate(m.store, m.configPath); clearErr != nil {
					return fmt.Errorf("reloading config after upload: %w; clearing candidate: %w", err, clearErr)
				}
				return fmt.Errorf("reloading config after upload: %w", err)
			}
			return nil
		}
	}
	if hook == nil {
		return storage.PromoteCandidate(m.store, m.configPath)
	}
	if err := hook(); err != nil {
		if clearErr := storage.ClearCandidate(m.store, m.configPath); clearErr != nil {
			return fmt.Errorf("reloading config after upload: %w; clearing candidate: %w", err, clearErr)
		}
		return fmt.Errorf("reloading config after upload: %w", err)
	}
	return nil
}

// discardAuditEditor is implemented by *cli.Editor. What a confirmed discard took
// from others, or the unreadable draft that it removed, is in no diff of the
// user, so only the editor that did it can say it for the audit row, once.
type discardAuditEditor interface {
	TakeDiscardAudit() string
}

// takenNotListed stands in the audit row of a confirmed discard when the editor
// is no discardAuditEditor, so a row never reads as complete when it is not.
const takenNotListed = "this browser editor could not list what the discard took from other users, if anything"

// takenByDiscard answers what the discard of request, which just succeeded, took
// beyond the user's own changes. The caller MUST hold us.mu.
func (us *userSession) takenByDiscard(request contract.DiscardRequest) string {
	if audited, records := us.editor.(discardAuditEditor); records {
		return audited.TakeDiscardAudit()
	}
	if request.Force {
		return takenNotListed
	}
	if request.Session != "" {
		return takenNotListed
	}
	return "" // Any other discard takes nothing from others.
}

// DiscardOutcome is what a discard that happened leaves to say.
type DiscardOutcome struct {
	// Warning is empty, or what the discard could not finish. It MUST reach
	// the user.
	Warning string
	// Taken is what the discard took beyond the user's own changes, for the
	// audit row. For `discard saved all` it is the whole detail.
	Taken string
}

// DiscardPending runs any form of discard for username. A discard that would
// take the pending changes of others changes nothing and answers a
// *contract.DiscardQuestion (find it with errors.AsType); the request with
// Force set confirms it. The caller MUST record the audit row of a discard that
// happened, and MUST NOT record one for a question or a refusal.
func (m *EditorManager) DiscardPending(username string, request contract.DiscardRequest) (DiscardOutcome, error) {
	if len(request.Path) > 0 {
		return m.discardPendingPath(username, request)
	}
	us, err := m.GetOrCreate(username)
	if err != nil {
		return DiscardOutcome{}, err
	}
	if request.Saved {
		return us.discardSaved(request)
	}

	us.mu.Lock()
	// Explicit discard removes durable session intent. Idle eviction uses the
	// offline Discard separately so that an absent browser preserves its draft.
	warning, err := us.editor.DiscardPending(request)
	taken := ""
	if err == nil {
		taken = us.takenByDiscard(request)
	}
	us.mu.Unlock()

	if request.Session != "" {
		return DiscardOutcome{Warning: warning, Taken: taken}, err
	}
	if err != nil {
		return DiscardOutcome{}, discardFailure(username, err)
	}

	m.mu.Lock()
	if current, ok := m.sessions[username]; ok && current == us {
		delete(m.sessions, username)
	}
	m.mu.Unlock()

	return DiscardOutcome{Warning: warning, Taken: taken}, nil
}

// discardSaved removes the saved draft that nobody can read, and takes the text
// of its audit row under the same lock. An editor that cannot answer that text
// is refused before it removes anything, because the row could not be written.
func (us *userSession) discardSaved(request contract.DiscardRequest) (DiscardOutcome, error) {
	us.mu.Lock()
	defer us.mu.Unlock()

	if blocked, unavailable := us.editor.(recoveryBlockedEditor); unavailable {
		return DiscardOutcome{}, blocked.reason
	}
	if _, records := us.editor.(discardAuditEditor); !records {
		return DiscardOutcome{}, opererr.New("The saved draft was not removed.",
			"This browser editor cannot record in the audit log what the removal drops",
			"Run discard saved all in the SSH editor")
	}
	warning, err := us.editor.DiscardPending(request)
	if err != nil {
		return DiscardOutcome{}, err
	}
	return DiscardOutcome{Warning: warning, Taken: us.takenByDiscard(request)}, nil
}

// discardFailure names the user of a discard that failed. A question is no
// failure, and its text starts with what would be lost.
func discardFailure(username string, err error) error {
	if question, asked := errors.AsType[*contract.DiscardQuestion](err); asked {
		return question
	}
	return fmt.Errorf("discard for %s: %w", username, err)
}

// Discard reverts the user's working tree to the original state and removes
// the session from the manager. It confirms nothing, so it can answer the
// question of DiscardPending.
func (m *EditorManager) Discard(username string) error {
	_, err := m.DiscardPending(username, contract.DiscardRequest{})
	return err
}

// DiscardPath is DiscardPending for path. It confirms nothing, so it can answer
// the question. An empty path is refused, never read as every change.
func (m *EditorManager) DiscardPath(username string, path []string) error {
	_, err := m.discardPendingPath(username, contract.DiscardRequest{Path: path})
	return err
}

// discardPendingPath drops the user's pending changes at or under the path of
// request and keeps the rest, as `discard <path>` does in the SSH editor; it is
// the command a commit conflict's fix line names. A path that holds none of the
// user's pending changes is refused rather than read as success, because the
// operator then believes a change went that is still pending.
func (m *EditorManager) discardPendingPath(username string, request contract.DiscardRequest) (DiscardOutcome, error) {
	if len(request.Path) == 0 {
		return DiscardOutcome{}, discardPathNothingPending(request.Path)
	}
	m.mu.RLock()
	us, ok := m.sessions[username]
	m.mu.RUnlock()

	if !ok {
		return DiscardOutcome{}, discardPathNothingPending(request.Path)
	}

	us.mu.Lock()
	defer us.mu.Unlock()

	if us.editor.SessionID() == "" {
		return DiscardOutcome{}, discardPathNothingPending(request.Path)
	}
	warning, err := us.editor.DiscardPending(request)
	if errors.Is(err, contract.ErrNothingDiscarded) {
		return DiscardOutcome{}, discardPathNothingPending(request.Path)
	}
	if err != nil {
		return DiscardOutcome{}, discardFailure(username, err)
	}
	return DiscardOutcome{Warning: warning, Taken: us.takenByDiscard(request)}, nil
}

// discardPathNothingPending answers a `discard <path>` that named no pending
// change: what is wrong, and the commands that show and drop what is pending.
func discardPathNothingPending(path []string) error {
	var tb textbuf.Buffer
	tb.Str("discard ").Join(path, " ").Str(": you have no pending change at this path; ").
		Str("`compare` lists your pending changes, `discard <path>` drops the ones at a path it shows, and `discard` alone drops them all")
	return errors.New(tb.String())
}

// Diff returns a textual diff of the user's pending changes, with every secret
// value masked. It is the ONE diff the web renders: the commit page, the review
// modal and the terminal all read it. An audit row reads auditDiff.
// It opens the user's editor when none is cached, as commit does: after a
// daemon restart or an idle eviction the account's stored changes are still
// pending, and a review that answered "nothing" for them would hide what the
// next commit applies. A storage or rendering failure returns an operator
// error, which callers MUST handle before publication or audit. Unreadable
// saved intent keeps the existing private recovery notice.
func (m *EditorManager) Diff(username string) (string, error) {
	us, err := m.GetOrCreate(username)
	if err != nil {
		return "", m.sessionRefusal(err)
	}

	us.mu.Lock()
	defer us.mu.Unlock()

	review, err := us.editor.PendingReview(nil)
	if err != nil {
		return "", m.reviewRefusal(err)
	}
	return review, nil
}

// auditDiff is Diff for an audit row of a commit or of a path discard. It also
// names a change that only gives a plain list another order, which the review
// leaves out (contract.Editor.Diff). The review runs first, because Diff cannot
// answer a failure and a caller MUST stop on one, as for Diff.
func (m *EditorManager) auditDiff(username string) (string, error) {
	us, err := m.GetOrCreate(username)
	if err != nil {
		return "", m.sessionRefusal(err)
	}

	us.mu.Lock()
	defer us.mu.Unlock()

	if _, err := us.editor.PendingReview(nil); err != nil {
		return "", m.reviewRefusal(err)
	}
	return us.editor.Diff(), nil
}

// reviewRefusal owns the browser review boundary. Check corrupt intent
// before displaying any parser evidence; a direct native refusal already owns
// its complete recovery. Other errors keep their whole cause, including every
// independent cleanup failure in a join.
func (m *EditorManager) reviewRefusal(err error) *opererr.Error {
	if cli.IsCorruptChangeFile(err) {
		return m.sessionRefusal(err)
	}
	if refusal, ok := err.(*opererr.Error); ok { //nolint:errorlint // Only a direct native refusal owns the whole recovery; joins retain all causes below.
		return refusal
	}
	return opererr.Wrap(err,
		"Your pending configuration changes could not be reviewed.",
		"No review was published; your edits remain pending until the configuration or storage problem is repaired.",
		"Run ze show doctor, then reopen "+m.address("/config/commit/"))
}

// discardDiff reads this user's browser intent without opening an active
// editing session. Recovery would rewrite the ownership this audit only reads.
// A cached user's mutex serializes its edits; the private reader holds its own
// storage guard. Any opening or snapshot failure MUST stop discard before it
// removes durable intent or records an audit entry.
func (m *EditorManager) discardDiff(username string) (string, error) {
	if err := validateEditorUsername(username); err != nil {
		return "", err
	}
	m.mu.RLock()
	us := m.sessions[username]
	m.mu.RUnlock()
	if us != nil {
		us.mu.Lock()
		defer us.mu.Unlock()
	}
	ed, err := m.editorFactory(m.store, m.configPath)
	if err != nil {
		return "", fmt.Errorf("editor create for %s: %w", username, err)
	}
	changes, err := ed.PendingDiscardChanges(username, "web")
	if err != nil {
		return "", m.mountedRefusal(err)
	}
	return cli.RenderPendingChanges(m.schema, changes)
}

// validateEditorUsername keeps every editor factory behind the same identity
// boundary, including private readers that do not call GetOrCreate.
func validateEditorUsername(username string) error {
	if err := cli.ValidateUser(username); err != nil {
		return opererr.Wrap(err,
			"Your username cannot own a configuration editing session.",
			"Configuration metadata requires a username containing only letters, numbers, hyphens, underscores or dots",
			"Ask an administrator to configure an account with a permitted username, then sign in with that account")
	}
	return nil
}

// pendingChangePaths returns the YANG paths of every pending change in the
// user's session. The workbench uses this to mark rows whose subtree has
// uncommitted edits. Returns nil when no session exists.
func (m *EditorManager) pendingChangePaths(username string) []string {
	m.mu.RLock()
	us, ok := m.sessions[username]
	m.mu.RUnlock()

	// refuse-by-default: guards GetOrCreate -- nil reports that no cached editing session exists yet for username
	if !ok {
		return nil
	}

	us.mu.Lock()
	defer us.mu.Unlock()

	sid := us.editor.SessionID()
	if sid == "" {
		return nil
	}

	pending := us.editor.PendingChanges(sid)
	if len(pending) == 0 {
		return nil
	}
	out := make([]string, 0, len(pending))
	appendPath := func(path string) {
		// The editor MUST quote each token before publishing a pending path.
		// Saved and browser input never arrive here as raw display strings.
		tokens, err := config.ParseEditPath(path)
		if err != nil {
			panic("BUG: pending change has invalid editor path: " + err.Error())
		}
		out = append(out, encodeConfigPath(tokens))
	}
	for _, p := range pending {
		// Rename and copy project two paths; every other change projects its Path.
		//exhaustive:ignore
		switch p.Kind {
		case contract.PendingChangeRename, contract.PendingChangeCopy:
			// Both old and new locations carry the change.
			if p.OldPath != "" {
				appendPath(p.OldPath)
			}
			if p.NewPath != "" {
				appendPath(p.NewPath)
			}
		default:
			appendPath(p.Path)
		}
	}
	return out
}

// ChangeCount returns the number of pending changes for the user's session.
// Returns 0 if no session exists: it reads a cached editor only and never
// opens one, so a caller that may run with no editor cached (the first request
// after a restart or an eviction) MUST open it first with GetOrCreate or Diff,
// as HandleConfigChanges does, or stored changes read as none.
func (m *EditorManager) ChangeCount(username string) int {
	m.mu.RLock()
	us, ok := m.sessions[username]
	m.mu.RUnlock()

	if !ok {
		return 0
	}

	us.mu.Lock()
	defer us.mu.Unlock()

	sid := us.editor.SessionID()
	if sid == "" {
		return 0
	}

	count := len(us.editor.PendingChanges(sid))
	if count > 0 {
		return count
	}
	if us.editor.Dirty() {
		return 1
	}
	return 0
}

// snapshotTree returns an isolated clone of the user's working tree when a
// session is cached, or nil when no session exists. Safe for concurrent use:
// the clone happens under the per-user mutex so callers never read an unlocked
// live *config.Tree while another request mutates the same user's session.
func (m *EditorManager) snapshotTree(username string) *config.Tree {
	m.mu.RLock()
	us, ok := m.sessions[username]
	m.mu.RUnlock()

	// refuse-by-default: guards GetOrCreate -- nil reports that no cached editing session exists yet for username
	if !ok {
		return nil
	}

	us.mu.Lock()
	defer us.mu.Unlock()

	t, _ := us.editor.Tree().(*config.Tree)
	if t == nil {
		return nil
	}
	return t.Clone()
}

// viewTree opens the authenticated user's current editor and takes a snapshot
// under its lock. A first request or a request after discard must not render
// the older tree captured when the web service started.
func (m *EditorManager) viewTree(username string) (*config.Tree, error) {
	us, err := m.GetOrCreate(username)
	if err != nil {
		return nil, err
	}
	us.mu.Lock()
	defer us.mu.Unlock()
	tree, _ := us.editor.Tree().(*config.Tree)
	if tree == nil {
		return nil, errors.New("configuration editor has no configuration tree")
	}
	return tree.Clone(), nil
}

// sessionRefusal describes a failed candidate-session read or open.
// A refusal from the editor already owns its recovery instructions.
func (m *EditorManager) sessionRefusal(err error) *opererr.Error {
	if cli.IsCorruptChangeFile(err) {
		return opererr.New("Your pending configuration changes could not be opened.",
			"The unreadable change file was kept; review the recovery warning before discarding its contents",
			"Open "+m.address(configRecoveryPath))
	}
	if refusal, ok := errors.AsType[*opererr.Error](err); ok {
		return refusal
	}
	return opererr.Wrap(err,
		"Your candidate configuration could not be opened.",
		"This page cannot read or change the candidate while the configuration editor is unavailable",
		"Reload "+m.address(showPathPrefix)+" to reopen your configuration")
}

// ReadTree calls read with the user's working tree while holding that
// session's lock, so no edit of the same session changes the tree during the
// read. read MUST NOT keep the tree or anything inside it after it returns,
// and MUST NOT call back into the EditorManager for the same user: the lock is
// not reentrant. ReadTree answers false, without calling read, when the user
// has no editing session.
func (m *EditorManager) ReadTree(username string, read func(tree *config.Tree)) bool {
	m.mu.RLock()
	us, ok := m.sessions[username]
	m.mu.RUnlock()

	if !ok {
		return false
	}

	us.mu.Lock()
	defer us.mu.Unlock()

	tree, _ := us.editor.Tree().(*config.Tree)
	read(tree)
	return true
}

// ContentAtPath returns the serialized config content at the given context path
// for the user's working tree, with every secret leaf masked for display.
// Returns an empty string if no session exists.
//
// This is a DISPLAY path (the web CLI-bar `show` verb) and it is not edit-authz
// gated, so no secret MUST reach it. It serializes the tree here rather than
// through the editor's DisplayContentAtPath, which answers the working text when
// the configuration parses nowhere. Its secrets are then hidden by keyword alone,
// which is not enough for the web. A session with no tree to mask gets nothing, which is the fail-closed
// answer.
func (m *EditorManager) ContentAtPath(username string, path []string) string {
	m.mu.RLock()
	us, ok := m.sessions[username]
	m.mu.RUnlock()

	// refuse-by-default: guards EditorManager.GetOrCreate -- it alone gives a user a session, and without one there is no candidate to show
	if !ok {
		return ""
	}

	us.mu.Lock()
	defer us.mu.Unlock()

	tree, _ := us.editor.Tree().(*config.Tree)
	if tree == nil || m.schema == nil {
		// Fail closed. Without a tree and a schema nothing decides which leaf
		// holds a secret, so this path answers nothing. Editor.DisplayContentAtPath
		// was the old answer, and its last branch finds secrets by keyword alone
		// (internal/component/cli/editor_mask.go). newEditor
		// substitutes an empty tree when the config does not parse, so only
		// another editor implementation reaches this today. The guard does not
		// rest on that.
		serverLogger.Warn("cli show: the session has no tree to mask, answering nothing",
			"user", username, "schema", m.schema != nil)
		return ""
	}

	// A path that resolves to nothing renders nothing, which is what the web CLI
	// terminal answers for the same input. DisplayContentAtPath rendered the
	// whole configuration there, so a mistyped path dumped every section.
	return serializeTreeAtPath(tree, m.schema, path)
}

// CopyListEntry copies a list entry in the user's working tree; dst is the
// destination address as tokens.
func (m *EditorManager) CopyListEntry(username string, parentPath []string, listName, srcKey string, dst []string) error {
	us, err := m.GetOrCreate(username)
	if err != nil {
		return err
	}

	us.mu.Lock()
	defer us.mu.Unlock()

	return us.editor.CopyListEntry(parentPath, listName, srcKey, dst)
}

// ApplyActivation deactivates (activate false) or activates the node a token
// path names in the user's working tree, through the dispatch the SSH editor
// runs, and returns the status line it prints.
func (m *EditorManager) ApplyActivation(username string, fullPath []string, activate bool) (string, error) {
	us, err := m.GetOrCreate(username)
	if err != nil {
		return "", err
	}

	us.mu.Lock()
	defer us.mu.Unlock()

	return us.editor.ApplyActivation(fullPath, activate)
}

// SaveDraft saves the user's pending changes to the draft file.
func (m *EditorManager) SaveDraft(username string) error {
	us, err := m.GetOrCreate(username)
	if err != nil {
		return err
	}

	us.mu.Lock()
	defer us.mu.Unlock()

	return us.editor.SaveDraft()
}

// ListBackups returns the available config backups.
func (m *EditorManager) ListBackups(username string) ([]contract.BackupInfo, error) {
	us, err := m.GetOrCreate(username)
	if err != nil {
		return nil, err
	}

	us.mu.Lock()
	defer us.mu.Unlock()

	return us.editor.ListBackups()
}

// Rollback restores a backup by path.
func (m *EditorManager) Rollback(username, backupPath string) error {
	us, err := m.GetOrCreate(username)
	if err != nil {
		return err
	}

	us.mu.Lock()
	defer us.mu.Unlock()

	return us.editor.Rollback(backupPath)
}

// ActiveSessions returns a summary of active web editing sessions.
// Each entry is formatted as "user@web%timestamp - N pending changes".
func (m *EditorManager) ActiveSessions() []string {
	m.mu.RLock()
	defer m.mu.RUnlock()

	result := make([]string, 0, len(m.sessions))
	for _, us := range m.sessions {
		us.mu.Lock()
		sid := us.editor.SessionID()
		count := 0
		if sid != "" {
			count = len(us.editor.PendingChanges(sid))
		}
		us.mu.Unlock()

		changeWord := configWordChanges
		if count == 1 {
			changeWord = "change"
		}
		var bLine textbuf.Buffer
		result = append(result, bLine.Reset().Str(sid).Str(" - ").Int(int64(count)).Str(" pending ").Str(changeWord).String())
	}
	return result
}

const (
	webEditorEvictEventSource  = "web-editor"
	webEditorEvictEventSubject = "evict-discard"
	webEditorEvictEventFix     = webShowDoctorCommand
	webEditorEvictEventMsg     = "failed to discard candidate configuration while evicting an idle web editor session; session slot was freed"
)

// evictInactive removes sessions with lastActivity older than idleTimeout.
// Caller MUST hold m.mu in write mode.
func (m *EditorManager) evictInactive() {
	cutoff := time.Now().Add(-m.idleTimeout)
	for name, us := range m.sessions {
		if us.lastActivity.Before(cutoff) {
			us.mu.Lock()
			if discardErr := us.editor.Discard(); discardErr != nil {
				report.RaiseErrorFixOnce(webEditorEvictEventSource, codeDoctorWebEditorEvictDiscardFailed, webEditorEvictEventSubject,
					webEditorEvictEventMsg, webEditorEvictEventFix, time.Minute)
				serverLogger.Warn(webEditorEvictEventMsg,
					"code", codeDoctorWebEditorEvictDiscardFailed,
					"fix", webEditorEvictEventFix,
					"user", name,
					"error", discardErr)
			}
			us.mu.Unlock()
			delete(m.sessions, name)
		}
	}
}
