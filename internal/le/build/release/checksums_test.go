// VALIDATES: spec-release-build AC-18 — WriteChecksums hashes every supplied
// release asset in SHA-256 format, sorts entries by filename, and excludes
// checksums.txt and checksums.txt.asc from self-hashing.
// PREVENTS: missing asset hashes, unsorted manifests that break reproducibility,
// or self-referential checksums.txt lines.
package buildrelease

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/core/opererr"
)

const (
	testAssetLinuxAMD64  = "ze_26.12.03_linux_amd64.tar.gz"
	testAssetDarwinARM64 = "ze_26.12.03_darwin_arm64.tar.gz"
	testAssetLinuxARM64  = "ze_26.12.03_linux_arm64.tar.gz"
)

func TestChecksumsCoverEveryAsset(t *testing.T) {
	dir := t.TempDir()
	assets := map[string][]byte{
		testAssetLinuxAMD64:  []byte("linux-amd64-bytes"),
		testAssetDarwinARM64: []byte("darwin-arm64-bytes"),
		testAssetLinuxARM64:  []byte("linux-arm64-bytes"),
	}
	for name, body := range assets {
		if err := os.WriteFile(filepath.Join(dir, name), body, 0o600); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}
	// Seed pre-existing checksums files to ensure they are excluded.
	if err := os.WriteFile(filepath.Join(dir, ChecksumsSigFile), []byte("sig"), 0o600); err != nil {
		t.Fatalf("write sig: %v", err)
	}

	path, err := WriteChecksums(dir, []string{
		testAssetLinuxARM64,
		ChecksumsFile,
		ChecksumsSigFile,
		testAssetDarwinARM64,
		testAssetLinuxAMD64,
		testAssetLinuxAMD64, // duplicate input must deduplicate
	})
	if err != nil {
		t.Fatalf("WriteChecksums: %v", err)
	}
	if path != filepath.Join(dir, ChecksumsFile) {
		t.Errorf("returned path = %q, want %q", path, filepath.Join(dir, ChecksumsFile))
	}

	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read checksums.txt: %v", err)
	}
	lines := strings.Split(strings.TrimSuffix(string(raw), "\n"), "\n")
	if len(lines) != 3 {
		t.Fatalf("checksums.txt has %d lines, want 3:\n%s", len(lines), raw)
	}

	wantOrder := []string{
		testAssetDarwinARM64,
		testAssetLinuxAMD64,
		testAssetLinuxARM64,
	}
	for i, name := range wantOrder {
		sum := sha256.Sum256(assets[name])
		wantLine := hex.EncodeToString(sum[:]) + "  " + name
		if lines[i] != wantLine {
			t.Errorf("line %d = %q, want %q", i, lines[i], wantLine)
		}
	}
	if strings.Contains(string(raw), ChecksumsFile) || strings.Contains(string(raw), ChecksumsSigFile) {
		t.Errorf("checksums.txt must not list itself or its signature:\n%s", raw)
	}
}

func TestWriteSHA256SUMSCoversPayloadAndManifest(t *testing.T) {
	dir := t.TempDir()
	assets := map[string][]byte{
		testAssetLinuxAMD64:  []byte("linux-amd64-bytes"),
		testAssetDarwinARM64: []byte("darwin-arm64-bytes"),
		ReleaseManifestFile:  []byte(`{"schema":1}` + "\n"),
	}
	for name, body := range assets {
		if err := os.WriteFile(filepath.Join(dir, name), body, 0o600); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}
	for _, excluded := range []string{
		ReleaseManifestSigFile,
		SHA256SUMSSigFile,
		ChecksumsFile,
		ChecksumsSigFile,
		HashListFile,
	} {
		if err := os.WriteFile(filepath.Join(dir, excluded), []byte("meta-"+excluded), 0o600); err != nil {
			t.Fatalf("write %s: %v", excluded, err)
		}
	}

	outPath, err := WriteSHA256SUMS(dir, []string{
		testAssetLinuxAMD64,
		testAssetDarwinARM64,
		testAssetLinuxAMD64,
		ReleaseManifestFile,
		ReleaseManifestSigFile,
		SHA256SUMSFile,
		SHA256SUMSSigFile,
		ChecksumsFile,
		ChecksumsSigFile,
		HashListFile,
	})
	if err != nil {
		t.Fatalf("WriteSHA256SUMS: %v", err)
	}
	if outPath != filepath.Join(dir, SHA256SUMSFile) {
		t.Errorf("returned path = %q, want %q", outPath, filepath.Join(dir, SHA256SUMSFile))
	}

	raw, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatalf("read %s: %v", SHA256SUMSFile, err)
	}
	lines := strings.Split(strings.TrimSuffix(string(raw), "\n"), "\n")
	if len(lines) != 3 {
		t.Fatalf("SHA256SUMS has %d lines, want 3:\n%s", len(lines), raw)
	}

	wantOrder := []string{
		ReleaseManifestFile,
		testAssetDarwinARM64,
		testAssetLinuxAMD64,
	}
	for i, name := range wantOrder {
		sum := sha256.Sum256(assets[name])
		wantLine := hex.EncodeToString(sum[:]) + "  " + name
		if lines[i] != wantLine {
			t.Errorf("line %d = %q, want %q", i, lines[i], wantLine)
		}
	}

	if _, err := WriteSHA256SUMS(dir, []string{ReleaseManifestFile, ChecksumsFile}); err == nil {
		t.Fatal("WriteSHA256SUMS without payload files succeeded, want refusal")
	} else if _, ok := errors.AsType[*opererr.Error](err); !ok {
		t.Errorf("empty payload error is %T, want *opererr.Error", err)
	}
}
