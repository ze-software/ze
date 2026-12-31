// Design: docs/contributing/preview-artifacts.md -- stamped preview targets.
package buildcompile

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/appliance"
	gotoolchain "github.com/ze-software/ze/internal/le/go/toolchain"
	repofeaturetags "github.com/ze-software/ze/internal/le/repo/featuretags"
)

// The two architectures a daemon is built for, as Go names them.
const (
	archAMD64 = "amd64"
	archARM64 = "arm64"
)

// DaemonBuild names one daemon BuildDaemon builds. Overlay is the file
// appliance.WriteVPPOverlay wrote for the VPP bundle of Arch, and the build then
// embeds that bundle. An empty Overlay builds a daemon without VPP.
type DaemonBuild struct {
	Arch    string
	Overlay string
	Output  string
	Version string
	Commit  string
	Date    string
}

// BuildDaemon builds a static Linux distro daemon in the current checkout.
// Identity and output belong to the caller; compiler and feature policy stay
// with the same producers every other native build uses. The linker stamps
// version, commit and date (main.version, main.commit, main.buildDate), so
// the binary reports its commit with -buildvcs=false.
func BuildDaemon(ctx context.Context, root string, build DaemonBuild) error {
	arch := build.Arch
	if arch != archAMD64 && arch != archARM64 {
		return fmt.Errorf("unsupported preview architecture %q", arch)
	}
	tc, err := gotoolchain.New(root)
	if err != nil {
		return err
	}
	tc.Version, tc.Commit, tc.BuildDate = build.Version, build.Commit, build.Date
	tags, err := repofeaturetags.DaemonBuildTags(root, repofeaturetags.DaemonBase)
	if err != nil {
		return err
	}
	if build.Overlay != "" {
		tags = vppTags(tags)
	}
	plan := daemonPlan(tc, arch, build.Output, tags)
	if build.Overlay != "" {
		plan.command = withOverlay(plan.command, build.Overlay)
	}
	_, code := execute(ctx, plan, tc, root, func(action string, argv []string, dir string, environ []string) int {
		return runHostBuild(ctx, action, argv, dir, previewEnvironment(environ))
	})
	if code != 0 {
		return fmt.Errorf("preview Linux %s build failed with exit %d", arch, code)
	}
	return nil
}

func daemonPlan(tc gotoolchain.Toolchain, arch, output, tags string) buildPlan {
	return buildPlan{action: "preview-" + arch, output: output, daemon: true,
		environ: gotoolchain.EnvOptions{GOOS: linuxOS, GOARCH: arch},
		command: []string{"go", goBuildCommand, "-mod=vendor", "-trimpath", "-buildvcs=false", goTagsFlag, tags, goLDFlagsFlag, tc.LDFlags(), "-o", output, "./cmd/ze"}}
}

// vppTags adds the tag that embeds the VPP bundle to the daemon's tags.
func vppTags(tags string) string {
	return releaseTags(tags, []string{appliance.VPPRuntimeBuildTag})
}

// withOverlay gives the overlay file to a go command that compiles or lists the
// daemon. The option goes right after the verb: it is an argument because
// previewEnvironment replaces the GOFLAGS that could also carry it.
func withOverlay(command []string, overlay string) []string {
	return slices.Insert(slices.Clone(command), 2, "-overlay", overlay)
}

// A preview must not silently read a user's overlay/workspace, experiment or
// machine-specific instruction-set setting. Both listing and compilation use
// this exact environment after the shared toolchain selects its cache and Go.
func previewEnvironment(environ []string) []string {
	overrides := []string{"GOFLAGS=-trimpath", "GOWORK=off", "GOENV=off", "GOEXPERIMENT=", "GOAMD64=v1", "GOARM64=v8.0"}
	result := make([]string, 0, len(environ)+len(overrides))
	for _, entry := range environ {
		key, _, _ := strings.Cut(entry, "=")
		replaced := false
		for _, override := range overrides {
			if strings.HasPrefix(override, key+"=") {
				replaced = true
				break
			}
		}
		if !replaced {
			result = append(result, entry)
		}
	}
	return append(result, overrides...)
}
