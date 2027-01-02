// Design: docs/features/interfaces.md -- bond metrics gauges and show interface JSON output
// Related: rate.go -- rateTracker.collect, which makes the listings
// Related: metric_bond.go -- the members of a bond in the metrics
// Related: show_interface.go -- ShowInterfaceQuery and showInterfaceEnvelope

package iface

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/core/metrics"
)

func scrapeMetrics(t *testing.T, reg metrics.Registry) string {
	t.Helper()
	prom, ok := reg.(*metrics.PrometheusRegistry)
	if !ok {
		t.Fatal("expected *metrics.PrometheusRegistry")
	}
	rec := httptest.NewRecorder()
	req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/metrics", http.NoBody)
	prom.Handler().ServeHTTP(rec, req)
	return rec.Body.String()
}

// TestBondMetricsGauges verifies that rateTracker.collect publishes
// ze_interface_members of a bond even when Stats is nil, has the configured
// count of the configuration, and updates on non-collecting/dropped members. The
// mode is no label, so a change of it keeps the series and changes their value. A
// bond whose device is gone is missing and keeps its series, and they go when the
// configuration drops it.
//
// VALIDATES: spec-iface-bond-lacp Phase 4 Prometheus gauges, in the form of
// spec-metrics-one-form-1-interfaces.
// PREVENTS: stale or missing bond member gauges when Stats is nil or mode changes.
//
// MUTATION: count each member as active in writeBond, and the second part has 2. Return
// before the bond in interfaceListing.publish when info.Stats is nil, and the first part has 0.
func TestBondMetricsGauges(t *testing.T) {
	isolateMetricObjects(t)
	reg := metrics.NewPrometheusRegistry()
	reg.RegisterSubjects()

	settleMetricObjects(&ifaceConfig{
		Bond: []bondEntry{
			{Name: "bond0", Members: []string{"eth0", "eth1", "eth2"}},
		},
	})

	stub, cleanup := withStubBackend(t, []InterfaceInfo{
		{
			Name:  "bond0",
			Type:  TypeBond,
			State: LinkStateUp,
			Stats: nil, // intentionally nil: bond gauges must still publish
			Bond: &BondInfo{
				Mode: "802.3ad",
				Members: []BondMemberInfo{
					{Name: "eth0", State: "active", MIIStatus: LinkStateUp, ActorState: "activity,sync,collecting,distributing"},
					{Name: "eth1", State: "active", MIIStatus: LinkStateUp, ActorState: "activity,sync,collecting,distributing"},
				},
			},
		},
	})
	defer cleanup()

	tracker := newRateTracker()
	tracker.collect()
	body := scrapeMetrics(t, reg)
	for _, want := range []string{
		`ze_interface_members{about="bond",interface="bond0",member="active"} 2` + "\n",
		`ze_interface_members{about="bond",interface="bond0",member="configured"} 3` + "\n",
		`ze_interface_state{about="bond",interface="bond0",state="present"} 1` + "\n",
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("missing %q in metrics:\n%s", want, body)
		}
	}

	// Member becomes carrier-up non-collecting -> active drops to 1.
	backendsMu.Lock()
	stub.interfaces = []InterfaceInfo{
		{
			Name:  "bond0",
			Type:  TypeBond,
			State: LinkStateUp,
			Bond: &BondInfo{
				Mode: "802.3ad",
				Members: []BondMemberInfo{
					{Name: "eth0", State: "active", MIIStatus: LinkStateUp, ActorState: "activity,sync,collecting,distributing"},
					{Name: "eth1", State: "backup", MIIStatus: LinkStateUp, ActorState: "activity,aggregation,defaulted"},
				},
			},
		},
	}
	backendsMu.Unlock()

	tracker.collect()
	body = scrapeMetrics(t, reg)
	if !strings.Contains(body, `ze_interface_members{about="bond",interface="bond0",member="active"} 1`+"\n") {
		t.Fatalf("expected active gauge to drop to 1:\n%s", body)
	}

	// A commit changes the mode to active-backup and takes one member out.
	settleMetricObjects(&ifaceConfig{
		Bond: []bondEntry{
			{Name: "bond0", Members: []string{"eth0", "eth1"}},
		},
	})
	backendsMu.Lock()
	stub.interfaces = []InterfaceInfo{
		{
			Name:  "bond0",
			Type:  TypeBond,
			State: LinkStateUp,
			Bond: &BondInfo{
				Mode: "active-backup",
				Members: []BondMemberInfo{
					{Name: "eth0", State: "active", MIIStatus: LinkStateUp},
					{Name: "eth1", State: "backup", MIIStatus: LinkStateUp},
				},
			},
		},
	}
	backendsMu.Unlock()

	tracker.collect()
	body = scrapeMetrics(t, reg)
	if strings.Contains(body, `mode=`) {
		t.Fatalf("the mode is a label, and it changes while the bond exists:\n%s", body)
	}
	if got := strings.Count(body, `ze_interface_members{`); got != 2 {
		t.Fatalf("%d series of members after the mode change, want the 2 from before:\n%s", got, body)
	}
	for _, want := range []string{
		`ze_interface_members{about="bond",interface="bond0",member="active"} 2` + "\n",
		`ze_interface_members{about="bond",interface="bond0",member="configured"} 2` + "\n",
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("missing %q after mode change:\n%s", want, body)
		}
	}

	// The device goes, and the configuration still has the bond.
	backendsMu.Lock()
	stub.interfaces = nil
	backendsMu.Unlock()

	tracker.collect()
	body = scrapeMetrics(t, reg)
	for _, want := range []string{
		`ze_interface_state{about="bond",interface="bond0",state="missing"} 1` + "\n",
		`ze_interface_members{about="bond",interface="bond0",member="configured"} 2` + "\n",
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("missing %q without the device:\n%s", want, body)
		}
	}

	// Deletion removes the series completely.
	settleMetricObjects(&ifaceConfig{})
	tracker.collect()
	body = scrapeMetrics(t, reg)
	if strings.Contains(body, `interface="bond0"`) {
		t.Fatalf("stale bond0 series not deleted after removal:\n%s", body)
	}
}

type bondShowStubBackend struct {
	Backend
	interfaces []InterfaceInfo
}

func (s *bondShowStubBackend) ListInterfaces() ([]InterfaceInfo, error) {
	return s.interfaces, nil
}

func (s *bondShowStubBackend) GetInterface(name string) (*InterfaceInfo, error) {
	for i := range s.interfaces {
		if s.interfaces[i].Name == name {
			cp := s.interfaces[i]
			return &cp, nil
		}
	}
	return nil, ErrInterfaceNotFound
}

// TestShowInterfaceBondJSON verifies that ShowInterfaceQuery preserves
// InterfaceInfo.Bond for default view, `| limit type bond`, and `| extensive`,
// marshaling kebab-case keys and omitting nil lacpdu-rx/lacpdu-tx pointers.
//
// VALIDATES: spec-iface-bond-lacp Phase 4 show interface JSON contract.
// PREVENTS: BondInfo dropped by showInterfaceEnvelope or fabricated zero LACPDU counters.
func TestShowInterfaceBondJSON(t *testing.T) {
	rx := uint64(42)
	tx := uint64(19)
	stub := &bondShowStubBackend{
		interfaces: []InterfaceInfo{
			{Name: "eth0", Type: zeTypeEthernet, State: LinkStateUp, Stats: &InterfaceStats{RxBytes: 100}},
			{
				Name:  "bond0",
				Type:  TypeBond,
				State: LinkStateUp,
				Stats: &InterfaceStats{RxBytes: 500},
				Bond: &BondInfo{
					Mode:       "802.3ad",
					HashPolicy: "layer2+3",
					MinLinks:   2,
					Members: []BondMemberInfo{
						{Name: "eth0", State: "active", MIIStatus: LinkStateUp, ActorState: "activity,sync,collecting,distributing"},
						{Name: "eth1", State: "active", MIIStatus: LinkStateUp, LACPDURx: &rx, LACPDUTx: &tx},
					},
				},
			},
		},
	}
	backendsMu.Lock()
	prev := loadActiveBackend()
	storeActiveBackendLocked(stub, "")
	backendsMu.Unlock()
	t.Cleanup(func() {
		backendsMu.Lock()
		storeExactActiveBackendLocked(prev)
		backendsMu.Unlock()
	})

	cases := []struct {
		name      string
		ops       []command.PipeOperation
		wantStats bool
	}{
		{
			name:      "default by name",
			ops:       []command.PipeOperation{{Name: ShowInterfaceOpLimit, Args: []string{ShowInterfaceKeyName, "bond0"}}},
			wantStats: false,
		},
		{
			name:      "limit type bond",
			ops:       []command.PipeOperation{{Name: ShowInterfaceOpLimit, Args: []string{ShowInterfaceKeyType, TypeBond}}},
			wantStats: false,
		},
		{
			name: "extensive by name",
			ops: []command.PipeOperation{
				{Name: ShowInterfaceOpLimit, Args: []string{ShowInterfaceKeyName, "bond0"}},
				{Name: ShowInterfaceOpExtensive},
			},
			wantStats: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			query, refusal := NewShowInterfaceQuery(tc.ops)
			if refusal != nil {
				t.Fatalf("NewShowInterfaceQuery failed: %v", refusal)
			}
			ans, refusal := query.Answer()
			if refusal != nil {
				t.Fatalf("Answer failed: %v", refusal)
			}
			raw, err := json.Marshal(ans)
			if err != nil {
				t.Fatalf("json.Marshal failed: %v", err)
			}
			var decoded struct {
				Interfaces []map[string]any `json:"interfaces"`
			}
			if err := json.Unmarshal(raw, &decoded); err != nil {
				t.Fatalf("json.Unmarshal failed: %v", err)
			}
			if len(decoded.Interfaces) != 1 {
				t.Fatalf("got %d interfaces, want 1: %s", len(decoded.Interfaces), raw)
			}
			entry := decoded.Interfaces[0]
			if _, hasStats := entry["stats"]; hasStats != tc.wantStats {
				t.Errorf("stats presence = %v, want %v", hasStats, tc.wantStats)
			}
			bondObj, ok := entry["bond"].(map[string]any)
			if !ok {
				t.Fatalf("missing bond object in %s", raw)
			}
			if bondObj["hash-policy"] != "layer2+3" || bondObj["min-links"] != float64(2) {
				t.Errorf("unexpected bond fields: %+v", bondObj)
			}
			members, ok := bondObj["members"].([]any)
			if !ok || len(members) != 2 {
				t.Fatalf("unexpected members: %+v", bondObj["members"])
			}
			m0, ok := members[0].(map[string]any)
			if !ok {
				t.Fatalf("eth0 entry is not an object: %T", members[0])
			}
			if _, has := m0["lacpdu-rx"]; has {
				t.Errorf("eth0 nil lacpdu-rx must be omitted: %+v", m0)
			}
			if _, has := m0["lacpdu-tx"]; has {
				t.Errorf("eth0 nil lacpdu-tx must be omitted: %+v", m0)
			}
			if m0["mii-status"] != "up" || m0["actor-state"] != "activity,sync,collecting,distributing" {
				t.Errorf("unexpected eth0 fields: %+v", m0)
			}
			m1, ok := members[1].(map[string]any)
			if !ok {
				t.Fatalf("eth1 entry is not an object: %T", members[1])
			}
			if m1["lacpdu-rx"] != float64(42) || m1["lacpdu-tx"] != float64(19) {
				t.Errorf("eth1 lacpdu counters = (%v, %v), want (42, 19)", m1["lacpdu-rx"], m1["lacpdu-tx"])
			}
		})
	}
}
