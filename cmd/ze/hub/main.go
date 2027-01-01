// Design: docs/architecture/hub-architecture.md -- hub CLI entry point
// Design: docs/architecture/resolve.md -- startup DNS Prepare before plugins start
// Detail: service_mcp.go -- MCP server factory (//go:build ze_mcp)
// Detail: api.go -- REST/gRPC API server startup
// Detail: infra_setup.go -- infrastructure server setup hook
// Related: main_reload.go -- SIGHUP config reload
// Related: main_servers.go -- web, LG, SSH server startup
// Related: main_system.go -- host tuning, resolvers, telemetry
// Related: source_access.go -- service source access startup plans and policy wiring
//
// Package hub provides the ze hub subcommand.
package hub

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"runtime"
	"slices"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/ze-software/ze/internal/component/api"
	"github.com/ze-software/ze/internal/component/authz"
	zecli "github.com/ze-software/ze/internal/component/cli/client"
	showCmd "github.com/ze-software/ze/internal/component/cmd/show"
	"github.com/ze-software/ze/internal/component/command"
	commandregistry "github.com/ze-software/ze/internal/component/command/registry"
	zeconfig "github.com/ze-software/ze/internal/component/config"
	zeconfigcmd "github.com/ze-software/ze/internal/component/config/cli"
	"github.com/ze-software/ze/internal/component/config/confirm"
	"github.com/ze-software/ze/internal/component/config/infra"
	"github.com/ze-software/ze/internal/component/config/storage"
	storagecli "github.com/ze-software/ze/internal/component/config/storage/cli"
	"github.com/ze-software/ze/internal/component/config/system"
	"github.com/ze-software/ze/internal/component/config/transaction"
	"github.com/ze-software/ze/internal/component/doctor"
	"github.com/ze-software/ze/internal/component/engine"
	"github.com/ze-software/ze/internal/component/firewall"
	"github.com/ze-software/ze/internal/component/kernelcap"
	kmodloader "github.com/ze-software/ze/internal/component/kernelcap/loader"
	"github.com/ze-software/ze/internal/component/managed"
	managedhub "github.com/ze-software/ze/internal/component/managed/hub"
	zepki "github.com/ze-software/ze/internal/component/pki"
	zePlugin "github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	pluginipc "github.com/ze-software/ze/internal/component/plugin/ipc"
	pluginmgr "github.com/ze-software/ze/internal/component/plugin/manager"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/component/plugin/runningconfig"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/component/plugin/stage1"
	resolvecmd "github.com/ze-software/ze/internal/component/resolve/cmd"
	"github.com/ze-software/ze/internal/core/audit"
	"github.com/ze-software/ze/internal/core/crashlog"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/drift"
	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/flightrec"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/privilege"
	"github.com/ze-software/ze/internal/core/reboot"
	"github.com/ze-software/ze/internal/core/report"
	internalresolve "github.com/ze-software/ze/internal/core/resolve"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/sourceaccess"
	"github.com/ze-software/ze/internal/core/statestore"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/core/vrffollow"
	"github.com/ze-software/ze/internal/core/vrfnet"
	"github.com/ze-software/ze/internal/core/watchdog"
	"github.com/ze-software/ze/pkg/fleet"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

var (
	errEmptyUsernameInZefs = errors.New("empty username in zefs")
	errEmptyPasswordInZefs = errors.New("empty password hash in zefs")
	errAdminDisabledInZefs = errors.New("local admin login disabled in zefs")
)

// Env var registrations are centralized in internal/component/config/environment.go.
// No duplicate registrations here -- import that package to trigger init.

// rebootRequested is set by the SSH/RPC reboot handler (requestRebootStop,
// drain.go), on a daemon with or without BGP, before the stop is signaled.
// After the graceful shutdown sequence completes, runYANGConfig checks this
// flag and reboots the host through rebootHost if set.
var (
	rebootRequested atomic.Bool
	skipRootCheck   bool
)

// rebootHost reboots the operating system once teardown has completed. It is
// a variable only so a test can drive a whole `request reboot` through
// runYANGConfig without rebooting the machine it runs on; nothing else replaces it.
var rebootHost = reboot.Reboot

// processUID answers the user this process runs as. It is a variable so a test that
// is not root can take the start through the privilege check; nothing else replaces it.
var processUID = os.Getuid

// defaultWebListen is the address the web server binds when none is configured.
// It is NOT loopback, so it must be resolved before the management-listener
// guard runs -- see resolveWebListeners.
const defaultWebListen = "0.0.0.0:3443"

// resolveWebListeners returns the addresses the web server will actually bind.
// An enabled web server with no configured address falls back to
// defaultWebListen; the web service builder applies the same fallback, so the
// two must not diverge (both call this).
//
// This exists so the fallback happens BEFORE filterMgmtListener rather than
// inside the builder afterwards. Web is the only management surface that binds
// a default when its address list is empty (MCP, LG and REST all skip), so it
// was the only one whose guard declaration could be an empty slice while the
// process went on to bind 0.0.0.0 -- an unauthenticated listener the guard
// iterated zero times and therefore never refused.
func resolveWebListeners(webEnabled bool, addrs []string) []string {
	if !webEnabled || len(addrs) > 0 {
		return addrs
	}
	return []string{defaultWebListen}
}

// RunWebOnly starts only the web server (no BGP engine).
// Used when ze start --web is called without a config.
// listenAddr overrides the default "0.0.0.0:3443" when non-empty.
func RunWebOnly(store storage.Storage, listenAddr string, insecureWeb bool) int {
	if webBuildStandalone == nil {
		return webNotCompiledIn()
	}
	return webBuildStandalone(store, listenAddr, insecureWeb)
}

// exitForced ends the process at once with exit 1, for an operator who will
// not wait for the stop to finish.
//
// os.Stderr is the crashlog relay's pipe, and os.Exit kills the relay before
// it copies what is queued, so the line written there never reached the
// operator. crashlog.Flush drains the relay and puts the real stderr back
// first, so the line goes straight to it.
func exitForced() {
	crashlog.Flush()
	_, _ = os.Stderr.WriteString("forced exit\n") //nolint:errcheck // the process exits next; a failed stderr write has no reader
	os.Exit(1)
}

// stopForceExit is what the stop's signal watcher calls to force exit 1. It is
// exitForced; a test replaces it to observe a forced exit without ending the
// test binary. runYANGConfig reads it once, when the stop starts.
var stopForceExit = exitForced

// writeReadyFile creates the file ze.ready.file names, the test runner's signal
// that the daemon has started and handles its signals. The runner waits for it
// before it publishes daemon.pid, so a driver never signals a process that has
// not yet installed its handler, which would kill it by the default action.
// Every daemon entry point (the hub and the standalone web server) calls it
// once its signal handling is in place. An unset key writes nothing.
func writeReadyFile() {
	readyFile := env.Get("ze.ready.file")
	if readyFile == "" {
		return
	}
	if f, createErr := os.Create(readyFile); createErr == nil { //nolint:gosec // test infrastructure path from env
		f.Close() //nolint:errcheck,gosec // best-effort readiness signal
	}
}

// Run executes the hub with the given config file path and optional CLI plugins.
// store is the daemon's lifetime-owned live store, or nil for stdin discovery.
// chaosSeed > 0 enables chaos self-test mode; chaosRate < 0 means "use default".
// Returns the exit code: 0 for a clean stop, 1 for a refused startup or a stop
// a plugin's failure caused. A forced stop never returns: exitForced ends the
// process with exit 1.
func Run(store storage.Storage, configPath string, plugins []string, chaosSeed int64, chaosRate float64, webEnabled bool, webListenAddr string, insecureWeb bool, mcpAddr, mcpToken string, cliAttach ...bool) int {
	return run(store, configPath, plugins, chaosSeed, chaosRate, webEnabled, webListenAddr, insecureWeb, mcpAddr, mcpToken, len(cliAttach) > 0 && cliAttach[0], nil)
}

// RunWithManagedClient executes the hub as a managed start: the daemon owns a
// hub client, which it builds with buildClient and starts once the runtime
// commit hook is available, and again at each `request fleet enable`.
// buildClient MUST NOT be nil.
func RunWithManagedClient(store storage.Storage, configPath string, plugins []string, chaosSeed int64, chaosRate float64, buildClient ManagedClientBuilder) int {
	if buildClient == nil {
		panic("BUG: hub.RunWithManagedClient called with no client builder")
	}
	return run(store, configPath, plugins, chaosSeed, chaosRate, false, "", false, "", "", false, buildClient)
}

// run is Run and RunWithManagedClient. A nil buildClient is an unmanaged
// start, which owns no hub client.
func run(store storage.Storage, configPath string, plugins []string, chaosSeed int64, chaosRate float64, webEnabled bool, webListenAddr string, insecureWeb bool, mcpAddr, mcpToken string, cliAttach bool, buildClient ManagedClientBuilder) int {
	// A plugin that could not set itself up recorded that from its own init(),
	// before main(). Read it here, ahead of every irreversible act in this
	// function, so a daemon the operator cannot rely on says why and stops
	// rather than running short of the feature.
	//
	// This is the only reader of the setup registry in the startup path, and
	// run is reached by the daemon alone, so no CLI verb can be refused by it.
	if err := hardSetupFailure(); err != nil {
		fmt.Fprintln(os.Stderr, "error: plugin setup: "+err.Error())
		logStartupFailure("plugin setup", err)
		return 1
	}

	var data []byte
	var stdinOpen bool
	var stdinRead bool
	if store == nil {
		if configPath != "-" {
			fmt.Fprintln(os.Stderr, "error: config storage unavailable (run ze init first)")
			return 1
		}
		var readErr error
		data, stdinOpen, readErr = readStdinConfig()
		if readErr != nil {
			crashlog.Init()
			refusal := readConfigOperatorError(configPath, readErr)
			fmt.Fprintln(os.Stderr, "error:", refusal.Error())
			logStartupFailure("read config", refusal)
			return 1
		}
		stdinRead = true
		if os.Getuid() == 0 {
			if cfg := earlyDropConfigFromBytes(data, configPath); cfg.User != "" {
				if dropErr := privilege.Drop(cfg); dropErr != nil {
					crashlog.Init()
					refusal := privilegeDropOperatorError(dropErr)
					fmt.Fprintln(os.Stderr, "error:", refusal.Error())
					logStartupFailure(stageDropPrivileges, refusal)
					return 1
				}
			}
		}
		crashlog.Init()
		var err error
		store, err = internalresolve.StorageFor("-")
		if err != nil {
			if !errors.Is(err, storage.ErrNoStore) {
				fmt.Fprintf(os.Stderr, "error: config storage unavailable: %v\n", err)
				return 1
			}
			warnStorelessFeatures()
		} else {
			defer store.Close() //nolint:errcheck // release stdin daemon ownership
		}
		store = storage.BindConfigSource(store, configPath, storage.ConfigSourceStdin)
	}
	if storage.SourceMode(store) == storage.ConfigSourceFile {
		if err := env.Set("ze.config.dir", internalresolve.StoreDir(configPath)); err != nil {
			fmt.Fprintf(os.Stderr, "error: publish config directory to plugins: %v\n", err)
			return 1
		}
	}
	// Every state consumer borrows this handle; none opens a second writer.
	statestore.SetStore(store)
	defer statestore.SetStore(nil)

	if !skipRootCheck {
		logDaemonCapabilities(privilege.CheckPrivileges())
	}

	// Read config content first (to probe type without parsing).
	// When reading from stdin, we look for a NUL sentinel that signals
	// "config complete but pipe stays open for liveness monitoring."
	// During a rescue (starting from an earlier accepted configuration), skip
	// store-writing recovery steps and read the recovery pointer directly.
	var err error
	if rescue := activeRescue.Load(); rescue != nil {
		if configPath == "-" {
			fmt.Fprintln(os.Stderr, "error:", NoRescueError(rescue.Mark, "stdin has no earlier configuration recorded.").Error())
			return 1
		}
		recoveryData, recoveryStamp, ok, readErr := storage.ReadRecoveryConfig(store, configPath)
		if readErr != nil {
			fmt.Fprintln(os.Stderr, "error:", NoRescueError(rescue.Mark, "the last configuration that ran on this router could not be read.").Error())
			logStartupFailure("read recovery config", readErr)
			return 1
		}
		if !ok {
			fmt.Fprintln(os.Stderr, "error:", NoRescueError(rescue.Mark, "no earlier configuration is recorded on this router.").Error())
			return 1
		}
		data = recoveryData
		SetActiveRescue(rescue.WithRunning(recoveryData, recoveryStamp))
		if setErr := storage.SetRescueRunning(store, configPath, recoveryData, recoveryStamp); setErr != nil {
			refusal := opererr.Wrap(setErr, "could not bind the earlier configuration view",
				"Ze must expose the running earlier configuration on the store before loading it", "ze data check")
			fmt.Fprintln(os.Stderr, "error:", refusal.Error())
			logStartupFailure("bind rescue running config", setErr)
			SetActiveRescue(nil)
			return 1
		}
		defer storage.ClearRescueRunning(store)
		defer SetActiveRescue(nil)
	} else {
		if recoverErr := storage.RecoverConfigFilterRestoreBeforeStart(store, configPath, func(backend, receipt string) error {
			ctx, cancel := context.WithTimeout(context.Background(), liveRestoreApplyBudget)
			defer cancel()
			return firewall.RecoverPreviousTableRestore(ctx, backend, receipt)
		}); recoverErr != nil {
			refusal, typed := errors.AsType[*opererr.Error](recoverErr)
			if !typed {
				refusal = opererr.Wrap(recoverErr, "cannot open configuration storage for filter restore recovery",
					"Ze must check for an interrupted filter restore before loading "+configPath, "ze data check")
			}
			fmt.Fprintln(os.Stderr, "error:", refusal.Error())
			return 1
		}
		if recoverErr := recoverFileCommit(store, configPath); recoverErr != nil {
			fmt.Fprintf(os.Stderr, "error: recover explicit config commit: %v\n", recoverErr)
			return 1
		}
		if recoverErr := recoverConfirmWindow(store, configPath); recoverErr != nil {
			fmt.Fprintf(os.Stderr, "error: recover confirmed commit: %v\n", recoverErr)
			return 1
		}
		switch configPath {
		case "-":
			if !stdinRead {
				data, stdinOpen, err = readStdinConfig()
			}
		default:
			data, err = storage.ReadConfigSource(store, configPath)
		}
		if err != nil {
			refusal := readConfigOperatorError(configPath, err)
			fmt.Fprintln(os.Stderr, "error:", refusal.Error())
			logStartupFailure("read config", refusal)
			return 1
		}
		if clearErr := clearStaleCandidateOnBoot(store, configPath); clearErr != nil {
			fmt.Fprintf(os.Stderr, "error: clear stale candidate: %v\n", clearErr)
			return 1
		}
		// After every recovery above, so the revert of an open confirmed
		// commit cannot come after the choice of the pushed text.
		data = takePushedConfig(data)
	}

	// One config, one parser, one runtime. Every config the YANG schema accepts
	// boots here, `bus {}` on its own included: a config that passes
	// `ze config validate` must boot, and a second runtime with its own parser
	// is how the two used to disagree.
	return runYANGConfig(store, configPath, data, plugins, chaosSeed, chaosRate, stdinOpen, webEnabled, webListenAddr, insecureWeb, mcpAddr, mcpToken, cliAttach, buildClient)
}

func clearStaleCandidateOnBoot(store storage.Storage, configPath string) error {
	if store == nil || configPath == "" || configPath == "-" {
		return nil
	}
	return storage.ClearCandidate(store, configPath)
}

// readStdinConfig reads config from stdin, stopping at a NUL byte sentinel
// or EOF. Returns the config data and whether stdin remains open (NUL found).
//
// When stdin remains open, the caller can monitor it for EOF to detect
// upstream process exit — e.g., in a pipeline like "le chaos run | ze -",
// when the chaos tool exits, stdin closes, and Ze initiates clean shutdown.
//
// When no NUL is found (plain "cat config.conf | ze -"), reading stops at
// EOF with stdinOpen=false — the normal case.
func readStdinConfig() (data []byte, stdinOpen bool, err error) {
	var buf []byte
	tmp := make([]byte, 4096)
	for {
		n, readErr := os.Stdin.Read(tmp)
		if n > 0 {
			for i := range n {
				if tmp[i] == 0 {
					buf = append(buf, tmp[:i]...)
					return buf, true, nil
				}
			}
			buf = append(buf, tmp[:n]...)
		}
		if readErr != nil {
			if readErr == io.EOF {
				return buf, false, nil
			}
			return nil, false, readErr
		}
	}
}

// runYANGConfig handles all YANG-based configs. Plugins are auto-loaded
// via ConfigRoots matching: bgp {} loads BGP, interface {} loads iface, etc.
// This is the unified startup path for all ze configs (except hub orchestrator mode).

// logDaemonCapabilities logs the generic capability inventory privilege.CheckPrivileges
// takes of the daemon, at debug: the capabilities of privilege.DaemonCapabilities it
// lacks, each with what it serves, or that it cannot determine them. It is information,
// never a warning: the inventory is taken before the config is read, and a config that
// uses nothing a missing capability serves (interfaces and SSH need CAP_NET_ADMIN alone)
// starts and runs correctly. Each configured feature that needs a capability checks for
// it at start and reload, or when an on-demand operation is invoked, and reports its own
// impact with its own remedy; the daemon-capabilities doctor row
// (internal/component/doctor/checks_daemon_capabilities.go) shows the same inventory.
func logDaemonCapabilities(missing []privilege.Capability, err error) {
	hubLog := slogutil.Logger("daemon")
	// refuse-by-default: guards privilege.CheckPrivileges -- capability inventory at boot is informational before config loads; each configured feature checks its own capability and doctor daemon-capabilities reports the same read failure at info severity
	if err != nil {
		hubLog.Debug("ze cannot determine the capabilities it runs with; each configured feature that needs one checks for it and reports its own impact",
			"err", err)
		return
	}
	if len(missing) == 0 {
		hubLog.Debug("ze holds every capability of the daemon set")
		return
	}
	var inventory textbuf.Buffer
	for i, c := range missing {
		if i > 0 {
			inventory.Str(", ")
		}
		inventory.Str(c.Name).Str(" (").Str(c.Use).Byte(')')
	}
	hubLog.Debug("ze runs without part of the daemon capability set; each configured feature that needs one checks for it and reports its own impact",
		"missing", inventory.String())
}

// logStartupFailure mirrors a fatal pre-serve failure onto the slog backend.
// The stderr print beside each call reaches interactive operators, but on the
// gokrazy appliance stderr is captured by the supervisor and never reaches
// the serial console; the slog backend there is kmsg, which does. A daemon
// that dies before "web server listening" must say why on a channel the
// operator can see, or it crash-loops undiagnosably from the console (this
// hid the L2TP kernel-probe refusal on the pinned no-l2tp kernel).
//
// The code follows the cause. A command table that two builtins broke is a defect
// of the build, and no setting causes it. Every other failure names what the
// operator can correct: the configuration, the host or the store. That
// refusal also goes to the last-stop record, so the next `ze doctor` names it.
// A caller that records a more exact reason MUST do so first.
func logStartupFailure(stage string, err error) {
	if reportBuiltinDefect(err) {
		slogutil.Logger("daemon").Error("startup failed", "code", diagnostic.CodeDoctorInternalDefect, "stage", stage, "err", err)
		return
	}
	slogutil.Logger("daemon").Error("startup failed", "code", codeDoctorStartRefused, "stage", stage, "err", err)
	pluginserver.RecordStartRefused(stage, err)
}

// printPluginStartupFailure prints the plugin server's startup error as the
// server answered it: that error names the plugin, the stage it failed at,
// why and the fix. It is the one writer of that error, whether Engine.Start
// returned it or WaitForStartupComplete did.
func printPluginStartupFailure(err error) {
	fmt.Fprintf(os.Stderr, "error: %v\n", err)
}

// reportBuiltinDefect raises the error event of a defective linked command: one
// with no selector leaf, or one whose wire method another builtin holds. It
// answers false for any other error. Both service owners call it when such a
// command stops their startup.
func reportBuiltinDefect(err error) bool {
	if !errors.Is(err, plugindispatch.ErrSelectorLeafMissing) && !errors.Is(err, plugindispatch.ErrWireMethodHeld) {
		return false
	}
	report.RaiseError("hub", diagnostic.CodeDoctorInternalDefect, "builtin commands", report.FitMessage(err.Error()))
	return true
}

// bootPowerUsers reads the zefs break-glass accounts once. The read is not
// fatal: config users can still authenticate.
//
// Two outcomes arrive here with no power user and they are not the same event.
// errAdminDisabledInZefs is the operator's own declaration, written when the
// appliance was built (internal/appliance/cmd_assemble.go), so it is SILENT:
// a console that prints a repair instruction on every boot of such a box tells
// the operator to undo what they asked for. Every other error is a database
// this daemon expected to read and could not, and that one stays audible.
//
// The diagnostic is at WARN because this is the only place it is produced. The
// web factory used to print its own on stderr when it read zefs for itself;
// that second read is gone (one producer), so a level the default logger drops
// makes an unreadable database completely silent on a daemon that never builds
// a web server. What is lost is the break-glass account: the operator finds out
// at the login prompt, with nothing anywhere saying why.
//
// slog rather than stderr, for the reason logStartupFailure gives above: on the
// gokrazy appliance stderr goes to the supervisor and the console sees kmsg.
func bootPowerUsers(store storage.Storage, log *slog.Logger) []authz.UserConfig {
	if store == nil {
		return nil
	}
	users, err := usersFromStore(store)
	reportLocalAdminCredentialRead(log, err)
	return users
}

// recoverableLoadError reports whether a LoadConfig failure is the kind
// RecoverConfig answers. RecoverConfig exists for ONE failure: this binary is
// older than the release that stamped the config on disk, so it cannot read
// what the newer schema wrote. Its answer is to walk rollback history and
// REWRITE the config file with the newest version it can load.
//
// A ze:validate custom validator refusal is not that failure. It says the
// operator wrote a value the rules refuse, and it names the leaf, the value and
// the rule. Rewriting their file and starting on an older config answers a
// typo by discarding the edit, and it makes the daemon start on a config the
// operator never wrote -- the opposite of AC-1 in
// spec-fixit-config-validators-bypassed-at-startup, which is that the daemon
// refuses and says why.
//
// The route only became reachable when LoadConfig gained its validation call:
// before that, a validator refusal was never a LoadConfig error at all.
func recoverableLoadError(err error) bool {
	return !errors.Is(err, zeconfig.ErrCustomValidation)
}

func runYANGConfig(store storage.Storage, configPath string, data []byte, plugins []string, chaosSeed int64, chaosRate float64, stdinOpen, webEnabled bool, webListenAddr string, insecureWeb bool, mcpAddr, mcpToken string, cliAttach bool, buildClient ManagedClientBuilder) (exitStatus int) { //nolint:cyclop // startup orchestration
	// Nil means every observed cleanup succeeded. This first defer runs after
	// all borrowers, including deferred service owners, and is the final verdict
	// the outer store owner MUST use before applying a pending full restore.
	var cleanupFailure error
	var stopFailure *opererr.Error
	var pendingRescue *RescueRequest
	var stdinRefusal *RescueMark
	// pushed is the try of this start, nil when it runs the text of its
	// configuration source. It publishes nothing before Ze serves.
	pushed := activePushedTry.Load()
	// stopCh is declared here so the outermost defer can check whether a stop
	// signal already waits before invoking ConfigRescue.
	stopCh := make(chan os.Signal, 1)
	defer func() {
		if stopFailure != nil {
			exitStatus = 1
			var tb textbuf.Buffer
			tb.Str("error: ").Err(stopFailure).Byte('\n').StdErr() //nolint:errcheck // reporting failure cannot change the failed stop result
		}
		if cleanupFailure != nil {
			exitStatus = 1
			failure := opererr.Wrap(cleanupFailure, "Ze could not finish stopping its services",
				"an incomplete stop cannot safely authorize an in-place restart or apply a pending full-store restore",
				zeDoctorCommand)
			var tb textbuf.Buffer
			tb.Str("error: ").Err(failure).Byte('\n').StdErr() //nolint:errcheck // reporting failure cannot change the failed stop result
			return
		}
		if stdinRefusal != nil {
			fmt.Fprintln(os.Stderr, "error:", NoRescueError(*stdinRefusal, "stdin has no earlier configuration recorded.").Error())
			return
		}
		if pendingRescue != nil {
			if stopSignalWaiting(stopCh) {
				return
			}
			if ConfigRescue != nil {
				ConfigRescue(*pendingRescue)
			}
		}
	}()
	captureRescue := func(reason RescueReason, cause error) *RescueRequest {
		if activeRescue.Load() != nil {
			return nil
		}
		if configPath == "-" && cause != nil && !diagnostic.IsHostVerdict(cause) && ConfigRefused == nil {
			mark := BuildRescueMark(RescueRequest{ConfigPath: configPath, Reason: reason, Cause: cause})
			stdinRefusal = &mark
			return nil
		}
		req := newRescueRequest(configPath, reason, cause)
		if req == nil {
			return nil
		}
		if len(data) > 0 {
			req.RefusedData = slices.Clone(data)
		}
		return req
	}
	// refusePushed is for a refusal that ends the start of any other text: when
	// this start runs a pushed one, Ze goes on with the stored configuration. The
	// caller returns 1 after it.
	refusePushed := func(cause error) {
		if pushed != nil {
			pendingRescue = captureRescue(RescueReasonLoadConfig, cause)
		}
	}
	retainCleanupFailure := func(owner string, failure error) {
		if failure != nil {
			cleanupFailure = errors.Join(cleanupFailure, fmt.Errorf("%s: %w", owner, failure))
		}
	}
	// Close the AAA bundle, stop the syslog dispatcher, and clear the accepted
	// local identity on every exit path so backend workers drain and no daemon
	// or test run inherits credentials, policy, or open syslog sockets.
	defer closeAAABundle(slogutil.Logger("aaa"))
	defer slogutil.StopSyslogDispatcher()

	// Take the signals before any startup work. Until signal.Notify runs, a
	// SIGHUP or SIGTERM has the default disposition and kills the daemon with
	// no log line and no shutdown. Config parsing and plugin construction below
	// take seconds on a loaded host, and a reload or stop sent in that window
	// (an operator, systemd, a test trigger that knows only the pid) must not
	// be fatal. Registered here, the first signal waits in the buffer and
	// waitLoop drains it once startup finishes: a SIGHUP then reloads, a
	// SIGTERM then shuts down in order.
	//
	// A stop and a reload each get their own channel. os/signal drops a signal
	// that finds its channel full, so one shared channel of depth 1 holding a
	// queued SIGHUP dropped the SIGTERM that followed it during startup: the
	// daemon reloaded and then ran on, stop lost. On separate channels a
	// dropped signal only ever duplicates one already queued of its own kind.
	signal.Notify(stopCh, syscall.SIGINT, syscall.SIGTERM)
	defer signal.Stop(stopCh)
	hupCh := make(chan os.Signal, 1)
	signal.Notify(hupCh, syscall.SIGHUP)
	defer signal.Stop(hupCh)
	// The stop's force-exit channel (made below, once the stop starts) is
	// released here. Registered this early, it runs after every later defer has
	// finished the teardown, so a signal forces exit until runYANGConfig
	// returns, and the watcher reading the channel ends with it rather than
	// turning a later signal to this process into exit 1.
	var forceCh chan os.Signal
	defer func() { releaseForceSignals(forceCh) }()

	// Phase 0: the load order's first steps, before any full parse. The first
	// pass reads the plugin declarations (the `plugin` block and the command
	// line); each declared external plugin is then run and sends its Stage 1
	// declaration, which carries its YANG module, and waits for the answer;
	// the modules are joined to the compiled-in set and published. Only then
	// can a config that holds a section of such a plugin be parsed. A config
	// that declares no external plugin forks nothing, waits for nothing and
	// publishes nothing here.
	//
	// A plugin forked here takes the configured authority. The daemon keeps
	// that issuer for its lifetime, including after compatible recovery.
	//
	// Before any of it, the build itself is judged: a compiled-in module that
	// names a validator or a reference source this ze does not hold ends the
	// start, whatever the config says.
	if refuseWronglyBuilt() {
		return 1
	}
	// The record of the services this start leaves down is this start's own
	// (service_not_started.go).
	resetServicesNotStarted()
	runningconfig.ClearStartOmission()
	defer clearDowngradeRecovery()
	restoreDoctorStore := doctor.SetDaemonStore(store)
	defer restoreDoctorStore()
	// Before the first validation context, which keeps the secret it is built
	// with: a commit is judged with the --mcp-secret this daemon holds.
	restoreMCPSecret := zeconfig.SetDaemonMCPSecret(mcpToken)
	defer restoreMCPSecret()
	restoreValidateCtx := zeconfigcmd.SetDaemonValidationContext(store != nil)
	defer restoreValidateCtx()
	pm := pluginmgr.NewManager()
	var caRoot *zepki.Root
	var earlyCASource zepki.LocalCASource
	var declarations []stage1.EarlyDeclaration
	// startedExternal is the external plugins this daemon starts with, as the
	// first pass answers them. A reload whose config declares others is
	// refused (diskConfigLoaders): they change only when ze restarts.
	var startedExternal []zePlugin.PluginConfig
	firstPass, firstPassErr := zeconfig.FirstPass(string(data), configPath, plugins)
	if processUID() == 0 {
		cfg := earlyDropConfigFromFirstPass(firstPass, firstPassErr)
		hasDisk, storeDir := diskStoreInfo(store, configPath)
		if dropErr := guardLatePrivilegeDrop(processUID(), cfg, hasDisk, storeDir, privilege.Drop); dropErr != nil {
			refusal := privilegeDropOperatorError(dropErr)
			fmt.Fprintln(os.Stderr, "error:", refusal.Error())
			logStartupFailure(stageDropPrivileges, refusal)
			refusePushed(refusal)
			return 1
		}
	}
	if firstPassErr == nil {
		startedExternal = firstPass.External
		var caConfigErr, earlyCAErr error
		var joinErr error
		declarations, joinErr = joinDeclaredPlugins(context.Background(), firstPass, pm, func() error {
			earlyCASource, caConfigErr = zepki.ParseLocalCASource(firstPass.EarlyConfig())
			if caConfigErr != nil {
				return caConfigErr
			}
			caRoot, earlyCAErr = localCAForEarlyPlugins(earlyCASource, store, data)
			if earlyCAErr != nil {
				return earlyCAErr
			}
			pm.SetHubAuthority(localCAAuthority(caRoot))
			earlyHubCfg, earlyHubPolicy := planEarlyHubTransport(firstPass, string(data))
			pm.SetHubConfig(earlyHubCfg)
			if earlyHubPolicy != nil {
				pm.SetSourceAccess(earlyHubPolicy)
			}
			return pm.PrepareDeclaredTransport(firstPass.External)
		})
		if len(firstPass.External) > 0 {
			// Every return below, until the engine owns the manager, leaves
			// the held plugins to this: a refused boot must not leave them
			// waiting on a daemon that is gone. After the engine stopped the
			// manager it finds nothing to stop.
			defer pm.StopAll(context.Background()) //nolint:errcheck // pm is the concrete plugin manager, whose StopAll answers nil on every path; the error result exists for ze.PluginManager, and a late stop is logged by the process manager under its own code
		}
		if joinErr != nil {
			if earlyCAErr != nil {
				pendingRescue = captureRescue(RescueReasonLocalCA, joinErr)
				return refuseBootLocalCA(joinErr)
			}
			if localCAIssuerRefused(joinErr) {
				pendingRescue = captureRescue(RescueReasonLocalCA, joinErr)
				return refuseBootLocalCA(joinErr)
			}
			var tb textbuf.Buffer
			tb.Str("error: external plugin schema: ").Err(joinErr).Byte('\n')
			tb.StdErr() //nolint:errcheck // the process is exiting on the next line
			if caConfigErr != nil {
				if ConfigRefused != nil {
					ConfigRefused(caConfigErr)
				} else {
					pendingRescue = captureRescue(RescueReasonLocalCA, caConfigErr)
				}
			}
			// declarations is set when the plugins ran and their modules
			// were refused, which is a verdict on the config; it is nil when
			// nothing could be forked, which is not.
			if declarations != nil {
				// The refusal of a module is a doctor code of its own. No
				// daemon runs after it, so the terminal and the log carry
				// it now, and the last-stop record carries it to the next
				// `ze doctor`, until a clean start deletes the record.
				stage1.ReportRefusedSchema(joinErr)
				pluginserver.RecordRefusedSchemaStop(joinErr)
				if ConfigRefused != nil {
					ConfigRefused(joinErr)
				} else {
					pendingRescue = captureRescue(RescueReasonPluginSchema, joinErr)
				}
			}
			// After the record of a refused module, which is the exact one.
			logStartupFailure("external plugin schema", joinErr)
			return 1
		}
		for i := range declarations {
			declaration := &declarations[i]
			if declaration.Err != nil {
				// ze holds no config schema of this plugin. The daemon still
				// starts when the config holds no section of it, and doctor
				// then reports the plugin under this code.
				stage1.ReportUndeclaredSchema(declaration.Plugin, declaration.Err)
			}
		}
		// What each started plugin declared, kept for the commands this
		// daemon serves: beside a name no schema defines they name only the
		// declared plugins that could define it.
		zeconfig.RecordStartedPlugins(startedPlugins(firstPass.External, declarations))
	}
	// A first pass that refuses the text leaves the verdict to the full parse
	// below, which refuses the same `plugin` or `environment` block with the
	// message it always gave. Should the full parse accept what the first pass
	// refused, the two parsers disagree, which is a Ze defect: it is logged
	// after the load, and the boot goes on as it did before the first pass
	// existed, with no plugin run early.

	// Phase 1: Parse without publishing either the original or a candidate's
	// environment until the daemon has selected the configuration it can run.
	var recovered *recoveredBootConfig
	load := zeconfig.ReadConfigForStart
	if pushed != nil {
		// A pushed text becomes the active version, so it is judged as one: a
		// block that a start leaves out refuses it here, and Ze runs the
		// stored configuration, which leaves the router reachable.
		load = infra.ReadConfigToStore
	}
	loadResult, err := load(string(data), configPath, plugins)
	if err != nil {
		if recoverableLoadError(err) && store != nil && activeRescue.Load() == nil && pushed == nil && newerConfig(data) {
			var recoveryErr error
			recovered, recoveryErr = recoverBootConfig(store, configPath, data, plugins, caRoot)
			if recoveryErr != nil {
				return refuseBootLocalCA(recoveryErr)
			}
		}
		if recovered == nil {
			fmt.Fprintf(os.Stderr, "error: load config: %v\n", err)
			// A section that only an external plugin's schema defines is an
			// unknown keyword when ze holds no schema of that plugin: name
			// each declared plugin that sent no declaration, and each one
			// whose declaration carries no YANG module, with why and the
			// command that fixes it, beside the refusal. No plugin's missing
			// schema explains any other refusal, so they are named only
			// beside the refusal of a name no schema defines.
			unknownFromFailedPlugin := false
			if zeconfig.RefusesUnknownNode(err) && firstPassErr == nil {
				schemaless := schemalessPlugins(firstPass.External, declarations)
				unknownFromFailedPlugin = hasFailedDeclaration(declarations)
				for i := range schemaless {
					stage1.ReportUndeclaredSchema(schemaless[i].Name, stage1.SchemalessRefusal(schemaless[i]))
				}
				// The start ends here and the report bus with it: the
				// last-stop record carries each such plugin to the next
				// `ze doctor`, until a clean start deletes the record.
				recordUndeclaredSchemaStops(declarations, schemaless)
				var tb textbuf.Buffer
				tb.Str(undeclaredPluginLines(declarations)).Str(schemalessPluginLines(schemaless))
				if tb.Len() > 0 {
					tb.StdErr() //nolint:errcheck // the process is exiting below
				}
			}
			logStartupFailure("load config", err)
			if ConfigRefused != nil {
				ConfigRefused(err)
			} else if !unknownFromFailedPlugin {
				pendingRescue = captureRescue(RescueReasonLoadConfig, err)
			}
			return 1
		}

		loadResult = recovered.config
		data = recovered.data
		// The daemon runs the recovered config, and a reload is compared
		// with the plugins that config declares.
		if recoveredPass, passErr := zeconfig.FirstPass(string(data), configPath, plugins); passErr == nil {
			startedExternal = recoveredPass.External
		}
	}
	if firstPassErr != nil {
		slog.Error("the first pass refused a config the full parse accepted; no external plugin was run before the parse, "+
			"so a plugin's own config schema is not loaded. This is a Ze defect: report it",
			"error", firstPassErr, "code", diagnostic.CodeDoctorInternalDefect)
	}
	// The full plugin list is the parsed config's. A config recovered from
	// history can name other plugins than the text the first pass read, so a
	// held plugin the list does not name is stopped rather than left waiting.
	if len(declarations) > 0 {
		pm.DropDeclaredExcept(context.Background(), declaredPluginNames(loadResult.Plugins))
	}

	// An invalid explicit hub must not become absent transport configuration.
	// Validate once before component setup and keep that value for its consumers.
	hubConfig, hubErr := zeconfig.ExtractHubConfig(loadResult.Tree)
	if hubErr != nil {
		refusal := opererr.Wrap(hubErr,
			"plugin hub configuration is invalid",
			"the configured transport cannot start; correct the named settings, or remove the hub settings to use automatic local transport when needed",
			"delete plugin hub")
		fmt.Fprintln(os.Stderr, "startup failed:", refusal)
		slogutil.Logger("daemon").LogAttrs(context.Background(), slog.LevelError, refusal.Problem(), refusal.LogAttrs(
			slog.String("code", diagnostic.CodeConfigHubInvalid),
			slog.String("stage", "plugin hub config"))...)
		pendingRescue = captureRescue(RescueReasonPluginHub, hubErr)
		return 1
	}
	var caSource zepki.LocalCASource
	if recovered != nil {
		caSource = recovered.source
	} else {
		var sourceErr error
		caSource, sourceErr = zepki.ParseLocalCASource(loadResult.Tree)
		if sourceErr != nil {
			if ConfigRefused != nil {
				ConfigRefused(sourceErr)
			} else {
				pendingRescue = captureRescue(RescueReasonLocalCA, sourceErr)
			}
			return refuseBootLocalCA(sourceErr)
		}
		if caRoot != nil && !caSource.Equal(earlyCASource) {
			return refuseBootLocalCA(opererr.New("the startup parsers selected different pki local-ca sources",
				"the early plugins already trust the CA used at fork", "contact your Ze maintainer for a corrected build"))
		}
	}
	if os.Getuid() == 0 {
		cfg := privilege.DropConfigFromEnv()
		if cfg.User == "" {
			if daemon := zeconfig.ExtractEnvironment(loadResult.Tree)["daemon"]; daemon != nil {
				cfg.User = daemon["user"]
			}
		}
		if cfg.User == "" {
			warn := opererr.New(
				"warning: running as root",
				"ze.user is not set, so ze keeps root privileges",
				"set ZE_USER=<user> or configure environment { daemon { user <user>; } }",
			)
			fmt.Fprintln(os.Stderr, warn.Error())
		} else {
			hasDisk, storeDir := diskStoreInfo(store, configPath)
			if dropErr := guardLatePrivilegeDrop(os.Getuid(), cfg, hasDisk, storeDir, privilege.Drop); dropErr != nil {
				refusal := privilegeDropOperatorError(dropErr)
				fmt.Fprintln(os.Stderr, "error:", refusal.Error())
				logStartupFailure(stageDropPrivileges, refusal)
				refusePushed(refusal)
				return 1
			}
		}
	}

	follows := hubFollowed{managed: buildClient != nil}
	if len(hubConfig.Clients) > 0 {
		follows.client = hubConfig.Clients[0].Name
	}
	excludedBlocks := make(map[string]bool, len(loadResult.ExcludedBlocks))
	for _, excl := range loadResult.ExcludedBlocks {
		excludedBlocks[excl.Path] = true
		reportServiceNotStarted(slogutil.Logger("config"), os.Stderr, excludedBlockReport(excl, configPath, follows))
	}
	for _, excl := range loadResult.ExcludedDataPlane {
		reportServiceNotStarted(slogutil.Logger("config"), os.Stderr, dataPlaneExcluded(excl))
	}
	recordStartOmission(data, loadResult)

	// Phase 1b: Schema evolution. Apply registered evolutions newer than the
	// config's stamped release, then re-stamp and write back unless start
	// excluded invalid service blocks or data-plane-mismatched features
	// (writing back a pruned tree would erase those blocks from disk). The
	// release is the stamp of the content LoadConfigForStart parsed: after a
	// recovery, data holds the rollback re-stamped with this binary's release,
	// and scanning it would skip every evolution the rollback is owed.
	evolveLogger := slogutil.Logger("daemon.startup")
	saveToStore := activeRescue.Load() == nil && len(loadResult.ExcludedBlocks) == 0 && len(loadResult.ExcludedDataPlane) == 0
	var outcome evolveOutcome
	var evolveErr error
	evolvedPath := configPath
	if pushed != nil && saveToStore {
		evolvedPath = pushed.KeptPath
		outcome, evolveErr = evolvePushedTry(evolveLogger, configPath, data, loadResult.Tree, loadResult.StampRelease)
	} else {
		outcome, evolveErr = applyEvolutions(evolveLogger, store, configPath, data, loadResult.Tree, loadResult.StampRelease, saveToStore)
	}
	if evolveErr != nil {
		var b textbuf.Buffer
		b.Str("error: ").Str(opererr.Wrap(evolveErr, "the config could not be brought to this release's schema",
			"an older config is rewritten at start before it is applied, and that rewrite failed",
			"run ze config migrate --dry-run "+evolvedPath+" to see the failing transformation").Error()).Byte('\n')
		b.StdErr() //nolint:errcheck // terminal output, advisory
		pendingRescue = captureRescue(RescueReasonSchemaEvolution, evolveErr)
		return 1
	}
	loadResult.Tree = outcome.tree
	data = outcome.data

	// Capture the file's pre-override system log configuration before
	// ze.<config-path> overrides mutate the in-memory tree so boot-time
	// overrides and later reloads can be compared against what the running
	// daemon actually opened (doctor-log-syslog-restart).
	bootConfiguredLog := zeconfig.ExtractSystemLogConfig(loadResult.Tree)

	// Apply schema-driven CLI and OS env ze.<config-path> overrides onto the
	// post-evolution in-memory tree (so evolutions never write ephemeral overrides
	// back to disk), publish system/log and environment settings once from the
	// post-override tree, and emit boot-time WARN findings and INFO override logs
	// before any service dials or accepts traffic.
	zeconfig.ApplyConfigPathOverrides(loadResult.Tree, nil)
	zeconfig.PublishEnvironment(loadResult.Tree)
	recordBootSystemLog(
		slogutil.ActiveSystemLogConfig(),
		bootConfiguredLog,
		env.Get("ze.log.destination"),
		env.Get("ze.log.source-address"),
		slogutil.Logger("daemon.startup"),
	)
	restoreLogRestartCommitWarnings := registerLogSyslogCommitWarnings()
	defer restoreLogRestartCommitWarnings()
	defer resetLogRestartReport()
	zeconfig.ReportBootEnvironmentScan(slogutil.Logger("config"), nil)

	// A configuration that uses a subsystem this kernel cannot carry starts a
	// daemon that comes up and does not work: IPsec that negotiates and encrypts
	// nothing, MPLS that programs labels the kernel refuses. Refuse instead, and
	// say which subsystem and which kernel feature.
	//
	// The tree read here is the POST-EVOLUTION one. applyEvolutions replaces it,
	// so reading loadResult.Tree as LoadConfig first returned it would judge a
	// configuration this daemon is not about to run.
	//
	// This sits beside hardSetupFailure and keeps its idiom: one stderr line, one
	// logStartupFailure with its own stage name, return 1. An inconclusive
	// probe alone warns. It cannot clear a failed required module load.
	// On vendor Linux kernels (releases not ending in "-ze"), attempt to load
	// kernel modules declared by in-use capability enrolments before Refuse
	// judges the host. On Ze's own kernel the loader stops immediately without
	// executing any external binary.
	loadRecord := kmodloader.LoadForStart(loadResult.Tree)

	if err := kernelcap.RefuseForStart(loadResult.Tree, loadRecord); err != nil {
		fmt.Fprintln(os.Stderr, "error: kernel capability: "+err.Error())
		logStartupFailure("kernel capability", err)
		refusePushed(err)
		return 1
	}

	activateAndReportRescue(store, configPath, loadResult, slogutil.Logger("config"), os.Stderr)

	// show mtu defaults its reference address to the first name server. The
	// list is published from the post-evolution tree here, before the API
	// server starts any plugin, so no command a plugin dispatches at startup
	// can find it unpublished.
	publishNameServers(loadResult.Tree)

	// The boot configuration is no longer made durable here, before any
	// listener: on a disk another writer saturates, its syncs held the first
	// listener back by a minute. bootRecord.Start below runs it once ze serves,
	// so neither a listener nor the plugin handshake waits for it. Until it lands, reads of the
	// configuration answer these bytes and every config write waits for it
	// (storage.BootRecord). A crash before it lands loses nothing: the next
	// start reads the same source and records it then. Only a pushed text
	// loses its one try by it (PushedTry).
	var bootRecord *storage.BootRecord
	if store != nil && configPath != "" && configPath != "-" && activeRescue.Load() == nil {
		var deferErr error
		bootRecord, deferErr = storage.DeferBootRecord(store, data)
		if deferErr != nil {
			fmt.Fprintf(os.Stderr, "error: arm boot config record: %v\n", deferErr)
			logStartupFailure("arm boot config record", deferErr)
			return 1
		}
		defer bootRecord.Wait()
	}

	configPaths := zeconfig.CollectContainerPaths(loadResult.Tree)
	auditLog, auditErr := openAuditLog(configPath)
	if auditErr != nil {
		fmt.Fprintf(os.Stderr, "error: audit log: %v\n", auditErr)
		logStartupFailure("audit log", auditErr)
		return 1
	}
	showCmd.RegisterAuditProvider(auditLog.Query)

	// Resolve web/LG/MCP listen addresses. Precedence per service:
	//   env var (compound ip:port[,ip:port]) > CLI flag > config file > off
	// Resolve web and MCP startup from CLI flags, environment overrides,
	// config blocks, and excludedBlocks. A dropped block stays down regardless
	// of flags or env vars (AC-33), and a running listener reads allow-from and
	// deny-from even when enabled is unset (AC-20).
	webFlagEnabled := webEnabled
	webPlan := planWebStartup(loadResult.Tree, excludedBlocks, webListenAddr, webEnabled, insecureWeb, configPath)
	for _, down := range webPlan.down {
		reportServiceNotStarted(slogutil.Logger("web"), os.Stderr, down)
	}
	webEnabled = webPlan.enabled
	webAddrs := webPlan.addrs
	webEndpoints := webPlan.endpoints
	insecureWeb = webPlan.insecure
	webCertificate := webPlan.certificate
	webAuthFollowsConfig := webPlan.authFollowsConfig

	mcpPlan := planMCPStartup(loadResult.Tree, excludedBlocks, mcpAddr, mcpToken, configPath)
	for _, down := range mcpPlan.down {
		reportServiceNotStarted(slogutil.Logger("mcp"), os.Stderr, down)
	}
	mcpAddrs := mcpPlan.addrs
	mcpEndpoints := mcpPlan.endpoints
	mcpToken = mcpPlan.token
	mcpTokenBase := mcpPlan.tokenBase
	mcpCfg := mcpPlan.cfg
	mcpCfgOK := mcpPlan.cfgOK
	mcpListenOK := mcpPlan.listenOK
	mcpFollowsConfig := mcpPlan.followsConfig

	// The looking-glass listeners, effective auth-mode/secret, and certificate.
	// An excluded environment/looking-glass block stays down even when an
	// environment override asks for a listener; an env-only bad mode or secret
	// is isolated here via reportServiceNotStarted without stopping ze.
	var lgConfig lgListenerConfig
	if !excludedBlocks[blockPathLG] {
		resolvedLG, lgConfigErr := lgListenerConfigFrom(loadResult.Tree)
		if lgConfigErr != nil {
			reportLGNotStarted(slogutil.Logger("lg.server"), os.Stderr, lgConfigErr)
		} else if len(resolvedLG.listeners) > 0 {
			lgSettings, _ := zeconfig.ExtractLGSettings(loadResult.Tree)
			// LGListenConfig judges what it is given. EffectiveLGConfig refuses
			// nothing unless it is marked active, which let every mode through.
			modeCheck := zeconfig.LGListenConfig{
				AuthMode: resolvedLG.authMode,
				Secret:   resolvedLG.secret,
			}
			if refusals := modeCheck.ModeRefusals(); len(refusals) > 0 {
				reportServiceNotStarted(slogutil.Logger("lg.server"), os.Stderr, notStarted(serviceNameLG, refusals[0]))
			} else if lgPolicy, lgPolicyErr := sourceaccess.Build("environment looking-glass", lgSettings.AllowFrom, lgSettings.DenyFrom, zeconfig.PolicyLookup(loadResult.Tree)); lgPolicyErr != nil {
				reportServiceNotStarted(slogutil.Logger("lg.server"), os.Stderr,
					notStarted(serviceNameLG, blockUnservable(serviceNameLG, "environment looking-glass", configPath, lgPolicyErr)))
			} else {
				resolvedLG.sourceAccess = lgPolicy
				lgConfig = resolvedLG
			}
		}
	}
	lgCertificate := lgConfig.certName
	// The names of next-hop ranges are read whatever said START and whatever
	// the `enabled` leaf says: a looking glass started by ze.looking-glass.enabled
	// or ze.looking-glass.listen shows them too. The reader takes no `enabled`
	// answer, so the names cannot be gated on it, and the reload path calls the
	// same reader (main_reload.go).
	//
	// A list that cannot be used as written does not stop ze, and does not take
	// the looking glass down either: the names only label next hops the looking
	// glass shows anyway, so it serves without them, and the list is reported
	// with its fix. Config validation refuses the same list before this point
	// (the looking glass registers this reader as a tree validator), so this is
	// reached only for a list the loaded tree gained afterwards.
	lgNextHopRanges, lgNextHopRangesErr := zeconfig.ExtractLGNextHopRanges(loadResult.Tree)
	if lgNextHopRangesErr != nil {
		reportServiceNotStarted(slogutil.Logger("lg.server"), os.Stderr, lgRangesUnused(lgNextHopRangesErr))
		lgNextHopRanges = nil
	}

	// Phase 2: Populate ConfigProvider.
	configProvider := zeconfig.NewProvider()
	configTree := lowerForPlugins(loadResult.Tree, configProvider)

	// Phase 3: Create PluginCoordinator and plugin server.
	// The plugin server implements ze.EventBus via its Emit/Subscribe
	// methods, so there is no separate standalone bus any more; one
	// namespaced pub/sub backbone serves everyone.

	pkiConfig, pkiErr := preparePKIConfig(loadResult.Tree)
	if pkiErr != nil {
		fmt.Fprintf(os.Stderr, "error: pki config: %v\n", pkiErr)
		logStartupFailure("pki config", pkiErr)
		refusePushed(pkiErr)
		return 1
	}
	if pkiErr := zepki.Load(pkiConfig); pkiErr != nil {
		fmt.Fprintf(os.Stderr, "error: pki config: %v\n", pkiErr)
		logStartupFailure("pki load", pkiErr)
		refusePushed(pkiErr)
		return 1
	}

	// Fail closed on a broken web certificate reference (AC-3, R-5), without
	// stopping ze. The check runs the SAME resolution the listener will run, so
	// a name that passes here is a name the listener can serve. A name that
	// does not resolve leaves the web server unstarted and reported, under the
	// doctor code its reference check reports the name with: a daemon that
	// served a self-signed certificate instead would look healthy while
	// presenting the wrong identity to every client, and a daemon that exited
	// would leave the operator nothing to reach it and correct the name with
	// (docs/architecture/core-design.md, "Design decisions"). Every later read
	// of webEnabled sees a web server this start does not build: the
	// management-listener guard declares none, and the factory skips.
	if webEnabled && webCertificate != "" {
		if problem, unpresentable := webCertificateProblem(webCertificate); unpresentable {
			reportWebNotStarted(slogutil.Logger("web"), os.Stderr, problem)
			if pushed != nil {
				refusePushed(problem)
				return 1
			}
			webEnabled = false
		}
	}
	if pushed != nil {
		// The hub's managed listener stays down for such a certificate too.
		if _, certificate := managedListeners(&hubConfig); certificate != "" {
			if _, _, certErr := zepki.ServerTLSMaterial(certificate); certErr != nil {
				refusal := opererr.Wrap(certErr, "the plugin hub cannot present the certificate "+certificate,
					"its managed listener would stay down, and Ze refuses a commit of this configuration",
					"correct pki certificate "+certificate+", or name another one in the hub server")
				fmt.Fprintln(os.Stderr, "error:", refusal.Error())
				logStartupFailure("plugin hub certificate", refusal)
				refusePushed(refusal)
				return 1
			}
		}
	}

	// The looking glass resolves its own name when it starts (service_lg.go,
	// startLGService): a name that does not resolve leaves down each entry that
	// asks for TLS, the entries that say `tls false` serve, and ze runs.
	// lgCertificate is already empty when every listener serves HTTP, because
	// none of them presents a certificate to resolve.

	system.RegisterConntrackManagedKeys()
	// Register infrastructure hook before engine starts.
	// The BGP plugin calls this when creating the reactor.
	// The one mutation owner starts refusing: its real reload runtime can only
	// bind after the API server and engine exist. Early SSH requests cannot
	// write a candidate while startup is still assembling that runtime.
	sessionMutations := &configMutationOwner{}
	defer sessionMutations.close()
	// Assemble the boot identity after ConfigProvider population. API listener
	// resolution runs here as part of that assembly so local users, policy,
	// per-user mode, shared token mode, and the state with no credential, which
	// refuses every request, publish once.
	zefsAuthUsers := bootPowerUsers(store, slogutil.Logger("aaa"))
	// A commit that enables REST or gRPC is judged with the users this daemon
	// stores, as one that enables MCP is judged with its --mcp-secret.
	defer zeconfig.SetDaemonStoredUser(len(zefsAuthUsers) > 0)()
	configUsersCandidate := func() ([]authz.UserConfig, error) { return liveConfigUsers(configProvider) }
	resolveCandidateUsers := liveLocalUsers(zefsAuthUsers, configUsersCandidate, slogutil.Logger("aaa"))
	bootUsers, bootUsersErr := resolveBootUsers(resolveCandidateUsers)
	if bootUsersErr != nil {
		fmt.Fprintln(os.Stderr, opererr.Wrap(bootUsersErr, "resolve boot users", "Ze could not load local authentication accounts for startup", showDoctorCommand).Error())
		logStartupFailure("resolve boot users", bootUsersErr)
		return 1
	}
	// One transport at a time: a dropped block or an unreadable REST or gRPC
	// listen variable leaves that transport down and reported, the other
	// transport resolves, and ze runs (planAPIListenersForStart, api_infra.go).
	apiCfg, _, apiDown := planAPIListenersForStart(loadResult.Tree, excludedBlocks)
	restSourceAccess, grpcSourceAccess, apiPolicyDown := buildAPISourceAccess(loadResult.Tree, &apiCfg, configPath)
	apiCfgOK := apiCfg.RESTOn || apiCfg.GRPCOn
	for _, down := range apiDown {
		reportServiceNotStarted(slogutil.Logger("api"), os.Stderr, down)
	}
	for _, down := range apiPolicyDown {
		reportServiceNotStarted(slogutil.Logger("api"), os.Stderr, down)
	}
	apiTokenEnv := env.Get("ze.api-server.token")
	if apiTokenEnv != "" && apiCfg.Token == "" {
		apiCfg.Token = apiTokenEnv
	}
	bootAuthz, bootAuthzErr := infra.ExtractAuthzStore(loadResult.Tree)
	if bootAuthzErr != nil {
		var tb textbuf.Buffer
		tb.Str("error: authorization config: ").Err(bootAuthzErr).Byte('\n')
		tb.StdErr() //nolint:errcheck // the process is exiting on the next line
		logStartupFailure("authorization config", bootAuthzErr)
		return 1
	}
	bootLoginSets := infra.ExtractLoginServices(systemMapForLoginSets(configProvider, configTree))
	publishAcceptedLocalIdentity(newAcceptedLocalIdentity(
		bootUsers,
		bootAuthz,
		resolveCandidateUsers,
		apiCfg.Token,
	).withLoginSets(bootLoginSets).withZefsUsers(zefsAuthUsers))
	coordinator := zePlugin.NewCoordinator(configTree)
	sessionMutations.runningConfig = coordinator.GetConfigTree

	// Store config state for the BGP plugin's reactor factory as a typed
	// bootstrap struct (formerly a string-keyed extra bag). The BGP plugin
	// builds its own createReactor closure from these values
	// (bgp/config createReactorFromCoordinator). Callback fields may be nil;
	// the reader guards each.
	coordinator.SetBootstrap(registry.BGPBootstrap{
		ConfigPath: configPath,
		CLIPlugins: plugins,
		Store:      store,
		ChaosSeed:  chaosSeed,
		ChaosRate:  chaosRate,
		// MRT bridges are self-registered by the MRT plugin's init() into the
		// registry seam (registry.SetMRTMessageCallback / SetMRTPeerCallback) and
		// read by bgp/config; the hub no longer imports internal/plugins/mrt, so
		// //go:build ze_bgp can drop MRT from the binary.
	})

	// Activate the accepted source when no early plugin already received its
	// trust anchor. Independent listeners can start when the issuer is unavailable.
	var caErr error
	if caRoot == nil {
		if recovered != nil {
			caRoot, caErr = activateBootLocalCA(caSource, recovered.inspection)
		} else {
			inspection, inspectErr := caSource.Inspect(store)
			if inspectErr != nil {
				caErr = localCASourceFailure(caSource, inspectErr)
			} else {
				caRoot, caErr = activateBootLocalCA(caSource, inspection)
			}
		}
	}
	restoreLocalCARoot := zepki.PublishLocalCARoot(caRoot)
	defer restoreLocalCARoot()
	restoreLocalCAObservation := zepki.PublishLocalCAObservation(caSource, caRoot, caErr)
	defer restoreLocalCAObservation()

	// Both the acceptor and the managed server borrow this issuer. A required
	// or later fork fails closed while an explicit standalone acceptor may stay down.
	authority := localCAAuthority(caRoot)
	pm.SetHubAuthority(authority)
	pm.SetHubAuthorityFailure(caErr, func(err error) bool {
		if caErr == nil && !localCAIssuerRefused(err) {
			return false
		}
		zepki.ReportLocalCAConsumerFailure(err)
		return true
	})

	// Wire hub config into process manager for external plugin startup, with
	// its source access policy installed before the acceptor binds.
	if len(hubConfig.Servers) > 1 {
		slog.Warn("plugin hub: only first server listener is used, extra listeners ignored", "configured", len(hubConfig.Servers))
	}
	hubListenHost := ""
	if len(hubConfig.Servers) > 0 {
		hubListenHost = hubConfig.Servers[0].Host
	}
	acceptorPolicy, acceptorPolicyErr := pluginipc.BuildHubAcceptorSourceAccess(
		hubListenHost,
		hubConfig.AllowFrom,
		hubConfig.DenyFrom,
		zeconfig.PolicyLookup(loadResult.Tree),
	)
	if acceptorPolicyErr != nil {
		refusal := opererr.Wrap(acceptorPolicyErr,
			"plugin hub source access configuration is invalid",
			"the configured plugin hub cannot enforce its access lists; correct the named settings or remove allow-from and deny-from",
			"ze config validate")
		fmt.Fprintln(os.Stderr, "startup failed:", refusal)
		logStartupFailure("plugin hub source access", refusal)
		refusePushed(refusal)
		return 1
	}
	hubConfig.SourceAccess = acceptorPolicy
	pm.SetHubConfig(&hubConfig)
	pm.SetSourceAccess(acceptorPolicy)

	// The explicit plugins, as the plugin server takes them. A declared
	// external plugin forked before the full parse was built by this same
	// function, so the phase that names it here takes its held process.
	explicitPlugins := pluginServerConfigs(loadResult.Plugins, loadResult.ConfigDir)

	// The data plane the operator chose decides which FIB plugin the engine
	// loads for a route producer that declares NeedsDataPlane, and the decision
	// is taken before any plugin handshake runs, so it is read from the config
	// rather than from the loaded iface backend. A reload hands the same reader
	// the same lowering (ToMap), so both answer from one shape.
	dataPlane, dataPlaneRefusal := pluginserver.ConfigDataPlane(loadResult.Tree.ToMap())
	serverConfig := &pluginserver.ServerConfig{
		ConfigPath:       configPath,
		ConfiguredPaths:  configPaths,
		DataPlane:        dataPlane,
		DataPlaneRefusal: dataPlaneRefusal,
		// Boot auto-load pulls an optional provider only when this config
		// holds the need that names it, so the needs are answered from the
		// same tree.
		ConfigNeedHolds:       zeconfig.ConfigNeedHolds(loadResult.Tree.ToMap()),
		Plugins:               explicitPlugins,
		CandidateSelection:    loadResult.CandidateSelection,
		HasCandidateSelection: loadResult.HasCandidateSelection,
		Hub:                   &hubConfig,
	}
	apiServer, serverErr := pluginserver.NewServer(serverConfig, coordinator)
	if serverErr != nil {
		fmt.Fprintf(os.Stderr, "error: create plugin server: %v\n", serverErr)
		logStartupFailure("create plugin server", serverErr)
		return 1
	}
	apiServer.SetAcceptedExternalPlugins(zeconfig.ExtractAcceptedExternalPlugins(loadResult.Tree, configPath))
	busCfg, busCfgErr := zePlugin.ExtractBusConfigFromMap(loadResult.Tree.ToMap())
	if busCfgErr != nil {
		refusal := opererr.Wrap(busCfgErr,
			"bus configuration is invalid",
			"the configured bus filters cannot be applied at startup; fix the bus block and restart ze",
			"ze config validate")
		fmt.Fprintln(os.Stderr, refusal)
		logStartupFailure("bus config", refusal)
		return 1
	}
	apiServer.SetBusConfig(busCfg)
	apiServer.SetBusConfigTree(configTree)

	// Plugins can call resolve-dns from OnStarted. Defer cleanup before
	// stopAPI so the plugin server stops before the watch and cache close.
	sc := system.ExtractSystemConfig(loadResult.Tree)
	resolvers, unwatchResolvers := newResolvers(loadResult.Tree, &sc)
	defer resolvers.Close()
	defer unwatchResolvers()
	resolvecmd.SetResolvers(resolvers)
	stopDNSClient := registerPluginDNSResolver(resolvers, store)
	defer stopDNSClient()
	if resolvers.DNS != nil {
		command.SetPTRResolver(resolvers.DNS)
	}
	if resolvers != nil {
		command.SetOriginResolver(cymruOriginAdapter{resolvers: resolvers})
	}

	// The SSH listeners of a named network instance follow its VRF device. The
	// deferred stop runs after stopAPI, so no server has a listener by then.
	listenerFollower, stopListenerFollower := startListenerFollower(apiServer)
	defer stopListenerFollower()

	// Every exit owns built transports and the server's stop hooks, including
	// infrastructure acquired before a later startup failure. OnceFunc joins
	// concurrent stops; stopHooks.run alone can return during another drain.
	var apiShutdowns []func(context.Context) error
	stopAPI := sync.OnceFunc(func() {
		// A drift check in flight asks the plugins that the stop below ends.
		// Every exit runs this function, so the monitor ends first on each one.
		drift.Stop()
		// A start that ends before ze serves never runs its boot record. Every
		// configuration write that waits for the record is refused first, so no
		// SSH session holds the stop below.
		if bootRecord != nil {
			bootRecord.Abandon()
		}
		if len(apiShutdowns) > 0 {
			apiCtx, apiCancel := context.WithTimeout(context.Background(), 3*time.Second)
			for _, shutdown := range apiShutdowns {
				retainCleanupFailure("API shutdown", shutdown(apiCtx))
			}
			apiCancel()
		}
		apiServer.Stop()
		if failure := apiServer.StopFailure(); failure != nil {
			stopFailure = failure
		}
	})
	defer stopAPI()
	// The listener migrator exists before Stage 2 management startup, which hands
	// it the SSH server it builds (setupHubManagement).
	lm := newListenerMigrator()
	defer resetLockoutResolveInputs()
	lm.setResolveInputs(listenerResolveInputs{
		WebEnabled:    webFlagEnabled,
		WebListenAddr: webListenAddr,
		MCPAddr:       mcpAddr,
	})
	// The reload gate judges the looking-glass entries of a config against the
	// store this daemon runs with, also when no looking glass runs.
	lm.setDaemonStore(store != nil)
	lm.setPluginHub(pm)
	lm.setSSHExcluded(excludedBlocks[blockPathSSH])
	lm.setActiveSourceAccess(buildBootHubSourceAccessPolicies(loadResult.Tree, hubListenHost))
	defer clearActiveTelemetryExporter(nil)
	var liveVerify liveVerifyFunc
	setupHubManagement(apiServer, hubManagementConfig{
		ConfigTree: loadResult.Tree,
		ConfigDir:  loadResult.ConfigDir,
		ConfigPath: configPath,
		Store:      store,
		Recorder:   auditLog,
		Mutations:  sessionMutations,
		LiveUsers:  liveAcceptedLocalUsers,
		LiveVerify: func() liveVerifyFunc { return liveVerify },
		LM:         lm,
		Follower:   listenerFollower,
	})
	apiServer.SetProcessSpawner(pm)
	apiServer.Dispatcher().SetAuditRecorder(auditLog)
	registry.SetPluginServer(apiServer)
	// The plugin server implements ze.EventBus via its Emit/Subscribe
	// methods, so internal plugins receive a single namespaced pub/sub
	// handle that is backed by the same fan-out path as plugin-process
	// stream events. This is the replacement for the standalone Bus.
	registry.SetEventBus(apiServer)
	// The resolver registry publishes its records and the router selection on
	// (system-dns, snapshot), and answers a snapshot-request, so a consumer
	// plugin in this process or a forked one reads them from the bus.
	stopDNSPublish := system.ProcessResolvers().PublishOn(apiServer)
	defer stopDNSPublish()
	// The registry's dns-source metrics are created once a metrics registry
	// exists; the hook waits for it when telemetry starts later.
	registry.InjectPluginMetrics("system-dns", system.ProcessResolvers().SetMetrics)

	// Reactor-independent `request shutdown`: a BGP daemon stops via the reactor,
	// but a reactorless daemon (BFD-only, DHCP-only, OSPF-only) needs the command
	// to reach the signal-based teardown at the end of this function. Wired
	// ungated so `request shutdown` works whichever protocols are configured
	// (non-blocking, mirrors monitorStdinEOF).
	//
	// It is wired HERE, beside the server it belongs to, rather than beside the
	// signal.Notify that reads the channel. A plugin can dispatch a command as
	// soon as it handshakes, which is hundreds of milliseconds before startup
	// reaches the teardown block, so a shutdown function wired down there is
	// absent exactly when a fast plugin asks. handleDaemonShutdown
	// (internal/component/plugin/server/system.go) then answers "shutdown not
	// available: no daemon shutdown function configured" and the daemon
	// runs to its test timeout. Measured on test/bfd/bfd-detection-interval.ci,
	// whose fixture answers 60ms after the BFD plugin reports running.
	//
	// stopCh is registered at the top of runYANGConfig, for the same reason
	// taken further (see there). sdk.HostOwnsSignals MUST run before the first
	// plugin: every plugin opens sdk.SignalContext (pkg/plugin/sdk/signal.go),
	// and an in-process plugin that registered SIGTERM itself would cancel on
	// the signal the daemon is still handling.
	// This daemon ends its in-process plugins through the ordered shutdown
	// below, after the reload worker's grace. A plugin that took SIGTERM itself
	// would exit in the same instant and strand a reload still in flight.
	sdk.HostOwnsSignals()
	apiServer.SetShutdownFunc(func() {
		select {
		case stopCh <- requestedStop{}:
		default:
		}
	})
	// Set config loader for SIGHUP reload support.
	// Mirrors the initial-load fallback above: try the blob store first, and
	// if the store is blob-only (e.g., gokrazy read-only root, ze-test tmpfs)
	// fall back to a direct filesystem read. Without this fallback, SIGHUP
	// reload fails with "read file/active/...: file does not exist" on any
	// daemon started with a filesystem path that is not a blob key.
	// loadConfigFromDisk re-reads the config path and parses it. Used as
	// both the plugin server's ConfigLoader (SIGHUP diff + plugin reload)
	// and directly by doReload so subsystems see the freshly loaded tree
	// without depending on the plugin server's internal diff/short-circuit
	// behavior.
	var loadConfigFromDisk pluginserver.ConfigLoader
	var loadBoth func() (map[string]any, *zeconfig.Tree, []zePlugin.PluginConfig, error)
	if configPath != "" && configPath != "-" {
		loadConfigFromDisk, loadBoth = diskConfigLoaders(store, configPath, plugins, startedExternal, coordinator.GetConfigTree, caSource)
		apiServer.SetConfigLoader(loadConfigFromDisk)
		liveVerify = newLiveVerifyHook(apiServer, configPath, plugins, startedExternal, coordinator.GetConfigTree, caSource)
	}

	// apiServer implements ze.EventBus via its Emit/Subscribe methods, so the
	// engine, plugins, and subsystems all share one namespaced pub/sub
	// backbone. The standalone bus in internal/component/bus/ is gone.
	eng := engine.NewEngine(apiServer, configProvider, serverStopsPlugins{PluginManager: pm, stopServer: stopAPI})

	var webPortalServices []webPortalService

	// L2TP / PPPoE (BNG) subsystem construction is gated on ze_l2tp: the
	// register_l2tp.go init sets bngRegister (bng_infra.go), which extracts
	// the l2tp/pppoe parameters and registers each subsystem independently with
	// the engine. A subsystem whose config cannot be parsed or registered stays
	// down and is reported with its fix, while the other and ze keep running.
	// With the tag off the seam stays nil and the schema rejects l2tp/pppoe
	// config at parse, so nothing is silently skipped here.
	if bngRegister != nil {
		portals, bngDown := bngRegister(loadResult.Tree, configTree, configPath, eng)
		for _, down := range bngDown {
			reportServiceNotStarted(slogutil.Logger("bng"), os.Stderr, down)
		}
		webPortalServices = append(webPortalServices, portals...)
	}

	// Install default reactorless restart/reboot unconditionally before
	// eng.Start. If a protocol reactor starts in Stage 3, infraSetup upgrades
	// both actions atomically via SetCapabilityRestartLifecycle.
	apiServer.SetRestartFunc(func() { requestRestartStop(rpc.DrainRestartInPlace) })
	apiServer.SetRebootFunc(func() { requestRebootStop(func() {}) })
	// Install the metrics registry before plugins construct their metric handles;
	// HTTP listeners open after eng.Start once Stage 1 interfaces and VRF devices exist.
	var telemetryHandle *standaloneTelemetry
	if _, hasTelemetry := configTree["telemetry"]; hasTelemetry {
		if st := prepareStandaloneTelemetry(loadResult.Tree, excludedBlocks); st != nil {
			telemetryHandle = st
			if st.closer != nil {
				lm.setPrometheus(st.closer)
			}
			defer st.Close()
		}
	}

	// Start SMART monitoring and bind runtime config commits before eng.Start
	// fires OnAllPluginsReady so plugins running immediately on ready see both.
	startSmartManager(loadResult.Tree)
	defer stopSmartManager()

	// commitReloads holds the store open until every commit-driven reload has
	// returned, and holds the cancel of each one for the stop (reloadGate,
	// main_reload.go). Shutdown closes it below, after the SIGHUP worker, and
	// before Run returns to the store's Close (fenceCommitReloads).
	commitReloads := &sessionMutations.gate
	// signalReloads serializes the signal reloads of this daemon: SIGHUP waits
	// on it, request reload refuses while it is held (main_reload.go).
	signalReloads := &sync.Mutex{}
	reloadCommittedContext := newCommitReloadFunc(apiServer.WaitForStartupComplete, apiServer, eng, configProvider, store, configPath, loadBoth, lm)
	reloadAfterCommitContext := sessionMutations.Reload
	reloadAfterCommit := func() error {
		return reloadAfterCommitContext(context.Background())
	}
	// The empty window starts before runtime binding. It cannot revert until a
	// commit opens it. The runtime MUST retain this window after shutdown
	// withdraws it from new editors. The deferred stop covers an early return.
	confirmWindow := startConfirmWindow(store, configPath, sessionMutations.revertConfirmed)
	defer stopConfirmWindow(confirmWindow)
	if err := sessionMutations.bind(store, configPath, confirmWindow, reloadCommittedContext); err != nil {
		panic("BUG: configuration runtime binding failed: " + err.Error())
	}
	// The request data RPCs act on this store through the same reload. The
	// deferred clear runs before the store closes, so no RPC reaches a closed one.
	// The managed clients this hub serves are published once the managed
	// server starts, below.
	var dataTarget *storagecli.DataRPCTarget
	if store != nil {
		dataTarget = &storagecli.DataRPCTarget{
			Store: store, ConfigPath: configPath, Reload: reloadAfterCommitContext, Window: daemonConfirmWindow.Load,
			RestoreWithInputs: newLiveFilterRestoreFunc(apiServer, store, configPath, plugins, startedExternal, sessionMutations, signalReloads, caSource),
		}
		storagecli.InstallDataRPC(dataTarget)
		defer storagecli.InstallDataRPC(nil)
	}
	commandregistry.SetRuntimeConfigCommit(func(path string, expected, content []byte) error {
		return commitRuntimeConfig(store, confirm.WriteChange, configPath, path, expected, content, reloadAfterCommit, daemonConfirmWindow.Load())
	})
	defer commandregistry.SetRuntimeConfigCommit(nil)

	// Enable runtime contention sampling and the execution flight recorder
	// before eng.Start so startup panics, slow plugin deliveries, and early
	// RPC requests observe an active recorder without racing daemon startup.
	// Operators can disable the flight recorder via environment { flight-recorder
	// false; } or ze.flight-recorder=false to avoid runtime/trace overhead.
	runtime.SetMutexProfileFraction(10)
	flightrec.SetBlockProfileRate(100_000)
	if flightRecorderEnabled() {
		if err := flightrec.Start(); err != nil {
			slogutil.Logger("daemon").Warn("flight recorder did not start",
				"error", err, "code", diagnostic.CodeDoctorInternalDefect)
		} else {
			defer flightrec.Stop()
		}
	}
	watchdog.Start()
	defer watchdog.Stop()
	startDriftMonitor(loadResult.Tree) // stopAPI stops it

	startCtx := context.Background()
	// Engine.Start joins this complete plugin startup before it starts any
	// registered subsystem. Each handshake wait owns its stage/progress bound;
	// a competing fixed deadline here must not truncate declared initialization.
	if err := pm.SetStartupRunner(func(ctx context.Context) error {
		if err := apiServer.StartWithContext(ctx); err != nil {
			return pluginStartupFailure{err: err}
		}
		if err := apiServer.WaitForStartupComplete(ctx); err != nil {
			stopAPI()
			return pluginStartupFailure{err: err}
		}
		return nil
	}); err != nil {
		refusal := opererr.Wrap(err, "plugin startup initialization could not be registered",
			"the startup runner must be bound once before plugins start; inspect the recorded cause before retrying startup",
			zeDoctorCommand)
		fmt.Fprintln(os.Stderr, "startup failed:", refusal)
		logStartupFailure("preparing plugin startup", refusal)
		return 1
	}
	// A subsystem registers its commands at init and answers them only once it
	// has started, which is after the plugin startup above. The plugins are
	// therefore told that everything is ready (OnAllPluginsReady) only when
	// Engine.Start has started its last subsystem: the server holds that
	// callback and the Engine releases it.
	if err := announceReadyAfterSubsystems(apiServer, eng); err != nil {
		refusal := opererr.Wrap(err, "the plugins' ready callback could not be bound to the end of startup",
			"it must be held once before plugins start and released once by the engine; inspect the recorded cause before retrying startup",
			zeDoctorCommand)
		fmt.Fprintln(os.Stderr, "startup failed:", refusal)
		logStartupFailure("preparing plugin startup", refusal)
		return 1
	}
	// Give the shared resolver its configured and learned upstreams in memory
	// before plugins start, without reading or writing resolv.conf. Hold any
	// file writes until the engine starts and the PID exists.
	resolverErr := system.ProcessResolvers().Prepare(sc.NameServers, sc.DNSSource)
	if err := eng.Start(startCtx); err != nil {
		// An error that a plugin answered is a verdict on a pushed text. A plugin
		// that dies or does not answer gives none, and the start ends with exit 1.
		if _, refused := errors.AsType[*rpc.RPCCallError](err); refused {
			refusePushed(err)
		}
		if localCAIssuerRefused(err) {
			return refuseBootLocalCA(err)
		}
		if caErr != nil && errors.Is(err, caErr) {
			return refuseBootLocalCA(err)
		}
		// The plugin server's own startup error is printed as it answered it,
		// without the engine's call-path prefixes (pluginStartupFailure).
		if pluginFailure, ok := errors.AsType[pluginStartupFailure](err); ok {
			printPluginStartupFailure(pluginFailure.err)
			logStartupFailure("starting engine", err)
			return 1
		}
		fmt.Fprintf(os.Stderr, "error starting engine: %v\n", err)
		logStartupFailure("starting engine", err)
		return 1
	}

	// Write PID file post-drop so both creation and shutdown removal run under
	// the daemon user; unwritable directories fail closed with operator guidance.
	pidPath, pidErr := writePIDFile()
	if pidErr != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", pidErr)
		logStartupFailure("write pid file", pidErr)
		stopAPI()
		retainCleanupFailure("engine shutdown", stopEngineBounded(eng))
		return 1
	}
	defer removePIDFile(pidPath)

	// Command dispatchers for user surfaces (use plugin server, not reactor
	// directly). Each is the unified plugin.CommandDispatcher with fixed audit
	// surface attribution; text surfaces flatten via plugin.CommandDispatcher.JSON.
	webDispatch := serverDispatcher(apiServer, audit.Web)
	mcpDispatch := serverDispatcher(apiServer, audit.MCP)
	cliDispatch := serverDispatcher(apiServer, audit.CLI)

	if resolverErr == nil {
		resolverErr = system.ProcessResolvers().Configure(sc.ResolvConfPath, sc.NameServers, sc.DNSSource)
	}
	if resolverErr != nil {
		slogutil.Logger("daemon").Warn("DNS resolver configuration failed", "code", "doctor-write-destination", "path", sc.ResolvConfPath, "err", resolverErr)
	}

	applyHostTuning(&sc)
	// Boot effects a plugin registered (crash capture's kernel record harvest):
	// once, at daemon start, never on a reload. They take the config text
	// this boot already read: a "-" source is a stdin nobody can read twice.
	registry.RunBootEffects(configPath, data)
	startTrendMonitor()
	defer stopTrendMonitor()
	applyConsole(&sc)
	applyKernelHostname(loadResult.Tree)
	applyConntrack(&sc, apiServer)
	setIdentityStore(store)
	setUpdateConfigAuthority(store, configPath, loadResult.ConfigDir, plugins)
	startUpdateChecker(&sc)
	defer stopBackend()
	startArchiveGeneration(loadResult.Tree, configPath, store, apiServer, data, loadResult.ExcludedBlocks)
	defer stopArchiveScheduler()

	if apiCfgOK {

		// Report the active auth mode. With no user and no token there is none,
		// and the guard below opens no API listener and says how to add one.
		switch {
		case len(bootUsers) > 0:
			fmt.Fprintf(os.Stderr, "API auth mode: per-user (%d users)\n", len(bootUsers))
		case apiCfg.Token != "":
			fmt.Fprintln(os.Stderr, "API auth mode: single-token (shared bearer)")
		}
	}

	// Boot-time management-listener exposure guard (mgmt_guard.go): one
	// fail-closed check that filters out any management listener without
	// authentication, on loopback too, and any non-loopback one without TLS
	// where required, reporting each breach via reportServiceNotStarted while safe addresses
	// and other services keep running. A surface whose feature-gate is
	// compiled out never declares (it cannot bind).
	webFactoryOn := serviceFactoryRegistered("web")
	mcpFactoryOn := serviceFactoryRegistered("mcp")
	// A secure web listener carries auth middleware (and its own no-users
	// fail-closed disable), so only the insecure path is unauthenticated. MCP
	// auth mirrors the server's effective-mode precedence (see
	// mcpListenerAuthenticated): with neither an auth-mode nor a secret it has no
	// credential to check, and it does not open.
	webAuthed := !insecureWeb
	mcpAuthed := mcpListenerAuthenticated(mcpCfgOK, mcpCfg.AuthMode, mcpToken)
	apiAuthed := len(bootUsers) > 0 || apiCfg.Token != ""

	// Apply the web default BEFORE declaring, so the guard evaluates the address
	// that will actually be bound rather than an empty slice it iterates zero
	// times. buildWebService applies the same fallback.
	webAddrs = resolveWebListeners(webEnabled, webAddrs)

	// Run the existing precise MCP semantic checks on the boot path too:
	// bind-remote without auth, auth-mode secret without a secret, a half TLS
	// pair. They catch config-level inconsistencies that the exposure guard alone
	// does not find, and `ze config validate` prints the same causes.
	// Exposure itself (a listener without authentication, or a non-loopback one
	// without TLS) is the guard's, through mcpMgmtListener below.
	//
	// The gate is the listener that binds, not the block that exists.
	// ExtractMCPSettings returns a config for any environment.mcp block. Without
	// the address check, a dormant block is reported over an inconsistency that
	// harms nobody. A dormant block is one with enabled false, where MCP never
	// starts.
	//
	// An inconsistent block leaves MCP down and ze running, reported with its
	// fix. It is judged before MCP declares its listener to the guard, so the
	// guard and the factory both see an MCP this start does not build: the
	// factory skips on an empty address list.
	if mcpFactoryOn && mcpCfgOK && len(mcpAddrs) > 0 {
		if err := mcpCfg.Validate(); err != nil {
			reportServiceNotStarted(slogutil.Logger("mcp"), os.Stderr,
				notStarted(serviceNameMCP, mcpUnservable(configPath, err)))
			mcpAddrs = nil
			mcpEndpoints = nil
		}
	}

	if webFactoryOn && webEnabled {
		allowed, down := filterMgmtListener(mgmtListener{
			service:        "web (insecure)",
			addrs:          webAddrs,
			authenticated:  webAuthed,
			openOnLoopback: true,
			remedy:         "bind ze.web.listen to 127.0.0.1/::1, or drop ze.web.insecure and configure users",
		})
		reportMgmtRefusals(slogutil.Logger("web"), os.Stderr, down)
		webAddrs = allowed
		webEndpoints = filterEndpointsByAllowed(webEndpoints, allowed)
		if len(webAddrs) == 0 {
			webEnabled = false
		}
	}
	// Filtered only when MCP will actually bind: buildMCPService skips on an
	// empty address list, and a declaration that binds nothing must not reach
	// the guard's no-addresses refusal. MCP's declaration (mcpMgmtListener,
	// from zeconfig.MCPExposure) requires authentication everywhere and TLS off
	// loopback, the same rule as gNMI's.
	if mcpFactoryOn && len(mcpAddrs) > 0 {
		allowed, down := filterMgmtListener(mcpMgmtListener(mcpAddrs, mcpCfgOK, mcpCfg, mcpToken))
		reportMgmtRefusals(slogutil.Logger("mcp"), os.Stderr, down)
		mcpAddrs = allowed
		mcpEndpoints = filterEndpointsByAllowed(mcpEndpoints, allowed)
	}
	gnmiAllowed := !excludedBlocks[blockPathGNMI]
	var gnmiSourceAccess *sourceaccess.Policy
	var gnmiEndpoints []vrfnet.Endpoint
	if gnmiBuild != nil && gnmiAllowed {
		if gnmiCfg, gnmiEnabled := zeconfig.ResolveGNMIConfig(loadResult.Tree); gnmiEnabled {
			var resolveErr error
			gnmiEndpoints, resolveErr = resolveServiceListeners(svcGNMI, loadResult.Tree, listenerResolveInputs{
				ExcludedBlocks: excludedBlocks,
				Logger:         slogutil.Logger("gnmi"),
			})
			if resolveErr != nil {
				reportServiceNotStarted(slogutil.Logger("gnmi"), os.Stderr, notStarted(serviceNameGNMI, asOperErr(resolveErr, serviceNameGNMI)))
				gnmiAllowed = false
			} else if len(gnmiEndpoints) == 0 {
				gnmiAllowed = false
			} else if modeRefusals := gnmiCfg.ModeRefusals(); len(modeRefusals) > 0 {
				reportServiceNotStarted(slogutil.Logger("gnmi"), os.Stderr, notStarted(serviceNameGNMI, modeRefusals[0]))
				gnmiAllowed = false
			} else if policy, policyErr := sourceaccess.Build("environment gnmi", gnmiCfg.AllowFrom, gnmiCfg.DenyFrom, zeconfig.PolicyLookup(loadResult.Tree)); policyErr != nil {
				reportServiceNotStarted(slogutil.Logger("gnmi"), os.Stderr,
					notStarted(serviceNameGNMI, blockUnservable(serviceNameGNMI, "environment gnmi", configPath, policyErr)))
				gnmiAllowed = false
			} else {
				gnmiSourceAccess = policy
				tlsSet := tlsPathsConfigured(gnmiCfg.TLS.Cert, gnmiCfg.TLS.Key)
				decl := mgmtListenerFor(zeconfig.GNMIExposure(endpointAddrs(gnmiEndpoints), zeconfig.GNMIAuthModeAuthenticates(gnmiCfg.EffectiveAuthMode()), tlsSet))
				allowed, down := filterMgmtListener(decl)
				reportMgmtRefusals(slogutil.Logger("gnmi"), os.Stderr, down)
				gnmiEndpoints = filterEndpointsByAllowed(gnmiEndpoints, allowed)
				if len(gnmiEndpoints) == 0 {
					gnmiAllowed = false
				}
			}
		}
	}
	if apiCfgOK && (restBuild != nil || grpcBuild != nil) {
		apiAddrs := apiGuardAddrs(apiCfg)
		// Same reason as MCP: restBuildImpl/grpcBuildImpl return an empty handle
		// when their endpoint list is empty, so an empty declaration binds
		// nothing and must not trip the no-addresses refusal.
		if len(apiAddrs) > 0 {
			allowed, down := filterMgmtListener(mgmtListener{
				service:       "API",
				addrs:         apiAddrs,
				authenticated: apiAuthed,
				remedy:        api.CredentialFix,
			})
			reportMgmtRefusals(slogutil.Logger("api"), os.Stderr, down)
			apiCfg, apiCfgOK = filterAPIConfig(apiCfg, allowed)
		}
	}

	// Hand the guard's classification to the listener migrator, BEFORE any
	// server handle is installed on it. The reload guard reads authAtBoot, and
	// every commit path below (the SSH config owner, the web config owner,
	// apiServer.SetFullReloadFunc, wireManagedCommit) is wired into a live
	// surface as its server is built. Classifying after those would leave a
	// window in which the migrator holds a handle with no record for it, and an
	// unknown service is the PERMISSIVE branch of checkReloadExposure: a web
	// migration to a non-loopback address would pass unauthenticated. Nothing
	// else backstops web, which carries no loopback rule of its own.
	//
	// A surface the daemon never builds is handled at RELOAD time instead, in
	// resolveAuthIntents, which needs no startup ordering to be correct.
	//
	// gNMI is deliberately absent from this map though filterMgmtListener
	// classifies it above: every running gNMI server enforces authentication
	// and non-loopback TLS itself inside Reconfigure (checkGNMIListenAddrs),
	// and checkGNMIAuthReload prevents changing auth-mode, secret, or TLS paths
	// while running.
	markMgmtAuth(lm, map[string]bool{
		svcWeb:  webAuthed,
		svcMCP:  mcpAuthed,
		svcREST: apiAuthed,
		svcGRPC: apiAuthed,
	})

	// Resolve reload authentication with startup precedence. A surface that
	// cannot apply a changed setting rejects it before listener migration.
	registerMgmtAuthReloaders(lm, &mgmtAuthInputs{
		webFollowsConfig:  webAuthFollowsConfig,
		mcpTokenBase:      mcpTokenBase,
		mcpConfigBase:     mcpCfg,
		mcpEnabledAtBoot:  mcpListenOK,
		mcpFollowsConfig:  mcpFollowsConfig,
		apiTokenEnv:       apiTokenEnv,
		apiCandidateUsers: resolveCandidateUsers,
	})

	// REST/gRPC API listen config and users were resolved above (before the
	// management-listener guard); apiCfg, apiCfgOK, and bootUsers are reused here.
	// `request reload` reloads the file the operator wrote, as SIGHUP does, so
	// it shares the SIGHUP implementation and the daemon's reloads mutex.
	apiServer.SetFullReloadFunc(newRequestReloadFunc(commitReloads, signalReloads, apiServer.WaitForStartupComplete, gnmiReloadNotify, apiServer, eng, configProvider, store, configPath, loadBoth, lm))
	managedCtx, managedCancel := context.WithCancel(context.Background())
	defer managedCancel()
	// A managed start owns a hub client for its whole life, whether or not its
	// configuration names a hub now. The owner builds each client it starts
	// from the configuration of that moment, and wires that client's commit of
	// a hub push to this daemon's reload. The server above shares managedCtx
	// with nothing of the client: the owner cancels a context of its own.
	var clientOwner *managedClientOwner
	if buildClient != nil {
		managed.ReportRelayProfile(loadResult.Tree)
		if store != nil {
			clientOwner = newManagedClientOwner(buildClient, func(client *managed.ClientConfig) {
				wireManagedCommit(client, store, configPath, reloadAfterCommit, auditLog, daemonConfirmWindow.Load)
				wireManagedRelay(client, apiServer)
				client.SampleCollector = func(ctx context.Context, now time.Time) (fleet.SampleReport, error) {
					return managedhub.CollectFleetSampleReport(ctx, apiServer, now)
				}
			})
		}
	}
	if apiCfgOK {
		// bootUsers and the auth-mode report were resolved above; the boot-time
		// management-listener guard has already filtered out any API listener
		// without authentication (the former apiHasNonLoopback inline
		// refusal is folded into the single shared classifier).

		// Build REST and gRPC through their compile-out seams (service_rest.go /
		// service_grpc.go). Each transport is independently gated (ze_rest /
		// ze_grpc); with a transport off its hook is nil and it is skipped. The
		// config resolution above and the shared engine/sessions stay always-on.
		if restBuild != nil || grpcBuild != nil {
			apiIn := &apiBuildInputs{
				Config:           apiCfg,
				Server:           apiServer,
				Store:            store,
				ConfigPath:       configPath,
				Follower:         listenerFollower,
				Authentication:   liveAcceptedAPIAuthentication,
				ReloadHook:       reloadAfterCommit,
				ReloadOriginHook: newReloadWithOriginFunc(sessionMutations),
				VerifyHook:       newAPILiveVerifyHook(liveVerify),
				Recorder:         auditLog,
				RESTSourceAccess: restSourceAccess,
				GRPCSourceAccess: grpcSourceAccess,
			}
			shared := buildAPIShared(apiIn)
			if restBuild != nil {
				// A transport that cannot be built stays down and is reported
				// with its fix; the other transport and ze keep running.
				h, apiErr := restBuild(apiIn, shared)
				if apiErr != nil {
					reportServiceNotStarted(slogutil.Logger("api"), os.Stderr,
						notStarted(serviceNameREST, buildFailed(serviceNameREST, "environment api-server rest", apiErr)))
				}
				if apiErr == nil && h.Server != nil {
					lm.setREST(h.Server)
					apiShutdowns = append(apiShutdowns, h.Shutdown)
				}
			}
			if grpcBuild != nil {
				h, apiErr := grpcBuild(apiIn, shared)
				if apiErr != nil {
					reportServiceNotStarted(slogutil.Logger("api"), os.Stderr,
						notStarted(serviceNameGRPC, buildFailed(serviceNameGRPC, "environment api-server grpc", apiErr)))
				}
				if apiErr == nil && h.Server != nil {
					lm.setGRPC(h.Server)
					apiShutdowns = append(apiShutdowns, h.Shutdown)
				}
			}
		}
	}

	// Publish the boot-time parsed configuration tree so gNMI reads the latest
	// accepted tree across commits and SIGHUP reloads.
	storeAcceptedConfigTree(loadResult.Tree)

	// Open the Prometheus HTTP listeners now that Stage 1 interfaces and VRF
	// devices exist, and attach the exporter to listenerMigrator for live reloads.
	if telemetryHandle != nil && telemetryHandle.closer == nil {
		if bindErr := telemetryHandle.StartListeners(vrffollow.WithWait(context.Background()), loadResult.Tree, listenerFollower, excludedBlocks); bindErr != nil {
			reportStartBindFailure(slogutil.Logger("telemetry.prometheus"), os.Stderr, serviceNamePrometheus, sourcePathPrometheus, loadResult.Tree, bindErr)
		} else if telemetryHandle.closer != nil {
			lm.setPrometheus(telemetryHandle.closer)
		}
	}

	// Start gNMI through the compile-out seam (gnmi_infra.go). When ze_gnmi is
	// absent, gnmiBuild is nil and gNMI is skipped without naming the package.
	var gnmiSrv gnmiServer
	if gnmiBuild != nil && gnmiAllowed {
		gnmiSrv = gnmiBuild(&gnmiBuildInputs{
			Tree:              loadResult.Tree,
			TreeFn:            liveAcceptedConfigTree,
			Store:             store,
			ConfigPath:        configPath,
			Endpoints:         gnmiEndpoints,
			Follower:          listenerFollower,
			ReloadAfterCommit: reloadAfterCommit,
			ReloadWithOrigin:  newReloadWithOriginFunc(sessionMutations),
			Recorder:          auditLog,
			SourceAccess:      gnmiSourceAccess,
		})
		if gnmiSrv != nil {
			gnmiBootCfg, _ := zeconfig.ResolveGNMIConfig(loadResult.Tree)
			_, gnmiConfigEnabled := zeconfig.ExtractGNMIConfig(loadResult.Tree)
			lm.setGNMIAuthBase(gnmiBootCfg, !env.IsEnabled("ze.gnmi.enabled"), gnmiConfigEnabled)
			lm.setGNMI(gnmiSrv)
		}
	}

	// Signal handling (SIGINT and SIGTERM for shutdown, SIGHUP for config
	// reload) is registered where stopCh and hupCh are created, far above, before the first
	// plugin starts and takes the process signal disposition with it.

	// SIGHUP reload worker: re-reads config from disk, auto-loads/stops plugins,
	// refreshes the shared ConfigProvider, then notifies every registered
	// subsystem so it can hot-apply diff-able knobs.
	reloadCh := make(chan os.Signal, 1)
	// reloadDone lets the shutdown below wait for a reload still running when the
	// daemon is asked to stop, so its verdict is not lost with the process
	// (awaitReloadWorker, main_reload.go).
	reloadDone := make(chan struct{})
	// Every use of reloadCancel is a daemon stop, so it cancels with the
	// shutdown cause: a reload it interrupts stands down without a rollback,
	// and one already rolling back stops waiting for a silent plugin and
	// restarts none (transaction.ErrShutdown). A plain cancel would read as an
	// ordinary caller deadline, which a rollback deliberately outlives.
	reloadCtx, endReloads := transaction.WithShutdownScope(context.Background())
	reloadCancel := func() { endReloads(transaction.ErrShutdown) }
	defer reloadCancel()
	go handleSIGHUPReload(reloadCtx, reloadCh, reloadDone, signalReloads, apiServer, eng, configProvider, store, configPath, loadBoth, lm, auditLog)

	if stdinOpen {
		go monitorStdinEOF(stopCh)
	}

	fmt.Printf("Starting ze with config: %s\n", configPath)

	// Read the answer of the plugin startup before the services bind and before
	// signaling readiness. The test infrastructure polls ze.ready.file. The wait
	// itself ended inside eng.Start, which joins the startup through the runner
	// above, so this call returns at once and needs no limit.
	if err := apiServer.WaitForStartupComplete(context.Background()); err != nil {
		printPluginStartupFailure(err)
		logStartupFailure("plugin startup", err)
		reloadCancel()
		close(reloadCh)
		<-reloadDone
		if gnmiSrv != nil {
			gnmiSrv.Stop()
		}
		stopAPI()
		retainCleanupFailure("engine shutdown", stopEngineBounded(eng))
		return 1
	}

	// Build optional, compile-out-able services through the construction
	// registry after plugin startup completes and the dispatcher command registry
	// freezes. A plugin startup failure returns before these factories can bind
	// their listeners. With a feature's ze_<feature> tag off, its factory is not
	// registered and the service is silently skipped. Looking-glass (ze_lg) is
	// the pilot; its listeners (lgConfig) are resolved above.
	builtServices := buildServices(&serviceDeps{
		Store:           store,
		ConfigPath:      configPath,
		ConfigTree:      loadResult.Tree,
		Resolvers:       resolvers,
		Follower:        listenerFollower,
		Dispatch:        webDispatch,
		LineResolver:    apiServer.Dispatcher().LineResolver(),
		Streams:         zePlugin.CommandStreamHandlers{Dispatch: serverStreamDispatcher(apiServer), Admit: serverStreamAdmission(apiServer)},
		LGListeners:     lgConfig.listeners,
		LGAuthMode:      lgConfig.authMode,
		LGSecret:        lgConfig.secret,
		LGCertificate:   lgCertificate,
		LGNextHopRanges: lgNextHopRanges,
		LGSourceAccess:  lgConfig.sourceAccess,
		WebEnabled:      webEnabled,
		WebAddrs:        webAddrs,
		WebEndpoints:    webEndpoints,
		InsecureWeb:     insecureWeb,
		WebCertificate:  webCertificate,
		WebSourceAccess: webPlan.sourceAccess,
		Authorizer:      liveAAABundleAuthorizer{},
		Recorder:        auditLog,
		ConfigOwner:     sessionMutations,
		// The zefs break-glass account is read once above. The accepted merged
		// generation is the authentication source; a reload candidate in
		// ConfigProvider cannot invalidate a session or admit a login before the
		// transaction commits.
		PowerUsers:         zefsAuthUsers,
		LocalUsersLive:     liveAcceptedLocalUsers,
		EventRing:          apiServer.EventRing(),
		WebPortalServices:  webPortalServices,
		WebArgumentTree:    apiServer.WithArgCompletion,
		OperationalCommand: serverOperationalCommand(apiServer),
		WebLiveVerify:      liveVerify,
		// MCP is built through the registry (service_mcp.go, //go:build ze_mcp)
		// like web/lg. The listen/token/config resolution stays always-on here
		// (plain values); the gated factory converts them into zemcp types. With
		// ze_mcp off no factory consumes these fields and the mcp package is not
		// linked.
		MCP: &mcpServiceDeps{
			Addrs:            mcpAddrs,
			Endpoints:        mcpEndpoints,
			Secret:           mcpToken,
			Config:           mcpCfg,
			ConfigOK:         mcpCfgOK,
			Dispatch:         mcpDispatch,
			Commands:         commandMetaSource(apiServer),
			Recorder:         auditLog,
			LoginServiceGate: checkAcceptedLocalLoginService,
			SourceAccess:     mcpPlan.sourceAccess,
		},
	})
	for _, svc := range builtServices {
		registerBuiltService(lm, svc)
	}
	if len(builtServices) > 0 {
		defer func() {
			shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer shutdownCancel()
			for _, svc := range builtServices {
				retainCleanupFailure(svc.Name()+" shutdown", svc.Shutdown(shutdownCtx))
			}
		}()
	}

	// Start the device registry on the daemon's store before signaling ready,
	// including when it has no clients. Only serving blocks need a listener
	// and certificate. A live config restore uses this server to find a served
	// client, and live reloads update its listeners and certificate through lm.
	managedSourceAccess, managedPolicyErr := sourceaccess.Build("bus hub", hubConfig.AllowFrom, hubConfig.DenyFrom, zeconfig.PolicyLookup(loadResult.Tree))
	var managedServer *managedhub.ManagedServer
	if managedPolicyErr != nil {
		managedServerStartupFailed(blockUnservable("managed config server", "bus hub", configPath, managedPolicyErr))
	} else {
		managedServer = startManagedServerWithSourceAccess(managedCtx, store, &hubConfig, authority, caErr, managedSourceAccess)
	}
	if managedServer != nil {
		// The hub MUST join this server before returning the borrowed store.
		defer managedServer.Stop()
		lm.setManaged(managedServer)
		defer lm.setManaged(nil)
		if dataTarget != nil {
			serving := *dataTarget
			serving.ServesClient = managedServer.Serves
			storagecli.InstallDataRPC(&serving)
		}
		// The divergence commands act on the held copies this server keeps.
		// Deferred after Stop, so the target is withdrawn before the server
		// stops and before the store is returned.
		managed.InstallDivergenceTarget(&managed.DivergenceTarget{
			Store:               store,
			ServesClient:        managedServer.Serves,
			NotifyConfigChanged: managedServer.NotifyConfigChanged,
			RecordAudit:         managedServer.RecordAudit,
		})
		defer managed.InstallDivergenceTarget(nil)
	}

	writeReadyFile()

	// Record the boot configuration (see DeferBootRecord above), now that ze
	// serves. The record holds the store's configuration lock across its
	// syncs, so every other configuration write waits for them, and so does a
	// read of a blob store; a tree or memory read and a runtime-state write do
	// not. Started before the plugin wait, when every store read still waited
	// for that lock, it made
	// bgp's Stage 2 read of its Graceful Restart marker wait on a slow disk
	// until the startup barrier, which allows only a few seconds with no plugin
	// progress, failed the start. A config write of the bound name
	// that arrives earlier (a SIGHUP during startup) waits for the record here.
	if pushed != nil {
		pushed.MarkServed()
	}
	if bootRecord != nil {
		bootRecord.Start(func(view storage.Storage) error {
			if pushed != nil {
				return pushed.Record(view, configPath, data)
			}
			return recordBootConfig(view, configPath, data)
		})
	}

	if clientOwner != nil {
		// Cancellation alone cannot end a callback already inside storage.
		// The hub MUST join the complete runner, including pre-reload writes,
		// before it returns the borrowed store. The deferred calls run in
		// reverse: the fleet commands lose their target first, then the owner
		// ends its client and refuses every later start.
		defer lastRelayGrant.Store(nil)
		defer clientOwner.shutdown()
		clientOwner.initGrant(loadResult.Tree)
		activeClientOwner.Store(clientOwner)
		defer activeClientOwner.Store(nil)
		managed.InstallFleetTarget(clientOwner.target())
		defer managed.InstallFleetTarget(nil)
		clientOwner.startAtBoot()
	}

	if cliAttach {
		fmt.Println("Ze running. Type 'exit' or Ctrl+D to detach CLI (daemon keeps running).")
	} else {
		fmt.Println("Ze running. Press Ctrl+C to stop.")
	}

	if cliAttach {
		editor := attachedConsoleEditorWithHooks(store, configPath, reloadAfterCommit, newReloadWithOriginFunc(sessionMutations), liveVerify)
		if editor != nil {
			editor.SetRunningPasswordSource(coordinator.GetConfigTree)
		}
		zecli.RunAttached(attachedCLIExecutor(cliDispatch), editor, serverOperationalCommand(apiServer))
		fmt.Println("CLI detached. Press Ctrl+C to stop daemon.")
	}

	// Wait for either a signal or an explicit server shutdown request.
	// Server.Wait reports the request so this loop can call Server.Stop.
	// A reload can remove every plugin without ending this daemon lifecycle.
	doneCh := make(chan struct{})
	go waitForServerDone(apiServer, doneCh)
	stopSig := waitLoop(stopCh, hupCh, reloadCh, doneCh, func(sig os.Signal) { announceSignal(apiServer, sig) })
	// The stop is under way from here, whatever started it. Marking it now,
	// before the fence and the drain, means a fatal plugin that exits while
	// the stop runs is read as an effect of the stop, never as its cause
	// (stopUnderWay), so an operator's clean stop still exits 0.
	apiServer.SignalShutdownRequested()
	// The stop starts here: the drain ceiling is counted from this instant,
	// so the config fence below spends from it.
	stopStart := time.Now()

	// A signal during the stop follows the signal state table (stopSignals,
	// drain.go): before the drain has finished it skips the drain (fence) or
	// aborts it (drain) and the ordered teardown continues; after that it
	// forces exit 1, because teardown stops plugins, gNMI, the API servers and
	// the reactor, each with its own grace period, and a wedged component can
	// hold the process past the point an operator is willing to wait.
	//
	// It gets its OWN channel rather than reusing stopCh, because
	// apiServer.SetShutdownFunc sends requestedStop{} into stopCh on every
	// `request shutdown`, and that value is not an operator's signal: after
	// `request shutdown` the operator's first OS signal is the one counted.
	// Sharing the channel also made a config-reload SIGHUP arriving
	// mid-shutdown kill the daemon with exit 1. Notify only what an operator
	// means as "stop waiting".
	// Lifecycle goroutine, not a hot path.
	forceCh = make(chan os.Signal, 1)
	signal.Notify(forceCh, syscall.SIGINT, syscall.SIGTERM)
	signals := newStopSignals(stopForceExit)
	go signals.run(forceCh)

	// The stop signal is announced only now, with forceCh registered: the
	// announce writes to every `signal` subscriber, and an operator's second
	// signal must still reach stopSignals while it does.
	announceSignal(apiServer, stopSig)

	close(reloadCh)
	awaitReloadWorker(reloadDone, reloadShutdownGrace, reloadCancel)
	// A window still open stays recorded for the next start; a revert in
	// flight reloads, so the window stops before the reloads close. A
	// commit-driven reload still running here would promote its candidate
	// into a store the caller closes when Run returns: wait for it, and stand
	// it down with the shutdown cause when it outlives the grace, as the
	// SIGHUP worker above.
	fenceCommitReloads(confirmWindow, commitReloads, reloadShutdownGrace)

	// Stop the managed hub client and server while apiServer and plugin
	// dispatch are still up so in-flight relayed commands finish cleanly and
	// hub state (audit, metric history, alarms) flushes before engine stop or
	// host reboot. Deferred backstops remain for early startup returns.
	if clientOwner != nil {
		activeClientOwner.Store(nil)
		managed.InstallFleetTarget(nil)
		clientOwner.shutdown()
	}
	if managedServer != nil {
		managed.InstallDivergenceTarget(nil)
		lm.setManaged(nil)
		managedServer.Stop()
	}

	// The drain can withdraw routes, and a drift check beside it would report
	// that as a fault.
	drift.Stop()

	// The drain runs while every plugin connection, the reactor and
	// management are still up, and after config is fenced. BeginDrain runs
	// even when a signal skipped the drain, because it also ends respawning:
	// the stop is terminal from here.
	runStopDrain(stopStart, apiServer.BeginDrain(), stopDrainInput(), signals)
	signals.enterTeardown()

	// MCP shuts down through the construction registry's builtServices defer
	// (like web/lg), so it is not stopped explicitly here.

	if gnmiSrv != nil {
		gnmiSrv.Stop()
	}

	stopAPI()

	// The engine's grace starts after apiServer.Stop returns: created before
	// it, the context lost up to the server's own two grace periods and
	// often reached eng.Stop already spent.
	retainCleanupFailure("engine shutdown", stopEngineBounded(eng))

	// The record starts once ze serves; on a slow disk a stop soon after can
	// arrive before it lands, and "Ze stopped." must not be printed over it.
	awaitBootRecordAtStop(bootRecord, os.Stdout)
	fmt.Println("Ze stopped.")

	if rebootRequested.Load() {
		fmt.Println("Initiating system reboot...")
		if err := rebootHost(); err != nil {
			fmt.Fprintf(os.Stderr, "warning: %v\n", err)
		}
	}

	// The first defer judges every cleanup owner, including a fatal plugin
	// cause retained by stopAPI and service owners finishing after this return.
	if cause := stopRestartCause.Load(); cause != nil {
		if *cause == rpc.DrainRestartInPlace {
			return rpc.DaemonRestartExitStatus
		}
	}
	return 0
}

// stopEngineBounded stops the engine under a bounded grace period matching
// normal shutdown so startup failure exits never block indefinitely on a hung
// subsystem or plugin stop.
func stopEngineBounded(eng *engine.Engine) error {
	stopCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	return eng.Stop(stopCtx)
}

// waitForServerDone blocks until the plugin server's Wait returns, then closes doneCh.
// Lifecycle goroutine (one-time, not hot path): bridges Server.Wait to a select channel.
func waitForServerDone(s *pluginserver.Server, doneCh chan struct{}) {
	_ = s.Wait(context.Background())
	close(doneCh)
}

// waitLoop dispatches signals: a SIGHUP from hupCh to reloadCh, and any signal
// from stopCh returns it so the caller shuts down. It also returns, with nil,
// when doneCh closes (server exit); a nil doneCh never fires. A SIGHUP goes to
// announce first (announceSignal), so a process told of it reads the line
// before the reload it causes. The stop signal is not announced here: the
// caller announces it once forceCh is registered, so a second signal during
// the announce still reaches stopSignals.
//
// It MUST NOT block on reloadCh, because it is the only reader of stopCh: a loop
// parked on a full reloadCh reads no SIGTERM until the reload worker takes the
// queued SIGHUP, which a wedged or slow reload delays by up to its 30s timeout
// per queued signal. A SIGHUP that finds one already queued is coalesced into
// it: the queued reload reads the config source when it runs
// (handleSIGHUPReload), so it applies every edit the dropped signal announced.
func waitLoop(stopCh, hupCh <-chan os.Signal, reloadCh chan<- os.Signal, doneCh <-chan struct{}, announce func(os.Signal)) os.Signal {
	for {
		select {
		case sig := <-stopCh:
			return sig
		case sig := <-hupCh:
			announce(sig)
			select {
			case reloadCh <- sig:
			default: // A reload is already queued and covers this signal.
			}
		case <-doneCh:
			return nil
		}
	}
}

// flightRecorderEnabled reports whether hub startup should start Go's execution
// flight recorder. The default is true; setting environment { flight-recorder
// false; } or ze.flight-recorder=false disables it.
func flightRecorderEnabled() bool {
	return env.GetBool("ze.flight-recorder", true)
}

func (st *standaloneTelemetry) Close() {
	if st.closer != nil {
		clearActiveTelemetryExporter(st.closer)
		_ = st.closer.Close()
	}
}
