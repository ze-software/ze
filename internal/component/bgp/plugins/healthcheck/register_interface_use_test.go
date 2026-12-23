// Design: docs/architecture/cli/command-namespacing.md -- a feature of the default instance that names an interface
// Related: register_interface_use.go -- the registration this file judges

package healthcheck

import (
	"errors"
	"slices"
	"strings"
	"testing"

	_ "github.com/ze-software/ze/internal/component/bgp/plugins/healthcheck/yang"
	"github.com/ze-software/ze/internal/component/config"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
)

// VALIDATES: AC-17 for the BGP health check: an ip-setup interface of a named
// instance is refused with the path an operator types, the feature and the fix,
// also for a probe that is not the first or is disabled. An interface of the
// default instance is accepted. The schema has the covered leaf.
// PREVENTS: a service address that BGP announces from the default instance and
// that only another instance can reach.
//
// MUTATION: remove the registration, and the covered paths differ. In
// interfaceUseValues return after the first probe, and "second probe" is
// accepted. Skip a probe with disable, and "disabled probe" is accepted.
func TestHealthcheckInterfaceUse(t *testing.T) {
	schema, err := config.YANGSchema()
	if err != nil {
		t.Fatalf("schema: %v", err)
	}
	var covered []string
	for _, use := range ni.InterfaceUses() {
		if use.Feature == "a BGP health check" {
			covered = append(covered, use.SchemaPaths...)
		}
	}
	const leaf = "bgp/healthcheck/probe/ip-setup/interface"
	if !slices.Equal(covered, []string{leaf}) {
		t.Fatalf("a BGP health check covers %q, want %q", covered, leaf)
	}
	if _, err := schema.Lookup(leaf); err != nil {
		t.Fatalf("the schema has no %s: %v", leaf, err)
	}

	registry, err := ni.NewRegistry([]ni.Instance{{Name: "red", TableID: 1001, Interfaces: []string{"eth0"}}})
	if err != nil {
		t.Fatalf("registry: %v", err)
	}
	judge := func(t *testing.T, lines string) error {
		t.Helper()
		tree, err := config.NewSetParser(schema).Parse(lines)
		if err != nil {
			t.Fatalf("parse %s: %v", lines, err)
		}
		return ni.ValidateInterfaceUses(registry, tree.ToPluginMap(), []string{"ethernet"})
	}

	const web = "bgp healthcheck probe web ip-setup interface"
	for name, before := range map[string]string{
		"one probe":      "",
		"second probe":   "set bgp healthcheck probe dns ip-setup interface lo\n",
		"disabled probe": "set bgp healthcheck probe web disable true\n",
	} {
		t.Run(name, func(t *testing.T) {
			refusal, ok := errors.AsType[*opererr.Error](judge(t, before+"set "+web+" eth0"))
			if !ok {
				t.Fatal("want an operator refusal")
			}
			if want := web + `: interface "eth0" belongs to network instance red`; !strings.HasPrefix(refusal.Problem(), want) {
				t.Errorf("problem %q, want %q", refusal.Problem(), want)
			}
			if want := "a BGP health check works in the default network instance only"; refusal.Why() != want {
				t.Errorf("why %q, want %q", refusal.Why(), want)
			}
			if want := "delete network instance red interface eth0"; refusal.Fix() != want {
				t.Errorf("fix %q, want %q", refusal.Fix(), want)
			}
			if err := judge(t, before+"set "+web+" eth2"); err != nil {
				t.Errorf("eth2 is in the default instance and is refused: %v", err)
			}
		})
	}
}

// VALIDATES: a config with no BGP, no health check or no interface gives the
// check no value. The name of a probe is quoted in the path when a command needs
// it.
// PREVENTS: an empty name compared with the interfaces of an instance, and a path
// that an operator cannot type.
//
// MUTATION: in interfaceUseValues remove the check of an empty name, and the last
// two rows answer a value. Write probe.Key without QuoteCommandWord, and the path
// has no quotes.
func TestHealthcheckInterfaceUseValues(t *testing.T) {
	probe := func(setup map[string]any) map[string]any {
		return map[string]any{"bgp": map[string]any{"healthcheck": map[string]any{"probe": map[string]any{
			"to lab": map[string]any{"ip-setup": setup},
		}}}}
	}
	for name, root := range map[string]map[string]any{
		"no BGP":          {},
		"no health check": {"bgp": map[string]any{}},
		"no interface":    probe(map[string]any{}),
		"empty interface": probe(map[string]any{"interface": ""}),
	} {
		if got := interfaceUseValues(root); len(got) != 0 {
			t.Errorf("%s: names %+v, want nothing", name, got)
		}
	}

	want := []ni.InterfaceUseValue{{Value: "lo", Path: `bgp healthcheck probe "to lab" ip-setup interface`}}
	if got := interfaceUseValues(probe(map[string]any{"interface": "lo"})); !slices.Equal(got, want) {
		t.Errorf("names %+v, want %+v", got, want)
	}
}
