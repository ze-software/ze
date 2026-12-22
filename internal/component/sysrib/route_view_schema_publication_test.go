// Design: docs/plugin-development/protocol.md -- canonical forwarding publication JSON.
// Related: yang/ze-sysrib-api.yang -- resolved publication leaf constraints.

package sysrib

import (
	"encoding/json"
	"net/netip"
	"strings"
	"testing"

	configyang "github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/config/yang/model"
	sysribevents "github.com/ze-software/ze/internal/component/sysrib/events"
	"github.com/ze-software/ze/internal/core/bgp/routeaction"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/redistevents"
)

func routeViewPublicationSchema(t *testing.T) (*configyang.Validator, configyang.Cursor) {
	t.Helper()
	schema, err := configyang.DefaultLoader()
	if err != nil {
		t.Fatal(err)
	}
	module := schema.ModuleRoot("ze-sysrib-api")
	if !module.Valid() {
		t.Fatal("system RIB API schema is not registered")
	}
	method := module.Child("route-view-publish")
	input := method.Child("input")
	if !method.Valid() || method.Node().Kind != model.NodeRPC || !input.Valid() {
		t.Fatal("publication RPC input is missing")
	}
	changes := input.Child("batch").Child("changes")
	if !changes.Valid() {
		t.Fatal("publication changes schema is missing")
	}
	return configyang.NewValidator(schema), changes
}

func routeViewPublicationSchemaChange(t *testing.T, entry sysribevents.BestChangeEntry) map[string]any {
	t.Helper()
	data, err := json.Marshal(sysribevents.BestChangeBatch{
		Family: family.IPv4Unicast, Changes: []sysribevents.BestChangeEntry{entry},
	})
	if err != nil {
		t.Fatal(err)
	}
	var wire struct {
		Changes []map[string]any `json:"changes"`
	}
	if err := json.Unmarshal(data, &wire); err != nil {
		t.Fatal(err)
	}
	if len(wire.Changes) != 1 {
		t.Fatalf("canonical event has %d changes", len(wire.Changes))
	}
	return wire.Changes[0]
}

// Canonical withdrawals retain an explicit empty protocol. Validate that value
// against the actual registered RPC leaf, with an ordinary gateway as control.
func TestRouteViewPublicationSchemaCanonicalWithdrawal(t *testing.T) {
	validator, changes := routeViewPublicationSchema(t)
	leaf := changes.Child("protocol")
	if !leaf.Valid() || leaf.Node().Type == nil {
		t.Fatal("publication protocol schema is missing")
	}
	for _, entry := range []sysribevents.BestChangeEntry{
		routeViewOutputBatch().Changes[0],
		{Action: routeaction.Withdraw, Prefix: netip.MustParsePrefix("192.0.2.0/24"), TableID: mainTable},
	} {
		wire := routeViewPublicationSchemaChange(t, entry)
		value, present := wire["protocol"]
		if !present {
			t.Fatal("canonical event omitted its protocol field")
		}
		if err := validator.ValidateValue("route-view-publish/batch/changes/protocol", leaf, leaf.Node().Type, value); err != nil {
			t.Errorf("canonical %s protocol %q was refused: %v", entry.Action, value, err)
		}
	}
}

// Device-only ECMP and repair members serialize an explicit empty address.
// Each real publication leaf must accept that sentinel and the gateway control.
func TestRouteViewPublicationSchemaCanonicalDeviceMembers(t *testing.T) {
	validator, changes := routeViewPublicationSchema(t)
	for _, group := range []string{"ecmp-paths", "backup"} {
		t.Run(group, func(t *testing.T) {
			member := changes.Child(group)
			if !member.Valid() || !member.Child("next-hop").Valid() || !member.Child("interface").Valid() {
				t.Fatal("publication member schema is missing")
			}
			for _, gateway := range []netip.Addr{netip.MustParseAddr("198.51.100.2"), {}} {
				entry := routeViewOutputBatch().Changes[0]
				hop := sysribevents.ECMPPath{NextHop: gateway, Interface: "port2", Weight: 7}
				entry.ECMPPaths = []sysribevents.ECMPPath{hop}
				entry.Backup = []sysribevents.ECMPPath{hop}
				wire := routeViewPublicationSchemaChange(t, entry)
				members, ok := wire[group].([]any)
				if !ok || len(members) != 1 {
					t.Fatalf("canonical %s members are missing: %v", group, wire[group])
				}
				values, ok := members[0].(map[string]any)
				if !ok {
					t.Fatalf("canonical %s member is not an object", group)
				}
				for _, name := range []string{"next-hop", "interface"} {
					value, present := values[name]
					if !present {
						t.Fatalf("canonical %s omitted %s", group, name)
					}
					leaf := member.Child(name)
					if err := validator.ValidateValue(group+"/"+name, leaf, leaf.Node().Type, value); err != nil {
						t.Errorf("canonical %s %s %q was refused: %v", group, name, value, err)
					}
				}
			}
		})
	}
}

// Allowing publication sentinels must retain lexical and size constraints.
// The selected-view gateway leaf continues to refuse an explicit empty value.
func TestRouteViewPublicationSchemaRetainsTargetBounds(t *testing.T) {
	validator, changes := routeViewPublicationSchema(t)
	for _, test := range []struct {
		name  string
		leaf  configyang.Cursor
		value string
	}{
		{"protocol-length", changes.Child("protocol"), strings.Repeat("p", 65)},
		{"primary-address", changes.Child("next-hop"), "invalid-gateway"},
		{"ecmp-address", changes.Child("ecmp-paths").Child("next-hop"), "invalid-gateway"},
		{"backup-address", changes.Child("backup").Child("next-hop"), "invalid-gateway"},
		{"ecmp-interface-empty", changes.Child("ecmp-paths").Child("interface"), ""},
		{"backup-interface-length", changes.Child("backup").Child("interface"), strings.Repeat("p", 256)},
	} {
		t.Run(test.name, func(t *testing.T) {
			if !test.leaf.Valid() || test.leaf.Node().Type == nil {
				t.Fatal("bounded publication leaf is missing")
			}
			if err := validator.ValidateValue(test.name, test.leaf, test.leaf.Node().Type, test.value); err == nil {
				t.Fatalf("publication schema accepted invalid value %q", test.value)
			}
		})
	}
	schema, err := configyang.DefaultLoader()
	if err != nil {
		t.Fatal(err)
	}
	selected := schema.ModuleRoot("ze-sysrib-api").Child("route-view-read").Child("output").Child("entries").Child("path").Child("ecmp").Child("next-hop")
	if err := validator.ValidateValue("route-view-read/entries/path/ecmp/next-hop", selected, selected.Node().Type, ""); err == nil {
		t.Fatal("selected-view schema accepted an explicit empty gateway")
	}
}

// Canonical sentinel support cannot grant ownerless installations or targetless
// members. Exercise the actual JSON decoder and common runtime batch validator.
func TestRouteViewPublicationSchemaKeepsRuntimeAuthorization(t *testing.T) {
	redistevents.RegisterProtocol("static")
	for _, test := range []struct {
		name string
		edit func(*sysribevents.BestChangeEntry)
	}{
		{"add-empty-protocol", func(entry *sysribevents.BestChangeEntry) { entry.Protocol = "" }},
		{"update-empty-protocol", func(entry *sysribevents.BestChangeEntry) {
			entry.Action = routeaction.Update
			entry.Protocol = ""
		}},
		{"ecmp-no-target", func(entry *sysribevents.BestChangeEntry) { entry.ECMPPaths = []sysribevents.ECMPPath{{}} }},
		{"backup-no-target", func(entry *sysribevents.BestChangeEntry) { entry.Backup = []sysribevents.ECMPPath{{}} }},
	} {
		t.Run(test.name, func(t *testing.T) {
			batch := routeViewOutputBatch()
			test.edit(&batch.Changes[0])
			data, err := json.Marshal(batch)
			if err != nil {
				t.Fatal(err)
			}
			decoded, err := routeViewDecodeOutputBatch(data)
			if err != nil {
				t.Fatalf("canonical JSON did not reach runtime authorization: %v", err)
			}
			if err := routeViewValidateOutput(&decoded); err == nil {
				t.Fatal("runtime publication accepted missing ownership or target")
			}
			control := routeViewOutputBatch()
			if err := routeViewValidateOutput(&control); err != nil {
				t.Fatalf("healthy gateway control was refused: %v", err)
			}
		})
	}
}
