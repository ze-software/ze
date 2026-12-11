//go:build ze_core

package main

import (
	"io"
	"os"
	"testing"

	zeversion "github.com/ze-software/ze/internal/core/version"
)

// TestPrintVersionOneProducer proves AC-14 for the version roots: printVersion,
// which `ze version` and `ze --version` reach, prints zeversion.Answer: the
// release line both routes of show version answer, and the build details
// drawn by zeversion.DrawExtended, the formatter show version's `| extensive`
// drawing uses (judged by TestShowVersionOneProducer and
// TestShowVersionLocalRendersTheBuildDetailsAsLines in
// internal/component/cmd/show).
//
// Method: capture stdout around printVersion, short and extended, and compare
// it with the producer's line.
func TestPrintVersionOneProducer(t *testing.T) {
	release, built := zeversion.Release(), zeversion.BuildDate()
	t.Cleanup(func() { zeversion.Stamp(release, built) })
	zeversion.Stamp("one-producer-release", "2026-11-02T00:00:00Z")

	for _, extended := range []bool{false, true} {
		got := capturePrintVersion(t, extended)
		if want := zeversion.Answer(extended) + "\n"; got != want {
			t.Errorf("extended=%v: printed %q, producer %q", extended, got, want)
		}
	}
}

func capturePrintVersion(t *testing.T, extended bool) string {
	t.Helper()
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	saved := os.Stdout
	os.Stdout = writer
	code := printVersion(extended)
	os.Stdout = saved
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	out, err := io.ReadAll(reader)
	if err != nil {
		t.Fatal(err)
	}
	if code != 0 {
		t.Fatalf("printVersion exit %d", code)
	}
	return string(out)
}
