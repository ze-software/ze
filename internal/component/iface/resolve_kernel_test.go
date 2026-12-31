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
	addrs map[string][]AddrInfo
}

func (b *outsideBackend) GetInterface(name string) (*InterfaceInfo, error) {
	info, err := b.GetLink(name)
	if err != nil {
		return nil, err
	}
	if extra, ok := b.addrs[name]; ok {
		info.Addresses = append([]AddrInfo(nil), extra...)
		info.AddressesRead = true
	}
	return info, nil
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

// VALIDATES: Addresses supplements missing IPv6 link-local addresses on a
// non-kernel backend (such as VPP with LCP TAPs, whose IPAddressDump omits
// auto-generated fe80::) from the resolved Linux control device.
// PREVENTS: OSPFv3 and IS-IS IPv6 remaining permanently pending (ErrNoLinkLocal)
// when running over VPP LCP interfaces.
//
// MUTATION: skip readLinuxControlLinkLocals augmentation on non-kernel backends.
func TestAddressesAugmentsLinkLocalFromLinuxControlDevice(t *testing.T) {
	fake := &fakeBackend{ifaces: map[string]fakeIface{
		"lin-a": {name: "lin-a", linkType: "device", index: 1, state: LinkStateUp},
		"lin-b": {name: "lin-b", linkType: "device", index: 2, state: LinkStateUp},
		"lin-c": {name: "lin-c", linkType: "device", index: 3, state: LinkStateUp},
	}}
	fake.ensureMaps()

	origReader := readLinuxControlLinkLocals
	t.Cleanup(func() { readLinuxControlLinkLocals = origReader })

	load := func(t *testing.T, b Backend) {
		t.Helper()
		require.NoError(t, RegisterBackend(t.Name(), func() (Backend, error) { return b, nil }))
		require.NoError(t, LoadBackend(t.Name()))
		t.Cleanup(func() { require.NoError(t, CloseBackend()) })
	}

	t.Run("augments when backend omits link-local", func(t *testing.T) {
		calledWith := 0
		readLinuxControlLinkLocals = func(index int) ([]AddrInfo, error) {
			calledWith = index
			return []AddrInfo{{Address: "fe80::1", PrefixLength: 64, Family: "ipv6", LinkLocal: true}}, nil
		}
		load(t, &outsideBackend{
			fakeBackend: fake,
			linux:       map[int]int{1: 41},
			addrs: map[string][]AddrInfo{
				"lin-a": {
					{Address: "10.100.1.10", PrefixLength: 24, Family: "ipv4"},
					{Address: "fd00:100:1::10", PrefixLength: 64, Family: "ipv6"},
				},
			},
		})
		got, err := Addresses("lin-a")
		require.NoError(t, err)
		assert.Equal(t, 41, calledWith)
		assert.Equal(t, []AddrInfo{
			{Address: "10.100.1.10", PrefixLength: 24, Family: "ipv4"},
			{Address: "fd00:100:1::10", PrefixLength: 64, Family: "ipv6"},
			{Address: "fe80::1", PrefixLength: 64, Family: "ipv6", LinkLocal: true},
		}, got)
	})

	t.Run("skips control device when backend already carries link-local", func(t *testing.T) {
		called := false
		readLinuxControlLinkLocals = func(int) ([]AddrInfo, error) {
			called = true
			return nil, errors.New("should not be called")
		}
		load(t, &outsideBackend{
			fakeBackend: fake,
			linux:       map[int]int{3: 43},
			addrs: map[string][]AddrInfo{
				"lin-c": {
					{Address: "fe80::2", PrefixLength: 64, Family: "ipv6"},
					{Address: "fd00:100:1::10", PrefixLength: 64, Family: "ipv6"},
				},
			},
		})
		got, err := Addresses("lin-c")
		require.NoError(t, err)
		assert.False(t, called)
		require.Len(t, got, 2)
		assert.True(t, got[0].LinkLocal)
		assert.Equal(t, "fe80::2", got[0].Address)
	})

	t.Run("keeps backend addresses when Linux control device absent", func(t *testing.T) {
		called := false
		readLinuxControlLinkLocals = func(int) ([]AddrInfo, error) {
			called = true
			return nil, errors.New("should not be called")
		}
		load(t, &outsideBackend{
			fakeBackend: fake,
			linux:       map[int]int{1: 41},
			addrs: map[string][]AddrInfo{
				"lin-b": {
					{Address: "10.100.1.10", PrefixLength: 24, Family: "ipv4"},
				},
			},
		})
		got, err := Addresses("lin-b")
		require.NoError(t, err)
		assert.False(t, called)
		assert.Equal(t, []AddrInfo{
			{Address: "10.100.1.10", PrefixLength: 24, Family: "ipv4"},
		}, got)
	})
}
