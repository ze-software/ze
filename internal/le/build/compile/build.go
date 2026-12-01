// Design: docs/architecture/core-design.md -- Go builds run under one derived toolchain
// Detail: ../../gotoolchain/gotoolchain.go -- cache, compiler, and release identity environment
//
// Package buildcompile builds the host-side appliance driver and both
// installer initrd binaries. Host and target plans are separate on purpose. A
// target architecture in the invoking environment must never reach ze-host.
//
// It registers no command. `le build host-driver` and `le build installer`
// each own a command surface and call this package, because the two builds
// share one runner and one structured report.

package buildcompile

import (
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/le/gaterun"
	gotoolchain "github.com/ze-software/ze/internal/le/go/toolchain"
	leaction "github.com/ze-software/ze/internal/le/le/action"
	lepath "github.com/ze-software/ze/internal/le/le/path"
	yangglue "github.com/ze-software/ze/internal/le/yang/glue"
	"github.com/ze-software/ze/internal/test/runner"
)

const (
	hostAction = "host"
	// HostTags is ze-host's tag set: ze_setup carries `ze appliance`, which the
	// repository's ./ze wrapper (ze_core, ze_distro) does not.
	HostTags = "ze_core ze_setup"
	// HostBinary is the file `le build host-driver` writes at the checkout root.
	HostBinary = "ze-host"

	installerTags = "ze_installer"

	goBuildCommand = "build"
	goTagsFlag     = "-tags"
	goLDFlagsFlag  = "-ldflags"
	linuxOS        = "linux"
)

// BuildReport is the structured answer from one compiler invocation.
// Environment contains only the toolchain overrides, not inherited variables
// that can include credentials.
type BuildReport struct {
	Action      string   `json:"action"`
	Command     []string `json:"command"`
	Environment []string `json:"environment"`
	Output      string   `json:"output"`
	Writes      bool     `json:"writes"`
	Code        int      `json:"code"`
}

type buildPlan struct {
	action  string
	command []string
	environ gotoolchain.EnvOptions
	output  string
	daemon  bool
}

type buildRunner func(action string, argv []string, dir string, environ []string) int

// Host builds ze-host at the checkout root. It is the whole of `le build
// host-driver`.
func Host() (any, int) {
	return runAtRoot(hostPlan)
}

// BuildHost builds the native host-side appliance driver in root, under ctx.
//
// ctx MUST be the calling verb's root. The shared process owner joins the
// compiler group, including descendants, before the build answers.
func BuildHost(ctx context.Context, root string) (BuildReport, int) {
	payload, code := runWithRoot(ctx, root, hostPlan, func(action string, argv []string, dir string, environ []string) int {
		code := runHostBuild(ctx, action, argv, dir, environ)
		return code
	})
	report, _ := payload.(BuildReport)
	return report, code
}

// runHostBuild MUST close its shared owner before reporting a build outcome.
// Piped output keeps a compiler group off a terminal with tostop enabled.
func runHostBuild(ctx context.Context, action string, argv []string, dir string, environ []string) (code int) {
	gaterun.Announce(action)
	command := exec.CommandContext(ctx, argv[0], argv[1:]...) //nolint:gosec // The host build plan owns argv.
	command.Dir, command.Env = dir, environ
	command.Stdout = struct{ io.Writer }{os.Stdout}
	command.Stderr = struct{ io.Writer }{os.Stderr}
	owner, err := runner.StartServerProcess(command)
	if err != nil {
		leaction.ReportError(err)
		return gaterun.CannotStart
	}
	defer func() {
		cleanupErr := owner.Close()
		code = gaterun.ExitCode(cleanupErr)
		if cleanupErr != nil {
			leaction.ReportError(cleanupErr)
		}
		if ctx.Err() != nil {
			if code == 0 {
				code = 1
			}
		}
	}()
	<-owner.Done()
	return 0
}

// Installer cross-builds the installer initrd PID 1 for arch into
// bin/ze-installer-<arch>. It is the whole of `le build installer <arch>`.
func Installer(arch string) (any, int) {
	return runAtRoot(func(root string, toolchain gotoolchain.Toolchain) buildPlan {
		return installerPlan(root, toolchain, arch)
	})
}

func runAtRoot(plan func(string, gotoolchain.Toolchain) buildPlan) (any, int) {
	root, err := lepath.Root()
	if err != nil {
		leaction.ReportError(err)
		return nil, 1
	}
	// A whole build verb holds no signal root of its own.
	return runWithRoot(context.Background(), root, plan, streamBuild)
}

// runWithRoot builds plan in root under ctx, which also bounds the
// `go env GOFLAGS` query behind the build's environment.
func runWithRoot(
	ctx context.Context,
	root string,
	plan func(string, gotoolchain.Toolchain) buildPlan,
	run buildRunner,
) (any, int) {
	toolchain, err := gotoolchain.New(root)
	if err != nil {
		leaction.ReportError(err)
		return nil, 1
	}
	return execute(ctx, plan(root, toolchain), toolchain, root, run)
}

func hostPlan(root string, toolchain gotoolchain.Toolchain) buildPlan {
	output := filepath.Join(root, HostBinary)
	return buildPlan{
		action: hostAction,
		command: []string{
			"go", goBuildCommand,
			goTagsFlag, HostTags,
			goLDFlagsFlag, toolchain.LDFlags(),
			"-o", output,
			"./cmd/ze",
		},
		// Pin both host values. Inherited GOOS or GOARCH can name an appliance
		// target, and an executable for that target cannot run on this host.
		environ: gotoolchain.EnvOptions{GOOS: runtime.GOOS, GOARCH: runtime.GOARCH},
		output:  output,
		daemon:  true,
	}
}

func installerPlan(_ string, toolchain gotoolchain.Toolchain, arch string) buildPlan {
	var tb textbuf.Buffer
	output := tb.Str("bin/ze-installer-").Str(arch).String()
	action := tb.Reset().Str("installer-").Str(arch).String()
	return buildPlan{
		action: action,
		command: []string{
			"go", goBuildCommand,
			goTagsFlag, installerTags,
			goLDFlagsFlag, toolchain.LDFlags(),
			"-o", output,
			"./cmd/ze-installer",
		},
		environ: gotoolchain.EnvOptions{GOOS: linuxOS, GOARCH: arch},
		output:  output,
	}
}

func execute(
	ctx context.Context,
	plan buildPlan,
	toolchain gotoolchain.Toolchain,
	root string,
	run buildRunner,
) (BuildReport, int) {
	report := BuildReport{
		Action:      plan.action,
		Command:     plan.command,
		Environment: toolchain.Overrides(plan.environ),
		Output:      plan.output,
		Writes:      true,
	}
	if plan.daemon {
		if _, err := yangglue.EnsureBuildCache(ctx, root); err != nil {
			leaction.ReportError(opererr.Wrap(err, "Cannot prepare the built-in YANG cache",
				"The daemon build requires generated schema from the current sources.",
				"go run ./internal/le/yang/glue/gen ensure"))
			report.Code = 1
			return report, report.Code
		}
	}
	report.Code = run(plan.action, plan.command, root, toolchain.EnvironmentContext(ctx, plan.environ))
	return report, report.Code
}

func streamBuild(action string, argv []string, dir string, environ []string) int {
	_, code := gaterun.Run(action, argv, dir, environ)
	return code
}
