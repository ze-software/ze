//go:build integration && linux

// Design: docs/research/vpp-deployment-reference.md -- child unpack leaves parent VmLck below 1 MiB.
package vpp

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/core/programbundle"
)

func readSelfVmLckBytes(t *testing.T) int64 {
	t.Helper()
	data, err := os.ReadFile("/proc/self/status")
	if err != nil {
		t.Fatalf("read /proc/self/status: %v", err)
	}
	for line := range strings.Lines(string(data)) {
		val, ok := strings.CutPrefix(line, "VmLck:")
		if !ok {
			continue
		}
		kbStr := strings.TrimSuffix(strings.TrimSpace(val), " kB")
		kb, err := strconv.ParseInt(kbStr, 10, 64)
		if err != nil {
			t.Fatalf("parse VmLck line %q: %v", line, err)
		}
		return kb * 1024
	}
	t.Fatal("missing VmLck entry in /proc/self/status")
	return 0
}

// TestUnpackLeavesNothingLocked verifies AC-40 / A-22: unpacking a multi-MiB
// VPP bundle in the child unpack process adds less than 1 MiB to the parent's
// locked memory under mlockall(MCL_CURRENT | MCL_FUTURE | MCL_ONFAULT).
func TestUnpackLeavesNothingLocked(t *testing.T) {
	if os.Getenv("ZE_TEST_UNPACK_HELPER") == "1" {
		setupTestEmbedDir(t, os.Getenv("ZE_TEST_VPP_EMBED_DIR"))
		if _, err := unpackEmbeddedVPPTo(os.Getenv("ZE_TEST_UNPACK_DEST")); err != nil {
			t.Fatalf("helper unpackEmbeddedVPPTo: %v", err)
		}
		return
	}

	embedDir := t.TempDir()
	// 4 MiB payload guarantees any accidental parent-process buffer retention
	// exceeds the 1 MiB ceiling if not isolated in the unpack child.
	manifestJSON, archive, _ := buildTestVPPBundlePayload(t, PinnedBundleIdentity(), false, 4<<20)
	if err := os.WriteFile(filepath.Join(embedDir, programbundle.ManifestFileName), manifestJSON, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(embedDir, bundleArchiveFileName), archive, 0o644); err != nil {
		t.Fatal(err)
	}

	if err := unix.Mlockall(unix.MCL_CURRENT | unix.MCL_FUTURE | unix.MCL_ONFAULT); err != nil {
		t.Fatalf("Mlockall(MCL_CURRENT|MCL_FUTURE|MCL_ONFAULT): %v", err)
	}
	t.Cleanup(func() { _ = unix.Munlockall() })

	before := readSelfVmLckBytes(t)

	dest := filepath.Join(t.TempDir(), componentVPP)
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), exe, "-test.run=^TestUnpackLeavesNothingLocked$")
	cmd.Env = append(os.Environ(),
		"ZE_TEST_UNPACK_HELPER=1",
		"ZE_TEST_VPP_EMBED_DIR="+embedDir,
		"ZE_TEST_UNPACK_DEST="+dest,
	)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("child unpack failed: %v\n%s", err, string(out))
	}

	manifest, err := programbundle.ParseManifest(manifestJSON)
	if err != nil {
		t.Fatal(err)
	}
	if err := programbundle.VerifyDir(filepath.Join(dest, programbundle.RuntimeSubdir), manifest); err != nil {
		t.Fatalf("VerifyDir after child unpack: %v", err)
	}

	after := readSelfVmLckBytes(t)
	delta := after - before
	if delta >= 1<<20 {
		t.Fatalf("parent VmLck grew by %d bytes (before=%d, after=%d), want < 1 MiB", delta, before, after)
	}
}
