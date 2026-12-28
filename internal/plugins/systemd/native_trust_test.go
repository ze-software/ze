// Design: docs/architecture/cli/plugin-modes.md -- trusted versioned service executables.

package systemd

import (
	"io/fs"
	"os"
	"strings"
	"testing"
)

type trustDirEntry struct {
	name  string
	isDir bool
}

func (e trustDirEntry) Name() string { return e.name }
func (e trustDirEntry) IsDir() bool  { return e.isDir }
func (e trustDirEntry) Type() fs.FileMode {
	if e.isDir {
		return os.ModeDir
	}
	return 0
}
func (e trustDirEntry) Info() (fs.FileInfo, error) {
	mode := fs.FileMode(0o755)
	if e.isDir {
		mode |= os.ModeDir
	}
	return fakeFileInfo{name: e.name, mode: mode}, nil
}

func versionedTrustFixture() *fakeServiceOps {
	fake := newFakeServiceOps()
	fake.files["/usr/local/bin/ze"] = "#!/bin/sh\n"
	fake.files["/usr/local/lib"] = ""
	fake.files["/usr/local/lib/ze"] = ""
	fake.files["/usr/local/lib/ze/26.49.41"] = ""
	fake.files["/usr/local/lib/ze/26.49.41/ze"] = "binary"
	fake.statModes["/usr/local/bin/ze"] = 0o755
	fake.statModes["/usr/local/lib"] = os.ModeDir | 0o755
	fake.statModes["/usr/local/lib/ze"] = os.ModeDir | 0o755
	fake.statModes["/usr/local/lib/ze/26.49.41"] = os.ModeDir | 0o755
	fake.statModes["/usr/local/lib/ze/26.49.41/ze"] = 0o755
	fake.directories["/usr/local/lib/ze"] = []os.DirEntry{
		trustDirEntry{name: "26.49.41", isDir: true},
	}
	return fake
}

// TestTrustedExecutableVersionDirectory verifies Q-4 (a) and AC-49: under
// <prefix>/lib/ze both root and the ze service user are accepted with no
// group/other write bits and no symlinks, while any other owner, any group/other
// write bit, any symlink, or a non-root launcher or ancestor above Ze home is
// refused naming the path and owner.
//
// VALIDATES: spec-release-build AC-49 and Q-4 (a).
// PREVENTS: refusing ze-owned version directories installed by auto-apply, or
// accepting third-party-owned, group-writable, or symlinked version directories.
func TestTrustedExecutableVersionDirectory(t *testing.T) {
	const zeUID uint32 = 999
	const otherUID uint32 = 1000

	t.Run("accepts root-owned version directory", func(t *testing.T) {
		fake := versionedTrustFixture()
		rt, _, _ := newTestRuntime(fake)
		if err := (nativeService{rt: rt}).trustedExecutable("/usr/local/bin/ze"); err != nil {
			t.Fatalf("root-owned version directory refused: %v", err)
		}
	})

	t.Run("accepts ze-owned Ze home and version directory", func(t *testing.T) {
		fake := versionedTrustFixture()
		fake.statUIDs["/usr/local/lib/ze"] = zeUID
		fake.statUIDs["/usr/local/lib/ze/26.49.41"] = zeUID
		fake.statUIDs["/usr/local/lib/ze/26.49.41/ze"] = zeUID
		rt, _, _ := newTestRuntime(fake)
		if err := (nativeService{rt: rt}).trustedExecutable("/usr/local/bin/ze"); err != nil {
			t.Fatalf("ze-owned version directory refused: %v", err)
		}
	})

	refusals := []struct {
		name     string
		mutate   func(*fakeServiceOps)
		wantPath string
		wantText string
	}{
		{
			name: "other user owns version directory",
			mutate: func(f *fakeServiceOps) {
				f.statUIDs["/usr/local/lib/ze/26.49.41"] = otherUID
			},
			wantPath: "/usr/local/lib/ze/26.49.41",
			wantText: "1000",
		},
		{
			name: "other user owns version binary",
			mutate: func(f *fakeServiceOps) {
				f.statUIDs["/usr/local/lib/ze/26.49.41/ze"] = otherUID
			},
			wantPath: "/usr/local/lib/ze/26.49.41/ze",
			wantText: "1000",
		},
		{
			name: "group-writable version directory",
			mutate: func(f *fakeServiceOps) {
				f.statUIDs["/usr/local/lib/ze/26.49.41"] = zeUID
				f.statModes["/usr/local/lib/ze/26.49.41"] = os.ModeDir | 0o775
			},
			wantPath: "/usr/local/lib/ze/26.49.41",
			wantText: "writable",
		},
		{
			name: "world-writable Ze home",
			mutate: func(f *fakeServiceOps) {
				f.statUIDs["/usr/local/lib/ze"] = zeUID
				f.statModes["/usr/local/lib/ze"] = os.ModeDir | 0o757
			},
			wantPath: "/usr/local/lib/ze",
			wantText: "writable",
		},
		{
			name: "symlink version directory",
			mutate: func(f *fakeServiceOps) {
				f.statModes["/usr/local/lib/ze/26.49.41"] = os.ModeSymlink | 0o777
			},
			wantPath: "/usr/local/lib/ze/26.49.41",
			wantText: "symbolic link",
		},
		{
			name: "symlink launcher",
			mutate: func(f *fakeServiceOps) {
				f.statModes["/usr/local/bin/ze"] = os.ModeSymlink | 0o777
			},
			wantPath: "/usr/local/bin/ze",
			wantText: "symbolic link",
		},
		{
			name: "ze owns launcher must be refused",
			mutate: func(f *fakeServiceOps) {
				f.statUIDs["/usr/local/bin/ze"] = zeUID
			},
			wantPath: "/usr/local/bin/ze",
			wantText: "999",
		},
		{
			name: "ze owns directory above Ze home must be refused",
			mutate: func(f *fakeServiceOps) {
				f.statUIDs["/usr/local/lib"] = zeUID
			},
			wantPath: "/usr/local/lib",
			wantText: "999",
		},
	}

	for _, tc := range refusals {
		t.Run(tc.name, func(t *testing.T) {
			fake := versionedTrustFixture()
			tc.mutate(fake)
			rt, _, _ := newTestRuntime(fake)
			err := (nativeService{rt: rt}).trustedExecutable("/usr/local/bin/ze")
			if err == nil {
				t.Fatalf("%s: expected refusal, got nil", tc.name)
			}
			if !strings.Contains(err.Error(), tc.wantPath) {
				t.Errorf("error %q does not name path %q", err.Error(), tc.wantPath)
			}
			if !strings.Contains(err.Error(), tc.wantText) {
				t.Errorf("error %q does not contain %q", err.Error(), tc.wantText)
			}
		})
	}
}

// TestPackageTrustAcceptsServiceOwnedRuntime verifies AC-37: a package install
// under /usr passes verifyRootOwnedPackageInstall when /usr/lib/ze/<release>/vpp
// is owned by user ze, while still refusing root-level binaries or version
// directories owned by user ze.
func TestPackageTrustAcceptsServiceOwnedRuntime(t *testing.T) {
	const zeUID uint32 = 999
	newPkgFixture := func() *fakeServiceOps {
		fake := newFakeServiceOps()
		fake.files["/usr/bin"] = ""
		fake.files["/usr/bin/ze"] = "#!/bin/sh\n"
		fake.files["/usr/lib"] = ""
		fake.files["/usr/lib/ze"] = ""
		fake.files["/usr/lib/ze/26.50.31"] = ""
		fake.files["/usr/lib/ze/26.50.31/ze"] = "binary"
		fake.files["/usr/lib/ze/26.50.31/vpp"] = ""
		fake.statModes["/usr/bin"] = os.ModeDir | 0o755
		fake.statModes["/usr/bin/ze"] = 0o755
		fake.statModes["/usr/lib"] = os.ModeDir | 0o755
		fake.statModes["/usr/lib/ze"] = os.ModeDir | 0o755
		fake.statModes["/usr/lib/ze/26.50.31"] = os.ModeDir | 0o755
		fake.statModes["/usr/lib/ze/26.50.31/ze"] = 0o755
		fake.statModes["/usr/lib/ze/26.50.31/vpp"] = os.ModeDir | 0o755
		fake.directories["/usr/lib/ze"] = []os.DirEntry{
			trustDirEntry{name: "26.50.31", isDir: true},
		}
		return fake
	}

	fake := newPkgFixture()
	fake.statUIDs["/usr/lib/ze/26.50.31/vpp"] = zeUID
	rt, _, _ := newTestRuntime(fake)
	if err := (nativeService{rt: rt}).verifyRootOwnedPackageInstall("/usr/bin/ze"); err != nil {
		t.Fatalf("ze-owned vpp/ subdir caused package trust refusal: %v", err)
	}

	for _, ownedByZe := range []string{"/usr/lib/ze/26.50.31", "/usr/lib/ze/26.50.31/ze"} {
		bad := newPkgFixture()
		bad.statUIDs["/usr/lib/ze/26.50.31/vpp"] = zeUID
		bad.statUIDs[ownedByZe] = zeUID
		badRT, _, _ := newTestRuntime(bad)
		if err := (nativeService{rt: badRT}).verifyRootOwnedPackageInstall("/usr/bin/ze"); err == nil {
			t.Errorf("ze-owned %s was admitted by verifyRootOwnedPackageInstall", ownedByZe)
		}
	}
}
