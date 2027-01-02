// Design: docs/architecture/firewall/README.md -- the device of each interface that a table names
// Related: model.go -- Table, which carries the mark and the binding
// Related: registry.go -- applyMerged, which binds the tables of each pass
// Related: restore.go -- TableRestore.Prepare, which binds the tables of a restore
// Related: equal.go -- Table.Equal, which compares the binding
// Related: binding_report.go -- deviceDoubts, what a binding could not tell
// Related: device_worker.go -- deviceWorker, which binds the running tables again to compare

package firewall

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/component/iface"
)

// AbsentDevice stands in a single match for the device of an interface that no device has.
// Linux refuses it as the name of a device, so no packet has it. An empty name would not do:
// Linux compares a packet that has no such device, as one that the router sends has no input
// device, as if the name of its device were empty.
const AbsentDevice = "/"

// bindTimeMax is how long one call of bindTables asks for devices, because every other load and
// every commit waits for it. It is checked before each question, so the last answer can end
// after it. A pass that the dataplane refuses can bind again: without the unanswered tables of
// other owners, and to put the previous tables back, with and without those. That is four calls
// at most (applyPass, applyOnce).
const bindTimeMax = 10 * time.Second

var (
	errBindTimeSpent = errors.New("the interfaces before this one took the 10 seconds that Ze has to find the devices")
	errLinkNoIndex   = errors.New("the device was listed with no index")
	errDeviceNoName  = errors.New("the interface was listed with no name")
)

// BoundDevice is the device that one interface name had when its table was bound.
type BoundDevice struct {
	// Name is the device, and is empty when no device has the interface.
	Name string
	// Index is the kernel index of a device that a flowtable of the table names, as the
	// kernel holds it in that flowtable. 0 for every other device, and for one that the
	// flowtable is without.
	Index int
	// Gone says that no device has Index any more. The kernel took it out of the flowtable
	// by itself, so its loss is no difference (bindingEqual). A table that is written leaves
	// it out.
	Gone bool
}

// inFlowtable reports whether a flowtable that is written now holds the device.
func (d BoundDevice) inFlowtable() bool { return d.Index != 0 && !d.Gone }

// InterfaceDevice answers the device of an interface that t names, and false when no device
// has it. A table of an owner that writes devices, and one that no pass has bound, such as
// one that the check of a commit reads, answer the name itself.
func (t *Table) InterfaceDevice(name string) (string, bool) {
	if t.Binding == nil {
		return name, true
	}
	if isInterfacePattern(name) {
		return name, true
	}
	device := t.Binding[name].Name
	return device, device != ""
}

// OnDevices answers t as a backend writes it, with the device in place of each interface name.
// An interface that no device has leaves a set, a flowtable and the members of an instance,
// and its single match stays and names AbsentDevice. A device that two names lead to is there
// once. t does not change. The default interfaces of the topology are left out: no backend
// writes them.
func (t *Table) OnDevices() Table {
	if t.Binding == nil {
		return *t
	}
	out := deepCopyTables([]Table{*t})[0]
	out.ConfiguredNames, out.Binding = false, nil
	for i := range out.Chains {
		for j := range out.Chains[i].Terms {
			for k, match := range out.Chains[i].Terms[j].Matches {
				out.Chains[i].Terms[j].Matches[k] = t.matchOnDevice(match)
			}
		}
	}
	for i := range out.Sets {
		if out.Sets[i].Type == SetTypeIfname {
			out.Sets[i].Elements = t.elementsOnDevices(out.Sets[i].Elements)
		}
	}
	for i := range out.Flowtables {
		out.Flowtables[i].Devices = t.devicesOf(out.Flowtables[i].Devices, BoundDevice.inFlowtable)
	}
	if out.Topology == nil {
		return out
	}
	out.Topology.DefaultInterfaces = nil
	for i := range out.Topology.Instances {
		instance := &out.Topology.Instances[i]
		instance.Members = t.devicesOf(instance.Members, func(BoundDevice) bool { return true })
	}
	return out
}

func (t *Table) matchOnDevice(match Match) Match {
	switch m := match.(type) {
	case MatchInputInterface:
		if !m.Wildcard {
			m.Name = t.matchedDevice(m.Name)
		}
		return m
	case MatchOutputInterface:
		if !m.Wildcard {
			m.Name = t.matchedDevice(m.Name)
		}
		return m
	}
	return match // No other match names an interface.
}

func (t *Table) matchedDevice(name string) string {
	device, present := t.InterfaceDevice(name)
	if !present {
		return AbsentDevice
	}
	return device
}

func (t *Table) elementsOnDevices(elements []SetElement) []SetElement {
	seen := make(map[string]bool, len(elements))
	var on []SetElement
	for _, element := range elements {
		device, present := t.InterfaceDevice(element.Value)
		if !present {
			continue
		}
		if seen[device] {
			continue
		}
		seen[device] = true
		element.Value = device
		on = append(on, element)
	}
	return on
}

// devicesOf answers the devices of names that holds accepts, each once. A pattern stays.
func (t *Table) devicesOf(names []string, holds func(BoundDevice) bool) []string {
	var devices []string
	for _, name := range names {
		device, present := t.InterfaceDevice(name)
		if !present {
			continue
		}
		if !isInterfacePattern(name) && !holds(t.Binding[name]) {
			continue
		}
		if !slices.Contains(devices, device) {
			devices = append(devices, device)
		}
	}
	return devices
}

// isInterfacePattern reports whether name is compared with the names of the kernel, as ppp*.
func isInterfacePattern(name string) bool { return strings.HasSuffix(name, "*") }

// interfaceNames answers every interface that t names and a backend writes, each once. members
// adds those of the network instances.
func (t *Table) interfaceNames(members bool) []string {
	names := make(map[string]struct{})
	add := func(name string) {
		if name == "" {
			return
		}
		if !isInterfacePattern(name) {
			names[name] = struct{}{}
		}
	}
	for i := range t.Chains {
		for j := range t.Chains[i].Terms {
			for _, match := range t.Chains[i].Terms[j].Matches {
				switch m := match.(type) {
				case MatchInputInterface:
					if !m.Wildcard {
						add(m.Name)
					}
				case MatchOutputInterface:
					if !m.Wildcard {
						add(m.Name)
					}
				}
			}
		}
	}
	for i := range t.Sets {
		if t.Sets[i].Type != SetTypeIfname {
			continue
		}
		for _, element := range t.Sets[i].Elements {
			add(element.Value)
		}
	}
	for i := range t.Flowtables {
		for _, device := range t.Flowtables[i].Devices {
			add(device)
		}
	}
	if members && t.Topology != nil {
		for i := range t.Topology.Instances {
			for _, member := range t.Topology.Instances[i].Members {
				add(member)
			}
		}
	}
	return slices.Sorted(maps.Keys(names))
}

// deviceLookup is what a binding asks outside this package.
type deviceLookup struct {
	// resolve answers the device of an interface on the dataplane of a firewall backend. An
	// error that wraps iface.ErrInterfaceNotFound is the one answer that no device has it.
	resolve func(backend, name string) (string, error)
	// linkIndex answers the kernel index of a device. An error that wraps
	// iface.ErrInterfaceNotFound is the one answer that the device does not exist.
	linkIndex func(device string) (int, error)
	now       func() time.Time
}

// interfaceLookup is what every pass asks. A test replaces it.
var interfaceLookup = deviceLookup{resolve: resolveDevice, linkIndex: readLinkIndex, now: time.Now}

// resolveDevice asks VPP itself for an interface of the VPP firewall. iface.ResolveDevice would
// not do there: for a name with no selector it answers the name when VPP could not be read and
// when VPP has no such interface, and a deletion by Ze leaves its cache as it was, because VPP
// then sends no event. ResolveForBackend reads VPP and answers the real error.
//
// When the interfaces are not those of VPP, nobody here can ask it. A name with no selector is
// then its own device, and the firewall backend looks for it in VPP.
func resolveDevice(backend, name string) (string, error) {
	if backend != backendVPP {
		return iface.ResolveDevice(name)
	}
	if iface.ActiveBackendName() != backendVPP {
		return iface.ResolveDevice(name)
	}
	binding, err := iface.ResolveForBackend(backendVPP, name)
	if errors.Is(err, iface.ErrStaleInterfaceIndex) {
		// VPP gave the index of the interface to another one, so the interface is gone.
		return "", fmt.Errorf("%w (%w)", iface.ErrInterfaceNotFound, err)
	}
	if err != nil {
		return "", err
	}
	if binding.OsName == "" {
		return "", errDeviceNoName
	}
	return binding.OsName, nil
}

// readLinkIndex loads the default interface backend when none is loaded: a configuration with
// no interface block has a firewall too.
func readLinkIndex(device string) (int, error) {
	if err := iface.EnsureBackend(); err != nil {
		return 0, err
	}
	link, err := iface.GetLink(device)
	if err != nil {
		return 0, err
	}
	if link == nil {
		return 0, errLinkNoIndex
	}
	if link.Index <= 0 {
		return 0, errLinkNoIndex
	}
	return link.Index, nil
}

// tableBinder finds the devices of one pass. It asks for each name and for each device once.
type tableBinder struct {
	lookup  deviceLookup
	running []Table
	backend string
	until   time.Time
	devices map[string]string
	links   map[string]linkAnswer
	doubts  map[string]deviceDoubt // By the name of the interface.
	lost    []string               // See deviceDoubts.
}

// linkAnswer is what askLink found. err says why the link could not be told.
type linkAnswer struct {
	device BoundDevice
	err    error
}

// bindTables gives each table with names of the configuration the devices that its interfaces
// have now. backend is the one that the tables go to. What cannot be told now stays as it is
// in running, the tables that the dataplane holds. It gives each element of tables a new
// Binding and changes nothing that an element points to. So tables MUST be a slice of the
// caller's own, and never the one that the registry or LastApplied holds. running does not
// change. A caller that gives tables to a dataplane MUST hold reconcileMu, and when the
// dataplane took them it MUST call taken, release the lock, and report the answer.
func bindTables(tables, running []Table, backend string) *deviceDoubts {
	binder := tableBinder{
		lookup:  interfaceLookup,
		running: running,
		backend: backend,
		devices: make(map[string]string),
		links:   make(map[string]linkAnswer),
		doubts:  make(map[string]deviceDoubt),
	}
	binder.until = binder.lookup.now().Add(bindTimeMax)
	for i := range tables {
		if tables[i].ConfiguredNames {
			binder.bind(&tables[i])
		}
	}
	doubts := newDeviceDoubts(binder.doubts)
	doubts.lost = binder.lost
	return doubts
}

func (b *tableBinder) bind(t *Table) {
	// The kernel backend reads the members for some matches alone. In every other table the
	// card of a member that changes must not start the counters again. VPP reads them always.
	names := t.interfaceNames(b.backend != backendKernel || tableUsesTopology(*t))
	t.Binding = make(map[string]BoundDevice, len(names))
	for _, name := range names {
		t.Binding[name] = BoundDevice{Name: b.device(name)}
	}
	for i := range t.Flowtables {
		for _, name := range t.Flowtables[i].Devices {
			if device := t.Binding[name].Name; device != "" {
				t.Binding[name] = b.link(name, device)
			}
		}
	}
	if slices.ContainsFunc(b.running, func(r Table) bool { return r.Equal(*t) }) {
		return // It is not written, so the kernel has what the running table says.
	}
	// The table is written without each device that is gone, so the kernel does not have it
	// even when a device comes back with the same index.
	for name, device := range t.Binding {
		if device.Gone {
			t.Binding[name] = BoundDevice{Name: device.Name}
		}
	}
}

// device answers the device of an interface, and "" when no device has it.
func (b *tableBinder) device(name string) string {
	device, asked := b.devices[name]
	if !asked {
		device = b.ask(name)
		b.devices[name] = device
	}
	return device
}

func (b *tableBinder) ask(name string) string {
	before, bound := b.runningDevice(name)
	device, err := "", errBindTimeSpent
	if b.timeLeft() {
		device, err = b.lookup.resolve(b.backend, name)
	}
	if err == nil {
		return device
	}
	if errors.Is(err, iface.ErrInterfaceNotFound) {
		if !bound || before != "" {
			b.lost = append(b.lost, name)
		}
		return ""
	}
	b.doubts[name] = doubtDevice(name, before, err)
	return before
}

// link answers a device that a flowtable names as the interface name, with the index that the
// kernel has for it.
func (b *tableBinder) link(name, device string) BoundDevice {
	answer, asked := b.links[device]
	if !asked {
		answer = b.askLink(device)
		b.links[device] = answer
	}
	if answer.err == nil {
		return answer.device
	}
	if _, doubted := b.doubts[name]; !doubted {
		b.doubts[name] = doubtLink(name, device, answer.err)
	}
	return answer.device
}

func (b *tableBinder) askLink(device string) linkAnswer {
	index, err := 0, errBindTimeSpent
	if b.timeLeft() {
		index, err = b.lookup.linkIndex(device)
	}
	if err == nil {
		return linkAnswer{device: BoundDevice{Name: device, Index: index}}
	}
	before := b.runningLink(device)
	if errors.Is(err, iface.ErrInterfaceNotFound) {
		before.Gone = before.Index != 0
		return linkAnswer{device: before}
	}
	return linkAnswer{device: before, err: err}
}

func (b *tableBinder) timeLeft() bool { return b.lookup.now().Before(b.until) }

// runningDevice answers the device that a running table has for name, and whether one of them
// names it.
func (b *tableBinder) runningDevice(name string) (string, bool) {
	bound := false
	for i := range b.running {
		device, ok := b.running[i].Binding[name]
		if !ok {
			continue
		}
		if device.Name != "" {
			return device.Name, true
		}
		bound = true
	}
	return "", bound
}

// runningLink answers a device as a flowtable of a running table has it, and with no index
// when none has.
func (b *tableBinder) runningLink(device string) BoundDevice {
	for i := range b.running {
		for _, bound := range b.running[i].Binding {
			if bound.Name == device && bound.Index != 0 {
				return bound
			}
		}
	}
	return BoundDevice{Name: device}
}

// bindingEqual reports whether wanted makes a backend write what it wrote for running. The loss
// of a flowtable device is no difference: the kernel has taken it out by itself. The return of
// one is, also with the index that it had, because an older kernel does not put it back.
func bindingEqual(running, wanted map[string]BoundDevice) bool {
	return maps.EqualFunc(running, wanted, sameDevice)
}

func sameDevice(held, now BoundDevice) bool {
	if held.Name != now.Name {
		return false
	}
	if held.Index != now.Index {
		return false
	}
	if held.Gone {
		return now.Gone
	}
	return true
}
