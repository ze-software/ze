// Design: docs/architecture/core-design.md -- Antigravity hook JSON protocol adapter
// Related: runtime.go -- Run dispatches Claude and Antigravity payloads through one check chain
package hookruntime

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/ze-software/ze/internal/core/textbuf"
	lepath "github.com/ze-software/ze/internal/le/le/path"
)

const (
	// antigravityReadLineCap is the maximum number of lines Antigravity's
	// read_file tool returns in one call.
	antigravityReadLineCap = 800
	// antigravityReadByteCap is the maximum number of bytes Antigravity's
	// read_file tool returns in one call.
	antigravityReadByteCap = 46080

	antigravitySourceMetadataEnv   = "ANTIGRAVITY_SOURCE_METADATA"
	antigravityRootConversationEnv = "ANTIGRAVITY_ROOT_CONVERSATION_ID"

	// malformedAntigravityAgentID is an intentionally invalid agent id carrying
	// a path separator so lepath.ValidAgentID and AgentFingerprint reject it
	// when ANTIGRAVITY_SOURCE_METADATA is present but malformed or missing a
	// usable conversation id.
	malformedAntigravityAgentID = "antigravity-subagent/malformed"

	agEventPreToolUse   = "PreToolUse"
	agEventPostToolUse  = "PostToolUse"
	agEventSessionStart = "SessionStart"
	agEventStop         = "Stop"

	agDecisionAllow    = "allow"
	agDecisionDeny     = "deny"
	agDecisionContinue = "continue"
)

type antigravityEventKind uint8

const (
	antigravityEventUnspecified antigravityEventKind = iota
	antigravityEventPreToolUse
	antigravityEventPostToolUse
	antigravityEventSessionStart
	antigravityEventStop
)

// antigravityToolCall is the tool invocation carried by Antigravity PreToolUse
// and PostToolUse hook payloads.
type antigravityToolCall struct {
	ID   string         `json:"id"`
	Name string         `json:"name"`
	Args map[string]any `json:"args"`
}

// antigravityPayload is the protojson camelCase hook envelope Antigravity sends
// on stdin to SessionStart, PreToolUse, PostToolUse, and Stop hooks.
type antigravityPayload struct {
	ConversationID     string               `json:"conversationId"`
	RootConversationID string               `json:"rootConversationId"`
	WorkspacePaths     []string             `json:"workspacePaths"`
	TranscriptPath     string               `json:"transcriptPath"`
	HookEventName      string               `json:"hookEventName"`
	Cwd                string               `json:"cwd"`
	ToolCall           *antigravityToolCall `json:"toolCall"`
	Error              string               `json:"error"`
	ContinuationActive bool                 `json:"continuationActive"`
	TerminationReason  string               `json:"terminationReason"`
}

type antigravityDecisionOutput struct {
	Decision string `json:"decision"`
	Reason   string `json:"reason,omitempty"`
}

type antigravitySystemMessage struct {
	SystemMessage string `json:"systemMessage"`
}

type antigravityInjectStep struct {
	SystemMessage antigravitySystemMessage `json:"systemMessage"`
}

type antigravityInjectOutput struct {
	InjectSteps []antigravityInjectStep `json:"injectSteps"`
}

type synthesizedReadFile struct {
	FilePath   string `json:"filePath"`
	Content    string `json:"content"`
	StartLine  int    `json:"startLine"`
	NumLines   int    `json:"numLines"`
	TotalLines int    `json:"totalLines"`
}

type synthesizedReadResponse struct {
	Type string              `json:"type"`
	File synthesizedReadFile `json:"file"`
}

// parseAntigravityPayload detects an Antigravity hook envelope from raw stdin
// bytes. Claude Code payloads carry snake_case fields (tool_name, session_id,
// agent_id, agent_type, tool_use_id, tool_input) and bypass Antigravity
// translation unchanged.
func parseAntigravityPayload(raw []byte, claude Payload) (*antigravityPayload, bool) {
	if claude.ToolName != "" {
		return nil, false
	}
	if claude.SessionID != nil {
		return nil, false
	}
	if claude.AgentID != "" {
		return nil, false
	}
	if claude.AgentType != "" {
		return nil, false
	}
	if claude.ToolUseID != "" {
		return nil, false
	}
	if len(claude.ToolInput) != 0 {
		return nil, false
	}
	var ag antigravityPayload
	if err := json.Unmarshal(raw, &ag); err != nil {
		return nil, false
	}
	if ag.HookEventName != "" {
		return &ag, true
	}
	if ag.ToolCall != nil {
		return &ag, true
	}
	if ag.ConversationID != "" {
		return &ag, true
	}
	return nil, false
}

// resolveAntigravityRoot resolves the repository root for an Antigravity hook
// call, preferring the workspace path matching ag.Cwd (or the first non-empty
// workspace path), then CLAUDE_PROJECT_DIR, and finally lepath.Root().
func resolveAntigravityRoot(ag *antigravityPayload) (string, bool) {
	if workspace := matchingWorkspacePath(ag.WorkspacePaths, ag.Cwd); workspace != "" {
		return workspace, true
	}
	if dir := os.Getenv("CLAUDE_PROJECT_DIR"); dir != "" {
		return dir, true
	}
	resolved, err := lepath.Root()
	if err != nil {
		return "", false
	}
	return resolved, true
}

func matchingWorkspacePath(workspaces []string, cwd string) string {
	best := ""
	if cwd != "" {
		cleanCwd := filepath.Clean(cwd)
		for _, ws := range workspaces {
			if ws == "" {
				continue
			}
			cleanWS := filepath.Clean(ws)
			relative, err := filepath.Rel(cleanWS, cleanCwd)
			if err != nil {
				continue
			}
			if !insideRoot(filepath.ToSlash(relative)) {
				continue
			}
			if len(cleanWS) > len(best) {
				best = cleanWS
			}
		}
		if best != "" {
			return best
		}
	}
	for _, ws := range workspaces {
		if ws != "" {
			return filepath.Clean(ws)
		}
	}
	return ""
}

// resolveAntigravityIdentity maps Antigravity's conversationId,
// ANTIGRAVITY_SOURCE_METADATA, ANTIGRAVITY_ROOT_CONVERSATION_ID, and payload
// rootConversationId onto hookruntime's parent session id and optional subagent
// id, matching internal/le/le/path/known_session.go. Valid metadata with an
// absent or empty rootConversationId falls back to
// ANTIGRAVITY_ROOT_CONVERSATION_ID and then payloadRootID; when all three are
// empty the caller is a main thread. Malformed metadata or a subagent whose
// root/conversation id is unusable preserves subagent status with an empty
// session id so bashAgentIdentity and bashSubagentHeavy fail closed.
func resolveAntigravityIdentity(conversationID, payloadRootID string) (sessionID, agentID string, sessionPresent bool) {
	var rootID string
	if rawMeta := os.Getenv(antigravitySourceMetadataEnv); rawMeta != "" {
		var meta struct {
			RootConversationID string `json:"rootConversationId"`
		}
		// refuse-by-default: guards bashAgentIdentity -- malformed ANTIGRAVITY_SOURCE_METADATA keeps subagent status with an empty session id so bashAgentIdentity and bashSubagentHeavy fail closed
		if err := json.Unmarshal([]byte(rawMeta), &meta); err != nil {
			return "", malformedSubagentID(conversationID), true
		}
		rootID = meta.RootConversationID
	}
	if rootID == "" {
		rootID = os.Getenv(antigravityRootConversationEnv)
	}
	if rootID == "" {
		rootID = payloadRootID
	}
	if rootID == "" {
		return resolveMainAntigravityIdentity(conversationID)
	}
	if !lepath.ValidSessionID(rootID) {
		return "", malformedSubagentID(conversationID), true
	}
	if conversationID == "" {
		return "", malformedAntigravityAgentID, true
	}
	if !lepath.ValidSessionID(conversationID) {
		return "", conversationID, true
	}
	if rootID == conversationID {
		return conversationID, "", true
	}
	return rootID, conversationID, true
}

func resolveMainAntigravityIdentity(conversationID string) (sessionID, agentID string, sessionPresent bool) {
	if conversationID == "" {
		return "", "", false
	}
	if !lepath.ValidSessionID(conversationID) {
		return "", "", true
	}
	return conversationID, "", true
}

func malformedSubagentID(conversationID string) string {
	if conversationID != "" {
		return conversationID
	}
	return malformedAntigravityAgentID
}

// translateAntigravityPayload converts one Antigravity hook envelope into the
// canonical hookruntime Payload so both harnesses share one check chain.
func translateAntigravityPayload(ag *antigravityPayload, root string) Payload {
	sessionID, agentID, sessionPresent := resolveAntigravityIdentity(ag.ConversationID, ag.RootConversationID)
	payload := Payload{
		Cwd:            ag.Cwd,
		TranscriptPath: ag.TranscriptPath,
		StopHookActive: ag.ContinuationActive,
		AgentID:        agentID,
	}
	if sessionPresent {
		payload.SessionID = sessionID
	}
	if ag.ToolCall == nil {
		return payload
	}
	payload.ToolUseID = ag.ToolCall.ID
	args := ag.ToolCall.Args
	switch ag.ToolCall.Name {
	case "run_command":
		payload.ToolName = toolBash
		payload.ToolInput = map[string]any{
			probeBashInput: stringInput(args, "CommandLine"),
		}
	case "write_file":
		payload.ToolName = toolWrite
		path := resolveAntigravityPath(stringInput(args, "Path"), root, ag.Cwd)
		content := stringInput(args, "Content")
		if ag.HookEventName == agEventPreToolUse {
			if appendMode, ok := args["Append"].(bool); ok && appendMode {
				content = prependExistingFile(path, content)
			}
		}
		payload.ToolInput = map[string]any{
			toolInputFilePath: path,
			"content":         content,
		}
	case "edit_file":
		translateAntigravityEdit(&payload, args, root, ag.Cwd)
	case "read_file":
		translateAntigravityRead(&payload, ag, args, root)
	case "invoke_subagent":
		payload.ToolName = toolAgent
		payload.ToolInput = map[string]any{
			"prompt": stringInput(args, "Prompt"),
		}
	default:
		payload.ToolName = ag.ToolCall.Name
	}
	return payload
}

// translateAntigravityEdit maps Antigravity's edit_file arguments onto either
// Edit (single Target/Replacement) or MultiEdit (non-empty Edits array).
func translateAntigravityEdit(payload *Payload, args map[string]any, root, cwd string) {
	resolved := resolveAntigravityPath(stringInput(args, "Path"), root, cwd)
	if rawEdits, ok := args["Edits"].([]any); ok && len(rawEdits) > 0 {
		edits := make([]any, 0, len(rawEdits))
		for _, raw := range rawEdits {
			item, _ := raw.(map[string]any)
			edits = append(edits, map[string]any{
				"old_string":  stringInput(item, "Target"),
				"new_string":  stringInput(item, "Replacement"),
				"replace_all": true,
			})
		}
		payload.ToolName = toolMultiEdit
		payload.ToolInput = map[string]any{
			toolInputFilePath: resolved,
			"edits":           edits,
		}
		return
	}
	payload.ToolName = toolEdit
	payload.ToolInput = map[string]any{
		toolInputFilePath: resolved,
		"old_string":      stringInput(args, "Target"),
		"new_string":      stringInput(args, "Replacement"),
		"replace_all":     true,
	}
}

// translateAntigravityRead maps Antigravity's read_file arguments onto Read's
// offset/limit schema and synthesizes ToolResponse on successful PostToolUse
// calls so recordSectionRead and recordSourceRead record exact read spans.
func translateAntigravityRead(payload *Payload, ag *antigravityPayload, args map[string]any, root string) {
	path := resolveAntigravityPath(stringInput(args, "Path"), root, ag.Cwd)
	input := map[string]any{
		toolInputFilePath: path,
	}
	startArg, hasStart := intInput(args, "StartLine")
	endArg, hasEnd := intInput(args, "EndLine")
	byteOffset, hasByteOffset := intInput(args, "ByteOffset")
	start := 1
	if hasStart && startArg > 0 {
		input["offset"] = float64(startArg)
		start = startArg
	}
	limit := antigravityReadLineCap
	if hasEnd && endArg > 0 {
		span := max(0, endArg-start+1)
		limit = min(antigravityReadLineCap, span)
	}
	if hasByteOffset && byteOffset > 0 {
		input["limit"] = float64(0)
		payload.ToolName = toolRead
		payload.ToolInput = input
		return
	}
	input["limit"] = float64(limit)
	payload.ToolName = toolRead
	payload.ToolInput = input
	if ag.HookEventName != agEventPostToolUse {
		return
	}
	if ag.Error != "" {
		return
	}
	if path == "" {
		input["limit"] = float64(0)
		return
	}
	response, returnedLines, byteCapped := synthesizeReadResponse(path, start, endArg, hasEnd)
	if response == nil {
		input["limit"] = float64(0)
		return
	}
	payload.ToolResponse = response
	if byteCapped {
		input["limit"] = float64(returnedLines)
	}
}

// synthesizeReadResponse builds a Read ToolResponse payload from disk for a
// successful Antigravity read_file call, matching observedSourceRange's text
// normalization (UTF-8, BOM, CRLF, preserving trailing newline line count) and
// read_file's 800-line and 46080-byte caps.
func synthesizeReadResponse(path string, startLine, endArg int, hasEnd bool) (raw json.RawMessage, numLines int, byteCapped bool) {
	data, err := os.ReadFile(path) //nolint:gosec // the path read_file itself read
	if err != nil {
		return nil, 0, false
	}
	if len(data) == 0 {
		return nil, 0, false
	}
	if !utf8.Valid(data) {
		return nil, 0, false
	}
	text := strings.TrimPrefix(string(data), "\ufeff")
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.TrimSuffix(text, "\r")
	lines := strings.Split(text, "\n")
	totalLines := len(lines)
	if startLine < 1 {
		startLine = 1
	}
	if startLine > totalLines {
		return nil, 0, false
	}
	endLine := totalLines
	if hasEnd && endArg > 0 {
		endLine = min(endArg, totalLines)
	}
	if endLine < startLine {
		return nil, 0, false
	}
	endLine = min(endLine, startLine+antigravityReadLineCap-1)
	selected := lines[startLine-1 : endLine]
	var content textbuf.Buffer
	for _, line := range selected {
		sep := 0
		if numLines > 0 {
			sep = 1
		}
		if content.Len()+sep+len(line) > antigravityReadByteCap {
			byteCapped = true
			break
		}
		if sep > 0 {
			content.Byte('\n')
		}
		content.Str(line)
		numLines++
	}
	if numLines == 0 {
		return nil, 0, false
	}
	encoded, err := json.Marshal(synthesizedReadResponse{
		Type: readResponseTypeText,
		File: synthesizedReadFile{
			FilePath:   path,
			Content:    content.String(),
			StartLine:  startLine,
			NumLines:   numLines,
			TotalLines: totalLines,
		},
	})
	if err != nil {
		return nil, 0, false
	}
	return encoded, numLines, byteCapped
}

// prependExistingFile prepends an existing regular file's contents to an
// Append write_file payload so pre-write guards see the full resulting file.
func prependExistingFile(path, appended string) string {
	if path == "" {
		return appended
	}
	info, err := os.Stat(path)
	if err != nil {
		return appended
	}
	if !info.Mode().IsRegular() {
		return appended
	}
	existing, err := os.ReadFile(path) //nolint:gosec // the path write_file itself appends to
	if err != nil {
		return appended
	}
	return string(existing) + appended
}

// resolveAntigravityPath resolves a relative tool path against cwd first, then
// root. When neither exists on disk yet (such as a new write_file target), it
// joins against cwd when non-empty, else root.
func resolveAntigravityPath(path, root, cwd string) string {
	if path == "" {
		return ""
	}
	if filepath.IsAbs(path) {
		return filepath.Clean(path)
	}
	if cwd != "" {
		candidate := filepath.Join(cwd, path)
		if _, err := os.Stat(candidate); err == nil {
			return filepath.Clean(candidate)
		}
	}
	if root != "" {
		candidate := filepath.Join(root, path)
		if _, err := os.Stat(candidate); err == nil {
			return filepath.Clean(candidate)
		}
	}
	if cwd != "" {
		return filepath.Clean(filepath.Join(cwd, path))
	}
	if root != "" {
		return filepath.Clean(filepath.Join(root, path))
	}
	return filepath.Clean(path)
}

func intInput(input map[string]any, key string) (int, bool) {
	raw, ok := input[key]
	if !ok {
		return 0, false
	}
	number, ok := raw.(float64)
	if !ok {
		return 0, false
	}
	return int(number), true
}

func resolveAntigravityEvent(kind string, ag *antigravityPayload) antigravityEventKind {
	switch ag.HookEventName {
	case agEventPreToolUse:
		return antigravityEventPreToolUse
	case agEventPostToolUse:
		return antigravityEventPostToolUse
	case agEventSessionStart:
		return antigravityEventSessionStart
	case agEventStop:
		return antigravityEventStop
	}
	switch kind {
	case probeBashAction, hookPretoolWriteEdit, hookPretoolAgent:
		return antigravityEventPreToolUse
	case hookKindSessionStart:
		return antigravityEventSessionStart
	case hookBlockPrematureStop, hookSessionEndSummary, hookRuleCoverageReport:
		return antigravityEventStop
	default:
		return antigravityEventPostToolUse
	}
}

func runAntigravityEnvelope(kind string, ag *antigravityPayload, out, errOut io.Writer) int {
	if kind == hookSessionID {
		payload := translateAntigravityPayload(ag, "")
		return runSessionID(context{payload: payload}, out, errOut)
	}
	resolvedRoot, ok := resolveAntigravityRoot(ag)
	// refuse-by-default: guards writeAntigravityFailOpen -- hook protocol fails open with valid JSON when no checkout root can be resolved
	if !ok {
		writeAntigravityFailOpen(kind, ag, out)
		return 0
	}
	payload := translateAntigravityPayload(ag, resolvedRoot)
	ctx, ok := newContext(payload, resolvedRoot)
	// refuse-by-default: guards writeAntigravityFailOpen -- hook protocol fails open with valid JSON when context construction fails
	if !ok {
		writeAntigravityFailOpen(kind, ag, out)
		return 0
	}
	ctx.call.antigravity = true
	return runAntigravity(kind, ag, ctx, out, errOut)
}

func runAntigravity(kind string, ag *antigravityPayload, ctx context, out, errOut io.Writer) int {
	recordCoordActivity("antigravity", kind, ag.HookEventName, ctx.payload)
	switch resolveAntigravityEvent(kind, ag) {
	case antigravityEventPreToolUse:
		runAntigravityPreToolUse(kind, ctx, out, errOut)
	case antigravityEventPostToolUse:
		runAntigravityPostToolUse(kind, ag, ctx, out, errOut)
	case antigravityEventSessionStart:
		runAntigravitySessionStart(ctx, out)
	case antigravityEventStop:
		runAntigravityStop(kind, ag, ctx, out)
	case antigravityEventUnspecified:
		writeAntigravityEmpty(out)
	}
	return 0
}

func runAntigravityPreToolUse(kind string, ctx context, out, errOut io.Writer) {
	action, ok := nativeHookActions[kind]
	if !ok {
		var bufOut, bufErr bytes.Buffer
		code, known := runLifecycleHook(kind, ctx, &bufOut, &bufErr)
		if known && code >= 2 {
			reason := strings.TrimSpace(stripANSI(bufErr.String()))
			if reason == "" {
				reason = strings.TrimSpace(stripANSI(bufOut.String()))
			}
			writeAntigravityDecision(out, agDecisionDeny, reason)
			return
		}
		if known && code == 1 && bufErr.Len() != 0 {
			_, _ = errOut.Write(bufErr.Bytes()) //nolint:errcheck // hook protocol
		}
		writeAntigravityDecision(out, agDecisionAllow, "")
		return
	}
	if !oneOf(ctx.tool, action.tools...) {
		writeAntigravityDecision(out, agDecisionAllow, "")
		return
	}
	results := make([]verdict, 0, len(action.checks))
	for _, check := range action.checks {
		if result := check(ctx); result != nil {
			results = append(results, *result)
			ctx.call.refused = ctx.call.refused || result.code >= 2
		}
	}
	worst, messages := shownVerdicts(results)
	if worst >= 2 {
		reason := strings.TrimSpace(stripANSI(strings.Join(messages, "\n")))
		writeAntigravityDecision(out, agDecisionDeny, reason)
		return
	}
	if worst == 1 && len(messages) > 0 {
		fmt.Fprintln(errOut, strings.Join(messages, "\n")) //nolint:errcheck // hook protocol
	}
	writeAntigravityDecision(out, agDecisionAllow, "")
}

func runAntigravityPostToolUse(kind string, ag *antigravityPayload, ctx context, out, errOut io.Writer) {
	// A failed tool call must not record read/spawn markers or run post-write
	// checks/formatters against an edit that did not apply.
	if ag.Error != "" {
		writeAntigravityEmpty(out)
		return
	}
	if action, ok := nativeHookActions[kind]; ok {
		if oneOf(ctx.tool, action.tools...) {
			results := make([]verdict, 0, len(action.checks))
			for _, check := range action.checks {
				if result := check(ctx); result != nil {
					results = append(results, *result)
					ctx.call.refused = ctx.call.refused || result.code >= 2
				}
			}
			if _, messages := shownVerdicts(results); len(messages) != 0 {
				fmt.Fprintln(errOut, strings.Join(messages, "\n")) //nolint:errcheck // hook protocol
			}
		}
		writeAntigravityEmpty(out)
		return
	}
	var bufOut, bufErr bytes.Buffer
	runLifecycleHook(kind, ctx, &bufOut, &bufErr)
	if bufErr.Len() != 0 {
		_, _ = errOut.Write(bufErr.Bytes()) //nolint:errcheck // hook protocol
	}
	writeAntigravityEmpty(out)
}

const antigravityStartupNotice = "Antigravity notes:\n" +
	"- Antigravity does not expand @/path includes in AGENTS.md: read ai/META-DECISIONS.md, ai/rules/CORE.md, and ai/rules/TRIGGERS.md before acting.\n" +
	"- Before delegating repository work, define ze-read and ze-work from ai/agents/ze-read.md and ai/agents/ze-work.md via define_subagent."

func runAntigravitySessionStart(ctx context, out io.Writer) {
	var startOut, startErr bytes.Buffer
	hookSessionStart(ctx, &startOut, &startErr)
	var text textbuf.Buffer
	if base := strings.TrimSpace(startOut.String()); base != "" {
		text.Str(base).Str("\n\n")
	}
	text.Str(antigravityStartupNotice)
	if fromSubagent(ctx) {
		var subOut bytes.Buffer
		hookSubagentContext(ctx, &subOut)
		if subText := extractSubagentContext(subOut.Bytes()); subText != "" {
			text.Str("\n\n").Str(subText)
		}
	}
	writeAntigravityJSON(out, antigravityInjectOutput{
		InjectSteps: []antigravityInjectStep{
			{SystemMessage: antigravitySystemMessage{SystemMessage: text.String()}},
		},
	})
}

// extractSubagentContext unwraps hookSubagentContext's additionalContext JSON
// envelope into plain text for Antigravity's systemMessage step.
func extractSubagentContext(raw []byte) string {
	var envelope struct {
		HookSpecificOutput struct {
			AdditionalContext string `json:"additionalContext"`
		} `json:"hookSpecificOutput"`
	}
	if err := json.Unmarshal(raw, &envelope); err == nil {
		if text := strings.TrimSpace(envelope.HookSpecificOutput.AdditionalContext); text != "" {
			return text
		}
	}
	return strings.TrimSpace(string(raw))
}

func canContinueStop(ag *antigravityPayload) bool {
	if ag.ContinuationActive {
		return false
	}
	if ag.TerminationReason == "" {
		return true
	}
	return ag.TerminationReason == "NO_TOOL_CALL"
}

func runAntigravityStop(kind string, ag *antigravityPayload, ctx context, out io.Writer) {
	var stopOut, stopErr bytes.Buffer
	stopCode, known := runLifecycleHook(kind, ctx, &stopOut, &stopErr)
	if known && kind == hookBlockPrematureStop && stopCode >= 2 && canContinueStop(ag) {
		reason := strings.TrimSpace(stripANSI(stopErr.String()))
		if reason == "" {
			reason = strings.TrimSpace(stripANSI(stopOut.String()))
		}
		writeAntigravityDecision(out, agDecisionContinue, reason)
		return
	}
	writeAntigravityEmpty(out)
}

func writeAntigravityFailOpen(kind string, ag *antigravityPayload, out io.Writer) {
	if resolveAntigravityEvent(kind, ag) == antigravityEventPreToolUse {
		writeAntigravityDecision(out, agDecisionAllow, "")
		return
	}
	writeAntigravityEmpty(out)
}

func writeAntigravityDecision(out io.Writer, decision, reason string) {
	writeAntigravityJSON(out, antigravityDecisionOutput{
		Decision: decision,
		Reason:   reason,
	})
}

func writeAntigravityEmpty(out io.Writer) {
	_, _ = io.WriteString(out, "{}\n") //nolint:errcheck // hook protocol
}

func writeAntigravityJSON(out io.Writer, value any) {
	encoder := json.NewEncoder(out)
	encoder.SetEscapeHTML(false)
	_ = encoder.Encode(value) //nolint:errcheck // hook protocol
}

// stripANSI removes ANSI SGR escape sequences (CSI ... m) from text so JSON
// denial and continuation reasons contain plain text.
func stripANSI(text string) string {
	if !strings.ContainsRune(text, '\x1b') {
		return text
	}
	var cleaned textbuf.Buffer
	for index := 0; index < len(text); {
		if next, ok := ansiSGREnd(text, index); ok {
			index = next
			continue
		}
		cleaned.Byte(text[index])
		index++
	}
	return cleaned.String()
}

// ansiSGREnd reports whether an ANSI SGR sequence starts at start in text and
// returns the byte offset immediately after its terminating 'm'.
func ansiSGREnd(text string, start int) (int, bool) {
	if text[start] != '\x1b' {
		return 0, false
	}
	if start+1 >= len(text) {
		return 0, false
	}
	if text[start+1] != '[' {
		return 0, false
	}
	end := start + 2
	for end < len(text) && isANSIParamByte(text[end]) {
		end++
	}
	if end >= len(text) {
		return 0, false
	}
	if text[end] != 'm' {
		return 0, false
	}
	return end + 1, true
}

func isANSIParamByte(ch byte) bool {
	if ch >= '0' && ch <= '9' {
		return true
	}
	return ch == ';'
}
