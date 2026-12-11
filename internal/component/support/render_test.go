package support

import (
	"io"
	"os"
	"testing"
)

// renderArchivePathTo runs Render for an archive answer with os.Stdout set to
// out, and answers its exit code.
func renderArchivePathTo(t *testing.T, out *os.File, archivePath string) int {
	t.Helper()
	var answer ArchiveAnswer
	answer.ArchivePath = archivePath
	saved := os.Stdout
	os.Stdout = out
	defer func() { os.Stdout = saved }()
	return Render("request support archive", answer)
}

// TestRenderWritesTheArchivePath asks whether `ze request support archive`,
// with no chain typed, prints the archive's path on one line and answers 0.
//
// VALIDATES: Render writes the path through command.WriteAnswer, ending it
// with one newline.
// PREVENTS: the path printed with no line end, or twice ended.
func TestRenderWritesTheArchivePath(t *testing.T) {
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	code := renderArchivePathTo(t, writer, "/var/tmp/ze-support-host.tar.gz")
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	printed, err := io.ReadAll(reader)
	if err != nil {
		t.Fatal(err)
	}
	if code != 0 {
		t.Errorf("exit %d, want 0", code)
	}
	if got, want := string(printed), "/var/tmp/ze-support-host.tar.gz\n"; got != want {
		t.Errorf("printed %q, want %q", got, want)
	}
}

// TestRenderRefusesAFailedPathWrite asks whether `ze request support archive`
// answers exit 1 when the archive's path does not reach stdout.
//
// VALIDATES: Render answers 1 when stdout refuses the write, as
// command.WriteAnswer does for every other local answer (which also reports
// the failure on stderr).
// PREVENTS: a stdout that is gone reported as success, the archive's path
// never printed and the write error dropped.
func TestRenderRefusesAFailedPathWrite(t *testing.T) {
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := reader.Close(); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	if code := renderArchivePathTo(t, writer, "/var/tmp/ze-support-host.tar.gz"); code != 1 {
		t.Errorf("exit %d on a closed stdout, want 1", code)
	}
}
