// VALIDATES: every Linux release target carries Ze's own VPP. Build and Rebuild
// read the committed pin from the tag being built, refuse a Linux target
// without a usable pin before the first compile, and refuse a pin written for
// other VPP build inputs. `le build release vpp-pin` writes that pin from the
// cached bundles, or from bundle directories another host built.
// PREVENTS: a Linux download that silently ships without VPP, a pin that names
// a VPP the tagged tree no longer describes, and a digest typed by hand.
package buildrelease

import (
	"archive/tar"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/appliance"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/programbundle"
)

const testPinLicenceText = "Copyright (C) The Fixture Authors <authors@fixture.invalid>\n\nLicence text.\n"

// pinFixture is a checkout holding the VPP build inputs, one bundle in the
// cache and the other in a directory copied from another host.
type pinFixture struct {
	root        string
	assets      string
	amd64Bundle string
}

func writePinTestFile(t *testing.T, path string, body []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, body, 0o600); err != nil {
		t.Fatal(err)
	}
}

func newPinFixture(t *testing.T) pinFixture {
	t.Helper()
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	root := t.TempDir()
	patches := filepath.Join(root, filepath.FromSlash(appliance.VPPBundlePatchesRel))
	for name, body := range map[string]string{
		"Dockerfile":               "FROM fixture\nARG VPP_COMMIT=c3200b88dc46bd380f00a49ca3392a102cc1980b\nARG VPP_SHA256=ee226ca1336c69ebe8b1e14535bd09bcab3ab46fbf341a69fa57e16d340af305\n",
		"Dockerfile.bundle":        "FROM fixture\n",
		"bundle-plugins.txt":       "af_packet_plugin.so\n",
		"LICENSE":                  "Apache-2.0\n",
		"0013-pppoe.patch":         "diff --git a/x b/x\n",
		"ze/0100-pppoe-test.patch": "diff --git a/y b/y\n",
	} {
		writePinTestFile(t, filepath.Join(patches, filepath.FromSlash(name)), []byte(body))
	}
	writePinTestFile(t, filepath.Join(root, "LICENSE"), []byte("Apache-2.0\n"))
	writePinTestFile(t, filepath.Join(root, "README.md"), []byte("# Ze Release Fixture\n"))

	arm64Key, err := appliance.VPPBundleCacheKey(root, archARM64, "")
	if err != nil {
		t.Fatal(err)
	}
	writeTestVPPBundle(t, arm64Key, arm64Key.CacheDir)
	amd64Key, err := appliance.VPPBundleCacheKey(root, archAMD64, "")
	if err != nil {
		t.Fatal(err)
	}
	amd64Bundle := filepath.Join(t.TempDir(), filepath.Base(amd64Key.CacheDir))
	writeTestVPPBundle(t, amd64Key, amd64Bundle)
	return pinFixture{root: root, assets: filepath.Join(t.TempDir(), "assets"), amd64Bundle: amd64Bundle}
}

func writeTestVPPBundle(t *testing.T, key appliance.VPPBundleKey, dir string) {
	t.Helper()
	members := []struct {
		name string
		mode uint32
		body []byte
	}{
		{"bin/vpp", 0o755, []byte("vpp-for-" + key.Arch)},
		{"licences/libc6-copyright", 0o644, []byte(testPinLicenceText)},
	}
	manifest := programbundle.Manifest{
		SchemaVersion: programbundle.ManifestSchemaVersion,
		Name:          "vpp",
		Version:       "26.06",
		SourceCommit:  key.Commit,
		PatchDigest:   key.PatchDigest,
		Arch:          key.Arch,
		Platform:      key.Platform,
		Entry:         "bin/vpp",
		Licences: []programbundle.ManifestLicence{{
			Component: "libc6", Licence: "LGPL-2.1-or-later",
			TextPath: "licences/libc6-copyright", SourceTar: "sources/glibc_2.39.orig.tar.xz",
		}},
	}
	for _, member := range members {
		sum := sha256.Sum256(member.body)
		manifest.Files = append(manifest.Files, programbundle.ManifestFile{
			Path: member.name, Type: programbundle.EntryTypeFile, Mode: member.mode,
			Size: int64(len(member.body)), SHA256: hex.EncodeToString(sum[:]),
		})
	}
	manifestBody, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	var archive bytes.Buffer
	tw := tar.NewWriter(&archive)
	add := func(name string, mode uint32, body []byte) {
		header := tar.Header{Name: name, Typeflag: tar.TypeReg, Mode: int64(mode), Size: int64(len(body))}
		if err := tw.WriteHeader(&header); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write(body); err != nil {
			t.Fatal(err)
		}
	}
	for _, member := range members {
		add(member.name, member.mode, member.body)
	}
	add(programbundle.ManifestFileName, 0o644, manifestBody)
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	writePinTestFile(t, filepath.Join(dir, appliance.VPPBundleArchiveName), archive.Bytes())
	writePinTestFile(t, filepath.Join(dir, appliance.VPPBundleManifestName), manifestBody)
	sources := filepath.Join(dir, appliance.VPPBundleSourcesDir)
	writePinTestFile(t, filepath.Join(sources, "glibc_2.39.orig.tar.xz"), []byte("glibc source"))
	writePinTestFile(t, filepath.Join(sources, "glibc_2.39-0ubuntu8.dsc"), []byte("glibc description"))
}

func (f pinFixture) options() *VPPPinOptions {
	return &VPPPinOptions{
		RepoRoot:   f.root,
		BaseURL:    "file://" + filepath.ToSlash(f.assets),
		AssetsDir:  f.assets,
		BundleDirs: []string{f.amd64Bundle},
	}
}

func (f pinFixture) writePin(t *testing.T) VPPPinResult {
	t.Helper()
	result, err := WriteVPPBundlePin(f.options())
	if err != nil {
		t.Fatalf("WriteVPPBundlePin: %v", err)
	}
	return result
}

// commitAndTag commits everything under root, tags it, and answers options for
// a rebuild of that tag which names no pin of its own.
func (f pinFixture) commitAndTag(t *testing.T) BuildOptions {
	t.Helper()
	commitTime := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	stamp := commitTime.Format(time.RFC3339)
	git := func(args ...string) string {
		t.Helper()
		base := []string{
			"-C", f.root, "-c", "user.name=Ze Test", "-c", "user.email=test@ze.invalid",
			"-c", "commit.gpgsign=false", "-c", "tag.gpgsign=false",
		}
		cmd := exec.CommandContext(t.Context(), "git", append(base, args...)...) //nolint:gosec // fixture git
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_DATE="+stamp, "GIT_COMMITTER_DATE="+stamp)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	git("init", "-b", "main")
	git("add", "--all")
	git("commit", "-m", "release fixture")
	git("tag", testBuildTag)
	commit := git("rev-parse", testBuildTag+"^{commit}")

	opts := testBuildOptions(f.root, commit, commitTime, filepath.Join(t.TempDir(), "dist", testBuildTag))
	opts.GPGSigner = nil
	opts.UpdateSigner = nil
	return opts
}

func requireVPPRefusal(t *testing.T, err error, wants ...string) {
	t.Helper()
	if err == nil {
		t.Fatal("got no error, want a refusal")
	}
	if _, ok := errors.AsType[*opererr.Error](err); !ok {
		t.Errorf("refusal is %T, want *opererr.Error", err)
	}
	for _, want := range wants {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("refusal does not say %q:\n%s", want, err.Error())
		}
	}
}

// A pin the action wrote is enough to build every Linux target with the VPP of
// its own architecture, and to publish the sources and the licences.
func TestVPPPinFromBundlesBuildsEveryLinuxTarget(t *testing.T) {
	fixture := newPinFixture(t)
	result := fixture.writePin(t)
	if want := filepath.Join(fixture.root, filepath.FromSlash(VPPBundlePinFile)); result.Pin != want {
		t.Errorf("result.Pin = %q, want %q", result.Pin, want)
	}
	// Two archives, two manifests, and one copy of the two shared sources.
	if len(result.Assets) != 6 {
		t.Fatalf("result names %d assets, want 6: %+v", len(result.Assets), result.Assets)
	}
	for _, asset := range result.Assets {
		sum, err := FileSHA256(filepath.Join(fixture.assets, asset.Name))
		if err != nil {
			t.Fatalf("asset %s is not ready to upload: %v", asset.Name, err)
		}
		if sum != asset.SHA256 {
			t.Errorf("asset %s has digest %s, the pin says %s", asset.Name, sum, asset.SHA256)
		}
	}

	opts := fixture.commitAndTag(t)
	embedded := map[string]string{}
	opts.BuildBinary = func(ctx context.Context, srcDir string, meta TagMetadata, target Target, outputPath string) error {
		body, err := os.ReadFile(filepath.Join(srcDir, filepath.FromSlash(embeddedBundleRelDir), embeddedManifestName))
		if err == nil {
			manifest, parseErr := programbundle.ParseManifest(body)
			if parseErr != nil {
				return parseErr
			}
			embedded[target.Pair()] = manifest.Arch
		}
		return fakeDeterministicBuilder(ctx, srcDir, meta, target, outputPath)
	}
	rebuilt, err := Rebuild(t.Context(), &opts)
	if err != nil {
		t.Fatalf("Rebuild: %v", err)
	}
	if len(embedded) != 2 {
		t.Errorf("targets compiled with VPP = %v, want linux/amd64 and linux/arm64 only", embedded)
	}
	for _, arch := range []string{archAMD64, archARM64} {
		if embedded[osLinux+"/"+arch] != arch {
			t.Errorf("linux/%s embeds the VPP of %q", arch, embedded[osLinux+"/"+arch])
		}
	}
	names := artifactNames(rebuilt.Artifacts)
	for _, source := range []string{"glibc_2.39.orig.tar.xz", "glibc_2.39-0ubuntu8.dsc"} {
		if !slices.Contains(names, source) {
			t.Errorf("release omits source archive %s: %v", source, names)
		}
	}
	arm64Target, err := LookupTarget(osLinux, archARM64)
	if err != nil {
		t.Fatal(err)
	}
	deb := readDebPackage(t, filepath.Join(opts.OutputDir, DebName(testBuildTag, arm64Target)))
	copyright := string(deb.dataFiles["./usr/share/doc/ze/copyright"].body)
	for _, want := range []string{"Component: libc6", "LGPL-2.1-or-later", "The Fixture Authors <authors@fixture.invalid>"} {
		if !strings.Contains(copyright, want) {
			t.Errorf("package copyright omits %q", want)
		}
	}
}

// Every way a Linux target can lack a usable pin refuses before a compile, and
// names the command that builds the bundle the target needs.
func TestLinuxReleaseWithoutAUsableVPPPinIsRefused(t *testing.T) {
	rewritePin := func(t *testing.T, fixture pinFixture, edit func(map[string]any)) {
		t.Helper()
		path := filepath.Join(fixture.root, filepath.FromSlash(VPPBundlePinFile))
		body, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var pin map[string]any
		if err := json.Unmarshal(body, &pin); err != nil {
			t.Fatal(err)
		}
		edit(pin)
		body, err = json.Marshal(pin)
		if err != nil {
			t.Fatal(err)
		}
		writePinTestFile(t, path, body)
	}
	patchFile := func(fixture pinFixture, name string) string {
		return filepath.Join(fixture.root, filepath.FromSlash(appliance.VPPBundlePatchesRel), name)
	}
	for _, tc := range []struct {
		name    string
		prepare func(t *testing.T, fixture pinFixture)
		wants   []string
	}{
		{
			name:    "no pin file",
			prepare: func(*testing.T, pinFixture) {},
			wants:   []string{VPPBundlePinFile, "./le build vpp bundle arch amd64", "vpp-pin"},
		},
		{
			name: "no entry for one architecture",
			prepare: func(t *testing.T, fixture pinFixture) {
				fixture.writePin(t)
				rewritePin(t, fixture, func(pin map[string]any) {
					bundles, ok := pin["bundles"].(map[string]any)
					if !ok {
						t.Fatal("pin has no bundles object")
					}
					delete(bundles, "linux/arm64")
				})
			},
			wants: []string{"linux/arm64", "./le build vpp bundle arch arm64"},
		},
		{
			name: "a patch changed after the pin",
			prepare: func(t *testing.T, fixture pinFixture) {
				fixture.writePin(t)
				writePinTestFile(t, patchFile(fixture, "0013-pppoe.patch"), []byte("changed patch\n"))
			},
			wants: []string{"linux/amd64", "./le build vpp bundle arch amd64"},
		},
		{
			// The plugin list is outside the patch digest, and changes what VPP does.
			name: "the plugin list changed after the pin",
			prepare: func(t *testing.T, fixture pinFixture) {
				fixture.writePin(t)
				writePinTestFile(t, patchFile(fixture, "bundle-plugins.txt"), []byte("osi_plugin.so\n"))
			},
			wants: []string{"linux/amd64", "./le build vpp bundle arch amd64"},
		},
		{
			name: "an unknown key",
			prepare: func(t *testing.T, fixture pinFixture) {
				fixture.writePin(t)
				rewritePin(t, fixture, func(pin map[string]any) { pin["bundels"] = "typo" })
			},
			wants: []string{VPPBundlePinFile, "bundels"},
		},
		{
			name: "no source archives",
			prepare: func(t *testing.T, fixture pinFixture) {
				fixture.writePin(t)
				rewritePin(t, fixture, func(pin map[string]any) { pin["sources"] = []any{} })
			},
			wants: []string{VPPBundlePinFile, "source"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fixture := newPinFixture(t)
			tc.prepare(t, fixture)
			opts := fixture.commitAndTag(t)
			opts.BuildBinary = func(context.Context, string, TagMetadata, Target, string) error {
				t.Error("a target was compiled before the refusal")
				return nil
			}
			_, err := Rebuild(t.Context(), &opts)
			requireVPPRefusal(t, err, tc.wants...)
		})
	}
}

// The pin of the tag decides, not the one in the working tree.
func TestVPPPinIsReadFromTheTag(t *testing.T) {
	fixture := newPinFixture(t)
	opts := fixture.commitAndTag(t)
	fixture.writePin(t)
	_, err := Rebuild(t.Context(), &opts)
	requireVPPRefusal(t, err, VPPBundlePinFile)
}

func TestReleaseWithoutLinuxTargetsNeedsNoVPPPin(t *testing.T) {
	fixture := newPinFixture(t)
	opts := fixture.commitAndTag(t)
	opts.Targets = []string{"darwin/arm64"}
	if _, err := Rebuild(t.Context(), &opts); err != nil {
		t.Fatalf("Rebuild(darwin/arm64): %v", err)
	}
}

func TestVPPPinActionRefusals(t *testing.T) {
	for _, tc := range []struct {
		name  string
		edit  func(t *testing.T, fixture pinFixture, opts *VPPPinOptions)
		wants []string
	}{
		{
			name:  "no bundle for one architecture",
			edit:  func(_ *testing.T, _ pinFixture, opts *VPPPinOptions) { opts.BundleDirs = nil },
			wants: []string{"linux/amd64", "'bundle'", "./le build vpp bundle arch amd64"},
		},
		{
			name: "bundle built from other inputs",
			edit: func(t *testing.T, fixture pinFixture, _ *VPPPinOptions) {
				plugins := filepath.Join(fixture.root, filepath.FromSlash(appliance.VPPBundlePatchesRel), "bundle-plugins.txt")
				writePinTestFile(t, plugins, []byte("osi_plugin.so\n"))
			},
			wants: []string{"v26.06-amd64-", "./le build vpp bundle arch amd64"},
		},
		{
			name: "two bundles for one architecture",
			edit: func(_ *testing.T, fixture pinFixture, opts *VPPPinOptions) {
				opts.BundleDirs = []string{fixture.amd64Bundle, fixture.amd64Bundle}
			},
			wants: []string{"linux/amd64"},
		},
		{
			name: "one source name with two contents",
			edit: func(t *testing.T, fixture pinFixture, _ *VPPPinOptions) {
				writePinTestFile(t, filepath.Join(fixture.amd64Bundle, "sources", "glibc_2.39-0ubuntu8.dsc"), []byte("other"))
			},
			wants: []string{"glibc_2.39-0ubuntu8.dsc"},
		},
		{
			name: "a source no component claims",
			edit: func(t *testing.T, fixture pinFixture, _ *VPPPinOptions) {
				writePinTestFile(t, filepath.Join(fixture.amd64Bundle, "sources", ".DS_Store"), []byte("x"))
			},
			wants: []string{".DS_Store"},
		},
		{
			name:  "http base URL",
			edit:  func(_ *testing.T, _ pinFixture, opts *VPPPinOptions) { opts.BaseURL = "http://files.fixture.invalid" },
			wants: []string{"http://files.fixture.invalid", "https://"},
		},
		{
			name: "assets directory in use",
			edit: func(t *testing.T, fixture pinFixture, _ *VPPPinOptions) {
				writePinTestFile(t, filepath.Join(fixture.assets, "kept"), []byte("x"))
			},
			wants: []string{"not empty"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fixture := newPinFixture(t)
			opts := fixture.options()
			tc.edit(t, fixture, opts)
			_, err := WriteVPPBundlePin(opts)
			requireVPPRefusal(t, err, tc.wants...)
			if _, statErr := os.Stat(filepath.Join(fixture.root, filepath.FromSlash(VPPBundlePinFile))); !os.IsNotExist(statErr) {
				t.Errorf("a refused run left a pin file (stat: %v)", statErr)
			}
		})
	}
}
