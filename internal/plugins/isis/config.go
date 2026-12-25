// Design: docs/architecture/isis/isis-4-component-config.md -- IS-IS config resolution
// Related: yang/ze-isis-conf.yang -- the schema this resolves from
//
// Config flows file -> YANG schema -> validated tree -> the SDK delivers the
// `isis` subtree as a root-wrapped JSON ConfigSection ({"isis": {...}}). Every
// leaf is rendered as a JSON string by Tree.ToMap (so "10", not 10), keyed lists
// (the `interface` list nested under the `interfaces` container, and key-chains)
// render as a key->entry map, and a single-element leaf-list (net) renders as a
// bare scalar while a multi-element one renders as a []any. The interface list is
// wrapped in an `interfaces` container, mirroring the OSPF config shape
// (ze-ospf-conf.yang). This file parses that shape into typed Go structs, applies
// the YANG defaults, and validates the required fields (at least one NET; a
// derivable System ID).

package isis

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sort"
	"strconv"

	"github.com/ze-software/ze/internal/core/configtext"
	"github.com/ze-software/ze/internal/core/configvalue"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/plugins/isis/adjacency"
	"github.com/ze-software/ze/internal/plugins/isis/lsdb"
	"github.com/ze-software/ze/internal/plugins/isis/transport"
	"github.com/ze-software/ze/internal/plugins/isis/types"
)

// Level is the configured routing level of the IS or a circuit.
type Level uint8

// Routing level values (ISO/IEC 10589). LevelL1L2 is the default.
const (
	LevelL1 Level = iota
	LevelL2
	LevelL1L2
)

// String renders the level as the YANG enum token.
func (l Level) String() string {
	// enumeration: gated by TestLevelVocabularyMatchesModel
	switch l {
	case LevelL1:
		return "l1"
	case LevelL2:
		return "l2"
	case LevelL1L2:
		return "l1-l2"
	default:
		panic("BUG: invalid configured IS-IS level")
	}
}

// HasL1 reports whether the level includes Level-1.
func (l Level) HasL1() bool { return l == LevelL1 || l == LevelL1L2 }

// HasL2 reports whether the level includes Level-2.
func (l Level) HasL2() bool { return l == LevelL2 || l == LevelL1L2 }

// TransportLevel maps the configured level to the transport's enable level.
// A dual-level circuit (l1-l2) enables both; the transport selects per-level
// multicast groups on send.
func (l Level) TransportLevel() transport.Level {
	switch l {
	case LevelL1:
		return transport.Level1
	case LevelL2:
		return transport.Level2
	case LevelL1L2:
		// l1-l2: open at Level1; the engine reaches the L2 group with
		// SendPDUBothLevels (transport.SendPDUBothLevels).
		return transport.Level1
	default:
		panic("BUG: invalid configured IS-IS level")
	}
}

// CircuitType is the per-interface circuit medium.
type CircuitType uint8

// Circuit type values.
const (
	CircuitBroadcast CircuitType = iota
	CircuitPointToPoint
)

// YANG enum tokens for CircuitType: the strings used in ze-isis-conf.yang,
// rendered by String() and matched by the config resolver.
const (
	circuitTypeBroadcast = "broadcast"
	circuitTypeP2P       = "point-to-point"
)

// String renders the circuit type as the YANG enum token.
func (c CircuitType) String() string {
	if c == CircuitPointToPoint {
		return circuitTypeP2P
	}
	return circuitTypeBroadcast
}

// YANG defaults (mirrored from ze-isis-conf.yang; the single source of the
// numbers is the YANG, these constants keep the Go resolver self-contained and
// are asserted equal to the schema defaults by TestISISConfigDefaults).
const (
	DefaultLevel              = LevelL1L2
	DefaultLSPLifetime        = 1200
	DefaultLSPRefreshInterval = 900
	DefaultDrainOnShutdownSec = 0
	DefaultMetric             = 10
	DefaultHelloInterval      = 10
	DefaultHoldMultiplier     = 3
	DefaultPriority           = 64
	DefaultCircuitType        = CircuitBroadcast
	DefaultMetricStyle        = lsdb.MetricStyleWide
)

// MaxNarrowMetric is the narrow-metric bound: the default metric of TLV 2 and
// TLV 128 is a 6-bit value (RFC 1195 section 5.3.4, ISO/IEC 10589 clause 9.3).
const MaxNarrowMetric = 63

// MaxWideMetric is the wide-metric bound (RFC 5305 section 3.0: the metric is a
// 24-bit unsigned value 0..16777215; the per-interface circuit metric leaf is
// bounded 1..MaxWideMetric).
const MaxWideMetric = 16777215

// LevelInterfaceConfig holds the per-level metric/hello/hold/priority overrides
// for a circuit. A zero field means "no override; use the circuit-wide value".
type LevelInterfaceConfig struct {
	Metric        uint32
	HelloInterval uint16
	HoldMult      uint8
	Priority      uint8
	AuthKeyChain  string
}

// InterfaceConfig is one resolved per-interface IS-IS circuit configuration.
type InterfaceConfig struct {
	Name          string
	Enabled       bool
	Passive       bool
	CircuitType   CircuitType
	Level         Level
	Metric        uint32
	HelloInterval uint16
	HoldMult      uint8
	Priority      uint8
	Level1        LevelInterfaceConfig
	Level2        LevelInterfaceConfig
	AddressFamily []string // af enum tokens (ipv4-unicast / ipv6-unicast)
}

// KeyConfig is one key in a key chain (parsed and stored; verify/sign is isis-10).
// SendStart/SendEnd and AcceptStart/AcceptEnd are the optional RFC3339 hitless-
// rotation lifetimes from the YANG send-lifetime / accept-lifetime containers
// (empty when unset); isis-10 interprets them as the signing and accept-on-
// receive windows.
type KeyConfig struct {
	KeyID       uint16
	Algorithm   string
	Secret      string //nolint:gosec // G117: config field name, not a literal; masked via ze:sensitive in YANG and never logged
	SendStart   string
	SendEnd     string
	AcceptStart string
	AcceptEnd   string
}

// KeyChainConfig is a named authentication key chain.
type KeyChainConfig struct {
	Name string
	Keys []KeyConfig
}

// Config is the fully-resolved typed IS-IS configuration.
type Config struct {
	NETs               []types.NET
	SystemID           types.SystemID
	systemIDFromConfig bool
	Level              Level
	LSPLifetime        uint16
	LSPRefreshInterval uint16
	Overload           bool
	DrainOnShutdownSec uint32
	MetricStyle        lsdb.MetricStyle
	Hostname           string
	Interfaces         []InterfaceConfig
	KeyChains          []KeyChainConfig
	Level1AuthKeyChain string
	Level2AuthKeyChain string
}

// Present reports whether a meaningful IS-IS config was delivered (at least one
// NET). A config with no NET leaves the engine idle (like LDP with no lsr-id).
func (c Config) Present() bool { return len(c.NETs) > 0 }

// Protocols returns the capabilities of this IP router, not one interface.
// RFC 1195 Section 1.4: "In a pure IP routing domain, all routers must be IP-capable."
// IPv4 is always supported; enabling IPv6 on any enabled interface adds IPv6
// to every Hello and LSP without changing the per-interface prefix policy.
func (c Config) Protocols() adjacency.Protocols {
	protocols := adjacency.ProtocolIPv4
	for _, ic := range c.Interfaces {
		if !ic.Enabled {
			continue
		}
		if advertisesIPv6(ic) {
			protocols |= adjacency.ProtocolIPv6
		}
	}
	return protocols
}

// EnabledCircuits returns the interfaces that should have a circuit opened: those
// enabled and non-passive, with levels constrained by the instance. Passive
// interfaces are advertised but form no adjacency. The caller MUST first call
// validateInterfaceLevels to reject levels disjoint from the instance.
func (c Config) EnabledCircuits() []InterfaceConfig {
	out := make([]InterfaceConfig, 0, len(c.Interfaces))
	for _, ic := range c.Interfaces {
		if ic.Enabled && !ic.Passive {
			ic.Level = interfaceLevel(c.Level, ic.Level)
			out = append(out, ic)
		}
	}
	return out
}

// interfaceLevel constrains the default or explicit dual-level request to the
// instance's levels. validateInterfaceLevels MUST reject disjoint level requests
// before this resolved level is used to open a circuit or render its state.
func interfaceLevel(instance, requested Level) Level {
	if requested == LevelL1L2 {
		return instance
	}
	return requested
}

// Errors surfaced by config resolution.
var (
	// ErrNoNET reports a config with no `net` leaf (AC-3).
	ErrNoNET = errors.New("isis: at least one net is required")
	// ErrSystemIDMismatch reports an explicit system-id that does not match the
	// System ID derivable from the first NET.
	ErrSystemIDMismatch = errors.New("isis: system-id does not match the system id derived from net")
)

// configUint8, configUint16 and configUint32 read a config-tree scalar and
// narrow it, returning false when the value does not fit the target type.
//
// The bound belongs here, next to the narrowing, even though the config file
// parser already rejects anything outside the leaf's declared YANG type range
// (ValidateLeafValue, internal/component/config/schema.go:787-805, reached from
// parser.go:266). Relying on a guard three layers up means this code fails OPEN
// for any future entry point that delivers a tree without that validation, and a
// bare uintN(v) would then store a silently truncated value rather than reject
// it (ai/rules/evidence.md, ai/rules/protocol.md).
//
// The bound is the target type's own maximum, not a per-leaf maximum: every YANG
// leaf here declares the same width as the Go field it feeds, so no config the
// parser accepts can be refused by these helpers.
func configUint8(v any) (uint8, bool) {
	n, ok := configNumber(v)
	if !ok || n > math.MaxUint8 {
		return 0, false
	}
	return uint8(n), true
}

func configUint16(v any) (uint16, bool) {
	n, ok := configNumber(v)
	if !ok || n > math.MaxUint16 {
		return 0, false
	}
	return uint16(n), true
}

func configUint32(v any) (uint32, bool) {
	n, ok := configNumber(v)
	if !ok || n > math.MaxUint32 {
		return 0, false
	}
	return uint32(n), true
}

// configNumber coerces a config-tree scalar to a uint64. Tree.ToMap renders
// every numeric YANG leaf as a JSON string (e.g. "10"); accept a JSON number too
// for robustness.
func configNumber(v any) (uint64, bool) {
	switch n := v.(type) {
	case float64:
		if n < 0 {
			return 0, false
		}
		return uint64(n), true
	case string:
		u, err := strconv.ParseUint(n, 10, 64)
		if err != nil {
			return 0, false
		}
		return u, true
	default:
		return 0, false
	}
}

// configBool coerces a config-tree scalar to a bool. Tree.ToMap renders a
// boolean leaf as the string "true"/"false".
func configBool(v any, def bool) bool {
	switch b := v.(type) {
	case bool:
		return b
	case string:
		switch b {
		case "true":
			return true
		case "false":
			return false
		}
	}
	return def
}

// configString reads a string leaf, returning "" when absent or not a string.
func configString(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}

// listEntry is one entry of a keyed YANG list (key + child map), used for the
// interface and key-chains lists.
type listEntry struct {
	key  string
	data map[string]any
}

// keyedList coerces a YANG list value (rendered by Tree.ToMap as a key->entry
// map) into its entries, ordered by the key. When numericKey is set the keys are
// compared numerically (key-id) rather than lexically.
func keyedList(v any, numericKey bool) []listEntry {
	m, ok := v.(map[string]any)
	if !ok {
		return nil
	}
	entries := make([]listEntry, 0, len(m))
	for key, raw := range m {
		em, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		entries = append(entries, listEntry{key: key, data: em})
	}
	if numericKey {
		sort.Slice(entries, func(i, j int) bool {
			ai, _ := strconv.Atoi(entries[i].key)
			bj, _ := strconv.Atoi(entries[j].key)
			return ai < bj
		})
	} else {
		sort.Slice(entries, func(i, j int) bool { return entries[i].key < entries[j].key })
	}
	return entries
}

// parseLevel maps the YANG enum token to a Level, defaulting to l1-l2.
func parseLevel(v any) Level {
	switch configString(v) {
	case "l1":
		return LevelL1
	case "l2":
		return LevelL2
	default:
		return LevelL1L2
	}
}

// instanceConfigPath formats the operator configuration path of an IS-IS block:
// `isis` for the default instance, and `network instance <name> isis` for a
// named network instance (quoting <name> when the command reader needs it).
func instanceConfigPath(instance string) string {
	if instance == "" {
		return configRoot
	}
	if instance == ni.DefaultName {
		return configRoot
	}
	var tb textbuf.Buffer
	return tb.Str(ni.ConfigRoot).Byte(' ').Str(ni.InstanceListKey).Byte(' ').
		Str(configtext.QuoteCommandWord(instance)).Byte(' ').Str(configRoot).String()
}

// isisBlock is the `isis` block of one named network instance in a config map.
type isisBlock struct {
	instance string
	fields   map[string]any
	// path is the config path of the block, as an operator types it.
	path string
}

// instanceISISBlocks answers the `isis` block of each network instance in root,
// a config in Tree.ToPluginMap form, in the order of the list keys. Both map
// blocks (`isis { ... }`) and bare presence flags (`isis;`, lowered as "true")
// are returned, the latter with a nil fields map.
func instanceISISBlocks(root map[string]any) []isisBlock {
	var blocks []isisBlock
	for _, entry := range configvalue.ListEntries(configvalue.Section(ni.ConfigRoot, root)[ni.InstanceListKey]) {
		raw, held := entry.Fields[configRoot]
		if !held {
			continue
		}
		var fields map[string]any
		switch v := raw.(type) {
		case map[string]any:
			fields = v
		case string:
			if v != "true" {
				continue
			}
		case bool:
			if !v {
				continue
			}
		default:
			continue
		}
		blocks = append(blocks, isisBlock{
			instance: entry.Key,
			fields:   fields,
			path:     instanceConfigPath(entry.Key),
		})
	}
	return blocks
}

// parseMetricStyle maps the `metric-style` YANG enum token to an
// lsdb.MetricStyle. A token the model does not admit is refused, never read as
// the default.
func parseMetricStyle(token string) (lsdb.MetricStyle, error) {
	return parseMetricStyleWithPrefix(token, configRoot)
}

// parseMetricStyleWithPrefix is parseMetricStyle with the operator config path
// prefix (`isis` or `network instance <name> isis`) in the refusal.
func parseMetricStyleWithPrefix(token, prefix string) (lsdb.MetricStyle, error) {
	for _, style := range []lsdb.MetricStyle{lsdb.MetricStyleNarrow, lsdb.MetricStyleTransition, lsdb.MetricStyleWide} {
		if style.String() == token {
			return style, nil
		}
	}
	return lsdb.MetricStyleUnspecified, fmt.Errorf("%s: metric-style %q is not narrow, transition or wide: "+
		"set \"%s metric-style wide\" (or narrow, or transition)", prefix, token, prefix)
}

// parseISISConfigTree parses one unwrapped `isis` tree into a typed Config with
// YANG defaults applied and System ID derived from the first NET when unset.
// prefix is the operator config path (`isis` or `network instance <name> isis`).
func parseISISConfigTree(tree map[string]any, prefix string) (Config, error) {
	cfg := Config{
		Level:              DefaultLevel,
		LSPLifetime:        DefaultLSPLifetime,
		LSPRefreshInterval: DefaultLSPRefreshInterval,
		MetricStyle:        DefaultMetricStyle,
	}
	if tree != nil {
		if err := applyTreeWithPrefix(&cfg, tree, prefix); err != nil {
			return cfg, err
		}
	}
	if !cfg.systemIDFromConfig && len(cfg.NETs) > 0 {
		cfg.SystemID = cfg.NETs[0].SystemID()
	}
	return cfg, nil
}

// parseISISConfig parses the delivered `isis` ConfigSection JSON into a typed
// Config, applying YANG defaults. It does NOT enforce required-field policy
// (ErrNoNET); that is validateConfig's job, so OnConfigure can stage a partial
// config the same way OnConfigVerify rejects it.
func parseISISConfig(sections []configSection) (Config, error) {
	cfg := Config{
		Level:              DefaultLevel,
		LSPLifetime:        DefaultLSPLifetime,
		LSPRefreshInterval: DefaultLSPRefreshInterval,
		MetricStyle:        DefaultMetricStyle,
	}
	for _, s := range sections {
		if s.Root != configRoot || s.Data == "" {
			continue
		}
		var wrapper map[string]any
		if err := json.Unmarshal([]byte(s.Data), &wrapper); err != nil {
			return cfg, fmt.Errorf("isis: invalid config JSON: %w", err)
		}
		tree, _ := wrapper[configRoot].(map[string]any)
		if tree == nil {
			continue
		}
		if err := applyTreeWithPrefix(&cfg, tree, configRoot); err != nil {
			return cfg, err
		}
	}
	// Derive the System ID from the first NET when no explicit system-id leaf was
	// given (AC-9). ISO/IEC 10589 section 6.2: the System ID is the 6 octets
	// before the 1-octet NSEL.
	if !cfg.systemIDFromConfig && len(cfg.NETs) > 0 {
		cfg.SystemID = cfg.NETs[0].SystemID()
	}
	return cfg, nil
}

// applyTree reads the unwrapped top-level `isis` tree into cfg.
func applyTree(cfg *Config, tree map[string]any) error {
	return applyTreeWithPrefix(cfg, tree, configRoot)
}

// applyTreeWithPrefix reads the unwrapped `isis` tree into cfg, naming prefix
// (`isis` or `network instance <name> isis`) in every refusal and fix.
func applyTreeWithPrefix(cfg *Config, tree map[string]any, prefix string) error {
	for _, s := range configvalue.LeafList(tree["net"]) {
		net, err := types.ParseNET(s)
		if err != nil {
			return fmt.Errorf("%s: invalid net %q: %w", prefix, s, err)
		}
		cfg.NETs = append(cfg.NETs, net)
	}
	if s := configString(tree["system-id"]); s != "" {
		sid, err := types.ParseSystemID(s)
		if err != nil {
			return fmt.Errorf("%s: invalid system-id %q: %w", prefix, s, err)
		}
		cfg.SystemID = sid
		cfg.systemIDFromConfig = true
	}
	cfg.Level = parseLevel(tree["level"])
	if v, ok := configUint16(tree["lsp-lifetime"]); ok && v > 0 {
		cfg.LSPLifetime = v
	}
	if v, ok := configUint16(tree["lsp-refresh-interval"]); ok && v > 0 {
		cfg.LSPRefreshInterval = v
	}
	cfg.Overload = configBool(tree["overload"], false)
	if v, present := tree["drain-on-shutdown"]; present {
		d, ok := configUint32(v)
		if !ok {
			var tb textbuf.Buffer
			what := tb.Str(prefix).Str(" drain-on-shutdown must be a whole number of seconds between 0 and 4294967295").String()
			fix := tb.Reset().Str("set ").Str(prefix).Str(" drain-on-shutdown ").Int(isisDrainBudgetSeconds).String()
			return opererr.New(
				what,
				"An out-of-range or non-numeric wait cannot bound the shutdown drain.",
				fix,
			)
		}
		cfg.DrainOnShutdownSec = d
	}
	if v, present := tree["metric-style"]; present {
		style, err := parseMetricStyleWithPrefix(configString(v), prefix)
		if err != nil {
			return err
		}
		cfg.MetricStyle = style
	}
	cfg.Hostname = configString(tree["hostname"])

	if interfaces, ok := tree["interfaces"].(map[string]any); ok {
		for _, entry := range keyedList(interfaces["interface"], false) {
			cfg.Interfaces = append(cfg.Interfaces, parseInterface(entry))
		}
	}
	for _, entry := range keyedList(tree["key-chains"], false) {
		cfg.KeyChains = append(cfg.KeyChains, parseKeyChain(entry))
	}
	if l1, ok := tree["level-1"].(map[string]any); ok {
		cfg.Level1AuthKeyChain = configString(l1["key-chain"])
	}
	if l2, ok := tree["level-2"].(map[string]any); ok {
		cfg.Level2AuthKeyChain = configString(l2["key-chain"])
	}
	return nil
}

// parseInterface resolves one interface{} entry with YANG defaults.
func parseInterface(entry listEntry) InterfaceConfig {
	m := entry.data
	ic := InterfaceConfig{
		Name:          entry.key,
		Enabled:       configBool(m["enabled"], true),
		Passive:       configBool(m["passive"], false),
		CircuitType:   DefaultCircuitType,
		Level:         parseLevel(m["level"]),
		Metric:        DefaultMetric,
		HelloInterval: DefaultHelloInterval,
		HoldMult:      DefaultHoldMultiplier,
		Priority:      DefaultPriority,
	}
	if v := configString(m["name"]); v != "" {
		ic.Name = v
	}
	if configString(m["circuit-type"]) == circuitTypeP2P {
		ic.CircuitType = CircuitPointToPoint
	}
	if v, ok := configUint32(m["metric"]); ok && v > 0 {
		ic.Metric = v
	}
	if v, ok := configUint16(m["hello-interval"]); ok && v > 0 {
		ic.HelloInterval = v
	}
	if v, ok := configUint8(m["hold-multiplier"]); ok && v > 0 {
		ic.HoldMult = v
	}
	if v, ok := configUint8(m["priority"]); ok {
		ic.Priority = v
	}
	if l1, ok := m["level-1"].(map[string]any); ok {
		ic.Level1 = parseLevelInterface(l1)
	}
	if l2, ok := m["level-2"].(map[string]any); ok {
		ic.Level2 = parseLevelInterface(l2)
	}
	for _, afEntry := range keyedList(m["address-family"], false) {
		af := afEntry.key
		if v := configString(afEntry.data["af"]); v != "" {
			af = v
		}
		ic.AddressFamily = append(ic.AddressFamily, af)
	}
	return ic
}

// parseLevelInterface resolves a per-level interface override container (no
// defaults: a zero field means "inherit the circuit-wide value").
func parseLevelInterface(m map[string]any) LevelInterfaceConfig {
	var lc LevelInterfaceConfig
	if v, ok := configUint32(m["metric"]); ok {
		lc.Metric = v
	}
	if v, ok := configUint16(m["hello-interval"]); ok {
		lc.HelloInterval = v
	}
	if v, ok := configUint8(m["hold-multiplier"]); ok {
		lc.HoldMult = v
	}
	if v, ok := configUint8(m["priority"]); ok {
		lc.Priority = v
	}
	lc.AuthKeyChain = configString(m["key-chain"])
	return lc
}

// parseKeyChain resolves one key-chains{} entry.
func parseKeyChain(entry listEntry) KeyChainConfig {
	kc := KeyChainConfig{Name: entry.key}
	if v := configString(entry.data["name"]); v != "" {
		kc.Name = v
	}
	for _, keyEntry := range keyedList(entry.data["key"], true) {
		k := KeyConfig{Algorithm: "hmac-md5"}
		if v, ok := configUint16(keyEntry.data["key-id"]); ok {
			k.KeyID = v
		} else if id, err := strconv.ParseUint(keyEntry.key, 10, 16); err == nil {
			k.KeyID = uint16(id)
		}
		if v := configString(keyEntry.data["algorithm"]); v != "" {
			k.Algorithm = v
		}
		k.Secret = configString(keyEntry.data["secret"])
		// Optional hitless-rotation lifetimes (RFC3339 start/end) from the YANG
		// send-lifetime / accept-lifetime containers; isis-10 interprets them.
		if sl, ok := keyEntry.data["send-lifetime"].(map[string]any); ok {
			k.SendStart = configString(sl["start"])
			k.SendEnd = configString(sl["end"])
		}
		if al, ok := keyEntry.data["accept-lifetime"].(map[string]any); ok {
			k.AcceptStart = configString(al["start"])
			k.AcceptEnd = configString(al["end"])
		}
		kc.Keys = append(kc.Keys, k)
	}
	return kc
}

// validateConfig enforces the required-field policy that the SDK OnConfigVerify
// callback applies: at least one NET (AC-3), and a consistent explicit
// system-id when one is given (AC-4/AC-9). The per-leaf shape (NET hex/length,
// system-id pattern, numeric ranges, enums) is enforced by YANG native
// validation before this runs, and structurally re-checked by parseISISConfig's
// types.ParseNET / ParseSystemID.
// Callers MUST validate before EnabledCircuits resolves the active level set.
func validateConfig(cfg Config) error {
	return validateConfigWithPrefix(cfg, configRoot)
}

// validateConfigWithPrefix is validateConfig with operator config path prefix
// (`isis` or `network instance <name> isis`) in every refusal and fix.
func validateConfigWithPrefix(cfg Config, prefix string) error {
	if len(cfg.NETs) == 0 {
		if prefix == configRoot {
			return ErrNoNET
		}
		return opererr.Wrap(ErrNoNET,
			prefix+" requires at least one net",
			"IS-IS needs a Network Entity Title (NET) to derive its System ID and originate LSPs.",
			"set "+prefix+" net 49.0001.0000.0000.0001.00")
	}
	if cfg.systemIDFromConfig && cfg.SystemID != cfg.NETs[0].SystemID() {
		if prefix == configRoot {
			return ErrSystemIDMismatch
		}
		var tb textbuf.Buffer
		problem := tb.Str(prefix).Str(" system-id ").Str(cfg.SystemID.String()).
			Str(" does not match the system id derived from net (").Str(cfg.NETs[0].SystemID().String()).Byte(')').String()
		return opererr.Wrap(ErrSystemIDMismatch,
			problem,
			"IS-IS requires an explicit system-id to match the 6-byte System ID in the first net.",
			"delete "+prefix+" system-id")
	}
	if err := validateInterfaceLevelsWithPrefix(cfg, prefix); err != nil {
		return err
	}
	if err := validateDrainOnShutdownWithPrefix(cfg, prefix); err != nil {
		return err
	}
	// A key-chain leaf naming no key-chains entry needs no check here: the
	// leaf is a YANG leafref (ze-isis-conf.yang), so config validation refuses
	// the dangling name before this plugin is handed the section.
	return validateMetricStyleWithPrefix(cfg, prefix)
}

// validateDrainOnShutdownWithPrefix refuses a configured drain wait above the
// Stage 1 DrainBudget IS-IS declares (isisDrainBudgetSeconds), naming prefix
// (`isis` or `network instance <name> isis`) in every refusal and fix. The YANG
// leaf admits the full uint32 range; commit verification enforces the plugin
// budget here without duplicating the daemon ceiling constant in YANG.
func validateDrainOnShutdownWithPrefix(cfg Config, prefix string) error {
	if cfg.DrainOnShutdownSec <= uint32(isisDrainBudgetSeconds) {
		return nil
	}
	var tb textbuf.Buffer
	what := tb.Str(prefix).Str(" drain-on-shutdown ").Uint32(cfg.DrainOnShutdownSec).
		Str(" exceeds the IS-IS drain budget of ").Int(isisDrainBudgetSeconds).Str(" seconds").String()
	why := tb.Reset().Str("The daemon bounds the stop drain to ").Int(isisDrainBudgetSeconds).
		Str(" seconds so the supervisor does not kill Ze before teardown finishes.").String()
	fix := tb.Reset().Str("set ").Str(prefix).Str(" drain-on-shutdown ").Int(isisDrainBudgetSeconds).String()
	return opererr.New(what, why, fix)
}

// validateInterfaceLevels refuses an enabled interface whose requested level
// cannot operate within the instance. Startup and commit callers MUST apply
// this check before any circuit or connected-prefix advertisement is activated.
func validateInterfaceLevels(cfg Config) error {
	return validateInterfaceLevelsWithPrefix(cfg, configRoot)
}

// validateInterfaceLevelsWithPrefix is validateInterfaceLevels with operator
// config path prefix (`isis` or `network instance <name> isis`).
func validateInterfaceLevelsWithPrefix(cfg Config, prefix string) error {
	for _, ic := range cfg.Interfaces {
		if !ic.Enabled {
			continue
		}
		if cfg.Level.HasL1() && ic.Level.HasL1() {
			continue
		}
		if cfg.Level.HasL2() && ic.Level.HasL2() {
			continue
		}
		var tb textbuf.Buffer
		var problem string
		if prefix == configRoot {
			problem = tb.Str("IS-IS interface ").Str(ic.Name).Str(" level ").Str(ic.Level.String()).
				Str(" has no level in common with instance level ").Str(cfg.Level.String()).String()
		} else {
			problem = tb.Str(prefix).Str(" interfaces interface ").Str(configtext.QuoteCommandWord(ic.Name)).
				Str(" level ").Str(ic.Level.String()).
				Str(" has no level in common with instance level ").Str(cfg.Level.String()).String()
		}
		fix := tb.Reset().Str("set ").Str(prefix).Str(" interfaces interface ").
			Str(configtext.QuoteCommandWord(ic.Name)).Str(" level l1-l2").String()
		return opererr.New(
			problem,
			"The interface cannot form an adjacency or advertise its prefixes at an enabled instance level.",
			fix)
	}
	return nil
}

// validateMetricStyleWithPrefix refuses a circuit metric a narrow-metric TLV
// cannot carry, naming prefix (`isis` or `network instance <name> isis`) in
// every refusal and fix. Under the narrow and transition styles every circuit
// is advertised in TLV 2 and its connected prefixes in TLV 128, whose default
// metric is six bits. A metric above 63 would be advertised as a different value
// than the one configured, so the commit is refused instead (exact-or-reject).
// FRR refuses the same value ("metric %d too large for narrow metric",
// isis_circuit_metric_set).
//
// RFC 3787 Section 5: "If not all devices in the IS-IS domain support wide
// metrics, narrow metrics MUST continue to be used."
func validateMetricStyleWithPrefix(cfg Config, prefix string) error {
	if !cfg.MetricStyle.OriginatesNarrow() {
		return nil
	}
	for _, ic := range cfg.Interfaces {
		if err := narrowMetricFitsWithPrefix(cfg.MetricStyle, prefix, ic.Name, "metric", ic.Metric); err != nil {
			return err
		}
		if err := narrowMetricFitsWithPrefix(cfg.MetricStyle, prefix, ic.Name, "level-1 metric", ic.Level1.Metric); err != nil {
			return err
		}
		if err := narrowMetricFitsWithPrefix(cfg.MetricStyle, prefix, ic.Name, "level-2 metric", ic.Level2.Metric); err != nil {
			return err
		}
	}
	return nil
}

// narrowMetricFitsWithPrefix refuses one configured circuit metric above
// MaxNarrowMetric. leaf names the metric leaf as its config path words
// ("metric", "level-1 metric"), so the message names the exact command. A
// zero per-level override is unset, which inherits the checked circuit metric.
func narrowMetricFitsWithPrefix(style lsdb.MetricStyle, prefix, name, leaf string, metric uint32) error {
	if metric <= MaxNarrowMetric {
		return nil
	}
	if prefix == configRoot {
		return fmt.Errorf("isis: interface %q %s %d does not fit metric-style %s, whose narrow metric is 1 to %d "+
			"(RFC 3787 section 5): set \"isis interfaces interface %s %s %d\" or lower, or set "+
			"\"isis metric-style wide\" once every router in the domain supports wide metrics",
			name, leaf, metric, style, MaxNarrowMetric, name, leaf, MaxNarrowMetric)
	}
	var tb textbuf.Buffer
	problem := tb.Str(prefix).Str(" interfaces interface ").Str(configtext.QuoteCommandWord(name)).
		Byte(' ').Str(leaf).Byte(' ').Uint32(metric).
		Str(" does not fit metric-style ").Str(style.String()).
		Str(", whose narrow metric is 1 to ").Int(MaxNarrowMetric).Str(" (RFC 3787 section 5)").String()
	why := tb.Reset().Str("Under metric-style ").Str(style.String()).
		Str(" IS-IS encodes circuit metrics in 6 bits, so a value above ").Int(MaxNarrowMetric).
		Str(" would be advertised as a different cost.").String()
	fix := tb.Reset().Str("set ").Str(prefix).Str(" interfaces interface ").
		Str(configtext.QuoteCommandWord(name)).Byte(' ').Str(leaf).Byte(' ').Int(MaxNarrowMetric).String()
	return opererr.New(problem, why, fix)
}

// configSection mirrors sdk.ConfigSection without importing the SDK into the
// config-parse path (so config_test.go does not need the SDK). register.go
// converts the delivered sdk.ConfigSection into this shape.
type configSection struct {
	Root string
	Data string
}
