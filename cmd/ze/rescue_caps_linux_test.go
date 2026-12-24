//go:build linux && ze_core

package main

import (
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/core/crashlog"
)

func readProcCapAmb(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile("/proc/self/status")
	if err != nil {
		t.Fatalf("read /proc/self/status: %v", err)
	}
	for line := range strings.SplitSeq(string(data), "\n") {
		if val, ok := strings.CutPrefix(line, "CapAmb:\t"); ok {
			return strings.TrimSpace(val)
		}
	}
	t.Fatal("CapAmb line not found in /proc/self/status")
	return ""
}

// VALIDATES: ambient Linux capabilities are preserved across crashlog.Exec
// self-execution (assumption A-2).
func TestRescueKeepsCapabilities(t *testing.T) {
	if os.Getenv("ZE_TEST_RESCUE_CAPS_STAGE") == "2" {
		want := os.Getenv("ZE_TEST_RESCUE_CAPS_WANT")
		got := readProcCapAmb(t)
		if got != want {
			t.Fatalf("CapAmb after crashlog.Exec = %q, want %q", got, want)
		}
		return
	}
	if os.Getenv("ZE_TEST_RESCUE_CAPS_STAGE") == "1" {
		want := readProcCapAmb(t)
		nextEnv := append(os.Environ(),
			"ZE_TEST_RESCUE_CAPS_STAGE=2",
			"ZE_TEST_RESCUE_CAPS_WANT="+want,
		)
		if err := crashlog.Exec(os.Args[0], os.Args, nextEnv); err != nil {
			t.Fatalf("crashlog.Exec: %v", err)
		}
		return
	}

	cmd := exec.Command(os.Args[0], "-test.run=^TestRescueKeepsCapabilities$")
	cmd.Env = append(os.Environ(), "ZE_TEST_RESCUE_CAPS_STAGE=1")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("cap preservation child failed: %v\n%s", err, string(out))
	}
}
