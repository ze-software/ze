package appliance

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/appliance/kernelbuilder"
	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/kernelrelease"
)

// Native builder behavior has package-level fixtures in
// internal/appliance/kernelbuilder. These tests cover the appliance request
// wiring and cache integration without launching Docker or QEMU.

// fakeInstallerConfig covers every symbol in the test installer registry
// manifests plus the universal floor, so a fake build's emitted config passes
// enforcement for any installer profile.
const fakeInstallerConfig = "CONFIG_IP_PNP_DHCP=y\nCONFIG_EXT4_FS=y\nCONFIG_BLK_DEV_INITRD=y\nCONFIG_DEVTMPFS_MOUNT=y\nCONFIG_QUOTA=y\nCONFIG_QFMT_V2=y\n" +
	"CONFIG_VIRTIO_NET=y\nCONFIG_VIRTIO_BLK=y\n" +
	"CONFIG_EFI=y\nCONFIG_EFI_STUB=y\nCONFIG_FB_EFI=y\nCONFIG_FRAMEBUFFER_CONSOLE=y\n" +
	"CONFIG_E1000E=y\nCONFIG_IGB=y\nCONFIG_IGC=y\nCONFIG_R8169=y\nCONFIG_SATA_AHCI=y\n" +
	"CONFIG_BLK_DEV_NVME=y\nCONFIG_BLK_DEV_LOOP=y\nCONFIG_VFAT_FS=y\nCONFIG_EXFAT_FS=y\n"

func kernelTestServer(t *testing.T, content []byte, checksumHex string) *httptest.Server {
	t.Helper()
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/Image"):
			w.Write(content) //nolint:errcheck // test fixture
		case strings.HasSuffix(r.URL.Path, "/Image.sha256"):
			fmt.Fprintf(w, "%s  Image\n", checksumHex) //nolint:errcheck // test fixture
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func setTestHTTP(t *testing.T, fn func(string) (*http.Response, error)) {
	t.Helper()
	old := httpGetFn
	httpGetFn = fn
	t.Cleanup(func() { httpGetFn = old })
}

// setTestKernelBuild substitutes the native builder invocation so unit tests
// exercise resolveKernel without Docker or QEMU.
func setTestKernelBuild(t *testing.T, fn func(kernelBuildSpec) error) {
	t.Helper()
	old := kernelBuildFn
	kernelBuildFn = fn
	t.Cleanup(func() { kernelBuildFn = old })
}

// fakeInstallerBuild writes an installer Image + config that passes enforcement.
func fakeInstallerBuild(content string) func(kernelBuildSpec) error {
	return func(spec kernelBuildSpec) error {
		if err := os.MkdirAll(spec.outDir, 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(spec.outDir, "Image"), []byte(content), 0o644); err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(spec.outDir, "config"), []byte(fakeInstallerConfig), 0o644)
	}
}

func writeInstallerKernelRegistry(t *testing.T) {
	t.Helper()
	configDir := kernelInstallerConfigDir
	builderDir := kernelBuilderDir
	nativeDir := filepath.Join("internal", "appliance", "kernelbuilder")
	for _, dir := range []string{configDir, builderDir, nativeDir} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	files := map[string]string{
		filepath.Join(configDir, "kernel.config"):    "CONFIG_IP_PNP_DHCP=y\nCONFIG_EXT4_FS=y\nCONFIG_BLK_DEV_INITRD=y\nCONFIG_DEVTMPFS_MOUNT=y\nCONFIG_QUOTA=y\nCONFIG_QFMT_V2=y\n",
		filepath.Join(configDir, "kernel.require"):   "CONFIG_IP_PNP_DHCP\nCONFIG_EXT4_FS\nCONFIG_BLK_DEV_INITRD\nCONFIG_DEVTMPFS_MOUNT\n",
		filepath.Join(configDir, "qemu.config"):      "CONFIG_VIRTIO_NET=y\nCONFIG_VIRTIO_BLK=y\n",
		filepath.Join(configDir, "qemu.require"):     "CONFIG_VIRTIO_NET\nCONFIG_VIRTIO_BLK\n",
		filepath.Join(configDir, "hardware.config"):  "CONFIG_EFI=y\nCONFIG_EFI_STUB=y\nCONFIG_FB_EFI=y\nCONFIG_FRAMEBUFFER_CONSOLE=y\nCONFIG_E1000E=y\nCONFIG_IGB=y\nCONFIG_IGC=y\nCONFIG_R8169=y\nCONFIG_SATA_AHCI=y\nCONFIG_BLK_DEV_NVME=y\nCONFIG_BLK_DEV_LOOP=y\nCONFIG_VFAT_FS=y\nCONFIG_EXFAT_FS=y\n",
		filepath.Join(configDir, "hardware.require"): "CONFIG_EFI\nCONFIG_EFI_STUB\nCONFIG_FB_EFI\nCONFIG_FRAMEBUFFER_CONSOLE\nCONFIG_E1000E\nCONFIG_IGB\nCONFIG_IGC\nCONFIG_R8169\nCONFIG_SATA_AHCI\nCONFIG_BLK_DEV_NVME\nCONFIG_BLK_DEV_LOOP\nCONFIG_VFAT_FS\nCONFIG_EXFAT_FS\n",
		filepath.Join(builderDir, "main.go"):         "package main\n",
		filepath.Join(nativeDir, "driver.go"):        "package kernelbuilder\n",
		"go.mod":                                     "module github.com/ze-software/ze\n",
	}
	for _, name := range kernelbuilder.BuildSources {
		files[filepath.Join(nativeDir, name)] = "package kernelbuilder\n"
	}
	for path, content := range files {
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// writeRuntimeKernelRegistry lays down a minimal runtime registry under
// deploy/kernel/runtime so resolveKernel(runtime) resolves and enforces.
func writeRuntimeKernelRegistry(t *testing.T) {
	t.Helper()
	dir := runtimeKernelConfigDir
	if err := os.MkdirAll(filepath.Join(dir, "patches"), 0o755); err != nil {
		t.Fatal(err)
	}
	nativeDir := filepath.Join("internal", "appliance", "kernelbuilder")
	for _, buildDir := range []string{kernelBuilderDir, nativeDir} {
		if err := os.MkdirAll(buildDir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	files := map[string]string{
		filepath.Join(dir, "kernel.config"):         "CONFIG_IP_PNP_DHCP=y\nCONFIG_EXT4_FS=y\nCONFIG_BLK_DEV_INITRD=y\nCONFIG_DEVTMPFS_MOUNT=y\nCONFIG_QUOTA=y\nCONFIG_QFMT_V2=y\n",
		filepath.Join(dir, "kernel.require"):        "CONFIG_IP_PNP_DHCP\nCONFIG_EXT4_FS\nCONFIG_BLK_DEV_INITRD\nCONFIG_DEVTMPFS_MOUNT\n",
		filepath.Join(dir, "runtime.config"):        completeRuntimeConfig("CONFIG_VETH"),
		filepath.Join(dir, "runtime.require"):       "CONFIG_MODULES\nCONFIG_VETH\n",
		filepath.Join(kernelBuilderDir, "main.go"):  "package main\n",
		filepath.Join(nativeDir, "driver.go"):       "package kernelbuilder\n",
		filepath.Join(dir, "patches", "0001.patch"): "fixture patch\n",
		"go.mod": "module github.com/ze-software/ze\n",
	}
	// The cached-kernel key refuses a tree it cannot hash, so the fixture
	// carries every input it reads: the builder sources and one patch.
	for _, name := range kernelbuilder.BuildSources {
		files[filepath.Join(nativeDir, name)] = "package kernelbuilder\n"
	}
	for path, content := range files {
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// fakeRuntimeConfig is the resolved config a stub runtime build writes out.
//
// It is DERIVED from the two floors in kernelreq.go plus the manifest symbol,
// rather than typed out here. A copy went short the first time a floor gained a
// row, and the red then read as the new symbol being wrong instead of as this
// fixture being incomplete.
func fakeRuntimeConfig() string {
	return completeRuntimeConfig(append([]string{"CONFIG_VETH"}, universalKernelRequirements...)...)
}

func fakeRuntimeBuild(spec kernelBuildSpec) error {
	if err := os.MkdirAll(filepath.Join(spec.outDir, "lib", "modules", "7.1.1-ze"), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(spec.outDir, "vmlinuz"), []byte("runtime-vmlinuz"), 0o644); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(spec.outDir, "lib", "modules", "7.1.1-ze", "modules.dep"), []byte(""), 0o644); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(spec.outDir, "config"), []byte(fakeRuntimeConfig()), 0o644)
}

func TestRunDispatchesKernel(t *testing.T) {
	table := dispatchTable()
	if _, ok := table["kernel"]; !ok {
		t.Fatal("kernel not registered in dispatch table")
	}
}

func TestKernelResolvesCache(t *testing.T) {
	t.Chdir(t.TempDir())
	writeInstallerKernelRegistry(t)
	cacheDir := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", cacheDir)

	version := "7.1.1"
	arch := archAMD64
	cached := kernelCachePath(version, mustKernelCacheVariant(t, arch, defaultKernelProfile))
	if err := os.MkdirAll(filepath.Dir(cached), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cached, []byte("fake-kernel"), 0o644); err != nil {
		t.Fatal(err)
	}

	got, err := resolveKernel(".", version, arch, defaultKernelProfile, "", kernelTargetInstaller, "")
	if err != nil {
		t.Fatalf("resolveKernel: %v", err)
	}
	if got != cached {
		t.Errorf("resolveKernel = %q, want cached path %q", got, cached)
	}
}

func TestKernelCacheHitCopiesToToolsPath(t *testing.T) {
	t.Chdir(t.TempDir())
	writeInstallerKernelRegistry(t)
	cacheDir := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", cacheDir)

	version := "7.1.1"
	content := []byte("cached-hardware-kernel")
	cached := kernelCachePath(version, mustKernelCacheVariant(t, archAMD64, "hardware"))
	if err := os.MkdirAll(filepath.Dir(cached), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cached, content, 0o644); err != nil {
		t.Fatal(err)
	}

	if _, err := resolveKernel(".", version, archAMD64, "hardware", "", kernelTargetInstaller, ""); err != nil {
		t.Fatalf("resolveKernel: %v", err)
	}

	toolsPath := filepath.Join(kernelInstallerOutputDir, kernelFileName)
	got, err := os.ReadFile(toolsPath)
	if err != nil {
		t.Fatalf("tools path %s not written on cache hit: %v", toolsPath, err)
	}
	if !bytes.Equal(got, content) {
		t.Errorf("tools path content = %q, want %q", got, content)
	}
}

func TestKernelDownloadsAndCaches(t *testing.T) {
	t.Chdir(t.TempDir())
	writeInstallerKernelRegistry(t)
	cacheDir := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", cacheDir)

	content := []byte("test-kernel-image-content")
	sum := sha256.Sum256(content)
	checksumHex := hex.EncodeToString(sum[:])

	srv := kernelTestServer(t, content, checksumHex)
	setTestHTTP(t, srv.Client().Get)
	t.Setenv("ZE_APPLIANCE_KERNEL_URL", srv.URL)
	env.ResetCache()

	got, err := resolveKernel(".", "7.1.1", archAMD64, defaultKernelProfile, "", kernelTargetInstaller, "")
	if err != nil {
		t.Fatalf("resolveKernel: %v", err)
	}
	if !strings.Contains(got, cacheDir) {
		t.Errorf("expected path under cache dir, got %q", got)
	}
	data, err := os.ReadFile(got)
	if err != nil {
		t.Fatalf("read cached kernel: %v", err)
	}
	if !bytes.Equal(data, content) {
		t.Errorf("cached content mismatch")
	}
}

func TestKernelDownloadChecksumMismatch(t *testing.T) {
	t.Chdir(t.TempDir())
	writeInstallerKernelRegistry(t)
	cacheDir := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", cacheDir)

	content := []byte("test-kernel")
	wrongChecksum := strings.Repeat("ab", 32)

	srv := kernelTestServer(t, content, wrongChecksum)
	setTestHTTP(t, srv.Client().Get)
	t.Setenv("ZE_APPLIANCE_KERNEL_URL", srv.URL)

	setTestKernelBuild(t, func(kernelBuildSpec) error { return errors.New("no builder available") })

	_, err := resolveKernel(".", "7.1.1", archAMD64, defaultKernelProfile, "", kernelTargetInstaller, "")
	if err == nil {
		t.Fatal("expected error from checksum mismatch + failed build fallback")
	}
}

func TestKernelArchFlag(t *testing.T) {
	code := runKernel([]string{"--arch", "x86"})
	if code != exitError {
		t.Errorf("runKernel(--arch x86) = %d, want %d", code, exitError)
	}
}

func TestKernelProfileFlag(t *testing.T) {
	code := runKernel([]string{"--profile", "invalid"})
	if code != exitError {
		t.Errorf("runKernel(--profile invalid) = %d, want %d", code, exitError)
	}
}

func TestKernelBuilderFlag(t *testing.T) {
	code := runKernel([]string{"--builder", "invalid"})
	if code != exitError {
		t.Errorf("runKernel(--builder invalid) = %d, want %d", code, exitError)
	}
}

// VALIDATES: --jobs reaches the native driver through the real CLI and resolver
// for both targets and builders; changing only jobs reuses the built artifact.
// PREVENTS: an accepted concurrency limit that leaves the worker unbounded.
func TestKernelJobsReachNativeBuild(t *testing.T) {
	for _, target := range []string{kernelTargetInstaller, kernelTargetRuntime} {
		for _, builder := range []string{builderDocker, builderQEMU} {
			for _, jobs := range []string{"", "1", "4"} {
				t.Run(target+"/"+builder+"/jobs="+jobs, func(t *testing.T) {
					t.Chdir(t.TempDir())
					t.Setenv("XDG_CACHE_HOME", t.TempDir())
					t.Setenv("ZE_APPLIANCE_KERNEL_URL", "")
					env.ResetCache()
					if target == kernelTargetRuntime {
						writeRuntimeKernelRegistry(t)
					} else {
						writeInstallerKernelRegistry(t)
					}
					setTestKernelBuild(t, defaultKernelBuild)
					old := nativeKernelBuildFn
					t.Cleanup(func() { nativeKernelBuildFn = old })
					calls := 0
					nativeKernelBuildFn = func(_ context.Context, req kernelbuilder.Request) error {
						calls++
						if req.Jobs != jobs || req.Target != target || req.Builder != builder {
							t.Fatalf("native request = %+v, want jobs %q, target %s, builder %s", req, jobs, target, builder)
						}
						spec := kernelBuildSpec{outDir: req.OutputDir}
						if target == kernelTargetRuntime {
							return fakeRuntimeBuild(spec)
						}
						return fakeInstallerBuild("jobs-test-kernel")(spec)
					}
					args := []string{"--target", target, "--builder", builder, "--arch", runtime.GOARCH}
					first := append([]string(nil), args...)
					if jobs != "" {
						first = append(first, "--jobs", jobs)
					}
					if code := runKernel(first); code != exitOK {
						t.Fatalf("runKernel(%v) = %d", first, code)
					}
					if calls != 1 {
						t.Fatalf("cold build called native driver %d times, want 1", calls)
					}
					if code := runKernel(append(args, "--jobs", "2")); code != exitOK {
						t.Fatalf("cached runKernel = %d", code)
					}
					if calls != 1 {
						t.Fatalf("changing jobs rebuilt the cached kernel: %d calls", calls)
					}
				})
			}
		}
	}
}

// VALIDATES: explicitly nonpositive, malformed and overflowing job counts are
// refused by the CLI before any build, rather than reaching make's -j grammar.
func TestKernelJobsRejectInvalid(t *testing.T) {
	setTestKernelBuild(t, func(kernelBuildSpec) error {
		t.Fatal("invalid --jobs reached the builder")
		return nil
	})
	for _, jobs := range []string{"0", "-1", "", "nope", "1.5", "999999999999999999999999"} {
		t.Run(jobs, func(t *testing.T) {
			var code int
			output := captureStderr(t, func() {
				code = runKernel([]string{"--jobs", jobs})
			})
			if code != exitError || !strings.Contains(output, "jobs") {
				t.Fatalf("--jobs %q: exit %d, output %q; want a refusal naming jobs", jobs, code, output)
			}
		})
	}
}

func TestKernelTargetFlag(t *testing.T) {
	code := runKernel([]string{"--target", "bogus"})
	if code != exitError {
		t.Errorf("runKernel(--target bogus) = %d, want %d", code, exitError)
	}
}

func TestKernelVersionFlag(t *testing.T) {
	t.Chdir(t.TempDir())
	writeInstallerKernelRegistry(t)
	cacheDir := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", cacheDir)

	version := "7.0.5"
	cached := kernelCachePath(version, mustKernelCacheVariant(t, archAMD64, defaultKernelProfile))
	if err := os.MkdirAll(filepath.Dir(cached), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cached, []byte("kernel-7.0.5"), 0o644); err != nil {
		t.Fatal(err)
	}

	code := runKernel([]string{"--version", version, "--arch", archAMD64})
	if code != exitOK {
		t.Errorf("runKernel(--version 7.0.5) = %d, want %d", code, exitOK)
	}
}

func TestKernelCopiesToToolsPath(t *testing.T) {
	t.Chdir(t.TempDir())
	writeInstallerKernelRegistry(t)
	cacheDir := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", cacheDir)

	setTestHTTP(t, func(url string) (*http.Response, error) { return nil, errors.New("no network") })
	setTestKernelBuild(t, fakeInstallerBuild("built-kernel"))

	got, err := resolveKernel(".", "7.1.1", kernelbuilder.HostArch(), defaultKernelProfile, "", kernelTargetInstaller, "")
	if err != nil {
		t.Fatalf("resolveKernel: %v", err)
	}
	if _, err := os.Stat(got); err != nil {
		t.Errorf("cached kernel not at %q: %v", got, err)
	}
	toolsPath := filepath.Join(kernelInstallerOutputDir, kernelFileName)
	if _, err := os.Stat(toolsPath); err != nil {
		t.Errorf("tools path %q not written: %v", toolsPath, err)
	}
}

// TestKernelInvalidatesInstallerVariant pins the contract with
// installerKernelBuildMatches: every branch that replaces Image removes a
// stale arch/profile record before the ISO path can trust it.
func TestKernelInvalidatesInstallerVariant(t *testing.T) {
	const version = "7.1.1"
	for _, tc := range []struct {
		name     string
		populate func(t *testing.T)
	}{
		{name: "build", populate: func(*testing.T) {}},
		{name: "cache-hit", populate: func(t *testing.T) {
			cached := kernelCachePath(version, mustKernelCacheVariant(t, kernelbuilder.HostArch(), "hardware"))
			if err := os.MkdirAll(filepath.Dir(cached), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(cached, []byte("cached-hardware-kernel"), 0o644); err != nil {
				t.Fatal(err)
			}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Chdir(t.TempDir())
			writeInstallerKernelRegistry(t)
			t.Setenv("XDG_CACHE_HOME", t.TempDir())
			tc.populate(t)

			variantPath := filepath.Join(kernelInstallerOutputDir, ".variant")
			if err := os.MkdirAll(kernelInstallerOutputDir, 0o755); err != nil {
				t.Fatal(err)
			}
			// A record for a different profile. The resolve below asks for
			// hardware, so a survivor would misdescribe the replacement image.
			if err := os.WriteFile(variantPath, []byte(kernelbuilder.HostArch()+"-qemu-"+defaultKernelVersion+"-docker\n"), 0o644); err != nil {
				t.Fatal(err)
			}

			setTestHTTP(t, func(string) (*http.Response, error) { return nil, errors.New("no network") })
			setTestKernelBuild(t, fakeInstallerBuild("hardware-kernel"))

			if _, err := resolveKernel(".", version, kernelbuilder.HostArch(), "hardware", "", kernelTargetInstaller, ""); err != nil {
				t.Fatalf("resolveKernel: %v", err)
			}

			if _, err := os.Stat(variantPath); !os.IsNotExist(err) {
				t.Errorf("%s survived a kernel resolve (err=%v); ze appliance iso would ship this image as the qemu profile's", variantPath, err)
			}
			// The consumer must now refuse the image under the stale profile.
			if installerKernelBuildMatches(kernelbuilder.HostArch(), "qemu") {
				t.Error("installerKernelBuildMatches still claims the image is the qemu profile's")
			}
		})
	}
}

// TestKernelUndeletableVariantStopsResolve drives the guard's failing path.
// A variant record this process cannot delete must stop replacement rather than
// leave an ISO-visible lie beside new image bytes.
func TestKernelUndeletableVariantStopsResolve(t *testing.T) {
	t.Chdir(t.TempDir())
	writeInstallerKernelRegistry(t)
	t.Setenv("XDG_CACHE_HOME", t.TempDir())

	// A non-empty directory at the record path makes os.Remove fail for every
	// user, including root.
	variantPath := filepath.Join(kernelInstallerOutputDir, installerKernelVariantFile)
	if err := os.MkdirAll(variantPath, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(variantPath, "occupant"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	setTestHTTP(t, func(string) (*http.Response, error) { return nil, errors.New("no network") })
	setTestKernelBuild(t, fakeInstallerBuild("hardware-kernel"))

	_, err := resolveKernel(".", "7.1.1", archAMD64, "hardware", "", kernelTargetInstaller, "")
	if err == nil {
		t.Fatal("resolveKernel succeeded with an undeletable variant record")
	}
	// Pinned to the producer: any other error here would leave the test green
	// while the guard did nothing.
	if !strings.Contains(err.Error(), "remove stale build record") {
		t.Errorf("resolveKernel error = %v, want the record removal to be the cause", err)
	}
}

func TestKernelReadsArchFromAppliance(t *testing.T) {
	t.Chdir(t.TempDir())
	writeInstallerKernelRegistry(t)
	cacheDir := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", cacheDir)

	appDir := t.TempDir()
	oldBase := baseDir
	baseDir = appDir
	defer func() { baseDir = oldBase }()

	cfg := DefaultConfig("testapp")
	cfg.Image.Arch = archAMD64
	appPath := filepath.Join(appDir, "testapp")
	if err := os.MkdirAll(appPath, 0o755); err != nil {
		t.Fatal(err)
	}
	cfgData, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(appPath, "appliance.json"), cfgData, 0o644); err != nil {
		t.Fatal(err)
	}

	cached := kernelCachePath(defaultKernelVersion, mustKernelCacheVariant(t, archAMD64, defaultKernelProfile))
	if err := os.MkdirAll(filepath.Dir(cached), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cached, []byte("fake-amd64-kernel"), 0o644); err != nil {
		t.Fatal(err)
	}

	hostCached := kernelCachePath(defaultKernelVersion, mustKernelCacheVariant(t, runtime.GOARCH, defaultKernelProfile))
	if hostCached != cached {
		if err := os.MkdirAll(filepath.Dir(hostCached), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(hostCached, []byte("fake-host-kernel"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	old := os.Stdout
	r, w, _ := os.Pipe()
	os.Stdout = w

	code := runKernel([]string{"testapp"})

	w.Close() //nolint:errcheck // test pipe
	os.Stdout = old

	if code != exitOK {
		t.Fatalf("runKernel(testapp) = %d, want %d", code, exitOK)
	}

	buf := make([]byte, 4096)
	n, _ := r.Read(buf)
	output := string(buf[:n])

	// The cache variant embeds the target then the arch; amd64 (from the
	// appliance config) must win over the host arch.
	want := kernelTargetInstaller + "-" + archAMD64
	if !strings.Contains(output, want) {
		t.Fatalf("expected output to contain %q, got %q", want, output)
	}
}

func TestKernelReadsProfileFromAppliance(t *testing.T) {
	t.Chdir(t.TempDir())
	writeInstallerKernelRegistry(t)
	cacheDir := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", cacheDir)

	appDir := t.TempDir()
	oldBase := baseDir
	baseDir = appDir
	defer func() { baseDir = oldBase }()

	cfg := DefaultConfig("hwapp")
	cfg.Image.KernelProfile = "hardware"
	appPath := filepath.Join(appDir, "hwapp")
	if err := os.MkdirAll(appPath, 0o755); err != nil {
		t.Fatal(err)
	}
	cfgData, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(appPath, "appliance.json"), cfgData, 0o644); err != nil {
		t.Fatal(err)
	}

	cached := kernelCachePath(defaultKernelVersion, mustKernelCacheVariant(t, archAMD64, "hardware"))
	if err := os.MkdirAll(filepath.Dir(cached), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cached, []byte("fake-hardware-kernel"), 0o644); err != nil {
		t.Fatal(err)
	}

	old := os.Stdout
	r, w, _ := os.Pipe()
	os.Stdout = w

	code := runKernel([]string{"hwapp"})

	w.Close() //nolint:errcheck // test pipe
	os.Stdout = old

	if code != exitOK {
		t.Fatalf("runKernel(hwapp) = %d, want %d", code, exitOK)
	}

	buf := make([]byte, 4096)
	n, _ := r.Read(buf)
	output := string(buf[:n])

	if !strings.Contains(output, "profile=hardware") {
		t.Errorf("expected output to mention profile=hardware, got %q", output)
	}
	if !strings.Contains(output, "target=installer") {
		t.Errorf("expected output to mention target=installer, got %q", output)
	}
}

func TestKernelConfigHashInvalidatesCache(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	writeInstallerKernelRegistry(t)
	cacheDir := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", cacheDir)

	configDir := filepath.Join(dir, kernelInstallerConfigDir)
	if err := os.WriteFile(filepath.Join(configDir, "kernel.config"), []byte("CONFIG_IP_PNP_DHCP=y\nCONFIG_EXT4_FS=y\nCONFIG_BLK_DEV_INITRD=y\nCONFIG_DEVTMPFS_MOUNT=y\nCONFIG_QUOTA=y\nCONFIG_QFMT_V2=y\nCONFIG_IGC=y\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	variant1 := mustKernelCacheVariant(t, kernelbuilder.HostArch(), defaultKernelProfile)
	cached1 := kernelCachePath("7.1.1", variant1)
	if err := os.MkdirAll(filepath.Dir(cached1), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cached1, []byte("kernel-v1"), 0o644); err != nil {
		t.Fatal(err)
	}

	got, err := resolveKernel(dir, "7.1.1", kernelbuilder.HostArch(), defaultKernelProfile, "", kernelTargetInstaller, "")
	if err != nil {
		t.Fatalf("resolveKernel before config change: %v", err)
	}
	if got != cached1 {
		t.Fatalf("expected cache hit at %q, got %q", cached1, got)
	}

	if err := os.WriteFile(filepath.Join(configDir, "kernel.config"), []byte("CONFIG_IP_PNP_DHCP=y\nCONFIG_EXT4_FS=y\nCONFIG_BLK_DEV_INITRD=y\nCONFIG_DEVTMPFS_MOUNT=y\nCONFIG_QUOTA=y\nCONFIG_QFMT_V2=y\nCONFIG_IGC=y\nCONFIG_ICE=y\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	variant2 := mustKernelCacheVariant(t, kernelbuilder.HostArch(), defaultKernelProfile)
	if variant1 == variant2 {
		t.Fatal("config change did not change cache variant")
	}

	setTestHTTP(t, func(url string) (*http.Response, error) { return nil, errors.New("no network") })
	setTestKernelBuild(t, fakeInstallerBuild("kernel-v2"))

	got2, err := resolveKernel(dir, "7.1.1", kernelbuilder.HostArch(), defaultKernelProfile, "", kernelTargetInstaller, "")
	if err != nil {
		t.Fatalf("resolveKernel after config change: %v", err)
	}
	if got2 == cached1 {
		t.Error("config change did not invalidate kernel cache")
	}

	data, err := os.ReadFile(got2)
	if err != nil {
		t.Fatalf("read rebuilt kernel: %v", err)
	}
	if string(data) != "kernel-v2" {
		t.Errorf("rebuilt kernel content = %q, want kernel-v2", data)
	}
}

func TestKernelBuilderSourceInvalidatesCache(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	writeInstallerKernelRegistry(t)
	pkg := filepath.Join(dir, "internal", "appliance", "kernelbuilder")
	if err := os.MkdirAll(pkg, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module github.com/ze-software/ze\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, name := range append([]string{"driver.go"}, kernelbuilder.BuildSources...) {
		if err := os.WriteFile(filepath.Join(pkg, name), []byte("package kernelbuilder\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	source := filepath.Join(pkg, "worker.go")
	if err := os.WriteFile(source, []byte("package kernelbuilder\nconst revision = 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	variant1 := mustKernelCacheVariant(t, archAMD64, defaultKernelProfile)
	if err := os.WriteFile(source, []byte("package kernelbuilder\nconst revision = 2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	variant2 := mustKernelCacheVariant(t, archAMD64, defaultKernelProfile)
	if variant1 == variant2 {
		t.Fatal("a change to the worker the build runs did not change cache variant")
	}

	added := filepath.Join(dir, kernelBuilderDir, "common", "added.config")
	if err := os.MkdirAll(filepath.Dir(added), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(added, []byte("CONFIG_X=y\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	variant3 := mustKernelCacheVariant(t, archAMD64, defaultKernelProfile)
	if variant3 == variant2 {
		t.Fatal("a file added under deploy/kernel/builder did not change cache variant")
	}

	// A host-side file probes and words refusals: an edit there keeps the key.
	if err := os.WriteFile(filepath.Join(pkg, "driver.go"), []byte("package kernelbuilder\nconst message = 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if variant4 := mustKernelCacheVariant(t, archAMD64, defaultKernelProfile); variant4 != variant3 {
		t.Fatal("an edit to the host-side driver.go changed cache variant")
	}
}

func TestKernelEnvURL(t *testing.T) {
	t.Chdir(t.TempDir())
	writeInstallerKernelRegistry(t)
	cacheDir := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", cacheDir)

	content := []byte("custom-url-kernel")
	sum := sha256.Sum256(content)
	checksumHex := hex.EncodeToString(sum[:])

	var requestedURL string
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requestedURL = r.URL.Path
		switch {
		case strings.HasSuffix(r.URL.Path, "/Image"):
			w.Write(content) //nolint:errcheck // test fixture
		case strings.HasSuffix(r.URL.Path, "/Image.sha256"):
			fmt.Fprintf(w, "%s  Image\n", checksumHex) //nolint:errcheck // test fixture
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)

	setTestHTTP(t, srv.Client().Get)
	t.Setenv("ZE_APPLIANCE_KERNEL_URL", srv.URL+"/custom-base")
	env.ResetCache()

	_, err := resolveKernel(".", "7.1.1", archAMD64, defaultKernelProfile, "", kernelTargetInstaller, "")
	if err != nil {
		t.Fatalf("resolveKernel: %v", err)
	}
	if !strings.Contains(requestedURL, "/custom-base/") {
		t.Errorf("expected custom base URL in request, got %q", requestedURL)
	}
}

func TestTargetSelectsRegistryDir(t *testing.T) {
	// VALIDATES: --target runtime resolves deploy/kernel/runtime, default installer resolves deploy/kernel/installer.
	// PREVENTS: the runtime verified path silently building from the installer registry.
	installer, err := kernelTargetFor(kernelTargetInstaller)
	if err != nil {
		t.Fatal(err)
	}
	if installer.configDir != kernelInstallerConfigDir || installer.isTree {
		t.Errorf("installer target = %+v", installer)
	}
	rt, err := kernelTargetFor(kernelTargetRuntime)
	if err != nil {
		t.Fatal(err)
	}
	if rt.configDir != runtimeKernelConfigDir || !rt.isTree || rt.defaultProfile != runtimeKernelProfile {
		t.Errorf("runtime target = %+v", rt)
	}
	if _, err := kernelTargetFor("bogus"); err == nil {
		t.Error("kernelTargetFor(bogus) should error")
	}
}

func TestCacheVariantIncludesTarget(t *testing.T) {
	// VALIDATES: AC-6/R-6 expect installer and runtime artifacts to get distinct cache variants.
	// PREVENTS: a runtime tree overwriting an installer Image (or vice versa) in the cache.
	t.Chdir(filepath.Join("..", ".."))
	resolved := kernelProfileResolution{Name: "qemu"}
	installer := mustKernelCacheVariantFor(t, kernelTargetInstaller, resolved)
	rt := mustKernelCacheVariantFor(t, kernelTargetRuntime, resolved)
	if installer == rt {
		t.Fatalf("installer and runtime variants collide: %q", installer)
	}
	if !strings.HasPrefix(installer, kernelTargetInstaller+"-") {
		t.Errorf("installer variant = %q, want %s- prefix", installer, kernelTargetInstaller)
	}
	if !strings.HasPrefix(rt, kernelTargetRuntime+"-") {
		t.Errorf("runtime variant = %q, want %s- prefix", rt, kernelTargetRuntime)
	}
}

func TestRuntimeCacheVariantIncludesEveryPatchInput(t *testing.T) {
	t.Chdir(t.TempDir())
	for path, body := range map[string]string{
		"deploy/kernel/builder/main.go":                "package main\n",
		"internal/appliance/kernelbuilder/manifest.go": "package kernelbuilder\n",
		"internal/appliance/kernelbuilder/recipe.go":   "package kernelbuilder\n",
		"internal/appliance/kernelbuilder/worker.go":   "package kernelbuilder\n",
		"go.mod":                                  "module github.com/ze-software/ze\n",
		"deploy/kernel/runtime/runtime.config":    "CONFIG_NET=y\n",
		"deploy/kernel/runtime/patches/series":    "one.patch\n",
		"deploy/kernel/runtime/patches/one.patch": "first patch\n",
	} {
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	profile := kernelProfileResolution{
		Name:      runtimeKernelProfile,
		Fragments: []string{"deploy/kernel/runtime/runtime.config"},
	}
	base := mustKernelCacheVariantFor(t, kernelTargetRuntime, profile)

	if err := os.WriteFile("deploy/kernel/runtime/patches/one.patch", []byte("edited patch\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	edited := mustKernelCacheVariantFor(t, kernelTargetRuntime, profile)
	if edited == base {
		t.Fatal("editing a runtime patch did not invalidate the kernel cache variant")
	}

	if err := os.WriteFile("deploy/kernel/runtime/patches/two.patch", []byte("second patch\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	added := mustKernelCacheVariantFor(t, kernelTargetRuntime, profile)
	if added == edited {
		t.Fatal("adding a runtime patch did not invalidate the kernel cache variant")
	}
	if err := os.Remove("deploy/kernel/runtime/patches/two.patch"); err != nil {
		t.Fatal(err)
	}
	removed := mustKernelCacheVariantFor(t, kernelTargetRuntime, profile)
	if removed == added {
		t.Fatal("removing a runtime patch did not invalidate the kernel cache variant")
	}
}

func TestVersionValidatedAtEmbed(t *testing.T) {
	// VALIDATES: AC-16 expects the embedded kernel.version to be format-validated in the command path.
	// PREVENTS: a malformed or pre-7 kernel.version reaching a download or build.
	if err := validateKernelVersionString(defaultKernelVersion); err != nil {
		t.Fatalf("embedded kernel.version %q is invalid: %v", defaultKernelVersion, err)
	}
	// Empty middle components remain accepted for compatibility with published
	// kernel version strings handled by the native builder.
	for _, bad := range []string{"", "7.x", "6.12.9", ".1.1", "abc"} {
		if err := validateKernelVersionString(bad); err == nil {
			t.Errorf("validateKernelVersionString(%q) = nil, want error", bad)
		}
	}
	// The command path rejects a malformed --version before any build.
	if code := runKernel([]string{"--version", "6.0.0"}); code != exitError {
		t.Errorf("runKernel(--version 6.0.0) = %d, want %d", code, exitError)
	}
}

func TestDefaultKernelBuildDockerRequest(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	writeInstallerKernelRegistry(t)

	var got kernelbuilder.Request
	old := nativeKernelBuildFn
	nativeKernelBuildFn = func(_ context.Context, req kernelbuilder.Request) error {
		got = req
		return nil
	}
	t.Cleanup(func() { nativeKernelBuildFn = old })

	err := defaultKernelBuild(kernelBuildSpec{
		root:    ".",
		version: "7.1.1", arch: archAMD64, profile: defaultKernelProfile, builder: builderDocker,
		target: kernelTargetInstaller, srcDir: kernelInstallerConfigDir, outDir: kernelInstallerOutputDir,
	})
	if err != nil {
		t.Fatalf("defaultKernelBuild: %v", err)
	}
	if got.Version != "7.1.1" || got.Arch != archAMD64 || got.Profile != defaultKernelProfile ||
		got.Builder != builderDocker || got.Target != kernelTargetInstaller || got.Modules != "" {
		t.Fatalf("native docker request = %+v", got)
	}
	wantFragments := []string{
		filepath.Join(kernelInstallerConfigDir, "kernel.config"),
		filepath.Join(kernelInstallerConfigDir, "qemu.config"),
	}
	if strings.Join(got.Fragments, "|") != strings.Join(wantFragments, "|") {
		t.Fatalf("native docker fragments = %v, want %v", got.Fragments, wantFragments)
	}
}

// TestDefaultKernelBuildNamesZesLimit proves `ze appliance kernel` hands the
// build its limit as Ze's own (kernelbuilder.WithBuildLimit), so a build that
// runs out of it names the limit rather than blaming its caller. The fake
// build waits for its context and answers the context's cause.
//
// VALIDATES: round-8 ISSUE 2.
// PREVENTS: a 2-hour build reported as running out of "the time its caller
// gave it", with no limit named.
func TestDefaultKernelBuildNamesZesLimit(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	writeInstallerKernelRegistry(t)

	limit := kernelBuildTimeout
	kernelBuildTimeout = 200 * time.Millisecond
	t.Cleanup(func() { kernelBuildTimeout = limit })
	old := nativeKernelBuildFn
	nativeKernelBuildFn = func(ctx context.Context, _ kernelbuilder.Request) error {
		<-ctx.Done()
		return context.Cause(ctx)
	}
	t.Cleanup(func() { nativeKernelBuildFn = old })

	err := defaultKernelBuild(kernelBuildSpec{
		root:    ".",
		version: "7.1.1", arch: archAMD64, profile: defaultKernelProfile, builder: builderDocker,
		target: kernelTargetInstaller, srcDir: kernelInstallerConfigDir, outDir: kernelInstallerOutputDir,
	})
	if err == nil || err.Error() != "the 200ms limit Ze gives one kernel build" {
		t.Fatalf("defaultKernelBuild past its limit = %v, want the limit named as Ze's", err)
	}
}

func TestDefaultKernelBuildQEMURuntimeRequest(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	writeRuntimeKernelRegistry(t)

	var got kernelbuilder.Request
	old := nativeKernelBuildFn
	nativeKernelBuildFn = func(_ context.Context, req kernelbuilder.Request) error {
		got = req
		return nil
	}
	t.Cleanup(func() { nativeKernelBuildFn = old })

	err := defaultKernelBuild(kernelBuildSpec{
		root:    ".",
		version: "7.1.1", arch: archAMD64, profile: runtimeKernelProfile, builder: builderQEMU,
		target: kernelTargetRuntime, srcDir: runtimeKernelConfigDir, outDir: runtimeKernelOutputDir,
		patches: runtimeKernelPatchesDir,
	})
	if err != nil {
		t.Fatalf("defaultKernelBuild runtime: %v", err)
	}
	if got.Builder != builderQEMU || got.Target != kernelTargetRuntime || got.Modules != "" ||
		got.SourceDir != runtimeKernelConfigDir || got.OutputDir != runtimeKernelOutputDir ||
		got.PatchesDir != runtimeKernelPatchesDir {
		t.Fatalf("native QEMU request = %+v", got)
	}
}

func TestRuntimeKernelBuildsTree(t *testing.T) {
	// VALIDATES: AC-6 expects --target runtime to enforce the runtime floor and cache the
	// vmlinuz tree under a target=runtime cache dir, distinct from the installer Image cache.
	dir := t.TempDir()
	t.Chdir(dir)
	writeRuntimeKernelRegistry(t)
	cacheDir := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", cacheDir)

	setTestKernelBuild(t, fakeRuntimeBuild)

	got, err := resolveKernel(dir, "7.1.1", runtime.GOARCH, runtimeKernelProfile, "", kernelTargetRuntime, "")
	if err != nil {
		t.Fatalf("resolveKernel runtime: %v", err)
	}
	info, err := os.Stat(got)
	if err != nil || !info.IsDir() {
		t.Fatalf("runtime artifact %q is not a directory: %v", got, err)
	}
	if _, err := os.Stat(filepath.Join(got, "vmlinuz")); err != nil {
		t.Errorf("cached runtime tree missing vmlinuz: %v", err)
	}
	if _, err := os.Stat(filepath.Join(got, "lib", "modules")); err != nil {
		t.Errorf("cached runtime tree missing lib/modules: %v", err)
	}
	if !strings.Contains(got, runtimeKernelCacheDir) {
		t.Errorf("runtime cache path %q not under %s", got, runtimeKernelCacheDir)
	}
}

func TestRuntimeTargetIgnoresApplianceProfile(t *testing.T) {
	// VALIDATES: ze appliance kernel --target runtime <name> must NOT inherit the
	// appliance's installer KernelProfile (which defaults to "qemu"); the runtime
	// kernel is a single global "runtime" profile. Without the target gate this
	// resolves deploy/kernel/runtime/qemu.config (absent) and fails confusingly.
	t.Chdir(t.TempDir())
	writeRuntimeKernelRegistry(t)
	t.Setenv("XDG_CACHE_HOME", t.TempDir())

	appDir := t.TempDir()
	oldBase := baseDir
	baseDir = appDir
	defer func() { baseDir = oldBase }()

	cfg := DefaultConfig("rtapp") // DefaultConfig sets KernelProfile = "qemu"
	cfg.Image.Arch = runtime.GOARCH
	appPath := filepath.Join(appDir, "rtapp")
	if err := os.MkdirAll(appPath, 0o755); err != nil {
		t.Fatal(err)
	}
	cfgData, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(appPath, "appliance.json"), cfgData, 0o644); err != nil {
		t.Fatal(err)
	}

	setTestKernelBuild(t, fakeRuntimeBuild)

	old := os.Stdout
	r, w, _ := os.Pipe()
	os.Stdout = w
	code := runKernel([]string{"--target", "runtime", "rtapp"})
	w.Close() //nolint:errcheck // test pipe
	os.Stdout = old

	if code != exitOK {
		t.Fatalf("runKernel(--target runtime rtapp) = %d, want %d (runtime must ignore the appliance qemu profile)", code, exitOK)
	}
	buf := make([]byte, 4096)
	n, _ := r.Read(buf)
	output := string(buf[:n])
	if !strings.Contains(output, "profile=runtime") {
		t.Errorf("expected profile=runtime, got %q", output)
	}
	if !strings.Contains(output, "target=runtime") {
		t.Errorf("expected target=runtime, got %q", output)
	}
}

func TestRuntimeKernelFloorRejectsMissing(t *testing.T) {
	// VALIDATES: AC-8 expects a runtime build missing a floor symbol to fail enforcement.
	dir := t.TempDir()
	t.Chdir(dir)
	writeRuntimeKernelRegistry(t)
	t.Setenv("XDG_CACHE_HOME", t.TempDir())

	setTestKernelBuild(t, func(spec kernelBuildSpec) error {
		if err := os.MkdirAll(filepath.Join(spec.outDir, "lib", "modules"), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(spec.outDir, "vmlinuz"), []byte("x"), 0o644); err != nil {
			return err
		}
		// Omit only CONFIG_PPPOE so other floor requirements cannot mask its refusal.
		cfg := strings.ReplaceAll(fakeRuntimeConfig(), "CONFIG_PPPOE=y\n", "")
		return os.WriteFile(filepath.Join(spec.outDir, "config"), []byte(cfg), 0o644)
	})

	_, err := resolveKernel(dir, "7.1.1", runtime.GOARCH, runtimeKernelProfile, "", kernelTargetRuntime, "")
	if err == nil || !strings.Contains(err.Error(), "CONFIG_PPPOE") {
		t.Fatalf("runtime floor error = %v, want CONFIG_PPPOE", err)
	}
}

// VALIDATES: AC-9 and AC-19 of spec-appliance-ships-ze-kernel. The kernel Ze
// ships (kernel.version) is an exact release with a tracked tarball digest, so
// the worker builds the reviewed source and refuses any other.
// PREVENTS: a kernel.version bump that forgets the digest, which the worker
// would only refuse after the builder image is built.
func TestKernelVersionHasDigestPin(t *testing.T) {
	// kernel.org names an initial release major.minor (linux-7.3.tar.xz, there
	// is no 7.3.0 or 7.3.1 before the first stable) and a stable release
	// major.minor.patch, so an exact release has two or three components, each
	// a non-empty run of digits.
	components := strings.Split(defaultKernelVersion, ".")
	if len(components) < 2 || len(components) > 3 {
		t.Errorf("kernel.version %q is not an exact major.minor or major.minor.patch release", defaultKernelVersion)
	}
	for _, component := range components {
		if component == "" || strings.Trim(component, "0123456789") != "" {
			t.Errorf("kernel.version %q has component %q, which is not a run of digits", defaultKernelVersion, component)
		}
	}
	digest, tracked := kernelbuilder.SourceDigest(defaultKernelVersion)
	if !tracked {
		t.Fatalf("kernel.version %s has no tracked SHA-256 in kernelbuilder", defaultKernelVersion)
	}
	if decoded, err := hex.DecodeString(digest); err != nil || len(decoded) != sha256.Size {
		t.Errorf("tracked digest %q for %s is not a SHA-256", digest, defaultKernelVersion)
	}
}

// VALIDATES: AC-23 (spec-ze-loads-kernel-modules-on-vendor-kernels).
// validateRuntimeKernelTree accepts a runtime kernel tree whose lib/modules
// release directory ends with kernelrelease.Suffix ("-ze"), and refuses a tree
// with no release directory, a bare release, or a LOCALVERSION_AUTO suffix
// after "-ze".
// PREVENTS: a runtime kernel built without the "-ze" release suffix being
// published and mistaken by Ze for a vendor kernel.
func TestValidateRuntimeKernelTreeRequiresZeSuffix(t *testing.T) {
	td, err := kernelTargetFor(kernelTargetRuntime)
	if err != nil {
		t.Fatal(err)
	}
	manifest := filepath.Join(t.TempDir(), "runtime.require")
	if err := os.WriteFile(manifest, []byte("CONFIG_VETH\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	resolved := kernelProfileResolution{Name: runtimeKernelProfile, Manifests: []string{manifest}}

	makeTree := func(t *testing.T, releases ...string) string {
		t.Helper()
		staging := t.TempDir()
		if err := os.WriteFile(filepath.Join(staging, td.artifact), []byte("vmlinuz"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(staging, "config"), []byte(fakeRuntimeConfig()), 0o644); err != nil {
			t.Fatal(err)
		}
		modulesDir := filepath.Join(staging, "lib", "modules")
		if err := os.MkdirAll(modulesDir, 0o755); err != nil {
			t.Fatal(err)
		}
		for _, rel := range releases {
			if err := os.MkdirAll(filepath.Join(modulesDir, rel), 0o755); err != nil {
				t.Fatal(err)
			}
		}
		return staging
	}

	t.Run("accepts -ze release", func(t *testing.T) {
		staging := makeTree(t, "7.3.0"+kernelrelease.Suffix)
		if err := validateRuntimeKernelTree(staging, td, resolved); err != nil {
			t.Fatalf("validateRuntimeKernelTree refused valid -ze release: %v", err)
		}
	})

	for _, tc := range []struct {
		name     string
		releases []string
		want     string
	}{
		{name: "no release directory", releases: nil, want: "holds no release directory"},
		{name: "bare upstream release", releases: []string{"7.3.0"}, want: `"7.3.0"`},
		{name: "localversion-auto git suffix", releases: []string{"7.3.0-ze-g1234567"}, want: `"7.3.0-ze-g1234567"`},
		{name: "one valid and one invalid release", releases: []string{"7.3.0-ze", "7.3.0-generic"}, want: `"7.3.0-generic"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			staging := makeTree(t, tc.releases...)
			err := validateRuntimeKernelTree(staging, td, resolved)
			if err == nil {
				t.Fatalf("validateRuntimeKernelTree accepted %v, want refusal", tc.releases)
			}
			for _, want := range []string{tc.want, kernelrelease.Suffix, "deploy/kernel/runtime/runtime.config"} {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("refusal %q does not name %q", err.Error(), want)
				}
			}
		})
	}
}

// VALIDATES: spec-onie-1-model-in-appliance-config AC-13 -- kernel builds the
// installer profile the model file states now, unless the operator states one.
// PREVENTS: a profile corrected in the model file that never reaches an
// appliance, and qemu taken for a box that needs another kernel.
func TestKernelCommandUsesTheModelProfile(t *testing.T) {
	enterModelBuildTree(t)
	model := func(profile string) {
		writeModelFile(t, "basalt-9", modelBody(archAMD64, `"kernel-profile": "`+profile+`"`))
	}
	for _, profile := range []string{"qemu", "hardware", modelTestProfile} {
		cacheInstallerKernel(t, profile)
	}
	model("hardware")
	if code, _, stderr := runAppliance(t, "init", "--model", "basalt-9", "lab"); code != exitOK {
		t.Fatalf("init = %d\n%s", code, stderr)
	}
	path := ConfigPath(baseDir, "lab")
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	requireProfile := func(profile string, args ...string) {
		t.Helper()
		code, stdout, stderr := runAppliance(t, append([]string{"kernel"}, args...)...)
		if code != exitOK || !strings.Contains(stdout, "profile="+profile+",") {
			t.Errorf("kernel %q = %d, want profile %s\n%s%s", args, code, profile, stdout, stderr)
		}
	}

	requireProfile("hardware", "lab")
	model(modelTestProfile)
	requireProfile(modelTestProfile, "lab")
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, after) {
		t.Errorf("kernel changed the appliance config:\n%s", after)
	}
	requireProfile("qemu", "--profile", "qemu", "lab")
	writeConfigJSON(t, path, map[string]any{"model": "basalt-9", "kernel-profile": "hardware"})
	requireProfile("hardware", "lab")

	_, _, help := runAppliance(t, "kernel", "--help")
	if !strings.Contains(help, "else from its hardware model") {
		t.Errorf("kernel --help does not name the model among the defaults of --profile:\n%s", help)
	}
}

// VALIDATES: spec-onie-1-model-in-appliance-config AC-13 at kernel -- a kernel
// this host cannot build for an appliance is refused with the command that
// builds it elsewhere, for the arch and profile of the appliance.
// PREVENTS: a long build of a kernel for this host, which the appliance cannot
// use, and a command that names an appliance the other host does not hold.
func TestKernelOfAnApplianceNeverAdvisesTheHostArch(t *testing.T) {
	host := kernelbuilder.HostArch()
	foreign := archARM64
	if host == archARM64 {
		foreign = archAMD64
	}
	enterModelBuildTree(t)
	writeModelFile(t, "basalt-9", modelBody(foreign, `"kernel-profile": "`+modelTestProfile+`"`))
	path := ConfigPath(baseDir, "lab")
	cannot := "error: kernel for " + foreign + " cannot be built here: the host is " + host +
		", and Ze builds every kernel on a host of its own arch, with no CPU emulation; "
	elsewhere := func(options string) string {
		return cannot + path + ` sets image.arch to "` + foreign + `". Run this on an ` + foreign +
			" host, from the top of its Ze source tree, then copy the kernel file it reports to this host for `iso --kernel`:\n" +
			"./bin/ze-host appliance kernel --arch " + foreign + options + "\n"
	}
	// The operator typed the arch, so this host's own is a move for them.
	typed := cannot + "build it on an " + foreign + " host, or build this host's kernel:\n./bin/ze-host appliance kernel --arch " + host + "\n"

	for _, tt := range []struct {
		name    string
		model   any
		profile string
		args    []string
		want    string
	}{
		{"model", "basalt-9", "", []string{"lab"}, elsewhere(" --profile " + modelTestProfile)},
		{"no model", nil, "hardware", []string{"lab"}, elsewhere(" --profile hardware")},
		{"version", nil, "", []string{"--version", "7.1.1", "lab"}, elsewhere(" --profile qemu --version 7.1.1")},
		{"typed arch", "basalt-9", "", []string{"--arch", foreign, "lab"}, typed},
		{"no name", nil, "", []string{"--arch", foreign}, typed},
	} {
		t.Run(tt.name, func(t *testing.T) {
			writeConfigJSON(t, path, map[string]any{"model": tt.model, "arch": foreign, "kernel-profile": tt.profile})
			code, _, stderr := runAppliance(t, append([]string{"kernel"}, tt.args...)...)
			if code != exitError || stderr != tt.want {
				t.Errorf("kernel %q = %d and prints\n%s\nwant\n%s", tt.args, code, stderr, tt.want)
			}
		})
	}
}
