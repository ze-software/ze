// Design: docs/architecture/bgp/on-demand-origination.md -- tag registry for on-demand route origination

package announce

import (
	"errors"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/ze-software/ze/internal/component/bgp/route"
	"github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/selector"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/textbuf"
)

func normalizeInstance(instance string) string {
	if instance == "" {
		return ""
	}
	if instance == networkinstance.DefaultName {
		return ""
	}
	return instance
}

const (
	// reportSourceBGPAnnounce identifies timed-announcement report bus events.
	// cmd/announce runs strictly in-daemon as RPC handlers on pluginserver.Server
	// (never as a forked SDK plugin), so it raises directly on the daemon report bus.
	reportSourceBGPAnnounce = "bgp-announce"

	// timedWithdrawFallbackFix keeps the report Fix within report.FixMax when
	// the selector or NLRI string would exceed the bus bound.
	timedWithdrawFallbackFix = "ze show errors"
)

// announceLogger reports what a caller cannot be told: a timer-driven withdraw
// the wire refused.
var announceLogger = slogutil.LazyLoggerWithDesc("bgp.announce", "BGP on-demand route announcement commands")

// tagEntry is a tracked on-demand announcement in the tag registry.
type tagEntry struct {
	ID              uint64
	NetworkInstance string
	TagKey          string
	TagValue        string
	Family          string
	Selector        *selector.Selector
	Batch           types.NLRIBatch
	CreatedAt       time.Time
	ExpiresAt       *time.Time
	Source          string
	// Sender is who made this announcement: an attached process, or the
	// operator. The withdraw that retracts it carries the same sender, so a
	// timed announce expires under the permission that placed it rather than
	// under the daemon's own authority (reactor/send_permission.go).
	Sender plugin.Sender

	timer *time.Timer
}

// withdrawer is the function the registry calls to withdraw routes on the wire.
// sender is the identity the announcement was made under; see tagEntry.Sender.
type withdrawer func(sel *selector.Selector, batch types.NLRIBatch, sender plugin.Sender) error

// Registry tracks on-demand announcements by tag key+value.
type Registry struct {
	mu       sync.Mutex
	entries  map[uint64]*tagEntry
	nextID   atomic.Uint64
	withdraw withdrawer
	nowFunc  func() time.Time
}

// NewRegistry creates a tag registry with the given withdraw function.
func NewRegistry(withdraw withdrawer) *Registry {
	r := &Registry{
		entries:  make(map[uint64]*tagEntry),
		withdraw: withdraw,
		nowFunc:  time.Now,
	}
	r.nextID.Store(1)
	return r
}

// Announce registers a tagged announcement in the default network instance and
// returns its entry ID.
func (r *Registry) Announce(key, value string, sel *selector.Selector, batch types.NLRIBatch, source string, sender plugin.Sender, duration time.Duration) (uint64, error) { //nolint:gocritic // hugeParam: the registry stores its own copy of the batch for the timed withdrawal, apart from the caller's.
	return r.AnnounceInInstance("", key, value, sel, batch, source, sender, duration)
}

// AnnounceInInstance registers a tagged announcement scoped to instance ("" or
// "default" normalizes to default) and returns its entry ID.
func (r *Registry) AnnounceInInstance(instance, key, value string, sel *selector.Selector, batch types.NLRIBatch, source string, sender plugin.Sender, duration time.Duration) (uint64, error) { //nolint:gocritic // hugeParam: the registry stores its own copy of the batch for the timed withdrawal, apart from the caller's.
	id := r.nextID.Add(1) - 1

	entry := &tagEntry{
		ID:              id,
		NetworkInstance: normalizeInstance(instance),
		TagKey:          key,
		TagValue:        value,
		Family:          batch.Family.String(),
		Selector:        sel,
		Batch:           batch,
		CreatedAt:       r.nowFunc(),
		Source:          source,
		Sender:          sender,
	}

	r.mu.Lock()
	r.entries[id] = entry
	if duration > 0 {
		expires := entry.CreatedAt.Add(duration)
		entry.ExpiresAt = &expires
		entry.timer = time.AfterFunc(duration, func() {
			r.withdrawEntryByTimer(id)
		})
	}

	r.mu.Unlock()

	return id, nil
}

// withdrawMatchingInInstance withdraws every entry in instance that the peer
// filter and the predicate both accept, and answers how many it withdrew.
//
// peer is the selector the operator typed after `send bgp`. Every send form
// registers RequiresSelector, so it is never empty on the command path. It is
// compared against the selector each announcement was MADE with, rather than
// resolved against the peer table.
//
// An entry records the fan-out it went to. So `send bgp 192.0.2.9 withdraw all`
// asks
// for the announcements sent to that fan-out and nothing else, and an operator
// who names a peer that received nothing withdraws nothing.
//
// The removal happens under the lock and the wire withdraw happens after it, so
// a slow or refusing peer never holds the registry.
func (r *Registry) withdrawMatchingInInstance(instance, peer string, match func(*tagEntry) bool) (int, error) {
	inst := normalizeInstance(instance)
	r.mu.Lock()
	var matched []*tagEntry
	for _, e := range r.entries {
		if e.NetworkInstance != inst {
			continue
		}
		if peer != "" && e.Selector.String() != peer {
			continue
		}
		if !match(e) {
			continue
		}
		matched = append(matched, e)
	}
	for _, e := range matched {
		r.removeEntryLocked(e)
	}
	r.mu.Unlock()

	return r.withdrawEntries(matched)
}

// An entry the operator gave no tag is held for its lifetime alone, and it is
// reached by ID or by `withdraw tag *`, never by a tag. Both predicates below
// refuse an empty key rather than comparing it, because an empty key compares
// EQUAL to every untagged entry: a key that arrived empty would otherwise
// withdraw the whole untagged set, which is what `*` is for and what a tag
// spelling must not become.
func taggedAs(e *tagEntry, key string) bool { return key != "" && e.TagKey == key }

// withdrawTag withdraws the default-instance entries carrying one tag key and
// one tag value.
func (r *Registry) withdrawTag(peer, key, value string) (int, error) {
	return r.withdrawTagInInstance("", peer, key, value)
}

// withdrawTagInInstance withdraws the entries in instance carrying one tag key
// and one tag value.
func (r *Registry) withdrawTagInInstance(instance, peer, key, value string) (int, error) {
	return r.withdrawMatchingInInstance(instance, peer, func(e *tagEntry) bool {
		return taggedAs(e, key) && e.TagValue == value
	})
}

// withdrawTagKey withdraws every default-instance entry under a tag key,
// whatever its value.
func (r *Registry) withdrawTagKey(peer, key string) (int, error) {
	return r.withdrawTagKeyInInstance("", peer, key)
}

// withdrawTagKeyInInstance withdraws every entry in instance under a tag key,
// whatever its value.
func (r *Registry) withdrawTagKeyInInstance(instance, peer, key string) (int, error) {
	return r.withdrawMatchingInInstance(instance, peer, func(e *tagEntry) bool { return taggedAs(e, key) })
}

// withdrawAll withdraws every default-instance entry the registry holds.
//
// It answers both `withdraw all` and `withdraw tag *`. Those two name one set
// rather than two. An announcement enters the registry only when the operator
// gave it a tag (announceAndTrack), so every tracked announcement is a tagged
// one. A second function for the tagged subset would differ from this one in
// name only.
func (r *Registry) withdrawAll(peer string) (int, error) {
	return r.withdrawAllInInstance("", peer)
}

// withdrawAllInInstance withdraws every entry in instance the registry holds.
func (r *Registry) withdrawAllInInstance(instance, peer string) (int, error) {
	return r.withdrawMatchingInInstance(instance, peer, func(*tagEntry) bool { return true })
}

// withdrawEntryByID withdraws a single default-instance entry by ID.
//
// peer narrows the same way it does for every other form. An id whose
// announcement went to a different fan-out is reported as not found. A scoped
// withdraw therefore never reaches an announcement the operator did not name.
//
// The second result reports a withdraw the wire refused. The entry has already
// been dropped from the registry by then, so a discarded error left the route on
// the peer while `show announcements` said it was gone. That became reachable
// when the send permission made a withdraw refusable: a reload that removes a
// peer's attach block turns every later withdraw for that peer into a refusal
// (reactor/send_permission.go).
func (r *Registry) withdrawEntryByID(peer string, id uint64) (found bool, err error) {
	return r.withdrawEntryByIDInInstance("", peer, id)
}

// withdrawEntryByIDInInstance withdraws a single entry by ID within instance.
func (r *Registry) withdrawEntryByIDInInstance(instance, peer string, id uint64) (found bool, err error) {
	inst := normalizeInstance(instance)
	r.mu.Lock()
	e, ok := r.entries[id]
	if ok && e.NetworkInstance != inst {
		ok = false
	}
	if ok && peer != "" && e.Selector.String() != peer {
		ok = false
	}
	if ok {
		r.removeEntryLocked(e)
	}
	r.mu.Unlock()

	if !ok {
		return false, nil
	}

	err = r.withdraw(e.Selector, e.Batch, e.Sender)
	if errors.Is(err, route.ErrWithdrawHeldForRIB) {
		// The RIB's selected route holds the prefix on the peer with no direct
		// route standing there, so the withdrawal was held back to preserve the
		// RIB's route. The registry entry is retracted either way.
		announceLogger().Info("withdraw held back for RIB selected route", "id", id, "error", err)
		return true, nil
	}
	return true, err
}

// listFilter controls which entries List returns.
type listFilter struct {
	NetworkInstance string
	InstanceScoped  bool
	TagKey          string
	TagValue        string
	Selector        string
	Family          string
}

// List returns entries matching the filter. Empty filter fields match everything.
func (r *Registry) List(f listFilter) []*tagEntry {
	filterInst := f.InstanceScoped
	if f.NetworkInstance != "" {
		filterInst = true
	}
	wantInst := normalizeInstance(f.NetworkInstance)

	r.mu.Lock()
	defer r.mu.Unlock()

	var result []*tagEntry
	for _, e := range r.entries {
		if filterInst && e.NetworkInstance != wantInst {
			continue
		}
		if f.TagKey != "" && !taggedAs(e, f.TagKey) {
			continue
		}
		if f.TagValue != "" && e.TagValue != f.TagValue {
			continue
		}
		if f.Selector != "" && e.Selector.String() != f.Selector {
			continue
		}
		if f.Family != "" && e.Family != f.Family {
			continue
		}
		result = append(result, e)
	}
	return result
}

// Len returns the number of tracked entries.
func (r *Registry) Len() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.entries)
}

func (r *Registry) removeEntryLocked(e *tagEntry) {
	if e.timer != nil {
		e.timer.Stop()
	}
	delete(r.entries, e.ID)
}

// withdrawEntryByTimer retracts an announcement whose duration has run out.
//
// It runs on a timer goroutine, so there is nobody to return an error to and the
// refusal is REPORTED instead. Losing it is what makes this the worst of the two
// paths: the entry is already gone from the registry, nothing will retry, and
// the route stays on the peer for the life of the session with every operator
// view agreeing it was withdrawn. A withdraw became refusable when the send
// permission landed, and a reload that restricts the peer's bus filter between
// the announce and the expiry is enough to reach it.
func (r *Registry) withdrawEntryByTimer(id uint64) {
	r.mu.Lock()
	e, ok := r.entries[id]
	if ok {
		r.removeEntryLocked(e)
	}
	r.mu.Unlock()

	if !ok {
		return
	}
	if err := r.withdraw(e.Selector, e.Batch, e.Sender); err != nil {
		sel := selectorLabel(e.Selector)
		if errors.Is(err, route.ErrWithdrawHeldForRIB) {
			announceLogger().Info("timed announcement withdrawal held back for RIB selected route",
				"id", id, "tag", e.TagKey, "value", e.TagValue,
				"selector", sel, "family", e.Family,
				"process", e.Sender.String(), "error", err)
			return
		}
		fix := timedWithdrawFix(e)
		subject := timedWithdrawSubject(id, e)
		var msg textbuf.Buffer
		msg.Str("Timed BGP announcement ").Uint(id).Str(" (").Str(e.Family).
			Str(" on ").Str(sel).Str(") expired, but its automatic withdrawal was refused: ").
			Err(err).Str(". The route may still be advertised on the peer and is no longer tracked.")
		report.RaiseErrorFixInInstance(e.NetworkInstance, reportSourceBGPAnnounce, codeDoctorBGPTimedWithdrawRefused,
			subject, report.FitMessage(msg.String()), fix)
		announceLogger().Error("timed announcement expired but its withdraw was refused",
			"code", codeDoctorBGPTimedWithdrawRefused,
			"id", id, "tag", e.TagKey, "value", e.TagValue,
			"selector", sel, "family", e.Family,
			"process", e.Sender.String(), "err", err,
			"effect", "the route may still be on the peer, and this announcement is no longer tracked",
			"action", "check the peer's bus filter still allows bgp:update from this endpoint, then withdraw the prefix by hand",
			"fix", fix)
	}
}

// selectorLabel returns the selector's textual form or "*" when nil or empty.
func selectorLabel(sel *selector.Selector) string {
	if sel == nil {
		return "*"
	}
	s := sel.String()
	if s == "" {
		return "*"
	}
	return s
}

// timedWithdrawFix builds the operator command to manually withdraw e's route
// after its timed entry has already been dropped from the tag registry.
func timedWithdrawFix(e *tagEntry) string {
	sel := selectorLabel(e.Selector)
	nlris := make([]string, 0, len(e.Batch.NLRIs))
	for _, n := range e.Batch.NLRIs {
		if n != nil {
			nlris = append(nlris, n.String())
		}
	}
	if len(nlris) > 0 {
		cmd := buildWithdrawUpdateCmd(sel, e.Batch.Family, nlris)
		if len(cmd) <= report.FixMax {
			return cmd
		}
		cmd = buildWithdrawUpdateCmd(sel, e.Batch.Family, nlris[:1])
		if len(cmd) <= report.FixMax {
			return cmd
		}
		return timedWithdrawFallbackFix
	}
	var tb textbuf.Buffer
	cmd := tb.Str("ze send bgp ").Str(sel).Str(" withdraw all").String()
	if len(cmd) <= report.FixMax {
		return cmd
	}
	return timedWithdrawFallbackFix
}

// buildWithdrawUpdateCmd formats a manual `ze send bgp ... update text ... del` command.
func buildWithdrawUpdateCmd(sel string, fam family.Family, nlris []string) string {
	var tb textbuf.Buffer
	tb.Str("ze send bgp ").Str(sel).Str(" update text ")
	if fam == family.IPv4Unicast {
		tb.Str("nlri del ")
	} else {
		tb.Str("mp ").Str(fam.String()).Str(" del ")
	}
	tb.Str(textbuf.Join(nlris, " "))
	return tb.String()
}

// timedWithdrawSubject builds a bounded report subject for a refused timed withdrawal.
func timedWithdrawSubject(id uint64, e *tagEntry) string {
	sel := selectorLabel(e.Selector)
	var tb textbuf.Buffer
	tb.Str(sel)
	if len(e.Batch.NLRIs) > 0 && e.Batch.NLRIs[0] != nil {
		tb.Byte(' ').Str(e.Batch.NLRIs[0].String())
	} else {
		tb.Str(" announcement ").Uint(id)
	}
	return fitReportSubject(tb.String())
}

// fitReportSubject truncates s to report.SubjectMax on a UTF-8 rune boundary.
func fitReportSubject(s string) string {
	if len(s) <= report.SubjectMax {
		return s
	}
	cut := report.SubjectMax
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut]
}

func (r *Registry) withdrawEntries(entries []*tagEntry) (int, error) {
	var lastErr error
	for _, e := range entries {
		err := r.withdraw(e.Selector, e.Batch, e.Sender)
		if err == nil {
			continue
		}
		if errors.Is(err, route.ErrWithdrawWithheld) {
			// The connection had advertised nothing, so the withdrawal named no
			// route and none was written (RFC 4271 Section 4.3). The entry is
			// retracted either way, so the command SUCCEEDED. The reason is
			// named here because this answer carries no warning field.
			announceLogger().Info("withdraw withheld", "error", err)
			continue
		}
		if errors.Is(err, route.ErrWithdrawHeldForRIB) {
			// The RIB's selected route holds the prefix on the peer with no
			// direct route standing there, so the withdrawal was held back to
			// preserve the RIB's route. The entry is retracted either way, so
			// the command SUCCEEDED.
			announceLogger().Info("withdraw held back for RIB selected route", "error", err)
			continue
		}
		lastErr = err
	}
	return len(entries), lastErr
}
