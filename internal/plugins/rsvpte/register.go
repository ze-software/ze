// Design: docs/architecture/rsvpte/mpls-rsvp-te.md -- RSVP-TE component registration
// Related: wire.go -- RSVP message codec
// Related: fsm.go -- per-LSP state machine
// Related: admission.go -- bandwidth admission control
// Related: events.go -- event bus handles
// Related: dropped_messages.go -- the record the rsvp-te-dropped-messages check reads
//
// Package rsvpte implements RSVP-TE (RFC 3209) for explicitly-routed
// MPLS LSPs with bandwidth reservation. RSVP runs on raw IP (protocol 46).
package rsvpte

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/netip"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin/cli"
	"github.com/ze-software/ze/internal/component/plugin/issuequeue"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/component/policy"
	sysribevents "github.com/ze-software/ze/internal/component/sysrib/events"
	"github.com/ze-software/ze/internal/core/configvalue"
	"github.com/ze-software/ze/internal/core/events"
	ifaceevents "github.com/ze-software/ze/internal/core/iface/events"
	"github.com/ze-software/ze/internal/core/linkstateevents"
	"github.com/ze-software/ze/internal/core/metrics"
	mplsfibevents "github.com/ze-software/ze/internal/core/mplsfib"
	"github.com/ze-software/ze/internal/core/policygroup"
	"github.com/ze-software/ze/internal/core/replay"
	"github.com/ze-software/ze/internal/core/rib/locrib"
	"github.com/ze-software/ze/internal/core/rib/routeinstall"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/textbuf"
	rsvpteyang "github.com/ze-software/ze/internal/plugins/rsvpte/yang"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
	"github.com/ze-software/ze/pkg/ze"
)

var (
	loggerPtr   atomic.Pointer[slog.Logger]
	eventBusPtr atomic.Pointer[ze.EventBus]
)

func init() {
	d := slogutil.DiscardLogger()
	loggerPtr.Store(d)
}

func logger() *slog.Logger { return loggerPtr.Load() }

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
	p := eventBusPtr.Load()
	if p == nil {
		return nil
	}
	return *p
}

type rsvpteMetrics struct {
	lspsActive      metrics.Gauge
	lspsTotal       metrics.Counter
	pathMsgSent     metrics.Counter
	pathMsgRecv     metrics.Counter
	resvMsgSent     metrics.Counter
	resvMsgRecv     metrics.Counter
	pathErrRecv     metrics.Counter
	admissionDenied metrics.Counter
	localRepairs    metrics.Counter // RFC 4090 facility-backup local repairs performed
	protectedLSPs   metrics.Gauge   // transit LSPs with an armed bypass
	bypassLSPs      metrics.Gauge   // configured facility-backup bypass LSPs
}

var rsvpteMetricsPtr atomic.Pointer[rsvpteMetrics]

func setMetricsRegistry(reg metrics.Registry) {
	// ze_task_panics_total{component="rsvp-te"} counts the panics the
	// signaling and receive tasks contained (panic_guard.go).
	rsvpPanics().guard.SetMetricsRegistry(reg)
	m := &rsvpteMetrics{
		lspsActive:      reg.Gauge("ze_rsvpte_lsps_active", "Current number of active RSVP-TE LSPs."),
		lspsTotal:       reg.Counter("ze_rsvpte_lsps_total", "Total RSVP-TE LSPs established."),
		pathMsgSent:     reg.Counter("ze_rsvpte_path_sent_total", "Total PATH messages sent."),
		pathMsgRecv:     reg.Counter("ze_rsvpte_path_recv_total", "Total PATH messages received."),
		resvMsgSent:     reg.Counter("ze_rsvpte_resv_sent_total", "Total RESV messages sent."),
		resvMsgRecv:     reg.Counter("ze_rsvpte_resv_recv_total", "Total RESV messages received."),
		pathErrRecv:     reg.Counter("ze_rsvpte_patherr_recv_total", "Total PathErr messages received."),
		admissionDenied: reg.Counter("ze_rsvpte_admission_denied_total", "Total admission control denials."),
		localRepairs:    reg.Counter("ze_rsvpte_local_repairs_total", "Total RFC 4090 facility-backup local repairs performed."),
		protectedLSPs:   reg.Gauge("ze_rsvpte_protected_lsps", "Current number of transit LSPs with an armed fast-reroute bypass."),
		bypassLSPs:      reg.Gauge("ze_rsvpte_bypass_lsps", "Current number of configured facility-backup bypass LSPs."),
	}
	rsvpteMetricsPtr.Store(m)
}

const cmdDone = "done"

// DefaultRefreshPeriod is the RFC 2205 default refresh interval.
const DefaultRefreshPeriod = 30 * time.Second

// maxRefreshPeriod is the largest refresh period ze accepts, from configuration or
// from a neighbor's TIME_VALUES. It is the ceiling of the `refresh-period` YANG range
// (ze-rsvp-te-conf.yang, "1..65535" seconds), applied to the wire value too so a peer
// cannot advertise a period that keeps state alive for years.
const maxRefreshPeriod = 65535 * time.Second

// DefaultRefreshMultiplier is how many missed refreshes expire state.
const DefaultRefreshMultiplier = 3

type rsvpteConfig struct {
	RouterID          netip.Addr
	RefreshPeriod     time.Duration
	RefreshMultiplier int
	Interfaces        []ifaceConfig
	Tunnels           []tunnelConfig
	Bypasses          []bypassConfig
	Policy            reservationPolicy
}

type ifaceConfig struct {
	Name            string
	MaxBW           float32
	MaxReservableBW float32
	Prefix          netip.Prefix // local link prefix; maps a neighbor to this link
}

type tunnelConfig struct {
	Name          string
	Destination   netip.Addr
	TunnelID      uint16
	Bandwidth     float64
	SetupPriority uint8
	HoldPriority  uint8
	ERO           []eroHop
	FastReroute   *frrTunnelConfig // RFC 4090 local protection, nil when not requested
}

// frrTunnelConfig is the parsed `fast-reroute` container on a tunnel (RFC 4090).
type frrTunnelConfig struct {
	OneToOne            bool // false = facility backup (the default)
	NodeProtection      bool
	BandwidthProtection bool
	HopLimit            uint8
}

// protection builds the wire-level protectionRequest the head-end PSB carries.
func (fr *frrTunnelConfig) protection(tc tunnelConfig) *protectionRequest {
	return &protectionRequest{
		Facility:            !fr.OneToOne,
		NodeProtection:      fr.NodeProtection,
		BandwidthProtection: fr.BandwidthProtection,
		HopLimit:            fr.HopLimit,
		Bandwidth:           float32(tc.Bandwidth / 8),
		SetupPrio:           tc.SetupPriority,
		HoldPrio:            tc.HoldPriority,
		Name:                tc.Name,
	}
}

// bypassConfig is a configured facility-backup bypass LSP (RFC 4090 Section 3.2):
// an ordinary RSVP-TE LSP from this PLR to MergePoint, routed (via ERO) to avoid
// the protected resource.
type bypassConfig struct {
	Name           string
	MergePoint     netip.Addr
	NodeProtection bool
	ERO            []eroHop
}

// rsvpteNumber coerces a config-tree scalar to a float64. Tree.ToMap renders
// every YANG leaf as a JSON string (e.g. "30"), so a numeric leaf arrives as a
// string here, not a JSON number. We accept both for robustness.
func rsvpteNumber(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case string:
		f, err := strconv.ParseFloat(n, 64)
		if err != nil {
			return 0, false
		}
		return f, true
	default:
		return 0, false
	}
}

// rsvpteList coerces a YANG list value into its entries sorted by list key.
// Tree.ToMap renders a YANG list as a keyed map (key -> entry), so this returns
// the entries paired with their key, ordered by the key string. Pass less to
// override the default lexical key ordering (e.g. numeric for explicit-route).
func rsvpteList(v any, numericKey bool) []listEntry {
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

type listEntry struct {
	key  string
	data map[string]any
}

// rsvpteBool coerces a config-tree scalar to a bool. Tree.ToMap renders a YANG
// boolean leaf as the string "true"/"false", so accept both that and a native
// bool for robustness.
func rsvpteBool(v any) bool {
	switch b := v.(type) {
	case bool:
		return b
	case string:
		return b == "true"
	default:
		return false
	}
}

// parseERO reads the explicit-route list from a tunnel or bypass entry, sorted by
// numeric hop index (ordered-by user in YANG, keyed by index here).
func parseERO(m map[string]any) ([]eroHop, error) {
	entries := rsvpteList(m[fieldExplicitRoute], true)
	ero := make([]eroHop, 0, len(entries))
	for _, hopEntry := range entries {
		hopMap := hopEntry.data
		hop := eroHop{}
		if v, ok := hopMap[fieldAddress].(string); ok && v != "" {
			pfx, err := netip.ParsePrefix(v)
			if err != nil {
				return nil, fmt.Errorf("invalid explicit-route address %q: %w", v, err)
			}
			hop.Address = pfx
		}
		if v, ok := hopMap[fieldType].(string); ok && v == "loose" {
			hop.Loose = true
		}
		ero = append(ero, hop)
	}
	return ero, nil
}

func defaultRSVPTEConfig() rsvpteConfig {
	return rsvpteConfig{
		RefreshPeriod:     DefaultRefreshPeriod,
		RefreshMultiplier: DefaultRefreshMultiplier,
	}
}

// policyLookupFromSections extracts the delivered policy section from one
// transaction's sections. An absent policy section yields an undelivered
// lookup so any @group reference fails closed, while an empty policy section
// ("", "{}", or {"policy":{}}) yields an empty delivered lookup.
func policyLookupFromSections(sections []sdk.ConfigSection) (policygroup.Lookup, error) {
	for _, sec := range sections {
		if sec.Root != policy.RootName {
			continue
		}
		if strings.TrimSpace(sec.Data) == "" {
			return policygroup.FromSection(map[string]any{}), nil
		}
		var root map[string]any
		if err := json.Unmarshal([]byte(sec.Data), &root); err != nil {
			return policygroup.Lookup{}, fmt.Errorf("rsvp-te: invalid policy config JSON: %w", err)
		}
		section := configvalue.Section(policy.RootName, root)
		if section == nil {
			// The engine delivers {} when the last policy block was removed.
			section = map[string]any{}
		}
		return policygroup.FromSection(section), nil
	}
	return policygroup.Lookup{}, nil
}

// parseConfigSections reads policy and rsvp-te sections in either order.
// present is false when the delivery carries no rsvp-te section. A deleted
// rsvp-te root arrives as Data "{}" with present true and produces the empty
// default config so apply clears running state.
func parseConfigSections(sections []sdk.ConfigSection) (rsvpteConfig, bool, error) {
	cfg := defaultRSVPTEConfig()
	groups, err := policyLookupFromSections(sections)
	if err != nil {
		return cfg, true, err
	}
	var rsvpData string
	var present bool
	for _, sec := range sections {
		if sec.Root != Namespace {
			continue
		}
		rsvpData = sec.Data
		present = true
	}
	if !present {
		return cfg, false, nil
	}
	if strings.TrimSpace(rsvpData) == "" {
		return cfg, true, nil
	}
	// BuildPluginConfigSections wraps the subtree under its root key, so the
	// delivered JSON is {"rsvp-te": {...}}. Unwrap before reading leaves.
	var wrapper map[string]any
	if err := json.Unmarshal([]byte(rsvpData), &wrapper); err != nil {
		return cfg, true, fmt.Errorf("rsvp-te: invalid config JSON: %w", err)
	}
	tree, _ := wrapper[Namespace].(map[string]any)
	if tree == nil {
		return cfg, true, nil
	}
	pol, err := parseReservationPolicy(tree, groups)
	if err != nil {
		return cfg, true, err
	}
	cfg.Policy = pol
	if v, ok := tree["router-id"].(string); ok {
		addr, err := netip.ParseAddr(v)
		if err != nil {
			return cfg, true, fmt.Errorf("rsvp-te: invalid router-id: %w", err)
		}
		// RSVP-TE here is IPv4-only: the lspKey ExtTunnelID and the bypass
		// tunnel-id derive from addrToUint32(router-id), whose As4() panics on a
		// non-IPv4 address. Reject it at parse time rather than crash later.
		if !addr.Is4() {
			return cfg, true, fmt.Errorf("rsvp-te: router-id must be an IPv4 address, got %q", v)
		}
		cfg.RouterID = addr
	}
	if v, ok := rsvpteNumber(tree["refresh-period"]); ok && v > 0 {
		cfg.RefreshPeriod = time.Duration(v) * time.Second
	}
	if v, ok := rsvpteNumber(tree["refresh-multiplier"]); ok && v > 0 {
		cfg.RefreshMultiplier = int(v)
	}
	for _, entry := range rsvpteList(tree[fieldInterface], false) {
		m := entry.data
		ic := ifaceConfig{Name: entry.key}
		if v, ok := m["name"].(string); ok && v != "" {
			ic.Name = v
		}
		if v, ok := rsvpteNumber(m[fieldMaxBandwidth]); ok {
			ic.MaxBW = float32(v)
		}
		if v, ok := rsvpteNumber(m[fieldMaxReservableBandwidth]); ok {
			ic.MaxReservableBW = float32(v)
		}
		if v, ok := m[fieldAddress].(string); ok && v != "" {
			p, err := netip.ParsePrefix(v)
			if err != nil {
				return cfg, true, fmt.Errorf("rsvp-te: interface %s invalid address %q: %w", ic.Name, v, err)
			}
			ic.Prefix = p
		}
		cfg.Interfaces = append(cfg.Interfaces, ic)
	}
	for _, entry := range rsvpteList(tree["tunnel"], false) {
		m := entry.data
		tc := tunnelConfig{
			Name:          entry.key,
			SetupPriority: defaultLSPPriority,
			HoldPriority:  defaultLSPPriority,
		}
		if v, ok := m["name"].(string); ok && v != "" {
			tc.Name = v
		}
		if v, ok := m[fieldDestination].(string); ok && v != "" {
			addr, err := netip.ParseAddr(v)
			if err != nil {
				return cfg, true, fmt.Errorf("rsvp-te: tunnel %s invalid destination %q: %w", tc.Name, v, err)
			}
			tc.Destination = addr
		}
		if v, ok := rsvpteNumber(m[fieldTunnelID]); ok {
			// Range-check before the uint16 cast: a value outside 0-65535 would
			// silently wrap (65536 -> 0) and could alias another tunnel-id or slip
			// past the reserved-range check below. YANG bounds it to uint16, but
			// the parser self-validates rather than rely on that.
			if v < 0 || v > 65535 {
				return cfg, true, fmt.Errorf("rsvp-te: tunnel %s tunnel-id %v out of range (0-65535)", tc.Name, v)
			}
			if uint16(v) >= bypassTunnelIDBase {
				return cfg, true, fmt.Errorf("rsvp-te: tunnel %s tunnel-id %d is in the reserved fast-reroute bypass range (>= %d)", tc.Name, uint16(v), bypassTunnelIDBase)
			}
			tc.TunnelID = uint16(v)
		}
		if v, ok := rsvpteNumber(m[fieldBandwidth]); ok {
			tc.Bandwidth = v
		}
		if v, ok := rsvpteNumber(m["setup-priority"]); ok {
			tc.SetupPriority = uint8(v)
		}
		if v, ok := rsvpteNumber(m["hold-priority"]); ok {
			tc.HoldPriority = uint8(v)
		}
		ero, err := parseERO(m)
		if err != nil {
			return cfg, true, fmt.Errorf("rsvp-te: tunnel %s %w", tc.Name, err)
		}
		tc.ERO = ero
		if frRaw, ok := m["fast-reroute"].(map[string]any); ok {
			fr := &frrTunnelConfig{HopLimit: 16}
			if v, ok := frRaw["backup"].(string); ok && v == "one-to-one" {
				fr.OneToOne = true
			}
			fr.NodeProtection = rsvpteBool(frRaw["node-protection"])
			fr.BandwidthProtection = rsvpteBool(frRaw["bandwidth-protection"])
			if v, ok := rsvpteNumber(frRaw["hop-limit"]); ok {
				fr.HopLimit = uint8(v)
			}
			tc.FastReroute = fr
		}
		cfg.Tunnels = append(cfg.Tunnels, tc)
	}
	for _, entry := range rsvpteList(tree["bypass"], false) {
		m := entry.data
		bc := bypassConfig{Name: entry.key}
		if v, ok := m["name"].(string); ok && v != "" {
			bc.Name = v
		}
		if v, ok := m["merge-point"].(string); ok && v != "" {
			addr, err := netip.ParseAddr(v)
			if err != nil {
				return cfg, true, fmt.Errorf("rsvp-te: bypass %s invalid merge-point %q: %w", bc.Name, v, err)
			}
			bc.MergePoint = addr
		}
		bc.NodeProtection = rsvpteBool(m["node-protection"])
		bypassERO, err := parseERO(m)
		if err != nil {
			return cfg, true, fmt.Errorf("rsvp-te: bypass %s %w", bc.Name, err)
		}
		bc.ERO = bypassERO
		cfg.Bypasses = append(cfg.Bypasses, bc)
	}
	// Bound the bypass set and reject name-hash collisions so two bypasses cannot
	// signal under the same lspKey (RFC 4090 facility backup, stable keying).
	if err := validateBypasses(cfg); err != nil {
		return cfg, true, err
	}
	return cfg, true, nil
}

func parseConfig(sections []sdk.ConfigSection) (rsvpteConfig, error) {
	cfg, _, err := parseConfigSections(sections)
	return cfg, err
}

// verifyRSVPTEConfig is the offline InProcessConfigVerifier for rsvp-te: it
// validates the complete candidate sections (including policy address-group
// expansion) without mutating live plugin state.
func verifyRSVPTEConfig(sections []sdk.ConfigSection) error {
	_, _, err := parseConfigSections(sections)
	return err
}

// maxBypasses bounds the number of configured facility-backup bypass LSPs. The
// name-hash key space is 4096 (12 bits over the reserved tunnel-id range), so
// well before that, collisions force a rename; this is a coarse upper guard.
const maxBypasses = 1024

// defaultLSPPriority is the setup and holding priority (RFC 3209 Section 4.7.1,
// 0 highest, 7 lowest) of a tunnel that configures none, and of every bypass.
const defaultLSPPriority uint8 = 7

// Shared RSVP-TE configuration, schema, and ERO keywords.
const (
	fieldInterface              = "interface"
	fieldMaxBandwidth           = "max-bandwidth"
	fieldMaxReservableBandwidth = "max-reservable-bandwidth"
	fieldAddress                = "address"
	fieldDestination            = "destination"
	fieldExplicitRoute          = "explicit-route"
	fieldType                   = "type"
	eroTypeStrict               = "strict"
)

// validateBypasses rejects too many bypasses and any two bypasses whose name hash
// to the same reserved lspKey (which would make them indistinguishable).
func validateBypasses(cfg rsvpteConfig) error {
	if len(cfg.Bypasses) > maxBypasses {
		return fmt.Errorf("rsvp-te: too many bypass LSPs (%d > %d)", len(cfg.Bypasses), maxBypasses)
	}
	// bypassKey derives a tunnel-id from the router-id (addrToUint32 -> As4), which
	// panics on the zero Addr. Without a router-id the engine stays idle and
	// bypasses never signal, so there is nothing to validate.
	if !cfg.RouterID.IsValid() {
		return nil
	}
	seen := make(map[uint32]string, len(cfg.Bypasses))
	for _, bc := range cfg.Bypasses {
		if !bc.MergePoint.IsValid() {
			continue
		}
		k := bypassKey(bc, cfg.RouterID)
		tableID := bypassTableID(k)
		if prev, dup := seen[tableID]; dup {
			return fmt.Errorf("rsvp-te: bypass %q and %q collide on the same forwarding context; rename one", prev, bc.Name)
		}
		seen[tableID] = bc.Name
	}
	return nil
}

func rsvpteSends() []rpc.MessageSendDecl {
	return []rpc.MessageSendDecl{
		{Message: Namespace + ":" + EventLSPUp},
		{Message: Namespace + ":" + EventLSPDown},
		{Message: Namespace + ":" + EventPathErr},
		{Message: linkstateevents.Request.Namespace() + ":" + linkstateevents.Request.EventType()},
		{Message: mplsfibevents.Namespace + ":" + mplsfibevents.EventEntry},
		{Message: sysribevents.Namespace + ":" + sysribevents.EventRouteInstall},
	}
}

func registerRSVPTE() {
	_ = events.RegisterNamespace(Namespace, EventLSPUp, EventLSPDown, EventPathErr)

	reg := registry.Registration{
		Name:                    Namespace,
		Description:             "RSVP-TE: Resource Reservation Protocol - Traffic Engineering (RFC 3209)",
		Features:                "yang",
		YANG:                    rsvpteyang.ZeRSVPTEConf,
		ConfigRoots:             []string{Namespace},
		ConfigReads:             []string{policy.RootName},
		InProcessConfigVerifier: verifyRSVPTEConfig,
		Dependencies:            []string{fieldInterface, "sysctl"},
		RoutingDistance:         registry.RoutingDistanceDecl{Key: Namespace},
		// RSVP-TE's label entries reach forwarding only through the writer of
		// the data plane `interface { backend }` selects (fib-kernel on
		// kernel, fib-vpp on VPP), so the engine resolves and loads that
		// writer. Naming fib-kernel here would load the kernel writer on a VPP
		// deployment.
		NeedsDataPlane: true,
		Sends:          rsvpteSends(),
		RunEngine:      runRSVPTEEngine,
		Commands:       commandDecls(),
		ConfigureEngineLogger: func(loggerName string) {
			setLogger(slogutil.Logger(loggerName))
		},
		ConfigureMetrics: func(reg metrics.Registry) {
			setMetricsRegistry(reg)
		},
		ConfigureEventBus: func(eb ze.EventBus) {
			setEventBus(eb)
		},
		DoctorChecks: []registry.DoctorCheckDef{{
			Name:         "rsvp-te-rawsock",
			Phase:        rpc.DoctorPhasePostConfig,
			Order:        721,
			Dependencies: []string{Namespace},
			Platforms:    []string{"any"},
			Codes:        []string{codeDoctorRSVPTERawsockUnavailable},
			Check:        checkRSVPTERawSocket,
		}},
	}
	reg.CLIHandler = func(args []string) int {
		cfg := cli.BaseConfig(&reg)
		cfg.ConfigLogger = func(level string) {
			setLogger(slogutil.PluginLogger(reg.Name, level))
		}
		return cli.RunPlugin(cfg, args)
	}
	if err := config.RegisterServiceBlock(Namespace, "RSVP-TE"); err != nil {
		panic("BUG: rsvp-te: service block registration: " + err.Error())
	}
	if err := config.RegisterScopedTreeValidator("rsvp-te-reservation-policy", Namespace, validateRSVPTEReservationPolicy); err != nil {
		panic("BUG: rsvp-te: reservation policy validator registration: " + err.Error())
	}
	if err := registry.Register(reg); err != nil {
		panic("BUG: rsvp-te: registration failed: " + err.Error())
	}
}

func init() { registerRSVPTE() }

// rsvpteCandidate is one verified reload candidate: its parsed config and
// whether the verify delivery carried the rsvp-te root at all.
type rsvpteCandidate struct {
	cfg     rsvpteConfig
	present bool
}

// rsvpteTxState manages RSVP-TE's config transaction lifecycle across Stage 2
// configure, reload verify, apply, rollback, and engine attachment.
// Safe for concurrent use.
type rsvpteTxState struct {
	mu                   sync.Mutex
	activeCfg            rsvpteConfig
	pending              *rsvpteCandidate
	previousCfg          *rsvpteConfig
	eng                  *engine
	labelFIB             *busFIB
	configuredTunnels    map[lspKey]bool
	configuredInterfaces map[string]bool
	lspTable             *lspTable
	admission            *admissionController
	log                  *slog.Logger
}

func newRSVPTETxState(log *slog.Logger, lspTable *lspTable, admission *admissionController) *rsvpteTxState {
	return &rsvpteTxState{
		activeCfg: defaultRSVPTEConfig(),
		lspTable:  lspTable,
		admission: admission,
		log:       log,
	}
}

func (s *rsvpteTxState) configure(sections []sdk.ConfigSection) error {
	cfg, present, err := parseConfigSections(sections)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	// refuse-by-default: guards runRSVPTEEngine -- sections without rsvp-te leave the plugin unconfigured at default settings.
	if !present {
		return nil
	}
	s.activeCfg = cfg
	s.pending = nil
	s.previousCfg = nil
	s.configuredInterfaces = reconcileInterfaces(s.log, s.admission, cfg, s.configuredInterfaces)
	return nil
}

func (s *rsvpteTxState) verify(sections []sdk.ConfigSection) error {
	cfg, present, err := parseConfigSections(sections)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pending = nil
	if err != nil {
		return err
	}
	s.pending = &rsvpteCandidate{cfg: cfg, present: present}
	return nil
}

// apply adopts the verified pending config, skipping reconciliation when the
// effective config is unchanged (e.g. an unrelated policy edit) so running
// tunnels and sessions experience no churn.
func (s *rsvpteTxState) apply() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	candidate := s.pending
	s.pending = nil
	s.previousCfg = nil
	if candidate == nil {
		return sdk.ErrConfigApplyUnverified
	}
	if !candidate.present {
		return nil
	}
	if reflect.DeepEqual(candidate.cfg, s.activeCfg) {
		return nil
	}
	prev := s.activeCfg
	s.previousCfg = &prev
	s.installLocked(candidate.cfg)
	return nil
}

// rollback restores the configuration replaced by the last accepted apply,
// preserving unaffected sessions and interfaces.
func (s *rsvpteTxState) rollback() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pending = nil
	if s.previousCfg == nil {
		return nil
	}
	prev := *s.previousCfg
	s.previousCfg = nil
	s.installLocked(prev)
	return nil
}

func (s *rsvpteTxState) installLocked(cfg rsvpteConfig) {
	s.activeCfg = cfg
	s.configuredInterfaces = reconcileInterfaces(s.log, s.admission, cfg, s.configuredInterfaces)
	effective := cfg
	// Push the reloaded config into the running engine so its runtime reads
	// (selectBypass, admissionInterface, message builders, reservation policy)
	// see the new values; otherwise FRR and policy keep reading stale startup
	// state after a reload.
	if s.eng != nil {
		// router-id is restart-class: setConfig keeps the engine's. A configured
		// change is ignored (and logged) so we never split-brain. Reconcile
		// against the engine's EFFECTIVE config so tunnel/bypass keys match the
		// engine's runtime reads rather than the new-but-ignored router-id.
		if cfg.RouterID.IsValid() && cfg.RouterID != s.eng.cfg().RouterID {
			s.log.Warn("rsvp-te: router-id change requires a restart; keeping the running router-id",
				"code", codeDoctorRSVPTERouterIDRestart,
				"running", s.eng.cfg().RouterID, "configured", cfg.RouterID,
				"fix", "ze request restart")
		}
		s.eng.setConfig(cfg)
		effective = s.eng.cfg()
	}
	s.configuredTunnels = reconcileTunnels(s.log, s.lspTable, effective, s.eng, s.configuredTunnels)
}

func (s *rsvpteTxState) routerIDDoctorFindings() []rpc.DoctorCheckDiagnostic {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.eng == nil {
		return nil
	}
	running := s.eng.cfg().RouterID
	configured := s.activeCfg.RouterID
	if !configured.IsValid() {
		return nil
	}
	if configured == running {
		return nil
	}
	var msg textbuf.Buffer
	msg.Str("rsvp-te router-id changed in config from ").Str(running.String()).
		Str(" to ").Str(configured.String()).
		Str("; keeping the running router-id until Ze restarts")
	return []rpc.DoctorCheckDiagnostic{{
		Code:     codeDoctorRSVPTERouterIDRestart,
		Severity: "warning",
		Message:  msg.String(),
		Fix:      "ze request restart",
	}}
}

// droppedMessageFindings answers the rsvp-te-dropped-messages check.
func (s *rsvpteTxState) droppedMessageFindings() []rpc.DoctorCheckDiagnostic {
	s.mu.Lock()
	running := s.eng
	s.mu.Unlock()
	// refuse-by-default: guards runRSVPTEEngine -- with no engine RSVP-TE receives no message, so it dropped none
	if running == nil {
		return nil
	}
	return running.drops.findings(time.Now())
}

func (s *rsvpteTxState) attachEngine(e *engine, fib *busFIB) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.eng = e
	s.labelFIB = fib
}

// installAttachedEngine attaches e under s.mu, syncs it with the latest
// activeCfg (preserving boundCfg.RouterID as restart-class), and reconciles
// configured tunnels before releasing s.mu so a concurrent tx.apply() during
// openTransport cannot leave e.cfg() stale.
func (s *rsvpteTxState) installAttachedEngine(e *engine, fib *busFIB, boundCfg rsvpteConfig) {
	s.mu.Lock()
	defer s.mu.Unlock()
	active := s.activeCfg
	if active.RouterID.IsValid() && active.RouterID != boundCfg.RouterID {
		s.log.Warn("rsvp-te: router-id change requires a restart; keeping the running router-id",
			"code", codeDoctorRSVPTERouterIDRestart,
			"running", boundCfg.RouterID, "configured", active.RouterID,
			"fix", "ze request restart")
	}
	e.setConfig(active)
	s.eng = e
	s.labelFIB = fib
	effective := e.cfg()
	s.configuredTunnels = reconcileTunnels(s.log, s.lspTable, effective, s.eng, s.configuredTunnels)
}

func (s *rsvpteTxState) detachEngine() *engine {
	s.mu.Lock()
	defer s.mu.Unlock()
	running := s.eng
	s.eng = nil
	return running
}

func (s *rsvpteTxState) currentEngine() *engine {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.eng
}

func (s *rsvpteTxState) currentLabelFIB() *busFIB {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.labelFIB
}

func (s *rsvpteTxState) currentConfig() rsvpteConfig {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.activeCfg
}

func (s *rsvpteTxState) reconcileStarted() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.configuredTunnels = reconcileTunnels(s.log, s.lspTable, s.activeCfg, s.eng, s.configuredTunnels)
}

func runRSVPTEEngine(conn net.Conn) int {
	log := logger()
	log.Debug("rsvp-te engine starting")

	p := sdk.NewWithConn(Namespace, conn)
	defer func() { _ = p.Close() }()

	lspTable := newLSPTable()
	admission := newAdmissionController()
	tx := newRSVPTETxState(log, lspTable, admission)

	var workers sync.WaitGroup
	var workersMu sync.Mutex
	var stopWorkers context.CancelFunc
	// issues carries the engine's events to the daemon's report bus. It stops
	// after the engine that reports through it, and before p closes.
	var issues *issuequeue.Queue
	var activated bool
	defer func() {
		workersMu.Lock()
		stop := stopWorkers
		queue := issues
		workersMu.Unlock()
		if stop != nil {
			stop()
		}
		workers.Wait()
		if running := tx.detachEngine(); running != nil {
			running.shutdown()
		}
		if queue != nil {
			queue.Stop()
		}
	}()

	p.OnConfigVerify(tx.verify)
	p.OnConfigure(tx.configure)
	// OnConfigApply is the reload-pipeline commit step (OnConfigure does not fire
	// on reload). Adopt the verified pending config, reconcile the interface set so a
	// removed interface stops being accounted, and reconcile the tunnel set so an
	// added tunnel signals, a changed ERO reroutes (make-before-break), and a removed
	// tunnel is torn down -- all without restarting the engine.
	p.OnConfigApply(func(_ []sdk.ConfigDiffSection) error { return tx.apply() })
	p.OnConfigRollback(func(_ string) error { return tx.rollback() })

	p.OnStarted(func(_ context.Context) error {
		cfg := tx.currentConfig()
		// With several interfaces, admission maps each LSP to a link by matching
		// the neighbor against the interfaces' configured `address` prefixes. Warn
		// once at startup for any multi-interface config that omits prefixes,
		// since those interfaces cannot be resolved and their LSPs go unaccounted.
		if len(cfg.Interfaces) > 1 {
			missing := 0
			for _, ic := range cfg.Interfaces {
				if !ic.Prefix.IsValid() {
					missing++
				}
			}
			if missing > 0 {
				log.Warn("rsvp-te: multi-interface admission needs an `address` prefix per interface to map LSPs to links; interfaces without one are not admission-enforced",
					"interfaces", len(cfg.Interfaces), "without-address", missing)
			}
		}
		return nil
	})

	// OnRoutingActivate opens the raw IP protocol 46 transport, attaches the
	// signaling engine and FIB, starts the refresh/cleanup workers, and signals
	// configured LSPs in ascending rib/distance order.
	p.OnRoutingActivate(func(ctx context.Context) error {
		workersMu.Lock()
		if activated {
			workersMu.Unlock()
			return nil
		}
		cfg := tx.currentConfig()
		if !cfg.RouterID.IsValid() {
			activated = true
			workersMu.Unlock()
			log.Warn("rsvp-te: no router-id configured, engine idle")
			return nil
		}
		runCtx := ctx
		var cancelWorkers context.CancelFunc
		ctx, cancelWorkers = context.WithCancel(ctx) //nolint:gosec // the deferred cleanup at the top of this function calls stopWorkers
		stopWorkers = cancelWorkers
		issues = issuequeue.Start(p)
		reports := issues
		activated = true
		workersMu.Unlock()

		act := &rsvpteActivation{
			runCtx:    runCtx,
			ctx:       ctx,
			plugin:    p,
			bus:       getEventBus(),
			tx:        tx,
			lspTable:  lspTable,
			admission: admission,
			reports:   reports,
			workers:   &workers,
			log:       log,
		}
		activateRSVPTE(act, nil, 0)

		workers.Go(func() { runRefreshLoop(ctx, log, lspTable, cfg, tx.currentEngine) })

		workers.Go(func() { runCleanupLoop(ctx, log, lspTable, cfg, tx.currentEngine) })

		return nil
	})

	p.OnExecuteCommand(func(_, command string, _ []string, _ string, _ []sdk.PipeOperation) (string, any, error) {
		switch command {
		case cmdShowLSP:
			return cmdDone, showSessions(lspTable), nil
		case cmdShowInterface:
			return cmdDone, showInterfaces(admission), nil
		case cmdShowTunnel:
			return cmdDone, showTunnels(lspTable), nil
		case cmdShowFastReroute:
			return cmdDone, showFastReroute(lspTable), nil
		default:
			return "error", "", fmt.Errorf("unknown command: %s", command)
		}
	})

	// The rsvp-te-label-entries check reads the record RSVP-TE's own process
	// holds, so it is answered here, internal and forked alike. With no
	// engine (signaling disabled, or not started) RSVP-TE installed no entry,
	// so it has nothing to report.
	p.OnDoctorCheck(func(name string) ([]rpc.DoctorCheckDiagnostic, error) {
		switch name {
		case labelEntriesCheckName:
			fib := tx.currentLabelFIB()
			if fib == nil {
				return nil, nil
			}
			return fib.labelDoctorFindings(), nil
		case routerIDRestartCheckName:
			return tx.routerIDDoctorFindings(), nil
		case droppedMessagesCheckName:
			return tx.droppedMessageFindings(), nil
		default:
			return nil, fmt.Errorf("unknown rsvp-te doctor check %s", name)
		}
	})

	ctx, cancel := sdk.SignalContext()
	defer cancel()
	err := p.Run(ctx, sdkRegistration())
	if err != nil {
		log.Error("rsvp-te engine failed", "error", err)
		return 1
	}

	return 0
}

func sdkRegistration() *sdk.Registration {
	return &sdk.Registration{
		WantsConfig:        []string{Namespace},
		RoutingDistanceKey: Namespace,
		VerifyBudget:       1,
		ApplyBudget:        1,
		Commands:           commandDecls(),
		Sends:              rsvpteSends(),
		DoctorChecks:       []rpc.DoctorCheckDecl{labelEntriesCheckDecl, routerIDRestartCheckDecl, droppedMessagesCheckDecl},
	}
}

const defaultTransportRetryInterval = 500 * time.Millisecond

type rsvpteActivation struct {
	runCtx    context.Context
	ctx       context.Context
	plugin    *sdk.Plugin
	bus       ze.EventBus
	tx        *rsvpteTxState
	lspTable  *lspTable
	admission *admissionController
	reports   *issuequeue.Queue
	workers   *sync.WaitGroup
	log       *slog.Logger
}

// activateRSVPTE opens the raw IP transport for the configured router-id and
// attaches the signaling engine. When binding fails with syscall.EADDRNOTAVAIL
// (for example, before VPP lcp-sync copies router-id onto the Linux TAP), it
// retries in one worker woken by interface address/up events and a bounded ticker.
func activateRSVPTE(
	act *rsvpteActivation,
	openTransport func(netip.Addr) (Transport, error),
	retryInterval time.Duration,
) {
	if openTransport == nil {
		openTransport = newTransport
	}
	if retryInterval <= 0 {
		retryInterval = defaultTransportRetryInterval
	}
	cfg := act.tx.currentConfig()
	t, err := openTransport(cfg.RouterID)
	if err == nil {
		attachRSVPTEEngine(act, t, cfg)
		return
	}
	if errors.Is(err, syscall.EADDRNOTAVAIL) {
		act.log.Info("rsvp-te: router-id address not yet assigned, retrying raw IP transport",
			"router-id", cfg.RouterID, "error", err)
		wakeCh, cleanupSubs := subscribeTransportWake(act.bus)
		act.workers.Go(func() {
			retryTransportUntilAvailable(act, openTransport, retryInterval, wakeCh, cleanupSubs)
		})
		return
	}
	act.log.Warn("rsvp-te: raw IP transport unavailable, signaling disabled",
		"code", codeDoctorRSVPTERawsockUnavailable, "error", err)
	act.tx.reconcileStarted()
}

func subscribeTransportWake(eb ze.EventBus) (<-chan struct{}, func()) {
	wakeCh := make(chan struct{}, 1)
	if eb == nil {
		return wakeCh, func() {}
	}
	wake := func(any) {
		select {
		case wakeCh <- struct{}{}:
		default:
		}
	}
	unsubAddr := eb.Subscribe(ifaceevents.Namespace, ifaceevents.EventAddrAdded, wake)
	unsubUp := eb.Subscribe(ifaceevents.Namespace, ifaceevents.EventUp, wake)
	var once sync.Once
	cleanup := func() {
		once.Do(func() {
			unsubAddr()
			unsubUp()
		})
	}
	return wakeCh, cleanup
}

// attachRSVPTEEngine constructs the FIB bridge and signaling engine for an open
// transport, syncs and reconciles state under tx.mu, subscribes replay and
// link-down handlers, and starts packet serving.
func attachRSVPTEEngine(act *rsvpteActivation, t Transport, boundCfg rsvpteConfig) {
	loc := locrib.Default()
	var remote routeSink
	if loc == nil && act.plugin != nil {
		// Forked subprocess: locrib.Default() is nil; ship table-0 ingress LSPs
		// to the engine over route-install RPC bound to the plugin's run context
		// so stopping unblocks in-flight RPCs.
		remote = routeinstall.New(act.runCtx, act.plugin)
	}
	fib := &busFIB{bus: act.bus, loc: loc, remote: remote}
	e := newEngine(t, act.lspTable, act.admission, fib, boundCfg, act.log)
	e.peers.fresh = localAddressesFresh
	e.drops.issues = act.reports
	e.startPeerIdentity(act.ctx)
	act.tx.installAttachedEngine(e, fib, boundCfg)

	if act.bus != nil {
		// A label writer that opens after this point (VPP connects late, or
		// reconnects with an empty FIB) asks for every entry RSVP-TE has
		// installed; the answer is tagged so only that writer takes it.
		unsubReplay := mplsfibevents.ReplayRequest.Subscribe(act.bus, func(req *replay.Request) {
			if err := fib.replay(req); err != nil {
				act.log.Warn("rsvp-te: the forwarding writer that asked for RSVP-TE's label entries did not install them all, so traffic on those LSPs is not forwarded; run `ze show doctor` to see which entries and why",
					"error", err, "code", mplsfibevents.CodeDoctorNoWriter)
			}
		})
		act.workers.Go(func() {
			<-act.ctx.Done()
			unsubReplay()
		})

		// React to interface-down events: repair an LSP over a usable bypass,
		// otherwise tear it down and report a PathErr toward the head-end. The
		// EventBus handler MUST NOT block (pkg/ze/eventbus.go), so it only
		// enqueues the interface name; a worker does the raw-socket sends and
		// FIB mutation.
		linkDownCh := make(chan string, 16)
		act.workers.Go(func() {
			for {
				select {
				case <-act.ctx.Done():
					return
				case name := <-linkDownCh:
					e.handleLinkDown(name)
				}
			}
		})
		unsubDown := act.bus.Subscribe(ifaceevents.Namespace, ifaceevents.EventDown, events.AsString(func(data string) {
			var ev struct {
				Name string `json:"name"`
			}
			if err := json.Unmarshal([]byte(data), &ev); err == nil && ev.Name != "" {
				select {
				case linkDownCh <- ev.Name:
				default: // worker backed up; drop (a later event re-triggers)
				}
			}
		}))
		act.workers.Go(func() {
			<-act.ctx.Done()
			unsubDown()
		})
	}

	act.workers.Go(func() { e.run(act.ctx) })
}

// retryTransportUntilAvailable waits on interface address/up notifications and
// retryInterval ticks until openTransport succeeds, returns a non-EADDRNOTAVAIL
// error, or act.ctx is canceled. Bounded by act.ctx.Done(), attachment, or any
// non-EADDRNOTAVAIL error.
func retryTransportUntilAvailable(
	act *rsvpteActivation,
	openTransport func(netip.Addr) (Transport, error),
	retryInterval time.Duration,
	wakeCh <-chan struct{},
	cleanupSubs func(),
) {
	if cleanupSubs != nil {
		defer cleanupSubs()
	}
	ticker := time.NewTicker(retryInterval)
	defer ticker.Stop()

	for {
		select {
		case <-act.ctx.Done():
			return
		case <-wakeCh:
		case <-ticker.C:
		}
		if act.ctx.Err() != nil {
			return
		}
		cfg := act.tx.currentConfig()
		if !cfg.RouterID.IsValid() {
			continue
		}
		t, err := openTransport(cfg.RouterID)
		if err == nil {
			if act.ctx.Err() != nil {
				if closeErr := t.Close(); closeErr != nil {
					act.log.Warn("rsvp-te: transport close on shutdown",
						"code", codeDoctorRSVPTERawsockUnavailable, "error", closeErr)
				}
				return
			}
			attachRSVPTEEngine(act, t, cfg)
			act.log.Info("rsvp-te: raw IP transport opened, signaling enabled", "router-id", cfg.RouterID)
			return
		}
		if !errors.Is(err, syscall.EADDRNOTAVAIL) {
			act.log.Warn("rsvp-te: raw IP transport unavailable, signaling disabled",
				"code", codeDoctorRSVPTERawsockUnavailable, "error", err)
			act.tx.reconcileStarted()
			return
		}
	}
}

func addrToUint32(addr netip.Addr) uint32 {
	b := addr.As4()
	return uint32(b[0])<<24 | uint32(b[1])<<16 | uint32(b[2])<<8 | uint32(b[3])
}

// tunnelKey supplies the initial LSP key and the stable configured-set key.
// Reoptimization changes LSPID only; reconciliation matches every generation
// against the remaining SESSION and sender fields.
func tunnelKey(tc tunnelConfig, routerID netip.Addr) lspKey {
	return lspKey{
		TunnelEndpoint: tc.Destination,
		TunnelID:       tc.TunnelID,
		ExtTunnelID:    addrToUint32(routerID),
		SenderAddr:     routerID,
		LSPID:          1,
	}
}

// reconcileTunnels brings the live LSP set in line with cfg's tunnels: it sets up
// (or, for a changed ERO on an up LSP, reroutes) every configured tunnel and tears
// down every ingress generation of any tunnel removed since prev. It returns the
// new configured-key set. eng may be nil (no transport): setup records intent
// only and teardown is skipped, since there is no signaled LSP to remove.
func reconcileTunnels(log *slog.Logger, lspTable *lspTable, cfg rsvpteConfig, eng *engine, prev map[lspKey]bool) map[lspKey]bool {
	// Tunnel and bypass keys derive from the router-id (addrToUint32 -> As4), which
	// panics on the zero Addr. Without a router-id the engine is idle and nothing
	// can be keyed/signaled. OnRoutingActivate guards this before calling us, but
	// OnConfigApply (reload) does not, so guard here to cover every caller.
	if !cfg.RouterID.IsValid() {
		if len(cfg.Tunnels) == 0 {
			if len(cfg.Bypasses) == 0 {
				if len(prev) > 0 {
					for key := range prev {
						lspTable.Remove(key)
					}
					return nil
				}
			}
		}
		return prev
	}
	if eng != nil {
		// Serialize generation selection/removal with RESV completion and
		// link-failure reoptimization, which also hold control.
		eng.control.Lock()
		defer eng.control.Unlock()
	}
	next := make(map[lspKey]bool, len(cfg.Tunnels)+len(cfg.Bypasses))
	for _, tc := range cfg.Tunnels {
		setupTunnel(log, lspTable, tc, cfg, eng)
		next[tunnelKey(tc, cfg.RouterID)] = true
	}
	// RFC 4090 Section 3.2: signal configured facility-backup bypass LSPs alongside
	// protected tunnels so a PLR has a ready bypass to redirect onto on a failure.
	for _, bc := range cfg.Bypasses {
		setupBypass(log, lspTable, bc, cfg, eng)
		next[bypassKey(bc, cfg.RouterID)] = true
	}
	lsps := lspTable.All()
	// Retire protected senders before bypasses they may still use.
	for pass := range 2 {
		for _, lsp := range lsps {
			lsp.mu.Lock()
			role, isBypass := lsp.Role, lsp.IsBypass
			lsp.mu.Unlock()
			if role != RoleIngress || isBypass != (pass == 1) {
				continue
			}
			key := lsp.Key
			key.LSPID = 1 // configured-set identity, independent of generation
			if prev[key] && !next[key] {
				if eng != nil {
					eng.teardownLSP(lsp.Key)
				} else {
					lspTable.Remove(lsp.Key)
				}
				log.Info("rsvp-te: tunnel generation removed from config",
					"lsp", lsp.Key.String())
			}
		}
	}
	updateFRRGauges(lspTable)
	return next
}

// reconcileInterfaces brings admission accounting in line with cfg's interfaces: it
// updates the limits of every configured interface and drops the admission state of
// any interface removed since prev. It returns the new configured-name set.
//
// Without the removal half an interface taken out of the config keeps being serviced:
// `show rsvp-te interface` still lists it, and its reserved bandwidth still counts
// against a link ze no longer accounts for. setInterface stays read-modify-write, so
// an interface that survives the reload keeps its live reservations.
func reconcileInterfaces(log *slog.Logger, admission *admissionController, cfg rsvpteConfig, prev map[string]bool) map[string]bool {
	next := make(map[string]bool, len(cfg.Interfaces))
	for _, ic := range cfg.Interfaces {
		admission.setInterface(ic.Name, float64(ic.MaxBW), float64(ic.MaxReservableBW))
		next[ic.Name] = true
	}
	for name := range prev {
		if next[name] {
			continue
		}
		dropped := admission.removeInterface(name)
		log.Info("rsvp-te: interface removed from config, admission state dropped",
			"iface", name, "sessions", dropped)
	}
	return next
}

func setupTunnel(log *slog.Logger, lspTable *lspTable, tc tunnelConfig, cfg rsvpteConfig, eng *engine) {
	extID := addrToUint32(cfg.RouterID)
	key := tunnelKey(tc, cfg.RouterID)

	// A completed reroute has removed generation 1. Use the latest live
	// generation, including a pending replacement, rather than recreating it.
	var lsp *LSP
	for _, candidate := range lspTable.All() {
		configured := candidate.Key
		configured.LSPID = key.LSPID
		if configured != key {
			continue
		}
		candidate.mu.Lock()
		ingress := candidate.Role == RoleIngress && !candidate.IsBypass
		candidate.mu.Unlock()
		if ingress && (lsp == nil || candidate.CreatedAt.After(lsp.CreatedAt)) {
			lsp = candidate
		}
	}
	if lsp == nil {
		lsp, _ = lspTable.GetOrCreate(key)
	}
	key = lsp.Key
	lsp.mu.Lock()
	signaled := lsp.PSB != nil && (lsp.State == LSPStateUp || lsp.State == LSPStatePathSent)
	pendingWire := signaled && lsp.PSB.pendingWirePath
	changed := signaled && !eroEqual(lsp.PSB.ERO, tc.ERO)
	lsp.mu.Unlock()
	if signaled && !pendingWire {
		if changed && eng != nil {
			if _, ok := eng.reroute(key, tc.ERO); ok {
				log.Info("rsvp-te: tunnel reroute (make-before-break) started", "name", tc.Name, "dest", tc.Destination)
			}
		}
		return
	}

	lsp.mu.Lock()
	lsp.Role = RoleIngress
	lsp.Bandwidth = tc.Bandwidth
	lsp.SetupPriority = tc.SetupPriority
	lsp.HoldPriority = tc.HoldPriority
	lsp.PSB = &pathStateBlock{
		Session: sessionIPv4{
			TunnelEndpoint: tc.Destination,
			TunnelID:       tc.TunnelID,
			ExtTunnelID:    extID,
		},
		SenderTemplate: senderTemplateIPv4{
			SenderAddr: cfg.RouterID,
			LSPID:      key.LSPID,
		},
		ERO:         tc.ERO,
		RRO:         []rroEntry{{Type: RROSubIPv4, Address: cfg.RouterID}},
		RecordRoute: true,
		SenderTSpec: FlowSpec{
			TokenRate:      float32(tc.Bandwidth / 8),
			TokenBucket:    float32(tc.Bandwidth / 8),
			PeakRate:       float32(tc.Bandwidth / 8),
			MinPolicedUnit: 20,
			MaxPacketSize:  65535,
		},
		LabelRequest:    labelRequest{L3PID: 0x0800},
		RefreshPeriod:   cfg.RefreshPeriod,
		LastRefresh:     time.Now(),
		pendingWirePath: eng == nil,
	}
	// RFC 4090: when the tunnel requests fast-reroute, the head-end PATH carries
	// SESSION_ATTRIBUTE (protection-desired flags) and FAST_REROUTE so transit
	// PLRs arm a backup.
	if tc.FastReroute != nil {
		lsp.PSB.Protection = tc.FastReroute.protection(tc)
	}
	lsp.setState(LSPStatePathSent)
	lsp.mu.Unlock()

	// Send the PATH toward the egress. Without a transport (eng nil) the LSP
	// stays in path-sent as local intent only until an engine attaches.
	if eng != nil {
		if err := eng.sendPath(lsp); err != nil {
			log.Warn("rsvp-te: initial PATH send failed", "name", tc.Name, "dest", tc.Destination, "error", err)
		}
	} else if !pendingWire {
		if m := rsvpteMetricsPtr.Load(); m != nil {
			m.pathMsgSent.Inc()
		}
	}

	log.Info("rsvp-te: tunnel configured", "name", tc.Name, "dest", tc.Destination, fieldTunnelID, tc.TunnelID)
}

// setupBypass signals a configured facility-backup bypass LSP (RFC 4090 Section
// 3.2): an ordinary ingress LSP from this PLR to the bypass merge point along the
// configured ERO. It mirrors setupTunnel but marks the LSP as a bypass so it is
// not treated as a protected tunnel, and reserves no bandwidth of its own (the
// protected LSPs already account theirs). Without a transport (eng nil) the LSP
// stays in path-sent as local intent only.
func setupBypass(log *slog.Logger, lspTable *lspTable, bc bypassConfig, cfg rsvpteConfig, eng *engine) {
	if !bc.MergePoint.IsValid() {
		return
	}
	key := bypassKey(bc, cfg.RouterID)
	lsp, existed := lspTable.GetOrCreate(key)
	if existed && lsp.State == LSPStateUp {
		return
	}

	lsp.mu.Lock()
	lsp.Role = RoleIngress
	lsp.IsBypass = true
	lsp.PSB = &pathStateBlock{
		Session:        bypassSession(bc, key),
		SenderTemplate: senderTemplateIPv4{SenderAddr: cfg.RouterID, LSPID: 1},
		ERO:            bc.ERO,
		RRO:            []rroEntry{{Type: RROSubIPv4, Address: cfg.RouterID}},
		RecordRoute:    true,
		SenderTSpec: FlowSpec{
			MinPolicedUnit: 20,
			MaxPacketSize:  65535,
		},
		LabelRequest:    labelRequest{L3PID: 0x0800},
		SessionAttr:     bypassSessionAttr(bc.Name),
		RefreshPeriod:   cfg.RefreshPeriod,
		LastRefresh:     time.Now(),
		pendingWirePath: eng == nil,
	}
	lsp.setState(LSPStatePathSent)
	lsp.mu.Unlock()

	if eng != nil {
		if err := eng.sendPath(lsp); err != nil {
			log.Warn("rsvp-te: bypass PATH send failed", "name", bc.Name, "merge-point", bc.MergePoint, "error", err)
		}
	}
	log.Info("rsvp-te: bypass configured", "name", bc.Name, "merge-point", bc.MergePoint, "node-protection", bc.NodeProtection)
}

// bypassSession answers the SESSION object a bypass LSP's PATH carries.
//
// RFC 4090 Section 6.2: "For bypass tunnels (Section 7), the destination MUST
// be the address of the MP." The tunnel endpoint is therefore the merge point,
// so the bypass terminates where the protected LSP rejoins its path. It is a
// function of its own so a break of the endpoint reaches the bypass SESSION
// alone, not the rest of the path state.
func bypassSession(bc bypassConfig, key lspKey) sessionIPv4 {
	return sessionIPv4{
		TunnelEndpoint: bc.MergePoint,
		TunnelID:       key.TunnelID,
		ExtTunnelID:    key.ExtTunnelID,
	}
}

// bypassSessionAttr encodes the SESSION_ATTRIBUTE a bypass LSP's PATH carries:
// C-Type 7, the priorities an ordinary tunnel defaults to, no flag set, and the
// configured bypass name. The protection flags stay clear because the bypass
// is the protection; nothing protects it in turn. Owner decision 2026-10-09:
// freeRtr refuses a PATH without the object, and the PATH grammar of RFC 3209
// Section 3.1 permits it ("[ <SESSION_ATTRIBUTE> ]"), so a freeRtr merge point
// accepts the bypass only when it is present.
func bypassSessionAttr(name string) []byte {
	buf := make([]byte, maxSessionAttrLen)
	// RFC 3209 Section 4.7.1: "The priority of the session with respect to
	// taking resources, in the range of 0 to 7." and "Session Name: A null
	// padded string of characters."
	n := encodeSessionAttr(buf, sessionAttribute{
		SetupPrio: defaultLSPPriority,
		HoldPrio:  defaultLSPPriority,
		Name:      name,
	})
	return buf[:n]
}

// eroEqual reports whether two explicit routes are identical (same hops in the
// same order). Used to detect a configured path change that warrants a reroute.
func eroEqual(a, b []eroHop) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].Loose != b[i].Loose || a[i].Address != b[i].Address {
			return false
		}
	}
	return true
}

// liveConfig returns the configuration this tick must run against: the engine's,
// which OnConfigApply swaps on every reload, so a committed refresh-period reaches
// the loops without a restart. Without an engine there is no transport, nothing is
// signaled and no neighbor depends on the cadence, so the launch-time config stands.
func liveConfig(cfg rsvpteConfig, eng *engine) rsvpteConfig {
	if eng == nil {
		return cfg
	}
	return eng.cfg()
}

// adoptedRefreshPeriod reports the refresh period in force after a reload and
// whether it changed. An unchanged period MUST report false: time.Ticker.Reset
// restarts the interval, so resetting on every tick would push the next refresh
// one full period further out each time a commit landed, and a neighbor whose
// cleanup timeout is K times the period would delete the reservation
// (RFC 2205 Section 2.3). A configured period outside the YANG range keeps the
// running one, because Reset panics on a non-positive duration.
func adoptedRefreshPeriod(current, configured time.Duration) (time.Duration, bool) {
	if configured <= 0 || configured > maxRefreshPeriod {
		return current, false
	}
	if configured == current {
		return current, false
	}
	return configured, true
}

// refreshTick is one iteration of the refresh loop: re-send the soft-state
// refreshes, then report the refresh period in force for the next tick and whether
// it changed. It refreshes BEFORE it re-periods, so a commit that lengthens the
// period still puts one message on the wire at the old, shorter cadence. That
// message carries the new period in its TIME_VALUES, and the neighbor recomputes its
// cleanup timeout from it before the old one expires (RFC 2205 Section 3.7: "The
// recipient node uses this R to determine the lifetime L of the stored state created
// or refreshed by the message").
func refreshTick(log *slog.Logger, lspTable *lspTable, cfg rsvpteConfig, eng *engine, period time.Duration) (time.Duration, bool) {
	refreshPaths(log, lspTable, eng)
	return adoptedRefreshPeriod(period, liveConfig(cfg, eng).RefreshPeriod)
}

// runRefreshLoop re-sends PATH and RESV on the configured cadence and adopts a
// reloaded refresh-period at the next tick. Reading getEngine per tick lets
// refreshes pick up a late-attached engine instead of pinning nil.
func runRefreshLoop(ctx context.Context, log *slog.Logger, lspTable *lspTable, cfg rsvpteConfig, getEngine func() *engine) {
	period := cfg.RefreshPeriod
	if period <= 0 || period > maxRefreshPeriod {
		period = DefaultRefreshPeriod
	}
	ticker := time.NewTicker(period)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			var eng *engine
			if getEngine != nil {
				eng = getEngine()
			}
			next, changed := refreshTick(log, lspTable, cfg, eng, period)
			if changed {
				period = next
				ticker.Reset(period)
				log.Info("rsvp-te: refresh period reloaded", "period", period)
			}
		}
	}
}

// refreshPaths maintains RFC 2205 soft-state on every refresh tick: ingress LSPs
// re-send PATH downstream, while egress and transit LSPs re-send RESV upstream so
// the reservation does not expire if no fresh PATH/RESV arrives. When no
// transport is available (eng nil) it only stamps the PSB so local state stays
// consistent.
func refreshPaths(log *slog.Logger, lspTable *lspTable, eng *engine) {
	if eng != nil {
		// Keep the snapshot and sends before any concurrent withdrawal.
		eng.control.Lock()
		defer eng.control.Unlock()
	}
	for _, lsp := range lspTable.All() {
		// Decide eligibility and stamp the refresh under the LSP lock, then
		// release it before sendPath/sendResv (which take the same lock).
		lsp.mu.Lock()
		if lsp.PSB == nil || lsp.State == LSPStateDown {
			lsp.mu.Unlock()
			continue
		}
		isIngress := lsp.Role == RoleIngress
		hasRSB := lsp.RSB != nil
		refreshDownstream := !isIngress && (lsp.ProtectionInUse || len(lsp.MergedPaths) > 0 && lsp.Role == RoleTransit)
		// Only the PATH originator (ingress) refreshes its own PSB soft-state
		// here. A transit/egress PSB is refreshed by the incoming PATH it relays
		// (RFC 2205 Section 3.4); stamping it locally would stop the cleanup loop
		// from ever expiring the LSP once the upstream stops refreshing PATH,
		// leaking the reservation and FIB state.
		if isIngress {
			lsp.PSB.LastRefresh = time.Now()
			// The PSB carries the period this node advertises for its own state
			// (build.go buildPath writes it into TIME_VALUES), so a reloaded
			// refresh-period has to reach it here. Left at the value stamped when the
			// LSP was signaled, an up tunnel would keep telling its neighbors one
			// period while runRefreshLoop refreshed at another, and the neighbor's
			// cleanup timeout would be derived from a period ze no longer keeps.
			if eng != nil {
				if period := eng.cfg().RefreshPeriod; period > 0 {
					lsp.PSB.RefreshPeriod = period
				}
			}
		}
		lsp.mu.Unlock()

		// RFC 4090 Sections 6.4.3 and 7.1.1 require the PLR and MP to
		// refresh downstream even while the failed branch sends nothing.
		// Do not stamp the received PSB: upstream silence must still expire it.
		if eng != nil && refreshDownstream {
			if err := eng.sendPath(lsp); err != nil {
				log.Warn("rsvp-te: backup PATH refresh send failed", "lsp", lsp.Key.String(), "error", err)
			}
		}
		switch {
		case eng != nil && isIngress:
			if err := eng.sendPath(lsp); err != nil {
				log.Warn("rsvp-te: PATH refresh send failed", "lsp", lsp.Key.String(), "error", err)
			}
		case eng != nil && hasRSB:
			// Egress/transit: re-send RESV upstream (RFC 2205 Section 3.7).
			if err := eng.sendResv(lsp); err != nil {
				log.Warn("rsvp-te: RESV refresh send failed", "lsp", lsp.Key.String(), "error", err)
			}
		default:
			log.Debug("rsvp-te: refresh", "lsp", lsp.Key.String())
		}
	}
	updateFRRGauges(lspTable)
}

// cleanupTick is one iteration of the cleanup loop: expire every LSP whose PATH
// state has outlived the live refresh multiplier, withdraw every received
// reservation that no RESV refreshed in that time, then report the refresh period in
// force for the next tick and whether it changed. The multiplier is read live, so a
// reloaded refresh-multiplier takes effect here rather than staying at the value the
// loop started with.
func cleanupTick(log *slog.Logger, lspTable *lspTable, cfg rsvpteConfig, eng *engine, now time.Time, period time.Duration) (time.Duration, bool) {
	if eng != nil {
		eng.control.Lock()
		defer eng.control.Unlock()
	}
	live := liveConfig(cfg, eng)
	expired := lspTable.expiredPSBs(now, live.RefreshMultiplier)
	for _, key := range expired {
		// Soft-state expiry must release the same state a teardown does:
		// admission bandwidth, FIB entries, label, and the lsp-down event.
		// tearLSPLocal does all of that (and the table Remove); without it
		// an expired LSP leaks its reservation and kernel MPLS entry.
		if eng != nil {
			eng.tearLSPLocal(key)
		} else if lsp := lspTable.Remove(key); lsp != nil {
			lsp.mu.Lock()
			inLabel := lsp.InLabel
			lsp.mu.Unlock()
			lspTable.releaseLabel(inLabel)
			emitLSPDown(log, lsp, lspTable.Len())
		}
		log.Info("rsvp-te: LSP expired", "lsp", key.String())
	}
	// Only the engine installs RESV state, so without one there is none to expire.
	if eng != nil {
		for _, lsp := range lspTable.expiredRSBs(now, live.RefreshMultiplier) {
			// RFC 2205 Section 3.1.6: "ResvTear messages are initiated explicitly by
			// receivers or by any node in which reservation state has timed out, and
			// they travel upstream towards all matching senders."
			eng.removeReservation(lsp, nil)
			log.Info("rsvp-te: reservation expired", "lsp", lsp.Key.String())
		}
	}
	return adoptedRefreshPeriod(period, live.RefreshPeriod)
}

// runCleanupLoop expires soft state whose refreshes stopped arriving, and adopts a
// reloaded refresh-period and refresh-multiplier at the next tick. Reading
// getEngine per tick lets cleanup pick up a late-attached engine instead of pinning nil.
func runCleanupLoop(ctx context.Context, log *slog.Logger, lspTable *lspTable, cfg rsvpteConfig, getEngine func() *engine) {
	period := cfg.RefreshPeriod
	if period <= 0 || period > maxRefreshPeriod {
		period = DefaultRefreshPeriod
	}
	ticker := time.NewTicker(period)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			var eng *engine
			if getEngine != nil {
				eng = getEngine()
			}
			next, changed := cleanupTick(log, lspTable, cfg, eng, time.Now(), period)
			if changed {
				period = next
				ticker.Reset(period)
				log.Info("rsvp-te: refresh period reloaded", "period", period)
			}
		}
	}
}

// emitLSPUp publishes an lsp-up event and updates metrics. activeCount is the
// current number of LSPs in the table so the lspsActive gauge reflects the live
// count (not, as a prior bug had it, the tunnel ID).
func emitLSPUp(log *slog.Logger, lsp *LSP, activeCount int) {
	eb := getEventBus()
	if eb == nil {
		return
	}
	lsp.mu.Lock()
	bandwidth := lsp.Bandwidth
	lsp.mu.Unlock()
	evt := &lSPEvent{
		TunnelEndpoint: lsp.Key.TunnelEndpoint.String(),
		TunnelID:       lsp.Key.TunnelID,
		LSPID:          lsp.Key.LSPID,
		Bandwidth:      bandwidth,
		State:          "up",
	}
	if _, err := LSPUp.Emit(eb, evt); err != nil {
		log.Warn("rsvp-te: lsp-up emit failed", "error", err)
	}
	if m := rsvpteMetricsPtr.Load(); m != nil {
		m.lspsActive.Set(float64(activeCount))
		m.lspsTotal.Inc()
	}
}

// emitLSPDown publishes an lsp-down event and sets the lspsActive gauge to the
// post-removal table count.
func emitLSPDown(log *slog.Logger, lsp *LSP, activeCount int) {
	eb := getEventBus()
	if eb == nil {
		return
	}
	lsp.mu.Lock()
	bandwidth := lsp.Bandwidth
	lsp.mu.Unlock()
	evt := &lSPEvent{
		TunnelEndpoint: lsp.Key.TunnelEndpoint.String(),
		TunnelID:       lsp.Key.TunnelID,
		LSPID:          lsp.Key.LSPID,
		Bandwidth:      bandwidth,
		State:          "down",
	}
	if _, err := LSPDown.Emit(eb, evt); err != nil {
		log.Warn("rsvp-te: lsp-down emit failed", "error", err)
	}
	if m := rsvpteMetricsPtr.Load(); m != nil {
		m.lspsActive.Set(float64(activeCount))
	}
}

// The `show rsvp-te ...` data builders (showSessions/showInterfaces/showTunnels)
// live in show_data.go.

// commandDecls names the commands this plugin serves and states what each
// answer holds (pkg/plugin/rpc/types.go, CommandDecl).
//
// It has two readers and MUST stay one function. init() puts it on the
// registry.Registration, which anything linking the composition root reads
// without starting an engine, and the runner sends it in the Stage 1
// registration message, which a running daemon reads.
func commandDecls() []sdk.CommandDecl {
	return []sdk.CommandDecl{
		{
			Name:          cmdShowLSP,
			Shape:         rpc.AnswerTypeTable,
			Columns:       []string{fieldTunnelEndpoint, fieldTunnelID, fieldLSPID, "sender-address", fieldState, "role", fieldBandwidth, "in-label", "out-label", "ero", "rro"},
			AddressFields: []string{fieldTunnelEndpoint, "sender-address"},
		},
		{
			Name:    "show rsvp-te interface",
			Shape:   rpc.AnswerTypeTable,
			Columns: []string{"name", "available-bandwidth", "reserved-bandwidth", "max-reservable", fieldMaxBandwidth},
		},
		{
			Name:          "show rsvp-te tunnel",
			Shape:         rpc.AnswerTypeTable,
			Columns:       []string{fieldTunnelEndpoint, fieldTunnelID, fieldState, fieldBandwidth, "ero-hops"},
			AddressFields: []string{fieldTunnelEndpoint},
		},
		{
			Name:          "show rsvp-te fast-reroute",
			Shape:         rpc.AnswerTypeTable,
			Columns:       []string{fieldTunnelEndpoint, fieldTunnelID, fieldLSPID, "kind", fieldState, "mode", "node-protection", "protection-available", "protection-in-use", "bypass"},
			AddressFields: []string{fieldTunnelEndpoint},
		},
	}
}
