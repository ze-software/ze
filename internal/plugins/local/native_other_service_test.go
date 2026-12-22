//go:build linux

// Design: docs/architecture/cli/plugin-modes.md -- a ze.service that belongs to another installation.

package local

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ze-software/ze/cmd/ze/install"
	"github.com/ze-software/ze/internal/core/installlayout"
)

// VALIDATES: a service that starts the Ze of another prefix stops the removal and
// the installation before anything changes. The message says whose service it is,
// and the printed command uses this prefix's own launcher. That command succeeds.
// PREVENTS: an operator sent to `ze doctor`, or to a --prefix of another Ze.
func TestAnotherInstallationsServiceIsLeftAlone(t *testing.T) {
	const other = "ze.service belongs to another Ze installation: the service unit /etc/systemd/system/ze.service starts /usr/local/bin/ze, not "
	remove := func(rt *nativeRuntime, _ string, flags ...string) int {
		return rt.uninstallAll(append([]string{"--yes"}, flags...))
	}
	for _, tc := range []struct {
		name  string
		flags []string
		run   func(rt *nativeRuntime, prefix string, flags ...string) int
		fix   func(prefix string) string
		done  int // What the printed command answers.
	}{
		{
			name: "removal", run: remove, done: installlayout.ExitRemovalComplete,
			fix: func(string) string { return "uninstall all --no-service" },
		},
		{
			name: "removal with purge", flags: []string{"--purge"}, run: remove, done: installlayout.ExitRemovalComplete,
			fix: func(string) string { return "uninstall all --no-service --purge" },
		},
		{
			name: "installation", done: exitOK,
			run: func(rt *nativeRuntime, prefix string, flags ...string) int {
				return rt.install(append([]string{"--prefix", prefix}, flags...))
			},
			fix: func(prefix string) string { return "install --prefix " + prefix + " --no-service" },
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rt, service, prefix, calls, output := nativeFixture(t)
			launcher := installlayout.LauncherPath(prefix)
			rt.source = filepath.Join(installlayout.VersionDir(prefix, placedRelease), installlayout.BinaryName)
			service.preflightErr = &install.OtherInstallationError{
				Unit: "/etc/systemd/system/ze.service", Program: "/usr/local/bin/ze", Binary: launcher,
			}
			if code := tc.run(rt, prefix, tc.flags...); code != exitError {
				t.Fatalf("code=%d, want a refusal: %s", code, output)
			}
			for _, want := range []string{other + launcher, "fix: sudo " + launcher + " " + tc.fix(prefix) + "\n"} {
				if !strings.Contains(output.String(), want) {
					t.Errorf("refusal lacks %q:\n%s", want, output)
				}
			}
			if got := strings.Join(*calls, " "); got != "preflight" {
				t.Errorf("the refusal called %q, want the check alone", got)
			}
			if _, err := os.Stat(filepath.Join(prefix, "etc", "ze")); !os.IsNotExist(err) {
				t.Errorf("the refusal left a configuration directory: %v", err)
			}

			*calls = nil
			output.Reset()
			if code := tc.run(rt, prefix, append([]string{"--no-service"}, tc.flags...)...); code != tc.done {
				t.Fatalf("the printed command=%d, want %d: %s", code, tc.done, output)
			}
			for _, call := range *calls {
				if call != "bootstrap" {
					t.Errorf("the printed command reached the service: %v", *calls)
				}
			}
		})
	}
}
