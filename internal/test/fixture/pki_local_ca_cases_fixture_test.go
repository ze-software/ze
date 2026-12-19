package fixture

import (
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/env"
)

// These are no key and no certificate: the fixtures copy and search text.
const (
	testLocalCACertificate = "-----BEGIN CERTIFICATE-----\nY2VydA==\n-----END CERTIFICATE-----\n"
	testLocalCAKey         = "-----BEGIN EC PRIVATE KEY-----\nbm90LWEta2V5\n-----END EC PRIVATE KEY-----\n" // secret-scan: allow
)

// TestExpandLocalCA writes one file holding all four words.
//
// VALIDATES: a plain word becomes the PEM, a quoted word one string with \n for
// each newline, and the bundle is the certificate, then the key.
// PREVENTS: a source without a word, or a CA half that is missing or is not
// PEM, giving a file that reads as expanded.
func TestExpandLocalCA(t *testing.T) {
	t.Chdir(t.TempDir())
	require.NoError(t, os.Mkdir("issuer", 0o700))
	require.NoError(t, os.WriteFile("issuer/ca-cert.pem", []byte(testLocalCACertificate), 0o600))
	require.NoError(t, os.WriteFile("src", []byte("a \"@CA-BUNDLE@\"\nb @CA-BUNDLE-QUOTED@\nc \"@CA-CERTIFICATE@\"\nd @CA-CERTIFICATE-QUOTED@\n"), 0o600))
	require.ErrorContains(t, expandLocalCA(t.Context(), []string{"issuer", "src", "dst"}), "read the local CA")

	require.NoError(t, os.WriteFile("issuer/ca-key.pem", []byte("empty\n"), 0o600))
	require.ErrorContains(t, expandLocalCA(t.Context(), []string{"issuer", "src", "dst"}), "holds no")
	assert.NoFileExists(t, "dst")

	require.NoError(t, os.WriteFile("issuer/ca-key.pem", []byte(testLocalCAKey), 0o600))
	require.NoError(t, expandLocalCA(t.Context(), []string{"issuer", "src", "dst"}))
	quote := func(pem string) string { return `"` + strings.ReplaceAll(pem, "\n", `\n`) + `"` }
	bundle := testLocalCACertificate + testLocalCAKey
	assert.Equal(t, "a \""+bundle+"\"\nb "+quote(bundle)+"\nc \""+testLocalCACertificate+"\"\nd "+quote(testLocalCACertificate)+"\n", readRunFile(t, "dst"))

	require.NoError(t, os.WriteFile("plain", []byte("no word\n"), 0o600))
	require.ErrorContains(t, expandLocalCA(t.Context(), []string{"issuer", "plain", "never"}), "nothing to expand")
	assert.NoFileExists(t, "never")
	require.ErrorContains(t, expandLocalCA(t.Context(), []string{"issuer"}), "usage: runner/expand-local-ca")
}

// TestJudgePKIInline breaks one fact of a clean run at a time.
//
// VALIDATES: the notice count, the plugin's confirmation, the mask, and the
// absence of the key's header and of its body in both texts.
// PREVENTS: a leaked key, or a second notice, passing as a clean run.
func TestJudgePKIInline(t *testing.T) {
	const masked = `{"pki":{"local-ca":{"blob":"/* SECRET-DATA */","type":"blob"}}}`
	clean := pkiInlineNotice + "\n" + pkiInlineProjected + "\n"
	for _, test := range []struct{ name, log, running, want string }{
		{"clean", clean, masked, ""},
		{"no notice", pkiInlineProjected, masked, "saw 0"},
		{"two notices", clean + pkiInlineNotice, masked, "saw 2"},
		{"no confirmation", pkiInlineNotice, masked, "did not confirm"},
		{"observer failed", clean + "ZE-OBSERVER-FAIL", masked, "observer reported"},
		{"no blob", clean, `{"pki":{}}`, "did not mask"},
		{"not JSON", clean, "", "decode the running configuration"},
		{"key header in the log", clean + pkiInlinePrivate, masked, "reached daemon stderr"},
		{"key body in the log", clean + "bm90LWEta2V5", masked, "reached daemon stderr"},
		{"key body in the display", clean, strings.Replace(masked, `"type":"blob"`, `"type":"bm90LWEta2V5"`, 1), "reached running config"},
	} {
		t.Run(test.name, func(t *testing.T) {
			err := judgePKIInline(test.log, test.running, testLocalCAKey)
			if test.want == "" {
				require.NoError(t, err)
				return
			}
			require.ErrorContains(t, err, test.want)
		})
	}
}

// TestPKILegacySteps covers the two steps around the refused boot.
//
// VALIDATES: one present path among absent ones fails and is named; a
// declaration query leaves no marker.
// PREVENTS: `ze doctor` or `ze config validate` on the config reading as a live
// start of the external plugin.
func TestPKILegacySteps(t *testing.T) {
	t.Chdir(t.TempDir())
	require.NoError(t, pkiLegacyRefused(t.Context(), []string{"one", "two/three"}))
	require.NoError(t, os.Symlink("nowhere", "one"))
	require.ErrorContains(t, pkiLegacyRefused(t.Context(), []string{"two/three", "one"}), "created one")
	require.ErrorContains(t, pkiLegacyRefused(t.Context(), nil), "usage: plugin/pki-legacy-refused")
	require.ErrorContains(t, pkiLegacyExport(t.Context(), []string{"marker"}), "usage: plugin/pki-legacy-export")

	// The mode is read once and kept, so it is read again around this query.
	t.Cleanup(env.ResetCache)
	t.Setenv("ZE_PLUGIN_MODE", "declare")
	env.ResetCache()
	require.NoError(t, pkiLegacyExport(t.Context(), []string{"marker", "out.pem"}))
	assert.NoFileExists(t, "marker")
	assert.NoFileExists(t, "out.pem")
}
