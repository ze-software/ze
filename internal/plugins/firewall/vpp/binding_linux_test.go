// Design: docs/architecture/firewall/fw-6-firewall-vpp.md -- the port of an interface that has a mac match
// Related: nat_read_linux.go -- resolveOutsideAndAddrs
// Related: backend_linux.go -- interfaceInstanceMap
// Related: nat_events_linux.go -- natEventFollower, setOutsideDevices

//go:build linux

package firewallvpp

import (
	"errors"
	"maps"
	"slices"
	"testing"

	"go.fd.io/govpp/binapi/interface_types"

	"github.com/ze-software/ze/internal/component/firewall"
	"github.com/ze-software/ze/internal/core/report"
)

const boundPort = "GigabitEthernet0/8/0"

// boundMasquerade is a masquerade and a port forward on wan0, whose port is device.
func boundMasquerade(device string) []firewall.Table {
	tables := testMasqTable(testWebDNATTerm("10.0.0.5", 8443))
	tables[0].ConfiguredNames = true
	tables[0].Binding = map[string]firewall.BoundDevice{"wan0": {Name: device}}
	return tables
}

// VALIDATES: each row of "On VPP" in the design, AC-2 on VPP. A masquerade, a port forward and
// a member of a network instance are on the DPDK port of their interface, which carries no Ze
// tag. A missing card is pending under the name of the configuration, also when VPP calls
// another port so. An interface that the operator named as VPP names this port is not taken for
// it. An event of the port is an event of the interface.
// PREVENTS: NAT that waits for ever for a port called wan0, and NAT on the port of another card.
func TestVPPFindsThePortOfAMacMatch(t *testing.T) {
	t.Run("nat on the port", func(t *testing.T) {
		vpp := newNATVPP()
		vpp.addInterface(4, boundPort, "", "203.0.113.10")
		b := newOpsBackend()
		if err := applyWithOpsLocked(b, vpp, boundMasquerade(boundPort)); err != nil {
			t.Fatalf("apply: %v", err)
		}
		if outputs := slices.Collect(maps.Keys(vpp.outputIfaces)); !slices.Equal(outputs, []interface_types.InterfaceIndex{4}) {
			t.Errorf("NAT is on the ports %v, want 4", outputs)
		}
		if len(b.pendingOutsideIfaces) != 0 {
			t.Errorf("pending = %v, want none", b.pendingOutsideIfaces)
		}

		follower := &natEventFollower{lookup: b.natEventState, configured: b.configuredOutside}
		if req, needed := follower.classify(boundPort); !needed || req.kind != natReapplyOutside {
			t.Errorf("an event of %s is %+v, %v: want one of the outside interface", boundPort, req, needed)
		}
		var subject string
		follower.reapply = func(cause firewall.ReapplyCause) error {
			err := errors.New("refused")
			finding := cause.ReportFailure(err)
			subject = finding.Subject
			report.ClearWarning(finding.Source, finding.Code, finding.Subject)
			return err
		}
		follower.attemptReapply(natReapplyRequest{kind: natReapplyOutside, ifaceName: boundPort})
		if subject != "wan0" {
			t.Errorf("the finding names %q, want wan0", subject)
		}
	})

	t.Run("a missing card", func(t *testing.T) {
		vpp := newNATVPP()
		vpp.addInterface(4, "wan0", "", "203.0.113.10")
		b := newOpsBackend()
		t.Cleanup(b.clearPendingNATFinding)
		if err := applyWithOpsLocked(b, vpp, boundMasquerade("")); err != nil {
			t.Fatalf("apply: %v", err)
		}
		if len(vpp.outputIfaces) != 0 {
			t.Errorf("NAT is on the ports %v of another card", vpp.outputIfaces)
		}
		if !slices.Equal(b.pendingOutsideIfaces, []string{"wan0"}) {
			t.Errorf("pending = %v, want wan0", b.pendingOutsideIfaces)
		}
	})

	t.Run("another interface has the name of the port", func(t *testing.T) {
		vpp := newNATVPP()
		vpp.addInterface(4, "ipip1", "ze:ipip0", "198.51.100.7")
		vpp.addInterface(5, "ipip0", "ze:lan", "203.0.113.10")
		if err := applyWithOpsLocked(newOpsBackend(), vpp, boundMasquerade("ipip0")); err != nil {
			t.Fatalf("apply: %v", err)
		}
		if outputs := slices.Collect(maps.Keys(vpp.outputIfaces)); !slices.Equal(outputs, []interface_types.InterfaceIndex{5}) {
			t.Errorf("NAT is on the ports %v, want 5, which VPP calls ipip0", outputs)
		}

		tables := boundMasquerade("ipip0")
		tables[0].Topology = &firewall.NetworkTopology{Instances: []firewall.NetworkInstanceTopology{
			{Name: "red", TableID: 1001, Members: []string{"wan0"}},
		}}
		ports := []vppInterface{{Index: 4, Name: "ipip1", Tag: "ze:ipip0"}, {Index: 5, Name: "ipip0", Tag: "ze:lan"}}
		want := map[interface_types.InterfaceIndex]string{4: instanceDefaultName, 5: "red"}
		if got := interfaceInstanceMap(ports, tables); !maps.Equal(got, want) {
			t.Errorf("instances = %v, want %v", got, want)
		}
	})

	t.Run("a member of an instance", func(t *testing.T) {
		tables := boundMasquerade(boundPort)
		tables[0].Topology = &firewall.NetworkTopology{Instances: []firewall.NetworkInstanceTopology{
			{Name: "red", TableID: 1001, Members: []string{"lan", "printer"}},
		}}
		tables[0].Binding["lan"] = firewall.BoundDevice{Name: "GigabitEthernet0/9/0"}
		tables[0].Binding["printer"] = firewall.BoundDevice{}
		ports := []vppInterface{{Index: 4, Name: boundPort}, {Index: 5, Name: "GigabitEthernet0/9/0"}, {Index: 6, Name: "printer"}}
		want := map[interface_types.InterfaceIndex]string{4: instanceDefaultName, 5: "red", 6: instanceDefaultName}
		if got := interfaceInstanceMap(ports, tables); !maps.Equal(got, want) {
			t.Errorf("instances = %v, want %v", got, want)
		}
		tables[0].Binding["lan"] = firewall.BoundDevice{Name: boundPort}
		if name, table := interfaceInstanceInfo(tables, "wan0"); name != "red" || table != 1001 {
			t.Errorf("wan0 has the port of lan and is in %s (%d), want red (1001)", name, table)
		}
	})
}
