// Design: docs/architecture/firewall/backend-command-dispatch.md -- the text drawing of one firewall table

package firewallnft

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// VALIDATES: the text view of one firewall table names every term with its
// packet and byte counters, and every set element with the fields an enricher
// put beside it.
// PREVENTS: the generic text table's depth limit printing "2 entries" where an
// operator asked which term dropped how many packets.
func TestDrawRulesetTextNamesTermsAndElements(t *testing.T) {
	answer := json.RawMessage(`{
		"table": "container", "family": "ip",
		"chains": [
			{"name": "outbound-lan", "is-base": false, "hook": "", "policy": "accept", "terms": [
				{"name": "bridge", "packets": 3, "bytes": 180},
				{"name": "masquerade", "packets": 18446744073709551615, "bytes": 0}]},
			{"name": "empty", "is-base": true, "hook": "input", "policy": "drop", "terms": []}],
		"sets": [
			{"name": "pg4_noc", "type": "ipv4_addr", "elements": [
				{"value": "192.0.2.1", "source": "noc.example.com"}]}]}`)

	text, err := drawRulesetText(answer)
	require.NoError(t, err)
	assert.Equal(t, `table container family ip

chain outbound-lan  hook -  is-base false  policy accept
  bridge      bytes 180  packets 3
  masquerade  bytes 0  packets 18446744073709551615

chain empty  hook input  is-base true  policy drop
  no terms

set pg4_noc  type ipv4_addr
  192.0.2.1  source noc.example.com
`, text)
}

// VALIDATES: an answer the drawing cannot read is an error, which the operator
// reads as a pipe error.
// PREVENTS: an empty or partial ruleset shown as the whole one.
func TestDrawRulesetTextRefusesAnUnreadableAnswer(t *testing.T) {
	for name, answer := range map[string]string{
		"no table":           `{"family": "ip", "chains": [], "sets": []}`,
		"terms not a list":   `{"table": "t", "chains": [{"name": "c", "terms": "x"}]}`,
		"term not an object": `{"table": "t", "chains": [{"name": "c", "terms": ["x"]}]}`,
	} {
		t.Run(name, func(t *testing.T) {
			text, err := drawRulesetText(json.RawMessage(answer))
			require.Error(t, err)
			assert.Empty(t, text)
		})
	}
}
