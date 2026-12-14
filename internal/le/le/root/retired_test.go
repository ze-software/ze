// VALIDATES: the `spec` namespace against the registry le really composes: a
// bare `le spec` lists its members, and a word that names none is refused as a
// namespace non-member.
// PREVENTS: a namespace token that runs nothing and answers nothing, or one
// that accepts a word no member holds.
//
// This file is an external test package so it can link internal/le, the
// composition root, which imports leroot and every area. The package's own
// tests register probes and see no area.
package leroot_test

import (
	"os"
	"strings"
	"testing"

	_ "github.com/ze-software/ze/internal/le"
	leroot "github.com/ze-software/ze/internal/le/le/root"
)

// streams runs fn with stdout and stderr redirected, and answers both. Each
// pipe is drained on its own goroutine, so a page longer than the pipe buffer
// cannot block the writer.
func streams(t *testing.T, fn func()) (stdout, stderr string) {
	t.Helper()
	drain := func(target **os.File) (func() string, func()) {
		read, write, err := os.Pipe()
		if err != nil {
			t.Fatalf("open a pipe: %v", err)
		}
		saved := *target
		*target = write
		done := make(chan string, 1)
		go func() {
			var sb strings.Builder
			buf := make([]byte, 4096)
			for {
				n, readErr := read.Read(buf)
				sb.Write(buf[:n]) //nolint:errcheck // strings.Builder never fails
				if readErr != nil {
					break
				}
			}
			done <- sb.String()
		}()
		restore := func() { *target = saved }
		collect := func() string {
			write.Close() //nolint:errcheck // closing our own pipe end
			text := <-done
			read.Close() //nolint:errcheck // closing our own pipe end
			return text
		}
		return collect, restore
	}
	collectOut, restoreOut := drain(&os.Stdout)
	collectErr, restoreErr := drain(&os.Stderr)
	fn()
	restoreOut()
	restoreErr()
	return collectOut(), collectErr()
}

// TestSpecIsANamespace pins the `spec` namespace: the bare `le spec` asks what
// the namespace holds (AC-31), and a word that names no member is refused.
func TestSpecIsANamespace(t *testing.T) {
	code := 0
	stdout, stderr := streams(t, func() { code = leroot.Dispatch("le", []string{"spec"}) })
	if code != 0 {
		t.Errorf("bare `le spec` answered %d, want 0: a namespace token is a question", code)
	}
	listing := stdout + stderr
	for _, member := range []string{"claim", "current", "release", "state", "review", "wip", "model", "status", "roadmap", "citation", "journal"} {
		if !strings.Contains(listing, member) {
			t.Errorf("bare `le spec` does not list the member %q:\n%s", member, listing)
		}
	}

	_, stderr = streams(t, func() { code = leroot.Dispatch("le", []string{"spec", "nope"}) })
	// A namespace non-member is a usage error (D-Q8): 2.
	if code != 2 {
		t.Errorf("`le spec nope` answered %d, want 2", code)
	}
	if !strings.Contains(stderr, "is a namespace") {
		t.Errorf("`le spec nope` was not refused as a namespace member:\n%s", stderr)
	}
}
