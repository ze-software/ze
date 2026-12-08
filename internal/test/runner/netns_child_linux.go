//go:build linux

// Design: docs/architecture/testing/ci-format.md -- per-test netns launch mode (Fix B)
// Overview: netns_child.go -- which children of a test run as the test user
// Related: caps_fixture.go -- netnsFixtureCapBits

package runner

import "syscall"

// grantHelperCapabilities raises netnsFixtureCapBits as ambient capabilities on
// a child that starts as the test user. The root runner holds each of them, and
// syscall keeps them across the setuid (PR_SET_KEEPCAPS) and adds each to the
// child's permitted and inheritable sets before it raises it, so an exec of an
// ordinary binary starts with them effective. iproute2's `ip` keeps
// CAP_NET_ADMIN only while it is inheritable, which the raise also supplies. A
// binary with file capabilities, such as the guest's le copy, gets its own
// file grant instead: exec clears the ambient set for it.
func grantHelperCapabilities(attributes *syscall.SysProcAttr) {
	bits := netnsFixtureCapBits()
	ambient := make([]uintptr, 0, len(bits))
	for _, bit := range bits {
		ambient = append(ambient, uintptr(bit))
	}
	attributes.AmbientCaps = ambient
}
