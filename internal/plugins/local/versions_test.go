// Design: docs/architecture/cli/plugin-modes.md -- unit tests for version listing, removal refusals, and release verification.

package local

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/ze-software/ze/cmd/ze/install"
	"github.com/ze-software/ze/internal/component/cmd/show"
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/component/host"
	"github.com/ze-software/ze/internal/core/installlayout"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/pkg/updatesig"
)

type stubVersionService struct {
	available  bool
	running    bool
	runningErr error
	activeExe  string
	activeErr  error
}

func (s *stubVersionService) Available() (bool, error)       { return s.available, nil }
func (s *stubVersionService) Preflight(string, string) error { return nil }
func (s *stubVersionService) Stop(string, string) (install.StoppedService, error) {
	return nil, errors.New("unused in version tests")
}
func (s *stubVersionService) Uninstall(string, string) int      { return 0 }
func (s *stubVersionService) PurgeAccount() int                 { return 0 }
func (s *stubVersionService) Running() (bool, error)            { return s.running, s.runningErr }
func (s *stubVersionService) ActiveExecutable() (string, error) { return s.activeExe, s.activeErr }
func (s *stubVersionService) UnitStarting(string) (string, error) {
	return "", errors.New("unused in version tests")
}

type noopCloser struct{}

func (noopCloser) Close() error { return nil }

func stageVersionedPrefix(t *testing.T, releases ...string) (prefix, zeHome string) {
	t.Helper()
	prefix = filepath.Join(t.TempDir(), "usr", "local")
	zeHome = installlayout.ZeHome(prefix)
	if err := os.MkdirAll(filepath.Dir(installlayout.LauncherPath(prefix)), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(installlayout.LauncherPath(prefix), installlayout.LauncherScript, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, rel := range releases {
		dir := installlayout.VersionDir(prefix, rel)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, installlayout.BinaryName), []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return prefix, zeHome
}

func newTestVersionRuntime(prefix, runningRel string) *versionRuntime {
	exePath := filepath.Join(installlayout.VersionDir(prefix, runningRel), installlayout.BinaryName)
	return &versionRuntime{
		executable:     func() (string, error) { return exePath, nil },
		evalSymlinks:   func(p string) (string, error) { return p, nil },
		detectPlatform: func() (*host.PlatformInfo, error) { return &host.PlatformInfo{Type: host.PlatformPlainLinux}, nil },
		envVersion:     func() string { return "" },
		runningRelease: func() string { return runningRel },
		service:        &stubVersionService{available: true, running: false},
		acquireLock:    func(string) (io.Closer, error) { return noopCloser{}, nil },
		ownerName:      func(string) string { return "ze" },
		checkWritable:  func(string) error { return nil },
		trustedKeys:    func() []updatesig.PublicKey { return nil },
		targetOS:       runtime.GOOS,
		targetArch:     runtime.GOARCH,
		stdout:         &bytes.Buffer{},
		stderr:         &bytes.Buffer{},
	}
}

// TestVersionListRows verifies `show version list` rows on a standalone
// /usr/local install with two versions, checking order, latest, selected
// (default and via ZE_VERSION), daemon-running (yes/no/unknown), owner, path,
// absence of any vpp field, and that `| json` and `| table` render identical rows.
//
// VALIDATES: spec-release-build AC-39.
// PREVENTS: missing or guessed daemon-running status, wrong selection flag,
// leaking a post-release vpp column, or table/JSON divergence.
func TestVersionListRows(t *testing.T) {
	prefix, _ := stageVersionedPrefix(t, "26.48.61", "26.49.41")
	rt := newTestVersionRuntime(prefix, "26.49.41")
	rt.service = &stubVersionService{
		available: true,
		running:   true,
		activeExe: filepath.Join(installlayout.VersionDir(prefix, "26.49.41"), "ze"),
	}
	rt.acquireLock = func(string) (io.Closer, error) { return nil, storage.ErrBusy }

	rows, err := rt.listVersions(false)
	if err != nil {
		t.Fatalf("listVersions: %v", err)
	}
	if len(rows) != 2 {
		t.Fatalf("len(rows) = %d, want 2", len(rows))
	}

	if rows[0].Release != "26.49.41" || !rows[0].Latest || !rows[0].Selected || rows[0].DaemonRunning != show.DaemonRunningYes {
		t.Errorf("row[0] = %+v, want 26.49.41 latest=true selected=true daemon-running=yes", rows[0])
	}
	if rows[1].Release != "26.48.61" || rows[1].Latest || rows[1].Selected || rows[1].DaemonRunning != show.DaemonRunningNo {
		t.Errorf("row[1] = %+v, want 26.48.61 latest=false selected=false daemon-running=no", rows[1])
	}
	if rows[0].Owner != "ze" || rows[0].Path != installlayout.VersionDir(prefix, "26.49.41") {
		t.Errorf("row[0] owner/path = %q / %q", rows[0].Owner, rows[0].Path)
	}

	// Verify ZE_VERSION moves selected=true without changing latest=true.
	rt.envVersion = func() string { return "26.48.61" }
	rows, err = rt.listVersions(false)
	if err != nil {
		t.Fatalf("listVersions with ZE_VERSION: %v", err)
	}
	if !rows[0].Latest || rows[0].Selected {
		t.Errorf("with ZE_VERSION=26.48.61: row[0] = %+v, want latest=true selected=false", rows[0])
	}
	if rows[1].Latest || !rows[1].Selected {
		t.Errorf("with ZE_VERSION=26.48.61: row[1] = %+v, want latest=false selected=true", rows[1])
	}

	// Verify unreadable ActiveExecutable yields "unknown" (never a guess).
	rt.service = &stubVersionService{
		available: true,
		running:   true,
		activeErr: errors.New("permission denied"),
	}
	rows, err = rt.listVersions(false)
	if err != nil {
		t.Fatalf("listVersions unknown daemon: %v", err)
	}
	for i, row := range rows {
		if row.DaemonRunning != show.DaemonRunningUnknown {
			t.Errorf("row[%d].DaemonRunning = %q, want unknown", i, row.DaemonRunning)
		}
	}

	// Verify JSON has no vpp field and | json + | table render the same rows.
	payload := map[string]any{"versions": rows}
	rawJSON, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(rawJSON), `"vpp"`) {
		t.Fatalf("first-release version list must not carry a vpp field: %s", rawJSON)
	}

	_, jsonFmt, errMsg := command.ProcessPipesDefaultFormatLocal("show version list", "| json")
	if errMsg != "" {
		t.Fatalf("| json pipe error: %s", errMsg)
	}
	_, tableFmt, errMsg := command.ProcessPipesDefaultFormatLocal("show version list", "| table")
	if errMsg != "" {
		t.Fatalf("| table pipe error: %s", errMsg)
	}
	jsonOut := jsonFmt(string(rawJSON))
	tableOut := tableFmt(string(rawJSON))
	for _, want := range []string{"26.49.41", "26.48.61", "unknown", "ze"} {
		if !strings.Contains(jsonOut, want) {
			t.Errorf("| json output missing %q:\n%s", want, jsonOut)
		}
		if !strings.Contains(tableOut, want) {
			t.Errorf("| table output missing %q:\n%s", want, tableOut)
		}
	}
	for _, col := range []string{"release", "latest", "selected", "daemon-running", "owner", "path"} {
		if !strings.Contains(tableOut, col) {
			t.Errorf("| table output missing column %q:\n%s", col, tableOut)
		}
	}
}

// TestVersionListPackageAndAppliance verifies that a package install
// (deb/rpm/homebrew) and an appliance (gokrazy) each answer one row.
//
// VALIDATES: spec-release-build AC-39 and AC-48.
// PREVENTS: appliance or package installs reporting empty or duplicate rows.
func TestVersionListPackageAndAppliance(t *testing.T) {
	for _, method := range []string{installlayout.InstallMethodDeb, installlayout.InstallMethodRPM, installlayout.InstallMethodHomebrew} {
		t.Run("package-"+method, func(t *testing.T) {
			prefix, _ := stageVersionedPrefix(t, "26.49.41")
			marker := installlayout.InstallMethodPath(prefix)
			if err := os.MkdirAll(filepath.Dir(marker), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(marker, []byte(method+"\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			rt := newTestVersionRuntime(prefix, "26.49.41")
			rows, err := rt.listVersions(false)
			if err != nil {
				t.Fatalf("listVersions(%s): %v", method, err)
			}
			if len(rows) != 1 {
				t.Fatalf("len(rows) = %d, want 1", len(rows))
			}
			if rows[0].Release != "26.49.41" || !rows[0].Latest || !rows[0].Selected {
				t.Errorf("row = %+v", rows[0])
			}
		})
	}

	t.Run("appliance-gokrazy", func(t *testing.T) {
		rt := &versionRuntime{
			executable:     func() (string, error) { return "/user/ze", nil },
			evalSymlinks:   func(p string) (string, error) { return p, nil },
			detectPlatform: func() (*host.PlatformInfo, error) { return &host.PlatformInfo{Type: host.PlatformGokrazy}, nil },
			envVersion:     func() string { return "" },
			runningRelease: func() string { return "26.49.41" },
			ownerName:      func(string) string { return "root" },
		}
		rows, err := rt.listVersions(true)
		if err != nil {
			t.Fatalf("appliance listVersions: %v", err)
		}
		if len(rows) != 1 {
			t.Fatalf("appliance len(rows) = %d, want 1", len(rows))
		}
		if rows[0].Release != "26.49.41" || !rows[0].Latest || !rows[0].Selected || rows[0].DaemonRunning != show.DaemonRunningYes || rows[0].Path != "/user/ze" {
			t.Errorf("appliance row = %+v", rows[0])
		}
	})
}

// TestVersionDeleteRefusals checks every refusal in the spec refusal table
// (appliance, deb/rpm/homebrew, missing version arg, unknown version, running
// daemon on that version, manual daemon with unknown version, unwritable dir)
// and proves removing the latest or only version when stopped is allowed.
//
// VALIDATES: spec-release-build AC-40, AC-42, and AC-48.
// PREVENTS: deleting a version in use by a running daemon, refusing removal of
// the latest stopped version, or omitting the exact fix on the last line.
func TestVersionDeleteRefusals(t *testing.T) {
	t.Run("appliance refused", func(t *testing.T) {
		prefix, _ := stageVersionedPrefix(t, "26.49.41")
		rt := newTestVersionRuntime(prefix, "26.49.41")
		rt.detectPlatform = func() (*host.PlatformInfo, error) { return &host.PlatformInfo{Type: host.PlatformGokrazy}, nil }
		_, err := rt.checkUninstallVersion([]string{"26.49.41"})
		assertOperErrFix(t, err, appliancePushFix, "appliance")
	})

	for method, wantFix := range map[string]string{
		installlayout.InstallMethodDeb:      "sudo apt remove ze",
		installlayout.InstallMethodRPM:      "sudo dnf remove ze",
		installlayout.InstallMethodHomebrew: "brew uninstall ze",
	} {
		t.Run("package-"+method, func(t *testing.T) {
			prefix, _ := stageVersionedPrefix(t, "26.49.41")
			marker := installlayout.InstallMethodPath(prefix)
			if err := os.MkdirAll(filepath.Dir(marker), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(marker, []byte(method+"\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			rt := newTestVersionRuntime(prefix, "26.49.41")
			_, err := rt.checkUninstallVersion([]string{"26.49.41"})
			assertOperErrFix(t, err, wantFix, method)
		})
	}

	t.Run("no version named", func(t *testing.T) {
		prefix, _ := stageVersionedPrefix(t, "26.48.61", "26.49.41")
		rt := newTestVersionRuntime(prefix, "26.49.41")
		_, err := rt.checkUninstallVersion(nil)
		assertOperErrFix(t, err, "ze uninstall version 26.49.41", "no release version")
	})

	t.Run("no such version", func(t *testing.T) {
		prefix, _ := stageVersionedPrefix(t, "26.48.61", "26.49.41")
		rt := newTestVersionRuntime(prefix, "26.49.41")
		_, err := rt.checkUninstallVersion([]string{"26.40.41"})
		assertOperErrFix(t, err, versionListFix, "26.40.41")
		if !strings.Contains(err.Error(), "26.49.41") || !strings.Contains(err.Error(), "26.48.61") {
			t.Errorf("refusal did not list installed versions: %v", err)
		}
	})

	t.Run("daemon runs from target version", func(t *testing.T) {
		prefix, _ := stageVersionedPrefix(t, "26.48.61", "26.49.41")
		rt := newTestVersionRuntime(prefix, "26.49.41")
		rt.service = &stubVersionService{
			available: true,
			running:   true,
			activeExe: filepath.Join(installlayout.VersionDir(prefix, "26.49.41"), "ze"),
		}
		rt.acquireLock = func(string) (io.Closer, error) { return nil, storage.ErrBusy }

		_, err := rt.checkUninstallVersion([]string{"26.49.41"})
		assertOperErrFix(t, err, serviceStopFix, "26.49.41")
		if !strings.Contains(err.Error(), "ze uninstall version 26.49.41") || !strings.Contains(err.Error(), serviceStartCommand) {
			t.Errorf("refusal must name the next two commands (removal + start): %v", err)
		}

		// Removing the OTHER (unused) version while daemon runs 26.49.41 is allowed.
		if _, err := rt.checkUninstallVersion([]string{"26.48.61"}); err != nil {
			t.Fatalf("removing unused 26.48.61 refused: %v", err)
		}
	})

	t.Run("manual daemon unknown version", func(t *testing.T) {
		prefix, _ := stageVersionedPrefix(t, "26.48.61", "26.49.41")
		configDir := filepath.Join(prefix, "etc", "ze")
		if err := os.MkdirAll(filepath.Join(configDir, storage.TreeName), 0o700); err != nil {
			t.Fatal(err)
		}
		rt := newTestVersionRuntime(prefix, "26.49.41")
		rt.service = &stubVersionService{available: false}
		rt.acquireLock = func(string) (io.Closer, error) { return nil, storage.ErrBusy }

		_, err := rt.checkUninstallVersion([]string{"26.49.41"})
		assertOperErrFix(t, err, manualDaemonStopFix, configDir)
	})

	t.Run("caller cannot write directory", func(t *testing.T) {
		prefix, _ := stageVersionedPrefix(t, "26.49.41")
		rt := newTestVersionRuntime(prefix, "26.49.41")
		rt.ownerName = func(string) string { return "root" }
		rt.checkWritable = func(string) error { return os.ErrPermission }

		_, err := rt.checkUninstallVersion([]string{"26.49.41"})
		assertOperErrFix(t, err, "sudo ze uninstall version 26.49.41", "root")
	})

	t.Run("removing latest and only version when stopped is allowed", func(t *testing.T) {
		prefix, zeHome := stageVersionedPrefix(t, "26.49.41")
		rt := newTestVersionRuntime(prefix, "26.49.41")
		plan, err := rt.checkUninstallVersion([]string{"26.49.41"})
		if err != nil {
			t.Fatalf("removing stopped latest version refused: %v", err)
		}
		if err := removeVersionDir(plan.zeHome, plan.release); err != nil {
			t.Fatalf("removeVersionDir: %v", err)
		}
		if _, statErr := os.Stat(filepath.Join(zeHome, "26.49.41")); !errors.Is(statErr, os.ErrNotExist) {
			t.Fatalf("version directory still exists: %v", statErr)
		}
	})
}

func assertOperErrFix(t *testing.T, err error, wantFix, wantSubstr string) {
	t.Helper()
	if err == nil {
		t.Fatalf("expected refusal with fix %q, got nil", wantFix)
	}
	opErr, ok := errors.AsType[*opererr.Error](err)
	if !ok {
		t.Fatalf("expected *opererr.Error, got %T (%v)", err, err)
	}
	if opErr.Fix() != wantFix {
		t.Errorf("Fix = %q, want %q (full: %s)", opErr.Fix(), wantFix, opErr.Error())
	}
	if !strings.Contains(opErr.Error(), wantSubstr) {
		t.Errorf("error %q does not contain %q", opErr.Error(), wantSubstr)
	}
}

// TestVerifyReleaseTarball verifies that `install verify-release` accepts a
// properly signed release tarball and refuses tampered bytes, bad signatures,
// missing sidecars, path traversal, symlinks, and setuid members.
//
// VALIDATES: spec-release-build AC-33 and AC-52.
// PREVENTS: launcher.sh extracting an unverified or tampered release tarball.
func TestVerifyReleaseTarball(t *testing.T) {
	pub, priv, err := updatesig.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	prefix, _ := stageVersionedPrefix(t, "26.48.61")
	rt := newTestVersionRuntime(prefix, "26.48.61")
	rt.trustedKeys = func() []updatesig.PublicKey { return []updatesig.PublicKey{pub} }

	makeSignedTarball := func(t *testing.T, rel string, members []tarMember) string {
		t.Helper()
		dir := t.TempDir()
		tarPath := filepath.Join(dir, "ze_"+rel+"_"+runtime.GOOS+"_"+runtime.GOARCH+".tar.gz")
		writeTestTarGz(t, tarPath, members)
		data, readErr := os.ReadFile(tarPath)
		if readErr != nil {
			t.Fatal(readErr)
		}
		sum := sha256.Sum256(data)
		stmt := updatesig.BinaryStatement{
			Format:  updatesig.FormatBinary,
			Version: rel,
			OS:      runtime.GOOS,
			Arch:    runtime.GOARCH,
			Flavor:  updatesig.FlavorDistro,
			SHA256:  hex.EncodeToString(sum[:]),
			Size:    int64(len(data)),
			Issued:  time.Now().UTC().Truncate(time.Second),
		}
		stmtBytes, mErr := json.Marshal(stmt)
		if mErr != nil {
			t.Fatal(mErr)
		}
		sigBytes, sErr := updatesig.Sign(stmtBytes, updatesig.NamespaceBinary, priv)
		if sErr != nil {
			t.Fatal(sErr)
		}
		if err := os.WriteFile(tarPath+".statement", stmtBytes, 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(tarPath+".statement.sig", sigBytes, 0o644); err != nil {
			t.Fatal(err)
		}
		return tarPath
	}

	validMembers := []tarMember{
		{name: "usr/local/bin/ze", data: installlayout.LauncherScript, mode: 0o755, typeflag: tar.TypeReg},
		{name: "usr/local/lib/ze/26.49.41/ze", data: []byte("#!/bin/sh\n"), mode: 0o755, typeflag: tar.TypeReg},
	}

	t.Run("accepts valid signed tarball", func(t *testing.T) {
		tarPath := makeSignedTarball(t, "26.49.41", validMembers)
		if err := rt.verifyRelease([]string{tarPath}); err != nil {
			t.Fatalf("valid tarball refused: %v", err)
		}
	})

	t.Run("refuses tampered tarball bytes", func(t *testing.T) {
		tarPath := makeSignedTarball(t, "26.49.41", validMembers)
		f, err := os.OpenFile(tarPath, os.O_WRONLY|os.O_APPEND, 0o644)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = f.WriteString("x")
		_ = f.Close()
		if err := rt.verifyRelease([]string{tarPath}); err == nil {
			t.Fatal("tampered tarball accepted")
		}
	})

	t.Run("refuses path traversal member", func(t *testing.T) {
		bad := append([]tarMember{}, validMembers...)
		bad = append(bad, tarMember{name: "usr/local/lib/ze/26.49.41/../../../etc/evil", data: []byte("bad"), mode: 0o644, typeflag: tar.TypeReg})
		tarPath := makeSignedTarball(t, "26.49.41", bad)
		if err := rt.verifyRelease([]string{tarPath}); err == nil {
			t.Fatal("path traversal accepted")
		}
	})

	t.Run("refuses symlink member", func(t *testing.T) {
		bad := append([]tarMember{}, validMembers...)
		bad = append(bad, tarMember{name: "usr/local/lib/ze/26.49.41/link", linkname: "/etc/passwd", mode: 0o777, typeflag: tar.TypeSymlink})
		tarPath := makeSignedTarball(t, "26.49.41", bad)
		if err := rt.verifyRelease([]string{tarPath}); err == nil {
			t.Fatal("symlink member accepted")
		}
	})

	// The member past the limit is one the checks above refuse, so a check that
	// stops silently at the limit accepts this archive.
	t.Run("refuses more members than it checks", func(t *testing.T) {
		members := append([]tarMember{}, validMembers...)
		for len(members) < maxTarEntries {
			members = append(members, tarMember{name: "usr/local/lib/ze/26.49.41/LICENSE", mode: 0o644, typeflag: tar.TypeReg})
		}
		if err := rt.verifyRelease([]string{makeSignedTarball(t, "26.49.41", members)}); err != nil {
			t.Fatalf("an archive at the limit is refused: %v", err)
		}
		members = append(members, tarMember{name: "usr/local/lib/ze/26.49.41/link", linkname: "/etc/passwd", mode: 0o777, typeflag: tar.TypeSymlink})
		err := rt.verifyRelease([]string{makeSignedTarball(t, "26.49.41", members)})
		assertOperErrFix(t, err, "download an official release archive", "holds more than 4096 files and directories")
	})

	// The launcher takes no key file, so the fix must be a command that does.
	t.Run("without release keys names a command that takes a key file", func(t *testing.T) {
		keyless := newTestVersionRuntime(prefix, "26.48.61")
		err := keyless.verifyRelease([]string{makeSignedTarball(t, "26.49.41", validMembers)})
		assertOperErrFix(t, err, "ze install verify-release --trusted-keys <keys-file> <tarball>", "'ze install release' takes no key file")
	})

	t.Run("refuses setuid member", func(t *testing.T) {
		bad := []tarMember{
			{name: "usr/local/bin/ze", data: installlayout.LauncherScript, mode: 0o755, typeflag: tar.TypeReg},
			{name: "usr/local/lib/ze/26.49.41/ze", data: []byte("#!/bin/sh\n"), mode: 0o4755, typeflag: tar.TypeReg},
		}
		tarPath := makeSignedTarball(t, "26.49.41", bad)
		if err := rt.verifyRelease([]string{tarPath}); err == nil {
			t.Fatal("setuid member accepted")
		}
	})
}

type tarMember struct {
	name     string
	linkname string
	data     []byte
	mode     int64
	typeflag byte
}

func writeTestTarGz(t *testing.T, dst string, members []tarMember) {
	t.Helper()
	f, err := os.Create(dst)
	if err != nil {
		t.Fatal(err)
	}
	gz := gzip.NewWriter(f)
	tw := tar.NewWriter(gz)
	for _, m := range members {
		hdr := &tar.Header{
			Name:     m.name,
			Linkname: m.linkname,
			Mode:     m.mode,
			Size:     int64(len(m.data)),
			Typeflag: m.typeflag,
		}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatal(err)
		}
		if len(m.data) > 0 {
			if _, err := tw.Write(m.data); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}

// VALIDATES: spec-vpp-embedded-runtime AC-26: version listing reports each
// version's carried VPP bundle identity (version, commit, patch digest) or none,
// and whether its unpacked VPP files exist on disk.
// PREVENTS: hiding VPP bundle identity mismatch or stale unpacked runtime state
// in `show version list`.
func TestVersionListNamesBundle(t *testing.T) {
	prefix, _ := stageVersionedPrefix(t, "26.48.61", "26.49.41")

	// Version 26.49.41 carries a VPP bundle and has runtime files on disk.
	v49Bin := filepath.Join(installlayout.VersionDir(prefix, "26.49.41"), installlayout.BinaryName)
	v49Script := "#!/bin/sh\n" +
		"if [ \"$1\" = \"vpp\" ] && [ \"$2\" = \"bundle\" ] && [ \"$3\" = \"info\" ]; then\n" +
		"  printf '{\"carried\":true,\"version\":\"26.06\",\"source_commit\":\"c3200b88\",\"patch_digest\":\"abcd1234\"}\\n'\n" +
		"  exit 0\n" +
		"fi\n"
	if err := os.WriteFile(v49Bin, []byte(v49Script), 0o755); err != nil { //nolint:gosec // synthetic test binary script
		t.Fatal(err)
	}
	v49Runtime := filepath.Join(installlayout.VersionDir(prefix, "26.49.41"), "vpp", "runtime")
	if err := os.MkdirAll(v49Runtime, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(v49Runtime, "manifest.json"), []byte(`{"version":"26.06"}`), 0o644); err != nil {
		t.Fatal(err)
	}

	// Version 26.48.61 carries no VPP bundle and has nothing on disk.
	v48Bin := filepath.Join(installlayout.VersionDir(prefix, "26.48.61"), installlayout.BinaryName)
	v48Script := "#!/bin/sh\n" +
		"if [ \"$1\" = \"vpp\" ] && [ \"$2\" = \"bundle\" ] && [ \"$3\" = \"info\" ]; then\n" +
		"  printf '{\"carried\":false}\\n'\n" +
		"  exit 0\n" +
		"fi\n"
	if err := os.WriteFile(v48Bin, []byte(v48Script), 0o755); err != nil { //nolint:gosec // synthetic test binary script
		t.Fatal(err)
	}

	rt := newTestVersionRuntime(prefix, "26.49.41")
	rows, err := rt.listVersions(false)
	if err != nil {
		t.Fatalf("listVersions: %v", err)
	}
	if len(rows) != 2 {
		t.Fatalf("len(rows) = %d, want 2", len(rows))
	}

	wantV49 := "26.06 commit=c3200b88 patches=abcd1234"
	if rows[0].Release != "26.49.41" || rows[0].VPPBundle != wantV49 || !rows[0].VPPOnDisk {
		t.Errorf("row[0] = %+v, want vpp-bundle=%q vpp-on-disk=true", rows[0], wantV49)
	}
	if rows[1].Release != "26.48.61" || rows[1].VPPBundle != show.VPPBundleNone || rows[1].VPPOnDisk {
		t.Errorf("row[1] = %+v, want vpp-bundle=%q vpp-on-disk=false", rows[1], show.VPPBundleNone)
	}

	payload := map[string]any{"versions": rows}
	rawJSON, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	_, tableFmt, errMsg := command.ProcessPipesDefaultFormatLocal("show version list", "| table")
	if errMsg != "" {
		t.Fatalf("| table pipe error: %s", errMsg)
	}
	tableOut := tableFmt(string(rawJSON))
	for _, wantCol := range []string{"vpp-bundle", "vpp-on-disk", "c3200b88", "abcd1234", "none"} {
		if !strings.Contains(tableOut, wantCol) {
			t.Errorf("| table missing %q:\n%s", wantCol, tableOut)
		}
	}
}

// VALIDATES: spec-vpp-embedded-runtime AC-26: removing a stopped version
// removes its <release>/vpp directory alongside <release>/ze while leaving
// other versions and their vpp directories untouched, and still refuses while a
// daemon runs that version.
// PREVENTS: orphaned VPP files left behind or deleting another version's VPP.
func TestVersionDeleteRemovesBundle(t *testing.T) {
	prefix, zeHome := stageVersionedPrefix(t, "26.48.61", "26.49.41")
	for _, rel := range []string{"26.48.61", "26.49.41"} {
		runtimeDir := filepath.Join(installlayout.VersionDir(prefix, rel), "vpp", "runtime")
		if err := os.MkdirAll(runtimeDir, 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(runtimeDir, "manifest.json"), []byte(`{"version":"26.06"}`), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	// Refuse removal when running daemon owns 26.49.41.
	busyRT := newTestVersionRuntime(prefix, "26.49.41")
	busyRT.service = &stubVersionService{
		available: true,
		running:   true,
		activeExe: filepath.Join(installlayout.VersionDir(prefix, "26.49.41"), installlayout.BinaryName),
	}
	if _, err := busyRT.checkUninstallVersion([]string{"26.49.41"}); err == nil {
		t.Fatal("checkUninstallVersion allowed deleting active running version")
	}

	// Removing stopped 26.48.61 deletes its ze and vpp/ while keeping 26.49.41/vpp intact.
	plan, err := busyRT.checkUninstallVersion([]string{"26.48.61"})
	if err != nil {
		t.Fatalf("checkUninstallVersion(26.48.61): %v", err)
	}
	if err := removeVersionDir(plan.zeHome, plan.release); err != nil {
		t.Fatalf("removeVersionDir: %v", err)
	}
	if _, err := os.Stat(filepath.Join(zeHome, "26.48.61")); !os.IsNotExist(err) {
		t.Errorf("removed version directory 26.48.61 still exists")
	}
	if _, err := os.Stat(filepath.Join(zeHome, "26.49.41", "vpp", "runtime", "manifest.json")); err != nil {
		t.Errorf("sibling version 26.49.41 VPP runtime was affected: %v", err)
	}
}
