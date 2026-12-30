// Design: docs/architecture/diagnostics/production-diagnostics.md -- the configuration in the support bundle
// Related: sanitize.go -- maskedConfig, the mask under test
// Related: sanitize_test.go -- the mask by name alone

package support

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/secret"
	"github.com/ze-software/ze/internal/test/yangtest"
)

// probeTemplate is the text of a template with token on its secret leaf.
func probeTemplate(token string) string {
	return "template-probe { target { host edge-01; token " + token + "; } }"
}

// collectedProbe collects the module of a configuration that holds a template
// with the text source, a secret leaf that no name of the bundle finds, and a
// leaf named source that is no template. It answers the block that holds them.
func collectedProbe(t *testing.T, source string, sensitive bool) map[string]any {
	t.Helper()
	// Other tests of this package register an interface backend, and with one
	// registered the configuration has to name it.
	const backend = "support-offline-test"
	registerOfflineHost(t, backend, newOfflineHost())
	text := "interface { backend " + backend + "; }\n" +
		"template-probe {\n\ttemplate edge {\n\t\tsource " + config.QuoteIfNeeded(source) +
		"\n\t}\n\trule nat {\n\t\tsource 192.0.2.1\n\t}\n\tpin first-pin\n}\n"
	path := filepath.Join(t.TempDir(), "test.conf")
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	collected, err := collectConfig(&collectOptions{ConfigPath: path, Sensitive: sensitive})
	if err != nil {
		t.Fatal(err)
	}
	module := mustMap(t, collected)
	if module[keyTree] == nil {
		t.Fatalf("the module holds no configuration: %v", module)
	}
	return mustMap(t, mustMap(t, module[keyTree])["template-probe"])
}

func probeSource(t *testing.T, probe map[string]any, list, entry string) any {
	t.Helper()
	return mustMap(t, mustMap(t, probe[list])[entry])["source"]
}

// VALIDATES: AC-23. The bundle holds a template with its secrets hidden and the
// rest of its text, and hides a secret leaf that only the schema marks. With
// --sensitive it holds the stored text.
// PREVENTS: a bundle sent to another person that carries the secrets of a
// template: no name finds a secret inside a text.
// MUTATION: call sanitizeConfig on result.Tree.ToMap() in collectConfig, in
// place of maskedConfig.
func TestSanitizeTemplateSource(t *testing.T) {
	t.Cleanup(yangtest.UseTemplateModule(t))
	encoded, err := secret.Encode("a-test-value")
	if err != nil {
		t.Fatal(err)
	}
	source := probeTemplate(encoded)

	masked := collectedProbe(t, source, false)
	want := probeTemplate(`"` + config.SecretDataPlaceholder + `"`)
	if got := probeSource(t, masked, "template", "edge"); got != want {
		t.Errorf("template source = %v, want %s", got, want)
	}
	if masked["pin"] != config.SecretDataPlaceholder {
		t.Errorf("pin = %v, want the placeholder", masked["pin"])
	}

	stored := collectedProbe(t, source, true)
	if got := probeSource(t, stored, "template", "edge"); got != source {
		t.Errorf("with --sensitive, template source = %v, want the stored text", got)
	}
	if stored["pin"] != "first-pin" {
		t.Errorf("with --sensitive, pin = %v, want the stored value", stored["pin"])
	}
}

// VALIDATES: AC-23. The mask by name still runs after the mask of the schema,
// for each name of the list, and a leaf named source that is no template stays
// readable.
// PREVENTS: a secret in a leaf that the schema does not mark, shown because the
// schema mask replaced the mask by name.
// MUTATION: drop the sanitizeConfig call from maskedConfig.
func TestSanitizeKeepsNameMask(t *testing.T) {
	t.Cleanup(yangtest.UseTemplateModule(t))
	probe := collectedProbe(t, "template-probe { target { host edge-01; } }", false)
	if got := probeSource(t, probe, "rule", "nat"); got != "192.0.2.1" {
		t.Errorf("rule source = %v, want the address", got)
	}

	names := slices.Sorted(maps.Keys(sensitiveLeafNames))
	if len(names) != 14 {
		t.Fatalf("the list holds %d names, want 14: %v", len(names), names)
	}
	schema, tree := config.NewSchema(), config.NewTree()
	for _, name := range names {
		schema.Define(name, config.Leaf(config.TypeString))
		tree.Set(name, "clear-value")
	}
	masked := maskedConfig(tree, schema)
	for _, name := range names {
		if masked[name] != redactedValue {
			t.Errorf("%s = %v, want %s", name, masked[name], redactedValue)
		}
	}
}
