// Design: docs/contributing/patching-the-standard-library.md -- the layout of a patched GOROOT
// Overview: stdpatch.go -- the generator and the activation
// Related: carried.go -- the check that answers a patched GOROOT with no tree
// RFC: standards/rfc/short/rfc5216.md

package gen

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
)

// embedTargets is every GOOS/GOARCH one tree serves. EmbedFiles follows build
// constraints, and one tree serves every target and both cgo settings (a
// guest route cross-compiles under the host tree), so the copied embed set is
// the union over this list and CGO_ENABLED 0 and 1.
var embedTargets = [...]string{"linux/amd64", "linux/arm64", "darwin/arm64", "freebsd/amd64", "windows/amd64"}

// builder builds one tree. Every field is data a test can set.
type builder struct {
	// cache holds one key directory per tree, and the temporary directories
	// a build writes before its rename.
	cache string
	// toolchain is the real toolchain the tree mirrors.
	toolchain Toolchain
	// patches is the set applied, in order.
	patches []Patch
	// layout is layoutVersion outside tests.
	layout string
}

// treeDirMode is the mode of every directory of a tree, its key directory
// included. A tree is a copy of a world-readable GOROOT, and a process of
// another user than the one that built it must reach it at its key (build).
const treeDirMode = 0o755 //nolint:gosec // a GOROOT is world-readable, and another user's child must reach the tree

// StagingPrefix starts the name of every directory a build writes before its
// rename, so nothing that judges finished trees mistakes one for a tree.
// `le scratch clean` reads it to remove the staging directories a killed
// build left behind.
const StagingPrefix = "tmp-"

// build answers the tree, building it when its key directory is absent. A
// toolchain whose own GOROOT already carries every patch is its own answer,
// and nothing is staged for it (carriesPatches).
//
// RFC 5216 Section 2.1.1: "If the peer's sessionId is null or unrecognized by
// the server, the server MUST choose the sessionId to establish a new
// session." This is the function that applies the patch making crypto/tls
// choose it (docs/contributing/patching-the-standard-library.md).
func (b builder) build() (string, error) {
	// Step 1a: a toolchain nobody reviewed the patch against refuses first.
	if err := CheckStamps(b.patches, b.toolchain.Version); err != nil {
		return "", err
	}
	targets, err := b.targetFiles()
	if err != nil {
		return "", err
	}
	carried, err := b.carriesPatches(targets)
	if err != nil {
		return "", err
	}
	if carried {
		return b.toolchain.GOROOT, nil
	}
	final := filepath.Join(b.cache, b.key(targets))
	tree := filepath.Join(final, "goroot")
	// A dead tree at this build's own key is absent: the step below then
	// builds the key again rather than answering links into nothing.
	if err := dropDeadTree(final); err != nil {
		return "", err
	}
	if _, err := os.Lstat(tree); err == nil {
		return tree, nil
	}

	staging, err := os.MkdirTemp(b.cache, StagingPrefix)
	if err != nil {
		return "", fmt.Errorf("stdpatch: %w", err)
	}
	renamed := false
	defer func() {
		if !renamed {
			_ = os.RemoveAll(staging) //nolint:errcheck // the build already failed; its error is the one returned
		}
	}()
	// MkdirTemp makes the directory 0700, and the rename below turns it into
	// the key directory. Every user must be able to enter it: a child that
	// runs as another user, such as the uid 1000 `le test fixture` a
	// capability-holding ze forks under a root-built QEMU guest tree, would
	// otherwise read the tree as absent and rebuild it on every launch.
	if err := os.Chmod(staging, treeDirMode); err != nil { //nolint:gosec // Our MkdirTemp directory becomes the GOROOT key; 0755 lets other-user children traverse it without write access.
		return "", fmt.Errorf("stdpatch: %w", err)
	}

	// The patch applies first, over copies of its targets, so a refusal costs
	// no `go list`; the embedded files are copied in after it.
	copies := make(map[string]bool, len(targets))
	for path := range targets {
		copies[path] = true
	}
	staged := filepath.Join(staging, "goroot")
	if err := populate(staged, b.toolchain.GOROOT, copies); err != nil {
		return "", err
	}
	for _, patch := range b.patches {
		if err := apply(staging, staged, patch, b.toolchain); err != nil {
			return "", err
		}
	}
	embedded, err := embedSet(b.toolchain)
	if err != nil {
		return "", err
	}
	if err := copyEmbedded(staged, b.toolchain.GOROOT, embedded); err != nil {
		return "", err
	}
	if err := sameStdlib(b.toolchain, staged, staging); err != nil {
		return "", err
	}

	if err := os.Rename(staging, final); err != nil {
		if !errors.Is(err, fs.ErrExist) {
			return "", fmt.Errorf("stdpatch: %w", err)
		}
		// Another build won the race for this key: answer its tree.
		if _, statErr := os.Stat(filepath.Join(tree, "VERSION")); statErr != nil {
			return "", fmt.Errorf("stdpatch: a concurrent build left %s without a usable VERSION: %w", tree, statErr)
		}
		return tree, nil
	}
	renamed = true
	return tree, nil
}

// dropDeadTree removes the tree at dir, the build's own key, when its links
// no longer resolve on this machine. The key holds the real GOROOT's path, so
// a tree at this key whose GOROOT is gone (a toolchain the package manager
// replaced in place) is never answered and only its removal frees the key.
// A tree at any OTHER key is never judged, let alone removed: "dead" is this
// machine's view, and cache/ can be shared with another machine whose GOROOT
// those links do name. A QEMU guest that judged every key deleted the host's
// live tree over 9p, because the host's /opt/homebrew links name nothing in
// the guest (2026-10-15). Such a tree is only ignored, because no build here
// derives its key. A staging directory is never a key, so it is never judged.
func dropDeadTree(dir string) error {
	if !DeadTree(filepath.Join(dir, "goroot")) {
		return nil
	}
	if err := os.RemoveAll(dir); err != nil {
		return fmt.Errorf("stdpatch: remove the tree %s, whose links name a GOROOT this machine does not hold, then run the command again: %w", dir, err)
	}
	return nil
}

// DeadTree answers whether tree holds a toolchain link that names nothing:
// its VERSION link, or its src/go.mod link. VERSION is a top-level entry, so it
// is a link in every tree (populate), and the losing side of a build race reads
// it too (build). src/go.mod is the link that makes goroot/src a module of its
// own; once it dangles, `go list ./...` from a checkout whose cache/ holds the
// tree walks into goroot/src as packages of the main module
// (plan/journal/gate-verdict-depends-on-the-machine.md, 2026-10-21). Both name
// the one real GOROOT, so either one dangling means no build can use the tree.
// A tree with neither entry is not one this rule can judge, so it stays.
// `le scratch clean` reads it to drop such a tree at any key.
func DeadTree(tree string) bool {
	for _, link := range []string{"VERSION", filepath.Join("src", "go.mod")} {
		if danglingLink(filepath.Join(tree, link)) {
			return true
		}
	}
	return false
}

// danglingLink answers whether path exists as an entry and what it names
// does not.
func danglingLink(path string) bool {
	if _, err := os.Lstat(path); err != nil {
		return false
	}
	_, err := os.Stat(path)
	return errors.Is(err, fs.ErrNotExist)
}

// targetFiles answers each GOROOT file a patch changes, with its bytes.
func (b builder) targetFiles() (map[string][]byte, error) {
	targets := make(map[string][]byte)
	for _, patch := range b.patches {
		for _, path := range patchTargets(patch.Body) {
			body, err := os.ReadFile(filepath.Join(b.toolchain.GOROOT, filepath.FromSlash(path)))
			if err != nil {
				return nil, fmt.Errorf("stdpatch: %s changes %s, which the %s GOROOT %s does not hold: %w\n%s",
					patch.Path, path, b.toolchain.Version, b.toolchain.GOROOT, err, reviewStep(patch, b.toolchain.Version))
			}
			targets[path] = body
		}
	}
	return targets, nil
}

// key answers the tree's directory name: a SHA-256 over the layout, the
// version, the real GOROOT path, every patch and every target file. The path
// is in the key because every link in the tree names an absolute path into
// that GOROOT, and cache/ is shared by every checkout.
func (b builder) key(targets map[string][]byte) string {
	sum := sha256.New()
	field := func(value []byte) {
		var length [8]byte
		size := uint64(len(value))
		for i := range length {
			length[i] = byte(size >> (8 * i))
		}
		sum.Write(length[:])
		sum.Write(value)
	}
	field([]byte(b.layout))
	field([]byte(b.toolchain.Version))
	field([]byte(b.toolchain.GOROOT))
	for _, patch := range b.patches {
		field([]byte(patch.Path))
		field(patch.Body)
	}
	paths := make([]string, 0, len(targets))
	for path := range targets {
		paths = append(paths, path)
	}
	slices.Sort(paths)
	for _, path := range paths {
		field([]byte(path))
		field(targets[path])
	}
	return hex.EncodeToString(sum.Sum(nil))
}

// populate writes the link tree at target for the real GOROOT source: every
// top-level entry but src is a link, every directory under src is a REAL
// directory, and every file a link unless copies names it. Directories are
// never linked, because the go command's `...` walk ignores a linked
// directory; an embedded file is a copy, because the go command refuses to
// embed a link ("cannot embed irregular file").
func populate(target, source string, copies map[string]bool) error {
	if err := os.Mkdir(target, treeDirMode); err != nil { //nolint:gosec // The GOROOT under our staging directory must be traversable at 0755 by other-user children, owner-writable only.
		return fmt.Errorf("stdpatch: %w", err)
	}
	entries, err := os.ReadDir(source)
	if err != nil {
		return fmt.Errorf("stdpatch: %w", err)
	}
	for _, entry := range entries {
		if entry.Name() == "src" {
			continue
		}
		if err := os.Symlink(filepath.Join(source, entry.Name()), filepath.Join(target, entry.Name())); err != nil {
			return fmt.Errorf("stdpatch: %w", err)
		}
	}
	// The walk is bounded by the toolchain's own source tree.
	return filepath.WalkDir(filepath.Join(source, "src"), func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(source, path)
		if err != nil {
			return err
		}
		link := filepath.Join(target, rel)
		if entry.IsDir() {
			return os.Mkdir(link, treeDirMode) //nolint:gosec // Directories mirrored from the real GOROOT into our staging tree need 0755 traversal by other-user children, not write access.
		}
		if entry.Type().IsRegular() && copies[filepath.ToSlash(rel)] {
			return copyFile(link, path)
		}
		return os.Symlink(path, link) //nolint:gosec // the walk reads the toolchain's own GOROOT and writes only the staging tree it created
	})
}

// copyEmbedded replaces the link of every embedded file with a copy. A file
// the patch already made real stays as the patch left it.
func copyEmbedded(staged, source string, embedded map[string]bool) error {
	paths := make([]string, 0, len(embedded))
	for path := range embedded {
		paths = append(paths, path)
	}
	slices.Sort(paths)
	for _, path := range paths {
		link := filepath.Join(staged, filepath.FromSlash(path))
		info, err := os.Lstat(link)
		if err != nil {
			return fmt.Errorf("stdpatch: an embedded file is missing from the tree: %w", err)
		}
		if info.Mode()&fs.ModeSymlink == 0 {
			continue
		}
		if err := os.Remove(link); err != nil {
			return fmt.Errorf("stdpatch: %w", err)
		}
		if err := copyFile(link, filepath.Join(source, filepath.FromSlash(path))); err != nil {
			return fmt.Errorf("stdpatch: %w", err)
		}
	}
	return nil
}

// copyFile writes a regular copy of source at target.
func copyFile(target, source string) error {
	in, err := os.Open(source) //nolint:gosec // the source is a file of the toolchain's own GOROOT
	if err != nil {
		return err
	}
	defer in.Close() //nolint:errcheck // read-only; a close error loses nothing

	out, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644) //nolint:gosec // a GOROOT file is world-readable
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close() //nolint:errcheck // the copy error is the one returned
		return err
	}
	return out.Close()
}

// apply runs `git apply` for one patch inside the staged tree. The ceiling
// stops git at the staging directory, so it never finds the ze repository
// and applies the paths relative to the tree. git has no fuzz: a changed
// context line refuses. A git that never ran says nothing about the patch, so
// that error asks for git and never for a review.
func apply(staging, staged string, patch Patch, toolchain Toolchain) error {
	cmd := exec.CommandContext(context.Background(), "git", "apply", "-")
	cmd.Dir = staged
	cmd.Stdin = bytes.NewReader(patch.Body)
	cmd.Env = append(without(os.Environ(), "GIT_CEILING_DIRECTORIES", "GIT_DIR", "GIT_WORK_TREE"), "GIT_CEILING_DIRECTORIES="+staging)
	out, err := cmd.CombinedOutput()
	var refused *exec.ExitError
	if err != nil && !errors.As(err, &refused) {
		return fmt.Errorf("stdpatch: git could not be run, so %s was not applied to the %s standard library at %s: %w\n"+
			"install git, or put its directory on PATH, then run: %s", patch.Path, toolchain.Version, toolchain.GOROOT, err, repairCommand)
	}
	if err != nil {
		return fmt.Errorf("stdpatch: %s does not apply to the %s standard library at %s.\ngit apply said: %s\n%s",
			patch.Path, toolchain.Version, toolchain.GOROOT, strings.TrimSpace(string(out)), reviewStep(patch, toolchain.Version))
	}
	return nil
}

// listedPackage is the part of `go list -json` the generator reads.
type listedPackage struct {
	ImportPath string
	Dir        string
	EmbedFiles []string
	Error      *struct{ Err string }
}

// listStdlib answers `go list -e std cmd` under goroot, keyed by import path.
func listStdlib(goroot, dir string, extra ...string) (map[string]listedPackage, error) {
	cmd := exec.CommandContext(context.Background(), filepath.Join(goroot, "bin", "go"), "list", "-e", "-json=ImportPath,Dir,EmbedFiles,Error", "std", "cmd") //nolint:gosec // goroot is the real toolchain or the tree built from it
	cmd.Dir = dir
	environment := without(os.Environ(), "GOROOT", "GOTOOLCHAIN", "GOFLAGS", "GOWORK", "GOOS", "GOARCH", "CGO_ENABLED")
	environment = append(environment, "GOROOT="+goroot, "GOTOOLCHAIN=local", "GOFLAGS=", "GOWORK=off")
	environment = append(environment, extra...)
	cmd.Env = environment
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("stdpatch: `go list std cmd` under %s %v: %w%s", goroot, extra, err, stderrOf(err))
	}
	listed := make(map[string]listedPackage)
	decoder := json.NewDecoder(bytes.NewReader(out))
	for decoder.More() {
		var pkg listedPackage
		if err := decoder.Decode(&pkg); err != nil {
			return nil, fmt.Errorf("stdpatch: reading `go list` under %s: %w", goroot, err)
		}
		listed[pkg.ImportPath] = pkg
	}
	if len(listed) == 0 {
		return nil, fmt.Errorf("stdpatch: `go list std cmd` under %s %v returned no packages, so the standard library cannot be checked; repair that toolchain's go executable and rerun ./le go stdpatch goroot", goroot, extra)
	}
	return listed, nil
}

// embedSet answers every GOROOT-relative file a package of std or cmd embeds,
// over every target of embedTargets and both cgo settings.
func embedSet(toolchain Toolchain) (map[string]bool, error) {
	copies := make(map[string]bool)
	for _, target := range embedTargets {
		goos, goarch, _ := strings.Cut(target, "/")
		for _, cgo := range [...]string{"0", "1"} {
			listed, err := listStdlib(toolchain.GOROOT, toolchain.GOROOT, "GOOS="+goos, "GOARCH="+goarch, "CGO_ENABLED="+cgo)
			if err != nil {
				return nil, err
			}
			for _, pkg := range listed {
				for _, file := range pkg.EmbedFiles {
					rel, err := filepath.Rel(toolchain.GOROOT, filepath.Join(pkg.Dir, file))
					if err != nil {
						return nil, fmt.Errorf("stdpatch: %w", err)
					}
					copies[filepath.ToSlash(rel)] = true
				}
			}
		}
	}
	return copies, nil
}

// sameStdlib refuses a staged tree whose `go list -e std cmd` differs from the
// real GOROOT's, or names any package error, naming the first package that
// differs.
func sameStdlib(toolchain Toolchain, staged, dir string) error {
	real, err := listStdlib(toolchain.GOROOT, dir)
	if err != nil {
		return err
	}
	tree, err := listStdlib(staged, dir)
	if err != nil {
		return err
	}
	paths := make([]string, 0, len(real)+len(tree))
	for path := range real {
		paths = append(paths, path)
	}
	for path := range tree {
		if _, found := real[path]; !found {
			paths = append(paths, path)
		}
	}
	slices.Sort(paths)
	for _, path := range paths {
		pkg, inTree := tree[path]
		if _, inReal := real[path]; !inReal {
			return fmt.Errorf("stdpatch: the patched GOROOT lists %s, which the real %s does not", path, toolchain.GOROOT)
		}
		if !inTree {
			return fmt.Errorf("stdpatch: the patched GOROOT does not list %s, which the real %s does", path, toolchain.GOROOT)
		}
		if pkg.Error != nil {
			return fmt.Errorf("stdpatch: the patched GOROOT fails to load %s: %s", path, pkg.Error.Err)
		}
	}
	return nil
}
