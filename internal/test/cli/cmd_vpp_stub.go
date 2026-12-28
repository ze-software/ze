// Design: docs/functional-tests.md -- the GoVPP socket stub used by VPP tests.

package cli

import "github.com/ze-software/ze/internal/test/vppstub"

// CmdVPPStub is the harness command `le test vpp stub`, registered by
// internal/le/test/vpp. It delegates flag parsing and emulator execution to
// internal/test/vppstub and answers the process exit code.
func CmdVPPStub(args []string) int {
	return vppstub.RunCLI(args)
}
