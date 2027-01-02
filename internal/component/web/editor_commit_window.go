// Design: docs/guide/config-editor.md -- Commit Confirmed: the daemon owns the window
// Overview: editor.go -- EditorManager, the per-user editors
// Related: editor_commit_scope.go -- the origin and the scope of a commit, and what another file refuses
// Related: cli_terminal.go -- the terminal and CLI bar commit verbs
// Related: ../cli/commit_window.go -- WindowCommit, the path the SSH editor shares

package web

import (
	"errors"
	"fmt"
	"io/fs"

	"github.com/ze-software/ze/internal/component/cli"
	"github.com/ze-software/ze/internal/component/cli/contract"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/confirm"
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/core/sourceaccess"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// The answers a web commit subcommand gives when it changed something.
const (
	webCommitVerified = "commit verify: the candidate is valid; nothing was applied"
)

// SetConfirmWindow gives the manager the daemon's confirmed-commit window,
// the one the SSH session editors use. The getter is read at each commit, so
// a manager built before the daemon finished starting still finds it. With no
// getter, or a getter that answers nil, `commit now` applies directly and the
// window subcommands are refused, as for an SSH editor with no daemon.
func (m *EditorManager) SetConfirmWindow(window func() *confirm.Window) {
	m.mu.Lock()
	m.confirmWindow = window
	m.mu.Unlock()
}

// daemonWindow returns the daemon's window, or nil when there is none. The
// window holds a commit of the hub's own configuration, so a manager of another
// file has none, even when SetConfirmWindow gave it one.
func (m *EditorManager) daemonWindow() *confirm.Window {
	if m.file != "" {
		return nil
	}
	m.mu.RLock()
	window := m.confirmWindow
	m.mu.RUnlock()
	if window == nil {
		return nil
	}
	return window()
}

// webCommitAnswer is what one commit subcommand answered: the conflicts that
// refused a commit, the validation refusal that blocked it, or the line to
// show. A refusal is a failed commit, so a caller shows it as an error and
// never as the answer to a commit that happened.
type webCommitAnswer struct {
	conflicts   []contract.Conflict
	refusal     string
	message     string
	applied     bool // the subcommand changed the config or the window
	hasWarnings bool // message includes advisories on the applied subcommand
}

// runCommit runs one parsed commit subcommand for username at the config root
// with no HTTP peer address. Callers serving an HTTP request use runCommitFrom
// so the management commit lockout guard receives r.RemoteAddr.
func (m *EditorManager) runCommit(username string, req contract.CommitRequest) (webCommitAnswer, error) {
	return m.runCommitFrom(username, req, nil, "", "", "")
}

// runCommitFrom runs one parsed commit subcommand for username carrying the
// current committing HTTP request's trusted peer address (r.RemoteAddr, never
// a client header or creator address) and the address of this router that it
// reached (sourceaccess.HTTPLocalAddr). Every subcommand but verify goes
// through cli.WindowCommit, the path the SSH session editor takes, so the
// window's owner rules apply to a web user unchanged. A commit is judged by
// the SSH editor's validation and refused with its words (cli.CommitRefusal):
// a warning blocks unless force, an error or a missing setting the daemon needs
// always does. The commit is in flight
// for WindowNotices until its answer has updated username's watch, so the
// notices never misreport the user's own commit. operator is the editor
// position the commit was typed at, the one its refusal's fixes are framed for
// (cli.CommitRefusal); a caller that holds no position (the commit modal,
// CommitNow) passes nil and gets the root form.
//
// Every commit runs in the scope of the manager (SetCommitScope). A manager of
// another file refuses the actions of an automatic rollback (rollbackRefusal).
// A browser has no heartbeat, so cli.WindowCommit refuses `commit monitored`.
func (m *EditorManager) runCommitFrom(username string, req contract.CommitRequest, operator []string, remoteAddr, localAddr, networkInstance string) (webCommitAnswer, error) {
	if req.Action == contract.CommitVerify {
		return m.verifyCommitFrom(username, operator, remoteAddr, localAddr, networkInstance)
	}
	if err := m.rollbackRefusal(req); err != nil {
		return webCommitAnswer{}, err
	}
	m.beginWindowCommit(username)
	defer m.endWindowCommit(username)
	window := m.daemonWindow()
	commit := cli.WindowCommit{Window: window, User: username, Store: m.store, ConfigPath: m.configPath}
	origin := m.commitOrigin(username, req, window, remoteAddr, localAddr, networkInstance)
	forced := contract.ForcedCommand(req)
	var refusal string
	var conflicts []contract.Conflict
	var skipped int
	check := func(ed contract.Editor) error {
		_, validation, err := m.validateTransition(ed, req.Force)
		if err != nil {
			if conflicts = cli.RefusedConflicts(err); len(conflicts) > 0 {
				return cli.ErrCommitNotApplied
			}
			return err
		}
		if text, blocked := cli.CommitRefusal(validation, req.Force, forced, operator); blocked {
			refusal = text
			return cli.ErrCommitNotApplied
		}
		skipped = len(validation.Warnings)
		return nil
	}
	var result *contract.CommitResult
	var written string
	apply := func() error {
		answer, content, err := m.commitWithOrigin(username, req.Force, origin, check)
		result = answer
		if err != nil {
			return err
		}
		if len(answer.Conflicts) > 0 {
			return cli.ErrCommitNotApplied
		}
		if answer.Applied == 0 {
			return cli.ErrCommitNotApplied
		}
		written = content
		return nil
	}
	scopeWarning, err := m.inCommitScope(username, func() (string, error) {
		err := commit.Run(req, apply)
		return written, err
	})
	if errors.Is(err, cli.ErrCommitNotApplied) {
		if refusal != "" {
			return webCommitAnswer{refusal: refusal}, nil
		}
		if len(conflicts) > 0 {
			return webCommitAnswer{conflicts: conflicts}, nil
		}
		return notAppliedAnswer(req, result), nil
	}
	// An answer wrapping confirm.ErrDeadlineNotRecorded is a commit that
	// applied with its window counting down: it is answered as one, with
	// the error as a warning naming what the owner may do.
	if err != nil {
		if !errors.Is(err, confirm.ErrDeadlineNotRecorded) {
			return webCommitAnswer{}, err
		}
	}
	answer := m.appliedAnswer(username, req)
	answer.applied = true
	answer.hasWarnings = skipped > 0
	answer.message = cli.WithSkippedWarnings(forced, skipped, answer.message)
	// The SSH editor's words for what the applied commit warns of, a forced
	// commit's failed discard and an unrecorded deadline among them.
	var tb textbuf.Buffer
	tb.Str(answer.message)
	if result != nil {
		cli.AppendCommitWarnings(&tb, result.Warnings)
		if len(result.Warnings) > 0 {
			answer.hasWarnings = true
		}
	}
	if err != nil {
		answer.hasWarnings = true
		cli.AppendCommitWarnings(&tb, []string{err.Error()})
	}
	if scopeWarning != nil {
		answer.hasWarnings = true
		cli.AppendCommitWarnings(&tb, []string{scopeWarning.Error()})
	}
	answer.message = tb.String()
	return answer, nil
}

// CommitNow commits username's changes as the "Review & Commit" button does:
// `commit now` through runCommit, the daemon window and the SSH editor's
// validation included. It answers the line shown, and an error naming why
// when nothing was applied. It holds no editor position, so a refusal's fixes
// are the root form.
func (m *EditorManager) CommitNow(username string) (string, error) {
	req := contract.CommitRequest{Action: contract.CommitNow}
	answer, err := m.runCommit(username, req)
	if err != nil {
		return "", err
	}
	if answer.refusal != "" {
		return "", errors.New(answer.refusal)
	}
	if len(answer.conflicts) > 0 {
		return "", errors.New(cli.ConflictsText(terminalConflictsHeading, answer.conflicts))
	}
	if !answer.applied {
		return "", errors.New(answer.message)
	}
	return answer.message, nil
}

// validateTransition runs the validation the SSH editor's commit runs over
// ed's transition from the committed config to what a commit with force would
// publish (AC-29), and answers that text too. The error is a refusal over an
// earlier commit of the user or a question of the commit
// (contract.Editor.CommitCandidate), which comes before any validation. The
// validator loads the YANG modules, so it is built once, at the first commit;
// it is not safe for concurrent use, so one validation runs at a time.
func (m *EditorManager) validateTransition(ed contract.Editor, force bool) (candidate string, result cli.ConfigValidationResult, err error) {
	candidate, err = ed.CommitCandidate(force)
	if err != nil {
		return "", cli.ConfigValidationResult{}, err
	}
	m.validatorOnce.Do(func() {
		m.validator, m.validatorErr = cli.NewConfigValidator()
		if m.validator != nil {
			m.validator.SetValidationContext(config.DaemonValidationContext(m.store != nil))
		}
	})
	if m.validatorErr != nil {
		return "", cli.ConfigValidationResult{}, m.validatorErr
	}
	m.validateMu.Lock()
	defer m.validateMu.Unlock()
	return candidate, m.validator.ValidateTransition(ed.OriginalContent(), candidate), nil
}

// notAppliedAnswer is the answer to a commit that did not happen: its
// conflicts, or that nothing was pending, in the words the SSH editor uses
// (AC-29), never a success.
func notAppliedAnswer(req contract.CommitRequest, result *contract.CommitResult) webCommitAnswer {
	if result != nil && len(result.Conflicts) > 0 {
		return webCommitAnswer{conflicts: result.Conflicts}
	}
	return webCommitAnswer{message: contract.NothingToCommit(req)}
}

// appliedAnswer is the line a subcommand that succeeded shows. An abort also
// rebuilds the user's view over the restored config. Each records what it
// did to the window in username's watch (WindowNotices).
func (m *EditorManager) appliedAnswer(username string, req contract.CommitRequest) webCommitAnswer {
	switch req.Action {
	case contract.CommitNow:
		return webCommitAnswer{message: terminalOutputCommitSuccessful}
	case contract.CommitConfirmed:
		if window := m.daemonWindow(); window != nil {
			m.setWindowWatch(username, cli.WatchWindow(window))
		}
		var tb textbuf.Buffer
		return webCommitAnswer{message: tb.Str(terminalOutputCommitSuccessful).Str(". ").
			Str(contract.ConfirmWithin(int64(req.Seconds))).String()}
	case contract.CommitAccept:
		m.setWindowWatch(username, nil)
		return webCommitAnswer{message: contract.CommitAccepted}
	case contract.CommitAbort:
		m.setWindowWatch(username, nil)
		if err := m.refreshCommittedView(username); err != nil {
			var tb textbuf.Buffer
			return webCommitAnswer{message: tb.Str(contract.CommitAborted).Str(" (view not refreshed: ").Err(err).Byte(')').String()}
		}
		return webCommitAnswer{message: contract.CommitAborted}
	case contract.CommitMonitored:
		panic("BUG: a web session has no heartbeat, so it never applies a monitored commit")
	case contract.CommitVerify, contract.CommitActionUnspecified:
		panic("BUG: commit verify and an empty action never reach the window")
	}
	panic("BUG: unknown commit action")
}

// verifyCommitFrom answers what `commit now` would answer, and applies nothing
// (AC-8, AC-26). It runs the checks of that commit over the text the commit would
// publish: the questions, the validation of the SSH editor, the validator of the
// editor, and the lockout check. The live verify of the daemon, when installed, gets
// the same text before the last one, so when both refuse, the answer is that of the
// daemon, where the commit gives the lockout. The view MUST NOT be judged in place of
// that text, because it can be older than the commit of a colleague.
//
// Two refusals of `commit now` are not checked here: the one beside an open
// confirmed commit, and the one of a first commit that would publish nothing.
func (m *EditorManager) verifyCommitFrom(username string, operator []string, remoteAddr, localAddr, networkInstance string) (webCommitAnswer, error) {
	us, err := m.GetOrCreate(username)
	if err != nil {
		return webCommitAnswer{}, err
	}
	us.mu.Lock()
	defer us.mu.Unlock()
	candidate, validation, err := m.validateTransition(us.editor, false)
	if err != nil {
		return refusedVerify(err)
	}
	forced := contract.ForcedCommand(contract.CommitRequest{Action: contract.CommitNow})
	if text, blocked := cli.CommitRefusal(validation, false, forced, operator); blocked {
		return webCommitAnswer{refusal: text}, nil
	}
	if err := us.editor.VerifySession(); err != nil {
		return refusedVerify(err)
	}
	origin := m.commitOrigin(username, contract.CommitRequest{Action: contract.CommitVerify}, m.daemonWindow(), remoteAddr, localAddr, networkInstance)
	m.mu.RLock()
	liveVerify := m.liveVerifyHook
	m.mu.RUnlock()
	// Standalone and web-only managers install no hook of a daemon.
	var warnings []rpc.VerifyWarning
	if liveVerify != nil {
		if warnings, err = liveVerify(origin, candidate); err != nil {
			return webCommitAnswer{}, err
		}
	}
	if err := m.checkLockout(us.editor, origin, candidate); err != nil {
		return webCommitAnswer{}, err
	}
	if len(warnings) == 0 {
		return webCommitAnswer{message: webCommitVerified}, nil
	}
	var b textbuf.Buffer
	b.Str("commit verify: nothing was applied; ").Int(int64(len(warnings))).Str(" warning(s)\n").
		Str(cli.FormatVerifyWarnings(warnings))
	return webCommitAnswer{message: b.String(), hasWarnings: true}, nil
}

// refusedVerify answers a check that refused `commit verify`: its conflicts, or
// the error as it is.
func refusedVerify(err error) (webCommitAnswer, error) {
	if conflicts := cli.RefusedConflicts(err); len(conflicts) > 0 {
		return webCommitAnswer{conflicts: conflicts}, nil
	}
	return webCommitAnswer{}, err
}

// checkLockout runs the management commit lockout guard for `commit verify`. It
// compares the configuration that is committed now with candidate, the text that
// a commit would publish, as the commit does under its own lock. Without a
// pending change a commit publishes nothing, so there is nothing to check.
func (m *EditorManager) checkLockout(ed contract.Editor, origin sourceaccess.CommitOrigin, candidate string) error {
	if !editorHasPendingChanges(ed) {
		return nil
	}
	previous := ed.OriginalContent()
	if m.store != nil {
		data, err := storage.ReadActiveConfig(m.store, m.configPath)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("reading committed config %s: %w", m.configPath, err)
		}
		previous = string(data) // Empty when this commit creates the configuration.
	}
	return config.CheckCommitLockoutContent(origin, m.schema, previous, candidate)
}

// refreshCommittedView rebuilds username's view after the window reverted
// the committed config. A user with no editor has no view to rebuild.
func (m *EditorManager) refreshCommittedView(username string) error {
	m.mu.RLock()
	us, ok := m.sessions[username]
	m.mu.RUnlock()
	// refuse-by-default: guards EditorManager.appliedAnswer -- a user with no editor has no view to rebuild
	if !ok {
		return nil
	}
	us.mu.Lock()
	defer us.mu.Unlock()
	return us.editor.RefreshCommittedView()
}
