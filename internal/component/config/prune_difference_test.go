// Overview: prune_difference.go -- SubtreeDifference, the code under test

package config

import (
	"slices"
	"testing"

	"github.com/ze-software/ze/internal/component/config/secret"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// differenceBox is a container that holds one child of each node kind.
func differenceBox() *ContainerNode {
	flag := Container(Field("value", Leaf(TypeString)))
	flag.Presence = true
	ranked := List(TypeString, Field("mtu", Leaf(TypeString)))
	ranked.UserOrdered = true
	session := List(TypeString,
		Field("peer", Leaf(TypeString)),
		Field("interface", Leaf(TypeString)),
		Field("mtu", Leaf(TypeString)))
	session.KeyName = "peer interface"
	return Container(
		Field("mtu", Leaf(TypeString)),
		Field("name", Leaf(TypeString)),
		Field("up", Leaf(TypeBool)),
		Field("pin", &LeafNode{Type: TypeString, Sensitive: true}),
		Field("words", &MultiLeafNode{Type: TypeString}),
		Field("tags", &BracketLeafListNode{Type: TypeString}),
		Field("array", &ValueOrArrayNode{Type: TypeString}),
		Field("flag", flag),
		Field("sub", Container(Field("value", Leaf(TypeString)))),
		Field("plain", List(TypeString, Field("mtu", Leaf(TypeString)), Field("name", Leaf(TypeString)))),
		Field("ranked", ranked),
		Field("session", session),
		Field("action", Flex()),
		Field("route", InlineList(TypeString, Field("next-hop", Leaf(TypeString)))),
		Field("free", Freeform()),
	)
}

// differenceLines writes each record as `kind path [previous] [value] {member}`.
func differenceLines(changes []PendingChange) []string {
	var lines []string
	for i := range changes {
		change := &changes[i]
		var b textbuf.Buffer
		b.Str(string(change.Kind)).Byte(' ').Str(change.Path)
		b.Str(" [").Str(change.Previous).Str("] [").Str(change.Value).Byte(']')
		if change.Member != "" {
			b.Str(" {").Str(change.Member).Byte('}')
		}
		lines = append(lines, b.String())
	}
	return lines
}

func differencePaths(reordered []EditTokens) []string {
	var paths []string
	for _, path := range reordered {
		paths = append(paths, path.String())
	}
	return paths
}

// checkDifferenceEmptyWhenEqual holds SubtreeDifference to the comparison it
// stands on, in both directions.
func checkDifferenceEmptyWhenEqual(t *testing.T, tree, baseline *Tree, node Node) {
	t.Helper()
	for _, pair := range [][2]*Tree{{tree, baseline}, {baseline, tree}} {
		changes, reordered := SubtreeDifference(pair[0], pair[1], node, EditTokens{"box"})
		empty := len(changes)+len(reordered) == 0
		if equal := SubtreesEqual(pair[0], pair[1], node); empty != equal {
			t.Errorf("SubtreesEqual is %t, but the difference is %q, reordered %q",
				equal, differenceLines(changes), differencePaths(reordered))
		}
	}
}

// TestSubtreeDifference compares two texts of one container and checks every
// record and every reported order.
//
// VALIDATES: the difference is empty exactly when SubtreesEqual is true, and an
// added, a removed and a changed setting are each listed with old and new value,
// for each node kind, inactive marks and a node that only one side has.
// PREVENTS: a refused commit that names no change, or that leaves one out.
func TestSubtreeDifference(t *testing.T) {
	box := differenceBox()
	schema := NewSchema()
	schema.Define("box", box)

	for _, tc := range []struct {
		name          string
		before, after string
		want          []string
		wantReordered []string
	}{
		{name: "equal", before: "box { mtu 1400; tags [ a b ]; plain x { mtu 1; } }", after: "box { mtu 1400; tags [ a b ]; plain x { mtu 1; } }"},
		{name: "absent on both sides"},
		{name: "changed leaf", before: "box { mtu 1400; }", after: "box { mtu 1500; }", want: []string{"set box mtu [1400] [1500]"}},
		{name: "added leaf", before: "box { mtu 1400; }", after: "box { mtu 1400; name x; }", want: []string{"set box name [] [x]"}},
		{name: "removed leaf", before: "box { mtu 1400; name x; }", after: "box { mtu 1400; }", want: []string{"delete box name [x] []"}},
		{name: "changed boolean", before: "box { up enable; }", after: "box { up disable; }", want: []string{"set box up [enable] [disable]"}},
		{name: "changed words", before: "box { words a b; }", after: "box { words a c; }", want: []string{"set box words [a b] [a c]"}},

		{name: "added node", after: "box { mtu 1400; }", want: []string{"set box mtu [] [1400]"}},
		{name: "removed node", before: "box { mtu 1400; }", want: []string{"delete box mtu [1400] []"}},
		{name: "added empty node", after: "box { }", want: []string{"set box [] []"}},
		{name: "removed empty node", before: "box { }", want: []string{"delete box [] []"}},
		{name: "removed container", before: "box { mtu 1; sub { value v; } }", after: "box { mtu 1; }", want: []string{"delete box sub value [v] []"}},
		{name: "changed container", before: "box { sub { value v; } }", after: "box { sub { value w; } }", want: []string{"set box sub value [v] [w]"}},
		{name: "added presence", before: "box { mtu 1; }", after: "box { mtu 1; flag { value v; } }", want: []string{"set box flag [] []", "set box flag value [] [v]"}},
		{name: "emptied presence", before: "box { flag { value v; } }", after: "box { flag { } }", want: []string{"delete box flag value [v] []"}},

		{
			name: "entries added, removed and changed", before: "box { plain a { mtu 1; } plain b { mtu 2; } }",
			after: "box { plain b { mtu 3; } plain c { mtu 4; name x; } }",
			want: []string{
				"delete box plain a [] []", "delete box plain a mtu [1] []",
				"set box plain b mtu [2] [3]",
				"set box plain c [] []", "set box plain c mtu [] [4]", "set box plain c name [] [x]",
			},
		},
		{name: "plain list order", before: "box { plain a { mtu 1; } plain b { mtu 2; } }", after: "box { plain b { mtu 2; } plain a { mtu 1; } }"},
		{
			name: "ordered list order", before: "box { ranked a { mtu 1; } ranked b { mtu 2; } }",
			after: "box { ranked b { mtu 2; } ranked a { mtu 1; } }", wantReordered: []string{"box ranked"},
		},
		{
			name: "ordered list order beside a changed entry", before: "box { ranked a { mtu 1; } ranked b { mtu 2; } }",
			after: "box { ranked b { mtu 3; } ranked a { mtu 1; } }", want: []string{"set box ranked b mtu [2] [3]"}, wantReordered: []string{"box ranked"},
		},
		{
			name: "ordered list entry inserted", before: "box { ranked a { mtu 1; } }", after: "box { ranked b { mtu 2; } ranked a { mtu 1; } }",
			want: []string{"set box ranked b [] []", "set box ranked b mtu [] [2]"},
		},
		{
			name: "several key leaves", before: "box { mtu 1; }", after: "box { mtu 1; session p { interface eth0; mtu 2; } }",
			want: []string{"set box session p interface eth0 [] []", "set box session p interface eth0 mtu [] [2]"},
		},
		{name: "inline list entry", before: "box { route r next-hop a; }", after: "box { route r next-hop b; }", want: []string{"set box route r next-hop [a] [b]"}},

		{
			name: "bracket members", before: "box { tags [ a b ]; }", after: "box { tags [ b c ]; }",
			want: []string{"delete box tags [a] [] {a}", "set box tags [] [c] {c}"},
		},
		{name: "bracket member order", before: "box { tags [ a b ]; }", after: "box { tags [ b a ]; }", wantReordered: []string{"box tags"}},
		{
			name: "array members", before: "box { array [ a b ]; }", after: "box { array [ b c ]; }",
			want: []string{"delete box array [a] [] {a}", "set box array [] [c] {c}"},
		},
		{name: "array member order", before: "box { array [ a b ]; }", after: "box { array [ b a ]; }", wantReordered: []string{"box array"}},
		{name: "removed leaf-list", before: "box { mtu 1; tags [ a ]; }", after: "box { mtu 1; }", want: []string{"delete box tags [a] [] {a}"}},

		{name: "deactivated leaf", before: "box { mtu 1; }", after: "box { inactive: mtu 1; }", want: []string{"deactivate box mtu [] []"}},
		{name: "activated leaf", before: "box { inactive: mtu 1; }", after: "box { mtu 1; }", want: []string{"activate box mtu [] []"}},
		{name: "removed inactive leaf", before: "box { name x; inactive: mtu 1; }", after: "box { name x; }", want: []string{"delete box mtu [1] []"}},
		{name: "deactivated member", before: "box { tags [ a b ]; }", after: "box { tags [ a b ]; inactive: tags b; }", want: []string{"deactivate box tags [] [] {b}"}},
		{name: "removed inactive member", before: "box { tags [ a b ]; inactive: tags b; }", after: "box { tags [ a ]; }", want: []string{"delete box tags [b] [] {b}"}},
		{name: "deactivated node", before: "box { mtu 1; }", after: "inactive: box { mtu 1; }", want: []string{"deactivate box [] []"}},
		{name: "deactivated container", before: "box { sub { value v; } }", after: "box { inactive: sub { value v; } }", want: []string{"deactivate box sub [] []"}},
		{name: "deactivated entry", before: "box { plain a { mtu 1; } }", after: "box { inactive: plain a { mtu 1; } }", want: []string{"deactivate box plain a [] []"}},
		{
			name: "added inactive entry", before: "box { mtu 1; }", after: "box { mtu 1; inactive: plain a { mtu 2; } }",
			want: []string{"set box plain a [] []", "deactivate box plain a [] []", "set box plain a mtu [] [2]"},
		},

		{name: "flex value", before: "box { action one; }", after: "box { action two; }", want: []string{"set box action [one] [two]"}},
		{
			name: "freeform lines", before: "box { free { x; } }", after: "box { free { y; } }",
			want: []string{"set box free y [] [true]", "delete box free x [true] []"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before := parseTree(t, schema, tc.before).GetContainer("box")
			after := parseTree(t, schema, tc.after).GetContainer("box")
			changes, reordered := SubtreeDifference(after, before, box, EditTokens{"box"})
			if got := differenceLines(changes); !slices.Equal(got, tc.want) {
				t.Errorf("changes\n got %q\nwant %q", got, tc.want)
			}
			if got := differencePaths(reordered); !slices.Equal(got, tc.wantReordered) {
				t.Errorf("reordered\n got %q\nwant %q", got, tc.wantReordered)
			}
			checkDifferenceEmptyWhenEqual(t, after, before, box)
		})
	}

	t.Run("one entry", func(t *testing.T) {
		before := parseTree(t, schema, "box { plain a { mtu 1; } session p { interface eth0; mtu 1; } }").GetContainer("box")
		after := parseTree(t, schema, "box { plain a { mtu 2; } }").GetContainer("box")
		plain, session := box.Get("plain"), box.Get("session")
		old, changed := before.GetList("plain")["a"], after.GetList("plain")["a"]
		path := EditTokens{"box", "plain", "a"}
		for _, tc := range []struct {
			name           string
			tree, baseline *Tree
			node           Node
			path           EditTokens
			want           []string
		}{
			{"unchanged", old, old.Clone(), plain, path, nil},
			{"changed", changed, old, plain, path, []string{"set box plain a mtu [1] [2]"}},
			{"removed", nil, old, plain, path, []string{"delete box plain a [] []", "delete box plain a mtu [1] []"}},
			{"added", changed, nil, plain, path, []string{"set box plain a [] []", "set box plain a mtu [] [2]"}},
			{
				"removed with several key leaves", nil, before.GetList("session")["p interface eth0"], session,
				EditTokens{"box", "session", "p", "interface", "eth0"},
				[]string{"delete box session p interface eth0 [] []", "delete box session p interface eth0 mtu [1] []"},
			},
		} {
			changes, reordered := SubtreeDifference(tc.tree, tc.baseline, tc.node, tc.path)
			if got := differenceLines(changes); !slices.Equal(got, tc.want) {
				t.Errorf("%s: changes\n got %q\nwant %q", tc.name, got, tc.want)
			}
			if len(reordered) != 0 {
				t.Errorf("%s: reordered %q, want none", tc.name, differencePaths(reordered))
			}
			checkDifferenceEmptyWhenEqual(t, tc.tree, tc.baseline, tc.node)
		}
	})

	t.Run("whole list", func(t *testing.T) {
		before := parseTree(t, schema, "box { mtu 1; plain a { mtu 1; } }").GetContainer("box")
		after := parseTree(t, schema, "box { mtu 2; plain b { mtu 1; } }").GetContainer("box")
		changes, reordered := SubtreeDifference(after.ListSubtree("plain"), before.ListSubtree("plain"), box, EditTokens{"box"})
		want := []string{
			"delete box plain a [] []", "delete box plain a mtu [1] []",
			"set box plain b [] []", "set box plain b mtu [] [1]",
		}
		if got := differenceLines(changes); !slices.Equal(got, want) {
			t.Errorf("changes\n got %q\nwant %q", got, want)
		}
		if len(reordered) != 0 {
			t.Errorf("reordered %q, want none", differencePaths(reordered))
		}
	})

	t.Run("present empty leaf-list", func(t *testing.T) {
		before, after := NewTree(), NewTree()
		after.KeepEmptyList("tags")
		changes, _ := SubtreeDifference(after, before, box, EditTokens{"box"})
		if got, want := differenceLines(changes), []string{"set box tags [] [[ ]]"}; !slices.Equal(got, want) {
			t.Errorf("changes %q, want %q", got, want)
		}
		checkDifferenceEmptyWhenEqual(t, after, before, box)
	})

	t.Run("state no record can hold", func(t *testing.T) {
		before, after := NewTree(), NewTree()
		after.inactiveMembers = map[string]map[string]bool{"tags": {"gone": true}}
		changes, _ := SubtreeDifference(after, before, box, EditTokens{"box"})
		if got, want := differenceLines(changes), []string{"set box tags [] []"}; !slices.Equal(got, want) {
			t.Errorf("changes %q, want %q", got, want)
		}
		checkDifferenceEmptyWhenEqual(t, after, before, box)
	})

	t.Run("name the schema does not list", func(t *testing.T) {
		before, after := NewTree(), NewTree()
		before.Set("stray", "old")
		before.Set("left", "x")
		after.Set("stray", "new")
		changes, _ := SubtreeDifference(after, before, box, EditTokens{"box"})
		want := []string{"set box stray [old] [new]", "delete box left [x] []"}
		if got := differenceLines(changes); !slices.Equal(got, want) {
			t.Errorf("changes %q, want %q", got, want)
		}
		checkDifferenceEmptyWhenEqual(t, after, before, box)
	})
}

// TestSubtreeDifferenceSecret compares a secret stored in two spellings.
//
// VALIDATES: two encodings of one secret are no difference, and another secret
// is one.
// PREVENTS: a commit refused over a secret nobody changed, because its encoded
// form is drawn anew each time it is written.
func TestSubtreeDifferenceSecret(t *testing.T) {
	box := differenceBox()
	schema := NewSchema()
	schema.Define("box", box)
	encode := func(plain string) string {
		encoded, err := secret.Encode(plain)
		if err != nil {
			t.Fatal(err)
		}
		return encoded
	}
	parse := func(encoded string) *Tree {
		var b textbuf.Buffer
		b.Str("box { pin \"").Str(encoded).Str("\"; }")
		return parseTree(t, schema, b.String()).GetContainer("box")
	}

	first := encode("first-key")  // secret-scan: allow
	second := encode("first-key") // secret-scan: allow
	for second == first {
		second = encode("first-key") // secret-scan: allow
	}
	before, same := parse(first), parse(second)
	if changes, _ := SubtreeDifference(same, before, box, EditTokens{"box"}); len(changes) != 0 {
		t.Errorf("one secret in two spellings differs: %q", differenceLines(changes))
	}
	checkDifferenceEmptyWhenEqual(t, same, before, box)

	changes, _ := SubtreeDifference(parse(encode("other-key")), before, box, EditTokens{"box"}) // secret-scan: allow
	if got, want := differenceLines(changes), []string{"set box pin [first-key] [other-key]"}; !slices.Equal(got, want) {
		t.Errorf("changes %q, want %q", got, want)
	}
}
