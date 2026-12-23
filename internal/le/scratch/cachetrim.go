// Design: docs/contributing/running-commands.md -- "When the disk is full", the store trim
// Overview: storetrim.go -- the trigger, the report and the scratch trim action
// Related: cacheclean.go -- the store list the trim shares with scratch clean
// Related: cachefloor.go -- how old an entry must be before it may go
//
// This file trims the Go-format caches: the Go build caches as ONE union
// against one total (owner decision D-1), and the golangci-lint cache against
// its own budget. Both formats keep their entries as files, or for an
// executable directories, named <hash>-a or <hash>-d inside 256 two-hex-digit
// subdirectories, so one walk serves both.
//
// The trim removes individual entries, oldest mtime first, and never runs
// `go clean`: `go clean -cache` empties everything and fails when a peer
// writes while it walks (plan/journal/full-disk-false-red.md, 2026-09-04). Go
// refreshes an entry's mtime on use at most once an hour, so oldest mtime
// first is least recently used to within an hour. An entry younger than the age
// floor is never removed, because a running build may still open it
// (cachefloor.go).
//
// An -a entry and the -d entry it names are judged apart, each by its own
// mtime, exactly as Go's own Trim judges them (cmd/go/internal/cache,
// trimSubdir). Their mtimes differ by design: Put leaves an output that
// already exists untouched (copyFile), so a new -a can name a -d written days
// ago. An -a left without its -d is a miss, never an error: GetFile stats the
// -d and answers "cache entry not found", and the go command recompiles
// (TestTrimSplitPairIsAMiss).
//
// No two-hex-digit subdirectory is ever removed. That is the removal a
// running go command cannot survive: it creates the 256 once, when it opens
// the cache, and its next write into a missing one fails with `open
// <cache>/<xx>/<id>-a: no such file or directory`. Only a full empty
// (`go clean -cache`, which `scratch clean all` runs) removes them.
package scratch

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
)

// cacheEntryAgeFloor is the most the age floor of a cache entry can be
// (cacheFloorNow), however long the oldest running build has run: past it, a
// busy machine writes more than the disk holds. The owner set 90 minutes on
// 2026-12-07 (docs/contributing/running-commands.md, "Design decisions"). The
// known cost is a go command that opens an entry more than 30 minutes after it
// looked it up: it can fail once, and is run again.
const cacheEntryAgeFloor = 90 * time.Minute

// statBlockBytes is the unit of st_blocks, which POSIX fixes at 512 bytes.
// The budget counts allocated blocks rather than the byte length, because the
// failure it prevents is a full device and blocks are what df counts (A-6).
const statBlockBytes = 512

// hexDigits spells the two-letter names of a cache's 256 subdirectories.
const hexDigits = "0123456789abcdef"

// The suffixes of the names Go's cache trim treats as entries; README,
// trim.txt and any other name are not entries and are never removed.
const (
	actionEntrySuffix = "-a"
	outputEntrySuffix = "-d"
)

// Why a store holds no trim row of its own.
const (
	machineCacheSkip = "the machine-wide Go cache, outside le, is left to Go's own five-day trim"
	// machineCacheIsCheckoutSkip is the ambient row of a host whose machine
	// default IS the checkout cache (`go env -w GOCACHE` names the shared
	// cache). That directory is le's, and the checkout row trims it, so the
	// row must not claim it is left to Go.
	machineCacheIsCheckoutSkip = "the machine default is the checkout cache, which the " +
		checkoutCache + " row trims to " + goCacheBudgetKey
	absentStoreSkip = "does not exist, so it holds nothing to trim"
)

// cachePass is the clock, the age floor and the remover one trim runs with.
// trimStores passes the real ones; a test passes a zero floor or a remover
// that answers a writer race (AC-17, AC-18).
type cachePass struct {
	now    time.Time
	floor  time.Duration
	why    string // why the floor is that long, for the report
	remove func(path string, directory bool) error
	run    trimRun
}

// trimRun names the command a walk and a removal run under, and the time limit
// that command sets, so the error a limit produces names the operation the
// operator typed and the fix: the store trim and scratch clean share both.
type trimRun struct {
	command string
	limit   time.Duration
}

// The two commands that walk and remove cache entries.
var (
	storeTrimRun  = trimRun{command: "./le scratch " + storeTrimVerb, limit: storeTrimTimeout}
	cacheCleanRun = trimRun{command: "./le scratch clean", limit: cleanTimeout}
)

// limitReached answers the error a run gives when its time limit stops it at
// where. The limit is an hour, far past any measured run, so reaching it means
// a filesystem that stopped answering, and the fix is to check that device
// before running the command again.
func (run trimRun) limitReached(where string) string {
	var text textbuf.Buffer
	return text.Str("`").Str(run.command).Str("` reached its ").Str(run.limit.String()).Str(" limit ").Str(where).
		Str(", so the filesystem holding the cache stopped answering or is far slower than normal.").
		Str(" Check that device with `df -h` on the cache path, then run `").Str(run.command).
		Str("` again; the entries already removed stay removed").String()
}

// cacheEntry is one -a or -d entry found in a store.
type cacheEntry struct {
	path      string
	modified  time.Time
	bytes     int64
	directory bool
	store     int // the index of the store's target and row
}

// trimCaches trims every store in targets that a budget bounds, one pass per
// budget group, and answers one line per budget and one row per target, in
// target order. A stale cache copy is removed whole past the age floor
// (trimStaleCopy) rather than held to a budget. budgetOf answers a group's
// budget in bytes, or the refusal that keeps every store in the group
// untouched while the other groups proceed (AC-13).
//
// It is not safe to run twice at once over one store: the background child
// holds run.lock for that reason, and a foreground run beside it only costs
// removals that answer ENOENT, which count as gone.
func trimCaches(ctx context.Context, targets []cleanTarget,
	budgetOf func(budgetGroup) (int64, error), pass cachePass,
) ([]BudgetTrim, []StoreTrim) {
	rows := make([]StoreTrim, len(targets))
	for index, target := range targets {
		rows[index] = StoreTrim{Name: target.name, Path: target.path}
	}
	budgets := []BudgetTrim{}
	for index, target := range targets {
		if target.failed != "" {
			rows[index].Error = target.failed
			continue
		}
		if target.holdsKernel {
			rows[index].Skipped = target.skipped
			continue
		}
		if target.budget == pastFloor {
			trimStaleCopy(target, pass, &rows[index])
			continue
		}
		if target.budget == notTrimmed {
			rows[index].Skipped = machineCacheSkip
			if target.isCheckout {
				rows[index].Skipped = machineCacheIsCheckoutSkip
			}
			continue
		}
		entry, bounded := budgetEntry(target.budget)
		if !bounded {
			rows[index].Error = "declares no budget group, so the trim cannot bound it"
			continue
		}
		if slices.ContainsFunc(budgets, func(budget BudgetTrim) bool { return budget.Key == entry.Key }) {
			continue
		}
		line := BudgetTrim{Key: entry.Key}
		budget, err := budgetOf(target.budget)
		if err != nil {
			line.Refused = err.Error()
			refuseGroup(targets, target.budget, line.Refused, rows)
			budgets = append(budgets, line)
			continue
		}
		line.Budget = budget
		entries := collectGroup(ctx, targets, target.budget, rows, pass.run)
		removeOldest(ctx, entries, pass, &line, rows)
		budgets = append(budgets, line)
	}
	return budgets, rows
}

// refuseGroup refuses every store of a group whose budget did not parse.
func refuseGroup(targets []cleanTarget, group budgetGroup, reason string, rows []StoreTrim) {
	for index, target := range targets {
		if target.budget == group && !target.holdsKernel {
			rows[index].Refused = reason
		}
	}
}

// collectGroup walks every store of one group and answers their entries as
// one list, filling each row's size. A store reached twice, through a linked
// cache/ or any other alias, is compared by real path and walked once, so the
// union counts it once (AC-7).
//
// A store root is walked only when it is an absolute path to a real
// directory. A relative path, which a root that failed to resolve would give,
// is refused: walked, it would trim whatever directory le happened to run in. A root that is itself a symbolic
// link is refused too, so no link can lead the trim outside the store; a link
// in a PARENT, such as a linked cache/, is how the stores are laid out and is
// resolved rather than refused.
func collectGroup(ctx context.Context, targets []cleanTarget, group budgetGroup,
	rows []StoreTrim, run trimRun,
) []cacheEntry {
	seen := map[string]string{}
	var entries []cacheEntry
	for index, target := range targets {
		// A store holding a kernel cache is never walked, even when another
		// store of its group is what brought the trim here.
		if target.budget != group || target.holdsKernel {
			continue
		}
		if !filepath.IsAbs(target.path) {
			rows[index].Refused = "is not an absolute path, so the trim will not walk it"
			continue
		}
		info, err := os.Lstat(target.path)
		if errors.Is(err, fs.ErrNotExist) {
			rows[index].Skipped = absentStoreSkip
			continue
		}
		if err != nil {
			rows[index].Error = err.Error()
			continue
		}
		if info.Mode()&fs.ModeSymlink != 0 {
			rows[index].Refused = "is a symbolic link; the trim walks only a real directory, so no link can lead it outside the store"
			continue
		}
		if !info.IsDir() {
			rows[index].Refused = "is not a directory"
			continue
		}
		real, err := filepath.EvalSymlinks(target.path)
		if err != nil {
			rows[index].Error = err.Error()
			continue
		}
		if first, ok := seen[real]; ok {
			rows[index].Skipped = "the same directory as the " + first + " cache, counted once"
			continue
		}
		seen[real] = target.name

		found, err := walkGoFormatCache(ctx, real, index, run)
		if err != nil {
			rows[index].Error = err.Error()
			continue
		}
		for _, entry := range found {
			rows[index].SizeBefore += entry.bytes
		}
		rows[index].SizeAfter = rows[index].SizeBefore
		entries = append(entries, found...)
	}
	return entries
}

// removeOldest removes entries oldest mtime first, across every store of the
// group, until their combined size is at or under the budget. A union exactly
// at the budget loses nothing. It stops at the first entry younger than the
// floor, because every entry after it in mtime order is younger still, and
// the budget line then says how many bytes the floor kept (AC-4).
//
// An entry a build used since the walk is kept. One that is already gone (ENOENT: a peer trim or Go's own trim got
// there first) counts as freed, not as removed by this run. A directory entry
// that gains a file while it is removed (ENOTEMPTY) is a live writer, which
// is contention and not failure, and the next trim retries it (AC-17).
func removeOldest(ctx context.Context, entries []cacheEntry, pass cachePass, line *BudgetTrim, rows []StoreTrim) {
	var total int64
	for _, entry := range entries {
		total += entry.bytes
	}
	line.SizeBefore = total
	line.SizeAfter = total
	if total <= line.Budget {
		return
	}

	slices.SortFunc(entries, compareEntryAge)
	contended := make([]int, len(rows))
	for position, entry := range entries {
		if total <= line.Budget {
			break
		}
		if pass.now.Sub(entry.modified) < pass.floor {
			line.Unmet = youngerThanFloor(entries[position:], pass)
			break
		}
		if ctx.Err() != nil {
			line.Error = pass.run.limitReached("while removing entries, and stopped")
			break
		}
		if refreshed(entry) {
			continue
		}
		err := pass.remove(entry.path, entry.directory)
		switch {
		case err == nil:
			total -= entry.bytes
			rows[entry.store].SizeAfter -= entry.bytes
			rows[entry.store].EntriesRemoved++
			line.EntriesRemoved++
		case errors.Is(err, fs.ErrNotExist):
			total -= entry.bytes
			rows[entry.store].SizeAfter -= entry.bytes
		case isWriterRace(err):
			contended[entry.store]++
		default:
			if rows[entry.store].Error == "" {
				rows[entry.store].Error = err.Error()
			}
		}
	}
	line.SizeAfter = total
	for store, count := range contended {
		if count == 0 {
			continue
		}
		var text textbuf.Buffer
		rows[store].Contended = text.Int(int64(count)).Str(" directory entries gained files while being removed; the next trim retries them").String()
	}
}

// refreshed answers whether a go command used the entry after the walk read its
// mtime. An entry that is gone, or that cannot be read, was not: its removal
// then answers for it.
func refreshed(entry cacheEntry) bool {
	info, err := os.Lstat(entry.path)
	return err == nil && info.ModTime().After(entry.modified)
}

// compareEntryAge orders entries oldest mtime first, and by path between
// equal mtimes so a run is reproducible.
func compareEntryAge(first, second cacheEntry) int {
	if order := first.modified.Compare(second.modified); order != 0 {
		return order
	}
	return strings.Compare(first.path, second.path)
}

// youngerThanFloor says how many bytes the floor kept, over entries that are
// all younger than it.
func youngerThanFloor(young []cacheEntry, pass cachePass) string {
	var bytes int64
	for _, entry := range young {
		bytes += entry.bytes
	}
	var text textbuf.Buffer
	text.Int(bytes).Str(" bytes (").Str(gibibytes(bytes)).Str(") are younger than the ").
		Str(pass.floor.String()).Str(" floor, which no trim removes")
	if pass.why != "" {
		text.Str("; ").Str(pass.why)
	}
	return text.String()
}

// walkGoFormatCache answers every -a and -d entry in the 256 two-hex-digit
// subdirectories of the cache at root, and nothing else. Nothing is followed
// through a symbolic link: a subdirectory that is a link is not walked, and an
// entry that is a link is measured and removed as the link itself.
//
// The answer holds one element per entry, which the filesystem bounds; at
// about a hundred bytes each, a cache of a million entries costs a hundred
// megabytes in the child for the length of its run.
func walkGoFormatCache(ctx context.Context, root string, store int, run trimRun) ([]cacheEntry, error) {
	var entries []cacheEntry
	for high := range len(hexDigits) {
		for low := range len(hexDigits) {
			if ctx.Err() != nil {
				return nil, errors.New(run.limitReached("while walking " + root))
			}
			subdirectory := filepath.Join(root, string([]byte{hexDigits[high], hexDigits[low]}))
			found, err := walkCacheSubdirectory(subdirectory, store)
			if err != nil {
				return nil, err
			}
			entries = append(entries, found...)
		}
	}
	return entries, nil
}

// walkCacheSubdirectory answers the entries of one subdirectory. An absent
// one holds none, and a name that is not a real directory is not a cache
// subdirectory at all.
func walkCacheSubdirectory(subdirectory string, store int) ([]cacheEntry, error) {
	info, err := os.Lstat(subdirectory)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, nil
	}
	listing, err := os.ReadDir(subdirectory)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}

	var entries []cacheEntry
	for _, item := range listing {
		name := item.Name()
		if !isCacheEntryName(name) {
			continue
		}
		entryInfo, err := item.Info()
		if errors.Is(err, fs.ErrNotExist) {
			continue // a peer removed it between the listing and the stat
		}
		if err != nil {
			return nil, err
		}
		path := filepath.Join(subdirectory, name)
		entry := cacheEntry{path: path, modified: entryInfo.ModTime(), directory: entryInfo.IsDir(), store: store}
		if entry.directory {
			entry.bytes, err = treeBytes(path)
		} else {
			entry.bytes, err = allocatedBytes(entryInfo)
		}
		if err != nil {
			return nil, err
		}
		entries = append(entries, entry)
	}
	return entries, nil
}

// isCacheEntryName answers whether a name is one Go's own trim removes.
func isCacheEntryName(name string) bool {
	if strings.HasSuffix(name, actionEntrySuffix) {
		return true
	}
	return strings.HasSuffix(name, outputEntrySuffix)
}

// treeBytes answers the allocated size of a directory entry and everything
// under it, without following a symbolic link. A file that vanishes during
// the walk counts as nothing.
func treeBytes(root string) (int64, error) {
	var total int64
	err := filepath.WalkDir(root, func(path string, item fs.DirEntry, walkErr error) error {
		if errors.Is(walkErr, fs.ErrNotExist) {
			return nil
		}
		if walkErr != nil {
			return walkErr
		}
		info, err := item.Info()
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		size, err := allocatedBytes(info)
		if err != nil {
			return err
		}
		total += size
		return nil
	})
	return total, err
}

// allocatedBytes answers the space a file takes on its device. A filesystem
// that reports no block count is an error, never a size of zero, because a
// zero would let the store pass its budget unmeasured.
func allocatedBytes(info fs.FileInfo) (int64, error) {
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return 0, fmt.Errorf("%s: the filesystem reports no allocated size", info.Name())
	}
	return stat.Blocks * statBlockBytes, nil
}

// removeCacheEntry removes one entry: a file with Remove, an executable's
// directory with RemoveAll, which answers ENOTEMPTY when a writer adds a file
// while it runs.
func removeCacheEntry(path string, directory bool) error {
	if directory {
		return os.RemoveAll(path)
	}
	return os.Remove(path)
}

// trimStaleCopy removes the stale cache copy at target whole once the repair
// stamp in its name is older than the age floor, and records the outcome in
// row. A younger copy is kept, counted as one kept: a build that was running
// when the repair moved cache/ aside may still be reading it. A removal that
// answers ENOENT counts as gone, as a cache entry's does.
func trimStaleCopy(target cleanTarget, pass cachePass, row *StoreTrim) {
	age, err := staleCopyAge(target.path, pass.now)
	if err != nil {
		row.Error = err.Error()
		return
	}
	bytes, err := treeBytes(target.path)
	if err != nil {
		row.Error = err.Error()
		return
	}
	row.SizeBefore = bytes
	row.SizeAfter = bytes
	if age < pass.floor {
		row.Kept = 1
		return
	}
	if err := pass.remove(target.path, true); err != nil && !errors.Is(err, fs.ErrNotExist) {
		row.Error = err.Error()
		return
	}
	row.SizeAfter = 0
	row.EntriesRemoved = 1
}
