// Design: docs/architecture/api/commands.md -- show vpp payload contract and | telemetry alias

package vpp

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/commandtest"
	"github.com/ze-software/ze/internal/component/plugin"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
)

// TestShowVPPPayloadContract verifies AC-8 wiring: `show vpp` registers
// `ze-vpp:show-vpp`, declares ShapeDoc + columns + `| telemetry` alias behind a
// child boundary, passes AssertCommandPayloadContract across all states, and
// narrows cleanly through `show vpp | telemetry`.
//
// VALIDATES: AC-8 -- unified `show vpp` payload shape, kebab-case keys,
// canonical 7-group row array, and `| telemetry` pipe alias.
// PREVENTS: identity-keyed group maps, missing column declarations, or leaking
// `show vpp` metadata onto `show vpp trace` / `show vpp runtime`.
func TestShowVPPPayloadContract(t *testing.T) {
	t.Cleanup(func() {
		setActiveVPPSettings(nil)
		setActiveTelemetrySnapshotFn(nil)
		setActiveConnector(nil)
		setActiveStatsProvider(nil)
	})

	// Registration checks.
	declared := command.DeclaredForCommand(cmdShowVPP)
	if !declared.ShapeDeclared || declared.Shape != command.ShapeDoc {
		t.Fatalf("show vpp declared shape = (%v, %v), want (true, ShapeDoc)", declared.ShapeDeclared, declared.Shape)
	}
	if len(declared.Columns) == 0 {
		t.Fatal("show vpp must declare column orders")
	}
	if len(declared.Aliases) != 1 || declared.Aliases[0].Name != "telemetry" || declared.Aliases[0].Expansion != "get telemetry" {
		t.Fatalf("show vpp aliases = %#v, want single telemetry -> get telemetry", declared.Aliases)
	}

	// Child boundary check: `show vpp runtime` and `show vpp trace show` must
	// not inherit `show vpp`'s `telemetry` alias.
	for _, child := range []string{"show vpp runtime", "show vpp trace show"} {
		childDecl := command.DeclaredForCommand(child)
		for _, alias := range childDecl.Aliases {
			if alias.Name == "telemetry" {
				t.Errorf("child command %q inherited show vpp's telemetry alias", child)
			}
		}
	}

	// RPC registration check.
	foundRPC := false
	for _, reg := range pluginserver.AllBuiltinRPCs() {
		if reg.WireMethod == wireShowVPP {
			foundRPC = true
			break
		}
	}
	if !foundRPC {
		t.Fatalf("RPC %q is not registered in pluginserver.AllBuiltinRPCs()", wireShowVPP)
	}

	cases := []struct {
		name  string
		setup func()
		check func(*testing.T, VPPStatusPayload)
	}{
		{
			name: "disabled default state",
			setup: func() {
				setActiveVPPSettings(nil)
				setActiveTelemetrySnapshotFn(nil)
				setActiveConnector(nil)
				setActiveStatsProvider(nil)
			},
			check: func(t *testing.T, p VPPStatusPayload) {
				t.Helper()
				if p.Enabled || p.Connected || p.Telemetry.Connected {
					t.Errorf("expected disabled/disconnected state, got %+v", p)
				}
				if p.Telemetry.PollInterval != defaultVPPStatsPollInterval {
					t.Errorf("poll-interval = %d, want %d", p.Telemetry.PollInterval, defaultVPPStatsPollInterval)
				}
				for _, g := range p.Telemetry.Groups {
					if g.Enabled || g.State != statGroupStateDisabled {
						t.Errorf("group %q = (%v, %q), want (false, disabled)", g.Name, g.Enabled, g.State)
					}
				}
			},
		},
		{
			name: "enabled disconnected with custom groups",
			setup: func() {
				setActiveVPPSettings(&VPPSettings{
					Enabled:   true,
					External:  true,
					APISocket: "/tmp/vpp-api.sock",
					Stats: StatsSettings{
						SocketPath:      "/tmp/vpp-stats.sock",
						PollInterval:    15,
						Groups:          []string{StatGroupInterfaces, StatGroupErrors},
						GroupsExplicit:  true,
						PerNodeCounters: true,
						ExplicitStats:   true,
					},
				})
				setActiveTelemetrySnapshotFn(nil)
				setActiveConnector(nil)
				setActiveStatsProvider(nil)
			},
			check: func(t *testing.T, p VPPStatusPayload) {
				t.Helper()
				if !p.Enabled || !p.External || p.APISocket != "/tmp/vpp-api.sock" {
					t.Errorf("unexpected top-level state: %+v", p)
				}
				if p.Telemetry.PollInterval != 15 || !p.Telemetry.PerNodeCounters {
					t.Errorf("unexpected telemetry settings: %+v", p.Telemetry)
				}
				for _, g := range p.Telemetry.Groups {
					wantEnabled := g.Name == StatGroupInterfaces || g.Name == StatGroupErrors
					wantState := statGroupStateDisabled
					if wantEnabled {
						wantState = statGroupStateDisconnected
					}
					if g.Enabled != wantEnabled || g.State != wantState {
						t.Errorf("group %q = (%v, %q), want (%v, %q)", g.Name, g.Enabled, g.State, wantEnabled, wantState)
					}
				}
			},
		},
		{
			name: "live snapshot with ok empty error and disabled states",
			setup: func() {
				setActiveVPPSettings(&VPPSettings{
					Enabled:   true,
					APISocket: "/run/vpp/api.sock",
					Stats:     StatsSettings{SocketPath: "/run/vpp/stats.sock", PollInterval: 10},
				})
				setActiveTelemetrySnapshotFn(func() (VPPTelemetryStatus, bool) {
					return VPPTelemetryStatus{
						Connected:       true,
						SocketPath:      "/run/vpp/stats.sock",
						PollInterval:    10,
						PerNodeCounters: false,
						Groups: []VPPStatGroupStatus{
							{Name: StatGroupInterfaces, Enabled: true, State: statGroupStateOK, LastPoll: "2026-12-26T12:00:00Z"},
							{Name: StatGroupNodes, Enabled: true, State: statGroupStateEmpty, LastPoll: "2026-12-26T12:00:00Z"},
							{Name: StatGroupSystem, Enabled: true, State: statGroupStateOK, LastPoll: "2026-12-26T12:00:00Z"},
							{Name: StatGroupErrors, Enabled: true, State: statGroupStateError, LastPoll: "2026-12-26T12:00:00Z", LastError: "statseg read failed"},
							{Name: StatGroupBufferPools, Enabled: true, State: statGroupStateOK, LastPoll: "2026-12-26T12:00:00Z"},
							{Name: StatGroupMemory, Enabled: true, State: statGroupStateOK, LastPoll: "2026-12-26T12:00:00Z"},
							{Name: StatGroupWorkers, Enabled: false, State: statGroupStateDisabled},
						},
					}, true
				})
			},
			check: func(t *testing.T, p VPPStatusPayload) {
				t.Helper()
				if !p.Telemetry.Connected {
					t.Error("expected telemetry.connected=true")
				}
			},
		},
	}

	wantOrder := canonicalStatGroups()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tc.setup()
			resp, err := handleShowVPP(nil, command.ValidatedArgs{})
			if err != nil {
				t.Fatalf("handleShowVPP: %v", err)
			}
			if resp.Status != plugin.StatusDone {
				t.Fatalf("Status = %q, want %q", resp.Status, plugin.StatusDone)
			}
			raw, err := json.Marshal(resp.Data)
			if err != nil {
				t.Fatalf("json.Marshal: %v", err)
			}
			commandtest.AssertCommandPayloadContract(t, cmdShowVPP, raw)

			var decoded VPPStatusPayload
			if err := json.Unmarshal(raw, &decoded); err != nil {
				t.Fatalf("json.Unmarshal: %v", err)
			}
			gotOrder := make([]string, 0, len(decoded.Telemetry.Groups))
			for _, g := range decoded.Telemetry.Groups {
				gotOrder = append(gotOrder, g.Name)
			}
			if !slices.Equal(gotOrder, wantOrder) {
				t.Errorf("group order = %v, want %v", gotOrder, wantOrder)
			}
			tc.check(t, decoded)

			// Verify `show vpp | telemetry | json` alias expansion extracts telemetry subtree.
			_, format, prepErr := command.ProcessPipesDefaultFormatResult(cmdShowVPP+" | telemetry | json", "")
			if prepErr != "" {
				t.Fatalf("ProcessPipesDefaultFormatResult(| telemetry | json): %s", prepErr)
			}
			narrowed, pipeErr := format(string(raw))
			if pipeErr != "" {
				t.Fatalf("format(| telemetry | json): %s", pipeErr)
			}
			var tel VPPTelemetryStatus
			if err := json.Unmarshal([]byte(narrowed), &tel); err != nil {
				t.Fatalf("unmarshal narrowed telemetry JSON: %v\nraw: %s", err, narrowed)
			}
			if tel.SocketPath != decoded.Telemetry.SocketPath || len(tel.Groups) != len(wantOrder) {
				t.Errorf("narrowed telemetry mismatch: got %+v, want %+v", tel, decoded.Telemetry)
			}
		})
	}
}
