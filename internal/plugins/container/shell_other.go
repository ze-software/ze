//go:build !linux

// Design: docs/architecture/container/runtime.md -- non-Linux container shell refusal stub
// Related: shell.go -- session open and preconditions

package container

import (
	"context"
	"log/slog"

	"github.com/ze-software/ze/internal/core/opererr"
)

type otherShellLauncher struct{}

func newShellLauncher(_ *slog.Logger) shellLauncher {
	return otherShellLauncher{}
}

func newHealthProbeLauncher(_ *slog.Logger) healthProbeLauncher {
	return otherShellLauncher{}
}

func (otherShellLauncher) runHealthProbe(_ context.Context, spec healthProbeSpec) healthProbeResult {
	return healthProbeResult{err: opererr.New(
		"container "+spec.container+": container health checks run on Linux only",
		"entering a container requires Linux namespaces and control groups",
		"run Ze on Linux to run container health checks",
	)}
}

func (otherShellLauncher) start(_ context.Context, spec shellLaunchSpec) (shellProcess, error) {
	return nil, opererr.New(
		"container "+spec.container+": container shells run on Linux only",
		"entering a container requires Linux namespaces, control groups, and pseudo-terminals",
		"run Ze on Linux to open a shell inside a container",
	)
}

func verifyContainerPTS(name, rootfs string, _ int) error {
	if rootfs == "" {
		return nil
	}
	return verifyPTSDirInRoot(name, rootfs)
}
