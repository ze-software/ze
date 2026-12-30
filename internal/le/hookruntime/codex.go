// Design: docs/architecture/core-design.md -- Codex hook JSON protocol adapter
// Related: runtime.go -- Run dispatches Claude, Antigravity, and Codex payloads through one check chain
package hookruntime

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"os"
	"strings"

	lepath "github.com/ze-software/ze/internal/le/le/path"
)

const (
	codexEventPreToolUse = "PreToolUse"
	codexDecisionDeny    = "deny"
)

type codexPayload struct {
	SessionID      any            `json:"session_id"`
	ToolName       string         `json:"tool_name"`
	ToolInput      map[string]any `json:"tool_input"`
	ToolUseID      string         `json:"tool_use_id"`
	TranscriptPath string         `json:"transcript_path"`
	Cwd            string         `json:"cwd"`
	WorkspaceCwd   string         `json:"workspace_cwd"`
	WorkspaceRoots []string       `json:"workspace_roots"`
	HookEventName  string         `json:"hook_event_name"`
}

type codexHookSpecificOutput struct {
	HookEventName            string `json:"hookEventName"`
	PermissionDecision       string `json:"permissionDecision"`
	PermissionDecisionReason string `json:"permissionDecisionReason,omitempty"`
}

type codexHookResponse struct {
	HookSpecificOutput codexHookSpecificOutput `json:"hookSpecificOutput"`
}

func isCodexShellTool(name string) bool {
	switch name {
	case "shell", "exec_command", "shell_command", "local_shell":
		return true
	default:
		return false
	}
}

// parseCodexPayload detects a Codex hook JSON envelope from raw stdin bytes.
// Ordinary Claude Code Bash payloads carry tool_name="Bash" with
// tool_input["command"] and no workspace_cwd/workspace_roots/cmd fields, so they
// stay on the Claude Code path.
func parseCodexPayload(raw []byte) (*codexPayload, bool) {
	var cx codexPayload
	if err := json.Unmarshal(raw, &cx); err != nil {
		return nil, false
	}
	if cx.WorkspaceCwd != "" || len(cx.WorkspaceRoots) > 0 {
		return &cx, true
	}
	if _, hasCmd := cx.ToolInput["cmd"].(string); hasCmd {
		return &cx, true
	}
	if isCodexShellTool(cx.ToolName) {
		return &cx, true
	}
	return nil, false
}

// resolveCodexRoot resolves the Ze checkout containing Codex's cwd or
// workspace_roots. When cwd or workspace_roots explicitly target a non-Ze
// directory, it answers false so Codex fails open outside Ze checkouts.
func resolveCodexRoot(cx *codexPayload) (string, bool) {
	cwd := cx.Cwd
	if cwd == "" {
		cwd = cx.WorkspaceCwd
	}
	if cwd != "" {
		if root, ok := lepath.CheckoutContaining(cwd); ok {
			return root, true
		}
	}
	if ws := matchingWorkspacePath(cx.WorkspaceRoots, cwd); ws != "" {
		if root, ok := lepath.CheckoutContaining(ws); ok {
			return root, true
		}
	}
	if cwd != "" || len(cx.WorkspaceRoots) > 0 {
		return "", false
	}
	if dir := os.Getenv("CLAUDE_PROJECT_DIR"); dir != "" && lepath.IsCheckout(dir) {
		return dir, true
	}
	resolved, err := lepath.Root()
	if err != nil || !lepath.IsCheckout(resolved) {
		return "", false
	}
	return resolved, true
}

func translateCodexPayload(cx *codexPayload) Payload {
	cwd := cx.Cwd
	if cwd == "" {
		cwd = cx.WorkspaceCwd
	}
	input := maps.Clone(cx.ToolInput)
	if input == nil {
		input = map[string]any{}
	}
	toolName := cx.ToolName
	_, hasCmd := input["cmd"].(string)
	_, hasCommand := input["command"].(string)
	if isCodexShellTool(cx.ToolName) || hasCmd || hasCommand {
		toolName = toolBash
		if cmd, ok := input["cmd"].(string); ok && !hasCommand {
			input["command"] = cmd
		}
	}
	return Payload{
		SessionID:      cx.SessionID,
		ToolName:       toolName,
		ToolInput:      input,
		ToolUseID:      cx.ToolUseID,
		TranscriptPath: cx.TranscriptPath,
		Cwd:            cwd,
	}
}

func runCodexEnvelope(kind string, cx *codexPayload, out, errOut io.Writer) int {
	if kind == hookSessionID {
		payload := translateCodexPayload(cx)
		return runSessionID(context{payload: payload}, out, errOut)
	}
	root, ok := resolveCodexRoot(cx)
	if !ok {
		writeCodexEmpty(out)
		return 0
	}
	payload := translateCodexPayload(cx)
	ctx, ok := newContext(payload, root)
	if !ok {
		writeCodexEmpty(out)
		return 0
	}
	recordCoordActivity("codex", kind, cx.HookEventName, payload)
	action, ok := nativeHookActions[kind]
	if !ok {
		var bufOut, bufErr bytes.Buffer
		code, known := runLifecycleHook(kind, ctx, &bufOut, &bufErr)
		if known && code >= 2 {
			reason := strings.TrimSpace(stripANSI(bufErr.String()))
			if reason == "" {
				reason = strings.TrimSpace(stripANSI(bufOut.String()))
			}
			writeCodexDeny(out, reason)
			return 0
		}
		writeCodexEmpty(out)
		return 0
	}
	if !oneOf(ctx.tool, action.tools...) {
		writeCodexEmpty(out)
		return 0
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
		writeCodexDeny(out, reason)
		return 0
	}
	if worst == 1 && len(messages) > 0 {
		fmt.Fprintln(errOut, strings.Join(messages, "\n")) //nolint:errcheck // hook protocol
	}
	writeCodexEmpty(out)
	return 0
}

func writeCodexDeny(out io.Writer, reason string) {
	writeAntigravityJSON(out, codexHookResponse{
		HookSpecificOutput: codexHookSpecificOutput{
			HookEventName:            codexEventPreToolUse,
			PermissionDecision:       codexDecisionDeny,
			PermissionDecisionReason: reason,
		},
	})
}

func writeCodexEmpty(out io.Writer) {
	_, _ = io.WriteString(out, "{}\n") //nolint:errcheck // hook protocol
}
