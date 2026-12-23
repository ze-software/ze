// Design: docs/architecture/doctor-and-health-checks.md -- doctor diagnostic codes owned by internal/component/sysctl.

package sysctl

import "github.com/ze-software/ze/internal/core/diagnostic"

const (
	codeDoctorSysctlEventEmit      = "doctor-sysctl-event-emit"
	codeDoctorSysctlOriginalUnread = "doctor-sysctl-original-unread"
	// codeDoctorSysctlNotApplied is a warning that lasts as long as its setting waits.
	codeDoctorSysctlNotApplied = "doctor-sysctl-not-applied"
	// codeDoctorSysctlWriteFailed is for a value that Ze puts back on its own, with no operator
	// or plugin that waits for the answer.
	codeDoctorSysctlWriteFailed = "doctor-sysctl-write-failed"
	// codeDoctorSysctlDefaultConflict is for two sources that want two values for one key.
	codeDoctorSysctlDefaultConflict = "doctor-sysctl-default-conflict"
)

// The commands that show these problems.
const (
	showDoctorCommand = "ze show doctor"
	showErrorsCommand = "ze show errors"
	showSysctlCommand = "ze show sysctl"
)

// doctorDiagnosticCodes is the explanation metadata for the doctor codes this package owns.
var doctorDiagnosticCodes = []diagnostic.CodeMeta{
	{
		Code:        doctorSysctlProcfsCode,
		Title:       "Sysctl key not writable or undetermined",
		Description: "Sysctl settings are configured, and this process cannot write one or more configured /proc/sys key files (net.* keys need CAP_NET_ADMIN or root; other keys need root; /proc/sys may be read-only) or cannot determine whether they are writable.",
		Examples:    []string{"ze doctor '|' json", "ze show diagnostic doctor-sysctl-procfs"},
	},
	{
		Code:        codeDoctorSysctlEventEmit,
		Title:       "Sysctl EventBus notification could not be emitted",
		Description: "The sysctl plugin applied a kernel tunable or answered a query, then failed to emit the result event on the EventBus. Subscribing plugins or query callers did not receive the notification even though the kernel write completed. Verify active tunables with `ze show sysctl` and inspect daemon health with `ze show doctor`.",
		Examples:    []string{showDoctorCommand, showErrorsCommand, showSysctlCommand, "ze show diagnostic " + codeDoctorSysctlEventEmit},
	},
	{
		Code:        codeDoctorSysctlOriginalUnread,
		Title:       "Original kernel sysctl value could not be read before writing",
		Description: "Before modifying a kernel tunable for the first time, the sysctl plugin could not read the pre-existing value from the OS. The new value is still written, but Ze has no saved original value to restore when this tunable is cleared or when Ze stops cleanly. Inspect active tunables with `ze show sysctl` and check `/proc/sys` permissions with `ze show doctor`.",
		Examples:    []string{showDoctorCommand, showErrorsCommand, showSysctlCommand, "ze show diagnostic " + codeDoctorSysctlOriginalUnread},
	},
	{
		Code:        codeDoctorSysctlNotApplied,
		Title:       "Configured sysctl setting is not in the kernel",
		Description: "The configuration has a sysctl setting whose value Ze has not written. Most often the network interface that the key names is not there: Ze keeps the setting and writes it when the interface comes. For a key of the kernel itself, the kernel module that gives the key is not loaded, or the value was refused at startup. Every other setting is applied.",
		Examples:    []string{showDoctorCommand, "ze show warnings", "ze show interface", "ze show diagnostic " + codeDoctorSysctlNotApplied},
	},
	{
		Code:        codeDoctorSysctlWriteFailed,
		Title:       "Kernel tunable could not be put back",
		Description: "Ze could not read or write a kernel tunable that it manages, while it put a value back on its own: after Linux changed the key with a write of another one, after a part of Ze withdrew the value it asked for, or when Ze stopped. The kernel can have another value than Ze reports or than it had before Ze. The event names the key and the answer of the kernel. Compare the key with `ze show sysctl`, and check with `ze show doctor` that Ze can write under `/proc/sys`.",
		Examples:    []string{showDoctorCommand, showErrorsCommand, showSysctlCommand, "ze show diagnostic " + codeDoctorSysctlWriteFailed},
	},
	{
		Code:        codeDoctorSysctlDefaultConflict,
		Title:       "Two parts of Ze want different values for one kernel tunable",
		Description: "Two plugins, or two sysctl profiles, ask for different values of the same kernel tunable, and the configuration has no sysctl setting for it. Ze uses the value that was asked for last, so the other plugin or profile can work in another way than you expect. The event names the key, both values and who asked for them. Choose the value in the configuration with `set sysctl setting <key> value <value>`: a configured value wins over both. For two profiles you can also remove one from the interface unit.",
		Examples:    []string{showDoctorCommand, showErrorsCommand, showSysctlCommand, "ze show diagnostic " + codeDoctorSysctlDefaultConflict},
	},
}

func init() {
	for _, meta := range doctorDiagnosticCodes {
		if err := diagnostic.Register(meta); err != nil {
			panic("BUG: sysctl: doctor code registration refused: " + err.Error())
		}
	}
	if err := diagnostic.RegisterEventCode(diagnostic.EventCode{Code: codeDoctorSysctlEventEmit}); err != nil {
		panic("BUG: sysctl: event-emit event code registration refused: " + err.Error())
	}
	if err := diagnostic.RegisterEventCode(diagnostic.EventCode{Code: codeDoctorSysctlNotApplied}); err != nil {
		panic("BUG: sysctl: not-applied event code registration refused: " + err.Error())
	}
	if err := diagnostic.RegisterEventCode(diagnostic.EventCode{Code: codeDoctorSysctlOriginalUnread}); err != nil {
		panic("BUG: sysctl: original-unread event code registration refused: " + err.Error())
	}
	if err := diagnostic.RegisterEventCode(diagnostic.EventCode{Code: codeDoctorSysctlWriteFailed}); err != nil {
		panic("BUG: sysctl: write-failed event code registration refused: " + err.Error())
	}
	if err := diagnostic.RegisterEventCode(diagnostic.EventCode{Code: codeDoctorSysctlDefaultConflict}); err != nil {
		panic("BUG: sysctl: default-conflict event code registration refused: " + err.Error())
	}
}
