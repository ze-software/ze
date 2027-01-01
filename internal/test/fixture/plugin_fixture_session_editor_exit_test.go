package fixture

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// sessionEditorFakeZe puts a `ze` on PATH that runs body, a shell fragment,
// after the frame that the driver waits for.
func sessionEditorFakeZe(t *testing.T, body string) {
	t.Helper()
	dir := t.TempDir()
	script := "#!/bin/sh\nprintf '\\033[?1049h'\n" + body + "\n"
	if err := os.WriteFile(filepath.Join(dir, "ze"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

// TestSessionEditorExited drives a program that ends when it reads a line.
//
// VALIDATES: `exited` passes when the program ends by itself with status 0,
// after which the driver types no quit, and fails on any other status.
// PREVENTS: a .ci that answers a quit question and then fails on a closed
// terminal, or that reads a program that crashed as one that quit.
func TestSessionEditorExited(t *testing.T) {
	steps, err := parseSessionEditorScript(strings.NewReader("send a\nexited\n"))
	if err != nil {
		t.Fatal(err)
	}
	for name, tc := range map[string]struct {
		status string
		fails  bool
	}{
		"status 0": {status: "0"},
		"status 3": {status: "3", fails: true},
	} {
		t.Run(name, func(t *testing.T) {
			sessionEditorFakeZe(t, "IFS= read -r answer\nexit "+tc.status)
			err := sessionEditorRun(t.Context(), os.Environ(), "a.conf", steps)
			if tc.fails {
				if err == nil {
					t.Fatal("a program that ended with an error passed")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
		})
	}
}

// TestSessionEditorRedraw drives a program that prints the size of its terminal.
//
// VALIDATES: each `redraw` gives the terminal a width it did not have, so the
// program has a change to draw each time.
// PREVENTS: a second redraw that changes nothing, and a wait that then reads
// only the part of a line that changed.
func TestSessionEditorRedraw(t *testing.T) {
	sessionEditorFakeZe(t, "while :; do stty size; sleep 0.1; done")
	steps, err := parseSessionEditorScript(strings.NewReader(
		"wait 30 160\nredraw\nwait 30 159\nredraw\nwait 30 160\nkill\n"))
	if err != nil {
		t.Fatal(err)
	}
	if err := sessionEditorRun(t.Context(), os.Environ(), "a.conf", steps); err != nil {
		t.Fatal(err)
	}
}

// TestParseSessionEditorScriptExitedAndRedraw holds where the two steps may stand.
//
// VALIDATES: both take no text, an exited editor ends like a killed one, and a
// named session can be closed by either.
// PREVENTS: a script that types into a program that is gone.
func TestParseSessionEditorScriptExitedAndRedraw(t *testing.T) {
	for name, script := range map[string]string{
		"stop after exited":    "exited\nstop\n",
		"named session exited": "open b user bob\n@b redraw\n@b exited\nkill\n",
		"escape key":           "key escape\nkill\n",
		"daemon after an exit": "cli show version\nexited\nhas built\n",
		"redraw before a wait": "redraw\nwait x\n",
	} {
		if _, err := parseSessionEditorScript(strings.NewReader(script)); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	for name, script := range map[string]string{
		"exited with text":    "exited now\n",
		"redraw with text":    "redraw now\n",
		"send after exited":   "exited\nsend x\n",
		"redraw after exited": "exited\nredraw\n",
		"kill after exited":   "exited\nkill\n",
		"session left open":   "open b user bob\n@b redraw\n",
	} {
		if _, err := parseSessionEditorScript(strings.NewReader(script)); err == nil {
			t.Errorf("%s: parsed, want a refusal", name)
		}
	}
}
