// Design: docs/plugin-development/metrics.md -- the interfaces of a network instance in the metrics
// Overview: metric_objects.go -- the steps that give the instances of a configuration
// Detail: instance_metric_tables.go -- the count where an instance is a table, and no VRF device
// Related: metric_traffic.go -- interfaceListing.publish, which hands over the interfaces it has read

package iface

import (
	"github.com/ze-software/ze/internal/core/metrics"
	"github.com/ze-software/ze/internal/core/networkinstance"
)

// metricTargetInstance is the target of every subject of a network instance, and its label.
const metricTargetInstance = "network_instance"

// The states of the subject interfaces of a network instance.
const (
	instancePresent metrics.State = iota
	instanceMissing
	instanceUnreadable
)

// numberInterfaces is how many interfaces the kernel has in an instance. aboutInterfaces is
// the subject, and has the same word.
const (
	numberInterfaces = "interfaces"
	aboutInterfaces  = "interfaces"
)

// instanceSubject is how many interfaces each network instance has. It is missing when the
// VRF device that Ze made for it is not there, or its tables on a data plane that has tables
// in place of devices, and then it has 0 of them.
var instanceSubject = metrics.MustDeclareSubject(metrics.SubjectDeclaration{
	Target: metricTargetInstance,
	About:  aboutInterfaces,
	Labels: []string{metricTargetInstance},
	States: []string{
		instancePresent:    metricStatePresent,
		instanceMissing:    metricStateMissing,
		instanceUnreadable: metricStateUnreadable,
	},
	Numbers:  []metrics.NumberDeclaration{{Type: numberInterfaces, Kind: metrics.NumberGauge}},
	Owner:    componentNameInterface,
	FreshFor: listingFreshFor,
})

const (
	// defaultInstance is the place of the default instance in instanceListing.instances.
	defaultInstance = 0
	// noInstance is the place of an interface that no instance of Ze counts.
	noInstance = -1
	// masterDepthMax is how many devices the kernel lets stand over each other.
	masterDepthMax = 8
)

// listedInstance is one network instance, and what the last listing found in it.
type listedInstance struct {
	name       metrics.ObjectName
	table      uint32 // 0 for the default instance
	present    bool
	interfaces int
}

// instanceListing is the part of interfaceListing for the network instances. Its maps are
// used again for each listing. Guarded by interfaceListing.mu.
type instanceListing struct {
	// instances always has the default one, at its place: a listing can come before the first
	// configuration.
	instances  []listedInstance
	instanceAt map[string]int // the place of each named instance, by its name
	vrfs       map[int]int    // the instance or noInstance of each VRF device, by its index
	byIndex    map[int]int    // the place of each device in the listing, by its index
	// instanceOfTable has the place of each named instance, by its table.
	instanceOfTable map[uint32]int
	tables          instanceTables
}

func newInstanceListing() instanceListing {
	return instanceListing{
		instances:       []listedInstance{{name: metrics.ObjectName{networkinstance.DefaultName}}},
		instanceAt:      make(map[string]int),
		vrfs:            make(map[int]int),
		byIndex:         make(map[int]int),
		instanceOfTable: make(map[uint32]int),
	}
}

// followInstances MUST be called with the lock of the listing held, and the caller MUST give
// the objects that it answers to the subject before it lets go of it. The default instance
// is always among them, because every router has it.
func (l *instanceListing) followInstances(cfg *ifaceConfig) []metrics.ObjectUse {
	var named []networkinstance.Instance
	if cfg != nil {
		named = cfg.Instances.Named()
	}
	l.instances = make([]listedInstance, 0, 1+len(named))
	l.instances = append(l.instances, listedInstance{name: metrics.ObjectName{networkinstance.DefaultName}})
	clear(l.instanceAt)
	clear(l.instanceOfTable)
	l.tables.wait = 0
	if len(named) == 0 {
		l.tables.clear()
	}
	for i := range named {
		l.instanceAt[named[i].Name] = len(l.instances)
		l.instanceOfTable[named[i].TableID] = len(l.instances)
		l.instances = append(l.instances, listedInstance{name: metrics.ObjectName{named[i].Name}, table: named[i].TableID})
	}
	objects := make([]metrics.ObjectUse, 0, len(l.instances))
	for i := range l.instances {
		objects = append(objects, metrics.ObjectUse{Name: l.instances[i].name, Use: metrics.UseOn})
	}
	return objects
}

// writeInstances MUST be called with the lock of the listing held. It says how many of these
// interfaces each instance has.
func (l *instanceListing) writeInstances(infos []InterfaceInfo) {
	if l.tables.used && l.tables.failed {
		instanceSubject.MarkUnreadable() // The numbers stay.
		return
	}
	for i := range l.instances {
		l.instances[i].present = i == defaultInstance
		l.instances[i].interfaces = 0
	}
	if l.tables.used {
		l.countByTables(infos)
	} else {
		l.countByMasters(infos)
	}
	for i := range l.instances {
		instance := &l.instances[i]
		count, found := instanceSubject.GaugeOf(instance.name, numberInterfaces)
		if !found {
			continue // It left, so nothing shows it.
		}
		count.Set(float64(instance.interfaces))
		state := instanceMissing
		if instance.present {
			state = instancePresent
		}
		instanceSubject.SetState(instance.name, state)
	}
}

// countByMasters MUST be called with the lock of the listing held. The interfaces of an
// instance are those that have its VRF device as their master.
func (l *instanceListing) countByMasters(infos []InterfaceInfo) {
	clear(l.vrfs)
	clear(l.byIndex)
	for i := range infos {
		l.byIndex[infos[i].Index] = i
		if infos[i].Type == linkTypeVRF {
			l.vrfs[infos[i].Index] = l.instanceOfVRF(&infos[i])
		}
	}
	for i := range infos {
		if infos[i].Type == linkTypeVRF {
			continue // It is the instance, and no interface in one.
		}
		at := l.instanceOf(infos, infos[i].MasterIndex)
		if at != noInstance {
			l.instances[at].interfaces++
		}
	}
}

// instanceOfVRF notes that the device of an instance is there, and answers the instance. A
// VRF device that Ze did not make is no instance of it, whatever its name is.
func (l *instanceListing) instanceOfVRF(vrf *InterfaceInfo) int {
	if !isInstanceOfZe(&InstanceDevice{Alias: vrf.Alias}) {
		return noInstance
	}
	at, named := l.instanceAt[vrf.Name]
	if !named {
		return noInstance
	}
	l.instances[at].present = true
	return at
}

// instanceOf answers the instance of an interface that has this master. An interface under a
// bridge or a bond that is in a VRF device counts in no instance: the bridge stands for it.
// It is not in the default instance either.
func (l *instanceListing) instanceOf(infos []InterfaceInfo, master int) int {
	if master == 0 {
		return defaultInstance
	}
	if at, isVRF := l.vrfs[master]; isVRF {
		return at
	}
	for range masterDepthMax {
		above, listed := l.byIndex[master]
		if !listed {
			return defaultInstance // Its master is in another network namespace.
		}
		master = infos[above].MasterIndex
		if master == 0 {
			return defaultInstance
		}
		if _, isVRF := l.vrfs[master]; isVRF {
			return noInstance
		}
	}
	return noInstance
}
