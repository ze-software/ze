// Design: docs/architecture/mrt.md -- MRT plugin registration, config parsing, and transaction lifecycle

package mrt

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"math"
	"net"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/configvalue"
	"github.com/ze-software/ze/internal/core/policygroup"
	"github.com/ze-software/ze/internal/core/slogutil"
	mrtfmt "github.com/ze-software/ze/internal/mrt"
	mrtyang "github.com/ze-software/ze/internal/plugins/mrt/yang"
	"github.com/ze-software/ze/pkg/plugin/sdk"
	"github.com/ze-software/ze/pkg/ze"
)

const (
	configRoot         = "mrt"
	peerFilterLeafPath = "mrt peer-filter"
)

// The RIB dump provider is NOT stored here: it lives in the leaf
// registry (registry.SetRIBDumpCallback / GetRIBDumpCallback), where the BGP
// RIB plugin publishes it from its own init(). MRT reads it at component start.
// That indirection is what lets internal/component/bgp be compiled out
// (//go:build ze_bgp) without MRT or the hub naming a BGP package.
var (
	loggerPtr   atomic.Pointer[slog.Logger]
	eventBusPtr atomic.Pointer[ze.EventBus]
	activeComp  atomic.Pointer[Component]
)

// MessageBridge implements registry.MessageCallback by forwarding to the
// active MRT Component. Registered as coordinator extra "mrt.messageCallback"
// so the BGP reactor factory can wire it during createReactorFromCoordinator.
// When no MRT config is active, OnBGPMessage returns immediately (nil check).
var MessageBridge messageBridge

type messageBridge struct{}

func (messageBridge) WantsBGPMessage() bool {
	comp := activeComp.Load()
	if comp == nil {
		return false
	}
	return comp.updates != nil || comp.allMsgs != nil
}

func (messageBridge) OnBGPMessage(peer any, msgType uint8, sent bool, rawBytes []byte) {
	comp := activeComp.Load()
	if comp == nil {
		return
	}
	comp.onBGPMessageAny(peer, msgType, sent, rawBytes)
}

// PeerBridge implements registry.PeerLifecycleCallback by forwarding to the
// active MRT Component for FSM state change recording.
var PeerBridge peerBridge

type peerBridge struct{}

func (peerBridge) OnPeerEstablished(peer any) {
	comp := activeComp.Load()
	if comp == nil {
		return
	}
	comp.onPeerEstablished(peer)
}

func (peerBridge) OnPeerClosed(peer any, _ string) {
	comp := activeComp.Load()
	if comp == nil {
		return
	}
	comp.onPeerClosed(peer)
}

func setLogger(l *slog.Logger) {
	if l != nil {
		loggerPtr.Store(l)
	}
}

func setEventBus(eb ze.EventBus) {
	if eb != nil {
		eventBusPtr.Store(&eb)
	}
}

func getEventBus() ze.EventBus {
	if p := eventBusPtr.Load(); p != nil {
		return *p
	}
	return nil
}

func init() {
	loggerPtr.Store(slogutil.DiscardLogger())

	reg := registry.Registration{
		Name:                    "mrt",
		Description:             "MRT routing information export (RFC 6396)",
		Features:                "yang",
		YANG:                    mrtyang.ZeMRTConf,
		ConfigRoots:             []string{configRoot},
		ConfigReads:             []string{policy.RootName},
		InProcessConfigVerifier: verifyMRTConfig,
		RunEngine:               runEngine,
		Commands:                commandDecls(),
		ConfigureEngineLogger: func(loggerName string) {
			setLogger(slogutil.Logger(loggerName))
		},
		ConfigureEventBus: func(eb ze.EventBus) {
			setEventBus(eb)
		},
		// The BGP reactor calls MessageBridge and PeerBridge, set below, and they
		// reach activeComp of the daemon's process.
		RunsInProcessOnly: true,
	}
	reg.CLIHandler = func(_ []string) int { return 1 }
	if err := registry.Register(reg); err != nil {
		panic("BUG: mrt: registration failed: " + err.Error())
	}
	if err := config.RegisterServiceBlock(configRoot, "MRT"); err != nil {
		panic("BUG: mrt: service block registration: " + err.Error())
	}
	// The command is declared in YANG, so the dispatcher judges the words typed
	// after it against its node (cmd_dump.go).
	pluginserver.RegisterRPCs(dumpRIBRPC())

	// Self-register the reactor bridges into the leaf registry seam. The BGP
	// reactor factory (bgp/config) reads them via registry.GetMRTMessageCallback /
	// GetMRTPeerCallback, so cmd/ze/hub no longer imports this package directly --
	// which is what lets //go:build ze_bgp drop MRT from the binary.
	registry.SetMRTMessageCallback(MessageBridge)
	registry.SetMRTPeerCallback(PeerBridge)
	registerMRTDoctorChecks()
}

// verifyMRTConfig is the offline InProcessConfigVerifier for the mrt plugin.
// It resolves peer-filter via policygroup.ResolveStatic against any delivered
// policy section without mutating live plugin state.
func verifyMRTConfig(sections []sdk.ConfigSection) error {
	_, _, err := parseMRTSections(sections)
	return err
}

// policyLookupFromSections decodes the delivered policy section from one
// transaction's sections. An absent policy section returns an undelivered
// policygroup.Lookup{} (delivered=false) so any @group reference fails closed,
// while an empty policy section ("", "{}", or {"policy":{}}) returns an empty
// delivered lookup (delivered=true).
func policyLookupFromSections(sections []sdk.ConfigSection) (policygroup.Lookup, bool, error) {
	for _, s := range sections {
		if s.Root != policy.RootName {
			continue
		}
		if strings.TrimSpace(s.Data) == "" {
			return policygroup.FromSection(map[string]any{}), true, nil
		}
		var root map[string]any
		if err := json.Unmarshal([]byte(s.Data), &root); err != nil {
			return policygroup.Lookup{}, true, fmt.Errorf("mrt policy config: %w", err)
		}
		section := configvalue.Section(policy.RootName, root)
		if section == nil {
			// The engine delivers {} when the last policy block was removed.
			section = map[string]any{}
		}
		return policygroup.FromSection(section), true, nil
	}
	return policygroup.Lookup{}, false, nil
}

// parseMRTSections reads policy and mrt sections in either order and resolves
// peer-filter against the delivered policy definitions. present is false when
// the delivery carries no mrt section. It changes no state, so verifyMRTConfig
// calls it directly.
func parseMRTSections(sections []sdk.ConfigSection) (Config, bool, error) {
	groups, _, err := policyLookupFromSections(sections)
	if err != nil {
		return Config{}, true, err
	}
	var mrtData string
	var present bool
	for _, s := range sections {
		if s.Root != configRoot {
			continue
		}
		mrtData = s.Data
		present = true
	}
	if !present {
		return Config{}, false, nil
	}
	if strings.TrimSpace(mrtData) == "" {
		return Config{}, true, nil
	}
	cfg, err := parseConfigWithGroups(json.RawMessage(mrtData), groups)
	if err != nil {
		return Config{}, true, fmt.Errorf("mrt config: %w", err)
	}
	return *cfg, true, nil
}

// mrtRuntime owns the active MRT component slot and running Config for one
// transaction lifecycle. Safe for concurrent use.
type mrtRuntime struct {
	log      *slog.Logger
	active   *atomic.Pointer[Component]
	eventBus func() ze.EventBus

	mu      sync.Mutex
	running Config
}

func (r *mrtRuntime) snapshotRunning() Config {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.running
}

func (r *mrtRuntime) install(cfg Config) error { //nolint:unparam // satisfies sdk.ConfigInstaller[Config]
	if prev := r.active.Swap(nil); prev != nil {
		prev.Stop()
	}
	if cfg.IsEmpty() {
		r.mu.Lock()
		r.running = cfg
		r.mu.Unlock()
		r.log.Debug("mrt: no configuration, plugin idle")
		return nil
	}
	comp := New(cfg, r.log)
	var eb ze.EventBus
	if r.eventBus != nil {
		eb = r.eventBus()
	}
	comp.Start(eb)
	r.active.Store(comp)
	r.mu.Lock()
	r.running = cfg
	r.mu.Unlock()
	r.log.Info("mrt configured")
	return nil
}

// parseSections parses a config delivery for a live transaction. When a reload
// carries only the read root policy without mrt, any running peer-filter is
// re-resolved against the updated policy definitions so policy-only edits take
// effect and roll back cleanly.
func (r *mrtRuntime) parseSections(sections []sdk.ConfigSection) (Config, bool, error) {
	cfg, present, err := parseMRTSections(sections)
	if err != nil {
		return Config{}, true, err
	}
	if present {
		return cfg, true, nil
	}
	groups, policyDelivered, err := policyLookupFromSections(sections)
	if err != nil {
		return Config{}, true, err
	}
	if !policyDelivered {
		return Config{}, false, nil
	}
	running := r.snapshotRunning()
	if !running.PeerFilterSet {
		return Config{}, false, nil
	}
	res, err := policygroup.ResolveStatic(peerFilterLeafPath, running.PeerFilter, groups)
	if err != nil {
		return Config{}, true, fmt.Errorf("mrt config: %w", err)
	}
	updated := running
	updated.PeerFilterPrefixes = resolvedPeerFilterPrefixes(res)
	return updated, true, nil
}

func newMRTConfigTx(rt *mrtRuntime) *sdk.ConfigTx[Config] {
	return sdk.NewConfigTx(Config{}, rt.parseSections, rt.install)
}

func runEngine(conn net.Conn) int {
	log := loggerPtr.Load()
	log.Debug("mrt plugin starting")

	p := sdk.NewWithConn("mrt", conn)
	defer func() { _ = p.Close() }()

	rt := &mrtRuntime{
		log:      log,
		active:   &activeComp,
		eventBus: getEventBus,
	}
	tx := newMRTConfigTx(rt)
	tx.Register(p)

	p.OnExecuteCommand(func(_, command string, _ []string, _ string, _ []sdk.PipeOperation) (string, any, error) {
		switch command {
		case cmdDumpRIB:
			comp := activeComp.Load()
			if comp == nil {
				return "mrt not configured", nil, nil
			}
			comp.DumpRIB()
			return "rib dump triggered", nil, nil
		default:
			return "", nil, nil
		}
	})

	ctx, cancel := sdk.SignalContext()
	defer cancel()
	if err := p.Run(ctx, &sdk.Registration{
		WantsConfig:  []string{configRoot},
		VerifyBudget: 2,
		ApplyBudget:  10,
		Commands:     commandDecls(),
	}); err != nil {
		log.Error("mrt plugin failed", "error", err)
		return 1
	}

	if comp := activeComp.Swap(nil); comp != nil {
		comp.Stop()
	}
	log.Info("mrt plugin stopped")
	return 0
}

// ParseConfig parses MRT config from JSON section data without a policy
// section lookup. Literal peer-filter entries are validated and normalized;
// @group references fail closed because no policy section was delivered.
func ParseConfig(data json.RawMessage) (*Config, error) {
	return parseConfigWithGroups(data, policygroup.Lookup{})
}

// parseConfigWithGroups parses MRT config from JSON section data and resolves
// peer-filter entries (hosts, CIDRs, @group references, and none) against
// groups.
//
// The plugin server delivers a section wrapped in the config root, e.g.
// {"mrt":{"updates":{...}}} (BuildPluginConfigSections keys the body by root,
// as static/fib/etc. all unwrap). Unwrap the "mrt" key before decoding the
// body; a body that is already unwrapped (no "mrt" key) is decoded as-is.
func parseConfigWithGroups(data json.RawMessage, groups policygroup.Lookup) (*Config, error) {
	if wrapper := map[string]json.RawMessage{}; json.Unmarshal(data, &wrapper) == nil {
		if inner, ok := wrapper[configRoot]; ok {
			data = inner
		}
	}

	var raw struct {
		ExtendedTimestamp any             `json:"extended-timestamp"`
		PeerFilter        json.RawMessage `json:"peer-filter"`
		Direction         string          `json:"direction"`
		Updates           *struct {
			File     string `json:"file"`
			Interval any    `json:"interval"`
		} `json:"updates"`
		All *struct {
			File     string `json:"file"`
			Interval any    `json:"interval"`
		} `json:"all"`
		Routes *struct {
			File     string          `json:"file"`
			Interval any             `json:"interval"`
			Geo      json.RawMessage `json:"geo"`
		} `json:"routes"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, err
	}

	cfg := &Config{}
	if raw.ExtendedTimestamp != nil {
		extTS, err := parseOptBool(raw.ExtendedTimestamp, false)
		if err != nil {
			return nil, fmt.Errorf("extended-timestamp: %w", err)
		}
		cfg.ExtendedTimestamp = extTS
	}
	if len(raw.PeerFilter) > 0 {
		members, present, err := parsePeerFilterJSON(raw.PeerFilter)
		if err != nil {
			return nil, err
		}
		if present {
			res, err := policygroup.ResolveStatic(peerFilterLeafPath, members, groups)
			if err != nil {
				return nil, err
			}
			cfg.PeerFilter = members
			cfg.PeerFilterSet = true
			cfg.PeerFilterPrefixes = resolvedPeerFilterPrefixes(res)
		}
	}
	switch raw.Direction {
	case "", "both":
	default:
		cfg.Direction = raw.Direction
	}
	if raw.Updates != nil {
		interval, err := parseStreamInterval(raw.Updates.Interval)
		if err != nil {
			return nil, fmt.Errorf("updates interval: %w", err)
		}
		cfg.UpdatesPath = raw.Updates.File
		cfg.UpdatesInterval = interval
	}
	if raw.All != nil {
		interval, err := parseStreamInterval(raw.All.Interval)
		if err != nil {
			return nil, fmt.Errorf("all interval: %w", err)
		}
		cfg.AllPath = raw.All.File
		cfg.AllInterval = interval
	}
	if raw.Routes != nil {
		interval, err := parseStreamInterval(raw.Routes.Interval)
		if err != nil {
			return nil, fmt.Errorf("routes interval: %w", err)
		}
		cfg.RoutesPath = raw.Routes.File
		cfg.RoutesInterval = interval
		if len(raw.Routes.Geo) > 0 {
			// RFC 6397 Section 4.1 and Section 6
			geoCfg, err := parseGeoConfig(raw.Routes.Geo)
			if err != nil {
				return nil, err
			}
			cfg.Geo = geoCfg
		}
	}
	return cfg, nil
}

func parsePeerFilterJSON(raw json.RawMessage) (members []string, present bool, err error) {
	var decoded any
	if err := json.Unmarshal(raw, &decoded); err != nil {
		return nil, true, fmt.Errorf("mrt peer-filter: %w", err)
	}
	if decoded == nil {
		return nil, false, nil
	}
	switch v := decoded.(type) {
	case string:
		if v == "" {
			return []string{""}, true, nil
		}
		return configvalue.LeafList(v), true, nil
	case []any:
		members = configvalue.LeafList(v)
		if len(members) != len(v) {
			return nil, true, fmt.Errorf("mrt peer-filter: every member must be a string")
		}
		return members, true, nil
	default:
		return nil, true, fmt.Errorf("mrt peer-filter: unexpected value type %T", decoded)
	}
}

func resolvedPeerFilterPrefixes(res policygroup.Resolution) []netip.Prefix {
	total := len(res.IPv4) + len(res.IPv6)
	if total == 0 {
		return nil
	}
	out := make([]netip.Prefix, 0, total)
	seen := make(map[netip.Prefix]struct{}, total)
	for _, p := range res.IPv4 {
		if _, dup := seen[p]; dup {
			continue
		}
		seen[p] = struct{}{}
		out = append(out, p)
	}
	for _, p := range res.IPv6 {
		if _, dup := seen[p]; dup {
			continue
		}
		seen[p] = struct{}{}
		out = append(out, p)
	}
	return out
}

func parseStreamInterval(raw any) (time.Duration, error) {
	if raw == nil {
		return 0, nil
	}
	secs, ok := configvalue.Int(raw)
	if !ok {
		return 0, fmt.Errorf("invalid interval %v", raw)
	}
	if secs < 0 {
		return 0, fmt.Errorf("invalid negative interval %d", secs)
	}
	return time.Duration(secs) * time.Second, nil
}

type rawGeoEntity struct {
	Address               string `json:"address"`
	Latitude              any    `json:"latitude"`
	Longitude             any    `json:"longitude"`
	RetransmissionAllowed any    `json:"retransmission-allowed"`
	RetentionYears        any    `json:"retention-years"`
	RulesetReference      string `json:"ruleset-reference"`
	NoteWell              string `json:"note-well"`
	NonTechnicalMeasures  any    `json:"non-technical-measures"`
}

func parseGeoConfig(data json.RawMessage) (GeoConfig, error) {
	var raw struct {
		Enabled   any                     `json:"enabled"`
		Collector *rawGeoEntity           `json:"collector"`
		Peer      map[string]rawGeoEntity `json:"peer"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return GeoConfig{}, fmt.Errorf("mrt geo config: %w", err)
	}
	enabled, err := parseOptBool(raw.Enabled, false)
	if err != nil {
		return GeoConfig{}, fmt.Errorf("mrt geo enabled: %w", err)
	}
	cfg := GeoConfig{
		Enabled:   enabled,
		Collector: mrtfmt.PrivateGeoLocation(),
	}
	if raw.Collector != nil {
		loc, err := parseGeoEntity(*raw.Collector)
		if err != nil {
			return GeoConfig{}, fmt.Errorf("mrt geo collector: %w", err)
		}
		cfg.Collector = loc
	}
	if len(raw.Peer) > 0 {
		cfg.Peers = make(map[string]mrtfmt.GeoLocation, len(raw.Peer))
		for key, entry := range raw.Peer {
			addrStr := key
			if entry.Address != "" {
				addrStr = entry.Address
			}
			ip := net.ParseIP(addrStr)
			if ip == nil {
				return GeoConfig{}, fmt.Errorf("mrt geo peer %q: invalid IP address", addrStr)
			}
			loc, err := parseGeoEntity(entry)
			if err != nil {
				return GeoConfig{}, fmt.Errorf("mrt geo peer %s: %w", ip.String(), err)
			}
			cfg.Peers[ip.String()] = loc
		}
	}
	return cfg, nil
}

func parseGeoEntity(raw rawGeoEntity) (mrtfmt.GeoLocation, error) {
	lat, err := parseGeoCoord(raw.Latitude)
	if err != nil {
		return mrtfmt.GeoLocation{}, fmt.Errorf("latitude: %w", err)
	}
	lon, err := parseGeoCoord(raw.Longitude)
	if err != nil {
		return mrtfmt.GeoLocation{}, fmt.Errorf("longitude: %w", err)
	}
	// RFC 6397 Section 4.1: validate no WGS84/NaN mixing at config parse time.
	if err := mrtfmt.ValidateGeoCoordPair(lat, lon); err != nil {
		return mrtfmt.GeoLocation{}, err
	}

	var privacy mrtfmt.GeoPrivacyRules
	if raw.RetransmissionAllowed != nil {
		v, err := parseOptBool(raw.RetransmissionAllowed, true)
		if err != nil {
			return mrtfmt.GeoLocation{}, fmt.Errorf("retransmission-allowed: %w", err)
		}
		privacy.RetransmissionAllowed = &v
	}
	if raw.RetentionYears != nil {
		v, err := parseOptInt(raw.RetentionYears)
		if err != nil {
			return mrtfmt.GeoLocation{}, fmt.Errorf("retention-years: %w", err)
		}
		privacy.RetentionYears = &v
	}
	privacy.RulesetReference = raw.RulesetReference
	privacy.NoteWell = raw.NoteWell
	if raw.NonTechnicalMeasures != nil {
		v, err := parseOptBool(raw.NonTechnicalMeasures, false)
		if err != nil {
			return mrtfmt.GeoLocation{}, fmt.Errorf("non-technical-measures: %w", err)
		}
		privacy.NonTechnicalMeasures = v
	}

	return mrtfmt.GeoLocation{
		Latitude:  lat,
		Longitude: lon,
		Privacy:   privacy,
	}, nil
}

func parseGeoCoord(raw any) (float32, error) {
	if raw == nil {
		return float32(math.NaN()), nil
	}
	switch v := raw.(type) {
	case float64:
		return float32(v), nil
	case string:
		trimmed := strings.TrimSpace(v)
		if trimmed == "" {
			return float32(math.NaN()), nil
		}
		if strings.EqualFold(trimmed, "nan") {
			return float32(math.NaN()), nil
		}
		f, err := strconv.ParseFloat(trimmed, 32)
		if err != nil {
			return 0, fmt.Errorf("invalid coordinate %q: %w", v, err)
		}
		return float32(f), nil
	default:
		return 0, fmt.Errorf("unsupported coordinate type %T", raw)
	}
}

func parseOptBool(raw any, fallback bool) (bool, error) {
	if raw == nil {
		return fallback, nil
	}
	switch v := raw.(type) {
	case bool:
		return v, nil
	case string:
		return strconv.ParseBool(strings.TrimSpace(v))
	default:
		return false, fmt.Errorf("unsupported boolean type %T", raw)
	}
}

func parseOptInt(raw any) (int, error) {
	switch v := raw.(type) {
	case float64:
		return int(v), nil
	case string:
		return strconv.Atoi(strings.TrimSpace(v))
	default:
		return 0, fmt.Errorf("unsupported integer type %T", raw)
	}
}

// commandDecls names the commands this plugin serves and states what each
// answer holds (pkg/plugin/rpc/types.go, CommandDecl).
//
// It has two readers and MUST stay one function. init() puts it on the
// registry.Registration, which anything linking the composition root reads
// without starting an engine, and the runner sends it in the Stage 1
// registration message, which a running daemon reads.
func commandDecls() []sdk.CommandDecl {
	return []sdk.CommandDecl{
		{Name: cmdDumpRIB},
	}
}
