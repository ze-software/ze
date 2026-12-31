// VALIDATES: a prepared archive extracted at a root is a complete installation
// whose launcher starts the version the archive holds.
// PREVENTS: an archive that unpacks to a loose binary, after which `ze install`
// names a launcher nobody placed.
package buildpreview

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/core/installlayout"
	buildcompile "github.com/ze-software/ze/internal/le/build/compile"
)

// extractPreview unpacks a prepared archive under root as `tar -C root -xzf` does.
func extractPreview(t *testing.T, path, root string) {
	t.Helper()
	file, err := os.Open(path) //nolint:gosec // G304: the archive this test prepared
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close() //nolint:errcheck // read-only fixture
	zip, err := gzip.NewReader(file)
	if err != nil {
		t.Fatal(err)
	}
	archive := tar.NewReader(zip)
	for {
		header, err := archive.Next()
		if errors.Is(err, io.EOF) {
			return
		}
		if err != nil {
			t.Fatal(err)
		}
		if !filepath.IsLocal(header.Name) {
			t.Fatalf("archive member %q leaves the extraction root", header.Name)
		}
		body, err := io.ReadAll(archive)
		if err != nil {
			t.Fatal(err)
		}
		target := filepath.Join(root, filepath.FromSlash(header.Name))
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(target, body, os.FileMode(header.Mode)&0o777); err != nil {
			t.Fatal(err)
		}
	}
}

// TestPreviewArchiveExtractsToAnInstallation prepares a bundle whose program
// prints the version the launcher chose, extracts each archive into an empty
// root, and starts the extracted launcher.
func TestPreviewArchiveExtractsToAnInstallation(t *testing.T) {
	root, deps := fixture(t)
	deps.build = func(_ context.Context, _ string, build buildcompile.DaemonBuild) error {
		return os.WriteFile(build.Output, []byte("#!/bin/sh\necho \""+build.Arch+" $ZE_VERSION $*\"\n"), 0o755)
	}
	out := filepath.Join(t.TempDir(), "preview")
	manifest, err := prepare(t.Context(), root, out, false, 0, deps)
	if err != nil {
		t.Fatal(err)
	}
	archives := 0
	for _, artifact := range manifest.Artifacts {
		if artifact.Kind != "archive" {
			continue
		}
		archives++
		target := t.TempDir()
		extractPreview(t, filepath.Join(out, artifact.File), target)
		prefix := filepath.Join(target, "usr", "local")
		entry, err := installlayout.SelectVersion(installlayout.ZeHome(prefix), "")
		if err != nil {
			t.Fatalf("%s holds no installed version: %v", artifact.File, err)
		}
		if entry.Release != "26.46.30" {
			t.Errorf("%s holds release %s, want 26.46.30", artifact.File, entry.Release)
		}
		command := exec.CommandContext(t.Context(), installlayout.LauncherPath(prefix), "start")
		command.Env = []string{"PATH=" + os.Getenv("PATH")}
		output, err := command.CombinedOutput()
		if err != nil {
			t.Fatalf("start the launcher of %s: %v\n%s", artifact.File, err, output)
		}
		if got, want := strings.TrimSpace(string(output)), artifact.Arch+" 26.46.30 start"; got != want {
			t.Errorf("the launcher of %s printed %q, want %q", artifact.File, got, want)
		}
	}
	if archives != 2 {
		t.Fatalf("the bundle holds %d archives, want 2", archives)
	}
}

// VALIDATES: the checker accepts only the installed layout of the bundle's own
// release, with Ze's launcher.
// PREVENTS: publishing an archive whose launcher is missing, changed, not
// executable, or beside another release's directory.
func TestCheckArchiveRefusesAnotherLayout(t *testing.T) {
	binary := []byte("preview ze binary fixture")
	change := func(edit func(entries []limitArchiveEntry) []limitArchiveEntry) []limitArchiveEntry {
		return edit(limitArchiveEntries(binary))
	}
	for name, tc := range map[string]struct {
		entries []limitArchiveEntry
		want    string
	}{
		"files at the archive root": {[]limitArchiveEntry{
			{name: "ze", body: binary, mode: 0o755},
			{name: "README", body: []byte("readme"), mode: 0o644},
			{name: "LICENSE", body: []byte("license"), mode: 0o644},
		}, "unexpected files"},
		"no launcher": {change(func(entries []limitArchiveEntry) []limitArchiveEntry {
			return entries[:3]
		}), "incomplete"},
		"changed launcher": {change(func(entries []limitArchiveEntry) []limitArchiveEntry {
			entries[3].body = []byte("#!/bin/sh\nexit 1\n")
			return entries
		}), "launcher differs"},
		"launcher not executable": {change(func(entries []limitArchiveEntry) []limitArchiveEntry {
			entries[3].mode = 0o644
			return entries
		}), "launcher has the wrong mode"},
		"another release": {change(func(entries []limitArchiveEntry) []limitArchiveEntry {
			entries[0].name = "usr/local/lib/ze/26.46.31/ze"
			return entries
		}), "unexpected files"},
	} {
		t.Run(name, func(t *testing.T) {
			path := writeLimitArchive(t, tc.entries, 0)
			err := checkArchiveWithin(path, writeLimitBinary(t, binary), limitRelease, limitLicenseSum, limitArchiveTestBound)
			if err == nil {
				t.Fatal("the archive was accepted")
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("refused with %q, want %q", err, tc.want)
			}
		})
	}
}
