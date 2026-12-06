// Design: docs/features/interfaces.md -- unit tests for ze init --automatic
// Related: automatic.go -- automatic bootstrap and existing-state validation

package init

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/component/command/registry"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/resolve"
	"github.com/ze-software/ze/pkg/zefs"

	// Production builds register SSH config YANG nodes through plugin/all.
	// Package unit tests run without plugin/all and link SSH schema directly.
	_ "github.com/ze-software/ze/internal/component/ssh/yang"
)

type failingReader struct {
	err error
}

func (f failingReader) Read([]byte) (int, error) {
	return 0, f.err
}

type fakeOwnerFileInfo struct {
	os.FileInfo
	uid   uint32
	noSys bool
}

func (f fakeOwnerFileInfo) Sys() any {
	if f.noSys {
		return nil
	}
	return &syscall.Stat_t{Uid: f.uid}
}

type dirSnapshotEntry struct {
	rel     string
	isDir   bool
	mode    fs.FileMode
	modTime time.Time
	sum     [sha256.Size]byte
}

// TestInitAutomaticWiring verifies --automatic registration, help output,
// loopback-only bootstrap, bcrypt hashing, and secret non-persistence.
//
// VALIDATES: Spec AC-1: ze init --automatic registers FlagValueNone, reads 32
// random bytes, hashes with bcrypt into zefs (127.0.0.1:2222, admin), validates
// loopback config through config.ReadConfig, sets 0700/0600 permissions, and
// writes zero plaintext secret to disk or output streams.
// PREVENTS: Flag drift from register.go, claimed host NICs, or leaked plaintext
// bootstrap passwords on disk or stdout/stderr.
func TestInitAutomaticWiring(t *testing.T) {
	assertAutomaticFlagRegistered(t)

	helpCode, _, helpErr := captureAutomaticOutput(t, func() int {
		return Run([]string{"--help"})
	})
	if helpCode != 0 {
		t.Fatalf("ze init --help exit = %d, want 0 (stderr=%s)", helpCode, helpErr)
	}
	if !strings.Contains(helpErr, flagAutomatic) {
		t.Fatalf("ze init --help stderr does not document %s:\n%s", flagAutomatic, helpErr)
	}

	entropy := bytes.Repeat([]byte{0x5a}, automaticEntropyBytes)
	wantSecretB64 := base64.RawURLEncoding.EncodeToString(entropy)
	installAutomaticRandReader(t, bytes.NewReader(entropy))

	targetDir := filepath.Join(t.TempDir(), "nested", "etc-ze")
	setAutomaticConfigDir(t, targetDir)

	code, stdout, stderr := captureAutomaticOutput(t, func() int {
		return Run([]string{flagAutomatic})
	})
	if code != 0 {
		t.Fatalf("Run(--automatic) exit = %d, stderr=%s", code, stderr)
	}
	if stderr != "" {
		t.Fatalf("Run(--automatic) unexpected stderr: %s", stderr)
	}
	if !strings.Contains(stdout, targetDir) {
		t.Fatalf("stdout %q does not name target dir %q", stdout, targetDir)
	}
	if strings.Contains(stdout, wantSecretB64) {
		t.Fatal("stdout leaked encoded plaintext secret")
	}

	assertDirHasNoPlaintextSecret(t, targetDir, entropy, wantSecretB64)
	assertAutomaticStoreState(t, targetDir, wantSecretB64)

	// Pre-existing empty 0700 directory also initializes cleanly.
	emptyDir := filepath.Join(t.TempDir(), "empty-dir")
	if err := os.MkdirAll(emptyDir, 0o700); err != nil {
		t.Fatal(err)
	}
	installAutomaticRandReader(t, bytes.NewReader(entropy))
	setAutomaticConfigDir(t, emptyDir)
	code, stdout, stderr = captureAutomaticOutput(t, func() int {
		return Run([]string{flagAutomatic})
	})
	if code != 0 {
		t.Fatalf("Run(--automatic) on empty dir exit = %d, stderr=%s", code, stderr)
	}
	if stderr != "" {
		t.Fatalf("Run(--automatic) on empty dir unexpected stderr: %s", stderr)
	}
	if !strings.Contains(stdout, emptyDir) {
		t.Fatalf("stdout %q does not name empty dir %q", stdout, emptyDir)
	}
	assertAutomaticStoreState(t, emptyDir, wantSecretB64)

	// Pre-existing directory holding only cmd/ze's safe 0700 crash/ subtree also bootstraps cleanly.
	crashOnlyDir := filepath.Join(t.TempDir(), "crash-only")
	crashPending := filepath.Join(crashOnlyDir, automaticCrashDir, ".pending")
	if err := os.MkdirAll(crashOnlyDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(crashOnlyDir, automaticCrashDir), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(crashPending, 0o700); err != nil {
		t.Fatal(err)
	}
	pendingMarker := filepath.Join(crashPending, "run-test.log")
	if err := os.WriteFile(pendingMarker, []byte("started"), 0o600); err != nil {
		t.Fatal(err)
	}
	installAutomaticRandReader(t, bytes.NewReader(entropy))
	setAutomaticConfigDir(t, crashOnlyDir)
	code, stdout, stderr = captureAutomaticOutput(t, func() int {
		return Run([]string{flagAutomatic})
	})
	if code != 0 {
		t.Fatalf("Run(--automatic) on crash-only dir exit = %d, stderr=%s", code, stderr)
	}
	if stderr != "" {
		t.Fatalf("Run(--automatic) on crash-only dir unexpected stderr: %s", stderr)
	}
	if !strings.Contains(stdout, crashOnlyDir) {
		t.Fatalf("stdout %q does not name crash-only dir %q", stdout, crashOnlyDir)
	}
	assertAutomaticStoreState(t, crashOnlyDir, wantSecretB64)
	markerGot, readErr := os.ReadFile(pendingMarker)
	if readErr != nil || string(markerGot) != "started" {
		t.Fatalf("pre-existing crash marker altered: %q err=%v", markerGot, readErr)
	}
}

// TestInitAutomaticIdempotentAndSafety verifies idempotent byte-identical
// re-runs, conflicting flag rejection, entropy boundaries, and non-mutating
// refusals across unsafe, symlinked, permissive, corrupt, and failed paths.
//
// VALIDATES: Spec AC-1 and AC-2: re-runs exit 0 without modifying files or
// timestamps, and conflicting flags, <32-byte entropy, symlinks, non-regular
// files, loose modes, corrupt zefs/config, and injected errors fail non-zero
// cleanly without clobbering existing files or leaving partial artifacts.
// PREVENTS: Package upgrades clobbering operator state, silent partial writes,
// or symlink/permission bypasses during automatic bootstrap.
func TestInitAutomaticIdempotentAndSafety(t *testing.T) {
	t.Run("idempotent re-run is byte-identical", func(t *testing.T) {
		entropy := bytes.Repeat([]byte{0x3c}, automaticEntropyBytes)
		installAutomaticRandReader(t, bytes.NewReader(entropy))

		dir := filepath.Join(t.TempDir(), "idempotent")
		setAutomaticConfigDir(t, dir)
		if code, _, stderr := captureAutomaticOutput(t, func() int { return Run([]string{flagAutomatic}) }); code != 0 {
			t.Fatalf("initial Run(--automatic) failed (%d): %s", code, stderr)
		}

		// Daemon sidecar files and cmd/ze's safe 0700 crash/ dir remain valid on upgrade re-run.
		if err := os.WriteFile(filepath.Join(dir, automaticHostKeyFile), []byte("host-key-pem"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, automaticRestartFile), []byte("restart-marker"), 0o600); err != nil {
			t.Fatal(err)
		}
		crashPending := filepath.Join(dir, automaticCrashDir, ".pending")
		if err := os.MkdirAll(filepath.Join(dir, automaticCrashDir), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(crashPending, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(crashPending, "run-test.log"), []byte("pending"), 0o600); err != nil {
			t.Fatal(err)
		}

		before := snapshotDirTree(t, dir)

		// Re-run must never read entropy again or mutate any existing file.
		installAutomaticRandReader(t, failingReader{err: errors.New("entropy should not be read on existing valid dir")})
		code, stdout, stderr := captureAutomaticOutput(t, func() int {
			return Run([]string{flagAutomatic})
		})
		if code != 0 {
			t.Fatalf("re-run exit = %d, want 0, stderr=%s", code, stderr)
		}
		if !strings.Contains(stdout, dir) {
			t.Fatalf("re-run stdout %q does not name %q", stdout, dir)
		}
		after := snapshotDirTree(t, dir)
		assertDirTreeUnchanged(t, before, after)
	})

	t.Run("conflicting flags and positional args", func(t *testing.T) {
		absentCAPath := filepath.Join(t.TempDir(), "does-not-exist-ca.pem")
		targetDir := filepath.Join(t.TempDir(), "never-created")
		setAutomaticConfigDir(t, targetDir)

		cases := []struct {
			name string
			args []string
		}{
			{"confirm", []string{flagAutomatic, flagConfirm}},
			{"confirm-false", []string{flagAutomatic, "--confirm=false"}},
			{"managed", []string{flagAutomatic, flagManaged}},
			{"force", []string{flagAutomatic, "--force"}},
			{"yes", []string{flagAutomatic, "--yes"}},
			{"from", []string{flagAutomatic, "--from", "seed.zefs"}},
			{"seed", []string{flagAutomatic, "--seed"}},
			{"web-cert", []string{flagAutomatic, "--web-cert", "127.0.0.1:8443"}},
			{"web-cert-name", []string{flagAutomatic, "--web-cert-name", "router.example.com"}},
			{"hub-ca", []string{flagAutomatic, flagHubCA, absentCAPath}},
			{"hub-trust-first-use", []string{flagAutomatic, flagHubTrustFirstUse}},
			{"sha256", []string{flagAutomatic, "--sha256", "not-64-hex"}},
			{"positional-arg", []string{flagAutomatic, "extra"}},
			{"reversed-confirm", []string{flagConfirm, flagAutomatic}},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				installAutomaticRandReader(t, failingReader{err: errors.New("must not read entropy on conflict")})
				code, stdout, stderr := captureAutomaticOutput(t, func() int {
					return Run(tc.args)
				})
				if code == 0 {
					t.Fatalf("args %v unexpectedly exited 0", tc.args)
				}
				if stdout != "" {
					t.Fatalf("args %v wrote unexpected stdout: %s", tc.args, stdout)
				}
				if !strings.Contains(stderr, "fix: "+automaticCmdFix) {
					t.Fatalf("args %v stderr missing actionable fix:\n%s", tc.args, stderr)
				}
				if _, statErr := os.Lstat(targetDir); !errors.Is(statErr, fs.ErrNotExist) {
					t.Fatalf("conflicting args %v created %s", tc.args, targetDir)
				}
			})
		}
	})

	t.Run("entropy boundary rejects fewer than 32 bytes", func(t *testing.T) {
		shortCases := []struct {
			name   string
			reader io.Reader
		}{
			{"31-bytes", bytes.NewReader(bytes.Repeat([]byte{0x11}, automaticEntropyBytes-1))},
			{"0-bytes", bytes.NewReader(nil)},
			{"read-error", failingReader{err: errors.New("rng broken")}},
		}
		for _, tc := range shortCases {
			t.Run(tc.name, func(t *testing.T) {
				target := filepath.Join(t.TempDir(), "short-entropy")
				installAutomaticRandReader(t, tc.reader)
				code, _, stderr := captureAutomaticOutput(t, func() int {
					return runAutomatic(target)
				})
				if code == 0 {
					t.Fatalf("%s unexpectedly succeeded", tc.name)
				}
				if !strings.Contains(stderr, "fix: "+automaticCmdFix) {
					t.Fatalf("%s stderr missing fix line:\n%s", tc.name, stderr)
				}
				if _, err := os.Lstat(target); !errors.Is(err, fs.ErrNotExist) {
					t.Fatalf("%s left behind %s", tc.name, target)
				}
			})
		}
	})

	t.Run("unsafe directory and file states fail without mutation", func(t *testing.T) {
		t.Run("symlink target dir", func(t *testing.T) {
			root := t.TempDir()
			realDir := filepath.Join(root, "real")
			if err := os.Mkdir(realDir, 0o700); err != nil {
				t.Fatal(err)
			}
			symDir := filepath.Join(root, "sym")
			if err := os.Symlink(realDir, symDir); err != nil {
				t.Fatal(err)
			}
			code, _, stderr := captureAutomaticOutput(t, func() int { return runAutomatic(symDir) })
			if code == 0 {
				t.Fatal("symlink dir unexpectedly succeeded")
			}
			assertStderrHasFix(t, stderr)
			entries, err := os.ReadDir(realDir)
			if err != nil || len(entries) != 0 {
				t.Fatalf("symlink refusal altered target dir: entries=%v err=%v", entries, err)
			}
		})

		t.Run("dangling symlink target dir", func(t *testing.T) {
			root := t.TempDir()
			symDir := filepath.Join(root, "dangling")
			if err := os.Symlink(filepath.Join(root, "missing"), symDir); err != nil {
				t.Fatal(err)
			}
			code, _, stderr := captureAutomaticOutput(t, func() int { return runAutomatic(symDir) })
			if code == 0 {
				t.Fatal("dangling symlink dir unexpectedly succeeded")
			}
			assertStderrHasFix(t, stderr)
		})

		t.Run("symlink ancestor of missing target", func(t *testing.T) {
			root := t.TempDir()
			realDir := filepath.Join(root, "real")
			if err := os.Mkdir(realDir, 0o700); err != nil {
				t.Fatal(err)
			}
			symParent := filepath.Join(root, "sym")
			if err := os.Symlink(realDir, symParent); err != nil {
				t.Fatal(err)
			}
			target := filepath.Join(symParent, "child")
			code, _, stderr := captureAutomaticOutput(t, func() int { return runAutomatic(target) })
			if code == 0 {
				t.Fatal("symlink ancestor unexpectedly succeeded")
			}
			assertStderrHasFix(t, stderr)
			if _, err := os.Lstat(filepath.Join(realDir, "child")); !errors.Is(err, fs.ErrNotExist) {
				t.Fatalf("created child inside symlink target: %v", err)
			}
		})

		t.Run("regular file as target path", func(t *testing.T) {
			fileTarget := filepath.Join(t.TempDir(), "not-a-dir")
			if err := os.WriteFile(fileTarget, []byte("keep-me"), 0o600); err != nil {
				t.Fatal(err)
			}
			code, _, stderr := captureAutomaticOutput(t, func() int { return runAutomatic(fileTarget) })
			if code == 0 {
				t.Fatal("non-directory target unexpectedly succeeded")
			}
			assertStderrHasFix(t, stderr)
			got, err := os.ReadFile(fileTarget)
			if err != nil || string(got) != "keep-me" {
				t.Fatalf("file target was modified: %q err=%v", got, err)
			}
		})

		t.Run("permissive directory mode 0755", func(t *testing.T) {
			dir := initFreshAutomaticForTest(t)
			if err := os.Chmod(dir, 0o755); err != nil {
				t.Fatal(err)
			}
			before := snapshotDirTree(t, dir)
			code, _, stderr := captureAutomaticOutput(t, func() int { return runAutomatic(dir) })
			if code == 0 {
				t.Fatal("0755 directory unexpectedly succeeded")
			}
			assertStderrHasFix(t, stderr)
			assertDirTreeUnchanged(t, before, snapshotDirTree(t, dir))
		})

		t.Run("symlink file in config dir", func(t *testing.T) {
			dir := initFreshAutomaticForTest(t)
			outside := filepath.Join(t.TempDir(), "outside")
			if err := os.WriteFile(outside, []byte("x"), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(outside, filepath.Join(dir, automaticHostKeyFile)); err != nil {
				t.Fatal(err)
			}
			before := snapshotDirTree(t, dir)
			code, _, stderr := captureAutomaticOutput(t, func() int { return runAutomatic(dir) })
			if code == 0 {
				t.Fatal("symlink file inside dir unexpectedly succeeded")
			}
			assertStderrHasFix(t, stderr)
			assertDirTreeUnchanged(t, before, snapshotDirTree(t, dir))
		})

		t.Run("symlink file inside database", func(t *testing.T) {
			dir := initFreshAutomaticForTest(t)
			outside := filepath.Join(t.TempDir(), "outside")
			if err := os.WriteFile(outside, []byte("x"), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(outside, filepath.Join(dir, storage.TreeName, "evil")); err != nil {
				t.Fatal(err)
			}
			before := snapshotDirTree(t, dir)
			code, _, stderr := captureAutomaticOutput(t, func() int { return runAutomatic(dir) })
			if code == 0 {
				t.Fatal("symlink inside database unexpectedly succeeded")
			}
			assertStderrHasFix(t, stderr)
			assertDirTreeUnchanged(t, before, snapshotDirTree(t, dir))
		})

		t.Run("non-regular fifo inside dir", func(t *testing.T) {
			dir := initFreshAutomaticForTest(t)
			fifoPath := filepath.Join(dir, automaticHostKeyFile)
			if err := unix.Mkfifo(fifoPath, 0o600); err != nil {
				t.Fatal(err)
			}
			code, _, stderr := captureAutomaticOutput(t, func() int { return runAutomatic(dir) })
			if code == 0 {
				t.Fatal("FIFO in config dir unexpectedly succeeded")
			}
			assertStderrHasFix(t, stderr)
		})

		t.Run("stray subdir inside config dir", func(t *testing.T) {
			dir := initFreshAutomaticForTest(t)
			strayDir := filepath.Join(dir, "extra-dir")
			if err := os.Mkdir(strayDir, 0o700); err != nil {
				t.Fatal(err)
			}
			before := snapshotDirTree(t, dir)
			code, _, stderr := captureAutomaticOutput(t, func() int { return runAutomatic(dir) })
			if code == 0 {
				t.Fatal("stray subdirectory unexpectedly succeeded")
			}
			assertStderrHasFix(t, stderr)
			assertDirTreeUnchanged(t, before, snapshotDirTree(t, dir))
		})

		t.Run("symlink crash dir refused without mutation", func(t *testing.T) {
			for _, withDB := range []bool{false, true} {
				root := t.TempDir()
				target := filepath.Join(root, "sym-target")
				if err := os.Mkdir(target, 0o700); err != nil {
					t.Fatal(err)
				}
				var dir string
				if withDB {
					dir = initFreshAutomaticForTest(t)
				} else {
					dir = filepath.Join(root, "fresh-crash-link")
					if err := os.Mkdir(dir, 0o700); err != nil {
						t.Fatal(err)
					}
				}
				if err := os.Symlink(target, filepath.Join(dir, automaticCrashDir)); err != nil {
					t.Fatal(err)
				}
				before := snapshotDirTree(t, dir)
				code, _, stderr := captureAutomaticOutput(t, func() int { return runAutomatic(dir) })
				if code == 0 {
					t.Fatalf("symlink crash dir (withDB=%v) unexpectedly succeeded", withDB)
				}
				assertStderrHasFix(t, stderr)
				assertDirTreeUnchanged(t, before, snapshotDirTree(t, dir))
			}
		})

		t.Run("permissive crash dir mode 0755 refused without mutation", func(t *testing.T) {
			for _, withDB := range []bool{false, true} {
				var dir string
				if withDB {
					dir = initFreshAutomaticForTest(t)
				} else {
					dir = filepath.Join(t.TempDir(), "fresh-crash-mode")
					if err := os.Mkdir(dir, 0o700); err != nil {
						t.Fatal(err)
					}
				}
				crashDir := filepath.Join(dir, automaticCrashDir)
				if err := os.Mkdir(crashDir, 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.Chmod(crashDir, 0o755); err != nil {
					t.Fatal(err)
				}
				before := snapshotDirTree(t, dir)
				code, _, stderr := captureAutomaticOutput(t, func() int { return runAutomatic(dir) })
				if code == 0 {
					t.Fatalf("0755 crash dir (withDB=%v) unexpectedly succeeded", withDB)
				}
				assertStderrHasFix(t, stderr)
				assertDirTreeUnchanged(t, before, snapshotDirTree(t, dir))
			}
		})

		t.Run("non-directory crash entry refused without mutation", func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "crash-file")
			if err := os.Mkdir(dir, 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, automaticCrashDir), []byte("not-a-dir"), 0o600); err != nil {
				t.Fatal(err)
			}
			before := snapshotDirTree(t, dir)
			code, _, stderr := captureAutomaticOutput(t, func() int { return runAutomatic(dir) })
			if code == 0 {
				t.Fatal("regular file named crash unexpectedly succeeded")
			}
			assertStderrHasFix(t, stderr)
			assertDirTreeUnchanged(t, before, snapshotDirTree(t, dir))
		})

		t.Run("stray regular file inside config dir", func(t *testing.T) {
			dir := initFreshAutomaticForTest(t)
			if err := os.WriteFile(filepath.Join(dir, "stray.txt"), []byte("unexpected"), 0o600); err != nil {
				t.Fatal(err)
			}
			before := snapshotDirTree(t, dir)
			code, _, stderr := captureAutomaticOutput(t, func() int { return runAutomatic(dir) })
			if code == 0 {
				t.Fatal("stray file unexpectedly succeeded")
			}
			assertStderrHasFix(t, stderr)
			assertDirTreeUnchanged(t, before, snapshotDirTree(t, dir))
		})

		t.Run("overly permissive file mode 0644", func(t *testing.T) {
			dir := initFreshAutomaticForTest(t)
			lockPath := filepath.Join(dir, automaticLockFile)
			if err := os.Chmod(lockPath, 0o644); err != nil {
				t.Fatal(err)
			}
			before := snapshotDirTree(t, dir)
			code, _, stderr := captureAutomaticOutput(t, func() int { return runAutomatic(dir) })
			if code == 0 {
				t.Fatal("0644 file unexpectedly succeeded")
			}
			assertStderrHasFix(t, stderr)
			assertDirTreeUnchanged(t, before, snapshotDirTree(t, dir))
		})

		t.Run("unreadable lock file 0000", func(t *testing.T) {
			dir := initFreshAutomaticForTest(t)
			lockPath := filepath.Join(dir, automaticLockFile)
			if err := os.Chmod(lockPath, 0o000); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				_ = os.Chmod(lockPath, 0o600)
			})
			before := snapshotDirTree(t, dir)
			code, _, stderr := captureAutomaticOutput(t, func() int { return runAutomatic(dir) })
			if code == 0 {
				t.Fatal("0000 lock file unexpectedly succeeded")
			}
			assertStderrHasFix(t, stderr)
			assertDirTreeUnchanged(t, before, snapshotDirTree(t, dir))
		})

		t.Run("corrupt zefs frame", func(t *testing.T) {
			dir := initFreshAutomaticForTest(t)
			framePath := filepath.Join(dir, storage.TreeName, "meta", "ssh", "default")
			if err := os.Chmod(framePath, 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(framePath, []byte("corrupt-frame-bytes"), 0o600); err != nil {
				t.Fatal(err)
			}
			before := snapshotDirTree(t, dir)
			code, _, stderr := captureAutomaticOutput(t, func() int { return runAutomatic(dir) })
			if code == 0 {
				t.Fatal("corrupt frame unexpectedly succeeded")
			}
			assertStderrHasFix(t, stderr)
			assertDirTreeUnchanged(t, before, snapshotDirTree(t, dir))
		})

		t.Run("missing required credential key", func(t *testing.T) {
			dir := t.TempDir()
			if err := os.Chmod(dir, 0o700); err != nil {
				t.Fatal(err)
			}
			hashed, err := bcrypt.GenerateFromPassword([]byte("valid-test-pass"), bcrypt.MinCost)
			if err != nil {
				t.Fatal(err)
			}
			store, err := storage.CreatePopulated(dir, func(s storage.Storage) error {
				if err := s.WriteKey(zefs.KeySSHDefault.Pattern, []byte("127.0.0.1/2222")); err != nil {
					return err
				}
				if err := s.WriteKey(zefs.KeySSHUsername.Key("127.0.0.1", "2222"), []byte("admin")); err != nil {
					return err
				}
				if err := s.WriteKey(zefs.KeySSHPassword.Key("127.0.0.1", "2222"), hashed); err != nil {
					return err
				}
				if err := s.WriteKey(zefs.KeyLocalAdminUsername.Pattern, []byte("admin")); err != nil {
					return err
				}
				return s.WriteKey(zefs.KeyFileActive.Key("ze.conf"), []byte("environment {\n    ssh {\n        enabled true;\n    }\n}\n"))
			})
			if err != nil {
				t.Fatal(err)
			}
			if err := store.Close(); err != nil {
				t.Fatal(err)
			}
			before := snapshotDirTree(t, dir)
			code, _, stderr := captureAutomaticOutput(t, func() int { return runAutomatic(dir) })
			if code == 0 {
				t.Fatal("store missing KeyLocalAdminPassword unexpectedly succeeded")
			}
			assertStderrHasFix(t, stderr)
			assertDirTreeUnchanged(t, before, snapshotDirTree(t, dir))
		})

		t.Run("invalid active config syntax", func(t *testing.T) {
			dir := t.TempDir()
			if err := os.Chmod(dir, 0o700); err != nil {
				t.Fatal(err)
			}
			hashed, err := bcrypt.GenerateFromPassword([]byte("valid-test-pass"), bcrypt.MinCost)
			if err != nil {
				t.Fatal(err)
			}
			store, err := storage.CreatePopulated(dir, func(s storage.Storage) error {
				for _, kv := range []struct {
					k string
					v []byte
				}{
					{zefs.KeySSHDefault.Pattern, []byte("127.0.0.1/2222")},
					{zefs.KeySSHUsername.Key("127.0.0.1", "2222"), []byte("admin")},
					{zefs.KeySSHPassword.Key("127.0.0.1", "2222"), hashed},
					{zefs.KeyLocalAdminUsername.Pattern, []byte("admin")},
					{zefs.KeyLocalAdminPassword.Pattern, hashed},
					{zefs.KeyFileActive.Key("ze.conf"), []byte("not-a-valid-ze-config {{{")},
				} {
					if err := s.WriteKey(kv.k, kv.v); err != nil {
						return err
					}
				}
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}
			if err := store.Close(); err != nil {
				t.Fatal(err)
			}
			before := snapshotDirTree(t, dir)
			code, _, stderr := captureAutomaticOutput(t, func() int { return runAutomatic(dir) })
			if code == 0 {
				t.Fatal("invalid active config unexpectedly succeeded")
			}
			assertStderrHasFix(t, stderr)
			assertDirTreeUnchanged(t, before, snapshotDirTree(t, dir))
		})

		t.Run("unsafe owner refused with opererr", func(t *testing.T) {
			samplePath := filepath.Join(t.TempDir(), "sample")
			if err := os.Mkdir(samplePath, 0o700); err != nil {
				t.Fatal(err)
			}
			info, err := os.Lstat(samplePath)
			if err != nil {
				t.Fatal(err)
			}

			origGeteuid := automaticGeteuid
			origLookupZeUID := automaticLookupZeUID
			t.Cleanup(func() {
				automaticGeteuid = origGeteuid
				automaticLookupZeUID = origLookupZeUID
			})

			missingSysErr := checkUnixOwner(samplePath, fakeOwnerFileInfo{FileInfo: info, noSys: true})
			if missingSysErr == nil {
				t.Fatal("checkUnixOwner accepted FileInfo without Unix Stat_t")
			}
			if _, ok := errors.AsType[*opererr.Error](missingSysErr); !ok {
				t.Fatalf("missing stat error = %T, want *opererr.Error", missingSysErr)
			}

			// Root accepts uid 0 and the ze service uid (e.g. 999), rejecting other uids.
			automaticGeteuid = func() int { return 0 }
			automaticLookupZeUID = func() (uint32, bool) { return 999, true }
			if err := checkUnixOwner(samplePath, fakeOwnerFileInfo{FileInfo: info, uid: 0}); err != nil {
				t.Fatalf("root caller rejected uid 0: %v", err)
			}
			if err := checkUnixOwner(samplePath, fakeOwnerFileInfo{FileInfo: info, uid: 999}); err != nil {
				t.Fatalf("root caller rejected ze service uid 999: %v", err)
			}
			rootRejectErr := checkUnixOwner(samplePath, fakeOwnerFileInfo{FileInfo: info, uid: 1000})
			if rootRejectErr == nil {
				t.Fatal("root caller accepted unrelated uid 1000")
			}
			opErr, ok := errors.AsType[*opererr.Error](rootRejectErr)
			if !ok {
				t.Fatalf("owner error = %T, want *opererr.Error", rootRejectErr)
			}
			if !strings.Contains(opErr.Error(), "expected uid 0 or ze") {
				t.Fatalf("root owner error = %q, want 'expected uid 0 or ze'", opErr.Error())
			}
			if !strings.Contains(opErr.Error(), "chown 0 ") {
				t.Fatalf("root owner error missing chown fix: %s", opErr.Error())
			}

			// When ze service user does not exist, root rejects uid 999.
			automaticLookupZeUID = func() (uint32, bool) { return 0, false }
			if err := checkUnixOwner(samplePath, fakeOwnerFileInfo{FileInfo: info, uid: 999}); err == nil {
				t.Fatal("root caller accepted uid 999 when ze user lookup returned !ok")
			}

			// Non-root caller accepts only its own uid and rejects both ze (999) and root (0).
			automaticGeteuid = func() int { return 1000 }
			automaticLookupZeUID = func() (uint32, bool) { return 999, true }
			if err := checkUnixOwner(samplePath, fakeOwnerFileInfo{FileInfo: info, uid: 1000}); err != nil {
				t.Fatalf("non-root caller rejected own uid 1000: %v", err)
			}
			for _, rejectedUID := range []uint32{999, 0} {
				nonRootErr := checkUnixOwner(samplePath, fakeOwnerFileInfo{FileInfo: info, uid: rejectedUID})
				if nonRootErr == nil {
					t.Fatalf("non-root caller 1000 unexpectedly accepted uid %d", rejectedUID)
				}
				if _, ok := errors.AsType[*opererr.Error](nonRootErr); !ok {
					t.Fatalf("owner error = %T, want *opererr.Error", nonRootErr)
				}
				if !strings.Contains(nonRootErr.Error(), "chown 1000 ") {
					t.Fatalf("non-root owner error missing chown fix: %s", nonRootErr.Error())
				}
			}
		})
	})

	t.Run("injected failure cleanup leaves no partial files", func(t *testing.T) {
		t.Run("absent dir creation failure", func(t *testing.T) {
			entropy := bytes.Repeat([]byte{0x77}, automaticEntropyBytes)
			installAutomaticRandReader(t, bytes.NewReader(entropy))

			root := t.TempDir()
			parent := filepath.Join(root, "parent")
			target := filepath.Join(parent, "ze-cfg")

			origCreate := automaticCreatePopulated
			t.Cleanup(func() { automaticCreatePopulated = origCreate })
			automaticCreatePopulated = func(dir string, populate func(storage.Storage) error) (storage.Storage, error) {
				if err := os.MkdirAll(dir, 0o700); err != nil {
					return nil, err
				}
				if err := os.WriteFile(filepath.Join(dir, automaticLockFile), nil, 0o600); err != nil {
					return nil, err
				}
				if err := os.Mkdir(filepath.Join(dir, automaticStagePrefix+"partial"), 0o700); err != nil {
					return nil, err
				}
				return nil, errors.New("injected create failure")
			}

			code, _, stderr := captureAutomaticOutput(t, func() int { return runAutomatic(target) })
			if code == 0 {
				t.Fatal("injected create failure unexpectedly succeeded")
			}
			assertStderrHasFix(t, stderr)
			if _, err := os.Lstat(parent); !errors.Is(err, fs.ErrNotExist) {
				t.Fatalf("cleanup left behind newly created parent dir %s: err=%v", parent, err)
			}
		})

		t.Run("absent dir chmod failure removes store", func(t *testing.T) {
			entropy := bytes.Repeat([]byte{0x88}, automaticEntropyBytes)
			installAutomaticRandReader(t, bytes.NewReader(entropy))

			root := t.TempDir()
			target := filepath.Join(root, "chmod-fail")

			origChmod := automaticChmod
			t.Cleanup(func() { automaticChmod = origChmod })
			automaticChmod = func(string, os.FileMode) error {
				return errors.New("injected chmod failure")
			}

			code, _, stderr := captureAutomaticOutput(t, func() int { return runAutomatic(target) })
			if code == 0 {
				t.Fatal("injected chmod failure unexpectedly succeeded")
			}
			assertStderrHasFix(t, stderr)
			if _, err := os.Lstat(target); !errors.Is(err, fs.ErrNotExist) {
				t.Fatalf("chmod failure cleanup left behind %s: err=%v", target, err)
			}
		})

		t.Run("existing empty dir preserves empty dir on failure", func(t *testing.T) {
			entropy := bytes.Repeat([]byte{0x99}, automaticEntropyBytes)
			installAutomaticRandReader(t, bytes.NewReader(entropy))

			emptyDir := filepath.Join(t.TempDir(), "empty-target")
			if err := os.Mkdir(emptyDir, 0o700); err != nil {
				t.Fatal(err)
			}

			origChmod := automaticChmod
			t.Cleanup(func() { automaticChmod = origChmod })
			automaticChmod = func(string, os.FileMode) error {
				return errors.New("injected chmod failure on empty dir")
			}

			code, _, stderr := captureAutomaticOutput(t, func() int { return runAutomatic(emptyDir) })
			if code == 0 {
				t.Fatal("injected chmod failure on empty dir unexpectedly succeeded")
			}
			assertStderrHasFix(t, stderr)
			info, err := os.Lstat(emptyDir)
			if err != nil {
				t.Fatalf("pre-existing empty dir %s was removed: %v", emptyDir, err)
			}
			if !info.IsDir() {
				t.Fatalf("%s is not a directory", emptyDir)
			}
			entries, readErr := os.ReadDir(emptyDir)
			if readErr != nil || len(entries) != 0 {
				t.Fatalf("pre-existing empty dir left partial entries %v (err=%v)", entries, readErr)
			}
		})

		t.Run("pre-existing crash dir preserved on injected failure", func(t *testing.T) {
			entropy := bytes.Repeat([]byte{0xaa}, automaticEntropyBytes)
			installAutomaticRandReader(t, bytes.NewReader(entropy))

			dir := filepath.Join(t.TempDir(), "crash-rollback")
			crashDir := filepath.Join(dir, automaticCrashDir)
			crashPending := filepath.Join(crashDir, ".pending")
			if err := os.MkdirAll(dir, 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.MkdirAll(crashDir, 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.MkdirAll(crashPending, 0o700); err != nil {
				t.Fatal(err)
			}
			marker := filepath.Join(crashPending, "run-preserve.log")
			if err := os.WriteFile(marker, []byte("keep-crash-data"), 0o600); err != nil {
				t.Fatal(err)
			}
			before := snapshotDirTree(t, crashDir)

			origChmod := automaticChmod
			t.Cleanup(func() { automaticChmod = origChmod })
			automaticChmod = func(string, os.FileMode) error {
				return errors.New("injected chmod failure preserving crash dir")
			}

			code, _, stderr := captureAutomaticOutput(t, func() int { return runAutomatic(dir) })
			if code == 0 {
				t.Fatal("injected chmod failure unexpectedly succeeded")
			}
			assertStderrHasFix(t, stderr)
			entries, readErr := os.ReadDir(dir)
			if readErr != nil {
				t.Fatal(readErr)
			}
			if len(entries) != 1 || entries[0].Name() != automaticCrashDir {
				t.Fatalf("rollback altered pre-existing crash dir or left partial entries: %v", entries)
			}
			assertDirTreeUnchanged(t, before, snapshotDirTree(t, crashDir))
		})
	})
}

func assertAutomaticFlagRegistered(t *testing.T) {
	t.Helper()
	flags := registry.CommandFlags("init")
	for _, spec := range flags {
		if spec.Name == flagAutomatic {
			if spec.ValueHint != registry.FlagValueNone {
				t.Fatalf("%s ValueHint = %q, want %q", flagAutomatic, spec.ValueHint, registry.FlagValueNone)
			}
			return
		}
	}
	t.Fatalf("%s missing from registry.CommandFlags(\"init\")", flagAutomatic)
}

func installAutomaticRandReader(t *testing.T, r io.Reader) {
	t.Helper()
	orig := automaticRandReader
	t.Cleanup(func() {
		automaticRandReader = orig
	})
	automaticRandReader = r
}

func setAutomaticConfigDir(t *testing.T, dir string) {
	t.Helper()
	// LIFO cleanup order: reset cache AFTER t.Setenv restores os.Environ().
	t.Cleanup(env.ResetCache)
	t.Setenv("ZE_CONFIG_DIR", dir)
	env.ResetCache()
}

func captureAutomaticOutput(t *testing.T, fn func() int) (code int, stdout, stderr string) {
	t.Helper()
	outFile, err := os.CreateTemp(t.TempDir(), "stdout-*")
	if err != nil {
		t.Fatal(err)
	}
	errFile, err := os.CreateTemp(t.TempDir(), "stderr-*")
	if err != nil {
		t.Fatal(err)
	}
	defer outFile.Close() //nolint:errcheck // test temp file cleanup
	defer errFile.Close() //nolint:errcheck // test temp file cleanup

	savedOut := os.Stdout
	savedErr := os.Stderr
	os.Stdout = outFile
	os.Stderr = errFile
	defer func() {
		os.Stdout = savedOut
		os.Stderr = savedErr
	}()

	code = fn()
	if _, seekErr := outFile.Seek(0, io.SeekStart); seekErr != nil {
		t.Fatal(seekErr)
	}
	if _, seekErr := errFile.Seek(0, io.SeekStart); seekErr != nil {
		t.Fatal(seekErr)
	}
	outBytes, readErr := io.ReadAll(outFile)
	if readErr != nil {
		t.Fatal(readErr)
	}
	errBytes, readErr := io.ReadAll(errFile)
	if readErr != nil {
		t.Fatal(readErr)
	}
	return code, string(outBytes), string(errBytes)
}

func assertDirHasNoPlaintextSecret(t *testing.T, dir string, raw []byte, encoded string) {
	t.Helper()
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			return nil
		}
		content, readErr := os.ReadFile(path) //nolint:gosec // test walking isolated t.TempDir()
		if readErr != nil {
			return readErr
		}
		if len(raw) > 0 && bytes.Contains(content, raw) {
			t.Fatalf("file %s contains raw entropy secret bytes", path)
		}
		if encoded != "" && bytes.Contains(content, []byte(encoded)) {
			t.Fatalf("file %s contains base64 plaintext secret", path)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func assertAutomaticStoreState(t *testing.T, dir, wantSecret string) {
	t.Helper()
	dirInfo, err := os.Lstat(dir)
	if err != nil {
		t.Fatalf("Lstat(%s): %v", dir, err)
	}
	if dirInfo.Mode().Perm() != 0o700 {
		t.Fatalf("%s mode = %04o, want 0700", dir, dirInfo.Mode().Perm())
	}
	dbInfo, err := os.Lstat(filepath.Join(dir, storage.TreeName))
	if err != nil {
		t.Fatalf("Lstat(database): %v", err)
	}
	if dbInfo.Mode().Perm() != 0o700 {
		t.Fatalf("database mode = %04o, want 0700", dbInfo.Mode().Perm())
	}
	lockInfo, err := os.Lstat(filepath.Join(dir, automaticLockFile))
	if err != nil {
		t.Fatalf("Lstat(%s): %v", automaticLockFile, err)
	}
	if lockInfo.Mode().Perm() != 0o600 {
		t.Fatalf("%s mode = %04o, want 0600", automaticLockFile, lockInfo.Mode().Perm())
	}

	store, err := storage.OpenReadOnly(dir, dir)
	if err != nil {
		t.Fatalf("OpenReadOnly(%s): %v", dir, err)
	}
	defer store.Close() //nolint:errcheck // read-only test store cleanup

	assertStoreFile(t, store, zefs.KeySSHDefault.Pattern, "127.0.0.1/2222")
	assertStoreFile(t, store, zefs.KeySSHUsername.Key("127.0.0.1", "2222"), automaticUser)
	assertStoreFile(t, store, zefs.KeyLocalAdminUsername.Pattern, automaticUser)
	assertStoreFile(t, store, zefs.KeyInstanceManaged.Pattern, automaticManagedFalse)
	assertBcryptPassword(t, store, zefs.KeySSHPassword.Key("127.0.0.1", "2222"), wantSecret)
	assertBcryptPassword(t, store, zefs.KeyLocalAdminPassword.Pattern, wantSecret)

	cfgName, err := resolve.DefaultConfig(store)
	if err != nil {
		t.Fatalf("DefaultConfig: %v", err)
	}
	cfgBytes, err := store.ReadKey(zefs.KeyFileActive.Key(cfgName))
	if err != nil {
		t.Fatalf("ReadKey(%s): %v", zefs.KeyFileActive.Key(cfgName), err)
	}
	cfgText := string(cfgBytes)
	if cfgText != sshListenerBlock("127.0.0.1", "2222") {
		t.Fatalf("active config = %q, want loopback SSH listener only", cfgText)
	}
	if strings.Contains(cfgText, "interface {") {
		t.Fatalf("automatic config unexpectedly claimed interfaces:\n%s", cfgText)
	}
	if _, err := config.ReadConfig(cfgText, filepath.Join(dir, cfgName), nil); err != nil {
		t.Fatalf("config.ReadConfig failed on automatic config: %v", err)
	}

	keys, err := store.ListKeys("")
	if err != nil {
		t.Fatalf("ListKeys: %v", err)
	}
	for _, key := range keys {
		val, readErr := store.ReadKey(key)
		if readErr != nil {
			t.Fatalf("ReadKey(%s): %v", key, readErr)
		}
		if bytes.Contains(val, []byte(wantSecret)) {
			t.Fatalf("store key %s holds plaintext secret", key)
		}
	}
}

func initFreshAutomaticForTest(t *testing.T) string {
	t.Helper()
	entropy := bytes.Repeat([]byte{0x42}, automaticEntropyBytes)
	installAutomaticRandReader(t, bytes.NewReader(entropy))
	dir := filepath.Join(t.TempDir(), "store")
	if code, _, stderr := captureAutomaticOutput(t, func() int { return runAutomatic(dir) }); code != 0 {
		t.Fatalf("setup runAutomatic failed (%d): %s", code, stderr)
	}
	return dir
}

func snapshotDirTree(t *testing.T, root string) []dirSnapshotEntry {
	t.Helper()
	var snap []dirSnapshotEntry
	err := filepath.WalkDir(root, func(path string, _ fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, relErr := filepath.Rel(root, path)
		if relErr != nil {
			return relErr
		}
		info, statErr := os.Lstat(path)
		if statErr != nil {
			return statErr
		}
		item := dirSnapshotEntry{
			rel:     rel,
			isDir:   info.IsDir(),
			mode:    info.Mode(),
			modTime: info.ModTime(),
		}
		if info.Mode().IsRegular() && info.Mode().Perm()&0o400 != 0 {
			content, readErr := os.ReadFile(path) //nolint:gosec // test snapshot in isolated TempDir
			if readErr != nil {
				return readErr
			}
			item.sum = sha256.Sum256(content)
		}
		snap = append(snap, item)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	slices.SortFunc(snap, func(a, b dirSnapshotEntry) int {
		return strings.Compare(a.rel, b.rel)
	})
	return snap
}

func assertDirTreeUnchanged(t *testing.T, before, after []dirSnapshotEntry) {
	t.Helper()
	if len(before) != len(after) {
		t.Fatalf("entry count changed: before=%d after=%d", len(before), len(after))
	}
	for i := range before {
		b := before[i]
		a := after[i]
		if b.rel != a.rel {
			t.Fatalf("entry path changed: before=%q after=%q", b.rel, a.rel)
		}
		if b.isDir != a.isDir {
			t.Fatalf("%s isDir changed: before=%v after=%v", b.rel, b.isDir, a.isDir)
		}
		if b.mode != a.mode {
			t.Fatalf("%s mode changed: before=%v after=%v", b.rel, b.mode, a.mode)
		}
		if !b.modTime.Equal(a.modTime) {
			t.Fatalf("%s modTime changed: before=%v after=%v", b.rel, b.modTime, a.modTime)
		}
		if b.sum != a.sum {
			t.Fatalf("%s SHA-256 content changed", b.rel)
		}
	}
}

func assertStderrHasFix(t *testing.T, stderr string) {
	t.Helper()
	if !strings.Contains(stderr, "fix: ") {
		t.Fatalf("stderr missing opererr 'fix: ' line:\n%s", stderr)
	}
}
