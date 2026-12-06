// VALIDATES: every synced harness directory in skillTrees carries a declared
// HarnessGrants row, every absent capability names its reason, and hook
// enforcement reflects live `.claude/settings.json` and `.agents/hooks.json`.
// PREVENTS: adding a new harness directory to ai sync without declaring which
// rules, hooks, and subagent definitions that harness actually enforces.
package aisync

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	lepath "github.com/ze-software/ze/internal/le/le/path"
)

func TestEverySyncedSkillTreeHasADeclaredHarnessRow(t *testing.T) {
	rows := DeclaredHarnesses()
	byDir := make(map[string]HarnessGrants, len(rows))
	for _, row := range rows {
		if _, dup := byDir[row.SkillsDir]; dup {
			t.Fatalf("duplicate harness declaration for %q", row.SkillsDir)
		}
		byDir[row.SkillsDir] = row
	}
	for _, tree := range skillTrees {
		if _, ok := byDir[tree]; !ok {
			t.Errorf("skillTrees contains %q with no HarnessGrants row in declaredHarnesses", tree)
		}
	}
	if len(rows) != len(skillTrees) {
		t.Errorf("declaredHarnesses has %d rows, skillTrees has %d entries", len(rows), len(skillTrees))
	}
}

func TestEveryAbsentHarnessCapabilityCarriesAReason(t *testing.T) {
	for _, row := range DeclaredHarnesses() {
		checks := []struct {
			name string
			cap  Capability
		}{
			{"skill-stubs", row.SkillStubs},
			{"agent-definitions", row.AgentDefinitions},
			{"hook-enforcement", row.HookEnforcement},
			{"include-expansion", row.IncludeExpansion},
		}
		for _, item := range checks {
			if item.cap.State == SupportUnspecified {
				t.Errorf("%s.%s is SupportUnspecified", row.Name, item.name)
			}
			if item.cap.State == SupportNo && strings.TrimSpace(item.cap.Reason) == "" {
				t.Errorf("%s.%s is SupportNo with no reason", row.Name, item.name)
			}
		}
		if row.Name == "claude" && row.AgentDefinitions.State != SupportYes {
			t.Errorf("claude must declare AgentDefinitions=yes because %s is mirrored", claudeAgents)
		}
		if row.Name != "claude" && row.AgentDefinitions.State == SupportYes {
			t.Errorf("%s declares AgentDefinitions=yes, but ai sync mirrors only %s", row.Name, claudeAgents)
		}
	}
}

func TestInspectHarnessesReadsLiveClaudeSettings(t *testing.T) {
	emptyRoot := t.TempDir()
	withoutHooks := InspectHarnesses(emptyRoot)
	var claudeEmpty HarnessGrants
	for _, row := range withoutHooks {
		if row.Name == "claude" {
			claudeEmpty = row
		}
	}
	if claudeEmpty.HookEnforcement.State != SupportNo {
		t.Fatalf("empty checkout reported claude hooks=%v, want SupportNo", claudeEmpty.HookEnforcement.State)
	}
	if !strings.Contains(claudeEmpty.HookEnforcement.Reason, claudeSettingsFile) {
		t.Errorf("missing settings reason = %q, want mention of %s", claudeEmpty.HookEnforcement.Reason, claudeSettingsFile)
	}

	root, err := lepath.Root()
	if err != nil {
		t.Fatalf("find repo root: %v", err)
	}
	live := InspectHarnesses(root)
	var claudeLive HarnessGrants
	for _, row := range live {
		if row.Name == "claude" {
			claudeLive = row
		}
	}
	if claudeLive.HookEnforcement.State != SupportYes {
		t.Fatalf("live checkout %s reported claude hooks=%v (%s), want SupportYes",
			filepath.Join(root, claudeSettingsFile), claudeLive.HookEnforcement.State, claudeLive.HookEnforcement.Reason)
	}
}

func TestInspectHarnessesReadsLiveAgentsHooks(t *testing.T) {
	emptyRoot := t.TempDir()
	agentsEmpty := harnessRow(t, InspectHarnesses(emptyRoot), "agents")
	if agentsEmpty.HookEnforcement.State != SupportNo {
		t.Fatalf("empty checkout reported agents hooks=%v, want SupportNo", agentsEmpty.HookEnforcement.State)
	}
	if !strings.Contains(agentsEmpty.HookEnforcement.Reason, agentsHooksFile) {
		t.Errorf("missing hooks reason = %q, want mention of %s", agentsEmpty.HookEnforcement.Reason, agentsHooksFile)
	}

	unwiredCases := []struct {
		name string
		body string
	}{
		{
			name: "disabled-only hook",
			body: `{"ze-disabled":{"enabled":false,"PreToolUse":[{"matcher":"run_command","hooks":[{"type":"command","command":"../le ai hooks pretool-bash"}]}]}}`,
		},
		{
			name: "invalid JSON",
			body: `{not valid json`,
		},
		{
			name: "empty event array",
			body: `{"ze-empty":{"PreToolUse":[]}}`,
		},
		{
			name: "matcher group with empty hooks",
			body: `{"ze-empty-group":{"PreToolUse":[{"matcher":"run_command","hooks":[]}]}}`,
		},
		{
			name: "null entry in grouped event",
			body: `{"ze-null-group":{"PreToolUse":[null]}}`,
		},
		{
			name: "null entry in flat event",
			body: `{"ze-null-flat":{"SessionStart":[null]}}`,
		},
		{
			name: "flat handler with blank command",
			body: `{"ze-blank-flat":{"SessionStart":[{"type":"command","command":"   "}]}}`,
		},
		{
			name: "grouped handler with empty command",
			body: `{"ze-blank-group":{"PreToolUse":[{"matcher":"run_command","hooks":[{"type":"command","command":""}]}]}}`,
		},
	}
	for _, tc := range unwiredCases {
		t.Run(tc.name, func(t *testing.T) {
			caseRoot := t.TempDir()
			hooksPath := filepath.Join(caseRoot, filepath.FromSlash(agentsHooksFile))
			if err := os.MkdirAll(filepath.Dir(hooksPath), dirMode); err != nil {
				t.Fatalf("mkdir %s: %v", filepath.Dir(hooksPath), err)
			}
			if err := os.WriteFile(hooksPath, []byte(tc.body), fileMode); err != nil {
				t.Fatalf("write %s: %v", hooksPath, err)
			}
			row := harnessRow(t, InspectHarnesses(caseRoot), "agents")
			if row.HookEnforcement.State != SupportNo {
				t.Fatalf("%s reported agents hooks=%v, want SupportNo", tc.name, row.HookEnforcement.State)
			}
			if !strings.Contains(row.HookEnforcement.Reason, agentsHooksFile) {
				t.Errorf("%s reason = %q, want mention of %s", tc.name, row.HookEnforcement.Reason, agentsHooksFile)
			}
		})
	}

	root, err := lepath.Root()
	if err != nil {
		t.Fatalf("find repo root: %v", err)
	}
	agentsLive := harnessRow(t, InspectHarnesses(root), "agents")
	if agentsLive.HookEnforcement.State != SupportYes {
		t.Fatalf("live checkout %s reported agents hooks=%v (%s), want SupportYes",
			filepath.Join(root, filepath.FromSlash(agentsHooksFile)), agentsLive.HookEnforcement.State, agentsLive.HookEnforcement.Reason)
	}

	knownVerbs := readClaudeHookVerbs(t, root)
	commands := readAgentsHookCommands(t, root)
	if len(commands) == 0 {
		t.Fatalf("%s declared no hook commands", agentsHooksFile)
	}
	for _, cmd := range commands {
		if strings.TrimSpace(cmd) == "" {
			t.Errorf("%s contains an empty hook command", agentsHooksFile)
			continue
		}
		verb, ok := strings.CutPrefix(cmd, "../le ai hooks ")
		if !ok {
			t.Errorf("%s command %q does not invoke ../le ai hooks <verb>", agentsHooksFile, cmd)
			continue
		}
		if verb == "" {
			t.Errorf("%s command %q has empty hook verb", agentsHooksFile, cmd)
			continue
		}
		if strings.ContainsAny(verb, " \t\n") {
			t.Errorf("%s command %q has unexpected whitespace in verb %q", agentsHooksFile, cmd, verb)
			continue
		}
		if !knownVerbs[verb] {
			t.Errorf("%s invokes unknown hook verb %q not present in %s", agentsHooksFile, verb, claudeSettingsFile)
		}
	}
}

func harnessRow(t *testing.T, rows []HarnessGrants, name string) HarnessGrants {
	t.Helper()
	for _, row := range rows {
		if row.Name == name {
			return row
		}
	}
	t.Fatalf("harness %q not found in %v", name, rows)
	return HarnessGrants{}
}

func readClaudeHookVerbs(t *testing.T, root string) map[string]bool {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(claudeSettingsFile)))
	if err != nil {
		t.Fatalf("read %s: %v", claudeSettingsFile, err)
	}
	var parsed struct {
		Hooks map[string][]agentHookGroup `json:"hooks"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		t.Fatalf("parse %s: %v", claudeSettingsFile, err)
	}
	verbs := make(map[string]bool)
	for _, groups := range parsed.Hooks {
		for _, group := range groups {
			for _, handler := range group.Hooks {
				_, verb, ok := strings.Cut(handler.Command, "le ai hooks ")
				if !ok {
					continue
				}
				verbs[strings.TrimSpace(verb)] = true
			}
		}
	}
	return verbs
}

func readAgentsHookCommands(t *testing.T, root string) []string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(agentsHooksFile)))
	if err != nil {
		t.Fatalf("read %s: %v", agentsHooksFile, err)
	}
	var parsed map[string]agentHookEntry
	if err := json.Unmarshal(raw, &parsed); err != nil {
		t.Fatalf("parse %s: %v", agentsHooksFile, err)
	}
	var commands []string
	collectFlat := func(handlers []agentHookHandler) {
		for _, handler := range handlers {
			commands = append(commands, handler.Command)
		}
	}
	collectGrouped := func(groups []agentHookGroup) {
		for _, group := range groups {
			if len(group.Hooks) == 0 {
				t.Errorf("%s matcher %q declares no hook handlers", agentsHooksFile, group.Matcher)
			}
			collectFlat(group.Hooks)
		}
	}
	for _, entry := range parsed {
		collectFlat(entry.SessionStart)
		collectFlat(entry.PreInvocation)
		collectFlat(entry.PostInvocation)
		collectFlat(entry.Stop)
		collectGrouped(entry.PreToolUse)
		collectGrouped(entry.PostToolUse)
	}
	return commands
}

func TestReportTextIncludesHarnessCapabilities(t *testing.T) {
	report := Report{
		Mode:      modeCheck,
		Harnesses: DeclaredHarnesses(),
	}
	text := report.Text()
	if !strings.Contains(text, "harnesses (what each synced harness enforces):") {
		t.Fatalf("Report.Text() omitted harness section:\n%s", text)
	}
	if !strings.Contains(text, "claude (.claude/skills): skills=yes, agents=yes, hooks=yes, includes=yes") {
		t.Errorf("Report.Text() missing claude row:\n%s", text)
	}
	if !strings.Contains(text, "agents (.agents/skills): skills=yes, agents=no, hooks=yes, includes=no") {
		t.Errorf("Report.Text() missing agents row:\n%s", text)
	}
}
