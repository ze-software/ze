//go:build !zetest

// Design: docs/architecture/vpp-direct-start.md -- a shipped build takes VPP from ze alone and has one run folder.
// Related: test_folders_zetest.go -- the test build that takes both from its environment
package vpp

func forcedVPPEmbedDir() string { return "" }

func forcedVPPRunDir() string { return "" }
