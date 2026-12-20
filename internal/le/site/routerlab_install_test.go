// Design: docs/architecture/third_party/unkernel.md -- the guest installation record
package site

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// VALIDATES: a failed installation can retry, and a cached start keeps the
// same commit and the user's configuration.
// PREVENTS: leaving an unusable binary beside the next download on a tmpfs
// that fits only one unpacked Ze.
func TestRouterLabInstallRetry(t *testing.T) {
	data, err := os.ReadFile(filepath.Join(nightlyRoot(t), "third_party", "unkernel", "ze-lab.sh")) //nolint:gosec // checkout source
	if err != nil {
		t.Fatal(err)
	}
	// Run the install and cache paths only. Replace the guest root with the
	// command's private working directory and supply already verified files.
	_, body, found := strings.Cut(string(data), "\nunpack_failed() {")
	body, _, end := strings.Cut(body, "\nif ! fetch_ze; then exit 1; fi")
	if !found || !end || !strings.Contains(body, "-C /") || !strings.Contains(body, "/usr/bin/ze") {
		t.Fatal("guest installer boundaries or paths changed")
	}
	body = strings.NewReplacer("/usr/bin/ze", "./usr/bin/ze", "/etc/ze-lab", "./etc/ze-lab", "-C /", "-C .").Replace(body)
	const prelude = `set -eu
download_dir=cache
installed=installed.sha256
ze_archive=ze.tar.gz
config_archive=config.tar.gz
checksums=SHA256SUMS
startup_message() { printf "$@"; }
log_command() { :; }
uptime_cs() { echo 0; }
seconds_since() { echo 0; }
network() { :; }
download() { cp "$1" "$download_dir/$1"; }
verify() { echo "$1" > "$download_dir/$1.sha256"; }
unpack_failed() {`
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "usr", "bin"), 0o750); err != nil {
		t.Fatal(err)
	}
	nightlyExecutable(t, filepath.Join(root, "ze"), `#!/bin/sh
test "$*" = "version --extended" || exit 2
if [ ! -f tried ]; then touch tried; echo "first probe failed" >&2; exit 1; fi
echo 'ze nightly-26.51.40 abcdef123456 (built 2026-12-17T01:00:00Z)'
echo '  commit:   abcdef123456'
`)
	pack := exec.CommandContext(t.Context(), "tar", "-czf", "ze.tar.gz", "ze")
	pack.Dir = root
	if output, err := pack.CombinedOutput(); err != nil {
		t.Fatalf("pack Ze: %v\n%s", err, output)
	}
	const first, second = "etc/ze-lab/Ze1/ze.conf", "etc/ze-lab/Ze2/ze.conf"
	nightlyWrite(t, filepath.Join(root, "config.tar.gz"), nightlyTarGz(t, []string{first, second}, nil))
	nightlyWrite(t, filepath.Join(root, "SHA256SUMS"), nil)
	run := func() (string, error) {
		cmd := exec.CommandContext(t.Context(), "sh")
		cmd.Dir = root
		cmd.Stdin = strings.NewReader(prelude + body + "\nfetch_ze\n")
		output, err := cmd.CombinedOutput()
		return string(output), err
	}
	if log, err := run(); err == nil || !strings.Contains(log, "first probe failed") {
		t.Fatalf("wanted a failed version probe, got %v\n%s", err, log)
	}
	for _, name := range []string{"usr/bin/ze", "installed.sha256"} {
		if _, err := os.Stat(filepath.Join(root, name)); !os.IsNotExist(err) {
			t.Errorf("failed installation left %s: %v", name, err)
		}
	}
	if log, err := run(); err != nil || !strings.Contains(log, "Ze version: ") || strings.Count(log, "abcdef123456") != 1 {
		t.Fatalf("retry did not identify the installed commit once: %v\n%s", err, log)
	}
	config := filepath.Join(root, first)
	nightlyWrite(t, config, []byte("edited"))
	if log, err := run(); err != nil || !strings.Contains(log, "already downloaded") || strings.Count(log, "abcdef123456") != 1 {
		t.Errorf("cached start lost the installed commit: %v\n%s", err, log)
	}
	if got, err := os.ReadFile(config); err != nil || string(got) != "edited" { //nolint:gosec // test output
		t.Errorf("cached start changed the config: %v %q", err, got)
	}
}
