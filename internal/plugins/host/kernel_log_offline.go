// Design: docs/architecture/diagnostics/procfs-diagnostics.md -- the kernel log command
// Related: register.go -- registers the offline fallback of show system kernel log
// Related: kernel_audit.go -- the fallback of the parent command, show system kernel
// Related: trend_offline.go -- the same refusal for show host trend

package host

import (
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const cmdOfflineShowKernelLog = "show system kernel log"

// kernelLogOfflineRefusal is the answer of show system kernel log when the
// daemon did not answer. It names why the daemon did not answer and ends on the
// command that gets its answer, both as the route that asked the daemon learned
// them (unanswered).
func kernelLogOfflineRefusal(unanswered command.DaemonUnanswered) *opererr.Error {
	var problem textbuf.Buffer
	problem.Str(cmdOfflineShowKernelLog).Str(" needs the daemon, and ").Str(unanswered.Why())
	return opererr.New(problem.String(),
		"the daemon reads the kernel log for this command, so a command the daemon did not answer has no messages to show",
		unanswered.Fix())
}

// runShowKernelLogOffline answers show system kernel log when the daemon did
// not answer. It exists because the offline fallback of show system kernel
// matches the longest prefix: without it, show system kernel log would reach
// the kernel audit handler (runShowSystemKernelOffline), which does not read
// the log.
func runShowKernelLogOffline(_ command.ValidatedArgs, unanswered command.DaemonUnanswered) command.LocalAnswer {
	return command.LocalRefusal(1, kernelLogOfflineRefusal(unanswered))
}
