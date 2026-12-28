// Design: docs/guide/appliance.md -- gokrazy build tool wrapper
// Related: register.go -- the registration of this command

// Package buildgokrazy is `le build gokrazy`, the gokrazy build tool run
// in-process with a project-local module cache and a prepared instance.
// It replaced a standalone gokrazy program, whose tests moved here.
package buildgokrazy

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/ze-software/ze/internal/appliance"
	"github.com/ze-software/ze/internal/appliance/instance"
	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/textbuf"
	yangglue "github.com/ze-software/ze/internal/le/yang/glue"
)

var _ = env.MustRegister(env.EnvEntry{Key: "ze.gok.debug", Type: "bool", Description: "Print `le build gokrazy` debug output (resolved GOMODCACHE path and arguments)"})

// runtimeKernelTreeFn resolves ze's runtime kernel for a GOARCH: the cache entry
// when one is present, else a native build that is then cached. A package var so
// unit tests resolve a fixture tree instead of building a kernel.
var runtimeKernelTreeFn = appliance.RuntimeKernelTree

// runtimeKernelReachableFn is appliance.GokrazyRuntimeKernelReachable, a
// variable so a test can play a host whose cache holds the kernel.
var runtimeKernelReachableFn = appliance.GokrazyRuntimeKernelReachable

var vppBundleArchiveFn = func(root, arch string) (string, error) {
	entry, err := appliance.CachedVPPBundle(root, arch, appliance.VPPBundlePlatformDefault)
	if err != nil {
		return "", err
	}
	return entry.ArchivePath, nil
}

// ensureYANGCacheFn prepares the checkout's compiled YANG cache before gok
// compiles Ze packages. A package var so unit tests can assert it runs before
// kernel resolution without compiling a whole checkout.
var ensureYANGCacheFn = ensureYANGCache

func ensureYANGCache(ctx context.Context, root string) error {
	_, err := os.Stat(filepath.Join(root, yangglue.CompilerCacheMarker))
	// refuse-by-default: guards Run -- fixtures and older trees without cache.go have no ensure command.
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	_, err = yangglue.EnsureBuildCache(ctx, root)
	return err
}

const (
	// parentDirFlag is the gok flag naming the directory that contains one
	// subdirectory per instance (vendor/github.com/gokrazy/internal/instanceflag).
	parentDirFlag = "--parent_dir"
	// parentDirFlagEq is the inline-value spelling pflag also accepts.
	parentDirFlagEq = "--parent_dir="
)

// buildingSubcommands are the gok subcommands that BUILD an image and never
// write back into the instance directory, so redirecting them to a prepared copy
// is safe and correct.
//
// Deliberately an allowlist, not a denylist. The mutating subcommands (new, add,
// edit, get) write the operator's change into the instance dir; preparing one of
// those would land the edit in a temp copy that is deleted moments later, losing
// it silently. An unknown or future subcommand therefore passes through
// unprepared, which is the safe default. Before adding a verb here, confirm it
// does not write to the instance directory.
var buildingSubcommands = map[string]bool{
	"overwrite": true,
}

// globalValueFlags are gok's global flags that take a SEPARATE value, so the
// token after them is a value and never the subcommand.
var globalValueFlags = map[string]bool{
	parentDirFlag: true,
	"--instance":  true,
	"-i":          true,
}

// subcommandOf returns the first bare (non-flag) token that is not the value of
// a global value-taking flag, which is gok's subcommand.
//
// Scanning for a known verb anywhere in the argument list would be wrong in a
// way that loses data: `gok edit --instance overwrite` would then look like a
// build, and preparing an `edit` writes the operator's change into a temp copy
// that is deleted moments later.
func subcommandOf(args []string) string {
	for i := 0; i < len(args); i++ {
		a := args[i]
		if globalValueFlags[a] {
			i++ // skip the value
			continue
		}
		if strings.HasPrefix(a, "-") {
			continue // a flag, or a flag with an inline =value
		}
		return a
	}
	return ""
}

// instanceOf answers the value of gok's -i/--instance flag, the instance
// directory under --parent_dir that a build prepares. gok falls back to its own
// default instance when the flag is absent, which is not a directory of this
// repository, so a build that names a parent dir and no instance is refused.
func instanceOf(args []string) (string, error) {
	for i, a := range args {
		if name, ok := strings.CutPrefix(a, "--instance="); ok {
			return name, nil
		}
		if name, ok := strings.CutPrefix(a, "-i="); ok {
			return name, nil
		}
		if a != "-i" && a != "--instance" {
			continue
		}
		if i+1 < len(args) {
			return args[i+1], nil
		}
	}
	return "", errors.New("no gokrazy instance named: pass -i <instance>, the directory under " + parentDirFlag + " to build (-i " + instance.Name + " for the appliance)")
}

// prepareArgs rewrites gok's --parent_dir to a prepared copy under the project
// tmp/ for image-building subcommands, so a build never runs from, or writes to,
// the tracked gokrazy directory. It returns the rewritten arguments and a
// cleanup func (always non-nil, safe to defer).
//
// The prepared copy carries the instance's builddir. Without it gok synthesizes
// an empty module and resolves every package over the network, discarding the
// pins (see internal/appliance/instance). Preparation failure is therefore an
// error, never a fallthrough to the tracked dir: falling through would produce a
// silently unpinned image.
//
// With no --parent_dir there is no repo-local instance to prepare and gok uses
// its own default instance directory, so the arguments pass through unchanged.
func prepareArgs(root string, args []string) ([]string, func(), error) {
	noop := func() {}

	if !buildingSubcommands[subcommandOf(args)] {
		return args, noop, nil
	}

	for i, a := range args {
		var src string
		switch {
		case a == parentDirFlag && i+1 < len(args):
			src = args[i+1]
		case strings.HasPrefix(a, parentDirFlagEq):
			src = strings.TrimPrefix(a, parentDirFlagEq)
		default:
			continue
		}

		abs, err := filepath.Abs(src)
		if err != nil {
			return nil, noop, fmt.Errorf("resolve %s %s: %w", parentDirFlag, src, err)
		}
		// The image boots ze's runtime kernel and no other, so the kernel is
		// resolved for the arch gok builds the image for.
		arch := imageArch()
		// A GOARCH this host cannot build a kernel for, with a cold cache, is
		// refused here with a fix for this command, before the kernel resolver.
		if err := runtimeKernelReachableFn(root, arch, args); err != nil {
			return nil, noop, err
		}
		tree, err := runtimeKernelTreeFn(root, arch)
		if err != nil {
			return nil, noop, fmt.Errorf("resolve the %s runtime kernel: %w", arch, err)
		}
		name, err := instanceOf(args)
		if err != nil {
			return nil, noop, err
		}
		var bundleArchive string
		if name == instance.Name {
			bundleArchive, err = vppBundleArchiveFn(root, arch)
			if err != nil {
				return nil, noop, fmt.Errorf("resolve the %s VPP bundle: %w", arch, err)
			}
		}
		prepared, cleanup, err := instance.Prepare(abs, instance.Options{
			RepoRoot:         root,
			Instance:         name,
			KernelTree:       tree,
			Arch:             arch,
			VPPBundleArchive: bundleArchive,
		})
		if err != nil {
			return nil, noop, fmt.Errorf("prepare gokrazy instance from %s: %w", abs, err)
		}

		out := make([]string, len(args))
		copy(out, args)
		if a == parentDirFlag {
			out[i+1] = prepared
		} else {
			var tb textbuf.Buffer
			out[i] = tb.Str(parentDirFlagEq).Str(prepared).String()
		}
		return out, cleanup, nil
	}

	return args, noop, nil
}

// imageArch answers the GOARCH gok builds the image for: the GOARCH in this
// process's environment, which `ze appliance build` and the deployment proof
// set, else the host's, which is also what the Go tool gok runs would target.
func imageArch() string {
	if arch := os.Getenv("GOARCH"); arch != "" {
		return arch
	}
	return runtime.GOARCH
}

// name is the command as a developer types it after `le`.
const name = "build gokrazy"

// Run runs gok with args using the supplied source root and answers the exit code.
// It sets GOMODCACHE, CGO_ENABLED, GOFLAGS, GOPROXY and GODEBUG in this process's
// environment for the Go subprocesses gok spawns, and gok applies the instance's
// Environment there too, so the caller MUST either exit after one gok command, as `le build
// gokrazy` does, or restore the environment afterwards, as
// dockerhost.runGokWith does.
func Run(root string, args []string) int {
	if root == "" {
		return fail(errors.New("gok source root is empty"))
	}
	root, err := filepath.Abs(root)
	if err != nil {
		return fail(fmt.Errorf("resolve gok source root: %w", err))
	}
	modcache := os.Getenv("GOMODCACHE")
	if modcache == "" {
		modcache = filepath.Join(root, "third_party", "gokrazy", "modcache")
	}
	modcache, err = filepath.Abs(modcache)
	if err != nil {
		return fail(fmt.Errorf("resolve GOMODCACHE: %w", err))
	}
	if err := os.MkdirAll(modcache, 0o750); err != nil {
		return fail(err)
	}
	// gok spawns Go build and list subprocesses. Keep their target binaries
	// CGO-free, as appliance.runGokBuild does for the in-process build.
	if err := os.Setenv("CGO_ENABLED", "0"); err != nil {
		return fail(fmt.Errorf("setenv: %w", err))
	}

	// GOMODCACHE, GOFLAGS, GOPROXY and GOTOOLCHAIN: the reasons are on
	// appliance.SetGokGoEnv, shared with the in-process build.
	if err := appliance.SetGokGoEnv(modcache); err != nil {
		return fail(err)
	}

	if env.IsEnabled("ze.gok.debug") {
		debug("GOMODCACHE=", modcache)
	}

	// The host go is checked before prepareArgs resolves the runtime kernel,
	// which builds for about 30 minutes on a cold cache before gok runs go.
	if err := appliance.CheckGoToolchain(filepath.Join(root, "go.mod")); err != nil {
		return fail(err)
	}

	// Ensure compiled YANG exists before prepareArgs resolves the runtime
	// kernel or ExecuteGok compiles Ze packages from this checkout.
	if err := ensureYANGCacheFn(context.Background(), root); err != nil {
		return fail(err)
	}

	// Build from a prepared copy of the instance under project tmp/, so an image
	// build never runs from, or writes to, the tracked gokrazy dir.
	//
	// The patched packer returns both failures and distinct helper completion
	// through ExecuteGok. Deferred cleanup runs before this command returns,
	// including when a successful helper must skip all further build work.
	prepared, cleanup, err := prepareArgs(root, args)
	if err != nil {
		return fail(err)
	}
	defer cleanup()

	if env.IsEnabled("ze.gok.debug") {
		debug("args=", strings.Join(prepared, " "))
	}

	if err := appliance.ExecuteGok(context.Background(), prepared); err != nil {
		if appliance.IsGokHelperCompletion(err) {
			return 0
		}
		return fail(err)
	}
	return 0
}

// fail reports err on stderr, prefixed with the command name, and answers the
// exit code of a failed build.
func fail(err error) int {
	var buffer textbuf.Buffer
	buffer.Str(name).Str(": ").Err(err).Byte('\n').StdErr() //nolint:errcheck // CLI output
	return 1
}

// debug writes one ze.gok.debug line on stderr.
func debug(label, value string) {
	var buffer textbuf.Buffer
	buffer.Str(name).Str(": ").Str(label).Str(value).Byte('\n').StdErr() //nolint:errcheck // CLI output
}
