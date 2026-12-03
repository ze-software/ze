// VALIDATES: spec-release-build AC-15, AC-16, AC-17, AC-32 — Smoke runs
// Debian 12 and Fedora 45 container checks (verifying .deb install/remove,
// unsigned .rpm refusal, signed .rpm install/remove, user ze, /etc/ze mode
// 0700, and tarball extraction) on Linux hosts and local-URL Homebrew formula
// checks on macOS hosts, refusing missing tools or artifacts cleanly.
// PREVENTS: silent skipping when docker/brew is absent, missing AC-17
// unsigned-RPM refusal, or broken local-URL rewriting for macOS formula tests.
package buildrelease

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/core/opererr"
)

type recordedSmokeCall struct {
	name string
	args []string
}

type fakeSmokeRunner struct {
	available map[string]bool
	calls     []recordedSmokeCall
	runErr    error
}

func (f *fakeSmokeRunner) LookPath(file string) (string, error) {
	if f.available[file] {
		return "/usr/bin/" + file, nil
	}
	return "", errors.New("not found: " + file)
}

func (f *fakeSmokeRunner) Run(_ context.Context, name string, args ...string) (string, error) {
	f.calls = append(f.calls, recordedSmokeCall{name: name, args: append([]string(nil), args...)})
	return "ok", f.runErr
}

func TestSmokeLinuxRunsDebianAndFedoraContainers(t *testing.T) {
	repoRoot := t.TempDir()
	keyPath := filepath.Join(repoRoot, filepath.FromSlash(releaseKeyRelPath))
	if err := os.MkdirAll(filepath.Dir(keyPath), 0o750); err != nil {
		t.Fatalf("mkdir key dir: %v", err)
	}
	if err := os.WriteFile(keyPath, []byte("-----BEGIN PGP PUBLIC KEY BLOCK-----\nfake\n-----END PGP PUBLIC KEY BLOCK-----\n"), 0o600); err != nil {
		t.Fatalf("write key: %v", err)
	}

	distDir := t.TempDir()
	for _, name := range []string{
		"ze_" + testBuildTag + "_linux_amd64.tar.gz",
		"ze_" + testBuildTag + "_amd64.deb",
		"ze-" + testBuildTag + "-1.x86_64.rpm",
	} {
		if err := os.WriteFile(filepath.Join(distDir, name), []byte("artifact"), 0o600); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}

	runner := &fakeSmokeRunner{available: map[string]bool{"docker": true}}
	res, err := Smoke(t.Context(), &SmokeOptions{
		RepoRoot: repoRoot,
		Tag:      testBuildTag,
		Dir:      distDir,
		HostOS:   osLinux,
		HostArch: archAMD64,
		Runner:   runner,
	})
	if err != nil {
		t.Fatalf("Smoke(linux): %v", err)
	}
	if len(res.Checks) != 2 {
		t.Fatalf("len(Checks) = %d, want 2", len(res.Checks))
	}
	if len(runner.calls) != 2 {
		t.Fatalf("len(runner.calls) = %d, want 2", len(runner.calls))
	}

	debCall := strings.Join(runner.calls[0].args, " ")
	for _, want := range []string{
		debianSmokeImage,
		"dpkg -i /dist/ze_" + testBuildTag + "_amd64.deb",
		"700 ze:ze",
		"dpkg -r ze",
		"tar -C /tmp/ze-tar-root -xzf /dist/ze_" + testBuildTag + "_linux_amd64.tar.gz",
	} {
		if !strings.Contains(debCall, want) {
			t.Errorf("debian smoke invocation missing %q:\n%s", want, debCall)
		}
	}

	rpmCall := strings.Join(runner.calls[1].args, " ")
	for _, want := range []string{
		fedoraSmokeImage,
		":/keys/ze-release.asc:ro",
		"if rpm -i /dist/ze-" + testBuildTag + "-1.x86_64.rpm",
		"rpm --import /keys/ze-release.asc",
		"rpm -e ze",
		"tar -C /tmp/ze-tar-root -xzf /dist/ze_" + testBuildTag + "_linux_amd64.tar.gz",
	} {
		if !strings.Contains(rpmCall, want) {
			t.Errorf("fedora smoke invocation missing %q:\n%s", want, rpmCall)
		}
	}

	// Missing docker/podman refuses cleanly rather than silently skipping.
	noDocker := &fakeSmokeRunner{available: map[string]bool{}}
	if _, err := Smoke(t.Context(), &SmokeOptions{
		RepoRoot: repoRoot,
		Tag:      testBuildTag,
		Dir:      distDir,
		HostOS:   osLinux,
		HostArch: archAMD64,
		Runner:   noDocker,
	}); err == nil {
		t.Fatal("Smoke without docker/podman succeeded, want refusal")
	} else if _, ok := errors.AsType[*opererr.Error](err); !ok {
		t.Errorf("missing runtime error is %T, want *opererr.Error", err)
	}
}

func TestSmokeDarwinRewritesFormulaToLocalURLs(t *testing.T) {
	distDir := t.TempDir()
	hashes := make(map[string]string)
	for _, tgt := range SupportedTargets() {
		hashes[ArchiveName(testBuildTag, tgt)] = strings.Repeat("a", 64)
	}
	formula, err := RenderFormula(&FormulaOptions{
		Tag:    testBuildTag,
		Hashes: hashes,
	})
	if err != nil {
		t.Fatalf("RenderFormula: %v", err)
	}

	rewritten := RewriteFormulaLocalURLs(formula, distDir)
	if strings.Contains(rewritten, "https://github.com/ze-software/ze/releases/download/") {
		t.Errorf("RewriteFormulaLocalURLs left remote GitHub download URLs:\n%s", rewritten)
	}
	wantLocal := `url "file://` + filepath.ToSlash(filepath.Join(distDir, "ze_"+testBuildTag+"_darwin_arm64.tar.gz")) + `"`
	if !strings.Contains(rewritten, wantLocal) {
		t.Errorf("RewriteFormulaLocalURLs missing %q:\n%s", wantLocal, rewritten)
	}

	if err := os.WriteFile(filepath.Join(distDir, FormulaFile), []byte(formula), 0o600); err != nil {
		t.Fatalf("write ze.rb: %v", err)
	}
	runner := &fakeSmokeRunner{available: map[string]bool{"brew": true}}
	res, err := Smoke(t.Context(), &SmokeOptions{
		Tag:      testBuildTag,
		Dir:      distDir,
		HostOS:   osDarwin,
		HostArch: archARM64,
		Runner:   runner,
	})
	if err != nil {
		t.Fatalf("Smoke(darwin): %v", err)
	}
	if len(res.Checks) != 1 || res.Checks[0].Name != "macos-homebrew" {
		t.Errorf("darwin Smoke checks = %+v, want [macos-homebrew]", res.Checks)
	}
	if len(runner.calls) != 1 || runner.calls[0].name != "brew" {
		t.Errorf("darwin Smoke runner calls = %+v, want 1 brew call", runner.calls)
	}
}
