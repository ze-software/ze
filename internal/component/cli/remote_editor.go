// Design: docs/architecture/config/yang-config-design.md -- shadow-tree remote EditorBackend over ze-cli
// Design: docs/architecture/api/ipc_protocol.md -- tree-delta reconstruction, auto-resync, and masked lines
// Related: editor_backend.go -- EditorBackend and RemoteEditorHooks contracts.
// Related: remote_session.go -- NewRemoteModelSession wiring and lifecycle.

package cli

import (
	"context"
	"slices"
	"strings"
	"sync"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/ze-software/ze/internal/component/cli/contract"
	"github.com/ze-software/ze/internal/component/cli/protocol"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const remoteHistoryDefaultLimit = historyMaxDefault

// RemoteEditorBackend implements EditorBackend and RemoteEditorHooks over a
// ze-cli protocol ClientSession, maintaining a local shadow candidate tree
// updated via incremental tree-delta patches and automatic config.tree resyncs.
//
// Safe for concurrent use; all shadow-tree and protocol mirror state is
// serialized under mu.
type RemoteEditorBackend struct {
	mu                  sync.Mutex
	ctx                 context.Context
	client              *protocol.ClientSession
	configName          string
	canEdit             bool
	recoverable         bool
	entered             bool
	exited              bool
	sessionID           string
	gen                 uint64
	lines               []string
	baselineLines       []string
	hasBaseline         bool
	path                []string
	hints               []protocol.ValidationHint
	gutter              protocol.DiffGutterSummary
	adoptable           []protocol.AdoptableSession
	confirmTracker      *remoteConfirmTracker
	confirmTracked      bool
	confirmPending      bool
	confirmDeadlineUnix int64
	watch               *remoteEditorWatch
	watchTicking        bool
	exitSafe            bool
	confirmPrompt       string
	awaitingConfirm     bool
	diffGutterDisabled  bool
	searchCacheGen      uint64
	searchCacheLen      int
	searchCacheText     string
	searchCacheReady    bool
}

var _ RemoteEditorHooks = (*RemoteEditorBackend)(nil)

// NewRemoteEditorBackend constructs a RemoteEditorBackend bound to client.
// Caller MUST call EnterConfig before executing config commands, or
// ExecuteConfigCommand will enter automatically.
func NewRemoteEditorBackend(ctx context.Context, client *protocol.ClientSession, configName string, canEdit, recoverable bool) *RemoteEditorBackend {
	if ctx == nil {
		ctx = context.Background()
	}
	return &RemoteEditorBackend{
		ctx:         ctx,
		client:      client,
		configName:  configName,
		canEdit:     canEdit,
		recoverable: recoverable,
	}
}

// setConfirmTracker attaches a confirm-window push tracker for zero-polling
// countdown updates over StreamKindConfirm.
func (b *RemoteEditorBackend) setConfirmTracker(c *remoteConfirmTracker) {
	b.mu.Lock()
	b.confirmTracker = c
	b.confirmTracked = false
	b.mu.Unlock()
}

// EnterConfig enters configuration mode on the daemon editor and seeds the
// local shadow tree, baseline, validation hints, diff gutter, and adoptable
// sessions.
func (b *RemoteEditorBackend) EnterConfig(ctx context.Context) error {
	b.mu.Lock()
	err := b.enterLocked(ctx)
	tracker := b.confirmTracker
	pending := b.confirmPending
	deadline := b.confirmDeadlineUnix
	watch := b.watch
	b.mu.Unlock()
	if err != nil {
		return err
	}
	watch.Open(ctx)
	if tracker != nil && pending {
		if openErr := tracker.Open(ctx, 0, deadline); openErr == nil {
			b.mu.Lock()
			b.confirmTracked = true
			b.mu.Unlock()
		}
	}
	return nil
}

func (b *RemoteEditorBackend) enterLocked(ctx context.Context) error {
	if b.entered {
		return nil
	}
	if ctx == nil {
		ctx = b.ctx
	}
	resp, err := b.client.ConfigEnter(ctx, protocol.ConfigEnterRequest{
		Config: b.configName,
	})
	if err != nil {
		return err
	}
	b.entered = true
	b.exited = false
	b.sessionID = resp.SessionID
	b.gen = resp.Generation
	b.lines = slices.Clone(resp.Lines)
	b.recoverable = resp.RecoverableSecrets
	b.hints = slices.Clone(resp.ValidationHints)
	b.gutter = resp.DiffGutter
	b.adoptable = slices.Clone(resp.AdoptableSessions)
	b.exitSafe = resp.ExitSafe
	b.confirmPending = resp.ConfirmPending
	b.confirmDeadlineUnix = resp.ConfirmDeadlineUnix
	b.path = slices.Clone(resp.Path)
	b.confirmPrompt = ""
	b.awaitingConfirm = false
	b.invalidateSearchCacheLocked()

	if diffGutterIsZero(resp.DiffGutter) {
		b.baselineLines = slices.Clone(b.lines)
		b.hasBaseline = true
	}
	return nil
}

func (b *RemoteEditorBackend) syncTreeLocked(ctx context.Context) error {
	treeResp, err := b.client.ConfigTree(ctx, protocol.ConfigTreeRequest{Gzip: true})
	if err != nil {
		return err
	}
	b.gen = treeResp.Generation
	b.lines = slices.Clone(treeResp.Lines)
	b.hints = slices.Clone(treeResp.ValidationHints)
	b.gutter = treeResp.DiffGutter
	b.exitSafe = treeResp.ExitSafe
	b.path = slices.Clone(treeResp.Path)
	b.invalidateSearchCacheLocked()
	if diffGutterIsZero(treeResp.DiffGutter) {
		b.baselineLines = slices.Clone(b.lines)
		b.hasBaseline = true
	}
	return nil
}

// ExitConfig leaves configuration mode cleanly on the daemon session without
// discarding daemon-saved drafts.
func (b *RemoteEditorBackend) ExitConfig(ctx context.Context) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if !b.entered {
		return nil
	}
	if ctx == nil {
		ctx = b.ctx
	}
	_, err := b.client.ConfigExit(ctx, protocol.ConfigExitRequest{SessionID: b.sessionID})
	b.resetExitedLocked()
	return err
}

func (b *RemoteEditorBackend) resetExitedLocked() {
	b.entered = false
	b.exited = true
	b.gen = 0
	b.lines = nil
	b.baselineLines = nil
	b.hasBaseline = false
	b.path = nil
	b.hints = nil
	b.gutter = protocol.DiffGutterSummary{}
	b.exitSafe = false
	b.adoptable = nil
	b.confirmPrompt = ""
	b.awaitingConfirm = false
	b.invalidateSearchCacheLocked()
}

// FetchHistory loads masked command history entries for mode from the daemon
// via cmd.history without accessing daemon storage directly.
func (b *RemoteEditorBackend) FetchHistory(ctx context.Context, mode EditorMode, limit int) ([]string, error) {
	b.mu.Lock()
	client := b.client
	defaultCtx := b.ctx
	b.mu.Unlock()
	if ctx == nil {
		ctx = defaultCtx
	}
	return fetchRemoteHistory(ctx, client, mode, limit)
}

func fetchRemoteHistory(ctx context.Context, client *protocol.ClientSession, mode EditorMode, limit int) ([]string, error) {
	if client == nil {
		return nil, nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if limit <= 0 {
		limit = remoteHistoryDefaultLimit
	}
	resp, err := client.CmdHistory(ctx, protocol.CmdHistoryRequest{
		Mode:  mode.String(),
		Limit: limit,
	})
	if err != nil {
		return nil, err
	}
	if resp.Error != nil {
		return nil, protocol.PayloadToOperErr(resp.Error)
	}
	return slices.Clone(resp.Entries), nil
}

// ExecuteConfigCommand sends one editor verb over config.exec, reconciles the
// local ClientSession shadow mirror (auto-issuing config.tree on full-resync,
// delta error, or generation mismatch), and updates hints, diff gutter, and
// confirm-prompt state.
func (b *RemoteEditorBackend) ExecuteConfigCommand(req contract.ConfigCommandRequest) (contract.ConfigCommandResult, error) {
	var (
		confirmAction contract.CommitAction
		confirmSecs   int
	)
	fields := strings.Fields(req.Line)
	if len(fields) >= 2 && fields[0] == cmdTop {
		fields = fields[1:]
	}
	if len(fields) >= 2 && fields[0] == cmdCommit {
		if parsed, parseErr := contract.ParseCommit(fields[1:]); parseErr == nil {
			confirmAction = parsed.Action
			confirmSecs = parsed.Seconds
		}
	}

	b.mu.Lock()
	autoEnterPending := false
	var autoEnterDeadline int64
	if !b.entered {
		if err := b.enterLocked(b.ctx); err != nil {
			b.mu.Unlock()
			return contract.ConfigCommandResult{}, err
		}
		autoEnterPending = b.confirmPending
		autoEnterDeadline = b.confirmDeadlineUnix
	}
	tracker := b.confirmTracker
	ctx := b.ctx
	gen := b.gen
	client := b.client
	b.mu.Unlock()

	if tracker != nil && autoEnterPending {
		if openErr := tracker.Open(ctx, 0, autoEnterDeadline); openErr == nil {
			b.mu.Lock()
			b.confirmTracked = true
			b.mu.Unlock()
		}
	}

	resp, err := client.ConfigExec(ctx, protocol.ConfigExecRequest{
		Line:       req.Line,
		Path:       slices.Clone(req.Path),
		Generation: gen,
		Content:    req.Content,
		ShowHints:  req.ShowHints,
	})
	if err != nil {
		return contract.ConfigCommandResult{}, err
	}

	mirrorLines, mirrorGen, _, needsResync := client.ConfigMirror()

	b.mu.Lock()
	if resp.Error != nil {
		b.hints = slices.Clone(resp.ValidationHints)
		b.gutter = resp.DiffGutter
		b.exitSafe = resp.ExitSafe
		b.confirmPrompt = ""
		b.awaitingConfirm = false
		b.mu.Unlock()
		return contract.ConfigCommandResult{}, protocol.PayloadToOperErr(resp.Error)
	}

	if resp.Exited {
		outPath := slices.Clone(resp.Path)
		b.resetExitedLocked()
		b.mu.Unlock()
		return contract.ConfigCommandResult{
			Path:      outPath,
			Navigated: resp.Navigated,
			Output:    resp.Output,
			Feedback:  resp.Feedback,
			Input:     resp.Input,
			ShowHints: resp.ShowHints,
		}, nil
	}

	needFullResync := needsResync ||
		(resp.TreeDelta != nil && resp.TreeDelta.FullResync) ||
		resp.Generation != mirrorGen

	if needFullResync {
		if treeErr := b.syncTreeLocked(b.ctx); treeErr != nil {
			b.mu.Unlock()
			return contract.ConfigCommandResult{}, treeErr
		}
		if len(resp.Path) > 0 {
			b.path = slices.Clone(resp.Path)
		}
	} else {
		b.gen = resp.Generation
		b.lines = slices.Clone(mirrorLines)
		b.hints = slices.Clone(resp.ValidationHints)
		b.gutter = resp.DiffGutter
		b.exitSafe = resp.ExitSafe
		b.path = slices.Clone(resp.Path)
		b.invalidateSearchCacheLocked()
		if diffGutterIsZero(resp.DiffGutter) {
			b.baselineLines = slices.Clone(b.lines)
			b.hasBaseline = true
		}
	}

	b.exited = false
	b.confirmPrompt = resp.ConfirmPrompt
	b.awaitingConfirm = resp.ConfirmPrompt != ""
	switch resp.Feedback {
	case "changes column disabled", "changes: disabled", "All columns disabled":
		b.diffGutterDisabled = true
	case "changes column enabled", "changes: enabled", "All columns enabled":
		b.diffGutterDisabled = false
	}

	var (
		openConfirm  bool
		closeConfirm bool
	)
	if resp.ConfirmPrompt == "" {
		switch confirmAction {
		case contract.CommitConfirmed, contract.CommitMonitored:
			openConfirm = true
			b.confirmPending = true
			b.confirmDeadlineUnix = time.Now().Add(time.Duration(confirmSecs) * time.Second).Unix()
		case contract.CommitAccept, contract.CommitAbort:
			closeConfirm = true
			b.confirmPending = false
			b.confirmDeadlineUnix = 0
			b.confirmTracked = false
		case contract.CommitActionUnspecified, contract.CommitNow, contract.CommitVerify:
		}
	}

	result := contract.ConfigCommandResult{
		Path:      slices.Clone(b.path),
		Navigated: resp.Navigated,
		Output:    resp.Output,
		Feedback:  resp.Feedback,
		Input:     resp.Input,
		ShowHints: resp.ShowHints,
	}
	b.mu.Unlock()

	if tracker != nil {
		if openConfirm {
			if openErr := tracker.Open(ctx, confirmSecs, 0); openErr == nil {
				b.mu.Lock()
				b.confirmTracked = true
				b.mu.Unlock()
			}
		} else if closeConfirm {
			tracker.Close()
		}
	}

	return result, nil
}

// Dirty reports whether the remote candidate holds pending uncommitted edits.
func (b *RemoteEditorBackend) Dirty() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.hasChangesLocked()
}

// HasPendingChanges reports whether leaving the remote editor needs the
// operator's answer: pending changes the daemon did not report safe to leave.
func (b *RemoteEditorBackend) HasPendingChanges() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.exitSafe {
		return false
	}
	return b.hasChangesLocked()
}

func (b *RemoteEditorBackend) hasChangesLocked() bool {
	if b.exited {
		return false
	}
	if !b.entered {
		return false
	}
	if !diffGutterIsZero(b.gutter) {
		return true
	}
	if b.hasBaseline && !slices.Equal(b.lines, b.baselineLines) {
		return true
	}
	return false
}

// CandidateLines returns a detached copy of the current shadow candidate lines.
func (b *RemoteEditorBackend) CandidateLines() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return slices.Clone(b.lines)
}

// BaselineLines returns a detached copy of the committed baseline lines and
// whether a baseline snapshot is established.
func (b *RemoteEditorBackend) BaselineLines() ([]string, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if !b.hasBaseline {
		return nil, false
	}
	return slices.Clone(b.baselineLines), true
}

// ValidationHints returns a detached copy of the latest daemon validation hints.
func (b *RemoteEditorBackend) ValidationHints() []protocol.ValidationHint {
	b.mu.Lock()
	defer b.mu.Unlock()
	return slices.Clone(b.hints)
}

// DiffGutterEnabled reports whether the diff gutter is enabled for display.
func (b *RemoteEditorBackend) DiffGutterEnabled() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return !b.diffGutterDisabled
}

// RecoverableSecrets reports whether the daemon released recoverable secrets.
func (b *RemoteEditorBackend) RecoverableSecrets() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.recoverable
}

// AdoptableNotice formats an operator notice listing adoptable prior sessions
// and the commands to resume or discard them.
func (b *RemoteEditorBackend) AdoptableNotice() string {
	b.mu.Lock()
	adoptable := slices.Clone(b.adoptable)
	b.mu.Unlock()
	if len(adoptable) == 0 {
		return ""
	}
	var out textbuf.Buffer
	for _, sess := range adoptable {
		out.Str("Your earlier session ").Str(sess.SessionID).Str(" left ")
		writePendingChangeCount(&out, sess.ChangeCount)
		out.Str(":\n")
		out.Str("  to take them over, run: ").Str(cmdResume).Byte(' ').Str(cmdSession).Byte(' ').Str(sess.SessionID).Byte('\n')
		out.Str("  to drop them, run: ").Str(cmdDiscard).Byte(' ').Str(cmdSession).Byte(' ').Str(sess.SessionID).Byte('\n')
	}
	out.Str("To take over every earlier session at once, run: ").
		Str(cmdResume).Byte(' ').Str(cmdSession).Byte(' ').Str(cmdAll).Byte('\n')
	return out.String()
}

// ConfirmPrompt returns the active daemon confirmation prompt, if any.
func (b *RemoteEditorBackend) ConfirmPrompt() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.confirmPrompt
}

// Exited reports whether configuration mode has exited on the daemon.
func (b *RemoteEditorBackend) Exited() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.exited
}

// Path returns the latest daemon configuration context path.
func (b *RemoteEditorBackend) Path() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return slices.Clone(b.path)
}

// ConfirmStatus reports whether a confirmed commit window is pending and its
// deadline Unix timestamp.
func (b *RemoteEditorBackend) ConfirmStatus() (bool, int64) {
	b.mu.Lock()
	tracker := b.confirmTracker
	tracked := b.confirmTracked
	pending := b.confirmPending
	deadline := b.confirmDeadlineUnix
	b.mu.Unlock()
	if tracker != nil && tracked {
		return tracker.Status()
	}
	return pending, deadline
}

// SearchSetView renders flat `set ...` lines from the local shadow candidate
// lines for zero-round-trip `/` search, caching by generation and line count.
func (b *RemoteEditorBackend) SearchSetView() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.searchCacheReady && b.searchCacheGen == b.gen && b.searchCacheLen == len(b.lines) {
		return b.searchCacheText
	}
	text := shadowLinesToSetView(b.lines)
	b.searchCacheGen = b.gen
	b.searchCacheLen = len(b.lines)
	b.searchCacheText = text
	b.searchCacheReady = true
	return text
}

func (b *RemoteEditorBackend) invalidateSearchCacheLocked() {
	b.searchCacheReady = false
	b.searchCacheText = ""
}

func diffGutterIsZero(g protocol.DiffGutterSummary) bool {
	return g.Added == 0 && g.Modified == 0 && g.Deleted == 0
}

func validationErrorsFromHints(hints []protocol.ValidationHint) (errs, warns []ConfigValidationError) {
	for _, h := range hints {
		msg := h.Message
		if msg == "" && h.Why != "" {
			msg = h.Why
		}
		entry := ConfigValidationError{
			Line:     h.Line,
			Message:  msg,
			Severity: h.Severity,
		}
		if strings.EqualFold(h.Severity, severityWarning) {
			warns = append(warns, entry)
			continue
		}
		if entry.Severity == "" {
			entry.Severity = severityError
		}
		errs = append(errs, entry)
	}
	return errs, warns
}

func shadowLinesToSetView(lines []string) string {
	if len(lines) == 0 {
		return ""
	}
	var stack [][]string
	var hasChild []bool
	var out []string
	var lineBuf textbuf.Buffer

	for _, rawLine := range lines {
		trimmed := strings.TrimSpace(rawLine)
		if trimmed == "" {
			continue
		}
		if strings.HasPrefix(trimmed, "#") {
			continue
		}
		trimmed = strings.TrimSpace(strings.TrimPrefix(trimmed, "inactive:"))
		if trimmed == "}" {
			if len(stack) > 0 {
				top := len(stack) - 1
				if !hasChild[top] {
					lineBuf.Reset(32)
					lineBuf.Str(cmdSet)
					for _, frame := range stack {
						for _, tok := range frame {
							lineBuf.Byte(' ').Str(quoteSearchToken(tok))
						}
					}
					out = append(out, lineBuf.String())
				}
				stack = stack[:top]
				hasChild = hasChild[:top]
			}
			continue
		}
		if header, ok := strings.CutSuffix(trimmed, "{"); ok {
			header = strings.TrimSpace(header)
			words := tokenizeCommand(header)
			if len(words) > 0 {
				if len(hasChild) > 0 {
					hasChild[len(hasChild)-1] = true
				}
				stack = append(stack, words)
				hasChild = append(hasChild, false)
			}
			continue
		}

		stmt := strings.TrimSpace(strings.TrimSuffix(trimmed, ";"))
		words := tokenizeCommand(stmt)
		if len(words) == 0 {
			continue
		}
		if len(hasChild) > 0 {
			hasChild[len(hasChild)-1] = true
		}

		lineBuf.Reset(len(stmt) + 32)
		lineBuf.Str(cmdSet)
		for _, frame := range stack {
			for _, tok := range frame {
				lineBuf.Byte(' ').Str(quoteSearchToken(tok))
			}
		}
		for _, tok := range words {
			lineBuf.Byte(' ').Str(quoteSearchToken(tok))
		}
		out = append(out, lineBuf.String())
	}

	if len(out) == 0 {
		return ""
	}
	return textbuf.Join(out, "\n")
}

func quoteSearchToken(tok string) string {
	if tok == "" {
		return `""`
	}
	if strings.ContainsAny(tok, " \t") {
		var tb textbuf.Buffer
		return tb.Byte('"').Str(tok).Byte('"').String()
	}
	return tok
}

// sliceConfigLinesAtPath extracts the hierarchical display lines under path from
// full root lines, returning the rendered subtree text and a 1-based display-to-root
// line mapping so validation hints highlight the matching rows.
func sliceConfigLinesAtPath(lines, path []string) (string, map[int]int) {
	if len(lines) == 0 {
		return "", nil
	}
	if len(path) == 0 {
		return textbuf.Join(lines, "\n"), nil
	}

	depthMatched := 0
	var stack []int // token count pushed per open block
	collecting := false
	blockDepth := 0
	var collected []string
	var rootLineNums []int
	baseIndent := ""
	hasBaseIndent := false

	for idx, rawLine := range lines {
		rootLine := idx + 1
		trimmed := strings.TrimSpace(rawLine)
		if trimmed == "" && !collecting {
			continue
		}
		clean := strings.TrimSpace(strings.TrimPrefix(trimmed, "inactive:"))

		if collecting {
			if clean == "}" {
				if blockDepth == 0 {
					break
				}
				blockDepth--
			} else if strings.HasSuffix(clean, "{") {
				blockDepth++
			}
			lineOut := rawLine
			if !hasBaseIndent {
				baseIndent = leadingWhitespace(rawLine)
				hasBaseIndent = true
			}
			if baseIndent != "" && strings.HasPrefix(rawLine, baseIndent) {
				lineOut = rawLine[len(baseIndent):]
			}
			collected = append(collected, lineOut)
			rootLineNums = append(rootLineNums, rootLine)
			continue
		}

		if clean == "}" {
			if len(stack) > 0 {
				depthMatched -= stack[len(stack)-1]
				stack = stack[:len(stack)-1]
			}
			continue
		}

		if header, ok := strings.CutSuffix(clean, "{"); ok {
			header = strings.TrimSpace(header)
			words := tokenizeCommand(header)
			matched := 0
			if depthMatched < len(path) && len(words) > 0 && depthMatched+len(words) <= len(path) {
				if slices.Equal(words, path[depthMatched:depthMatched+len(words)]) {
					matched = len(words)
				}
			}
			stack = append(stack, matched)
			depthMatched += matched
			if depthMatched == len(path) {
				collecting = true
				blockDepth = 0
			}
			continue
		}

		// Handle folded single-line container statement (e.g. `bgp router-id 192.0.2.1`).
		stmt := strings.TrimSpace(strings.TrimSuffix(clean, ";"))
		words := tokenizeCommand(stmt)
		rem := len(path) - depthMatched
		if rem > 0 && len(words) > rem && slices.Equal(words[:rem], path[depthMatched:]) {
			collected = append(collected, joinTokensWithQuotes(words[rem:]))
			rootLineNums = append(rootLineNums, rootLine)
			break
		}
	}

	if len(collected) == 0 {
		return "", nil
	}
	mapping := make(map[int]int, len(rootLineNums))
	for i, rootLine := range rootLineNums {
		mapping[i+1] = rootLine
	}
	return textbuf.Join(collected, "\n"), mapping
}

// hydrateRemoteHistory seeds recall entries (or a remote load refusal) for
// mode without writing local storage, updating both active history and saved
// mode state.
func (m *Model) hydrateRemoteHistory(mode EditorMode, entries []string, loadErr error) {
	if m.history == nil {
		return
	}
	if loadErr != nil {
		m.history.setLoadError(mode, loadErr)
		return
	}
	m.history.hydrate(mode, entries)
	if m.mode != mode {
		saved := m.modeStates[mode]
		saved.histSnap = historySnapshot{entries: slices.Clone(entries), idx: -1}
		m.modeStates[mode] = saved
	}
}

func (m *Model) syncRemoteValidation() {
	if m.editor != nil {
		return
	}
	hooks, ok := m.editorBackend.(RemoteEditorHooks)
	if !ok {
		return
	}
	m.validationErrors, m.validationWarnings = validationErrorsFromHints(hooks.ValidationHints())
}

func (m *Model) syncRemoteEditorState() {
	if m.editor != nil {
		return
	}
	hooks, ok := m.editorBackend.(RemoteEditorHooks)
	if !ok {
		return
	}
	m.syncRemoteValidation()
	if path := hooks.Path(); len(path) > 0 {
		m.contextPath = path
	}
	if pending, deadlineUnix := hooks.ConfirmStatus(); pending && !m.confirmTimerActive {
		m.confirmTimerActive = true
		if deadlineUnix > 0 {
			m.confirmSecondsLeft = max(int(time.Until(time.Unix(deadlineUnix, 0)).Seconds()), 1)
		}
	}
}

func (m *Model) syncRemoteModeEntry() {
	if m.editor != nil {
		return
	}
	hooks, ok := m.editorBackend.(RemoteEditorHooks)
	if !ok {
		return
	}
	m.syncRemoteEditorState()
	if notice := hooks.AdoptableNotice(); notice != "" {
		m.setViewportText(notice)
		return
	}
	m.showConfigContent()
}

func (m *Model) enterRemoteConfig() tea.Cmd {
	hooks, ok := m.editorBackend.(RemoteEditorHooks)
	if !ok {
		return func() tea.Msg {
			return commandResultMsg{result: commandResult{changedMode: cmdConfigure}}
		}
	}
	wait, done := m.dispatch.reserve()
	return func() tea.Msg {
		if !m.dispatch.await(wait) {
			done()
			return nil
		}
		if err := hooks.EnterConfig(context.Background()); err != nil {
			return commandResultMsg{err: err, turnDone: done}
		}
		return commandResultMsg{
			result:   commandResult{changedMode: cmdConfigure},
			turnDone: done,
		}
	}
}

func (m *Model) exitRemoteConfigCmd() tea.Cmd {
	hooks, ok := m.editorBackend.(RemoteEditorHooks)
	// refuse-by-default: guards decideExit -- a plain EditorBackend without RemoteEditorHooks has no remote config.exit RPC
	if !ok {
		return nil
	}
	status := m.statusMessage
	wait, done := m.dispatch.reserve()
	return func() tea.Msg {
		if !m.dispatch.await(wait) {
			done()
			return nil
		}
		err := hooks.ExitConfig(context.Background())
		return commandResultMsg{
			result:   commandResult{statusMessage: status},
			err:      err,
			turnDone: done,
		}
	}
}
