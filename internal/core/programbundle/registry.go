// Design: docs/architecture/core-design.md -- self-contained program bundle registry.
package programbundle

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sync"
)

var (
	// ErrUnregistered indicates a lookup for a program name that was never registered.
	ErrUnregistered = errors.New("program bundle is not registered")
	// ErrNotFound indicates no bundle manifest exists in the Ze folder for a registered program.
	ErrNotFound = errors.New("program bundle not found in Ze folder")
)

// ProgramSpec describes an external bundled program registered by its owning component.
type ProgramSpec struct {
	Name string
}

// FoundBundle holds the resolved directory and parsed manifest for a discovered bundle.
type FoundBundle struct {
	Name     string
	Dir      string
	Manifest *Manifest
}

var (
	registryMu sync.RWMutex
	registered = map[string]ProgramSpec{}
)

// Register records spec so the folder scanner can resolve its bundle.
func Register(spec ProgramSpec) error {
	if err := ValidateProgramName(spec.Name); err != nil {
		return err
	}
	registryMu.Lock()
	defer registryMu.Unlock()
	if _, exists := registered[spec.Name]; exists {
		return fmt.Errorf("program bundle %q already registered", spec.Name)
	}
	registered[spec.Name] = spec
	return nil
}

// MustRegister registers spec and panics if registration fails.
func MustRegister(spec ProgramSpec) {
	if err := Register(spec); err != nil {
		panic("BUG: programbundle: " + err.Error())
	}
}

// IsRegistered reports whether name is in the program registry.
func IsRegistered(name string) bool {
	registryMu.RLock()
	defer registryMu.RUnlock()
	_, ok := registered[name]
	return ok
}

// Registered returns the sorted list of registered program names.
func Registered() []string {
	registryMu.RLock()
	defer registryMu.RUnlock()
	names := make([]string, 0, len(registered))
	for name := range registered {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

func unregisterForTest(name string) {
	registryMu.Lock()
	defer registryMu.Unlock()
	delete(registered, name)
}

// Find locates the bundle directory and manifest for registered program name
// inside Folder().
func Find(name string) (*FoundBundle, error) {
	folder, err := Folder()
	if err != nil {
		return nil, err
	}
	return FindIn(folder, name)
}

// FindIn locates the bundle directory and manifest for registered program name
// under folder, checking <folder>/<name>/runtime first (server layout) and then
// <folder>/<name> (placed/appliance layout).
func FindIn(folder, name string) (*FoundBundle, error) {
	if !IsRegistered(name) {
		return nil, fmt.Errorf("%w: %s", ErrUnregistered, name)
	}
	progDir, err := ProgramDir(folder, name)
	if err != nil {
		return nil, err
	}
	candidates := []string{
		filepath.Join(progDir, RuntimeSubdir),
		progDir,
	}
	for _, candidate := range candidates {
		manifestPath := filepath.Join(candidate, ManifestFileName)
		data, err := os.ReadFile(manifestPath) //nolint:gosec // G304: manifest path inside validated Ze folder program subdir.
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			return nil, fmt.Errorf("read %s: %w", manifestPath, err)
		}
		manifest, err := ParseManifest(data)
		if err != nil {
			return nil, fmt.Errorf("parse %s: %w", manifestPath, err)
		}
		if manifest.Name != name {
			return nil, fmt.Errorf("%s belongs to program %q, want %q", manifestPath, manifest.Name, name)
		}
		return &FoundBundle{
			Name:     name,
			Dir:      candidate,
			Manifest: manifest,
		}, nil
	}
	return nil, fmt.Errorf("%w: %s in %s", ErrNotFound, name, progDir)
}
