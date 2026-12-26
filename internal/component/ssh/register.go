// Design: docs/architecture/system-architecture.md -- doctor check registration for the ssh component
// Related: doctor.go -- checkSSHHostKey, the check registered here
// Related: metrics.go -- registerSSHMetrics registers the source access refusal counter
//
// The ssh component is not a plugin, so it registers through the component
// path (diagnostic.RegisterDoctorCheck) rather than a plugin Registration's
// DoctorChecks field. Keeping the check and its registration under
// internal/component/ssh means removing the component removes its diagnostic
// with it.

package ssh

import (
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/diagnostic"
)

func init() {
	if err := config.RegisterServiceBlock("environment/ssh", "SSH server"); err != nil {
		panic("BUG: ssh: service block registration: " + err.Error())
	}
	if err := config.RegisterServiceBlock("environment/ssh/server[*]", "SSH server listener"); err != nil {
		panic("BUG: ssh: listener block registration: " + err.Error())
	}
	// The server binds each listener to the VRF device of its instance (openListener).
	config.RegisterListenerInstances("ssh")
	// A refusal is a programmer error in the declaration beside it -- a
	// duplicate name, a phase that does not exist, a code without the doctor
	// prefix -- and none of them can be reached from a config or a peer, so it
	// stops the process rather than leaving `ze doctor` quietly short of a check.
	if err := diagnostic.RegisterDoctorCheck(sshHostKeyDoctorCheck); err != nil {
		panic("BUG: ssh doctor check registration refused: " + err.Error())
	}
	if err := diagnostic.RegisterDoctorCheck(sshLoginModeDoctorCheck); err != nil {
		panic("BUG: ssh login mode doctor check registration refused: " + err.Error())
	}
	if err := diagnostic.RegisterDoctorCheck(sshDefaultListenerDoctorCheck); err != nil {
		panic("BUG: ssh default listener doctor check registration refused: " + err.Error())
	}
	registerSSHMetrics()
}
