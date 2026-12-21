// Design: docs/architecture/ai-assistant.md -- compact 7-tool bridge with secret masking and byte cap
// Detail: runner.go -- wires buildTools and systemPrompt into Fantasy agent

package runner

import (
	"context"
	"regexp"
	"unicode/utf8"

	"charm.land/fantasy"

	"github.com/ze-software/ze/internal/component/ai"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const systemPrompt = `You are the Ze Network OS configuration assistant.
You MUST never commit configuration automatically. You may only stage changes with candidate_set or candidate_delete, check them with candidate_validate, and inspect them with candidate_diff.
The human operator reviews 'show config diff' and explicitly runs 'commit' or 'commit confirmed'.
Use ze_reference, show_skill, and ze_execute to inspect state before staging changes.
In ze_execute, finite read-only queries (show, resolve) run directly; operational action commands (request, clear, create, send, update, cache, debug) require interactive [y/N] operator confirmation before running; commit, recursive request ai, config mutations (set, delete), continuous monitor, '| save', and '| log' are always refused.`

const (
	toolZeReference       = "ze_reference"
	toolShowSkill         = "show_skill"
	toolZeExecute         = "ze_execute"
	toolCandidateSet      = "candidate_set"
	toolCandidateDelete   = "candidate_delete"
	toolCandidateDiff     = "candidate_diff"
	toolCandidateValidate = "candidate_validate"
)

type referenceInput struct {
	Query string `json:"query,omitempty" description:"Optional section or keyword filter"`
}

type showSkillInput struct {
	Name string `json:"name,omitempty" description:"Skill name (ze, ze-config, ze-diagnostics, ze-commands, ze-agent); empty lists skills"`
}

type executeInput struct {
	Command string `json:"command" description:"Ze operational CLI command to run"`
}

type candidateSetInput struct {
	Statement string `json:"statement" description:"One configuration set statement without leading 'set'"`
}

type candidateDeleteInput struct {
	Statement string `json:"statement" description:"One configuration delete statement without leading 'delete'"`
}

type emptyToolInput struct{}

func buildTools(bridge ai.ToolBridge, maxBytes int, emit func(ai.Event)) []fantasy.AgentTool {
	return []fantasy.AgentTool{
		fantasy.NewAgentTool(
			toolZeReference,
			"Read Ze command, RPC, plugin, family, and config reference.",
			func(ctx context.Context, input referenceInput, _ fantasy.ToolCall) (fantasy.ToolResponse, error) {
				return runCompactTool(ctx, toolZeReference, maxBytes, emit, func(callCtx context.Context) (string, error) {
					return bridge.Reference(callCtx, input.Query)
				}), nil
			},
		),
		fantasy.NewAgentTool(
			toolShowSkill,
			"Read a bundled Ze workflow guide, or leave name empty to list available skills.",
			func(ctx context.Context, input showSkillInput, _ fantasy.ToolCall) (fantasy.ToolResponse, error) {
				return runCompactTool(ctx, toolShowSkill, maxBytes, emit, func(callCtx context.Context) (string, error) {
					return bridge.ShowSkill(callCtx, input.Name)
				}), nil
			},
		),
		fantasy.NewAgentTool(
			toolZeExecute,
			"Run a Ze CLI command under the operator's RBAC profile. Read-only queries (show, resolve) run directly; operational action commands (request, clear, create, send, update, cache, debug) prompt the operator for [y/N] confirmation; commit, request ai, set/delete, monitor, '| save', and '| log' are always refused.",
			func(ctx context.Context, input executeInput, _ fantasy.ToolCall) (fantasy.ToolResponse, error) {
				return runCompactTool(ctx, toolZeExecute, maxBytes, emit, func(callCtx context.Context) (string, error) {
					return bridge.Execute(callCtx, input.Command)
				}), nil
			},
		),
		fantasy.NewAgentTool(
			toolCandidateSet,
			"Stage one configuration set statement in the operator's candidate config without committing.",
			func(ctx context.Context, input candidateSetInput, _ fantasy.ToolCall) (fantasy.ToolResponse, error) {
				return runCompactTool(ctx, toolCandidateSet, maxBytes, emit, func(callCtx context.Context) (string, error) {
					return bridge.CandidateSet(callCtx, input.Statement)
				}), nil
			},
		),
		fantasy.NewAgentTool(
			toolCandidateDelete,
			"Stage one configuration delete statement in the operator's candidate config without committing.",
			func(ctx context.Context, input candidateDeleteInput, _ fantasy.ToolCall) (fantasy.ToolResponse, error) {
				return runCompactTool(ctx, toolCandidateDelete, maxBytes, emit, func(callCtx context.Context) (string, error) {
					return bridge.CandidateDelete(callCtx, input.Statement)
				}), nil
			},
		),
		fantasy.NewAgentTool(
			toolCandidateDiff,
			"Show the masked candidate configuration diff against running config.",
			func(ctx context.Context, _ emptyToolInput, _ fantasy.ToolCall) (fantasy.ToolResponse, error) {
				return runCompactTool(ctx, toolCandidateDiff, maxBytes, emit, func(callCtx context.Context) (string, error) {
					return bridge.CandidateDiff(callCtx)
				}), nil
			},
		),
		fantasy.NewAgentTool(
			toolCandidateValidate,
			"Validate the staged candidate configuration against YANG without committing.",
			func(ctx context.Context, _ emptyToolInput, _ fantasy.ToolCall) (fantasy.ToolResponse, error) {
				return runCompactTool(ctx, toolCandidateValidate, maxBytes, emit, func(callCtx context.Context) (string, error) {
					return bridge.CandidateValidate(callCtx)
				}), nil
			},
		),
	}
}

func runCompactTool(
	ctx context.Context,
	toolName string,
	maxBytes int,
	emit func(ai.Event),
	call func(context.Context) (string, error),
) fantasy.ToolResponse {
	emit(ai.Event{Kind: ai.EventToolStart, ToolName: toolName})
	out, err := call(ctx)
	if err != nil {
		msg := truncateToolOutput(maskToolSecrets(err.Error()), maxBytes)
		emit(ai.Event{Kind: ai.EventToolResult, ToolName: toolName, Text: msg})
		return fantasy.NewTextErrorResponse(msg)
	}
	result := truncateToolOutput(maskToolSecrets(out), maxBytes)
	emit(ai.Event{Kind: ai.EventToolResult, ToolName: toolName, Text: result})
	return fantasy.NewTextResponse(result)
}

var (
	// bearerSecretRe matches HTTP/OAuth Bearer tokens case-insensitively.
	bearerSecretRe = regexp.MustCompile(`(?i)(\bbearer\s+)[^\s"',;}\]]+`)
	// kvSecretRe matches secret-bearing CLI/JSON/KV assignments while avoiding
	// hyphen-prefixed non-secret identifiers such as public-key or host-key.
	kvSecretRe = regexp.MustCompile(`(?i)(^|[^a-zA-Z0-9_-])((?:password|secret|auth[-_]key|api[-_]key|token|md5(?:[-_]password)?|key)"?(?:\s*[=:]\s*|\s+))("(?:[^"\\]|\\.)*"|'(?:[^'\\]|\\.)*'|[^\s,;}\]]+)`)
)

// maskToolSecrets redacts credential-like values before tool output is emitted
// to the transcript or returned to the language model.
func maskToolSecrets(s string) string {
	masked := bearerSecretRe.ReplaceAllString(s, "${1}<redacted>")
	return kvSecretRe.ReplaceAllString(masked, "${1}${2}<redacted>")
}

// truncateToolOutput caps s at maxBytes without splitting a UTF-8 rune and
// guarantees the returned byte length (including the truncation notice) is at
// most maxBytes when maxBytes > 0.
func truncateToolOutput(s string, maxBytes int) string {
	if maxBytes <= 0 {
		return s
	}
	if len(s) <= maxBytes {
		return s
	}
	var suffixBuf textbuf.Buffer
	suffix := suffixBuf.Str("\n... [truncated at ").Int(int64(maxBytes)).Str(" bytes]").String()
	if len(suffix) >= maxBytes {
		cut := maxBytes
		for cut > 0 && !utf8.RuneStart(s[cut]) {
			cut--
		}
		return s[:cut]
	}
	cut := maxBytes - len(suffix)
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	var out textbuf.Buffer
	return out.Str(s[:cut]).Str(suffix).String()
}
