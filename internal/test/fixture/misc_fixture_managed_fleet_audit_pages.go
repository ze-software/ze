// Design: docs/architecture/fleet-config.md -- fleet audit paging functional test driver
// Related: register_managed_fleet_audit.go -- registers managed/fleet-audit-pages
// Related: misc_fixture_managed_fleet_audit.go -- fleetAuditFixtureRow, the receipt constants and requireDescendingSeq
// Related: misc_fixture_managed_fleet_hold.go -- fleetHoldRun provisions hub and device stores

package fixture

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/ze-software/ze/pkg/fleet"
)

const (
	// fleetAuditPageLimit is the most entries one answer may hold.
	fleetAuditPageLimit = 1000
	// fleetAuditPagesFirst is how many receipts the hub holds before the walk:
	// more than one page.
	fleetAuditPagesFirst = 1010
	// fleetAuditPagesLater is how many more arrive between the two pages.
	fleetAuditPagesLater = 40
	// fleetAuditActorFilter selects the receipts and nothing else: the hub
	// records its own events as service:managed-hub.
	fleetAuditActorFilter = " | limit actor " + fleetAuditExpectedActor
)

type fleetAuditFixturePage struct {
	Entries []fleetAuditFixtureRow `json:"entries"`
	HasMore *bool                  `json:"has-more"`
	Cursor  string                 `json:"cursor"`
}

// managedFleetAuditPagesDriver records more than one page of audit entries on a
// real hub through the device receipt verb, then reads them back over SSH page
// by page. Between the two pages more entries arrive and the hub restarts, and
// the pages must still hold each entry of the first moment exactly once.
//
// Args: <hub-ssh-port> <hub-plugin-port> <hub-managed-port>.
func managedFleetAuditPagesDriver(ctx context.Context, args []string) error {
	return fleetHoldRun(ctx, "managed/fleet-audit-pages", args, false, func(ctx context.Context, s *fleetHoldScenario) error {
		oldest := time.Now().UTC().Truncate(time.Second).Add(-6 * time.Hour)
		firstPage, err := s.readFirstAuditPage(ctx, oldest)
		if err != nil {
			return err
		}
		if err := s.restartHub(ctx); err != nil {
			return fmt.Errorf("restart hub between two audit pages: %w", err)
		}

		lastPage, raw, err := s.queryAuditPage(ctx, fleetAuditActorFilter+" | limit cursor "+firstPage.Cursor)
		if err != nil {
			return err
		}
		if *lastPage.HasMore {
			return fmt.Errorf("the last page says more entries match: %s", raw)
		}
		if lastPage.Cursor != "" {
			return fmt.Errorf("the last page gives cursor %q: %s", lastPage.Cursor, raw)
		}
		if err := requireWholeAuditWalk(append(firstPage.Entries, lastPage.Entries...), oldest); err != nil {
			return err
		}
		if err := s.requireAuditCount(ctx, fleetAuditActorFilter, fleetAuditPagesFirst+fleetAuditPagesLater); err != nil {
			return err
		}
		if err := s.requireAuditPageRefusals(ctx); err != nil {
			return err
		}
		return storageLiveOK("fleet audit answered 1000 entries a page, its cursor walked the rest across arrivals and a hub restart, and count covered every match")
	})
}

// readFirstAuditPage records the first receipts, reads the first page of them,
// then records the later receipts and disconnects the device.
func (s *fleetHoldScenario) readFirstAuditPage(ctx context.Context, oldest time.Time) (page fleetAuditFixturePage, retErr error) {
	client, err := dialFleetAlarmClient(ctx, s.hubAddress)
	if err != nil {
		return page, fmt.Errorf("connect managed client %s: %w", caTrustClientName, err)
	}
	defer func() { retErr = errors.Join(retErr, client.close()) }()

	if err := sendAuditReceiptRange(ctx, client, oldest, 1, fleetAuditPagesFirst); err != nil {
		return page, err
	}

	// The hub acknowledges a batch once it is committed, so the entries are
	// readable now and nothing has to be waited for.
	page, raw, err := s.queryAuditPage(ctx, fleetAuditActorFilter)
	if err != nil {
		return page, err
	}
	if len(page.Entries) != fleetAuditPageLimit {
		return page, fmt.Errorf("the first page holds %d entries, want %d", len(page.Entries), fleetAuditPageLimit)
	}
	if !*page.HasMore {
		return page, errors.New("the first page leaves entries out and has-more is false")
	}
	if page.Cursor == "" {
		return page, fmt.Errorf("the first page has more and gives no cursor: %s", raw)
	}
	if err := s.requireAuditCount(ctx, fleetAuditActorFilter, fleetAuditPagesFirst); err != nil {
		return page, err
	}
	return page, sendAuditReceiptRange(ctx, client, oldest, fleetAuditPagesFirst+1, fleetAuditPagesFirst+fleetAuditPagesLater)
}

// queryAuditPage reads one page and requires the has-more key every answer owes.
func (s *fleetHoldScenario) queryAuditPage(ctx context.Context, pipes string) (fleetAuditFixturePage, string, error) {
	var page fleetAuditFixturePage
	cmd := fleetAuditShowCmd + pipes + fleetJSONCompactSuffix
	raw, err := s.queryAuditObject(ctx, cmd, &page)
	if err != nil {
		return page, raw, err
	}
	if page.HasMore == nil {
		return page, raw, fmt.Errorf("%s: the answer carries no has-more: %s", cmd, raw)
	}
	return page, raw, nil
}

func (s *fleetHoldScenario) requireAuditCount(ctx context.Context, pipes string, want int) error {
	var answer struct {
		Count *int `json:"count"`
	}
	cmd := fleetAuditShowCmd + pipes + " | count" + fleetJSONCompactSuffix
	raw, err := s.queryAuditObject(ctx, cmd, &answer)
	if err != nil {
		return err
	}
	if answer.Count == nil {
		return fmt.Errorf("%s: the answer carries no count: %s", cmd, raw)
	}
	if *answer.Count != want {
		return fmt.Errorf("%s: count is %d, want %d", cmd, *answer.Count, want)
	}
	return nil
}

// queryAuditObject runs cmd on the hub and reads the JSON object it answers
// into dst. It returns the text of the answer for a later message.
func (s *fleetHoldScenario) queryAuditObject(ctx context.Context, cmd string, dst any) (string, error) {
	raw, err := storageLiveRequest(ctx, s.hubOperator, cmd)
	if err != nil {
		return raw, fmt.Errorf("%s: %w: %s", cmd, err, raw)
	}
	start := strings.IndexByte(raw, '{')
	if start < 0 {
		return raw, fmt.Errorf("%s: the answer carries no JSON object: %s", cmd, raw)
	}
	if err := json.NewDecoder(strings.NewReader(raw[start:])).Decode(dst); err != nil {
		return raw, fmt.Errorf("%s: %w: %s", cmd, err, raw)
	}
	return raw, nil
}

func (s *fleetHoldScenario) requireAuditPageRefusals(ctx context.Context) error {
	for _, refused := range []struct{ pipes, want string }{
		{" | limit outcome bogus", "unknown fleet audit outcome bogus"},
		{" | limit cursor not-a-cursor", "invalid fleet audit cursor"},
		{" | limit cursor 999999999", "invalid fleet audit cursor"},
		{" | first 1001", "invalid fleet audit page size"},
	} {
		if err := storageLiveRefused(ctx, s.hubOperator, fleetAuditShowCmd+refused.pipes, refused.want); err != nil {
			return err
		}
	}
	return nil
}

// auditReceiptTime is the event time of receipt seq: one second after the one
// before it, so each receipt is recognized by its time.
func auditReceiptTime(oldest time.Time, seq int) time.Time {
	return oldest.Add(time.Duration(seq) * time.Second)
}

// sendAuditReceiptRange delivers the receipts first to last, both included, in
// batches of the size the verb takes, and requires the hub to commit each.
func sendAuditReceiptRange(ctx context.Context, client *fleetAlarmClient, oldest time.Time, first, last int) error {
	for start := first; start <= last; start += fleet.FleetAuditReceiptsBatchMax {
		end := min(start+fleet.FleetAuditReceiptsBatchMax-1, last)
		batch := fleet.AuditReceiptBatch{Epoch: fleetAuditReceiptEpoch}
		for seq := start; seq <= end; seq++ {
			action := fleet.FleetAuditReceiptActionEnable
			if seq%2 == 1 {
				action = fleet.FleetAuditReceiptActionDisable
			}
			batch.Entries = append(batch.Entries, fleet.AuditReceiptEntry{
				Seq:     uint64(seq),
				Action:  action,
				Actor:   fleetAuditReceiptActor,
				Surface: fleetAuditReceiptSurf,
				EventAt: auditReceiptTime(oldest, seq),
				Outcome: outcomeSuccess,
			})
		}
		callCtx, cancel := context.WithTimeout(ctx, fleetAlarmRPCTimeout)
		raw, err := client.mc.CallRPC(callCtx, fleet.VerbFleetAuditReceipts, batch)
		cancel()
		if err != nil {
			return fmt.Errorf("send %s batch %d to %d: %w", fleet.VerbFleetAuditReceipts, start, end, err)
		}
		var ack fleet.AuditReceiptAck
		if err := json.Unmarshal(raw, &ack); err != nil {
			return fmt.Errorf("decode %s ack of batch %d to %d: %w", fleet.VerbFleetAuditReceipts, start, end, err)
		}
		if ack.Committed != uint64(end) {
			return fmt.Errorf("%s batch %d to %d: committed=%d, want %d", fleet.VerbFleetAuditReceipts, start, end, ack.Committed, end)
		}
	}
	return nil
}

// requireWholeAuditWalk requires rows to be the first fleetAuditPagesFirst
// receipts, newest first, each once, and none that arrived after the first page.
func requireWholeAuditWalk(rows []fleetAuditFixtureRow, oldest time.Time) error {
	if len(rows) != fleetAuditPagesFirst {
		return fmt.Errorf("the two pages hold %d entries, want %d", len(rows), fleetAuditPagesFirst)
	}
	if err := requireDescendingSeq(rows, "the walk of two audit pages", "rows left out for length"); err != nil {
		return err
	}
	for i := range rows {
		if rows[i].Actor != fleetAuditExpectedActor {
			return fmt.Errorf("entry %d of the walk has actor %q, want %q", i, rows[i].Actor, fleetAuditExpectedActor)
		}
		got, err := time.Parse(time.RFC3339Nano, rows[i].EventTime)
		if err != nil {
			return fmt.Errorf("entry %d of the walk: event-time %q: %w", i, rows[i].EventTime, err)
		}
		want := auditReceiptTime(oldest, fleetAuditPagesFirst-i)
		if !got.Equal(want) {
			return fmt.Errorf("entry %d of the walk is the receipt of %s, want the one of %s: a page skipped or repeated an entry", i, got, want)
		}
	}
	return nil
}
