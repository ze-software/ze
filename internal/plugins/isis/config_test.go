// Design: docs/architecture/isis/isis-4-component-config.md -- config resolution unit tests
//
// VALIDATES: the `isis` config subtree (root-wrapped, string-typed leaves, keyed
// lists) parses into typed Config with YANG defaults applied; NET-only config
// derives the System ID; a missing NET is rejected; the NET and system-id
// validators accept valid inputs and reject malformed ones.
package isis

import (
	"errors"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/plugins/isis/types"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

func sec(data string) []configSection {
	return []configSection{{Root: "isis", Data: data}}
}

// TestISISConfigResolve: a full isis subtree resolves to typed structs.
func TestISISConfigResolve(t *testing.T) {
	data := `{"isis":{` +
		`"net":"49.0001.0000.0000.0001.00",` +
		`"level":"l2",` +
		`"lsp-lifetime":"600",` +
		`"lsp-refresh-interval":"500",` +
		`"overload":"true",` +
		`"drain-on-shutdown":"15",` +
		`"hostname":"r1",` +
		`"interfaces":{"interface":{"eth0":{"name":"eth0","metric":"100","hello-interval":"3","hold-multiplier":"4","priority":"7","circuit-type":"point-to-point","level":"l1","passive":"false","enabled":"true","address-family":{"ipv4-unicast":{"af":"ipv4-unicast"},"ipv6-unicast":{"af":"ipv6-unicast"}},"level-1":{"metric":"50","priority":"5","auth-key-chain":"area-key"}}}},` +
		`"key-chains":{"area-key":{"name":"area-key","key":{"1":{"key-id":"1","algorithm":"hmac-sha-256","secret":"s3cr3t"}}}},` +
		`"level-1":{"auth-key-chain":"area-key"},` +
		`"level-2":{"auth-key-chain":"domain-key"}}}`

	cfg, err := parseISISConfig(sec(data))
	if err != nil {
		t.Fatalf("parseISISConfig: %v", err)
	}
	if len(cfg.NETs) != 1 {
		t.Fatalf("NETs = %d, want 1", len(cfg.NETs))
	}
	if got := cfg.NETs[0].String(); got != "49.0001.0000.0000.0001.00" {
		t.Errorf("NET = %q", got)
	}
	if cfg.Level != LevelL2 {
		t.Errorf("Level = %v, want l2", cfg.Level)
	}
	if cfg.LSPLifetime != 600 || cfg.LSPRefreshInterval != 500 {
		t.Errorf("lifetimes = %d/%d, want 600/500", cfg.LSPLifetime, cfg.LSPRefreshInterval)
	}
	if !cfg.Overload {
		t.Error("Overload = false, want true")
	}
	if cfg.DrainOnShutdownSec != 15 {
		t.Errorf("DrainOnShutdownSec = %d, want 15", cfg.DrainOnShutdownSec)
	}
	if cfg.Hostname != "r1" {
		t.Errorf("Hostname = %q, want r1", cfg.Hostname)
	}
	if len(cfg.Interfaces) != 1 {
		t.Fatalf("Interfaces = %d, want 1", len(cfg.Interfaces))
	}
	ic := cfg.Interfaces[0]
	if ic.Name != "eth0" || ic.Metric != 100 || ic.HelloInterval != 3 || ic.HoldMult != 4 || ic.Priority != 7 {
		t.Errorf("iface = %+v", ic)
	}
	if ic.CircuitType != CircuitPointToPoint {
		t.Errorf("circuit-type = %v, want point-to-point", ic.CircuitType)
	}
	if ic.Level != LevelL1 {
		t.Errorf("iface level = %v, want l1", ic.Level)
	}
	if ic.Level1.Metric != 50 || ic.Level1.Priority != 5 || ic.Level1.AuthKeyChain != "area-key" {
		t.Errorf("level-1 override = %+v", ic.Level1)
	}
	if len(ic.AddressFamily) != 2 || ic.AddressFamily[0] != "ipv4-unicast" || ic.AddressFamily[1] != "ipv6-unicast" {
		t.Errorf("address-family = %v", ic.AddressFamily)
	}
	if len(cfg.KeyChains) != 1 || cfg.KeyChains[0].Name != "area-key" || len(cfg.KeyChains[0].Keys) != 1 {
		t.Fatalf("key-chains = %+v", cfg.KeyChains)
	}
	k := cfg.KeyChains[0].Keys[0]
	if k.KeyID != 1 || k.Algorithm != "hmac-sha-256" || k.Secret != "s3cr3t" {
		t.Errorf("key = %+v", k)
	}
	if cfg.Level1AuthKeyChain != "area-key" || cfg.Level2AuthKeyChain != "domain-key" {
		t.Errorf("per-level chains = %q/%q", cfg.Level1AuthKeyChain, cfg.Level2AuthKeyChain)
	}
}

// TestISISConfigDefaults: omitted leaves resolve to YANG defaults.
func TestISISConfigDefaults(t *testing.T) {
	data := `{"isis":{"net":"49.0001.0000.0000.0001.00","interfaces":{"interface":{"eth0":{}}}}}`
	cfg, err := parseISISConfig(sec(data))
	if err != nil {
		t.Fatalf("parseISISConfig: %v", err)
	}
	if cfg.Level != LevelL1L2 {
		t.Errorf("Level default = %v, want l1-l2", cfg.Level)
	}
	if cfg.LSPLifetime != 1200 {
		t.Errorf("lsp-lifetime default = %d, want 1200", cfg.LSPLifetime)
	}
	if cfg.LSPRefreshInterval != 900 {
		t.Errorf("lsp-refresh-interval default = %d, want 900", cfg.LSPRefreshInterval)
	}
	if cfg.DrainOnShutdownSec != 0 {
		t.Errorf("drain-on-shutdown default = %d, want 0", cfg.DrainOnShutdownSec)
	}
	if len(cfg.Interfaces) != 1 {
		t.Fatalf("Interfaces = %d, want 1", len(cfg.Interfaces))
	}
	ic := cfg.Interfaces[0]
	if ic.Name != "eth0" {
		t.Errorf("iface name = %q", ic.Name)
	}
	if !ic.Enabled {
		t.Error("Enabled default = false, want true")
	}
	if ic.Passive {
		t.Error("Passive default = true, want false")
	}
	if ic.CircuitType != CircuitBroadcast {
		t.Errorf("circuit-type default = %v, want broadcast", ic.CircuitType)
	}
	if ic.Metric != 10 {
		t.Errorf("metric default = %d, want 10", ic.Metric)
	}
	if ic.HelloInterval != 10 {
		t.Errorf("hello-interval default = %d, want 10", ic.HelloInterval)
	}
	if ic.HoldMult != 3 {
		t.Errorf("hold-multiplier default = %d, want 3", ic.HoldMult)
	}
	if ic.Priority != 64 {
		t.Errorf("priority default = %d, want 64", ic.Priority)
	}
}

// TestISISConfigValidate: NET-only validates and derives the System ID;
// missing NET is rejected.
func TestISISConfigValidate(t *testing.T) {
	cfg, err := parseISISConfig(sec(`{"isis":{"net":"49.0001.0000.0000.0001.00"}}`))
	if err != nil {
		t.Fatalf("parseISISConfig: %v", err)
	}
	if err := validateConfig(cfg); err != nil {
		t.Fatalf("validateConfig(net-only): %v", err)
	}
	// AC-9: the System ID is the 6 octets before the NSEL of the first NET.
	wantSID, _ := types.ParseSystemID("0000.0000.0001")
	if cfg.SystemID != wantSID {
		t.Errorf("derived system-id = %v, want %v", cfg.SystemID, wantSID)
	}

	// AC-3: no net -> rejected.
	empty, err := parseISISConfig(sec(`{"isis":{"hostname":"r1"}}`))
	if err != nil {
		t.Fatalf("parseISISConfig(no net): %v", err)
	}
	if err := validateConfig(empty); err == nil {
		t.Error("validateConfig(no net) = nil, want ErrNoNET")
	}

	// An explicit system-id that matches the NET is accepted.
	ok, err := parseISISConfig(sec(`{"isis":{"net":"49.0001.0000.0000.0001.00","system-id":"0000.0000.0001"}}`))
	if err != nil {
		t.Fatalf("parseISISConfig(matching sid): %v", err)
	}
	if err := validateConfig(ok); err != nil {
		t.Errorf("validateConfig(matching sid): %v", err)
	}
	// A mismatching explicit system-id is rejected.
	bad, err := parseISISConfig(sec(`{"isis":{"net":"49.0001.0000.0000.0001.00","system-id":"0000.0000.0002"}}`))
	if err != nil {
		t.Fatalf("parseISISConfig(mismatch sid): %v", err)
	}
	if err := validateConfig(bad); err == nil {
		t.Error("validateConfig(mismatch sid) = nil, want ErrSystemIDMismatch")
	}
}

// TestISISConfigInvalidNET: a structurally invalid NET is rejected at parse.
func TestISISConfigInvalidNET(t *testing.T) {
	cases := map[string]string{
		"bad hex":    `{"isis":{"net":"zz.0001.0000.0000.0001.00"}}`,
		"too short":  `{"isis":{"net":"49.0001.00"}}`,
		"odd nibble": `{"isis":{"net":"490.001.0000.0000.0001.00"}}`,
	}
	for name, data := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := parseISISConfig(sec(data)); err == nil {
				t.Errorf("parseISISConfig(%s) = nil, want error", name)
			}
		})
	}
}

// TestISISConfigBoundaries asserts the YANG declares the exact numeric ranges
// from the spec Boundary Tests table. YANG native `range` validation is the
// enforcement point for these leaves (the component never sees an out-of-range
// value -- the schema validator rejects it before OnConfigVerify), so the
// boundary check is that the schema declares the right bounds. Reading the YANG
// from disk keeps the test independent of the generated embed.go.
func TestISISConfigBoundaries(t *testing.T) {
	src, err := os.ReadFile("yang/ze-isis-conf.yang")
	if err != nil {
		t.Fatalf("read yang: %v", err)
	}
	yang := string(src)

	// Each row of the spec Boundary Tests table maps to a `range` declaration.
	wantRanges := []struct {
		field string
		decl  string
	}{
		{"metric (wide, 1..16777215)", `range "1..16777215"`},
		{"dis priority (0..127)", `range "0..127"`},
		{"hold-multiplier (1..255)", `range "1..255"`},
		{"hello-interval (1..65535)", `range "1..65535"`},
		{"drain-on-shutdown (0..4294967295)", `range "0..4294967295"`},
	}
	for _, w := range wantRanges {
		if !strings.Contains(yang, w.decl) {
			t.Errorf("YANG missing %s: expected a %s declaration", w.field, w.decl)
		}
	}
	// lsp-lifetime and lsp-refresh-interval also use 1..65535 (shared with
	// hello-interval); the count of 1..65535 declarations must cover all three
	// per-instance uses plus the per-level hello-interval overrides.
	if n := strings.Count(yang, `range "1..65535"`); n < 3 {
		t.Errorf(`got %d "1..65535" range declarations, want >= 3 (lsp-lifetime, lsp-refresh-interval, hello-interval)`, n)
	}

	// The Go default constants must equal the YANG defaults (single source of
	// truth is the YANG; these constants mirror it).
	for _, d := range []struct {
		field string
		decl  string
	}{
		{"lsp-lifetime", "default 1200"},
		{"lsp-refresh-interval", "default 900"},
		{"metric", "default 10"},
		{"hold-multiplier", "default 3"},
		{"priority", "default 64"},
		{"hello-interval", "default 10"},
		{"drain-on-shutdown", "default 0"},
	} {
		if !strings.Contains(yang, d.decl) {
			t.Errorf("YANG missing %s %q", d.field, d.decl)
		}
	}
	// Go constants stay in lock-step with the YANG defaults.
	if DefaultLSPLifetime != 1200 || DefaultLSPRefreshInterval != 900 ||
		DefaultDrainOnShutdownSec != 0 ||
		DefaultMetric != 10 || DefaultHoldMultiplier != 3 ||
		DefaultPriority != 64 || DefaultHelloInterval != 10 {
		t.Errorf("Go defaults drifted from YANG: lifetime=%d refresh=%d drain=%d metric=%d holdmult=%d prio=%d hello=%d",
			DefaultLSPLifetime, DefaultLSPRefreshInterval, DefaultDrainOnShutdownSec, DefaultMetric,
			DefaultHoldMultiplier, DefaultPriority, DefaultHelloInterval)
	}
	if MaxWideMetric != 16777215 {
		t.Errorf("MaxWideMetric = %d, want 16777215 (RFC 5305 24-bit)", MaxWideMetric)
	}
}

// TestISISConfigEnabledCircuits: only enabled, non-passive interfaces open a
// circuit.
func TestISISConfigEnabledCircuits(t *testing.T) {
	data := `{"isis":{"net":"49.0001.0000.0000.0001.00","interfaces":{"interface":{` +
		`"eth0":{"enabled":"true","passive":"false"},` +
		`"eth1":{"enabled":"true","passive":"true"},` +
		`"eth2":{"enabled":"false","passive":"false"}}}}}`
	cfg, err := parseISISConfig(sec(data))
	if err != nil {
		t.Fatalf("parseISISConfig: %v", err)
	}
	circuits := cfg.EnabledCircuits()
	if len(circuits) != 1 || circuits[0].Name != "eth0" {
		t.Errorf("EnabledCircuits = %+v, want [eth0]", circuits)
	}
}

// TestISISHostnameYANGDeclaresValidator asserts the hostname leaf routes to the
// isis-hostname custom validator, and that it declares NO `pattern`. Reading the
// YANG from disk keeps the test independent of the generated embed.go, the same
// way TestISISConfigBoundaries does.
//
// The absent `pattern` is load-bearing, not an omission. A pattern is applied by
// ValidateLeafValue on the config-file parse path. That path aborts before the
// YANG tree walk reaches applyCustomValidators. A pattern here would therefore
// replace the validator's actionable error with `value %q does not match
// pattern %q` (spec-fixit-isis-hostname-ascii, D-1).
func TestISISHostnameYANGDeclaresValidator(t *testing.T) {
	src, err := os.ReadFile("yang/ze-isis-conf.yang")
	if err != nil {
		t.Fatalf("read yang: %v", err)
	}
	text := string(src)

	start := strings.Index(text, "leaf hostname {")
	if start < 0 {
		t.Fatal("YANG has no hostname leaf")
	}
	end := strings.Index(text[start:], "\n        }")
	if end < 0 {
		t.Fatal("hostname leaf is not closed")
	}
	leaf := text[start : start+end]

	if !strings.Contains(leaf, `ze:validate "isis-hostname"`) {
		t.Error(`hostname leaf has no ze:validate "isis-hostname": nothing enforces the 7-bit ASCII rule`)
	}
	if !strings.Contains(leaf, `length "1..255"`) {
		t.Error(`hostname leaf lost its length "1..255" bound (RFC 5301 sec 3, TLV 137 value)`)
	}
	if strings.Contains(leaf, "pattern") {
		t.Error("hostname leaf declares a pattern: it would preempt the custom validator's message on the parse path")
	}
}

// TestISISOverloadOnShutdownOverBudgetRefused proves AC-5: commit verification
// accepts `isis drain-on-shutdown` up to the IS-IS Stage 1 DrainBudget
// (rpc.DrainCeilingSeconds) and refuses budget+1 with an operator error naming
// the leaf path, configured value, limit, and fixing command.
//
// VALIDATES: validateDrainOnShutdown and parseRuntimeConfig enforce the budget
// ceiling at the boundary (0 and budget accepted; budget+1 refused both with
// and without a NET; values above uint32 refused at parse).
// PREVENTS: a configured drain wait exceeding the daemon ceiling being
// accepted at commit and silently truncated at shutdown.
func TestISISOverloadOnShutdownOverBudgetRefused(t *testing.T) {
	budget := rpc.DrainCeilingSeconds
	budgetText := strconv.Itoa(budget)
	overText := strconv.Itoa(budget + 1)

	// Zero and exact budget are accepted on both validateConfig and
	// parseRuntimeConfig (the commit verify entry point).
	for _, value := range []string{"0", budgetText} {
		data := `{"isis":{"net":"49.0001.0000.0000.0001.00","drain-on-shutdown":"` + value + `"}}`
		cfg, err := parseISISConfig(sec(data))
		if err != nil {
			t.Fatalf("parseISISConfig(drain-on-shutdown=%s): %v", value, err)
		}
		if err := validateConfig(cfg); err != nil {
			t.Errorf("validateConfig(drain-on-shutdown=%s) refused valid value: %v", value, err)
		}
		if _, present, err := parseRuntimeConfig([]sdk.ConfigSection{{Root: configRoot, Data: data}}); err != nil || !present {
			t.Errorf("parseRuntimeConfig(drain-on-shutdown=%s) = (present=%v, err=%v), want accepted", value, present, err)
		}
	}

	// Budget+1 is refused both with a NET and on a partial config without one.
	cases := []struct {
		name string
		data string
	}{
		{"with net", `{"isis":{"net":"49.0001.0000.0000.0001.00","drain-on-shutdown":"` + overText + `"}}`},
		{"partial without net", `{"isis":{"drain-on-shutdown":"` + overText + `"}}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, _, err := parseRuntimeConfig([]sdk.ConfigSection{{Root: configRoot, Data: tc.data}})
			if err == nil {
				t.Fatalf("parseRuntimeConfig accepted drain-on-shutdown %s above budget %s", overText, budgetText)
			}
			if _, ok := errors.AsType[*opererr.Error](err); !ok {
				t.Errorf("refusal %q is not an *opererr.Error", err)
			}
			msg := err.Error()
			for _, want := range []string{"isis drain-on-shutdown", overText, budgetText, "set isis drain-on-shutdown " + budgetText} {
				if !strings.Contains(msg, want) {
					t.Errorf("refusal %q does not name %q", msg, want)
				}
			}
		})
	}

	// Values beyond uint32 are refused at parse rather than silently narrowed to 0.
	if _, err := parseISISConfig(sec(`{"isis":{"net":"49.0001.0000.0000.0001.00","drain-on-shutdown":"4294967296"}}`)); err == nil {
		t.Error("parseISISConfig accepted drain-on-shutdown above uint32 max")
	}
}
