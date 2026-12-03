// Design: docs/architecture/pki/pki-store.md -- configured CA directory inspection and publication.

//go:build linux || darwin || freebsd

package pki

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/pkg/zefs"
)

// VALIDATES: initial activation creates private, persistent material under the selected path.
// PREVENTS: concurrent starts selecting different issuers or inspection writing either half.
func TestLocalCADirectoryLifecycle(t *testing.T) {
	t.Chdir(t.TempDir())
	path := filepath.Join(t.TempDir(), "ca")
	source := testParseLocalCA(t, "location", path)
	empty, err := source.Inspect(nil)
	if err != nil {
		t.Fatal(err)
	}
	if empty.Root() != nil || empty.Ephemeral() {
		t.Fatal("a missing directory should need persistent generation")
	}
	if _, err := os.Stat(path); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("inspection changed the directory: %v", err)
	}
	var roots [3]*Root
	var failures [3]error
	var activation sync.WaitGroup
	for i := range roots {
		activation.Go(func() { roots[i], failures[i] = empty.Activate() })
	}
	activation.Wait()
	for i, err := range failures {
		if err != nil {
			t.Fatalf("activation %d: %v", i, err)
		}
		if !bytes.Equal(roots[0].Certificate().Raw, roots[i].Certificate().Raw) {
			t.Fatalf("activation %d selected a different CA", i)
		}
	}
	for name, permissions := range map[string]fs.FileMode{path: 0o700,
		filepath.Join(path, localCACertFile): 0o600, filepath.Join(path, localCAKeyFile): 0o600} {
		info, err := os.Stat(name)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != permissions {
			t.Errorf("%s has mode %o, want %o", name, info.Mode().Perm(), permissions)
		}
	}
	loaded, err := source.Inspect(nil)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(roots[0].Certificate().Raw, loaded.Root().Certificate().Raw) {
		t.Fatal("inspection did not read back the published CA")
	}
	if _, err := loaded.Root().IssueLeaf("listener", []string{"127.0.0.1"}); err != nil {
		t.Fatal(err)
	}
}

// VALIDATES: an empty target needs write access even when the startup account
// can search and read it. A complete pair is usable through the same path.
func TestLocalCADirectoryInitialGenerationNeedsWriteAccess(t *testing.T) {
	path, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	cert, key := testLocalCAPair(t, testLocalCATemplate())
	certPath := filepath.Join(path, localCACertFile)
	keyPath := filepath.Join(path, localCAKeyFile)
	if err := os.WriteFile(certPath, cert, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(keyPath, key, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0o500); err != nil {
		t.Fatal(err)
	}
	root, present, err := inspectLocalCADirectory(path)
	if err != nil || root == nil || !present {
		t.Fatalf("complete pair requires generation access: %v", err)
	}
	if os.Geteuid() == 0 {
		return // The root account can create entries in an owner read-only directory.
	}
	if err := os.Chmod(path, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(certPath); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(keyPath); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0o500); err != nil {
		t.Fatal(err)
	}
	for _, target := range []string{path, filepath.Join(path, "missing", "nested")} {
		if _, present, err := inspectLocalCADirectory(target); present || !errors.Is(err, fs.ErrPermission) {
			t.Fatalf("read-only path %s was eligible for generation: %v", target, err)
		}
	}
}

// VALIDATES: publication is non-replacing and partial material needs repair.
// PREVENTS: silently losing the remaining trusted CA material on retry.
func TestLocalCAPartialPublicationPreservesSurvivor(t *testing.T) {
	path := testPrivateLocalCADir(t)
	source := testParseLocalCA(t, "location", path)
	empty, err := source.Inspect(nil)
	if err != nil {
		t.Fatal(err)
	}
	directory, err := zefs.OpenDirectory(path, false)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = directory.Close() })
	cert, key := testLocalCAPair(t, testLocalCATemplate())
	if err := lockLocalCADirectory(directory, unix.LOCK_EX); err != nil {
		t.Fatal(err)
	}
	if err := publishLocalCAFile(directory, localCACertFile, cert); err != nil {
		t.Fatal(err)
	}
	if err := publishLocalCAFile(directory, localCACertFile, key); !errors.Is(err, fs.ErrExist) {
		t.Fatalf("existing CA certificate was not protected: %v", err)
	}
	if err := directory.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := empty.Activate(); !errors.Is(err, fs.ErrNotExist) || !strings.Contains(err.Error(), localCAKeyFile) {
		t.Fatalf("activation did not identify the missing key: %v", err)
	}
	certPath := filepath.Join(path, localCACertFile)
	if after, err := os.ReadFile(certPath); err != nil || !bytes.Equal(cert, after) {
		t.Fatalf("the surviving trusted certificate changed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(path, localCAKeyFile)); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("activation created a replacement key: %v", err)
	}
}

// VALIDATES: the source accepts only a bounded regular pair owned by the boot account.
// PREVENTS: a link, FIFO, oversized file or permissive mode being read as CA material.
func TestLocalCADirectoryRejectsUnsafeFiles(t *testing.T) {
	cert, key := testLocalCAPair(t, testLocalCATemplate())
	for _, tc := range []struct {
		name    string
		reason  string
		keyNode func(path string) error
	}{
		{name: "link", reason: "symbolic link", keyNode: func(path string) error {
			return os.Symlink("missing-target", path)
		}},
		{name: "FIFO", reason: "unsafe local CA node", keyNode: func(path string) error {
			return unix.Mkfifo(path, 0o600)
		}},
		{name: "group-readable key", reason: "unsafe local CA permissions", keyNode: func(path string) error {
			if err := os.WriteFile(path, key, 0o600); err != nil {
				return err
			}
			return os.Chmod(path, 0o640)
		}},
		{name: "oversized key", reason: "exceeds the 1 MiB CA file limit", keyNode: func(path string) error {
			return os.WriteFile(path, make([]byte, localCAMaterialMax+1), 0o600)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := testPrivateLocalCADir(t)
			if err := os.WriteFile(filepath.Join(path, localCACertFile), cert, 0o600); err != nil {
				t.Fatal(err)
			}
			if err := tc.keyNode(filepath.Join(path, localCAKeyFile)); err != nil {
				t.Fatal(err)
			}
			source := testParseLocalCA(t, "location", path)
			if _, err := source.Inspect(nil); err == nil || errors.Is(err, fs.ErrNotExist) || !strings.Contains(err.Error(), tc.reason) {
				t.Fatalf("unsafe file should refuse inspection with %q: %v", tc.reason, err)
			}
		})
	}
}

func testPrivateLocalCADir(t *testing.T) string {
	t.Helper()
	path, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0o700); err != nil {
		t.Fatal(err)
	}
	return path
}

// VALIDATES: a profile error on a configured directory preserves both the
// source name and its typed validity evidence for boot and doctor.
func TestLocalCADirectoryProfileRefusalNamesSource(t *testing.T) {
	path := testPrivateLocalCADir(t)
	template := testLocalCATemplate()
	template.NotAfter = template.NotBefore.Add(time.Minute)
	cert, key := testLocalCAPair(t, template)
	if err := os.WriteFile(filepath.Join(path, localCACertFile), cert, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(path, localCAKeyFile), key, 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := testParseLocalCA(t, "location", path).Inspect(nil)
	if _, ok := errors.AsType[*localCAValidityError](err); !ok {
		t.Fatalf("directory error lost the CA validity reason: %v", err)
	}
	if strings.Count(err.Error(), path) != 1 {
		t.Fatalf("directory error must name the source once: %v", err)
	}
}

// VALIDATES: historical checks refuse a linked ancestor and any entry at a retired name.
// PREVENTS: a broken or substituted loose path allowing automatic generation.
func TestLocalCALegacyUnsafeNames(t *testing.T) {
	for _, tc := range []struct {
		entry  string
		parent string
	}{
		{entry: "meta"},
		{entry: "meta/ca", parent: "meta"},
		{entry: "meta/ca/cert", parent: "meta/ca"},
	} {
		t.Run(tc.entry, func(t *testing.T) {
			t.Chdir(t.TempDir())
			if tc.parent != "" {
				if err := os.MkdirAll(tc.parent, 0o700); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.Symlink("missing-target", tc.entry); err != nil {
				t.Fatal(err)
			}
			if err := CheckLegacyLocalCA(); !errors.Is(err, ErrLegacyLocalCA) || !strings.Contains(err.Error(), tc.entry) {
				t.Fatalf("did not refuse unsafe historical path %s: %v", tc.entry, err)
			}
		})
	}
}
