// Design: docs/guide/config-archive.md -- editor commit archive notifier wiring with invalid sibling isolation
package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	editorcli "github.com/ze-software/ze/internal/component/cli"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/archive"
	_ "github.com/ze-software/ze/internal/component/config/system/yang"
)

// VALIDATES: an invalid archive entry (invalid location with userinfo or
// malformed timeout) beside valid trigger-commit siblings reports the invalid
// entry individually with redacted credentials while still wiring the commit
// notifier for every healthy trigger-commit sibling.
// PREVENTS: one broken archive entry disabling commit-triggered backups for
// healthy siblings in the config editor.
func TestEditArchiveInvalidEntryKeepsHealthyCommitSiblings(t *testing.T) {
	cases := []struct {
		name           string
		invalidBlock   string
		wantWarnSubstr string
		forbiddenText  string
	}{
		{
			name: "invalid location with userinfo",
			invalidBlock: `	archive broken {
		location "http://ops:editor-secret@archive.example.com/configs";
		trigger commit;
	}`,
			wantWarnSubstr: "broken",
			forbiddenText:  "editor-secret",
		},
		{
			name: "malformed timeout",
			invalidBlock: `	archive broken {
		location "https://archive.example.com/configs";
		timeout "not-a-duration";
		trigger commit;
	}`,
			wantWarnSubstr: "not-a-duration",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			alphaDir := filepath.Join(dir, "alpha")
			omegaDir := filepath.Join(dir, "omega")
			cfgPath := filepath.Join(dir, "ze.conf")

			raw := `system {
	host editor-host;
	archive alpha {
		location "file://` + alphaDir + `";
		password "alpha-editor-pass";
		trigger commit;
	}
` + tc.invalidBlock + `
	archive omega {
		location "file://` + omegaDir + `";
		password "omega-editor-pass";
		trigger commit;
	}
}
`
			ed, err := editorcli.NewEditorFromContent([]byte(raw), cfgPath)
			require.NoError(t, err)
			defer ed.Close() //nolint:errcheck // test cleanup

			var errBuf bytes.Buffer
			notifier := configureEditorArchiveNotifier(ed, cfgPath, &errBuf)
			require.NotNil(t, notifier, "valid trigger-commit siblings must still wire commit notifier")

			warnText := errBuf.String()
			assert.Contains(t, warnText, "warning: archive broken")
			assert.Contains(t, warnText, tc.wantWarnSubstr)
			if tc.forbiddenText != "" {
				assert.NotContains(t, warnText, tc.forbiddenText)
			}

			// Run the installed commit notifier on a clean committed snapshot.
			committed := `system {
	host editor-host;
	archive alpha {
		location "file://` + alphaDir + `";
		password "alpha-editor-pass";
		trigger commit;
	}
	archive omega {
		location "file://` + omegaDir + `";
		password "omega-editor-pass";
		trigger commit;
	}
}
`
			errs := notifier([]byte(committed))
			require.Empty(t, errs)

			schema, err := config.YANGSchema()
			require.NoError(t, err)

			for _, outDir := range []string{alphaDir, omegaDir} {
				entries, readErr := os.ReadDir(outDir)
				require.NoError(t, readErr)
				require.Len(t, entries, 1, "expected 1 committed archive in %s", outDir)

				archived, fileErr := os.ReadFile(filepath.Join(outDir, entries[0].Name()))
				require.NoError(t, fileErr)
				assert.NotContains(t, string(archived), "alpha-editor-pass")
				assert.NotContains(t, string(archived), "omega-editor-pass")
				assert.Contains(t, string(archived), "$9$")

				restored, parseErr := config.NewParser(schema).Parse(string(archived))
				require.NoError(t, parseErr)
				extracted := archive.ExtractArchiveEntries(restored)
				require.Len(t, extracted.Valid, 2)
				assert.Equal(t, "alpha-editor-pass", extracted.Valid[0].Password)
				assert.Equal(t, "omega-editor-pass", extracted.Valid[1].Password)
			}
		})
	}
}
