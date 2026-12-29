// Design: docs/research/vpp-deployment-reference.md -- one pinned VPP release across patches, bindings and builds.
package buildvpp

import (
	"archive/tar"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/klauspost/compress/zstd"

	"github.com/ze-software/ze/internal/appliance"
	"github.com/ze-software/ze/internal/appliance/kernelbuilder"
	vppcomp "github.com/ze-software/ze/internal/component/vpp"
	"github.com/ze-software/ze/internal/core/programbundle"
	"github.com/ze-software/ze/internal/le/interoplab"
	lepath "github.com/ze-software/ze/internal/le/le/path"
)

const (
	pinnedVPPCommit = "c3200b88dc46bd380f00a49ca3392a102cc1980b"
	pinnedVPPSHA256 = "ee226ca1336c69ebe8b1e14535bd09bcab3ab46fbf341a69fa57e16d340af305"
)

// TestOneVPPPin proves that Ze builds, patches, reference sources, and Go
// bindings all pin the single VPP v26.06 release.
func TestOneVPPPin(t *testing.T) {
	root, err := lepath.Root()
	if err != nil {
		t.Fatal(err)
	}
	patchDir := assertSinglePatchDirectory(t, root)
	assertOneSourcePinAcrossActions(t, root, patchDir)
	assertExpectedPatchSeries(t, patchDir)
	assertBindingHeaders(t, filepath.Join(root, "vendor", "go.fd.io", "govpp", "binapi"),
		"VPP:              26.06-release", "25.10")
	assertBindingHeaders(t, filepath.Join(root, filepath.FromSlash(apiOutputRoot)),
		pinnedVPPCommit+"-pppoe-patched", "25.10")
	assertLinuxCPReferencePin(t, filepath.Join(root, "third_party", "vpp-linux-cp", "README.md"))
}

func assertSinglePatchDirectory(t *testing.T, root string) string {
	t.Helper()
	thirdParty := filepath.Join(root, "third_party")
	entries, err := os.ReadDir(thirdParty)
	if err != nil {
		t.Fatal(err)
	}
	var patchDirs []string
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), "vpp-patches") && entry.IsDir() {
			patchDirs = append(patchDirs, entry.Name())
		}
	}
	if !slices.Equal(patchDirs, []string{"vpp-patches-v26.06"}) {
		t.Fatalf("third_party patch directories = %v, want only [vpp-patches-v26.06]", patchDirs)
	}
	if _, err := os.Lstat(filepath.Join(thirdParty, "vpp-patches")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("obsolete third_party/vpp-patches still exists: %v", err)
	}
	return filepath.Join(thirdParty, "vpp-patches-v26.06")
}

func assertOneSourcePinAcrossActions(t *testing.T, root, patchDir string) {
	t.Helper()
	pins, err := apiSourcePins(root)
	if err != nil {
		t.Fatal(err)
	}
	if pins.commit != pinnedVPPCommit || pins.sha256 != pinnedVPPSHA256 {
		t.Fatalf("Dockerfile pin = (%q, %q), want (%q, %q)", pins.commit, pins.sha256, pinnedVPPCommit, pinnedVPPSHA256)
	}
	ctx := interoplab.ImageContext{Root: root}
	cases := [...]struct {
		name  string
		build interoplab.ImageBuild
	}{
		{name: "lab", build: imageRecipe(ctx)},
		{name: "lab-variant", build: metadataImageRecipe(ctx)},
		{name: "deployment", build: deploymentImageRecipe(ctx)},
	}
	for i := range cases {
		tc := &cases[i]
		if tc.build.Context != patchDir {
			t.Fatalf("%s build context = %q, want %q", tc.name, tc.build.Context, patchDir)
		}
		if tc.build.Dockerfile != filepath.Join(patchDir, "Dockerfile") {
			t.Fatalf("%s Dockerfile = %q, want %q", tc.name, tc.build.Dockerfile, filepath.Join(patchDir, "Dockerfile"))
		}
	}
	apiBuild, err := apiBuildRecipe(root, t.TempDir(), pins)
	if err != nil {
		t.Fatal(err)
	}
	wantArgs := []string{"VPP_COMMIT=" + pinnedVPPCommit, "VPP_SHA256=" + pinnedVPPSHA256}
	if !slices.Equal(apiBuild.BuildArgs, wantArgs) {
		t.Fatalf("api build args = %v, want %v", apiBuild.BuildArgs, wantArgs)
	}
}

func assertExpectedPatchSeries(t *testing.T, patchDir string) {
	t.Helper()
	required := []string{
		"0013-pppoe.-Automated-session-management.-12.patch",
		"0014-pppoe-Added-option-enable-pass-nd-and-dhcpv6.patch",
		"0018-policer-Added-features-for-unicast-multicast-arc.-29.patch",
		"0025-T8231-Removed-PPPoE-input-feature-setup-41.patch",
		"0031-PPPoE-Added-cp_binding_dump-API-call-49.patch",
		"0098-crc32-portable-scalar-helpers.patch",
		"0099-pppoe-bound-frame-parsing.patch",
		"0106-ipsec-judge-unprotected-inbound-traffic.patch",
		"0109-ipsec-inbound-bypass-discard-l4-match.patch",
		"0110-tunnel-fix-encap-copy-df-ip4-checksum.patch",
		filepath.Join("ze", "0100-pppoe-cp-binding-tests.patch"),
		filepath.Join("ze", "0101-pppoe-validate-cp-bindings.patch"),
		filepath.Join("ze", "0102-pppoe-receiver-bounds-tests.patch"),
		filepath.Join("ze", "0103-pppoe-owned-reconciliation.patch"),
		filepath.Join("ze", "0104-pppoe-session-details-message-id.patch"),
		filepath.Join("ze", "0105-pppoe-vlan-session-source-mac.patch"),
		filepath.Join("proof", "missing-frame-metadata.diff"),
	}
	for _, rel := range required {
		info, err := os.Stat(filepath.Join(patchDir, rel))
		if err != nil {
			t.Fatalf("missing patch %s: %v", rel, err)
		}
		if info.Size() == 0 {
			t.Fatalf("empty patch %s", rel)
		}
	}
}

func assertBindingHeaders(t *testing.T, dir, want, forbidden string) {
	t.Helper()
	count := 0
	err := filepath.WalkDir(dir, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".ba.go") {
			return nil
		}
		count++
		data, err := os.ReadFile(path) //nolint:gosec // G304: path comes from WalkDir over repository binding tree.
		if err != nil {
			return err
		}
		header := string(data[:min(len(data), 512)])
		if !strings.HasSuffix(entry.Name(), "_rpc.ba.go") && !strings.Contains(header, want) {
			t.Errorf("%s header missing %q", path, want)
		}
		if strings.Contains(header, forbidden) {
			t.Errorf("%s header still contains %q", path, forbidden)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if count == 0 {
		t.Fatalf("no .ba.go files found under %s", dir)
	}
}

func TestBundleActionWritesCacheEntry(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	root, err := lepath.Root()
	if err != nil {
		t.Fatal(err)
	}
	hostArch := kernelbuilder.HostArch()
	calls := 0
	runner := fakeBundleBuilder{
		fn: func(ctx context.Context, contextDir, stagingDir string, key appliance.VPPBundleKey, proofVariant string) error {
			calls++
			if proofVariant != baselineVariantName {
				t.Fatalf("baseline proofVariant = %q, want %q", proofVariant, baselineVariantName)
			}
			if _, err := os.Stat(filepath.Join(contextDir, "Dockerfile.bundle")); err != nil {
				t.Fatalf("staged context missing Dockerfile.bundle: %v", err)
			}
			if _, err := os.Stat(filepath.Join(contextDir, "bundle-plugins.txt")); err != nil {
				t.Fatalf("staged context missing bundle-plugins.txt: %v", err)
			}
			if _, err := os.Lstat(filepath.Join(contextDir, "proof")); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("bundle Docker context leaked proof directory: %v", err)
			}
			writeFakeBundleOutput(t, stagingDir, key, nil)
			return nil
		},
	}

	first, err := buildBundle(t.Context(), root, hostArch, "", runner)
	if err != nil {
		t.Fatal(err)
	}
	if first.Cached || calls != 1 {
		t.Fatalf("first build Cached=%v calls=%d, want Cached=false calls=1", first.Cached, calls)
	}
	for _, p := range []string{first.Archive, first.Manifest, first.SourcesDir} {
		if _, err := os.Stat(p); err != nil {
			t.Fatalf("expected bundle artifact %s: %v", p, err)
		}
	}

	second, err := buildBundle(t.Context(), root, hostArch, "", runner)
	if err != nil {
		t.Fatal(err)
	}
	if !second.Cached || calls != 1 || second.Key != first.Key {
		t.Fatalf("second build Cached=%v calls=%d key=%s, want Cached=true calls=1 key=%s",
			second.Cached, calls, second.Key, first.Key)
	}
}

func TestBundleArchiveHoldsOnlyWhatThePackerKeeps(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	root, err := lepath.Root()
	if err != nil {
		t.Fatal(err)
	}
	hostArch := kernelbuilder.HostArch()

	for _, tc := range []struct {
		name    string
		extra   func(*tar.Writer)
		wantErr string
	}{
		{
			name: "dot-slash root dir refused",
			extra: func(tw *tar.Writer) {
				if err := tw.WriteHeader(&tar.Header{
					Name: "./", Typeflag: tar.TypeDir, Mode: 0o755,
				}); err != nil {
					t.Fatal(err)
				}
			},
			wantErr: "image packer compatibility",
		},
		{
			name: "dot-slash prefix refused",
			extra: func(tw *tar.Writer) {
				if err := tw.WriteHeader(&tar.Header{
					Name: "./lib/prefixed.so", Typeflag: tar.TypeReg, Mode: 0o644, Size: 1,
				}); err != nil {
					t.Fatal(err)
				}
				if _, err := tw.Write([]byte("x")); err != nil {
					t.Fatal(err)
				}
			},
			wantErr: "image packer compatibility",
		},
		{
			name: "hard link refused",
			extra: func(tw *tar.Writer) {
				if err := tw.WriteHeader(&tar.Header{
					Name: "lib/hardlink.so", Typeflag: tar.TypeLink, Mode: 0o755, Linkname: "bin/vpp",
				}); err != nil {
					t.Fatal(err)
				}
			},
			wantErr: "hard link",
		},
		{
			name: "empty file refused",
			extra: func(tw *tar.Writer) {
				if err := tw.WriteHeader(&tar.Header{
					Name: "lib/empty", Typeflag: tar.TypeReg, Mode: 0o644, Size: 0,
				}); err != nil {
					t.Fatal(err)
				}
			},
			wantErr: "empty file",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cacheHome := t.TempDir()
			t.Setenv("XDG_CACHE_HOME", cacheHome)
			runner := fakeBundleBuilder{
				fn: func(_ context.Context, _ string, stagingDir string, key appliance.VPPBundleKey, _ string) error {
					writeFakeBundleOutput(t, stagingDir, key, tc.extra)
					return nil
				},
			}
			_, err := buildBundle(t.Context(), root, hostArch, "", runner)
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("buildBundle error = %v, want %q", err, tc.wantErr)
			}
		})
	}
}

type fakeBundleBuilder struct {
	fn func(ctx context.Context, contextDir, stagingDir string, key appliance.VPPBundleKey, proofVariant string) error
}

func (f fakeBundleBuilder) BuildBundle(ctx context.Context, contextDir, stagingDir string, key appliance.VPPBundleKey, proofVariant string) error {
	return f.fn(ctx, contextDir, stagingDir, key, proofVariant)
}

func writeFakeBundleOutput(t *testing.T, stagingDir string, key appliance.VPPBundleKey, extra func(*tar.Writer)) {
	t.Helper()
	payload := []byte("fake-vpp-elf")
	sum := sha256.Sum256(payload)
	hexSum := hex.EncodeToString(sum[:])

	manifest := &programbundle.Manifest{
		SchemaVersion: programbundle.ManifestSchemaVersion,
		Name:          "vpp",
		Version:       "26.06",
		SourceCommit:  key.Commit,
		PatchDigest:   key.PatchDigest,
		Arch:          key.Arch,
		Platform:      key.Platform,
		Entry:         "bin/vpp",
		Loader:        "lib/ld-linux.so.2",
		LibDir:        "lib",
		PluginDir:     "lib/vpp_plugins",
		Files: []programbundle.ManifestFile{
			{Path: "bin/vpp", Type: programbundle.EntryTypeFile, Mode: 0o755, Size: int64(len(payload)), SHA256: hexSum},
			{Path: "lib/ld-linux.so.2", Type: programbundle.EntryTypeFile, Mode: 0o755, Size: int64(len(payload)), SHA256: hexSum},
			{Path: "lib/vpp_plugins/pppoe_plugin.so", Type: programbundle.EntryTypeSymlink, Mode: 0o777, Target: "../libvpp.so"},
			{Path: "lib/libvpp.so", Type: programbundle.EntryTypeFile, Mode: 0o644, Size: int64(len(payload)), SHA256: hexSum},
		},
	}
	manifestBytes, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	for _, item := range []struct {
		name     string
		typeflag byte
		mode     int64
		body     []byte
		linkname string
	}{
		{name: "bin/vpp", typeflag: tar.TypeReg, mode: 0o755, body: payload},
		{name: "lib/ld-linux.so.2", typeflag: tar.TypeReg, mode: 0o755, body: payload},
		{name: "lib/vpp_plugins/pppoe_plugin.so", typeflag: tar.TypeSymlink, mode: 0o777, linkname: "../libvpp.so"},
		{name: "lib/libvpp.so", typeflag: tar.TypeReg, mode: 0o644, body: payload},
		{name: appliance.VPPBundleManifestName, typeflag: tar.TypeReg, mode: 0o644, body: manifestBytes},
	} {
		hdr := &tar.Header{
			Name: item.name, Typeflag: item.typeflag, Mode: item.mode, Size: int64(len(item.body)), Linkname: item.linkname,
		}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatal(err)
		}
		if item.typeflag == tar.TypeReg {
			if _, err := tw.Write(item.body); err != nil {
				t.Fatal(err)
			}
		}
	}
	if extra != nil {
		extra(tw)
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

	if err := os.WriteFile(filepath.Join(stagingDir, appliance.VPPBundleArchiveName), compressed, 0o644); err != nil { //nolint:gosec // G306: test fixture.
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stagingDir, appliance.VPPBundleManifestName), manifestBytes, 0o644); err != nil { //nolint:gosec // G306: test fixture.
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(stagingDir, appliance.VPPBundleSourcesDir), 0o755); err != nil { //nolint:gosec // G301: test fixture.
		t.Fatal(err)
	}
}

func writeFakeBundleOutputVariant(t *testing.T, stagingDir string, key appliance.VPPBundleKey, proofVariant string, extra func(*tar.Writer)) {
	t.Helper()
	if proofVariant != BundleWithout0107Variant {
		writeFakeBundleOutput(t, stagingDir, key, extra)
		return
	}
	payload := []byte("fake-vpp-elf")
	sum := sha256.Sum256(payload)
	hexSum := hex.EncodeToString(sum[:])
	markerBody := []byte("without-0107\n")
	markerSum := sha256.Sum256(markerBody)

	files := []programbundle.ManifestFile{
		{Path: "bin/vpp", Type: programbundle.EntryTypeFile, Mode: 0o755, Size: int64(len(payload)), SHA256: hexSum},
		{Path: "lib/ld-linux.so.2", Type: programbundle.EntryTypeFile, Mode: 0o755, Size: int64(len(payload)), SHA256: hexSum},
		{Path: "lib/vpp_plugins/pppoe_plugin.so", Type: programbundle.EntryTypeSymlink, Mode: 0o777, Target: "../libvpp.so"},
		{Path: "lib/libvpp.so", Type: programbundle.EntryTypeFile, Mode: 0o644, Size: int64(len(payload)), SHA256: hexSum},
		{Path: bundleProofVariantFile, Type: programbundle.EntryTypeFile, Mode: 0o644, Size: int64(len(markerBody)), SHA256: hex.EncodeToString(markerSum[:])},
	}
	manifest := &programbundle.Manifest{
		SchemaVersion: programbundle.ManifestSchemaVersion,
		Name:          "vpp",
		Version:       "26.06",
		SourceCommit:  key.Commit,
		PatchDigest:   key.PatchDigest,
		Arch:          key.Arch,
		Platform:      key.Platform,
		Entry:         "bin/vpp",
		Loader:        "lib/ld-linux.so.2",
		LibDir:        "lib",
		PluginDir:     "lib/vpp_plugins",
		Files:         files,
	}
	manifestBytes, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	for _, item := range []struct {
		name     string
		typeflag byte
		mode     int64
		body     []byte
		linkname string
	}{
		{name: "bin/vpp", typeflag: tar.TypeReg, mode: 0o755, body: payload},
		{name: "lib/ld-linux.so.2", typeflag: tar.TypeReg, mode: 0o755, body: payload},
		{name: "lib/vpp_plugins/pppoe_plugin.so", typeflag: tar.TypeSymlink, mode: 0o777, linkname: "../libvpp.so"},
		{name: "lib/libvpp.so", typeflag: tar.TypeReg, mode: 0o644, body: payload},
		{name: bundleProofVariantFile, typeflag: tar.TypeReg, mode: 0o644, body: markerBody},
		{name: appliance.VPPBundleManifestName, typeflag: tar.TypeReg, mode: 0o644, body: manifestBytes},
	} {
		hdr := &tar.Header{
			Name: item.name, Typeflag: item.typeflag, Mode: item.mode, Size: int64(len(item.body)), Linkname: item.linkname,
		}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatal(err)
		}
		if item.typeflag == tar.TypeReg {
			if _, err := tw.Write(item.body); err != nil {
				t.Fatal(err)
			}
		}
	}
	if extra != nil {
		extra(tw)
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

	if err := os.WriteFile(filepath.Join(stagingDir, appliance.VPPBundleArchiveName), compressed, 0o644); err != nil { //nolint:gosec // G306: test fixture.
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stagingDir, appliance.VPPBundleManifestName), manifestBytes, 0o644); err != nil { //nolint:gosec // G306: test fixture.
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(stagingDir, appliance.VPPBundleSourcesDir), 0o755); err != nil { //nolint:gosec // G301: test fixture.
		t.Fatal(err)
	}
}

func assertLinuxCPReferencePin(t *testing.T, readmePath string) {
	t.Helper()
	data, err := os.ReadFile(readmePath) //nolint:gosec // G304: readmePath is fixed relative to repository root.
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	if !strings.Contains(text, "frozen at VPP v26.06") {
		t.Errorf("%s does not pin VPP v26.06", readmePath)
	}
	if !strings.Contains(text, pinnedVPPCommit) {
		t.Errorf("%s does not name pinned commit %s", readmePath, pinnedVPPCommit)
	}
	if strings.Contains(text, "frozen at VPP v25.10") {
		t.Errorf("%s still pins v25.10", readmePath)
	}
}

func TestBundlePinMatchesPatchDirectory(t *testing.T) {
	root, err := lepath.Root()
	if err != nil {
		t.Fatal(err)
	}
	key, err := appliance.VPPBundleCacheKey(root, "amd64", appliance.VPPBundlePlatformDefault)
	if err != nil {
		t.Fatalf("VPPBundleCacheKey: %v", err)
	}
	pin := vppcomp.PinnedBundleIdentity()
	if strings.TrimPrefix(key.Version, "v") != pin.Version {
		t.Fatalf("PinnedVPPVersion = %q, want %q", pin.Version, strings.TrimPrefix(key.Version, "v"))
	}
	if key.Commit != pin.SourceCommit {
		t.Fatalf("PinnedVPPSourceCommit = %q, want %q", pin.SourceCommit, key.Commit)
	}
	if key.PatchDigest != pin.PatchDigest {
		t.Fatalf("PinnedVPPPatchDigest = %q, want %q", pin.PatchDigest, key.PatchDigest)
	}
}

func TestBundleBuildArgumentsIncludeProofVariantOnlyForCounterfactual(t *testing.T) {
	key := appliance.VPPBundleKey{
		Commit:      pinnedVPPCommit,
		SHA256:      pinnedVPPSHA256,
		Platform:    appliance.VPPBundlePlatformDefault,
		PatchDigest: "abc123",
	}
	baseArgs := bundleBuildArguments("/ctx", "/stage", key, "")
	if slices.Contains(baseArgs, "VPP_PROOF_VARIANT=baseline") || slices.Contains(baseArgs, "VPP_PROOF_VARIANT=without-0107") {
		t.Fatalf("baseline bundle args unexpectedly set VPP_PROOF_VARIANT: %v", baseArgs)
	}
	variantArgs := bundleBuildArguments("/ctx", "/stage", key, BundleWithout0107Variant)
	wantArg := "VPP_PROOF_VARIANT=without-0107"
	if !slices.Contains(variantArgs, wantArg) {
		t.Fatalf("without-0107 bundle args = %v, want %q", variantArgs, wantArg)
	}
}

func TestBundleVariantWithout0107BuildsCachesAndPreservesBaseline(t *testing.T) {
	root, err := lepath.Root()
	if err != nil {
		t.Fatal(err)
	}
	hostArch := kernelbuilder.HostArch()

	for _, buildVariantFirst := range []bool{false, true} {
		t.Setenv("XDG_CACHE_HOME", t.TempDir())
		var seenVariants []string
		runner := fakeBundleBuilder{
			fn: func(_ context.Context, _ string, stagingDir string, key appliance.VPPBundleKey, proofVariant string) error {
				seenVariants = append(seenVariants, proofVariant)
				writeFakeBundleOutputVariant(t, stagingDir, key, proofVariant, nil)
				return nil
			},
		}

		if buildVariantFirst {
			firstVar, buildErr := buildBundleForVariant(t.Context(), root, hostArch, "", bundleWithout0107, runner)
			if buildErr != nil {
				t.Fatal(buildErr)
			}
			if firstVar.Cached {
				t.Fatal("first without-0107 build reported Cached=true")
			}
			base, baseErr := buildBundleForVariant(t.Context(), root, hostArch, "", bundleBaseline, runner)
			if baseErr != nil {
				t.Fatal(baseErr)
			}
			if base.Cached {
				t.Fatal("first baseline build reported Cached=true")
			}
		} else {
			base, baseErr := buildBundleForVariant(t.Context(), root, hostArch, "", bundleBaseline, runner)
			if baseErr != nil {
				t.Fatal(baseErr)
			}
			if base.ProofVariant != baselineVariantName {
				t.Fatalf("baseline ProofVariant = %q, want %q", base.ProofVariant, baselineVariantName)
			}
			firstVar, buildErr := buildBundleForVariant(t.Context(), root, hostArch, "", bundleWithout0107, runner)
			if buildErr != nil {
				t.Fatal(buildErr)
			}
			if firstVar.Cached {
				t.Fatal("first without-0107 build reported Cached=true")
			}
		}

		// Both baseline and without-0107 must now hit cache independently.
		cachedBase, err := appliance.CachedVPPBundle(root, hostArch, "")
		if err != nil {
			t.Fatalf("baseline cache clobbered: %v", err)
		}
		if _, err := programbundle.ValidateArchive(cachedBase.ArchivePath); err != nil {
			t.Fatalf("baseline archive invalid: %v", err)
		}

		cachedVar, err := buildBundleForVariant(t.Context(), root, hostArch, "", bundleWithout0107, runner)
		if err != nil {
			t.Fatal(err)
		}
		if !cachedVar.Cached {
			t.Fatal("second without-0107 build did not hit cache")
		}
		if filepath.Base(cachedVar.Archive) != BundleWithout0107ArchiveName {
			t.Fatalf("variant archive = %q, want %s", cachedVar.Archive, BundleWithout0107ArchiveName)
		}
		if cachedVar.ProofVariant != BundleWithout0107Variant {
			t.Fatalf("variant ProofVariant = %q, want %q", cachedVar.ProofVariant, BundleWithout0107Variant)
		}
		manifest, err := programbundle.ValidateArchive(cachedVar.Archive)
		if err != nil {
			t.Fatalf("ValidateArchive(without-0107): %v", err)
		}
		if !slices.ContainsFunc(manifest.Files, func(f programbundle.ManifestFile) bool {
			return f.Path == bundleProofVariantFile
		}) {
			t.Fatalf("without-0107 archive missing %s", bundleProofVariantFile)
		}
		if len(seenVariants) != 2 {
			t.Fatalf("builder ran %d times (%v), want 2 (1 baseline + 1 without-0107)", len(seenVariants), seenVariants)
		}
	}
}

func TestBundleVariantWithout0107RejectsMissingProofMarker(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	root, err := lepath.Root()
	if err != nil {
		t.Fatal(err)
	}
	hostArch := kernelbuilder.HostArch()
	runner := fakeBundleBuilder{
		fn: func(_ context.Context, _ string, stagingDir string, key appliance.VPPBundleKey, _ string) error {
			// Deliberately write baseline payload without licences/proof-variant.
			writeFakeBundleOutput(t, stagingDir, key, nil)
			return nil
		},
	}
	_, err = buildBundleForVariant(t.Context(), root, hostArch, "", bundleWithout0107, runner)
	if err == nil || !strings.Contains(err.Error(), bundleProofVariantFile) {
		t.Fatalf("without-0107 build without %s error = %v, want error naming marker", bundleProofVariantFile, err)
	}
}

func TestBundleVariantRefusesUnknownName(t *testing.T) {
	for _, value := range []string{DeploymentWithout0108Variant, metadataVariantName, "other"} {
		if _, err := parseBundleVariant(value); err == nil {
			t.Fatalf("unknown bundle variant %q was accepted", value)
		}
		if _, err := BuildBundleVariant(t.Context(), t.TempDir(), "", "", value); err == nil {
			t.Fatalf("BuildBundleVariant accepted unknown variant %q", value)
		}
	}
	if _, code := Answer([]string{"bundle", variantKeyword, "other"}); code != 2 {
		t.Fatalf("Answer(bundle variant other) exited %d, want 2", code)
	}
}
