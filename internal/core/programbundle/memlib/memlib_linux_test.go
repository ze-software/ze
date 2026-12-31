//go:build linux && (amd64 || arm64)

package memlib

import (
	"bytes"
	"debug/elf"
	"os"
	"runtime"
	"testing"
)

// VALIDATES: a build embeds the library of its own architecture, and each
// caller gets a copy.
// PREVENTS: an arm64 ze that carries the amd64 library, which the loader would
// refuse on the router and nowhere before.
func TestLibraryIsTheFileOfThisArchitecture(t *testing.T) {
	want, err := os.ReadFile("memlib-" + runtime.GOARCH + ".so")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(Library(), want) {
		t.Fatalf("the embedded library is not memlib-%s.so", runtime.GOARCH)
	}
	file, err := elf.NewFile(bytes.NewReader(Library()))
	if err != nil {
		t.Fatal(err)
	}
	machine := map[string]elf.Machine{"amd64": elf.EM_X86_64, "arm64": elf.EM_AARCH64}[runtime.GOARCH]
	if file.Machine != machine {
		t.Errorf("the embedded library is for %s, want %s", file.Machine, machine)
	}
	Library()[0] = 0
	if Library()[0] == 0 {
		t.Error("one caller changed the library of the next one")
	}
}
