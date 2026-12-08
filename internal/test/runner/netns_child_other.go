//go:build !linux

// Design: docs/architecture/testing/ci-format.md -- per-test netns launch mode (Fix B)
// Overview: netns_child.go -- which children of a test run as the test user

package runner

import "syscall"

// grantHelperCapabilities grants nothing off Linux: SysProcAttr has no ambient
// capability set there, and the per-test netns mode, the only caller, is
// Linux-only (netnsModeActive), so this stub only keeps the package compiling.
func grantHelperCapabilities(*syscall.SysProcAttr) {}
