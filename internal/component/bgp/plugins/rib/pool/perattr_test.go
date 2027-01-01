package pool

import (
	"reflect"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/attrtable"
)

// mustIntern stores a value in a table. The caller MUST give the reference back.
func mustIntern[K any](t *testing.T, table *attrtable.Values[K], data []byte) attrtable.ValueRef[K] {
	t.Helper()
	ref, err := table.Store(data)
	require.NoError(t, err)
	return ref
}

// testedTable is one table of this package, with what the tests below ask of it.
type testedTable struct {
	name  string
	table attrtable.Table
	ref   reflect.Type // the type of a reference to one of its values
	// held stores a value, reads it back, and gives it back.
	held func(t *testing.T)
}

func testTable[K any](name string, table *attrtable.Values[K]) testedTable {
	return testedTable{name: name, table: table, ref: reflect.TypeFor[attrtable.ValueRef[K]](), held: func(t *testing.T) {
		t.Helper()
		ref := mustIntern(t, table, []byte{0x00})
		got, err := table.Value(ref)
		require.NoError(t, err)
		assert.Equal(t, []byte{0x00}, got)
		require.NoError(t, table.Release(ref))
	}}
}

// testedTables lists the tables of this package. The package storage makes the
// other two, and keeps ORIGIN, LOCAL_PREF, MED, ORIGINATOR_ID and
// ATOMIC_AGGREGATE as numbers.
func testedTables() []testedTable {
	return []testedTable{
		testTable("next-hop", NextHop),
		testTable("communities", Communities),
		testTable("large-communities", LargeCommunities),
		testTable("ext-communities", ExtCommunities),
		testTable("cluster-list", ClusterList),
		testTable("aggregator", Aggregator),
		testTable("other-attrs", OtherAttrs),
		testTable("labels", Labels),
		testTable("rib-out", RibOut),
	}
}

// TestPerAttributePools_Existence verifies per-attribute tables are defined.
//
// VALIDATES: Each table exists under the name operators read, and stores values.
// PREVENTS: Missing table definitions causing nil pointer panics.
func TestPerAttributePools_Existence(t *testing.T) {
	for _, tt := range testedTables() {
		t.Run(tt.name, func(t *testing.T) {
			require.NotNil(t, tt.table, "table %s should not be nil", tt.name)
			assert.Equal(t, tt.name, tt.table.Name())
			tt.held(t)
		})
	}
}

// TestPerAttributePools_UniqueIndices verifies all tables have types and names of their own.
//
// VALIDATES: No two tables share the type of their references.
// PREVENTS: The compiler accepting a reference of one table in another one.
func TestPerAttributePools_UniqueIndices(t *testing.T) {
	refs := make(map[reflect.Type]string)
	names := make(map[string]bool)
	for _, tt := range testedTables() {
		if existing, ok := refs[tt.ref]; ok {
			t.Errorf("table %s has the same type of reference as table %s", tt.name, existing)
		}
		refs[tt.ref] = tt.name
		if names[tt.table.Name()] {
			t.Errorf("two tables have the name %s", tt.table.Name())
		}
		names[tt.table.Name()] = true
	}
}

// TestPerAttributePools_InternAndGet verifies basic store and read operations.
//
// VALIDATES: Per-attribute tables correctly store and retrieve data.
// PREVENTS: Broken table initialization causing data loss.
func TestPerAttributePools_InternAndGet(t *testing.T) {
	testData := []byte{192, 0, 2, 1}

	ref := mustIntern(t, NextHop, testData)
	require.False(t, ref.IsNone(), "the reference should name a value")
	assert.Equal(t, "next-hop", NextHop.Name())

	got, err := NextHop.Value(ref)
	require.NoError(t, err)
	assert.Equal(t, testData, got)

	// Cleanup
	require.NoError(t, NextHop.Release(ref))
}

// TestPerAttributePools_Deduplication verifies deduplication within tables.
//
// VALIDATES: Identical data returns the same reference (deduplication works).
// PREVENTS: Memory waste from storing duplicates.
func TestPerAttributePools_Deduplication(t *testing.T) {
	testData := []byte{0xFD, 0xE8, 0x00, 0x64} // COMMUNITIES = 65000:100

	h1 := mustIntern(t, Communities, testData)
	h2 := mustIntern(t, Communities, testData)

	assert.Equal(t, h1, h2, "same data should return the same reference")

	// Cleanup - release both refs
	require.NoError(t, Communities.Release(h1))
	require.NoError(t, Communities.Release(h2))
}

// TestPerAttributePools_CrossPoolRejection verifies references are table-specific.
//
// VALIDATES: The compiler refuses a reference of table A in table B.
// PREVENTS: Data corruption from cross-table misuse.
func TestPerAttributePools_CrossPoolRejection(t *testing.T) {
	all := testedTables()
	for i, one := range all {
		for _, other := range all[i+1:] {
			assert.False(t, one.ref.AssignableTo(other.ref), "a reference to %s can be given to %s", one.name, other.name)
		}
	}
}
