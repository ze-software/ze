// Design: docs/features/dns-resolver.md -- the appliance operates without resolv.conf
// Related: resolv_platform_other.go -- non-appliance resolv.conf output writer support
// Related: resolv.go -- the in-memory resolver registry

//go:build ze_appliance

package system

// resolvConfSupported is false on the appliance: Ze's internal resolver
// receives servers exclusively from configured name-server entries and
// dynamically learned leases through the in-memory registry, and no
// resolv.conf file is ever written.
const resolvConfSupported = false
