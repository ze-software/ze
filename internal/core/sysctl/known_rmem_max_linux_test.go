//go:build linux

package sysctl

import "testing"

// VALIDATES: net.core.rmem_max is registered as a bounded 1..2147483647 Linux
// sysctl key so VPP floor checks and operator configs validate values against
// the kernel range.
// PREVENTS: out-of-range or unvalidated net.core.rmem_max values passing config validation.
func TestRmemMaxIsAKnownBoundedKey(t *testing.T) {
	def, ok := Lookup("net.core.rmem_max")
	if !ok {
		t.Fatal("net.core.rmem_max is not registered")
	}
	if def.Type != TypeIntRange {
		t.Fatalf("net.core.rmem_max has type %v, want TypeIntRange", def.Type)
	}
	if def.Min != 1 || def.Max != 2147483647 {
		t.Fatalf("net.core.rmem_max range = [%d, %d], want [1, 2147483647]", def.Min, def.Max)
	}
	for _, good := range []string{"1", "67108864", "2147483647"} {
		if err := Validate("net.core.rmem_max", good); err != nil {
			t.Errorf("net.core.rmem_max=%s refused: %v", good, err)
		}
	}
	for _, bad := range []string{"0", "-1", "2147483648", "abc"} {
		if err := Validate("net.core.rmem_max", bad); err == nil {
			t.Errorf("net.core.rmem_max=%s accepted, want error", bad)
		}
	}
}
