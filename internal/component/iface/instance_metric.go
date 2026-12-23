// Design: docs/plugin-development/metrics.md -- ze_network_instance_interfaces
// Related: rate.go -- rateTracker.collect, which hands over the interfaces it has read
// Related: running_config.go -- runningConfig, which names the instances

package iface

// instanceInterfaceCounts answers how many of ifs the kernel has in each named network
// instance of the running config. An instance whose device is gone has 0, and so has one
// whose device Ze did not make. It answers nil on a router with no named instance.
func instanceInterfaceCounts(ifs []InterfaceInfo) map[string]int {
	cfg := runningConfig.Load()
	if cfg == nil {
		return nil // Ze has applied no config, so it has made no instance.
	}
	wanted := cfg.Instances.Named()
	if len(wanted) == 0 {
		return nil
	}
	counts := make(map[string]int, len(wanted))
	for i := range wanted {
		counts[wanted[i].Name] = 0
	}
	instanceAt := make(map[int]string, len(wanted))
	for i := range ifs {
		info := &ifs[i]
		if info.Type != linkTypeVRF {
			continue
		}
		if !isInstanceOfZe(&InstanceDevice{Alias: info.Alias}) {
			continue
		}
		if _, named := counts[info.Name]; named {
			instanceAt[info.Index] = info.Name
		}
	}
	for i := range ifs {
		if instance, inside := instanceAt[ifs[i].MasterIndex]; inside {
			counts[instance]++
		}
	}
	return counts
}

// updateInstanceMetrics publishes counts, and deletes the series of each instance of
// previous that is no longer there.
func updateInstanceMetrics(previous, counts map[string]int) {
	m := ifaceMetricsPtr.Load()
	if m == nil {
		return
	}
	for name, count := range counts {
		m.instanceInterfaces.With(name).Set(float64(count))
	}
	for name := range previous {
		if _, kept := counts[name]; !kept {
			m.instanceInterfaces.Delete(name)
		}
	}
}
