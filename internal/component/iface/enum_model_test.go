package iface

import (
	"slices"
	"testing"

	configyang "github.com/ze-software/ze/internal/component/config/yang"
)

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

// TestCreatableTypesMatchTheModel ties the interface types an operator can ask
// Ze to create to the type keywords `create interface` offers.
//
// The model tells a type keyword from the other children of `create
// interface`. A type keyword is a grouping node with no ze:command of its own,
// and its `name` selector is the command that creates the interface (`create
// interface dummy name <n>`). The `unit` and `address` children each carry a
// ze:command of their own and act on an interface that already exists, so they
// name no type. A grouping child with no creating `name` selector fails the
// test rather than being skipped.
//
// VALIDATES: the type keywords under `create interface` name exactly the three
// exported creatable types, and each is a type Ze supports.
// PREVENTS: a type the command offers that the backend cannot create, and a
// creatable type no command names.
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
			// A command of its own (unit, address) acts on an interface that
			// already exists, so it names no type to create.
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
