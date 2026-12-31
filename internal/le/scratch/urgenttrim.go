// Design: docs/contributing/running-commands.md -- "Relieving the disk on a schedule", the fourth step
// Overview: relieve.go -- the relief that runs this when the disk is almost full
// Related: cachetrim.go -- the walk and the removal it runs

package scratch

import (
	"context"
	"os"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
)

// urgentFree is the free space under which a relief stops protecting what a
// running build may still open. Every build on a full disk fails, and with
// many sessions one build is always running, so waiting for a quiet moment
// fills the disk. Raised from 5 GiB to 20 GiB after live telemetry showed
// go-cache growing at >1 GiB/min under concurrent sessions (leaving <4 min of
// runway at 5 GiB).
const urgentFree = 20 << 30

// urgentEntryAge is how old an entry must be for that removal. A build that
// looked one up before then and opens it afterwards fails once and is run again.
const urgentEntryAge = 30 * time.Minute

// UrgentTrim is what the removal took from the Go build caches.
type UrgentTrim struct {
	SizeBefore     int64  `json:"size-before"`
	SizeAfter      int64  `json:"size-after"`
	EntriesRemoved int    `json:"entries-removed"`
	Unmet          string `json:"unmet,omitempty"`
	Error          string `json:"error,omitempty"`
}

// Text renders the sizes, then what kept the removal short.
func (u UrgentTrim) Text() string {
	var text textbuf.Buffer
	text.Str("Go caches ").Str(gibibytes(u.SizeBefore)).Str(" -> ").Str(gibibytes(u.SizeAfter)).Str(", ").
		Int(int64(u.EntriesRemoved)).Str(" entries removed, oldest first. A build that fails with ").
		Str("`cache entry not found` lost one: run it again\n")
	if u.Unmet != "" {
		text.Str("  ").Str(u.Unmet).Byte('\n')
	}
	if u.Error != "" {
		text.Str("  ERROR ").Str(u.Error).Byte('\n')
	}
	return text.String()
}

// urgentTrim removes need bytes of Go build cache entries older than
// urgentEntryAge, oldest first, whatever builds run.
func (m *Manager) urgentTrim(need int64) UrgentTrim {
	return urgentTrimWith(m.Root, need, cachePass{
		now: time.Now(), floor: urgentEntryAge, remove: removeCacheEntry,
		run: trimRun{command: "./le scratch " + relieveVerb, limit: storeTrimTimeout},
	})
}

// urgentTrimWith is urgentTrim with the pass a test replaces.
func urgentTrimWith(root string, need int64, pass cachePass) UrgentTrim {
	ctx, cancel := context.WithTimeout(context.Background(), storeTrimTimeout)
	defer cancel()

	// No ambient cache is named: that one is not le's to remove from.
	targets := cleanTargets(root, os.DevNull)
	rows := make([]StoreTrim, len(targets))
	entries := collectGroup(ctx, targets, goCachesBudget, rows, pass.run)
	var held int64
	for _, entry := range entries {
		held += entry.bytes
	}
	line := BudgetTrim{Budget: max(held-need, 0)}
	removeOldest(ctx, entries, pass, &line, rows)

	urgent := UrgentTrim{
		SizeBefore: line.SizeBefore, SizeAfter: line.SizeAfter,
		EntriesRemoved: line.EntriesRemoved, Unmet: line.Unmet, Error: line.Error,
	}
	for i := range rows {
		if urgent.Error == "" {
			urgent.Error = rows[i].Error + rows[i].Refused
		}
	}
	return urgent
}
