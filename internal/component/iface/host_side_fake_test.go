// Design: docs/architecture/iface/management.md -- the Linux side of a data-plane interface
// Related: host_side.go -- HostSideBackend, the capability these fakes implement
// Related: host_side_apply_test.go -- the tests that read hostSideVPP
// Related: commit_step_test.go -- fakeVPPCalls, whose requests go through a view

package iface

import (
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/stretchr/testify/require"
)

// The plain fake gives every interface its Linux side, and keeps the names in lcpPairs.

func (b *fakeBackend) PrepareHostSides() error { return nil }

func (b *fakeBackend) RefuseVLANHostName(_, _ string) error { return nil }

func (b *fakeBackend) EnsureHostSide(req HostSideRequest) (HostSideResult, error) {
	err := b.SetupLCPPair(req.Interface, req.HostName)
	if err != nil && !errors.Is(err, ErrInterfaceExists) {
		return HostSideResult{}, err
	}
	return HostSideResult{Place: HostSideOwnNamespace, Made: err == nil, HostName: req.HostName}, nil
}

func (b *fakeBackend) WriteHostSideSetting(_, _, _ string) error { return nil }

func (b *fakeBackend) FailHostSide(_ string, _ error) error { return nil }

func (b *fakeBackend) RemoveHostSide(iface string) (bool, error) {
	if _, paired := b.lcpPairs[iface]; !paired {
		return false, nil
	}
	return true, b.RemoveLCPPair(iface)
}

func (b *fakeBackend) FinishHostSides() error { return nil }

func (b *fakeBackend) KeepHostSideReasons(_ map[string]bool) {}

// EnsureHostSide keeps the contract for an answer that does not come: Made says that VPP can have
// made the pair, so it is false for one that was there.
func (c *fakeVPPCalls) EnsureHostSide(req HostSideRequest) (got HostSideResult, err error) {
	_, there := c.lcpPairs[req.Interface]
	err = c.ask("pair "+req.Interface, func() error {
		got, err = c.fakeBackend.EnsureHostSide(req)
		return err
	})
	if isMissingAnswer(err) {
		return HostSideResult{Made: !there}, err
	}
	return got, err
}

func (c *fakeVPPCalls) RemoveHostSide(iface string) (removed bool, err error) {
	if _, paired := c.lcpPairs[iface]; !paired {
		return false, nil
	}
	err = c.ask("unpair "+iface, func() error {
		removed, err = c.fakeBackend.RemoveHostSide(iface)
		return err
	})
	return removed, err
}

// hostSideVPP is a VPP that behaves as the real one where the order of the steps counts: it takes
// no bond member and no mirror destination that has a pair, it copies an address to Linux only
// when the pair is there, and it wants the pairs of the VLANs gone before that of their parent.
type hostSideVPP struct {
	*fakeBackend
	// steps is what the apply asked for, in order.
	steps []string
	// linux is the addresses that the Linux device of each interface holds.
	linux map[string][]string
	// foreign is the Linux name of a pair that somebody else made on a port.
	foreign map[string]string
	// refused are the interfaces that get no pair, and taken the Linux names in use.
	refused, taken map[string]bool
	// place is where the pairs are. The zero value is Ze's own namespace.
	place HostSidePlace
	// autoSubint makes the pair of a VLAN with the VLAN.
	autoSubint bool
	made       map[string]bool
	settingErr map[string]error
	deleteErr  map[string]error
	// settings are the values written through the backend, by device and leaf.
	settings map[string]string
	kinds    map[string]HostSideKind
	parents  map[string]string
	reasons  map[string]bool
	// vlansWithout are the VLANs asked for on a parent that has no pair.
	vlansWithout []string
}

// newHostSideVPP answers a VPP with the network cards ports, and clears what an apply of another
// test left in the package.
func newHostSideVPP(t *testing.T, ports ...string) *hostSideVPP {
	t.Helper()
	resetAddressOwners(t)
	clearOwedApply(t)
	forget := func() {
		hostSettings.mu.Lock()
		defer hostSettings.mu.Unlock()
		hostSettings.written = nil
	}
	forget()
	t.Cleanup(forget)
	savedIPv6Off := kernelIPv6Off
	kernelIPv6Off = func() bool { return false }
	t.Cleanup(func() { kernelIPv6Off = savedIPv6Off })
	v := &hostSideVPP{
		fakeBackend: &fakeBackend{ifaces: map[string]fakeIface{}},
		linux:       map[string][]string{}, foreign: map[string]string{},
		refused: map[string]bool{}, taken: map[string]bool{}, made: map[string]bool{},
		settingErr: map[string]error{}, deleteErr: map[string]error{}, settings: map[string]string{},
		kinds: map[string]HostSideKind{}, parents: map[string]string{}, reasons: map[string]bool{},
	}
	v.ensureMaps()
	v.lcpPairs = map[string]string{}
	for i, name := range ports {
		v.ifaces[name] = fakeIface{name: name, linkType: zeTypeEthernet, mtu: 1500, index: i + 1}
	}
	return v
}

func (v *hostSideVPP) step(format string, args ...any) {
	v.steps = append(v.steps, fmt.Sprintf(format, args...))
}

// at answers the place of step in the order of the apply, and fails the test when it is not there.
func (v *hostSideVPP) at(t *testing.T, step string) int {
	t.Helper()
	i := slices.Index(v.steps, step)
	require.GreaterOrEqual(t, i, 0, "%q is no step of the apply: %q", step, v.steps)
	return i
}

func (v *hostSideVPP) paired(name string) bool {
	_, ours := v.lcpPairs[name]
	_, theirs := v.foreign[name]
	return ours || theirs
}

func (v *hostSideVPP) PrepareHostSides() error {
	v.step("prepare")
	clear(v.made)
	return nil
}

func (v *hostSideVPP) RefuseVLANHostName(parent, hostName string) error {
	if v.paired(parent) && v.taken[hostName] {
		return fmt.Errorf("fake vpp: a Linux device has the name %s", hostName)
	}
	return nil
}

func (v *hostSideVPP) EnsureHostSide(req HostSideRequest) (HostSideResult, error) {
	v.kinds[req.Interface], v.parents[req.Interface] = req.Kind, req.Parent
	place := v.place
	if place == HostSideNone {
		place = HostSideOwnNamespace
	}
	if name, there := v.foreign[req.Interface]; there {
		return HostSideResult{Place: place, HostName: name, Foreign: true}, nil
	}
	if name, there := v.lcpPairs[req.Interface]; there {
		return HostSideResult{Place: place, Made: v.made[req.Interface], HostName: name}, nil
	}
	if v.refused[req.Interface] {
		if req.Kind == HostSideOwned {
			return HostSideResult{}, fmt.Errorf("fake vpp: no pair for %s", req.Interface)
		}
		v.reasons[req.Interface] = true
		return HostSideResult{}, nil
	}
	if req.Kind == HostSideVLAN && !v.paired(req.Parent) {
		v.vlansWithout = append(v.vlansWithout, req.Configured)
		return HostSideResult{}, nil
	}
	v.step("pair %s", req.Interface)
	v.lcpPairs[req.Interface] = req.HostName
	delete(v.reasons, req.Interface)
	return HostSideResult{Place: place, Made: true, HostName: req.HostName}, nil
}

func (v *hostSideVPP) WriteHostSideSetting(iface, leaf, value string) error {
	if err := v.settingErr[iface]; err != nil {
		return err
	}
	v.step("set %s %s", iface, leaf)
	v.settings[iface+" "+leaf] = value
	return nil
}

func (v *hostSideVPP) FailHostSide(iface string, _ error) error {
	v.reasons[iface] = true
	if v.kinds[iface] == HostSideOwned {
		return nil
	}
	_, err := v.RemoveHostSide(iface)
	return err
}

func (v *hostSideVPP) RemoveHostSide(iface string) (bool, error) {
	if _, ours := v.lcpPairs[iface]; !ours {
		return false, nil
	}
	for vlan := range v.lcpPairs {
		if v.parents[vlan] == iface {
			return false, fmt.Errorf("fake vpp: the pair of %s goes before that of %s", vlan, iface)
		}
	}
	v.step("unpair %s", iface)
	delete(v.lcpPairs, iface)
	delete(v.linux, iface)
	return true, nil
}

func (v *hostSideVPP) FinishHostSides() error {
	v.step("finish")
	for name := range v.lcpPairs {
		v.linux[name] = slices.Clone(v.addrs[name])
	}
	return nil
}

func (v *hostSideVPP) KeepHostSideReasons(interfaces map[string]bool) {
	for name := range v.reasons {
		if !interfaces[name] {
			delete(v.reasons, name)
		}
	}
}

func (v *hostSideVPP) CreateVLAN(spec VLANSpec) error {
	if err := v.fakeBackend.CreateVLAN(spec); err != nil {
		return err
	}
	name := fmt.Sprintf("%s.%d", spec.Parent, spec.VLANID)
	if v.autoSubint && v.paired(spec.Parent) {
		v.parents[name], v.made[name] = spec.Parent, true
		v.lcpPairs[name] = name
	}
	return nil
}

func (v *hostSideVPP) DeleteInterface(name string) error {
	if err := v.deleteErr[name]; err != nil {
		return err
	}
	delete(v.linux, name)
	delete(v.addrs, name)
	return v.fakeBackend.DeleteInterface(name)
}

func (v *hostSideVPP) AddAddress(name, cidr string) error {
	if err := v.fakeBackend.AddAddress(name, cidr); err != nil {
		return err
	}
	v.step("add %s to %s", cidr, name)
	if v.paired(name) {
		v.linux[name] = append(v.linux[name], cidr)
	}
	return nil
}

func (v *hostSideVPP) SetAdminUp(name string) error {
	v.step("up %s", name)
	return v.fakeBackend.SetAdminUp(name)
}

func (v *hostSideVPP) BondAddMember(bond, port string, spec BondSpec) error {
	if v.paired(port) {
		return fmt.Errorf("fake vpp: %s has a pair, so %s does not take it", port, bond)
	}
	v.step("bond %s", port)
	v.setMaster(port, v.ifaces[bond].index)
	return v.fakeBackend.BondAddMember(bond, port, spec)
}

func (v *hostSideVPP) BondDelMember(port string) error {
	v.setMaster(port, 0)
	return v.fakeBackend.BondDelMember(port)
}

func (v *hostSideVPP) setMaster(port string, index int) {
	link := v.ifaces[port]
	link.masterIndex = index
	v.ifaces[port] = link
}

func (v *hostSideVPP) SetupMirror(source, destination string, ingress, egress bool) error {
	if v.paired(destination) {
		return fmt.Errorf("fake vpp: %s has a pair, so it takes no mirror", destination)
	}
	v.step("mirror %s to %s", source, destination)
	return v.fakeBackend.SetupMirror(source, destination, ingress, egress)
}
