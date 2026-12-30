// Design: docs/architecture/zefs-format.md -- the meta/plugin/last-stop key
// Related: failure_policy.go -- stopDaemonForPlugin, which records a plugin-caused stop
// Related: startup.go -- signalStartupComplete, which settles the record at the end of startup
//
// The last-stop record is why ze last stopped itself: a plugin whose failure
// policy is fatal failed, the boot refused a plugin, the start was refused for
// an external plugin's config schema (external_schema_report.go) or for any
// other cause met before ze served (RecordStartRefused), dependency
// ordering failed during shutdown, or a stop-time cleanup ran late. Nothing else survives the stop, so the next `ze doctor` reads this
// record to name the cause. It is written to the daemon's store before the
// stop, and deleted when the next start completes cleanly, so it never names a
// stale reason after a clean restart. It names the run that wrote it, so a
// run that stops again without a clean start replaces it rather than adding
// to the earlier run's reasons.

package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"slices"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/component/plugin/stage1"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/statestore"
	"github.com/ze-software/ze/pkg/zefs"
)

// LastStopReason is why one entry of the record was written. The zero value is
// a reason nobody set, which RecordLastStop refuses.
type LastStopReason uint8

const (
	LastStopUnspecified LastStopReason = iota
	// LastStopFatalPolicy: a plugin whose failure policy is fatal failed, and
	// ze stopped itself (stopDaemonForPlugin).
	LastStopFatalPolicy
	// LastStopBootRefused: startup ended with an error, so ze did not start.
	LastStopBootRefused
	// LastStopCleanupLate: a plugin engine or the config transaction did not
	// finish its cleanup before the stop went on.
	LastStopCleanupLate
	// LastStopSchemaRefused: the join of the YANG modules the declared external
	// plugins brought refused one, before the config was parsed, so ze did not
	// start (RecordRefusedSchemaStop).
	LastStopSchemaRefused
	// LastStopSchemaUndeclared: the config load was refused for a name no
	// schema defines while ze held no config schema of a declared external
	// plugin, so ze did not start (RecordUndeclaredSchemaStop).
	LastStopSchemaUndeclared
	// LastStopShutdownOrder: the stop could not resolve dependency order and
	// therefore had to stop all remaining plugins together.
	LastStopShutdownOrder
	// LastStopBuildRegistrationUnheld: a module compiled into ze names a
	// ze:validate function or a ze:reference source this ze does not hold, so
	// ze did not start (RecordUnheldRegistrationStop).
	LastStopBuildRegistrationUnheld
	// LastStopDependencyRefused retains a fatal startup diagnostic supplied by
	// the component that owns the unavailable dependency.
	LastStopDependencyRefused
	// LastStopStartRefused: the start ended before ze served anything, on a
	// cause no other reason names (RecordStartRefused).
	LastStopStartRefused
)

// lastStopEntriesMax bounds the record. The first entries of the run are
// kept, because the run's first stop reason is the cause and later ones are
// usually its effects; the rest are counted in Dropped.
const lastStopEntriesMax = 16

// lastStopRun names this run of ze in the record: the moment this process
// loaded the package, to the nanosecond. It is a process value, because the
// record says why the ze process stopped, and every server the process holds
// writes the same record. One run's stop reasons share it, and a later
// process gets its own.
var lastStopRun = time.Now().UTC()

// Code is the default doctor code for this reason. A dependency refusal
// carries its owning component's code on the entry when available.
func (r LastStopReason) Code() string {
	switch r {
	case LastStopFatalPolicy, LastStopBootRefused, LastStopDependencyRefused:
		return CodeDoctorPluginFatalStop
	case LastStopCleanupLate:
		return process.CodeDoctorPluginStopCleanupLate
	case LastStopSchemaRefused:
		return stage1.CodeDoctorPluginSchemaRefused
	case LastStopSchemaUndeclared:
		return stage1.CodeDoctorPluginSchemaUndeclared
	case LastStopShutdownOrder:
		return process.CodeDoctorPluginShutdownOrder
	case LastStopBuildRegistrationUnheld:
		return diagnostic.CodeDoctorBuildRegistrationUnheld
	case LastStopStartRefused:
		return CodeDoctorStartRefused
	case LastStopUnspecified:
		panic("BUG: LastStopReason.Code on an unspecified reason")
	}
	panic("BUG: LastStopReason.Code on an unknown reason")
}

// MarshalText spells the reason for the stored JSON.
func (r LastStopReason) MarshalText() ([]byte, error) {
	switch r {
	case LastStopFatalPolicy:
		return []byte("fatal-policy"), nil
	case LastStopBootRefused:
		return []byte("boot-refused"), nil
	case LastStopCleanupLate:
		return []byte("stop-cleanup-late"), nil
	case LastStopSchemaRefused:
		return []byte("schema-refused"), nil
	case LastStopSchemaUndeclared:
		return []byte("schema-undeclared"), nil
	case LastStopShutdownOrder:
		return []byte("shutdown-order-failed"), nil
	case LastStopBuildRegistrationUnheld:
		return []byte("build-registration-unheld"), nil
	case LastStopDependencyRefused:
		return []byte("dependency-refused"), nil
	case LastStopStartRefused:
		return []byte("start-refused"), nil
	case LastStopUnspecified:
		return nil, errors.New("last-stop reason is unspecified")
	}
	return nil, fmt.Errorf("last-stop reason %d is unknown", r)
}

// UnmarshalText reads a stored reason. The record is read from disk, so an
// unknown spelling is refused rather than read as some reason.
func (r *LastStopReason) UnmarshalText(text []byte) error {
	switch string(text) {
	case "fatal-policy":
		*r = LastStopFatalPolicy
	case "boot-refused":
		*r = LastStopBootRefused
	case "stop-cleanup-late":
		*r = LastStopCleanupLate
	case "schema-refused":
		*r = LastStopSchemaRefused
	case "schema-undeclared":
		*r = LastStopSchemaUndeclared
	case "shutdown-order-failed":
		*r = LastStopShutdownOrder
	case "build-registration-unheld":
		*r = LastStopBuildRegistrationUnheld
	case "dependency-refused":
		*r = LastStopDependencyRefused
	case "start-refused":
		*r = LastStopStartRefused
	default:
		return fmt.Errorf("last-stop reason %q is unknown", text)
	}
	return nil
}

// LastStopEntry is one recorded reason.
type LastStopEntry struct {
	Reason LastStopReason `json:"reason"`
	// DiagnosticCode is set by the dependency owner for LastStopDependencyRefused.
	DiagnosticCode string `json:"diagnostic-code,omitempty"`
	// Plugin names the plugin, or for a late cleanup the owner, that caused
	// the entry. A boot refusal names it when the refusal is a missing
	// dependency (registry.MissingDependencyError); any other refusal leaves
	// it empty and Detail carries the whole refusal.
	Plugin string `json:"plugin,omitempty"`
	Detail string `json:"detail"`
	// Fix is the command the refusal behind the entry names, kept so the
	// doctor row gives it as the refusal did. Empty when the refusal named
	// none: the row then points at ze's log up to Time.
	Fix  string    `json:"fix,omitempty"`
	Time time.Time `json:"time"`
}

// LastStop is the whole record: the run that wrote it (lastStopRun), its
// entries in the order they were written, and how many more were written past
// lastStopEntriesMax.
type LastStop struct {
	Run     time.Time       `json:"run"`
	Entries []LastStopEntry `json:"entries"`
	Dropped int             `json:"dropped,omitempty"`
}

// lastStopMu serializes the record's read-modify-write within this process.
var lastStopMu sync.Mutex

// RecordLastStop appends entry to this run's record in the daemon's store,
// stamped with the current time, and replaces a record an earlier run wrote.
// It refuses an unspecified reason and an empty detail, and answers
// statestore.ErrUnavailable when the daemon has no store. Safe for concurrent
// use.
func RecordLastStop(entry LastStopEntry) error {
	return recordLastStopIn(lastStopRun, entry)
}

// recordLastStopIn is RecordLastStop for the run named run, which a test
// passes to play two runs in one process.
func recordLastStopIn(run time.Time, entry LastStopEntry) error {
	if entry.Reason == LastStopUnspecified {
		return errors.New("last-stop entry has no reason")
	}
	if entry.Detail == "" {
		return errors.New("last-stop entry has no detail")
	}
	if entry.Reason == LastStopDependencyRefused {
		if diagnostic.Lookup(entry.DiagnosticCode) == nil {
			return fmt.Errorf("unregistered startup dependency diagnostic code %q", entry.DiagnosticCode)
		}
	}
	// The detail is bounded as the report bus bounds a message, and cut at a
	// rune boundary: the doctor row carries it.
	entry.Detail = report.FitMessage(entry.Detail)
	entry.Time = time.Now().UTC()

	lastStopMu.Lock()
	defer lastStopMu.Unlock()
	record, _, err := ReadLastStop()
	if err != nil {
		return err
	}
	// Within a run the first reason is the cause and the later ones are its
	// effects, so they append. A record another run wrote names an earlier
	// stop, which is not why ze stops now, so this run's first reason starts
	// a new record, with its own bound and its own drop count.
	if !record.Run.Equal(run) {
		record = LastStop{Run: run}
	}
	if len(record.Entries) < lastStopEntriesMax {
		record.Entries = append(record.Entries, entry)
	} else {
		record.Dropped++
	}
	data, err := json.Marshal(record)
	if err != nil {
		return fmt.Errorf("encode last-stop record: %w", err)
	}
	return statestore.Write(zefs.KeyPluginLastStop.Pattern, data)
}

// RecordStopCleanupLate records that owner (a plugin engine, or the config
// transaction) did not finish its cleanup before the stop went on, detail
// saying what was left. A failed write is logged, because the stop goes on
// either way. Safe for concurrent use.
func RecordStopCleanupLate(owner, detail string) {
	recordLastStopLogged(LastStopEntry{Reason: LastStopCleanupLate, Plugin: owner, Detail: detail})
}

// RecordRefusedSchemaStop writes to the last-stop record that this start ended
// because the join refused a declared module: the refusal's problem and why,
// and its fix. The report bus ends with the process, so this record is what
// the next `ze doctor` reads, with no daemon running, to report
// doctor-plugin-schema-refused; the next clean start deletes it
// (Server.settleLastStop). It reports whether the record was written; a failed
// write is logged under the same code.
//
// The caller MUST call it only where the start ends: the record says why ze
// did not start.
func RecordRefusedSchemaStop(refusal error) bool {
	detail, fix := stage1.RefusalParts(refusal, "")
	return recordLastStopLogged(LastStopEntry{Reason: LastStopSchemaRefused, Detail: detail, Fix: fix})
}

// RecordUndeclaredSchemaStop writes to the last-stop record that this start
// ended on a config name no schema defines while ze held no config schema of
// the declared external plugin named name: refusal says why ze holds none and
// names the fix (the Err of the plugin's EarlyDeclaration, or
// stage1.SchemalessRefusal). The next `ze doctor` reads it to report
// doctor-plugin-schema-undeclared with no daemon running, and the next clean
// start deletes it. It reports whether the record was written.
//
// The caller MUST call it only where the load refused such a name and the
// start ends. A plugin that gave no schema refuses nothing by itself, and a
// daemon that starts reports it from the report bus (stage1.ReportUndeclaredSchema).
func RecordUndeclaredSchemaStop(name string, refusal error) bool {
	detail, fix := stage1.RefusalParts(refusal, "")
	return recordLastStopLogged(LastStopEntry{Reason: LastStopSchemaUndeclared, Plugin: name, Detail: detail, Fix: fix})
}

// RecordStartRefused writes to the last-stop record that this start ended at
// stage, before ze served anything, because of refusal. The next `ze doctor`
// reads it to report doctor-start-refused with no daemon running, and the next
// clean start deletes it.
//
// It writes nothing when this run already recorded why it stops: that entry is
// the cause, and one fault gives one row. It also writes nothing when the
// daemon has no store, because the caller has logged the refusal and no record
// can hold it. It reports whether it wrote an entry.
//
// The caller MUST call it only where the start ends, and after any more exact
// record of the same refusal.
func RecordStartRefused(stage string, refusal error) bool {
	record, _, err := ReadLastStop()
	if errors.Is(err, statestore.ErrUnavailable) {
		return false
	}
	// Any other read error is met again, and logged, by the write below.
	if err == nil && record.namesCauseOf(lastStopRun) {
		return false
	}
	detail, fix := stage1.RefusalParts(refusal, "")
	return recordLastStopLogged(LastStopEntry{Reason: LastStopStartRefused, Detail: stage + ": " + detail, Fix: fix})
}

// namesCauseOf reports whether the record holds a reason the run named run
// stopped for. A late cleanup and a lost shutdown order are effects of a stop,
// so they name no cause.
func (l *LastStop) namesCauseOf(run time.Time) bool {
	if !l.Run.Equal(run) {
		return false
	}
	return slices.ContainsFunc(l.Entries, func(entry LastStopEntry) bool {
		return entry.Reason != LastStopCleanupLate && entry.Reason != LastStopShutdownOrder
	})
}

// ReadLastStop answers the record, false when none is stored, or the read or
// decode error; statestore.ErrUnavailable when this process has no store. The
// local doctor checks read it on the run after the stop. Safe for concurrent
// use.
func ReadLastStop() (LastStop, bool, error) {
	data, found, err := statestore.Read(zefs.KeyPluginLastStop.Pattern)
	if err != nil {
		return LastStop{}, false, err
	}
	if !found {
		return LastStop{}, false, nil
	}
	return decodeLastStop(data)
}

// ReadLastStopFrom answers the record from store, the handle a doctor check is
// given: the local `ze doctor` process registers no statestore, so it reads
// the daemon's store through the handle it opened. False when none is stored.
func ReadLastStopFrom(store statestore.Storage) (LastStop, bool, error) {
	data, err := store.ReadKey(zefs.KeyPluginLastStop.Pattern)
	if errors.Is(err, fs.ErrNotExist) {
		return LastStop{}, false, nil
	}
	if err != nil {
		return LastStop{}, false, fmt.Errorf("read %s: %w", zefs.KeyPluginLastStop.Pattern, err)
	}
	return decodeLastStop(data)
}

// decodeLastStop decodes a stored record.
func decodeLastStop(data []byte) (LastStop, bool, error) {
	var record LastStop
	if err := json.Unmarshal(data, &record); err != nil {
		return LastStop{}, false, fmt.Errorf("decode %s: %w", zefs.KeyPluginLastStop.Pattern, err)
	}
	return record, true, nil
}

// clearLastStop deletes the record. An absent record is no error.
func clearLastStop() error {
	lastStopMu.Lock()
	defer lastStopMu.Unlock()
	return statestore.Delete(zefs.KeyPluginLastStop.Pattern)
}

// recordLastStopLogged writes entry and logs a failure at Warn, under the
// entry's own doctor code: the stop goes on, and without the record the next
// `ze doctor` cannot name its cause. It reports whether the record was
// written, so a caller that tells the operator to run `ze doctor` can say
// instead that doctor cannot answer.
//
// Each reason's line names its code as a constant, so the doctor-coverage
// gate reads which check declares it.
func recordLastStopLogged(entry LastStopEntry) bool {
	err := RecordLastStop(entry)
	if err == nil {
		return true
	}
	if entry.Reason == LastStopCleanupLate {
		logger().Warn("could not record why ze is stopping, so the next ze doctor cannot name it; run ze init if this daemon has no store",
			"plugin", entry.Plugin, "detail", entry.Detail, "error", err, "code", process.CodeDoctorPluginStopCleanupLate)
		return false
	}
	if entry.Reason == LastStopShutdownOrder {
		logger().Warn("could not record the shutdown ordering failure, so local doctor cannot name it after the stop; inspect the store with ze data list",
			"plugin", entry.Plugin, "detail", entry.Detail, "error", err,
			"fix", "ze data list", "code", process.CodeDoctorPluginShutdownOrder)
		report.RaiseErrorFix(serverEventSource, process.CodeDoctorPluginShutdownOrder, "last-stop-record",
			report.FitMessage("shutdown ordering failure could not be recorded, so local doctor cannot report it after the stop: "+err.Error()),
			"ze data list")
		return false
	}
	if entry.Reason == LastStopSchemaRefused {
		logger().Warn("could not record why ze is stopping, so the next ze doctor cannot name it; run ze init if this daemon has no store",
			"plugin", entry.Plugin, "detail", entry.Detail, "error", err, "code", stage1.CodeDoctorPluginSchemaRefused)
		return false
	}
	if entry.Reason == LastStopSchemaUndeclared {
		logger().Warn("could not record why ze is stopping, so the next ze doctor cannot name it; run ze init if this daemon has no store",
			"plugin", entry.Plugin, "detail", entry.Detail, "error", err, "code", stage1.CodeDoctorPluginSchemaUndeclared)
		return false
	}
	if entry.Reason == LastStopBuildRegistrationUnheld {
		logger().Warn("could not record why ze is stopping, so the next ze doctor cannot name it; run ze init if this daemon has no store",
			"detail", entry.Detail, "error", err, "code", diagnostic.CodeDoctorBuildRegistrationUnheld)
		return false
	}
	if entry.Reason == LastStopStartRefused {
		logger().Warn("could not record why ze did not start, so the next ze doctor cannot name it; inspect the store with ze data list",
			"detail", entry.Detail, "error", err, "code", CodeDoctorStartRefused)
		return false
	}
	logger().Warn("could not record why ze is stopping, so the next ze doctor cannot name it; run ze init if this daemon has no store",
		"plugin", entry.Plugin, "detail", entry.Detail, "error", err, "code", CodeDoctorPluginFatalStop)
	return false
}

// recordStop is recordLastStopLogged for a stop this server causes, and marks
// the server so the end of its own startup does not delete the record. It
// reports whether the record was written.
func (s *Server) recordStop(entry LastStopEntry) bool {
	s.lastStopRecorded.Store(true)
	return recordLastStopLogged(entry)
}

// settleLastStop runs when startup completes. A server that already recorded
// a stop of its own (a fatal plugin that failed during startup) leaves the
// record as it is: that stop is the cause, and the startup error it brought
// is its effect, so recording the refusal too would give one fault two rows.
// Otherwise a startup that ended with an error is a boot refusal and is
// recorded, and a clean start deletes the record of the previous stop.
func (s *Server) settleLastStop() {
	if s.lastStopRecorded.Load() {
		return
	}
	if s.startupErr != nil {
		entry := LastStopEntry{Reason: LastStopBootRefused, Detail: s.startupErr.Error()}
		if missing, ok := errors.AsType[*registry.MissingDependencyError](s.startupErr); ok {
			entry.Plugin = missing.Plugin
		}
		s.recordStop(entry)
		return
	}
	if err := clearLastStop(); err != nil {
		if errors.Is(err, statestore.ErrUnavailable) {
			// refuse-by-default: guards ReadLastStop -- with no store no record exists to clear, and the reader answers ErrUnavailable itself
			return
		}
		logger().Warn("could not delete the record of why ze last stopped, so ze doctor may name a stale cause; check the store with ze data registered",
			"error", err, "code", CodeDoctorPluginFatalStop)
	}
}
