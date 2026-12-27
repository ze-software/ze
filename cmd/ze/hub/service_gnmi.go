// Design: ai/rules/plugins.md -- ze_gnmi compile-out seam
//
// The gNMI side of the compile-out seam (see gnmi_infra.go). This file is the
// only hub code that imports internal/component/gnmi; absent ze_gnmi, the seam
// hooks stay nil and the linker can drop the gNMI service, schema, and show RPC.

//go:build ze_gnmi

package hub

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/component/api"
	"github.com/ze-software/ze/internal/component/authz"
	"github.com/ze-software/ze/internal/component/cli"
	zeconfig "github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/storage"
	yangloader "github.com/ze-software/ze/internal/component/config/yang"
	zegnmi "github.com/ze-software/ze/internal/component/gnmi"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/authlimit"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/sourceaccess"
	"github.com/ze-software/ze/internal/core/vrffollow"
	"github.com/ze-software/ze/internal/core/vrfnet"
)

var activeGNMINotifier *zegnmi.ChangeNotifier

type builtGNMIServer struct {
	srv    *zegnmi.Server
	cancel context.CancelFunc
}

var (
	_ sourceAccessUpdatable = (*builtGNMIServer)(nil)
	_ Reconfigurable        = (*builtGNMIServer)(nil)
)

func (s *builtGNMIServer) Addresses() []vrfnet.Endpoint {
	if s == nil {
		return nil
	}
	if s.srv == nil {
		return nil
	}
	return s.srv.Addresses()
}

func (s *builtGNMIServer) Reconfigure(ctx context.Context, endpoints []vrfnet.Endpoint) error {
	if s == nil {
		return errors.New("gNMI server is not running")
	}
	if s.srv == nil {
		return errors.New("gNMI server is not running")
	}
	return s.srv.Reconfigure(ctx, endpoints)
}

func (s *builtGNMIServer) SetSourceAccess(p *sourceaccess.Policy) {
	if s == nil {
		return
	}
	if s.srv == nil {
		return
	}
	s.srv.SetSourceAccess(p)
}

func (s *builtGNMIServer) Stop() {
	if s.srv != nil {
		s.srv.Stop()
	}
	if s.cancel != nil {
		s.cancel()
	}
	zegnmi.RegisterGlobal(nil)
}

func gnmiBuildImpl(in *gnmiBuildInputs) gnmiServer {
	if in == nil || in.Tree == nil {
		return nil
	}

	// Resolve auth-mode, secret, and TLS paths through the always-on shared
	// resolvers so the boot-time management-listener guard, doctor checks, and
	// this builder agree on every setting.
	gnmiResolvedCfg, gnmiEnabled := zeconfig.ResolveGNMIConfig(in.Tree)
	gnmiTLSCert, gnmiTLSKey := zeconfig.GNMITLSPaths(in.Tree)

	endpoints := in.Endpoints
	if len(endpoints) == 0 {
		if !gnmiEnabled {
			return nil
		}
		var resolveErr error
		endpoints, resolveErr = resolveServiceListeners(svcGNMI, in.Tree, listenerResolveInputs{
			Logger: slogutil.Logger("gnmi"),
		})
		// refuse-by-default: guards runYANGConfig -- returning nil leaves gNMI unstarted on a listener resolution failure
		if resolveErr != nil {
			reportServiceNotStarted(slogutil.Logger("gnmi"), os.Stderr, notStarted(serviceNameGNMI, asOperErr(resolveErr, serviceNameGNMI)))
			return nil
		}
	}
	if len(endpoints) == 0 {
		return nil
	}

	localUsers := in.LocalUsers
	if localUsers == nil {
		localUsers = liveAcceptedLocalUsers
	}
	authenticator := in.Authenticate
	if authenticator == nil {
		authenticator = liveAAABundleAuthenticator{
			fallback: &authz.LocalAuthenticator{UsersFunc: localUsers},
		}
	}
	authorizer := in.Authorizer
	if authorizer == nil {
		authorizer = liveAAABundleAuthorizer{}
	}

	sourceAccess := in.SourceAccess
	if sourceAccess == nil {
		gnmiSettings, _ := zeconfig.ExtractGNMISettings(in.Tree)
		var policyErr error
		sourceAccess, policyErr = sourceaccess.Build(
			"environment gnmi",
			gnmiSettings.AllowFrom,
			gnmiSettings.DenyFrom,
			zeconfig.PolicyLookup(in.Tree),
		)
		// refuse-by-default: guards runYANGConfig -- returning nil leaves gNMI unstarted on a source-access policy build failure
		if policyErr != nil {
			reportServiceNotStarted(slogutil.Logger("gnmi"), os.Stderr, notStarted(serviceNameGNMI, blockUnservable(serviceNameGNMI, "environment gnmi", in.ConfigPath, policyErr)))
			return nil
		}
	}

	// The server reads the TLS files itself, before it listens, and refuses to
	// serve when they cannot be read or parsed (zegnmi tls.go). Reading them
	// here left an empty PEM on a read error, and the server then served clear
	// text over a config that asked for TLS.
	gnmiCfg := zegnmi.Config{
		Listeners:     endpoints,
		Follower:      in.Follower,
		AuthMode:      gnmiResolvedCfg.EffectiveAuthMode(),
		Secret:        gnmiResolvedCfg.Secret,
		CertFile:      gnmiTLSCert,
		KeyFile:       gnmiTLSKey,
		AuditRecorder: in.Recorder,
		Authenticator: authenticator,
		LocalUsers:    localUsers,
		Authorizer:    authorizer,
		RateLimiter:   authlimit.NewDefault(),
		SourceAccess:  sourceAccess,
	}

	gnmiCtx, gnmiCancel := context.WithCancel(context.Background())
	gnmiSessions := buildGNMISessionManager(in.Store, in.ConfigPath, in.ReloadAfterCommit)
	if in.ReloadWithOrigin != nil {
		gnmiSessions.SetCommitOriginHook(in.ReloadWithOrigin)
	}
	go gnmiSessions.RunCleanup(gnmiCtx)

	activeGNMINotifier = zegnmi.NewChangeNotifier()
	treeFn := in.TreeFn
	if treeFn == nil {
		treeFn = func() *zeconfig.Tree { return in.Tree }
	}
	gnmiSrv := zegnmi.NewServer(gnmiCfg, treeFn, gnmiSessions, yangloader.DefaultLoader, activeGNMINotifier)
	if reg := registry.GetMetricsRegistry(); reg != nil {
		gnmiSrv.SetMetricsRegistry(reg)
	}
	zegnmi.RegisterGlobal(gnmiSrv)

	serveFailed := make(chan error, 1)
	go serveGNMI(vrffollow.WithWait(gnmiCtx), gnmiSrv, serveFailed)
	readyCtx, readyCancel := context.WithTimeout(context.Background(), 5*time.Second)
	bindErr := waitForGNMIBind(readyCtx, gnmiSrv, serveFailed)
	readyCancel()
	if bindErr == nil {
		for _, ep := range gnmiSrv.Addresses() {
			fmt.Fprintf(os.Stderr, "gNMI server listening on %s\n", ep)
		}
		return &builtGNMIServer{srv: gnmiSrv, cancel: gnmiCancel}
	}
	if errors.Is(bindErr, errGNMIBindPending) {
		fmt.Fprintln(os.Stderr, opererr.New(
			"gNMI server has not bound on "+strings.Join(endpointTexts(endpoints), ", ")+" yet",
			"a listener in a named network instance may still be waiting for its VRF device",
			"run ze show doctor to see which gNMI listener is waiting").Error())
		return &builtGNMIServer{srv: gnmiSrv, cancel: gnmiCancel}
	}
	// Serve returned before it bound: the TLS material did not load, or an
	// address did not bind. Nothing listens, so nothing is served in clear
	// text. The daemon keeps running without gNMI, as it does for the other
	// management listeners; serveGNMI logged the error at Error.
	gnmiCancel()
	zegnmi.RegisterGlobal(nil)
	activeGNMINotifier = nil
	fmt.Fprintln(os.Stderr, "error:", bindErr.Error())
	return nil
}

func gnmiReloadNotifyImpl() {
	if activeGNMINotifier != nil {
		activeGNMINotifier.NotifyConfigReload()
	}
}

// errGNMIBindPending is waitForGNMIBind's answer when the server neither
// bound nor failed before the wait ended.
var errGNMIBindPending = errors.New("gNMI server has not bound yet")

// serveGNMI runs the gNMI server's Serve in a background goroutine and hands
// its error to failed, which MUST be buffered for one value: nothing may be
// reading it once the builder has returned. This is a one-time component
// startup, not a per-event goroutine.
func serveGNMI(ctx context.Context, srv *zegnmi.Server, failed chan<- error) {
	serveErr := srv.Serve(ctx)
	if serveErr == nil {
		return
	}
	failed <- serveErr
	// The refusal carries the doctor code the gnmi-tls-material check reports,
	// so the log line and `ze doctor` name the same cause (zegnmi doctor.go).
	if refusal, ok := errors.AsType[*opererr.Error](serveErr); ok {
		slogutil.Logger("gnmi.server").LogAttrs(ctx, slog.LevelError, refusal.Problem(),
			refusal.LogAttrs(slog.String("code", zegnmi.CodeDoctorGNMITLSMaterial))...)
		return
	}
	slogutil.Logger("gnmi.server").Error("gNMI server error", "error", serveErr)
}

// waitForGNMIBind polls until the gNMI server has a bound address, Serve
// returns, or ctx expires. It answers nil once bound, Serve's error when Serve
// returned first, and errGNMIBindPending when ctx expired first.
func waitForGNMIBind(ctx context.Context, srv *zegnmi.Server, failed <-chan error) error {
	for {
		if addr := srv.Address(); addr != "" {
			return nil
		}
		select {
		case serveErr := <-failed:
			return serveErr
		case <-ctx.Done():
			return errGNMIBindPending
		case <-time.After(10 * time.Millisecond):
		}
	}
}

// buildGNMISessionManager creates a ConfigSessionManager for gNMI Set operations.
// Same factory + hooks as the API session manager. It lives behind ze_gnmi
// because gNMI is its only caller; an always-on copy would be dead code in a
// no-gnmi build.
func buildGNMISessionManager(store storage.Storage, configPath string, reloadAfterCommit func() error) *api.ConfigSessionManager {
	sessions := api.NewConfigSessionManager(func() (api.ConfigEditor, error) {
		ed, err := cli.NewEditorWithStorage(store, configPath)
		if err != nil {
			return nil, fmt.Errorf("create editor: %w", err)
		}
		return ed, nil
	})
	sessions.SetValidationHook(configValidationHookWithStore(store != nil, configPath))
	sessions.SetCommitHook(reloadAfterCommit)
	sessions.SetConfirmWindow(daemonConfirmWindow.Load)
	return sessions
}
