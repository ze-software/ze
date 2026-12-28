package vpp

import (
	"archive/tar"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/klauspost/compress/zstd"

	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/programbundle"
)

func buildTestVPPBundlePayload(t *testing.T, pin BundlePin, withLoader bool, extraBytes int) ([]byte, []byte, map[string][]byte) {
	t.Helper()
	filesData := map[string][]byte{
		"bin/vpp":                []byte("#!/bin/sh\necho vpp\n"),
		"plugins/acl_plugin.so":  []byte("acl-plugin-bytes"),
		"plugins/dpdk_plugin.so": []byte("dpdk-plugin-bytes"),
	}
	if withLoader {
		filesData["lib/ld-linux.so"] = []byte("#!/bin/sh\nexec \"$@\"\n")
		filesData["lib/libvpp.so"] = []byte("libvpp")
	}
	if extraBytes > 0 {
		filesData["lib/blob.bin"] = bytes.Repeat([]byte("Z"), extraBytes)
	}

	manifest := &programbundle.Manifest{
		SchemaVersion: programbundle.ManifestSchemaVersion,
		Name:          componentVPP,
		Version:       pin.Version,
		SourceCommit:  pin.SourceCommit,
		PatchDigest:   pin.PatchDigest,
		Arch:          "amd64",
		Platform:      "default",
		Entry:         "bin/vpp",
		PluginDir:     "plugins",
	}
	if withLoader {
		manifest.Loader = "lib/ld-linux.so"
		manifest.LoaderArgv0 = "--argv0"
		manifest.LibDir = "lib"
	}

	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	for rel, content := range filesData {
		mode := uint32(0o644)
		if strings.HasPrefix(rel, "bin/") || rel == "lib/ld-linux.so" {
			mode = 0o755
		}
		sum := sha256.Sum256(content)
		manifest.Files = append(manifest.Files, programbundle.ManifestFile{
			Path:   rel,
			Type:   programbundle.EntryTypeFile,
			Mode:   mode,
			Size:   int64(len(content)),
			SHA256: hex.EncodeToString(sum[:]),
		})
		hdr := &tar.Header{
			Name:     rel,
			Typeflag: tar.TypeReg,
			Mode:     int64(mode),
			Size:     int64(len(content)),
		}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write(content); err != nil {
			t.Fatal(err)
		}
	}

	manifestJSON, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	manifestJSON = append(manifestJSON, '\n')
	if err := tw.WriteHeader(&tar.Header{
		Name:     programbundle.ManifestFileName,
		Typeflag: tar.TypeReg,
		Mode:     0o644,
		Size:     int64(len(manifestJSON)),
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write(manifestJSON); err != nil {
		t.Fatal(err)
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}

	enc, err := zstd.NewWriter(nil)
	if err != nil {
		t.Fatal(err)
	}
	archive := enc.EncodeAll(buf.Bytes(), nil)
	_ = enc.Close()

	return manifestJSON, archive, filesData
}

func writeTestVPPBundleDir(t *testing.T, dir string, pin BundlePin, withLoader bool) []byte {
	t.Helper()
	manifestJSON, _, filesData := buildTestVPPBundlePayload(t, pin, withLoader, 0)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for rel, content := range filesData {
		dst := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(filepath.Dir(dst), 0o755); err != nil {
			t.Fatal(err)
		}
		mode := os.FileMode(0o644)
		if strings.HasPrefix(rel, "bin/") || rel == "lib/ld-linux.so" {
			mode = 0o755
		}
		if err := os.WriteFile(dst, content, mode); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, programbundle.ManifestFileName), manifestJSON, 0o644); err != nil {
		t.Fatal(err)
	}
	return manifestJSON
}

func setupTestZeFolder(t *testing.T, folder string) {
	t.Helper()
	t.Setenv("ZE_FOLDER", folder)
	env.ResetCache()
	t.Cleanup(env.ResetCache)
}

func setupTestEmbedDir(t *testing.T, dir string) {
	t.Helper()
	t.Setenv("ZE_TEST_VPP_EMBED_DIR", dir)
	env.ResetCache()
	t.Cleanup(env.ResetCache)
}

func TestManagedStartRunsFoundBundle(t *testing.T) {
	setupTestEmbedDir(t, "")
	folder := t.TempDir()
	setupTestZeFolder(t, folder)

	bundleDir := filepath.Join(folder, componentVPP)
	writeTestVPPBundleDir(t, bundleDir, PinnedBundleIdentity(), true)

	resolved, err := resolveVPPBundle(t.Context(), &VPPSettings{Enabled: true}, &bundleRepairState{})
	if err != nil {
		t.Fatalf("resolveVPPBundle: %v", err)
	}
	wantCmd := filepath.Join(bundleDir, "lib", "ld-linux.so")
	if resolved.Command != wantCmd {
		t.Fatalf("Command = %q, want %q", resolved.Command, wantCmd)
	}
	wantBin := filepath.Join(bundleDir, "bin", "vpp")
	if len(resolved.Args) == 0 || resolved.Args[len(resolved.Args)-1] != wantBin {
		t.Fatalf("Args = %v, want trailing %q", resolved.Args, wantBin)
	}
}

func TestManagedStartRefusesOtherIdentity(t *testing.T) {
	setupTestEmbedDir(t, "")
	folder := t.TempDir()
	setupTestZeFolder(t, folder)

	otherPin := BundlePin{
		Version:      "25.10",
		SourceCommit: "0000000000000000000000000000000000000000",
		PatchDigest:  "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
	}
	writeTestVPPBundleDir(t, filepath.Join(folder, componentVPP), otherPin, false)

	_, err := resolveVPPBundle(t.Context(), &VPPSettings{Enabled: true}, &bundleRepairState{})
	refusal, ok := errors.AsType[*bundleRefusalError](err)
	if !ok {
		t.Fatalf("expected *bundleRefusalError, got %v", err)
	}
	if refusal.Code != doctorVPPBundleMismatchCode {
		t.Fatalf("Code = %q, want %q", refusal.Code, doctorVPPBundleMismatchCode)
	}
	if !strings.Contains(refusal.Message, otherPin.Version) || !strings.Contains(refusal.Message, PinnedVPPVersion) {
		t.Fatalf("refusal message %q did not name both found and expected identities", refusal.Message)
	}
}

func TestExternalModeNeverScans(t *testing.T) {
	prevFind := findProgramBundleFn
	calls := 0
	findProgramBundleFn = func(string) (*programbundle.FoundBundle, error) {
		calls++
		return nil, errors.New("unexpected registry scan")
	}
	t.Cleanup(func() { findProgramBundleFn = prevFind })

	resolved, err := resolveVPPBundle(t.Context(), &VPPSettings{Enabled: true, External: true}, &bundleRepairState{})
	if err != nil {
		t.Fatalf("resolveVPPBundle(external): %v", err)
	}
	if calls != 0 {
		t.Fatalf("findProgramBundleFn called %d times in external mode", calls)
	}
	if resolved.Command != "" {
		t.Fatalf("unexpected command %q in external mode", resolved.Command)
	}
}

func TestSecondDifferenceIsNotRepaired(t *testing.T) {
	folder := t.TempDir()
	setupTestZeFolder(t, folder)

	embedDir := t.TempDir()
	manifestJSON, archive, _ := buildTestVPPBundlePayload(t, PinnedBundleIdentity(), false, 0)
	if err := os.WriteFile(filepath.Join(embedDir, programbundle.ManifestFileName), manifestJSON, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(embedDir, bundleArchiveFileName), archive, 0o644); err != nil {
		t.Fatal(err)
	}
	setupTestEmbedDir(t, embedDir)

	unpacks := 0
	prevUnpack := unpackChildFn
	unpackChildFn = func(_ context.Context, destDir string) error {
		unpacks++
		_, err := unpackEmbeddedVPPTo(destDir)
		return err
	}
	t.Cleanup(func() { unpackChildFn = prevUnpack })

	repair := &bundleRepairState{}
	settings := &VPPSettings{Enabled: true}

	// Step 1: missing bundle performs initial unpack (not counted as a repair).
	first, err := resolveVPPBundle(t.Context(), settings, repair)
	if err != nil {
		t.Fatalf("initial resolveVPPBundle: %v", err)
	}
	if unpacks != 1 {
		t.Fatalf("initial unpacks = %d, want 1", unpacks)
	}

	// Step 2: first corruption triggers a single repair unpack and succeeds.
	targetPlugin := filepath.Join(first.Found.Dir, "plugins", "acl_plugin.so")
	if err := os.WriteFile(targetPlugin, []byte("corrupted-once"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := resolveVPPBundle(t.Context(), settings, repair); err != nil {
		t.Fatalf("first repair resolveVPPBundle: %v", err)
	}
	if unpacks != 2 {
		t.Fatalf("unpacks after first repair = %d, want 2", unpacks)
	}

	// Step 3: second corruption refuses instead of repairing in a loop.
	if err := os.WriteFile(targetPlugin, []byte("corrupted-twice"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err = resolveVPPBundle(t.Context(), settings, repair)
	refusal, ok := errors.AsType[*bundleRefusalError](err)
	if !ok {
		t.Fatalf("expected *bundleRefusalError on second difference, got %v", err)
	}
	if refusal.Code != doctorVPPBundleDamagedCode {
		t.Fatalf("Code = %q, want %q", refusal.Code, doctorVPPBundleDamagedCode)
	}
	if unpacks != 2 {
		t.Fatalf("unpacks after second difference = %d, want 2 (no second repair)", unpacks)
	}
}

func TestLeavingVPPRemovesItsFiles(t *testing.T) {
	folder := t.TempDir()
	setupTestZeFolder(t, folder)

	embedDir := t.TempDir()
	manifestJSON, archive, _ := buildTestVPPBundlePayload(t, PinnedBundleIdentity(), false, 0)
	if err := os.WriteFile(filepath.Join(embedDir, programbundle.ManifestFileName), manifestJSON, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(embedDir, bundleArchiveFileName), archive, 0o644); err != nil {
		t.Fatal(err)
	}
	setupTestEmbedDir(t, embedDir)

	runtimeDir := filepath.Join(folder, componentVPP, programbundle.RuntimeSubdir)
	if err := os.MkdirAll(runtimeDir, 0o755); err != nil {
		t.Fatal(err)
	}
	sentinel := filepath.Join(runtimeDir, programbundle.ManifestFileName)
	if err := os.WriteFile(sentinel, manifestJSON, 0o644); err != nil {
		t.Fatal(err)
	}

	lc := newVPPLifecycle(t.Context(), func(ctx context.Context, _ *VPPSettings, _ *startupRequirements, _ bool, ready chan<- error) error {
		ready <- nil
		<-ctx.Done()
		return nil
	})
	t.Cleanup(func() { _ = lc.Stop() })

	if err := lc.Install(&VPPSettings{Enabled: true}); err != nil {
		t.Fatalf("initial Install(enabled): %v", err)
	}
	if err := lc.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	if err := lc.Install(&VPPSettings{Enabled: false}); err != nil {
		t.Fatalf("Install(disabled): %v", err)
	}
	if _, err := os.Stat(runtimeDir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected runtime dir %s to be removed, stat err = %v", runtimeDir, err)
	}
}

func TestStartBundleRefusalDoesNotFailDaemonStart(t *testing.T) {
	lc := newVPPLifecycle(t.Context(), func(_ context.Context, _ *VPPSettings, _ *startupRequirements, _ bool, ready chan<- error) error {
		err := &bundleRefusalError{
			Code:    doctorVPPBundleMissingCode,
			Message: "bundle missing",
			Fix:     "ze doctor",
		}
		ready <- err
		return err
	})
	t.Cleanup(func() { _ = lc.Stop() })

	if err := lc.Install(&VPPSettings{Enabled: true}); err != nil {
		t.Fatalf("Install: %v", err)
	}
	if err := lc.Start(); err != nil {
		t.Fatalf("Start returned error %v on bundle refusal, want nil", err)
	}
}
