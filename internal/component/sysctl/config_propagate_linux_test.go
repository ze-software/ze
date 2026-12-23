//go:build linux

package sysctl

import (
	"maps"
	"slices"
	"testing"
)

// VALIDATES: a commit that adds the global IPv6 forwarding setting and the one of a device writes
// the global one first and each once, and a later commit gives both their values from before Ze.
// PREVENTS: the copy of the global value being saved as the original of the device, which then
// keeps forwarding after its setting is gone.
// MUTATION: with saveOriginal back in the write loop, the device ends at 1. With the write loop
// in map order, a device that comes first is written twice; with both, every order is red.
func TestAddedForwardingSettingsSaveTheDeviceOriginalFirst(t *testing.T) {
	const global, device = "net.ipv6.conf.all.forwarding", "net.ipv6.conf.aa0.forwarding"
	s, pb := newPropagatingStore(map[string]string{global: "0", device: "0"})
	if _, errs := s.applyConfig(map[string]string{device: "0", global: "1"}); len(errs) > 0 {
		t.Fatalf("both added: %v", errs)
	}
	if want := []string{global + "=1", device + "=0"}; !slices.Equal(pb.writes, want) {
		t.Errorf("writes = %v, want %v", pb.writes, want)
	}
	if _, errs := s.applyConfig(nil); len(errs) > 0 {
		t.Fatalf("both removed: %v", errs)
	}
	for _, key := range []string{global, device} {
		if pb.values[key] != "0" {
			t.Errorf("%s = %s after the removal, want 0", key, pb.values[key])
		}
	}
}

// VALIDATES: a commit that replaces the global forwarding setting by the one of a device saves
// the value the device had without the global one, and a rollback gives the old state back.
// PREVENTS: the value that Ze's own global setting put into the device being saved as its
// original, and a rollback that leaves the device off while the global setting is on.
// MUTATION: saving the originals before the removals are settled leaves the device at 1.
// Removing the second sort in rollbackConfig leaves it at 0 after the rollback.
func TestDeviceForwardingReplacesTheGlobalSetting(t *testing.T) {
	const global, device = "net.ipv6.conf.all.forwarding", "net.ipv6.conf.aa0.forwarding"
	s, pb := newPropagatingStore(map[string]string{global: "0", device: "0"})
	if _, errs := s.applyConfig(map[string]string{global: "1"}); len(errs) > 0 {
		t.Fatalf("global setting: %v", errs)
	}
	before := maps.Clone(pb.values)
	snapshot := s.snapshotConfig()
	if _, errs := s.applyConfig(map[string]string{device: "1"}); len(errs) > 0 {
		t.Fatalf("replaced: %v", errs)
	}
	if err := s.rollbackConfig(snapshot); err != nil {
		t.Fatalf("rollback: %v", err)
	}
	if !maps.Equal(pb.values, before) {
		t.Errorf("after the rollback the kernel has %v, want %v", pb.values, before)
	}

	if _, errs := s.applyConfig(map[string]string{device: "1"}); len(errs) > 0 {
		t.Fatalf("replaced again: %v", errs)
	}
	if _, errs := s.applyConfig(nil); len(errs) > 0 {
		t.Fatalf("removed: %v", errs)
	}
	if pb.values[device] != "0" {
		t.Errorf("%s = %s after the removal, want 0", device, pb.values[device])
	}
}
