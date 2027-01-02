// Design: docs/architecture/api/architecture.md — plugin registry
// Related: doctor.go -- DoctorCheckDef type used by Registration.DoctorChecks
//
// Package registry provides compile-time plugin registration.
//
// Plugins register themselves via init() functions, and the registry
// provides query functions for CLI dispatch, engine startup, and decode routing.
//
// This is a leaf package with no dependencies on plugin implementations,
// preventing import cycles. Plugin packages import this package to register;
// consumer packages import this package to query.
//
// Thread safety: init() functions run sequentially in Go, so registration
// during init is inherently safe. A RWMutex protects runtime access because
// tests use Reset/Snapshot/Restore to mutate the registry concurrently.
package registry

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/ze-software/ze/internal/component/config/yang/model"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/metrics"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/ze"
)

// Registration describes a plugin's full metadata and handlers.
// Each plugin registers exactly one Registration via its init() function.
type Registration struct {
	// Required fields.
	Name        string                  // Plugin name (e.g., "flowspec", "gr")
	Description string                  // Human-readable description for help text
	RunEngine   func(conn net.Conn) int // Engine mode handler (single-conn RPC)
	// CLIHandler answers `ze plugin <name>`. It is nil only with
	// RunsInProcessOnly: such a plugin has no process to run, and the
	// `ze plugin` dispatch refuses the start and says why
	// (internal/component/plugin/cli.Run).
	CLIHandler func(args []string) int
	// ExitConfirmsCleanup declares that exit zero follows confirmed cleanup of
	// this engine's resources. It grants no authority over another lifetime.
	// An undeclared engine's exit status carries no cleanup guarantee.
	ExitConfirmsCleanup bool

	// Optional metadata.
	// HideFromSelection omits a registration from plugin-name completion.
	// A registration can carry a filter type or boot effect without offering
	// an engine to select. Lookup, All and Names retain it for those consumers.
	HideFromSelection bool
	RFCs              []string // Related RFC numbers (e.g., ["8955", "8956"])
	Families          []string // Address families handled (e.g., ["ipv4/flow", "ipv6/flow"])
	CapabilityCodes   []uint8  // Capability codes decoded (e.g., [73] for FQDN)
	ConfigRoots       []string // Config roots the plugin owns (e.g., ["bgp"]). A present root auto-loads the plugin.
	// ConfigReads are roots the plugin reads but does not own: its config
	// verifier and its schema see them beside ConfigRoots, and they never
	// auto-load it. bgp-rpki reads `pki` for RTR over TLS, and a config that
	// holds only `pki` MUST NOT start bgp-rpki, which drags in bgp.
	ConfigReads  []string
	Dependencies []string // Plugin names that MUST also be loaded. Missing => ErrMissingDependency.
	// OptionalDependencies are plugin names the owner uses when they are loaded
	// but can run without. Semantics vs Dependencies: ResolveDependencies pulls
	// an optional dep in if it is registered, but silently skips it if not --
	// no ErrMissingDependency. TopologicalTiers + cycle detection treat optional
	// deps the same as hard deps when both endpoints are in the resolved set, so
	// startup ordering is preserved when the optional dep is present. Owners are
	// responsible for a graceful fallback (log + skip) when the optional dep is
	// absent at run time. Example: bgp-rs uses bgp-adj-rib-in for replay-on-
	// peer-up; without it, replay is disabled but forwarding still works.
	OptionalDependencies []string
	// ConfigNeeds names the config values of this plugin's that need one of
	// its OptionalDependencies (config_need.go, ConfigNeed). Register refuses
	// a need whose provider is not in OptionalDependencies, so one edge names
	// each provider.
	ConfigNeeds []ConfigNeed
	// StartAfter orders this plugin after each named plugin ONLY when both
	// are selected for startup. It never loads a plugin, unlike either kind
	// of dependency. Cycles among selected plugins are still refused.
	StartAfter []string
	// ApplyStage classifies when this plugin's configuration is applied during
	// boot and recovery relative to hub-owned management (AAA and SSH).
	ApplyStage ApplyStage
	// RoutingDistance declares this plugin's rib/distance key (static or
	// dynamically resolved from the config tree) for ascending distance-ordered
	// routing apply sequencing.
	RoutingDistance RoutingDistanceDecl
	// ParticipantNodes declares the YANG schema nodes whose configured entries
	// are participants of this plugin's kind on the message bus. Empty means
	// the plugin is a single endpoint participant under /bus/endpoint/<name>.
	ParticipantNodes []rpc.ParticipantNodeDecl
	// Sends declares the bus messages ("namespace:name" or "cli:<prefix>")
	// this participant may send, with their tags and default destinations.
	Sends []rpc.MessageSendDecl
	// Receives declares the bus messages ("namespace:name") this participant
	// is willing to receive, with default senders and registered tag filters.
	Receives []rpc.MessageReceiveDecl
	// Claims are exclusive runtime roles this plugin takes over from another
	// plugin's default behavior (e.g., ["bgp-peer-up-replay"]). Tokens are
	// opaque to the engine, agreed between the claiming plugin and the plugin
	// that stands its default down.
	//
	// The engine unions the claims of every plugin in the startup set and
	// delivers the union on the Stage-2 configure callback (ConfigureInput.
	// Claims), which is part of the sequential handshake and therefore
	// completes strictly before peers start. A claim is a DECLARATION, not a
	// runtime message: it must not be re-derived from a callback that races
	// session establishment.
	Claims []string
	// ClaimSessionScope optionally restricts which BGP sessions this plugin's
	// Claims (e.g. "bgp-peer-up-replay") and SignalsSessionReady apply to, using
	// the same FilterSessionFact vocabulary as FilterInsertions (e.g.
	// rs-client=true for bgp-rs, session-type=ibgp for bgp-rr). Empty means the
	// claim applies to every session the compiled bus filter reaches (Q-5, Q-9).
	ClaimSessionScope []rpc.FilterSessionFact
	// ReplaySourceScope restricts which BGP sessions the owner of peer-up replay
	// needs UPDATEs of, in the vocabulary of ClaimSessionScope. The claim scope
	// says which clients the owner replays to. This one says whose received
	// UPDATEs the store has to hold for that replay, so the two can differ: a
	// route reflector replays to internal peers the routes of external ones too.
	// Empty means every session that feeds the owner.
	ReplaySourceScope []rpc.FilterSessionFact

	// Dissemination declares the peer-output roles and grants this plugin
	// needs. A declaration grants nothing; explicit Claims of a declared role
	// take precedence over ordinary owners only at eligible destinations.
	Dissemination []rpc.DisseminationDecl

	// ProgramsFIB declares that this plugin is an operator's FIB choice, so a
	// config that names it has already chosen and the engine adds no data-plane
	// writer of its own. Most FIB plugins write the routes the system RIB
	// selects into a forwarding path; a plugin that also sets
	// NoDataPlaneChoice makes the choice to program no data plane.
	//
	// It is separate from DataPlane because a FIB plugin can be the operator's
	// choice without claiming a forwarding plane (either because its client is
	// unimplemented, as with fib-p4, or because it carries NoDataPlaneChoice).
	ProgramsFIB bool

	// DataPlane names the data plane a ProgramsFIB plugin reaches, spelled the
	// way `interface { backend }` names it: "kernel" for the Linux kernel,
	// "vpp" for VPP. It is a DECLARATION, so the engine can load the writer a
	// route producer needs without any package holding a list of FIB plugins.
	//
	// A data plane has one writer: Register refuses a second plugin that
	// claims the same name, so the answer to "which writer serves this
	// deployment" is never a choice made at run time.
	//
	// A FIB plugin that reaches no data plane leaves this empty and is never
	// RESOLVED as a producer's writer: with NoDataPlaneChoice it is the
	// operator's choice to program none, and without it (fib-p4) its client is
	// not written.
	DataPlane string

	// NeedsDataPlane declares that this plugin's routes reach the forwarding
	// path only through a plugin that programs the data plane. The engine
	// resolves the writer whose DataPlane matches the configured backend and
	// loads it alongside this plugin.
	//
	// An explicit `fib { ... }` block always wins, because the block is a
	// config path and its own plugin is already in the startup set before this
	// resolution runs.
	NeedsDataPlane bool

	// DataPlaneSelector declares the backend selector leaf this component owns
	// and the config roots that selection governs (dataplane_decl.go).
	DataPlaneSelector *DataPlaneSelector

	// DataPlaneFeatures declares forwarding-plane requirements for features
	// this plugin owns (dataplane_decl.go).
	DataPlaneFeatures []DataPlaneFeature

	// HostSideDataPlane marks that this declaration acts on the Linux host
	// itself, beside the selected data plane. Requires DataPlane != "" or at
	// least one DataPlaneFeatures entry.
	HostSideDataPlane bool

	// NoDataPlaneChoice marks a ProgramsFIB plugin that is the operator's
	// explicit choice to program no data plane. Requires ProgramsFIB == true,
	// DataPlane == "", and HostSideDataPlane == false. The config verdict
	// refuses it beside any other ProgramsFIB plugin in use.
	NoDataPlaneChoice bool

	// RunsInProcessOnly declares that this plugin works only as an internal
	// plugin, a goroutine in the daemon: it reaches daemon state a forked
	// process does not hold. `ze plugin <name>` refuses to start it when the
	// registration holds no CLIHandler, and the plugin-external-in-process
	// doctor check reports an external endpoint that runs it. Both read this
	// field and never a list of plugin names.
	RunsInProcessOnly bool

	// PeerUpBarrier declares that this plugin does work on the peer-up event
	// that a peer's initial-sync End-of-RIB must not overtake: it registers the
	// peer as a live forward target, or captures a per-peer cut, so an UPDATE
	// arriving before it has processed the event is handled on a different rail
	// (or dropped). The engine holds that peer's End-of-RIB until every
	// barrier-declaring plugin subscribed to state events has taken delivery of
	// the peer-up event, which makes "End-of-RIB sent" mean "every barrier
	// plugin has registered this peer" -- the property a peer (or a test) needs
	// to treat the End-of-RIB as the go-ahead to send.
	//
	// The wait is bounded and never blocks establishment: a barrier plugin that
	// does not take delivery only delays the End-of-RIB to the timeout, which
	// logs a WARN naming the peer and the shortfall.
	PeerUpBarrier bool

	// SignalsSessionReady declares that this plugin puts routes into a peer's
	// INITIAL routing update and reports `plugin session ready` once they are
	// out. The engine names every declaring plugin the peer attaches with a
	// route-push grant in that session's expectation set and credits its
	// report (reactor/peer_run.go, initialUpdateReporters). The report lowers
	// the replay fence when the plugin also declares FencesLiveForwards, and
	// the End-of-RIB waits for that fence. It waits for no other report.
	//
	// The declaration is VOLUNTARY (owner directive, 2026-09-02), so it says
	// WHEN this plugin's routes belong rather than what it may send. A plugin
	// that pushes on its own schedule is not part of the initial update and
	// stays uncounted; it owes no report.
	//
	// A declaring plugin reports from the peer-up event, the only moment it can
	// know an initial routing update started, so the engine intersects this
	// with the peer's `receive [ state ]` grant. A binding the peer never tells
	// about the session can neither push into that update nor report, and
	// counting it would leave a fence it owns up for the whole session.
	SignalsSessionReady bool

	// FencesLiveForwards declares that this plugin replays a peer's routes on
	// peer-up while it also forwards live changes to that peer, on two rails
	// with no order between them. The engine then holds the peer's live
	// forwards until the plugin reports "plugin session ready" (its replay is
	// over), and lets the replay's own routes pass (rpc.StoredRoute.
	// InitialUpdate). It counts only with SignalsSessionReady, because the
	// report is what lowers the hold.
	FencesLiveForwards bool

	// RelaysOnRSFastPath declares that the engine's route-server fast path
	// forwards received UPDATEs on this plugin's behalf, in place of the
	// cached forward the plugin would otherwise issue. The engine then relays
	// a source on that path only when the source's attach block feeds this
	// plugin its UPDATEs (`receive [ update-received ]`), and reaches a
	// destination only when the destination's attach block grants this plugin
	// `send [ update ]`: the cached forward relays only what the plugin
	// receives, and is checked against that send grant. Without the
	// declaration the fast path cannot tell which process's grants to read.
	RelaysOnRSFastPath bool

	// SupportsNetworkInstance declares that this plugin isolates and serves
	// named network instances in one multi-VRF process (Option B2). A plugin
	// whose ConfigRoots or ConfigReads carries a `network/instance/*/` wildcard
	// root satisfies PluginSupportsNetworkInstance automatically without
	// setting this field; plugins with no per-instance config root (such as
	// stateless attribute, decorator, or bus-only plugins) set it explicitly.
	// Unmarked plugins run in the default instance only.
	SupportsNetworkInstance bool

	YANG *model.Module // immutable linked declaration, nil if the plugin has no YANG

	// Commands names the commands this plugin serves. Each entry's Shape,
	// Columns and AddressFields decide which pipe operators it supports
	// (pkg/plugin/rpc/types.go, CommandDecl). Its node supplies the help,
	// visibility and arguments.
	//
	// It is the SAME slice the plugin's runner sends in its Stage 1
	// registration message, taken from the same function. The runner's copy
	// reaches a RUNNING daemon; this one reaches anything that links the
	// composition root and reads All(), which is how a catalog generator sees a
	// declaration without starting an engine.
	//
	// `./le plugin declarations check` is what holds the two to that, and it is
	// why "the same function" is a rule rather than a habit. It compares the
	// two literals of every in-tree plugin package in BOTH directions and over
	// every field an entry states, so a command on one side alone and a Shape
	// the two spell differently are each a finding. The published catalog is
	// generated from THIS field, so a command here that no runner declares is a
	// phantom on the website.
	//
	// Empty means the plugin declares no command, which is the normal answer:
	// most plugins serve none. An external plugin registers nothing here and
	// still declares over Stage 1, unchanged.
	Commands []rpc.CommandDecl

	// Pipes are the pipe ALIASES this plugin puts on its own commands: the
	// command path each sits on, the name an operator types after the pipe
	// character, and the chain that name stands for (pkg/plugin/rpc/types.go,
	// PipeDecl).
	//
	// It is the SAME slice the plugin's runner sends in its Stage 1
	// registration message, taken from the same function.
	// `./le plugin declarations check` holds the two to that, comparing them by
	// the pair a pipe alias is identified by, its command path and its name.
	//
	// Until 2026-09-07 an alias existed on the Stage 1 message alone, so no
	// reader outside a running daemon could report one and the published
	// command catalog listed a plugin's commands without their aliases. Empty
	// means the plugin puts no alias on its commands, which is the normal
	// answer.
	Pipes []rpc.PipeDecl

	// FilterTypes lists the YANG filter list names this plugin owns (e.g.,
	// ["prefix-list"]). Used by the policy filter chain to resolve short chain
	// refs like "prefix-list:CUSTOMERS" or plain "CUSTOMERS" to this plugin's
	// process name at config-parse time. Without FilterTypes, users would have
	// to spell the full plugin process name (e.g., "bgp-filter-prefix:CUSTOMERS")
	// in every chain ref. Filter type names must be globally unique across
	// plugins; duplicate registration aborts startup.
	FilterTypes []string

	// Filters lists the filters this plugin answers for by name or pattern
	// rather than through a FilterTypes instance: the same declarations its
	// sdk.Registration carries at Stage 1, as Commands mirrors its commands.
	// Config load reads it before any plugin runs: a `<plugin>:<filter>`
	// chain member naming a compiled-in plugin that declares neither Filters
	// nor FilterTypes (and no in-process filter) is refused there, while a
	// declared one waits for the Stage 1 judgement.
	Filters []rpc.FilterDecl

	// FilterInsertions are the members this plugin asks config load to insert
	// into a peer's filter list where that peer's config needs them: the same
	// values its sdk.Registration carries at Stage 1, from one function.
	// CheckFilterInsertions judges them.
	FilterInsertions []rpc.FilterInsertion

	// Optional handlers.
	ConfigureEngineLogger func(loggerName string)               // Configure logger for in-process engine mode
	InProcessDecoder      func(input, output *bytes.Buffer) int // Decode function for CLI fallback
	// AttributeJSONDecoders render a path attribute this plugin owns as JSON
	// for the offline decoder (`ze bgp decode`), keyed by attribute type code.
	// The decoder looks a code up here instead of importing the plugin, so a
	// build without the plugin renders the attribute as unknown. Register
	// refuses a code another plugin already declared.
	AttributeJSONDecoders map[uint8]AttributeJSONDecoder

	// In-process NLRI decode/encode: fast path for infrastructure code (text.go, update_text.go)
	// that avoids plugin package imports. Same semantics as the SDK's OnDecodeNLRI/OnEncodeNLRI
	// callbacks, but callable directly without RPC. External plugins use the RPC path instead.
	// InProcessNLRIDecoder decodes one NLRI section for a family. addPath states
	// whether the negotiation put a 4-octet Path Identifier in front of each NLRI
	// (RFC 7911 Section 3); the bytes alone cannot answer that, so the flag
	// travels with them. withdraw selects MP_UNREACH withdrawal semantics;
	// callers MUST pass the enclosing message's action, not infer it from bytes.
	InProcessNLRIDecoder func(family, hex string, addPath, withdraw bool) (any, error)
	InProcessNLRIEncoder func(family string, args []string) (string, error) // (family, args) → hex
	// NLRISectionCarriesAttributes declares that an `update text` section of
	// this plugin's families writes path attributes beside the NLRI, as an SR
	// Policy section writes its Tunnel Encapsulation sub-TLVs. `update text`
	// then hands an `add` section to InProcessConfigRouteParser, the parser
	// config already uses, rather than to InProcessNLRIEncoder, which reads the
	// NLRI alone. It is ignored without an InProcessConfigRouteParser.
	NLRISectionCarriesAttributes bool

	// In-process route encoder: builds a full UPDATE message for a given family.
	// Used by `ze bgp encode` to delegate family-specific encoding to plugins,
	// replacing the hardcoded switch in encode.go.
	// Parameters: routeCmd (text args), family, localAS, isIBGP, asn4, addPath.
	// Returns: (packed UPDATE bytes, NLRI bytes for --nlri-only, error).
	InProcessRouteEncoder func(routeCmd, family string, localAS uint32, isIBGP, asn4, addPath bool) ([]byte, []byte, error)

	// InProcessConfigVerifier: side-effect-free verifier matching OnConfigVerify.
	// ReloadConfig runs VerifyPluginConfigMapTransition before starting plugins.
	InProcessConfigVerifier func([]rpc.ConfigSection) error

	// ReloadConformance optionally declares the apply/change/rollback/restart
	// conformance fixture inline on the plugin Registration. Callers may
	// alternatively register via RegisterReloadConformance from a separate file.
	ReloadConformance *ReloadConformanceFixture

	// In-process config NLRI builder: builds NLRI bytes from config-format match criteria.
	// Used by config/loader.go to delegate family-specific NLRI construction to plugins,
	// avoiding direct plugin imports. The match criteria map uses config-syntax keys
	// (e.g., "destination", "protocol", "port") with string values.
	InProcessConfigNLRIBuilder func(matchCriteria map[string][]string, isIPv6, forVPN bool) []byte

	// ConfigureMetrics is called before RunEngine with the metrics registry.
	// The plugin registers its gauges/counters on it.
	ConfigureMetrics func(reg metrics.Registry)

	// BootEffect is work the plugin owns that runs once when the daemon
	// starts, whether or not its engine ever runs: crash capture recovering
	// the record the previous boot's kernel left. The daemon start path runs
	// every registered effect through RunBootEffects (boot.go), so it names
	// no plugin. Never called on a config reload. Nil = no boot effect.
	//
	// It receives the config text the daemon already read, with the name it
	// was read from, and MUST NOT read configName itself: a daemon started on
	// config "-" has consumed stdin, so a second read finds nothing, or blocks
	// for good while the supervisor holds the pipe open.
	BootEffect func(configName string, configData []byte)

	// BeforeStart is work the plugin owns that MUST be done before any plugin
	// runs: BGP restoring the routes of the previous run, which the system RIB
	// reads as soon as it starts. The plugin server calls it once in a daemon's
	// life, in the daemon process whatever the plugin's placement, for each
	// registration the startup set selects, in plugin-name order. It is never
	// called on a reload, nor for a plugin that only an unclaimed address family
	// loads, because that plugin is selected later. Nil = no such work.
	//
	// The start waits for it, so it MUST NOT block. It cannot refuse the start:
	// it reports its own failure and returns. The function it returns ends what
	// it left running. The server calls that function once while it stops, after
	// the plugins ended, and also when the start failed. It MUST return only when
	// that work has ended. A hook that leaves nothing running returns nil.
	BeforeStart func(input BeforeStartInput) (stop func())

	// ConfigureEventBus is called before RunEngine with the EventBus instance.
	// The plugin stores the reference for emitting and subscribing to
	// namespaced events.
	ConfigureEventBus func(eventBus ze.EventBus)

	// ConfigurePluginServer is called before RunEngine with the plugin server,
	// exposed through the leaf PluginServerAccessor interface (no server import).
	// Used by BGP to wire EventDispatcher and command dispatch to the shared server.
	ConfigurePluginServer func(server PluginServerAccessor)

	// RPCHandlers maps RPC method names to handler functions. Registered at init()
	// and collected by the plugin server for dispatch. Each handler unmarshals its
	// own params and returns a result or error. Used by BGP for codec RPCs
	// (decode-nlri, encode-nlri, etc.) without the server importing bgp packages.
	RPCHandlers map[string]func(json.RawMessage) (any, error)

	// FatalOnConfigError makes a plugin's REFUSAL of its configuration end the
	// start also when ze could run without the plugin, because only an optional
	// dependency loads it. A plugin that the config names, or that such a plugin
	// needs, ends the start when it fails, whatever this says
	// (optionalOnlyStartups, internal/component/plugin/server/startup_optional.go).
	//
	// A failure to DELIVER the configuration is not a refusal, so this field
	// does not count it: a closed connection or a timeout is not a statement
	// about the configuration (configRefusalIsFatal,
	// internal/component/plugin/server/startup.go).
	FatalOnConfigError bool

	// HoldsBoot declares that ze never starts without this plugin's
	// configuration: a data-plane mismatch that would leave the plugin out at
	// daemon start, or prune any node under its ConfigRoots, refuses the start
	// with the same error commit and `ze config validate` give, where the
	// start-time exclusion (excludeDataPlaneMismatches,
	// internal/component/config/dataplane_start_exclude.go) leaves other
	// mismatched features off. The firewall sets it: the essential services
	// hold the boot (plan/records/ruling-essential-services-hold-boot.md). It
	// does not make a Stage 2 refusal fatal; a plugin the config names already
	// fails the start when it refuses its configuration
	// (internal/component/plugin/server/startup_optional.go, requiredRoots).
	HoldsBoot bool

	// BootHoldRoots declares narrow config subtrees under this plugin's
	// ownership that hold the boot without setting HoldsBoot on the plugin's
	// whole ConfigRoots. A start-time data-plane exclusion that would prune,
	// disable or rewrite a node under any listed root refuses the start with
	// the strict commit error, while sibling subtrees under ConfigRoots stay
	// excludable. Used by interface for interface/wireguard so WireGuard
	// allowed-ips holds boot without blocking VPP startup pruning of
	// kernel-only interface/.../dhcp and interface/tunnel/.../gre/ttl.
	BootHoldRoots []string

	// PreservesForwardingState answers whether the routes this plugin installs
	// stay in the forwarding plane after ze stops. It is handed the whole
	// lowered configuration and reads its OWN config root out of it, because
	// a root is a path such as "fib/kernel" and the plugin already owns the
	// reader for that shape. Only a writer that runs for the configuration is
	// asked, so one whose root is absent was loaded by the engine and answers
	// for its defaults.
	//
	// It exists so that RFC 4724's Forwarding State bit can be answered
	// without the BGP engine naming a forwarding plugin. The engine asks
	// PreservedFamilies and the plugin that owns the fact replies
	// (retainedroutes.Start, internal/component/bgp/retainedroutes/start.go).
	//
	// The answer is a PREDICTION about the stop that has not happened yet, and
	// configuration is the only thing that can carry it: RFC 4724 Section 4.2
	// says "The presence and the setting of the 'Forwarding State' bit for an
	// address family depend upon the actual forwarding state and
	// configuration."
	PreservesForwardingState func(tree map[string]any) bool

	// ForwardingStateFamilies are the address families whose routes this plugin
	// writes in its forwarding plane (WritersDeclaringFamily). The declaration
	// alone says nothing about a restart: the routes count as kept only when
	// PreservesForwardingState says yes. A plugin without that function claims
	// none, also where its plane can still hold them, as VPP can. A family that one
	// running writer declares and does not claim to keep counts as not preserved,
	// whatever the others keep (PreservedFamilies).
	//
	// A plugin that has PreservesForwardingState MUST list only a family that
	// HoldsForwardingState can answer for: a protocol tells its neighbors that
	// the routes of the family survived.
	ForwardingStateFamilies []family.Family

	// HoldsForwardingState answers which of routes this plugin's forwarding
	// plane holds now, one answer for each route in the order asked, or an
	// error when it could not look. A plugin that sets PreservesForwardingState
	// declares it too: without it the plugin counts as holding nothing
	// (ForwardingStateHeld, forwarding_held.go).
	//
	// It MUST read the forwarding plane, not the memory of a running engine,
	// and MUST change nothing there. BGP asks before any plugin has started,
	// and again while ze stops.
	HoldsForwardingState func(routes []ForwardingRoute) ([]bool, error)

	// InProcessConfigRouteParser parses an update block's NLRI content tokens
	// into a PluginRoute. Replaces hardcoded family switch cases in the central
	// config dispatcher. The plugin owns the family-specific NLRI encoding and
	// the family-specific attributes (FlowSpec actions and EVPN extended
	// communities, SR Policy's Tunnel Encapsulation, NEXT_HOP code-3 for IPv4
	// MUP/MVPN). The generic path attributes are encoded once by the central
	// dispatcher and never pass through the plugin (ConfigRouteRequest).
	InProcessConfigRouteParser func(req ConfigRouteRequest) (PluginRoute, error)

	// DoctorChecks declares doctor readiness checks this plugin provides.
	// Types defined in doctor.go. Component is set from the plugin Name.
	DoctorChecks []DoctorCheckDef

	// CLI metadata (used by RunPlugin).
	Features     string // Space-separated feature list (e.g., "nlri yang")
	SupportsNLRI bool   // Plugin can decode NLRI via CLI
	SupportsCapa bool   // Plugin can decode capabilities via CLI
}

// ConfigRouteRequest carries what a plugin's config route parser needs to
// build one route: the NLRI content tokens, the next hop, and the one generic
// attribute a family reads as input to its own logic. Every other attribute of
// the update's attribute{} block (ORIGIN, AS_PATH, MED, LOCAL_PREF,
// ATOMIC_AGGREGATE, AGGREGATOR, COMMUNITIES, ORIGINATOR_ID, CLUSTER_LIST, IPv6
// extended communities, Prefix-SID, LARGE_COMMUNITIES, AIGP and the generic
// `attribute [ code flags value ]`) is encoded by the central dispatcher
// (bgpconfig.buildConfigRouteRequest), so a plugin cannot drop one by leaving
// it off a copy list.
type ConfigRouteRequest struct {
	Content []string // NLRI tokens after the operation keyword.
	NextHop string   // next-hop from the attribute block (or NLRI).
	IsIPv6  bool     // derived from the family name prefix.

	// ExtCommunity is the RFC 4360 extended communities wire bytes, in config
	// order. A family reads them: FlowSpec's actions are extended communities
	// (RFC 8955 Section 7), EVPN merges and validates them with its own, and
	// each family keeps its own order. A plugin that does not emit them as
	// attribute 16 has the route refused at load, so none is lost silently.
	ExtCommunity []byte
}

// PluginRoute is a family-agnostic route produced by a plugin's config parser.
// All fields use pre-built wire bytes so the central config code needs no
// family-specific knowledge.
type PluginRoute struct {
	IsIPv6  bool
	NLRI    []byte            // Pre-built NLRI wire bytes.
	NextHop string            // Next-hop address string.
	Attrs   []PluginRouteAttr // Family-specific path attributes; the generic ones are the dispatcher's.

	// Group, when true, lets the reactor pack routes of the same family that
	// share identical attributes into a single UPDATE (one MP_REACH, multiple
	// NLRIs) -- required for MVPN wire compatibility (RFC 6514).
	Group bool
	// MapV4NextHop, when true, encodes an IPv4 next-hop as an IPv4-mapped IPv6
	// address (::ffff:x.x.x.x) in MP_REACH for IPv6 families (MUP / SR-Policy
	// convention). MVPN/VPLS/FlowSpec leave it false (raw next-hop bytes).
	MapV4NextHop bool
}

// PluginRouteAttr is a pre-built path attribute carried by a PluginRoute.
type PluginRouteAttr struct {
	Code  uint8
	Flags uint8
	Value []byte
}

var (
	// ErrEmptyName is returned when registering a plugin with an empty name.
	ErrEmptyName = errors.New("registry: plugin name is empty")
	// ErrDuplicateName is returned when registering a plugin with a name already taken.
	ErrDuplicateName = errors.New("registry: duplicate plugin name")

	// ErrDuplicateDataPlane is returned when two plugins declare the same
	// Registration.DataPlane, which would leave the writer for that data plane
	// decided by map order.
	ErrDuplicateDataPlane = errors.New("registry: duplicate data plane")
	// ErrDuplicateAttributeDecoder is returned when two plugins declare a JSON
	// decoder for the same path attribute code, which would leave the rendering
	// `ze bgp decode` prints to map order.
	ErrDuplicateAttributeDecoder = errors.New("registry: duplicate attribute JSON decoder")
	// ErrInvalidAttributeDecoder is returned when an attribute JSON decoder has
	// no JSON key or no decode function, so it could render nothing.
	ErrInvalidAttributeDecoder = errors.New("registry: attribute JSON decoder needs a key and a decode function")
	// ErrNilRunEngine is returned when RunEngine is nil.
	ErrNilRunEngine = errors.New("registry: RunEngine is nil")
	// ErrNilCLIHandler is returned when CLIHandler is nil and the registration
	// does not declare RunsInProcessOnly.
	ErrNilCLIHandler = errors.New("registry: CLIHandler is nil")
	// ErrInvalidFamily is returned when a family string is malformed.
	ErrInvalidFamily = errors.New("registry: invalid family format")
	// ErrSelfDependency is returned when a plugin lists itself as a dependency.
	ErrSelfDependency = errors.New("registry: plugin depends on itself")
	// ErrEmptyDependency is returned when a dependency name is empty.
	ErrEmptyDependency = errors.New("registry: empty dependency name")
	// ErrCircularDependency is returned when dependency resolution detects a cycle.
	ErrCircularDependency = errors.New("registry: circular dependency")
	// ErrMissingDependency is the class of every MissingDependencyError: a
	// registered plugin declares a hard dependency this build does not register.
	ErrMissingDependency = errors.New("registry: missing dependency")
	// ErrInvalidDoctorCheck is returned when a doctor check declaration is invalid.
	ErrInvalidDoctorCheck = errors.New("registry: invalid doctor check")
)

var (
	// plugins is the global plugin registry, populated during init().
	plugins = make(map[string]*Registration)
	mu      sync.RWMutex

	// runtimeSessionReady answers SignalsSessionReady from the current Process
	// for every name, including names with a compiled registration. The plugin
	// server installs it at startup and supplies current Stage-1 declarations
	// for external programs, including forked built-ins. Genuine Internal
	// runners keep their compiled declarations through the same server lookup.
	// This seam reads the declaration rather than retaining a second copy.
	//
	// Nil until the server installs it, and nil in binaries without a plugin
	// server. With no seam, SignalsSessionReady uses a matching compiled
	// registration's value; an unknown name answers false.
	runtimeSessionReady *sessionReadyLookup

	// runtimeReplayFence reads the current authenticated Process directly.
	// The server owns declaration lifetime; this seam stores no declaration.
	runtimeReplayFence *replayFenceLookup

	// runtimeRegistryNames resolves a running process name to the registry
	// names its config uses (`bus { endpoint rs { internal bgp-rs; } }` answers
	// ["bgp-rs"]), for compiled implementation metadata such as RS fast-path
	// participation. The plugin server installs it beside
	// runtimeSessionReady. Nil resolves no names for compiled metadata lookup.
	runtimeRegistryNames *registryNamesLookup

	// builtinFamilies maps family names to source names for engine-builtin families
	// (e.g., ipv4/unicast) that are not registered through the plugin system.
	builtinFamilies = make(map[string]string)

	// familyIndex maps family string to the Registration that handles it.
	// Reverse index for O(1) PluginForFamily and *ByFamily lookups.
	// Rebuilt by rebuildFamilyIndexLocked on Register(), Reset(), Restore().
	familyIndex = make(map[string]*Registration)

	// filterTypes maps YANG filter list type names (e.g., "prefix-list") to
	// the plugin process name that owns them (e.g., "bgp-filter-prefix").
	// Populated at Register() time from Registration.FilterTypes. Used by the
	// config layer to canonicalize short chain refs to the full plugin:filter
	// form expected by runtime dispatch.
	filterTypes = make(map[string]string)

	// metricsRegistry stores the metrics registry.
	// Set by the config loader after creating the Prometheus registry.
	// Injected into plugins through InjectPluginMetrics, never read directly by
	// the spawn path -- see metricsPending for why.
	metricsRegistry metrics.Registry

	// metricsPending holds the ConfigureMetrics hooks of plugins that were
	// started before any metrics registry existed, keyed by plugin name.
	//
	// This is not an optimization, it is the whole reason plugin metrics exist
	// at runtime. runPluginPhase spawns every process of a phase in step (a)
	// (server/startup.go SpawnMore) and only then runs the tier-ordered
	// handshake in step (c), while the registry is not created until the bgp
	// plugin's stage-2 OnConfigure builds the reactor (bgp/plugin/register.go ->
	// bgp/config/loader_create.go registry.SetMetricsRegistry). Every internal
	// plugin therefore reached GetInternalPluginRunner with a nil registry and
	// silently skipped ConfigureMetrics forever: with telemetry enabled and
	// bgp-role, bgp-adj-rib-in and bgp-rib all loaded, `show metrics values`
	// carried 38 ze_* series and not one of them came from a plugin. Declaring a
	// Dependency cannot fix it, because dependencies order the HANDSHAKE and the
	// injection is bound to the SPAWN.
	//
	// Deferring the hook instead of dropping it makes the arrival order stop
	// mattering: whichever of spawn and SetMetricsRegistry happens second does
	// the injection.
	metricsPending = make(map[string]func(metrics.Registry))

	// metricsConfigured records the plugins whose ConfigureMetrics has already
	// run, so a plugin spawned after the registry exists is not configured a
	// second time when a later SetMetricsRegistry drains the pending set.
	// Re-registering the same collector would fail in the Prometheus registry.
	metricsConfigured = make(map[string]bool)

	// eventBusInstance stores the EventBus instance.
	// Set by the engine after creating the plugin server (which implements ze.EventBus).
	// Read by GetInternalPluginRunner to inject into plugins via ConfigureEventBus.
	eventBusInstance ze.EventBus

	// pluginServerInstance stores the plugin server via the leaf accessor interface.
	// Set by the hub after creating the plugin server.
	// Read by GetInternalPluginRunner to inject into plugins via ConfigurePluginServer.
	pluginServerInstance PluginServerAccessor

	// ntpSyncProvider returns NTP sync info as map[string]any for show system date.
	// Set by the NTP plugin at init time. Returns nil when NTP is not configured.
	ntpSyncProvider NTPSyncProvider
)

// Register adds a plugin to the global registry.
// MUST be called from init() functions only: after Seal it refuses with
// ErrRegistrySealed and changes nothing.
// Returns an error on invalid registration.
// The registry stores a deep clone, so a caller that later writes into a
// slice or map it passed changes nothing the registry holds.
func Register(reg Registration) error { //nolint:gocritic // hugeParam: Registration is passed by value for init()-time safety; cloned internally.
	if reg.Name == "" {
		return ErrEmptyName
	}

	mu.Lock()
	defer mu.Unlock()

	if err := refuseSealedLocked("plugin", reg.Name); err != nil {
		return err
	}

	if _, exists := plugins[reg.Name]; exists {
		return fmt.Errorf("%w: %q", ErrDuplicateName, reg.Name)
	}
	if reg.RunEngine == nil {
		return fmt.Errorf("%w: plugin %q", ErrNilRunEngine, reg.Name)
	}
	// A plugin that works only in the daemon has no process to run, so
	// `ze plugin <name>` refuses it and no handler is owed.
	if !reg.RunsInProcessOnly {
		if reg.CLIHandler == nil {
			return fmt.Errorf("%w: plugin %q", ErrNilCLIHandler, reg.Name)
		}
	}
	for _, f := range reg.Families {
		if !strings.Contains(f, "/") {
			return fmt.Errorf("%w: plugin %q family %q (must contain /)", ErrInvalidFamily, reg.Name, f)
		}
	}
	for _, edges := range [3][]string{reg.Dependencies, reg.OptionalDependencies, reg.StartAfter} {
		for _, dep := range edges {
			if dep == "" {
				return fmt.Errorf("%w: plugin %q", ErrEmptyDependency, reg.Name)
			}
			if dep == reg.Name {
				return fmt.Errorf("%w: plugin %q", ErrSelfDependency, reg.Name)
			}
		}
	}
	if err := validateConfigNeeds(&reg); err != nil {
		return err
	}
	if err := CheckDisseminationDeclarations(reg.Name, reg.Dissemination); err != nil {
		return err
	}
	if err := CheckParticipantNodeDecls(reg.Name, reg.ParticipantNodes); err != nil {
		return err
	}
	if err := CheckMessageSendDecls(reg.Name, reg.Sends); err != nil {
		return err
	}
	if err := CheckMessageReceiveDecls(reg.Name, reg.Receives); err != nil {
		return err
	}
	// Filter types must be globally unique across plugins so chain refs
	// like "prefix-list:CUSTOMERS" or plain "CUSTOMERS" can be resolved
	// unambiguously to exactly one plugin.
	for _, ft := range reg.FilterTypes {
		if ft == "" {
			return fmt.Errorf("registry: plugin %q has empty filter type", reg.Name)
		}
		if existing, dup := filterTypes[ft]; dup {
			return fmt.Errorf("registry: filter type %q already registered by %q", ft, existing)
		}
	}
	// A data plane has one writer. Two plugins claiming the same name would
	// make "which plugin programs kernel" a map-order answer, and the loser
	// would be a FIB plugin the engine silently never loads.
	if reg.DataPlane != "" {
		if !reg.ProgramsFIB {
			return fmt.Errorf("registry: plugin %q declares data plane %q but does not program the FIB",
				reg.Name, reg.DataPlane)
		}
		for _, other := range plugins {
			if other.DataPlane == reg.DataPlane {
				return fmt.Errorf("%w: %q claimed by %q and %q",
					ErrDuplicateDataPlane, reg.DataPlane, other.Name, reg.Name)
			}
		}
	}
	// One plugin owns each attribute code, so the decoder `ze bgp decode` uses
	// never depends on map order.
	for code, dec := range reg.AttributeJSONDecoders {
		if dec.Key == "" {
			return fmt.Errorf("%w: plugin %q attribute %d has no key", ErrInvalidAttributeDecoder, reg.Name, code)
		}
		if dec.Decode == nil {
			return fmt.Errorf("%w: plugin %q attribute %d has no decode function", ErrInvalidAttributeDecoder, reg.Name, code)
		}
		for _, other := range plugins {
			if _, dup := other.AttributeJSONDecoders[code]; dup {
				return fmt.Errorf("%w: attribute %d claimed by %q and %q",
					ErrDuplicateAttributeDecoder, code, other.Name, reg.Name)
			}
		}
	}
	for i, dc := range reg.DoctorChecks {
		if err := validateDoctorCheckDef(reg.Name, i, dc); err != nil {
			return err
		}
	}
	for _, root := range reg.BootHoldRoots {
		if strings.TrimPrefix(root, "/") == "" {
			return fmt.Errorf("registry: plugin %q has empty boot-hold root", reg.Name)
		}
	}
	if err := validateDataPlaneDecl(&reg); err != nil {
		return err
	}
	if err := validateApplyOrderDecl(&reg); err != nil {
		return err
	}

	stored := cloneRegistration(&reg)
	fillDataPlaneFeatureNames(stored)
	for _, need := range waitingNeeds[reg.Name] {
		updated, err := withConfigNeed(stored, need)
		if err != nil {
			return err
		}
		stored = updated
	}
	delete(waitingNeeds, reg.Name)
	plugins[reg.Name] = stored
	slogutil.RegisterSubsystem(slogutil.CanonicalSubsystemName(reg.Name), reg.Description)
	for _, ft := range reg.FilterTypes {
		filterTypes[ft] = reg.Name
	}
	rebuildFamilyIndexLocked()
	return nil
}

// FilterTypesMap returns a copy of the (filter-type -> plugin-name) map.
// Used by config validation to enumerate known filter types.
func FilterTypesMap() map[string]string {
	mu.RLock()
	defer mu.RUnlock()
	out := make(map[string]string, len(filterTypes))
	maps.Copy(out, filterTypes)
	return out
}

// SetMetricsRegistry stores the metrics registry for plugin injection and
// configures every plugin that was already started without one.
//
// Called by the config loader after creating the Prometheus registry, which is
// AFTER the plugin processes have been spawned (see metricsPending). The drain
// is what makes a plugin's counters exist at all.
//
// It is a runtime seam, callable after Seal: the registry is created while
// the daemon starts, after the registry is sealed.
func SetMetricsRegistry(reg metrics.Registry) {
	mu.Lock()
	metricsRegistry = reg
	server := pluginServerInstance
	if reg == nil {
		// Nothing to inject, so the deferred hooks stay deferred. Draining them
		// here would mark them configured and then run nothing, which is the
		// original bug with an extra step: the real registry that arrives later
		// would find the pending set already emptied.
		mu.Unlock()
		return
	}
	pending := make(map[string]func(metrics.Registry), len(metricsPending))
	maps.Copy(pending, metricsPending)
	clear(metricsPending)
	for name := range pending {
		metricsConfigured[name] = true
	}
	mu.Unlock()

	// The subjects of this process belong to no single plugin: each owner
	// declares its own when the program starts. They come first, so that a
	// metric that takes one of their names meets it here.
	if subjects, can := reg.(interface{ RegisterSubjects() }); can {
		subjects.RegisterSubjects()
	}
	if server != nil {
		server.SetMetricsRegistry(reg)
	}
	// Invoked outside the lock: a plugin's ConfigureMetrics builds its collectors
	// and is free to call back into this package.
	for _, fn := range pending {
		fn(reg)
	}
}

// InjectPluginMetrics gives a starting plugin its metrics registry, or defers
// the hook until one exists.
//
// The spawn path calls this instead of reading GetMetricsRegistry itself: a nil
// answer at spawn time is the NORMAL case, not an "off" signal, so dropping the
// hook there is what left every plugin's counters unregistered for the process
// lifetime. Idempotent per plugin name -- the second caller is a no-op, so a
// plugin spawned after the registry exists is never configured twice.
//
// It is a runtime seam, callable after Seal: a plugin is spawned after
// the registry is sealed.
func InjectPluginMetrics(name string, fn func(metrics.Registry)) {
	if fn == nil {
		return
	}
	mu.Lock()
	if metricsConfigured[name] {
		mu.Unlock()
		return
	}
	reg := metricsRegistry
	if reg == nil {
		metricsPending[name] = fn
		mu.Unlock()
		return
	}
	metricsConfigured[name] = true
	mu.Unlock()

	fn(reg)
}

// GetMetricsRegistry returns the stored metrics registry, or nil.
func GetMetricsRegistry() metrics.Registry {
	mu.RLock()
	defer mu.RUnlock()
	return metricsRegistry
}

// SetEventBus stores the EventBus instance for plugin injection.
// Called by the engine after creating the plugin server (which implements
// ze.EventBus).
//
// It is a runtime seam, callable after Seal: the plugin server is created
// after the registry is sealed.
func SetEventBus(eventBus ze.EventBus) {
	mu.Lock()
	defer mu.Unlock()
	eventBusInstance = eventBus
}

// GetEventBus returns the stored EventBus instance, or nil.
func GetEventBus() ze.EventBus {
	mu.RLock()
	defer mu.RUnlock()
	return eventBusInstance
}

// SetPluginServer stores the plugin server instance for injection into plugins.
//
// It is a runtime seam, callable after Seal: the plugin server is created
// after the registry is sealed.
func SetPluginServer(server PluginServerAccessor) {
	mu.Lock()
	pluginServerInstance = server
	reg := metricsRegistry
	mu.Unlock()
	if server != nil && reg != nil {
		server.SetMetricsRegistry(reg)
	}
}

// GetPluginServer returns the stored plugin server instance, or nil.
func GetPluginServer() PluginServerAccessor {
	mu.RLock()
	defer mu.RUnlock()
	return pluginServerInstance
}

// DaemonStopping answers whether the daemon's plugin server has begun to stop.
// The server stops the plugins in the reverse of their start order, within one
// time limit, and all together when it has no such order
// (process.ProcessManager.StopByTier). A BFD client can therefore see the BFD
// engine stop before its own plugin is stopped. It asks here before it warns that
// it now runs without BFD, which is false at daemon stop. The answer is there
// before the first of them stops: Server.Stop marks the server stopped before it
// closes any plugin connection.
//
// With no server stored the answer is false, so a client keeps its warning in
// every case this cannot tell apart.
func DaemonStopping() bool {
	server := GetPluginServer()
	if server == nil {
		return false
	}
	return !server.Running()
}

// CommandQuery reads one command's document through the caller's daemon
// request context. It preserves cancellation and authorization on nested reads.
type CommandQuery func(command string) (map[string]any, error)

// NTPSyncProvider reads synchronization metadata through a command query. Nil
// metadata with no refusal is an authoritative inactive client, not missing state.
type NTPSyncProvider func(CommandQuery) (map[string]any, *opererr.Error)

// SetNTPSyncProvider registers the NTP owner's synchronization reader.
// Called by the NTP plugin at init time.
//
// It is a runtime seam, callable after Seal: the provider is process wiring
// for show system date, not registration metadata, so the seal does not judge
// it.
func SetNTPSyncProvider(fn NTPSyncProvider) {
	mu.Lock()
	defer mu.Unlock()
	ntpSyncProvider = fn
}

// GetNTPSyncInfo reads the registered NTP state provider. An absent provider
// refuses the read; nil metadata with no refusal is the registered provider's
// answer that NTP is unconfigured or disabled.
func GetNTPSyncInfo(query CommandQuery) (map[string]any, *opererr.Error) {
	mu.RLock()
	fn := ntpSyncProvider
	mu.RUnlock()
	if fn == nil {
		return nil, opererr.New(
			"show system date cannot read NTP state: the NTP provider is unavailable",
			"An unavailable reader does not mean NTP is disabled. Install a build with NTP support, then retry the command.",
			"ze show system date")
	}
	return fn(query)
}

// Lookup returns a clone of the registration for a named plugin, or nil if
// not found. The clone shares no slice or map with the registry
// (cloneRegistration), so a caller that writes into it changes nothing the
// next Lookup or All answers. A per-event caller that needs one field reads it
// through an accessor that answers a value (StartOrderEdges,
// RegisteredSessionReady) rather than paying for the clone.
func Lookup(name string) *Registration {
	fullHandouts.Add(1)
	return lookupRegistration(name, cloneRegistration)
}

// fullHandouts counts the calls of Lookup and All, the two accessors whose
// clone copies each registration's compiled YANG declaration with the rest of
// it. FullHandouts reads it.
var fullHandouts atomic.Uint64

// FullHandouts answers how many times Lookup or All has run in this process.
// A test reads it before and after a path to prove the path reads
// registration metadata through AllWithoutYANG, LookupWithoutYANG or a value
// accessor, and never pays for copying the compiled YANG: config validation
// builds its peer populations more than once per config, and that copy was a
// third of its CPU time. Safe for concurrent use.
func FullHandouts() uint64 {
	return fullHandouts.Load()
}

// LookupWithoutYANG returns a detached copy of a named registration with its
// compiled YANG declaration omitted. It returns nil for an unknown name.
func LookupWithoutYANG(name string) *Registration {
	return lookupRegistration(name, cloneRegistrationWithoutYANG)
}

func lookupRegistration(name string, clone func(*Registration) *Registration) *Registration {
	mu.RLock()
	defer mu.RUnlock()
	reg, found := plugins[name]
	if !found {
		return nil
	}
	return clone(reg)
}

// All returns a clone of every registration, sorted by name. Like Lookup, it
// shares nothing with the registry.
func All() []*Registration {
	fullHandouts.Add(1)
	return listRegistrations(cloneRegistration)
}

// AllWithoutYANG returns detached copies of the registrations sorted by
// name, with their compiled YANG declarations omitted.
func AllWithoutYANG() []*Registration {
	return listRegistrations(cloneRegistrationWithoutYANG)
}

func listRegistrations(clone func(*Registration) *Registration) []*Registration {
	mu.RLock()
	defer mu.RUnlock()

	names := make([]string, 0, len(plugins))
	for name := range plugins {
		names = append(names, name)
	}
	slices.Sort(names)

	result := make([]*Registration, len(names))
	for i, name := range names {
		result[i] = clone(plugins[name])
	}
	return result
}

// Names returns all registered plugin names sorted alphabetically.
func Names() []string {
	mu.RLock()
	defer mu.RUnlock()

	names := make([]string, 0, len(plugins))
	for name := range plugins {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

// SelectableNames returns plugin-name completion choices from the live registry.
// Hidden registrations remain available to runtime and catalog consumers.
func SelectableNames() []string {
	mu.RLock()
	defer mu.RUnlock()
	names := make([]string, 0, len(plugins))
	for name, registration := range plugins {
		if registration.HideFromSelection {
			continue
		}
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

// UniqueSelectableCommandProvider returns the compiled plugin that can be
// configured to serve command. It returns false when the choice is absent or
// ambiguous. It reads only command declarations, and is safe for concurrent use.
func UniqueSelectableCommandProvider(command string) (string, bool) {
	mu.RLock()
	defer mu.RUnlock()

	var provider string
	for _, reg := range plugins {
		if reg.HideFromSelection {
			continue
		}
		for i := range reg.Commands {
			decl := &reg.Commands[i]
			if decl.Name != command {
				continue
			}
			if provider != "" {
				return "", false
			}
			provider = reg.Name
			break
		}
	}
	return provider, provider != ""
}

// Has returns true if a plugin with the given name is registered.
func Has(name string) bool {
	mu.RLock()
	defer mu.RUnlock()
	_, ok := plugins[name]
	return ok
}

// StartOrderEdges answers the three edge lists of the registration filed
// under name, in the order Dependencies, OptionalDependencies, StartAfter, as
// copies the caller may keep. registered is false when no registration is
// filed under name, and the edges are then empty. It exists for a per-event
// caller (the BGP server orders state delivery by these edges on every peer
// state change), which a Lookup clone of the whole registration would cost an
// allocation per field. Safe for concurrent use.
func StartOrderEdges(name string) (edges [3][]string, registered bool) {
	mu.RLock()
	defer mu.RUnlock()
	reg, found := plugins[name]
	if !found {
		return edges, false
	}
	return [3][]string{
		slices.Clone(reg.Dependencies),
		slices.Clone(reg.OptionalDependencies),
		slices.Clone(reg.StartAfter),
	}, true
}

// RegisteredSessionReady answers Registration.SignalsSessionReady of the
// registration filed under name. registered is false when none is, and the
// caller MUST then ask elsewhere: unlike SignalsSessionReady, it never asks
// the runtime seam, so the seam itself may call it without recursing. Safe
// for concurrent use.
func RegisteredSessionReady(name string) (signals, registered bool) {
	mu.RLock()
	defer mu.RUnlock()
	reg, found := plugins[name]
	if !found {
		return false, false
	}
	return reg.SignalsSessionReady, true
}

// RegisterBuiltinFamilies records engine-builtin families (e.g., ipv4/unicast)
// that are not part of a plugin but should appear in FamilyMap. Called from
// init() in the engine's family package. The source identifies the origin
// (e.g., "builtin"). After Seal it panics and records nothing.
func RegisterBuiltinFamilies(source string, families []string) {
	mu.Lock()
	defer mu.Unlock()
	panicIfSealedLocked("RegisterBuiltinFamilies", "builtin families", source)

	for _, f := range families {
		builtinFamilies[f] = source
	}
}

// DeclaredFamily resolves an explicit configuration name from declarations
// already read from external endpoints. A numeric identity is required for a
// family absent from the live registry. Conflicting declarations leave the
// name unresolved until the startup tier judges each declaration.
func DeclaredFamily(name string, declarations []rpc.FamilyDecl) (family.Family, bool) {
	afiName, safiName, ok := strings.Cut(name, "/")
	if !ok {
		return family.Family{}, false
	}
	if afiName == "" {
		return family.Family{}, false
	}
	if safiName == "" {
		return family.Family{}, false
	}
	var found family.Family
	for _, decl := range declarations {
		if decl.Name != name {
			continue
		}
		if decl.AFI == 0 && decl.SAFI == 0 {
			continue
		}
		f := family.Family{AFI: family.AFI(decl.AFI), SAFI: family.SAFI(decl.SAFI)}
		if found != (family.Family{}) && found != f {
			return family.Family{}, false
		}
		found = f
	}
	return found, found != (family.Family{})
}

// FamilyMap returns a map from address family to plugin name.
// Only includes plugin-registered families (used for decode routing).
func FamilyMap() map[string]string {
	mu.RLock()
	defer mu.RUnlock()

	m := make(map[string]string)
	for _, reg := range plugins {
		for _, f := range reg.Families {
			m[f] = reg.Name
		}
	}
	return m
}

// AllFamilies returns a map from address family to source name.
// Includes both plugin-registered and engine-builtin families.
// Used for completion and inventory where all known families should appear.
func AllFamilies() map[string]string {
	mu.RLock()
	defer mu.RUnlock()

	m := make(map[string]string)
	maps.Copy(m, builtinFamilies)
	for _, reg := range plugins {
		for _, f := range reg.Families {
			m[f] = reg.Name
		}
	}
	return m
}

// CapabilityMap returns a map from capability code to plugin name.
// Built from all registered plugins' CapabilityCodes fields.
func CapabilityMap() map[uint8]string {
	mu.RLock()
	defer mu.RUnlock()

	m := make(map[uint8]string)
	for _, reg := range plugins {
		for _, code := range reg.CapabilityCodes {
			m[code] = reg.Name
		}
	}
	return m
}

// AttributeJSONDecoder renders one path attribute's value as JSON under Key.
// Decode answers an empty map when the value holds nothing it can render.
type AttributeJSONDecoder struct {
	Key    string
	Decode func(value []byte) map[string]any
}

// AttributeJSONDecoderFor answers the registered JSON decoder of attribute
// code, and false when no registered plugin declares one. Safe for
// concurrent use.
func AttributeJSONDecoderFor(code uint8) (AttributeJSONDecoder, bool) {
	mu.RLock()
	defer mu.RUnlock()
	for _, reg := range plugins {
		if dec, ok := reg.AttributeJSONDecoders[code]; ok {
			return dec, true
		}
	}
	return AttributeJSONDecoder{}, false
}

// InProcessDecoders returns a map from plugin name to decode function.
// Only includes plugins that registered an InProcessDecoder.
func InProcessDecoders() map[string]func(input, output *bytes.Buffer) int {
	mu.RLock()
	defer mu.RUnlock()

	m := make(map[string]func(input, output *bytes.Buffer) int)
	for _, reg := range plugins {
		if reg.InProcessDecoder != nil {
			m[reg.Name] = reg.InProcessDecoder
		}
	}
	return m
}

// YANGSchemas returns a detached copy of each plugin's declared compiled
// module. Only includes plugins that registered a YANG schema.
func YANGSchemas() map[string]*model.Module {
	mu.RLock()
	defer mu.RUnlock()

	m := make(map[string]*model.Module)
	for _, reg := range plugins {
		if reg.YANG != nil {
			m[reg.Name] = cloneYANGModule(reg.YANG)
		}
	}
	return m
}

// AddConfigRead adds root to the ConfigReads of the registered plugin name,
// from the init() of the package whose config holds that root. It exists for
// a reader whose roots are themselves registered later than the reader: the
// policy plugin reads every root that declares a Loc-RIB import attachment,
// and each of those packages imports policy, so policy registers first.
// Adding a root already read is a no-op. An unregistered name is an error.
// After Seal it refuses with ErrRegistrySealed and changes nothing.
//
// It stores a new registration rather than writing the stored one, so a
// Snapshot taken before it keeps the registration it recorded.
func AddConfigRead(name, root string) error {
	mu.Lock()
	defer mu.Unlock()
	if err := refuseSealedLocked("plugin "+strconv.Quote(name)+" config read", root); err != nil {
		return err
	}
	reg, ok := plugins[name]
	if !ok {
		return fmt.Errorf("plugin %q is not registered, so it cannot read config root %q", name, root)
	}
	if slices.Contains(reg.ConfigReads, root) {
		return nil
	}
	updated := cloneRegistration(reg)
	updated.ConfigReads = append(updated.ConfigReads, root)
	plugins[name] = updated
	rebuildFamilyIndexLocked()
	return nil
}

// AddConfigNeed adds need (and each provider it names as an optional
// dependency) to the plugin owner, from the init() of an augmenting package
// whose config leaf needs a provider plugin without the parent component
// naming that provider. Adding an identical need already present is a no-op.
// Go orders two packages that do not import each other by their paths, so the
// owner may register later: the need then waits and Register adds it, and Seal
// refuses a need whose owner never came. An invalid need returns an error at
// once, whether or not the owner is registered, without mutating the registry.
// After Seal it refuses with ErrRegistrySealed and changes nothing.
//
// It stores a new registration rather than writing the stored one, so a
// Snapshot taken before it keeps the registration it recorded.
func AddConfigNeed(owner string, need ConfigNeed) error {
	mu.Lock()
	defer mu.Unlock()
	if err := refuseSealedLocked("plugin "+strconv.Quote(owner)+" config need", strings.Join(need.Path, " ")); err != nil {
		return err
	}
	if owner == "" {
		return ErrEmptyName
	}
	reg, registered := plugins[owner]
	if !registered {
		if _, err := withConfigNeed(&Registration{Name: owner}, need); err != nil {
			return err
		}
		waitingNeeds[owner] = append(waitingNeeds[owner], cloneConfigNeed(need))
		return nil
	}
	updated, err := withConfigNeed(reg, need)
	if err != nil {
		return err
	}
	plugins[owner] = updated
	rebuildFamilyIndexLocked()
	return nil
}

// ConfigSectionRoots returns every root the plugin receives config for: the
// roots it owns, then the roots it only reads. Auto-loading uses ConfigRoots
// alone, because a root the plugin only reads says nothing about whether the
// plugin is needed.
func (r *Registration) ConfigSectionRoots() []string {
	return slices.Concat(r.ConfigRoots, r.ConfigReads)
}

// ConfigReadsOf returns a copy of Registration.ConfigReads for name, or nil
// when name is not registered or declares none. Safe for concurrent use.
func ConfigReadsOf(name string) []string {
	mu.RLock()
	defer mu.RUnlock()

	reg := plugins[name]
	if reg == nil {
		return nil
	}
	return slices.Clone(reg.ConfigReads)
}

// ConfigRootsOf returns a copy of Registration.ConfigRoots for name, or nil
// when name is not registered or declares none. Safe for concurrent use.
func ConfigRootsOf(name string) []string {
	mu.RLock()
	defer mu.RUnlock()

	reg := plugins[name]
	if reg == nil {
		return nil
	}
	return slices.Clone(reg.ConfigRoots)
}

// ConfigSectionRootsOf returns a fresh slice of every config root name receives
// (ConfigRoots followed by ConfigReads), or nil when name is not registered or
// declares none. Safe for concurrent use.
func ConfigSectionRootsOf(name string) []string {
	mu.RLock()
	defer mu.RUnlock()

	reg := plugins[name]
	if reg == nil {
		return nil
	}
	return reg.ConfigSectionRoots()
}

// ConfigRootsMap returns a map from plugin name to config roots.
// Only includes plugins that declared config roots. Each list is a copy, so a
// caller that writes into it changes nothing the registry holds.
func ConfigRootsMap() map[string][]string {
	mu.RLock()
	defer mu.RUnlock()

	m := make(map[string][]string)
	for _, reg := range plugins {
		if len(reg.ConfigRoots) > 0 {
			m[reg.Name] = slices.Clone(reg.ConfigRoots)
		}
	}
	return m
}

// ChildConfigRoots returns the sorted, deduplicated direct child segment names
// of every registered ConfigRoot nested under parent (for example, "epe" and
// "ls-export" for parent "bgp" when plugins own "bgp/epe" and "bgp/ls-export").
// A parent's own plugin reads this to exclude sub-trees owned by child plugins
// instead of hardcoding their names.
func ChildConfigRoots(parent string) []string {
	if parent == "" {
		return nil
	}
	prefix := parent + "/"
	mu.RLock()
	defer mu.RUnlock()

	seen := make(map[string]bool)
	for _, reg := range plugins {
		for _, root := range reg.ConfigRoots {
			rest, ok := strings.CutPrefix(root, prefix)
			if !ok {
				continue
			}
			if rest == "" {
				continue
			}
			child, _, _ := strings.Cut(rest, "/")
			if child != "" {
				seen[child] = true
			}
		}
	}
	if len(seen) == 0 {
		return nil
	}
	return slices.Sorted(maps.Keys(seen))
}

// ConfigSectionRootsMap returns a map from plugin name to every root the plugin
// receives config for (ConfigSectionRoots): the roots it owns, then the roots it
// only reads. Only includes plugins that receive at least one root.
//
// It is the delivery inventory. joinConfigReads (plugin/server/startup.go) adds
// the read roots to WantsConfigRoots, which commit and reload select on, so a
// change under a read root reaches every running reader. The config claim gate
// counts from this map; auto-loading counts from ConfigRootsMap, because a root
// a plugin only reads says nothing about whether the plugin is needed.
func ConfigSectionRootsMap() map[string][]string {
	mu.RLock()
	defer mu.RUnlock()

	m := make(map[string][]string)
	for _, reg := range plugins {
		if roots := reg.ConfigSectionRoots(); len(roots) > 0 {
			m[reg.Name] = roots
		}
	}
	return m
}

// PluginsForConfigPaths answers, sorted, every registered plugin that owns a
// config root (Registration.ConfigRoots) among paths, the container paths a
// config holds (config.CollectContainerPaths). It is the one answer to "which
// plugins does this config select by its roots": boot auto-load starts these
// (plugin/server getConfigPathPlugins), and the validate and commit doors
// resolve their dependencies (config.VerifyPluginConfig), so the two cannot
// disagree about which plugins a config needs.
//
// A root a plugin only reads (ConfigReads) selects nothing.
func PluginsForConfigPaths(paths []string) []string {
	present := make(map[string]bool, len(paths))
	for _, path := range paths {
		present[path] = true
	}

	mu.RLock()
	defer mu.RUnlock()

	var selected []string
	for _, reg := range plugins {
		if slices.ContainsFunc(reg.ConfigRoots, func(root string) bool { return present[root] }) {
			selected = append(selected, reg.Name)
		}
	}
	slices.Sort(selected)

	return selected
}

// ClaimsFor returns the exclusive runtime roles a registered plugin declares
// (Registration.Claims). Returns nil for an unregistered name -- an unknown
// plugin claims nothing, which is the fail-closed answer: the plugin whose
// default would be stood down keeps running it. See Registration.Claims.
// The answer is a copy, so a caller that writes into it changes nothing the
// registry holds.
func ClaimsFor(name string) []string {
	mu.RLock()
	defer mu.RUnlock()

	reg := plugins[name]
	if reg == nil {
		return nil
	}
	return slices.Clone(reg.Claims)
}

// ClaimSessionScopeFor returns the session-fact scope limiting when name's
// Claims and SignalsSessionReady apply. Empty/nil means all sessions reached by
// the compiled bus filter.
func ClaimSessionScopeFor(name string) []rpc.FilterSessionFact {
	mu.RLock()
	defer mu.RUnlock()

	reg := plugins[name]
	if reg == nil {
		return nil
	}
	return slices.Clone(reg.ClaimSessionScope)
}

// RequiresPeerUpBarrier reports whether a registered plugin declares
// Registration.PeerUpBarrier. Returns false for an unregistered name: an
// unknown plugin is not waited for, which is the only safe answer here --
// counting a plugin that will never signal would delay every peer's
// End-of-RIB to the barrier timeout. The engine additionally intersects this
// with the plugins actually subscribed to state events, so a declared-but-
// unsubscribed plugin is never expected either.
func RequiresPeerUpBarrier(name string) bool {
	mu.RLock()
	defer mu.RUnlock()

	reg := plugins[name]
	if reg == nil {
		return false
	}
	return reg.PeerUpBarrier
}

type sessionReadyLookup struct {
	query func(process string) bool
}

type registryNamesLookup struct {
	query func(process string) []string
}

// SignalsSessionReady reads the current server's Process declaration when its
// runtime seam is installed. This rule applies even when the process name also
// names a compiled registration. Without a server seam, compiled metadata keeps
// its static answer. Neither readiness nor fencing grants peer permission.
func SignalsSessionReady(name string) bool {
	mu.RLock()
	reg := plugins[name]
	runtime := runtimeSessionReady
	mu.RUnlock()
	if runtime != nil {
		return runtime.query(name)
	}
	if reg == nil {
		return false
	}
	return reg.SignalsSessionReady
}

// SetRuntimeSessionReady installs the current server's readiness lookup for
// every process name. The server MUST read its current Process and MUST NOT lend
// compiled readiness to an external program. Passing nil restores compiled-only
// static answers. The caller MUST run the returned release when its server stops;
// release leaves a newer server's lookup in place. Safe after Seal; the registry
// mutex is not held during lookup.
// It is a runtime seam, callable after Seal.
func SetRuntimeSessionReady(fn func(process string) bool) func() {
	var publication *sessionReadyLookup
	if fn != nil {
		publication = &sessionReadyLookup{query: fn}
	}
	mu.Lock()
	runtimeSessionReady = publication
	mu.Unlock()
	return func() {
		mu.Lock()
		defer mu.Unlock()
		if runtimeSessionReady == publication {
			runtimeSessionReady = nil
		}
	}
}

// SetRuntimeRegistryNames installs the seam that resolves a process name to
// the registry names its config uses, so a declaration made by a compile-time
// Registration reaches a process the operator attached under an alias
// (FencesLiveForwards). Called once at server startup; nil removes it.
// The caller MUST run the returned release when its server stops; release leaves
// a newer server's lookup in place.
//
// It is a runtime seam, callable after Seal: the plugin server starts after
// the registry is sealed.
func SetRuntimeRegistryNames(fn func(process string) []string) func() {
	var publication *registryNamesLookup
	if fn != nil {
		publication = &registryNamesLookup{query: fn}
	}
	mu.Lock()
	runtimeRegistryNames = publication
	mu.Unlock()
	return func() {
		mu.Lock()
		defer mu.Unlock()
		if runtimeRegistryNames == publication {
			runtimeRegistryNames = nil
		}
	}
}

// rpcHandlers holds RPC method handlers registered by plugins via AddRPCHandlers.
// Separate from Registration.RPCHandlers to allow registration from packages that
// cannot be imported by the plugin's register.go without creating cycles.
//
//nolint:gochecknoglobals // Package-level registry, same pattern as plugins map.
var rpcHandlers = make(map[string]func(json.RawMessage) (any, error))

// AddRPCHandlers registers RPC method handlers. Called from init() in packages
// that provide codec/decode handlers (e.g., bgp/server). Thread-safe: protected
// by the package mutex. After Seal it panics and records nothing.
func AddRPCHandlers(handlers map[string]func(json.RawMessage) (any, error)) {
	mu.Lock()
	defer mu.Unlock()
	panicIfSealedLocked("AddRPCHandlers", "RPC handlers", textbuf.Join(slices.Sorted(maps.Keys(handlers)), ","))
	maps.Copy(rpcHandlers, handlers)
}

// CollectRPCHandlers returns a merged map of all registered RPC method handlers.
// Includes handlers from both Registration.RPCHandlers and AddRPCHandlers.
func CollectRPCHandlers() map[string]func(json.RawMessage) (any, error) {
	mu.RLock()
	defer mu.RUnlock()

	handlers := make(map[string]func(json.RawMessage) (any, error))
	// Handlers from Registration structs.
	for _, reg := range plugins {
		maps.Copy(handlers, reg.RPCHandlers)
	}
	// Handlers from AddRPCHandlers (e.g., bgp/server/codec.go).
	maps.Copy(handlers, rpcHandlers)
	return handlers
}

// IsFatalOnConfigError returns true if the named plugin has FatalOnConfigError set.
func IsFatalOnConfigError(name string) bool {
	mu.RLock()
	defer mu.RUnlock()
	if reg, ok := plugins[name]; ok {
		return reg.FatalOnConfigError
	}
	return false
}

// rebuildFamilyIndexLocked rebuilds the family -> registration reverse index.
// Caller MUST hold mu write lock.
func rebuildFamilyIndexLocked() {
	m := make(map[string]*Registration, len(familyIndex))
	for _, reg := range plugins {
		for _, f := range reg.Families {
			m[f] = reg
		}
	}
	familyIndex = m
}

// PluginForFamily returns the plugin name that handles a given address family.
// Returns empty string if no plugin is registered for the family.
func PluginForFamily(family string) string {
	mu.RLock()
	defer mu.RUnlock()

	if reg := familyIndex[family]; reg != nil {
		return reg.Name
	}
	return ""
}

// PluginForDataPlane returns the plugin that programs the named data plane,
// and whether one is registered. An unknown data plane reports false rather
// than an empty name, which a caller could otherwise start as a plugin.
func PluginForDataPlane(dataPlane string) (string, bool) {
	if dataPlane == "" {
		return "", false
	}

	mu.RLock()
	defer mu.RUnlock()

	for _, reg := range plugins {
		if reg.DataPlane == dataPlane {
			return reg.Name, true
		}
	}
	return "", false
}

// ProgramsFIB reports whether the named plugin declares that it writes the
// system RIB's routes into a forwarding path, and is therefore the operator's
// data-plane choice. An unregistered name programs nothing.
func ProgramsFIB(name string) bool {
	mu.RLock()
	defer mu.RUnlock()

	reg, ok := plugins[name]
	return ok && reg.ProgramsFIB
}

// NeedsDataPlane reports whether the named plugin declares that its routes
// reach the forwarding path only through a data-plane writer. An unregistered
// name needs nothing.
func NeedsDataPlane(name string) bool {
	mu.RLock()
	defer mu.RUnlock()

	reg, ok := plugins[name]
	return ok && reg.NeedsDataPlane
}

// networkInstanceRootPrefix is the declared-root prefix identifying a
// per-network-instance configuration block (`network/instance/*/<block>`).
const networkInstanceRootPrefix = ni.ConfigRoot + "/" + ni.InstanceListKey + "/" + AnyEntry + "/"

// PluginSupportsNetworkInstance reports whether the registered plugin named
// name runs across named network instances. A plugin qualifies when its
// Registration sets SupportsNetworkInstance or declares a `network/instance/*/`
// wildcard root in ConfigRoots or ConfigReads. Unregistered and unmarked
// plugins answer false (fail closed: default instance only). Safe for
// concurrent use.
func PluginSupportsNetworkInstance(name string) bool {
	mu.RLock()
	reg := plugins[name]
	mu.RUnlock()
	return registrationSupportsNetworkInstance(reg)
}

func registrationSupportsNetworkInstance(reg *Registration) bool {
	if reg == nil {
		return false
	}
	if reg.SupportsNetworkInstance {
		return true
	}
	if slices.ContainsFunc(reg.ConfigRoots, hasNetworkInstanceRootPrefix) {
		return true
	}
	return slices.ContainsFunc(reg.ConfigReads, hasNetworkInstanceRootPrefix)
}

func hasNetworkInstanceRootPrefix(root string) bool {
	return strings.HasPrefix(root, networkInstanceRootPrefix)
}

// ExitConfirmsCleanup reports whether the named plugin declares
// Registration.ExitConfirmsCleanup. An unregistered name answers false.
// Safe for concurrent use.
func ExitConfirmsCleanup(name string) bool {
	mu.RLock()
	defer mu.RUnlock()

	reg, ok := plugins[name]
	return ok && reg.ExitConfirmsCleanup
}

// RunsInProcessOnly reports whether the named plugin declares
// Registration.RunsInProcessOnly, and whether name is registered.
// Safe for concurrent use.
func RunsInProcessOnly(name string) (inProcessOnly, registered bool) {
	mu.RLock()
	defer mu.RUnlock()

	reg, ok := plugins[name]
	if !ok {
		return false, false
	}
	return reg.RunsInProcessOnly, true
}

// RunnerHooks holds the immutable function callbacks needed to launch an
// internal plugin in-process. Function values cannot be mutated through a copy,
// so InternalRunnerHooks returns them directly without reflection or YANG cloning.
type RunnerHooks struct {
	RunEngine             func(conn net.Conn) int
	ConfigureEngineLogger func(loggerName string)
	ConfigureMetrics      func(reg metrics.Registry)
	ConfigureEventBus     func(eventBus ze.EventBus)
	ConfigurePluginServer func(server PluginServerAccessor)
}

// InternalRunnerHooks returns the runner and configuration callbacks registered
// under name, and whether name is registered. Safe for concurrent use.
func InternalRunnerHooks(name string) (RunnerHooks, bool) {
	mu.RLock()
	defer mu.RUnlock()

	reg, ok := plugins[name]
	if !ok {
		return RunnerHooks{}, false
	}
	return RunnerHooks{
		RunEngine:             reg.RunEngine,
		ConfigureEngineLogger: reg.ConfigureEngineLogger,
		ConfigureMetrics:      reg.ConfigureMetrics,
		ConfigureEventBus:     reg.ConfigureEventBus,
		ConfigurePluginServer: reg.ConfigurePluginServer,
	}, true
}

// StartupDeps holds detached copies of the dependency, ordering, and
// config-need metadata a registration declares for startup graph walks.
type StartupDeps struct {
	Name                 string
	Dependencies         []string
	OptionalDependencies []string
	StartAfter           []string
	ConfigNeeds          []ConfigNeed
}

// StartupDepsOf returns detached copies of the dependency, ordering, and
// config-need declarations registered under name, and whether name is
// registered. Safe for concurrent use.
func StartupDepsOf(name string) (StartupDeps, bool) {
	mu.RLock()
	defer mu.RUnlock()

	reg, ok := plugins[name]
	if !ok {
		return StartupDeps{}, false
	}
	return StartupDeps{
		Name:                 reg.Name,
		Dependencies:         slices.Clone(reg.Dependencies),
		OptionalDependencies: slices.Clone(reg.OptionalDependencies),
		StartAfter:           slices.Clone(reg.StartAfter),
		ConfigNeeds:          cloneConfigNeeds(reg.ConfigNeeds),
	}, true
}

func cloneConfigNeeds(src []ConfigNeed) []ConfigNeed {
	if len(src) == 0 {
		return nil
	}
	out := make([]ConfigNeed, len(src))
	for i := range src {
		out[i] = ConfigNeed{
			Path:      slices.Clone(src[i].Path),
			Value:     src[i].Value,
			Providers: slices.Clone(src[i].Providers),
		}
	}
	return out
}

// RequiredPlugins returns deduplicated plugin names needed for the given families.
func RequiredPlugins(families []string) []string {
	seen := make(map[string]bool)
	var result []string
	for _, fam := range families {
		if p := PluginForFamily(fam); p != "" && !seen[p] {
			seen[p] = true
			result = append(result, p)
		}
	}
	return result
}

// DecodeNLRIByFamily finds the plugin registered for a family and calls its
// in-process NLRI decoder. addPath states whether each NLRI in hexData is
// prefixed with a 4-octet Path Identifier (RFC 7911 Section 3).
// withdraw selects MP_UNREACH withdrawal semantics; false means announcement.
// Returns the JSON result and nil on success.
// Returns an error if no decoder is registered or the decoder fails.
// This is the fast path — external plugins use RPC via Server.DecodeNLRI instead.
func DecodeNLRIByFamily(family, hexData string, addPath, withdraw bool) (json.RawMessage, error) {
	mu.RLock()
	defer mu.RUnlock()

	if reg := familyIndex[family]; reg != nil && reg.InProcessNLRIDecoder != nil {
		data, err := reg.InProcessNLRIDecoder(family, hexData, addPath, withdraw)
		if err != nil {
			return nil, err
		}
		raw, err := json.Marshal(data)
		if err != nil {
			return nil, fmt.Errorf("marshal NLRI decode result: %w", err)
		}
		return raw, nil
	}
	return nil, fmt.Errorf("no NLRI decoder for family %s", family)
}

// EncodeNLRIByFamily finds the plugin registered for a family and calls its
// in-process NLRI encoder. Returns the hex result and nil on success.
// Returns an error if no encoder is registered or the encoder fails.
// This is the fast path — external plugins use RPC via Server.EncodeNLRI instead.
func EncodeNLRIByFamily(family string, args []string) (string, error) {
	mu.RLock()
	defer mu.RUnlock()

	if reg := familyIndex[family]; reg != nil && reg.InProcessNLRIEncoder != nil {
		return reg.InProcessNLRIEncoder(family, args)
	}
	return "", fmt.Errorf("no NLRI encoder for family %s", family)
}

// HasNLRIEncoderForFamily reports whether the plugin registered for a family
// carries an in-process NLRI encoder, so a caller can ask whether
// EncodeNLRIByFamily will answer before it builds the argument list.
// It exists so no surface has to keep its own list of encodable families beside
// this registry: the CLI text parser asks it which families it can accept.
func HasNLRIEncoderForFamily(family string) bool {
	mu.RLock()
	defer mu.RUnlock()

	reg := familyIndex[family]
	return reg != nil && reg.InProcessNLRIEncoder != nil
}

// SectionRouteParserFor answers the config-route parser `update text` hands an
// `add` section of family to, and false when the family's plugin did not
// declare NLRISectionCarriesAttributes, registered no such parser, or no
// plugin registers the family. Safe for concurrent use.
func SectionRouteParserFor(family string) (func(req ConfigRouteRequest) (PluginRoute, error), bool) {
	mu.RLock()
	defer mu.RUnlock()

	reg := familyIndex[family]
	if reg == nil {
		return nil, false
	}
	if !reg.NLRISectionCarriesAttributes {
		return nil, false
	}
	if reg.InProcessConfigRouteParser == nil {
		return nil, false
	}
	return reg.InProcessConfigRouteParser, true
}

// RouteEncoderByFamily finds the plugin registered for a family and returns
// its in-process route encoder. Returns nil if no encoder is registered.
func RouteEncoderByFamily(family string) func(routeCmd, family string, localAS uint32, isIBGP, asn4, addPath bool) ([]byte, []byte, error) {
	mu.RLock()
	defer mu.RUnlock()

	if reg := familyIndex[family]; reg != nil && reg.InProcessRouteEncoder != nil {
		return reg.InProcessRouteEncoder
	}
	return nil
}

// ConfigRouteParserByFamily returns the config route parser registered for a
// family, or nil if none. Used by the central config dispatcher to delegate
// family-specific update-block parsing to plugins.
func ConfigRouteParserByFamily(family string) func(req ConfigRouteRequest) (PluginRoute, error) {
	mu.RLock()
	defer mu.RUnlock()

	if reg := familyIndex[family]; reg != nil && reg.InProcessConfigRouteParser != nil {
		return reg.InProcessConfigRouteParser
	}
	return nil
}

// writeUsage writes a formatted plugin list to w for help text.
// Each line follows the format: "  name    description".
func writeUsage(w io.Writer) error {
	regs := All()
	if len(regs) == 0 {
		return nil
	}

	// Find max name length for alignment.
	maxLen := 0
	for _, r := range regs {
		if len(r.Name) > maxLen {
			maxLen = len(r.Name)
		}
	}

	for _, r := range regs {
		padding := strings.Repeat(" ", maxLen-len(r.Name)+2)
		desc := r.Description
		if len(r.RFCs) > 0 {
			desc += " (RFC " + textbuf.Join(r.RFCs, ", ") + ")"
		}
		if _, err := fmt.Fprintf(w, "  %s%s%s\n", r.Name, padding, desc); err != nil { //nolint:errcheck // output
			return fmt.Errorf("writing usage: %w", err)
		}
	}
	return nil
}

// Reset clears the registry and its seal. Only for use in tests: a test that
// sealed MUST restore or reset, so the next test can register.
func Reset() {
	mu.Lock()
	defer mu.Unlock()
	sealed = false
	plugins = make(map[string]*Registration)
	waitingNeeds = make(map[string][]ConfigNeed)
	familyIndex = make(map[string]*Registration)
	filterTypes = make(map[string]string)
	reloadConformances = make(map[string]ReloadConformanceFixture)
	standaloneDataPlaneFeatures = nil
	rpcHandlers = make(map[string]func(json.RawMessage) (any, error))
	metricsRegistry = nil
	// Cleared with the registry they belong to: a deferred hook or a
	// "already configured" mark surviving Reset would make the next test's
	// SetMetricsRegistry configure a plugin from the previous one, or skip a
	// plugin that genuinely needs configuring.
	clear(metricsPending)
	clear(metricsConfigured)
	// Cleared with the registry it belongs to: a setup record surviving Reset
	// names a plugin the registry no longer holds, so `show plugin list` would
	// answer for a plugin this binary cannot run.
	clear(setupResults)
	eventBusInstance = nil
	ntpSyncProvider = nil
	// Cleared with the registry it belongs to: a seam surviving Reset answers
	// for a plugin server the next test never started.
	runtimeSessionReady = nil
	runtimeReplayFence = nil
	runtimeRegistryNames = nil
	filterDeclarations.mu.Lock()
	filterDeclarations.declared = nil
	filterDeclarations.insertions = nil
	filterDeclarations.loaded = nil
	filterDeclarations.mu.Unlock()
}

// RegistrySnapshot holds a complete copy of the registry state for test save/restore.
type RegistrySnapshot struct {
	plugins                     map[string]*Registration
	builtinFamilies             map[string]string
	waitingNeeds                map[string][]ConfigNeed
	reloadConformances          map[string]ReloadConformanceFixture
	standaloneDataPlaneFeatures []DataPlaneFeature
	setupResults                map[string]SetupResult
	rpcHandlers                 map[string]func(json.RawMessage) (any, error)
	eventBusInstance            ze.EventBus
	ntpSyncProvider             NTPSyncProvider
	runtimeSessionReady         *sessionReadyLookup
	runtimeReplayFence          *replayFenceLookup
	runtimeRegistryNames        *registryNamesLookup
	runtimeDeclared             *filterDeclaredLookup
	runtimeInsertions           *filterInsertionsLookup
	runtimeLoaded               *loadedPluginsLookup
	// sealed is the seal state the snapshot was taken under, so a test that
	// seals and restores leaves the registry open to the next test.
	sealed bool
}

// Snapshot returns a copy of the current registry state. Only for use in tests.
// Use with Restore to safely reset and restore after test-specific registrations.
func Snapshot() RegistrySnapshot {
	mu.RLock()
	defer mu.RUnlock()

	ps := make(map[string]*Registration, len(plugins))
	maps.Copy(ps, plugins)
	bf := make(map[string]string, len(builtinFamilies))
	maps.Copy(bf, builtinFamilies)
	dpf := cloneStandaloneDataPlaneFeatures(standaloneDataPlaneFeatures)
	sr := make(map[string]SetupResult, len(setupResults))
	maps.Copy(sr, setupResults)
	rh := make(map[string]func(json.RawMessage) (any, error), len(rpcHandlers))
	maps.Copy(rh, rpcHandlers)
	filterDeclarations.mu.RLock()
	declared := filterDeclarations.declared
	insertions := filterDeclarations.insertions
	loaded := filterDeclarations.loaded
	filterDeclarations.mu.RUnlock()
	return RegistrySnapshot{
		plugins: ps, builtinFamilies: bf, waitingNeeds: cloneWaitingNeeds(waitingNeeds), reloadConformances: cloneReloadConformances(reloadConformances), standaloneDataPlaneFeatures: dpf, setupResults: sr, rpcHandlers: rh,
		eventBusInstance: eventBusInstance, ntpSyncProvider: ntpSyncProvider,
		runtimeSessionReady: runtimeSessionReady, runtimeReplayFence: runtimeReplayFence,
		runtimeRegistryNames: runtimeRegistryNames,
		runtimeDeclared:      declared, runtimeInsertions: insertions, runtimeLoaded: loaded,
		sealed: sealed,
	}
}

// Restore replaces the registry with a previously saved snapshot. Only for use in tests.
func Restore(snap RegistrySnapshot) {
	mu.Lock()
	defer mu.Unlock()
	plugins = snap.plugins
	builtinFamilies = make(map[string]string, len(snap.builtinFamilies))
	maps.Copy(builtinFamilies, snap.builtinFamilies)
	waitingNeeds = cloneWaitingNeeds(snap.waitingNeeds)
	reloadConformances = cloneReloadConformances(snap.reloadConformances)
	standaloneDataPlaneFeatures = cloneStandaloneDataPlaneFeatures(snap.standaloneDataPlaneFeatures)
	setupResults = snap.setupResults
	rpcHandlers = snap.rpcHandlers
	eventBusInstance = snap.eventBusInstance
	ntpSyncProvider = snap.ntpSyncProvider
	runtimeSessionReady = snap.runtimeSessionReady
	runtimeReplayFence = snap.runtimeReplayFence
	runtimeRegistryNames = snap.runtimeRegistryNames
	filterDeclarations.mu.Lock()
	filterDeclarations.declared = snap.runtimeDeclared
	filterDeclarations.insertions = snap.runtimeInsertions
	filterDeclarations.loaded = snap.runtimeLoaded
	filterDeclarations.mu.Unlock()
	sealed = snap.sealed
	// Rebuild filterTypes from the restored plugins slice.
	filterTypes = make(map[string]string)
	for name, reg := range plugins {
		for _, ft := range reg.FilterTypes {
			filterTypes[ft] = name
		}
	}
	rebuildFamilyIndexLocked()
}

// ResolveDependencies expands a list of plugin names by iteratively adding
// dependencies declared in the registry. Returns the expanded list with no
// duplicates. Returns ErrCircularDependency on cycles, and a
// *MissingDependencyError (errors.Is ErrMissingDependency) naming the plugin, the
// dependency and the build tags that carry it when a registered plugin declares
// a hard dependency on an unregistered name.
//
// A name in external is kept and never expanded, WHETHER OR NOT this binary
// carries a registration for it. An `external` config block names another
// PROGRAM, so its dependencies come from that program's own declaration over
// the protocol; answering them from a same-named compiled-in registration
// starts plugins the program never asked for. That is the rule
// docs/architecture/plugin/plugin-system.md already states for the declaration
// a plugin row shows, and it holds for dependencies too. A name absent from the
// registry is external by the same reasoning, so it is skipped as before.
//
// external MAY be nil where no config block can reach the caller: the
// auto-load paths exclude a configured plugin before they resolve
// (hasConfiguredPlugin), so a name that arrives there is always the registry's.
//
// needHolds answers, for the config being resolved, whether a declared
// ConfigNeed holds. An optional dependency that some ConfigNeed of its owner
// names is pulled only when one of those needs holds; an optional dependency
// no need names is pulled whenever it is registered, as before. needHolds
// MUST NOT be nil: a caller that has no config cannot know whether a need
// holds, so a nil needHolds is refused with ErrConfigNeedsUnanswered rather
// than resolved as though no need held. Callers MUST pass the predicate built
// from the config they resolve for (config.ConfigNeedHolds).
func ResolveDependencies(requested []string, external map[string]bool, needHolds NeedHolds) ([]string, error) {
	mu.RLock()
	defer mu.RUnlock()

	result, err := dependencyClosureLocked(requested, external, needHolds)
	if err != nil {
		return nil, err
	}
	// Cycle detection: walk dependency chains looking for back-edges.
	if err := detectCycles(result, external); err != nil {
		return nil, err
	}
	return result, nil
}

// DependencyClosure answers the set ResolveDependencies expands requested to,
// with the same refusals, but judges no order: a cycle among the names, which
// a start refuses, is no answer to which plugins the names require. A reload
// asks it which running plugins the survivors still require, where a cycle
// among retained plugins is the recovery planner's to judge
// (planRecoverySchedule, plugin/server).
func DependencyClosure(requested []string, external map[string]bool, needHolds NeedHolds) ([]string, error) {
	mu.RLock()
	defer mu.RUnlock()
	return dependencyClosureLocked(requested, external, needHolds)
}

// dependencyClosureLocked is the expansion of ResolveDependencies and
// DependencyClosure. The caller MUST hold mu for reading.
func dependencyClosureLocked(requested []string, external map[string]bool, needHolds NeedHolds) ([]string, error) {
	if needHolds == nil {
		return nil, ErrConfigNeedsUnanswered
	}

	// Build ordered result + seen set for dedup.
	seen := make(map[string]bool, len(requested))
	result := make([]string, 0, len(requested))
	for _, name := range requested {
		if !seen[name] {
			seen[name] = true
			result = append(result, name)
		}
	}

	// Iterative expansion: loop until no new deps are added.
	// Track resolution path per-plugin for cycle detection.
	for i := 0; i < len(result); i++ {
		name := result[i]
		if external[name] {
			// A named program: its dependencies come from its own declaration.
			continue
		}
		reg, ok := plugins[name]
		if !ok {
			// External plugin — skip (deps come from protocol layer).
			continue
		}
		for _, dep := range reg.Dependencies {
			if seen[dep] {
				continue
			}
			if _, depOK := plugins[dep]; !depOK {
				return nil, newMissingDependencyError(name, dep)
			}
			seen[dep] = true
			result = append(result, dep)
		}
		// Optional deps: include if registered and pulled for this config.
		// An unregistered one is skipped with no error here: a config that
		// needs it is refused before resolution (config.LoadConfig and
		// config.VerifyPluginConfigMapTransition), naming the build tag.
		for _, dep := range reg.OptionalDependencies {
			if seen[dep] {
				continue
			}
			if _, depOK := plugins[dep]; !depOK {
				continue
			}
			if !optionalProviderPulled(reg, dep, needHolds) {
				continue
			}
			seen[dep] = true
			result = append(result, dep)
		}
	}
	return result, nil
}

// detectCycles checks for circular dependencies using DFS with coloring.
// white=unvisited, gray=in-progress, black=done.
func detectCycles(names []string, external map[string]bool) error {
	const (
		white = 0
		gray  = 1
		black = 2
	)

	nameSet := make(map[string]bool, len(names))
	for _, n := range names {
		nameSet[n] = true
	}

	color := make(map[string]int, len(names))
	var visit func(string) error
	visit = func(name string) error {
		color[name] = gray
		reg, ok := plugins[name]
		if ok && !external[name] {
			// All ordering edges participate, but only when both endpoints
			// were selected. StartAfter never expands the selected set.
			for _, edges := range [3][]string{reg.Dependencies, reg.OptionalDependencies, reg.StartAfter} {
				for _, dep := range edges {
					if !nameSet[dep] {
						continue
					}
					switch color[dep] {
					case gray:
						return fmt.Errorf("%w: %s → %s", ErrCircularDependency, name, dep)
					case white:
						if err := visit(dep); err != nil {
							return err
						}
					}
				}
			}
		}
		color[name] = black
		return nil
	}

	for _, name := range names {
		if color[name] == white {
			if err := visit(name); err != nil {
				return err
			}
		}
	}
	return nil
}

// TopologicalTiers groups plugin names into dependency tiers using Kahn's algorithm.
// Tier 0 contains plugins with no dependencies (or not in registry). Tier N contains
// plugins whose dependencies are all in tiers < N. Plugins within each tier are sorted
// alphabetically for deterministic startup ordering.
//
// Returns ErrCircularDependency if the dependency graph contains a cycle.
// Only considers dependencies within the requested name set; external names
// are ignored for ordering purposes, both those absent from the registry and
// those in external, which an `external` config block named. A named program's
// edges are its own declaration's, never a same-named registration's.
func TopologicalTiers(names []string, external map[string]bool) ([][]string, error) {
	mu.RLock()
	defer mu.RUnlock()

	nameSet := make(map[string]bool, len(names))
	for _, n := range names {
		nameSet[n] = true
	}

	// deps maps each plugin to its dependencies within the name set.
	deps := make(map[string][]string, len(names))
	for _, name := range names {
		deps[name] = nil
	}

	for _, name := range names {
		if external[name] {
			continue // A named program: its edges are not this binary's registration
		}
		reg, ok := plugins[name]
		if !ok {
			continue // External plugin — no known deps, stays at in-degree 0
		}
		// Dependencies and order-only edges constrain startup only when
		// their target is also selected. No edge here activates a plugin.
		for _, edges := range [3][]string{reg.Dependencies, reg.OptionalDependencies, reg.StartAfter} {
			for _, dep := range edges {
				if nameSet[dep] {
					deps[name] = append(deps[name], dep)
				}
			}
		}
	}
	return TopologicalGraphTiers(deps)
}

// TopologicalGraphTiers orders a selected graph whose keys and edge targets
// already use the same identity. The server uses process labels here after
// resolving each registration edge to every selected implementation instance.
// An edge to a node outside the map is inert; this function never adds nodes.
// The graph is not mutated. Cycles return ErrCircularDependency.
func TopologicalGraphTiers(deps map[string][]string) ([][]string, error) {
	inDegree := make(map[string]int, len(deps))
	for name, edges := range deps {
		inDegree[name] = 0
		for _, dep := range edges {
			if _, selected := deps[dep]; selected {
				inDegree[name]++
			}
		}
	}

	// Kahn's algorithm: iteratively peel off nodes with in-degree 0.
	var tiers [][]string
	remaining := len(deps)

	for remaining > 0 {
		// Collect all nodes with in-degree 0 for this tier.
		var tier []string
		for name := range deps {
			if inDegree[name] == 0 {
				tier = append(tier, name)
			}
		}

		if len(tier) == 0 {
			// All remaining nodes have in-degree > 0 → cycle.
			return nil, fmt.Errorf("%w: no progress in tier computation", ErrCircularDependency)
		}

		// Sort tier for deterministic ordering.
		slices.Sort(tier)
		tiers = append(tiers, tier)

		// Remove tier nodes: set in-degree to -1 (processed), decrement dependents.
		for _, done := range tier {
			inDegree[done] = -1 // Mark as processed
			remaining--
		}

		// Decrement in-degree for nodes that depended on completed tier.
		for name := range deps {
			if inDegree[name] <= 0 {
				continue // Already processed or will be
			}
			for _, dep := range deps[name] {
				for _, done := range tier {
					if dep == done {
						inDegree[name]--
					}
				}
			}
		}
	}

	return tiers, nil
}

// FencesLiveForwards reads the current server's authenticated process
// declaration when its lookup is installed. Outside a running server, compiled
// metadata and its existing alias resolver retain their static answer. Neither
// route grants peer permission; readiness signaling is also required.
func FencesLiveForwards(name string) bool {
	mu.RLock()
	runtime := runtimeReplayFence
	mu.RUnlock()
	if runtime != nil {
		return runtime.query(name)
	}
	return processDeclares(name, func(reg *Registration) bool {
		return reg.FencesLiveForwards && reg.SignalsSessionReady
	})
}

// RelaysOnRSFastPath reports whether the plugin running under the process
// name declares Registration.RelaysOnRSFastPath, resolving an alias
// (`bus { endpoint relay { internal bgp-rs; } }`) the way FencesLiveForwards
// does. A name that resolves to no declaring registration answers false: the
// fast path then relays on behalf of no binding to that process.
func RelaysOnRSFastPath(name string) bool {
	return processDeclares(name, func(reg *Registration) bool {
		return reg.RelaysOnRSFastPath
	})
}

// processDeclares answers whether the registration the process name runs
// under satisfies declared. name is a PROCESS name, which is a registry key
// only when the operator attached the plugin under its own name; an alias is
// resolved through the plugin server's runtimeRegistryNames seam. A name with
// no registration, and an alias with no seam installed, answer false.
func processDeclares(name string, declared func(*Registration) bool) bool {
	mu.RLock()
	resolve := runtimeRegistryNames
	mu.RUnlock()

	if resolve != nil {
		// Resolved outside mu: the seam reads the process manager, and a nested
		// read lock deadlocks behind a waiting writer. A non-nil slice (including
		// an empty slice for a foreign external process) means the runtime
		// manager owns this process name and is authoritative, so a foreign
		// external endpoint named after a compiled-in plugin never inherits
		// compiled registration flags (AC-13, R-4).
		if names := resolve.query(name); names != nil {
			for _, implName := range names {
				mu.RLock()
				impl := plugins[implName]
				mu.RUnlock()
				if impl == nil {
					continue
				}
				if declared(impl) {
					return true
				}
			}
			return false
		}
	}

	mu.RLock()
	reg := plugins[name]
	mu.RUnlock()
	if reg == nil {
		return false
	}
	return declared(reg)
}
