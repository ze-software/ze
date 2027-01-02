// Design: docs/architecture/config/yang-config-design.md — config editor
// Related: editor_load.go — the one load path both modes take (ParseLoad, LoadMerge, LoadReplace)

package cli

import (
	"errors"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/ze-software/ze/internal/component/cli/contract"
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/core/resolve"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const loadSourceTerminal = "terminal"

var (
	errTimeoutMustBeAtLeast1           = errors.New("timeout must be at least 1 second")
	errTimeoutMustBeAtMost3600         = errors.New("timeout must be at most 3600 seconds (1 hour)")
	errCommitSucceededButNoBackupFound = errors.New("commit succeeded but no backup found for rollback")
	errCommitConfirmedNeedsHistory     = fmt.Errorf("commit confirmed needs config history to roll back: %w; run ze init", storage.ErrNoStore)
	errNoPendingCommitToConfirm        = errors.New("no confirmed commit is pending, so there is nothing to accept")
	errNoPendingCommitToAbort          = errors.New("no confirmed commit is pending, so there is nothing to abort")
	errNoCommandBeforePipe             = errors.New("no command before pipe")
)

// --- Commit Confirmed (VyOS-style safe commit with auto-revert) ---
//
// Three-file convention:
//   <config>.edit.conf — working copy being edited
//   <config>.live.conf — trial config applied during confirm window
//   <config>.conf      — stable config, restored on timeout/abort
//
// Flow:
//   commit confirmed <N> → backup .conf, write .live.conf, overwrite .conf, start timer
//   commit accept        → delete .live.conf (already permanent in .conf)
//   timeout/commit abort → rollback .conf from backup, delete .live.conf, reload daemon

// cmdCommitConfirmed commits with auto-rollback if not confirmed within timeout.
// Writes the trial config to .live.conf for audit, then overwrites .conf so the
// daemon picks it up on reload. The original .conf is preserved in a dated
// backup in the config history, so an editor without history refuses before
// writing anything.
// When force is true, warnings are skipped but errors still block, and so does a
// missing setting the daemon needs (ConfigValidationResult.Refusing).
func (m *Model) cmdCommitConfirmed(seconds int, force bool) (commandResult, error) {
	// Boundary validation: 1-3600 seconds
	if seconds < contract.CommitConfirmedSecondsMin {
		return commandResult{}, errTimeoutMustBeAtLeast1
	}
	if seconds > contract.CommitConfirmedSecondsMax {
		return commandResult{}, errTimeoutMustBeAtMost3600
	}

	// Validate before commit, over the SAME path `commit` takes. A commit is a
	// transition, so it gets the transition-aware answer: that is the one call
	// that runs the plugin verifiers once and reaches the BGP peer pipeline
	// (ConfigValidator.bgpPeerErrors). Validate alone is the debounced,
	// per-keystroke answer, and using it here let a config the daemon refuses
	// reach .conf and fail one step later at reload.
	result := m.validateCommit()
	forced := contract.ForcedCommand(contract.CommitRequest{Action: contract.CommitConfirmed, Seconds: seconds})
	// The refusal is CommitRefusal's, which `commit now` gives too; it is the
	// command's error, so the issues reach the viewport and the header the
	// feedback row (setError).
	if refusal, blocked := CommitRefusal(result, force, forced, m.operatorPosition()); blocked {
		return commandResult{}, errors.New(refusal)
	}

	// Nothing pending is no commit: no window opens over it, because one
	// would revert nothing, and a nested one inside the window leaves its
	// countdown as it was, as the daemon's window does (AC-29).
	if m.fileCommitHasNothingPending() {
		return commandResult{statusMessage: contract.NothingToCommit(contract.CommitRequest{Action: contract.CommitConfirmed, Seconds: seconds, Force: force})}, nil
	}

	// The auto-revert restores .conf from the backup this commit records in
	// the config history. An editor with no history (a loose file whose folder
	// holds no store) records none, so it refuses here, before .live.conf or
	// .conf is written: a permanent commit that then reports an error is the
	// opposite of what the operator asked for.
	if !m.editor.HasHistory() {
		return commandResult{}, errCommitConfirmedNeedsHistory
	}

	// Write trial config to .live.conf (audit trail + pending indicator)
	if err := m.editor.saveLive(); err != nil {
		return commandResult{}, err
	}

	// Save to .conf: use CommitSession() in session mode (writes set+meta format),
	// fall back to Save() for non-session mode (raw text / hierarchical).
	var warnings []string
	if m.editor.HasSession() {
		commitResult, err := m.editor.CommitSession()
		if err != nil {
			m.editor.deleteLive()
			return commandResult{}, err
		}
		warnings = commitResult.Warnings
		if len(commitResult.Conflicts) > 0 {
			m.editor.deleteLive()
			return conflictRefusal(commitResult.Conflicts), nil
		}
	} else {
		saveWarnings, err := m.editor.save(force)
		if err != nil {
			m.editor.deleteLive()
			return commandResult{}, err
		}
		warnings = saveWarnings
	}
	m.searchCache = "" // tree changed, invalidate cached set-view

	// Notify daemon immediately so it runs the new config during the confirm window.
	var reloadWarning string
	if m.editor.HasReloadNotifier() {
		reloadWarning = m.tryReload()
		if reloadWarning == "" {
			warnings = append(warnings, PostReloadCommitWarnings()...)
		}
	}

	// Get the most recent backup path for potential rollback. The editor has
	// history (checked above), so this fails only when the store cannot list
	// the version the commit just recorded.
	backups, err := m.editor.ListBackups()
	if err != nil {
		return commandResult{}, fmt.Errorf("%w: %w", errCommitSucceededButNoBackupFound, err)
	}
	if len(backups) == 0 {
		return commandResult{}, errCommitSucceededButNoBackupFound
	}

	return commandResult{
		statusMessage: func() string {
			var tb textbuf.Buffer
			tb.Str("Committed").Str(reloadWarning).Str(". ").Str(contract.ConfirmWithin(int64(seconds)))
			AppendCommitWarnings(&tb, warnings)
			return tb.String()
		}(),
		refreshConfig:         true,
		revalidate:            true,
		setConfirmTimer:       true,
		confirmTimerValue:     true,
		confirmBackupPath:     backups[0].Path,
		startConfirmCountdown: seconds,
	}, nil
}

// cmdConfirm confirms a pending commit, making the trial config permanent.
// The .conf already has the new content. We just clean up .live.conf and stop the timer.
func (m *Model) cmdConfirm() (commandResult, error) {
	if !m.confirmTimerActive {
		return commandResult{}, errNoPendingCommitToConfirm
	}

	// Clean up .live.conf — .conf already has the confirmed content
	m.editor.deleteLive()
	m.searchCache = "" // tree finalized, invalidate cached set-view

	msg := contract.CommitAccepted
	if m.editor.HasReloadNotifier() {
		msg += m.tryReload()
	}

	return commandResult{
		statusMessage:     msg,
		refreshConfig:     true,
		setConfirmTimer:   true,
		confirmTimerValue: false,
		confirmBackupPath: "",
	}, nil
}

// cmdAbort aborts a pending commit and rolls back to previous state.
// Restores .conf from backup, deletes .live.conf, notifies daemon.
func (m *Model) cmdAbort() (commandResult, error) {
	if !m.confirmTimerActive {
		return commandResult{}, errNoPendingCommitToAbort
	}

	return m.rollbackConfirmed()
}

// rollbackConfirmed performs the actual rollback for both abort and timeout.
func (m *Model) rollbackConfirmed() (commandResult, error) {
	// Rollback .conf from backup
	if m.confirmBackupPath != "" {
		if err := m.editor.Rollback(m.confirmBackupPath); err != nil {
			return commandResult{
				setConfirmTimer:   true,
				confirmTimerValue: false,
				confirmBackupPath: "",
			}, fmt.Errorf("rollback failed: %w", err)
		}
	}

	// Clean up .live.conf
	m.editor.deleteLive()
	m.searchCache = "" // tree changed, invalidate cached set-view

	msg := contract.CommitAborted
	if m.editor.HasReloadNotifier() {
		msg += m.tryReload()
	}

	return commandResult{
		statusMessage:     msg,
		refreshConfig:     true,
		revalidate:        true,
		setConfirmTimer:   true,
		confirmTimerValue: false,
		confirmBackupPath: "",
	}, nil
}

// handleConfirmCountdown processes a countdown tick during a commit confirmed window.
// Decrements the counter each second, triggers rollback at zero.
func (m Model) handleConfirmCountdown() (tea.Model, tea.Cmd) {
	if !m.confirmTimerActive {
		return m, nil
	}
	if m.editor == nil {
		cmd := m.handleRemoteConfirmCountdown()
		return m, cmd
	}
	if m.dispatch.busy() {
		return m, m.tick(100*time.Millisecond, confirmCountdownMsg{})
	}

	m.confirmSecondsLeft--
	if m.confirmSecondsLeft <= 0 {
		// Timeout — auto-revert
		result, err := m.rollbackConfirmed()
		if err != nil {
			m.setError(err)
		}
		m.applyResult(result)
		m.statusMessage = contract.CommitTimedOut
		if err == nil {
			m.showWindowOutcome(contract.CommitTimedOut)
		}
		return m, nil
	}

	// Update countdown display
	m.statusMessage = contract.ConfirmWithin(int64(m.confirmSecondsLeft))
	return m, m.tick(time.Second, confirmCountdownMsg{})
}

// resolveConfigPath resolves a path relative to the config file directory.
func (m *Model) resolveConfigPath(path string) string {
	if isAbsPath(path) {
		return path
	}
	configDir := getDir(m.editor.OriginalPath())
	if m.filesystemAuthority == FilesystemAuthorityDaemon {
		if !m.editor.looseFile {
			if configDir == "." {
				// A stored name has no OS directory. Relative imports are
				// beside the store, never beside the daemon's working directory.
				configDir = resolve.StoreDir("")
			}
		}
	}
	return joinPath(configDir, path)
}

// ParseLoadArgs parses load command tokens after the verb. Browser transports
// and corpus composition MUST use this parser rather than copy its grammar.
// Returns (source, location, action, path, error).
// source: "file" or "terminal"
// location: "absolute" or "relative"
// action: "replace" or "merge"
// path: required when source="file", empty for "terminal"
func ParseLoadArgs(args []string) (source, location, action, path string, err error) {
	const usage = "usage: load file|terminal absolute|relative replace|merge [path]"

	if len(args) < 1 {
		return "", "", "", "", fmt.Errorf("missing source (file|terminal). %s", usage)
	}

	source = args[0]
	if source != "file" && source != loadSourceTerminal {
		return "", "", "", "", fmt.Errorf("invalid source %q (must be file|terminal). %s", source, usage)
	}

	if len(args) < 2 {
		return "", "", "", "", fmt.Errorf("missing location (absolute|relative). %s", usage)
	}

	location = args[1]
	if location != loadLocationAbsolute && location != loadLocationRelative {
		return "", "", "", "", fmt.Errorf("invalid location %q (must be absolute|relative). %s", location, usage)
	}

	if len(args) < 3 {
		return "", "", "", "", fmt.Errorf("missing action (replace|merge). %s", usage)
	}

	action = args[2]
	if action != loadActionReplace && action != loadActionMerge {
		return "", "", "", "", fmt.Errorf("invalid action %q (must be replace|merge). %s", action, usage)
	}

	if source == "file" {
		if len(args) < 4 {
			return "", "", "", "", fmt.Errorf("missing path for 'load file'. %s", usage)
		}
		path = args[3]
	}

	return source, location, action, path, nil
}

// cmdLoadNew handles the redesigned load command syntax.
// Syntax: load <source> <location> <action> [file].
func (m *Model) cmdLoadNew(args []string) (commandResult, error) {
	source, location, action, path, err := ParseLoadArgs(args)
	if err != nil {
		return commandResult{}, err
	}

	// Terminal source enters paste mode
	if source == loadSourceTerminal {
		return commandResult{
			statusMessage:     pasteModeStatus,
			enterPasteMode:    true,
			pasteModeLocation: location,
			pasteModeAction:   action,
			pasteModePosition: m.contextPath,
		}, nil
	}

	// File source - read and apply
	data, err := m.loadFile(path, location, action)
	if err != nil {
		return commandResult{}, err
	}

	return m.applyLoad(location, action, string(data), path)
}

// applyLoad parses content, read from a file or pasted, and merges or
// replaces it at the root (absolute) or at the current context (relative)
// through the editor's one load path, in file and session mode alike. source
// names the input in the status line.
func (m *Model) applyLoad(location, action, content, source string) (commandResult, error) {
	if m.editor == nil && m.editorBackend != nil {
		var lineBuf textbuf.Buffer
		lineBuf.Str(cmdLoad).Byte(' ').Str(loadSourceTerminal).Byte(' ').Str(location).Byte(' ').Str(action)
		return m.executeBackendConfigCommandWithContent(lineBuf.String(), &content)
	}
	var context []string
	if location == loadLocationRelative {
		context = m.contextPath
	}
	loaded, err := m.editor.ParseLoad(content, context)
	if err != nil {
		return commandResult{}, err
	}
	verb := "merged"
	if action == loadActionReplace {
		verb = "loaded"
		err = m.editor.LoadReplace(context, loaded)
	} else {
		err = m.editor.LoadMerge(context, loaded)
	}
	if err != nil {
		return commandResult{}, err
	}

	var tb textbuf.Buffer
	tb.Str("Configuration ").Str(verb).Str(" from ").Str(source)
	if len(context) > 0 {
		tb.Str(" at ").Join(context, " ")
	}
	return commandResult{
		statusMessage: tb.String(),
		refreshConfig: true,
		revalidate:    true,
	}, nil
}

// cmdShowPipe executes show with pipe filters.
// Recognizes show-specific pipes (format, compare) and delegates to cmdShowDisplay,
// then applies text filters (grep, head, tail) to the result.
func (m *Model) cmdShowPipe(args []string, filters []PipeFilter) (commandResult, error) {
	opts, err := ClassifyShowPipes(filters)
	if err != nil {
		return commandResult{}, err
	}

	source := ""
	pathArgs := args
	if len(pathArgs) > 0 && (pathArgs[0] == srcConfirmed || pathArgs[0] == srcSaved) {
		source = pathArgs[0]
		pathArgs = pathArgs[1:]
	}
	if err := m.refuseUnknownShowPath(source, pathArgs); err != nil {
		return commandResult{}, err
	}

	savedPath := m.contextPath
	if len(pathArgs) > 0 {
		m.contextPath = append(append([]string{}, m.contextPath...), pathArgs...)
		defer func() { m.contextPath = savedPath }()
	}

	if opts.TreeFilter != "" {
		return m.cmdShowFiltered(opts.TreeFilter, opts.TextFilters)
	}

	if opts.Blame {
		if !m.editor.HasSession() {
			return commandResult{}, fmt.Errorf("show | blame requires an active editing session")
		}
		r, e := m.cmdShowBlame()
		return m.applyTextFilters(r, e, opts.TextFilters)
	}

	if opts.Changes {
		if !m.editor.HasSession() {
			return commandResult{}, fmt.Errorf("show | changes requires an active editing session")
		}
		var cargs []string
		if opts.ChangesAll {
			cargs = []string{cmdAll}
		}
		r, e := m.cmdShowChanges(cargs)
		return m.applyTextFilters(r, e, opts.TextFilters)
	}

	if opts.Errors {
		r, e := m.cmdErrors(nil)
		return m.applyTextFilters(r, e, opts.TextFilters)
	}

	if opts.History {
		r, e := m.cmdHistory()
		return m.applyTextFilters(r, e, opts.TextFilters)
	}

	if opts.Implied {
		r, e := m.cmdShowImplied(opts.Format, source)
		return m.applyTextFilters(r, e, opts.TextFilters)
	}

	// A bare comparison reviews this session's intent. Explicit sources,
	// targets and format pipes retain the parsed-tree comparison contract.
	if source == "" {
		if opts.CompareDefault {
			if !opts.FormatExplicit {
				if m.editor.HasSession() {
					output, err := m.editor.PendingReview(m.contextPath)
					return m.applyTextFilters(commandResult{output: output, clearViewport: err == nil && output == ""}, err, opts.TextFilters)
				}
			}
		}
	}

	result, err := m.cmdShowDisplayWithSource(opts.Format, opts.CompareTarget, source)
	if err != nil {
		return result, err
	}

	if len(opts.TextFilters) == 0 {
		return result, nil
	}

	// Text filters flatten configView into plain text since grep/head/tail
	// break the line-by-line diff correspondence.
	output := result.output
	if output == "" && result.configView != nil {
		output = result.configView.content
		result.configView = nil
	}
	for _, f := range opts.TextFilters {
		output, err = ApplyPipeFilter(output, f)
		if err != nil {
			return commandResult{}, err
		}
	}
	result.output = output

	return result, nil
}

func (m *Model) applyTextFilters(result commandResult, err error, filters []PipeFilter) (commandResult, error) {
	if err != nil || len(filters) == 0 {
		return result, err
	}
	output := result.output
	if output == "" && result.configView != nil {
		output = result.configView.content
		result.configView = nil
	}
	for _, f := range filters {
		output, err = ApplyPipeFilter(output, f)
		if err != nil {
			return commandResult{}, err
		}
	}
	result.output = output
	return result, nil
}

// ApplyPipeFilter applies a single pipe filter to content.
// Returns error for unknown filter types.
func ApplyPipeFilter(content string, filter PipeFilter) (string, error) {
	switch filter.Type {
	case cmdMatch:
		var result textbuf.Buffer
		first := true
		for line := range strings.SplitSeq(content, "\n") {
			if strings.Contains(line, filter.Arg) {
				if !first {
					result.Byte('\n')
				}
				result.Str(line)
				first = false
			}
		}
		return result.String(), nil

	case cmdHead:
		n := 10 // default
		if filter.Arg != "" {
			if parsed, err := parseIntArg(filter.Arg); err == nil && parsed > 0 {
				n = parsed
			}
		}
		var result textbuf.Buffer
		written := 0
		for line := range strings.SplitSeq(content, "\n") {
			if written >= n {
				break
			}
			if written > 0 {
				result.Byte('\n')
			}
			result.Str(line)
			written++
		}
		return result.String(), nil

	case cmdTail:
		n := 10 // default
		if filter.Arg != "" {
			if parsed, err := parseIntArg(filter.Arg); err == nil && parsed > 0 {
				n = parsed
			}
		}
		end := len(content)
		// Each step consumes a newline, so the input bounds the work even
		// when the requested count is larger than the available lines.
		for range n {
			last := strings.LastIndexByte(content[:end], '\n')
			if last < 0 {
				return content, nil
			}
			end = last
		}
		return content[end+1:], nil

	case cmdCompare:
		var result textbuf.Buffer
		first := true
		for line := range strings.SplitSeq(content, "\n") {
			if strings.TrimSpace(line) != "" {
				if !first {
					result.Byte('\n')
				}
				result.Str("+ ").Str(line)
				first = false
			}
		}
		if first {
			return "(no changes)", nil
		}
		return result.String(), nil
	}

	return "", fmt.Errorf("unknown pipe filter: %s", filter.Type)
}

// findPipeIndex returns the index of "|" in tokens, or -1 if not found.
func FindPipeIndex(tokens []string) int {
	for i, t := range tokens {
		if t == "|" {
			return i
		}
	}
	return -1
}

// dispatchWithPipe handles commands with pipe filters.
func (m *Model) dispatchWithPipe(words CommandWords) (commandResult, error) {
	commandWords, pipeWords := words.SplitPipe()
	cmdTokens := commandWords.Tokens()
	if len(cmdTokens) == 0 {
		return commandResult{}, errNoCommandBeforePipe
	}

	// Parse pipe filters
	filters := ParsePipeFilters(pipeWords)

	cmd := cmdTokens[0]
	if cmd == cmdShow {
		return m.cmdShowPipe(cmdTokens[1:], filters)
	}

	return commandResult{}, fmt.Errorf("command '%s' does not support piping", cmd)
}

// ParsePipeFilters parses filters using only bare pipes as separators.
func ParsePipeFilters(words CommandWords) []PipeFilter {
	tokens := words.tokens
	var filters []PipeFilter
	i := 0

	for i < len(tokens) {
		if words.isPipe(i) {
			i++
			continue
		}

		filter := PipeFilter{Type: tokens[i]}
		i++

		// Get argument if present
		hasArgument := i < len(tokens) && !words.isPipe(i)
		if hasArgument {
			filter.Arg = tokens[i]
			i++
			// "compare rollback N" needs two args: combine "rollback" + "N".
			hasRollbackNumber := filter.Type == cmdCompare && filter.Arg == cmdRollback && i < len(tokens) && !words.isPipe(i)
			if hasRollbackNumber {
				var tb textbuf.Buffer
				filter.Arg = tb.Str(filter.Arg).Byte(' ').Str(tokens[i]).String()
				i++
			}
		}

		filters = append(filters, filter)
	}

	return filters
}

// ShowPipeOpts holds the classified result of show-specific pipe filters.
type ShowPipeOpts struct {
	Format         string       // "tree" (default) or "config"
	FormatExplicit bool         // A format pipe explicitly selected the tree/set representation.
	CompareTarget  string       // "", "confirmed", "saved", "rollback N"
	CompareDefault bool         // The compare pipe had no explicit target.
	TreeFilter     string       // "", "active", "inactive"
	Blame          bool         // show | blame
	Changes        bool         // show | changes
	ChangesAll     bool         // show | changes all
	Errors         bool         // show | errors
	History        bool         // show | history
	Implied        bool         // show | implied
	TextFilters    []PipeFilter // remaining text filters (match, head, tail)
}

// ClassifyShowPipes separates show-specific pipes (format, compare, active/inactive, implied)
// from text filters (match, head, tail). Both the SSH and web CLI call this so the
// classification logic lives in one place.
func ClassifyShowPipes(filters []PipeFilter) (ShowPipeOpts, error) {
	opts := ShowPipeOpts{Format: fmtTree}

	for _, f := range filters {
		switch f.Type {
		case cmdFormat:
			if f.Arg != fmtTree && f.Arg != fmtConfig {
				return ShowPipeOpts{}, fmt.Errorf("unknown format: %s (use tree or config)", f.Arg)
			}
			opts.Format = f.Arg
			opts.FormatExplicit = true
		case cmdCompare:
			opts.CompareTarget = f.Arg
			opts.CompareDefault = f.Arg == ""
			if opts.CompareTarget == "" {
				opts.CompareTarget = srcConfirmed
			}
		case cmdActive, cmdInactive:
			opts.TreeFilter = f.Type
		case cmdBlame:
			opts.Blame = true
		case cmdChanges:
			opts.Changes = true
			opts.ChangesAll = f.Arg == cmdAll
		case cmdErrors:
			opts.Errors = true
		case cmdHistory:
			opts.History = true
		case cmdImplied:
			if f.Arg != "" {
				return ShowPipeOpts{}, fmt.Errorf("show | implied takes no arguments (got %q)", f.Arg)
			}
			opts.Implied = true
		default:
			opts.TextFilters = append(opts.TextFilters, f)
		}
	}

	return opts, nil
}

// Helper functions wrapping standard library calls
// These use filepath and strconv.

func isAbsPath(path string) bool {
	return filepath.IsAbs(path)
}

func getDir(path string) string {
	return filepath.Dir(path)
}

func joinPath(base, path string) string {
	return filepath.Join(base, path)
}

func parseIntArg(s string) (int, error) {
	return strconv.Atoi(s)
}
