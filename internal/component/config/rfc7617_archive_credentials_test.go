package config

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config/secret"
)

const (
	rfc7617SectionRef        = "RFC 7617 Section 2"
	archiveUsernameColonFix  = "fix: set system archive offsite username <a username without a colon>"
	archiveUsernameCtrlFix   = "fix: set system archive offsite username <the username without control characters>"
	archivePasswordCtrlFix   = "fix: set system archive offsite password <the password without control characters>"
	archiveSensitiveRedacted = "sensitive value redacted"
)

// TestValidateArchiveUsername verifies that archive-username enforces RFC 7617
// Section 2 through ValidateCustomSections: colons and control characters
// (RFC 5234 CTL plus C1 controls U+0080-U+009F) are refused with the exact
// operator errors, while valid usernames are accepted.
//
// VALIDATES: AC-7 for system archive <name> username via ValidateCustomSections.
// PREVENTS: a colon splitting the username into the password field or a control
// character reaching HTTP Basic authentication on the wire.
//
// RFC requirement: RFC7617-2-5 positive -- valid archive usernames containing
// no colon (such as "backup", a 255-character username, space, tilde, U+00A0,
// and non-ASCII UTF-8) are accepted by archive-username.
// RFC requirement: RFC7617-2-5 negative -- archive usernames containing a colon
// ("backup:ops", ":", ":x", "x:") are refused at verify with the RFC 7617
// Section 2 colon operator error naming the entry and fix.
// RFC requirement: RFC7617-2-4 positive -- archive usernames containing only
// non-control characters (space %x20, tilde %x7E, U+00A0, and U+00E9) are
// accepted by archive-username.
// RFC requirement: RFC7617-2-4 negative -- archive usernames containing any
// control character (%x00, %x09, %x1F, %x7F, U+0080, U+009F) are refused at
// verify with the RFC 7617 Section 2 control-character operator error.
func TestValidateArchiveUsername(t *testing.T) {
	schema, err := YANGSchema()
	require.NoError(t, err)

	colonCases := []string{
		"backup:ops",
		":",
		":x",
		"x:",
	}
	for _, user := range colonCases {
		t.Run("colon/"+user, func(t *testing.T) {
			src := buildArchiveTestConfig(testArchiveEntryName, testArchiveLocation, user, "", true, false)
			tree, parseErr := NewParser(schema).Parse(src)
			require.NoError(t, parseErr)

			errs, walkErr := ValidateCustomSections(tree)
			require.NoError(t, walkErr)
			require.Len(t, errs, 1, "username %q must be refused by archive-username", user)

			msg := errs[0].Message()
			assert.Contains(t, msg, "archive username")
			assert.Contains(t, msg, "holds a colon")
			assert.Contains(t, msg, rfc7617SectionRef)
			assert.Contains(t, msg, archiveUsernameColonFix)
		})
	}

	ctrlCases := []struct {
		name string
		user string
		code string
	}{
		{name: "nul_0x00", user: "back\x00up", code: "U+0000"},
		{name: "tab_0x09", user: "back\tup", code: "U+0009"},
		{name: "us_0x1f", user: "back\x1fup", code: "U+001F"},
		{name: "del_0x7f", user: "back\x7fup", code: "U+007F"},
		{name: "c1_u0080", user: "back\u0080up", code: "U+0080"},
		{name: "c1_u009f", user: "back\u009fup", code: "U+009F"},
	}
	for _, tc := range ctrlCases {
		t.Run("control/"+tc.name, func(t *testing.T) {
			src := buildArchiveTestConfig(testArchiveEntryName, testArchiveLocation, tc.user, "", true, false)
			tree, parseErr := NewParser(schema).Parse(src)
			require.NoError(t, parseErr)

			errs, walkErr := ValidateCustomSections(tree)
			require.NoError(t, walkErr)
			require.Len(t, errs, 1, "username with %s must be refused by archive-username", tc.code)

			msg := errs[0].Message()
			assert.Contains(t, msg, "archive username")
			assert.Contains(t, msg, "holds the control character "+tc.code)
			assert.Contains(t, msg, rfc7617SectionRef)
			assert.Contains(t, msg, archiveUsernameCtrlFix)
		})
	}

	validCases := []struct {
		name string
		user string
	}{
		{name: "plain", user: "backup"},
		{name: "max_255", user: strings.Repeat("u", 255)},
		{name: "space_0x20", user: "a b"},
		{name: "tilde_0x7e", user: "~"},
		{name: "nbsp_u00a0", user: "\u00a0"},
		{name: "utf8_e_acute", user: "é"},
	}
	for _, tc := range validCases {
		t.Run("valid/"+tc.name, func(t *testing.T) {
			src := buildArchiveTestConfig(testArchiveEntryName, testArchiveLocation, tc.user, "", true, false)
			tree, parseErr := NewParser(schema).Parse(src)
			require.NoError(t, parseErr)

			errs, walkErr := ValidateCustomSections(tree)
			require.NoError(t, walkErr)
			assert.Empty(t, errs, "valid username %q must be accepted", tc.user)
		})
	}
}

// TestValidateArchivePassword verifies that archive-password enforces RFC 7617
// Section 2 through ValidateCustomSections on both plaintext and $9$-encoded
// passwords, keeping the secret-safe three-line refusal intact without echoing
// the password or collapsing to the generic sensitive redaction message.
//
// VALIDATES: AC-7 for system archive <name> password via ValidateCustomSections.
// PREVENTS: a control character in an archive password (plaintext or $9$)
// reaching HTTP Basic auth, or the refusal leaking the secret or hiding its fix.
//
// RFC requirement: RFC7617-2-4 positive -- archive passwords containing only
// non-control characters (including a colon "p:ss", space %x20, tilde %x7E,
// U+00A0, and U+00E9) are accepted by archive-password.
// RFC requirement: RFC7617-2-4 negative -- archive passwords containing any
// control character (%x00, %x09, %x1F, %x7F, U+0080, U+009F), written in
// plaintext or $9$-encoded, are refused at verify with the RFC 7617 Section 2
// three-line operator error without disclosing the password or its position.
func TestValidateArchivePassword(t *testing.T) {
	schema, err := YANGSchema()
	require.NoError(t, err)

	ctrlCases := []struct {
		name string
		pass string
		code string
	}{
		{name: "nul_0x00", pass: "s3\x00cret", code: "U+0000"},
		{name: "tab_0x09", pass: "s3\tcret", code: "U+0009"},
		{name: "us_0x1f", pass: "s3\x1fcret", code: "U+001F"},
		{name: "del_0x7f", pass: "s3\x7fcret", code: "U+007F"},
		{name: "c1_u0080", pass: "s3\u0080cret", code: "U+0080"},
		{name: "c1_u009f", pass: "s3\u009fcret", code: "U+009F"},
	}

	assertPasswordControlRefusal := func(t *testing.T, msg, rawSecret, forbiddenCode string) {
		t.Helper()
		assert.Contains(t, msg, "archive password holds a control character")
		assert.Contains(t, msg, rfc7617SectionRef)
		assert.Contains(t, msg, archivePasswordCtrlFix)
		assert.NotContains(t, msg, archiveSensitiveRedacted)
		assert.NotContains(t, msg, rawSecret)
		assert.NotContains(t, msg, "s3")
		assert.NotContains(t, msg, "cret")
		assert.NotContains(t, msg, forbiddenCode)
		assert.NotContains(t, msg, "length")
		assert.NotContains(t, msg, "position")
	}

	for _, tc := range ctrlCases {
		t.Run("plaintext/"+tc.name, func(t *testing.T) {
			src := buildArchiveTestConfig(testArchiveEntryName, testArchiveLocation, "", tc.pass, false, true)
			tree, parseErr := NewParser(schema).Parse(src)
			require.NoError(t, parseErr)

			errs, walkErr := ValidateCustomSections(tree)
			require.NoError(t, walkErr)
			require.Len(t, errs, 1, "password with %s must be refused by archive-password", tc.code)

			assertPasswordControlRefusal(t, errs[0].Message(), tc.pass, tc.code)
		})
	}

	t.Run("encoded_dollar9_tab", func(t *testing.T) {
		const rawTabSecret = "s3\tcret"
		encoded, encErr := secret.Encode(rawTabSecret)
		require.NoError(t, encErr)

		src := buildArchiveTestConfig(testArchiveEntryName, testArchiveLocation, "", encoded, false, true)
		tree, parseErr := NewParser(schema).Parse(src)
		require.NoError(t, parseErr)

		errs, walkErr := ValidateCustomSections(tree)
		require.NoError(t, walkErr)
		require.Len(t, errs, 1, "$9$-encoded password holding tab must be refused by archive-password")

		msg := errs[0].Message()
		assertPasswordControlRefusal(t, msg, rawTabSecret, "U+0009")
		assert.NotContains(t, msg, encoded)
	})

	validCases := []struct {
		name string
		pass string
	}{
		{name: "colon_allowed", pass: "p:ss"},
		{name: "space_0x20", pass: "a b"},
		{name: "tilde_0x7e", pass: "~"},
		{name: "nbsp_u00a0", pass: "\u00a0"},
		{name: "utf8_e_acute", pass: "é"},
	}
	for _, tc := range validCases {
		t.Run("valid/"+tc.name, func(t *testing.T) {
			src := buildArchiveTestConfig(testArchiveEntryName, testArchiveLocation, "", tc.pass, false, true)
			tree, parseErr := NewParser(schema).Parse(src)
			require.NoError(t, parseErr)

			errs, walkErr := ValidateCustomSections(tree)
			require.NoError(t, walkErr)
			assert.Empty(t, errs, "valid password %q must be accepted", tc.pass)
		})
	}
}
