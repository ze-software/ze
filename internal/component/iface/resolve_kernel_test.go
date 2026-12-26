// Design: docs/architecture/iface/logical-name-resolution.md -- the index for a route of Linux
// Related: resolve_kernel.go -- ResolveLinuxIndex, under test

package iface

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// outsideBackend is a backend whose interfaces are not Linux devices.
type outsideBackend struct {
	*fakeBackend
	linux map[int]int
}

var errOutside = errors.New("no Linux device")

func (b *outsideBackend) LinuxControlDevice(index int) (LinuxControlDevice, error) {
	if linux, found := b.linux[index]; found {
		return LinuxControlDevice{Name: "tap-lin", Index: linux}, nil
	}
	return LinuxControlDevice{}, errOutside
}

// VALIDATES: a caller that programs the kernel gets the index of the Linux device, and an error
// where there is none. A backend whose interfaces are Linux devices answers its own index.
// PREVENTS: a route through whatever Linux device has the number VPP gave the interface, which
// "fib kernel" beside "fib vpp" asked for: Linux refused it as unreachable.
//
// MUTATION: answer index before the backend is asked.
func TestResolveLinuxIndexAsksTheBackend(t *testing.T) {
	fake := &fakeBackend{ifaces: map[string]fakeIface{
		"lin-a": {name: "lin-a", linkType: "device", index: 1, state: LinkStateUp},
		"lin-b": {name: "lin-b", linkType: "device", index: 2, state: LinkStateUp},
	}}
	fake.ensureMaps()
	load := func(t *testing.T, b Backend) {
		t.Helper()
		require.NoError(t, RegisterBackend(t.Name(), func() (Backend, error) { return b, nil }))
		require.NoError(t, LoadBackend(t.Name()))
		t.Cleanup(func() { require.NoError(t, CloseBackend()) })
	}
	t.Run("outside Linux", func(t *testing.T) {
		load(t, &outsideBackend{fakeBackend: fake, linux: map[int]int{1: 41}})
		index, err := ResolveLinuxIndex("lin-a")
		require.NoError(t, err)
		assert.Equal(t, 41, index)
		_, err = ResolveLinuxIndex("lin-b")
		require.ErrorIs(t, err, errOutside)
		assert.ErrorContains(t, err, "lin-b")
	})
	t.Run("in Linux", func(t *testing.T) {
		backendsMu.Lock()
		prevFactory, hadFactory := backends[kernelBackendName]
		prevBackend, prevName := activeBackend, activeBackendName
		backends[kernelBackendName] = func() (Backend, error) { return fake, nil }
		backendsMu.Unlock()
		t.Cleanup(func() {
			assert.NoError(t, CloseBackend())
			backendsMu.Lock()
			if hadFactory {
				backends[kernelBackendName] = prevFactory
			} else {
				delete(backends, kernelBackendName)
			}
			activeBackend, activeBackendName = prevBackend, prevName
			activeBackendGeneration++
			backendsMu.Unlock()
		})
		require.NoError(t, LoadBackend(kernelBackendName))
		index, err := ResolveLinuxIndex("lin-a")
		require.NoError(t, err)
		assert.Equal(t, 1, index)
	})
}
