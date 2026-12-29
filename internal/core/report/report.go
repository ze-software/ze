// Design: docs/architecture/core-design.md, cross-cutting operational report bus
//
// Package report is the single place where Ze subsystems push operator-visible
// warnings and errors. It is consumed by the show verb (ze-cmd:show-warnings,
// ze-cmd:show-errors) and by the login banner.
//
// Warnings are state-based: a warning represents a current condition that may
// resolve. Producers raise it when the condition starts and clear it when the
// condition ends. The bus deduplicates on (Source, NetworkInstance, Code,
// Subject); re-raising updates the message and timestamp without creating a
// duplicate Issue. Named-VRF warnings are bounded per (source, instance) and in
// aggregate so a noisy VRF cannot evict default-instance warnings.
// ResourceWarning reserves one bounded slot before native work and protects its
// original failure episode from ordinary source cleanup, raises and eviction.
//
// Errors are event-based: an error represents something that already happened.
// Producers raise it once at the moment of occurrence. There is no clear API
// for errors. The ring buffer evicts the oldest event when full.
//
// Producers MUST pick the right severity. The bus does not auto-promote.
// "Did anything actually fail or behave unexpectedly?" Yes -> error. No, but
// it might soon -> warning.
//
// Concurrency: all package-level functions are safe for concurrent use.
// The active store is held in an atomic pointer, so reset() and resetWithCaps()
// are race-safe with concurrent Raise / Clear / snapshot operations.
//
// Capacities are configurable via env vars ze.report.warnings.max and
// ze.report.errors.max, registered at package init. Both are clamped to a
// safe upper bound (maxWarningCap, maxErrorCap) to prevent operator typos
// from causing memory exhaustion.

package report

import (
	"context"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"sort"
	"strconv"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/opid"
	"github.com/ze-software/ze/internal/core/slogutil"
)

// Severity classifies a report Issue.
type Severity uint8

// Severity values.
const (
	SeverityWarning Severity = iota
	SeverityError
)

// String returns the lowercase name of the severity.
func (s Severity) String() string {
	switch s {
	case SeverityWarning:
		return "warning"
	case SeverityError:
		return "error"
	default:
		panic("BUG: report: invalid severity")
	}
}

// MarshalJSON encodes Severity as the lowercase label string ("warning" or
// "error") so operator-facing JSON shows readable values rather than the
// underlying uint8 enum integer.
func (s Severity) MarshalJSON() ([]byte, error) {
	return []byte(`"` + s.String() + `"`), nil
}

// UnmarshalJSON decodes a Severity from its lowercase label form. Required
// for round-trip safety even though the bus has no current consumer that
// deserializes Issues; future ze-events streaming or external dashboards
// would need this. Unknown labels are rejected with an error.
func (s *Severity) UnmarshalJSON(data []byte) error {
	str := string(data)
	if str == `"warning"` {
		*s = SeverityWarning
		return nil
	}
	if str == `"error"` {
		*s = SeverityError
		return nil
	}
	return fmt.Errorf("report: unknown severity %s", data)
}

// Issue is a single operator-visible report on the bus.
//
// Source identifies the producing subsystem ("bgp", "config", "iface", ...).
// NetworkInstance names the non-default network instance when the report is
// VRF-scoped, and is empty (omitted in JSON) for the default network instance.
// Code is a stable, kebab-case identifier of the condition or event.
// Subject is what the Issue is about (peer address, transaction id, file path).
// Message is a human-readable one-liner suitable for an operator UI.
// Detail carries optional structured context (family, code/subcode, reason, ...).
// Fix is the command that fixes the subject, when the producer knows one
// (RaiseWarningFix, RaiseErrorFix); empty otherwise. The doctor recent-events
// row shows it as its fix line, and falls back to show errors or show
// warnings when it is empty, because that command still lists the event.
// Raised is when the Issue first appeared on the bus.
// Updated is the most recent raise time. For warnings this advances on every
// re-raise. For errors Updated equals Raised since errors are events.
type Issue struct {
	Source          string         `json:"source"`
	NetworkInstance string         `json:"network-instance,omitempty"`
	Code            string         `json:"code"`
	Severity        Severity       `json:"severity"`
	Subject         string         `json:"subject"`
	Message         string         `json:"message"`
	OpID            string         `json:"operation-id,omitempty"`
	Detail          map[string]any `json:"detail,omitempty"`
	Fix             string         `json:"fix,omitempty"`
	Raised          time.Time      `json:"raised"`
	Updated         time.Time      `json:"updated"`
	// Covered marks an error event that no longer needs the operator's eye
	// (CoverErrors). show errors still lists it, because it happened.
	Covered bool `json:"-"`
}

const detailKeyOperationID = "operation-id"

// Default capacities. Production values may be overridden via env vars,
// but are always clamped to the max constants below.
const (
	defaultWarningCap = 1024
	defaultErrorCap   = 256
)

// Maximum capacities. Operator-supplied values are clamped to these limits
// to prevent memory exhaustion from typos in env var values. Eviction within
// the bus is O(n) over the active warning set, so a sane upper bound also
// keeps the eviction path fast (microseconds at the cap).
const (
	maxWarningCap = 10000
	maxErrorCap   = 10000
)

// Field length limits, in octets. Producers passing strings beyond these
// limits have their raise call rejected at the boundary, the same way empty
// fields are rejected. This prevents a buggy producer (or a plugin through
// report-issue) from filling the bus with multi-megabyte entries. They are
// exported because they are the one declaration of the bounds: the plugin
// wire type (pkg/plugin/rpc, ReportCodeMax and the rest) and the report-issue
// route derive theirs from them, so a raise the route accepts is never
// dropped here. Detail map size is also bounded; values are not
// length-checked but the entry count cap prevents pathological detail
// payloads.
const (
	SourceMax     = 64
	CodeMax       = 64
	SubjectMax    = 256
	MessageMax    = 1024
	maxDetailKeys = 16
	// NetworkInstanceMax matches networkinstance.MaxNameLen (15 bytes, Linux
	// IFNAMSIZ - 1). Spelled here because core/report is imported by
	// core/events, which core/networkinstance reaches through core/policygroup.
	NetworkInstanceMax = 15
	// FixMax bounds a fix: one command line, never a paragraph.
	FixMax = 256

	// defaultNetworkInstanceName matches networkinstance.DefaultName without
	// importing internal/core/networkinstance (cycle via events).
	defaultNetworkInstanceName = "default"

	// ReportActiveWarningsPerInstanceShare is the denominator of warningCap
	// defining the active-warning quota for one (source, named-instance) pair
	// (max(1, warningCap/32), 32 at default warningCap=1024).
	ReportActiveWarningsPerInstanceShare = 32
	// reportActiveWarningsNamedShare is the denominator of warningCap defining
	// the aggregate active-warning quota across all named VRFs
	// (max(1, warningCap/4), 256 at default warningCap=1024).
	reportActiveWarningsNamedShare = 4
	// quotaLogWindow throttles per-instance and aggregate quota overflow logs.
	quotaLogWindow = time.Minute
)

// Env var keys.
const (
	envWarningCap = "ze.report.warnings.max"
	envErrorCap   = "ze.report.errors.max"
)

var (
	_ = env.MustRegister(env.EnvEntry{
		Key:         envWarningCap,
		Type:        "int",
		Default:     strconv.Itoa(defaultWarningCap),
		Description: "Maximum number of active warnings retained by the report bus (clamped to 10000)",
	})
	_ = env.MustRegister(env.EnvEntry{
		Key:         envErrorCap,
		Type:        "int",
		Default:     strconv.Itoa(defaultErrorCap),
		Description: "Maximum number of error events retained by the report bus ring buffer (clamped to 10000)",
	})
)

// warningKey is the dedup key for active warnings.
type warningKey struct {
	source          string
	networkInstance string
	code            string
	subject         string
}

// store is the package-private bus state.
//
// warnings holds *Issue (not Issue) so range loops do not copy the value on
// each iteration; the bus owns the entries and snapshots dereference to copy.
// errors uses *Issue for the same reason.
type store struct {
	mu           sync.RWMutex
	warnings     map[warningKey]*Issue
	warningSeq   map[warningKey]uint64
	nextSeq      uint64
	lastQuotaLog time.Time
	resources    map[resourceWarningKey]*ResourceWarning
	errors       []*Issue // ring buffer of pointers
	errorHead    int      // index of next write position
	errorCount   int      // number of valid entries (capped at len(errors))
	warningCap   int
	errorCap     int
	logger       *slog.Logger

	// warningsEvicted counts the active warnings evictOldestWarning dropped,
	// and errorsOverwritten the error events the ring wrapped over, for the
	// life of this store. They are what Losses answers.
	warningsEvicted   uint64
	errorsOverwritten uint64
	// evicted holds each evicted warning key until its owner clears it or
	// raises it again: until then a probe filtering on its code cannot tell
	// whether the condition still holds. It is bounded by warningCap; past
	// that bound evictedUntracked is true, and every probe treats its codes as
	// possibly evicted for the life of the store.
	evicted          map[warningKey]struct{}
	evictedUntracked bool
}

// pkg is the default process-wide store, held atomically so reset() can swap
// the entire store under concurrent readers without a data race on the pointer.
var pkg atomic.Pointer[store]

func init() {
	pkg.Store(newStoreFromEnv())
}

func newStoreFromEnv() *store {
	wcap := env.GetInt(envWarningCap, defaultWarningCap)
	ecap := env.GetInt(envErrorCap, defaultErrorCap)
	return newStore(wcap, ecap)
}

func newStore(warningCap, errorCap int) *store {
	logger := slogutil.Logger("report")

	// The code is diagnostic.CodeDoctorEnvInvalidValue, spelled here because
	// core report does not import diagnostic; the env record is what the
	// doctor check reads (internal/component/doctor, checks_env_values.go).
	// A cap outside 1 to its maximum came from an export the operator wrote,
	// so each correction is recorded, never only logged.
	if warningCap <= 0 {
		logger.Warn("warning cap below 1, using the default", "code", "doctor-env-invalid-value",
			"key", envWarningCap, "requested", warningCap, "default", defaultWarningCap)
		env.RecordOutOfRange(envWarningCap, 1, maxWarningCap, defaultWarningCap)
		warningCap = defaultWarningCap
	}
	if warningCap > maxWarningCap {
		logger.Warn("warning cap clamped to maximum", "code", "doctor-env-invalid-value",
			"key", envWarningCap, "requested", warningCap, "max", maxWarningCap)
		env.RecordOutOfRange(envWarningCap, 1, maxWarningCap, maxWarningCap)
		warningCap = maxWarningCap
	}

	if errorCap <= 0 {
		logger.Warn("error cap below 1, using the default", "code", "doctor-env-invalid-value",
			"key", envErrorCap, "requested", errorCap, "default", defaultErrorCap)
		env.RecordOutOfRange(envErrorCap, 1, maxErrorCap, defaultErrorCap)
		errorCap = defaultErrorCap
	}
	if errorCap > maxErrorCap {
		logger.Warn("error cap clamped to maximum", "code", "doctor-env-invalid-value",
			"key", envErrorCap, "requested", errorCap, "max", maxErrorCap)
		env.RecordOutOfRange(envErrorCap, 1, maxErrorCap, maxErrorCap)
		errorCap = maxErrorCap
	}

	return &store{
		warnings:   make(map[warningKey]*Issue, warningCap),
		warningSeq: make(map[warningKey]uint64, warningCap),
		resources:  make(map[resourceWarningKey]*ResourceWarning),
		errors:     make([]*Issue, errorCap),
		warningCap: warningCap,
		errorCap:   errorCap,
		logger:     logger,
		evicted:    make(map[warningKey]struct{}),
	}
}

// reset clears all bus state. Used by tests for isolation.
// Safe to call concurrently with Raise / Clear / snapshot operations
// because the package store is held in an atomic.Pointer.
func reset() {
	pkg.Store(newStore(defaultWarningCap, defaultErrorCap))
}

// ResetForTest clears all bus state (warnings AND errors). Test-only helper
// for cross-package integration tests that need a clean bus between test
// cases.
//
// Production code MUST NOT call this function. Warnings have ClearWarning /
// ClearSource for normal operation; errors are event-based and intentionally
// have no clear API outside the ring buffer's natural eviction. The "ForTest"
// suffix exists to make accidental production use obviously wrong.
func ResetForTest() {
	reset()
}

// resetWithCaps replaces the package store with one of the given caps. Tests only.
// Safe to call concurrently with Raise / Clear / snapshot operations.
func resetWithCaps(warningCap, errorCap int) {
	pkg.Store(newStore(warningCap, errorCap))
}

// normalizeNetworkInstance maps "" and "default" to "" so default-instance
// reports share one canonical key and omit network-instance in JSON.
func normalizeNetworkInstance(instance string) string {
	if instance == "" {
		return ""
	}
	if instance == defaultNetworkInstanceName {
		return ""
	}
	return instance
}

// validFields returns true if all fields are non-empty and within length bounds.
// Returns false (with no logging here, the caller logs) for any violation.
func validFields(source, code, subject, message, fix string, detail map[string]any) bool {
	if source == "" {
		return false
	}
	if code == "" {
		return false
	}
	if subject == "" {
		return false
	}
	if len(fix) > FixMax {
		return false
	}
	if len(source) > SourceMax {
		return false
	}
	if len(code) > CodeMax {
		return false
	}
	if len(subject) > SubjectMax {
		return false
	}
	if len(message) > MessageMax {
		return false
	}
	if len(detail) > maxDetailKeys {
		return false
	}
	return true
}

// validNetworkInstance reports whether a normalized network instance fits the
// network-instance-label bound.
func validNetworkInstance(instance string) bool {
	return len(instance) <= NetworkInstanceMax
}

// FitMessage answers message cut to the longest message the bus accepts, at a
// UTF-8 rune boundary. A producer whose message carries an error's text, which
// can be of any length, passes it through FitMessage, because validFields
// refuses a longer message and the event would then be lost with only a debug
// line. Safe for concurrent use.
func FitMessage(message string) string {
	if len(message) <= MessageMax {
		return message
	}
	cut := MessageMax
	for cut > 0 && !utf8.RuneStart(message[cut]) {
		cut--
	}
	return message[:cut]
}

// RaiseWarning adds or refreshes an active warning.
//
// If an Issue with the same (Source, Code, Subject) already exists, its
// Message, Detail, and Updated fields are refreshed. Raised is preserved.
// Otherwise a new Issue is created.
//
// The call is rejected (silently logged at debug) if any field is empty or
// exceeds its length limit (Source/Code 64 bytes, Subject 256, Message 1024,
// Detail at most 16 keys). This protects the bus from buggy or malicious
// producers pushing oversized entries.
//
// Detail is optional. When passed, the first map argument is stored on the
// Issue. Subsequent map arguments are ignored. The Detail map is shallow-cloned
// at store and again at snapshot time; values inside the map are shared by
// reference, so callers MUST NOT mutate values they have passed in.
func RaiseWarning(source, code, subject, message string, detail ...map[string]any) {
	pkg.Load().raiseWarning("", source, code, subject, message, "", "", firstDetail(detail))
}

// RaiseWarningInInstance is RaiseWarning scoped to instance ("" or "default"
// normalizes to the default network instance).
func RaiseWarningInInstance(instance, source, code, subject, message string, detail ...map[string]any) {
	pkg.Load().raiseWarning(instance, source, code, subject, message, "", "", firstDetail(detail))
}

// RaiseWarningFix is RaiseWarning for a producer that knows the command that
// fixes the subject: fix is stored on the Issue (at most 256 bytes, or the
// raise is rejected like any oversized field) and a re-raise refreshes it.
// An empty fix is the same as RaiseWarning.
func RaiseWarningFix(source, code, subject, message, fix string, detail ...map[string]any) {
	pkg.Load().raiseWarning("", source, code, subject, message, fix, "", firstDetail(detail))
}

// RaiseWarningFixInInstance is RaiseWarningFix scoped to instance.
func RaiseWarningFixInInstance(instance, source, code, subject, message, fix string, detail ...map[string]any) {
	pkg.Load().raiseWarning(instance, source, code, subject, message, fix, "", firstDetail(detail))
}

// RaiseWarningContext is RaiseWarningFix that attaches the operation
// correlation ID from ctx (falling back to a string "operation-id" entry in
// detail) to Issue.OpID without mutating the caller's detail map.
func RaiseWarningContext(ctx context.Context, source, code, target, msg, fix string, detail ...map[string]any) {
	pkg.Load().raiseWarning("", source, code, target, msg, fix, opid.From(ctx), firstDetail(detail))
}

// ClearWarning removes the active warning identified by (Source, Code, Subject).
// No-op if no Issue matches or its subject belongs to a retained resource.
// Empty fields are silently ignored. Acknowledged callers use TryClearWarning.
func ClearWarning(source, code, subject string) {
	pkg.Load().clearWarning("", source, code, subject)
}

// ClearWarningInInstance removes the active warning identified by
// (Source, instance, Code, Subject).
func ClearWarningInInstance(instance, source, code, subject string) {
	pkg.Load().clearWarning(instance, source, code, subject)
}

// ClearSource removes ordinary active warnings whose Source matches.
// Resource-owned subjects remain until their exact original episode clears.
// Used by subsystems on shutdown or when invalidating their ordinary warnings.
func ClearSource(source string) {
	pkg.Load().clearSource(source)
}

// RaiseError appends an error event to the ring buffer.
//
// Errors are events; there is no dedup. Repeated raises with identical fields
// produce multiple ring entries. The oldest Issue is evicted when the ring is
// full.
//
// The call is rejected (silently logged at debug) if any field is empty or
// exceeds its length limit, same rules as RaiseWarning.
//
// Detail is optional and follows the same shallow-clone contract as RaiseWarning.
func RaiseError(source, code, subject, message string, detail ...map[string]any) {
	pkg.Load().raiseError("", source, code, subject, message, "", "", firstDetail(detail))
}

// RaiseErrorFix is RaiseError for a producer that knows the command that
// fixes the subject, with the fix contract of RaiseWarningFix.
func RaiseErrorFix(source, code, subject, message, fix string, detail ...map[string]any) {
	pkg.Load().raiseError("", source, code, subject, message, fix, "", firstDetail(detail))
}

// RaiseErrorFixInInstance is RaiseErrorFix scoped to instance.
func RaiseErrorFixInInstance(instance, source, code, subject, message, fix string, detail ...map[string]any) {
	pkg.Load().raiseError(instance, source, code, subject, message, fix, "", firstDetail(detail))
}

// RaiseErrorContext is RaiseErrorFix that attaches the operation correlation
// ID from ctx (falling back to a string "operation-id" entry in detail) to
// Issue.OpID without mutating the caller's detail map.
func RaiseErrorContext(ctx context.Context, source, code, target, msg, fix string, detail ...map[string]any) {
	pkg.Load().raiseError("", source, code, target, msg, fix, opid.From(ctx), firstDetail(detail))
}

// CoverErrors marks each retained error event that match answers true for: another
// event tells the same failure, or what failed has worked since. The event stays in
// the ring and in show errors, and a reader of open problems leaves it out.
// match runs under the lock of the bus, so it MUST NOT call this package. It MUST
// NOT keep or change the Issue. Safe for concurrent use.
func CoverErrors(match func(issue *Issue) bool) {
	pkg.Load().coverErrors(match)
}

// RaiseErrorFixOnce is RaiseErrorFix for an event a third party can drive,
// such as a plugin's refused request: it raises unless the error ring already
// holds an event of the same source, code and subject raised less than
// window ago, and answers whether it raised. The ring is the ledger, so one
// looping producer leaves one event per window instead of overwriting every
// other owner's events, and the bound needs no state of its own. Safe for
// concurrent use; it is rejected like RaiseErrorFix on an invalid field.
func RaiseErrorFixOnce(source, code, subject, message, fix string, window time.Duration) bool {
	return pkg.Load().raiseErrorOnce(source, code, subject, message, fix, window)
}

// Warnings returns a snapshot of all active warnings, ordered most-recently-
// updated first. The returned slice and Issues (including Detail maps) are
// copies; mutating them does not affect bus state. Detail map values are
// shallow-cloned, see RaiseWarning godoc for the constraint.
//
// Returns an empty (non-nil) slice when no warnings are active.
func Warnings() []Issue {
	return pkg.Load().snapshotWarnings()
}

// Errors returns up to limit most-recent error events, newest first.
// limit == 0 (or negative) returns all retained events.
// limit > retained returns all retained.
//
// Returns an empty (non-nil) slice when no errors have been raised.
func Errors(limit int) []Issue {
	return pkg.Load().snapshotErrors(limit)
}

// SourceWarnings answers, in one read of the bus, how many active warnings
// carry source, whether the warning of source, code and subject is one of
// them (a raise of it refreshes and adds nothing), and the bus's warning cap.
// The report-issue route bounds each plugin's share of the cap with it, so
// one plugin cannot evict every other owner's warnings. Safe for concurrent
// use; the count is a snapshot, so a caller that must not race a second raise
// serializes its raises itself.
func SourceWarnings(source, code, subject string) (active int, present bool, warningCap int) {
	s := pkg.Load()
	s.mu.RLock()
	defer s.mu.RUnlock()
	for k := range s.warnings {
		if k.source == source {
			active++
		}
	}
	_, present = s.warnings[warningKey{source: source, code: code, subject: subject}]
	return active, present, s.warningCap
}

// SourceWarningsInInstance answers, in one read of the bus, how many active
// warnings carry (source, instance), whether the warning of
// (source, instance, code, subject) is already present, and the bus's warning
// cap. Safe for concurrent use.
func SourceWarningsInInstance(instance, source, code, subject string) (active int, present bool, warningCap int) {
	norm := normalizeNetworkInstance(instance)
	s := pkg.Load()
	s.mu.RLock()
	defer s.mu.RUnlock()
	for k := range s.warnings {
		if k.source == source && k.networkInstance == norm {
			active++
		}
	}
	_, present = s.warnings[warningKey{source: source, networkInstance: norm, code: code, subject: subject}]
	return active, present, s.warningCap
}

// firstDetail returns the first map from a variadic detail argument, or nil.
func firstDetail(detail []map[string]any) map[string]any {
	if len(detail) == 0 {
		return nil
	}
	return detail[0]
}

// copyDetail returns a shallow clone of a detail map.
//
// Values inside the map are shared by reference, not deep-copied. Callers
// passing mutable values (slices, maps, struct pointers) MUST NOT mutate
// them after the call, otherwise the bus state and any returned snapshot
// will observe the mutation.
//
// Empty maps (zero entries) are normalized to nil so the Issue.Detail
// `json:"detail,omitempty"` tag consistently omits the field rather than
// emitting `"detail": {}`. Numeric values inside Detail (uint32, int, etc)
// JSON-encode as numbers but Go's json package decodes them as float64 on
// the round-trip side; tests asserting on detail values must account for this.
//
// Returns nil for nil or empty input.
func copyDetail(d map[string]any) map[string]any {
	if len(d) == 0 {
		return nil
	}
	return maps.Clone(d)
}

func extractOpID(ctxOpID string, detail map[string]any) string {
	if ctxOpID != "" {
		return ctxOpID
	}
	if detail == nil {
		return ""
	}
	raw, ok := detail[detailKeyOperationID]
	// refuse-by-default: guards raiseError -- detail maps without operation-id carry no correlation ID
	if !ok {
		return ""
	}
	id, ok := raw.(string)
	// refuse-by-default: guards raiseError -- non-string operation-id detail values are not promoted to Issue.OpID
	if !ok {
		return ""
	}
	return id
}

func (s *store) raiseWarning(instance, source, code, subject, message, fix, opID string, detail map[string]any) {
	norm := normalizeNetworkInstance(instance)
	if !validNetworkInstance(norm) {
		s.logger.Debug("rejected RaiseWarning: invalid network-instance",
			"source", source, "network_instance_len", len(norm), "code", code)
		return
	}
	if !validFields(source, code, subject, message, fix, detail) {
		s.logger.Debug("rejected RaiseWarning: invalid fields",
			"source", source, "code", code, "subject_len", len(subject),
			"message_len", len(message), "fix_len", len(fix), "detail_keys", len(detail))
		return
	}
	resolvedOpID := extractOpID(opID, detail)
	key := warningKey{source: source, networkInstance: norm, code: code, subject: subject}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.resourceOwnsLocked(key) {
		return
	}
	s.raiseWarningWithOpLocked(key, message, fix, resolvedOpID, detail)
}

// raiseWarningLocked is the shared admitted ordinary writer. Caller MUST hold
// s.mu and MUST have refused any resource-owned subject before reaching it.
func (s *store) raiseWarningLocked(key warningKey, message, fix string, detail map[string]any) {
	s.raiseWarningWithOpLocked(key, message, fix, extractOpID("", detail), detail)
}

func (s *store) perInstanceCapLocked() int {
	return max(1, s.warningCap/ReportActiveWarningsPerInstanceShare)
}

func (s *store) namedAggregateCapLocked() int {
	return max(1, s.warningCap/reportActiveWarningsNamedShare)
}

func (s *store) countSourceInstanceLocked(source, instance string) int {
	count := 0
	for k := range s.warnings {
		if k.source == source && k.networkInstance == instance {
			count++
		}
	}
	return count
}

func (s *store) countNamedWarningsLocked() int {
	count := 0
	for k := range s.warnings {
		if k.networkInstance != "" {
			count++
		}
	}
	return count
}

func (s *store) raiseWarningWithOpLocked(key warningKey, message, fix, opID string, detail map[string]any) {
	now := time.Now()
	s.nextSeq++
	seq := s.nextSeq
	if existing, ok := s.warnings[key]; ok {
		existing.Updated = now
		existing.Message = message
		existing.OpID = opID
		existing.Detail = copyDetail(detail)
		existing.Fix = fix
		s.warningSeq[key] = seq
		return
	}

	if key.networkInstance != "" {
		if !s.admitNamedWarningLocked(key, now) {
			return
		}
		delete(s.evicted, key)
		s.warnings[key] = &Issue{
			Source:          key.source,
			NetworkInstance: key.networkInstance,
			Code:            key.code,
			Severity:        SeverityWarning,
			Subject:         key.subject,
			Message:         message,
			OpID:            opID,
			Detail:          copyDetail(detail),
			Fix:             fix,
			Raised:          now,
			Updated:         now,
		}
		s.warningSeq[key] = seq
		return
	}

	// Raised again, the warning is visible, so it is no longer in doubt.
	delete(s.evicted, key)
	s.warnings[key] = &Issue{
		Source:   key.source,
		Code:     key.code,
		Severity: SeverityWarning,
		Subject:  key.subject,
		Message:  message,
		OpID:     opID,
		Detail:   copyDetail(detail),
		Fix:      fix,
		Raised:   now,
		Updated:  now,
	}
	s.warningSeq[key] = seq

	if s.warningSlotsLocked() > s.warningCap {
		s.evictOldestWarning()
	}
}

// admitNamedWarningLocked enforces per-(source, instance), named-VRF aggregate,
// and global warningCap fairness bounds before inserting a named-VRF warning.
// It never evicts a default-instance warning. Caller MUST hold s.mu.
func (s *store) admitNamedWarningLocked(key warningKey, now time.Time) bool {
	perCap := s.perInstanceCapLocked()
	if s.countSourceInstanceLocked(key.source, key.networkInstance) >= perCap {
		evictedKey, ok := s.evictOldestMatchingLocked(func(k warningKey) bool {
			return k.source == key.source && k.networkInstance == key.networkInstance
		})
		if !ok {
			return false
		}
		s.logQuotaOverflowLocked(now, evictedKey, "per-instance", perCap)
	}
	namedCap := s.namedAggregateCapLocked()
	if s.countNamedWarningsLocked() >= namedCap {
		evictedKey, ok := s.evictOldestMatchingLocked(func(k warningKey) bool {
			return k.networkInstance != ""
		})
		if !ok {
			return false
		}
		s.logQuotaOverflowLocked(now, evictedKey, "named-vrf-aggregate", namedCap)
	}
	if s.warningSlotsLocked() >= s.warningCap {
		evictedKey, ok := s.evictOldestMatchingLocked(func(k warningKey) bool {
			return k.networkInstance != ""
		})
		if !ok {
			// Default warnings fill the entire bus; protect them by refusing to
			// admit this named-VRF warning.
			s.warningsEvicted++
			s.recordEvictedKeyLocked(key)
			s.logQuotaOverflowLocked(now, key, "global-default-protected", s.warningCap)
			return false
		}
		s.logQuotaOverflowLocked(now, evictedKey, "global-named-vrf", s.warningCap)
	}
	return true
}

func (s *store) clearWarning(instance, source, code, subject string) {
	if source == "" {
		return
	}
	if code == "" {
		return
	}
	if subject == "" {
		return
	}
	norm := normalizeNetworkInstance(instance)
	key := warningKey{source: source, networkInstance: norm, code: code, subject: subject}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.resourceOwnsLocked(key) {
		return
	}
	delete(s.warnings, key)
	delete(s.warningSeq, key)
	// The owner says the condition ended, which settles an evicted copy too.
	delete(s.evicted, key)
}

func (s *store) clearSource(source string) {
	if source == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for k := range s.warnings {
		if k.source == source {
			if s.resourceOwnsLocked(k) {
				continue
			}
			delete(s.warnings, k)
			delete(s.warningSeq, k)
		}
	}
	for k := range s.evicted {
		if k.source == source {
			if s.resourceOwnsLocked(k) {
				continue
			}
			delete(s.evicted, k)
		}
	}
}

func (s *store) raiseError(instance, source, code, subject, message, fix, opID string, detail map[string]any) {
	norm := normalizeNetworkInstance(instance)
	if !validNetworkInstance(norm) {
		s.logger.Debug("rejected RaiseError: invalid network-instance",
			"source", source, "network_instance_len", len(norm), "code", code)
		return
	}
	if !validFields(source, code, subject, message, fix, detail) {
		s.logger.Debug("rejected RaiseError: invalid fields",
			"source", source, "code", code, "subject_len", len(subject),
			"message_len", len(message), "fix_len", len(fix), "detail_keys", len(detail))
		return
	}
	issue := &Issue{
		Source:          source,
		NetworkInstance: norm,
		Code:            code,
		Severity:        SeverityError,
		Subject:         subject,
		Message:         message,
		OpID:            extractOpID(opID, detail),
		Detail:          copyDetail(detail),
		Fix:             fix,
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	// The time is read under the lock, so the ring's append order is the
	// order of Raised, which raiseErrorOnce's scan relies on.
	now := time.Now()
	issue.Raised = now
	issue.Updated = now
	s.appendErrorLocked(issue)
}

// raiseErrorOnce is raiseError unless the ring already holds an event of
// source, code and subject raised less than window ago; it answers whether
// it raised. The look and the append share one hold of the lock, so two
// concurrent calls raise one event.
func (s *store) raiseErrorOnce(source, code, subject, message, fix string, window time.Duration) bool {
	if !validFields(source, code, subject, message, fix, nil) {
		s.logger.Debug("rejected RaiseErrorFixOnce: invalid fields",
			"source", source, "code", code, "subject_len", len(subject),
			"message_len", len(message), "fix_len", len(fix))
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	// Every append reads its time under this lock, so the ring is in order of
	// Raised: the scan runs newest to oldest and stops at the first event
	// older than window, because every event before it is older still.
	now := time.Now()
	for i := range s.errorCount {
		held := s.errors[(s.errorHead-1-i+s.errorCap)%s.errorCap]
		if now.Sub(held.Raised) >= window {
			break
		}
		if held.Source == source && held.Code == code && held.Subject == subject {
			return false
		}
	}
	s.appendErrorLocked(&Issue{
		Source:   source,
		Code:     code,
		Severity: SeverityError,
		Subject:  subject,
		Message:  message,
		Fix:      fix,
		Raised:   now,
		Updated:  now,
	})
	return true
}

// appendErrorLocked writes issue at the ring's head. Caller MUST hold s.mu
// (write lock).
func (s *store) appendErrorLocked(issue *Issue) {
	if s.errorCount == s.errorCap {
		// The ring is full, so this write overwrites the oldest event.
		s.errorsOverwritten++
	}
	s.errors[s.errorHead] = issue
	s.errorHead = (s.errorHead + 1) % s.errorCap
	if s.errorCount < s.errorCap {
		s.errorCount++
	}
}

func (s *store) snapshotWarnings() []Issue {
	s.mu.RLock()
	defer s.mu.RUnlock()

	out := make([]Issue, 0, len(s.warnings))
	for _, v := range s.warnings {
		copied := *v
		copied.Detail = copyDetail(v.Detail)
		out = append(out, copied)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].Updated.After(out[j].Updated)
	})
	return out
}

func (s *store) coverErrors(match func(issue *Issue) bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.errorCount {
		held := s.errors[(s.errorHead-1-i+s.errorCap)%s.errorCap]
		if match(held) {
			held.Covered = true
		}
	}
}

func (s *store) snapshotErrors(limit int) []Issue {
	s.mu.RLock()
	defer s.mu.RUnlock()

	n := s.errorCount
	if limit > 0 && limit < n {
		n = limit
	}
	// Negative limit is treated as "all retained" (same as limit == 0),
	// matching the godoc.
	out := make([]Issue, 0, n)
	for i := range n {
		idx := (s.errorHead - 1 - i + s.errorCap) % s.errorCap
		issue := *s.errors[idx]
		issue.Detail = copyDetail(issue.Detail)
		out = append(out, issue)
	}
	return out
}

// evictOldestMatchingLocked removes the oldest non-resource-owned warning
// matching predicate, breaking ties deterministically by warningSeq.
// Caller MUST hold s.mu (write lock).
func (s *store) evictOldestMatchingLocked(match func(warningKey) bool) (warningKey, bool) {
	var oldestKey warningKey
	var oldestTime time.Time
	var oldestSeq uint64
	found := false
	for k, v := range s.warnings {
		if s.resourceOwnsLocked(k) {
			continue
		}
		if match != nil && !match(k) {
			continue
		}
		seq := s.warningSeq[k]
		if !found || v.Updated.Before(oldestTime) || (v.Updated.Equal(oldestTime) && seq < oldestSeq) {
			oldestKey = k
			oldestTime = v.Updated
			oldestSeq = seq
			found = true
		}
	}
	if !found {
		return warningKey{}, false
	}
	delete(s.warnings, oldestKey)
	delete(s.warningSeq, oldestKey)
	s.warningsEvicted++
	s.recordEvictedKeyLocked(oldestKey)
	return oldestKey, true
}

func (s *store) recordEvictedKeyLocked(key warningKey) {
	if len(s.evicted) < s.warningCap {
		s.evicted[key] = struct{}{}
		return
	}
	s.evictedUntracked = true
}

func (s *store) logQuotaOverflowLocked(now time.Time, evicted warningKey, scope string, limit int) {
	if !s.lastQuotaLog.IsZero() && now.Sub(s.lastQuotaLog) < quotaLogWindow {
		return
	}
	s.lastQuotaLog = now
	s.logger.Warn("report bus per-instance warning quota exceeded: evicted oldest named-VRF warning while protecting default-instance warnings; clear stale warnings or export a larger "+envWarningCap,
		"source", evicted.source, "network-instance", evicted.networkInstance,
		"evicted-code", evicted.code, "subject", evicted.subject,
		"quota", scope, "limit", limit, "cap", s.warningCap, "code", CodeReportQuotaExceeded)
}

// evictOldestWarning removes the oldest active warning to stay within
// warningCap, preferring named-VRF warnings so default-instance warnings stay
// protected while named-VRF warnings are present. Caller MUST hold s.mu (write
// lock). O(n) over the warning map; with warningCap clamped to maxWarningCap
// (10000) the worst-case scan is fast.
func (s *store) evictOldestWarning() {
	if evictedKey, ok := s.evictOldestMatchingLocked(func(k warningKey) bool {
		return k.networkInstance != ""
	}); ok {
		s.logQuotaOverflowLocked(time.Now(), evictedKey, "global-default-protected", s.warningCap)
		return
	}
	oldestKey, ok := s.evictOldestMatchingLocked(nil)
	if !ok {
		return
	}
	s.logger.Warn("report bus full: the oldest active warning was dropped, so show warnings and the health rows no longer see it; export a larger "+envWarningCap,
		"source", oldestKey.source, "evicted-code", oldestKey.code, "subject", oldestKey.subject,
		"cap", s.warningCap, "code", CodeReportBusFull)
}

// mayHaveEvicted reports whether a warning carrying one of codes was evicted
// and neither cleared nor raised again since, so its absence from the active
// set proves nothing. Caller MUST hold s.mu (read or write lock).
func (s *store) mayHaveEvicted(codes []string) bool {
	if s.evictedUntracked {
		return true
	}
	for k := range s.evicted {
		if slices.Contains(codes, k.code) {
			return true
		}
	}
	return false
}

// CodeReportBusFull is the doctor code that names a full bus. It is spelled
// here because internal/core/diagnostic, which declares the same spelling as
// diagnostic.CodeDoctorReportBusFull, imports this package;
// TestReportBusFullRow (internal/component/plugin/doctor) compares the two.
const CodeReportBusFull = "doctor-report-bus-full"

// CodeReportQuotaExceeded is the doctor code logged when a named network
// instance exceeds its per-(source, instance) or named-VRF aggregate active
// warning quota. Its diagnostic.CodeMeta is registered in
// internal/component/plugin/server/doctor_codes.go.
const CodeReportQuotaExceeded = "doctor-report-quota-exceeded"

// CodeInternalDefect is the doctor code of a state only a defect in Ze
// produces, for a raiser that diagnostic imports and so cannot import
// diagnostic itself (internal/core/events, internal/component/plugin). It is
// the spelling diagnostic.CodeDoctorInternalDefect declares;
// TestInternalDefectCodeMatchesDiagnostic (internal/component/plugin/server)
// compares the two.
const CodeInternalDefect = "doctor-internal-defect"

// Loss is what the bus has dropped since it started: the active warnings
// evicted at the warning cap, and the error events the ring overwrote. The
// caps travel with the counts, so a reader names both, and so do the largest
// caps the env keys accept, so a fix never proposes one the clamp refuses.
type Loss struct {
	WarningsEvicted   uint64
	WarningCap        int
	WarningCapMax     int
	ErrorsOverwritten uint64
	ErrorCap          int
	ErrorCapMax       int
}

// Lost reports whether the bus dropped anything at all.
func (l Loss) Lost() bool {
	return l.WarningsEvicted > 0 || l.ErrorsOverwritten > 0
}

// Losses answers what the bus has dropped. Safe for concurrent use.
func Losses() Loss {
	s := pkg.Load()
	s.mu.RLock()
	defer s.mu.RUnlock()
	return Loss{
		WarningsEvicted:   s.warningsEvicted,
		WarningCap:        s.warningCap,
		WarningCapMax:     maxWarningCap,
		ErrorsOverwritten: s.errorsOverwritten,
		ErrorCap:          s.errorCap,
		ErrorCapMax:       maxErrorCap,
	}
}

// evictionDoubt answers, for a probe that found none of codes active, whether
// one of them may have been evicted, with the reason its health row shows. The
// reason names the cap and the fix, so the row says why it cannot answer.
func evictionDoubt(codes []string) (bool, string) {
	s := pkg.Load()
	s.mu.RLock()
	defer s.mu.RUnlock()
	if !s.mayHaveEvicted(codes) {
		return false, ""
	}
	return true, "report bus full: " + string(strconv.AppendUint(nil, s.warningsEvicted, 10)) +
		" warnings dropped at the cap of " + strconv.Itoa(s.warningCap) +
		", so this row cannot tell whether its warning is still active; export a larger " + envWarningCap
}
