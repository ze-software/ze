//go:build ze_ssh

// Design: docs/architecture/config/yang-config-design.md -- Management commit lockout guard
// Related: listener_lockout.go -- judgeSessionListenerCommit and CommitCheck registration

package hub

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	zeconfig "github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/sourceaccess"
)

// VALIDATES: a commit that deactivates the server entry an SSH session uses is
// refused through zeconfig.CheckCommitLockoutContent, which parses the text of
// both configurations.
// PREVENTS: a deactivated entry read as one that still listens.
//
// It parses an ssh block, which only a build with ze_ssh has a schema for. The
// cases of TestCommitKeepsSessionListener build their trees by hand.
func TestCommitKeepsSessionListenerDeactivatedEntry(t *testing.T) {
	sshSession := func(localAddr, instance string) sourceaccess.CommitOrigin {
		return sourceaccess.RemoteCommitOrigin(sourceaccess.SurfaceSSH, "alice", "198.51.100.7:50000", false, true).
			WithLocalAddr(localAddr).
			WithNetworkInstance(instance)
	}

	clearAllMgmtListenEnv(t)
	setLockoutInputsForTest(t, listenerResolveInputs{})

	prevText := "environment {\n\tssh {\n\t\tenabled true;\n\t\tserver main {\n\t\t\tip 192.0.2.1;\n\t\t\tport 22;\n\t\t}\n\t}\n}\n"
	candText := "environment {\n\tssh {\n\t\tenabled true;\n\t\tinactive: server main {\n\t\t\tip 192.0.2.1;\n\t\t\tport 22;\n\t\t}\n\t\tserver local {\n\t\t\tip 127.0.0.1;\n\t\t\tport 2222;\n\t\t}\n\t}\n}\n"

	err := zeconfig.CheckCommitLockoutContent(sshSession("192.0.2.1:22", ""), nil, prevText, candText)
	refusal, ok := errors.AsType[*opererr.Error](err)
	require.True(t, ok, "expected refusal when session server entry is deactivated, got %v", err)
	assert.Contains(t, refusal.Problem(), "192.0.2.1:22")
	assert.Contains(t, refusal.Why(), "127.0.0.1:2222")
}
