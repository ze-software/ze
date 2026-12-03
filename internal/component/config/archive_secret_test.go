package config

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config/secret"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	testArchiveEntryName = "offsite"
	testArchiveLocation  = "https://archive.example.com/configs"
)

func buildArchiveTestConfig(entryName, location, username, password string, setUser, setPass bool) string {
	var tb textbuf.Buffer
	tb.Str("system {\n\tarchive ").Str(entryName).Str(" {\n\t\tlocation ").
		Str(quoteArchiveTestValue(location)).Str(";\n")
	if setUser {
		tb.Str("\t\tusername ").Str(quoteArchiveTestValue(username)).Str(";\n")
	}
	if setPass {
		tb.Str("\t\tpassword ").Str(quoteArchiveTestValue(password)).Str(";\n")
	}
	tb.Str("\t}\n}\n")
	return tb.String()
}

func quoteArchiveTestValue(v string) string {
	var tb textbuf.Buffer
	tb.Byte('"')
	for i := range len(v) {
		switch v[i] {
		case '\\':
			tb.Str(`\\`)
		case '"':
			tb.Str(`\"`)
		default:
			tb.Byte(v[i])
		}
	}
	tb.Byte('"')
	return tb.String()
}

func archiveEntryFromTree(t *testing.T, tree *Tree) *Tree {
	t.Helper()
	sys := tree.GetContainer("system")
	require.NotNil(t, sys, "system container missing")
	entry := sys.GetList("archive")[testArchiveEntryName]
	require.NotNil(t, entry, "archive entry %q missing", testArchiveEntryName)
	return entry
}

// TestArchivePasswordSensitiveSurfaces verifies AC-2 for the archive password
// and username leaves across serialization, secret encoding, display masking,
// placeholder rejection, and $9$ round-trip parsing.
//
// VALIDATES: system archive <name> password prints as $9$ in Serialize,
// SerializeSet, and EncodeSecrets, masks to /* SECRET-DATA */ in MaskSecrets,
// is refused as /* SECRET-DATA */ by RejectMaskedSecretLeaves, and decodes back
// to plaintext on parse while location holds no credential and username stays
// plain text.
// PREVENTS: an archive password leaking in clear on display or export surfaces,
// or username losing its clear-text storage contract.
func TestArchivePasswordSensitiveSurfaces(t *testing.T) {
	const (
		plainUser = "backup-user"
		plainPass = "super-secret-archive-pass"
	)

	schema, err := YANGSchema()
	require.NoError(t, err)

	src := buildArchiveTestConfig(testArchiveEntryName, testArchiveLocation, plainUser, plainPass, true, true)
	tree, err := NewParser(schema).Parse(src)
	require.NoError(t, err)

	entry := archiveEntryFromTree(t, tree)
	gotLocation, ok := entry.Get("location")
	require.True(t, ok)
	assert.Equal(t, testArchiveLocation, gotLocation)
	assert.NotContains(t, gotLocation, "@")

	gotUser, ok := entry.Get("username")
	require.True(t, ok)
	assert.Equal(t, plainUser, gotUser)

	gotPass, ok := entry.Get("password")
	require.True(t, ok)
	assert.Equal(t, plainPass, gotPass)

	// EncodeSecrets writes $9$ for password and leaves username in clear.
	encodedTree := EncodeSecrets(tree, schema)
	encodedEntry := archiveEntryFromTree(t, encodedTree)
	encodedPass, ok := encodedEntry.Get("password")
	require.True(t, ok)
	assert.True(t, secret.IsEncoded(encodedPass), "EncodeSecrets must write password in $9$ form, got %q", encodedPass)
	decoded, err := secret.Decode(encodedPass)
	require.NoError(t, err)
	assert.Equal(t, plainPass, decoded)

	encodedUser, ok := encodedEntry.Get("username")
	require.True(t, ok)
	assert.Equal(t, plainUser, encodedUser)

	// Serialize and SerializeSet emit $9$ for password, never plaintext, and keep username in clear.
	serialized := Serialize(tree, schema)
	assert.Contains(t, serialized, "$9$")
	assert.NotContains(t, serialized, plainPass)
	assert.Contains(t, serialized, plainUser)
	assert.Contains(t, serialized, testArchiveLocation)

	serializedSet := SerializeSet(tree, schema)
	assert.Contains(t, serializedSet, "$9$")
	assert.NotContains(t, serializedSet, plainPass)
	assert.Contains(t, serializedSet, plainUser)

	// MaskSecrets replaces password with /* SECRET-DATA */, leaves username in clear, and does not mutate tree.
	maskedTree := MaskSecrets(tree, schema)
	maskedEntry := archiveEntryFromTree(t, maskedTree)
	maskedPass, ok := maskedEntry.Get("password")
	require.True(t, ok)
	assert.Equal(t, SecretDataPlaceholder, maskedPass)

	maskedUser, ok := maskedEntry.Get("username")
	require.True(t, ok)
	assert.Equal(t, plainUser, maskedUser)

	stillPlain, ok := archiveEntryFromTree(t, tree).Get("password")
	require.True(t, ok)
	assert.Equal(t, plainPass, stillPlain, "MaskSecrets must not mutate the input tree")

	// RejectMaskedSecretLeaves refuses /* SECRET-DATA */ on password and accepts the real tree.
	require.NoError(t, RejectMaskedSecretLeaves(tree, schema))
	rejectErr := RejectMaskedSecretLeaves(maskedTree, schema)
	require.Error(t, rejectErr)
	assert.Contains(t, rejectErr.Error(), "password")

	// Parsing the $9$-encoded serialized output decodes password back to plaintext.
	reparsed, err := NewParser(schema).Parse(serialized)
	require.NoError(t, err)
	reparsedEntry := archiveEntryFromTree(t, reparsed)
	reparsedPass, ok := reparsedEntry.Get("password")
	require.True(t, ok)
	assert.Equal(t, plainPass, reparsedPass)

	reparsedUser, ok := reparsedEntry.Get("username")
	require.True(t, ok)
	assert.Equal(t, plainUser, reparsedUser)

	reparsedLocation, ok := reparsedEntry.Get("location")
	require.True(t, ok)
	assert.Equal(t, testArchiveLocation, reparsedLocation)
	assert.NotContains(t, reparsedLocation, "@")
}

// TestArchiveCredentialLengthBounds verifies the YANG length constraints on
// system archive <name> username (1..255) and password (1..4096).
//
// VALIDATES: 1 and 255 chars pass for username while 0 and 256 fail; 1 and 4096
// chars pass for password while 0 and 4097 fail.
// PREVENTS: empty or oversized credential values bypassing YANG schema bounds.
func TestArchiveCredentialLengthBounds(t *testing.T) {
	schema, err := YANGSchema()
	require.NoError(t, err)

	cases := []struct {
		name      string
		username  string
		password  string
		setUser   bool
		setPass   bool
		wantError bool
	}{
		{name: "username 1 char valid", username: "a", setUser: true},
		{name: "username 255 chars valid", username: strings.Repeat("a", 255), setUser: true},
		{name: "username 0 chars refused", username: "", setUser: true, wantError: true},
		{name: "username 256 chars refused", username: strings.Repeat("a", 256), setUser: true, wantError: true},
		{name: "password 1 char valid", password: "p", setPass: true},
		{name: "password 4096 chars valid", password: strings.Repeat("p", 4096), setPass: true},
		{name: "password 0 chars refused", password: "", setPass: true, wantError: true},
		{name: "password 4097 chars refused", password: strings.Repeat("p", 4097), setPass: true, wantError: true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			src := buildArchiveTestConfig("bounds", testArchiveLocation, tc.username, tc.password, tc.setUser, tc.setPass)
			_, parseErr := NewParser(schema).Parse(src)
			if tc.wantError {
				assert.Error(t, parseErr)
				return
			}
			assert.NoError(t, parseErr)
		})
	}
}
