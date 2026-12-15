// Design: docs/architecture/address-group-owner.md -- unit tests for moved DNS member source behaviors

package addressgroup

import (
	"context"
	"errors"
	"net/netip"
	"slices"
	"sync"
	"testing"
	"time"

	mdns "github.com/miekg/dns"

	"github.com/ze-software/ze/internal/component/resolve/dns"
	"github.com/ze-software/ze/internal/core/policygroup"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// TestDNSSourceBehaviorsPreserved verifies every behavior moved from the
// retired firewall-domain plugin: per-(group, name, family) TTL schedule,
// ttl-floor enforcement, 64-address cap per name/family, authoritative NXDOMAIN
// emptying only that name, non-authoritative/transport errors keeping last
// answer and stamping FailingSince once, start asking only expired answers,
// enforceableLocked, complete negative publishing RawFamilies == 0, and
// transitioning from empty to positive.
//
// VALIDATES: AC-10 complete parity with firewall-domain semantics under the
// unified address-group owner.
// PREVENTS: regressions in DNS caching, ttl-floor, NXDOMAIN isolation, failure
// retention, or empty-dataset invert semantics.
func TestDNSSourceBehaviorsPreserved(t *testing.T) {
	ctx := context.Background()
	st := newMemStateStore()
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)

	// 1. 64-address cap per name and family.
	many := make([]string, 70)
	for i := range many {
		var tb textbuf.Buffer
		many[i] = tb.Str("192.0.2.").Int(int64(i + 1)).String()
	}
	capped, truncated := addressesFromRecords(many, familyV4)
	if len(capped) != maxAddressesPerName {
		t.Fatalf("len(capped) = %d, want %d", len(capped), maxAddressesPerName)
	}
	if !truncated {
		t.Error("expected truncated=true when 70 addresses exceed cap 64")
	}

	// 2. TTL floor and 24h ceiling on DNS schedule.
	if got := dnsRefreshInterval(0, 60); got != 60*time.Second {
		t.Errorf("ttl=0 floor=60 -> %v, want 60s", got)
	}
	if got := dnsRefreshInterval(10, 120); got != 120*time.Second {
		t.Errorf("ttl=10 floor=120 -> %v, want 120s", got)
	}
	if got := dnsRefreshInterval(200000, 60); got != maxDNSRefreshInterval {
		t.Errorf("ttl=200000 -> %v, want %v", got, maxDNSRefreshInterval)
	}

	// 3. Complete negative result -> enforceable with empty raw dataset and RawFamilies == 0.
	g := groupConfig{
		Name: "cdn",
		Source: policygroup.SourceIdentity{
			Kind:     sourceKindDNS,
			DNSNames: []string{"a.example.net", "b.example.net"},
		},
		DNSNames: []string{"a.example.net", "b.example.net"},
		TTLFloor: 60,
	}

	responses := map[string]struct {
		recs   []string
		ttl    uint32
		status string
		err    error
	}{
		"a.example.net/ipv4": {status: dns.StatusNameError.String(), ttl: 120},
		"a.example.net/ipv6": {status: dns.StatusNameError.String(), ttl: 120},
		"b.example.net/ipv4": {status: dns.StatusNameError.String(), ttl: 120},
		"b.example.net/ipv6": {status: dns.StatusNameError.String(), ttl: 120},
	}

	resolveFn := func(_ context.Context, name string, qtype uint16) ([]string, uint32, string, error) {
		fam := "ipv4"
		if qtype == mdns.TypeAAAA {
			fam = "ipv6"
		}
		r := responses[name+"/"+fam]
		return r.recs, r.ttl, r.status, r.err
	}

	notices := &memNoticeSink{}
	o := newOwner(st, notices, resolveFn, nil, nil)
	o.clock = func() time.Time { return now }
	o.cfg = ownerConfig{systemRefresh: defaultRefreshInterval, systemRetry: defaultRetryInterval, groups: []groupConfig{g}}
	o.rearmSchedule()

	if o.dns.enforceable(g) {
		t.Fatal("expected group to be unenforceable before any answer is recorded")
	}

	// Resolve all 4 units as NXDOMAIN.
	for _, name := range g.DNSNames {
		for _, fam := range dnsFamilies {
			if _, err := o.refreshDNSUnit(ctx, g, dnsNameKey{group: g.Name, name: name, family: fam}); err != nil {
				t.Fatalf("refreshDNSUnit(%s, %s) failed: %v", name, fam.label, err)
			}
		}
	}

	if !o.dns.enforceable(g) {
		t.Fatal("expected complete negative group to be enforceable")
	}
	ds, ok := o.datasets[g.Name]
	if !ok {
		t.Fatal("expected dataset to be published for complete negative DNS group")
	}
	if ds.RawFamilies() != 0 || len(ds.IPv4()) != 0 || len(ds.IPv6()) != 0 {
		t.Errorf("complete negative dataset = (rawFamilies=%d, v4=%d, v6=%d), want (0, 0, 0)",
			ds.RawFamilies(), len(ds.IPv4()), len(ds.IPv6()))
	}

	// 4. Transition from empty to positive on both names.
	now = now.Add(time.Minute)
	responses["a.example.net/ipv4"] = struct {
		recs   []string
		ttl    uint32
		status string
		err    error
	}{recs: []string{"192.0.2.1"}, ttl: 300, status: dns.StatusSuccess.String()}
	responses["b.example.net/ipv4"] = struct {
		recs   []string
		ttl    uint32
		status string
		err    error
	}{recs: []string{"192.0.2.2"}, ttl: 600, status: dns.StatusSuccess.String()}

	if _, err := o.refreshDNSUnit(ctx, g, dnsNameKey{group: g.Name, name: "a.example.net", family: familyV4}); err != nil {
		t.Fatalf("a positive refresh: %v", err)
	}
	if _, err := o.refreshDNSUnit(ctx, g, dnsNameKey{group: g.Name, name: "b.example.net", family: familyV4}); err != nil {
		t.Fatalf("b positive refresh: %v", err)
	}
	ds = o.datasets[g.Name]
	if ds.RawFamilies() != policygroup.FamilyBitIPv4 {
		t.Errorf("RawFamilies = %d, want FamilyBitIPv4", ds.RawFamilies())
	}
	if len(ds.IPv4()) != 2 {
		t.Fatalf("v4 count = %d, want 2 (%v)", len(ds.IPv4()), ds.IPv4())
	}

	// 5. Confirming answer renews ExpiresAt keeping ResolvedAt unchanged.
	beforeEntry, _ := o.dns.get(dnsNameKey{group: g.Name, name: "a.example.net", family: familyV4})
	now = now.Add(2 * time.Minute)
	if _, err := o.refreshDNSUnit(ctx, g, dnsNameKey{group: g.Name, name: "a.example.net", family: familyV4}); err != nil {
		t.Fatalf("confirming refresh: %v", err)
	}
	afterEntry, _ := o.dns.get(dnsNameKey{group: g.Name, name: "a.example.net", family: familyV4})
	if !afterEntry.ResolvedAt.Equal(beforeEntry.ResolvedAt) {
		t.Errorf("confirming answer changed ResolvedAt: %v -> %v", beforeEntry.ResolvedAt, afterEntry.ResolvedAt)
	}
	if !afterEntry.ExpiresAt.After(beforeEntry.ExpiresAt) {
		t.Errorf("confirming answer did not extend ExpiresAt: %v -> %v", beforeEntry.ExpiresAt, afterEntry.ExpiresAt)
	}

	// 6. Non-authoritative / transport failure keeps last answer and stamps FailingSince once.
	failAt := now.Add(time.Minute)
	now = failAt
	responses["a.example.net/ipv4"] = struct {
		recs   []string
		ttl    uint32
		status string
		err    error
	}{status: dns.StatusServerFailure.String(), err: errors.New("upstream SERVFAIL")}

	_, _ = o.refreshDNSUnit(ctx, g, dnsNameKey{group: g.Name, name: "a.example.net", family: familyV4})
	failedEntry, _ := o.dns.get(dnsNameKey{group: g.Name, name: "a.example.net", family: familyV4})
	if len(failedEntry.Addresses) != 1 || failedEntry.Addresses[0] != "192.0.2.1" {
		t.Errorf("failed refresh dropped last-good address: %v", failedEntry.Addresses)
	}
	if !failedEntry.FailingSince.Equal(failAt.UTC().Truncate(time.Second)) {
		t.Errorf("FailingSince = %v, want %v", failedEntry.FailingSince, failAt.UTC().Truncate(time.Second))
	}
	// Second failure keeps original FailingSince.
	now = now.Add(2 * time.Minute)
	_, _ = o.refreshDNSUnit(ctx, g, dnsNameKey{group: g.Name, name: "a.example.net", family: familyV4})
	failedAgain, _ := o.dns.get(dnsNameKey{group: g.Name, name: "a.example.net", family: familyV4})
	if !failedAgain.FailingSince.Equal(failedEntry.FailingSince) {
		t.Errorf("second failure overwrote FailingSince: %v -> %v", failedEntry.FailingSince, failedAgain.FailingSince)
	}

	// 7. Authoritative NXDOMAIN empties ONLY a.example.net, leaving b.example.net intact.
	now = now.Add(time.Minute)
	responses["a.example.net/ipv4"] = struct {
		recs   []string
		ttl    uint32
		status string
		err    error
	}{status: dns.StatusNameError.String(), ttl: 120}

	if _, err := o.refreshDNSUnit(ctx, g, dnsNameKey{group: g.Name, name: "a.example.net", family: familyV4}); err != nil {
		t.Fatalf("a NXDOMAIN refresh: %v", err)
	}
	ds = o.datasets[g.Name]
	wantRemaining := []netip.Prefix{netip.MustParsePrefix("192.0.2.2/32")}
	if len(ds.IPv4()) != 1 || ds.IPv4()[0] != wantRemaining[0] {
		t.Errorf("after a NXDOMAIN, v4 = %v, want %v", ds.IPv4(), wantRemaining)
	}

	// 8. Start asks only for expired or missing answers (fresh unit keeps future ExpiresAt).
	restarted := newOwner(st, notices, resolveFn, nil, nil)
	restarted.clock = func() time.Time { return now }
	restarted.cfg = o.cfg
	restarted.loadStored(ctx)
	bKey := dnsNameKey{group: g.Name, name: "b.example.net", family: familyV4}
	bExp, ok := restarted.dns.expiry(bKey)
	if !ok || !bExp.After(now) {
		t.Fatalf("restarted b.example.net/ipv4 expiry = (%v, %v), want future after %v", bExp, ok, now)
	}
	restarted.sched.mu.Lock()
	bDue := restarted.sched.due[dnsSchedUnit(bKey)]
	restarted.sched.mu.Unlock()
	if !bDue.Equal(bExp) {
		t.Errorf("restarted schedule due for unexpired unit = %v, want stored ExpiresAt %v", bDue, bExp)
	}
}

func testSingleDNSGroup(names ...string) groupConfig {
	return groupConfig{
		Name: "cdn",
		Source: policygroup.SourceIdentity{
			Kind:     sourceKindDNS,
			DNSNames: names,
		},
		DNSNames: names,
		TTLFloor: 60,
	}
}

// TestFailureIsMarkedOnceAndClearedOnRecovery proves a non-authoritative
// SERVFAIL with nil transport error keeps last-good addresses, stamps
// FailingSince once with Status "SERVFAIL", and clears FailingSince on recovery.
//
// VALIDATES: single-stamp outage tracking and recovery clearing in refreshDNSUnit.
// PREVENTS: overwriting FailingSince on repeated outages or leaving stale outage
// markers after DNS recovers.
func TestFailureIsMarkedOnceAndClearedOnRecovery(t *testing.T) {
	ctx := context.Background()
	st := newMemStateStore()
	notices := &memNoticeSink{}
	t0 := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	now := t0

	status := dns.StatusSuccess.String()
	recs := []string{"192.0.2.1"}
	resolveFn := func(_ context.Context, _ string, _ uint16) ([]string, uint32, string, error) {
		return recs, 300, status, nil
	}

	g := testSingleDNSGroup("a.invalid")
	key := dnsNameKey{group: g.Name, name: "a.invalid", family: familyV4}
	o := newOwner(st, notices, resolveFn, nil, nil)
	o.clock = func() time.Time { return now }
	o.cfg = ownerConfig{systemRefresh: defaultRefreshInterval, systemRetry: defaultRetryInterval, groups: []groupConfig{g}}

	if _, err := o.refreshDNSUnit(ctx, g, key); err != nil {
		t.Fatalf("initial resolve failed: %v", err)
	}

	// First SERVFAIL with resolveErr == nil stamps FailingSince and Status == "SERVFAIL".
	t1 := t0.Add(time.Minute)
	now = t1
	status = dns.StatusServerFailure.String()
	recs = nil
	if _, err := o.refreshDNSUnit(ctx, g, key); err == nil {
		t.Fatal("expected error on SERVFAIL")
	}
	entry1, ok := o.dns.get(key)
	if !ok {
		t.Fatal("expected cached entry after SERVFAIL")
	}
	if !slices.Equal(entry1.Addresses, []string{"192.0.2.1"}) {
		t.Errorf("addresses after SERVFAIL = %v, want [192.0.2.1]", entry1.Addresses)
	}
	if !entry1.FailingSince.Equal(t1) {
		t.Errorf("FailingSince = %v, want %v", entry1.FailingSince, t1)
	}
	if entry1.Status != dns.StatusServerFailure.String() {
		t.Errorf("Status = %q, want SERVFAIL", entry1.Status)
	}

	// Second SERVFAIL keeps the original FailingSince timestamp.
	now = t0.Add(3 * time.Minute)
	if _, err := o.refreshDNSUnit(ctx, g, key); err == nil {
		t.Fatal("expected error on second SERVFAIL")
	}
	entry2, _ := o.dns.get(key)
	if !entry2.FailingSince.Equal(t1) {
		t.Errorf("second SERVFAIL overwrote FailingSince: got %v, want %v", entry2.FailingSince, t1)
	}

	// Recovery clears FailingSince and restores Status == "NOERROR".
	now = t0.Add(5 * time.Minute)
	status = dns.StatusSuccess.String()
	recs = []string{"192.0.2.1"}
	if _, err := o.refreshDNSUnit(ctx, g, key); err != nil {
		t.Fatalf("recovery resolve failed: %v", err)
	}
	recovered, _ := o.dns.get(key)
	if !recovered.FailingSince.IsZero() {
		t.Errorf("FailingSince after recovery = %v, want zero", recovered.FailingSince)
	}
	if recovered.Status != dns.StatusSuccess.String() {
		t.Errorf("Status after recovery = %q, want NOERROR", recovered.Status)
	}
}

// TestClassifyRcodeServfailKeepsLastGood proves a non-authoritative SERVFAIL
// reply with nil transport error returns an error and retains the last-good
// DNS entry and published dataset.
//
// VALIDATES: SERVFAIL classification in refreshDNSUnit.
// PREVENTS: emptying an enforced address group during an upstream SERVFAIL.
func TestClassifyRcodeServfailKeepsLastGood(t *testing.T) {
	ctx := context.Background()
	st := newMemStateStore()
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)

	status := dns.StatusSuccess.String()
	recs := []string{"192.0.2.1"}
	resolveFn := func(_ context.Context, _ string, _ uint16) ([]string, uint32, string, error) {
		return recs, 300, status, nil
	}

	g := testSingleDNSGroup("a.invalid")
	key := dnsNameKey{group: g.Name, name: "a.invalid", family: familyV4}
	o := newOwner(st, &memNoticeSink{}, resolveFn, nil, nil)
	o.clock = func() time.Time { return now }
	o.cfg = ownerConfig{systemRefresh: defaultRefreshInterval, systemRetry: defaultRetryInterval, groups: []groupConfig{g}}

	if _, err := o.refreshDNSUnit(ctx, g, key); err != nil {
		t.Fatalf("initial resolve failed: %v", err)
	}

	status = dns.StatusServerFailure.String()
	recs = nil
	changed, err := o.refreshDNSUnit(ctx, g, key)
	if err == nil || changed {
		t.Fatalf("SERVFAIL refresh = (%v, %v), want (false, error)", changed, err)
	}
	entry, _ := o.dns.get(key)
	if !slices.Equal(entry.Addresses, []string{"192.0.2.1"}) {
		t.Errorf("last-good addresses = %v, want [192.0.2.1]", entry.Addresses)
	}
	if entry.Status != dns.StatusServerFailure.String() {
		t.Errorf("status = %q, want SERVFAIL", entry.Status)
	}
	ds := o.datasets[g.Name]
	if !slices.Equal(ds.IPv4(), []netip.Prefix{netip.MustParsePrefix("192.0.2.1/32")}) {
		t.Errorf("dataset IPv4 = %v, want [192.0.2.1/32]", ds.IPv4())
	}
}

// TestClassifyRcodeRefusedKeepsLastGood proves a non-authoritative REFUSED
// reply with nil transport error returns an error and retains the last-good
// DNS entry and published dataset.
//
// VALIDATES: REFUSED classification in refreshDNSUnit.
// PREVENTS: dropping cached addresses when an upstream resolver answers REFUSED.
func TestClassifyRcodeRefusedKeepsLastGood(t *testing.T) {
	ctx := context.Background()
	st := newMemStateStore()
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)

	status := dns.StatusSuccess.String()
	recs := []string{"192.0.2.1"}
	resolveFn := func(_ context.Context, _ string, _ uint16) ([]string, uint32, string, error) {
		return recs, 300, status, nil
	}

	g := testSingleDNSGroup("a.invalid")
	key := dnsNameKey{group: g.Name, name: "a.invalid", family: familyV4}
	o := newOwner(st, &memNoticeSink{}, resolveFn, nil, nil)
	o.clock = func() time.Time { return now }
	o.cfg = ownerConfig{systemRefresh: defaultRefreshInterval, systemRetry: defaultRetryInterval, groups: []groupConfig{g}}

	if _, err := o.refreshDNSUnit(ctx, g, key); err != nil {
		t.Fatalf("initial resolve failed: %v", err)
	}

	status = dns.StatusRefused.String()
	recs = nil
	changed, err := o.refreshDNSUnit(ctx, g, key)
	if err == nil || changed {
		t.Fatalf("REFUSED refresh = (%v, %v), want (false, error)", changed, err)
	}
	entry, _ := o.dns.get(key)
	if !slices.Equal(entry.Addresses, []string{"192.0.2.1"}) {
		t.Errorf("last-good addresses = %v, want [192.0.2.1]", entry.Addresses)
	}
	if entry.Status != dns.StatusRefused.String() {
		t.Errorf("status = %q, want REFUSED", entry.Status)
	}
	ds := o.datasets[g.Name]
	if !slices.Equal(ds.IPv4(), []netip.Prefix{netip.MustParsePrefix("192.0.2.1/32")}) {
		t.Errorf("dataset IPv4 = %v, want [192.0.2.1/32]", ds.IPv4())
	}
}

// TestClassifyUnknownStatusKeepsLastGood proves an unrecognized DNS status
// string with nil transport error fails closed and keeps the last-good answer.
//
// VALIDATES: refuse-by-default classification for unknown resolver status strings.
// PREVENTS: treating an unknown status as authoritative NOERROR or NXDOMAIN.
func TestClassifyUnknownStatusKeepsLastGood(t *testing.T) {
	ctx := context.Background()
	st := newMemStateStore()
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)

	status := dns.StatusSuccess.String()
	recs := []string{"192.0.2.1"}
	resolveFn := func(_ context.Context, _ string, _ uint16) ([]string, uint32, string, error) {
		return recs, 300, status, nil
	}

	g := testSingleDNSGroup("a.invalid")
	key := dnsNameKey{group: g.Name, name: "a.invalid", family: familyV4}
	o := newOwner(st, &memNoticeSink{}, resolveFn, nil, nil)
	o.clock = func() time.Time { return now }
	o.cfg = ownerConfig{systemRefresh: defaultRefreshInterval, systemRetry: defaultRetryInterval, groups: []groupConfig{g}}

	if _, err := o.refreshDNSUnit(ctx, g, key); err != nil {
		t.Fatalf("initial resolve failed: %v", err)
	}

	status = "SOMETHING-NEW"
	recs = nil
	changed, err := o.refreshDNSUnit(ctx, g, key)
	if err == nil || changed {
		t.Fatalf("unknown status refresh = (%v, %v), want (false, error)", changed, err)
	}
	entry, _ := o.dns.get(key)
	if !slices.Equal(entry.Addresses, []string{"192.0.2.1"}) {
		t.Errorf("last-good addresses = %v, want [192.0.2.1]", entry.Addresses)
	}
	if entry.Status != savedOutageWithoutReply {
		t.Errorf("status = %q, want %q", entry.Status, savedOutageWithoutReply)
	}
	ds := o.datasets[g.Name]
	if !slices.Equal(ds.IPv4(), []netip.Prefix{netip.MustParsePrefix("192.0.2.1/32")}) {
		t.Errorf("dataset IPv4 = %v, want [192.0.2.1/32]", ds.IPv4())
	}
}

// TestRefreshChangedAddressesReprogramsAndLogsOnce verifies a DNS address
// change publishes a new dataset notice and appends exactly one changeRecord
// carrying Old, New, Name, Family, and Time.
//
// VALIDATES: dataset publication and change-log recording on DNS address move.
// PREVENTS: missing notices or incomplete provenance fields in change history.
func TestRefreshChangedAddressesReprogramsAndLogsOnce(t *testing.T) {
	ctx := context.Background()
	st := newMemStateStore()
	notices := &memNoticeSink{}
	t0 := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	now := t0

	recs := []string{"192.0.2.1"}
	resolveFn := func(_ context.Context, _ string, _ uint16) ([]string, uint32, string, error) {
		return recs, 300, dns.StatusSuccess.String(), nil
	}

	g := testSingleDNSGroup("a.invalid")
	key := dnsNameKey{group: g.Name, name: "a.invalid", family: familyV4}
	o := newOwner(st, notices, resolveFn, nil, nil)
	o.clock = func() time.Time { return now }
	o.cfg = ownerConfig{systemRefresh: defaultRefreshInterval, systemRetry: defaultRetryInterval, groups: []groupConfig{g}}

	if changed, err := o.refreshDNSUnit(ctx, g, key); err != nil || !changed {
		t.Fatalf("initial refresh = (%v, %v), want (true, nil)", changed, err)
	}
	noticesBefore := len(notices.notices)

	t1 := t0.Add(5 * time.Minute)
	now = t1
	recs = []string{"198.51.100.7"}
	changed, err := o.refreshDNSUnit(ctx, g, key)
	if err != nil || !changed {
		t.Fatalf("changed refresh = (%v, %v), want (true, nil)", changed, err)
	}
	if len(notices.notices) != noticesBefore+1 {
		t.Fatalf("notices count = %d, want %d", len(notices.notices), noticesBefore+1)
	}

	histRecs, err := o.history.records(ctx, g.Name, 0)
	if err != nil {
		t.Fatalf("history.records: %v", err)
	}
	if len(histRecs) != 2 {
		t.Fatalf("len(history) = %d, want 2", len(histRecs))
	}
	last := histRecs[1]
	if !slices.Equal(last.Old, []string{"192.0.2.1"}) {
		t.Errorf("Old = %v, want [192.0.2.1]", last.Old)
	}
	if !slices.Equal(last.New, []string{"198.51.100.7"}) {
		t.Errorf("New = %v, want [198.51.100.7]", last.New)
	}
	if last.Name != "a.invalid" || last.Family != familyV4.label {
		t.Errorf("Name/Family = (%q, %q), want (a.invalid, ipv4)", last.Name, last.Family)
	}
	if !last.Time.Equal(t1) {
		t.Errorf("Time = %v, want %v", last.Time, t1)
	}
}

// TestRefreshSameAddressesSkipsReprogramAndLog proves a confirming DNS refresh
// returning identical addresses returns changed=false, emits zero notices, and
// appends zero history entries.
//
// VALIDATES: steady-state DNS refresh deduplication.
// PREVENTS: churning firewall notices and change history on TTL renewals.
func TestRefreshSameAddressesSkipsReprogramAndLog(t *testing.T) {
	ctx := context.Background()
	st := newMemStateStore()
	notices := &memNoticeSink{}
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)

	resolveFn := func(_ context.Context, _ string, _ uint16) ([]string, uint32, string, error) {
		return []string{"192.0.2.1"}, 300, dns.StatusSuccess.String(), nil
	}

	g := testSingleDNSGroup("a.invalid")
	key := dnsNameKey{group: g.Name, name: "a.invalid", family: familyV4}
	o := newOwner(st, notices, resolveFn, nil, nil)
	o.clock = func() time.Time { return now }
	o.cfg = ownerConfig{systemRefresh: defaultRefreshInterval, systemRetry: defaultRetryInterval, groups: []groupConfig{g}}

	if _, err := o.refreshDNSUnit(ctx, g, key); err != nil {
		t.Fatalf("initial refresh: %v", err)
	}
	noticesBefore := len(notices.notices)
	histBefore, err := o.history.records(ctx, g.Name, 0)
	if err != nil {
		t.Fatalf("history.records before: %v", err)
	}

	now = now.Add(time.Minute)
	changed, err := o.refreshDNSUnit(ctx, g, key)
	if err != nil {
		t.Fatalf("confirming refresh failed: %v", err)
	}
	if changed {
		t.Error("expected changed=false for identical addresses")
	}
	if len(notices.notices) != noticesBefore {
		t.Errorf("notices emitted on confirming refresh: %d -> %d", noticesBefore, len(notices.notices))
	}
	histAfter, err := o.history.records(ctx, g.Name, 0)
	if err != nil {
		t.Fatalf("history.records after: %v", err)
	}
	if len(histAfter) != len(histBefore) {
		t.Errorf("history entries grew on confirming refresh: %d -> %d", len(histBefore), len(histAfter))
	}
}

// TestRefreshSameAddressesInADifferentOrderIsNotAChange proves round-robin DNS
// answer rotation produces changed=false, zero new notices, and zero new
// history entries.
//
// VALIDATES: canonical sorting in addressesFromRecords before comparison.
// PREVENTS: firewall reprogram storms against round-robin DNS servers.
func TestRefreshSameAddressesInADifferentOrderIsNotAChange(t *testing.T) {
	ctx := context.Background()
	st := newMemStateStore()
	notices := &memNoticeSink{}
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)

	recs := []string{"192.0.2.1", "192.0.2.2"}
	resolveFn := func(_ context.Context, _ string, _ uint16) ([]string, uint32, string, error) {
		return recs, 300, dns.StatusSuccess.String(), nil
	}

	g := testSingleDNSGroup("a.invalid")
	key := dnsNameKey{group: g.Name, name: "a.invalid", family: familyV4}
	o := newOwner(st, notices, resolveFn, nil, nil)
	o.clock = func() time.Time { return now }
	o.cfg = ownerConfig{systemRefresh: defaultRefreshInterval, systemRetry: defaultRetryInterval, groups: []groupConfig{g}}

	if _, err := o.refreshDNSUnit(ctx, g, key); err != nil {
		t.Fatalf("initial refresh: %v", err)
	}
	noticesBefore := len(notices.notices)
	histBefore, err := o.history.records(ctx, g.Name, 0)
	if err != nil {
		t.Fatalf("history.records before: %v", err)
	}

	now = now.Add(time.Minute)
	recs = []string{"192.0.2.2", "192.0.2.1"}
	changed, err := o.refreshDNSUnit(ctx, g, key)
	if err != nil {
		t.Fatalf("rotated refresh failed: %v", err)
	}
	if changed {
		t.Error("expected changed=false for rotated identical addresses")
	}
	if len(notices.notices) != noticesBefore {
		t.Errorf("notices emitted on rotated refresh: %d -> %d", noticesBefore, len(notices.notices))
	}
	histAfter, err := o.history.records(ctx, g.Name, 0)
	if err != nil {
		t.Fatalf("history.records after: %v", err)
	}
	if len(histAfter) != len(histBefore) {
		t.Errorf("history entries grew on rotated refresh: %d -> %d", len(histBefore), len(histAfter))
	}
}

// TestRefreshErrorStillRearmsTheSchedule proves a failing refreshDNSUnit still
// rearms the unit in o.sched strictly in the future so the worker does not spin.
//
// VALIDATES: retry rearming on DNS transport error and non-authoritative status.
// PREVENTS: tight spin loops or dropped units after a failed lookup.
func TestRefreshErrorStillRearmsTheSchedule(t *testing.T) {
	ctx := context.Background()
	st := newMemStateStore()
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)

	resolveFn := func(_ context.Context, _ string, _ uint16) ([]string, uint32, string, error) {
		return nil, 0, "", errors.New("resolver unreachable")
	}

	g := testSingleDNSGroup("a.invalid")
	key := dnsNameKey{group: g.Name, name: "a.invalid", family: familyV4}
	o := newOwner(st, &memNoticeSink{}, resolveFn, nil, nil)
	o.clock = func() time.Time { return now }
	o.cfg = ownerConfig{systemRefresh: defaultRefreshInterval, systemRetry: defaultRetryInterval, groups: []groupConfig{g}}

	if _, err := o.refreshDNSUnit(ctx, g, key); err == nil {
		t.Fatal("expected transport error from refreshDNSUnit")
	}

	o.sched.mu.Lock()
	due, scheduled := o.sched.due[dnsSchedUnit(key)]
	o.sched.mu.Unlock()
	if !scheduled {
		t.Fatal("failed DNS unit was not rearmed in schedule")
	}
	if !due.After(now) {
		t.Errorf("rearmed due = %v, want strictly after %v", due, now)
	}
}

// TestRefreshRejectsUnparseableRecords proves addressesFromRecords and
// refreshDNSUnit drop unparseable strings, CIDRs, blanks, and zoned IPs.
//
// VALIDATES: hostile DNS record sanitization in addressesFromRecords.
// PREVENTS: invalid IP strings or zoned link-local addresses entering the cache.
func TestRefreshRejectsUnparseableRecords(t *testing.T) {
	bad := []string{"not-an-address", "192.0.2.0/24", "", "fe80::1%eth0"}
	if got, _ := addressesFromRecords(bad, familyV4); len(got) != 0 {
		t.Errorf("addressesFromRecords(v4, bad) = %v, want empty", got)
	}
	if got, _ := addressesFromRecords(bad, familyV6); len(got) != 0 {
		t.Errorf("addressesFromRecords(v6, bad) = %v, want empty", got)
	}

	ctx := context.Background()
	st := newMemStateStore()
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	resolveFn := func(_ context.Context, _ string, _ uint16) ([]string, uint32, string, error) {
		return bad, 120, dns.StatusSuccess.String(), nil
	}

	g := testSingleDNSGroup("a.invalid")
	key := dnsNameKey{group: g.Name, name: "a.invalid", family: familyV4}
	o := newOwner(st, &memNoticeSink{}, resolveFn, nil, nil)
	o.clock = func() time.Time { return now }
	o.cfg = ownerConfig{systemRefresh: defaultRefreshInterval, systemRetry: defaultRetryInterval, groups: []groupConfig{g}}

	if _, err := o.refreshDNSUnit(ctx, g, key); err != nil {
		t.Fatalf("refreshDNSUnit failed: %v", err)
	}
	entry, ok := o.dns.get(key)
	if !ok {
		t.Fatal("expected stored DNS entry after authoritative answer")
	}
	if len(entry.Addresses) != 0 {
		t.Errorf("stored addresses = %v, want empty after rejecting all invalid records", entry.Addresses)
	}
}

// TestRefreshRejectsWrongFamilyRecords proves addressesFromRecords and
// refreshDNSUnit reject IPv6 addresses in TypeA replies and IPv4 addresses in
// TypeAAAA replies.
//
// VALIDATES: address family filtering on DNS answers.
// PREVENTS: cross-family address injection into IPv4 or IPv6 firewall sets.
func TestRefreshRejectsWrongFamilyRecords(t *testing.T) {
	if got, _ := addressesFromRecords([]string{"2001:db8::1"}, familyV4); len(got) != 0 {
		t.Errorf("IPv6 in A response = %v, want empty", got)
	}
	if got, _ := addressesFromRecords([]string{"192.0.2.1"}, familyV6); len(got) != 0 {
		t.Errorf("IPv4 in AAAA response = %v, want empty", got)
	}

	ctx := context.Background()
	st := newMemStateStore()
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	resolveFn := func(_ context.Context, _ string, qtype uint16) ([]string, uint32, string, error) {
		if qtype == mdns.TypeA {
			return []string{"2001:db8::1", "192.0.2.10"}, 120, dns.StatusSuccess.String(), nil
		}
		return []string{"192.0.2.10", "2001:db8::10"}, 120, dns.StatusSuccess.String(), nil
	}

	g := testSingleDNSGroup("a.invalid")
	o := newOwner(st, &memNoticeSink{}, resolveFn, nil, nil)
	o.clock = func() time.Time { return now }
	o.cfg = ownerConfig{systemRefresh: defaultRefreshInterval, systemRetry: defaultRetryInterval, groups: []groupConfig{g}}

	v4Key := dnsNameKey{group: g.Name, name: "a.invalid", family: familyV4}
	v6Key := dnsNameKey{group: g.Name, name: "a.invalid", family: familyV6}
	if _, err := o.refreshDNSUnit(ctx, g, v4Key); err != nil {
		t.Fatalf("v4 refresh failed: %v", err)
	}
	if _, err := o.refreshDNSUnit(ctx, g, v6Key); err != nil {
		t.Fatalf("v6 refresh failed: %v", err)
	}

	v4Entry, _ := o.dns.get(v4Key)
	if !slices.Equal(v4Entry.Addresses, []string{"192.0.2.10"}) {
		t.Errorf("v4 stored addresses = %v, want [192.0.2.10]", v4Entry.Addresses)
	}
	v6Entry, _ := o.dns.get(v6Key)
	if !slices.Equal(v6Entry.Addresses, []string{"2001:db8::10"}) {
		t.Errorf("v6 stored addresses = %v, want [2001:db8::10]", v6Entry.Addresses)
	}
}

// TestDomainGroupOnConfigureAfterRespawnPreservesChangeLogAndCache verifies a
// second owner started over the same stateIO retains both the cached DNS
// answers and prior change-log records alongside new post-respawn changes.
//
// VALIDATES: plugin respawn continuity for statestore DNS cache and history.
// PREVENTS: wiping change history or losing cached addresses across restarts.
func TestDomainGroupOnConfigureAfterRespawnPreservesChangeLogAndCache(t *testing.T) {
	ctx := context.Background()
	st := newMemStateStore()
	t0 := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)

	g := testSingleDNSGroup("a.invalid")
	key := dnsNameKey{group: g.Name, name: "a.invalid", family: familyV4}
	cfg := ownerConfig{systemRefresh: defaultRefreshInterval, systemRetry: defaultRetryInterval, groups: []groupConfig{g}}

	// First owner generation resolves 192.0.2.1.
	o1 := newOwner(st, &memNoticeSink{}, func(_ context.Context, _ string, _ uint16) ([]string, uint32, string, error) {
		return []string{"192.0.2.1"}, 300, dns.StatusSuccess.String(), nil
	}, nil, nil)
	o1.clock = func() time.Time { return t0 }
	o1.cfg = cfg
	if _, err := o1.refreshDNSUnit(ctx, g, key); err != nil {
		t.Fatalf("first generation resolve: %v", err)
	}

	// Second owner generation starts over the same stateIO.
	t1 := t0.Add(10 * time.Minute)
	o2 := newOwner(st, &memNoticeSink{}, func(_ context.Context, _ string, _ uint16) ([]string, uint32, string, error) {
		return []string{"198.51.100.2"}, 300, dns.StatusSuccess.String(), nil
	}, nil, nil)
	o2.clock = func() time.Time { return t1 }
	o2.enqueueConfig(cfg)
	o2.absorbPendingConfig(ctx)
	o2.loadStored(ctx)

	cached, ok := o2.dns.get(key)
	if !ok || !slices.Equal(cached.Addresses, []string{"192.0.2.1"}) {
		t.Fatalf("respawned cache = (%+v, %v), want [192.0.2.1]", cached, ok)
	}

	if _, err := o2.refreshDNSUnit(ctx, g, key); err != nil {
		t.Fatalf("second generation resolve: %v", err)
	}

	histRecs, err := o2.history.records(ctx, g.Name, 0)
	if err != nil {
		t.Fatalf("history.records after respawn: %v", err)
	}
	if len(histRecs) != 2 {
		t.Fatalf("len(history) after respawn = %d, want 2 (%+v)", len(histRecs), histRecs)
	}
	if !slices.Equal(histRecs[0].Old, []string{}) || !slices.Equal(histRecs[0].New, []string{"192.0.2.1"}) {
		t.Errorf("pre-respawn record = (old=%v, new=%v), want ([], [192.0.2.1])", histRecs[0].Old, histRecs[0].New)
	}
	if !slices.Equal(histRecs[1].Old, []string{"192.0.2.1"}) || !slices.Equal(histRecs[1].New, []string{"198.51.100.2"}) {
		t.Errorf("post-respawn record = (old=%v, new=%v), want ([192.0.2.1], [198.51.100.2])", histRecs[1].Old, histRecs[1].New)
	}
}

// TestRefreshGroupNowAsksBothFamiliesOfEveryName verifies refreshGroupNow
// queries both TypeA and TypeAAAA for every configured name and aggregates all
// resolved addresses into the group's stored dataset.
//
// VALIDATES: full multi-name, dual-family sweep in refreshGroupNow.
// PREVENTS: skipping IPv6 or dropping names past the first entry.
func TestRefreshGroupNowAsksBothFamiliesOfEveryName(t *testing.T) {
	ctx := context.Background()
	st := newMemStateStore()
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)

	type queryKey struct {
		name  string
		qtype uint16
	}
	asked := make(map[queryKey]int)
	answers := map[queryKey][]string{
		{name: "a.invalid", qtype: mdns.TypeA}:    {"192.0.2.1"},
		{name: "a.invalid", qtype: mdns.TypeAAAA}: {"2001:db8::1"},
		{name: "b.invalid", qtype: mdns.TypeA}:    {"192.0.2.2"},
		{name: "b.invalid", qtype: mdns.TypeAAAA}: {"2001:db8::2"},
	}

	resolveFn := func(_ context.Context, name string, qtype uint16) ([]string, uint32, string, error) {
		k := queryKey{name: name, qtype: qtype}
		asked[k]++
		return answers[k], 300, dns.StatusSuccess.String(), nil
	}

	g := testSingleDNSGroup("a.invalid", "b.invalid")
	o := newOwner(st, &memNoticeSink{}, resolveFn, nil, nil)
	o.clock = func() time.Time { return now }
	o.cfg = ownerConfig{systemRefresh: defaultRefreshInterval, systemRetry: defaultRetryInterval, groups: []groupConfig{g}}

	changed, err := o.refreshGroupNow(ctx, "cdn")
	if err != nil {
		t.Fatalf("refreshGroupNow failed: %v", err)
	}
	if changed != 4 {
		t.Errorf("changed = %d, want 4", changed)
	}
	for k := range answers {
		if asked[k] != 1 {
			t.Errorf("query count for %+v = %d, want 1", k, asked[k])
		}
	}

	ds := o.datasets["cdn"]
	wantV4 := []netip.Prefix{netip.MustParsePrefix("192.0.2.1/32"), netip.MustParsePrefix("192.0.2.2/32")}
	wantV6 := []netip.Prefix{netip.MustParsePrefix("2001:db8::1/128"), netip.MustParsePrefix("2001:db8::2/128")}
	if !slices.Equal(ds.IPv4(), wantV4) {
		t.Errorf("aggregated IPv4 = %v, want %v", ds.IPv4(), wantV4)
	}
	if !slices.Equal(ds.IPv6(), wantV6) {
		t.Errorf("aggregated IPv6 = %v, want %v", ds.IPv6(), wantV6)
	}
}

// TestRefreshGroupNowKeepsGoingAfterAFailure proves refreshGroupNow continues
// resolving remaining names when the first name fails instead of aborting early.
//
// VALIDATES: best-effort multi-name refresh continuation in refreshGroupNow.
// PREVENTS: one failing DNS name starving healthy sibling names in the group.
func TestRefreshGroupNowKeepsGoingAfterAFailure(t *testing.T) {
	ctx := context.Background()
	st := newMemStateStore()
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)

	errFirst := errors.New("a.invalid lookup failed")
	bQueried := 0
	resolveFn := func(_ context.Context, name string, qtype uint16) ([]string, uint32, string, error) {
		if name == "a.invalid" {
			return nil, 0, "", errFirst
		}
		bQueried++
		if qtype == mdns.TypeA {
			return []string{"192.0.2.20"}, 300, dns.StatusSuccess.String(), nil
		}
		return []string{"2001:db8::20"}, 300, dns.StatusSuccess.String(), nil
	}

	g := testSingleDNSGroup("a.invalid", "b.invalid")
	o := newOwner(st, &memNoticeSink{}, resolveFn, nil, nil)
	o.clock = func() time.Time { return now }
	o.cfg = ownerConfig{systemRefresh: defaultRefreshInterval, systemRetry: defaultRetryInterval, groups: []groupConfig{g}}

	changed, err := o.refreshGroupNow(ctx, "cdn")
	if !errors.Is(err, errFirst) {
		t.Fatalf("refreshGroupNow error = %v, want %v", err, errFirst)
	}
	if bQueried != 2 {
		t.Fatalf("b.invalid query count = %d, want 2 (A and AAAA)", bQueried)
	}
	if changed < 2 {
		t.Errorf("changed = %d, want >= 2", changed)
	}
	ds, ok := o.datasets["cdn"]
	if !ok {
		t.Fatal("expected dataset published from healthy b.invalid despite a.invalid failure")
	}
	if !slices.Equal(ds.IPv4(), []netip.Prefix{netip.MustParsePrefix("192.0.2.20/32")}) {
		t.Errorf("dataset IPv4 = %v, want [192.0.2.20/32]", ds.IPv4())
	}
	if !slices.Equal(ds.IPv6(), []netip.Prefix{netip.MustParsePrefix("2001:db8::20/128")}) {
		t.Errorf("dataset IPv6 = %v, want [2001:db8::20/128]", ds.IPv6())
	}
}

// TestRefreshWorkerStopsOnStop proves o.stop() terminates the live o.run
// goroutine via o.stopCh even when parentCtx has not been canceled.
//
// VALIDATES: independent stopCh shutdown path in owner.run and owner.stop.
// PREVENTS: leaked worker goroutines when stop() is called before context cancel.
func TestRefreshWorkerStopsOnStop(t *testing.T) {
	parentCtx := context.Background()
	st := newMemStateStore()
	o := newOwner(st, &memNoticeSink{}, nil, nil, nil)

	o.start(parentCtx)
	// Confirm worker is running by completing one synchronous request.
	if ans := o.request(parentCtx, ownerRequest{
		run: func(_ context.Context) commandAnswer { return commandAnswer{status: statusDone} },
	}); ans.err != nil {
		t.Fatalf("sync request failed: %v", ans.err)
	}

	stopped := make(chan struct{})
	go func() {
		o.stop()
		close(stopped)
	}()

	select {
	case <-stopped:
	case <-time.After(5 * time.Second):
		t.Fatal("o.stop() did not stop live worker within 5s")
	}

	if parentCtx.Err() != nil {
		t.Fatalf("parentCtx unexpectedly canceled: %v", parentCtx.Err())
	}
	select {
	case <-o.done:
	default:
		t.Fatal("o.done channel is not closed after o.stop()")
	}
}

// TestDomainGroupConfigureStartsNoRefreshWorker proves enqueueConfig alone does
// not start the worker goroutine or issue any resolver calls before start().
//
// VALIDATES: handshake-safe deferred worker start until OnStarted.
// PREVENTS: calling resolve:dns during OnConfigure before the plugin is ready.
func TestDomainGroupConfigureStartsNoRefreshWorker(t *testing.T) {
	st := newMemStateStore()
	var mu sync.Mutex
	calls := 0
	resolveFn := func(_ context.Context, _ string, _ uint16) ([]string, uint32, string, error) {
		mu.Lock()
		calls++
		mu.Unlock()
		return []string{"192.0.2.1"}, 300, dns.StatusSuccess.String(), nil
	}

	g := testSingleDNSGroup("a.invalid")
	o := newOwner(st, &memNoticeSink{}, resolveFn, nil, nil)
	o.enqueueConfig(ownerConfig{systemRefresh: defaultRefreshInterval, systemRetry: defaultRetryInterval, groups: []groupConfig{g}})

	o.mu.Lock()
	started := o.workerStarted
	o.mu.Unlock()
	if started {
		t.Fatal("enqueueConfig unexpectedly set workerStarted=true")
	}
	mu.Lock()
	gotCalls := calls
	mu.Unlock()
	if gotCalls != 0 {
		t.Errorf("resolver calls before start() = %d, want 0", gotCalls)
	}
}

// TestDomainGroupRefreshFiresAtTTL proves the live owner.run timer loop fires
// due DNS A and AAAA units and rearms both strictly in the future without
// spinning.
//
// VALIDATES: live timer dispatch and post-refresh TTL rearming in owner.run.
// PREVENTS: missed due units or tight spin loops in the worker timer select.
func TestDomainGroupRefreshFiresAtTTL(t *testing.T) {
	ctx := t.Context()

	st := newMemStateStore()
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)

	queried := make(chan uint16, 8)
	var mu sync.Mutex
	counts := make(map[uint16]int)
	resolveFn := func(_ context.Context, _ string, qtype uint16) ([]string, uint32, string, error) {
		mu.Lock()
		counts[qtype]++
		mu.Unlock()
		queried <- qtype
		if qtype == mdns.TypeA {
			return []string{"192.0.2.1"}, 300, dns.StatusSuccess.String(), nil
		}
		return []string{"2001:db8::1"}, 300, dns.StatusSuccess.String(), nil
	}

	g := testSingleDNSGroup("a.invalid")
	o := newOwner(st, &memNoticeSink{}, resolveFn, nil, nil)
	o.clock = func() time.Time { return now }
	o.enqueueConfig(ownerConfig{systemRefresh: defaultRefreshInterval, systemRetry: defaultRetryInterval, groups: []groupConfig{g}})

	o.start(ctx)
	defer o.stop()

	seenTypes := make(map[uint16]bool)
	timeout := time.After(5 * time.Second)
	for len(seenTypes) < 2 {
		select {
		case qt := <-queried:
			seenTypes[qt] = true
		case <-timeout:
			t.Fatalf("timed out waiting for due A and AAAA refreshes; saw %v", seenTypes)
		}
	}

	// Barrier request executes on the worker goroutine after both refreshes
	// complete and rearm the schedule.
	var dueA, dueAAAA time.Time
	var okA, okAAAA bool
	ans := o.request(ctx, ownerRequest{
		run: func(_ context.Context) commandAnswer {
			o.sched.mu.Lock()
			dueA, okA = o.sched.due[dnsSchedUnit(dnsNameKey{group: "cdn", name: "a.invalid", family: familyV4})]
			dueAAAA, okAAAA = o.sched.due[dnsSchedUnit(dnsNameKey{group: "cdn", name: "a.invalid", family: familyV6})]
			o.sched.mu.Unlock()
			return commandAnswer{status: statusDone}
		},
	})
	if ans.err != nil {
		t.Fatalf("barrier request failed: %v", ans.err)
	}

	wantDue := now.Add(300 * time.Second)
	if !okA || !dueA.After(now) || !dueA.Equal(wantDue) {
		t.Errorf("A due = (%v, %v), want %v", dueA, okA, wantDue)
	}
	if !okAAAA || !dueAAAA.After(now) || !dueAAAA.Equal(wantDue) {
		t.Errorf("AAAA due = (%v, %v), want %v", dueAAAA, okAAAA, wantDue)
	}

	mu.Lock()
	aCount := counts[mdns.TypeA]
	aaaaCount := counts[mdns.TypeAAAA]
	mu.Unlock()
	if aCount != 1 || aaaaCount != 1 {
		t.Errorf("query counts = (A=%d, AAAA=%d), want (1, 1) with no spin", aCount, aaaaCount)
	}
}

// TestStartDoesNotResolveAnUnexpiredName proves the live owner.run worker skips
// an unexpired stored IPv4 answer while immediately resolving an expired IPv6
// answer for the same name.
//
// VALIDATES: stored ExpiresAt honoring at worker startup (RFC 1035 Section 3.2.1).
// PREVENTS: re-querying valid unexpired DNS cache entries after restart.
func TestStartDoesNotResolveAnUnexpiredName(t *testing.T) {
	ctx := t.Context()

	st := newMemStateStore()
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)

	g := testSingleDNSGroup("a.invalid")
	v4Key := dnsNameKey{group: "cdn", name: "a.invalid", family: familyV4}
	v6Key := dnsNameKey{group: "cdn", name: "a.invalid", family: familyV6}

	seedStore := newDNSStore(st)
	if err := seedStore.put(ctx, v4Key, resolvedName{
		Addresses:  []string{"192.0.2.5"},
		ResolvedAt: now.Add(-5 * time.Minute),
		Status:     dns.StatusSuccess.String(),
		ExpiresAt:  now.Add(time.Hour),
	}, now); err != nil {
		t.Fatalf("seed v4: %v", err)
	}
	if err := seedStore.put(ctx, v6Key, resolvedName{
		Addresses:  []string{"2001:db8::5"},
		ResolvedAt: now.Add(-2 * time.Hour),
		Status:     dns.StatusSuccess.String(),
		ExpiresAt:  now.Add(-time.Minute),
	}, now); err != nil {
		t.Fatalf("seed v6: %v", err)
	}

	v6Queried := make(chan struct{}, 4)
	var mu sync.Mutex
	var aQueries, aaaaQueries int
	resolveFn := func(_ context.Context, _ string, qtype uint16) ([]string, uint32, string, error) {
		mu.Lock()
		if qtype == mdns.TypeA {
			aQueries++
		} else {
			aaaaQueries++
		}
		mu.Unlock()
		if qtype == mdns.TypeAAAA {
			v6Queried <- struct{}{}
			return []string{"2001:db8::6"}, 600, dns.StatusSuccess.String(), nil
		}
		return []string{"192.0.2.99"}, 600, dns.StatusSuccess.String(), nil
	}

	o := newOwner(st, &memNoticeSink{}, resolveFn, nil, nil)
	o.clock = func() time.Time { return now }
	o.enqueueConfig(ownerConfig{systemRefresh: defaultRefreshInterval, systemRetry: defaultRetryInterval, groups: []groupConfig{g}})

	o.start(ctx)
	defer o.stop()

	select {
	case <-v6Queried:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for expired AAAA query")
	}

	// Barrier request confirms the worker finished processing due work.
	if ans := o.request(ctx, ownerRequest{
		run: func(_ context.Context) commandAnswer { return commandAnswer{status: statusDone} },
	}); ans.err != nil {
		t.Fatalf("barrier request failed: %v", ans.err)
	}

	mu.Lock()
	gotA := aQueries
	gotAAAA := aaaaQueries
	mu.Unlock()
	if gotA != 0 {
		t.Errorf("unexpired A unit was queried %d times, want 0", gotA)
	}
	if gotAAAA != 1 {
		t.Errorf("expired AAAA unit was queried %d times, want 1", gotAAAA)
	}
}

// TestDomainRefreshCompletesAuthoritativeEmptyGroup proves partial negative DNS
// answers (1/4, 2/4, 3/4) remain unenforceable and unpublished until the 4th
// final negative answer completes the group and publishes an empty raw dataset.
//
// VALIDATES: gradual completion of enforceableLocked across all (name, family) units.
// PREVENTS: premature publication of an empty dataset before every unit answers.
func TestDomainRefreshCompletesAuthoritativeEmptyGroup(t *testing.T) {
	ctx := context.Background()
	st := newMemStateStore()
	notices := &memNoticeSink{}
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)

	resolveFn := func(_ context.Context, _ string, _ uint16) ([]string, uint32, string, error) {
		return nil, 120, dns.StatusNameError.String(), nil
	}

	g := testSingleDNSGroup("a.invalid", "b.invalid")
	o := newOwner(st, notices, resolveFn, nil, nil)
	o.clock = func() time.Time { return now }
	o.cfg = ownerConfig{systemRefresh: defaultRefreshInterval, systemRetry: defaultRetryInterval, groups: []groupConfig{g}}

	units := []dnsNameKey{
		{group: g.Name, name: "a.invalid", family: familyV4},
		{group: g.Name, name: "a.invalid", family: familyV6},
		{group: g.Name, name: "b.invalid", family: familyV4},
		{group: g.Name, name: "b.invalid", family: familyV6},
	}

	for i, unit := range units[:3] {
		if _, err := o.refreshDNSUnit(ctx, g, unit); err != nil {
			t.Fatalf("unit %d/4 refresh failed: %v", i+1, err)
		}
		if o.dns.enforceable(g) {
			t.Fatalf("group became enforceable early after %d/4 negative answers", i+1)
		}
		if len(notices.notices) != 0 {
			t.Fatalf("notices emitted early after %d/4 negative answers: %d", i+1, len(notices.notices))
		}
		if _, exists := o.datasets[g.Name]; exists {
			t.Fatalf("dataset published early after %d/4 negative answers", i+1)
		}
	}

	// 4th and final negative answer completes the group and publishes empty dataset.
	if _, err := o.refreshDNSUnit(ctx, g, units[3]); err != nil {
		t.Fatalf("unit 4/4 refresh failed: %v", err)
	}
	if !o.dns.enforceable(g) {
		t.Fatal("group not enforceable after 4/4 negative answers")
	}
	if len(notices.notices) != 1 {
		t.Fatalf("notices after 4/4 = %d, want 1", len(notices.notices))
	}
	ds, exists := o.datasets[g.Name]
	if !exists {
		t.Fatal("dataset missing after 4/4 negative answers")
	}
	if ds.RawFamilies() != 0 || len(ds.IPv4()) != 0 || len(ds.IPv6()) != 0 {
		t.Errorf("complete empty dataset = (rawFamilies=%d, v4=%d, v6=%d), want (0, 0, 0)",
			ds.RawFamilies(), len(ds.IPv4()), len(ds.IPv6()))
	}
}
