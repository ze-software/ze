// Design: docs/architecture/iface/management.md -- the Linux side of a data-plane interface
// Related: host_side.go -- HostSideBackend, the capability these steps drive
// Related: host_side_settings.go -- the two kernel settings of each Linux side
// Related: config_apply.go -- applyConfigPass, which calls each step from one place
// Related: address_owed.go -- withdraw, for an address that Ze's Linux will not hold

package iface

import (
	"errors"
	"fmt"

	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// hostSideTree is one interface of a config that can have a Linux side, with the VLANs over it.
// VPP makes the Linux side of a VLAN on that of its parent, and Linux deletes it with it. So a
// parent gets its pair before its VLANs, and loses it after them.
type hostSideTree struct {
	side     HostSideRequest
	disabled bool
	vlans    []hostSideVLAN
}

type hostSideVLAN struct {
	side HostSideRequest
	unit *unitEntry
}

// on answers the request for the VLAN over a parent whose Linux device is hostName.
func (v *hostSideVLAN) on(hostName string) HostSideRequest {
	req := v.side
	req.HostName = unitOSName(hostName, v.unit)
	return req
}

// hostSideTrees answers those of cfg, each under the device it is bound to. An entry with no
// device is left out, and so is a disabled unit.
func hostSideTrees(cfg *ifaceConfig, devices map[string]string) []hostSideTree {
	if cfg == nil {
		return nil
	}
	var trees []hostSideTree
	for i := range registeredKinds {
		kind := &registeredKinds[i]
		if kind.HostSide == HostSideUnspecified {
			continue
		}
		for _, e := range kind.Entries(cfg) {
			device, bound := deviceFor(devices, e.Name)
			if !bound {
				continue
			}
			tree := hostSideTree{
				side:     HostSideRequest{Interface: device, Configured: e.Name, HostName: e.Name, Kind: kind.HostSide},
				disabled: e.Disable,
			}
			for j := range e.Units {
				u := &e.Units[j]
				if u.Disable {
					continue
				}
				if u.VLANID <= 0 {
					continue
				}
				name := unitOSName(e.Name, u)
				tree.vlans = append(tree.vlans, hostSideVLAN{unit: u, side: HostSideRequest{
					Interface: unitOSName(device, u), Configured: name, HostName: name,
					Kind: HostSideVLAN, Parent: device,
				}})
			}
			trees = append(trees, tree)
		}
	}
	return trees
}

// hostSideBarred answers the devices of cfg that get no Linux side because they carry the traffic
// of another interface: the members of a bond and the destinations of a mirror.
func hostSideBarred(cfg *ifaceConfig, devices map[string]string) map[string]bool {
	barred := make(map[string]bool)
	for device := range bondMemberDevices(cfg, newInterfaceTargets(cfg, devices)) {
		barred[device] = true
	}
	for _, mirror := range indexMirrorSpecs(cfg, devices) {
		barred[mirror.ingress], barred[mirror.egress] = true, true
	}
	return barred
}

// hostSideBackend answers the capability of b, for a config whose data plane is outside Linux.
func hostSideBackend(cfg *ifaceConfig, b Backend) (HostSideBackend, bool) {
	if cfg == nil {
		return nil, false
	}
	if cfg.Backend != vppBackendName {
		return nil, false
	}
	backend, capable := b.(HostSideBackend)
	return backend, capable
}

// hostSidePass is the Linux sides of one apply. With a backend that gives none, each method does
// nothing. NOT safe for concurrent use: the caller MUST hold applyMu.
type hostSidePass struct {
	cfg *ifaceConfig
	b   Backend
	// backend is b, or nil when it gives no Linux side.
	backend HostSideBackend
	journal *sdk.Journal
	trees   []hostSideTree
	barred  map[string]bool
	// sides is what each interface got that this pass asked for.
	sides map[string]HostSideResult
	// before are the interfaces of the config that ran, and nil when none did.
	before map[string]bool
	// remade says that the undo made a pair again.
	remade bool
}

// openHostSides begins the Linux sides of an apply of cfg. The journal can be nil. It MUST run
// before the first interface is made, so that its undo is the last one: an address that the undo
// put back before the pair reaches Linux then.
func openHostSides(cfg *ifaceConfig, b Backend, journal *sdk.Journal) (*hostSidePass, error) {
	p := &hostSidePass{cfg: cfg, b: b, journal: journal, sides: make(map[string]HostSideResult)}
	backend, capable := hostSideBackend(cfg, b)
	// refuse-by-default: guards applyConfigPass -- it runs each step of a pass with no backend, and those do nothing
	if !capable {
		return p, nil
	}
	p.backend = backend
	return p, applyBackendStep(b, journal, backend.PrepareHostSides, func() error {
		if p.before != nil {
			backend.KeepHostSideReasons(p.before)
		}
		if !p.remade {
			return nil
		}
		return backend.FinishHostSides()
	})
}

// bind reads which interfaces of the config get a Linux side, now that devices says what each
// name is bound to.
func (p *hostSidePass) bind(devices map[string]string) {
	p.trees, p.barred = hostSideTrees(p.cfg, devices), hostSideBarred(p.cfg, devices)
}

// own gives the dummy or the bond name its Linux side. It MUST run before the interface goes up.
func (p *hostSidePass) own(name string) error {
	return p.ensure(ownedHostSide(name), nil)
}

func ownedHostSide(name string) HostSideRequest {
	return HostSideRequest{Interface: name, Configured: name, HostName: name, Kind: HostSideOwned}
}

// ensure gives one interface its Linux side. vlans are the ones over it.
func (p *hostSidePass) ensure(req HostSideRequest, vlans []hostSideVLAN) error {
	if p.backend == nil {
		return nil
	}
	var change hostSideChange
	err := applyBackendStep(p.b, p.journal, func() error {
		var err error
		change, err = giveHostSide(p.backend, req, vlans)
		if err == nil {
			return nil
		}
		if isMissingAnswer(err) {
			return err
		}
		// The journal undoes no step that was refused.
		return errors.Join(err, change.undo(p.backend))
	}, func() error {
		p.remade = p.remade || len(change.lost) > 0
		return change.undo(p.backend)
	})
	if err != nil {
		return fmt.Errorf("%s: %w", req.Configured, err)
	}
	p.sides[req.Interface] = change.side
	if change.side.Place != HostSideOwnNamespace {
		addressesOwed.withdraw(req.Configured)
	}
	return nil
}

// release takes the pair from each interface that must have none any more: a port that is now a
// bond member or a mirror destination, one that is disabled, and one that left the config. It MUST
// run before a member is added, because VPP takes none that has a pair. The interfaces that Ze
// deletes lose theirs with the delete.
func (p *hostSidePass) release(previous *ifaceConfig, devices, previousDevices map[string]string) error {
	if p.backend == nil {
		return nil
	}
	p.bind(devices)
	earlier := hostSideTrees(previous, previousDevices)
	if previous != nil {
		p.before = make(map[string]bool)
		for i := range earlier {
			p.before[earlier[i].side.Interface] = true
			for j := range earlier[i].vlans {
				p.before[earlier[i].vlans[j].side.Interface] = true
			}
		}
	}

	stays := make(map[string]string)
	for i := range p.trees {
		tree := &p.trees[i]
		device := tree.side.Interface
		if p.barred[device] {
			p.withdraw(tree)
			continue
		}
		if tree.disabled {
			continue
		}
		stays[device] = tree.side.HostName
		for j := range tree.vlans {
			vlan := &tree.vlans[j]
			if !p.barred[vlan.side.Interface] {
				continue
			}
			addressesOwed.withdraw(vlan.side.Configured)
			if err := p.remove(tree, vlan); err != nil {
				return err
			}
		}
	}
	// Each tree of a port is in one config or in both, with other VLANs in each. A port whose
	// configured name changed keeps its VPP device under a new Linux name, so its earlier pair
	// leaves before give makes the new one. Every VLAN goes before any parent.
	var leaving []*hostSideTree
	for i := range p.trees {
		tree := &p.trees[i]
		if stays[tree.side.Interface] != "" {
			continue
		}
		if tree.side.Kind == HostSidePort || p.barred[tree.side.Interface] {
			leaving = append(leaving, tree)
		}
	}
	for i := range earlier {
		tree := &earlier[i]
		if stays[tree.side.Interface] == tree.side.HostName {
			continue
		}
		if tree.side.Kind == HostSidePort || p.barred[tree.side.Interface] {
			leaving = append(leaving, tree)
		}
	}
	for _, tree := range leaving {
		for j := range tree.vlans {
			if err := p.remove(tree, &tree.vlans[j]); err != nil {
				return err
			}
		}
	}
	for _, tree := range leaving {
		if err := p.remove(tree, nil); err != nil {
			return err
		}
	}
	return nil
}

// withdraw says that no address of tree reaches Linux.
func (p *hostSidePass) withdraw(tree *hostSideTree) {
	addressesOwed.withdraw(tree.side.Configured)
	for i := range tree.vlans {
		addressesOwed.withdraw(tree.vlans[i].side.Configured)
	}
}

// remove takes the pair of vlan, or that of the interface of tree when vlan is nil. The undo makes
// it again only when this apply took it.
func (p *hostSidePass) remove(tree *hostSideTree, vlan *hostSideVLAN) error {
	req := tree.side
	if vlan != nil {
		req = vlan.side
	}
	removed := false
	if err := applyBackendStep(p.b, p.journal, func() error {
		var err error
		removed, err = p.backend.RemoveHostSide(req.Interface)
		removed = removed || isMissingAnswer(err)
		return err
	}, func() error {
		if !removed {
			return nil
		}
		p.remade = true
		return remakeHostSideOf(p.backend, tree, vlan)
	}); err != nil {
		return fmt.Errorf("%s: %w", req.Configured, err)
	}
	return nil
}

// give gives each port, tunnel and VLAN its Linux side. It MUST run after the VLANs are made and
// before an address is added: VPP copies an address to Linux when it is added, and only to a pair
// that is there. FinishHostSides copies the ones that were there first.
func (p *hostSidePass) give() error {
	if p.backend == nil {
		return nil
	}
	for i := range p.trees {
		tree := &p.trees[i]
		if tree.disabled {
			continue
		}
		if p.barred[tree.side.Interface] {
			continue
		}
		if tree.side.Kind != HostSideOwned { // own did that one.
			if err := p.ensure(tree.side, tree.vlans); err != nil {
				return err
			}
		}
		parent := p.sides[tree.side.Interface]
		for j := range tree.vlans {
			vlan := &tree.vlans[j]
			if p.barred[vlan.side.Interface] {
				continue
			}
			req := vlan.side
			if parent.Place != HostSideNone {
				req = vlan.on(parent.HostName)
			}
			// Asked for on a parent with none too: the backend then names the VLAN in
			// the reason it gives ze doctor for the parent.
			if err := p.ensure(req, nil); err != nil {
				return err
			}
		}
	}
	return applyBackendStep(p.b, p.journal, p.backend.FinishHostSides, nil)
}

// settle ends a pass that succeeded: what Ze kept about an interface that has no Linux side any
// more goes. A config with another backend has none at all.
func (p *hostSidePass) settle() {
	asked := make(map[string]bool, len(p.sides))
	paired := make(map[string]bool, len(p.sides))
	for name, side := range p.sides {
		asked[name] = true
		paired[name] = side.Place != HostSideNone
	}
	hostSettings.keep(paired)
	if p.backend != nil {
		p.backend.KeepHostSideReasons(asked)
	}
}

// creator answers made, with the checks of a VLAN on a parent that has its Linux side. VPP then
// takes the Linux device with the name of the VLAN, whoever has it, as soon as the VLAN is there.
func (p *hostSidePass) creator(made DeviceCreator) DeviceCreator {
	if p.backend == nil {
		return made
	}
	return &hostSideCreator{DeviceCreator: made, pass: p}
}

type hostSideCreator struct {
	DeviceCreator
	pass *hostSidePass
}

func (c *hostSideCreator) CreateVLAN(spec VLANSpec) error {
	p, unit := c.pass, &unitEntry{VLANID: spec.VLANID}
	hostName := spec.Parent
	for i := range p.trees {
		if p.trees[i].side.Interface == spec.Parent {
			hostName = p.trees[i].side.HostName
		}
	}
	// The apply also asks for a VLAN that is there, and then drops this error.
	if err := p.backend.RefuseVLANHostName(spec.Parent, unitOSName(hostName, unit)); err != nil {
		return err
	}
	if err := c.DeviceCreator.CreateVLAN(spec); err != nil {
		return err
	}
	name := unitOSName(spec.Parent, unit)
	if !p.barred[name] {
		return nil
	}
	_, err := p.backend.RemoveHostSide(name)
	if err == nil {
		return nil
	}
	if isMissingAnswer(err) {
		return err // The apply deletes the VLAN then.
	}
	return errors.Join(err, p.b.DeleteInterface(name))
}

// hostSideChange is what giveHostSide did.
type hostSideChange struct {
	req  HostSideRequest
	side HostSideResult
	// lost are the pairs that were there before and are not any more, a parent before its VLANs.
	lost []HostSideRequest
}

func (c *hostSideChange) undo(backend HostSideBackend) error {
	var errs []error
	if c.side.Made {
		_, err := backend.RemoveHostSide(c.req.Interface)
		errs = append(errs, err)
		hostSettings.forget(c.req.Interface)
	}
	for _, req := range c.lost {
		_, err := backend.EnsureHostSide(req)
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

// giveHostSide makes or keeps one Linux side and writes its two kernel settings. When one cannot be
// written, a port, a VLAN or a tunnel goes on with no Linux side: the kernel could learn a default
// route from a router advertisement there. A dummy and a bond keep theirs.
func giveHostSide(backend HostSideBackend, req HostSideRequest, vlans []hostSideVLAN) (hostSideChange, error) {
	side, err := backend.EnsureHostSide(req)
	change := hostSideChange{req: req, side: side}
	if err != nil {
		return change, err
	}
	cause := hostSettings.write(backend, req.Interface, side)
	if cause == nil {
		return change, nil
	}
	if req.Kind == HostSideOwned {
		return change, backend.FailHostSide(req.Interface, cause)
	}
	for i := range vlans {
		vlan := vlans[i].on(side.HostName)
		removed, err := backend.RemoveHostSide(vlan.Interface)
		if removed || isMissingAnswer(err) {
			change.lost = append(change.lost, vlan)
			hostSettings.forget(vlan.Interface)
		}
		if err != nil {
			return change, err
		}
	}
	err = backend.FailHostSide(req.Interface, cause)
	if err != nil && !isMissingAnswer(err) {
		return change, err
	}
	if !side.Made {
		change.lost = append([]HostSideRequest{req}, change.lost...)
	}
	if err != nil {
		return change, err
	}
	hostSettings.forget(req.Interface)
	change.side = HostSideResult{}
	return change, nil
}

// remakeHostSide gives the interface name of cfg its Linux side after Ze made the interface again.
// The addresses come after it, so they reach Linux with no FinishHostSides.
func remakeHostSide(cfg *ifaceConfig, devices map[string]string, name string, b Backend) error {
	backend, capable := hostSideBackend(cfg, b)
	// refuse-by-default: guards recreateManagedInterface -- on the kernel backend the device it made is the Linux side
	if !capable {
		return nil
	}
	barred := hostSideBarred(cfg, devices)
	if barred[name] {
		return nil
	}
	trees := hostSideTrees(cfg, devices)
	for i := range trees {
		tree := &trees[i]
		if tree.disabled {
			continue
		}
		if barred[tree.side.Interface] {
			continue
		}
		if tree.side.Interface == name {
			return errors.Join(backend.PrepareHostSides(), remakeHostSideOf(backend, tree, nil))
		}
		for j := range tree.vlans {
			if tree.vlans[j].side.Interface == name {
				return errors.Join(backend.PrepareHostSides(), remakeHostSideOf(backend, tree, &tree.vlans[j]))
			}
		}
	}
	return nil
}

// finishRemadeHostSides finalizes host-side LCP pairs after remade devices and
// their addresses are restored so VPP syncs addresses and link state onto the
// restored TAP devices. On backends without host-side pairs (such as kernel) it
// is a no-op.
func finishRemadeHostSides(cfg *ifaceConfig, b Backend) error {
	backend, capable := hostSideBackend(cfg, b)
	// refuse-by-default: guards wholeDevices.remake -- on the kernel backend the device itself is the Linux side
	if !capable {
		return nil
	}
	return backend.FinishHostSides()
}

// remakeHostSideOf makes the Linux side of vlan, or of the interface of tree when vlan is nil. The
// name of a VLAN device follows that of its parent, which only the backend knows.
func remakeHostSideOf(backend HostSideBackend, tree *hostSideTree, vlan *hostSideVLAN) error {
	parent, err := giveHostSide(backend, tree.side, nil)
	if err != nil {
		return err
	}
	if vlan == nil {
		return nil
	}
	if parent.side.Place == HostSideNone {
		return nil
	}
	_, err = giveHostSide(backend, vlan.on(parent.side.HostName), nil)
	return err
}

// remakeOwnedHostSide gives a bond of VPP that the apply made again its Linux side.
func remakeOwnedHostSide(b Backend, name string) error {
	backend, capable := b.(HostSideBackend)
	// refuse-by-default: guards runBondVPPRecreateReload -- a backend that gives no Linux side made the whole bond
	if !capable {
		return nil
	}
	_, err := giveHostSide(backend, ownedHostSide(name), nil)
	return err
}

// giveHostSidesOnConnect asks for the Linux sides of the running config again, after a connection
// to a VPP that still has its interfaces. What stood in the way of one can be gone, and no apply
// runs then. The caller MUST keep commits out.
func giveHostSidesOnConnect(cfg *ifaceConfig, b Backend) error {
	applyMu.Lock()
	defer applyMu.Unlock()
	step := openCommitStep(b)
	defer step.close()
	p, err := openHostSides(cfg, step.backend, nil)
	if err != nil {
		return err
	}
	if p.backend == nil {
		return nil
	}
	infos, err := step.backend.ListInterfaces()
	if err != nil {
		return err
	}
	p.bind(cfg.bindDevices(infos))
	for i := range p.trees {
		tree := &p.trees[i]
		if tree.disabled {
			continue
		}
		if tree.side.Kind != HostSideOwned {
			continue
		}
		if err := p.own(tree.side.Interface); err != nil {
			return err
		}
	}
	if err := p.give(); err != nil {
		return err
	}
	if missing := step.missing(); missing != nil {
		return missing
	}
	p.settle()
	return nil
}
