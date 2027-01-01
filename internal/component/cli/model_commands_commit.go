// Design: docs/architecture/config/yang-config-design.md — commit, rollback, and discard lifecycle
// Overview: model_commands.go — command dispatch

package cli

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/ze-software/ze/internal/component/cli/contract"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/confirm"
	"github.com/ze-software/ze/internal/core/audit"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/sourceaccess"
	"github.com/ze-software/ze/internal/core/textbuf"
)

var (
	errUsageRollbackNumber = errors.New("usage: rollback <number>")
	// errRollbackInConfirmWindow refuses `rollback <N>` inside file mode's own
	// confirmed-commit window. The window's abort or timeout restores the
	// backup its first commit recorded, so a rollback written meanwhile would
	// be undone with no word. The daemon's window refuses the same rollback
	// (Editor.Rollback) and points its owner to the same fix.
	errRollbackInConfirmWindow = opererr.New("rollback refused while your confirmed commit is pending",
		"the commit's abort or timeout restores the configuration from before it and would undo the rollback; revert the commit first, then roll back",
		contract.CommitCommand(contract.CommitAbort))
	// errReloadDefect settles a commit whose reload a Ze defect stopped.
	errReloadDefect = errors.New("an internal Ze defect stopped the reload of the configuration")
)

func (m *Model) cmdHistory() (commandResult, error) {
	backups, err := m.editor.ListBackups()
	if err != nil {
		return commandResult{}, err
	}

	if len(backups) == 0 && !m.editor.HasDraft() {
		return commandResult{output: "No backups found"}, nil
	}

	var b textbuf.Buffer
	if m.editor.HasDraft() {
		b.Str("draft  (editing in progress)\n")
	}
	for i, backup := range backups {
		b.Int(int64(i + 1)).Str(". ").Str(backup.Timestamp.Format("2006-01-02 15:04:05")).Str("  ").Str(backup.Path).Byte('\n')
	}
	return commandResult{output: b.String()}, nil
}

func (m *Model) cmdRollback(args []string) (commandResult, error) {
	if len(args) != 1 {
		return commandResult{}, errUsageRollbackNumber
	}

	n, err := strconv.Atoi(args[0])
	if err != nil {
		return commandResult{}, fmt.Errorf("invalid backup number: %s", args[0])
	}

	// File mode keeps its window in this Model, not in a daemon, so the
	// editor's window check (Editor.Rollback) cannot see it. The window's own
	// abort and timeout revert through Editor.Rollback, never this command.
	if m.confirmTimerActive {
		return commandResult{}, errRollbackInConfirmWindow
	}

	backups, err := m.editor.ListBackups()
	if err != nil {
		return commandResult{}, err
	}

	if n < 1 || n > len(backups) {
		return commandResult{}, fmt.Errorf("backup %d not found (have %d backups)", n, len(backups))
	}

	if err := m.editor.Rollback(backups[n-1].Path); err != nil {
		return commandResult{}, err
	}
	m.searchCache = "" // tree changed, invalidate cached set-view
	var tb textbuf.Buffer
	m.recordConfigDiscard(tb.Str("rollback ").Str(backups[n-1].Path).String())

	return commandResult{
		statusMessage: tb.Reset().Str("Rolled back to ").Str(backups[n-1].Path).String(),
		refreshConfig: true,
		revalidate:    true,
	}, nil
}

// runValidation re-runs validation on current content.
// Validates hierarchical content (matching the viewport display format)
// so that line numbers align with what the user sees.
func (m *Model) runValidation() {
	if m.editor == nil {
		if m.editorBackend != nil {
			m.syncRemoteValidation()
		}
		return
	}
	if m.validator == nil {
		return
	}
	result := m.validator.Validate(m.editor.ContentAtPath(nil))
	m.validationErrors = result.Errors
	m.validationWarnings = slices.Concat(result.Warnings, m.editor.unknownLineIssues())
}

// scheduleValidation returns a command to trigger validation after debounce delay.
func (m *Model) scheduleValidation() tea.Cmd {
	if m.editor == nil {
		return nil
	}
	if m.mode == ModeOperational {
		return nil
	}
	m.validationID++
	id := m.validationID
	return m.tick(validationDebounce, validationTickMsg{id: id})
}

// cmdSave persists work-in-progress. In session mode, applies changes from the
// per-user change file to config.conf.draft, and adds what SaveNotice has. In non-session mode,
// writes a .edit snapshot.
func (m *Model) cmdSave() (commandResult, error) {
	if m.editor.HasSession() {
		if err := m.editor.SaveDraft(); err != nil {
			return commandResult{}, err
		}
		return commandResult{statusMessage: "Changes saved to draft", output: m.editor.SaveNotice()}, nil
	}
	if err := m.editor.saveEditState(); err != nil {
		return commandResult{}, err
	}
	return commandResult{statusMessage: "Configuration saved (snapshot)"}, nil
}

// commitNowForce is `commit now force`, spelled by the grammar.
var commitNowForce = contract.ForcedCommand(contract.CommitRequest{Action: contract.CommitNow, Force: true})

// cmdCommitRequest runs one parsed commit subcommand. A pending confirm window
// refuses `commit now` and a plain nested `commit confirmed`, because a commit
// inside the window would be reverted with it (AC-18, AC-23); the owner's
// nested `commit confirmed <seconds> force` is taken and restarts the window.
// Without a daemon window `commit monitored` is refused, because no heartbeat
// can watch the change.
// A session editor of the daemon's own config commits through the daemon's
// window (model_commit_window.go); file mode keeps its in-process countdown.
func (m *Model) cmdCommitRequest(req contract.CommitRequest) (commandResult, error) {
	if window := m.editor.daemonWindow(); window != nil {
		return m.cmdCommitWindowRequest(window, req)
	}
	switch req.Action {
	case contract.CommitNow:
		if m.confirmTimerActive {
			return commandResult{}, confirm.ErrPending
		}
		if m.editor.HasSession() {
			return m.cmdCommitSession(req.Force)
		}
		if req.Force {
			return m.cmdCommitForce()
		}
		return m.cmdCommit()
	case contract.CommitConfirmed:
		if m.editor.HasSession() {
			// An invalid candidate gets the same refusal on every editor.
			// The daemon requirement still protects a valid offline session.
			candidate, err := m.editor.CommitCandidate(req.Force)
			if err != nil {
				return conflictErrorRefusal(err)
			}
			result := m.validator.ValidateTransition(m.editor.OriginalContent(), candidate)
			if refusal, blocked := m.commitValidationRefusal(result, req.Force, contract.ForcedCommand(req)); blocked {
				return refusal, nil
			}
			return commandResult{}, errCommitConfirmedNeedsDaemon
		}
		if !m.confirmTimerActive {
			return m.cmdCommitConfirmed(req.Seconds, req.Force)
		}
		if !req.Force {
			return commandResult{}, confirm.ErrPending
		}
		return m.cmdCommitConfirmedNested(req.Seconds)
	case contract.CommitMonitored:
		// No daemon window runs this configuration, so no heartbeat can watch
		// it. Only file mode has a commit that reverts by itself.
		if m.editor.HasSession() {
			return commandResult{}, contract.NoHeartbeat(contract.CommitNow)
		}
		if !m.editor.HasHistory() {
			return commandResult{}, contract.NoHeartbeat(contract.CommitNow)
		}
		return commandResult{}, contract.NoHeartbeat(contract.CommitConfirmed)
	case contract.CommitAccept:
		return m.cmdConfirm()
	case contract.CommitAbort:
		return m.cmdAbort()
	case contract.CommitVerify:
		return m.cmdCommitVerify()
	case contract.CommitActionUnspecified:
		panic("BUG: commit request carries no action")
	}
	panic("BUG: unknown commit action")
}

// cmdCommitConfirmedNested takes the window owner's `commit confirmed <seconds>
// force` inside file mode's own window (AC-23): the new changes apply and the
// countdown restarts at <seconds>, but the revert target stays the backup the
// FIRST commit of the window recorded. The nested commit records its own
// backup, which holds the first commit's result, so taking it would make an
// abort or a timeout restore only half of what the window covers.
func (m *Model) cmdCommitConfirmedNested(seconds int) (commandResult, error) {
	result, err := m.cmdCommitConfirmed(seconds, true)
	if err != nil {
		return result, err
	}
	if result.setConfirmTimer {
		result.confirmBackupPath = m.confirmBackupPath
	}
	return result, nil
}

// cmdCommitVerify runs the validation `commit now` runs and, when static
// errors are zero (Refusing) and a daemon live-verify hook is installed, invokes live
// verify-only without applying or mutating state (AC-8, AC-26). Over an earlier
// commit that did not finish it asks what `commit now` asks. A commit that would
// lock this session out gets the refusal of `commit now`, and the daemon, whose
// verify does not check that, is then not asked.
func (m *Model) cmdCommitVerify() (commandResult, error) {
	candidate, err := m.editor.CommitCandidate(false)
	if err != nil {
		return conflictErrorRefusal(err)
	}
	result := m.validateCandidate(candidate)
	var liveWarningsText string
	var liveWarningCount int
	var liveErr, lockoutErr error
	if len(result.Refusing()) == 0 {
		lockoutErr = m.checkVerifyLockout(candidate)
	}
	if lockoutErr != nil && len(result.Warnings) == 0 {
		return commandResult{}, lockoutErr
	}
	if len(result.Refusing()) == 0 && lockoutErr == nil && m.editor.liveVerify != nil {
		origin := m.effectiveCommitOriginFor(false, false)
		liveWarnings, err := m.editor.liveVerify(context.Background(), origin, candidate)
		if err != nil {
			liveErr = err
		} else if len(liveWarnings) > 0 {
			liveWarningCount = len(liveWarnings)
			liveWarningsText = FormatVerifyWarnings(liveWarnings)
		}
	}
	if len(result.Errors) == 0 && len(result.Warnings) == 0 && liveErr == nil && liveWarningCount == 0 {
		return commandResult{statusMessage: "commit verify: the candidate is valid; nothing was applied"}, nil
	}
	issues := make([]ConfigValidationError, 0, len(result.Errors)+len(result.Warnings))
	issues = append(issues, result.Errors...)
	issues = append(issues, result.Warnings...)
	var header textbuf.Buffer
	refusing := len(result.Refusing())
	header.Str("commit verify: nothing was applied; ").Int(int64(refusing)).Str(" error(s), ").
		Int(int64(len(issues) - refusing + liveWarningCount)).Str(" warning(s)")
	if liveErr != nil {
		header.Str("; live verification failed")
	}
	if lockoutErr != nil {
		header.Str("; the commit would lock this session out")
	}
	headerText := header.String()
	var b textbuf.Buffer
	b.Str(headerText)
	if len(issues) > 0 {
		appendIssueSummary(&b, issues, m.operatorPosition())
	}
	if liveWarningsText != "" {
		b.Byte('\n').Str(liveWarningsText)
	}
	if liveErr != nil {
		b.Str("\n  live verify error: ").Err(liveErr)
	}
	if lockoutErr != nil {
		b.Str("\n  commit now force cannot pass this: ").Err(lockoutErr)
	}
	return commandResult{statusMessage: headerText, output: b.Byte('\n').String()}, nil
}

// checkVerifyLockout runs the management commit lockout guard for `commit verify`,
// over what is committed now and candidate, the text the commit would publish. A
// commit with nothing pending publishes nothing, and a local session cannot lock
// itself out.
func (m *Model) checkVerifyLockout(candidate string) error {
	origin := m.effectiveCommitOriginFor(false, false)
	if origin.LocalVerified {
		return nil
	}
	if m.fileCommitHasNothingPending() {
		return nil
	}
	if m.editor.HasSession() {
		if len(m.editor.PendingChanges(m.editor.SessionID())) == 0 {
			return nil
		}
	}
	committed, err := m.editor.liveCommittedContent()
	if err != nil {
		return err
	}
	return config.CheckCommitLockoutContent(origin, m.editor.schema, committed, candidate)
}

// issuesInViewport answers a refusal or a report of issues as the conflicts
// refusal is shown (Q-7 a): the header alone on the status row, and the
// header then every issue in the viewport, since an issue holds several lines
// (problem, why, fix) the status row cannot.
func issuesInViewport(header string, issues []ConfigValidationError, operator []string) commandResult {
	var b textbuf.Buffer
	b.Str(header)
	appendIssueSummary(&b, issues, operator)
	return commandResult{statusMessage: header, output: b.Byte('\n').String()}
}

// commitValidationRefusal is CommitRefusal as this session shows it: the
// header on the status row, the header and every issue in the viewport, each
// fix written for the operator's position (operatorPosition).
func (m *Model) commitValidationRefusal(result ConfigValidationResult, force bool, forced string) (commandResult, bool) {
	issues, blocked := blockingIssues(result, force)
	if !blocked {
		return commandResult{}, false
	}
	return issuesInViewport(commitRefusalHeader(result, issues, force, forced), issues, m.operatorPosition()), true
}

// CommitRefusal answers whether validation blocks a commit, and the text that
// says why: every error and every missing setting the daemon needs blocks
// (ConfigValidationResult.Refusing), and another warning blocks unless force. The header
// counts what blocks and names forced (the command that commits over the
// warnings) when only warnings block (AC-12); then every blocking issue
// follows on its own lines, the list `commit verify` gives, each fix written
// for operator, the position the operator commits at (FrameFix). The hint is
// on the header, so a surface that shows one line still carries it. Every
// editor that refuses a commit over validation words it here: the SSH and
// file-mode Model and the web terminal (AC-29).
func CommitRefusal(result ConfigValidationResult, force bool, forced string, operator []string) (string, bool) {
	issues, blocked := blockingIssues(result, force)
	if !blocked {
		return "", false
	}
	var b textbuf.Buffer
	b.Str(commitRefusalHeader(result, issues, force, forced))
	appendIssueSummary(&b, issues, operator)
	return b.String(), true
}

// blockingIssues answers the issues that block a commit, every one force cannot
// pass (Refusing) and, unless force, every other warning, and whether any does.
func blockingIssues(result ConfigValidationResult, force bool) ([]ConfigValidationError, bool) {
	issues := result.Refusing()
	for i := range result.Warnings {
		if force {
			break
		}
		if result.Warnings[i].Missing {
			continue // refusing holds it
		}
		issues = append(issues, result.Warnings[i])
	}
	blocked := len(issues) > 0
	return issues, blocked
}

// commitRefusalHeader is the first line of a commit refusal: the counts and
// how force acts on them.
func commitRefusalHeader(result ConfigValidationResult, issues []ConfigValidationError, force bool, forced string) string {
	var b textbuf.Buffer
	refusing := len(result.Refusing())
	b.Str("commit blocked: ").Int(int64(refusing)).Str(" error(s), ").
		Int(int64(len(issues) - refusing)).Str(" warning(s)")
	switch {
	case force:
		b.Str("; force commits over warnings, never errors")
	case refusing == 0:
		b.Str("; '").Str(forced).Str("' commits over the warnings")
	}
	return b.String()
}

// appendIssueSummary writes each issue after a newline as a block whose every
// line is indented two spaces, the line it sits at first, its fix written
// for operator (ConfigValidationError.Text). An issue's own fix line ends its
// block, so the blocks need no separator.
func appendIssueSummary(b *textbuf.Buffer, issues []ConfigValidationError, operator []string) {
	for _, e := range issues {
		b.Str("\n  ")
		if e.Line > 0 {
			b.Str("line ").Int(int64(e.Line)).Str(": ")
		}
		b.Str(strings.ReplaceAll(e.Text(operator), "\n", "\n  "))
	}
}

// cmdCommit saves changes with validation check.
// If a ReloadNotifier is set, stages a transactional candidate and asks the daemon to reload.
// Reload failure fails the commit and leaves the editor dirty.
// Both errors and warnings block commit — config must be fully correct.
// With nothing pending it answers contract.NothingToCommit and saves,
// records and reloads nothing (fileCommitHasNothingPending).
func (m *Model) cmdCommit() (commandResult, error) {
	// Validate inline - don't rely on m.validationErrors which may be stale
	// (m is captured by value in the tea.Cmd closure)
	result := m.validateCommit()
	if refusal, blocked := m.commitValidationRefusal(result, false, commitNowForce); blocked {
		return refusal, nil
	}
	if m.fileCommitHasNothingPending() {
		return commandResult{statusMessage: contract.NothingToCommit(contract.CommitRequest{Action: contract.CommitNow})}, nil
	}
	if err := m.checkFileCommitLockout(false); err != nil {
		return commandResult{}, err
	}

	return m.commitSaveAndReload(false)
}

func (m *Model) checkFileCommitLockout(confirmed bool) error {
	origin := m.effectiveCommitOrigin(confirmed)
	if origin.LocalVerified {
		return nil
	}
	if origin.Confirmed {
		return nil
	}
	prevMap, candMap, err := m.editor.LockoutConfigMaps()
	if err != nil {
		return config.CheckCommitLockoutContent(origin, m.editor.schema, m.editor.OriginalContent(), m.editor.WorkingContent())
	}
	return sourceaccess.CheckCommitLockout(origin, prevMap, candMap)
}

// fileCommitHasNothingPending answers whether a file-mode commit would apply
// nothing: the editor holds no change since its last commit, so Save writes
// nothing and a reload would run the config the daemon already runs. Every
// file-mode commit (commit now, commit now force, commit confirmed) asks it
// after validation and before any save, record or reload, and answers
// contract.NothingToCommit, the words the session path (runCommitSession) and
// the web terminal give (AC-29), never a commit that did not happen.
//
// A session editor answers false: its commit counts what it applied
// (CommitResult.Applied) and says so itself. A stdin-sourced editor ("-")
// answers false too: its commit emits the working config to stdout even
// unchanged (Editor.Save), so the pipeline stage always produces its config.
func (m *Model) fileCommitHasNothingPending() bool {
	if m.editor.HasSession() {
		return false
	}
	if m.editor.stdoutSink != nil {
		return false
	}
	return !m.editor.Dirty()
}

// tryReload attempts a config reload and directs the operator to its details.
// Returns a suffix string for the status message.
func (m *Model) tryReload() string {
	if err := m.editor.NotifyReload(); err != nil {
		return " (reload errors, type 'show | errors' for details)"
	}
	return " and reloaded"
}

// cmdCommitForce saves changes, skipping warnings but still blocking on errors.
// Used when the operator explicitly overrides warnings (e.g., dangling profile references).
func (m *Model) cmdCommitForce() (commandResult, error) {
	result := m.validateCommit()
	if refusal, blocked := m.commitValidationRefusal(result, true, commitNowForce); blocked {
		return refusal, nil
	}
	if m.fileCommitHasNothingPending() {
		return commandResult{statusMessage: contract.NothingToCommit(contract.CommitRequest{Action: contract.CommitNow, Force: true})}, nil
	}
	if err := m.checkFileCommitLockout(false); err != nil {
		return commandResult{}, err
	}

	committed, err := m.commitSaveAndReload(true)
	if err != nil {
		return committed, err
	}
	committed.statusMessage = WithSkippedWarnings(commitNowForce, len(result.Warnings), committed.statusMessage)
	return committed, nil
}

// WithSkippedWarnings prefixes a forced commit's status with how many warnings
// forced committed over (AC-12), and returns the status alone when it skipped
// none. The web terminal words its forced commit with it too (AC-29).
func WithSkippedWarnings(forced string, skipped int, status string) string {
	if skipped == 0 {
		return status
	}
	var b textbuf.Buffer
	return b.Str(forced).Str(": skipping ").Int(int64(skipped)).Str(" warning(s). ").Str(status).String()
}

// commitSaveAndReload performs the save, archive, and reload steps shared
// by cmdCommit and cmdCommitForce. Called after validation has passed. force
// also accepts the loss of the lines this build does not know (Editor.save).
func (m *Model) commitSaveAndReload(force bool) (commandResult, error) {
	detail := m.editor.Diff()
	if m.editor.HasReloadNotifier() {
		return m.commitCandidateAndReload(detail, force)
	}

	warnings, err := m.editor.save(force)
	if err != nil {
		return commandResult{}, err
	}
	m.recordConfigCommit(detail)
	m.searchCache = ""

	var archiveMsg string
	if m.editor.hasArchiveNotifier() {
		content := []byte(m.editor.WorkingContent())
		if errs := m.editor.notifyArchive(content); len(errs) > 0 {
			archiveMsg = textbuf.StrIntStr(" (archive: ", int64(len(errs)), " error(s))")
		}
	}

	var tb textbuf.Buffer
	tb.Str("Configuration committed (daemon not running)").Str(archiveMsg)
	AppendCommitWarnings(&tb, warnings)
	return commandResult{statusMessage: tb.String(), refreshConfig: true, revalidate: true}, nil
}

var (
	postReloadWarningsMu sync.RWMutex
	postReloadWarningsFn = noPostReloadWarnings
)

// RegisterPostReloadCommitWarnings installs the daemon's provider of advisory
// warnings appended to live SSH and web commit answers after an accepted
// reload (such as doctor-log-syslog-restart). Passing nil clears the provider.
// Returns a one-shot restore function. Safe for concurrent use.
func RegisterPostReloadCommitWarnings(fn func() []string) func() {
	postReloadWarningsMu.Lock()
	prev := postReloadWarningsFn
	if fn == nil {
		fn = noPostReloadWarnings
	}
	postReloadWarningsFn = fn
	postReloadWarningsMu.Unlock()

	var once sync.Once
	return func() {
		once.Do(func() {
			postReloadWarningsMu.Lock()
			postReloadWarningsFn = prev
			postReloadWarningsMu.Unlock()
		})
	}
}

func noPostReloadWarnings() []string { return nil }

// PostReloadCommitWarnings returns the daemon's current post-reload commit
// warnings, or nil when no daemon provider is registered (offline edits).
// Safe for concurrent use.
func PostReloadCommitWarnings() []string {
	postReloadWarningsMu.RLock()
	fn := postReloadWarningsFn
	postReloadWarningsMu.RUnlock()
	return fn()
}

// AppendCommitWarnings writes one " (warning: <text>)" for each advisory a
// commit produced, its lines joined, because the status it ends is one row.
// Every caller of it has already succeeded: a warning tells the operator what to
// look at and never says the commit failed.
func AppendCommitWarnings(tb *textbuf.Buffer, warnings []string) {
	for _, warning := range warnings {
		tb.Str(" (warning: ").Str(strings.ReplaceAll(warning, "\n", "; ")).Byte(')')
	}
}

// longWarnings answers the warnings that have several lines, for the viewport:
// the status row is cut at the width of the terminal, and their fix is last.
func longWarnings(warnings []string) string {
	var tb textbuf.Buffer
	for _, warning := range warnings {
		if strings.Contains(warning, "\n") {
			tb.Str("warning: ").Str(warning).Byte('\n')
		}
	}
	return tb.String()
}

// reloadFailure keeps the feedback row to one line. A multiline refusal
// belongs in the wrapping viewport, just like a commit validation refusal.
func reloadFailure(err error) commandResult {
	var tb textbuf.Buffer
	message := tb.Str("commit failed: ").Err(err).String()
	header, _, multiline := strings.Cut(message, "\n")
	if multiline {
		return commandResult{statusMessage: header, output: message, revalidate: true}
	}
	return commandResult{statusMessage: header, refreshConfig: true, revalidate: true}
}

func (m *Model) commitCandidateAndReload(detail string, force bool) (commandResult, error) {
	content, _, warnings, err := m.editor.stageCandidate(time.Now(), force)
	if err != nil {
		return commandResult{}, err
	}
	m.searchCache = ""
	origin := m.effectiveCommitOriginFor(false, force)
	if err := m.editor.notifyReloadWithOrigin(true, origin); err != nil {
		return reloadFailure(err), nil
	}
	warnings = append(warnings, PostReloadCommitWarnings()...)
	if err := m.editor.MarkCommittedContent(content); err != nil {
		// The commit landed: what its cleanup left undone is a warning on it.
		warnings = append(warnings, err.Error())
	}
	m.recordConfigCommit(detail)

	var archiveMsg string
	if m.editor.hasArchiveNotifier() {
		if errs := m.editor.notifyArchive([]byte(content)); len(errs) > 0 {
			archiveMsg = textbuf.StrIntStr(" (archive: ", int64(len(errs)), " error(s))")
		}
	}
	var tb2 textbuf.Buffer
	tb2.Str("Configuration committed and ").Str(m.editor.acceptedVerb()).Str(archiveMsg)
	AppendCommitWarnings(&tb2, warnings)
	return commandResult{statusMessage: tb2.String(), refreshConfig: true, revalidate: true}, nil
}

// cmdCommitSession commits only the current session's changes with conflict detection.
// Validates the resulting config before committing (same check as non-session commit).
// With force, warnings and conflicts do not block and the status counts the
// warnings; errors always block.
func (m *Model) cmdCommitSession(force bool) (commandResult, error) {
	result, _, err := m.runCommitSession(contract.CommitRequest{Action: contract.CommitNow, Force: force})
	return result, err
}

// runCommitSession is cmdCommitSession, also answering whether the commit
// reached the config. A commit that validation, a conflict or the daemon's
// reload refused answers false with the status saying why, so the daemon's
// confirm window opens only over a commit that happened; so does a commit
// with nothing pending, which answers contract.NothingToCommit. req is the
// subcommand typed, which names the forced form a validation refusal offers.
func (m *Model) runCommitSession(req contract.CommitRequest) (commandResult, bool, error) {
	force, forced := req.Force, contract.ForcedCommand(req)
	// What became of an earlier commit comes first: a validation refusal in its
	// place would send the operator to force without that question.
	candidate, err := m.editor.CommitCandidate(force)
	if err != nil {
		refusal, err := conflictErrorRefusal(err)
		return refusal, false, err
	}
	detail := m.editor.Diff()
	// Validate the current config before attempting commit.
	// Session mode uses set/delete commands that validate per-field, but
	// whole-config validation catches semantic issues (mandatory fields, etc.).
	result := m.validator.ValidateTransition(m.editor.OriginalContent(), candidate)
	if refusal, blocked := m.commitValidationRefusal(result, force, forced); blocked {
		return refusal, false, nil
	}

	var (
		commitResult *CommitResult
		content      string
	)
	transactional := m.editor.HasReloadNotifier()
	// A monitored commit passes the gate of the risk warnings as a forced one does,
	// because the heartbeat answers what such a warning asks. It skips nothing else:
	// force itself stays what the operator typed, and the lockout guard ignores it.
	passesRisk := req.Force
	if req.Action == contract.CommitMonitored {
		passesRisk = true
	}
	origin := m.effectiveCommitOriginFor(req.Action == contract.CommitConfirmed, passesRisk)
	// Force also overrides LIVE and STALE conflicts (AC-32), never lockout checks.
	switch {
	case transactional && force:
		commitResult, content, err = m.editor.CommitSessionCandidateForceWithOrigin(time.Now(), origin)
	case transactional:
		commitResult, content, err = m.editor.CommitSessionCandidateWithOrigin(time.Now(), origin)
	case force:
		commitResult, err = m.editor.CommitSessionForceWithOrigin(origin)
	default:
		commitResult, err = m.editor.CommitSessionWithOrigin(origin)
	}
	if err != nil {
		return commandResult{}, false, err
	}

	if len(commitResult.Conflicts) > 0 {
		return conflictRefusal(commitResult.Conflicts), false, nil
	}

	// AC-29: nothing pending is no commit, so no window opens over it and
	// every editor answers the same words.
	if commitResult.Applied == 0 {
		return commandResult{statusMessage: contract.NothingToCommit(req)}, false, nil
	}

	if transactional && commitResult.Applied > 0 {
		m.searchCache = ""
		if err := m.reloadStagedCommit(origin); err != nil {
			warning, err := m.editor.SettleFailedCommit(err)
			if err != nil {
				return reloadFailure(err), false, nil
			}
			commitResult.Warnings = append(commitResult.Warnings, warning)
		}
		commitResult.Warnings = append(commitResult.Warnings, PostReloadCommitWarnings()...)
		if err := m.editor.MarkCommittedContent(content); err != nil {
			// The commit landed: what its cleanup left undone is a warning on it.
			commitResult.Warnings = append(commitResult.Warnings, err.Error())
		}
	}

	m.searchCache = "" // tree changed, invalidate cached set-view
	m.recordConfigCommit(detail)

	var tb4 textbuf.Buffer
	if force {
		tb4.Str(WithSkippedWarnings(forced, len(result.Warnings), ""))
	}
	tb4.Str("Session committed: ").Int(int64(commitResult.Applied)).Str(" change(s) applied")
	AppendCommitWarnings(&tb4, commitResult.Warnings)
	if transactional && commitResult.Applied > 0 {
		tb4.Str(" and ").Str(m.editor.acceptedVerb())
	}

	// Archive config to remote locations (best-effort, non-fatal).
	if m.editor.hasArchiveNotifier() {
		archiveContent := m.editor.OriginalContent()
		if transactional {
			archiveContent = content
		}
		if errs := m.editor.notifyArchive([]byte(archiveContent)); len(errs) > 0 {
			tb4.Str(" (archive: ").Int(int64(len(errs))).Str(" error(s))")
		}
	}

	details := longWarnings(commitResult.Warnings)
	return commandResult{statusMessage: tb4.String(), output: details, refreshConfig: details == "", revalidate: true}, true, nil
}

// reloadStagedCommit has the daemon take the commit that this session staged. A Ze
// defect that stops the reload gives no answer to settle, so the commit is settled on
// the way out: while its candidate is staged no other one can be, and the revert of
// this commit would fail until a restart.
func (m *Model) reloadStagedCommit(origin sourceaccess.CommitOrigin) error {
	answered := false
	defer func() {
		if answered {
			return
		}
		warning, err := m.editor.SettleFailedCommit(errReloadDefect)
		draftLogger.Warn("a Ze defect stopped the reload of a commit", "user", m.editor.session.User,
			"error", err, "warning", warning, "code", diagnostic.CodeDoctorInternalDefect)
	}()
	err := m.editor.notifyReloadWithOrigin(true, origin)
	answered = true
	return err
}

// cmdDiscardSession answers `discard` in an editing session, given the words
// after the verb.
func (m *Model) cmdDiscardSession(args []string) (commandResult, error) {
	request, err := contract.ParseDiscard(args)
	if err != nil {
		return commandResult{}, err
	}
	if request.Session != "" {
		return m.discardOtherSession(request)
	}
	if request.Saved {
		return m.discardSavedDraft(request)
	}

	before := m.editor.Diff()
	warning, err := m.editor.DiscardPending(request)
	if errors.Is(err, contract.ErrNothingDiscarded) {
		m.searchCache = "" // It can have finished an earlier command.
		return commandResult{}, nothingDiscarded(request.Path)
	}
	if err != nil {
		return commandResult{}, err
	}
	m.searchCache = "" // tree changed, invalidate cached set-view
	// The row names what the discard dropped: a path discard keeps the
	// changes outside its path, and those MUST NOT read as discarded.
	// Without a path all of them went, so what is left is not read.
	dropped := before
	if len(request.Path) > 0 {
		dropped = audit.DroppedDiff(before, m.editor.Diff())
	}
	m.recordConfigDiscard(WithDiscardAudit(dropped, m.editor.TakeDiscardAudit()))

	msg := "Session changes discarded"
	if len(request.Path) > 0 {
		var tb textbuf.Buffer
		msg = tb.Str("Discarded: ").Join(request.Path, " ").String()
	}
	return discardResult(msg, warning), nil
}

// nothingDiscarded refuses a `discard <path>` that found no change there. Read as
// success, it would hide that a change is still pending at another path.
func nothingDiscarded(path []string) error {
	var tb textbuf.Buffer
	return opererr.New(tb.Str("you have no pending change at ").Str(config.FormatEditPath(path)).Str(", so nothing was discarded").String(),
		"discard <path> drops your own changes at or under that path, and show | changes lists their paths",
		"show | changes")
}

// discardSavedDraft answers `discard saved all`. Nobody can read what goes, so the
// audit row has no list of the changes.
func (m *Model) discardSavedDraft(request contract.DiscardRequest) (commandResult, error) {
	warning, err := m.editor.DiscardPending(request)
	if err != nil {
		return commandResult{}, err
	}
	m.searchCache = "" // tree changed, invalidate cached set-view
	m.recordConfigDiscard(m.editor.TakeDiscardAudit())
	return discardResult("Saved draft removed", warning), nil
}

// discardResult answers a discard that happened. warning is empty, or what it
// could not finish.
func discardResult(status, warning string) commandResult {
	if warning == "" {
		return commandResult{statusMessage: status, refreshConfig: true, revalidate: true}
	}
	warnings := []string{warning}
	var tb textbuf.Buffer
	tb.Str(status)
	AppendCommitWarnings(&tb, warnings)
	details := longWarnings(warnings)
	return commandResult{statusMessage: tb.String(), output: details, refreshConfig: details == "", revalidate: true}
}

// errNoSharedDraftHere refuses `discard saved all` on a file that is edited
// without a session: no other user can have saved anything.
var errNoSharedDraftHere = opererr.New("there is no saved draft to remove",
	"this file is edited without a session, so its changes are not shared with other users. discard all drops them",
	cmdDiscard+" "+cmdAll)

// cmdDiscardFile answers `discard` without an editing session. Only this editor
// has changes then, so nothing asks, and force confirms nothing. A bare
// `discard` and `discard all` drop every change.
func (m *Model) cmdDiscardFile(args []string) (commandResult, error) {
	if len(args) == 0 {
		return m.cmdDiscard()
	}
	request, err := contract.ParseDiscard(args)
	if err != nil {
		return commandResult{}, err
	}
	if request.Session != "" {
		return commandResult{}, errDiscardSessionRequiresAnActiveEditingSession
	}
	if request.Saved {
		return commandResult{}, errNoSharedDraftHere
	}
	if len(request.Path) == 0 {
		return m.cmdDiscard()
	}
	return m.cmdDiscardPath(request.Path)
}

// cmdDiscardPath drops the pending changes under path, outside an editing
// session, and keeps every other change.
func (m *Model) cmdDiscardPath(path []string) (commandResult, error) {
	before := m.editor.Diff()
	if err := m.editor.DiscardPath(path); err != nil {
		return commandResult{}, err
	}
	m.searchCache = "" // tree changed, invalidate cached set-view
	after := m.editor.Diff()
	if after == before {
		return commandResult{}, nothingDiscarded(path)
	}
	// The row names what the discard dropped, never the changes it kept.
	m.recordConfigDiscard(audit.DroppedDiff(before, after))

	var tb textbuf.Buffer
	return commandResult{
		statusMessage: tb.Str("Discarded: ").Join(path, " ").String(),
		refreshConfig: true,
		revalidate:    true,
	}, nil
}

// cmdDiscard reverts all changes.
func (m *Model) cmdDiscard() (commandResult, error) {
	detail := m.editor.Diff()
	if err := m.editor.Discard(); err != nil {
		return commandResult{}, err
	}
	m.searchCache = "" // tree changed, invalidate cached set-view
	m.recordConfigDiscard(detail)

	return commandResult{
		statusMessage: "Changes discarded",
		refreshConfig: true,
		revalidate:    true,
	}, nil
}

// cmdErrors displays validation issues in the viewport.
// Called by the show | errors pipe filter.
func (m *Model) cmdErrors(_ []string) (commandResult, error) { //nolint:unparam // signature matches pipe filter pattern
	// Commands can be queued before an earlier result updates this Model's
	// cached hints. Read the current candidate through the commit gate instead;
	// hierarchical content keeps issue lines aligned with the config viewport.
	if m.editor != nil {
		if m.validator != nil {
			result := m.validator.ValidateTransition(m.editor.OriginalContent(), m.editor.ContentAtPath(nil))
			m.validationErrors = result.Errors
			m.validationWarnings = slices.Concat(result.Warnings, m.editor.unknownLineIssues())
		}
	}
	issues := make([]ConfigValidationError, 0, len(m.validationErrors)+len(m.validationWarnings))
	issues = append(issues, m.validationErrors...)
	issues = append(issues, m.validationWarnings...)

	var parts []string
	if len(issues) > 0 {
		parts = append(parts, formatIssueList(issues, m.operatorPosition()))
	}
	if m.editor != nil {
		if detail := m.editor.lastReloadError.Load(); detail != nil {
			parts = append(parts, "Reload errors:", *detail)
		}
	}
	if len(parts) == 0 {
		return commandResult{output: "No issues"}, nil
	}
	return commandResult{output: textbuf.Join(parts, "\n")}, nil
}

// formatIssueList formats validation issues for viewport display, each as a
// block CommitRefusal also writes (appendIssueSummary), its fix written for
// operator. Used by `show | errors`.
func formatIssueList(issues []ConfigValidationError, operator []string) string {
	var b textbuf.Buffer
	b.Int(int64(len(issues))).Str(" issue(s):")
	appendIssueSummary(&b, issues, operator)
	return b.Byte('\n').String()
}
