// Design: docs/architecture/core-design.md -- a consumer and an import rule belong to a routing table

package redistribute

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// redTable is the routing table of a named network instance in these tests.
const redTable uint32 = 1001

// TestRedistributionConsumerPerTable registers two consumers of one protocol, one
// in the main table and one in the table of an instance, in each order, then
// replaces the second.
//
// VALIDATES: AC-21 -- each consumer is found in its own table, the observer gets
// the table of each registration, and a replacement in one table leaves the
// consumer of the other alone.
// PREVENTS: the second consumer refused as a conflict, or installed over the
// first, so that one of the two tables loses its destination.
//
// MUTATION: leave Table out of the key in ReregisterConsumer, and it is red.
func TestRedistributionConsumerPerTable(t *testing.T) {
	for name, order := range map[string][]uint32{
		"main table first": {mainTable, redTable},
		"instance first":   {redTable, mainTable},
	} {
		t.Run(name, func(t *testing.T) {
			ResetConsumersForTest()
			t.Cleanup(ResetConsumersForTest)
			var seen []ConsumerKey
			SetConsumerObserver(func(table uint32, name string) {
				seen = append(seen, ConsumerKey{Table: table, Name: name})
			})
			registered := map[uint32]*stubConsumer{}
			for _, table := range order {
				registered[table] = &stubConsumer{name: "bgp"}
				require.NoError(t, RegisterConsumer(table, registered[table]))
			}
			require.Equal(t, []ConsumerKey{{Table: order[0], Name: "bgp"}, {Table: order[1], Name: "bgp"}}, seen)
			assert.Equal(t, []ConsumerKey{{Table: mainTable, Name: "bgp"}, {Table: redTable, Name: "bgp"}}, ConsumerKeys())
			for table, want := range registered {
				got, ok := LookupConsumer(table, "bgp")
				require.True(t, ok)
				assert.Same(t, want, got, "table %d", table)
			}
			require.ErrorIs(t, RegisterConsumer(redTable, &stubConsumer{name: "bgp"}), ErrConsumerConflict)

			successor := &stubConsumer{name: "bgp"}
			require.True(t, ReregisterConsumer(redTable, successor))
			got, _ := LookupConsumer(redTable, "bgp")
			assert.Same(t, successor, got)
			got, _ = LookupConsumer(mainTable, "bgp")
			assert.Same(t, registered[mainTable], got, "the consumer of the main table is not replaced")
			_, ok := LookupConsumer(redTable+1, "bgp")
			assert.False(t, ok, "a table with no consumer has none")
		})
	}
}

// TestConsumerWithoutTableIsRefused registers a consumer in table 0.
//
// VALIDATES: table 0 names no table, so both registrations refuse it.
// PREVENTS: a consumer that no route can reach, because a route with table 0 is
// dropped.
//
// MUTATION: remove the test of key.Table in RegisterConsumer or in
// ReregisterConsumer, and it is red.
func TestConsumerWithoutTableIsRefused(t *testing.T) {
	ResetConsumersForTest()
	t.Cleanup(ResetConsumersForTest)
	require.ErrorIs(t, RegisterConsumer(0, &stubConsumer{name: "bgp"}), ErrConsumerNoTable)
	require.Panics(t, func() { ReregisterConsumer(0, &stubConsumer{name: "bgp"}) })
	assert.Empty(t, ConsumerKeys())
}

// TestRedistributionRulesPerTable asks a rule of an instance about the same route
// in the main table and in the table of the instance.
//
// VALIDATES: D-2 -- a rule accepts, imports and feeds a destination in its own
// table only, whether or not it names a destination, and a copy keeps its table.
// PREVENTS: a route of the main table entering an instance through the rule of
// that instance, and the reverse.
//
// MUTATION: remove the comparison of Table in ImportRule.covers, the one in
// Evaluator.HasDestination, or Table in Evaluator.Rules, and it is red.
func TestRedistributionRulesPerTable(t *testing.T) {
	for name, rule := range map[string]ImportRule{
		"with a destination": {Table: redTable, Source: "static", Destination: "bgp"},
		"no destination":     {Table: redTable, Source: "static"},
	} {
		t.Run(name, func(t *testing.T) {
			ev := NewEvaluator([]ImportRule{rule})
			for table, want := range map[uint32]bool{redTable: true, mainTable: false} {
				route := RedistRoute{Origin: "static", Source: "static", Table: table}
				assert.Equal(t, want, accepts(ev, route, "bgp"), "Accept in table %d", table)
				assert.Equal(t, want, ev.Imports(&route, "bgp"), "Imports in table %d", table)
				assert.Equal(t, want, ev.HasDestination(table, "bgp"), "HasDestination in table %d", table)
			}
			rules := ev.Rules()
			require.Len(t, rules, 1)
			assert.Equal(t, redTable, rules[0].Table)
		})
	}
}
