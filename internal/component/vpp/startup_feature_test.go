// Design: docs/research/vpp-deployment-reference.md -- registered startup requirements

package vpp

import (
	"bytes"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// A selected contribution reaches the actual startup renderer without adding
// a feature-specific field or branch there. Registration owns its input slices.
func TestStartupFeatureRegistrationOwnsDeclaration(t *testing.T) {
	var registrations startupFeatureRegistry
	flags := []string{"control-punt"}
	roots := []string{"probe"}
	feature, err := registrations.register("probe", StartupFeature{Plugin: "probe_plugin.so", Section: "probe",
		Flags: flags, ConfigReads: roots, Enabled: func(tree *config.Tree) (bool, error) { return tree.GetContainer("probe") != nil, nil }})
	if err != nil {
		t.Fatal(err)
	}
	flags[0] = "changed"
	roots[0] = "changed"
	if !reflect.DeepEqual(feature.reads, []string{"probe"}) {
		t.Fatalf("read roots=%v", feature.reads)
	}
	settings, err := parseStartupSections([]sdk.ConfigSection{
		{Root: "vpp", Data: `{"vpp":{"enabled":"true"}}`},
		{Root: "probe", Data: `{"probe":{}}`},
	}, registrations.snapshot())
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := GenerateStartupConf(&out, settings, testHostInventory()); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"plugin probe_plugin.so {\n    enable\n  }", "probe {\n  control-punt\n}"} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("missing %q:\n%s", want, out.String())
		}
	}
	if strings.Contains(out.String(), "changed") {
		t.Fatal("registered declaration retained a mutable caller slice")
	}
}

// An inactive registration does not load a plugin or section accidentally.
func TestStartupFeatureUnselectedDoesNotRender(t *testing.T) {
	var registrations startupFeatureRegistry
	_, err := registrations.register("probe", StartupFeature{Plugin: "probe_plugin.so", Section: "probe",
		Enabled: func(*config.Tree) (bool, error) { return false, nil }})
	if err != nil {
		t.Fatal(err)
	}
	settings, err := parseStartupSections([]sdk.ConfigSection{{Root: "vpp", Data: `{"vpp":{"enabled":"true"}}`}}, registrations.snapshot())
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := GenerateStartupConf(&out, settings, testHostInventory()); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), "probe") {
		t.Fatal("unselected startup feature was rendered")
	}
}

// A predicate's refusal must survive parsing; no partially selected settings
// are published after a failed prerequisite.
func TestStartupFeaturePredicateFailureRefusesSettings(t *testing.T) {
	want := errors.New("required control plane is disabled")
	feature, err := newStartupFeature("probe", StartupFeature{Plugin: "probe_plugin.so", Section: "probe",
		Enabled: func(*config.Tree) (bool, error) { return false, want }})
	if err != nil {
		t.Fatal(err)
	}
	settings, err := parseStartupSections(nil, []startupFeature{feature})
	if !errors.Is(err, want) {
		t.Fatalf("refusal=%v", err)
	}
	if settings != nil {
		t.Fatal("failed prerequisite published settings")
	}
}

// Raw declarations cannot inject VPP syntax or publish a missing callback.
func TestStartupFeatureRejectsMalformedRegistration(t *testing.T) {
	valid := func() StartupFeature {
		return StartupFeature{Plugin: "probe_plugin.so", Section: "probe", Enabled: func(*config.Tree) (bool, error) { return true, nil }}
	}
	for _, point := range []string{"name", "plugin", "section", "flag", "root", "owned root", "predicate"} {
		t.Run(point, func(t *testing.T) {
			input := valid()
			name := "probe"
			switch point {
			case "name":
				name = "bad name"
			case "plugin":
				input.Plugin = "bad.so { enable }"
			case "section":
				input.Section = "bad section"
			case "flag":
				input.Flags = []string{"flag\nother"}
			case "root":
				input.ConfigReads = []string{"bad root"}
			case "owned root":
				input.ConfigReads = []string{"vpp"}
			case "predicate":
				input.Enabled = nil
			default:
				panic("BUG: unknown registration test case")
			}
			if _, err := newStartupFeature(name, input); err == nil {
				t.Fatal("malformed registration accepted")
			}
		})
	}
}

// One plugin can supply independent registered sections; it is enabled once,
// while a second declaration of a core section refuses the generated config.
func TestStartupFeatureOutputOwnership(t *testing.T) {
	for _, collision := range []bool{false, true} {
		t.Run(fmt.Sprint(collision), func(t *testing.T) {
			section := "second"
			if collision {
				section = "unix"
			}
			features := make([]startupFeature, 0, 2)
			for index, name := range []string{"first", section} {
				feature, err := newStartupFeature(fmt.Sprintf("probe%d", index), StartupFeature{
					Plugin: "probe_plugin.so", Section: name, Enabled: func(*config.Tree) (bool, error) { return true, nil },
				})
				if err != nil {
					t.Fatal(err)
				}
				features = append(features, feature)
			}
			settings, err := parseStartupSections([]sdk.ConfigSection{{Root: "vpp", Data: `{"vpp":{"enabled":"true"}}`}}, features)
			if err != nil {
				t.Fatal(err)
			}
			var out bytes.Buffer
			err = GenerateStartupConf(&out, settings, testHostInventory())
			if collision {
				if err == nil {
					t.Fatal("duplicate core section accepted")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if count := strings.Count(out.String(), "plugin probe_plugin.so"); count != 1 {
				t.Fatalf("plugin blocks=%d", count)
			}
			for _, want := range []string{"first {", "second {"} {
				if !strings.Contains(out.String(), want) {
					t.Fatalf("missing %q", want)
				}
			}
		})
	}
}

// A failed delivery registration is not visible, a successful one adds its read
// roots to the VPP plugin, and its name cannot be overwritten by a second
// declaration. The test runs RegisterStartupFeature itself, against the real
// plugin registry: sealing that registry is what makes the read root fail.
func TestStartupFeatureRegistrationFailureDoesNotPublish(t *testing.T) {
	const name, root, otherRoot = "probe", "probe", "probe-other"
	saved := registry.Snapshot()
	t.Cleanup(func() {
		registry.Restore(saved)
		startupFeatures.withdraw(name)
	})
	published := func() bool {
		return slices.ContainsFunc(startupFeatures.snapshot(), func(feature startupFeature) bool {
			return feature.section == name
		})
	}
	input := StartupFeature{Plugin: "probe_plugin.so", Section: name, ConfigReads: []string{root}, Enabled: func(*config.Tree) (bool, error) { return true, nil }}

	open := registry.Snapshot()
	registry.Seal()
	if err := RegisterStartupFeature(name, input); !errors.Is(err, registry.ErrRegistrySealed) {
		t.Fatalf("registration=%v, want the sealed refusal of its read root", err)
	}
	if published() {
		t.Fatal("failed read-root registration published the feature")
	}

	registry.Restore(open)
	if err := RegisterStartupFeature(name, input); err != nil {
		t.Fatal(err)
	}
	if !published() {
		t.Fatal("the registered feature is not published")
	}
	if reads := registry.Lookup(componentVPP).ConfigReads; !slices.Contains(reads, root) {
		t.Fatalf("VPP plugin config reads=%v, want %q among them", reads, root)
	}

	input.ConfigReads = []string{otherRoot}
	if err := RegisterStartupFeature(name, input); err == nil {
		t.Fatal("duplicate registration accepted")
	}
	if reads := registry.Lookup(componentVPP).ConfigReads; slices.Contains(reads, otherRoot) {
		t.Fatalf("duplicate reached read registration: %v", reads)
	}
	if !published() {
		t.Fatal("the refused duplicate withdrew the registered feature")
	}
}

// Two delivered sections cannot silently replace one another's root.
func TestStartupFeatureDuplicateConfigRootRefused(t *testing.T) {
	settings, err := parseStartupSections([]sdk.ConfigSection{
		{Root: "vpp", Data: `{"vpp":{"enabled":"true"}}`},
		{Root: "vpp", Data: `{"vpp":{"enabled":"false"}}`},
	}, nil)
	if err == nil {
		t.Fatal("duplicate root accepted")
	}
	if settings != nil {
		t.Fatal("duplicate root published settings")
	}
}

// A plugin that reads no startup.conf section is loaded and nothing else is
// written for it: the generated file differs from the unselected one by the
// plugin line alone.
//
// VALIDATES: AC-11 (a feature whose plugin needs no section can register).
// PREVENTS: an empty section name rendered as a nameless block, which VPP
// refuses at startup.
func TestStartupFeatureWithoutSection(t *testing.T) {
	render := func(selected bool) string {
		t.Helper()
		feature, err := newStartupFeature("probe", StartupFeature{Plugin: "probe_plugin.so",
			Enabled: func(*config.Tree) (bool, error) { return selected, nil }})
		if err != nil {
			t.Fatal(err)
		}
		settings, err := parseStartupSections([]sdk.ConfigSection{{Root: "vpp", Data: `{"vpp":{"enabled":"true"}}`}}, []startupFeature{feature})
		if err != nil {
			t.Fatal(err)
		}
		var out bytes.Buffer
		if err := GenerateStartupConf(&out, settings, testHostInventory()); err != nil {
			t.Fatal(err)
		}
		return out.String()
	}
	const line = "  plugin probe_plugin.so {\n    enable\n  }\n"
	selected := render(true)
	if count := strings.Count(selected, line); count != 1 {
		t.Fatalf("plugin blocks=%d:\n%s", count, selected)
	}
	if unselected := render(false); strings.Replace(selected, line, "", 1) != unselected {
		t.Fatalf("a feature without a section wrote more than its plugin:\n%s\nunselected:\n%s", selected, unselected)
	}
}

// Flags without a section have nowhere to go, so registration refuses them
// instead of dropping them.
func TestStartupFeatureFlagsNeedSection(t *testing.T) {
	_, err := newStartupFeature("probe", StartupFeature{Plugin: "probe_plugin.so", Flags: []string{"control-punt"},
		Enabled: func(*config.Tree) (bool, error) { return true, nil }})
	if err == nil {
		t.Fatal("flags without a section were accepted")
	}
}

// TestARemovedVPPBlockMeansNoVPP proves that a commit that removes the vpp block is read as a
// config without VPP, and that a section of another shape is still refused.
//
// PREVENTS: "config section missing 'vpp' root" for an operator who moves the router from VPP to
// the kernel by deleting the block, found by TestVRRPFollowsTheCardBackToLinux.
// MUTATION: call ParseConfigSection for an empty section in parseStartupSections.
func TestARemovedVPPBlockMeansNoVPP(t *testing.T) {
	for _, data := range []string{"", "{}"} {
		settings, present, err := parseVPPTransaction([]sdk.ConfigSection{
			{Root: "vpp", Data: data},
			{Root: "interface", Data: `{"interface":{"backend":"kernel"}}`},
		})
		if err != nil {
			t.Errorf("section %q: %v", data, err)
			continue
		}
		if !present {
			t.Errorf("section %q: the commit does not reach VPP, so VPP would go on", data)
			continue
		}
		if settings.Enabled {
			t.Errorf("section %q: VPP is still wanted", data)
		}
	}
	if _, _, err := parseVPPTransaction([]sdk.ConfigSection{{Root: "vpp", Data: `{"not-vpp":{}}`}}); err == nil {
		t.Error("a section with another root is accepted")
	}
}
