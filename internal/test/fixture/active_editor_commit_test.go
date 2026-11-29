package fixture

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/config/storage"
)

// TestActiveEditorCommitReadsRefusalBeforePublication fills the output pipe
// before the editor can write its refusal and close. The active router-id
// never changes. Waiting for publication before reading would leave the
// writer blocked, losing both the refusal and the reason publication failed.
func TestActiveEditorCommitReadsRefusalBeforePublication(t *testing.T) {
	root := t.TempDir()
	t.Setenv(envConfigDirDotted, root)
	terminal, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	const refused = "commit failed: router-id refused\n"
	screen := strings.Repeat("editor redraw\n", 1<<17) + refused
	written := make(chan error, 1)
	go func() {
		_, err := io.WriteString(writer, screen)
		written <- errors.Join(err, writer.Close())
	}()

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	tail, err := waitForActiveEditorCommit04(ctx, terminal, filepath.Join(root, "cli-commit.conf"))
	_ = terminal.Close() //nolint:errcheck // also releases a blocked writer on failure
	if writeErr := <-written; writeErr != nil {
		t.Fatalf("editor could not write its refusal: %v", writeErr)
	}
	if !errors.Is(err, io.EOF) || !strings.Contains(err.Error(), "editor did not publish committed router-id") {
		t.Fatalf("missing terminal closure or publication failure: %v", err)
	}
	if tail != screen {
		t.Fatalf("captured %d of %d bytes, ends with refusal: %t", len(tail), len(screen), strings.HasSuffix(tail, refused))
	}
}

// TestActiveEditorCommitNeedsNewReloadedScreen proves that a published route
// and a completion seen before this command cannot release quit. The new
// command's own incomplete status must appear in the failure transcript.
func TestActiveEditorCommitNeedsNewReloadedScreen(t *testing.T) {
	path, publish := stageEditorRouterID(t)
	if err := publish(); err != nil {
		t.Fatal(err)
	}
	terminal, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer terminal.Close() //nolint:errcheck // test teardown
	defer writer.Close()   //nolint:errcheck // test teardown
	const complete = "Session committed: 1 change(s) applied and reloaded"
	if _, err := io.WriteString(writer, complete); err != nil {
		t.Fatal(err)
	}
	if _, err := readPTYUntilContext04(t.Context(), terminal, nil, false, complete); err != nil {
		t.Fatal(err)
	}
	const partial = "Session committed: 1 change(s) applied"
	if _, err := io.WriteString(writer, partial); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	tail, err := waitForActiveEditorCommit04(ctx, terminal, path)
	if !errors.Is(err, context.DeadlineExceeded) || !strings.Contains(err.Error(), "router-id published but editor did not show") || tail != partial {
		t.Fatalf("published router-id without a new reload completion: error=%v, terminal=%q", err, tail)
	}
}

// TestActiveEditorCommitKeepsCompletionReadBeforePublication forces the
// reader to consume the completion to free enough pipe space for the writer
// to publish. The editor never repeats that status.
func TestActiveEditorCommitKeepsCompletionReadBeforePublication(t *testing.T) {
	path, publish := stageEditorRouterID(t)
	terminal, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer writer.Close() //nolint:errcheck // test teardown
	const complete = "Session committed: 1 change(s) applied and reloaded"
	published := make(chan error, 1)
	go func() {
		_, err := io.WriteString(writer, complete+"\n"+strings.Repeat("editor redraw\n", 1<<17))
		if err == nil {
			err = publish()
		}
		published <- err
	}()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	tail, err := waitForActiveEditorCommit04(ctx, terminal, path)
	_ = terminal.Close() //nolint:errcheck // releases the writer if the reader failed
	if publishErr := <-published; publishErr != nil {
		t.Fatal(publishErr)
	}
	if err != nil || !strings.HasPrefix(tail, complete) {
		t.Fatalf("completion consumed while waiting for the router-id: error=%v, captured %d bytes", err, len(tail))
	}
}

func stageEditorRouterID(t *testing.T) (string, func() error) {
	t.Helper()
	root := t.TempDir()
	for key, value := range daemonOverrides(root) {
		t.Setenv(key, value)
	}
	tree, err := createDaemonStore(os.Environ(), root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tree.Close() })
	const name = "cli-commit.conf"
	if _, err := storage.WriteCandidateVersion(tree, name, []byte("bgp { router-id "+editorRouterID+"; }"), time.Now()); err != nil {
		t.Fatal(err)
	}
	return filepath.Join(root, name), func() error { return storage.PromoteCandidate(tree, name) }
}
