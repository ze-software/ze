// Design: docs/architecture/doctor-and-health-checks.md -- runtime check of a commit that Ze can neither keep nor revert
// Related: monitored.go -- keep, which marks a window whose record stays
// Related: confirm.go -- revertFailed, which marks a window whose revert failed

package confirm

import (
	"sync"

	"github.com/ze-software/ze/internal/component/cli/contract"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// CodeDoctorCommitStuck is the code of a confirmed or monitored commit that Ze
// could not revert, or could not make permanent.
const CodeDoctorCommitStuck = "doctor-commit-window-stuck"

const (
	commitStuckCheckName = "commit-window-stuck"
	commitStuckOrder     = 865
)

// stuck holds the windows whose revert or keep failed. Each entry is added by the
// window's worker and removed by it when the window ends, starts again or stops, so
// it holds no more than the windows of this process: one in a daemon.
var stuck = struct {
	sync.Mutex
	windows map[*Window]struct{}
}{windows: make(map[*Window]struct{})}

func markStuck(w *Window) {
	stuck.Lock()
	defer stuck.Unlock()
	stuck.windows[w] = struct{}{}
}

func clearStuck(w *Window) {
	stuck.Lock()
	defer stuck.Unlock()
	delete(stuck.windows, w)
}

func init() {
	if err := diagnostic.Register(diagnostic.CodeMeta{
		Code:  CodeDoctorCommitStuck,
		Title: "A commit can be neither reverted nor made permanent",
		Description: "A confirmed or a monitored commit reached its end, and Ze could not go back to the earlier configuration, or could not remove the record that makes a restart go back. " +
			"The commit stays in use, and Ze refuses every other commit meanwhile. It tries eight times in all, with longer waits. " +
			"In a configuration session of the user who made the commit, run `commit abort` to go back to the earlier configuration, or `commit accept` to keep the one in use. Ze refuses `commit accept` for a monitored commit that a Ze defect stopped before it was complete. A restart of Ze goes back to the earlier one.",
		Examples: []string{
			"ze show doctor",
			"ze show diagnostic " + CodeDoctorCommitStuck,
		},
	}); err != nil {
		panic("BUG: config/confirm: doctor code registration refused: " + err.Error())
	}
	if err := diagnostic.RegisterDoctorCheck(diagnostic.DoctorCheck{
		Name:         commitStuckCheckName,
		Phase:        diagnostic.DoctorPhaseRuntime,
		Order:        commitStuckOrder,
		Component:    "config",
		Dependencies: []string{"commit-window"},
		Platforms:    []string{diagnostic.DoctorPlatformAny},
		Codes:        []string{CodeDoctorCommitStuck},
		Check:        checkCommitStuck,
	}); err != nil {
		panic("BUG: config/confirm: doctor check registration refused: " + err.Error())
	}
}

// checkCommitStuck reports each window that waits for its owner.
func checkCommitStuck(diagnostic.DoctorCheckContext) []diagnostic.Diagnostic {
	stuck.Lock()
	windows := make([]*Window, 0, len(stuck.windows))
	for w := range stuck.windows {
		windows = append(windows, w)
	}
	stuck.Unlock()

	var found []diagnostic.Diagnostic
	for _, w := range windows {
		status, open := w.Status()
		if !open {
			continue
		}
		if report, failed := stuckReport(status); failed {
			found = append(found, report)
		}
	}
	return found
}

// stuckReport is the finding for one window, and false when nothing failed.
func stuckReport(status Status) (diagnostic.Diagnostic, bool) {
	var message textbuf.Buffer
	message.Str("The ").Str(commitKind(status.Monitored)).Str(" by ").Str(status.User)
	switch {
	case status.RevertFailed != nil:
		message.Str(" could not be reverted: ").Err(status.RevertFailed)
	case status.KeepFailed != nil:
		message.Str(" could not be made permanent, so a restart would revert it: ").Err(status.KeepFailed)
	default:
		return diagnostic.Diagnostic{}, false
	}
	message.Str(". Every other commit is refused until it ends.")

	var fix textbuf.Buffer
	fix.Str("In 'ze cli' as ").Str(status.User).Str(", run 'configure', then '").
		Str(contract.CommitCommand(contract.CommitAbort)).Str("' to go back to the earlier configuration")
	if !status.HalfApplied {
		fix.Str(" or '").Str(contract.CommitCommand(contract.CommitAccept)).Str("' to keep the one in use")
	}
	return diagnostic.Diagnostic{
		Code:     CodeDoctorCommitStuck,
		Severity: diagnostic.SeverityError,
		Message:  message.String(),
		Fix:      fix.String(),
	}, true
}
