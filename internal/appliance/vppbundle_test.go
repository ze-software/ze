// Design: docs/research/vpp-deployment-reference.md -- keyed cache and atomic publication of the VPP bundle.
package appliance

import (
	"archive/tar"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/klauspost/compress/zstd"

	"github.com/ze-software/ze/internal/appliance/kernelbuilder"
	"github.com/ze-software/ze/internal/core/programbundle"
)

func seedVPPBundleFixtureRoot(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	patchDir := filepath.Join(root, filepath.FromSlash(VPPBundlePatchesRel))
	for _, sub := range []string{patchDir, filepath.Join(patchDir, "ze"), filepath.Join(patchDir, "proof")} {
		if err := os.MkdirAll(sub, 0o750); err != nil {
			t.Fatal(err)
		}
	}
	files := map[string]string{
		"Dockerfile":                        "FROM ubuntu:24.04\nARG VPP_COMMIT=c3200b88dc46bd380f00a49ca3392a102cc1980b\nARG VPP_SHA256=ee226ca1336c69ebe8b1e14535bd09bcab3ab46fbf341a69fa57e16d340af305\n",
		"Dockerfile.bundle":                 "FROM ubuntu:24.04\n# fixture\n",
		"bundle-plugins.txt":                "af_packet_plugin.so\npppoe_plugin.so\n",
		"LICENSE":                           "Apache-2.0\n",
		"0013-pppoe.patch":                  "diff --git a/x b/x\n",
		"ze/0100-pppoe-test.patch":          "diff --git a/y b/y\n",
		"proof/missing-frame-metadata.diff": "diff --git a/z b/z\n",
	}
	for rel, content := range files {
		if err := os.WriteFile(filepath.Join(patchDir, rel), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func writeValidVPPBundleDir(t *testing.T, entry VPPBundleEntry, dir string) {
	t.Helper()
	payload := []byte("ELF-vpp-binary-fixture")
	sum := sha256.Sum256(payload)
	hexSum := hex.EncodeToString(sum[:])

	manifest := &programbundle.Manifest{
		SchemaVersion: programbundle.ManifestSchemaVersion,
		Name:          "vpp",
		Version:       entry.Key.Version,
		SourceCommit:  entry.Key.Commit,
		PatchDigest:   entry.Key.PatchDigest,
		Arch:          entry.Key.Arch,
		Platform:      entry.Key.Platform,
		Entry:         "bin/vpp",
		Loader:        "lib/ld-linux.so.2",
		LibDir:        "lib",
		PluginDir:     "lib/vpp_plugins",
		Files: []programbundle.ManifestFile{
			{Path: "bin/vpp", Type: programbundle.EntryTypeFile, Mode: 0o755, Size: int64(len(payload)), SHA256: hexSum},
			{Path: "lib/ld-linux.so.2", Type: programbundle.EntryTypeFile, Mode: 0o755, Size: int64(len(payload)), SHA256: hexSum},
		},
	}
	manifestBytes, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	for _, item := range []struct {
		name string
		mode int64
		body []byte
	}{
		{name: "bin/vpp", mode: 0o755, body: payload},
		{name: "lib/ld-linux.so.2", mode: 0o755, body: payload},
		{name: VPPBundleManifestName, mode: 0o644, body: manifestBytes},
	} {
		if err := tw.WriteHeader(&tar.Header{
			Name: item.name, Typeflag: tar.TypeReg, Mode: item.mode, Size: int64(len(item.body)),
		}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write(item.body); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	enc, err := zstd.NewWriter(nil)
	if err != nil {
		t.Fatal(err)
	}
	compressed := enc.EncodeAll(buf.Bytes(), nil)
	_ = enc.Close()

	if err := os.WriteFile(filepath.Join(dir, VPPBundleArchiveName), compressed, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, VPPBundleManifestName), manifestBytes, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, VPPBundleSourcesDir), 0o755); err != nil {
		t.Fatal(err)
	}
}

func TestBundleCacheKeyChangesWithPin(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	root := seedVPPBundleFixtureRoot(t)
	base, err := VPPBundleCacheKey(root, "amd64", "")
	if err != nil {
		t.Fatal(err)
	}

	patchDir := filepath.Join(root, filepath.FromSlash(VPPBundlePatchesRel))
	// Proof-only diffs must not alter the bundle cache key.
	if err := os.WriteFile(filepath.Join(patchDir, "proof", "missing-frame-metadata.diff"), []byte("changed proof\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	afterProof, err := VPPBundleCacheKey(root, "amd64", "default")
	if err != nil {
		t.Fatal(err)
	}
	if afterProof.Key != base.Key {
		t.Fatalf("proof diff changed bundle cache key: %s != %s", afterProof.Key, base.Key)
	}

	for _, tc := range []struct {
		name     string
		arch     string
		platform string
		mutate   func(string)
	}{
		{
			name: "arch changes key",
			arch: "arm64", platform: "default",
		},
		{
			name: "octeon10 platform changes key",
			arch: "arm64", platform: VPPBundlePlatformOcteon10,
		},
		{
			name: "VPP_COMMIT changes key",
			arch: "amd64", platform: "default",
			mutate: func(dir string) {
				writeTestFile(t, filepath.Join(dir, "Dockerfile"), "ARG VPP_COMMIT=deadbeef\nARG VPP_SHA256=ee226ca1336c69ebe8b1e14535bd09bcab3ab46fbf341a69fa57e16d340af305\n")
			},
		},
		{
			name: "VPP_SHA256 changes key",
			arch: "amd64", platform: "default",
			mutate: func(dir string) {
				writeTestFile(t, filepath.Join(dir, "Dockerfile"), "ARG VPP_COMMIT=c3200b88dc46bd380f00a49ca3392a102cc1980b\nARG VPP_SHA256=deadbeef\n")
			},
		},
		{
			name: "root patch changes key",
			arch: "amd64", platform: "default",
			mutate: func(dir string) {
				writeTestFile(t, filepath.Join(dir, "0013-pppoe.patch"), "modified root patch\n")
			},
		},
		{
			name: "ze patch changes key",
			arch: "amd64", platform: "default",
			mutate: func(dir string) {
				writeTestFile(t, filepath.Join(dir, "ze", "0100-pppoe-test.patch"), "modified ze patch\n")
			},
		},
		{
			name: "Dockerfile.bundle changes key",
			arch: "amd64", platform: "default",
			mutate: func(dir string) {
				writeTestFile(t, filepath.Join(dir, "Dockerfile.bundle"), "FROM ubuntu:24.04\n# changed\n")
			},
		},
		{
			name: "bundle-plugins.txt changes key",
			arch: "amd64", platform: "default",
			mutate: func(dir string) {
				writeTestFile(t, filepath.Join(dir, "bundle-plugins.txt"), "af_packet_plugin.so\n")
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			copyRoot := seedVPPBundleFixtureRoot(t)
			if tc.mutate != nil {
				tc.mutate(filepath.Join(copyRoot, filepath.FromSlash(VPPBundlePatchesRel)))
			}
			got, err := VPPBundleCacheKey(copyRoot, tc.arch, tc.platform)
			if err != nil {
				t.Fatal(err)
			}
			if got.Key == base.Key || got.CacheDir == base.CacheDir {
				t.Fatalf("expected %s to change key (%s) and cacheDir (%s)", tc.name, got.Key, got.CacheDir)
			}
		})
	}
}

func TestBundleCacheIsPreservedByCleanup(t *testing.T) {
	cacheHome := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", cacheHome)
	namespaces := KernelCacheNamespaces()
	want := filepath.Join(cacheHome, cacheSubdir, vppBundleCacheDir)
	if !slices.Contains(namespaces, want) {
		t.Fatalf("KernelCacheNamespaces() = %v, want %s", namespaces, want)
	}
}

func TestCachedVPPBundleRefusesColdCache(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	root := seedVPPBundleFixtureRoot(t)
	_, err := CachedVPPBundle(root, "amd64", "")
	if err == nil {
		t.Fatal("expected cold cache refusal")
	}
	msg := err.Error()
	if !strings.Contains(msg, "./le build vpp bundle arch amd64") || !strings.Contains(msg, vppBundleCacheDir) {
		t.Fatalf("cold cache error missing cache path or build command: %v", err)
	}
}

func TestPublishVPPBundleIsAtomic(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	root := seedVPPBundleFixtureRoot(t)
	key, err := VPPBundleCacheKey(root, "amd64", "")
	if err != nil {
		t.Fatal(err)
	}
	entry := EntryForKey(key)

	calls := 0
	got, err := PublishVPPBundle(entry, func(stagingDir string) error {
		calls++
		writeValidVPPBundleDir(t, entry, stagingDir)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if calls != 1 || got.ArchivePath != entry.ArchivePath {
		t.Fatalf("calls=%d got=%+v", calls, got)
	}
	if _, err := CachedVPPBundle(root, "amd64", ""); err != nil {
		t.Fatalf("CachedVPPBundle after publish: %v", err)
	}
	// Second publish finds the warm entry and does not run build again.
	_, err = PublishVPPBundle(entry, func(stagingDir string) error {
		calls++
		return nil
	})
	if err != nil || calls != 1 {
		t.Fatalf("second PublishVPPBundle calls=%d err=%v", calls, err)
	}
}

func writeTestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

// VALIDATES: AC-7: buildOne for another architecture with a cold VPP bundle
// cache refuses before writing any image, naming the cache directory and exact
// `./le build vpp bundle arch <arch>` command.
// PREVENTS: appliance builds proceeding without a cached VPP bundle or hiding
// the cross-host build command.
func TestApplianceBuildRefusesMissingBundle(t *testing.T) {
	cacheHome := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", cacheHome)

	repoRoot, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	t.Chdir(repoRoot)

	otherArch := archARM64
	if runtime.GOARCH == archARM64 {
		otherArch = archAMD64
	}
	entries, err := defaultRuntimeKernelEntries(repoRoot, otherArch)
	if err != nil {
		t.Fatalf("defaultRuntimeKernelEntries: %v", err)
	}
	writeRuntimeKernelTree(t, entries[0], otherArch)

	dir := initTestAppliance(t, "cold-vpp", nil)
	cfgPath := ConfigPath(dir, "cold-vpp")
	cfg, err := LoadConfig(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Image.Arch = otherArch
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cfgPath, data, 0o600); err != nil {
		t.Fatal(err)
	}

	gokCalled := false
	oldBuild := gokBuildFn
	gokBuildFn = func([]string) error {
		gokCalled = true
		return nil
	}
	t.Cleanup(func() { gokBuildFn = oldBuild })

	var code buildOutcome
	stderr := captureStderr(t, func() {
		code = buildOne("cold-vpp")
	})
	if code != exitError {
		t.Fatalf("buildOne(%q) returned %d, want exitError (%d); stderr:\n%s", "cold-vpp", code, exitError, stderr)
	}
	if gokCalled {
		t.Fatal("gokBuildFn ran despite missing VPP bundle cache")
	}
	if !strings.Contains(stderr, vppBundleCacheDir) {
		t.Errorf("stderr missing bundle cache path %q:\n%s", vppBundleCacheDir, stderr)
	}
	wantCmd := "./le build vpp bundle arch " + otherArch
	if !strings.Contains(stderr, wantCmd) {
		t.Errorf("stderr missing build command %q:\n%s", wantCmd, stderr)
	}
	_ = kernelbuilder.HostArch()
}
