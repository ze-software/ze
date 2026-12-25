// Design: docs/architecture/config/yang-config-design.md -- Value refusals
// Related: parser_list.go -- positionalLeaf, refuseInlineSlot
// Related: leaf_value.go -- typeRefusal

package config

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// misplacedSecret has the 32 characters a hub secret needs at least.
const misplacedSecret = "Zq7vKp2mXw9rTb4nHs6yLd3gFc8jRe5u" // secret-scan: allow

// secretPartLen is the length of the shortest part of a secret the tests look
// for in a refusal. A shorter part can be in a word of the message by chance.
const secretPartLen = 4

// requireNoPartOf fails when text holds secretPartLen characters of secret in a
// row.
func requireNoPartOf(t *testing.T, text, secret string) {
	t.Helper()
	for i := range len(secret) - secretPartLen + 1 {
		require.NotContains(t, text, secret[i:i+secretPartLen])
	}
}

// hubServerFile is a file with one hub listener, line written inside its list.
func hubServerFile(line string) string {
	return "bus { hub { server " + line + " } }"
}

// TestPositionalSecretIsNeverQuoted writes the secret of `bus hub server` on one
// line, at a place that belongs to another leaf, over the shipped schema.
//
// VALIDATES: the refusal names the entry, the leaf the value landed on and the
// fix, and masks the value.
// PREVENTS: a secret one place too early printed by the parser, in a terminal,
// a log or an API answer, because the leaf it landed on holds no secret.
//
// MUTATION: with positionalLeaf answering leaf for every list, each case but the
// last prints the secret. With typeRefusal answering err for a secret, the ip and
// port cases print it. With refuseInlineSlot printing tok.value, the last case
// prints it.
func TestPositionalSecretIsNeverQuoted(t *testing.T) {
	schema, err := YANGSchema()
	require.NoError(t, err)
	const masked = SecretDataPlaceholder
	for _, tc := range []struct {
		name, line, problem, fix string
	}{
		{
			"at the place of network-instance", "main 10.0.0.1 1790 " + misplacedSecret + ";",
			"bus hub server main network-instance: " + masked + " is outside the accepted length\n" +
				"network-instance accepts 1..15 characters\n",
			"fix: network-instance <1..15 characters>;",
		},
		{
			"a long one", "main 10.0.0.1 1790 " + strings.Repeat(misplacedSecret, 200) + ";",
			"bus hub server main network-instance: " + masked + " is outside the accepted length\n",
			"fix: network-instance <1..15 characters>;",
		},
		{
			"at the place of ip", "main " + misplacedSecret + ";",
			"bus hub server main ip: " + masked + " is not ", "fix: ip <",
		},
		{
			"at the place of port", "main 10.0.0.1 " + misplacedSecret + ";",
			"bus hub server main port: " + masked + " is outside the accepted range\n" +
				"port accepts a value in 0..65535\n",
			"fix: port <0..65535>;",
		},
		{
			"after the last leaf", "main 10.0.0.1 1790 default first-secret cert " + misplacedSecret + ";",
			`server main: the one-line entry gives "` + masked + `" to client`,
			"write the entry as a block: server main { client { ... } }",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := NewParser(schema).Parse(hubServerFile(tc.line))
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.problem)
			assert.Contains(t, err.Error(), tc.fix)
			requireNoPartOf(t, err.Error(), misplacedSecret)
		})
	}
}

// TestPositionalSecretMaskedOnEveryLeafKind gives a value its leaf refuses, by
// position, in a list whose other leaf is a secret: once before the secret and
// once as the last value of the line, which the parser stores another way.
//
// VALIDATES: each kind of leaf masks the value, offers no accepted value close
// to it, and still says what the leaf accepts.
// PREVENTS: a leaf-list, or a type with its own text, that quotes the value.
//
// MUTATION: with setInlineLastChild judging the members of a leaf-list by
// child.memberLeaf() alone, the leaf-list cases quote the value. With
// typeRefusal answering err for a secret, the boolean, flag and number cases do.
func TestPositionalSecretMaskedOnEveryLeafKind(t *testing.T) {
	const given = "redd"
	colors := []string{"red", "blue"}
	for _, tc := range []struct {
		name string
		node Node
		why  string
		fix  string
	}{
		{"enumeration", &LeafNode{Type: TypeString, Enums: colors}, "slot accepts only these values:\n  red\n  blue\n", "fix: slot <red|blue>;"},
		{"words", &MultiLeafNode{Type: TypeString, Enums: colors}, "slot accepts only these values:\n  red\n  blue\n", "fix: slot <red|blue>;"},
		{"bracket leaf-list", &BracketLeafListNode{Type: TypeString, Enums: colors}, "slot accepts only these values:\n  red\n  blue\n", "fix: slot [ <red|blue> ];"},
		{"leaf-list", &ValueOrArrayNode{Type: TypeString, ValidValues: colors}, "slot accepts only these values:\n  red\n  blue\n", "fix: slot <red|blue>;"},
		{"boolean", Leaf(TypeBool), "slot accepts only these values:\n  true\n  false\n", "fix: slot <true|false>;"},
		{"flag", Leaf(TypeEmpty), "slot accepts only these values:\n  true\n", "fix: slot true;"},
		{"number", Leaf(TypeUint32), "slot accepts a value of type uint32\n", "fix: slot <uint32>;"},
	} {
		slot := Field("slot", tc.node)
		key := Field("key", &LeafNode{Type: TypeString, Sensitive: true})
		for _, place := range []struct {
			name, line string
			list       *ListNode
		}{
			{"before the secret", "item one " + given + ";", List(TypeString, slot, key)},
			{"last on the line", "item one k " + given + ";", List(TypeString, key, slot)},
		} {
			t.Run(tc.name+" "+place.name, func(t *testing.T) {
				schema := NewSchema()
				schema.Define("top", Container(Field("item", place.list)))
				_, err := NewParser(schema).Parse("top { " + place.line + " }")
				require.Error(t, err)
				assert.Contains(t, err.Error(), "top item one slot: "+SecretDataPlaceholder+" is not ")
				assert.Contains(t, err.Error(), tc.why)
				assert.True(t, strings.HasSuffix(err.Error(), tc.fix), err.Error())
				assert.NotContains(t, err.Error(), given)
				assert.NotContains(t, err.Error(), "did you mean")
			})
		}
	}
}

// TestValueStillQuotedWhereNoSecretCanBe is the other polarity: a list with no
// secret leaf, and a value written after the name of its leaf.
//
// VALIDATES: both refusals quote the value with its length.
// PREVENTS: a mask on every one-line entry, which hides the operator's typing
// mistake where nothing is secret.
//
// MUTATION: without the holdsSecretLeaf guard in positionalLeaf, the first case
// loses the value. With leafSubject answering Secret true for every leaf, both do.
func TestValueStillQuotedWhereNoSecretCanBe(t *testing.T) {
	schema, err := YANGSchema()
	require.NoError(t, err)
	const refused = `network-instance: "a-name-of-24-characters-" is outside the accepted length (24 characters)`
	for _, tc := range []struct{ name, input, want string }{
		{
			"a list with no secret",
			"environment { web { server main 10.0.0.1 3443 a-name-of-24-characters-; } }",
			"environment web server main " + refused,
		},
		{
			"a value after its leaf name",
			hubServerFile("main { network-instance a-name-of-24-characters-; }"),
			"bus hub server main " + refused,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := NewParser(schema).Parse(tc.input)
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.want)
		})
	}
}
