// Design: docs/architecture/config/transaction-protocol.md -- one verifier per plugin

package imageserver

import (
	"encoding/json"
	"testing"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// TestOneVerifierPerPlugin proves that a validate and the reload's config
// verify give one verdict, so they cannot disagree. A validate runs the
// registry's InProcessConfigVerifier and the plugin's tree validator, and
// each refusal belongs to one of the two. Method: run both, and the plugin's
// sdk.ConfigTx Verify, over the same candidates; all accept, or exactly one
// of the two refuses and the reload refuses with the same text.
func TestOneVerifierPerPlugin(t *testing.T) {
	reg := registry.Lookup("imageserver")
	if reg == nil {
		t.Fatal("imageserver is not registered")
	}
	if reg.InProcessConfigVerifier == nil {
		t.Fatal("imageserver registers no InProcessConfigVerifier")
	}
	tx, _ := newTestImageConfigTx(t)
	noInterface := []sdk.ConfigSection{{
		Root: configRootService,
		Data: `{"service":{"image-server":{"enabled":"true","image-directory":"/srv/a"}}}`,
	}}
	cases := []struct {
		name     string
		sections []sdk.ConfigSection
		refused  bool
	}{
		{"accepted", imageSections("/srv/a", "x"), false},
		{"enabled without directory", imageSections("", "x"), true},
		{"enabled without interface", noInterface, true},
		{"malformed", []sdk.ConfigSection{{Root: configRootService, Data: `{`}}, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var answers []error
			if err := reg.InProcessConfigVerifier(tc.sections); err != nil {
				answers = append(answers, err)
			}
			if err := treeVerdict(t, tc.sections); err != nil {
				answers = append(answers, err)
			}
			reload := tx.Verify(tc.sections)
			if (reload != nil) != tc.refused {
				t.Fatalf("reload verify answered %v, want refused=%v", reload, tc.refused)
			}
			if !tc.refused {
				if len(answers) != 0 {
					t.Fatalf("validate refused %v, reload accepted", answers)
				}
				return
			}
			if len(answers) != 1 {
				t.Fatalf("validate answered %v, want exactly one refusal", answers)
			}
			if answers[0].Error() != reload.Error() {
				t.Fatalf("verdicts differ: validate %q, reload %q", answers[0], reload)
			}
		})
	}
}

// treeVerdict runs the plugin's tree validator over the tree sections were
// lowered from. Sections that do not decode have no tree.
func treeVerdict(t *testing.T, sections []sdk.ConfigSection) error {
	t.Helper()
	data := []byte(sections[0].Data)
	if !json.Valid(data) {
		return nil
	}
	var root map[string]any
	if err := json.Unmarshal(data, &root); err != nil {
		t.Fatalf("decode the config section: %v", err)
	}
	tree, err := config.TreeFromPluginMap(root)
	if err != nil {
		t.Fatalf("build the config tree: %v", err)
	}
	return validateImageServerTree(tree)
}
