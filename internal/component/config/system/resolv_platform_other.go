// Design: docs/features/dns-resolver.md -- non-appliance resolv.conf output writer support
// Related: resolv_platform_appliance.go -- appliance build without resolv.conf writing
// Related: resolv.go -- the in-memory resolver registry

//go:build !ze_appliance

package system

// resolvConfSupported is true off the appliance: distribution hosts may write
// resolv-conf-path for other programs when configured explicitly. Ze itself
// never reads or uses resolv.conf.
const resolvConfSupported = true
