// Design: docs/plugin-development/metrics.md -- the interfaces of a network instance in the metrics
// Overview: instance_metric.go -- the subject, and how it counts where an instance is a VRF device
// Related: instance_backend.go -- TableInstanceBackend, which has the tables

package iface

// listingsPerTableRead is how many listings use one reading of the tables. The reading asks
// two questions for each interface, and a listing is made each second. A new configuration
// has its own reading at once.
const listingsPerTableRead = 5

// instanceTables is what a data plane with one table for each network instance says of them.
// Such a data plane has no VRF device, so a listing alone cannot tell where an interface is.
// Guarded by interfaceListing.mu.
type instanceTables struct {
	// used says that the backend of the listing is such a data plane.
	used bool
	// failed says that the last reading got no answer, so nobody knows who is where.
	failed bool
	// wait is how many listings still use the last reading.
	wait int
	// ipv4 and ipv6 have the tables that are there. An instance needs both.
	ipv4, ipv6 map[uint32]bool
	// of has the tables of each interface, by its name.
	of map[string]InterfaceTableBinding
}

// clear resets table-read failure, pacing, and cached bindings when no named
// instance requires table lookups.
func (t *instanceTables) clear() {
	t.failed = false
	t.wait = 0
	clear(t.ipv4)
	clear(t.ipv6)
	clear(t.of)
}

// readInstanceTables asks the data plane for its tables when a reading is due. It MUST run
// before publish, and without l.mu: the questions go to the data plane. A router with no
// named instance has nothing to ask, because every interface is in the default one.
func (l *interfaceListing) readInstanceTables(b Backend) {
	backend, used := b.(TableInstanceBackend)
	l.mu.Lock()
	l.tables.used = used
	due := false
	switch {
	case !used, len(l.instances) <= 1:
		l.tables.clear()
	default:
		due = l.tables.wait == 0
		if due {
			// Before the questions: followInstances sets it to 0 when the configuration
			// changes while they are asked.
			l.tables.wait = listingsPerTableRead
		}
		l.tables.wait--
	}
	l.mu.Unlock()
	if !due {
		return
	}

	tables, err := backend.ListInstanceTables()
	var bindings []InterfaceTableBinding
	if err == nil {
		bindings, err = backend.ListInterfaceTableBindings()
	}

	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.instances) <= 1 {
		l.tables.clear()
		return
	}
	l.tables.failed = err != nil
	if err != nil {
		l.tables.wait = 0 // The next listing asks again.
		return
	}
	l.tables.ipv4, l.tables.ipv6 = make(map[uint32]bool), make(map[uint32]bool)
	for i := range tables {
		if tables[i].IsIP6 {
			l.tables.ipv6[tables[i].TableID] = true
		} else {
			l.tables.ipv4[tables[i].TableID] = true
		}
	}
	l.tables.of = make(map[string]InterfaceTableBinding, len(bindings))
	for i := range bindings {
		l.tables.of[bindings[i].Name] = bindings[i]
	}
}

// countByTables MUST be called with the lock of the listing held, after a reading that did
// not fail. An interface with one table for IPv4 and another for IPv6 is on its way, and
// counts in no instance. One that is newer than the reading counts for the default instance,
// where the data plane makes it.
func (l *instanceListing) countByTables(infos []InterfaceInfo) {
	for i := range l.instances {
		if i != defaultInstance {
			l.instances[i].present = l.tables.ipv4[l.instances[i].table] && l.tables.ipv6[l.instances[i].table]
		}
	}
	for i := range infos {
		bound := l.tables.of[infos[i].Name]
		if bound.Table4 != bound.Table6 {
			continue
		}
		at, named := l.instanceOfTable[bound.Table4]
		if !named {
			at = defaultInstance
		}
		l.instances[at].interfaces++
	}
}
