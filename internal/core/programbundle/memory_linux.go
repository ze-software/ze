// Design: docs/architecture/core-design.md -- a bundled program that starts from memory files.
// Overview: memory.go -- the request, the loaded program and its command.
package programbundle

import (
	"errors"
	"fmt"
	"os"
	"runtime"
	"strings"
	"syscall"

	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/core/crashlog"
)

const (
	memorySeals = unix.F_SEAL_SEAL | unix.F_SEAL_SHRINK | unix.F_SEAL_GROW | unix.F_SEAL_WRITE

	// memoryTableNumber is where the interception library looks for the table. The
	// two below are the numbers that it accepts for any other memory file.
	memoryTableNumber = 1000
	memoryNumberMin   = 3
	memoryNumberMax   = memoryTableNumber - 1

	memoryNoexecSetting = "/proc/sys/vm/memfd_noexec"
	// memoryNoexecForbids is the value at which the kernel refuses MFD_EXEC.
	memoryNoexecForbids = "2"
)

// CheckMemoryStart asks the kernel for one small executable memory file, and
// gives it back. An error has the kinds that LoadMemory has. It costs a few
// system calls, so a component can ask before it accepts a configuration.
func CheckMemoryStart() error {
	file, err := createMemoryFile("ze-memory-check")
	if err != nil {
		return fmt.Errorf("make a memory file: %w", err)
	}
	defer file.Close() //nolint:errcheck // One byte that nobody reads: nothing is lost.
	if _, err := file.WriteAt([]byte{0}, 0); err != nil {
		return fmt.Errorf("write a memory file: %w", memoryShortage(err))
	}
	if err := sealMemoryFile(file); err != nil {
		return fmt.Errorf("seal a memory file: %w", err)
	}
	if err := checkExecutableMapping(file); err != nil {
		return fmt.Errorf("map a memory file as a program: %w", err)
	}
	return nil
}

// Become replaces this process with the program, started with args. It returns
// only when the kernel refused, and p is then as before: the caller MUST still
// call Close. LD_PRELOAD, LD_LIBRARY_PATH and LD_AUDIT are taken out of environ,
// because each makes the loader take a library from the host.
//
// Until here every memory file is close-on-exec, so no other child of Ze gets
// one. The interception library sets the flag again in the new program. In
// between, ForkLock keeps another goroutine from starting a child.
func (p *MemoryProgram) Become(environ []string, args ...string) error {
	defer runtime.KeepAlive(p) // The files close when p is collected.
	path, argv := p.Command(args...)
	files := p.open()

	syscall.ForkLock.Lock()
	defer syscall.ForkLock.Unlock()
	if err := setDescriptorFlags(files, 0); err != nil {
		return errors.Join(err, setDescriptorFlags(files, unix.FD_CLOEXEC))
	}
	err := crashlog.Exec(path, argv, withoutLoaderFiles(environ))
	err = fmt.Errorf("start %s from memory: %w", p.name, memoryPolicy(memoryShortage(err)))
	return errors.Join(err, setDescriptorFlags(files, unix.FD_CLOEXEC))
}

// withoutLoaderFiles drops the variables that make the loader take a library
// from the host. LD_PRELOAD would even come before the interception library.
func withoutLoaderFiles(environ []string) []string {
	kept := make([]string, 0, len(environ))
	for _, variable := range environ {
		name, _, _ := strings.Cut(variable, "=")
		switch name {
		case "LD_PRELOAD", "LD_LIBRARY_PATH", "LD_AUDIT":
			continue
		}
		kept = append(kept, variable)
	}
	return kept
}

func setDescriptorFlags(files []*os.File, flags int) error {
	for _, file := range files {
		if _, err := unix.FcntlInt(file.Fd(), unix.F_SETFD, flags); err != nil {
			return fmt.Errorf("set the descriptor flags of the memory file %s: %w", file.Name(), err)
		}
	}
	return nil
}

// createMemoryFile answers a memory file under any number. A router that has many
// files open gets a high one, and CheckMemoryStart MUST NOT refuse it for that: the
// start command is another process, which has few files open.
func createMemoryFile(name string) (*os.File, error) {
	number, err := unix.MemfdCreate(name, unix.MFD_CLOEXEC|unix.MFD_ALLOW_SEALING|unix.MFD_EXEC)
	if err != nil {
		return nil, memoryRefusal(err, os.ReadFile)
	}
	return os.NewFile(uintptr(number), name), nil
}

// createListedFile is createMemoryFile for a file that goes into the table, where
// the interception library accepts only the numbers below that of the table.
func createListedFile(name string) (*os.File, error) {
	file, err := createMemoryFile(name)
	if err != nil {
		return nil, err
	}
	number := int(file.Fd())
	if number < memoryNumberMin {
		return nil, errors.Join(errors.New("standard input, output or error of this process is closed"), file.Close())
	}
	if number > memoryNumberMax {
		return nil, errors.Join(fmt.Errorf("this process has too many open files: the next one is number %d, and a memory file can have %d at most", number, memoryNumberMax), file.Close())
	}
	return file, nil
}

// memoryRefusal gives the kernel's answer to memfd_create its kind.
//
// EACCES is what the setting answers, and also what a security policy answers.
// The two need different commands from the operator, so the setting is read. When
// it cannot be read, neither cause is claimed.
func memoryRefusal(err error, readFile func(string) ([]byte, error)) error {
	switch {
	case errors.Is(err, unix.EINVAL), errors.Is(err, unix.ENOSYS):
		return fmt.Errorf("%w: %w", ErrMemoryUnsupported, err)
	case errors.Is(err, unix.EACCES):
		setting, readErr := readFile(memoryNoexecSetting)
		if readErr != nil {
			return fmt.Errorf("%w (the setting vm.memfd_noexec cannot be read: %w)", err, readErr)
		}
		if strings.TrimSpace(string(setting)) == memoryNoexecForbids {
			return fmt.Errorf("%w: %w", ErrMemoryForbidden, err)
		}
	}
	return memoryPolicy(memoryShortage(err))
}

// memoryPolicy gives the answer of a security policy its kind, and answers any
// other error unchanged.
func memoryPolicy(err error) error {
	switch {
	case errors.Is(err, unix.EACCES), errors.Is(err, unix.EPERM):
		return fmt.Errorf("%w: %w", ErrMemoryPolicy, err)
	}
	return err
}

// memoryShortage gives the answer of a full host its kind, and answers any other
// error unchanged.
func memoryShortage(err error) error {
	switch {
	case errors.Is(err, unix.ENOMEM), errors.Is(err, unix.ENOSPC):
		return fmt.Errorf("%w: %w", ErrMemoryShort, err)
	}
	return err
}

func sealMemoryFile(file *os.File) error {
	_, err := unix.FcntlInt(file.Fd(), unix.F_ADD_SEALS, memorySeals)
	return err
}

// checkExecutableMapping maps the first page of file as code, which is what the
// kernel and the loader do with it. A security policy that forbids it is then
// reported by Ze, and not by the loader in words that nobody can act on.
func checkExecutableMapping(file *os.File) error {
	page, err := unix.Mmap(int(file.Fd()), 0, os.Getpagesize(), unix.PROT_READ|unix.PROT_EXEC, unix.MAP_PRIVATE)
	if err != nil {
		return memoryPolicy(memoryShortage(err))
	}
	return unix.Munmap(page)
}

// placeMemoryTable answers draft under the number at which the interception
// library looks for it. F_DUPFD takes the first free number from there on, so it
// never closes a file that already has the number, as dup2 would.
func placeMemoryTable(draft *os.File) (*os.File, error) {
	number, err := unix.FcntlInt(draft.Fd(), unix.F_DUPFD_CLOEXEC, memoryTableNumber)
	if err != nil {
		return nil, fmt.Errorf("give the list of memory files the number %d: %w", memoryTableNumber, err)
	}
	table := os.NewFile(uintptr(number), draft.Name())
	if number != memoryTableNumber {
		return nil, errors.Join(fmt.Errorf("the list of memory files needs the number %d, and another open file of this process has it", memoryTableNumber), table.Close())
	}
	return table, nil
}
