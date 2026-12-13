// Related: writeedit.go -- the proposed-edit guards these cases drive
//
// VALIDATES: the write hook reads a proposed YANG file lexically. It warns on a
// ze:help summary past the character bound or the word bound, on one that is
// not a finished sentence, and on a description that only repeats it.
// PREVENTS: a summary no overlay can render whole reaching the tree. Also a scan
// that stopped early reading as a file that broke no rule.
package hookruntime

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	docste "github.com/ze-software/ze/internal/le/doc/ste"
	lepath "github.com/ze-software/ze/internal/le/le/path"
	testweakened "github.com/ze-software/ze/internal/le/test/weakened"
)

// yangModulePath is a module that does not exist on disk, which is the state of
// every file the write hook judges.
const yangModulePath = "internal/component/bgp/yang/ze-demo-cmd.yang"

// yangModule writes one command node carrying a ze:help summary and a long
// description. An empty help leaves the description out, so the module reads
// as one an author wrote before the explanation existed.
func yangModule(summary, help string) string {
	var module strings.Builder
	module.WriteString("module ze-demo-cmd {\n  namespace \"urn:ze:demo\";\n  prefix ze-demo;\n\n  container show {\n")
	module.WriteString("    ze:help\n      \"" + summary + "\";\n")
	if help != "" {
		module.WriteString("    description\n      \"" + help + "\";\n")
	}
	module.WriteString("  }\n}\n")
	return module.String()
}

// runYangWrite proposes one whole-file write of a YANG module and answers the
// hook's exit code and its message.
func runYangWrite(t *testing.T, content string) (int, string) {
	t.Helper()
	return runYangWriteAt(t, yangModulePath, content)
}

// runYangWriteAt names the module path, which decides whether a leaf renders.
// The writing session has read every design door and the BGP subsystem index
// and primary design doc first, so the door and doc-read gates stay out of the
// verdict these YANG cases judge.
func runYangWriteAt(t *testing.T, path, content string) (int, string) {
	t.Helper()
	root := t.TempDir()
	readEveryDoor(t, root, "sess-yang")
	seedBGPSubsystemDocsAndRead(t, root, "sess-yang")
	code, _, message := runHook(t, root, "pretool-writeedit", map[string]any{
		"session_id": "sess-yang",
		"tool_name":  "Write",
		"tool_input": map[string]any{"file_path": path, "content": content},
	})
	return code, message
}

func seedBGPSubsystemDocsAndRead(t *testing.T, root, session string) {
	t.Helper()
	const (
		readmeRel  = "internal/component/bgp/README.md"
		primaryRel = "docs/architecture/bgp/README.md"
	)
	writeFixtureFile(t, root, primaryRel, "<!-- source: internal/component/bgp/ -->\n# BGP\n\nBGP subsystem design.\n")
	writeFixtureFile(t, root, readmeRel,
		"# BGP (`internal/component/bgp`)\n\nOwns the BGP engine.\n\n"+
			"## Primary design document (read first)\n\n- `"+primaryRel+"`\n\n"+
			"## What to read before editing\n\n| Document | Why |\n|---|---|\n| `"+primaryRel+"` | Core design |\n\n"+
			"## Packages here\n\n- `internal/component/bgp` -- BGP engine\n")
	markDocsRead(t, root, session, "", readmeRel, primaryRel)
}

func TestWriteEditWarnsOnAYangShortHelpPastTheCharCap(t *testing.T) {
	summary := strings.Repeat("abcdefghij ", 8) + "abcdefgh."
	if len(summary) != 97 {
		t.Fatalf("the fixture summary is %d characters, want 97", len(summary))
	}
	code, message := runYangWrite(t, yangModule(summary, ""))
	if code != 1 {
		t.Fatalf("code = %d, want 1: %s", code, message)
	}
	for _, want := range []string{"container show", "char-cap", "97 characters, and the bound is 96", yangModulePath} {
		if !strings.Contains(message, want) {
			t.Errorf("message missing %q: %s", want, message)
		}
	}
}

func TestWriteEditWarnsOnAYangShortHelpPastTheWordCap(t *testing.T) {
	summary := strings.Repeat("aa ", docste.MaxDescriptiveWords) + "bb."
	if got := docste.WordCount(summary); got != docste.MaxDescriptiveWords+1 {
		t.Fatalf("the fixture summary counts %d words, want %d", got, docste.MaxDescriptiveWords+1)
	}
	code, message := runYangWrite(t, yangModule(summary, ""))
	if code != 1 {
		t.Fatalf("code = %d, want 1: %s", code, message)
	}
	for _, want := range []string{"container show", "word-cap", "26 words, and the bound is 25"} {
		if !strings.Contains(message, want) {
			t.Errorf("message missing %q: %s", want, message)
		}
	}
}

func TestWriteEditWarnsOnAYangDescriptionThatRestatesItsShortHelp(t *testing.T) {
	summary := "Show the state of every BGP session."
	code, message := runYangWrite(t, yangModule(summary, summary))
	if code != 1 {
		t.Fatalf("code = %d, want 1: %s", code, message)
	}
	for _, want := range []string{"container show", "description-restates-short-help"} {
		if !strings.Contains(message, want) {
			t.Errorf("message missing %q: %s", want, message)
		}
	}
}

func TestWriteEditWarnsOnAYangShortHelpWithNoFullStop(t *testing.T) {
	code, message := runYangWrite(t, yangModule("Show the state of every BGP session", ""))
	if code != 1 {
		t.Fatalf("code = %d, want 1: %s", code, message)
	}
	if !strings.Contains(message, "shape, the summary does not end in a full stop") {
		t.Errorf("message missing the shape rule: %s", message)
	}
}

func TestWriteEditWarnsOnAYangShortHelpCarryingASemicolon(t *testing.T) {
	code, message := runYangWrite(t, yangModule("Show every session; the state of each one.", ""))
	if code != 1 {
		t.Fatalf("code = %d, want 1: %s", code, message)
	}
	if !strings.Contains(message, "shape, the summary joins two statements with a semicolon") {
		t.Errorf("message missing the shape rule: %s", message)
	}
}

func TestWriteEditPassesAYangDescriptionWithinTheBounds(t *testing.T) {
	summary := "Show the state of every BGP session."
	help := "Each row carries the peer address, the negotiated families and the time the session came up."
	code, message := runYangWrite(t, yangModule(summary, help))
	if code != 0 {
		t.Fatalf("code = %d, want 0: %s", code, message)
	}
}

// TestWriteEditYangSummaryBoundsHoldAtTheirLastValidValue drives both bounds at
// the last value they accept and at the first they refuse. A bound written one
// out still passes a test that only feeds it a long summary.
func TestWriteEditYangSummaryBoundsHoldAtTheirLastValidValue(t *testing.T) {
	atChars := strings.Repeat("abcdefghij ", 8) + "abcdefg."
	if len(atChars) != 96 {
		t.Fatalf("the fixture summary is %d characters, want 96", len(atChars))
	}
	if code, message := runYangWrite(t, yangModule(atChars, "")); code != 0 {
		t.Errorf("a 96-character summary was refused: code=%d %s", code, message)
	}
	pastChars := strings.Repeat("abcdefghij ", 8) + "abcdefgh."
	if code, message := runYangWrite(t, yangModule(pastChars, "")); code != 1 || !strings.Contains(message, "char-cap") {
		t.Errorf("a 97-character summary was accepted: code=%d %s", code, message)
	}

	atWords := strings.Repeat("aa ", docste.MaxDescriptiveWords-1) + "bb."
	if got := docste.WordCount(atWords); got != docste.MaxDescriptiveWords {
		t.Fatalf("the fixture summary counts %d words, want %d", got, docste.MaxDescriptiveWords)
	}
	if code, message := runYangWrite(t, yangModule(atWords, "")); code != 0 {
		t.Errorf("a %d-word summary was refused: code=%d %s", docste.MaxDescriptiveWords, code, message)
	}
	pastWords := strings.Repeat("aa ", docste.MaxDescriptiveWords) + "bb."
	if code, message := runYangWrite(t, yangModule(pastWords, "")); code != 1 || !strings.Contains(message, "word-cap") {
		t.Errorf("a %d-word summary was accepted: code=%d %s", docste.MaxDescriptiveWords+1, code, message)
	}
}

// TestWriteEditSaysWhenTheProposedYangDoesNotRead holds the honesty rule. A
// scan that did not finish MUST say so. It MUST NOT answer that the file broke
// no rule (ai/rules/principles.md).
func TestWriteEditSaysWhenTheProposedYangDoesNotRead(t *testing.T) {
	code, message := runYangWrite(t, "  ze:help\n    \"Show the state of every BGP session.\n")
	if code != 1 {
		t.Fatalf("code = %d, want 1: %s", code, message)
	}
	for _, want := range []string{"does not read as YANG", "a quoted string is never closed", "no ze:help in it was judged"} {
		if !strings.Contains(message, want) {
			t.Errorf("message missing %q: %s", want, message)
		}
	}
}

// TestWriteEditSaysWhenAYangEditNamesNoOwningStatement drives the Edit path,
// where the content is one region rather than the whole module. The bounds hold
// the statements that render on a one-line row. A text whose owner the scan
// never saw is reported as unjudged, and it is not measured.
func TestWriteEditSaysWhenAYangEditNamesNoOwningStatement(t *testing.T) {
	long := strings.Repeat("abcdefghij ", 8) + "abcdefgh."
	root := t.TempDir()
	readEveryDoor(t, root, "sess-yang")
	seedBGPSubsystemDocsAndRead(t, root, "sess-yang")
	code, _, message := runHook(t, root, "pretool-writeedit", map[string]any{
		"session_id": "sess-yang",
		"tool_name":  "Edit",
		"tool_input": map[string]any{
			"file_path":  yangModulePath,
			"old_string": "    ze:help\n      \"Show the state of every BGP session.\";\n",
			"new_string": "    ze:help\n      \"" + long + "\";\n",
		},
	})
	if code != 1 {
		t.Fatalf("code = %d, want 1: %s", code, message)
	}
	if !strings.Contains(message, "one ze:help was NOT judged") {
		t.Errorf("message does not report the unjudged text: %s", message)
	}
	if strings.Contains(message, "char-cap") {
		t.Errorf("a text with no owning statement was measured: %s", message)
	}
}

// TestWriteEditIgnoresALongModuleDescription and its revision sibling hold the
// scope the bounds carry. A module description is schema documentation that no
// one-line surface renders. Capping it invites the repair that moves the prose
// into a `//` comment, which standard YANG tooling cannot read
// (plan/spec-command-help-and-description.md, "What the Bounds Govern").
func TestWriteEditIgnoresALongModuleDescription(t *testing.T) {
	long := strings.Repeat("This module declares the BGP command tree. ", 6)
	module := "module ze-demo-cmd {\n  namespace \"urn:ze:demo\";\n  prefix ze-demo;\n\n  description\n    \"" + long + "\";\n}\n"
	if code, message := runYangWrite(t, module); code != 0 {
		t.Fatalf("a module description was judged: code=%d %s", code, message)
	}
}

func TestWriteEditIgnoresALongRevisionDescription(t *testing.T) {
	long := strings.Repeat("The revision adds the peer state leaves. ", 6)
	module := "module ze-demo-cmd {\n  namespace \"urn:ze:demo\";\n  prefix ze-demo;\n\n  revision 2026-09-03 {\n    description\n      \"" + long + "\";\n  }\n}\n"
	if code, message := runYangWrite(t, module); code != 0 {
		t.Fatalf("a revision description was judged: code=%d %s", code, message)
	}
}

// yangArgumentFixture writes one module declaring a single leaf or leaf-list
// whose ze:help is 97 characters, which is one past the character bound.
func yangArgumentFixture(name, keyword string) string {
	long := strings.Repeat("abcdefghij ", 8) + "abcdefgh."
	return "module " + name + " {\n  namespace \"urn:ze:demo\";\n  prefix ze-demo;\n\n  " + keyword +
		" hold-time {\n    type uint16;\n    ze:help\n      \"" + long + "\";\n  }\n}\n"
}

// judgedByModuleKind drives one over-long argument ze:help through a
// command module, an API module and a config module. The first two must pass
// and the third must warn, naming the statement.
func judgedByModuleKind(t *testing.T, keyword string) {
	t.Helper()
	commandPath := "internal/component/bgp/yang/ze-demo-cmd.yang"
	if code, message := runYangWriteAt(t, commandPath, yangArgumentFixture("ze-demo-cmd", keyword)); code != 0 {
		t.Errorf("a %s in a command module was judged: code=%d %s", keyword, code, message)
	}
	apiPath := "internal/component/bgp/yang/ze-demo-api.yang"
	if code, message := runYangWriteAt(t, apiPath, yangArgumentFixture("ze-demo-api", keyword)); code != 0 {
		t.Errorf("a %s in an API module was judged: code=%d %s", keyword, code, message)
	}
	configPath := "internal/component/bgp/yang/ze-demo-conf.yang"
	code, message := runYangWriteAt(t, configPath, yangArgumentFixture("ze-demo-conf", keyword))
	if code != 1 {
		t.Fatalf("a %s in a config module was not judged: code=%d %s", keyword, code, message)
	}
	if !strings.Contains(message, keyword+" hold-time: char-cap") {
		t.Errorf("message does not name the config %s: %s", keyword, message)
	}
}

// TestWriteEditIgnoresALeafInACommandModuleButJudgesOneInAConfigModule holds
// the module half of the scope. extractArgDefs walks every child of a command
// container and calls argDefFor, which admits any entry with a type. A leaf
// becomes a command.ArgDef, which holds no text, so that ze:help reaches no
// operator. The same statement in a config module renders on the completion
// row, through entryDescription.
//
// The corroboration is the gate's own silence. `leaf target` in
// internal/plugins/as112/yang/ze-as112-cmd.yang carries a semicolon and no full
// stop, and `./le doc yang-contract help-shape` refuses nothing over it. The gate CANNOT
// stay silent over a leaf in the tree it walks.
func TestWriteEditIgnoresALeafInACommandModuleButJudgesOneInAConfigModule(t *testing.T) {
	judgedByModuleKind(t, "leaf")
}

// TestWriteEditIgnoresALeafListInACommandModuleButJudgesOneInAConfigModule is
// the sibling case. argDefFor never asks whether the child is a leaf or a
// leaf-list. A leaf-list entry carries a type, so its ze:help dies at the
// same boundary, in the same call.
func TestWriteEditIgnoresALeafListInACommandModuleButJudgesOneInAConfigModule(t *testing.T) {
	judgedByModuleKind(t, "leaf-list")
}

// TestWriteEditJudgesALeafInsideAGrouping holds the other half of the scope.
// The owner is the NEAREST enclosing statement, so a leaf declared inside a
// grouping is judged and the grouping is not. The module is a config one,
// because a leaf renders there and in a command module it does not.
func TestWriteEditJudgesALeafInsideAGrouping(t *testing.T) {
	long := strings.Repeat("abcdefghij ", 8) + "abcdefgh."
	module := "module ze-demo-conf {\n  namespace \"urn:ze:demo\";\n  prefix ze-demo;\n\n  grouping peer-state {\n    description\n      \"" +
		strings.Repeat("The grouping carries every leaf of one peer row. ", 4) + "\";\n" +
		"    leaf hold-time {\n      type uint16;\n      ze:help\n        \"" + long + "\";\n    }\n  }\n}\n"
	code, message := runYangWriteAt(t, "internal/component/bgp/yang/ze-demo-conf.yang", module)
	if code != 1 {
		t.Fatalf("code = %d, want 1: %s", code, message)
	}
	if !strings.Contains(message, "leaf hold-time: char-cap") {
		t.Errorf("message does not name the leaf: %s", message)
	}
	if strings.Contains(message, "grouping peer-state") {
		t.Errorf("the grouping description was judged: %s", message)
	}
}

// TestWeakeningApprovalReachesASubagentEdit proves the approval Thomas gave
// the main thread admits the same weakening when a subagent of that main
// thread makes the edit (AC-5, A-1).
//
// The method drives writeWeakening with a subagent's payload, before and after
// the approval is recorded under the main thread's commit namespace, and once
// with the approval recorded under the subagent's own namespace.
//
// VALIDATES: the hook keys the approval on the main thread's namespace, never
// on the agent's.
// PREVENTS: an approved weakening refused because a subagent made the edit,
// and an agent admitting its own weakening through a file named after it.
func TestWeakeningApprovalReachesASubagentEdit(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "pkg", "a_test.go")
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}
	body := "package pkg\nfunc TestA(t *testing.T) {\n\trequire.NoError(t, err)\n}\n"
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	derivedDebtGit(t, root, "init", "-q")
	derivedDebtGit(t, root, "add", "--", "pkg/a_test.go")
	derivedDebtGit(t, root, "-c", "user.email=t@t", "-c", "user.name=t", "-c", "commit.gpgsign=false",
		"commit", "-q", "-m", "baseline")
	edit := context{
		root: root, tool: "Edit", path: path,
		input:   map[string]any{"file_path": path, "old_string": "\trequire.NoError", "new_string": "\tt.Skip(\"later\")\n\trequire.NoError"},
		payload: Payload{SessionID: "parent-sid", AgentID: "agent-1"},
	}
	if refused := writeWeakening(edit); refused == nil || refused.code != 2 ||
		!strings.Contains(refused.message, "not authorized") || !strings.Contains(refused.message, "pkg.TestA") {
		t.Fatalf("unapproved subagent weakening = %#v, want the weakening refused", refused)
	}

	agent, err := lepath.CommitSessionFor(root, "parent-sid", "agent-1")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := testweakened.Approve(root, agent, "pkg.TestA", "recorded under the agent, not the owner's thread"); err != nil {
		t.Fatal(err)
	}
	if refused := writeWeakening(edit); refused == nil || refused.code != 2 ||
		!strings.Contains(refused.message, "not authorized") {
		t.Fatalf("an approval under the agent's own namespace admitted the edit: %#v", refused)
	}

	main, err := lepath.CommitSessionFor(root, "parent-sid", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := testweakened.Approve(root, main, "pkg.TestA", "Thomas approved the skip"); err != nil {
		t.Fatal(err)
	}
	if admitted := writeWeakening(edit); admitted != nil {
		t.Fatalf("the main thread's approval did not reach the subagent's edit: %#v", admitted)
	}
}

// TestWeakeningPassesAFileOutsideTheCheckout proves the weakening check leaves
// a file outside the checkout alone, while a sibling file inside it is still
// judged.
//
// VALIDATES: an Edit to a path outside the checkout root (the user's
// ~/.claude/CLAUDE.md, another checkout's test) exits 0 with no message.
// PREVENTS: the check failing closed with "proposed path is outside the
// checkout" and blocking every edit to the user's global configuration.
func TestWeakeningPassesAFileOutsideTheCheckout(t *testing.T) {
	root := t.TempDir()
	derivedDebtGit(t, root, "init", "-q")
	outside := filepath.Join(t.TempDir(), "pkg", "a_test.go")
	if err := os.MkdirAll(filepath.Dir(outside), 0o750); err != nil {
		t.Fatal(err)
	}
	body := "package pkg\nfunc TestA(t *testing.T) {\n\trequire.NoError(t, err)\n}\n"
	if err := os.WriteFile(outside, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{outside, filepath.Join(t.TempDir(), ".claude", "CLAUDE.md")} {
		edit := context{
			root: root, tool: "Edit", path: path,
			input:   map[string]any{"file_path": path, "old_string": "\trequire.NoError(t, err)\n", "new_string": ""},
			payload: Payload{SessionID: "parent-sid"},
		}
		if verdict := writeWeakening(edit); verdict != nil {
			t.Fatalf("an edit outside the checkout to %s = %#v, want it passed unjudged", path, verdict)
		}
	}
}

// VALIDATES: writeGoPatterns uses AST analysis on complete Go files so
// comments and string literals naming forbidden calls never false-positive,
// while real newly added calls report the exact file:line location.
// PREVENTS: regex false positives blocking edits that mention fmt.Sprintf or
// go func in comments/strings, and opaque refusals with no line number.
func TestWriteGoPatternsIgnoresCommentsAndReportsLineNumber(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "internal", "demo", "demo.go")
	commentOnly := "package demo\n\n// Never use fmt.Sprintf or go func() or log.Printf here.\nconst doc = \"fmt.Sprintf os.Exit(1)\"\n"
	code, msg, found := Probe("writeGoPatterns", Payload{
		ToolName:  toolWrite,
		ToolInput: map[string]any{"file_path": path, "content": commentOnly},
	}, root)
	if !found || code != 0 {
		t.Fatalf("comments/strings were blocked: code=%d found=%v msg=%q", code, found, msg)
	}

	realCall := "package demo\n\nimport \"fmt\"\n\nfunc label(n int) string {\n\treturn fmt.Sprintf(\"%d\", n)\n}\n"
	code, msg, found = Probe("writeGoPatterns", Payload{
		ToolName:  toolWrite,
		ToolInput: map[string]any{"file_path": path, "content": realCall},
	}, root)
	if !found || code != 2 {
		t.Fatalf("real fmt.Sprintf was not blocked: code=%d found=%v msg=%q", code, found, msg)
	}
	if !strings.Contains(msg, "internal/demo/demo.go:6:") {
		t.Errorf("refusal missing exact file:line location:\n%s", msg)
	}
}
