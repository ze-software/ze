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
	"errors"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/le/gaterun"
	gotoolchain "github.com/ze-software/ze/internal/le/go/toolchain"
	leaction "github.com/ze-software/ze/internal/le/le/action"
	lepath "github.com/ze-software/ze/internal/le/le/path"
	repofeaturetags "github.com/ze-software/ze/internal/le/repo/featuretags"
	yangglue "github.com/ze-software/ze/internal/le/yang/glue"
	"github.com/ze-software/ze/internal/test/runner"
)

const (
	hostAction = "host"
	// HostTags is ze-host's tag set: ze_setup carries `ze appliance`, which the
	// repository's ./ze wrapper (ze_core, ze_distro) does not.
	HostTags = "ze_core ze_setup"
	// HostBinary is the file `le build host-driver` writes at bin/ze-host.
	HostBinary = "bin/ze-host"

	installerTags = "ze_installer"

	goBinary       = "go"
	goBuildCommand = "build"
	goTagsFlag     = "-tags"
	goLDFlagsFlag  = "-ldflags"
	goOutputFlag   = "-o"
	cmdZePkg       = "./cmd/ze"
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

// Host builds ze-host at bin/ze-host. It is the whole of `le build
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
			goBinary, goBuildCommand,
			goTagsFlag, HostTags,
			goLDFlagsFlag, toolchain.LDFlags(),
			goOutputFlag, output,
			cmdZePkg,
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
			goBinary, goBuildCommand,
			goTagsFlag, installerTags,
			goLDFlagsFlag, toolchain.LDFlags(),
			goOutputFlag, output,
			"./cmd/ze-installer",
		},
		environ: gotoolchain.EnvOptions{GOOS: linuxOS, GOARCH: arch},
		output:  output,
	}
}

// ReleaseTarget identifies one OS/architecture pair and its microarchitecture
// pin for a reproducible release binary build.
type ReleaseTarget struct {
	GOOS      string
	GOARCH    string
	GOAMD64   string
	GOARM     string
	GOARM64   string
	GO386     string
	CacheRoot string
	ExtraTags []string
}

// ReleaseBuildPlan describes the exact compiler invocation and environment
// overrides for one reproducible release binary build.
type ReleaseBuildPlan struct {
	Action  string
	Command []string
	Environ gotoolchain.EnvOptions
	Output  string
}

// ReleasePlan builds the deterministic compiler invocation for one release
// target inside srcDir. It includes -mod=vendor when srcDir carries a vendor
// directory, the caller's daemon build tags, tc.ReleaseBuildFlags()
// (-trimpath, -buildvcs=false, -ldflags), and pins CGO_ENABLED=0 plus the
// target's GOOS, GOARCH, microarchitecture level, and shared CacheRoot.
func ReleasePlan(tc gotoolchain.Toolchain, srcDir string, target ReleaseTarget, outputPath, tags string) (ReleaseBuildPlan, error) {
	vendored, err := hasVendorDir(srcDir)
	if err != nil {
		return ReleaseBuildPlan{}, opererr.Wrap(
			err,
			"cannot inspect vendor directory in "+srcDir,
			"Release builds check whether the tagged tree carries vendored dependencies before invoking go build.",
			"check permissions on "+filepath.Join(srcDir, "vendor"),
		)
	}

	var tb textbuf.Buffer
	action := tb.Str("release-").Str(target.GOOS).Byte('-').Str(target.GOARCH).String()

	cmd := make([]string, 0, 14)
	cmd = append(cmd, goBinary, goBuildCommand)
	if vendored {
		cmd = append(cmd, "-mod=vendor")
	}
	cmd = append(cmd, goTagsFlag, tags)
	cmd = append(cmd, tc.ReleaseBuildFlags()...)
	cmd = append(cmd, goOutputFlag, outputPath, cmdZePkg)

	return ReleaseBuildPlan{
		Action:  action,
		Command: cmd,
		Environ: gotoolchain.EnvOptions{
			GOOS:      target.GOOS,
			GOARCH:    target.GOARCH,
			GOAMD64:   target.GOAMD64,
			GOARM:     target.GOARM,
			GOARM64:   target.GOARM64,
			GO386:     target.GO386,
			CacheRoot: target.CacheRoot,
		},
		Output: outputPath,
	}, nil
}

// BuildRelease compiles a reproducible static release binary for target from
// srcDir (typically an extracted git archive of the release tag) into
// outputPath, reusing the daemon tag set from srcDir/feature-gates.txt and
// ensuring srcDir's compiled YANG cache is fresh before compilation.
func BuildRelease(
	ctx context.Context,
	srcDir string,
	tc gotoolchain.Toolchain,
	target ReleaseTarget,
	outputPath string,
) (BuildReport, error) {
	if target.GOOS == "" {
		return BuildReport{}, opererr.New(
			"release target GOOS is empty",
			"A release build must name an explicit target operating system.",
			"./le build release targets",
		)
	}
	if target.GOARCH == "" {
		return BuildReport{}, opererr.New(
			"release target GOARCH is empty",
			"A release build must name an explicit target architecture.",
			"./le build release targets",
		)
	}
	tags, err := repofeaturetags.DaemonBuildTags(srcDir, repofeaturetags.DaemonBase)
	if err != nil {
		return BuildReport{}, opererr.Wrap(
			err,
			"cannot read daemon build tags from "+srcDir,
			"Release binaries derive their feature tags from feature-gates.txt inside the tagged tree.",
			"verify feature-gates.txt is present in the tagged commit",
		)
	}
	rplan, err := ReleasePlan(tc, srcDir, target, outputPath, releaseTags(tags, target.ExtraTags))
	if err != nil {
		return BuildReport{}, err
	}
	plan := buildPlan{
		action:  rplan.Action,
		command: rplan.Command,
		environ: rplan.Environ,
		output:  rplan.Output,
		daemon:  true,
	}
	report, code := execute(ctx, plan, tc, srcDir, func(action string, argv []string, dir string, environ []string) int {
		return runHostBuild(ctx, action, argv, dir, releaseEnvironment(environ, target))
	})
	if code != 0 {
		var problem textbuf.Buffer
		problem.Str("release build for ").Str(target.GOOS).Byte('/').Str(target.GOARCH).
			Str(" failed with exit ").Int(int64(code))
		return report, opererr.New(
			problem.String(),
			"Every supported target must compile cleanly under CGO_ENABLED=0 and reproducible flags.",
			"./le build release targets",
		)
	}
	return report, nil
}

// releaseTags adds extra to the space-separated daemon tags. The separator MUST
// stay a space: go reads a list that holds a space as space-separated, and
// refuses a comma inside one.
func releaseTags(daemon string, extra []string) string {
	return strings.Join(append(strings.Fields(daemon), extra...), " ")
}

func hasVendorDir(srcDir string) (bool, error) {
	info, err := os.Stat(filepath.Join(srcDir, "vendor"))
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return info.IsDir(), nil
}

// releaseEnvironment strips ambient Go settings that can vary across build
// hosts (workspace, go env file, experiments, unrelated microarchitecture
// variables) and pins deterministic overrides for target.
func releaseEnvironment(environ []string, target ReleaseTarget) []string {
	stripped := map[string]bool{
		"GOFLAGS":      true,
		"GOWORK":       true,
		"GOENV":        true,
		"GOEXPERIMENT": true,
		"GOAMD64":      true,
		"GOARM":        true,
		"GOARM64":      true,
		"GO386":        true,
	}
	result := make([]string, 0, len(environ)+8)
	for _, entry := range environ {
		key, _, _ := strings.Cut(entry, "=")
		if stripped[key] {
			continue
		}
		result = append(result, entry)
	}
	result = append(result, "GOFLAGS=-trimpath", "GOWORK=off", "GOENV=off", "GOEXPERIMENT=")
	var tb textbuf.Buffer
	if target.GOAMD64 != "" {
		result = append(result, tb.Str("GOAMD64=").Str(target.GOAMD64).String())
	}
	if target.GOARM != "" {
		tb.Reset()
		result = append(result, tb.Str("GOARM=").Str(target.GOARM).String())
	}
	if target.GOARM64 != "" {
		tb.Reset()
		result = append(result, tb.Str("GOARM64=").Str(target.GOARM64).String())
	}
	if target.GO386 != "" {
		tb.Reset()
		result = append(result, tb.Str("GO386=").Str(target.GO386).String())
	}
	return result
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
