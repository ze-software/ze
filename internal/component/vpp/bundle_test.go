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
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/klauspost/compress/zstd"

	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/programbundle"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

func buildTestVPPBundlePayload(t *testing.T, pin BundlePin, withLoader bool, extraBytes int) ([]byte, []byte, map[string][]byte) {
	t.Helper()
	filesData := map[string][]byte{
		"bin/vpp":                                       []byte("#!/bin/sh\necho vpp\n"),
		vppPluginDir + "/acl_plugin.so":                 []byte("acl-plugin-bytes"),
		vppPluginDir + "/dpdk_plugin.so":                []byte("dpdk-plugin-bytes"),
		vppCryptoEngineDir + "/native_crypto_engine.so": []byte("native-engine-bytes"),
		vppDriverDir + "/ige_driver.so":                 []byte("ige-driver-bytes"),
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
		PluginDir:     vppPluginDir,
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
	previous := forcedVPPEmbedDirFn
	forcedVPPEmbedDirFn = func() string { return dir }
	t.Cleanup(func() { forcedVPPEmbedDirFn = previous })
}

func setupTestRunDir(t *testing.T, dir string) {
	t.Helper()
	previous := forcedVPPRunDirFn
	forcedVPPRunDirFn = func() string { return dir }
	t.Cleanup(func() { forcedVPPRunDirFn = previous })
}

func TestManagedStartRunsFoundBundle(t *testing.T) {
	setupTestEmbedDir(t, "")
	folder := t.TempDir()
	setupTestZeFolder(t, folder)

	bundleDir := filepath.Join(folder, componentVPP)
	writeTestVPPBundleDir(t, bundleDir, PinnedBundleIdentity(), true)

	resolved, err := resolveVPPBundle()
	if err != nil {
		t.Fatalf("resolveVPPBundle: %v", err)
	}
	if resolved.fromMemory() || resolved.dir != bundleDir {
		t.Fatalf("VPP comes from %q, want the files of %q", resolved.dir, bundleDir)
	}
	wantPlugins := filepath.Join(bundleDir, "lib", "vpp_plugins")
	if resolved.pluginDir() != wantPlugins {
		t.Fatalf("plugin folder = %q, want %q", resolved.pluginDir(), wantPlugins)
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

	_, err := resolveVPPBundle()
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

// VALIDATES: a commit that disables VPP removes what Ze stored about its start.
// PREVENTS: a later VPP that is judged by the files of an earlier one.
func TestLeavingVPPForgetsItsStart(t *testing.T) {
	runDir := t.TempDir()
	setupTestRunDir(t, runDir)
	stored := []string{vppStartModulesFile, vppStartCheckFile, vppStartRefusalFile}

	lc := newVPPLifecycle(t.Context(), func(ctx context.Context, _ *VPPSettings, _ *startupRequirements, _ bool, ready chan<- startupSignal) error {
		ready <- startupReady{}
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
	for _, name := range stored {
		if err := os.WriteFile(filepath.Join(runDir, name), []byte("{}"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := lc.Install(&VPPSettings{Enabled: false}); err != nil {
		t.Fatalf("Install(disabled): %v", err)
	}
	for _, name := range stored {
		if _, err := os.Stat(filepath.Join(runDir, name)); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s is still there: %v", name, err)
		}
	}
}

// VALIDATES: AC-16, AC-18: a start that is refused at boot keeps its manager, which
// tries again, and the commit that corrects the cause is not refused for it.
// PREVENTS: a VPP that stays down after its host got memory again.
func TestRefusedStartAtBootIsTriedAgain(t *testing.T) {
	t.Cleanup(clearStartRefusalReports)
	ended := make(chan struct{})
	lc := newVPPLifecycle(t.Context(), func(ctx context.Context, settings *VPPSettings, _ *startupRequirements, _ bool, ready chan<- startupSignal) error {
		if settings.APISocket == "/corrected" {
			ready <- startupReady{}
			<-ctx.Done()
			return nil
		}
		refusal := &bundleRefusalError{Code: doctorVPPMemoryShortCode, Message: "no memory", Fix: "free -m"}
		ready <- startupRetrying{err: refusal}
		<-ctx.Done()
		close(ended)
		return refusal
	})
	t.Cleanup(func() { _ = lc.Stop() })
	if err := lc.Install(&VPPSettings{Enabled: true}); err != nil {
		t.Fatal(err)
	}
	if err := lc.Start(); err != nil {
		t.Fatalf("the refused start ended the plugin: %v", err)
	}
	select {
	case <-ended:
		t.Fatal("the manager that tries again was stopped")
	default:
	}
	if err := lc.Install(&VPPSettings{Enabled: true, APISocket: "/corrected"}); err != nil {
		t.Fatalf("the correction was refused: %v", err)
	}
}

// refusingLifecycle is a lifecycle whose manager is refused for every settings, and
// goes on trying until it is stopped. It answers the settings of each manager.
func refusingLifecycle(t *testing.T) (*vppLifecycle, func() []string) {
	t.Helper()
	t.Cleanup(clearStartRefusalReports)
	var mu sync.Mutex
	var started []string
	lc := newVPPLifecycle(t.Context(), func(ctx context.Context, settings *VPPSettings, _ *startupRequirements, _ bool, ready chan<- startupSignal) error {
		mu.Lock()
		started = append(started, settings.APISocket)
		mu.Unlock()
		refusal := &bundleRefusalError{Code: doctorVPPMemoryShortCode, Message: "no memory for " + settings.APISocket, Fix: "free -m"}
		ready <- startupRetrying{err: refusal}
		<-ctx.Done()
		return refusal
	})
	t.Cleanup(func() { _ = lc.Stop() })
	return lc, func() []string {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(started)
	}
}

// VALIDATES: a commit that is refused while the start at boot was refused too leaves
// the manager of the configuration before it, which goes on trying. The commit says
// that the configuration before it is in force, and not that Ze lost it.
// PREVENTS: a VPP that nobody starts any more, after a commit that changed nothing.
func TestRefusedCommitKeepsTheManagerThatTriesAgain(t *testing.T) {
	lc, started := refusingLifecycle(t)
	if err := lc.Install(&VPPSettings{Enabled: true, APISocket: "/boot"}); err != nil {
		t.Fatal(err)
	}
	if err := lc.Start(); err != nil {
		t.Fatal(err)
	}
	for range 2 { // The manager that was put back counts as refused at boot too.
		err := lc.Install(&VPPSettings{Enabled: true, APISocket: "/candidate"})
		if err == nil {
			t.Fatal("a commit whose VPP was refused succeeded")
		}
		if errors.Is(err, sdk.ErrRunningConfigLost) {
			t.Fatalf("the commit says that the running configuration is lost: %v", err)
		}
		if lc.active == nil {
			t.Fatal("no manager is left to try again")
		}
		select {
		case <-lc.active.done:
			t.Fatal("the manager that tries again has ended")
		default:
		}
	}
	if want := []string{"/boot", "/candidate", "/boot", "/candidate", "/boot"}; !slices.Equal(started(), want) {
		t.Errorf("managers ran for %q, want %q", started(), want)
	}
	if !hasWarningWithCode(doctorVPPMemoryShortCode) {
		t.Error("the refusal is not on the report bus")
	}
}

func TestStartBundleRefusalDoesNotFailDaemonStart(t *testing.T) {
	lc := newVPPLifecycle(t.Context(), func(_ context.Context, _ *VPPSettings, _ *startupRequirements, _ bool, ready chan<- startupSignal) error {
		err := &bundleRefusalError{
			Code:    doctorVPPBundleMissingCode,
			Message: "bundle missing",
			Fix:     "ze doctor",
		}
		ready <- startupFailed{err: err}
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
