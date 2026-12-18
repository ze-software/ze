package firewall

import (
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/drift"
	"github.com/ze-software/ze/internal/core/report"
)

// VALIDATES: AC-15 -- ze_* tables in kernel but not in config produce
// firewall-stale-table warning.
// PREVENTS: Orphan nftables tables going unnoticed.
func TestFirewallStaleTableWarning(t *testing.T) {
	report.ResetForTest()
	defer report.ResetForTest()

	fb := &fakeBackend{
		tables: []Table{
			{Name: "ze_filter", Family: FamilyInet},
			{Name: "ze_orphan", Family: FamilyInet},
		},
	}
	resetBackendsForTest()
	_ = RegisterBackend("audit-test-stale", func() (Backend, error) { return fb, nil })
	_ = LoadBackend("audit-test-stale")
	defer func() { _ = CloseBackend() }()

	StoreLastApplied([]Table{
		{Name: "ze_filter", Family: FamilyInet},
	})
	defer StoreLastApplied(nil)

	findings, err := AuditTables()
	require.NoError(t, err)
	assert.Equal(t, 1, findings)

	warnings := report.Warnings()
	found := false
	for _, w := range warnings {
		if w.Code == reportCodeFirewallStaleTable {
			found = true
			assert.Contains(t, w.Message, "ze_orphan")
		}
	}
	if !found {
		t.Fatal("firewall-stale-table warning not raised for orphan table")
	}
}

// VALIDATES: AC-16 -- External modification of ze_* rules detected as drift.
// PREVENTS: Config/kernel divergence going unnoticed between Apply cycles.
func TestFirewallDriftWarning(t *testing.T) {
	report.ResetForTest()
	defer report.ResetForTest()

	fb := &fakeBackend{
		tables: []Table{
			{Name: "ze_filter", Family: FamilyInet, Chains: []Chain{
				{Name: "input"}, {Name: "forward"}, {Name: "extra-injected"},
			}},
		},
	}
	resetBackendsForTest()
	_ = RegisterBackend("audit-test-drift", func() (Backend, error) { return fb, nil })
	_ = LoadBackend("audit-test-drift")
	defer func() { _ = CloseBackend() }()

	StoreLastApplied([]Table{
		{Name: "ze_filter", Family: FamilyInet, Chains: []Chain{
			{Name: "input"}, {Name: "forward"},
		}},
	})
	defer StoreLastApplied(nil)

	findings, err := AuditTables()
	require.NoError(t, err)
	assert.Equal(t, 1, findings)

	warnings := report.Warnings()
	found := false
	for _, w := range warnings {
		if w.Code == reportCodeFirewallDrift {
			found = true
			assert.Contains(t, w.Message, "ze_filter")
		}
	}
	if !found {
		t.Fatal("firewall-drift warning not raised for modified table")
	}
}

// VALIDATES: AC-15/16 -- No warnings when kernel matches config.
// PREVENTS: False positive audit warnings.
func TestFirewallAuditClean(t *testing.T) {
	report.ResetForTest()
	defer report.ResetForTest()

	fb := &fakeBackend{
		tables: []Table{
			{Name: "ze_filter", Family: FamilyInet, Chains: []Chain{{Name: "input"}}},
		},
	}
	resetBackendsForTest()
	_ = RegisterBackend("audit-test-clean", func() (Backend, error) { return fb, nil })
	_ = LoadBackend("audit-test-clean")
	defer func() { _ = CloseBackend() }()

	StoreLastApplied([]Table{
		{Name: "ze_filter", Family: FamilyInet, Chains: []Chain{{Name: "input"}}},
	})
	defer StoreLastApplied(nil)

	findings, err := AuditTables()
	require.NoError(t, err)
	assert.Equal(t, 0, findings)

	warnings := report.Warnings()
	for _, w := range warnings {
		if w.Code == reportCodeFirewallStaleTable || w.Code == reportCodeFirewallDrift {
			t.Fatalf("unexpected warning %s raised on clean audit", w.Code)
		}
	}
}

// TestFirewallDriftDetectsATableTheKernelLost covers the drift the audit could
// not see: a table ze applied and the kernel no longer has.
//
// VALIDATES: a desired ze_* table absent from Backend.ListTables raises
// firewall-drift and counts as a finding.
// PREVENTS: the `continue` that skipped an absent table as "a different issue
// (apply failure)". The apply that installed it returned long ago, so an
// external nftables ruleset flush removed it since, and nothing else looks: the
// stale-table branch only reports tables ze does NOT want. ze_vrrp carries the
// RFC 9568 Section 6.4.3 accept filter, so the table vanishing means a
// non-owner router accepts packets for the virtual address with no warning.
func TestFirewallDriftDetectsATableTheKernelLost(t *testing.T) {
	report.ResetForTest()
	defer report.ResetForTest()

	fb := &fakeBackend{
		tables: []Table{
			{Name: "ze_filter", Family: FamilyInet, Chains: []Chain{{Name: "input"}}},
		},
	}
	resetBackendsForTest()
	_ = RegisterBackend("audit-test-missing", func() (Backend, error) { return fb, nil })
	_ = LoadBackend("audit-test-missing")
	defer func() { _ = CloseBackend() }()

	StoreLastApplied([]Table{
		{Name: "ze_filter", Family: FamilyInet, Chains: []Chain{{Name: "input"}}},
		{Name: "ze_vrrp", Family: FamilyInet, Chains: []Chain{{Name: "input"}}},
	})
	defer StoreLastApplied(nil)

	findings, err := AuditTables()
	require.NoError(t, err)
	assert.Equal(t, 1, findings, "the vanished table is one finding")

	found := false
	for _, w := range report.Warnings() {
		if w.Code == reportCodeFirewallDrift {
			found = true
			assert.Contains(t, w.Message, "ze_vrrp")
		}
	}
	if !found {
		t.Fatal("firewall-drift warning not raised for a desired table the kernel lost")
	}
}

// TestFirewallAuditSaysWhenItCouldNotCheck covers the other half: an audit that
// never read the kernel must not answer like a clean one.
//
// VALIDATES: with tables applied and no backend loaded, AuditTables returns an
// error rather than zero findings.
// PREVENTS: the caller reading 0 as "checked and sound". checkFirewallHealth
// discarded the return entirely, so a process whose backend failed to load
// reported StatusHealthy for a kernel it had never looked at.
func TestFirewallAuditSaysWhenItCouldNotCheck(t *testing.T) {
	report.ResetForTest()
	defer report.ResetForTest()

	resetBackendsForTest()
	StoreLastApplied([]Table{{Name: "ze_vrrp", Family: FamilyInet}})
	defer StoreLastApplied(nil)

	findings, err := AuditTables()
	require.ErrorIs(t, err, errAuditNoBackend)
	assert.Equal(t, 0, findings, "an audit that did not run reports no finding")
}

// TestFirewallAuditIdleBeforeTheFirstApply pins the guard the error above must
// not swallow: before any apply nothing is desired, so nothing can have
// drifted and no backend is needed to say so.
func TestFirewallAuditIdleBeforeTheFirstApply(t *testing.T) {
	report.ResetForTest()
	defer report.ResetForTest()

	resetBackendsForTest()
	StoreLastApplied(nil)

	findings, err := AuditTables()
	require.NoError(t, err)
	assert.Equal(t, 0, findings)
}

// VALIDATES: AC-15 -- Synthetic _ze_dyn_ helper chains in LastApplied() yield
// zero drift in both AuditTables and checkFirewallDrift when kernel readback
// filters them out (and when learned dynamic set elements exist in kernel),
// while real missing tables, chains, or terms still trigger drift.
// PREVENTS: false firewall-drift warnings on tables using dynamic address groups.
func TestDynamicAuditSyntheticHelperChainsClean(t *testing.T) {
	report.ResetForTest()
	defer report.ResetForTest()

	desired := []Table{{
		Name:   "ze_edge",
		Family: FamilyInet,
		Sets: []Set{{
			Name:      "pg4_recent",
			Type:      SetTypeIPv4,
			Flags:     SetFlagDynamic | SetFlagTimeout,
			Size:      4096,
			Timeout:   60,
			GroupName: "recent",
		}},
		Chains: []Chain{
			{
				Name:   "detect",
				IsBase: true,
				Type:   ChainFilter,
				Hook:   HookInput,
				Policy: PolicyAccept,
				Terms: []Term{{
					Name:            "learn",
					Actions:         []Action{Jump{Target: "_ze_dyn_abc123_act"}},
					SuppressCounter: true,
				}},
			},
			{
				Name:   "filter",
				IsBase: true,
				Type:   ChainFilter,
				Hook:   HookForward,
				Policy: PolicyAccept,
				Terms: []Term{{
					Name:    "block_recent",
					Matches: []Match{MatchInSet{SetName: "pg4_recent", MatchField: SetFieldSourceAddr}},
					Actions: []Action{Drop{}},
				}},
			},
			{
				Name:   "_ze_dyn_abc123_act",
				IsBase: false,
				Terms: []Term{
					{Name: "_add", Actions: []Action{AddToGroup{Group: "recent", SetName: "pg4_recent", Family: FamilyIP, Field: DynamicFieldSource, Timeout: 60}}, SuppressCounter: true},
					{Name: "learn", Actions: []Action{Accept{}}},
				},
			},
		},
	}}

	// Kernel readback filters out _ze_dyn_ helper chains and carries live learned
	// elements inside pg4_recent.
	actualClean := []Table{{
		Name:   "ze_edge",
		Family: FamilyInet,
		Sets: []Set{{
			Name:     "pg4_recent",
			Type:     SetTypeIPv4,
			Flags:    SetFlagDynamic | SetFlagTimeout,
			Size:     4096,
			Timeout:  60,
			Elements: []SetElement{{Value: "198.51.100.1", Timeout: 60}},
		}},
		Chains: []Chain{
			{Name: "detect", IsBase: true, Terms: []Term{{Name: ""}}},
			{Name: "filter", IsBase: true, Terms: []Term{{Name: "block_recent"}}},
		},
	}}

	fb := &fakeBackend{tables: actualClean}
	resetBackendsForTest()
	_ = RegisterBackend("audit-test-dyn", func() (Backend, error) { return fb, nil })
	_ = LoadBackend("audit-test-dyn")
	defer func() { _ = CloseBackend() }()

	StoreLastApplied(desired)
	defer StoreLastApplied(nil)

	findings, err := AuditTables()
	require.NoError(t, err)
	assert.Equal(t, 0, findings, "synthetic _ze_dyn_ chains and learned set elements must report zero audit drift")

	driftOut := checkFirewallDrift()
	assert.Equal(t, string(drift.StatusClean), driftOut.Status)
	assert.Equal(t, 0, driftOut.Drifted)
	assert.Empty(t, driftOut.Findings)

	// Real missing operator chain still triggers drift in both AuditTables and checkFirewallDrift.
	fb.tables = []Table{{
		Name:   "ze_edge",
		Family: FamilyInet,
		Chains: []Chain{
			{Name: "detect", IsBase: true, Terms: []Term{{Name: ""}}},
		},
	}}
	findings, err = AuditTables()
	require.NoError(t, err)
	assert.Equal(t, 1, findings, "missing operator chain must still trigger AuditTables drift")

	driftOut = checkFirewallDrift()
	assert.Equal(t, string(drift.StatusDrifted), driftOut.Status)
	assert.Equal(t, 1, driftOut.Drifted)

	// Real missing operator term still triggers drift in checkFirewallDrift.
	fb.tables = []Table{{
		Name:   "ze_edge",
		Family: FamilyInet,
		Chains: []Chain{
			{Name: "detect", IsBase: true, Terms: nil},
			{Name: "filter", IsBase: true, Terms: []Term{{Name: "block_recent"}}},
		},
	}}
	driftOut = checkFirewallDrift()
	assert.Equal(t, string(drift.StatusDrifted), driftOut.Status)
	assert.Equal(t, 1, driftOut.Drifted)
}

// VALIDATES: spec-tproxy-intercept-3 AC-1, AC-2 -- AuditTables and
// checkFirewallDrift report zero drift for intact static pair sets and for
// SetFlagExternal sets carrying externally populated live elements (despite
// Linux nf_tables carrying no kernel SetFlagExternal bit), while still
// detecting tampered static pair elements or mismatched external set metadata.
// PREVENTS: false drift warnings from live external elements or silent misses
// when a static pair set or external set definition is altered out of band.
func TestPairAndExternalSetAuditAndDrift(t *testing.T) {
	report.ResetForTest()
	defer report.ResetForTest()

	desired := []Table{{
		Name:   "ze_intercept",
		Family: FamilyInet,
		Chains: []Chain{{
			Name:   "prerouting",
			IsBase: true,
			Terms:  []Term{{Name: "match-pairs"}},
		}},
		Sets: []Set{
			{
				Name:  "pg2v4_pairs",
				Type:  SetTypeIPv4Pair,
				Flags: SetFlagInterval,
				PairElements: []SetElementPair{
					{Src: netip.MustParsePrefix("192.0.2.0/24"), Dst: netip.MustParsePrefix("198.51.100.0/24")},
				},
			},
			{
				Name:      "pg4_bypass",
				Type:      SetTypeIPv4,
				Flags:     SetFlagExternal | SetFlagInterval | SetFlagTimeout,
				Size:      65536,
				Timeout:   300,
				GroupName: "bypass",
			},
			{
				Name:      "pg2v4_extpairs",
				Type:      SetTypeIPv4Pair,
				Flags:     SetFlagExternal | SetFlagInterval,
				Size:      4096,
				GroupName: "extpairs",
			},
		},
	}}

	// Kernel readback omits SetFlagExternal (no kernel bit) and includes
	// externally populated live elements in both external sets.
	actualClean := []Table{{
		Name:   "ze_intercept",
		Family: FamilyInet,
		Chains: []Chain{{
			Name:   "prerouting",
			IsBase: true,
			Terms:  []Term{{Name: "match-pairs"}},
		}},
		Sets: []Set{
			{
				Name:  "pg2v4_pairs",
				Type:  SetTypeIPv4Pair,
				Flags: SetFlagInterval,
				PairElements: []SetElementPair{
					{Src: netip.MustParsePrefix("192.0.2.0/24"), Dst: netip.MustParsePrefix("198.51.100.0/24")},
				},
			},
			{
				Name:     "pg4_bypass",
				Type:     SetTypeIPv4,
				Flags:    SetFlagInterval | SetFlagTimeout,
				Size:     65536,
				Timeout:  300,
				Elements: []SetElement{{Value: "10.0.0.1", Timeout: 300}},
			},
			{
				Name:  "pg2v4_extpairs",
				Type:  SetTypeIPv4Pair,
				Flags: SetFlagInterval,
				Size:  4096,
				PairElements: []SetElementPair{
					{Src: netip.MustParsePrefix("10.1.0.0/24"), Dst: netip.MustParsePrefix("203.0.113.0/24")},
				},
			},
		},
	}}

	fb := &fakeBackend{tables: actualClean}
	resetBackendsForTest()
	_ = RegisterBackend("audit-test-pair-ext", func() (Backend, error) { return fb, nil })
	_ = LoadBackend("audit-test-pair-ext")
	defer func() { _ = CloseBackend() }()

	StoreLastApplied(desired)
	defer StoreLastApplied(nil)

	findings, err := AuditTables()
	require.NoError(t, err)
	assert.Equal(t, 0, findings, "intact static pair set and live external elements must report zero audit drift")

	driftOut := checkFirewallDrift()
	assert.Equal(t, string(drift.StatusClean), driftOut.Status)
	assert.Equal(t, 0, driftOut.Drifted)
	assert.Empty(t, driftOut.Findings)

	// Tampered static pair set elements trigger drift in both AuditTables and checkFirewallDrift.
	fb.tables[0].Sets[0].PairElements = []SetElementPair{
		{Src: netip.MustParsePrefix("192.0.2.0/24"), Dst: netip.MustParsePrefix("203.0.113.0/24")},
	}
	findings, err = AuditTables()
	require.NoError(t, err)
	assert.Equal(t, 1, findings)

	driftOut = checkFirewallDrift()
	assert.Equal(t, string(drift.StatusDrifted), driftOut.Status)
	assert.Equal(t, 1, driftOut.Drifted)
	require.Len(t, driftOut.Findings, 1)
	assert.Equal(t, "intercept/set/pg2v4_pairs", driftOut.Findings[0].Subject)

	// Restore static pair set, then tamper external set size -> triggers drift.
	fb.tables[0].Sets[0].PairElements = desired[0].Sets[0].PairElements
	fb.tables[0].Sets[1].Size = 1024
	findings, err = AuditTables()
	require.NoError(t, err)
	assert.Equal(t, 1, findings)

	driftOut = checkFirewallDrift()
	assert.Equal(t, string(drift.StatusDrifted), driftOut.Status)
	assert.Equal(t, 1, driftOut.Drifted)
	require.Len(t, driftOut.Findings, 1)
	assert.Equal(t, "intercept/set/pg4_bypass", driftOut.Findings[0].Subject)
}

// resetBackendsForTest clears the backend registry for test isolation.
func resetBackendsForTest() {
	backendsMu.Lock()
	defer backendsMu.Unlock()
	backends = make(map[string]func() (Backend, error))
	activeBackend = nil
}
