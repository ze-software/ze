package vpp

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/core/programbundle"
)

func TestStartCommandRunsNothingAfterFailedCheck(t *testing.T) {
	setupTestEmbedDir(t, "")
	bundleDir := t.TempDir()
	writeTestVPPBundleDir(t, bundleDir, PinnedBundleIdentity(), false)

	// Alter a plugin file so verification fails before start record or exec.
	if err := os.WriteFile(filepath.Join(bundleDir, "plugins", "acl_plugin.so"), []byte("bad"), 0o644); err != nil {
		t.Fatal(err)
	}

	execCalls := 0
	prevExec := execProcessFn
	execProcessFn = func(string, []string, []string) error {
		execCalls++
		return nil
	}
	t.Cleanup(func() { execProcessFn = prevExec })

	recordPath := filepath.Join(t.TempDir(), "start-record")
	confPath := filepath.Join(t.TempDir(), "startup.conf")
	var stdout, stderr bytes.Buffer
	rc := runVPPCommand([]string{
		"bundle", "exec",
		"--config", confPath,
		"--start-record", recordPath,
		"--bundle-dir", bundleDir,
	}, &stdout, &stderr)
	if rc == 0 {
		t.Fatal("expected non-zero exit code on tampered bundle")
	}
	if execCalls != 0 {
		t.Fatalf("execProcessFn called %d times after failed verification", execCalls)
	}
	if _, err := os.Stat(recordPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("start record %s should not exist after failed verification, stat err = %v", recordPath, err)
	}
	if !strings.Contains(stderr.String(), "plugins/acl_plugin.so") {
		t.Fatalf("stderr %q did not name tampered file", stderr.String())
	}
}

func TestStartCommandWritesStartRecord(t *testing.T) {
	setupTestEmbedDir(t, "")
	bundleDir := t.TempDir()
	manifestBytes := writeTestVPPBundleDir(t, bundleDir, PinnedBundleIdentity(), true)
	sum := sha256.Sum256(manifestBytes)
	wantDigest := hex.EncodeToString(sum[:])

	prevPidfd := currentPidfdInodeFn
	const testInode uint64 = 987654321
	currentPidfdInodeFn = func() (uint64, error) { return testInode, nil }
	t.Cleanup(func() { currentPidfdInodeFn = prevPidfd })

	var gotBin string
	var gotArgv []string
	prevExec := execProcessFn
	execProcessFn = func(argv0 string, argv []string, _ []string) error {
		gotBin = argv0
		gotArgv = append([]string(nil), argv...)
		return nil
	}
	t.Cleanup(func() { execProcessFn = prevExec })

	recordPath := filepath.Join(t.TempDir(), "nested", "start-record")
	confPath := filepath.Join(t.TempDir(), "startup.conf")
	var stdout, stderr bytes.Buffer
	rc := runVPPCommand([]string{
		"bundle", "exec",
		"--config", confPath,
		"--start-record", recordPath,
		"--bundle-dir", bundleDir,
	}, &stdout, &stderr)
	if rc != 0 {
		t.Fatalf("runVPPCommand failed (rc=%d): stderr=%s", rc, stderr.String())
	}

	wantLoader := filepath.Join(bundleDir, "lib", "ld-linux.so")
	if gotBin != wantLoader {
		t.Fatalf("exec bin = %q, want %q", gotBin, wantLoader)
	}
	wantEntry := filepath.Join(bundleDir, "bin", "vpp")
	if len(gotArgv) < 4 || gotArgv[len(gotArgv)-3] != wantEntry || gotArgv[len(gotArgv)-2] != "-c" || gotArgv[len(gotArgv)-1] != confPath {
		t.Fatalf("exec argv = %v, want entry %q -c %q", gotArgv, wantEntry, confPath)
	}

	rec, err := readStartRecord(recordPath)
	if err != nil {
		t.Fatalf("readStartRecord: %v", err)
	}
	if rec.PID != os.Getpid() {
		t.Fatalf("PID = %d, want %d", rec.PID, os.Getpid())
	}
	if rec.PidfdInode != testInode {
		t.Fatalf("PidfdInode = %d, want %d", rec.PidfdInode, testInode)
	}
	if rec.Version != PinnedVPPVersion || rec.SourceCommit != PinnedVPPSourceCommit || rec.PatchDigest != PinnedVPPPatchDigest {
		t.Fatalf("unexpected bundle identity in start record: %+v", rec)
	}
	if rec.ManifestSHA256 != wantDigest {
		t.Fatalf("ManifestSHA256 = %q, want %q", rec.ManifestSHA256, wantDigest)
	}
}

func TestUnpackCommandExtractsEmbeddedBundle(t *testing.T) {
	embedDir := t.TempDir()
	manifestJSON, archive, _ := buildTestVPPBundlePayload(t, PinnedBundleIdentity(), false, 64)
	if err := os.WriteFile(filepath.Join(embedDir, programbundle.ManifestFileName), manifestJSON, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(embedDir, bundleArchiveFileName), archive, 0o644); err != nil {
		t.Fatal(err)
	}
	setupTestEmbedDir(t, embedDir)

	dest := filepath.Join(t.TempDir(), componentVPP)
	var stdout, stderr bytes.Buffer
	rc := runVPPCommand([]string{"bundle", "unpack", "--dest", dest}, &stdout, &stderr)
	if rc != 0 {
		t.Fatalf("bundle unpack failed (rc=%d): stderr=%s", rc, stderr.String())
	}
	runtimeDir := filepath.Join(dest, programbundle.RuntimeSubdir)
	if strings.TrimSpace(stdout.String()) != runtimeDir {
		t.Fatalf("stdout = %q, want %q", stdout.String(), runtimeDir)
	}
	manifest, err := programbundle.ParseManifest(manifestJSON)
	if err != nil {
		t.Fatal(err)
	}
	if err := programbundle.VerifyDir(runtimeDir, manifest); err != nil {
		t.Fatalf("VerifyDir after unpack: %v", err)
	}
}

func TestBundleInfoCommand(t *testing.T) {
	setupTestEmbedDir(t, "")
	var stdout, stderr bytes.Buffer
	rc := runVPPCommand([]string{"bundle", "info", "--json"}, &stdout, &stderr)
	if rc != 0 {
		t.Fatalf("bundle info without embed failed (rc=%d): stderr=%s", rc, stderr.String())
	}
	if got := strings.TrimSpace(stdout.String()); got != `{"carried":false}` {
		t.Fatalf("bundle info without embed = %q, want {\"carried\":false}", got)
	}

	embedDir := t.TempDir()
	manifestJSON, _, _ := buildTestVPPBundlePayload(t, PinnedBundleIdentity(), false, 64)
	if err := os.WriteFile(filepath.Join(embedDir, programbundle.ManifestFileName), manifestJSON, 0o644); err != nil {
		t.Fatal(err)
	}
	setupTestEmbedDir(t, embedDir)

	stdout.Reset()
	stderr.Reset()
	rc = runVPPCommand([]string{"bundle", "info", "--json"}, &stdout, &stderr)
	if rc != 0 {
		t.Fatalf("bundle info with embed failed (rc=%d): stderr=%s", rc, stderr.String())
	}
	got := stdout.String()
	for _, want := range []string{`"carried":true`, PinnedVPPVersion, PinnedVPPSourceCommit, PinnedVPPPatchDigest} {
		if !strings.Contains(got, want) {
			t.Errorf("bundle info JSON missing %q:\n%s", want, got)
		}
	}
}
