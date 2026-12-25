package appliance

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/appliance/instance"
	"github.com/ze-software/ze/internal/appliance/kernelbuilder"
)

// kernelImageMagic is where a vmlinuz of each arch carries its header magic.
var kernelImageMagic = map[string]struct {
	offset int
	magic  string
}{
	archAMD64: {offset: 0x202, magic: "HdrS"},
	archARM64: {offset: 0x38, magic: "ARMd"},
}

// writeRuntimeKernelTree lays out a runtime kernel tree for arch in dir.
func writeRuntimeKernelTree(t *testing.T, dir, arch string) {
	t.Helper()
	release := filepath.Join(dir, "lib", "modules", defaultKernelVersion+"-ze")
	if err := os.MkdirAll(release, 0o755); err != nil {
		t.Fatal(err)
	}
	header := kernelImageMagic[arch]
	image := make([]byte, 0x400)
	copy(image[header.offset:], header.magic)
	if err := os.WriteFile(filepath.Join(dir, "vmlinuz"), image, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(release, "modules.builtin"), []byte("kernel/net/mpls/mpls_router.ko\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// The provenance a build writes; Prepare derives the image's GPLv2 notice
	// from it and refuses a tree without one.
	digest, tracked := kernelbuilder.SourceDigest(defaultKernelVersion)
	if !tracked {
		t.Fatalf("kernel %s has no tracked digest", defaultKernelVersion)
	}
	provenance := "version=" + defaultKernelVersion + "\ntarget=runtime\nprofile=runtime\narch=" + arch + "\nmodules=yes\nbuilder=docker\n" +
		"source-url=https://cdn.kernel.org/pub/linux/kernel/v7.x/linux-" + defaultKernelVersion + ".tar.xz\nsource-sha256=" + digest + "\n"
	if err := os.WriteFile(filepath.Join(dir, kernelbuilder.ProvenanceName), []byte(provenance), 0o644); err != nil {
		t.Fatal(err)
	}
	manifest := kernelbuilder.KernelManifest{
		SchemaVersion:     kernelbuilder.ManifestSchemaVersion,
		KernelRelease:     defaultKernelVersion + "-ze",
		Architecture:      arch,
		BuildID:           "deadbeef0123456789abcdef0123456789abcdef",
		ConfigSHA256:      strings.Repeat("a", 64),
		VmlinuzSHA256:     strings.Repeat("b", 64),
		UpstreamVersion:   defaultKernelVersion,
		SourceURL:         "https://cdn.kernel.org/pub/linux/kernel/v7.x/linux-" + defaultKernelVersion + ".tar.xz",
		SourceSHA256:      digest,
		SourceRevision:    "v" + defaultKernelVersion + "+sha256:" + strings.Repeat("c", 64),
		Builder:           "docker",
		Profile:           "runtime",
		Patches:           []kernelbuilder.KernelPatch{},
		SecurityBackports: []kernelbuilder.KernelSecurityBackport{},
	}
	manifestBytes, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, kernelbuilder.ManifestName), append(manifestBytes, '\n'), 0o644); err != nil {
		t.Fatal(err)
	}
}

// setTestRuntimeKernelTree makes runtimeKernelTreeFn answer a fixture tree for
// the arch asked, and answers the list of arches it was asked for.
func setTestRuntimeKernelTree(t *testing.T) *[]string {
	t.Helper()
	asked := &[]string{}
	old := runtimeKernelTreeFn
	runtimeKernelTreeFn = func(_ string, arch string) (string, error) {
		*asked = append(*asked, arch)
		tree := filepath.Join(t.TempDir(), "runtime-"+arch)
		writeRuntimeKernelTree(t, tree, arch)
		return tree, nil
	}
	t.Cleanup(func() { runtimeKernelTreeFn = old })
	return asked
}

// TestResolveBuildParentDirUsesRuntimeKernel verifies `ze appliance build`
// resolves the runtime kernel for the image's arch and prepares an instance
// whose kernel package is that tree, replacing the builddir's kernel module.
//
// VALIDATES: AC-1 wiring, AC-11 arch keying.
// PREVENTS: an image prepared with no kernel, or with another arch's kernel.
func TestResolveBuildParentDirUsesRuntimeKernel(t *testing.T) {
	writeGokrazyFixture(t)
	asked := setTestRuntimeKernelTree(t)

	parent, cleanup, err := resolveBuildParentDir(&applianceConfig{Image: ImageConfig{Arch: archARM64}})
	if err != nil {
		t.Fatalf("resolveBuildParentDir: %v", err)
	}
	defer cleanup()

	if len(*asked) != 1 || (*asked)[0] != archARM64 {
		t.Fatalf("runtime kernel resolved for %v, want exactly [arm64]", *asked)
	}
	vmlinuz, err := os.ReadFile(filepath.Join(parent, "kernel", "vmlinuz"))
	if err != nil {
		t.Fatalf("prepared instance carries no kernel package: %v", err)
	}
	if got := string(vmlinuz[0x38:0x3c]); got != "ARMd" {
		t.Errorf("kernel package vmlinuz is not the arm64 tree (magic %q)", got)
	}
	mod, err := os.ReadFile(filepath.Join(parent, "ze", "builddir", filepath.FromSlash(instance.KernelModule), "go.mod"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(mod), "replace "+instance.KernelModule+" => "+filepath.Join(parent, "kernel")) {
		t.Errorf("prepared kernel module does not point at the assembled package:\n%s", mod)
	}
}

// TestResolveBuildParentDirRefusesUnresolvedKernel verifies a kernel that cannot
// be resolved fails the build before an instance is prepared.
//
// VALIDATES: AC-5 at the build entry point.
func TestResolveBuildParentDirRefusesUnresolvedKernel(t *testing.T) {
	root := writeGokrazyFixture(t)
	old := runtimeKernelTreeFn
	runtimeKernelTreeFn = func(string, string) (string, error) { return "", errors.New("no builder") }
	t.Cleanup(func() { runtimeKernelTreeFn = old })

	_, cleanup, err := resolveBuildParentDir(&applianceConfig{Image: ImageConfig{Arch: archAMD64}})
	cleanup()
	if err == nil || !strings.Contains(err.Error(), "resolve the amd64 runtime kernel") {
		t.Fatalf("err = %v, want the runtime kernel resolution failure", err)
	}
	if _, statErr := os.Stat(filepath.Join(root, "tmp")); !os.IsNotExist(statErr) {
		t.Errorf("an instance was prepared though the kernel was not resolved")
	}
}

// TestRuntimeKernelTreeServesCacheWithoutBuilding verifies a cached runtime
// kernel is answered from its cache entry and no builder is started.
//
// VALIDATES: AC-7.
// PREVENTS: a warm cache paying for a container or VM per image build.
func TestRuntimeKernelTreeServesCacheWithoutBuilding(t *testing.T) {
	t.Chdir(t.TempDir())
	writeRuntimeKernelRegistry(t)
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	setTestKernelBuild(t, func(kernelBuildSpec) error {
		t.Fatal("a cached runtime kernel started a build")
		return nil
	})
	cached, err := kernelCachePathFor(".", defaultKernelVersion, archARM64, runtimeKernelProfile, "", kernelTargetRuntime)
	if err != nil {
		t.Fatal(err)
	}
	writeRuntimeKernelTree(t, cached, archARM64)

	tree, err := RuntimeKernelTree(".", archARM64)
	if err != nil {
		t.Fatalf("RuntimeKernelTree: %v", err)
	}
	if tree != cached {
		t.Errorf("tree = %s, want the cache entry %s", tree, cached)
	}
}

// TestColdOfflineCacheNamesRemedy verifies a cold cache whose build fails (no
// network for the source tarball) names the cache path and the command that
// fills it.
//
// VALIDATES: AC-10.
func TestColdOfflineCacheNamesRemedy(t *testing.T) {
	t.Chdir(t.TempDir())
	writeRuntimeKernelRegistry(t)
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	setTestKernelBuild(t, func(kernelBuildSpec) error {
		return errors.New("download linux-" + defaultKernelVersion + ".tar.xz: dial tcp: lookup cdn.kernel.org: no such host")
	})
	cached, err := kernelCachePathFor(".", defaultKernelVersion, runtime.GOARCH, runtimeKernelProfile, "", kernelTargetRuntime)
	if err != nil {
		t.Fatal(err)
	}

	_, err = RuntimeKernelTree(".", runtime.GOARCH)
	if err == nil {
		t.Fatal("a cold cache with no network resolved a kernel")
	}
	for _, want := range []string{cached, "on this host", "\n./bin/ze-host appliance kernel --target runtime --arch " + runtime.GOARCH, "no such host"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error does not name %q:\n%v", want, err)
		}
	}
}

// TestColdForeignArchCacheRefusesBeforeBuilding verifies an image arch the
// host cannot build, with no cache entry, is refused before any build starts,
// and that the fix names the two moves that work: building the image on a host
// of that arch, or setting image.arch to the host's arch. Building the kernel
// "on an <arch> host" fills that host's cache, never this one, so the old
// remedy could not fix this host.
//
// VALIDATES: AC-10, AC-13.
func TestColdForeignArchCacheRefusesBeforeBuilding(t *testing.T) {
	t.Chdir(t.TempDir())
	writeRuntimeKernelRegistry(t)
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	foreign := archARM64
	if runtime.GOARCH == archARM64 {
		foreign = archAMD64
	}
	setTestKernelBuild(t, func(kernelBuildSpec) error {
		t.Fatalf("a %s kernel build started on a %s host", foreign, runtime.GOARCH)
		return nil
	})
	cached, err := kernelCachePathFor(".", defaultKernelVersion, foreign, runtimeKernelProfile, "", kernelTargetRuntime)
	if err != nil {
		t.Fatal(err)
	}

	_, err = RuntimeKernelTree(".", foreign)
	if err == nil {
		t.Fatal("a cold cache for a foreign arch resolved a kernel")
	}
	for _, want := range []string{
		cached,
		"this " + runtime.GOARCH + " host cannot build it",
		"run this on an " + foreign + " host",
		"\n./bin/ze-host appliance kernel --target runtime --arch " + foreign,
	} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error does not name %q:\n%v", want, err)
		}
	}

	// The image build is refused before it starts, and its fix names this
	// appliance's file and the build command, never a kernel build for the
	// foreign arch, which would fill another host's cache.
	reachErr := runtimeKernelReachable(".", foreign)
	foreignErr, ok := errors.AsType[*foreignArchKernelError](reachErr)
	if !ok {
		t.Fatalf("runtimeKernelReachable(%s) = %v, want the foreign-arch refusal", foreign, reachErr)
	}
	dir := t.TempDir()
	refusal := foreignErr.forInstance(dir, "lab").Error()
	lines := strings.Split(refusal, "\n")
	for _, want := range []string{
		cached,
		"build the image on an " + foreign + " host",
		`"arch": "` + runtime.GOARCH + `"} in ` + ConfigPath(dir, "lab"),
	} {
		if !strings.Contains(refusal, want) {
			t.Errorf("image-build refusal does not name %q:\n%s", want, refusal)
		}
	}
	if last := lines[len(lines)-1]; last != "./bin/ze-host appliance --dir "+dir+" build lab" {
		t.Errorf("image-build refusal does not end with the build command on its own line:\n%s", refusal)
	}
	if strings.Contains(refusal, "--arch "+foreign) {
		t.Errorf("image-build refusal offers a kernel build for %s, which fills another host's cache:\n%s", foreign, refusal)
	}
	if err := runtimeKernelReachable(".", runtime.GOARCH); err != nil {
		t.Errorf("runtimeKernelReachable refused the host's own arch: %v", err)
	}
}

// TestForeignArchBuildFetchesNoFirmware verifies a kernel build for an arch
// this host cannot build is refused before the hardware-kms firmware download.
//
// VALIDATES: round-2 NOTE 6, validation before the fetch.
func TestForeignArchBuildFetchesNoFirmware(t *testing.T) {
	cache := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", cache)
	foreign := archARM64
	if runtime.GOARCH == archARM64 {
		foreign = archAMD64
	}
	setTestKernelBuild(t, func(kernelBuildSpec) error {
		t.Fatalf("a %s kernel build started on a %s host", foreign, runtime.GOARCH)
		return nil
	})
	td, err := kernelTargetFor(kernelTargetInstaller)
	if err != nil {
		t.Fatal(err)
	}
	err = buildKernelArtifact(".", defaultKernelVersion, foreign, hardwareKMSProfile, "", td, "")
	if err == nil || !strings.Contains(err.Error(), "cannot be built here") {
		t.Fatalf("buildKernelArtifact(%s) = %v, want the arch refusal", foreign, err)
	}
	if _, statErr := os.Stat(filepath.Join(cache, cacheSubdir, firmwareCacheDir)); !errors.Is(statErr, os.ErrNotExist) {
		t.Errorf("firmware was fetched for a build this host refuses (stat: %v)", statErr)
	}
}

// TestImageRuntimeKernelTreeNamesTheImageBuild verifies the refusal an image
// build of a foreign arch meets on a cold cache names that image build, on the
// foreign host and on this one, and never a bare kernel build: a kernel built
// on another host fills that host's cache, so `./bin/ze-host appliance kernel`
// there leaves this host's image build refused.
//
// VALIDATES: spec-ze-image-docker-host AC-4 (the amd64 image's refusal on an
// arm64 host).
// PREVENTS: `./le setup docker host build arch amd64` on a Mac answering a
// command that cannot make it succeed.
func TestImageRuntimeKernelTreeNamesTheImageBuild(t *testing.T) {
	t.Chdir(t.TempDir())
	writeRuntimeKernelRegistry(t)
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	foreign := archARM64
	if runtime.GOARCH == archARM64 {
		foreign = archAMD64
	}
	setTestKernelBuild(t, func(kernelBuildSpec) error {
		t.Fatalf("a %s kernel build started on a %s host", foreign, runtime.GOARCH)
		return nil
	})
	imageBuild := func(arch string) string { return "./le setup docker host build arch " + arch }

	_, err := ImageRuntimeKernelTree(".", foreign, imageBuild)
	if err == nil {
		t.Fatal("a cold cache for a foreign arch resolved a kernel")
	}
	for _, want := range []string{
		"this " + runtime.GOARCH + " host cannot build it",
		"build the image on an " + foreign + " host:\n./le setup docker host build arch " + foreign,
		"or build an " + runtime.GOARCH + " image here:\n./le setup docker host build arch " + runtime.GOARCH,
	} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error does not name %q:\n%v", want, err)
		}
	}
	if strings.Contains(err.Error(), "appliance kernel") {
		t.Errorf("error names a kernel build, which fills another host's cache:\n%v", err)
	}
}
