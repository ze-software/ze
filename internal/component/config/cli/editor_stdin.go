// Design: docs/guide/config-editor.md — loose-file, stored and stdin editing
package cli

import (
	"errors"
	"fmt"
	"os"

	editor "github.com/ze-software/ze/internal/component/cli"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/confirm"
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/core/cliio"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/resolve"
)

// refuseFileModeStoredConfig refuses `ze config edit -f` of a name the
// folder's store holds as a stored config (fileNamesStoredConfig, the rule
// shell rollback and offline set follow). File mode edits the file on disk and
// records its versions under its name, so its saves would land in the stored
// config's rollback history while the config `ze config cat` prints and bare
// `ze start` boots stays as it was. It runs before the create prompt and the
// editor, so the refusal needs no terminal. A folder with no store, and a
// loose file whose history alone the store keeps, pass. A store that does not
// open refuses with its own error, the one opening the editor would return.
func refuseFileModeStoredConfig(configPath string) error {
	folder, err := resolve.StorageFor(configPath)
	if errors.Is(err, storage.ErrNoStore) {
		// refuse-by-default: guards cmdEditWithStorage -- a folder with no store holds no stored config, so the name can only be the loose file
		return nil
	}
	if err != nil {
		return err
	}
	defer folder.Close() //nolint:errcheck // The check only reads; the editor reopens the store.
	stored, err := fileNamesStoredConfig(folder, configPath)
	if err != nil {
		return err
	}
	if stored {
		return opererr.New(
			"ze config edit -f: "+configPath+" is a stored config, not a loose file",
			"-f edits the file on disk and would record it in the stored config's history, while the config ze start boots stays unchanged",
			"ze config edit "+configPath)
	}
	return nil
}

// openEditableConfig opens configPath as the explicit file it names, which is
// what `ze config edit -f` edits once refuseFileModeStoredConfig let the name
// through: a store in its folder only records the file's history. It
// resolves persistence only after the caller parsed its
// file. A missing store does not create one; a busy or invalid store refuses
// the write. The caller MUST close the returned editor to release offline
// ownership.
func openEditableConfig(store storage.Storage, configPath string) (*editor.Editor, error) {
	if cliio.IsStdin(configPath) {
		return openStdinConfig(configPath)
	}
	if store != nil {
		return editor.NewEditorWithStorage(store, configPath)
	}
	store, err := resolve.StorageFor(configPath)
	if errors.Is(err, storage.ErrNoStore) {
		return openLooseConfig(nil, configPath)
	}
	if err != nil {
		return nil, err
	}
	return openLooseConfig(store, configPath)
}

// openOfflineConfig opens the config the offline read-modify verbs (`ze config
// set`, `deactivate`, `activate`) change. A config the folder's store holds
// (fileNamesStoredConfig, the rule shell rollback follows) is the one `ze
// config cat` prints and bare `ze start` boots, so it is edited from its
// active version and saved as a new one (publishStoredEdit); a same-named file
// in the folder is left as it is. Any other name is a loose file and opens as
// openEditableConfig opens it. A supplied store (--backup) and stdin keep
// openEditableConfig's route, and a store a daemon owns refuses as it does
// there. The caller MUST close the returned editor to release offline
// ownership.
func openOfflineConfig(store storage.Storage, configPath string) (*editor.Editor, error) {
	if store != nil {
		return openEditableConfig(store, configPath)
	}
	if cliio.IsStdin(configPath) {
		return openStdinConfig(configPath)
	}
	folder, err := resolve.StorageFor(configPath)
	if errors.Is(err, storage.ErrNoStore) {
		return openLooseConfig(nil, configPath)
	}
	if err != nil {
		return nil, err
	}
	stored, err := fileNamesStoredConfig(folder, configPath)
	if err != nil {
		folder.Close() //nolint:errcheck // Returning the store read error.
		return nil, err
	}
	if stored {
		return openStoredConfig(folder, configPath)
	}
	return openLooseConfig(folder, configPath)
}

// openStdinConfig is the pipeline stage: the config is read from stdin and
// the saved result goes to stdout.
func openStdinConfig(configPath string) (*editor.Editor, error) {
	data, err := cliio.ReadFile(configPath)
	if err != nil {
		return nil, err
	}
	ed, err := editor.NewEditorFromContent(data, configPath)
	if err != nil {
		return nil, err
	}
	sink, err := cliio.Create(configPath)
	if err != nil {
		return nil, err
	}
	ed.SetStdoutSink(sink)
	return ed, nil
}

// openStoredConfig opens the stored config configPath names in store, which
// the returned editor then owns. Its Save publishes through publishStoredEdit.
func openStoredConfig(store storage.Storage, configPath string) (*editor.Editor, error) {
	name, err := storage.StoredConfigName(store, configPath)
	if err != nil {
		store.Close() //nolint:errcheck // Returning the name error.
		return nil, err
	}
	ed, err := editor.NewEditorWithStorage(store, name)
	if err != nil {
		store.Close() //nolint:errcheck // Returning the source read error.
		return nil, err
	}
	ed.OwnStore()
	// The stored config is the one bare `ze start` boots from this folder's
	// store: the local launch context a loose file is validated in too.
	ed.SetValidationContext(config.LocalFileValidationContext())
	ed.SetCommitWriter(publishStoredEdit(store, configPath, name))
	return ed, nil
}

// publishStoredEdit is the commit writer of an offline edit of a stored
// config: the edited config becomes a new active version and the previous
// active version its rollback, through storage.RestoreConfig, the versioned
// publication import's replace and shell rollback share. The caller holds the
// store's owner lock, so no daemon runs; a window record found here was left
// by a daemon that stopped during a confirmed commit, whose next start would
// revert this edit, so the edit is refused with that window's refusal
// (confirm.WriteOutsideRecorded), which names `ze start <configPath>`.
func publishStoredEdit(store storage.Storage, configPath, name string) func(expected, content []byte) error {
	return func(_, content []byte) error {
		return confirm.WriteOutsideRecorded(store, configPath, func() error {
			_, err := storage.RestoreConfig(store, name, content)
			return err
		})
	}
}

// openLooseConfig opens configPath as a loose file. A non-nil store records
// the file's history, and the returned editor owns it.
func openLooseConfig(store storage.Storage, configPath string) (*editor.Editor, error) {
	ed, err := editor.NewLooseFileEditor(store, configPath)
	if err != nil {
		if store != nil {
			store.Close() //nolint:errcheck // Returning the source read error.
		}
		return nil, err
	}
	if store != nil {
		ed.OwnStore()
	}
	return ed, nil
}

func noticeUnrecordedVersion(ed *editor.Editor, configPath string) {
	if cliio.IsStdin(configPath) {
		return
	}
	if !ed.HasHistory() {
		fmt.Fprintf(os.Stderr, "notice: no version recorded: %s has no store; run ze init\n", resolve.StoreDir(configPath))
	}
}
