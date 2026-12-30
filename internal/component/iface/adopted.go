// Design: docs/architecture/config/apply-ordering.md -- objects the kernel had before a commit names them
// Related: operation.go -- the plan, which makes no object that is there
// Related: adoption.go -- the record of what the commits took over, for a config that comes back
// Related: instance_undo.go -- configUndo, which leaves those objects in place
// Related: commit_hold.go -- commitHold, which calls giveBackHeld once every undo has run
// Related: config_apply.go -- rememberPreviousManaged, the scope of the deletions of an apply
// Related: config_bond_apply.go -- the release of the ports that leave a bridge or a bond
// Related: mac_verify.go -- verifyMACChanges, called from readHeldFrom

package iface

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/opererr"
)

// heldInterface is what the kernel had for one device before a commit changed it.
type heldInterface struct {
	kind string
	// owner is the component of Ze whose mark the device has, or "".
	owner string
	// peer is the other end of a veth, or "" when it is not known. master is the bridge, the
	// bond or the VRF device that the device is in, or "".
	peer, master string
	// parent is the device that a VLAN is over, or "" when that one is not known. vlan says that
	// the device is one: its kind reads as that of a network card.
	parent  string
	vlan    bool
	mac     string
	admin   AdminState
	stp     BridgeSTP
	qos     unitQoS
	qosRead bool
	loose   bool // a VLAN that does not follow its parent up and down
	addrs   []string
	// learned are the addresses that something else than a config gives and takes: a lease,
	// a router advertisement, the kernel itself.
	learned map[string]bool
	// leases are the learned addresses of the DHCP client of the system, with their end.
	leases map[string]heldLease
	// routes are those over the device that nobody writes again (RouteHolder). readHeld fills
	// them in, for the devices whose routes the commit can take.
	routes []HeldRoute
	// leased are the addresses of Ze's own DHCP client, which are learned too.
	leased map[string]bool
	// settings has the words of `ip address` for an address whose label, peer, scope or
	// noprefixroute is not the default. Ze gives an address back without them.
	settings map[string]string
	// stayed are the addresses that were still there once the commits were applied (settled).
	stayed map[string]bool
}

// heldInterfaces is keyed by the kernel name. nil means that nobody read it, and then nothing
// counts as held.
type heldInterfaces map[string]heldInterface

// heldIn leaves out the addresses that a plugin registers: they come and go with the plugin,
// and each apply adds the ones that are registered then.
func heldIn(infos []InterfaceInfo) heldInterfaces {
	held := make(heldInterfaces, len(infos))
	names := make(map[int]string, len(infos))
	for i := range infos {
		if infos[i].Index != 0 {
			names[infos[i].Index] = infos[i].Name
		}
	}
	addrs, learned := currentAddrLists(infos), learnedAddrSet(infos, nil)
	leased := leasedAddressSet()
	owned, _ := ownedAddresses()
	read := time.Now()
	for i := range infos {
		info := &infos[i]
		peer := ""
		if info.Type == TypeVeth {
			peer = names[info.PeerIndex]
		}
		device := heldInterface{
			kind: infoToZeType(info), peer: peer, master: names[info.MasterIndex],
			mac: info.MAC, admin: info.AdminState, stp: info.BridgeSTP, loose: info.LooseBinding, learned: map[string]bool{},
			leased: map[string]bool{}, settings: map[string]string{},
		}
		if info.Type == linkTypeVLAN {
			device.vlan, device.parent = true, names[info.ParentIndex]
		}
		if owner, marked := strings.CutPrefix(info.Alias, ownedDeviceAliasPrefix); marked {
			device.owner = owner
		}
		device.qos, device.qosRead = heldVLANQoS(info)
		device.leases = systemLeases(info, leased[info.Name], read)
		for at, cidr := range addrs[info.Name] {
			if owned[info.Name][cidr] {
				continue
			}
			if leased[info.Name][cidr] {
				device.leased[cidr] = true
			}
			if settings := info.Addresses[at].Settings; settings != "" {
				device.settings[cidr] = settings
			}
			device.addrs = append(device.addrs, cidr)
			device.learned[cidr] = learned[info.Name][cidr] || leased[info.Name][cidr]
		}
		held[info.Name] = device
	}
	return held
}

// heldForPlan answers what the kernel has while a commit is planned. infos is the listing the
// planner took, or nil when it needed none.
//
// A backend that is not there, or that is not connected yet, holds nothing here: the plan then
// makes every object it adds, and the kernel refuses one that is there. Any other failed read
// refuses the commit, as configure-interfaces does when it cannot list.
func heldForPlan(infos []InterfaceInfo, b Backend) (heldInterfaces, error) {
	if infos != nil {
		return heldIn(infos), nil
	}
	held := heldInterfaces{}
	if b == nil {
		return held, nil
	}
	infos, err := b.ListInterfaces()
	if errors.Is(err, ErrBackendNotReady) {
		return held, nil
	}
	if err != nil {
		return nil, fmt.Errorf("list the interfaces: %w", err)
	}
	return heldIn(afterOwedUndo(infos)), nil
}

// isForeignInstance reports whether device is a VRF device that Ze did not make. A commit takes
// it over when it gives an instance its name and its table.
func (h heldInterfaces) isForeignInstance(device string) bool {
	return h[device].kind == linkTypeVRF && h[device].owner == ""
}

func (h heldInterfaces) has(device string) bool {
	_, found := h[device]
	return found
}

// takesOver reports whether the config takes device over as it is: it is there, it is of that
// kind, and no component of Ze owns it. A veth has to have the peer of the config too. The
// create of any other device is planned, and the kernel refuses it.
func (h heldInterfaces) takesOver(device, kind, peer string) bool {
	held, found := h[device]
	if !found {
		return false
	}
	if held.owner != "" {
		return false
	}
	if kind == TypeVeth && held.peer != peer {
		return false
	}
	return held.kind == kind
}

// hasAddress reports whether device has cidr for good. A learned address goes away on its own,
// so it does not stand for a configured one.
func (h heldInterfaces) hasAddress(device, cidr string) bool {
	return slices.Contains(h[device].addrs, cidr) && !h[device].learned[cidr]
}

// readHeld keeps what the kernel has before the commit of cfg changes it, for the undo, and
// refuses a device that the undo could not give back. It MUST run at the verify: the
// operations that add an interface or an address run before configure-interfaces does.
//
// A commit that changes the backend reads nothing: the devices of one say nothing of the other.
//
// An undo that failed ends here: what running took over is Ze's for the commit of cfg.
func (cfg *ifaceConfig) readHeld(running *ifaceConfig) error {
	cfg.held, cfg.adopts = nil, nil
	if running != nil {
		running.setSpared(running.held, false)
	}
	if cfg.changesBackend(running) {
		return cfg.judgeBackend(running)
	}
	b := GetBackend()
	if b == nil {
		return nil
	}
	if running == nil {
		return nil
	}
	step := openCommitStep(b)
	defer step.close()
	return step.judgeRead("interface config verify", cfg.readHeldFrom(running, step.backend))
}

// readHeldFrom is the part of readHeld that reads b.
func (cfg *ifaceConfig) readHeldFrom(running *ifaceConfig, b Backend) error {
	infos, err := b.ListInterfaces()
	if errors.Is(err, ErrBackendNotReady) {
		return nil
	}
	if err != nil {
		return opererr.Wrap(err,
			"Ze could not read the interfaces of the system before the commit",
			"without that, a commit that fails later could remove an address that was there",
			"ze show interface")
	}
	infos = afterOwedUndo(infos)
	cfg.held = heldIn(infos)
	if err := cfg.judgeNames(running, infos); err != nil {
		return err
	}
	cfg.adopts = adoptionOf(cfg, cfg.held, infos)
	if record := adoptions.Load(); record.inWindow() && record.since == nil {
		// Nobody read what was there before the commits of this window, so what running made does
		// not count as that.
		cfg.adopts = cfg.adopts.withoutMade(running.madeDevices(running.bindDevices(infos)))
	}
	routed := cfg.disturbedDevices(running, infos)
	if record := adoptions.Load(); record.inWindow() {
		maps.Copy(routed, record.since.routed(true)) // To see which of them somebody removed.
	}
	if err := cfg.held.readRoutes(routed, b); err != nil {
		return err
	}
	if err := cfg.refuseTakeOver(running, infos, b); err != nil {
		return err
	}
	return cfg.verifyMACChanges(infos, b)
}

// disturbedDevices answers the devices that can lose a route in the commit of cfg: one that
// only one of the two configs names, one that loses an address, one that changes its instance or
// its bridge, one that is made again or set down, one whose DHCP client goes, and each VLAN over
// one of them. To read the routes of every device would cost a router with a full table a walk
// over it for each commit.
func (cfg *ifaceConfig) disturbedDevices(running *ifaceConfig, infos []InterfaceInfo) map[string]bool {
	devices, runningDevices := cfg.bindDevices(infos), running.bindDevices(infos)
	before := adoptionOf(running, cfg.held, infos)
	addrs, _, _ := cfg.desiredState(devices)
	layout := cfg.instanceLayout(devices)
	ports, runningPorts := cfg.portDevices(devices), running.portDevices(runningDevices)
	disturbed := map[string]bool{}
	for device := range cfg.held {
		held := cfg.held[device]
		named, wasNamed := cfg.adopts.changes(device), before.changes(device)
		if !named && !wasNamed {
			continue
		}
		loses := slices.ContainsFunc(held.addrs, func(cidr string) bool {
			return !held.learned[cidr] && !slices.Contains(addrs[device], cidr)
		})
		moves := layout.places[device].Instance != cfg.held.instanceOf(device) || ports[device] != runningPorts[device]
		if named != wasNamed || loses || moves {
			disturbed[device] = true
		}
	}
	targets, runningTargets := newInterfaceTargets(cfg, devices), newInterfaceTargets(running, runningDevices)
	maps.Copy(disturbed, cfg.replacedDevices(running, targets, runningTargets, infos))
	clients := configuredDHCP(cfg)
	for unit, params := range configuredDHCP(running) {
		if clients[unit] == params {
			continue
		}
		if device, bound := runningTargets.device(unit.ifaceName); bound && len(cfg.held[device].leased) != 0 {
			disturbed[device] = true
		}
	}
	links := newLinkTable(infos)
	for range maxParents { // One more VLAN over a VLAN in each pass.
		for i := range infos {
			if infos[i].Type != linkTypeVLAN {
				continue
			}
			if parent := links.byIndex[infos[i].ParentIndex]; parent != nil && disturbed[parent.Name] {
				disturbed[infos[i].Name] = true
			}
		}
	}
	return disturbed
}

// replacedDevices answers the devices that the apply of cfg deletes and makes again under the same
// name, or sets down for a moment: the ports of a cross-connect that changes, a tunnel with other
// settings, and a bond with an option that the kernel takes only while the bond is down. Each one
// loses its routes, though its addresses are the same in both configs.
func (cfg *ifaceConfig) replacedDevices(running *ifaceConfig, targets, runningTargets interfaceTargets, infos []InterfaceInfo) map[string]bool {
	replaced := cfg.remadeDevices(running)
	specs := indexTunnelSpecs(running)
	for i := range cfg.Tunnel {
		if spec, was := specs[cfg.Tunnel[i].Name]; was && spec != cfg.Tunnel[i].Spec {
			replaced[cfg.Tunnel[i].Name] = true
		}
	}
	primary := func(spec *BondSpec, targets interfaceTargets) string {
		if spec.Mode != BondModeActiveBackup {
			return ""
		}
		if spec.Primary == "" {
			return ""
		}
		device, bound := targets.device(spec.Primary)
		// refuse-by-default: guards classifyBondSpecReload -- a primary with no device is none, as in the bond itself
		if !bound {
			return ""
		}
		return device
	}
	bonds, byName := indexBondEntries(running), indexInterfaceInfos(infos)
	for i := range cfg.Bond {
		spec := &cfg.Bond[i].Spec
		action := bondReloadNone
		if before, was := bonds[cfg.Bond[i].Name]; was {
			action = classifyBondSpecReload(before.Spec, *spec, primary(&before.Spec, runningTargets), primary(spec, targets), cfg.Backend)
		}
		if info, there := byName[cfg.Bond[i].Name]; there && action == bondReloadNone {
			action = classifyBondReload(info.Bond, *spec, primary(spec, targets), cfg.Backend)
		}
		if action != bondReloadNone && action != bondReloadLive {
			replaced[cfg.Bond[i].Name] = true
		}
	}
	return replaced
}

// refuseOwnedDevices refuses a device that is there, that cfg names for the first time, and that
// another component of Ze owns. freed are the names that cfg takes back.
func (cfg *ifaceConfig) refuseOwnedDevices(running *ifaceConfig, freed map[string]freedName, r *nameRefusal) error {
	_, wanted, _ := cfg.desiredState(r.devices)
	_, managed, _ := running.desiredState(r.previousDevices)
	for _, name := range sortedManagedNames(wanted) {
		if managed[name] {
			continue
		}
		if _, back := freed[name]; back {
			continue
		}
		owner, kind := cfg.held[name].owner, cfg.ifaceType(name)
		// No component marks a VLAN, the one device of a config that has no kind here.
		if owner != "" && kind != "" {
			return opererr.New(
				"interface "+name+" is there already, and the "+owner+" component of Ze owns it",
				"that component makes and deletes the device, so the interface section cannot have it too",
				"delete interface "+kind+" "+name)
		}
	}
	return nil
}

// refuseTakeOver refuses a WireGuard device that is there, that cfg names for the first time, and
// that has settings of its own. Its keys are secrets, so Ze keeps none to give back.
func (cfg *ifaceConfig) refuseTakeOver(running *ifaceConfig, infos []InterfaceInfo, b Backend) error {
	_, wanted, _ := cfg.desiredState(cfg.bindDevices(infos))
	_, managed, _ := running.desiredState(running.bindDevices(infos))
	for _, name := range sortedManagedNames(wanted) {
		if managed[name] {
			continue
		}
		held, found := cfg.held[name]
		if !found {
			continue
		}
		if cfg.ifaceType(name) != zeTypeWireguard {
			continue
		}
		if held.kind != zeTypeWireguard {
			continue
		}
		if err := cfg.refuseOtherWireguard(name, b); err != nil {
			return err
		}
	}
	return nil
}

func (cfg *ifaceConfig) refuseOtherWireguard(name string, b Backend) error {
	const why = "a commit that fails later could not give the device its own keys and peers back"
	for i := range cfg.Wireguard {
		if cfg.Wireguard[i].Name != name {
			continue
		}
		held, err := b.GetWireguardDevice(name)
		if err != nil {
			return opererr.Wrap(err,
				"WireGuard interface "+name+" is there already, and Ze could not read its settings", why,
				"ip link delete "+name)
		}
		if !wireguardHolds(&held, &cfg.Wireguard[i].Spec) {
			return opererr.New(
				"WireGuard interface "+name+" is there already, with other keys, port or peers than the config", why,
				"ip link delete "+name)
		}
	}
	return nil
}

// sparesDevice, sparesAddress and sparesPort answer what the apply after a refused commit, or
// of a config that comes back (applyFor), leaves in place. cfg is the config that goes. They
// answer false for a config that nobody
// undoes, and for nil: an accepted commit makes the device Ze's, and a later one deletes it.
//
// A commit never takes over the device of another component of Ze. So when that component had
// the device, the one of cfg is another one, and it is not spared.
func (cfg *ifaceConfig) sparesDevice(device string) bool {
	return cfg != nil && cfg.undone && cfg.held.has(device) && cfg.held[device].owner == ""
}

func (cfg *ifaceConfig) sparesAddress(device, cidr string) bool {
	return cfg != nil && cfg.undone && slices.Contains(cfg.held[device].addrs, cidr)
}

func (cfg *ifaceConfig) sparesPort(port, holder string) bool {
	return cfg != nil && cfg.undone && cfg.held[port].master == holder
}

// sparesInstance reports whether the placement leaves the VRF device to whoever made it.
func (cfg *ifaceConfig) sparesInstance(device string) bool {
	return cfg != nil && cfg.undone && cfg.held.isForeignInstance(device)
}

// appliedDevices answers the devices whose link settings an apply of cfg decides.
func (cfg *ifaceConfig) appliedDevices(devices map[string]string) map[string]bool {
	applied := make(map[string]bool)
	for _, known := range cfg.interfaceDevices(devices) {
		if known.Disabled {
			continue
		}
		if known.Device != "" {
			applied[known.Device] = true
		}
	}
	for port := range cfg.portDevices(devices) {
		applied[port] = true
	}
	return applied
}

// macDevices answers the devices that cfg gives a MAC address.
func (cfg *ifaceConfig) macDevices(devices map[string]string) map[string]bool {
	given := make(map[string]bool)
	entries := allIfaceEntries(cfg)
	for i := range entries {
		if entries[i].Disable {
			continue
		}
		if entries[i].MACAddress == "" {
			continue
		}
		if device, bound := deviceFor(devices, entries[i].Name); bound {
			given[device] = true
		}
	}
	return given
}

// giveBackHeld gives each device that cfg, a refused config, changed what it had before the
// commit. running is the config before cfg, and every undo of the commit MUST have run.
func (cfg *ifaceConfig) giveBackHeld(running *ifaceConfig, b Backend) []error {
	if cfg.held == nil {
		return nil // Nobody read the kernel, so nothing counts as changed.
	}
	step := openCommitStep(b)
	defer step.close()
	infos, err := step.backend.ListInterfaces()
	if err != nil {
		return []error{fmt.Errorf("list the interfaces after the undo: %w", err)}
	}
	return step.withMissing(adoptionOf(cfg, cfg.held, infos).giveBack(running, infos, step.backend))
}

// touched answers the held devices that the commits of a can have changed, in order. A bond that
// changes its mode frees each port, also one the config does not name, and so does a placement
// with a stray.
func (a *adoption) touched() []string {
	var touched []string
	for _, device := range slices.Sorted(maps.Keys(a.held)) {
		_, addressed := a.added[device]
		if addressed || a.applied[device] || a.applied[a.held[device].master] || a.strays[device] {
			touched = append(touched, device)
		}
	}
	return touched
}

// missing answers the addresses that device held for good and does not have now. It answers none
// while device is in another instance than it was: they would be addresses of that one.
func (a *adoption) missing(now heldInterfaces, device string) []string {
	if !a.held.inPlace(now, device) {
		return nil
	}
	var missing []string
	for _, cidr := range a.held[device].addrs {
		if !a.held[device].learned[cidr] && !slices.Contains(now[device].addrs, cidr) {
			missing = append(missing, cidr)
		}
	}
	return missing
}

// returnAddresses gives each device the addresses it held and does not have now.
func (a *adoption) returnAddresses(now heldInterfaces, b Backend) []error {
	var errs []error
	failed := func(device, cidr, life string, err error) {
		if err != nil {
			errs = append(errs, &notGivenBack{
				device: device, kind: operationIDAddress, value: cidr, fix: "ip address add " + cidr + " dev " + device + life, cause: err,
			})
		}
	}
	for _, device := range a.touched() {
		for _, cidr := range a.missing(now, device) {
			failed(device, cidr, "", b.AddAddress(device, cidr))
		}
		for _, cidr := range a.lostLeases(now, device) {
			lease := a.held[device].leases[cidr]
			failed(device, cidr, lease.words(), lease.giveBack(b, device, cidr))
		}
	}
	return errs
}

// returnEarly gives the addresses back that the apply of the earlier config needs there. That
// apply removes the ones of the commit, and the kernel deletes every route of a device with its
// last IPv4 address. giveBack comes after the apply and tries again, so a caller that gets that
// far does not need the answer.
func (a *adoption) returnEarly(b Backend) []error {
	if a == nil {
		return nil
	}
	step := openCommitStep(b)
	defer step.close()
	infos, err := step.backend.ListInterfaces()
	if err != nil {
		return []error{fmt.Errorf("list the interfaces before the undo: %w", err)}
	}
	return step.withMissing(a.returnAddresses(heldIn(infos), step.backend))
}

// giveBack gives each device that the commits of a changed what it had before them. It MUST run
// after the apply of running, which leaves in place what the spares methods name and decides
// the settings of its own devices. infos is a listing from after that apply. It goes on after a
// failure, and answers each one.
//
// The held addresses come first, so that no device is without one when an address of the commits
// goes. They come again at the end: a device that is set down, or put in a bond, loses its IPv6
// ones. The routes need the addresses, so they are last.
func (a *adoption) giveBack(running *ifaceConfig, infos []InterfaceInfo, b Backend) []error {
	runningDevices := running.bindDevices(infos)
	a = a.withStrays(running.configuredDevices(runningDevices))
	held, added := a.held, a.added
	wanted, _, _ := running.desiredState(runningDevices)

	now := heldIn(infos)
	link := heldLink{
		b: b, held: held, now: now, applied: running.appliedDevices(runningDevices),
		ports: running.portDevices(runningDevices), macs: running.macDevices(runningDevices),
	}
	a.returnEarly(b)
	var errs []error
	for _, device := range a.touched() {
		if !now.has(device) {
			continue
		}
		for _, cidr := range now[device].addrs {
			if !slices.Contains(added[device], cidr) {
				continue
			}
			if slices.Contains(wanted[device], cidr) {
				continue
			}
			if slices.Contains(held[device].addrs, cidr) {
				continue
			}
			errs = append(errs, removeAddressIfThere(b, device, cidr))
		}
		errs = append(errs, link.giveBack(device))
	}

	infos, err := b.ListInterfaces()
	if err != nil {
		return append(errs, fmt.Errorf("list the interfaces after the undo: %w", err))
	}
	now = heldIn(infos)
	return slices.Concat(errs, a.returnAddresses(now, b), a.displaced(running, now), a.bareAddresses(now), held.returnRoutes(now, b))
}

// heldLink gives a device its link settings of before a commit. applied, ports and macs are
// what the running config decides: its devices, its ports, and the devices it gives a MAC
// address.
type heldLink struct {
	b         Backend
	held, now heldInterfaces
	applied   map[string]bool
	ports     map[string]string
	macs      map[string]bool
}

func (l *heldLink) giveBack(device string) error {
	before, now := l.held[device], l.now[device]
	home := l.held.inPlace(l.now, device)
	var errs []error
	if l.ports[device] == "" {
		if before.master != now.master && l.now.has(before.master) {
			entered, err := l.enter(before.master, device)
			home = home || entered
			errs = append(errs, err)
		}
		// A port of a bond has the MAC address of the bond.
		if before.mac != "" && !l.macs[device] && l.held[before.master].kind != TypeBond {
			errs = append(errs, l.setMAC(device, before.mac))
		}
	}
	if l.applied[device] {
		return errors.Join(errs...)
	}
	if !home { // Up, it would run with the routes of another instance.
		return errors.Join(errs...)
	}
	if before.stp != BridgeSTPUnreported && before.stp != now.stp {
		errs = append(errs, l.b.BridgeSetSTP(device, before.stp == BridgeSTPOn))
	}
	if before.qosRead && now.qosRead {
		if !qosMapsAgree(before.qos.ingress, now.qos.ingress) || !qosMapsAgree(before.qos.egress, now.qos.egress) {
			errs = append(errs, l.b.UpdateVLANQoSMap(device, before.qos.ingress, before.qos.egress))
		}
	}
	if before.loose != now.loose { // Before a parent goes up, which sets up a VLAN that is not loose.
		errs = append(errs, setVLANLoose(l.b, device, before.loose))
	}
	if before.admin == AdminStateUp {
		errs = append(errs, setAdmin(l.b, device, AdminStateUp, l.b.SetAdminUp))
	}
	if before.admin == AdminStateDown {
		errs = append(errs, setAdmin(l.b, device, AdminStateDown, l.b.SetAdminDown))
	}
	return errors.Join(errs...)
}

// enter makes device a port of holder again, and reports whether it did. The placement gives a
// device the VRF device of an instance of Ze back, so that one is not entered here, and displaced
// warns when it did not. One that somebody else made is entered. A master of a kind that Ze does
// not use, such as a team, is left to the operator: the answer names the command.
func (l *heldLink) enter(holder, device string) (bool, error) {
	if l.held.isForeignInstance(holder) {
		kernel, capable := l.b.(InstanceBackend)
		if !capable {
			return false, instancesUnsupported(holder)
		}
		err := kernel.JoinInstance(device, holder)
		return err == nil, err
	}
	if l.held[holder].kind == TypeBridge {
		err := l.b.BridgeAddPort(holder, device)
		return err == nil, err
	}
	if l.held[holder].kind == TypeBond {
		err := l.b.BondAddMember(holder, device, BondSpec{Name: holder})
		return err == nil, err
	}
	if l.held[holder].kind == linkTypeVRF {
		return false, nil
	}
	return false, &notGivenBack{
		device: device, kind: "master", value: holder, cause: errOtherMaster,
		fix: "ip link set dev " + device + " master " + holder,
	}
}

func (l *heldLink) setMAC(device, mac string) error {
	now, err := l.b.GetMACAddress(device)
	if err != nil {
		return err
	}
	if sameMAC(now, mac) {
		return nil
	}
	return l.b.SetMACAddress(device, mac)
}
