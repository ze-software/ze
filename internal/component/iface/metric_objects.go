// Design: docs/plugin-development/metrics.md -- when an object of a subject comes and when it goes
// Detail: metric_traffic.go -- the subject traffic, and what a listing says of it
// Detail: metric_link.go -- the subject link, and the count of its events
// Detail: metric_bond.go -- the subject bond
// Detail: instance_metric.go -- the subject of the network instances
// Detail: metric_daemon.go -- what is counted for Ze itself
// Related: kind_registry.go -- the kinds that give the interfaces of a configuration
// Related: register.go -- runEngine, which extends and settles the objects

package iface

import "github.com/ze-software/ze/internal/core/metrics"

// The words that the subjects of this package share for a state.
const (
	metricStatePresent       = "present"
	metricStateMissing       = "missing"
	metricStateDisabled      = "disabled"
	metricStateUnreadable    = "unreadable"
	metricStateNotConfigured = "not-configured"
)

// configuredInterface is one interface of the configuration, of any kind, as the metrics
// see it.
type configuredInterface struct {
	// name is that of the configuration, and the value of the label "interface".
	name string
	// device is what the kernel or VPP calls it, when matchMAC is empty.
	device string
	// matchMAC is the hardware address that selects its device, or "".
	matchMAC string
	disabled bool
	units    []unitEntry
	// bondMembers is how many members the configuration gives it, when isBond is set.
	isBond      bool
	bondMembers int
}

// configuredInterfaces answers every interface of the configuration, the disabled ones
// too. Two kinds are added by hand, because they give no ifaceEntry: a PPPoE client has no
// unit, and the loopback is no list.
func (cfg *ifaceConfig) configuredInterfaces() []configuredInterface {
	if cfg == nil {
		return nil // No configuration was applied, so it names no interface.
	}
	bondMembers := make(map[string]int, len(cfg.Bond))
	for i := range cfg.Bond {
		bondMembers[cfg.Bond[i].Name] = len(cfg.Bond[i].Members)
	}
	entries := allIfaceEntries(cfg)
	all := make([]configuredInterface, 0, len(entries)+len(cfg.PPPoEClient)+1)
	for i := range entries {
		entry := &entries[i]
		device := entry.OSName
		if device == "" {
			device = entry.Name
		}
		members, isBond := bondMembers[entry.Name]
		all = append(all, configuredInterface{
			name: entry.Name, device: device, matchMAC: normalizeMAC(entry.MatchMAC),
			disabled: entry.Disable, units: entry.Units,
			isBond: isBond, bondMembers: members,
		})
	}
	for i := range cfg.PPPoEClient {
		client := &cfg.PPPoEClient[i]
		all = append(all, configuredInterface{name: client.Name, device: client.Name, disabled: client.Disable})
	}
	if cfg.Loopback != nil {
		all = append(all, configuredInterface{name: loopbackConfigName, device: "lo", units: cfg.Loopback.Units})
	}
	return all
}

// useOf answers how the configuration uses a subject that is never off.
func useOf(disabled bool) metrics.Use {
	if disabled {
		return metrics.UseDisabled
	}
	return metrics.UseOn
}

// interfaceSubject is a subject of the interfaces, and the function that answers its objects
// in a configuration.
type interfaceSubject struct {
	subject *metrics.Subject
	objects func([]configuredInterface) []metrics.ObjectUse
}

// interfaceSubjects lists the subjects whose objects follow the configuration of the
// interfaces. One that is missing here never gets an object.
var interfaceSubjects = []interfaceSubject{
	{subject: trafficSubject, objects: trafficObjects},
	{subject: linkSubject, objects: linkObjects},
	{subject: bondSubject, objects: bondObjects},
}

// extendMetricObjects adds the objects that cfg has and that are not there. runEngine calls
// it when the interfaces have applied their part of a reload, before the clients of cfg
// start. It takes nothing away, because another plugin can still refuse the reload. The
// caller MUST call settleMetricObjects when the last open reload has ended.
func extendMetricObjects(cfg *ifaceConfig) {
	interfaces := cfg.configuredInterfaces()
	listedInterfaces.mu.Lock()
	defer listedInterfaces.mu.Unlock()
	listedInterfaces.reloadIsOpen = true
	listedInterfaces.follow(interfaces)
	for i := range interfaceSubjects {
		interfaceSubjects[i].subject.Extend(interfaceSubjects[i].objects(interfaces))
	}
	instanceSubject.Extend(listedInterfaces.followInstances(cfg))
	writeConfiguredMembers(interfaces)
}

// settleMetricObjects makes the objects those of cfg, which MUST be the configuration that
// Ze publishes now (runningConfig). runEngine calls it after the apply of a start, also when
// the configuration has no interface, and when the last open reload has ended, accepted or
// refused. A nil cfg is a Ze that applied no configuration, and has no interface.
func settleMetricObjects(cfg *ifaceConfig) {
	interfaces := cfg.configuredInterfaces()
	listedInterfaces.mu.Lock()
	defer listedInterfaces.mu.Unlock()
	listedInterfaces.reloadIsOpen = false
	listedInterfaces.follow(interfaces)
	for i := range interfaceSubjects {
		interfaceSubjects[i].subject.Reconcile(interfaceSubjects[i].objects(interfaces))
	}
	instanceSubject.Reconcile(listedInterfaces.followInstances(cfg))
	writeConfiguredMembers(interfaces)
}
