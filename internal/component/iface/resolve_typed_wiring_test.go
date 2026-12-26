// Design: docs/architecture/iface/logical-name-resolution.md -- atomic generation-stamped typed resolver wiring
// Related: resolve.go -- resolver, ResolveVPPIndex, CheckResolvable
// Related: resolve_kernel.go -- LinuxControlDevice, LinuxControlBackend, ResolveLinuxControl, ResolveLinuxIndex

package iface

import (
	"errors"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/opererr"
)

// typedStubBackend is a thread-safe minimal Backend for testing atomic
// generation-stamped resolution across concurrent backend switches.
type typedStubBackend struct {
	Backend
	mu     sync.RWMutex
	ifaces map[string]*InterfaceInfo
}

func (b *typedStubBackend) Close() error { return nil }

func (b *typedStubBackend) GetLink(name string) (*InterfaceInfo, error) {
	b.mu.RLock()
	defer b.mu.RUnlock()
	info, ok := b.ifaces[name]
	if !ok {
		return nil, ErrInterfaceNotFound
	}
	copyInfo := *info
	copyInfo.Addresses = nil
	copyInfo.AddressesRead = false
	return &copyInfo, nil
}

func (b *typedStubBackend) ListInterfaces() ([]InterfaceInfo, error) {
	b.mu.RLock()
	defer b.mu.RUnlock()
	out := make([]InterfaceInfo, 0, len(b.ifaces))
	for _, info := range b.ifaces {
		out = append(out, *info)
	}
	return out, nil
}

// typedControlBackend adds LinuxControlBackend on top of typedStubBackend to
// simulate VPP with LCP TAP pairs.
type typedControlBackend struct {
	*typedStubBackend
	controls    map[int]LinuxControlDevice
	controlErrs map[int]error
}

func (b *typedControlBackend) LinuxControlDevice(index int) (LinuxControlDevice, error) {
	b.mu.RLock()
	defer b.mu.RUnlock()
	if err, hasErr := b.controlErrs[index]; hasErr {
		return LinuxControlDevice{}, err
	}
	if dev, ok := b.controls[index]; ok {
		return dev, nil
	}
	return LinuxControlDevice{}, opererr.New(
		"no Linux control-plane device for VPP interface",
		"the interface has no LCP TAP pair in Ze's network namespace",
		"set vpp lcp enabled true",
	)
}

// withTypedResolveBackends temporarily installs factories (saving and
// restoring any existing factories under those names) and resets
// globalResolver so tests stay isolated regardless of test execution order.
func withTypedResolveBackends(t *testing.T, factories map[string]func() (Backend, error)) {
	t.Helper()
	backendsMu.Lock()
	prevBackend, prevName := activeBackend, activeBackendName
	saved := make(map[string]func() (Backend, error), len(factories))
	had := make(map[string]bool, len(factories))
	for name, fn := range factories {
		if existing, ok := backends[name]; ok {
			saved[name] = existing
			had[name] = true
		}
		backends[name] = fn
	}
	activeBackend, activeBackendName = nil, ""
	activeBackendGeneration++
	backendsMu.Unlock()

	prevResolver := globalResolver
	globalResolver = freshResolver()

	t.Cleanup(func() {
		assert.NoError(t, CloseBackend())
		backendsMu.Lock()
		for name := range factories {
			if had[name] {
				backends[name] = saved[name]
			} else {
				delete(backends, name)
			}
		}
		activeBackend, activeBackendName = prevBackend, prevName
		activeBackendGeneration++
		backendsMu.Unlock()
		globalResolver = prevResolver
	})
}

// VALIDATES: AC-1, AC-2, AC-3, AC-4, AC-6 -- atomic backend+generation capture
// across Resolve, ResolveForBackend, ResolveVPPIndex, ResolveLinuxControl,
// ResolveLinuxIndex, and CheckResolvable; generation-stamped cache eviction on
// backend swap; LinkIdentity / SameLink provenance on LinkEvent; and zero
// cross-backend index leaks under concurrent LoadBackend/CloseBackend (-race).
// PREVENTS: backend-switch TOCTOU between ActiveBackendName and Resolve, stale
// cache hits serving one backend's index under another backend, kernel ifindex
// <= 0 slipping past ResolveLinuxIndex, and non-kernel backends without
// LinuxControlBackend returning raw indices.
func TestResolveTypedBackendAndControlWiring(t *testing.T) {
	const (
		edgeName   = "edge0"
		uplinkName = "uplink"
		wanName    = "wan0"
		tapWanName = "tap-wan0"
		eth0Name   = "eth0"
		bad0Name   = "bad0"
		noName     = "noname0"
		noLCPName  = "nolcp0"
		local0Name = "local0"
		badTapName = "badtap0"
		badIdxName = "badidx0"
	)

	t.Run("kernel backend typed and control", func(t *testing.T) {
		kBackend := &typedStubBackend{ifaces: map[string]*InterfaceInfo{
			eth0Name: {Name: eth0Name, OsName: eth0Name, Index: 7, State: LinkStateUp, MTU: 1500},
			bad0Name: {Name: bad0Name, OsName: bad0Name, Index: 0, State: LinkStateUp, MTU: 1500},
			noName:   {Name: noName, OsName: "", Index: 8, State: LinkStateUp, MTU: 1500},
		}}
		withTypedResolveBackends(t, map[string]func() (Backend, error){
			kernelBackendName: func() (Backend, error) { return kBackend, nil },
		})
		require.NoError(t, LoadBackend(kernelBackendName))
		globalResolver.setMapping(map[string]string{uplinkName: eth0Name}, nil, nil)

		b, err := Resolve(uplinkName)
		require.NoError(t, err)
		kIdx, err := b.KernelIndex()
		require.NoError(t, err)
		assert.Equal(t, 7, kIdx)
		_, err = b.VPPIndex()
		require.Error(t, err)
		assert.Contains(t, err.Error(), uplinkName)
		assert.Contains(t, err.Error(), vppBackendName)

		fb, err := ResolveForBackend(kernelBackendName, uplinkName)
		require.NoError(t, err)
		kIdx, err = fb.KernelIndex()
		require.NoError(t, err)
		assert.Equal(t, 7, kIdx)

		_, err = ResolveVPPIndex(uplinkName)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "needs the vpp iface backend")

		dev, err := ResolveLinuxControl(uplinkName)
		require.NoError(t, err)
		assert.Equal(t, LinuxControlDevice{Name: eth0Name, Index: 7}, dev)

		linIdx, err := ResolveLinuxIndex(uplinkName)
		require.NoError(t, err)
		assert.Equal(t, 7, linIdx)

		// Kernel ifindex <= 0 and empty OsName must fail closed.
		_, err = ResolveLinuxControl(bad0Name)
		require.Error(t, err)
		_, err = ResolveLinuxIndex(bad0Name)
		require.Error(t, err)
		_, err = ResolveLinuxControl(noName)
		require.Error(t, err)

		require.NoError(t, CheckResolvable(uplinkName))
		require.Error(t, CheckResolvable("missing0"))
	})

	t.Run("vpp backend with LinuxControlBackend", func(t *testing.T) {
		noLCPErr := opererr.New(
			"interface nolcp0 has no Linux LCP pair",
			"VPP control-plane protocols require an LCP TAP in Ze's network namespace",
			"set vpp lcp enabled true",
		)
		vBackend := &typedControlBackend{
			typedStubBackend: &typedStubBackend{ifaces: map[string]*InterfaceInfo{
				wanName:    {Name: wanName, OsName: "GigabitEthernet0/8/0", Index: 3, State: LinkStateUp, MTU: 1500},
				noLCPName:  {Name: noLCPName, OsName: "GigabitEthernet0/9/0", Index: 4, State: LinkStateUp, MTU: 1500},
				local0Name: {Name: local0Name, OsName: local0Name, Index: 0, State: LinkStateUp, MTU: 1500},
				badTapName: {Name: badTapName, OsName: "GigabitEthernet0/10/0", Index: 5, State: LinkStateUp, MTU: 1500},
				badIdxName: {Name: badIdxName, OsName: "GigabitEthernet0/11/0", Index: 6, State: LinkStateUp, MTU: 1500},
			}},
			controls: map[int]LinuxControlDevice{
				3: {Name: tapWanName, Index: 41},
				5: {Name: "", Index: 42},
				6: {Name: "tap-bad", Index: 0},
			},
			controlErrs: map[int]error{
				4: noLCPErr,
			},
		}
		withTypedResolveBackends(t, map[string]func() (Backend, error){
			vppBackendName: func() (Backend, error) { return vBackend, nil },
		})
		require.NoError(t, LoadBackend(vppBackendName))

		b, err := Resolve(wanName)
		require.NoError(t, err)
		vppIdx, err := b.VPPIndex()
		require.NoError(t, err)
		assert.Equal(t, uint32(3), vppIdx)
		_, err = b.KernelIndex()
		require.Error(t, err)
		assert.Contains(t, err.Error(), wanName)
		assert.Contains(t, err.Error(), kernelBackendName)

		vppIdx, err = ResolveVPPIndex(wanName)
		require.NoError(t, err)
		assert.Equal(t, uint32(3), vppIdx)

		_, err = ResolveVPPIndex(local0Name)
		require.Error(t, err)

		_, err = ResolveForBackend(kernelBackendName, wanName)
		require.Error(t, err)

		dev, err := ResolveLinuxControl(wanName)
		require.NoError(t, err)
		assert.Equal(t, LinuxControlDevice{Name: tapWanName, Index: 41}, dev)

		linIdx, err := ResolveLinuxIndex(wanName)
		require.NoError(t, err)
		assert.Equal(t, 41, linIdx)

		// Missing LCP preserves *opererr.Error structure and fix text.
		_, err = ResolveLinuxControl(noLCPName)
		require.Error(t, err)
		opErr, isOperErr := errors.AsType[*opererr.Error](err)
		require.True(t, isOperErr, "expected *opererr.Error, got %T: %v", err, err)
		assert.Contains(t, opErr.Fix(), "vpp lcp enabled true")

		// Invalid LinuxControlDevice answers fail closed.
		_, err = ResolveLinuxControl(badTapName)
		require.Error(t, err)
		_, err = ResolveLinuxControl(badIdxName)
		require.Error(t, err)
		_, err = ResolveLinuxIndex(badIdxName)
		require.Error(t, err)
	})

	t.Run("non-kernel backend without LinuxControlBackend fails closed", func(t *testing.T) {
		plainVPP := &typedStubBackend{ifaces: map[string]*InterfaceInfo{
			wanName: {Name: wanName, OsName: wanName, Index: 3, State: LinkStateUp, MTU: 1500},
		}}
		withTypedResolveBackends(t, map[string]func() (Backend, error){
			vppBackendName: func() (Backend, error) { return plainVPP, nil },
		})
		require.NoError(t, LoadBackend(vppBackendName))

		_, err := ResolveLinuxControl(wanName)
		require.Error(t, err)
		opErr, isOperErr := errors.AsType[*opererr.Error](err)
		require.True(t, isOperErr)
		assert.Contains(t, opErr.Problem(), wanName)
		assert.Contains(t, opErr.Problem(), vppBackendName)

		_, err = ResolveLinuxIndex(wanName)
		require.Error(t, err)
		_, isOperErr = errors.AsType[*opererr.Error](err)
		require.True(t, isOperErr)
	})

	t.Run("generation invalidates ordinary cache on backend swap", func(t *testing.T) {
		kBackend := &typedStubBackend{ifaces: map[string]*InterfaceInfo{
			edgeName: {Name: edgeName, OsName: edgeName, Index: 11, State: LinkStateUp},
		}}
		vBackend := &typedStubBackend{ifaces: map[string]*InterfaceInfo{
			edgeName: {Name: edgeName, OsName: edgeName, Index: 22, State: LinkStateUp},
		}}
		withTypedResolveBackends(t, map[string]func() (Backend, error){
			kernelBackendName: func() (Backend, error) { return kBackend, nil },
			vppBackendName:    func() (Backend, error) { return vBackend, nil },
		})

		require.NoError(t, LoadBackend(kernelBackendName))
		kb, err := Resolve(edgeName)
		require.NoError(t, err)
		kIdx, err := kb.KernelIndex()
		require.NoError(t, err)
		assert.Equal(t, 11, kIdx)

		// Swap backend without emitting any link event: generation mismatch
		// must reject the stale kernel cache entry.
		require.NoError(t, LoadBackend(vppBackendName))
		vb, err := Resolve(edgeName)
		require.NoError(t, err)
		vIdx, err := vb.VPPIndex()
		require.NoError(t, err)
		assert.Equal(t, uint32(22), vIdx)
		_, err = vb.KernelIndex()
		require.Error(t, err)
	})

	t.Run("link event identity distinguishes backends with same index", func(t *testing.T) {
		kBackend := &typedStubBackend{ifaces: map[string]*InterfaceInfo{
			edgeName: {Name: edgeName, OsName: edgeName, Index: 11, State: LinkStateUp},
		}}
		vBackend := &typedStubBackend{ifaces: map[string]*InterfaceInfo{
			edgeName: {Name: edgeName, OsName: edgeName, Index: 11, State: LinkStateUp},
		}}
		withTypedResolveBackends(t, map[string]func() (Backend, error){
			kernelBackendName: func() (Backend, error) { return kBackend, nil },
			vppBackendName:    func() (Backend, error) { return vBackend, nil },
		})

		require.NoError(t, LoadBackend(kernelBackendName))
		kb, err := Resolve(edgeName)
		require.NoError(t, err)

		ch, cancel := Subscribe(edgeName)
		defer cancel()

		globalResolver.onLinkEvent(edgeName, LinkUp, 11)
		kEv := <-ch
		assert.True(t, kb.SameLink(kEv))
		assert.Equal(t, kb.LinkIdentity(), kEv.LinkIdentity())

		globalResolver.onLinkEvent(edgeName, LinkUp, 12)
		kEvMoved := <-ch
		assert.False(t, kb.SameLink(kEvMoved))
		assert.NotEqual(t, kb.LinkIdentity(), kEvMoved.LinkIdentity())

		require.NoError(t, LoadBackend(vppBackendName))
		globalResolver.onLinkEvent(edgeName, LinkUp, 11)
		vEv := <-ch
		assert.False(t, kb.SameLink(vEv), "same integer index on VPP must not match kernel binding")
		assert.NotEqual(t, kb.LinkIdentity(), vEv.LinkIdentity())
	})

	t.Run("concurrent LoadBackend and CloseBackend have zero cross-backend leaks", func(t *testing.T) {
		const (
			kernelIdx  = 101
			vppIdx     = 202
			tapIdx     = 303
			kernelOS   = "k-edge0"
			vppOS      = "v-edge0"
			tapOS      = "tap-edge0"
			iterations = 120
		)
		kBackend := &typedStubBackend{ifaces: map[string]*InterfaceInfo{
			edgeName: {Name: edgeName, OsName: kernelOS, Index: kernelIdx, State: LinkStateUp},
		}}
		vBackend := &typedControlBackend{
			typedStubBackend: &typedStubBackend{ifaces: map[string]*InterfaceInfo{
				edgeName: {Name: edgeName, OsName: vppOS, Index: vppIdx, State: LinkStateUp},
			}},
			controls: map[int]LinuxControlDevice{
				vppIdx: {Name: tapOS, Index: tapIdx},
			},
		}
		withTypedResolveBackends(t, map[string]func() (Backend, error){
			kernelBackendName: func() (Backend, error) { return kBackend, nil },
			vppBackendName:    func() (Backend, error) { return vBackend, nil },
		})

		stop := make(chan struct{})
		var wg sync.WaitGroup

		// Reader goroutine for Resolve + typed accessors.
		wg.Go(func() {
			for {
				select {
				case <-stop:
					return
				default:
				}
				b, err := Resolve(edgeName)
				if err != nil {
					continue
				}
				switch b.OsName {
				case kernelOS:
					idx, kErr := b.KernelIndex()
					if kErr != nil {
						t.Errorf("kernel binding error: %v", kErr)
					} else if idx != kernelIdx {
						t.Errorf("kernel binding idx=%d, want %d", idx, kernelIdx)
					}
					if _, vErr := b.VPPIndex(); vErr == nil {
						t.Errorf("kernel binding unexpectedly passed VPPIndex")
					}
				case vppOS:
					idx, vErr := b.VPPIndex()
					if vErr != nil {
						t.Errorf("vpp binding error: %v", vErr)
					} else if idx != vppIdx {
						t.Errorf("vpp binding idx=%d, want %d", idx, vppIdx)
					}
					if _, kErr := b.KernelIndex(); kErr == nil {
						t.Errorf("vpp binding unexpectedly passed KernelIndex")
					}
				default:
					t.Errorf("unexpected OsName %q", b.OsName)
				}
			}
		})

		// Reader goroutine for ResolveForBackend + ResolveVPPIndex.
		wg.Go(func() {
			for {
				select {
				case <-stop:
					return
				default:
				}
				if b, err := ResolveForBackend(kernelBackendName, edgeName); err == nil {
					idx, kErr := b.KernelIndex()
					if kErr != nil {
						t.Errorf("ResolveForBackend(kernel) error: %v", kErr)
					} else if idx != kernelIdx {
						t.Errorf("ResolveForBackend(kernel) leaked idx=%d, want %d", idx, kernelIdx)
					}
				}
				if idx, err := ResolveVPPIndex(edgeName); err == nil {
					if idx != vppIdx {
						t.Errorf("ResolveVPPIndex leaked idx=%d, want %d", idx, vppIdx)
					}
				}
			}
		})

		// Reader goroutine for ResolveLinuxControl + ResolveLinuxIndex + CheckResolvable.
		wg.Go(func() {
			for {
				select {
				case <-stop:
					return
				default:
				}
				if dev, err := ResolveLinuxControl(edgeName); err == nil {
					validKernel := dev.Name == kernelOS && dev.Index == kernelIdx
					validTAP := dev.Name == tapOS && dev.Index == tapIdx
					if !validKernel {
						if !validTAP {
							t.Errorf("ResolveLinuxControl leaked %+v", dev)
						}
					}
				}
				if idx, err := ResolveLinuxIndex(edgeName); err == nil {
					if idx != kernelIdx {
						if idx != tapIdx {
							t.Errorf("ResolveLinuxIndex leaked idx=%d", idx)
						}
					}
				}
				_ = CheckResolvable(edgeName) //nolint:errcheck // exercises concurrent resolvability path under -race
			}
		})

		for i := range iterations {
			switch i % 3 {
			case 0:
				require.NoError(t, LoadBackend(kernelBackendName))
			case 1:
				require.NoError(t, LoadBackend(vppBackendName))
			default:
				require.NoError(t, CloseBackend())
			}
		}
		close(stop)
		wg.Wait()
	})
}
