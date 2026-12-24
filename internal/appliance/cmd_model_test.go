package appliance

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// runModelCommand runs `appliance model` with args and answers its exit code and
// what it wrote to each stream.
func runModelCommand(t *testing.T, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	return captureCommand(t, func() int { return runModel(args) })
}

// captureCommand runs a command and answers its exit code and what it wrote to
// each stream.
func captureCommand(t *testing.T, run func() int) (code int, stdout, stderr string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "stdout.txt")
	file, err := os.Create(path) //nolint:gosec // G304: the test's own capture file.
	if err != nil {
		t.Fatal(err)
	}
	stderr = captureStderr(t, func() {
		original := os.Stdout
		os.Stdout = file
		defer func() { os.Stdout = original }()
		code = run()
	})
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path) //nolint:gosec // G304: the test's own capture file.
	if err != nil {
		t.Fatal(err)
	}
	return code, string(data), stderr
}

// requireModelError checks that stderr is an operator error that holds each of
// says and whose last line is fix.
func requireModelError(t *testing.T, stderr, fix string, says ...string) {
	t.Helper()
	for _, want := range says {
		if !strings.Contains(stderr, want) {
			t.Errorf("stderr does not hold %q:\n%s", want, stderr)
		}
	}
	if !strings.HasSuffix(stderr, "\n"+fix+"\n") {
		t.Errorf("the last line of stderr is not %q:\n%s", fix, stderr)
	}
}

// VALIDATES: spec-onie-1-hardware-model AC-9, AC-10, AC-25 -- each use of the
// command answers with its exit code, on its stream, and an operator error ends
// with the command that fixes it.
// PREVENTS: a refusal that exits 0, a fact printed beside an error, and an
// absent directory reported as an unknown name.
func TestModelCommandAnswers(t *testing.T) {
	const (
		showUsageFix = "fix: ./bin/ze-host appliance model show <name>"
		usage        = "Usage:\n"
	)
	malformed := modelBody(archAMD64, `"paint": "red"`)

	tests := []struct {
		name string
		// files are the model files of the tree. A nil map is a tree with no
		// model directory.
		files map[string]string
		args  []string
		code  int
		// stdout holds what stdout has to hold. An empty list is an empty stdout.
		stdout []string
		// stderr holds what stderr has to hold. An empty list is an empty stderr.
		stderr []string
		// fix is the last line of stderr, empty when it holds no operator error.
		fix string
		// never is a text neither stream may hold.
		never string
	}{
		{
			name: "show generic", args: []string{"show", "generic"}, code: exitOK,
			stdout: []string{"name:           generic\n", "description:    ", "arch:           any\n", "console:        default\n"},
		},
		{
			name: "show beside a malformed file", args: []string{"show", "quartz-2"}, code: exitOK,
			files:  map[string]string{"quartz-2": modelBody(archARM64, ""), "basalt-9": malformed},
			stdout: []string{"name:           quartz-2\n", "arch:           arm64\n", "console:        default\n"},
			stderr: []string{"basalt-9.model", `"paint"`}, fix: modelListFix,
		},
		{
			name: "show of a malformed file", args: []string{"show", "basalt-9"}, code: exitError,
			files:  map[string]string{"quartz-2": modelBody(archARM64, ""), "basalt-9": malformed},
			stderr: []string{"basalt-9.model", `"paint"`}, fix: modelListFix, never: "Unknown hardware model",
		},
		{
			name: "show of an unknown name", args: []string{"show", "granite-7"}, code: exitError,
			files:  map[string]string{"quartz-2": modelBody(archARM64, ""), "basalt-9": modelBody(archAMD64, "")},
			stderr: []string{"Unknown hardware model granite-7", "generic, basalt-9, quartz-2"}, fix: modelListFix,
		},
		{
			name: "show of an unknown name in an empty directory", args: []string{"show", "granite-7"}, code: exitError,
			files:  map[string]string{},
			stderr: []string{"Unknown hardware model granite-7", "The known models are generic\n"}, fix: modelListFix,
		},
		{
			name: "show with no model directory", args: []string{"show", "granite-7"}, code: exitError,
			stderr: []string{"granite-7", modelDir, "Ze source tree"},
			fix:    "fix: ./bin/ze-host appliance model show granite-7", never: "Unknown",
		},
		{
			name: "show of a path", args: []string{"show", "../x"}, code: exitError,
			files: map[string]string{}, stderr: []string{`"../x"`}, fix: modelListFix,
		},
		{
			name: "show of a name outside the rule", args: []string{"show", "Bad_Name"}, code: exitError,
			files: map[string]string{}, stderr: []string{`"Bad_Name"`}, fix: modelListFix,
		},
		{
			name: "show of a name with a leading dash", args: []string{"show", "-x"}, code: exitError,
			files: map[string]string{}, stderr: []string{`"-x"`}, fix: modelListFix,
		},
		{
			name: "show with no name", args: []string{"show"}, code: exitError,
			stderr: []string{"exactly one hardware model name"}, fix: showUsageFix,
		},
		{
			name: "show with two names", args: []string{"show", "basalt-9", "quartz-2"}, code: exitError,
			stderr: []string{"exactly one hardware model name"}, fix: showUsageFix,
		},
		{
			name: "list with an operand", args: []string{"list", "basalt-9"}, code: exitError,
			stderr: []string{"no operand", `"basalt-9"`}, fix: modelListFix,
		},
		{
			name: "list with a malformed file", args: []string{"list"}, code: exitError,
			files:  map[string]string{"quartz-2": modelBody(archARM64, ""), "basalt-9": malformed},
			stdout: []string{"\ngeneric ", "\nquartz-2 "},
			stderr: []string{"basalt-9.model", `"paint"`}, fix: modelListFix,
		},
		{
			name: "list with no model directory", args: []string{"list"}, code: exitOK,
			stdout: []string{"\ngeneric "}, stderr: []string{modelDir, "not found", "Ze source tree"},
		},
		{name: "no action", code: exitError, stderr: []string{usage}},
		{name: "help", args: []string{"help"}, code: exitOK, stderr: []string{usage}},
		{name: "-h", args: []string{"-h"}, code: exitOK, stderr: []string{usage}},
		{name: "--help", args: []string{"--help"}, code: exitOK, stderr: []string{usage}},
		{
			name: "unknown action", args: []string{"drop"}, code: exitError,
			stderr: []string{`"drop"`, "list or show"}, fix: modelListFix,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.files == nil {
				t.Chdir(t.TempDir())
			} else {
				enterModelTree(t)
			}
			for name, body := range tt.files {
				writeModelFile(t, name, body)
			}

			code, stdout, stderr := runModelCommand(t, tt.args...)
			if code != tt.code {
				t.Errorf("exit code is %d, want %d", code, tt.code)
			}
			requireStream(t, "stdout", stdout, tt.stdout)
			requireStream(t, "stderr", stderr, tt.stderr)
			if tt.fix != "" {
				requireModelError(t, stderr, tt.fix)
			}
			if tt.never != "" && strings.Contains(stdout+stderr, tt.never) {
				t.Errorf("the output holds %q:\n%s%s", tt.never, stdout, stderr)
			}
		})
	}

	t.Run("list with no model directory prints generic alone", func(t *testing.T) {
		t.Chdir(t.TempDir())
		_, stdout, _ := runModelCommand(t, "list")
		if rows := strings.Count(stdout, "\n"); rows != 2 {
			t.Errorf("stdout holds %d lines, want the header and the generic row:\n%s", rows, stdout)
		}
	})

	t.Run("list leaves out the malformed row", func(t *testing.T) {
		enterModelTree(t)
		writeModelFile(t, "basalt-9", malformed)
		_, stdout, _ := runModelCommand(t, "list")
		if strings.Contains(stdout, "basalt-9") {
			t.Errorf("the list has a row for a malformed file:\n%s", stdout)
		}
	})
}

// requireStream checks that text holds each of wants, or is empty when there is
// none.
func requireStream(t *testing.T, stream, text string, wants []string) {
	t.Helper()
	if len(wants) == 0 && text != "" {
		t.Errorf("%s is not empty:\n%s", stream, text)
	}
	for _, want := range wants {
		if !strings.Contains(text, want) {
			t.Errorf("%s does not hold %q:\n%s", stream, want, text)
		}
	}
}
