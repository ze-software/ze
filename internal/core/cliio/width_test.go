package cliio

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/creack/pty"
)

// swapStandardFiles points the process's three standard files at the given
// ones for one test. The caller MUST NOT run in parallel.
func swapStandardFiles(t *testing.T, stdin, stdout, stderr *os.File) {
	t.Helper()
	prevIn, prevOut, prevErr := os.Stdin, os.Stdout, os.Stderr
	os.Stdin, os.Stdout, os.Stderr = stdin, stdout, stderr
	t.Cleanup(func() { os.Stdin, os.Stdout, os.Stderr = prevIn, prevOut, prevErr })
}

// VALIDATES: output piped to a pager fits the terminal the command was typed
// at, read from stderr, or from stdin when stderr is redirected.
// PREVENTS: `ze thanks | more` printing 700-column rows, and a file or a
// process with no terminal being given a width it does not have.
func TestScreenWidth(t *testing.T) {
	master, terminal, err := pty.Open()
	if err != nil {
		t.Fatalf("open pty: %v", err)
	}
	defer master.Close()   //nolint:errcheck // test cleanup
	defer terminal.Close() //nolint:errcheck // test cleanup
	if err := pty.Setsize(terminal, &pty.Winsize{Rows: 40, Cols: 97}); err != nil {
		t.Fatalf("set pty size: %v", err)
	}
	reader, pipe, err := os.Pipe()
	if err != nil {
		t.Fatalf("open pipe: %v", err)
	}
	defer reader.Close() //nolint:errcheck // test cleanup
	defer pipe.Close()   //nolint:errcheck // test cleanup
	file, err := os.Create(filepath.Join(t.TempDir(), "answer"))
	if err != nil {
		t.Fatalf("create file: %v", err)
	}
	defer file.Close() //nolint:errcheck // test cleanup

	for _, tc := range []struct {
		name                  string
		stdin, stdout, stderr *os.File
		width                 int
		known                 bool
	}{
		{"stdout is the terminal", file, terminal, file, 97, true},
		{"piped, stderr is the terminal", file, pipe, terminal, 97, true},
		{"piped, only stdin is the terminal", terminal, pipe, file, 97, true},
		{"piped with no terminal", file, pipe, pipe, 0, false},
		{"redirected to a file at a terminal", terminal, file, terminal, 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			swapStandardFiles(t, tc.stdin, tc.stdout, tc.stderr)
			width, known := ScreenWidth()
			if width != tc.width || known != tc.known {
				t.Fatalf("ScreenWidth() = (%d, %v), want (%d, %v)", width, known, tc.width, tc.known)
			}
		})
	}
}
