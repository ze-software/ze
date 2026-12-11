// VALIDATES: AC-6, AC-7, AC-8 (wiring: handlers call show.Enrich/EnrichBrief)
// PREVENTS: enrichment regression if handler is refactored

package cmd

import (
	"net/netip"
	"strings"
	"testing"

	_ "github.com/ze-software/ze/internal/component/cmd/show/yang"
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/commandtest"
	configyang "github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/l2tp/subscriber"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/show"
)

func subscriberPipeArgs(ops ...command.PipeOperation) command.ValidatedArgs {
	return commandtest.Args().WithPipeOperations(ops)
}

func TestSubscriberDetailCallsEnrich(t *testing.T) {
	t.Cleanup(show.ResetForTest)

	subscriber.DefaultRegistry.Add(&subscriber.Session{
		ID:         "test-1",
		AccessType: subscriber.AccessPPPoE,
		State:      subscriber.StateActive,
	})
	t.Cleanup(func() { subscriber.DefaultRegistry.Remove("test-1") })

	enriched := false
	show.MustRegister(enrichSubscriberDetail, "test", show.Enricher{
		Detail: func(base map[string]any) {
			enriched = true
			base["test-enriched"] = true
		},
	})

	validated := subscriberPipeArgs(
		command.PipeOperation{Name: pipeOpLimit, Args: []string{limitKeyID, "test-1"}},
		command.PipeOperation{Name: pipeOpExtensive},
	)
	resp, err := handleSummary(nil, validated)
	if err != nil {
		t.Fatalf("handleSummary error: %v", err)
	}
	if resp == nil {
		t.Fatal("handleSummary returned nil response")
	}
	if resp.Status != plugin.StatusDone {
		t.Fatalf("handleSummary status %q: %s", resp.Status, resp.Error)
	}
	if !enriched {
		t.Fatal("show.Enrich was not called by handleSummary | extensive")
	}
}

func TestSubscriberSummaryCallsEnrichBrief(t *testing.T) {
	t.Cleanup(show.ResetForTest)

	subscriber.DefaultRegistry.Add(&subscriber.Session{
		ID:         "test-2",
		AccessType: subscriber.AccessL2TP,
		State:      subscriber.StateActive,
	})
	t.Cleanup(func() { subscriber.DefaultRegistry.Remove("test-2") })

	briefCalled := 0
	show.MustRegister("show subscriber", "test", show.Enricher{
		Brief: func(base map[string]any) {
			briefCalled++
			base["test-brief"] = true
		},
	})

	resp, err := handleSummary(nil, commandtest.Args())
	if err != nil {
		t.Fatalf("handleSummary error: %v", err)
	}
	if resp == nil {
		t.Fatal("handleSummary returned nil response")
	}
	if briefCalled != 1 {
		t.Fatalf("expected EnrichBrief called 1 time, got %d", briefCalled)
	}
}

// TestSubscriberDetailShowsIssuedAcctSessionID reads `show subscriber | limit
// id <id> | extensive` through its handler while the RADIUS accountant records,
// then clears, the Acct-Session-Id it issued on the session's registry entry.
//
// VALIDATES: AC-3, AC-29: the answer carries `acct-session-id` equal to the
// issued id the entry holds (subscriber.Registry.SetAcctSessionID, the field's
// only writer), and carries none before accounting records one or after its
// retirement clears it, even though the transport's copy named an id.
// PREVENTS: the CLI showing an id no RADIUS server holds (the canonical
// subscriber ID the transports once wrote), or a retired one.
// Red when sessionFull stops reading Session.AcctSessionID (the issued id is
// missing), and when Registry.Add takes the field from its copy (the canonical
// ID shows before accounting started).
func TestSubscriberDetailShowsIssuedAcctSessionID(t *testing.T) {
	const id = "test-acct-session-id"
	subscriber.DefaultRegistry.Add(&subscriber.Session{
		ID:            id,
		AccessType:    subscriber.AccessL2TP,
		State:         subscriber.StateActive,
		AcctSessionID: id,
	})
	t.Cleanup(func() { subscriber.DefaultRegistry.Remove(id) })
	detail := func() plugin.Map {
		t.Helper()
		validated := subscriberPipeArgs(
			command.PipeOperation{Name: pipeOpLimit, Args: []string{limitKeyID, id}},
			command.PipeOperation{Name: pipeOpExtensive},
		)
		resp, err := handleSummary(nil, validated)
		if err != nil {
			t.Fatalf("handleSummary error: %v", err)
		}
		if resp.Status != plugin.StatusDone {
			t.Fatalf("handleSummary status %q: %s", resp.Status, resp.Error)
		}
		data, ok := resp.Data.(plugin.Map)
		if !ok {
			t.Fatalf("handleSummary data is %T, want plugin.Map", resp.Data)
		}
		return data
	}

	if got, present := detail()["acct-session-id"]; present {
		t.Fatalf("acct-session-id before accounting recorded one: %v", got)
	}
	const issued = "10-20-0123456789abcdef01234567-1"
	if !subscriber.DefaultRegistry.SetAcctSessionID(id, issued) {
		t.Fatal("the registry lost the entry before its issued id was recorded")
	}
	if got := detail()["acct-session-id"]; got != issued {
		t.Fatalf("acct-session-id = %v, want the issued %s", got, issued)
	}
	if !subscriber.DefaultRegistry.SetAcctSessionID(id, "") {
		t.Fatal("the registry lost the entry before its issued id was cleared")
	}
	if got, present := detail()["acct-session-id"]; present {
		t.Fatalf("acct-session-id after accounting retired: %v", got)
	}
}

// TestSessionFullPrintsIPv6InterfaceID proves `show subscriber | limit id <id>
// | extensive` reports the registry's IPv6CP interface identifier. Method:
// sessionFull, the producer of the detail answer, is given a set identifier
// and then a zero one. A set identifier is 16 uppercase hex digits with no 0x
// (the CLI raw-hex rule); a zero identifier omits the key, as an unset IPv4
// address omits ipv4, so an IPv6 family release shows as the key leaving while
// ipv4 stays.
func TestSessionFullPrintsIPv6InterfaceID(t *testing.T) {
	sess := &subscriber.Session{
		ID:              "test-ipv6-id",
		AccessType:      subscriber.AccessL2TP,
		State:           subscriber.StateActive,
		IPv4Addr:        netip.MustParseAddr("192.0.2.9"),
		IPv6InterfaceID: [8]byte{0x02, 0x1a, 0x2b, 0xff, 0xfe, 0x3c, 0x4d, 0x5e},
	}
	full := sessionFull(sess)
	if got := full["ipv6-interface-id"]; got != "021A2BFFFE3C4D5E" {
		t.Fatalf("ipv6-interface-id = %v, want 021A2BFFFE3C4D5E", got)
	}
	if got := full["ipv4"]; got != "192.0.2.9" {
		t.Fatalf("ipv4 = %v, want 192.0.2.9 beside the interface identifier", got)
	}

	sess.IPv6InterfaceID = [8]byte{}
	full = sessionFull(sess)
	if got, present := full["ipv6-interface-id"]; present {
		t.Fatalf("ipv6-interface-id present for a zero identifier: %v", got)
	}
	if got := full["ipv4"]; got != "192.0.2.9" {
		t.Fatalf("ipv4 = %v after the identifier cleared, want 192.0.2.9", got)
	}
}

// TestClassKDisplayCommandsLimitByKey proves `show subscriber` registers
// `| limit id <id>` and `| extensive`, keeps bare output lightweight, returns
// full detail under `| extensive` (all or narrowed), and refuses an unknown ID
// naming the held ones (the retired `show subscriber id <id> detail` is
// refused by the dispatcher: subscriber_dispatch_test.go).
//
// VALIDATES: Class K node #24 (`show subscriber | limit id <id> | extensive`).
// PREVENTS: bare `show subscriber` over-fetching detail fields, `| extensive`
// dropping detail fields or enrichment, or retired path selectors succeeding.
func TestClassKDisplayCommandsLimitByKey(t *testing.T) {
	filters := command.PipeFiltersForCommand(cmdShowSubscriber)
	if len(filters) != 2 {
		t.Fatalf("pipe filters = %+v, want extensive and limit", filters)
	}
	if filters[0].Name != pipeOpExtensive || filters[0].Argument != command.ArgNone {
		t.Fatalf("filters[0] = %+v, want extensive (ArgNone)", filters[0])
	}
	if filters[1].Name != pipeOpLimit || filters[1].Argument != command.ArgText || len(filters[1].Keys) != 1 || filters[1].Keys[0] != limitKeyID {
		t.Fatalf("filters[1] = %+v, want limit (ArgText, Keys=[id])", filters[1])
	}

	t.Run("YANG command tree removes retired id detail path", func(t *testing.T) {
		schema, err := configyang.DefaultLoader()
		if err != nil {
			t.Fatalf("DefaultLoader: %v", err)
		}
		tree := configyang.BuildCommandTree(schema)
		node := command.FindNode(tree, []string{"show", "subscriber"})
		if node == nil || node.WireMethod != "ze-l2tp:subscriber-summary" || len(node.ArgDefs) != 0 {
			t.Fatalf("show subscriber node = %+v, want ze-l2tp:subscriber-summary with 0 ArgDefs", node)
		}
		if retired := command.FindNode(tree, []string{"show", "subscriber", "id"}); retired != nil {
			t.Fatalf("retired show subscriber id container still present: %+v", retired)
		}
	})

	subscriber.DefaultRegistry.Add(&subscriber.Session{
		ID:           "sub-a",
		AccessType:   subscriber.AccessL2TP,
		State:        subscriber.StateActive,
		Username:     "alice",
		PppInterface: "ppp0",
		PoolName:     "pool-1",
		DNSPrimary:   netip.MustParseAddr("198.51.100.1"),
	})
	subscriber.DefaultRegistry.Add(&subscriber.Session{
		ID:           "sub-b",
		AccessType:   subscriber.AccessPPPoE,
		State:        subscriber.StateActive,
		Username:     "bob",
		PppInterface: "ppp1",
		PoolName:     "pool-2",
	})
	t.Cleanup(func() {
		subscriber.DefaultRegistry.Remove("sub-a")
		subscriber.DefaultRegistry.Remove("sub-b")
	})

	t.Run("bare show subscriber stays lightweight", func(t *testing.T) {
		resp, err := handleSummary(nil, commandtest.Args())
		if err != nil || resp.Status != plugin.StatusDone {
			t.Fatalf("bare show subscriber: resp=%+v err=%v", resp, err)
		}
		data, ok := resp.Data.(plugin.Map)
		if !ok {
			t.Fatalf("payload type = %T, want plugin.Map", resp.Data)
		}
		rows, ok := data["sessions"].([]map[string]any)
		if !ok || len(rows) < 2 {
			t.Fatalf("sessions = %#v, want at least 2 brief rows", data["sessions"])
		}
		for _, row := range rows {
			if _, hasDetail := row["dns-primary"]; hasDetail {
				t.Fatalf("bare show subscriber leaked detail-only field dns-primary: %v", row)
			}
		}
	})

	t.Run("extensive returns full detail for all subscribers", func(t *testing.T) {
		resp, err := handleSummary(nil, subscriberPipeArgs(command.PipeOperation{Name: pipeOpExtensive}))
		if err != nil || resp.Status != plugin.StatusDone {
			t.Fatalf("show subscriber | extensive: resp=%+v err=%v", resp, err)
		}
		data, ok := resp.Data.(plugin.Map)
		if !ok {
			t.Fatalf("payload type = %T, want plugin.Map", resp.Data)
		}
		rows, ok := data["sessions"].([]map[string]any)
		if !ok {
			t.Fatalf("sessions type = %T, want []map[string]any", data["sessions"])
		}
		foundDNS := false
		for _, row := range rows {
			if row["id"] == "sub-a" && row["dns-primary"] == "198.51.100.1" && row["pool"] == "pool-1" {
				foundDNS = true
			}
		}
		if !foundDNS {
			t.Fatalf("extensive rows did not include full detail fields for sub-a: %v", rows)
		}
	})

	t.Run("limit id narrows lightweight and chains with extensive", func(t *testing.T) {
		briefResp, err := handleSummary(nil, subscriberPipeArgs(
			command.PipeOperation{Name: pipeOpLimit, Args: []string{limitKeyID, "sub-a"}},
		))
		if err != nil || briefResp.Status != plugin.StatusDone {
			t.Fatalf("show subscriber | limit id sub-a: resp=%+v err=%v", briefResp, err)
		}
		brief, ok := briefResp.Data.(plugin.Map)
		if !ok || brief["id"] != "sub-a" {
			t.Fatalf("narrowed brief = %#v, want sub-a", briefResp.Data)
		}
		if _, hasPool := brief["pool"]; hasPool {
			t.Fatalf("narrowed brief leaked detail-only field pool: %v", brief)
		}

		extResp, err := handleSummary(nil, subscriberPipeArgs(
			command.PipeOperation{Name: pipeOpLimit, Args: []string{limitKeyID, "sub-a"}},
			command.PipeOperation{Name: pipeOpExtensive},
		))
		if err != nil || extResp.Status != plugin.StatusDone {
			t.Fatalf("show subscriber | limit id sub-a | extensive: resp=%+v err=%v", extResp, err)
		}
		ext, ok := extResp.Data.(plugin.Map)
		if !ok || ext["id"] != "sub-a" || ext["pool"] != "pool-1" || ext["dns-primary"] != "198.51.100.1" {
			t.Fatalf("narrowed extensive = %#v, want sub-a full detail", extResp.Data)
		}
	})

	// The retired `show subscriber id <id> detail` is judged by the dispatcher
	// before the handler runs: TestSubscriberDispatcherRefusesRetiredDetailPath.
	t.Run("unknown id and two ids are refused with operator errors", func(t *testing.T) {
		missing, err := handleSummary(nil, subscriberPipeArgs(
			command.PipeOperation{Name: pipeOpLimit, Args: []string{limitKeyID, "nonexistent"}},
		))
		if err != nil || missing.Status != plugin.StatusError || !strings.Contains(missing.Error, "not found") {
			t.Fatalf("unknown id response = %+v, err=%v", missing, err)
		}
		// The name-kind owner rule: the refusal names the IDs the registry holds.
		if !strings.Contains(missing.Error, "sub-a") || !strings.Contains(missing.Error, "sub-b") {
			t.Fatalf("unknown id refusal names no held ID: %s", missing.Error)
		}

		multi, err := handleSummary(nil, subscriberPipeArgs(
			command.PipeOperation{Name: pipeOpLimit, Args: []string{limitKeyID, "sub-a"}},
			command.PipeOperation{Name: pipeOpLimit, Args: []string{limitKeyID, "sub-b"}},
		))
		if err != nil || multi.Status != plugin.StatusError || !strings.Contains(multi.Error, "multiple session IDs") {
			t.Fatalf("multi limit response = %+v, err=%v", multi, err)
		}
	})
}
