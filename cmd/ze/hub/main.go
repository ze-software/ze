// Design: docs/architecture/hub-architecture.md -- hub CLI entry point
// Design: docs/architecture/resolve.md -- startup DNS Prepare before plugins start
// Detail: service_mcp.go -- MCP server factory (//go:build ze_mcp)
// Detail: api.go -- REST/gRPC API server startup
// Detail: infra_setup.go -- infrastructure server setup hook
// Related: main_reload.go -- SIGHUP config reload
// Related: main_servers.go -- web, LG, SSH server startup
// Related: main_system.go -- host tuning, resolvers, telemetry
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
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/ze-software/ze/internal/component/config/infra"

	"github.com/ze-software/ze/internal/component/aaa"
	"github.com/ze-software/ze/internal/component/authz"
	zecli "github.com/ze-software/ze/internal/component/cli/client"
	showCmd "github.com/ze-software/ze/internal/component/cmd/show"
	"github.com/ze-software/ze/internal/component/command"
	commandregistry "github.com/ze-software/ze/internal/component/command/registry"
	zeconfig "github.com/ze-software/ze/internal/component/config"
	zeconfigcmd "github.com/ze-software/ze/internal/component/config/cli"
	"github.com/ze-software/ze/internal/component/config/storage"
	storagecli "github.com/ze-software/ze/internal/component/config/storage/cli"
	"github.com/ze-software/ze/internal/component/config/system"
	"github.com/ze-software/ze/internal/component/config/transaction"
	"github.com/ze-software/ze/internal/component/doctor"
	"github.com/ze-software/ze/internal/component/engine"
	"github.com/ze-software/ze/internal/component/firewall"
	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/component/kernelcap"
	kmodloader "github.com/ze-software/ze/internal/component/kernelcap/loader"
	"github.com/ze-software/ze/internal/component/managed"
	zepki "github.com/ze-software/ze/internal/component/pki"
	zePlugin "github.com/ze-software/ze/internal/component/plugin"
	pluginmgr "github.com/ze-software/ze/internal/component/plugin/manager"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	resolvecmd "github.com/ze-software/ze/internal/component/resolve/cmd"
	"github.com/ze-software/ze/internal/core/audit"
	"github.com/ze-software/ze/internal/core/crashlog"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/flightrec"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/privilege"
	"github.com/ze-software/ze/internal/core/reboot"
	"github.com/ze-software/ze/internal/core/report"
	internalresolve "github.com/ze-software/ze/internal/core/resolve"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/statestore"
	"github.com/ze-software/ze/internal/core/textbuf"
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

// PeerLifecycleCallback is set by cmdStart when a pushed config was applied at boot.
// The reactor factory wires it as a peer lifecycle observer for health-based auto-revert.
var PeerLifecycleCallback registry.PeerLifecycleCallback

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
	var err error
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
	hubLog := slogutil.Logger("hub")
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
func logStartupFailure(stage string, err error) {
	if reportBuiltinPeerGuardFailure(err) {
		slogutil.Logger("hub").Error("startup failed", "stage", stage, "err", err, "code", diagnostic.CodeDoctorInternalDefect)
		return
	}
	slogutil.Logger("hub").Error("startup failed", "stage", stage, "err", err)
}

// printPluginStartupFailure prints the plugin server's startup error as the
// server answered it: that error names the plugin, the stage it failed at,
// why and the fix. It is the one writer of that error, whether Engine.Start
// returned it or WaitForStartupComplete did.
func printPluginStartupFailure(err error) {
	fmt.Fprintf(os.Stderr, "error: %v\n", err)
}

// Both service owners report a defective linked command when it stops startup.
func reportBuiltinPeerGuardFailure(err error) bool {
	if !errors.Is(err, pluginserver.ErrSelectorLeafMissing) {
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

// noBGPAAAWiring returns the authenticator and authorizer standalone SSH takes
// on a daemon that runs without BGP.
//
// Both are LIVE indirections over the atomic bundle slot rather than the built
// bundle's own fields. SSH reads its authenticator once, at construction, so a
// captured chain keeps authenticating against the RADIUS or TACACS+ server the
// BOOT tree named after a reload has replaced it (aaa_lifecycle.go).
//
// A nil bundle returns a nil pair, because a nil authenticator is what tells ssh
// to fall back to local users; a live indirection over an absent bundle would
// reject every login instead.
func noBGPAAAWiring(bundle *aaa.Bundle) (aaa.Authenticator, aaa.Authorizer) {
	if bundle == nil {
		return nil, nil
	}
	return liveAAABundleAuthenticator{}, liveAAABundleAuthorizer{}
}

// installNoBGPAAADispatch installs live bundle adapters on the shared
// management dispatcher used by API, MCP, and standalone SSH.
func installNoBGPAAADispatch(d *pluginserver.Dispatcher) {
	if d == nil {
		return
	}
	d.SetAuthorizer(liveAAABundleAuthorizer{})
	d.SetAccountingHook(newLiveAAABundleAccountant())
}

func runYANGConfig(store storage.Storage, configPath string, data []byte, plugins []string, chaosSeed int64, chaosRate float64, stdinOpen, webEnabled bool, webListenAddr string, insecureWeb bool, mcpAddr, mcpToken string, cliAttach bool, buildClient ManagedClientBuilder) (exitStatus int) { //nolint:cyclop // startup orchestration
	// Nil means every observed cleanup succeeded. This first defer runs after
	// all borrowers, including deferred service owners, and is the final verdict
	// the outer store owner MUST use before applying a pending full restore.
	var cleanupFailure error
	var stopFailure *opererr.Error
	defer func() {
		if stopFailure != nil {
			exitStatus = 1
			var tb textbuf.Buffer
			tb.Str("error: ").Err(stopFailure).Byte('\n').StdErr() //nolint:errcheck // reporting failure cannot change the failed stop result
		}
		if cleanupFailure == nil {
			return
		}
		exitStatus = 1
		failure := opererr.Wrap(cleanupFailure, "Ze could not finish stopping its services",
			"an incomplete stop cannot safely authorize an in-place restart or apply a pending full-store restore",
			"ze doctor")
		var tb textbuf.Buffer
		tb.Str("error: ").Err(failure).Byte('\n').StdErr() //nolint:errcheck // reporting failure cannot change the failed stop result
	}()
	retainCleanupFailure := func(owner string, failure error) {
		if failure != nil {
			cleanupFailure = errors.Join(cleanupFailure, fmt.Errorf("%s: %w", owner, failure))
		}
	}
	// Close the AAA bundle and clear the accepted local identity on every exit
	// path so backend workers drain and no daemon or test run inherits
	// credentials or policy.
	defer closeAAABundle(slogutil.Logger("hub.aaa"))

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
	stopCh := make(chan os.Signal, 1)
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
	restoreDoctorStore := doctor.SetDaemonStore(store)
	defer restoreDoctorStore()
	restoreValidateCtx := zeconfigcmd.SetDaemonValidationContext(store != nil)
	defer restoreValidateCtx()
	pm := pluginmgr.NewManager()
	var caRoot *zepki.Root
	var earlyCASource zepki.LocalCASource
	var declarations []pluginserver.EarlyDeclaration
	// startedExternal is the external plugins this daemon starts with, as the
	// first pass answers them. A reload whose config declares others is
	// refused (diskConfigLoaders): they change only when ze restarts.
	var startedExternal []zePlugin.PluginConfig
	firstPass, firstPassErr := zeconfig.FirstPass(string(data), configPath, plugins)
	if os.Getuid() == 0 {
		cfg := earlyDropConfigFromFirstPass(firstPass, firstPassErr)
		hasDisk, storeDir := diskStoreInfo(store, configPath)
		if dropErr := guardLatePrivilegeDrop(os.Getuid(), cfg, hasDisk, storeDir, privilege.Drop); dropErr != nil {
			refusal := privilegeDropOperatorError(dropErr)
			fmt.Fprintln(os.Stderr, "error:", refusal.Error())
			logStartupFailure(stageDropPrivileges, refusal)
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
			pm.SetHubConfig(&firstPass.Hub)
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
				return refuseBootLocalCA(joinErr)
			}
			if localCAIssuerRefused(joinErr) {
				return refuseBootLocalCA(joinErr)
			}
			var tb textbuf.Buffer
			tb.Str("error: external plugin schema: ").Err(joinErr).Byte('\n')
			tb.StdErr() //nolint:errcheck // the process is exiting on the next line
			logStartupFailure("external plugin schema", joinErr)
			if caConfigErr != nil && ConfigRefused != nil {
				ConfigRefused(caConfigErr)
			}
			// declarations is set when the plugins ran and their modules
			// were refused, which is a verdict on the config; it is nil when
			// nothing could be forked, which is not.
			if declarations != nil {
				// The refusal of a module is a doctor code of its own. No
				// daemon runs after it, so the terminal and the log carry
				// it now, and the last-stop record carries it to the next
				// `ze doctor`, until a clean start deletes the record.
				pluginserver.ReportRefusedSchema(joinErr)
				pluginserver.RecordRefusedSchemaStop(joinErr)
				if ConfigRefused != nil {
					ConfigRefused(joinErr)
				}
			}
			return 1
		}
		for _, declaration := range declarations {
			if declaration.Err != nil {
				// ze holds no config schema of this plugin. The daemon still
				// starts when the config holds no section of it, and doctor
				// then reports the plugin under this code.
				pluginserver.ReportUndeclaredSchema(declaration.Plugin, declaration.Err)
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
	loadResult, err := zeconfig.ReadConfigForStart(string(data), configPath, plugins)
	if err != nil {
		if recoverableLoadError(err) && store != nil && newerConfig(data) {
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
			if zeconfig.RefusesUnknownNode(err) && firstPassErr == nil {
				schemaless := schemalessPlugins(firstPass.External, declarations)
				for _, declared := range schemaless {
					pluginserver.ReportUndeclaredSchema(declared.Name, pluginserver.SchemalessRefusal(declared))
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
		slogutil.Logger("hub").LogAttrs(context.Background(), slog.LevelError, refusal.Problem(), refusal.LogAttrs(
			slog.String("code", diagnostic.CodeConfigHubInvalid),
			slog.String("stage", "plugin hub config"))...)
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
			}
			return refuseBootLocalCA(sourceErr)
		}
		if caRoot != nil && !caSource.Equal(earlyCASource) {
			return refuseBootLocalCA(opererr.New("the startup parsers selected different pki local-ca sources",
				"the early plugins already trust the CA used at fork", "contact your Ze maintainer for a corrected build"))
		}
	}
	zeconfig.PublishEnvironment(loadResult.Tree)
	if os.Getuid() == 0 {
		cfg := privilege.DropConfigFromEnv()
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
				return 1
			}
		}
	}

	excludedBlocks := make(map[string]bool, len(loadResult.ExcludedBlocks))
	for _, excl := range loadResult.ExcludedBlocks {
		excludedBlocks[excl.Path] = true
		reportServiceNotStarted(slogutil.Logger("hub.config"), os.Stderr, excludedBlockReport(excl, configPath))
	}
	for _, excl := range loadResult.ExcludedDataPlane {
		reportServiceNotStarted(slogutil.Logger("hub.config"), os.Stderr, dataPlaneExcluded(excl))
	}

	// Phase 1b: Schema evolution. Apply registered evolutions newer than the
	// config's stamped release, then re-stamp and write back unless start
	// excluded invalid service blocks or data-plane-mismatched features
	// (writing back a pruned tree would erase those blocks from disk). The
	// release is the stamp of the content LoadConfigForStart parsed: after a
	// recovery, data holds the rollback re-stamped with this binary's release,
	// and scanning it would skip every evolution the rollback is owed.
	evolveLogger := slogutil.Logger("hub.evolve")
	saveToStore := len(loadResult.ExcludedBlocks) == 0 && len(loadResult.ExcludedDataPlane) == 0
	outcome, evolveErr := applyEvolutions(evolveLogger, store, configPath, data, loadResult.Tree, loadResult.StampRelease, saveToStore)
	if evolveErr != nil {
		var b textbuf.Buffer
		b.Str("error: ").Str(opererr.Wrap(evolveErr, "the config could not be brought to this release's schema",
			"an older config is rewritten at start before it is applied, and that rewrite failed",
			"run ze config migrate --dry-run "+configPath+" to see the failing transformation").Error()).Byte('\n')
		b.StdErr() //nolint:errcheck // terminal output, advisory
		return 1
	}
	loadResult.Tree = outcome.tree
	data = outcome.data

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
	// logStartupFailure with its own stage name, return 1. A capability that
	// could not be DETERMINED is a warning on the doctor surface and never a
	// refusal, so an unreadable probe cannot turn a working deployment into a
	// dead one.
	// On vendor Linux kernels (releases not ending in "-ze"), attempt to load
	// kernel modules declared by in-use capability enrolments before Refuse
	// judges the host. On Ze's own kernel the loader stops immediately without
	// executing any external binary.
	kmodloader.LoadForStart(loadResult.Tree)

	if err := kernelcap.Refuse(loadResult.Tree); err != nil {
		fmt.Fprintln(os.Stderr, "error: kernel capability: "+err.Error())
		logStartupFailure("kernel capability", err)
		return 1
	}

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
	// start reads the same source and records it then.
	var bootRecord *storage.BootRecord
	if store != nil && configPath != "" && configPath != "-" {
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
	// Each service collects a []string of addresses; every binder is
	// multi-listener and binds the full slice.
	var (
		webAddrs []string
		mcpAddrs []string
	)
	// Names the PKI store entry the HTTPS listener serves. Env first; the config
	// file fills it in below only when the environment left it blank, matching
	// the precedence every other web setting uses.
	webCertificate := env.Get("ze.web.certificate")
	if webListenAddr != "" {
		webAddrs = []string{webListenAddr}
		webEnabled = true
	}

	// An address variable that does not parse (ze.web.listen here,
	// ze.mcp.listen below) leaves its service down and ze running: no
	// service's configuration stops the daemon, because an operator who cannot
	// reach it cannot correct it (docs/architecture/core-design.md, "Design
	// decisions"). The problem is kept until the config block has been read,
	// and applied after it, so that the block cannot start on its own
	// addresses a service whose variable outranks them.
	var webListenProblem, mcpListenProblem *opererr.Error
	if listen := env.Get("ze.web.listen"); listen != "" && len(webAddrs) == 0 {
		endpoints, parseErr := zeconfig.ParseCompoundListen(listen)
		if parseErr == nil {
			webAddrs = make([]string, 0, len(endpoints))
			for _, ep := range endpoints {
				webAddrs = append(webAddrs, ep.String())
			}
			webEnabled = true
		} else {
			webListenProblem = listenUnreadable(serviceNameWeb, "ze.web.listen", listen, "0.0.0.0:3443", parseErr)
		}
	}
	if env.IsEnabled("ze.web.enabled") && !webEnabled {
		webEnabled = true
	}
	if env.IsEnabled("ze.web.insecure") && !insecureWeb {
		insecureWeb = true
	}
	if mcpAddr != "" {
		mcpAddrs = []string{mcpAddr}
	}
	if listen := env.Get("ze.mcp.listen"); listen != "" && len(mcpAddrs) == 0 {
		endpoints, parseErr := zeconfig.ParseCompoundListen(listen)
		if parseErr == nil {
			mcpAddrs = make([]string, 0, len(endpoints))
			for _, ep := range endpoints {
				mcpAddrs = append(mcpAddrs, ep.String())
			}
		} else {
			mcpListenProblem = listenUnreadable(serviceNameMCP, "ze.mcp.listen", listen, "127.0.0.1:8080", parseErr)
		}
	}
	if env.IsEnabled("ze.mcp.enabled") && len(mcpAddrs) == 0 {
		mcpAddrs = []string{"127.0.0.1:8080"}
	}
	if secret := env.Get("ze.mcp.secret"); secret != "" && mcpToken == "" {
		mcpToken = secret
	}

	// Config file fills in whatever the env vars and CLI flags left blank.
	// ExtractXxx returns cfg.Servers with at least one entry when the block
	// is enabled in YANG; every entry flows through to the binder below.
	//
	// ADDRESSES come only from a config block that asks for a listener, so
	// `enabled false` still means "config does not start the web server".
	// webAuthFollowsConfig records WHICH input decided the web authentication
	// switch, so a SIGHUP reload can re-answer the same question. The flag and
	// the environment variable are fixed for the life of the process; only the
	// config leaf can change under a reload, and it decides only when it decided
	// here (see the auth reloader registered after the boot guard).
	webAuthFollowsConfig := false
	if webCfg, ok := zeconfig.ExtractWebConfig(loadResult.Tree); ok {
		if len(webAddrs) == 0 {
			webAddrs = endpointsToAddrs(webCfg.Servers)
			insecureWeb = webCfg.Insecure
			webAuthFollowsConfig = true
		}
		webEnabled = true
	}
	// SETTINGS (certificate, and the address the block names) apply whenever the
	// block exists, whatever supplied the address. Gating this on `enabled`
	// discarded the operator's certificate choice when --web, ze.web.listen, or
	// ze.web.enabled started the server, leaving a self-signed certificate on a
	// listener the operator believed was serving their own chain.
	if webSettings, ok := zeconfig.ExtractWebSettings(loadResult.Tree); ok {
		// Only when something else already said START: a dormant block must not
		// supply an address, because webEnabled is what starts the web server.
		// Without this, ze.web.enabled bound the 0.0.0.0:3443 default over the
		// loopback address the block named (resolveWebListeners below), and with
		// ze.web.insecure set the daemon refused to boot over an address the
		// operator had never written.
		//
		// Insecure is deliberately NOT taken here. It removes authentication, so
		// reading it outside the enable gate would let a dormant block disarm a
		// listener an env var started -- the opposite of what this split fixes
		// for every other setting.
		if webEnabled && len(webAddrs) == 0 {
			webAddrs = endpointsToAddrs(webSettings.Servers)
		}
		if webCertificate == "" {
			webCertificate = webSettings.Certificate
		}
		// Say so when that exclusion changes the outcome. The operator wrote
		// `insecure true` and the web server starts authenticated anyway, which
		// is silent divergence unless the daemon names the leaf it dropped.
		// webAuthFollowsConfig is exactly "the block decided the switch", so it
		// is false both for a dormant block and for an enabled block whose
		// address a flag or an environment variable supplied first.
		if webEnabled && webSettings.Insecure && !insecureWeb && !webAuthFollowsConfig {
			slogutil.Logger("hub.web").Warn(
				"environment.web insecure not honored: this leaf removes authentication. The block decides web authentication only when it starts the server and names the listen address",
				"leaf", "environment.web.insecure",
				"remedy", "set ze.web.insecure=1, or write enabled true in the block and let it name the server address",
			)
		}
	}
	// ze.web.listen did not parse: the web server is not started, whatever the
	// block or ze.web.enabled said above, and is reported with its fix.
	if webListenProblem != nil {
		reportServiceNotStarted(slogutil.Logger("hub.web"), os.Stderr, notStarted(serviceNameWeb, webListenProblem))
		webEnabled = false
	}
	// Two questions, deliberately asked separately (see ExtractMCPSettings).
	//
	// ADDRESSES come only from a config block that asks for a listener, so
	// `enabled false` still means "config does not start MCP".
	// A flag or an environment variable that supplied an address owns MCP
	// enablement for the life of the process (see mgmtAuthInputs).
	mcpFollowsConfig := len(mcpAddrs) == 0
	mcpListenCfg, mcpListenOK := zeconfig.ExtractMCPConfig(loadResult.Tree)
	if mcpListenOK {
		if len(mcpAddrs) == 0 {
			mcpAddrs = endpointsToAddrs(mcpListenCfg.Servers)
		}
	}
	// ze.mcp.listen did not parse: MCP is not started, whatever the block or
	// ze.mcp.enabled supplied above, and is reported with its fix. The variable
	// supplied the address, so it owns MCP enablement for the life of the
	// process, as a variable that parses does.
	if mcpListenProblem != nil {
		reportServiceNotStarted(slogutil.Logger("hub.mcp"), os.Stderr, notStarted(serviceNameMCP, mcpListenProblem))
		mcpAddrs = nil
		mcpFollowsConfig = false
	}
	// SETTINGS (auth-mode, secret, identities, oauth, tls) apply whenever the
	// block exists, whatever supplied the address. Gating these on `enabled`
	// silently discarded the operator's authentication instruction when the
	// listener came from `--mcp <port>` or ze.mcp.listen, leaving an accept-all
	// server (ai/rules/protocol.md).
	// The flag and environment half of the MCP secret, captured before the config
	// block fills it in. A reload re-answers the config half against the same
	// base, so the precedence has one implementation (mgmt_auth_reload.go).
	mcpTokenBase := mcpToken
	mcpCfg, mcpCfgOK := zeconfig.ExtractMCPSettings(loadResult.Tree)
	if mcpCfgOK {
		mcpCfg = mcpEffectiveSettings(mcpCfg, mcpTokenBase)
		mcpToken = mcpCfg.Secret
	}
	// The looking-glass listeners, effective auth-mode/secret, and certificate.
	// An excluded environment/looking-glass block stays down even when an
	// environment override asks for a listener; an env-only bad mode or secret
	// is isolated here via reportServiceNotStarted without stopping ze.
	var lgConfig lgListenerConfig
	if !excludedBlocks["environment/looking-glass"] {
		effLG, lgConfigErr := zeconfig.ResolveEffectiveLG(loadResult.Tree)
		if lgConfigErr != nil {
			reportLGNotStarted(slogutil.Logger("lg.server"), os.Stderr, lgConfigErr)
		} else if effLG.Active {
			if refusals := effLG.ModeRefusals(); len(refusals) > 0 {
				reportServiceNotStarted(slogutil.Logger("lg.server"), os.Stderr, notStarted("looking glass", refusals[0]))
			} else {
				lgConfig = lgListenerConfig{
					listeners: lgListenersOf(effLG.Servers),
					certName:  effLG.Certificate,
					authMode:  effLG.AuthMode,
					secret:    effLG.Secret,
				}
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
		return 1
	}
	if pkiErr := zepki.Load(pkiConfig); pkiErr != nil {
		fmt.Fprintf(os.Stderr, "error: pki config: %v\n", pkiErr)
		logStartupFailure("pki load", pkiErr)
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
			reportWebNotStarted(slogutil.Logger("hub.web"), os.Stderr, problem)
			webEnabled = false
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
	// per-user mode, shared token mode, and no-auth mode publish once.
	zefsAuthUsers := bootPowerUsers(store, slogutil.Logger("hub.aaa"))
	configUsersCandidate := func() ([]authz.UserConfig, error) { return liveConfigUsers(configProvider) }
	resolveCandidateUsers := liveLocalUsers(zefsAuthUsers, configUsersCandidate, slogutil.Logger("hub.aaa"))
	bootUsers, bootUsersErr := resolveBootUsers(resolveCandidateUsers)
	if bootUsersErr != nil {
		fmt.Fprintf(os.Stderr, "error: resolve boot users: %v\n", bootUsersErr)
		logStartupFailure("resolve boot users", bootUsersErr)
		return 1
	}
	// One transport at a time: a REST or gRPC listen variable that does not
	// parse leaves that transport down and reported, the other transport
	// resolves, and ze runs (planAPIListeners, api_infra.go).
	apiCfg, apiCfgOK, apiDown := planAPIListeners(loadResult.Tree)
	for _, down := range apiDown {
		reportServiceNotStarted(slogutil.Logger("hub.api"), os.Stderr, down)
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
	).withLoginSets(bootLoginSets))
	coordinator := zePlugin.NewCoordinator(configTree)
	sessionMutations.runningConfig = coordinator.GetConfigTree

	// Store config state for the BGP plugin's reactor factory as a typed
	// bootstrap struct (formerly a string-keyed extra bag). The BGP plugin
	// builds its own createReactor closure from these values
	// (bgp/config createReactorFromCoordinator). Callback fields may be nil;
	// the reader guards each.
	coordinator.SetBootstrap(registry.BGPBootstrap{
		ConfigPath:         configPath,
		CLIPlugins:         plugins,
		Store:              store,
		ChaosSeed:          chaosSeed,
		ChaosRate:          chaosRate,
		HealthPeerCallback: PeerLifecycleCallback,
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

	// Wire hub config into process manager for external plugin startup.
	if len(hubConfig.Servers) > 1 {
		slog.Warn("plugin hub: only first server listener is used, extra listeners ignored", "configured", len(hubConfig.Servers))
	}
	pm.SetHubConfig(&hubConfig)

	// The explicit plugins, as the plugin server takes them. A declared
	// external plugin forked before the full parse was built by this same
	// function, so the phase that names it here takes its held process.
	explicitPlugins := pluginServerConfigs(loadResult.Plugins, loadResult.ConfigDir)

	serverConfig := &pluginserver.ServerConfig{
		ConfigPath:      configPath,
		ConfiguredPaths: configPaths,
		// The data plane the operator chose decides which FIB plugin the
		// engine loads for a route producer that declares NeedsDataPlane, and
		// the decision is taken before any plugin handshake runs, so it is read
		// from the config rather than from the loaded iface backend. ToMap is
		// the lowering the reload path already hands the same reader, so both
		// answer from one shape.
		DataPlane: iface.BackendNameFromTree(loadResult.Tree.ToMap()),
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
	resolvers, unwatchResolvers := newResolvers(&sc)
	defer resolvers.Close()
	defer unwatchResolvers()
	resolvecmd.SetResolvers(resolvers)
	registerPluginDNSResolver(resolvers)
	defer rpc.RegisterDNSResolver(nil)
	if resolvers.DNS != nil {
		command.SetPTRResolver(resolvers.DNS)
	}
	if resolvers.Cymru != nil {
		command.SetOriginResolver(cymruOriginAdapter{resolvers.Cymru})
	}

	// Every exit owns built transports and the server's stop hooks, including
	// infrastructure acquired before a later startup failure. OnceFunc joins
	// concurrent stops; stopHooks.run alone can return during another drain.
	var apiShutdowns []func(context.Context) error
	stopAPI := sync.OnceFunc(func() {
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
	// The listener migrator exists before the infrastructure hook, which hands
	// it the SSH server it builds (setupInfraHook).
	lm := newListenerMigrator()
	// The reload gate judges the looking-glass entries of a config against the
	// store this daemon runs with, also when no looking glass runs.
	lm.setDaemonStore(store != nil)
	setupInfraHook(apiServer, auditLog, sessionMutations, liveAcceptedLocalUsers, lm)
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
	}

	// apiServer implements ze.EventBus via its Emit/Subscribe methods, so the
	// engine, plugins, and subsystems all share one namespaced pub/sub
	// backbone. The standalone bus in internal/component/bus/ is gone.
	eng := engine.NewEngine(apiServer, configProvider, pm)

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
			reportServiceNotStarted(slogutil.Logger("hub.bng"), os.Stderr, down)
		}
		webPortalServices = append(webPortalServices, portals...)
	}

	_, hasBGPBlock := configTree["bgp"]
	// A reactorless daemon has no GR state to prepare and no session to stop
	// in silence. Its restart and its reboot still record the drain cause
	// before the shared handler signals Server.Wait, and its reboot also asks
	// for the host reboot this function performs after teardown. With BGP,
	// infraSetup installs both actions over the existing GR/StopForRestart
	// stop once the reactor is ready; requests before that point are refused.
	if !hasBGPBlock {
		apiServer.SetRestartFunc(func() { requestRestartStop(rpc.DrainRestartInPlace) })
		apiServer.SetRebootFunc(func() { requestRebootStop(func() {}) })
	}
	// Install the registry before plugins construct their metric handles.
	if _, hasTelemetry := configTree["telemetry"]; hasTelemetry && !hasBGPBlock {
		if st := startStandaloneTelemetry(loadResult.Tree); st != nil {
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
	reloadCommittedContext := func(ctx context.Context) error {
		startupCtx, startupCancel := context.WithTimeout(ctx, 30*time.Second)
		defer startupCancel()
		if err := apiServer.WaitForStartupComplete(startupCtx); err != nil {
			return fmt.Errorf("wait for plugin startup: %w", err)
		}
		if err := doReloadContext(ctx, reloadSourceCommit, apiServer, eng, configProvider, store, configPath, loadBoth, lm); err != nil {
			return err
		}
		if gnmiReloadNotify != nil {
			gnmiReloadNotify()
		}
		return nil
	}
	reloadAfterCommitContext := sessionMutations.Reload
	reloadAfterCommit := func() error {
		return reloadAfterCommitContext(context.Background())
	}
	// The empty window starts before runtime binding. It cannot revert until a
	// commit opens it. The runtime MUST retain this window after shutdown
	// withdraws it from new editors. The deferred stop covers an early return.
	confirmWindow := startConfirmWindow(store, configPath, func() error {
		return reloadAfterCommitContext(withReloadTrigger(context.Background(), "confirm-revert"))
	})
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
		return commitRuntimeConfig(store, configPath, path, expected, content, reloadAfterCommit, daemonConfirmWindow.Load())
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
			slogutil.Logger("hub").Warn("flight recorder did not start",
				"error", err, "code", diagnostic.CodeDoctorInternalDefect)
		} else {
			defer flightrec.Stop()
		}
	}
	watchdog.Start()
	defer watchdog.Stop()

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
			"ze doctor")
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
			"ze doctor")
		fmt.Fprintln(os.Stderr, "startup failed:", refusal)
		logStartupFailure("preparing plugin startup", refusal)
		return 1
	}
	// Give the shared resolver its configured and learned upstreams in memory
	// before plugins start, without reading or writing resolv.conf. Hold any
	// file writes until the engine starts and the PID exists.
	resolverErr := system.ProcessResolvers().Prepare(sc.NameServers, sc.DNSSource)
	if err := eng.Start(startCtx); err != nil {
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
	sshDispatch := serverDispatcher(apiServer, audit.SSH)
	mcpDispatch := serverDispatcher(apiServer, audit.MCP)
	cliDispatch := serverDispatcher(apiServer, audit.CLI)

	if resolverErr == nil {
		resolverErr = system.ProcessResolvers().Configure(sc.ResolvConfPath, sc.NameServers, sc.DNSSource)
	}
	if resolverErr != nil {
		slogutil.Logger("hub").Warn("DNS resolver configuration failed", "code", "doctor-write-destination", "path", sc.ResolvConfPath, "err", resolverErr)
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
	startUpdateChecker(&sc)
	defer stopBackend()
	startArchiveGeneration(loadResult.Tree, configPath, store, apiServer, data, loadResult.ExcludedBlocks)
	defer stopArchiveScheduler()

	// Without BGP, main owns the AAA bundle for every management surface. Build
	// and install it before standalone SSH, MCP, REST, or gRPC can bind. The BGP
	// path remains owned by infraSetup through the reactor hook.
	var noBGPAuthenticator aaa.Authenticator
	var noBGPAuthorizer aaa.Authorizer
	if !hasBGPBlock {
		aaaLog := slogutil.Logger("hub.aaa")
		aaaBundle, aaaErr := buildAAABundle(loadResult.Tree, bootUsers, liveAcceptedLocalUsers, aaaLog)
		if aaaErr != nil {
			// A backend that would not build is dropped and the rest of the
			// chain still composed, so KEEP what Build returned. Discarding it
			// here took the local backend down with the broken one and left
			// the daemon with no authenticator at all.
			aaaLog.Error("AAA backend build failed, that backend cannot authenticate", "error", aaaErr)
		}
		registerAAAAccountingProvider(aaaBundle)
		swapAAABundle(aaaBundle, aaaLog)
		noBGPAuthenticator, noBGPAuthorizer = noBGPAAAWiring(aaaBundle)

		// Resolve authorization and accounting per dispatch so later swaps take
		// effect without rewiring. This belongs to no-BGP startup, not to
		// optional SSH.
		if d := apiServer.Dispatcher(); d != nil {
			installNoBGPAAADispatch(d)
			aaaLog.Info("authorization and accounting configured", "source", "live aaa bundle", "path", "no-bgp")
		}
	}

	// Start SSH directly when configured without BGP. The shared boot snapshot
	// and already-installed no-BGP AAA authenticator cross the compile-out seam;
	// SSH does not own either producer.
	sshCfg := infra.ExtractSSHConfig(loadResult.Tree)
	ephemeralFile := env.Get("ze.ssh.ephemeral")
	if !sshCfg.HasConfig && !hasBGPBlock && ephemeralFile != "" {
		sshCfg = infra.SSHExtractedConfig{
			Listen:    "127.0.0.1:0",
			HasConfig: true,
		}
	}
	if sshCfg.HasConfig && !hasBGPBlock && sshBuildStandalone != nil {
		configDir := loadResult.ConfigDir
		if configDir == "" {
			configDir = env.Get("ze.config.dir")
		}
		inputs := &sshStandaloneInputs{
			Config:        sshCfg,
			Users:         bootUsers,
			UsersFunc:     liveAcceptedLocalUsers,
			Authenticator: noBGPAuthenticator,
			Authorizer:    noBGPAuthorizer,
			Recorder:      auditLog,
			ConfigDir:     configDir,
			Storage:       store,
			ConfigPath:    configPath,
			EphemeralFile: ephemeralFile,
			Dispatch:      sshDispatch,
			APIServer:     apiServer,
			ConfigOwner:   sessionMutations,
			Log:           slogutil.Logger("hub.ssh"),
			Migrator:      lm,
		}
		if stop := sshBuildStandalone(inputs); stop != nil {
			defer stop()
		}
	}

	if apiCfgOK {

		// Report active auth mode to make silent degradation visible.
		switch {
		case len(bootUsers) > 0:
			fmt.Fprintf(os.Stderr, "API auth mode: per-user (%d users)\n", len(bootUsers))
		case apiCfg.Token != "":
			fmt.Fprintln(os.Stderr, "API auth mode: single-token (shared bearer)")
		default:
			fmt.Fprintln(os.Stderr, "warning: API auth mode: NONE (no users, no token) -- set ze.api-server.token or run ze init")
		}
	}

	// Boot-time management-listener exposure guard (mgmt_guard.go): one
	// fail-closed check that filters out any management listener bound
	// non-loopback without authentication (or without TLS where required),
	// reporting each breach via reportServiceNotStarted while safe addresses
	// and other services keep running. A surface whose feature-gate is
	// compiled out never declares (it cannot bind).
	webFactoryOn := serviceFactoryRegistered("web")
	mcpFactoryOn := serviceFactoryRegistered("mcp")
	// A secure web listener carries auth middleware (and its own no-users
	// fail-closed disable), so only the insecure path is unauthenticated. MCP
	// auth mirrors the server's effective-mode precedence (see
	// mcpListenerAuthenticated): an explicit "none" makes the server accept-all
	// even with a token set, so a token alone does NOT authenticate.
	webAuthed := !insecureWeb
	mcpAuthed := mcpListenerAuthenticated(mcpCfgOK, mcpCfg.AuthMode, mcpToken)
	apiAuthed := len(bootUsers) > 0 || apiCfg.Token != ""

	// Apply the web default BEFORE declaring, so the guard evaluates the address
	// that will actually be bound rather than an empty slice it iterates zero
	// times. buildWebService applies the same fallback.
	webAddrs = resolveWebListeners(webEnabled, webAddrs)

	// Run the existing precise MCP semantic checks on the boot path too:
	// bind-remote without auth, bearer without token, a half TLS pair.
	// They catch config-level inconsistencies that the exposure guard alone
	// does not find, and `ze config validate` prints the same causes.
	// Exposure itself (a non-loopback listener without authentication or TLS)
	// is the guard's, through mcpMgmtListener below.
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
			reportServiceNotStarted(slogutil.Logger("hub.mcp"), os.Stderr,
				notStarted(serviceNameMCP, blockUnservable(serviceNameMCP, "environment mcp", configPath, err)))
			mcpAddrs = nil
		}
	}

	if webFactoryOn && webEnabled {
		allowed, down := filterMgmtListener(mgmtListener{
			service:       "web (insecure)",
			addrs:         webAddrs,
			authenticated: webAuthed,
			remedy:        "bind ze.web.listen to 127.0.0.1/::1, or drop ze.web.insecure and configure users",
		})
		for _, d := range down {
			reportServiceNotStarted(slogutil.Logger("hub.web"), os.Stderr, d)
		}
		webAddrs = allowed
		if len(webAddrs) == 0 {
			webEnabled = false
		}
	}
	// Filtered only when MCP will actually bind: buildMCPService skips on an
	// empty address list, and a declaration that binds nothing must not reach
	// the guard's no-addresses refusal. MCP's declaration (mcpMgmtListener,
	// from zeconfig.MCPExposure) requires authentication and TLS off loopback,
	// the same rule as gNMI's.
	if mcpFactoryOn && len(mcpAddrs) > 0 {
		allowed, down := filterMgmtListener(mcpMgmtListener(mcpAddrs, mcpCfgOK, mcpCfg, mcpToken))
		for _, d := range down {
			reportServiceNotStarted(slogutil.Logger("hub.mcp"), os.Stderr, d)
		}
		mcpAddrs = allowed
	}
	gnmiAllowed := !excludedBlocks["environment/gnmi"]
	if gnmiBuild != nil && gnmiAllowed {
		if gnmiCfg, gnmiEnabled := zeconfig.ResolveGNMIConfig(loadResult.Tree); gnmiEnabled {
			if modeRefusals := gnmiCfg.ModeRefusals(); len(modeRefusals) > 0 {
				reportServiceNotStarted(slogutil.Logger("hub.gnmi"), os.Stderr, notStarted("gNMI server", modeRefusals[0]))
				gnmiAllowed = false
			} else if decl, ok := gnmiMgmtListener(loadResult.Tree); ok {
				allowed, down := filterMgmtListener(decl)
				for _, d := range down {
					reportServiceNotStarted(slogutil.Logger("hub.gnmi"), os.Stderr, d)
				}
				if len(allowed) == 0 {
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
				remedy:        "set ze.api-server.token, run ze init, or bind to 127.0.0.1/::1 only",
			})
			for _, d := range down {
				reportServiceNotStarted(slogutil.Logger("hub.api"), os.Stderr, d)
			}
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
	// classifies it above. It has no listenerMigrator slot, so buildChanges can
	// never move its listener and there is no migration for the guard to judge.
	markMgmtAuth(lm, map[string]bool{
		svcWeb:  webAuthed,
		svcMCP:  mcpAuthed,
		svcREST: apiAuthed,
		svcGRPC: apiAuthed,
	})

	// Resolve reload authentication with startup precedence. A surface that
	// cannot apply a changed setting rejects it before listener migration.
	registerMgmtAuthReloaders(lm, mgmtAuthInputs{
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
		if store != nil {
			clientOwner = newManagedClientOwner(buildClient, func(client *managed.ClientConfig) {
				wireManagedCommit(client, store, configPath, reloadAfterCommit, auditLog, daemonConfirmWindow.Load)
				client.SampleCollector = func(ctx context.Context, now time.Time) (fleet.SampleReport, error) {
					return pluginserver.CollectFleetSampleReportFromServer(ctx, apiServer, now)
				}
			})
		}
	}
	if apiCfgOK {
		// bootUsers and the auth-mode report were resolved above; the boot-time
		// management-listener guard has already filtered out any non-loopback API
		// listener without authentication (the former apiHasNonLoopback inline
		// refusal is folded into the single shared classifier).

		// Build REST and gRPC through their compile-out seams (service_rest.go /
		// service_grpc.go). Each transport is independently gated (ze_rest /
		// ze_grpc); with a transport off its hook is nil and it is skipped. The
		// config resolution above and the shared engine/sessions stay always-on.
		if restBuild != nil || grpcBuild != nil {
			apiIn := &apiBuildInputs{
				Config:         apiCfg,
				Server:         apiServer,
				Store:          store,
				ConfigPath:     configPath,
				Authentication: liveAcceptedAPIAuthentication,
				ReloadHook:     reloadAfterCommit,
				Recorder:       auditLog,
			}
			shared := buildAPIShared(apiIn)
			if restBuild != nil {
				// A transport that cannot be built stays down and is reported
				// with its fix; the other transport and ze keep running.
				h, apiErr := restBuild(apiIn, shared)
				if apiErr != nil {
					reportServiceNotStarted(slogutil.Logger("hub.api"), os.Stderr,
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
					reportServiceNotStarted(slogutil.Logger("hub.api"), os.Stderr,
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

	// Start gNMI through the compile-out seam (gnmi_infra.go). When ze_gnmi is
	// absent, gnmiBuild is nil and gNMI is skipped without naming the package.
	var gnmiSrv gnmiServer
	if gnmiBuild != nil && gnmiAllowed {
		gnmiSrv = gnmiBuild(&gnmiBuildInputs{
			Tree:              loadResult.Tree,
			TreeFn:            liveAcceptedConfigTree,
			Store:             store,
			ConfigPath:        configPath,
			ReloadAfterCommit: reloadAfterCommit,
			Recorder:          auditLog,
		})
		if gnmiSrv != nil {
			gnmiBootCfg, _ := zeconfig.ResolveGNMIConfig(loadResult.Tree)
			_, gnmiConfigEnabled := zeconfig.ExtractGNMIConfig(loadResult.Tree)
			lm.setGNMIAuthBase(gnmiBootCfg, !env.IsEnabled("ze.gnmi.enabled"), gnmiConfigEnabled)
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

	// Wait for all plugins to complete startup (BGP reactor starts, peers connect, etc.)
	// before signaling readiness. The test infrastructure polls ze.ready.file.
	startupCtx, startupCancel := context.WithTimeout(context.Background(), 30*time.Second)
	if err := apiServer.WaitForStartupComplete(startupCtx); err != nil {
		printPluginStartupFailure(err)
		logStartupFailure("plugin startup", err)
		startupCancel()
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
	startupCancel()

	// Build optional, compile-out-able services through the construction
	// registry after plugin startup completes and the dispatcher command registry
	// freezes. A plugin startup failure returns before these factories can bind
	// their listeners. With a feature's ze_<feature> tag off, its factory is not
	// registered and the service is silently skipped. Looking-glass (ze_lg) is
	// the pilot; its listeners (lgConfig) are resolved above.
	builtServices := buildServices(&serviceDeps{
		Store:           store,
		ConfigPath:      configPath,
		Resolvers:       resolvers,
		Dispatch:        webDispatch,
		LineResolver:    apiServer.Dispatcher().LineResolver(),
		Streams:         zePlugin.CommandStreamHandlers{Dispatch: serverStreamDispatcher(apiServer), Admit: serverStreamAdmission(apiServer)},
		LGListeners:     lgConfig.listeners,
		LGAuthMode:      lgConfig.authMode,
		LGSecret:        lgConfig.secret,
		LGCertificate:   lgCertificate,
		LGNextHopRanges: lgNextHopRanges,
		WebEnabled:      webEnabled,
		WebAddrs:        webAddrs,
		InsecureWeb:     insecureWeb,
		WebCertificate:  webCertificate,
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
		// MCP is built through the registry (service_mcp.go, //go:build ze_mcp)
		// like web/lg. The listen/token/config resolution stays always-on here
		// (plain values); the gated factory converts them into zemcp types. With
		// ze_mcp off no factory consumes these fields and the mcp package is not
		// linked.
		MCP: &mcpServiceDeps{
			Addrs:            mcpAddrs,
			Secret:           mcpToken,
			Config:           mcpCfg,
			ConfigOK:         mcpCfgOK,
			Dispatch:         mcpDispatch,
			Commands:         commandMetaSource(apiServer),
			Recorder:         auditLog,
			LoginServiceGate: checkAcceptedLocalLoginService,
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
	if managedServer := startManagedServer(managedCtx, store, &hubConfig, authority, caErr); managedServer != nil {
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
	if bootRecord != nil {
		bootRecord.Start(func(view storage.Storage) error {
			return recordBootConfig(view, configPath, data)
		})
	}

	if clientOwner != nil {
		// Cancellation alone cannot end a callback already inside storage.
		// The hub MUST join the complete runner, including pre-reload writes,
		// before it returns the borrowed store. The deferred calls run in
		// reverse: the fleet commands lose their target first, then the owner
		// ends its client and refuses every later start.
		defer clientOwner.shutdown()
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
		editor := attachedConsoleEditor(store, configPath, reloadAfterCommit)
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
		_ = st.closer.Close()
	}
}
