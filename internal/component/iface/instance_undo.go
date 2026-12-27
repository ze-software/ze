// Design: docs/architecture/iface/management.md -- a commit that fails after its interfaces were applied
// Related: instance_operation.go -- undoPlacement, and the operations of a transaction
// Related: instance_remake.go -- the undo of the moves, which calls remakeInterface
// Related: instance_ports.go -- raiseMemberVLANs, and the ports of a config
// Related: config_apply.go -- the apply that brings the previous config back
// Related: adopted.go -- what was there before the commit, which the undo leaves
// Related: backend_switch.go -- switchBack, the undo of a commit that changed the backend

package iface

import (
	"errors"
	"slices"
	"strings"
	"sync/atomic"

	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// otherOperations are the operations of a transaction beside configure-interfaces. The zero
// value is that of a section apply, which has none.
type otherOperations struct {
	journals map[string]*sdk.Journal
	txID     string
}

// drop forgets the undo of each operation, so that a rollback finds nothing to do.
func (o otherOperations) drop() {
	for key, journal := range o.journals {
		if !strings.HasPrefix(key, operationJournalKey(o.txID, "")) {
			continue
		}
		journal.Discard()
		delete(o.journals, key)
	}
}

// configUndo brings the kernel back from refused, a config that was applied in a transaction
// that failed later, to the config before it.
type configUndo struct {
	refused, previous *ifaceConfig
	backend           Backend
	// cards are the network cards that refused puts in an instance, that previous does not
	// know, and that were up before.
	cards []string
	// retired are the VLANs that refused takes, that previous does not know, and that an
	// earlier config left down for good (isRetired).
	retired []string
	// owed says that begin made the config before refused the running one, and owed it.
	owed bool
}

// begin runs before anything else of the undo, a VPP restart that waits included, on a backend
// whose data plane can leave a request unanswered. From here the config before refused is the
// running one, so a new VPP process gets that one whole and never refused. It is owed until its
// apply succeeds, measured against refused, so a later apply removes what refused added.
func (u *configUndo) begin(running *atomic.Pointer[ifaceConfig]) {
	if u.refused.changesBackend(u.previous) {
		return // switchBack goes back to the backend before.
	}
	if _, viewed := GetBackend().(CommitViewBackend); !viewed {
		return
	}
	if u.previous == nil {
		u.previous = &ifaceConfig{Backend: u.refused.Backend}
	}
	u.owed = true
	oweUndo(u.previous, u.refused)
	running.Store(u.previous)
}

// newConfigUndo reads what the undo has to give back. It MUST run before refused is applied.
func newConfigUndo(refused, previous *ifaceConfig, b Backend) (*configUndo, error) {
	undo := &configUndo{refused: refused, previous: previous, backend: b}
	if !refused.hasInstances() && !previous.hasInstances() {
		return undo, nil
	}
	infos, err := b.ListInterfaces()
	if err != nil {
		return nil, err
	}
	links := newLinkTable(infos)
	kept := previous.configuredDevices(previous.bindDevices(infos))
	devices := refused.bindDevices(infos)
	for device := range refused.configuredDevices(devices) {
		link, present := links.byName[device]
		if present && !kept[device] && isRetired(link) {
			undo.retired = append(undo.retired, device)
		}
	}
	members := refused.instanceMembers(devices)
	for i := range members {
		device := members[i].Device
		link, present := links.byName[device]
		if !present {
			continue
		}
		if members[i].Created {
			continue
		}
		if !kept[device] && link.AdminState == AdminStateUp {
			undo.cards = append(undo.cards, device)
		}
	}
	return undo, nil
}

// run applies running, which is previous or an empty config, and forgets the undo of each
// other operation: running is whole then, and an undo would take a part of it away again.
// When it fails, the other operations still have their undo.
//
// The undo of the placement takes every member out as it is, so it MUST NOT run after a clear
// that failed. The apply of running moves the members then, each one down and without the
// addresses of refused.
//
// What a device had beside running comes back in commitHold.end, once every undo has run.
//
// A commit that changed the backend is undone on the one before (switchBack).
//
// After begin, an apply that fails leaves running owed. That apply covers what the other
// operations did, so their undo is forgotten then too.
func (u *configUndo) run(others otherOperations, running *ifaceConfig) error {
	if u.refused.changesBackend(u.previous) {
		return u.switchBack(others)
	}
	undoErr := u.clear()
	if undoErr == nil {
		undoErr = undoPlacement(others.journals, others.txID)
	}
	u.refused.undone = true
	u.refused.adopts.returnEarly(u.backend) // commitHold.end tries again, and answers what fails.
	from := u.refused
	if u.owed && !undoIsOwed() {
		from = running // Ze connected to VPP again since begin, and applied it then.
	}
	if errs := applyAndPublish(running, from, u.backend); len(errs) > 0 {
		err := errors.Join(undoErr, joinApplyErrors("interface rollback", errs))
		if u.owed {
			others.drop()
			reportUndoOwed(err, undoOwedFix)
		}
		return err
	}
	others.drop()
	if undoErr != nil {
		reportUndoStepFailed(undoErr)
		// The apply leaves a VLAN that is there as it is, and the step can have left it down.
		return raiseMemberVLANs(running, u.backend)
	}
	return nil
}

// clear prepares the members of both configs for the undo of the placement. A device that goes
// back to another place loses the addresses of refused, one that refused has in the default
// instance included: the undo puts that one in its instance as it is. A member of refused that
// previous does not configure is set down, and a new VLAN is deleted, because the kernel sets
// up a VLAN each time its parent goes up. A VLAN that was retired before is again.
//
// A member that previous has in another instance is not set down here: the undo of the moves
// does it, with the devices under and over it. One that previous has as a port of a bridge or
// a bond is: the moves of the commit began without it. A VLAN takes its parent with it, when
// that one moves too and would set it up again.
func (u *configUndo) clear() error {
	if !u.refused.hasInstances() && !u.previous.hasInstances() {
		return nil
	}
	infos, err := u.backend.ListInterfaces()
	if err != nil {
		return err
	}
	links := newLinkTable(infos)
	devices, previousDevices := u.refused.bindDevices(infos), u.previous.bindDevices(infos)
	before := make(map[string]instancePlace)
	for _, member := range u.previous.instanceMembers(previousDevices) {
		before[member.Device] = instancePlace{Instance: member.Instance, Table: member.Table}
	}
	kept, made := u.previous.configuredDevices(previousDevices), u.refused.madeDevices(devices)
	desired, _, _ := u.refused.desiredState(devices)
	current := currentAddrLists(infos)
	ports, parents := u.previous.portDevices(previousDevices), u.refused.vlanParents(devices)
	after := u.refused.instanceLayout(devices)

	var errs []error
	removeAddresses := func(device string) {
		for _, cidr := range current[device] {
			if slices.Contains(desired[device], cidr) {
				errs = append(errs, removeAddressIfThere(u.backend, device, cidr))
			}
		}
	}
	for _, member := range u.previous.instanceMembers(previousDevices) {
		if after.inDefault(member.Device) {
			removeAddresses(member.Device)
		}
	}
	for _, vlan := range u.retired {
		errs = append(errs, setAdmin(u.backend, vlan, AdminStateDown, u.backend.SetAdminDown), setVLANLoose(u.backend, vlan, true))
	}
	for _, member := range u.refused.instanceMembers(devices) {
		link, present := links.byName[member.Device]
		if !present {
			continue
		}
		if before[member.Device] == (instancePlace{Instance: member.Instance, Table: member.Table}) {
			continue
		}
		if !links.isIn(link, member.Instance) {
			continue
		}
		if !kept[member.Device] && link.Type == linkTypeVLAN && made[member.Device] != "" && !u.refused.held.has(member.Device) {
			errs = append(errs, deleteIfThere(u.backend, member.Device))
			continue
		}
		removeAddresses(member.Device)
		isPort := ports[member.Device] != ""
		if !kept[member.Device] || isPort {
			errs = append(errs, setAdmin(u.backend, member.Device, AdminStateDown, u.backend.SetAdminDown))
		}
		if parent := parents[member.Device]; isPort && parent != "" && after.places[parent] != before[parent] {
			errs = append(errs, setAdmin(u.backend, parent, AdminStateDown, u.backend.SetAdminDown))
		}
	}
	return errors.Join(errs...)
}

// raise sets the network cards up again that the operator had up. It runs once the previous
// config is applied, so none of them is in an instance.
func (u *configUndo) raise() error {
	errs := make([]error, 0, len(u.cards))
	for _, card := range u.cards {
		errs = append(errs, setAdmin(u.backend, card, AdminStateUp, u.backend.SetAdminUp))
	}
	return errors.Join(errs...)
}

// removedInterface is what remove-interface deletes: the kind of the device, and the VRF
// device it is in, or "" for none.
type removedInterface struct{ kind, instance string }

// readRemoved reads the interface name. found is false when the kernel does not have it.
// It lists the interfaces only for one that has a master.
func readRemoved(b Backend, name string) (removed removedInterface, found bool, err error) {
	link, err := b.GetLink(name)
	if errors.Is(err, ErrInterfaceNotFound) {
		return removedInterface{}, false, nil
	}
	if err != nil {
		return removedInterface{}, false, err
	}
	removed.kind = link.Type
	if link.MasterIndex == 0 {
		return removed, true, nil
	}
	infos, err := b.ListInterfaces()
	if err != nil {
		return removedInterface{}, false, err
	}
	links := newLinkTable(infos)
	removed.instance, _ = links.vrfOf(link)
	return removed, true, nil
}

// remakeInterface makes the interface name of previous again after an apply deleted it. A
// member of an instance whose device is not there is left out: the undo of the moves makes
// it once the instance is back (instancePlacer.remakeDeleted). Until then it could only run
// in the default instance.
func remakeInterface(previous *ifaceConfig, devices map[string]string, name string, b Backend) error {
	creator, err := previous.instanceCreator(devices, b)
	if err != nil {
		return err
	}
	ready, err := previous.instancesReady(devices, name, b)
	if err != nil {
		return err
	}
	// refuse-by-default: guards recreateManagedInterface -- the undo of the moves makes this one later
	if !ready {
		return nil
	}
	return recreateManagedInterface(previous, devices, name, b, creator)
}

// instancesReady reports whether the kernel has the device of each instance that the
// interface name of cfg, or its other end, is in.
func (cfg *ifaceConfig) instancesReady(devices map[string]string, name string, b Backend) (bool, error) {
	made := cfg.madeDevices(devices)
	for _, member := range cfg.instanceMembers(devices) {
		if made[member.Device] != name {
			continue
		}
		if tb, ok := b.(TableInstanceBackend); ok {
			tables, err := tb.ListInstanceTables()
			if err != nil {
				return false, err
			}
			has4 := slices.ContainsFunc(tables, func(t InstanceTable) bool { return !t.IsIP6 && t.TableID == member.Table })
			if !has4 {
				return false, nil
			}
			has6 := slices.ContainsFunc(tables, func(t InstanceTable) bool { return t.IsIP6 && t.TableID == member.Table })
			if !has6 {
				return false, nil
			}
			continue
		}
		kernel, capable := b.(InstanceBackend)
		if !capable {
			return false, instancesUnsupported(member.Instance)
		}
		found, err := kernel.ListInstanceDevices()
		if err != nil {
			return false, err
		}
		if !slices.ContainsFunc(found, func(d InstanceDevice) bool {
			return d.Name == member.Instance && d.Table == member.Table
		}) {
			return false, nil
		}
	}
	return true, nil
}
