// Related: docsread.go -- subsystem README and design-doc read gates
// Related: runtime.go -- nativeHookActions registration for pretool-writeedit, pretool-bash, and pretool-agent
// Related: antigravity.go -- invoke_subagent prompt translation
//
// VALIDATES: pretool-writeedit, pretool-agent, .claude/settings.json, and
// .agents/hooks.json wire writeDocsCovered, writeDocsRead, and agentDocsRead
// end to end across Claude Code and Antigravity payloads.
// PREVENTS: stub or unwired doc-read checks from silently passing edits,
// spec writes, or subagent spawns without reading subsystem docs.
package hookruntime

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// seedDocsReadCheckout seeds a checkout whose internal/le/sample package is
// covered by the README.md of its enclosing required subsystem directory,
// internal/le (docindex.FindSubsystemReadme stops at the first required
// subsystem directory, so a README.md in internal/le/sample is never found).
func seedDocsReadCheckout(t *testing.T, sessionID string) (root, sampleRel, readmeRel, primaryRel string) {
	t.Helper()
	root = t.TempDir()
	sampleRel = "internal/le/sample/sample.go"
	readmeRel = "internal/le/README.md"
	primaryRel = "docs/architecture/sample.md"

	writeFixtureFile(t, root, styleGuidePath, "# Ze Go Style\n\nFollow the style guide.\n")
	writeFixtureFile(t, root, "ai/doors/system.md", "# System door\n\n<!-- door-base: pkg cmd internal -->\n\nSystem rules.\n")
	writeFixtureFile(t, root, "ai/doors/le-tooling.md", "# Tooling door\n\n<!-- door-base: internal/le -->\n\nTooling rules.\n")
	writeFixtureFile(t, root, "ai/doors/README.md", "# Doors\n")
	writeFixtureFile(t, root, primaryRel, "# Sample Design\n\nArchitecture overview with no Design decisions section.\n")
	writeFixtureFile(t, root, readmeRel,
		"# le (`internal/le`)\n\nOwns sample behavior.\n\n"+
			"## Primary design document (read first)\n\n- `"+primaryRel+"`\n\n"+
			"## What to read before editing\n\n| Document | Why |\n|---|---|\n| `"+primaryRel+"` | Core design |\n\n"+
			"## Packages here\n\n- `internal/le/sample` -- sample package\n") // <!-- doc-links: ignore (synthetic path of this test fixture, which exists only in its temporary checkout) -->
	writeFixtureFile(t, root, sampleRel, "// Design: "+primaryRel+" -- sample\n\npackage sample\n\nfunc Value() int { return 1 }\n")

	for _, rel := range []string{styleGuidePath, "ai/doors/system.md", "ai/doors/le-tooling.md"} {
		abs := filepath.Join(root, filepath.FromSlash(rel))
		code, _, errOut := runHook(t, root, "mark-source-read", map[string]any{
			"session_id": sessionID,
			"tool_name":  toolRead,
			"tool_input": map[string]any{toolInputFilePath: abs},
		})
		if code != 0 {
			t.Fatalf("mark-source-read %s: code=%d stderr=%q", rel, code, errOut)
		}
	}
	return root, sampleRel, readmeRel, primaryRel
}

func TestPretoolWriteeditRunsDocsRead(t *testing.T) {
	const sessionID = "sess-docsread-wiring-1"
	root, sampleRel, readmeRel, primaryRel := seedDocsReadCheckout(t, sessionID)

	code, _, message := runHook(t, root, "pretool-writeedit", map[string]any{
		"session_id": sessionID,
		"tool_name":  toolEdit,
		"tool_input": map[string]any{
			toolInputFilePath: filepath.Join(root, filepath.FromSlash(sampleRel)),
			"old_string":      "return 1",
			"new_string":      "return 2",
		},
	})
	if code != 2 {
		t.Fatalf("pretool-writeedit without subsystem doc reads: code=%d, want 2 (message=%q)", code, message)
	}
	for _, want := range []string{readmeRel, primaryRel} {
		if !strings.Contains(message, want) {
			t.Errorf("pretool-writeedit refusal missing %q: %s", want, message)
		}
	}
}

func TestPretoolWriteeditRunsDocsCovered(t *testing.T) {
	const sessionID = "sess-docscovered-wiring-1"
	root, _, _, _ := seedDocsReadCheckout(t, sessionID)
	const uncoveredRel = "internal/le/uncovered/uncovered.go"
	uncoveredAbs := filepath.Join(root, filepath.FromSlash(uncoveredRel))

	code, _, message := runHook(t, root, "pretool-writeedit", map[string]any{
		"session_id": sessionID,
		"tool_name":  toolWrite,
		"tool_input": map[string]any{
			toolInputFilePath: uncoveredAbs,
			"content":         "package uncovered\n\nfunc Value() int { return 1 }\n",
		},
	})
	if code != 2 {
		t.Fatalf("pretool-writeedit on uncovered subsystem: code=%d, want 2 (message=%q)", code, message)
	}
	for _, want := range []string{"README.md", "doc coverage path"} {
		if !strings.Contains(message, want) {
			t.Errorf("pretool-writeedit uncovered refusal missing %q: %s", want, message)
		}
	}
}

func TestPretoolWriteeditJudgesSpecPaths(t *testing.T) {
	const sessionID = "sess-specdocs-wiring-1"
	root, sampleRel, readmeRel, primaryRel := seedDocsReadCheckout(t, sessionID)
	runFixtureGit(t, root, [][]string{
		{"init", "--quiet"},
		{"add", sampleRel},
		{"-c", "user.email=t@t", "-c", "user.name=t", "-c", "commit.gpgsign=false", "commit", "-q", "-m", "baseline"},
	})
	sampleAbs := filepath.Join(root, filepath.FromSlash(sampleRel))
	rawSample, err := os.ReadFile(sampleAbs)
	if err != nil {
		t.Fatalf("read sample fixture: %v", err)
	}
	lines := strings.Split(string(rawSample), "\n")
	code, _, errOut := runHook(t, root, "mark-source-read", map[string]any{
		"session_id":  sessionID,
		"tool_use_id": "tool-read-sample",
		"tool_name":   toolRead,
		"tool_input":  map[string]any{toolInputFilePath: sampleAbs},
		"tool_response": map[string]any{
			"type": readResponseTypeText,
			"file": map[string]any{
				"filePath":   sampleAbs,
				"content":    string(rawSample),
				"startLine":  1,
				"numLines":   len(lines),
				"totalLines": len(lines),
			},
		},
	})
	if code != 0 {
		t.Fatalf("mark-source-read sample: code=%d stderr=%q", code, errOut)
	}

	specAbs := filepath.Join(root, "plan", "post-release", "engineering", "spec-sample-wiring.md")
	specBody := "# Sample Wiring Spec\n\n| Field | Value |\n|---|---|\n| Status | skeleton |\n\n" +
		"## Subsystems changed\n- `internal/le/sample` -- sample\n\n" + // <!-- doc-links: ignore (synthetic path of this test fixture, which exists only in its temporary checkout) -->
		"## Current Behavior\n- [x] `" + sampleRel + "`\n"

	code, _, message := runHook(t, root, "pretool-writeedit", map[string]any{
		"session_id": sessionID,
		"tool_name":  toolWrite,
		"tool_input": map[string]any{
			toolInputFilePath: specAbs,
			"content":         specBody,
		},
	})
	if code != 2 {
		t.Fatalf("pretool-writeedit on spec without reading subsystem docs: code=%d, want 2 (message=%q)", code, message)
	}
	for _, want := range []string{readmeRel, primaryRel} {
		if !strings.Contains(message, want) {
			t.Errorf("spec pretool-writeedit refusal missing %q: %s", want, message)
		}
	}
}

func TestPretoolAgentRunsDocsRead(t *testing.T) {
	const sessionID = "sess-agentdocs-wiring-1"
	root, sampleRel, readmeRel, primaryRel := seedDocsReadCheckout(t, sessionID)
	prompt := "Update " + sampleRel + " to return 2."

	t.Run("claude", func(t *testing.T) {
		code, _, message := runHook(t, root, hookPretoolAgent, map[string]any{
			"session_id": sessionID,
			"tool_name":  toolAgent,
			"tool_input": map[string]any{"prompt": prompt},
		})
		if code != 2 {
			t.Fatalf("claude pretool-agent without reads: code=%d, want 2 (message=%q)", code, message)
		}
		for _, want := range []string{readmeRel, primaryRel} {
			if !strings.Contains(message, want) {
				t.Errorf("claude pretool-agent refusal missing %q: %s", want, message)
			}
		}
	})

	t.Run("antigravity", func(t *testing.T) {
		code, stdout, stderr := runAntigravityHook(t, hookPretoolAgent, map[string]any{
			"conversationId": "conv-agentdocs-wiring-1",
			"workspacePaths": []string{root},
			"hookEventName":  agEventPreToolUse,
			"cwd":            root,
			"toolCall": map[string]any{
				"id":   "call-agent-1",
				"name": "invoke_subagent",
				"args": map[string]any{
					"Agent":  "ze-work",
					"Prompt": prompt,
				},
			},
		})
		if code != 0 {
			t.Fatalf("antigravity pretool-agent exit code=%d, want 0 (stdout=%q stderr=%q)", code, stdout, stderr)
		}
		decision := decodeDecision(t, stdout)
		if decision.Decision != agDecisionDeny {
			t.Fatalf("antigravity pretool-agent decision=%q, want %q (stdout=%q)", decision.Decision, agDecisionDeny, stdout)
		}
		for _, want := range []string{readmeRel, primaryRel} {
			if !strings.Contains(decision.Reason, want) {
				t.Errorf("antigravity pretool-agent reason missing %q: %s", want, decision.Reason)
			}
		}
	})
}

func TestSettingsWiresEveryNativeAction(t *testing.T) {
	if _, ok := nativeHookActions[hookPretoolAgent]; !ok {
		t.Fatalf("nativeHookActions missing %q", hookPretoolAgent)
	}
	root := filepath.Join("..", "..", "..")

	settingsRaw, err := os.ReadFile(filepath.Join(root, ".claude", "settings.json"))
	if err != nil {
		t.Fatalf("read .claude/settings.json: %v", err)
	}
	var claudeSettings struct {
		Hooks map[string][]struct {
			Matcher string `json:"matcher"`
			Hooks   []struct {
				Command  string `json:"command"`
				Blocking bool   `json:"blocking"`
			} `json:"hooks"`
		} `json:"hooks"`
	}
	if err := json.Unmarshal(settingsRaw, &claudeSettings); err != nil {
		t.Fatalf("parse .claude/settings.json: %v", err)
	}
	claudeWired := map[string]bool{}
	agentMatcherWired := false
	for event, groups := range claudeSettings.Hooks {
		for _, group := range groups {
			for _, hook := range group.Hooks {
				_, verb, found := strings.Cut(hook.Command, "le ai hooks ")
				if !found {
					continue
				}
				claudeWired[verb] = true
				if event == "PreToolUse" && group.Matcher == "Task|Agent" && verb == hookPretoolAgent && hook.Blocking {
					agentMatcherWired = true
				}
			}
		}
	}
	for action := range nativeHookActions {
		if !claudeWired[action] {
			t.Errorf("nativeHookActions[%q] is not wired in .claude/settings.json", action)
		}
	}
	if !agentMatcherWired {
		t.Error(".claude/settings.json missing blocking PreToolUse Task|Agent wiring for pretool-agent")
	}

	agentsRaw, err := os.ReadFile(filepath.Join(root, ".agents", "hooks.json"))
	if err != nil {
		t.Fatalf("read .agents/hooks.json: %v", err)
	}
	var agentsHooks map[string]struct {
		PreToolUse []struct {
			Matcher string `json:"matcher"`
			Hooks   []struct {
				Command string `json:"command"`
			} `json:"hooks"`
		} `json:"PreToolUse"`
	}
	if err := json.Unmarshal(agentsRaw, &agentsHooks); err != nil {
		t.Fatalf("parse .agents/hooks.json: %v", err)
	}
	antigravityWired := false
	for _, entry := range agentsHooks {
		for _, group := range entry.PreToolUse {
			if group.Matcher != "invoke_subagent" {
				continue
			}
			for _, hook := range group.Hooks {
				if hook.Command == "../le ai hooks "+hookPretoolAgent {
					antigravityWired = true
				}
			}
		}
	}
	if !antigravityWired {
		t.Error(".agents/hooks.json missing PreToolUse invoke_subagent wiring for pretool-agent")
	}

	translated := translateAntigravityPayload(&antigravityPayload{
		ConversationID: "conv-translate-1",
		HookEventName:  agEventPreToolUse,
		ToolCall: &antigravityToolCall{
			ID:   "call-1",
			Name: "invoke_subagent",
			Args: map[string]any{"Prompt": "inspect internal/le/sample/sample.go"},
		},
	}, root)
	if translated.ToolName != toolAgent {
		t.Errorf("translateAntigravityPayload invoke_subagent ToolName = %q, want %q", translated.ToolName, toolAgent)
	}
	if got := stringInput(translated.ToolInput, "prompt"); got != "inspect internal/le/sample/sample.go" {
		t.Errorf("translateAntigravityPayload invoke_subagent prompt = %q, want prompt copied", got)
	}
}
