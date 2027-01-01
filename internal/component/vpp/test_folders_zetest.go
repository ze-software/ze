//go:build zetest

// Design: docs/architecture/vpp-direct-start.md -- a test build can carry another VPP and use another run folder.
// Related: test_folders_prod.go -- a shipped build does neither
package vpp

import (
	"strings"

	"github.com/ze-software/ze/internal/core/env"
)

const (
	envVPPEmbedDir = "ze.test.vpp.embed-dir"
	envVPPRunDir   = "ze.test.vpp.run-dir"
)

var _ = env.MustRegister(env.EnvEntry{
	Key:         envVPPEmbedDir,
	Type:        envTypeString,
	Description: "Take the manifest and the archive of the VPP inside ze from this folder (tests)",
	Private:     true,
})

var _ = env.MustRegister(env.EnvEntry{
	Key:         envVPPRunDir,
	Type:        envTypeString,
	Description: "Use this folder in place of /run/ze-vpp (tests)",
	Private:     true,
})

func forcedVPPEmbedDir() string { return strings.TrimSpace(env.Get(envVPPEmbedDir)) }

func forcedVPPRunDir() string { return strings.TrimSpace(env.Get(envVPPRunDir)) }
