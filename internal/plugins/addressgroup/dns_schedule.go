// Design: docs/architecture/address-group-owner.md -- DNS per-name, per-family TTL schedule helpers
// Related: schedule.go -- unified owner refresh schedule integrating URL and DNS units
// Related: dns_cache.go -- persisted DNS answer expiries

package addressgroup

import "time"

// dnsSchedule wraps the unified schedule for DNS-specific TTL arming and
// startup expiry inspection.
type dnsSchedule struct {
	sched *schedule
}

func newDNSSchedule(sched *schedule) dnsSchedule {
	return dnsSchedule{sched: sched}
}

// arm schedules one DNS (group, name, family) unit at now + max(ttl, floor),
// capped at maxDNSRefreshInterval (24h), and returns that due instant.
func (d dnsSchedule) arm(key dnsNameKey, ttl, floor uint32, now time.Time) time.Time {
	return d.sched.armDNS(key, ttl, floor, now)
}
