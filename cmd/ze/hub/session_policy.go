//go:build ze_ssh || ze_web

// Design: docs/architecture/hub-architecture.md -- the policy of a session with no authenticated policy
// Related: service_ssh.go -- the SSH server binds each connection's policy through it
// Related: view_ai.go -- the AI tool bridge authorizes each action through it
//
// Compiled for either surface, as view_ai.go is: a build with the web UI and no
// SSH still compiles the AI session factory.

package hub

import "github.com/ze-software/ze/internal/component/plugin"

// sshMissingSessionPolicy denies every command. Its zero value is valid and
// prevents an absent authenticated policy from selecting daemon fallback rights.
type sshMissingSessionPolicy struct{}

func (sshMissingSessionPolicy) Authorize(string, string, string, bool) bool { return false }

func sshSessionPolicy(authorizer plugin.Authorizer) plugin.Authorizer {
	if authorizer == nil {
		return sshMissingSessionPolicy{}
	}
	return authorizer
}
