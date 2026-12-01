// Design: docs/architecture/config/yang-config-design.md -- compiled YANG cache admission.

package yangglue

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/le/derived"
)

// CompilerCacheMarker identifies source trees with the lazy cache producer.
const CompilerCacheMarker = "internal/le/yang/glue/cache.go"

// EnsureBuildCache prepares the cache for a Go build that may be operated
// by an older le executable. On a miss, run the current checkout's source
// generator, then verify its result before returning to the compiler caller.
func EnsureBuildCache(ctx context.Context, root string) (DaemonYANGInputs, error) {
	inputs, refusal := CheckDaemonYANGInputs(root)
	if refusal == nil {
		return inputs, nil
	}
	_, err := os.Stat(filepath.Join(root, CompilerCacheMarker))
	if errors.Is(err, fs.ErrNotExist) {
		// Small in-process fixtures do not carry the standalone Go sources.
		return EnsureCompiled(root)
	}
	if err != nil {
		return DaemonYANGInputs{}, err
	}
	cmd := exec.CommandContext(ctx, "go", "run", "./internal/le/yang/glue/gen", "ensure")
	cmd.Dir = root
	cmd.Env = append(os.Environ(), "GOOS="+runtime.GOOS, "GOARCH="+runtime.GOARCH, "CGO_ENABLED=0")
	out, err := cmd.CombinedOutput()
	if err != nil {
		return DaemonYANGInputs{}, fmt.Errorf("prepare built-in YANG cache: %w: %s", err, strings.TrimSpace(string(out)))
	}
	inputs, refusal = CheckDaemonYANGInputs(root)
	if refusal != nil {
		return DaemonYANGInputs{}, refusal
	}
	return inputs, nil
}

// EnsureCompiled verifies the built-in YANG cache, regenerating it only when
// required. The lock covers verification, generation, and publication, so
// simultaneous builders share a successful generation. An invalid source
// stops before any previous output is altered.
func EnsureCompiled(root string) (DaemonYANGInputs, error) {
	var inputs DaemonYANGInputs
	err := derived.WithLock(root, func() error {
		verified, checkRefusal := CheckDaemonYANGInputs(root)
		if checkRefusal == nil {
			inputs = verified
			return nil
		}
		files, dirs, err := deriveCompiled(root)
		if err != nil {
			return err
		}
		if len(files) == 0 {
			_, err := os.Stat(filepath.Join(root, CompilerCacheMarker))
			if err == nil {
				return errors.New("no built-in YANG sources in the Ze checkout")
			}
			if !errors.Is(err, fs.ErrNotExist) {
				return err
			}
		}
		obsolete, err := obsoleteCacheFiles(root, files)
		if err != nil {
			return err
		}
		if _, err := publishCompiled(root, files, dirs, obsolete); err != nil {
			return err
		}
		if len(files) == 0 {
			return nil
		}
		inputs, checkRefusal = CheckDaemonYANGInputs(root)
		if checkRefusal != nil {
			return checkRefusal
		}
		return nil
	})
	return inputs, err
}

// obsoleteCacheFiles finds only compiler-owned artifacts. A working
// checkout may still have old generated files tracked during migration:
// let the native commit tool remove those. A git-less source archive has
// no tracked cache to protect.
func obsoleteCacheFiles(root string, files []glue) ([]string, error) {
	inventory, err := discoverSourceInventory(root)
	if err != nil {
		return nil, err
	}
	actual, err := compiledArtifacts(root, inventory)
	if err != nil {
		return nil, err
	}
	expected := compiledOutputPaths(root, files)
	extra := extraCompiledArtifacts(expected, actual)
	if err := checkFormerArtifacts(root, expected, extra); err != nil {
		return nil, err
	}
	if len(extra) == 0 {
		return nil, nil
	}
	if err := refuseTrackedArtifacts(root, extra); err != nil {
		return nil, err
	}
	for _, path := range extra {
		file := filepath.Join(root, filepath.FromSlash(path))
		info, err := os.Lstat(file)
		if err != nil {
			return nil, err
		}
		if !info.Mode().IsRegular() {
			return nil, fmt.Errorf("obsolete generated YANG output %s is not a regular file", path)
		}
	}
	return extra, nil
}

// checkFormerArtifacts catches an obsolete cache file that also lost the
// generator's header. The previous manifest names it, but a file with
// uncertain ownership must not be treated as either current Go or removable.
func checkFormerArtifacts(root string, expected, extra []string) error {
	prior, err := readCompiledManifest(root)
	// refuse-by-default: guards obsoleteCacheFiles -- a missing or malformed marker has no reliable former paths, and the caller still inspects the generated Go present on disk
	if err != nil {
		var readFailure *fs.PathError
		if errors.As(err, &readFailure) && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		return nil
	}
	for _, file := range extraCompiledArtifacts(expected, slices.Collect(maps.Keys(prior.Artifacts))) {
		if slices.Contains(extra, file) {
			continue
		}
		if !validCacheArtifactPath(file) {
			return fmt.Errorf("invalid compiled YANG artifact path %q in the previous manifest", file)
		}
		_, err := os.Lstat(filepath.Join(root, filepath.FromSlash(file)))
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		return fmt.Errorf("obsolete compiled YANG file %s no longer has its generated header", file)
	}
	return nil
}

func validCacheArtifactPath(file string) bool {
	if !strings.HasPrefix(file, "internal/") {
		return false
	}
	if path.Clean(file) != file {
		return false
	}
	if path.Base(file) != compiledFileName && path.Base(file) != registerFileName {
		return false
	}
	return true
}

func verifyGeneratedRegistration(root, file string) error {
	relative := relativeTo(root, file)
	if prior, err := readCompiledManifest(root); err == nil {
		if _, recorded := prior.Artifacts[relative]; recorded {
			// An ignored path previously emitted by this cache can be
			// repaired even when the bad edit erased its generated header.
			if err := refuseTrackedArtifacts(root, []string{relative}); err == nil {
				return nil
			}
		}
	}
	return fmt.Errorf("cannot overwrite non-generated file %s", relative)
}

func refuseTrackedArtifacts(root string, paths []string) error {
	if _, err := os.Lstat(filepath.Join(root, ".git")); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return err
	}
	args := append([]string{"--literal-pathspecs", "ls-files", "-z", "--"}, paths...)
	cmd := exec.Command("git", args...) //nolint:gosec,noctx // the pathspecs are generator-owned and literal
	cmd.Dir = root
	cmd.Env = slices.DeleteFunc(os.Environ(), func(entry string) bool {
		key, _, _ := strings.Cut(entry, "=")
		switch key {
		case "GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE", "GIT_COMMON_DIR":
			return true
		}
		return false
	})
	out, err := cmd.Output()
	if err != nil {
		return fmt.Errorf("check ownership of obsolete compiled YANG: %w", err)
	}
	if len(out) != 0 {
		tracked := strings.Split(strings.TrimSuffix(string(out), "\x00"), "\x00")
		return fmt.Errorf("obsolete generated YANG files are tracked: %s. Remove them through ./le commit", strings.Join(tracked, ", "))
	}
	return nil
}
