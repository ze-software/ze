// Design: docs/architecture/policyroute/policy-routing.md -- Shared packet matches, clamps and routing table IDs.

package yang_test

import (
	"strconv"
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

// VALIDATES: the fixed MSS clamp has the same name and bounds in both kinds of rule.
// PREVENTS: the nested firewall grouping losing the modifier or allowing a zero MSS.
func TestTCPMSS(t *testing.T) {
	checkSetValues(t, []string{
		"set firewall table wan chain fwd term clamp then tcp-mss ",
		"set policy route wan rule clamp then tcp-mss ",
	}, []string{"1", "1400", "65535"}, []string{"0", "65536"})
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
