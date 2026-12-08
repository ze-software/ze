// Design: docs/guide/config-editor.md -- offline set, deactivate and activate of a stored config
// Related: cmd_rollback_parity_test.go -- the same stored-or-loose decision for rollback

package cli

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/config/confirm"
	"github.com/ze-software/ze/internal/component/config/storage"
)

// storedRouterID is the router-id the tests below set, absent from validConfig
// and from importedTwiceFolder's replacement.
const storedRouterID = "203.0.113.9"

// importedOnceFolder builds what `ze config import router.conf` leaves: a
// folder whose store holds router.conf as the file the import wrote, with no
// active version yet and no file of that name in the folder. The store is
// closed, so the command under test opens it as the binary does.
func importedOnceFolder(t *testing.T) string {
	t.Helper()
	folder := t.TempDir()
	store, err := storage.Create(folder)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.WriteFile("router.conf", []byte(validConfig), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	return folder
}

// storedRouterPointed reopens folder's store read-only and answers whether
// router.conf has an active version.
func storedRouterPointed(t *testing.T, folder string) bool {
	t.Helper()
	store, err := storage.OpenReadOnly(folder, folder)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close() //nolint:errcheck // Read-only inspection.
	pointed, err := storage.HasActivePointer(store, "router.conf")
	if err != nil {
		t.Fatal(err)
	}
	return pointed
}

// TestConfigSetOfStoredConfigWithNoFileOnDisk proves the binary's route (no
// injected store) sets a value in a config only the store holds.
//
// VALIDATES: `ze config set <folder>/router.conf bgp router-id <id>` exits 0,
// publishes the edit as the active version (the pointer now exists) and the
// file mirror, records two revisions, and writes no file into the folder.
// PREVENTS: the stored config read as a loose file and refused with "cannot
// read config file".
func TestConfigSetOfStoredConfigWithNoFileOnDisk(t *testing.T) {
	folder := importedOnceFolder(t)
	path := filepath.Join(folder, "router.conf")
	if storedRouterPointed(t, folder) {
		t.Fatal("positive control: a single import already wrote an active version")
	}

	code, _, stderr := captureBlobStdio(t, func() int {
		return cmdSet([]string{path, "bgp", "router-id", storedRouterID})
	})
	if code != exitOK {
		t.Fatalf("set of a stored config refused: %d: %s", code, stderr)
	}
	if !storedRouterPointed(t, folder) {
		t.Fatal("set did not publish an active version of the stored config")
	}
	active, mirror, revisions := readStoredRouter(t, folder)
	if !strings.Contains(active, "router-id "+storedRouterID) {
		t.Fatalf("active config lost the set value:\n%s", active)
	}
	if mirror != active {
		t.Fatalf("file mirror = %q, want the active config %q", mirror, active)
	}
	if revisions != 2 {
		t.Fatalf("history holds %d revisions after the set, want 2", revisions)
	}
	if _, err := os.Stat(path); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("set of a stored config created a file on disk: %v", err)
	}
}

// TestConfigSetOfStoredConfigKeepsThePreviousAsRevision2 proves the config a
// set replaced stays in the stored history, where shell rollback finds it.
//
// VALIDATES: after the set, `ze config rollback 2 <folder>/router.conf`
// exits 0 and the active config is the imported one again.
// PREVENTS: a set that overwrites the stored config with nothing to roll
// back to.
func TestConfigSetOfStoredConfigKeepsThePreviousAsRevision2(t *testing.T) {
	folder := importedOnceFolder(t)
	path := filepath.Join(folder, "router.conf")

	code, _, stderr := captureBlobStdio(t, func() int {
		return cmdSet([]string{path, "bgp", "router-id", storedRouterID})
	})
	if code != exitOK {
		t.Fatalf("set of a stored config refused: %d: %s", code, stderr)
	}
	code, _, stderr = captureBlobStdio(t, func() int { return cmdRollback([]string{"2", path}) })
	if code != exitOK {
		t.Fatalf("rollback after the set refused: %d: %s", code, stderr)
	}
	active, _, _ := readStoredRouter(t, folder)
	if active != validConfig {
		t.Fatalf("revision 2 is not the config the set replaced:\n%s", active)
	}
}

// TestConfigSetOfStoredConfigBesideSameNamedFile proves a same-named file in
// the folder does not turn a stored config's set into a file edit.
//
// VALIDATES: the stored active version and mirror carry the set value, the
// history grows by one, and the file on disk keeps its bytes.
// PREVENTS: "set" reported while the config `ze start` boots stays as it was,
// and the loose file's edit recorded in the stored config's history.
func TestConfigSetOfStoredConfigBesideSameNamedFile(t *testing.T) {
	folder, _ := importedTwiceFolder(t)
	path := filepath.Join(folder, "router.conf")
	const loose = "# the file the first import read\n"
	if err := os.WriteFile(path, []byte(loose), 0o600); err != nil {
		t.Fatal(err)
	}

	code, _, stderr := captureBlobStdio(t, func() int {
		return cmdSet([]string{path, "bgp", "router-id", storedRouterID})
	})
	if code != exitOK {
		t.Fatalf("set of a stored config refused: %d: %s", code, stderr)
	}
	active, mirror, revisions := readStoredRouter(t, folder)
	if !strings.Contains(active, "router-id "+storedRouterID) {
		t.Fatalf("active config lost the set value:\n%s", active)
	}
	if mirror != active {
		t.Fatalf("file mirror = %q, want the active config %q", mirror, active)
	}
	if revisions != 3 {
		t.Fatalf("history holds %d revisions after the set, want 3", revisions)
	}
	disk, err := os.ReadFile(path) //nolint:gosec // test path from t.TempDir()
	if err != nil {
		t.Fatal(err)
	}
	if string(disk) != loose {
		t.Fatalf("the file on disk was rewritten to %q", disk)
	}
}

// TestConfigDeactivateOfStoredConfig proves deactivate and activate, which
// share set's editor, edit a stored config through the store.
//
// VALIDATES: deactivate of `bgp router-id` publishes an active version that
// carries `inactive: router-id`; activate then publishes one without it.
// Neither writes a file into the folder.
// PREVENTS: the two verbs refused with "cannot read config file" on a config
// only the store holds.
func TestConfigDeactivateOfStoredConfig(t *testing.T) {
	folder := importedOnceFolder(t)
	path := filepath.Join(folder, "router.conf")

	code, _, stderr := captureBlobStdio(t, func() int {
		return cmdDeactivateImpl(nil, []string{path, "bgp", "router-id"})
	})
	if code != exitOK {
		t.Fatalf("deactivate of a stored config refused: %d: %s", code, stderr)
	}
	active, _, _ := readStoredRouter(t, folder)
	if !strings.Contains(active, "inactive: router-id") {
		t.Fatalf("active config lost the deactivation:\n%s", active)
	}

	code, _, stderr = captureBlobStdio(t, func() int {
		return cmdActivateImpl(nil, []string{path, "bgp", "router-id"})
	})
	if code != exitOK {
		t.Fatalf("activate of a stored config refused: %d: %s", code, stderr)
	}
	active, _, revisions := readStoredRouter(t, folder)
	if strings.Contains(active, "inactive: router-id") {
		t.Fatalf("activate left the leaf inactive:\n%s", active)
	}
	if revisions != 3 {
		t.Fatalf("history holds %d revisions after deactivate and activate, want 3", revisions)
	}
	if _, err := os.Stat(path); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("deactivate of a stored config created a file on disk: %v", err)
	}
}

// TestConfigSetOfStoredConfigRefusesStoppedWindow proves an offline set of a
// stored config is refused while a stopped daemon's confirmed-commit window
// is recorded, as shell rollback and import are.
//
// VALIDATES: exit 2, the refusal names the window's owner and ends with
// `fix: ze start <file>`, and the active config is unchanged.
// PREVENTS: a set the daemon's next start would silently revert.
func TestConfigSetOfStoredConfigRefusesStoppedWindow(t *testing.T) {
	folder, _ := importedTwiceFolder(t)
	path := filepath.Join(folder, "router.conf")
	store, err := storage.Open(folder)
	if err != nil {
		t.Fatal(err)
	}
	before, err := storage.ReadActiveConfig(store, "router.conf")
	if err != nil {
		t.Fatal(err)
	}
	recorder := confirm.NewStoreRecorder(store, "router.conf")
	if err := recorder.Save(confirm.Pending{User: "alice", Deadline: time.Now().Add(time.Minute), Rollback: before}); err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}

	code, _, stderr := captureBlobStdio(t, func() int {
		return cmdSet([]string{path, "bgp", "router-id", storedRouterID})
	})
	if code != exitError {
		t.Fatalf("set code = %d, want %d: %s", code, exitError, stderr)
	}
	if !strings.Contains(stderr, "alice") {
		t.Fatalf("refusal lost the window owner: %s", stderr)
	}
	if !strings.HasSuffix(stderr, "\nfix: ze start "+path+"\n") {
		t.Fatalf("refusal lost the exact command that clears the window: %s", stderr)
	}
	active, _, _ := readStoredRouter(t, folder)
	if active != string(before) {
		t.Fatalf("refused set changed the active configuration:\n%s", active)
	}
}

// TestConfigSetOfStoredConfigRefusesBusyStore proves the stored route keeps
// the offline writer's refusal while another process owns the store.
//
// VALIDATES: exit 2 and the owner's config is unchanged.
// PREVENTS: a busy store read as "no store" and the set falling to the loose
// file route.
func TestConfigSetOfStoredConfigRefusesBusyStore(t *testing.T) {
	owner, folder := busyStore(t)
	if err := owner.WriteFile("router.conf", []byte(validConfig), 0o600); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(folder, "router.conf")

	code, _, stderr := captureBlobStdio(t, func() int {
		return cmdSet([]string{path, "bgp", "router-id", storedRouterID})
	})
	if code != exitError {
		t.Fatalf("set code = %d, want %d: %s", code, exitError, stderr)
	}
	data, err := owner.ReadFile("router.conf")
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != validConfig {
		t.Fatalf("refused set changed the owner's config:\n%s", data)
	}
}
