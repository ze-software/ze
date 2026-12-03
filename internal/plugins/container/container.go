// Design: docs/architecture/container/runtime.md -- the engine entry, the logger and the command surface
// Related: register.go -- the registration that names this entry and the command proxy
// Related: supervise.go -- the supervisor the entry builds and the callbacks reach
// Related: config.go -- the one rule set the config transaction runs
//
// Package container runs OCI containers inside ze: it describes each
// container the config holds, starts it through the vendored runtime library,
// supervises it and removes it. The image store, the container networks and
// the shell are sibling packages of this plugin and reach it through the
// seams of storeseam.go and participant.go.
package container

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"strconv"
	"sync"
	"sync/atomic"

	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// pluginName is the plugin's name in the registry, its log subsystem and its
// config root's owner.
const pluginName = "container"

// The restart command: its path in the command tree, the wire method the
// YANG node binds (yang/ze-container-cmd.yang), and the keyword that types
// its selector. The three strings are the contract between the schema, the
// proxy registration and handleCommand.
const (
	cmdRequestRestart  = "request container restart"
	wireRequestRestart = "ze-container:request-restart"
	selectorKeyword    = "name"
)

// containerPlaceholder is the invocation-form token of a container name in a
// command's declared arguments, and keyState is the JSON key of a state in
// an answer.
const (
	containerPlaceholder = "<container>"
	keyState             = "state"
	// keyName is the key and the column of a container's or a volume's name
	// in an answer. It is not selectorKeyword, the word of a command line,
	// though both read "name".
	keyName = "name"
	// textUnspecified is what the zero of a state or a stream prints as.
	textUnspecified = "unspecified"
)

// drainBudgetSeconds is the longest the stop drain may take, declared at
// Stage 1 before any config arrives. It is spent in order: up to 2 seconds to
// end shell sessions, up to 30 seconds for the containers to obey their stop
// signals, which is why stop-timeout is at most 30, and 5 seconds for the
// control group kill and the cleanup.
const drainBudgetSeconds = 37

// loggerPtr holds the plugin's logger. It is an atomic pointer because tests
// run several in-process plugin instances at once.
var loggerPtr atomic.Pointer[slog.Logger]

// logger answers the plugin's logger, which discards every line until the
// engine or the command line set one.
func logger() *slog.Logger {
	if configured := loggerPtr.Load(); configured != nil {
		return configured
	}
	return slogutil.DiscardLogger()
}

// setLogger installs the plugin's logger. A nil logger changes nothing.
func setLogger(configured *slog.Logger) {
	if configured != nil {
		loggerPtr.Store(configured)
	}
}

// buildRuntimeLibrary constructs the platform runtime library for
// runContainerEngine. Tests override this seam to observe sweep and lifecycle
// ordering without touching host control groups or mounts.
var buildRuntimeLibrary = newRuntimeLibrary

// runContainerEngine is the plugin's entry point, internal and forked alike.
// Every side effect of the plugin starts after Stage 1 succeeds (during first
// Stage 2 OnConfigure): a declaration query never calls it, and a Stage 1
// abort sweeps no host containers, hands no engine client, and kills nothing.
func runContainerEngine(conn net.Conn) int {
	log := logger()
	p := sdk.NewWithConn(pluginName, conn)
	defer func() {
		// refuse-by-default: guards supervisor.close -- teardown close of plugin connection on exit
		if err := p.Close(); err != nil {
			log.Debug("container: closing the plugin connection failed", "error", err)
		}
	}()

	ctx, cancel := sdk.SignalContext()
	defer cancel()

	var (
		initMu      sync.Mutex
		initialized atomic.Bool
		sup         *supervisor
		installer   *configInstaller
		engine      *startedEngine
	)
	currentSupervisor := func() *supervisor {
		initMu.Lock()
		defer initMu.Unlock()
		return sup
	}
	ensureInitialized := func() (*supervisor, *configInstaller, *startedEngine) {
		initMu.Lock()
		defer initMu.Unlock()
		if sup != nil {
			return sup, installer, engine
		}
		// The runtime library is nil off Linux, where the supervisor refuses
		// every start with the reason.
		s := newSupervisor(log, buildRuntimeLibrary(log), engineStoreFactory(), participants)
		s.tunables = newSysctlClaim(p)
		s.siblings = &registeredSiblings

		// The siblings hold the engine client before the sweep makes their ended
		// calls. It refuses every request until the engine started the plugin.
		eng := &startedEngine{engine: p}
		registeredSiblings.handEngine(eng)

		// What a previous run left, a killed daemon's containers among them, is
		// removed on first Stage 2 configure (before any container starts in
		// OnStarted): containers are started again, never adopted.
		s.sweep()

		inst := newConfigInstaller(ctx, s, registeredSiblings.configs)
		sup = s
		installer = inst
		engine = eng
		initialized.Store(true)
		return sup, installer, engine
	}

	// Teardown runs only when this run initialized a supervisor. Once the
	// engine connection closed, whatever still runs is killed before close
	// ends the workers. After a drain nothing runs; when the daemon's stop
	// skipped the drain, this is the stop.
	defer func() {
		if !initialized.Load() {
			return
		}
		s := currentSupervisor()
		if s == nil {
			return
		}
		s.killRunning()
		s.close()
	}()

	// One parser serves the boot configure, the reload's verify and the
	// static verifier of the registration, so the three give one verdict.
	// The install applies the siblings' part, then installs the desired set
	// and wakes each container's worker; it never waits for a start.
	tx := sdk.NewConfigTx(containerConfig{}, parseContainerSections, func(cfg containerConfig) error {
		_, inst, _ := ensureInitialized()
		return inst.install(cfg)
	})
	tx.Register(p)
	p.OnConfigure(func(sections []sdk.ConfigSection) error {
		ensureInitialized()
		return tx.Configure(sections)
	})

	// A worker's tunable claim and a sibling's apply are calls to the engine,
	// which the engine answers only once the startup handshake ended, so the
	// siblings' part of the boot configure is applied, and its containers
	// start, from here.
	p.OnStarted(func(context.Context) error {
		_, inst, eng := ensureInitialized()
		eng.open()
		return inst.begin()
	})

	// A whole-daemon stop closes the connection with no notice, so the drain
	// is the one call that waits for the containers to stop.
	p.OnDrain(func(drainCtx context.Context, input rpc.DrainInput) error {
		s := currentSupervisor()
		if s == nil {
			return nil
		}
		return s.drain(drainCtx, input)
	})

	p.OnExecuteCommand(func(_ string, command string, args []string, _ string, _ []sdk.PipeOperation) (string, any, error) {
		s := currentSupervisor()
		if s == nil {
			return rpc.StatusError, nil, opererr.New(
				"the container plugin has not finished starting yet",
				"the container supervisor initializes during Stage 2 configuration and cannot answer commands before then",
				exampleShowDoctor,
			)
		}
		return handleCommand(ctx, s, command, args)
	})

	// The supervisor's records live in this process, internal and forked
	// alike, so show doctor asks it for the runtime checks declared below.
	p.OnDoctorCheck(func(name string) ([]rpc.DoctorCheckDiagnostic, error) {
		s := currentSupervisor()
		if s != nil {
			return s.answerDoctorCheck(name)
		}
		if _, ok := registeredSiblings.doctorCheck(name); ok {
			return nil, nil
		}
		if isRuntimeOrStoreCheck(name) {
			return nil, nil
		}
		return nil, errors.New("container: the plugin declares no doctor check named " + strconv.Quote(name) +
			", so it cannot answer it; this is a Ze defect")
	})

	if err := p.Run(ctx, engineRegistration()); err != nil {
		// The engine reports a plugin that is not running under this code,
		// so the line and the doctor row name the same problem.
		log.Error("container: plugin failed", "error", err, "code", diagnostic.CodeDoctorPluginStopped)
		return 1
	}
	return 0
}

// engineRegistration is the Stage 1 declaration the engine entry sends: the
// config root, the commands, the drain budget, the failure policy and the
// runtime doctor checks. It is a pure value.
func engineRegistration() *sdk.Registration {
	return &sdk.Registration{
		WantsConfig:   []string{configRoot},
		Commands:      commandDecls(),
		Sends:         containerSends(),
		DrainBudget:   drainBudgetSeconds,
		FailurePolicy: rpc.FailureRestart,
		DoctorChecks:  runtimeDoctorCheckDecls(),
	}
}

// commandDecls are the commands this plugin answers (SDK Stage 1): the
// restart, the container listing (list_cmd.go), then the image commands
// (image_cmd.go), then each sibling's (sibling.go). The registration and the engine entry declare the same list
// from this function. The registration calls it from this package's init,
// before any sibling registered, so the registry's copy holds no sibling
// command: a sibling command reaches the daemon at Stage 1 only.
func commandDecls() []sdk.CommandDecl {
	decls := append([]sdk.CommandDecl{
		{
			Name:      cmdRequestRestart,
			ShortHelp: "Stop the named container, then start it again.",
			// The selector is mandatory, and both catalogs publish these
			// tokens as the invocation form.
			Args: []string{selectorKeyword, containerPlaceholder},
		},
		listCommandDecl(),
	}, imageCommandDecls()...)
	return append(decls, registeredSiblings.commandDecls()...)
}

// handleCommand answers one command from the engine side. The container
// listing is answered from the supervisor's records; an image command is
// looked up in its table, then a sibling's command in the siblings'; the
// restart is the one command left.
func handleCommand(ctx context.Context, sup *supervisor, command string, args []string) (string, any, error) {
	if command == cmdShowList {
		return answerContainerList(sup)
	}
	if handler, ok := imageCommandHandlers[command]; ok {
		return runImageCommand(ctx, sup, command, handler, args)
	}
	if handler, ok := sup.siblings.commandHandler(command); ok {
		answer, err := handler(ctx, args)
		if err != nil {
			return rpc.StatusError, nil, err
		}
		return rpc.StatusDone, answer, nil
	}
	if command != cmdRequestRestart {
		// The declared list and this handler drifted apart: a Ze defect the
		// caller reads as a refusal, never as an answer.
		var tb textbuf.Buffer
		return rpc.StatusError, nil, errors.New(tb.Str("container: unknown command ").Quoted(command).String())
	}
	name := selectorValue(args)
	if name == "" {
		return rpc.StatusError, nil, opererr.New(
			"request container restart needs the name of a container",
			"the command restarts one container, and none was named",
			"ze request container restart name NAME",
		)
	}
	state, err := sup.restart(ctx, name)
	if err != nil {
		return rpc.StatusError, nil, err
	}
	return rpc.StatusDone, map[string]any{keyName: name, keyState: state.String()}, nil
}

// selectorValue answers the value after the name keyword, or the one bare
// word a programmatic sender passes after it stripped the keyword. It answers
// empty for a keyword with nothing after it: that is an incomplete command,
// never a container called "name".
func selectorValue(args []string) string {
	return singleValue(args, selectorKeyword)
}
