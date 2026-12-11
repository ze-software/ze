// Detail: register.go -- the default selector and the typed `| limit peer` of show policy chain and show policy test

package policy

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	// The BGP value kinds the `| limit peer` key names.
	_ "github.com/ze-software/ze/internal/component/bgp/plugin"
	// The policy command model, which links the model argument source the
	// dispatcher reads the leaves and modifier groups of both commands from.
	_ "github.com/ze-software/ze/internal/component/bgp/plugins/cmd/policy/yang"
	"github.com/ze-software/ze/internal/component/command"
)

// policyTestUpdate is an UPDATE in the hex form show policy test takes. The
// dispatcher's judgment of the words reads no octet of it.
const policyTestUpdate = "0xFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFF001702000000"

// recordPolicyPaths records both commands as the dispatcher does when it
// registers them, so command.CanonicalLine knows them.
func recordPolicyPaths(t *testing.T) {
	t.Helper()
	require.NoError(t, command.RegisterCommandPath(cmdShowPolicyChain))
	require.NoError(t, command.RegisterCommandPath(cmdShowPolicyTest))
}

// TestPolicyTailIsJudgedByTheDispatcher proves the words typed after show
// policy chain and show policy test are judged from the declarations register.go
// makes and the model's leaves and modifier groups: a word of the documented
// grammar (the direction, and the filter, update, source-asn4 and route-kind
// groups with their values, `update hex <octets>` included) stays an argument,
// and only one word left after that grammar becomes `| limit peer` (AC-9,
// AC-10, AC-13).
//
// VALIDATES: the default peer selector of both commands, and that a modifier
// group's keyword and its value are claimed before the default selector runs.
// PREVENTS: the documented `show policy test import update <octets>` being
// refused as two leftover words, and `update hex <octets>` reading `hex` as
// update's value and the octets as a peer.
func TestPolicyTailIsJudgedByTheDispatcher(t *testing.T) {
	recordPolicyPaths(t)

	// The first unclaimed word is the direction leaf's: the dispatcher gives an
	// open positional leaf its word before the default selector runs, so the peer
	// is the word after the direction.
	t.Run("one word after the direction of show policy chain is the peer", func(t *testing.T) {
		for _, tc := range []struct{ line, canonical string }{
			{"show policy chain import edge1", "show policy chain import | limit peer edge1"},
			{"show policy chain import", "show policy chain import"},
		} {
			canonical, err := command.CanonicalLine(tc.line)
			require.NoError(t, err, "%q", tc.line)
			assert.Equal(t, tc.canonical, canonical, "%q", tc.line)
		}
	})

	t.Run("the documented show policy test grammar stays arguments", func(t *testing.T) {
		for _, line := range []string{
			"show policy test import update " + policyTestUpdate,
			"show policy test import update hex " + policyTestUpdate,
			"show policy test export filter f1 update " + policyTestUpdate + " route-kind local",
			"show policy test import update hex " + policyTestUpdate + " source-asn4 false",
		} {
			canonical, err := command.CanonicalLine(line)
			require.NoError(t, err, "%q", line)
			assert.Equal(t, line, canonical, "%q: no word of the grammar may become a peer", line)
		}
	})

	t.Run("one word after the show policy test grammar is the peer", func(t *testing.T) {
		for _, tc := range []struct{ line, canonical string }{
			{
				"show policy test import update " + policyTestUpdate + " edge1",
				"show policy test import update " + policyTestUpdate + " | limit peer edge1",
			},
			{
				"show policy test import update hex " + policyTestUpdate + " edge1",
				"show policy test import update hex " + policyTestUpdate + " | limit peer edge1",
			},
		} {
			canonical, err := command.CanonicalLine(tc.line)
			require.NoError(t, err, "%q", tc.line)
			assert.Equal(t, tc.canonical, canonical, "%q", tc.line)
		}
	})
}
