// Design: docs/architecture/config/syntax.md -- `ze config edit -f` of a name the store holds
// Related: cmd_rollback_parity_test.go -- importedTwiceFolder, readStoredRouter

package cli

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/core/opererr"
)

// fileModeEmptyStdin replaces os.Stdin with a pipe whose writer is closed, so
// the create prompt of file mode reads the end of its input at once and
// declines rather than waiting on the test's terminal.
func fileModeEmptyStdin(t *testing.T) {
	t.Helper()
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	saved := os.Stdin
	os.Stdin = reader
	t.Cleanup(func() {
		os.Stdin = saved
		reader.Close() //nolint:errcheck // Test pipe cleanup.
	})
}

// TestEditFileModeRefusesStoredConfigWithNoFileOnDisk proves file mode
// refuses a name the folder's store holds as a stored config, before it
// offers to create a loose file of that name.
//
// VALIDATES: `ze config edit -f <folder>/router.conf`, where the store holds
// router.conf as a stored config and no file of that name is on disk, exits 2
// with the operator error whose fix is `ze config edit <folder>/router.conf`,
// asks nothing, and leaves the stored config, its history and the folder as
// they were.
// PREVENTS: file mode offering to create a loose router.conf whose saves the
// store would record in the stored config's rollback history, while the
// config `ze start` boots stays unchanged.
func TestEditFileModeRefusesStoredConfigWithNoFileOnDisk(t *testing.T) {
	folder, _ := importedTwiceFolder(t)
	path := filepath.Join(folder, "router.conf")
	activeBefore, _, revisionsBefore := readStoredRouter(t, folder)
	fileModeEmptyStdin(t)

	code, stderr := captureStderr(t, func() int { return cmdEditWithStorage(nil, []string{"-f", path}) })
	if code != exitError {
		t.Fatalf("exit code = %d, want %d: %s", code, exitError, stderr)
	}
	if !strings.Contains(stderr, path+" is a stored config, not a loose file") {
		t.Fatalf("stderr does not name the stored config: %q", stderr)
	}
	if !strings.HasSuffix(strings.TrimSpace(stderr), "fix: ze config edit "+path) {
		t.Fatalf("stderr does not end with the session-mode fix: %q", stderr)
	}
	if strings.Contains(stderr, "create it?") {
		t.Fatalf("file mode offered to create a loose file of a stored name: %q", stderr)
	}
	activeAfter, _, revisionsAfter := readStoredRouter(t, folder)
	if activeAfter != activeBefore {
		t.Fatalf("active config changed from %q to %q", activeBefore, activeAfter)
	}
	if revisionsAfter != revisionsBefore {
		t.Fatalf("history holds %d revisions, want the %d it held", revisionsAfter, revisionsBefore)
	}
	if _, err := os.Stat(path); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("the refusal left a file on disk: %v", err)
	}
}

// TestFileModeRefusesStoredConfigBesideSameNamedFile proves a file of the same
// name on disk does not turn a stored config into a loose file for file mode.
//
// It calls the check cmdEditWithStorage runs first: past that check the
// command opens the interactive editor, which a unit test cannot drive. The
// binary route is test/parse/cli-config-edit-f-stored-name.ci.
//
// VALIDATES: the check answers an operator error whose fix is
// `ze config edit <folder>/router.conf`, and the file on disk keeps its bytes.
// PREVENTS: the editor opening on the file, whose every save the store records
// as a revision of the stored config.
func TestFileModeRefusesStoredConfigBesideSameNamedFile(t *testing.T) {
	folder, _ := importedTwiceFolder(t)
	path := filepath.Join(folder, "router.conf")
	const loose = "# a loose file beside the stored config\n"
	if err := os.WriteFile(path, []byte(loose), 0o600); err != nil {
		t.Fatal(err)
	}

	err := refuseFileModeStoredConfig(path)
	refusal, ok := errors.AsType[*opererr.Error](err)
	if !ok {
		t.Fatalf("check answered %v, want an operator error", err)
	}
	if refusal.Fix() != "ze config edit "+path {
		t.Fatalf("fix = %q, want %q", refusal.Fix(), "ze config edit "+path)
	}
	disk, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(disk) != loose {
		t.Fatalf("the file on disk was rewritten to %q", disk)
	}
}

// TestFileModeAllowsLooseNames proves the check lets every loose name through:
// a folder with no store, a loose file whose history alone the store keeps,
// and a loose file beside another stored config.
//
// VALIDATES: refuseFileModeStoredConfig answers nil for each.
// PREVENTS: file mode refusing the loose files it exists to edit.
func TestFileModeAllowsLooseNames(t *testing.T) {
	for _, tc := range []struct {
		name   string
		folder func(t *testing.T) string
		file   string
	}{
		{"folder with no store", func(t *testing.T) string { return t.TempDir() }, "router.conf"},
		{"history only", looseHistoryFolder, "router.conf"},
		{"beside another stored config", func(t *testing.T) string {
			folder, _ := importedTwiceFolder(t)
			return folder
		}, "other.conf"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(tc.folder(t), tc.file)
			if err := os.WriteFile(path, []byte(validConfig), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := refuseFileModeStoredConfig(path); err != nil {
				t.Fatalf("check refused a loose name: %v", err)
			}
		})
	}
}

// TestEditFileModeOffersToCreateALooseName proves a name the store does not
// hold reaches file mode's create prompt in a folder whose store holds another
// stored config.
//
// VALIDATES: `ze config edit -f <folder>/other.conf`, with no such file and the
// prompt declined, exits 2 after asking `create it?`, with no stored-config
// refusal.
// PREVENTS: the stored-name check refusing every name in a folder with a store.
func TestEditFileModeOffersToCreateALooseName(t *testing.T) {
	folder, _ := importedTwiceFolder(t)
	path := filepath.Join(folder, "other.conf")
	fileModeEmptyStdin(t)

	code, stderr := captureStderr(t, func() int { return cmdEditWithStorage(nil, []string{"-f", path}) })
	if code != exitError {
		t.Fatalf("exit code = %d, want %d: %s", code, exitError, stderr)
	}
	if !strings.Contains(stderr, "create it?") {
		t.Fatalf("file mode did not offer to create the loose file: %q", stderr)
	}
	if strings.Contains(stderr, "stored config") {
		t.Fatalf("file mode refused a loose name as a stored config: %q", stderr)
	}
}

// looseHistoryFolder answers a folder whose store keeps a revision of
// router.conf, as an offline loose-file save records one, with neither the
// active pointer nor the file key that make a stored config.
func looseHistoryFolder(t *testing.T) string {
	t.Helper()
	folder := t.TempDir()
	store, err := storage.Create(folder)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.WriteVersion("router.conf", []byte(validConfig), time.Now()); err != nil {
		t.Fatal(err)
	}
	pointed, err := storage.HasActivePointer(store, "router.conf")
	if err != nil {
		t.Fatal(err)
	}
	if pointed {
		t.Fatal("positive control: a bare revision wrote the active pointer")
	}
	if store.Exists("router.conf") {
		t.Fatal("positive control: a bare revision wrote the file key")
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	return folder
}
