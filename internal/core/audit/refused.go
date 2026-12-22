// Design: docs/architecture/core-design.md -- audit component
// Overview: audit.go -- Log.Record, which routes a refused login here
// Related: store.go -- recordFile, the file each retention writes
// Related: move.go -- the refused logins an older Ze kept with the changes

package audit

import (
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	// refusedLoginsMax is how many refused logins the log keeps.
	refusedLoginsMax = 1000

	// refusedLoginsPerWindow bounds how many refused logins of one surface are
	// kept, and so how many times their file is written for it, in one
	// refusedLoginsWindow. Every client of that surface shares it: a limit per
	// client would still let many clients force one write each.
	refusedLoginsPerWindow = 20
	refusedLoginsWindow    = time.Minute

	// refusedActorMaxOctets bounds the offered username kept in a refused
	// login. The client chooses that text before it has logged in, and SSH
	// accepts one of many kilobytes.
	refusedActorMaxOctets = 128
)

// refusedLogins holds the refused logins of a Log and the budgets that bound
// what they cost. NOT safe for concurrent use: Log.mu guards it.
type refusedLogins struct {
	file recordFile

	// budgets is keyed by audit surface. Ze's own code names the surface and a
	// client cannot, so the map stays as small as the list of surfaces.
	budgets map[string]*surfaceBudget
}

// surfaceBudget is what one surface spent of refusedLoginsPerWindow, so a flood
// on one surface leaves every other its own.
type surfaceBudget struct {
	windowStart time.Time
	kept        int // refused logins kept in this window

	unlisted   int    // refused logins of this window that were only counted
	detailBase string // Detail of the newest entry before the count was added

	// countUnwritten marks a count that changed after the file was last
	// written. settle writes it once the window is over.
	countUnwritten bool
}

// admit reports whether a refused login on surface at now is kept as its own
// entry. Past the surface's budget it answers false and counts the refusal on
// the newest kept entry of that surface, so `show audit` still says how many
// there were. The count reaches the disk with the first record of another kind
// after the window (settle), or with the next refused login that is kept.
func (r *refusedLogins) admit(surface string, now time.Time) bool {
	budget, known := r.budgets[surface]
	if !known {
		budget = &surfaceBudget{}
		r.budgets[surface] = budget
	}
	if budget.over(now) {
		// The count of the old window is on its entry already, and the caller
		// writes the file with the login admitted here.
		*budget = surfaceBudget{windowStart: now}
	}
	if budget.kept < refusedLoginsPerWindow {
		budget.kept++
		return true
	}

	newest := r.newest(surface)
	if newest == nil {
		// cut never drops the newest entry of a surface, so a spent budget has
		// one. Without it, the refusal is kept rather than lost.
		return true
	}
	if budget.unlisted == 0 {
		budget.detailBase = newest.Detail
	}
	budget.unlisted++
	budget.countUnwritten = true
	var detail textbuf.Buffer
	if budget.detailBase != "" {
		detail.Str(budget.detailBase).Str("; ")
	}
	newest.Detail = detail.Int(int64(budget.unlisted)).
		Str(" more refused logins on this surface in the same minute are counted here and not listed").String()
	return false
}

// newest answers the last refused login kept for surface, or nil when there is
// none.
func (r *refusedLogins) newest(surface string) *Entry {
	for i := range slices.Backward(r.file.entries) {
		if r.file.entries[i].Surface == surface {
			return &r.file.entries[i]
		}
	}
	return nil
}

// add appends entry and applies the bound.
func (r *refusedLogins) add(entry *Entry) {
	r.file.entries = append(r.file.entries, *entry)
	r.cut()
}

// cut drops the entries past the bound and reports whether there were any. Each
// one it drops is the oldest of the surface that holds the most, so a flood on
// one surface, however long it lasts, never pushes out the few of another.
func (r *refusedLogins) cut() bool {
	excess := len(r.file.entries) - r.file.maxEntries
	if excess <= 0 {
		return false
	}
	held := make(map[string]int)
	for i := range r.file.entries {
		held[r.file.entries[i].Surface]++
	}
	surfaces := slices.Sorted(maps.Keys(held))
	drop := make(map[string]int, len(surfaces))
	for range excess {
		largest := surfaces[0]
		for _, surface := range surfaces[1:] {
			if held[surface] > held[largest] {
				largest = surface
			}
		}
		held[largest]--
		drop[largest]++
	}
	r.file.entries = slices.DeleteFunc(r.file.entries, func(entry Entry) bool {
		if drop[entry.Surface] == 0 {
			return false
		}
		drop[entry.Surface]--
		return true
	})
	return true
}

// write mirrors the held refused logins to their file, the counts on the newest
// ones included. A write that fails stands as the file's failure and is retried,
// so no count is owed a second time.
func (r *refusedLogins) write(entry *Entry) error {
	for _, budget := range r.budgets {
		budget.countUnwritten = false
	}
	return r.file.write(entry)
}

// settle runs with a record of another kind at now. It writes the count of a
// window that is over, which a flood that stopped would otherwise leave in
// memory alone, and retries the file when its last write failed.
func (r *refusedLogins) settle(now time.Time) {
	for surface, budget := range r.budgets {
		if !budget.countUnwritten {
			continue
		}
		if !budget.over(now) {
			continue
		}
		// The error is not the record's own: it stands on the log for ze doctor
		// to report (WriteFailure), and the next record retries. One write
		// carries the count of every surface.
		r.write(&Entry{Surface: surface, Action: ActionAuthFail}) //nolint:errcheck // kept as the file's WriteFailure
		return
	}
	r.file.retry()
}

// over reports whether the window can no longer hold a record at now.
//
// A caller stamps its entry before it takes the lock, so an entry a little
// older than the window's first is ordinary. Only a step back longer than the
// window is a clock that moved, and such a window can no longer be measured.
func (b *surfaceBudget) over(now time.Time) bool {
	elapsed := now.Sub(b.windowStart)
	if elapsed < -refusedLoginsWindow {
		return true
	}
	return elapsed >= refusedLoginsWindow
}

// refusedLoginsPath answers the file refused logins are kept in, beside the
// log at path: `ze.audit.jsonl` gives `ze.audit-refused.jsonl`. An empty path
// is an in-memory log, which has no file for either.
func refusedLoginsPath(path string) string {
	// refuse-by-default: guards recordFile.write -- an empty path writes no file, as for the log itself
	if path == "" {
		return ""
	}
	ext := filepath.Ext(path)
	return strings.TrimSuffix(path, ext) + "-refused" + ext
}

// boundActor cuts an offered username to refusedActorMaxOctets, on a rune
// boundary, and marks the cut. The answer is always a new string: a caller cuts
// the username out of a credential of any length, and an entry that shared its
// memory would keep the whole credential, the secret included.
//
// A rune is at most utf8.UTFMax octets, so its start is at most three octets
// back. Text with no start there is not UTF-8, and is cut at the limit.
func boundActor(actor string) string {
	if len(actor) <= refusedActorMaxOctets {
		return strings.Clone(actor)
	}
	cut := refusedActorMaxOctets
	for back := range utf8.UTFMax {
		if utf8.RuneStart(actor[refusedActorMaxOctets-back]) {
			cut = refusedActorMaxOctets - back
			break
		}
	}
	return actor[:cut] + "..."
}
