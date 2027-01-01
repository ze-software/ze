// Design: docs/architecture/doctor-and-health-checks.md -- the local route asks the running daemon first
// Overview: answer.go -- the one producer and the request it reads
// Related: doctor.go -- runChecks, the local checks the fallback runs
//
// The local `ze doctor` answers for the box, and part of the box's state lives
// only in the running daemon: the runtime-phase checks and the plugins'
// doctor checks read it. So the local route asks the daemon for its
// `show doctor` answer over SSH, the client every `ze <verb>` daemon command
// uses, and draws that answer. When no daemon answers, it runs the local
// checks and adds one doctor-runtime-not-checked warning saying why and which
// command gets the daemon's answer. A failed ask is never read as a healthy
// runtime.

package doctor

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"sync/atomic"
	"time"

	"github.com/ze-software/ze/internal/component/cli/sshclient"
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/drift"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// showDoctorCommand is the daemon form of ze doctor the local route sends.
const showDoctorCommand = "show doctor"

// daemonDoctorTimeout bounds the local route's SSH ask to the running daemon. It is
// 67 s: the connection and the login (20 s), the doctor checks of the plugins (15 s,
// whatever their number), the drift sweep that the daemon runs after them (30 s), and
// 2 s for the other checks and the answer.
const daemonDoctorTimeout = sshclient.ConnectTimeout + plugin.DoctorPluginsTimeout + drift.SweepTimeout + 2*time.Second

// The fix line of the doctor-runtime-not-checked row, one per reason no
// daemon answered.
const (
	// fixStartDaemon starts the daemon, whose show doctor runs the runtime checks.
	fixStartDaemon = "ze start"
	// fixAskAsAccount asks the running daemon from an account that can log in to it.
	fixAskAsAccount = `ze cli --user <name> -c "show doctor"`
	// fixAskDaemon asks the running daemon and prints its own rendering of the answer.
	fixAskDaemon = "ze show doctor"
	// fixAskActiveConfig asks the running daemon about the config it holds.
	fixAskActiveConfig = "ze doctor"
	// fixDaemonStatus says whether a daemon runs and where it listens.
	fixDaemonStatus = "ze status"
)

// daemonAsk sends one show doctor command line to the running daemon and
// answers its readiness result. A failure is a *daemonUnanswered, which says
// why no daemon answered and the command that gets an answer.
// askDaemonOverSSH is the production ask; a test hands a stub.
type daemonAsk func(command string) (diagnostic.DoctorResult, error)

// daemonUnanswered is why no daemon answered the local route, and the
// command that gets the daemon's answer.
type daemonUnanswered struct {
	why string
	fix string
}

func (e *daemonUnanswered) Error() string { return e.why }

// daemonExecOverride, when set, carries the local route's show doctor line to
// a daemon dispatcher in the same process instead of the SSH listener. Only a
// test sets it (SetDaemonExecForTest): a test that compares `ze doctor` with
// the daemon's answer builds its dispatcher in process, where no SSH listener
// runs, and the local route is designed to draw that daemon's answer.
var daemonExecOverride atomic.Pointer[func(line string) (string, error)]

// testDaemonAddress names the in-process daemon in a message about its answer.
const testDaemonAddress = "the in-process test daemon"

// SetDaemonExecForTest makes the local route send its show doctor line to exec,
// which answers the dispatcher's JSON as `show doctor | raw` does over SSH, and
// answers the function that restores the SSH route. The answer is decoded by
// the same decodeDaemonDoctor the SSH route uses, so a reply that is not a
// doctor result is still no answer. Tests only. MUST call the restore function
// (t.Cleanup) before another test runs the local route.
func SetDaemonExecForTest(exec func(line string) (string, error)) (restore func()) {
	previous := daemonExecOverride.Swap(&exec)
	return func() { daemonExecOverride.Store(previous) }
}

// askDaemonOverride is the daemonAsk over a test's in-process daemon.
func askDaemonOverride(exec func(line string) (string, error), line string) (diagnostic.DoctorResult, error) {
	output, err := exec(line)
	if err != nil {
		var why textbuf.Buffer
		why.Str(testDaemonAddress).Str(" did not answer ").Str(line).Str(" (").Err(err).Str(")")
		return diagnostic.DoctorResult{}, &daemonUnanswered{why: why.String(), fix: fixAskAsAccount}
	}
	return decodeDaemonDoctor(output, testDaemonAddress)
}

// answerLocalWith is the local route over one ask: the daemon's answer, drawn
// here, when the daemon answers; otherwise the local checks and the
// doctor-runtime-not-checked row. A not-ready answer exits 1 here, whichever
// way the route prints it (exitNotReady).
func answerLocalWith(validated command.ValidatedArgs, ask daemonAsk) command.LocalAnswer {
	return exitNotReady(answerDoctor(validated, func(_ doctorRequest, configPath string) command.LocalAnswer {
		result, err := askDaemonDoctor(validated.Tokens(), configPath, ask)
		if err == nil {
			return command.LocalAnswer{Payload: readinessAnswer{DoctorResult: result}}
		}
		// The local route runs no runtime check, so the tree has no reader here.
		diags, _ := runChecks(configPath)
		diags = append(diags, runtimeNotChecked(err))
		return readinessPayload(diags)
	}))
}

// askDaemonDoctor asks the daemon for the readiness answer of the request.
// A config file the daemon would not read (outside its config directories, or
// `-` for standard input) is not sent: the daemon would refuse it, or answer
// for another file, so the local route answers that file itself (R-5).
func askDaemonDoctor(tokens []string, configPath string, ask daemonAsk) (diagnostic.DoctorResult, error) {
	if configPath == "" {
		return ask(showDoctorCommand)
	}
	resolved, err := command.CallerPath(command.RouteRemote, doctorPath, tokens, configPath)
	if err != nil {
		var why textbuf.Buffer
		why.Str("config names ").Str(configPath).
			Str(", which the daemon does not read: it reads a config file only from its own config directories, and never standard input")
		return diagnostic.DoctorResult{}, &daemonUnanswered{why: why.String(), fix: fixAskActiveConfig}
	}
	var line textbuf.Buffer
	line.Str(showDoctorCommand).Byte(' ').Str(configKeyword).Byte(' ').Str(resolved)
	return ask(line.String())
}

// askDaemonOverSSH is the production daemonAsk. It probes the daemon's SSH
// listener before it loads any credential, so "no daemon runs" and "this
// account cannot log in" get different fixes, then asks over SSH for the
// dispatcher's JSON (`| raw`) under daemonDoctorTimeout, whatever display
// format the operator set.
func askDaemonOverSSH(line string) (diagnostic.DoctorResult, error) {
	return askDaemonOverSSHWithTimeout(line, daemonDoctorTimeout)
}

// askDaemonOverSSHWithTimeout is askDaemonOverSSH with an explicit deadline so
// tests can prove timeout fallback without waiting for daemonDoctorTimeout.
func askDaemonOverSSHWithTimeout(line string, timeout time.Duration) (diagnostic.DoctorResult, error) {
	// The walk is sshclient.ReachDaemon, which `ze config validate` takes too;
	// the stored credential is read with no prompt.
	reached, err := sshclient.ReachDaemon("")
	if err != nil {
		return diagnostic.DoctorResult{}, daemonUnreached(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	output, err := sshclient.ExecCommandRawContext(ctx, reached.Credentials, line)
	if err != nil {
		var why textbuf.Buffer
		why.Str("the daemon at ").Str(reached.Address).Str(" did not answer ").Str(line)
		if errors.Is(err, context.DeadlineExceeded) {
			why.Str(" within ").Str(timeout.String())
		}
		why.Str(" (").Err(err).Str(")")
		return diagnostic.DoctorResult{}, &daemonUnanswered{why: why.String(), fix: fixAskAsAccount}
	}
	return decodeDaemonDoctor(output, reached.Address)
}

// daemonUnreached words the step at which the walk to the daemon stopped, and
// gives each step its own fix. An error that is not an *sshclient.Unreached
// keeps its text, with the login fix, as runtimeNotChecked treats a stub's.
func daemonUnreached(err error) *daemonUnanswered {
	unreached, ok := errors.AsType[*sshclient.Unreached](err)
	if !ok {
		return &daemonUnanswered{why: err.Error(), fix: fixAskAsAccount}
	}
	var why textbuf.Buffer
	switch unreached.Step {
	case sshclient.ReachStepAddress:
		why.Str("the address of the daemon's SSH listener could not be read (").Err(unreached.Cause).Str(")")
		return &daemonUnanswered{why: why.String(), fix: fixDaemonStatus}
	case sshclient.ReachStepListener:
		why.Str("no daemon listens at ").Str(unreached.Address).Str(" (").Err(unreached.Cause).Str(")")
		return &daemonUnanswered{why: why.String(), fix: fixStartDaemon}
	case sshclient.ReachStepCredentials:
		why.Str("a daemon listens at ").Str(unreached.Address).
			Str(", but this account has no credentials to log in to it (").Err(unreached.Cause).Str(")")
		return &daemonUnanswered{why: why.String(), fix: fixAskAsAccount}
	case sshclient.ReachStepUnspecified:
		panic("BUG: sshclient.ReachDaemon answered a failure that names no step")
	default:
		panic("BUG: unknown sshclient.ReachStep")
	}
}

// decodeDaemonDoctor reads the daemon's show doctor JSON. An answer that is
// not a doctor result of the schema this ze reads is no answer: drawing it
// would show an empty, not-ready report the daemon never gave.
func decodeDaemonDoctor(output, address string) (diagnostic.DoctorResult, error) {
	var result diagnostic.DoctorResult
	if err := json.Unmarshal([]byte(output), &result); err != nil {
		var why textbuf.Buffer
		why.Str("the daemon at ").Str(address).Str(" answered show doctor with something that is not a doctor result (").Err(err).Str(")")
		return diagnostic.DoctorResult{}, &daemonUnanswered{why: why.String(), fix: fixAskDaemon}
	}
	if result.SchemaVersion != diagnostic.SchemaVersion {
		var why textbuf.Buffer
		why.Str("the daemon at ").Str(address).Str(" answered a doctor result of schema version ").
			Str(strconv.Itoa(result.SchemaVersion)).Str(", and this ze reads version ").Str(strconv.Itoa(diagnostic.SchemaVersion))
		return diagnostic.DoctorResult{}, &daemonUnanswered{why: why.String(), fix: fixAskDaemon}
	}
	if result.Diagnostics == nil {
		result.Diagnostics = []diagnostic.Diagnostic{}
	}
	return result, nil
}

// runtimeNotChecked is the warning row the local route adds when no daemon
// answered: the runtime checks did not run, why, and the command that gets
// the daemon's answer. An error that is not a *daemonUnanswered (a stub's)
// still names its text, with the login fix.
func runtimeNotChecked(err error) diagnostic.Diagnostic {
	why, fix := err.Error(), fixAskAsAccount
	if unanswered, ok := errors.AsType[*daemonUnanswered](err); ok {
		why, fix = unanswered.why, unanswered.fix
	}
	var message textbuf.Buffer
	message.Str("runtime checks did not run: they need the running daemon, and none answered: ").Str(why).
		Str("; this answer holds only the checks ze doctor runs in its own process")
	return diagnostic.Diagnostic{
		Code:     codeDoctorRuntimeNotChecked,
		Severity: diagnostic.SeverityWarning,
		Message:  message.String(),
		Fix:      fix,
	}
}
