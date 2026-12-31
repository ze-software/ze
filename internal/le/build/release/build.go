// Design: docs/architecture/appliance/release-build.md -- release build and unsigned CI rebuild orchestration.
// Related: gate.go -- pre-build gate checks; archive.go -- deterministic archive assembly; checksums.go -- SHA-256 manifest.
package buildrelease

import (
	"archive/tar"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/appliance"
	"github.com/ze-software/ze/internal/core/installlayout"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	buildcompile "github.com/ze-software/ze/internal/le/build/compile"
	gotoolchain "github.com/ze-software/ze/internal/le/go/toolchain"
)

const (
	// HashListFile is the deterministic SHA-256 JSON manifest emitted by
	// `le build release rebuild` for CI artifact comparison (AC-27).
	HashListFile = "hashes.json"

	artifactKindArchive    = "archive"
	artifactKindSBOM       = "sbom"
	gitArchiveVerifyPrefix = "git archive --format=tar "
)

// BinarySBOMName returns the canonical SPDX 2.3 SBOM filename
// ("ze_<T>_<os>_<arch>.spdx.json") for tag and target.
func BinarySBOMName(tag string, target Target) string {
	var tb textbuf.Buffer
	tb.Reset()
	return tb.Str("ze_").Str(tag).Byte('_').Str(target.OS).Byte('_').Str(target.Arch).Str(".spdx.json").String()
}

// ArtifactRecord describes one artifact written into the release output directory.
type ArtifactRecord struct {
	Name   string `json:"name"`
	Kind   string `json:"kind"`
	OS     string `json:"os,omitempty"`
	Arch   string `json:"arch,omitempty"`
	SHA256 string `json:"sha256"`
}

// HashList records the tag, commit, Go version, optional CI run ID, and
// SHA-256 of every unsigned artifact produced by `le build release rebuild`.
type HashList struct {
	Tag       string            `json:"tag"`
	Commit    string            `json:"commit"`
	GoVersion string            `json:"go-version"`
	RunID     string            `json:"run-id,omitempty"`
	Hashes    map[string]string `json:"hashes"`
}

// BuildResult is the structured answer of `le build release build` and `rebuild`.
type BuildResult struct {
	Tag                string           `json:"tag"`
	Commit             string           `json:"commit"`
	BuildDate          string           `json:"build-date"`
	OutputDir          string           `json:"output-dir"`
	Checksums          string           `json:"checksums,omitempty"`
	ChecksumsSig       string           `json:"checksums-sig,omitempty"`
	ReleaseManifest    string           `json:"release-manifest,omitempty"`
	ReleaseManifestSig string           `json:"release-manifest-sig,omitempty"`
	SHA256SUMS         string           `json:"sha256sums,omitempty"`
	SHA256SUMSSig      string           `json:"sha256sums-sig,omitempty"`
	HashListPath       string           `json:"hash-list,omitempty"`
	Artifacts          []ArtifactRecord `json:"artifacts"`
}

// PostArchiveContext carries build inputs to Phase 9/10 post-archive hooks
// (packages, formula, changelog, signatures) before checksums are finalized.
type PostArchiveContext struct {
	RepoRoot  string
	SrcDir    string
	OutputDir string
	Meta      TagMetadata
	Targets   []Target
	Binaries  map[string]string
	Artifacts []ArtifactRecord
}

// PostArchiveHook produces additional release artifacts after archives have
// been assembled and returns the newly written ArtifactRecords.
type PostArchiveHook func(ctx context.Context, pctx *PostArchiveContext) ([]ArtifactRecord, error)

// BuildOptions configures one release build or unsigned CI rebuild.
type BuildOptions struct {
	RepoRoot     string
	Repo         string
	Tag          string
	OutputDir    string
	Targets      []string
	RunID        string
	GateDeps     GateDeps
	GPGSigner    GPGSigner
	UpdateSigner UpdateSigner
	// VPPBundlePin replaces the pin committed in the tag. Only tests set it:
	// both actions leave it nil, which reads VPPBundlePinFile from the tag.
	VPPBundlePin        *VPPBundlePin
	VPPFetcher          VPPAssetFetcher
	ExtractArchive      func(ctx context.Context, repoRoot, tag, destDir string) error
	BuildBinary         func(ctx context.Context, srcDir string, meta TagMetadata, target Target, outputPath string) error
	GenerateCompletions func(ctx context.Context, srcDir string, meta TagMetadata, hostBinary string) (PackageCompletions, error)
	WriteSBOM           func(binaryPath, outPath, version string, createdAt time.Time) (string, error)
	PostArchiveHooks    []PostArchiveHook
}

// Build runs the full local release build pipeline for a signed CalVer tag:
// validates requested targets (AC-2), enforces every AC-8 pre-build gate,
// verifies signing keys are reachable (R-10), extracts a clean git archive of
// the tag, cross-compiles each target under reproducible flags, assembles
// deterministic archives and Linux binary SBOMs (AC-12, AC-13, AC-56), emits
// signed SSHSIG update statements (AC-57), writes checksums.txt,
// release-manifest.json, and SHA256SUMS with detached .asc signatures (AC-18),
// and verifies the closed release envelope.
func Build(ctx context.Context, opts *BuildOptions) (BuildResult, error) {
	if opts == nil {
		return BuildResult{}, opererr.New(
			"release build options are nil",
			"A release build requires repository, tag, and target configuration.",
			targetsCommand,
		)
	}
	targets, err := resolveRequestedTargets(opts.Targets)
	if err != nil {
		return BuildResult{}, err
	}
	outputDir := resolveOutputDir(opts.RepoRoot, opts.Tag, opts.OutputDir)
	meta, err := CheckReleaseGate(ctx, opts.RepoRoot, opts.Tag, outputDir, opts.GateDeps)
	if err != nil {
		return BuildResult{}, err
	}

	gpgSigner := opts.GPGSigner
	if gpgSigner == nil {
		gpgSigner = NewExecGPGSigner("")
	}
	if err := gpgSigner.CheckSigningKey(ctx); err != nil {
		return BuildResult{}, err
	}

	updateSigner := opts.UpdateSigner
	if updateSigner == nil {
		updateSigner = NewSSHAgentUpdateSigner("", nil)
	}
	if _, err := updateSigner.CheckKey(ctx); err != nil {
		return BuildResult{}, err
	}

	artifacts, err := buildArtifacts(ctx, opts, meta, targets, outputDir, gpgSigner)
	if err != nil {
		return BuildResult{}, err
	}

	updateArtifacts, err := EmitUpdateStatements(ctx, &UpdateStatementOptions{
		Tag:        meta.Tag,
		CommitTime: meta.CommitTime,
		OutputDir:  outputDir,
		Targets:    targets,
		Signer:     updateSigner,
	})
	if err != nil {
		return BuildResult{}, err
	}
	artifacts = append(artifacts, updateArtifacts...)

	checksumsPath, manifestPath, sha256SumsPath, err := writeReleaseEnvelopeFiles(outputDir, meta, artifacts)
	if err != nil {
		return BuildResult{}, err
	}
	checksumsSigPath, err := SignChecksums(ctx, gpgSigner, checksumsPath)
	if err != nil {
		return BuildResult{}, err
	}
	manifestSigPath := filepath.Join(outputDir, ReleaseManifestSigFile)
	if err := SignDetachedASCII(ctx, gpgSigner, manifestPath, manifestSigPath); err != nil {
		return BuildResult{}, err
	}
	sha256SumsSigPath := filepath.Join(outputDir, SHA256SUMSSigFile)
	if err := SignDetachedASCII(ctx, gpgSigner, sha256SumsPath, sha256SumsSigPath); err != nil {
		return BuildResult{}, err
	}
	if err := VerifyReleaseEnvelope(outputDir); err != nil {
		return BuildResult{}, err
	}

	return BuildResult{
		Tag:                meta.Tag,
		Commit:             meta.Commit,
		BuildDate:          meta.CommitTime.Format(time.RFC3339),
		OutputDir:          outputDir,
		Checksums:          checksumsPath,
		ChecksumsSig:       checksumsSigPath,
		ReleaseManifest:    manifestPath,
		ReleaseManifestSig: manifestSigPath,
		SHA256SUMS:         sha256SumsPath,
		SHA256SUMSSig:      sha256SumsSigPath,
		Artifacts:          artifacts,
	}, nil
}

// Rebuild runs the unsigned deterministic rebuild used by CI (AC-27):
// validates requested targets, resolves tag metadata without requiring a
// maintainer GPG keyring or gh auth, builds every artifact from a git archive
// of the tag, writes checksums.txt, release-manifest.json, SHA256SUMS, and
// hashes.json, and verifies the closed release envelope.
func Rebuild(ctx context.Context, opts *BuildOptions) (BuildResult, error) {
	if opts == nil {
		return BuildResult{}, opererr.New(
			"release rebuild options are nil",
			"A release rebuild requires repository, tag, and target configuration.",
			targetsCommand,
		)
	}
	targets, err := resolveRequestedTargets(opts.Targets)
	if err != nil {
		return BuildResult{}, err
	}
	outputDir := resolveOutputDir(opts.RepoRoot, opts.Tag, opts.OutputDir)
	if err := CheckOutputDir(outputDir); err != nil {
		return BuildResult{}, err
	}
	meta, err := ResolveTagMetadata(ctx, opts.RepoRoot, opts.Tag, opts.GateDeps)
	if err != nil {
		return BuildResult{}, err
	}
	artifacts, err := buildArtifacts(ctx, opts, meta, targets, outputDir, nil)
	if err != nil {
		return BuildResult{}, err
	}
	checksumsPath, manifestPath, sha256SumsPath, err := writeReleaseEnvelopeFiles(outputDir, meta, artifacts)
	if err != nil {
		return BuildResult{}, err
	}

	hashMap := make(map[string]string, len(artifacts))
	for _, art := range artifacts {
		if strings.HasSuffix(art.Name, rpmFileSuffix) {
			sum, hashErr := HashRPMFileWithoutSignatureHeader(filepath.Join(outputDir, art.Name))
			if hashErr != nil {
				return BuildResult{}, hashErr
			}
			hashMap[art.Name] = sum
			continue
		}
		hashMap[art.Name] = art.SHA256
	}
	hashList := HashList{
		Tag:       meta.Tag,
		Commit:    meta.CommitFull,
		GoVersion: runtime.Version(),
		RunID:     opts.RunID,
		Hashes:    hashMap,
	}
	hashListPath := filepath.Join(outputDir, HashListFile)
	if err := writeHashList(hashListPath, &hashList); err != nil {
		return BuildResult{}, err
	}
	if err := VerifyReleaseEnvelope(outputDir); err != nil {
		return BuildResult{}, err
	}

	return BuildResult{
		Tag:             meta.Tag,
		Commit:          meta.Commit,
		BuildDate:       meta.CommitTime.Format(time.RFC3339),
		OutputDir:       outputDir,
		Checksums:       checksumsPath,
		ReleaseManifest: manifestPath,
		SHA256SUMS:      sha256SumsPath,
		HashListPath:    hashListPath,
		Artifacts:       artifacts,
	}, nil
}

func writeReleaseEnvelopeFiles(
	outputDir string,
	meta TagMetadata,
	artifacts []ArtifactRecord,
) (checksumsPath, manifestPath, sha256SumsPath string, err error) {
	names := artifactNames(artifacts)
	checksumsPath, err = WriteChecksums(outputDir, names)
	if err != nil {
		return "", "", "", err
	}
	manifestPath, err = WriteReleaseManifest(outputDir, meta, artifacts)
	if err != nil {
		return "", "", "", err
	}
	sha256SumsPath, err = WriteSHA256SUMS(outputDir, names)
	if err != nil {
		return "", "", "", err
	}
	return checksumsPath, manifestPath, sha256SumsPath, nil
}

func resolveOutputDir(repoRoot, tag, explicit string) string {
	if explicit != "" {
		return explicit
	}
	return filepath.Join(repoRoot, "dist", tag)
}

func resolveRequestedTargets(requested []string) ([]Target, error) {
	if len(requested) == 0 {
		return SupportedTargets(), nil
	}
	seen := make(map[string]bool, len(requested))
	resolved := make([]Target, 0, len(requested))
	for _, spec := range requested {
		goos, goarch, ok := strings.Cut(spec, "/")
		if !ok {
			return nil, opererr.New(
				"invalid release target "+spec+": expected os/arch form",
				"Target selectors must specify both OS and architecture separated by a slash (for example linux/amd64).",
				targetsCommand,
			)
		}
		target, err := LookupTarget(goos, goarch)
		if err != nil {
			return nil, err
		}
		pair := target.Pair()
		if seen[pair] {
			continue
		}
		seen[pair] = true
		resolved = append(resolved, target)
	}
	return resolved, nil
}

func buildArtifacts(
	ctx context.Context,
	opts *BuildOptions,
	meta TagMetadata,
	targets []Target,
	outputDir string,
	rpmSigner GPGSigner,
) ([]ArtifactRecord, error) {
	workDir, err := os.MkdirTemp("", "ze-release-*")
	if err != nil {
		return nil, opererr.Wrap(
			err,
			"cannot create temporary release workspace",
			"Release builds extract the tagged commit into a clean temporary directory before compiling.",
			"check TMPDIR space and permissions",
		)
	}
	defer os.RemoveAll(workDir) //nolint:errcheck // temporary build workspace

	srcDir := filepath.Join(workDir, "src")
	if err := os.MkdirAll(srcDir, 0o750); err != nil {
		return nil, err
	}
	extractFn := opts.ExtractArchive
	if extractFn == nil {
		extractFn = ExtractGitArchive
	}
	if err := extractFn(ctx, opts.RepoRoot, meta.Tag, srcDir); err != nil {
		return nil, err
	}

	// Refuse a Linux target without VPP here, before any target compiles.
	// A release with no Linux target needs no pin.
	vppPin := opts.VPPBundlePin
	if hasLinuxTarget(targets) {
		if vppPin == nil {
			vppPin, err = loadVPPBundlePin(srcDir, targets)
			if err != nil {
				return nil, err
			}
		}
	}

	licenseBytes, err := readTaggedFile(srcDir, "LICENSE")
	if err != nil {
		return nil, err
	}
	readmeBytes, err := readTaggedFile(srcDir, "README.md")
	if err != nil {
		return nil, err
	}
	modulesBytes, err := readOptionalTaggedFile(srcDir, filepath.Join("vendor", "modules.txt"))
	if err != nil {
		return nil, err
	}

	if err := os.MkdirAll(outputDir, 0o755); err != nil { //nolint:gosec // release output directory must be readable
		return nil, opererr.Wrap(
			err,
			"cannot create release output directory "+outputDir,
			"Release artifacts are written into this directory.",
			"check permissions on "+filepath.Dir(outputDir),
		)
	}

	buildFn := opts.BuildBinary
	if buildFn == nil {
		buildFn = func(bctx context.Context, sDir string, m TagMetadata, tgt Target, outPath string) error {
			return buildReleaseBinary(bctx, opts.RepoRoot, sDir, m, tgt, outPath)
		}
	}

	binRoot := filepath.Join(workDir, "bin")
	binaries := make(map[string]string, len(targets))
	hasVPPForTarget := make(map[string]bool, len(targets))
	archiveHashes := make(map[string]string, len(targets))
	artifacts := make([]ArtifactRecord, 0, len(targets)*4+2)

	sbomFn := opts.WriteSBOM
	if sbomFn == nil {
		sbomFn = appliance.WriteBinarySBOM
	}

	for i := range targets {
		target := targets[i]
		binName := installlayout.BinaryName
		if target.OS == osWindows {
			binName = "ze.exe"
		}
		var sub textbuf.Buffer
		sub.Str(target.OS).Byte('_').Str(target.Arch)
		binPath := filepath.Join(binRoot, sub.String(), binName)
		if err := os.MkdirAll(filepath.Dir(binPath), 0o750); err != nil {
			return nil, err
		}
		stagedVPP, stageErr := StageEmbeddedVPPBundle(ctx, srcDir, target, vppPin, opts.VPPFetcher)
		if stageErr != nil {
			return nil, stageErr
		}
		hasVPPForTarget[target.Pair()] = stagedVPP
		if opts.BuildBinary != nil {
			if err := buildFn(ctx, srcDir, meta, target, binPath); err != nil {
				return nil, err
			}
		} else {
			var extraTags []string
			if stagedVPP {
				extraTags = []string{VPPRuntimeBuildTag}
			}
			if err := buildReleaseBinaryWithTags(ctx, opts.RepoRoot, srcDir, meta, target, binPath, extraTags); err != nil {
				return nil, err
			}
		}
		if stagedVPP {
			if cleanErr := CleanStagedEmbeddedVPPBundle(srcDir); cleanErr != nil {
				return nil, cleanErr
			}
		}
		binaries[target.Pair()] = binPath
	}

	var completions PackageCompletions
	if hasLinuxTarget(targets) {
		hostPair := runtime.GOOS + "/" + runtime.GOARCH
		hostBinary, ok := binaries[hostPair]
		if !ok {
			hostTarget, err := hostCompletionTarget()
			if err != nil {
				return nil, err
			}
			hostBinary = filepath.Join(binRoot, "host", installlayout.BinaryName)
			if err := os.MkdirAll(filepath.Dir(hostBinary), 0o750); err != nil {
				return nil, err
			}
			if err := buildFn(ctx, srcDir, meta, hostTarget, hostBinary); err != nil {
				return nil, err
			}
		}
		completionFn := opts.GenerateCompletions
		if completionFn == nil {
			completionFn = GeneratePackageCompletions
		}
		var err error
		completions, err = completionFn(ctx, srcDir, meta, hostBinary)
		if err != nil {
			return nil, err
		}
		if err := ValidatePackageCompletions(completions); err != nil {
			return nil, err
		}
	}

	for i := range targets {
		target := targets[i]
		binPath := binaries[target.Pair()]

		archiveFile := ArchiveName(meta.Tag, target)
		archivePath := filepath.Join(outputDir, archiveFile)
		input := ArchiveInput{
			Tag:        meta.Tag,
			Target:     target,
			BinaryPath: binPath,
			License:    licenseBytes,
			Readme:     readmeBytes,
			Launcher:   installlayout.LauncherScript,
			CommitTime: meta.CommitTime,
		}
		if err := WriteArchive(archivePath, &input); err != nil {
			return nil, err
		}
		sum, err := FileSHA256(archivePath)
		if err != nil {
			return nil, err
		}
		archiveHashes[archiveFile] = sum
		artifacts = append(artifacts, ArtifactRecord{
			Name:   archiveFile,
			Kind:   artifactKindArchive,
			OS:     target.OS,
			Arch:   target.Arch,
			SHA256: sum,
		})

		if target.OS == osLinux {
			var vppLicenses []VPPComponentLicense
			if vppPin != nil {
				vppLicenses = vppPin.Licenses
			}
			pkgOpts := PackageOptions{
				Tag:         meta.Tag,
				Target:      target,
				BinaryPath:  binPath,
				License:     licenseBytes,
				Readme:      readmeBytes,
				ModulesTxt:  modulesBytes,
				Launcher:    installlayout.LauncherScript,
				Completions: completions,
				CommitTime:  meta.CommitTime,
				GPGSigner:   rpmSigner,
				IncludeVPP:  hasVPPForTarget[target.Pair()],
				VPPLicenses: vppLicenses,
			}
			debFile := DebName(meta.Tag, target)
			debPath := filepath.Join(outputDir, debFile)
			if err := WriteDebPackage(debPath, &pkgOpts); err != nil {
				return nil, err
			}
			debSum, err := FileSHA256(debPath)
			if err != nil {
				return nil, err
			}
			artifacts = append(artifacts, ArtifactRecord{
				Name:   debFile,
				Kind:   artifactKindDeb,
				OS:     target.OS,
				Arch:   target.Arch,
				SHA256: debSum,
			})

			rpmFile := RPMName(meta.Tag, target)
			rpmPath := filepath.Join(outputDir, rpmFile)
			if err := WriteRPMPackage(ctx, rpmPath, &pkgOpts); err != nil {
				return nil, err
			}
			rpmSum, err := FileSHA256(rpmPath)
			if err != nil {
				return nil, err
			}
			artifacts = append(artifacts, ArtifactRecord{
				Name:   rpmFile,
				Kind:   artifactKindRPM,
				OS:     target.OS,
				Arch:   target.Arch,
				SHA256: rpmSum,
			})

			sbomFile := BinarySBOMName(meta.Tag, target)
			sbomPath := filepath.Join(outputDir, sbomFile)
			sbomSum, err := sbomFn(binPath, sbomPath, meta.Tag, meta.CommitTime)
			if err != nil {
				return nil, err
			}
			artifacts = append(artifacts, ArtifactRecord{
				Name:   sbomFile,
				Kind:   artifactKindSBOM,
				OS:     target.OS,
				Arch:   target.Arch,
				SHA256: sbomSum,
			})
		}
	}

	if hasHomebrewTarget(targets) {
		formulaPath := filepath.Join(outputDir, FormulaFile)
		if err := WriteFormula(formulaPath, &FormulaOptions{
			Tag:     meta.Tag,
			Repo:    opts.Repo,
			Targets: targets,
			Hashes:  archiveHashes,
		}); err != nil {
			return nil, err
		}
		formulaSum, err := FileSHA256(formulaPath)
		if err != nil {
			return nil, err
		}
		artifacts = append(artifacts, ArtifactRecord{
			Name:   FormulaFile,
			Kind:   artifactKindFormula,
			SHA256: formulaSum,
		})
	}

	changelogBody, err := GenerateChangelog(ctx, &ChangelogOptions{
		RepoRoot: opts.RepoRoot,
		Tag:      meta.Tag,
	})
	if err != nil {
		return nil, err
	}
	changelogPath := filepath.Join(outputDir, ChangelogFile)
	if err := WriteChangelog(changelogPath, changelogBody); err != nil {
		return nil, err
	}
	changelogSum, err := FileSHA256(changelogPath)
	if err != nil {
		return nil, err
	}
	artifacts = append(artifacts, ArtifactRecord{
		Name:   ChangelogFile,
		Kind:   artifactKindChangelog,
		SHA256: changelogSum,
	})

	if vppPin != nil {
		sourceArtifacts, err := CopyPinnedVPPSources(ctx, outputDir, vppPin, opts.VPPFetcher)
		if err != nil {
			return nil, err
		}
		artifacts = append(artifacts, sourceArtifacts...)
	}

	for _, hook := range opts.PostArchiveHooks {
		if hook == nil {
			continue
		}
		pctx := PostArchiveContext{
			RepoRoot:  opts.RepoRoot,
			SrcDir:    srcDir,
			OutputDir: outputDir,
			Meta:      meta,
			Targets:   targets,
			Binaries:  binaries,
			Artifacts: artifacts,
		}
		extra, err := hook(ctx, &pctx)
		if err != nil {
			return nil, err
		}
		artifacts = append(artifacts, extra...)
	}

	return artifacts, nil
}

func hasHomebrewTarget(targets []Target) bool {
	for i := range targets {
		if !targets[i].Supported {
			continue
		}
		if targets[i].OS == osDarwin {
			return true
		}
		if targets[i].OS == osLinux {
			return true
		}
	}
	return false
}

func readTaggedFile(srcDir, name string) ([]byte, error) {
	path := filepath.Join(srcDir, name)
	data, err := os.ReadFile(path) //nolint:gosec // fixed repository filename inside extracted git archive
	if err != nil {
		return nil, opererr.Wrap(
			err,
			"cannot read "+name+" from extracted release tree",
			"Every release archive includes "+name+" from the tagged commit.",
			"verify "+name+" is committed in the release tag",
		)
	}
	return data, nil
}

func readOptionalTaggedFile(srcDir, name string) ([]byte, error) {
	path := filepath.Join(srcDir, name)
	if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	return os.ReadFile(path) //nolint:gosec // fixed repository filename inside extracted git archive
}

func buildReleaseBinary(
	ctx context.Context,
	repoRoot, srcDir string,
	meta TagMetadata,
	target Target,
	outputPath string,
) error {
	return buildReleaseBinaryWithTags(ctx, repoRoot, srcDir, meta, target, outputPath, nil)
}

func buildReleaseBinaryWithTags(
	ctx context.Context,
	repoRoot, srcDir string,
	meta TagMetadata,
	target Target,
	outputPath string,
	extraTags []string,
) error {
	tc, err := gotoolchain.NewRelease(srcDir, meta.Tag, meta.CommitFull, meta.CommitTime.Format(time.RFC3339))
	if err != nil {
		return err
	}
	compileTarget := buildcompile.ReleaseTarget{
		GOOS:      target.OS,
		GOARCH:    target.Arch,
		GOAMD64:   target.GOAMD64,
		GOARM:     target.GOARM,
		GOARM64:   target.GOARM64,
		GO386:     target.GO386,
		CacheRoot: repoRoot,
		ExtraTags: extraTags,
	}
	_, err = buildcompile.BuildRelease(ctx, srcDir, tc, compileTarget, outputPath)
	return err
}

func artifactNames(artifacts []ArtifactRecord) []string {
	names := make([]string, 0, len(artifacts))
	for _, art := range artifacts {
		names = append(names, art.Name)
	}
	return names
}

func writeHashList(destPath string, list *HashList) error {
	body, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return err
	}
	body = append(body, '\n')
	return writeFileAtomically(destPath, func(w io.Writer) error {
		_, writeErr := w.Write(body)
		return writeErr
	})
}

// ExtractGitArchive exports the exact committed tree of tag from repoRoot via
// `git archive --format=tar <tag>` into destDir so no untracked or modified
// working-tree files can enter a release build (AC-11). destDir MUST exist.
// extractTarStream confines every write to destDir on disk, symlinks included,
// and refuses an archive whose symlinks lead outside it.
func ExtractGitArchive(ctx context.Context, repoRoot, tag, destDir string) error {
	cleanDest, err := filepath.Abs(destDir)
	if err != nil {
		return err
	}
	cmd := exec.CommandContext(ctx, gitProgram, "-C", repoRoot, "archive", "--format=tar", tag) //nolint:gosec // fixed git subcommand with validated tag
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return opererr.Wrap(
			err,
			"cannot start git archive for tag "+tag,
			"Release builds export the tagged commit via git archive to exclude untracked files.",
			gitArchiveVerifyPrefix+tag+" > /dev/null",
		)
	}

	extractErr := extractTarStream(stdout, cleanDest)
	if extractErr != nil {
		// A refused entry stops the read mid-archive. git then blocks writing
		// the rest into the full pipe and never exits, so Wait would hang:
		// drain it, and report the extraction error.
		if _, drainErr := io.Copy(io.Discard, stdout); drainErr != nil {
			extractErr = errors.Join(extractErr, drainErr)
		}
	}
	waitErr := cmd.Wait()
	if extractErr != nil {
		return opererr.Wrap(
			extractErr,
			"cannot extract git archive for tag "+tag,
			"Release builds require a clean extracted copy of the tagged commit.",
			gitArchiveVerifyPrefix+tag+" > /dev/null",
		)
	}
	if waitErr != nil {
		msg := strings.TrimSpace(stderr.String())
		cause := waitErr
		if msg != "" {
			cause = errors.New(msg)
		}
		return opererr.Wrap(
			cause,
			"git archive failed for tag "+tag,
			"Release builds require exporting the tagged commit via git archive.",
			gitArchiveVerifyPrefix+tag+" > /dev/null",
		)
	}
	return nil
}

// extractedSymlink is one symlink entry extractIntoRoot created, kept until the
// whole archive is on disk so its target is resolved against the final tree.
type extractedSymlink struct {
	name   string
	target string
}

// extractTarStream unpacks a tar stream into the existing directory cleanDest.
//
// Every create goes through an os.Root opened on cleanDest. The Root resolves
// a path one component at a time from its handle on the directory, following
// symlinks on disk, and refuses a path that leaves it, through a symlink an
// earlier entry wrote included: no write lands outside cleanDest. A Root does
// not judge the target a symlink records, and the build that reads the tree
// afterwards follows links through plain paths, so once the last entry is
// written every symlink is resolved through the Root and one that leads
// outside cleanDest refuses the archive. A link whose target is absent from
// the extracted tree is kept, because git tracks dangling links (the release
// tree holds some), unless its target climbs with ".." after a name: the Root
// stops at the missing name, so it cannot judge that climb.
func extractTarStream(r io.Reader, cleanDest string) error {
	root, err := os.OpenRoot(cleanDest)
	if err != nil {
		return err
	}
	extractErr := extractIntoRoot(tar.NewReader(r), root)
	closeErr := root.Close()
	if extractErr != nil {
		return extractErr
	}
	return closeErr
}

// extractIntoRoot writes every entry of tr beneath root, then refuses the
// archive when one of its symlinks resolves outside root. A refused entry is
// named, followed by the Root's own error, which says "path escapes from
// parent" when the path leaves root.
func extractIntoRoot(tr *tar.Reader, root *os.Root) error {
	var links []extractedSymlink
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return checkSymlinksStayInRoot(root, links)
		}
		if err != nil {
			return err
		}
		name := filepath.Clean(filepath.FromSlash(hdr.Name))
		if err := extractEntry(root, tr, hdr, name); err != nil {
			return fmt.Errorf("git archive entry %s: %w", hdr.Name, err)
		}
		if hdr.Typeflag == tar.TypeSymlink {
			links = append(links, extractedSymlink{name: name, target: hdr.Linkname})
		}
	}
}

// extractEntry writes the entry hdr describes at name beneath root.
func extractEntry(root *os.Root, tr *tar.Reader, hdr *tar.Header, name string) error {
	switch hdr.Typeflag {
	case tar.TypeXGlobalHeader, tar.TypeXHeader:
		// A pax header carries metadata (git archive writes the commit id as
		// a global one), never a file to extract.
		return nil
	case tar.TypeDir:
		return root.MkdirAll(name, 0o750)
	case tar.TypeReg:
		return extractRegularFile(root, tr, name, hdr.FileInfo().Mode().Perm())
	case tar.TypeSymlink:
		return extractSymlink(root, name, hdr.Linkname)
	default:
		return errors.New("its tar type is neither a directory, a regular file nor a symlink, " +
			"the only entries a git tree holds")
	}
}

// extractRegularFile writes one regular file beneath root with the permission
// bits the archive records, creating its parent directories.
func extractRegularFile(root *os.Root, r io.Reader, name string, perm fs.FileMode) error {
	if err := root.MkdirAll(filepath.Dir(name), 0o750); err != nil {
		return err
	}
	file, err := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, perm)
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(file, r) //nolint:gosec // G110: git archive output is uncompressed; one file's size is its blob's in the tag
	closeErr := file.Close()
	if copyErr != nil {
		return copyErr
	}
	return closeErr
}

// extractSymlink creates the symlink name -> target beneath root, creating its
// parent directories. The target is not judged here: a later entry can change
// what it resolves to, so checkSymlinksStayInRoot judges it once the tree is
// complete.
func extractSymlink(root *os.Root, name, target string) error {
	if err := root.MkdirAll(filepath.Dir(name), 0o750); err != nil {
		return err
	}
	return root.Symlink(target, name)
}

// checkSymlinksStayInRoot resolves each extracted symlink through root, which
// follows a link only while it stays beneath root and refuses an absolute
// target. It runs after the last entry, because a later entry (a directory, or
// another symlink on the path) changes where an earlier link leads.
func checkSymlinksStayInRoot(root *os.Root, links []extractedSymlink) error {
	for _, link := range links {
		_, err := root.Stat(link.name)
		switch {
		case err == nil:
		case errors.Is(err, fs.ErrNotExist):
			// A dangling link: git tracks them. The Root judged every ".."
			// it reached, but it stopped at the missing name, so a ".." after
			// a name is still unjudged and could climb out once that name
			// exists.
			if climbsAfterName(link.target) {
				return errors.New("git archive symlink " + filepath.ToSlash(link.name) + " -> " + link.target +
					" names a path missing from the extracted tree and climbs with .. after a name," +
					" so where it leads cannot be checked")
			}
		default:
			return fmt.Errorf("git archive symlink target %q does not resolve inside the extracted tree: %w",
				link.target, err)
		}
	}
	return nil
}

// climbsAfterName reports whether the slash-separated symlink target holds a
// ".." component after a name component.
func climbsAfterName(target string) bool {
	named := false
	for part := range strings.SplitSeq(target, "/") {
		switch part {
		case "", ".":
		case "..":
			if named {
				return true
			}
		default:
			named = true
		}
	}
	return false
}
