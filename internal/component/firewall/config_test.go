package firewall

import (
	"net/netip"
	"strconv"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/core/configorder"
	"github.com/ze-software/ze/internal/core/policygroup"
)

func emptyPolicyGroups() policygroup.Lookup {
	return policygroup.FromSection(map[string]any{})
}

// VALIDATES: AC-11 "Config table name wan produces Table with Name ze_wan".
// PREVENTS: missing ze_ prefix on table names.
func TestTableNamePrefix(t *testing.T) {
	data := `{"firewall":{"table":{"wan":{"family":"inet"}}}}`
	tables, err := ParseFirewallConfig(data, emptyPolicyGroups())
	if err != nil {
		t.Fatalf("ParseFirewallConfig: %v", err)
	}
	if len(tables) != 1 {
		t.Fatalf("got %d tables, want 1", len(tables))
	}
	if tables[0].Name != "ze_wan" {
		t.Errorf("Table.Name = %q, want %q", tables[0].Name, "ze_wan")
	}
}

// VALIDATES: AC-1 "Config term with destination port 80 parsed to MatchDestinationPort(80)".
// PREVENTS: when-block keyword parsing broken.
func TestParseFromDestinationPort(t *testing.T) {
	data := `{"firewall":{"table":{"wan":{"family":"inet","chain":{"input":{"type":"filter","hook":"input","priority":"0","policy":"drop","term":{"allow-http":{"when":{"destination-port":"80"}}}}}}}}}`
	tables, err := ParseFirewallConfig(data, emptyPolicyGroups())
	if err != nil {
		t.Fatalf("ParseFirewallConfig: %v", err)
	}
	chain := tables[0].Chains[0]
	if len(chain.Terms) != 1 {
		t.Fatalf("got %d terms, want 1", len(chain.Terms))
	}
	term := chain.Terms[0]
	if len(term.Matches) != 1 {
		t.Fatalf("got %d matches, want 1", len(term.Matches))
	}
	m, ok := term.Matches[0].(MatchDestinationPort)
	if !ok {
		t.Fatalf("match type = %T, want MatchDestinationPort", term.Matches[0])
	}
	if len(m.Ranges) != 1 || m.Ranges[0].Lo != 80 || m.Ranges[0].Hi != 80 {
		t.Errorf("MatchDestinationPort.Ranges = %+v, want [{80 80}]", m.Ranges)
	}
}

// VALIDATES: AC-2 "Config term with source address 10.0.0.0/8 parsed to MatchSourceAddress".
// PREVENTS: source address parsing broken.
func TestParseFromSourceAddress(t *testing.T) {
	data := `{"firewall":{"table":{"wan":{"family":"inet","chain":{"input":{"term":{"block-rfc1918":{"when":{"source-address":"10.0.0.0/8"}}}}}}}}}`
	tables, err := ParseFirewallConfig(data, emptyPolicyGroups())
	if err != nil {
		t.Fatalf("ParseFirewallConfig: %v", err)
	}
	term := tables[0].Chains[0].Terms[0]
	m, ok := term.Matches[0].(MatchSourceAddress)
	if !ok {
		t.Fatalf("match type = %T, want MatchSourceAddress", term.Matches[0])
	}
	want := netip.MustParsePrefix("10.0.0.0/8")
	if len(m.Prefixes) != 1 || m.Prefixes[0] != want {
		t.Errorf("Prefixes = %v, want [%v]", m.Prefixes, want)
	}
}

// VALIDATES: AC-3 "Config term with connection state established,related".
// PREVENTS: connection state bitmask parsing broken.
func TestParseFromConnState(t *testing.T) {
	data := `{"firewall":{"table":{"wan":{"family":"inet","chain":{"input":{"term":{"allow-est":{"when":{"connection-state":"established,related"}}}}}}}}}`
	tables, err := ParseFirewallConfig(data, emptyPolicyGroups())
	if err != nil {
		t.Fatalf("ParseFirewallConfig: %v", err)
	}
	term := tables[0].Chains[0].Terms[0]
	m, ok := term.Matches[0].(MatchConnState)
	if !ok {
		t.Fatalf("match type = %T, want MatchConnState", term.Matches[0])
	}
	want := ConnStateEstablished | ConnStateRelated
	if m.States != want {
		t.Errorf("States = %d, want %d", m.States, want)
	}
}

// VALIDATES: AC-7 "Config terms with accept, drop, reject".
// PREVENTS: verdict action parsing broken.
func TestParseThenVerdicts(t *testing.T) {
	data := `{"firewall":{"table":{"wan":{"family":"inet","chain":{"input":{"term":{"rule1":{"then":{"accept":""}}}}}}}}}`
	tables, err := ParseFirewallConfig(data, emptyPolicyGroups())
	if err != nil {
		t.Fatalf("ParseFirewallConfig: %v", err)
	}
	term := tables[0].Chains[0].Terms[0]
	if len(term.Actions) != 1 {
		t.Fatalf("got %d actions, want 1", len(term.Actions))
	}
	if _, ok := term.Actions[0].(Accept); !ok {
		t.Errorf("action type = %T, want Accept", term.Actions[0])
	}
}

func TestParseThenDrop(t *testing.T) {
	data := `{"firewall":{"table":{"wan":{"family":"inet","chain":{"input":{"term":{"rule1":{"then":{"drop":""}}}}}}}}}`
	tables, err := ParseFirewallConfig(data, emptyPolicyGroups())
	if err != nil {
		t.Fatalf("ParseFirewallConfig: %v", err)
	}
	term := tables[0].Chains[0].Terms[0]
	if _, ok := term.Actions[0].(Drop); !ok {
		t.Errorf("action type = %T, want Drop", term.Actions[0])
	}
}

func TestParseThenReject(t *testing.T) {
	data := `{"firewall":{"table":{"wan":{"family":"inet","chain":{"input":{"term":{"rule1":{"then":{"reject":{"with":"icmp","code":"3"}}}}}}}}}}`
	tables, err := ParseFirewallConfig(data, emptyPolicyGroups())
	if err != nil {
		t.Fatalf("ParseFirewallConfig: %v", err)
	}
	term := tables[0].Chains[0].Terms[0]
	r, ok := term.Actions[0].(Reject)
	if !ok {
		t.Fatalf("action type = %T, want Reject", term.Actions[0])
	}
	if r.Type != "icmp" || r.Code != 3 {
		t.Errorf("Reject = {%q %d}, want {icmp 3}", r.Type, r.Code)
	}
}

// VALIDATES: a bare presence container in a then block (`reject`, `counter`,
// `log` on its own line) yields its action. The config parser stores that flag
// form as the string "true", and the parser used to read only the map form, so
// the action vanished: a final `reject` term failed verify with "at least one
// action required", and a bare `counter` beside `drop` was silently lost.
// PREVENTS: an operator-written action dropped without an error.
func TestParseThenBarePresenceActions(t *testing.T) {
	data := `{"firewall":{"table":{"wan":{"family":"inet","chain":{"input":{"term":{"rule1":{"then":{"counter":"true","log":"true","reject":"true"}}}}}}}}}`
	tables, err := ParseFirewallConfig(data, emptyPolicyGroups())
	if err != nil {
		t.Fatalf("ParseFirewallConfig: %v", err)
	}
	actions := tables[0].Chains[0].Terms[0].Actions
	if len(actions) != 3 {
		t.Fatalf("got %d actions %#v, want counter, log and reject", len(actions), actions)
	}
	if c, ok := actions[0].(Counter); !ok || c.Name != "" {
		t.Errorf("actions[0] = %#v, want anonymous Counter", actions[0])
	}
	if lg, ok := actions[1].(Log); !ok || lg.Prefix != "" || lg.Level != nil {
		t.Errorf("actions[1] = %#v, want Log with no fields", actions[1])
	}
	if r, ok := actions[2].(Reject); !ok || r.Type != "" || r.Code != 0 {
		t.Errorf("actions[2] = %#v, want Reject with no fields", actions[2])
	}
}

// VALIDATES: a then-block presence container given a word other than its flag
// form is refused, never read as absent.
// PREVENTS: `reject icmp;` silently dropping the reject.
func TestParseThenPresenceValueRefused(t *testing.T) {
	data := `{"firewall":{"table":{"wan":{"family":"inet","chain":{"input":{"term":{"rule1":{"then":{"reject":"icmp"}}}}}}}}}`
	_, err := ParseFirewallConfig(data, emptyPolicyGroups())
	if err == nil {
		t.Fatal("ParseFirewallConfig accepted `reject icmp`, want a refusal")
	}
	if !strings.Contains(err.Error(), "then reject: takes no value") {
		t.Errorf("error = %v, want it to name the reject value", err)
	}
}

// VALIDATES: AC-6 "Config term with mark set 0x10".
// PREVENTS: modifier parsing broken.
func TestParseThenMarkSet(t *testing.T) {
	data := `{"firewall":{"table":{"wan":{"family":"inet","chain":{"input":{"term":{"rule1":{"then":{"mark-set":{"value":"0x10"}}}}}}}}}}`
	tables, err := ParseFirewallConfig(data, emptyPolicyGroups())
	if err != nil {
		t.Fatalf("ParseFirewallConfig: %v", err)
	}
	term := tables[0].Chains[0].Terms[0]
	if len(term.Actions) != 1 {
		t.Fatalf("got %d actions, want 1", len(term.Actions))
	}
	sm, ok := term.Actions[0].(SetMark)
	if !ok {
		t.Fatalf("action type = %T, want SetMark", term.Actions[0])
	}
	if sm.Value != 0x10 {
		t.Errorf("SetMark.Value = 0x%x, want 0x10", sm.Value)
	}
}

// VALIDATES: AC-4 "Config term with limit rate 10/second".
// PREVENTS: rate limit parsing broken.
func TestParseThenLimitRate(t *testing.T) {
	data := `{"firewall":{"table":{"wan":{"family":"inet","chain":{"input":{"term":{"rule1":{"then":{"limit-rate":{"rate":"10/second","burst":"5"}}}}}}}}}}`
	tables, err := ParseFirewallConfig(data, emptyPolicyGroups())
	if err != nil {
		t.Fatalf("ParseFirewallConfig: %v", err)
	}
	term := tables[0].Chains[0].Terms[0]
	lim, ok := term.Actions[0].(Limit)
	if !ok {
		t.Fatalf("action type = %T, want Limit", term.Actions[0])
	}
	if lim.Rate != 10 || lim.Unit != "second" || lim.Burst != 5 {
		t.Errorf("Limit = {Rate:%d Unit:%s Burst:%d}, want {10 second 5}", lim.Rate, lim.Unit, lim.Burst)
	}
}

// VALIDATES: gap-8 -- parseNATSpec accepts `<addr>-<addr>` and
// `<addr>-<addr>:<port>` / `<addr>-<addr>:<portLo>-<portHi>` forms
// and surfaces a non-zero AddressEnd when the operator typed a
// range. A zero AddressEnd means single-address NAT, unchanged
// behavior.
// PREVENTS: an operator typing `snat { to "10.0.0.1-10.0.0.10"; }`
// and getting an SNAT that only rewrites to 10.0.0.1.
func TestParseNATAddressRange(t *testing.T) {
	tests := []struct {
		spec        string
		wantLo      string
		wantHi      string
		wantPort    uint16
		wantPortEnd uint16
	}{
		{"10.0.0.1-10.0.0.10", "10.0.0.1", "10.0.0.10", 0, 0},
		{"10.0.0.1-10.0.0.10:80", "10.0.0.1", "10.0.0.10", 80, 0},
		{"10.0.0.1-10.0.0.10:1024-2048", "10.0.0.1", "10.0.0.10", 1024, 2048},
	}
	for _, tt := range tests {
		t.Run(tt.spec, func(t *testing.T) {
			addr, addrEnd, port, portEnd, err := parseNATSpec(tt.spec)
			if err != nil {
				t.Fatalf("parseNATSpec: %v", err)
			}
			if addr.String() != tt.wantLo {
				t.Errorf("addr = %s, want %s", addr, tt.wantLo)
			}
			if addrEnd.String() != tt.wantHi {
				t.Errorf("addrEnd = %s, want %s", addrEnd, tt.wantHi)
			}
			if port != tt.wantPort || portEnd != tt.wantPortEnd {
				t.Errorf("port/portEnd = %d/%d, want %d/%d", port, portEnd, tt.wantPort, tt.wantPortEnd)
			}
		})
	}
}

// VALIDATES: gap-8 -- single-address NAT still parses without
// populating AddressEnd (netip.Addr zero value). Regression check
// that the address-range branch does not break the existing forms.
// behavior.
func TestParseNATSpecSingleAddressUnchanged(t *testing.T) {
	addr, addrEnd, port, portEnd, err := parseNATSpec("10.0.0.1:80")
	if err != nil {
		t.Fatalf("parseNATSpec: %v", err)
	}
	if addr.String() != "10.0.0.1" {
		t.Errorf("addr = %s, want 10.0.0.1", addr)
	}
	if addrEnd.IsValid() {
		t.Errorf("addrEnd = %s, want invalid (single-addr)", addrEnd)
	}
	if port != 80 || portEnd != 0 {
		t.Errorf("port/portEnd = %d/%d, want 80/0", port, portEnd)
	}
}

// VALIDATES: a NAT target that writes a port of 0, or a colon with no port, is
// refused naming the value and the two corrections, in every address form.
// PREVENTS: the rule being installed without the port the operator wrote.
func TestParseNATSpecRefusesMissingPort(t *testing.T) {
	tests := []struct {
		spec    string
		address string
	}{
		{"10.0.0.1:0", "10.0.0.1"},
		{"10.0.0.1:", "10.0.0.1"},
		{"10.0.0.1:0-80", "10.0.0.1"},
		{"10.0.0.1-10.0.0.10:0", "10.0.0.1-10.0.0.10"},
		{"10.0.0.1-10.0.0.10:", "10.0.0.1-10.0.0.10"},
		{"[2001:db8::1]:0", "2001:db8::1"},
		{"[2001:db8::1]:", "2001:db8::1"},
	}
	for _, tt := range tests {
		t.Run(tt.spec, func(t *testing.T) {
			_, _, _, _, err := parseNATSpec(tt.spec)
			if err == nil {
				t.Fatalf("parseNATSpec(%q) accepted a target with no usable port", tt.spec)
			}
			if !strings.Contains(err.Error(), strconv.Quote(tt.spec)) {
				t.Errorf("error %q does not name the value %q", err, tt.spec)
			}
			if !strings.Contains(err.Error(), "fix: write "+tt.address+" to translate the address alone") {
				t.Errorf("error %q does not give the correction for %s", err, tt.address)
			}
		})
	}
	// A target whose address is wrong too gets no correction built from it.
	for _, spec := range []string{":", "10.0.0.1:80:", "[::1-::5]:", "wan:"} {
		_, _, _, _, err := parseNATSpec(spec)
		if err == nil {
			t.Errorf("parseNATSpec(%q) accepted a malformed target", spec)
			continue
		}
		if strings.Contains(err.Error(), "fix: write") {
			t.Errorf("parseNATSpec(%q) = %q, which corrects to a value Ze refuses", spec, err)
		}
	}
	for _, spec := range []string{"10.0.0.1:1", "10.0.0.1:65535", "[2001:db8::1]:1", "2001:db8::"} {
		if _, _, _, _, err := parseNATSpec(spec); err != nil {
			t.Errorf("parseNATSpec(%q) = %v, want it accepted", spec, err)
		}
	}
}

// VALIDATES: gap-8 -- mixed IPv4/IPv6 bounds and inverted ranges
// reject with a clear message. The kernel would silently treat a
// backwards range as empty, so offline rejection gives the operator
// a fighting chance.
func TestParseNATSpecRangeErrors(t *testing.T) {
	tests := []struct {
		spec string
		want string
	}{
		{"10.0.0.10-10.0.0.1", "inverted"}, // hi < lo
		{"not-an-addr-10.0.0.1", "invalid NAT address"},
	}
	for _, tt := range tests {
		t.Run(tt.spec, func(t *testing.T) {
			_, _, _, _, err := parseNATSpec(tt.spec)
			if err == nil {
				t.Fatalf("expected error for %q", tt.spec)
			}
			// The "inverted" case actually carries "is below"; match
			// on any of the expected tokens so the test documents both
			// forms without false-positive-ing on incidental overlap.
			switch tt.want {
			case "inverted":
				if !strings.Contains(err.Error(), "below") && !strings.Contains(err.Error(), "inverted") {
					t.Errorf("error %q does not indicate inversion", err)
				}
			default:
				if !strings.Contains(err.Error(), tt.want) {
					t.Errorf("error %q does not contain %q", err, tt.want)
				}
			}
		})
	}
}

// VALIDATES: gap-7 -- `N<suffix>/<time>` parses into a Limit with
// Dimension=RateDimensionBytes and Rate scaled by the suffix. Each
// prefix (bytes, kbytes, mbytes, gbytes) multiplies by the matching
// power of 1024 so `1mbytes/second` carries 1048576 in Rate.
// PREVENTS: byte-rate specs silently collapsing to packet rates at
// lowering time.
func TestParseRateSpecBytes(t *testing.T) {
	tests := []struct {
		spec     string
		wantRate uint64
		wantUnit string
	}{
		{"500bytes/second", 500, "second"},
		{"1kbytes/second", 1024, "second"},
		{"2kbytes/minute", 2 * 1024, "minute"},
		{"1mbytes/second", 1024 * 1024, "second"},
		{"500kbytes/minute", 500 * 1024, "minute"},
		{"1gbytes/hour", 1024 * 1024 * 1024, "hour"},
	}
	for _, tt := range tests {
		t.Run(tt.spec, func(t *testing.T) {
			lim, err := ParseRateSpec(tt.spec)
			if err != nil {
				t.Fatalf("ParseRateSpec(%q): %v", tt.spec, err)
			}
			if lim.Rate != tt.wantRate {
				t.Errorf("Rate = %d, want %d", lim.Rate, tt.wantRate)
			}
			if lim.Unit != tt.wantUnit {
				t.Errorf("Unit = %q, want %q", lim.Unit, tt.wantUnit)
			}
			if lim.Dimension != RateDimensionBytes {
				t.Errorf("Dimension = %d, want RateDimensionBytes (%d)", lim.Dimension, RateDimensionBytes)
			}
		})
	}
}

// VALIDATES: gap-7 -- packet rate (plain `N/unit`) keeps Dimension=
// RateDimensionPackets so lowerLimit picks LimitTypePkts, not PktBytes.
func TestParseRateSpecPackets(t *testing.T) {
	lim, err := ParseRateSpec("10/second")
	if err != nil {
		t.Fatalf("ParseRateSpec: %v", err)
	}
	if lim.Rate != 10 || lim.Unit != "second" || lim.Dimension != RateDimensionPackets {
		t.Errorf("Limit = {%d %q Dim=%d}, want {10 second Packets=%d}",
			lim.Rate, lim.Unit, lim.Dimension, RateDimensionPackets)
	}
}

// VALIDATES: gap-7 -- unknown suffix rejects at parse with a message
// naming the valid set.
// PREVENTS: operator typo `1mb/second` (missing trailing `ytes`)
// being accepted and silently rewritten as `1/second` packet rate.
func TestParseRateSpecInvalid(t *testing.T) {
	tests := []string{
		"10/",            // missing unit
		"/second",        // missing number
		"10/fortnight",   // bogus time unit
		"1pbytes/second", // unsupported prefix
		"10mb/second",    // missing `ytes`
	}
	for _, spec := range tests {
		t.Run(spec, func(t *testing.T) {
			if _, err := ParseRateSpec(spec); err == nil {
				t.Fatalf("expected parse error for %q", spec)
			}
		})
	}
}

// VALIDATES: AC-5 "Config term with log prefix".
// PREVENTS: log action parsing broken.
func TestParseThenLog(t *testing.T) {
	data := `{"firewall":{"table":{"wan":{"family":"inet","chain":{"input":{"term":{"rule1":{"then":{"log":{"prefix":"DROP: "}}}}}}}}}}`
	tables, err := ParseFirewallConfig(data, emptyPolicyGroups())
	if err != nil {
		t.Fatalf("ParseFirewallConfig: %v", err)
	}
	term := tables[0].Chains[0].Terms[0]
	lg, ok := term.Actions[0].(Log)
	if !ok {
		t.Fatalf("action type = %T, want Log", term.Actions[0])
	}
	if lg.Prefix != "DROP: " {
		t.Errorf("Log.Prefix = %q, want %q", lg.Prefix, "DROP: ")
	}
	// Absent leaves must leave the optional fields as nil so the lowerer
	// knows not to emit their NFTA_LOG_* bits.
	if lg.Level != nil {
		t.Errorf("Log.Level = %v (not nil); the operator did not set level", lg.Level)
	}
	if lg.Group != nil {
		t.Errorf("Log.Group = %v (not nil); the operator did not set group", lg.Group)
	}
	if lg.Snaplen != nil {
		t.Errorf("Log.Snaplen = %v (not nil); the operator did not set snaplen", lg.Snaplen)
	}
}

// VALIDATES: Category A risk 2 -- an explicit `level 0` in config
// survives parsing as a non-nil pointer whose target is 0, so the
// lowerer can distinguish "operator asked for emerg" from "operator
// did not set level" (nil). Same contract for Group and Snaplen.
// PREVENTS: operator writes `log { level "0"; }` and the kernel logs
// at warning because 0 was mistaken for "not set".
func TestParseThenLogExplicitLevelZero(t *testing.T) {
	data := `{"firewall":{"table":{"wan":{"family":"inet","chain":{"input":{"term":{"rule1":{"then":{"log":{"prefix":"EMERG: ","level":"0"}}}}}}}}}}`
	tables, err := ParseFirewallConfig(data, emptyPolicyGroups())
	if err != nil {
		t.Fatalf("ParseFirewallConfig: %v", err)
	}
	lg, ok := tables[0].Chains[0].Terms[0].Actions[0].(Log)
	if !ok {
		t.Fatalf("action type = %T, want Log", tables[0].Chains[0].Terms[0].Actions[0])
	}
	if lg.Level == nil {
		t.Fatal("Log.Level is nil; explicit \"0\" must survive as a non-nil pointer")
	}
	if *lg.Level != 0 {
		t.Errorf("*Log.Level = %d, want 0 (emerg)", *lg.Level)
	}
}

// VALIDATES: parseLogAction reads Group and Snaplen from JSON into
// non-nil pointers. The YANG schema does not expose these leaves yet
// (see docs/contributing follow-up), but the parser is ready so they
// can land as a pure YANG + regression-test pair.
func TestParseThenLogGroupAndSnaplen(t *testing.T) {
	data := `{"firewall":{"table":{"wan":{"family":"inet","chain":{"input":{"term":{"rule1":{"then":{"log":{"group":"7","snaplen":"128"}}}}}}}}}}`
	tables, err := ParseFirewallConfig(data, emptyPolicyGroups())
	if err != nil {
		t.Fatalf("ParseFirewallConfig: %v", err)
	}
	lg, ok := tables[0].Chains[0].Terms[0].Actions[0].(Log)
	if !ok {
		t.Fatalf("action type = %T, want Log", tables[0].Chains[0].Terms[0].Actions[0])
	}
	if lg.Group == nil || *lg.Group != 7 {
		t.Errorf("Log.Group = %v, want *7", lg.Group)
	}
	if lg.Snaplen == nil || *lg.Snaplen != 128 {
		t.Errorf("Log.Snaplen = %v, want *128", lg.Snaplen)
	}
}

// VALIDATES: invalid numeric strings in log fields produce a parse
// error naming the field, not a silent zero value.
func TestParseThenLogRejectsInvalidNumbers(t *testing.T) {
	tests := []struct {
		name string
		data string
		want string
	}{
		{
			name: "level",
			data: `{"firewall":{"table":{"wan":{"family":"inet","chain":{"input":{"term":{"rule1":{"then":{"log":{"level":"abc"}}}}}}}}}}`,
			want: "level",
		},
		{
			name: "group",
			data: `{"firewall":{"table":{"wan":{"family":"inet","chain":{"input":{"term":{"rule1":{"then":{"log":{"group":"99999"}}}}}}}}}}`,
			want: "group",
		},
		{
			name: "snaplen",
			data: `{"firewall":{"table":{"wan":{"family":"inet","chain":{"input":{"term":{"rule1":{"then":{"log":{"snaplen":"-1"}}}}}}}}}}`,
			want: "snaplen",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := ParseFirewallConfig(tt.data, emptyPolicyGroups())
			if err == nil {
				t.Fatalf("expected error mentioning %q", tt.want)
			}
			if !strings.Contains(err.Error(), tt.want) {
				t.Errorf("error %q does not mention %q", err, tt.want)
			}
		})
	}
}

// VALIDATES: P0 -- a policy address-group referenced by a term populates
// Set.Elements on the generated interval set, which the backend then feeds
// into nftables.AddSet.
// PREVENTS: operator config with `policy address-group` silently becoming an
// empty set at Apply.
func TestParseSetElements(t *testing.T) {
	groups := policygroup.FromSection(map[string]any{
		"address-group": map[string]any{
			"blocked": map[string]any{
				"cidr": []any{"10.0.0.0/24", "192.168.1.5"},
			},
		},
	})
	data := `{"firewall":{"table":{"wan":{"family":"inet","chain":{"input":{"term":{"block":{"when":{"source-address":"@blocked"},"then":{"drop":""}}}}}}}}}`
	tables, err := ParseFirewallConfig(data, groups)
	if err != nil {
		t.Fatalf("ParseFirewallConfig: %v", err)
	}
	if len(tables) != 1 || len(tables[0].Sets) != 1 {
		t.Fatalf("tables/sets = %d/%d, want 1/1", len(tables), len(tables[0].Sets))
	}
	s := tables[0].Sets[0]
	if s.Name != "pg4_blocked" {
		t.Errorf("Set.Name = %q, want pg4_blocked", s.Name)
	}
	if len(s.Elements) != 2 {
		t.Fatalf("Set.Elements len = %d, want 2", len(s.Elements))
	}
	got := map[string]uint32{}
	for _, e := range s.Elements {
		got[e.Value] = e.Timeout
	}
	if _, ok := got["10.0.0.0/24"]; !ok {
		t.Errorf("Elements missing 10.0.0.0/24, got %v", got)
	}
	if _, ok := got["192.168.1.5/32"]; !ok {
		t.Errorf("Elements missing 192.168.1.5/32, got %v", got)
	}
	for v, tmo := range got {
		if tmo != 0 {
			t.Errorf("Element %q default timeout = %d, want 0", v, tmo)
		}
	}
}

// VALIDATES: spec-address-group-consumers-1-forwarding AC-9, AC-18 -- removed
// firewall table set declarations (including timed elements) are refused with
// guidance directing the operator to policy groups, while the internal Set
// model retains timed and untimed elements under SetFlagTimeout.
// PREVENTS: stale table-local set blocks being silently ignored after removal
// or Set.Validate losing element-timeout validation.
func TestParseSetElementTimeout(t *testing.T) {
	data := `{"firewall":{"table":{"wan":{"family":"inet","set":{"blocked":{"type":"ipv4","flags-timeout":[null],"element":{"10.0.0.1":{"timeout":3600},"10.0.0.2":{}}}}}}}}`
	_, err := ParseFirewallConfig(data, emptyPolicyGroups())
	if err == nil {
		t.Fatalf("ParseFirewallConfig(removed set) = nil, want refusal")
	}
	opErr := requireOperErr(t, err)
	if !strings.Contains(opErr.Fix(), "policy address-group") {
		t.Errorf("fix = %q, want guidance pointing to policy address-group", opErr.Fix())
	}

	s := Set{
		Name:  "blocked",
		Type:  SetTypeIPv4,
		Flags: SetFlagTimeout,
		Elements: []SetElement{
			{Value: "10.0.0.1", Timeout: 3600},
			{Value: "10.0.0.2", Timeout: 0},
		},
	}
	if err := s.Validate(); err != nil {
		t.Fatalf("Set.Validate(timed + untimed): %v", err)
	}
	if s.Elements[0].Timeout != 3600 {
		t.Errorf("10.0.0.1 timeout = %d, want 3600", s.Elements[0].Timeout)
	}
	if s.Elements[1].Timeout != 0 {
		t.Errorf("10.0.0.2 timeout = %d, want 0", s.Elements[1].Timeout)
	}
	s.Flags = 0
	if err := s.Validate(); err == nil {
		t.Errorf("Set.Validate(timed element without SetFlagTimeout) = nil, want error")
	}
}

// VALIDATES: review-5 -- BuildAddressGroupSet rejects prefix slices larger than
// maxSetElements rather than building an unbounded nftables set.
func TestParseSetElementsCapExceeded(t *testing.T) {
	prefixes := make([]netip.Prefix, maxSetElements+1)
	for i := range prefixes {
		addr := netip.AddrFrom4([4]byte{10, byte(i >> 16), byte(i >> 8), byte(i)})
		prefixes[i] = netip.PrefixFrom(addr, 32)
	}
	_, err := BuildAddressGroupSet("big", false, prefixes)
	if err == nil || !strings.Contains(err.Error(), "65536") {
		t.Fatalf("expected cap rejection, got %v", err)
	}
}

// VALIDATES: review-7 -- BuildAddressGroupSet returns elements in sorted
// order so reload-with-unchanged-config produces a stable SetElement slice.
func TestParseSetElementsOrdered(t *testing.T) {
	input := []netip.Prefix{
		netip.MustParsePrefix("10.0.0.3/32"),
		netip.MustParsePrefix("10.0.0.1/32"),
		netip.MustParsePrefix("10.0.0.2/32"),
	}
	s, err := BuildAddressGroupSet("s", false, input)
	if err != nil {
		t.Fatalf("BuildAddressGroupSet: %v", err)
	}
	want := []string{"10.0.0.1/32", "10.0.0.2/32", "10.0.0.3/32"}
	for i, e := range s.Elements {
		if e.Value != want[i] {
			t.Errorf("Elements[%d] = %q, want %q", i, e.Value, want[i])
		}
	}
}

// VALIDATES: review-9 -- ParseRateSpec rejects rate = 0 via
// ValidateRate. A zero rate would pass nftables into an invalid rule;
// surfacing it offline is a better operator experience.
func TestParseRateSpecZeroRejects(t *testing.T) {
	if _, err := ParseRateSpec("0/second"); err == nil {
		t.Fatal("expected rate-zero rejection")
	}
	if _, err := ParseRateSpec("0mbytes/minute"); err == nil {
		t.Fatal("expected rate-zero rejection for byte-rate form")
	}
}

// VALIDATES: review-8 -- ParseRateSpec rejects numeric prefixes
// exceeding the 20-digit uint64 domain cap, so a multi-megabyte
// digit string is rejected cheaply rather than walked in full.
func TestParseRateSpecDigitCap(t *testing.T) {
	big := strings.Repeat("9", 40) + "/second"
	if _, err := ParseRateSpec(big); err == nil {
		t.Fatal("expected digit-cap rejection")
	}
}

// VALIDATES: removed firewall table set declarations reject cleanly.
// PREVENTS: stale table set JSON passing silently.
func TestParseSetElementUnknownLeaf(t *testing.T) {
	data := `{"firewall":{"table":{"wan":{"family":"inet","set":{"blocked":{"type":"ipv4","element":{"10.0.0.1":{"timout":60}}}}}}}}`
	_, err := ParseFirewallConfig(data, emptyPolicyGroups())
	if err == nil || !strings.Contains(err.Error(), "set is removed") {
		t.Fatalf("expected removed-set error, got %v", err)
	}
}

// VALIDATES: explicit `none` lowers to an empty interval set with zero elements.
func TestParseSetNoElements(t *testing.T) {
	data := `{"firewall":{"table":{"wan":{"family":"ip","chain":{"input":{"term":{"block":{"when":{"source-address":"none"},"then":{"drop":""}}}}}}}}}`
	tables, err := ParseFirewallConfig(data, emptyPolicyGroups())
	if err != nil {
		t.Fatalf("ParseFirewallConfig: %v", err)
	}
	if len(tables[0].Sets) != 1 || len(tables[0].Sets[0].Elements) != 0 {
		t.Errorf("Sets = %+v, want 1 empty set", tables[0].Sets)
	}
}

// firstMatch drills down to tables[0].Chains[0].Terms[0].Matches[0]
// with an explicit guard at every level so a parser regression fails
// the test with a descriptive message instead of panicking. Tests that
// expect a single-table / single-chain / single-term / single-match
// config should call this rather than indexing by hand.
func firstMatch(t *testing.T, tables []Table) Match {
	t.Helper()
	if len(tables) == 0 {
		t.Fatal("no tables parsed")
	}
	tbl := tables[0]
	if len(tbl.Chains) == 0 {
		t.Fatalf("table %q: no chains parsed", tbl.Name)
	}
	chain := tbl.Chains[0]
	if len(chain.Terms) == 0 {
		t.Fatalf("table %q chain %q: no terms parsed", tbl.Name, chain.Name)
	}
	term := chain.Terms[0]
	if len(term.Matches) == 0 {
		t.Fatalf("table %q chain %q term %q: no matches parsed", tbl.Name, chain.Name, term.Name)
	}
	return term.Matches[0]
}

// firstAction is the action-side sibling of firstMatch with the same
// guard cascade.
func firstAction(t *testing.T, tables []Table) Action {
	t.Helper()
	if len(tables) == 0 {
		t.Fatal("no tables parsed")
	}
	tbl := tables[0]
	if len(tbl.Chains) == 0 {
		t.Fatalf("table %q: no chains parsed", tbl.Name)
	}
	chain := tbl.Chains[0]
	if len(chain.Terms) == 0 {
		t.Fatalf("table %q chain %q: no terms parsed", tbl.Name, chain.Name)
	}
	term := chain.Terms[0]
	if len(term.Actions) == 0 {
		t.Fatalf("table %q chain %q term %q: no actions parsed", tbl.Name, chain.Name, term.Name)
	}
	return term.Actions[0]
}

// VALIDATES: spec-fw-8 AC-1 / AC-13 -- `icmp-type` accepts symbolic
// nftables-style names and numeric fallback, producing MatchICMPType.
// PREVENTS: LNS replacement blocked by missing ICMP type matching.
func TestParseFromICMPType(t *testing.T) {
	tests := []struct {
		name string
		data string
		want uint8
	}{
		{"symbolic echo-request", `{"firewall":{"table":{"t":{"family":"inet","chain":{"c":{"term":{"r":{"when":{"icmp-type":"echo-request"}}}}}}}}}`, 8},
		{"symbolic echo-reply", `{"firewall":{"table":{"t":{"family":"inet","chain":{"c":{"term":{"r":{"when":{"icmp-type":"echo-reply"}}}}}}}}}`, 0},
		{"numeric", `{"firewall":{"table":{"t":{"family":"inet","chain":{"c":{"term":{"r":{"when":{"icmp-type":"42"}}}}}}}}}`, 42},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tables, err := ParseFirewallConfig(tt.data, emptyPolicyGroups())
			if err != nil {
				t.Fatalf("ParseFirewallConfig: %v", err)
			}
			got := firstMatch(t, tables)
			m, ok := got.(MatchICMPType)
			if !ok {
				t.Fatalf("match type = %T, want MatchICMPType", got)
			}
			if m.Type != tt.want {
				t.Errorf("Type = %d, want %d", m.Type, tt.want)
			}
		})
	}
}

// VALIDATES: unknown non-numeric ICMP name rejects rather than silently
// defaulting to zero (echo-reply).
func TestParseFromICMPTypeUnknownRejects(t *testing.T) {
	data := `{"firewall":{"table":{"t":{"family":"inet","chain":{"c":{"term":{"r":{"when":{"icmp-type":"bogus"}}}}}}}}}`
	if _, err := ParseFirewallConfig(data, emptyPolicyGroups()); err == nil {
		t.Error("unknown icmp type must reject")
	}
}

// VALIDATES: spec-fw-8 AC-3 / AC-4 -- ICMPv6 symbolic names.
func TestParseFromICMPv6Type(t *testing.T) {
	tests := []struct {
		name string
		spec string
		want uint8
	}{
		{"echo-request", "echo-request", 128},
		{"neighbor-solicit", "nd-neighbor-solicit", 135},
		{"router-advertisement", "nd-router-advert", 134},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			data := `{"firewall":{"table":{"t":{"family":"inet","chain":{"c":{"term":{"r":{"when":{"icmpv6-type":"` + tt.spec + `"}}}}}}}}}`
			tables, err := ParseFirewallConfig(data, emptyPolicyGroups())
			if err != nil {
				t.Fatalf("ParseFirewallConfig: %v", err)
			}
			got := firstMatch(t, tables)
			m, ok := got.(MatchICMPv6Type)
			if !ok {
				t.Fatalf("match type = %T, want MatchICMPv6Type", got)
			}
			if m.Type != tt.want {
				t.Errorf("Type = %d, want %d", m.Type, tt.want)
			}
		})
	}
}

// VALIDATES: spec-fw-8 AC-5 / AC-6 / AC-14 -- trailing `*` marks a
// wildcard, the `*` is stripped from Name, and an exact name stays
// exact.
// PREVENTS: LNS NAT rules that use `l2tp*` matching zero interfaces.
func TestParseFromInterfaceWildcard(t *testing.T) {
	tests := []struct {
		name       string
		spec       string
		wantName   string
		wantWild   bool
		outputForm bool
	}{
		{"wildcard input", "l2tp*", "l2tp", true, false},
		{"exact input", "eth0", "eth0", false, false},
		{"wildcard output", "veth*", "veth", true, true},
		{"exact output", "eth1", "eth1", false, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			key := "input-interface"
			if tt.outputForm {
				key = "output-interface"
			}
			data := `{"firewall":{"table":{"t":{"family":"inet","chain":{"c":{"term":{"r":{"when":{"` + key + `":"` + tt.spec + `"}}}}}}}}}`
			tables, err := ParseFirewallConfig(data, emptyPolicyGroups())
			if err != nil {
				t.Fatalf("ParseFirewallConfig: %v", err)
			}
			got := firstMatch(t, tables)
			var name string
			var wild bool
			switch m := got.(type) {
			case MatchInputInterface:
				name, wild = m.Name, m.Wildcard
			case MatchOutputInterface:
				name, wild = m.Name, m.Wildcard
			default:
				t.Fatalf("match type = %T, want MatchInputInterface or MatchOutputInterface", got)
			}
			if name != tt.wantName {
				t.Errorf("Name = %q, want %q", name, tt.wantName)
			}
			if wild != tt.wantWild {
				t.Errorf("Wildcard = %v, want %v", wild, tt.wantWild)
			}
		})
	}
}

// VALIDATES: spec-fw-8 AC-7 -- `exclude` in a then-block emits a
// Return verdict so NAT chain evaluation falls back through without
// translation.
// PREVENTS: LNS NAT exclude rules silently dropping through.
func TestParseThenExclude(t *testing.T) {
	data := `{"firewall":{"table":{"t":{"family":"inet","chain":{"c":{"term":{"r":{"then":{"exclude":[null]}}}}}}}}}`
	tables, err := ParseFirewallConfig(data, emptyPolicyGroups())
	if err != nil {
		t.Fatalf("ParseFirewallConfig: %v", err)
	}
	got := firstAction(t, tables)
	if _, ok := got.(Return); !ok {
		t.Errorf("action type = %T, want Return", got)
	}
}

// VALIDATES: AC-10 "Config term with source address @blocked".
// PREVENTS: address-group reference parsing broken.
func TestParseFromSetReference(t *testing.T) {
	groups := policygroup.FromSection(map[string]any{
		"address-group": map[string]any{
			"blocked": map[string]any{"cidr": []any{"198.51.100.0/24"}},
		},
	})
	data := `{"firewall":{"table":{"wan":{"family":"inet","chain":{"input":{"term":{"rule1":{"when":{"source-address":"@blocked"}}}}}}}}}`
	tables, err := ParseFirewallConfig(data, groups)
	if err != nil {
		t.Fatalf("ParseFirewallConfig: %v", err)
	}
	term := tables[0].Chains[0].Terms[0]
	m, ok := term.Matches[0].(MatchInSet)
	if !ok {
		t.Fatalf("match type = %T, want MatchInSet", term.Matches[0])
	}
	if m.SetName != "pg4_blocked" || m.MatchField != SetFieldSourceAddr {
		t.Errorf("MatchInSet = {%q %v}, want {pg4_blocked SetFieldSourceAddr}", m.SetName, m.MatchField)
	}
}

// VALIDATES: gap-5 -- `source-port "@name"` parses into a MatchInSet
// with MatchField=SetFieldSourcePort targeting pgp_<name>.
func TestParseFromSourcePortSetReference(t *testing.T) {
	groups := policygroup.FromSection(map[string]any{
		"port-group": map[string]any{
			"voip": map[string]any{"port": []any{"5060", "5061"}},
		},
	})
	data := `{"firewall":{"table":{"wan":{"family":"inet","chain":{"input":{"term":{"t":{"when":{"source-port":"@voip"}}}}}}}}}`
	tables, err := ParseFirewallConfig(data, groups)
	if err != nil {
		t.Fatalf("ParseFirewallConfig: %v", err)
	}
	term := tables[0].Chains[0].Terms[0]
	m, ok := term.Matches[0].(MatchInSet)
	if !ok {
		t.Fatalf("match type = %T, want MatchInSet", term.Matches[0])
	}
	if m.SetName != "pgp_voip" || m.MatchField != SetFieldSourcePort {
		t.Errorf("MatchInSet = {%q %v}, want {pgp_voip SetFieldSourcePort}", m.SetName, m.MatchField)
	}
}

// VALIDATES: gap-5 -- symmetric destination-port handling.
func TestParseFromDestinationPortSetReference(t *testing.T) {
	groups := policygroup.FromSection(map[string]any{
		"port-group": map[string]any{
			"web": map[string]any{"port": []any{"80", "443"}},
		},
	})
	data := `{"firewall":{"table":{"wan":{"family":"inet","chain":{"input":{"term":{"t":{"when":{"destination-port":"@web"}}}}}}}}}`
	tables, err := ParseFirewallConfig(data, groups)
	if err != nil {
		t.Fatalf("ParseFirewallConfig: %v", err)
	}
	term := tables[0].Chains[0].Terms[0]
	m, ok := term.Matches[0].(MatchInSet)
	if !ok {
		t.Fatalf("match type = %T, want MatchInSet", term.Matches[0])
	}
	if m.SetName != "pgp_web" || m.MatchField != SetFieldDestPort {
		t.Errorf("MatchInSet = {%q %v}, want {pgp_web SetFieldDestPort}", m.SetName, m.MatchField)
	}
}

// VALIDATES: gap-5 -- the group-name inside @name must be a valid identifier.
func TestParsePortMatchInvalidSetName(t *testing.T) {
	tests := []struct {
		name string
		spec string
	}{
		{"empty", "@"},
		{"leading hyphen", "@-bad"},
		{"space inside", "@good bad"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := ResolvePortMatch("source-port", tt.spec, true, emptyPolicyGroups(), NewTableSetCollector()); err == nil {
				t.Fatalf("expected parse error for spec %q", tt.spec)
			}
		})
	}
}

// VALIDATES: AC-9 "Config term with flow offload @flowtable-name".
// PREVENTS: flow offload parsing broken.
func TestParseThenFlowOffload(t *testing.T) {
	data := `{"firewall":{"table":{"wan":{"family":"inet","chain":{"fwd":{"term":{"offload":{"then":{"flow-offload":{"flowtable":"ft0"}}}}}}}}}}`
	tables, err := ParseFirewallConfig(data, emptyPolicyGroups())
	if err != nil {
		t.Fatalf("ParseFirewallConfig: %v", err)
	}
	term := tables[0].Chains[0].Terms[0]
	fo, ok := term.Actions[0].(FlowOffload)
	if !ok {
		t.Fatalf("action type = %T, want FlowOffload", term.Actions[0])
	}
	if fo.FlowtableName != "ft0" {
		t.Errorf("FlowtableName = %q, want %q", fo.FlowtableName, "ft0")
	}
}

// VALIDATES: AC-16 "Base chain parsed with type, hook, priority, policy".
// PREVENTS: base chain fields lost during parsing.
func TestParseBaseChain(t *testing.T) {
	data := `{"firewall":{"table":{"wan":{"family":"inet","chain":{"input":{"type":"filter","hook":"input","priority":"0","policy":"drop"}}}}}}`
	tables, err := ParseFirewallConfig(data, emptyPolicyGroups())
	if err != nil {
		t.Fatalf("ParseFirewallConfig: %v", err)
	}
	chain := tables[0].Chains[0]
	if !chain.IsBase {
		t.Error("expected base chain")
	}
	if chain.Type != ChainFilter {
		t.Errorf("Type = %v, want filter", chain.Type)
	}
	if chain.Hook != HookInput {
		t.Errorf("Hook = %v, want input", chain.Hook)
	}
	if chain.Policy != PolicyDrop {
		t.Errorf("Policy = %v, want drop", chain.Policy)
	}
}

// VALIDATES: AC-13 "Invalid config rejected".
// PREVENTS: invalid families accepted silently.
func TestParseInvalidFamily(t *testing.T) {
	data := `{"firewall":{"table":{"wan":{"family":"invalid"}}}}`
	_, err := ParseFirewallConfig(data, emptyPolicyGroups())
	if err == nil {
		t.Fatal("expected error for invalid family")
	}
}

// VALIDATES: AC-17 "Empty table list returns nil slice".
// PREVENTS: crash on empty firewall section.
func TestParseEmptyFirewall(t *testing.T) {
	data := `{"firewall":{}}`
	tables, err := ParseFirewallConfig(data, emptyPolicyGroups())
	if err != nil {
		t.Fatalf("ParseFirewallConfig: %v", err)
	}
	if len(tables) != 0 {
		t.Errorf("got %d tables, want 0", len(tables))
	}
}

// VALIDATES: AC-18 "No firewall section returns nil".
// PREVENTS: crash when firewall section absent.
func TestParseNoFirewallSection(t *testing.T) {
	data := `{}`
	tables, err := ParseFirewallConfig(data, emptyPolicyGroups())
	if err != nil {
		t.Fatalf("ParseFirewallConfig: %v", err)
	}
	if tables != nil {
		t.Errorf("got %v, want nil", tables)
	}
}

// VALIDATES: AC-8 "Config terms with snat/dnat/masquerade".
// PREVENTS: NAT action parsing broken.
func TestParseThenSNAT(t *testing.T) {
	data := `{"firewall":{"table":{"nat":{"family":"inet","chain":{"post":{"term":{"masq":{"then":{"masquerade":""}}}}}}}}}`
	tables, err := ParseFirewallConfig(data, emptyPolicyGroups())
	if err != nil {
		t.Fatalf("ParseFirewallConfig: %v", err)
	}
	term := tables[0].Chains[0].Terms[0]
	if _, ok := term.Actions[0].(Masquerade); !ok {
		t.Errorf("action type = %T, want Masquerade", term.Actions[0])
	}
}

func TestParseMasqueradeWithPorts(t *testing.T) {
	tests := []struct {
		name    string
		json    string
		port    uint16
		portEnd uint16
	}{
		{
			name:    "range",
			json:    `{"firewall":{"table":{"nat":{"family":"inet","chain":{"post":{"term":{"masq":{"then":{"masquerade":{"port-range":"1024-65535"}}}}}}}}}}`,
			port:    1024,
			portEnd: 65535,
		},
		{
			name: "single",
			json: `{"firewall":{"table":{"nat":{"family":"inet","chain":{"post":{"term":{"masq":{"then":{"masquerade":{"port-range":"8080"}}}}}}}}}}`,
			port: 8080,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tables, err := ParseFirewallConfig(tt.json, emptyPolicyGroups())
			if err != nil {
				t.Fatalf("ParseFirewallConfig: %v", err)
			}
			m, ok := tables[0].Chains[0].Terms[0].Actions[0].(Masquerade)
			if !ok {
				t.Fatalf("action type = %T, want Masquerade", tables[0].Chains[0].Terms[0].Actions[0])
			}
			if m.Port != tt.port {
				t.Errorf("Port = %d, want %d", m.Port, tt.port)
			}
			if m.PortEnd != tt.portEnd {
				t.Errorf("PortEnd = %d, want %d", m.PortEnd, tt.portEnd)
			}
		})
	}
}

func TestParseMasqueradeWithFlags(t *testing.T) {
	tests := []struct {
		name string
		json string
		flag uint32
	}{
		{"random", `{"firewall":{"table":{"nat":{"family":"inet","chain":{"post":{"term":{"masq":{"then":{"masquerade":{"random":""}}}}}}}}}}`, MasqFlagRandom},
		{"random full", `{"firewall":{"table":{"nat":{"family":"inet","chain":{"post":{"term":{"masq":{"then":{"masquerade":{"random":{"full":""}}}}}}}}}}}`, MasqFlagFullyRandom},
		{"persistent", `{"firewall":{"table":{"nat":{"family":"inet","chain":{"post":{"term":{"masq":{"then":{"masquerade":{"persistent":""}}}}}}}}}}`, MasqFlagPersistent},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tables, err := ParseFirewallConfig(tt.json, emptyPolicyGroups())
			if err != nil {
				t.Fatalf("ParseFirewallConfig: %v", err)
			}
			m, ok := tables[0].Chains[0].Terms[0].Actions[0].(Masquerade)
			if !ok {
				t.Fatalf("action type = %T, want Masquerade", tables[0].Chains[0].Terms[0].Actions[0])
			}
			if m.Flags != tt.flag {
				t.Errorf("Flags = %#x, want %#x", m.Flags, tt.flag)
			}
		})
	}
}

func TestParseMasqueradePortsAndFlagsMutuallyExclusive(t *testing.T) {
	data := `{"firewall":{"table":{"nat":{"family":"inet","chain":{"post":{"term":{"masq":{"then":{"masquerade":{"port-range":"1024","random":""}}}}}}}}}}`
	_, err := ParseFirewallConfig(data, emptyPolicyGroups())
	if err == nil {
		t.Fatal("expected error for masquerade with both port-range and flags")
	}
}

func TestParseMasqueradeInvalidPort(t *testing.T) {
	data := `{"firewall":{"table":{"nat":{"family":"inet","chain":{"post":{"term":{"masq":{"then":{"masquerade":{"port-range":"0"}}}}}}}}}}}`
	_, err := ParseFirewallConfig(data, emptyPolicyGroups())
	if err == nil {
		t.Fatal("expected error for masquerade port 0")
	}
}

func TestParseMasqueradeInvertedRange(t *testing.T) {
	data := `{"firewall":{"table":{"nat":{"family":"inet","chain":{"post":{"term":{"masq":{"then":{"masquerade":{"port-range":"65535-1024"}}}}}}}}}}}`
	_, err := ParseFirewallConfig(data, emptyPolicyGroups())
	if err == nil {
		t.Fatal("expected error for inverted port range")
	}
}

// VALIDATES: when-block protocol keyword.
// PREVENTS: protocol match parsing broken.
func TestParseFromProtocol(t *testing.T) {
	data := `{"firewall":{"table":{"wan":{"family":"inet","chain":{"input":{"term":{"rule1":{"when":{"protocol":"tcp"}}}}}}}}}`
	tables, err := ParseFirewallConfig(data, emptyPolicyGroups())
	if err != nil {
		t.Fatalf("ParseFirewallConfig: %v", err)
	}
	term := tables[0].Chains[0].Terms[0]
	m, ok := term.Matches[0].(MatchProtocol)
	if !ok {
		t.Fatalf("match type = %T, want MatchProtocol", term.Matches[0])
	}
	if m.Protocol != "tcp" {
		t.Errorf("Protocol = %q, want %q", m.Protocol, "tcp")
	}
}

// VALIDATES: then-block counter keyword (container shape after the
// type-empty → presence-container migration).
// PREVENTS: counter action parsing broken.
func TestParseThenCounter(t *testing.T) {
	data := `{"firewall":{"table":{"wan":{"family":"inet","chain":{"input":{"term":{"rule1":{"then":{"counter":{"name":"my-counter"}}}}}}}}}}`
	tables, err := ParseFirewallConfig(data, emptyPolicyGroups())
	if err != nil {
		t.Fatalf("ParseFirewallConfig: %v", err)
	}
	term := tables[0].Chains[0].Terms[0]
	c, ok := term.Actions[0].(Counter)
	if !ok {
		t.Fatalf("action type = %T, want Counter", term.Actions[0])
	}
	if c.Name != "my-counter" {
		t.Errorf("Counter.Name = %q, want %q", c.Name, "my-counter")
	}
}

// VALIDATES: anonymous counter (no name leaf) parses into Counter{Name:""}.
// PREVENTS: a regression where the presence-container form with empty
// body fails to emit an action.
func TestParseThenCounterAnonymous(t *testing.T) {
	data := `{"firewall":{"table":{"wan":{"family":"inet","chain":{"input":{"term":{"rule1":{"then":{"counter":{},"accept":[null]}}}}}}}}}`
	tables, err := ParseFirewallConfig(data, emptyPolicyGroups())
	if err != nil {
		t.Fatalf("ParseFirewallConfig: %v", err)
	}
	acts := tables[0].Chains[0].Terms[0].Actions
	var counter *Counter
	for i := range acts {
		if c, ok := acts[i].(Counter); ok {
			counter = &c
			break
		}
	}
	if counter == nil {
		t.Fatalf("no Counter action in %v", acts)
	}
	if counter.Name != "" {
		t.Errorf("Counter.Name = %q, want empty", counter.Name)
	}
}

// Boundary: port range parsing.
func TestParsePortRange(t *testing.T) {
	data := `{"firewall":{"table":{"wan":{"family":"inet","chain":{"input":{"term":{"rule1":{"when":{"destination-port":"5060-5061"}}}}}}}}}`
	tables, err := ParseFirewallConfig(data, emptyPolicyGroups())
	if err != nil {
		t.Fatalf("ParseFirewallConfig: %v", err)
	}
	term := tables[0].Chains[0].Terms[0]
	m, ok := term.Matches[0].(MatchDestinationPort)
	if !ok {
		t.Fatalf("match type = %T, want MatchDestinationPort", term.Matches[0])
	}
	if len(m.Ranges) != 1 || m.Ranges[0].Lo != 5060 || m.Ranges[0].Hi != 5061 {
		t.Errorf("Ranges = %+v, want [{5060 5061}]", m.Ranges)
	}
}

// VALIDATES: comma-separated port specs expand to multiple ranges.
// PREVENTS: silent truncation to the first entry.
func TestParsePortList(t *testing.T) {
	data := `{"firewall":{"table":{"wan":{"family":"inet","chain":{"input":{"term":{"voip":{"when":{"destination-port":"5060-5061,16384-32767"}}}}}}}}}`
	tables, err := ParseFirewallConfig(data, emptyPolicyGroups())
	if err != nil {
		t.Fatalf("ParseFirewallConfig: %v", err)
	}
	m, ok := tables[0].Chains[0].Terms[0].Matches[0].(MatchDestinationPort)
	if !ok {
		t.Fatalf("match type = %T, want MatchDestinationPort", tables[0].Chains[0].Terms[0].Matches[0])
	}
	want := []PortRange{{Lo: 5060, Hi: 5061}, {Lo: 16384, Hi: 32767}}
	if len(m.Ranges) != len(want) {
		t.Fatalf("Ranges = %+v, want %+v", m.Ranges, want)
	}
	for i, r := range m.Ranges {
		if r != want[i] {
			t.Errorf("Ranges[%d] = %+v, want %+v", i, r, want[i])
		}
	}
}

func TestParseNamedSet(t *testing.T) {
	groups := policygroup.FromSection(map[string]any{
		"address-group": map[string]any{
			"blocked": map[string]any{"cidr": []any{"198.51.100.0/24"}},
		},
	})
	data := `{"firewall":{"table":{"wan":{"family":"inet","chain":{"input":{"term":{"block":{"when":{"source-address":"@blocked"},"then":{"drop":""}}}}}}}}}`
	tables, err := ParseFirewallConfig(data, groups)
	if err != nil {
		t.Fatalf("ParseFirewallConfig: %v", err)
	}
	if len(tables[0].Sets) != 1 {
		t.Fatalf("got %d sets, want 1", len(tables[0].Sets))
	}
	s := tables[0].Sets[0]
	if s.Name != "pg4_blocked" {
		t.Errorf("Set.Name = %q, want %q", s.Name, "pg4_blocked")
	}
	if s.Type != SetTypeIPv4 {
		t.Errorf("Set.Type = %v, want SetTypeIPv4", s.Type)
	}
	if s.Flags&SetFlagInterval == 0 {
		t.Error("expected SetFlagInterval set")
	}
}

// VALIDATES: tcp-mss parses to SetTCPMSS with the given size.
func TestParseThenTCPMSSSet(t *testing.T) {
	data := `{"firewall":{"table":{"wan":{"family":"inet","chain":{"fwd":{"term":{"clamp":{"then":{"tcp-mss":"1400"}}}}}}}}}`
	tables, err := ParseFirewallConfig(data, emptyPolicyGroups())
	if err != nil {
		t.Fatalf("ParseFirewallConfig: %v", err)
	}
	got := firstAction(t, tables)
	mss, ok := got.(SetTCPMSS)
	if !ok {
		t.Fatalf("action type = %T, want SetTCPMSS", got)
	}
	if mss.Size != 1400 {
		t.Errorf("SetTCPMSS.Size = %d, want 1400", mss.Size)
	}
}

// VALIDATES: tcp-mss rejects zero.
func TestParseThenTCPMSSSetZeroRejects(t *testing.T) {
	data := `{"firewall":{"table":{"wan":{"family":"inet","chain":{"fwd":{"term":{"clamp":{"then":{"tcp-mss":"0"}}}}}}}}}`
	if _, err := ParseFirewallConfig(data, emptyPolicyGroups()); err == nil {
		t.Fatal("tcp-mss 0 must reject")
	}
}

// VALIDATES: tcp-mss rejects non-numeric values.
func TestParseThenTCPMSSSetInvalidRejects(t *testing.T) {
	data := `{"firewall":{"table":{"wan":{"family":"inet","chain":{"fwd":{"term":{"clamp":{"then":{"tcp-mss":"abc"}}}}}}}}}`
	if _, err := ParseFirewallConfig(data, emptyPolicyGroups()); err == nil {
		t.Fatal("tcp-mss abc must reject")
	}
}

// VALIDATES: the empty leaf tcp-mss-clamp-to-pmtu parses to
// ClampTCPMSSToPMTU, and a term that also sets tcp-mss parses to both
// actions so that verify (TestValidateClampToPMTUHook, AC-5 of
// spec-home-cpe-9) can refuse the pair naming both leaves.
// PREVENTS: the leaf being dropped in parsing, which would leave a term with
// no MSS write and no error.
func TestParseTCPMSSClampToPMTU(t *testing.T) {
	data := `{"firewall":{"table":{"wan":{"family":"inet","chain":{"fwd":{"term":{"clamp":{"then":{"tcp-mss-clamp-to-pmtu":""}}}}}}}}}`
	tables, err := ParseFirewallConfig(data, emptyPolicyGroups())
	if err != nil {
		t.Fatalf("ParseFirewallConfig: %v", err)
	}
	if _, ok := firstAction(t, tables).(ClampTCPMSSToPMTU); !ok {
		t.Fatalf("action type = %T, want ClampTCPMSSToPMTU", firstAction(t, tables))
	}

	both := `{"firewall":{"table":{"wan":{"family":"inet","chain":{"fwd":{"term":{"clamp":{"then":{"tcp-mss":"1400","tcp-mss-clamp-to-pmtu":""}}}}}}}}}`
	tables, err = ParseFirewallConfig(both, emptyPolicyGroups())
	if err != nil {
		t.Fatalf("ParseFirewallConfig both: %v", err)
	}
	actions := tables[0].Chains[0].Terms[0].Actions
	var fixed, route bool
	for _, a := range actions {
		switch a.(type) {
		case SetTCPMSS:
			fixed = true
		case ClampTCPMSSToPMTU:
			route = true
		}
	}
	if !fixed {
		t.Errorf("actions %+v carry no SetTCPMSS", actions)
	}
	if !route {
		t.Errorf("actions %+v carry no ClampTCPMSSToPMTU", actions)
	}
	tables[0].Chains[0].IsBase = true
	tables[0].Chains[0].Type = ChainFilter
	tables[0].Chains[0].Hook = HookForward
	tables[0].Chains[0].Policy = PolicyAccept
	err = ValidateTables(tables)
	if err == nil {
		t.Fatal("a term with tcp-mss and tcp-mss-clamp-to-pmtu must be refused")
	}
	for _, want := range []string{"tcp-mss and tcp-mss-clamp-to-pmtu", `term "clamp"`} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not name %q", err, want)
		}
	}
}

func TestParseFlowtable(t *testing.T) {
	data := `{"firewall":{"table":{"wan":{"family":"inet","flowtable":{"ft0":{"hook":"ingress","priority":"-100","device":["eth0","eth1"]}}}}}}`
	tables, err := ParseFirewallConfig(data, emptyPolicyGroups())
	if err != nil {
		t.Fatalf("ParseFirewallConfig: %v", err)
	}
	if len(tables[0].Flowtables) != 1 {
		t.Fatalf("got %d flowtables, want 1", len(tables[0].Flowtables))
	}
	ft := tables[0].Flowtables[0]
	if ft.Name != "ft0" {
		t.Errorf("Name = %q, want %q", ft.Name, "ft0")
	}
	if ft.Hook != HookIngress {
		t.Errorf("Hook = %v, want ingress", ft.Hook)
	}
	if ft.Priority != -100 {
		t.Errorf("Priority = %d, want -100", ft.Priority)
	}
	if len(ft.Devices) != 2 {
		t.Errorf("Devices len = %d, want 2", len(ft.Devices))
	}
}

// --- Global Options tests. ---

// VALIDATES: AC-1 all-ping enable -> icmp_echo_ignore_all=0.
// VALIDATES: AC-2 syn-cookies disable -> tcp_syncookies=0.
func TestExtractGlobalOptions(t *testing.T) {
	data := `{"firewall":{"global-options":{"all-ping":"enable","syn-cookies":"disable","log-martians":"enable"}}}`
	got, err := ExtractGlobalOptions(data)
	if err != nil {
		t.Fatalf("ExtractGlobalOptions: %v", err)
	}
	want := map[string]string{
		"net.ipv4.icmp_echo_ignore_all":  "0",
		"net.ipv4.tcp_syncookies":        "0",
		"net.ipv4.conf.all.log_martians": "1",
	}
	if len(got) != len(want) {
		t.Fatalf("got %d entries, want %d: %v", len(got), len(want), got)
	}
	for k, wv := range want {
		if gv, ok := got[k]; !ok || gv != wv {
			t.Errorf("key %s = %q, want %q", k, gv, wv)
		}
	}
}

// VALIDATES: AC-8 no global-options -> empty map.
func TestExtractGlobalOptionsEmpty(t *testing.T) {
	data := `{"firewall":{"table":{"wan":{"family":"inet"}}}}`
	got, err := ExtractGlobalOptions(data)
	if err != nil {
		t.Fatalf("ExtractGlobalOptions: %v", err)
	}
	if len(got) != 0 {
		t.Errorf("expected empty map, got %v", got)
	}
}

// VALIDATES: AC-3 source-validation strict -> rp_filter=1.
// VALIDATES: AC-4 source-validation loose -> rp_filter=2.
// VALIDATES: AC-5 source-validation disable -> rp_filter=0.
func TestExtractGlobalOptionsSourceValidation(t *testing.T) {
	tests := []struct {
		val  string
		want string
	}{
		{"strict", "1"},
		{"loose", "2"},
		{"disable", "0"},
	}
	for _, tc := range tests {
		data := `{"firewall":{"global-options":{"source-validation":"` + tc.val + `"}}}`
		got, err := ExtractGlobalOptions(data)
		if err != nil {
			t.Fatalf("source-validation %s: %v", tc.val, err)
		}
		if v := got["net.ipv4.conf.all.rp_filter"]; v != tc.want {
			t.Errorf("source-validation %s: rp_filter = %q, want %q", tc.val, v, tc.want)
		}
	}
}

// VALIDATES: inverted semantics: all-ping enable = icmp_echo_ignore_all 0.
func TestGlobalOptionsInvertedSemantics(t *testing.T) {
	tests := []struct {
		keyword string
		val     string
		key     string
		want    string
	}{
		{"all-ping", "enable", "net.ipv4.icmp_echo_ignore_all", "0"},
		{"all-ping", "disable", "net.ipv4.icmp_echo_ignore_all", "1"},
		{"broadcast-ping", "enable", "net.ipv4.icmp_echo_ignore_broadcasts", "0"},
		{"broadcast-ping", "disable", "net.ipv4.icmp_echo_ignore_broadcasts", "1"},
	}
	for _, tc := range tests {
		data := `{"firewall":{"global-options":{"` + tc.keyword + `":"` + tc.val + `"}}}`
		got, err := ExtractGlobalOptions(data)
		if err != nil {
			t.Fatalf("%s %s: %v", tc.keyword, tc.val, err)
		}
		if v := got[tc.key]; v != tc.want {
			t.Errorf("%s %s: %s = %q, want %q", tc.keyword, tc.val, tc.key, v, tc.want)
		}
	}
}

func TestExtractGlobalOptionsAllKeywords(t *testing.T) {
	data := `{"firewall":{"global-options":{
		"all-ping":"enable",
		"broadcast-ping":"disable",
		"syn-cookies":"enable",
		"receive-redirects":"disable",
		"send-redirects":"disable",
		"source-validation":"strict",
		"log-martians":"enable",
		"ipv6-receive-redirects":"disable",
		"ipv6-src-route":"disable"
	}}}`
	got, err := ExtractGlobalOptions(data)
	if err != nil {
		t.Fatalf("ExtractGlobalOptions: %v", err)
	}
	want := map[string]string{
		"net.ipv4.icmp_echo_ignore_all":         "0",
		"net.ipv4.icmp_echo_ignore_broadcasts":  "1",
		"net.ipv4.tcp_syncookies":               "1",
		"net.ipv4.conf.all.accept_redirects":    "0",
		"net.ipv4.conf.all.send_redirects":      "0",
		"net.ipv4.conf.all.rp_filter":           "1",
		"net.ipv4.conf.all.log_martians":        "1",
		"net.ipv6.conf.all.accept_redirects":    "0",
		"net.ipv6.conf.all.accept_source_route": "0",
	}
	if len(got) != len(want) {
		t.Fatalf("got %d entries, want %d", len(got), len(want))
	}
	for k, wv := range want {
		if gv := got[k]; gv != wv {
			t.Errorf("key %s = %q, want %q", k, gv, wv)
		}
	}
}

func TestExtractGlobalOptionsUnknownKeywordRejects(t *testing.T) {
	data := `{"firewall":{"global-options":{"bogus":"enable"}}}`
	if _, err := ExtractGlobalOptions(data); err == nil {
		t.Fatal("unknown keyword must reject")
	}
}

func TestExtractGlobalOptionsInvalidValueRejects(t *testing.T) {
	data := `{"firewall":{"global-options":{"all-ping":"maybe"}}}`
	if _, err := ExtractGlobalOptions(data); err == nil {
		t.Fatal("invalid value must reject")
	}
}

func TestExtractGlobalOptionsNoFirewall(t *testing.T) {
	data := `{"bgp":{}}`
	got, err := ExtractGlobalOptions(data)
	if err != nil {
		t.Fatalf("ExtractGlobalOptions: %v", err)
	}
	if len(got) != 0 {
		t.Errorf("expected empty map, got %v", got)
	}
}

// VALIDATES: ExtractGlobalOptions rejects non-object firewall and global-options values instead of returning an empty map.
// PREVENTS: malformed firewall or global-options containers silently collapsing into zero sysctl defaults.
func TestExtractGlobalOptionsNonObjectRejects(t *testing.T) {
	for _, tc := range []struct {
		name string
		data string
	}{
		{name: "firewall is string", data: `{"firewall":"not-an-object"}`},
		{name: "global-options is string", data: `{"firewall":{"global-options":"not-an-object"}}`},
		{name: "global-options is array", data: `{"firewall":{"global-options":[]}}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := ExtractGlobalOptions(tc.data); err == nil {
				t.Fatalf("ExtractGlobalOptions(%s) succeeded, want error", tc.data)
			}
		})
	}
}

// VALIDATES: AC-4 source-asn emits v4 MatchInSet + v6 expanded term.
// PREVENTS: set name mismatch between config parser and IRR plugin.
func TestParseFromSourceASN(t *testing.T) {
	data := `{"firewall":{"table":{"wan":{"family":"inet","chain":{"input":{"term":{"t":{"when":{"source-asn":"13335"}}}}}}}}}`
	tables, err := ParseFirewallConfig(data, emptyPolicyGroups())
	if err != nil {
		t.Fatalf("ParseFirewallConfig: %v", err)
	}
	terms := tables[0].Chains[0].Terms
	if len(terms) != 2 {
		t.Fatalf("expected 2 terms (v4+v6), got %d", len(terms))
	}
	v4, ok := terms[0].Matches[0].(MatchInSet)
	if !ok {
		t.Fatalf("v4 match type = %T, want MatchInSet", terms[0].Matches[0])
	}
	if v4.SetName != "irr_v4_AS13335" || v4.MatchField != SetFieldSourceAddr {
		t.Errorf("v4 match = {%q %v}, want {irr_v4_AS13335 SetFieldSourceAddr}", v4.SetName, v4.MatchField)
	}
	v6, ok := terms[1].Matches[0].(MatchInSet)
	if !ok {
		t.Fatalf("v6 match type = %T, want MatchInSet", terms[1].Matches[0])
	}
	if v6.SetName != "irr_v6_AS13335" || v6.MatchField != SetFieldSourceAddr {
		t.Errorf("v6 match = {%q %v}, want {irr_v6_AS13335 SetFieldSourceAddr}", v6.SetName, v6.MatchField)
	}
	if terms[1].Name != "t_v6" {
		t.Errorf("v6 term name = %q, want t_v6", terms[1].Name)
	}
}

// VALIDATES: AC-7 destination-asn emits MatchInSet with SetFieldDestAddr.
func TestParseFromDestinationASN(t *testing.T) {
	data := `{"firewall":{"table":{"wan":{"family":"inet","chain":{"fwd":{"term":{"t":{"when":{"destination-asn":"64496"}}}}}}}}}`
	tables, err := ParseFirewallConfig(data, emptyPolicyGroups())
	if err != nil {
		t.Fatalf("ParseFirewallConfig: %v", err)
	}
	terms := tables[0].Chains[0].Terms
	if len(terms) != 2 {
		t.Fatalf("expected 2 terms, got %d", len(terms))
	}
	v4, ok := terms[0].Matches[0].(MatchInSet)
	if !ok {
		t.Fatalf("v4 match type = %T, want MatchInSet", terms[0].Matches[0])
	}
	if v4.SetName != "irr_v4_AS64496" || v4.MatchField != SetFieldDestAddr {
		t.Errorf("v4 match = {%q %v}, want {irr_v4_AS64496 SetFieldDestAddr}", v4.SetName, v4.MatchField)
	}
	v6, ok := terms[1].Matches[0].(MatchInSet)
	if !ok {
		t.Fatalf("v6 match type = %T, want MatchInSet", terms[1].Matches[0])
	}
	if v6.SetName != "irr_v6_AS64496" || v6.MatchField != SetFieldDestAddr {
		t.Errorf("v6 match = {%q %v}, want {irr_v6_AS64496 SetFieldDestAddr}", v6.SetName, v6.MatchField)
	}
}

// VALIDATES: AC-6 source-as-set emits v4+v6 terms.
func TestParseFromSourceASSet(t *testing.T) {
	data := `{"firewall":{"table":{"wan":{"family":"inet","chain":{"input":{"term":{"t":{"when":{"source-as-set":"AS-CLOUDFLARE"}}}}}}}}}`
	tables, err := ParseFirewallConfig(data, emptyPolicyGroups())
	if err != nil {
		t.Fatalf("ParseFirewallConfig: %v", err)
	}
	terms := tables[0].Chains[0].Terms
	if len(terms) != 2 {
		t.Fatalf("expected 2 terms, got %d", len(terms))
	}
	v4, ok := terms[0].Matches[0].(MatchInSet)
	if !ok {
		t.Fatalf("v4 match type = %T, want MatchInSet", terms[0].Matches[0])
	}
	if v4.SetName != "irr_v4_AS-CLOUDFLARE" || v4.MatchField != SetFieldSourceAddr {
		t.Errorf("v4 match = {%q %v}, want {irr_v4_AS-CLOUDFLARE SetFieldSourceAddr}", v4.SetName, v4.MatchField)
	}
	v6, ok := terms[1].Matches[0].(MatchInSet)
	if !ok {
		t.Fatalf("v6 match type = %T, want MatchInSet", terms[1].Matches[0])
	}
	if v6.SetName != "irr_v6_AS-CLOUDFLARE" || v6.MatchField != SetFieldSourceAddr {
		t.Errorf("v6 match = {%q %v}, want {irr_v6_AS-CLOUDFLARE SetFieldSourceAddr}", v6.SetName, v6.MatchField)
	}
}

// VALIDATES: term without IRR matches is NOT expanded.
func TestParseFromNoIRRNoExpansion(t *testing.T) {
	data := `{"firewall":{"table":{"wan":{"family":"inet","chain":{"input":{"term":{"t":{"when":{"source-address":"10.0.0.0/8"}}}}}}}}}`
	tables, err := ParseFirewallConfig(data, emptyPolicyGroups())
	if err != nil {
		t.Fatalf("ParseFirewallConfig: %v", err)
	}
	terms := tables[0].Chains[0].Terms
	if len(terms) != 1 {
		t.Fatalf("expected 1 term (no IRR expansion), got %d", len(terms))
	}
}

// VALIDATES: AC-1, AC-2 -- a table term matching by ASN or AS-SET parses AND
// passes verify-time validation, for each of the four IRR leaves. The parser
// emits a MatchInSet naming a set another registry owner supplies, so the
// unknown-set guard must accept it instead of refusing the whole config.
// PREVENTS: the firewall guide's operator-workflow step 3 being impossible to
// commit. Before the fix every IRR table term was refused with
// `match references unknown set "irr_v4_AS13335"`, because the parser test
// stopped at the parse and never called ValidateTables.
func TestParseAndValidateSourceASN(t *testing.T) {
	tests := []struct {
		leaf   string
		value  string
		wantV4 string
		wantV6 string
		field  SetFieldType
	}{
		{"source-asn", "13335", "irr_v4_AS13335", "irr_v6_AS13335", SetFieldSourceAddr},
		{"source-as-set", "AS-CLOUDFLARE", "irr_v4_AS-CLOUDFLARE", "irr_v6_AS-CLOUDFLARE", SetFieldSourceAddr},
		{"destination-asn", "64496", "irr_v4_AS64496", "irr_v6_AS64496", SetFieldDestAddr},
		{"destination-as-set", "AS-EXAMPLE", "irr_v4_AS-EXAMPLE", "irr_v6_AS-EXAMPLE", SetFieldDestAddr},
	}
	for _, tt := range tests {
		t.Run(tt.leaf, func(t *testing.T) {
			data := `{"firewall":{"table":{"wan":{"family":"inet","chain":{"input":{"type":"filter","hook":"input","priority":"0","policy":"drop","term":{"t":{"when":{"` +
				tt.leaf + `":"` + tt.value + `"},"then":{"drop":""}}}}}}}}}`
			tables, err := ParseFirewallConfig(data, emptyPolicyGroups())
			if err != nil {
				t.Fatalf("ParseFirewallConfig: %v", err)
			}
			terms := tables[0].Chains[0].Terms
			if len(terms) != 2 {
				t.Fatalf("expected 2 terms (v4+v6), got %d", len(terms))
			}
			v4, ok := terms[0].Matches[0].(MatchInSet)
			if !ok {
				t.Fatalf("v4 match type = %T, want MatchInSet", terms[0].Matches[0])
			}
			if v4.SetName != tt.wantV4 || v4.MatchField != tt.field {
				t.Errorf("v4 match = {%q %v}, want {%q %v}", v4.SetName, v4.MatchField, tt.wantV4, tt.field)
			}
			v6, ok := terms[1].Matches[0].(MatchInSet)
			if !ok {
				t.Fatalf("v6 match type = %T, want MatchInSet", terms[1].Matches[0])
			}
			if v6.SetName != tt.wantV6 || v6.MatchField != tt.field {
				t.Errorf("v6 match = {%q %v}, want {%q %v}", v6.SetName, v6.MatchField, tt.wantV6, tt.field)
			}
			if err := ValidateTables(tables); err != nil {
				t.Fatalf("ValidateTables rejected an IRR table term: %v", err)
			}
		})
	}
}

// chainConfig builds one firewall config section holding a single base chain,
// so the three term-order tests below share one skeleton. terms is the `term`
// object and order is the JSON array delivered beside it, or "" for a section
// that carries no order at all.
func chainConfig(terms, order string) string {
	chain := `"type":"filter","hook":"input","priority":"0","policy":"drop","term":` + terms
	if order != "" {
		chain += `,"` + configorder.OrderKey("term") + `":` + order
	}
	return `{"firewall":{"table":{"wan":{"family":"inet","chain":{"input":{` + chain + `}}}}}}`
}

// threeTermsJSON holds three terms whose alphabetical order (a-drop, m-log,
// z-accept) matches neither ordering the test asks for, so no sort can pass.
const threeTermsJSON = `{` +
	`"z-accept":{"when":{"destination-port":"22"}},` +
	`"a-drop":{"when":{"destination-port":"80"}},` +
	`"m-log":{"when":{"destination-port":"443"}}}`

// TestParseChainTermOrderFollowsTheOperator parses a chain of three terms
// written in a non-alphabetical order, with the order delivered beside the
// list, and parses it again with the order reversed.
//
// VALIDATES: AC-4. Chain terms reach the backend in the order the operator
// wrote them. The backend emits one nft rule per term in slice order, so this
// slice IS the rule evaluation order on a first-match-wins dataplane.
// PREVENTS: the severe half of the ordered-list defect. parseChain used to
// range the delivered Go map with no sort at all, so the rule order of every
// firewall chain was whatever Go's randomized map iteration produced, and it
// changed on every config load. A drop term written above an accept term would
// silently swap places between one reload and the next.
//
// The names are chosen so no accident passes: alphabetical order is
// a-drop, m-log, z-accept, and neither row asks for that.
func TestParseChainTermOrderFollowsTheOperator(t *testing.T) {
	for _, tc := range []struct {
		name  string
		order string
		want  []string
	}{
		{"as the operator wrote them", `["z-accept","a-drop","m-log"]`, []string{"z-accept", "a-drop", "m-log"}},
		{"with the chain rewritten", `["m-log","z-accept","a-drop"]`, []string{"m-log", "z-accept", "a-drop"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tables, err := ParseFirewallConfig(chainConfig(threeTermsJSON, tc.order), emptyPolicyGroups())
			if err != nil {
				t.Fatalf("ParseFirewallConfig: %v", err)
			}
			chain := tables[0].Chains[0]
			if len(chain.Terms) != len(tc.want) {
				t.Fatalf("got %d terms, want %d", len(chain.Terms), len(tc.want))
			}
			for i := range tc.want {
				if chain.Terms[i].Name != tc.want[i] {
					got := make([]string, len(chain.Terms))
					for j := range chain.Terms {
						got[j] = chain.Terms[j].Name
					}
					t.Fatalf("term order is %v, want %v", got, tc.want)
				}
			}
		})
	}
}

// TestParseChainRefusesTermsWithNoOrder parses a chain of two terms with no
// order delivered beside them.
//
// VALIDATES: a multi-term chain whose order was not delivered is refused,
// naming the chain.
// PREVENTS: the silent failure returning. An arbitrary rule order on a
// first-match-wins dataplane is worse than a config that does not load, so the
// answer to a missing order is an error rather than a sort.
func TestParseChainRefusesTermsWithNoOrder(t *testing.T) {
	_, err := ParseFirewallConfig(chainConfig(
		`{"a-drop":{"when":{"destination-port":"80"}},"z-accept":{"when":{"destination-port":"22"}}}`, ""), emptyPolicyGroups())
	if err == nil {
		t.Fatal("a two-term chain with no delivered order was accepted")
	}
	if !strings.Contains(err.Error(), "no order") {
		t.Errorf("error %q does not say the order was missing", err.Error())
	}
	if !strings.Contains(err.Error(), "input") {
		t.Errorf("error %q does not name the chain", err.Error())
	}
}

// TestParseChainSingleTermNeedsNoOrder parses a one-term chain with no order
// key, which is the shape most chains have.
//
// VALIDATES: one term needs no order, so the reserved key stays out of the
// payload for the common case.
// PREVENTS: the refusal above from rejecting a config that has nothing to be
// ambiguous about.
func TestParseChainSingleTermNeedsNoOrder(t *testing.T) {
	tables, err := ParseFirewallConfig(chainConfig(
		`{"a-drop":{"when":{"destination-port":"80"}}}`, ""), emptyPolicyGroups())
	if err != nil {
		t.Fatalf("ParseFirewallConfig: %v", err)
	}
	if len(tables[0].Chains[0].Terms) != 1 {
		t.Fatalf("got %d terms, want 1", len(tables[0].Chains[0].Terms))
	}
}

// VALIDATES: AC-1, AC-2 -- one term referencing source-address @home and
// destination-address @abroad lowers to two distinct per-side sets with
// disjoint prefixes, reusing @home across two rules in one table shares one
// set per family, and a second table referencing @home gets its own sets.
// PREVENTS: source/destination set-name collision or duplicate sets within
// one table.
func TestGeoIPSetNamesPerSide(t *testing.T) {
	registerTestSourcedSources(t)

	store := newMemStateStore()
	homeID := policygroup.SourceIdentity{Kind: "url", URL: "https://lists.example.net/home.txt"}
	abroadID := policygroup.SourceIdentity{Kind: "url", URL: "https://lists.example.net/abroad.txt"}

	dsHome := store.putDataset(t, "home", homeID, 1,
		[]netip.Prefix{mustTestPrefix("198.51.100.0/24")},
		[]netip.Prefix{mustTestPrefix("2001:db8:1::/48")},
	)
	dsAbroad := store.putDataset(t, "abroad", abroadID, 2,
		[]netip.Prefix{mustTestPrefix("203.0.113.0/24")},
		[]netip.Prefix{mustTestPrefix("2001:db8:2::/48")},
	)

	groups := policygroup.FromSection(map[string]any{
		"address-group": map[string]any{
			"home":   map[string]any{"url": homeID.URL},
			"abroad": map[string]any{"url": abroadID.URL},
		},
	})
	datasets := sourcedDatasetMap{
		"home":   dsHome,
		"abroad": dsAbroad,
	}

	fwJSON := `{"firewall":{"table":{` +
		`"wan":{"family":"inet","chain":{"forward":{"type":"filter","hook":"forward","priority":"0","policy":"accept",` +
		`"term":{"home-to-abroad":{"when":{"source-address":"@home","destination-address":"@abroad"},"then":{"drop":""}},` +
		`"to-home":{"when":{"destination-address":"@home"},"then":{"accept":""}}},` +
		`"` + configorder.OrderKey("term") + `":["home-to-abroad","to-home"]}}},` +
		`"dmz":{"family":"inet","chain":{"input":{"type":"filter","hook":"input","priority":"0","policy":"accept",` +
		`"term":{"from-home":{"when":{"source-address":"@home"},"then":{"accept":""}}}}}}` +
		`}}}`

	parsed, err := ParseFirewallConfigWithDatasets(fwJSON, groups, datasets)
	if err != nil {
		t.Fatalf("ParseFirewallConfigWithDatasets: %v", err)
	}
	if len(parsed.Tables) != 2 {
		t.Fatalf("tables len = %d, want 2", len(parsed.Tables))
	}

	homeV4, homeV6 := policygroup.SetNames("home")
	abroadV4, abroadV6 := policygroup.SetNames("abroad")

	wanTbl, ok := findTable(parsed.Tables, "wan")
	if !ok {
		t.Fatal("missing table ze_wan")
	}
	if len(wanTbl.Sets) != 4 {
		t.Fatalf("ze_wan sets len = %d, want 4 (shared per group and family)", len(wanTbl.Sets))
	}

	wanHomeV4, ok := findSet(wanTbl, homeV4)
	if !ok {
		t.Fatalf("ze_wan missing set %s", homeV4)
	}
	wanAbroadV4, ok := findSet(wanTbl, abroadV4)
	if !ok {
		t.Fatalf("ze_wan missing set %s", abroadV4)
	}
	if wanHomeV4.Name == wanAbroadV4.Name {
		t.Fatalf("source and destination set names collided on %s", wanHomeV4.Name)
	}
	if len(wanHomeV4.Elements) != 2 || wanHomeV4.Elements[0].Value != "198.51.100.0" {
		t.Fatalf("ze_wan %s elements = %+v, want 198.51.100.0/24 interval", homeV4, wanHomeV4.Elements)
	}
	if len(wanAbroadV4.Elements) != 2 || wanAbroadV4.Elements[0].Value != "203.0.113.0" {
		t.Fatalf("ze_wan %s elements = %+v, want 203.0.113.0/24 interval", abroadV4, wanAbroadV4.Elements)
	}
	if _, ok := findSet(wanTbl, homeV6); !ok {
		t.Fatalf("ze_wan missing set %s", homeV6)
	}
	if _, ok := findSet(wanTbl, abroadV6); !ok {
		t.Fatalf("ze_wan missing set %s", abroadV6)
	}

	// Verify term matches reference distinct per-side sets in both IPv4 and IPv6 twin.
	if len(wanTbl.Chains) != 1 || len(wanTbl.Chains[0].Terms) != 4 {
		t.Fatalf("ze_wan chains/terms = %d/%d, want 1/4", len(wanTbl.Chains), len(wanTbl.Chains[0].Terms))
	}
	termV4 := wanTbl.Chains[0].Terms[0]
	termV6 := wanTbl.Chains[0].Terms[1]
	assertTermSetMatches(t, termV4, homeV4, abroadV4)
	assertTermSetMatches(t, termV6, homeV6, abroadV6)

	// AC-1: a packet must satisfy BOTH source-address @home and destination-address @abroad.
	bothV4, opErr := EvaluatePacket(parsed.Tables, TraceQuery{
		Table: "wan", Chain: "forward", Protocol: "tcp",
		SourceIP: netip.MustParseAddr("198.51.100.10"), DestinationIP: netip.MustParseAddr("203.0.113.20"),
	})
	if opErr != nil {
		t.Fatalf("EvaluatePacket(bothV4): %v", opErr)
	}
	if bothV4.Verdict != "drop" {
		t.Errorf("bothV4 verdict = %q, want drop", bothV4.Verdict)
	}

	srcOnlyV4, opErr := EvaluatePacket(parsed.Tables, TraceQuery{
		Table: "wan", Chain: "forward", Protocol: "tcp",
		SourceIP: netip.MustParseAddr("198.51.100.10"), DestinationIP: netip.MustParseAddr("192.0.2.20"),
	})
	if opErr != nil {
		t.Fatalf("EvaluatePacket(srcOnlyV4): %v", opErr)
	}
	if srcOnlyV4.Verdict != "accept" {
		t.Errorf("srcOnlyV4 verdict = %q, want accept", srcOnlyV4.Verdict)
	}

	dstOnlyV4, opErr := EvaluatePacket(parsed.Tables, TraceQuery{
		Table: "wan", Chain: "forward", Protocol: "tcp",
		SourceIP: netip.MustParseAddr("192.0.2.10"), DestinationIP: netip.MustParseAddr("203.0.113.20"),
	})
	if opErr != nil {
		t.Fatalf("EvaluatePacket(dstOnlyV4): %v", opErr)
	}
	if dstOnlyV4.Verdict != "accept" {
		t.Errorf("dstOnlyV4 verdict = %q, want accept", dstOnlyV4.Verdict)
	}

	bothV6, opErr := EvaluatePacket(parsed.Tables, TraceQuery{
		Table: "wan", Chain: "forward", Protocol: "tcp",
		SourceIP: netip.MustParseAddr("2001:db8:1::10"), DestinationIP: netip.MustParseAddr("2001:db8:2::20"),
	})
	if opErr != nil {
		t.Fatalf("EvaluatePacket(bothV6): %v", opErr)
	}
	if bothV6.Verdict != "drop" {
		t.Errorf("bothV6 verdict = %q, want drop", bothV6.Verdict)
	}

	// AC-2: separate table ze_dmz gets its own per-family sets for @home.
	dmzTbl, ok := findTable(parsed.Tables, "dmz")
	if !ok {
		t.Fatal("missing table ze_dmz")
	}
	if len(dmzTbl.Sets) != 2 {
		t.Fatalf("ze_dmz sets len = %d, want 2", len(dmzTbl.Sets))
	}
	if _, ok := findSet(dmzTbl, homeV4); !ok {
		t.Fatalf("ze_dmz missing its own %s set", homeV4)
	}
	if _, ok := findSet(dmzTbl, homeV6); !ok {
		t.Fatalf("ze_dmz missing its own %s set", homeV6)
	}
}

func assertTermSetMatches(t *testing.T, term Term, wantSrcSet, wantDstSet string) {
	t.Helper()
	var gotSrc, gotDst string
	for _, m := range term.Matches {
		inSet, ok := m.(MatchInSet)
		if !ok {
			continue
		}
		switch inSet.MatchField {
		case SetFieldSourceAddr:
			gotSrc = inSet.SetName
		case SetFieldDestAddr:
			gotDst = inSet.SetName
		case SetFieldSourcePort, SetFieldDestPort, SetFieldInputIface, SetFieldOutputIface:
		}
	}
	if gotSrc != wantSrcSet {
		t.Errorf("term %s source set = %q, want %q", term.Name, gotSrc, wantSrcSet)
	}
	if gotDst != wantDstSet {
		t.Errorf("term %s destination set = %q, want %q", term.Name, gotDst, wantDstSet)
	}
}

// VALIDATES: AC-1, AC-2 -- parseWhenBlock and ParseFirewallConfig parse when { fib { ... } }
// into MatchFIBType for single and multi-type lists, both lookup sides, and
// invert true/false, while refusing missing mandatory fields, unknown fields,
// and unknown lookup or route-type values.
// PREVENTS: fib config containers silently dropping invert or accepting
// malformed lookup/type values.
func TestParseFIBMatch(t *testing.T) {
	t.Run("valid single and multi-type fib blocks", func(t *testing.T) {
		cfg := `{"firewall":{"table":{"intercept":{"family":"inet","chain":{"prerouting":{` +
			`"type":"filter","hook":"prerouting","priority":"-150","policy":"accept",` +
			`"term":{` +
			`"t1":{"when":{"fib":{"lookup":"destination-address","type":"local"}},"then":{"accept":""}},` +
			`"t2":{"when":{"fib":{"lookup":"source-address","type":["local","unicast"],"invert":"true"}},"then":{"drop":""}},` +
			`"t3":{"when":{"fib":{"lookup":"source-address","type":["blackhole","unreachable","prohibit"],"invert":"false"}},"then":{"drop":""}}` +
			`},` +
			`"` + configorder.OrderKey("term") + `":["t1","t2","t3"]}}}}}}`
		tables, err := ParseFirewallConfig(cfg, emptyPolicyGroups())
		if err != nil {
			t.Fatalf("ParseFirewallConfig: %v", err)
		}
		terms := tables[0].Chains[0].Terms
		if len(terms) != 3 {
			t.Fatalf("terms len = %d, want 3", len(terms))
		}
		want := []MatchFIBType{
			{Side: FIBSideDst, Types: FIBTypeLocal, Invert: false},
			{Side: FIBSideSrc, Types: FIBTypeLocal | FIBTypeUnicast, Invert: true},
			{Side: FIBSideSrc, Types: FIBTypeBlackhole | FIBTypeUnreachable | FIBTypeProhibit, Invert: false},
		}
		for i, w := range want {
			got, ok := terms[i].Matches[0].(MatchFIBType)
			if !ok {
				t.Fatalf("term[%d] match type = %T, want MatchFIBType", i, terms[i].Matches[0])
			}
			if got != w {
				t.Errorf("term[%d] = %+v, want %+v", i, got, w)
			}
		}
	})

	invalidCases := []struct {
		name string
		raw  any
		want string
	}{
		{"not an object", "local", "expected object"},
		{"unknown field", map[string]any{"lookup": "source-address", "type": "local", "extra": "1"}, "unknown field"},
		{"missing lookup", map[string]any{"type": "local"}, "missing mandatory lookup"},
		{"non-string lookup", map[string]any{"lookup": 42, "type": "local"}, "expected string"},
		{"invalid lookup", map[string]any{"lookup": "gateway", "type": "local"}, "invalid lookup"},
		{"missing type", map[string]any{"lookup": "source-address"}, "missing mandatory type"},
		{"empty type list", map[string]any{"lookup": "source-address", "type": []any{}}, "must not be empty"},
		{"unknown route type", map[string]any{"lookup": "source-address", "type": []any{"local", "bogus"}}, "unknown route type"},
		{"invalid invert bool", map[string]any{"lookup": "source-address", "type": "local", "invert": "maybe"}, "expected boolean"},
	}
	for _, tc := range invalidCases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := parseWhenBlock(map[string]any{"fib": tc.raw})
			if err == nil {
				t.Fatal("expected error, got nil")
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Errorf("error %q missing %q", err.Error(), tc.want)
			}
		})
	}
}

// VALIDATES: AC-4 -- ParseTCPFlags parses <flags>, <flags>/<mask>, and
// none/<mask> accurately and refuses invalid spellings or bits outside mask.
// PREVENTS: masked or negated TCP flag specs failing to parse or silently
// accepting invalid mask/flag combinations.
func TestParseTCPFlagsMaskAndNone(t *testing.T) {
	valid := []struct {
		input     string
		wantFlags TCPFlags
		wantMask  TCPFlags
	}{
		{"syn", TCPFlagSYN, TCPFlagSYN},
		{"syn,ack", TCPFlagSYN | TCPFlagACK, TCPFlagSYN | TCPFlagACK},
		{"syn/syn,rst", TCPFlagSYN, TCPFlagSYN | TCPFlagRST},
		{"syn,ack/syn,ack,rst", TCPFlagSYN | TCPFlagACK, TCPFlagSYN | TCPFlagACK | TCPFlagRST},
		{"none/syn", 0, TCPFlagSYN},
		{"none/syn,rst", 0, TCPFlagSYN | TCPFlagRST},
		{"NONE/SYN,RST", 0, TCPFlagSYN | TCPFlagRST},
	}
	for _, tc := range valid {
		t.Run("valid_"+tc.input, func(t *testing.T) {
			flags, mask, err := ParseTCPFlags(tc.input)
			if err != nil {
				t.Fatalf("ParseTCPFlags(%q): %v", tc.input, err)
			}
			if flags != tc.wantFlags || mask != tc.wantMask {
				t.Errorf("ParseTCPFlags(%q) = (0x%x, 0x%x), want (0x%x, 0x%x)",
					tc.input, flags, mask, tc.wantFlags, tc.wantMask)
			}
		})
	}

	invalid := []string{
		"",
		"none",
		"none/",
		"/syn",
		"syn/",
		"syn/none",
		"none/none",
		"syn/ack",
		"syn,ack/syn",
		"syn/foo",
		"foo/syn",
		"syn/syn/rst",
	}
	for _, input := range invalid {
		t.Run("invalid_"+input, func(t *testing.T) {
			if _, _, err := ParseTCPFlags(input); err == nil {
				t.Errorf("ParseTCPFlags(%q) succeeded, want error", input)
			}
		})
	}
}
