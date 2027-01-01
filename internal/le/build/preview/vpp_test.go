// VALIDATES: every binary a person installs carries the pinned VPP, the router
// lab's binary carries none, and the bundle offers the pin and the sources.
// PREVENTS: a preview without VPP, one that carries other VPP bytes than its
// manifest names, and a preview built from a stale pin.
package buildpreview

import (
	"bytes"
	"context"
	"crypto/sha256"
	"debug/elf"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/appliance"
	"github.com/ze-software/ze/internal/core/opererr"
	buildcompile "github.com/ze-software/ze/internal/le/build/compile"
	buildrelease "github.com/ze-software/ze/internal/le/build/release"
	gotoolchain "github.com/ze-software/ze/internal/le/go/toolchain"
	lepath "github.com/ze-software/ze/internal/le/le/path"
)

const (
	fixtureVPPVersion = "26.06"
	fixtureSourceName = "libx_1.0.orig.tar.xz"
	fixtureSourceBody = "source of an LGPL library"
	// Two binaries, two archives, two packages, the router lab's binary, the
	// VPP pin and one source archive.
	fixtureArtifacts = 9
)

func textSum(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:])
}

// fixturePinValue is a pin whose one source archive is fixtureSourceBody.
func fixturePinValue(t *testing.T) *buildrelease.VPPBundlePin {
	t.Helper()
	pin := &buildrelease.VPPBundlePin{
		Version: fixtureVPPVersion, SourceCommit: strings.Repeat("1", 40), PatchDigest: strings.Repeat("2", 64),
		Bundles: map[string]buildrelease.VPPPinnedBundle{},
		Sources: []buildrelease.VPPPinnedSource{{
			Name: fixtureSourceName, Component: "libx", License: "LGPL-2.1-only",
			URL: "https://example.org/" + fixtureSourceName, SHA256: textSum(fixtureSourceBody),
		}},
		Licenses: []buildrelease.VPPComponentLicense{{Component: "libx", License: "LGPL-2.1-only", Text: "libx licence text"}},
	}
	for _, arch := range []string{"amd64", "arm64"} {
		pin.Bundles["linux/"+arch] = buildrelease.VPPPinnedBundle{
			Key:         textSum("key " + arch),
			ArchiveName: "vpp-" + arch + ".tar.zst", ArchiveURL: "https://example.org/vpp-" + arch + ".tar.zst", ArchiveSHA256: textSum("archive " + arch),
			ManifestName: "vpp-" + arch + ".json", ManifestURL: "https://example.org/vpp-" + arch + ".json", ManifestSHA256: textSum("manifest " + arch),
		}
	}
	return pin
}

func fixtureVPP(t *testing.T) *VPP {
	t.Helper()
	record, err := describeVPP(fixturePinValue(t))
	if err != nil {
		t.Fatal(err)
	}
	return record
}

func fixturePin(t *testing.T, root string) {
	t.Helper()
	body, err := json.Marshal(fixturePinValue(t))
	if err != nil {
		t.Fatal(err)
	}
	put(t, root, buildrelease.VPPBundlePinFile, string(body))
}

func fixturePinInput(t *testing.T, root string) Input {
	t.Helper()
	sum, err := fileSum(filepath.Join(root, filepath.FromSlash(buildrelease.VPPBundlePinFile)))
	if err != nil {
		t.Fatal(err)
	}
	return Input{Path: buildrelease.VPPBundlePinFile, SHA256: sum}
}

// fixtureStage answers the pin of root with an overlay name for each
// architecture, and serves the source archive without a connection.
func fixtureStage(_ context.Context, root, _ string) (stagedVPP, error) {
	body, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(buildrelease.VPPBundlePinFile))) //nolint:gosec // G304: the fixture's own pin
	if err != nil {
		return stagedVPP{}, err
	}
	pin, err := buildrelease.ParseVPPBundlePin(body)
	if err != nil {
		return stagedVPP{}, err
	}
	return stagedVPP{
		pin:      pin,
		overlays: map[string]string{"amd64": "amd64 overlay", "arm64": "arm64 overlay"},
		fetch: func(_ context.Context, _, dest string) error {
			return os.WriteFile(dest, []byte(fixtureSourceBody), 0o600)
		},
	}, nil
}

// fixtureBinary answers different bytes for a daemon with VPP and one without.
func fixtureBinary(build buildcompile.DaemonBuild) []byte {
	return []byte("binary " + build.Arch + " with " + build.Overlay)
}

func TestPreviewCarriesVPPInEveryBinaryButTheLabs(t *testing.T) {
	root, deps := fixture(t)
	build := deps.build
	overlays := map[string]string{}
	deps.build = func(ctx context.Context, root string, target buildcompile.DaemonBuild) error {
		overlays[filepath.Base(target.Output)] = target.Overlay
		return build(ctx, root, target)
	}
	carries := map[string]bool{}
	deps.inspect = func(path, _ string, source Source, _ string) error {
		tagged := slices.Contains(source.Tags, appliance.VPPRuntimeBuildTag)
		if tagged != (source.VPP != nil) {
			t.Errorf("%s is inspected with the VPP tag %t and the VPP record %+v", path, tagged, source.VPP)
		}
		carries[filepath.Base(path)] = tagged
		return nil
	}
	out := filepath.Join(t.TempDir(), "preview")
	manifest, err := prepare(t.Context(), root, out, false, 0, deps)
	if err != nil {
		t.Fatal(err)
	}
	prefix := "ze-" + manifest.Version + "-linux-"
	for name, want := range map[string]string{prefix + "amd64": "amd64 overlay", prefix + "arm64": "arm64 overlay", prefix + "arm64-lab": ""} {
		got, built := overlays[name]
		if !built || got != want {
			t.Errorf("%s was built with the overlay %q (built %t), want %q", name, got, built, want)
		}
		if got, inspected := carries[name]; !inspected || got != (want != "") {
			t.Errorf("%s was inspected as carrying VPP: %t (inspected %t), want %t", name, got, inspected, want != "")
		}
	}
	if manifest.Source.VPP == nil || manifest.Source.VPP.Version != fixtureVPPVersion {
		t.Errorf("the manifest records the VPP %+v, want version %s", manifest.Source.VPP, fixtureVPPVersion)
	}
	if got, err := fileSum(filepath.Join(out, "vpp-bundle.json")); err != nil || got != fixturePinInput(t, root).SHA256 {
		t.Errorf("the pin in the bundle has SHA-256 %s (%v), want the checkout's", got, err)
	}
	if body, err := os.ReadFile(filepath.Join(out, fixtureSourceName)); err != nil || string(body) != fixtureSourceBody {
		t.Errorf("the source archive in the bundle holds %q (%v), want %q", body, err, fixtureSourceBody)
	}
}

// Each change keeps the outer checksums valid.
func TestCheckRefusesAVPPThatDiffersFromThePin(t *testing.T) {
	drop := func(manifest *Manifest, kind string) {
		manifest.Artifacts = slices.DeleteFunc(manifest.Artifacts, func(a Artifact) bool { return a.Kind == kind })
	}
	for name, tc := range map[string]struct {
		change func(t *testing.T, out string, manifest *Manifest)
		want   string
	}{
		"no lab binary": {func(_ *testing.T, _ string, m *Manifest) { drop(m, kindLabBinary) }, "router lab binary"},
		"no pin":        {func(_ *testing.T, _ string, m *Manifest) { drop(m, kindVPPPin) }, "vpp-bundle.json"},
		"no source":     {func(_ *testing.T, _ string, m *Manifest) { drop(m, kindVPPSource) }, fixtureSourceName},
		"another source": {func(t *testing.T, out string, m *Manifest) {
			put(t, out, "liby.tar.xz", "not in the pin")
			m.Artifacts = append(m.Artifacts, Artifact{File: "liby.tar.xz", Kind: kindVPPSource, SHA256: textSum("not in the pin")})
		}, "does not name"},
		"another pin": {func(t *testing.T, out string, m *Manifest) {
			pin := fixturePinValue(t)
			pin.PatchDigest = strings.Repeat("3", 64)
			body, err := json.Marshal(pin)
			if err != nil {
				t.Fatal(err)
			}
			put(t, out, "vpp-bundle.json", string(body))
			index := slices.IndexFunc(m.Artifacts, func(a Artifact) bool { return a.Kind == kindVPPPin })
			m.Artifacts[index].SHA256 = textSum(string(body))
		}, "differs from the captured"},
		"another bundle digest": {func(_ *testing.T, _ string, m *Manifest) {
			m.Source.VPP.Bundles[1].ArchiveSHA256 = strings.Repeat("4", 64)
		}, "manifest records"},
		"no VPP record": {func(_ *testing.T, _ string, m *Manifest) { m.Source.VPP = nil }, "manifest records"},
		"no VPP tag": {func(_ *testing.T, _ string, m *Manifest) {
			m.Source.Tags = m.Source.withoutVPP().Tags
			m.Source.Digest = sourceDigest(inputDigest(m.Source.Inputs), m.Source.Toolchain, m.Source.Tags)
		}, appliance.VPPRuntimeBuildTag},
		"a platform on the pin": {func(_ *testing.T, _ string, m *Manifest) {
			index := slices.IndexFunc(m.Artifacts, func(a Artifact) bool { return a.Kind == kindVPPPin })
			m.Artifacts[index].OS = "linux"
		}, "platform"},
	} {
		t.Run(name, func(t *testing.T) {
			root, deps := fixture(t)
			out := filepath.Join(t.TempDir(), "preview")
			manifest, err := prepare(t.Context(), root, out, false, 0, deps)
			if err != nil {
				t.Fatal(err)
			}
			tc.change(t, out, &manifest)
			rewriteManifest(t, out, manifest)
			_, err = check(out, deps.inspect)
			if err == nil {
				t.Fatal("the changed bundle was accepted")
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("refused with %q, want %q", err, tc.want)
			}
		})
	}
}

// VALIDATES: without a pin that matches the checkout, the real VPP step refuses
// the preview before the sources are listed or a daemon is compiled, and the
// refusal carries the command that starts the repair.
func TestPreviewRefusesAMissingOrStalePinFirst(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	for name, prepareRoot := range map[string]func(t *testing.T, root string){
		"missing": func(t *testing.T, root string) {
			if err := os.Remove(filepath.Join(root, filepath.FromSlash(buildrelease.VPPBundlePinFile))); err != nil {
				t.Fatal(err)
			}
		},
		"stale": func(t *testing.T, root string) {
			// The pin of the fixture names other patches than these.
			for file, body := range map[string]string{
				"Dockerfile":        "ARG VPP_COMMIT=" + strings.Repeat("1", 40) + "\nARG VPP_SHA256=" + strings.Repeat("5", 64) + "\n",
				"Dockerfile.bundle": "FROM fixture\n", "bundle-plugins.txt": "x_plugin.so\n", "LICENSE": "licence\n",
				"0001-x.patch": "newer patch\n", "ze/0100-y.patch": "newer patch\n",
			} {
				put(t, root, appliance.VPPBundlePatchesRel+"/"+file, body)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			root, deps := fixture(t)
			prepareRoot(t, root)
			deps.vpp = stageVPP
			deps.source = func(context.Context, string) (Source, error) {
				t.Error("the sources were listed before the refusal")
				return Source{}, errors.New("not reached")
			}
			deps.build = func(context.Context, string, buildcompile.DaemonBuild) error {
				t.Error("a daemon was compiled before the refusal")
				return nil
			}
			out := filepath.Join(t.TempDir(), "preview")
			_, err := prepare(t.Context(), root, out, false, 0, deps)
			refusal, ok := errors.AsType[*pinRefusal](err)
			if !ok {
				t.Fatalf("got %v, want a refusal of the pin", err)
			}
			operator, ok := errors.AsType[*opererr.Error](refusal.cause)
			if !ok {
				t.Fatalf("the refusal %v is no operator error", refusal)
			}
			if want := "./le build vpp bundle arch amd64"; operator.Fix() != want {
				t.Errorf("the refusal's command is %q, want %q", operator.Fix(), want)
			}
			if !strings.Contains(operator.Error(), buildrelease.VPPBundlePinFile) {
				t.Errorf("the refusal does not name the pin: %v", operator)
			}
			if _, err := os.Lstat(out); !os.IsNotExist(err) {
				t.Errorf("the refused preview left its directory behind: %v", err)
			}
		})
	}
}

// VALIDATES: a pinned asset comes from the cache only when the cached bytes have
// the pinned digest.
// PREVENTS: a preview that embeds a bundle this host compiled in place of the
// published one its manifest names.
func TestPinnedAssetIsNotTakenFromOtherCachedBytes(t *testing.T) {
	dir := t.TempDir()
	put(t, dir, "published", "published bytes")
	put(t, dir, "local build", "locally built bytes")
	rawURL := "file://" + filepath.ToSlash(filepath.Join(dir, "published"))
	for name, tc := range map[string]struct{ cached, want string }{
		"other bytes": {"local build", "published bytes"},
		"no file":     {"absent", "published bytes"},
	} {
		t.Run(name, func(t *testing.T) {
			fetch := cachedVPPFetcher(map[string]cachedVPPFile{rawURL: {path: filepath.Join(dir, tc.cached), sha256: textSum("published bytes")}})
			dest := filepath.Join(t.TempDir(), "asset")
			if err := fetch(t.Context(), rawURL, dest); err != nil {
				t.Fatal(err)
			}
			if body, err := os.ReadFile(dest); err != nil || string(body) != tc.want {
				t.Fatalf("fetched %q (%v), want %q", body, err, tc.want)
			}
		})
	}
	t.Run("pinned bytes", func(t *testing.T) {
		const unreachable = "https://example.invalid/asset"
		fetch := cachedVPPFetcher(map[string]cachedVPPFile{unreachable: {path: filepath.Join(dir, "published"), sha256: textSum("published bytes")}})
		dest := filepath.Join(t.TempDir(), "asset")
		if err := fetch(t.Context(), unreachable, dest); err != nil {
			t.Fatalf("the cached asset was not used: %v", err)
		}
	})
}

// VALIDATES: the checker reads the embedded bundle out of a real ELF file, from
// the variables Ze's own bundle_embed.go declares, for both architectures.
// Method: compile that file with stand-in bundles in a small program, once with
// the tag and once without it, and run neither.
func TestInspectReadsTheEmbeddedVPP(t *testing.T) {
	root, err := lepath.Root()
	if err != nil {
		t.Fatal(err)
	}
	embed, err := os.ReadFile(filepath.Join(root, "internal", "component", "vpp", "bundle_embed.go")) //nolint:gosec // G304: a fixed file of the checkout
	if err != nil {
		t.Fatal(err)
	}
	toolchain, err := gotoolchain.New(root)
	if err != nil {
		t.Fatal(err)
	}
	// The compiler stores an embedded file above 1 MB by another route.
	archive := bytes.Repeat([]byte("vpp archive "), 200_000)
	const manifest = `{"stand-in":"manifest"}`
	work := t.TempDir()
	put(t, work, "go.mod", "module github.com/ze-software/ze\n\ngo 1.24\n")
	put(t, work, "main.go", "package main\n\nimport \"github.com/ze-software/ze/internal/component/vpp\"\n\nfunc main() { println(vpp.Carried()) }\n")
	put(t, work, "internal/component/vpp/bundle_embed.go", string(embed))
	put(t, work, "internal/component/vpp/carried.go", "//go:build ze_vpp_runtime\n\npackage vpp\n\nfunc Carried() int {\n\tmanifest, _ := compiledEmbeddedBundleManifest()\n\tarchive, _ := compiledEmbeddedBundleArchive()\n\treturn len(manifest) + len(archive)\n}\n")
	put(t, work, "internal/component/vpp/carried_none.go", "//go:build !ze_vpp_runtime\n\npackage vpp\n\nfunc Carried() int { return 0 }\n")
	// The embedding of VPP brings the interception library that starts it.
	const library = "internal/core/programbundle/memlib"
	for _, name := range []string{"memlib.go", "embed_linux_amd64.go", "embed_linux_arm64.go", "memlib-amd64.so", "memlib-arm64.so"} {
		content, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(library), name)) //nolint:gosec // G304: a fixed file of the checkout
		if err != nil {
			t.Fatal(err)
		}
		put(t, work, library+"/"+name, string(content))
	}
	put(t, work, "internal/component/vpp/embedded/manifest.json", manifest)
	put(t, work, "internal/component/vpp/embedded/vpp-bundle.tar.zst", string(archive))
	for _, arch := range []string{"amd64", "arm64"} {
		t.Run(arch, func(t *testing.T) {
			compile := func(name, tags string) *elf.File {
				t.Helper()
				binary := filepath.Join(t.TempDir(), name)
				build := exec.CommandContext(t.Context(), "go", "build", "-trimpath", "-buildvcs=false", "-tags", tags, "-o", binary, ".") //nolint:gosec // the test owns its fixture, output and compiler arguments
				build.Dir = work
				build.Env = append(toolchain.EnvironmentContext(t.Context(), gotoolchain.EnvOptions{GOOS: "linux", GOARCH: arch}),
					"GOWORK=off", "GOENV=off", "GOFLAGS=-trimpath", "GOEXPERIMENT=", "GOAMD64=v1", "GOARM64=v8.0")
				if output, err := build.CombinedOutput(); err != nil {
					t.Fatalf("compile the %s fixture: %v\n%s", name, err, output)
				}
				file, err := elf.Open(binary)
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() {
					if err := file.Close(); err != nil {
						t.Errorf("close the %s fixture: %v", name, err)
					}
				})
				return file
			}
			with, without := compile("with-vpp", "ze_core "+appliance.VPPRuntimeBuildTag), compile("without-vpp", "ze_core")
			source := Source{Tags: []string{"ze_core", appliance.VPPRuntimeBuildTag}, VPP: &VPP{Bundles: []VPPBundle{
				{Arch: arch, ManifestSHA256: textSum(manifest), ArchiveSHA256: textSum(string(archive))},
			}}}
			if err := inspectVPP(with, arch, source); err != nil {
				t.Errorf("the binary with the pinned VPP is refused: %v", err)
			}
			if err := inspectVPP(without, arch, source.withoutVPP()); err != nil {
				t.Errorf("the lab's binary without VPP is refused: %v", err)
			}
			other := source
			other.VPP = &VPP{Bundles: []VPPBundle{{Arch: arch, ManifestSHA256: textSum(manifest), ArchiveSHA256: textSum("another bundle")}}}
			for name, tc := range map[string]struct {
				file   *elf.File
				source Source
				want   string
			}{
				"no VPP where it is recorded":  {without, source, "embeds no VPP bundle"},
				"VPP in the lab's binary":      {with, source.withoutVPP(), "must carry no VPP"},
				"another archive than pinned":  {with, other, "not the pinned"},
				"the tag without a VPP record": {with, Source{Tags: source.Tags}, "records no VPP"},
			} {
				err := inspectVPP(tc.file, arch, tc.source)
				if err == nil {
					t.Errorf("%s is accepted", name)
					continue
				}
				if !strings.Contains(err.Error(), tc.want) {
					t.Errorf("%s is refused with %q, want %q", name, err, tc.want)
				}
			}
		})
	}
}
