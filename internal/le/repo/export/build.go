// Design: docs/architecture/testing/tracked-build-gate.md -- building le from what git holds
//
// Related: export.go -- Commit, which materializes the tree this file compiles

package export

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/core/textbuf"
	repofeaturetags "github.com/ze-software/ze/internal/le/repo/featuretags"
)

// BuildLe compiles the cmd/ze le personality of the exported tree at tree
// into binary, with the tree's own feature tags (DaemonBuildTags plus ze_le),
// so the binary is the le that commit would have run.
//
// tree MUST be a directory Commit filled: the build reads vendor/ and the
// tree's own feature-gates.txt, never the checkout's. binary is a path the
// caller chose; BuildLe creates no directory for it.
//
// The child inherits this process's environment, so it compiles against the
// patched GOROOT that le's root handler activated before dispatch
// (docs/contributing/patching-the-standard-library.md, "What a build sets"):
// GOROOT, GOTOOLCHAIN=local and the PATH entry are left as inherited, and
// `go` is looked up on that PATH. An unpatched toolchain cannot compile Ze,
// so a process that never activated the tree gets the compiler's refusal as
// this error. Only GOFLAGS (`-mod=vendor -trimpath` so fresh export paths
// reuse the shared build cache) and CGO_ENABLED are set, appended so they win
// over any ambient value. ctx bounds the compile.
func BuildLe(ctx context.Context, tree, binary string) error {
	tags, err := repofeaturetags.DaemonBuildTags(tree, "ze_le")
	if err != nil {
		return err
	}
	environ := buildLeEnv(os.Environ())
	if err := PrepareCompiledYANG(ctx, tree, environ); err != nil {
		return err
	}
	build := exec.CommandContext(ctx, "go", "build", "-tags", tags, "-o", binary, "./cmd/ze") //nolint:gosec // binary is the caller's path; tags come from the exported tree's own declaration
	build.Dir = tree
	build.Env = environ

	var complaint bytes.Buffer
	build.Stderr = &complaint
	if err := build.Run(); err != nil {
		// The exit error is kept beside the compiler's text: a build ctx
		// canceled, or a `go` missing from PATH, writes no stderr at all.
		var tb textbuf.Buffer
		return errors.New(tb.Str("go build ./cmd/ze le personality: ").Err(err).Str(": ").
			Str(strings.TrimSpace(complaint.String())).String())
	}
	return nil
}

// buildLeEnv appends the BuildLe overrides so they win over ambient GOFLAGS and
// CGO_ENABLED while keeping the caller's patched GOROOT and PATH.
func buildLeEnv(base []string) []string {
	return append(slices.Clip(base), "GOFLAGS=-mod=vendor -trimpath", "CGO_ENABLED=0")
}

// PrepareCompiledYANG writes the built-in YANG glue (each generated
// compiled.go and register.go) into an exported tree, with the exported
// revision's own generator. The glue is generated and untracked, so a tree
// Commit filled imports packages it does not hold until this has run: every
// compile of an export runs it first. A revision from before the cache
// producer (no internal/le/yang/glue/cache.go) tracks its generated files and
// needs nothing.
//
// environ is the caller's build environment. The generator runs for the host,
// so GOOS and GOARCH are appended to it whatever the caller's target is.
func PrepareCompiledYANG(ctx context.Context, tree string, environ []string) error {
	_, err := os.Stat(filepath.Join(tree, "internal", "le", "yang", "glue", "cache.go"))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	generate := exec.CommandContext(ctx, "go", "run", "./internal/le/yang/glue/gen", "ensure")
	generate.Dir = tree
	generate.Env = slices.Concat(environ, []string{"GOOS=" + runtime.GOOS, "GOARCH=" + runtime.GOARCH})
	out, err := generate.CombinedOutput()
	if err != nil {
		var tb textbuf.Buffer
		return errors.New(tb.Str("prepare exported built-in YANG: ").Err(err).Str(": ").
			Str(strings.TrimSpace(string(out))).String())
	}
	return nil
}
