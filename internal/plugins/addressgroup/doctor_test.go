// Design: docs/architecture/address-group-owner.md -- unit tests for doctor checks, diagnostic codes, and unsaved write reporting
// Related: doctor.go -- post-config address-group-data check and Stage 1 address-group-runtime check
// Related: dns_cache.go -- DNS answer persistence and report-bus unsaved issue tracking

package addressgroup

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"maps"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	mdns "github.com/miekg/dns"

	"github.com/ze-software/ze/internal/component/resolve/dns"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/policygroup"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
	"github.com/ze-software/ze/pkg/zefs"
)

const (
	testDoctorURLGroup = "drop"
	testDoctorDNSGroup = "cdn"
	testDoctorDNSName  = "a.invalid"
	testDoctorURL      = "https://lists.example.net/drop.txt"
)

// recordedIssues captures SDK report-bus RaiseIssue and ClearIssue calls.
type recordedIssues struct {
	mu     sync.Mutex
	active map[string]sdk.Issue
	raises int
	clears int
	refuse bool
}

var (
	errDoctorStoreRefused = errors.New("store refused the write")
	errDoctorRaiseRefused = errors.New("report-issue refused")
)

func (r *recordedIssues) RaiseIssue(_ context.Context, issue sdk.Issue) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.raises++
	if r.refuse {
		return errDoctorRaiseRefused
	}
	if r.active == nil {
		r.active = make(map[string]sdk.Issue)
	}
	r.active[issue.Subject] = issue
	return nil
}

func (r *recordedIssues) ClearIssue(_ context.Context, code, subject string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.clears++
	if issue, ok := r.active[subject]; ok && issue.Code == code {
		delete(r.active, subject)
	}
	return nil
}

func (r *recordedIssues) snapshot() (active map[string]sdk.Issue, raises, clears int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make(map[string]sdk.Issue, len(r.active))
	maps.Copy(out, r.active)
	return out, r.raises, r.clears
}

// seedStoredGroup writes a valid dataset and pointer for g into st and returns the pointer.
func seedStoredGroup(
	t *testing.T,
	st *memStateStore,
	g groupConfig,
	v4 []netip.Prefix,
	fetchedAt, validatedAt, staleSince time.Time,
) policygroup.Pointer {
	t.Helper()
	var rawFam uint8
	if len(v4) > 0 {
		rawFam |= policygroup.FamilyBitIPv4
	}
	ds, err := policygroup.NewDataset(policygroup.DatasetInput{
		Group:       g.Name,
		SourceKind:  g.Source.Kind,
		SourceKey:   g.Source.CanonicalKey(),
		RawFamilies: rawFam,
		IPv4:        v4,
		FetchedAt:   fetchedAt,
		ValidatedAt: validatedAt,
		StaleSince:  staleSince,
	})
	if err != nil {
		t.Fatalf("NewDataset(%s): %v", g.Name, err)
	}
	rawDS := make([]byte, ds.EncodedLen())
	ds.WriteTo(rawDS, 0)
	digest := policygroup.DatasetDigest(rawDS)
	digestHex := hex.EncodeToString(digest[:])
	dsKey := zefs.KeyAddressGroupDataset.Key(g.Name, digestHex)

	ctx := context.Background()
	if err := st.StatePut(ctx, dsKey, rawDS); err != nil {
		t.Fatalf("StatePut dataset: %v", err)
	}
	gen, err := st.StateIncrement(ctx, policygroup.GenerationKey())
	if err != nil {
		t.Fatalf("StateIncrement: %v", err)
	}
	ptr := policygroup.Pointer{
		Group:       g.Name,
		Source:      g.Source,
		Digest:      digestHex,
		Generation:  gen,
		FetchedAt:   fetchedAt.UTC().Truncate(time.Second),
		ValidatedAt: validatedAt.UTC().Truncate(time.Second),
		StaleSince:  staleSince.UTC().Truncate(time.Second),
		LastOutcome: outcomeUpdated,
	}
	rawPtr, err := policygroup.EncodePointer(&ptr)
	if err != nil {
		t.Fatalf("EncodePointer: %v", err)
	}
	if err := st.StatePut(ctx, policygroup.PointerKey(g.Name), rawPtr); err != nil {
		t.Fatalf("StatePut pointer: %v", err)
	}
	return ptr
}

// TestAddressGroupDiagnosticCodesRegistered proves every code the address-group
// plugin owns carries non-empty metadata, is registered for `ze show diagnostic`,
// has event-code registration where raised on the report bus, and matches both
// the post-config and Stage 1 runtime doctor check declarations.
//
// VALIDATES: diagnostic metadata completeness, event-code registration, and
// doctor check code declarations for all address-group problem classes.
// PREVENTS: bare diagnostic identifiers, unaccepted report-bus raises, or
// drift between declared check codes and emitted findings.
func TestAddressGroupDiagnosticCodesRegistered(t *testing.T) {
	wantAll := []string{
		codeAddressGroupStale,
		codeAddressGroupNoData,
		codeAddressGroupUnreadable,
		codeAddressGroupUnsaved,
		codeAddressGroupChangeLog,
		codeAddressGroupFetchFailed,
		codeAddressGroupOversize,
	}

	byCode := make(map[string]diagnostic.CodeMeta, len(addressGroupDiagnosticCodes))
	for _, meta := range addressGroupDiagnosticCodes {
		byCode[meta.Code] = meta
		if meta.Title == "" {
			t.Errorf("code %q has empty Title", meta.Code)
		}
		if meta.Description == "" {
			t.Errorf("code %q has empty Description", meta.Code)
		}
		if len(meta.Examples) == 0 {
			t.Errorf("code %q has no Examples", meta.Code)
		}
	}
	for _, code := range wantAll {
		if _, ok := byCode[code]; !ok {
			t.Errorf("code %q missing from addressGroupDiagnosticCodes", code)
		}
	}

	// Runtime/raised codes must be registered as event codes so the daemon
	// accepts SDK RaiseIssue calls and listed on runtimeDoctorCheckDecl.
	wantRaised := []string{
		codeAddressGroupUnreadable,
		codeAddressGroupUnsaved,
		codeAddressGroupChangeLog,
		codeAddressGroupFetchFailed,
		codeAddressGroupOversize,
	}
	eventCodes := diagnostic.EventCodes()
	if runtimeDoctorCheckDecl.Name != runtimeCheckName {
		t.Errorf("runtimeDoctorCheckDecl.Name = %q, want %q", runtimeDoctorCheckDecl.Name, runtimeCheckName)
	}
	if runtimeDoctorCheckDecl.Phase != sdk.DoctorPhaseRuntime {
		t.Errorf("runtimeDoctorCheckDecl.Phase = %q, want %q", runtimeDoctorCheckDecl.Phase, sdk.DoctorPhaseRuntime)
	}
	for _, code := range wantRaised {
		if !slices.Contains(eventCodes, code) {
			t.Errorf("event code %q not registered in diagnostic.EventCodes()", code)
		}
		if !slices.Contains(runtimeDoctorCheckDecl.Codes, code) {
			t.Errorf("code %q missing from runtimeDoctorCheckDecl.Codes", code)
		}
	}

	// Post-config check must be registered once and declare its three codes.
	var postCodes []string
	matches := 0
	for _, chk := range diagnostic.DoctorChecksForPhase(diagnostic.DoctorPhasePostConfig) {
		if chk.Name != postConfigCheckName {
			continue
		}
		matches++
		postCodes = chk.Codes
	}
	if matches != 1 {
		t.Fatalf("post-config check %q registered %d times, want 1", postConfigCheckName, matches)
	}
	for _, code := range []string{codeAddressGroupStale, codeAddressGroupNoData, codeAddressGroupUnreadable} {
		if !slices.Contains(postCodes, code) {
			t.Errorf("post-config check %q missing code %q", postConfigCheckName, code)
		}
	}
}

// TestPostConfigDoctorReportsMissingData proves the post-config doctor check
// reports configured URL and DNS groups that have no stored dataset yet, with
// the exact update fix, and emits nothing when no sourced groups are configured.
//
// VALIDATES: post-config address-group-data detection of missing datasets.
// PREVENTS: unfetched sourced groups silently holding back firewall tables
// without a doctor finding.
func TestPostConfigDoctorReportsMissingData(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	st := newMemStateStore()

	// Empty config produces no findings.
	if diags := evaluateStoredGroupDiagnostics(ctx, defaultOwnerConfig(), st, now); len(diags) != 0 {
		t.Fatalf("empty config produced %d findings, want 0", len(diags))
	}

	cfg := ownerConfig{
		groups: []groupConfig{
			{
				Name:   testDoctorURLGroup,
				Source: policygroup.SourceIdentity{Kind: sourceKindURL, URL: testDoctorURL},
				URL:    testDoctorURL,
			},
			{
				Name:     testDoctorDNSGroup,
				Source:   policygroup.SourceIdentity{Kind: sourceKindDNS, DNSNames: []string{testDoctorDNSName}},
				DNSNames: []string{testDoctorDNSName},
				TTLFloor: 60,
			},
		},
	}

	diags := evaluateStoredGroupDiagnostics(ctx, cfg, st, now)
	if len(diags) != 2 {
		t.Fatalf("len(diags) = %d, want 2: %+v", len(diags), diags)
	}
	for i, wantName := range []string{testDoctorURLGroup, testDoctorDNSGroup} {
		if diags[i].Code != codeAddressGroupNoData {
			t.Errorf("diags[%d].Code = %q, want %q", i, diags[i].Code, codeAddressGroupNoData)
		}
		if diags[i].Severity != diagnostic.SeverityWarning {
			t.Errorf("diags[%d].Severity = %q, want warning", i, diags[i].Severity)
		}
		if !strings.Contains(diags[i].Message, wantName) {
			t.Errorf("diags[%d].Message = %q, want group %q named", i, diags[i].Message, wantName)
		}
		wantFix := "update policy address-group " + wantName
		if diags[i].Fix != wantFix {
			t.Errorf("diags[%d].Fix = %q, want %q", i, diags[i].Fix, wantFix)
		}
	}
}

// TestPostConfigDoctorReportsStalePastThresholdNotAncientHealthy proves
// address-group-data measures staleness from StaleSince (URL) and FailingSince
// (DNS) rather than FetchedAt/ResolvedAt: healthy groups with 90-day-old data
// and outages within 24h raise nothing, while failures past 24h report
// doctor-address-group-stale.
//
// VALIDATES: stale-data threshold semantics for both URL and DNS groups.
// PREVENTS: reporting stable long-lived groups as stale or failing to report a
// group whose upstream source has been down for over 24 hours.
func TestPostConfigDoctorReportsStalePastThresholdNotAncientHealthy(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	ancient := now.Add(-90 * 24 * time.Hour)
	v4 := []netip.Prefix{netip.MustParsePrefix("192.0.2.1/32")}

	urlGroup := groupConfig{
		Name:   testDoctorURLGroup,
		Source: policygroup.SourceIdentity{Kind: sourceKindURL, URL: testDoctorURL},
		URL:    testDoctorURL,
	}
	dnsGroup := groupConfig{
		Name:     testDoctorDNSGroup,
		Source:   policygroup.SourceIdentity{Kind: sourceKindDNS, DNSNames: []string{testDoctorDNSName}},
		DNSNames: []string{testDoctorDNSName},
		TTLFloor: 60,
	}

	// 1. URL group: healthy with 90-day-old FetchedAt -> ignored (no finding).
	stURL := newMemStateStore()
	seedStoredGroup(t, stURL, urlGroup, v4, ancient, now.Add(-time.Minute), time.Time{})
	if diags := evaluateStoredGroupDiagnostics(ctx, ownerConfig{groups: []groupConfig{urlGroup}}, stURL, now); len(diags) != 0 {
		t.Fatalf("healthy URL group with ancient FetchedAt reported %+v, want 0", diags)
	}

	// 2. URL group: failing within 24h -> ignored.
	stURLShort := newMemStateStore()
	seedStoredGroup(t, stURLShort, urlGroup, v4, ancient, ancient, now.Add(-staleAfter+time.Minute))
	if diags := evaluateStoredGroupDiagnostics(ctx, ownerConfig{groups: []groupConfig{urlGroup}}, stURLShort, now); len(diags) != 0 {
		t.Fatalf("URL group inside stale threshold reported %+v, want 0", diags)
	}

	// 3. URL group: StaleSince past 24h -> reported with Actual > 0.
	stURLStale := newMemStateStore()
	seedStoredGroup(t, stURLStale, urlGroup, v4, ancient, ancient, now.Add(-staleAfter-time.Minute))
	diags := evaluateStoredGroupDiagnostics(ctx, ownerConfig{groups: []groupConfig{urlGroup}}, stURLStale, now)
	if len(diags) != 1 {
		t.Fatalf("stale URL group diags = %d, want 1", len(diags))
	}
	if diags[0].Code != codeAddressGroupStale {
		t.Errorf("URL stale code = %q, want %q", diags[0].Code, codeAddressGroupStale)
	}
	if diags[0].Severity != diagnostic.SeverityWarning {
		t.Errorf("URL stale severity = %q, want warning", diags[0].Severity)
	}
	if actual, ok := diags[0].Actual.(int); !ok || actual <= 0 {
		t.Errorf("URL stale Actual = %v, want positive int", diags[0].Actual)
	}
	if diags[0].Fix != "update policy address-group "+testDoctorURLGroup {
		t.Errorf("URL stale Fix = %q", diags[0].Fix)
	}

	// 4. DNS group: healthy with 90-day-old ResolvedAt -> ignored.
	stDNS := newMemStateStore()
	seedStoredGroup(t, stDNS, dnsGroup, v4, ancient, now.Add(-time.Minute), time.Time{})
	dnsKey := dnsNameKey{group: testDoctorDNSGroup, name: testDoctorDNSName, family: familyV4}
	putDNSRecord := func(st *memStateStore, entry resolvedName) {
		raw, err := json.Marshal(&entry)
		if err != nil {
			t.Fatalf("marshal DNS entry: %v", err)
		}
		if err := st.StatePut(ctx, dnsUnitKey(dnsKey), raw); err != nil {
			t.Fatalf("StatePut DNS entry: %v", err)
		}
	}
	putDNSRecord(stDNS, resolvedName{
		Addresses:  []string{"192.0.2.1"},
		ResolvedAt: ancient,
		Status:     dns.StatusSuccess.String(),
		ExpiresAt:  now.Add(time.Hour),
	})
	if diags := evaluateStoredGroupDiagnostics(ctx, ownerConfig{groups: []groupConfig{dnsGroup}}, stDNS, now); len(diags) != 0 {
		t.Fatalf("healthy DNS group with ancient ResolvedAt reported %+v, want 0", diags)
	}

	// 5. DNS group: FailingSince inside 24h -> ignored.
	putDNSRecord(stDNS, resolvedName{
		Addresses:    []string{"192.0.2.1"},
		ResolvedAt:   ancient,
		Status:       dns.StatusServerFailure.String(),
		FailingSince: now.Add(-staleAfter + time.Minute),
		ExpiresAt:    now.Add(-time.Hour),
	})
	if diags := evaluateStoredGroupDiagnostics(ctx, ownerConfig{groups: []groupConfig{dnsGroup}}, stDNS, now); len(diags) != 0 {
		t.Fatalf("DNS group failing inside threshold reported %+v, want 0", diags)
	}

	// 6. DNS group: FailingSince past 24h -> reported naming the failing DNS name.
	putDNSRecord(stDNS, resolvedName{
		Addresses:    []string{"192.0.2.1"},
		ResolvedAt:   ancient,
		Status:       dns.StatusServerFailure.String(),
		FailingSince: now.Add(-staleAfter - time.Minute),
		ExpiresAt:    now.Add(-time.Hour),
	})
	diags = evaluateStoredGroupDiagnostics(ctx, ownerConfig{groups: []groupConfig{dnsGroup}}, stDNS, now)
	if len(diags) != 1 {
		t.Fatalf("stale DNS group diags = %d, want 1: %+v", len(diags), diags)
	}
	if diags[0].Code != codeAddressGroupStale {
		t.Errorf("DNS stale code = %q, want %q", diags[0].Code, codeAddressGroupStale)
	}
	if !strings.Contains(diags[0].Message, testDoctorDNSName) {
		t.Errorf("DNS stale message = %q, want failing name %q", diags[0].Message, testDoctorDNSName)
	}
	if actual, ok := diags[0].Actual.(int); !ok || actual <= 0 {
		t.Errorf("DNS stale Actual = %v, want positive int", diags[0].Actual)
	}
	if diags[0].Fix != "update policy address-group "+testDoctorDNSGroup {
		t.Errorf("DNS stale Fix = %q", diags[0].Fix)
	}
}

// TestPostConfigDoctorReportsUnreadableStoredValues proves address-group-data
// reports corrupt pointers, corrupt/missing datasets, and corrupt per-name DNS
// answers under doctor-address-group-unreadable with the exact update fix.
//
// VALIDATES: unreadable stored value detection across pointers, datasets, and
// DNS answer records.
// PREVENTS: corrupt stored state silently shrinking a permit/drop list across
// restarts without surfacing in `ze doctor`.
func TestPostConfigDoctorReportsUnreadableStoredValues(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)

	urlGroup := groupConfig{
		Name:   testDoctorURLGroup,
		Source: policygroup.SourceIdentity{Kind: sourceKindURL, URL: testDoctorURL},
		URL:    testDoctorURL,
	}

	// 1. Corrupt pointer JSON.
	stPtr := newMemStateStore()
	if err := stPtr.StatePut(ctx, policygroup.PointerKey(testDoctorURLGroup), []byte("{not json")); err != nil {
		t.Fatalf("seed corrupt pointer: %v", err)
	}
	diags := evaluateStoredGroupDiagnostics(ctx, ownerConfig{groups: []groupConfig{urlGroup}}, stPtr, now)
	if len(diags) != 1 || diags[0].Code != codeAddressGroupUnreadable {
		t.Fatalf("corrupt pointer diags = %+v, want 1 unreadable", diags)
	}
	if diags[0].Fix != "update policy address-group "+testDoctorURLGroup {
		t.Errorf("corrupt pointer fix = %q", diags[0].Fix)
	}

	// 2. Valid pointer naming a corrupt dataset.
	stDS := newMemStateStore()
	ptr := seedStoredGroup(t, stDS, urlGroup, []netip.Prefix{netip.MustParsePrefix("192.0.2.0/24")}, now, now, time.Time{})
	if err := stDS.StatePut(ctx, ptr.DatasetKey(), []byte("corrupted-bytes")); err != nil {
		t.Fatalf("corrupt dataset: %v", err)
	}
	diags = evaluateStoredGroupDiagnostics(ctx, ownerConfig{groups: []groupConfig{urlGroup}}, stDS, now)
	if len(diags) != 1 || diags[0].Code != codeAddressGroupUnreadable {
		t.Fatalf("corrupt dataset diags = %+v, want 1 unreadable", diags)
	}

	// 3. Valid group pointer/dataset, one readable DNS name, one corrupt DNS answer.
	dnsGroup := groupConfig{
		Name:     testDoctorDNSGroup,
		Source:   policygroup.SourceIdentity{Kind: sourceKindDNS, DNSNames: []string{testDoctorDNSName, "b.invalid"}},
		DNSNames: []string{testDoctorDNSName, "b.invalid"},
		TTLFloor: 60,
	}
	stDNS := newMemStateStore()
	seedStoredGroup(t, stDNS, dnsGroup, []netip.Prefix{netip.MustParsePrefix("192.0.2.1/32")}, now, now, time.Time{})
	goodRaw, err := json.Marshal(resolvedName{
		Addresses:  []string{"192.0.2.1"},
		ResolvedAt: now,
		ExpiresAt:  now.Add(time.Hour),
		Status:     dns.StatusSuccess.String(),
	})
	if err != nil {
		t.Fatalf("marshal good DNS answer: %v", err)
	}
	if err := stDNS.StatePut(ctx, dnsUnitKey(dnsNameKey{group: testDoctorDNSGroup, name: testDoctorDNSName, family: familyV4}), goodRaw); err != nil {
		t.Fatalf("seed good DNS answer: %v", err)
	}
	if err := stDNS.StatePut(ctx, dnsUnitKey(dnsNameKey{group: testDoctorDNSGroup, name: "b.invalid", family: familyV4}), []byte("{not json")); err != nil {
		t.Fatalf("seed corrupt DNS answer: %v", err)
	}

	diags = evaluateStoredGroupDiagnostics(ctx, ownerConfig{groups: []groupConfig{dnsGroup}}, stDNS, now)
	if len(diags) != 1 {
		t.Fatalf("corrupt DNS answer diags = %+v, want 1 finding", diags)
	}
	if diags[0].Code != codeAddressGroupUnreadable {
		t.Errorf("code = %q, want %q", diags[0].Code, codeAddressGroupUnreadable)
	}
	if !strings.Contains(diags[0].Message, "b.invalid") || !strings.Contains(diags[0].Message, "ipv4") {
		t.Errorf("message = %q, want b.invalid and ipv4", diags[0].Message)
	}
	if diags[0].Fix != "update policy address-group "+testDoctorDNSGroup {
		t.Errorf("fix = %q, want update policy address-group %s", diags[0].Fix, testDoctorDNSGroup)
	}
}

// TestRuntimeDoctorReportsUnsavedWriteAndClearsOnSuccess proves a refused state
// store write keeps memory equal to the store, reports doctor-address-group-unsaved
// via the runtime doctor check and report bus with cause and fix, retries a
// refused bus raise, clears on the next successful write, and refuses unknown
// check names.
//
// VALIDATES: runtime doctor check (address-group-runtime) and report-bus sync
// for unsaved DNS answers and history errors.
// PREVENTS: a failing state store hiding behind memory-only state or leaving
// stale warnings active after writes recover.
func TestRuntimeDoctorReportsUnsavedWriteAndClearsOnSuccess(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 15, 13, 0, 0, 0, time.UTC)

	st := newMemStateStore()
	bus := &recordedIssues{}
	resolveFn := func(_ context.Context, _ string, qtype uint16) ([]string, uint32, string, error) {
		if qtype == mdns.TypeA {
			return []string{"192.0.2.1"}, 300, dns.StatusSuccess.String(), nil
		}
		return nil, 300, dns.StatusSuccess.String(), nil
	}

	g := groupConfig{
		Name:     testDoctorDNSGroup,
		Source:   policygroup.SourceIdentity{Kind: sourceKindDNS, DNSNames: []string{testDoctorDNSName}},
		DNSNames: []string{testDoctorDNSName},
		TTLFloor: 60,
	}
	o := newOwner(st, &memNoticeSink{store: st}, resolveFn, nil, bus)
	o.clock = func() time.Time { return now }
	o.cfg = ownerConfig{systemRefresh: defaultRefreshInterval, systemRetry: defaultRetryInterval, groups: []groupConfig{g}}

	// Before publishView runs, runtime check refuses with errNotLoaded.
	if _, err := o.answerDoctorCheck(runtimeCheckName); err == nil {
		t.Fatal("expected error from answerDoctorCheck before view is published")
	}
	// Unknown check name is always refused.
	if _, err := o.answerDoctorCheck(postConfigCheckName); err == nil {
		t.Fatal("expected error for unknown runtime doctor check name")
	}

	v4Key := dnsNameKey{group: testDoctorDNSGroup, name: testDoctorDNSName, family: familyV4}
	st.failPut[dnsUnitKey(v4Key)] = errDoctorStoreRefused

	if _, err := o.refreshDNSUnit(ctx, g, v4Key); !errors.Is(err, errDoctorStoreRefused) {
		t.Fatalf("refreshDNSUnit error = %v, want %v", err, errDoctorStoreRefused)
	}
	if _, seen := o.dns.get(v4Key); seen {
		t.Fatal("memory must stay equal to the store when StatePut fails")
	}
	o.publishView(ctx)

	findings, err := o.answerDoctorCheck(runtimeCheckName)
	if err != nil {
		t.Fatalf("answerDoctorCheck(%q) failed: %v", runtimeCheckName, err)
	}
	if len(findings) != 1 {
		t.Fatalf("len(findings) = %d, want 1: %+v", len(findings), findings)
	}
	if findings[0].Code != codeAddressGroupUnsaved {
		t.Errorf("finding code = %q, want %q", findings[0].Code, codeAddressGroupUnsaved)
	}
	if findings[0].Severity != string(diagnostic.SeverityWarning) {
		t.Errorf("finding severity = %q, want warning", findings[0].Severity)
	}
	if !strings.Contains(findings[0].Message, testDoctorDNSName) ||
		!strings.Contains(findings[0].Message, "ipv4") ||
		!strings.Contains(findings[0].Message, errDoctorStoreRefused.Error()) {
		t.Errorf("finding message = %q, want name, family, and cause", findings[0].Message)
	}
	wantFix := "update policy address-group " + testDoctorDNSGroup
	if findings[0].Fix != wantFix {
		t.Errorf("finding fix = %q, want %q", findings[0].Fix, wantFix)
	}

	// Report bus received one raise, and a second failed write does not duplicate it.
	active, raises, _ := bus.snapshot()
	if len(active) != 1 || raises != 1 {
		t.Fatalf("after first failure: active=%d raises=%d, want 1, 1", len(active), raises)
	}
	issue := active[testDoctorDNSGroup+" ipv4 "+testDoctorDNSName]
	if issue.Code != codeAddressGroupUnsaved || issue.Severity != rpc.ReportWarning || issue.Fix != wantFix {
		t.Errorf("raised issue = %+v, unexpected metadata", issue)
	}
	_, _ = o.refreshDNSUnit(ctx, g, v4Key)
	_, raisesAfterSecond, _ := bus.snapshot()
	if raisesAfterSecond != 1 {
		t.Errorf("second failed write raised again: raises=%d, want 1", raisesAfterSecond)
	}

	// Subsequent write succeeds -> clears both runtime finding and report-bus warning.
	delete(st.failPut, dnsUnitKey(v4Key))
	if _, err := o.refreshDNSUnit(ctx, g, v4Key); err != nil {
		t.Fatalf("recovery refreshDNSUnit failed: %v", err)
	}
	o.publishView(ctx)

	findings, err = o.answerDoctorCheck(runtimeCheckName)
	if err != nil {
		t.Fatalf("answerDoctorCheck after recovery failed: %v", err)
	}
	if len(findings) != 0 {
		t.Errorf("findings after recovery = %+v, want empty", findings)
	}
	active, _, clears := bus.snapshot()
	if len(active) != 0 || clears != 1 {
		t.Errorf("after recovery: active=%d clears=%d, want 0, 1", len(active), clears)
	}
}

// TestRuntimeDoctorRetriesRefusedRaiseAndClearsOnPurge proves a report-bus
// raise the daemon initially refused is retried on the next failed write,
// purging the group clears both the doctor finding and the report-bus issue,
// and long DNS issue subjects fit within rpc.ReportSubjectMax with distinct hashes.
//
// VALIDATES: report-bus retry on refusal, purge cleanup, and subject truncation.
// PREVENTS: lost warnings after transient bus refusal or subject-length rejections.
func TestRuntimeDoctorRetriesRefusedRaiseAndClearsOnPurge(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 15, 13, 0, 0, 0, time.UTC)

	st := newMemStateStore()
	bus := &recordedIssues{refuse: true}
	o := newOwner(st, nil, nil, nil, bus)
	o.clock = func() time.Time { return now }
	g := groupConfig{
		Name:     testDoctorDNSGroup,
		Source:   policygroup.SourceIdentity{Kind: sourceKindDNS, DNSNames: []string{testDoctorDNSName}},
		DNSNames: []string{testDoctorDNSName},
		TTLFloor: 60,
	}
	o.cfg = ownerConfig{groups: []groupConfig{g}}

	v4Key := dnsNameKey{group: testDoctorDNSGroup, name: testDoctorDNSName, family: familyV4}
	st.failPut[dnsUnitKey(v4Key)] = errDoctorStoreRefused
	entry := resolvedName{Addresses: []string{"192.0.2.1"}, ResolvedAt: now, Status: dns.StatusSuccess.String()}

	if err := o.dns.put(ctx, v4Key, entry, now); !errors.Is(err, errDoctorStoreRefused) {
		t.Fatalf("first dns.put error = %v, want %v", err, errDoctorStoreRefused)
	}
	if active, raises, _ := bus.snapshot(); len(active) != 0 || raises != 1 {
		t.Fatalf("after refused raise: active=%d raises=%d, want 0, 1", len(active), raises)
	}

	bus.mu.Lock()
	bus.refuse = false
	bus.mu.Unlock()
	if err := o.dns.put(ctx, v4Key, entry, now); !errors.Is(err, errDoctorStoreRefused) {
		t.Fatalf("second dns.put error = %v, want %v", err, errDoctorStoreRefused)
	}
	if active, raises, _ := bus.snapshot(); len(active) != 1 || raises != 2 {
		t.Fatalf("after retried raise: active=%d raises=%d, want 1, 2", len(active), raises)
	}

	if err := o.dns.purge(ctx, g.Name, g.DNSNames); err != nil {
		t.Fatalf("dns.purge failed: %v", err)
	}
	o.publishView(ctx)
	if active, _, _ := bus.snapshot(); len(active) != 0 {
		t.Errorf("active issues after purge = %+v, want empty", active)
	}
	findings, err := o.answerDoctorCheck(runtimeCheckName)
	if err != nil || len(findings) != 0 {
		t.Errorf("runtime findings after purge = (%+v, %v), want empty nil", findings, err)
	}

	// Long subjects must fit rpc.ReportSubjectMax and stay distinct.
	longName := strings.Repeat("a", 240)
	longGroup := strings.Repeat("g", 64)
	first := dnsIssueSubject(dnsNameKey{group: longGroup, name: longName + ".one", family: familyV4})
	second := dnsIssueSubject(dnsNameKey{group: longGroup, name: longName + ".two", family: familyV4})
	if len(first) > rpc.ReportSubjectMax || len(second) > rpc.ReportSubjectMax {
		t.Errorf("subjects exceed max %d: len(first)=%d len(second)=%d", rpc.ReportSubjectMax, len(first), len(second))
	}
	if first == second {
		t.Errorf("distinct long DNS names collided on subject %q", first)
	}
}

// TestRuntimeDoctorReportsFetchOversizeAndHistoryFailures proves the runtime
// doctor check surfaces fetch failures, oversize lists, and change-history
// write errors under their respective codes and clears them on recovery.
//
// VALIDATES: runtime findings for codeAddressGroupFetchFailed,
// codeAddressGroupOversize, and codeAddressGroupChangeLog.
// PREVENTS: silent failure of URL fetches, oversize rejections, or history writes.
func TestRuntimeDoctorReportsFetchOversizeAndHistoryFailures(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 15, 13, 0, 0, 0, time.UTC)

	st := newMemStateStore()
	bus := &recordedIssues{}
	o := newOwner(st, nil, nil, nil, bus)
	o.clock = func() time.Time { return now }
	g := groupConfig{
		Name:   testDoctorURLGroup,
		Source: policygroup.SourceIdentity{Kind: sourceKindURL, URL: testDoctorURL},
		URL:    testDoctorURL,
	}
	o.cfg = ownerConfig{groups: []groupConfig{g}}

	// 1. Fetch failure -> codeAddressGroupFetchFailed.
	o.recordURLFailure(ctx, g, outcomeFailedTransport, errors.New("dial tcp timeout"), now)
	o.publishView(ctx)
	findings, err := o.answerDoctorCheck(runtimeCheckName)
	if err != nil || len(findings) != 1 || findings[0].Code != codeAddressGroupFetchFailed {
		t.Fatalf("fetch failure findings = (%+v, %v), want 1 %s", findings, err, codeAddressGroupFetchFailed)
	}

	// 2. Oversize failure -> codeAddressGroupOversize.
	o.recordURLFailure(ctx, g, outcomeFailedOversize, errListOversize, now)
	o.publishView(ctx)
	findings, err = o.answerDoctorCheck(runtimeCheckName)
	if err != nil || len(findings) != 1 || findings[0].Code != codeAddressGroupOversize {
		t.Fatalf("oversize findings = (%+v, %v), want 1 %s", findings, err, codeAddressGroupOversize)
	}

	// 3. Change-history failure -> codeAddressGroupChangeLog.
	histKey := policygroup.HistoryKey(testDoctorURLGroup)
	st.failPut[histKey] = errDoctorStoreRefused
	if err := o.history.append(ctx, testDoctorURLGroup, changeRecord{Time: now, Group: testDoctorURLGroup, Source: sourceKindURL}); !errors.Is(err, errDoctorStoreRefused) {
		t.Fatalf("history.append error = %v, want %v", err, errDoctorStoreRefused)
	}
	o.publishView(ctx)
	findings, err = o.answerDoctorCheck(runtimeCheckName)
	if err != nil {
		t.Fatalf("answerDoctorCheck failed: %v", err)
	}
	foundHist := false
	for _, f := range findings {
		if f.Code == codeAddressGroupChangeLog && f.Fix == changeLogFix {
			foundHist = true
		}
	}
	if !foundHist {
		t.Fatalf("expected %s finding in %+v", codeAddressGroupChangeLog, findings)
	}

	// Successful history write clears the change-log finding.
	delete(st.failPut, histKey)
	if err := o.history.append(ctx, testDoctorURLGroup, changeRecord{Time: now, Group: testDoctorURLGroup, Source: sourceKindURL}); err != nil {
		t.Fatalf("recovery history.append failed: %v", err)
	}
	o.clearGroupProblems(testDoctorURLGroup)
	o.publishView(ctx)
	findings, err = o.answerDoctorCheck(runtimeCheckName)
	if err != nil || len(findings) != 0 {
		t.Errorf("findings after recovery = (%+v, %v), want empty", findings, err)
	}
}

// TestDNSOutageMarkerAndEmptyFirstAnswer proves first empty NOERROR answers are
// recorded (separating never-asked from empty), transport errors record
// "unspecified" without overwriting last-good addresses, outages clear on
// recovery, and a never-answered name gains no entry from failing.
//
// VALIDATES: DNS outage marking, empty-answer recording, and failure isolation.
// PREVENTS: IPv4-only names reading as unqueried forever or outages inventing
// cache entries for never-resolved names.
func TestDNSOutageMarkerAndEmptyFirstAnswer(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 15, 14, 0, 0, 0, time.UTC)

	st := newMemStateStore()
	g := groupConfig{
		Name:     testDoctorDNSGroup,
		Source:   policygroup.SourceIdentity{Kind: sourceKindDNS, DNSNames: []string{testDoctorDNSName}},
		DNSNames: []string{testDoctorDNSName},
		TTLFloor: 60,
	}

	type stubResp struct {
		recs   []string
		ttl    uint32
		status string
		err    error
	}
	script := map[uint16]stubResp{
		mdns.TypeA:    {err: errors.New("dns unreachable")},
		mdns.TypeAAAA: {ttl: 300, status: dns.StatusSuccess.String()},
	}
	o := newOwner(st, &memNoticeSink{store: st}, func(_ context.Context, _ string, qtype uint16) ([]string, uint32, string, error) {
		r := script[qtype]
		return r.recs, r.ttl, r.status, r.err
	}, nil, nil)
	o.clock = func() time.Time { return now }
	o.cfg = ownerConfig{groups: []groupConfig{g}}

	// 1. Failure on never-answered A writes no cache entry.
	v4Key := dnsNameKey{group: testDoctorDNSGroup, name: testDoctorDNSName, family: familyV4}
	if _, err := o.refreshDNSUnit(ctx, g, v4Key); err == nil {
		t.Fatal("expected error for failing initial A lookup")
	}
	if _, seen := o.dns.get(v4Key); seen {
		t.Fatal("failure on a never-answered name must not invent a cache entry")
	}

	// 2. First empty authoritative NOERROR on AAAA IS recorded.
	v6Key := dnsNameKey{group: testDoctorDNSGroup, name: testDoctorDNSName, family: familyV6}
	if _, err := o.refreshDNSUnit(ctx, g, v6Key); err != nil {
		t.Fatalf("empty AAAA lookup failed: %v", err)
	}
	v6Entry, seen := o.dns.get(v6Key)
	if !seen {
		t.Fatal("empty authoritative AAAA answer must be recorded")
	}
	if len(v6Entry.Addresses) != 0 || v6Entry.Status != dns.StatusSuccess.String() || v6Entry.failing() {
		t.Errorf("empty AAAA entry = %+v, want empty healthy NOERROR", v6Entry)
	}

	// 3. Populate A, then hit transport error -> records status "unspecified" & FailingSince.
	script[mdns.TypeA] = stubResp{recs: []string{"192.0.2.1"}, ttl: 300, status: dns.StatusSuccess.String()}
	if _, err := o.refreshDNSUnit(ctx, g, v4Key); err != nil {
		t.Fatalf("initial positive A lookup failed: %v", err)
	}
	now = now.Add(time.Minute)
	script[mdns.TypeA] = stubResp{err: errors.New("io timeout")}
	if _, err := o.refreshDNSUnit(ctx, g, v4Key); err == nil {
		t.Fatal("expected transport error on A")
	}
	failed, _ := o.dns.get(v4Key)
	if !failed.failing() || failed.Status != savedOutageWithoutReply {
		t.Errorf("after transport error: entry = %+v, want failing with status %q", failed, savedOutageWithoutReply)
	}
	if !slices.Equal(failed.Addresses, []string{"192.0.2.1"}) {
		t.Errorf("after transport error: addresses = %v, want [192.0.2.1]", failed.Addresses)
	}

	// 4. Recovery clears FailingSince and restores NOERROR status.
	now = now.Add(time.Minute)
	script[mdns.TypeA] = stubResp{recs: []string{"192.0.2.1"}, ttl: 300, status: dns.StatusSuccess.String()}
	if _, err := o.refreshDNSUnit(ctx, g, v4Key); err != nil {
		t.Fatalf("recovery A lookup failed: %v", err)
	}
	recovered, _ := o.dns.get(v4Key)
	if recovered.failing() || recovered.Status != dns.StatusSuccess.String() {
		t.Errorf("after recovery: entry = %+v, want non-failing NOERROR", recovered)
	}
}

type keyedIssueBus struct {
	mu      sync.Mutex
	active  map[[2]string]sdk.Issue
	cleared [][2]string
}

func (k *keyedIssueBus) RaiseIssue(_ context.Context, issue sdk.Issue) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.active == nil {
		k.active = make(map[[2]string]sdk.Issue)
	}
	k.active[[2]string{issue.Code, issue.Subject}] = issue
	return nil
}

func (k *keyedIssueBus) ClearIssue(_ context.Context, code, subject string) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	key := [2]string{code, subject}
	k.cleared = append(k.cleared, key)
	delete(k.active, key)
	return nil
}

// TestRecordProblemClearsPreviousCodeOnTransition proves that when one subject
// transitions from one problem code to another (for example fetch-failed ->
// oversize) and later recovers, the previous code is cleared on the report bus
// before the replacement code is raised, leaving zero leaked active issues.
//
// VALIDATES: report-bus (code, subject) hygiene on problem code transitions.
// PREVENTS: stale report-bus codes lingering forever after recovery.
func TestRecordProblemClearsPreviousCodeOnTransition(t *testing.T) {
	st := newMemStateStore()
	bus := &keyedIssueBus{}
	o := newOwner(st, &memNoticeSink{store: st}, nil, nil, bus)

	o.recordProblem(testDoctorURLGroup, codeAddressGroupFetchFailed, errors.New("upstream 503"), "show policy address-group")
	if len(bus.active) != 1 {
		t.Fatalf("after first raise: active = %d, want 1", len(bus.active))
	}

	o.recordProblem(testDoctorURLGroup, codeAddressGroupOversize, errors.New("response exceeds 4 MiB"), "show policy address-group")
	if _, stillA := bus.active[[2]string{codeAddressGroupFetchFailed, testDoctorURLGroup}]; stillA {
		t.Fatalf("previous code %q leaked on report bus after transition to %q", codeAddressGroupFetchFailed, codeAddressGroupOversize)
	}
	if _, hasB := bus.active[[2]string{codeAddressGroupOversize, testDoctorURLGroup}]; !hasB {
		t.Fatalf("replacement code %q missing from report bus", codeAddressGroupOversize)
	}

	o.clearProblem(testDoctorURLGroup, "")
	if len(bus.active) != 0 {
		t.Fatalf("after recovery clear: %d issues still active on report bus: %v", len(bus.active), bus.active)
	}
	if !slices.Contains(bus.cleared, [2]string{codeAddressGroupFetchFailed, testDoctorURLGroup}) {
		t.Errorf("expected ClearIssue for %q, got cleared = %v", codeAddressGroupFetchFailed, bus.cleared)
	}
	if !slices.Contains(bus.cleared, [2]string{codeAddressGroupOversize, testDoctorURLGroup}) {
		t.Errorf("expected ClearIssue for %q, got cleared = %v", codeAddressGroupOversize, bus.cleared)
	}
}
