// Design: docs/architecture/vpp-direct-start.md -- without systemd, Ze runs its own start command as its child.
package vpp

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/core/env"
)

// childReportPath names the file in which a child of the test says how it was
// started. Only TestChildWithoutSystemdRunsBundleExec sets it, for its own child.
const childReportPath = "ZE_TEST_VPP_CHILD_REPORT"

type childReport struct {
	Program string   `json:"program"`
	Args    []string `json:"args"`
}

// The child is this test binary, and the arguments of ze name no test. So it has to
// stop here: otherwise it would run every test of the package.
func init() {
	path := os.Getenv(childReportPath)
	if path == "" {
		return
	}
	program, err := os.Readlink(ownProgramPath)
	if err == nil {
		err = writeStartFile(path, childReport{Program: program, Args: os.Args})
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "report the command line of the child:", err)
		os.Exit(1)
	}
	os.Exit(0)
}

// VALIDATES: AC-14: on a host without systemd Ze starts its own program as its child,
// under the name ze, with `vpp bundle exec` and the paths of the start record and of
// startup.conf in the run folder. The child itself reports what it was given.
// PREVENTS: a child that is VPP itself or another ze, and a start record that the
// daemon looks for in another place.
func TestChildWithoutSystemdRunsBundleExec(t *testing.T) {
	if err := probePhysicalProcessCapability(); err != nil {
		t.Skipf("Ze starts no VPP on a kernel without pidfs: %v", err)
	}
	prevMode := forcedVPPSystemdModeFn
	forcedVPPSystemdModeFn = func() string { return "off" }
	t.Cleanup(func() { forcedVPPSystemdModeFn = prevMode })
	setupTestZeFolder(t, "")
	embedTestBundle(t, false)
	stubMemoryCheck(t, nil)
	runDir := t.TempDir()
	t.Setenv("ZE_TEST_VPP_RUN_DIR", runDir)
	env.ResetCache()
	t.Cleanup(env.ResetCache)
	reportPath := filepath.Join(t.TempDir(), "child")
	t.Setenv(childReportPath, reportPath)

	// With LCP on, the manager asks for a sysctl of the host.
	settings := managedStartupSettings(t, map[string]any{"enabled": "true", "lcp": map[string]any{"enabled": "false"}})
	settings.APISocket = filepath.Join(runDir, "api.sock")
	ctx, stop := context.WithTimeout(t.Context(), 30*time.Second)
	defer stop()
	ended := make(chan error, 1)
	go func() { ended <- runConfiguredVPP(ctx, settings, newStartupRequirements(settings), false, nil) }()

	var child childReport
	tick := time.NewTicker(10 * time.Millisecond)
	defer tick.Stop()
	for {
		err := readStartFile(reportPath, &child)
		if err == nil {
			break
		}
		if !errors.Is(err, os.ErrNotExist) {
			t.Fatal(err)
		}
		select {
		case err := <-ended:
			t.Fatalf("the manager ended and its child reported nothing: %v", err)
		case <-tick.C:
		}
	}
	// No VPP answers, so the manager would try again until it is stopped.
	stop()
	<-ended

	own, err := os.Readlink(ownProgramPath)
	if err != nil {
		t.Fatal(err)
	}
	if child.Program != own {
		t.Errorf("the child runs %q, want the program of its parent %q", child.Program, own)
	}
	want := []string{"ze", "vpp", "bundle", "exec",
		"--start-record", filepath.Join(runDir, "start-record"),
		"--config", filepath.Join(runDir, "startup.conf")}
	if !slices.Equal(child.Args, want) {
		t.Errorf("the child was started with %q, want %q", child.Args, want)
	}
}
