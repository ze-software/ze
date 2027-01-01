// Design: docs/architecture/hub-architecture.md -- a root Ze that cannot change to the configured daemon user
//
// Related: daemon_user.go -- verifyDaemonUser, the check registered here

package hub

import (
	zeconfig "github.com/ze-software/ze/internal/component/config"
)

func init() {
	if err := zeconfig.RegisterCandidateVerifier("daemon-user", verifyDaemonUser); err != nil {
		panic("BUG: hub: daemon user verifier registration refused: " + err.Error())
	}
}
