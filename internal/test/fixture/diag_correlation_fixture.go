// Design: docs/guide/command-reference.md -- show system reload, show system watchdog
// Overview: register_diag_correlation.go -- the fixture name this file serves
// Related: live_answer_fixture.go -- askLiveJSON and the claims

package fixture

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	diagReloadStatus  = "show system reload | status"
	diagReloadHistory = "show system reload | history"
	diagRequestReload = "request reload"
	diagOperationKey  = "operation-id"
	diagRunningConfig = "running.conf"
	// diagPollDelay paces the waits for the watchdog and for a recorded reload.
	diagPollDelay = 100 * time.Millisecond
)

type diagWatchdog struct {
	Running    bool   `json:"running"`
	Ticks      uint64 `json:"ticks"`
	StallCount *int   `json:"stall-count"`
	Probes     []struct {
		Name    string `json:"name"`
		Stalled *bool  `json:"stalled"`
	} `json:"probes"`
}

// healthy answers whether the watchdog lists the probe, not stalled.
func (w *diagWatchdog) healthy(name string) bool {
	for index := range w.Probes {
		if w.Probes[index].Name == name {
			return isValue(w.Probes[index].Stalled, false)
		}
	}
	return false
}

type diagSnapshot struct {
	Runtime struct {
		WatchdogRunning  bool `json:"watchdog-running"`
		StallCount       *int `json:"stall-count"`
		HungHandlerCount *int `json:"hung-handler-count"`
		BadPacketCount   int  `json:"bad-packet-count"`
	} `json:"runtime"`
}

type diagReloadState struct {
	Generation  *int   `json:"generation"`
	LastOutcome string `json:"last-outcome"`
	LastOpID    string `json:"last-operation-id"`
}

type diagReloadEntry struct {
	Generation int    `json:"generation"`
	OpID       string `json:"operation-id"`
	Trigger    string `json:"trigger"`
	Outcome    string `json:"outcome"`
	DurationMS *int64 `json:"duration-ms"`
	Error      string `json:"error"`
}

// records answers whether the entry is the reload of this generation, outcome
// and operation, with a trigger and a duration.
func (e *diagReloadEntry) records(generation int, outcome, opID string) []liveClaim {
	var tb textbuf.Buffer
	entry := tb.Str("the entry of generation ").Int(int64(generation)).String()
	return []liveClaim{
		{entry + " sits at its place, newest first", e.Generation == generation},
		{entry + " has outcome " + outcome, e.Outcome == outcome},
		{entry + " has the operation ID of the status", e.OpID == opID},
		{entry + " has a trigger", e.Trigger != ""},
		{entry + " has a duration", e.DurationMS != nil && *e.DurationMS >= 0},
	}
}

type diagReloadEntries struct {
	Count   *int              `json:"count"`
	Entries []diagReloadEntry `json:"entries"`
}

// diagOperationRows are audit or log rows, of which a step reads two fields.
type diagOperationRows struct {
	Entries []struct {
		OpID   string `json:"operation-id"`
		Action string `json:"action"`
	} `json:"entries"`
}

// allOf answers whether there is a row and every row names the operation.
func (r *diagOperationRows) allOf(opID string) bool {
	for index := range r.Entries {
		if r.Entries[index].OpID != opID {
			return false
		}
	}
	return len(r.Entries) > 0
}

// awaitLiveJSON asks command until settled accepts the decoded answer. An ask
// that fails ends the wait at once.
func awaitLiveJSON[T any](ctx context.Context, command, what string, settled func(*T) bool) (*liveAnswer, *T, error) {
	var answer *liveAnswer
	var value *T
	var askErr error
	arrived := Poll(ctx, WaitAttempts(15, diagPollDelay, 150), diagPollDelay, func() bool {
		value = new(T)
		answer, askErr = askLiveJSON(ctx, command, value)
		return askErr != nil || settled(value)
	})
	if askErr != nil {
		return nil, nil, askErr
	}
	if !arrived {
		return nil, nil, fmt.Errorf("wait for %s: %w", what, answer.require(liveClaim{what, false}))
	}
	return answer, value, nil
}

// diagCheckWatchdog checks the liveness watchdog and the diagnostics summary of it,
// and answers the ticks it had counted.
func diagCheckWatchdog(ctx context.Context) (uint64, error) {
	answer, watchdog, err := awaitLiveJSON(ctx, "show system watchdog", "a running watchdog that has ticked",
		func(w *diagWatchdog) bool { return w.Running && w.Ticks > 0 })
	if err != nil {
		return 0, err
	}
	if err := answer.require(
		liveClaim{"the config-tx-lock probe is healthy", watchdog.healthy("config-tx-lock")},
		liveClaim{"the command-handlers probe is healthy", watchdog.healthy("command-handlers")},
		liveClaim{"stall-count is 0", isValue(watchdog.StallCount, 0)},
	); err != nil {
		return 0, err
	}
	var snapshot diagSnapshot
	answer, err = askLiveJSON(ctx, "show system diagnostics", &snapshot)
	if err != nil {
		return 0, err
	}
	if err := answer.require(
		liveClaim{"runtime watchdog-running is true", snapshot.Runtime.WatchdogRunning},
		liveClaim{"runtime stall-count is 0", isValue(snapshot.Runtime.StallCount, 0)},
		liveClaim{"runtime hung-handler-count is 0", isValue(snapshot.Runtime.HungHandlerCount, 0)},
	); err != nil {
		return 0, err
	}
	return watchdog.Ticks, nil
}

// diagReload puts source in place of the running configuration and asks for a
// reload.
func diagReload(ctx context.Context, source string) (*liveAnswer, error) {
	content, err := os.ReadFile(source) //nolint:gosec // the callers pass a constant name in the test's directory
	if err != nil {
		return nil, fmt.Errorf("read the next configuration: %w", err)
	}
	if err := busWriteAtomicFile(diagRunningConfig, string(content)); err != nil {
		return nil, err
	}
	return askLive(ctx, diagRequestReload)
}

// diagAwaitReload waits until the daemon has recorded the reload of this
// generation, checks its outcome, and answers its operation ID.
func diagAwaitReload(ctx context.Context, generation int, outcome string) (string, error) {
	answer, state, err := awaitLiveJSON(ctx, diagReloadStatus, "the recorded "+outcome+" reload",
		func(s *diagReloadState) bool { return s.Generation != nil && *s.Generation >= generation })
	if err != nil {
		return "", err
	}
	if err := answer.require(
		liveClaim{"generation counts each reload once", isValue(state.Generation, generation)},
		liveClaim{"last-outcome is " + outcome, state.LastOutcome == outcome},
		liveClaim{"last-operation-id is set", state.LastOpID != ""},
	); err != nil {
		return "", err
	}
	return state.LastOpID, nil
}

// diagRunReloads drives one reload the daemon applies and one it refuses, and
// answers the operation ID of each.
func diagRunReloads(ctx context.Context) (applied, failed string, err error) {
	var initial diagReloadState
	answer, err := askLiveJSON(ctx, diagReloadStatus, &initial)
	if err != nil {
		return "", "", err
	}
	if err := answer.require(liveClaim{"generation is 0 before any reload", isValue(initial.Generation, 0)}); err != nil {
		return "", "", err
	}
	answer, err = diagReload(ctx, "applied.conf")
	if err != nil {
		return "", "", err
	}
	if err := answer.require(liveClaim{"the valid configuration is accepted", answer.code == 0}); err != nil {
		return "", "", err
	}
	applied, err = diagAwaitReload(ctx, 1, dynReloadOutcomeOK)
	if err != nil {
		return "", "", err
	}
	answer, err = diagReload(ctx, "rejected.conf")
	if err != nil {
		return "", "", err
	}
	if err := answer.refused("dns-source"); err != nil {
		return "", "", err
	}
	failed, err = diagAwaitReload(ctx, 2, outcomeFailed)
	if err != nil {
		return "", "", err
	}
	if failed == applied {
		return "", "", fmt.Errorf("both reloads carry the operation ID %s", applied)
	}
	return applied, failed, nil
}

// diagCheckHistory checks both recorded reloads, then one of them by its
// operation ID.
func diagCheckHistory(ctx context.Context, applied, failed string) error {
	var history diagReloadEntries
	answer, err := askLiveJSON(ctx, diagReloadHistory, &history)
	if err != nil {
		return err
	}
	if err := answer.require(
		liveClaim{"count is 2", isValue(history.Count, 2)},
		liveClaim{"there are two entries", len(history.Entries) == 2},
	); err != nil {
		return err
	}
	newest, oldest := &history.Entries[0], &history.Entries[1]
	claims := slices.Concat(newest.records(2, outcomeFailed, failed), oldest.records(1, dynReloadOutcomeOK, applied))
	claims = append(claims, liveClaim{"the failed entry says its error", newest.Error != ""})
	if err := answer.require(claims...); err != nil {
		return err
	}

	var one diagReloadEntries
	answer, err = askLiveJSON(ctx, diagReloadHistory+diagLimitOperation(failed), &one)
	if err != nil {
		return err
	}
	if err := answer.require(
		liveClaim{"count is 1", isValue(one.Count, 1)},
		liveClaim{"there is one entry", len(one.Entries) == 1},
	); err != nil {
		return err
	}
	return answer.require(liveClaim{"the entry is the failed reload", one.Entries[0].OpID == failed})
}

func diagLimitOperation(opID string) string {
	return " | limit operation " + opID
}

// diagCheckRecords checks that the audit store holds the applied reload and the
// log holds the failed one, each selected by operation ID alone.
func diagCheckRecords(ctx context.Context, applied, failed string) error {
	var audit diagOperationRows
	answer, err := askLiveJSON(ctx, "show audit"+diagLimitOperation(applied), &audit)
	if err != nil {
		return err
	}
	reloadAudited := false
	for index := range audit.Entries {
		if audit.Entries[index].Action == "daemon-reload" {
			reloadAudited = true
		}
	}
	if err := answer.require(
		liveClaim{"there are audit rows, all of the applied reload", audit.allOf(applied)},
		liveClaim{"one audit row is the daemon-reload action", reloadAudited},
	); err != nil {
		return err
	}
	var logged diagOperationRows
	answer, err = askLiveJSON(ctx, "show log recent"+diagLimitOperation(failed), &logged)
	if err != nil {
		return err
	}
	return answer.require(liveClaim{"there are log rows, all of the failed reload", logged.allOf(failed)})
}

// diagHeldRows answers the rows that carry the operation.
func diagHeldRows(rows []map[string]any, opID string) []map[string]any {
	var held []map[string]any
	for _, row := range rows {
		if row[diagOperationKey] == opID {
			held = append(held, row)
		}
	}
	return held
}

// diagCheckSelection checks `| limit operation` against what the whole answer
// holds. A held ID answers its exact rows. An ID that no row carries is
// refused, never answered with an empty list.
func diagCheckSelection(ctx context.Context, command, key, opID string) error {
	_, whole, err := askLiveRows(ctx, command, key)
	if err != nil {
		return err
	}
	held := diagHeldRows(whole, opID)
	selection := command + diagLimitOperation(opID)
	if len(held) > 0 {
		answer, selected, err := askLiveRows(ctx, selection, key)
		if err != nil {
			return err
		}
		return answer.require(liveClaim{"the selection is exactly the rows that carry the ID", reflect.DeepEqual(selected, held)})
	}
	answer, err := askLive(ctx, selection+" | json")
	if err != nil {
		return err
	}
	var refusal textbuf.Buffer
	return answer.require(
		liveClaim{"an ID no row carries exits 1", answer.code == 1},
		liveClaim{"an ID no row carries answers no stdout", answer.stdout == ""},
		liveClaim{"the refusal names the command and the ID", strings.Contains(answer.stderr,
			refusal.Str(command).Str(" holds no operation ").Quoted(opID).String())},
		liveClaim{"the refusal names the command that lists them", strings.Contains(answer.stderr, "fix: "+command)},
	)
}

// askLiveRows decodes the one list an answer holds under key, whatever other
// fields stand beside it.
func askLiveRows(ctx context.Context, command, key string) (*liveAnswer, []map[string]any, error) {
	var fields map[string]json.RawMessage
	answer, err := askLiveJSON(ctx, command, &fields)
	if err != nil {
		return nil, nil, err
	}
	if err := answer.require(liveClaim{"it holds " + key, fields[key] != nil}); err != nil {
		return nil, nil, err
	}
	var rows []map[string]any
	if err := json.Unmarshal(fields[key], &rows); err != nil {
		return nil, nil, fmt.Errorf("decode %s in the answer of `ze cli -c %q`: %w", key, command, err)
	}
	// A null decodes to no list, and the daemon owes a list.
	if err := answer.require(liveClaim{key + " is a list", rows != nil}); err != nil {
		return nil, nil, err
	}
	return answer, rows, nil
}

// diagCorrelation implements `le test fixture plugin/diag-correlation`, run in
// the directory that holds running.conf, applied.conf and rejected.conf.
func diagCorrelation(ctx context.Context, args []string) error {
	if err := refuseArguments("plugin/diag-correlation", args); err != nil {
		return err
	}
	ticks, err := diagCheckWatchdog(ctx)
	if err != nil {
		return err
	}
	applied, failed, err := diagRunReloads(ctx)
	if err != nil {
		return err
	}
	if err := errors.Join(
		diagCheckHistory(ctx, applied, failed),
		diagCheckRecords(ctx, applied, failed),
		diagCheckSelection(ctx, "show errors", "errors", failed),
		diagCheckSelection(ctx, "show event recent", "events", applied),
		requireLiveRefusal(ctx, "show log recent | limit operation", "operation"),
		requireDiagnosticExplained(ctx, "doctor-command-handler-hung"),
		requireDiagnosticExplained(ctx, "doctor-daemon-stall-detected"),
	); err != nil {
		return err
	}
	var tb textbuf.Buffer
	return tb.Str("OK: verified watchdog ticks=").Uint(ticks).Str(" op_applied=").Str(applied).
		Str(" op_failed=").Str(failed).Byte('\n').StdOut()
}
