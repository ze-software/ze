// Design: docs/contributing/preview-artifacts.md -- unsigned Linux packages.
package buildpreview

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/installlayout"
	buildcompile "github.com/ze-software/ze/internal/le/build/compile"
	buildrelease "github.com/ze-software/ze/internal/le/build/release"
	gotoolchain "github.com/ze-software/ze/internal/le/go/toolchain"
)

const modulesName = "vendor/modules.txt"

const debReadme = "Ze is an unsigned nightly preview. Run ze version to see the build identity.\n" +
	"The package installs ze.service. Review configuration and authentication before exposing management access.\n"

func binaryName(version, arch string) string {
	return "ze-" + version + "-linux-" + arch
}

// The package manager and launcher use a numeric release directory. The
// filename and the daemon retain the full nightly stamp, including -dirty.
func packageVersion(version string) string {
	return strings.TrimSuffix(strings.TrimPrefix(version, nightlyPrefix), "-dirty")
}

// Only the producer runs a locally built binary. Both packages use the
// same scripts. A macOS host needs a temporary native build to print them.
func previewCompletions(ctx context.Context, root, output, version string, source Source) (buildrelease.PackageCompletions, error) {
	host, err := buildrelease.LookupTarget(runtime.GOOS, runtime.GOARCH)
	if err != nil {
		return buildrelease.PackageCompletions{}, err
	}
	binary := filepath.Join(output, binaryName(version, host.Arch))
	if host.OS != targetOS {
		dir, err := os.MkdirTemp("", "ze-preview-completions-*")
		if err != nil {
			return buildrelease.PackageCompletions{}, err
		}
		defer os.RemoveAll(dir) //nolint:errcheck // disposable host binary outside the bundle
		binary = filepath.Join(dir, installlayout.BinaryName)
		tc, err := gotoolchain.New(root)
		if err != nil {
			return buildrelease.PackageCompletions{}, err
		}
		tc.Version, tc.Commit, tc.BuildDate = version, source.Commit, source.BuildDate
		target := buildcompile.ReleaseTarget{
			GOOS: host.OS, GOARCH: host.Arch, GOAMD64: host.GOAMD64, GOARM64: host.GOARM64, CacheRoot: root,
		}
		if _, err := buildcompile.BuildRelease(ctx, root, tc, target, binary); err != nil {
			return buildrelease.PackageCompletions{}, err
		}
	}
	return buildrelease.GeneratePackageCompletions(ctx, root, buildrelease.TagMetadata{}, binary)
}

func writeDebPackages(root, output string, manifest *Manifest, completions buildrelease.PackageCompletions, start time.Time, licenses []buildrelease.VPPComponentLicense) error {
	license, err := packageInput(root, licenseName, manifest.Source)
	if err != nil {
		return err
	}
	modules, err := packageInput(root, modulesName, manifest.Source)
	if err != nil {
		return err
	}
	for _, arch := range []string{archAMD64, archARM64} {
		target, err := buildrelease.LookupTarget(targetOS, arch)
		if err != nil {
			return err
		}
		name := binaryName(manifest.Version, arch)
		file := name + ".deb"
		dest := filepath.Join(output, file)
		if err := buildrelease.WriteDebPackage(dest, &buildrelease.PackageOptions{
			Tag: packageVersion(manifest.Version), Target: target, BinaryPath: filepath.Join(output, name),
			License: license, Readme: []byte(debReadme), ModulesTxt: modules,
			Launcher: installlayout.LauncherScript, Completions: completions, CommitTime: start,
			IncludeVPP: true, VPPLicenses: licenses,
		}); err != nil {
			return fmt.Errorf("%s: %w", file, err)
		}
		sum, err := fileSum(dest)
		if err != nil {
			return err
		}
		manifest.Artifacts = append(manifest.Artifacts, Artifact{File: file, Kind: "deb", OS: targetOS, Arch: arch, SHA256: sum})
	}
	return nil
}

// Bind the actual package inputs even if an edit is undone before recapture.
func packageInput(root, name string, source Source) ([]byte, error) {
	want, err := inputSum(source, name)
	if err != nil {
		return nil, err
	}
	body, err := os.ReadFile(filepath.Join(root, name)) //nolint:gosec // G304: fixed licence or module inventory under the checkout
	if err != nil {
		return nil, err
	}
	sum, err := readerSum(bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	if sum != want {
		return nil, fmt.Errorf("package input %s differs from captured source", name)
	}
	return body, nil
}
