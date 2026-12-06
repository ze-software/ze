//go:build linux

// Design: docs/architecture/doctor-and-health-checks.md -- vendor-kernel module loader
// Overview: loader.go -- Load and LoadForStart entry points and loader state machine

package loader

import (
	"bytes"
	"context"
	"os/exec"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/kernelcap"
)

func load(tree *config.Tree) *kernelcap.LoadRecord {
	return loadWithDeps(tree, loaderDeps{
		runModprobe:    execModprobe,
		loadedModules:  kernelcap.LoadedModules,
		builtinModules: kernelcap.BuiltinModules,
		timeout:        modprobeTimeout,
	})
}

func execModprobe(ctx context.Context, modprobePath, module string) (string, error) {
	var stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, modprobePath, "--", module) //nolint:gosec // modprobePath validated from /proc/sys/kernel/modprobe; module from compiled Capability enrolments
	cmd.Stderr = &stderr
	err := cmd.Run()
	return stderr.String(), err
}
