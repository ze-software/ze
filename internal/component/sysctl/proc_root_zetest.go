//go:build linux && zetest

// Design: docs/architecture/core-design.md -- zetest sysctl root override
// Overview: backend_linux.go -- Linux /proc/sys backend
// Related: proc_root_prod.go -- shipped builds read and write /proc/sys directly

package sysctl

import (
	"strings"

	"github.com/ze-software/ze/internal/core/env"
)

const envSysctlRoot = "ze.test.sysctl.root"

var _ = env.MustRegister(env.EnvEntry{
	Key:         envSysctlRoot,
	Type:        "string",
	Description: "Override /proc/sys root directory for functional tests (zetest builds only)",
	Private:     true,
})

func forcedProcSysRoot() string {
	return strings.TrimSpace(env.Get(envSysctlRoot))
}
