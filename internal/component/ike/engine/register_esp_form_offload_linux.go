// Design: docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md -- detect a loaded ESP GRO module before calling both receive paths usable
// Related: doctor_esp_form_offload_linux.go -- the engine's read-only runtime check

//go:build linux

package engine

import (
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// The check compares the host's module list with the receiver's state, which only the
// running engine holds, so it uses the same runtime callback as that state.
func init() {
	engineDoctorChecks = append(engineDoctorChecks, engineDoctorCheck{
		decl: rpc.DoctorCheckDecl{
			Name:  "ipsec-esp-form-offload",
			Phase: rpc.DoctorPhaseRuntime,
			Order: 743,
			Codes: []string{
				codeDoctorIPsecESPFormOffload,
				codeDoctorIPsecESPFormOffloadUnknown,
			},
		},
		answer: answerESPFormOffload,
	})
}
