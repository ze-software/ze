// Design: docs/architecture/container/runtime.md -- test hooks for external verify_test.go

package container

import (
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// NewConfigTxForTest builds a ConfigTx wired to the plugin's real parser and
// supervisor install callback for external verify tests.
func NewConfigTxForTest() *sdk.ConfigTx[containerConfig] {
	sup := newSupervisor(slogutil.DiscardLogger(), nil, nil, nil)
	return sdk.NewConfigTx(containerConfig{}, parseContainerSectionsWithPrivilege, sup.install)
}

// WithHostProbeForTest temporarily replaces the V-8 CPU count and V-11 root
// privilege probes and returns a cleanup function.
func WithHostProbeForTest(cpus, euid int, username string) func() {
	prevCPUs := hostCPUCount
	prevEuid := currentEuid
	prevUser := currentUsername
	hostCPUCount = func() int { return cpus }
	currentEuid = func() int { return euid }
	currentUsername = func(_ int) string { return username }
	return func() {
		hostCPUCount = prevCPUs
		currentEuid = prevEuid
		currentUsername = prevUser
	}
}
