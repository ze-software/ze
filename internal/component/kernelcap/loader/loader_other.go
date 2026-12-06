//go:build !linux

// Design: docs/architecture/doctor-and-health-checks.md -- vendor-kernel module loader
// Overview: loader.go -- Load and LoadForStart entry points

package loader

import (
	"runtime"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/kernelcap"
	"github.com/ze-software/ze/internal/core/kernelrelease"
)

func load(_ *config.Tree) *kernelcap.LoadRecord {
	return &kernelcap.LoadRecord{
		KernelIdentity:     kernelrelease.IdentityUnknown,
		Precondition:       kernelcap.PreconditionNotLinux,
		PreconditionReason: "kernel module loading is Linux-only; this host runs " + runtime.GOOS,
	}
}
