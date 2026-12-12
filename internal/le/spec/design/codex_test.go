// VALIDATES: a Codex subagent can record a verdict after reading each current
// document in the checkout, and an owner can approve the judged design.
// PREVENTS: accepting a thread ID alone, a stale or partial read, a result
// the reviewer never received, or a judgment by the author.
package specdesign_test

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/le/le/human/humantest"
	specdesign "github.com/ze-software/ze/internal/le/spec/design"
)

const (
	codexChild  = "019b1234-5678-7000-8000-000000000001"
	codexParent = "019b1234-5678-7000-8000-000000000002"
	codexLog    = "sessions/2026/12/12/rollout-2026-12-12T12-00-00-" + codexChild + ".jsonl"
)

func codexCheckout(t *testing.T) (root, home string) {
	t.Helper()
	root = widgetRoot(t)
	writeTree(t, root, map[string]string{widgetSpec: completeSpecText})
	home = t.TempDir()
	useJudge(t, "")
	t.Setenv("CLAUDE_CODE_SESSION_ID", "")
	t.Setenv("CODEX_HOME", home)
	t.Setenv("CODEX_THREAD_ID", codexChild)
	return root, home
}

// codexRollout records both the shell output and the text delivered to the
// reviewer. Only the latter can show that a read survived truncation.
func codexRollout(t *testing.T, root string, parts ...[2]int) string {
	t.Helper()
	var log strings.Builder
	encoder := json.NewEncoder(&log)
	record := func(kind string, payload map[string]any) {
		t.Helper()
		if err := encoder.Encode(map[string]any{"type": kind, "payload": payload}); err != nil {
			t.Fatal(err)
		}
	}
	record("session_meta", map[string]any{
		"id": codexChild, "cwd": root,
		"source": map[string]any{"subagent": map[string]any{
			"thread_spawn": map[string]any{"parent_thread_id": codexParent, "depth": 1},
		}},
	})
	record("event_msg", map[string]any{"type": "thread_settings_applied", "thread_id": codexChild})
	command := func(path, cmd, body string) {
		record("event_msg", map[string]any{
			"type": "item_completed", "thread_id": codexChild,
			"item": map[string]any{
				"type": "CommandExecution", "command": []string{"/bin/bash", "-lc", cmd},
				"cwd": "file://" + root, "status": "completed", "exit_code": 0, "aggregated_output": body,
			},
		})
		record("response_item", map[string]any{
			"type": "custom_tool_call_output", "call_id": path,
			"output": []map[string]string{
				{"type": "input_text", "text": "Script completed\nWall time 0.0 seconds\nOutput:\n"},
				{"type": "input_text", "text": body},
			},
		})
	}
	command(widgetDoor, "cat "+widgetDoor, readFixture(t, root, widgetDoor))
	page := readFixture(t, root, widgetPage)
	if len(parts) == 0 {
		command(widgetPage, "cat "+widgetPage, page)
	}
	lines := strings.SplitAfter(page, "\n")
	for _, part := range parts {
		cmd := "sed -n '" + strconv.Itoa(part[0]) + "," + strconv.Itoa(part[1]) + "p' " + widgetPage
		command(widgetPage, cmd, strings.Join(lines[part[0]-1:part[1]], ""))
	}
	return log.String()
}

func TestCodexJudgeAndApproveEndToEnd(t *testing.T) {
	root, home := codexCheckout(t)
	writeTree(t, home, map[string]string{codexLog: codexRollout(t, root)})
	if text, code := runJudge(t, "approve", "each verdict agrees with the current text"); code != 0 {
		t.Fatalf("judge answered %d, want 0:\n%s", code, text)
	}
	requireContains(t, "judge record", readRecord(t, root),
		"Digest: "+specdesign.DesignDigest(completeSpecText), "Verdict: approve", "Judge: codex+"+codexChild)
	humantest.Streams(t, "terminal")
	if text, code := runApprove(t, root, completeSpecText, "approved after Codex review"); code != 0 {
		t.Fatalf("approve answered %d, want 0:\n%s", code, text)
	}
}

func TestCodexJudgeRefusesInvalidEvidence(t *testing.T) {
	for _, tc := range []struct {
		name, before, after, want string
	}{
		{"different thread", `"id":"` + codexChild, `"id":"` + codexParent, "Codex"},
		{"own parent", codexParent, codexChild, "Codex"},
		{"inherited reads", `"thread_id":"` + codexChild, `"thread_id":"` + codexParent, "Codex"},
		{"parent command", `"thread_id":"` + codexChild + `","type":"item_completed"`, `"thread_id":"` + codexParent + `","type":"item_completed"`, widgetDoor},
		{"different checkout", `"cwd":"file://`, `"cwd":"file:///elsewhere`, widgetDoor},
		{"malformed transcript", "", "{", "Codex"},
		{"missing transcript", "", "", "Codex"},
		{"stale section", widgetDecision, "An earlier decision", widgetPage},
		{"partial door", widgetDoorRule, "", widgetDoor},
		{"unseen result", `"custom_tool_call_output"`, `"message"`, widgetDoor},
		{"failed command", `"exit_code":0`, `"exit_code":1`, widgetDoor},
		{"self edit", "", `{"type":"response_item","payload":{"type":"custom_tool_call","name":"apply_patch","call_id":"edit","input":"*** Begin Patch\n*** Update File: ` + widgetSpec + `\n@@\n-old\n+new\n*** End Patch"}}`, "edited"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root, home := codexCheckout(t)
			log := codexRollout(t, root)
			if tc.before != "" {
				if !strings.Contains(log, tc.before) {
					t.Fatalf("missing rollout field %q", tc.before)
				}
				writeTree(t, home, map[string]string{codexLog: strings.ReplaceAll(log, tc.before, tc.after)})
			} else if tc.after != "" {
				writeTree(t, home, map[string]string{codexLog: log + tc.after + "\n"})
			}
			text, code := runJudge(t, "approve", "each verdict agrees with the current text")
			if code != 2 {
				t.Fatalf("judge answered %d, want 2:\n%s", code, text)
			}
			requireContains(t, "refusal", text, tc.want)
			requireAbsent(t, root, judgedRecord)
		})
	}
}

// VALIDATES: ranges printed by documents cover the current decision through
// the next heading. A gap in the middle still blocks a refusal verdict.
func TestCodexJudgeCombinesRanges(t *testing.T) {
	root, home := codexCheckout(t)
	advice, _ := documentsText(t)
	requireContains(t, "documents", advice, "cat "+widgetDoor, "sed -n '5,11p' "+widgetPage)
	writeTree(t, home, map[string]string{codexLog: codexRollout(t, root, [2]int{5, 7}, [2]int{9, 11})})
	if text, code := runJudge(t, "refuse", "the design departs from the decision"); code != 2 {
		t.Fatalf("gap answered %d: %s", code, text)
	}
	requireAbsent(t, root, judgedRecord)
	writeTree(t, home, map[string]string{codexLog: codexRollout(t, root, [2]int{5, 8}, [2]int{9, 11})})
	if text, code := runJudge(t, "refuse", "the design departs from the decision"); code != 0 {
		t.Fatalf("complete ranges answered %d: %s", code, text)
	}
}

// VALIDATES: a command reading the spec may redirect its diagnostics. A
// command that writes to the spec makes this reviewer ineligible.
func TestCodexJudgeShellEdits(t *testing.T) {
	for _, tc := range []struct {
		cmd  string
		want int
	}{
		{"cat " + widgetSpec + " 2>/dev/null", 0},
		{"cp other.md " + widgetSpec, 2},
		{"echo changed > " + widgetSpec, 2},
	} {
		root, home := codexCheckout(t)
		cmd, err := json.Marshal([]string{"/bin/bash", "-lc", tc.cmd})
		if err != nil {
			t.Fatal(err)
		}
		log := codexRollout(t, root) + `{"type":"event_msg","payload":{"type":"item_completed","thread_id":"` + codexChild + `","item":{"type":"CommandExecution","command":` + string(cmd) + `}}}`
		writeTree(t, home, map[string]string{codexLog: log})
		text, code := runJudge(t, "approve", "each verdict agrees with the current text")
		if code != tc.want {
			t.Errorf("%s answered %d, want %d: %s", tc.cmd, code, tc.want, text)
		}
	}
}
