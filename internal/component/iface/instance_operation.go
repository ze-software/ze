// Design: docs/architecture/config/apply-ordering.md -- the operations that change a network instance
// Related: operation.go -- the decomposer that emits them
// Related: instance_place.go -- placeInterfaces, which place-interfaces runs
// Related: instance_config.go -- which kernel device an instance takes
// Related: instance_undo.go -- the undo of configure-interfaces, which calls undoPlacement
// Related: instance_ports.go -- the ports of a bridge that a commit removes

package iface

import (
	"errors"
	"maps"
	"net/netip"
	"slices"
	"time"

	tx "github.com/ze-software/ze/internal/component/config/transaction"
	sysctlevents "github.com/ze-software/ze/internal/component/sysctl/events"
	ifaceevents "github.com/ze-software/ze/internal/core/iface/events"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// The operations of a commit that changes the network instances. A plan holds
// place-interfaces only when the instances or their members change, or when the kernel lost the
// VRF device of an instance (lostInstance). An address of a named
// instance has labels of its own, because no program of the default instance binds it.
const (
	operationPlaceInterfaces       sdk.ConfigOperationType = "place-interfaces"
	operationAddInstanceAddress    sdk.ConfigOperationType = "add-instance-address"
	operationRemoveInstanceAddress sdk.ConfigOperationType = "remove-instance-address"
)

// operationReturnAddress gives a device an address back that it had before a commit. The kernel
// deletes the routes of a device with its last IPv4 address, so this comes before the plan of an
// earlier config removes an address of that commit. It is no add-address: the plan removes every
// address before it adds one.
const operationReturnAddress sdk.ConfigOperationType = "return-address"

var errPlaceWithoutConfig = errors.New("interface operation place-interfaces: the verify left no config to place")

// registerInstanceRules registers the order of the operations above. Each rule relates
// operations over different resources, so no Produces and Consumes can say it:
//   - every address goes before a device moves, and comes after it;
//   - an interface that the commit deletes goes first, so its undo makes it again once its
//     instance is back;
//   - an interface that the commit makes comes after its instance, so it is a member before
//     it is up;
//   - the sysctl settings come first, because place-interfaces reads the socket values back.
func registerInstanceRules() {
	order := func(before, after sdk.ConfigOperationType) {
		id := textbuf.Join([]string{componentNameInterface, string(before), "before", string(after)}, "-")
		if err := tx.RegisterConstraintRule(tx.ConstraintRule{
			ID:       id,
			Before:   tx.OperationSelector{Type: before},
			After:    tx.OperationSelector{Type: after},
			Relation: tx.ResourceRelationAny,
		}); err != nil {
			reportRuleRefused("constraint", id, err)
		}
	}
	order(sysctlevents.OperationApplySettings, operationPlaceInterfaces)
	order(operationRemoveAddress, operationPlaceInterfaces)
	order(operationRemoveInstanceAddress, operationPlaceInterfaces)
	order(operationRemoveInterface, operationPlaceInterfaces)
	order(operationPlaceInterfaces, operationAddInterface)
	order(operationPlaceInterfaces, operationAddAddress)
	order(operationPlaceInterfaces, operationAddInstanceAddress)
	order(operationPlaceInterfaces, operationConfigureIfaces)
	order(operationReturnAddress, operationRemoveAddress)
	order(operationReturnAddress, operationRemoveInstanceAddress)
	order(operationReturnAddress, operationConfigureIfaces)
	// A plan can hold these with no place-interfaces between them.
	order(operationRemoveAddress, operationAddInstanceAddress)
	order(operationRemoveInstanceAddress, operationAddAddress)
	order(operationRemoveInstanceAddress, operationAddInstanceAddress)
	order(operationRemoveInstanceAddress, operationConfigureIfaces)
	order(operationAddInstanceAddress, operationConfigureIfaces)

	const settles = "iface-add-instance-address-settles"
	if err := tx.RegisterSettlementRule(tx.SettlementRule{
		ID:           settles,
		Operation:    tx.OperationSelector{Type: operationAddInstanceAddress, ResourceKind: tx.ResourceAddress},
		Readiness:    tx.ConfigOperationReadiness{Namespace: ifaceevents.Namespace, EventType: ifaceevents.EventInstanceAddrAdded},
		ResourceFrom: tx.SettlementResourceAddress,
		Timeout:      5 * time.Second,
	}); err != nil {
		reportRuleRefused("settlement", settles, err)
	}
}

// readInstanceSide reads the instances of one side of the `network` root. A request that
// holds no such side has none.
func readInstanceSide(data string) (*networkinstance.Registry, error) {
	if data == "" {
		return networkinstance.NewRegistry(nil)
	}
	return networkinstance.ParseConfig(data)
}

// instancePlace is the network instance of one device. The zero value is the default one.
type instancePlace struct {
	Instance string
	Table    uint32
}

// instanceLayout is what place-interfaces brings the kernel to: the named instances with
// their tables, and the place of each device that is in one.
type instanceLayout struct {
	tables map[string]uint32
	places map[string]instancePlace
}

// instanceLayout answers the layout of cfg. devices is the answer of bindDevices for cfg.
func (cfg *ifaceConfig) instanceLayout(devices map[string]string) instanceLayout {
	layout := instanceLayout{tables: map[string]uint32{}, places: map[string]instancePlace{}}
	for _, instance := range cfg.Instances.Named() {
		layout.tables[instance.Name] = instance.TableID
	}
	for _, member := range cfg.instanceMembers(devices) {
		if member.Device != "" {
			layout.places[member.Device] = instancePlace{Instance: member.Instance, Table: member.Table}
		}
	}
	return layout
}

func (l *instanceLayout) equal(other *instanceLayout) bool {
	return maps.Equal(l.tables, other.tables) && maps.Equal(l.places, other.places)
}

// inDefault reports whether device is in the default instance.
func (l *instanceLayout) inDefault(device string) bool {
	return l.places[device] == instancePlace{}
}

// heldPorts answers the devices of the layout that a bridge or a bond of active holds.
// devices is the answer of bindDevices for active. place-interfaces leaves such a device
// where it is. The configure operation takes it out and puts it in its instance, so that
// operation adds its addresses too: before, they would be addresses of the default instance.
func (l *instanceLayout) heldPorts(active *ifaceConfig, devices map[string]string) map[string]bool {
	held := map[string]bool{}
	if len(l.places) == 0 {
		return held
	}
	for device := range active.portDevices(devices) {
		if !l.inDefault(device) {
			held[device] = true
		}
	}
	return held
}

func ifacePlaceOperation() tx.ConfigOperation {
	return tx.ConfigOperation{
		ID:    textbuf.Join([]string{componentNameInterface, string(operationPlaceInterfaces)}, "-"),
		Root:  configRootInterface,
		Owner: componentNameInterface,
		Type:  operationPlaceInterfaces,
		Verb:  tx.VerbModify,
	}
}

// addAddressOperation adds cidr to a device of the layout. In a named instance
// it produces the address tagged with that instance so disturbed-address
// ordering and consumers in that VRF wait for it without affecting the default
// instance or any other VRF.
func (l *instanceLayout) addAddressOperation(device, cidr string) tx.ConfigOperation {
	op := ifaceAddressOperation(operationAddAddress, device, cidr)
	if l.inDefault(device) {
		return op
	}
	instance := l.places[device].Instance
	op.Type = operationAddInstanceAddress
	op.Target.NetworkInstance = instance
	op.Produces = []tx.ResourceRef{{Kind: tx.ResourceAddress, Address: cidr, NetworkInstance: instance}}
	return op
}

// removeAddressOperation takes cidr from a device of the layout. In a named
// instance it produces the address tagged with that instance so binders in that
// VRF stop before it leaves and start after it returns, while leaving default
// and other VRFs untouched. When arriving holds the IP (the commit also brings
// that address to the default instance), it also declares the default-instance
// address so a default-instance binder (such as an auto-source peer) rebinds.
func (l *instanceLayout) removeAddressOperation(device, cidr string, arriving map[string]bool) tx.ConfigOperation {
	op := ifaceAddressOperation(operationRemoveAddress, device, cidr)
	if l.inDefault(device) {
		return op
	}
	instance := l.places[device].Instance
	op.Type = operationRemoveInstanceAddress
	op.Target.NetworkInstance = instance
	produces := []tx.ResourceRef{{Kind: tx.ResourceAddress, Address: cidr, NetworkInstance: instance}}
	if arriving[addressIP(cidr)] {
		produces = append(produces, tx.ResourceRef{Kind: tx.ResourceAddress, Address: cidr})
	}
	op.Produces = produces
	return op
}

// returnAddressOperations answers one operation for each address that the commits of released took
// from a device that is where it was. wanted are the addresses that the plan adds itself.
func returnAddressOperations(released *adoption, now heldInterfaces, wanted map[string][]string) []tx.ConfigOperation {
	if released == nil {
		return nil
	}
	var ops []tx.ConfigOperation
	for _, device := range released.touched() {
		for _, cidr := range released.missing(now, device) {
			if slices.Contains(wanted[device], cidr) {
				continue
			}
			op := ifaceAddressOperation(operationReturnAddress, device, cidr)
			op.ID = textbuf.Join([]string{componentNameInterface, "return", operationIDAddress, sanitizeOperationID(device), sanitizeOperationID(cidr)}, "-")
			if instance := now.instanceOf(device); instance != "" {
				op.Target.NetworkInstance = instance
				op.Produces = []tx.ResourceRef{{Kind: tx.ResourceAddress, Address: cidr, NetworkInstance: instance}}
			}
			ops = append(ops, op)
		}
	}
	return ops
}

// addressIP answers the IP address of cidr in its one spelling.
func addressIP(cidr string) string {
	prefix, err := netip.ParsePrefix(cidr)
	if err != nil {
		return cidr
	}
	return prefix.Addr().Unmap().String()
}

// applyPlaceInterfaces applies place-interfaces, for the reason origin gives. cfg is the config
// that the verify accepted and previous the running one. A member it leaves out is no failure
// here: the configure operation makes the last devices, and judges it then.
//
// A config that comes back leaves the VRF devices that the commits took over, and what was in
// them (sparesInstance).
func applyPlaceInterfaces(origin tx.ReloadOrigin, cfg, previous *ifaceConfig, b Backend) (*sdk.Journal, error) {
	if cfg == nil {
		return nil, errPlaceWithoutConfig
	}
	if released := adoptions.Load().released(origin, previous, cfg); released != nil {
		held, undone := previous.held, previous.undone
		previous.setSpared(released.held, true)
		defer previous.setSpared(held, undone)
	}
	journal := sdk.NewJournal()
	err := freeNames(cfg, previous, b, journal)
	if err == nil {
		_, err = placeInterfaces(cfg, previous, b, journal)
	}
	if err != nil {
		return nil, errors.Join(err, errors.Join(journal.Rollback()...))
	}
	return journal, nil
}

// undoPlacement undoes the place-interfaces of a transaction, once: the rollback of that
// operation then finds nothing to do. The undo of the configure operation calls it before
// it applies the previous config, which would otherwise bring the kernel to the previous
// instances first, and leave this undo to break them.
func undoPlacement(journals map[string]*sdk.Journal, txID string) error {
	placement := ifacePlaceOperation()
	key := operationJournalKey(txID, placement.ID)
	journal := journals[key]
	// refuse-by-default: guards journal.Rollback -- a commit that changes no instance has no such operation
	if journal == nil {
		return nil
	}
	delete(journals, key)
	return errors.Join(journal.Rollback()...)
}

// operationCreator answers what makes the interface of op, so that a member of an instance
// joins it before it is up. The undo of a removal makes the interface of the running config.
func operationCreator(op *sdk.ConfigOperation, cfg, running *ifaceConfig, b Backend) (DeviceCreator, error) {
	if op.Type == operationRemoveInterface {
		return running.instanceCreator(nil, b)
	}
	return cfg.instanceCreator(nil, b)
}

// applyResourceOperation applies an operation over one resource, in the commit that brings
// running to cfg.
func applyResourceOperation(op *sdk.ConfigOperation, cfg, running *ifaceConfig, b Backend) (*sdk.Journal, error) {
	creator, err := operationCreator(op, cfg, running, b)
	if err != nil {
		return nil, err
	}
	if op.Type == operationRemoveInterface {
		return removeWhole(op, cfg, running, b, creator)
	}
	return applyIfaceOperation(op, b, creator)
}

// beforeRemovals answers what makes the interfaces of running again. The first removal of the
// commit that applies cfg reads the interfaces, and the others use that answer: the removals
// follow each other, and one listing for each would be a long wait on a router with many. Each
// removal works on b of its own, which is the view of its step on a backend that has one.
func (cfg *ifaceConfig) beforeRemovals(running *ifaceConfig, b Backend) (*wholeDevices, error) {
	if cfg.removals != nil {
		whole := *cfg.removals
		whole.b = b
		return &whole, nil
	}
	infos, err := b.ListInterfaces()
	if err != nil {
		return nil, err
	}
	cfg.removals = wholeDevicesOf(running, running.bindDevices(infos), infos, b)
	return cfg.removals, nil
}

// forgetRemovals drops the answer of beforeRemovals, once the reload is complete.
func (cfg *ifaceConfig) forgetRemovals() {
	if cfg == nil {
		return
	}
	cfg.removals = nil
}

// removeWhole deletes an interface of running. The undo gives the new device what the old one
// had: the configure operation, whose undo applies running whole, can still be ahead. It does so
// for a device that is there after an undo that answered an error, too. For a delete that got no
// answer it answers the undo and the error (applyIfaceOperation).
func removeWhole(op *sdk.ConfigOperation, cfg, running *ifaceConfig, b Backend, creator DeviceCreator) (*sdk.Journal, error) {
	whole, err := cfg.beforeRemovals(running, b)
	if err != nil {
		return nil, err
	}
	var removed *sdk.Journal
	if op.Params.Property == TypeBridge && (cfg.hasInstances() || running.hasInstances()) {
		removed, err = removeBridge(op, cfg, running, b, creator)
	} else {
		removed, err = applyIfaceOperation(op, b, creator)
	}
	if removed == nil {
		return nil, err
	}
	unanswered := err
	name := ifaceOperationName(op)
	journal := sdk.NewJournal()
	err = journal.Record(changeNothing, func() error {
		undone := errors.Join(removed.Rollback()...)
		there, err := interfaceExists(b, name)
		if err != nil {
			return errors.Join(undone, err)
		}
		if !there {
			return undone // Without an error, somebody else deleted it before the commit did.
		}
		_, err = whole.remake(name)
		return errors.Join(undone, err)
	})
	return journal, errors.Join(unanswered, err)
}

// removeBridge deletes a bridge of running. The kernel frees its ports as they are, so one
// that joiningPorts names is set down first, and the configure operation sets it up. The undo gives the new bridge every
// port back: the configure operation, which would do it, can still be ahead.
func removeBridge(op *sdk.ConfigOperation, cfg, running *ifaceConfig, b Backend, creator DeviceCreator) (*sdk.Journal, error) {
	infos, err := b.ListInterfaces()
	if err != nil {
		return nil, err
	}
	name := ifaceOperationName(op)
	devices, runningDevices := cfg.bindDevices(infos), running.bindDevices(infos)
	joining := cfg.joiningPorts(running, devices, runningDevices)
	links := newLinkTable(infos)
	wasUp := map[string]bool{}
	var lower []string
	for port, holder := range running.portDevices(runningDevices) {
		link, present := links.byName[port]
		if !present {
			continue
		}
		if holder != name {
			continue
		}
		wasUp[port] = link.AdminState == AdminStateUp
		if joining[port] {
			lower = append(lower, port)
		}
	}
	slices.Sort(lower)

	restore := func() error {
		return restorePorts(running, runningDevices, name, b, func(port string) bool { return wasUp[port] })
	}
	if _, present := links.byName[name]; !present {
		// Somebody deleted the bridge before the commit, so its ports have none to go back to.
		restore = func() error { return raisePorts(lower, wasUp, b) }
	}
	nothing := func() error { return nil }
	journal := sdk.NewJournal()
	if err := journal.Record(nothing, restore); err != nil {
		return nil, err
	}
	for _, port := range lower {
		if err := setAdmin(b, port, AdminStateDown, b.SetAdminDown); err != nil {
			return nil, errors.Join(err, errors.Join(journal.Rollback()...))
		}
	}
	removed, err := applyIfaceOperation(op, b, creator)
	if err != nil {
		return nil, errors.Join(err, errors.Join(journal.Rollback()...))
	}
	err = journal.Record(nothing, func() error { return errors.Join(removed.Rollback()...) })
	return journal, err
}

// raisePorts sets up each of ports that was up.
func raisePorts(ports []string, wasUp map[string]bool, b Backend) error {
	var errs []error
	for _, port := range ports {
		if wasUp[port] {
			errs = append(errs, setAdmin(b, port, AdminStateUp, b.SetAdminUp))
		}
	}
	return errors.Join(errs...)
}

// placeMembers puts the members whose device the apply has made since the first call in
// their instances, before any of them gets an address. It answers an error for each one
// that has to be in its instance and is not. A member that waits for a network card or a
// PPPoE session is logged.
func placeMembers(cfg, previous *ifaceConfig, b Backend, journal *sdk.Journal) error {
	if len(cfg.Instances.Named()) == 0 {
		return nil
	}
	unplaced, err := placeInterfaces(cfg, previous, b, journal)
	if err != nil {
		return err
	}
	var refusals []error
	for i := range unplaced {
		member := &unplaced[i]
		if refusal := member.refusal(); refusal != nil {
			refusals = append(refusals, refusal)
			continue
		}
		loggerPtr.Load().Info("iface config: the interface has no device, so it is not in its network instance",
			"iface", member.Name, "instance", member.Instance)
	}
	return errors.Join(refusals...)
}
