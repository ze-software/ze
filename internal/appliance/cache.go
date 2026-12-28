// Design: docs/architecture/appliance/build-artifacts.md -- XDG cache resolution and artifact download

package appliance

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"go/parser"
	"go/token"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/appliance/kernelbuilder"
	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/network"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	cacheSubdir           = "ze"
	kernelCacheDir        = "installer-kernel"
	runtimeKernelCacheDir = "runtime-kernel"
	vppBundleCacheDir     = "vpp-bundle"
	initrdCacheDir        = "installer-initrd"
	kernelFileName        = "Image"
	initrdFileName        = "initrd.img.gz"
	checksumSuffix        = ".sha256"
	downloadTimeout       = 10 * time.Minute
	cacheDirPerm          = 0o755
	checksumHexLen        = 64
	minArtifactBytes      = 1
	evictKeepDefault      = 2
	initrdFaultKey        = "ze.initrd.fault"
	initrdListTimeout     = 2 * time.Minute
	initrdListOutputMax   = 32 << 20
)

var _ = env.MustRegister(env.EnvEntry{
	Key:         initrdFaultKey,
	Type:        envTypeString,
	Description: "Set to 1 to include the ze_installer_fault build tag (fault-injection evidence builds only)",
})

var httpGetFn = defaultHTTPGet

// Explicit eviction tunables (overridable in tests). The grace window retains
// recent entries but does not establish whether older entries are in use.
var (
	evictGrace = 10 * time.Minute
	evictNow   = time.Now
)

// defaultHTTPGet keeps the download deadline active while the body is read.
// The caller MUST close the response body to release its request context.
func defaultHTTPGet(url string) (*http.Response, error) {
	ctx, cancel := context.WithTimeout(context.Background(), downloadTimeout)
	// The successful response transfers cancellation to downloadBody.Close.
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, http.NoBody) //nolint:gosec // URL validated by caller
	if err != nil {
		cancel()
		return nil, err
	}
	tr := network.CloneDefaultHTTPTransport()
	client := &http.Client{Transport: tr}
	response, err := client.Do(req) //nolint:bodyclose // caller closes
	if err != nil {
		tr.CloseIdleConnections()
		cancel()
		return nil, err
	}
	response.Body = &downloadBody{ReadCloser: response.Body, cancel: cancel, closeIdle: tr.CloseIdleConnections}
	return response, nil
}

// downloadBody owns a successful download's deadline. Its caller MUST call
// Close after reading; only defaultHTTPGet constructs it with a live body.
type downloadBody struct {
	io.ReadCloser
	cancel    context.CancelFunc
	closeIdle func()
}

func (body *downloadBody) Close() error {
	defer body.cancel()
	if body.closeIdle != nil {
		defer body.closeIdle()
	}
	return body.ReadCloser.Close()
}

func resolveCacheDir() string {
	cacheHome := os.Getenv("XDG_CACHE_HOME")
	if cacheHome != "" {
		return filepath.Join(cacheHome, cacheSubdir)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return filepath.Join(".", ".cache", cacheSubdir)
	}
	return filepath.Join(home, ".cache", cacheSubdir)
}

// KernelCacheNamespaces returns the cache directories that hold built kernels.
// A cold kernel build takes about thirty minutes, and each arch is built on its
// own host, so automatic cleanup and disk-full recovery must preserve them.
// Builds preserve older entries. The explicit --evict-cache action is separate.
// cleanTargets in internal/le/scratch skips any clean or trim target that lies
// within one of them or holds one, so the clean and the trim read this list.
func KernelCacheNamespaces() []string {
	root := resolveCacheDir()
	return []string{
		filepath.Join(root, kernelCacheDir),
		filepath.Join(root, runtimeKernelCacheDir),
		filepath.Join(root, vppBundleCacheDir),
	}
}

func kernelCachePath(version, variant string) string {
	var tb textbuf.Buffer
	return filepath.Join(resolveCacheDir(), kernelCacheDir, tb.Str(version).Byte('-').Str(variant).String(), kernelFileName)
}

// kernelTreeCachePath returns the runtime kernel's cache DIRECTORY. The runtime
// artifact is a tree (vmlinuz + lib/modules + DTBs + overlays), so unlike the
// single-file installer cache the path is the directory itself.
func kernelTreeCachePath(version, variant string) string {
	var tb textbuf.Buffer
	return filepath.Join(resolveCacheDir(), runtimeKernelCacheDir, tb.Str(version).Byte('-').Str(variant).String())
}

// kernelBuilderSources lists the files that decide a built kernel's bytes, and
// only those: every file under deploy/kernel/builder (the container definition,
// the worker's main and the shared config fragments), the kernelbuilder files
// named by kernelbuilder.BuildSources (the worker and what the host hands it),
// and every non-test Go file of each Ze package those Go files import, followed
// transitively. The config fragments, manifests and patches a profile resolves
// are hashed beside it (kernelCacheVariantFor), and the version is in the path.
//
// The host-side kernelbuilder files, which probe, measure and word refusals,
// are left out, so an edit there keeps every cached kernel: a cold rebuild is
// thirty minutes per arch. A change to what the build produces belongs in a
// BuildSources file, and TestKernelCacheKeyCoversEveryBuildInput refuses a
// BuildSources file that reaches a declaration outside them.
func kernelBuilderSources(root string) (paths []string, ok bool) {
	err := filepath.WalkDir(filepath.Join(root, kernelBuilderDir), func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if !entry.IsDir() && !strings.HasSuffix(path, "_test.go") {
			paths = append(paths, path)
		}
		return nil
	})
	if err != nil {
		return nil, false
	}
	builderPkg := filepath.Join(root, "internal", "appliance", "kernelbuilder")
	for _, name := range kernelbuilder.BuildSources {
		paths = append(paths, filepath.Join(builderPkg, name))
	}
	imported, ok := zeImportClosure(root, paths, builderPkg)
	if !ok {
		return nil, false
	}
	paths = append(paths, imported...)
	slices.Sort(paths)
	return slices.Compact(paths), len(paths) > 0
}

// zeImportClosure answers every non-test Go file of each Ze package the Go
// files in seeds import, transitively. skipPkg is the kernelbuilder package,
// whose build files are named by BuildSources rather than taken whole.
func zeImportClosure(root string, seeds []string, skipPkg string) ([]string, bool) {
	module, ok := zeModulePath(root)
	if !ok {
		return nil, false
	}
	var files []string
	seen := map[string]bool{kernelSourcePath(root, skipPkg): true}
	queue := slices.Clone(seeds)
	fset := token.NewFileSet()
	for len(queue) > 0 {
		path := kernelSourcePath(root, queue[0])
		queue = queue[1:]
		if !strings.HasSuffix(path, ".go") {
			continue
		}
		file, err := parser.ParseFile(fset, path, nil, parser.ImportsOnly)
		if err != nil {
			return nil, false
		}
		for _, spec := range file.Imports {
			importPath := strings.Trim(spec.Path.Value, `"`)
			rel, inModule := strings.CutPrefix(importPath, module+"/")
			dir := filepath.Join(root, filepath.FromSlash(rel))
			if !inModule || seen[dir] {
				continue
			}
			seen[dir] = true
			entries, err := os.ReadDir(dir)
			if err != nil {
				return nil, false
			}
			for _, entry := range entries {
				name := entry.Name()
				if entry.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
					continue
				}
				files = append(files, filepath.Join(dir, name))
				queue = append(queue, filepath.Join(dir, name))
			}
		}
	}
	return files, true
}

// zeModulePath answers the module path go.mod declares.
func zeModulePath(root string) (string, bool) {
	data, err := os.ReadFile(filepath.Join(root, "go.mod")) //nolint:gosec // G304: root is the Ze checkout the cache key hashes, never external input.
	if err != nil {
		return "", false
	}
	for line := range strings.SplitSeq(string(data), "\n") {
		if module, found := strings.CutPrefix(strings.TrimSpace(line), "module "); found {
			return strings.TrimSpace(module), true
		}
	}
	return "", false
}

func cacheFileHashPaths(root string, paths []string) (string, bool) {
	absolute, err := filepath.Abs(root)
	if err != nil {
		return "", false
	}
	h := sha256.New()
	for _, path := range paths {
		full := kernelSourcePath(absolute, path)
		label, err := kernelRelativePath(absolute, full)
		if err != nil {
			return "", false
		}
		data, err := os.ReadFile(full) //nolint:gosec // paths come from validated kernel profile registry
		if err != nil {
			return "", false
		}
		h.Write([]byte(filepath.ToSlash(label)))
		h.Write([]byte{0})
		h.Write(data)
		h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil))[:8], true
}

// kernelCacheVariant answers the installer kernel's cache variant for a build
// that names no backend.
func kernelCacheVariant(root, arch, profile string) (string, error) {
	resolved, err := resolveKernelProfile(root, kernelInstallerConfigDir, profile)
	if err != nil {
		return "", err
	}
	return kernelCacheVariantFor(root, kernelTargetInstaller, arch, "", resolved)
}

// kernelPatchSources lists every file under the target's patch directory.
// Patch names are part of cacheFileHashPaths, so adding, removing, renaming, or
// editing a patch invalidates a runtime kernel built from the old tree.
func kernelPatchSources(root, target string) (paths []string, ok bool) {
	description, err := kernelTargetFor(target)
	if err != nil {
		return nil, false
	}
	if description.patchesDir == "" {
		return nil, true
	}
	err = filepath.WalkDir(filepath.Join(root, description.patchesDir), func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if !entry.IsDir() {
			paths = append(paths, path)
		}
		return nil
	})
	if err != nil || len(paths) == 0 {
		return nil, false
	}
	slices.Sort(paths)
	return paths, true
}

// kernelCacheVariantFor keys the cache by target, so the installer Image and
// the runtime tree never collide; by arch, profile and backend; by a hash of
// the config fragments, manifests and patches the profile resolves; and by a
// hash of the builder sources (kernelBuilderSources). builder is the --builder
// value, empty for the backend a build here would choose: the Docker and QEMU
// backends compile with different gcc releases, so each backend's kernel has an
// entry of its own and an explicit --builder is served only its backend's. A
// runtime resolution with no backend requested also accepts the other
// backend's entry of the same two hashes (runtimeKernelBackends) rather than
// build those inputs a second time. The version is in the path.
//
// The hardware-kms firmware is covered through the builder hash: its pins
// (kernelbuilder hardwareKMSFirmware) sit in worker.go, a BuildSources file,
// and a blob that differs from its pin is never compiled in.
//
// What the key does not cover: the base images and packages each backend
// installs (FROM golang and debian images, apt and apk packages, the Alpine
// ISO), which float upstream under one Dockerfile or one Alpine release
// (plan/journal/stale-artifact-reused.md). A key that cannot be computed is an
// error, never a shorter key every input shares.
func kernelCacheVariantFor(root, target, arch, builder string, profile kernelProfileResolution) (string, error) {
	configInputs := append([]string{}, profile.Fragments...)
	configInputs = append(configInputs, profile.Manifests...)
	patches, patchesOK := kernelPatchSources(root, target)
	if !patchesOK {
		return "", fmt.Errorf("cannot key the %s kernel cache: the patch directory for target %s cannot be read, or holds no patch; restore the missing or unreadable inputs under selected source root %s", target, target, root)
	}
	configInputs = append(configInputs, patches...)
	configHash, err := cacheFileHash(root, configInputs)
	if err != nil {
		return "", fmt.Errorf("cannot key the %s kernel cache from its config: %w; restore the missing or unreadable inputs under selected source root %s", target, err, root)
	}
	sources, found := kernelBuilderSources(root)
	if !found {
		return "", fmt.Errorf("cannot key the %s kernel cache: the builder sources under %s and %s cannot be listed; restore the missing or unreadable inputs under selected source root %s", target, filepath.Join(root, kernelBuilderDir), filepath.Join(root, "internal", "appliance", "kernelbuilder"), root)
	}
	builderHash, err := cacheFileHash(root, sources)
	if err != nil {
		return "", fmt.Errorf("cannot key the %s kernel cache from its builder: %w; restore the missing or unreadable inputs under selected source root %s", target, err, root)
	}
	var tb textbuf.Buffer
	return tb.Str(target).Byte('-').Str(arch).Byte('-').Str(profile.Name).
		Byte('-').Str(kernelbuilder.PreferredBackend(builder)).
		Byte('-').Str(configHash).Byte('-').Str(builderHash).String(), nil
}

// cacheFileHash is cacheFileHashPaths, naming the input it could not read.
func cacheFileHash(root string, paths []string) (string, error) {
	for _, path := range paths {
		if _, err := os.Stat(kernelSourcePath(root, path)); err != nil {
			return "", err
		}
	}
	hash, ok := cacheFileHashPaths(root, paths)
	if !ok {
		return "", fmt.Errorf("a kernel cache input in %v could not be read under selected source root %s", paths, root)
	}
	return hash, nil
}

type initrdListedPackage struct {
	Dir        string   `json:"Dir"`
	GoFiles    []string `json:"GoFiles"`
	EmbedFiles []string `json:"EmbedFiles"`
	Module     *struct {
		Main bool `json:"Main"`
	} `json:"Module"`
}

// initrdSourceFiles asks `go list -deps -json` for every package of this
// module that `./cmd/ze-installer` compiles under the initrd's target
// (GOOS=linux, GOARCH=arch, CGO_ENABLED=0) and build tags (`ze_installer`, plus
// `ze_installer_fault` when ZE_INITRD_FAULT=1, matching defaultInitrdMakeBuild).
// It returns the sorted, deduplicated full paths of every Go and embedded file
// those packages list. ok is false when go.mod is absent, `go` cannot run or
// fails, the output exceeds initrdListOutputMax, or no files are listed, so the
// caller falls back to a source-independent variant.
func initrdSourceFiles(arch string) ([]string, bool) {
	if _, err := os.Stat("go.mod"); err != nil {
		return nil, false
	}
	root, err := filepath.Abs(".")
	if err != nil {
		return nil, false
	}
	if resolved, err := filepath.EvalSymlinks(root); err == nil {
		root = resolved
	}

	tags := "ze_installer"
	if env.Get(initrdFaultKey) == "1" {
		tags += ",ze_installer_fault"
	}

	ctx, cancel := context.WithTimeout(context.Background(), initrdListTimeout)
	defer cancel()

	var tb textbuf.Buffer
	goArch := tb.Str("GOARCH=").Str(arch).String()
	cmd := exec.CommandContext(ctx, "go", "list", //nolint:gosec // args are compile-time constants plus caller arch and fault tag
		"-deps", "-json",
		"-tags", tags,
		"./cmd/ze-installer",
	)
	cmd.Dir = root
	cmd.Env = append(os.Environ(), "GOOS=linux", goArch, "CGO_ENABLED=0")
	pipe, err := cmd.StdoutPipe()
	if err != nil {
		return nil, false
	}
	if err := cmd.Start(); err != nil {
		return nil, false
	}
	raw, readErr := io.ReadAll(io.LimitReader(pipe, initrdListOutputMax+1))
	if readErr != nil {
		cancel()
		_ = pipe.Close() //nolint:errcheck // best-effort cleanup before wait
		_ = cmd.Wait()   //nolint:errcheck // process failed or canceled
		return nil, false
	}
	if len(raw) > initrdListOutputMax {
		cancel()
		_ = pipe.Close() //nolint:errcheck // best-effort cleanup before wait
		_ = cmd.Wait()   //nolint:errcheck // process canceled after output overflow
		return nil, false
	}
	if err := cmd.Wait(); err != nil {
		return nil, false
	}

	var paths []string
	dec := json.NewDecoder(bytes.NewReader(raw))
	for {
		var pkg initrdListedPackage
		if err := dec.Decode(&pkg); err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			return nil, false
		}
		if pkg.Module == nil {
			continue
		}
		if !pkg.Module.Main {
			continue
		}
		if pkg.Dir == "" {
			return nil, false
		}
		for _, name := range pkg.GoFiles {
			paths = append(paths, filepath.Join(pkg.Dir, name))
		}
		for _, name := range pkg.EmbedFiles {
			paths = append(paths, filepath.Join(pkg.Dir, name))
		}
	}
	if len(paths) == 0 {
		return nil, false
	}
	slices.Sort(paths)
	return slices.Compact(paths), true
}

func initrdCacheVariant(version, arch string) string {
	if paths, ok := initrdSourceFiles(arch); ok {
		root, err := filepath.Abs(".")
		if err == nil {
			if resolved, err := filepath.EvalSymlinks(root); err == nil {
				root = resolved
			}
			if hash, hok := cacheFileHashPaths(root, paths); hok {
				var tb textbuf.Buffer
				return tb.Str(version).Byte('-').Str(arch).Byte('-').Str(hash).String()
			}
		}
	}
	var tb textbuf.Buffer
	return tb.Str(version).Byte('-').Str(arch).String()
}

//nolint:unparam // version names the cache namespace and mirrors kernelCachePath.
func initrdCachePath(version, arch string) string {
	return filepath.Join(resolveCacheDir(), initrdCacheDir, initrdCacheVariant(version, arch), initrdFileName)
}

func downloadAndVerify(artifactURL, checksumURL, destPath string) error {
	if err := validateDownloadURL(artifactURL); err != nil {
		return err
	}

	checksumHex, err := downloadChecksum(checksumURL)
	if err != nil {
		return fmt.Errorf("download checksum from %s: %w", checksumURL, err)
	}

	if err := os.MkdirAll(filepath.Dir(destPath), cacheDirPerm); err != nil { //nolint:gosec // G301: public build artifacts use 0755 directories; only the owner can write.
		return fmt.Errorf("create cache directory %s: %w", filepath.Dir(destPath), err)
	}

	tmp, err := os.CreateTemp(filepath.Dir(destPath), ".download-*")
	if err != nil {
		return fmt.Errorf("create temp file for download: %w", err)
	}
	tmpPath := tmp.Name()
	defer func() {
		tmp.Close()        //nolint:errcheck // cleanup
		os.Remove(tmpPath) //nolint:errcheck // cleanup
	}()

	resp, err := httpGetFn(artifactURL)
	if err != nil {
		return fmt.Errorf("download %s: %w", artifactURL, err)
	}
	defer resp.Body.Close() //nolint:errcheck // HTTP response

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("download %s: HTTP %d", artifactURL, resp.StatusCode)
	}

	h := sha256.New()
	written, err := io.Copy(io.MultiWriter(tmp, h), resp.Body)
	if err != nil {
		return fmt.Errorf("download %s: %w", artifactURL, err)
	}
	if written < minArtifactBytes {
		return fmt.Errorf("download %s: empty response", artifactURL)
	}

	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close downloaded artifact: %w", err)
	}

	actualHex := hex.EncodeToString(h.Sum(nil))
	if actualHex != checksumHex {
		return fmt.Errorf("checksum mismatch for %s: expected %s, got %s", artifactURL, checksumHex, actualHex)
	}

	if err := os.Rename(tmpPath, destPath); err != nil {
		return fmt.Errorf("move downloaded artifact to %s: %w", destPath, err)
	}

	return nil
}

func downloadChecksum(url string) (string, error) {
	resp, err := httpGetFn(url)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close() //nolint:errcheck // HTTP response

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("HTTP %d", resp.StatusCode)
	}

	data, err := io.ReadAll(io.LimitReader(resp.Body, 1024))
	if err != nil {
		return "", err
	}

	fields := strings.Fields(string(data))
	if len(fields) == 0 {
		return "", fmt.Errorf("empty checksum file")
	}
	hex := strings.ToLower(fields[0])
	if len(hex) != checksumHexLen {
		return "", fmt.Errorf("invalid checksum length %d, expected %d hex characters", len(hex), checksumHexLen)
	}
	return hex, nil
}

func validateDownloadURL(rawURL string) error {
	if rawURL == "" {
		return fmt.Errorf("download URL is empty")
	}
	if !strings.HasPrefix(rawURL, "https://") && !strings.HasPrefix(rawURL, "file://") {
		return fmt.Errorf("download URL %q must use HTTPS or file:// scheme", rawURL)
	}
	return nil
}

func copyToToolsPath(src, dst string) error {
	if err := os.MkdirAll(filepath.Dir(dst), cacheDirPerm); err != nil { //nolint:gosec // G301: public build artifacts use 0755 directories; only the owner can write.
		return fmt.Errorf("create directory %s: %w", filepath.Dir(dst), err)
	}

	in, err := os.Open(src) //nolint:gosec // controlled source artifact
	if err != nil {
		return fmt.Errorf("open %s: %w", src, err)
	}
	defer in.Close() //nolint:errcheck // read-only

	tmp, err := os.CreateTemp(filepath.Dir(dst), ".copy-*")
	if err != nil {
		return fmt.Errorf("create temp file: %w", err)
	}
	tmpPath := tmp.Name()
	defer func() {
		os.Remove(tmpPath) //nolint:errcheck // cleanup on failure
	}()

	if _, err := io.Copy(tmp, in); err != nil {
		tmp.Close() //nolint:errcheck // cleanup
		return fmt.Errorf("copy %s to %s: %w", src, dst, err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close temp file: %w", err)
	}
	if err := os.Rename(tmpPath, dst); err != nil {
		return fmt.Errorf("move %s to %s: %w", tmpPath, dst, err)
	}
	return nil
}

// copyTree copies a directory tree (the runtime kernel: vmlinuz + lib/modules +
// DTBs + overlays) from src to dst, replacing dst. It stages the whole tree in a
// sibling temp dir and swaps it in with a rename, so a concurrent reader on the
// shared cache key sees the old complete tree, nothing (a loud miss that
// rebuilds), or the new complete tree -- never a half-written one -- and a failed
// copy leaves the existing dst intact (R-1/AC-8). An in-place copy instead
// exposed the partial tree for the whole copy duration. Directories, regular
// files, and symlinks are preserved (matching the `cp -R` Make path); other
// special files (devices, sockets) are skipped.
func copyTree(src, dst string) error {
	parent := filepath.Dir(dst)
	if err := os.MkdirAll(parent, cacheDirPerm); err != nil { //nolint:gosec // G301: public kernel trees use 0755 parent directories; only the owner can write.
		return fmt.Errorf("create directory %s: %w", parent, err)
	}
	// Stage in a dot-prefixed sibling on the same filesystem as dst, so the
	// rename is atomic.
	staging, err := os.MkdirTemp(parent, ".copytree-*")
	if err != nil {
		return fmt.Errorf("create staging dir in %s: %w", parent, err)
	}
	committed := false
	defer func() {
		if !committed {
			os.RemoveAll(staging) //nolint:errcheck // best-effort cleanup on failure
		}
	}()

	if err := walkCopyInto(src, staging); err != nil {
		return err
	}
	if err := os.RemoveAll(dst); err != nil {
		return fmt.Errorf("clear %s: %w", dst, err)
	}
	if err := os.Rename(staging, dst); err != nil {
		return fmt.Errorf("move %s to %s: %w", staging, dst, err)
	}
	committed = true
	return nil
}

// walkCopyInto copies the tree rooted at src into dst (which must already exist),
// preserving directories, regular files, and symlinks and skipping other special
// files (devices, sockets).
func walkCopyInto(src, dst string) error {
	return filepath.WalkDir(src, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			info, err := d.Info()
			if err != nil {
				return err
			}
			if err := os.MkdirAll(target, info.Mode().Perm()); err != nil {
				return err
			}
			// MkdirAll leaves an existing dir's perm (the staging root) unchanged,
			// so set it explicitly to mirror the source.
			return os.Chmod(target, info.Mode().Perm())
		}
		if d.Type()&os.ModeSymlink != 0 {
			link, err := os.Readlink(path)
			if err != nil {
				return err
			}
			if err := os.MkdirAll(filepath.Dir(target), cacheDirPerm); err != nil { //nolint:gosec // G301: public kernel tree directories retain 0755 access; only the owner can write.
				return err
			}
			os.Remove(target) //nolint:errcheck // best-effort replace
			// G122 reads link as a path this call resolves, because it came
			// from os.Readlink(path) inside the walk. It is the new link's
			// CONTENT: Symlink writes the string and never resolves it. The
			// name that is resolved, target, sits under the private staging
			// dir created in copyTree, and WalkDir does not descend into a
			// symlink, so no name built here has a symlink ancestor.
			return os.Symlink(link, target) //nolint:gosec // G122: link is the link body, not a resolved path
		}
		if !d.Type().IsRegular() {
			return nil
		}
		return copyRegularFile(path, target)
	})
}

// evictKeepN implements the explicitly requested --evict-cache action. It keeps
// evictKeepDefault most-recently-modified entries for each architecture, grouped
// by cacheEntryArch, plus recent entries and every entry containing a path of
// current. An empty path protects nothing extra. Builds never call this
// function.
//
// Age and rank do not establish ownership or non-use. The operator must confirm
// entries are disposable before requesting eviction. This function does not
// check active readers or retained comparisons. Errors are swallowed because
// explicit eviction is a best-effort space bound, never a correctness gate.
func evictKeepN(nsDir string, current ...string) {
	entries, err := os.ReadDir(nsDir)
	if err != nil {
		return
	}
	type ent struct {
		name  string
		mtime time.Time
	}
	protected := make(map[string]bool, len(current))
	for _, path := range current {
		if name := cacheEntryName(nsDir, path); name != "" {
			protected[name] = true
		}
	}
	cutoff := evictNow().Add(-evictGrace)
	byArch := make(map[string][]ent)
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		if strings.HasPrefix(e.Name(), ".") {
			// Staging directories do not count toward the entry limit. Explicit
			// eviction also removes old staging trees, whose age does not prove
			// that their publisher stopped.
			if strings.HasPrefix(e.Name(), ".copytree-") && info.ModTime().Before(cutoff) {
				_ = os.RemoveAll(filepath.Join(nsDir, e.Name())) //nolint:errcheck // best-effort
			}
			continue
		}
		arch := cacheEntryArch(e.Name())
		byArch[arch] = append(byArch[arch], ent{e.Name(), info.ModTime()})
	}
	for _, dirs := range byArch {
		if len(dirs) <= evictKeepDefault {
			continue
		}
		sort.Slice(dirs, func(i, j int) bool { return dirs[i].mtime.After(dirs[j].mtime) })
		for _, d := range dirs[evictKeepDefault:] {
			if protected[d.name] {
				continue // an entry the current tree may be served from
			}
			if d.mtime.After(cutoff) {
				continue // retained by explicit eviction's grace window
			}
			_ = os.RemoveAll(filepath.Join(nsDir, d.name)) //nolint:errcheck // best-effort
		}
	}
}

// cacheEntryArch returns the architecture field of a kernel cache entry name,
// "<version>-<target>-<arch>-<profile>[-<config hash>-<builder hash>]" as
// kernelCachePath and kernelTreeCachePath build it. The version holds no hyphen,
// so the arch is the third field. A name of another shape returns "", and all
// such names share one group.
func cacheEntryArch(name string) string {
	fields := strings.SplitN(name, "-", 4)
	if len(fields) < 4 {
		return ""
	}
	return fields[2]
}

// cacheEntryName returns the first component of path below nsDir, which is the
// cache entry path lives in, or "" when path is empty or outside nsDir.
func cacheEntryName(nsDir, path string) string {
	if path == "" {
		return ""
	}
	rel, err := filepath.Rel(nsDir, path)
	if err != nil {
		return ""
	}
	name, _, _ := strings.Cut(filepath.ToSlash(rel), "/")
	if name == "" || name == "." || name == ".." {
		return ""
	}
	return name
}

func copyRegularFile(src, dst string) error {
	info, err := os.Stat(src)
	if err != nil {
		return err
	}
	in, err := os.Open(src) //nolint:gosec // controlled source tree
	if err != nil {
		return err
	}
	defer in.Close()                                                     //nolint:errcheck // read-only
	if err := os.MkdirAll(filepath.Dir(dst), cacheDirPerm); err != nil { //nolint:gosec // G301: public kernel artifacts use 0755 directories; only the owner can write.
		return err
	}
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, info.Mode().Perm()) //nolint:gosec // controlled dest tree
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close() //nolint:errcheck // cleanup
		return err
	}
	return out.Close()
}
