// Design: docs/architecture/core-design.md -- Ze folder discovery and program naming rules.
package programbundle

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/ze-software/ze/internal/core/env"
)

// EnvFolder overrides the Ze installation folder holding bundled external programs.
const EnvFolder = "ze.folder"

var _ = env.MustRegister(env.EnvEntry{
	Key:         EnvFolder,
	Type:        env.TypeString,
	Description: "Override the Ze installation folder holding bundled external programs",
	NoCLIFlag:   true,
})

var executablePathFn = os.Executable

// Folder returns the directory that holds the running Ze binary (resolved through
// symbolic links) or the explicit directory named by EnvFolder when set.
func Folder() (string, error) {
	if override := strings.TrimSpace(env.Get(EnvFolder)); override != "" {
		abs, err := filepath.Abs(filepath.Clean(override))
		if err != nil {
			return "", fmt.Errorf("resolve %s path %q: %w", EnvFolder, override, err)
		}
		return abs, nil
	}
	exe, err := executablePathFn()
	if err != nil {
		return "", fmt.Errorf("locate executable: %w", err)
	}
	resolved, err := filepath.EvalSymlinks(exe)
	if err != nil {
		return "", fmt.Errorf("resolve executable link %s: %w", exe, err)
	}
	return filepath.Dir(resolved), nil
}

// ValidateProgramName checks that a registered bundle name is a single safe path segment.
func ValidateProgramName(name string) error {
	if name == "" {
		return errors.New("program bundle name is empty")
	}
	for i := range len(name) {
		c := name[i]
		isLower := c >= 'a' && c <= 'z'
		isDigit := c >= '0' && c <= '9'
		isSep := c == '-' || c == '_'
		if i == 0 {
			if !isLower && !isDigit {
				return fmt.Errorf("invalid program bundle name %q", name)
			}
			continue
		}
		if !isLower && !isDigit && !isSep {
			return fmt.Errorf("invalid program bundle name %q", name)
		}
	}
	return nil
}

// ProgramDir returns the subdirectory <folder>/<name> for a validated program name.
func ProgramDir(folder, name string) (string, error) {
	if strings.TrimSpace(folder) == "" {
		return "", errors.New("program bundle folder is empty")
	}
	if err := ValidateProgramName(name); err != nil {
		return "", err
	}
	return filepath.Join(filepath.Clean(folder), name), nil
}
