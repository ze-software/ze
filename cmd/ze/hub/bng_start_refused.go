// Design: docs/architecture/core-design.md -- Plugin failure decisions
//
// The report of an L2TP or PPPoE subsystem that was registered and then refused
// to start. Neither holds the boot, so the engine leaves it down
// (engine.RegisterOptionalSubsystem) and calls subsystemAvailability, which
// records it as every other service this start left down.
//
// Related: register_l2tp.go -- the registrations that pass subsystemAvailability
// Related: service_not_started.go -- the record, the log line and the doctor finding

//go:build ze_l2tp

package hub

import (
	"errors"
	"io"
	"log/slog"
	"os"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/l2tp/pppoe"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/privilege"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// The Subject each subsystem declares in its pluginserver.SubsystemAbsence, so
// a `show` command that finds no service is answered with the refused start.
const (
	subjectL2TP  = "L2TP"
	subjectPPPoE = "PPPoE"
)

// signalReloadCommand asks the running ze to reload, which tries to start
// PPPoE again.
const signalReloadCommand = "ze signal reload"

// disablePPPoECommand is the configuration command that lets ze accept commits
// while PPPoE cannot start for a reason the configuration does not name.
const disablePPPoECommand = "set pppoe enabled false"

// l2tpAvailability answers the callback of the L2TP subsystem. L2TP binds its
// listeners only when ze starts, so its correction needs a restart.
func l2tpAvailability() func(refusal error) {
	return subsystemAvailability(slogutil.Logger("hub.bng"), os.Stderr, serviceNameL2TP,
		subjectL2TP, privilege.RestartRemedy())
}

// pppoeAvailability answers the callback of the PPPoE subsystem, which every
// reload tries to bring up.
func pppoeAvailability() func(refusal error) {
	return subsystemAvailability(slogutil.Logger("hub.bng"), os.Stderr, serviceNamePPPoE, subjectPPPoE, "")
}

// subsystemAvailability answers the callback the engine calls with why the
// service is down while the configuration asks for it, and with nil once that
// ends. subject and restart are those of startRefused.
func subsystemAvailability(log *slog.Logger, console io.Writer, service, subject, restart string) func(refusal error) {
	return func(refusal error) {
		pluginserver.SetSubsystemStartRefused(subject, refusal != nil)
		if refusal == nil {
			clearServiceNotStarted(log, service)
			return
		}
		replaceServiceNotStarted(log, console, notStarted(service, startRefused(service, subject, restart, refusal)))
	}
}

// replaceServiceNotStarted reports down as reportServiceNotStarted does, in
// place of the earlier records of the same service. The engine tells a later
// refusal with no nil between when another configuration is in force, and the
// fix of the earlier one is then wrong.
func replaceServiceNotStarted(log *slog.Logger, console io.Writer, down serviceNotStarted) {
	servicesNotStarted.Lock()
	servicesNotStarted.list = append(slices.DeleteFunc(servicesNotStarted.list, func(earlier serviceNotStarted) bool {
		return earlier.service == down.service
	}), down)
	servicesNotStarted.Unlock()
	announceServiceNotStarted(log, console, down)
}

// clearStartedPPPoE drops the report of a PPPoE that runs. The engine clears
// the refusals it told itself. It knows nothing of a pppoe block that validation
// refused at start: PPPoE then started idle, without that block, and a commit
// that corrects the block starts it.
func clearStartedPPPoE() {
	if pppoe.LookupService() == nil {
		return
	}
	clearServiceNotStarted(slogutil.Logger("hub.bng"), serviceNamePPPoE)
}

// clearServiceNotStarted drops the records of a service that a later commit
// applied, so `ze doctor` stops reporting it. service is the name its report
// carries. It logs nothing when there is no such record.
func clearServiceNotStarted(log *slog.Logger, service string) {
	servicesNotStarted.Lock()
	recorded := len(servicesNotStarted.list)
	servicesNotStarted.list = slices.DeleteFunc(servicesNotStarted.list, func(down serviceNotStarted) bool {
		return down.service == service
	})
	cleared := len(servicesNotStarted.list) < recorded
	servicesNotStarted.Unlock()
	if !cleared {
		return
	}
	log.Info("a service that did not start with ze now follows the committed configuration", "service", service)
}

// startRefused answers the operator error of a service that was built and then
// refused to start, as cause says. subject names it in prose. restart is the
// command that restarts ze when only a restart starts the service, and empty
// when a reload does.
//
// The why holds every error joined in cause, because the text report of
// `ze doctor` shows the message and the fix alone. It also says what must come
// before or after the fix, so that the fix is one command and nothing else.
func startRefused(service, subject, restart string, cause error) *opererr.Error {
	problem := "The " + service + " did not start."
	correction := configCorrection(cause)
	var why textbuf.Buffer
	// A why written as a sentence keeps its period before the cause that follows.
	reason := strings.ReplaceAll(opererr.WithoutFixes(cause.Error()), ".: ", ": ")
	why.Str(strings.TrimSuffix(reason, "."))

	if restart != "" {
		// Nothing tries the service again before the restart, so a commit can
		// have changed what the reason names since.
		if correction == "" {
			why.Str(". First repair what this names")
		} else {
			why.Str(". If the configuration still names this, first repair it on the host, or run `").Str(correction).
				Str("` in the configuration and commit. ").Str(subject).Str(" needs at least one listener")
		}
		why.Str(". ").Str(subject).Str(" starts only when ze starts")
		return opererr.New(problem, "When ze started: "+why.String(), restart)
	}
	if correction == "" {
		why.Str(". First repair what this names. Each reload tries to start ").Str(subject).
			Str(" again, and until it starts ze refuses every commit that keeps it enabled. To commit without ").
			Str(subject).Str(", first run `").Str(disablePPPoECommand).Str("` in the configuration")
		return opererr.New(problem, why.String(), signalReloadCommand)
	}
	why.Str(". ").Str(subject).Str(" starts when a commit corrects this, with no restart. If you repair the host instead, run `").
		Str(signalReloadCommand).Str("`")
	return opererr.New(problem, why.String(), correction)
}

// configCorrection answers the configuration command that corrects cause: the
// fix of its first operator error when that fix edits the configuration. It is
// empty when the fix is another command, such as `ze doctor`, or absent.
func configCorrection(cause error) string {
	refusal, isOperatorError := errors.AsType[*opererr.Error](cause)
	// refuse-by-default: guards startRefused -- an empty correction makes it say that no commit corrects the cause
	if !isOperatorError {
		return ""
	}
	fix := refusal.Fix()
	if strings.HasPrefix(fix, "delete ") {
		return fix
	}
	if strings.HasPrefix(fix, "set ") {
		return fix
	}
	return ""
}
