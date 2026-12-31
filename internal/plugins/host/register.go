// Register the offline fallback for `show host` with the command registry.
// `show host` is a daemon command (host-cmd plugin); this fallback serves the
// same lazy structured hardware inventory tree and pipe pipeline in-process
// when no daemon is reachable, so an operator can read it before the daemon is
// up. Blank-imported by internal/component/plugin/all for its side effects: the
// generated composition root names every package that registers a command.

package host

import (
	"github.com/ze-software/ze/internal/component/command"
)

func init() {
	// Offline data fallback only: consulted solely when the daemon did not
	// answer, so it never shadows the daemon `show host` command. Returning
	// structured data lets the full pipe chain (`| cpu`, `| nics`, `| json`,
	// `| table`, `| status`, `| summary`, `| recursive`, etc.) run identically
	// online and offline.
	command.MustRegisterOfflineDataFallback("show host", runShowOfflineData)
	// show host trend is not an inventory section: its state lives only in
	// the daemon, so its fallback says the daemon is needed and why the daemon
	// did not answer (trend_offline.go). It is a data fallback like every
	// other, so a pipe chain typed after it is judged by the same route.
	command.MustRegisterOfflineDataFallback("show host trend", runShowTrendOffline)
	// Offline data fallback for `show system kernel`: consulted solely when
	// the daemon did not answer, returning the same structured kernel audit
	// tree and pipe views online and offline (kernel_audit.go).
	command.MustRegisterOfflineDataFallback("show system kernel", runShowSystemKernelOffline)
	// show system kernel log is not a kernel audit branch: the daemon reads the
	// log, so its fallback says the daemon is needed and why the daemon did not
	// answer (kernel_log_offline.go).
	command.MustRegisterOfflineDataFallback(cmdOfflineShowKernelLog, runShowKernelLogOffline)
}
