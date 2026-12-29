// Design: docs/architecture/api/commands.md -- structured show vpp operational status payload
// Related: register_show.go -- command, shape, column, and | telemetry alias registration
// Related: config.go -- canonical stat group order and StatsSettings defaults

package vpp

import (
	"slices"
	"sync"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
)

const (
	defaultVPPAPISocket         = DefaultAPISocket
	defaultVPPStatsSocket       = DefaultStatsSocket
	defaultVPPStatsPollInterval = uint16(30)

	statGroupStateOK           = "ok"
	statGroupStateError        = "error"
	statGroupStateDisabled     = "disabled"
	statGroupStatePending      = "pending"
	statGroupStateDisconnected = "disconnected"
	statGroupStateEmpty        = "empty"
)

// VPPStatusPayload is the structured operational response for `show vpp`
// (ze-vpp:show-vpp). Every JSON key is lowercase kebab-case so CLI, SSH, web,
// REST, gRPC, and MCP render identical payloads through ApplyPipes.
type VPPStatusPayload struct {
	plugin.DataMarker
	Enabled     bool               `json:"enabled"`
	StartMethod string             `json:"start-method"`
	Connected   bool               `json:"connected"`
	APISocket   string             `json:"api-socket"`
	Telemetry   VPPTelemetryStatus `json:"telemetry"`
}

// VPPTelemetryStatus describes VPP stats-segment telemetry connectivity,
// effective polling configuration, and per-group health rows.
type VPPTelemetryStatus struct {
	Connected       bool                 `json:"connected"`
	SocketPath      string               `json:"socket-path"`
	PollInterval    uint16               `json:"poll-interval"`
	PerNodeCounters bool                 `json:"per-node-counters"`
	Groups          []VPPStatGroupStatus `json:"groups"`
}

// VPPStatGroupStatus is one row in telemetry.groups, ordered canonically by
// allStatGroups. Empty strings for LastPoll and LastError are preserved (never
// omitempty) so table rendering and payload contract checks always see every
// declared column.
type VPPStatGroupStatus struct {
	Name      string `json:"name"`
	Enabled   bool   `json:"enabled"`
	State     string `json:"state"`
	LastPoll  string `json:"last-poll"`
	LastError string `json:"last-error"`
}

// telemetrySnapshotFn returns the live poller snapshot when a statsPoller is
// running. Safe for concurrent use.
type telemetrySnapshotFn func() (VPPTelemetryStatus, bool)

var (
	statusStateMu        sync.RWMutex
	activeVPPSettings    *VPPSettings
	activeTelemetrySnap  telemetrySnapshotFn
	activeTelemetryOwner any
)

// setActiveVPPSettings publishes an immutable copy of the active VPPSettings
// for `show vpp`. Safe for concurrent use.
func setActiveVPPSettings(s *VPPSettings) {
	var copied *VPPSettings
	if s != nil {
		clone := *s
		clone.Stats.Groups = slices.Clone(s.Stats.Groups)
		clone.startup = nil
		copied = &clone
	}
	statusStateMu.Lock()
	activeVPPSettings = copied
	statusStateMu.Unlock()
}

// getActiveVPPSettings returns a copy of the active VPPSettings and true, or
// (nil, false) if none has been installed yet. Safe for concurrent use.
func getActiveVPPSettings() (*VPPSettings, bool) {
	statusStateMu.RLock()
	current := activeVPPSettings
	statusStateMu.RUnlock()
	if current == nil {
		return nil, false
	}
	clone := *current
	clone.Stats.Groups = slices.Clone(current.Stats.Groups)
	return &clone, true
}

// setActiveTelemetrySnapshotFn installs or clears the live telemetry snapshot
// callback used by `show vpp`. Safe for concurrent use.
func setActiveTelemetrySnapshotFn(fn telemetrySnapshotFn) {
	statusStateMu.Lock()
	activeTelemetrySnap = fn
	activeTelemetryOwner = nil
	statusStateMu.Unlock()
}

// setOwnedTelemetrySnapshot installs the live telemetry snapshot callback
// bound to owner so a retiring lease cannot clear a replacement's publication.
// Safe for concurrent use.
func setOwnedTelemetrySnapshot(owner any, fn telemetrySnapshotFn) {
	statusStateMu.Lock()
	activeTelemetrySnap = fn
	activeTelemetryOwner = owner
	statusStateMu.Unlock()
}

// clearOwnedTelemetrySnapshot clears the live telemetry snapshot callback only
// if it still belongs to owner. Safe for concurrent use.
func clearOwnedTelemetrySnapshot(owner any) {
	statusStateMu.Lock()
	if activeTelemetryOwner == owner {
		activeTelemetrySnap = nil
		activeTelemetryOwner = nil
	}
	statusStateMu.Unlock()
}

// getActiveTelemetrySnapshot invokes the live telemetry snapshot callback if
// one is installed. Safe for concurrent use.
func getActiveTelemetrySnapshot() (VPPTelemetryStatus, bool) {
	statusStateMu.RLock()
	fn := activeTelemetrySnap
	statusStateMu.RUnlock()
	if fn == nil {
		return VPPTelemetryStatus{}, false
	}
	return fn()
}

func handleShowVPP(_ *plugindispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
	settings, _ := getActiveVPPSettings()
	conn := GetActiveConnector()
	statsConnected := GetActiveStatsProvider() != nil
	var live *VPPTelemetryStatus
	if snap, ok := getActiveTelemetrySnapshot(); ok {
		live = &snap
	}
	payload := buildVPPStatusPayload(settings, conn, statsConnected, live)
	return &plugin.Response{
		Status: plugin.StatusDone,
		Data:   payload,
	}, nil
}

func buildVPPStatusPayload(settings *VPPSettings, conn *Connector, statsConnected bool,
	liveSnapshot *VPPTelemetryStatus) VPPStatusPayload {
	enabled := false
	startMethod := StartMethodNone
	connected := false
	apiSocket := defaultVPPAPISocket

	if settings != nil {
		enabled = settings.Enabled
		if settings.APISocket != "" {
			apiSocket = settings.APISocket
		}
	}
	if method, active := GetActiveVPPStartMethod(); active {
		startMethod = method
	}
	if conn != nil {
		connected = conn.IsConnected()
		if sock := conn.Socket(); sock != "" {
			apiSocket = sock
		}
		if settings == nil {
			enabled = true
		}
	}

	var telemetry VPPTelemetryStatus
	if liveSnapshot != nil {
		telemetry = *liveSnapshot
		telemetry.Groups = slices.Clone(liveSnapshot.Groups)
		if telemetry.Groups == nil {
			telemetry.Groups = []VPPStatGroupStatus{}
		}
	} else {
		telemetry = defaultTelemetryStatus(enabled, settings, statsConnected)
	}

	return VPPStatusPayload{
		Enabled:     enabled,
		StartMethod: string(startMethod),
		Connected:   connected,
		APISocket:   apiSocket,
		Telemetry:   telemetry,
	}
}

func defaultTelemetryStatus(enabled bool, settings *VPPSettings, statsConnected bool) VPPTelemetryStatus {
	socketPath := defaultVPPStatsSocket
	pollInterval := defaultVPPStatsPollInterval
	perNodeCounters := false
	if settings != nil {
		if settings.Stats.SocketPath != "" {
			socketPath = settings.Stats.SocketPath
		}
		if settings.Stats.PollInterval > 0 {
			pollInterval = settings.Stats.PollInterval
		}
		perNodeCounters = settings.Stats.PerNodeCounters
	}

	groups := make([]VPPStatGroupStatus, 0, len(allStatGroups))
	for _, name := range allStatGroups {
		groupEnabled := isStatGroupEnabled(enabled, settings, name)
		state := statGroupStateDisabled
		if groupEnabled {
			if statsConnected {
				state = statGroupStatePending
			} else {
				state = statGroupStateDisconnected
			}
		}
		groups = append(groups, VPPStatGroupStatus{
			Name:    name,
			Enabled: groupEnabled,
			State:   state,
		})
	}

	return VPPTelemetryStatus{
		Connected:       statsConnected,
		SocketPath:      socketPath,
		PollInterval:    pollInterval,
		PerNodeCounters: perNodeCounters,
		Groups:          groups,
	}
}

func isStatGroupEnabled(vppEnabled bool, settings *VPPSettings, group string) bool {
	if !vppEnabled {
		return false
	}
	if settings == nil {
		return slices.Contains(defaultStatGroups, group)
	}
	return settings.Stats.HasGroup(group)
}
