// Design: docs/architecture/iface/management.md -- the kernel is brought to the network instances of a config
// Related: instance_backend.go -- InstanceBackend, the writes this file orders
// Related: instance_moves.go -- the members, and the devices that have to be down for them
// Related: instance_config.go -- which kernel device an instance takes
// Related: instance_sockets.go -- the sysctl values a named instance needs
// Related: config_apply.go -- applyBackendStep and bindDevices

package iface

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"net/netip"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/core/iprule"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/rtproto"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/core/vrfnet"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// instanceAlias marks the VRF device of a network instance as Ze's. No name follows it,
// because the device has the name of its instance.
const instanceAlias = ownedDeviceAliasPrefix + networkinstance.InstanceListKey

// instanceRuleFamilies holds the v6 argument of the rule and route calls, in the order
// this file makes them. A run uses those of instanceState.families.
var instanceRuleFamilies = [...]bool{false, true}

// ruleProtocolKernel is RTPROT_KERNEL, the protocol of the l3mdev rule that the kernel adds
// and that Ze adds in its place.
const ruleProtocolKernel uint8 = 2

// unplacedReason says why a member is not in its instance after placeInterfaces.
type unplacedReason uint8

const (
	unplacedUnspecified unplacedReason = iota
	// unplacedOwed is a member with no device, which no apply makes: a missing network
	// card, a VLAN unit over one, or a PPPoE client with no session. It is no failure.
	unplacedOwed
	// unplacedUncreated is a member whose device this apply has still to create.
	unplacedUncreated
	// unplacedPort is a member that is still a port of a bridge or a bond. The apply
	// takes it out when the config no longer lists it there.
	unplacedPort
)

// unplacedMember is a member that placeInterfaces left out of its instance.
type unplacedMember struct {
	instanceMember
	Reason unplacedReason
}

// refusal answers the error of a member that is still out of its instance after the
// interface apply created every device, or nil for one that is owed.
func (m *unplacedMember) refusal() error {
	var problem, why, fix textbuf.Buffer
	problem.Str("network instance ").Str(m.Instance).Str(": interface ").Quoted(m.Name)
	switch m.Reason {
	case unplacedOwed:
		return nil
	case unplacedUncreated:
		problem.Str(" has no device after the apply that creates it")
		why.Str("a member has to be in its instance before it gets an address")
	case unplacedPort:
		problem.Str(" is a port of a bridge or a bond")
		why.Str("a device has one master, and the VRF device of the instance has to be it")
	case unplacedUnspecified:
		panic("BUG: iface: a member was left out of its network instance with no reason")
	default:
		panic("BUG: iface: a member was left out of its network instance for an unknown reason")
	}
	fix.Str("delete network instance ").Str(m.Instance).Str(" interface ").Str(m.Name)
	return opererr.New(problem.String(), why.String(), fix.String())
}

// placeInterfaces brings the kernel to the named network instances of cfg: the sysctl
// values, the routing rules, the VRF devices with their unreachable default routes, and
// the members. previous is the config the kernel was last told, or nil at a start. A
// second call with the same config writes nothing.
//
// It answers the members it left out. The caller MUST run it again once it has created
// the devices of cfg, before it adds an address, and MUST then fail on each refusal of
// unplacedMember.
//
// A call that fails undoes what it did. One that succeeds puts its undo in journal as one
// entry. MUST NOT run at the same time as another change of the interfaces.
func placeInterfaces(cfg, previous *ifaceConfig, b Backend, journal *sdk.Journal) ([]unplacedMember, error) {
	if tb, ok := b.(TableInstanceBackend); ok {
		return placeTableInstances(cfg, previous, b, tb, journal)
	}
	wanted := cfg.Instances.Named()
	hadInstances := false
	if previous != nil {
		hadInstances = len(previous.Instances.Named()) > 0
		if len(wanted) == 0 && !hadInstances {
			return nil, nil // Nothing to place, so nothing to read either.
		}
	}
	kernel, capable := b.(InstanceBackend)
	if !capable {
		return nil, refuseInstances(wanted)
	}
	state, err := readInstanceState(b, kernel)
	if err != nil {
		if len(wanted) == 0 && !hadInstances {
			// A start with no instance only looks for what an earlier run left.
			reportInstancesUnread(err)
			return nil, nil
		}
		return nil, err
	}
	report.ClearWarning(reportSourceIface, codeDoctorIfaceStateUnread, subjectInstancesUnread)

	if len(wanted) > 0 && !slices.Contains(state.families, false) {
		return nil, refuseWithoutRules(wanted[0].Name)
	}

	devices, previousDevices := cfg.bindDevices(state.infos), previous.bindDevices(state.infos)
	p := &instancePlacer{
		backend: b, kernel: kernel, state: state, journal: sdk.NewJournal(),
		wanted:   wanted,
		members:  cfg.instanceMembers(devices),
		kept:     cfg.configuredDevices(devices),
		previous: previous, previousDevices: previousDevices, made: previous.madeDevices(previousDevices),
		spared: cfg.sparedBy(previous),
		placed: map[string]bool{}, fresh: map[string]bool{}, adopted: map[string]bool{}, released: map[string]bool{},
	}
	for device := range cfg.remadeDevices(previous) {
		delete(p.kept, device) // The apply deletes it, and makes another one of that name.
	}
	before := previous.instanceMembers(previousDevices)
	for i := range before {
		p.placed[before[i].Device] = true
	}
	p.readAddresses(cfg, devices)
	if err := p.plan(hadInstances); err != nil {
		return nil, err
	}
	report.ClearWarning(reportSourceIface, codeDoctorInstanceDevice, subjectLostInstance)
	p.planMoves()
	unplaced, err := p.run()
	if err != nil {
		return nil, errors.Join(err, p.undoAll())
	}
	if previous == nil {
		instanceStartupDevices.recordStartup(p.wanted, p.fresh)
	} else {
		instanceStartupDevices.recordReload(p.wanted, p.fresh, p.gone)
	}
	if p.journal.Len() == 0 {
		return unplaced, nil
	}
	return unplaced, applyBackendStep(b, journal, func() error { return nil }, p.undoAll)
}

// refuseInstances answers for a backend that can hold no instance. Such a backend also has
// none to take away, so a config without one passes.
func refuseInstances(wanted []networkinstance.Instance) error {
	if len(wanted) == 0 {
		return nil
	}
	return instancesUnsupported(wanted[0].Name)
}

// placeTableInstances reconciles VPP IPv4/IPv6 FIB tables and sw_interface_set_table
// bindings for TableInstanceBackend: creates missing 1000..1999 tables, binds
// instance interfaces to instance.TableID and former/default members back to
// cfg.VPPMainTableID before deleting retired 1000..1999 tables.
func placeTableInstances(cfg, previous *ifaceConfig, b Backend, tb TableInstanceBackend, journal *sdk.Journal) ([]unplacedMember, error) {
	tb.SetMainTableID(cfg.VPPMainTableID)
	wanted := cfg.Instances.Named()
	hadInstances := previous != nil && len(previous.Instances.Named()) > 0
	mainTableActive := cfg.VPPMainTableID != 0 || (previous != nil && previous.VPPMainTableID != 0)
	if len(wanted) == 0 && !hadInstances && previous != nil && !mainTableActive {
		return nil, nil
	}

	tables, err := tb.ListInstanceTables()
	if err != nil {
		if len(wanted) == 0 && !hadInstances && !mainTableActive {
			reportInstancesUnread(err)
			return nil, nil
		}
		return nil, err
	}
	if len(wanted) == 0 && !hadInstances && !mainTableActive && !slices.ContainsFunc(tables, func(t InstanceTable) bool {
		return iprule.VRFTables.Contains(t.TableID)
	}) {
		return nil, nil
	}

	infos, err := b.ListInterfaces()
	if err != nil {
		if len(wanted) == 0 && !hadInstances && !mainTableActive {
			reportInstancesUnread(err)
			return nil, nil
		}
		return nil, err
	}
	bindings, err := tb.ListInterfaceTableBindings()
	if err != nil {
		if len(wanted) == 0 && !hadInstances && !mainTableActive {
			reportInstancesUnread(err)
			return nil, nil
		}
		return nil, err
	}
	report.ClearWarning(reportSourceIface, codeDoctorIfaceStateUnread, subjectInstancesUnread)

	have4 := make(map[uint32]bool, len(tables))
	have6 := make(map[uint32]bool, len(tables))
	for i := range tables {
		if tables[i].IsIP6 {
			have6[tables[i].TableID] = true
		} else {
			have4[tables[i].TableID] = true
		}
	}

	wantedMap := make(map[uint32]networkinstance.Instance, len(wanted))
	for i := range wanted {
		wantedMap[wanted[i].TableID] = wanted[i]
	}

	stepJournal := sdk.NewJournal()
	undoAll := func() error { return errors.Join(stepJournal.Rollback()...) }
	runStep := func(apply, undo func() error) error {
		return applyBackendStep(b, stepJournal, apply, undo)
	}

	for i := range wanted {
		inst := wanted[i]
		had4, had6 := have4[inst.TableID], have6[inst.TableID]
		if had4 && had6 {
			continue
		}
		if err := runStep(
			func() error { return tb.EnsureInstanceTable(inst.TableID, inst.Name) },
			func() error {
				if !had4 && !had6 {
					return tb.DeleteInstanceTable(inst.TableID)
				}
				return nil
			},
		); err != nil {
			return nil, errors.Join(err, undoAll())
		}
	}

	devices, previousDevices := cfg.bindDevices(infos), previous.bindDevices(infos)
	members := cfg.instanceMembers(devices)
	memberTable := make(map[string]uint32, len(members))
	for i := range members {
		if members[i].Device != "" && !members[i].Disabled {
			memberTable[members[i].Device] = members[i].Table
		}
	}
	previousMember := make(map[string]bool)
	for _, m := range previous.instanceMembers(previousDevices) {
		if m.Device != "" {
			previousMember[m.Device] = true
		}
	}
	liveByName := make(map[string]InterfaceInfo, len(infos))
	for i := range infos {
		liveByName[infos[i].Name] = infos[i]
	}

	var unplaced []unplacedMember
	for i := range members {
		m := members[i]
		if m.Disabled {
			continue
		}
		if m.Device == "" {
			unplaced = append(unplaced, unplacedMember{instanceMember: m, Reason: unplacedOwed})
			continue
		}
		if _, live := liveByName[m.Device]; !live {
			reason := unplacedOwed
			if m.Created {
				reason = unplacedUncreated
			}
			unplaced = append(unplaced, unplacedMember{instanceMember: m, Reason: reason})
		}
	}

	bondMembers := make(map[string]bool)
	for i := range cfg.Bond {
		for _, member := range cfg.Bond[i].Members {
			bondMembers[member] = true
		}
	}
	type tableMove struct {
		name        string
		prevTable   uint32
		targetTable uint32
	}
	var moves []tableMove
	kept := cfg.configuredDevices(devices)
	slices.SortFunc(bindings, func(x, y InterfaceTableBinding) int {
		return cmp.Compare(x.Name, y.Name)
	})
	for i := range bindings {
		bind := bindings[i]
		if bondMembers[bind.Name] {
			continue
		}
		if info, ok := liveByName[bind.Name]; ok && info.MasterIndex != 0 {
			continue
		}
		desired := cfg.VPPMainTableID
		shouldBind := false
		if target, ok := memberTable[bind.Name]; ok {
			desired = target
			shouldBind = true
		} else if iprule.VRFTables.Contains(bind.Table4) || iprule.VRFTables.Contains(bind.Table6) {
			desired = cfg.VPPMainTableID
			shouldBind = true
		} else if kept[bind.Name] && (previousMember[bind.Name] || cfg.VPPMainTableID != 0 || (previous != nil && previous.VPPMainTableID != 0)) {
			desired = cfg.VPPMainTableID
			shouldBind = true
		}
		if !shouldBind {
			continue
		}
		if bind.Table4 == desired && bind.Table6 == desired {
			continue
		}
		prevTable := bind.Table4
		if prevTable == desired {
			prevTable = bind.Table6
		}
		moves = append(moves, tableMove{
			name:        bind.Name,
			prevTable:   prevTable,
			targetTable: desired,
		})
	}

	// Clear stale addresses before rebinding any interface so retiring two VRF
	// interfaces holding overlapping subnets (for instance two ends of a removed
	// pipe cross-connect) into MainTableID does not trigger ADDRESS_IN_USE (-105).
	if len(moves) > 0 {
		desiredAddrs, _, _ := cfg.desiredState(devices)
		currentAddrs := currentAddrLists(infos)
		var previousDesired map[string][]string
		if previous != nil {
			previousDesired, _, _ = previous.desiredState(previousDevices)
		}
		for _, m := range moves {
			ifaceName := m.name
			for _, cidr := range currentAddrs[ifaceName] {
				if slices.Contains(desiredAddrs[ifaceName], cidr) {
					continue
				}
				if prefix, err := netip.ParsePrefix(cidr); err == nil &&
					prefix.Addr().Is6() && prefix.Addr().IsLinkLocalUnicast() &&
					!slices.Contains(previousDesired[ifaceName], cidr) {
					continue
				}
				staleCIDR := cidr
				removed := false
				if err := runStep(
					func() error {
						var applyErr error
						removed, applyErr = removeAddress(b, ifaceName, staleCIDR)
						removed = removed || isMissingAnswer(applyErr)
						return applyErr
					},
					func() error {
						if !removed {
							return nil
						}
						return unlessUndone(b.AddAddress(ifaceName, staleCIDR),
							func() (bool, error) { return deviceHolds(b, ifaceName, staleCIDR) })
					},
				); err != nil {
					return nil, errors.Join(err, undoAll())
				}
			}
		}
	}

	for _, m := range moves {
		ifaceName := m.name
		prevTable := m.prevTable
		targetTable := m.targetTable
		if err := runStep(
			func() error { return tb.SetInterfaceTable(ifaceName, targetTable) },
			func() error { return tb.SetInterfaceTable(ifaceName, prevTable) },
		); err != nil {
			return nil, errors.Join(err, undoAll())
		}
	}

	// Tear down retired 1000..1999 tables only after all interfaces bound to them
	// were detached above (ordered so LIFO undo re-creates the table before moving
	// interfaces back into it).
	prevNames := make(map[uint32]string)
	if previous != nil {
		for _, inst := range previous.Instances.Named() {
			prevNames[inst.TableID] = inst.Name
		}
	}
	staleSet := make(map[uint32]bool)
	for i := range tables {
		id := tables[i].TableID
		if !iprule.VRFTables.Contains(id) {
			continue
		}
		if _, active := wantedMap[id]; !active {
			staleSet[id] = true
		}
	}
	staleIDs := slices.Sorted(maps.Keys(staleSet))
	for _, staleID := range staleIDs {
		id := staleID
		prevName := prevNames[id]
		if err := runStep(
			func() error { return tb.DeleteInstanceTable(id) },
			func() error { return tb.EnsureInstanceTable(id, prevName) },
		); err != nil {
			return nil, errors.Join(err, undoAll())
		}
	}

	if stepJournal.Len() == 0 {
		return unplaced, nil
	}
	return unplaced, applyBackendStep(b, journal, func() error { return nil }, undoAll)
}

func refuseWithoutRules(instance string) error {
	var problem, fix textbuf.Buffer
	problem.Str("network instance ").Str(instance).Str(": this kernel has no routing rules for IPv4")
	fix.Str("delete network instance ").Str(instance)
	return opererr.New(problem.String(), "a routing rule sends the packets of an instance to its table", fix.String())
}

// subjectInstancesUnread is the report-bus subject of a start that could not look for the
// network instances of an earlier run.
const subjectInstancesUnread = "network-instances"

func reportInstancesUnread(err error) {
	const fix = "ip -details link show type vrf; ip rule show; ip -6 rule show"
	loggerPtr.Load().Warn("iface config: could not look for the devices and routing rules of network instances that an earlier run left, so any that are there stay",
		"err", err, "code", codeDoctorIfaceStateUnread, "fix", fix)
	report.RaiseWarningFix(reportSourceIface, codeDoctorIfaceStateUnread, subjectInstancesUnread,
		report.FitMessage("ze could not look for the devices and routing rules of network instances that an earlier run left, so any that are there stay: "+err.Error()), fix)
}

// subjectLostInstance is the report-bus subject of a return to the earlier config whose plan
// repairs no VRF device.
const subjectLostInstance = "network-instances"

// reportLostInstanceKept warns that the plan of a return to the earlier config repairs no VRF
// device, because of err. The next placement that finds no foreign device clears the warning. The
// planner runs twice for a reload, so the log can have the line twice.
func reportLostInstanceKept(err error) {
	fix := fixListVRF
	if refusal, ok := errors.AsType[*opererr.Error](err); ok {
		fix = refusal.Fix()
	}
	if len(fix) > report.FixMax {
		fix = exampleShowDoctor // The bus drops a longer fix with its warning, and the doctor has it whole.
	}
	loggerPtr.Load().Warn("iface config: the return to the earlier config is planned without a repair of the VRF devices of its network instances",
		"err", err, "code", codeDoctorInstanceDevice, "fix", fix)
	report.RaiseWarningFix(reportSourceIface, codeDoctorInstanceDevice, subjectLostInstance,
		report.FitMessage("ze planned the return to the earlier config without a repair of the VRF devices of its network instances. "+
			"Once this is fixed, the next commit that changes network or interface makes a lost one again: "+err.Error()), fix)
}

// refusedDevice answers the refusal that place-interfaces gives cfg for a device that Ze did not
// make, or why nothing tells. It writes nothing. cfg MUST have a named instance.
func (cfg *ifaceConfig) refusedDevice(b Backend) error {
	named := cfg.Instances.Named()
	kernel, capable := b.(InstanceBackend)
	if !capable {
		return instancesUnsupported(named[0].Name)
	}
	state, err := readInstanceState(b, kernel)
	if err != nil {
		return instanceDevicesUnread(named[0].Name, err, "the interfaces or the routing rules cannot be read", fixListVRF)
	}
	p := &instancePlacer{state: state, wanted: named, fresh: map[string]bool{}, adopted: map[string]bool{}}
	return p.plan(true)
}

// instanceState is what the kernel holds when placeInterfaces starts.
type instanceState struct {
	infos []InterfaceInfo
	// links holds infos by name, and linkAt by index.
	links  map[string]*InterfaceInfo
	linkAt map[int]*InterfaceInfo
	// devices are the VRF devices, those of others included, and deviceAt holds them by
	// their index.
	devices  []InstanceDevice
	deviceAt map[int]InstanceDevice
	// families holds the v6 argument of each family the kernel has. No step touches another
	// one: with ipv6.disable=1 an instance has IPv4 only.
	families []bool
	// rules says by v6 which rules a family has. The local rule at its second place counts
	// only when Ze put it there, and the l3mdev rule only with the protocol of the kernel. One
	// of another program can go at any time, stays when the last instance goes, and is no sign
	// that an earlier run of Ze had an instance.
	rules map[bool]map[InstanceRule]bool
}

func readInstanceState(b Backend, kernel InstanceBackend) (*instanceState, error) {
	infos, err := b.ListInterfaces()
	if err != nil {
		return nil, err
	}
	devices, err := kernel.ListInstanceDevices()
	if err != nil {
		return nil, err
	}
	state := &instanceState{
		infos: infos, links: make(map[string]*InterfaceInfo, len(infos)), linkAt: make(map[int]*InterfaceInfo, len(infos)),
		devices: devices, deviceAt: make(map[int]InstanceDevice, len(devices)),
		rules: make(map[bool]map[InstanceRule]bool, len(instanceRuleFamilies)),
	}
	for i := range infos {
		state.links[infos[i].Name] = &infos[i]
		state.linkAt[infos[i].Index] = &infos[i]
	}
	for _, device := range devices {
		state.deviceAt[device.Index] = device
	}
	for _, v6 := range instanceRuleFamilies {
		rules, err := kernel.InstanceRules(v6)
		if errors.Is(err, ErrAddressFamilyAbsent) {
			continue
		}
		if err != nil {
			return nil, err
		}
		state.families = append(state.families, v6)
		state.rules[v6] = make(map[InstanceRule]bool)
		for i := range rules {
			if countsForZe(&rules[i]) {
				state.rules[v6][rules[i].Rule] = true
			}
		}
	}
	return state, nil
}

// countsForZe reports whether rule is one that AddInstanceRule would take for the rule of
// Ze.
func countsForZe(rule *InstalledRule) bool {
	switch rule.Rule {
	case LocalRuleWithInstance:
		return rule.Protocol == uint8(rtproto.Iface)
	case L3mdevRule:
		return rule.Protocol == ruleProtocolKernel
	case LocalRule:
		return true
	case InstanceRuleUnspecified:
		return false
	}
	return false
}

// isUp reports whether the kernel held the device up when the state was read.
func (s *instanceState) isUp(device string) bool {
	link, found := s.links[device]
	return found && link.AdminState == AdminStateUp
}

// instancePlacer is one run of placeInterfaces. plan decides and refuses, and writes
// nothing. run writes, and records each undo in journal.
type instancePlacer struct {
	backend Backend
	kernel  InstanceBackend
	state   *instanceState
	journal *sdk.Journal

	wanted  []networkinstance.Instance
	members []instanceMember
	// placed holds the devices that the previous config put in an instance.
	placed map[string]bool
	// kept holds the devices that the config configures. The apply deletes each other device
	// that Ze made.
	kept map[string]bool
	// previous is the config before, with its bindings. made is its answer of madeDevices.
	// spared answers which VRF devices and members stay with whoever made them.
	previous, spared *ifaceConfig
	previousDevices  map[string]string
	made             map[string]string
	// ports holds the devices that a bridge or a bond of the config has, with the name of it.
	ports map[string]string
	// places is where the config puts each member, and desired and previousDesired are the
	// addresses that the two configs give each device. sessions are the PPPoE clients of both.
	places                   map[string]instancePlace
	desired, previousDesired map[string][]string
	sessions                 map[string]bool
	// leases are the addresses of the DHCP client of the system, by device.
	leases map[string]map[string]heldLease

	// gone are the devices of Ze to delete. One with another table than its instance is
	// deleted and made again, because the kernel cannot change the table of a VRF device.
	gone []InstanceDevice
	// returned are the devices that Ze took over and that go back to whoever made them.
	returned []InstanceDevice
	// fresh holds the instances whose device is made in this run, and adopted those whose
	// device lacks only the mark.
	fresh, adopted map[string]bool
	// leaving is true when no instance is wanted and the kernel has to lose what one needs.
	leaving bool

	// moves is what planMoves answered, and released holds the devices that left an instance
	// in this run.
	moves    instanceMoves
	released map[string]bool
	// whole makes the interfaces of moves.remade again. releaseMembers reads it.
	whole *wholeDevices
}

func isInstanceOfZe(device *InstanceDevice) bool {
	return strings.HasPrefix(device.Alias, ownedDeviceAliasPrefix)
}

func (p *instancePlacer) plan(hadInstances bool) error {
	devices := make(map[string]*InstanceDevice, len(p.state.devices))
	for i := range p.state.devices {
		devices[p.state.devices[i].Name] = &p.state.devices[i]
	}
	for i := range p.wanted {
		instance := &p.wanted[i]
		device, found := devices[instance.Name]
		delete(devices, instance.Name)
		if !found {
			if link, taken := p.state.links[instance.Name]; taken {
				var held textbuf.Buffer
				return foreignInstanceDevice(instance, held.Str("a device of type ").Str(link.Type).String(), p.state.links)
			}
			p.fresh[instance.Name] = true
			continue
		}
		rightTable := device.Table == instance.TableID
		switch {
		case isInstanceOfZe(device):
			if !rightTable {
				p.gone = append(p.gone, *device)
				p.fresh[instance.Name] = true
			}
		case device.Alias == "" && rightTable:
			// A crash between the creation and the mark leaves this device. An operator
			// who made it by hand gives it to Ze by configuring the instance.
			p.adopted[instance.Name] = true
		default:
			var held textbuf.Buffer
			held.Str("a VRF device with table ").Uint32(device.Table)
			if device.Alias == "" {
				held.Str(" and no alias")
			} else {
				held.Str(" and the alias ").Quoted(device.Alias)
			}
			return foreignInstanceDevice(instance, held.String(), p.state.links)
		}
	}
	for _, name := range slices.Sorted(maps.Keys(devices)) {
		if isInstanceOfZe(devices[name]) {
			if p.spared.sparesInstance(name) {
				p.returned = append(p.returned, *devices[name])
				continue
			}
			p.gone = append(p.gone, *devices[name])
			continue
		}
		for i := range p.wanted {
			if p.wanted[i].TableID == devices[name].Table {
				return foreignInstanceTable(&p.wanted[i], name, p.state.links)
			}
		}
	}
	if len(p.wanted) > 0 {
		return nil
	}
	p.leaving = hadInstances || len(p.gone) > 0
	for _, v6 := range p.state.families {
		p.leaving = p.leaving || p.state.rules[v6][LocalRuleWithInstance]
	}
	return nil
}

// foreignInstanceDevice refuses an instance whose name a device of somebody else has.
func foreignInstanceDevice(instance *networkinstance.Instance, held string, links map[string]*InterfaceInfo) error {
	var problem, why textbuf.Buffer
	problem.Str("network instance ").Str(instance.Name).Str(": the kernel has ").Str(held).
		Str(" of that name, and Ze did not make it")
	why.Str("the instance needs a device of its name, and Ze takes over only a VRF device with table ").
		Uint32(instance.TableID).Str(" and no alias")
	return opererr.New(problem.String(), why.String(), deleteFix(instance.Name, links))
}

// foreignInstanceTable refuses an instance whose table a VRF device of somebody else has.
func foreignInstanceTable(instance *networkinstance.Instance, device string, links map[string]*InterfaceInfo) error {
	var problem, why textbuf.Buffer
	problem.Str("network instance ").Str(instance.Name).Str(": the VRF device ").Str(device).
		Str(" has its table ").Uint32(instance.TableID).Str(", and Ze did not make that device")
	why.Str("the interfaces of ").Str(device).Str(" and those of the instance would share their routes")
	return opererr.New(problem.String(), why.String(), deleteFix(device, links))
}

// step makes one write and records its undo.
func (p *instancePlacer) step(apply, undo func() error) error { return p.journal.Record(apply, undo) }

// beforeWrite records an undo ahead of a write that can fail after it did a part. The
// undo MUST do nothing where the write did nothing.
func (p *instancePlacer) beforeWrite(undo func() error) error {
	return p.journal.Record(func() error { return nil }, undo)
}

func (p *instancePlacer) undoAll() error {
	failed := p.journal.Rollback()
	errs := make([]error, 0, len(failed))
	for _, err := range failed {
		errs = append(errs, fmt.Errorf("undo of the network instances: %w", err))
	}
	return errors.Join(errs...)
}

// run makes the writes in the one order that keeps these facts at every moment:
//   - a rule of the local table is there, for each family;
//   - no VRF device is made while a socket of the default instance would hear it;
//   - no instance device is up before the default route that ends its lookups;
//   - an interface that goes from one instance to another is down in between, and so is a
//     parent that would set it up;
//   - an interface that the config no longer has is not up outside the instance it was in.
func (p *instancePlacer) run() ([]unplacedMember, error) {
	if len(p.wanted) > 0 {
		// The backend says it too when it makes or marks a device. It says nothing for a
		// device that an earlier run left complete.
		vrfnet.MarkInUse()
		if err := p.holdSockets(); err != nil {
			return nil, err
		}
		if err := p.addLocalRule(LocalRuleWithInstance, LocalRule); err != nil {
			return nil, err
		}
		if err := p.removeLocalRule(LocalRule, LocalRuleWithInstance); err != nil {
			return nil, err
		}
	}
	if p.leaving {
		if err := p.addLocalRule(LocalRule, LocalRuleWithInstance); err != nil {
			return nil, err
		}
	}
	if err := p.releaseMembers(); err != nil {
		return nil, err
	}
	if err := p.deleteDevices(); err != nil {
		return nil, err
	}
	if err := p.returnDevices(); err != nil {
		return nil, err
	}
	if len(p.wanted) > 0 {
		if err := p.makeDevices(); err != nil {
			return nil, err
		}
	}
	unplaced, err := p.joinMembers()
	if err != nil {
		return nil, err
	}
	if err := p.raiseMembers(); err != nil {
		return nil, err
	}
	if p.leaving {
		if err := p.closeInstances(); err != nil {
			return nil, err
		}
	}
	return unplaced, nil
}

func (p *instancePlacer) holdSockets() error {
	if !instanceSocketsHeld.Load() {
		if err := p.beforeWrite(releaseInstanceSockets); err != nil {
			return err
		}
	}
	return holdInstanceSockets()
}

// addLocalRule adds one of the two rules of the local table where a family lacks it. other
// is the one that stays when the add is undone.
func (p *instancePlacer) addLocalRule(rule, other InstanceRule) error {
	for _, v6 := range p.state.families {
		if p.state.rules[v6][rule] {
			continue
		}
		if err := p.step(
			func() error { return p.kernel.AddInstanceRule(rule, v6) },
			func() error { return p.dropLocalRule(rule, other, v6) },
		); err != nil {
			return err
		}
	}
	return nil
}

// removeLocalRule deletes one of the two rules of the local table where a family has it.
func (p *instancePlacer) removeLocalRule(rule, other InstanceRule) error {
	for _, v6 := range p.state.families {
		if !p.state.rules[v6][rule] {
			continue
		}
		// A delete that fails can have deleted one of two equal rules already.
		if err := p.beforeWrite(func() error { return p.kernel.AddInstanceRule(rule, v6) }); err != nil {
			return err
		}
		if err := p.dropLocalRule(rule, other, v6); err != nil {
			return err
		}
	}
	return nil
}

// dropLocalRule deletes rule once other is there. The journal goes on after an undo that
// failed, so the undo of an add cannot rely on the one before it: without this add the
// router would lose both rules, and no packet would reach its own addresses.
func (p *instancePlacer) dropLocalRule(rule, other InstanceRule, v6 bool) error {
	if err := p.kernel.AddInstanceRule(other, v6); err != nil {
		return err
	}
	return p.kernel.DeleteInstanceRule(rule, v6)
}

// unlessAbsent answers err, or nil when the write failed because device is gone. A device
// can go at any moment, such as that of a PPPoE session, and is then in no instance.
func (p *instancePlacer) unlessAbsent(device string, err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, ErrInterfaceNotFound) {
		return nil
	}
	if _, readErr := p.backend.GetLink(device); errors.Is(readErr, ErrInterfaceNotFound) {
		return nil
	}
	return err
}

// deleteDevices takes away the devices in gone. The default routes that end their lookups
// go first, because the kernel keeps them: they name no device. A crash in between leaves a
// device with the mark, which is what tells the next start to go on. No interface is in the
// device any more, and it is down before it loses them.
func (p *instancePlacer) deleteDevices() error {
	for _, device := range p.gone {
		if p.state.isUp(device.Name) {
			if err := p.step(
				func() error { return p.unlessAbsent(device.Name, p.backend.SetAdminDown(device.Name)) },
				func() error { return p.reopenDevice(device) },
			); err != nil {
				return err
			}
		}
		for _, v6 := range p.state.families {
			if err := p.step(
				func() error { return p.kernel.DeleteUnreachableDefault(device.Table, v6) },
				func() error { return p.kernel.ReplaceUnreachableDefault(device.Table, v6) },
			); err != nil {
				return err
			}
		}
		removed := false
		if err := p.step(
			func() error {
				var applyErr error
				removed, applyErr = deleteDevice(p.backend, device.Name)
				return applyErr
			},
			func() error {
				if !removed {
					return nil
				}
				// placeInterfaces records a run that succeeds. One that fails comes here only,
				// and its record would still say that the device outlived the restart.
				instanceStartupDevices.recordMadeAgain(device.Name)
				return p.kernel.CreateInstanceDevice(device.Name, device.Table, device.Alias)
			},
		); err != nil {
			return err
		}
	}
	return nil
}

// returnDevices takes from each device of returned what Ze gave it: its default routes, and then
// its mark. A crash in between leaves the mark, and the next start then takes the device for one
// of Ze's.
func (p *instancePlacer) returnDevices() error {
	for _, device := range p.returned {
		for _, v6 := range p.state.families {
			if err := p.step(
				func() error { return p.kernel.DeleteUnreachableDefault(device.Table, v6) },
				func() error {
					held, err := p.kernel.HasUnreachableDefault(device.Table, v6)
					if err != nil {
						return err
					}
					if held {
						return nil // The delete left the one of somebody else.
					}
					return p.kernel.ReplaceUnreachableDefault(device.Table, v6)
				},
			); err != nil {
				return err
			}
		}
		if err := p.step(
			func() error { return p.unlessAbsent(device.Name, p.kernel.MarkInstanceDevice(device.Name, "")) },
			func() error {
				return p.unlessAbsent(device.Name, p.kernel.MarkInstanceDevice(device.Name, device.Alias))
			},
		); err != nil {
			return err
		}
	}
	return nil
}

// reopenDevice is the undo that sets a device up. The journal goes on after an undo that
// failed, so it writes the default routes itself, and looks whether the device with this
// name is the old one: the one of this run can still be there, with another table.
func (p *instancePlacer) reopenDevice(device InstanceDevice) error {
	_, found, err := p.findDevice(device)
	if err != nil {
		return err
	}
	if !found {
		var problem, fix textbuf.Buffer
		problem.Str("network instance ").Str(device.Name).Str(": its device with table ").Uint32(device.Table).Str(" is not back")
		fix.Str("ip -details link show dev ").Str(device.Name)
		return opererr.New(problem.String(), "its interfaces stay down, because they would run with the routes of another instance", fix.String())
	}
	for _, v6 := range p.state.families {
		if err := p.kernel.ReplaceUnreachableDefault(device.Table, v6); err != nil {
			return err
		}
	}
	return p.backend.SetAdminUp(device.Name)
}

// makeDevices makes, marks and sets up the devices of the wanted instances.
func (p *instancePlacer) makeDevices() error {
	// The kernel adds the l3mdev rules with the first VRF device of a network namespace.
	// So their undo comes after that of the devices, and is recorded before them.
	for _, v6 := range p.state.families {
		if p.state.rules[v6][L3mdevRule] {
			continue
		}
		if err := p.beforeWrite(func() error { return p.kernel.DeleteInstanceRule(L3mdevRule, v6) }); err != nil {
			return err
		}
	}
	for i := range p.wanted {
		name, table := p.wanted[i].Name, p.wanted[i].TableID
		var err error
		switch {
		case p.fresh[name]:
			err = p.step(
				func() error { return p.kernel.CreateInstanceDevice(name, table, instanceAlias) },
				func() error {
					if err := p.requireEmpty(name); err != nil {
						return err
					}
					return deleteIfThere(p.backend, name)
				},
			)
		case p.adopted[name]:
			// Without this undo the next start would take the device for one of Ze's, and
			// delete it when no instance has its name.
			err = p.step(
				func() error { return p.kernel.MarkInstanceDevice(name, instanceAlias) },
				func() error { return p.unlessAbsent(name, p.kernel.MarkInstanceDevice(name, "")) },
			)
		}
		if err != nil {
			return err
		}
	}
	// The kernel adds them once for each namespace, so not for the instance that comes
	// after the last one went.
	for _, v6 := range p.state.families {
		if p.state.rules[v6][L3mdevRule] {
			continue
		}
		if err := p.kernel.AddInstanceRule(L3mdevRule, v6); err != nil {
			return err
		}
	}
	for i := range p.wanted {
		if err := p.openDevice(&p.wanted[i]); err != nil {
			return err
		}
	}
	return nil
}

// openDevice writes the default routes that end each lookup in the table of an instance,
// and then sets its device up. A route that is there already stays, whoever wrote it, and an
// undo does not touch it.
func (p *instancePlacer) openDevice(instance *networkinstance.Instance) error {
	for _, v6 := range p.state.families {
		held, err := p.kernel.HasUnreachableDefault(instance.TableID, v6)
		if err != nil {
			return err
		}
		if held {
			continue
		}
		// The table of a device that was Ze's before lost the route to somebody else. The
		// device stays up after an undo, so the route stays too.
		if p.fresh[instance.Name] || p.adopted[instance.Name] {
			if err := p.beforeWrite(func() error {
				if err := p.requireEmpty(instance.Name); err != nil {
					return err
				}
				return p.kernel.DeleteUnreachableDefault(instance.TableID, v6)
			}); err != nil {
				return err
			}
		}
		if err := p.kernel.ReplaceUnreachableDefault(instance.TableID, v6); err != nil {
			return err
		}
	}
	if !p.fresh[instance.Name] && p.state.isUp(instance.Name) {
		return nil
	}
	return p.step(
		func() error { return p.backend.SetAdminUp(instance.Name) },
		func() error {
			if err := p.requireEmpty(instance.Name); err != nil {
				return err
			}
			return p.unlessAbsent(instance.Name, p.backend.SetAdminDown(instance.Name))
		},
	)
}

// joinMembers puts each member in its instance, and answers those that it cannot.
func (p *instancePlacer) joinMembers() ([]unplacedMember, error) {
	var unplaced []unplacedMember
	leaveOut := func(member *instanceMember, reason unplacedReason) {
		if member.Disabled {
			return
		}
		unplaced = append(unplaced, unplacedMember{instanceMember: *member, Reason: reason})
	}
	absent := func(member *instanceMember) {
		if member.Created {
			leaveOut(member, unplacedUncreated)
			return
		}
		leaveOut(member, unplacedOwed)
	}
	for i := range p.members {
		member := &p.members[i]
		link, present := p.state.links[member.Device]
		if !present {
			absent(member)
			continue
		}
		if link.MasterIndex != 0 && !p.released[member.Device] {
			if _, inVRF := p.state.deviceAt[link.MasterIndex]; !inVRF {
				leaveOut(member, unplacedPort)
			}
			continue // planMoves left it in a VRF device because that is its own.
		}
		err := p.step(
			func() error { return p.kernel.JoinInstance(member.Device, member.Instance) },
			func() error {
				if err := p.lowerBefore(member.Device); err != nil {
					return err
				}
				return p.unlessAbsent(member.Device, p.kernel.LeaveInstance(member.Device))
			},
		)
		if errors.Is(err, ErrInterfaceNotFound) {
			absent(member)
			continue
		}
		if err != nil {
			return nil, err
		}
	}
	return unplaced, nil
}

// closeInstances takes away what only a named instance needs, once the last one is gone.
//
// The l3mdev rule goes before the local rule at its second place. A crash between the two
// then leaves the local rule there, which is what tells the next start to go on.
func (p *instancePlacer) closeInstances() error {
	if len(p.state.devices) == len(p.gone) { // No other VRF device needs the l3mdev rule.
		for _, v6 := range p.state.families {
			if !p.state.rules[v6][L3mdevRule] {
				continue
			}
			if err := p.beforeWrite(func() error { return p.kernel.AddInstanceRule(L3mdevRule, v6) }); err != nil {
				return err
			}
			if err := p.kernel.DeleteInstanceRule(L3mdevRule, v6); err != nil {
				return err
			}
		}
	}
	if err := p.removeLocalRule(LocalRuleWithInstance, LocalRule); err != nil {
		return err
	}
	if !instanceSocketsHeld.Load() {
		return nil // An earlier process asked for the values, so nothing here can withdraw them.
	}
	return p.step(releaseInstanceSockets, holdInstanceSockets)
}
