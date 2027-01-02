// Design: docs/plugin-development/metrics.md -- the traffic of an interface in the metrics
// Overview: metric_objects.go -- the interfaces of a configuration, and when an object comes and goes
// Related: metric_link.go -- the link, from the same listing and from the link events
// Related: metric_bond.go -- the members of a bond, from the same listing
// Related: instance_metric.go -- the network instances, from the same listing
// Related: rate.go -- rateTracker.collect, which makes the listings
// Related: resolve.go -- selectedDeviceFor, which finds the device of one name by the same rules

package iface

import (
	"sync"
	"time"

	"github.com/ze-software/ze/internal/core/metrics"
)

// metricTargetInterface is the target of every subject of an interface, and the label that
// says which one.
const metricTargetInterface = "interface"

// listingFreshFor is how long a listing can be trusted. One is made each second, so five
// that do not come say that the system does not answer.
const listingFreshFor = 5 * time.Second

// The states of the subject traffic.
const (
	trafficPresent metrics.State = iota
	trafficMissing
	trafficDisabled
	trafficUnreadable
)

// trafficCount is one number of the subject traffic, and where a listing has it.
type trafficCount struct {
	number  string
	in, out func(*InterfaceStats) uint64
}

var trafficCounts = [...]trafficCount{
	{
		number: "bytes_total",
		in:     func(s *InterfaceStats) uint64 { return s.RxBytes },
		out:    func(s *InterfaceStats) uint64 { return s.TxBytes },
	},
	{
		number: "packets_total",
		in:     func(s *InterfaceStats) uint64 { return s.RxPackets },
		out:    func(s *InterfaceStats) uint64 { return s.TxPackets },
	},
	{
		number: "errors_total",
		in:     func(s *InterfaceStats) uint64 { return s.RxErrors },
		out:    func(s *InterfaceStats) uint64 { return s.TxErrors },
	},
	{
		number: "drops_total",
		in:     func(s *InterfaceStats) uint64 { return s.RxDropped },
		out:    func(s *InterfaceStats) uint64 { return s.TxDropped },
	},
}

const (
	trafficIn  = "in"
	trafficOut = "out"
)

// trafficSubject is the traffic of each interface, and of each unit that has a device of its
// own because it has a vlan-id.
var trafficSubject = metrics.MustDeclareSubject(trafficDeclaration())

func trafficDeclaration() metrics.SubjectDeclaration {
	numbers := make([]metrics.NumberDeclaration, 0, len(trafficCounts))
	for i := range trafficCounts {
		numbers = append(numbers, metrics.NumberDeclaration{
			Type: trafficCounts[i].number, Kind: metrics.NumberRawTotal,
			Details: []metrics.DetailDeclaration{{Label: "direction", Options: []string{trafficIn, trafficOut}}},
		})
	}
	return metrics.SubjectDeclaration{
		Target: metricTargetInterface,
		About:  "traffic",
		Labels: []string{metricTargetInterface, "unit"},
		States: []string{
			trafficPresent:    metricStatePresent,
			trafficMissing:    metricStateMissing,
			trafficDisabled:   metricStateDisabled,
			trafficUnreadable: metricStateUnreadable,
		},
		Numbers:  numbers,
		Owner:    componentNameInterface,
		FreshFor: listingFreshFor,
	}
}

// noDevice is the place in a listing of an interface that has no device there.
const noDevice = -1

// listedInterface is one object of the configuration that has a device of its own: an
// interface, or a unit with a vlan-id.
type listedInterface struct {
	object metrics.ObjectUse
	// device is the name that the kernel or VPP gives it. With a matchMAC it is that of the
	// card that the last listing found, and "" before one did. For a unit it follows the
	// device of the interface.
	device   string
	matchMAC string
	isBond   bool
	// vlanID is that of a unit, and 0 for an interface. parent is then the place of the
	// interface in the list, which is before the unit.
	vlanID       int
	parent       int
	parentDevice string
	// at is the place of the device in the last listing, or noDevice.
	at      int
	numbers trafficNumbers
}

// newListedInterfaces answers the objects with a device of each interface, the interface
// before its units.
func newListedInterfaces(interfaces []configuredInterface) []listedInterface {
	listed := make([]listedInterface, 0, len(interfaces))
	for i := range interfaces {
		configured := &interfaces[i]
		parent := len(listed)
		listed = append(listed, listedInterface{
			object: metrics.ObjectUse{Name: metrics.ObjectName{configured.name}, Use: useOf(configured.disabled)},
			device: configured.device, matchMAC: configured.matchMAC, isBond: configured.isBond, at: noDevice,
		})
		for j := range configured.units {
			unit := &configured.units[j]
			if unit.VLANID <= 0 {
				continue // It is the device of the interface, whose object counts it.
			}
			disabled := configured.disabled || unit.Disable
			listed = append(listed, listedInterface{
				object: metrics.ObjectUse{Name: metrics.ObjectName{configured.name, unit.Label}, Use: useOf(disabled)},
				vlanID: unit.VLANID, parent: parent, at: noDevice,
			})
		}
	}
	return listed
}

// trafficObjects answers the objects of the subject traffic in a configuration.
func trafficObjects(interfaces []configuredInterface) []metrics.ObjectUse {
	listed := newListedInterfaces(interfaces)
	objects := make([]metrics.ObjectUse, 0, len(listed))
	for i := range listed {
		objects = append(objects, listed[i].object)
	}
	return objects
}

// interfaceListing is what the metrics keep between two listings of the devices. Each
// listing is joined with the configuration through its two indexes, so the work grows with
// the number of interfaces and not with its square. Its maps and lists are used again, so a
// listing with the same interfaces allocates nothing, unless the configuration selects a
// device by its MAC.
//
// It follows the configuration that the objects were given last, and not runningConfig: an
// apply publishes its configuration before anybody knows that it works.
//
// Nobody holds mu while the system is read, so the read loop of the monitor can wait for it.
// A caller can hold the lock of the resolver, and nothing under mu takes another lock than
// that of a subject.
type interfaceListing struct {
	mu sync.Mutex
	// configured holds the objects of the configuration, and names its interfaces. unitNames
	// has the interface of each unit with a vlan-id, by a name as "wan0.100".
	configured []listedInterface
	names      map[string]struct{}
	unitNames  map[string]string
	selectsMAC bool
	// standsFor has the interface of each device of the system that one stands for, also of
	// a device that is missing. While a reload is open it keeps those that the reload drops.
	standsFor map[string]string
	instanceListing
	// reloadIsOpen says that the interfaces applied a reload that another plugin can still
	// refuse. An interface that the reload drops is then no longer in configured and has its
	// object still, so a listing adds and removes no device: the device of that interface
	// would stand beside it.
	reloadIsOpen bool

	// devices lists the devices that no configured interface stands for, as the last
	// listing that counted gave them, with those that a link event named since. next is the
	// list of the listing that runs now. bondDevices has the same devices, and no use of a
	// bond: only the configuration says that an interface is one.
	devices, next []metrics.ObjectUse
	bondDevices   []metrics.ObjectUse
	// deviceNumbers has the numbers of each of devices, by name.
	deviceNumbers map[string]*deviceTraffic
	round         uint64
	// replaced is that of the subject when the handles were taken. The process manager can
	// take every object away or put back those of before, and then the handles are dead.
	replaced uint64

	// The indexes of the listing that runs now. A MAC that several devices have is at
	// noDevice: it selects none.
	byName  map[string]int
	byMAC   map[string]int
	claimed []bool
}

// deviceTraffic holds the numbers of one device, and the last round that had it.
type deviceTraffic struct {
	trafficNumbers
	round uint64
}

// listedInterfaces is that of this process.
var listedInterfaces = newInterfaceListing()

func newInterfaceListing() *interfaceListing {
	return &interfaceListing{
		names:           make(map[string]struct{}),
		unitNames:       make(map[string]string),
		standsFor:       make(map[string]string),
		deviceNumbers:   make(map[string]*deviceTraffic),
		byName:          make(map[string]int),
		byMAC:           make(map[string]int),
		instanceListing: newInstanceListing(),
	}
}

// follow MUST be called with l.mu held and with l.reloadIsOpen set for this step, and the
// caller MUST give the same interfaces to the subjects before it lets go of it. Every handle
// is taken again after it, because the step can remove an object.
func (l *interfaceListing) follow(interfaces []configuredInterface) {
	cards := make(map[string]string)
	for i := range l.configured {
		if l.configured[i].matchMAC != "" {
			cards[l.configured[i].matchMAC] = l.configured[i].device
		}
	}
	l.configured = newListedInterfaces(interfaces)
	l.selectsMAC = false
	clear(l.names)
	clear(l.unitNames)
	clear(l.deviceNumbers)
	for i := range interfaces {
		l.names[interfaces[i].name] = struct{}{}
		if interfaces[i].matchMAC != "" {
			l.selectsMAC = true
		}
	}
	for i := range l.configured {
		configured := &l.configured[i]
		if configured.matchMAC != "" {
			configured.device = cards[configured.matchMAC]
		}
		if configured.vlanID > 0 {
			name := configured.object.Name[0]
			l.unitNames[unitOSName(name, &unitEntry{VLANID: configured.vlanID})] = name
			configured.followParent(l.configured[configured.parent].device)
		}
	}
	l.nameDevices()
}

// followParent gives a unit the name of its device, from that of its interface.
func (c *listedInterface) followParent(device string) {
	if device == "" {
		return // No listing found the card of the interface yet.
	}
	if c.parentDevice == device {
		return
	}
	c.parentDevice = device
	c.device = unitOSName(device, &unitEntry{VLANID: c.vlanID})
}

// nameDevices MUST be called with l.mu held, after a device of l.configured changed.
func (l *interfaceListing) nameDevices() {
	if !l.reloadIsOpen {
		clear(l.standsFor)
	}
	for i := range l.configured {
		if l.configured[i].device != "" {
			l.standsFor[l.configured[i].device] = l.configured[i].object.Name[0]
		}
	}
}

// objectOfDevice MUST be called with l.mu held. It answers the interface under whose name
// the metrics show a device of the system: the one of the configuration that stands for it,
// or the device itself. It answers false for a device that is not shown, because it only has
// the name of a configured interface.
func (l *interfaceListing) objectOfDevice(device string) (string, bool) {
	if device == "" {
		return "", false
	}
	if name, stands := l.standsFor[device]; stands {
		return name, true
	}
	if _, configured := l.names[device]; configured {
		return "", false
	}
	return device, true
}

// objectOfName MUST be called with l.mu held. It is objectOfDevice for a name that can be
// one of the configuration, which goes before a device with the same name.
func (l *interfaceListing) objectOfName(name string) (string, bool) {
	if _, configured := l.names[name]; configured {
		return name, true
	}
	if owner, isUnit := l.unitNames[name]; isUnit {
		return owner, true
	}
	return l.objectOfDevice(name)
}

// subjectListings is one listing for each subject that it writes.
type subjectListings struct {
	traffic, link, bond, instances metrics.Listing
}

// startListings MUST be called before the backend is asked for its devices.
func startListings() subjectListings {
	return subjectListings{
		traffic:   trafficSubject.StartListing(),
		link:      linkSubject.StartListing(),
		bond:      bondSubject.StartListing(),
		instances: instanceSubject.StartListing(),
	}
}

// reconcile answers false when nothing may be written from the listing. The subjects change
// together, so the first one answers for all. Only the process manager changes one alone,
// when it takes the objects of a plugin away or puts them back. Then the next listing writes.
func (s *subjectListings) reconcile(devices, bondDevices []metrics.ObjectUse) bool {
	if !s.traffic.Reconcile(devices) {
		return false
	}
	if !s.link.Reconcile(devices) {
		return false
	}
	if !s.bond.Reconcile(bondDevices) {
		return false
	}
	return s.instances.Reconcile(nil) // Every instance is in the configuration.
}

// publish writes what one listing says of each interface and of each network instance.
// listings MUST be started before the backend was asked. It writes nothing when the
// configuration changed in between or a link event added a device: infos can then have the
// device of the old configuration for a name, or lack the new device.
func (l *interfaceListing) publish(listings subjectListings, infos []InterfaceInfo) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.index(infos)
	l.bind(infos)
	devices := l.devices
	if !l.reloadIsOpen {
		devices = l.unclaimed(infos)
	}
	l.bondDevices = l.bondDevices[:0]
	for i := range devices {
		l.bondDevices = append(l.bondDevices, metrics.ObjectUse{Name: devices[i].Name, Use: metrics.UseOff})
	}
	if !listings.reconcile(devices, l.bondDevices) {
		return
	}
	if !l.reloadIsOpen {
		l.devices, l.next = devices, l.devices
	}
	if replaced := trafficSubject.Replaced(); replaced != l.replaced {
		l.replaced = replaced
		l.dropHandles()
	}
	for i := range l.configured {
		configured := &l.configured[i]
		info := infoAt(infos, configured.at)
		configured.numbers.write(configured.object.Name, info)
		if configured.vlanID > 0 {
			continue // A unit has no link and no bond of its own.
		}
		linkSubject.SetState(configured.object.Name, linkStateOf(info))
		if configured.isBond {
			writeBond(configured.object.Name, info)
		}
	}
	l.writeDevices(infos)
	l.writeInstances(infos)
}

// dropHandles MUST be called with l.mu held. Each object gets its handles again with its
// next counters.
func (l *interfaceListing) dropHandles() {
	for i := range l.configured {
		l.configured[i].numbers = trafficNumbers{}
	}
	clear(l.deviceNumbers)
}

func infoAt(infos []InterfaceInfo, at int) *InterfaceInfo {
	if at == noDevice {
		return nil
	}
	return &infos[at]
}

// index MUST be called with l.mu held.
func (l *interfaceListing) index(infos []InterfaceInfo) {
	clear(l.byName)
	for i := range infos {
		l.byName[infos[i].Name] = i
	}
	if !l.selectsMAC {
		return
	}
	clear(l.byMAC)
	aggregators := aggregatingDevices(infos)
	for i := range infos {
		mac := selectorMAC(&infos[i], aggregators)
		if mac == "" {
			continue
		}
		if _, several := l.byMAC[mac]; several {
			l.byMAC[mac] = noDevice
			continue
		}
		l.byMAC[mac] = i
	}
}

// bind MUST be called with l.mu held, after index. It finds the device of each configured
// object, by the rules of bindDevices and of the resolver.
func (l *interfaceListing) bind(infos []InterfaceInfo) {
	if cap(l.claimed) < len(infos) {
		l.claimed = make([]bool, len(infos))
	}
	l.claimed = l.claimed[:len(infos)]
	clear(l.claimed)
	for i := range l.configured {
		configured := &l.configured[i]
		configured.at = l.deviceOf(configured, infos)
		if configured.at != noDevice {
			l.claimed[configured.at] = true
			configured.device = infos[configured.at].Name
			continue
		}
		if configured.matchMAC == "" {
			continue
		}
		if _, another := l.byName[configured.device]; another {
			configured.device = "" // Another card has the name that its own had.
		}
	}
	l.nameDevices()
}

// deviceOf MUST be called with l.mu held. The interface of a unit MUST have its device
// already.
func (l *interfaceListing) deviceOf(configured *listedInterface, infos []InterfaceInfo) int {
	if configured.matchMAC != "" {
		at, found := l.byMAC[configured.matchMAC]
		if !found {
			return noDevice
		}
		return at
	}
	if configured.vlanID > 0 {
		parent := infoAt(infos, l.configured[configured.parent].at)
		if parent == nil {
			return noDevice
		}
		configured.followParent(parent.Name)
	}
	at, found := l.byName[configured.device]
	if !found {
		return noDevice
	}
	return at
}

// unclaimed MUST be called with l.mu held, after bind. It answers the devices that no
// configured interface stands for. One that only has the name of a configured interface is
// left out, because the name is that of the interface.
func (l *interfaceListing) unclaimed(infos []InterfaceInfo) []metrics.ObjectUse {
	devices := l.next[:0]
	for i := range infos {
		if l.claimed[i] {
			continue
		}
		if infos[i].Name == "" {
			continue // A subject refuses an object that nothing names.
		}
		if _, configured := l.names[infos[i].Name]; configured {
			continue
		}
		devices = append(devices, metrics.ObjectUse{Name: metrics.ObjectName{infos[i].Name}, Use: metrics.UseOn})
	}
	return devices
}

// writeDevices MUST be called with l.mu held, after bind.
func (l *interfaceListing) writeDevices(infos []InterfaceInfo) {
	l.round++
	for i := range l.devices {
		object := l.devices[i].Name
		name := object[0]
		if _, configured := l.names[name]; configured {
			continue // The open reload gave the name to an interface, which wrote it.
		}
		numbers := l.deviceNumbers[name]
		if numbers == nil {
			numbers = &deviceTraffic{}
			l.deviceNumbers[name] = numbers
		}
		numbers.round = l.round
		at, found := l.byName[name]
		if !found {
			at = noDevice // It left while the reload is open.
		}
		info := infoAt(infos, at)
		numbers.write(object, info)
		linkSubject.SetState(object, linkStateOf(info))
	}
	// A device that comes back is a new object, so its handles go with it.
	for name, numbers := range l.deviceNumbers {
		if numbers.round != l.round {
			delete(l.deviceNumbers, name)
		}
	}
}

// trafficNumbers holds the handles of the numbers of one object, in the order of
// trafficCounts. They are taken with the first counters of the object.
type trafficNumbers struct {
	in, out [len(trafficCounts)]metrics.RawTotal
	taken   bool
}

// write says what a listing knows of one object. info is its device, or nil when the listing
// does not have it. The state comes last, so that it never vouches for older numbers.
func (n *trafficNumbers) write(object metrics.ObjectName, info *InterfaceInfo) {
	if info == nil {
		trafficSubject.SetDevice(object, metrics.NoDevice)
		trafficSubject.SetState(object, trafficMissing)
		return
	}
	// An index of VPP can be 0, which is no device here.
	trafficSubject.SetDevice(object, metrics.Device(info.Index)+1)
	if info.Stats == nil {
		trafficSubject.SetState(object, trafficUnreadable)
		return
	}
	if !n.take(object) {
		return // The object left, so nothing shows it.
	}
	for i := range trafficCounts {
		n.in[i].Read(trafficCounts[i].in(info.Stats))
		n.out[i].Read(trafficCounts[i].out(info.Stats))
	}
	trafficSubject.SetState(object, trafficPresent)
}

// take gets the handles of an object once, and answers false when the object is not there.
func (n *trafficNumbers) take(object metrics.ObjectName) bool {
	if n.taken {
		return true
	}
	for i := range trafficCounts {
		in, found := trafficSubject.RawTotalOf(object, trafficCounts[i].number, trafficIn)
		if !found {
			return false
		}
		out, found := trafficSubject.RawTotalOf(object, trafficCounts[i].number, trafficOut)
		if !found {
			return false
		}
		n.in[i], n.out[i] = in, out
	}
	n.taken = true
	return true
}

// markListingUnreadable says that the system did not answer a listing: nobody knows now what
// its devices do. The numbers keep their last value, and the next listing that works adds
// what was counted in between.
func markListingUnreadable() {
	trafficSubject.MarkUnreadable()
	linkSubject.MarkUnreadable()
	bondSubject.MarkUnreadable()
	instanceSubject.MarkUnreadable()
}
