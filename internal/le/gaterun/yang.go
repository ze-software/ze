// Design: docs/architecture/config/yang-config-design.md -- build-time YANG cache admission.
// Related: gaterun.go -- streaming gate command execution.

package gaterun

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	lepath "github.com/ze-software/ze/internal/le/le/path"
	yangglue "github.com/ze-software/ze/internal/le/yang/glue"
)

const (
	goCommandName       = "go"
	runVerb             = "run"
	yangGeneratorPath   = "internal/le/yang/glue/gen"
	stdpatchProgramPath = "internal/le/go/stdpatch/goroot"
)

// goYANGBuildCommands names the Go verbs whose compilation requires the
// checkout's built-in YANG cache to be prepared first.
var goYANGBuildCommands = [...]string{"build", runVerb, "test", "vet"}

// ensureBuildCacheFn prepares the checkout's compiled YANG cache. A package
// var so unit tests can observe preparation without running a full compiler.
var ensureBuildCacheFn = yangglue.EnsureBuildCache

// prepareGoYANG ensures the built-in YANG cache is ready when argv invokes a
// Go compile, run, test, or vet command inside a Ze checkout that carries the
// cache producer. Non-Go commands, foreign modules, and older checkouts pass
// through unchanged.
func prepareGoYANG(ctx context.Context, argv []string, dir string) error {
	args, changedDir := directGoArgs(argv)
	if len(args) == 0 {
		return nil
	}
	// refuse-by-default: guards StreamTee -- let non-compiling Go subcommands run directly.
	if !slices.Contains(goYANGBuildCommands[:], args[0]) {
		return nil
	}
	commandDir, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	targetDir := commandDir
	if changedDir != "" {
		if filepath.IsAbs(changedDir) {
			targetDir = filepath.Clean(changedDir)
		} else {
			targetDir = filepath.Join(commandDir, changedDir)
		}
	}
	targetDir, err = filepath.EvalSymlinks(targetDir)
	// refuse-by-default: guards StreamTee -- Go reports an invalid command directory.
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	root, err := goYANGRoot(targetDir)
	if err != nil {
		return err
	}
	if root == "" {
		return nil
	}
	if args[0] == runVerb && runsYANGBootstrap(root, targetDir, args[1:]) {
		return nil
	}
	_, err = ensureBuildCacheFn(ctx, root)
	return err
}

// directGoArgs recognizes a direct Go invocation and its optional leading
// -C directory flag. Go validates the remainder of the command line.
func directGoArgs(argv []string) (args []string, directory string) {
	if len(argv) < 2 {
		return nil, ""
	}
	if filepath.Base(argv[0]) != goCommandName {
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

// goYANGRoot stops at the nearest module, including a foreign module nested in
// the checkout. A Ze revision without the cache marker predates ensure.
func goYANGRoot(dir string) (string, error) {
	for {
		_, err := os.Stat(filepath.Join(dir, "go.mod"))
		if err == nil {
			break
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return "", err
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", nil
		}
		dir = parent
	}
	if !lepath.IsCheckout(dir) {
		return "", nil
	}
	_, err := os.Stat(filepath.Join(dir, yangglue.CompilerCacheMarker))
	// refuse-by-default: guards prepareGoYANG -- older source trees have no ensure command.
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return dir, nil
}

// runsYANGBootstrap skips explicit calls to either standalone generator, whose
// purpose is to prepare a checkout before its Go packages can compile.
func runsYANGBootstrap(root, dir string, args []string) bool {
	for len(args) > 0 {
		arg := args[0]
		args = args[1:]
		if name, ok := strings.CutPrefix(arg, "-"); ok {
			name, _, assigned := strings.Cut(strings.TrimPrefix(name, "-"), "=")
			if !assigned && goRunFlagTakesValue(name) && len(args) > 0 {
				args = args[1:]
			}
			continue
		}
		target, _, _ := strings.Cut(arg, "@")
		switch target {
		case "github.com/ze-software/ze/" + yangGeneratorPath, "github.com/ze-software/ze/" + stdpatchProgramPath:
			return true
		}
		if !filepath.IsAbs(target) {
			target = filepath.Join(dir, target)
		}
		target = filepath.Clean(target)
		if filepath.Ext(target) == ".go" {
			target = filepath.Dir(target)
		}
		if target == filepath.Join(root, yangGeneratorPath) {
			return true
		}
		return target == filepath.Join(root, stdpatchProgramPath)
	}
	return false
}

// goRunFlagTakesValue reports whether a `go run` build flag consumes the
// following argument when written without an inline `=`.
func goRunFlagTakesValue(name string) bool {
	switch name {
	case "C", "asmflags", "buildmode", "buildvcs", "compiler", "covermode",
		"coverpkg", "exec", "gccgoflags", "gcflags", "installsuffix", "ldflags",
		"mod", "modfile", "overlay", "p", "pgo", "pkgdir", "tags", "toolexec":
		return true
	default:
		return false
	}
}
