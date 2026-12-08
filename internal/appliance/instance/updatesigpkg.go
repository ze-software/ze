// Design: docs/architecture/appliance/gokrazy-build-pins.md -- bridging stdlib-only
// pkg/updatesig into the pinned gokrazy runtime without rewriting its upstream pins.
// Related: prepare.go, kernelpkg.go -- Prepare assembles the bridge module beside
// the prepared instance and injects its replace into every builddir module that
// references github.com/gokrazy/gokrazy.

package instance

import (
	"fmt"
	"go/version"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/mod/modfile"

	"github.com/ze-software/ze/internal/core/textbuf"
)

// UpdatesigModule is the reserved bridge module path through which the patched
// gokrazy runtime imports Ze's stdlib-only pkg/updatesig verifier.
//
// The path sits under .invalid (RFC 2606) so it never resolves over a network:
// a prepared build missing its replace fails at `go list` rather than fetching
// an external module.
const UpdatesigModule = "ze.invalid/updatesig"

const (
	updatesigPackageDir  = "updatesig"
	updatesigVersion     = "v0.0.0"
	updatesigGoVersion   = "1.27"
	gokrazyRuntimeModule = "github.com/gokrazy/gokrazy"
)

// resolveUpdatesigSource locates pkg/updatesig for a gokrazy build. It checks
// <repoRoot>/pkg/updatesig first; when an instance's builddir is symlinked from
// another checkout (as in symlinked test fixtures), it walks upward from the
// resolved builddir to find the enclosing repository's pkg/updatesig directory.
func resolveUpdatesigSource(repoRoot, srcInstance string) (string, error) {
	direct := filepath.Join(repoRoot, "pkg", "updatesig")
	if info, err := os.Stat(direct); err == nil {
		if info.IsDir() {
			return direct, nil
		}
	}
	srcBuildDir := filepath.Join(srcInstance, buildDirName)
	resolved, err := filepath.EvalSymlinks(srcBuildDir)
	if err == nil {
		dir := filepath.Dir(resolved)
		for {
			if isUnderTmp(dir, resolved) {
				break
			}
			candidate := filepath.Join(dir, "pkg", "updatesig")
			if info, statErr := os.Stat(candidate); statErr == nil {
				if info.IsDir() {
					return candidate, nil
				}
			}
			parent := filepath.Dir(dir)
			if parent == dir {
				break
			}
			dir = parent
		}
	}
	return "", fmt.Errorf("updatesig bridge: %s not found, so %s cannot be assembled for %s", direct, UpdatesigModule, gokrazyRuntimeModule)
}

// assembleUpdatesigPackage constructs the prepared ze.invalid/updatesig module
// in destination by writing a zero-dependency go.mod and hardlinking every
// regular non-test .go source file from srcDir.
//
// destination MUST NOT exist yet. Hardlinks keep sources regular without
// duplicating tracked files into the repository or symlinking across module roots.
func assembleUpdatesigPackage(srcDir, destination string) error {
	entries, err := os.ReadDir(srcDir)
	if err != nil {
		return fmt.Errorf("updatesig bridge: read %s: %w", srcDir, err)
	}

	var goFiles []string
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasSuffix(name, ".go") {
			continue
		}
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		if !entry.Type().IsRegular() {
			return fmt.Errorf("updatesig bridge: %s is not a regular file", filepath.Join(srcDir, name))
		}
		goFiles = append(goFiles, name)
	}
	if len(goFiles) == 0 {
		return fmt.Errorf("updatesig bridge: %s contains no non-test Go source files", srcDir)
	}

	if err := os.Mkdir(destination, 0o750); err != nil {
		return fmt.Errorf("updatesig bridge: create %s: %w", destination, err)
	}

	var tb textbuf.Buffer
	goMod := tb.Str("module ").Str(UpdatesigModule).Str("\n\ngo ").Str(updatesigGoVersion).Byte('\n').String()
	if err := writeFileAtomic(filepath.Join(destination, GoModName), []byte(goMod), 0o600); err != nil {
		return fmt.Errorf("updatesig bridge: write go.mod: %w", err)
	}

	for _, name := range goFiles {
		srcPath := filepath.Join(srcDir, name)
		dstPath := filepath.Join(destination, name)
		if err := os.Link(srcPath, dstPath); err != nil { //nolint:gosec // G122: links regular Go sources from checked-in pkg/updatesig into this build's private prepared dir
			return fmt.Errorf("updatesig bridge: link %s: %w", srcPath, err)
		}
	}
	return nil
}

// builddirNeedsUpdatesig reports whether any go.mod under buildDir references
// github.com/gokrazy/gokrazy (the patched runtime that imports UpdatesigModule).
func builddirNeedsUpdatesig(buildDir string) (bool, error) {
	needed := false
	err := filepath.WalkDir(buildDir, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			return nil
		}
		if entry.Name() != GoModName {
			return nil
		}
		data, readErr := os.ReadFile(path) //nolint:gosec // path derived from the prepared builddir
		if readErr != nil {
			return fmt.Errorf("updatesig bridge: read %s: %w", path, readErr)
		}
		f, parseErr := modfile.Parse(path, data, nil)
		if parseErr != nil {
			return fmt.Errorf("updatesig bridge: parse %s: %w", path, parseErr)
		}
		if referencesGokrazyRuntime(f) {
			needed = true
		}
		return nil
	})
	return needed, err
}

// replaceUpdatesig points UpdatesigModule at pkg inside every prepared builddir
// module that references github.com/gokrazy/gokrazy (either via require or
// replace). The tracked builddir modules are never touched, and
// bindVendoredModules remains scoped exclusively to github.com/ze-software/ze.
//
// Fails closed: if no builddir module references github.com/gokrazy/gokrazy,
// preparation returns an error rather than leaving gok to fail later on an
// unreplaced .invalid module path.
func replaceUpdatesig(buildDir, pkg string) error {
	updated := 0
	walkErr := filepath.WalkDir(buildDir, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			return nil
		}
		if entry.Name() != GoModName {
			return nil
		}
		data, readErr := os.ReadFile(path) //nolint:gosec // path derived from the prepared builddir
		if readErr != nil {
			return fmt.Errorf("updatesig bridge: read %s: %w", path, readErr)
		}
		f, parseErr := modfile.Parse(path, data, nil)
		if parseErr != nil {
			return fmt.Errorf("updatesig bridge: parse %s: %w", path, parseErr)
		}
		if !referencesGokrazyRuntime(f) {
			return nil
		}
		// Go reads a cached dependency's go.mod from GOMODCACHE/cache/download/.../@v/*.mod
		// (the unpatched upstream manifest), not the unpacked patched go.mod, so
		// the builddir module MUST require UpdatesigModule alongside replacing it.
		if err := ensureUpdatesigGoVersion(f); err != nil {
			return fmt.Errorf("updatesig bridge: set go %s in %s: %w", updatesigGoVersion, path, err)
		}
		if err := f.AddRequire(UpdatesigModule, updatesigVersion); err != nil {
			return fmt.Errorf("updatesig bridge: require %s in %s: %w", UpdatesigModule, path, err)
		}
		if err := f.AddReplace(UpdatesigModule, "", pkg, ""); err != nil {
			return fmt.Errorf("updatesig bridge: replace %s in %s: %w", UpdatesigModule, path, err)
		}
		f.Cleanup()
		out, fmtErr := f.Format()
		if fmtErr != nil {
			return fmt.Errorf("updatesig bridge: format %s: %w", path, fmtErr)
		}
		if err := writeFileAtomic(path, out, 0o600); err != nil {
			return fmt.Errorf("updatesig bridge: write %s: %w", path, err)
		}
		updated++
		return nil
	})
	if walkErr != nil {
		return walkErr
	}
	if updated == 0 {
		return fmt.Errorf("updatesig bridge: no builddir module under %s references %s", buildDir, gokrazyRuntimeModule)
	}
	return nil
}

// ensureUpdatesigGoVersion raises f's go directive to updatesigGoVersion when
// absent or older, so a prepared builddir module can require the assembled
// ze.invalid/updatesig bridge offline without mutating the tracked go.mod.
func ensureUpdatesigGoVersion(f *modfile.File) error {
	if f.Go == nil {
		return f.AddGoStmt(updatesigGoVersion)
	}
	if version.Compare("go"+f.Go.Version, "go"+updatesigGoVersion) < 0 {
		return f.AddGoStmt(updatesigGoVersion)
	}
	return nil
}

// referencesGokrazyRuntime reports whether f requires or replaces the pinned
// github.com/gokrazy/gokrazy runtime module.
func referencesGokrazyRuntime(f *modfile.File) bool {
	for _, r := range f.Require {
		if r.Mod.Path == gokrazyRuntimeModule {
			return true
		}
	}
	for _, r := range f.Replace {
		if r.Old.Path == gokrazyRuntimeModule {
			return true
		}
		if r.New.Path == gokrazyRuntimeModule {
			return true
		}
	}
	return false
}

// writeFileAtomic publishes data at path by writing a private staging file in
// the same directory and renaming it into place.
func writeFileAtomic(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	cleanupTmp := func() {
		_ = os.Remove(tmpPath)
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		cleanupTmp()
		return err
	}
	if err := tmp.Chmod(perm); err != nil {
		_ = tmp.Close()
		cleanupTmp()
		return err
	}
	if err := tmp.Close(); err != nil {
		cleanupTmp()
		return err
	}
	if err := os.Rename(tmpPath, path); err != nil {
		cleanupTmp()
		return err
	}
	return nil
}
