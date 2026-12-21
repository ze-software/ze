// Design: docs/architecture/container/runtime.md -- the test store and its fixture image

package main

import (
	"os"
	"path/filepath"
	"testing"
)

// VALIDATES: fillFile writes the exact requested count of non-zero bytes
// across multiple 64 KiB chunks and a trailing partial chunk, and rejects
// empty paths, non-positive byte counts, and directory paths.
func TestFillFileWritesNonZeroBytesAndRejectsInvalidArgs(t *testing.T) {
	dir := t.TempDir()
	targetPath := filepath.Join(dir, "payload")
	const want int64 = fillChunkSize*2 + 123

	written, err := fillFile(targetPath, want)
	if err != nil {
		t.Fatalf("fillFile(%q, %d) unexpected error: %v", targetPath, want, err)
	}
	if written != want {
		t.Fatalf("fillFile wrote %d bytes, want %d", written, want)
	}
	data, err := os.ReadFile(targetPath) //nolint:gosec // test temp file
	if err != nil {
		t.Fatalf("ReadFile(%q) failed: %v", targetPath, err)
	}
	if int64(len(data)) != want {
		t.Fatalf("file length = %d, want %d", len(data), want)
	}
	for i, b := range data {
		if b != fillPattern {
			t.Fatalf("byte %d = 0x%02x, want 0x%02x", i, b, fillPattern)
		}
	}

	if _, err := fillFile("", 16); err == nil {
		t.Fatal("fillFile with empty path succeeded, want error")
	}
	if _, err := fillFile(targetPath, 0); err == nil {
		t.Fatal("fillFile with zero byte count succeeded, want error")
	}
	if _, err := fillFile(targetPath, -1); err == nil {
		t.Fatal("fillFile with negative byte count succeeded, want error")
	}
	if _, err := fillFile(dir, 16); err == nil {
		t.Fatal("fillFile targeting a directory succeeded, want error")
	}
}
