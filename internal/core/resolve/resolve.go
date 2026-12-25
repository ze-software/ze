// Design: docs/features/ai-first.md — shared storage and config resolution

package resolve

import (
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"strings"

	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/paths"
	"github.com/ze-software/ze/pkg/zefs"
)

// DefaultConfigName is the config filename a store with no usable instance
// name answers with. It is derived from the storage package's constant, which
// the name rule (storage.InstanceConfigName) owns, so the two cannot differ.
const DefaultConfigName = storage.DefaultConfigName

// StoreDir resolves the live store's config folder. A supplied config path
// outranks the environment; stdin has no folder and uses the same resolution
// as a bare start.
func StoreDir(configPath string) string {
	if configPath != "" {
		if configPath != "-" {
			return filepath.Dir(configPath)
		}
	}
	if dir := env.Get("ze.config.dir"); dir != "" {
		return dir
	}
	return paths.DefaultConfigDir()
}

// StorageFor opens the one writable live store for this configuration.
// The caller MUST close the returned handle when its ownership ends.
func StorageFor(configPath string) (storage.Storage, error) {
	return storage.Open(StoreDir(configPath))
}

// DefaultConfig returns the default configuration path or filename in
// precedence order:
//  1. ze.config.file / --config-file (absolute paths used as written; relative
//     paths resolved inside StoreDir("") / paths.DefaultConfigDir()).
//  2. meta/instance/name from store (validated by storage.InstanceConfigName).
//  3. "ze.conf" when no store is given, the key is absent or blank, or the
//     stored name is not a valid file stem.
//
// A store read that fails for any reason other than fs.ErrNotExist (a CRC
// mismatch, an I/O error) is returned as an error: answering "ze.conf" for it
// would silently serve the default config on a device whose own name could not
// be read.
func DefaultConfig(store storage.Storage) (string, error) {
	if file := strings.TrimSpace(paths.DefaultConfigFile()); file != "" {
		if filepath.IsAbs(file) {
			return filepath.Clean(file), nil
		}
		if dir := StoreDir(""); dir != "" {
			return filepath.Join(dir, file), nil
		}
		return filepath.Clean(file), nil
	}
	if store == nil {
		return DefaultConfigName, nil
	}
	data, err := store.ReadFile(zefs.KeyInstanceName.Pattern)
	if errors.Is(err, fs.ErrNotExist) {
		return DefaultConfigName, nil
	}
	if err != nil {
		return "", fmt.Errorf("cannot read the instance name (%s), so the config to use is unknown; "+
			"check the store with `ze doctor` or set it with `ze init`: %w", zefs.KeyInstanceName.Pattern, err)
	}
	return storage.InstanceConfigName(data), nil
}
