// Design: website/AI.md -- a build stages sources into an isolated Pages artifact
// Related: pluginregistry.go -- the declared plugin list the build publishes, with no proof run.
package site

import (
	"bytes"
	"context"
	"crypto/rand"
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
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/core/opererr"
	clicatalog "github.com/ze-software/ze/internal/le/cli/catalog"
	"github.com/ze-software/ze/internal/le/derived"
	docyangcontract "github.com/ze-software/ze/internal/le/doc/yangcontract"
	"github.com/ze-software/ze/internal/le/feature"
	siteterminaldemo "github.com/ze-software/ze/internal/le/site/terminaldemo"
	testhealth "github.com/ze-software/ze/internal/le/test/health"
)

const sourceListTimeout = 30 * time.Second

// BuildOptions controls one deterministic site build.
type BuildOptions struct {
	Repository string
	Output     string
	Partial    bool
}

// BuildReport identifies the inputs and artifact produced by Build.
//
// Unstamped names every public page that carries no footer for the publication
// stamp to live in. A build reports them rather than failing, because a page
// without a footer is a page defect and not a broken build.
//
// Coverage names every published route no producer wrote and every route two
// producers wrote. A build reports them rather than failing, for the same
// reason: the artifact it produced is the evidence, and refusing to produce it
// would remove the evidence.
type BuildReport struct {
	SourceDigest string   `json:"source-digest"`
	Output       string   `json:"output"`
	Files        int      `json:"files"`
	Published    string   `json:"published"`
	Carried      int      `json:"carried-stamps"`
	Unstamped    []string `json:"unstamped,omitempty"`
	Coverage     Coverage `json:"coverage"`
	// StaleSupported names each supported feature published on a stale
	// recorded run, and Refreshed each re-record `refresh` attempted
	// (freshness.go). Neither changes what is published.
	StaleSupported []feature.StaleFeature `json:"stale-supported,omitempty"`
	Refreshed      []feature.StaleFeature `json:"refreshed,omitempty"`
}

// Build renders every derived artifact the checkout does not hold, stages the
// website source tree, preserves the last complete artifact as an incremental
// seed, refreshes native generated surfaces, runs every registered page
// producer, removes every source-only input from deployment, and stamps the
// publication time into the footer of every published page.
// The caller's context owns native daemon compilation and extraction.
func Build(ctx context.Context, options BuildOptions) (BuildReport, error) {
	paths, err := buildPaths(options.Repository, options.Output)
	if err != nil {
		return BuildReport{}, err
	}

	// A derived artifact is absent for most of a session: a write to one of its
	// inputs removes it, and only a shell command that spells its path rebuilds
	// it. This build reads two from inside its own process, so it names no
	// command and rebuilds nothing -- docs/features/rfc-status.md is a page of
	// the published site, and the RFC prose links the shards beside it. Without
	// this, a build that follows any write to an RFC summary, an audit verdict
	// or a tagged test publishes a site missing that page.
	if err := derived.EnsureAll(paths.Repository); err != nil {
		return BuildReport{}, err
	}

	files, err := trackedAndUntrackedSourceFiles(paths)
	if err != nil {
		return BuildReport{}, err
	}
	digest, err := sourceDigest(paths.Source, files)
	if err != nil {
		return BuildReport{}, err
	}
	sourceObservation, err := publicationBuildStart(ctx, paths, digest)
	if err != nil {
		return BuildReport{}, err
	}

	// The artifact as it was last published both seeds this build and answers
	// which pages the build left alone. Take it before any file is replaced.
	previous, releasePrevious, err := snapshotArtifact(paths)
	if err != nil {
		return BuildReport{}, err
	}
	defer releasePrevious()

	if options.Partial {
		if info, statErr := os.Stat(paths.Output); statErr != nil || !info.IsDir() {
			return BuildReport{}, fmt.Errorf("partial build requires an existing full artifact: %s", paths.Output)
		}
		if err := publicationPartial(paths); err != nil {
			return BuildReport{}, err
		}
	} else if err := seedArtifact(paths, previous); err != nil {
		return BuildReport{}, err
	}
	if err := stageSources(paths.Source, paths.Output, files); err != nil {
		return BuildReport{}, err
	}
	if err := publishReleaseKey(paths); err != nil {
		return BuildReport{}, err
	}
	// Retirement MUST follow media seeding, and precede every page consumer.
	if err := siteterminaldemo.New(siteterminaldemo.Options{
		Root: paths.Repository, ArtifactRoot: filepath.Join(paths.Output, "assets", "demos"),
		ArtifactAnchor: paths.Output,
	}).RetireDeleted(); err != nil {
		return BuildReport{}, err
	}
	if err := refreshNativeSurfaces(ctx, paths); err != nil {
		return BuildReport{}, err
	}
	if err := publishVersionedData(paths); err != nil {
		return BuildReport{}, err
	}

	// Every page a producer writes is written before the artifact is trimmed
	// and stamped, so a produced page is trimmed and stamped like any other.
	// The record of what they wrote goes to the checkout, never to the artifact,
	// because the artifact is published.
	claims, err := renderProducers(paths)
	if err != nil {
		return BuildReport{}, err
	}
	if err := removeSourceOnly(paths.Output); err != nil {
		return BuildReport{}, err
	}
	if err := writeArtifactIgnore(paths.Output); err != nil {
		return BuildReport{}, err
	}
	published := buildClock()
	unstamped, err := stampArtifact(paths.Output, published)
	if err != nil {
		return BuildReport{}, err
	}
	carried, err := carryPublicationStamps(previous, paths.Output)
	if err != nil {
		return BuildReport{}, err
	}

	// Coverage is read from the finished artifact, so a page the trimming
	// removed is not counted as published and a page a producer wrote is.
	coverage, err := coverageOf(paths.Output, claims)
	if err != nil {
		return BuildReport{}, err
	}
	if err := writeProducerRecord(paths, claims); err != nil {
		return BuildReport{}, err
	}
	if !options.Partial {
		if err := publicationBuildFinish(ctx, paths, sourceObservation); err != nil {
			return BuildReport{}, err
		}
	}

	return BuildReport{
		SourceDigest: digest,
		Output:       paths.Output,
		Files:        len(files),
		Published:    publishedDisplay(published),
		Carried:      carried,
		Unstamped:    unstamped,
		Coverage:     coverage,
	}, nil
}

// buildPaths resolves the paths one build renders with, and gives every page
// that states a test count one shared read of the test-health render
// (Paths.testHealth), and every page that states an RFC number one shared
// corpus (Paths.rfcCorpus). The homepage, facts, guides, features page and
// llms.txt also share one validated feature catalog. A full build and a
// producer run both start here.
func buildPaths(repository, output string) (Paths, error) {
	paths, err := ResolvePaths(repository, output)
	if err != nil {
		return Paths{}, err
	}
	root := paths.Repository
	paths.rfcCorpus = sync.OnceValues(func() (*rfcCorpus, error) {
		return liveRFCCorpus(root)
	})
	reader := paths
	paths.featureCatalog = sync.OnceValues(func() (featureData, error) {
		return liveFeatureData(reader)
	})
	paths.testHealth = sync.OnceValues(func() (testhealth.Rendered, error) {
		return liveTestHealth(reader)
	})
	return paths, nil
}

func trackedAndUntrackedSourceFiles(paths Paths) ([]string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), sourceListTimeout)
	defer cancel()
	command := exec.CommandContext(ctx, "git", "ls-files", "-z", "--cached", "--others", "--exclude-standard")
	command.Dir = paths.Source
	output, err := command.Output()
	if err != nil {
		return nil, fmt.Errorf("list website sources: %w", err)
	}
	var files []string
	for raw := range bytes.SplitSeq(output, []byte{0}) {
		if len(raw) == 0 {
			continue
		}
		name := filepath.Clean(string(raw))
		info, statErr := os.Lstat(filepath.Join(paths.Source, name))
		if statErr == nil && (info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0) {
			files = append(files, name)
		}
	}
	slices.Sort(files)
	return files, nil
}

// sourceDigest computes the build-boundary digest used to detect source races.
func sourceDigest(source string, files []string) (string, error) {
	hash := sha256.New()
	names := append([]string(nil), files...)
	slices.Sort(names)
	for _, name := range names {
		path := filepath.Join(source, name)
		info, err := os.Lstat(path)
		if err != nil {
			return "", err
		}
		hash.Write([]byte(filepath.ToSlash(name)))
		hash.Write([]byte{0})
		if info.Mode()&os.ModeSymlink == 0 {
			content, readErr := os.ReadFile(path) //nolint:gosec // a site build reads the checkout it was pointed at
			if readErr != nil {
				return "", readErr
			}
			hash.Write(content)
		} else {
			target, readErr := os.Readlink(path)
			if readErr != nil {
				return "", readErr
			}
			hash.Write([]byte(filepath.ToSlash(target)))
		}
		hash.Write([]byte{0})
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

// publishable selects the current build's seed. Release snapshots already
// in the artifact are kept in place and never overlaid by the seed.
func publishable(name string) bool {
	return name != gitMetadataDir && !strings.HasPrefix(name, ".git/") &&
		!isReleasePath(name) && !isSourceOnly(name)
}

// lastPublished names the directory holding the artifact as it was last
// published: the Pages checkout beside the repository's MAIN checkout. A
// default build run from the main checkout also writes into it. A linked
// worktree, such as the verify worktree under tmp/verify-worktree, has nothing
// beside it, so it reads the main checkout's Pages tree to seed its build and
// never writes there: the default output stays beside the worktree. An empty
// name means there is no previous artifact.
func lastPublished(paths Paths) (string, error) {
	checkout, err := mainCheckout(paths.Repository)
	if err != nil {
		return "", err
	}
	published := filepath.Join(filepath.Dir(checkout), "gh-pages")
	info, err := os.Stat(published)
	if os.IsNotExist(err) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if !info.IsDir() {
		return "", fmt.Errorf("site artifact is not a directory: %s", published)
	}
	return published, nil
}

// mainCheckout names the directory of the repository's main checkout, which
// is the repository itself unless it is a linked worktree. Git keeps one
// common directory for every worktree of a repository: the main checkout's
// .git, or the bare repository itself, whose siblings are the checkouts.
func mainCheckout(repository string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), sourceListTimeout)
	defer cancel()
	command := exec.CommandContext(ctx, "git", "rev-parse", "--path-format=absolute", "--git-common-dir")
	command.Dir = repository
	output, err := command.Output()
	if err != nil {
		return "", fmt.Errorf("locate the main checkout of %s, beside which the last published site lives: "+
			"git rev-parse --git-common-dir: %w; run ./le site build from inside a git checkout", repository, err)
	}
	common := filepath.Clean(strings.TrimSpace(string(output)))
	if filepath.Base(common) == gitMetadataDir {
		return filepath.Dir(common), nil
	}
	return common, nil
}

// sameDirectory reports whether two names reach one directory. Git answers
// symlink-resolved paths, so a textual comparison would call a temp directory
// under /var and the same one under /private/var two places.
func sameDirectory(first, second string) (bool, error) {
	firstInfo, err := os.Stat(first)
	if err != nil {
		return false, err
	}
	secondInfo, err := os.Stat(second)
	if os.IsNotExist(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return os.SameFile(firstInfo, secondInfo), nil
}

// snapshotArtifact answers a readable copy of the last published artifact and
// the function that releases it.
//
// The copy is needed only when the build writes over that artifact, so its
// previous bytes remain available while replacements proceed. A build that
// writes elsewhere reads the published tree where it stands.
//
// The copy lives beside the artifact and is held for the life of the build.
// A build that was killed never released its copy, so each new copy is taken
// only after the copies no live build holds are removed.
func snapshotArtifact(paths Paths) (string, func(), error) {
	release := func() {}
	published, err := lastPublished(paths)
	if err != nil || published == "" {
		return "", release, err
	}
	same, err := sameDirectory(published, paths.Output)
	if err != nil {
		return "", release, fmt.Errorf("compare the site output with the last published artifact: %w", err)
	}
	if !same {
		return published, release, nil
	}
	parent := filepath.Dir(paths.Output)
	if err := removeAbandonedSnapshots(parent); err != nil {
		return "", release, err
	}
	snapshot, err := takeArtifactSnapshot(parent)
	if err != nil {
		return "", release, err
	}
	if err := copyTree(published, snapshot.path, publishable); err != nil {
		snapshot.release()
		return "", func() {}, fmt.Errorf("snapshot site artifact: %w", err)
	}
	return snapshot.path, snapshot.release, nil
}

// seedArtifact overlays the last published artifact one complete file at a
// time. It removes output-only paths only after every seeded copy succeeds.
func seedArtifact(paths Paths, previous string) error {
	if previous == "" {
		return cleanArtifact(paths.Output)
	}
	if err := copyTree(previous, paths.Output, publishable); err != nil {
		return err
	}
	return pruneUnseededArtifact(paths.Output, previous)
}

// pruneUnseededArtifact walks the finite output tree after successful seeding.
// Rooted removals cannot follow an output link outside the publication root.
func pruneUnseededArtifact(output, previous string) error {
	previousRoot, err := os.OpenRoot(previous)
	if err != nil {
		return err
	}
	defer previousRoot.Close() //nolint:errcheck // The rooted inspection owns the read verdict.
	outputRoot, err := os.OpenRoot(output)
	if err != nil {
		return err
	}
	defer outputRoot.Close() //nolint:errcheck // The rooted removal owns the write verdict.
	return filepath.WalkDir(output, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		relative, err := filepath.Rel(output, path)
		if err != nil {
			return err
		}
		if relative == "." {
			return nil
		}
		// The seed can predate the release directory. Descend into it so
		// snapshots in the output are protected even when the seed has none.
		if relative == releaseRoot && entry.IsDir() {
			return nil
		}
		if relative == gitMetadataDir {
			return passOverEntry(entry)
		}
		if isReleaseDirectory(relative) {
			return passOverEntry(entry)
		}
		if publishable(filepath.ToSlash(relative)) {
			if _, err := previousRoot.Lstat(relative); err == nil {
				return nil
			} else if !os.IsNotExist(err) {
				return err
			}
		}
		if err := outputRoot.RemoveAll(relative); err != nil {
			return err
		}
		if entry.IsDir() {
			return filepath.SkipDir
		}
		return nil
	})
}

// passOverEntry tells a walk to leave an entry, and all a directory holds, as
// it is.
func passOverEntry(entry fs.DirEntry) error {
	if entry.IsDir() {
		return filepath.SkipDir
	}
	return nil
}

func cleanArtifact(root string) error {
	if err := os.MkdirAll(root, 0o755); err != nil { //nolint:gosec // published web content: a web server, often another account, serves these bytes
		return err
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if entry.Name() == gitMetadataDir {
			continue
		}
		name := filepath.Join(root, entry.Name())
		if entry.Name() == releaseRoot && entry.IsDir() {
			// Only the development version belongs to this build.
			name = filepath.Join(name, documentationBranch)
		}
		if err := os.RemoveAll(name); err != nil {
			return err
		}
	}
	return nil
}

func stageSources(source, output string, files []string) error {
	sourceRoot, err := os.OpenRoot(source)
	if err != nil {
		return err
	}
	defer sourceRoot.Close() //nolint:errcheck // Each acquisition owns its read verdict.
	targetRoot, err := os.OpenRoot(output)
	if err != nil {
		return err
	}
	defer targetRoot.Close() //nolint:errcheck // Each replacement owns its write verdict.
	// Page producers read their sources directly. Never overlay an authored
	// page or mirror on either the old URL or a previously rendered page.
	targets := make([]string, len(files))
	for index, name := range files {
		relative := filepath.ToSlash(name)
		if isReleasePath(relative) {
			continue
		}
		target := versionPath(relative)
		if target != relative {
			switch filepath.Base(name) {
			case pageIndexFile, pageMirrorFile:
				continue
			}
			if isSourceOnly(relative) {
				continue
			}
		}
		targets[index] = filepath.FromSlash(target)
		if err := checkCopyParent(targetRoot, filepath.Dir(targets[index])); err != nil {
			return fmt.Errorf("stage %s: %w", name, err)
		}
	}
	for index, name := range files {
		if targets[index] == "" {
			continue
		}
		if err := copyPath(sourceRoot, name, targetRoot, targets[index]); err != nil {
			return fmt.Errorf("stage %s: %w", name, err)
		}
	}
	return nil
}

func copyTree(source, target string, keep func(string) bool) error {
	sourceRoot, err := os.OpenRoot(source)
	if err != nil {
		return err
	}
	defer sourceRoot.Close()                           //nolint:errcheck // Each acquisition owns its read verdict.
	if err := os.MkdirAll(target, 0o755); err != nil { //nolint:gosec // published web content: a web server, often another account, serves these bytes
		return err
	}
	targetRoot, err := os.OpenRoot(target)
	if err != nil {
		return err
	}
	defer targetRoot.Close() //nolint:errcheck // Each replacement owns its write verdict.
	if err := checkTreeCopyParents(source, targetRoot, keep); err != nil {
		return err
	}
	return filepath.WalkDir(source, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		relative, err := filepath.Rel(source, path)
		if err != nil {
			return err
		}
		if relative == "." {
			return nil
		}
		name := filepath.ToSlash(relative)
		if !keep(name) {
			if entry.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if entry.IsDir() {
			parent, err := openCopyParent(targetRoot, relative)
			if err != nil {
				return err
			}
			return parent.Close()
		}
		return copyPath(sourceRoot, relative, targetRoot, relative)
	})
}

// copyPath acquires through the source root once and copies that descriptor to
// an owned temporary file. It never reproduces a source link, and replaces the
// destination only after reading, writing and closing succeed.
func copyPath(sourceRoot *os.Root, source string, targetRoot *os.Root, target string) error {
	input, err := sourceRoot.Open(source)
	if err != nil {
		return err
	}
	defer input.Close() //nolint:errcheck // The copy owns the read verdict.
	info, err := input.Stat()
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("site source %s is not a regular file; restore a regular source file", source)
	}
	parent, err := openCopyParent(targetRoot, filepath.Dir(target))
	if err != nil {
		return err
	}
	defer parent.Close() //nolint:errcheck // The replacement owns the write verdict.
	temporary := ".site-" + rand.Text()
	output, err := parent.OpenFile(temporary, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	defer parent.Remove(temporary) //nolint:errcheck // A successful rename already removed this name.
	// The acquired size bounds the read even if a writer keeps growing it.
	written, copyErr := io.Copy(output, io.LimitReader(input, info.Size()+1))
	modeErr := output.Chmod(info.Mode().Perm())
	closeErr := output.Close()
	if err := errors.Join(copyErr, modeErr, closeErr); err != nil {
		return err
	}
	if written != info.Size() {
		return fmt.Errorf("site source %s changed size while being copied; retry with stable sources", source)
	}
	return parent.Rename(temporary, filepath.Base(target))
}

// writeAtomicFile publishes data to path by writing the complete bytes to a
// private staging file in the same directory, setting perm, closing cleanly,
// and renaming into place. Any failure removes the staging file and leaves
// path untouched.
func writeAtomicFile(path string, data []byte, perm os.FileMode) error {
	file, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return err
	}
	tmpPath := file.Name()
	// After a successful rename tmpPath no longer exists, so removal fails then
	// by design and only cleans up when an earlier step returns an error.
	defer os.Remove(tmpPath) //nolint:errcheck // see comment above

	_, writeErr := file.Write(data)
	modeErr := file.Chmod(perm)
	closeErr := file.Close()
	if err := errors.Join(writeErr, modeErr, closeErr); err != nil {
		return err
	}
	return os.Rename(tmpPath, path)
}

// refreshNativeSurfaces republishes the generated surfaces a build owns.
//
// Each of these is rendered on EVERY build. renderCSS expands the @import chain
// and minifies a real stylesheet, and renderJS writes the authored script: each
// produces the artifact a reader downloads. Guarding them on absence meant a
// seeded bundle survived every build, so no edit under website/assets/css or
// website/assets/js ever reached a reader.
//
// These run BEFORE the producer registry, because a producer reads what they
// wrote: publishCommandCatalog writes data/cli-commands.json, and the CLI
// reference, the vendor command map and llms.txt each read it back.
//
// The catalog and the configuration tree are both read from one daemon this
// build compiles into a temporary directory, removed when the refresh ends.
//
// The groups below write different files and read none of each other's, so they
// run side by side: the RFC corpus and the talks are read while the daemon
// compiles. A failure names the first group in this order that failed. What
// states RFC numbers stays in ONE group, because two readers may not render
// from one corpus at the same time (rfcCorpus).
func refreshNativeSurfaces(ctx context.Context, paths Paths) error {
	groups := []func() error{
		func() error { return publishDaemonSurfaces(ctx, paths) },
		func() error { return publishHiddenCommandFailures(paths) },
		func() error {
			if err := publishRFCLedger(paths); err != nil {
				return err
			}
			return publishRFCData(paths)
		},
		func() error { return RenderAssets(paths) },
		func() error {
			_, err := refreshTalks(paths.Repository, filepath.Join(paths.Output, "talks"))
			return err
		},
	}
	if err := inParallel(len(groups), func(index int) error { return groups[index]() }); err != nil {
		return err
	}
	// The facts snapshot counts the catalog, the plugin registry and the
	// configuration tree, so it is written after them and before any producer
	// reads it.
	return publishSiteFacts(paths)
}

// publishDaemonSurfaces writes the plugin registry, then the command catalog
// and the configuration tree, both read from one daemon compiled here.
func publishDaemonSurfaces(ctx context.Context, paths Paths) (err error) {
	daemonDir, err := os.MkdirTemp("", "ze-site-daemon-*")
	if err != nil {
		return fmt.Errorf("daemon build directory: %w", err)
	}
	defer func() { err = errors.Join(err, os.RemoveAll(daemonDir)) }()

	// The plugin registry is read first: a committed source that declares no
	// readable population stops the build before the daemon compile rather
	// than after it. It reads the declarations only; the external-effect
	// proof is a check, never a step of the build (pluginregistry.go).
	if err := publishPluginRegistry(paths); err != nil {
		return err
	}
	daemon, err := liveDaemon(ctx, paths.Repository, daemonDir)
	if err != nil {
		return err
	}
	if err := publishCommandCatalog(ctx, paths, daemon); err != nil {
		return err
	}
	return publishYANGConfigTree(ctx, paths, daemon)
}

// liveCommandCatalog answers the command catalog a build publishes, read from
// the daemon the build compiled (liveDaemon), run in the checkout. It is a
// variable so a test can state a catalog rather than run a daemon.
var liveCommandCatalog = docyangcontract.CommandCatalog

// publishCommandCatalog republishes the command catalog read from the binary.
//
// It is derived data with no other producer since the interpreter cutover, so a
// build is the right place to write it, and it is written UNCONDITIONALLY: the
// catalog is what every command surface then reads.
//
// It does NOT write the pages. Between commit 9f45348a7 and this one, a build
// bootstrapped them from docvalid's contract FIXTURE, which is a bare doctype
// and one definition list: no head, no title, no navigation, no stylesheet, and
// on a command-equivalents page none of the vendor equivalents the page exists
// for. Publishing it overwrote 396 pages of about 10KB with 481 bytes each. The
// pages now have their own producers, in commands.go and equivalents.go, and
// docvalid keeps rendering its fixture into a temporary tree of its own, where
// the drift check compares it against what those producers published.
func publishCommandCatalog(ctx context.Context, paths Paths, daemon string) error {
	raw, err := liveCommandCatalog(ctx, paths.Repository, daemon)
	if err != nil {
		return err
	}
	catalog := filepath.Join(paths.Output, filepath.FromSlash(catalogFile))
	if err := os.MkdirAll(filepath.Dir(catalog), 0o755); err != nil { //nolint:gosec // published web content: a web server, often another account, serves these bytes
		return err
	}
	if err := writeAtomicFile(catalog, raw, 0o644); err != nil {
		return fmt.Errorf("publish command catalog %s: %w", catalog, err)
	}
	return nil
}

// liveHiddenCommandFailures answers the hidden commands that declare
// operational failure modes. It is a variable so a test over a synthetic
// checkout can state them without reading the host registries.
var liveHiddenCommandFailures = clicatalog.CollectHiddenFailures

// publishHiddenCommandFailures writes data/hidden-command-failures.json from
// the live registries so the CLI reference can render hidden commands with
// declared failures without adding them to data/cli-commands.json.
func publishHiddenCommandFailures(paths Paths) error {
	entries, err := liveHiddenCommandFailures()
	if err != nil {
		return fmt.Errorf("collect hidden command failures: %w", err)
	}
	if entries == nil {
		entries = []clicatalog.HiddenFailureEntry{}
	}
	content, err := json.MarshalIndent(entries, "", "  ")
	if err != nil {
		return fmt.Errorf("encode hidden command failures: %w", err)
	}
	return writeNamedArtifact(paths.Output, hiddenCommandFailuresFile, string(content)+"\n")
}

// livePluginRegistry reads the committed Linux le population. The seam lets
// tests exercise publication refusals before any daemon compilation.
var livePluginRegistry = committedPluginRegistry

// publishPluginRegistry republishes registrations from one committed snapshot,
// independently of the publishing process's host and linked feature tags.
//
// It is written here rather than by the catalog producer for the reason
// publishCommandCatalog is: three surfaces read it, the catalog, the
// configuration reference and llms.txt, and a producer runs in registration
// order, so an input a producer writes cannot be an input another producer
// reads.
func publishPluginRegistry(paths Paths) error {
	plugins, err := livePluginRegistry(paths.Repository)
	if err != nil {
		return err
	}
	content, err := marshalPluginRegistry(plugins)
	if err != nil {
		return err
	}
	return writeNamedArtifact(paths.Output, pluginFile, content)
}

// publishYANGConfigTree republishes the configuration tree the live YANG schema
// answers, which the configuration reference and llms.txt both read.
func publishYANGConfigTree(ctx context.Context, paths Paths, daemon string) error {
	if _, err := extractYANGConfigTree(ctx, paths.Repository, paths.Output, daemon); err != nil {
		return err
	}
	return nil
}

func removeSourceOnly(root string) error {
	var removals []string
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if path == root || strings.Contains(filepath.ToSlash(path), "/.git/") {
			return nil
		}
		relative, relErr := filepath.Rel(root, path)
		if relErr != nil {
			return relErr
		}
		if entry.IsDir() && isReleaseDirectory(relative) {
			return filepath.SkipDir
		}
		if isSourceOnly(relative) {
			removals = append(removals, path)
			if entry.IsDir() {
				return filepath.SkipDir
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	sort.Slice(removals, func(i, j int) bool { return len(removals[i]) > len(removals[j]) })
	for _, path := range removals {
		if err := os.RemoveAll(path); err != nil {
			return err
		}
	}
	return nil
}

// The output keyword this build accepts, the repository metadata directory it
// preserves inside an artifact tree, and the release public key path published
// under the site output.
const (
	keywordOutput     = "output"
	keywordInput      = "input"
	gitMetadataDir    = ".git"
	releaseKeyRelPath = "release/ze-release.asc"
)

// publishReleaseKey stages website/release/ze-release.asc into
// <output>/release/ze-release.asc when the release public key is present in
// the website sources (spec-release-build AC-31). When no key file exists yet,
// publishReleaseKey skips cleanly so unrelated site builds keep working. It
// never writes install.sh (which is also excluded by sourceOnlyFiles).
func publishReleaseKey(paths Paths) error {
	sourceRoot, err := os.OpenRoot(paths.Source)
	if err != nil {
		return opererr.Wrap(
			err,
			"cannot open website source root "+paths.Source,
			"Site builds read the release public key through the website source root.",
			"check permissions on "+paths.Source,
		)
	}
	defer sourceRoot.Close() //nolint:errcheck // The rooted read owns its verdict.

	relPath := filepath.FromSlash(releaseKeyRelPath)
	info, err := sourceRoot.Lstat(relPath)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return opererr.Wrap(
			err,
			"cannot inspect release key "+filepath.Join(paths.Source, relPath),
			"Site builds verify website/release/ze-release.asc before publishing it.",
			"check permissions on website/release/ze-release.asc",
		)
	}
	if !info.Mode().IsRegular() {
		return opererr.New(
			"website/release/ze-release.asc is not a regular file",
			"Site builds refuse to publish symlinks or directories as the release GPG public key.",
			"replace website/release/ze-release.asc with the armored GPG public key file",
		)
	}

	targetRoot, err := os.OpenRoot(paths.Output)
	if err != nil {
		return opererr.Wrap(
			err,
			"cannot open site output root "+paths.Output,
			"Site builds publish the release key through the output root.",
			"check permissions on "+paths.Output,
		)
	}
	defer targetRoot.Close() //nolint:errcheck // The rooted write owns its verdict.

	if err := checkCopyParent(targetRoot, filepath.Dir(relPath)); err != nil {
		return opererr.Wrap(
			err,
			"cannot prepare release directory in "+paths.Output,
			"The site output release directory must stay inside the output root without symlink escapes.",
			"remove any non-directory release entry under "+paths.Output,
		)
	}
	if err := copyPath(sourceRoot, relPath, targetRoot, relPath); err != nil {
		return opererr.Wrap(
			err,
			"cannot publish release key to "+filepath.Join(paths.Output, relPath),
			"Site builds atomically publish website/release/ze-release.asc into release/ze-release.asc.",
			"check write permissions on "+paths.Output,
		)
	}
	return nil
}
