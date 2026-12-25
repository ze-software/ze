// Design: docs/architecture/address-group-owner.md -- unified refresh and retry schedule
// Related: owner.go -- single long-lived schedule worker driving URL and DNS units
// Related: dns_cache.go -- supplies stored DNS ExpiresAt on startup

package addressgroup

import (
	"math/rand/v2"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/component/resolve/irr"
)

// maxDNSRefreshInterval caps how long any DNS unit waits before re-querying,
// matching the 24-hour ceiling of ttl-floor.
const maxDNSRefreshInterval = 86400 * time.Second

// retryJitterFraction bounds retry backoff jitter to +-20% (AC-6).
const retryJitterFraction = 0.20

// schedKind identifies whether a scheduled unit is a URL group, a DNS
// (group, name, family) tuple, or a shared RIR statistics registry.
type schedKind uint8

const (
	schedKindUnspecified schedKind = iota
	schedKindURL
	schedKindDNS
	schedKindRIR
)

// schedUnit is one item tracked by the unified refresh schedule.
type schedUnit struct {
	kind   schedKind
	group  string
	name   string    // DNS hostname or RIR registry token
	family dnsFamily // DNS only
}

func urlUnit(group string) schedUnit {
	return schedUnit{kind: schedKindURL, group: group}
}

func rirSchedUnit(registry string) schedUnit {
	return schedUnit{kind: schedKindRIR, name: registry}
}

func dnsSchedUnit(key dnsNameKey) schedUnit {
	return schedUnit{
		kind:   schedKindDNS,
		group:  key.group,
		name:   key.name,
		family: key.family,
	}
}

func (u schedUnit) dnsKey() dnsNameKey {
	return dnsNameKey{group: u.group, name: u.name, family: u.family}
}

// jitterSource returns a value in [-1.0, +1.0] used to jitter retry backoff.
type jitterSource func() float64

func defaultJitter() float64 {
	return rand.Float64()*2 - 1 //nolint:gosec // non-cryptographic schedule jitter
}

// schedule tracks the next due instant for every active URL group and DNS
// (group, name, family) unit, plus per-group retry failure counts and durable
// clear pauses. Safe for concurrent use.
type schedule struct {
	mu       sync.Mutex
	due      map[schedUnit]time.Time
	failures map[string]int
	paused   map[string]bool
	jitter   jitterSource
}

func newSchedule(jitter jitterSource) *schedule {
	if jitter == nil {
		jitter = defaultJitter
	}
	return &schedule{
		due:      make(map[schedUnit]time.Time),
		failures: make(map[string]int),
		paused:   make(map[string]bool),
		jitter:   jitter,
	}
}

// urlStoredDue answers when a URL group's stored copy is next due (false if
// nothing usable is stored or if the source changed).
type urlStoredDue func(g groupConfig) (time.Time, bool)

// dnsStoredExpiry answers when a DNS unit's stored answer stops being valid.
type dnsStoredExpiry func(key dnsNameKey) (time.Time, bool)

// rirStoredDue answers when a shared RIR registry's stored file is next due.
type rirStoredDue func(registry string, spec rirSourceSpec) (time.Time, bool)

// clearDue clears cached due times so a subsequent resetWithRIR computes every
// initial due time freshly from loaded persistent state on startup.
func (s *schedule) clearDue() {
	s.mu.Lock()
	clear(s.due)
	s.mu.Unlock()
}

// reset rebuilds the schedule for cfg without RIR stored-due lookup.
func (s *schedule) reset(cfg ownerConfig, urlDue urlStoredDue, dnsExp dnsStoredExpiry, now time.Time) { //nolint:unparam // urlDue parameter kept for test parity with resetWithRIR
	s.resetWithRIR(cfg, urlDue, dnsExp, nil, now)
}

// resetWithRIR rebuilds the schedule for cfg. Existing due times are kept when
// the group's or registry's source identity did not change; paused (cleared)
// groups are omitted until resumeGroup is called by explicit update.
func (s *schedule) resetWithRIR(cfg ownerConfig, urlDue urlStoredDue, dnsExp dnsStoredExpiry, rirDue rirStoredDue, now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()

	fresh := make(map[schedUnit]time.Time)
	activeGroups := make(map[string]bool, len(cfg.groups))
	hasActiveCountry := false
	for i := range cfg.groups {
		g := cfg.groups[i]
		activeGroups[g.Name] = true
		if s.paused[g.Name] {
			continue
		}
		switch g.Source.Kind {
		case sourceKindURL:
			if g.SourceErr != nil {
				continue
			}
			u := urlUnit(g.Name)
			if when, ok := s.due[u]; ok {
				fresh[u] = when
				continue
			}
			fresh[u] = startURLDue(g, cfg, urlDue, now)
		case sourceKindDNS:
			for _, name := range g.DNSNames {
				for _, fam := range dnsFamilies {
					key := dnsNameKey{group: g.Name, name: name, family: fam}
					u := dnsSchedUnit(key)
					if when, ok := s.due[u]; ok {
						fresh[u] = when
						continue
					}
					fresh[u] = startDNSDue(dnsExp, key, now)
				}
			}
		case sourceKindCountry:
			hasActiveCountry = true
		}
	}
	if hasActiveCountry && cfg.allRIRSourcesUsable() {
		for _, reg := range irr.RegistryTokens() {
			u := rirSchedUnit(reg)
			if when, ok := s.due[u]; ok {
				fresh[u] = when
				continue
			}
			fresh[u] = startRIRDue(reg, cfg.rirSources[reg], cfg, rirDue, now)
		}
	}
	for name := range s.failures {
		if len(name) > 4 && name[:4] == "rir:" {
			if !hasActiveCountry {
				delete(s.failures, name)
			}
			continue
		}
		if !activeGroups[name] {
			delete(s.failures, name)
		}
	}
	for name := range s.paused {
		if !activeGroups[name] {
			delete(s.paused, name)
		}
	}
	s.due = fresh
}

func startRIRDue(reg string, spec rirSourceSpec, cfg ownerConfig, rirDue rirStoredDue, now time.Time) time.Time {
	if rirDue == nil {
		return now
	}
	when, ok := rirDue(reg, spec)
	if !ok {
		return now
	}
	if !when.After(now) {
		return now
	}
	ceiling := now.Add(cfg.effectiveCountryRefresh())
	if when.After(ceiling) {
		return ceiling
	}
	return when
}

func startURLDue(g groupConfig, cfg ownerConfig, urlDue urlStoredDue, now time.Time) time.Time {
	if urlDue == nil {
		return now
	}
	when, ok := urlDue(g)
	if !ok {
		return now
	}
	if !when.After(now) {
		return now
	}
	ceiling := now.Add(cfg.effectiveRefresh(g))
	if when.After(ceiling) {
		return ceiling
	}
	return when
}

// startDNSDue returns the stored expiry if still ahead (clamped to 24h), or
// now when missing or expired (RFC 1035 Section 3.2.1).
func startDNSDue(stored dnsStoredExpiry, key dnsNameKey, now time.Time) time.Time {
	if stored == nil {
		return now
	}
	expiresAt, ok := stored(key)
	if !ok {
		return now
	}
	// RFC 1035 Section 3.2.1: "a 32 bit signed integer that specifies the time
	// interval that the resource record may be cached before the source of the
	// information should again be consulted."
	if !expiresAt.After(now) {
		return now
	}
	ceiling := now.Add(maxDNSRefreshInterval)
	if expiresAt.After(ceiling) {
		return ceiling
	}
	return expiresAt
}

// armURLSuccess resets the consecutive failure counter for group and schedules
// the next refresh at now + refreshInterval.
func (s *schedule) armURLSuccess(group string, refreshInterval time.Duration, now time.Time) time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.failures, group)
	if s.paused[group] {
		return time.Time{}
	}
	due := now.Add(refreshInterval)
	s.due[urlUnit(group)] = due
	return due
}

// armURLFailure increments consecutiveFailures for group and schedules the next
// attempt using exponential backoff with +-20% jitter, capped at refreshInterval.
func (s *schedule) armURLFailure(group string, retryInterval, refreshInterval time.Duration, now time.Time) time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.failures[group]++
	failures := s.failures[group]
	if s.paused[group] {
		return time.Time{}
	}
	delay := computeRetryDelay(retryInterval, refreshInterval, failures, s.jitter())
	due := now.Add(delay)
	s.due[urlUnit(group)] = due
	return due
}

// computeRetryDelay computes retryInterval * 2^(failures-1), capped at
// refreshInterval, with +-20% jitter (jitterSample in [-1, 1]) and never
// exceeding refreshInterval.
func computeRetryDelay(retryInterval, refreshInterval time.Duration, failures int, jitterSample float64) time.Duration {
	if retryInterval <= 0 {
		retryInterval = time.Duration(defaultRetryInterval) * time.Second
	}
	if refreshInterval <= 0 {
		refreshInterval = time.Duration(defaultRefreshInterval) * time.Second
	}
	if failures < 1 {
		failures = 1
	}
	base := retryInterval
	for i := 1; i < failures; i++ {
		if base >= refreshInterval {
			base = refreshInterval
			break
		}
		if base > refreshInterval/2 {
			base = refreshInterval
			break
		}
		base *= 2
	}
	if base > refreshInterval {
		base = refreshInterval
	}
	if jitterSample < -1 {
		jitterSample = -1
	}
	if jitterSample > 1 {
		jitterSample = 1
	}
	delta := time.Duration(float64(base) * retryJitterFraction * jitterSample)
	delay := max(base+delta, time.Second)
	delay = min(delay, refreshInterval)
	return delay
}

// armDNS schedules one DNS unit using max(ttl, floor), capped at 24h.
func (s *schedule) armDNS(key dnsNameKey, ttl, floor uint32, now time.Time) time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	interval := dnsRefreshInterval(ttl, floor)
	due := now.Add(interval)
	if !s.paused[key.group] {
		s.due[dnsSchedUnit(key)] = due
	}
	return due
}

// armRIRSuccess resets the consecutive failure counter for registry and
// schedules its next refresh at now + refreshInterval.
func (s *schedule) armRIRSuccess(registry string, refreshInterval time.Duration, now time.Time) time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.failures, "rir:"+registry)
	due := now.Add(refreshInterval)
	s.due[rirSchedUnit(registry)] = due
	return due
}

// armRIRFailure increments consecutiveFailures for registry and schedules the
// next retry using exponential backoff with +-20% jitter, capped at refreshInterval.
func (s *schedule) armRIRFailure(registry string, retryInterval, refreshInterval time.Duration, now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := "rir:" + registry
	s.failures[key]++
	failures := s.failures[key]
	delay := computeRetryDelay(retryInterval, refreshInterval, failures, s.jitter())
	s.due[rirSchedUnit(registry)] = now.Add(delay)
}

// dropRIR removes due and failure state for one registry (called when its
// configured delegation-source changes).
func (s *schedule) dropRIR(registry string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.failures, "rir:"+registry)
	delete(s.due, rirSchedUnit(registry))
}

// nextAttemptForCountry returns the earliest scheduled due instant across all
// shared RIR units, or zero time when none is scheduled.
func (s *schedule) nextAttemptForCountry() time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	var earliest time.Time
	for u, when := range s.due {
		if u.kind != schedKindRIR {
			continue
		}
		if earliest.IsZero() || when.Before(earliest) {
			earliest = when
		}
	}
	return earliest
}

func dnsRefreshInterval(ttl, floor uint32) time.Duration {
	if floor == 0 {
		floor = defaultTTLFloor
	}
	interval := time.Duration(max(ttl, floor)) * time.Second
	if interval > maxDNSRefreshInterval {
		return maxDNSRefreshInterval
	}
	return interval
}

// pauseGroup suspends automatic polling for group (called on clear or when a
// durable clear tombstone is loaded at start).
func (s *schedule) pauseGroup(group string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.paused[group] = true
	delete(s.failures, group)
	for u := range s.due {
		if u.group == group {
			delete(s.due, u)
		}
	}
}

// resumeGroup lifts a clear pause for group (called on explicit update).
func (s *schedule) resumeGroup(group string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.paused, group)
	delete(s.failures, group)
}

// isPaused reports whether group is paused by a durable clear tombstone.
func (s *schedule) isPaused(group string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.paused[group]
}

// dropGroup removes all due entries and failure counts for group (e.g. when its
// source changed so it will be re-armed fresh on reset).
func (s *schedule) dropGroup(group string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.failures, group)
	for u := range s.due {
		if u.group == group {
			delete(s.due, u)
		}
	}
}

// nextAttemptForGroup returns the earliest scheduled due instant for group, or
// zero time when paused or unscheduled.
func (s *schedule) nextAttemptForGroup(group string) time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	var earliest time.Time
	for u, when := range s.due {
		if u.group != group {
			continue
		}
		if earliest.IsZero() || when.Before(earliest) {
			earliest = when
		}
	}
	return earliest
}

// nextDue returns the earliest due unit across all active groups.
func (s *schedule) nextDue() (schedUnit, time.Time, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var (
		best  schedUnit
		when  time.Time
		found bool
	)
	for u, due := range s.due {
		if !found || due.Before(when) || (due.Equal(when) && lessSchedUnit(u, best)) {
			best, when, found = u, due, true
		}
	}
	return best, when, found
}

func lessSchedUnit(a, b schedUnit) bool {
	if a.group != b.group {
		return a.group < b.group
	}
	if a.kind != b.kind {
		return a.kind < b.kind
	}
	if a.name != b.name {
		return a.name < b.name
	}
	return a.family.label < b.family.label
}
