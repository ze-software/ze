// Design: docs/architecture/hub-architecture.md -- infrastructure server setup
// Related: main.go -- hub entry point calls infra.SetHook before engine start

package hub

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/component/config/infra"

	"github.com/ze-software/ze/internal/component/aaa"
	zeconfig "github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/audit"
	coreenv "github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/sourceaccess"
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

// setupInfraHook registers infrastructure with the daemon's actual stop owner.
// mutations is the daemon-owned config commit/reload lifetime threaded into
// SSH editors and uploads. Its starting state refuses until main binds runtime.
// liveUsers reads the accepted local identity generation used by the AAA chain
// and optional SSH. It never reads the candidate ConfigProvider.
// owner MUST be the fresh hub server, before engine/plugin startup. Its seal
// callback joins a constructor racing Stop; resource hooks need no ordering.
func setupInfraHook(owner *pluginserver.Server, recorder audit.Recorder, mutations *configMutationOwner, liveUsers func() ([]aaa.UserCredential, error), lm *listenerMigrator) {
	var builders sync.Mutex
	var stopped bool
	// builders protects the result of cleanup refused by OnStop. The seal
	// callback joins that builder and returns its failure to the same stop.
	var refusedCleanup error
	if _, err := owner.OnStop(func() error {
		builders.Lock()
		defer builders.Unlock()
		stopped = true
		return refusedCleanup
	}); err != nil {
		panic("BUG: infrastructure hook registered after daemon stop")
	}
	infra.SetHook(func(params infra.HookParams) {
		builders.Lock()
		defer builders.Unlock()
		if stopped {
			return
		}
		sshExcluded := lm != nil && lm.isSSHExcluded()
		sshSrv := infraSetup(params, recorder, mutations, liveUsers, sshExcluded)
		if sshSrv == nil {
			return
		}
		// A reload that changes the SSH listener list moves the server
		// through the listener migration. A nil lm is a test that drives
		// the hook without a reload path.
		if lm != nil {
			lm.attachSSH(sshSrv)
		}
		stop := func() error {
			shutdownCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			return sshSrv.Stop(shutdownCtx)
		}
		if _, err := owner.OnStop(stop); err != nil {
			// Stop snapshots unordered hooks before invoking them. A builder
			// already admitted must close its refused resource before releasing
			// the gate, so the seal callback joins it in either callback order.
			refusedCleanup = errors.Join(refusedCleanup, stop())
		}
	})
}

// infraSetup reuses the boot-owned AAA bundle for the always-on authorization,
// accounting, and optional SSH wiring. The first invocation owns the daemon's
// sole build attempt, including a failed attempt, so hook reentry cannot publish
// candidate backends before reload acceptance.
// It returns the optional SSH server handle after wiring that same bundle
// through the compile-out seam.
func infraSetup(params infra.HookParams, recorder audit.Recorder, mutations *configMutationOwner, liveUsers func() ([]aaa.UserCredential, error), sshExcludedArg ...bool) sshServer {
	log := slogutil.Logger("hub.infra")
	r := params.Reactor
	sshExcluded := len(sshExcludedArg) > 0 && sshExcludedArg[0]

	// ssh server handle; built via the seam below (nil when ssh is compiled out).
	var sshSrv sshServer
	sshCfg := params.SSHConfig
	hasSSHConfig := sshCfg.HasConfig && !sshExcluded

	// Ephemeral mode: config edit starts daemon with ze.ssh.ephemeral.
	// A dropped environment/ssh block keeps SSH down even when ephemeral mode
	// is requested in the environment.
	ephemeralFile := ""
	if !sshExcluded {
		ephemeralFile = coreenv.Get("ze.ssh.ephemeral")
	}
	if !sshExcluded && !hasSSHConfig && ephemeralFile != "" {
		sshCfg = infra.SSHExtractedConfig{
			Listen:    "127.0.0.1:0",
			HasConfig: true,
		}
		hasSSHConfig = true
	}

	var sshSourceAccess *sourceaccess.Policy
	if hasSSHConfig {
		var policyErr error
		sshSourceAccess, policyErr = sourceaccess.Build(
			"environment ssh",
			sshCfg.AllowFrom,
			sshCfg.DenyFrom,
			zeconfig.PolicyLookup(params.ConfigTree),
		)
		if policyErr != nil {
			reportServiceNotStarted(log, os.Stderr, notStarted(serviceNameSSH, blockUnservable(serviceNameSSH, "environment ssh", params.ConfigPath, policyErr)))
			hasSSHConfig = false
		}
	}

	// Resolve the accepted generation once. Its snapshot is the common
	// construction input for initial local AAA and optional SSH, while their
	// live callbacks continue to follow later atomic publications. A source
	// error is fail closed: SSH is not constructed, and an initial bundle build
	// receives neither local users nor a callback.
	var users []aaa.UserCredential
	usersReady := true
	aaaLiveUsers := liveUsers
	if liveUsers != nil {
		var liveErr error
		users, liveErr = liveUsers()
		if liveErr != nil {
			log.Warn("live local user source unavailable", "error", liveErr)
			users = nil
			usersReady = false
			aaaLiveUsers = nil
		}
	}
	// Warn on every ze:bcrypt canonical leaf that holds a non-bcrypt value.
	// `ze config validate` already surfaces this, but a daemon reload from a
	// hand-edited file (or a fleet push) bypasses validate -- the warning
	// here ensures operators see the problem in daemon logs.
	//
	// zeconfig.YANGSchema() answers the schema the process builds once per
	// module set and shares (yangSchemaCache), so this call on each reload
	// does not rebuild it. A build resolves every YANG module and is the
	// largest single cost of a start, which is why no caller builds its own.
	if params.ConfigTree != nil {
		if schema, schemaErr := zeconfig.YANGSchema(); schemaErr == nil {
			for _, msg := range zeconfig.CheckBcryptLeaves(params.ConfigTree, schema) {
				log.Warn("password leaf format invalid", "detail", msg)
			}
		}
	}

	// Build AAA only on the daemon's first boot-owned attempt. A no-BGP boot
	// installs the bundle before this hook can run; BGP auto-load must reuse that
	// exact pointer so established authorization and in-flight accounting never
	// cross a backend close or production bundle swap. A failed initial build
	// also consumes the attempt and keeps later hook reentry fail closed.
	bundle := aaaBundle.Load()
	if bundle == nil && claimAAABundleBoot() {
		var buildErr error
		bundle, buildErr = buildAAABundle(params.ConfigTree, users, aaaLiveUsers, log)
		if buildErr != nil {
			// Keep the chain that composed. See the same call in main.go: a
			// dropped backend must not take the local one with it.
			log.Error("AAA backend build failed, that backend cannot authenticate", "error", buildErr)
		}
		registerAAAAccountingProvider(bundle)
		swapAAABundle(bundle, log)
	}

	// Build the ssh server through the compile-out seam (ssh_infra.go). When
	// ssh is compiled out (ze_ssh off) sshBuild is nil and ssh is skipped; the
	// AAA/authz/accounting work above still runs for MCP/API.
	//
	// A NIL bundle means NOTHING composed: no backend built, so no account of
	// any kind can authenticate, and a listener that authenticates nobody is a
	// port rather than a service. ssh is not started.
	//
	// That state is rare and says what it means. A backend that will not build
	// is DROPPED and the chain composes without it (aaa.Build), so a keyless
	// TACACS+ server leaves the local backend in place and an operator logs in
	// against it. The chain's own rule then decides which backend answers: a
	// reject stops it, and any other error tries the next one.
	if hasSSHConfig && usersReady && bundle != nil && sshBuild != nil {
		sshSrv = sshBuild(&sshBuildInputs{
			Config:    sshCfg,
			Users:     users,
			UsersFunc: aaaLiveUsers,
			// Both are LIVE indirections over the atomic bundle slot, never
			// the fields of the bundle built above. ssh is started once and
			// reads its authenticator once, so a captured chain would keep
			// authenticating against the RADIUS or TACACS+ server the boot
			// tree named after a reload replaced it (aaa_lifecycle.go).
			//
			// No fallback here. The CHAIN is the fallback: local sits at
			// priority 200 behind TACACS+ and RADIUS, and a backend that will
			// not build is dropped rather than taking the chain with it.
			Authenticator: liveAAABundleAuthenticator{},
			Authorizer:    liveAAABundleAuthorizer{},
			Recorder:      recorder,
			EphemeralFile: ephemeralFile,
			Params:        params,
			ConfigOwner:   mutations,
			SourceAccess:  sshSourceAccess,
			Log:           log,
		})
	}

	// The post-start wiring is registered on every daemon, whatever boot
	// produced. It is what installs authorization on the shared dispatcher, and
	// a dispatcher with no authorizer allows every command, so the case this
	// used to skip -- no bundle, no profiles, no ssh -- was the one case that
	// most needed the deny.
	r.SetPostStartFunc(func() {
		d := r.Dispatcher()
		if d == nil {
			return
		}

		// The local marker must be durable before the command succeeds. RFC 4724
		// then requires a silent disconnect so peers can retain the routes.
		// Install preparation, restart and reboot together under lifecycleMu so a
		// concurrent request cannot pair the GR marker writer with a pre-BGP stop.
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

		// LIVE adapters over the atomic bundle slot, never the boot
		// bundle's own values. SetPostStartFunc runs once and no reload
		// re-enters it, so a captured authorizer keeps deciding against
		// the TACACS+ server the BOOT tree named, and a captured
		// accountant is the one swapAAABundle's Close has already
		// stopped: its enqueue then drops every record and returns no
		// error. Both are the dispatcher's FALLBACK, used whenever a
		// request carries no per-session authorizer of its own
		// (Dispatcher.isAuthorized, internal/component/plugin/server/command.go).
		//
		// The authorizer is installed UNCONDITIONALLY, which is what the
		// no-BGP path already does (installNoBGPAAADispatch, main.go).
		// The dispatcher authorizes every command when its authorizer is
		// nil, so a boot whose AAA build failed and that configured no
		// authorization profiles used to leave every dispatched command
		// allowed. liveAAABundleAuthorizer denies while the slot is
		// empty, which is the same answer the no-BGP path gives, and it
		// delegates to bundle.Authorizer once a bundle is installed --
		// including liveLocalAuthorizer, which the local backend always
		// contributes (internal/component/authz/register.go, localBackend).
		d.SetAuthorizer(liveAAABundleAuthorizer{})
		log.Info("authorization configured", "source", "live aaa bundle")

		// The accounting hook is installed unconditionally for the same
		// reason: a reload that ADDS TACACS+ accounting must reach the
		// dispatcher, and boot is not the last word on what the bundle
		// holds. A live accountant over an absent bundle answers with an
		// empty task id and costs one call. The log still reports what
		// boot found, because that is what it observed.
		d.SetAccountingHook(newLiveAAABundleAccountant())
		if bundle != nil && bundle.Accountant != nil {
			log.Info("AAA accounting enabled")
		}

		if sshSrv != nil && sshWirePostStart != nil {
			sshWirePostStart(sshSrv, &sshWireInputs{
				Reactor: r,
				Params:  params,
			})
			log.Info("SSH command executor wired")
		}
	})
	return sshSrv
}
