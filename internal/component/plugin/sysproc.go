// Design: docs/architecture/api/process-protocol.md -- how an external plugin is started
// Related: sysproc_linux.go -- NewSysProcAttr, the Setpgid this signal relies on
// Related: declarations.go -- QueryDeclaration, the declaration query that forks with this
// Related: process/exitwait_other.go -- newPluginShell, the live start that forks with this off Linux

package plugin

import (
	"errors"
	"os"
	"os/exec"
	"syscall"
)

// KillGroupOnCancel gives cmd a group stop: the fork puts the plugin in a
// process group of its own, and a canceled context signals that whole group.
// The declaration query calls it, and so does the live start on every platform
// but Linux. On Linux the live start forks with no context and signals the
// same group itself, after the plugin's exit grace, because a Cancel run from
// exec's own goroutine can fire after the reap (process/exitwait_linux.go).
//
// The two halves are one function because either half alone stops nothing
// extra. Attributes with no Cancel leave exec.CommandContext's own Cancel in
// place, which kills the direct child; that child is the shell, and a shell
// that did not exec-optimize the run string keeps the plugin as its own child,
// so the plugin runs on. A Cancel with no Setpgid signals a group that does not
// exist (KillProcessGroup).
//
// A group that is gone is a child that already ended: exec runs Cancel from its
// own goroutine, so Wait can reap the child between the cancellation and the
// signal. Cancel then answers os.ErrProcessDone, as exec asks, and Wait reports
// how the child ended. Any other error there makes Wait report a failed stop for
// a child that exited well.
//
// The caller MUST NOT write cmd.SysProcAttr or cmd.Cancel after this call.
// cmd.WaitDelay is left to the caller, because what bounds Wait depends on
// which pipes that caller gave the child.
func KillGroupOnCancel(cmd *exec.Cmd) {
	cmd.SysProcAttr = NewSysProcAttr()
	cmd.Cancel = func() error {
		err := KillProcessGroup(cmd.Process.Pid)
		// The attributes above made the group, so ESRCH cannot mean that the
		// child never had one.
		if errors.Is(err, syscall.ESRCH) {
			return os.ErrProcessDone
		}
		return err
	}
}

// KillProcessGroup stops the plugin started at pid and everything that plugin
// started, by signaling the process group pid heads.
//
// The negative pid is what makes the signal reach the group rather than the
// one process, and the group exists because the fork asked for it
// (NewSysProcAttr, Setpgid). A caller that has not set that attribute MUST NOT
// call this: the child then stays in ze's own group, so no group is headed by
// that pid, the kernel answers ESRCH, and the stop signals nothing at all. The
// failure is a stop that silently does nothing, not a signal that reaches ze
// (`ai/rules/principles.md`).
func KillProcessGroup(pid int) error {
	return syscall.Kill(-pid, syscall.SIGKILL)
}
