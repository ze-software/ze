// Related: docsread.go -- subsystem README and design-doc read gates
//
// VALIDATES: writeDocsCovered, writeDocsRead, and agentDocsRead enforce
// subsystem README.md and dedicated primary design doc reads on code edits,
// plan writes/edits (new_string only, skipping remove lines), and
// Claude/Antigravity subagent spawns (both spawner read and prompt citation),
// plus the edited file's // Design: reads on code edits (a plan lists them as
// advisory),
// switch globally from WARN (exit 1) to BLOCKED (exit 2) when
// ai/doc-coverage-baseline.txt empties, fail closed on missing session id, and
// emit zero ANSI escapes when NO_COLOR is set or stderr is non-TTY.
// PREVENTS: unread subsystem docs slipping past code, plan, or subagent gates,
// missing-coverage writes silently passing, false refusals on untouched plan
// sections or remove lines, and ANSI leakage under NO_COLOR.
package hookruntime

import (
	"path/filepath"
	"strings"
	"testing"

	docindex "github.com/ze-software/ze/internal/le/doc/index"
)

func seedCoveredSubsystemFixture(t *testing.T, root, subDir, primaryRel, extraAnchorRel string) (readmeRel string) {
	t.Helper()
	readmeRel = subDir + "/README.md"
	writeFixtureFile(t, root, styleGuidePath, "# Ze Go Style\n\nFollow the style guide.\n")
	writeFixtureFile(t, root, "ai/doors/system.md", "# System door\n\n<!-- door-base: pkg cmd internal -->\n\nSystem rules.\n")
	writeFixtureFile(t, root, "ai/doors/README.md", "# Doors\n")
	writeFixtureFile(t, root, primaryRel, "# Primary Design\n\nArchitecture overview with no Design decisions table.\n")
	if extraAnchorRel != "" {
		writeFixtureFile(t, root, extraAnchorRel, "<!-- source: "+subDir+"/ -->\n# Advisory Cross-Cutting Doc\n\nExtra context.\n")
	}
	writeFixtureFile(t, root, readmeRel,
		"# Subsystem (`"+subDir+"`)\n\nOwns "+subDir+" behavior.\n\n"+
			"## Primary design document (read first)\n\n- `"+primaryRel+"`\n\n"+
			"## What to read before editing\n\n| Document | Why |\n|---|---|\n| `"+primaryRel+"` | Core architecture |\n\n"+
			"## Packages here\n\n- `"+subDir+"` -- subsystem package\n")
	return readmeRel
}

func markDocsRead(t *testing.T, root, sessionID, agentID string, rels ...string) {
	t.Helper()
	for _, rel := range rels {
		payload := map[string]any{
			"session_id": sessionID,
			"tool_name":  toolRead,
			"tool_input": map[string]any{toolInputFilePath: filepath.Join(root, filepath.FromSlash(rel))},
		}
		if agentID != "" {
			payload["agent_id"] = agentID
		}
		code, _, errOut := runHook(t, root, testHookMarkSourceRead, payload)
		if code != 0 {
			t.Fatalf("mark-source-read %s: code=%d stderr=%q", rel, code, errOut)
		}
	}
}

func TestWriteDocsReadRequiresSubsystemReadmeAndPrimaryDoc(t *testing.T) {
	const (
		sessionID   = "sess-docsread-ac4"
		subAgentID  = "agent-sub-ac3"
		subDir      = "internal/component/sample"
		sampleRel   = subDir + "/sample.go"
		primaryRel  = "docs/architecture/component/sample.md"
		extraRel    = "docs/architecture/component/sample-extra.md"
		advisoryRel = "docs/architecture/component/sample-advisory.md"
	)
	root := t.TempDir()
	readmeRel := seedCoveredSubsystemFixture(t, root, subDir, primaryRel, advisoryRel)
	writeFixtureFile(t, root, extraRel, "# Extra Design\n\nNo Design decisions table here either.\n")
	writeFixtureFile(t, root, sampleRel,
		"// Design: "+primaryRel+" -- primary\n"+
			"// Design: "+extraRel+" -- extra\n\n"+
			"package sample\n\nfunc Value() int { return 1 }\n")

	markDocsRead(t, root, sessionID, "", styleGuidePath, "ai/doors/system.md")

	editPayload := func(sid, agent string) map[string]any {
		p := map[string]any{
			"tool_name": toolEdit,
			"tool_input": map[string]any{
				toolInputFilePath: filepath.Join(root, filepath.FromSlash(sampleRel)),
				"old_string":      "return 1",
				"new_string":      "return 2",
			},
		}
		if sid != "" {
			p["session_id"] = sid
		}
		if agent != "" {
			p["agent_id"] = agent
		}
		return p
	}

	// Unusable session id fails closed with exact fix line (matching TestStyleGateFailsClosedWithoutAnId).
	code, _, message := runHook(t, root, "pretool-writeedit", editPayload("../escape", ""))
	if code != 2 {
		t.Fatalf("unusable session id: code=%d, want 2 (message=%q)", code, message)
	}
	if !strings.Contains(message, docsSessionFixLine) {
		t.Errorf("unusable session id refusal lacks fix line %q: %s", docsSessionFixLine, message)
	}

	// Unread subsystem README, primary doc, and extra // Design: page block and list advisory page.
	code, _, message = runHook(t, root, "pretool-writeedit", editPayload(sessionID, ""))
	if code != 2 {
		t.Fatalf("unread subsystem docs: code=%d, want 2 (message=%q)", code, message)
	}
	for _, want := range []string{"BLOCKED:", readmeRel, primaryRel, extraRel, advisoryRel, docsRuleRef} {
		if !strings.Contains(message, want) {
			t.Errorf("unread refusal missing %q:\n%s", want, message)
		}
	}

	// Reading only README leaves primary and extra owed.
	markDocsRead(t, root, sessionID, "", readmeRel)
	code, _, message = runHook(t, root, "pretool-writeedit", editPayload(sessionID, ""))
	if code != 2 {
		t.Fatalf("after reading README only: code=%d, want 2 (message=%q)", code, message)
	}
	if strings.Contains(message, "- "+readmeRel) {
		t.Errorf("refusal still lists already-read %s:\n%s", readmeRel, message)
	}
	for _, want := range []string{primaryRel, extraRel} {
		if !strings.Contains(message, want) {
			t.Errorf("refusal missing remaining unread %q:\n%s", want, message)
		}
	}

	// Reading primary + extra clears the edit even without reading advisoryRel or any Design decisions section.
	markDocsRead(t, root, sessionID, "", primaryRel, extraRel)
	code, _, message = runHook(t, root, "pretool-writeedit", editPayload(sessionID, ""))
	if code != 0 {
		t.Fatalf("after reading required docs: code=%d, want 0 (message=%q)", code, message)
	}

	// Subagent still owes its own reads (AC-3).
	markDocsRead(t, root, sessionID, subAgentID, styleGuidePath, "ai/doors/system.md")
	code, _, message = runHook(t, root, "pretool-writeedit", editPayload(sessionID, subAgentID))
	if code != 2 {
		t.Fatalf("subagent before own reads: code=%d, want 2 (message=%q)", code, message)
	}
	for _, want := range []string{readmeRel, primaryRel, extraRel} {
		if !strings.Contains(message, want) {
			t.Errorf("subagent refusal missing %q:\n%s", want, message)
		}
	}
	markDocsRead(t, root, sessionID, subAgentID, readmeRel, primaryRel, extraRel)
	code, _, message = runHook(t, root, "pretool-writeedit", editPayload(sessionID, subAgentID))
	if code != 0 {
		t.Fatalf("subagent after own reads: code=%d, want 0 (message=%q)", code, message)
	}
}

func TestWriteDocsReadWarnsThenBlocksOnEmptyBaseline(t *testing.T) {
	const (
		sessionID  = "sess-docsread-switch"
		convID     = "conv-docsread-switch"
		subDir     = "internal/component/sample"
		sampleRel  = subDir + "/sample.go"
		primaryRel = "docs/architecture/component/sample.md"
	)
	root := t.TempDir()
	readmeRel := seedCoveredSubsystemFixture(t, root, subDir, primaryRel, "")
	writeFixtureFile(t, root, sampleRel, "// Design: "+primaryRel+" -- sample\n\npackage sample\n\nfunc Value() int { return 1 }\n")
	writeFixtureFile(t, root, docindex.CoverageBaselineRel, "# shrink-only baseline\ninternal/plugins/legacy\n")

	markDocsRead(t, root, sessionID, "", styleGuidePath, "ai/doors/system.md")

	editPayload := map[string]any{
		"session_id": sessionID,
		"tool_name":  toolEdit,
		"tool_input": map[string]any{
			toolInputFilePath: filepath.Join(root, filepath.FromSlash(sampleRel)),
			"old_string":      "return 1",
			"new_string":      "return 2",
		},
	}

	// Non-empty baseline: WARN (exit 1) with switch note.
	code, _, message := runHook(t, root, "pretool-writeedit", editPayload)
	if code != 1 {
		t.Fatalf("with non-empty baseline: code=%d, want 1 (message=%q)", code, message)
	}
	for _, want := range []string{"WARN:", readmeRel, primaryRel, docsBaselineSwitchNote} {
		if !strings.Contains(message, want) {
			t.Errorf("warn verdict missing %q:\n%s", want, message)
		}
	}

	// Unusable session id under non-empty baseline warns rather than blocking.
	noSessionInput := map[string]any{
		toolInputFilePath: filepath.Join(root, filepath.FromSlash(sampleRel)),
		"old_string":      "return 1",
		"new_string":      "return 2",
	}
	ctx, ok := newContext(Payload{SessionID: "../escape", ToolName: toolEdit, ToolInput: noSessionInput}, root)
	if !ok {
		t.Fatal("newContext failed")
	}
	warnMissing := writeDocsRead(ctx)
	if warnMissing == nil || warnMissing.code != 1 || !strings.Contains(warnMissing.message, "WARN:") || !strings.Contains(warnMissing.message, docsSessionFixLine) {
		t.Fatalf("missing session id under non-empty baseline = %+v, want WARN exit 1", warnMissing)
	}

	// Antigravity allows with non-empty baseline (warning only).
	for idx, doc := range []string{styleGuidePath, "ai/doors/system.md"} {
		code, _, _ := runAntigravityHook(t, testHookMarkSourceRead, map[string]any{
			"conversationId": convID,
			"workspacePaths": []string{root},
			"hookEventName":  agEventPostToolUse,
			"cwd":            root,
			"toolCall": map[string]any{
				"id":   "ag-read-" + string(rune('a'+idx)),
				"name": testToolReadFile,
				"args": map[string]any{"Path": filepath.Join(root, filepath.FromSlash(doc))},
			},
		})
		if code != 0 {
			t.Fatalf("antigravity read %s: code=%d", doc, code)
		}
	}
	agPayload := map[string]any{
		"conversationId": convID,
		"workspacePaths": []string{root},
		"hookEventName":  agEventPreToolUse,
		"cwd":            root,
		"toolCall": map[string]any{
			"id":   "ag-edit-1",
			"name": "edit_file",
			"args": map[string]any{
				"Path":        filepath.Join(root, filepath.FromSlash(sampleRel)),
				"Target":      "return 1",
				"Replacement": "return 2",
			},
		},
	}
	_, stdout, stderr := runAntigravityHook(t, "pretool-writeedit", agPayload)
	if decision := decodeDecision(t, stdout); decision.Decision != agDecisionAllow {
		t.Fatalf("antigravity with non-empty baseline: decision=%q reason=%q, want allow", decision.Decision, decision.Reason)
	}
	for _, want := range []string{"WARN:", readmeRel, primaryRel} {
		if !strings.Contains(stderr, want) {
			t.Errorf("antigravity warn stderr missing %q:\n%s", want, stderr)
		}
	}

	// Empty baseline (comments only): automatically switches to BLOCKED (exit 2) / deny with no code change.
	writeFixtureFile(t, root, docindex.CoverageBaselineRel, "# empty baseline\n\n")
	code, _, message = runHook(t, root, "pretool-writeedit", editPayload)
	if code != 2 {
		t.Fatalf("with empty baseline: code=%d, want 2 (message=%q)", code, message)
	}
	if !strings.Contains(message, "BLOCKED:") {
		t.Errorf("empty baseline verdict missing BLOCKED::\n%s", message)
	}
	if strings.Contains(message, docsBaselineSwitchNote) {
		t.Errorf("blocking verdict should not print warning switch note:\n%s", message)
	}

	_, stdout, _ = runAntigravityHook(t, "pretool-writeedit", agPayload)
	decision := decodeDecision(t, stdout)
	if decision.Decision != agDecisionDeny {
		t.Fatalf("antigravity with empty baseline: decision=%q, want deny (stdout=%q)", decision.Decision, stdout)
	}
	for _, want := range []string{readmeRel, primaryRel} {
		if !strings.Contains(decision.Reason, want) {
			t.Errorf("antigravity deny reason missing %q: %s", want, decision.Reason)
		}
	}
}

func TestWriteDocsCoveredNamesProposedReadmeAndDesignDoc(t *testing.T) {
	const sessionID = "sess-docscovered-ac7"
	root := t.TempDir()
	writeFixtureFile(t, root, styleGuidePath, "# Ze Go Style\n")
	writeFixtureFile(t, root, "ai/doors/system.md", "# System door\n\n<!-- door-base: pkg cmd internal -->\n")
	writeFixtureFile(t, root, "ai/doors/README.md", "# Doors\n")
	markDocsRead(t, root, sessionID, "", styleGuidePath, "ai/doors/system.md")

	t.Run("missing-subsystem-readme", func(t *testing.T) {
		const targetRel = "internal/component/fresh/fresh.go"
		code, _, message := runHook(t, root, "pretool-writeedit", map[string]any{
			"session_id": sessionID,
			"tool_name":  toolWrite,
			"tool_input": map[string]any{
				toolInputFilePath: filepath.Join(root, filepath.FromSlash(targetRel)),
				"content":         "package fresh\n\nfunc Value() int { return 1 }\n",
			},
		})
		if code != 2 {
			t.Fatalf("uncovered write: code=%d, want 2 (message=%q)", code, message)
		}
		for _, want := range []string{
			"BLOCKED:",
			"internal/component/fresh/README.md",
			"docs/architecture/component/fresh.md",
			"./le doc coverage path " + targetRel,
		} {
			if !strings.Contains(message, want) {
				t.Errorf("uncovered refusal missing %q:\n%s", want, message)
			}
		}
	})

	t.Run("ancestor-anchor-does-not-cover", func(t *testing.T) {
		writeFixtureFile(t, root, "docs/architecture/ancestor.md", "<!-- source: internal/component/ -->\n# Ancestor\n")
		const targetRel = "internal/component/fresh/sub/helper.go"
		writeFixtureFile(t, root, targetRel, "package sub\n\nfunc Helper() int { return 1 }\n")
		code, _, message := runHook(t, root, "pretool-writeedit", map[string]any{
			"session_id": sessionID,
			"tool_name":  toolEdit,
			"tool_input": map[string]any{
				toolInputFilePath: filepath.Join(root, filepath.FromSlash(targetRel)),
				"old_string":      "return 1",
				"new_string":      "return 2",
			},
		})
		if code != 2 {
			t.Fatalf("ancestor-anchor-only file: code=%d, want 2 (message=%q)", code, message)
		}
		if !strings.Contains(message, "internal/component/fresh/README.md") {
			t.Errorf("ancestor-anchor refusal missing proposed README.md:\n%s", message)
		}
	})

	t.Run("generated-go-exempt", func(t *testing.T) {
		const genRel = "internal/component/fresh/types_gen.go"
		code, _, message := runHook(t, root, "pretool-writeedit", map[string]any{
			"session_id": sessionID,
			"tool_name":  toolWrite,
			"tool_input": map[string]any{
				toolInputFilePath: filepath.Join(root, filepath.FromSlash(genRel)),
				"content":         "// Code generated by tool. DO NOT EDIT.\n\npackage fresh\n",
			},
		})
		if code != 0 {
			t.Fatalf("generated Go write refused: code=%d (message=%q)", code, message)
		}
	})

	t.Run("new-go-without-design-header-in-covered-subsystem-refused", func(t *testing.T) {
		const (
			subDir     = "internal/component/covered"
			primaryRel = "docs/architecture/component/covered.md"
			siblingRel = subDir + "/existing.go"
			newSameDir = subDir + "/brand_new.go"
			newSubDir  = subDir + "/sub/brand_new.go"
		)
		subRoot := t.TempDir()
		readmeRel := seedCoveredSubsystemFixture(t, subRoot, subDir, primaryRel, "")
		writeFixtureFile(t, subRoot, siblingRel, "// Design: "+primaryRel+" -- sibling\n\npackage covered\n")
		markDocsRead(t, subRoot, sessionID, "", styleGuidePath, "ai/doors/system.md", readmeRel, primaryRel)

		// New file in same directory without // Design: must NOT inherit sibling's // Design:.
		code, _, message := runHook(t, subRoot, "pretool-writeedit", map[string]any{
			"session_id": sessionID,
			"tool_name":  toolWrite,
			"tool_input": map[string]any{
				toolInputFilePath: filepath.Join(subRoot, filepath.FromSlash(newSameDir)),
				"content":         "package covered\n\nfunc Fresh() int { return 1 }\n",
			},
		})
		if code != 2 {
			t.Fatalf("new Go file without // Design: in covered dir: code=%d, want 2 (message=%q)", code, message)
		}
		if !strings.Contains(message, "has no covering design document under docs/architecture/") {
			t.Errorf("new Go file refusal missing uncovered message:\n%s", message)
		}

		// New file in a new subdirectory under a parent with an own-dir anchor must NOT inherit parent's anchor.
		anchorRoot := t.TempDir()
		anchorReadme := seedCoveredSubsystemFixture(t, anchorRoot, subDir, primaryRel, "docs/architecture/component/covered-anchor.md")
		writeFixtureFile(t, anchorRoot, siblingRel, "// Design: "+primaryRel+" -- sibling\n\npackage covered\n")
		markDocsRead(t, anchorRoot, sessionID, "", styleGuidePath, "ai/doors/system.md", anchorReadme, primaryRel)

		code, _, message = runHook(t, anchorRoot, "pretool-writeedit", map[string]any{
			"session_id": sessionID,
			"tool_name":  toolWrite,
			"tool_input": map[string]any{
				toolInputFilePath: filepath.Join(anchorRoot, filepath.FromSlash(newSubDir)),
				"content":         "package sub\n\nfunc Nested() int { return 1 }\n",
			},
		})
		if code != 2 {
			t.Fatalf("new Go file without // Design: in new subdir: code=%d, want 2 (message=%q)", code, message)
		}
		if !strings.Contains(message, "has no covering design document under docs/architecture/") {
			t.Errorf("new subdir Go file refusal missing uncovered message:\n%s", message)
		}

		// Adding // Design: allows the write once required docs are read.
		code, _, message = runHook(t, subRoot, "pretool-writeedit", map[string]any{
			"session_id": sessionID,
			"tool_name":  toolWrite,
			"tool_input": map[string]any{
				toolInputFilePath: filepath.Join(subRoot, filepath.FromSlash(newSameDir)),
				"content":         "// Design: " + primaryRel + " -- new file\n\npackage covered\n\nfunc Fresh() int { return 1 }\n",
			},
		})
		if code != 0 {
			t.Fatalf("new Go file with // Design:: code=%d, want 0 (message=%q)", code, message)
		}
	})

	t.Run("removing-design-header-from-existing-go-refused", func(t *testing.T) {
		const (
			subDir     = "internal/component/covered"
			primaryRel = "docs/architecture/component/covered.md"
			sampleRel  = subDir + "/sample.go"
		)
		subRoot := t.TempDir()
		readmeRel := seedCoveredSubsystemFixture(t, subRoot, subDir, primaryRel, "")
		writeFixtureFile(t, subRoot, sampleRel, "// Design: "+primaryRel+" -- sample\n\npackage covered\n\nfunc Value() int { return 1 }\n")
		markDocsRead(t, subRoot, sessionID, "", styleGuidePath, "ai/doors/system.md", readmeRel, primaryRel)

		// Edit removing // Design: is refused by writeDocsCovered.
		code, _, message := runHook(t, subRoot, "pretool-writeedit", map[string]any{
			"session_id": sessionID,
			"tool_name":  toolEdit,
			"tool_input": map[string]any{
				toolInputFilePath: filepath.Join(subRoot, filepath.FromSlash(sampleRel)),
				"old_string":      "// Design: " + primaryRel + " -- sample\n\n",
				"new_string":      "",
			},
		})
		if code != 2 {
			t.Fatalf("Edit removing // Design:: code=%d, want 2 (message=%q)", code, message)
		}
		if !strings.Contains(message, "has no covering design document under docs/architecture/") {
			t.Errorf("Edit removing // Design: refusal missing uncovered message:\n%s", message)
		}

		// Write overwriting file without // Design: is also refused by writeDocsCovered.
		code, _, message = runHook(t, subRoot, "pretool-writeedit", map[string]any{
			"session_id": sessionID,
			"tool_name":  toolWrite,
			"tool_input": map[string]any{
				toolInputFilePath: filepath.Join(subRoot, filepath.FromSlash(sampleRel)),
				"content":         "package covered\n\nfunc Value() int { return 2 }\n",
			},
		})
		if code != 2 {
			t.Fatalf("Write removing // Design:: code=%d, want 2 (message=%q)", code, message)
		}
		if !strings.Contains(message, "has no covering design document under docs/architecture/") {
			t.Errorf("Write removing // Design: refusal missing uncovered message:\n%s", message)
		}
	})

	t.Run("templ-without-design-header-preserves-anchor-and-package-fallback", func(t *testing.T) {
		const (
			subDir     = "internal/component/webtmpl"
			primaryRel = "docs/architecture/component/webtmpl.md"
			anchorRel  = "docs/architecture/component/webtmpl-ui.md"
			pkgDocRel  = "docs/architecture/component/webtmpl-pkg.md"
			anchorTmpl = subDir + "/view.templ"
			nestedTmpl = subDir + "/sub/page.templ"
			handlerGo  = subDir + "/handler.go"
		)
		tmplRoot := t.TempDir()
		readmeRel := seedCoveredSubsystemFixture(t, tmplRoot, subDir, primaryRel, anchorRel)
		writeFixtureFile(t, tmplRoot, pkgDocRel, "# Package Webtmpl\n\nPackage design.\n")
		writeFixtureFile(t, tmplRoot, handlerGo, "// Design: "+pkgDocRel+" -- handler\n\npackage webtmpl\n")
		writeFixtureFile(t, tmplRoot, anchorTmpl, "package webtmpl\n\ntempl View() { <div>ok</div> }\n")
		writeFixtureFile(t, tmplRoot, nestedTmpl, "package sub\n\ntempl Page() { <div>sub</div> }\n")
		markDocsRead(t, tmplRoot, sessionID, "", styleGuidePath, "ai/doors/system.md", readmeRel, primaryRel)

		// Own-dir anchored .templ without // Design: stays covered in writeDocsCovered
		// and requires reading that anchor page in writeDocsRead.
		anchorEdit := map[string]any{
			"session_id": sessionID,
			"tool_name":  toolEdit,
			"tool_input": map[string]any{
				toolInputFilePath: filepath.Join(tmplRoot, filepath.FromSlash(anchorTmpl)),
				"old_string":      "<div>ok</div>",
				"new_string":      "<div>updated</div>",
			},
		}
		code, _, message := runHook(t, tmplRoot, "pretool-writeedit", anchorEdit)
		if code != 2 {
			t.Fatalf("anchored .templ before reading anchor: code=%d, want 2 (message=%q)", code, message)
		}
		if strings.Contains(message, "has no covering design document") {
			t.Errorf("anchored .templ falsely failed writeDocsCovered:\n%s", message)
		}
		if !strings.Contains(message, anchorRel) {
			t.Errorf("anchored .templ refusal missing anchor page %q:\n%s", anchorRel, message)
		}
		markDocsRead(t, tmplRoot, sessionID, "", anchorRel)
		code, _, message = runHook(t, tmplRoot, "pretool-writeedit", anchorEdit)
		if code != 0 {
			t.Fatalf("anchored .templ after reading anchor: code=%d, want 0 (message=%q)", code, message)
		}

		// Nested .templ with no own-dir anchor inherits nearest enclosing package // Design:.
		nestedEdit := map[string]any{
			"session_id": sessionID,
			"tool_name":  toolEdit,
			"tool_input": map[string]any{
				toolInputFilePath: filepath.Join(tmplRoot, filepath.FromSlash(nestedTmpl)),
				"old_string":      "<div>sub</div>",
				"new_string":      "<div>sub2</div>",
			},
		}
		code, _, message = runHook(t, tmplRoot, "pretool-writeedit", nestedEdit)
		if code != 2 {
			t.Fatalf("nested .templ before reading pkg doc: code=%d, want 2 (message=%q)", code, message)
		}
		if strings.Contains(message, "has no covering design document") {
			t.Errorf("nested .templ falsely failed writeDocsCovered:\n%s", message)
		}
		if !strings.Contains(message, pkgDocRel) {
			t.Errorf("nested .templ refusal missing enclosing pkg doc %q:\n%s", pkgDocRel, message)
		}
		markDocsRead(t, tmplRoot, sessionID, "", pkgDocRel)
		code, _, message = runHook(t, tmplRoot, "pretool-writeedit", nestedEdit)
		if code != 0 {
			t.Fatalf("nested .templ after reading pkg doc: code=%d, want 0 (message=%q)", code, message)
		}
	})

	t.Run("nominal-ai-design-header-under-internal-le-stays-covered", func(t *testing.T) {
		const (
			helperRel  = "internal/le/nominal/helper.go"
			patternRel = "ai/patterns/registration.md"
		)
		nomRoot := t.TempDir()
		writeFixtureFile(t, nomRoot, styleGuidePath, "# Ze Go Style\n")
		writeFixtureFile(t, nomRoot, "ai/doors/system.md", "# System door\n\n<!-- door-base: pkg cmd internal -->\n")
		writeFixtureFile(t, nomRoot, "ai/doors/README.md", "# Doors\n")
		writeFixtureFile(t, nomRoot, patternRel, "# Registration Pattern\n\nNo Design decisions section.\n")
		// internal/le is the required subsystem directory enclosing
		// internal/le/nominal (FindSubsystemReadme stops there), so its
		// README.md and primary design doc are what cover the helper.
		const nomPrimaryRel = "docs/architecture/le-tooling.md"
		writeFixtureFile(t, nomRoot, nomPrimaryRel, "# Development Tooling (le)\n\nPrimary design doc.\n")
		writeFixtureFile(t, nomRoot, "internal/le/README.md",
			"# le (`internal/le`)\n\nOwns development tooling.\n\n"+
				"## Primary design document (read first)\n\n- `"+nomPrimaryRel+"`\n\n"+
				"## What to read before editing\n\n| Document | Why |\n|---|---|\n| `"+nomPrimaryRel+"` | Tooling design |\n\n"+
				"## Packages here\n\n- `internal/le/nominal` -- nominal package\n") // <!-- doc-links: ignore (synthetic path of this test fixture, which exists only in its temporary checkout) -->
		writeFixtureFile(t, nomRoot, helperRel, "// Design: "+patternRel+" -- nominal\n\npackage nominal\n\nfunc Value() int { return 1 }\n")
		markDocsRead(t, nomRoot, sessionID, "", styleGuidePath, "ai/doors/system.md", patternRel, "internal/le/README.md", nomPrimaryRel)

		editInput := map[string]any{
			toolInputFilePath: filepath.Join(nomRoot, filepath.FromSlash(helperRel)),
			"old_string":      "return 1",
			"new_string":      "return 2",
		}
		code, msg, found := Probe("writeDocsCovered", Payload{
			SessionID: sessionID,
			ToolName:  toolEdit,
			ToolInput: editInput,
		}, nomRoot)
		if !found {
			t.Fatal("writeDocsCovered check not registered")
		}
		if code != 0 {
			t.Fatalf("nominal ai/ // Design: under internal/le refused by writeDocsCovered: code=%d msg=%q", code, msg)
		}

		code, _, message := runHook(t, nomRoot, "pretool-writeedit", map[string]any{
			"session_id": sessionID,
			"tool_name":  toolEdit,
			"tool_input": editInput,
		})
		if code != 0 {
			t.Fatalf("nominal ai/ // Design: pretool-writeedit: code=%d, want 0 (message=%q)", code, message)
		}
	})
}

func TestWriteDocsReadJudgesPlanPathsAndNewStringOnly(t *testing.T) {
	const (
		sessionID    = "sess-docsread-plan"
		alphaDir     = "internal/component/alpha"
		betaDir      = "internal/component/beta"
		alphaFile    = alphaDir + "/alpha.go"
		betaFile     = betaDir + "/beta.go"
		betaNewFile  = betaDir + "/new_handler.go"
		alphaPrimary = "docs/architecture/component/alpha.md"
		betaPrimary  = "docs/architecture/component/beta.md"
		planRel      = "plan/proposals/plan-multi.md"
	)
	root := t.TempDir()
	alphaReadme := seedCoveredSubsystemFixture(t, root, alphaDir, alphaPrimary, "")
	betaReadme := seedCoveredSubsystemFixture(t, root, betaDir, betaPrimary, "")
	writeFixtureFile(t, root, alphaFile, "// Design: "+alphaPrimary+" -- alpha\n\npackage alpha\n")
	writeFixtureFile(t, root, betaFile, "// Design: "+betaPrimary+" -- beta\n\npackage beta\n")

	planAbs := filepath.Join(root, filepath.FromSlash(planRel))

	// Write naming an existing file and a not-yet-existing file under beta produces one grouped verdict.
	writeBody := "# Multi Plan\n\nUpdate `" + alphaFile + "` and add `" + betaNewFile + "`.\n"
	code, _, message := runHook(t, root, "pretool-writeedit", map[string]any{
		"session_id": sessionID,
		"tool_name":  toolWrite,
		"tool_input": map[string]any{
			toolInputFilePath: planAbs,
			"content":         writeBody,
		},
	})
	if code != 2 {
		t.Fatalf("plan Write with unread paths: code=%d, want 2 (message=%q)", code, message)
	}
	for _, want := range []string{alphaFile, alphaReadme, alphaPrimary, betaNewFile, betaReadme, betaPrimary} {
		if !strings.Contains(message, want) {
			t.Errorf("plan Write refusal missing %q:\n%s", want, message)
		}
	}

	// Remove lines and strikethrough paths are skipped.
	removeBody := "# Cleanup Plan\n\n- remove `" + alphaFile + "`\n" +
		"./le commit create msg remove `" + betaFile + "`\n" +
		"Deprecated ~~" + alphaFile + "~~\n"
	code, _, message = runHook(t, root, "pretool-writeedit", map[string]any{
		"session_id": sessionID,
		"tool_name":  toolWrite,
		"tool_input": map[string]any{
			toolInputFilePath: planAbs,
			"content":         removeBody,
		},
	})
	if code != 0 {
		t.Fatalf("plan Write with remove lines only: code=%d, want 0 (message=%q)", code, message)
	}

	// Plain English sentences containing "remove" are NOT skipped and still owe doc reads.
	for _, sentence := range []string{
		"Remove duplicate checks in " + alphaFile,
		"- Remove duplicate checks in " + alphaFile,
		"Refactor to remove fallback in " + alphaFile,
	} {
		code, _, message = runHook(t, root, "pretool-writeedit", map[string]any{
			"session_id": sessionID,
			"tool_name":  toolWrite,
			"tool_input": map[string]any{
				toolInputFilePath: planAbs,
				"content":         "# Cleanup Plan\n\n" + sentence + "\n",
			},
		})
		if code != 2 {
			t.Fatalf("plan Write with English %q: code=%d, want 2 (message=%q)", sentence, code, message)
		}
		if !strings.Contains(message, alphaReadme) {
			t.Errorf("plan Write with English %q missing %q:\n%s", sentence, alphaReadme, message)
		}
	}

	// Edit judges new_string ONLY: untouched alphaFile in file and old_string stays unjudged.
	writeFixtureFile(t, root, planRel, "# Plan\n\nExisting reference: `"+alphaFile+"`.\n\nOld text naming `"+alphaFile+"`.\n")
	code, _, message = runHook(t, root, "pretool-writeedit", map[string]any{
		"session_id": sessionID,
		"tool_name":  toolEdit,
		"tool_input": map[string]any{
			toolInputFilePath: planAbs,
			"old_string":      "Old text naming `" + alphaFile + "`.",
			"new_string":      "Updated plain prose with no repository paths.",
		},
	})
	if code != 0 {
		t.Fatalf("plan Edit with no paths in new_string: code=%d, want 0 (message=%q)", code, message)
	}

	// Edit introducing betaFile in new_string judges beta ONLY, not untouched alpha.
	code, _, message = runHook(t, root, "pretool-writeedit", map[string]any{
		"session_id": sessionID,
		"tool_name":  toolEdit,
		"tool_input": map[string]any{
			toolInputFilePath: planAbs,
			"old_string":      "Old text naming `" + alphaFile + "`.",
			"new_string":      "Introduce change in `" + betaFile + "`.",
		},
	})
	if code != 2 {
		t.Fatalf("plan Edit introducing beta: code=%d, want 2 (message=%q)", code, message)
	}
	for _, want := range []string{betaFile, betaReadme, betaPrimary} {
		if !strings.Contains(message, want) {
			t.Errorf("plan Edit refusal missing %q:\n%s", want, message)
		}
	}
	if strings.Contains(message, alphaReadme) {
		t.Errorf("plan Edit refusal unexpectedly judged untouched alpha:\n%s", message)
	}

	// After reading all required pages, the multi-path plan Write passes cleanly.
	markDocsRead(t, root, sessionID, "", alphaReadme, alphaPrimary, betaReadme, betaPrimary)
	code, _, message = runHook(t, root, "pretool-writeedit", map[string]any{
		"session_id": sessionID,
		"tool_name":  toolWrite,
		"tool_input": map[string]any{
			toolInputFilePath: planAbs,
			"content":         writeBody,
		},
	})
	if code != 0 {
		t.Fatalf("plan Write after reads: code=%d, want 0 (message=%q)", code, message)
	}
}

// TestWriteDocsReadJudgesSpecDeclaredPathsOnly verifies that writeDocsRead
// limits spec files under plan/ to declared change paths.
//
// VALIDATES: a code path named only under ## Current Behavior or prose in a
// spec-*.md file owes nothing in writeDocsRead, while a subsystem directory
// under ## Subsystems changed or a file under ## Files to Modify owes its
// subsystem README.md and primary design doc (refused while either is unread,
// allowed once both are), including on Edit against an existing spec. The
// // Design: pages the named files declare are listed as advisory and never
// owed by the spec edit, while a code edit of the same file still owes them.
// PREVENTS: writeDocsRead scanning spec Current Behavior or prose, and a spec
// that names a package becoming uneditable because it owes every page the
// package's files declare, contradicting ai/META-DECISIONS.md ("A design is
// never written without the constraints it must keep") and
// TestSpecDoorGateOwesOnlyTheDerivedPages.
func TestWriteDocsReadJudgesSpecDeclaredPathsOnly(t *testing.T) {
	const (
		sessionID     = "sess-docsread-spec"
		editSessionID = "sess-docsread-spec-edit"
		alphaDir      = "internal/component/alpha"
		betaDir       = "internal/component/beta"
		alphaFile     = alphaDir + "/alpha.go"
		betaFile      = betaDir + "/beta.go"
		alphaPrimary  = "docs/architecture/component/alpha.md"
		alphaExtra    = "docs/architecture/component/alpha-extra.md"
		betaPrimary   = "docs/architecture/component/beta.md"
		betaExtra     = "docs/architecture/component/beta-extra.md"
		specRel       = "plan/post-release/engineering/spec-docsread-scope.md"
	)
	root := t.TempDir()
	alphaReadme := seedCoveredSubsystemFixture(t, root, alphaDir, alphaPrimary, "")
	betaReadme := seedCoveredSubsystemFixture(t, root, betaDir, betaPrimary, "")
	writeFixtureFile(t, root, alphaExtra, "# Alpha Extra\n\nExtra design notes.\n")
	writeFixtureFile(t, root, betaExtra, "# Beta Extra\n\nExtra design notes.\n")
	writeFixtureFile(t, root, alphaFile,
		"// Design: "+alphaPrimary+" -- alpha\n"+
			"// Design: "+alphaExtra+" -- alpha extra\n\n"+
			"package alpha\n")
	writeFixtureFile(t, root, betaFile,
		"// Design: "+betaPrimary+" -- beta\n"+
			"// Design: "+betaExtra+" -- beta extra\n\n"+
			"package beta\n")

	specAbs := filepath.Join(root, filepath.FromSlash(specRel))
	probeSpec := func(sid, tool string, input map[string]any) (int, string) {
		t.Helper()
		code, message, found := Probe("writeDocsRead", Payload{
			SessionID: sid,
			ToolName:  tool,
			ToolInput: input,
		}, root)
		if !found {
			t.Fatal("writeDocsRead check not registered")
		}
		return code, message
	}

	// Paths cited only under Current Behavior or prose owe nothing in writeDocsRead.
	currentOnly := "# Spec: scope\n\n## Task\n\nCompare `" + betaFile + "` behavior.\n\n" +
		"## Current Behavior\n\n- `" + alphaFile + "` - read only\n"
	code, message := probeSpec(sessionID, toolWrite, map[string]any{
		toolInputFilePath: specAbs,
		"content":         currentOnly,
	})
	if code != 0 {
		t.Fatalf("spec naming paths only in Current Behavior/prose: code=%d, want 0 (message=%q)", code, message)
	}

	// Subsystems changed owes beta's README and primary design doc, not Current Behavior's alpha.
	// beta's declared // Design: page is listed as advisory, never as owed.
	subsystemsSpec := "# Spec: scope\n\n## Current Behavior\n\n- `" + alphaFile + "` - read only\n\n" +
		"## Subsystems changed\n\n- `" + betaDir + "` - change beta\n"
	subsystemsWrite := map[string]any{
		toolInputFilePath: specAbs,
		"content":         subsystemsSpec,
	}
	code, message = probeSpec(sessionID, toolWrite, subsystemsWrite)
	if code != 2 {
		t.Fatalf("spec with unread Subsystems changed: code=%d, want 2 (message=%q)", code, message)
	}
	owed := requireOwedThenAdvisory(t, "Subsystems changed refusal", message, betaExtra)
	for _, want := range []string{betaDir, betaReadme, betaPrimary} {
		if !strings.Contains(owed, want) {
			t.Errorf("Subsystems changed refusal does not owe %q:\n%s", want, message)
		}
	}
	for _, unwanted := range []string{alphaReadme, alphaPrimary, alphaExtra} {
		if strings.Contains(message, unwanted) {
			t.Errorf("Subsystems changed refusal unexpectedly owed Current Behavior doc %q:\n%s", unwanted, message)
		}
	}

	// Either entry page left unread still refuses the spec, naming the one missing.
	markDocsRead(t, root, "sess-docsread-spec-readme-only", "", betaReadme)
	code, message = probeSpec("sess-docsread-spec-readme-only", toolWrite, subsystemsWrite)
	if code != 2 {
		t.Fatalf("spec with unread primary design doc: code=%d, want 2 (message=%q)", code, message)
	}
	if !strings.Contains(requireOwedThenAdvisory(t, "primary-unread refusal", message, betaExtra), betaPrimary) {
		t.Errorf("primary-unread refusal does not owe %q:\n%s", betaPrimary, message)
	}
	markDocsRead(t, root, "sess-docsread-spec-primary-only", "", betaPrimary)
	code, message = probeSpec("sess-docsread-spec-primary-only", toolWrite, subsystemsWrite)
	if code != 2 {
		t.Fatalf("spec with unread README: code=%d, want 2 (message=%q)", code, message)
	}
	if !strings.Contains(requireOwedThenAdvisory(t, "README-unread refusal", message, betaExtra), betaReadme) {
		t.Errorf("README-unread refusal does not owe %q:\n%s", betaReadme, message)
	}

	// README and primary design doc read, beta's declared page unread: the spec passes.
	markDocsRead(t, root, sessionID, "", betaReadme, betaPrimary)
	code, message = probeSpec(sessionID, toolWrite, subsystemsWrite)
	if code != 0 {
		t.Fatalf("spec with Subsystems changed after README and primary reads: code=%d, want 0 (message=%q)", code, message)
	}

	// Files to Modify owes alpha's README and primary design doc; alpha.go's declared page is advisory.
	filesSpec := "# Spec: scope\n\n## Current Behavior\n\n- `" + betaFile + "` - read only\n\n" +
		"## Files to Modify\n\n- `" + alphaFile + "` - change alpha\n"
	code, message = probeSpec(sessionID, toolWrite, map[string]any{
		toolInputFilePath: specAbs,
		"content":         filesSpec,
	})
	if code != 2 {
		t.Fatalf("spec with unread Files to Modify: code=%d, want 2 (message=%q)", code, message)
	}
	owed = requireOwedThenAdvisory(t, "Files to Modify refusal", message, alphaExtra)
	for _, want := range []string{alphaFile, alphaReadme, alphaPrimary} {
		if !strings.Contains(owed, want) {
			t.Errorf("Files to Modify refusal does not owe %q:\n%s", want, message)
		}
	}

	markDocsRead(t, root, sessionID, "", alphaReadme, alphaPrimary)
	code, message = probeSpec(sessionID, toolWrite, map[string]any{
		toolInputFilePath: specAbs,
		"content":         filesSpec,
	})
	if code != 0 {
		t.Fatalf("spec with Files to Modify after README and primary reads: code=%d, want 0 (message=%q)", code, message)
	}

	// A code edit of the same file still owes its declared // Design: page.
	codeEdit := map[string]any{
		toolInputFilePath: filepath.Join(root, filepath.FromSlash(alphaFile)),
		"old_string":      "package alpha\n",
		"new_string":      "package alpha\n\nconst edited = true\n",
	}
	code, message = probeSpec(sessionID, toolEdit, codeEdit)
	if code != 2 {
		t.Fatalf("code edit of %s with its declared page unread: code=%d, want 2 (message=%q)", alphaFile, code, message)
	}
	if !strings.Contains(message, alphaExtra) {
		t.Errorf("code edit refusal does not owe %q:\n%s", alphaExtra, message)
	}
	markDocsRead(t, root, sessionID, "", alphaExtra)
	code, message = probeSpec(sessionID, toolEdit, codeEdit)
	if code != 0 {
		t.Fatalf("code edit of %s after its declared page is read: code=%d, want 0 (message=%q)", alphaFile, code, message)
	}

	// Edit against an existing spec evaluates the resulting spec's declared sections, ignoring paths added in Current Behavior.
	writeFixtureFile(t, root, specRel,
		"# Spec: scope\n\n## Current Behavior\n\n- existing note\n\n## Subsystems changed\n\n- `"+alphaDir+"` - change alpha\n")
	code, message = probeSpec(editSessionID, toolEdit, map[string]any{
		toolInputFilePath: specAbs,
		"old_string":      "- existing note",
		"new_string":      "- references `" + betaFile + "`",
	})
	if code != 2 {
		t.Fatalf("spec Edit with unread Subsystems changed: code=%d, want 2 (message=%q)", code, message)
	}
	owed = requireOwedThenAdvisory(t, "spec Edit refusal", message, alphaExtra)
	for _, want := range []string{alphaDir, alphaReadme, alphaPrimary} {
		if !strings.Contains(owed, want) {
			t.Errorf("spec Edit refusal does not owe %q:\n%s", want, message)
		}
	}
	for _, unwanted := range []string{betaReadme, betaPrimary, betaExtra} {
		if strings.Contains(message, unwanted) {
			t.Errorf("spec Edit refusal unexpectedly owed Current Behavior doc %q:\n%s", unwanted, message)
		}
	}
}

// requireOwedThenAdvisory splits a plan refusal at its advisory heading,
// fails the test unless declared is listed after the heading and not before
// it, and returns the part before it: the pages the refusal owes.
func requireOwedThenAdvisory(t *testing.T, what, message, declared string) string {
	t.Helper()
	owed, advisory, found := strings.Cut(message, "Advisory cross-cutting pages (optional):")
	if !found {
		t.Fatalf("%s lists no advisory pages, want %q among them:\n%s", what, declared, message)
	}
	if strings.Contains(owed, declared) {
		t.Errorf("%s owes the declared // Design: page %q, want it advisory only:\n%s", what, declared, message)
	}
	if !strings.Contains(advisory, declared) {
		t.Errorf("%s does not list %q as advisory:\n%s", what, declared, message)
	}
	return owed
}

// TestAgentDocsReadTestJudgeBrief spawns the test judge, and agents that are not
// it, with a brief naming one file whose Design page the spawner never read.
//
// VALIDATES: a read-only agent told to run ze-test-judge owes the subsystem
// README.md and primary design doc only, both named in the brief.
// PREVENTS: an editing agent, or a read-only agent on other work, escaping the
// file's own Design pages by the same route.
func TestAgentDocsReadTestJudgeBrief(t *testing.T) {
	const (
		session    = "sess-agent-judge"
		subDir     = "internal/component/sample"
		sampleRel  = subDir + "/sample.go"
		primaryRel = "docs/architecture/component/sample.md"
		extraRel   = "docs/architecture/component/extra.md"
	)
	root := t.TempDir()
	readmeRel := seedCoveredSubsystemFixture(t, root, subDir, primaryRel, "")
	writeFixtureFile(t, root, extraRel, "# Extra\n")
	writeFixtureFile(t, root, sampleRel, "// Design: "+extraRel+" -- sample\n\npackage sample\n")
	markDocsRead(t, root, session, "", readmeRel)

	entry := "Read " + readmeRel + " and " + primaryRel + ". "
	judge := "Run the ze-test-judge skill on " + sampleRel + "."
	for _, tc := range []struct {
		name, agent, prompt string
		want                int
	}{
		{"judge", "ze-read", entry + judge, 0},
		{"judge naming no entry page", "ze-read", judge, 2},
		{"read-only agent on other work", "ze-read", entry + "Review " + sampleRel + ".", 2},
		{"editing agent naming the skill", "ze-work", entry + judge, 2},
		{"no agent type", "", entry + judge, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			code, _, msg := runHook(t, root, hookPretoolAgent, map[string]any{
				"session_id": session,
				"tool_name":  toolAgent,
				"tool_input": map[string]any{"subagent_type": tc.agent, "prompt": tc.prompt},
			})
			if code != tc.want {
				t.Fatalf("code=%d, want %d (msg=%q)", code, tc.want, msg)
			}
		})
	}
}

func TestAgentDocsReadClaudeAndAntigravity(t *testing.T) {
	const (
		claudeSession = "sess-agent-d3"
		agConv        = "conv-agent-d3"
		subDir        = "internal/component/sample"
		sampleRel     = subDir + "/sample.go"
		primaryRel    = "docs/architecture/component/sample.md"
	)
	root := t.TempDir()
	readmeRel := seedCoveredSubsystemFixture(t, root, subDir, primaryRel, "")
	writeFixtureFile(t, root, sampleRel, "// Design: "+primaryRel+" -- sample\n\npackage sample\n")

	barePrompt := "Update " + sampleRel + " to return 2."
	citedPrompt := "Read `" + readmeRel + "` and `" + primaryRel + "` before editing `" + sampleRel + "`."
	noPathPrompt := "Summarize the current task list and report blockers."

	t.Run("claude", func(t *testing.T) {
		// Prompt with no repo paths passes.
		code, _, msg := runHook(t, root, hookPretoolAgent, map[string]any{
			"session_id": claudeSession,
			"tool_name":  toolAgent,
			"tool_input": map[string]any{"prompt": noPathPrompt},
		})
		if code != 0 {
			t.Fatalf("prompt with no paths: code=%d msg=%q", code, msg)
		}

		// Named in prompt, but unread by spawner -> blocked.
		code, _, msg = runHook(t, root, hookPretoolAgent, map[string]any{
			"session_id": claudeSession,
			"tool_name":  toolTask,
			"tool_input": map[string]any{"prompt": citedPrompt},
		})
		if code != 2 {
			t.Fatalf("cited-but-unread: code=%d, want 2 (msg=%q)", code, msg)
		}
		for _, want := range []string{"Unread by spawner:", readmeRel, primaryRel} {
			if !strings.Contains(msg, want) {
				t.Errorf("cited-but-unread missing %q:\n%s", want, msg)
			}
		}

		// Read by spawner, but NOT named in prompt -> blocked (D-3).
		markDocsRead(t, root, claudeSession, "", readmeRel, primaryRel)
		code, _, msg = runHook(t, root, hookPretoolAgent, map[string]any{
			"session_id": claudeSession,
			"tool_name":  toolAgent,
			"tool_input": map[string]any{"prompt": barePrompt},
		})
		if code != 2 {
			t.Fatalf("read-but-uncited: code=%d, want 2 (msg=%q)", code, msg)
		}
		for _, want := range []string{"Not named in brief prompt:", readmeRel, primaryRel} {
			if !strings.Contains(msg, want) {
				t.Errorf("read-but-uncited missing %q:\n%s", want, msg)
			}
		}

		// Both read by spawner AND named in prompt -> passes!
		code, _, msg = runHook(t, root, hookPretoolAgent, map[string]any{
			"session_id": claudeSession,
			"tool_name":  toolAgent,
			"tool_input": map[string]any{"prompt": citedPrompt},
		})
		if code != 0 {
			t.Fatalf("read-and-cited: code=%d, want 0 (msg=%q)", code, msg)
		}

		// Sentence-ending period after required page is recognized as cited, while .bak is still rejected.
		sentenceCited := "First read " + readmeRel + ". Then read " + primaryRel + ". Edit " + sampleRel + "."
		code, _, msg = runHook(t, root, hookPretoolAgent, map[string]any{
			"session_id": claudeSession,
			"tool_name":  toolAgent,
			"tool_input": map[string]any{"prompt": sentenceCited},
		})
		if code != 0 {
			t.Fatalf("sentence-ending period citation: code=%d, want 0 (msg=%q)", code, msg)
		}

		bakCited := "Read " + readmeRel + " and " + primaryRel + ".bak before editing " + sampleRel + "."
		code, _, msg = runHook(t, root, hookPretoolAgent, map[string]any{
			"session_id": claudeSession,
			"tool_name":  toolAgent,
			"tool_input": map[string]any{"prompt": bakCited},
		})
		if code != 2 || !strings.Contains(msg, primaryRel) {
			t.Fatalf(".bak suffix should stay uncited: code=%d, want 2 naming %s (msg=%q)", code, primaryRel, msg)
		}

		// Plain English sentences with "remove" in subagent briefs are NOT skipped.
		for _, englishPrompt := range []string{
			"Remove duplicate checks in " + sampleRel,
			"Refactor to remove fallback in " + sampleRel,
		} {
			code, _, msg = runHook(t, root, hookPretoolAgent, map[string]any{
				"session_id": claudeSession,
				"tool_name":  toolAgent,
				"tool_input": map[string]any{"prompt": englishPrompt},
			})
			if code != 2 || !strings.Contains(msg, "Not named in brief prompt:") {
				t.Fatalf("english remove prompt %q: code=%d, want 2 missing citations (msg=%q)", englishPrompt, code, msg)
			}
		}
	})

	t.Run("antigravity", func(t *testing.T) {
		invoke := func(prompt string) antigravityDecisionOutput {
			t.Helper()
			code, stdout, stderr := runAntigravityHook(t, hookPretoolAgent, map[string]any{
				"conversationId": agConv,
				"workspacePaths": []string{root},
				"hookEventName":  agEventPreToolUse,
				"cwd":            root,
				"toolCall": map[string]any{
					"id":   "call-subagent",
					"name": "invoke_subagent",
					"args": map[string]any{"Agent": "ze-work", "Prompt": prompt},
				},
			})
			if code != 0 {
				t.Fatalf("antigravity pretool-agent exit=%d stderr=%q", code, stderr)
			}
			return decodeDecision(t, stdout)
		}

		if dec := invoke(noPathPrompt); dec.Decision != agDecisionAllow {
			t.Fatalf("antigravity no-path prompt: %+v, want allow", dec)
		}
		if dec := invoke(citedPrompt); dec.Decision != agDecisionDeny || !strings.Contains(dec.Reason, readmeRel) {
			t.Fatalf("antigravity cited-but-unread: %+v, want deny naming %s", dec, readmeRel)
		}

		// Record spawner reads via Antigravity read_file.
		for idx, doc := range []string{readmeRel, primaryRel} {
			code, _, stderr := runAntigravityHook(t, testHookMarkSourceRead, map[string]any{
				"conversationId": agConv,
				"workspacePaths": []string{root},
				"hookEventName":  agEventPostToolUse,
				"cwd":            root,
				"toolCall": map[string]any{
					"id":   "read-ag-" + string(rune('a'+idx)),
					"name": testToolReadFile,
					"args": map[string]any{"Path": filepath.Join(root, filepath.FromSlash(doc))},
				},
			})
			if code != 0 {
				t.Fatalf("antigravity read %s: code=%d stderr=%q", doc, code, stderr)
			}
		}

		if dec := invoke(barePrompt); dec.Decision != agDecisionDeny || !strings.Contains(dec.Reason, "Not named in brief prompt:") {
			t.Fatalf("antigravity read-but-uncited: %+v, want deny for missing citations", dec)
		}
		if dec := invoke(citedPrompt); dec.Decision != agDecisionAllow {
			t.Fatalf("antigravity read-and-cited: %+v, want allow", dec)
		}
	})
}

// unreadBySpawner returns the first "Unread by spawner:" block of a brief
// refusal, up to its "Not named in brief prompt:" block, or "" when the
// refusal holds none.
func unreadBySpawner(msg string) string {
	_, after, found := strings.Cut(msg, "Unread by spawner:")
	if !found {
		return ""
	}
	block, _, _ := strings.Cut(after, "Not named in brief prompt:")
	return block
}

// VALIDATES: a subagent brief naming a directory, or a path not yet on disk,
// owes the spawner only the subsystem README.md read, while its prompt must
// still name the README.md and the primary design doc; naming the README.md
// itself owes no more; one naming an existing file still owes that file's
// declared // Design: pages and the subsystem README.md, read and cited, and
// the primary design doc cited; a directory whose README.md
// declares no primary design doc owes the spawner its README.md and the prompt
// every required page; a directory with no README.md keeps the full required
// set, read and cited.
// PREVENTS: the spawn gate making the spawner read a whole primary design doc
// or every per-file Design page of a package before delegation, which only
// duplicates the agent's own edit gates, and a guarded directory losing its
// guard.
func TestAgentDocsReadBriefOwesEntryPagesForDirectories(t *testing.T) {
	const (
		subDir     = "internal/component/sample"
		primaryRel = "docs/architecture/component/sample.md"
		wireRel    = "docs/architecture/component/sample-wire.md"
		stateRel   = "docs/architecture/component/sample-state.md"
		wireGo     = subDir + "/wire.go"
		stateGo    = subDir + "/state.go"
	)
	seed := func(t *testing.T) (root, readmeRel string) {
		t.Helper()
		root = t.TempDir()
		readmeRel = seedCoveredSubsystemFixture(t, root, subDir, primaryRel, "")
		writeFixtureFile(t, root, wireRel, "# Sample wire\n\nWire format.\n")
		writeFixtureFile(t, root, stateRel, "# Sample state\n\nState machine.\n")
		writeFixtureFile(t, root, wireGo, "// Design: "+wireRel+" -- sample wire\n\npackage sample\n")
		writeFixtureFile(t, root, stateGo, "// Design: "+stateRel+" -- sample state\n\npackage sample\n")
		return root, readmeRel
	}
	spawn := func(t *testing.T, root, session, prompt string) (int, string) {
		t.Helper()
		code, _, msg := runHook(t, root, hookPretoolAgent, map[string]any{
			"session_id": session,
			"tool_name":  toolAgent,
			"tool_input": map[string]any{"prompt": prompt},
		})
		return code, msg
	}

	// entryPagesOnly drives one brief naming target, a directory or a path not
	// yet on disk, through the three states the gate tells apart.
	entryPagesOnly := func(t *testing.T, session, target, verb string) {
		t.Helper()
		root, readmeRel := seed(t)
		bare := verb + " `" + target + "`."
		readmeCited := "Read `" + readmeRel + "`, then " + strings.ToLower(verb) + " `" + target + "`."
		bothCited := "Read `" + readmeRel + "` and `" + primaryRel + "`, then " + strings.ToLower(verb) + " `" + target + "`."

		// Nothing read: only the README is owed by the spawner, while the
		// prompt owes the README and the primary design doc.
		code, msg := spawn(t, root, session, bare)
		if code != 2 {
			t.Fatalf("unread brief for %s: code=%d, want 2 (msg=%q)", target, code, msg)
		}
		unread := unreadBySpawner(msg)
		if !strings.Contains(unread, readmeRel) {
			t.Errorf("unread brief for %s does not owe the spawner %q:\n%s", target, readmeRel, msg)
		}
		if strings.Contains(unread, primaryRel) {
			t.Errorf("brief for %s owes the spawner the primary design doc %q:\n%s", target, primaryRel, msg)
		}
		for _, want := range []string{"Not named in brief prompt:", readmeRel, primaryRel} {
			if !strings.Contains(msg, want) {
				t.Errorf("unread brief for %s missing %q:\n%s", target, want, msg)
			}
		}
		for _, perFile := range []string{wireRel, stateRel} {
			if strings.Contains(msg, perFile) {
				t.Errorf("brief for %s demanded per-file Design page %q:\n%s", target, perFile, msg)
			}
		}

		// Both cited, README unread: the README read stays owed.
		code, msg = spawn(t, root, session, bothCited)
		if code != 2 {
			t.Fatalf("brief for %s citing both with README unread: code=%d, want 2 (msg=%q)", target, code, msg)
		}
		if !strings.Contains(unreadBySpawner(msg), readmeRel) {
			t.Errorf("brief for %s citing both with README unread does not owe %q:\n%s", target, readmeRel, msg)
		}

		// README read, primary unread and uncited: the prompt citation stays owed.
		markDocsRead(t, root, session, "", readmeRel)
		code, msg = spawn(t, root, session, readmeCited)
		if code != 2 {
			t.Fatalf("brief for %s not citing the primary design doc: code=%d, want 2 (msg=%q)", target, code, msg)
		}
		if unread := unreadBySpawner(msg); unread != "" {
			t.Errorf("brief for %s with README read still owes the spawner:%s\n%s", target, unread, msg)
		}
		for _, want := range []string{"Not named in brief prompt:", primaryRel} {
			if !strings.Contains(msg, want) {
				t.Errorf("brief for %s not citing the primary design doc missing %q:\n%s", target, want, msg)
			}
		}

		// README read, both cited, primary still unread: allowed.
		if code, msg = spawn(t, root, session, bothCited); code != 0 {
			t.Fatalf("brief for %s with README read and both cited: code=%d, want 0 (msg=%q)", target, code, msg)
		}
	}

	t.Run("directory owes the spawner only its README", func(t *testing.T) {
		entryPagesOnly(t, "sess-brief-dir", subDir+"/", "Work in")
	})

	t.Run("path not on disk owes the spawner only its README", func(t *testing.T) {
		entryPagesOnly(t, "sess-brief-new", subDir+"/codec.go", "Create")
	})

	t.Run("README without primary design doc keeps the full set read and cited", func(t *testing.T) {
		const session = "sess-brief-noprimary"
		root := t.TempDir()
		readmeRel := subDir + "/README.md"
		writeFixtureFile(t, root, readmeRel,
			"# Subsystem (`"+subDir+"`)\n\nOwns "+subDir+" behavior.\n\n"+
				"## Packages here\n\n- `"+subDir+"` -- subsystem package\n")
		writeFixtureFile(t, root, wireRel, "# Sample wire\n\nWire format.\n")
		writeFixtureFile(t, root, stateRel, "# Sample state\n\nState machine.\n")
		writeFixtureFile(t, root, wireGo, "// Design: "+wireRel+" -- sample wire\n\npackage sample\n")
		writeFixtureFile(t, root, stateGo, "// Design: "+stateRel+" -- sample state\n\npackage sample\n")

		cited := "Read `" + readmeRel + "`, `" + wireRel + "` and `" + stateRel + "`, then work in `" + subDir + "/`."
		code, msg := spawn(t, root, session, cited)
		if code != 2 {
			t.Fatalf("primary-less directory brief with README unread: code=%d, want 2 (msg=%q)", code, msg)
		}
		for _, want := range []string{readmeRel, wireRel, stateRel} {
			if !strings.Contains(unreadBySpawner(msg), want) {
				t.Errorf("primary-less directory brief unread does not owe %q:\n%s", want, msg)
			}
		}

		markDocsRead(t, root, session, "", readmeRel)
		readmeOnly := "Read `" + readmeRel + "`, then work in `" + subDir + "/`."
		code, msg = spawn(t, root, session, readmeOnly)
		if code != 2 {
			t.Fatalf("primary-less directory brief citing only README: code=%d, want 2 (msg=%q)", code, msg)
		}
		for _, want := range []string{wireRel, stateRel} {
			if !strings.Contains(unreadBySpawner(msg), want) {
				t.Errorf("primary-less directory brief with README read still owes spawner %q:\n%s", want, msg)
			}
		}
		for _, want := range []string{"Not named in brief prompt:", wireRel, stateRel} {
			if !strings.Contains(msg, want) {
				t.Errorf("primary-less directory brief missing %q:\n%s", want, msg)
			}
		}

		// Every page cited, but design docs unread: still refused when no primary doc is declared.
		code, msg = spawn(t, root, session, cited)
		if code != 2 {
			t.Fatalf("primary-less directory brief with only README read: code=%d, want 2 (msg=%q)", code, msg)
		}
		for _, want := range []string{wireRel, stateRel} {
			if !strings.Contains(unreadBySpawner(msg), want) {
				t.Errorf("primary-less directory brief citing all but reading only README missing unread %q:\n%s", want, msg)
			}
		}

		// Every page read and cited: allowed.
		markDocsRead(t, root, session, "", wireRel, stateRel)
		if code, msg = spawn(t, root, session, cited); code != 0 {
			t.Fatalf("primary-less directory brief with every page read and cited: code=%d, want 0 (msg=%q)", code, msg)
		}
	})

	t.Run("existing file owes its declared Design pages", func(t *testing.T) {
		const session = "sess-brief-file"
		root, readmeRel := seed(t)
		markDocsRead(t, root, session, "", readmeRel, primaryRel)

		entryOnly := "Read `" + readmeRel + "` and `" + primaryRel + "`, then edit `" + wireGo + "`."
		code, msg := spawn(t, root, session, entryOnly)
		if code != 2 {
			t.Fatalf("file brief without its Design page: code=%d, want 2 (msg=%q)", code, msg)
		}
		for _, want := range []string{"Unread by spawner:", "Not named in brief prompt:", wireRel} {
			if !strings.Contains(msg, want) {
				t.Errorf("file brief without its Design page missing %q:\n%s", want, msg)
			}
		}
		if strings.Contains(msg, stateRel) {
			t.Errorf("file brief demanded a sibling file's Design page %q:\n%s", stateRel, msg)
		}

		markDocsRead(t, root, session, "", wireRel)
		cited := "Read `" + readmeRel + "`, `" + primaryRel + "` and `" + wireRel + "`, then edit `" + wireGo + "`."
		if code, msg = spawn(t, root, session, cited); code != 0 {
			t.Fatalf("file brief with every page read and cited: code=%d, want 0 (msg=%q)", code, msg)
		}
	})

	t.Run("existing file owes the README read and the README and primary named", func(t *testing.T) {
		const session = "sess-brief-file-entry"
		root, readmeRel := seed(t)
		allCited := "Read `" + readmeRel + "`, `" + primaryRel + "` and `" + wireRel + "`, then edit `" + wireGo + "`."

		// The file's Design page read, README unread: the README read is owed.
		markDocsRead(t, root, session, "", wireRel)
		code, msg := spawn(t, root, session, allCited)
		if code != 2 {
			t.Fatalf("file brief with README unread: code=%d, want 2 (msg=%q)", code, msg)
		}
		if !strings.Contains(unreadBySpawner(msg), readmeRel) {
			t.Errorf("file brief with README unread does not owe the spawner %q:\n%s", readmeRel, msg)
		}

		// README and Design page read, primary design doc not named: refused.
		markDocsRead(t, root, session, "", readmeRel)
		noPrimary := "Read `" + readmeRel + "` and `" + wireRel + "`, then edit `" + wireGo + "`."
		code, msg = spawn(t, root, session, noPrimary)
		if code != 2 {
			t.Fatalf("file brief not naming the primary design doc: code=%d, want 2 (msg=%q)", code, msg)
		}
		for _, want := range []string{"Not named in brief prompt:", primaryRel} {
			if !strings.Contains(msg, want) {
				t.Errorf("file brief not naming the primary design doc missing %q:\n%s", want, msg)
			}
		}

		markDocsRead(t, root, session, "", primaryRel)
		if code, msg = spawn(t, root, session, allCited); code != 0 {
			t.Fatalf("file brief with every page read and named: code=%d, want 0 (msg=%q)", code, msg)
		}
	})

	t.Run("directory without README falls back to the full set", func(t *testing.T) {
		const (
			session     = "sess-brief-orphan"
			orphanDir   = "internal/component/orphan"
			orphanGo    = orphanDir + "/orphan.go"
			orphanPage  = "docs/architecture/component/orphan.md"
			orphanBrief = "Work in `" + orphanDir + "/`."
		)
		root := t.TempDir()
		writeFixtureFile(t, root, orphanPage, "# Orphan\n\nNo README points here.\n")
		writeFixtureFile(t, root, orphanGo, "// Design: "+orphanPage+" -- orphan\n\npackage orphan\n")

		code, msg := spawn(t, root, session, orphanBrief)
		if code != 2 {
			t.Fatalf("README-less directory brief: code=%d, want 2 (msg=%q)", code, msg)
		}
		if !strings.Contains(msg, orphanPage) {
			t.Errorf("README-less directory brief missing %q:\n%s", orphanPage, msg)
		}

		// Cited but unread: with no README the spawner still owes every page.
		cited := "Read `" + orphanPage + "`, then work in `" + orphanDir + "/`."
		code, msg = spawn(t, root, session, cited)
		if code != 2 {
			t.Fatalf("README-less directory brief citing its unread page: code=%d, want 2 (msg=%q)", code, msg)
		}
		if !strings.Contains(unreadBySpawner(msg), orphanPage) {
			t.Errorf("README-less directory brief citing its unread page does not owe %q:\n%s", orphanPage, msg)
		}

		markDocsRead(t, root, session, "", orphanPage)
		if code, msg = spawn(t, root, session, cited); code != 0 {
			t.Fatalf("README-less directory brief with its page read and cited: code=%d, want 0 (msg=%q)", code, msg)
		}
	})
}

func TestDocsGateMessagesHonorNoColor(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	const (
		sessionID  = "sess-nocolor"
		subDir     = "internal/component/sample"
		sampleRel  = subDir + "/sample.go"
		primaryRel = "docs/architecture/component/sample.md"
	)
	root := t.TempDir()
	seedCoveredSubsystemFixture(t, root, subDir, primaryRel, "")
	writeFixtureFile(t, root, sampleRel, "// Design: "+primaryRel+" -- sample\n\npackage sample\n")
	markDocsRead(t, root, sessionID, "", styleGuidePath, "ai/doors/system.md")

	assertPlainSTE := func(t *testing.T, label, message string) {
		t.Helper()
		if strings.ContainsRune(message, '\x1b') {
			t.Errorf("%s contains ANSI escape under NO_COLOR=1: %q", label, message)
		}
		for _, want := range []string{"Why:", "Fix:"} {
			if !strings.Contains(message, want) {
				t.Errorf("%s missing %q:\n%s", label, want, message)
			}
		}
	}

	// Blocking code unread.
	code, _, msg := runHook(t, root, "pretool-writeedit", map[string]any{
		"session_id": sessionID,
		"tool_name":  toolEdit,
		"tool_input": map[string]any{
			toolInputFilePath: filepath.Join(root, filepath.FromSlash(sampleRel)),
			"old_string":      "package sample",
			"new_string":      "package sample // edited",
		},
	})
	if code != 2 {
		t.Fatalf("blocking unread code=%d, want 2", code)
	}
	assertPlainSTE(t, "writeDocsRead-block", msg)

	// Blocking uncovered write.
	code, _, msg = runHook(t, root, "pretool-writeedit", map[string]any{
		"session_id": sessionID,
		"tool_name":  toolWrite,
		"tool_input": map[string]any{
			toolInputFilePath: filepath.Join(root, "internal", "component", "missing", "m.go"),
			"content":         "package missing\n",
		},
	})
	if code != 2 {
		t.Fatalf("blocking uncovered code=%d, want 2", code)
	}
	assertPlainSTE(t, "writeDocsCovered-block", msg)

	// Blocking subagent brief.
	code, _, msg = runHook(t, root, hookPretoolAgent, map[string]any{
		"session_id": sessionID,
		"tool_name":  toolAgent,
		"tool_input": map[string]any{"prompt": "Edit " + sampleRel},
	})
	if code != 2 {
		t.Fatalf("blocking agent code=%d, want 2", code)
	}
	assertPlainSTE(t, "agentDocsRead-block", msg)

	// Warning mode with non-empty baseline.
	writeFixtureFile(t, root, docindex.CoverageBaselineRel, "internal/plugins/legacy\n")
	code, _, msg = runHook(t, root, "pretool-writeedit", map[string]any{
		"session_id": sessionID,
		"tool_name":  toolEdit,
		"tool_input": map[string]any{
			toolInputFilePath: filepath.Join(root, filepath.FromSlash(sampleRel)),
			"old_string":      "package sample",
			"new_string":      "package sample // edited",
		},
	})
	if code != 1 {
		t.Fatalf("warning unread code=%d, want 1", code)
	}
	assertPlainSTE(t, "writeDocsRead-warn", msg)
}

// TestWriteDocsReadTestFileOwesWhatItsProductionSiblingOwes proves a _test.go
// edit owes the subsystem README.md, the primary design doc and the pages its
// own // Design: header names, as a production file of the same package does.
// The pages docindex adds for a test file (its stem file's header, or with no
// stem file the header of every production file in the package) are listed as
// advisory, and a production file still owes its own declared pages.
// VALIDATES: writeDocsRead on an Edit of a test file with no stem file and of
// one with a stem file, before and after the owed reads, and on an Edit of the
// production sibling with the same reads.
// PREVENTS: a test file in a large package (the BGP reactor) owing the union
// of every page its production files declare, which no agent could read.
func TestWriteDocsReadTestFileOwesWhatItsProductionSiblingOwes(t *testing.T) {
	const (
		subDir      = "internal/component/sample"
		primaryRel  = "docs/architecture/component/sample.md"
		advisoryRel = "docs/architecture/component/sample-advisory.md"
		crossARel   = "docs/architecture/component/sample-cross-a.md"
		crossBRel   = "docs/architecture/component/sample-cross-b.md"
		ownRel      = "docs/architecture/component/sample-test.md"
		sampleRel   = subDir + "/sample.go"
		otherRel    = subDir + "/other.go"
		noStemRel   = subDir + "/sample_reclaim_test.go"
		stemRel     = subDir + "/sample_test.go"
	)
	root := t.TempDir()
	readmeRel := seedCoveredSubsystemFixture(t, root, subDir, primaryRel, advisoryRel)
	for _, page := range []string{crossARel, crossBRel, ownRel} {
		writeFixtureFile(t, root, page, "# "+page+"\n\nCross-cutting page.\n")
	}
	writeFixtureFile(t, root, sampleRel,
		"// Design: "+primaryRel+" -- primary\n// Design: "+crossARel+" -- cross a\n\npackage sample\n\nconst value = 1\n")
	writeFixtureFile(t, root, otherRel,
		"// Design: "+crossBRel+" -- cross b\n\npackage sample\n\nconst other = 1\n")
	testFile := "// Design: " + ownRel + " -- the test's own page\n\npackage sample\n\nconst probe = 1\n"
	writeFixtureFile(t, root, noStemRel, testFile)
	writeFixtureFile(t, root, stemRel, testFile)

	judge := func(sessionID, rel, oldText, newText string) *verdict {
		t.Helper()
		ctx, ok := newContext(Payload{SessionID: sessionID, ToolName: toolEdit, ToolInput: map[string]any{
			toolInputFilePath: filepath.Join(root, filepath.FromSlash(rel)),
			"old_string":      oldText,
			"new_string":      newText,
		}}, root)
		if !ok {
			t.Fatal("newContext failed")
		}
		return writeDocsRead(ctx)
	}

	cases := []struct {
		name     string
		rel      string
		advisory []string
	}{
		{"no-stem-file", noStemRel, []string{crossARel, crossBRel}},
		{"stem-file", stemRel, []string{crossARel}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			sessionID := "sess-docsread-testfile-" + tc.name
			refused := judge(sessionID, tc.rel, "probe = 1", "probe = 2")
			if refused == nil || refused.code != 2 {
				t.Fatalf("unread test-file edit = %+v, want BLOCKED exit 2", refused)
			}
			var owed string
			for _, page := range tc.advisory {
				owed = requireOwedThenAdvisory(t, "test-file refusal", refused.message, page)
			}
			for _, want := range []string{readmeRel, primaryRel, ownRel} {
				if !strings.Contains(owed, want) {
					t.Errorf("test-file refusal does not owe %q:\n%s", want, refused.message)
				}
			}

			markDocsRead(t, root, sessionID, "", readmeRel, primaryRel, ownRel)
			if after := judge(sessionID, tc.rel, "probe = 1", "probe = 2"); after != nil {
				t.Fatalf("test-file edit after README, primary and own pages = %+v, want allowed", after)
			}

			// The production sibling, with the same reads, still owes its own declared page.
			sibling := judge(sessionID, sampleRel, "value = 1", "value = 2")
			if sibling == nil || sibling.code != 2 {
				t.Fatalf("production edit without its declared page = %+v, want BLOCKED exit 2", sibling)
			}
			siblingOwed, _, _ := strings.Cut(sibling.message, "Advisory cross-cutting pages (optional):")
			if !strings.Contains(siblingOwed, crossARel) {
				t.Errorf("production refusal does not owe %q:\n%s", crossARel, sibling.message)
			}
		})
	}
}

// TestAgentDocsReadBriefForTestFileOwesOnlyOwnDesignPages proves a subagent
// brief naming a _test.go file owes only the subsystem README, primary design
// doc, and the test file's own // Design: pages — matching codeEditOwedPages
// instead of pulling in every sibling production file's cross-cutting docs.
func TestAgentDocsReadBriefForTestFileOwesOnlyOwnDesignPages(t *testing.T) {
	const (
		subDir      = "internal/component/sample"
		primaryRel  = "docs/architecture/component/sample.md"
		advisoryRel = "docs/architecture/component/sample-advisory.md"
		crossARel   = "docs/architecture/component/cross-a.md"
		crossBRel   = "docs/architecture/component/cross-b.md"
		ownRel      = "docs/architecture/component/test-own.md"
		sampleRel   = subDir + "/sample.go"
		otherRel    = subDir + "/other.go"
		noStemRel   = subDir + "/reclaim_case_test.go"
		stemRel     = subDir + "/sample_test.go"
	)
	root := t.TempDir()
	readmeRel := seedCoveredSubsystemFixture(t, root, subDir, primaryRel, advisoryRel)
	for _, page := range []string{crossARel, crossBRel, ownRel} {
		writeFixtureFile(t, root, page, "# "+page+"\n\nCross-cutting page.\n")
	}
	writeFixtureFile(t, root, sampleRel,
		"// Design: "+primaryRel+" -- primary\n// Design: "+crossARel+" -- cross a\n\npackage sample\n\nconst value = 1\n")
	writeFixtureFile(t, root, otherRel,
		"// Design: "+crossBRel+" -- cross b\n\npackage sample\n\nconst other = 1\n")
	testFile := "// Design: " + ownRel + " -- the test's own page\n\npackage sample\n\nconst probe = 1\n"
	writeFixtureFile(t, root, noStemRel, testFile)
	writeFixtureFile(t, root, stemRel, testFile)

	spawn := func(sessionID, prompt string) (int, string) {
		t.Helper()
		code, _, msg := runHook(t, root, hookPretoolAgent, map[string]any{
			"session_id": sessionID,
			"tool_name":  toolAgent,
			"tool_input": map[string]any{"prompt": prompt},
		})
		return code, msg
	}

	for _, tc := range []struct {
		name string
		rel  string
	}{
		{"no-stem-file", noStemRel},
		{"stem-file", stemRel},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sessionID := "sess-brief-testfile-" + tc.name
			code, msg := spawn(sessionID, "Inspect `"+tc.rel+"`.")
			if code != 2 {
				t.Fatalf("unread brief for %s: code=%d, want 2 (msg=%q)", tc.rel, code, msg)
			}
			for _, want := range []string{readmeRel, primaryRel, ownRel} {
				if !strings.Contains(msg, want) {
					t.Errorf("brief refusal for %s missing %q:\n%s", tc.rel, want, msg)
				}
			}
			for _, unwanted := range []string{crossARel, crossBRel} {
				if strings.Contains(msg, unwanted) {
					t.Errorf("brief refusal for %s pulled in sibling production doc %q:\n%s", tc.rel, unwanted, msg)
				}
			}

			markDocsRead(t, root, sessionID, "", readmeRel, primaryRel, ownRel)
			prompt := "Read `" + readmeRel + "`, `" + primaryRel + "`, `" + ownRel + "`, then inspect `" + tc.rel + "`."
			if code, msg := spawn(sessionID, prompt); code != 0 {
				t.Fatalf("brief after README, primary and own pages: code=%d, want 0:\n%s", code, msg)
			}

			// Naming the production sibling still owes its own declared page crossARel.
			prodCode, prodMsg := spawn(sessionID, "Read `"+readmeRel+"`, `"+primaryRel+"`, then inspect `"+sampleRel+"`.")
			if prodCode != 2 || !strings.Contains(prodMsg, crossARel) {
				t.Fatalf("production brief without %q: code=%d msg=%q", crossARel, prodCode, prodMsg)
			}
		})
	}
}
