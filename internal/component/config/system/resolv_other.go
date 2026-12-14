// Design: docs/features/dns-resolver.md -- resolv.conf stub off Linux and on the appliance
// Design: docs/architecture/resolve.md -- resolv.conf writing compiled out off Linux and on the appliance
// Overview: resolv.go -- Resolvers, the per-source record

//go:build !linux || ze_appliance

package system

// resolvConfSupported is false off Linux and on the appliance: Ze's internal
// resolver receives servers exclusively from configured name-server entries
// and dynamically learned leases through the in-memory registry, and no
// resolv.conf file is ever written.
const resolvConfSupported = false

// writeResolvFile does nothing off Linux and on the appliance: ze writes
// resolv.conf only on non-appliance Linux hosts when resolv-conf-path is set.
func writeResolvFile(_ string, _ []string) error {
	return nil
}
