// Design: docs/architecture/core-design.md -- component boundaries (cli/contract)
//
// Package contract defines interfaces and types for the cli component's
// consumers (ssh, web, api) without depending on cli's concrete implementation.
// cli implements these interfaces; hub injects concrete instances at startup.
//
// This package has zero imports from internal/component/* to ensure it is
// a true leaf dependency that any component can import safely.
package contract

import (
	"context"
	"strings"
	"time"
)

// LoginWarning holds a warning message for the SSH login banner.
type LoginWarning struct {
	Message string
	Command string
}

// EditSession identifies a concurrent editing session.
type EditSession struct {
	User      string
	Origin    string
	ID        string
	StartTime string
}

// Completion represents a single completion suggestion.
//
// ShortHelp is the one-line summary the menu row shows. Description is the long
// explanation the ? box shows, and it is empty when the node declares none. The
// two texts are declared separately, in the ze:help extension and the YANG
// description statement, and neither is derived from the other.
//
// Suggested marks a schema-suggested candidate whose ShortHelp carries a
// per-value comment from DescribeFn rather than a generic label or command
// summary. When it is the sole remaining candidate, interactive surfaces show
// it with its comment on the first Tab and apply it on the next Tab or Enter.
type Completion struct {
	Text        string
	ShortHelp   string
	Description string
	InsertText  string
	Type        string
	Group       string
	Suggested   bool
}

// CompletionResult holds the candidates returned by a command completer
// alongside whether live suggestions await an explicit request and the trailing
// byte count of the input a candidate replaces on insertion.
type CompletionResult struct {
	Candidates []Completion
	Pending    bool
	TailBytes  int
}

// CheckedCommandCompleter distinguishes explicit requests (Tab / '?') from
// typing-time completion so on-request producers are never queried on keystrokes.
type CheckedCommandCompleter interface {
	CompleteCheckedResult(input string) (CompletionResult, error)
	CompleteTypingResult(input string) (CompletionResult, error)
}

// ConflictType distinguishes live vs stale conflicts.
type ConflictType int

const (
	// ConflictLive means another session has a pending change at the same path.
	ConflictLive ConflictType = iota
	// ConflictStale means the committed value changed since this session started.
	ConflictStale
)

// Conflict represents a merge conflict in a config commit.
type Conflict struct {
	Path          string
	Type          ConflictType
	MyValue       string
	OtherUser     string
	OtherValue    string
	PreviousValue string
	// Fix names the commands that resolve this conflict, as the user of the
	// session types them, and says what each does. A session commit sets it on
	// every conflict. Setting the contested value again resolves none. A delta
	// commit has no such commands and leaves it empty for a whole leaf and for
	// a rename.
	Fix string

	// The editor (package cli) fills the fields below. The terminal and the web
	// print them.

	// Problem says why the change is refused, as one sentence with no
	// "commit refused: " in front.
	Problem string
	// Changes lists what the other side changed, as the lines
	// cli.RenderPendingChanges writes. They are already masked, and the editor
	// MUST NOT store a raw secret here. Empty means there is nothing to list,
	// and Problem then says why.
	Changes string
	// Unforceable marks a conflict that `commit now force` does not pass: the
	// change no longer fits the committed configuration.
	Unforceable bool
}

const conflictErrorFallback = "configuration commit conflict"

// ConflictError is returned when a delta commit detects one or more
// conflicts against the latest committed configuration.
type ConflictError struct {
	Conflicts []Conflict
}

// Error summarizes the conflicting paths for diagnostics and callers that do
// not format a surface-specific operator error.
func (e *ConflictError) Error() string {
	if e == nil {
		return conflictErrorFallback
	}
	if len(e.Conflicts) == 0 {
		return conflictErrorFallback
	}
	paths := make([]string, 0, len(e.Conflicts))
	for _, c := range e.Conflicts {
		if c.Path != "" {
			paths = append(paths, c.Path)
		}
	}
	if len(paths) == 0 {
		return conflictErrorFallback
	}
	return conflictErrorFallback + " on " + strings.Join(paths, ", ")
}

// CommitResult holds the outcome of a config commit.
type CommitResult struct {
	Conflicts []Conflict
	Applied   int
	// Warnings holds the advisory lines the commit produced, in the order it
	// produced them: a tree migration that could not run, and a password the
	// weakness policy judged weak (internal/component/config/password_strength.go).
	// Every one of them is advisory by construction. The commit that carries a
	// warning SUCCEEDED, so a caller displays them and never treats one as a
	// failure.
	Warnings []string
}

// MonitorSession represents an active streaming monitor. EventChan carries
// the lines the monitor's own streaming handler wrote, already rendered by
// the daemon, and is closed when the stream ends.
// When RenderFunc is set, the TUI renders full-screen (alt-screen)
// instead of appending events to the scrollback viewport. The width
// RenderFunc receives is the column count its lines may fill, already less
// the margin the TUI draws to their left, so a line of exactly that width
// fits the terminal.
type MonitorSession struct {
	EventChan  <-chan string
	Cancel     context.CancelFunc
	RenderFunc func(width, height int) string
}

// MonitorFactory starts the monitor a typed streaming line names, its pipe
// chain included, under the session's identity: the daemon reads, accounts,
// authorizes and looks the line up as the SSH exec stream does, then runs
// the streaming handler registered for that command with its validated
// arguments and declared operations. A line it refuses starts no session and
// is the error.
type MonitorFactory func(ctx context.Context, line string) (*MonitorSession, error)

// LiveViewAdmission admits a typed line that opens a registered live view
// (the BGP dashboard, the ping and traceroute views) under the session's
// identity, as MonitorFactory admits a stream line: the daemon reads,
// accounts, authorizes and looks the line up as the SSH exec stream does, and
// starts nothing. A line it refuses opens no view and is the error, its
// accounting interval already closed. An admitted line answers end, which the
// caller MUST call once when the view ends, to close the accounting interval
// the admission opened.
type LiveViewAdmission func(ctx context.Context, line string) (end func(), err error)

// DashboardFactory creates a dashboard poller function.
type DashboardFactory func() (func() (string, error), error)

// LoginWarningsFunc returns login warnings for the SSH banner.
type LoginWarningsFunc func() []LoginWarning

// SessionChange represents a single tracked change in an editing session.
type SessionChange struct {
	Path     string
	Previous string
	Value    string
}

// PendingChangeKind identifies the operator-visible change type.
type PendingChangeKind string

// enumeration: exempt (these are the pending-change kinds the editor shows an operator, not the CLI verb vocabulary)
const (
	PendingChangeSet        PendingChangeKind = "set"
	PendingChangeDelete     PendingChangeKind = "delete"
	PendingChangeRename     PendingChangeKind = "rename"
	PendingChangeDeactivate PendingChangeKind = "deactivate"
	PendingChangeActivate   PendingChangeKind = "activate"
	PendingChangeCopy       PendingChangeKind = "copy"
	PendingChangeInsert     PendingChangeKind = "insert"
)

// PendingChange is the unified pending-change view used by web diff/count UI.
// The editor MUST encode Path, OldPath and NewPath with the configuration path
// quote codec. Consumers MUST decode that codec before using token boundaries.
// Member is set for leaf-list member operations (one member added, removed,
// deactivated, or activated).
type PendingChange struct {
	// User is the exact metadata owner. Adapters MUST preserve it for audit selection.
	User     string
	Kind     PendingChangeKind
	Path     string
	Previous string
	Value    string
	OldPath  string
	NewPath  string
	Member   string
}

// BackupInfo describes one config backup entry.
type BackupInfo struct {
	Path      string
	Timestamp string
}

// ConfigCommandRequest is one editor command supplied by a non-terminal
// transport. Content is nil until a browser supplies a selected file or paste;
// a filename in Line never grants access to the daemon's filesystem.
type ConfigCommandRequest struct {
	Line      string
	Path      []string
	Operator  []string
	Content   *string
	ShowHints bool
}

// ConfigCommandResult holds the same editor output and preferences the TUI
// uses. Input is "file" or "terminal" when the transport must collect content.
type ConfigCommandResult struct {
	Path      []string
	Navigated bool
	Output    string
	Feedback  string
	Input     string
	ShowHints bool
}

// Editor provides config editing operations for the web UI.
// Implemented by cli.Editor; consumed by web's EditorManager.
// Every command the SSH CLI supports must be callable through this interface
// so both CLIs share the same code path.
type Editor interface {
	ExecuteConfigCommand(ConfigCommandRequest) (ConfigCommandResult, error)
	// SetSession assigns identity. The caller MUST finish ResumeSession before
	// publishing this editor for requests.
	SetSession(s EditSession)
	// ResumeSession MUST follow SetSession. An error keeps the editor private,
	// but for the refusal over a saved draft that cannot be read: the editor can
	// then be used, and its owner MUST tell the user (cli.IsUnreadableDraft).
	ResumeSession() error
	SessionID() string
	CreateEntry(path []string) error
	SetValue(path []string, key, value string) error
	DeleteValue(path []string, key string) error
	// DeleteByPath deletes whatever the schema says lives at fullPath: a leaf,
	// a leaf-list member, a container, a whole list, or one list entry. Callers
	// that hold a full path MUST prefer it over DeleteValue, which can only
	// remove a scalar leaf and silently no-ops on everything else.
	DeleteByPath(fullPath []string) error
	// ApplyEdits applies edits in their order, all or nothing, each recorded as
	// SetValue or DeleteByPath records it. An error leaves the candidate as it was.
	ApplyEdits(edits []Edit) error
	// RenameListEntry and CopyListEntry move the entry stored under oldKey
	// (srcKey) to the destination address dst, as tokens. Only the first key
	// value may change: a multi-leaf key's other key leaves carry over, and a
	// destination that changes one, or equals the source, is refused.
	RenameListEntry(parentPath []string, listName, oldKey string, dst []string) error
	CopyListEntry(parentPath []string, listName, srcKey string, dst []string) error
	// ApplyActivation deactivates (activate false) or activates the node a
	// token path names (leaf-list value, leaf, container or list entry) and
	// returns the status line the SSH editor prints.
	ApplyActivation(fullPath []string, activate bool) (string, error)
	CommitSession() (*CommitResult, error)
	CommitSessionCandidate(stamp time.Time) (*CommitResult, string, error)
	// CommitSessionForce and CommitSessionCandidateForce are the two commits
	// above for `commit now force`: a LIVE or STALE conflict applies, and the
	// other users' overridden changes are discarded with a notice to them.
	CommitSessionForce() (*CommitResult, error)
	CommitSessionCandidateForce(stamp time.Time) (*CommitResult, string, error)
	// MarkCommittedContent moves the editor to the committed content. The
	// commit has landed either way: an error names what its cleanup could not
	// do, and the caller MUST report it beside the success, never as a failure.
	MarkCommittedContent(content string) error
	// SettleFailedCommit judges the candidate this session staged when the
	// daemon answered cause, and clears it. The caller MUST call it once after
	// such an answer and MUST NOT clear the candidate itself. A nil error says
	// the configuration was published all the same: the caller MUST go on as
	// after a success and report warning. Otherwise err is the failure to report.
	SettleFailedCommit(cause error) (warning string, err error)
	// UnfinishedCommitNotice says that an earlier commit of this account and
	// origin did not finish, and what the user can run. Empty means none.
	UnfinishedCommitNotice() string
	// VerifySession validates the session's view and writes nothing: the
	// web editor's `commit verify`.
	VerifySession() error
	// RefreshCommittedView rebuilds the session's view over the committed
	// config, after the daemon's confirmed-commit window reverted it. For an
	// editor that may create its configuration it also accepts the file as it
	// is now, for changes started over another state of it (created or removed
	// since, or both). After such a refused commit the caller MUST have the
	// operator accept the file first, and MUST draw the review from the
	// accepted file, after this call.
	RefreshCommittedView() error
	// PendingDiscardNotice returns what this session has not yet shown of
	// what other users' forced commits discarded from this user's changes,
	// and the stamp it runs through; empty means there is no notice.
	// AckDiscardNotice MUST follow once the notice reached the user: it marks
	// it shown and rebuilds the view without the discarded values. Until then
	// the notice is offered again.
	PendingDiscardNotice() (notice string, through int64)
	AckDiscardNotice(through int64) error
	// OriginalContent and WorkingContent are the committed config and the
	// session's view.
	OriginalContent() string
	WorkingContent() string
	// CommitCandidate answers the text that a commit's validation judges against
	// OriginalContent (AC-29). It refuses as the commit would beside an earlier
	// one that still runs or, unless force is set, did not finish. The caller
	// MUST call it before it validates, with the force of its commit, and MUST
	// read OriginalContent after it.
	CommitCandidate(force bool) (string, error)
	Discard() error
	// DiscardSessionPath drops this session's changes at or under path. A path that
	// has none is no error.
	DiscardSessionPath(path []string) error
	DiscardOtherSession(sessionID string) error
	// DiscardPending runs any form of discard. A discard that would take the
	// pending changes of others answers a *DiscardQuestion and changes nothing.
	// The request with Force set confirms it. warning is empty, or what a discard
	// that happened could not finish. A path at which the session has no change
	// answers ErrNothingDiscarded.
	DiscardPending(request DiscardRequest) (warning string, err error)
	// Diff is the line diff between the committed config and the working
	// config, with every secret leaf masked. It names a secret whose value
	// moved, and it publishes neither value.
	Diff() string
	// PendingReview renders this session's intent against current committed
	// values without changing candidate or conflict metadata. Callers MUST
	// serialize editor access and stop the operation on a snapshot failure.
	PendingReview(path []string) (string, error)
	SaveDraft() error
	SetPreCommitValidate(fn func(candidate string) error)
	ListBackups() ([]BackupInfo, error)
	Rollback(backupPath string) error
	// Tree returns the parsed config tree (concrete *config.Tree).
	// Returned as any to avoid contract importing config.
	Tree() any
	ContentAtPath(path []string) string
	// DisplayContentAtPath is ContentAtPath with every secret leaf masked for
	// display, through config.MaskSecrets. config.LeafHoldsSecret is the one
	// predicate that says which leaf that is. ContentAtPath stays unmasked for
	// validation and persistence.
	DisplayContentAtPath(path []string) string
	OriginalContentAtPath(path []string) string
	Dirty() bool
	SessionChanges(sessionID string) []SessionChange
	PendingChanges(sessionID string) []PendingChange
	// PendingDiscardChanges reads the exact account and origin's intent without
	// assigning or resuming an editing session. Read and parse failures refuse
	// the snapshot; callers MUST stop discard before mutation or audit recording.
	PendingDiscardChanges(username, origin string) ([]PendingChange, error)
	ActiveSessions() []string
}

// EditorFactory creates a new Editor backed by storage.
// store and configPath are the backing storage and config file path.
type EditorFactory func(store any, configPath string) (Editor, error)

// EditSessionFactory creates a new EditSession for the given user and origin.
type EditSessionFactory func(username, origin string) EditSession
