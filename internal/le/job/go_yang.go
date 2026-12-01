// Design: docs/architecture/config/yang-config-design.md -- build-time YANG cache admission.
// Related: process.go -- direct Go invocation and environment selection.

package job

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/core/env"
	lepath "github.com/ze-software/ze/internal/le/le/path"
)

const (
	yangCacheSource     = "internal/le/yang/glue/cache.go"
	yangGeneratorPath   = "internal/le/yang/glue/gen"
	stdpatchProgramPath = "internal/le/go/stdpatch/goroot"
)

// goYANGBuildCommands names the Go verbs this job boundary prepares.
var goYANGBuildCommands = [...]string{"build", runVerb, "test", "vet"}

// GoYANGPreparation is the standalone command that checks the target's schema cache.
type GoYANGPreparation struct {
	Argv    []string
	Dir     string
	Environ []string
}

// PrepareGoYANG plans the standalone generator in the tree Go will compile.
// A nil plan means the command can run without preparing a cache.
//
//nolint:nilnil // A missing preparation is a successful admission decision.
func PrepareGoYANG(argv []string, dir string, environ []string) (*GoYANGPreparation, error) {
	args, changedDirectory := directGoArgs(argv)
	if len(args) == 0 {
		return nil, nil
	}
	// refuse-by-default: guards stream -- let metadata queries and other Go verbs run directly.
	if !slices.Contains(goYANGBuildCommands[:], args[0]) {
		return nil, nil
	}
	if dryRun() {
		return nil, nil
	}
	commandDir, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	targetDir := commandDir
	if changedDirectory != "" {
		if filepath.IsAbs(changedDirectory) {
			targetDir = filepath.Clean(changedDirectory)
		} else {
			targetDir = filepath.Join(commandDir, changedDirectory)
		}
	}
	targetDir, err = filepath.EvalSymlinks(targetDir)
	// refuse-by-default: guards stream -- Go reports an invalid command directory.
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	root, err := goYANGRoot(targetDir)
	if err != nil {
		return nil, err
	}
	if root == "" {
		return nil, nil
	}
	if args[0] == "run" && runsYANGBootstrap(root, targetDir, args[1:]) {
		return nil, nil
	}

	program := argv[0]
	if !filepath.IsAbs(program) && strings.ContainsRune(program, filepath.Separator) {
		program = filepath.Join(commandDir, program)
	}
	host := env.Without(environ, "GOOS", "GOARCH", "GOARM", "GOARM64", "GOAMD64",
		"GO386", "GOMIPS", "GOMIPS64", "GOPPC64", "GORISCV64", "GOWASM", "CGO_ENABLED")
	return &GoYANGPreparation{
		Argv:    []string{program, "run", "./" + yangGeneratorPath, "ensure"},
		Dir:     root,
		Environ: append(host, "CGO_ENABLED=0", "GOOS="+runtime.GOOS, "GOARCH="+runtime.GOARCH),
	}, nil
}

// goYANGRoot stops at the nearest module, including a foreign module nested
// in the checkout. A Ze version without the cache source predates ensure.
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
	_, err := os.Stat(filepath.Join(dir, yangCacheSource))
	// refuse-by-default: guards PrepareGoYANG -- older source trees have no ensure command.
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return dir, nil
}

// runsYANGBootstrap skips explicit calls to either standalone generator,
// whose purpose is to prepare a checkout before its Go packages can compile.
func runsYANGBootstrap(root, dir string, args []string) bool {
	for len(args) > 0 {
		arg := args[0]
		args = args[1:]
		if name, ok := strings.CutPrefix(arg, "-"); ok {
			name, _, assigned := strings.Cut(strings.TrimPrefix(name, "-"), "=")
			if !assigned && goTestFlagTakesValue(name) && len(args) > 0 {
				args = args[1:]
			}
			continue
		}
		path, _, _ := strings.Cut(arg, "@")
		switch path {
		case "github.com/ze-software/ze/" + yangGeneratorPath, "github.com/ze-software/ze/" + stdpatchProgramPath:
			return true
		}
		if !filepath.IsAbs(path) {
			path = filepath.Join(dir, path)
		}
		path = filepath.Clean(path)
		if filepath.Ext(path) == ".go" {
			path = filepath.Dir(path)
		}
		return path == filepath.Join(root, yangGeneratorPath) || path == filepath.Join(root, stdpatchProgramPath)
	}
	return false
}
