//go:build linux

package sysctl

import "testing"

// VALIDATES: kernel.numa_balancing is registered as a bounded 0..1 Linux sysctl
// key so VPP and operator configs validate values against the kernel range.
// PREVENTS: silent acceptance of out-of-range kernel.numa_balancing values.
func TestNUMABalancingIsAKnownBoundedKey(t *testing.T) {
	def, ok := Lookup("kernel.numa_balancing")
	if !ok {
		t.Fatal("kernel.numa_balancing is not registered")
	}
	if def.Type != TypeIntRange {
		t.Fatalf("kernel.numa_balancing has type %v, want TypeIntRange", def.Type)
	}
	if def.Min != 0 || def.Max != 1 {
		t.Fatalf("kernel.numa_balancing range = [%d, %d], want [0, 1]", def.Min, def.Max)
	}
	for _, good := range []string{"0", "1"} {
		if err := Validate("kernel.numa_balancing", good); err != nil {
			t.Errorf("kernel.numa_balancing=%s refused: %v", good, err)
		}
	}
	for _, bad := range []string{"-1", "2", "off"} {
		if err := Validate("kernel.numa_balancing", bad); err == nil {
			t.Errorf("kernel.numa_balancing=%s accepted, want error", bad)
		}
	}
}
