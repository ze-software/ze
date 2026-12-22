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
	"slices"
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

// testTempDir is the temp dir resolver commandEnvironment calls; a test
// replaces it with a directory of its own, so it never touches the user's
// real one.
var testTempDir = gotoolchain.TestTempDir

// commandEnvironment gives a direct Go command what a native action's Go
// command gets (gotoolchain.Environment): every go subcommand the temp dir the
// store trim reaps (gotoolchain.Overrides), and a build, test, vet, run or
// list the -trimpath GOFLAGS entry, asked of the go that argv names
// (gotoolchain.TrimpathGoFlagsFor), so it reuses the compiles of every other
// checkout path. A direct Go test is also isolated from the launching le's
// identity and gets the CGO setting its race flag needs. Any other command
// keeps its environment whole. ctx is the caller's signal root: a done ctx
// starts no `go env GOFLAGS` query.
//
// When Go cannot answer its effective GOFLAGS, the command runs without
// -trimpath, as a native one does (gotoolchain.ReportTrimpathLoss), except a
// test whose argv does not decide its race flag: that answer is refused,
// because its CGO setting cannot be chosen without it.
func commandEnvironment(ctx context.Context, argv []string, dir string, environ []string) ([]string, error) {
	if environ == nil {
		environ = os.Environ()
	}
	args, _ := directGoArgs(argv)
	if len(args) == 0 {
		return environ, nil
	}
	// Clipped, so no entry appended below lands in the caller's spare capacity.
	child := slices.Clip(environ)
	if !goCompiles(args[0]) {
		return withGoTemp(child), nil
	}
	child, flags, flagsErr := withTrimpath(ctx, argv[:len(argv)-len(args)], dir, child)
	if args[0] != goTestCommand {
		if flagsErr != nil {
			gotoolchain.ReportTrimpathLoss(ctx, flagsErr)
		}
		return withGoTemp(child), nil
	}
	race, explicit := goTestRace(args[1:], false)
	if flagsErr != nil {
		if !explicit {
			return nil, fmt.Errorf("resolve Go test GOFLAGS: %w", flagsErr)
		}
		gotoolchain.ReportTrimpathLoss(ctx, flagsErr)
	}
	if !explicit {
		race = goFlagsRace(flags)
	}
	isolated := withGoTemp(env.Without(child, "ze.repo.root", "ze.le.build.name"))
	if race {
		return append(isolated, "CGO_ENABLED=1"), nil
	}
	return append(isolated, "CGO_ENABLED=0"), nil
}

// The go subcommands this file and go_yang.go branch on. They are words of
// the go command, not keywords of `le job` (runVerb is the le keyword).
const (
	goBuildCommand = "build"
	goTestCommand  = "test"
	goVetCommand   = "vet"
	goRunCommand   = "run"
)

// procsPrefix starts the environment entry that caps a Go process's threads.
const procsPrefix = "GOMAXPROCS="

// shareEnvironment gives a Go command typed after `./le job run` the core
// share a native action's test run gets (gotoolchain.CoresPerJob): GOMAXPROCS,
// and through GOFLAGS the -p that goes with it (gotoolchain.PackageShare).
// Without it such a command takes one slot and every core of the machine. A
// caller that exported GOMAXPROCS has sized the run, so its environment stands
// whole, as does that of any command that is not a compiling go command. When
// Go cannot answer its GOFLAGS the thread cap is still set and -p is left to
// Go's default; commandEnvironment, which asks again, reports that loss.
func shareEnvironment(argv, environ []string) []string {
	args, _ := directGoArgs(argv)
	if len(args) == 0 {
		return environ
	}
	if !goCompiles(args[0]) {
		return environ
	}
	for _, entry := range environ {
		if value, found := strings.CutPrefix(entry, procsPrefix); found && value != "" {
			return environ
		}
	}
	procs := gotoolchain.CoresPerJob()
	shared := append(slices.Clip(environ), procsPrefix+strconv.Itoa(procs))
	goCommand := argv[:len(argv)-len(args)]
	flags, err := gotoolchain.TrimpathGoFlagsFor(context.Background(), goCommand, shared, "")
	if err != nil {
		return shared
	}
	return append(shared, gotoolchain.PackageShare(flags, gotoolchain.PackagesPerJob(procs)))
}

// goCompiles reports whether a go subcommand compiles packages, so that
// -trimpath decides which cached compiles it reuses.
func goCompiles(subcommand string) bool {
	switch subcommand {
	case goBuildCommand, goTestCommand, goVetCommand, goRunCommand, "list":
		return true
	}
	return false
}

// goFlagsPrefix starts the environment entry the go command reads its default
// flags from.
const goFlagsPrefix = "GOFLAGS="

// withTrimpath answers environ with the GOFLAGS entry
// gotoolchain.TrimpathGoFlagsFor answers for the go command goCommand as its
// only GOFLAGS entry, and that entry's value, which a test's race decision
// reads. When Go cannot answer, it answers environ unchanged and the error.
// It never writes into environ's backing array.
func withTrimpath(ctx context.Context, goCommand []string, dir string, environ []string) ([]string, string, error) {
	entry, err := gotoolchain.TrimpathGoFlagsFor(ctx, goCommand, environ, dir)
	if err != nil {
		return environ, "", err
	}
	child := make([]string, 0, len(environ)+1)
	for _, item := range environ {
		if !strings.HasPrefix(item, goFlagsPrefix) {
			child = append(child, item)
		}
	}
	return append(child, entry), strings.TrimPrefix(entry, goFlagsPrefix), nil
}

// withGoTemp appends the GOTMPDIR entry of the temp dir every Go command le
// starts gets (gotoolchain.Overrides), when there is one. Like GOCACHE, a
// GOTMPDIR the caller exported loses to it: os/exec gives the child the last
// of two entries. The caller passes a slice it may append to.
func withGoTemp(environ []string) []string {
	goTemp := testTempDir()
	if goTemp == "" {
		return environ
	}
	return append(environ, "GOTMPDIR="+goTemp)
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
