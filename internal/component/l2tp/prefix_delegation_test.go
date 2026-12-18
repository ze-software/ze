// Design: docs/architecture/l2tp/subscriber-session-model.md -- prefix allocation and release by subscriber ID
// Related: handler_registry.go -- BindPrefixDelegation
// Related: register_prefix_diagnostic.go -- the refusal's doctor code and its per-window report

package l2tp

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/report"
)

// swapPrefixRegistry installs handler and releaser for one test and restores
// the registered pair afterwards. RegisterPrefixHandler ignores nil, so the
// test writes the slots directly to model an unregistered pool.
func swapPrefixRegistry(t *testing.T, handler PrefixHandler, releaser PrefixReleaser) {
	t.Helper()
	handlerMu.Lock()
	savedHandler, savedReleaser := prefixHandler, prefixReleaser
	prefixHandler, prefixReleaser = handler, releaser
	handlerMu.Unlock()
	t.Cleanup(func() {
		handlerMu.Lock()
		prefixHandler, prefixReleaser = savedHandler, savedReleaser
		handlerMu.Unlock()
	})
}

// VALIDATES: a session bound with no registered prefix handler carries no
// allocator, so its DHCPv6 server answers NoPrefixAvail "no pool configured".
// PREVENTS: an allocator that reads as a configured but exhausted pool.
func TestBindPrefixDelegationWithoutPoolBindsNothing(t *testing.T) {
	swapPrefixRegistry(t, nil, func(string) { t.Error("releaser bound without a prefix handler") })
	binding := BindPrefixDelegation(PrefixRequest{SubscriberID: "l2tp:1:1"}, slog.New(slog.DiscardHandler))
	if binding.Allocate != nil {
		t.Fatal("an allocator was bound with no prefix handler registered")
	}
	if binding.Release != nil {
		t.Fatal("a releaser was bound with no prefix handler registered")
	}
}

// VALIDATES: the bound allocator asks the registered handler for the session's
// own subscriber ID and labels, a refusal answers false, and the bound release
// names the same subscriber ID to the registered releaser.
// PREVENTS: a release keyed by anything but the ID the allocation was recorded
// under, which would leave the prefix held or free another subscriber's.
func TestBindPrefixDelegationKeysBySubscriberID(t *testing.T) {
	const subscriberID = "l2tp:9:4"
	prefix := netip.MustParsePrefix("2001:db8:1::/48")
	refuse := false
	var asked []PrefixRequest
	var released []string
	swapPrefixRegistry(t,
		func(req PrefixRequest) PrefixResult {
			asked = append(asked, req)
			if refuse {
				return PrefixResult{OK: false, Reason: "IPv6 prefix pool exhausted"}
			}
			return PrefixResult{OK: true, Prefix: prefix}
		},
		func(id string) { released = append(released, id) },
	)
	binding := BindPrefixDelegation(PrefixRequest{SubscriberID: subscriberID, TunnelID: 9, SessionID: 4}, slog.New(slog.DiscardHandler))

	got, ok := binding.Allocate()
	if !ok {
		t.Fatal("an accepted allocation answered false")
	}
	if got != prefix {
		t.Fatalf("allocated %s, want %s", got, prefix)
	}
	if len(asked) != 1 || asked[0].SubscriberID != subscriberID || asked[0].TunnelID != 9 || asked[0].SessionID != 4 {
		t.Fatalf("handler asked %+v, want the session's own subscriber ID and labels", asked)
	}

	binding.Release(got)
	if len(released) != 1 || released[0] != subscriberID {
		t.Fatalf("releaser got %v, want [%s]", released, subscriberID)
	}

	refuse = true
	if refused, ok := binding.Allocate(); ok || refused.IsValid() {
		t.Fatalf("a refused allocation answered %s, %v", refused, ok)
	}
}

// prefixRefusalLines decodes the JSON log lines that carry the
// prefix-delegation doctor code.
func prefixRefusalLines(t *testing.T, logs *bytes.Buffer) []map[string]any {
	t.Helper()
	var lines []map[string]any
	for raw := range bytes.SplitSeq(bytes.TrimSpace(logs.Bytes()), []byte("\n")) {
		if len(raw) == 0 {
			continue
		}
		var line map[string]any
		if err := json.Unmarshal(raw, &line); err != nil {
			t.Fatalf("decode the log line: %v\n%s", err, raw)
		}
		if line["code"] == codeL2TPPrefixNotDelegated {
			lines = append(lines, line)
		}
	}
	return lines
}

// prefixRefusalEvents answers the retained error events of the
// prefix-delegation doctor code, newest first.
func prefixRefusalEvents() []report.Issue {
	var events []report.Issue
	retained := report.Errors(0)
	for i := range retained {
		if retained[i].Code == codeL2TPPrefixNotDelegated {
			events = append(events, retained[i])
		}
	}
	return events
}

// VALIDATES: a refused prefix allocation is a problem ze doctor reports: the
// WARN line carries the doctor code, the subscriber and the pool's reason,
// and the error event carries the code, the subscriber as subject and the
// fix. A router that sends its Solicit again within the window adds no line
// and no event; another subscriber reports its own refusal.
// PREVENTS: a refusal the operator never sees in ze show doctor, and a
// retrying router flooding the log and the shared error ring.
func TestBindPrefixDelegationReportsRefusalOncePerWindow(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)
	const reason = "IPv6 prefix pool exhausted"
	swapPrefixRegistry(t,
		func(PrefixRequest) PrefixResult { return PrefixResult{OK: false, Reason: reason} },
		func(string) {},
	)
	var logs bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&logs, &slog.HandlerOptions{Level: slog.LevelWarn}))
	const subscriberID = "l2tp:9:4"
	binding := BindPrefixDelegation(PrefixRequest{SubscriberID: subscriberID, TunnelID: 9, SessionID: 4}, logger)

	for range 3 {
		if refused, ok := binding.Allocate(); ok || refused.IsValid() {
			t.Fatalf("a refused allocation answered %s, %v", refused, ok)
		}
	}

	lines := prefixRefusalLines(t, &logs)
	if len(lines) != 1 {
		t.Fatalf("three refusals within the window wrote %d coded lines, want one:\n%s", len(lines), logs.String())
	}
	line := lines[0]
	if line["level"] != slog.LevelWarn.String() {
		t.Fatalf("the refusal is logged at %v, want WARN", line["level"])
	}
	if line[reportFieldSubscriberID] != subscriberID {
		t.Fatalf("the line names subscriber %v, want %s", line[reportFieldSubscriberID], subscriberID)
	}
	if line["reason"] != reason {
		t.Fatalf("the line carries reason %v, want %q", line["reason"], reason)
	}
	msg, _ := line["msg"].(string)
	if !strings.Contains(msg, subscriberID) {
		t.Fatalf("the line's message does not name the subscriber: %q", msg)
	}
	if line["fix"] != prefixNotDelegatedFix {
		t.Fatalf("the line carries fix %v, want %s", line["fix"], prefixNotDelegatedFix)
	}

	events := prefixRefusalEvents()
	if len(events) != 1 {
		t.Fatalf("three refusals within the window raised %d events, want one: %+v", len(events), events)
	}
	event := events[0]
	if event.Source != SubsystemName || event.Subject != subscriberID || event.Fix != prefixNotDelegatedFix {
		t.Fatalf("the event lost its source, subscriber or fix: %+v", event)
	}
	if !strings.Contains(event.Message, reason) {
		t.Fatalf("the event message does not carry the reason: %q", event.Message)
	}
	if diagnostic.Lookup(event.Code) == nil || !slices.Contains(diagnostic.EventCodes(), event.Code) {
		t.Fatalf("the code is not described and declared to recent-events: %s", event.Code)
	}

	const otherID = "l2tp:9:5"
	other := BindPrefixDelegation(PrefixRequest{SubscriberID: otherID, TunnelID: 9, SessionID: 5}, logger)
	if _, ok := other.Allocate(); ok {
		t.Fatal("a refused allocation answered true")
	}
	events = prefixRefusalEvents()
	if len(events) != 2 || events[0].Subject != otherID {
		t.Fatalf("another subscriber did not raise its own event: %+v", events)
	}
	if got := len(prefixRefusalLines(t, &logs)); got != 2 {
		t.Fatalf("another subscriber did not write its own line: %d coded lines, want 2", got)
	}
}

// VALIDATES: once the window has passed, the next refusal of the same
// subscriber is reported again, and its line and event count the refusals
// held back since the previous report.
// PREVENTS: a limiter that silences a subscriber for good after its first
// refusal, or drops the count of the refusals it held back.
func TestPrefixRefusalReportedAgainAfterWindow(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)
	var logs bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&logs, &slog.HandlerOptions{Level: slog.LevelWarn}))
	req := PrefixRequest{SubscriberID: "l2tp:3:7", TunnelID: 3, SessionID: 7}
	const reason = "no IPv6 prefix pool configured"
	var refusals prefixRefusalLimiter
	start := time.Unix(1_800_000_000, 0)

	refusals.report(logger, req, reason, start)
	refusals.report(logger, req, reason, start.Add(prefixRefusalWindow/2))
	refusals.report(logger, req, reason, start.Add(prefixRefusalWindow-time.Nanosecond))
	if got := len(prefixRefusalEvents()); got != 1 {
		t.Fatalf("refusals within the window raised %d events, want one", got)
	}

	refusals.report(logger, req, reason, start.Add(prefixRefusalWindow))
	lines := prefixRefusalLines(t, &logs)
	if len(lines) != 2 {
		t.Fatalf("the refusal after the window wrote %d coded lines in all, want 2:\n%s", len(lines), logs.String())
	}
	if msg, _ := lines[1]["msg"].(string); !strings.Contains(msg, "2 more refusals") {
		t.Fatalf("the second report does not count the 2 refusals held back: %q", msg)
	}
	events := prefixRefusalEvents()
	if len(events) != 2 || events[0].Subject != req.SubscriberID {
		t.Fatalf("the refusal after the window raised no event of its own: %+v", events)
	}
	if !strings.Contains(events[0].Message, "2 more refusals") {
		t.Fatalf("the second event does not count the refusals held back: %q", events[0].Message)
	}
}
