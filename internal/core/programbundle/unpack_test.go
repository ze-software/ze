package programbundle

import (
	"archive/tar"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/klauspost/compress/zstd"
)

func buildValidArchiveBytes(t *testing.T, m *Manifest, payload []byte) []byte {
	t.Helper()
	manifestData, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	entries := []tarTestEntry{
		{name: "bin/", typeflag: tar.TypeDir, mode: 0o755},
		{name: "lib/", typeflag: tar.TypeDir, mode: 0o755},
		{name: "bin/example-daemon", typeflag: tar.TypeReg, mode: 0o755, body: payload},
		{name: "lib/ld-linux.so.2", typeflag: tar.TypeReg, mode: 0o755, body: payload},
		{name: "lib/libexample.so", typeflag: tar.TypeSymlink, mode: 0o777, linkname: "libexample.so.1"},
		{name: "lib/libexample.so.1", typeflag: tar.TypeReg, mode: 0o644, body: payload},
		{name: ManifestFileName, typeflag: tar.TypeReg, mode: 0o644, body: manifestData},
	}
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
		if entry.typeflag == tar.TypeDir || entry.typeflag == tar.TypeSymlink {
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
	enc, err := zstd.NewWriter(nil)
	if err != nil {
		t.Fatal(err)
	}
	out := enc.EncodeAll(buf.Bytes(), nil)
	_ = enc.Close()
	return out
}

func TestUnpackWritesWholeRuntimeOrNone(t *testing.T) {
	payload := []byte("ELF-fixture-bytes")
	m := validTestManifest(payload)
	archive := buildValidArchiveBytes(t, m, payload)
	sentinel := errors.New("simulated crash")

	for _, stopAt := range []string{"after-sweep", "after-stage-dir", "after-extract", "after-sync", "after-move-old"} {
		t.Run("interrupt_"+stopAt, func(t *testing.T) {
			parent := filepath.Join(t.TempDir(), "example-daemon")
			// For after-move-old, pre-populate an existing valid runtime directory.
			if stopAt == "after-move-old" {
				if _, err := Unpack(parent, bytes.NewReader(archive), m, UnpackOptions{SkipDefaultMargin: true}); err != nil {
					t.Fatalf("seed Unpack: %v", err)
				}
			}

			_, err := unpackWithHook(parent, bytes.NewReader(archive), m, UnpackOptions{SkipDefaultMargin: true}, func(step string) error {
				if step == stopAt {
					return sentinel
				}
				return nil
			})
			if !errors.Is(err, sentinel) {
				t.Fatalf("expected sentinel at %s, got %v", stopAt, err)
			}

			runtimeDir := filepath.Join(parent, RuntimeSubdir)
			_, statErr := os.Stat(runtimeDir)
			if statErr == nil {
				if vErr := VerifyDir(runtimeDir, m); vErr != nil {
					t.Fatalf("partial runtime left after %s: %v", stopAt, vErr)
				}
			} else if !errors.Is(statErr, os.ErrNotExist) {
				t.Fatalf("stat %s: %v", runtimeDir, statErr)
			}

			// A subsequent unpack recovers and produces a clean runtime directory.
			dest, err := Unpack(parent, bytes.NewReader(archive), m, UnpackOptions{SkipDefaultMargin: true})
			if err != nil {
				t.Fatalf("recovery Unpack after %s: %v", stopAt, err)
			}
			if err := VerifyDir(dest, m); err != nil {
				t.Fatalf("VerifyDir after recovery from %s: %v", stopAt, err)
			}
			entries, err := os.ReadDir(parent)
			if err != nil {
				t.Fatal(err)
			}
			for _, e := range entries {
				if e.Name() != RuntimeSubdir {
					t.Fatalf("leftover entry %q in %s after recovery", e.Name(), parent)
				}
			}
		})
	}
}

func TestUnpackRefusesUnlistedEntry(t *testing.T) {
	payload := []byte("ELF-fixture-bytes")
	m := validTestManifest(payload)
	manifestData, err := json.Marshal(m)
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

	// Build shifted total-1 / total+1 manifest variants against identical archive.
	mMinus := validTestManifest(payload)
	mMinus.Files[0].Size--
	mPlus := validTestManifest(payload)
	mPlus.Files[0].Size++

	for _, tc := range []struct {
		name     string
		entries  []tarTestEntry
		manifest *Manifest
		wantErr  string
	}{
		{
			name:     "unlisted archive entry",
			manifest: m,
			entries: append(slicesCopy(base), tarTestEntry{
				name: "lib/extra.so", typeflag: tar.TypeReg, mode: 0o644, body: payload,
			}),
			wantErr: "unlisted entry",
		},
		{
			name:     "escaping symlink target",
			manifest: m,
			entries: append(slicesCopy(base), tarTestEntry{
				name: "lib/bad-link", typeflag: tar.TypeSymlink, mode: 0o777, linkname: "../../etc/passwd",
			}),
			wantErr: "unlisted entry",
		},
		{
			name:     "unpacked size above manifest total",
			manifest: mMinus,
			entries:  base,
			wantErr:  "disagrees with manifest size",
		},
		{
			name:     "unpacked size below manifest total",
			manifest: mPlus,
			entries:  base,
			wantErr:  "disagrees with manifest size",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			parent := filepath.Join(t.TempDir(), "prog")
			archivePath := filepath.Join(t.TempDir(), "bad.tar.zst")
			writeTestArchive(t, archivePath, true, tc.entries)

			_, err := UnpackFile(parent, archivePath, tc.manifest, UnpackOptions{SkipDefaultMargin: true})
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("UnpackFile error = %v, want %q", err, tc.wantErr)
			}
			runtimeDir := filepath.Join(parent, RuntimeSubdir)
			if _, statErr := os.Stat(runtimeDir); !errors.Is(statErr, os.ErrNotExist) {
				t.Fatalf("expected %s absent after failure, statErr=%v", runtimeDir, statErr)
			}
			if entries, readErr := os.ReadDir(parent); readErr == nil && len(entries) > 0 {
				t.Fatalf("expected no staging entries in %s after failure, got %d", parent, len(entries))
			}
		})
	}
}

func TestUnpackRefusesShortDisk(t *testing.T) {
	payload := []byte("ELF-fixture-bytes")
	m := validTestManifest(payload)
	archive := buildValidArchiveBytes(t, m, payload)

	const margin uint64 = 1024
	need := m.UnpackedBytes() + margin

	// One byte below need is refused before creating parentDir or writing any byte.
	shortParent := filepath.Join(t.TempDir(), "short-parent", "prog")
	_, err := Unpack(shortParent, bytes.NewReader(archive), m, UnpackOptions{
		MarginBytes: margin,
		FreeBytesFn: func(string) (uint64, error) { return need - 1, nil },
	})
	if !errors.Is(err, ErrInsufficientSpace) {
		t.Fatalf("expected ErrInsufficientSpace, got %v", err)
	}
	for _, wantNum := range []string{strconv.FormatUint(need-1, 10), strconv.FormatUint(need, 10)} {
		if !strings.Contains(err.Error(), wantNum) {
			t.Fatalf("short disk error %q missing size %s", err.Error(), wantNum)
		}
	}
	if _, statErr := os.Stat(filepath.Dir(shortParent)); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("short disk unpack wrote directory before refusal: statErr=%v", statErr)
	}

	// Exact boundary free == need succeeds.
	exactParent := filepath.Join(t.TempDir(), "exact-parent", "prog")
	dest, err := Unpack(exactParent, bytes.NewReader(archive), m, UnpackOptions{
		MarginBytes: margin,
		FreeBytesFn: func(string) (uint64, error) { return need, nil },
	})
	if err != nil {
		t.Fatalf("exact boundary free==need failed: %v", err)
	}
	if err := VerifyDir(dest, m); err != nil {
		t.Fatalf("VerifyDir exact boundary: %v", err)
	}
	_ = fmt.Sprintf("verified %s", dest)
}
