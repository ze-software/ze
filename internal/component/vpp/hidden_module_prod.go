//go:build !zetest

// Design: docs/architecture/vpp-direct-start.md -- a shipped build gives VPP every module.
// Related: hidden_module_zetest.go -- the test build that hides one
package vpp

func hiddenVPPModule() string { return "" }
