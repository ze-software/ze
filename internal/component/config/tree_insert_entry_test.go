// Design: docs/architecture/config/yang-config-design.md -- list entry order
// Related: tree.go -- Tree.InsertListEntry

package config

import (
	"maps"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestTreeInsertListEntry moves entries of a list that holds a repeat, beside a
// second list with the same keys.
//
// VALIDATES: spec-config-list-entry-insert AC-1, AC-2 at the Tree: the entry
// lands directly before or after the reference, and every other entry keeps its
// relative order, its payload and its written key; AC-5: a refused move names
// what it refused and changes nothing.
// PREVENTS: a move that copies or drops an entry, that moves the repeat in
// place of the entry written first, or that reorders another list.
func TestTreeInsertListEntry(t *testing.T) {
	start := []string{"zulu", "alpha", "edge", "edge#1", "mike"}
	build := func(t *testing.T) (*Tree, map[string]*Tree) {
		t.Helper()
		tree := NewTree()
		for _, key := range []string{"zulu", "alpha", "edge", "edge", "mike"} {
			tree.AddListEntry("peer", key, NewTree())
			tree.AddListEntry("group", key, NewTree())
		}
		require.Equal(t, start, tree.listOrder["peer"], "the repeat is stored under a generated key")
		payloads := make(map[string]*Tree, len(start))
		maps.Copy(payloads, tree.GetList("peer"))
		return tree, payloads
	}

	cases := []struct {
		name               string
		key, position, ref string
		want               []string
		refusal            string
	}{
		{name: "before, to the front", key: "mike", position: InsertBefore, ref: "zulu", want: []string{"mike", "zulu", "alpha", "edge", "edge#1"}},
		{name: "after, to the end", key: "zulu", position: InsertAfter, ref: "mike", want: []string{"alpha", "edge", "edge#1", "mike", "zulu"}},
		{name: "after, in the middle", key: "mike", position: InsertAfter, ref: "alpha", want: []string{"zulu", "alpha", "mike", "edge", "edge#1"}},
		{name: "already there", key: "zulu", position: InsertBefore, ref: "alpha", want: start},
		{name: "the entry written first", key: "edge", position: InsertBefore, ref: "zulu", want: []string{"edge", "zulu", "alpha", "edge#1", "mike"}},
		{name: "the repeat", key: "edge#1", position: InsertBefore, ref: "zulu", want: []string{"edge#1", "zulu", "alpha", "edge", "mike"}},
		{name: "entry absent", key: "oscar", position: InsertBefore, ref: "zulu", refusal: "oscar not found in peer"},
		{name: "reference absent", key: "zulu", position: InsertBefore, ref: "oscar", refusal: "oscar not found in peer"},
		{name: "beside itself", key: "zulu", position: InsertBefore, ref: "zulu", refusal: "zulu cannot be placed beside itself in peer"},
		{name: "a leaf-list position", key: "zulu", position: InsertFirst, ref: "alpha", refusal: `invalid position "first"`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tree, payloads := build(t)
			err := tree.InsertListEntry("peer", tc.key, tc.position, tc.ref)
			want := tc.want
			if tc.refusal == "" {
				require.NoError(t, err)
			} else {
				require.ErrorContains(t, err, tc.refusal)
				want = start
			}
			assert.Equal(t, want, tree.listOrder["peer"])
			assert.Equal(t, start, tree.listOrder["group"], "the other list keeps its order")
			assert.Len(t, tree.GetList("peer"), len(start))
			for key, entry := range payloads {
				assert.Same(t, entry, tree.GetList("peer")[key], "payload of %s", key)
			}
			assert.Equal(t, "edge", tree.ListEntryKey("peer", "edge#1"), "the repeat keeps its written key")
		})
	}

	tree, _ := build(t)
	require.ErrorContains(t, tree.InsertListEntry("policy", "zulu", InsertBefore, "alpha"), "list policy not found")
}
