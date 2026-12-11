// Design: docs/architecture/doctor-and-health-checks.md -- one producer answers ze doctor and show doctor
// Overview: doctor.go -- the readiness checks and the local drawing
// Related: kernel_capabilities.go -- the kernel-capabilities answer
// Related: register.go -- the local-data registration of doctor
// Related: local_route.go -- the local route asks the running daemon first

package doctor

import (
	"errors"
	"os"
	"strings"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/kernelcap"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// doctorPath is the command the local route answers and the refusals name.
const doctorPath = "doctor"

// RuntimeChecks answers the checks that read a running daemon's live state:
// the runtime phase of the doctor registry and the doctor checks of the
// plugins the daemon runs. The daemon route passes the dispatcher's. The
// local route never calls Answer: it asks the daemon for its answer instead
// (answerLocalWith), because the caller's own process holds no live state to
// read. Answer reads nil as "no runtime check to add", which only a test
// passes, never as a failure to look.
//
// Answer hands it the tree its post-config phase judged (runChecks), nil when
// that phase did not run. The tree is the saved configuration doctor read,
// never the running one, so a runtime check uses it only to agree with a
// config-phase check that read the same file.
type RuntimeChecks func(judged *config.Tree) []diagnostic.Diagnostic

// readinessAnswer is the answer of the readiness checks. It marshals as the
// DoctorResult every surface already reads (`schema-version`, `ready`,
// `diagnostics`), which `ze doctor '|' json` prints; renderDoctor draws it as
// the text report when no pipe chain was typed.
type readinessAnswer struct {
	diagnostic.DoctorResult
}

// kernelAnswer is the answer of the kernel-capabilities mode, marshaled as
// kernelCapabilitiesAnswer.
type kernelAnswer struct {
	kernelCapabilitiesAnswer
}

// doctorRequest is what the caller asked: the words after doctor, read once.
type doctorRequest struct {
	kernel     bool
	help       bool
	configPath string
	subsystems []string
}

// answerLocal is the local-data handler of doctor: the readiness answer of
// the caller's own host, asked of the daemon over SSH when one answers
// (local_route.go), and answered here with the doctor-runtime-not-checked row
// when none does. A test that builds its daemon in process hands that daemon
// to the ask instead of the SSH listener (SetDaemonExecForTest).
func answerLocal(validated command.ValidatedArgs) command.LocalAnswer {
	if exec := daemonExecOverride.Load(); exec != nil {
		return answerLocalWith(validated, func(line string) (diagnostic.DoctorResult, error) {
			return askDaemonOverride(*exec, line)
		})
	}
	return answerLocalWith(validated, askDaemonOverSSH)
}

// readinessFunc answers the readiness checks of one request, once its words
// are read and its config path is resolved for the route. Answer and the
// local route differ only here: where the readiness checks run.
type readinessFunc func(request doctorRequest, configPath string) command.LocalAnswer

// Answer is the daemon's producer of the doctor answer: `show doctor` reaches
// it through internal/component/doctor/cmd with the runtime checks the
// dispatcher holds, and `ze doctor` draws its answer when the daemon answers
// the local route's ask (local_route.go). Both share answerDoctor and
// runChecks. It writes nothing: refusals and the help page ride in the
// Diagnostic, and a not-ready result is a payload with code 0, so the daemon
// route answers it as data, as `show doctor` always did. The local route
// answers it with code 1 (exitNotReady).
func Answer(validated command.ValidatedArgs, runtime RuntimeChecks) command.LocalAnswer {
	return answerDoctor(validated, func(_ doctorRequest, configPath string) command.LocalAnswer {
		diags, judged := runChecksWithDaemon(configPath, true)
		if runtime != nil {
			diags = append(diags, runtime(judged)...)
		}
		return readinessPayload(diags)
	})
}

// answerDoctor reads the request, answers the help page, a refusal and the
// kernel-capabilities mode itself, resolves the config path for the route,
// and hands the readiness request to readiness.
func answerDoctor(validated command.ValidatedArgs, readiness readinessFunc) command.LocalAnswer {
	route := validated.Route()
	tokens := validated.Tokens()
	request, err := readDoctorRequest(tokens)
	if err != nil {
		// An undeclared flag is refused by name with the line that does what
		// it asked (`doctor | json` for the retired `--json`), not with the
		// usage page: the page would not name the pipe.
		if flagRefusal, isFlag := errors.AsType[*opererr.Error](err); isFlag {
			return command.LocalRefusal(1, command.LocalErrorLine(flagRefusal))
		}
		return doctorRefusal(route, err.Error())
	}
	if request.help {
		return command.LocalAnswer{Diagnostic: doctorHelpText(route)}
	}

	// The kernel-capabilities mode asks about the kernel, not a configuration,
	// so a config path beside it is a contradiction rather than ignored input.
	if request.kernel {
		if request.configPath != "" {
			return doctorRefusal(route, kernelCapabilitiesKeyword+" takes no config file: "+request.configPath)
		}
		var rows []kernelcap.Row
		if len(request.subsystems) > 0 {
			var probeErr error
			rows, probeErr = kernelcap.ProbeSubsystems(request.subsystems)
			if probeErr != nil {
				return doctorRefusal(route, probeErr.Error())
			}
		} else {
			rows = kernelcap.ProbeAll()
		}
		return command.LocalAnswer{Payload: kernelAnswer{kernelCapabilitiesAnswer: newKernelCapabilitiesAnswer(rows)}}
	}
	if len(request.subsystems) > 0 {
		return doctorRefusal(route, subsystemKeyword+" requires "+kernelCapabilitiesKeyword)
	}

	configPath := request.configPath
	if configPath != "" {
		// On the daemon route the file must lie in a config directory of the
		// daemon's host, and `-` (stdin) is refused: no surface carries a
		// stdin stream to the dispatcher. The local route reads it unchanged.
		resolved, pathErr := command.CallerPath(route, doctorPath, tokens, configPath)
		if pathErr != nil {
			return command.LocalRefusal(1, command.LocalErrorLine(pathErr))
		}
		configPath = resolved
	}

	return readiness(request, configPath)
}

// readinessPayload is the readiness answer over diags, ready when none is an
// error.
func readinessPayload(diags []diagnostic.Diagnostic) command.LocalAnswer {
	return command.LocalAnswer{Payload: readinessAnswer{DoctorResult: diagnostic.NewDoctorResult(readyOf(diags), diags)}}
}

// exitNotReady answers a not-ready answer with exit code 1, the code `ze
// doctor` exits on when the box is not ready, so the local route exits alike
// whether renderDoctor draws the answer or a typed pipe chain renders it
// (`ze doctor '|' json`). Only the local route asks it: the daemon route
// answers a not-ready result as data with code 0 (Answer).
func exitNotReady(answer command.LocalAnswer) command.LocalAnswer {
	if answer.Code != 0 {
		return answer
	}
	// The help page and a refusal carry no readiness, so they keep their code.
	switch payload := answer.Payload.(type) {
	case readinessAnswer:
		if !payload.Ready {
			answer.Code = 1
		}
	case kernelAnswer:
		if !payload.Ready {
			answer.Code = 1
		}
	}
	return answer
}

// readyOf answers whether no diagnostic is an error.
func readyOf(diags []diagnostic.Diagnostic) bool {
	for i := range diags {
		if diags[i].Severity == diagnostic.SeverityError {
			return false
		}
	}
	return true
}

// readDoctorRequest reads the words after doctor. The config file is the value
// of the config keyword (ai/rules/cli.md: keyword before value), so no
// free-form token sits in a positional slot. doctor declares no flag, so a
// flag-shaped word is refused by name (command.RefuseUndeclaredFlags): the
// retired `--json` with the fix `doctor | json`. The daemon dispatcher refuses
// a flag before the handler runs.
func readDoctorRequest(args []string) (doctorRequest, error) {
	var request doctorRequest
	for index := 0; index < len(args); index++ {
		arg := args[index]
		switch arg {
		case kernelCapabilitiesKeyword:
			request.kernel = true
		case subsystemKeyword:
			if index+1 >= len(args) {
				return request, errors.New("subsystem needs a name: ze doctor kernel-capabilities subsystem <name>")
			}
			index++
			if strings.HasPrefix(args[index], "-") {
				return request, errors.New("subsystem needs a name, not the option " + args[index] + ": ze doctor kernel-capabilities subsystem <name>")
			}
			request.subsystems = append(request.subsystems, args[index])
		case configKeyword:
			if request.configPath != "" {
				return request, errors.New("config is named once; a second config keyword was given")
			}
			if index+1 >= len(args) {
				return request, errors.New("config needs a file: ze doctor config <file>")
			}
			index++
			// "-" alone is stdin (cliio); any other dash-leading token is an option, never a path.
			if strings.HasPrefix(args[index], "-") && args[index] != "-" {
				return request, errors.New("config needs a file, not the option " + args[index] + ": ze doctor config <file>")
			}
			request.configPath = args[index]
		case "help", "-h", "--help":
			request.help = true
			return request, nil
		default:
			if refusal := command.RefuseUndeclaredFlags(doctorPath, []string{arg}); refusal != nil {
				return request, refusal
			}
			return request, errors.New("unexpected argument: " + arg + "; a config file is named with ze doctor config <file>")
		}
	}
	return request, nil
}

// doctorRefusal answers one error line and the usage page, exit 1: the bytes
// `ze doctor` has always written to stderr for a refused argument.
func doctorRefusal(route command.Route, reason string) command.LocalAnswer {
	var msg textbuf.Buffer
	msg.Str("error: ").Str(reason).Byte('\n')
	return command.LocalRefusal(1, msg.String()+doctorHelpText(route))
}

// doctorHelpText renders the usage page, colored only for an operator's own
// terminal: a daemon caller reads it as text on another surface.
func doctorHelpText(route command.Route) string {
	page := doctorHelpPage()
	var out strings.Builder
	page.WriteTo(&out, helpColored(route))
	return out.String()
}

// helpColored answers whether the help page carries ANSI color: only on the
// local route, and only when stderr, where the local route prints it, is a
// terminal.
func helpColored(route command.Route) bool {
	if !route.CallerLocal() {
		return false
	}
	return slogutil.UseColor(os.Stderr)
}

// renderDoctor is the local drawing of the doctor answer when no pipe chain
// was typed: the text report, and exit 1 when the box is not ready. A typed
// chain (`ze doctor '|' json`) renders the payload instead (command
// plainLocalData), and exitNotReady gives that route the same exit code. Any
// other payload draws through the registered renderers.
func renderDoctor(path string, payload any) int {
	switch answer := payload.(type) {
	case readinessAnswer:
		return outputText(answer.DoctorResult)
	case kernelAnswer:
		return outputKernelCapabilities(answer.kernelCapabilitiesAnswer)
	}
	return command.RenderLocalAnswer(path, payload)
}
