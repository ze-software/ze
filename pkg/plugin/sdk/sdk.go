// Design: docs/architecture/api/process-protocol.md — plugin SDK
// Detail: sdk_callbacks.go — On*/Set* callback registration methods
// Detail: sdk_engine.go — plugin-to-engine RPC methods
// Detail: sdk_dispatch.go — event loop and callback dispatch
// Detail: sdk_filter_worker.go -- the filter worker of a plugin in its own process
// Detail: sdk_types.go — re-exported RPC type aliases
// Detail: union.go — event stream correlation
// Related: ../../../internal/component/plugin/ipc/tls.go — TLS transport and auth (SendAuth, PluginAcceptor)
// Related: ../../../internal/component/plugin/process/process.go — engine-side process lifecycle (startExternal registers ExpectPlugin, forks, then Waits)
//
// Package sdk provides a high-level SDK for creating ze plugins using the
// YANG RPC protocol over a single bidirectional connection.
//
// Plugins communicate with the ze engine via a single connection (net.Pipe
// for internal plugins, TLS for external). MuxConn multiplexes bidirectional
// RPCs by distinguishing responses (verb=ok/error) from requests (verb=method).
//
// The SDK handles the 5-stage startup protocol and event loop automatically.
//
// Basic usage:
//
//	p := sdk.NewFromEnv("my-plugin")
//	p.OnEvent(func(event string) error { ... })
//	p.OnConfigure(func(sections []sdk.ConfigSection) error { ... })
//	p.Run(ctx, &sdk.Registration{
//	    Families: []sdk.FamilyDecl{{Name: "ipv4/flow", Mode: "both"}},
//	})
package sdk

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/component/plugin/ipc"
	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/network"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// callbackHandler is the uniform signature for all runtime callback handlers.
// Returns result JSON (nil for status-only OK responses) and error.
// Registered via On* methods, dispatched by both pipe and bridge event loops.
type callbackHandler func(json.RawMessage) (json.RawMessage, error)

// Plugin represents a ze plugin using the YANG RPC protocol.
type Plugin struct {
	name                string
	instanceName        string
	replayResultVersion int

	// Single bidirectional connection, multiplexed for concurrent RPCs.
	engineConn *rpc.Conn    // Underlying connection (reads/writes)
	engineMux  *rpc.MuxConn // Multiplexed for concurrent RPCs + inbound request routing

	// Direct transport bridge for internal plugins (nil for external).
	// Discovered via type assertion on conn in NewWithConn.
	// After startup, DeliverEvents bypasses the connection and callEngineRaw
	// dispatches through bridge.DispatchRPC instead of engineMux.CallRPC.
	bridge *rpc.DirectBridge

	// metrics publishes the plugin's metrics to the engine; nil until the
	// runner hands one over (ConnWithMetrics) or MetricsRegistry creates it.
	metrics *MetricsPublisher

	// reports holds the problems the plugin reports while Run drives its
	// startup handshake, until the engine accepts ready (report.go).
	reports reportHold

	// Runtime callback registry: method name -> handler.
	// On* methods register typed wrappers here. Both event loops dispatch
	// through this map -- no switch statements, no transport-specific handlers.
	// Adding a new callback = adding one On* method. Zero dispatch changes.
	callbacks map[string]callbackHandler
	// onlyForCaller names the callbacks that only read. The bridge loop does not
	// run one whose caller stopped waiting: its answer is lost, and the read can
	// have a cost for the router. Every other callback runs late, because a change
	// that is dropped without a word is worse than a late one. Set by
	// initCallbackDefaults, and only read after that.
	onlyForCaller map[string]bool
	// asyncCallbacks register connection-owned workers for callbacks that must
	// wait while ordinary events continue. Registration finishes before Run.
	asyncCallbacks map[string]asyncCallbackFactory

	// configTx decides whether a section config-rollback reaches the
	// rollback handler: only when an apply this plugin accepted is neither
	// committed nor rolled back (config_tx_gate.go).
	configTx configTxGate

	// configApplyRegistered is the guard behind the config-verify refusal: it
	// is set by OnConfigApply and by DeclareAppliesNothing, and while it is
	// false a reload that reaches this plugin is refused at verify, because
	// the plugin would accept the change and keep running the old config.
	// Guarded by mu.
	configApplyRegistered bool

	// Startup-only callbacks (stages 2, 4, post-startup). Not in the map
	// because they run during the sequential startup protocol, not the event loop.
	onConfigure     ConfigureHandler
	onShareRegistry ShareRegistryHandler
	onStarted       StartedHandler

	// onStopping runs when the event loop has ended, before Run joins the event handler
	// that still runs (OnStopping).
	onStopping func()

	// onAllPluginsReady fires via the event loop after the engine sends the
	// post-startup callback. Unlike onStarted (which runs synchronously before
	// the event loop and therefore before other phases may have loaded their
	// plugins), onAllPluginsReady runs only after every plugin across every
	// startup phase is running and both registries are frozen. This is the
	// only safe place to dispatch commands to other plugins during startup.
	onAllPluginsReady AllPluginsReadyHandler

	// onRoutingActivate fires via the event loop when the engine delivers
	// ze-plugin-callback:routing-activate in ascending configured rib/distance
	// order. Registering it automatically sets DeferRoutingActivate at Stage 1.
	onRoutingActivate RoutingActivateInputHandler
	// runCtx stores the context passed to Run so callback wrappers (such as
	// OnRoutingActivate) propagate Run's lifecycle cancellation.
	runCtx context.Context

	// Direct delivery handlers for bridge hot path (bypasses callback channel).
	// onEvent is also captured by the deliver-event/deliver-batch map entries.
	onEvent           EventHandler
	onStructuredEvent StructuredEventHandler
	onFilter          FilterEvaluator // installed as the bridge filter slot when internal (OnFilter)
	onExecuteCommand  ExecuteInstanceCommandHandler

	// onDrain is the stop drain handler, run on the connection's drain
	// worker (sdk_drain.go) and declared at Stage 1 as DrainHandler.
	onDrain DrainHandler

	// onSourcePolicy is the source-policy lifecycle handler, run on the
	// connection's source-policy worker (sdk_source_policy.go) and declared at
	// Stage 1 as both source-policy owner and handler.
	onSourcePolicy          SourcePolicyHandler
	onOriginIntake          OriginIntakeHandler
	onCurrentSelection      CurrentSelectionHandler
	onCurrentExportOffer    CurrentExportOfferHandler
	onOriginAdmissionLookup OriginAdmissionLookupHandler
	onInteractiveOpen       InteractiveOpenHandler

	interactiveMu       sync.Mutex
	interactiveSessions map[string]*InteractiveSession

	// resolverCaches is the Stage 1 declaration OnResolverCacheClear records:
	// the resolver caches whose clear this plugin answers.
	resolverCaches []string

	// Per-process wire delivery options for Stage 1 Receives subscriptions.
	readyFormat   string
	readyEncoding string
	readyEnvelope bool

	// capabilities is the Stage 3 declaration. Its one writer is
	// handleStartupConfigure, which runs the extractor capabilitySource holds.
	// A reload's declaration travels in the config-verify answer and the
	// engine installs it, so this field stays the Stage 3 one
	// (DeclareCapabilitiesFrom).
	capabilities     []CapabilityDecl
	capabilitySource *capabilitySource

	// wantsValidateOpen records that this plugin's author registered an OPEN
	// validation handler, which is what Stage 1 declares as
	// WantsValidateOpen. The callbacks map cannot carry that fact: it holds a
	// default accept-everything handler for validate-open
	// (initCallbackDefaults), so an entry is present for every plugin ever
	// built and presence answers "how do I reply", never "ask me".
	wantsValidateOpen bool

	// claims holds the exclusive runtime roles claimed by other plugins in this
	// daemon, as delivered by the engine on the Stage-2 configure callback.
	// Read through ClaimActive. Populated before the plugin sends Stage 5 ready
	// and therefore before it can receive any runtime event -- that ordering is
	// the whole point of carrying the set here rather than in a post-startup
	// callback, which is not ordered against peer startup.
	claims map[string]bool

	// busCatalog holds the settled bus message catalog delivered by the engine
	// on the Stage-2 configure callback (rpc.ConfigureInput.BusCatalog).
	// Read through BusCatalog. Populated before Stage 5 ready.
	busCatalog []rpc.BusCatalogEntry

	// participantFilter holds this participant's compiled bus filter delivered
	// on the Stage-2 configure callback (rpc.ConfigureInput.ParticipantFilter)
	// and updated on delivery-graph rebuilds (rpc.MethodParticipantFilter).
	// Read through ParticipantFilter; guarded by mu.
	participantFilter   *rpc.BusParticipantFilter
	onParticipantFilter func(*rpc.BusParticipantFilter)

	mu sync.Mutex
}

// newPlugin allocates a Plugin around an already-constructed rpc.Conn and
// installs default callback handlers. All public constructors route through
// this helper so that adding a new constructor cannot forget to initialize
// the callbacks map (a nil map panics the first On* call). See known-failures
// entry "SDK NewFromTLSEnv missing initCallbackDefaults" for the original bug.
func newPlugin(name string, rc *rpc.Conn) *Plugin {
	rc.SetLabel(name)
	p := &Plugin{
		name:       name,
		engineConn: rc,
		engineMux:  rpc.NewMuxConn(rc),
	}
	p.initCallbackDefaults()
	return p
}

// NewWithConn creates a plugin with a single bidirectional connection.
// MuxConn is created immediately for bidirectional RPC multiplexing.
// For internal plugins, conn may be a BridgedConn carrying a DirectBridge
// reference for post-startup direct transport.
func NewWithConn(name string, conn net.Conn) *Plugin {
	transport := transportOf(conn)
	p := newPlugin(name, rpc.NewConn(transport, transport))
	// Discover bridge via type assertion (internal plugins only).
	if bridger, ok := conn.(rpc.Bridger); ok {
		p.bridge = bridger.Bridge()
	}
	// A forked plugin's runner hands over the registry ConfigureMetrics used.
	if carrier, ok := conn.(metricsConn); ok {
		p.metrics = carrier.publisher
	}
	return p
}

// transportOf returns the connection that carries the plugin's messages: conn, or
// the one inside a metricsConn, which only hands its publisher over. The rpc.Conn
// needs the inner one, because it closes the transport under TLS first when the
// peer stopped reading, and a metricsConn hides that transport.
func transportOf(conn net.Conn) net.Conn {
	if carrier, ok := conn.(metricsConn); ok {
		return carrier.Conn
	}
	return conn
}

// IsInternal reports whether this plugin instance is running in-process with
// the engine (a DirectBridge was discovered on conn in NewWithConn) as
// opposed to a forked subprocess talking over TLS. True exactly when the
// engine started this plugin via the "internal" invocation mode (process.go's
// startInternal, which wraps the net.Pipe() end with rpc.NewBridgedConn).
//
// A plugin that calls another in-process package's plain Go functions
// directly -- bypassing DirectBridge/DispatchCommand, e.g. as112 calling
// iface.RegisterOwnedAddresses -- MUST check this and refuse to start if
// false. Such a call is syntactically valid and returns no error when run
// external: it silently operates on the subprocess's own copy of the
// target package's state, never the engine process's.
func (p *Plugin) IsInternal() bool {
	return p.bridge != nil
}

// ClaimActive reports whether another plugin in this daemon has claimed the
// named exclusive runtime role, so this plugin must stand its own default
// behavior for that role down.
//
// The answer comes from the Stage-2 configure callback
// (rpc.ConfigureInput.Claims), which the engine sends as part of the sequential
// startup handshake. It has therefore been recorded before this plugin sends
// Stage 5 ready, and so before the engine starts peers and before any runtime
// event can reach this plugin: a caller reading it from an event handler always
// sees the final answer, with no timing window. Do NOT re-derive a role
// decision from OnAllPluginsReady -- that callback is fanned out on detached
// goroutines and races peer startup (internal/component/plugin/server/startup.go,
// sendPostStartupToAll).
//
// An unclaimed role returns false, which must be the fail-closed direction for
// the caller: it means "no other plugin promised to do this, keep doing it
// yourself". A role the engine could not resolve is indistinguishable from an
// unclaimed one on purpose (ai/rules/evidence.md).
func (p *Plugin) ClaimActive(role string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.claims[role]
}

// BusCatalog returns a copy of the bus message catalog delivered by the engine
// on the Stage-2 configure callback (rpc.ConfigureInput.BusCatalog).
// Safe for concurrent use.
func (p *Plugin) BusCatalog() []BusCatalogEntry {
	p.mu.Lock()
	defer p.mu.Unlock()
	return cloneBusCatalog(p.busCatalog)
}

// ParticipantFilter returns a deep copy of this participant's compiled bus
// filter delivered at Stage 2 configure and updated on bus filter rebuilds.
// Returns nil when no filter has been delivered. Safe for concurrent use.
func (p *Plugin) ParticipantFilter() *rpc.BusParticipantFilter {
	p.mu.Lock()
	defer p.mu.Unlock()
	return cloneBusParticipantFilter(p.participantFilter)
}

func cloneBusParticipantFilter(src *rpc.BusParticipantFilter) *rpc.BusParticipantFilter {
	if src == nil {
		return nil
	}
	out := &rpc.BusParticipantFilter{
		ParticipantPath: src.ParticipantPath,
		EndpointName:    src.EndpointName,
		SendAll:         src.SendAll,
		SendNone:        src.SendNone,
		SendToAll:       src.SendToAll,
		SendToNone:      src.SendToNone,
		ReceiveAll:      src.ReceiveAll,
		ReceiveNone:     src.ReceiveNone,
		ReceiveFromAll:  src.ReceiveFromAll,
		ReceiveFromNone: src.ReceiveFromNone,
	}
	if len(src.SendRules) > 0 {
		out.SendRules = cloneBusFilterRules(src.SendRules)
	}
	if len(src.ReceiveRules) > 0 {
		out.ReceiveRules = cloneBusFilterRules(src.ReceiveRules)
	}
	return out
}

func cloneBusFilterRules(src []rpc.BusFilterRule) []rpc.BusFilterRule {
	out := make([]rpc.BusFilterRule, len(src))
	for i := range src {
		rule := rpc.BusFilterRule{
			Message:    src[i].Message,
			Allowed:    src[i].Allowed,
			TargetAll:  src[i].TargetAll,
			TargetNone: src[i].TargetNone,
		}
		if len(src[i].Targets) > 0 {
			rule.Targets = make([]rpc.BusFilterTarget, len(src[i].Targets))
			for j := range src[i].Targets {
				rule.Targets[j] = rpc.BusFilterTarget{
					Path:           src[i].Targets[j].Path,
					EndpointName:   src[i].Targets[j].EndpointName,
					Address:        src[i].Targets[j].Address,
					SecondaryPaths: slices.Clone(src[i].Targets[j].SecondaryPaths),
				}
			}
		}
		if len(src[i].Tags) > 0 {
			rule.Tags = make(map[string][]string, len(src[i].Tags))
			for k, vals := range src[i].Tags {
				rule.Tags[k] = slices.Clone(vals)
			}
		}
		out[i] = rule
	}
	return out
}

func cloneBusCatalog(src []rpc.BusCatalogEntry) []rpc.BusCatalogEntry {
	if len(src) == 0 {
		return nil
	}
	out := make([]rpc.BusCatalogEntry, len(src))
	for i := range src {
		entry := rpc.BusCatalogEntry{
			Message:     src[i].Message,
			SenderKinds: slices.Clone(src[i].SenderKinds),
		}
		if len(src[i].Tags) > 0 {
			entry.Tags = make([]rpc.MessageTagDecl, len(src[i].Tags))
			for j := range src[i].Tags {
				entry.Tags[j] = rpc.MessageTagDecl{
					Name:   src[i].Tags[j].Name,
					Values: slices.Clone(src[i].Tags[j].Values),
				}
			}
		}
		out[i] = entry
	}
	return out
}

// NewWithIO creates a plugin from separate reader and writer streams.
// Use this for non-TCP transports (SSH channels, stdin/stdout pipes) where
// a net.Conn is not available. MuxConn is created immediately for
// bidirectional RPC multiplexing.
func NewWithIO(name string, reader io.ReadCloser, writer io.WriteCloser) *Plugin {
	return newPlugin(name, rpc.NewConn(reader, writer))
}

// NewFromEnv creates a plugin by reading ZE_PLUGIN_HUB_HOST, ZE_PLUGIN_HUB_PORT, and
// ZE_PLUGIN_HUB_TOKEN environment variables. Connects to the engine via TLS.
func NewFromEnv(name string) (*Plugin, error) {
	return NewFromTLSEnv(name)
}

// envTypeString is the env.EnvEntry Type of every plugin transport variable.
const envTypeString = "string"

// Env var registrations for plugin transport.
var (
	_ = env.MustRegister(env.EnvEntry{Key: "ze.plugin.name", Type: envTypeString, Default: "go-plugin", Description: "Plugin name for identification during auth"})
	_ = env.MustRegister(env.EnvEntry{Key: "ze.plugin.hub.host", Type: envTypeString, Default: "127.0.0.1", Description: "TLS host for plugin-to-engine connection"})
	_ = env.MustRegister(env.EnvEntry{Key: "ze.plugin.hub.port", Type: envTypeString, Default: "12700", Description: "TLS port for plugin-to-engine connection"})
	_ = env.MustRegister(env.EnvEntry{Key: "ze.plugin.hub.token", Type: envTypeString, Description: "Auth token for plugin-to-engine TLS (required for external plugins)", Private: true, Secret: true})
	_ = env.MustRegister(env.EnvEntry{Key: "ze.plugin.ca.pem", Type: envTypeString, Description: "PEM certificate authority root the plugin validates the engine's certificate against (required)"})
)

// EnvPluginMode names the variable that tells a plugin process which job it is
// being started for. An external plugin is started as a shell-quoted run
// string, so a forker cannot append a flag to it, and the environment block is
// the one carrier that string cannot swallow.
const EnvPluginMode = "ze.plugin.mode"

// ModeDeclare is the value EnvPluginMode carries when the process is being
// interrogated rather than run. The plugin writes its Stage 1 declaration to
// stdout, exits 0, and does none of a live start's work: no data, no
// connection, no bind, no listener, no timer. Any other value, and an absent
// variable, is a live start, which is what every start was before query mode
// existed.
const ModeDeclare = "declare"

var _ = env.MustRegister(env.EnvEntry{Key: EnvPluginMode, Type: envTypeString, Description: "Set to 'declare' to start a plugin for a declaration query: it writes its Stage 1 declaration to stdout and exits without running"})

// QueryModeRequested reports whether this process was started to answer a
// declaration query rather than to run. A plugin binary ze does not carry
// answers that query through RunOrDeclare (sdk_query.go), which writes the
// declaration and never calls the plugin's activation function. This reader is
// for a plugin with its own reason to branch, and it guarantees nothing about
// what already ran above the branch.
func QueryModeRequested() bool {
	return env.Get(EnvPluginMode) == ModeDeclare
}

// Default plugin transport address (matches hub config default listen address).
const (
	DefaultPluginHost = "127.0.0.1"
	DefaultPluginPort = "12700"
)

// dialAndAuth reads the ze.plugin.hub.* env vars, dials the engine hub via
// TLS, and sends the auth request -- the portion of the TLS bootstrap shared
// by NewFromTLSEnv (which wraps the result in rpc.Conn for immediate SDK
// use) and DialTLSEnvRaw (which hands back the still-unwrapped net.Conn for
// a caller that builds its own rpc.Conn later). The auth RESPONSE is not
// read here; each caller reads it its own way.
func dialAndAuth(ctx context.Context, name string) (net.Conn, error) {
	host := env.Get("ze.plugin.hub.host")
	if host == "" {
		host = DefaultPluginHost
	}
	port := env.Get("ze.plugin.hub.port")
	if port == "" {
		port = DefaultPluginPort
	}
	token := env.Get("ze.plugin.hub.token")
	if token == "" {
		return nil, fmt.Errorf("ze.plugin.hub.token must be set")
	}

	// The engine's certificate authority root, and the only thing this process
	// checks the engine against. An absent or unparsable root ends the dial
	// here: there is no configuration in which this plugin writes its token to
	// a peer it did not verify.
	tlsConf, err := ipc.TLSConfigWithRoot([]byte(env.Get("ze.plugin.ca.pem")))
	if err != nil {
		return nil, fmt.Errorf("engine trust anchor: %w", err)
	}

	addr := net.JoinHostPort(host, port)

	rawConn, err := (&network.RealDialer{}).DialContext(ctx, "tcp", addr)
	if err != nil {
		return nil, fmt.Errorf("TLS dial %s: %w", addr, err)
	}

	// Disable Nagle's algorithm for plugin IPC. Plugin RPCs are
	// small request-response messages; Nagle adds latency without
	// batching benefit.
	if tcp, ok := rawConn.(*net.TCPConn); ok {
		_ = tcp.SetNoDelay(true)
	}

	cfg := tlsConf.Clone()
	if cfg.ServerName == "" {
		cfg.ServerName = strings.Trim(host, "[]")
	}
	conn := tls.Client(rawConn, cfg)
	if err := conn.HandshakeContext(ctx); err != nil {
		rawConn.Close() //nolint:errcheck,gosec // cleanup on handshake failure
		return nil, fmt.Errorf("TLS dial %s: %w", addr, err)
	}

	// Send auth request directly (no rpc.Conn to avoid reader goroutine leak).
	if authErr := ipc.SendAuth(ctx, conn, token, name); authErr != nil {
		conn.Close() //nolint:errcheck,gosec // cleanup on auth failure
		return nil, fmt.Errorf("auth: %w", authErr)
	}

	return conn, nil
}

// NewFromTLSEnv creates a plugin by reading ze.plugin.hub.host, ze.plugin.hub.port,
// ze.plugin.hub.token, and ze.plugin.ca.pem env vars (dot or underscore notation).
// Connects to the engine via TLS, authenticates, and returns a single-conn plugin.
// ze.plugin.hub.host defaults to 127.0.0.1, ze.plugin.hub.port defaults to 12700.
// ze.plugin.hub.token and ze.plugin.ca.pem are both required: the handshake
// validates the engine's certificate chain against that root and against
// nothing else.
func NewFromTLSEnv(name string) (*Plugin, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	conn, err := dialAndAuth(ctx, name)
	if err != nil {
		return nil, err
	}

	// Create ONE rpc.Conn for this connection. ReadRequest starts the
	// persistent reader. MuxConn reuses the same reader via sync.Once
	// -- no competing goroutines.
	engineConn := rpc.NewConn(conn, conn)
	engineConn.SetLabel(name) // The auth answer below is read before newPlugin.
	resp, readErr := engineConn.ReadRequest(ctx)
	if readErr != nil {
		conn.Close() //nolint:errcheck,gosec // cleanup on read failure
		return nil, fmt.Errorf("read auth response: %w", readErr)
	}
	if resp.Method == "error" {
		conn.Close() //nolint:errcheck,gosec // cleanup on auth rejection
		return nil, fmt.Errorf("auth rejected: %s", string(resp.Params))
	}

	return newPlugin(name, engineConn), nil
}

// DialTLSEnvRaw performs the same TLS dial + auth handshake as
// NewFromTLSEnv (same env vars, same defaults) but returns the raw,
// still-unwrapped net.Conn instead of an already-initialized *Plugin. The
// auth response is read via ipc.ReadLineRaw (byte-by-byte, no bufio
// buffering-ahead -- see ipc.Authenticate's doc comment for why this
// matters) instead of wrapping the connection in rpc.Conn, so the returned
// conn is left perfectly clean for a caller that builds its own *Plugin via
// NewWithConn later (e.g. a registry.Registration.RunEngine(conn net.Conn)
// func, which every plugin already implements this way for its INTERNAL
// invocation path).
//
// Test-only today: internal/test/cli's `le mock plugin-external <name>`
// command is the only caller, launching a registered engine plugin's own
// RunEngine as a genuine external subprocess to prove its
// IsInternal()-guarded refuse/warn behavior actually fires outside a
// synthetic net.Pipe() unit test.
// Production external plugins should be built as standalone binaries using
// pkg/plugin (see examples/plugin/go/main.go), not this generic launcher.
func DialTLSEnvRaw(name string) (net.Conn, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	conn, err := dialAndAuth(ctx, name)
	if err != nil {
		return nil, err
	}

	if deadline, ok := ctx.Deadline(); ok {
		if derr := conn.SetReadDeadline(deadline); derr != nil {
			conn.Close() //nolint:errcheck,gosec // cleanup on error path
			return nil, fmt.Errorf("set auth-response deadline: %w", derr)
		}
	}
	line, err := ipc.ReadLineRaw(conn, ipc.MaxAuthFrameSize)
	if err != nil {
		conn.Close() //nolint:errcheck,gosec // cleanup on read failure
		return nil, fmt.Errorf("read auth response: %w", err)
	}
	if clearErr := conn.SetReadDeadline(time.Time{}); clearErr != nil {
		conn.Close() //nolint:errcheck,gosec // cleanup on error path
		return nil, fmt.Errorf("clear auth-response deadline: %w", clearErr)
	}

	_, verb, payload, parseErr := rpc.ParseLine(line)
	if parseErr != nil {
		conn.Close() //nolint:errcheck,gosec // cleanup on parse failure
		return nil, fmt.Errorf("parse auth response: %w", parseErr)
	}
	if verb == "error" {
		conn.Close() //nolint:errcheck,gosec // cleanup on auth rejection
		return nil, fmt.Errorf("auth rejected: %s", rpc.ExtractErrorMessage(payload))
	}

	return conn, nil
}

// Close fences direct event delivery and closes callback and socket transports.
// It does not join handlers: an event handler may call Close itself. The owner
// MUST let Run return before releasing plugin state; Run drains admitted events.
// MUST be called when the plugin is done. Safe to call multiple times.
func (p *Plugin) Close() error {
	if p.bridge != nil {
		p.bridge.CloseCallbacks()
	}
	// Close MuxConn first -- its background reader must stop before
	// closing the underlying engineConn (which it reads from).
	if p.engineMux != nil {
		if err := p.engineMux.Close(); err != nil && !errors.Is(err, net.ErrClosed) {
			return err
		}
	}
	if p.engineConn == nil {
		return nil
	}
	if err := p.engineConn.Close(); err != nil && !errors.Is(err, net.ErrClosed) {
		return err
	}
	return nil
}

// errNilRegistration refuses a nil declaration at the entry of Run and
// RunOrDeclare, before any stage reads it.
var errNilRegistration = errors.New("plugin declaration is nil: the engine needs the plugin's registration at stage 1; pass &sdk.Registration{...}")

// Run executes the 5-stage startup protocol and enters the event loop.
// Returns nil on clean shutdown, or error on failure. Every error returned
// before stage 5 completes is a *StartupError naming the stage, and none
// after it is, so a caller tells a startup failure from a later stop with
// errors.As (startup_error.go). A clean shutdown is
// either a successful `bye` (the plugin's live removal) or the engine closing
// the connection, which is how a daemon stop ends every plugin: no `bye` comes
// then (docs/architecture/api/process-protocol.md, "Shutdown"), so cleanup a
// plugin owes on daemon stop runs after Run returns. A connection that this side
// closed, because a write did not end in time, is a failure: the error names it
// and wraps os.ErrDeadlineExceeded. Before
// returning it fences and drains direct event handlers, so the owner MUST wait
// for Run to return before releasing state those handlers use.
//
// Run copies the declaration at entry and never reads the caller's value
// again, so the caller may reuse or change it once Run is called. A nil
// declaration is refused with an error rather than a panic.
func (p *Plugin) Run(ctx context.Context, declaration *Registration) (runErr error) {
	if declaration == nil {
		return startupFailure(1, "declare-registration", errNilRegistration)
	}
	reg := *declaration
	// The engine takes report-issue only once it has accepted ready, so a
	// problem the plugin reports before then is held, and sent after ready by
	// startHeldReports; a report still held when Run returns gets an error.
	p.reports.start()
	defer p.dropHeldReports()
	if p.bridge != nil {
		defer func() {
			p.bridge.CloseCallbacks()
			p.bridge.WaitDelivery()
		}()
	}
	// A plugin that registered an OPEN validation handler asks to be consulted
	// on every OPEN, and declares it here rather than in the registration it
	// wrote. The engine sends validate-open to exactly the plugins that
	// declared it (askOpenValidators, internal/component/bgp/server/validate.go),
	// so a plugin that declares it and does not want it is asked once for each
	// session it has nothing to say about.
	p.mu.Lock()
	p.runCtx = ctx
	if p.wantsValidateOpen {
		reg.WantsValidateOpen = true
	}
	// A drain handler is declared the same way, so the engine can refuse a
	// DrainBudget that no handler answers.
	if p.onDrain != nil {
		reg.DrainHandler = true
	}
	if p.onRoutingActivate != nil {
		reg.DeferRoutingActivate = true
	}
	reg.StartedHandler = p.onStarted != nil
	reg.ConfigCompletion = p.callbacks[callbackConfigComplete] != nil
	reg.SourcePolicy = p.onSourcePolicy != nil
	reg.OriginIntake = p.onOriginIntake != nil
	reg.CurrentSelection = p.onCurrentSelection != nil
	reg.CurrentExportOffer = p.onCurrentExportOffer != nil
	reg.OriginAdmissionLookup = p.onOriginAdmissionLookup != nil
	reg.EventSettlement = p.asyncCallbacks[rpc.MethodEventSettlement] != nil
	if reg.SourcePolicy {
		reg.SourcePolicyOwner = true
	}
	// The resolver caches come from the handler registration too, so a
	// declared cache always has a handler that answers its clear.
	if len(p.resolverCaches) > 0 {
		reg.ResolverCaches = slices.Clone(p.resolverCaches)
	}
	p.mu.Unlock()

	// Every On* registration happened before Run, so the declaration
	// comparison now sits behind whichever verify handler was registered.
	p.composeCapabilityVerify()

	// Stage 1: declare-registration. The SDK speaks rpc.ProtocolVersion and
	// no other, so an engine answering any other version is refused here
	// rather than spoken to in a contract neither side checked (D-2).
	reg.ProtocolVersion = rpc.ProtocolVersion
	if err := p.refuseUnansweredPeersWait(reg.Filters); err != nil {
		return startupFailure(1, "declare-registration", err)
	}
	answer, err := p.callEngineWithResult(ctx, rpc.MethodDeclareRegistration, &reg)
	if err != nil {
		return startupFailure(1, "declare-registration", err)
	}
	if err := acceptProtocolVersion(answer); err != nil {
		return startupFailure(1, "declare-registration", err)
	}
	if err := p.acceptInstanceName(answer); err != nil {
		return startupFailure(1, "declare-registration", err)
	}
	if err := p.acceptReplayResultVersion(answer); err != nil {
		return startupFailure(1, "declare-registration", err)
	}

	// Stage 2: wait for configure from engine. The extractor runs here and
	// nowhere else, so a runtime configure redelivery cannot rewrite the
	// declaration Stage 3 sends.
	if err := p.serveOne(ctx, callbackConfigure, p.handleStartupConfigure); err != nil {
		return startupFailure(2, "configure", err)
	}

	// Stage 3: declare-capabilities
	//
	// It names no wire shape. A command answer is a head, its records and a
	// terminator in both directions, on every connection, so there is nothing
	// for a plugin to ask for and nothing for the engine to record.
	p.mu.Lock()
	caps := &DeclareCapabilitiesInput{Capabilities: p.capabilities}
	p.mu.Unlock()

	if err := p.callEngine(ctx, "ze-plugin-engine:declare-capabilities", caps); err != nil {
		return startupFailure(3, "declare-capabilities", err)
	}

	// Stage 4: wait for share-registry from engine
	if err := p.serveOne(ctx, "ze-plugin-callback:share-registry", p.handleShareRegistry); err != nil {
		return startupFailure(4, "share-registry", err)
	}

	// Stage 5: ready (with optional startup subscriptions and transport negotiation)
	stopOriginIntake, err := p.startOriginIntakeWorker(ctx)
	if err != nil {
		return startupFailure(5, "origin-intake", err)
	}
	defer func() {
		if err := stopOriginIntake(); err != nil {
			if runErr == nil {
				runErr = err
			}
		}
	}()
	stopOriginAdmissionLookup, err := p.startOriginAdmissionLookupWorker(ctx)
	if err != nil {
		return startupFailure(5, "origin-admission-lookup", err)
	}
	defer func() {
		if err := stopOriginAdmissionLookup(); err != nil {
			if runErr == nil {
				runErr = err
			}
		}
	}()
	stopCurrentSelection, err := p.startCurrentSelectionWorker(ctx)
	if err != nil {
		return startupFailure(5, "current-selection", err)
	}
	defer func() {
		if err := stopCurrentSelection(); err != nil {
			if runErr == nil {
				runErr = err
			}
		}
	}()
	stopCurrentExportOffer, err := p.startCurrentExportOfferWorker(ctx)
	if err != nil {
		return startupFailure(5, "current-export-offer", err)
	}
	defer func() {
		if err := stopCurrentExportOffer(); err != nil {
			if runErr == nil {
				runErr = err
			}
		}
	}()
	stopRuntimeInspect, err := p.startRuntimeInspectWorker(ctx)
	if err != nil {
		return startupFailure(5, "runtime-inspect", err)
	}
	defer func() {
		if err := stopRuntimeInspect(); err != nil {
			if runErr == nil {
				runErr = err
			}
		}
	}()
	// Ze can ask the filter as soon as it knows the plugin is ready.
	stopFilter, err := p.startFilterWorker(ctx)
	if err != nil {
		return startupFailure(5, "filter-update", err)
	}
	defer func() {
		if err := stopFilter(); err != nil {
			if runErr == nil {
				runErr = err
			}
		}
	}()
	p.mu.Lock()
	readyInput := &rpc.ReadyInput{
		Format:   p.readyFormat,
		Encoding: p.readyEncoding,
		Envelope: p.readyEnvelope,
	}
	if p.bridge != nil {
		readyInput.Transport = "bridge"
	}
	p.mu.Unlock()

	if err := p.callEngine(ctx, "ze-plugin-engine:ready", readyInput); err != nil {
		// Connection closed during stage 5 is a clean shutdown: the engine
		// received the ready request and may have closed the pipe before
		// the write-deadline clear completes on this side.
		if isConnectionClosed(err) {
			return nil
		}
		return startupFailure(5, "ready", err)
	}

	// Activate direct transport bridge if discovered during construction.
	// Register the plugin's event handler so the engine can call it directly
	// instead of going through the connection. Signal ready so the engine side
	// switches from SendDeliverBatch to bridge.DeliverEvents.
	if p.bridge != nil {
		p.activateBridge()
	}

	// Engine calls are accepted from here on, so the metrics worker starts:
	// it publishes the declarations at once and the updates at the plugin's
	// interval, and stops before Run returns.
	stopMetrics := p.startMetrics(ctx)
	defer stopMetrics()
	// The problems reported during the handshake are sent the same way, in
	// the order the plugin reported them.
	stopHeldReports := p.startHeldReports(ctx)
	defer stopHeldReports()

	// A forked external plugin runs in its own process and asks the hub for
	// every DNS name through the resolve-dns RPC so the whole router keeps one
	// resolver and one cache (AC-7). An in-process plugin (p.bridge != nil)
	// shares the daemon's address space and MUST NOT overwrite the daemon's
	// registered client.
	if p.bridge == nil {
		restoreDNS := network.RegisterDNSClient(network.DNSClientFunc(p.ResolveDNS))
		defer restoreDNS()
	}

	// Post-startup: safe to make engine calls.
	// The engine's runtime handler starts reading after all plugins
	// complete startup, so writes are buffered briefly then handled.
	p.mu.Lock()
	startedFn := p.onStarted
	p.mu.Unlock()

	if startedFn != nil {
		if err := startedFn(ctx); err != nil {
			return fmt.Errorf("post-startup: %w", err)
		}
	}

	// Enter event loop. This is the last deferred call, so it runs before every join above.
	// The loop itself has joined the workers of the async callbacks by then.
	defer p.stopping()
	if p.bridge != nil {
		// Bridge mode: close the pipe so both sides' Conn/MuxConn read loops
		// exit and release their FrameReader scanner buffers, then run the
		// bridge-only loop where engine->plugin callbacks arrive via
		// bridge.CallbackCh().
		_ = p.engineMux.Close()
		return p.bridgeEventLoop(ctx)
	}
	// Pipe mode (external plugins): callbacks arrive via MuxConn.Requests().
	return p.eventLoop(ctx)
}

// callEngine sends an RPC to the engine and waits for response.
// Dispatches via DirectBridge (internal) or MuxConn (external).
func (p *Plugin) callEngine(ctx context.Context, method string, params any) error {
	_, err := p.callEngineRaw(ctx, method, params)
	return err
}

// callEngineWithResult sends an RPC to the engine and returns the result payload.
func (p *Plugin) callEngineWithResult(ctx context.Context, method string, params any) (json.RawMessage, error) {
	return p.callEngineRaw(ctx, method, params)
}

// callEngineRaw sends an RPC and returns the result payload.
// Dispatches to: DirectBridge (internal plugins post-startup) or MuxConn.
func (p *Plugin) callEngineRaw(ctx context.Context, method string, params any) (json.RawMessage, error) {
	// Direct bridge path: bypass JSON framing and socket I/O entirely.
	// Params are still marshaled to json.RawMessage for the bridge handler.
	if p.engineBridgeActive() {
		var paramsRaw json.RawMessage
		if params != nil {
			var err error
			paramsRaw, err = json.Marshal(params)
			if err != nil {
				return nil, fmt.Errorf("marshal params: %w", err)
			}
		}
		return p.bridge.DispatchRPC(ctx, method, paramsRaw)
	}
	return p.engineMux.CallRPC(ctx, method, params)
}

// --- Callback handlers ---

// --- RPC Types (aliases to canonical types in pkg/plugin/rpc) ---

// activateBridge installs the plugin's handlers on its DirectBridge and
// signals ready, after Stage 5. The caller MUST hold a non-nil bridge.
func (p *Plugin) activateBridge() {
	p.mu.Lock()
	onEventFn := p.onEvent
	onStructuredFn := p.onStructuredEvent
	onExecuteFn := p.onExecuteCommand
	onFilterFn := p.onFilter
	onInteractiveFn := p.onInteractiveOpen
	p.mu.Unlock()

	p.bridge.SetDeliverEvents(func(events []string) error {
		if onEventFn == nil {
			return nil
		}
		for _, event := range events {
			if err := onEventFn(event); err != nil {
				return err
			}
		}
		return nil
	})
	if onStructuredFn != nil {
		p.bridge.SetDeliverStructured(onStructuredFn)
	}
	if onFilterFn != nil {
		// FR-11: the slot is callable from SetReady on, never before.
		p.bridge.SetFilterSlot(rpc.FilterSlotHandler(onFilterFn))
	}
	if onExecuteFn != nil {
		// The bridge answers one marshaled value and has no line to carry
		// a record on, so a handler that answers with a walk reaches this
		// path as the document that walk collapses to
		// (Records.MarshalJSON, pkg/plugin/records.go).
		p.bridge.SetExecuteCommand(func(serial, command string, args []string, peer string, pipe []rpc.PipeOperation) (*rpc.ExecuteCommandOutput, error) {
			return executeCommandValue(onExecuteFn, &rpc.ExecuteCommandInput{
				Serial: serial, Command: command, Args: args, Peer: peer, Pipe: pipe,
			})
		})
	}
	if onInteractiveFn != nil {
		p.installInteractiveBridge()
	}
	p.bridge.SetReady()
}
