// Design: docs/architecture/doctor-and-health-checks.md -- doctor diagnostic codes owned by internal/plugins/tftpserver.
// Related: config_tx.go -- warnUnresolved, the unresolved-interface warning site
// Related: handler.go -- runTransfer dial-failure warning site
// Related: window_send.go -- sendWindow file-read-failure warning site

package tftpserver

import "github.com/ze-software/ze/internal/core/diagnostic"

const (
	codeDoctorTFTPInterfaceUnresolved = "doctor-tftp-interface-unresolved"
	codeDoctorTFTPTransferDialFailed  = "doctor-tftp-transfer-dial-failed"
	codeDoctorTFTPFileReadFailed      = "doctor-tftp-file-read-failed"

	exampleDoctorJSON     = "ze doctor '|' json"
	exampleShowWarnings   = "ze show warnings"
	exampleShowErrors     = "ze show errors"
	exampleShowDiagPrefix = "ze show diagnostic "
)

// codeTFTPListen is the code ze doctor gives a TFTP listener that cannot bind:
// its listener check reads the selector from the config
// (internal/component/doctor).
const codeTFTPListen = "doctor-tftp-listen"

// doctorDiagnosticCodes is the explanation metadata for the doctor codes this package owns.
var doctorDiagnosticCodes = []diagnostic.CodeMeta{
	{
		Code:  codeDoctorTFTPInterfaceUnresolved,
		Title: "TFTP server does not serve an interface that stands for no device it can bind",
		Description: "When ze started, a listen-interface was absent, its device name was longer than Linux allows, its " +
			"os-name or mac match selector named no present device or a MAC address that several devices carry, or ze " +
			"could not look the selector up. The TFTP server binds no other device in its place, so it does not serve " +
			"that interface. The warning names the cause and its fix. Restart ze after the fix, unless you changed " +
			"service tftp-server: that commit binds again. `ze show interface` lists the devices.",
		Examples: []string{exampleDoctorJSON, exampleShowWarnings, exampleShowDiagPrefix + codeDoctorTFTPInterfaceUnresolved},
	},
	{
		Code:  codeDoctorTFTPTransferDialFailed,
		Title: "TFTP server could not open a transfer UDP socket",
		Description: "The TFTP server accepted a read request but could not dial a UDP transfer socket back to the " +
			"client address, so the client received no data blocks and will time out. Check routing, firewall rules, " +
			"and socket limits with `ze show interface` and `ze show doctor`.",
		Examples: []string{exampleDoctorJSON, exampleShowErrors, exampleShowDiagPrefix + codeDoctorTFTPTransferDialFailed},
	},
	{
		Code:  codeDoctorTFTPFileReadFailed,
		Title: "TFTP server failed reading a file block during transfer",
		Description: "The TFTP server encountered a local file I/O error while reading a DATA block for an active " +
			"client transfer and aborted the transfer. Check storage health and file permissions under the configured " +
			"TFTP root-directory with `ze show doctor`.",
		Examples: []string{exampleDoctorJSON, exampleShowErrors, exampleShowDiagPrefix + codeDoctorTFTPFileReadFailed},
	},
}

// doctorEventCodes declares the transient report-bus event codes this package raises.
var doctorEventCodes = []diagnostic.EventCode{
	{Code: codeDoctorTFTPInterfaceUnresolved},
	{Code: codeDoctorTFTPTransferDialFailed},
	{Code: codeDoctorTFTPFileReadFailed},
}

func init() {
	for _, meta := range doctorDiagnosticCodes {
		if err := diagnostic.Register(meta); err != nil {
			panic("BUG: tftpserver: doctor code registration refused: " + err.Error())
		}
	}
	for _, ev := range doctorEventCodes {
		if err := diagnostic.RegisterEventCode(ev); err != nil {
			panic("BUG: tftpserver: doctor event code registration refused: " + err.Error())
		}
	}
}
