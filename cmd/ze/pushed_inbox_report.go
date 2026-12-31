// Design: docs/architecture/appliance/device-config.md -- what Ze says about a pushed file
// Related: pushed_inbox.go -- the steps these messages report.
// Related: ze_core_start_recovery.go -- the launcher reports a try that ended before Ze served.

//go:build ze_core

package main

import (
	"context"
	"log/slog"

	"github.com/ze-software/ze/cmd/ze/hub"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/privilege"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// codePushedRecordFailed is the code every failed boot record reports under.
const codePushedRecordFailed = diagnostic.CodeDoctorStoreIntegrity

// pushedRunsStored says what runs when the file of the inbox is not used.
const pushedRunsStored = "Ze runs the configuration it already had"

// pushedMessage builds the operator error of one outcome from its cause.
type pushedMessage func(cause error) *opererr.Error

// pushedEventFix is where the operator reads the reason: the log line holds the
// whole message, which the length limits of an event can refuse.
const pushedEventFix = "ze show log recent | limit level err | limit component config"

// reportPushed says what became of the file: on stderr, as one log line with
// code, because the console of an appliance shows the log and not stderr, and as
// an event, which `ze show doctor` reads. The event text is fixed, so it holds
// no value of the file.
func reportPushed(refusal *opererr.Error, code string) {
	var tb textbuf.Buffer
	tb.Str("error: ").Err(refusal).Byte('\n').StdErr() //nolint:errcheck // the log line below carries the same text
	ctx, logger := context.Background(), slogutil.Logger("config")
	// Each call names its code, so that ./le arch doctor-coverage can match it.
	switch code {
	case hub.CodeDoctorConfigPushNotCleared:
		logger.LogAttrs(ctx, slog.LevelError, refusal.Problem(), refusal.LogAttrs(slog.String("code", hub.CodeDoctorConfigPushNotCleared))...)
		report.RaiseErrorFix("config", hub.CodeDoctorConfigPushNotCleared, pushedConfigPath,
			"Ze could not clear a pushed configuration file that it took, and takes no new one while it is there", pushedEventFix)
	case codePushedRecordFailed:
		// One log line, as for every boot record that fails (hub recordBootConfig).
		logger.LogAttrs(ctx, slog.LevelError, refusal.Problem(), refusal.LogAttrs(slog.String("code", codePushedRecordFailed))...)
	case hub.CodeDoctorConfigPushNotApplied:
		logger.LogAttrs(ctx, slog.LevelError, refusal.Problem(), refusal.LogAttrs(slog.String("code", hub.CodeDoctorConfigPushNotApplied))...)
		report.RaiseErrorFix("config", hub.CodeDoctorConfigPushNotApplied, pushedConfigPath,
			"Ze did not keep the pushed configuration file", pushedEventFix)
	default:
		panic("BUG: a pushed file was reported under the code " + code + ", which reportPushed does not name")
	}
}

// reportUsed says, once, that the file is now the stored configuration.
func (in *pushedInbox) reportUsed() {
	var tb textbuf.Buffer
	tb.Str("the configuration in ").Str(in.path).Str(" is now the active configuration, and the file was removed from the inbox")
	said := tb.String()
	var line textbuf.Buffer
	line.Str("config: ").Str(said).Byte('\n').StdErr() //nolint:errcheck // the log line below carries the same text
	slogutil.Logger("config").Info(said)
}

// refusedBeforeBoot is a file that the check before the boot refused.
func (in *pushedInbox) refusedBeforeBoot(cause error) *opererr.Error {
	kept := pushedRefusedPath(in.path)
	return opererr.New(
		"the configuration in "+in.path+" was not used: "+pushedReason(cause),
		pushedRunsStored+". The file is now "+kept,
		pushedCorrect(in.path),
	)
}

// earlierTryFailed is a taken file that this start found and did not run.
// cause is the failure to read it, nil when its text is another one than the
// stored configuration.
func (in *pushedInbox) earlierTryFailed(cause error) *opererr.Error {
	kept := pushedRefusedPath(in.path)
	return opererr.Wrap(cause,
		"Ze did not keep the configuration in "+in.path,
		"an earlier start took the file and ended before Ze stored the configuration, or could not remove the file. "+
			"Ze gives a file one try, so it runs the configuration it already had. The file is now "+kept,
		pushedCorrect(in.path),
	)
}

// unusable is a file that Ze took and could not read, or whose taken name is
// not known to be on the disk.
func (in *pushedInbox) unusable(cause error) *opererr.Error {
	return opererr.Wrap(cause,
		"Ze could not use the file from "+in.path,
		pushedRunsStored+". The file is now "+pushedRefusedPath(in.path),
		"copy the file to "+in.path+" again, readable by the user Ze runs as, then restart ze: "+pushedRestart(),
	)
}

// notTaken is a file that stays in the inbox because it could not be renamed.
func (in *pushedInbox) notTaken(cause error) *opererr.Error {
	return opererr.Wrap(cause,
		"Ze could not move "+in.path,
		"a file that Ze cannot move would run at each start and undo later commits. "+pushedRunsStored,
		"ze config import --name "+in.configName+" "+in.path+" && rm "+in.path,
	)
}

// notCleared is a taken file that could not be removed or renamed. why is the
// reason the file was not used, nil when it holds the stored configuration.
func (in *pushedInbox) notCleared(cause, why error) *opererr.Error {
	taken := pushedTakenPath(in.path)
	var tb textbuf.Buffer
	if why != nil {
		tb.Str("Ze did not use the configuration in it: ").Str(pushedReason(why)).Str(". ")
	}
	tb.Str("The file never runs again, but Ze takes no new file while it is there")
	return opererr.Wrap(cause, "Ze could not clear "+taken, tb.String(), "rm "+taken)
}

// recordFailed is a store that did not record the configuration Ze serves with.
func (in *pushedInbox) recordFailed(cause error) *opererr.Error {
	kept := pushedRefusedPath(in.path)
	return opererr.Wrap(cause,
		"boot configuration not recorded in the store; configuration changes are refused until ze restarts",
		"Ze runs the configuration in "+in.path+" now, but the next start runs the configuration that is stored",
		"ze data check, then restart ze: "+pushedRestart()+"; then, if "+kept+" is there, "+pushedUseAgain(in.path),
	)
}

// pushedRefusedAtBoot is a text that only the boot could judge, and refused.
// mark names the place of the refusal and never the refused value.
func pushedRefusedAtBoot(inbox string, mark hub.RescueMark) *opererr.Error {
	kept := pushedRefusedPath(inbox)
	return opererr.New(
		"Ze refused the configuration in "+inbox+hub.FormatRescueLocation(mark),
		"Ze starts again now with the configuration it already had, and keeps the file as "+kept,
		pushedCorrect(inbox),
	)
}

// pushedTryEnded is a start that ended before it served with the text.
func pushedTryEnded(inbox string) *opererr.Error {
	return opererr.New(
		"Ze did not start with the configuration in "+inbox+". The failure is on the lines above",
		"the next start runs the configuration that Ze already had, and keeps the file as "+pushedRefusedPath(inbox)+
			". A supervisor starts Ze again by itself",
		"ze start",
	)
}

// pushedReason answers why the check refused a text. A refusal that names its
// setting is told by that name and the line, because the text of the refusal
// can hold the refused value, which can be a secret.
func pushedReason(cause error) string {
	mark := hub.BuildRescueMark(hub.RescueRequest{Reason: hub.RescueReasonLoadConfig, Cause: cause})
	if mark.SettingPath == "" {
		return cause.Error()
	}
	return "Ze refused the value" + hub.FormatRescueLocation(mark)
}

// pushedCorrect answers how to repair the kept file and use it again. It starts
// with the command that prints the whole refusal, because pushedReason leaves out
// what can hold a secret.
func pushedCorrect(inbox string) string {
	return "ze config validate " + pushedRefusedPath(inbox) + ", correct what it reports, then " + pushedUseAgain(inbox)
}

// pushedUseAgain answers how to give the kept file another try, which only the
// operator does.
func pushedUseAgain(inbox string) string {
	return "mv " + pushedRefusedPath(inbox) + " " + inbox + ", then restart ze: " + pushedRestart()
}

// pushedRestart answers the restart command of this process. gokrazy starts Ze
// again after `ze signal restart`, as systemd does after its own command.
func pushedRestart() string {
	if env.IsEnabled("ze.gokrazy.enabled") {
		return "ze signal restart"
	}
	return privilege.RestartRemedy()
}
