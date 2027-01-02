// Design: docs/architecture/fleet-config.md -- what the hub holds, audits and prints of a relayed answer
// Related: managed_relay.go -- drainRelayRecords and the audit of an answer
// Related: managed_relay_monitor.go -- RelayMonitor and the writes to its consumer

package hub

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	plugin "github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/pkg/fleet"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

func relayBoundsRequest(line string) *RelayExecuteRequest {
	return &RelayExecuteRequest{
		Scope:       allowAllFleetScope(),
		Actor:       "alice",
		Surface:     "cli",
		CommandPath: "request fleet command device run",
		Device:      testClientName,
		Class:       FleetRelayClassRead,
		Command:     line,
	}
}

// heldWriter is a consumer that holds its one write until release closes, as a
// stream does whose client stopped reading.
type heldWriter struct {
	entered chan struct{}
	release chan struct{}
}

func (w heldWriter) Write(p []byte) (int, error) {
	close(w.entered)
	<-w.release
	return len(p), nil
}

// monitorDevice connects the first test device with a relay that opens each
// monitor, and answers its connection and the numbers of the opened monitors.
func monitorDevice(t *testing.T, addr string) (mc *rpc.MuxConn, opened <-chan uint64) {
	t.Helper()
	mc = dialTestClient(t, addr, testClientName, testClientSecret)
	require.NoError(t, callRelayTestRPC(t, mc, fleet.VerbPing, fleet.PingRequest{Relay: relayGranted()}))
	ready := make(chan uint64, 1)
	startHubRelayFakeDevice(t, mc, func(ctx context.Context, req *rpc.Request) error {
		if req.Method != fleet.VerbRelayCommand {
			return mc.SendOK(ctx, req.ID)
		}
		var cmd fleet.RelayCommandRequest
		if err := json.Unmarshal(req.Params, &cmd); err != nil {
			return err
		}
		if err := plugin.WriteAnswer(mc.AnswerWriter(ctx), req.ID, &plugin.Response{Status: plugin.StatusOK}); err != nil {
			return err
		}
		ready <- cmd.ID
		return nil
	})
	return mc, ready
}

// awaitRelay waits for what, and fails the test when it does not come. A closed
// channel answers its zero value.
func awaitRelay[T any](t *testing.T, from <-chan T, what string) (got T) {
	t.Helper()
	select {
	case got = <-from:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for " + what)
	}
	return got
}

// TestRelayMonitorJoinsItsWrite covers a monitor that ends while a write to its
// consumer still runs.
//
// VALIDATES: RelayMonitor returns only after that write, and frees its relay slot
// before it, so a consumer that takes nothing costs the hub no slot.
// PREVENTS: a write to a stream its surface already closed: the API and the
// interactive session close their channel when the monitor returns, and the send
// that still waited then ended the whole hub process.
func TestRelayMonitorJoinsItsWrite(t *testing.T) {
	// MUTATION: drop the wait for done in monitorWriter.stop, or defer stop after
	// the release of the slot.
	ends := map[string]func(mc *rpc.MuxConn, cancel context.CancelFunc){
		"the device disconnects": func(mc *rpc.MuxConn, _ context.CancelFunc) { _ = mc.Close() },
		"the caller cancels":     func(_ *rpc.MuxConn, cancel context.CancelFunc) { cancel() },
	}
	for name, end := range ends {
		t.Run(name, func(t *testing.T) {
			srv, addr := startTestManagedServer(t)
			mc, opened := monitorDevice(t, addr)
			consumer := heldWriter{entered: make(chan struct{}), release: make(chan struct{})}
			released := false
			t.Cleanup(func() {
				if !released {
					close(consumer.release)
				}
			})

			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			returned := make(chan error, 1)
			go func() { returned <- srv.RelayMonitor(ctx, relayBoundsRequest("monitor event"), consumer) }()
			id := awaitRelay(t, opened, "the monitor to open")

			sent := make(chan error, 1)
			go func() {
				_, err := mc.CallRPC(t.Context(), fleet.VerbRelayEvent, fleet.RelayEvent{ID: id, Ordinal: 1, Text: "a\nb\n"})
				sent <- err
			}()
			awaitRelay(t, consumer.entered, "the write to the consumer")
			end(mc, cancel)

			require.Eventually(t, func() bool {
				srv.relay.mu.Lock()
				defer srv.relay.mu.Unlock()
				return srv.relay.total == 0
			}, 5*time.Second, 5*time.Millisecond, "the monitor keeps its slot while its consumer takes nothing")
			select {
			case err := <-returned:
				t.Fatalf("RelayMonitor returned while a write to its consumer still ran: %v", err)
			case <-time.After(200 * time.Millisecond):
				// The write cannot end before release closes, so neither may the monitor.
			}

			released = true
			close(consumer.release)
			t.Logf("RelayMonitor answered %v", awaitRelay(t, returned, "RelayMonitor to return after its write"))
			require.Error(t, awaitRelay(t, sent, "the event of the device to end"))

			require.NoError(t, srv.Audit().Flush(t.Context()))
			entries := srv.Audit().Query(allowAllFleetScope(), FleetAuditQuery{Type: FleetAuditCommandRelay})
			require.Len(t, entries, 1, "one attempt writes one audit entry")
		})
	}
}

type panicWriter struct{}

func (panicWriter) Write([]byte) (int, error) { panic("boom: presentation defect") }

// TestRelayMonitorWritePanicReachesCaller covers a consumer that panics on what a
// device sent.
//
// VALIDATES: the panic continues in the caller of RelayMonitor, where the stream
// boundary of each surface contains it.
// PREVENTS: a panic on the writer goroutine, which no boundary covers and which
// ends the hub process.
func TestRelayMonitorWritePanicReachesCaller(t *testing.T) {
	// MUTATION: drop the recover of monitorWriter.write: the test binary ends. Drop
	// the panic of stop: the caller sees none.
	srv, addr := startTestManagedServer(t)
	mc, opened := monitorDevice(t, addr)
	recovered := make(chan any, 1)
	go func() {
		defer func() { recovered <- recover() }() // nil when RelayMonitor returns
		_ = srv.RelayMonitor(t.Context(), relayBoundsRequest("monitor event"), panicWriter{})
	}()
	id := awaitRelay(t, opened, "the monitor to open")
	require.Error(t, callRelayTestRPC(t, mc, fleet.VerbRelayEvent, fleet.RelayEvent{ID: id, Ordinal: 1, Text: "x\n"}))
	value, isText := awaitRelay(t, recovered, "the panic in the caller").(string)
	require.True(t, isText, "the panic did not reach the caller")
	assert.Contains(t, value, "boom: presentation defect")
}

// TestRelayMonitorTextIsSafeForATerminal covers control characters in what a
// device streams.
//
// VALIDATES: the consumer gets the text and its lines with no other control
// character, in an event and in the reason of the end.
// PREVENTS: a compromised device that drives the terminal of a hub operator.
func TestRelayMonitorTextIsSafeForATerminal(t *testing.T) {
	// MUTATION: write pending.text, or answer terminal.Detail, as the device sent it.
	srv, addr := startTestManagedServer(t)
	mc, opened := monitorDevice(t, addr)
	var out strings.Builder
	returned := make(chan error, 1)
	go func() { returned <- srv.RelayMonitor(t.Context(), relayBoundsRequest("monitor event"), &out) }()
	id := awaitRelay(t, opened, "the monitor to open")
	require.NoError(t, callRelayTestRPC(t, mc, fleet.VerbRelayEvent,
		fleet.RelayEvent{ID: id, Ordinal: 1, Text: "up\x1b[2J\tcaf\u00e9\u009b1m\r\n"}))
	require.NoError(t, callRelayTestRPC(t, mc, fleet.VerbRelayEvent,
		fleet.RelayEvent{ID: id, Ordinal: 2, End: fleet.RelayEndFailed, Detail: "broken\x1b]0;x\x07"}))
	require.EqualError(t, awaitRelay(t, returned, "the monitor to end"), "broken]0;x")
	assert.Equal(t, "up[2J\tcaf\u00e91m\n", out.String())
}

// relayRows is an answer of count rows that are all row.
func relayRows(count int, row string) *rpc.Answer {
	record := rpc.Record{Item: json.RawMessage(row)}
	return rpc.NewAnswer(rpc.AnswerTail{Type: rpc.AnswerTypeMap, Key: "rows"}, rpc.AnswerTail{Count: uint64(count)},
		func(yield func(rpc.Record) bool) {
			for range count {
				if !yield(record) {
					return
				}
			}
		})
}

// TestRelayRecordsAreBoundedInMemory covers what the hub keeps of one answer.
//
// VALIDATES: each record counts what it costs the hub beside its bytes, so tiny
// rows are cut, and a device inside its own 4 MiB of encoded output is not cut for
// rows of an ordinary size.
// PREVENTS: a device that fills the memory of the hub with rows of a few bytes,
// which the 4 MiB limit alone does not see.
func TestRelayRecordsAreBoundedInMemory(t *testing.T) {
	// MUTATION: count only the bytes of each record in drainRelayRecords.
	t.Run("tiny rows are cut", func(t *testing.T) {
		const sent = 1_000_000 // 2 MB of rows, below the output limit
		kept, cut := drainRelayRecords(relayRows(sent, `{}`), fleet.RelayOutputBytesMax)
		assert.True(t, cut, "the hub kept every row")
		assert.Less(t, len(kept), 200_000)
		assert.NotEmpty(t, kept)
	})

	// MUTATION: charge the overhead of a record against the 4 MiB output limit.
	t.Run("ordinary rows up to the limit of the device are kept", func(t *testing.T) {
		row := `{"prefix":"192.0.2.0/24"}`
		line := len("#1 row 25 ") + len(row) + len("\n") // what the device counts for it
		sent := fleet.RelayOutputBytesMax / line
		kept, cut := drainRelayRecords(relayRows(sent, row), fleet.RelayOutputBytesMax)
		assert.False(t, cut)
		assert.Len(t, kept, sent)
	})
}

// TestRelayIncompleteAnswerIsAudited covers the audit of an answer that arrived
// and is not complete.
//
// VALIDATES: only a complete answer is audited as a success. Every other one is an
// error with its reason, for rows and for a document.
// PREVENTS: an answer the device broke off that the audit shows as a success.
func TestRelayIncompleteAnswerIsAudited(t *testing.T) {
	// MUTATION: answer "" for VerdictAborted or VerdictTruncated in relayVerdictFault.
	const brokenOff = "before its end"
	row := rpc.Record{Item: json.RawMessage(`{"n":1}`)}
	stopped := rpc.AnswerTail{Count: 2, Message: "the walk stopped"}
	cases := map[string]struct {
		answerType string
		terminator rpc.AnswerTail
		records    []rpc.Record // an empty record ends the answer with no terminator
		outcome    string
		reason     string
	}{
		"rows, complete":         {rpc.AnswerTypeMap, rpc.AnswerTail{Count: 1}, []rpc.Record{row}, FleetAuditOutcomeSuccess, ""},
		"rows, broken off":       {rpc.AnswerTypeMap, stopped, []rpc.Record{row}, FleetAuditOutcomeError, brokenOff},
		"rows, no end":           {rpc.AnswerTypeMap, rpc.AnswerTail{}, []rpc.Record{row, {}}, FleetAuditOutcomeError, "before it was complete"},
		"document, broken off":   {rpc.AnswerTypeDocument, stopped, []rpc.Record{row}, FleetAuditOutcomeError, brokenOff},
		"document, in parts":     {rpc.AnswerTypeDocument, stopped, []rpc.Record{row, row}, FleetAuditOutcomeError, brokenOff},
		"document, with no data": {rpc.AnswerTypeDocument, stopped, nil, FleetAuditOutcomeError, brokenOff},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			srv, _ := startTestManagedServer(t)
			answer := rpc.NewAnswer(rpc.AnswerTail{Type: tc.answerType}, tc.terminator, func(yield func(rpc.Record) bool) {
				for _, record := range tc.records {
					if !yield(record) {
						return
					}
				}
			})
			records, cut := drainRelayRecords(answer, fleet.RelayOutputBytesMax)
			require.False(t, cut)
			request := relayBoundsRequest("show rows")
			if tc.answerType == rpc.AnswerTypeDocument {
				srv.buildDocumentResponse(request, 7, answer, records)
			} else {
				srv.buildStreamedResponse(request, 7, answer, records)
			}
			require.NoError(t, srv.Audit().Flush(t.Context()))
			entries := srv.Audit().Query(allowAllFleetScope(), FleetAuditQuery{Type: FleetAuditCommandRelay})
			require.Len(t, entries, 1)
			assert.Equal(t, tc.outcome, entries[0].Outcome)
			assert.Contains(t, entries[0].Summary, tc.reason)
		})
	}
}
