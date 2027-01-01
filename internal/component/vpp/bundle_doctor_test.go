package vpp

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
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
	setupTestRunDir(t, runDir)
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
	setupTestRunDir(t, files.dir)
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

// VALIDATES: ze doctor in a process that lacks the ZE_FOLDER of ze.service judges the
// folder that the daemon wrote into startup.conf, and with ZE_FOLDER that folder. A
// startup.conf without the line leaves the question to the process.
// PREVENTS: a report about a start from memory on a host that starts VPP from files,
// and a damaged folder that ze doctor never looks at.
func TestDoctorFollowsTheChoiceOfTheDaemon(t *testing.T) {
	setupTestZeFolder(t, "")
	embedTestBundle(t, false)
	stubMemoryCheck(t, programbundle.ErrMemoryForbidden)
	runDir := t.TempDir()
	setupTestRunDir(t, runDir)
	installed := filepath.Join(t.TempDir(), componentVPP)
	writeTestVPPBundleDir(t, installed, PinnedBundleIdentity(), false)
	write := func(text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(runDir, vppStartupConfFile), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	codes := func() []string {
		t.Helper()
		found := []string{}
		for _, finding := range vppBundleDoctorCheck().Check(diagnostic.DoctorCheckContext{Tree: enabledManagedVPPTree()}) {
			found = append(found, finding.Code)
		}
		return found
	}
	want := func(when string, code ...string) {
		t.Helper()
		if got := codes(); !slices.Equal(got, code) {
			t.Errorf("%s: the doctor reports %q, want %q", when, got, code)
		}
	}

	want("no startup.conf", doctorVPPMemoryRefusedCode)
	write("plugins {\n  path " + installed + "/lib/vpp_plugins\n}\n")
	want("VPP from files")
	write("plugins {\n  path /ze-memory/lib/vpp_plugins\n}\n")
	want("VPP from memory", doctorVPPMemoryRefusedCode)
	write("plugins {\n}\n")
	want("no path line", doctorVPPMemoryRefusedCode)

	write("plugins {\n  path " + installed + "/lib/vpp_plugins\n}\n")
	if err := os.WriteFile(filepath.Join(installed, vppPluginDir, "acl_plugin.so"), []byte("bad"), 0o600); err != nil {
		t.Fatal(err)
	}
	want("a damaged folder", doctorVPPBundleDamagedCode)
	setupTestZeFolder(t, t.TempDir())
	want("ZE_FOLDER of its own", doctorVPPBundleMissingCode)
}

// VALIDATES: a user who may not enter the run folder gets one warning, which says
// that Ze cannot tell, and no claim about the next start.
// PREVENTS: the same cause in two findings.
func TestDoctorWarnsOnceAboutAClosedRunFolder(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root enters every folder")
	}
	runDir := filepath.Join(t.TempDir(), "run")
	if err := os.Mkdir(runDir, 0o000); err != nil {
		t.Fatal(err)
	}
	setupTestRunDir(t, runDir)
	setupTestZeFolder(t, "")
	embedTestBundle(t, false)
	stubMemoryCheck(t, nil)
	got := vppBundleDoctorCheck().Check(diagnostic.DoctorCheckContext{Tree: enabledManagedVPPTree()})
	if len(got) != 1 {
		t.Fatalf("the doctor gives %d findings, want one: %+v", len(got), got)
	}
	if got[0].Code != codeDoctorVPPProcess || got[0].Severity != diagnostic.SeverityWarning {
		t.Fatalf("the doctor reports %+v, want a warning with %s", got[0], codeDoctorVPPProcess)
	}
}

// VALIDATES: a refusal beside a VPP that was accepted and runs is no finding, as
// after a start that somebody tried by hand. It is one again when that process is
// gone, when its number belongs to another process, and for a VPP that was refused.
// PREVENTS: a doctor that reports a refused start while VPP is in use.
func TestDoctorIgnoresTheRefusalBesideAVPPInUse(t *testing.T) {
	files := vppStartFiles{dir: t.TempDir()}
	setupTestRunDir(t, files.dir)
	setupTestZeFolder(t, "")
	embedTestBundle(t, false)
	stubMemoryCheck(t, nil)
	realInode := pidfdInodeFn
	t.Cleanup(func() { pidfdInodeFn = realInode })
	refusal := &bundleRefusalError{Code: doctorVPPMemoryShortCode, Message: "by hand", Why: "why", Fix: "fix"}
	record := StartRecord{PID: 42, PidfdInode: checkTestInode}
	if err := errors.Join(files.writeRefusal(refusal), writeStartRecordAtomic(files.path(vppStartRecordFile), record)); err != nil {
		t.Fatal(err)
	}
	usable := startCheck{PidfdInode: checkTestInode, Verdict: startVerdictUsable}
	refused := startCheck{PidfdInode: checkTestInode, Verdict: startVerdictRefused, Refusal: &startRefusal{Code: "c", Problem: "p", Fix: "f"}}
	for name, tc := range map[string]struct {
		check    startCheck
		inode    uint64
		err      error
		findings int
	}{
		"in use":          {check: usable, inode: checkTestInode},
		"ended":           {check: usable, err: os.ErrNotExist, findings: 1},
		"another process": {check: usable, inode: checkTestInode + 1, findings: 1},
		"refused":         {check: refused, inode: checkTestInode, findings: 1},
	} {
		t.Run(name, func(t *testing.T) {
			if err := files.writeCheck(tc.check); err != nil {
				t.Fatal(err)
			}
			pidfdInodeFn = func(pid int) (uint64, error) {
				if pid != record.PID {
					t.Errorf("the doctor looks for the process %d, want %d", pid, record.PID)
				}
				return tc.inode, tc.err
			}
			if got := storedStartFindings(files); len(got) != tc.findings {
				t.Errorf("the doctor reports %+v, want %d findings", got, tc.findings)
			}
		})
	}
}
