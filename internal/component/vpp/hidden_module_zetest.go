//go:build zetest

// Design: docs/architecture/vpp-direct-start.md -- a test build can hide one module from VPP.
// Related: hidden_module_prod.go -- a shipped build hides none
package vpp

import (
	"strings"

	"github.com/ze-software/ze/internal/core/env"
)

const envVPPHiddenModule = "ze.test.vpp.hide-module"

var _ = env.MustRegister(env.EnvEntry{
	Key:         envVPPHiddenModule,
	Type:        envTypeString,
	Description: "Leave this crypto engine, driver or plugin file out of the memory of VPP, and still expect it (tests)",
	Private:     true,
})

func hiddenVPPModule() string { return strings.TrimSpace(env.Get(envVPPHiddenModule)) }
