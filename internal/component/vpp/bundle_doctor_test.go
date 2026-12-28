package vpp

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/diagnostic"
)

func enabledManagedVPPTree() *config.Tree {
	tree := config.NewTree()
	tree.GetOrCreateContainer(componentVPP).Set("enabled", "true")
	return tree
}

func TestBundleDoctorCheck(t *testing.T) {
	for _, code := range []string{
		doctorVPPBundleMissingCode,
		doctorVPPBundleMismatchCode,
		doctorVPPBundleDamagedCode,
		doctorVPPFilesWriteCode,
	} {
		meta := diagnostic.Lookup(code)
		if meta == nil {
			t.Fatalf("diagnostic.Lookup(%q) = nil", code)
		}
		if meta.Title == "" || meta.Description == "" || len(meta.Examples) == 0 {
			t.Fatalf("incomplete diagnostic metadata for %s: %+v", code, meta)
		}
	}

	chk := vppBundleDoctorCheck()

	t.Run("ignores absent disabled or external vpp", func(t *testing.T) {
		setupTestEmbedDir(t, "")
		setupTestZeFolder(t, t.TempDir())

		if diags := chk.Check(diagnostic.DoctorCheckContext{}); len(diags) != 0 {
			t.Fatalf("Check(nil) = %+v, want none", diags)
		}
		disabled := config.NewTree()
		disabled.GetOrCreateContainer(componentVPP).Set("enabled", "false")
		if diags := chk.Check(diagnostic.DoctorCheckContext{Tree: disabled}); len(diags) != 0 {
			t.Fatalf("Check(disabled) = %+v, want none", diags)
		}
		external := config.NewTree()
		c := external.GetOrCreateContainer(componentVPP)
		c.Set("enabled", "true")
		c.Set("external", "true")
		if diags := chk.Check(diagnostic.DoctorCheckContext{Tree: external}); len(diags) != 0 {
			t.Fatalf("Check(external) = %+v, want none", diags)
		}
	})

	t.Run("missing without embedded payload or host binary", func(t *testing.T) {
		setupTestEmbedDir(t, "")
		setupTestZeFolder(t, t.TempDir())
		prevSys := systemVPPExistsFn
		systemVPPExistsFn = func() (bool, error) { return false, nil }
		t.Cleanup(func() { systemVPPExistsFn = prevSys })

		diags := chk.Check(diagnostic.DoctorCheckContext{Tree: enabledManagedVPPTree()})
		if len(diags) != 1 {
			t.Fatalf("got %d diagnostics, want 1: %+v", len(diags), diags)
		}
		if diags[0].Code != doctorVPPBundleMissingCode {
			t.Fatalf("Code = %q, want %q", diags[0].Code, doctorVPPBundleMissingCode)
		}
		if diags[0].Fix == "" {
			t.Fatal("Fix is empty")
		}
	})

	t.Run("missing notes host /usr/bin/vpp left unused", func(t *testing.T) {
		setupTestEmbedDir(t, "")
		setupTestZeFolder(t, t.TempDir())
		prevSys := systemVPPExistsFn
		systemVPPExistsFn = func() (bool, error) { return true, nil }
		t.Cleanup(func() { systemVPPExistsFn = prevSys })

		diags := chk.Check(diagnostic.DoctorCheckContext{Tree: enabledManagedVPPTree()})
		if len(diags) != 1 {
			t.Fatalf("got %d diagnostics, want 1: %+v", len(diags), diags)
		}
		if diags[0].Code != doctorVPPBundleMissingCode {
			t.Fatalf("Code = %q, want %q", diags[0].Code, doctorVPPBundleMissingCode)
		}
		if !strings.Contains(diags[0].Message, systemVPPBinaryPath) {
			t.Fatalf("Message %q does not mention unused %s", diags[0].Message, systemVPPBinaryPath)
		}
	})

	t.Run("missing with embedded payload warns before unpack", func(t *testing.T) {
		setupTestZeFolder(t, t.TempDir())
		embedDir := t.TempDir()
		manifestJSON, archive, _ := buildTestVPPBundlePayload(t, PinnedBundleIdentity(), false, 0)
		if err := os.WriteFile(filepath.Join(embedDir, "manifest.json"), manifestJSON, 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(embedDir, bundleArchiveFileName), archive, 0o644); err != nil {
			t.Fatal(err)
		}
		setupTestEmbedDir(t, embedDir)

		diags := chk.Check(diagnostic.DoctorCheckContext{Tree: enabledManagedVPPTree()})
		if len(diags) != 1 {
			t.Fatalf("got %d diagnostics, want 1: %+v", len(diags), diags)
		}
		if diags[0].Code != doctorVPPBundleMissingCode || diags[0].Severity != diagnostic.SeverityWarning {
			t.Fatalf("got %+v, want warning with %s", diags[0], doctorVPPBundleMissingCode)
		}
	})

	t.Run("identity mismatch names both found and expected", func(t *testing.T) {
		setupTestEmbedDir(t, "")
		folder := t.TempDir()
		setupTestZeFolder(t, folder)

		other := BundlePin{
			Version:      "25.10",
			SourceCommit: "1111111111111111111111111111111111111111",
			PatchDigest:  "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb",
		}
		writeTestVPPBundleDir(t, filepath.Join(folder, componentVPP), other, false)

		diags := chk.Check(diagnostic.DoctorCheckContext{Tree: enabledManagedVPPTree()})
		if len(diags) != 1 {
			t.Fatalf("got %d diagnostics, want 1: %+v", len(diags), diags)
		}
		if diags[0].Code != doctorVPPBundleMismatchCode {
			t.Fatalf("Code = %q, want %q", diags[0].Code, doctorVPPBundleMismatchCode)
		}
		if !strings.Contains(diags[0].Message, other.Version) || !strings.Contains(diags[0].Message, PinnedVPPVersion) {
			t.Fatalf("Message %q missing found/expected versions", diags[0].Message)
		}
	})

	t.Run("altered file names path and expected digest", func(t *testing.T) {
		setupTestEmbedDir(t, "")
		folder := t.TempDir()
		setupTestZeFolder(t, folder)

		bundleDir := filepath.Join(folder, componentVPP)
		writeTestVPPBundleDir(t, bundleDir, PinnedBundleIdentity(), false)
		pluginPath := filepath.Join(bundleDir, "plugins", "acl_plugin.so")
		if err := os.WriteFile(pluginPath, []byte("tampered"), 0o644); err != nil {
			t.Fatal(err)
		}

		diags := chk.Check(diagnostic.DoctorCheckContext{Tree: enabledManagedVPPTree()})
		if len(diags) != 1 {
			t.Fatalf("got %d diagnostics, want 1: %+v", len(diags), diags)
		}
		if diags[0].Code != doctorVPPBundleDamagedCode {
			t.Fatalf("Code = %q, want %q", diags[0].Code, doctorVPPBundleDamagedCode)
		}
		if !strings.Contains(diags[0].Message, "plugins/acl_plugin.so") {
			t.Fatalf("Message %q does not name tampered plugin file", diags[0].Message)
		}
	})

	t.Run("valid bundle produces zero diagnostics", func(t *testing.T) {
		setupTestEmbedDir(t, "")
		folder := t.TempDir()
		setupTestZeFolder(t, folder)
		writeTestVPPBundleDir(t, filepath.Join(folder, componentVPP), PinnedBundleIdentity(), false)

		if diags := chk.Check(diagnostic.DoctorCheckContext{Tree: enabledManagedVPPTree()}); len(diags) != 0 {
			t.Fatalf("expected zero diagnostics for valid bundle, got %+v", diags)
		}
	})
}
