// Design: docs/architecture/core-design.md -- child process exit and signal propagation
// Related: job.go -- admitted jobs use the same signal forwarding primitive
package job

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/seedinit"
	"github.com/ze-software/ze/internal/le/gaterun"
	gotoolchain "github.com/ze-software/ze/internal/le/go/toolchain"
)

// ProcessIO specifies the streams and environment for one child process.
type ProcessIO struct {
	// Executable pins the program independently of argv[0]. The caller MUST
	// keep it open until RunProcess returns. Nil selects ordinary path execution.
	Executable *os.File
	// SeedDirectory is borrowed until RunProcess returns. It is inherited at
	// fd 4 only beside a held executable at fd 3, for the two init children.
	SeedDirectory *os.File
	Dir           string
	Environ       []string
	Stdin         io.Reader
	Stdout        io.Writer
	Stderr        io.Writer
}

// RunProcess starts one child, forwards SIGINT and SIGTERM, waits, and returns
// the shell-compatible child status. A start error returns CannotStart and the
// error. A child failure is a verdict, not a start error.
func RunProcess(argv []string, processIO ProcessIO) (int, error) {
	return runProcess(argv, processIO, processExecutable)
}

// runProcess owns preparation through reap and cleanup. Tests exercise the
// portable preparation path here even when the host is Linux.
func runProcess(argv []string, processIO ProcessIO, prepare func(*exec.Cmd, *os.File) (func() error, error)) (code int, retErr error) {
	if len(argv) == 0 {
		return gaterun.CannotStart, ErrNoCommand
	}
	// RunProcess holds no signal root: it forwards signals to the child itself.
	environ, err := commandEnvironment(context.Background(), argv, processIO.Dir, processIO.Environ)
	if err != nil {
		return gaterun.CannotStart, err
	}
	//nolint:gosec // argv is the caller's command; le is a build-host tool
	cmd := exec.CommandContext(context.Background(), argv[0], argv[1:]...)
	cmd.Dir = processIO.Dir
	cmd.Env = environ
	cmd.Stdin = processIO.Stdin
	cmd.Stdout = processIO.Stdout
	cmd.Stderr = processIO.Stderr
	cleanup, err := prepare(cmd, processIO.Executable)
	if err != nil {
		return gaterun.CannotStart, err
	}
	if cleanup != nil {
		defer func() { retErr = errors.Join(retErr, cleanup()) }()
	}
	if processIO.SeedDirectory != nil {
		if len(cmd.ExtraFiles) != 1 {
			return gaterun.CannotStart, fmt.Errorf("session directory requires the held executable in fd 3")
		}
		cmd.Env, err = seedinit.Environment(cmd.Env, filepath.Clean(processIO.SeedDirectory.Name()))
		if err != nil {
			return gaterun.CannotStart, err
		}
		cmd.ExtraFiles = append(cmd.ExtraFiles, processIO.SeedDirectory)
	}
	if err := cmd.Start(); err != nil {
		return gaterun.CannotStart, err
	}
	stop := forwardSignals(cmd)
	err = cmd.Wait()
	stop()
	if err != nil {
		return gaterun.ExitCode(err), nil
	}
	return 0, nil
}

// testTempDir is the test temp resolver commandEnvironment calls; a test
// replaces it with a directory of its own, so it never touches the real ~/.zt.
var testTempDir = gotoolchain.TestTempDir

// commandEnvironment isolates direct Go tests and selects CGO for their race
// flag. Other commands retain their launch context and CGO setting. ctx is
// the caller's signal root: a done ctx starts no `go env GOFLAGS` query.
func commandEnvironment(ctx context.Context, argv []string, dir string, environ []string) ([]string, error) {
	if environ == nil {
		environ = os.Environ()
	}
	args, _ := directGoArgs(argv)
	if len(args) == 0 {
		return environ, nil
	}
	if args[0] != "test" {
		return environ, nil
	}
	race, explicit := goTestRace(args[1:], false)
	if !explicit {
		flags, err := gotoolchain.EffectiveGoFlags(ctx, argv[:len(argv)-len(args)], dir, environ)
		if err != nil {
			return nil, fmt.Errorf("resolve Go test GOFLAGS: %w", err)
		}
		race = goFlagsRace(flags)
	}
	isolated := env.Without(environ, "ze.repo.root", "ze.le.build.name")
	// The same test temp dir a native test action gets (gotoolchain.Overrides).
	if testTemp := testTempDir(); testTemp != "" {
		isolated = append(isolated, "GOTMPDIR="+testTemp)
	}
	if race {
		return append(isolated, "CGO_ENABLED=1"), nil
	}
	return append(isolated, "CGO_ENABLED=0"), nil
}

// directGoArgs recognizes a direct Go invocation and its optional leading
// directory flag. Go still validates the rest of the command line.
func directGoArgs(argv []string) (args []string, directory string) {
	if len(argv) < 2 {
		return nil, ""
	}
	if filepath.Base(argv[0]) != "go" {
		return nil, ""
	}
	args = argv[1:]
	if args[0] == "-C" {
		if len(args) < 3 {
			return nil, ""
		}
		return args[2:], args[1]
	}
	if after, ok := strings.CutPrefix(args[0], "-C="); ok {
		return args[1:], after
	}
	return args, ""
}

// goTestPackagePhase distinguishes package operands from positional test args.
type goTestPackagePhase uint8

const (
	goTestPackageUnspecified goTestPackagePhase = iota
	goTestPackagePending
	goTestPackageCollecting
	goTestPackageComplete
)

// goTestRace follows Go's testFlags package-list and flag-value boundaries.
// The scan is bounded by argv. Go retains responsibility for flag validation.
func goTestRace(args []string, race bool) (bool, bool) {
	explicit := false
	packages := goTestPackagePending
	unknownValue := false
	for len(args) > 0 {
		arg := args[0]
		args = args[1:]
		afterUnknown := unknownValue
		unknownValue = false
		if arg == "-args" {
			break
		}
		if arg == "--args" {
			break
		}
		if arg == "--" {
			break
		}
		isFlag := strings.HasPrefix(arg, "-") && arg != "-"
		if !isFlag {
			switch packages {
			case goTestPackageUnspecified:
				panic("BUG: Go test package phase is unspecified")
			case goTestPackagePending, goTestPackageCollecting:
				packages = goTestPackageCollecting
			case goTestPackageComplete:
				if !afterUnknown {
					return race, explicit
				}
			default:
				panic("BUG: unknown Go test package phase")
			}
			continue
		}
		if packages == goTestPackageCollecting {
			packages = goTestPackageComplete
		}
		name, value, assigned := strings.Cut(strings.TrimPrefix(strings.TrimPrefix(arg, "-"), "-"), "=")
		if name == "race" {
			explicit = true
			if !assigned {
				race = true
				continue
			}
			enabled, err := strconv.ParseBool(value)
			if err != nil {
				// The unchanged argv lets Go report the invalid boolean.
				return false, explicit
			}
			race = enabled
			continue
		}
		if goTestFlagTakesValue(name) {
			if !assigned {
				if len(args) > 0 {
					args = args[1:]
				}
			}
			continue
		}
		if goTestFlagBoolean(name) {
			continue
		}
		// Go forwards unknown flags and allows their next positional operand
		// to be a value, but closes the package list even without any packages.
		packages = goTestPackageComplete
		unknownValue = !assigned
	}
	return race, explicit
}

// goFlagsRace reads effective GOFLAGS. Go quotes whole fields with single/double
// quotes and does no unescaping; a shell lexer would interpret a different
// language. Each loop consumes a field or stops, bounded by the setting's
// length. Go reports malformed input.
func goFlagsRace(flags string) bool {
	race := false
	for flags != "" {
		flags = strings.TrimLeft(flags, " \t\r\n")
		if flags == "" {
			break
		}
		var field string
		if flags[0] == '\'' || flags[0] == '"' {
			end := strings.IndexByte(flags[1:], flags[0])
			if end < 0 {
				// Go rejects an unterminated quoted field before compiling.
				return false
			}
			field = flags[1 : end+1]
			flags = flags[end+2:]
		} else {
			end := strings.IndexAny(flags, " \t\r\n")
			if end < 0 {
				end = len(flags)
			}
			field = flags[:end]
			flags = flags[end:]
		}
		race, _ = goTestRace([]string{field}, race)
	}
	return race
}

// goTestFlagTakesValue prevents a value such as "-run -race" from enabling
// instrumentation. These are Go's value-taking build and forwarded test flags;
// unknown flags stay Go's responsibility rather than becoming job options.
func goTestFlagTakesValue(name string) bool {
	switch name {
	case "C", "p", "asmflags", "compiler", "buildmode", "gcflags", "gccgoflags",
		"mod", "modfile", "overlay", "installsuffix", "ldflags", "pgo", "pkgdir",
		"tags", "toolexec", "debug-actiongraph", "debug-runtime-trace", "debug-trace",
		"covermode", "coverpkg", "o", "exec", "vet":
		return true
	}
	switch strings.TrimPrefix(name, "test.") {
	case "bench", "benchtime", "blockprofile", "blockprofilerate", "count", "cpu",
		"cpuprofile", "fuzz", "list", "memprofile", "memprofilerate", "mutexprofile",
		"mutexprofilefraction", "outputdir", "parallel", runVerb, "skip", "timeout",
		"fuzztime", "fuzzminimizetime", "trace", "shuffle", "coverprofile":
		return true
	}
	return false
}

// goTestFlagBoolean identifies recognized flags that do not take a following
// value. Unknown test flags have different positional-argument semantics.
func goTestFlagBoolean(name string) bool {
	switch name {
	case "a", "n", "x", "asan", "buildvcs", "linkshared", "msan", "trimpath",
		"work", "modcacherw", "cover", "c", "json":
		return true
	}
	switch strings.TrimPrefix(name, "test.") {
	case "artifacts", "benchmem", "failfast", "fullpath", "short", "v":
		return true
	}
	return false
}
