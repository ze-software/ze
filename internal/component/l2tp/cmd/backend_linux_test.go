// Design: docs/guide/l2tp.md -- the effective config these tests read through LoadConfig
//go:build linux

package cmd

// The production binary links the kernel interface backend through the
// generated composition root (internal/component/plugin/all), which this
// package cannot import: that root imports this package. config.LoadConfig
// refuses `interface backend "kernel"` when no backend registered it, so
// TestConfigJSONMRUAndAllowList links the backend here, as
// internal/component/l2tp links it through plugin/all
// (session_capture_dispatch_linux_test.go).
import _ "github.com/ze-software/ze/internal/plugins/iface/netlink"
