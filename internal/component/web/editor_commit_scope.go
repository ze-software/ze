// Design: docs/architecture/web-interface.md -- how the mount of another configuration file commits
// Overview: editor_commit_window.go -- runCommitFrom, the one path of every web commit
// Related: editor_mount_file.go -- the mount that claims its manager for a file
// Related: ../../core/sourceaccess/commit_guard.go -- the origins of a commit

package web

import (
	"errors"

	"github.com/ze-software/ze/internal/component/cli/contract"
	"github.com/ze-software/ze/internal/component/config/confirm"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/sourceaccess"
)

// CommitScope runs one commit of account. It MUST call commit exactly once, on
// its own goroutine and before it returns, unless it refuses the commit by an
// error of its own. That error MUST be an operator error (opererr), because the
// operator reads it. The scope MUST be safe for concurrent use: two accounts
// can commit at the same time.
//
// commit answers the content it wrote, which is the whole file as it is stored.
// A scope that records the version MUST take it from that content. The stored
// file can already hold the commit of another account.
//
// An error of commit means that the file is not known to have changed: a
// refusal, a conflict, nothing to commit, or a store that failed. A store can
// fail after it wrote the file, and the error does not say so. The scope
// returns the error of commit.
//
// An error the scope returns after commit answered none cannot undo the change,
// so the operator reads it as a warning on a commit that applied.
type CommitScope func(account string, commit func() (written string, err error)) error

// commitScopeDefectFix is the fix of a refusal that only a defect of Ze causes.
const commitScopeDefectFix = "run ze request support archive and send it with this message to the Ze project"

// errCommitScopeRepeated is what a CommitScope gets when it calls commit again.
var errCommitScopeRepeated = opererr.New("A second run of the same commit was refused.",
	"BUG: the commit scope of this configuration file ran one commit twice. The second run changed nothing. The first one decides whether your changes were committed.",
	commitScopeDefectFix)

// SetCommitScope puts scope around every commit of this manager, a forced one
// included. The hub's own editor has none. The manager of another file MUST
// have one before its mount is built.
func (m *EditorManager) SetCommitScope(scope CommitScope) {
	m.mu.Lock()
	m.commitScope = scope
	m.mu.Unlock()
}

// hasCommitScope reports whether SetCommitScope gave the manager a scope.
func (m *EditorManager) hasCommitScope() bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.commitScope != nil
}

// hasHubCommitPart reports whether the manager holds a part that belongs to the
// commits of the hub's own configuration: a commit hook, the live verify hook
// or the confirmed-commit window.
func (m *EditorManager) hasHubCommitPart() bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.commitHook != nil || m.commitOriginHook != nil || m.liveVerifyHook != nil || m.confirmWindow != nil
}

// inCommitScope runs commit in the scope of the manager, or as it is when there
// is none. err is why nothing was committed: the commit's own error, whatever
// the scope made of it, or the scope's when it did not run the commit. warning
// is what the scope answered after a commit that applied.
func (m *EditorManager) inCommitScope(account string, commit func() (string, error)) (warning, err error) {
	m.mu.RLock()
	scope := m.commitScope
	m.mu.RUnlock()
	if scope == nil {
		_, err := commit()
		return nil, err
	}
	// The scope records the account, so it never sees one that cannot commit.
	if err := validateEditorUsername(account); err != nil {
		return nil, err
	}
	ran := false
	// This stays the answer when the commit panics and the scope recovers.
	var commitErr error = opererr.New("The commit did not finish.",
		"BUG: the commit stopped before it answered, so Ze does not know whether the configuration file changed.",
		"Open "+m.address(showPathPrefix)+" and read the committed configuration before you commit again. Then "+commitScopeDefectFix)
	scopeErr := scope(account, func() (string, error) {
		if ran {
			return "", errCommitScopeRepeated
		}
		ran = true
		var written string
		written, commitErr = commit()
		return written, commitErr
	})
	if !ran {
		if scopeErr != nil {
			return nil, scopeErr
		}
		return nil, opererr.New("Your changes were not committed.",
			"BUG: the commit scope of this configuration file did not run the commit. Your pending changes are kept.",
			commitScopeDefectFix)
	}
	if commitErr != nil {
		if !errors.Is(scopeErr, commitErr) {
			serverLogger.Warn("commit scope lost the error of a refused commit", "code", diagnostic.CodeDoctorInternalDefect,
				"fix", commitScopeDefectFix, "user", account, "commit-error", commitErr, "scope-error", scopeErr)
		}
		return nil, commitErr
	}
	return scopeErr, nil
}

// claimFile claims the manager for the mount of file at prefix, as claim does.
// From then on its commits are those of a file that this server does not run.
func (m *EditorManager) claimFile(prefix, file string) {
	served := m.claimed
	m.claim(prefix)
	if !served {
		m.file = file
	}
}

// commitOrigin answers who commits, for the lockout check and for the daemon's
// verification. A commit and a verify of one request both take it from here.
//
// A file that this server does not run cannot lock the operator out of this
// server, whatever its access lists say, so its commits have the origin of a
// local session. The hub's own configuration takes the address of the request.
func (m *EditorManager) commitOrigin(username string, req contract.CommitRequest, window *confirm.Window, remoteAddr, localAddr, networkInstance string) sourceaccess.CommitOrigin {
	if m.file != "" {
		return sourceaccess.LocalCommitOrigin().WithForce(req.Force)
	}
	return sourceaccess.RemoteCommitOrigin(
		sourceaccess.SurfaceWeb,
		username,
		remoteAddr,
		req.Action == contract.CommitConfirmed,
		window != nil && m.store != nil,
	).WithLocalAddr(localAddr).WithNetworkInstance(networkInstance).WithForce(req.Force)
}

// rollbackRefusal refuses the actions of a commit with automatic rollback on a
// file that this server does not run, and answers nil for every other request.
// The confirmed-commit window puts back the hub's own configuration alone. A
// monitored commit gets the refusal of every web session (cli.WindowCommit.Run),
// with the one commit that works on such a file.
func (m *EditorManager) rollbackRefusal(req contract.CommitRequest) error {
	if m.file == "" {
		return nil
	}
	switch req.Action {
	case contract.CommitConfirmed, contract.CommitAccept, contract.CommitAbort:
		return opererr.New("The configuration file "+m.file+" has no commit with automatic rollback.",
			"This server does not run that configuration, and the other configuration puts nothing back by itself. Nothing was changed.",
			"Commit with no rollback time. To go back later, open "+m.address(showPathPrefix)+
				", restore a saved revision from its history and commit it")
	case contract.CommitMonitored:
		return contract.NoHeartbeat(contract.CommitNow)
	case contract.CommitNow, contract.CommitVerify, contract.CommitActionUnspecified:
		return nil
	}
	panic("BUG: unknown commit action")
}
