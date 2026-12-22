// Design: docs/architecture/ssh/fixit-bcrypt-hash-credential.md -- what a command record may show

package config

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// statementMaskSchema holds the two RADIUS server lists in the order the
// shipped schema gives their leaves: one keyed by a name, one by its address.
// The secret leaf is `key`, a name redact.Command never masks.
func statementMaskSchema() *Schema {
	secret := func() *LeafNode {
		leaf := Leaf(TypeString)
		leaf.Sensitive = true
		return leaf
	}
	named := List(TypeString,
		Field("address", Leaf(TypeString)),
		Field("port", Leaf(TypeUint16)),
		Field("accounting-port", Leaf(TypeUint16)),
		Field("key", secret()))
	named.KeyName = "name"
	addressed := List(TypeString, Field("port", Leaf(TypeUint16)), Field("key", secret()))
	addressed.KeyName = "address"
	user := List(TypeString, Field("password", secret()))
	user.KeyName = "name"
	tacacs := List(TypeString, Field("port", Leaf(TypeUint16)), Field("key", secret()))
	tacacs.KeyName = "address"
	peer := List(TypeString, Field("description", Leaf(TypeString)))
	peer.KeyName = "name"

	schema := NewSchema()
	schema.Define("l2tp", Container(Field("auth", Container(
		Field("local", Container(Field("user", user))),
		Field("radius", Container(Field("server", named)))))))
	schema.Define("system", Container(
		Field("host", Leaf(TypeString)),
		Field("name-server", valueOrArray(TypeString)),
		Field("authentication", Container(
			Field("radius", Container(Field("server", addressed))),
			Field("tacacs", Container(Field("server", tacacs)))))))
	schema.Define("bgp", Container(Field("peer", peer)))
	return schema
}

const (
	namedEntry        = "l2tp auth radius server r1"
	radiusServerEntry = "system authentication radius server 192.0.2.1"
)

// TestDisplayCommandMasksWhatFollowsTheStatement drives a secret into every
// place after a resolved path.
//
// VALIDATES: after a value, a container or a list entry, the rest of the line
// is masked for set and delete, bare and config forms, and the words before it
// stay.
// PREVENTS: `... address 192.0.2.1 key hidden` in a TACACS+ or SSH record, whose
// writers have no second mask.
func TestDisplayCommandMasksWhatFollowsTheStatement(t *testing.T) {
	schema := statementMaskSchema()
	for _, verb := range []string{"set ", "config set ", "delete ", "config delete ", "ze config set r.conf "} {
		for _, tc := range []struct{ name, shown, hidden string }{
			{"second leaf", namedEntry + " address 192.0.2.1", " key hidden"},
			{"second leaf, other list", radiusServerEntry + " port 1812", " key hidden"},
			{"semicolon", namedEntry + " address 192.0.2.1", "; key hidden"},
			{"line break", namedEntry + " address 192.0.2.1", "\nkey hidden"},
			{"pipe", namedEntry + " address 192.0.2.1", " | key hidden"},
			{"dash", namedEntry + " address 192.0.2.1", " -key hidden"},
			{"flag and more", namedEntry + " address 192.0.2.1", " --dry-run key hidden"},
			{"comment", namedEntry + " address 192.0.2.1", " # key hidden"},
			{"block for a value", namedEntry + " address", " { key hidden }"},
			{"quote with no end", namedEntry + " address", ` "192.0.2.1 key hidden`},
			{"block after an entry", namedEntry, " { key hidden }"},
			{"line break after an entry", namedEntry, "\nkey hidden"},
			{"comment after an entry", namedEntry, " # key hidden"},
			{"after a leaf-list value", "system name-server 192.0.2.53", " key hidden"},
			{"secret leaf", namedEntry + " key", " hidden"},
			{"secret leaf, quoted value", radiusServerEntry + " key", ` "hidden words"`},
			{"glued to the value", namedEntry + " address 192.0.2.1,key", "=hidden"},
		} {
			t.Run(verb+tc.name, func(t *testing.T) {
				assert.Equal(t, verb+tc.shown+" <redacted>",
					DisplayCommandWithSchema(verb+tc.shown+tc.hidden, nil, schema))
			})
		}
	}
}

// TestDisplayCommandMasksUnresolvedStatementsClosed covers the paths the schema
// cannot answer for.
//
// VALIDATES: such a statement keeps its verb alone, positional values included.
// A bare delete, which can be an operational command, keeps the entry too.
// PREVENTS: a typed secret shown because no leaf name came before it.
func TestDisplayCommandMasksUnresolvedStatementsClosed(t *testing.T) {
	schema := statementMaskSchema()
	for _, tc := range []struct{ name, input, want string }{
		{"unknown root", "config set nowhere key hidden", "config set <redacted>"},
		{"misspelled container", "config set l2tp auth raduis server r1 key hidden", "config set <redacted>"},
		{"positional values", "config set " + namedEntry + " 192.0.2.1 1812 1813 hidden", "config set <redacted>"},
		{"positional values, delete", "config delete " + radiusServerEntry + " 1812 hidden", "config delete <redacted>"},
		{"positional values, bare set", "set " + radiusServerEntry + " 1812 hidden", "set <redacted>"},
		{"positional values, bare delete", "delete " + namedEntry + " 192.0.2.1 1812 1813 hidden", "delete " + namedEntry + " <redacted>"},
		{"misspelled leaf, bare delete", "delete " + namedEntry + " kye hidden", "delete " + namedEntry + " <redacted>"},
		{"quoted key with no end", `config set l2tp auth radius server "r1 key hidden`, "config set <redacted>"},
		{"comment inside the path", "config set l2tp # hidden\nauth radius server r1", "config set l2tp <redacted>"},
		{"comment inside a value", "config set system name-server [ # hidden\n192.0.2.53 ]", "config set system name-server <redacted>"},
		{"comment before the verb", "config # hidden\nset " + namedEntry, "<redacted>"},
		{"line break before the verb", "config\nset " + namedEntry + " key hidden", "config\nset " + namedEntry + " key <redacted>"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, DisplayCommandWithSchema(tc.input, nil, schema))
		})
	}
}

// TestDisplayCommandKeepsWhatHoldsNoSecret is the other polarity.
//
// VALIDATES: a statement that ends on a node with no secret, and an operational
// command that starts with delete, are recorded as typed.
// PREVENTS: a mask that hides everything satisfying the tests above, and a
// record that no longer says what changed.
func TestDisplayCommandKeepsWhatHoldsNoSecret(t *testing.T) {
	schema := statementMaskSchema()
	for _, input := range []string{
		"config set system name-server 192.0.2.53",
		"set system name-server [ 192.0.2.53 192.0.2.54 ]",
		"config delete system name-server 192.0.2.53",
		"config set " + namedEntry,
		"config set " + namedEntry + " --dry-run",
		"config set l2tp auth local user alice",
		"config set l2tp auth local user alice --dry-run",
		"config set " + radiusServerEntry,
		"config set " + namedEntry + " address 192.0.2.1",
		"config set " + namedEntry + " address 192.0.2.1;",
		"config set " + namedEntry + " address 192.0.2.1 --dry-run --reload",
		"config delete " + namedEntry,
		"config delete " + namedEntry + " address",
		"config delete " + namedEntry + " key",
		"delete " + radiusServerEntry,
		"delete l2tp auth",
		"delete bgp peer 192.0.2.1",
		"delete bgp peer 192.0.2.1 | json",
		"delete interface name eth0",
		"delete data key meta/history/admin",
		"delete container image digest sha256:0123456789ab",
		"delete agent skill",
		"delete",
	} {
		t.Run(input, func(t *testing.T) {
			assert.Equal(t, input, DisplayCommandWithSchema(input, nil, schema))
		})
	}
}

// TestDisplayCommandMasksAtTheEditorAddress covers a statement relative to an
// open list entry.
//
// VALIDATES: the address resolves the words, before and after a plain value.
// PREVENTS: command recall keeping a secret typed inside `edit`.
func TestDisplayCommandMasksAtTheEditorAddress(t *testing.T) {
	schema := statementMaskSchema()
	address := []string{"l2tp", "auth", "radius", "server", "r1"}
	assert.Equal(t, "set key <redacted>", DisplayCommandWithSchema("set key hidden", address, schema))
	assert.Equal(t, "set address 192.0.2.1 <redacted>",
		DisplayCommandWithSchema("set address 192.0.2.1 key hidden", address, schema))
	assert.Equal(t, "set address 192.0.2.1", DisplayCommandWithSchema("set address 192.0.2.1", address, schema))
}

// TestDisplayTextCountsOneLineEntryFields drives the shapes that shift the
// field count of a one-line list entry.
//
// VALIDATES: a key spelled like the list or like one of its leaves is a key, an
// entry after a block or a one-line entry counts from its own key, and a field
// with no ASCII letter or digit counts.
// PREVENTS: a positional secret shown because the count started again, stopped
// or came out short.
func TestDisplayTextCountsOneLineEntryFields(t *testing.T) {
	schema := statementMaskSchema()
	const user = "l2tp auth local user"
	const tacacs = "system { authentication { tacacs { server {"
	for _, tc := range []struct{ name, shown, hidden string }{
		{"key spelled like the list", "add " + user + " user", " hunter2"},
		{"key spelled like a leaf", "l2tp auth radius server port 192.0.2.1 1812 1813", " hidden"},
		{"key spelled like a container", "l2tp auth radius server radius 192.0.2.1 1812 1813", " hidden"},
		{"value spelled like the list", "l2tp auth radius server r1 server 1812 1813", " hidden"},
		{"value that starts like a leaf", "l2tp auth radius server r1 port.example 1812 1813", " hidden"},
		{"after a block entry", tacacs + " 192.0.2.1 { port 49; } 192.0.2.2 49", " hidden; } } } }"},
		{"after a named entry", tacacs + " 192.0.2.1 port 49; 192.0.2.2 49", " hidden; } } } }"},
		{"after a named entry, line break", tacacs + "\n192.0.2.1 port 49\n192.0.2.2 49", " hidden\n} } } }"},
		{"list named again", radiusServerEntry + " port 1812; " + radiusServerEntry + " 1812", " hidden"},
		{"key in another script", user + " \u65e5\u672c", " hunter2"},
		{"empty key", user + ` ""`, " hunter2"},
		{"empty value", namedEntry + ` "" 1812 1813`, " hidden"},
		{"brace before the key", user + " { alice", " hunter2; }"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.shown+" <redacted>", displayTextWithSchema(tc.shown+tc.hidden, schema))
		})
	}
	for _, text := range []string{
		"explain " + user + " user",
		tacacs + " 192.0.2.1 { port 49; } 192.0.2.2 { port 49; } } } } }",
		"explain " + namedEntry + " ; | { }",
	} {
		t.Run("kept: "+text, func(t *testing.T) {
			assert.Equal(t, text, displayTextWithSchema(text, schema))
		})
	}
}

// TestDisplayCommandReadsAStatementInsideALine covers a config statement that is
// not the first thing on the line.
//
// VALIDATES: a set or delete after another command or inside a quote is masked
// by the schema, and closed when there is no schema.
// PREVENTS: the SSH exec log, which records the raw line, showing a secret
// because the line starts with `show`.
func TestDisplayCommandReadsAStatementInsideALine(t *testing.T) {
	schema := statementMaskSchema()
	const entry = "system authentication tacacs server 192.0.2.1"
	for _, tc := range []struct{ name, shown, hidden string }{
		{"semicolon", "show version; set " + entry + " key", " hidden"},
		{"line break", "show version\nset " + entry + " key", " hidden"},
		{"delete", "show version; delete " + entry + " key", " hidden"},
		{"quote", `run "set ` + entry + ` key`, ` hidden"`},
		{"quote with no end", `run "set ` + entry + ` key`, " hidden"},
		{"one-line entry", "show version; set " + entry + " 49", " hidden"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			line := tc.shown + tc.hidden
			assert.Equal(t, tc.shown+" <redacted>", DisplayCommandWithSchema(line, nil, schema))
			assert.NotContains(t, DisplayCommandWithSchema(line, nil, nil), "hidden")
			assert.True(t, holdsStatementVerb(line), "DisplayCommandAtPath asks for the schema on this word")
		})
	}
	for _, line := range []string{
		"show version",
		"show l2tp auth local user alice | json",
		"show version; set system host edge1",
		"update hex attr set 40010100 nhop set 0a000001 nlri ipv4/unicast add 18010a00",
	} {
		t.Run("kept: "+line, func(t *testing.T) {
			assert.Equal(t, line, DisplayCommandWithSchema(line, nil, schema))
		})
	}
	assert.Equal(t, "show version", DisplayCommandWithSchema("show version", nil, nil))
	for _, line := range []string{"show version", "show data-set", "resettle", "undelete", ""} {
		assert.False(t, holdsStatementVerb(line), line)
	}
}

// TestDisplayTextFollowsAStatedPath reads the shapes people write a path in.
//
// VALIDATES: the walk goes on after a plain leaf, after a `}` and across `=`,
// `/`, `.`, JSON and line breaks, and counts the fields of a one-line entry.
// PREVENTS: a prompt recording its secret because it is not one space-separated
// path that ends on the leaf.
func TestDisplayTextFollowsAStatedPath(t *testing.T) {
	schema := statementMaskSchema()
	for _, tc := range []struct{ name, shown, hidden string }{
		{"block", "l2tp { auth { radius { server r1 { address 192.0.2.1; key", " hidden; } } } }"},
		{"block, other list", "system { authentication { radius { server 192.0.2.1 { port 1812; key", " hidden; } } } }"},
		{"second entry", "l2tp { auth { radius { server r1 { address 192.0.2.1; } server r2 { key", " hidden; } } } }"},
		{"second leaf", "set " + namedEntry + " address 192.0.2.1 key", " hidden"},
		{"second leaf, other list", "set " + radiusServerEntry + " port 1812 key", " hidden"},
		{"edit, then set", "edit " + namedEntry + "\nset key", " hidden"},
		{"equals sign", namedEntry + " key", "=hidden"},
		{"flag", namedEntry + " --key", "=hidden"},
		{"slashes", "l2tp/auth/radius/server/r1/key", "/hidden"},
		{"slashes, address key", "/system/authentication/radius/server/192.0.2.1/key", " hidden"},
		{"dots", "l2tp.auth.radius.server.r1.key", ".hidden"},
		{"dots, address key", "system.authentication.radius.server.192.0.2.1.key", " hidden"},
		{"compact JSON", `{"l2tp":{"auth":{"radius":{"server":{"r1":{"address":"192.0.2.1","key"`, `:"hidden"}}}}}}`},
		{"JSON list", `{"l2tp":{"auth":{"radius":{"server":[{"name":"r1","key"`, `:"hidden"}]}}}}`},
		{"one-line entry", namedEntry + " 192.0.2.1 1812 1813", " hidden"},
		{"one-line entry, address key", radiusServerEntry + " 1812", " hidden"},
		{"keyword and equals sign", "log in with password", "=hidden"},
		{"keyword and spaced equals sign", "log in with password", " = hidden"},
		{"keyword and colon", `{"password"`, `:"hidden"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.shown+" <redacted>", displayTextWithSchema(tc.shown+tc.hidden, schema))
		})
	}
	for _, text := range []string{
		"why does " + namedEntry + " port 1812 not answer",
		"set system name-server 192.0.2.53",
		"is 192.0.2.1 the key to l2tp?",
		"explain " + namedEntry,
		"explain " + namedEntry + " key",
		"show bgp peer 192.0.2.1 detail | json",
	} {
		t.Run("kept: "+text, func(t *testing.T) {
			assert.Equal(t, text, displayTextWithSchema(text, schema))
		})
	}
}
