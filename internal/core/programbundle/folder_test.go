package programbundle

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/ze-software/ze/internal/core/env"
)

func TestFolderIsTheExecutableDirectory(t *testing.T) {
	t.Setenv("ZE_FOLDER", "")
	env.ResetCache()
	t.Cleanup(env.ResetCache)

	root := t.TempDir()
	realDir := filepath.Join(root, "lib", "ze", "26.52.10")
	linkDir := filepath.Join(root, "bin")
	if err := os.MkdirAll(realDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(linkDir, 0o755); err != nil {
		t.Fatal(err)
	}
	targetExe := filepath.Join(realDir, "ze")
	if err := os.WriteFile(targetExe, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	linkExe := filepath.Join(linkDir, "ze")
	if err := os.Symlink(targetExe, linkExe); err != nil {
		t.Fatal(err)
	}

	prev := executablePathFn
	executablePathFn = func() (string, error) { return linkExe, nil }
	t.Cleanup(func() { executablePathFn = prev })

	got, err := Folder()
	if err != nil {
		t.Fatalf("Folder: %v", err)
	}
	want, err := filepath.EvalSymlinks(realDir)
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Fatalf("Folder() = %q, want %q", got, want)
	}
}

func TestFolderEnvironmentValueWins(t *testing.T) {
	overrideDir := filepath.Join(t.TempDir(), "custom-folder")
	t.Setenv("ZE_FOLDER", overrideDir)
	env.ResetCache()
	t.Cleanup(env.ResetCache)

	prev := executablePathFn
	executablePathFn = func() (string, error) {
		t.Fatal("executablePathFn called when EnvFolder is set")
		return "", nil
	}
	t.Cleanup(func() { executablePathFn = prev })

	got, err := Folder()
	if err != nil {
		t.Fatalf("Folder: %v", err)
	}
	if got != overrideDir {
		t.Fatalf("Folder() = %q, want %q", got, overrideDir)
	}
}
