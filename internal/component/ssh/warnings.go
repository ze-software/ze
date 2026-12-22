// Design: docs/features/cli-commands.md -- login warnings shown when an SSH session starts
// Overview: ssh.go -- SSH server lifecycle

package ssh

import "github.com/ze-software/ze/internal/component/cli/contract"

// LoginWarningsFunc returns login warnings to display when an SSH session starts.
// Returns nil when no warnings exist.
// Injected by the daemon via SetLoginWarnings after the reactor starts.
type LoginWarningsFunc func() []contract.LoginWarning
