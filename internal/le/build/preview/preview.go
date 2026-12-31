// Design: docs/contributing/preview-artifacts.md -- prepared, unpublished bundles.
package buildpreview

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"time"

	zeversion "github.com/ze-software/ze/internal/core/version"
	buildcompile "github.com/ze-software/ze/internal/le/build/compile"
	buildrelease "github.com/ze-software/ze/internal/le/build/release"
)

// A preview targets Linux only, on the two architectures Ze ships. The values
// are Go's GOOS and GOARCH names, which the OCI platform fields also use.
const (
	targetOS  = "linux"
	archAMD64 = "amd64"
	archARM64 = "arm64"
)

// kindArchive is a tar archive of the installed layout.
const kindArchive = "archive"

// Artifact is one independently checksummed, downloadable file. OS and Arch are
// empty for a file that belongs to no platform: the VPP pin and a source archive.
type Artifact struct {
	File   string `json:"file"`
	Kind   string `json:"kind"`
	OS     string `json:"os,omitempty"`
	Arch   string `json:"arch,omitempty"`
	SHA256 string `json:"sha256"`
}

// Manifest describes prepared files; it is never a publication receipt.
type Manifest struct {
	Schema    int        `json:"schema"`
	Channel   string     `json:"channel"`
	Published bool       `json:"published"`
	Version   string     `json:"version"`
	Source    Source     `json:"source"`
	Artifacts []Artifact `json:"artifacts"`
	Images    []Image    `json:"images,omitempty"`
}

type dependencies struct {
	now         func() time.Time
	source      func(context.Context, string) (Source, error)
	vpp         func(ctx context.Context, root, work string) (stagedVPP, error)
	build       func(context.Context, string, buildcompile.DaemonBuild) error
	inspect     func(string, string, Source, string) error
	completions func(context.Context, string, string, string, Source) (buildrelease.PackageCompletions, error)
	images      func(context.Context, string, string, string, Source) ([]Artifact, []Image, error)
}

func realDependencies() dependencies {
	return dependencies{
		now: time.Now, source: captureSource, vpp: stageVPP, build: buildcompile.BuildDaemon,
		inspect: inspectBinary, completions: previewCompletions, images: prepareImages,
	}
}

// nightlyPrefix opens every version the producer names.
const nightlyPrefix = "nightly-"

// previewVersion names a build nightly-YY.WW.DR: the release name of its UTC
// build day (docs/contributing/releasing.md) with index as its release digit,
// the build's digit within its UTC day, and -dirty when the tree had
// uncommitted changes. The caller chooses the digit: the nightly workflow
// passes the next digit the day has not used, one more than the highest digit
// its nightlies and release tags took (third_party/unkernel/nightly.py
// next-index). The commit is not part of the name: the binary
// carries it in its own stamp (main.commit), and the manifest's source
// identity holds the commit and the input digest. It refuses a build date
// that is not RFC 3339, and, with zeversion.DayRelease's error, an index
// outside 0-9 or a day no release name can carry.
func previewVersion(source Source, index int) (string, error) {
	built, err := time.Parse(time.RFC3339, source.BuildDate)
	if err != nil {
		return "", fmt.Errorf("preview build date %q is not an RFC 3339 time: %w", source.BuildDate, err)
	}
	day, err := zeversion.DayRelease(built, index)
	if err != nil {
		return "", err
	}
	name := nightlyPrefix + day.String()
	if source.Dirty {
		name += "-dirty"
	}
	return name, nil
}

// versionIndex reads the release digit back out of a version previewVersion
// named, so the checker can name the build again from its source identity
// and compare. It refuses a version without the nightly prefix or whose
// release name does not parse.
func versionIndex(name string) (int, error) {
	rest, found := strings.CutPrefix(name, nightlyPrefix)
	if !found {
		return 0, fmt.Errorf("preview version %q does not start with %q", name, nightlyPrefix)
	}
	release, _, _ := strings.Cut(rest, "-")
	parsed, err := zeversion.ParseRelease(release)
	if err != nil {
		return 0, err
	}
	return parsed.Index(), nil
}

// prepare owns a directory created exclusively for this request. A failed
// request removes only that directory; no existing output is overwritten.
// index is the release digit of the build day the version carries.
func prepare(ctx context.Context, root, output string, images bool, index int, deps dependencies) (manifest Manifest, err error) {
	// The caller chose a digit for the UTC build day. The commit can be
	// older, and reading the inputs can take us past midnight.
	start := deps.now().UTC()
	output, err = filepath.Abs(output)
	if err != nil {
		return manifest, err
	}
	if _, err := os.Lstat(output); !os.IsNotExist(err) {
		return manifest, fmt.Errorf("preview output must be a new directory: %s", output)
	}
	// The VPP pin comes before everything else: a preview without VPP is never
	// built, so a missing or stale pin costs no compilation.
	work, err := os.MkdirTemp("", "ze-preview-vpp-*")
	if err != nil {
		return manifest, err
	}
	defer func() { err = errors.Join(err, os.RemoveAll(work)) }()
	staged, err := deps.vpp(ctx, root, work)
	if err != nil {
		return manifest, err
	}
	source, err := deps.source(ctx, root)
	if err != nil {
		return manifest, err
	}
	if len(source.Commit) != 40 || len(source.Digest) != 64 {
		return manifest, fmt.Errorf("preview source identity is incomplete")
	}
	source.BuildDate = start.Format(time.RFC3339)
	version, err := previewVersion(source, index)
	if err != nil {
		return manifest, err
	}
	if err := os.MkdirAll(filepath.Dir(output), 0o755); err != nil { //nolint:gosec // G301: parent directories this call creates for the published bundle are world-readable, as a download location must be
		return manifest, err
	}
	if err := os.Mkdir(output, 0o755); err != nil { //nolint:gosec // G301: the bundle directory is a published download
		return manifest, err
	}
	complete := false
	defer func() {
		if !complete {
			err = joinCleanup(err, os.RemoveAll(output))
		}
	}()
	manifest = Manifest{Schema: 1, Channel: "preview", Published: false, Version: version, Source: source}
	for _, arch := range []string{archAMD64, archARM64} {
		name := binaryName(version, arch)
		binary := filepath.Join(output, name)
		if err := deps.build(ctx, root, buildcompile.DaemonBuild{
			Arch: arch, Overlay: staged.overlays[arch], Output: binary,
			Version: version, Commit: source.Commit, Date: source.BuildDate,
		}); err != nil {
			return manifest, err
		}
		if err := deps.inspect(binary, arch, source, version); err != nil {
			return manifest, err
		}
		archive := name + ".tar.gz"
		if err := writeArchive(root, binary, filepath.Join(output, archive), version, arch, source); err != nil {
			return manifest, err
		}
		for _, entry := range []struct{ name, kind string }{{name, "binary"}, {archive, kindArchive}} {
			sum, err := fileSum(filepath.Join(output, entry.name))
			if err != nil {
				return manifest, err
			}
			manifest.Artifacts = append(manifest.Artifacts, Artifact{File: entry.name, Kind: entry.kind, OS: targetOS, Arch: arch, SHA256: sum})
		}
	}
	completions, err := deps.completions(ctx, root, output, version, source)
	if err != nil {
		return manifest, err
	}
	if err := writeDebPackages(root, output, &manifest, completions, start, staged.pin.Licenses); err != nil {
		return manifest, err
	}
	if err := buildLabBinary(ctx, root, output, &manifest, deps); err != nil {
		return manifest, err
	}
	if err := writeVPPOffer(ctx, root, output, staged, &manifest); err != nil {
		return manifest, err
	}
	after, err := deps.source(ctx, root)
	if err != nil {
		return manifest, err
	}
	// Provenance records the starting checkout. A concurrent commit or our
	// output may move HEAD/status without changing any selected input.
	// Validate after the last compiler and packaging source read. Later image work
	// consumes completed outputs and checks its own staged runtime recipe.
	// Content identity, population, tags and toolchain MUST remain identical
	// here; the version and build date stay pinned to the original capture.
	after.Commit = source.Commit
	after.Dirty = source.Dirty
	after.BuildDate = source.BuildDate
	if !reflect.DeepEqual(source, after) {
		changed := "toolchain, tags or input digest"
		for index := range max(len(source.Inputs), len(after.Inputs)) {
			if index >= len(source.Inputs) {
				changed = after.Inputs[index].Path
				break
			}
			if index >= len(after.Inputs) {
				changed = source.Inputs[index].Path
				break
			}
			if source.Inputs[index] != after.Inputs[index] {
				changed = source.Inputs[index].Path
				if source.Inputs[index].Path != after.Inputs[index].Path {
					changed += " / " + after.Inputs[index].Path
				}
				break
			}
		}
		return manifest, fmt.Errorf("preview source inputs changed while preparing binaries, archives and packages (%s); resolve this change before preparing another bundle", changed)
	}
	if images {
		artifacts, records, err := deps.images(ctx, root, output, version, source)
		if err != nil {
			return manifest, err
		}
		manifest.Artifacts = append(manifest.Artifacts, artifacts...)
		manifest.Images = records
	}
	body, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return manifest, err
	}
	if err := os.WriteFile(filepath.Join(output, "manifest.json"), append(body, '\n'), 0o644); err != nil { //nolint:gosec // G306: the manifest is part of a published download
		return manifest, err
	}
	var sums strings.Builder
	for _, artifact := range manifest.Artifacts {
		fmt.Fprintf(&sums, "%s  %s\n", artifact.SHA256, artifact.File)
	}
	sum, err := fileSum(filepath.Join(output, "manifest.json"))
	if err != nil {
		return manifest, err
	}
	fmt.Fprintf(&sums, "%s  manifest.json\n", sum)
	if err := os.WriteFile(filepath.Join(output, "SHA256SUMS"), []byte(sums.String()), 0o644); err != nil { //nolint:gosec // G306: the checksum list is part of a published download
		return manifest, err
	}
	if _, err := check(output, deps.inspect); err != nil {
		return manifest, err
	}
	complete = true
	return manifest, nil
}

// labBinaryName names the router lab's binary of a preview.
func labBinaryName(version string) string { return binaryName(version, labArch) + "-lab" }

// buildLabBinary builds the daemon the website's router lab downloads into a
// visitor's browser. The guest there has no use for VPP, which would add its
// whole bundle to the download, so this binary leaves it out and says so.
func buildLabBinary(ctx context.Context, root, output string, manifest *Manifest, deps dependencies) error {
	source := manifest.Source.withoutVPP()
	name := labBinaryName(manifest.Version)
	binary := filepath.Join(output, name)
	if err := deps.build(ctx, root, buildcompile.DaemonBuild{
		Arch: labArch, Output: binary,
		Version: manifest.Version, Commit: source.Commit, Date: source.BuildDate,
	}); err != nil {
		return err
	}
	if err := deps.inspect(binary, labArch, source, manifest.Version); err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	sum, err := fileSum(binary)
	if err != nil {
		return err
	}
	manifest.Artifacts = append(manifest.Artifacts, Artifact{File: name, Kind: kindLabBinary, OS: targetOS, Arch: labArch, SHA256: sum})
	return nil
}

func joinCleanup(cause, cleanup error) error {
	if cleanup != nil {
		return fmt.Errorf("%w; remove incomplete preview: %w", cause, cleanup)
	}
	return cause
}
