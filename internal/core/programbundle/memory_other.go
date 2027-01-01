//go:build !linux

// Design: docs/architecture/core-design.md -- a bundled program that starts from memory files.
// Overview: memory.go -- the request, the loaded program and its command.
package programbundle

import (
	"fmt"
	"os"
)

// errNotLinux is what each function below answers. LoadMemory meets it at the
// first file, so nothing past createListedFile runs on this platform.
var errNotLinux = fmt.Errorf("%w: only Linux starts a program from memory files", ErrMemoryUnsupported)

// CheckMemoryStart says whether this host starts programs from memory. Only
// Linux does.
func CheckMemoryStart() error { return errNotLinux }

// Become starts the program in place of this process, on Linux alone.
func (p *MemoryProgram) Become(_ []string, _ ...string) error { return errNotLinux }

func createMemoryFile(string) (*os.File, error) { return nil, errNotLinux }

func createListedFile(string) (*os.File, error) { return nil, errNotLinux }

func sealMemoryFile(*os.File) error { return errNotLinux }

func checkExecutableMapping(*os.File) error { return errNotLinux }

func placeMemoryTable(*os.File) (*os.File, error) { return nil, errNotLinux }

// memoryShortage answers err unchanged: no memory file is ever written here.
func memoryShortage(err error) error { return err }
