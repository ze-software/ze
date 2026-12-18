package client

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"

	tea "charm.land/bubbletea/v2"

	unicli "github.com/ze-software/ze/internal/component/cli"
	"github.com/ze-software/ze/internal/component/cli/sshclient"
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// captureOutput captures stdout or stderr during a function call.
func captureOutput(t *testing.T, isStderr bool, fn func()) string {
	t.Helper()

	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("failed to create pipe: %v", err)
	}

	var old *os.File
	if isStderr {
		old = os.Stderr
		os.Stderr = w
	} else {
		old = os.Stdout
		os.Stdout = w
	}

	fn()

	w.Close() //nolint:errcheck,gosec // test cleanup
	if isStderr {
		os.Stderr = old
	} else {
		os.Stdout = old
	}

	out, err := io.ReadAll(r)
	if err != nil {
		t.Fatalf("failed to read captured output: %v", err)
	}
	return string(out)
}

// TestCLIFormatFlagBecomesAPipe proves that --format travels to the daemon as a
// format pipe, and that a format operator the operator typed still beats it.
//
// VALIDATES: spec-fixit-cli-format-default-everywhere AC-5. `--format json`
//
//	reaches the daemon as `| json` whatever the configured default is,
//	and no flag appends nothing, which is what lets the daemon apply
//	`environment cli format default`.
//
// PREVENTS:  two defects at once. The first is the client deciding the format
//
//	itself: nothing on its startup path loads the configuration, so it
//	can only ever see the registered default, and `ze cli -c "show
//	version"` answered YAML however the operator had configured the
//	daemon. The second is the flag overriding an explicit pipe: the
//	flag's old "yaml" default fed the pipe's JSON back into a local
//	renderer, so every consumer that asked for JSON on the command line
//	got YAML with exit code 0
//	(plan/journal/silent-fall-through.md, 2026-08-14).
func TestCLIFormatFlagBecomesAPipe(t *testing.T) {
	tests := []struct {
		name    string
		command string
		format  string
		want    string
	}{
		{
			name:    "no flag leaves the command alone",
			command: "show version",
			format:  "",
			want:    "show version",
		},
		{
			name:    "the flag becomes a format pipe",
			command: "show version",
			format:  "json",
			want:    "show version | json",
		},
		{
			name:    "the flag joins a chain that names no format",
			command: "show bgp peer list | match established",
			format:  "table",
			want:    "show bgp peer list | match established | table",
		},
		{
			name:    "an explicit format pipe beats the flag",
			command: "show bgp peer list | json compact",
			format:  "yaml",
			want:    "show bgp peer list | json compact",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := commandWithFormat(tt.command, tt.format); got != tt.want {
				t.Errorf("commandWithFormat(%q, %q) = %q, want %q", tt.command, tt.format, got, tt.want)
			}
		})
	}
}

// TestCLIFormatFlagRendersLocalRaw proves the explicit flag uses the same pipe
// grammar for an in-process data command as it does for daemon dispatch.
func TestCLIFormatFlagRendersLocalRaw(t *testing.T) {
	var code int
	stdout := captureOutput(t, false, func() {
		code = Run([]string{"-c", "show schema protocol", "--format", "raw"})
	})

	if code != 0 {
		t.Fatalf("Run(--format raw) code = %d, want 0", code)
	}
	const want = "{\"protocol\":\"Hub Architecture\",\"version\":\"1.0\"}\n"
	if stdout != want {
		t.Fatalf("Run(--format raw) stdout = %q, want byte-exact %q", stdout, want)
	}
}

// TestCLIFormatFlagRejectsUnknownLocalFormat holds an explicit format typo to
// the pipe validator instead of allowing the local renderer to fall back.
func TestCLIFormatFlagRejectsUnknownLocalFormat(t *testing.T) {
	const unknown = "definitely-not-a-format"
	var code int
	var stdout string
	stderr := captureOutput(t, true, func() {
		stdout = captureOutput(t, false, func() {
			code = Run([]string{"-c", "show schema protocol", "--format", unknown})
		})
	})

	if code == 0 {
		t.Fatal("Run(unknown --format) code = 0, want nonzero")
	}
	if stdout != "" {
		t.Fatalf("Run(unknown --format) stdout = %q, want no answer", stdout)
	}
	if !strings.Contains(stderr, unknown) {
		t.Fatalf("Run(unknown --format) stderr = %q, want format name %q", stderr, unknown)
	}
}

// TestCLICommandFormatPrecedesFlag executes the local path and proves an
// operator in the command wins even when the flag itself would be invalid.
func TestCLICommandFormatPrecedesFlag(t *testing.T) {
	var code int
	stdout := captureOutput(t, false, func() {
		code = Run([]string{
			"-c", "show schema protocol | raw",
			"--format", "definitely-not-a-format",
		})
	})

	if code != 0 {
		t.Fatalf("Run(command raw plus unknown --format) code = %d, want 0", code)
	}
	const want = "{\"protocol\":\"Hub Architecture\",\"version\":\"1.0\"}\n"
	if stdout != want {
		t.Fatalf("Run(command raw plus unknown --format) stdout = %q, want byte-exact %q", stdout, want)
	}
}

// TestTheOperatorSeesTheDaemonRenderingWhileItArrives holds the other half of
// the client's job: it prints, and it does not format.
//
// The answer is written in pieces, as the daemon produces it, so each case is
// driven twice: once as one write and once split byte by byte. A shape that
// depends on holding the whole answer fails the second run, which is what makes
// this a control on the streaming rather than a repeat of the collected form.
//
// VALIDATES: spec-fixit-cli-format-default-everywhere AC-7, and AC-3 of the
//
//	streaming answer protocol. An empty answer prints "OK" when the
//	command names no format operator, and prints nothing when it names
//	one, because "OK" is not valid JSON. A non-empty answer reaches the
//	caller unchanged, with exactly one trailing newline.
//
// PREVENTS:  the client re-rendering an answer the daemon already rendered, an
//
//	empty command losing the "OK" that tells a human it worked, and a
//	streamed answer gaining or losing a newline at either edge.
func TestTheOperatorSeesTheDaemonRenderingWhileItArrives(t *testing.T) {
	tests := []struct {
		name    string
		command string
		output  string
		want    string
	}{
		{
			name:    "empty answer with no format pipe says OK",
			command: "request reload",
			output:  "",
			want:    "OK\n",
		},
		{
			name:    "empty answer with a format pipe says nothing",
			command: "request reload | json",
			output:  "",
			want:    "",
		},
		{
			name:    "a whitespace-only answer is an empty one",
			command: "request reload",
			output:  "\n\n",
			want:    "OK\n",
		},
		{
			name:    "the daemon rendering is printed unchanged",
			command: "show version",
			output:  "version  ze 26.34.21",
			want:    "version  ze 26.34.21\n",
		},
		{
			name:    "a trailing newline is not doubled",
			command: "show version",
			output:  "version  ze 26.34.21\n",
			want:    "version  ze 26.34.21\n",
		},
		{
			name:    "a table rendering keeps its interior newlines",
			command: "show bgp peer list | table",
			output:  "┌─────┐\n│ a   │\n└─────┘\n",
			want:    "┌─────┐\n│ a   │\n└─────┘\n",
		},
		{
			name:    "a blank line inside a rendering survives",
			command: "show version",
			output:  "first\n\nlast\n\n\n",
			want:    "first\n\nlast\n",
		},
	}

	for _, tt := range tests {
		for _, split := range []struct {
			name  string
			write func(w io.Writer, s string)
		}{
			{name: "one write", write: func(w io.Writer, s string) {
				if s != "" {
					w.Write([]byte(s)) //nolint:errcheck // a bytes.Buffer never fails
				}
			}},
			{name: "one byte at a time", write: func(w io.Writer, s string) {
				for i := range len(s) {
					w.Write([]byte{s[i]}) //nolint:errcheck // a bytes.Buffer never fails
				}
			}},
		} {
			t.Run(tt.name+", "+split.name, func(t *testing.T) {
				var got bytes.Buffer
				out := newDaemonOutput(&got, io.Discard, tt.command, nil)
				split.write(out, tt.output)
				if err := out.Close(); err != nil {
					t.Fatalf("Close: %v", err)
				}
				if got.String() != tt.want {
					t.Errorf("the operator saw %q, want %q", got.String(), tt.want)
				}
			})
		}
	}
}

// TestTheTranscriptRecordsWhatTheOperatorSaw pins the one caller that keeps a
// copy of a streamed answer.
//
// VALIDATES: the transcript still holds the rendering after the client stopped
//
//	collecting it.
//
// PREVENTS:  a session recording holding an empty answer for every command,
//
//	which is what a streaming client that kept no copy would record.
func TestTheTranscriptRecordsWhatTheOperatorSaw(t *testing.T) {
	var transcript textbuf.Buffer
	var got bytes.Buffer
	out := newDaemonOutput(&got, io.Discard, "show version", &transcript)
	for _, piece := range []string{"version ", " ze", " 26.34.21\n"} {
		if _, err := out.Write([]byte(piece)); err != nil {
			t.Fatalf("Write: %v", err)
		}
	}
	if recorded := out.Transcript(); recorded != "version  ze 26.34.21" {
		t.Errorf("the transcript recorded %q, want %q", recorded, "version  ze 26.34.21")
	}
}

// TestCommandTree verifies command tree structure.
//
// VALIDATES: Command tree has expected commands and hierarchy.
// PREVENTS: Typos in command names or broken hierarchy.
func TestCommandTree(t *testing.T) {
	tree, err := BuildCommandTree(false)
	if err != nil {
		t.Fatal(err)
	}

	// Check top-level commands exist. `send` joined them on 2026-09-05.
	// announce, withdraw, raw and update left the root `peer` container for
	// `send bgp <selector> <form>`, and that container was deleted. The client
	// builds this tree from the registered RPC paths. So the root an operator
	// reaches the four forms at is the root that must be here.
	topLevel := []string{"show", "clear", "request", "send", "system"}
	for _, c := range topLevel {
		if _, ok := tree.Children[c]; !ok {
			t.Errorf("missing top-level command: %s", c)
		}
	}

	// Check lifecycle commands under request and show
	reqNode := tree.Children["request"]
	if reqNode == nil {
		t.Fatal("request command missing")
		return
	}
	if _, ok := reqNode.Children["shutdown"]; !ok {
		t.Error("request missing shutdown subcommand")
	}
	showNode := tree.Children["show"]
	if showNode == nil {
		t.Fatal("show command missing")
		return
	}
	if _, ok := showNode.Children["status"]; !ok {
		t.Error("daemon missing status subcommand")
	}

	show := tree.Children["show"]
	if show == nil {
		t.Fatal("show command missing")
		return
	}

	// Check peer command families. There is no root `peer` node to check: the
	// peer commands hang under the verb that acts on them.
	reqPeer := reqNode.Children["peer"]
	if reqPeer == nil {
		t.Fatal("request peer command missing")
	} else if _, ok := reqPeer.Children["teardown"]; !ok {
		t.Error("request peer missing teardown subcommand")
	}
	if show.Children["bgp"] == nil {
		t.Fatal("show bgp command missing")
		return
	}
	// The BGP peers are their own subject below the show bgp branch
	// (docs/architecture/api/commands.md, Design decisions, 2026-12-14).
	if _, ok := show.Children["bgp"].Children["peer"]; !ok {
		t.Error("show bgp peer command missing")
	}

	// BGP's table is the bgp provider of show rib; show bgp holds no rib
	// (docs/architecture/api/commands.md, Design decisions, 2026-12-13).
	if _, ok := show.Children["bgp"].Children["rib"]; ok {
		t.Error("show bgp must not carry rib: BGP's table is show rib bgp")
	}
	rib := show.Children["rib"]
	if rib == nil {
		t.Fatal("show rib command missing")
		return
	}
	for _, view := range []string{"status", "best"} {
		if _, ok := rib.Children[view]; ok {
			t.Errorf("show rib must not carry %s as a subcommand: it is a view", view)
		}
	}
	if _, ok := rib.Children["rpf"]; !ok {
		t.Error("show rib missing subcommand: rpf")
	}
	clear := tree.Children["clear"]
	if clear == nil || clear.Children["bgp"] == nil || clear.Children["bgp"].Children["rib"] == nil {
		t.Fatal("clear bgp rib command missing")
		return
	}
	for _, sub := range []string{"in", "out"} {
		if _, ok := clear.Children["bgp"].Children["rib"].Children[sub]; !ok {
			t.Errorf("clear bgp rib missing subcommand: %s", sub)
		}
	}
	request := tree.Children["request"]
	if request == nil || request.Children["bgp"] == nil || request.Children["bgp"].Children["rib"] == nil {
		t.Fatal("request bgp rib command missing")
		return
	}
	for _, sub := range []string{"inject", "withdraw"} {
		if _, ok := request.Children["bgp"].Children["rib"].Children[sub]; !ok {
			t.Errorf("request bgp rib missing subcommand: %s", sub)
		}
	}
}

// TestRun_HelpFlags verifies all help flag variants work.
//
// VALIDATES: ze cli help, ze cli --help, ze cli -h all show usage.
// PREVENTS: help flags being mishandled or causing errors.
func TestRun_HelpFlags(t *testing.T) {
	tests := []struct {
		name string
		args []string
	}{
		{"help", []string{"help"}},
		{"--help", []string{"--help"}},
		{"-h", []string{"-h"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var code int
			output := captureOutput(t, true, func() {
				code = Run(tt.args)
			})

			if code != 0 {
				t.Errorf("Run(%v) returned %d, want 0", tt.args, code)
			}

			if !strings.Contains(output, "Usage:") {
				t.Errorf("Run(%v) output = %q, want to contain 'Usage:'", tt.args, output)
			}

			if !strings.Contains(output, "ze cli") {
				t.Errorf("Run(%v) output = %q, want to contain 'ze cli'", tt.args, output)
			}
		})
	}
}

// TestCLIHelpFormatValuesComeFromCatalog holds the --format values to the
// catalog's mutually exclusive global renderers, including raw.
func TestCLIHelpFormatValuesComeFromCatalog(t *testing.T) {
	wantFormats := []string{"json", "ndjson", "table", "text", "yaml", "raw"}
	if got := formatOperatorNames(); !slices.Equal(got, wantFormats) {
		t.Fatalf("formatOperatorNames() = %q, want %q", got, wantFormats)
	}

	output := captureOutput(t, true, usage)

	wantDescription := "Output format: json, ndjson, table, text, yaml, raw (default: the daemon's environment cli format default)"
	if count := strings.Count(output, wantDescription); count != 1 {
		t.Fatalf("usage contains exact format description %d times, want 1:\n%s", count, output)
	}
	if got := formatHelpDescription("the daemon's configured format"); got !=
		"Output format: json, ndjson, table, text, yaml, raw (default: the daemon's configured format)" {
		t.Fatalf("format flag description = %q", got)
	}
}

// TestEmitLocalResultSeparatesAnswersAndDiagnostics holds both local client
// call sites to the CLI stdout/stderr contract.
func TestEmitLocalResultSeparatesAnswersAndDiagnostics(t *testing.T) {
	diagnostic := "pipe error: select cannot apply here"
	if !command.IsPipeError(diagnostic) {
		t.Fatalf("diagnostic fixture is not a pipe error: %q", diagnostic)
	}
	var code int
	var stdout string
	stderr := captureOutput(t, true, func() {
		stdout = captureOutput(t, false, func() {
			code = emitLocalResult("show test | select typo", diagnostic, 1, nil)
		})
	})
	if code != 1 {
		t.Errorf("diagnostic exit = %d, want 1", code)
	}
	if stdout != "" {
		t.Errorf("diagnostic stdout = %q, want empty", stdout)
	}
	if stderr != "pipe error: select cannot apply here\n" {
		t.Errorf("diagnostic stderr = %q, want exact pipe error line", stderr)
	}

	stderr = captureOutput(t, true, func() {
		stdout = captureOutput(t, false, func() {
			code = emitLocalResult("show test", "answer\n", 0, nil)
		})
	})
	if code != 0 {
		t.Errorf("answer exit = %d, want 0", code)
	}
	if stdout != "answer\n" {
		t.Errorf("answer stdout = %q, want %q", stdout, "answer\n")
	}
	if stderr != "" {
		t.Errorf("answer stderr = %q, want empty", stderr)
	}

	// A REJECTING answer: the code is the verdict and the payload is the
	// evidence, so both are honored (command.LocalDataHandler). This is the
	// combination that had no case here, and it is the one that broke:
	// `show config validation` published the diagnostics of a rejected config on
	// stderr, where no pipe operator can reach them.
	stderr = captureOutput(t, true, func() {
		stdout = captureOutput(t, false, func() {
			code = emitLocalResult("show config validation bad.conf | json", "{\"valid\":false}\n", 1, nil)
		})
	})
	if code != 1 {
		t.Errorf("rejecting answer exit = %d, want 1", code)
	}
	if stdout != "{\"valid\":false}\n" {
		t.Errorf("rejecting answer stdout = %q, want the payload", stdout)
	}
	if stderr != "" {
		t.Errorf("rejecting answer stderr = %q, want empty", stderr)
	}

	// A handler with nothing to say returns a nil payload, which reaches here as
	// the empty string. Its reason is already on stderr, so this writes nothing
	// to either stream and passes the code through.
	stderr = captureOutput(t, true, func() {
		stdout = captureOutput(t, false, func() {
			code = emitLocalResult("show config validation", "", 1, nil)
		})
	})
	if code != 1 {
		t.Errorf("empty answer exit = %d, want 1", code)
	}
	if stdout != "" {
		t.Errorf("empty answer stdout = %q, want empty", stdout)
	}
	if stderr != "" {
		t.Errorf("empty answer stderr = %q, want empty", stderr)
	}
}

// TestBuildRuntimeTree_FallbackToStatic verifies that buildRuntimeTree falls back
// to the static command tree when the daemon is unreachable.
//
// VALIDATES: buildRuntimeTree returns static tree on SSH error.
// PREVENTS: nil tree or panic when daemon not reachable.
func TestBuildRuntimeTree_FallbackToStatic(t *testing.T) {
	// Client with invalid credentials — the transport will fail
	client := newCLIClient(sshclient.Credentials{})

	tree, err := buildRuntimeTree(client)
	if err != nil {
		t.Fatal(err)
	}
	if tree == nil {
		t.Fatal("buildRuntimeTree returned nil")
		return
	}

	// Should fall back to static tree which has standard commands. `show` and
	// `request` are verbs the fallback must carry. The root `peer` node this
	// checked until 2026-09-05 is gone. Its commands sit under those verbs.
	if _, ok := tree.Children["show"]; !ok {
		t.Error("expected 'show' in fallback tree")
	}
	if _, ok := tree.Children["request"]; !ok {
		t.Error("expected 'request' in fallback tree")
	}
}

// TestHistoryUpDown verifies Up/Down arrow navigation through command history
// using the unified cli.Model.
//
// VALIDATES: History recall via Up/Down arrows works correctly.
// PREVENTS: History browsing returning wrong entries or panicking.
func TestHistoryUpDown(t *testing.T) {
	m := unicli.NewCommandModel(unicli.FilesystemAuthorityOperatorLocal)
	upKey := tea.KeyPressMsg{Code: tea.KeyUp}
	downKey := tea.KeyPressMsg{Code: tea.KeyDown}
	enterKey := tea.KeyPressMsg{Code: tea.KeyEnter}

	// Populate history by executing commands.
	for _, c := range []string{"peer list", "daemon status", "system help"} {
		m.SetInput(c)
		updated, _ := m.Update(enterKey)
		m = updated.(unicli.Model) //nolint:forcetypeassert,errcheck // test
	}

	// Up once → most recent ("system help")
	updated, _ := m.Update(upKey)
	m = updated.(unicli.Model) //nolint:forcetypeassert,errcheck // test
	if m.InputValue() != "system help" {
		t.Errorf("first Up = %q, want 'system help'", m.InputValue())
	}

	// Up again → "daemon status"
	updated, _ = m.Update(upKey)
	m = updated.(unicli.Model) //nolint:forcetypeassert,errcheck // test
	if m.InputValue() != "daemon status" {
		t.Errorf("second Up = %q, want 'daemon status'", m.InputValue())
	}

	// Up again → "peer list"
	updated, _ = m.Update(upKey)
	m = updated.(unicli.Model) //nolint:forcetypeassert,errcheck // test
	if m.InputValue() != "peer list" {
		t.Errorf("third Up = %q, want 'peer list'", m.InputValue())
	}

	// Up at top → stays at "peer list"
	updated, _ = m.Update(upKey)
	m = updated.(unicli.Model) //nolint:forcetypeassert,errcheck // test
	if m.InputValue() != "peer list" {
		t.Errorf("Up at top = %q, want 'peer list'", m.InputValue())
	}

	// Down → "daemon status"
	updated, _ = m.Update(downKey)
	m = updated.(unicli.Model) //nolint:forcetypeassert,errcheck // test
	if m.InputValue() != "daemon status" {
		t.Errorf("Down = %q, want 'daemon status'", m.InputValue())
	}

	// Down → "system help"
	updated, _ = m.Update(downKey)
	m = updated.(unicli.Model) //nolint:forcetypeassert,errcheck // test
	if m.InputValue() != "system help" {
		t.Errorf("Down = %q, want 'system help'", m.InputValue())
	}

	// Down past end → restores original input
	updated, _ = m.Update(downKey)
	m = updated.(unicli.Model) //nolint:forcetypeassert,errcheck // test
	if m.InputValue() != "" {
		t.Errorf("Down past end = %q, want empty (original)", m.InputValue())
	}
}

// TestHistoryPreservesInput verifies current input is saved when browsing history
// using the unified cli.Model.
//
// VALIDATES: Partial input is restored when pressing Down past the end.
// PREVENTS: Losing user's in-progress input when browsing history.
func TestHistoryPreservesInput(t *testing.T) {
	m := unicli.NewCommandModel(unicli.FilesystemAuthorityOperatorLocal)
	upKey := tea.KeyPressMsg{Code: tea.KeyUp}
	downKey := tea.KeyPressMsg{Code: tea.KeyDown}
	enterKey := tea.KeyPressMsg{Code: tea.KeyEnter}

	// Populate history
	m.SetInput("peer list")
	updated, _ := m.Update(enterKey)
	m = updated.(unicli.Model) //nolint:forcetypeassert,errcheck // test

	// Type partial input
	m.SetInput("daemon st")

	// Up → recalls "peer list", saves "daemon st"
	updated, _ = m.Update(upKey)
	m = updated.(unicli.Model) //nolint:forcetypeassert,errcheck // test
	if m.InputValue() != "peer list" {
		t.Errorf("Up = %q, want 'peer list'", m.InputValue())
	}

	// Down → restores "daemon st"
	updated, _ = m.Update(downKey)
	m = updated.(unicli.Model) //nolint:forcetypeassert,errcheck // test
	if m.InputValue() != "daemon st" {
		t.Errorf("Down = %q, want 'daemon st'", m.InputValue())
	}
}

// TestHistoryEmpty verifies Up/Down on empty history is a no-op
// using the unified cli.Model.
//
// VALIDATES: No crash when browsing history with no entries.
// PREVENTS: Index out of bounds on empty history.
func TestHistoryEmpty(t *testing.T) {
	t.Run("up", func(t *testing.T) {
		m := unicli.NewCommandModel(unicli.FilesystemAuthorityOperatorLocal)
		m.SetInput("test")
		updated, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyUp})
		m = updated.(unicli.Model) //nolint:forcetypeassert,errcheck // test
		if m.InputValue() != "test" {
			t.Errorf("Up on empty history = %q, want 'test'", m.InputValue())
		}
	})

	t.Run("down", func(t *testing.T) {
		m := unicli.NewCommandModel(unicli.FilesystemAuthorityOperatorLocal)
		m.SetInput("test")
		updated, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyDown})
		m = updated.(unicli.Model) //nolint:forcetypeassert,errcheck // test
		if m.InputValue() != "test" {
			t.Errorf("Down on empty history = %q, want 'test'", m.InputValue())
		}
	})
}

// TestHistoryDedup verifies consecutive duplicate commands are not stored twice
// using the unified cli.Model.
//
// VALIDATES: Duplicate consecutive commands produce single history entry.
// PREVENTS: History filling with repeated identical commands.
func TestHistoryDedup(t *testing.T) {
	m := unicli.NewCommandModel(unicli.FilesystemAuthorityOperatorLocal)
	enterKey := tea.KeyPressMsg{Code: tea.KeyEnter}
	upKey := tea.KeyPressMsg{Code: tea.KeyUp}

	// Type "peer list" and press Enter three times.
	for range 3 {
		m.SetInput("peer list")
		updated, _ := m.Update(enterKey)
		m = updated.(unicli.Model) //nolint:forcetypeassert,errcheck // test
	}

	// Navigate history: Up should give "peer list", next Up should stay (only one entry).
	updated, _ := m.Update(upKey)
	m = updated.(unicli.Model) //nolint:forcetypeassert,errcheck // test
	if m.InputValue() != "peer list" {
		t.Errorf("first Up = %q, want 'peer list'", m.InputValue())
	}
	updated, _ = m.Update(upKey)
	m = updated.(unicli.Model) //nolint:forcetypeassert,errcheck // test
	if m.InputValue() != "peer list" {
		t.Errorf("second Up = %q, want 'peer list' (should stay, single entry)", m.InputValue())
	}

	// Different command should be added.
	m.SetInput("daemon status")
	updated, _ = m.Update(enterKey)
	m = updated.(unicli.Model) //nolint:forcetypeassert,errcheck // test

	// Up → "daemon status", Up → "peer list"
	updated, _ = m.Update(upKey)
	m = updated.(unicli.Model) //nolint:forcetypeassert,errcheck // test
	if m.InputValue() != "daemon status" {
		t.Errorf("Up after second cmd = %q, want 'daemon status'", m.InputValue())
	}
	updated, _ = m.Update(upKey)
	m = updated.(unicli.Model) //nolint:forcetypeassert,errcheck // test
	if m.InputValue() != "peer list" {
		t.Errorf("second Up = %q, want 'peer list'", m.InputValue())
	}
}

// VALIDATES: AC-12 — on the tree BuildCommandTree builds, Tab in the value
// position of `show rib bgp | limit family` offers the registered address
// families, builtin and plugin-registered alike, from the key's value kind;
// the show rib node carries no positional family hint, since a family
// typed after the command is the value of `| limit family`.
// PREVENTS: missing family completions in both CLI and shell, and a second
// family list beside the kind that judges the value.
func TestBuildCommandTreeFamilyValueHints(t *testing.T) {
	tree, err := BuildCommandTree(false)
	if err != nil {
		t.Fatal(err)
	}

	show := tree.Children["show"]
	if show == nil || show.Children["rib"] == nil {
		t.Fatal("show rib node missing from command tree")
	}
	if show.Children["rib"].ValueHints != nil {
		t.Error("show rib node keeps a positional family hint; a family is the value of | limit family")
	}

	hints := command.NewTreeCompleter(tree).Complete("show rib bgp | limit family ")
	if len(hints) == 0 {
		t.Fatal("show rib bgp | limit family offered no families")
	}

	// Check that both builtin and plugin-registered families are present.
	found := make(map[string]bool)
	for _, h := range hints {
		found[h.Text] = true
		if h.Type != command.SuggestionValue {
			t.Errorf("family completion %q should have Type %q, got %q", h.Text, command.SuggestionValue, h.Type)
		}
	}
	for _, want := range []string{"ipv4/unicast", "ipv6/unicast", "ipv4/mpls-vpn", "l2vpn/evpn"} {
		if !found[want] {
			t.Errorf("show rib bgp | limit family missing family %q, got %v", want, hints)
		}
	}
}

// VALIDATES: log set node has level ArgDef with enum values for completion.
// PREVENTS: missing log level completions after YANG migration.
func TestBuildCommandTreeLogLevelArgDefs(t *testing.T) {
	tree, err := BuildCommandTree(false)
	if err != nil {
		t.Fatal(err)
	}

	reqNode := tree.Children["request"]
	if reqNode == nil {
		t.Fatal("request node missing from command tree")
	}

	logNode := reqNode.Children["log"]
	if logNode == nil {
		t.Fatal("request log node missing from command tree")
	}

	levelNode := logNode.Children["level"]
	if levelNode == nil {
		t.Fatal("request log level node missing from command tree")
	}

	if len(levelNode.ArgDefs) == 0 {
		t.Fatal("request log level node should have ArgDefs for log levels")
	}

	found := make(map[string]bool)
	for _, def := range levelNode.ArgDefs {
		for v := range def.EnumValues() {
			found[v] = true
		}
	}
	for _, want := range []string{"debug", "info", "warn", "err", "disabled"} {
		if !found[want] {
			t.Errorf("request log level ArgDefs missing level %q", want)
		}
	}
}

// VALIDATES: AC-1 — show env get and show env registered nodes get env-key ValueHints.
// PREVENTS: env-key completion missing from operational CLI and shell show path.
func TestBuildCommandTreeEnvValueHints(t *testing.T) {
	tree, err := BuildCommandTree(false)
	if err != nil {
		t.Fatal(err)
	}

	show := tree.Children["show"]
	if show == nil {
		t.Fatal("show command missing from command tree")
	}

	envNode := show.Children["env"]
	if envNode == nil {
		t.Fatal("show env node missing from command tree")
	}

	for _, sub := range []string{"get", "registered"} {
		node := envNode.Children[sub]
		if node == nil {
			t.Errorf("show env %s node missing from command tree", sub)
			continue
		}
		if node.ValueHints == nil {
			t.Errorf("show env %s node should have ValueHints for env keys", sub)
			continue
		}
		hints := node.ValueHints()
		if len(hints) == 0 {
			t.Errorf("show env %s ValueHints returned no entries", sub)
			continue
		}

		hasPublic := false
		for _, h := range hints {
			if h.Text == "ze.test.environ.public" || strings.HasPrefix(h.Text, "ze.") {
				hasPublic = true
			}
			if h.Type != "value" {
				t.Errorf("env hint %q should have Type 'value', got %q", h.Text, h.Type)
			}
		}
		if !hasPublic {
			t.Errorf("show env %s ValueHints should include public env keys", sub)
		}
	}
}

// VALIDATES: AC-7 — env ValueHints never include Private entries.
// PREVENTS: private env vars leaking through completion.
func TestBuildCommandTreeEnvHintsExcludePrivate(t *testing.T) {
	tree, err := BuildCommandTree(false)
	if err != nil {
		t.Fatal(err)
	}
	show := tree.Children["show"]
	if show == nil || show.Children["env"] == nil || show.Children["env"].Children["get"] == nil {
		t.Fatal("show env get node not available in command tree")
	}
	node := show.Children["env"].Children["get"]
	if node.ValueHints == nil {
		t.Fatal("show env get should have ValueHints")
	}

	privateKeys := make(map[string]bool)
	for _, e := range env.AllEntries() {
		if e.Private {
			privateKeys[e.Key] = true
		}
	}

	for _, h := range node.ValueHints() {
		if privateKeys[h.Text] {
			t.Errorf("env ValueHints should not contain Private entry %q", h.Text)
		}
	}
}

// Tab completion tests (TestTabCycleDoesNotAppend, TestTabSingleSuggestion)
// were removed: they tested the old local model's suggestion cycling behavior.
// The unified cli.Model uses a different completion system (dropdown overlay
// with ghost text). Equivalent behavior is tested in
// internal/component/cli/model_test.go (TestTabOnListKeyShowsChildrenImmediately
// and the headless .et functional tests).

// rawOnlyJSONClient builds a client whose transport behaves like a daemon with
// `environment cli format default table` committed: it answers JSON only to a
// caller that asked for the raw pipe, and a table rendering to everybody else.
//
// The returned slice records every command that reached the channel, so a test
// can assert which of the two a caller asked for rather than inferring it.
func rawOnlyJSONClient(jsonAnswer string) (*cliClient, *[]string) {
	sent := new([]string)
	answer := func(command string) string {
		*sent = append(*sent, command)
		if strings.HasSuffix(command, "| raw") {
			return jsonAnswer
		}
		return "┌─────────┐\n│ rendered │\n└─────────┘"
	}
	send := func(_ sshclient.Credentials, command string) (string, error) {
		return answer(command), nil
	}
	// The streaming transport answers the same bytes to the same commands. A
	// caller that prints takes it, a caller that parses takes send, and the
	// recorded command list is shared so a test reads either one.
	stream := func(_ sshclient.Credentials, command string, body io.Writer) (sshclient.Answer, error) {
		if _, writeErr := io.WriteString(body, answer(command)); writeErr != nil {
			return sshclient.Answer{}, writeErr
		}
		return sshclient.Answer{Verdict: "done", Count: 1}, nil
	}
	return &cliClient{send: send, stream: stream}, sent
}

// TestBuildRuntimeTreeAsksForTheDispatcherJSON covers the `system command list`
// call site.
//
// VALIDATES: spec-fixit-cli-format-default-everywhere AC-9, AC-10 -- the runtime
// command tree is built from the daemon's answer even when the operator
// configured a display format.
// PREVENTS: the completion tree silently reverting to the compile-time static
// tree, which is what buildRuntimeTree does on a parse failure. Plugin commands
// then vanish from tab completion with no error anywhere.
func TestBuildRuntimeTreeAsksForTheDispatcherJSON(t *testing.T) {
	client, sent := rawOnlyJSONClient(`{"commands":[{"value":"zz-runtime-only","short-help":"proves the runtime answer was parsed"}]}`)

	tree, err := buildRuntimeTree(client)
	if err != nil {
		t.Fatal(err)
	}
	if tree == nil {
		t.Fatal("buildRuntimeTree returned nil")
	}
	if len(*sent) != 1 || (*sent)[0] != "system command list | raw" {
		t.Fatalf("buildRuntimeTree sent %q, want [\"system command list | raw\"]", *sent)
	}
	if _, ok := tree.Children["zz-runtime-only"]; !ok {
		t.Error("the runtime command list was not parsed: the tree fell back to the static one")
	}
}

// TestFetchPeerSelectorsAsksForTheDispatcherJSON covers the peer-completion call
// site.
//
// VALIDATES: spec-fixit-cli-format-default-everywhere AC-9, AC-10.
// PREVENTS: `peer <TAB>` offering nothing, which is how fetchPeerSelectors
// reports a parse failure.
func TestFetchPeerSelectorsAsksForTheDispatcherJSON(t *testing.T) {
	peerCache = peerSelectorCache{} // the TTL cache is package state; start cold.
	t.Cleanup(func() { peerCache = peerSelectorCache{} })

	client, sent := rawOnlyJSONClient(`[{"address":"192.0.2.1","name":"transit-a"}]`)

	suggestions := fetchPeerSelectors(client)
	if len(*sent) != 1 || (*sent)[0] != "show bgp peer | raw" {
		t.Fatalf("fetchPeerSelectors sent %q, want [\"show bgp peer | raw\"]", *sent)
	}
	var texts []string
	for _, s := range suggestions {
		texts = append(texts, s.Text)
	}
	if !slices.Contains(texts, "192.0.2.1") || !slices.Contains(texts, "transit-a") {
		t.Errorf("peer selectors = %q, want the address and the name from the answer", texts)
	}
}

// TestExecuteKeepsTheOperatorSurface is the other half of the classification: a
// caller that PRINTS must not ask for raw, or `ze cli -c` would answer JSON and
// the whole spec would be undone.
//
// VALIDATES: spec-fixit-cli-format-default-everywhere AC-10 -- the human-output
// call sites are unchanged by this phase.
// PREVENTS: the raw helper spreading to every call site because it looked safer.
func TestExecuteKeepsTheOperatorSurface(t *testing.T) {
	client, sent := rawOnlyJSONClient(`{"version":"1.2.3"}`)

	var code int
	captureOutput(t, false, func() { code = client.Execute("show version", "") })
	if code != 0 {
		t.Fatalf("Execute exit = %d, want 0", code)
	}
	if len(*sent) != 1 || (*sent)[0] != "show version" {
		t.Errorf("Execute sent %q, want [\"show version\"]", *sent)
	}
}

// TestPipeHelpSectionsComeFromCatalog compares every rendered entry with its
// catalog class and local-process contract.
func TestPipeHelpSectionsComeFromCatalog(t *testing.T) {
	sections := pipeHelpSections()
	if len(sections) != 3 {
		t.Fatalf("pipe help sections = %d, want global, data, stream", len(sections))
	}

	catalog := command.PipeOperatorCatalog()
	entryCount := 0
	for _, section := range sections {
		entryCount += len(section.Entries)
	}
	if entryCount != len(catalog) {
		t.Fatalf("pipe help entries = %d, catalog = %d", entryCount, len(catalog))
	}
	for _, op := range catalog {
		var desc, title string
		for _, section := range sections {
			for _, entry := range section.Entries {
				if strings.Contains(entry.Name, "| "+op.Name) {
					desc = entry.Desc
					title = section.Title
				}
			}
		}
		if desc == "" {
			t.Errorf("help omits catalog operator %q", op.Name)
			continue
		}
		className := map[command.PipeClass]string{
			command.ClassGlobal: "Global",
			command.ClassData:   "Data",
			command.ClassStream: "Stream",
		}[op.Class]
		if !strings.HasPrefix(title, className) {
			t.Errorf("%s appears under %q, want %s class", op.Name, title, className)
		}
		hasLocalWording := strings.Contains(desc, "local process only")
		if hasLocalWording != op.LocalOnly {
			t.Errorf("%s local-only wording = %v, want %v", op.Name, hasLocalWording, op.LocalOnly)
		}
	}
}

func monitorTestClient(events []string, streamErr error) *cliClient {
	return &cliClient{
		monitorStream: func(_ context.Context, _ sshclient.Credentials, _ string, callback func(string) error) error {
			for _, event := range events {
				if err := callback(event); err != nil {
					return err
				}
			}
			return streamErr
		},
	}
}

// TestStreamMonitorSavesDisplayedEventsInOrder drives two events through the
// default renderer and compares both atomic destinations with stdout.
func TestStreamMonitorSavesDisplayedEventsInOrder(t *testing.T) {
	dir := t.TempDir()
	firstPath := filepath.Join(dir, "first.out")
	secondPath := filepath.Join(dir, "second.out")
	events := []string{
		`{"type":"bgp","bgp":{"message":{"type":"state"},"peer":{"remote":{"address":"192.0.2.1","as":65001}},"state":"established"}}`,
		`{"type":"bgp","bgp":{"message":{"type":"state"},"peer":{"remote":{"address":"192.0.2.2","as":65002}},"state":"down"}}`,
	}
	client := monitorTestClient(events, nil)
	commandLine := "monitor event | save " + firstPath + " | save " + secondPath

	var code int
	shown := captureOutput(t, false, func() { code = client.StreamMonitor(commandLine) })
	if code != 0 {
		t.Fatalf("StreamMonitor exit = %d, want 0", code)
	}
	if shown == "" || shown == strings.Join(events, "\n")+"\n" {
		t.Fatalf("default renderer did not run before save: %q", shown)
	}
	firstOffset := strings.Index(shown, "192.0.2.1")
	secondOffset := strings.Index(shown, "192.0.2.2")
	if firstOffset < 0 || secondOffset <= firstOffset {
		t.Fatalf("displayed event order = %q", shown)
	}
	for _, path := range []string{firstPath, secondPath} {
		saved, err := os.ReadFile(path) //nolint:gosec // test-owned temp path
		if err != nil {
			t.Fatalf("read %s: %v", path, err)
		}
		if string(saved) != shown {
			t.Errorf("%s saved %q, terminal showed %q", path, saved, shown)
		}
		info, err := os.Stat(path)
		if err != nil {
			t.Fatalf("stat %s: %v", path, err)
		}
		if info.Mode().Perm() != 0o600 {
			t.Errorf("%s mode = %o, want 600", path, info.Mode().Perm())
		}
	}
}

// TestStreamMonitorTerminateCommitsSaves asks whether a terminate signal,
// the only way `ze cli -c "monitor ... | save f"` ends, commits the events
// already shown to the save file and exits 0, as Stop does in the
// interactive model.
//
// Method: a stream substitute shows one event, sends this process SIGTERM,
// and returns only once the context StreamMonitor handed it has ended, as
// sshclient.StreamPresentedCommand does. MUTATION: drop the
// signal.NotifyContext in StreamMonitor; the signal kills the test binary.
// Drop the context.Canceled arm; the exit is 1 and no file is written.
func TestStreamMonitorTerminateCommitsSaves(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "events.log")
	client := &cliClient{
		monitorStream: func(ctx context.Context, _ sshclient.Credentials, _ string, callback func(string) error) error {
			if err := callback(`{"seq":1}`); err != nil {
				return err
			}
			if err := syscall.Kill(os.Getpid(), syscall.SIGTERM); err != nil {
				return err
			}
			<-ctx.Done()
			return ctx.Err()
		},
	}

	var code int
	shown := captureOutput(t, false, func() { code = client.StreamMonitor("monitor event | raw | save " + path) })
	if code != 0 {
		t.Fatalf("StreamMonitor exit after SIGTERM = %d, want 0", code)
	}
	saved, err := os.ReadFile(path) //nolint:gosec // test-owned temp path
	if err != nil {
		t.Fatalf("the terminated stream saved nothing: %v", err)
	}
	if string(saved) != shown || !strings.Contains(shown, `"seq":1`) {
		t.Errorf("saved %q, terminal showed %q, want the shown event", saved, shown)
	}
}

// TestStreamMonitorFailureKeepsDestinationAndRemovesTemp ends the transport
// after one event and inspects the destination directory.
func TestStreamMonitorFailureKeepsDestinationAndRemovesTemp(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "answer.out")
	if err := os.WriteFile(path, []byte("previous"), 0o600); err != nil {
		t.Fatalf("seed destination: %v", err)
	}
	client := monitorTestClient([]string{`{"seq":1}`}, errors.New("transport failed"))

	var code int
	captureOutput(t, true, func() {
		captureOutput(t, false, func() {
			code = client.StreamMonitor("monitor event | raw | save " + path)
		})
	})
	if code != 1 {
		t.Fatalf("StreamMonitor exit = %d, want 1", code)
	}
	saved, err := os.ReadFile(path) //nolint:gosec // test-owned temp path
	if err != nil {
		t.Fatalf("read destination: %v", err)
	}
	if string(saved) != "previous" {
		t.Errorf("failed stream replaced destination with %q", saved)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read temp directory: %v", err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".ze-save-") {
			t.Errorf("failed stream left temporary file %s", entry.Name())
		}
	}
}

// TestRuntimeTreeOffersLocalDataCommands checks that the attached console
// completion tree offers every daemon-served local-data command (both when the
// daemon answers an empty list and when no daemon answers), while offering an
// offline-root local-data command only under its declared DaemonPath and never
// at the offline root the daemon refuses.
//
// VALIDATES: G4 of spec-command-surface-parity and journal 2026-11-14
// (inert-registration-offered-as-a-choice): BuildRuntimeTreeFromDispatch
// offers local-data commands at the paths the attached console's daemon
// dispatcher actually serves.
// PREVENTS: `show env list` missing from tab completion, and offline-root
// local-data paths (`help command`, `thanks`) being offered on a daemon
// console that refuses them.
func TestRuntimeTreeOffersLocalDataCommands(t *testing.T) {
	var directPaths []string
	var offlineRoots []command.LocalCommandEntry
	for _, e := range command.ListLocal() {
		if !command.HasLocalData(e.Path) {
			continue
		}
		if e.Meta.DaemonPath != "" {
			offlineRoots = append(offlineRoots, e)
			continue
		}
		directPaths = append(directPaths, e.Path)
	}
	if len(directPaths) == 0 {
		t.Fatal("no direct local-data command is linked into this test, so nothing is checked")
	}
	if len(offlineRoots) == 0 {
		t.Fatal("no offline-root local-data command is linked into this test, so exclusion is not checked")
	}

	noDaemon := func(string) (unicli.CommandOutput, error) {
		return unicli.CommandOutput{}, errors.New("no daemon")
	}
	sources := map[string]CommandFunc{
		"daemon answers an empty list": commandListDispatch(`{"commands":[]}`),
		"no daemon answers":            noDaemon,
	}
	for name, dispatch := range sources {
		tree, err := BuildRuntimeTreeFromDispatch(dispatch)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		for _, path := range directPaths {
			if nodeAtPath(tree, path) == nil {
				t.Errorf("%s: the attached CLI tree does not offer local-data command %q", name, path)
			}
		}
		for _, entry := range offlineRoots {
			if nodeAtPath(tree, entry.Path) != nil {
				t.Errorf("%s: the attached CLI tree offers offline-root local-data command %q, which the daemon refuses", name, entry.Path)
			}
			if nodeAtPath(tree, entry.Meta.DaemonPath) == nil {
				t.Errorf("%s: the attached CLI tree does not offer daemon path %q for offline root %q", name, entry.Meta.DaemonPath, entry.Path)
			}
		}
	}
}

// TestAttachedConsoleExcludesOfflineRootLocalDataCommands drives the attached
// console model constructor (newAttachedModel) and its command completer to
// prove that offline-root local-data commands are excluded from completion
// while their daemon paths remain offered.
//
// VALIDATES: plan/journal/inert-registration-offered-as-a-choice.md
// (2026-11-14) through the real attached-console entry point.
// PREVENTS: `ze start --cli` offering `thanks` or `help command` in tab
// completion when its dispatcher only serves `show thanks list` and
// `show command catalog`.
func TestAttachedConsoleExcludesOfflineRootLocalDataCommands(t *testing.T) {
	daemonOnly := func(input string) (unicli.CommandOutput, error) {
		if input == "system command list" {
			return unicli.CommandOutput{
				Text: `{"commands":[` +
					`{"value":"show thanks list","short-help":"List credits."},` +
					`{"value":"show thanks licence","short-help":"Print licence texts."},` +
					`{"value":"show command catalog","short-help":"List command catalog."},` +
					`{"value":"show command reference","short-help":"Print AI command reference."}` +
					`]}`,
			}, nil
		}
		return unicli.CommandOutput{}, errors.New("unknown command: " + input)
	}

	m, err := newAttachedModel(daemonOnly, unicli.CommandExecutor(daemonOnly), nil, nil)
	if err != nil {
		t.Fatalf("newAttachedModel: %v", err)
	}
	if m.Mode() != unicli.ModeOperational {
		t.Fatalf("mode = %v, want operational", m.Mode())
	}

	tree, err := BuildRuntimeTreeFromDispatch(daemonOnly)
	if err != nil {
		t.Fatalf("BuildRuntimeTreeFromDispatch: %v", err)
	}
	completer := unicli.NewCommandCompleter(tree)
	for _, cand := range completer.Complete("th") {
		if cand.Text == "thanks" {
			t.Errorf("attached console completer offered offline root %q", cand.Text)
		}
	}
	// Bare `help` is a daemon builtin (ze-meta:bgp-help); its offline-root
	// local-data subcommands (`help command`, `help ai`) must not be offered.
	for _, cand := range completer.Complete("help ") {
		if cand.Text == "command" || cand.Text == "ai" {
			t.Errorf("attached console completer offered offline-root subcommand %q under help", cand.Text)
		}
	}
	for _, prefix := range []struct {
		input string
		want  string
	}{
		{"show thanks ", "list"},
		{"show thanks ", "licence"},
		{"show command ", "catalog"},
		{"show command ", "reference"},
		{"show env ", "list"},
	} {
		found := false
		for _, cand := range completer.Complete(prefix.input) {
			if cand.Text == prefix.want {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("attached console completer for %q did not offer %q", prefix.input, prefix.want)
		}
	}
}
