// Design: docs/architecture/core-design.md -- self-contained program bundle manifest format.
package programbundle

import (
	"archive/tar"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/klauspost/compress/zstd"
)

func testSHA256(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func validTestManifest(payload []byte) *Manifest {
	return &Manifest{
		SchemaVersion: ManifestSchemaVersion,
		Name:          "example-daemon",
		Version:       "1.0.0",
		SourceCommit:  "0123456789abcdef0123456789abcdef01234567",
		PatchDigest:   strings.Repeat("a", 64),
		Arch:          "amd64",
		Platform:      "default",
		Entry:         "bin/example-daemon",
		Loader:        "lib/ld-linux.so.2",
		LoaderArgv0:   "--argv0",
		LibDir:        "lib",
		PluginDir:     "lib/plugins",
		Files: []ManifestFile{
			{Path: "bin/example-daemon", Type: EntryTypeFile, Mode: 0o755, Size: int64(len(payload)), SHA256: testSHA256(payload)},
			{Path: "lib/ld-linux.so.2", Type: EntryTypeFile, Mode: 0o755, Size: int64(len(payload)), SHA256: testSHA256(payload)},
			{Path: "lib/libexample.so", Type: EntryTypeSymlink, Mode: 0o777, Target: "libexample.so.1"},
			{Path: "lib/libexample.so.1", Type: EntryTypeFile, Mode: 0o644, Size: int64(len(payload)), SHA256: testSHA256(payload)},
		},
		Licences: []ManifestLicence{
			{Component: "example-daemon", Licence: "Apache-2.0", TextPath: "licences/LICENSE"},
		},
	}
}

type tarTestEntry struct {
	name     string
	typeflag byte
	mode     int64
	body     []byte
	linkname string
}

func writeTestArchive(t *testing.T, path string, compress bool, entries []tarTestEntry) {
	t.Helper()
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	for _, entry := range entries {
		hdr := &tar.Header{
			Name:     entry.name,
			Typeflag: entry.typeflag,
			Mode:     entry.mode,
			Size:     int64(len(entry.body)),
			Linkname: entry.linkname,
		}
		if entry.typeflag == tar.TypeDir || entry.typeflag == tar.TypeSymlink || entry.typeflag == tar.TypeLink {
			hdr.Size = 0
		}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatal(err)
		}
		if entry.typeflag == tar.TypeReg && len(entry.body) > 0 {
			if _, err := tw.Write(entry.body); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	out := buf.Bytes()
	if compress {
		enc, err := zstd.NewWriter(nil)
		if err != nil {
			t.Fatal(err)
		}
		out = enc.EncodeAll(out, nil)
		_ = enc.Close()
	}
	if err := os.WriteFile(path, out, 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestValidateArchiveAcceptsValidZstdAndPlainTar(t *testing.T) {
	payload := []byte("ELF-fixture-bytes")
	manifest := validTestManifest(payload)
	manifestData, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	entries := []tarTestEntry{
		{name: "bin/", typeflag: tar.TypeDir, mode: 0o755},
		{name: "lib/", typeflag: tar.TypeDir, mode: 0o755},
		{name: "licences/", typeflag: tar.TypeDir, mode: 0o755},
		{name: "bin/example-daemon", typeflag: tar.TypeReg, mode: 0o755, body: payload},
		{name: "lib/ld-linux.so.2", typeflag: tar.TypeReg, mode: 0o755, body: payload},
		{name: "lib/libexample.so", typeflag: tar.TypeSymlink, mode: 0o777, linkname: "libexample.so.1"},
		{name: "lib/libexample.so.1", typeflag: tar.TypeReg, mode: 0o644, body: payload},
		{name: ManifestFileName, typeflag: tar.TypeReg, mode: 0o644, body: manifestData},
	}

	dir := t.TempDir()
	for _, compress := range []bool{false, true} {
		archive := filepath.Join(dir, "bundle.tar")
		if compress {
			archive += ".zst"
		}
		writeTestArchive(t, archive, compress, entries)
		got, err := ValidateArchive(archive)
		if err != nil {
			t.Fatalf("compress=%v ValidateArchive: %v", compress, err)
		}
		if got.Entry != manifest.Entry || len(got.Files) != len(manifest.Files) {
			t.Fatalf("unexpected manifest: %+v", got)
		}
	}
}

func TestValidateArchiveRefusesPackerHazardsAndMismatches(t *testing.T) {
	payload := []byte("ELF-fixture-bytes")
	manifest := validTestManifest(payload)
	manifestData, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	base := []tarTestEntry{
		{name: "bin/example-daemon", typeflag: tar.TypeReg, mode: 0o755, body: payload},
		{name: "lib/ld-linux.so.2", typeflag: tar.TypeReg, mode: 0o755, body: payload},
		{name: "lib/libexample.so", typeflag: tar.TypeSymlink, mode: 0o777, linkname: "libexample.so.1"},
		{name: "lib/libexample.so.1", typeflag: tar.TypeReg, mode: 0o644, body: payload},
		{name: ManifestFileName, typeflag: tar.TypeReg, mode: 0o644, body: manifestData},
	}

	dir := t.TempDir()
	for _, tc := range []struct {
		name    string
		entries []tarTestEntry
		wantErr string
	}{
		{
			name: "dot-slash root dir refused",
			entries: append([]tarTestEntry{
				{name: "./", typeflag: tar.TypeDir, mode: 0o755},
			}, base...),
			wantErr: "image packer compatibility",
		},
		{
			name: "dot-slash prefix refused",
			entries: append(slicesCopy(base), tarTestEntry{
				name: "./bin/extra", typeflag: tar.TypeReg, mode: 0o755, body: payload,
			}),
			wantErr: "image packer compatibility",
		},
		{
			name: "hard link refused",
			entries: append(slicesCopy(base), tarTestEntry{
				name: "lib/hardlink.so", typeflag: tar.TypeLink, mode: 0o755, linkname: "lib/libexample.so.1",
			}),
			wantErr: "hard link",
		},
		{
			name: "empty file refused",
			entries: append(slicesCopy(base), tarTestEntry{
				name: "lib/empty", typeflag: tar.TypeReg, mode: 0o644, body: nil,
			}),
			wantErr: "empty file",
		},
		{
			name: "path traversal refused",
			entries: append(slicesCopy(base), tarTestEntry{
				name: "../escape", typeflag: tar.TypeReg, mode: 0o644, body: payload,
			}),
			wantErr: "escape",
		},
		{
			name: "escaping symlink target refused",
			entries: append(slicesCopy(base), tarTestEntry{
				name: "lib/escape.so", typeflag: tar.TypeSymlink, mode: 0o777, linkname: "../../etc/passwd",
			}),
			wantErr: "escapes bundle root",
		},
		{
			name: "extra unlisted file refused",
			entries: append(slicesCopy(base), tarTestEntry{
				name: "lib/unlisted.so", typeflag: tar.TypeReg, mode: 0o644, body: payload,
			}),
			wantErr: "unlisted entry",
		},
		{
			name: "missing manifest file refused",
			entries: []tarTestEntry{
				{name: "bin/example-daemon", typeflag: tar.TypeReg, mode: 0o755, body: payload},
			},
			wantErr: ManifestFileName,
		},
		{
			name: "checksum mismatch refused",
			entries: []tarTestEntry{
				{name: "bin/example-daemon", typeflag: tar.TypeReg, mode: 0o755, body: []byte("tampered")},
				{name: "lib/ld-linux.so.2", typeflag: tar.TypeReg, mode: 0o755, body: payload},
				{name: "lib/libexample.so", typeflag: tar.TypeSymlink, mode: 0o777, linkname: "libexample.so.1"},
				{name: "lib/libexample.so.1", typeflag: tar.TypeReg, mode: 0o644, body: payload},
				{name: ManifestFileName, typeflag: tar.TypeReg, mode: 0o644, body: manifestData},
			},
			wantErr: "mismatch",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := filepath.Join(dir, strings.ReplaceAll(tc.name, " ", "_")+".tar.zst")
			writeTestArchive(t, p, true, tc.entries)
			_, err := ValidateArchive(p)
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("ValidateArchive error = %v, want substring %q", err, tc.wantErr)
			}
		})
	}
}

func TestParseManifestRejectsBadInputs(t *testing.T) {
	payload := []byte("ok")
	if _, err := ParseManifest(nil); err == nil {
		t.Fatal("expected error for empty manifest")
	}
	bad := validTestManifest(payload)
	bad.Entry = "/abs/bin"
	data, _ := json.Marshal(bad)
	if _, err := ParseManifest(data); err == nil {
		t.Fatal("expected error for absolute entry path")
	}

	missingEntry := validTestManifest(payload)
	missingEntry.Entry = "bin/missing"
	data, _ = json.Marshal(missingEntry)
	if _, err := ParseManifest(data); err == nil {
		t.Fatal("expected error when entry missing from files")
	}
}

func TestManifestRefusesPathOutsideBundle(t *testing.T) {
	payload := []byte("ok")
	for _, badPath := range []string{"../escape", "bin/../../escape", "/abs/path"} {
		m := validTestManifest(payload)
		m.Files[0].Path = badPath
		m.Entry = badPath
		if err := m.Validate(); err == nil {
			t.Fatalf("Validate accepted path %q outside bundle", badPath)
		}
	}

	m := validTestManifest(payload)
	m.Files[2].Target = "../../outside"
	if err := m.Validate(); err == nil {
		t.Fatal("Validate accepted symlink target escaping bundle root")
	}
}

func slicesCopy(in []tarTestEntry) []tarTestEntry {
	out := make([]tarTestEntry, len(in))
	copy(out, in)
	return out
}
