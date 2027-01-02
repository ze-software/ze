// Design: docs/architecture/ssh/fixit-bcrypt-hash-credential.md -- the secrets inside a template
// Related: cmd_dump.go -- the dump under test
// Related: cmd_diff.go -- the lines of a comparison
// Related: inspect_route.go -- the route that asks the running ze

package cli

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/secret"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/test/yangtest"
)

const templateMaskHash = "$2a$10$abcdefghijklmnopqrstuuABCDEFGHIJKLMNOPQRSTUVWXYZ01234" //nolint:gosec // fixture value, not a credential

// encodedTemplateToken answers a $9$ text for the token of a template.
func encodedTemplateToken(t *testing.T) string {
	t.Helper()
	encoded, err := secret.Encode("a-test-value")
	require.NoError(t, err)
	return encoded
}

// templateMaskSource is the text of a template with a $9$ text and a hash.
func templateMaskSource(host, token string) string {
	return "template-probe { target { host " + host + "; token " + token + "; hash " + templateMaskHash + "; } }"
}

// templateMaskConfig holds that template, and a leaf that is named source too
// and is no template.
func templateMaskConfig(source string) string {
	return "template-probe {\n\ttemplate edge {\n\t\tsource " + config.QuoteIfNeeded(source) +
		"\n\t}\n\trule nat {\n\t\tsource 192.0.2.1\n\t}\n}\n"
}

// probeSources reads the two source leaves of a dumped configuration.
func probeSources(t *testing.T, dump map[string]any) (template, rule string) {
	t.Helper()
	body, err := json.Marshal(dump)
	require.NoError(t, err)
	var read struct {
		Probe struct {
			Template map[string]struct {
				Source string `json:"source"`
			} `json:"template"`
			Rule map[string]struct {
				Source string `json:"source"`
			} `json:"rule"`
		} `json:"template-probe"`
	}
	require.NoError(t, json.Unmarshal(body, &read))
	return read.Probe.Template["edge"].Source, read.Probe.Rule["nat"].Source
}

// VALIDATES: AC-23. The dump shows a template with its secrets hidden: the $9$
// text stays by default and goes with --strip-private, and the hash goes in
// both. The rest of the text is readable, and so is a leaf that has the same
// name and is no template.
// PREVENTS: a dump for another person that carries the secrets of a template,
// or a template that is masked twice and hidden whole.
// MUTATION: pass config.DisplayEncode to MaskBcrypt in resolveDumpBytes, or
// mask the tree a second time after it.
func TestDumpTemplateSource(t *testing.T) {
	t.Cleanup(yangtest.UseTemplateModule(t))
	encoded := encodedTemplateToken(t)
	text := templateMaskConfig(templateMaskSource("edge-01", encoded))
	const hidden = `"` + config.SecretDataPlaceholder + `"`

	for _, tc := range []struct {
		name  string
		strip bool
		token string
	}{{"encoded", false, encoded}, {"strip-private", true, hidden}} {
		t.Run(tc.name, func(t *testing.T) {
			var diag textbuf.Buffer
			res, refusal := resolveDumpBytes("", []byte(text), tc.strip, &diag)
			require.Nil(t, refusal)
			template, rule := probeSources(t, res.dumpMap)
			want := strings.Replace(templateMaskSource("edge-01", tc.token), templateMaskHash, hidden, 1)
			assert.Equal(t, want, template)
			assert.Equal(t, "192.0.2.1", rule)

			shown, err := captureStdoutForDump(t, func() error {
				return printConfig(res.bgpTree, res.declaredPlugins(), res.sensitiveKeys, res.mode)
			})
			require.NoError(t, err)
			assert.NotContains(t, shown, templateMaskHash)
			assert.NotContains(t, shown, encoded)
		})
	}
}

// VALIDATES: AC-23. Offline inspection hides the secrets of a template as the
// daemon does: `ze config dump` made in this process holds the document that
// the running ze answers, and the document of a daemon is drawn as it came.
// PREVENTS: a template that is masked by a daemon and shown by a command with no
// daemon.
// MUTATION: drop the MaskBcrypt call from resolveDumpBytes, or mask the
// document again in daemonDump.
func TestInspectRouteTemplateSource(t *testing.T) {
	t.Cleanup(config.ResetDeclaredSchemasForTest())
	restore := yangtest.UseTemplateModule(t)
	t.Cleanup(restore)
	encoded := encodedTemplateToken(t)
	path := writeTestConfig(t, templateMaskConfig(templateMaskSource("edge-01", encoded)))

	bodies := make(map[bool][]byte)
	for _, strip := range []bool{false, true} {
		var diag textbuf.Buffer
		offline, code := dumpAsking(path, path, strip, command.RouteLocal, "", noDaemonListens, &diag)
		require.Equal(t, 0, code, diag.String())
		template, _ := probeSources(t, offline.dumpMap)
		assert.NotContains(t, template, templateMaskHash)
		assert.Equal(t, !strip, strings.Contains(template, encoded))
		assert.Contains(t, template, "host edge-01")

		body, err := json.Marshal(offline.dumpMap)
		require.NoError(t, err)
		bodies[strip] = body
	}

	for strip, body := range bodies {
		// The dump above fixed the schemas of this process, and a daemon is
		// asked only by a process that has fixed none.
		t.Cleanup(config.ResetDeclaredSchemasForTest())
		_, asked, marker := routedConfig(t)
		recorder := &askRecorder{verdict: daemonVerdict{body: body, address: daemonAddress}}
		var diag textbuf.Buffer
		routed, code := dumpAsking(asked, asked, strip, command.RouteLocal, "", recorder.ask, &diag)
		require.Equal(t, 0, code, diag.String())
		require.Equal(t, 1, recorder.calls)
		drawn, err := json.Marshal(routed.dumpMap)
		require.NoError(t, err)
		assert.JSONEq(t, string(body), string(drawn))
		requireNotStarted(t, marker)
	}
}

// VALIDATES: AC-23. The line of a changed template says that a secret changed
// when the two masked texts do not show it, and so does the line drawn from the
// answer of a daemon.
// PREVENTS: a line whose two sides are equal, with no reason.
// MUTATION: drop the SecretChanged arm from drawConfigDiff, or the JSON name of
// the field.
func TestDiffTemplateSecretLine(t *testing.T) {
	diff := &config.ConfigDiff{
		Added: map[string]any{}, Removed: map[string]any{},
		Changed: map[string]config.DiffPair{
			"hub/a": {Old: "token x", New: "token x", SecretChanged: true},
			"hub/b": {Old: "1", New: "2"},
		},
	}
	const want = "~ hub/a: token x -> token x (secret changed)\n~ hub/b: 1 -> 2\n"
	assert.Equal(t, want, drawConfigDiff(diff))

	body, err := json.Marshal(diffAnswer(diff).Payload)
	require.NoError(t, err)
	assert.Equal(t, 1, strings.Count(string(body), `"secret-changed":true`))
	drawn, err := renderConfigDiffText(body)
	require.NoError(t, err)
	assert.Equal(t, want, drawn)
}
