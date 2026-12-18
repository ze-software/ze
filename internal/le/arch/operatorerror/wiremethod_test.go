// VALIDATES: the operator-error scan reads the wire methods of a registration
// literal that stands for several RPCs (one per element of the list its loop
// walks, one per call of the function it sits in), judges the returns of the
// handler each registers, and reads none it would have to guess.
// PREVENTS: an RPC the runtime registry holds and the registry comparison
// cannot match to the literal that registers it, and a wire method credited
// to a literal that does not register it, which would hide a missed one.
package archoperatorerror

import (
	"slices"
	"testing"
)

// wiresTree is a tree of one plugin whose registrations name their wire
// method one step away from the literal.
const wiresTree = "testdata/wiremethods"

// wiresPackage is the import path the fixture plugin has in its tree.
const wiresPackage = modulePath + "/internal/plugins/wires"

// scanWires scans the wire-method fixture tree.
func scanWires(t *testing.T) Inventory {
	t.Helper()
	inventory, err := Scan(wiresTree)
	if err != nil {
		t.Fatalf("Scan: %v", err)
	}
	return inventory
}

// requireWires holds that exactly one registration names the handler, that
// its wire methods are want in order, that each is one the registry comparison
// matches, and that the plain refusal of the handler is a site of the scan.
func requireWires(t *testing.T, handler, refusal string, want []string) {
	t.Helper()
	inventory := scanWires(t)
	matched := 0
	for _, registration := range inventory.Registrations {
		if !slices.Contains(registration.Handlers, handler) {
			continue
		}
		if !slices.Equal(registration.WireMethods, want) {
			continue
		}
		matched++
	}
	if matched != 1 {
		t.Errorf("registrations of %s with wire methods %v = %d, want 1: %+v", handler, want, matched, inventory.Registrations)
	}
	for _, method := range want {
		if !readByScan(inventory, method, wiresPackage) {
			t.Errorf("readByScan(%s) = false, want true", method)
		}
	}
	if site := siteOf(t, inventory.Sites, handler, refusal); site.Status != StatusPlain {
		t.Errorf("%s: status %s, want plain", handler, site.Status)
	}
}

// TestOperatorErrorReadsAListACallReturns holds the shape of
// internal/component/bgp/plugins/cmd/rib rib.go positionalRPCs: a loop over a
// variable a call filled, the elements keyed in any order. The element whose
// wire method is computed names none.
func TestOperatorErrorReadsAListACallReturns(t *testing.T) {
	requireWires(t, "forwardKeyed (returned func literal)", "keyed refused",
		[]string{"ze-wires:keyed-one", "ze-wires:keyed-two"})
}

// TestOperatorErrorReadsAnUnkeyedListInPlace holds the shape of
// internal/component/bgp/plugins/cmd/peer register_reset.go: a loop over a
// literal whose elements give their fields by position, the handler a method
// of the element.
func TestOperatorErrorReadsAnUnkeyedListInPlace(t *testing.T) {
	requireWires(t, "unkeyedRow.handle", "unkeyed refused",
		[]string{"ze-wires:unkeyed-one", "ze-wires:unkeyed-two"})
}

// TestOperatorErrorReadsTheArgumentsOfABuilder holds the shape of
// internal/component/sysctl register_commands.go showSysctlRPC: a function
// that builds one registration from its parameter, called once per RPC with a
// literal or a constant. The call that computes its argument names none.
func TestOperatorErrorReadsTheArgumentsOfABuilder(t *testing.T) {
	requireWires(t, "proxyRPC (func literal)", "proxy refused",
		[]string{"ze-wires:proxy-one", "ze-wires:proxy-two"})
}

// TestOperatorErrorReadsAListAPackageVariableHolds holds the table form: a
// loop over a package-level list.
func TestOperatorErrorReadsAListAPackageVariableHolds(t *testing.T) {
	requireWires(t, "forwardKeyed (returned func literal)", "keyed refused", []string{"ze-wires:held"})
}

// TestOperatorErrorReadsNoRewrittenWireMethod holds that a wire method the
// code replaced, or computed, is credited to no registration, so the registry
// comparison still reports the RPC as missed.
func TestOperatorErrorReadsNoRewrittenWireMethod(t *testing.T) {
	inventory := scanWires(t)
	for _, method := range []string{"ze-wires:rewritten-row", "ze-wires:rewritten-param", "ze-wires:computed", "ze-wires:absent"} {
		if readByScan(inventory, method, wiresPackage) {
			t.Errorf("readByScan(%s) = true, want false: %+v", method, inventory.Registrations)
		}
	}
	if len(inventory.Registrations) != 6 {
		t.Errorf("registrations = %d, want 6: %+v", len(inventory.Registrations), inventory.Registrations)
	}
}
