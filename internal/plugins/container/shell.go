// Design: docs/architecture/container/runtime.md -- container shell commands, preconditions, and session lifecycle
// Related: shell_sessions.go -- session table, caps, list, close, drain, and doctor findings
// Related: shell_linux.go -- Linux libcontainer second-process launcher
// Related: shell_other.go -- non-Linux refusal stub

package container

import (
	"context"
	"errors"
	"os"
	"path"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/audit"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// Shell command paths, wire methods, and leaf names matching
// yang/ze-container-cmd.yang and spec-container-5-shell.md O-2.
const (
	cmdRequestShell     = "request container shell name"
	wireRequestShell    = "ze-container:request-shell"
	cmdShowSessionList  = "show container session list"
	wireShowSessionList = "ze-container:show-session-list"
	cmdDeleteSession    = "delete container session id"
	wireDeleteSession   = "ze-container:delete-session"

	leafCommand = "command"
	leafInput   = "input"
	leafTimeout = "timeout"
	leafID      = "id"

	shellDrainGrace                = 2 * time.Second
	shellDefaultProgram            = "/bin/sh"
	shellTermDefault               = "xterm-256color"
	shellEndReasonExited           = "exited"
	shellEndReasonSignaled         = "signaled"
	shellEndReasonOperatorClosed   = "operator-closed"
	shellEndReasonContainerStopped = "container-stopped"
	shellEndReasonDaemonStopping   = "daemon-stopping"
	shellEndReasonError            = "error"
	capSysPtrace                   = "CAP_SYS_PTRACE"
	wordAll                        = "all"
)

// shellContainerInfo is an optional interface implemented by libraryContainer
// so shell launch reads the live rootfs, pts mount presence, process defaults,
// and libcontainer handle without widening createdContainer for test fakes.
type shellContainerInfo interface {
	shellRootfs() string
	shellHasPTSMount() bool
	shellProcessDefaults(fallbackEnv []string, fallbackCwd string) (env []string, cwd string, uid, gid uint32)
	shellHandle() any
}

// shellLaunchSpec carries everything a platform launcher needs to start one
// shell or command process inside a running container.
type shellLaunchSpec struct {
	container       string
	initPid         int
	containerHandle any
	rootfs          string
	argv            []string
	env             []string
	cwd             string
	uid             uint32
	gid             uint32
	wantTTY         bool
	term            string
	cols            int
	rows            int
	grace           time.Duration
	onOutput        func(stream string, data []byte) error
}

// shellExitResult summarizes how a shell process ended.
type shellExitResult struct {
	exitStatus *int
	signal     string
	reason     string
}

// shellProcess controls one launched shell process inside a container.
type shellProcess interface {
	pid() int
	writeInput(data []byte) error
	closeInput() error
	resize(cols, rows int) error
	signal(sig string) error
	terminate(reason string, grace time.Duration) (survived bool)
	wait() shellExitResult
}

// shellLauncher abstracts starting a second process inside a running container
// so unit tests exercise preconditions, caps, relay, close, restart, and drain
// without root privileges.
type shellLauncher interface {
	start(ctx context.Context, spec shellLaunchSpec) (shellProcess, error)
}

// shellSessionBridge is the minimal subset of *sdk.InteractiveSession needed
// by handleShellOpen.
type shellSessionBridge interface {
	OnInput(fn func(data []byte, eof bool) error)
	OnResize(fn func(cols, rows int) error)
	OnSignal(fn func(signal string) error)
	OnClose(fn func(reason string) error)
	WriteOutput(stream string, data []byte) error
	SendExit(exit sdk.InteractiveExit) error
}

// shellOpenPlan holds validated precondition results ready to launch a shell.
type shellOpenPlan struct {
	container       string
	initPid         int
	containerHandle any
	rootfs          string
	argv            []string
	env             []string
	cwd             string
	uid             uint32
	gid             uint32
	limits          shellConfig
}

func shellCommandDecl() sdk.CommandDecl {
	return sdk.CommandDecl{
		Name:               cmdRequestShell,
		Interactive:        true,
		InteractiveOneShot: rpc.InteractiveOneShotBounded,
	}
}

func sessionListCommandDecl() sdk.CommandDecl {
	return sdk.CommandDecl{
		Name:    cmdShowSessionList,
		Shape:   shapeTable,
		Columns: []string{leafID, "container", "user", "surface", "remote-address", "started-at", "idle-seconds"},
	}
}

func deleteSessionCommandDecl() sdk.CommandDecl {
	return sdk.CommandDecl{
		Name:  cmdDeleteSession,
		Shape: shapeDocument,
	}
}

// forwardShell forwards the shell command's validated tokens to the plugin
// process. Live terminal surfaces route through SessionManager.Open; bounded
// one-shot dispatch routes through Dispatcher.dispatchInteractiveBounded once
// the dispatcher checks dynamic interactive registrations on builtin RPCs.
func forwardShell(ctx *plugindispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	return forwardArgs(ctx, cmdRequestShell, validated.Tokens())
}

// parseShellOpenArgs reads the container name, optional command leaf, and
// whether input was provided from the tokens forwarded in InteractiveRequest.Args.
func parseShellOpenArgs(args []string) (name, rawCommand string, hasInput bool, err error) {
	if len(args) == 0 {
		return "", "", false, opererr.New(
			cmdRequestShell+": container name is required",
			"a shell session must target one running container",
			"ze "+cmdRequestShell+" NAME",
		)
	}
	name = args[0]
	for i := 1; i < len(args); {
		key := args[i]
		if i+1 >= len(args) {
			return "", "", false, opererr.New(
				cmdRequestShell+": option "+key+" is missing its value",
				"every optional keyword on request container shell name takes a value",
				"ze "+cmdRequestShell+" "+name+" command PROGRAM",
			)
		}
		val := args[i+1]
		i += 2
		switch key {
		case leafCommand:
			rawCommand = val
		case leafInput:
			hasInput = true
		case leafTimeout:
			// Handled by the engine's bounded runner on one-shot surfaces.
		default:
			return "", "", false, opererr.New(
				cmdRequestShell+": unknown option "+key,
				"supported optional leaves are command, input, and timeout",
				"ze "+cmdRequestShell+" "+name+" command PROGRAM",
			)
		}
	}
	return name, rawCommand, hasInput, nil
}

// splitShellCommand splits raw into argv words using Ze's quoted-word grammar
// (command.ScanInvocation with stopAtPipe=false) so unquoted '|' is passed as
// a literal argument rather than parsed as a Ze pipe or shell operator (O-3).
func splitShellCommand(raw string) ([]string, error) {
	tokens, _, quoteOpen, err := command.ScanInvocation(raw)
	if err != nil {
		return nil, opererr.Wrap(
			err,
			cmdRequestShell+": cannot parse command value",
			"command uses Ze's quoted-word grammar and is executed directly without a host shell",
			"ze "+cmdRequestShell+" NAME command \"PROGRAM ARG\"",
		)
	}
	if quoteOpen {
		return nil, opererr.New(
			cmdRequestShell+": command has an unfinished double quote",
			"every opening double quote in command must be closed",
			"ze "+cmdRequestShell+" NAME command \"PROGRAM ARG\"",
		)
	}
	if len(tokens) == 0 {
		return nil, opererr.New(
			cmdRequestShell+": command is empty",
			"omit command to run /bin/sh or name an executable inside the container",
			"ze "+cmdRequestShell+" NAME command PROGRAM",
		)
	}
	return tokens, nil
}

// checkShellPreconditions verifies container state (AC-16), capability safety
// under A1 (O-7), command parsing (O-3), PTY mount availability (AC-17), and
// target executable presence inside rootfs (AC-15) before admitting a session.
func checkShellPreconditions(sup *supervisor, name, rawCommand string, wantTTY bool) (shellOpenPlan, error) {
	if sup.isStopping() {
		return shellOpenPlan{}, opererr.New(
			"container "+name+": cannot open a shell while the daemon is stopping",
			"daemon shutdown ends every shell session before stopping containers",
			exampleShowDoctor,
		)
	}

	sup.mu.Lock()
	inst, configured := sup.desired[name]
	state, hasState := sup.states[name]
	running, isRunning := sup.running[name]
	absent := sup.waiting[name]
	limits := effectiveShellConfig(sup.shell)
	configuredNames := make([]string, 0, len(sup.desired))
	for n := range sup.desired {
		configuredNames = append(configuredNames, n)
	}
	sup.mu.Unlock()

	if !configured {
		slices.Sort(configuredNames)
		return shellOpenPlan{}, unknownContainerError(name, configuredNames)
	}
	if !inst.enabled {
		return shellOpenPlan{}, refuseDisabledContainer(name)
	}
	if state == StateDisabled {
		return shellOpenPlan{}, refuseDisabledContainer(name)
	}
	if state == StateWaitingImage {
		ref := absent.Reference
		if ref == "" {
			if whole, err := wholeReference(inst.image); err == nil {
				ref = whole
			} else {
				ref = inst.image
			}
		}
		return shellOpenPlan{}, opererr.New(
			"container "+name+" is waiting for its image "+ref,
			"a shell can only enter a running container whose image is present",
			"ze create container image reference "+ref,
		)
	}
	if !isRunning {
		stateWord := "stopped"
		if hasState {
			stateWord = state.String()
		}
		return shellOpenPlan{}, opererr.New(
			"container "+name+" is not running (state: "+stateWord+")",
			"a shell can only enter a running container",
			restartCommand(name),
		)
	}

	if capName := traceCapableGrant(&inst); capName != "" {
		return shellOpenPlan{}, refuseTraceCapableContainer(name, capName)
	}

	var argv []string
	if rawCommand == "" {
		argv = []string{shellDefaultProgram}
	} else {
		parsed, err := splitShellCommand(rawCommand)
		if err != nil {
			return shellOpenPlan{}, err
		}
		argv = parsed
	}

	if wantTTY {
		if !running.hasPTSMount {
			return shellOpenPlan{}, opererr.New(
				"container "+name+" has no /dev/pts mount configured",
				"interactive terminals require a devpts instance inside the container; the non-terminal form with command still works",
				"ze "+cmdRequestShell+" "+name+" command PROGRAM",
			)
		}
		var initPid int
		if running.created != nil {
			initPid = running.created.initProcessID()
		}
		if err := verifyContainerPTS(name, running.rootfs, initPid); err != nil {
			return shellOpenPlan{}, err
		}
	}

	if running.rootfs != "" {
		if err := verifyProgramInRoot(name, running.rootfs, argv[0], running.shellEnv); err != nil {
			return shellOpenPlan{}, err
		}
	}

	var handle any
	if info, ok := running.created.(shellContainerInfo); ok {
		handle = info.shellHandle()
	}
	env := running.shellEnv
	if len(env) == 0 {
		env = []string{defaultPathForShell}
	}
	cwd := running.shellCwd
	if cwd == "" {
		cwd = "/"
	}
	return shellOpenPlan{
		container:       name,
		initPid:         running.created.initProcessID(),
		containerHandle: handle,
		rootfs:          running.rootfs,
		argv:            argv,
		env:             env,
		cwd:             cwd,
		uid:             running.shellUID,
		gid:             running.shellGID,
		limits:          limits,
	}, nil
}

func refuseDisabledContainer(name string) *opererr.Error {
	return opererr.New(
		"container "+name+" is disabled in the configuration",
		"a shell can only enter a running container",
		"set container instance "+name+" enabled true",
	)
}

func isOneShotShellSurface(surface string) bool {
	switch surface {
	case audit.Web, audit.REST, audit.MCP:
		return true
	default:
		return false
	}
}

const defaultPathForShell = "PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin"

// traceCapableGrant reports whether inst's effective capability set includes
// CAP_SYS_PTRACE or an "all" capability grant (spec-container-5-shell O-7,
// under entry design A1).
func traceCapableGrant(inst *instanceConfig) string {
	for _, raw := range inst.capabilities {
		if strings.EqualFold(raw, wordCapAll) {
			return wordAll
		}
		if strings.EqualFold(raw, "CAP_ALL") {
			return wordAll
		}
		if strings.EqualFold(raw, capSysPtrace) {
			return capSysPtrace
		}
	}
	if slices.Contains(effectiveCapabilities(inst), capSysPtrace) {
		return capSysPtrace
	}
	return ""
}

func refuseTraceCapableContainer(name, capName string) *opererr.Error {
	return opererr.New(
		"container "+name+" grants "+capName+", so Ze refuses to open a shell inside it",
		"under entry design A1, a trace-capable container could attach to and take over the entering process before it drops privileges",
		"delete container instance "+name+" capability "+strings.ToLower(strings.TrimPrefix(capName, "CAP_")),
	)
}

// verifyPTSDirInRoot confirms /dev/pts exists as a directory inside rootfs
// without following symlinks outside rootfs (AC-17).
func verifyPTSDirInRoot(name, rootfs string) error {
	root, err := os.OpenRoot(rootfs)
	if err != nil {
		return opererr.Wrap(
			err,
			"container "+name+": cannot open container root to verify /dev/pts mount",
			"interactive terminals require a devpts mount at /dev/pts; the non-terminal form with command still works",
			"ze "+cmdRequestShell+" "+name+" command PROGRAM",
		)
	}
	defer func() {
		//nolint:errcheck // closing read-only root handle
		_ = root.Close()
	}()
	info, err := root.Stat("dev/pts")
	if err != nil {
		return opererr.New(
			"container "+name+" is missing its /dev/pts mount directory",
			"interactive terminals require a devpts instance at /dev/pts; the non-terminal form with command still works",
			"ze "+cmdRequestShell+" "+name+" command PROGRAM",
		)
	}
	if !info.IsDir() {
		return opererr.New(
			"container "+name+" /dev/pts is not a directory",
			"interactive terminals require a devpts instance at /dev/pts; the non-terminal form with command still works",
			"ze "+cmdRequestShell+" "+name+" command PROGRAM",
		)
	}
	return nil
}

// verifyProgramInRoot checks that program resolves to a regular executable file
// inside rootfs using os.OpenRoot so symlinks cannot escape rootfs (AC-15).
func verifyProgramInRoot(name, rootfs, program string, env []string) error {
	root, err := os.OpenRoot(rootfs)
	if err != nil {
		return opererr.Wrap(
			err,
			"container "+name+": cannot open container root to look up "+program,
			"Ze verifies the requested program exists inside the container before opening a session",
			"ze "+cmdRequestShell+" "+name+" command PROGRAM",
		)
	}
	defer func() {
		//nolint:errcheck // closing read-only root handle
		_ = root.Close()
	}()

	if strings.ContainsRune(program, '/') {
		rel := strings.TrimPrefix(path.Clean(program), "/")
		if rel != "" && isExecutableInRoot(root, rel) {
			return nil
		}
		return refuseMissingProgram(name, program)
	}

	pathEnv := pathValueFromEnv(env)
	for dir := range strings.SplitSeq(pathEnv, ":") {
		if dir == "" {
			continue
		}
		candidate := strings.TrimPrefix(path.Join(dir, program), "/")
		if candidate != "" && isExecutableInRoot(root, candidate) {
			return nil
		}
	}
	return refuseMissingProgram(name, program)
}

func isExecutableInRoot(root *os.Root, relPath string) bool {
	info, err := root.Stat(relPath)
	// refuse-by-default: guards verifyProgramInRoot -- missing, unreadable, or rootfs-escaping path is refused as absent program
	if err != nil {
		return false
	}
	if !info.Mode().IsRegular() {
		return false
	}
	return info.Mode().Perm()&0o111 != 0
}

func pathValueFromEnv(env []string) string {
	for _, entry := range env {
		if val, ok := strings.CutPrefix(entry, "PATH="); ok {
			return val
		}
	}
	return strings.TrimPrefix(defaultPathForShell, "PATH=")
}

func refuseMissingProgram(name, program string) *opererr.Error {
	return opererr.New(
		"container "+name+": program "+program+" was not found or is not executable in the image",
		"Ze checks the target program before creating a session; omit command only when /bin/sh exists in the image",
		"ze "+cmdRequestShell+" "+name+" command PROGRAM",
	)
}

type shellSessionWaiter struct {
	sup       *supervisor
	session   shellSessionBridge
	proc      shellProcess
	sessionID uint32
	container string
	ended     chan struct{}
	reasonMu  *sync.Mutex
	endReason *string
	survived  *bool
}

// run waits for the session process to exit, records surviving processes,
// removes the session from the table, closes ended, and reports exit to SDK.
func (w shellSessionWaiter) run() {
	defer close(w.ended)
	exit := w.proc.wait()
	w.reasonMu.Lock()
	forcedReason := *w.endReason
	didSurvive := *w.survived
	w.reasonMu.Unlock()

	finalReason := exit.reason
	if forcedReason != "" {
		finalReason = forcedReason
	}
	if finalReason == "" {
		finalReason = shellEndReasonExited
	}
	if didSurvive {
		w.sup.sessions.recordSurvived(w.container, w.proc.pid(), finalReason)
	}
	w.sup.sessions.remove(w.sessionID, finalReason)

	sendErr := w.session.SendExit(sdk.InteractiveExit{
		ExitStatus: exit.exitStatus,
		Signal:     exit.signal,
		Reason:     finalReason,
	})
	if sendErr != nil && !errors.Is(sendErr, sdk.ErrInteractiveSessionClosed) {
		w.sup.log.Debug("container: shell exit notification failed",
			"name", w.container, "session-id", w.sessionID, "error", sendErr)
	}
}

// handleShellOpen validates preconditions, admits a session slot, starts the
// container process, binds I/O/resize/signal/close callbacks, and starts the
// single session-lifetime waiter goroutine.
func handleShellOpen(
	ctx context.Context,
	sup *supervisor,
	launcher shellLauncher,
	session shellSessionBridge,
	req sdk.InteractiveRequest,
) (sdk.InteractiveLimits, error) {
	name, rawCommand, hasInput, err := parseShellOpenArgs(req.Args)
	if err != nil {
		return sdk.InteractiveLimits{}, err
	}
	wantTTY := req.Terminal != nil
	if !wantTTY && rawCommand == "" && !hasInput && isOneShotShellSurface(req.Surface) {
		return sdk.InteractiveLimits{}, opererr.New(
			cmdRequestShell+": interactive terminal is not available on "+req.Surface,
			"one-shot surfaces (web, REST, MCP) cannot carry a live terminal; live terminals are available on SSH, ze cli, or gRPC Session",
			"ze "+cmdRequestShell+" "+name+" command PROGRAM",
		)
	}
	plan, err := checkShellPreconditions(sup, name, rawCommand, wantTTY)
	if err != nil {
		return sdk.InteractiveLimits{}, err
	}
	sessionID, err := sup.sessions.admit(plan.container, req.Caller, req.Surface, req.RemoteAddress, plan.limits.sessionLimit)
	if err != nil {
		return sdk.InteractiveLimits{}, err
	}

	var term string
	var cols, rows int
	if req.Terminal != nil {
		term = req.Terminal.Term
		if term == "" {
			term = shellTermDefault
		}
		cols = req.Terminal.Cols
		rows = req.Terminal.Rows
	}

	spec := shellLaunchSpec{
		container:       plan.container,
		initPid:         plan.initPid,
		containerHandle: plan.containerHandle,
		rootfs:          plan.rootfs,
		argv:            plan.argv,
		env:             plan.env,
		cwd:             plan.cwd,
		uid:             plan.uid,
		gid:             plan.gid,
		wantTTY:         wantTTY,
		term:            term,
		cols:            cols,
		rows:            rows,
		grace:           shellDrainGrace,
		onOutput: func(stream string, data []byte) error {
			sup.sessions.touch(sessionID)
			addShellBytesOut(plan.container, len(data))
			return session.WriteOutput(stream, data)
		},
	}

	proc, err := launcher.start(ctx, spec)
	if err != nil {
		sup.sessions.remove(sessionID, shellEndReasonError)
		if strings.Contains(err.Error(), codeTerminalRefused) {
			sup.sessions.recordTerminalRefused(plan.container, err.Error())
		}
		return sdk.InteractiveLimits{}, err
	}

	ended := make(chan struct{})
	var (
		closeOnce sync.Once
		reasonMu  sync.Mutex
		endReason string
		survived  bool
	)
	closeFn := func(reason string) {
		closeOnce.Do(func() {
			reasonMu.Lock()
			endReason = reason
			reasonMu.Unlock()
			if proc.terminate(reason, shellDrainGrace) {
				reasonMu.Lock()
				survived = true
				reasonMu.Unlock()
			}
		})
	}
	sup.sessions.attach(sessionID, proc.pid(), closeFn, ended)

	session.OnInput(func(data []byte, eof bool) error {
		sup.sessions.touch(sessionID)
		if len(data) > 0 {
			addShellBytesIn(plan.container, len(data))
			if writeErr := proc.writeInput(data); writeErr != nil {
				return writeErr
			}
		}
		if eof {
			return proc.closeInput()
		}
		return nil
	})
	session.OnResize(func(c, r int) error {
		return proc.resize(c, r)
	})
	session.OnSignal(func(sig string) error {
		return proc.signal(sig)
	})
	session.OnClose(func(reason string) error {
		closeFn(reason)
		return nil
	})

	waiter := shellSessionWaiter{
		sup:       sup,
		session:   session,
		proc:      proc,
		sessionID: sessionID,
		container: plan.container,
		ended:     ended,
		reasonMu:  &reasonMu,
		endReason: &endReason,
		survived:  &survived,
	}
	go waiter.run()

	return sdk.InteractiveLimits{
		IdleTimeout:     plan.limits.idleTimeout,
		AbsoluteTimeout: plan.limits.absoluteTimeout,
	}, nil
}
