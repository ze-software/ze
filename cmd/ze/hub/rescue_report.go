// Design: docs/architecture/hub-architecture.md -- starting from an earlier accepted configuration.
// Related: rescue.go -- activeRescue state, RescueMark, and format helpers.
// Related: register_config_rescue.go -- runtime doctor check registration.
// Related: service_ssh.go -- SSH login warning integration.

package hub

import (
	"context"
	"io"
	"log/slog"
	"path/filepath"
	"strconv"
	"time"

	zeconfig "github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/infra"
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const rescueStampLayout = "2006-01-02 15:04:05"

// rescueReport holds the rendered text for every operator surface reporting
// that Ze runs an earlier configuration. It never holds a refused value or the
// internal word "rescue".
type rescueReport struct {
	RunningStampText string
	TerminalNotice   string
	LogMessage       string
	Fix              string
	LoginMessage     string
	LoginCommand     string
	DoctorMessage    string
	DoctorFix        string
}

// buildRescueReport renders one structured report over state for the terminal,
// error log, runtime doctor check, and SSH login warning.
func buildRescueReport(state *RescueState) rescueReport {
	stamp := state.RunningStamp.Format(rescueStampLayout)
	location := FormatRescueLocation(state.Mark)
	isFile := state.SourceMode == storage.ConfigSourceFile
	name := filepath.Base(state.Mark.ConfigPath)

	var target string
	var noChangeTarget string
	var hintLine string
	var fix string
	var loginFixVerb string
	var loginCmd string
	if isFile {
		target = state.Mark.ConfigPath
		noChangeTarget = "the file"
		hintLine = "To check the corrected file first: ze config validate " + state.Mark.ConfigPath
		fix = "correct the file, then run: ze signal reload"
		loginFixVerb = "Correct the file."
		loginCmd = "ze signal reload"
	} else {
		target = "the stored configuration " + name
		noChangeTarget = name
		hintLine = "The refused text: ze config cat file/active/" + name
		fix = "correct a copy of the text, then run: ze config import --name " + name + " <file>"
		loginFixVerb = "Correct a copy of the text."
		loginCmd = "ze config import --name " + name + " <file>"
	}

	var noChange textbuf.Buffer
	noChange.Str("No change made to ").Str(noChangeTarget).Str(" after that version is in force.")
	noChangeText := noChange.String()

	var term textbuf.Buffer
	term.Str("error: Ze runs an earlier configuration, because it refused ").
		Str(target).Str(location).Str(".\n")
	term.Str("  running: the version of ").Str(stamp).Str(", the last one that ran on this router\n")
	term.Str("  ").Str(noChangeText).Byte('\n')
	term.Str("  ").Str(hintLine).Byte('\n')

	if !isFile {
		term.Str(formatStoredKeepLines(name, state.LeftOut, state.RollbackRev))
	}
	term.Str("fix: ").Str(fix)

	var shared textbuf.Buffer
	shared.Str("Ze runs an earlier configuration (").Str(stamp).
		Str(", the last one that ran on this router), because it refused ").
		Str(target).Str(location).Str(". ").Str(noChangeText)
	sharedText := shared.String()

	var doctorMsg textbuf.Buffer
	doctorMsg.Str(sharedText)
	if !isFile && len(state.LeftOut) > 0 {
		doctorMsg.Str(" That version runs without ").Str(formatRescueLeftOut(state.LeftOut)).
			Str(", so a rollback to it is refused.")
	}

	var loginMsg textbuf.Buffer
	loginMsg.Str(sharedText).Byte(' ').Str(loginFixVerb)

	return rescueReport{
		RunningStampText: stamp,
		TerminalNotice:   term.String(),
		LogMessage:       sharedText,
		Fix:              fix,
		LoginMessage:     loginMsg.String(),
		LoginCommand:     loginCmd,
		DoctorMessage:    doctorMsg.String(),
		DoctorFix:        fix,
	}
}

// formatStoredKeepLines formats the rollback line for a stored configuration
// that runs whole, or the excluded-block notice and two ways out otherwise.
func formatStoredKeepLines(name string, leftOut []RescueLeftOut, rollbackRev int) string {
	var tb textbuf.Buffer
	if len(leftOut) == 0 {
		if rollbackRev > 0 {
			tb.Str("  To keep what runs: ze config rollback ").Str(strconv.Itoa(rollbackRev)).
				Byte(' ').Str(name).Byte('\n')
		}
		return tb.String()
	}
	tb.Str("  That version runs without ").Str(formatRescueLeftOut(leftOut)).
		Str(", so a rollback to it is refused.\n")
	if rollbackRev > 0 {
		tb.Str("  To keep it: correct that block and import the version, or stop Ze and run: ze config rollback ").
			Str(strconv.Itoa(rollbackRev)).Byte(' ').Str(name).Byte('\n')
		return tb.String()
	}
	tb.Str("  To keep it: correct that block and import the version, or stop Ze and run an offline rollback of ").
		Str(name).Byte('\n')
	return tb.String()
}

func formatRescueLeftOut(leftOut []RescueLeftOut) string {
	var tb textbuf.Buffer
	for i, item := range leftOut {
		if i > 0 {
			tb.Str(", ")
		}
		tb.Str(item.Service)
		if item.Display != "" {
			tb.Str(" (").Str(item.Display).Byte(')')
		}
	}
	return tb.String()
}

func collectRescueLeftOut(excludedBlocks []zeconfig.ExcludedBlock, excludedDataPlane []zeconfig.ExcludedDataPlane) []RescueLeftOut {
	total := len(excludedBlocks) + len(excludedDataPlane)
	if total == 0 {
		return nil
	}
	out := make([]RescueLeftOut, 0, total)
	for _, excl := range excludedBlocks {
		out = append(out, RescueLeftOut{
			Service: excl.Service,
			Display: configBlockDisplay(excl.Path),
		})
	}
	for _, excl := range excludedDataPlane {
		out = append(out, RescueLeftOut{
			Service: excl.Problem,
		})
	}
	return out
}

// lookupRescueRollbackRevision resolves the one-based revision number in
// ListVersions order matching stamp. It returns 0 when unavailable.
func lookupRescueRollbackRevision(store storage.Storage, configPath string, stamp time.Time) (int, error) {
	if store == nil {
		return 0, nil
	}
	if stamp.IsZero() {
		return 0, nil
	}
	versions, err := store.ListVersions(configPath)
	if err != nil {
		return 0, err
	}
	for i, v := range versions {
		if v.Date.Equal(stamp) {
			return i + 1, nil
		}
	}
	return 0, nil
}

// activateAndReportRescue populates the active rescue report details once
// start has parsed the earlier configuration, then emits the single error log
// line and terminal notice. It is a no-op outside rescue starts.
func activateAndReportRescue(store storage.Storage, configPath string, loadResult *zeconfig.LoadConfigResult, log *slog.Logger, console io.Writer) {
	state := activeRescue.Load()
	if state == nil {
		return
	}
	sourceMode := storage.SourceMode(store)
	leftOut := collectRescueLeftOut(loadResult.ExcludedBlocks, loadResult.ExcludedDataPlane)
	rollbackRev := 0
	if sourceMode != storage.ConfigSourceFile {
		rev, err := lookupRescueRollbackRevision(store, configPath, state.RunningStamp)
		if err != nil && log != nil {
			log.Warn("could not determine rollback revision for the earlier configuration",
				"code", codeDoctorConfigRescue, "config", configPath, "error", err)
		} else {
			rollbackRev = rev
		}
	}
	next := state.WithReportDetails(sourceMode, leftOut, rollbackRev)
	SetActiveRescue(next)
	report := buildRescueReport(next)
	emitRescueReport(report, next, log, console)
}

func emitRescueReport(report rescueReport, state *RescueState, log *slog.Logger, console io.Writer) {
	if log != nil {
		attrs := []slog.Attr{
			slog.String("code", codeDoctorConfigRescue),
			slog.String("config", state.Mark.ConfigPath),
			slog.String("running", report.RunningStampText),
			slog.String("fix", report.Fix),
		}
		if state.Mark.SettingPath != "" {
			attrs = append(attrs, slog.String("setting", state.Mark.SettingPath))
		}
		if state.Mark.Line > 0 {
			attrs = append(attrs, slog.Int("line", state.Mark.Line))
		}
		log.LogAttrs(context.Background(), slog.LevelError, report.LogMessage, attrs...)
	}
	if console != nil {
		var tb textbuf.Buffer
		tb.Str(report.TerminalNotice).Byte('\n')
		if _, err := console.Write(tb.Bytes()); err != nil && log != nil {
			log.Warn("the earlier configuration notice could not be written to the terminal",
				"code", codeDoctorConfigRescue, "error", err)
		}
	}
}

// checkConfigRescue returns the runtime doctor finding while this daemon runs
// an earlier configuration. Reading activeRescue directly keeps the finding in
// sync with endRescue.
func checkConfigRescue(diagnostic.DoctorCheckContext) []diagnostic.Diagnostic {
	state := activeRescue.Load()
	if state == nil {
		return nil
	}
	report := buildRescueReport(state)
	return []diagnostic.Diagnostic{{
		Code:     codeDoctorConfigRescue,
		Severity: diagnostic.SeverityError,
		Message:  report.DoctorMessage,
		Fix:      report.DoctorFix,
	}}
}

// rescueLoginWarning returns the CLI login warning while this daemon runs an
// earlier configuration.
func rescueLoginWarning() (infra.LoginWarning, bool) {
	state := activeRescue.Load()
	if state == nil {
		return infra.LoginWarning{}, false
	}
	report := buildRescueReport(state)
	return infra.LoginWarning{
		Message: report.LoginMessage,
		Command: report.LoginCommand,
	}, true
}
