// Related: antigravity.go -- Antigravity hook JSON protocol adapter
//
// VALIDATES: Antigravity hook JSON envelopes (PreToolUse, PostToolUse,
// SessionStart, Stop, and session-id) translate onto the shared hookruntime
// check chain, synthesize normalized Read responses and Append full-file text,
// enforce fail-closed subagent identity and env-spoofing guards, resolve
// relative paths against subdirectory cwd, and emit Antigravity JSON responses
// without altering Claude Code hook behavior.
// PREVENTS: Antigravity sessions bypassing repository hooks, leaking ANSI or
// plain text on stdout, failing writeDesignEvidence on trailing-newline files,
// falsely recording failed/truncated/ByteOffset reads, spoofing identity env
// vars, or regressing Claude Code exit-code and stderr behavior.
package hookruntime

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	lepath "github.com/ze-software/ze/internal/le/le/path"
	"github.com/ze-software/ze/internal/le/rfc"
)

func runAntigravityHook(t *testing.T, kind string, payload any) (int, string, string) {
	t.Helper()
	t.Setenv("CLAUDE_PROJECT_DIR", "")
	t.Setenv("ANTIGRAVITY_SOURCE_METADATA", "")
	t.Setenv(antigravityRootConversationEnv, "")
	return invokeAntigravityHook(t, kind, payload)
}

func invokeAntigravityHook(t *testing.T, kind string, payload any) (int, string, string) {
	t.Helper()
	body, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	var out, errOut bytes.Buffer
	code := Run(kind, bytes.NewReader(body), &out, &errOut)
	return code, out.String(), errOut.String()
}

func decodeDecision(t *testing.T, stdout string) antigravityDecisionOutput {
	t.Helper()
	var decoded antigravityDecisionOutput
	if err := json.Unmarshal([]byte(stdout), &decoded); err != nil {
		t.Fatalf("invalid Antigravity decision JSON %q: %v", stdout, err)
	}
	return decoded
}

func runFixtureGit(t *testing.T, dir string, commands [][]string) {
	t.Helper()
	for _, arguments := range commands {
		command := exec.CommandContext(t.Context(), "git", arguments...)
		command.Dir = dir
		if output, err := command.CombinedOutput(); err != nil {
			t.Fatalf("git %v in fixture: %v\n%s", arguments, err, output)
		}
	}
}

func TestAntigravityPreToolRunCommandDenyAndAllow(t *testing.T) {
	root := t.TempDir()

	code, stdout, stderr := runAntigravityHook(t, "pretool-bash", map[string]any{
		"conversationId": "conv-bash-1",
		"workspacePaths": []string{root},
		"hookEventName":  "PreToolUse",
		"cwd":            root,
		"toolCall": map[string]any{
			"id":   "call-1",
			"name": "run_command",
			"args": map[string]any{"CommandLine": "git commit -m x"},
		},
	})
	if code != 0 {
		t.Fatalf("deny code = %d, want 0 (stdout=%q stderr=%q)", code, stdout, stderr)
	}
	decision := decodeDecision(t, stdout)
	if decision.Decision != agDecisionDeny {
		t.Fatalf("decision = %q, want %q (stdout=%q)", decision.Decision, agDecisionDeny, stdout)
	}
	if decision.Reason == "" {
		t.Fatalf("expected non-empty denial reason, stdout=%q", stdout)
	}
	if strings.Contains(decision.Reason, "\x1b") {
		t.Fatalf("denial reason contains ANSI escape sequences: %q", decision.Reason)
	}
	if !strings.Contains(decision.Reason, "git commit") {
		t.Fatalf("denial reason missing git commit explanation: %q", decision.Reason)
	}

	code, stdout, stderr = runAntigravityHook(t, "pretool-bash", map[string]any{
		"conversationId": "conv-bash-1",
		"workspacePaths": []string{root},
		"hookEventName":  "PreToolUse",
		"cwd":            root,
		"toolCall": map[string]any{
			"id":   "call-2",
			"name": "run_command",
			"args": map[string]any{"CommandLine": "git status"},
		},
	})
	if code != 0 {
		t.Fatalf("allow code = %d, want 0 (stdout=%q stderr=%q)", code, stdout, stderr)
	}
	decision = decodeDecision(t, stdout)
	if decision.Decision != agDecisionAllow {
		t.Fatalf("decision = %q, want %q (stdout=%q)", decision.Decision, agDecisionAllow, stdout)
	}
	if decision.Reason != "" {
		t.Fatalf("allow decision carried unexpected reason %q", decision.Reason)
	}
}

func TestAntigravityReadGateAndGoEditWorkflow(t *testing.T) {
	root := t.TempDir()
	const convID = "conv-readgate-1"
	const targetRel = "internal/le/sample/sample.go"
	const readmeRel = "internal/le/README.md" // the enclosing required subsystem directory: FindSubsystemReadme never reaches internal/le/sample
	const primaryRel = "docs/architecture/sample.md"
	const designRel = "docs/architecture/core-design.md"

	writeFixtureFile(t, root, styleGuidePath, "# Ze Go Style\n\nFollow the style guide.\n")
	writeFixtureFile(t, root, "ai/doors/system.md", "# System door\n\n<!-- door-base: pkg cmd internal -->\n\nSystem rules.\n")
	writeFixtureFile(t, root, "ai/doors/le-tooling.md", "# Tooling door\n\n<!-- door-base: internal/le -->\n\nTooling rules.\n")
	writeFixtureFile(t, root, "ai/doors/README.md", "# Doors\n")
	writeFixtureFile(t, root, primaryRel, "<!-- source: internal/le/sample/ -->\n# Sample\n\nSample tooling design.\n")
	writeFixtureFile(t, root, readmeRel,
		"# le (`internal/le`)\n\nOwns sample tooling.\n\n"+
			"## Primary design document (read first)\n\n- `"+primaryRel+"`\n\n"+
			"## What to read before editing\n\n| Document | Why |\n|---|---|\n| `"+primaryRel+"` | Sample design |\n\n"+
			"## Packages here\n\n- `internal/le/sample` -- sample package\n") // <!-- doc-links: ignore (synthetic path of this test fixture, which exists only in its temporary checkout) -->
	writeFixtureFile(t, root, designRel,
		"# Core Design\n\nOverview.\n\n## Design decisions\n\n"+
			"| Decision | It forbids | Source | Date |\n|---|---|---|---|\n"+
			"| One check chain serves both harnesses | Duplicating checks | plan/records/hook.md | 2026-12-06 |\n\n"+
			"## Next section\n\nDetails.\n")
	writeFixtureFile(t, root, targetRel,
		"// Design: "+designRel+" -- sample\n\npackage sample\n\nfunc Value() int { return 1 }\n")

	targetAbs := filepath.Join(root, filepath.FromSlash(targetRel))

	// Both edit_file and write_file are denied before reading the style guide, doors, and design decisions.
	for _, tc := range []struct {
		name string
		call map[string]any
	}{
		{
			name: "edit_file",
			call: map[string]any{
				"id":   "call-edit-before",
				"name": "edit_file",
				"args": map[string]any{
					"Path":        targetAbs,
					"Target":      "return 1",
					"Replacement": "return 2",
				},
			},
		},
		{
			name: "write_file",
			call: map[string]any{
				"id":   "call-write-before",
				"name": "write_file",
				"args": map[string]any{
					"Path":    targetAbs,
					"Content": "// Design: " + designRel + " -- sample\n\npackage sample\n\nfunc Value() int { return 2 }\n",
				},
			},
		},
	} {
		code, stdout, _ := runAntigravityHook(t, "pretool-writeedit", map[string]any{
			"conversationId": convID,
			"workspacePaths": []string{root},
			"hookEventName":  "PreToolUse",
			"cwd":            root,
			"toolCall":       tc.call,
		})
		if code != 0 {
			t.Fatalf("%s before reads: code = %d, want 0", tc.name, code)
		}
		decision := decodeDecision(t, stdout)
		if decision.Decision != agDecisionDeny {
			t.Fatalf("%s before reads: decision = %q, want deny (stdout=%q)", tc.name, decision.Decision, stdout)
		}
		if strings.Contains(decision.Reason, "\x1b") {
			t.Fatalf("%s denial reason contains ANSI: %q", tc.name, decision.Reason)
		}
	}

	// PostToolUse read_file for style guide, both doors, subsystem README, primary doc, and design page records whole + section reads.
	for index, rel := range []string{styleGuidePath, "ai/doors/system.md", "ai/doors/le-tooling.md", readmeRel, primaryRel, designRel} {
		abs := filepath.Join(root, filepath.FromSlash(rel))
		code, stdout, _ := runAntigravityHook(t, "mark-source-read", map[string]any{
			"conversationId": convID,
			"workspacePaths": []string{root},
			"hookEventName":  "PostToolUse",
			"cwd":            root,
			"toolCall": map[string]any{
				"id":   "call-read-" + string(rune('a'+index)),
				"name": "read_file",
				"args": map[string]any{"Path": abs},
			},
		})
		if code != 0 {
			t.Fatalf("read %s: code = %d, want 0", rel, code)
		}
		if strings.TrimSpace(stdout) != "{}" {
			t.Fatalf("read %s: stdout = %q, want {}", rel, stdout)
		}
	}

	// Now edit_file and write_file are allowed.
	for _, tc := range []struct {
		name string
		call map[string]any
	}{
		{
			name: "edit_file",
			call: map[string]any{
				"id":   "call-edit-after",
				"name": "edit_file",
				"args": map[string]any{
					"Path":        targetAbs,
					"Target":      "return 1",
					"Replacement": "return 2",
				},
			},
		},
		{
			name: "write_file",
			call: map[string]any{
				"id":   "call-write-after",
				"name": "write_file",
				"args": map[string]any{
					"Path":    targetAbs,
					"Content": "// Design: " + designRel + " -- sample\n\npackage sample\n\nfunc Value() int { return 2 }\n",
				},
			},
		},
	} {
		code, stdout, _ := runAntigravityHook(t, "pretool-writeedit", map[string]any{
			"conversationId": convID,
			"workspacePaths": []string{root},
			"hookEventName":  "PreToolUse",
			"cwd":            root,
			"toolCall":       tc.call,
		})
		if code != 0 {
			t.Fatalf("%s after reads: code = %d, want 0", tc.name, code)
		}
		decision := decodeDecision(t, stdout)
		if decision.Decision != agDecisionAllow {
			t.Fatalf("%s after reads: decision = %q, reason = %q, want allow", tc.name, decision.Decision, decision.Reason)
		}
	}
}

func TestAntigravityReadFileRecordsSourceMarkerOnlyOnSuccess(t *testing.T) {
	root := t.TempDir()
	const convID = "conv-src-1"
	const srcRel = "internal/le/sample/producer.go"
	const specRel = "plan/post-release/engineering/spec-sample.md"

	writeFixtureFile(t, root, "ai/doors/system.md", "# System door\n\n<!-- door-base: pkg cmd internal -->\n")
	writeFixtureFile(t, root, "ai/doors/le-tooling.md", "# Tooling door\n\n<!-- door-base: internal/le -->\n")
	writeFixtureFile(t, root, "ai/doors/README.md", "# Doors\n")
	writeFixtureFile(t, root, srcRel, "package sample\n\nfunc Producer() int {\n\treturn 42\n}\n")
	runFixtureGit(t, root, [][]string{
		{"init", "--quiet"},
		{"add", srcRel},
		{"-c", "user.email=t@t", "-c", "user.name=t", "-c", "commit.gpgsign=false", "commit", "-q", "-m", "baseline"},
	})
	srcAbs := filepath.Join(root, filepath.FromSlash(srcRel))
	specAbs := filepath.Join(root, filepath.FromSlash(specRel))
	specBody := "# Sample Spec\n\n| Field | Value |\n|---|---|\n| Status | skeleton |\n\n## Subsystems changed\n- `internal/le/sample` -- sample\n\n## Current Behavior\n- [x] `" + srcRel + "`\n" // <!-- doc-links: ignore (synthetic path of this test fixture, which exists only in its temporary checkout) -->

	// Record doors read so writeDesignEvidence is the only gate judging the spec write.
	for idx, door := range []string{"ai/doors/system.md", "ai/doors/le-tooling.md"} {
		code, stdout, _ := runAntigravityHook(t, "mark-source-read", map[string]any{
			"conversationId": convID,
			"workspacePaths": []string{root},
			"hookEventName":  "PostToolUse",
			"cwd":            root,
			"toolCall": map[string]any{
				"id":   "call-door-" + string(rune('a'+idx)),
				"name": "read_file",
				"args": map[string]any{"Path": filepath.Join(root, filepath.FromSlash(door))},
			},
		})
		if code != 0 || strings.TrimSpace(stdout) != "{}" {
			t.Fatalf("read %s: code=%d stdout=%q", door, code, stdout)
		}
	}

	ctx, ok := newContext(Payload{SessionID: convID, ToolName: toolRead}, root)
	if !ok {
		t.Fatal("newContext failed")
	}
	marker := sourceReadMarker(ctx, documentCheckout{root: root}, srcRel)

	// Failed read (error != "") must write nothing.
	code, stdout, _ := runAntigravityHook(t, "mark-source-read", map[string]any{
		"conversationId": convID,
		"workspacePaths": []string{root},
		"hookEventName":  "PostToolUse",
		"cwd":            root,
		"error":          "permission denied",
		"toolCall": map[string]any{
			"id":   "call-src-fail",
			"name": "read_file",
			"args": map[string]any{"Path": srcAbs, "StartLine": 1, "EndLine": 5},
		},
	})
	if code != 0 || strings.TrimSpace(stdout) != "{}" {
		t.Fatalf("failed read: code=%d stdout=%q, want 0 and {}", code, stdout)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatalf("source read marker %s was written despite error != \"\"", marker)
	}

	// Spec write citing producer.go is denied before a successful read_file.
	code, stdout, _ = runAntigravityHook(t, "pretool-writeedit", map[string]any{
		"conversationId": convID,
		"workspacePaths": []string{root},
		"hookEventName":  "PreToolUse",
		"cwd":            root,
		"toolCall": map[string]any{
			"id":   "call-spec-before",
			"name": "write_file",
			"args": map[string]any{"Path": specAbs, "Content": specBody},
		},
	})
	if code != 0 {
		t.Fatalf("spec before read: code=%d, want 0", code)
	}
	if decision := decodeDecision(t, stdout); decision.Decision != agDecisionDeny || !strings.Contains(decision.Reason, srcRel) {
		t.Fatalf("spec before read: decision=%q reason=%q, want deny citing %s", decision.Decision, decision.Reason, srcRel)
	}

	// Successful read (error == "") writes a valid source read marker whose
	// TotalLines matches observedSourceRange (including trailing newline line).
	code, stdout, _ = runAntigravityHook(t, "mark-source-read", map[string]any{
		"conversationId": convID,
		"workspacePaths": []string{root},
		"hookEventName":  "PostToolUse",
		"cwd":            root,
		"toolCall": map[string]any{
			"id":   "call-src-ok",
			"name": "read_file",
			"args": map[string]any{"Path": srcAbs, "StartLine": 1, "EndLine": 5},
		},
	})
	if code != 0 || strings.TrimSpace(stdout) != "{}" {
		t.Fatalf("successful read: code=%d stdout=%q, want 0 and {}", code, stdout)
	}
	body, err := os.ReadFile(marker)
	if err != nil {
		t.Fatalf("expected source read marker %s: %v", marker, err)
	}
	var record sourceRead
	if err := json.Unmarshal(body, &record); err != nil {
		t.Fatalf("unmarshal source read marker: %v", err)
	}
	if record.Path != srcRel || record.StartLine != 1 || record.NumLines != 5 || record.TotalLines != 6 || record.ToolUseID != "call-src-ok" {
		t.Fatalf("unexpected sourceRead record: %+v", record)
	}

	// End-to-end: writeDesignEvidence now accepts the spec write citing producer.go.
	code, stdout, _ = runAntigravityHook(t, "pretool-writeedit", map[string]any{
		"conversationId": convID,
		"workspacePaths": []string{root},
		"hookEventName":  "PreToolUse",
		"cwd":            root,
		"toolCall": map[string]any{
			"id":   "call-spec-after",
			"name": "write_file",
			"args": map[string]any{"Path": specAbs, "Content": specBody},
		},
	})
	if code != 0 {
		t.Fatalf("spec after read: code=%d, want 0", code)
	}
	if decision := decodeDecision(t, stdout); decision.Decision != agDecisionAllow {
		t.Fatalf("spec after read: decision=%q reason=%q, want allow", decision.Decision, decision.Reason)
	}
}

func TestAntigravityWriteFileAppendPreservesExistingTextAndPassesWeakening(t *testing.T) {
	root := t.TempDir()
	const convID = "conv-append-1"
	const rel = "internal/le/sample/sample_test.go"
	const readmeRel = "internal/le/README.md" // the enclosing required subsystem directory: FindSubsystemReadme never reaches internal/le/sample
	const primaryRel = "docs/architecture/sample.md"
	const existing = "// VALIDATES: sample\n// PREVENTS: regression\npackage sample\n\nimport \"testing\"\n\nfunc TestExisting(t *testing.T) {\n\tif 1 != 1 {\n\t\tt.Fatal(\"broken\")\n\t}\n}\n"
	const appended = "\nfunc TestAdded(t *testing.T) {\n\tif 2 != 2 {\n\t\tt.Fatal(\"broken\")\n\t}\n}\n"

	writeFixtureFile(t, root, styleGuidePath, "# Ze Go Style\n")
	writeFixtureFile(t, root, "ai/doors/system.md", "# System door\n\n<!-- door-base: pkg cmd internal -->\n")
	writeFixtureFile(t, root, "ai/doors/le-tooling.md", "# Tooling door\n\n<!-- door-base: internal/le -->\n")
	writeFixtureFile(t, root, "ai/doors/README.md", "# Doors\n")
	writeFixtureFile(t, root, primaryRel, "<!-- source: internal/le/sample/ -->\n# Sample\n\nSample tooling design.\n")
	writeFixtureFile(t, root, readmeRel,
		"# le (`internal/le`)\n\nOwns sample tooling.\n\n"+
			"## Primary design document (read first)\n\n- `"+primaryRel+"`\n\n"+
			"## What to read before editing\n\n| Document | Why |\n|---|---|\n| `"+primaryRel+"` | Sample design |\n\n"+
			"## Packages here\n\n- `internal/le/sample` -- sample package\n") // <!-- doc-links: ignore (synthetic path of this test fixture, which exists only in its temporary checkout) -->
	writeFixtureFile(t, root, rel, existing)
	runFixtureGit(t, root, [][]string{
		{"init", "--quiet"},
		{"add", rel},
		{"-c", "user.email=t@t", "-c", "user.name=t", "-c", "commit.gpgsign=false", "commit", "-q", "-m", "baseline"},
	})
	abs := filepath.Join(root, filepath.FromSlash(rel))

	// Read style guide, doors, and subsystem docs so writeWeakening is the decisive gate.
	for idx, doc := range []string{styleGuidePath, "ai/doors/system.md", "ai/doors/le-tooling.md", readmeRel, primaryRel} {
		code, stdout, _ := runAntigravityHook(t, "mark-source-read", map[string]any{
			"conversationId": convID,
			"workspacePaths": []string{root},
			"hookEventName":  "PostToolUse",
			"cwd":            root,
			"toolCall": map[string]any{
				"id":   "call-app-read-" + string(rune('a'+idx)),
				"name": "read_file",
				"args": map[string]any{"Path": filepath.Join(root, filepath.FromSlash(doc))},
			},
		})
		if code != 0 || strings.TrimSpace(stdout) != "{}" {
			t.Fatalf("read %s: code=%d stdout=%q", doc, code, stdout)
		}
	}

	// Unit check: PreToolUse Append prepends existing file; PostToolUse Append does not.
	t.Setenv("ANTIGRAVITY_SOURCE_METADATA", "")
	t.Setenv(antigravityRootConversationEnv, "")
	prePayload := translateAntigravityPayload(&antigravityPayload{
		ConversationID: convID, WorkspacePaths: []string{root}, HookEventName: agEventPreToolUse, Cwd: root,
		ToolCall: &antigravityToolCall{ID: "call-a1", Name: "write_file", Args: map[string]any{"Path": abs, "Content": appended, "Append": true}},
	}, root)
	if got := stringInput(prePayload.ToolInput, "content"); got != existing+appended {
		t.Fatalf("PreToolUse Append content = %q, want %q", got, existing+appended)
	}
	postPayload := translateAntigravityPayload(&antigravityPayload{
		ConversationID: convID, WorkspacePaths: []string{root}, HookEventName: agEventPostToolUse, Cwd: root,
		ToolCall: &antigravityToolCall{ID: "call-a2", Name: "write_file", Args: map[string]any{"Path": abs, "Content": appended, "Append": true}},
	}, root)
	if got := stringInput(postPayload.ToolInput, "content"); got != appended {
		t.Fatalf("PostToolUse Append content = %q, want %q", got, appended)
	}

	// End-to-end: non-append overwrite with only the appended function is denied by writeWeakening.
	code, stdout, _ := runAntigravityHook(t, "pretool-writeedit", map[string]any{
		"conversationId": convID,
		"workspacePaths": []string{root},
		"hookEventName":  "PreToolUse",
		"cwd":            root,
		"toolCall": map[string]any{
			"id":   "call-overwrite-weaken",
			"name": "write_file",
			"args": map[string]any{"Path": abs, "Content": "package sample\nimport \"testing\"\n" + appended, "Append": false},
		},
	})
	if code != 0 || decodeDecision(t, stdout).Decision != agDecisionDeny {
		t.Fatalf("non-append weakening write: code=%d stdout=%q, want 0 and deny", code, stdout)
	}

	// End-to-end: Append: true preserves TestExisting and is allowed.
	code, stdout, _ = runAntigravityHook(t, "pretool-writeedit", map[string]any{
		"conversationId": convID,
		"workspacePaths": []string{root},
		"hookEventName":  "PreToolUse",
		"cwd":            root,
		"toolCall": map[string]any{
			"id":   "call-append-ok",
			"name": "write_file",
			"args": map[string]any{"Path": abs, "Content": appended, "Append": true},
		},
	})
	if code != 0 {
		t.Fatalf("append write: code=%d, want 0", code)
	}
	if decision := decodeDecision(t, stdout); decision.Decision != agDecisionAllow {
		t.Fatalf("append write: decision=%q reason=%q, want allow", decision.Decision, decision.Reason)
	}
}

func TestAntigravitySessionStartAndSubagentContext(t *testing.T) {
	root := t.TempDir()
	t.Setenv("CLAUDE_CODE_SESSION_ID", "")
	t.Setenv("CLAUDE_PROJECT_DIR", "")
	t.Setenv(antigravityRootConversationEnv, "")

	// Main session SessionStart.
	t.Setenv("ANTIGRAVITY_SOURCE_METADATA", "")
	code, stdout, stderr := invokeAntigravityHook(t, "session-start", map[string]any{
		"conversationId": "conv-main-1",
		"workspacePaths": []string{root},
		"hookEventName":  "SessionStart",
		"cwd":            root,
	})
	if code != 0 {
		t.Fatalf("main SessionStart code = %d, want 0 (stderr=%q)", code, stderr)
	}
	var mainOut antigravityInjectOutput
	if err := json.Unmarshal([]byte(stdout), &mainOut); err != nil {
		t.Fatalf("main SessionStart invalid JSON %q: %v", stdout, err)
	}
	if len(mainOut.InjectSteps) != 1 {
		t.Fatalf("main SessionStart injectSteps len = %d, want 1", len(mainOut.InjectSteps))
	}
	mainMsg := mainOut.InjectSteps[0].SystemMessage.SystemMessage
	for _, want := range []string{
		"ai/META-DECISIONS.md",
		"ai/rules/CORE.md",
		"ai/rules/TRIGGERS.md",
		"ze-read",
		"ze-work",
		"define_subagent",
	} {
		if !strings.Contains(mainMsg, want) {
			t.Errorf("main SessionStart message missing %q:\n%s", want, mainMsg)
		}
	}
	if strings.Contains(mainMsg, "Parent session ID:") {
		t.Errorf("main SessionStart unexpectedly included subagent context:\n%s", mainMsg)
	}

	// Subagent SessionStart when ANTIGRAVITY_SOURCE_METADATA names a different rootConversationId.
	t.Setenv("ANTIGRAVITY_SOURCE_METADATA", `{"rootConversationId":"conv-root-99"}`)
	code, stdout, stderr = invokeAntigravityHook(t, "session-start", map[string]any{
		"conversationId": "conv-sub-7",
		"workspacePaths": []string{root},
		"hookEventName":  "SessionStart",
		"cwd":            root,
	})
	if code != 0 {
		t.Fatalf("subagent SessionStart code = %d, want 0 (stderr=%q)", code, stderr)
	}
	var subOut antigravityInjectOutput
	if err := json.Unmarshal([]byte(stdout), &subOut); err != nil {
		t.Fatalf("subagent SessionStart invalid JSON %q: %v", stdout, err)
	}
	if len(subOut.InjectSteps) != 1 {
		t.Fatalf("subagent SessionStart injectSteps len = %d, want 1", len(subOut.InjectSteps))
	}
	subMsg := subOut.InjectSteps[0].SystemMessage.SystemMessage
	if !strings.Contains(subMsg, "Parent session ID: conv-root-99") {
		t.Errorf("subagent SessionStart missing parent session context:\n%s", subMsg)
	}
	if !strings.Contains(subMsg, "Ze is a Network OS in Go") {
		t.Errorf("subagent SessionStart missing hookSubagentContext body:\n%s", subMsg)
	}
	if strings.Contains(subMsg, "export ZE_AGENT_ID=conv-sub-7") {
		t.Errorf("subagent SessionStart printed Claude export identity line:\n%s", subMsg)
	}
	if !strings.Contains(subMsg, "Antigravity exports your subagent identity natively") {
		t.Errorf("subagent SessionStart missing Antigravity native identity note:\n%s", subMsg)
	}
}

func TestAntigravitySubagentRunCommandIdentityAndHeavyGuard(t *testing.T) {
	root := t.TempDir()
	t.Setenv("CLAUDE_PROJECT_DIR", "")
	t.Setenv(antigravityRootConversationEnv, "")
	t.Setenv("ANTIGRAVITY_SOURCE_METADATA", `{"rootConversationId":"conv-parent-5"}`)

	// bashAgentIdentity allows `./le help` without an `export ZE_AGENT_ID=...` prefix.
	code, stdout, stderr := invokeAntigravityHook(t, "pretool-bash", map[string]any{
		"conversationId": "conv-child-5",
		"workspacePaths": []string{root},
		"hookEventName":  "PreToolUse",
		"cwd":            root,
		"toolCall": map[string]any{
			"id":   "call-sub-1",
			"name": "run_command",
			"args": map[string]any{"CommandLine": "./le help"},
		},
	})
	if code != 0 {
		t.Fatalf("subagent ./le help code = %d, want 0 (stderr=%q)", code, stderr)
	}
	decision := decodeDecision(t, stdout)
	if decision.Decision != agDecisionAllow {
		t.Fatalf("subagent ./le help: decision = %q reason = %q, want allow", decision.Decision, decision.Reason)
	}

	// Reader mentioning an Antigravity identity env var is still allowed.
	code, stdout, _ = invokeAntigravityHook(t, "pretool-bash", map[string]any{
		"conversationId": "conv-child-5",
		"workspacePaths": []string{root},
		"hookEventName":  "PreToolUse",
		"cwd":            root,
		"toolCall": map[string]any{
			"id":   "call-sub-reader",
			"name": "run_command",
			"args": map[string]any{"CommandLine": "grep ANTIGRAVITY_CONVERSATION_ID internal/le/le/path/known_session.go"},
		},
	})
	if code != 0 || decodeDecision(t, stdout).Decision != agDecisionAllow {
		t.Fatalf("subagent reader mentioning identity var: code=%d stdout=%q, want 0 and allow", code, stdout)
	}

	// Spoofing identity env vars outside admitted readers is refused.
	for _, spoofCmd := range []string{
		"CLAUDE_CODE_SESSION_ID=other ./le help",
		"ANTIGRAVITY_CONVERSATION_ID=conv-parent-5 ./le help",
		"ANTIGRAVITY_SOURCE_METADATA='' ./le help",
		"ANTIGRAVITY_ROOT_CONVERSATION_ID=conv-parent-5 ./le help",
		"export ZE_AGENT_ID=other; ./le help",
	} {
		code, stdout, _ = invokeAntigravityHook(t, "pretool-bash", map[string]any{
			"conversationId": "conv-child-5",
			"workspacePaths": []string{root},
			"hookEventName":  "PreToolUse",
			"cwd":            root,
			"toolCall": map[string]any{
				"id":   "call-sub-spoof",
				"name": "run_command",
				"args": map[string]any{"CommandLine": spoofCmd},
			},
		})
		if code != 0 || decodeDecision(t, stdout).Decision != agDecisionDeny {
			t.Fatalf("spoof command %q: code=%d stdout=%q, want 0 and deny", spoofCmd, code, stdout)
		}
	}

	// bashSubagentHeavy still denies `go test ./...`.
	code, stdout, stderr = invokeAntigravityHook(t, "pretool-bash", map[string]any{
		"conversationId": "conv-child-5",
		"workspacePaths": []string{root},
		"hookEventName":  "PreToolUse",
		"cwd":            root,
		"toolCall": map[string]any{
			"id":   "call-sub-2",
			"name": "run_command",
			"args": map[string]any{"CommandLine": "go test ./..."},
		},
	})
	if code != 0 {
		t.Fatalf("subagent go test code = %d, want 0 (stderr=%q)", code, stderr)
	}
	decision = decodeDecision(t, stdout)
	if decision.Decision != agDecisionDeny {
		t.Fatalf("subagent go test: decision = %q, want deny (stdout=%q)", decision.Decision, stdout)
	}
	if !strings.Contains(decision.Reason, "subagent does not run") {
		t.Fatalf("subagent go test reason missing heavy-work explanation: %q", decision.Reason)
	}
	if strings.Contains(decision.Reason, "\x1b") {
		t.Fatalf("subagent go test reason contains ANSI: %q", decision.Reason)
	}
}

func TestAntigravitySubagentIdentityFailsClosedOnMalformedOrUnsafeIDs(t *testing.T) {
	root := t.TempDir()
	t.Setenv("CLAUDE_PROJECT_DIR", "")
	t.Setenv(antigravityRootConversationEnv, "")

	for _, tc := range []struct {
		name   string
		meta   string
		convID string
	}{
		{"unsafe-conversation-id", `{"rootConversationId":"conv-parent-5"}`, "../escape"},
		{"malformed-metadata-json", "not-json", "conv-child-5"},
		{"unsafe-root-in-metadata", `{"rootConversationId":"../escape"}`, "conv-child-5"},
		{"empty-conv-with-metadata", `{"rootConversationId":"conv-parent-5"}`, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("ANTIGRAVITY_SOURCE_METADATA", tc.meta)
			code, stdout, _ := invokeAntigravityHook(t, "pretool-bash", map[string]any{
				"conversationId": tc.convID,
				"workspacePaths": []string{root},
				"hookEventName":  "PreToolUse",
				"cwd":            root,
				"toolCall": map[string]any{
					"id":   "call-failclosed",
					"name": "run_command",
					"args": map[string]any{"CommandLine": "./le help"},
				},
			})
			if code != 0 {
				t.Fatalf("code = %d, want 0", code)
			}
			if decision := decodeDecision(t, stdout); decision.Decision != agDecisionDeny {
				t.Fatalf("expected fail-closed deny for %s, got decision=%q stdout=%q", tc.name, decision.Decision, stdout)
			}
		})
	}

	// Valid JSON metadata without rootConversationId is a main thread (matching
	// known_session.go:antigravityIdentity), not a malformed subagent.
	for _, tc := range []struct {
		name string
		meta string
	}{
		{"empty-object-metadata", `{}`},
		{"non-subagent-metadata", `{"conversationId":"conv-main-meta"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("ANTIGRAVITY_SOURCE_METADATA", tc.meta)
			t.Setenv(antigravityRootConversationEnv, "")
			sessionID, agentID, present := resolveAntigravityIdentity("conv-main-meta", "")
			if !present || sessionID != "conv-main-meta" || agentID != "" {
				t.Fatalf("resolveAntigravityIdentity = (%q, %q, %v), want (%q, \"\", true)", sessionID, agentID, present, "conv-main-meta")
			}
			code, stdout, _ := invokeAntigravityHook(t, "pretool-bash", map[string]any{
				"conversationId": "conv-main-meta",
				"workspacePaths": []string{root},
				"hookEventName":  "PreToolUse",
				"cwd":            root,
				"toolCall": map[string]any{
					"id":   "call-main-meta",
					"name": "run_command",
					"args": map[string]any{"CommandLine": "./le help"},
				},
			})
			if code != 0 || decodeDecision(t, stdout).Decision != agDecisionAllow {
				t.Fatalf("%s: code=%d stdout=%q, want 0 and allow", tc.name, code, stdout)
			}
		})
	}
}

func TestAntigravityStopAllowContinueAndTerminationReason(t *testing.T) {
	// 1. Allow when no claimed spec blocks stop.
	freeRoot := t.TempDir()
	code, stdout, stderr := runAntigravityHook(t, "block-premature-stop", map[string]any{
		"conversationId":    "conv-stop-free",
		"workspacePaths":    []string{freeRoot},
		"hookEventName":     "Stop",
		"cwd":               freeRoot,
		"terminationReason": "NO_TOOL_CALL",
	})
	if code != 0 || strings.TrimSpace(stdout) != "{}" {
		t.Fatalf("stop allow: code=%d stdout=%q stderr=%q, want 0 and {}", code, stdout, stderr)
	}

	// 2. Implemented-but-unclosed spec blocks stop on NO_TOOL_CALL when continuationActive is false,
	//    and emits {} on continuationActive=true, USER_CANCELED, and ERROR.
	closed := t.TempDir()
	writeFixtureFile(t, closed, "plan/post-release/engineering/spec-widget.md",
		"| Field | Value |\n|-------|-------|\n| Status | in-progress |\n\n## Goal\n")
	writeFixtureFile(t, closed, "plan/learned/900-widget.md", "# Widget\n")
	writeFixtureFile(t, closed, "tmp/session/.session-conv-stop-owed", "spec-widget.md\n")
	runFixtureGit(t, closed, [][]string{
		{"init", "--quiet"},
		{"add", "plan/learned/900-widget.md"},
		{"-c", "user.email=t@t", "-c", "user.name=t", "-c", "commit.gpgsign=false", "commit", "-q", "-m", "baseline"},
	})

	code, stdout, _ = runAntigravityHook(t, "block-premature-stop", map[string]any{
		"conversationId":     "conv-stop-owed",
		"workspacePaths":     []string{closed},
		"hookEventName":      "Stop",
		"cwd":                closed,
		"continuationActive": false,
		"terminationReason":  "NO_TOOL_CALL",
	})
	if code != 0 {
		t.Fatalf("stop continue: code = %d, want 0", code)
	}
	decision := decodeDecision(t, stdout)
	if decision.Decision != agDecisionContinue {
		t.Fatalf("stop continue: decision = %q, want %q (stdout=%q)", decision.Decision, agDecisionContinue, stdout)
	}
	if !strings.Contains(decision.Reason, "implemented but not closed") {
		t.Fatalf("stop continue reason missing closure explanation: %q", decision.Reason)
	}
	if strings.Contains(decision.Reason, "\x1b") {
		t.Fatalf("stop continue reason contains ANSI: %q", decision.Reason)
	}

	for _, tc := range []struct {
		name               string
		continuationActive bool
		terminationReason  string
	}{
		{"continuation-active", true, "NO_TOOL_CALL"},
		{"user-canceled", false, "USER_CANCELED"},
		{"error-termination", false, "ERROR"},
	} {
		code, stdout, _ = runAntigravityHook(t, "block-premature-stop", map[string]any{
			"conversationId":     "conv-stop-owed",
			"workspacePaths":     []string{closed},
			"hookEventName":      "Stop",
			"cwd":                closed,
			"continuationActive": tc.continuationActive,
			"terminationReason":  tc.terminationReason,
		})
		if code != 0 || strings.TrimSpace(stdout) != "{}" {
			t.Fatalf("stop %s: code=%d stdout=%q, want 0 and {}", tc.name, code, stdout)
		}
	}
}

func TestAntigravityReadFileByteOffsetAndByteCap(t *testing.T) {
	root := t.TempDir()

	// 1. ByteOffset > 0 must not record a whole-read marker or source marker.
	writeFixtureFile(t, root, "ai/doors/system.md", "# System door\n\n<!-- door-base: pkg cmd internal -->\n")
	writeFixtureFile(t, root, "internal/le/sample/producer.go", "package sample\n\nfunc F() {}\n")
	doorAbs := filepath.Join(root, "ai", "doors", "system.md")
	srcAbs := filepath.Join(root, "internal", "le", "sample", "producer.go")

	code, stdout, _ := runAntigravityHook(t, "mark-source-read", map[string]any{
		"conversationId": "conv-bo-1",
		"workspacePaths": []string{root},
		"hookEventName":  "PostToolUse",
		"cwd":            root,
		"toolCall": map[string]any{
			"id":   "call-bo-door",
			"name": "read_file",
			"args": map[string]any{"Path": doorAbs, "ByteOffset": 10},
		},
	})
	if code != 0 || strings.TrimSpace(stdout) != "{}" {
		t.Fatalf("ByteOffset door read: code=%d stdout=%q", code, stdout)
	}
	ctx, ok := newContext(Payload{SessionID: "conv-bo-1"}, root)
	if !ok {
		t.Fatal("newContext failed")
	}
	if marker := documentReadMarker(ctx, documentCheckout{root: root}, "ai/doors/system.md"); recorded(marker) {
		t.Fatalf("ByteOffset > 0 falsely marked door read whole at %s", marker)
	}

	code, stdout, _ = runAntigravityHook(t, "mark-source-read", map[string]any{
		"conversationId": "conv-bo-1",
		"workspacePaths": []string{root},
		"hookEventName":  "PostToolUse",
		"cwd":            root,
		"toolCall": map[string]any{
			"id":   "call-bo-src",
			"name": "read_file",
			"args": map[string]any{"Path": srcAbs, "ByteOffset": 5},
		},
	})
	if code != 0 || strings.TrimSpace(stdout) != "{}" {
		t.Fatalf("ByteOffset source read: code=%d stdout=%q", code, stdout)
	}
	if srcMarker := sourceReadMarker(ctx, documentCheckout{root: root}, "internal/le/sample/producer.go"); recorded(srcMarker) {
		t.Fatalf("ByteOffset > 0 falsely wrote source marker at %s", srcMarker)
	}

	// 2. Line 1 alone > 46080 bytes must NOT mark door read whole.
	hugeLineRoot := t.TempDir()
	hugeLine := "# " + strings.Repeat("x", antigravityReadByteCap+100) + "\n<!-- door-base: pkg cmd internal -->\n"
	writeFixtureFile(t, hugeLineRoot, "ai/doors/system.md", hugeLine)
	code, stdout, _ = runAntigravityHook(t, "mark-source-read", map[string]any{
		"conversationId": "conv-huge1",
		"workspacePaths": []string{hugeLineRoot},
		"hookEventName":  "PostToolUse",
		"cwd":            hugeLineRoot,
		"toolCall": map[string]any{
			"id":   "call-huge1",
			"name": "read_file",
			"args": map[string]any{"Path": filepath.Join(hugeLineRoot, "ai", "doors", "system.md")},
		},
	})
	if code != 0 || strings.TrimSpace(stdout) != "{}" {
		t.Fatalf("huge line 1 read: code=%d stdout=%q", code, stdout)
	}
	ctxHuge, _ := newContext(Payload{SessionID: "conv-huge1"}, hugeLineRoot)
	if marker := documentReadMarker(ctxHuge, documentCheckout{root: hugeLineRoot}, "ai/doors/system.md"); recorded(marker) {
		t.Fatalf("line 1 > 46080 bytes falsely marked door read whole at %s", marker)
	}

	// 3. Multi-line file <= 800 lines but > 46080 bytes must NOT mark door read whole.
	byteCapRoot := t.TempDir()
	longLine := strings.Repeat("a", 300) + "\n"
	byteCapDoor := "# System door\n<!-- door-base: pkg cmd internal -->\n" + strings.Repeat(longLine, 200)
	writeFixtureFile(t, byteCapRoot, "ai/doors/system.md", byteCapDoor)
	code, stdout, _ = runAntigravityHook(t, "mark-source-read", map[string]any{
		"conversationId": "conv-bytecap",
		"workspacePaths": []string{byteCapRoot},
		"hookEventName":  "PostToolUse",
		"cwd":            byteCapRoot,
		"toolCall": map[string]any{
			"id":   "call-bytecap",
			"name": "read_file",
			"args": map[string]any{"Path": filepath.Join(byteCapRoot, "ai", "doors", "system.md")},
		},
	})
	if code != 0 || strings.TrimSpace(stdout) != "{}" {
		t.Fatalf("byte-capped door read: code=%d stdout=%q", code, stdout)
	}
	ctxCap, _ := newContext(Payload{SessionID: "conv-bytecap"}, byteCapRoot)
	if marker := documentReadMarker(ctxCap, documentCheckout{root: byteCapRoot}, "ai/doors/system.md"); recorded(marker) {
		t.Fatalf("byte-capped >46080 byte door falsely marked read whole at %s", marker)
	}
}

func TestAntigravityRelativePathWithSubdirectoryCwd(t *testing.T) {
	root := t.TempDir()
	subDir := filepath.Join(root, "internal", "le", "sample")
	const convID = "conv-relcwd-1"
	const srcRel = "internal/le/sample/producer.go"

	writeFixtureFile(t, root, styleGuidePath, "# Ze Go Style\n")
	writeFixtureFile(t, root, "ai/doors/system.md", "# System door\n\n<!-- door-base: pkg cmd internal -->\n")
	writeFixtureFile(t, root, "ai/doors/le-tooling.md", "# Tooling door\n\n<!-- door-base: internal/le -->\n")
	writeFixtureFile(t, root, "ai/doors/README.md", "# Doors\n")
	writeFixtureFile(t, root, srcRel, "package sample\n\nfunc F() {}\n")

	// Relative read_file under subdirectory cwd records the marker under internal/le/sample/producer.go.
	code, stdout, _ := runAntigravityHook(t, "mark-source-read", map[string]any{
		"conversationId": convID,
		"workspacePaths": []string{root},
		"hookEventName":  "PostToolUse",
		"cwd":            subDir,
		"toolCall": map[string]any{
			"id":   "call-rel-read",
			"name": "read_file",
			"args": map[string]any{"Path": "producer.go"},
		},
	})
	if code != 0 || strings.TrimSpace(stdout) != "{}" {
		t.Fatalf("relative read_file: code=%d stdout=%q", code, stdout)
	}
	ctx, _ := newContext(Payload{SessionID: convID}, root)
	if marker := sourceReadMarker(ctx, documentCheckout{root: root}, srcRel); !recorded(marker) {
		t.Fatalf("relative read_file under subdir cwd did not record marker %s", marker)
	}

	// Relative write_file for a new Go file under subdirectory cwd resolves to subDir/new_file.go
	// and is denied by style/door gates before reading doors.
	code, stdout, _ = runAntigravityHook(t, "pretool-writeedit", map[string]any{
		"conversationId": convID,
		"workspacePaths": []string{root},
		"hookEventName":  "PreToolUse",
		"cwd":            subDir,
		"toolCall": map[string]any{
			"id":   "call-rel-write",
			"name": "write_file",
			"args": map[string]any{"Path": "new_file.go", "Content": "package sample\n"},
		},
	})
	if code != 0 {
		t.Fatalf("relative write_file: code=%d, want 0", code)
	}
	if decision := decodeDecision(t, stdout); decision.Decision != agDecisionDeny {
		t.Fatalf("relative write_file under subdir cwd: decision=%q, want deny", decision.Decision)
	}
}

func TestAntigravitySessionIDReadCapWorkspaceAndFailOpen(t *testing.T) {
	root := t.TempDir()

	// session-id preserves plain-text stdout and exit code 0.
	code, stdout, stderr := runAntigravityHook(t, "session-id", map[string]any{
		"conversationId": "conv-sid-1",
		"workspacePaths": []string{root},
		"hookEventName":  "SessionStart",
	})
	if code != 0 || strings.TrimSpace(stdout) != "conv-sid-1" || stderr != "" {
		t.Fatalf("session-id: code=%d stdout=%q stderr=%q, want 0, conv-sid-1, empty stderr", code, stdout, stderr)
	}

	// resolveAntigravityRoot prefers workspacePaths matching cwd over CLAUDE_PROJECT_DIR.
	otherDir := t.TempDir()
	t.Setenv("CLAUDE_PROJECT_DIR", otherDir)
	resolved, ok := resolveAntigravityRoot(&antigravityPayload{
		WorkspacePaths: []string{otherDir, root},
		Cwd:            filepath.Join(root, "internal", "le"),
	})
	if !ok || resolved != filepath.Clean(root) {
		t.Fatalf("resolveAntigravityRoot = (%q, %v), want (%q, true)", resolved, ok, filepath.Clean(root))
	}

	// An 801-line door read without EndLine hits read_file's 800-line cap and
	// is NOT recorded as a whole read.
	bigDoor := "# System door\n\n<!-- door-base: pkg cmd internal -->\n" + strings.Repeat("line\n", antigravityReadLineCap)
	writeFixtureFile(t, root, "ai/doors/system.md", bigDoor)
	doorAbs := filepath.Join(root, "ai", "doors", "system.md")
	code, stdout, _ = runAntigravityHook(t, "mark-source-read", map[string]any{
		"conversationId": "conv-cap-1",
		"workspacePaths": []string{root},
		"hookEventName":  "PostToolUse",
		"cwd":            root,
		"toolCall": map[string]any{
			"id":   "call-cap",
			"name": "read_file",
			"args": map[string]any{"Path": doorAbs},
		},
	})
	if code != 0 || strings.TrimSpace(stdout) != "{}" {
		t.Fatalf("801-line read: code=%d stdout=%q, want 0 and {}", code, stdout)
	}
	ctx, ok := newContext(Payload{SessionID: "conv-cap-1"}, root)
	if !ok {
		t.Fatal("newContext failed")
	}
	if marker := documentReadMarker(ctx, documentCheckout{root: root}, "ai/doors/system.md"); recorded(marker) {
		t.Fatalf("801-line door was falsely marked read whole at %s", marker)
	}

	// PostToolUse invoke_subagent with error != "" writes NO spawn marker;
	// successful invoke_subagent writes the spawn marker.
	code, stdout, _ = runAntigravityHook(t, "mark-agent-spawned", map[string]any{
		"conversationId": "conv-spawn-fail",
		"workspacePaths": []string{root},
		"hookEventName":  "PostToolUse",
		"cwd":            root,
		"error":          "agent failed",
		"toolCall": map[string]any{
			"id":   "call-spawn-fail",
			"name": "invoke_subagent",
			"args": map[string]any{"Agent": "ze-read"},
		},
	})
	if code != 0 || strings.TrimSpace(stdout) != "{}" {
		t.Fatalf("failed mark-agent-spawned: code=%d stdout=%q", code, stdout)
	}
	if _, err := os.Stat(filepath.Join(root, "tmp", "session", ".agent-spawned-conv-spawn-fail")); err == nil {
		t.Fatal("failed invoke_subagent unexpectedly wrote spawn marker")
	}

	code, stdout, _ = runAntigravityHook(t, "mark-agent-spawned", map[string]any{
		"conversationId": "conv-spawn-1",
		"workspacePaths": []string{root},
		"hookEventName":  "PostToolUse",
		"cwd":            root,
		"toolCall": map[string]any{
			"id":   "call-spawn",
			"name": "invoke_subagent",
			"args": map[string]any{"Agent": "ze-read"},
		},
	})
	if code != 0 || strings.TrimSpace(stdout) != "{}" {
		t.Fatalf("mark-agent-spawned: code=%d stdout=%q, want 0 and {}", code, stdout)
	}
	spawnMarker := filepath.Join(root, "tmp", "session", ".agent-spawned-conv-spawn-1")
	if _, err := os.Stat(spawnMarker); err != nil {
		t.Fatalf("expected spawn marker %s: %v", spawnMarker, err)
	}

	// Fail-open helper emits valid JSON for PreToolUse and non-PreToolUse events.
	var preOut, postOut bytes.Buffer
	writeAntigravityFailOpen("pretool-bash", &antigravityPayload{HookEventName: agEventPreToolUse}, &preOut)
	if decodeDecision(t, preOut.String()).Decision != agDecisionAllow {
		t.Fatalf("PreToolUse fail-open = %q, want allow", preOut.String())
	}
	writeAntigravityFailOpen("posttool-bash", &antigravityPayload{HookEventName: agEventPostToolUse}, &postOut)
	if strings.TrimSpace(postOut.String()) != "{}" {
		t.Fatalf("PostToolUse fail-open = %q, want {}", postOut.String())
	}
}

func TestAntigravityAdapterPreservesClaudePayloadProtocol(t *testing.T) {
	root := t.TempDir()
	code, stdout, stderr := runHook(t, root, "pretool-bash", map[string]any{
		"session_id": "claude-sess-1",
		"tool_name":  "Bash",
		"tool_input": map[string]any{"command": "git commit -m x"},
	})
	if code != 2 {
		t.Fatalf("Claude pretool-bash code = %d, want 2 (stdout=%q stderr=%q)", code, stdout, stderr)
	}
	if stdout != "" {
		t.Fatalf("Claude pretool-bash stdout = %q, want empty", stdout)
	}
	if !strings.Contains(stderr, "git commit") {
		t.Fatalf("Claude pretool-bash stderr missing refusal text: %q", stderr)
	}

	// Payloads carrying Claude snake_case fields (e.g. agent_id) are never hijacked as Antigravity.
	raw := []byte(`{"agent_id":"a1","conversationId":"c1"}`)
	var claude Payload
	if err := json.Unmarshal(raw, &claude); err != nil {
		t.Fatal(err)
	}
	if _, isAG := parseAntigravityPayload(raw, claude); isAG {
		t.Fatal("payload carrying Claude agent_id was misclassified as Antigravity")
	}
}

func TestAntigravityEditFileWithEditsTranslatesToMultiEdit(t *testing.T) {
	root := t.TempDir()
	const (
		convID     = "conv-multiedit-1"
		subDir     = "internal/component/sample"
		sampleRel  = subDir + "/sample.go"
		primaryRel = "docs/architecture/component/sample.md"
		planRel    = "plan/proposals/plan-multiedit.md"
	)
	readmeRel := seedCoveredSubsystemFixture(t, root, subDir, primaryRel, "")
	writeFixtureFile(t, root, sampleRel, "// Design: "+primaryRel+" -- sample\n\npackage sample\n\nfunc A() int { return 1 }\nfunc B() int { return 2 }\n")
	writeFixtureFile(t, root, planRel, "# Plan\n\nFirst line.\nSecond line.\n")

	sampleAbs := filepath.Join(root, filepath.FromSlash(sampleRel))
	planAbs := filepath.Join(root, filepath.FromSlash(planRel))

	// Unit check: edit_file with non-empty Edits translates to toolMultiEdit with mapped edits.
	t.Setenv(antigravitySourceMetadataEnv, "")
	t.Setenv(antigravityRootConversationEnv, "")
	translated := translateAntigravityPayload(&antigravityPayload{
		ConversationID: convID,
		WorkspacePaths: []string{root},
		HookEventName:  agEventPreToolUse,
		Cwd:            root,
		ToolCall: &antigravityToolCall{
			ID:   "call-me-1",
			Name: "edit_file",
			Args: map[string]any{
				"Path": sampleAbs,
				"Edits": []any{
					map[string]any{"Target": "return 1", "Replacement": "return 10"},
					map[string]any{"Target": "return 2", "Replacement": "return 20"},
				},
			},
		},
	}, root)
	if translated.ToolName != toolMultiEdit {
		t.Fatalf("translated ToolName = %q, want %q", translated.ToolName, toolMultiEdit)
	}
	edits, ok := translated.ToolInput["edits"].([]any)
	if !ok || len(edits) != 2 {
		t.Fatalf("translated edits = %#v, want 2 entries", translated.ToolInput["edits"])
	}
	firstEdit, _ := edits[0].(map[string]any)
	if firstEdit["old_string"] != "return 1" || firstEdit["new_string"] != "return 10" || firstEdit["replace_all"] != true {
		t.Fatalf("first translated edit = %#v, want old_string/new_string/replace_all", firstEdit)
	}

	// Read style guide and system door so writeDocsRead is the decisive gate on Go edits.
	readDoc := func(rel, callID string) {
		t.Helper()
		code, stdout, stderr := runAntigravityHook(t, testHookMarkSourceRead, map[string]any{
			"conversationId": convID,
			"workspacePaths": []string{root},
			"hookEventName":  agEventPostToolUse,
			"cwd":            root,
			"toolCall": map[string]any{
				"id":   callID,
				"name": testToolReadFile,
				"args": map[string]any{"Path": filepath.Join(root, filepath.FromSlash(rel))},
			},
		})
		if code != 0 || strings.TrimSpace(stdout) != "{}" {
			t.Fatalf("read %s: code=%d stdout=%q stderr=%q", rel, code, stdout, stderr)
		}
	}
	readDoc(styleGuidePath, "call-me-style")
	readDoc("ai/doors/system.md", "call-me-door")

	// End-to-end plan file: edit_file with Edits introducing sampleRel triggers writeDocsRead.
	planEditPayload := map[string]any{
		"conversationId": convID,
		"workspacePaths": []string{root},
		"hookEventName":  agEventPreToolUse,
		"cwd":            root,
		"toolCall": map[string]any{
			"id":   "call-me-plan",
			"name": "edit_file",
			"args": map[string]any{
				"Path": planAbs,
				"Edits": []any{
					map[string]any{"Target": "First line.", "Replacement": "Plain text."},
					map[string]any{"Target": "Second line.", "Replacement": "Update `" + sampleRel + "`."},
				},
			},
		},
	}
	code, stdout, _ := runAntigravityHook(t, "pretool-writeedit", planEditPayload)
	if code != 0 {
		t.Fatalf("plan edit_file Edits before read: code=%d, want 0", code)
	}
	decision := decodeDecision(t, stdout)
	if decision.Decision != agDecisionDeny {
		t.Fatalf("plan edit_file Edits before read: decision=%q, want deny (stdout=%q)", decision.Decision, stdout)
	}
	for _, want := range []string{readmeRel, primaryRel} {
		if !strings.Contains(decision.Reason, want) {
			t.Errorf("plan edit_file Edits refusal missing %q: %s", want, decision.Reason)
		}
	}

	// End-to-end Go file: edit_file with Edits triggers writeDocsRead before reading subsystem docs.
	goEditPayload := map[string]any{
		"conversationId": convID,
		"workspacePaths": []string{root},
		"hookEventName":  agEventPreToolUse,
		"cwd":            root,
		"toolCall": map[string]any{
			"id":   "call-me-go",
			"name": "edit_file",
			"args": map[string]any{
				"Path": sampleAbs,
				"Edits": []any{
					map[string]any{"Target": "return 1", "Replacement": "return 10"},
					map[string]any{"Target": "return 2", "Replacement": "return 20"},
				},
			},
		},
	}
	code, stdout, _ = runAntigravityHook(t, "pretool-writeedit", goEditPayload)
	if code != 0 {
		t.Fatalf("go edit_file Edits before read: code=%d, want 0", code)
	}
	decision = decodeDecision(t, stdout)
	if decision.Decision != agDecisionDeny {
		t.Fatalf("go edit_file Edits before read: decision=%q, want deny (stdout=%q)", decision.Decision, stdout)
	}
	for _, want := range []string{readmeRel, primaryRel} {
		if !strings.Contains(decision.Reason, want) {
			t.Errorf("go edit_file Edits refusal missing %q: %s", want, decision.Reason)
		}
	}

	// After reading the subsystem README and primary design doc, both MultiEdit calls are allowed.
	readDoc(readmeRel, "call-me-readme")
	readDoc(primaryRel, "call-me-primary")

	for _, tc := range []struct {
		name    string
		payload map[string]any
	}{
		{"plan", planEditPayload},
		{"go", goEditPayload},
	} {
		code, stdout, _ = runAntigravityHook(t, "pretool-writeedit", tc.payload)
		if code != 0 {
			t.Fatalf("%s edit_file Edits after read: code=%d, want 0", tc.name, code)
		}
		if dec := decodeDecision(t, stdout); dec.Decision != agDecisionAllow {
			t.Fatalf("%s edit_file Edits after read: decision=%q reason=%q, want allow", tc.name, dec.Decision, dec.Reason)
		}
	}
}

func TestAntigravityRootConversationIDAndPayloadFallback(t *testing.T) {
	const (
		readmeRel  = "internal/le/README.md"
		primaryRel = "docs/architecture/sample.md"
		testRel    = "internal/le/sample/sample_test.go"
		oldLine    = "\trequire.Equal(t, 1, got)"
		newLine    = "\trequire.Equal(t, 2, got)"
	)
	initial := "package sample\n\nimport \"testing\"\n\n// RFC requirement: RFC2119-1-1 positive\nfunc TestSampleRFC(t *testing.T) {\n" + oldLine + "\n}\n"

	setupRoot := func(t *testing.T) (root, testAbs string) {
		t.Helper()
		root = t.TempDir()
		writeFixtureFile(t, root, styleGuidePath, "# Ze Go Style\n")
		writeFixtureFile(t, root, "ai/doors/system.md", "# System door\n\n<!-- door-base: pkg cmd internal -->\n")
		writeFixtureFile(t, root, "ai/doors/le-tooling.md", "# Tooling door\n\n<!-- door-base: internal/le -->\n")
		writeFixtureFile(t, root, "ai/doors/README.md", "# Doors\n")
		writeFixtureFile(t, root, primaryRel, "<!-- source: internal/le/sample/ -->\n# Sample\n\nSample tooling design.\n")
		writeFixtureFile(t, root, readmeRel,
			"# le (`internal/le`)\n\nOwns sample tooling.\n\n"+
				"## Primary design document (read first)\n\n- `"+primaryRel+"`\n\n"+
				"## What to read before editing\n\n| Document | Why |\n|---|---|\n| `"+primaryRel+"` | Sample design |\n\n"+
				"## Packages here\n\n- `internal/le/sample` -- sample package\n") // <!-- doc-links: ignore (synthetic path of this test fixture, which exists only in its temporary checkout) -->
		writeFixtureFile(t, root, testRel, initial)
		runFixtureGit(t, root, [][]string{
			{"init", "--quiet"},
			{"add", testRel},
			{"-c", "user.email=t@t", "-c", "user.name=t", "-c", "commit.gpgsign=false", "commit", "-q", "-m", "baseline"},
		})
		return root, filepath.Join(root, filepath.FromSlash(testRel))
	}

	readDocsForSubagent := func(t *testing.T, root string, payload map[string]any) {
		t.Helper()
		for idx, doc := range []string{styleGuidePath, "ai/doors/system.md", "ai/doors/le-tooling.md", readmeRel, primaryRel} {
			call := map[string]any{
				"conversationId": payload["conversationId"],
				"workspacePaths": []string{root},
				"hookEventName":  agEventPostToolUse,
				"cwd":            root,
				"toolCall": map[string]any{
					"id":   "call-read-" + string(rune('a'+idx)),
					"name": testToolReadFile,
					"args": map[string]any{"Path": filepath.Join(root, filepath.FromSlash(doc))},
				},
			}
			if r, ok := payload["rootConversationId"]; ok {
				call["rootConversationId"] = r
			}
			code, stdout, _ := invokeAntigravityHook(t, testHookMarkSourceRead, call)
			if code != 0 || strings.TrimSpace(stdout) != "{}" {
				t.Fatalf("read %s: code=%d stdout=%q", doc, code, stdout)
			}
		}
	}

	// 1. ANTIGRAVITY_ROOT_CONVERSATION_ID resolves parent session when ANTIGRAVITY_SOURCE_METADATA is absent.
	t.Run("env-root-conversation-id", func(t *testing.T) {
		const (
			parentID = "conv-parent-env"
			childID  = "conv-child-env"
		)
		root, testAbs := setupRoot(t)
		t.Setenv("CLAUDE_CODE_SESSION_ID", "")
		t.Setenv("CLAUDE_PROJECT_DIR", "")
		t.Setenv(antigravitySourceMetadataEnv, "")
		t.Setenv(antigravityRootConversationEnv, parentID)

		sessionID, agentID, present := resolveAntigravityIdentity(childID, "")
		if !present || sessionID != parentID || agentID != childID {
			t.Fatalf("resolveAntigravityIdentity = (%q, %q, %v), want (%q, %q, true)", sessionID, agentID, present, parentID, childID)
		}

		// SessionStart injects subagent context naming parentID.
		code, stdout, stderr := invokeAntigravityHook(t, "session-start", map[string]any{
			"conversationId": childID,
			"workspacePaths": []string{root},
			"hookEventName":  agEventSessionStart,
			"cwd":            root,
		})
		if code != 0 {
			t.Fatalf("SessionStart code=%d stderr=%q", code, stderr)
		}
		var startOut antigravityInjectOutput
		if err := json.Unmarshal([]byte(stdout), &startOut); err != nil {
			t.Fatalf("SessionStart JSON: %v", err)
		}
		if len(startOut.InjectSteps) != 1 || !strings.Contains(startOut.InjectSteps[0].SystemMessage.SystemMessage, "Parent session ID: "+parentID) {
			t.Fatalf("SessionStart missing parent session ID %q: %+v", parentID, startOut)
		}

		// PreToolUse edit_file resolves ApprovalSession to parent's RFC ledger.
		readDocsForSubagent(t, root, map[string]any{"conversationId": childID})
		editCall := map[string]any{
			"conversationId": childID,
			"workspacePaths": []string{root},
			"hookEventName":  agEventPreToolUse,
			"cwd":            root,
			"toolCall": map[string]any{
				"id":   "call-edit-env",
				"name": "edit_file",
				"args": map[string]any{"Path": testAbs, "Target": oldLine, "Replacement": newLine},
			},
		}
		code, stdout, _ = invokeAntigravityHook(t, "pretool-writeedit", editCall)
		if code != 0 || decodeDecision(t, stdout).Decision != agDecisionDeny {
			t.Fatalf("edit_file before parent approval: code=%d stdout=%q, want deny", code, stdout)
		}
		parentNS, err := lepath.CommitSessionFor(root, parentID, "")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := rfc.Approve(root, parentNS, "sample.TestSampleRFC", "Thomas approved"); err != nil {
			t.Fatal(err)
		}
		code, stdout, _ = invokeAntigravityHook(t, "pretool-writeedit", editCall)
		if code != 0 {
			t.Fatalf("edit_file after parent approval: code=%d", code)
		}
		if dec := decodeDecision(t, stdout); dec.Decision != agDecisionAllow {
			t.Fatalf("edit_file after parent approval: decision=%q reason=%q, want allow", dec.Decision, dec.Reason)
		}
	})

	// 2. Payload rootConversationId resolves parent session when both env vars are absent.
	t.Run("payload-root-conversation-id", func(t *testing.T) {
		const (
			parentID = "conv-parent-json"
			childID  = "conv-child-json"
		)
		root, testAbs := setupRoot(t)
		t.Setenv("CLAUDE_CODE_SESSION_ID", "")
		t.Setenv("CLAUDE_PROJECT_DIR", "")
		t.Setenv(antigravitySourceMetadataEnv, "")
		t.Setenv(antigravityRootConversationEnv, "")

		sessionID, agentID, present := resolveAntigravityIdentity(childID, parentID)
		if !present || sessionID != parentID || agentID != childID {
			t.Fatalf("resolveAntigravityIdentity = (%q, %q, %v), want (%q, %q, true)", sessionID, agentID, present, parentID, childID)
		}

		readDocsForSubagent(t, root, map[string]any{"conversationId": childID, "rootConversationId": parentID})
		editCall := map[string]any{
			"conversationId":     childID,
			"rootConversationId": parentID,
			"workspacePaths":     []string{root},
			"hookEventName":      agEventPreToolUse,
			"cwd":                root,
			"toolCall": map[string]any{
				"id":   "call-edit-json",
				"name": "edit_file",
				"args": map[string]any{"Path": testAbs, "Target": oldLine, "Replacement": newLine},
			},
		}
		code, stdout, _ := invokeAntigravityHook(t, "pretool-writeedit", editCall)
		if code != 0 || decodeDecision(t, stdout).Decision != agDecisionDeny {
			t.Fatalf("edit_file before parent approval: code=%d stdout=%q, want deny", code, stdout)
		}
		parentNS, err := lepath.CommitSessionFor(root, parentID, "")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := rfc.Approve(root, parentNS, "sample.TestSampleRFC", "Thomas approved"); err != nil {
			t.Fatal(err)
		}
		code, stdout, _ = invokeAntigravityHook(t, "pretool-writeedit", editCall)
		if code != 0 {
			t.Fatalf("edit_file after parent approval: code=%d", code)
		}
		if dec := decodeDecision(t, stdout); dec.Decision != agDecisionAllow {
			t.Fatalf("edit_file after parent approval: decision=%q reason=%q, want allow", dec.Decision, dec.Reason)
		}
	})

	// 3. Unsafe rootConversationId in env or payload fails closed.
	t.Run("unsafe-root-fails-closed", func(t *testing.T) {
		root, _ := setupRoot(t)
		t.Setenv("CLAUDE_PROJECT_DIR", "")
		t.Setenv(antigravitySourceMetadataEnv, "")
		t.Setenv(antigravityRootConversationEnv, "../escape")
		code, stdout, _ := invokeAntigravityHook(t, "pretool-bash", map[string]any{
			"conversationId": "conv-child-bad",
			"workspacePaths": []string{root},
			"hookEventName":  agEventPreToolUse,
			"cwd":            root,
			"toolCall": map[string]any{
				"id":   "call-bad-env",
				"name": "run_command",
				"args": map[string]any{"CommandLine": "./le help"},
			},
		})
		if code != 0 || decodeDecision(t, stdout).Decision != agDecisionDeny {
			t.Fatalf("unsafe env root: code=%d stdout=%q, want 0 and deny", code, stdout)
		}

		t.Setenv(antigravityRootConversationEnv, "")
		code, stdout, _ = invokeAntigravityHook(t, "pretool-bash", map[string]any{
			"conversationId":     "conv-child-bad",
			"rootConversationId": "../escape",
			"workspacePaths":     []string{root},
			"hookEventName":      agEventPreToolUse,
			"cwd":                root,
			"toolCall": map[string]any{
				"id":   "call-bad-json",
				"name": "run_command",
				"args": map[string]any{"CommandLine": "./le help"},
			},
		})
		if code != 0 || decodeDecision(t, stdout).Decision != agDecisionDeny {
			t.Fatalf("unsafe payload root: code=%d stdout=%q, want 0 and deny", code, stdout)
		}
	})
}
