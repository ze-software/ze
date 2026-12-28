package programbundle

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func materializeTestBundle(t *testing.T, dir string, m *Manifest, payload []byte) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, f := range m.Files {
		dst := filepath.Join(dir, filepath.FromSlash(f.Path))
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			t.Fatal(err)
		}
		if f.Type == EntryTypeSymlink {
			if err := os.Symlink(f.Target, dst); err != nil {
				t.Fatal(err)
			}
			continue
		}
		if err := os.WriteFile(dst, payload, os.FileMode(f.Mode&permMask)); err != nil {
			t.Fatal(err)
		}
	}
	data, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ManifestFileName), data, 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestVerifyNamesAlteredFile(t *testing.T) {
	payload := []byte("ELF-fixture-bytes")
	m := validTestManifest(payload)
	wantSum := m.Files[0].SHA256

	dir := filepath.Join(t.TempDir(), "bundle")
	materializeTestBundle(t, dir, m, payload)
	if err := VerifyDir(dir, m); err != nil {
		t.Fatalf("VerifyDir clean bundle: %v", err)
	}

	// Mutated content with same length names file and expected checksum.
	mutated := []byte("XLF-fixture-bytes")
	if err := os.WriteFile(filepath.Join(dir, "bin", "example-daemon"), mutated, 0o755); err != nil {
		t.Fatal(err)
	}
	err := VerifyDir(dir, m)
	if err == nil || !strings.Contains(err.Error(), "bin/example-daemon") || !strings.Contains(err.Error(), wantSum) {
		t.Fatalf("expected file+checksum error, got %v", err)
	}

	// Size boundary: one byte fewer.
	if err := os.WriteFile(filepath.Join(dir, "bin", "example-daemon"), payload[:len(payload)-1], 0o755); err != nil {
		t.Fatal(err)
	}
	if err := VerifyDir(dir, m); err == nil || !strings.Contains(err.Error(), "bin/example-daemon") {
		t.Fatalf("expected size-1 error naming bin/example-daemon, got %v", err)
	}

	// Size boundary: one byte more.
	longer := append(append([]byte(nil), payload...), '!')
	if err := os.WriteFile(filepath.Join(dir, "bin", "example-daemon"), longer, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := VerifyDir(dir, m); err == nil || !strings.Contains(err.Error(), "bin/example-daemon") {
		t.Fatalf("expected size+1 error naming bin/example-daemon, got %v", err)
	}
}

func TestVerifyNamesExtraAndMissingFile(t *testing.T) {
	payload := []byte("ELF-fixture-bytes")
	m := validTestManifest(payload)

	// Extra file refused and named.
	dir := filepath.Join(t.TempDir(), "bundle-extra")
	materializeTestBundle(t, dir, m, payload)
	extraPath := filepath.Join(dir, "lib", "rogue.so")
	if err := os.WriteFile(extraPath, []byte("rogue"), 0o644); err != nil {
		t.Fatal(err)
	}
	err := VerifyDir(dir, m)
	if err == nil || !strings.Contains(err.Error(), "lib/rogue.so") {
		t.Fatalf("expected extra file error naming lib/rogue.so, got %v", err)
	}

	// Missing file refused and named.
	dirMissing := filepath.Join(t.TempDir(), "bundle-missing")
	materializeTestBundle(t, dirMissing, m, payload)
	if err := os.Remove(filepath.Join(dirMissing, "lib", "libexample.so.1")); err != nil {
		t.Fatal(err)
	}
	err = VerifyDir(dirMissing, m)
	if err == nil || !strings.Contains(err.Error(), "lib/libexample.so.1") {
		t.Fatalf("expected missing file error naming lib/libexample.so.1, got %v", err)
	}

	// Group- or world-writable directory refused.
	dirPerm := filepath.Join(t.TempDir(), "bundle-writable")
	materializeTestBundle(t, dirPerm, m, payload)
	if err := os.Chmod(dirPerm, 0o775); err != nil {
		t.Fatal(err)
	}
	if err := VerifyDir(dirPerm, m); err == nil || !strings.Contains(err.Error(), "writable by group or others") {
		t.Fatalf("expected group-writable refusal, got %v", err)
	}
}
