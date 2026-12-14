// Design: docs/architecture/core-design.md -- Firewall plugin engine (SDK 5-stage)
// Related: engine.go -- firewall section verification and IRR table merge tests

package firewall

import (
	"bytes"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// VALIDATES: extractFlushOnShutdown parses the `flush-on-shutdown` leaf. Absent
// leaf, empty data, and no firewall section all yield the fail-safe default
// (true = flush on clean shutdown); an explicit false disables it; both JSON
// bool and the CLI/YANG string encoding are accepted; a non-bool value is
// rejected so a typo cannot silently flip the shutdown behavior.
// PREVENTS: a mis-encoded flush-on-shutdown silently defaulting a firewall to
// leave-on-shutdown (or the reverse) without the operator noticing.
func TestExtractFlushOnShutdown(t *testing.T) {
	tests := []struct {
		name    string
		data    string
		want    bool
		wantErr bool
	}{
		{name: "empty data defaults true", data: "", want: true},
		{name: "no firewall section defaults true", data: `{"other":{}}`, want: true},
		{name: "absent leaf defaults true", data: `{"firewall":{"backend":"kernel"}}`, want: true},
		{name: "json bool true", data: `{"firewall":{"flush-on-shutdown":true}}`, want: true},
		{name: "json bool false", data: `{"firewall":{"flush-on-shutdown":false}}`, want: false},
		{name: "string true", data: `{"firewall":{"flush-on-shutdown":"true"}}`, want: true},
		{name: "string false", data: `{"firewall":{"flush-on-shutdown":"false"}}`, want: false},
		{name: "null leaf defaults true", data: `{"firewall":{"flush-on-shutdown":null}}`, want: true},
		{name: "bogus string rejected", data: `{"firewall":{"flush-on-shutdown":"maybe"}}`, wantErr: true},
		{name: "numeric rejected", data: `{"firewall":{"flush-on-shutdown":1}}`, wantErr: true},
		{name: "malformed json rejected", data: `{"firewall":`, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := extractFlushOnShutdown(tt.data)
			if tt.wantErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

// VALIDATES: AC-1 -- the guide's IRR table term survives the verify path AND
// the registry merge the configure path performs. parseAndVerifyFirewallSections
// is what OnConfigVerify calls; RegisterTables plus ApplyAll is what
// OnConfigure calls next. The set the term names arrives from the firewall-irr
// owner, so the backend receives one table carrying both the term and the set.
// PREVENTS: validation accepting a reference the merge cannot resolve, which
// would move a commit-time rejection to an apply-time failure of every owner's
// ruleset.
func TestConfigureAcceptsIRRTableTerm(t *testing.T) {
	resetBackends()
	resetTables()
	t.Cleanup(func() {
		resetBackends()
		resetTables()
	})

	data := `{"firewall":{"backend":"kernel","table":{"wan":{"family":"inet","chain":{"input":{"type":"filter","hook":"input","priority":"0","policy":"drop","term":{"from-cloudflare":{"when":{"source-asn":"13335"},"then":{"accept":""}}}}}}}}}`
	sections := []sdk.ConfigSection{{Root: ConfigRoot, Data: data}}

	cfg, err := parseAndVerifyFirewallSections(sections, nil)
	require.NoError(t, err, "an IRR table term must pass the verify path")
	require.Len(t, cfg.Tables, 1)

	var applied []Table
	require.NoError(t, RegisterBackend("irr-merge-kernel", func() (Backend, error) {
		return &countingBackend{onApply: func(d []Table) { applied = d }}, nil
	}))
	prev := defaultBackendForAutoload
	defaultBackendForAutoload = "irr-merge-kernel"
	t.Cleanup(func() { defaultBackendForAutoload = prev })

	_ = RegisterTables("firewall", cfg.Tables)
	// What the firewall-irr owner registers once the prefixes are cached:
	// the same table name and family, carrying only the sets.
	_ = RegisterTables("firewall-irr", []Table{{
		Name:   "ze_wan",
		Family: FamilyInet,
		Sets: []Set{
			{Name: "irr_v4_AS13335", Type: SetTypeIPv4, Flags: SetFlagInterval},
			{Name: "irr_v6_AS13335", Type: SetTypeIPv6, Flags: SetFlagInterval},
		},
	}})
	require.NoError(t, ApplyAll(), "the merged ruleset must apply")

	require.Len(t, applied, 1, "both owners must merge into one table")
	merged := applied[0]
	declared := make(map[string]SetType, len(merged.Sets))
	for _, s := range merged.Sets {
		declared[s.Name] = s.Type
	}
	require.Len(t, merged.Chains, 1)
	for _, term := range merged.Chains[0].Terms {
		for _, m := range term.Matches {
			in, ok := m.(MatchInSet)
			if !ok {
				continue
			}
			got, ok := declared[in.SetName]
			assert.True(t, ok, "term %q references set %q, which the merged table does not declare", term.Name, in.SetName)
			assert.Equal(t, in.ProvidedType, got, "set %q type disagrees with what the match expects", in.SetName)
		}
	}
	assert.Len(t, merged.Chains[0].Terms, 2, "the v4 term and its v6 twin must both reach the backend")
}

// VALIDATES: AC-1, AC-2 -- an ASN or AS-SET announcing ONE family still lands
// the operator's table in the kernel. It drives the merge from the same entry
// point as TestConfigureAcceptsIRRTableTerm. The registered tables are what the
// firewall-irr owner builds for an IPv4-only entry: both set names, the IPv6
// one empty (buildTermSets,
// internal/component/firewall/plugins/irr/sets.go).
// PREVENTS: the common case losing the whole table. expandProvidedTermV6
// (config.go) emits the IPv6 twin for every IRR term, because the parser
// cannot see the prefix data. A v4-only entry therefore left the twin naming
// an undeclared set. dropTablesMissingAProvidedSet (registry.go) then removed
// the operator's ENTIRE table while the commit reported success.
func TestConfigureAcceptsIRRTableTermWithOneFamily(t *testing.T) {
	resetBackends()
	resetTables()
	t.Cleanup(func() {
		resetBackends()
		resetTables()
	})

	data := `{"firewall":{"backend":"kernel","table":{"wan":{"family":"inet","chain":{"input":{"type":"filter","hook":"input","priority":"0","policy":"drop","term":{"from-cloudflare":{"when":{"source-asn":"13335"},"then":{"accept":""}}}}}}}}}`
	sections := []sdk.ConfigSection{{Root: ConfigRoot, Data: data}}

	cfg, err := parseAndVerifyFirewallSections(sections, nil)
	require.NoError(t, err, "an IRR table term must pass the verify path")

	var applied []Table
	require.NoError(t, RegisterBackend("irr-one-family-kernel", func() (Backend, error) {
		return &countingBackend{onApply: func(d []Table) { applied = d }}, nil
	}))
	prev := defaultBackendForAutoload
	defaultBackendForAutoload = "irr-one-family-kernel"
	t.Cleanup(func() { defaultBackendForAutoload = prev })

	_ = RegisterTables("firewall", cfg.Tables)
	// What buildTermSets produces for an entry holding IPv4 prefixes only: the
	// IPv6 set is declared and carries no element, so its term matches nothing.
	_ = RegisterTables("firewall-irr", []Table{{
		Name:   "ze_wan",
		Family: FamilyInet,
		Sets: []Set{
			{Name: "irr_v4_AS13335", Type: SetTypeIPv4, Flags: SetFlagInterval, Elements: []SetElement{{Value: "1.1.1.0"}, {Value: "1.1.2.0", IntervalEnd: true}}},
			{Name: "irr_v6_AS13335", Type: SetTypeIPv6, Flags: SetFlagInterval},
		},
	}})
	require.NoError(t, ApplyAll(), "the merged ruleset must apply")

	require.Len(t, applied, 1, "an IPv4-only entry must not cost the operator the whole table")
	merged := applied[0]
	declared := make(map[string]SetType, len(merged.Sets))
	for _, s := range merged.Sets {
		declared[s.Name] = s.Type
	}
	require.Len(t, merged.Chains, 1)
	assert.Len(t, merged.Chains[0].Terms, 2, "the v4 term and its v6 twin must both reach the backend")
	for _, term := range merged.Chains[0].Terms {
		for _, m := range term.Matches {
			in, ok := m.(MatchInSet)
			if !ok {
				continue
			}
			got, ok := declared[in.SetName]
			assert.True(t, ok, "term %q references set %q, which the merged table does not declare", term.Name, in.SetName)
			assert.Equal(t, in.ProvidedType, got, "set %q type disagrees with what the match expects", in.SetName)
		}
	}
}

// VALIDATES: an invalid firewall config at `ze start` (configureAtStart)
// returns the operator error, with what is wrong and its fix, and applies no
// table, records no applied tables and stores no active config: the firewall
// is an essential service that holds the boot
// (plan/records/ruling-essential-services-hold-boot.md), so its refusal fails
// the start as VerifyConfig refuses `ze config validate` and
// parseAndVerifyFirewallSections refuses a reload, for both a validation
// failure (element timeout without flags-timeout) and a parse failure (a
// prefix with host bits set). `ze doctor` (config.ValidateSemantics) still
// reports the fault under config-plugin-verify.
// PREVENTS: ze starting in service with no firewall after the firewall's
// configuration failed at boot.
func TestConfigureAtStartRefusesInvalidFirewallConfig(t *testing.T) {
	resetBackends()
	resetTables()
	StoreLastApplied(nil)
	t.Cleanup(func() {
		resetBackends()
		resetTables()
		StoreLastApplied(nil)
	})

	applyCalls := 0
	require.NoError(t, RegisterBackend("kernel", func() (Backend, error) {
		return &countingBackend{onApply: func(_ []Table) { applyCalls++ }}, nil
	}))

	// Invalid firewall/policy combination: IPv6-only policy address-group
	// referenced inside a family ip table.
	policyData := `{"policy":{"address-group":{"blocked":{"cidr":["2001:db8::/32"]}}}}`
	data := `{"firewall":{"backend":"kernel","table":{"wan":{"family":"ip","chain":{"input":{"type":"filter","hook":"input","priority":"0","policy":"accept","term":{"block":{"when":{"source-address":"@blocked"},"then":{"drop":""}}}}}}}}}`
	sections := []sdk.ConfigSection{
		{Root: ConfigRoot, Data: data},
		{Root: configRootPolicy, Data: policyData},
	}

	var activeCfg atomic.Pointer[firewallConfig]
	var logged bytes.Buffer
	log := slog.New(slog.NewTextHandler(&logged, nil))

	err := configureAtStart(sections, &activeCfg, nil, log)
	require.Error(t, err, "configureAtStart must refuse an invalid firewall config so the start fails")
	startOpErr, isStartOpErr := errors.AsType[*opererr.Error](err)
	require.True(t, isStartOpErr, "the start refusal must carry the operator error, got %T: %v", err, err)
	assert.Contains(t, startOpErr.Problem(), "blocked", "the refusal must name the group that is wrong")
	assert.Contains(t, err.Error(), "IPv4", "the refusal must name the missing address family")
	assert.Contains(t, err.Error(), "fix: ", "the refusal must carry the fix")
	assert.Equal(t, 0, applyCalls, "an invalid firewall config must not apply any partial or approximated tables")
	assert.Nil(t, LastApplied(), "an invalid firewall config must not record applied tables")
	assert.Nil(t, activeCfg.Load(), "a refused start must store no active config")
	assert.NotContains(t, logged.String(), "firewall config applied")

	// Offline validate and reload verify refuse the same config.
	verifyErr := VerifyConfig(sections)
	require.Error(t, verifyErr, "VerifyConfig must refuse invalid firewall group family mismatch")
	_, isOperErr := errors.AsType[*opererr.Error](verifyErr)
	assert.True(t, isOperErr, "VerifyConfig error must wrap *opererr.Error, got %T: %v", verifyErr, verifyErr)
	_, reloadErr := parseAndVerifyFirewallSections(sections, nil)
	require.Error(t, reloadErr, "reload verify must refuse invalid firewall group family mismatch")
	_, reloadIsOperErr := errors.AsType[*opererr.Error](reloadErr)
	assert.True(t, reloadIsOperErr, "reload verify error must wrap *opererr.Error, got %T: %v", reloadErr, reloadErr)

	// The corrected config (family ip6) verifies cleanly, so the fix the
	// refusal names is the one that clears it.
	validData := `{"firewall":{"backend":"kernel","table":{"wan":{"family":"ip6","chain":{"input":{"type":"filter","hook":"input","priority":"0","policy":"accept","term":{"block":{"when":{"source-address":"@blocked"},"then":{"drop":""}}}}}}}}}`
	validSections := []sdk.ConfigSection{
		{Root: ConfigRoot, Data: validData},
		{Root: configRootPolicy, Data: policyData},
	}
	validCfg, validErr := parseAndVerifyFirewallSections(validSections, nil)
	require.NoError(t, validErr, "the corrected config must verify cleanly")
	assert.True(t, validCfg.Configured)
	assert.Len(t, validCfg.Tables, 1)

	// Missing policy delivery on reload must fail closed rather than reusing the
	// previous transaction's policy definitions.
	_, missingPolicyErr := parseAndVerifyFirewallSections([]sdk.ConfigSection{{Root: ConfigRoot, Data: validData}}, validCfg)
	require.Error(t, missingPolicyErr, "missing policy section must fail closed instead of reusing previous transaction")

	// A parseConfigSections failure at `ze start` (non-canonical source-address
	// prefix with host bits set) refuses the start the same way.
	parseFailData := `{"firewall":{"backend":"kernel","table":{"wan":{"family":"inet","chain":{"input":{"type":"filter","hook":"input","priority":"0","policy":"accept","term":{"bad":{"when":{"source-address":"192.0.2.5/24"},"then":{"drop":""}}}}}}}}}`
	var parseActive atomic.Pointer[firewallConfig]
	err = configureAtStart([]sdk.ConfigSection{{Root: ConfigRoot, Data: parseFailData}}, &parseActive, nil, log)
	require.Error(t, err, "configureAtStart must refuse a firewall config that does not parse")
	_, isParseOpErr := errors.AsType[*opererr.Error](err)
	assert.True(t, isParseOpErr, "the parse refusal must carry the operator error, got %T: %v", err, err)
	assert.Contains(t, err.Error(), "192.0.2.0/24", "the refusal must name the canonical prefix")
	assert.Contains(t, err.Error(), "fix: ")
	assert.Equal(t, 0, applyCalls, "a parse failure at start must not apply any tables")
	assert.Nil(t, parseActive.Load(), "a refused start must store no active config")

	// `ze doctor` (config-semantics -> config.ValidateSemantics -> firewall.VerifyConfig)
	// reports the same fault under config-plugin-verify.
	combined := `{"policy":{"address-group":{"blocked":{"cidr":["2001:db8::/32"]}}},"firewall":{"backend":"kernel","table":{"wan":{"family":"ip","chain":{"input":{"type":"filter","hook":"input","priority":"0","policy":"accept","term":{"block":{"when":{"source-address":"@blocked"},"then":{"drop":""}}}}}}}}}`
	var raw map[string]any
	require.NoError(t, json.Unmarshal([]byte(combined), &raw))
	tree, err := config.TreeFromPluginMap(raw)
	require.NoError(t, err)
	var found []diagnostic.Diagnostic
	for _, d := range config.ValidateSemantics(tree) {
		if d.Code == diagnostic.CodeConfigPluginVerify && strings.Contains(d.Message, "blocked") {
			found = append(found, d)
		}
	}
	require.Len(t, found, 1, "config.ValidateSemantics must emit one config-plugin-verify finding for the invalid group family")
	assert.Equal(t, diagnostic.SeverityError, found[0].Severity)
}
