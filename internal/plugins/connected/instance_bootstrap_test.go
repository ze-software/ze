// Design: docs/architecture/rib/unified-locrib.md -- connected prefixes of the network instances
// Design: docs/architecture/forked-route-install.md -- one route-install sink for each table
// Related: instance.go -- handleInstanceAddr
// Related: bootstrap_test.go -- bootstrapHost, the engine end of the connection

package connected

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/env"
	ifaceevents "github.com/ze-software/ze/internal/core/iface/events"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/rib/locrib"
	connectedevents "github.com/ze-software/ze/internal/plugins/connected/events"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const instanceTable = 1001

func instancePayload(t *testing.T, table uint32) json.RawMessage {
	t.Helper()
	body, err := json.Marshal(ifaceevents.InstanceAddrPayload{
		Name: "eth1", Address: "10.0.0.1", PrefixLength: 24, Family: "ipv4",
		TableID: table,
	})
	if err != nil {
		t.Fatal(err)
	}
	return body
}

// deliverBatch hands the plugin several events of the interface component in one batch,
// as the engine does with events that wait together.
func (h *bootstrapHost) deliverBatch(t *testing.T, envelopes ...rpc.EventEnvelope) {
	t.Helper()
	texts := make([]string, 0, len(envelopes))
	for _, envelope := range envelopes {
		body, err := json.Marshal(envelope)
		if err != nil {
			t.Fatal(err)
		}
		texts = append(texts, string(body))
	}
	var err error
	if h.bridge != nil {
		err = h.bridge.DeliverEvents(texts)
	} else {
		err = h.call("ze-plugin-callback:deliver-batch", map[string]any{"events": texts})
	}
	if err != nil {
		t.Fatalf("deliver a batch: %v", err)
	}
}

// VALIDATES: spec-vrf-3-linux-instances AC-11: a forked connected plugin installs and
// removes the prefix of a member with the route table of its instance on the wire, over
// the bridge and over the socket, and the main table gets nothing. Spec-vrf-4a AC-36: it
// offers the same two changes to redistribution, both with the table of the instance.
// PREVENTS: an instance store that only a unit test sets, while the plugin's own start
// leaves it out, and an offer that loses its table on the way to the engine.
// METHOD: the real runner behind the engine end of an SDK connection, which keeps each
// route-install and route-remove entry and each redistribution batch it is sent.
//
// MUTATION: remove the setInstanceStores call of the forked branch in
// runConnectedPluginWithStores, or build the sink with routeinstall.New. Drop one of the
// two announce calls of applyInstanceAddr.
func TestConnectedBootstrapForkedInstanceAddress(t *testing.T) {
	bootstrapModes(t, func(t *testing.T, mode string) {
		h := startBootstrapConsumer(t, mode, nil)
		h.deliver(t, ifaceevents.Namespace, ifaceevents.EventInstanceAddrAdded, instancePayload(t, instanceTable))
		h.deliver(t, ifaceevents.Namespace, ifaceevents.EventInstanceAddrRemoved, instancePayload(t, instanceTable))
		h.mu.Lock()
		defer h.mu.Unlock()
		if len(h.installs) != 1 {
			t.Fatalf("route-install carried %+v, want one entry", h.installs)
		}
		if got := h.installs[0]; got.TableID != instanceTable || got.Prefix != "10.0.0.0/24" || got.Protocol != connectedevents.Namespace {
			t.Fatalf("installed %+v, want 10.0.0.0/24 of connected in table %d", got, instanceTable)
		}
		if len(h.removes) != 1 {
			t.Fatalf("route-remove carried %+v, want one entry", h.removes)
		}
		if got := h.removes[0]; got.TableID != instanceTable || got.Prefix != "10.0.0.0/24" {
			t.Fatalf("removed %+v, want 10.0.0.0/24 in table %d", got, instanceTable)
		}
		var offers []string
		for i := range h.batches {
			offers = append(offers, batchLines(&h.batches[i])...)
		}
		if want := []string{"add 1001", "remove 1001"}; !slices.Equal(offers, want) {
			t.Fatalf("redistribution was offered %q, want %q", offers, want)
		}
	})
}

// VALIDATES: AC-11: a connected plugin inside the daemon puts the prefix of a member in
// the Loc-RIB of its instance, and not in the main one.
// PREVENTS: an in-process start that opens the main table alone.
//
// MUTATION: remove the setInstanceStores call of the in-process branch in
// runConnectedPluginWithStores.
func TestConnectedBootstrapInternalInstanceAddress(t *testing.T) {
	bootstrapModes(t, func(t *testing.T, mode string) {
		// An empty token selects the Loc-RIBs of the daemon, before their first use.
		t.Setenv("ZE_PLUGIN_HUB_TOKEN", "")
		env.ResetCache()
		h := startBootstrapConsumer(t, mode, nil)
		tables := locrib.DefaultTables()
		if tables == nil {
			t.Fatal("an in-process run has no Loc-RIBs")
		}
		h.deliver(t, ifaceevents.Namespace, ifaceevents.EventInstanceAddrAdded, instancePayload(t, instanceTable))
		if !holds(tables, instanceTable) {
			t.Fatalf("the Loc-RIB of table %d does not hold the prefix of the member", instanceTable)
		}
		if holds(tables, networkinstance.DefaultTableID) {
			t.Fatal("the main Loc-RIB holds the prefix of the member")
		}
		h.deliver(t, ifaceevents.Namespace, ifaceevents.EventInstanceAddrRemoved, instancePayload(t, instanceTable))
		if holds(tables, instanceTable) {
			t.Fatalf("the Loc-RIB of table %d keeps a prefix that is gone", instanceTable)
		}
	})
}

// VALIDATES: a refused event of a network instance does not stop the events behind it in
// the same batch.
// PREVENTS: a prefix of the default instance lost because of the event before it. The SDK
// stops a batch at the first error (pkg/plugin/sdk, OnEvent and activateBridge).
//
// MUTATION: answer the error of applyInstanceAddr from handleEvent.
func TestConnectedRefusedInstanceEventKeepsItsBatch(t *testing.T) {
	bootstrapModes(t, func(t *testing.T, mode string) {
		h := startBootstrapConsumer(t, mode, nil)
		h.deliverBatch(t,
			rpc.EventEnvelope{Namespace: ifaceevents.Namespace, Event: ifaceevents.EventInstanceAddrAdded, Payload: instancePayload(t, 999)},
			rpc.EventEnvelope{Namespace: ifaceevents.Namespace, Event: ifaceevents.EventAddrAdded, Payload: makePayload("192.0.2.1", 24)},
		)
		assertBootstrapPath(t, h, "192.0.2.0/24", true)
	})
}

// VALIDATES: a refused event of a network instance reaches the daemon as one error with the
// cause and a command, and a second one within the window reaches the log alone.
// PREVENTS: a member with no connected route that ze show doctor does not mention, and a report
// for each address of a defect that refuses them all.
//
// MUTATION: remove the reportRefused call from handleInstanceAddr, or the window check from
// followInterfaceAddresses.
func TestConnectedRefusedInstanceEventIsReported(t *testing.T) {
	bootstrapModes(t, func(t *testing.T, mode string) {
		h := startBootstrapConsumer(t, mode, nil)
		var reports []rpc.ReportIssueInput
		h.mu.Lock()
		h.reportIssue = func(in rpc.ReportIssueInput) error {
			reports = append(reports, in)
			return nil
		}
		h.mu.Unlock()
		for range 2 {
			h.deliver(t, ifaceevents.Namespace, ifaceevents.EventInstanceAddrAdded, instancePayload(t, 999))
		}
		h.mu.Lock()
		got := slices.Clone(reports)
		h.mu.Unlock()
		if len(got) != 1 {
			t.Fatalf("two refused events made %d reports, want 1: %+v", len(got), got)
		}
		if got[0].Action != rpc.ReportRaise || got[0].Severity != rpc.ReportError || got[0].Code != diagnostic.CodeDoctorPluginPanic {
			t.Fatalf("report %+v, want an error of %s", got[0], diagnostic.CodeDoctorPluginPanic)
		}
		if got[0].Subject != connectedRefusedSubject || got[0].Fix != connectedReplayFix || !strings.Contains(got[0].Message, "999") {
			t.Fatalf("report %+v does not name the table, the subject or the command", got[0])
		}
	})
}
