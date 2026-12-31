// Design: docs/architecture/policyroute/policy-routing.md -- Shared packet matches, clamps and routing table IDs.

package yang_test

import (
	"strconv"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/core/iprule"
	_ "github.com/ze-software/ze/internal/plugins/policyroute/yang"
	_ "github.com/ze-software/ze/internal/plugins/routingtable/yang"
)

func ruleSchema(t *testing.T) *config.Schema {
	t.Helper()
	resolved, err := yang.DefaultLoader()
	if err != nil {
		t.Fatal(err)
	}
	schema, err := config.SchemaOf(resolved)
	if err != nil {
		t.Fatal(err)
	}
	return schema
}

func checkSetValues(t *testing.T, paths, accepted, refused []string) {
	t.Helper()
	schema := ruleSchema(t)
	for _, path := range paths {
		for _, value := range accepted {
			if _, err := config.NewSetParser(schema).Parse(path + value); err != nil {
				t.Errorf("%s%s: %v", path, value, err)
			}
		}
		for _, value := range refused {
			if _, err := config.NewSetParser(schema).Parse(path + value); err == nil {
				t.Errorf("accepted %s%s", path, value)
			}
		}
	}
}

// VALIDATES: both rule paths accept masked TCP flags and refuse malformed masks at parse time.
// PREVENTS: a policy route bypassing the firewall's flag grammar through a free string.
func TestTransportMatch(t *testing.T) {
	checkSetValues(t, []string{
		"set firewall table wan chain fwd term clamp when tcp-flags ",
		"set policy route wan rule clamp when tcp-flags ",
	}, []string{"syn", "syn/syn,rst", "none/syn,rst"}, []string{"syn/bogus", "none", "syn/"})
}

// VALIDATES: the schema takes for a next hop what the plugin takes: an IPv4
// address, and no IPv6 address, name or prefix.
// PREVENTS: an editor that accepts or suggests an IPv6 next hop the commit refuses.
// MUTATION: type the leaf zt:ip-address; the IPv6 address is accepted.
func TestNextHopTakesIPv4Only(t *testing.T) {
	checkSetValues(t, []string{"set policy route wan rule steer then next-hop "},
		[]string{"192.0.2.1"}, []string{"2001:db8::1", "gateway", "192.0.2.0/24"})
}

// VALIDATES: the fixed MSS clamp has the same name and bounds in both kinds of rule.
// PREVENTS: the nested firewall grouping losing the modifier or allowing a zero MSS.
func TestTCPMSS(t *testing.T) {
	checkSetValues(t, []string{
		"set firewall table wan chain fwd term clamp then tcp-mss ",
		"set policy route wan rule clamp then tcp-mss ",
	}, []string{"1", "1400", "65535"}, []string{"0", "65536"})
}

// VALIDATES: a policy route rule has no `order` leaf, in file form and in set form, and the
// refusal names the word.
// PREVENTS: an accepted number that decides nothing, because the rules run as they are written.
func TestRuleHasNoOrderLeaf(t *testing.T) {
	schema := ruleSchema(t)
	_, fileErr := config.NewParser(schema).Parse("policy { route wan { rule first { order 10; then { accept; } } } }")
	_, setErr := config.NewSetParser(schema).Parse("set policy route wan rule first order 10")
	for form, err := range map[string]error{"file": fileErr, "set": setErr} {
		if err == nil {
			t.Errorf("the %s form accepted order", form)
			continue
		}
		if !strings.Contains(err.Error(), "order") {
			t.Errorf("the %s form refused with %q, which does not name order", form, err)
		}
	}
	if _, err := config.NewParser(schema).Parse("policy { route wan { rule first { then { accept; } } } }"); err != nil {
		t.Errorf("the same rule with no order: %v", err)
	}
}

// VALIDATES: both table selectors exclude every range Ze allocates as well as the kernel tables.
// PREVENTS: either schema admitting a table that the plugin can overwrite.
func TestOperatorTableID(t *testing.T) {
	refused := []string{"0", "253", "254", "255", "4294967296"}
	for _, tables := range iprule.ZeTableRanges() {
		refused = append(refused,
			strconv.FormatUint(uint64(tables.First), 10),
			strconv.FormatUint(uint64(tables.Last), 10))
	}
	checkSetValues(t, []string{
		"set routing table wan id ",
		"set policy route wan rule steer then table ",
	}, []string{"1", "252", "256", "999", "4000", "4294967295"}, refused)
}
