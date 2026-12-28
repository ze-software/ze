// Design: docs/research/vpp-deployment-reference.md -- keyed cache and atomic publication of the VPP bundle.
// Related: docs/architecture/appliance/build-artifacts.md -- preserves bundle cache namespaces across cleanups.
package appliance

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"

	"github.com/ze-software/ze/internal/appliance/kernelbuilder"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/programbundle"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	// VPPBundleVersion identifies the single pinned VPP release.
	VPPBundleVersion = "v26.06"
	// VPPBundlePatchesRel is the checkout-relative VPP patch directory.
	VPPBundlePatchesRel = "third_party/vpp-patches-v26.06"
	// VPPBundleArchiveName names the compressed bundle archive inside a cache entry.
	VPPBundleArchiveName = "vpp-bundle.tar.zst"
	// VPPBundleManifestName names the manifest sidecar beside the archive.
	VPPBundleManifestName = programbundle.ManifestFileName
	// VPPBundleSourcesDir names the directory holding LGPL component source archives.
	VPPBundleSourcesDir = "sources"
	// VPPBundlePlatformDefault selects the generic portable target.
	VPPBundlePlatformDefault = "default"
	// VPPBundlePlatformOcteon10 selects the arm64 octeon10 hardware target.
	VPPBundlePlatformOcteon10 = "octeon10"
	// VPPRuntimeBuildTag is the Go build tag that embeds the VPP runtime bundle into ze.
	VPPRuntimeBuildTag = "ze_vpp_runtime"
)

const (
	vppBundleLockSuffix   = ".lock"
	vppBundleStagingInfix = ".staging-"
	vppBundleShortKeyLen  = 16
)

// VPPBundleKey captures the exact build inputs and cache location for one VPP bundle.
type VPPBundleKey struct {
	Version     string
	Commit      string
	SHA256      string
	PatchDigest string
	Arch        string
	Platform    string
	Key         string
	CacheDir    string
}

// VPPBundleEntry locates a cached bundle archive, its manifest sidecar, and its
// LGPL source archives directory.
type VPPBundleEntry struct {
	Key          VPPBundleKey
	ArchivePath  string
	ManifestPath string
	SourcesDir   string
}

// VPPBundleBuildCommand returns the command that builds this bundle on a host of arch.
func VPPBundleBuildCommand(arch, platform string) string {
	var tb textbuf.Buffer
	tb.Str("./le build vpp bundle")
	if arch != "" {
		tb.Str(" arch ").Str(arch)
	}
	if platform != "" && platform != VPPBundlePlatformDefault {
		tb.Str(" platform ").Str(platform)
	}
	return tb.String()
}

// NormalizeVPPBundleTarget normalizes and validates target architecture and platform.
func NormalizeVPPBundleTarget(arch, platform string) (normArch, normPlatform string, err error) {
	switch arch {
	case "":
		normArch = kernelbuilder.HostArch()
	case "x86_64":
		normArch = "amd64"
	case "aarch64":
		normArch = "arm64"
	default:
		normArch = arch
	}
	if !kernelbuilder.ArchSupported(normArch) {
		return "", "", errors.New(unsupportedArch("the VPP bundle arch", normArch,
			"name one of the supported architectures: "+strings.Join(kernelbuilder.SupportedArches(), ", ")))
	}
	switch platform {
	case "", VPPBundlePlatformDefault:
		normPlatform = VPPBundlePlatformDefault
	case VPPBundlePlatformOcteon10:
		if normArch != "arm64" {
			return "", "", fmt.Errorf("VPP bundle platform %q requires arm64 (got %s)", platform, normArch)
		}
		normPlatform = VPPBundlePlatformOcteon10
	default:
		return "", "", fmt.Errorf("unsupported VPP bundle platform %q (want %s or %s)",
			platform, VPPBundlePlatformDefault, VPPBundlePlatformOcteon10)
	}
	return normArch, normPlatform, nil
}

// VPPBundleCacheKey hashes every build input of the VPP bundle under root.
func VPPBundleCacheKey(root, arch, platform string) (VPPBundleKey, error) {
	normArch, normPlatform, err := NormalizeVPPBundleTarget(arch, platform)
	if err != nil {
		return VPPBundleKey{}, err
	}
	patchDir := filepath.Join(root, filepath.FromSlash(VPPBundlePatchesRel))
	commit, srcSHA, err := readVPPDockerfilePins(filepath.Join(patchDir, "Dockerfile"))
	if err != nil {
		return VPPBundleKey{}, err
	}
	patches, err := vppBundlePatchFiles(patchDir)
	if err != nil {
		return VPPBundleKey{}, err
	}
	patchHasher := sha256.New()
	for _, rel := range patches {
		data, err := os.ReadFile(filepath.Join(patchDir, rel)) //nolint:gosec // G304: patch path comes from fixed patch layers.
		if err != nil {
			return VPPBundleKey{}, fmt.Errorf("read VPP patch %s: %w", rel, err)
		}
		writeKeyField(patchHasher, filepath.ToSlash(rel), string(data))
	}
	patchDigest := hex.EncodeToString(patchHasher.Sum(nil))

	keyHasher := sha256.New()
	writeKeyField(keyHasher, "version", VPPBundleVersion)
	writeKeyField(keyHasher, "commit", commit)
	writeKeyField(keyHasher, "sha256", srcSHA)
	writeKeyField(keyHasher, "patch_digest", patchDigest)
	writeKeyField(keyHasher, "arch", normArch)
	writeKeyField(keyHasher, "platform", normPlatform)
	for _, rel := range []string{"Dockerfile.bundle", "bundle-plugins.txt", "LICENSE"} {
		data, err := os.ReadFile(filepath.Join(patchDir, rel)) //nolint:gosec // G304: file is a fixed member of VPPBundlePatchesRel.
		if err != nil {
			return VPPBundleKey{}, fmt.Errorf("read VPP bundle input %s: %w", rel, err)
		}
		writeKeyField(keyHasher, rel, string(data))
	}
	fullKey := hex.EncodeToString(keyHasher.Sum(nil))

	var dirName textbuf.Buffer
	dirName.Str(VPPBundleVersion).Byte('-').Str(normArch)
	if normPlatform != VPPBundlePlatformDefault {
		dirName.Byte('-').Str(normPlatform)
	}
	dirName.Byte('-').Str(fullKey[:vppBundleShortKeyLen])

	cacheDir, err := filepath.Abs(filepath.Join(resolveCacheDir(), vppBundleCacheDir, dirName.String()))
	if err != nil {
		return VPPBundleKey{}, fmt.Errorf("resolve VPP bundle cache directory: %w", err)
	}
	return VPPBundleKey{
		Version:     VPPBundleVersion,
		Commit:      commit,
		SHA256:      srcSHA,
		PatchDigest: patchDigest,
		Arch:        normArch,
		Platform:    normPlatform,
		Key:         fullKey,
		CacheDir:    cacheDir,
	}, nil
}

// EntryForKey builds the cache entry layout for key.
func EntryForKey(key VPPBundleKey) VPPBundleEntry {
	return VPPBundleEntry{
		Key:          key,
		ArchivePath:  filepath.Join(key.CacheDir, VPPBundleArchiveName),
		ManifestPath: filepath.Join(key.CacheDir, VPPBundleManifestName),
		SourcesDir:   filepath.Join(key.CacheDir, VPPBundleSourcesDir),
	}
}

// CachedVPPBundle returns a validated cached VPP bundle entry or an opererr
// naming the cold cache directory and exact build command. It never runs Docker.
func CachedVPPBundle(root, arch, platform string) (VPPBundleEntry, error) {
	key, err := VPPBundleCacheKey(root, arch, platform)
	if err != nil {
		return VPPBundleEntry{}, err
	}
	entry := EntryForKey(key)
	err = ValidateVPPBundleDir(entry, key.CacheDir)
	if err == nil {
		return entry, nil
	}
	if errors.Is(err, fs.ErrNotExist) {
		return VPPBundleEntry{}, opererr.New(
			"the VPP bundle for "+key.Arch+" ("+key.Platform+") is not in the cache",
			"no built bundle exists at "+key.CacheDir,
			VPPBundleBuildCommand(key.Arch, key.Platform),
		)
	}
	return VPPBundleEntry{}, opererr.Wrap(
		err,
		"the cached VPP bundle at "+key.CacheDir+" is incomplete or invalid",
		"every archive entry must match its manifest checksum without hard links or empty files",
		"rm -rf "+shellArg(key.CacheDir)+" && "+VPPBundleBuildCommand(key.Arch, key.Platform),
	)
}

// PublishVPPBundle atomically builds and publishes entry under an exclusive
// file lock, reusing an existing valid entry without invoking build.
func PublishVPPBundle(entry VPPBundleEntry, build func(stagingDir string) error) (VPPBundleEntry, error) {
	if err := ValidateVPPBundleDir(entry, entry.Key.CacheDir); err == nil {
		return entry, nil
	}
	namespace, entryName := filepath.Dir(entry.Key.CacheDir), filepath.Base(entry.Key.CacheDir)
	if err := os.MkdirAll(namespace, cacheDirPerm); err != nil { //nolint:gosec // G301: cache directory owned by builder user.
		return VPPBundleEntry{}, fmt.Errorf("create VPP bundle cache directory %s: %w", namespace, err)
	}
	lock, err := lockVPPBundleEntry(namespace, entryName)
	if err != nil {
		return VPPBundleEntry{}, err
	}
	defer lock.Close() //nolint:errcheck // closing drops flock; process exit drops it too.

	if err := ValidateVPPBundleDir(entry, entry.Key.CacheDir); err == nil {
		return entry, nil
	}
	staging, err := os.MkdirTemp(namespace, "."+entryName+vppBundleStagingInfix)
	if err != nil {
		return VPPBundleEntry{}, fmt.Errorf("create VPP bundle staging directory in %s: %w", namespace, err)
	}
	if err := build(staging); err != nil {
		return VPPBundleEntry{}, fmt.Errorf("%w; kept staging directory %s for inspection; the next build cleans it", err, staging)
	}
	if err := ValidateVPPBundleDir(entry, staging); err != nil {
		if rmErr := os.RemoveAll(staging); rmErr != nil {
			return VPPBundleEntry{}, errors.Join(err, fmt.Errorf("remove rejected VPP bundle staging directory %s: %w", staging, rmErr))
		}
		return VPPBundleEntry{}, err
	}
	if _, statErr := os.Lstat(entry.Key.CacheDir); statErr == nil {
		if rmErr := os.RemoveAll(entry.Key.CacheDir); rmErr != nil {
			_ = os.RemoveAll(staging) //nolint:errcheck // best-effort cleanup on publish error
			return VPPBundleEntry{}, fmt.Errorf("remove partial VPP bundle cache entry %s: %w", entry.Key.CacheDir, rmErr)
		}
	}
	if err := os.Rename(staging, entry.Key.CacheDir); err != nil {
		_ = os.RemoveAll(staging) //nolint:errcheck // best-effort cleanup on publish error
		return VPPBundleEntry{}, fmt.Errorf("publish VPP bundle %s: %w", entry.Key.CacheDir, err)
	}
	return entry, nil
}

// ValidateVPPBundleDir checks that dir contains a valid archive, a matching
// manifest sidecar, and a non-empty sources directory matching entry.Key.
func ValidateVPPBundleDir(entry VPPBundleEntry, dir string) error {
	manifestPath := filepath.Join(dir, VPPBundleManifestName)
	sidecarBytes, err := os.ReadFile(manifestPath) //nolint:gosec // G304: fixed manifest filename inside bundle directory.
	if err != nil {
		return err
	}
	sidecar, err := programbundle.ParseManifest(sidecarBytes)
	if err != nil {
		return fmt.Errorf("validate bundle manifest sidecar %s: %w", manifestPath, err)
	}
	archivePath := filepath.Join(dir, VPPBundleArchiveName)
	embedded, err := programbundle.ValidateArchive(archivePath)
	if err != nil {
		return err
	}
	if embedded.Arch != entry.Key.Arch {
		return fmt.Errorf("bundle manifest arch (%s) disagrees with cache key (%s)", embedded.Arch, entry.Key.Arch)
	}
	if embedded.Platform != entry.Key.Platform {
		return fmt.Errorf("bundle manifest platform (%s) disagrees with cache key (%s)", embedded.Platform, entry.Key.Platform)
	}
	if embedded.SourceCommit != entry.Key.Commit {
		return fmt.Errorf("bundle manifest commit (%s) disagrees with cache key (%s)", embedded.SourceCommit, entry.Key.Commit)
	}
	if embedded.PatchDigest != entry.Key.PatchDigest {
		return fmt.Errorf("bundle manifest patches (%s) disagrees with cache key (%s)", embedded.PatchDigest, entry.Key.PatchDigest)
	}
	if len(sidecar.Files) != len(embedded.Files) {
		return fmt.Errorf("bundle manifest sidecar %s disagrees with archive manifest file count", manifestPath)
	}
	if sidecar.PatchDigest != embedded.PatchDigest {
		return fmt.Errorf("bundle manifest sidecar %s disagrees with archive manifest patch digest", manifestPath)
	}
	for i := range sidecar.Files {
		if sidecar.Files[i] != embedded.Files[i] {
			return fmt.Errorf("bundle manifest sidecar %s entry %q disagrees with archive", manifestPath, sidecar.Files[i].Path)
		}
	}
	info, err := os.Stat(filepath.Join(dir, VPPBundleSourcesDir))
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("bundle sources path %s is not a directory", filepath.Join(dir, VPPBundleSourcesDir))
	}
	return nil
}

func readVPPDockerfilePins(path string) (commit, sha string, err error) {
	file, err := os.Open(path) //nolint:gosec // G304: path joins checkout root with fixed Dockerfile path.
	if err != nil {
		return "", "", fmt.Errorf("open VPP Dockerfile %s: %w", path, err)
	}
	defer file.Close() //nolint:errcheck // Read-only source file.

	values := make(map[string]string, 2)
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) < 2 {
			continue
		}
		if fields[0] != "ARG" {
			continue
		}
		name, val, ok := strings.Cut(fields[1], "=")
		if name != "VPP_COMMIT" && name != "VPP_SHA256" {
			continue
		}
		if !ok {
			return "", "", fmt.Errorf("invalid ARG %s line in %s", name, path)
		}
		if val == "" {
			return "", "", fmt.Errorf("invalid ARG %s line in %s", name, path)
		}
		if len(fields) > 2 {
			return "", "", fmt.Errorf("invalid ARG %s line in %s", name, path)
		}
		if _, dup := values[name]; dup {
			return "", "", fmt.Errorf("duplicate ARG %s in %s", name, path)
		}
		values[name] = val
	}
	if err := scanner.Err(); err != nil {
		return "", "", fmt.Errorf("scan VPP Dockerfile %s: %w", path, err)
	}
	if values["VPP_COMMIT"] == "" {
		return "", "", fmt.Errorf("missing VPP_COMMIT in %s", path)
	}
	if values["VPP_SHA256"] == "" {
		return "", "", fmt.Errorf("missing VPP_SHA256 in %s", path)
	}
	return values["VPP_COMMIT"], values["VPP_SHA256"], nil
}

func vppBundlePatchFiles(patchDir string) ([]string, error) {
	var files []string
	for _, layer := range []string{"", "ze"} {
		dir := filepath.Join(patchDir, layer)
		entries, err := os.ReadDir(dir)
		if err != nil {
			return nil, fmt.Errorf("read VPP patch layer %s: %w", dir, err)
		}
		layerStart := len(files)
		for _, entry := range entries {
			if !strings.HasSuffix(entry.Name(), ".patch") {
				continue
			}
			if !entry.Type().IsRegular() {
				return nil, fmt.Errorf("non-regular VPP patch %s", filepath.Join(dir, entry.Name()))
			}
			files = append(files, filepath.Join(layer, entry.Name()))
		}
		slices.Sort(files[layerStart:])
		if len(files) == layerStart {
			return nil, fmt.Errorf("VPP patch layer %s has no patch files", dir)
		}
	}
	return files, nil
}

func writeKeyField(h interface{ Write([]byte) (int, error) }, label, value string) {
	var hdr bytes.Buffer
	hdr.WriteString(label)
	hdr.WriteByte('\x00')
	hdr.WriteString(strconv.Itoa(len(value)))
	hdr.WriteByte('\x00')
	_, _ = h.Write(hdr.Bytes())
	_, _ = h.Write([]byte(value))
	_, _ = h.Write([]byte{0})
}

func lockVPPBundleEntry(namespace, entryName string) (*os.File, error) {
	path := filepath.Join(namespace, "."+entryName+vppBundleLockSuffix)
	file, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o644) //nolint:gosec // G302: lock file in user's cache namespace.
	if err != nil {
		return nil, fmt.Errorf("open VPP bundle cache lock %s: %w", path, err)
	}
	if err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX); err != nil {
		_ = file.Close() //nolint:errcheck // returning lock error.
		return nil, fmt.Errorf("lock VPP bundle cache %s: %w", path, err)
	}
	return file, nil
}

// StageCheckoutWithEmbeddedVPP mirrors srcRoot into dstRoot using hardlinks
// (falling back to regular file copies across filesystems) while omitting
// transient top-level directories, then places manifestPath and archivePath
// under dstRoot/internal/component/vpp/embedded/ so ze_vpp_runtime builds never
// mutate the source checkout.
func StageCheckoutWithEmbeddedVPP(srcRoot, dstRoot, manifestPath, archivePath string) error {
	cleanSrc := filepath.Clean(srcRoot)
	cleanDst := filepath.Clean(dstRoot)
	if err := os.MkdirAll(cleanDst, 0o750); err != nil {
		return err
	}

	if err := mirrorBundleCheckoutDir(cleanSrc, cleanDst, "", 0); err != nil {
		return err
	}

	embedDir := filepath.Join(cleanDst, "internal", "component", "vpp", "embedded")
	if err := os.MkdirAll(embedDir, 0o750); err != nil {
		return err
	}
	if err := copyBundleRegularFile(manifestPath, filepath.Join(embedDir, VPPBundleManifestName)); err != nil {
		return err
	}
	return copyBundleRegularFile(archivePath, filepath.Join(embedDir, VPPBundleArchiveName))
}

func mirrorBundleCheckoutDir(srcDir, dstDir, relPrefix string, depth int) error {
	const maxCheckoutDepth = 64
	if depth > maxCheckoutDepth {
		return fmt.Errorf("staging checkout depth exceeded %d at %s", maxCheckoutDepth, relPrefix)
	}
	entries, err := os.ReadDir(srcDir)
	if err != nil {
		return err
	}
	const embedRelDir = "internal/component/vpp/embedded/"
	skipTop := map[string]bool{
		".git":    true,
		".claude": true,
		"bin":     true,
		"dist":    true,
		"tmp":     true,
	}
	for _, d := range entries {
		name := d.Name()
		if depth == 0 && skipTop[name] {
			continue
		}
		relSlash := name
		if relPrefix != "" {
			relSlash = relPrefix + "/" + name
		}
		if relSlash == embedRelDir+VPPBundleManifestName {
			continue
		}
		if relSlash == embedRelDir+VPPBundleArchiveName {
			continue
		}
		srcPath := filepath.Join(srcDir, name)
		dstPath := filepath.Join(dstDir, name)
		if d.IsDir() {
			if err := os.MkdirAll(dstPath, 0o755); err != nil { //nolint:gosec // G301: staging directory inside scratch workspace
				return err
			}
			if err := mirrorBundleCheckoutDir(srcPath, dstPath, relSlash, depth+1); err != nil {
				return err
			}
			continue
		}
		if d.Type()&os.ModeSymlink != 0 {
			target, err := os.Readlink(srcPath)
			if err != nil {
				return err
			}
			if err := os.Symlink(target, dstPath); err != nil {
				return err
			}
			continue
		}
		if linkErr := os.Link(srcPath, dstPath); linkErr == nil {
			continue
		}
		if err := copyBundleRegularFile(srcPath, dstPath); err != nil {
			return err
		}
	}
	return nil
}

func copyBundleRegularFile(srcPath, dstPath string) error {
	info, err := os.Stat(srcPath)
	if err != nil {
		return err
	}
	in, err := os.Open(srcPath) //nolint:gosec // G304: internal build staging copy
	if err != nil {
		return err
	}
	defer in.Close()                                                                         //nolint:errcheck // read-only staging source
	out, err := os.OpenFile(dstPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, info.Mode().Perm()) //nolint:gosec // G304: internal build staging dest
	if err != nil {
		return err
	}
	if _, copyErr := io.Copy(out, in); copyErr != nil {
		_ = out.Close()
		return copyErr
	}
	return out.Close()
}
