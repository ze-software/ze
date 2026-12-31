// VALIDATES: both Linux targets ship the same daemon in a checksummed Debian package.
// PREVENTS: an absent, corrupt or mislabelled package passing the portable check.
package buildpreview

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/core/installlayout"
	buildrelease "github.com/ze-software/ze/internal/le/build/release"
)

const fixtureModules = "# example.org/library v1.2.3\n"

func fixtureModuleInput(t *testing.T, root string) Input {
	t.Helper()
	const path = "vendor/modules.txt"
	sum, err := fileSum(filepath.Join(root, path))
	if err != nil {
		t.Fatal(err)
	}
	return Input{Path: path, SHA256: sum}
}

func fixtureCompletions() buildrelease.PackageCompletions {
	return buildrelease.PackageCompletions{
		Bash: []byte("complete -F _ze ze\n"),
		Zsh:  []byte("#compdef ze\n"),
		Fish: []byte("complete -c ze\n"),
	}
}

func fixtureDebOptions(t *testing.T, out, arch string) buildrelease.PackageOptions {
	t.Helper()
	target, err := buildrelease.LookupTarget("linux", arch)
	if err != nil {
		t.Fatal(err)
	}
	return buildrelease.PackageOptions{
		Tag:         "26.46.30",
		Target:      target,
		BinaryPath:  filepath.Join(out, "ze-nightly-26.46.30-dirty-linux-"+arch),
		License:     []byte("GPL source license"),
		Readme:      []byte(debReadme),
		ModulesTxt:  []byte(fixtureModules),
		Launcher:    installlayout.LauncherScript,
		Completions: fixtureCompletions(),
		CommitTime:  time.Date(2026, time.November, 11, 0, 0, 0, 0, time.UTC),
		IncludeVPP:  true,
		VPPLicenses: fixturePinValue(t).Licenses,
	}
}

func TestPreviewDebMatchesReleaseWriter(t *testing.T) {
	root, deps := fixture(t)
	out := filepath.Join(t.TempDir(), "preview")
	manifest, err := prepare(t.Context(), root, out, false, 0, deps)
	if err != nil {
		t.Fatal(err)
	}
	checksums, err := os.ReadFile(filepath.Join(out, "SHA256SUMS"))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(string(checksums), "\n")
	for _, arch := range []string{"amd64", "arm64"} {
		opts := fixtureDebOptions(t, out, arch)
		name := filepath.Base(opts.BinaryPath) + ".deb"
		// Rebuild from the separately checked binary using the release writer.
		// This covers the launcher, install marker, unit and maintainer scripts.
		want := filepath.Join(t.TempDir(), name)
		if err := buildrelease.WriteDebPackage(want, &opts); err != nil {
			t.Fatal(err)
		}
		sum, err := fileSum(want)
		if err != nil {
			t.Fatal(err)
		}
		entry := Artifact{File: name, Kind: "deb", OS: "linux", Arch: arch, SHA256: sum}
		if !slices.Contains(manifest.Artifacts, entry) {
			t.Errorf("missing or different package in manifest, want %+v", entry)
		}
		if !slices.Contains(lines, sum+"  "+name) {
			t.Errorf("missing or different checksum for %s", name)
		}
		got, err := fileSum(filepath.Join(out, name))
		if err != nil {
			t.Fatal(err)
		}
		if got != sum {
			t.Errorf("%s SHA256 = %s, want %s", name, got, sum)
		}
	}
}

// VALIDATES: a fresh manifest and checksum list cannot hide a broken or
// missing Debian package. Each replacement still has valid outer hashes.
// PREVENTS: checking only the declared kind, architecture or file digest.
func TestCheckRejectsRehashedDebChanges(t *testing.T) {
	for _, change := range []string{
		"missing", "duplicate", "architecture", "version", "binary", "license",
		"launcher", "readme", "truncated", "trailing", "no VPP files", "no VPP licences",
	} {
		t.Run(change, func(t *testing.T) {
			root, deps := fixture(t)
			out := filepath.Join(t.TempDir(), "preview")
			manifest, err := prepare(t.Context(), root, out, false, 0, deps)
			if err != nil {
				t.Fatal(err)
			}
			i := slices.IndexFunc(manifest.Artifacts, func(a Artifact) bool {
				return a.Kind == "deb" && a.Arch == "arm64"
			})
			if i < 0 {
				t.Fatal("arm64 package missing from original manifest")
			}
			artifact := &manifest.Artifacts[i]
			path := filepath.Join(out, artifact.File)
			switch change {
			case "missing":
				if err := os.Remove(path); err != nil {
					t.Fatal(err)
				}
				manifest.Artifacts = slices.Delete(manifest.Artifacts, i, i+1)
			case "duplicate":
				artifact.Arch = "amd64"
			default:
				alterDeb(t, out, path, change)
				artifact.SHA256, err = fileSum(path)
				if err != nil {
					t.Fatal(err)
				}
			}
			rewriteManifest(t, out, manifest)
			if _, err := check(out, deps.inspect); err == nil {
				t.Fatalf("accepted %s package after rewriting checksums", change)
			}
		})
	}
}

func alterDeb(t *testing.T, out, path, change string) {
	t.Helper()
	opts := fixtureDebOptions(t, out, "arm64")
	switch change {
	case "architecture":
		opts.Target = fixtureDebOptions(t, out, "amd64").Target
	case "version":
		opts.Tag = "26.46.31"
	case "binary":
		opts.BinaryPath = fixtureDebOptions(t, out, "amd64").BinaryPath
	case "license":
		opts.License = []byte("different licence")
	case "launcher":
		opts.Launcher = []byte("#!/bin/sh\nexit 1\n")
	case "no VPP files":
		opts.IncludeVPP = false
	case "no VPP licences":
		opts.VPPLicenses = nil
	case "readme":
		opts.Readme = []byte(archiveReadme)
	case "truncated":
		if err := os.Truncate(path, 128); err != nil {
			t.Fatal(err)
		}
		return
	case "trailing":
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Truncate(path, info.Size()+1); err != nil {
			t.Fatal(err)
		}
		return
	default:
		t.Fatalf("unknown package change %q", change)
	}
	if err := buildrelease.WriteDebPackage(path, &opts); err != nil {
		t.Fatal(err)
	}
}

// VALIDATES: the package copyright uses the captured module inventory.
// PREVENTS: shipping dependencies from a different checkout with valid sums.
func TestPreviewRejectsChangedDebModules(t *testing.T) {
	root, deps := fixture(t)
	put(t, root, "vendor/modules.txt", "# example.org/other v1.0.0\n")
	out := filepath.Join(t.TempDir(), "preview")
	_, err := prepare(t.Context(), root, out, false, 0, deps)
	if err == nil {
		t.Fatal("preview accepted a different vendor/modules.txt")
	}
	if !strings.Contains(err.Error(), "modules.txt") {
		t.Fatalf("refusal did not name the changed input: %v", err)
	}
	if _, err := os.Stat(out); !os.IsNotExist(err) {
		t.Fatalf("failed package preparation left a partial preview: %v", err)
	}
}

// VALIDATES: the portable checker compares the installed service files with
// the release writer's exact bytes, even when their names and modes match.
// PREVENTS: a modified systemd unit, account or directory policy passing.
func TestDebServiceFileContents(t *testing.T) {
	want := debDataFiles("26.46.30", "", "", fixturePinValue(t).Licenses)
	files := buildrelease.PackageServiceFilesWithVPP("26.46.30")
	for name, mode := range map[string]int64{
		"/usr/lib/systemd/system/ze.service":      0o644,
		"/usr/lib/sysusers.d/ze.conf":             0o644,
		"/usr/lib/tmpfiles.d/ze.conf":             0o644,
		"/usr/lib/tmpfiles.d/ze-package.conf":     0o644,
		"/usr/lib/systemd/system/ze-vpp@.service": 0o644,
		"/usr/lib/ze/vpp-cards":                   0o755,
	} {
		t.Run(strings.TrimPrefix(name, "/usr/lib/"), func(t *testing.T) {
			entry := "." + name
			checkFile := func(body []byte) error {
				t.Helper()
				path := writeLimitArchive(t, []limitArchiveEntry{{name: entry, body: body, mode: mode}}, 0)
				archive, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				return checkDebTar(bytes.NewReader(archive), map[string]debFile{entry: want[entry]}, "")
			}
			if err := checkFile(files[name].Body); err != nil {
				t.Fatalf("rejected original %s: %v", name, err)
			}
			if err := checkFile([]byte("changed policy\n")); err == nil {
				t.Fatalf("accepted modified %s", name)
			}
		})
	}
}
