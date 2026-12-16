// Design: docs/architecture/third_party/unkernel.md -- the lab input record and the lab build identity

package site

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// unkernelSource is the router lab build directory, from this package.
var unkernelSource = filepath.Join("..", "..", "..", "third_party", "unkernel")

// TestRouterLabInputRecord runs the lab build's own scripts on a copy of
// their directory.
//
// VALIDATES: `build-image.sh --lab-inputs` prints exactly the runtime input
// record of `build.sh --runtime-inputs` followed by the SHA-256 lines of
// build-image.sh and ze-lab.sh, `--lab-identity` prints the SHA-256 of that
// record, and the identity changes when the image recipe, the launcher, a
// runtime recipe, the SDK patch or an upstream source changes.
// PREVENTS: a lab build published under the identity of other inputs, so the
// nightly would keep serving an SDK and image that no longer match main.
func TestRouterLabInputRecord(t *testing.T) {
	fixture := routerLabFixture(t)

	runtimeRecord := runUnkernelScript(t, fixture, "build.sh", "--runtime-inputs")
	record := runUnkernelScript(t, fixture, "build-image.sh", "--lab-inputs")
	want := runtimeRecord + digestLine(t, fixture, "build-image.sh") + digestLine(t, fixture, "ze-lab.sh")
	if record != want {
		t.Fatalf("lab input record:\n%s\nwant the runtime input record and the two digests:\n%s", record, want)
	}
	digest := sha256.Sum256([]byte(record))
	identity := runUnkernelScript(t, fixture, "build-image.sh", "--lab-identity")
	if identity != hex.EncodeToString(digest[:])+"\n" {
		t.Fatalf("lab build identity %q, want the SHA-256 of the record %x", identity, digest)
	}

	seen := map[string]string{identity: "the unchanged copy"}
	changed := []string{
		"build-image.sh",
		"ze-lab.sh",
		"build-guest.sh",
		"sdk-guest-network.patch",
		filepath.Join("upstream", "js", "core", "net-fetch.ts"),
	}
	for _, input := range changed {
		appendLine(t, filepath.Join(fixture, input), "# changed by TestRouterLabInputRecord")
		next := runUnkernelScript(t, fixture, "build-image.sh", "--lab-identity")
		if earlier, found := seen[next]; found {
			t.Fatalf("after a change to %s the lab build identity %q is still the one of %s", input, next, earlier)
		}
		seen[next] = "the change to " + input
	}
}

// routerLabFixture copies the scripts, patches and checksums of the router lab
// build directory (every top-level file but the release archives, which
// SHA256SUMS stands for) into a temporary directory, with a small upstream
// tree in a git work tree of its own, as build.sh lists upstream sources
// with git.
func routerLabFixture(t *testing.T) string {
	t.Helper()
	fixture := t.TempDir()
	entries, err := os.ReadDir(unkernelSource)
	if err != nil {
		t.Fatalf("read %s: %v", unkernelSource, err)
	}
	for _, entry := range entries {
		if !entry.Type().IsRegular() {
			continue
		}
		if strings.Contains(entry.Name(), ".tar.") {
			continue
		}
		copyFixtureFile(t, filepath.Join(unkernelSource, entry.Name()), filepath.Join(fixture, entry.Name()))
	}
	upstream := filepath.Join(fixture, "upstream")
	source := filepath.Join(upstream, "js", "core", "net-fetch.ts")
	if err := os.MkdirAll(filepath.Dir(source), 0o750); err != nil {
		t.Fatalf("create %s: %v", filepath.Dir(source), err)
	}
	if err := os.WriteFile(source, []byte("export const routes = {};\n"), 0o600); err != nil {
		t.Fatalf("write %s: %v", source, err)
	}
	if output, err := exec.CommandContext(t.Context(), "git", "-C", upstream, "init", "-q").CombinedOutput(); err != nil {
		t.Fatalf("git init %s: %v\n%s", upstream, err, output)
	}
	return fixture
}

// copyFixtureFile copies one file, keeping its permission bits.
func copyFixtureFile(t *testing.T, from, to string) {
	t.Helper()
	info, err := os.Stat(from)
	if err != nil {
		t.Fatalf("stat %s: %v", from, err)
	}
	body, err := os.ReadFile(from) //nolint:gosec // a file of the checkout's router lab directory
	if err != nil {
		t.Fatalf("read %s: %v", from, err)
	}
	if err := os.WriteFile(to, body, info.Mode().Perm()); err != nil {
		t.Fatalf("write %s: %v", to, err)
	}
}

// runUnkernelScript runs one script of the fixture with bash and answers its
// standard output.
func runUnkernelScript(t *testing.T, fixture, script, argument string) string {
	t.Helper()
	command := exec.CommandContext(t.Context(), "bash", filepath.Join(fixture, script), argument)
	command.Dir = fixture
	output, err := command.Output()
	if err != nil {
		if exitErr, ok := errors.AsType[*exec.ExitError](err); ok {
			t.Fatalf("bash %s %s: %v\n%s", script, argument, err, exitErr.Stderr)
		}
		t.Fatalf("bash %s %s: %v", script, argument, err)
	}
	return string(output)
}

// digestLine answers the line sha256sum prints for one file of the fixture.
func digestLine(t *testing.T, fixture, name string) string {
	t.Helper()
	body, err := os.ReadFile(filepath.Join(fixture, name)) //nolint:gosec // a file of the test's own fixture
	if err != nil {
		t.Fatalf("read %s: %v", name, err)
	}
	digest := sha256.Sum256(body)
	return hex.EncodeToString(digest[:]) + "  " + name + "\n"
}

// appendLine adds one line to the end of a fixture file.
func appendLine(t *testing.T, name, line string) {
	t.Helper()
	file, err := os.OpenFile(name, os.O_APPEND|os.O_WRONLY, 0) //nolint:gosec // a file of the test's own fixture
	if err != nil {
		t.Fatalf("open %s: %v", name, err)
	}
	if _, err := file.WriteString(line + "\n"); err != nil {
		file.Close() //nolint:errcheck,gosec // the write error is the one reported
		t.Fatalf("append to %s: %v", name, err)
	}
	if err := file.Close(); err != nil {
		t.Fatalf("close %s: %v", name, err)
	}
}
