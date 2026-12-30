// Design: docs/contributing/running-commands.md -- "When the disk is full", relieving a disk on a schedule
// Overview: actions.go -- the action table that declares `le scratch relieve`
// Related: storetrim.go -- the store trim, the first step
// Related: cacheclean.go -- both modes of scratch clean, the second and third steps
//
// This file is what a scheduled job runs every few minutes, so one command
// decides what may be removed and the schedule holds only the time and the
// size. It costs one statfs while the disk has room.
package scratch

import (
	"errors"
	"os"

	"github.com/ze-software/ze/internal/core/diskspace"
	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	gotoolchain "github.com/ze-software/ze/internal/le/go/toolchain"
	leaction "github.com/ze-software/ze/internal/le/le/action"
	lepath "github.com/ze-software/ze/internal/le/le/path"
)

// The words of the action.
const (
	relieveVerb  = "relieve"
	belowKeyword = "below"
)

// otherFilesFill ends the report of a relief that has run out of caches.
const otherFilesFill = "Other files fill this disk; find them with `du -xhd1 ~ | sort -h`"

// ReliefReport is the answer of one relief: the free space it was asked to
// keep, what the cache device held before and after, the report of each step
// that ran, in the order they run, and why the device is still short when it
// is. No step ran when the device had room.
type ReliefReport struct {
	Path       string       `json:"path"`
	Below      int64        `json:"below"`
	FreeBefore int64        `json:"free-before"`
	FreeAfter  int64        `json:"free-after"`
	Trim       *trimReport  `json:"trim,omitempty"`
	Clean      *CleanReport `json:"clean,omitempty"`
	Empty      *CleanReport `json:"empty,omitempty"`
	Urgent     *UrgentTrim  `json:"urgent,omitempty"`
	Short      string       `json:"short,omitempty"`
	Skipped    string       `json:"skipped,omitempty"`
	Error      string       `json:"error,omitempty"`
}

// Text renders the free space, then the report of each step that ran.
func (r ReliefReport) Text() string {
	var text textbuf.Buffer
	text.Reset()
	if r.Skipped != "" {
		return text.Str("SKIP ").Str(r.Skipped).Byte('\n').String()
	}
	text.Str("free on ").Str(r.Path).Str(": ").Str(gibibytes(r.FreeBefore)).Str(", asked to keep ").Str(gibibytes(r.Below))
	if r.Trim == nil && r.Error == "" {
		return text.Str("; nothing to do\n").String()
	}
	text.Byte('\n')
	if r.Trim != nil {
		text.Str("step 1, trim the stores:\n").Str(r.Trim.Text())
	}
	if r.Clean != nil {
		text.Str("step 2, remove old cache entries:\n").Str(r.Clean.Text())
	}
	if r.Empty != nil {
		text.Str("step 3, empty the caches:\n").Str(r.Empty.Text())
	}
	if r.Urgent != nil {
		text.Str("step 4, remove the oldest entries under the running builds:\n").Str(r.Urgent.Text())
	}
	if r.Error != "" {
		return text.Str("ERROR ").Str(r.Error).Byte('\n').String()
	}
	text.Str("free now: ").Str(gibibytes(r.FreeAfter)).Byte('\n')
	if r.Short != "" {
		text.Str("still short: ").Str(r.Short).Byte('\n')
	}
	return text.String()
}

// reliefPass is what one relief calls. A test replaces each one.
type reliefPass struct {
	free   func(path string) (uint64, error)
	trim   func() (trimReport, int)
	clean  func(cleanMode) (CleanReport, int)
	urgent func(need int64) UrgentTrim
}

// RelieveBelow runs safe cache relief for root down to belowBytes free and
// returns any non-retryable error. Registered with job.RegisterDiskRelief so
// job admission does not import scratch.
func RelieveBelow(root string, belowBytes int64) error {
	if !lepath.IsCheckout(root) {
		return nil
	}
	manager := New(root, os.Environ())
	report, code := relieve(gotoolchain.GoCache(root), belowBytes, reliefPass{
		free:   diskspace.Free,
		trim:   func() (trimReport, int) { return trimStores(root, env.Get(storeTrimEntry.Key)) },
		clean:  manager.CleanCaches,
		urgent: manager.urgentTrim,
	})
	if report.Error != "" {
		return errors.New(report.Error)
	}
	if code != 0 && report.Short != "" {
		return errors.New(report.Short)
	}
	return nil
}

// runRelieve is `le scratch relieve below <size>`.
func runRelieve(arguments leaction.Arguments) (any, int) {
	below, err := parseBudget(belowKeyword, arguments.One(belowKeyword))
	if err != nil {
		leaction.ReportError(opererr.Wrap(err, "the size after `below` cannot be used",
			"it says how much free space to keep, and is a whole number with M or G",
			"./le scratch relieve below 28G"))
		return nil, 2
	}
	root, err := checkoutRoot()
	if err != nil {
		leaction.ReportError(opererr.Wrap(err, "the caches to relieve cannot be found",
			"they belong to a Ze checkout, and the current directory leads to none",
			"cd to the Ze checkout, the directory that holds go.mod and feature-gates.txt, and run it again"))
		return nil, 1
	}
	// The trim skips such a root by itself; the two cleans do not, and a
	// schedule must never empty caches on behalf of another repository.
	if !lepath.IsCheckout(root) {
		return ReliefReport{Skipped: notCheckoutSkip(root)}, 0
	}
	manager := New(root, os.Environ())
	return relieve(gotoolchain.GoCache(root), below, reliefPass{
		free:   diskspace.Free,
		trim:   func() (trimReport, int) { return trimStores(root, env.Get(storeTrimEntry.Key)) },
		clean:  manager.CleanCaches,
		urgent: manager.urgentTrim,
	})
}

// relieve frees the device that holds path until it has below bytes free, by
// the least costly step that is enough, reading the device again after each:
//
//  1. The store trim: what no process uses, and the caches down to their
//     budgets.
//  2. scratch clean: every cache entry past the age floor, whatever the
//     budget. Safe while builds run, like the first.
//  3. scratch clean all: every cache whole, when that is worth a cold build
//     (worthEmptying). It refuses while any process may be reading one, and
//     the next scheduled run tries again. That refusal is one look at the
//     process table, so a build started during the empty can still lose an
//     entry.
//  4. When a running build stopped step 3 and less than urgentFree is left:
//     the oldest Go cache entries past urgentEntryAge, builds or not, until
//     the device has below free.
//
// It answers 1 when a step failed, or when the device is still short and le
// has nothing left worth removing. Waiting for a running build is neither:
// exit 0, with the reason in the report.
func relieve(path string, below int64, pass reliefPass) (ReliefReport, int) {
	report := ReliefReport{Path: path, Below: below}
	enough := func() bool {
		free, err := pass.free(path)
		if err != nil {
			report.Error = err.Error()
			return false
		}
		report.FreeAfter = int64(free) //nolint:gosec // a free-space count never exceeds the signed range on any device this runs on
		return report.FreeAfter >= below
	}

	roomy := enough()
	report.FreeBefore = report.FreeAfter
	if report.Error != "" {
		return report, 1
	}
	if roomy {
		return report, 0
	}

	trimmed, code := pass.trim()
	report.Trim = &trimmed
	roomy = enough()
	if report.Error != "" {
		return report, 1
	}
	if roomy {
		return report, code
	}

	cleaned, cleanCode := pass.clean(cleanOldEntries)
	report.Clean = &cleaned
	code = max(code, cleanCode)
	roomy = enough()
	if report.Error != "" {
		return report, 1
	}
	if roomy {
		return report, code
	}

	// A failed step 2 did not size every cache, so it cannot rule step 3 out.
	if cleanCode == 0 && !worthEmptying(report.FreeAfter, below, cleaned) {
		report.Short = "emptying the caches would free too little to be worth a cold build. " + otherFilesFill
		return report, 1
	}
	emptied, emptyCode := pass.clean(cleanEverything)
	report.Empty = &emptied
	if len(emptied.Users) != 0 {
		report.Short = "a running build may be reading the caches, so they were not emptied; the next run tries again"
		if report.FreeAfter >= urgentFree {
			return report, code
		}
		urgent := pass.urgent(below - report.FreeAfter)
		report.Urgent = &urgent
		roomy = enough()
		if report.Error != "" {
			return report, 1
		}
		if urgent.Error != "" {
			return report, 1
		}
		if roomy {
			report.Short = ""
		}
		return report, code
	}
	code = max(code, emptyCode)
	roomy = enough()
	if report.Error != "" {
		return report, 1
	}
	if roomy {
		return report, code
	}
	if emptyCode != 0 {
		report.Short = "the caches were not all emptied, for the reason step 3 gives above"
		return report, 1
	}
	report.Short = "le has nothing left to remove. " + otherFilesFill
	return report, 1
}

// worthEmptying reports whether a full empty is worth the cold build it costs
// every session: it reaches below, or it at least doubles the free space. A
// device other files fill would otherwise have its caches emptied at every run
// of the schedule, for a room they can never give. cleaned is the report of
// step 2, whose kept bytes are what a full empty would remove.
func worthEmptying(free, below int64, cleaned CleanReport) bool {
	var held int64
	for _, cache := range cleaned.Caches {
		held += cache.KeptYoung
	}
	if free+held >= below {
		return true
	}
	return held >= free
}
