// Design: docs/functional-tests.md -- kernel module tests, a modprobe that records what Ze ran
// Related: register_fake_modprobe.go -- the registration, and the entry of the stand-in

package fixture

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	fakeModprobeUsage = "usage: plugin/fake-modprobe append|record [missing <module>]"
	// fakeModprobePrefix and a mode are the name the stand-in is started under.
	fakeModprobePrefix = "ze-fake-modprobe-"
	// fakeModprobeAppend makes a load succeed: the module joins proc/modules.
	fakeModprobeAppend = "append"
	// fakeModprobeRecord changes nothing but the log, for a test in which Ze
	// must start no modprobe at all.
	fakeModprobeRecord = "record"
	// fakeModprobeLog holds one line a call: its arguments, joined by a space.
	fakeModprobeLog = "modprobe.log"
	// fakeModprobeMissing holds the one module the stand-in cannot find.
	fakeModprobeMissing = "modprobe.missing"
	// trialModuleName identifies the synthetic module requested to prove
	// the stand-in runs and records its arguments.
	trialModuleName = "ze_fixture_trial"
)

// fakeModprobeMode answers the mode a program name asks for, and false for
// every name that is not the stand-in's.
func fakeModprobeMode(program string) (string, bool) {
	mode, named := strings.CutPrefix(filepath.Base(program), fakeModprobePrefix)
	if !named {
		return "", false
	}
	switch mode {
	case fakeModprobeAppend, fakeModprobeRecord:
		return mode, true
	default: // a file can carry any name
		return "", false
	}
}

// fakeModprobe implements `le test fixture plugin/fake-modprobe`. The step runs
// in the test's work directory, which holds the proc tree Ze reads.
func fakeModprobe(ctx context.Context, args []string) error {
	mode, missing, err := parseFakeModprobe(args)
	if err != nil {
		return err
	}
	directory, err := linkFreeWorkdir()
	if err != nil {
		return err
	}
	executable, err := os.Executable()
	if err != nil {
		return fmt.Errorf("name this executable: %w", err)
	}
	link := filepath.Join(directory, fakeModprobePrefix+mode)
	if err := os.Symlink(executable, link); err != nil {
		return fmt.Errorf("link the stand-in: %w", err)
	}
	if missing != "" {
		if err := busWriteAtomicFile(fakeModprobeMissing, missing+"\n"); err != nil {
			return err
		}
	}
	if mode == fakeModprobeRecord {
		if err := tryFakeModprobe(ctx, link); err != nil {
			return err
		}
	}
	if err := busWriteAtomicFile(filepath.Join("proc", "sys", "kernel", "modprobe"), link+"\n"); err != nil {
		return err
	}
	var tb textbuf.Buffer
	return tb.Str("OK: modprobe is ").Str(link).Byte('\n').StdOut()
}

func parseFakeModprobe(args []string) (mode, missing string, err error) {
	switch len(args) {
	case 1:
	case 3:
		if args[1] != "missing" {
			return "", "", fmt.Errorf("unknown word %q; %s", args[1], fakeModprobeUsage)
		}
		if args[2] == "" {
			return "", "", errors.New("missing names no module; " + fakeModprobeUsage)
		}
		missing = args[2]
	default:
		return "", "", errors.New(fakeModprobeUsage)
	}
	mode, known := fakeModprobeMode(fakeModprobePrefix + args[0])
	if !known {
		return "", "", fmt.Errorf("unknown mode %q; %s", args[0], fakeModprobeUsage)
	}
	return mode, missing, nil
}

// tryFakeModprobe starts the stand-in once and removes the log it wrote. A test
// in record mode asserts that no log exists at its end, which a stand-in that
// cannot start would satisfy too.
func tryFakeModprobe(ctx context.Context, link string) error {
	output, err := exec.CommandContext(ctx, link, "--", trialModuleName).CombinedOutput() //nolint:gosec // the link this step just made to its own executable
	if err != nil {
		return fmt.Errorf("the stand-in does not run: %w: %s", err, output)
	}
	logged, err := os.ReadFile(fakeModprobeLog)
	if err != nil {
		return fmt.Errorf("the stand-in recorded nothing: %w", err)
	}
	if want := "-- " + trialModuleName + "\n"; string(logged) != want {
		return fmt.Errorf("the stand-in recorded %q, want %q", logged, want)
	}
	return os.Remove(fakeModprobeLog)
}

// runFakeModprobe is the stand-in: argv is its own command line, and every file
// it touches is beside the link it was started by.
func runFakeModprobe(mode string, argv []string, stderr io.Writer) int {
	if err := fakeModprobeLoad(mode, argv); err != nil {
		var tb textbuf.Buffer
		_, _ = io.WriteString(stderr, tb.Str("modprobe: FATAL: ").Err(err).Byte('\n').String())
		return 1
	}
	return 0
}

func fakeModprobeLoad(mode string, argv []string) error {
	directory := filepath.Dir(argv[0])
	args := argv[1:]
	if err := appendFixtureLine(filepath.Join(directory, fakeModprobeLog), strings.Join(args, " ")); err != nil {
		return err
	}
	if len(args) == 0 {
		return errors.New("no module named")
	}
	module := args[len(args)-1]
	missing, err := os.ReadFile(filepath.Join(directory, fakeModprobeMissing)) //nolint:gosec // beside the link the setup step made
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	if strings.TrimSpace(string(missing)) == module {
		release, err := os.ReadFile(filepath.Join(directory, "proc", "sys", "kernel", "osrelease")) //nolint:gosec // the test's own proc tree
		if err != nil {
			return err
		}
		return fmt.Errorf("Module %s not found in directory /lib/modules/%s", module, strings.TrimSpace(string(release))) //nolint:revive,staticcheck // the text kmod prints, which Ze reports
	}
	if mode == fakeModprobeRecord {
		return nil
	}
	return appendFixtureLine(filepath.Join(directory, "proc", "modules"), module+" 16384 0 - Live 0x0")
}

// appendFixtureLine adds one line to path, and creates the file if it is absent.
func appendFixtureLine(path, line string) error {
	file, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600) //nolint:gosec // a file of the test's own work directory
	if err != nil {
		return err
	}
	_, writeErr := io.WriteString(file, line+"\n")
	return errors.Join(writeErr, file.Close())
}

// linkFreeWorkdir answers the absolute work directory with every symbolic link
// resolved, as `pwd -P` prints it.
func linkFreeWorkdir() (string, error) {
	directory, err := os.Getwd()
	if err != nil {
		return "", fmt.Errorf("read the work directory: %w", err)
	}
	directory, err = filepath.EvalSymlinks(directory)
	if err != nil {
		return "", fmt.Errorf("resolve the work directory: %w", err)
	}
	return directory, nil
}
