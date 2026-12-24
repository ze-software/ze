package dnsresolver

import (
	"encoding/json"
	"net/netip"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/config"
	serviceyang "github.com/ze-software/ze/internal/component/config/service/yang"
	configyang "github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/config/yang/coreyang"
	"github.com/ze-software/ze/internal/component/config/yang/model"
	policyyang "github.com/ze-software/ze/internal/component/policy/yang"
	"github.com/ze-software/ze/internal/core/network"
	"github.com/ze-software/ze/internal/plugins/dnsresolver/yang"
)

// parseResolverTree links the generated resolver augment with its service
// root and library imports.
func parseResolverTree(t *testing.T, text string) *config.Tree {
	t.Helper()
	linked, err := configyang.Link([]*model.Module{
		coreyang.ZeExtensions, coreyang.ZeTypes, serviceyang.ZeServiceConf, policyyang.ZePolicyConf, yang.ZeDNSResolverConf,
	})
	if err != nil {
		t.Fatalf("link resolver schema: %v", err)
	}
	tree, err := config.ParseTreeWithYANG(text, linked)
	if err != nil {
		t.Fatalf("parse tree: %v", err)
	}
	return tree
}

// parseDelivered runs text through the pipeline the daemon delivers a
// plugin's config with (File, Tree, Tree.ToPluginMap, JSON) and parses the
// result the way OnConfigure does.
func parseDelivered(t *testing.T, text string) (resolverConfig, error) {
	t.Helper()
	tree := parseResolverTree(t, text)
	data, err := json.Marshal(tree.ToPluginMap())
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	return parseConfig(string(data))
}

// VALIDATES: forward servers come out in the order the operator wrote them,
// which is the failover order, for both orders of the same two addresses.
// METHOD: parse two configs through the daemon's delivery pipeline, one
// writing 192.0.2.20 then 192.0.2.10 (against key order), one the reverse.
// PREVENTS: a parse that sorts by address, making the operator's primary
// upstream whichever address sorts first, with no message anywhere.
func TestParseForwardKeepsConfiguredOrder(t *testing.T) {
	for _, tc := range []struct {
		name  string
		first string
		then  string
	}{
		{"against key order", "192.0.2.20", "192.0.2.10"},
		{"in key order", "192.0.2.10", "192.0.2.20"},
	} {
		text := "service {\n dns-resolver {\n  forward {\n" +
			"   server " + tc.first + " {\n    port 5300\n    source-address auto\n   }\n" +
			"   server " + tc.then + " {\n    port 5301\n    source-address auto\n   }\n" +
			"  }\n }\n}\n"
		cfg, err := parseDelivered(t, text)
		if err != nil {
			t.Fatalf("%s: parse: %v", tc.name, err)
		}
		want := []upstream{
			{IP: netip.MustParseAddr(tc.first), Port: 5300, Source: network.SourceAddressAuto()},
			{IP: netip.MustParseAddr(tc.then), Port: 5301, Source: network.SourceAddressAuto()},
		}
		if len(cfg.Forward) != len(want) {
			t.Fatalf("%s: %d forward servers, want %d", tc.name, len(cfg.Forward), len(want))
		}
		for i := range want {
			if cfg.Forward[i] != want[i] {
				t.Errorf("%s: forward[%d] = %v, want %v", tc.name, i, cfg.Forward[i], want[i])
			}
		}
	}
}

// VALIDATES: a multi-entry forward list that arrives with no order is
// refused, naming the list, rather than read in an order nobody chose.
// METHOD: hand the parser a two-server list with no reserved order key, the
// shape Tree.ToMap (not ToPluginMap) would produce.
// PREVENTS: a lowering defect silently swapping primary and backup.
func TestParseForwardRefusesUnorderedList(t *testing.T) {
	data := `{"service":{"dns-resolver":{"forward":{"server":{"192.0.2.10":{},"192.0.2.20":{}}}}}}`
	_, err := parseConfig(data)
	if err == nil {
		t.Fatal("two forward servers with no order parsed, want a refusal")
	}
	if !strings.Contains(err.Error(), "forward") || !strings.Contains(err.Error(), "no order") {
		t.Errorf("refusal %q names neither the forward list nor the missing order", err)
	}
}

// VALIDATES: AC-3 for every spelling of a wildcard listener address,
// the IPv4-mapped any address included.
// METHOD: parse one listener entry per spelling and require the wildcard
// refusal; a loopback address in each family is accepted.
// PREVENTS: `ip ::ffff:0:0`, which Go binds as 0.0.0.0, slipping past a
// check that asks netip whether the mapped form is unspecified.
func TestParseListenerRefusesEveryWildcard(t *testing.T) {
	for _, ip := range []string{"0.0.0.0", "::", "::ffff:0:0", "::ffff:0.0.0.0"} {
		_, err := parseListener("lan", map[string]any{"ip": ip})
		if err == nil {
			t.Fatalf("listener ip %s accepted, want the wildcard refusal", ip)
		}
		if !strings.Contains(err.Error(), "wildcard") {
			t.Fatalf("listener ip %s: %v, want the wildcard refusal", ip, err)
		}
	}
	for _, ip := range []string{"127.0.0.1", "::1"} {
		if _, err := parseListener("lan", map[string]any{"ip": ip}); err != nil {
			t.Fatalf("listener ip %s: %v, want accepted", ip, err)
		}
	}
}

// TestParseConfigRefusals proves every plugin-side refusal of parseConfig
// names its fix. Method: a table of enabled configs in the delivered JSON
// shape, each one leaf away from the valid base, is parsed; each must fail
// with a message holding the words that name the problem and the fix. The
// base itself must parse, so a refusal that widens to every config is red.
// Covers AC-3 (every wildcard spelling), AC-4 (no allow-from), an empty
// forward list, a malformed allow-from, listener port 0 and nine servers.
func TestParseConfigRefusals(t *testing.T) {
	const listener = `"listener":{"lan":{"ip":"127.0.0.1","port":"53"}}`
	const allow = `"allow-from":["10.0.0.0/8"]`
	const forward = `"forward":{"server":[{"ip":"192.0.2.1"}]}`
	wrap := func(body string) string {
		return `{"service":{"dns-resolver":{"enabled":"true",` + body + `}}}`
	}
	if _, err := parseConfig(wrap(listener + "," + allow + "," + forward)); err != nil {
		t.Fatalf("valid base refused: %v", err)
	}
	nine := `"forward":{"server":[`
	for i := 1; i <= 9; i++ {
		if i > 1 {
			nine += ","
		}
		nine += `{"ip":"192.0.2.` + string(rune('0'+i)) + `"}`
	}
	nine += `]}`
	for _, tc := range []struct {
		name string
		body string
		want []string
	}{
		{"AC-3 wildcard v4", `"listener":{"lan":{"ip":"0.0.0.0"}},` + allow + "," + forward,
			[]string{`listener "lan"`, "wildcard", "WAN", "LAN or loopback"}},
		{"AC-3 wildcard v6", `"listener":{"lan":{"ip":"::"}},` + allow + "," + forward,
			[]string{`listener "lan"`, "wildcard", "LAN or loopback"}},
		{"AC-3 wildcard v4-mapped", `"listener":{"lan":{"ip":"::ffff:0:0"}},` + allow + "," + forward,
			[]string{`listener "lan"`, "wildcard", "LAN or loopback"}},
		{"AC-4 no allow-from", listener + "," + forward,
			[]string{"refuse every client", "allow-from <"}},
		// Under the built-in default (configured, then received) an empty
		// forward list waits for a learned server (AC-20,
		// TestForwardPassThroughDefault); a list naming no received source
		// has nowhere to resolve.
		{"empty forward list, configured only", listener + "," + allow + `,"forward":{"dns-source":{"source":["configured"]}}`,
			[]string{"nowhere to resolve", "forward server <"}},
		{"allow-from invalid member", listener + `,"allow-from":["10.0.0.999"],` + forward,
			[]string{`allow-from member "10.0.0.999"`, "not an IPv4 or IPv6 address or prefix", "delete service dns-resolver allow-from 10.0.0.999"}},
		{"listener port 0", `"listener":{"lan":{"ip":"127.0.0.1","port":"0"}},` + allow + "," + forward,
			[]string{`listener "lan"`, "port 0"}},
		{"nine forward servers", listener + "," + allow + "," + nine,
			[]string{"9 servers", "at most 8", "delete `forward server` entries"}},
	} {
		_, err := parseConfig(wrap(tc.body))
		if err == nil {
			t.Errorf("%s: accepted, want refused", tc.name)
			continue
		}
		for _, w := range tc.want {
			if !strings.Contains(err.Error(), w) {
				t.Errorf("%s: %q does not contain %q", tc.name, err, w)
			}
		}
	}
}
