package mrt

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"math"
	"net"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/ze-software/ze/internal/component/plugin/registry"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/slogutil"
	mrtfmt "github.com/ze-software/ze/internal/mrt"
	mrtyang "github.com/ze-software/ze/internal/plugins/mrt/yang"
	"github.com/ze-software/ze/pkg/plugin/sdk"
	"github.com/ze-software/ze/pkg/ze"
)

const configRoot = "mrt"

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
		Name:        "mrt",
		Description: "MRT routing information export (RFC 6396)",
		Features:    "yang",
		YANG:        mrtyang.ZeMRTConf,
		ConfigRoots: []string{configRoot},
		RunEngine:   runEngine,
		Commands:    commandDecls(),
		ConfigureEngineLogger: func(loggerName string) {
			setLogger(slogutil.Logger(loggerName))
		},
		ConfigureEventBus: func(eb ze.EventBus) {
			setEventBus(eb)
		},
	}
	reg.CLIHandler = func(_ []string) int { return 1 }
	if err := registry.Register(reg); err != nil {
		panic("BUG: mrt: registration failed: " + err.Error())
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

func runEngine(conn net.Conn) int {
	log := loggerPtr.Load()
	log.Debug("mrt plugin starting")

	p := sdk.NewWithConn("mrt", conn)
	defer func() { _ = p.Close() }()

	configure := func(cfg *Config) error { //nolint:unparam // matches sdk callback signature pattern
		if prev := activeComp.Swap(nil); prev != nil {
			prev.Stop()
		}
		if cfg == nil || cfg.IsEmpty() {
			log.Debug("mrt: no configuration, plugin idle")
			return nil
		}
		comp := New(*cfg, log)
		comp.Start(getEventBus())
		activeComp.Store(comp)
		log.Info("mrt configured")
		return nil
	}

	parseSections := func(sections []sdk.ConfigSection) (*Config, error) {
		for _, s := range sections {
			if s.Root != configRoot {
				continue
			}
			cfg, err := ParseConfig(json.RawMessage(s.Data))
			if err != nil {
				return nil, fmt.Errorf("mrt config: %w", err)
			}
			return cfg, nil
		}
		return &Config{}, nil
	}

	var pendingCfg *Config

	p.OnConfigure(func(sections []sdk.ConfigSection) error {
		cfg, err := parseSections(sections)
		if err != nil {
			return err
		}
		return configure(cfg)
	})

	p.OnConfigVerify(func(sections []sdk.ConfigSection) error {
		cfg, err := parseSections(sections)
		if err != nil {
			return fmt.Errorf("mrt config verify: %w", err)
		}
		pendingCfg = cfg
		return nil
	})

	p.OnConfigApply(func(_ []sdk.ConfigDiffSection) error {
		cfg := pendingCfg
		pendingCfg = nil
		return configure(cfg)
	})

	p.OnConfigRollback(func(_ string) error {
		return nil
	})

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

// ParseConfig parses MRT config from JSON section data.
//
// The plugin server delivers a section wrapped in the config root, e.g.
// {"mrt":{"updates":{...}}} (BuildPluginConfigSections keys the body by root,
// as static/fib/etc. all unwrap). Unwrap the "mrt" key before decoding the
// body; a body that is already unwrapped (no "mrt" key) is decoded as-is.
func ParseConfig(data json.RawMessage) (*Config, error) {
	if wrapper := map[string]json.RawMessage{}; json.Unmarshal(data, &wrapper) == nil {
		if inner, ok := wrapper[configRoot]; ok {
			data = inner
		}
	}

	var raw struct {
		ExtendedTimestamp *bool    `json:"extended-timestamp"`
		PeerFilter        []string `json:"peer-filter"`
		Direction         string   `json:"direction"`
		Updates           *struct {
			File     string `json:"file"`
			Interval int    `json:"interval"`
		} `json:"updates"`
		All *struct {
			File     string `json:"file"`
			Interval int    `json:"interval"`
		} `json:"all"`
		Routes *struct {
			File     string          `json:"file"`
			Interval int             `json:"interval"`
			Geo      json.RawMessage `json:"geo"`
		} `json:"routes"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, err
	}

	cfg := &Config{}
	if raw.ExtendedTimestamp != nil {
		cfg.ExtendedTimestamp = *raw.ExtendedTimestamp
	}
	cfg.PeerFilter = raw.PeerFilter
	if raw.Direction != "" && raw.Direction != "both" {
		cfg.Direction = raw.Direction
	}
	if raw.Updates != nil {
		cfg.UpdatesPath = raw.Updates.File
		cfg.UpdatesInterval = time.Duration(raw.Updates.Interval) * time.Second
	}
	if raw.All != nil {
		cfg.AllPath = raw.All.File
		cfg.AllInterval = time.Duration(raw.All.Interval) * time.Second
	}
	if raw.Routes != nil {
		cfg.RoutesPath = raw.Routes.File
		cfg.RoutesInterval = time.Duration(raw.Routes.Interval) * time.Second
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
		{
			Name:      cmdDumpRIB,
			ShortHelp: "Write the current RIB to the MRT table dump file.",
		},
	}
}
