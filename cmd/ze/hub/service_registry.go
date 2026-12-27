// Design: ai/rules/plugins.md -- compile-out-able services (feature-gate)
//
// Construction registry for optional, compile-out-able daemon services. A
// feature registers a serviceFactory from an init() guarded by its
// //go:build ze_<feature> tag; the hub iterates the registry at startup and
// never imports the service package directly from always-on code. With a
// feature's tag off, its registration file is not compiled, the factory is not
// registered, and the service package is linked nowhere always-on -- so the Go
// linker drops it (smaller binary, smaller attack surface).
//
// The looking-glass factory (the pilot) lives in a //go:build ze_lg file.
// See plan/spec-feature-gate-0-umbrella.md for the umbrella design and
// plan/spec-feature-gate-1-lg.md for this pilot.

package hub

import (
	"context"
	"net/netip"

	"github.com/ze-software/ze/internal/component/aaa"
	"github.com/ze-software/ze/internal/component/authz"
	"github.com/ze-software/ze/internal/component/command"
	zeconfig "github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/component/plugin"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/component/resolve"
	"github.com/ze-software/ze/internal/core/audit"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/sourceaccess"
	"github.com/ze-software/ze/internal/core/vrffollow"
	"github.com/ze-software/ze/internal/core/vrfnet"
)

// Service is one optional daemon service built through the construction
// registry. It reuses the existing Reconfigurable listener-migration contract
// (so the listenerMigrator can drive it unchanged) and adds a name (for routing
// to the right migrator slot) and shutdown.
type Service interface {
	Reconfigurable // names each listener by its network instance and address
	Name() string
	Shutdown(ctx context.Context) error
}

// serviceDeps carries the generic runtime dependencies a factory may need. No
// field is service-specific in TYPE; per-service resolved bindings (e.g. the
// looking-glass listen addresses) are plain values resolved by the always-on
// hub and handed in. The struct grows as services are converted; it never
// imports a service package.
//
// It reaches every factory as a POINTER. The struct is past the gocritic
// hugeParam threshold, so a value parameter would copy it once per factory, and
// a factory MUST NOT write to it: buildServices hands the same struct to every
// registered factory in turn, so a field one factory rewrote would reach the
// next one changed.
type serviceDeps struct {
	Store      storage.Storage
	ConfigPath string
	ConfigTree *zeconfig.Tree
	Resolvers  *resolve.Resolvers
	// Follower delivers kernel VRF device notifications to listeners bound in a
	// named network instance.
	Follower *vrffollow.Follower
	// Dispatch is the unified command dispatcher (plugin.CommandDispatcher). It
	// stays generic infrastructure -- the plugin package, not a service package
	// -- so the always-on registry still names no service type. A service adapts
	// it (rendering typed *plugin.Response at its edge via .JSON) internally.
	Dispatch plugin.CommandDispatcher
	// LineResolver is the resolver of the dispatcher Dispatch runs on
	// (pluginserver.Dispatcher.LineResolver): a service that builds a formatter
	// for a line it dispatches reads the line with it, as the dispatcher does.
	LineResolver command.CommandResolver
	// Streams serves raw and interactive live commands under shared admission
	// with the same trusted identity. Nil callbacks leave one-shot paths available.
	Streams plugin.CommandStreamHandlers

	// Looking-glass resolved binding. LGListeners is one entry per listener,
	// with what its server entry says about TLS (lg_transport.go). Empty means
	// nothing starts a looking glass. LGAuthMode is the validated mode ("open",
	// "secret", "user") and LGSecret is the shared secret in secret mode.
	LGListeners []lgListener
	LGAuthMode  string
	LGSecret    string
	// LGCertificate names an entry in the PKI store to serve on the looking
	// glass listeners that serve TLS. Empty selects the self-signed certificate. A plain string (no pki
	// type crosses this boundary); the factory resolves it through
	// pki.ServerTLSMaterial.
	LGCertificate string
	// LGNextHopRanges names ranges of next-hop addresses for the looking glass,
	// keyed by the range (zeconfig.ExtractLGNextHopRanges). It is read whether
	// or not the config says `enabled true`. A standard-library type, so no lg
	// type crosses this boundary. Nil names nothing.
	LGNextHopRanges map[netip.Prefix]string
	// LGSourceAccess is the compiled looking-glass source-address access list.
	LGSourceAccess *sourceaccess.Policy

	// Web resolved bindings. These stay generic: no internal/component/web type
	// crosses the always-on registry boundary.
	WebEnabled   bool
	WebAddrs     []string
	WebEndpoints []vrfnet.Endpoint
	InsecureWeb  bool
	// WebCertificate names an entry in the PKI store to serve on HTTPS. Empty
	// selects the self-signed certificate. A plain string (no pki type crosses
	// this boundary); the factory resolves it through pki.ServerTLSMaterial.
	WebCertificate  string
	WebSourceAccess *sourceaccess.Policy
	Authorizer      aaa.Authorizer
	Recorder        audit.Recorder
	ConfigOwner     *configMutationOwner
	// PowerUsers is the zefs break-glass account, read once by the hub. Those
	// credentials live in the blob store, so no reload changes them and a
	// snapshot is correct. It reaches the factory rather than being re-read
	// there because the hub already merged it into LocalUsersLive below: two
	// reads of one database can disagree, and a factory that granted a login
	// from its own read and then revoked it against the hub's would lock the
	// break-glass account out of the surface it exists to recover. A factory
	// uses it to NAME those accounts, never to decide who may log in.
	PowerUsers []authz.UserConfig
	// LocalUsersLive returns credentials from the accepted local identity
	// generation. A reload stages provider-backed users separately, then atomically
	// replaces this source with the matching authorization policy on success.
	// Errors deny rather than falling back to a snapshot.
	//
	// It answers the serve-or-not question once at construction and is consulted
	// for each login and session check. The same accepted closure reaches AAA,
	// SSH, API, and web, so those surfaces cannot disagree about the active
	// generation.
	LocalUsersLive    func() ([]authz.UserConfig, error)
	EventRing         *pluginserver.EventRing
	WebPortalServices []webPortalService
	// WebArgumentTree attaches live daemon argument hints on a request-owned
	// overlay. Nil is the web-only mode with no daemon argument producers.
	WebArgumentTree func(*command.Node, command.ArgumentQuery) *command.Node
	// OperationalCommand recognizes the live dispatch registrations before an
	// editor convenience can change modes. It never grants authorization.
	OperationalCommand func(string) bool
	// WebLiveVerify executes non-mutating live plugin verification for web
	// `commit verify` without exposing pluginserver directly to the web package.
	WebLiveVerify liveVerifyFunc

	// MCP resolved bindings + command source (all generic types). Consumed only
	// by the ze_mcp-gated factory (service_mcp.go); populated always-on so a
	// no-mcp build neither names a zemcp type nor leaves an unused local. A
	// pointer because a nil MCP is the not-configured skip, which no value of
	// the struct can state.
	MCP *mcpServiceDeps
}

// mcpServiceDeps carries everything the MCP factory needs, all generic-typed so
// no internal/component/mcp type crosses the always-on registry boundary. The
// always-on hub resolves these (listen addrs, secret, the YANG MCPListenConfig,
// the MCP-surface dispatcher, the neutral command metadata source, and the
// audit recorder); the gated factory converts them into zemcp types.
type mcpServiceDeps struct {
	Addrs            []string
	Endpoints        []vrfnet.Endpoint
	Secret           string
	Config           zeconfig.MCPListenConfig
	ConfigOK         bool
	Dispatch         plugin.CommandDispatcher
	Commands         func() ([]commandMeta, error)
	Recorder         audit.Recorder
	LoginServiceGate func(username, service string) error
	SourceAccess     *sourceaccess.Policy
}

// serviceFactory builds (and starts) one service from deps. It returns a nil
// Service when the service is not configured/enabled -- that is NOT an error.
// A non-nil error means the build failed unexpectedly; the hub logs and skips.
type serviceFactory func(deps *serviceDeps) (Service, error)

type serviceMigratorWire func(*listenerMigrator, Service)

type namedFactory struct {
	name         string
	factory      serviceFactory
	wireMigrator serviceMigratorWire
}

type builtService struct {
	Service
	wireMigrator serviceMigratorWire
}

// serviceFactories is appended to by registerService from build-tag-gated
// init() functions. Order is registration order (deterministic per build).
var serviceFactories []namedFactory

// registerService records a factory under name. Called from a
// //go:build ze_<feature> init(); absent that tag, the call is not compiled.
// The registration owns any listener-migrator wiring, so the always-on registry
// does not grow a switch over every optional service.
func registerService(name string, f serviceFactory, wireMigrator serviceMigratorWire) {
	serviceFactories = append(serviceFactories, namedFactory{name: name, factory: f, wireMigrator: wireMigrator})
}

// buildServices builds every registered service. Factories returning a nil
// Service (not configured) are skipped; build errors are logged and skipped,
// matching the prior best-effort service startup.
//
// deps MUST NOT be nil, and every factory reads the same struct.
func buildServices(deps *serviceDeps) []builtService {
	logger := slogutil.Logger("daemon.services")
	var built []builtService
	for _, nf := range serviceFactories {
		svc, err := nf.factory(deps)
		if err != nil {
			logger.Warn("service build failed", "service", nf.name, "error", err)
			continue
		}
		if svc == nil {
			continue
		}
		built = append(built, builtService{Service: svc, wireMigrator: nf.wireMigrator})
	}
	return built
}

// registerBuiltService wires a built service into the listenerMigrator through
// the hook supplied by that service's build-tag-gated registration.
func registerBuiltService(lm *listenerMigrator, svc builtService) {
	if svc.wireMigrator != nil {
		svc.wireMigrator(lm, svc.Service)
	}
}
