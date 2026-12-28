// VALIDATES: spec-fleet-2 AC-27, the running client. A hub that has no
// configuration for a device answers its fetch with no-config: the device
// keeps its session and the configuration it runs, acknowledges nothing, sends
// its reports, its heartbeat and a copy of an edit it holds, says why it waits
// once for each reason, starts no resync, and fetches at the next
// config-changed.
// PREVENTS: a device that drops or overwrites its configuration because its
// hub has none, one that reconnects again and again for it, and one that waits
// with nothing to show its operator.

package managed

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/pkg/fleet"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	// waitPingInterval and waitReportInterval keep the wait tests short: both
	// loops run many times while a test drives its session.
	waitPingInterval   = 25 * time.Millisecond
	waitReportInterval = 20 * time.Millisecond
	// waitNoticeID is the id of a config-changed a test writes itself, far
	// above the ids the hub's own calls take.
	waitNoticeID = 1 << 40
)

// noConfig is the answer of a hub that has no configuration for the device.
func noConfig(t *testing.T, reason, label string) fleet.ConfigFetchResponse {
	t.Helper()
	answer, err := fleet.NoConfigAnswer(reason, label)
	require.NoError(t, err)
	return answer
}

// hubServing is the answer of a hub that offers holdHubConfig.
func hubServing() fleet.ConfigFetchResponse {
	return fleet.ConfigFetchResponse{
		Version: fleet.VersionHash([]byte(holdHubConfig)),
		Config:  base64.StdEncoding.EncodeToString([]byte(holdHubConfig)),
	}
}

// configWaitingWarnings answers the warnings the report bus holds under
// codeDoctorManagedConfigWaiting.
func configWaitingWarnings() []report.Issue {
	var raised []report.Issue
	warnings := report.Warnings()
	for i := range warnings {
		if warnings[i].Code == codeDoctorManagedConfigWaiting {
			raised = append(raised, warnings[i])
		}
	}
	return raised
}

// resetReportBus empties the shared report bus now and when the test ends. A
// test that calls it MUST NOT be parallel.
func resetReportBus(t *testing.T) {
	t.Helper()
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)
}

// waitedRequest answers the next request with method want. It answers the
// heartbeats before it with pingChain and the reports before it with ok, and
// fails on any other request, so a config-ack or a fetch nobody asked for
// fails the test that reads past it.
func waitedRequest(t *testing.T, hub fetchSession, want, pingChain string) *rpc.Request {
	t.Helper()
	deadline := time.NewTimer(holdWait)
	defer deadline.Stop()
	for {
		select {
		case req, open := <-hub.Requests():
			require.True(t, open, "the client closed the connection before its %s", want)
			if req.Method == want {
				return req
			}
			switch req.Method {
			case fleet.VerbPing:
				require.NoError(t, hub.SendResult(t.Context(), req.ID, fleet.ManagedReply{ChainHash: pingChain}))
			case fleet.VerbInventoryReport:
				require.NoError(t, hub.SendOK(t.Context(), req.ID))
			default:
				t.Fatalf("the device sent %s while the hub expected %s", req.Method, want)
			}
		case <-deadline.C:
			t.Fatalf("the device sent no %s", want)
			return nil
		}
	}
}

// answerNextFetch takes the device's next config-fetch and answers it.
func answerNextFetch(t *testing.T, hub fetchSession, answer fleet.ConfigFetchResponse) {
	t.Helper()
	fetch := waitedRequest(t, hub, fleet.VerbConfigFetch, "")
	require.NoError(t, hub.SendResult(t.Context(), fetch.ID, answer))
}

// TestClientWaitsInSession runs one session for each reason a hub gives, one
// this build does not know included. The hub writes a config-changed before it
// answers the first fetch, answers two fetches with no configuration, and then
// offers one.
//
// VALIDATES: AC-27. The early config-changed is not lost, no config-ack is
// sent while the device waits, the inventory report and the heartbeat run, the
// store is untouched, and the configuration is applied in the same session.
// PREVENTS: a wait that ends the session, or one that only a reconnect ends.
//
// MUTATION: drop the answeredNoConfig call in fetchAgainstBaselineWithMode:
// the device raises no warning. Answer an error from it: the session ends.
func TestClientWaitsInSession(t *testing.T) {
	// Not parallel: it reads the shared report bus.
	tests := []struct {
		name   string
		answer fleet.ConfigFetchResponse
	}{
		{name: "template not rendered", answer: noConfig(t, fleet.NoConfigTemplateNotRendered, "site")},
		{name: "nothing assigned", answer: noConfig(t, fleet.NoConfigNothingAssigned, "")},
		{name: "a reason this build does not know", answer: fleet.ConfigFetchResponse{
			Status: fleet.FetchStatusNoConfig, Reason: "reason-of-a-later-hub", Text: "a later hub says why",
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			resetReportBus(t)
			addr, admitted := fetchHub(t)
			cfg, access, applied := fetchClient(t, addr)
			cfg.fetchTimeout = holdWait
			cfg.pingInterval = waitPingInterval
			cfg.reportProducersFn = func() []fleet.ReportProducer {
				return []fleet.ReportProducer{{
					Name: "inventory", Method: fleet.VerbInventoryReport, Interval: waitReportInterval,
					Collect: func(context.Context) ([]byte, error) { return []byte(`{}`), nil },
				}}
			}
			returned := runFetchConnection(t, &cfg)
			hub := nextSession(t, admitted)

			first := hubRequest(t, hub)
			require.Equal(t, fleet.VerbConfigFetch, first.Method)
			// The notice is on the wire before the answer, because this
			// goroutine writes both. Nothing waits for the device's reply.
			notice := rpc.FormatRequest(waitNoticeID, fleet.VerbConfigChanged, json.RawMessage(`{"version":"0123456789abcdef"}`))
			_, err := hub.conn.Write(append(notice, '\n'))
			require.NoError(t, err)
			require.NoError(t, hub.SendResult(t.Context(), first.ID, tt.answer))

			answerNextFetch(t, hub, tt.answer)

			inventory := waitedRequest(t, hub, fleet.VerbInventoryReport, "")
			require.NoError(t, hub.SendOK(t.Context(), inventory.ID))
			ping := waitedRequest(t, hub, fleet.VerbPing, "")
			require.NoError(t, hub.SendResult(t.Context(), ping.ID, fleet.ManagedReply{}))
			require.NoError(t, pushChanged(t, hub))

			raised := configWaitingWarnings()
			require.Len(t, raised, 1, "a device that waits must say so once")
			assert.Contains(t, raised[0].Message, tt.answer.Reason)
			assert.Contains(t, raised[0].Message, tt.answer.Text)
			assert.Empty(t, applied, "the device applied a configuration while its hub had none")
			requireDeviceUnchanged(t, access)

			answerNextFetch(t, hub, hubServing())
			ackRequest := waitedRequest(t, hub, fleet.VerbConfigAck, "")
			var ack fleet.ConfigAck
			require.NoError(t, json.Unmarshal(ackRequest.Params, &ack))
			assert.True(t, ack.OK, "the device refused the configuration its hub had at last: %s", ack.Error)
			require.NoError(t, hub.SendOK(t.Context(), ackRequest.ID))
			require.Len(t, applied, 1)
			assert.Equal(t, holdHubConfig, string(<-applied))
			assert.Empty(t, configWaitingWarnings(), "the warning outlived the wait")
			requireStillConnected(t, returned)
			assert.Empty(t, admitted, "the device opened a second session")
		})
	}
}

// TestClientWaitUploadsHeld runs two fetches of a device that holds a local
// edit against a hub that has no configuration for it. The hub names the copy
// it holds in its second answer.
//
// VALIDATES: AC-27. The hub gets one copy, of exactly the edit, the hold is
// reported at both fetches, no config-ack is sent and the edit stays.
// PREVENTS: an edit the hub's operator cannot adopt because the hub has no
// configuration to compare it with, and one copy for each fetch.
//
// MUTATION: drop the uploadHeld call in answeredNoConfig: no config-held.
// Pass it an answer without HeldVersion: a second config-held.
func TestClientWaitUploadsHeld(t *testing.T) {
	// Not parallel: it raises a warning on the shared report bus.
	resetReportBus(t)
	access := NewBaselineAccess(holdDevice(t, holdDeviceConfig, holdEarlierConfig))
	cfg, _, applied := holdClient("192.0.2.1:1791", access)
	var holding []bool
	cfg.OnHold = func(held bool) { holding = append(holding, held) }
	first := noConfig(t, fleet.NoConfigNothingAssigned, "")
	again := first
	again.HeldVersion = fleet.VersionHash([]byte(holdDeviceConfig))
	fetches := 0 // Written by the hub worker only.
	mc, seen := heldPipe(t, func(req *rpc.Request) any {
		if req.Method != fleet.VerbConfigFetch {
			return fleet.ManagedReply{}
		}
		fetches++
		if fetches == 1 {
			return first
		}
		return again
	})

	holdOnce(t, mc, &cfg)
	holdOnce(t, mc, &cfg)

	require.Equal(t, fleet.VerbConfigFetch, nextRequest(t, seen).Method)
	upload := nextRequest(t, seen)
	require.Equal(t, fleet.VerbConfigHeld, upload.Method, "the device did not send its hub the edit it holds")
	var held fleet.ConfigHeld
	require.NoError(t, json.Unmarshal(upload.Params, &held))
	content, err := base64.StdEncoding.DecodeString(held.Config)
	require.NoError(t, err)
	assert.Equal(t, holdDeviceConfig, string(content))
	require.Equal(t, fleet.VerbConfigFetch, nextRequest(t, seen).Method)
	assert.Empty(t, seen, "the device sent more than two fetches and one copy")

	assert.Equal(t, []bool{true, true}, holding)
	assert.Empty(t, applied)
	active, baseline, err := access.read()
	require.NoError(t, err)
	assert.Equal(t, versionOf([]byte(holdDeviceConfig)), active, "the device lost its edit")
	assert.Equal(t, versionOf([]byte(holdEarlierConfig)), baseline)
}

// TestClientWaitWarningOnce drives one session through answers that repeat a
// reason, change its label, change the reason, and end the wait, and then ends
// a session that waits.
//
// VALIDATES: AC-27. One log line and one warning for each reason and label,
// the warning names the reason, the text, the label and the hub command, text
// from the hub reaches it on one line, `current` clears it, and so does the
// end of the session. The code is a registered event code.
// PREVENTS: a log line for each fetch, and a warning that outlives its cause.
//
// MUTATION: make startWait answer true every time: two lines for the first
// reason. Drop the deferred endConfigWait in runConnection: the last warning
// stays.
func TestClientWaitWarningOnce(t *testing.T) {
	// Not parallel: it replaces the package's logger and reads the shared
	// report bus.
	lines := captureLog(t)
	resetReportBus(t)
	addr, admitted := fetchHub(t)
	cfg, _, _ := fetchClient(t, addr)
	cfg.fetchTimeout = holdWait
	cfg.reportProducersFn = func() []fleet.ReportProducer { return nil }
	returned := runFetchConnection(t, &cfg)
	hub := nextSession(t, admitted)

	// answered answers the device's next fetch and returns once the device
	// has settled it: only the loop that fetches answers a config-changed.
	answered := func(answer fleet.ConfigFetchResponse) {
		t.Helper()
		answerNextFetch(t, hub, answer)
		require.NoError(t, pushChanged(t, hub))
	}
	logged := func() int { return strings.Count(lines.String(), "code="+codeDoctorManagedConfigWaiting) }

	answered(noConfig(t, fleet.NoConfigTemplateNotRendered, "site"))
	answered(noConfig(t, fleet.NoConfigTemplateNotRendered, "site"))
	assert.Equal(t, 1, logged(), "log: %s", lines.String())
	raised := configWaitingWarnings()
	require.Len(t, raised, 1)
	assert.Equal(t, doctorComponent, raised[0].Source)
	assert.Equal(t, configWaitingSubject, raised[0].Subject)
	assert.Equal(t, "ze show fleet assignment on the hub at "+addr, raised[0].Fix)
	assert.Contains(t, raised[0].Message, fleet.NoConfigTemplateNotRendered)
	assert.Contains(t, raised[0].Message, noConfig(t, fleet.NoConfigTemplateNotRendered, "").Text)
	assert.Contains(t, raised[0].Message, "The label that is not set is site")
	assert.Contains(t, diagnostic.EventCodes(), codeDoctorManagedConfigWaiting)

	answered(noConfig(t, fleet.NoConfigTemplateNotRendered, "region"))
	assert.Equal(t, 2, logged(), "another label is another cause")
	raised = configWaitingWarnings()
	require.Len(t, raised, 1)
	assert.Contains(t, raised[0].Message, "The label that is not set is region")

	answered(noConfig(t, fleet.NoConfigNothingAssigned, ""))
	assert.Equal(t, 3, logged())
	raised = configWaitingWarnings()
	require.Len(t, raised, 1)
	assert.NotContains(t, raised[0].Message, "label")

	answered(fleet.ConfigFetchResponse{Status: fetchStatusCurrent})
	assert.Empty(t, configWaitingWarnings(), "a current answer must end the wait")

	answered(fleet.ConfigFetchResponse{Status: fleet.FetchStatusNoConfig, Reason: "later", Text: "line one\nline two"})
	assert.Equal(t, 4, logged())
	raised = configWaitingWarnings()
	require.Len(t, raised, 1)
	assert.Contains(t, raised[0].Message, "line one line two")

	hub.drop()
	select {
	case err := <-returned:
		require.Error(t, err, "a lost session ends with its cause")
	case <-time.After(holdWait):
		t.Fatal("the client did not notice that its hub closed the connection")
	}
	assert.Empty(t, configWaitingWarnings(), "the warning outlived the session that raised it")
}

// TestClientWaitClearsRefused sends a device a configuration it refuses, and
// then the answer that its hub has none for it.
//
// VALIDATES: the hub offers no configuration any more, so the warning about
// the refused one clears and the one about the wait takes its place.
// PREVENTS: a device that tells its operator to correct a configuration its
// hub no longer offers.
//
// MUTATION: drop the clearConfigRefused call in answeredNoConfig.
func TestClientWaitClearsRefused(t *testing.T) {
	// Not parallel: it reads the shared report bus.
	resetReportBus(t)
	cfg, _, _ := holdClient("192.0.2.1:1791", appliedDevice(t))
	cfg.Handler = &Handler{Validate: func([]byte) error { return errors.New("unknown keyword") }}
	waiting := noConfig(t, fleet.NoConfigNothingAssigned, "")
	fetches := 0 // Written by the hub worker only.
	mc, _ := heldPipe(t, func(req *rpc.Request) any {
		if req.Method != fleet.VerbConfigFetch {
			return fleet.ManagedReply{}
		}
		fetches++
		if fetches == 1 {
			return hubServing()
		}
		return waiting
	})

	holdOnce(t, mc, &cfg)
	require.Len(t, configRefusedWarnings(), 1)
	holdOnce(t, mc, &cfg)
	assert.Empty(t, configRefusedWarnings())
	assert.Len(t, configWaitingWarnings(), 1)
}

// TestClientWaitAfterFailedDiff answers a fetch with a diff the device cannot
// verify, and the full replay the device then asks for with no configuration.
//
// VALIDATES: the second fetch path settles the answer as the first does: the
// device waits, sends no config-ack and records no drift.
// PREVENTS: a hub whose template broke between two fetches reported as a
// failed resync.
//
// MUTATION: drop the answeredNoConfig call in fetchFullReplayFallback: the
// device sends a refusal and raises doctor-managed-chain-drift.
func TestClientWaitAfterFailedDiff(t *testing.T) {
	// Not parallel: it reads the shared report bus.
	resetReportBus(t)
	access := appliedDevice(t)
	cfg, _, applied := holdClient("192.0.2.1:1791", access)
	waiting := noConfig(t, fleet.NoConfigTemplateNotRendered, "site")
	fetches := 0 // Written by the hub worker only.
	mc, seen := heldPipe(t, func(req *rpc.Request) any {
		if req.Method != fleet.VerbConfigFetch {
			return fleet.ManagedReply{}
		}
		fetches++
		if fetches == 1 {
			// A diff with no payload never verifies.
			return fleet.ConfigFetchResponse{Mode: fleet.FetchModeDiff, Version: fleet.VersionHash([]byte(holdHubConfig))}
		}
		return waiting
	})

	holdOnce(t, mc, &cfg)

	assert.Equal(t, []string{fleet.VerbConfigFetch, fleet.VerbConfigFetch}, methodsOf(t, seen, 2))
	assert.Empty(t, seen, "the device acknowledged an answer with no configuration")
	assert.Len(t, configWaitingWarnings(), 1)
	_, drifted := findChainDriftWarning()
	assert.False(t, drifted, "a hub with no configuration is not a failed resync")
	assert.Empty(t, applied)
	requireDeviceUnchanged(t, access)
}

// TestClientWaitNoResync proves that the hub's chain means nothing to a device
// that waits, on both ways a mismatch reaches the device.
//
// VALIDATES: AC-27. Heartbeat replies that name another chain start no fetch
// and count no mismatch, and a mismatch signaled earlier starts no fetch
// either. Once the wait ends, the same chain starts a resync.
// PREVENTS: a fetch at each heartbeat of a device whose hub has nothing for
// it, and a device that resyncs no more after it waited.
//
// MUTATION: drop the waits check in checkReplyChain (first case), or in
// handleDriftMismatchWithSampler (second case).
func TestClientWaitNoResync(t *testing.T) {
	// Not parallel: it reads the shared report bus.
	other := strings.Repeat("b", fleet.ChainHashLen)

	t.Run("heartbeat replies", func(t *testing.T) {
		resetReportBus(t)
		addr, admitted := fetchHub(t)
		cfg, _, _ := fetchClient(t, addr)
		cfg.fetchTimeout = holdWait
		cfg.pingInterval = waitPingInterval
		cfg.reportProducersFn = func() []fleet.ReportProducer { return nil }
		reg := newTestChainMetrics()
		cfg.Metrics = reg
		returned := runFetchConnection(t, &cfg)
		hub := nextSession(t, admitted)
		answerNextFetch(t, hub, noConfig(t, fleet.NoConfigNothingAssigned, ""))

		// The ping loop sends one ping at a time, so each ping after the first
		// proves the reply before it was judged. A fetch fails waitedRequest.
		for range 4 {
			ping := waitedRequest(t, hub, fleet.VerbPing, other)
			require.NoError(t, hub.SendResult(t.Context(), ping.ID, fleet.ManagedReply{ChainHash: other}))
		}
		assert.Zero(t, reg.count("ze_managed_client_chain_mismatches_total"))
		_, drifted := findChainDriftWarning()
		assert.False(t, drifted)

		require.NoError(t, pushChanged(t, hub))
		fetch := waitedRequest(t, hub, fleet.VerbConfigFetch, other)
		require.NoError(t, hub.SendResult(t.Context(), fetch.ID, fleet.ConfigFetchResponse{Status: fetchStatusCurrent}))
		resync := waitedRequest(t, hub, fleet.VerbConfigFetch, other)
		var asked fleet.ConfigFetchRequest
		require.NoError(t, json.Unmarshal(resync.Params, &asked))
		assert.Equal(t, fleet.ResyncModeDiff, asked.Resync, "a device that no longer waits must resync")
		requireStillConnected(t, returned)
	})

	t.Run("a mismatch signaled before the wait", func(t *testing.T) {
		resetReportBus(t)
		cfg, _, _ := holdClient("192.0.2.1:1791", appliedDevice(t))
		waiting := noConfig(t, fleet.NoConfigNothingAssigned, "")
		mc, seen := heldPipe(t, func(*rpc.Request) any { return waiting })
		holdOnce(t, mc, &cfg)
		require.Equal(t, fleet.VerbConfigFetch, nextRequest(t, seen).Method)

		require.NoError(t, handleDriftMismatchWithSampler(t.Context(), mc, &cfg, nil, other, nil))
		assert.Empty(t, seen, "the device fetched for a chain its hub does not offer")
	})
}

// TestClientWaitEndsOnAnUnansweredNotice announces a configuration to a device
// that waits, and then refuses or does not answer its fetch.
//
// VALIDATES: AC-27. The session ends, so the reconnect fetches what the hub
// announced. The warning ends with the session.
// PREVENTS: a device that waits on after its hub has a configuration for it: it
// ignores the hub's chain while it waits, so no heartbeat starts a fetch.
//
// MUTATION: drop the errNoticeUnanswered branch in
// handleConfigChangedRequestWithDrift: the connection never returns.
func TestClientWaitEndsOnAnUnansweredNotice(t *testing.T) {
	// Not parallel: it reads the shared report bus.
	tests := []struct {
		name   string
		refuse bool
	}{
		{name: "the hub refuses the fetch", refuse: true},
		{name: "the hub gives no answer"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			resetReportBus(t)
			addr, admitted := fetchHub(t)
			cfg, access, applied := fetchClient(t, addr)
			cfg.reportProducersFn = func() []fleet.ReportProducer { return nil }
			returned := runFetchConnection(t, &cfg)
			hub := nextSession(t, admitted)
			answerNextFetch(t, hub, noConfig(t, fleet.NoConfigNothingAssigned, ""))
			require.NoError(t, pushChanged(t, hub))

			fetch := waitedRequest(t, hub, fleet.VerbConfigFetch, "")
			if tt.refuse {
				require.NoError(t, hub.SendError(t.Context(), fetch.ID, "the store cannot be read"))
			}

			select {
			case err := <-returned:
				require.ErrorIs(t, err, errNoticeUnanswered)
			case <-time.After(holdWait):
				t.Fatal("the device waits on, and nothing makes it fetch what its hub announced")
			}
			assert.Empty(t, configWaitingWarnings(), "the warning outlived the session that raised it")
			assert.Empty(t, applied)
			requireDeviceUnchanged(t, access)
		})
	}
}
