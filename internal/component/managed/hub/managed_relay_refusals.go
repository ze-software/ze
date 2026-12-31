// Design: docs/architecture/fleet-config.md -- bounded hub-side audit recording for refused relay attempts
// Related: managed_relay.go -- RecordRelayRefusal and hub admission refusals
// Related: audit.go -- ManagedAuditStore and hub-wide entry visibility

package hub

import (
	"maps"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/core/clock"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/fleet"
)

// Bounds for recording command-relay attempts refused before any request is
// sent to a managed device.
const (
	// RelayRefusalHourLimit is the maximum listed refusal entries per account
	// per hour before later refusals are counted and summarized in one entry.
	RelayRefusalHourLimit = 24
	// RelayRefusalWindow is the duration of each account refusal counting window.
	RelayRefusalWindow = time.Hour
	// RelayRefusalMaxTrackedAccounts caps open per-account tracking buckets; any
	// further distinct accounts share a single aggregate bucket.
	RelayRefusalMaxTrackedAccounts = 256

	hubRelayUnknownLabel = "unknown"
)

// RelayRefusalReport describes one pre-dispatch or pre-relay refusal of a relay
// command on a hub surface. It carries no inner command text or arguments.
type RelayRefusalReport struct {
	Path      string
	Device    string
	Label     string
	Tool      string
	Username  string
	Surface   string
	OpID      string
	Kind      string
	RefusedAt time.Time
}

type refusalAccountKey struct {
	named bool
	name  string
}

func makeRefusalAccountKey(rawAccount string) refusalAccountKey {
	label := boundedAuditLabel(rawAccount)
	if label == "" {
		return refusalAccountKey{}
	}
	return refusalAccountKey{named: true, name: label}
}

func (k refusalAccountKey) actorLabel() string {
	if !k.named {
		return hubRelayUnknownLabel
	}
	return k.name
}

type refusalWindow struct {
	key         refusalAccountKey
	shared      bool
	windowStart time.Time
	windowEnd   time.Time
	listed      int
	dropped     uint64
}

type relayRefusalRecorder struct {
	clock       clock.Clock
	appendFn    func(FleetAuditEntry) bool
	limit       int
	window      time.Duration
	maxAccounts int

	mu       sync.Mutex
	accounts map[refusalAccountKey]*refusalWindow
	overflow *refusalWindow
	timer    clock.Timer
	timerAt  time.Time
	stopped  bool
}

func newRelayRefusalRecorder(clk clock.Clock, appendFn func(FleetAuditEntry) bool) *relayRefusalRecorder {
	if clk == nil {
		clk = clock.RealClock{}
	}
	if appendFn == nil {
		appendFn = func(FleetAuditEntry) bool { return false }
	}
	return &relayRefusalRecorder{
		clock:       clk,
		appendFn:    appendFn,
		limit:       RelayRefusalHourLimit,
		window:      RelayRefusalWindow,
		maxAccounts: RelayRefusalMaxTrackedAccounts,
		accounts:    make(map[refusalAccountKey]*refusalWindow),
	}
}

// Record admits one refused relay attempt under rawAccount's hourly budget.
// Attempts past limit in the open window are counted and emitted in a single
// summary entry when the window expires or Stop runs. Never holds r.mu across
// appendFn.
func (r *relayRefusalRecorder) Record(rawAccount string, entry FleetAuditEntry) {
	if r == nil {
		return
	}
	now := r.clock.Now().UTC()
	if entry.EventTime.IsZero() {
		entry.EventTime = now
	}

	var toEmit []FleetAuditEntry
	r.mu.Lock()
	if r.stopped {
		r.mu.Unlock()
		return
	}

	toEmit = r.flushExpiredLocked(now, toEmit)
	w := r.windowForAccountLocked(makeRefusalAccountKey(rawAccount), now)
	if w.listed < r.limit {
		w.listed++
		if w.listed == r.limit {
			entry = markRefusalWindowLimit(entry, w.windowEnd)
		}
		toEmit = append(toEmit, entry)
	} else {
		w.dropped++
	}
	r.armTimerLocked(now)
	r.mu.Unlock()

	for i := range toEmit {
		_ = r.appendFn(toEmit[i])
	}
}

// Stop stops the recorder timer and emits summary entries for any open windows
// that counted dropped refusals. Safe to call multiple times.
func (r *relayRefusalRecorder) Stop() {
	if r == nil {
		return
	}
	now := r.clock.Now().UTC()

	var toEmit []FleetAuditEntry
	r.mu.Lock()
	if r.stopped {
		r.mu.Unlock()
		return
	}
	r.stopped = true
	if r.timer != nil {
		r.timer.Stop()
		r.timer = nil
		r.timerAt = time.Time{}
	}
	for _, w := range r.accounts {
		if w.dropped > 0 {
			toEmit = append(toEmit, buildRefusalCountEntry(w, now))
		}
	}
	if r.overflow != nil {
		if r.overflow.dropped > 0 {
			toEmit = append(toEmit, buildRefusalCountEntry(r.overflow, now))
		}
	}
	clear(r.accounts)
	r.overflow = nil
	r.mu.Unlock()

	for i := range toEmit {
		_ = r.appendFn(toEmit[i])
	}
}

func (r *relayRefusalRecorder) onTimer() {
	now := r.clock.Now().UTC()
	var toEmit []FleetAuditEntry
	r.mu.Lock()
	if r.stopped {
		r.mu.Unlock()
		return
	}
	toEmit = r.flushExpiredLocked(now, toEmit)
	r.timer = nil
	r.timerAt = time.Time{}
	r.armTimerLocked(now)
	r.mu.Unlock()

	for i := range toEmit {
		_ = r.appendFn(toEmit[i])
	}
}

func (r *relayRefusalRecorder) flushExpiredLocked(now time.Time, dst []FleetAuditEntry) []FleetAuditEntry {
	for key, w := range r.accounts {
		if now.Before(w.windowEnd) {
			continue
		}
		if w.dropped > 0 {
			dst = append(dst, buildRefusalCountEntry(w, w.windowEnd))
		}
		delete(r.accounts, key)
	}
	if r.overflow != nil {
		if !now.Before(r.overflow.windowEnd) {
			if r.overflow.dropped > 0 {
				dst = append(dst, buildRefusalCountEntry(r.overflow, r.overflow.windowEnd))
			}
			r.overflow = nil
		}
	}
	return dst
}

func (r *relayRefusalRecorder) windowForAccountLocked(key refusalAccountKey, now time.Time) *refusalWindow {
	if w, ok := r.accounts[key]; ok {
		return w
	}
	if len(r.accounts) < r.maxAccounts {
		w := &refusalWindow{
			key:         key,
			windowStart: now,
			windowEnd:   now.Add(r.window),
		}
		r.accounts[key] = w
		return w
	}
	if r.overflow == nil {
		r.overflow = &refusalWindow{
			shared:      true,
			windowStart: now,
			windowEnd:   now.Add(r.window),
		}
	}
	return r.overflow
}

func (r *relayRefusalRecorder) armTimerLocked(now time.Time) {
	earliest, hasWindow := r.earliestWindowEndLocked()
	if !hasWindow {
		if r.timer != nil {
			r.timer.Stop()
			r.timer = nil
			r.timerAt = time.Time{}
		}
		return
	}
	if r.timer != nil {
		if r.timerAt.Equal(earliest) {
			return
		}
		r.timer.Stop()
	}
	delay := max(earliest.Sub(now), time.Duration(1))
	r.timerAt = earliest
	r.timer = r.clock.AfterFunc(delay, r.onTimer)
}

func (r *relayRefusalRecorder) earliestWindowEndLocked() (time.Time, bool) {
	var earliest time.Time
	hasWindow := false
	for _, w := range r.accounts {
		if !hasWindow {
			earliest = w.windowEnd
			hasWindow = true
			continue
		}
		if w.windowEnd.Before(earliest) {
			earliest = w.windowEnd
		}
	}
	if r.overflow != nil {
		if !hasWindow {
			earliest = r.overflow.windowEnd
			hasWindow = true
		} else if r.overflow.windowEnd.Before(earliest) {
			earliest = r.overflow.windowEnd
		}
	}
	return earliest, hasWindow
}

func markRefusalWindowLimit(entry FleetAuditEntry, windowEnd time.Time) FleetAuditEntry {
	until := windowEnd.UTC().Format(time.RFC3339)
	notice := "further refusals for this account are only counted until " + until
	if entry.Summary == "" {
		entry.Summary = boundedRelaySummary(notice)
	} else {
		entry.Summary = boundedRelaySummary(entry.Summary + "; " + notice)
	}
	meta := maps.Clone(entry.Metadata)
	if meta == nil {
		meta = make(map[string]string, 1)
	}
	meta["refusal-limit-until"] = until
	entry.Metadata = meta
	return entry
}

func buildRefusalCountEntry(w *refusalWindow, end time.Time) FleetAuditEntry {
	actor := w.key.actorLabel()
	if w.shared {
		actor = "multiple-accounts"
	}
	startStr := w.windowStart.UTC().Format(time.RFC3339)
	endStr := end.UTC().Format(time.RFC3339)
	var countBuf textbuf.Buffer
	countBuf.Uint(w.dropped)
	counted := countBuf.String()

	var summary textbuf.Buffer
	summary.Str(counted).Str(" refused command relay attempts were counted and omitted")
	if w.shared {
		summary.Str(" across multiple accounts")
	}
	summary.Str(" between ").Str(startStr).Str(" and ").Str(endStr)

	meta := map[string]string{
		"counted-refusals": counted,
		"window-start":     startStr,
		"window-end":       endStr,
	}
	if w.shared {
		meta["scope"] = "multiple-accounts"
	}
	return FleetAuditEntry{
		EventTime: end.UTC(),
		Type:      FleetAuditCommandRelay,
		Device:    "",
		Actor:     actor,
		Surface:   "hub",
		Outcome:   FleetAuditOutcomeDenied,
		Summary:   boundedRelaySummary(summary.String()),
		Metadata:  meta,
	}
}

func relayClassForPath(path string) string {
	if path == "request fleet command device operate" {
		return string(FleetRelayClassOperate)
	}
	switch path {
	case "request fleet command device run",
		"request fleet command device help",
		"request fleet command label run",
		"request fleet tool id run",
		"monitor fleet command device run":
		return string(FleetRelayClassRead)
	}
	return ""
}

// ObserveRelayRefusal records one pre-dispatch or pre-relay refusal report from
// a command surface under the hub's per-account hourly bound.
func (s *ManagedServer) ObserveRelayRefusal(report RelayRefusalReport) {
	if s == nil {
		return
	}
	var device string
	if fleet.ValidDeviceKeyName(report.Device) {
		device = report.Device
	}
	actor := boundedAuditLabel(report.Username)
	if actor == "" {
		actor = hubRelayUnknownLabel
	}
	surface := boundedAuditLabel(report.Surface)
	if surface == "" {
		surface = hubRelayUnknownLabel
	}
	kind := boundedAuditLabel(report.Kind)
	if kind == "" {
		kind = "unspecified"
	}
	opID := boundedAuditLabel(report.OpID)
	if opID == "" {
		if s.relay != nil {
			var idBuf textbuf.Buffer
			idBuf.Uint(s.relay.nextID.Add(1))
			opID = idBuf.String()
		}
	}

	meta := map[string]string{
		"refusal-kind": kind,
	}
	if opID != "" {
		meta["op-id"] = opID
	}
	if report.Path != "" {
		meta["command"] = boundedAuditLabel(report.Path)
	}
	if class := relayClassForPath(report.Path); class != "" {
		meta["class"] = class
	}
	if report.Label != "" {
		meta["label"] = boundedAuditLabel(report.Label)
	}
	if report.Tool != "" {
		meta["tool"] = boundedAuditLabel(report.Tool)
	}

	entry := FleetAuditEntry{
		EventTime: report.RefusedAt.UTC(),
		Type:      FleetAuditCommandRelay,
		Device:    device,
		Actor:     actor,
		Surface:   surface,
		Outcome:   FleetAuditOutcomeDenied,
		Summary:   boundedRelaySummary("refused before relay (" + kind + ")"),
		Metadata:  meta,
	}
	if s.relayRefusals != nil {
		s.relayRefusals.Record(report.Username, entry)
		return
	}
	s.recordAudit(entry)
}

// ManagedObserveRelayRefusal records report on the currently serving ManagedServer.
// Safe for concurrent use; becomes a no-op when no managed server is serving.
func ManagedObserveRelayRefusal(report RelayRefusalReport) {
	managedRegistryReaders.RLock()
	s := managedDoctorSource.Load()
	managedRegistryReaders.RUnlock()
	if s == nil {
		return
	}
	s.ObserveRelayRefusal(report)
}

// RecordRelayRefusal records one hub-side command-relay refusal that sent nothing
// to a device under the hub's per-account hourly bound.
func (s *ManagedServer) RecordRelayRefusal(opID uint64, req *RelayExecuteRequest, outcome, reason string) {
	if s == nil {
		return
	}
	if req == nil {
		return
	}
	if opID == 0 {
		if s.relay != nil {
			opID = s.relay.nextID.Add(1)
		}
	}
	entry := buildRelayAuditEntry(opID, req, outcome, reason)
	if s.relayRefusals != nil {
		s.relayRefusals.Record(req.Actor, entry)
		return
	}
	s.recordAudit(entry)
}

// ManagedRecordRelayRefusal records one hub-side command-relay refusal that sent
// nothing to a device on the currently serving ManagedServer.
func ManagedRecordRelayRefusal(req *RelayExecuteRequest, outcome, reason string) {
	if req == nil {
		return
	}
	managedRegistryReaders.RLock()
	s := managedDoctorSource.Load()
	managedRegistryReaders.RUnlock()
	if s == nil {
		return
	}
	s.RecordRelayRefusal(0, req, outcome, reason)
}
