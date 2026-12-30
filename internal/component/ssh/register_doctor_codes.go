// Design: docs/architecture/doctor-and-health-checks.md -- doctor diagnostic codes owned by internal/component/ssh.

package ssh

import "github.com/ze-software/ze/internal/core/diagnostic"

const exampleDoctorJSON = "ze doctor '|' json"

// doctorDiagnosticCodes is the explanation metadata for the doctor codes this package owns.
var doctorDiagnosticCodes = []diagnostic.CodeMeta{
	{
		Code:        codeSSHHostKeyMissing,
		Title:       "SSH host key not found",
		Description: "The SSH host key file could not be found at the expected path.",
		Examples:    []string{exampleDoctorJSON},
	},
	{
		Code:        CodeSSHLoginModeInvalid,
		Title:       "SSH login mode names no mode",
		Description: "environment ssh login-mode or the ze.ssh.login-mode environment variable holds a value other than operational or configuration, so plain SSH logins open in operational mode.",
		Examples:    []string{"set environment ssh login-mode configuration", exampleDoctorJSON},
	},
	{
		Code:        CodeSSHNoDefaultListener,
		Title:       "SSH listens in named network instances only",
		Description: "SSH is enabled with server entries only in named network instances and none in the default instance. Local shell commands such as ze show version connect to the daemon over SSH in the default network instance, so they cannot reach the daemon unless a default-instance SSH listener is also configured.",
		Examples:    []string{fixSSHDefaultListener, exampleDoctorJSON},
	},
}

func init() {
	for _, meta := range doctorDiagnosticCodes {
		if err := diagnostic.Register(meta); err != nil {
			panic("BUG: ssh: doctor code registration refused: " + err.Error())
		}
	}
}
