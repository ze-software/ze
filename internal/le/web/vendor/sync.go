// Design: docs/architecture/core-design.md -- the vendored-web sync, as a command
//
// sync.go is the writing half. It copies each vendored web asset from
// third_party/web/ into every consumer package that embeds it, because
// //go:embed cannot reach outside its own package. check.go is the read-only
// twin that gates the result.
//
// `./le web vendor update` is the sole first-party producer for consumer copies.
// Check and sync therefore share this implementation and cannot drift across
// separate helpers.
//
// Source of truth: third_party/web/. See third_party/web/MANIFEST.md.

package webvendor

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"

	"github.com/ze-software/ze/internal/core/textbuf"
	lepath "github.com/ze-software/ze/internal/le/le/path"
)

// consumerCopyMode is the permission a consumer copy is written with. The copies
// are tracked source files a compiler reads, not secrets.
const consumerCopyMode = 0o644

// asset describes one source-to-name mapping.
type asset struct {
	srcDir string // relative to repo root, e.g. htmxDir
	name   string // file name shared between source and consumer
}

var assets = []asset{
	// htmx 4 and its SSE extension. The core keeps the name every page has
	// always loaded; the extension is named as htmx 4 publishes it. htmx 2's
	// core and its separately published sse.js are gone from the tree:
	// see third_party/web/MANIFEST.md.
	//
	// Each third-party package's licence file is a row like its assets: a
	// consumer that serves a package holds every file of it, and the check
	// refuses a package that holds no licence file (check.go, licenceCheck).
	{htmxDir, "htmx.min.js"},
	{htmxDir, "hx-sse.min.js"},
	{htmxDir, "htmx.LICENSE"},
	{"third_party/web/ze", "ze.svg"},
	{uplotDir, "uPlot.min.js"},
	{uplotDir, "uPlot.min.css"},
	{uplotDir, "uPlot.LICENSE"},
}

// consumers are the asset directories that embed the common vendored set
// above. It is a POLICY and is written out on purpose.
//
// consumerDirs walks the tree for directories named assets/ and the check half
// uses it, correctly: a check judges the copies that are THERE. A sync decides
// where copies GO, and that is a different question no walk answers. Deriving
// this from the tree would push htmx, ze.svg and uPlot into every assets/
// directory, internal/component/api/rest/assets included, which embeds none of
// them and takes swagger-ui through targetedAssets instead.
//
// subscribes() cannot stand in for it either. It reports that a consumer
// ALREADY holds a file from a package, which is the state this function
// creates, so a consumer that has never been synced subscribes to nothing and
// would never be seeded.
//
// TestEveryAssetDirectoryIsDecided is what keeps the policy honest: a new
// assets/ directory that neither table names, and that the test does not declare
// as holding only its package's own files, fails that test rather than being
// silently unsynced here and, holding no copy, silently unchecked by driftCheck.
var consumers = []string{
	"internal/chaos/web/assets",
	"internal/component/lg/assets",
	"internal/component/web/assets",
}

// The directories several rows of the tables in this file name: the two
// vendored packages every consumer takes, swagger-ui, and the one consumer
// that takes it.
const (
	htmxDir       = "third_party/web/htmx"
	uplotDir      = "third_party/web/uplot"
	swaggerDir    = "third_party/web/swagger-ui"
	restAssetsDir = "internal/component/api/rest/assets"
)

// targetedAsset is synced to a single consumer instead of every consumer.
type targetedAsset struct {
	srcDir string
	name   string
	dest   string
}

var targetedAssets = []targetedAsset{
	{swaggerDir, "swagger-ui.css", restAssetsDir},
	{swaggerDir, "swagger-ui-bundle.js", restAssetsDir},
	{swaggerDir, "swagger-ui.LICENSE", restAssetsDir},
	{swaggerDir, "swagger-ui.NOTICE", restAssetsDir},
	{swaggerDir, "swagger-ui-bundle.js.LICENSE.txt", restAssetsDir},
}

// Sync copies every vendored asset into every consumer that embeds it and
// answers what it wrote.
//
// A missing consumer directory and a missing source file are warnings the run
// carries on past, which is what lets one absent package leave the rest of the
// tree synced. A run that could read NO source is a different fact and is an
// error: see the fail-closed guard at the end.
func Sync(root string) (SyncReport, error) {
	report := SyncReport{Files: []SyncedFile{}}

	for _, dest := range consumers {
		destDir := filepath.Join(root, dest)

		// One guard per fact. "It is not there" and "it is there and is not a
		// directory" are two different things a reader should not have to hold
		// at once (docs/contributing/ze-go-style.md).
		info, err := os.Stat(destDir)
		if err != nil {
			report.warnMissingConsumer(destDir)
			continue
		}
		if !info.IsDir() {
			report.warnMissingConsumer(destDir)
			continue
		}

		for _, a := range assets {
			src := filepath.Join(root, a.srcDir, a.name)
			dst := filepath.Join(destDir, a.name)

			if err := report.copy(src, dst); err != nil {
				return report, err
			}
		}
	}

	for _, a := range targetedAssets {
		src := filepath.Join(root, a.srcDir, a.name)
		dst := filepath.Join(root, a.dest, a.name)

		if err := report.copy(src, dst); err != nil {
			return report, err
		}
	}

	// FAIL CLOSED. A run that read no source wrote nothing because it found
	// nothing, which is not the tree being up to date. The check half of this
	// pair has had this guard since 2026-08-15 and the sync half never did, so
	// a sync pointed at a tree with no third_party/web/ reported success.
	if report.Readable == 0 {
		return report, fmt.Errorf("no vendored asset was readable under %s/, so nothing could be synced", vendorDir)
	}

	return report, nil
}

// copy writes one consumer copy when it differs from its source, and records
// what it did. A source it cannot read is a warning; a destination it cannot
// write is an error, because the run was told to write it.
func (r *SyncReport) copy(src, dst string) error {
	srcData, err := os.ReadFile(src) //nolint:gosec // the path is built from this package's tables under the checkout root
	if err != nil {
		// A source this tree does not carry is a WARNING the run continues
		// past, so one absent package leaves the rest of the tree synced. The
		// fail-closed guard in Sync is what stops that reading being applied to
		// a tree that carries none of them.
		r.warnMissingSource(src)
		return nil //nolint:nilerr // a missing source is a warning by design; Sync refuses a run that read none
	}

	r.Readable++

	dstData, err := os.ReadFile(dst) //nolint:gosec // the path is built from this package's tables under the checkout root
	if err == nil && bytes.Equal(srcData, dstData) {
		return nil
	}

	if err := os.WriteFile(dst, srcData, consumerCopyMode); err != nil { //nolint:gosec // a tracked source file the compiler reads, not a secret
		return fmt.Errorf("write %s: %w", dst, err)
	}

	r.Files = append(r.Files, SyncedFile{Kind: SyncWritten, Path: dst})
	r.Changed++

	return nil
}

// warnMissingConsumer records a consumer directory the run could not write into.
func (r *SyncReport) warnMissingConsumer(dir string) {
	var tb textbuf.Buffer
	r.warn(dir, tb.Str("consumer directory not found, skipping: ").Str(dir).String())
}

// warnMissingSource records a vendored file the run could not read.
func (r *SyncReport) warnMissingSource(src string) {
	var tb textbuf.Buffer
	r.warn(src, tb.Str("vendor file not found: ").Str(src).String())
}

// warn records one line the run writes to stderr and carries on past.
func (r *SyncReport) warn(path, message string) {
	r.Files = append(r.Files, SyncedFile{Kind: SyncWarned, Path: path, Message: message})
}

// runSync is the `sync` action. It WRITES: every consumer copy that differs
// from its third_party/web/ source is overwritten from it.
func runSync() (any, int) {
	root, err := lepath.Root()
	if err != nil {
		reportError(err)
		return nil, 1
	}

	report, err := Sync(root)

	// The warnings go to stderr, where the script put them, and they go there
	// whether or not the run failed: a warning is why a later failure happened.
	for _, warning := range report.Warnings() {
		var tb textbuf.Buffer
		tb.Str("warning: ").Str(warning).Byte('\n').StdErr() //nolint:errcheck // CLI output
	}

	if err != nil {
		reportError(err)
		return report, 1
	}

	return report, 0
}
