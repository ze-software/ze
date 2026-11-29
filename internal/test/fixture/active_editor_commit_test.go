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
