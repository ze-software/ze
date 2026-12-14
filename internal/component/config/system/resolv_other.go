// Design: docs/features/dns-resolver.md -- resolv.conf stub off Linux and on the appliance
// Overview: resolv.go -- Resolvers, the per-source record

//go:build !linux || ze_appliance

package system

// writeResolvFile does nothing off Linux and on the appliance: ze manages
// resolv.conf only on non-appliance Linux hosts when resolv-conf-path is set.
func writeResolvFile(_ string, _ []string) error {
	return nil
}
