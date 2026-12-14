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
	"strings"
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

// TestHookRecordsStandardsFullTextLedgerAndSpans verifies AC-4 across Claude
// Read, Antigravity read_file, Bash prints (root cwd and cwd inside
// standards/), and linked worktrees, while ensuring non-standard .txt files,
// XML drafts, license sidecars, declined/, and reference/ are never credited.
func TestHookRecordsStandardsFullTextLedgerAndSpans(t *testing.T) {
	const (
		rfcRel        = "standards/rfc/full/rfc7606.txt"
		hashRFCRel    = "standards/rfc/full/rfc8032.txt"
		draftRel      = "standards/rfc/drafts/draft-foo.txt"
		onieRel       = "standards/onie/full/onie-nos-interface.txt"
		nonStdTxtRel  = "ai/doc-coverage-baseline.txt"
		xmlDraftRel   = "standards/rfc/drafts/x.xml"
		copyingRel    = "standards/onie/full/x.COPYING"
		gplRel        = "standards/onie/full/x.GPL-2.0"
		declinedRel   = "standards/rfc/declined/texts/rfc1.txt"
		referenceRel  = "standards/reference/ietf/x.txt"
		sampleRFCTxt  = "1.  Introduction\n\n   Intro body.\n\n3.  Revision to Error Handling\n\n   Treat-as-withdraw.\n"
		sampleHashRFC = "## First, some preliminaries\n\n1.  Introduction\n\n# Base field Z_p\n   EdDSA overview.\n"
		sampleDraftTx = "1.  Overview\n\n   Draft intro.\n\n2.  Protocol Details\n\n   Strict mode details.\n"
		sampleOnieTxt = "Network Operating System Interface\n==================================\n\nInstaller requirements.\n"
	)

	root := t.TempDir()
	writeFixtureFile(t, root, rfcRel, sampleRFCTxt)
	writeFixtureFile(t, root, hashRFCRel, sampleHashRFC)
	writeFixtureFile(t, root, draftRel, sampleDraftTx)
	writeFixtureFile(t, root, onieRel, sampleOnieTxt)
	writeFixtureFile(t, root, nonStdTxtRel, "internal/plugins/legacy\n")
	writeFixtureFile(t, root, xmlDraftRel, "<rfc/>\n")
	writeFixtureFile(t, root, copyingRel, "GPL-2.0\n")
	writeFixtureFile(t, root, gplRel, "GPL-2.0\n")
	writeFixtureFile(t, root, declinedRel, "1.  Declined\n\n   Body.\n")
	writeFixtureFile(t, root, referenceRel, "1.  Reference\n\n   Body.\n")

	ignoredPaths := []string{nonStdTxtRel, xmlDraftRel, copyingRel, gplRel, declinedRel, referenceRel}

	sectionMarkerFor := func(t *testing.T, sessionRoot, key, sessionID, agentID string) string {
		t.Helper()
		fp, err := lepath.AgentFingerprint(sessionID, agentID)
		if err != nil {
			t.Fatalf("AgentFingerprint: %v", err)
		}
		return readrecord.SectionMarker(readrecord.SessionDir(sessionRoot), key, fp)
	}

	t.Run("claude-read-ledger-and-spans", func(t *testing.T) {
		const sessionID = "sess-std-claude"
		sendRead := func(rel, content string, start, total int) {
			t.Helper()
			abs := filepath.Join(root, filepath.FromSlash(rel))
			numLines := strings.Count(content, "\n") + 1
			code, _, errOut := runHook(t, root, testHookMarkSourceRead, map[string]any{
				"session_id":  sessionID,
				"tool_name":   toolRead,
				"tool_use_id": "read-" + rel,
				"tool_input":  map[string]any{toolInputFilePath: abs, "offset": float64(start), "limit": float64(numLines)},
				"tool_response": map[string]any{
					"type": "text",
					"file": map[string]any{
						"filePath":   abs,
						"content":    content,
						"startLine":  start,
						"numLines":   numLines,
						"totalLines": total,
					},
				},
			})
			if code != 0 {
				t.Fatalf("mark-source-read %s: code=%d stderr=%q", rel, code, errOut)
			}
		}

		// Whole plain-text reads of RFC, RFC containing column-0 `#` comments, and publisher full text.
		sendRead(rfcRel, sampleRFCTxt, 1, strings.Count(sampleRFCTxt, "\n")+1)
		sendRead(hashRFCRel, sampleHashRFC, 1, strings.Count(sampleHashRFC, "\n")+1)
		sendRead(onieRel, sampleOnieTxt, 1, strings.Count(sampleOnieTxt, "\n")+1)

		// Partial read covering only section 1 of draftRel (lines 1..5, through closing heading).
		draftLines := strings.Split(strings.TrimSuffix(sampleDraftTx, "\n"), "\n")
		sendRead(draftRel, strings.Join(draftLines[0:5], "\n"), 1, len(draftLines))

		// Ignored files must write neither ledger entries nor section markers.
		for _, ignored := range ignoredPaths {
			raw, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(ignored)))
			if err != nil {
				t.Fatalf("read ignored fixture %s: %v", ignored, err)
			}
			sendRead(ignored, string(raw), 1, strings.Count(string(raw), "\n")+1)
		}

		ledger := readAgentDocLedger(t, root, sessionID, "")
		for _, want := range []string{rfcRel, hashRFCRel, draftRel, onieRel} {
			if !ledger[want] {
				t.Errorf("claude ledger missing %q (got %v)", want, ledger)
			}
		}
		if len(ledger) != 4 {
			t.Errorf("claude ledger recorded unexpected entries: %v", ledger)
		}

		// Verify whole-file read of a .txt standard containing column-0 `#` lines
		// still records line spans via RecordTextRead (regression for RFC 8032 /
		// openconfig-gnmi-authentication.txt).
		hashMarker := sectionMarkerFor(t, root, hashRFCRel, sessionID, "")
		if read, err := readrecord.SectionRead(hashMarker, readrecord.WholeSection(sampleHashRFC)); err != nil || !read {
			t.Errorf("SectionRead(rfc8032 Whole) = (%v, %v), want (true, nil)", read, err)
		}
		hashSec1, okHash1 := readrecord.FindTextSection(readrecord.TextSections(sampleHashRFC), "1")
		if !okHash1 {
			t.Fatal("FindTextSection(rfc8032, 1) missed")
		}
		if read, err := readrecord.SectionRead(hashMarker, hashSec1); err != nil || !read {
			t.Errorf("SectionRead(rfc8032 sec 1) = (%v, %v), want (true, nil)", read, err)
		}

		// Verify section spans for rfcRel.
		rfcMarker := sectionMarkerFor(t, root, rfcRel, sessionID, "")
		sec3, ok := readrecord.FindTextSection(readrecord.TextSections(sampleRFCTxt), "3")
		if !ok {
			t.Fatal("FindTextSection(3) missed")
		}
		if read, err := readrecord.SectionRead(rfcMarker, sec3); err != nil || !read {
			t.Errorf("SectionRead(rfc7606 sec 3) = (%v, %v), want (true, nil)", read, err)
		}
		if read, err := readrecord.SectionRead(rfcMarker, readrecord.WholeSection(sampleRFCTxt)); err != nil || !read {
			t.Errorf("SectionRead(rfc7606 Whole) = (%v, %v), want (true, nil)", read, err)
		}

		// Verify partial spans for draftRel: section 1 read, section 2 unread.
		draftMarker := sectionMarkerFor(t, root, draftRel, sessionID, "")
		draftSecs := readrecord.TextSections(sampleDraftTx)
		draftSec1, _ := readrecord.FindTextSection(draftSecs, "1")
		draftSec2, _ := readrecord.FindTextSection(draftSecs, "2")
		if read, err := readrecord.SectionRead(draftMarker, draftSec1); err != nil || !read {
			t.Errorf("SectionRead(draft sec 1) = (%v, %v), want (true, nil)", read, err)
		}
		if read, err := readrecord.SectionRead(draftMarker, draftSec2); err != nil || read {
			t.Errorf("SectionRead(draft sec 2) = (%v, %v), want (false, nil)", read, err)
		}

		// Verify whole span for unnumbered publisher text.
		onieMarker := sectionMarkerFor(t, root, onieRel, sessionID, "")
		if read, err := readrecord.SectionRead(onieMarker, readrecord.WholeSection(sampleOnieTxt)); err != nil || !read {
			t.Errorf("SectionRead(onie Whole) = (%v, %v), want (true, nil)", read, err)
		}

		// Ignored files must have no section marker file at all.
		for _, ignored := range ignoredPaths {
			marker := sectionMarkerFor(t, root, ignored, sessionID, "")
			if _, err := os.Stat(marker); !os.IsNotExist(err) {
				t.Errorf("ignored file %q unexpectedly wrote section marker %s (err=%v)", ignored, marker, err)
			}
		}
	})

	t.Run("antigravity-read-file-ledger-and-spans", func(t *testing.T) {
		const convID = "conv-std-ag"
		readAll := append([]string{rfcRel, onieRel}, ignoredPaths...)
		for index, rel := range readAll {
			code, _, errOut := runAntigravityHook(t, testHookMarkSourceRead, map[string]any{
				"conversationId": convID,
				"workspacePaths": []string{root},
				"hookEventName":  agEventPostToolUse,
				"cwd":            root,
				"toolCall": map[string]any{
					"id":   "ag-std-" + string(rune('a'+index)),
					"name": testToolReadFile,
					"args": map[string]any{"Path": filepath.Join(root, filepath.FromSlash(rel))},
				},
			})
			if code != 0 {
				t.Fatalf("antigravity read_file %s: code=%d stderr=%q", rel, code, errOut)
			}
		}

		ledger := readAgentDocLedger(t, root, convID, "")
		if !ledger[rfcRel] || !ledger[onieRel] || len(ledger) != 2 {
			t.Errorf("antigravity ledger = %v, want only %q and %q", ledger, rfcRel, onieRel)
		}
		rfcMarker := sectionMarkerFor(t, root, rfcRel, convID, "")
		sec3, _ := readrecord.FindTextSection(readrecord.TextSections(sampleRFCTxt), "3")
		if read, err := readrecord.SectionRead(rfcMarker, sec3); err != nil || !read {
			t.Errorf("antigravity SectionRead(rfc7606 sec 3) = (%v, %v), want (true, nil)", read, err)
		}
		onieMarker := sectionMarkerFor(t, root, onieRel, convID, "")
		if read, err := readrecord.SectionRead(onieMarker, readrecord.WholeSection(sampleOnieTxt)); err != nil || !read {
			t.Errorf("antigravity SectionRead(onie Whole) = (%v, %v), want (true, nil)", read, err)
		}
	})

	t.Run("bash-doc-read-root-and-standards-cwd", func(t *testing.T) {
		cases := []struct {
			name    string
			cwd     string
			command string
			want    []string
		}{
			{name: "cat-rfc", cwd: root, command: "cat " + rfcRel, want: []string{rfcRel}},
			{name: "head-draft", cwd: root, command: "head -n 5 " + draftRel, want: []string{draftRel}},
			{name: "sed-onie", cwd: root, command: "sed -n '1,4p' " + onieRel, want: []string{onieRel}},
			{name: "cd-standards-cat", cwd: root, command: "cd standards && cat rfc/full/rfc7606.txt", want: []string{rfcRel}},
			{name: "cwd-inside-rfc-full", cwd: filepath.Join(root, "standards", "rfc", "full"), command: "cat rfc7606.txt", want: []string{rfcRel}},
			{name: "cwd-at-standards", cwd: filepath.Join(root, "standards"), command: "cat onie/full/onie-nos-interface.txt", want: []string{onieRel}},
			{name: "ignore-non-standard-txt", cwd: root, command: "cat " + nonStdTxtRel, want: nil},
			{name: "ignore-xml-draft", cwd: root, command: "cat " + xmlDraftRel, want: nil},
			{name: "ignore-copying", cwd: root, command: "cat " + copyingRel, want: nil},
			{name: "ignore-declined", cwd: root, command: "cat " + declinedRel, want: nil},
			{name: "ignore-reference", cwd: root, command: "cat " + referenceRel, want: nil},
			{name: "ignore-grep-rfc", cwd: root, command: "grep Revision " + rfcRel, want: nil},
		}
		for index, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				sessionID := "sess-std-bash-" + string(rune('a'+index))
				code, _, msg := runHook(t, root, "pretool-bash", map[string]any{
					"session_id": sessionID,
					"cwd":        tc.cwd,
					"tool_name":  toolBash,
					"tool_input": map[string]any{"command": tc.command},
				})
				if code != 0 {
					t.Fatalf("pretool-bash %q: code=%d msg=%q", tc.command, code, msg)
				}
				got := readAgentDocLedger(t, root, sessionID, "")
				if len(got) != len(tc.want) {
					t.Fatalf("%q ledger = %v, want %v", tc.command, got, tc.want)
				}
				for _, want := range tc.want {
					if !got[want] {
						t.Errorf("%q ledger missing %q (got %v)", tc.command, want, got)
					}
				}
			})
		}
	})

	t.Run("worktree-standards-read", func(t *testing.T) {
		const sessionID = "sess-std-wt"
		wtRoot := filepath.Join(root, ".claude", "worktrees", "wt-rfc")
		writeFixtureFile(t, wtRoot, "go.mod", "module github.com/ze-software/ze\n")
		writeFixtureFile(t, wtRoot, "feature-gates.txt", "ze_bgp internal/component/bgp\n")
		writeFixtureFile(t, wtRoot, ".git", "gitdir: ../../../.git/worktrees/wt-rfc\n")
		writeFixtureFile(t, wtRoot, rfcRel, sampleRFCTxt)

		wtAbs := filepath.Join(wtRoot, filepath.FromSlash(rfcRel))
		total := strings.Count(sampleRFCTxt, "\n") + 1
		code, _, errOut := runHook(t, root, testHookMarkSourceRead, map[string]any{
			"session_id":  sessionID,
			"tool_name":   toolRead,
			"tool_use_id": "read-wt-rfc",
			"tool_input":  map[string]any{toolInputFilePath: wtAbs},
			"tool_response": map[string]any{
				"type": "text",
				"file": map[string]any{
					"filePath":   wtAbs,
					"content":    sampleRFCTxt,
					"startLine":  1,
					"numLines":   total,
					"totalLines": total,
				},
			},
		})
		if code != 0 {
			t.Fatalf("worktree mark-source-read: code=%d stderr=%q", code, errOut)
		}

		wantKey := readrecord.CheckoutKey(".claude/worktrees/wt-rfc", rfcRel)
		ledger := readAgentDocLedger(t, root, sessionID, "")
		if !ledger[wantKey] {
			t.Errorf("worktree ledger missing %q (got %v)", wantKey, ledger)
		}
		if ledger[rfcRel] {
			t.Errorf("worktree read leaked into bare root key %q (got %v)", rfcRel, ledger)
		}
		wtMarker := sectionMarkerFor(t, root, wantKey, sessionID, "")
		sec3, _ := readrecord.FindTextSection(readrecord.TextSections(sampleRFCTxt), "3")
		if read, err := readrecord.SectionRead(wtMarker, sec3); err != nil || !read {
			t.Errorf("worktree SectionRead(sec 3) = (%v, %v), want (true, nil)", read, err)
		}
	})
}
