package config

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// radiusMaskSchema holds a secret leaf whose bare name, `key`, is one
// redact.Command never masks, so only the ze:sensitive marking can hide it.
func radiusMaskSchema() *Schema {
	key := Leaf(TypeString)
	key.Sensitive = true
	server := List(TypeString, Field("port", Leaf(TypeUint16)), Field("key", key))
	server.KeyName = "address"

	schema := NewSchema()
	schema.Define("l2tp", Container(Field("radius", Container(Field("server", server)))))
	schema.Define("system", Container(Field("host", Leaf(TypeString))))
	return schema
}

// TestDisplayCommandMasksDeleteAndTrailingWords drives each config statement
// form an audit record holds through the schema mask.
//
// VALIDATES: a value typed after a secret leaf is masked in a delete as in a
// set, and a word after a `config set` value, which no path resolves, is masked.
// PREVENTS: a secret under a leaf named `key` reaching a record because the
// name-only mask does not know that word.
func TestDisplayCommandMasksDeleteAndTrailingWords(t *testing.T) {
	schema := radiusMaskSchema()
	for _, tc := range []struct{ name, input, want string }{
		{"set secret", "config set l2tp radius server 192.0.2.1 key hidden", "config set l2tp radius server 192.0.2.1 key <redacted>"},
		{"delete secret with value", "config delete l2tp radius server 192.0.2.1 key hidden", "config delete l2tp radius server 192.0.2.1 key <redacted>"},
		{"bare delete with value", "delete l2tp radius server 192.0.2.1 key hidden", "delete l2tp radius server 192.0.2.1 key <redacted>"},
		{"delete secret leaf", "config delete l2tp radius server 192.0.2.1 key", "config delete l2tp radius server 192.0.2.1 key"},
		{"delete list entry", "config delete l2tp radius server 192.0.2.1", "config delete l2tp radius server 192.0.2.1"},
		{"delete unresolved", "config delete nowhere key hidden", "config delete <redacted>"},
		{"operational delete", "delete bgp peer 192.0.2.1", "delete bgp peer 192.0.2.1"},
		{"set plain", "config set system host edge1", "config set system host edge1"},
		{"set trailing words", "config set system host edge1 key hidden", "config set system host edge1 <redacted>"},
		{"set trailing flag", "config set system host edge1 --dry-run", "config set system host edge1 --dry-run"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, DisplayCommandWithSchema(tc.input, nil, schema))
		})
	}
	assert.Equal(t, "config delete <redacted>",
		DisplayCommandWithSchema("config delete l2tp radius server 192.0.2.1 key hidden", nil, nil),
		"a schema that cannot answer masks closed")
}

// TestDisplayTextMasksStatedSecrets reads free text for config paths.
//
// VALIDATES: DisplayText hides everything after a secret leaf's path, wherever
// the path starts, and leaves text without one unchanged.
// PREVENTS: an AI prompt that quotes a config statement recording its secret.
func TestDisplayTextMasksStatedSecrets(t *testing.T) {
	schema := radiusMaskSchema()
	for _, tc := range []struct{ name, input, want string }{
		{"statement in prose", "please set l2tp radius server 192.0.2.1 key hidden and check", "please set l2tp radius server 192.0.2.1 key <redacted>"},
		{"upper case and quotes", "Use `L2TP radius server \"192.0.2.1\" key` \"hidden\"", "Use `L2TP radius server \"192.0.2.1\" key` <redacted>"},
		{"braces", "l2tp { radius { server 192.0.2.1 { key hidden; } } }", "l2tp { radius { server 192.0.2.1 { key <redacted>"},
		{"after a line break", "show version\nset l2tp radius server 192.0.2.1 key hidden", "show version\nset l2tp radius server 192.0.2.1 key <redacted>"},
		{"name-only credential", "set the password hidden", "set the password <redacted>"},
		{"path without a secret", "why is l2tp radius server 192.0.2.1 port 1812 closed", "why is l2tp radius server 192.0.2.1 port 1812 closed"},
		{"leaf named last", "explain l2tp radius server 192.0.2.1 key", "explain l2tp radius server 192.0.2.1 key"},
		{"prose", "check the system and the key points", "check the system and the key points"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, displayTextWithSchema(tc.input, schema))
		})
	}
}
