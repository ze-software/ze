package config

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestMaskUnreadText hides the secrets of texts that no parser reads.
//
// VALIDATES: a display of a damaged configuration shows no value after a keyword
// that can name a secret, and each line keeps its number.
// PREVENTS: a password shown because the damage is in the password itself.
func TestMaskUnreadText(t *testing.T) {
	schema, err := YANGSchema()
	require.NoError(t, err)
	const hidden = SecretDataPlaceholder
	for _, tc := range []struct{ name, text, want string }{
		{"no secret", "bgp {\n\trouter-id 192.0.2.1;\n", "bgp {\n\trouter-id 192.0.2.1;\n"},
		{"word", "\tpassword hunter2;\n\tmtu 1500;", "\tpassword " + hidden + ";\n\tmtu 1500;"},
		{"semicolon in the value", "password hunt;hunter2;", "password " + hidden + ";"},
		{"quote in the value", `password "hun"hunter2";`, "password " + hidden + ";"},
		{"quote that never ends", "password \"hunter2;\nmtu 1500;\nmore hunter2", "password " + hidden + ";\n" + hidden + "\n" + hidden},
		{"value on three lines", "private-key \"aa\nhunter2\nbb\";\nmtu 1500;", "private-key " + hidden + "\n" + hidden + "\n" + hidden + "\nmtu 1500;"},
		{"escaped quote", "password \"a\\\"\nhunter2\";\nmtu 1500;", "password " + hidden + "\n" + hidden + "\nmtu 1500;"},
		{"value on a later line", "password\n\n\thunter2;\nmtu 1500;", "password\n\n\t" + hidden + ";\nmtu 1500;"},
		{"list of values", "secret [ a\nhunter2 ];\nmtu 1500;", "secret " + hidden + "\n" + hidden + "\nmtu 1500;"},
		{"keyword in a broken string", `description "x; password "hunter2";`, `description "x; password ` + hidden + ";"},
		{"set line", "#bob @ssh set system authentication user bob password hunter2", "#bob @ssh set system authentication user bob password " + hidden},
		{"block", "secret one {\n\tmtu 1500;\n}", "secret " + hidden + " {\n\tmtu 1500;\n}"},
		{"stored forms", "unknown $9$hunter2;\nother \"$2b$10$hunter2\";", "unknown " + hidden + ";\nother \"" + hidden + "\";"},
		{"private key after a misspelled word", "privat \"-----BEGIN PRIVATE KEY-----\nhunter2\n-----END PRIVATE KEY-----\";\nmtu 1500;", "privat \"" + hidden + "\n" + hidden + "\n" + hidden + "\nmtu 1500;"}, // secret-scan: allow
		{"empty", "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := MaskUnreadText(tc.text, schema)
			assert.Equal(t, tc.want, got)
			assert.NotContains(t, got, "hunter2")
			assert.Equal(t, strings.Count(tc.text, "\n"), strings.Count(got, "\n"))
		})
	}
}

// TestMaskUnreadTextKnowsEverySecretLeaf asks for each leaf the schema marks.
//
// VALIDATES: the names come from the schema.
// PREVENTS: a new secret leaf that a damaged configuration shows.
func TestMaskUnreadTextKnowsEverySecretLeaf(t *testing.T) {
	schema, err := YANGSchema()
	require.NoError(t, err)
	names := SecretKeys(schema)
	require.NotEmpty(t, names)
	for name := range names {
		assert.NotContains(t, MaskUnreadText("x {\n "+name+" hunter2;", schema), "hunter2", name)
	}
	assert.NotContains(t, MaskUnreadText("password hunter2", nil), "hunter2", "with no schema")
}
