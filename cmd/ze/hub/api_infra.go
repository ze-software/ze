// Design: ai/rules/plugins.md -- compile-out-able services (feature-gate)
// Related: api.go -- always-on API helpers (engine, auth, config-validation hook, buildAPIShared)
//
// API compile-out seam. REST and gRPC are independent encodings, each
// compile-out-able via its own build tag (ze_rest / ze_grpc) so an operator can
// ship gRPC-without-REST or vice-versa. They SHARE one API engine + config
// session manager (built always-on by buildAPIShared, using only the parent
// internal/component/api package and other always-on helpers), then each gated
// transport builds its own server from that shared state.
//
// This always-on file declares the generic seam surface; service_rest.go
// (ze_rest) and service_grpc.go (ze_grpc) install their build hooks via
// register_rest.go / register_grpc.go. With a transport's tag off its hook is
// nil, its server is not built, and its package (internal/component/api/rest or
// /grpc, plus its YANG schema) is linked nowhere -- so the linker drops it.
//
// The PARENT package internal/component/api (ConfigSessionManager, shared types)
// and the base api-server YANG (api-server { token }) stay always-on: gNMI and
// other surfaces use the parent, and the base parent must exist for the gated
// rest{}/grpc{} schema containers to merge into. See plan/spec-feature-gate-6-api.md.

package hub

import (
	"context"

	"github.com/ze-software/ze/internal/component/api"
	zeconfig "github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/storage"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/audit"
	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/sourceaccess"
)

// resolveAPIListeners resolves each API transport's enable flag, effective
// listen addresses, shared token and gRPC TLS pair from env vars and the config
// tree, applying the same precedence and YANG refine defaults the gated
// builders (service_rest.go, service_grpc.go) use to bind. It is always-on so
// the boot-time management-listener guard can see the API's (address, auth)
// pairs before anything binds, and the builders consume the same struct, so
// exactly one resolver exists.
//
// ok=true means at least one transport will bind. ze.api-server.token is
// applied by the caller, which keeps that env value for the reload path
// (mgmt_auth_reload.go); the config token wins over it, unchanged.
//
// It is the strict form, which a reload uses: a transport whose listen
// variable does not parse refuses the whole answer, so a reload that carries
// it is refused and the running listeners keep what they serve. The start path
// asks planAPIListeners, which leaves that transport down and answers the
// other.
func resolveAPIListeners(tree *zeconfig.Tree) (zeconfig.APIConfig, bool, error) {
	cfg, ok, down := planAPIListeners(tree)
	if len(down) > 0 {
		return zeconfig.APIConfig{}, false, down[0].problem
	}
	return cfg, ok, nil
}

// planAPIListeners is the one rule resolveAPIListeners states, judged one
// transport at a time for a daemon start. A transport whose listen variable
// (ze.api-server.rest.listen, ze.api-server.grpc.listen) does not parse is not
// started: it is answered off, with no address, and named in down with its
// fix. The other transport is answered as it resolves, and ok says whether any
// transport will bind. A start never binds the addresses the config names in
// place of a variable that outranks them.
func planAPIListeners(tree *zeconfig.Tree) (cfg zeconfig.APIConfig, ok bool, down []serviceNotStarted) {
	return planAPIListenersForStart(tree, nil)
}

// planAPIListenersForStart resolves REST and gRPC listener startup while
// respecting excludedBlocks from LoadConfigForStart. When a transport's config
// block was dropped at start, environment variables never reopen that listener.
func planAPIListenersForStart(tree *zeconfig.Tree, excludedBlocks map[string]bool) (cfg zeconfig.APIConfig, ok bool, down []serviceNotStarted) {
	// Two questions, deliberately asked separately (see ExtractAPISettings).
	//
	// SETTINGS (token, cors-origin, the gRPC TLS pair, source access lists,
	// and the addresses each transport names) apply whenever the block exists,
	// whatever said START. Gating them on `enabled` discarded the operator's
	// instruction when ze.api-server.rest.enabled or ze.api-server.grpc.enabled
	// started the transport: the daemon then refused to boot naming the token
	// the operator had written, bound the default address over the
	// address the block named, or served gRPC in clear while that token crossed
	// the wire (ai/rules/protocol.md).
	cfg, _ = zeconfig.ExtractAPISettings(tree)

	if excludedBlocks[blockPathREST] {
		cfg.RESTOn = false
		cfg.REST = nil
	} else {
		// START comes only from a transport that asks for a listener, so a block
		// whose rest{} says nothing still means "config does not start REST".
		// cfg.RESTOn carries the config half of that answer, and the enable
		// variable below the environment half.
		if env.IsEnabled("ze.api-server.rest.enabled") && !cfg.RESTOn {
			cfg.RESTOn = true
			// No rest{} block at all, so nothing named an address: bind the same
			// default extractAPIServerList synthesizes for a transport that names
			// no server.
			if len(cfg.REST) == 0 {
				cfg.REST = []zeconfig.APIListenConfig{{Host: zeconfig.APIDefaultHost, Port: zeconfig.APIDefaultRESTPort}}
			}
		}
		if listen := env.Get("ze.api-server.rest.listen"); listen != "" && cfg.RESTOn {
			host, port, problem := splitListenHostPort(serviceNameREST, "ze.api-server.rest.listen", listen, zeconfig.APIDefaultRESTListen)
			if problem == nil {
				// Env-var override replaces the config-provided list with one entry.
				cfg.REST = []zeconfig.APIListenConfig{{Host: host, Port: port}}
			} else {
				down = append(down, notStarted(serviceNameREST, problem))
				cfg.RESTOn = false
				cfg.REST = nil
			}
		}
	}

	if excludedBlocks[blockPathGRPC] {
		cfg.GRPCOn = false
		cfg.GRPC = nil
	} else {
		if env.IsEnabled("ze.api-server.grpc.enabled") && !cfg.GRPCOn {
			cfg.GRPCOn = true
			if len(cfg.GRPC) == 0 {
				cfg.GRPC = []zeconfig.APIListenConfig{{Host: zeconfig.APIDefaultHost, Port: zeconfig.APIDefaultGRPCPort}}
			}
		}
		if listen := env.Get("ze.api-server.grpc.listen"); listen != "" && cfg.GRPCOn {
			host, port, problem := splitListenHostPort(serviceNameGRPC, "ze.api-server.grpc.listen", listen, zeconfig.APIDefaultGRPCListen)
			if problem == nil {
				cfg.GRPC = []zeconfig.APIListenConfig{{Host: host, Port: port}}
			} else {
				down = append(down, notStarted(serviceNameGRPC, problem))
				cfg.GRPCOn = false
				cfg.GRPC = nil
			}
		}
	}

	return cfg, cfg.RESTOn || cfg.GRPCOn, down
}

// apiGuardAddrs returns the addresses the API will actually bind: a transport
// that does not start contributes none. The address list of a dormant transport
// is parsed (ExtractAPISettings) and must never reach the management-listener
// guard, which would refuse a listener nothing binds.
func apiGuardAddrs(cfg zeconfig.APIConfig) []string {
	var addrs []string
	if cfg.RESTOn {
		addrs = append(addrs, apiListenToAddrs(cfg.REST)...)
	}
	if cfg.GRPCOn {
		addrs = append(addrs, apiListenToAddrs(cfg.GRPC)...)
	}
	return addrs
}

// apiBuildInputs carries the generic inputs the API seam needs. No
// internal/component/api/rest or /grpc type crosses it; every field is an
// always-on type resolved by the hub.
type apiBuildInputs struct {
	Config     zeconfig.APIConfig
	Server     *pluginserver.Server
	Store      storage.Storage
	ConfigPath string

	// Authentication returns one accepted API credential and authorization
	// generation per request. Reload swaps its backing state atomically.
	Authentication   api.AuthenticationProvider
	ReloadHook       func() error
	ReloadOriginHook func(sourceaccess.CommitOrigin) error
	VerifyHook       api.ConfigVerifyHook
	Recorder         audit.Recorder
	RESTSourceAccess *sourceaccess.Policy
	GRPCSourceAccess *sourceaccess.Policy
}

// apiShared is the engine, config session manager, and accepted authentication
// provider shared by both transports.
type apiShared struct {
	Engine         *api.APIEngine
	Sessions       *api.ConfigSessionManager
	Authentication api.AuthenticationProvider
}

// apiServerHandle is one built transport: the running server as Reconfigurable
// (so the always-on listenerMigrator drives it without naming a server type)
// plus its shutdown. A zero handle (nil Server) means the transport was not
// enabled in config. The hub MUST join Shutdown before its store closes and
// MUST retain any returned cleanup failure in the daemon exit result.
type apiServerHandle struct {
	Server   Reconfigurable
	Shutdown func(context.Context) error
}

// restBuild / grpcBuild are installed by register_rest.go / register_grpc.go
// under //go:build ze_rest / ze_grpc. Either is nil when that transport is
// compiled out, in which case the hub skips it.
var (
	restBuild func(*apiBuildInputs, *apiShared) (apiServerHandle, error)
	grpcBuild func(*apiBuildInputs, *apiShared) (apiServerHandle, error)
)
