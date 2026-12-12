// Design: docs/architecture/testing/runner-architecture.md -- shared fixture schema publication.

package externalyang

import (
	"reflect"
	"testing"
)

// TestConfigDeclarationsRetainFixtureOrigins compares the registered snapshot
// with each owner's exact accepted module and the outcome provider's real name.
func TestConfigDeclarationsRetainFixtureOrigins(t *testing.T) {
	want := []ConfigDeclaration{
		AddressConfig(),
		AddressRules(),
		{Plugin: "acme-chrony", Module: Augment()},
		{Plugin: "acme-leafref", Module: Leafref()},
		{Plugin: "acme-monitor", Module: Valid()},
		ParticipantConfig(),
		CommandOutcomeWeb(),
	}
	got := ConfigDeclarations()
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("registered fixture declarations = %+v, want %+v", got, want)
	}
	outcome := got[len(got)-1]
	if outcome.Plugin != "answer-outcome-provider" {
		t.Errorf("outcome provider = %q, want answer-outcome-provider", outcome.Plugin)
	}
	if outcome.Module.Name != "ze-answer-outcome-web-conf" {
		t.Errorf("outcome module = %q, want ze-answer-outcome-web-conf", outcome.Module.Name)
	}
}

// VALIDATES: the sweep and the SDK each own their copy of the root request.
// PREVENTS: an omitted-root test changing the next declaration.
func TestAddressConfigWantsOwned(t *testing.T) {
	var registry configDeclarationRegistry
	address := AddressConfig()
	if err := registry.register(address); err != nil {
		t.Fatal(err)
	}
	address.WantsConfig[0] = "changed"
	snapshot := registry.snapshot()
	if !reflect.DeepEqual(snapshot, []ConfigDeclaration{AddressConfig()}) {
		t.Fatal("registration kept the caller's roots")
	}
	snapshot[0].WantsConfig[0] = "changed"
	if !reflect.DeepEqual(registry.snapshot(), []ConfigDeclaration{AddressConfig()}) {
		t.Fatal("snapshot changed the registered roots")
	}
}

// TestConfigDeclarationRegistryRefusesInvalidInput holds a useful declaration
// beside every refused one, proving a refusal cannot remove or replace it.
func TestConfigDeclarationRegistryRefusesInvalidInput(t *testing.T) {
	base := ConfigDeclaration{Plugin: "fixture", Module: Valid()}
	for _, test := range []struct {
		name   string
		change func(*ConfigDeclaration)
	}{
		{name: "empty origin", change: func(d *ConfigDeclaration) { d.Plugin = "" }},
		{name: "empty name", change: func(d *ConfigDeclaration) { d.Module.Name = "" }},
		{name: "empty namespace", change: func(d *ConfigDeclaration) { d.Module.Namespace = "" }},
		{name: "empty text", change: func(d *ConfigDeclaration) { d.Module.Text = "" }},
		{name: "refused module", change: func(d *ConfigDeclaration) { d.Module.Refused = true }},
		{name: "duplicate name", change: func(d *ConfigDeclaration) { d.Plugin = "other-fixture" }},
	} {
		t.Run(test.name, func(t *testing.T) {
			var registry configDeclarationRegistry
			if err := registry.register(base); err != nil {
				t.Fatalf("register useful control: %v", err)
			}
			refused := base
			test.change(&refused)
			if err := registry.register(refused); err == nil {
				t.Fatal("invalid declaration was accepted")
			}
			if got := registry.snapshot(); !reflect.DeepEqual(got, []ConfigDeclaration{base}) {
				t.Errorf("refusal changed the useful declaration: %+v", got)
			}
		})
	}
}

// TestConfigDeclarationSnapshotIsOwned mutates every field in one returned
// declaration, then reads the registry again to exclude shared writable state.
func TestConfigDeclarationSnapshotIsOwned(t *testing.T) {
	base := ParticipantConfig()
	want := ParticipantConfig()
	var registry configDeclarationRegistry
	if err := registry.register(base); err != nil {
		t.Fatal(err)
	}
	snapshot := registry.snapshot()
	snapshot[0].Plugin = "changed"
	snapshot[0].Module.Name = "changed"
	snapshot[0].Module.Namespace = "changed"
	snapshot[0].Module.Text = "changed"
	snapshot[0].Module.Refused = true
	snapshot[0].ParticipantNodes[0].SchemaPath = "/changed/snapshot"
	base.ParticipantNodes[0].SchemaPath = "/changed/input"
	if got := registry.snapshot(); !reflect.DeepEqual(got, []ConfigDeclaration{want}) {
		t.Errorf("snapshot mutation changed the declaration: %+v", got)
	}
}
