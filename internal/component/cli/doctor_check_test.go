// Design: docs/architecture/doctor-and-health-checks.md -- a saved draft that nobody can read stops every editor of its configuration
// Related: doctor_check.go -- the check under test

package cli

import (
	"errors"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/pkg/zefs"
)

// draftDoctorRows runs the check that ze doctor finds in the registry.
func draftDoctorRows(t *testing.T, store storage.Storage) []diagnostic.Diagnostic {
	t.Helper()
	for _, check := range diagnostic.DoctorChecksForPhase(diagnostic.DoctorPhasePreConfig) {
		if check.Name == "config-draft-unreadable" {
			for _, code := range check.Codes {
				require.NotNil(t, diagnostic.Lookup(code), code)
			}
			return check.Check(diagnostic.DoctorCheckContext{Store: store})
		}
	}
	require.Fail(t, "the check is not registered before the configuration is loaded")
	return nil
}

// draftDoctorRow is the whole row, so a test that compares it also proves that
// no field holds the text of the draft.
func draftDoctorRow(name string, line int) diagnostic.Diagnostic {
	return diagnostic.Diagnostic{
		Code:     "doctor-config-draft-unreadable",
		Severity: diagnostic.SeverityError,
		Message: "The saved draft of " + name + " cannot be read (line " + strconv.Itoa(line) +
			"), so nobody can save, commit or discard. Open it with ze config edit " + name +
			" and type the command below. It asks before it removes anything",
		Path: "file/active/" + name + ".draft",
		Line: line,
		Fix:  "discard saved all",
	}
}

// brokenDraftStore answers its keys, and then an error of the operation named.
type brokenDraftStore struct {
	storage.Storage
	list, read bool
}

func (s brokenDraftStore) ListKeys(prefix string) ([]string, error) {
	keys, err := s.Storage.ListKeys(prefix)
	if s.list {
		return keys, errors.New("the listing stopped")
	}
	return keys, err
}

func (s brokenDraftStore) ReadKey(key string) ([]byte, error) {
	if s.read {
		return nil, errors.New("the key is damaged")
	}
	return s.Storage.ReadKey(key)
}

// TestDoctorUnreadableDraft damages the saved draft of one of two
// configurations.
//
// VALIDATES: AC-20: ze doctor gives one error for each draft that does not
// parse or has no header, with the configuration, the line and the command. It
// is silent for a draft that is readable, absent, or of no listed configuration,
// and for a store that another check reports.
// PREVENTS: a configuration that nobody can edit while doctor calls the router
// ready, and a password in the report of a support case.
func TestDoctorUnreadableDraft(t *testing.T) {
	ed := savedReplayEditor(t)
	require.Empty(t, draftDoctorRows(t, nil))
	require.Empty(t, draftDoctorRows(t, ed.store), "there is no draft")

	require.NoError(t, ed.SetValue([]string{"bgp"}, "router-id", "9.9.9.9"))
	require.NoError(t, ed.RenameListEntry([]string{"interface"}, "dummy", "target", []string{"moved"}))
	require.NoError(t, ed.SaveDraft())
	good := savedDraftText(t, ed)
	require.Contains(t, good, "# ze-held ")
	require.Empty(t, draftDoctorRows(t, ed.store), "the draft is readable")

	damage := func(text string) {
		t.Helper()
		require.NoError(t, ed.store.WriteFile(DraftPath(ed.originalPath), []byte(text), 0o600))
	}
	last := strings.Count(good, "\n") + 1
	for name, line := range unreadSecretLines {
		t.Run(name, func(t *testing.T) {
			damage(good + line + "\n")
			assert.Equal(t, []diagnostic.Diagnostic{draftDoctorRow("test.conf", last)}, draftDoctorRows(t, ed.store))
		})
	}
	header, rest, found := strings.Cut(good, "\n")
	require.True(t, found)
	t.Run("record line", func(t *testing.T) {
		damage(header + "\n# ze-held " + unreadSecret + "\n" + rest)
		assert.Equal(t, []diagnostic.Diagnostic{draftDoctorRow("test.conf", 2)}, draftDoctorRows(t, ed.store))
	})
	t.Run("no header", func(t *testing.T) {
		damage(savedDraftSettings(good))
		assert.Equal(t, []diagnostic.Diagnostic{draftDoctorRow("test.conf", 1)}, draftDoctorRows(t, ed.store))
	})
	t.Run("store reported elsewhere", func(t *testing.T) {
		damage(savedDraftSettings(good))
		assert.Empty(t, draftDoctorRows(t, brokenDraftStore{Storage: ed.store, list: true}))
		assert.Empty(t, draftDoctorRows(t, brokenDraftStore{Storage: ed.store, read: true}))
	})
	t.Run("several configurations", func(t *testing.T) {
		damage(savedDraftSettings(good))
		require.NoError(t, ed.store.WriteKey(zefs.KeyFileActive.Key("gone.conf.draft"), []byte("no header\n")))
		require.NoError(t, ed.store.WriteKey(zefs.KeyFileActive.Key("other.conf"), nil))
		require.NoError(t, ed.store.WriteKey(zefs.KeyFileActive.Key("other.conf.draft"), []byte("no header\n")))
		assert.Equal(t, []diagnostic.Diagnostic{draftDoctorRow("other.conf", 1), draftDoctorRow("test.conf", 1)},
			draftDoctorRows(t, ed.store))
	})
}

// draftPluginConfig declares an external plugin that no test can run.
const draftPluginConfig = `bus {
    endpoint acme {
        external {
            run "/nonexistent/acme";
        }
    }
}
`

// draftPluginDoubt is what every surface says of a line that acme can explain.
const draftPluginDoubt = "The line can be a good setting of an external plugin whose settings Ze does not know now: acme. " +
	"Start Ze with that plugin working before you remove the draft"

// TestDoctorDraftOfUnknownPlugin saves a setting of an external plugin whose
// settings this process does not know: in a doctor with no daemon, and in a daemon
// that got no answer from the plugin.
//
// VALIDATES: such a draft gives a warning that names the plugin. A draft without
// its header gives the error, and so does a damaged line that no plugin explains.
// PREVENTS: advice to drop the good work of every user because a plugin did not
// start, and silence about a damaged draft.
func TestDoctorDraftOfUnknownPlugin(t *testing.T) {
	for name, daemon := range map[string]bool{"no daemon": false, "the plugin did not answer": true} {
		t.Run(name, func(t *testing.T) {
			t.Cleanup(config.ResetDeclaredSchemasForTest())
			if daemon {
				require.NoError(t, config.PublishExternalModules(nil))
			}
			store := storage.CreateMemory()
			t.Cleanup(func() { require.NoError(t, store.Close()) })
			draftKey := zefs.KeyFileActive.Key("test.conf.draft")
			require.NoError(t, store.WriteKey(zefs.KeyFileActive.Key("test.conf"), []byte(draftPluginConfig)))

			require.NoError(t, store.WriteKey(draftKey, []byte("# ze-draft\nset acme-section speed 1\n")))
			require.Equal(t, []diagnostic.Diagnostic{{
				Code:     "doctor-config-draft-unreadable",
				Severity: diagnostic.SeverityWarning,
				Message:  "The saved draft of test.conf cannot be read (line 2). " + draftPluginDoubt + ", then type the command below",
				Path:     "file/active/test.conf.draft",
				Line:     2,
				Fix:      "ze show doctor",
			}}, draftDoctorRows(t, store))

			require.NoError(t, store.WriteKey(draftKey, []byte("# ze-draft\n# ze-held nothing\n")))
			require.Equal(t, []diagnostic.Diagnostic{draftDoctorRow("test.conf", 2)}, draftDoctorRows(t, store))
			require.NoError(t, store.WriteKey(draftKey, []byte("set acme-section speed 1\n")))
			require.Equal(t, []diagnostic.Diagnostic{draftDoctorRow("test.conf", 1)}, draftDoctorRows(t, store))
		})
	}
}
