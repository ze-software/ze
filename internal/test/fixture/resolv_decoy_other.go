//go:build !linux

// Design: docs/architecture/resolve.md -- Ze never reads or uses /etc/resolv.conf
// Related: resolv_decoy.go -- platform-independent decoy UDP server and self-check
// Related: resolv_decoy_linux.go -- Linux mount-namespace /etc/resolv.conf bind-mount

package fixture

import (
	"context"
	"io"
	"testing"
)

// EnterResolvDecoyUserns skips tests that require a Linux mount namespace on
// non-Linux platforms.
func EnterResolvDecoyUserns(t *testing.T) bool {
	t.Helper()
	t.Skip("mount-namespace /etc/resolv.conf decoy requires Linux")
	return false
}

// enterResolvDecoyMountNS refuses entering a Linux mount namespace off Linux.
func enterResolvDecoyMountNS(_ context.Context, _, _ io.Writer) (bool, error) {
	return true, ErrResolvDecoyMountUnsupported
}

// mountResolvConf refuses bind-mounting /etc/resolv.conf off Linux.
func mountResolvConf(_ string) (func() error, error) {
	return nil, ErrResolvDecoyMountUnsupported
}
