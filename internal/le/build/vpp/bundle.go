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
	"syscall"
	"time"

	"github.com/ze-software/ze/internal/appliance"
	"github.com/ze-software/ze/internal/appliance/kernelbuilder"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/programbundle"
	"github.com/ze-software/ze/internal/le/interoplab"
	leaction "github.com/ze-software/ze/internal/le/le/action"
	lepath "github.com/ze-software/ze/internal/le/le/path"
)

const (
	archKeyword     = "arch"
	platformKeyword = "platform"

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
}

type bundleBuilder interface {
	BuildBundle(ctx context.Context, contextDir, stagingDir string, key appliance.VPPBundleKey) error
}

type dockerBundleBuilder struct {
	process interoplab.ProcessRunner
}

var newBundleBuilder = func() bundleBuilder {
	return dockerBundleBuilder{process: apiHostProcess{}}
}

func (b dockerBundleBuilder) BuildBundle(ctx context.Context, contextDir, stagingDir string, key appliance.VPPBundleKey) error {
	dockerfile := filepath.Join(contextDir, "Dockerfile.bundle")
	command := interoplab.ProcessCommand{
		Arguments: []string{
			interoplab.DockerExecutable, dockerBuildSubcommand,
			"--output", "type=local,dest=" + stagingDir,
			dockerBuildArgFlag, "VPP_COMMIT=" + key.Commit,
			dockerBuildArgFlag, "VPP_SHA256=" + key.SHA256,
			dockerBuildArgFlag, "VPP_PLATFORM=" + key.Platform,
			dockerBuildArgFlag, "VPP_PATCH_DIGEST=" + key.PatchDigest,
			"-f", dockerfile,
			contextDir,
		},
		Timeout: bundleBuildTimeout,
		Stdout:  os.Stderr,
		Stderr:  os.Stderr,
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

func buildBundle(ctx context.Context, root, arch, platform string, builder bundleBuilder) (BundleReport, error) {
	if err := ctx.Err(); err != nil {
		return BundleReport{}, err
	}
	key, err := appliance.VPPBundleCacheKey(root, arch, platform)
	if err != nil {
		return BundleReport{}, err
	}
	if hostArch := kernelbuilder.HostArch(); key.Arch != hostArch {
		return BundleReport{}, opererr.New(
			"the VPP bundle for "+key.Arch+" cannot be built on "+hostArch,
			"Ze builds each native C bundle on a host of the target architecture without CPU emulation",
			appliance.VPPBundleBuildCommand(hostArch, appliance.VPPBundlePlatformDefault),
		)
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
		return builder.BuildBundle(ctx, ctxDir, stagingDir, key)
	})
	if err != nil {
		return BundleReport{}, err
	}
	return reportForBundle(published, false)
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
	retryCommand := appliance.VPPBundleBuildCommand(arch, platform)

	root, err := lepath.Root()
	if err != nil {
		leaction.ReportError(opererr.Wrap(err, "the VPP bundle build cannot find the Ze checkout",
			"The source pin and Dockerfile.bundle cannot be located. Change to the checkout containing go.mod and run the build there.",
			retryCommand))
		return nil, 1
	}
	report, err := buildBundle(ctx, root, arch, platform, newBundleBuilder())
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
