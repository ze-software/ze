//go:build ze_ssh

// Design: docs/architecture/api/ipc_protocol.md -- ze-cli EditorController over daemon *cli.Editor.
// Design: docs/guide/config-editor.md -- session identity, secret masking, confirm window, and audit.
// Related: cli_subsystem.go -- cliSubsystemBackend owning this controller.
// Related: session_factory.go -- shares newSessionEditorWithHooks, CommitOrigin, and masking contract.

package hub

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"

	tea "charm.land/bubbletea/v2"

	"github.com/ze-software/ze/internal/component/cli"
	"github.com/ze-software/ze/internal/component/cli/contract"
	"github.com/ze-software/ze/internal/component/cli/protocol"
	zeconfig "github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/audit"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/sourceaccess"
)

// cliSubsystemEditor adapts daemon *cli.Editor and cli.Model to
// protocol.EditorController and candidateSnapshotter.
//
// Safe for concurrent use; all editor and model mutations serialize under mu.
type cliSubsystemEditor struct {
	backend *cliSubsystemBackend

	mu              sync.Mutex
	modelOpen       bool
	ed              *cli.Editor
	model           cli.Model
	configHistory   *cli.History
	namedConfig     string
	daemonOwnConfig bool
	gen             uint64
	awaitingConfirm bool
	// news is what other sessions did since the editor stream last took it.
	news editorStreamPayload
}

func newCLISubsystemEditor(backend *cliSubsystemBackend) *cliSubsystemEditor {
	return &cliSubsystemEditor{backend: backend}
}

func (e *cliSubsystemEditor) Enter(_ context.Context, req protocol.ConfigEnterRequest) (protocol.ConfigEnterResponse, error) {
	configPath, namedConfig, daemonOwn, err := e.backend.resolveTargetConfig(req.Config)
	if err != nil {
		return protocol.ConfigEnterResponse{}, err
	}
	if err := e.backend.checkConfigModeAvailable(configPath, namedConfig); err != nil {
		return protocol.ConfigEnterResponse{}, err
	}

	e.mu.Lock()
	defer e.mu.Unlock()

	if e.modelOpen {
		if e.namedConfig == namedConfig && e.daemonOwnConfig == daemonOwn {
			return e.buildEnterResponseLocked(), nil
		}
		e.closeLocked()
	}

	var ed *cli.Editor
	if daemonOwn {
		ed, err = newSessionEditorWithHooks(
			e.backend.params.Store,
			configPath,
			e.backend.sessCtx.User,
			sessionOriginSSH,
			e.backend.reloadFn,
			e.backend.reloadWithOrigin,
			cli.LiveVerifyHook(e.backend.liveVerify),
		)
	} else {
		ed, err = newSessionEditor(
			e.backend.params.Store,
			configPath,
			e.backend.sessCtx.User,
			sessionOriginSSH,
			nil,
		)
	}
	if err != nil {
		return protocol.ConfigEnterResponse{}, err
	}
	if namedConfig == "" {
		ed.SetRunningPasswordSource(e.backend.params.RunningConfig)
	}

	model, err := cli.NewModel(ed, cli.FilesystemAuthorityDaemon)
	if err != nil {
		return protocol.ConfigEnterResponse{}, errors.Join(err, ed.Close())
	}

	model.SetAuditRecorder(e.backend.recorder, audit.SSH, e.backend.sessCtx.User, e.backend.sessCtx.RemoteAddr)
	if daemonOwn {
		origin := sourceaccess.RemoteCommitOrigin(sourceaccess.SurfaceSSH, e.backend.sessCtx.User, e.backend.sessCtx.RemoteAddr, false, e.backend.sessCtx.SupportsConfirm)
		origin.LocalAddr = e.backend.sessCtx.LocalAddr
		origin.LocalPort = e.backend.sessCtx.LocalPort
		origin.NetworkInstance = e.backend.sessCtx.NetworkInstance
		origin.SupportsConfirm = true
		model.SetCommitOrigin(origin)
		ed.SetMonitoredSession(e.backend.sessCtx.Monitored)
	} else {
		model.SetCommitOrigin(sourceaccess.LocalCommitOrigin())
	}
	model.SetConfigAuthorizer(e.backend.authorize, namedConfig)
	if e.backend.sessCtx.Server != nil {
		model.SetLineResolver(e.backend.sessCtx.Server.LineResolver())
	}
	model.SetRefusalReporter(sshModelRefusalReporter(e.backend.params.APIServer, e.backend.sessCtx.User, e.backend.sessCtx.RemoteAddr))
	model.SetRegisteredOperational(e.backend.registeredOperational())

	cfgHistory := cli.NewHistory(e.backend.params.Store, e.backend.sessCtx.User)
	model.SetHistory(cfgHistory)
	if e.backend.executor != nil {
		model.SetCommandExecutor(cliExecutor(e.backend.executor))
	}

	if nextM, _ := model.Update(tea.WindowSizeMsg{Width: 120, Height: 40}); true {
		if m, ok := nextM.(cli.Model); ok {
			model = m
		}
	}

	e.ed = ed
	e.model = model
	e.configHistory = cfgHistory
	e.namedConfig = namedConfig
	e.daemonOwnConfig = daemonOwn
	e.modelOpen = true
	if e.gen == 0 {
		e.gen = 1
	}
	e.awaitingConfirm = false

	return e.buildEnterResponseLocked(), nil
}

func (e *cliSubsystemEditor) buildEnterResponseLocked() protocol.ConfigEnterResponse {
	lines := e.candidateLinesLocked()
	confirmPending, _ := currentConfirmStatus()
	var confirmDeadline int64
	if w := daemonConfirmWindow.Load(); w != nil {
		if status, open := w.Status(); open {
			confirmDeadline = status.Deadline.Unix()
		}
	}
	return protocol.ConfigEnterResponse{
		SessionID:           e.ed.SessionID(),
		Generation:          e.gen,
		BaselineHash:        protocol.HashLines(lines),
		Lines:               lines,
		RecoverableSecrets:  e.canSeeRecoverableSecretsLocked(),
		ValidationHints:     e.validationHintsLocked(),
		DiffGutter:          e.diffGutterLocked(),
		ExitSafe:            e.model.ExitSafe(),
		AdoptableSessions:   e.adoptableSessionsLocked(),
		ConfirmPending:      confirmPending,
		ConfirmDeadlineUnix: confirmDeadline,
		Path:                slices.Clone(e.model.ContextPath()),
	}
}

func (e *cliSubsystemEditor) Exec(_ context.Context, req protocol.ConfigExecRequest) (protocol.ConfigExecResponse, error) {
	e.mu.Lock()
	defer e.mu.Unlock()

	if !e.modelOpen {
		return protocol.ConfigExecResponse{}, opererr.New(
			"configuration mode is not active",
			"enter configuration mode before running editor commands",
			"configure",
		)
	}
	if e.ed == nil {
		return protocol.ConfigExecResponse{}, opererr.New(
			"configuration mode is not active",
			"enter configuration mode before running editor commands",
			"configure",
		)
	}

	trimmed := strings.TrimSpace(req.Line)
	if trimmed == "" {
		if req.Content == nil {
			return protocol.ConfigExecResponse{
				Generation:      e.gen,
				Path:            slices.Clone(e.model.ContextPath()),
				ShowHints:       req.ShowHints,
				ValidationHints: e.validationHintsLocked(),
				DiffGutter:      e.diffGutterLocked(),
				ExitSafe:        e.model.ExitSafe(),
			}, nil
		}
	}

	prevPath := slices.Clone(e.model.ContextPath())

	if req.Content != nil {
		words, parseErr := cli.ParseCommandWords(req.Line)
		if parseErr != nil {
			return e.refuseNonLoadContentResponse(prevPath), nil
		}
		tokens := words.Tokens()
		if len(tokens) == 0 {
			return e.refuseNonLoadContentResponse(prevPath), nil
		}
		if tokens[0] != "load" {
			return e.refuseNonLoadContentResponse(prevPath), nil
		}
		perm, gated := cli.ConfigPermission(tokens[0])
		if gated {
			if !authorizeScopedPermission(e.backend.authorize, e.namedConfig, perm) {
				scopedPerm := scopedPermissionName(e.namedConfig, perm)
				refusal := opererr.New(
					fmt.Sprintf("%s: %s", plugin.UnauthorizedMessage, scopedPerm),
					"your authorization profile does not allow loading configuration content",
					fmt.Sprintf("ask an administrator for a profile whose edit section allows %#q", scopedPerm),
				)
				payload := operErrPayloadFromExec(refusal)
				return protocol.ConfigExecResponse{
					Generation:      e.gen,
					Path:            prevPath,
					Error:           &payload,
					ValidationHints: e.validationHintsLocked(),
					DiffGutter:      e.diffGutterLocked(),
					ExitSafe:        e.model.ExitSafe(),
				}, nil
			}
		}
		if e.configHistory != nil {
			_, _ = e.configHistory.Record(cli.ModeConfig, prevPath, req.Line) //nolint:errcheck // History write errors are exposed on Snapshot/LastWriteError.
		}
		answer, loadErr := e.ed.ExecuteConfigCommand(contract.ConfigCommandRequest{
			Line:      req.Line,
			Path:      prevPath,
			Content:   req.Content,
			ShowHints: req.ShowHints,
		})
		if loadErr != nil {
			// refuse-by-default: guards protocol.ServerSession -- ConfigExecResponse.Error carries the load refusal without dropping config mode
			return protocol.ConfigExecResponse{
				Generation:      e.gen,
				Path:            prevPath,
				Error:           operErrPayloadPtrFromExec(loadErr),
				ValidationHints: e.validationHintsLocked(),
				DiffGutter:      e.diffGutterLocked(),
				ExitSafe:        e.model.ExitSafe(),
			}, nil
		}
		e.refreshModelAfterLoadLocked()
		e.gen++
		return protocol.ConfigExecResponse{
			Generation:      e.gen,
			Path:            slices.Clone(answer.Path),
			Navigated:       answer.Navigated,
			Output:          answer.Output,
			Feedback:        answer.Feedback,
			Input:           answer.Input,
			ShowHints:       answer.ShowHints,
			ValidationHints: e.validationHintsLocked(),
			DiffGutter:      e.diffGutterLocked(),
			ExitSafe:        e.model.ExitSafe(),
		}, nil
	}

	if e.awaitingConfirm {
		e.runConfirmKeyLocked(trimmed)
	} else {
		e.model.SetInput(req.Line)
		nextM, cmd := e.model.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
		e.applyModelResultLocked(nextM, cmd)
	}

	if execErr := e.model.Error(); execErr != nil {
		// refuse-by-default: guards protocol.ServerSession -- ConfigExecResponse.Error carries the editor refusal without dropping config mode
		return protocol.ConfigExecResponse{
			Generation:      e.gen,
			Path:            slices.Clone(e.model.ContextPath()),
			ShowHints:       req.ShowHints,
			Error:           operErrPayloadPtrFromExec(execErr),
			ValidationHints: e.validationHintsLocked(),
			DiffGutter:      e.diffGutterLocked(),
			ExitSafe:        e.model.ExitSafe(),
		}, nil
	}

	exited := e.model.Mode() == cli.ModeOperational
	status := e.model.StatusMessage()
	confirmPrompt := ""
	if !exited && strings.HasPrefix(status, "Pending changes.") {
		confirmPrompt = status
		e.awaitingConfirm = true
	} else {
		e.awaitingConfirm = false
	}

	e.gen++
	newPath := slices.Clone(e.model.ContextPath())
	navigated := !slices.Equal(prevPath, newPath)
	output := ""
	if shouldEmitViewportOutput(trimmed, status) {
		output = e.model.ViewportContent()
	}

	resp := protocol.ConfigExecResponse{
		Generation:      e.gen,
		Path:            newPath,
		Navigated:       navigated,
		Output:          output,
		Feedback:        status,
		ShowHints:       req.ShowHints,
		Exited:          exited,
		ConfirmPrompt:   confirmPrompt,
		ValidationHints: e.validationHintsLocked(),
		DiffGutter:      e.diffGutterLocked(),
		ExitSafe:        e.model.ExitSafe(),
	}
	if exited {
		e.closeLocked()
	}
	return resp, nil
}

func (e *cliSubsystemEditor) refuseNonLoadContentResponse(prevPath []string) protocol.ConfigExecResponse {
	refusal := opererr.New(
		"configuration content may only be attached to a load command",
		"only load consumes attached configuration content; other editor commands must be sent without content",
		"send the command without content, or use 'load terminal merge'",
	)
	payload := operErrPayloadFromExec(refusal)
	// refuse-by-default: guards protocol.ServerSession -- ConfigExecResponse.Error carries the non-load content refusal without dropping config mode
	return protocol.ConfigExecResponse{
		Generation:      e.gen,
		Path:            prevPath,
		Error:           &payload,
		ValidationHints: e.validationHintsLocked(),
		DiffGutter:      e.diffGutterLocked(),
		ExitSafe:        e.model.ExitSafe(),
	}
}

func (e *cliSubsystemEditor) Tree(_ context.Context, _ protocol.ConfigTreeRequest) (protocol.ConfigTreeResponse, error) {
	e.mu.Lock()
	defer e.mu.Unlock()

	if !e.modelOpen {
		return protocol.ConfigTreeResponse{}, opererr.New(
			"configuration mode is not active",
			"enter configuration mode before requesting the candidate tree",
			"configure",
		)
	}
	if e.ed == nil {
		return protocol.ConfigTreeResponse{}, opererr.New(
			"configuration mode is not active",
			"enter configuration mode before requesting the candidate tree",
			"configure",
		)
	}
	lines := e.candidateLinesLocked()
	return protocol.ConfigTreeResponse{
		Generation:      e.gen,
		BaselineHash:    protocol.HashLines(lines),
		Lines:           lines,
		ValidationHints: e.validationHintsLocked(),
		DiffGutter:      e.diffGutterLocked(),
		ExitSafe:        e.model.ExitSafe(),
		Path:            slices.Clone(e.model.ContextPath()),
	}, nil
}

func (e *cliSubsystemEditor) Exit(_ context.Context, _ protocol.ConfigExitRequest) (protocol.ConfigExitResponse, error) {
	e.close()
	return protocol.ConfigExitResponse{Exited: true}, nil
}

// CandidateLines implements ServerSession's candidateSnapshotter interface so
// ServerSession computes incremental tree-delta patches cleanly after Exec.
func (e *cliSubsystemEditor) CandidateLines() []string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.candidateLinesLocked()
}

func (e *cliSubsystemEditor) workingTree() *zeconfig.Tree {
	e.mu.Lock()
	defer e.mu.Unlock()
	if !e.modelOpen {
		return nil
	}
	if e.ed == nil {
		return nil
	}
	return e.ed.Tree()
}

func (e *cliSubsystemEditor) historySnapshot() ([]string, bool, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if !e.modelOpen {
		return nil, false, nil
	}
	if e.configHistory == nil {
		return nil, false, nil
	}
	entries, err := e.configHistory.Snapshot(cli.ModeConfig)
	return entries, true, err
}

func (e *cliSubsystemEditor) close() {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.closeLocked()
}

func (e *cliSubsystemEditor) closeLocked() {
	if !e.modelOpen {
		return
	}
	e.modelOpen = false
	e.awaitingConfirm = false
	if err := e.model.Close(); err != nil {
		_ = err // Best-effort cleanup during session close.
	}
	if e.ed != nil {
		if err := e.ed.Close(); err != nil {
			_ = err // Best-effort cleanup during session close.
		}
		e.ed = nil
	}
	e.configHistory = nil
}

const maxModelCmdSteps = 32

func (e *cliSubsystemEditor) applyModelResultLocked(nextM tea.Model, cmd tea.Cmd) {
	if m, ok := nextM.(cli.Model); ok {
		e.model = m
	}
	if cmd == nil {
		return
	}
	queue := []tea.Cmd{cmd}
	for range maxModelCmdSteps {
		if len(queue) == 0 {
			break
		}
		cur := queue[0]
		queue = queue[1:]
		if cur == nil {
			continue
		}
		msg := cur()
		if msg == nil {
			continue
		}
		if _, isTimer := msg.(cli.TimerMsg); isTimer {
			continue
		}
		if _, isQuit := msg.(tea.QuitMsg); isQuit {
			continue
		}
		if batch, ok := msg.(tea.BatchMsg); ok {
			queue = append(queue, batch...)
			continue
		}
		nextM, nextCmd := e.model.Update(msg)
		if m, ok := nextM.(cli.Model); ok {
			e.model = m
		}
		if nextCmd != nil {
			queue = append(queue, nextCmd)
		}
	}
}

func (e *cliSubsystemEditor) runConfirmKeyLocked(answer string) {
	key := tea.KeyPressMsg{Text: answer}
	if strings.EqualFold(answer, "esc") || strings.EqualFold(answer, "escape") {
		key = tea.KeyPressMsg{Code: tea.KeyEsc}
	}
	nextM, cmd := e.model.Update(key)
	e.applyModelResultLocked(nextM, cmd)
}

func (e *cliSubsystemEditor) refreshModelAfterLoadLocked() {
	e.model.SetInput("")
	nextM, cmd := e.model.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	e.applyModelResultLocked(nextM, cmd)
}

func (e *cliSubsystemEditor) canSeeRecoverableSecretsLocked() bool {
	if e.ed == nil {
		return false
	}
	return authorizeScopedPermission(e.backend.authorize, e.namedConfig, plugin.ConfigAuthCommit)
}

func (e *cliSubsystemEditor) candidateLinesLocked() []string {
	if e.ed == nil {
		return nil
	}
	masked := e.ed.DisplayContentAtPath(nil)
	if e.canSeeRecoverableSecretsLocked() && strings.Contains(masked, zeconfig.SecretDataPlaceholder) {
		if recTree, err := e.ed.RecoverableTree(); err == nil && recTree != nil {
			if schema, schemaErr := zeconfig.YANGSchema(); schemaErr == nil && schema != nil {
				return splitCandidateLines(zeconfig.FormScreen.Serialize(recTree, schema))
			}
		}
	}
	return splitCandidateLines(masked)
}

func (e *cliSubsystemEditor) validationHintsLocked() []protocol.ValidationHint {
	errs := e.model.ValidationErrors()
	warns := e.model.ValidationWarnings()
	if len(errs) == 0 && len(warns) == 0 {
		return nil
	}
	pos := e.model.ContextPath()
	hints := make([]protocol.ValidationHint, 0, len(errs)+len(warns))
	for _, item := range errs {
		hints = append(hints, validationHintFromCLI(item, pos))
	}
	for _, item := range warns {
		hints = append(hints, validationHintFromCLI(item, pos))
	}
	return hints
}

func (e *cliSubsystemEditor) diffGutterLocked() protocol.DiffGutterSummary {
	if e.ed == nil {
		return protocol.DiffGutterSummary{}
	}
	orig := splitCandidateLines(e.ed.DisplayOriginalContentAtPath(nil))
	cand := splitCandidateLines(e.ed.DisplayContentAtPath(nil))
	delta := protocol.ComputeTreeDelta(0, 1, orig, cand)
	if delta.FullResync {
		return protocol.DiffGutterSummary{Modified: max(len(orig), len(cand))}
	}
	var summary protocol.DiffGutterSummary
	for _, p := range delta.Patches {
		switch p.Op {
		case protocol.TreePatchInsert:
			summary.Added += len(p.Lines)
		case protocol.TreePatchDelete:
			summary.Deleted += p.DeleteCount
		case protocol.TreePatchReplace:
			common := min(p.DeleteCount, len(p.Lines))
			summary.Modified += common
			if len(p.Lines) > p.DeleteCount {
				summary.Added += len(p.Lines) - p.DeleteCount
			} else if p.DeleteCount > len(p.Lines) {
				summary.Deleted += p.DeleteCount - len(p.Lines)
			}
		}
	}
	return summary
}

func (e *cliSubsystemEditor) adoptableSessionsLocked() []protocol.AdoptableSession {
	if e.ed == nil {
		return nil
	}
	ids := e.ed.ResumableSessions()
	if len(ids) == 0 {
		return nil
	}
	out := make([]protocol.AdoptableSession, 0, len(ids))
	for _, sid := range ids {
		user, origin, start := parseEditSessionID(sid)
		out = append(out, protocol.AdoptableSession{
			SessionID:   sid,
			User:        user,
			Origin:      origin,
			StartTime:   start,
			ChangeCount: len(e.ed.PendingChanges(sid)),
		})
	}
	return out
}

func validationHintFromCLI(item cli.ConfigValidationError, pos []string) protocol.ValidationHint {
	fix := ""
	if item.Fix != nil {
		fix = cli.FrameFix(*item.Fix, pos)
	}
	return protocol.ValidationHint{
		Line:     item.Line,
		Severity: item.Severity,
		Message:  item.Text(pos),
		Fix:      fix,
	}
}

func parseEditSessionID(sid string) (user, origin, start string) {
	beforeAt, afterAt, hasAt := strings.Cut(sid, "@")
	if !hasAt {
		return "", "", ""
	}
	user = beforeAt
	beforePct, afterPct, hasPct := strings.Cut(afterAt, "%")
	if !hasPct {
		return user, afterAt, ""
	}
	return user, beforePct, afterPct
}

func splitCandidateLines(text string) []string {
	if text == "" {
		return nil
	}
	trimmed := strings.TrimSuffix(text, "\n")
	if trimmed == "" {
		return nil
	}
	return strings.Split(trimmed, "\n")
}

func shouldEmitViewportOutput(trimmed, status string) bool {
	if strings.HasPrefix(status, "commit blocked") {
		return true
	}
	if strings.HasPrefix(status, "Commit blocked") {
		return true
	}
	fields := strings.Fields(trimmed)
	if len(fields) == 0 {
		return false
	}
	verb := fields[0]
	if verb == "top" && len(fields) > 1 {
		verb = fields[1]
	}
	switch verb {
	case "show", "errors", "history", "run", "help", "?", "resume", "commit", "save":
		return true
	default:
		return false
	}
}

// Verify compile-time interface compliance for ServerSession candidate delta hook.
var _ interface {
	protocol.EditorController
	CandidateLines() []string
} = (*cliSubsystemEditor)(nil)
