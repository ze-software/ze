package network

import (
	"context"
	"os"
	"slices"
	"testing"

	"github.com/ze-software/ze/internal/plugins/container"
)

// TestListingsCarryTheDeclaredFields validates AC-14 and Table C-1 of
// spec-container-4-operator-surface.md: both listing declarations carry the
// exact column order (with address marked as an address field on interface
// list), network list counts only attached instances, interface list reports
// host-end name and up/stopped state, and instanceSummary returns attachments
// and published ports for container detail.
func TestListingsCarryTheDeclaredFields(t *testing.T) {
	netDecl := networkListDecl()
	wantNetCols := []string{"name", "prefix", "gateway", "interface", "mtu", "masquerade", "attached"}
	if !slices.Equal(netDecl.Columns, wantNetCols) {
		t.Fatalf("network list columns = %v, want %v", netDecl.Columns, wantNetCols)
	}
	ifDecl := interfaceListDecl()
	wantIfCols := []string{"instance", "network", "interface", "address", "mac-address", "state"}
	if !slices.Equal(ifDecl.Columns, wantIfCols) {
		t.Fatalf("interface list columns = %v, want %v", ifDecl.Columns, wantIfCols)
	}
	if !slices.Equal(ifDecl.AddressFields, []string{"address"}) {
		t.Fatalf("interface list address fields = %v, want [address]", ifDecl.AddressFields)
	}

	engine := newFakeEngine()
	m := newManager()
	m.receive(engine)
	cfg := mustParse(t, `{`+
		`"network":{"dmz":{"prefix":["10.89.0.0/24"],"masquerade":"false"},"lan":{"prefix":["10.88.0.0/24","fd00:88::/64"],"mtu":"1400","description":"Primary container LAN"}},`+
		`"instance":{`+
		`"web":{"network":[{"name":"lan","mac-address":"02:00:00:00:00:10"}],"port":{"http":{"public-address":["192.0.2.1"],"public-port":"8080","container-port":"80"}}},`+
		`"api":{"network":[{"name":"dmz"},{"name":"lan"}]},`+
		`"host":{"host-namespace":["network"]},`+
		`"lone":{}`+
		`}}`)
	if err := m.apply(context.Background(), cfg); err != nil {
		t.Fatalf("apply: %v", err)
	}
	// Start only web; api stays stopped.
	if err := m.created(context.Background(), container.CreatedCall{Instance: "web", InitProcessID: os.Getpid()}); err != nil {
		t.Fatalf("created web: %v", err)
	}

	netAnswer, err := m.handleShowNetworkList(context.Background(), nil)
	if err != nil {
		t.Fatalf("handleShowNetworkList: %v", err)
	}
	netDoc, ok := netAnswer.(map[string]any)
	if !ok {
		t.Fatalf("network list answer type %T, want map[string]any", netAnswer)
	}
	netRows, ok := netDoc[keyNetworks].([]NetworkRow)
	if !ok || len(netRows) != 2 {
		t.Fatalf("network rows = %+v, want 2 rows", netDoc[keyNetworks])
	}
	if netRows[0].Name != "dmz" || netRows[0].Interface != "zcn-dmz" || netRows[0].Masquerade || netRows[0].Attached != 1 || netRows[0].Description != "" {
		t.Fatalf("dmz row = %+v", netRows[0])
	}
	if !slices.Equal(netRows[0].Prefix, []string{"10.89.0.0/24"}) || !slices.Equal(netRows[0].Gateway, []string{"10.89.0.1"}) {
		t.Fatalf("dmz prefix/gateway = %v / %v", netRows[0].Prefix, netRows[0].Gateway)
	}
	if netRows[1].Name != "lan" || netRows[1].Interface != "zcn-lan" || netRows[1].MTU != 1400 || !netRows[1].Masquerade || netRows[1].Attached != 2 || netRows[1].Description != "Primary container LAN" {
		t.Fatalf("lan row = %+v", netRows[1])
	}

	ifAnswer, err := m.handleShowInterfaceList(context.Background(), nil)
	if err != nil {
		t.Fatalf("handleShowInterfaceList: %v", err)
	}
	ifDoc, ok := ifAnswer.(map[string]any)
	if !ok {
		t.Fatalf("interface list answer type %T, want map[string]any", ifAnswer)
	}
	ifRows, ok := ifDoc[keyInterfaces].([]InterfaceRow)
	if !ok || len(ifRows) != 3 {
		t.Fatalf("interface rows = %+v, want 3 rows (api dmz, api lan, web lan)", ifDoc[keyInterfaces])
	}
	// api comes before web, preserving attachment order (dmz then lan).
	if ifRows[0].Instance != "api" || ifRows[0].Network != "dmz" || ifRows[0].Interface != "" || ifRows[0].State != linkStateStopped || ifRows[0].Address == "" {
		t.Fatalf("api dmz row = %+v", ifRows[0])
	}
	if ifRows[1].Instance != "api" || ifRows[1].Network != "lan" || ifRows[1].Interface != "" || ifRows[1].State != linkStateStopped || ifRows[1].Address == "" {
		t.Fatalf("api lan row = %+v", ifRows[1])
	}
	if ifRows[2].Instance != "web" || ifRows[2].Network != "lan" || ifRows[2].Interface != "zc-1-0" || ifRows[2].State != linkStateUp || ifRows[2].MACAddress != "02:00:00:00:00:10" {
		t.Fatalf("web lan row = %+v", ifRows[2])
	}

	summary := m.instanceSummary("web")
	if len(summary.Attachments) != 1 || summary.Attachments[0].Interface != "zc-1-0" {
		t.Fatalf("web summary attachments = %+v", summary.Attachments)
	}
	if len(summary.Ports) != 1 || summary.Ports[0].Name != "http" || summary.Ports[0].PublicPort != "8080" || summary.Ports[0].ContainerPort != "80" {
		t.Fatalf("web summary ports = %+v", summary.Ports)
	}
	emptySummary := m.instanceSummary("host")
	if len(emptySummary.Attachments) != 0 || len(emptySummary.Ports) != 0 {
		t.Fatalf("host summary = %+v, want empty", emptySummary)
	}
}
