// Design: docs/architecture/appliance/release-build.md -- versioned install layout and launcher
// VALIDATES: spec-release-build AC-33, AC-35, AC-36, AC-37, AC-38, AC-40, AC-41, AC-43, AC-52, AC-54.
// PREVENTS: drift between the POSIX sh launcher and Go's version.CompareReleases,
// invalid or symlinked directories being executed, ZE_VERSION not propagating to
// child processes, unverified tarball extraction when ze is installed, or
// destructive uninstall running when Go's refusal checks fail.

package installlayout_test

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/core/installlayout"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/version"
)

type launcherResult struct {
	stdout   string
	stderr   string
	exitCode int
}

// placeLauncher writes installlayout.LauncherScript to <prefix>/bin/ze (0755)
// and creates <prefix>/lib/ze.
func placeLauncher(t *testing.T, prefix string) (launcherPath, zeHome string) {
	t.Helper()
	launcherPath = installlayout.LauncherPath(prefix)
	zeHome = installlayout.ZeHome(prefix)
	if err := os.MkdirAll(filepath.Dir(launcherPath), 0o750); err != nil {
		t.Fatalf("create launcher dir: %v", err)
	}
	if err := os.MkdirAll(zeHome, 0o750); err != nil {
		t.Fatalf("create ze home: %v", err)
	}
	if err := os.WriteFile(launcherPath, installlayout.LauncherScript, 0o755); err != nil { //nolint:gosec // launcher executable
		t.Fatalf("write launcher: %v", err)
	}
	return launcherPath, zeHome
}

// writeStubVersion installs an executable stand-in ze script under
// <zeHome>/<name>/ze. If body is empty, the stub prints "REL=<name> ENV=<ZE_VERSION> ARGS=<*>".
func writeStubVersion(t *testing.T, zeHome, name, body string) {
	t.Helper()
	dir := filepath.Join(zeHome, name)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatalf("create version dir %s: %v", name, err)
	}
	if body == "" {
		body = "#!/bin/sh\nprintf 'REL=" + name + " ENV=%s ARGS=%s\\n' \"${ZE_VERSION:-}\" \"$*\"\n"
	}
	binPath := filepath.Join(dir, installlayout.BinaryName)
	if err := os.WriteFile(binPath, []byte(body), 0o755); err != nil { //nolint:gosec // test executable stub
		t.Fatalf("write stub ze %s: %v", name, err)
	}
}

// runLauncher executes launcherPath with a clean environment (dropping any
// inherited ZE_VERSION unless explicitly supplied in extraEnv).
func runLauncher(t *testing.T, launcherPath string, extraEnv, args []string) launcherResult {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), launcherPath, args...) //nolint:gosec // test runs embedded launcher in temp dir
	var env []string
	for _, kv := range os.Environ() {
		if strings.HasPrefix(kv, "ZE_VERSION=") {
			continue
		}
		env = append(env, kv)
	}
	cmd.Env = slices.Concat(env, extraEnv)

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	code := 0
	if err != nil {
		exitErr, ok := errors.AsType[*exec.ExitError](err)
		if !ok {
			t.Fatalf("run launcher %s: %v", launcherPath, err)
		}
		code = exitErr.ExitCode()
	}
	return launcherResult{
		stdout:   stdout.String(),
		stderr:   stderr.String(),
		exitCode: code,
	}
}

// writeReleaseTarball creates a .tar.gz archive holding usr/local/bin/ze and
// usr/local/lib/ze/<release>/ze with final-path member names (no leading slash).
func writeReleaseTarball(t *testing.T, archivePath, release, markerText string) {
	t.Helper()
	f, err := os.Create(archivePath) //nolint:gosec // test temp archive
	if err != nil {
		t.Fatalf("create tarball: %v", err)
	}
	gz := gzip.NewWriter(f)
	tw := tar.NewWriter(gz)

	stub := []byte("#!/bin/sh\nprintf '" + markerText + "\\n'\n")
	members := []struct {
		name string
		data []byte
		mode int64
	}{
		{name: "usr/local/bin/ze", data: installlayout.LauncherScript, mode: 0o755},
		{name: "usr/local/lib/ze/" + release + "/LICENSE", data: []byte("BSD-3-Clause\n"), mode: 0o644},
		{name: "usr/local/lib/ze/" + release + "/README.md", data: []byte("Ze " + release + "\n"), mode: 0o644},
		{name: "usr/local/lib/ze/" + release + "/ze", data: stub, mode: 0o755},
	}
	for _, m := range members {
		hdr := &tar.Header{
			Name:     m.name,
			Mode:     m.mode,
			Size:     int64(len(m.data)),
			Typeflag: tar.TypeReg,
		}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatalf("write tar header %s: %v", m.name, err)
		}
		if _, err := tw.Write(m.data); err != nil {
			t.Fatalf("write tar body %s: %v", m.name, err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatalf("close tar: %v", err)
	}
	if err := gz.Close(); err != nil {
		t.Fatalf("close gzip: %v", err)
	}
	if err := f.Close(); err != nil {
		t.Fatalf("close file: %v", err)
	}
}

// VALIDATES: spec-release-build AC-35. The POSIX sh launcher script and Go's
// SelectVersion / version.CompareReleases pick the exact same latest release
// across ISO weeks, week 53 of a 53-week year, the ISO new year, octal-trap
// 08/09 fields, weekdays 1-7 within a week, and releases 0-9 within a day.
// PREVENTS: a release, weekday or week compared in the wrong order, octal
// arithmetic errors on 08/09, or shell/Go disagreement on valid release ordering.
func TestLauncherAgreesWithReleaseOrder(t *testing.T) {
	sets := []struct {
		name     string
		releases []string
		want     string
	}{
		{
			name:     "release order within a day",
			releases: []string{"26.48.60", "26.48.61", "26.48.62", "26.48.69"},
			want:     "26.48.69",
		},
		{
			name:     "week beats weekday and release",
			releases: []string{"26.48.61", "26.48.79", "26.49.10"},
			want:     "26.49.10",
		},
		{
			name:     "ISO new year and century bounds",
			releases: []string{"00.01.11", "00.52.79", "04.53.11", "26.53.11", "27.01.11", "99.52.11"},
			want:     "99.52.11",
		},
		{
			name:     "octal-trap 08 and 09 fields",
			releases: []string{"08.08.18", "08.09.19", "09.08.18", "09.09.18", "09.09.19"},
			want:     "09.09.19",
		},
		{
			name:     "week 53 of a 53-week ISO year",
			releases: []string{"26.52.79", "26.53.11"},
			want:     "26.53.11",
		},
		{
			name:     "a later weekday beats every release of an earlier one",
			releases: []string{"26.48.19", "26.48.20", "26.48.79"},
			want:     "26.48.79",
		},
	}

	for _, tc := range sets {
		t.Run(tc.name, func(t *testing.T) {
			prefix := filepath.Join(t.TempDir(), "usr", "local")
			launcherPath, zeHome := placeLauncher(t, prefix)
			for _, rel := range tc.releases {
				writeStubVersion(t, zeHome, rel, "")
			}

			// Verify version.CompareReleases agrees with tc.want.
			sorted := slices.Clone(tc.releases)
			slices.SortFunc(sorted, func(a, b string) int {
				return version.CompareReleases(b, a)
			})
			if sorted[0] != tc.want {
				t.Fatalf("CompareReleases newest = %q, want %q", sorted[0], tc.want)
			}

			// Verify Go SelectVersion agrees.
			selected, err := installlayout.SelectVersion(zeHome, "")
			if err != nil {
				t.Fatalf("SelectVersion: %v", err)
			}
			if selected.Release != tc.want {
				t.Fatalf("SelectVersion = %q, want %q", selected.Release, tc.want)
			}

			// Verify real POSIX sh launcher agrees.
			res := runLauncher(t, launcherPath, nil, []string{"version"})
			if res.exitCode != 0 {
				t.Fatalf("launcher exit %d: stderr=%s", res.exitCode, res.stderr)
			}
			wantOut := "REL=" + tc.want + " ENV=" + tc.want + " ARGS=version\n"
			if res.stdout != wantOut {
				t.Fatalf("launcher stdout = %q, want %q", res.stdout, wantOut)
			}
		})
	}
}

// VALIDATES: spec-release-build AC-35. Both the launcher and ListVersions ignore
// dot-prefixed dirs, symlinks, dirs missing ze, non-executable ze, symlinked ze,
// plain files, four-digit years, weeks outside the ISO year, and invalid weekdays.
// PREVENTS: a staging dir, symlink, or malformed entry from being executed.
func TestLauncherIgnoresWhatIsNotAVersion(t *testing.T) {
	prefix := filepath.Join(t.TempDir(), "usr", "local")
	launcherPath, zeHome := placeLauncher(t, prefix)

	valid := []string{"26.48.61", "26.48.62", "26.48.70", "26.49.11"}
	for _, rel := range valid {
		writeStubVersion(t, zeHome, rel, "")
	}

	// Dot-prefixed staging directory with a valid-looking executable.
	writeStubVersion(t, zeHome, ".26.50.31", "")
	writeStubVersion(t, zeHome, ".staging-99", "")

	// Symlink directory named like a newer release.
	if err := os.Symlink(filepath.Join(zeHome, "26.48.61"), filepath.Join(zeHome, "26.50.31")); err != nil {
		t.Fatalf("create symlink dir: %v", err)
	}

	// Directory with no ze binary.
	if err := os.MkdirAll(filepath.Join(zeHome, "26.50.30"), 0o750); err != nil {
		t.Fatalf("create empty version dir: %v", err)
	}

	// Directory with non-executable ze.
	nonExecDir := filepath.Join(zeHome, "26.50.29")
	if err := os.MkdirAll(nonExecDir, 0o750); err != nil {
		t.Fatalf("create non-exec dir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(nonExecDir, "ze"), []byte("#!/bin/sh\necho bad\n"), 0o644); err != nil { //nolint:gosec // test fixture
		t.Fatalf("write non-exec ze: %v", err)
	}

	// Directory with symlinked ze binary.
	symBinDir := filepath.Join(zeHome, "26.50.28")
	if err := os.MkdirAll(symBinDir, 0o750); err != nil {
		t.Fatalf("create symlink-bin dir: %v", err)
	}
	if err := os.Symlink(filepath.Join(zeHome, "26.48.61", "ze"), filepath.Join(symBinDir, "ze")); err != nil {
		t.Fatalf("create symlink ze: %v", err)
	}

	// Plain file named "current".
	if err := os.WriteFile(filepath.Join(zeHome, "current"), []byte("26.48.61\n"), 0o600); err != nil {
		t.Fatalf("write current file: %v", err)
	}

	// Four-digit year, week 53 of a 52-week year, week 00, weekday 0, weekday 8,
	// wrong widths, and the superseded YY.MM.DD.N form.
	for _, invalid := range []string{"2026.48.61", "27.53.11", "26.00.11", "26.49.01", "26.49.81", "26.49.1", "26.49.011", "26.11.28.1"} {
		writeStubVersion(t, zeHome, invalid, "")
	}

	// Go ListVersions must return only the 4 valid releases, newest-first.
	entries, err := installlayout.ListVersions(zeHome)
	if err != nil {
		t.Fatalf("ListVersions: %v", err)
	}
	var got []string
	for _, e := range entries {
		got = append(got, e.Release)
	}
	wantOrder := []string{"26.49.11", "26.48.70", "26.48.62", "26.48.61"}
	if !slices.Equal(got, wantOrder) {
		t.Fatalf("ListVersions = %v, want %v", got, wantOrder)
	}

	// Launcher must choose 26.49.11.
	res := runLauncher(t, launcherPath, nil, []string{"version"})
	if res.exitCode != 0 {
		t.Fatalf("launcher exit %d: %s", res.exitCode, res.stderr)
	}
	if !strings.Contains(res.stdout, "REL=26.49.11 ") {
		t.Fatalf("launcher stdout = %q, want 26.49.11", res.stdout)
	}

	// Removing 26.49.11 makes the launcher choose 26.48.70.
	if err := os.RemoveAll(filepath.Join(zeHome, "26.49.11")); err != nil {
		t.Fatalf("remove 26.49.11: %v", err)
	}
	res = runLauncher(t, launcherPath, nil, []string{"version"})
	if res.exitCode != 0 {
		t.Fatalf("launcher exit after delete %d: %s", res.exitCode, res.stderr)
	}
	if !strings.Contains(res.stdout, "REL=26.48.70 ") {
		t.Fatalf("launcher stdout after delete = %q, want 26.48.70", res.stdout)
	}
}

// VALIDATES: spec-release-build AC-36. Setting ZE_VERSION=26.48.61 runs 26.48.61
// and exports ZE_VERSION so a child invoking ze via PATH also runs 26.11.28.
// PREVENTS: child plugins resolving a newer release installed after parent start.
func TestLauncherVariable(t *testing.T) {
	prefix := filepath.Join(t.TempDir(), "usr", "local")
	launcherPath, zeHome := placeLauncher(t, prefix)

	parentBody := "#!/bin/sh\n" +
		"if [ \"${1:-}\" = \"child\" ]; then\n" +
		"  printf 'CHILD=26.48.61 ENV=%s\\n' \"${ZE_VERSION:-}\"\n" +
		"  exit 0\n" +
		"fi\n" +
		"printf 'PARENT=26.48.61 ENV=%s\\n' \"${ZE_VERSION:-}\"\n" +
		"ze child\n"
	writeStubVersion(t, zeHome, "26.48.61", parentBody)
	writeStubVersion(t, zeHome, "26.49.41", "#!/bin/sh\nprintf 'WRONG=26.49.41\\n'\n")

	binDir := filepath.Dir(launcherPath)
	pathEnv := "PATH=" + binDir + string(os.PathListSeparator) + os.Getenv("PATH")
	res := runLauncher(t, launcherPath, []string{pathEnv, "ZE_VERSION=26.48.61"}, []string{"run"})
	if res.exitCode != 0 {
		t.Fatalf("launcher exit %d: stderr=%s", res.exitCode, res.stderr)
	}
	want := "PARENT=26.48.61 ENV=26.48.61\nCHILD=26.48.61 ENV=26.48.61\n"
	if res.stdout != want {
		t.Fatalf("stdout = %q, want %q", res.stdout, want)
	}
}

// VALIDATES: spec-release-build AC-37, AC-38, and Q-8 (a). Missing ZE_VERSION
// exits 2 naming the value, Ze home, installed versions, and the fix command on
// the last line; empty Ze home exits 2 naming Ze home and install command; bare
// uninstall exits 1 naming both explicit forms.
// PREVENTS: silent fallback on invalid ZE_VERSION or opaque shell errors.
func TestLauncherRefusals(t *testing.T) {
	t.Run("missing requested ZE_VERSION", func(t *testing.T) {
		prefix := filepath.Join(t.TempDir(), "usr", "local")
		launcherPath, zeHome := placeLauncher(t, prefix)
		writeStubVersion(t, zeHome, "26.48.61", "")
		writeStubVersion(t, zeHome, "26.49.41", "")

		res := runLauncher(t, launcherPath, []string{"ZE_VERSION=26.40.41"}, []string{"show", "version"})
		if res.exitCode != 2 {
			t.Fatalf("exit = %d, want 2; stderr=%s", res.exitCode, res.stderr)
		}
		if res.stdout != "" {
			t.Fatalf("unexpected stdout: %q", res.stdout)
		}
		for _, want := range []string{"26.40.41", zeHome, "26.48.61", "26.49.41"} {
			if !strings.Contains(res.stderr, want) {
				t.Errorf("stderr missing %q:\n%s", want, res.stderr)
			}
		}
		lines := strings.Split(strings.TrimSpace(res.stderr), "\n")
		lastLine := lines[len(lines)-1]
		if !strings.HasPrefix(lastLine, "fix: ") || !strings.Contains(lastLine, "env -u ZE_VERSION ze show version") {
			t.Errorf("last line = %q, want fix command without ZE_VERSION", lastLine)
		}

		// Go SelectVersion returns an opererr.Error naming the same facts.
		_, err := installlayout.SelectVersion(zeHome, "26.40.41")
		opErr, ok := errors.AsType[*opererr.Error](err)
		if !ok {
			t.Fatalf("SelectVersion error = %T, want *opererr.Error", err)
		}
		for _, want := range []string{"26.40.41", zeHome, "26.48.61", "26.49.41"} {
			if !strings.Contains(opErr.Error(), want) {
				t.Errorf("SelectVersion error missing %q:\n%s", want, opErr.Error())
			}
		}
	})

	t.Run("empty ze home direct and packaged", func(t *testing.T) {
		cases := []struct {
			name    string
			method  string
			wantFix string
		}{
			{name: "direct", method: "", wantFix: "tar -C / -xzf"},
			{name: "deb", method: installlayout.InstallMethodDeb, wantFix: "apt install --reinstall ze"},
			{name: "rpm", method: installlayout.InstallMethodRPM, wantFix: "dnf reinstall ze"},
			{name: "homebrew", method: installlayout.InstallMethodHomebrew, wantFix: "brew reinstall ze"},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				prefix := filepath.Join(t.TempDir(), "usr", "local")
				launcherPath, zeHome := placeLauncher(t, prefix)
				if tc.method != "" {
					marker := installlayout.InstallMethodPath(prefix)
					if err := os.MkdirAll(filepath.Dir(marker), 0o750); err != nil {
						t.Fatalf("mkdir marker dir: %v", err)
					}
					if err := os.WriteFile(marker, []byte(tc.method+"\n"), 0o600); err != nil {
						t.Fatalf("write marker: %v", err)
					}
				}
				res := runLauncher(t, launcherPath, nil, []string{"version"})
				if res.exitCode != 2 {
					t.Fatalf("exit = %d, want 2; stderr=%s", res.exitCode, res.stderr)
				}
				if !strings.Contains(res.stderr, zeHome) {
					t.Errorf("stderr missing ze home %q:\n%s", zeHome, res.stderr)
				}
				lines := strings.Split(strings.TrimSpace(res.stderr), "\n")
				lastLine := lines[len(lines)-1]
				if !strings.Contains(lastLine, tc.wantFix) {
					t.Errorf("last line = %q, want %q", lastLine, tc.wantFix)
				}
			})
		}
	})

	t.Run("bare uninstall refused", func(t *testing.T) {
		prefix := filepath.Join(t.TempDir(), "usr", "local")
		launcherPath, zeHome := placeLauncher(t, prefix)
		writeStubVersion(t, zeHome, "26.48.61", "")

		res := runLauncher(t, launcherPath, nil, []string{"uninstall"})
		if res.exitCode != 1 {
			t.Fatalf("bare uninstall exit = %d, want 1; stderr=%s", res.exitCode, res.stderr)
		}
		for _, want := range []string{"ze uninstall version <release>", "ze uninstall all"} {
			if !strings.Contains(res.stderr, want) {
				t.Errorf("bare uninstall stderr missing %q:\n%s", want, res.stderr)
			}
		}
	})
}

// VALIDATES: spec-release-build AC-41. The launcher runs the checked-in
// testdata/first-release-layout fixture holding ze, LICENSE, and README.md
// (and no vpp/ directory).
// PREVENTS: future launcher changes breaking compatibility with the first
// release's version directory contract.
func TestLauncherRunsFirstReleaseLayout(t *testing.T) {
	fixtureDir := filepath.Join("testdata", "first-release-layout", "26.48.61")
	entries, err := os.ReadDir(fixtureDir)
	if err != nil {
		t.Fatalf("read first-release-layout fixture: %v", err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	slices.Sort(names)
	wantNames := []string{"LICENSE", "README.md", "ze"}
	if !slices.Equal(names, wantNames) {
		t.Fatalf("first-release-layout fixture entries = %v, want %v", names, wantNames)
	}

	prefix := filepath.Join(t.TempDir(), "usr", "local")
	launcherPath, zeHome := placeLauncher(t, prefix)
	dstDir := filepath.Join(zeHome, "26.48.61")
	if err := os.MkdirAll(dstDir, 0o750); err != nil {
		t.Fatalf("mkdir dst: %v", err)
	}
	for _, name := range names {
		data, readErr := os.ReadFile(filepath.Join(fixtureDir, name)) //nolint:gosec // checked-in test fixture
		if readErr != nil {
			t.Fatalf("read fixture %s: %v", name, readErr)
		}
		mode := os.FileMode(0o644)
		if name == installlayout.BinaryName {
			mode = 0o755
		}
		if writeErr := os.WriteFile(filepath.Join(dstDir, name), data, mode); writeErr != nil { //nolint:gosec // test fixture copy
			t.Fatalf("copy fixture %s: %v", name, writeErr)
		}
	}

	res := runLauncher(t, launcherPath, nil, []string{"version"})
	if res.exitCode != 0 {
		t.Fatalf("launcher exit %d: stderr=%s", res.exitCode, res.stderr)
	}
	wantOut := "first-release 26.48.61 ZE_VERSION=26.48.61 args=version\n"
	if res.stdout != wantOut {
		t.Fatalf("stdout = %q, want %q", res.stdout, wantOut)
	}
}

// VALIDATES: spec-release-build AC-54 (N-6 (b)). The launcher selects strictly
// by release order and ZE_VERSION, with no owner or caller-identity checks.
// PREVENTS: introducing uid/id/whoami/stat owner gates into launcher.sh.
func TestLauncherChoosesByOrderOnly(t *testing.T) {
	script := string(installlayout.LauncherScript)
	forbidden := []string{"whoami", "id -u", "id -un", "stat ", "ls -l", "EUID", "UID"}
	for _, token := range forbidden {
		if strings.Contains(script, token) {
			t.Errorf("launcher.sh contains forbidden owner/identity check token %q (violates AC-54 / N-6 (b))", token)
		}
	}

	prefix := filepath.Join(t.TempDir(), "usr", "local")
	launcherPath, zeHome := placeLauncher(t, prefix)
	writeStubVersion(t, zeHome, "26.48.61", "")
	writeStubVersion(t, zeHome, "26.49.41", "")

	res := runLauncher(t, launcherPath, nil, []string{"show", "version"})
	if res.exitCode != 0 {
		t.Fatalf("launcher exit %d: stderr=%s", res.exitCode, res.stderr)
	}
	if res.stderr != "" {
		t.Fatalf("unexpected notice on stderr: %q", res.stderr)
	}
	if !strings.Contains(res.stdout, "REL=26.49.41 ") {
		t.Fatalf("stdout = %q, want 26.49.41", res.stdout)
	}
}

// VALIDATES: spec-release-build AC-33 and AC-52. When a ze version is already
// installed, `ze install release <tarball>` invokes the installed ze to verify
// the archive first and refuses extraction when verification fails; when
// verification succeeds (or when no ze is installed), it extracts cleanly.
// PREVENTS: a tampered release archive being extracted before verification.
func TestInstallReleaseVerifiesFirst(t *testing.T) {
	t.Run("refused verification extracts nothing", func(t *testing.T) {
		root := t.TempDir()
		prefix := filepath.Join(root, "usr", "local")
		launcherPath, zeHome := placeLauncher(t, prefix)

		refusingStub := "#!/bin/sh\n" +
			"if [ \"$1\" = \"install\" ] && [ \"$2\" = \"verify-release\" ]; then\n" +
			"  echo 'ze: signature check failed for release archive' >&2\n" +
			"  exit 1\n" +
			"fi\n" +
			"exit 0\n"
		writeStubVersion(t, zeHome, "26.48.61", refusingStub)

		tarball := filepath.Join(t.TempDir(), "ze_26.49.41_linux_amd64.tar.gz")
		writeReleaseTarball(t, tarball, "26.49.41", "NEW=26.49.41")

		res := runLauncher(t, launcherPath, nil, []string{"install", "release", tarball})
		if res.exitCode != 1 {
			t.Fatalf("exit = %d, want 1; stderr=%s", res.exitCode, res.stderr)
		}
		if !strings.Contains(res.stderr, "signature check failed") {
			t.Errorf("stderr = %q, want signature failure message", res.stderr)
		}
		if _, err := os.Stat(filepath.Join(zeHome, "26.49.41")); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("26.49.41 was placed despite failed verification: err=%v", err)
		}
	})

	t.Run("accepted verification extracts release", func(t *testing.T) {
		root := t.TempDir()
		prefix := filepath.Join(root, "usr", "local")
		launcherPath, zeHome := placeLauncher(t, prefix)
		verifyLog := filepath.Join(t.TempDir(), "verify.log")

		acceptingStub := "#!/bin/sh\n" +
			"if [ \"$1\" = \"install\" ] && [ \"$2\" = \"verify-release\" ]; then\n" +
			"  printf '%s\\n' \"$3\" >'" + verifyLog + "'\n" +
			"  exit 0\n" +
			"fi\n" +
			"exit 0\n"
		writeStubVersion(t, zeHome, "26.48.61", acceptingStub)

		tarball := filepath.Join(t.TempDir(), "ze_26.49.41_linux_amd64.tar.gz")
		writeReleaseTarball(t, tarball, "26.49.41", "NEW=26.49.41")

		res := runLauncher(t, launcherPath, nil, []string{"install", "release", tarball})
		if res.exitCode != 0 {
			t.Fatalf("exit = %d, want 0; stderr=%s", res.exitCode, res.stderr)
		}
		logged, err := os.ReadFile(verifyLog) //nolint:gosec // test log in temp dir
		if err != nil {
			t.Fatalf("verification stub did not run: %v", err)
		}
		if strings.TrimSpace(string(logged)) != tarball {
			t.Fatalf("verify-release received %q, want %q", strings.TrimSpace(string(logged)), tarball)
		}
		if _, err := os.Stat(filepath.Join(zeHome, "26.49.41", "ze")); err != nil {
			t.Fatalf("extracted 26.49.41/ze missing: %v", err)
		}
	})

	t.Run("no installed version extracts directly", func(t *testing.T) {
		root := t.TempDir()
		prefix := filepath.Join(root, "usr", "local")
		launcherPath, zeHome := placeLauncher(t, prefix)

		tarball := filepath.Join(t.TempDir(), "ze_26.48.61_linux_amd64.tar.gz")
		writeReleaseTarball(t, tarball, "26.48.61", "FIRST=26.48.61")

		res := runLauncher(t, launcherPath, nil, []string{"install", "release", tarball})
		if res.exitCode != 0 {
			t.Fatalf("exit = %d, want 0; stderr=%s", res.exitCode, res.stderr)
		}
		if _, err := os.Stat(filepath.Join(zeHome, "26.48.61", "ze")); err != nil {
			t.Fatalf("extracted 26.48.61/ze missing: %v", err)
		}
	})
}

// VALIDATES: spec-release-build AC-40 and AC-52. `ze uninstall version <release>`
// removes the release directory atomically (hide then delete) only after the
// installed ze's `uninstall check-version` exits 0, leaving sibling versions intact.
// PREVENTS: deleting an active or package-managed release when Go checks refuse.
func TestVersionDeleteRemovesDirectory(t *testing.T) {
	t.Run("refused check leaves directory intact", func(t *testing.T) {
		prefix := filepath.Join(t.TempDir(), "usr", "local")
		launcherPath, zeHome := placeLauncher(t, prefix)

		refusingStub := "#!/bin/sh\n" +
			"if [ \"$1\" = \"uninstall\" ] && [ \"$2\" = \"check-version\" ]; then\n" +
			"  echo 'ze: service is running 26.49.41' >&2\n" +
			"  exit 1\n" +
			"fi\n" +
			"exit 0\n"
		writeStubVersion(t, zeHome, "26.48.61", refusingStub)
		writeStubVersion(t, zeHome, "26.49.41", refusingStub)

		res := runLauncher(t, launcherPath, nil, []string{"uninstall", "version", "26.49.41"})
		if res.exitCode != 1 {
			t.Fatalf("exit = %d, want 1; stderr=%s", res.exitCode, res.stderr)
		}
		if _, err := os.Stat(filepath.Join(zeHome, "26.49.41", "ze")); err != nil {
			t.Fatalf("26.49.41 was deleted despite refusal: %v", err)
		}
	})

	t.Run("accepted check removes only targeted release", func(t *testing.T) {
		prefix := filepath.Join(t.TempDir(), "usr", "local")
		launcherPath, zeHome := placeLauncher(t, prefix)

		acceptingStub := "#!/bin/sh\n" +
			"if [ \"$1\" = \"uninstall\" ] && [ \"$2\" = \"check-version\" ] && [ \"$3\" = \"26.49.41\" ]; then\n" +
			"  exit 0\n" +
			"fi\n" +
			"exit 1\n"
		writeStubVersion(t, zeHome, "26.48.61", acceptingStub)
		writeStubVersion(t, zeHome, "26.49.41", acceptingStub)

		res := runLauncher(t, launcherPath, nil, []string{"uninstall", "version", "26.49.41"})
		if res.exitCode != 0 {
			t.Fatalf("exit = %d, want 0; stderr=%s", res.exitCode, res.stderr)
		}
		if _, err := os.Stat(filepath.Join(zeHome, "26.49.41")); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("26.49.41 still exists: err=%v", err)
		}
		if _, err := os.Stat(filepath.Join(zeHome, "26.48.61", "ze")); err != nil {
			t.Fatalf("sibling 26.48.61 was unexpectedly affected: %v", err)
		}
	})
}

// VALIDATES: spec-release-build AC-43 and AC-52. `ze uninstall all` delegates
// refusal checks and service removal to the installed ze first; only on exit 0
// does it delete every version directory, the empty Ze home, and the launcher last.
// PREVENTS: partial uninstall or removing files while a daemon still runs.
func TestUninstallRemovesEveryVersion(t *testing.T) {
	t.Run("refused check leaves all versions and launcher intact", func(t *testing.T) {
		prefix := filepath.Join(t.TempDir(), "usr", "local")
		launcherPath, zeHome := placeLauncher(t, prefix)

		refusingStub := "#!/bin/sh\n" +
			"if [ \"$1\" = \"uninstall\" ] && [ \"$2\" = \"all\" ]; then\n" +
			"  echo 'fix: sudo systemctl stop ze.service' >&2\n" +
			"  exit 1\n" +
			"fi\n" +
			"exit 0\n"
		writeStubVersion(t, zeHome, "26.48.61", refusingStub)
		writeStubVersion(t, zeHome, "26.49.41", refusingStub)

		res := runLauncher(t, launcherPath, nil, []string{"uninstall", "all", "--yes"})
		if res.exitCode != 1 {
			t.Fatalf("exit = %d, want 1; stderr=%s", res.exitCode, res.stderr)
		}
		for _, p := range []string{
			filepath.Join(zeHome, "26.48.61", "ze"),
			filepath.Join(zeHome, "26.49.41", "ze"),
			launcherPath,
		} {
			if _, err := os.Stat(p); err != nil {
				t.Fatalf("expected %s to survive refused uninstall: %v", p, err)
			}
		}
	})

	t.Run("accepted check removes every version, ze home, and launcher", func(t *testing.T) {
		prefix := filepath.Join(t.TempDir(), "usr", "local")
		launcherPath, zeHome := placeLauncher(t, prefix)
		argsLog := filepath.Join(t.TempDir(), "args.log")

		acceptingStub := "#!/bin/sh\n" +
			"if [ \"$1\" = \"uninstall\" ] && [ \"$2\" = \"all\" ]; then\n" +
			"  printf '%s\\n' \"$*\" >'" + argsLog + "'\n" +
			"  exit 0\n" +
			"fi\n" +
			"exit 1\n"
		writeStubVersion(t, zeHome, "26.48.61", acceptingStub)
		writeStubVersion(t, zeHome, "26.49.41", acceptingStub)

		res := runLauncher(t, launcherPath, nil, []string{"uninstall", "all", "--yes"})
		if res.exitCode != 0 {
			t.Fatalf("exit = %d, want 0; stderr=%s", res.exitCode, res.stderr)
		}
		logged, err := os.ReadFile(argsLog) //nolint:gosec // test log in temp dir
		if err != nil {
			t.Fatalf("uninstall all stub did not run: %v", err)
		}
		if strings.TrimSpace(string(logged)) != "uninstall all --yes" {
			t.Fatalf("forwarded args = %q, want %q", strings.TrimSpace(string(logged)), "uninstall all --yes")
		}
		for _, p := range []string{zeHome, launcherPath} {
			if _, statErr := os.Stat(p); !errors.Is(statErr, os.ErrNotExist) {
				t.Fatalf("expected %s to be removed, got err=%v", p, statErr)
			}
		}
	})
}

// VALIDATES: PrefixFromBinary recognizes both versioned (<prefix>/lib/ze/<release>/ze)
// and launcher (<prefix>/bin/ze) paths and rejects invalid releases or unrelated paths.
// PREVENTS: path classification diverging between the layout package and paths.go.
func TestPrefixFromBinary(t *testing.T) {
	tests := []struct {
		path    string
		prefix  string
		release string
		ok      bool
	}{
		{path: "/usr/lib/ze/26.48.61/ze", prefix: "/usr", release: "26.48.61", ok: true},
		{path: "/usr/local/lib/ze/26.48.62/ze", prefix: "/usr/local", release: "26.48.62", ok: true},
		{path: "/opt/ze/lib/ze/26.49.41/ze", prefix: "/opt/ze", release: "26.49.41", ok: true},
		{path: "/lib/ze/26.48.61/ze", prefix: "/", release: "26.48.61", ok: true},
		{path: "/opt/homebrew/Cellar/ze/26.48.61/lib/ze/26.48.61/ze", prefix: "/opt/homebrew/Cellar/ze/26.48.61", release: "26.48.61", ok: true},
		{path: "/usr/local/bin/ze", prefix: "/usr/local", release: "", ok: true},
		{path: "/usr/bin/ze", prefix: "/usr", release: "", ok: true},
		{path: "/bin/ze", prefix: "/", release: "", ok: true},
		{path: "./bin/ze", prefix: ".", release: "", ok: true},
		{path: "/usr/lib/ze/2026.11.28/ze", ok: false},
		{path: "/usr/lib/ze/27.53.11/ze", ok: false},
		{path: "/usr/lib/ze/26.48.61/other", ok: false},
		{path: "/tmp/26.48.61/ze", ok: false},
		{path: "/user/ze", ok: false},
		{path: "ze", ok: false},
	}
	for _, tc := range tests {
		t.Run(tc.path, func(t *testing.T) {
			prefix, release, ok := installlayout.PrefixFromBinary(tc.path)
			if ok != tc.ok {
				t.Fatalf("PrefixFromBinary(%q) ok = %v, want %v", tc.path, ok, tc.ok)
			}
			if prefix != tc.prefix {
				t.Errorf("prefix = %q, want %q", prefix, tc.prefix)
			}
			if release != tc.release {
				t.Errorf("release = %q, want %q", release, tc.release)
			}
		})
	}
}

// VALIDATES: InstallMethod returns "" when absent, accepts deb/rpm/homebrew,
// and returns an operator error for unknown or empty marker content.
// PREVENTS: package-managed installs silently falling back to self-update.
func TestInstallMethod(t *testing.T) {
	t.Run("absent marker", func(t *testing.T) {
		got, err := installlayout.InstallMethod(t.TempDir())
		if err != nil {
			t.Fatalf("InstallMethod on absent marker: %v", err)
		}
		if got != "" {
			t.Fatalf("InstallMethod = %q, want empty", got)
		}
	})

	for _, method := range []string{
		installlayout.InstallMethodDeb,
		installlayout.InstallMethodRPM,
		installlayout.InstallMethodHomebrew,
	} {
		t.Run("valid_"+method, func(t *testing.T) {
			prefix := t.TempDir()
			marker := installlayout.InstallMethodPath(prefix)
			if err := os.MkdirAll(filepath.Dir(marker), 0o750); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(marker, []byte(method+"\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			got, err := installlayout.InstallMethod(prefix)
			if err != nil {
				t.Fatalf("InstallMethod: %v", err)
			}
			if got != method {
				t.Fatalf("InstallMethod = %q, want %q", got, method)
			}
		})
	}

	for _, bad := range []string{"", "snap", "pacman"} {
		t.Run("invalid_"+bad, func(t *testing.T) {
			prefix := t.TempDir()
			marker := installlayout.InstallMethodPath(prefix)
			if err := os.MkdirAll(filepath.Dir(marker), 0o750); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(marker, []byte(bad+"\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			_, err := installlayout.InstallMethod(prefix)
			if _, ok := errors.AsType[*opererr.Error](err); !ok {
				t.Fatalf("InstallMethod(%q) error = %T (%v), want *opererr.Error", bad, err, err)
			}
		})
	}
}
