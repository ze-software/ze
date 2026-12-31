// Design: docs/research/vpp-deployment-reference.md -- native builder for the self-contained VPP bundle.
// Related: internal/appliance/vppbundle.go -- cache key, cold-cache check, and atomic publication.
package buildvpp

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"syscall"
	"time"

	"github.com/ze-software/ze/internal/appliance"
	"github.com/ze-software/ze/internal/appliance/kernelbuilder"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/programbundle"
	buildmemorylibrary "github.com/ze-software/ze/internal/le/build/memorylibrary"
	"github.com/ze-software/ze/internal/le/interoplab"
	leaction "github.com/ze-software/ze/internal/le/le/action"
	lepath "github.com/ze-software/ze/internal/le/le/path"
)

const (
	archKeyword     = "arch"
	platformKeyword = "platform"

	// BundleWithout0107Variant selects the counterfactual 0107-reversed bundle build.
	BundleWithout0107Variant = "without-0107"
	// BundleWithout0107ArchiveName names the counterfactual bundle archive in cache.
	BundleWithout0107ArchiveName = "vpp-bundle-without-0107.tar.zst"
	bundleProofVariantFile       = "licences/proof-variant"

	dockerBuildSubcommand = "build"
	dockerBuildArgFlag    = "--build-arg"

	bundleBuildTimeout = 90 * time.Minute
)

// BundleReport describes the built or cached VPP bundle archive and sizes.
type BundleReport struct {
	Cached       bool   `json:"cached"`
	Version      string `json:"version"`
	Arch         string `json:"arch"`
	Platform     string `json:"platform"`
	Key          string `json:"key"`
	SourceCommit string `json:"source-commit"`
	PatchDigest  string `json:"patch-digest"`
	Archive      string `json:"archive"`
	Manifest     string `json:"manifest"`
	SourcesDir   string `json:"sources-dir"`
	ArchiveBytes int64  `json:"archive-bytes"`
	UnpackBytes  int64  `json:"unpacked-bytes"`
	ProofVariant string `json:"proof-variant,omitempty"`
}

type bundleVariant uint8

const (
	bundleUnspecified bundleVariant = iota
	bundleBaseline
	bundleWithout0107
)

func parseBundleVariant(value string) (bundleVariant, error) {
	switch value {
	case "", baselineVariantName:
		return bundleBaseline, nil
	case BundleWithout0107Variant:
		return bundleWithout0107, nil
	}
	return bundleUnspecified, opererr.New("unknown VPP bundle variant "+value,
		"The VPP bundle builder supports only baseline or without-0107.",
		appliance.VPPBundleBuildCommand("", "")+" "+variantKeyword+" "+baselineVariantName)
}

type bundleBuilder interface {
	BuildBundle(ctx context.Context, contextDir, stagingDir string, key appliance.VPPBundleKey, proofVariant string) error
}

type dockerBundleBuilder struct {
	process interoplab.ProcessRunner
}

var newBundleBuilder = func() bundleBuilder {
	return dockerBundleBuilder{process: apiHostProcess{}}
}

func bundleBuildArguments(contextDir, stagingDir string, key appliance.VPPBundleKey, proofVariant string) []string {
	dockerfile := filepath.Join(contextDir, "Dockerfile.bundle")
	args := []string{
		interoplab.DockerExecutable, dockerBuildSubcommand,
		"--output", "type=local,dest=" + stagingDir,
		dockerBuildArgFlag, "VPP_COMMIT=" + key.Commit,
		dockerBuildArgFlag, "VPP_SHA256=" + key.SHA256,
		dockerBuildArgFlag, "VPP_PLATFORM=" + key.Platform,
		dockerBuildArgFlag, "VPP_PATCH_DIGEST=" + key.PatchDigest,
	}
	if proofVariant != "" && proofVariant != baselineVariantName {
		args = append(args, dockerBuildArgFlag, proofBuildArgument+"="+proofVariant)
	}
	return append(args, "-f", dockerfile, contextDir)
}

func (b dockerBundleBuilder) BuildBundle(ctx context.Context, contextDir, stagingDir string, key appliance.VPPBundleKey, proofVariant string) error {
	command := interoplab.ProcessCommand{
		Arguments: bundleBuildArguments(contextDir, stagingDir, key, proofVariant),
		Timeout:   bundleBuildTimeout,
		Stdout:    os.Stderr,
		Stderr:    os.Stderr,
	}
	res, err := b.process.Run(ctx, command)
	if err != nil {
		return err
	}
	if res.ExitCode != 0 {
		return fmt.Errorf("docker bundle build exited %d", res.ExitCode)
	}
	return nil
}

// BuildBundleVariant builds and caches either the baseline VPP bundle
// ("", "baseline") or the counterfactual "without-0107" bundle archive.
func BuildBundleVariant(ctx context.Context, root, arch, platform, variant string) (BundleReport, error) {
	parsed, err := parseBundleVariant(variant)
	if err != nil {
		return BundleReport{}, err
	}
	return buildBundleForVariant(ctx, root, arch, platform, parsed, newBundleBuilder())
}

func buildBundleForVariant(ctx context.Context, root, arch, platform string, variant bundleVariant, builder bundleBuilder) (BundleReport, error) {
	switch variant {
	case bundleUnspecified:
		return BundleReport{}, errors.New("no VPP bundle variant was selected")
	case bundleBaseline:
		report, err := buildBundle(ctx, root, arch, platform, builder)
		if err != nil {
			return BundleReport{}, err
		}
		report.ProofVariant = baselineVariantName
		return report, nil
	case bundleWithout0107:
		return buildBundleWithout0107(ctx, root, arch, platform, builder)
	}
	return BundleReport{}, errors.New("unrecognized VPP bundle variant")
}

func buildBundle(ctx context.Context, root, arch, platform string, builder bundleBuilder) (BundleReport, error) {
	if err := ctx.Err(); err != nil {
		return BundleReport{}, err
	}
	key, err := appliance.VPPBundleCacheKey(root, arch, platform)
	if err != nil {
		return BundleReport{}, err
	}
	if err := requireHostArchBundleBuild(key); err != nil {
		return BundleReport{}, err
	}
	if warm, err := appliance.CachedVPPBundle(root, key.Arch, key.Platform); err == nil {
		return reportForBundle(warm, true)
	}
	entry := appliance.EntryForKey(key)
	published, err := appliance.PublishVPPBundle(entry, func(stagingDir string) error {
		ctxDir, err := stageBundleDockerContext(root)
		if err != nil {
			return err
		}
		defer os.RemoveAll(ctxDir) //nolint:errcheck // best-effort cleanup of temp Docker context
		if err := builder.BuildBundle(ctx, ctxDir, stagingDir, key, baselineVariantName); err != nil {
			return err
		}
		return buildmemorylibrary.CheckBundleImports(filepath.Join(stagingDir, appliance.VPPBundleArchiveName))
	})
	if err != nil {
		return BundleReport{}, err
	}
	return reportForBundle(published, false)
}

func requireHostArchBundleBuild(key appliance.VPPBundleKey) error {
	hostArch := kernelbuilder.HostArch()
	if key.Arch == hostArch {
		return nil
	}
	return opererr.New(
		"the VPP bundle for "+key.Arch+" cannot be built on "+hostArch,
		"Ze builds each native C bundle on a host of the target architecture without CPU emulation",
		appliance.VPPBundleBuildCommand(hostArch, appliance.VPPBundlePlatformDefault),
	)
}

func buildBundleWithout0107(ctx context.Context, root, arch, platform string, builder bundleBuilder) (BundleReport, error) {
	if err := ctx.Err(); err != nil {
		return BundleReport{}, err
	}
	key, err := appliance.VPPBundleCacheKey(root, arch, platform)
	if err != nil {
		return BundleReport{}, err
	}
	if err := requireHostArchBundleBuild(key); err != nil {
		return BundleReport{}, err
	}
	variantDir := key.CacheDir + "-" + BundleWithout0107Variant
	if manifest, err := validateBundleVariantDir(variantDir, BundleWithout0107ArchiveName, key); err == nil {
		return reportForBundleVariant(variantDir, BundleWithout0107ArchiveName, key, manifest, true)
	}

	namespace := filepath.Dir(variantDir)
	entryName := filepath.Base(variantDir)
	if err := os.MkdirAll(namespace, 0o755); err != nil { //nolint:gosec // G301: cache directory owned by builder user.
		return BundleReport{}, fmt.Errorf("create VPP bundle cache directory %s: %w", namespace, err)
	}
	lockPath := filepath.Join(namespace, "."+entryName+".lock")
	lock, err := os.OpenFile(lockPath, os.O_RDWR|os.O_CREATE, 0o644) //nolint:gosec // G302: lock file in user's cache namespace.
	if err != nil {
		return BundleReport{}, fmt.Errorf("open VPP bundle cache lock %s: %w", lockPath, err)
	}
	defer lock.Close() //nolint:errcheck // closing drops flock; process exit drops it too.
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); err != nil {
		return BundleReport{}, fmt.Errorf("lock VPP bundle cache %s: %w", lockPath, err)
	}

	if manifest, err := validateBundleVariantDir(variantDir, BundleWithout0107ArchiveName, key); err == nil {
		return reportForBundleVariant(variantDir, BundleWithout0107ArchiveName, key, manifest, true)
	}
	staging, err := os.MkdirTemp(namespace, "."+entryName+".staging-")
	if err != nil {
		return BundleReport{}, fmt.Errorf("create VPP bundle staging directory in %s: %w", namespace, err)
	}
	ctxDir, err := stageBundleDockerContext(root)
	if err != nil {
		_ = os.RemoveAll(staging) //nolint:errcheck // best-effort cleanup of empty staging dir
		return BundleReport{}, err
	}
	buildErr := builder.BuildBundle(ctx, ctxDir, staging, key, BundleWithout0107Variant)
	_ = os.RemoveAll(ctxDir) //nolint:errcheck // best-effort cleanup of temp Docker context
	if buildErr != nil {
		return BundleReport{}, fmt.Errorf("%w; kept staging directory %s for inspection; the next build cleans it", buildErr, staging)
	}
	manifest, err := validateBundleVariantDir(staging, appliance.VPPBundleArchiveName, key)
	if err != nil {
		if rmErr := os.RemoveAll(staging); rmErr != nil {
			return BundleReport{}, errors.Join(err, fmt.Errorf("remove rejected VPP bundle staging directory %s: %w", staging, rmErr))
		}
		return BundleReport{}, err
	}
	stagedArchive := filepath.Join(staging, appliance.VPPBundleArchiveName)
	targetArchive := filepath.Join(staging, BundleWithout0107ArchiveName)
	if err := os.Rename(stagedArchive, targetArchive); err != nil {
		_ = os.RemoveAll(staging) //nolint:errcheck // best-effort cleanup on publish error
		return BundleReport{}, fmt.Errorf("stage counterfactual bundle archive %s: %w", targetArchive, err)
	}
	if _, statErr := os.Lstat(variantDir); statErr == nil {
		if rmErr := os.RemoveAll(variantDir); rmErr != nil {
			_ = os.RemoveAll(staging) //nolint:errcheck // best-effort cleanup on publish error
			return BundleReport{}, fmt.Errorf("remove partial VPP bundle cache entry %s: %w", variantDir, rmErr)
		}
	}
	if err := os.Rename(staging, variantDir); err != nil {
		_ = os.RemoveAll(staging) //nolint:errcheck // best-effort cleanup on publish error
		return BundleReport{}, fmt.Errorf("publish VPP bundle %s: %w", variantDir, err)
	}
	return reportForBundleVariant(variantDir, BundleWithout0107ArchiveName, key, manifest, false)
}

func validateBundleVariantDir(dir, archiveName string, key appliance.VPPBundleKey) (*programbundle.Manifest, error) {
	archivePath := filepath.Join(dir, archiveName)
	manifest, err := programbundle.ValidateArchive(archivePath)
	if err != nil {
		return nil, err
	}
	if manifest.Arch != key.Arch {
		return nil, fmt.Errorf("bundle manifest arch (%s) disagrees with cache key (%s)", manifest.Arch, key.Arch)
	}
	if manifest.Platform != key.Platform {
		return nil, fmt.Errorf("bundle manifest platform (%s) disagrees with cache key (%s)", manifest.Platform, key.Platform)
	}
	if manifest.SourceCommit != key.Commit {
		return nil, fmt.Errorf("bundle manifest commit (%s) disagrees with cache key (%s)", manifest.SourceCommit, key.Commit)
	}
	if manifest.PatchDigest != key.PatchDigest {
		return nil, fmt.Errorf("bundle manifest patches (%s) disagrees with cache key (%s)", manifest.PatchDigest, key.PatchDigest)
	}
	hasMarker := slices.ContainsFunc(manifest.Files, func(f programbundle.ManifestFile) bool {
		return f.Path == bundleProofVariantFile
	})
	if !hasMarker {
		return nil, fmt.Errorf("counterfactual bundle %s omits %s", archivePath, bundleProofVariantFile)
	}
	info, err := os.Stat(filepath.Join(dir, appliance.VPPBundleSourcesDir))
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("bundle sources path %s is not a directory", filepath.Join(dir, appliance.VPPBundleSourcesDir))
	}
	return manifest, nil
}

func reportForBundleVariant(dir, archiveName string, key appliance.VPPBundleKey, manifest *programbundle.Manifest, cached bool) (BundleReport, error) {
	archivePath := filepath.Join(dir, archiveName)
	info, err := os.Stat(archivePath)
	if err != nil {
		return BundleReport{}, err
	}
	var unpacked int64
	for _, f := range manifest.Files {
		unpacked += f.Size
	}
	return BundleReport{
		Cached:       cached,
		Version:      key.Version,
		Arch:         key.Arch,
		Platform:     key.Platform,
		Key:          key.Key,
		SourceCommit: key.Commit,
		PatchDigest:  key.PatchDigest,
		Archive:      archivePath,
		Manifest:     filepath.Join(dir, appliance.VPPBundleManifestName),
		SourcesDir:   filepath.Join(dir, appliance.VPPBundleSourcesDir),
		ArchiveBytes: info.Size(),
		UnpackBytes:  unpacked,
		ProofVariant: BundleWithout0107Variant,
	}, nil
}

func reportForBundle(entry appliance.VPPBundleEntry, cached bool) (BundleReport, error) {
	info, err := os.Stat(entry.ArchivePath)
	if err != nil {
		return BundleReport{}, err
	}
	manifest, err := programbundle.ValidateArchive(entry.ArchivePath)
	if err != nil {
		return BundleReport{}, err
	}
	var unpacked int64
	for _, f := range manifest.Files {
		unpacked += f.Size
	}
	return BundleReport{
		Cached:       cached,
		Version:      entry.Key.Version,
		Arch:         entry.Key.Arch,
		Platform:     entry.Key.Platform,
		Key:          entry.Key.Key,
		SourceCommit: entry.Key.Commit,
		PatchDigest:  entry.Key.PatchDigest,
		Archive:      entry.ArchivePath,
		Manifest:     entry.ManifestPath,
		SourcesDir:   entry.SourcesDir,
		ArchiveBytes: info.Size(),
		UnpackBytes:  unpacked,
	}, nil
}

func stageBundleDockerContext(root string) (string, error) {
	patchDir := apiPatchesDir(root)
	patches, err := apiBaselinePatchNames(root)
	if err != nil {
		return "", err
	}
	ctxDir, err := os.MkdirTemp("", "ze-vpp-bundle-ctx-")
	if err != nil {
		return "", err
	}
	files := append([]string{"Dockerfile.bundle", "bundle-plugins.txt", "LICENSE"}, patches...)
	for _, rel := range files {
		data, readErr := os.ReadFile(filepath.Join(patchDir, rel)) //nolint:gosec // G304: path joins fixed patch dir with enumerated filenames.
		if readErr != nil {
			_ = os.RemoveAll(ctxDir) //nolint:errcheck // cleanup on error
			return "", readErr
		}
		dst := filepath.Join(ctxDir, rel)
		if mkErr := os.MkdirAll(filepath.Dir(dst), 0o750); mkErr != nil {
			_ = os.RemoveAll(ctxDir) //nolint:errcheck // cleanup on error
			return "", mkErr
		}
		if writeErr := os.WriteFile(dst, data, 0o600); writeErr != nil {
			_ = os.RemoveAll(ctxDir) //nolint:errcheck // cleanup on error
			return "", writeErr
		}
	}
	return ctxDir, nil
}

func answerBundle(args leaction.Arguments) (any, int) {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	arch := args.One(archKeyword)
	platform := args.One(platformKeyword)
	variantName := args.One(variantKeyword)
	variant, err := parseBundleVariant(variantName)
	if err != nil {
		leaction.ReportError(err)
		return nil, 2
	}
	retryCommand := appliance.VPPBundleBuildCommand(arch, platform)
	if args.Has(variantKeyword) {
		retryCommand += " " + variantKeyword + " " + variantName
	}

	root, err := lepath.Root()
	if err != nil {
		leaction.ReportError(opererr.Wrap(err, "the VPP bundle build cannot find the Ze checkout",
			"The source pin and Dockerfile.bundle cannot be located. Change to the checkout containing go.mod and run the build there.",
			retryCommand))
		return nil, 1
	}
	report, err := buildBundleForVariant(ctx, root, arch, platform, variant, newBundleBuilder())
	if err != nil {
		if oe, ok := errors.AsType[*opererr.Error](err); ok {
			leaction.ReportError(oe)
		} else {
			leaction.ReportError(opererr.Wrap(err, "the self-contained VPP bundle could not be built",
				"Check the Docker output and repair the reported source, patch, DPDK or archive failure before retrying.",
				retryCommand))
		}
		return nil, 1
	}
	return report, 0
}
