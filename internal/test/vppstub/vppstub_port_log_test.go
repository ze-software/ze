// Design: docs/functional-tests.md -- what the log of the VPP stub says about ports and static mappings
// Related: vppstub_interfaces.go -- materializeLateInterfacesLocked
// Related: vppstub_nat44.go -- mutateStaticMapping

package vppstub

import (
	"path/filepath"
	"reflect"
	"testing"

	"go.fd.io/govpp/binapi/interface_types"
	"go.fd.io/govpp/binapi/nat44_ed"
)

// VALIDATES: ports that appear together get their indexes in the order of --late-iface, each
// with the MAC address of its index, and the log entry names them once.
// PREVENTS: a test that takes the port of another card for the one that a mac match selects.
func TestVPPStubLateIfacesAreLoggedInOrder(t *testing.T) {
	dir := t.TempDir()
	table := vppStubInterfaceTable{lateIfaces: []vppStubLateIface{
		{Name: "GigabitEthernet0/8/0", When: dir},
		{Name: "missing", When: filepath.Join(dir, "missing")},
		{Name: "uplink", When: dir},
	}}
	table.mu.Lock()
	defer table.mu.Unlock()
	want := []map[string]any{
		{vppStubFieldName: "GigabitEthernet0/8/0", vppStubFieldSwIfIndex: interface_types.InterfaceIndex(1), "mac": "02:fe:00:00:00:01"},
		{vppStubFieldName: "uplink", vppStubFieldSwIfIndex: interface_types.InterfaceIndex(2), "mac": "02:fe:00:00:00:02"},
	}
	if got := table.materializeLateInterfacesLocked(); !reflect.DeepEqual(got, want) {
		t.Errorf("revealed = %v, want %v", got, want)
	}
	if got := table.materializeLateInterfacesLocked(); got != nil {
		t.Errorf("the next dump names %v again, want none", got)
	}
}

// VALIDATES: the log of a static mapping names its tag and its external interface.
// PREVENTS: a test that cannot tell a port forward from a record of Ze, or the port it is on.
func TestVPPStubStaticMappingLog(t *testing.T) {
	request := nat44_ed.Nat44AddDelStaticMappingV2{IsAdd: true, ExternalSwIfIndex: 7, VrfID: 3, Tag: "ze/ze_wan/in/web"}
	body, err := request.Marshal(nil)
	if err != nil {
		t.Fatal(err)
	}
	var table vppStubNAT44Table
	fields, _, err := table.mutateStaticMapping(body)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]any{
		vppStubFieldIsAdd: true, vppStubFieldVrfID: uint32(3), vppStubFieldTag: "ze/ze_wan/in/web",
		"external_sw_if_index": interface_types.InterfaceIndex(7),
	}
	if !reflect.DeepEqual(fields, want) {
		t.Errorf("fields = %v, want %v", fields, want)
	}
}
