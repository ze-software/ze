// Design: docs/architecture/api/process-protocol.md — plugin process management
//
// Package plugin implements plugin registration types for ze.
//
// This file defines types and registry logic for the 5-stage plugin registration protocol.
// Text protocol parsing has been removed; see RPC-based registration in handler.go.
package plugin

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// PluginStage represents the current stage in the plugin startup protocol.
type PluginStage int

const (
	StageInit         PluginStage = iota // Not started
	StageRegistration                    // Stage 1: Plugin registering capabilities
	StageConfig                          // Stage 2: ze delivering config
	StageCapability                      // Stage 3: Plugin declaring OPEN capabilities
	StageRegistry                        // Stage 4: ze sharing command registry
	StageReady                           // Stage 5: Plugin signaling ready
	StageRunning                         // Normal operation
)

// String returns a human-readable stage name.
func (s PluginStage) String() string {
	switch s {
	case StageInit:
		return "Init"
	case StageRegistration:
		return "Registration"
	case StageConfig:
		return "Config"
	case StageCapability:
		return "Capability"
	case StageRegistry:
		return "Registry"
	case StageReady:
		return "Ready"
	case StageRunning:
		return "Running"
	default:
		panic("BUG: unknown plugin startup stage")
	}
}

// PluginRegistration holds Stage 1 registration data from a plugin.
type PluginRegistration struct {
	Name               string                   // Plugin name (set after Stage 4)
	RFCs               []uint16                 // RFC numbers for human-readable feature tracking
	Encodings          []string                 // Supported encodings (text, b64, hex)
	Families           []string                 // Address families (e.g., "ipv4/unicast", "all")
	DecodeFamilies     []string                 // Families this plugin decodes (claimed via "declare family X decode")
	Commands           []string                 // Command names to register
	CommandCompletable map[string]bool          // Command name -> process handles arg completion (from CommandDecl)
	CommandTimeout     map[string]time.Duration // Command name -> declared bound (from CommandDecl.Timeout); absent means none declared, so DefaultCommandTimeout applies
	CommandAfterEvents map[string]bool          // Command name -> runs after the plugin's queued events (from CommandDecl.AfterQueuedEvents)
	Receive            []string                 // Message types to receive (update, open, negotiated, etc.)
	SchemaDeclarations []SchemaDeclaration      // Schema extensions for capability config
	WantsConfigRoots   []string                 // Config roots to receive (e.g., ["bgp", "environment"] via "declare wants config <root>"), plus ConfigReads
	// ConfigReads are the roots the plugin's registry Registration reads but
	// does not own (registry.Registration.ConfigReads). Stage 1 joins them to
	// WantsConfigRoots (joinConfigReads), and a reload delivers every root of a
	// plugin that holds one whole (reloadConfigSections), because such a
	// plugin verifies across roots and needs both sides of the relation.
	// WantsConfigRoots minus ConfigReads is the roots the plugin owns: the
	// transaction delivers a read root to the reader (verify, and the section
	// apply of a reader that owns no operation) and never counts it as the
	// reader's for operation coverage (buildTxInputs,
	// transaction.Participant.WantsConfig).
	ConfigReads           []string
	ConfigOperations      []rpc.ConfigOperationDecl
	ConfigCompletion      bool // Retains undo until acknowledged whole-reload completion.
	SourcePolicyOwner     bool // Retains state whose source eligibility can change.
	SourcePolicy          bool // Implements the acknowledged source-policy lifecycle.
	OriginIntake          bool // Implements the joined scoped-origin mutation callback.
	CurrentSelection      bool // Answers current desired selection independently of ordinary callbacks.
	CurrentExportOffer    bool // Answers current export-offer requests on an independent worker.
	OriginAdmissionLookup bool // Answers read-only original accepted redistribution records.
	EventSettlement       bool // Acknowledges asynchronous work after event application.
	VerifyBudget          int  // Estimated verify time in seconds (0 = trivial)
	ApplyBudget           int  // Estimated apply time in seconds (0 = trivial)
	StartedHandler        bool // Post-ready initialization must complete before the next tier.
	ExitConfirmsCleanup   bool // Exit zero confirms only this declared engine's cleanup.
	// DrainBudget is the longest the plugin's stop drain handler may take,
	// declared at Stage 1 and checked there against rpc.DrainCeilingSeconds.
	// Zero means the plugin takes no part in the stop drain, so the server
	// starts no drain caller for it.
	DrainBudget       time.Duration
	WantsValidateOpen bool // Plugin wants to validate OPEN message pairs (validate-open callback)
	Done              bool // True when "registration done" received
	// The ordering edges the plugin declared at Stage 1, as
	// registry.Registration names them. They order a forked process the way
	// the registry orders an internal one (the reverse dependency tier of
	// state delivery, bgp/server sortByReverseDependencyTier): an external
	// program borrows no edge from a same-named registration, so its own
	// declaration is the only source of its edges.
	Dependencies         []string
	OptionalDependencies []string
	StartAfter           []string

	// Claims are exclusive runtime roles this plugin takes over from another
	// plugin's default behavior, declared in Stage 1. The engine unions them
	// across the startup set and delivers the union on the Stage-2 configure
	// callback. See registry.Registration.Claims.
	Claims []string

	// ParticipantNodes declares the YANG schema nodes whose configured entries
	// are participants of this plugin's kind on the message bus.
	ParticipantNodes []rpc.ParticipantNodeDecl

	// Sends declares the bus messages this participant may send, with their
	// tags and default destinations.
	Sends []rpc.MessageSendDecl

	// Receives declares the bus messages this participant is willing to
	// receive, with default senders and registered tag filters.
	Receives []rpc.MessageReceiveDecl

	// Dissemination is the validated Stage 1 peer-role declaration. Actual
	// peer attachments remain the only source of receive/send permission.
	Dissemination []rpc.DisseminationDecl

	// SignalsSessionReady is the Stage-1 half of the session-ready
	// declaration, and the only route an external plugin has to it. See
	// registry.Registration.SignalsSessionReady, which is the compile-time
	// half, and rpc.DeclareRegistrationInput.SignalsSessionReady for what the
	// plugin is claiming.
	SignalsSessionReady bool

	// FencesLiveForwards is the authenticated Stage-1 replay-fence opt-in.
	// It counts only with SignalsSessionReady and grants no peer permission.
	FencesLiveForwards bool

	// RoutingDistanceKey names the rib/distance leaf declared at Stage 1 for
	// ascending administrative-distance apply ordering.
	RoutingDistanceKey string

	// DeferRoutingActivate reports that this plugin defers active routing
	// engagement until the engine delivers rpc.MethodRoutingActivate.
	DeferRoutingActivate bool

	// FailurePolicy is what this plugin asked ze to do when it fails, declared
	// in Stage 1. FailureUnspecified means the plugin declared nothing, and
	// pluginFailurePolicy (server/failure_policy.go) is the one place that turns
	// that silence into an outcome. See rpc.FailurePolicy for what each value
	// asks for.
	FailurePolicy rpc.FailurePolicy

	// Route filter declarations (filter chain protocol)
	Filters []FilterRegistration // Named filters this plugin offers

	// FilterInsertions are the members the plugin declared at Stage 1 for
	// config load to insert (rpc.DeclareRegistrationInput.FilterInsertions),
	// judged before they were stored. For a third-party plugin this is the
	// only record of them: no compiled registration carries them
	// (registry.RuntimeFilterInsertions).
	FilterInsertions []rpc.FilterInsertion

	// Doctor check declarations (runtime health checks)
	DoctorChecks []DoctorCheckRegistration // Doctor checks this plugin provides

	// ResolverCaches names the resolver caches (rpc.ResolverCachePeeringDB,
	// ResolverCacheIRR, ResolverCacheCymru) the plugin holds clients for,
	// declared in Stage 1. clear <cache> cache asks each plugin that declared
	// the cache through rpc.MethodResolverCacheClear.
	ResolverCaches []string
}

// FilterRegistration holds a named filter declaration from stage 1.
//
// The embedded registry.DeclaredFilter carries the name or name pattern,
// direction and declared reads and sets; Raw is derived from the reads (the
// rpc.FilterFieldRaw read), never declared beside them.
type FilterRegistration struct {
	registry.DeclaredFilter
	Raw       bool              // The filter reads the raw UPDATE body (FilterUpdateInput.Raw)
	OnError   rpc.OnErrorPolicy // reject (fail-closed) or accept (fail-open)
	Overrides []string          // Default filters this filter replaces
	// Readvertise is set when the filter runs on the stale readvertise rail
	// (rpc.FilterDecl.Readvertise).
	Readvertise bool
	// JudgesFinal is set when the filter runs again over a body the export chain
	// rewrote (rpc.FilterDecl.JudgesFinal).
	JudgesFinal bool
	// PeersWait is set when a peer importing through the filter starts only
	// once the plugin says it may (rpc.FilterDecl.PeersWait).
	PeersWait bool
}

// DoctorCheckRegistration holds a doctor check declaration from Stage 1.
type DoctorCheckRegistration struct {
	Name         string               // Check name (kebab-case)
	Phase        rpc.DoctorCheckPhase // When to run: pre-config, missing-config, parsed-config, post-config, runtime
	Order        int                  // Ordering within phase (0-9999)
	Dependencies []string             // Other check names that must run first
	Platforms    []string             // Platform filter (empty = "any")
	Codes        []string             // Diagnostic codes (must have "doctor-" prefix)
}

// PluginSchemaDecl holds one YANG module a plugin declared at Stage 1: one
// entry of the declaration's schemas list.
type PluginSchemaDecl struct {
	Module    string   // YANG module name
	Namespace string   // YANG namespace URI
	Handlers  []string // Handler paths (e.g., "bgp", "bgp/peer")
	Yang      string   // Full YANG module text
	Priority  int      // Config ordering (lower = processed first, default 1000)
}

// SchemaDeclaration represents a plugin's config schema extension.
// Used to add capability sub-blocks to the config schema at runtime.
type SchemaDeclaration struct {
	Path   string            // Location in schema (e.g., "capability.graceful-restart")
	Name   string            // Capability name (e.g., "graceful-restart")
	Fields map[string]string // field name -> type (e.g., "restart-time" -> "uint16")
}

// PluginCapability represents a capability declaration from Stage 3.
// Per-peer capabilities use Peers to scope to specific peers.
type PluginCapability struct {
	NetworkInstance string          // Optional network instance name ("" or "default" = default)
	Code            uint8           // Capability type code
	Encoding        rpc.CapEncoding // Payload encoding (hex / b64 / text)
	Payload         string          // Encoded capability value
	Peers           []string        // Optional peer addresses (empty = global/all peers)
}

// PluginCapabilities holds Stage 3 capability declarations.
type PluginCapabilities struct {
	PluginName   string             // Plugin name
	Capabilities []PluginCapability // Declared capabilities
	Done         bool               // True when "open done" received
}

// PluginCapabilitiesFromRPC converts a wire DeclareCapabilitiesInput into
// engine PluginCapabilities, normalizing each declaration's NetworkInstance.
func PluginCapabilitiesFromRPC(pluginName string, input *rpc.DeclareCapabilitiesInput) *PluginCapabilities {
	caps := &PluginCapabilities{
		PluginName: pluginName,
		Done:       true,
	}
	if input == nil {
		return caps
	}
	caps.Capabilities = make([]PluginCapability, 0, len(input.Capabilities))
	for _, decl := range input.Capabilities {
		caps.Capabilities = append(caps.Capabilities, PluginCapability{
			NetworkInstance: normalizeCapabilityInstance(decl.NetworkInstance),
			Code:            decl.Code,
			Encoding:        decl.Encoding,
			Payload:         decl.Payload,
			Peers:           slices.Clone(decl.Peers),
		})
	}
	return caps
}

// PluginRegistry tracks all registered plugins and detects conflicts.
type PluginRegistry struct {
	mu           sync.RWMutex
	plugins      map[string]*PluginRegistration
	commands     map[string]string // command -> plugin name
	capabilities map[uint8]string  // capability code -> plugin name
	families     map[string]string // family -> plugin name (for decode claims)
}

// NewPluginRegistry creates a new plugin registry.
func NewPluginRegistry() *PluginRegistry {
	return &PluginRegistry{
		plugins:      make(map[string]*PluginRegistration),
		commands:     make(map[string]string),
		capabilities: make(map[uint8]string),
		families:     make(map[string]string),
	}
}

// Register adds a plugin registration, checking for conflicts.
func (r *PluginRegistry) Register(reg *PluginRegistration) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	// Check command conflicts
	for _, cmd := range reg.Commands {
		cmdKey := strings.ToLower(cmd)
		if existing, ok := r.commands[cmdKey]; ok {
			return fmt.Errorf("command conflict: %q already registered by %s", cmd, existing)
		}
	}

	// Check family decode conflicts
	for _, fam := range reg.DecodeFamilies {
		familyKey := strings.ToLower(fam)
		if existing, ok := r.families[familyKey]; ok {
			return fmt.Errorf("family conflict: %s already registered by %s", fam, existing)
		}
	}

	// Register commands
	for _, cmd := range reg.Commands {
		cmdKey := strings.ToLower(cmd)
		r.commands[cmdKey] = reg.Name
	}

	// Register family decode claims
	for _, fam := range reg.DecodeFamilies {
		familyKey := strings.ToLower(fam)
		r.families[familyKey] = reg.Name
	}

	r.plugins[reg.Name] = reg
	return nil
}

// Unregister removes all registry rows owned by a plugin. It is intentionally
// owner-scoped so startup rollback cannot remove another plugin's commands,
// decode families, or capability claims.
func (r *PluginRegistry) Unregister(pluginName string) {
	r.mu.Lock()
	defer r.mu.Unlock()

	delete(r.plugins, pluginName)
	for key, owner := range r.commands {
		if owner == pluginName {
			delete(r.commands, key)
		}
	}
	for key, owner := range r.families {
		if owner == pluginName {
			delete(r.families, key)
		}
	}
	for code, owner := range r.capabilities {
		if owner == pluginName {
			delete(r.capabilities, code)
		}
	}
}

// LookupRegistration returns the accepted Stage 1 registration for pluginName,
// or nil if that plugin has not registered. Safe for concurrent use.
func (r *PluginRegistry) LookupRegistration(pluginName string) *PluginRegistration {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.plugins[pluginName]
}

// LookupFamily finds which plugin registered to decode a family.
// Returns empty string if no plugin registered for the family.
// Family string is normalized to lowercase for lookup.
func (r *PluginRegistry) LookupFamily(family string) string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.families[strings.ToLower(family)]
}

// GetDecodeFamilies returns all families that have decode plugins registered.
// Used by Session to auto-add Multiprotocol capabilities in OPEN.
// Returns a sorted copy of the family strings (lowercase normalized).
// Sorted for deterministic OPEN message ordering.
func (r *PluginRegistry) GetDecodeFamilies() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	families := make([]string, 0, len(r.families))
	for fam := range r.families {
		families = append(families, fam)
	}
	slices.Sort(families)
	return families
}

// DecodeFamiliesForPlugins returns the decode families of the NAMED plugins
// only, sorted, lowercase.
//
// GetDecodeFamilies answers for the whole process, which is the right answer for
// startup validation and the wrong one for a peer. A peer whose config names no
// family block took every loaded plugin's families into its OPEN, so an ordinary
// peer was offered link-state and the rest, and the implicit ipv4/unicast
// default never fired because the set was not empty. What a peer should offer is
// what ITS attached processes decode.
//
// An empty name list returns nil, which is what lets the implicit default fire
// for a peer with no family block and no attached process.
func (r *PluginRegistry) DecodeFamiliesForPlugins(names []string) []string {
	if len(names) == 0 {
		return nil
	}

	wanted := make(map[string]bool, len(names))
	for _, name := range names {
		wanted[strings.ToLower(name)] = true
	}

	r.mu.RLock()
	defer r.mu.RUnlock()

	var families []string
	for fam, plugin := range r.families {
		if wanted[strings.ToLower(plugin)] {
			families = append(families, fam)
		}
	}
	slices.Sort(families)

	return families
}

// registerCapabilities adds capability declarations, checking for conflicts.
func (r *PluginRegistry) registerCapabilities(caps *PluginCapabilities) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	// Check capability conflicts
	for _, cap := range caps.Capabilities {
		if existing, ok := r.capabilities[cap.Code]; ok {
			return fmt.Errorf("capability conflict: code %d already registered by %s", cap.Code, existing)
		}
	}

	// Register capabilities
	for _, cap := range caps.Capabilities {
		r.capabilities[cap.Code] = caps.PluginName
	}

	return nil
}

// PluginCommandInfo holds info about a registered command for sharing.
type PluginCommandInfo struct {
	Command  string
	Encoding string
}

// BuildCommandInfo builds the command info map for registry sharing.
func (r *PluginRegistry) BuildCommandInfo() map[string][]PluginCommandInfo {
	r.mu.RLock()
	defer r.mu.RUnlock()

	result := make(map[string][]PluginCommandInfo)

	for name, reg := range r.plugins {
		cmds := make([]PluginCommandInfo, 0, len(reg.Commands))
		// Use first encoding as default
		encoding := EncodingText
		if len(reg.Encodings) > 0 {
			encoding = reg.Encodings[0]
		}

		for _, cmd := range reg.Commands {
			cmds = append(cmds, PluginCommandInfo{
				Command:  cmd,
				Encoding: encoding,
			})
		}
		result[name] = cmds
	}

	return result
}

// LookupCommand finds which plugin registered a command.
// Returns empty string if not found.
func (r *PluginRegistry) LookupCommand(cmd string) string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.commands[strings.ToLower(cmd)]
}

// InjectedCapability represents a decoded capability ready for OPEN injection.
type InjectedCapability struct {
	NetworkInstance string // Normalized network instance ("" = default)
	Code            uint8
	Value           []byte
	Plugin          string
	PeerAddr        string // Empty = global (applies to all peers)
}

// capPeerKey identifies one peer selector within a single network instance.
type capPeerKey struct {
	instance string
	selector string
}

// normalizeCapabilityInstance converts a wire or config network-instance name
// through networkinstance.ScopeFromWire into the canonical map key: "" for the
// default instance (whether omitted or written "default") and the VRF label for
// named instances.
func normalizeCapabilityInstance(instance string) string {
	var wire *string
	if instance != "" {
		wire = &instance
	}
	scope, err := networkinstance.ScopeFromWire(wire)
	if err != nil {
		panic("BUG: networkinstance.ScopeFromWire failed for checked instance: " + err.Error())
	}
	if scope.IsDefault() {
		return ""
	}
	return scope.Name()
}

// formatCapabilityScope describes a peer selector and optional network instance
// for conflict diagnostics. Default-instance messages omit the instance suffix
// to preserve existing wording.
func formatCapabilityScope(instance, selector string) string {
	if instance == "" {
		return selector
	}
	if selector == "" {
		return "network-instance " + instance
	}
	return selector + " in network-instance " + instance
}

// capabilityOwners tracks the shared payload value and owning endpoints for one
// capability code within a single scope (global or one selector in one instance).
type capabilityOwners struct {
	value  []byte
	owners []string
}

func (o *capabilityOwners) addOwner(owner string) {
	if slices.Contains(o.owners, owner) {
		return
	}
	o.owners = append(o.owners, owner)
}

// removeOwner drops owner from the record and reports whether zero owners
// remain.
func (o *capabilityOwners) removeOwner(owner string) bool {
	idx := slices.Index(o.owners, owner)
	if idx < 0 {
		return len(o.owners) == 0
	}
	o.owners = slices.Delete(o.owners, idx, idx+1)
	return len(o.owners) == 0
}

func (o *capabilityOwners) firstOwner() string {
	if len(o.owners) == 0 {
		return ""
	}
	return o.owners[0]
}

// CapabilityInjector collects and manages plugin capabilities for OPEN messages.
// Supports both global capabilities and per-selector capabilities, scoped per
// network instance (normalized "" = default). Identical (code, value)
// declarations from multiple endpoints within one instance share ownership and
// deduplicate on the wire; differing values for the same code within one scope
// are refused.
type CapabilityInjector struct {
	mu           sync.RWMutex
	globalCaps   map[string][]InjectedCapability            // instance -> global capabilities
	peerCaps     map[capPeerKey][]InjectedCapability        // {instance, selector} -> capabilities
	globalByCode map[string]map[uint8]*capabilityOwners     // instance -> code -> shared value and owners
	peerByCode   map[capPeerKey]map[uint8]*capabilityOwners // {instance, selector} -> code -> shared value and owners
}

// NewCapabilityInjector creates a new capability injector.
func NewCapabilityInjector() *CapabilityInjector {
	return &CapabilityInjector{
		globalCaps:   make(map[string][]InjectedCapability),
		globalByCode: make(map[string]map[uint8]*capabilityOwners),
		peerCaps:     make(map[capPeerKey][]InjectedCapability),
		peerByCode:   make(map[capPeerKey]map[uint8]*capabilityOwners),
	}
}

// AddPluginCapabilities adds capabilities from a plugin, checking for conflicts.
// Capabilities with Peers list are stored per-peer; others are stored globally
// in the capability's normalized network instance.
// The batch is atomic: decode and conflict validation happen before any map or
// slice is mutated.
func (ci *CapabilityInjector) AddPluginCapabilities(caps *PluginCapabilities) error {
	ci.mu.Lock()
	defer ci.mu.Unlock()

	pending, err := ci.planLocked(caps)
	if err != nil {
		return err
	}
	ci.storeLocked(pending)
	return nil
}

// AddGlobalCapabilityInInstance adds one global capability for pluginName in
// the given network instance ("" or "default" = default). Safe for concurrent use.
func (ci *CapabilityInjector) AddGlobalCapabilityInInstance(instance, pluginName string, cap PluginCapability) error {
	cap.NetworkInstance = normalizeCapabilityInstance(instance)
	cap.Peers = nil
	return ci.AddPluginCapabilities(&PluginCapabilities{
		PluginName:   pluginName,
		Capabilities: []PluginCapability{cap},
		Done:         true,
	})
}

// AddPeerCapabilityInInstance adds one per-peer capability for pluginName and
// selector in the given network instance ("" or "default" = default). Safe for
// concurrent use.
func (ci *CapabilityInjector) AddPeerCapabilityInInstance(instance, pluginName, selector string, cap PluginCapability) error {
	cap.NetworkInstance = normalizeCapabilityInstance(instance)
	cap.Peers = []string{selector}
	return ci.AddPluginCapabilities(&PluginCapabilities{
		PluginName:   pluginName,
		Capabilities: []PluginCapability{cap},
		Done:         true,
	})
}

// ReplacePluginCapabilities replaces every named owner's whole multi-VRF
// declaration as one publication. A nil declaration removes that owner's
// capabilities; owners absent from declarations retain theirs across all
// network instances. Map keys identify owners, including process records whose
// previous declaration was empty.
//
// Safe for concurrent use. OPEN readers see either complete generation. Any
// decode or ownership conflict leaves the live store untouched. Callers MUST
// supply the whole transaction candidate, not individual staged answers.
func (ci *CapabilityInjector) ReplacePluginCapabilities(declarations map[string]*PluginCapabilities) error {
	ci.mu.Lock()
	defer ci.mu.Unlock()

	candidate, err := ci.replacementLocked(nil, declarations)
	if err != nil {
		return err
	}
	ci.globalCaps = candidate.globalCaps
	ci.peerCaps = candidate.peerCaps
	ci.globalByCode = candidate.globalByCode
	ci.peerByCode = candidate.peerByCode
	return nil
}

// ReplaceRPCPluginCapabilities converts each plugin's wire
// DeclareCapabilitiesInput (reading decl.NetworkInstance) and atomically swaps
// the named owners' full multi-VRF capability declarations via
// ReplacePluginCapabilities. Safe for concurrent use.
func (ci *CapabilityInjector) ReplaceRPCPluginCapabilities(declarations map[string]*rpc.DeclareCapabilitiesInput) error {
	converted := make(map[string]*PluginCapabilities, len(declarations))
	for name, input := range declarations {
		if input == nil {
			converted[name] = nil
			continue
		}
		converted[name] = PluginCapabilitiesFromRPC(name, input)
	}
	return ci.ReplacePluginCapabilities(converted)
}

// CheckReplacePluginCapabilities validates the whole transaction candidate
// without publishing it. Callers MUST include every staged replacement, after
// every verifier has answered, so an owner transferring a code can remove it.
// Safe for concurrent use.
func (ci *CapabilityInjector) CheckReplacePluginCapabilities(declarations map[string]*PluginCapabilities) error {
	ci.mu.RLock()
	defer ci.mu.RUnlock()

	_, err := ci.replacementLocked(nil, declarations)
	return err
}

// ReplacePluginCapabilitiesInInstance replaces every named owner's declarations
// within one network instance without dropping that owner's surviving
// capabilities (including OPEN-policy entries) in other network instances.
// Safe for concurrent use.
func (ci *CapabilityInjector) ReplacePluginCapabilitiesInInstance(instance string, declarations map[string]*PluginCapabilities) error {
	inst := normalizeCapabilityInstance(instance)
	ci.mu.Lock()
	defer ci.mu.Unlock()

	candidate, err := ci.replacementLocked(&inst, declarations)
	if err != nil {
		return err
	}
	ci.globalCaps = candidate.globalCaps
	ci.peerCaps = candidate.peerCaps
	ci.globalByCode = candidate.globalByCode
	ci.peerByCode = candidate.peerByCode
	return nil
}

// CheckReplacePluginCapabilitiesInInstance validates a single-instance
// replacement candidate without publishing it. Safe for concurrent use.
func (ci *CapabilityInjector) CheckReplacePluginCapabilitiesInInstance(instance string, declarations map[string]*PluginCapabilities) error {
	inst := normalizeCapabilityInstance(instance)
	ci.mu.RLock()
	defer ci.mu.RUnlock()

	_, err := ci.replacementLocked(&inst, declarations)
	return err
}

// replacementLocked retains unchanged owners (and when onlyInstance is non-nil,
// entries in other instances of replaced owners), then checks the named owners'
// complete candidate with the same decoder and conflict rules as startup.
// The caller MUST hold ci.mu; the returned store is private until publication.
func (ci *CapabilityInjector) replacementLocked(onlyInstance *string, declarations map[string]*PluginCapabilities) (*CapabilityInjector, error) {
	candidate := NewCapabilityInjector()
	for inst, caps := range ci.globalCaps {
		for i := range caps {
			if _, replaced := declarations[caps[i].Plugin]; replaced {
				if onlyInstance == nil {
					continue
				}
				if inst == *onlyInstance {
					continue
				}
			}
			candidate.storeLocked(caps[i : i+1])
		}
	}
	for key, caps := range ci.peerCaps {
		for i := range caps {
			if _, replaced := declarations[caps[i].Plugin]; replaced {
				if onlyInstance == nil {
					continue
				}
				if key.instance == *onlyInstance {
					continue
				}
			}
			candidate.storeLocked(caps[i : i+1])
		}
	}
	names := make([]string, 0, len(declarations))
	for name := range declarations {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		caps := declarations[name]
		if caps == nil {
			continue
		}
		plannedCaps := caps.Capabilities
		if onlyInstance != nil {
			scoped := make([]PluginCapability, len(caps.Capabilities))
			for i, cap := range caps.Capabilities {
				cap.NetworkInstance = *onlyInstance
				scoped[i] = cap
			}
			plannedCaps = scoped
		}
		declaration := PluginCapabilities{PluginName: name, Capabilities: plannedCaps}
		pending, err := candidate.planLocked(&declaration)
		if err != nil {
			return nil, fmt.Errorf("plugin %s: %w", name, err)
		}
		candidate.storeLocked(pending)
	}
	return candidate, nil
}

const (
	// capCodeMultiprotocol is RFC 4760 Multiprotocol Extensions (code 1).
	// Multiple endpoints may declare disjoint (AFI, SAFI) families toward the
	// same peer; each distinct 4-octet value is kept and identical values
	// deduplicate (Q-E9).
	capCodeMultiprotocol uint8 = 1
	// capCodeASN4 is RFC 6793 Four-octet AS Number (code 65). Ze writes it from
	// the session's local AS, so a plugin declaration of it is refused.
	capCodeASN4 uint8 = 65
	// capCodeAddPath is RFC 7911 ADD-PATH (code 69). Multiple endpoints may
	// declare disjoint (AFI, SAFI) families toward the same peer and merge into
	// one canonical sorted capability; conflicting send/receive modes for the
	// same family are refused (Q-E9).
	capCodeAddPath uint8 = 69
)

type addPathTuple struct {
	afi  uint16
	safi uint8
	mode uint8
}

func parseAddPathTuples(value []byte) ([]addPathTuple, error) {
	if len(value) == 0 {
		return nil, opererr.New(
			"invalid ADD-PATH capability (code 69) length 0",
			"RFC 7911 Section 4 requires one or more 4-octet (AFI, SAFI, Send/Receive) tuples",
			"provide a valid hex ADD-PATH payload whose byte length is a non-zero multiple of 4")
	}
	if len(value)%4 != 0 {
		var tb textbuf.Buffer
		return nil, opererr.New(
			tb.Str("invalid ADD-PATH capability (code 69) length ").Int(int64(len(value))).String(),
			"RFC 7911 Section 4 requires one or more 4-octet (AFI, SAFI, Send/Receive) tuples",
			"provide a valid hex ADD-PATH payload whose byte length is a non-zero multiple of 4")
	}
	n := len(value) / 4
	tuples := make([]addPathTuple, 0, n)
	seen := make(map[uint32]uint8, n)
	for i := range n {
		off := i * 4
		afi := binary.BigEndian.Uint16(value[off:])
		safi := value[off+2]
		mode := value[off+3]
		key := uint32(afi)<<8 | uint32(safi)
		if prev, ok := seen[key]; ok {
			if prev != mode {
				var tb textbuf.Buffer
				return nil, opererr.New(
					tb.Str("conflicting ADD-PATH modes for AFI ").Int(int64(afi)).Str(" SAFI ").Uint8(safi).
						Str(" (").Str(formatAddPathMode(prev)).Str(" vs ").Str(formatAddPathMode(mode)).
						Str(") in one declaration").String(),
					"one endpoint cannot declare two different ADD-PATH modes for the same family",
					"declare one ADD-PATH mode per family")
			}
			continue
		}
		seen[key] = mode
		tuples = append(tuples, addPathTuple{afi: afi, safi: safi, mode: mode})
	}
	sortAddPathTuples(tuples)
	return tuples, nil
}

func sortAddPathTuples(tuples []addPathTuple) {
	slices.SortFunc(tuples, func(a, b addPathTuple) int {
		if a.afi != b.afi {
			if a.afi < b.afi {
				return -1
			}
			return 1
		}
		if a.safi < b.safi {
			return -1
		}
		if a.safi > b.safi {
			return 1
		}
		return 0
	})
}

func encodeAddPathTuples(tuples []addPathTuple) []byte {
	sortAddPathTuples(tuples)
	out := make([]byte, len(tuples)*4)
	for i, t := range tuples {
		off := i * 4
		binary.BigEndian.PutUint16(out[off:], t.afi)
		out[off+2] = t.safi
		out[off+3] = t.mode
	}
	return out
}

func formatAddPathMode(mode uint8) string {
	switch mode {
	case 1:
		return "receive"
	case 2:
		return "send"
	case 3:
		return "both"
	default:
		var tb textbuf.Buffer
		return tb.Str("mode(").Uint8(mode).Byte(')').String()
	}
}

func checkAddPathConflict(scope, existingOwner string, existingVal []byte, candidateOwner string, candidateVal []byte) error {
	existingTuples, err := parseAddPathTuples(existingVal)
	if err != nil {
		return err
	}
	candidateTuples, err := parseAddPathTuples(candidateVal)
	if err != nil {
		return err
	}
	byFam := make(map[uint32]uint8, len(existingTuples))
	for _, t := range existingTuples {
		byFam[uint32(t.afi)<<8|uint32(t.safi)] = t.mode
	}
	for _, t := range candidateTuples {
		key := uint32(t.afi)<<8 | uint32(t.safi)
		prev, ok := byFam[key]
		if !ok {
			continue
		}
		if prev == t.mode {
			continue
		}
		return capabilityAddPathConflictError(scope, t.afi, t.safi, existingOwner, prev, existingVal, candidateOwner, t.mode, candidateVal)
	}
	return nil
}

func capabilityAddPathConflictError(
	scope string,
	afi uint16,
	safi uint8,
	existingOwner string,
	existingMode uint8,
	existingVal []byte,
	candidateOwner string,
	candidateMode uint8,
	candidateVal []byte,
) error {
	var problem textbuf.Buffer
	problem.Str("capability conflict: code 69 (ADD-PATH) for AFI ").Int(int64(afi)).
		Str(" SAFI ").Uint8(safi)
	if scope != "" {
		problem.Str(" on peer ").Str(scope)
	}
	problem.Str(" already registered by ").Str(existingOwner).
		Str(" (").Str(formatAddPathMode(existingMode)).Str(", value ").Str(formatCapabilityValue(existingVal)).
		Str("), conflicts with ").Str(candidateOwner).
		Str(" (").Str(formatAddPathMode(candidateMode)).Str(", value ").Str(formatCapabilityValue(candidateVal)).Byte(')')

	var why textbuf.Buffer
	why.Str("endpoints declared conflicting ADD-PATH modes for the same address family")
	if scope != "" {
		why.Str(" on destination ").Str(scope)
	}

	var fix textbuf.Buffer
	if existingOwner == candidateOwner {
		fix.Str("declare one capability value for code 69 AFI ").Int(int64(afi)).Str(" SAFI ").Uint8(safi).
			Str(" on endpoint ").Str(candidateOwner)
	} else {
		fix.Str("align the capability declaration across endpoints ").
			Str(existingOwner).Str(" and ").Str(candidateOwner).
			Str(", or narrow their bus send > to lists so they do not target the same destination")
	}
	return opererr.New(problem.String(), why.String(), fix.String())
}

// declaredASN4Error refuses a plugin that declares capability code 65, whatever
// value it carries. Ze puts one in its OPEN from the session's local AS, and
// leaves it out when the peer has asn4 disabled. A second one can claim another
// AS, or AS 0.
// RFC 7607 Section 2: "A router MUST NOT initiate a connection claiming to be AS 0."
func declaredASN4Error(pluginName string) error {
	return opererr.New(
		"plugin "+strconv.Quote(pluginName)+" declares capability code 65 (four-octet AS number), which ze writes itself",
		"ze fills this capability from the session's local AS, and a second one in the same OPEN could claim another AS, or AS 0",
		"remove code 65 from the capabilities the plugin declares; `session asn local` sets the AS ze announces",
	)
}

// planLocked decodes caps and checks every code against the store.
//   - Code 1 (Multiprotocol): distinct (AFI, SAFI) values coexist and identical
//     values deduplicate (Q-E9).
//   - Code 65 (Four-octet AS Number): refused, because ze writes it.
//   - Code 69 (ADD-PATH): disjoint (AFI, SAFI) families merge across endpoints
//     (and across global/per-peer scopes); conflicting modes for the same family
//     are refused (Q-E9).
//   - All other codes: identical (code, value) pairs share ownership with no
//     conflict; differing values for the same code within one scope are refused.
//
// The caller MUST hold ci.mu, or own the private unpublished store.
func (ci *CapabilityInjector) planLocked(caps *PluginCapabilities) ([]InjectedCapability, error) {
	addedGlobals := make(map[string]map[uint8][]byte)
	addedTargets := make(map[capPeerKey]map[uint8][]byte)
	addedGlobalMP := make(map[string]map[string]struct{})
	addedTargetMP := make(map[capPeerKey]map[string]struct{})
	addedGlobalAP := make(map[string][][]byte)
	addedTargetAP := make(map[capPeerKey][][]byte)
	pending := make([]InjectedCapability, 0, len(caps.Capabilities))

	for _, cap := range caps.Capabilities {
		// RFC 7607 Section 2
		if cap.Code == capCodeASN4 {
			return nil, declaredASN4Error(caps.PluginName)
		}
		value, err := decodeCapabilityPayload(cap)
		if err != nil {
			return nil, err
		}
		inst := normalizeCapabilityInstance(cap.NetworkInstance)

		if cap.Code == capCodeMultiprotocol {
			if len(cap.Peers) == 0 {
				if ci.hasExactGlobal(inst, caps.PluginName, cap.Code, value) {
					continue
				}
				if addedGlobalMP[inst] == nil {
					addedGlobalMP[inst] = make(map[string]struct{})
				}
				key := string(value)
				if _, dup := addedGlobalMP[inst][key]; dup {
					continue
				}
				addedGlobalMP[inst][key] = struct{}{}
				pending = append(pending, InjectedCapability{
					NetworkInstance: inst,
					Code:            cap.Code,
					Value:           value,
					Plugin:          caps.PluginName,
				})
				continue
			}
			for _, target := range cap.Peers {
				pk := capPeerKey{instance: inst, selector: target}
				if ci.hasExactPeer(pk, caps.PluginName, cap.Code, value) {
					continue
				}
				if addedTargetMP[pk] == nil {
					addedTargetMP[pk] = make(map[string]struct{})
				}
				key := string(value)
				if _, dup := addedTargetMP[pk][key]; dup {
					continue
				}
				addedTargetMP[pk][key] = struct{}{}
				pending = append(pending, InjectedCapability{
					NetworkInstance: inst,
					Code:            cap.Code,
					Value:           value,
					Plugin:          caps.PluginName,
					PeerAddr:        target,
				})
			}
			continue
		}

		if cap.Code == capCodeAddPath {
			tuples, err := parseAddPathTuples(value)
			if err != nil {
				return nil, err
			}
			value = encodeAddPathTuples(tuples)
			if len(cap.Peers) == 0 {
				globalScope := formatCapabilityScope(inst, "")
				for _, existing := range ci.globalCaps[inst] {
					if existing.Code != capCodeAddPath {
						continue
					}
					if err := checkAddPathConflict(globalScope, existing.Plugin, existing.Value, caps.PluginName, value); err != nil {
						return nil, err
					}
				}
				for pk, peerList := range ci.peerCaps {
					if pk.instance != inst {
						continue
					}
					scope := formatCapabilityScope(inst, pk.selector)
					for _, existing := range peerList {
						if existing.Code != capCodeAddPath {
							continue
						}
						if err := checkAddPathConflict(scope, existing.Plugin, existing.Value, caps.PluginName, value); err != nil {
							return nil, err
						}
					}
				}
				for _, prev := range addedGlobalAP[inst] {
					if err := checkAddPathConflict(globalScope, caps.PluginName, prev, caps.PluginName, value); err != nil {
						return nil, err
					}
				}
				for pk, prevList := range addedTargetAP {
					if pk.instance != inst {
						continue
					}
					scope := formatCapabilityScope(inst, pk.selector)
					for _, prev := range prevList {
						if err := checkAddPathConflict(scope, caps.PluginName, prev, caps.PluginName, value); err != nil {
							return nil, err
						}
					}
				}
				addedGlobalAP[inst] = append(addedGlobalAP[inst], value)
				if !ci.hasExactGlobal(inst, caps.PluginName, cap.Code, value) {
					pending = append(pending, InjectedCapability{
						NetworkInstance: inst,
						Code:            cap.Code,
						Value:           value,
						Plugin:          caps.PluginName,
					})
				}
				continue
			}
			for _, target := range cap.Peers {
				pk := capPeerKey{instance: inst, selector: target}
				scope := formatCapabilityScope(inst, target)
				for _, existing := range ci.globalCaps[inst] {
					if existing.Code != capCodeAddPath {
						continue
					}
					if err := checkAddPathConflict(scope, existing.Plugin, existing.Value, caps.PluginName, value); err != nil {
						return nil, err
					}
				}
				for _, existing := range ci.peerCaps[pk] {
					if existing.Code != capCodeAddPath {
						continue
					}
					if err := checkAddPathConflict(scope, existing.Plugin, existing.Value, caps.PluginName, value); err != nil {
						return nil, err
					}
				}
				for _, prev := range addedGlobalAP[inst] {
					if err := checkAddPathConflict(scope, caps.PluginName, prev, caps.PluginName, value); err != nil {
						return nil, err
					}
				}
				for _, prev := range addedTargetAP[pk] {
					if err := checkAddPathConflict(scope, caps.PluginName, prev, caps.PluginName, value); err != nil {
						return nil, err
					}
				}
				addedTargetAP[pk] = append(addedTargetAP[pk], value)
				if !ci.hasExactPeer(pk, caps.PluginName, cap.Code, value) {
					pending = append(pending, InjectedCapability{
						NetworkInstance: inst,
						Code:            cap.Code,
						Value:           value,
						Plugin:          caps.PluginName,
						PeerAddr:        target,
					})
				}
			}
			continue
		}

		if len(cap.Peers) == 0 {
			globalScope := formatCapabilityScope(inst, "")
			if instCodes := ci.globalByCode[inst]; instCodes != nil {
				if existing, ok := instCodes[cap.Code]; ok {
					if !bytes.Equal(existing.value, value) {
						return nil, capabilityConflictError(
							cap.Code, globalScope, existing.firstOwner(), existing.value, caps.PluginName, value,
						)
					}
					if slices.Contains(existing.owners, caps.PluginName) {
						continue
					}
				}
			}
			if addedGlobals[inst] == nil {
				addedGlobals[inst] = make(map[uint8][]byte)
			}
			if prev, ok := addedGlobals[inst][cap.Code]; ok {
				if !bytes.Equal(prev, value) {
					return nil, capabilityConflictError(
						cap.Code, globalScope, caps.PluginName, prev, caps.PluginName, value,
					)
				}
				continue
			}
			addedGlobals[inst][cap.Code] = value
			pending = append(pending, InjectedCapability{
				NetworkInstance: inst,
				Code:            cap.Code,
				Value:           value,
				Plugin:          caps.PluginName,
			})
			continue
		}

		for _, target := range cap.Peers {
			pk := capPeerKey{instance: inst, selector: target}
			scope := formatCapabilityScope(inst, target)
			if targetCodes := ci.peerByCode[pk]; targetCodes != nil {
				if existing, ok := targetCodes[cap.Code]; ok {
					if !bytes.Equal(existing.value, value) {
						return nil, capabilityConflictError(
							cap.Code, scope, existing.firstOwner(), existing.value, caps.PluginName, value,
						)
					}
					if slices.Contains(existing.owners, caps.PluginName) {
						continue
					}
				}
			}
			if addedTargets[pk] == nil {
				addedTargets[pk] = make(map[uint8][]byte)
			}
			if prev, ok := addedTargets[pk][cap.Code]; ok {
				if !bytes.Equal(prev, value) {
					return nil, capabilityConflictError(
						cap.Code, scope, caps.PluginName, prev, caps.PluginName, value,
					)
				}
				continue
			}
			addedTargets[pk][cap.Code] = value
			pending = append(pending, InjectedCapability{
				NetworkInstance: inst,
				Code:            cap.Code,
				Value:           value,
				Plugin:          caps.PluginName,
				PeerAddr:        target,
			})
		}
	}

	return pending, nil
}

func (ci *CapabilityInjector) hasExactGlobal(instance, pluginName string, code uint8, value []byte) bool {
	for _, existing := range ci.globalCaps[instance] {
		if existing.Plugin == pluginName && existing.Code == code && bytes.Equal(existing.Value, value) {
			return true
		}
	}
	return false
}

func (ci *CapabilityInjector) hasExactPeer(key capPeerKey, pluginName string, code uint8, value []byte) bool {
	for _, existing := range ci.peerCaps[key] {
		if existing.Plugin == pluginName && existing.Code == code && bytes.Equal(existing.Value, value) {
			return true
		}
	}
	return false
}

// formatCapabilityValue renders a capability payload for conflict diagnostics:
// lowercase hex when non-empty, or "empty" when zero-length.
func formatCapabilityValue(value []byte) string {
	if len(value) == 0 {
		return "empty"
	}
	return textbuf.StringHex(value)
}

// capabilityConflictError builds an operator error when two declarations state
// differing payload values for one capability code in the same scope.
func capabilityConflictError(code uint8, scope, existingOwner string, existingValue []byte, candidateOwner string, candidateValue []byte) error {
	existingHex := formatCapabilityValue(existingValue)
	candidateHex := formatCapabilityValue(candidateValue)

	var problem textbuf.Buffer
	problem.Reset().Str("capability conflict: code ").Uint8(code)
	if scope != "" {
		problem.Str(" for peer ").Str(scope)
	}
	problem.Str(" already registered by ").Str(existingOwner).
		Str(" (value ").Str(existingHex).Str("), conflicts with ").
		Str(candidateOwner).Str(" (value ").Str(candidateHex).Byte(')')

	var why textbuf.Buffer
	why.Reset().Str("endpoints declared differing values for capability code ").Uint8(code)
	if scope != "" {
		why.Str(" on destination ").Str(scope)
	}

	var fix textbuf.Buffer
	fix.Reset()
	if existingOwner == candidateOwner {
		fix.Str("declare one value for capability code ").Uint8(code).
			Str(" on endpoint ").Str(candidateOwner)
	} else {
		fix.Str("align the capability declaration across endpoints ").
			Str(existingOwner).Str(" and ").Str(candidateOwner).
			Str(", or narrow their bus send > to lists so they do not target the same destination")
	}

	return opererr.New(problem.String(), why.String(), fix.String())
}

// storeLocked adds entries planLocked accepted. The caller holds ci.mu.
func (ci *CapabilityInjector) storeLocked(pending []InjectedCapability) {
	for _, cap := range pending {
		inst := normalizeCapabilityInstance(cap.NetworkInstance)
		cap.NetworkInstance = inst
		if cap.PeerAddr == "" {
			ci.globalCaps[inst] = append(ci.globalCaps[inst], cap)
			if cap.Code == capCodeMultiprotocol {
				continue
			}
			if cap.Code == capCodeAddPath {
				continue
			}
			if ci.globalByCode[inst] == nil {
				ci.globalByCode[inst] = make(map[uint8]*capabilityOwners)
			}
			if rec, ok := ci.globalByCode[inst][cap.Code]; ok {
				rec.addOwner(cap.Plugin)
			} else {
				ci.globalByCode[inst][cap.Code] = &capabilityOwners{
					value:  cap.Value,
					owners: []string{cap.Plugin},
				}
			}
			continue
		}
		pk := capPeerKey{instance: inst, selector: cap.PeerAddr}
		ci.peerCaps[pk] = append(ci.peerCaps[pk], cap)
		if cap.Code == capCodeMultiprotocol {
			continue
		}
		if cap.Code == capCodeAddPath {
			continue
		}
		if ci.peerByCode[pk] == nil {
			ci.peerByCode[pk] = make(map[uint8]*capabilityOwners)
		}
		if rec, ok := ci.peerByCode[pk][cap.Code]; ok {
			rec.addOwner(cap.Plugin)
		} else {
			ci.peerByCode[pk][cap.Code] = &capabilityOwners{
				value:  cap.Value,
				owners: []string{cap.Plugin},
			}
		}
	}
}

// RemovePluginCapabilities removes all injected capabilities owned by a plugin
// across all network instances.
func (ci *CapabilityInjector) RemovePluginCapabilities(pluginName string) {
	ci.mu.Lock()
	defer ci.mu.Unlock()
	ci.removeLocked(pluginName, nil)
}

// RemovePluginCapabilitiesInInstance removes injected capabilities owned by
// pluginName only within the given network instance ("" or "default" = default),
// leaving entries in other instances untouched.
func (ci *CapabilityInjector) RemovePluginCapabilitiesInInstance(pluginName, instance string) {
	inst := normalizeCapabilityInstance(instance)
	ci.mu.Lock()
	defer ci.mu.Unlock()
	ci.removeLocked(pluginName, &inst)
}

// removeLocked drops every entry pluginName owns (all instances when
// onlyInstance is nil, or just *onlyInstance), deleting a code record only when
// zero owners remain. The caller holds ci.mu.
func (ci *CapabilityInjector) removeLocked(pluginName string, onlyInstance *string) {
	for inst, caps := range ci.globalCaps {
		if onlyInstance != nil && inst != *onlyInstance {
			continue
		}
		kept := caps[:0]
		for _, cap := range caps {
			if cap.Plugin == pluginName {
				if instCodes := ci.globalByCode[inst]; instCodes != nil {
					if rec := instCodes[cap.Code]; rec != nil {
						if rec.removeOwner(pluginName) {
							delete(instCodes, cap.Code)
						}
					}
				}
				continue
			}
			kept = append(kept, cap)
		}
		clear(caps[len(kept):])
		if len(kept) == 0 {
			delete(ci.globalCaps, inst)
			delete(ci.globalByCode, inst)
			continue
		}
		ci.globalCaps[inst] = kept
	}

	for pk, caps := range ci.peerCaps {
		if onlyInstance != nil && pk.instance != *onlyInstance {
			continue
		}
		kept := caps[:0]
		for _, cap := range caps {
			if cap.Plugin == pluginName {
				if targetCodes := ci.peerByCode[pk]; targetCodes != nil {
					if rec := targetCodes[cap.Code]; rec != nil {
						if rec.removeOwner(pluginName) {
							delete(targetCodes, cap.Code)
						}
					}
				}
				continue
			}
			kept = append(kept, cap)
		}
		clear(caps[len(kept):])
		if len(kept) == 0 {
			delete(ci.peerCaps, pk)
			delete(ci.peerByCode, pk)
			continue
		}
		ci.peerCaps[pk] = kept
	}
}

// AllCapabilities returns all stored capabilities (global + all per-peer) across
// all network instances. Used to compute max restart-time across all peers for
// the GR marker.
func (ci *CapabilityInjector) AllCapabilities() []InjectedCapability {
	ci.mu.RLock()
	defer ci.mu.RUnlock()

	total := 0
	for _, caps := range ci.globalCaps {
		total += len(caps)
	}
	for _, caps := range ci.peerCaps {
		total += len(caps)
	}
	result := make([]InjectedCapability, 0, total)
	for _, caps := range ci.globalCaps {
		result = append(result, caps...)
	}
	for _, caps := range ci.peerCaps {
		result = append(result, caps...)
	}
	return result
}

// AllCapabilitiesInInstance returns all stored capabilities (global + per-peer)
// for the given network instance ("" or "default" = default).
func (ci *CapabilityInjector) AllCapabilitiesInInstance(instance string) []InjectedCapability {
	inst := normalizeCapabilityInstance(instance)
	ci.mu.RLock()
	defer ci.mu.RUnlock()

	globals := ci.globalCaps[inst]
	total := len(globals)
	for pk, caps := range ci.peerCaps {
		if pk.instance == inst {
			total += len(caps)
		}
	}
	result := make([]InjectedCapability, 0, total)
	result = append(result, globals...)
	for pk, caps := range ci.peerCaps {
		if pk.instance == inst {
			result = append(result, caps...)
		}
	}
	return result
}

// GlobalCapabilitiesInInstance returns a copy of global capabilities stored for
// the given network instance ("" or "default" = default).
func (ci *CapabilityInjector) GlobalCapabilitiesInInstance(instance string) []InjectedCapability {
	inst := normalizeCapabilityInstance(instance)
	ci.mu.RLock()
	defer ci.mu.RUnlock()
	return slices.Clone(ci.globalCaps[inst])
}

// CapabilitiesForPeerInInstance returns capabilities resolved for one peer
// selector within the given network instance ("" or "default" = default).
func (ci *CapabilityInjector) CapabilitiesForPeerInInstance(instance, selector string) []InjectedCapability {
	return ci.GetCapabilitiesForSelectorsInInstance(instance, selector)
}

// GetCapabilitiesForSelectors returns capabilities for one peer in the default
// network instance that several selectors can name, resolving them in the order
// given.
//
// A peer is reachable under more than one selector: the name the operator wrote,
// its remote address, and the dynamic group whose template created it. For each
// capability CODE the first selector that declares it wins, and a global
// declaration answers only for a code no selector claimed.
//
// It takes the whole list rather than being called once per selector, because
// every answer carries the global set: a caller probing selectors in turn and
// stopping at the first non-empty result stops at the globals and never reaches
// the address or the group. One plugin declaring one global capability was
// enough to cost every peer its per-peer declarations
// (internal/plugins/exabgp/main_sdk.go declares code 2 with no Peers).
func (ci *CapabilityInjector) GetCapabilitiesForSelectors(selectors ...string) []InjectedCapability {
	return ci.GetCapabilitiesForSelectorsInInstance("", selectors...)
}

// GetCapabilitiesForSelectorsInInstance returns capabilities for one peer in
// the given network instance ("" or "default" = default), resolving selectors in
// order before falling back to instance-scoped globals.
func (ci *CapabilityInjector) GetCapabilitiesForSelectorsInInstance(instance string, selectors ...string) []InjectedCapability {
	inst := normalizeCapabilityInstance(instance)
	ci.mu.RLock()
	defer ci.mu.RUnlock()

	globals := ci.globalCaps[inst]
	result := make([]InjectedCapability, 0, len(globals)+len(selectors))
	seenCodes := make(map[uint8]bool)
	seenMP := make(map[string]struct{})
	var mergedAddPath []addPathTuple
	seenAddPathFam := make(map[uint32]bool)
	var addPathPlugin, addPathPeer string

	collect := func(cap InjectedCapability) {
		switch cap.Code {
		case capCodeMultiprotocol:
			key := string(cap.Value)
			if _, dup := seenMP[key]; dup {
				return
			}
			seenMP[key] = struct{}{}
			result = append(result, cap)
		case capCodeAddPath:
			tuples, err := parseAddPathTuples(cap.Value)
			if err != nil {
				return
			}
			if addPathPlugin == "" {
				addPathPlugin = cap.Plugin
				addPathPeer = cap.PeerAddr
			}
			for _, t := range tuples {
				key := uint32(t.afi)<<8 | uint32(t.safi)
				if seenAddPathFam[key] {
					continue
				}
				seenAddPathFam[key] = true
				mergedAddPath = append(mergedAddPath, t)
			}
		default:
			if seenCodes[cap.Code] {
				return
			}
			result = append(result, cap)
			seenCodes[cap.Code] = true
		}
	}

	// Per-peer capabilities first, in selector order: they take precedence over
	// globals for non-mergeable codes, and merge per family for Code 1 and Code 69.
	for _, selector := range selectors {
		if selector == "" {
			continue
		}
		pk := capPeerKey{instance: inst, selector: selector}
		for _, cap := range ci.peerCaps[pk] {
			collect(cap)
		}
	}

	// Add global capabilities for this instance that were not overridden,
	// merging Code 1 and Code 69.
	for _, cap := range globals {
		collect(cap)
	}

	if len(mergedAddPath) > 0 {
		result = append(result, InjectedCapability{
			NetworkInstance: inst,
			Code:            capCodeAddPath,
			Value:           encodeAddPathTuples(mergedAddPath),
			Plugin:          addPathPlugin,
			PeerAddr:        addPathPeer,
		})
	}

	return result
}

// PluginsWithPerPeerOpenPolicyInInstance returns the sorted, deduplicated names
// of plugins present in validators that hold a per-peer capability (PeerAddr !=
// "") for any of selectors within the given network instance.
func (ci *CapabilityInjector) PluginsWithPerPeerOpenPolicyInInstance(instance string, validators map[string]bool, selectors ...string) []string {
	if len(validators) == 0 {
		return nil
	}
	var names []string
	for _, injected := range ci.GetCapabilitiesForSelectorsInInstance(instance, selectors...) {
		if injected.PeerAddr == "" {
			continue
		}
		if !validators[injected.Plugin] {
			continue
		}
		if slices.Contains(names, injected.Plugin) {
			continue
		}
		names = append(names, injected.Plugin)
	}
	slices.Sort(names)
	return names
}

// decodeCapabilityPayload decodes a plugin capability payload.
// Flag-only capabilities (e.g., link-local-nexthop code 77) have no encoding
// and no payload — they return nil, nil.
func decodeCapabilityPayload(cap PluginCapability) ([]byte, error) {
	if cap.Encoding == rpc.CapEncodingUnspecified && cap.Payload == "" {
		return nil, nil
	}

	switch cap.Encoding {
	case rpc.CapEncodingBase64:
		return base64.StdEncoding.DecodeString(cap.Payload)
	case rpc.CapEncodingHex:
		return hex.DecodeString(cap.Payload)
	case rpc.CapEncodingText:
		return []byte(cap.Payload), nil
	case rpc.CapEncodingUnspecified:
		return nil, fmt.Errorf("capability encoding unspecified with payload %q", cap.Payload)
	default:
		// Plugin capability encodings are open to direct API callers.
		return nil, fmt.Errorf("unknown encoding: %s", cap.Encoding)
	}
}
