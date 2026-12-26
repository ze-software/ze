// Design: docs/architecture/hub-architecture.md -- hub-owned Stage 2 management plane and reactor lifecycle attachment
// Related: main.go -- hub entry point calls setupHubManagement before engine start

package hub

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/component/aaa"
	zeconfig "github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/infra"
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/audit"
	coreenv "github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/vrffollow"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// buildAAABundle composes the AAA bundle through the pluggable backend
// registry. The hub does not import any backend package by name: every
// backend self-registers via init() in its own package (authz, tacacs,
// future RADIUS/LDAP) and Build assembles the live Authenticator chain,
// Authorizer, and Accountant.
//
// The local backend always receives liveLocalAuthorizer and the accepted users
// closure. Both dereference acceptedLocalIdentity, so one generation supplies
// credentials and policy. A nil policy preserves no-RBAC allow behavior.
//
// liveUsers is the accepted view of the same credentials `users` holds. Boot
// builds the bundle once and the infrastructure hook reentering does not
// rebuild it, so its local backend must dereference the accepted generation on
// each login. A nil liveUsers leaves snapshot behavior for callers with no
// reload lifecycle.
//
// A config reload DOES rebuild it, through this same function
// (main_reload.go). That covers the remote backends, which hold the address,
// the secret and the timeout they were constructed with. It does not replace
// liveUsers: the reload publishes the accepted credentials before it swaps the
// chain, and a reload carrying no parsed tree publishes them and rebuilds
// nothing.
//
// The returned bundle OWNS live resources: Build has already opened the RADIUS
// client socket and started the TACACS+ accounting worker. A caller that does
// not install it MUST call Close on it. A caller that installs it hands that
// obligation on, to swapAAABundle at boot and to acceptReloadedAAA plus
// closeRetiredAAABundle on a reload; each closes the bundle it replaces.
func buildAAABundle(tree *zeconfig.Tree, users []aaa.UserCredential, liveUsers func() ([]aaa.UserCredential, error), logger *slog.Logger) (*aaa.Bundle, error) {
	params := aaa.BuildParams{
		Ctx:             context.Background(),
		ConfigTree:      tree,
		Logger:          logger,
		LocalUsers:      users,
		LocalUsersFunc:  liveUsers,
		LocalAuthorizer: liveLocalAuthorizer{},
	}
	return aaa.Default.Build(params)
}

type accountingDropCounter interface {
	DropCount() uint64
}

func registerAAAAccountingProvider(bundle *aaa.Bundle) {
	var counter accountingDropCounter
	if bundle != nil {
		counter, _ = bundle.Accountant.(accountingDropCounter)
	}
	aaa.RegisterAAAAccountingProvider(func() map[string]any {
		var drops uint64
		if counter != nil {
			drops = counter.DropCount()
		}
		return map[string]any{"dropped-records": drops}
	})
}

// installHubAAADispatch installs live bundle adapters on the shared management
// dispatcher unconditionally so every command surface (SSH, API, MCP, CLI)
// fails closed when no AAA bundle is installed and follows live reloads without
// rewiring.
func installHubAAADispatch(d *plugindispatch.Dispatcher) {
	if d == nil {
		return
	}
	d.SetAuthorizer(liveAAABundleAuthorizer{})
	d.SetAccountingHook(newLiveAAABundleAccountant())
}

// hubManagementConfig carries the boot-time inputs needed by the unified
// hub-owned Stage 2 management callback (AAA bundle, dispatcher authorization,
// SSH source access policy, and SSH server startup).
type hubManagementConfig struct {
	ConfigTree *zeconfig.Tree
	ConfigDir  string
	ConfigPath string
	Store      storage.Storage
	Recorder   audit.Recorder
	Mutations  *configMutationOwner
	LiveUsers  func() ([]aaa.UserCredential, error)
	LiveVerify func() liveVerifyFunc
	LM         *listenerMigrator
	// Follower tells the SSH listeners of a named network instance of their VRF device
	// (startListenerFollower). It MUST outlive the SSH server.
	Follower *vrffollow.Follower
}

// hubManagementOwner owns the hub's Stage 2 management plane (AAA + SSH) and
// the shared reactor callback holder attached when a protocol reactor starts in
// Stage 3. SSH lifetime is bound strictly to owner.OnStop (never a protocol
// reactor).
type hubManagementOwner struct {
	owner          *pluginserver.Server
	cfg            hubManagementConfig
	callbacks      hubReactorCallbacks
	mu             sync.Mutex
	stopped        bool
	refusedCleanup error
	ssh            sshServer
}

// setupHubManagement registers ONE unified hub-owned Stage 2 management
// callback on owner (via SetOnManagementReady) and installs the narrowed
// reactor attachment hook (via infra.SetHook) BEFORE engine/plugin startup.
// owner MUST be the fresh hub server; its seal OnStop callback joins a Stage 2
// start racing daemon stop and surfaces any refused cleanup failure.
func setupHubManagement(owner *pluginserver.Server, cfg hubManagementConfig) *hubManagementOwner {
	m := &hubManagementOwner{
		owner: owner,
		cfg:   cfg,
	}
	if _, err := owner.OnStop(func() error {
		m.mu.Lock()
		defer m.mu.Unlock()
		m.stopped = true
		return m.refusedCleanup
	}); err != nil {
		panic("BUG: hub management hook registered after daemon stop")
	}
	owner.SetOnManagementReady(m.Start)
	infra.SetHook(m.AttachReactor)
	return m
}

// Start runs at Stage 2 of plugin server boot (immediately after Stage 1
// interfaces settle and strictly before Stage 3 firewall and routing plugins).
// It builds and installs the AAA bundle, wires fail-closed AAA authorization
// and accounting onto the shared dispatcher, validates SSH source access lists,
// and starts the single unified SSH server bound to owner.OnStop.
func (m *hubManagementOwner) Start(ctx context.Context) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.stopped {
		return nil
	}
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return err
		}
	}
	sshSrv := startHubManagement(m.owner, m.cfg, &m.callbacks)
	if sshSrv == nil {
		return nil
	}
	m.ssh = sshSrv
	if m.cfg.LM != nil {
		m.cfg.LM.attachSSH(sshSrv)
		if coreenv.Get("ze.ssh.ephemeral") != "" && !infra.ExtractSSHConfig(m.cfg.ConfigTree).HasConfig {
			m.cfg.LM.setEphemeralSSHAddr(sshSrv.Address())
		}
	}
	stop := func() error {
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		return sshSrv.Stop(shutdownCtx)
	}
	if _, err := m.owner.OnStop(stop); err != nil {
		// Stop snapshots unordered hooks before invoking them. A Stage 2 start
		// already admitted must close its refused resource before releasing
		// m.mu, so the seal callback joins it in either callback order.
		m.refusedCleanup = errors.Join(m.refusedCleanup, stop())
	}
	return nil
}

// SSH returns the hub-owned SSH server started at Stage 2, or nil.
func (m *hubManagementOwner) SSH() sshServer {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.ssh
}

// AttachReactor attaches reactor-specific lifecycle (BGP GR marker + restart/
// reboot upgrade) and lazy login-warning / response-formatter callbacks without
// creating, rebuilding, or tearing down AAA or SSH.
func (m *hubManagementOwner) AttachReactor(params infra.HookParams) {
	m.mu.Lock()
	stopped := m.stopped
	m.mu.Unlock()
	if stopped {
		return
	}
	infraSetup(params, &m.callbacks)
}

// startHubManagement builds the daemon's single boot-owned AAA bundle, installs
// fail-closed AAA dispatch on owner.Dispatcher(), enforces SSH source access
// lists, and starts the unified SSH server through the sshBuild compile-out
// seam. Never waits for firewall or routing protocols.
func startHubManagement(owner *pluginserver.Server, cfg hubManagementConfig, callbacks *hubReactorCallbacks) sshServer {
	log := slogutil.Logger("daemon.startup")

	// Warn on every ze:bcrypt canonical leaf that holds a non-bcrypt value.
	if cfg.ConfigTree != nil {
		if schema, schemaErr := zeconfig.YANGSchema(); schemaErr == nil {
			for _, msg := range zeconfig.CheckBcryptLeaves(cfg.ConfigTree, schema) {
				log.Warn("password leaf format invalid", "detail", msg)
			}
		}
	}

	// Resolve the accepted generation once. A source error is fail closed:
	// SSH is not constructed, and the initial bundle build receives neither
	// local users nor a callback.
	var users []aaa.UserCredential
	usersReady := true
	aaaLiveUsers := cfg.LiveUsers
	if cfg.LiveUsers != nil {
		var liveErr error
		users, liveErr = cfg.LiveUsers()
		if liveErr != nil {
			log.Warn("live local user source unavailable", "error", liveErr)
			users = nil
			usersReady = false
			aaaLiveUsers = nil
		}
	}

	// Build AAA on the daemon's single boot-owned attempt.
	bundle := aaaBundle.Load()
	if bundle == nil && claimAAABundleBoot() {
		var buildErr error
		bundle, buildErr = buildAAABundle(cfg.ConfigTree, users, aaaLiveUsers, log)
		if buildErr != nil {
			log.Error("AAA backend build failed, that backend cannot authenticate", "error", buildErr)
		}
		registerAAAAccountingProvider(bundle)
		swapAAABundle(bundle, log)
	}

	// Install fail-closed AAA authorization and accounting on the shared
	// dispatcher BEFORE opening any SSH listener.
	if owner != nil {
		if d := owner.Dispatcher(); d != nil {
			installHubAAADispatch(d)
			log.Info("authorization configured", "source", "live aaa bundle")
			if bundle != nil && bundle.Accountant != nil {
				log.Info("AAA accounting enabled")
			}
		}
	}

	// Plan SSH startup (enforcing allow-from/deny-from fail-closed BEFORE
	// opening the listening socket). A dropped environment/ssh block keeps
	// both configured SSH and ze.ssh.ephemeral down (AC-33).
	sshExcluded := cfg.LM != nil && cfg.LM.isSSHExcluded()
	sshCfg, sshSourceAccess, sshDown := planSSHStartup(cfg.ConfigTree, sshExcluded, true, cfg.ConfigPath)
	if sshDown != nil {
		reportServiceNotStarted(log, os.Stderr, *sshDown)
	}
	ephemeralFile := ""
	if !sshExcluded {
		ephemeralFile = coreenv.Get("ze.ssh.ephemeral")
	}

	if !sshCfg.HasConfig {
		return nil
	}
	if !usersReady {
		return nil
	}
	if bundle == nil {
		return nil
	}
	if sshBuild == nil {
		return nil
	}
	var liveVerify liveVerifyFunc
	if cfg.LiveVerify != nil {
		liveVerify = cfg.LiveVerify()
	}
	return sshBuild(&sshBuildInputs{
		Config:           sshCfg,
		Tree:             cfg.ConfigTree,
		Users:            users,
		UsersFunc:        aaaLiveUsers,
		Authenticator:    liveAAABundleAuthenticator{},
		Authorizer:       liveAAABundleAuthorizer{},
		Recorder:         cfg.Recorder,
		ConfigDir:        cfg.ConfigDir,
		Storage:          cfg.Store,
		ConfigPath:       cfg.ConfigPath,
		EphemeralFile:    ephemeralFile,
		APIServer:        owner,
		Callbacks:        callbacks,
		ConfigOwner:      cfg.Mutations,
		SourceAccess:     sshSourceAccess,
		LiveVerify:       liveVerify,
		ReloadWithOrigin: newReloadWithOriginFunc(cfg.Mutations),
		Follower:         cfg.Follower,
		Log:              log,
	})
}

// infraSetup narrows the protocol-reactor hook strictly to reactor GR restart/
// reboot lifecycle attachment and lazy login-warning / response-formatter
// callbacks. It never creates, rebuilds, or tears down SSH or AAA.
func infraSetup(params infra.HookParams, callbacks *hubReactorCallbacks) {
	if callbacks != nil {
		callbacks.Attach(params.CollectLoginWarnings, params.FormatResponseData)
	}
	r := params.Reactor
	if r == nil {
		return
	}
	r.SetPostStartFunc(func() {
		if d := r.Dispatcher(); d != nil {
			installHubAAADispatch(d)
		}
		// The local marker must be durable before the command succeeds. RFC 4724
		// then requires a silent disconnect so peers can retain the routes.
		// Install preparation, restart and reboot together under lifecycleMu so a
		// concurrent request cannot pair the GR marker writer with a pre-BGP stop.
		if params.APIServer != nil {
			if apiSrv := params.APIServer(); apiSrv != nil {
				apiSrv.SetCapabilityRestartLifecycle(func(caps []plugin.InjectedCapability) {
					infra.ReserveGRMarker(caps, params.Store)
				}, func(ctx context.Context, caps []plugin.InjectedCapability, recoveryID string) error {
					if err := ctx.Err(); err != nil {
						return err
					}
					return infra.PrepareGRMarker(caps, params.Store, recoveryID)
				}, func() {
					requestRestartStop(rpc.DrainRestartInPlace)
					r.StopForRestart()
				}, func() {
					requestRebootStop(r.StopForRestart)
				})
			}
		}
	})
}
