package vpp

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/programbundle"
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
		doctorVPPMemoryRefusedCode,
		doctorVPPMemoryShortCode,
		doctorVPPModuleMissingCode,
		doctorVPPNotCheckedCode,
	} {
		meta := diagnostic.Lookup(code)
		if meta == nil {
			t.Fatalf("diagnostic.Lookup(%q) = nil", code)
		}
		if meta.Title == "" || meta.Description == "" || len(meta.Examples) == 0 {
			t.Fatalf("incomplete diagnostic metadata for %s: %+v", code, meta)
		}
	}

	runDir := t.TempDir()
	t.Setenv("ZE_TEST_VPP_RUN_DIR", runDir)
	chk := vppBundleDoctorCheck()

	t.Run("ignores absent or disabled vpp", func(t *testing.T) {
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

	t.Run("vpp inside ze is nothing to report", func(t *testing.T) {
		setupTestZeFolder(t, "")
		stubMemoryCheck(t, nil)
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
		if len(diags) != 0 {
			t.Fatalf("got %+v, want nothing for a VPP that was never started", diags)
		}

		stubMemoryCheck(t, programbundle.ErrMemoryForbidden)
		diags = chk.Check(diagnostic.DoctorCheckContext{Tree: enabledManagedVPPTree()})
		if len(diags) != 1 {
			t.Fatalf("got %d diagnostics, want 1: %+v", len(diags), diags)
		}
		if diags[0].Code != doctorVPPMemoryRefusedCode || diags[0].Severity != diagnostic.SeverityError {
			t.Fatalf("got %+v, want an error with %s", diags[0], doctorVPPMemoryRefusedCode)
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
		pluginPath := filepath.Join(bundleDir, vppPluginDir, "acl_plugin.so")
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

// VALIDATES: the doctor of another process reports the refusal that the start
// command or the daemon stored, once, and the VPP that was not checked, with the
// texts of the spec's examples 10 and 11.
// PREVENTS: a refusal that only the journal of the unit holds.
func TestBundleDoctorReportsMemoryRefusal(t *testing.T) {
	files := vppStartFiles{dir: t.TempDir()}
	t.Setenv("ZE_TEST_VPP_RUN_DIR", files.dir)
	setupTestZeFolder(t, "")
	embedTestBundle(t, false)
	stubMemoryCheck(t, nil)
	check := func() []diagnostic.Diagnostic {
		return vppBundleDoctorCheck().Check(diagnostic.DoctorCheckContext{Tree: enabledManagedVPPTree()})
	}

	for _, code := range []string{doctorVPPMemoryRefusedCode, doctorVPPMemoryShortCode, doctorVPPModuleMissingCode} {
		if err := files.writeRefusal(&bundleRefusalError{Code: code, Message: "the problem", Why: "the reason", Fix: "the fix"}); err != nil {
			t.Fatal(err)
		}
		want := diagnostic.Diagnostic{Code: code, Severity: diagnostic.SeverityError, Message: "the problem: the reason", Fix: "the fix"}
		if got := check(); len(got) != 1 || got[0].Code != want.Code || got[0].Message != want.Message || got[0].Fix != want.Fix || got[0].Severity != want.Severity {
			t.Errorf("the doctor reports %+v, want %+v", got, want)
		}
	}

	if err := files.writeRefusal(&bundleRefusalError{Code: doctorVPPMemoryRefusedCode, Message: "the problem", Fix: "the fix"}); err != nil {
		t.Fatal(err)
	}
	stubMemoryCheck(t, programbundle.ErrMemoryForbidden)
	if got := check(); len(got) != 1 {
		t.Errorf("one cause gives %d findings: %+v", len(got), got)
	}
	stubMemoryCheck(t, nil)
	if err := files.remove(vppStartRefusalFile); err != nil {
		t.Fatal(err)
	}

	if err := writeStartRecordAtomic(files.path(vppStartRecordFile), StartRecord{PID: 42, PidfdInode: checkTestInode}); err != nil {
		t.Fatal(err)
	}
	if err := files.writeCheck(startCheck{PidfdInode: checkTestInode, Verdict: startVerdictNotChecked}); err != nil {
		t.Fatal(err)
	}
	got := check()
	if len(got) != 1 || got[0].Code != doctorVPPNotCheckedCode || got[0].Severity != diagnostic.SeverityWarning {
		t.Fatalf("the doctor reports %+v, want the warning %s", got, doctorVPPNotCheckedCode)
	}
	if err := writeStartRecordAtomic(files.path(vppStartRecordFile), StartRecord{PID: 43, PidfdInode: checkTestInode + 1}); err != nil {
		t.Fatal(err)
	}
	if got := check(); len(got) != 0 {
		t.Fatalf("a VPP that started again is still reported: %+v", got)
	}
}
