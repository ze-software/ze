// Design: docs/architecture/firewall/README.md -- Unit tests for firewall sourced policy address-group consumer
// Related: sourced_group.go -- interval-level lowering and mixed live list merging
// Related: sourced_reader.go -- notice following, two-step startup, live verify, clear barrier
// Related: applied_destinations.go -- read-only applied destination view and commands

package firewall

import (
	"context"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/configvalue"
	"github.com/ze-software/ze/internal/core/policygroup"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

var registerTestSourcedOnce sync.Once

func registerTestSourcedSources(t *testing.T) {
	t.Helper()
	registerTestSourcedOnce.Do(func() {
		registered := policygroup.RegisteredSourceNodes()
		if !slices.Contains(registered, "url") {
			_ = policygroup.RegisterSourceWithIdentity("url",
				func(_ string, _ map[string]any) ([]netip.Prefix, error) {
					return nil, errors.New("test url resolver unused")
				},
				func(group map[string]any) (policygroup.SourceIdentity, error) {
					u, _ := group["url"].(string)
					return policygroup.SourceIdentity{Kind: "url", URL: u}, nil
				},
			)
		}
		if !slices.Contains(registered, "dns") {
			_ = policygroup.RegisterSourceWithIdentity("dns",
				func(_ string, _ map[string]any) ([]netip.Prefix, error) {
					return nil, errors.New("test dns resolver unused")
				},
				func(group map[string]any) (policygroup.SourceIdentity, error) {
					names := configvalue.LeafList(group["dns"])
					slices.Sort(names)
					return policygroup.SourceIdentity{Kind: "dns", DNSNames: names}, nil
				},
			)
		}
	})
}

type memStateStore struct {
	mu       sync.Mutex
	data     map[string][]byte
	getCalls int
	getErr   map[string]error
}

func newMemStateStore() *memStateStore {
	return &memStateStore{
		data:   make(map[string][]byte),
		getErr: make(map[string]error),
	}
}

func (s *memStateStore) StateGet(_ context.Context, key string) ([]byte, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.getCalls++
	if err, ok := s.getErr[key]; ok {
		return nil, false, err
	}
	v, ok := s.data[key]
	if !ok {
		return nil, false, nil
	}
	return slices.Clone(v), true, nil
}

func (s *memStateStore) calls() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.getCalls
}

func (s *memStateStore) putRaw(key string, val []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.data[key] = slices.Clone(val)
}

func (s *memStateStore) putGeneration(gen uint32) {
	s.putRaw(policygroup.GenerationKey(), binary.BigEndian.AppendUint32(nil, gen))
}

func (s *memStateStore) putDataset(t *testing.T, group string, id policygroup.SourceIdentity, gen uint32, v4, v6 []netip.Prefix) policygroup.StoredDataset {
	t.Helper()
	ds, err := policygroup.NewDataset(policygroup.DatasetInput{
		Group:       group,
		SourceKind:  id.Kind,
		SourceKey:   id.CanonicalKey(),
		IPv4:        v4,
		IPv6:        v6,
		FetchedAt:   time.Unix(1700000000, 0).UTC(),
		ValidatedAt: time.Unix(1700000000, 0).UTC(),
	})
	require.NoError(t, err)

	buf := make([]byte, ds.EncodedLen())
	n := ds.WriteTo(buf, 0)
	require.Equal(t, len(buf), n)
	digest := policygroup.DatasetDigest(buf)
	digestHex := hex.EncodeToString(digest[:])

	ptr := policygroup.Pointer{
		Group:       group,
		Source:      id,
		Digest:      digestHex,
		Generation:  gen,
		FetchedAt:   time.Unix(1700000000, 0).UTC(),
		ValidatedAt: time.Unix(1700000000, 0).UTC(),
		LastOutcome: "ok",
	}
	ptrBytes, err := policygroup.EncodePointer(&ptr)
	require.NoError(t, err)

	s.putRaw(ptr.DatasetKey(), buf)
	s.putRaw(policygroup.PointerKey(group), ptrBytes)
	s.putGeneration(gen)

	return policygroup.StoredDataset{Pointer: ptr, Dataset: ds}
}

func (s *memStateStore) putRemoved(t *testing.T, group string, id policygroup.SourceIdentity, gen uint32) {
	t.Helper()
	ptr := policygroup.Pointer{
		Group:      group,
		Source:     id,
		Generation: gen,
		Removed:    true,
	}
	ptrBytes, err := policygroup.EncodePointer(&ptr)
	require.NoError(t, err)
	s.putRaw(policygroup.PointerKey(group), ptrBytes)
	s.putGeneration(gen)
}

type fakeIssueReporter struct {
	mu     sync.Mutex
	active map[string]sdk.Issue
	raises int
	clears int
}

func newFakeIssueReporter() *fakeIssueReporter {
	return &fakeIssueReporter{active: make(map[string]sdk.Issue)}
}

// RaiseIssue refuses what the engine refuses, its length limits included.
func (f *fakeIssueReporter) RaiseIssue(_ context.Context, input sdk.Issue) error {
	if err := rpc.ValidateReportIssue(&rpc.ReportIssueInput{
		Action:   rpc.ReportRaise,
		Severity: input.Severity,
		Code:     input.Code,
		Subject:  input.Subject,
		Message:  input.Message,
		Fix:      input.Fix,
	}); err != nil {
		return err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.raises++
	f.active[input.Code+"|"+input.Subject] = input
	return nil
}

func (f *fakeIssueReporter) ClearIssue(_ context.Context, code, subject string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.clears++
	delete(f.active, code+"|"+subject)
	return nil
}

func (f *fakeIssueReporter) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.active)
}

func (f *fakeIssueReporter) hasCode(code string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, entry := range f.active {
		if entry.Code == code {
			return true
		}
	}
	return false
}

type sourcedTestBackend struct {
	mu       sync.Mutex
	applied  []Table
	failNext error
}

func (b *sourcedTestBackend) Apply(tables []Table) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.failNext != nil {
		err := b.failNext
		b.failNext = nil
		return err
	}
	b.applied = deepCopyTables(tables)
	return nil
}

func (b *sourcedTestBackend) ListTables() ([]Table, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return deepCopyTables(b.applied), nil
}
func (b *sourcedTestBackend) Close() error                                { return nil }
func (b *sourcedTestBackend) GetCounters(string) ([]ChainCounters, error) { return nil, nil }

func (b *sourcedTestBackend) snapshot() []Table {
	b.mu.Lock()
	defer b.mu.Unlock()
	return deepCopyTables(b.applied)
}

func (b *sourcedTestBackend) setFailNext(err error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.failNext = err
}

func installRecordingBackend(t *testing.T, name string) *sourcedTestBackend {
	t.Helper()
	resetBackends()
	resetTables()
	t.Cleanup(func() {
		resetBackends()
		resetTables()
	})
	b := &sourcedTestBackend{}
	require.NoError(t, RegisterBackend(name, func() (Backend, error) { return b, nil }))
	prev := defaultBackendForAutoload
	defaultBackendForAutoload = name
	t.Cleanup(func() { defaultBackendForAutoload = prev })
	require.NoError(t, LoadBackend(name))
	return b
}

func mustTestPrefix(s string) netip.Prefix {
	return netip.MustParsePrefix(s)
}

func findTable(tables []Table, bareName string) (Table, bool) {
	want := tableNamePrefix + bareName
	for _, tbl := range tables {
		if tbl.Name == want {
			return tbl, true
		}
	}
	return Table{}, false
}

func findSet(tbl Table, name string) (Set, bool) {
	for _, s := range tbl.Sets {
		if s.Name == name {
			return s, true
		}
	}
	return Set{}, false
}

func encodeNotice(t *testing.T, group string, gen uint32) string {
	t.Helper()
	raw, err := policygroup.EncodeDatasetNotice(policygroup.DatasetNotice{
		Group:      group,
		Generation: gen,
	})
	require.NoError(t, err)
	return raw
}

// VALIDATES: AC-1, AC-25 -- firewall lowers a sourced policy address-group from
// its stored dataset into interval sets using policygroup.SetNames, preserves
// the inet IPv4/IPv6 twin, and evaluates packets against the lowered RawIntervals.
// PREVENTS: set-name drift between firewall and address-group or broken interval lowering.
func TestFirewallLowersSourcedGroupFromDataset(t *testing.T) {
	registerTestSourcedSources(t)

	v4Name, v6Name := policygroup.SetNames("spamhaus")
	assert.Equal(t, v4Name, GroupSetName(policygroup.KindAddress, familyLabelIPv4, "spamhaus"))
	assert.Equal(t, v6Name, GroupSetName(policygroup.KindAddress, familyLabelIPv6, "spamhaus"))

	store := newMemStateStore()
	id := policygroup.SourceIdentity{Kind: "url", URL: "https://lists.example.net/spamhaus.txt"}
	stored := store.putDataset(t, "spamhaus", id, 1,
		[]netip.Prefix{mustTestPrefix("198.51.100.0/24"), mustTestPrefix("203.0.113.0/24")},
		[]netip.Prefix{mustTestPrefix("2001:db8:bad::/48")},
	)

	policySec := map[string]any{
		"address-group": map[string]any{
			"spamhaus": map[string]any{
				"url": id.URL,
			},
		},
	}
	fwJSON := `{"firewall":{"backend":"test-rec","table":{"wan":{"family":"inet","chain":{"input":{"type":"filter","hook":"input","priority":"0","policy":"accept","term":[{"name":"drop-spam","when":{"source-address":"@spamhaus"},"then":{"drop":{}}}]}}}}}}`

	parsed, err := ParseFirewallConfigWithDatasets(fwJSON, policygroup.FromSection(policySec), sourcedDatasetMap{"spamhaus": stored})
	require.NoError(t, err)
	require.Len(t, parsed.Tables, 1)
	require.Len(t, parsed.SourcedTables, 1)
	assert.Empty(t, parsed.StaticTables)
	assert.Equal(t, []string{"spamhaus"}, parsed.AllSourcedGroups())

	tbl := parsed.Tables[0]
	set4, ok := findSet(tbl, v4Name)
	require.True(t, ok, "expected shared IPv4 set %s", v4Name)
	assert.True(t, set4.RawIntervals)
	assert.Equal(t, SetFlagInterval, set4.Flags)
	assert.Equal(t, "spamhaus", set4.GroupName)

	set6, ok := findSet(tbl, v6Name)
	require.True(t, ok, "expected shared IPv6 set %s", v6Name)
	assert.True(t, set6.RawIntervals)
	assert.Equal(t, SetFlagInterval, set6.Flags)

	// Both IPv4 term and _v6 twin exist in inet table.
	require.Len(t, tbl.Chains, 1)
	require.Len(t, tbl.Chains[0].Terms, 2)
	assert.Equal(t, "drop-spam", tbl.Chains[0].Terms[0].Name)
	assert.Equal(t, "drop-spam_v6", tbl.Chains[0].Terms[1].Name)

	// Trace evaluates RawIntervals accurately for both families.
	hit4, opErr := EvaluatePacket(parsed.Tables, TraceQuery{
		Table:         "wan",
		Chain:         "input",
		Protocol:      "tcp",
		SourceIP:      netip.MustParseAddr("198.51.100.42"),
		DestinationIP: netip.MustParseAddr("192.0.2.1"),
	})
	require.Nil(t, opErr)
	assert.Equal(t, "drop", hit4.Verdict)

	miss4, opErr := EvaluatePacket(parsed.Tables, TraceQuery{
		Table:         "wan",
		Chain:         "input",
		Protocol:      "tcp",
		SourceIP:      netip.MustParseAddr("192.0.2.99"),
		DestinationIP: netip.MustParseAddr("192.0.2.1"),
	})
	require.Nil(t, opErr)
	assert.Equal(t, "accept", miss4.Verdict)

	hit6, opErr := EvaluatePacket(parsed.Tables, TraceQuery{
		Table:         "wan",
		Chain:         "input",
		Protocol:      "tcp",
		SourceIP:      netip.MustParseAddr("2001:db8:bad::1"),
		DestinationIP: netip.MustParseAddr("2001:db8::1"),
	})
	require.Nil(t, opErr)
	assert.Equal(t, "drop", hit6.Verdict)
}

// VALIDATES: AC-12, AC-27 -- live OnConfigVerify refuses a candidate referencing
// a sourced group with nothing stored (naming update policy address-group),
// refuses a source-identity mismatch with the explicit staged-migration fix,
// and refuses an unreadable dataset with doctor-firewall-sourced-group-unreadable.
// Offline VerifyConfig still validates static structure without state store access.
func TestFirewallVerifyRefusesNothingStored(t *testing.T) {
	registerTestSourcedSources(t)
	_ = installRecordingBackend(t, "test-verify")

	fwJSON := `{"firewall":{"backend":"test-verify","table":{"wan":{"family":"inet","chain":{"input":{"type":"filter","hook":"input","priority":"0","policy":"accept","term":[{"name":"drop-feed","when":{"source-address":"@feed"},"then":{"drop":{}}}]}}}}}}`
	polURL1 := `{"policy":{"address-group":{"feed":{"url":"https://lists.example.net/v1.txt"}}}}`
	polURL2 := `{"policy":{"address-group":{"feed":{"url":"https://lists.example.net/v2.txt"}}}}`

	sectionsV1 := []sdk.ConfigSection{
		{Root: ConfigRoot, Data: fwJSON},
		{Root: configRootPolicy, Data: polURL1},
	}

	// Offline VerifyConfig succeeds without touching any stored dataset.
	require.NoError(t, VerifyConfig(sectionsV1))

	store := newMemStateStore()
	reader := newSourcedReader(slogutil.DiscardLogger())
	reader.bind(store, newFakeIssueReporter())

	cfgV1, err := parseAndVerifyFirewallSections(sectionsV1, nil)
	require.NoError(t, err)

	// AC-12: nothing stored yet -> refused naming update policy address-group.
	_, _, err = reader.verifyCandidate(context.Background(), cfgV1)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "address group feed has no stored members yet")
	assert.Contains(t, err.Error(), "update policy address-group feed")

	// Store v1 dataset -> verify for v1 succeeds.
	id1 := policygroup.SourceIdentity{Kind: "url", URL: "https://lists.example.net/v1.txt"}
	store.putDataset(t, "feed", id1, 1, []netip.Prefix{mustTestPrefix("198.51.100.0/24")}, nil)

	datasets, parsed, err := reader.verifyCandidate(context.Background(), cfgV1)
	require.NoError(t, err)
	require.Contains(t, datasets, "feed")
	require.Len(t, parsed.Tables, 1)

	// AC-12 survivor: an unreferenced unfetched sourced group is excluded from
	// AllSourcedGroups and accepted by verifyCandidate, whether beside a
	// referenced stored group or when no firewall term names any sourced group.
	polWithUnused := `{"policy":{"address-group":{"feed":{"url":"https://lists.example.net/v1.txt"},"unused-feed":{"url":"https://lists.example.net/unused.txt"}}}}`
	cfgWithUnused, err := parseAndVerifyFirewallSections([]sdk.ConfigSection{
		{Root: ConfigRoot, Data: fwJSON},
		{Root: configRootPolicy, Data: polWithUnused},
	}, nil)
	require.NoError(t, err)
	assert.Equal(t, []string{"feed"}, cfgWithUnused.AllSourcedGroups, "unreferenced sourced group must not appear in AllSourcedGroups")
	datasetsUnused, _, err := reader.verifyCandidate(context.Background(), cfgWithUnused)
	require.NoError(t, err, "verifyCandidate must accept an unreferenced unfetched sourced group")
	assert.Contains(t, datasetsUnused, "feed")
	assert.NotContains(t, datasetsUnused, "unused-feed")

	fwStaticOnly := `{"firewall":{"backend":"test-verify","table":{"wan":{"family":"inet","chain":{"input":{"type":"filter","hook":"input","priority":"0","policy":"accept","term":[{"name":"allow-lan","when":{"source-address":"10.0.0.0/8"},"then":{"accept":{}}}]}}}}}}`
	cfgOnlyUnused, err := parseAndVerifyFirewallSections([]sdk.ConfigSection{
		{Root: ConfigRoot, Data: fwStaticOnly},
		{Root: configRootPolicy, Data: `{"policy":{"address-group":{"unused-only":{"dns":["unused.example.net"]}}}}`},
	}, nil)
	require.NoError(t, err)
	assert.Empty(t, cfgOnlyUnused.AllSourcedGroups)
	datasetsOnlyUnused, _, err := reader.verifyCandidate(context.Background(), cfgOnlyUnused)
	require.NoError(t, err, "verifyCandidate must accept a config with only unreferenced unfetched sourced groups")
	assert.Empty(t, datasetsOnlyUnused)

	// AC-27: source changed to v2 while only v1 is stored -> refused with migration fix.
	sectionsV2 := []sdk.ConfigSection{
		{Root: ConfigRoot, Data: fwJSON},
		{Root: configRootPolicy, Data: polURL2},
	}
	cfgV2, err := parseAndVerifyFirewallSections(sectionsV2, cfgV1)
	require.NoError(t, err)
	_, _, err = reader.verifyCandidate(context.Background(), cfgV2)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "changed its source")
	assert.Contains(t, err.Error(), "update policy address-group")

	// Corrupt pointer -> refused naming unreadable code and clear+update fix.
	store.putRaw(policygroup.PointerKey("feed"), []byte(`{not-json`))
	_, _, err = reader.verifyCandidate(context.Background(), cfgV1)
	require.Error(t, err)
	assert.Contains(t, err.Error(), codeSourcedGroupUnreadable)
	assert.Contains(t, err.Error(), "clear policy address-group feed")
}

// VALIDATES: AC-2 -- firewall follows dataset notices, lowers mixed live lists
// (literal + empty standby placeholder + two sourced feeds), accepts 65,537 and
// 500,000 disjoint intervals, atomically refuses 500,001 without advancing
// appliedGen, preserves the inet twin across family changes, and retries with
// backoff on apply failure without needing another notice.
func TestFirewallFollowsNotice(t *testing.T) {
	registerTestSourcedSources(t)
	backend := installRecordingBackend(t, "test-follow")

	store := newMemStateStore()
	reporter := newFakeIssueReporter()
	reader := newSourcedReader(slogutil.DiscardLogger())
	reader.retryInitial = 20 * time.Millisecond
	reader.retryMax = 50 * time.Millisecond
	reader.bind(store, reporter)

	id1 := policygroup.SourceIdentity{Kind: "url", URL: "https://lists.example.net/feed1.txt"}
	id2 := policygroup.SourceIdentity{Kind: "url", URL: "https://lists.example.net/feed2.txt"}

	// Initial datasets: feed1 IPv4-only, feed2 IPv4-only, standby is empty placeholder.
	store.putDataset(t, "feed1", id1, 1, []netip.Prefix{mustTestPrefix("198.51.100.0/24")}, nil)
	store.putDataset(t, "feed2", id2, 2, []netip.Prefix{mustTestPrefix("198.51.101.0/24")}, nil)

	fwJSON := `{"firewall":{"backend":"test-follow","table":{"edge":{"family":"inet","chain":{"input":{"type":"filter","hook":"input","priority":"0","policy":"accept","term":[{"name":"mixed-block","when":{"source-address":["10.0.0.0/8","@standby","@feed1","@feed2"]},"then":{"drop":{}}},{"name":"lone-feed1","when":{"source-address":"@feed1"},"then":{"drop":{}}}]}}}}}}`
	polJSON := `{"policy":{"address-group":{"standby":{},"feed1":{"url":"https://lists.example.net/feed1.txt"},"feed2":{"url":"https://lists.example.net/feed2.txt"}}}}`

	sections := []sdk.ConfigSection{
		{Root: ConfigRoot, Data: fwJSON},
		{Root: configRootPolicy, Data: polJSON},
	}
	cfg, err := parseAndVerifyFirewallSections(sections, nil)
	require.NoError(t, err)
	reader.setInitialConfig(cfg)

	require.False(t, reader.reconcileInitial(context.Background()))
	assert.Equal(t, uint32(2), reader.appliedGeneration())

	applied := backend.snapshot()
	tbl, ok := findTable(applied, "edge")
	require.True(t, ok)
	// Both terms keep their inet _v6 twin even when IPv6 is currently empty.
	require.Len(t, tbl.Chains[0].Terms, 4)
	assert.Equal(t, "mixed-block", tbl.Chains[0].Terms[0].Name)
	assert.Equal(t, "mixed-block_v6", tbl.Chains[0].Terms[1].Name)
	assert.Equal(t, "lone-feed1", tbl.Chains[0].Terms[2].Name)
	assert.Equal(t, "lone-feed1_v6", tbl.Chains[0].Terms[3].Name)

	// Adjacent prefixes 198.51.100.0/24 + 198.51.101.0/24 merged into one interval in mixed set!
	mixedV4Name := mixedLiveSetName("edge", "input", "mixed-block", true, false)
	mixedSet, ok := findSet(tbl, mixedV4Name)
	require.True(t, ok)
	// Intervals: [10.0.0.0, 10.255.255.255] and [198.51.100.0, 198.51.101.255] -> 4 elements (lo, end, lo, end).
	assert.Len(t, mixedSet.Elements, 4)

	// Family shift via notice: feed1 becomes IPv6-only -> inet twin preserved, lone pg4_feed1 becomes empty!
	reader.start()
	t.Cleanup(reader.stop)

	store.putDataset(t, "feed1", id1, 3, nil, []netip.Prefix{mustTestPrefix("2001:db8:feed::/48")})
	reader.onNotice(encodeNotice(t, "feed1", 3))

	require.Eventually(t, func() bool {
		return reader.appliedGeneration() == 3
	}, 2*time.Second, 10*time.Millisecond)

	applied = backend.snapshot()
	tbl, ok = findTable(applied, "edge")
	require.True(t, ok)
	require.Len(t, tbl.Chains[0].Terms, 4)
	pg4Name, pg6Name := policygroup.SetNames("feed1")
	set4, ok := findSet(tbl, pg4Name)
	require.True(t, ok)
	assert.Empty(t, set4.Elements, "IPv4 set becomes empty when feed1 shifts to IPv6-only")
	set6, ok := findSet(tbl, pg6Name)
	require.True(t, ok)
	assert.NotEmpty(t, set6.Elements, "IPv6 set now holds 2001:db8:feed::/48")

	// Backoff retry: inject one transient Apply failure; worker retries and succeeds without another notice!
	backend.setFailNext(errors.New("transient kernel busy"))
	store.putDataset(t, "feed1", id1, 4, []netip.Prefix{mustTestPrefix("203.0.113.0/24")}, nil)
	reader.onNotice(encodeNotice(t, "feed1", 4))

	require.Eventually(t, func() bool {
		return reader.appliedGeneration() == 4
	}, 2*time.Second, 15*time.Millisecond)
	assert.False(t, reporter.hasCode(codeSourcedGroupApplyFailed), "transient apply issue clears after retry succeeds")

	// Bound checks on mixed live list: 65,537 and 500,000 pass; 500,001 refuses atomically.
	t.Run("disjoint bounds 65537 500000 pass and 500001 refuses", func(t *testing.T) {
		makeDisjoint := func(startIP uint32, count int) []netip.Prefix {
			out := make([]netip.Prefix, count)
			for i := range count {
				v := startIP + uint32(i)*2
				addr := netip.AddrFrom4([4]byte{byte(v >> 24), byte(v >> 16), byte(v >> 8), byte(v)})
				out[i] = netip.PrefixFrom(addr, 32)
			}
			return out
		}

		// 65,537 disjoint intervals in one sourced group (exceeds old 65,536 limit).
		ds65k := store.putDataset(t, "feed1", id1, 10, makeDisjoint(0x0a000000, 65537), nil)
		res65k, err := ParseFirewallConfigWithDatasets(fwJSON, policygroup.FromSection(map[string]any{
			"address-group": map[string]any{
				"standby": map[string]any{},
				"feed1":   map[string]any{"url": id1.URL},
				"feed2":   map[string]any{"url": id2.URL},
			},
		}), sourcedDatasetMap{"feed1": ds65k, "feed2": store.putDataset(t, "feed2", id2, 11, []netip.Prefix{mustTestPrefix("198.51.101.0/24")}, nil)})
		require.NoError(t, err)
		require.Len(t, res65k.Tables, 1)

		// 500,000 total disjoint across literal (1) + feed1 (250,000) + feed2 (249,999) passes!
		f1 := makeDisjoint(0x0b000002, 250000) // 11.0.0.2+ (non-adjacent to 10.0.0.0/8)
		f2 := makeDisjoint(0x0c000000, 249999) // 12.x.x.x
		ds1 := store.putDataset(t, "feed1", id1, 12, f1, nil)
		ds2 := store.putDataset(t, "feed2", id2, 13, f2, nil)
		polLookup := policygroup.FromSection(map[string]any{
			"address-group": map[string]any{
				"standby": map[string]any{},
				"feed1":   map[string]any{"url": id1.URL},
				"feed2":   map[string]any{"url": id2.URL},
			},
		})
		_, err = ParseFirewallConfigWithDatasets(fwJSON, polLookup, sourcedDatasetMap{"feed1": ds1, "feed2": ds2})
		require.NoError(t, err, "exactly 500,000 merged disjoint intervals must pass")

		// 500,001 total disjoint across literal (1) + feed1 (250,000) + feed2 (250,000) refuses atomically!
		f2Over := makeDisjoint(0x0c000000, 250000)
		ds2Over := store.putDataset(t, "feed2", id2, 14, f2Over, nil)
		_, err = ParseFirewallConfigWithDatasets(fwJSON, polLookup, sourcedDatasetMap{"feed1": ds1, "feed2": ds2Over})
		require.Error(t, err, "500,001 merged disjoint intervals must be refused")
		assert.Contains(t, err.Error(), "500000")
	})
}

// VALIDATES: AC-22 -- when a notice arrives with a generation gap (> appliedGen+1),
// firewall re-reads all referenced pointers so the skipped group's update is applied.
func TestFirewallGenerationGapReadsAll(t *testing.T) {
	registerTestSourcedSources(t)
	backend := installRecordingBackend(t, "test-gap")

	store := newMemStateStore()
	reader := newSourcedReader(slogutil.DiscardLogger())
	reader.bind(store, newFakeIssueReporter())

	idA := policygroup.SourceIdentity{Kind: "url", URL: "https://lists.example.net/a.txt"}
	idB := policygroup.SourceIdentity{Kind: "url", URL: "https://lists.example.net/b.txt"}
	store.putDataset(t, "alpha", idA, 1, []netip.Prefix{mustTestPrefix("198.51.100.0/24")}, nil)
	store.putDataset(t, "beta", idB, 2, []netip.Prefix{mustTestPrefix("203.0.113.0/24")}, nil)

	fwJSON := `{"firewall":{"backend":"test-gap","table":{"wan":{"family":"inet","chain":{"input":{"type":"filter","hook":"input","priority":"0","policy":"accept","term":[{"name":"t-a","when":{"source-address":"@alpha"},"then":{"drop":{}}},{"name":"t-b","when":{"source-address":"@beta"},"then":{"drop":{}}}]}}}}}}`
	polJSON := `{"policy":{"address-group":{"alpha":{"url":"https://lists.example.net/a.txt"},"beta":{"url":"https://lists.example.net/b.txt"}}}}`

	cfg, err := parseAndVerifyFirewallSections([]sdk.ConfigSection{
		{Root: ConfigRoot, Data: fwJSON},
		{Root: configRootPolicy, Data: polJSON},
	}, nil)
	require.NoError(t, err)
	reader.setInitialConfig(cfg)
	require.False(t, reader.reconcileInitial(context.Background()))
	assert.Equal(t, uint32(2), reader.appliedGeneration())

	// Alpha updates at gen 3 (notice LOST!), beta updates at gen 4 (notice delivered).
	store.putDataset(t, "alpha", idA, 3, []netip.Prefix{mustTestPrefix("192.0.2.0/24")}, nil)
	store.putDataset(t, "beta", idB, 4, []netip.Prefix{mustTestPrefix("203.0.113.128/25")}, nil)

	reader.start()
	t.Cleanup(reader.stop)
	reader.onNotice(encodeNotice(t, "beta", 4))

	require.Eventually(t, func() bool {
		return reader.appliedGeneration() == 4
	}, 2*time.Second, 10*time.Millisecond)

	applied := backend.snapshot()
	tbl, ok := findTable(applied, "wan")
	require.True(t, ok)
	alphaSetName, _ := policygroup.SetNames("alpha")
	alphaSet, ok := findSet(tbl, alphaSetName)
	require.True(t, ok)
	require.NotEmpty(t, alphaSet.Elements)
	assert.Equal(t, "192.0.2.0", alphaSet.Elements[0].Value, "missed alpha update at gen 3 must be picked up via gap recovery")
}

// VALIDATES: AC-26 -- on first boot with nothing stored, static tables apply
// immediately while sourced tables are held back with doctor + report-bus
// diagnostics; when the first dataset notice arrives, the sourced table is
// programmed with no commit and the diagnostics clear.
func TestFirewallFirstBootHoldsBackThenPrograms(t *testing.T) {
	registerTestSourcedSources(t)
	backend := installRecordingBackend(t, "test-boot")

	store := newMemStateStore()
	reporter := newFakeIssueReporter()
	reader := newSourcedReader(slogutil.DiscardLogger())
	reader.bind(store, reporter)

	fwJSON := `{"firewall":{"backend":"test-boot","table":{"static_tbl":{"family":"inet","chain":{"input":{"type":"filter","hook":"input","priority":"0","policy":"accept","term":[{"name":"allow-lan","when":{"source-address":"10.0.0.0/8"},"then":{"accept":{}}}]}}},"sourced_tbl":{"family":"inet","chain":{"input":{"type":"filter","hook":"input","priority":"0","policy":"accept","term":[{"name":"block-bad","when":{"source-address":"@badlist"},"then":{"drop":{}}}]}}}}}}`
	polJSON := `{"policy":{"address-group":{"badlist":{"url":"https://lists.example.net/bad.txt"}}}}`

	sections := []sdk.ConfigSection{
		{Root: ConfigRoot, Data: fwJSON},
		{Root: configRootPolicy, Data: polJSON},
	}

	var activeCfg atomic.Pointer[firewallConfig]
	require.NoError(t, configureAtStart(sections, &activeCfg, nil, slogutil.DiscardLogger()))
	reader.setInitialConfig(activeCfg.Load())

	// Step A applied static_tbl immediately without touching store.
	applied := backend.snapshot()
	_, hasStatic := findTable(applied, "static_tbl")
	_, hasSourced := findTable(applied, "sourced_tbl")
	assert.True(t, hasStatic, "static table must be applied in Step A")
	assert.False(t, hasSourced, "sourced table must not be applied in Step A")
	assert.Equal(t, 0, store.calls(), "Step A must make zero StateGet calls")

	// Step B: nothing stored -> sourced_tbl held back, doctor & report-bus report pending.
	reader.reconcileInitial(context.Background())
	applied = backend.snapshot()
	_, hasStatic = findTable(applied, "static_tbl")
	_, hasSourced = findTable(applied, "sourced_tbl")
	assert.True(t, hasStatic)
	assert.False(t, hasSourced, "sourced table stays held back when nothing is stored")

	diags, err := reader.answerDoctorCheck(sourcedGroupsDoctorCheckDecl().Name)
	require.NoError(t, err)
	require.Len(t, diags, 1)
	assert.Equal(t, codeSourcedGroupPending, diags[0].Code)
	assert.Contains(t, diags[0].Message, "sourced_tbl")
	assert.Contains(t, diags[0].Message, "badlist")
	assert.Contains(t, diags[0].Fix, "update policy address-group badlist")
	assert.True(t, reporter.hasCode(codeSourcedGroupPending))

	// First dataset stored -> notice arrives -> sourced_tbl programmed with NO commit!
	reader.start()
	t.Cleanup(reader.stop)

	id := policygroup.SourceIdentity{Kind: "url", URL: "https://lists.example.net/bad.txt"}
	store.putDataset(t, "badlist", id, 1, []netip.Prefix{mustTestPrefix("198.51.100.0/24")}, nil)
	reader.onNotice(encodeNotice(t, "badlist", 1))

	require.Eventually(t, func() bool {
		cur := backend.snapshot()
		_, ok := findTable(cur, "sourced_tbl")
		return ok
	}, 2*time.Second, 10*time.Millisecond)

	diags, err = reader.answerDoctorCheck(sourcedGroupsDoctorCheckDecl().Name)
	require.NoError(t, err)
	assert.Empty(t, diags, "pending doctor finding must clear once sourced table is programmed")
	assert.Equal(t, 0, reporter.count(), "report-bus issue must clear once sourced table is programmed")
}

// VALIDATES: a table held back by a group whose source is not fully written
// reports the source owner's own commands, in the doctor finding and on the
// report bus.
// PREVENTS: recommending `update policy address-group`, which is refused until
// the missing sources are written, and losing the warning because the report bus
// refuses a long fix.
func TestFirewallHeldTableNamesOwnersFixForPartialSource(t *testing.T) {
	registerTestSourcedSources(t)
	_ = installRecordingBackend(t, "test-partial")

	// Ten lines, as for a country group with no registry written.
	ownerFix := strings.TrimSuffix(strings.Repeat("set test source missing-one url https://lists.example.net/one\n     ", 10), "\n     ")
	require.Greater(t, len(ownerFix), rpc.ReportFixMax)
	fwJSON := `{"firewall":{"backend":"test-partial","table":{"sourced_tbl":{"family":"inet","chain":{"input":{"type":"filter","hook":"input","priority":"0","policy":"accept","term":[{"name":"block-bad","when":{"source-address":"@badlist"},"then":{"drop":{}}}]}}}}}}`
	polJSON := `{"policy":{"address-group":{"badlist":{"url":"https://lists.example.net/bad.txt"}}}}`

	var activeCfg atomic.Pointer[firewallConfig]
	require.NoError(t, configureAtStart([]sdk.ConfigSection{
		{Root: ConfigRoot, Data: fwJSON},
		{Root: configRootPolicy, Data: polJSON},
	}, &activeCfg, nil, slogutil.DiscardLogger()))
	cfg := activeCfg.Load()
	cfg.SourcedIdentities["badlist"] = policygroup.SourceIdentity{
		Kind: "url",
		Partial: &policygroup.PartialSource{
			BaseKey:           "badlist",
			MissingSubSources: []string{"missing-one"},
			Fix:               ownerFix,
		},
	}

	reporter := newFakeIssueReporter()
	reader := newSourcedReader(slogutil.DiscardLogger())
	reader.bind(newMemStateStore(), reporter)
	reader.setInitialConfig(cfg)
	reader.reconcileInitial(context.Background())

	diags, err := reader.answerDoctorCheck(sourcedGroupsDoctorCheckDecl().Name)
	require.NoError(t, err)
	require.Len(t, diags, 1)
	assert.Equal(t, codeSourcedGroupPending, diags[0].Code)
	assert.Equal(t, ownerFix, diags[0].Fix)
	raised, onBus := reporter.active[codeSourcedGroupPending+"|table sourced_tbl"]
	require.True(t, onBus, "the warning must reach the report bus")
	assert.Equal(t, "show doctor", raised.Fix)
}

// VALIDATES: Two-step startup strictly separates OnConfigure (Step A: static
// tables only, zero StateGet) from OnStarted (Step B: reads stored datasets
// and programs sourced tables).
func TestFirewallTwoStepStartupOnConfigureThenOnStarted(t *testing.T) {
	registerTestSourcedSources(t)
	backend := installRecordingBackend(t, "test-twostep")

	store := newMemStateStore()
	id := policygroup.SourceIdentity{Kind: "url", URL: "https://lists.example.net/pre.txt"}
	store.putDataset(t, "preloaded", id, 5, []netip.Prefix{mustTestPrefix("203.0.113.0/24")}, nil)

	fwJSON := `{"firewall":{"backend":"test-twostep","table":{"base":{"family":"inet","chain":{"input":{"type":"filter","hook":"input","priority":"0","policy":"accept","term":[{"name":"allow-mgmt","when":{"source-address":"192.0.2.0/24"},"then":{"accept":{}}}]}}},"dyn":{"family":"inet","chain":{"input":{"type":"filter","hook":"input","priority":"0","policy":"accept","term":[{"name":"drop-pre","when":{"source-address":"@preloaded"},"then":{"drop":{}}}]}}}}}}`
	polJSON := `{"policy":{"address-group":{"preloaded":{"url":"https://lists.example.net/pre.txt"}}}}`

	sections := []sdk.ConfigSection{
		{Root: ConfigRoot, Data: fwJSON},
		{Root: configRootPolicy, Data: polJSON},
	}

	var activeCfg atomic.Pointer[firewallConfig]
	require.NoError(t, configureAtStart(sections, &activeCfg, nil, slogutil.DiscardLogger()))
	assert.Equal(t, 0, store.calls(), "Step A OnConfigure must never call StateGet")

	applied := backend.snapshot()
	_, hasBase := findTable(applied, "base")
	_, hasDyn := findTable(applied, "dyn")
	assert.True(t, hasBase)
	assert.False(t, hasDyn)

	// Step B: OnStarted binds reader and runs reconcileInitial -> dyn programmed!
	reader := newSourcedReader(slogutil.DiscardLogger())
	reader.setInitialConfig(activeCfg.Load())
	reader.bind(store, newFakeIssueReporter())
	require.False(t, reader.reconcileInitial(context.Background()))
	assert.Greater(t, store.calls(), 0, "Step B OnStarted must read from state store")

	applied = backend.snapshot()
	_, hasBase = findTable(applied, "base")
	_, hasDyn = findTable(applied, "dyn")
	assert.True(t, hasBase)
	assert.True(t, hasDyn)
	assert.Equal(t, uint32(5), reader.appliedGeneration())
}

// VALIDATES: inverted sourced groups store raw prefixes and complement at the
// interval level; full-family cover (0.0.0.0/0) preserves IPv4 for Decision 3
// with an empty interval set matching nobody; complete DNS negative
// (RawFamilies == 0) under invert yes NEVER turns into a universal match.
func TestInvertedStoredGroup(t *testing.T) {
	registerTestSourcedSources(t)

	store := newMemStateStore()
	idURL := policygroup.SourceIdentity{Kind: "url", URL: "https://lists.example.net/all.txt"}
	idDNS := policygroup.SourceIdentity{Kind: "dns", DNSNames: []string{"nxdomain.example.invalid"}}

	// 1. Standard inverted IPv4 group: raw 10.0.0.0/8 -> complement matches outside 10/8.
	dsBasic := store.putDataset(t, "corp", idURL, 1, []netip.Prefix{mustTestPrefix("10.0.0.0/8")}, nil)
	fwIPv4 := `{"firewall":{"backend":"kernel","table":{"wan":{"family":"ip","chain":{"input":{"type":"filter","hook":"input","priority":"0","policy":"accept","term":[{"name":"drop-non-corp","when":{"source-address":"@corp"},"then":{"drop":{}}}]}}}}}}`
	polInv := policygroup.FromSection(map[string]any{
		"address-group": map[string]any{
			"corp": map[string]any{"url": idURL.URL, "invert": "yes"},
		},
	})
	parsed, err := ParseFirewallConfigWithDatasets(fwIPv4, polInv, sourcedDatasetMap{"corp": dsBasic})
	require.NoError(t, err)

	inside, opErr := EvaluatePacket(parsed.Tables, TraceQuery{
		Table: "wan", Chain: "input", Protocol: "tcp",
		SourceIP: netip.MustParseAddr("10.1.2.3"), DestinationIP: netip.MustParseAddr("192.0.2.1"),
	})
	require.Nil(t, opErr)
	assert.Equal(t, "accept", inside.Verdict, "inside raw 10.0.0.0/8 must NOT match inverted drop term")

	outside, opErr := EvaluatePacket(parsed.Tables, TraceQuery{
		Table: "wan", Chain: "input", Protocol: "tcp",
		SourceIP: netip.MustParseAddr("198.51.100.1"), DestinationIP: netip.MustParseAddr("192.0.2.1"),
	})
	require.Nil(t, opErr)
	assert.Equal(t, "drop", outside.Verdict, "outside raw 10.0.0.0/8 must match inverted drop term")

	// 2. Full cover 0.0.0.0/0 with invert yes keeps IPv4 present for Decision 3
	// (allowed in family ip table) and lowers to empty interval set matching nobody.
	dsFull := store.putDataset(t, "corp", idURL, 2, []netip.Prefix{mustTestPrefix("0.0.0.0/0")}, nil)
	parsedFull, err := ParseFirewallConfigWithDatasets(fwIPv4, polInv, sourcedDatasetMap{"corp": dsFull})
	require.NoError(t, err, "inverted 0.0.0.0/0 keeps HasIPv4=true for Decision 3")
	v4SetName, _ := policygroup.SetNames("corp")
	fullSet, ok := findSet(parsedFull.Tables[0], v4SetName)
	require.True(t, ok)
	assert.Empty(t, fullSet.Elements, "complement of 0.0.0.0/0 must be empty matching nobody")

	// 3. Complete DNS negative (RawFamilies == 0) with invert yes MUST NOT become universal match.
	dsNeg := store.putDataset(t, "negdns", idDNS, 3, nil, nil)
	assert.Equal(t, uint8(0), dsNeg.Dataset.RawFamilies())
	fwNeg := `{"firewall":{"backend":"kernel","table":{"wan":{"family":"inet","chain":{"input":{"type":"filter","hook":"input","priority":"0","policy":"accept","term":[{"name":"drop-neg","when":{"source-address":"@negdns"},"then":{"drop":{}}}]}}}}}}`
	polNeg := policygroup.FromSection(map[string]any{
		"address-group": map[string]any{
			"negdns": map[string]any{"dns": []any{"nxdomain.example.invalid"}, "invert": "yes"},
		},
	})
	parsedNeg, err := ParseFirewallConfigWithDatasets(fwNeg, polNeg, sourcedDatasetMap{"negdns": dsNeg})
	require.NoError(t, err)
	neg4Name, neg6Name := policygroup.SetNames("negdns")
	negSet4, ok := findSet(parsedNeg.Tables[0], neg4Name)
	require.True(t, ok)
	assert.Empty(t, negSet4.Elements, "complete DNS negative under invert yes must match nobody in IPv4")
	negSet6, ok := findSet(parsedNeg.Tables[0], neg6Name)
	require.True(t, ok)
	assert.Empty(t, negSet6.Elements, "complete DNS negative under invert yes must match nobody in IPv6")
}

// VALIDATES: complementing a single IPv6 /128 address at the interval level
// yields exactly 2 closed intervals (not 128 prefixes) and omits IntervalEnd on
// the upper interval reaching ffff:ffff:ffff:ffff:ffff:ffff:ffff:ffff.
func TestIntervalComplementIPv6NoPrefixBlowup(t *testing.T) {
	registerTestSourcedSources(t)

	store := newMemStateStore()
	id := policygroup.SourceIdentity{Kind: "url", URL: "https://lists.example.net/v6host.txt"}
	ds := store.putDataset(t, "v6host", id, 1, nil, []netip.Prefix{mustTestPrefix("2001:db8::1/128")})

	fwJSON := `{"firewall":{"backend":"kernel","table":{"wan6":{"family":"ip6","chain":{"input":{"type":"filter","hook":"input","priority":"0","policy":"accept","term":[{"name":"drop-other","when":{"source-address":"@v6host"},"then":{"drop":{}}}]}}}}}}`
	pol := policygroup.FromSection(map[string]any{
		"address-group": map[string]any{
			"v6host": map[string]any{"url": id.URL, "invert": "yes"},
		},
	})
	parsed, err := ParseFirewallConfigWithDatasets(fwJSON, pol, sourcedDatasetMap{"v6host": ds})
	require.NoError(t, err)

	_, v6SetName := policygroup.SetNames("v6host")
	set6, ok := findSet(parsed.Tables[0], v6SetName)
	require.True(t, ok)
	assert.True(t, set6.RawIntervals)
	// Interval 1: [::, 2001:db8::] -> 2 elements (lo="::", end="2001:db8::1").
	// Interval 2: [2001:db8::2, ffff:...ffff] -> 1 element (lo="2001:db8::2", no IntervalEnd at max address!).
	require.Len(t, set6.Elements, 3)
	assert.Equal(t, "::", set6.Elements[0].Value)
	assert.False(t, set6.Elements[0].IntervalEnd)
	assert.Equal(t, "2001:db8::1", set6.Elements[1].Value)
	assert.True(t, set6.Elements[1].IntervalEnd)
	assert.Equal(t, "2001:db8::2", set6.Elements[2].Value)
	assert.False(t, set6.Elements[2].IntervalEnd)

	// Trace confirms 2001:db8::1 is excluded and neighbors match.
	excluded, opErr := EvaluatePacket(parsed.Tables, TraceQuery{
		Table: "wan6", Chain: "input", Protocol: "tcp",
		SourceIP: netip.MustParseAddr("2001:db8::1"), DestinationIP: netip.MustParseAddr("2001:db8::9"),
	})
	require.Nil(t, opErr)
	assert.Equal(t, "accept", excluded.Verdict)

	matched, opErr := EvaluatePacket(parsed.Tables, TraceQuery{
		Table: "wan6", Chain: "input", Protocol: "tcp",
		SourceIP: netip.MustParseAddr("ffff:ffff:ffff:ffff:ffff:ffff:ffff:ffff"), DestinationIP: netip.MustParseAddr("2001:db8::9"),
	})
	require.Nil(t, opErr)
	assert.Equal(t, "drop", matched.Verdict)
}

// VALIDATES: AC-17 -- synchronous `request firewall address-group clear-barrier`
// reconciles even if the clear notice was missed, withdraws affected firewall
// tables via ApplyAll, marks them held-back in `show firewall applied-destinations`,
// fails loudly if ApplyAll fails, and is idempotent on retries.
func TestFirewallClearBarrier(t *testing.T) {
	registerTestSourcedSources(t)
	backend := installRecordingBackend(t, "test-barrier")

	store := newMemStateStore()
	reporter := newFakeIssueReporter()
	reader := newSourcedReader(slogutil.DiscardLogger())
	reader.bind(store, reporter)

	id := policygroup.SourceIdentity{Kind: "url", URL: "https://lists.example.net/clearme.txt"}
	store.putDataset(t, "clearme", id, 1, []netip.Prefix{mustTestPrefix("198.51.100.0/24")}, nil)

	fwJSON := `{"firewall":{"backend":"test-barrier","table":{"static_keep":{"family":"inet","chain":{"input":{"type":"filter","hook":"input","priority":"0","policy":"accept","term":[{"name":"ok","when":{"source-address":"10.0.0.0/8"},"then":{"accept":{}}}]}}},"dyn_clear":{"family":"inet","chain":{"forward":{"type":"filter","hook":"forward","priority":"0","policy":"drop","term":[{"name":"to-clearme","when":{"destination-address":"@clearme"},"then":{"accept":{}}}]}}}}}}`
	polJSON := `{"policy":{"address-group":{"clearme":{"url":"https://lists.example.net/clearme.txt"}}}}`

	cfg, err := parseAndVerifyFirewallSections([]sdk.ConfigSection{
		{Root: ConfigRoot, Data: fwJSON},
		{Root: configRootPolicy, Data: polJSON},
	}, nil)
	require.NoError(t, err)
	reader.setInitialConfig(cfg)
	require.False(t, reader.reconcileInitial(context.Background()))

	applied := backend.snapshot()
	_, hasDyn := findTable(applied, "dyn_clear")
	require.True(t, hasDyn)

	// Applied destinations reports concrete intervals before clear.
	viewBefore := reader.appliedDestinations()
	assert.Equal(t, uint32(1), viewBefore.Generation)
	require.Len(t, viewBefore.Tables, 1)
	assert.False(t, viewBefore.Tables[0].HeldBack)
	require.Len(t, viewBefore.Tables[0].Terms, 1)
	assert.Equal(t, "to-clearme", viewBefore.Tables[0].Terms[0].Term)
	require.Len(t, viewBefore.Tables[0].Terms[0].IntervalsV4, 1)
	assert.Equal(t, "198.51.100.0", viewBefore.Tables[0].Terms[0].IntervalsV4[0].Lo)
	assert.Equal(t, "198.51.100.255", viewBefore.Tables[0].Terms[0].IntervalsV4[0].Hi)

	// Write removal tombstone at gen 2 WITHOUT sending a notice!
	store.putRemoved(t, "clearme", id, 2)

	// Failure path: ApplyAll fails -> clear-barrier MUST return error!
	backend.setFailNext(errors.New("nftables commit failed"))
	status, _, err := handleFirewallPluginCommand(context.Background(), reader, cmdClearBarrier, []string{"group", "clearme", "generation", "2"})
	require.Error(t, err)
	assert.Equal(t, pluginCmdStatusError, status)

	// Retry succeeds: dyn_clear is withdrawn while static_keep remains applied!
	status, payload, err := handleFirewallPluginCommand(context.Background(), reader, cmdClearBarrier, []string{"group", "clearme", "generation", "2"})
	require.NoError(t, err)
	assert.Equal(t, pluginCmdStatusDone, status)
	res, ok := payload.(clearBarrierResult)
	require.True(t, ok)
	assert.Equal(t, "clearme", res.Group)
	assert.Equal(t, uint32(2), res.Generation)
	assert.Equal(t, []string{"dyn_clear"}, res.WithdrawnTables)

	applied = backend.snapshot()
	_, hasKeep := findTable(applied, "static_keep")
	_, hasDyn = findTable(applied, "dyn_clear")
	assert.True(t, hasKeep, "unrelated static table must stay applied")
	assert.False(t, hasDyn, "affected sourced table must be withdrawn")

	// Applied destinations now marks dyn_clear held back.
	viewAfter := reader.appliedDestinations()
	assert.Equal(t, uint32(2), viewAfter.Generation)
	require.Len(t, viewAfter.Tables, 1)
	assert.True(t, viewAfter.Tables[0].HeldBack)
	assert.Equal(t, []string{"clearme"}, viewAfter.Tables[0].HeldGroups)

	// Idempotent second call at same generation still succeeds.
	status, _, err = handleFirewallPluginCommand(context.Background(), reader, cmdClearBarrier, []string{"group", "clearme", "generation", "2"})
	require.NoError(t, err)
	assert.Equal(t, pluginCmdStatusDone, status)
}

type blockingStateStore struct {
	*memStateStore
	entered chan struct{}
	release chan struct{}
	once    sync.Once
}

func (b *blockingStateStore) StateGet(ctx context.Context, key string) ([]byte, bool, error) {
	b.once.Do(func() {
		close(b.entered)
		<-b.release
	})
	return b.memStateStore.StateGet(ctx, key)
}

// VALIDATES: live reload applyAndInstallVerifiedConfig and rollbackAndRestoreSnapshot
// serialize under sourcedReader.passMu so an in-flight notice pass for cfg1
// cannot overwrite cfg2 in the backend or table registry after reload, and
// rollback restores cfg1 atomically under the same lock.
func TestSourcedReloadAndRollbackSerializeWithNoticePass(t *testing.T) {
	registerTestSourcedSources(t)
	backend := installRecordingBackend(t, "test-reload-race")

	mem := newMemStateStore()
	reporter := newFakeIssueReporter()
	reader := newSourcedReader(slogutil.DiscardLogger())
	reader.bind(mem, reporter)

	id := policygroup.SourceIdentity{Kind: "url", URL: "https://lists.example.net/race.txt"}
	mem.putDataset(t, "race", id, 1, []netip.Prefix{mustTestPrefix("198.51.100.0/24")}, nil)

	fwV1 := `{"firewall":{"backend":"test-reload-race","table":{"edge_v1":{"family":"inet","chain":{"input":{"type":"filter","hook":"input","priority":"0","policy":"accept","term":[{"name":"drop-race","when":{"source-address":"@race"},"then":{"drop":{}}}]}}}}}}`
	fwV2 := `{"firewall":{"backend":"test-reload-race","table":{"edge_v2":{"family":"inet","chain":{"input":{"type":"filter","hook":"input","priority":"0","policy":"accept","term":[{"name":"drop-race","when":{"source-address":"@race"},"then":{"drop":{}}}]}}}}}}`
	polJSON := `{"policy":{"address-group":{"race":{"url":"https://lists.example.net/race.txt"}}}}`

	cfg1, err := parseAndVerifyFirewallSections([]sdk.ConfigSection{
		{Root: ConfigRoot, Data: fwV1},
		{Root: configRootPolicy, Data: polJSON},
	}, nil)
	require.NoError(t, err)
	reader.setInitialConfig(cfg1)
	require.False(t, reader.reconcileInitial(context.Background()))

	// Verify candidate cfg2 against stored dataset at gen 1.
	cfg2, err := parseAndVerifyFirewallSections([]sdk.ConfigSection{
		{Root: ConfigRoot, Data: fwV2},
		{Root: configRootPolicy, Data: polJSON},
	}, cfg1)
	require.NoError(t, err)
	datasets2, parsed2, err := reader.verifyCandidate(context.Background(), cfg2)
	require.NoError(t, err)
	cfg2.attachLoweredSourced(parsed2, datasets2)

	// Publish gen 2 dataset and swap in a blocking store so an in-flight notice
	// pass holds passMu inside StateGet while cfg2 reload begins.
	mem.putDataset(t, "race", id, 2, []netip.Prefix{mustTestPrefix("203.0.113.0/24")}, nil)
	blocking := &blockingStateStore{
		memStateStore: mem,
		entered:       make(chan struct{}),
		release:       make(chan struct{}),
	}
	reader.bind(blocking, reporter)

	passDone := make(chan struct{})
	go func() {
		defer close(passDone)
		reader.executePass(context.Background(), sourcedPassReq{
			groups:      map[string]struct{}{"race": {}},
			generations: []uint32{2},
		})
	}()
	<-blocking.entered

	reloadDone := make(chan sourcedSnapshot, 1)
	reloadErr := make(chan error, 1)
	go func() {
		snap, applyErr := reader.applyAndInstallVerifiedConfig(context.Background(), cfg2)
		if applyErr != nil {
			reloadErr <- applyErr
			return
		}
		reloadDone <- snap
	}()

	// Give reload goroutine a moment to contend on passMu, then release the
	// notice pass. Because reload acquires passMu before registering/applying
	// cfg2, the notice pass finishes applying cfg1 first and cfg2 wins cleanly.
	time.Sleep(15 * time.Millisecond)
	close(blocking.release)
	<-passDone

	var prevSnap sourcedSnapshot
	select {
	case err := <-reloadErr:
		require.NoError(t, err)
	case prevSnap = <-reloadDone:
	}

	applied := backend.snapshot()
	_, hasV1 := findTable(applied, "edge_v1")
	_, hasV2 := findTable(applied, "edge_v2")
	assert.False(t, hasV1, "in-flight cfg1 notice pass must not survive reload to cfg2")
	assert.True(t, hasV2, "cfg2 table must be the applied ruleset after serialized reload")

	// Now roll back atomically under passMu and verify cfg1 (with gen 2 dataset
	// that prevSnap captured after the notice pass finished) is restored.
	require.NoError(t, reader.rollbackAndRestoreSnapshot(context.Background(), cfg1, prevSnap))
	applied = backend.snapshot()
	_, hasV1 = findTable(applied, "edge_v1")
	_, hasV2 = findTable(applied, "edge_v2")
	assert.True(t, hasV1, "rollback must restore edge_v1")
	assert.False(t, hasV2, "rollback must remove edge_v2")
	assert.Equal(t, uint32(2), reader.appliedGeneration())
}

// VALIDATES: AC-4 -- 4,096 disjoint IPv6 prefixes with invert yes lower at the
// half-open interval level to at most N+1 intervals (and at most 2*(N+1)
// boundary markers), never CIDR-decomposing into hundreds of thousands of
// prefixes, and evaluate excluded and included addresses accurately.
// PREVENTS: IPv6 complement prefix blowup exceeding the 500,000 cap.
func TestGeoIPInvertLargeIPv6IntervalCount(t *testing.T) {
	registerTestSourcedSources(t)

	const prefixCount = 4096
	prefixes := make([]netip.Prefix, prefixCount)
	for i := range prefixCount {
		var addrBytes [16]byte
		addrBytes[0] = 0x20
		addrBytes[1] = 0x01
		addrBytes[2] = 0x0d
		addrBytes[3] = 0xb8
		binary.BigEndian.PutUint16(addrBytes[4:6], uint16(i*2))
		prefixes[i] = netip.PrefixFrom(netip.AddrFrom16(addrBytes), 48)
	}

	store := newMemStateStore()
	id := policygroup.SourceIdentity{Kind: "url", URL: "https://lists.example.net/large-v6.txt"}
	ds := store.putDataset(t, "large-v6", id, 1, nil, prefixes)

	groups := policygroup.FromSection(map[string]any{
		"address-group": map[string]any{
			"large-v6": map[string]any{"url": id.URL, "invert": "yes"},
		},
	})
	datasets := sourcedDatasetMap{"large-v6": ds}

	resolved, err := ResolveAddressLeafWithDatasets(leafSourceAddr, []string{"@large-v6"}, groups, datasets)
	require.NoError(t, err)
	assert.LessOrEqual(t, len(resolved.IntervalsV6), prefixCount+1, "interval complement must stay at most N+1")
	assert.Equal(t, prefixCount+1, len(resolved.IntervalsV6))

	fwJSON := `{"firewall":{"backend":"kernel","table":{"wan6":{"family":"ip6","chain":{"input":{"type":"filter","hook":"input","priority":"0","policy":"accept","term":[{"name":"drop-outside","when":{"source-address":"@large-v6"},"then":{"drop":{}}}]}}}}}}`
	parsed, err := ParseFirewallConfigWithDatasets(fwJSON, groups, datasets)
	require.NoError(t, err)
	require.Len(t, parsed.Tables, 1)

	_, v6SetName := policygroup.SetNames("large-v6")
	set6, ok := findSet(parsed.Tables[0], v6SetName)
	require.True(t, ok)
	assert.True(t, set6.RawIntervals)
	assert.Equal(t, SetFlagInterval, set6.Flags)
	assert.LessOrEqual(t, len(set6.Elements), 2*(prefixCount+1), "boundary markers must stay at most 2*(N+1)")
	assert.Equal(t, 2*(prefixCount+1)-1, len(set6.Elements), "final interval to ffff:...ffff omits IntervalEnd")

	for _, excludedIP := range []string{"2001:db8:0::1", "2001:db8:1ffe::1"} {
		res, opErr := EvaluatePacket(parsed.Tables, TraceQuery{
			Table: "wan6", Chain: "input", Protocol: "tcp",
			SourceIP: netip.MustParseAddr(excludedIP), DestinationIP: netip.MustParseAddr("2001:db8:9999::1"),
		})
		require.Nil(t, opErr)
		assert.Equal(t, "accept", res.Verdict, "%s is inside raw prefixes and must not match inverted drop", excludedIP)
	}
	for _, includedIP := range []string{"2001:db7::1", "2001:db8:1::1", "2001:db9::1"} {
		res, opErr := EvaluatePacket(parsed.Tables, TraceQuery{
			Table: "wan6", Chain: "input", Protocol: "tcp",
			SourceIP: netip.MustParseAddr(includedIP), DestinationIP: netip.MustParseAddr("2001:db8:9999::1"),
		})
		require.Nil(t, opErr)
		assert.Equal(t, "drop", res.Verdict, "%s is outside raw prefixes and must match inverted drop", includedIP)
	}
}

var registerTestExtraSectionOnce sync.Once

const (
	testExtraSourceNode = "ext-mirror"
	testExtraConfigRoot = "test/ext-source"
)

func registerTestExtraSectionSource(t *testing.T) {
	t.Helper()
	registerTestExtraSectionOnce.Do(func() {
		registered := policygroup.RegisteredSourceNodes()
		if !slices.Contains(registered, testExtraSourceNode) {
			_ = policygroup.RegisterSourceWithSectionsIdentity(
				testExtraSourceNode,
				func(_ string, _ map[string]any) ([]netip.Prefix, error) {
					return nil, errors.New("test ext-mirror resolver unused")
				},
				func(group map[string]any, extraSections map[string]map[string]any) (policygroup.SourceIdentity, error) {
					tag, _ := group[testExtraSourceNode].(string)
					mirror := "default"
					if sec := extraSections[testExtraConfigRoot]; sec != nil {
						if m, ok := sec["mirror"].(string); ok && m != "" {
							mirror = m
						}
					}
					return policygroup.SourceIdentity{
						Kind: testExtraSourceNode,
						Key:  tag + "|" + mirror,
					}, nil
				},
			)
		}
		// The root's owner adds it to each reader, as address-group's init() does.
		readers := policygroup.RegisterExtraConfigRead(testExtraConfigRoot)
		require.Contains(t, readers, ConfigRoot, "the firewall must register as a reader of extra config roots")
		for _, reader := range readers {
			require.NoError(t, registry.AddConfigRead(reader, testExtraConfigRoot))
			require.NoError(t, storage.AddRestoreInputSelectorRoot(reader, testExtraConfigRoot))
		}
	})
}

// VALIDATES: registering a sourced group via RegisterSourceWithSectionsIdentity
// and RegisterExtraConfigRead adds the extra root to firewall ConfigReads and
// RestoreConfigRoots, carries ExtraSections across reloads, recomputes
// SourcedIdentities on a mirror-only change (when neither firewall nor policy
// changed), and causes verifyCandidate to refuse stale stored datasets.
// PREVENTS: mirror-only edits under an extra config root leaving firewall
// enforcing datasets fetched from the previous mirror.
func TestRegistryMirrorOnlyChange(t *testing.T) {
	registerTestExtraSectionSource(t)
	_ = installRecordingBackend(t, "test-mirror-only")

	reg := registry.Lookup(ConfigRoot)
	require.NotNil(t, reg)
	assert.Contains(t, reg.ConfigReads, testExtraConfigRoot, "the extra root must reach the firewall ConfigReads")
	assert.Contains(t, RestoreConfigRoots(), testExtraConfigRoot, "RestoreConfigRoots must include extra config reads")

	fwJSON := `{"firewall":{"backend":"test-mirror-only","table":{"wan":{"family":"inet","chain":{"input":{"type":"filter","hook":"input","priority":"0","policy":"accept","term":[{"name":"drop-ext","when":{"source-address":"@extgrp"},"then":{"drop":{}}}]}}}}}}`
	polJSON := `{"policy":{"address-group":{"extgrp":{"` + testExtraSourceNode + `":"region-a"}}}}`
	extraMirrorA := `{"test":{"ext-source":{"mirror":"https://mirror-a.example.net/data"}}}`
	extraMirrorB := `{"test":{"ext-source":{"mirror":"https://mirror-b.example.net/data"}}}`

	initialSections := []sdk.ConfigSection{
		{Root: ConfigRoot, Data: fwJSON},
		{Root: configRootPolicy, Data: polJSON},
		{Root: testExtraConfigRoot, Data: extraMirrorA},
	}
	cfg1, err := parseAndVerifyFirewallSections(initialSections, nil)
	require.NoError(t, err)

	wantA := policygroup.SourceIdentity{
		Kind: testExtraSourceNode,
		Key:  "region-a|https://mirror-a.example.net/data",
	}
	assert.True(t, cfg1.SourcedIdentities["extgrp"].Equal(wantA), "initial identity = %+v, want %+v", cfg1.SourcedIdentities["extgrp"], wantA)

	store := newMemStateStore()
	store.putDataset(t, "extgrp", wantA, 1, []netip.Prefix{mustTestPrefix("198.51.100.0/24")}, nil)

	reader := newSourcedReader(slogutil.DiscardLogger())
	reader.bind(store, newFakeIssueReporter())

	_, _, err = reader.verifyCandidate(context.Background(), cfg1)
	require.NoError(t, err, "verifyCandidate must accept dataset matching mirror A")

	// Mirror-only reload: neither firewall nor policy changed, only test/ext-source.
	cfg2, err := parseAndVerifyFirewallSections([]sdk.ConfigSection{
		{Root: testExtraConfigRoot, Data: extraMirrorB},
	}, cfg1)
	require.NoError(t, err)

	wantB := policygroup.SourceIdentity{
		Kind: testExtraSourceNode,
		Key:  "region-a|https://mirror-b.example.net/data",
	}
	assert.True(t, cfg2.SourcedIdentities["extgrp"].Equal(wantB), "mirror-only identity = %+v, want %+v", cfg2.SourcedIdentities["extgrp"], wantB)

	_, _, err = reader.verifyCandidate(context.Background(), cfg2)
	require.Error(t, err, "verifyCandidate must refuse stale mirror-A dataset after mirror-only edit")
	assert.Contains(t, err.Error(), "changed its source")

	// Removing the extra section clears the override back to default and also fails verification against mirror A.
	cfg3, err := parseAndVerifyFirewallSections([]sdk.ConfigSection{
		{Root: testExtraConfigRoot, Data: `{}`},
	}, cfg1)
	require.NoError(t, err)
	wantDefault := policygroup.SourceIdentity{
		Kind: testExtraSourceNode,
		Key:  "region-a|default",
	}
	assert.True(t, cfg3.SourcedIdentities["extgrp"].Equal(wantDefault), "cleared extra section identity = %+v, want %+v", cfg3.SourcedIdentities["extgrp"], wantDefault)

	_, _, err = reader.verifyCandidate(context.Background(), cfg3)
	require.Error(t, err, "verifyCandidate must refuse stale mirror-A dataset when override is removed")
	assert.Contains(t, err.Error(), "changed its source")

	// Firewall-and-policy reload without extra root preserves ExtraSections from base.
	cfg4, err := parseAndVerifyFirewallSections([]sdk.ConfigSection{
		{Root: ConfigRoot, Data: fwJSON},
		{Root: configRootPolicy, Data: polJSON},
	}, cfg1)
	require.NoError(t, err)
	assert.True(t, cfg4.SourcedIdentities["extgrp"].Equal(wantA), "unchanged extra section must be preserved across firewall reload")
	_, _, err = reader.verifyCandidate(context.Background(), cfg4)
	require.NoError(t, err, "verifyCandidate must succeed when mirror A is preserved from base")
}
