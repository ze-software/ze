// Design: docs/architecture/doctor-and-health-checks.md -- plugin state a runtime check reads
// Related: register_lifecycle.go -- registers this check at the runtime phase
// Related: ../server/doctor_snapshot.go -- PluginDoctorSnapshot, the state it reads
// Related: ../process/stopped.go -- the stop record, its message and its fix

package doctor

import (
	"errors"

	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// fixShowHealth is the fix of a row that cannot read the state it judges:
// the command that shows what the daemon reports instead.
const fixShowHealth = "ze show health"

// fixAskAgain is the fix while ze still starts: the state is there once its
// first plugin starts, so the same question then has an answer.
const fixAskAgain = "ze doctor"

// checkPluginStopped answers one error per configured plugin that is down:
// its failure policy left it stopped, the respawn limit disabled it, its
// restart failed or its startup handshake failed. Each names the plugin and
// why, and its fix is the command that starts it again. A plugin an accepted
// reload removed (whether running or already down) is unconfigured via
// ProcessManager.Unconfigure, clearing its stop record so it is no
// longer reported; a rejected reload preserves it.
//
// When the snapshot cannot be read it says so, as a warning, rather than
// answering no row, which would read as every plugin running. That warning also
// speaks for the registration and delivery checks (snapshotCheck), which read
// the same snapshot and stay silent then.
func checkPluginStopped(diagnostic.DoctorCheckContext) []diagnostic.Diagnostic {
	snapshot, err := server.PluginDoctorSnapshot()
	if err != nil {
		var message textbuf.Buffer
		message.Str("cannot tell whether every configured plugin is running and gets what it asked for: ").Err(err)
		fix := fixShowHealth
		if errors.Is(err, server.ErrDoctorSnapshotNotStarted) {
			fix = fixAskAgain
		}
		return []diagnostic.Diagnostic{{
			Code:     diagnostic.CodeDoctorPluginStopped,
			Severity: diagnostic.SeverityWarning,
			Message:  message.String(),
			Fix:      fix,
		}}
	}
	return pluginStoppedRows(&snapshot)
}

// pluginStoppedRows builds the rows from a snapshot.
func pluginStoppedRows(snapshot *server.DoctorSnapshot) []diagnostic.Diagnostic {
	var rows []diagnostic.Diagnostic
	for i := range snapshot.Plugins {
		state := &snapshot.Plugins[i]
		if !state.Configured {
			continue
		}
		if !state.Down {
			continue
		}
		// A generation that reached running clears the record; one that
		// is running while the record stands is between the two writes.
		if state.Running {
			continue
		}
		rows = append(rows, pluginStoppedRow(state.Name, &state.Stop, state.CleanupOwed, state.OpenPolicyOwed))
	}
	return rows
}

// pluginStoppedRow is the row for one down plugin, rendered from the shared
// process.StoppedMessage and process.StoppedFix declaration so ze show doctor
// and the doctor-plugin-stopped report-bus warning always agree. When
// openPolicyOwed is true, it adds a sentence stating that peers configured
// with this plugin's OPEN policy are refused until it runs again.
func pluginStoppedRow(name string, stop *process.PluginStop, cleanupOwed, openPolicyOwed bool) diagnostic.Diagnostic {
	effective := *stop
	if cleanupOwed {
		effective.CleanupOwed = true
	}
	var msg textbuf.Buffer
	msg.Str(process.StoppedMessage(name, &effective))
	if openPolicyOwed {
		msg.Str("; peers configured with this plugin's OPEN policy are refused until it runs again")
	}
	return diagnostic.Diagnostic{
		Code:     diagnostic.CodeDoctorPluginStopped,
		Severity: diagnostic.SeverityError,
		Message:  msg.String(),
		Fix:      process.StoppedFix(name, &effective),
	}
}
