// Design: docs/architecture/core-design.md -- the rfc area, as one command
// Overview: render.go -- the two pages this driver emits
//
// write.go is `./le rfc update`. It emits ai/RFC-REQUIREMENTS.md, one
// file per RFC under standards/rfc/requirements/ and the dependency graph standards/rfc/graph.tsv,
// then DELETES every shard the render no longer produces.
//
// The delete is why this driver refuses more than the read-only ones do. An
// incomplete collection is a destructive input, not a partial one: a summary
// that failed to parse renders nothing, drops out of the rendered set, and its
// RFC's tracked file becomes an orphan the prune removes while the run exits 0.
package rfc

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/le/derived"
	"github.com/ze-software/ze/internal/le/rfc/graph"
)

// stemRE is what a name has to look like to BE a summary stem.
//
// It bounds what the prune may delete. A summary stem is lower case, so an
// authored README.md beside a generated tree is safe by the same rule.
var stemRE = regexp.MustCompile(`\A[a-z0-9][a-z0-9._-]*\z`)

// prunableShards answers every stem under standards/rfc/requirements/ the write would
// delete, given the rendered set `keep`.
//
// The ONE producer of "what the generator owns and no longer wants". It was
// exported until 2026-09-11, for a freshness gate that reported an orphan the
// write would remove; the directory is a derived artifact now, invalidated
// whole, so the write is the only caller left.
//
// Four limits, and each one is a deletion this must never make: only `.md`, so
// a `.gitkeep` beside the files survives; only a name whose stem could BE a
// summary stem, which is what keeps `README.md` out of the candidate set; only
// entries directly in the directory, so a subdirectory is untouched; and only a
// stem the caller did not name, so a file this run has just written is never a
// candidate.
//
// The stem test bounds the claim rather than completing it: nothing enforces the
// lower-case convention, so a summary authored as `RFC7606.md` would render a
// file this never names, neither pruned nor reported as an orphan. It is still
// covered by the stale and missing branches, which iterate the rendered stems
// rather than the directory. Left unguarded on purpose: the failure direction is
// NOT-deleting.
//
// The four limits bound THIS function, which is the prune inside a render. They
// do not bound the INVALIDATION: the directory is a registered derived artifact
// and derived.Artifact.Remove (internal/le/derived/lock.go) takes it whole, as
// /standards/rfc/requirements/ being gitignored whole declares it should. A foreign file
// under this directory therefore survives every render and none of those
// removals.
func prunableShards(tree string, keep map[string]bool) ([]string, error) {
	dir := treePath(tree, shardRelDir)
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		var tb textbuf.Buffer
		return nil, parseErr(tb.Str(shardRelDir).Str(": cannot read: ").Err(err))
	}
	var stems []string
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasSuffix(name, ".md") {
			continue
		}
		stem := strings.TrimSuffix(name, ".md")
		if keep[stem] || !stemRE.MatchString(stem) || entry.IsDir() {
			continue
		}
		stems = append(stems, stem)
	}
	// Sorted, so both callers speak about the files in one order.
	slices.Sort(stems)
	return stems, nil
}

// pruneShards deletes every shard prunableShards names, and answers the deleted
// stems.
//
// A shard the render no longer produces is a page about an RFC that no longer
// declares anything, and it reads as current for as long as it sits there. The
// write owns this directory, so the write removes it. Exported until 2026-09-12
// for the same deleted freshness gate prunableShards names.
func pruneShards(tree string, keep map[string]bool) ([]string, error) {
	stems, err := prunableShards(tree, keep)
	if err != nil {
		return nil, err
	}
	return removeShards(tree, stems)
}

// removeShards deletes the shard of each stem and answers the stems it
// deleted. A shard already gone is the outcome the removal wanted, not a
// failure: something else removed it between the listing and the removal (a
// hand edit, or a writer that does not hold the derived-artifact lock), and
// failing the whole render over it refused the reader that asked for the
// build. Such a stem is left out of the answer, because this run deleted
// nothing.
func removeShards(tree string, stems []string) ([]string, error) {
	removed := make([]string, 0, len(stems))
	for _, stem := range stems {
		err := os.Remove(treePath(tree, shardRel(stem)))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			var tb textbuf.Buffer
			return nil, parseErr(tb.Str(shardRel(stem)).Str(": cannot delete: ").Err(err))
		}
		removed = append(removed, stem)
	}
	return removed, nil
}

// IndexReport is what one run of the generator wrote and removed.
type IndexReport struct {
	Ledger  string   `json:"ledger"`
	Shards  int      `json:"shards"`
	Deleted []string `json:"deleted"`
	// Files is every ledger file this run wrote beside the index and the
	// shards: the enrolled set, the declared remainder and the public
	// support page, each derived from the summaries, and standards/rfc/graph.tsv,
	// derived from the RFC texts.
	Files []string `json:"files,omitempty"`
}

// Text is the two lines the generator printed. It is the DEFAULT rendering:
// `| json` answers the same facts as data.
func (r IndexReport) Text() string {
	var tb textbuf.Buffer
	tb.Str("wrote ").Str(r.Ledger).Str(" and ").Int(int64(r.Shards)).
		Str(" shard(s) under ").Str(shardRelDir).Byte('\n')
	if len(r.Files) > 0 {
		tb.Str("wrote ").Join(r.Files, ", ").Byte('\n')
	}
	if len(r.Deleted) > 0 {
		tb.Str("deleted orphan shard(s): ").Join(r.Deleted, ", ").Byte('\n')
	}
	return tb.String()
}

// IndexUpdate renders both pages and writes them.
//
// It REFUSES before anything is written or removed in the two states where the
// collection is incomplete, because a guard over a destructive operation fails
// closed. An absent standards/rfc/short/ is the same failure at full scale: every stem
// vanishes and every file in the directory becomes an orphan.
func IndexUpdate(tree string) (IndexReport, error) {
	collected, err := Collect(tree)
	if err != nil {
		return IndexReport{}, err
	}
	in, err := NewRenderInput(tree, collected, nil, nil)
	if err != nil {
		return IndexReport{}, err
	}
	index, err := RenderIndex(in)
	if err != nil {
		return IndexReport{}, err
	}
	shards := RenderShards(in)

	if len(collected.ParseErrors) > 0 {
		return IndexReport{}, refuseToWrite(collected.ParseErrors,
			"a summary did not parse, so its requirements are absent from this render "+
				"and the prune would delete that RFC's file. Fix the summary, then re-run")
	}
	if len(shards) == 0 {
		var tb textbuf.Buffer
		return IndexReport{}, refuseToWrite(nil, tb.
			Str("the render produced no requirement rows for any RFC, so every file in ").
			Str(shardRelDir).Str(" would be deleted as an orphan. Check that ").
			Str(summaryRel).Str(" is present").String())
	}

	ledgers, err := ledgerFilesFrom(in)
	if err != nil {
		return IndexReport{}, err
	}
	corpus, err := graph.Load(tree)
	if err != nil {
		return IndexReport{}, err
	}
	// ONE batch through derived.WriteAtomicAll, which syncs none of these
	// files: one sync each was most of a run, and every one of them is derived,
	// so this generator rewrites it whole on its next run.
	// The SHARDS first and the ledger LAST, because the batch renames in order
	// and the ledger is the marker that says this run finished (shardsRendered,
	// register.go). The shard directory exists from the first of its 194
	// files, so a run that stopped half way leaves a present, short directory
	// that a reader takes for the whole answer.
	batch := make([]derived.File, 0, len(shards)+len(ledgers)+1)
	for _, stem := range sortedKeysOf(shards) {
		batch = append(batch, derived.File{Path: treePath(tree, shardRel(stem)), Content: pageBytes(shards[stem])})
	}
	// The ledger files are written as rendered, with no newline added: each
	// carries its own where it ends in a row, and the public page ends in an
	// HTML comment that must not gain a blank line. What the generator writes
	// and what the freshness check compares have to be one string, so the
	// terminator is part of the render rather than part of the write.
	for _, rel := range ledgerPaths() {
		batch = append(batch, derived.File{Path: treePath(tree, rel), Content: []byte(ledgers[rel])})
	}
	batch = append(batch,
		derived.File{Path: treePath(tree, graphRel), Content: []byte(corpus.TSV())},
		derived.File{Path: treePath(tree, ledgerRel), Content: pageBytes(index)})
	if err := publishBatch(batch); err != nil {
		return IndexReport{}, err
	}
	// After the write, never before, so the prune only ever runs against a
	// directory that already holds this run's shards.
	keep := map[string]bool{}
	for stem := range shards {
		keep[stem] = true
	}
	removed, err := pruneShards(tree, keep)
	if err != nil {
		return IndexReport{}, err
	}
	return IndexReport{Ledger: ledgerRel, Shards: len(shards), Deleted: removed,
		Files: append(ledgerPaths(), graphRel)}, nil
}

// refuseToWrite is the destructive-input refusal, with every parse error above
// it so the operator sees which summary to fix rather than only that one did.
func refuseToWrite(errs []string, why string) error {
	var tb textbuf.Buffer
	for _, one := range errs {
		tb.Str("* ").Str(one).Byte('\n')
	}
	return parseErr(tb.Str("rfc-requirements: refusing to write: ").Str(why))
}

// writePage writes one generated page, terminated by the newline the generator
// ends every page with. IndexUpdate publishes its pages as one batch
// (publishBatch); this is for a caller that writes a single page.
func writePage(tree, rel, body string) error {
	return writeArtifact(tree, rel, pageBytes(body))
}

// pageBytes is a generated page as written: the body and the newline the
// generator ends every page with.
func pageBytes(body string) []byte {
	var page textbuf.Buffer
	return []byte(page.Str(body).Byte('\n').String())
}

// publishBatch publishes every file of one run through derived.WriteAtomicAll,
// after it creates each directory the batch writes into.
func publishBatch(files []derived.File) error {
	created := map[string]bool{}
	for _, file := range files {
		directory := filepath.Dir(file.Path)
		if created[directory] {
			continue
		}
		created[directory] = true
		if err := os.MkdirAll(directory, 0o750); err != nil {
			var tb textbuf.Buffer
			return parseErr(tb.Str(directory).Str(": cannot create directory: ").Err(err))
		}
	}
	if err := derived.WriteAtomicAll(files); err != nil {
		var tb textbuf.Buffer
		return parseErr(tb.Str("cannot write the generated files: ").Err(err))
	}
	return nil
}

// writeArtifact publishes one generated file through derived.WriteAtomic.
//
// Every file this generator writes is a registered derived artifact, and the
// hooks put a rebuild on the path of an ordinary grep, so a write and a read of
// the same file race by design. A plain write truncates first, and a reader
// that lands in that window reads a short file as a complete answer.
func writeArtifact(tree, rel string, body []byte) error {
	path := treePath(tree, rel)
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		var tb textbuf.Buffer
		return parseErr(tb.Str(rel).Str(": cannot create directory: ").Err(err))
	}
	if err := derived.WriteAtomic(path, body); err != nil {
		var tb textbuf.Buffer
		return parseErr(tb.Str(rel).Str(": cannot write: ").Err(err))
	}
	return nil
}
