package programbundle

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestRegistryFindsRegisteredProgram(t *testing.T) {
	payload := []byte("example-binary")
	firstName := "example-daemon"
	secondName := "second-helper"

	if err := Register(ProgramSpec{Name: firstName}); err != nil {
		t.Fatalf("Register(%q): %v", firstName, err)
	}
	t.Cleanup(func() { unregisterForTest(firstName) })

	if err := Register(ProgramSpec{Name: secondName}); err != nil {
		t.Fatalf("Register(%q): %v", secondName, err)
	}
	t.Cleanup(func() { unregisterForTest(secondName) })

	folder := t.TempDir()

	m1 := validTestManifest(payload)
	m1.Name = firstName
	m1Data, err := json.Marshal(m1)
	if err != nil {
		t.Fatal(err)
	}
	dir1 := filepath.Join(folder, firstName)
	if err := os.MkdirAll(dir1, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir1, ManifestFileName), m1Data, 0o644); err != nil {
		t.Fatal(err)
	}

	m2 := validTestManifest(payload)
	m2.Name = secondName
	m2.Entry = "bin/second-helper"
	m2.Files[0].Path = m2.Entry
	m2Data, err := json.Marshal(m2)
	if err != nil {
		t.Fatal(err)
	}
	dir2 := filepath.Join(folder, secondName)
	if err := os.MkdirAll(dir2, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir2, ManifestFileName), m2Data, 0o644); err != nil {
		t.Fatal(err)
	}

	found1, err := FindIn(folder, firstName)
	if err != nil {
		t.Fatalf("FindIn(%q): %v", firstName, err)
	}
	if found1.Dir != dir1 || found1.Manifest.Name != firstName {
		t.Fatalf("unexpected found1: %+v", found1)
	}

	found2, err := FindIn(folder, secondName)
	if err != nil {
		t.Fatalf("FindIn(%q): %v", secondName, err)
	}
	if found2.Dir != dir2 || found2.Manifest.Name != secondName {
		t.Fatalf("unexpected found2: %+v", found2)
	}
}

// VALIDATES: <folder>/<name> is the one place of a bundle.
// PREVENTS: a start from the runtime folder that an earlier Ze unpacked.
func TestRegistryIgnoresAnUnpackedRuntimeFolder(t *testing.T) {
	const name = "unpacked-helper"
	if err := Register(ProgramSpec{Name: name}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { unregisterForTest(name) })

	folder := t.TempDir()
	manifest := validTestManifest([]byte("program bytes"))
	manifest.Name = name
	data, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	unpacked := filepath.Join(folder, name, "runtime")
	if err := os.MkdirAll(unpacked, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(unpacked, ManifestFileName), data, 0o644); err != nil {
		t.Fatal(err)
	}
	if found, err := FindIn(folder, name); !errors.Is(err, ErrNotFound) {
		t.Fatalf("FindIn answers %+v and %v, want %v", found, err, ErrNotFound)
	}
}

func TestRegistryAnswersErrorWithNothingRegistered(t *testing.T) {
	folder := t.TempDir()
	_, err := FindIn(folder, "unregistered-prog")
	if !errors.Is(err, ErrUnregistered) {
		t.Fatalf("FindIn error = %v, want %v", err, ErrUnregistered)
	}
}
