// VALIDATES: hookSourceRead (Claude Read and Antigravity read_file) and
// bashDocRead (plain cat, sed -n, head, tail) record tracked Markdown reads
// into per-agent ledgers keyed by AgentFingerprint, reject searches, pipelines,
// redirections, expansions, and out-of-checkout paths, and isolate parent and
// subagent ledgers.
// PREVENTS: unread subsystem docs being credited by grep/rg/piped commands or
// outside paths, valid Read/read_file/Bash prints going unrecorded, or parent
// reads leaking into subagent contexts.
package hookruntime

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/ze-software/ze/internal/le/doc/readrecord"
	lepath "github.com/ze-software/ze/internal/le/le/path"
)

const (
	testHookMarkSourceRead = "mark-source-read"
	testToolReadFile       = "read_file"
	testSampleReadmeRel    = "internal/le/sample/README.md"
	testSamplePrimaryRel   = "docs/architecture/sample.md"
)

func readAgentDocLedger(t *testing.T, root, sessionID, agentID string) map[string]bool {
	t.Helper()
	fp, err := lepath.AgentFingerprint(sessionID, agentID)
	if err != nil {
		t.Fatalf("AgentFingerprint(%q, %q): %v", sessionID, agentID, err)
	}
	ledger := readrecord.DocLedgerPath(readrecord.SessionDir(root), fp)
	got, err := readrecord.ReadDocLedger(ledger)
	if err != nil {
		t.Fatalf("ReadDocLedger(%q): %v", ledger, err)
	}
	return got
}

func TestDocReadLedgerRecordsReadTool(t *testing.T) {
	root := t.TempDir()
	const (
		goRel      = "internal/le/sample/sample.go"
		missingRel = "docs/architecture/missing.md"
		escapeRel  = "docs/architecture/escape.md"
	)
	writeFixtureFile(t, root, testSampleReadmeRel, "# Sample\n\nOwns sample.\n")
	writeFixtureFile(t, root, testSamplePrimaryRel, "# Sample Design\n\nLine 2.\nLine 3.\n")
	writeFixtureFile(t, root, goRel, "package sample\n")

	outsideDir := t.TempDir()
	outsideDoc := filepath.Join(outsideDir, "outside.md")
	if err := os.WriteFile(outsideDoc, []byte("# Outside\n"), 0o600); err != nil {
		t.Fatalf("write outside doc: %v", err)
	}
	escapePath := filepath.Join(root, filepath.FromSlash(escapeRel))
	if err := os.Symlink(outsideDoc, escapePath); err != nil {
		t.Fatalf("symlink outside doc: %v", err)
	}

	t.Run("claude", func(t *testing.T) {
		const sessionID = "sess-ledger-claude-1"
		// Partial Read of testSamplePrimaryRel (offset/limit) still counts per D-1.
		for _, req := range []map[string]any{
			{toolInputFilePath: filepath.Join(root, filepath.FromSlash(testSampleReadmeRel))},
			{toolInputFilePath: filepath.Join(root, filepath.FromSlash(testSamplePrimaryRel)), "offset": float64(1), "limit": float64(2)},
			{toolInputFilePath: outsideDoc},
			{toolInputFilePath: filepath.Join(root, filepath.FromSlash(missingRel))},
			{toolInputFilePath: filepath.Join(root, filepath.FromSlash(goRel))},
			{toolInputFilePath: escapePath},
		} {
			code, _, errOut := runHook(t, root, testHookMarkSourceRead, map[string]any{
				"session_id": sessionID,
				"tool_name":  toolRead,
				"tool_input": req,
			})
			if code != 0 {
				t.Fatalf("mark-source-read %v: code=%d stderr=%q", req, code, errOut)
			}
		}

		got := readAgentDocLedger(t, root, sessionID, "")
		if !got[testSampleReadmeRel] {
			t.Errorf("claude ledger missing %q (got %v)", testSampleReadmeRel, got)
		}
		if !got[testSamplePrimaryRel] {
			t.Errorf("claude ledger missing %q (got %v)", testSamplePrimaryRel, got)
		}
		if len(got) != 2 {
			t.Errorf("claude ledger recorded unexpected entries: %v", got)
		}
	})

	t.Run("antigravity", func(t *testing.T) {
		const convID = "conv-ledger-ag-1"
		readCalls := []struct {
			path    string
			callErr string
		}{
			{path: filepath.Join(root, filepath.FromSlash(testSampleReadmeRel))},
			{path: testSamplePrimaryRel},
			{path: outsideDoc},
			{path: filepath.Join(root, filepath.FromSlash(missingRel))},
			{path: filepath.Join(root, filepath.FromSlash(goRel))},
			{path: escapePath},
			{path: filepath.Join(root, filepath.FromSlash("docs/architecture/failed.md")), callErr: "permission denied"},
		}
		writeFixtureFile(t, root, "docs/architecture/failed.md", "# Failed Read\n")

		for index, call := range readCalls {
			payload := map[string]any{
				"conversationId": convID,
				"workspacePaths": []string{root},
				"hookEventName":  agEventPostToolUse,
				"cwd":            root,
				"toolCall": map[string]any{
					"id":   "read-" + string(rune('a'+index)),
					"name": testToolReadFile,
					"args": map[string]any{"Path": call.path},
				},
			}
			if call.callErr != "" {
				payload["error"] = call.callErr
			}
			code, _, errOut := runAntigravityHook(t, testHookMarkSourceRead, payload)
			if code != 0 {
				t.Fatalf("antigravity mark-source-read %s: code=%d stderr=%q", call.path, code, errOut)
			}
		}

		got := readAgentDocLedger(t, root, convID, "")
		if !got[testSampleReadmeRel] {
			t.Errorf("antigravity ledger missing %q (got %v)", testSampleReadmeRel, got)
		}
		if !got[testSamplePrimaryRel] {
			t.Errorf("antigravity ledger missing %q (got %v)", testSamplePrimaryRel, got)
		}
		if got["docs/architecture/failed.md"] {
			t.Errorf("antigravity ledger recorded failed read_file call: %v", got)
		}
		if len(got) != 2 {
			t.Errorf("antigravity ledger recorded unexpected entries: %v", got)
		}
	})
}

func TestDocReadLedgerRecordsBashPrint(t *testing.T) {
	root := t.TempDir()
	writeFixtureFile(t, root, testSampleReadmeRel, "# Sample\n\nOwns sample.\n")
	writeFixtureFile(t, root, testSamplePrimaryRel, "# Sample Design\n\nLine 2.\nLine 3.\n")

	outsideDir := t.TempDir()
	outsideDoc := filepath.Join(outsideDir, "outside.md")
	if err := os.WriteFile(outsideDoc, []byte("# Outside\n"), 0o600); err != nil {
		t.Fatalf("write outside doc: %v", err)
	}

	recordedCases := []struct {
		name    string
		command string
		want    []string
	}{
		{name: "cat", command: "cat " + testSampleReadmeRel, want: []string{testSampleReadmeRel}},
		{name: "cat-n", command: "cat -n " + testSamplePrimaryRel, want: []string{testSamplePrimaryRel}},
		{name: "sed-range", command: "sed -n '1,50p' " + testSamplePrimaryRel, want: []string{testSamplePrimaryRel}},
		{name: "sed-to-eof", command: "sed -n '1,$p' " + testSampleReadmeRel, want: []string{testSampleReadmeRel}},
		{name: "head-default", command: "head " + testSamplePrimaryRel, want: []string{testSamplePrimaryRel}},
		{name: "head-n", command: "head -n 20 " + testSampleReadmeRel, want: []string{testSampleReadmeRel}},
		{name: "head-short", command: "head -15 " + testSamplePrimaryRel, want: []string{testSamplePrimaryRel}},
		{name: "tail-default", command: "tail " + testSamplePrimaryRel, want: []string{testSamplePrimaryRel}},
		{name: "tail-n", command: "tail -n 20 " + testSampleReadmeRel, want: []string{testSampleReadmeRel}},
		{name: "tail-plus", command: "tail -n +1 " + testSamplePrimaryRel, want: []string{testSamplePrimaryRel}},
		{name: "tail-short", command: "tail -10 " + testSampleReadmeRel, want: []string{testSampleReadmeRel}},
		{name: "cd-then-cat", command: "cd internal/le/sample && cat README.md", want: []string{testSampleReadmeRel}},
		{name: "chained-prints", command: "cat " + testSampleReadmeRel + " && head -n 5 " + testSamplePrimaryRel, want: []string{testSampleReadmeRel, testSamplePrimaryRel}},
	}

	for index, tc := range recordedCases {
		t.Run("record/"+tc.name, func(t *testing.T) {
			sessionID := "sess-bash-rec-" + string(rune('a'+index))
			code, _, message := runHook(t, root, "pretool-bash", map[string]any{
				"session_id": sessionID,
				"cwd":        root,
				"tool_name":  toolBash,
				"tool_input": map[string]any{"command": tc.command},
			})
			if code != 0 {
				t.Fatalf("pretool-bash %q: code=%d want 0 (message=%q)", tc.command, code, message)
			}
			got := readAgentDocLedger(t, root, sessionID, "")
			for _, want := range tc.want {
				if !got[want] {
					t.Errorf("%q did not record %q (got %v)", tc.command, want, got)
				}
			}
			if len(got) != len(tc.want) {
				t.Errorf("%q recorded %v, want %v", tc.command, got, tc.want)
			}
		})
	}

	unrecordedCases := []struct {
		name    string
		command string
	}{
		{name: "grep", command: "grep Sample " + testSamplePrimaryRel},
		{name: "rg", command: "rg Sample " + testSamplePrimaryRel},
		{name: "piped-cat", command: "cat " + testSamplePrimaryRel + " | grep Sample"},
		{name: "redirected-cat", command: "cat " + testSamplePrimaryRel + " > /dev/null"},
		{name: "cmd-subst", command: "cat $(echo " + testSamplePrimaryRel + ")"},
		{name: "var-expansion", command: "cat $DOC"},
		{name: "sed-regex-search", command: "sed -n '/Sample/p' " + testSamplePrimaryRel},
		{name: "sed-without-n", command: "sed '1,10p' " + testSamplePrimaryRel},
		{name: "sed-zero-line", command: "sed -n '0p' " + testSamplePrimaryRel},
		{name: "sed-zero-range", command: "sed -n '0,10p' " + testSamplePrimaryRel},
		{name: "sed-zero-quit", command: "sed -n '1,5p;0q' " + testSamplePrimaryRel},
		{name: "head-zero", command: "head -n 0 " + testSamplePrimaryRel},
		{name: "missing-first-operand", command: "cat docs/architecture/missing.md && cat " + testSamplePrimaryRel},
		{name: "outside-checkout", command: "cat " + outsideDoc},
	}

	for index, tc := range unrecordedCases {
		t.Run("ignore/"+tc.name, func(t *testing.T) {
			sessionID := "sess-bash-ign-" + string(rune('a'+index))
			ctx, ok := newContext(Payload{
				SessionID: sessionID,
				Cwd:       root,
				ToolName:  toolBash,
				ToolInput: map[string]any{"command": tc.command},
			}, root)
			if !ok {
				t.Fatal("newContext failed")
			}
			if result := bashDocRead(ctx); result != nil {
				t.Fatalf("bashDocRead(%q) returned verdict %+v, want nil", tc.command, result)
			}
			got := readAgentDocLedger(t, root, sessionID, "")
			if len(got) != 0 {
				t.Errorf("%q unexpectedly recorded %v", tc.command, got)
			}
		})
	}

	t.Run("ignore/earlier-refused", func(t *testing.T) {
		const (
			unitSession = "sess-bash-earlier-refused-unit"
			e2eSession  = "sess-bash-earlier-refused-e2e"
		)
		// Direct check: bashDocRead records nothing when an earlier check refused the call.
		ctx, ok := newContext(Payload{
			SessionID: unitSession,
			Cwd:       root,
			ToolName:  toolBash,
			ToolInput: map[string]any{"command": "cat " + testSamplePrimaryRel},
		}, root)
		if !ok {
			t.Fatal("newContext failed")
		}
		ctx.call.refused = true
		if result := bashDocRead(ctx); result != nil {
			t.Fatalf("bashDocRead with earlierRefused returned %+v, want nil", result)
		}
		if got := readAgentDocLedger(t, root, unitSession, ""); len(got) != 0 {
			t.Errorf("bashDocRead credited read despite earlierRefused: %v", got)
		}

		// End-to-end: `cd /tmp && cat <abs>` is refused by bashSystemTmp before
		// bashDocRead runs; without earlierRefused, bashDocRead would accept the
		// leading cd + cat and credit testSamplePrimaryRel.
		absPrimary := filepath.Join(root, filepath.FromSlash(testSamplePrimaryRel))
		code, _, message := runHook(t, root, "pretool-bash", map[string]any{
			"session_id": e2eSession,
			"cwd":        root,
			"tool_name":  toolBash,
			"tool_input": map[string]any{"command": "cd /tmp && cat " + absPrimary},
		})
		if code != 2 {
			t.Fatalf("refused /tmp cat: code=%d, want 2 (message=%q)", code, message)
		}
		if got := readAgentDocLedger(t, root, e2eSession, ""); len(got) != 0 {
			t.Errorf("refused pretool-bash call credited doc read: %v", got)
		}
	})

	t.Run("ignore/unreadable-file", func(t *testing.T) {
		if os.Geteuid() == 0 {
			t.Skip("running as root bypasses 0o000 file mode")
		}
		const (
			sessionID     = "sess-bash-unreadable"
			unreadableRel = "docs/architecture/unreadable.md"
		)
		writeFixtureFile(t, root, unreadableRel, "# Unreadable\n")
		unreadableAbs := filepath.Join(root, filepath.FromSlash(unreadableRel))
		if err := os.Chmod(unreadableAbs, 0o000); err != nil {
			t.Fatalf("chmod 0o000 %s: %v", unreadableAbs, err)
		}
		t.Cleanup(func() {
			_ = os.Chmod(unreadableAbs, 0o600)
		})
		code, _, message := runHook(t, root, "pretool-bash", map[string]any{
			"session_id": sessionID,
			"cwd":        root,
			"tool_name":  toolBash,
			"tool_input": map[string]any{"command": "cat " + unreadableRel},
		})
		if code != 0 {
			t.Fatalf("pretool-bash unreadable cat: code=%d, want 0 (message=%q)", code, message)
		}
		if got := readAgentDocLedger(t, root, sessionID, ""); len(got) != 0 {
			t.Errorf("unreadable file unexpectedly credited as read: %v", got)
		}
	})
}

func TestDocReadLedgerIsPerAgent(t *testing.T) {
	root := t.TempDir()
	const childDoc = "docs/architecture/child.md"
	writeFixtureFile(t, root, testSampleReadmeRel, "# Sample\n")
	writeFixtureFile(t, root, testSamplePrimaryRel, "# Sample Design\n")
	writeFixtureFile(t, root, childDoc, "# Child Design\n")

	t.Run("claude", func(t *testing.T) {
		const (
			sessionID = "sess-per-agent-1"
			childID   = "agent-child-1"
			siblingID = "agent-sibling-2"
		)

		code, _, errOut := runHook(t, root, testHookMarkSourceRead, map[string]any{
			"session_id": sessionID,
			"tool_name":  toolRead,
			"tool_input": map[string]any{toolInputFilePath: filepath.Join(root, filepath.FromSlash(testSampleReadmeRel))},
		})
		if code != 0 {
			t.Fatalf("parent mark-source-read: code=%d stderr=%q", code, errOut)
		}
		code, _, errOut = runHook(t, root, "pretool-bash", map[string]any{
			"session_id": sessionID,
			"cwd":        root,
			"tool_name":  toolBash,
			"tool_input": map[string]any{"command": "cat " + testSamplePrimaryRel},
		})
		if code != 0 {
			t.Fatalf("parent pretool-bash: code=%d stderr=%q", code, errOut)
		}

		parentLedger := readAgentDocLedger(t, root, sessionID, "")
		if !parentLedger[testSampleReadmeRel] || !parentLedger[testSamplePrimaryRel] {
			t.Fatalf("parent ledger = %v, want %q and %q", parentLedger, testSampleReadmeRel, testSamplePrimaryRel)
		}
		if childBefore := readAgentDocLedger(t, root, sessionID, childID); len(childBefore) != 0 {
			t.Fatalf("subagent inherited parent reads: %v", childBefore)
		}

		code, _, errOut = runHook(t, root, testHookMarkSourceRead, map[string]any{
			"session_id": sessionID,
			"agent_id":   childID,
			"tool_name":  toolRead,
			"tool_input": map[string]any{toolInputFilePath: filepath.Join(root, filepath.FromSlash(childDoc))},
		})
		if code != 0 {
			t.Fatalf("child mark-source-read: code=%d stderr=%q", code, errOut)
		}

		childLedger := readAgentDocLedger(t, root, sessionID, childID)
		if !childLedger[childDoc] || len(childLedger) != 1 {
			t.Fatalf("child ledger = %v, want only %q", childLedger, childDoc)
		}
		parentAfter := readAgentDocLedger(t, root, sessionID, "")
		if parentAfter[childDoc] {
			t.Errorf("parent ledger leaked child read %q: %v", childDoc, parentAfter)
		}
		if siblingLedger := readAgentDocLedger(t, root, sessionID, siblingID); len(siblingLedger) != 0 {
			t.Errorf("sibling ledger leaked reads: %v", siblingLedger)
		}
	})

	t.Run("antigravity", func(t *testing.T) {
		const (
			parentConv = "conv-parent-iso-1"
			childConv  = "conv-child-iso-1"
		)
		code, _, errOut := runAntigravityHook(t, testHookMarkSourceRead, map[string]any{
			"conversationId": parentConv,
			"workspacePaths": []string{root},
			"hookEventName":  agEventPostToolUse,
			"cwd":            root,
			"toolCall": map[string]any{
				"id":   "read-parent",
				"name": testToolReadFile,
				"args": map[string]any{"Path": filepath.Join(root, filepath.FromSlash(testSampleReadmeRel))},
			},
		})
		if code != 0 {
			t.Fatalf("antigravity parent read_file: code=%d stderr=%q", code, errOut)
		}

		meta, err := json.Marshal(map[string]string{"rootConversationId": parentConv})
		if err != nil {
			t.Fatalf("marshal metadata: %v", err)
		}
		t.Setenv("CLAUDE_PROJECT_DIR", "")
		t.Setenv(antigravitySourceMetadataEnv, string(meta))
		code, _, errOut = invokeAntigravityHook(t, testHookMarkSourceRead, map[string]any{
			"conversationId": childConv,
			"workspacePaths": []string{root},
			"hookEventName":  agEventPostToolUse,
			"cwd":            root,
			"toolCall": map[string]any{
				"id":   "read-child",
				"name": testToolReadFile,
				"args": map[string]any{"Path": filepath.Join(root, filepath.FromSlash(childDoc))},
			},
		})
		if code != 0 {
			t.Fatalf("antigravity child read_file: code=%d stderr=%q", code, errOut)
		}

		parentLedger := readAgentDocLedger(t, root, parentConv, "")
		if !parentLedger[testSampleReadmeRel] || parentLedger[childDoc] {
			t.Errorf("antigravity parent ledger = %v, want only %q", parentLedger, testSampleReadmeRel)
		}
		childLedger := readAgentDocLedger(t, root, parentConv, childConv)
		if !childLedger[childDoc] || childLedger[testSampleReadmeRel] {
			t.Errorf("antigravity child ledger = %v, want only %q", childLedger, childDoc)
		}
	})
}
