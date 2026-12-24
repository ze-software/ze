package cli

import (
	"errors"
	"sync"
	"testing"

	ifacepkg "github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/core/vrfnet"
)

// deviceBackend lists VRF devices and nothing else.
type deviceBackend struct {
	ifacepkg.Backend
	ifacepkg.InstanceBackend
	devices []ifacepkg.InstanceDevice
	err     error
}

func (b *deviceBackend) ListInstanceDevices() ([]ifacepkg.InstanceDevice, error) {
	return b.devices, b.err
}

// Close does nothing.
func (b *deviceBackend) Close() error { return nil }

// plainBackend cannot read VRF devices.
type plainBackend struct{ ifacepkg.Backend }

// Close does nothing.
func (b *plainBackend) Close() error { return nil }

const deviceBackendName = "instance-devices-test"

var (
	registerDeviceBackend sync.Once
	activeDeviceBackend   ifacepkg.Backend
)

// loadDeviceBackend makes b the interface backend until the test ends. The test MUST NOT be
// parallel, because the backend belongs to the process.
func loadDeviceBackend(t *testing.T, b ifacepkg.Backend) {
	t.Helper()
	registerDeviceBackend.Do(func() {
		if err := ifacepkg.RegisterBackend(deviceBackendName, func() (ifacepkg.Backend, error) { return activeDeviceBackend, nil }); err != nil {
			t.Fatal(err)
		}
	})
	activeDeviceBackend = b
	if err := ifacepkg.LoadBackend(deviceBackendName); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := ifacepkg.CloseBackend(); err != nil {
			t.Errorf("close the interface backend: %v", err)
		}
	})
}

// VALIDATES: `ze interface network instance red routes` finds the table of red from the
// VRF device Ze marked, and every other subcommand is refused in an instance.
// PREVENTS: routes of the main table under the name of an instance: for a device that is
// not Ze's, for an unknown name, for a failed read, and for a subcommand that reads the
// whole host.
//
// MUTATION: take the test of the alias out of iface.markedInstances, or the test of subcmdRoutes
// out of Run.
func TestKernelInstance(t *testing.T) {
	loadDeviceBackend(t, &deviceBackend{devices: []ifacepkg.InstanceDevice{
		{Name: "red", Alias: vrfnet.OwnedAliasPrefix + "red", Table: 1001},
		{Name: "hand", Table: 1002},
	}})
	red, err := kernelInstance("red")
	if err != nil {
		t.Fatal(err)
	}
	if red.Name() != "red" || red.TableID() != 1001 {
		t.Errorf("red = %+v, want table 1001", red)
	}
	for _, name := range []string{"hand", "green"} {
		got, refusal := kernelInstance(name)
		if refusal == nil {
			t.Errorf("%s was answered as instance %+v", name, got)
			continue
		}
		// `show network instance` needs a daemon, and this command runs without one.
		if refusal.Fix() != fixListVRF {
			t.Errorf("the refusal of %s has the fix %q, want %q", name, refusal.Fix(), fixListVRF)
		}
	}

	unread := errors.New("the list of the links failed")
	loadDeviceBackend(t, &deviceBackend{err: unread})
	if _, err := kernelInstance("red"); !errors.Is(err, unread) {
		t.Errorf("a failed list of the devices: %v", err)
	}
	loadDeviceBackend(t, &plainBackend{})
	if _, err := kernelInstance("red"); err == nil {
		t.Error("a backend that reads no VRF device answered an instance")
	}
	if got := Run([]string{"network", "instance", "red", subcmdNeighbors}); got != 1 {
		t.Errorf("neighbors in an instance ended with %d, want 1", got)
	}
}
