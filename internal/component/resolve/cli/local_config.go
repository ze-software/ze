// Design: docs/architecture/resolve.md -- the search for the client's own ze.conf
// Related: offline_dns.go -- ResolveOfflineNameServers, which reads the DNS servers from it

package cli

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	configstorage "github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/paths"
	internalresolve "github.com/ze-software/ze/internal/core/resolve"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// ErrNoLocalConfig says that this machine has no ze.conf in any place that the
// search looks at. A file that ze.config.file names and that does not exist
// counts as none too.
var ErrNoLocalConfig = errors.New("this machine has no ze.conf")

// LocalConfig is the ze.conf of the machine that a ze command runs on.
type LocalConfig struct {
	// Path names the configuration for an operator. For one that the store
	// holds, it is the name in the folder of the store.
	Path string
	Data []byte
	// Stored says that the store holds it, so there is no file at Path.
	Stored bool
}

// LocalConfigError says that a ze.conf is there, or can be there, and could not
// be read. Path is the file, or the folder of the store, that refused.
type LocalConfigError struct {
	Path  string
	Cause error
	// Stored says that the store refused, and not a file.
	Stored bool
	// Named says that the operator chose the place, with ze.config.file or
	// ze.config.dir. Otherwise it is the folder that every ze on this machine uses,
	// which on a router is the router's own.
	Named bool
}

// OtherAccount reports that this account has no right to read the place. It is false
// for a store of this account whose mode is wrong, which the account can repair.
func (e *LocalConfigError) OtherAccount() bool {
	if errors.Is(e.Cause, syscall.EACCES) {
		return true
	}
	if errors.Is(e.Cause, syscall.EPERM) {
		return true
	}
	return errors.Is(e.Cause, configstorage.ErrOtherOwner)
}

// Error names the path and the cause.
func (e *LocalConfigError) Error() string {
	var tb textbuf.Buffer
	return tb.Str("cannot read ").Str(e.Path).Str(": ").Err(e.Cause).String()
}

// Unwrap answers the cause.
func (e *LocalConfigError) Unwrap() error { return e.Cause }

// ReadLocalConfig finds and reads the ze.conf that a ze command on this machine
// uses for its own settings, in this order: the file of --config-file or
// ze.config.file, the configuration in store when the caller holds one open, the
// configuration in the store of the configuration folder, then ze.conf in that
// folder.
//
// The error is ErrNoLocalConfig when there is none, and a *LocalConfigError when
// a place could not be read and no later place held a configuration. It names
// the first place that failed.
func ReadLocalConfig(store configstorage.Storage) (LocalConfig, error) {
	if explicit := strings.TrimSpace(paths.DefaultConfigFile()); explicit != "" {
		return readExplicitConfig(explicit, store)
	}

	search := localConfigSearch{named: env.Get("ze.config.dir") != ""}
	dir := internalresolve.StoreDir("")
	if store != nil {
		if local, found := search.defaultFromStore(store, dir); found {
			return local, nil
		}
	}
	if dir == "" {
		return LocalConfig{}, search.outcome()
	}
	if store == nil {
		if local, found := search.defaultFromFolderStore(dir); found {
			return local, nil
		}
	}
	if local, found := search.file(dir, internalresolve.DefaultConfigName); found {
		return local, nil
	}
	return LocalConfig{}, search.outcome()
}

// readExplicitConfig reads the configuration that the operator named: the file,
// then the same name in store, then in the store of the file's folder.
func readExplicitConfig(explicit string, store configstorage.Storage) (LocalConfig, error) {
	resolved, err := internalresolve.DefaultConfig(nil)
	if err != nil {
		return LocalConfig{}, &LocalConfigError{Path: explicit, Cause: err, Named: true}
	}
	if resolved == "" {
		return LocalConfig{}, ErrNoLocalConfig
	}
	dir, name := filepath.Dir(resolved), filepath.Base(resolved)

	search := localConfigSearch{named: true}
	if local, found := search.file(dir, name); found {
		return local, nil
	}
	if store != nil {
		if local, found := search.fromStore(store, dir, name); found {
			return local, nil
		}
	}
	folderStore, err := configstorage.OpenReadOnly(dir, dir)
	if err != nil {
		search.noteStore(dir, err)
		return LocalConfig{}, search.outcome()
	}
	defer func() { _ = folderStore.Close() }() //nolint:errcheck // a read-only store holds nothing to lose
	if local, found := search.fromStore(folderStore, dir, name); found {
		return local, nil
	}
	return LocalConfig{}, search.outcome()
}

// localConfigSearch remembers the first place that could not be read, while the
// search goes on to the next one.
type localConfigSearch struct {
	named   bool // LocalConfigError.Named of each failure
	failure *LocalConfigError
}

// noteFile records why the file at path gave nothing.
func (s *localConfigSearch) noteFile(path string, err error) {
	s.note(LocalConfigError{Path: path, Cause: err})
}

// noteStore records why the store gave nothing at path.
func (s *localConfigSearch) noteStore(path string, err error) {
	s.note(LocalConfigError{Path: path, Cause: err, Stored: true})
}

// note keeps the first failure. An absent file or store is none.
func (s *localConfigSearch) note(failure LocalConfigError) {
	if errors.Is(failure.Cause, fs.ErrNotExist) {
		return
	}
	if errors.Is(failure.Cause, configstorage.ErrNoStore) {
		return
	}
	if s.failure == nil {
		failure.Named = s.named
		s.failure = &failure
	}
}

// outcome is the answer of a search that found no configuration.
func (s *localConfigSearch) outcome() error {
	if s.failure != nil {
		return s.failure
	}
	return ErrNoLocalConfig
}

// file reads name in dir. An empty file holds no setting, so the search goes on.
func (s *localConfigSearch) file(dir, name string) (LocalConfig, bool) {
	path := filepath.Join(dir, name)
	root, err := os.OpenRoot(dir)
	// refuse-by-default: guards ReadLocalConfig -- note keeps the reason, and outcome answers it when no place holds a configuration
	if err != nil {
		s.noteFile(path, err)
		return LocalConfig{}, false
	}
	defer func() { _ = root.Close() }() //nolint:errcheck // opened for reading only
	data, err := root.ReadFile(name)
	// refuse-by-default: guards ReadLocalConfig -- note keeps the reason, and outcome answers it when no place holds a configuration
	if err != nil {
		s.noteFile(path, err)
		return LocalConfig{}, false
	}
	return LocalConfig{Path: path, Data: data}, len(data) > 0
}

func (s *localConfigSearch) fromStore(store configstorage.Storage, dir, name string) (LocalConfig, bool) {
	path := filepath.Join(dir, name)
	data, err := store.ReadFile(name)
	// refuse-by-default: guards ReadLocalConfig -- note keeps the reason, and outcome answers it when no place holds a configuration
	if err != nil {
		s.noteStore(path, err)
		return LocalConfig{}, false
	}
	return LocalConfig{Path: path, Data: data, Stored: true}, len(data) > 0
}

// defaultFromStore reads the configuration that store names as the one of this
// machine.
func (s *localConfigSearch) defaultFromStore(store configstorage.Storage, dir string) (LocalConfig, bool) {
	name, err := internalresolve.DefaultConfig(store)
	// refuse-by-default: guards ReadLocalConfig -- note keeps the reason, and outcome answers it when no place holds a configuration
	if err != nil {
		s.noteStore(dir, err)
		return LocalConfig{}, false
	}
	if name == "" {
		return LocalConfig{}, false
	}
	return s.fromStore(store, dir, name)
}

func (s *localConfigSearch) defaultFromFolderStore(dir string) (LocalConfig, bool) {
	store, err := configstorage.OpenReadOnly(dir, dir)
	// refuse-by-default: guards ReadLocalConfig -- note keeps the reason, and outcome answers it when no place holds a configuration
	if err != nil {
		s.noteStore(dir, err)
		return LocalConfig{}, false
	}
	defer func() { _ = store.Close() }() //nolint:errcheck // a read-only store holds nothing to lose
	return s.defaultFromStore(store, dir)
}
