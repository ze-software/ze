// Design: docs/architecture/fib/fib-vpp-route-ownership.md -- a committed table-id waits for the next writer
// Related: config_tx_test.go -- tableProbe, the plugin run over a pipe
// Related: reply_timeout.go -- the bound on each VPP reply

package fibvpp

import (
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/privilege"
	vppevents "github.com/ze-software/ze/internal/core/vpp/events"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// rollback asks the plugin to undo its last apply.
func (p *tableProbe) rollback() {
	p.t.Helper()
	p.call("ze-plugin-callback:config-rollback", map[string]string{"transaction-id": "tx-1"})
}

// tableFindings answers the fib-vpp-table-id check through the plugin's doctor
// callback.
func (p *tableProbe) tableFindings() []rpc.DoctorCheckDiagnostic {
	p.t.Helper()
	result, err := p.mux.CallRPC(p.ctx, "ze-plugin-callback:doctor-check", rpc.DoctorCheckInput{Name: tableIDCheckName})
	if err != nil {
		p.t.Fatalf("doctor-check: %v", err)
	}
	var out rpc.DoctorCheckOutput
	if err := json.Unmarshal(result, &out); err != nil {
		p.t.Fatalf("doctor-check answered %s: %v", result, err)
	}
	return out.Diagnostics
}

// TestFibVPPCommitDoesNotWaitForVPP commits and rolls back while a restart
// waits for VPP.
//
// VALIDATES: apply and rollback of table-id complete while the writer opens,
// and the next restart uses the last committed table.
// PREVENTS: a commit during a VPP reconnect passing the one-second apply budget
// and being rolled back, or blocking for as long as VPP is silent.
// METHOD: the second opening blocks on a channel, inside the restart that holds
// the lifecycle lock. The table it reports proves it is there. The commits run
// before the channel closes, so a store that needs that lock can only end at
// the probe's deadline.
func TestFibVPPCommitDoesNotWaitForVPP(t *testing.T) {
	zero := fibTree(map[string]any{"table-id": "0"})
	seven := fibTree(map[string]any{"table-id": "7"})

	release := make(chan struct{})
	unblock := sync.OnceFunc(func() { close(release) })
	var openings atomic.Int32
	p := startTableProbeWith(t, func(uint32) (*fibVPP, error) {
		if openings.Add(1) == 2 {
			<-release
		}
		return nil, errors.New("this test reaches no VPP")
	})
	t.Cleanup(unblock) // runs before the probe's own cleanup, which waits for the plugin
	p.requireTable("start", 0)

	reconnected := make(chan error, 1)
	go func() {
		_, err := p.bus.Emit(vppevents.Namespace, vppevents.EventReconnected, "")
		reconnected <- err
	}()
	p.requireTable("the reconnect that blocks", 0)

	p.commit(zero, seven)
	p.rollback()
	p.commit(zero, seven)

	unblock()
	select {
	case err := <-reconnected:
		if err != nil {
			t.Fatalf("emit reconnected: %v", err)
		}
	case <-p.ctx.Done():
		t.Fatalf("the blocked reconnect never ended: %v", p.ctx.Err())
	}
	p.reconnect()
	p.requireTable("after the commits made during the reconnect", 7)
}

// TestFibVPPDoctorReportsAPendingTable follows the finding from a commit to the
// writer that uses the new table.
//
// VALIDATES: `ze show doctor` names both tables while the writer uses another
// one than committed, and is silent before the commit, after a rollback and
// once a writer opened with the new table.
// PREVENTS: an accepted table-id that is not in use, with nothing to say so.
// METHOD: the real plugin over a pipe, its doctor callback, and a writer over a
// mock backend that carries the table the restart asked for.
func TestFibVPPDoctorReportsAPendingTable(t *testing.T) {
	zero := fibTree(map[string]any{"table-id": "0"})
	seven := fibTree(map[string]any{"table-id": "7"})
	p := startTableProbeWith(t, func(table uint32) (*fibVPP, error) {
		f := newFibVPP(&mockBackend{})
		f.ipTableID = table
		return f, nil
	})
	p.requireTable("start", 0)
	requireSilent := func(when string) {
		t.Helper()
		if got := p.tableFindings(); len(got) != 0 {
			t.Fatalf("%s: got %v, want no finding", when, got)
		}
	}
	requireSilent("before a commit")

	p.commit(zero, seven)
	got := p.tableFindings()
	if len(got) != 1 {
		t.Fatalf("after the commit: got %d findings, want 1", len(got))
	}
	if got[0].Code != codeTableIDPending {
		t.Errorf("code = %s, want %s", got[0].Code, codeTableIDPending)
	}
	if got[0].Fix != privilege.RestartRemedy() {
		t.Errorf("fix = %q, want the restart for this process", got[0].Fix)
	}
	for _, want := range []string{"`fib vpp table-id` to 7", "VPP table 0"} {
		if !strings.Contains(got[0].Message, want) {
			t.Errorf("message %q does not hold %q", got[0].Message, want)
		}
	}

	p.rollback()
	requireSilent("after the rollback")

	p.commit(zero, seven)
	p.reconnect()
	p.requireTable("after the second commit", 7)
	requireSilent("once the writer uses the new table")
}

// timeoutChannel records the reply timeout set on it, and how many requests it
// had carried by then.
type timeoutChannel struct {
	testChannel
	timeout    time.Duration
	sentBefore int
}

func (c *timeoutChannel) SetReplyTimeout(d time.Duration) {
	c.timeout, c.sentBefore = d, len(c.requests)
}

// TestFibVPPWriterBoundsEveryReply opens a writer on a recording channel.
//
// VALIDATES: the reply timeout is on the channel before its first request.
// PREVENTS: the default of govpp, which is no bound: one lost reply would hold
// the lifecycle lock until Ze restarts.
func TestFibVPPWriterBoundsEveryReply(t *testing.T) {
	t.Setenv(replyTimeoutKey, "3s")
	env.ResetCache()
	t.Cleanup(env.ResetCache)

	ch := &timeoutChannel{fibSourceAddID: testRouteSourceID, sentBefore: -1}
	if _, err := openFibVPPWriterOn(newWriterChannel(ch, stillConnected), 0, nil, nil); err != nil {
		t.Fatalf("open the writer: %v", err)
	}
	if ch.timeout != 3*time.Second {
		t.Errorf("reply timeout = %s, want 3s", ch.timeout)
	}
	if ch.sentBefore != 0 {
		t.Errorf("the timeout was set after %d requests, want 0", ch.sentBefore)
	}
	if len(ch.requests) == 0 {
		t.Error("the writer sent no request, so this test proves no order")
	}
}

// TestFibVPPReplyTimeoutRange covers the range 1s to 60s and the default 10s.
//
// VALIDATES: no value removes the bound.
func TestFibVPPReplyTimeoutRange(t *testing.T) {
	for _, tc := range []struct {
		name, set string
		want      time.Duration
	}{
		{"unset uses the default", "", 10 * time.Second},
		{"lowest", "1s", time.Second},
		{"below the lowest", "999ms", time.Second},
		{"zero", "0s", time.Second},
		{"highest", "60s", 60 * time.Second},
		{"above the highest", "61s", 60 * time.Second},
		{"not a duration", "banana", 10 * time.Second},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv(replyTimeoutKey, tc.set)
			env.ResetCache()
			t.Cleanup(env.ResetCache)
			if got := vppReplyTimeout(); got != tc.want {
				t.Errorf("vppReplyTimeout() = %s, want %s", got, tc.want)
			}
		})
	}
}
