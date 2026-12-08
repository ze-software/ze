// Design: docs/functional-tests.md -- race-enabled DUT build for smoke runs
// Related: runner.go -- executes smoke cases against the built ze binary
// Related: selftest.go -- builds once and reuses across all fakecrash modes
package testsmoke

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	gotoolchain "github.com/ze-software/ze/internal/le/go/toolchain"
	yangglue "github.com/ze-software/ze/internal/le/yang/glue"
	"github.com/ze-software/ze/internal/test/runner"
)

const (
	dutBinName    = "ze"
	buildWaitDrag = 2 * time.Second
)

// BuildRaceDUT compiles a single race-instrumented `ze` binary into
// `<outDir>/bin/ze` with the DUT build tags (`ze_core ze_distro ze_setup zetest`
// plus every feature gate in feature-gates.txt and ZE_TAGS) and `CGO_ENABLED=1`.
//
// Putting the binary under a `bin/` directory satisfies `paths.isBinDir` so
// `ze` resolves sibling directories consistently. The caller owns cleanup of
// outDir.
func BuildRaceDUT(ctx context.Context, root, outDir string) (string, error) {
	if _, err := yangglue.EnsureBuildCache(ctx, root); err != nil {
		return "", opererr.Wrap(err,
			"cannot prepare YANG build cache before smoke DUT build",
			"ze compilation embeds the precompiled YANG schema cache",
			"run ./le yang cache update and retry ./le test smoke selftest",
		)
	}

	tc, err := gotoolchain.New(root)
	if err != nil {
		return "", opererr.Wrap(err,
			"cannot initialize Go toolchain for smoke DUT build",
			"smoke runs compile a race-instrumented ze binary through le's pinned toolchain",
			"run ./le setup tools and retry ./le test smoke selftest",
		)
	}

	binDir := filepath.Join(outDir, "bin")
	if err := os.MkdirAll(binDir, 0o750); err != nil {
		return "", opererr.Wrap(err,
			"cannot create smoke build directory "+binDir,
			"the race-enabled ze binary is built into a private bin/ directory",
			"check free space and permissions under "+outDir,
		)
	}

	output := filepath.Join(binDir, dutBinName)
	tags := smokeDUTTags(tc)

	cmd := exec.CommandContext(ctx, "go", "build", "-race", "-tags", tags, "-o", output, "./cmd/ze") //nolint:gosec // fixed go build invocation with toolchain-derived tags
	cmd.Dir = root
	cmd.Env = tc.Environment(gotoolchain.EnvOptions{CGO: true})
	cmd.WaitDelay = buildWaitDrag

	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out

	owner, startErr := runner.StartServerProcess(cmd)
	if startErr != nil {
		_ = os.RemoveAll(binDir)
		return "", opererr.Wrap(startErr,
			"cannot start race-enabled ze build for smoke run",
			"smoke tests require a race-instrumented ze binary built from the working tree",
			"verify go is installed and retry ./le test smoke selftest",
		)
	}
	defer owner.Close() //nolint:errcheck // Wait captures build failure; Close guarantees group cleanup

	if waitErr := owner.Wait(); waitErr != nil {
		_ = os.RemoveAll(binDir)
		detail := strings.TrimSpace(out.String())
		if detail == "" {
			detail = waitErr.Error()
		}
		return "", opererr.New(
			"failed to build race-enabled ze binary for smoke run: "+detail,
			"smoke tests run plugins against a fresh -race ze binary from the working tree",
			"fix the compilation error above and retry ./le test smoke selftest",
		)
	}

	return output, nil
}

// smokeDUTTags renders the space-separated build tags for the smoke DUT:
// ze_core, ze_distro, ze_setup, zetest, every feature gate in tc.Features, and
// any extra tags from ZE_TAGS.
func smokeDUTTags(tc gotoolchain.Toolchain) string {
	var tb textbuf.Buffer
	tb.Str("ze_core ze_distro ze_setup ").Str(runner.TestPluginBuildTag)
	for _, tag := range tc.Features {
		tb.Byte(' ').Str(tag)
	}
	for _, tag := range tc.ExtraTags {
		tb.Byte(' ').Str(tag)
	}
	return tb.String()
}
