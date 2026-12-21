package iface

import (
	"slices"
	"testing"

	"github.com/ze-software/ze/internal/component/command"
	configyang "github.com/ze-software/ze/internal/component/config/yang"
)

// createInterfaceSelector is the keyword `create interface name <n>` types
// before the name of an interface that already exists. It is also the leaf
// that holds that name.
const createInterfaceSelector = "name"

// TestNeighborFamilyTokensMatchTheModel checks that the retired path leaf
// show/neighbor/family is absent from the YANG schema (neighbor family is now
// selected via `| limit family <af>`), and that ParseNeighborFamily accepts
// every known family token and rejects unknown values.
//
// VALIDATES: show/neighbor/family is absent from YANG, every known token
// parses, and unknown tokens are rejected.
// PREVENTS: a retired YANG path leaf creeping back or a family token drifting
// out of ParseNeighborFamily.
func TestNeighborFamilyTokensMatchTheModel(t *testing.T) {
	if declared, err := configyang.EnumValues("show/neighbor/family"); err == nil {
		t.Fatalf("show/neighbor/family must be absent after moving family to | limit family, still declared %v", declared)
	}

	known := []string{neighborTokenAll, neighborTokenAny, neighborTokenIPv4, neighborTokenIPv6}
	for _, token := range known {
		if _, ok := ParseNeighborFamily(token); !ok {
			t.Errorf("ParseNeighborFamily refuses known family token %q", token)
		}
	}
	if _, ok := ParseNeighborFamily("ipv7"); ok {
		t.Error("ParseNeighborFamily accepted an unknown family token")
	}
}

// TestRPFModesMatchTheModel ties the reverse-path modes the config parser reads
// to the enumeration of the rpf-check leaf.
//
// The Go side is the declaration: each mode is paired with the value Ze writes
// to net.ipv4.conf.<iface>.rp_filter, which the schema states in prose and
// cannot enforce.
//
// VALIDATES: every value of the enumeration at the rpf-check leaf parses to a
// mode, and a value outside it does not.
// PREVENTS: a mode added to the schema that an operator commits and the config
// parser then refuses, leaving the interface with the kernel default.
func TestRPFModesMatchTheModel(t *testing.T) {
	const path = "interface/ethernet/unit/ipv4/rpf-check"

	declared, err := configyang.EnumValues(path)
	if err != nil {
		t.Fatalf("read the enumeration at %s: %v", path, err)
	}
	if len(declared) == 0 {
		t.Fatalf("the model declares no mode at %s", path)
	}

	for _, mode := range declared {
		if _, ok := parseRPFMode(mode); !ok {
			t.Errorf("the model declares rpf-check %q and parseRPFMode refuses it", mode)
		}
	}
	if _, ok := parseRPFMode("reverse"); ok {
		t.Error("parseRPFMode accepted a mode the model does not declare")
	}
}

// TestBondNamesMatchTheModel ties the bond names Ze parses and prints to the
// enumeration of the leaf each is read from. The Go side pairs a name with the
// value a backend turns into a kernel or VPP number, which the schema cannot
// state.
//
// VALIDATES: each name a leaf declares parses to a value that prints it back,
// the leaf declares as many names as Ze has values, and an unknown name is
// refused.
// PREVENTS: a bond option an operator commits and the config parser refuses, or
// a value Ze holds that no config can carry.
func TestBondNamesMatchTheModel(t *testing.T) {
	for _, c := range []struct {
		path string
		// last is the highest value of the type. Zero is "not set", so it is
		// also how many names the leaf must declare.
		last  int
		again func(string) (string, bool)
	}{
		{"interface/bond/mode", int(BondModeBalanceRR), func(name string) (string, bool) {
			value, ok := ParseBondMode(name)
			return value.String(), ok
		}},
		{"interface/bond/hash-policy", int(BondHashPolicyVLANSrcMAC), func(name string) (string, bool) {
			value, ok := ParseBondHashPolicy(name)
			return value.String(), ok
		}},
		{"interface/bond/lacp/select", int(BondLACPSelectCount), func(name string) (string, bool) {
			value, ok := ParseBondLACPSelect(name)
			return value.String(), ok
		}},
		{"interface/bond/primary-reselect", int(BondPrimaryReselectFailure), func(name string) (string, bool) {
			value, ok := ParseBondPrimaryReselect(name)
			return value.String(), ok
		}},
	} {
		t.Run(c.path, func(t *testing.T) {
			declared, err := configyang.EnumValues(c.path)
			if err != nil {
				t.Fatalf("read the enumeration at %s: %v", c.path, err)
			}
			if len(declared) != c.last {
				t.Errorf("the model declares %d names at %s and Ze has %d values: %v", len(declared), c.path, c.last, declared)
			}
			for _, name := range declared {
				got, ok := c.again(name)
				if !ok {
					t.Errorf("the model declares %q and its parser refuses it", name)
				}
				if got != name {
					t.Errorf("%q parses to a value that prints %q", name, got)
				}
			}
			if _, ok := c.again("no-such-name"); ok {
				t.Error("the parser accepted a name the model does not declare")
			}
		})
	}
}

// TestCreatableTypesMatchTheModel ties the interface types an operator can ask
// Ze to create to the type keywords `create interface` offers.
//
// The model tells a type keyword from the other children of `create
// interface`. A type keyword is a grouping node with no ze:command of its own,
// and its `name` selector is the command that creates the interface (`create
// interface dummy name <n>`). The `name` child is the selector of an interface
// that already exists (`create interface name <n> unit <vid>`, grammar rule
// R11): it runs no command, and every child under it is a command that takes
// the interface name typed after the keyword `name`, so it names no type. A
// child with a ze:command of its own would act on an existing interface too.
// Any other grouping child, and a `name` child that is not such a selector,
// fails the test rather than being skipped.
//
// VALIDATES: the type keywords under `create interface` name exactly the three
// exported creatable types, each is a type Ze supports, and the `name`
// selector holds only commands that read the interface name.
// PREVENTS: a type the command offers that the backend cannot create, a
// creatable type no command names, and a grouping child that is neither a
// type keyword nor the existing-interface selector passing unnoticed.
func TestCreatableTypesMatchTheModel(t *testing.T) {
	schema, err := configyang.DefaultLoader()
	if err != nil {
		t.Fatalf("load the YANG model: %v", err)
	}
	tree := configyang.BuildCommandTree(schema)
	if tree == nil {
		t.Fatal("the YANG model builds no command tree")
	}
	createNode := tree.Children["create"]
	if createNode == nil {
		t.Fatal("the command tree has no create verb")
	}
	interfaceNode := createNode.Children["interface"]
	if interfaceNode == nil {
		t.Fatal("the command tree has no create interface")
	}

	var declared []string
	for keyword, child := range interfaceNode.Children {
		if child.WireMethod != "" {
			// A command of its own acts on an interface that already exists,
			// so it names no type to create.
			continue
		}
		if keyword == createInterfaceSelector {
			// The existing-interface selector names no type. What it holds is
			// checked instead, so it cannot hide a type keyword.
			assertExistingInterfaceSelector(t, child)
			continue
		}
		selector := child.Children["name"]
		if selector == nil {
			t.Errorf("create interface %s runs no command and has no name selector, so it is neither a type keyword nor a command", keyword)
			continue
		}
		if selector.WireMethod == "" {
			t.Errorf("create interface %s name runs no command, so the type keyword %s creates nothing", keyword, keyword)
			continue
		}
		declared = append(declared, keyword)
	}
	slices.Sort(declared)

	creatable := []string{TypeBridge, TypeDummy, TypeVeth}
	slices.Sort(creatable)
	if !slices.Equal(declared, creatable) {
		t.Errorf("create interface offers the types %v, and the creatable types are %v", declared, creatable)
	}

	supported := SupportedTypes()
	for _, name := range declared {
		if !slices.Contains(supported, name) {
			t.Errorf("the model offers creating %q, which is not an interface type Ze supports", name)
		}
	}
}

// assertExistingInterfaceSelector checks the `create interface name` selector.
// It must hold at least one command and nothing else, no command of its own
// beside them, and no `name` selector that would make it read as a type keyword
// called name. Every command under it must take the mandatory interface name
// typed after the keyword name, which the selector's leaf hands down to it.
func assertExistingInterfaceSelector(t *testing.T, selector *command.Node) {
	t.Helper()
	if _, nested := selector.Children[createInterfaceSelector]; nested {
		t.Errorf("create interface %s holds a %s selector, so it reads as a type keyword called %s",
			createInterfaceSelector, createInterfaceSelector, createInterfaceSelector)
	}
	if len(selector.Children) == 0 {
		t.Errorf("create interface %s holds no command, so it is neither a type keyword nor a command",
			createInterfaceSelector)
	}
	for keyword, child := range selector.Children {
		if child.WireMethod == "" {
			t.Errorf("create interface %s <n> %s runs no command", createInterfaceSelector, keyword)
			continue
		}
		if !readsSelectedInterface(child.ArgDefs) {
			t.Errorf("create interface %s <n> %s does not take the mandatory interface name typed after %s",
				createInterfaceSelector, keyword, createInterfaceSelector)
		}
	}
}

// readsSelectedInterface reports whether defs hold the mandatory interface
// name anchored to the selector keyword.
func readsSelectedInterface(defs []command.ArgDef) bool {
	for i := range defs {
		if defs[i].Name() != createInterfaceSelector {
			continue
		}
		if defs[i].Anchor() != createInterfaceSelector {
			continue
		}
		if defs[i].Mandatory() {
			return true
		}
	}
	return false
}
