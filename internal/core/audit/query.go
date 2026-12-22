// Design: docs/architecture/core-design.md -- audit log query and filtering
// Related: audit.go -- core types and record append

package audit

import (
	"slices"
	"time"
)

// Filter selects audit entries for queries.
type Filter struct {
	Since   time.Time
	Until   time.Time
	Action  string
	Actor   string
	Surface string
	OpID    string
	Limit   int
}

// mergeByTime answers the entries of a and b in one new slice, in the order of
// their timestamps. Entries with the same timestamp keep the order they have,
// those of a first.
//
// It sorts rather than takes the older head of the two, because neither input
// has to be in time order: each is in the order its entries were recorded, and
// a clock set back gives a later record an earlier time.
func mergeByTime(a, b []Entry) []Entry {
	merged := slices.Concat(a, b)
	slices.SortStableFunc(merged, func(x, y Entry) int { return x.Timestamp.Compare(y.Timestamp) })
	return merged
}

// Query returns audit entries matching filter, earliest timestamp first.
// Refused logins are kept apart (refused.go) and are merged here, so a reader
// sees one log.
func (l *Log) Query(filter Filter) []Entry {
	l.mu.Lock()
	defer l.mu.Unlock()

	held := mergeByTime(l.changes.entries, l.refused.file.entries)
	entries := make([]Entry, 0, len(held))
	for _, entry := range held {
		if !filter.Since.IsZero() && entry.Timestamp.Before(filter.Since) {
			continue
		}
		if !filter.Until.IsZero() && entry.Timestamp.After(filter.Until) {
			continue
		}
		if filter.Action != "" && entry.Action != filter.Action {
			continue
		}
		if filter.Actor != "" && entry.Actor != filter.Actor {
			continue
		}
		if filter.Surface != "" && entry.Surface != filter.Surface {
			continue
		}
		if filter.OpID != "" {
			if entry.OpID != filter.OpID {
				continue
			}
		}
		entries = append(entries, entry)
		if filter.Limit > 0 && len(entries) >= filter.Limit {
			break
		}
	}
	return entries
}
