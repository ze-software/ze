// Design: docs/architecture/fleet-config.md -- hub fleet task creation and show fleet task functional driver
// Related: register_managed_fleet_task.go -- registers managed/fleet-task-show
// Related: misc_fixture_managed_fleet_hold.go -- fleetHoldRun provisions hub and device stores
// Related: misc_fixture_managed_config_change_live.go -- requireImportAnswered on running hub

package fixture

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	fleetTaskShowCmd        = "show fleet task"
	fleetTaskKindConfigPush = "config-push"
	fleetTaskStateSucceeded = "succeeded"
	fleetTaskStateWaiting   = "waiting"
	fleetTaskWaitTimeout    = 45 * time.Second
)

type fleetTaskFixtureCounts struct {
	Total     int `json:"total"`
	Pending   int `json:"pending"`
	Running   int `json:"running"`
	Waiting   int `json:"waiting"`
	Succeeded int `json:"succeeded"`
	Failed    int `json:"failed"`
	Canceled  int `json:"canceled"`
	Unknown   int `json:"unknown"`
	Replaced  int `json:"replaced"`
	Skipped   int `json:"skipped"`
	Finished  int `json:"finished"`
}

type fleetTaskFixtureRow struct {
	ID     string                 `json:"id"`
	Kind   string                 `json:"kind"`
	State  string                 `json:"state"`
	Actor  string                 `json:"actor"`
	Counts fleetTaskFixtureCounts `json:"counts"`
}

type fleetTaskFixtureListEnvelope struct {
	Total   int                   `json:"total"`
	Running int                   `json:"running"`
	Tasks   []fleetTaskFixtureRow `json:"tasks"`
}

type fleetTaskFixtureTargetRow struct {
	Device        string   `json:"device"`
	State         string   `json:"state"`
	Reason        string   `json:"reason"`
	Writer        string   `json:"writer"`
	WantedVersion string   `json:"wanted-version"`
	AckVersion    string   `json:"ack-version"`
	AuditIDs      []string `json:"audit-ids,omitempty"`
}

type fleetTaskFixtureAuditEntry struct {
	Seq      uint64            `json:"seq"`
	Type     string            `json:"type"`
	Device   string            `json:"device"`
	Metadata map[string]string `json:"metadata,omitempty"`
}

type fleetTaskFixtureAuditEnvelope struct {
	Entries []fleetTaskFixtureAuditEntry `json:"entries"`
}

type fleetTaskFixtureDetailEnvelope struct {
	ID           string                      `json:"id"`
	Kind         string                      `json:"kind"`
	State        string                      `json:"state"`
	Actor        string                      `json:"actor"`
	ResultsTotal int                         `json:"results-total"`
	HasMore      bool                        `json:"has-more"`
	Results      []fleetTaskFixtureTargetRow `json:"results"`
}

// managedFleetTaskShowDriver validates spec-fleet-ui-9 WP 3c end-to-end against
// a real ze hub and device: a live configuration push creates a config-push
// task that settles Succeeded on the connected device, `show fleet task` lists
// it without a `results` field, `show fleet task <id>` and `| get results |
// where device == edge-01` return the per-device result and writer, and a
// subsequent push while disconnected creates a Waiting config-push task.
//
// Args: <hub-ssh-port> <hub-plugin-port> <hub-managed-port>.
func managedFleetTaskShowDriver(ctx context.Context, args []string) error {
	return fleetHoldRun(ctx, "managed/fleet-task-show", args, true, func(ctx context.Context, s *fleetHoldScenario) error {
		var connectedTask fleetTaskFixtureRow
		var secondTask fleetTaskFixtureRow
		if err := s.withDevice(ctx, func(daemon *cachedBootDaemon) error {
			if err := s.requireFollows(ctx, daemon, restoreClientServedRouterID, "the first connection"); err != nil {
				return err
			}
			if err := s.requireImportAnswered(ctx, fleetHoldChangedRouterID); err != nil {
				return err
			}
			row, rawList, err := s.waitFleetTaskRow(ctx, func(row fleetTaskFixtureRow) bool {
				return row.Kind == fleetTaskKindConfigPush && row.State == fleetTaskStateSucceeded
			}, "connected config-push task to succeed")
			if err != nil {
				return err
			}
			if strings.Contains(rawList, `"results"`) {
				return fmt.Errorf("show fleet task list output unexpectedly carried results field:\n%s", rawList)
			}
			if row.Actor != "the hub" {
				return fmt.Errorf("connected config-push actor=%q, want \"the hub\":\n%s", row.Actor, rawList)
			}
			connectedTask = row

			detail, rawDetail, err := s.queryFleetTaskDetail(ctx, connectedTask.ID)
			if err != nil {
				return err
			}
			if len(detail.Results) == 0 {
				return fmt.Errorf("show fleet task %s returned empty results:\n%s", connectedTask.ID, rawDetail)
			}
			wantVer := s.version(fleetHoldChangedRouterID)
			var matchedTarget *fleetTaskFixtureTargetRow
			for i := range detail.Results {
				if detail.Results[i].Device == caTrustClientName {
					matchedTarget = &detail.Results[i]
					break
				}
			}
			if matchedTarget == nil {
				return fmt.Errorf("show fleet task %s missing result row for %s:\n%s", connectedTask.ID, caTrustClientName, rawDetail)
			}
			if matchedTarget.State != fleetTaskStateSucceeded {
				return fmt.Errorf("target state=%q, want \"succeeded\":\n%s", matchedTarget.State, rawDetail)
			}
			if matchedTarget.Writer != "the hub" {
				return fmt.Errorf("target writer=%q, want \"the hub\":\n%s", matchedTarget.Writer, rawDetail)
			}
			if matchedTarget.WantedVersion != wantVer {
				return fmt.Errorf("target wanted-version=%q, want %q:\n%s", matchedTarget.WantedVersion, wantVer, rawDetail)
			}
			if matchedTarget.AckVersion != wantVer {
				return fmt.Errorf("target ack-version=%q, want %q:\n%s", matchedTarget.AckVersion, wantVer, rawDetail)
			}

			pipeCmd := fleetTaskShowCmd + " " + connectedTask.ID + " | get results | where device == " + caTrustClientName + fleetJSONCompactSuffix
			pipeRaw, err := storageLiveRequest(ctx, s.hubOperator, pipeCmd)
			if err != nil {
				return fmt.Errorf("%s: %w: %s", pipeCmd, err, pipeRaw)
			}
			var filteredRows []fleetTaskFixtureTargetRow
			if err := decodeFleetJSONPayload(pipeRaw, &filteredRows); err != nil {
				return fmt.Errorf("%s: %w: %s", pipeCmd, err, pipeRaw)
			}
			if len(filteredRows) != 1 {
				return fmt.Errorf("%s returned %+v, want 1 row for %s", pipeCmd, filteredRows, caTrustClientName)
			}
			if filteredRows[0].Device != caTrustClientName {
				return fmt.Errorf("%s returned %+v, want 1 row for %s", pipeCmd, filteredRows, caTrustClientName)
			}

			// Verify bidirectional audit<->task link (WP 4c): show fleet audit | limit task <id>
			// returns entries linked to this push task, and show fleet task <id> shows audit-ids.
			linkedEntries, rawLinked, err := s.waitTaskAuditEntries(ctx, connectedTask.ID)
			if err != nil {
				return err
			}
			var wantSeqs []string
			for i := range linkedEntries {
				if linkedEntries[i].Device == caTrustClientName && linkedEntries[i].Metadata["task"] == connectedTask.ID {
					var seqBuf textbuf.Buffer
					seqBuf.Uint(linkedEntries[i].Seq)
					wantSeqs = append(wantSeqs, seqBuf.String())
				}
			}
			if len(wantSeqs) == 0 {
				return fmt.Errorf("show fleet audit | limit task %s returned no entry for %s:\n%s",
					connectedTask.ID, caTrustClientName, rawLinked)
			}
			detailWithAudit, rawDetailWithAudit, err := s.queryFleetTaskDetail(ctx, connectedTask.ID)
			if err != nil {
				return err
			}
			if len(detailWithAudit.Results) == 0 {
				return fmt.Errorf("show fleet task %s missing linked audit-ids:\n%s",
					connectedTask.ID, rawDetailWithAudit)
			}
			if len(detailWithAudit.Results[0].AuditIDs) == 0 {
				return fmt.Errorf("show fleet task %s missing linked audit-ids:\n%s",
					connectedTask.ID, rawDetailWithAudit)
			}

			// Create a second succeeded config-push task so max-finished retention trim
			// has two finished tasks to prune between later.
			if err := s.requireImportAnswered(ctx, restoreClientServedRouterID); err != nil {
				return err
			}
			secondTask, _, err = s.waitFleetTaskRow(ctx, func(row fleetTaskFixtureRow) bool {
				return row.ID != connectedTask.ID && row.Kind == fleetTaskKindConfigPush && row.State == fleetTaskStateSucceeded
			}, "second connected config-push task to succeed")
			if err != nil {
				return err
			}
			return nil
		}); err != nil {
			return err
		}

		// Device is now disconnected; importing another config MUST open a Waiting push task.
		if err := s.hubImport(ctx, fleetHoldFurtherRouterID); err != nil {
			return err
		}
		waitingRow, rawWaitingList, err := s.waitFleetTaskRow(ctx, func(row fleetTaskFixtureRow) bool {
			return row.ID != connectedTask.ID && row.ID != secondTask.ID && row.Kind == fleetTaskKindConfigPush && row.State == fleetTaskStateWaiting
		}, "disconnected config-push task to enter waiting state")
		if err != nil {
			return err
		}
		if waitingRow.Counts.Waiting != 1 {
			return fmt.Errorf("waiting task counts.waiting=%d, want 1:\n%s", waitingRow.Counts.Waiting, rawWaitingList)
		}

		waitingDetail, rawWaitingDetail, err := s.queryFleetTaskDetail(ctx, waitingRow.ID)
		if err != nil {
			return err
		}
		wantFurtherVer := s.version(fleetHoldFurtherRouterID)
		if len(waitingDetail.Results) != 1 {
			return fmt.Errorf("waiting task %s results len=%d, want 1:\n%s", waitingRow.ID, len(waitingDetail.Results), rawWaitingDetail)
		}
		wt := waitingDetail.Results[0]
		if wt.Device != caTrustClientName {
			return fmt.Errorf("waiting task target mismatch got %+v (want device=%s state=waiting version=%s):\n%s",
				wt, caTrustClientName, wantFurtherVer, rawWaitingDetail)
		}
		if wt.State != fleetTaskStateWaiting {
			return fmt.Errorf("waiting task target mismatch got %+v (want device=%s state=waiting version=%s):\n%s",
				wt, caTrustClientName, wantFurtherVer, rawWaitingDetail)
		}
		if wt.WantedVersion != wantFurtherVer {
			return fmt.Errorf("waiting task target mismatch got %+v (want device=%s state=waiting version=%s):\n%s",
				wt, caTrustClientName, wantFurtherVer, rawWaitingDetail)
		}
		if !strings.Contains(wt.Reason, "Waiting for the device") {
			return fmt.Errorf("waiting task target reason=%q missing waiting explanation:\n%s", wt.Reason, rawWaitingDetail)
		}

		// Reload hub config lowering bus hub tasks max-finished to 1 (WP 5) and verify
		// the oldest finished task is evicted while the newest finished and waiting tasks stay.
		reloaded := fleetTaskHubConfigWithMaxFinished(args[0], args[1], args[2], 1)
		if err := fleetHoldImportBeside(ctx, s.hubImporter, s.hub, caTrustHubName+".conf", []byte(reloaded)); err != nil {
			return fmt.Errorf("reload hub setting tasks max-finished 1: %w", err)
		}
		var lastTrimRaw string
		var lastTrimErr error
		trimmed := Poll(ctx, fleetHoldDoctorAttempts, fleetStatusPollDelay, func() bool {
			env, raw, qErr := s.queryFleetTaskList(ctx)
			if raw != "" {
				lastTrimRaw = raw
			}
			lastTrimErr = qErr
			if qErr != nil {
				return false
			}
			var sawConnected, sawSecond, sawWaiting bool
			succeededCount := 0
			for i := range env.Tasks {
				t := env.Tasks[i]
				if t.ID == connectedTask.ID {
					sawConnected = true
				}
				if t.ID == secondTask.ID && t.State == fleetTaskStateSucceeded {
					sawSecond = true
				}
				if t.ID == waitingRow.ID && t.State == fleetTaskStateWaiting {
					sawWaiting = true
				}
				if t.State == fleetTaskStateSucceeded {
					succeededCount++
				}
			}
			return !sawConnected && sawSecond && sawWaiting && succeededCount == 1
		})
		if !trimmed {
			if lastTrimErr != nil {
				return fmt.Errorf("wait for tasks max-finished 1 reload trim: %w\nlast response:\n%s", lastTrimErr, lastTrimRaw)
			}
			return fmt.Errorf("wait for tasks max-finished 1 reload trim timed out (connected=%s second=%s waiting=%s)\nlast response:\n%s",
				connectedTask.ID, secondTask.ID, waitingRow.ID, lastTrimRaw)
		}

		return storageLiveOK("show fleet task listed connected and waiting config-push tasks with per-device results, writers, and pipe filtering")
	})
}

func fleetTaskHubConfigWithMaxFinished(sshPort, pluginPort, managedPort string, maxFinished int) string {
	var b textbuf.Buffer
	b.Str(restoreClientSSHListener(sshPort))
	b.Str("bus {\n    hub {\n")
	b.Str("        tasks { max-finished ").Int(int64(maxFinished)).Str("; }\n")
	b.Str("        server local { ip 127.0.0.1; port ").Str(pluginPort).
		Str("; secret \"").Str(caTrustPluginSecret).Str("\"; }\n")
	b.Str("        server remote-fleet { ip 127.0.0.1; port ").Str(managedPort).
		Str("; secret \"").Str(caTrustHubSecret).Str("\";\n")
	b.Str("            client ").Str(caTrustClientName).Str(" { secret \"").Str(caTrustClientSecret).Str("\"; }\n")
	b.Str("        }\n    }\n}\n")
	b.Str("bgp {\n    session { asn { local 65000; } }\n    router-id 10.0.0.1\n}\n")
	return b.String()
}

func (s *fleetHoldScenario) queryFleetTaskList(ctx context.Context) (fleetTaskFixtureListEnvelope, string, error) {
	cmd := fleetTaskShowCmd + fleetJSONCompactSuffix
	raw, err := storageLiveRequest(ctx, s.hubOperator, cmd)
	if err != nil {
		return fleetTaskFixtureListEnvelope{}, raw, fmt.Errorf("%s: %w: %s", cmd, err, raw)
	}
	var env fleetTaskFixtureListEnvelope
	if err := decodeFleetJSONPayload(raw, &env); err != nil {
		return fleetTaskFixtureListEnvelope{}, raw, fmt.Errorf("%s: %w: %s", cmd, err, raw)
	}
	return env, raw, nil
}

func (s *fleetHoldScenario) queryFleetTaskDetail(ctx context.Context, taskID string) (fleetTaskFixtureDetailEnvelope, string, error) {
	cmd := fleetTaskShowCmd + " " + taskID + fleetJSONCompactSuffix
	raw, err := storageLiveRequest(ctx, s.hubOperator, cmd)
	if err != nil {
		return fleetTaskFixtureDetailEnvelope{}, raw, fmt.Errorf("%s: %w: %s", cmd, err, raw)
	}
	var env fleetTaskFixtureDetailEnvelope
	if err := decodeFleetJSONPayload(raw, &env); err != nil {
		return fleetTaskFixtureDetailEnvelope{}, raw, fmt.Errorf("%s: %w: %s", cmd, err, raw)
	}
	return env, raw, nil
}

func (s *fleetHoldScenario) waitFleetTaskRow(
	ctx context.Context,
	predicate func(fleetTaskFixtureRow) bool,
	desc string,
) (fleetTaskFixtureRow, string, error) {
	waitCtx, cancel := context.WithTimeout(ctx, fleetTaskWaitTimeout)
	defer cancel()

	var matched fleetTaskFixtureRow
	var lastRaw string
	var lastErr error
	ok := Poll(waitCtx, fleetHoldDoctorAttempts, fleetStatusPollDelay, func() bool {
		env, raw, err := s.queryFleetTaskList(waitCtx)
		if raw != "" {
			lastRaw = raw
		}
		lastErr = err
		if err != nil {
			return false
		}
		for i := range env.Tasks {
			if predicate(env.Tasks[i]) {
				matched = env.Tasks[i]
				return true
			}
		}
		return false
	})
	if !ok {
		if lastErr != nil {
			return fleetTaskFixtureRow{}, lastRaw, fmt.Errorf("wait for %s: %w\nlast response:\n%s", desc, lastErr, lastRaw)
		}
		return fleetTaskFixtureRow{}, lastRaw, fmt.Errorf("wait for %s timed out\nlast response:\n%s", desc, lastRaw)
	}
	return matched, lastRaw, nil
}

func (s *fleetHoldScenario) waitTaskAuditEntries(
	ctx context.Context,
	taskID string,
) ([]fleetTaskFixtureAuditEntry, string, error) {
	waitCtx, cancel := context.WithTimeout(ctx, fleetTaskWaitTimeout)
	defer cancel()

	cmd := "show fleet audit | limit task " + taskID + fleetJSONCompactSuffix
	var matched []fleetTaskFixtureAuditEntry
	var lastRaw string
	var lastErr error
	ok := Poll(waitCtx, fleetHoldDoctorAttempts, fleetStatusPollDelay, func() bool {
		raw, err := storageLiveRequest(waitCtx, s.hubOperator, cmd)
		if raw != "" {
			lastRaw = raw
		}
		lastErr = err
		if err != nil {
			return false
		}
		var env fleetTaskFixtureAuditEnvelope
		if decErr := decodeFleetJSONPayload(raw, &env); decErr != nil {
			lastErr = decErr
			return false
		}
		if len(env.Entries) == 0 {
			return false
		}
		matched = env.Entries
		return true
	})
	if !ok {
		if lastErr != nil {
			return nil, lastRaw, fmt.Errorf("wait for %s: %w\nlast response:\n%s", cmd, lastErr, lastRaw)
		}
		return nil, lastRaw, fmt.Errorf("wait for %s timed out\nlast response:\n%s", cmd, lastRaw)
	}
	return matched, lastRaw, nil
}

func decodeFleetJSONPayload(raw string, dst any) error {
	start := strings.IndexAny(raw, "[{")
	if start < 0 {
		return errors.New("CLI answer carries no JSON document")
	}
	trimmed := bytes.TrimSpace([]byte(raw[start:]))
	if len(trimmed) > 0 {
		if trimmed[0] == '{' {
			var envelope struct {
				Data json.RawMessage `json:"data"`
			}
			if err := json.Unmarshal(trimmed, &envelope); err == nil {
				if len(envelope.Data) > 0 {
					return json.Unmarshal(envelope.Data, dst)
				}
			}
		}
	}
	return json.NewDecoder(bytes.NewReader(trimmed)).Decode(dst)
}
