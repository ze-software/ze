// Design: docs/plugin-development/protocol.md -- native routing-view schema.

package yang

import (
	"testing"

	configyang "github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/config/yang/model"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

func TestRouteViewSchemaRegisteredAndBounded(t *testing.T) {
	schema, err := configyang.DefaultLoader()
	if err != nil {
		t.Fatal(err)
	}
	publication, err := configyang.PublishedRPCs(schema)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{
		rpc.MethodRouteViewOpen:       false,
		rpc.MethodRouteViewRead:       false,
		rpc.MethodRouteViewCandidates: false,
		rpc.MethodRouteViewDistances:  false,
		rpc.MethodRouteViewPublish:    false,
		rpc.MethodRouteViewClose:      false,
	}
	for _, method := range publication.Protocol {
		if method.Module != "ze-sysrib-api" {
			continue
		}
		if _, ok := want[method.WireMethod]; !ok {
			t.Fatalf("unexpected owner method %q", method.WireMethod)
		}
		if want[method.WireMethod] {
			t.Fatalf("duplicate owner method %q", method.WireMethod)
		}
		want[method.WireMethod] = true
	}
	for method, found := range want {
		if !found {
			t.Fatalf("native schema did not publish %s", method)
		}
	}
	module := schema.ModuleRoot("ze-sysrib-api")
	if !module.Valid() {
		t.Fatal("system RIB API module is not registered")
	}
	read := module.Child("route-view-read").Node()
	input := read.Child("input")
	output := read.Child("output")
	if read == nil || read.Kind != model.NodeRPC || input == nil || output == nil {
		t.Fatal("selected-view input or output schema is missing")
	}
	bounds := map[string]model.Interval{
		"limit":   {Min: model.Number{Magnitude: 1}, Max: model.Number{Magnitude: 4096}},
		"wait-ms": {Max: model.Number{Magnitude: 1000}},
	}
	for name, bound := range bounds {
		leaf := input.Child(name)
		if leaf == nil || leaf.Type == nil || leaf.Mandatory != model.True {
			t.Fatalf("input %s does not retain its mandatory native bound %v", name, bound)
		}
		if len(leaf.Type.Ranges) != 1 || leaf.Type.Ranges[0] != bound {
			t.Fatalf("input %s range = %v, want %v", name, leaf.Type.Ranges, bound)
		}
	}
	for _, name := range []string{"session", "epoch", "cursor", "phase", "complete"} {
		leaf := output.Child(name)
		if leaf == nil || leaf.Mandatory != model.True {
			t.Fatalf("output %s is not mandatory", name)
		}
	}
	entries := output.Child("entries")
	if entries == nil || entries.List == nil || entries.List.MaxElements != rpc.RouteViewRecordsMax {
		t.Fatal("selected-view records are not bounded by the wire maximum")
	}
}
