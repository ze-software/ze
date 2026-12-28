// VALIDATES: spec-release-build AC-12, AC-13, AC-56, Q-10(a), and R-13 —
// release .tar.gz archives for Linux and macOS hold exact final-path regular
// file members under usr/local/ with no directory headers, no leading slash,
// no vpp/ members, root USTAR ownership, zero gzip ModTime, launcher bytes
// equal to installlayout.LauncherScript, and the version binary last.
// PREVENTS: non-deterministic tar/gzip metadata, misplaced or missing launcher
// scripts, premature binary writes during extraction, or accidental VPP files.
package buildrelease

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/core/installlayout"
)

const (
	testArchiveTag = "26.49.41"
	testLibPrefix  = "usr/local/lib/ze/"
	testLicense    = "Apache-2.0 License Text\n"
	testReadme     = "# Ze Network OS\n"
	testBinary     = "\x7fELF-synthetic-ze-binary"
)

type inspectedTarEntry struct {
	hdr  tar.Header
	body []byte
}

func readTarGzEntries(t *testing.T, archivePath string) (gzip.Header, []inspectedTarEntry) {
	t.Helper()
	file, err := os.Open(archivePath)
	if err != nil {
		t.Fatalf("open archive: %v", err)
	}
	defer file.Close() //nolint:errcheck // test fixture file

	gz, err := gzip.NewReader(file)
	if err != nil {
		t.Fatalf("gzip reader: %v", err)
	}
	defer gz.Close() //nolint:errcheck // test fixture reader

	gzHeader := gz.Header
	tr := tar.NewReader(gz)
	var entries []inspectedTarEntry
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatalf("tar next: %v", err)
		}
		body, err := io.ReadAll(tr)
		if err != nil {
			t.Fatalf("read tar body for %q: %v", hdr.Name, err)
		}
		entries = append(entries, inspectedTarEntry{hdr: *hdr, body: body})
	}
	return gzHeader, entries
}

func TestArchiveLayout(t *testing.T) {
	binPath := filepath.Join(t.TempDir(), "ze")
	if err := os.WriteFile(binPath, []byte(testBinary), 0o755); err != nil {
		t.Fatalf("write binary: %v", err)
	}
	stamp := time.Date(2026, 12, 3, 14, 30, 59, 999000000, time.FixedZone("UTC+2", 2*3600))

	// Both Linux and macOS targets use the unified versioned layout (Q-10(a)).
	for _, pair := range [][2]string{{"linux", "amd64"}, {"darwin", "arm64"}} {
		target, err := LookupTarget(pair[0], pair[1])
		if err != nil {
			t.Fatalf("LookupTarget(%s, %s): %v", pair[0], pair[1], err)
		}
		wantName := "ze_" + testArchiveTag + "_" + pair[0] + "_" + pair[1] + ".tar.gz"
		if got := ArchiveName(testArchiveTag, target); got != wantName {
			t.Errorf("ArchiveName = %q, want %q", got, wantName)
		}

		dest := filepath.Join(t.TempDir(), wantName)
		input := ArchiveInput{
			Tag:        testArchiveTag,
			Target:     target,
			BinaryPath: binPath,
			License:    []byte(testLicense),
			Readme:     []byte(testReadme),
			Launcher:   installlayout.LauncherScript,
			CommitTime: stamp,
		}
		if err := WriteArchive(dest, &input); err != nil {
			t.Fatalf("WriteArchive(%s): %v", pair[0], err)
		}

		gzHdr, entries := readTarGzEntries(t, dest)
		if !gzHdr.ModTime.IsZero() {
			t.Errorf("%s gzip ModTime = %v, want zero", pair[0], gzHdr.ModTime)
		}
		if gzHdr.Name != "" || gzHdr.Comment != "" {
			t.Errorf("%s gzip header carries Name=%q Comment=%q, want empty", pair[0], gzHdr.Name, gzHdr.Comment)
		}

		wantNames := []string{
			"usr/local/bin/ze",
			testLibPrefix + testArchiveTag + "/LICENSE",
			testLibPrefix + testArchiveTag + "/README.md",
			testLibPrefix + testArchiveTag + "/ze",
		}
		gotNames := make([]string, 0, len(entries))
		for i := range entries {
			gotNames = append(gotNames, entries[i].hdr.Name)
		}
		if !slices.Equal(gotNames, wantNames) {
			t.Fatalf("%s member names = %v, want %v", pair[0], gotNames, wantNames)
		}
		if !bytes.Equal(entries[0].body, installlayout.LauncherScript) {
			t.Errorf("%s launcher bytes do not match installlayout.LauncherScript", pair[0])
		}
		if string(entries[1].body) != testLicense {
			t.Errorf("%s LICENSE mismatch", pair[0])
		}
		if string(entries[2].body) != testReadme {
			t.Errorf("%s README.md mismatch", pair[0])
		}
		if string(entries[3].body) != testBinary {
			t.Errorf("%s binary bytes mismatch", pair[0])
		}
	}

	// Windows zip writer produces deterministic zip with binary last.
	winTarget := Target{OS: osWindows, Arch: archAMD64, ArchiveFormat: archiveZip}
	if got := ArchiveName(testArchiveTag, winTarget); got != "ze_"+testArchiveTag+"_windows_amd64.zip" {
		t.Errorf("Windows ArchiveName = %q", got)
	}
	zipDest := filepath.Join(t.TempDir(), "win.zip")
	winInput := ArchiveInput{
		Tag:        testArchiveTag,
		Target:     winTarget,
		BinaryPath: binPath,
		License:    []byte(testLicense),
		Readme:     []byte(testReadme),
		CommitTime: stamp,
	}
	if err := WriteArchive(zipDest, &winInput); err != nil {
		t.Fatalf("WriteArchive(windows): %v", err)
	}
	zr, err := zip.OpenReader(zipDest)
	if err != nil {
		t.Fatalf("open zip: %v", err)
	}
	defer zr.Close() //nolint:errcheck // test fixture reader
	var zipNames []string
	for _, f := range zr.File {
		zipNames = append(zipNames, f.Name)
	}
	wantZip := []string{"LICENSE", "README.md", "ze.exe"}
	if !slices.Equal(zipNames, wantZip) {
		t.Errorf("zip members = %v, want %v", zipNames, wantZip)
	}
}

func TestArchiveLinuxFinalPaths(t *testing.T) {
	binPath := filepath.Join(t.TempDir(), "ze")
	if err := os.WriteFile(binPath, []byte(testBinary), 0o755); err != nil {
		t.Fatalf("write binary: %v", err)
	}
	target, err := LookupTarget(osLinux, archAMD64)
	if err != nil {
		t.Fatalf("LookupTarget: %v", err)
	}
	commitTime := time.Date(2026, 12, 3, 12, 0, 0, 500000000, time.UTC)
	dest := filepath.Join(t.TempDir(), ArchiveName(testArchiveTag, target))
	input := ArchiveInput{
		Tag:        testArchiveTag,
		Target:     target,
		BinaryPath: binPath,
		License:    []byte(testLicense),
		Readme:     []byte(testReadme),
		Launcher:   installlayout.LauncherScript,
		CommitTime: commitTime,
	}
	if err := WriteTarGzArchive(dest, &input); err != nil {
		t.Fatalf("WriteTarGzArchive: %v", err)
	}

	_, entries := readTarGzEntries(t, dest)
	wantModes := []int64{0o755, 0o644, 0o644, 0o755}
	wantModTime := commitTime.UTC().Truncate(time.Second)

	if len(entries) != len(wantModes) {
		t.Fatalf("entry count = %d, want %d", len(entries), len(wantModes))
	}
	for i := range entries {
		hdr := &entries[i].hdr
		if hdr.Typeflag != tar.TypeReg {
			t.Errorf("entry %q Typeflag = %v, want TypeReg (no directory headers)", hdr.Name, hdr.Typeflag)
		}
		if hdr.Format != tar.FormatUSTAR {
			t.Errorf("entry %q Format = %v, want FormatUSTAR", hdr.Name, hdr.Format)
		}
		if strings.HasPrefix(hdr.Name, "/") {
			t.Errorf("entry %q starts with a leading slash", hdr.Name)
		}
		if !strings.HasPrefix(hdr.Name, "usr/local/") {
			t.Errorf("entry %q leaves usr/local/", hdr.Name)
		}
		if strings.Contains(hdr.Name, "vpp") {
			t.Errorf("entry %q carries forbidden vpp/ path", hdr.Name)
		}
		if hdr.Mode != wantModes[i] {
			t.Errorf("entry %q Mode = %#o, want %#o", hdr.Name, hdr.Mode, wantModes[i])
		}
		if hdr.Uid != 0 || hdr.Gid != 0 || hdr.Uname != "root" || hdr.Gname != "root" {
			t.Errorf("entry %q owner = %d:%d (%s:%s), want 0:0 (root:root)", hdr.Name, hdr.Uid, hdr.Gid, hdr.Uname, hdr.Gname)
		}
		if !hdr.ModTime.Equal(wantModTime) {
			t.Errorf("entry %q ModTime = %v, want %v", hdr.Name, hdr.ModTime, wantModTime)
		}
	}

	// Binary MUST be the last member (AC-13, R-13).
	last := entries[len(entries)-1].hdr.Name
	wantLast := testLibPrefix + testArchiveTag + "/ze"
	if last != wantLast {
		t.Errorf("last archive member = %q, want %q", last, wantLast)
	}
}

// VALIDATES: spec-vpp-embedded-runtime AC-24: tarball, DEB, and RPM carry the
// exact same ze binary bytes containing the staged VPP bundle for Linux, while
// macOS compiles receive no staged VPP bundle files.
// PREVENTS: divergent ze binaries across distribution formats or leaking VPP
// bundle bytes into macOS builds.
func TestEveryArtifactHoldsTheSameZe(t *testing.T) {
	repoDir, commitSHA, commitTime := initTestGitRepo(t)
	pin, _, _ := makeTestVPPBundlePin(t, archAMD64)
	outDir := filepath.Join(t.TempDir(), "dist-same-ze", testBuildTag)

	opts := testBuildOptions(repoDir, commitSHA, commitTime, outDir)
	opts.GPGSigner = nil
	opts.UpdateSigner = nil
	opts.Targets = []string{"linux/amd64", "darwin/arm64"}
	opts.VPPBundlePin = pin
	opts.BuildBinary = func(_ context.Context, srcDir string, meta TagMetadata, target Target, outputPath string) error {
		manifestPath := filepath.Join(srcDir, "internal", "component", "vpp", "embedded", "manifest.json")
		archivePath := filepath.Join(srcDir, "internal", "component", "vpp", "embedded", "vpp-bundle.tar.zst")
		if target.Pair() == "darwin/arm64" {
			if _, err := os.Stat(manifestPath); err == nil {
				t.Fatalf("darwin/arm64 unexpectedly saw staged manifest.json")
			}
			return os.WriteFile(outputPath, []byte("ze-darwin:"+meta.Tag), 0o755) //nolint:gosec // synthetic test binary
		}
		manifestBody, err := os.ReadFile(manifestPath)
		if err != nil {
			return err
		}
		archiveBody, err := os.ReadFile(archivePath)
		if err != nil {
			return err
		}
		payload := append([]byte("ze-linux-vpp:"+meta.Tag+":"), manifestBody...)
		payload = append(payload, archiveBody...)
		return os.WriteFile(outputPath, payload, 0o755) //nolint:gosec // synthetic test binary
	}

	if _, err := Rebuild(t.Context(), &opts); err != nil {
		t.Fatalf("Rebuild: %v", err)
	}

	amd64Target, err := LookupTarget(osLinux, archAMD64)
	if err != nil {
		t.Fatal(err)
	}
	_, tarEntries := readTarGzEntries(t, filepath.Join(outDir, ArchiveName(testBuildTag, amd64Target)))
	var tarZe []byte
	for i := range tarEntries {
		if tarEntries[i].hdr.Name == testLibPrefix+testBuildTag+"/ze" {
			tarZe = tarEntries[i].body
			break
		}
	}
	if len(tarZe) == 0 {
		t.Fatal("linux/amd64 tarball missing ze binary")
	}

	deb := readDebPackage(t, filepath.Join(outDir, DebName(testBuildTag, amd64Target)))
	debZe := deb.dataFiles["./usr/lib/ze/"+testBuildTag+"/ze"].body
	if !bytes.Equal(tarZe, debZe) {
		t.Errorf("deb ze differs from tarball ze")
	}

	rpm := readRPMPackage(t, filepath.Join(outDir, RPMName(testBuildTag, amd64Target)))
	rpmZe := rpm.cpioFiles["/usr/lib/ze/"+testBuildTag+"/ze"].body
	if !bytes.Equal(tarZe, rpmZe) {
		t.Errorf("rpm ze differs from tarball ze")
	}

	if !bytes.Contains(tarZe, []byte("synthetic-zstd-vpp-bundle-amd64")) {
		t.Errorf("release ze binary missing staged VPP bundle bytes")
	}
}
