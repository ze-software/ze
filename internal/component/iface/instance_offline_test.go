package iface

import (
	"errors"
	"testing"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/vrfnet"
)

// listedDevices lists VRF devices and nothing else.
type listedDevices struct {
	Backend
	InstanceBackend
	devices []InstanceDevice
	err     error
}

func (b *listedDevices) ListInstanceDevices() ([]InstanceDevice, error) { return b.devices, b.err }

// unableBackend cannot read VRF devices.
type unableBackend struct{ Backend }

// VALIDATES: the instances of a process with no running config are the VRF devices that
// Ze marked, each with its table. A failed list names the command that shows the devices.
// PREVENTS: a VRF device of another program taken for an instance, and a failed read taken
// for a router that has no instance.
//
// MUTATION: take the test of the alias, or that of err, out of markedInstances.
func TestKernelInstancesFromMarkedDevices(t *testing.T) {
	registry, err := markedInstances(&listedDevices{devices: []InstanceDevice{
		{Name: "red", Alias: vrfnet.OwnedAliasPrefix + "red", Table: 1001},
		{Name: "hand", Table: 1002},
	}})
	if err != nil {
		t.Fatal(err)
	}
	refs := registry.NamedRefs()
	if len(refs) != 1 {
		t.Fatalf("instances = %+v, want red alone", refs)
	}
	if refs[0].Name() != "red" || refs[0].TableID() != 1001 {
		t.Errorf("red = %+v, want table 1001", refs[0])
	}

	unread := errors.New("the list of the links failed")
	_, err = markedInstances(&listedDevices{err: unread})
	if !errors.Is(err, unread) {
		t.Errorf("a failed list answered %v", err)
	}
	refusal, isRefusal := errors.AsType[*opererr.Error](err)
	if !isRefusal || refusal.Fix() != fixListVRF {
		t.Errorf("a failed list does not name %q: %v", fixListVRF, err)
	}
	if _, err := markedInstances(&unableBackend{}); err == nil {
		t.Error("a backend that reads no VRF device answered the instances")
	}
}
