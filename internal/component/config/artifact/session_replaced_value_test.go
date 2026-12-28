// Design: docs/architecture/config/change-file-structural-ops.md -- what a resume says of the values it replaced
package artifact_test

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	editor "github.com/ze-software/ze/internal/component/cli"
	"github.com/ze-software/ze/internal/component/config/storage"
	_ "github.com/ze-software/ze/internal/component/config/system/yang" // Register the system module, which has the password.
)

// TestArtifactSessionNamesReplacedValues stores two sessions of alice in an
// artifact, which set one leaf to two values and the password of one user to two
// others. The next session command resumes both.
//
// VALIDATES: AC-17: the later value stays, and the warnings of the answer name
// both, the passwords masked. `session commit` names them too, and publishes the
// later value. No notice waits in the artifact. The command after it has
// nothing to say.
// PREVENTS: a value replaced in an artifact without a word, a commit whose own
// warnings hide those of the resume, and a key in clear.
func TestArtifactSessionNamesReplacedValues(t *testing.T) {
	const olderKey, laterKey = "older-key-51c7-tail", "later-key-90ab-tail"
	start := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	set := func(target storage.Storage, at time.Time, routerID, key string) error {
		ed, err := editor.NewIsolatedEditorWithStorage(target, "router.conf")
		if err != nil {
			return err
		}
		ed.SetSession(editor.NewEditSessionAt("alice", "local", at))
		if err := ed.SetValue([]string{"bgp"}, "router-id", routerID); err != nil {
			return err
		}
		if key == "" {
			return ed.Close()
		}
		if err := ed.SetValue([]string{"system"}, "host", "same-host"); err != nil {
			return err
		}
		if err := ed.SetValue([]string{"system", "authentication", "user", "carol"}, "plaintext-password", key); err != nil {
			return err
		}
		return ed.Close()
	}
	for _, action := range []string{"resume", "commit"} {
		t.Run(action, func(t *testing.T) {
			keys := [2]string{olderKey, laterKey}
			if action == "commit" {
				keys = [2]string{} // The user is there for its password alone.
			}
			fixture := newPolicyHTTP(t, nil, false)
			id := artifactOperationUpload(t, fixture)
			require.NoError(t, fixture.owner.ChangeStore(t.Context(), "alice", id, func(target storage.Storage) error {
				if err := target.Remove(editor.DraftPath("router.conf")); err != nil {
					return err
				}
				if err := target.Remove(editor.ChangePath("router.conf", "alice")); err != nil {
					return err
				}
				if err := set(target, start, "192.0.2.10", keys[0]); err != nil {
					return err
				}
				return set(target, start.Add(time.Hour), "192.0.2.20", keys[1])
			}))
			selection := " artifact " + id + " name router.conf"

			answer := artifactOperationData(t, fixture, "request config artifact session "+action+selection)

			warnings, ok := answer["warnings"].([]any)
			require.True(t, ok, "the answer names what was replaced: %v", answer)
			text, ok := warnings[0].(string)
			require.True(t, ok)
			require.Contains(t, text, "bgp router-id 192.0.2.10")
			require.Contains(t, text, "bgp router-id 192.0.2.20")
			require.Equal(t, keys[0] != "", strings.Contains(text, "user carol plaintext-password"), text)
			require.NotContains(t, text, olderKey)
			require.NotContains(t, text, laterKey)
			require.NotContains(t, text, "$9$")
			require.NotContains(t, text, "same-host", "equal values are not named")

			require.NoError(t, fixture.owner.ChangeStore(t.Context(), "alice", id, func(target storage.Storage) error {
				require.False(t, target.Exists(editor.DiscardNoticePath("router.conf", "alice")), "the answer said it")
				return nil
			}))
			if action == "commit" {
				require.Equal(t, true, answer["committed"])
				current, err := fixture.owner.Config(t.Context(), "alice", id, "router.conf")
				require.NoError(t, err)
				require.Contains(t, string(current), "192.0.2.20")
				require.NotContains(t, string(current), "192.0.2.10")
				return
			}
			again := artifactOperationData(t, fixture, "request config artifact session resume"+selection)
			require.NotContains(t, again, "warnings")
		})
	}
}
