package hookruntime

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/le/coord"
	lepath "github.com/ze-software/ze/internal/le/le/path"
)

// VALIDATES: Codex PreToolUse envelopes (exec_command/shell with cmd or
// workspace_cwd/workspace_roots) pass through hookruntime's check chain,
// block raw go test/build with Codex permissionDecision="deny" guiding to ./le,
// fail open outside Ze checkouts, and leave Claude Bash payloads untouched.
func TestCodexPreToolBashAdapter(t *testing.T) {
	root, err := lepath.Root()
	if err != nil {
		t.Fatalf("lepath.Root: %v", err)
	}

	t.Run("raw go test via exec_command cmd is denied with Codex JSON", func(t *testing.T) {
		in := `{"session_id":"codex-1","tool_name":"exec_command","tool_input":{"cmd":"go test ./..."},"cwd":` +
			`"` + filepath.ToSlash(root) + `"}`
		var out, errOut bytes.Buffer
		code := Run("pretool-bash", strings.NewReader(in), &out, &errOut)
		if code != 0 {
			t.Fatalf("Run exit = %d, want 0 (Codex decision in stdout); stderr=%s", code, errOut.String())
		}
		var resp codexHookResponse
		if err := json.Unmarshal(out.Bytes(), &resp); err != nil {
			t.Fatalf("unmarshal stdout %q: %v", out.String(), err)
		}
		if resp.HookSpecificOutput.PermissionDecision != codexDecisionDeny {
			t.Fatalf("decision = %q, want %q (stdout=%s)", resp.HookSpecificOutput.PermissionDecision, codexDecisionDeny, out.String())
		}
		if !strings.Contains(resp.HookSpecificOutput.PermissionDecisionReason, "./le") {
			t.Fatalf("reason = %q, want guidance to ./le", resp.HookSpecificOutput.PermissionDecisionReason)
		}
	})

	t.Run("le test unit pkg via workspace_roots is allowed", func(t *testing.T) {
		in := `{"session_id":"codex-2","tool_name":"shell","tool_input":{"command":"./le test unit pkg path internal/le/job/"},"workspace_roots":[` +
			`"` + filepath.ToSlash(root) + `"]}`
		var out, errOut bytes.Buffer
		code := Run("pretool-bash", strings.NewReader(in), &out, &errOut)
		if code != 0 {
			t.Fatalf("Run exit = %d, want 0; stderr=%s", code, errOut.String())
		}
		if strings.TrimSpace(out.String()) != "{}" {
			t.Fatalf("stdout = %q, want {}", out.String())
		}
	})

	t.Run("non-ze workspace fails open with empty JSON", func(t *testing.T) {
		other := t.TempDir()
		if err := os.WriteFile(filepath.Join(other, "go.mod"), []byte("module other\n"), 0o600); err != nil {
			t.Fatalf("write go.mod: %v", err)
		}
		in := `{"session_id":"codex-3","tool_name":"exec_command","tool_input":{"cmd":"go test ./..."},"workspace_cwd":` +
			`"` + filepath.ToSlash(other) + `"}`
		var out, errOut bytes.Buffer
		code := Run("pretool-bash", strings.NewReader(in), &out, &errOut)
		if code != 0 {
			t.Fatalf("Run exit = %d, want 0", code)
		}
		if strings.TrimSpace(out.String()) != "{}" {
			t.Fatalf("stdout = %q, want {}", out.String())
		}
	})

	t.Run("ordinary Claude Bash payload stays on Claude path", func(t *testing.T) {
		in := `{"session_id":"claude-1","tool_name":"Bash","tool_input":{"command":"go test ./..."},"cwd":` +
			`"` + filepath.ToSlash(root) + `"}`
		var out, errOut bytes.Buffer
		code := Run("pretool-bash", strings.NewReader(in), &out, &errOut)
		if code != 2 {
			t.Fatalf("Claude Bash Run exit = %d, want 2", code)
		}
		if out.Len() != 0 {
			t.Fatalf("Claude Bash wrote stdout %q, want empty", out.String())
		}
		if errOut.Len() == 0 {
			t.Fatal("Claude Bash wrote empty stderr, want refusal")
		}
	})

	t.Run("hook invocation records lock-free coord activity pulse", func(t *testing.T) {
		coordDir := t.TempDir()
		t.Setenv("ZE_COORD_STATE_DIR", coordDir)
		env.ResetCache()
		t.Cleanup(env.ResetCache)

		in := `{"session_id":"codex-pulse-1","tool_name":"exec_command","tool_input":{"cmd":"./le spec current"},"cwd":` +
			`"` + filepath.ToSlash(root) + `"}`
		var out, errOut bytes.Buffer
		if code := Run("pretool-bash", strings.NewReader(in), &out, &errOut); code != 0 {
			t.Fatalf("Run exit = %d, want 0", code)
		}
		pulses := coord.LoadActivities(coordDir)
		p, ok := pulses["session-codex-pulse-1"]
		if !ok {
			t.Fatalf("expected session-codex-pulse-1 pulse in %+v", pulses)
		}
		if p.Harness != "codex" || p.Event != "PreToolUse" || p.Tool != toolBash {
			t.Fatalf("unexpected pulse: %+v", p)
		}
	})
}
